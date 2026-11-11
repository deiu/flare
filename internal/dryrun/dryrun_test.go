package dryrun

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

func skipNoGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
}

// gitIn runs git in dir with no user or system configuration, so a test
// never reads or writes the config of the person who runs it.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(gitEnv(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// bumpTime moves the modified time of a file, so that a test does not depend
// on the clock of the file system being finer than the test.
func bumpTime(t *testing.T, path string) {
	t.Helper()
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeRepo makes a git repo with one commit and an origin remote.
func makeRepo(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, path, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(path, "package-lock.json"), "{}\n")
	gitIn(t, path, "add", ".")
	gitIn(t, path, "commit", "-q", "-m", "first")
	gitIn(t, path, "remote", "add", "origin", "https://example.invalid/x.git")
	return path
}

// fakeEngine stands in for the scan of the engine: it reports one repo thing
// and two findings for each folder of the repos folder that sits beside the
// data folder it is given, as the real engine does for the chosen folder.
type fakeEngine struct {
	when     map[string]string // by repo folder name; default today
	gone     map[string]bool
	done     map[string]bool
	findings int
	err      error
	dataDirs []string
	engines  []string
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{when: map[string]string{}, gone: map[string]bool{}, done: map[string]bool{}, findings: 2}
}

func (f *fakeEngine) scan(_ context.Context, engine, dataDir, _ string) ([]byte, error) {
	f.engines = append(f.engines, engine)
	f.dataDirs = append(f.dataDirs, dataDir)
	if f.err != nil {
		return nil, f.err
	}
	entries, _ := os.ReadDir(filepath.Join(filepath.Dir(dataDir), "work", "repos"))
	out := finding.NewOutput()
	var th []things.Thing
	var done []things.Done
	for _, e := range entries {
		path := filepath.Join(filepath.Dir(dataDir), "work", "repos", e.Name())
		id := "repo|" + path
		if f.done[e.Name()] {
			done = append(done, things.Done{ID: id, Name: e.Name(), Kind: things.KindRepo})
		}
		if f.gone[e.Name()] {
			continue
		}
		when := f.when[e.Name()]
		if when == "" {
			when = "today"
		}
		th = append(th, things.Thing{ID: id, Kind: things.KindRepo, Name: e.Name(), When: when})
		for i := 0; i < f.findings; i++ {
			out.Findings = append(out.Findings, packageFinding(path))
		}
	}
	out.Things, _ = json.Marshal(th)
	out.Done, _ = json.Marshal(done)
	return json.Marshal(out)
}

func packageFinding(repo string) finding.Finding {
	return finding.Finding{Component: inventory.Component{Kind: inventory.KindPackage,
		Location: inventory.Location{Path: filepath.Join(repo, "package-lock.json"), Repo: repo}}}
}

// env is a temporary world: a home folder with repos, a "real" engine data
// folder with a database, and a run root. The real data folder, the real
// home folder and the network of the person running the test are never used.
type env struct {
	t        *testing.T
	base     string
	home     string
	code     string
	realData string
	root     string
	engine   string
	prompt   string
	fake     *fakeEngine
	now      time.Time
}

// newEnv makes the world with the repos alpha (today) and beta (later) in the
// saved scan of the real database. realFindings is the finding count that
// the saved scan holds for each repo.
func newEnv(t *testing.T, realFindings int) *env {
	t.Helper()
	skipNoGit(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, base: base, home: filepath.Join(base, "home"), fake: newFakeEngine(),
		realData: filepath.Join(base, "support", "Flare", "engine"),
		root:     filepath.Join(base, "support", "flare-harness", "dryrun"),
		engine:   filepath.Join(base, "flare-engine"),
		prompt:   filepath.Join(base, "prompt.md"),
		now:      time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)}
	e.code = filepath.Join(e.home, "code")
	makeRepo(t, filepath.Join(e.code, "alpha"))
	makeRepo(t, filepath.Join(e.code, "beta"))
	writeFile(t, e.engine, "not an engine; the scan is faked\n")
	writeFile(t, e.prompt, "run {{RUN}}\nrepos {{REPOS}}\nreport {{REPORT}}\n")

	if err := os.MkdirAll(e.realData, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(e.realData, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSettings(edb.Settings{AgentAccess: false, Folders: []string{e.code}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAlertState(edb.AlertState{FirstScan: e.now}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetFeed("keyhash", 7); err != nil {
		t.Fatal(err)
	}
	if err := db.AddMark(edb.MarkRecord{Scope: "vuln", Value: "CVE-2099-1", Who: edb.WhoOwner, Verdict: "accepted",
		Reason: "kept", Tier: "list", Facts: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	saved := finding.NewOutput()
	th := []things.Thing{
		{ID: "repo|" + filepath.Join(e.code, "alpha"), Kind: things.KindRepo, Name: "alpha", When: "today"},
		{ID: "repo|" + filepath.Join(e.code, "beta"), Kind: things.KindRepo, Name: "beta", When: "later"},
		{ID: "app|/Applications/X.app", Kind: things.KindApp, Name: "X", When: "today"},
	}
	saved.Things, _ = json.Marshal(th)
	for _, n := range []string{"alpha", "beta"} {
		for i := 0; i < realFindings; i++ {
			saved.Findings = append(saved.Findings, packageFinding(filepath.Join(e.code, n)))
		}
	}
	body, _ := json.Marshal(saved)
	if err := db.SaveOutput(body, e.now); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// Rows in the tables that the schema API has no setter for.
	e.exec("INSERT INTO eol (id, product, json) VALUES ('e1', 'node', '{}')")
	e.exec("INSERT INTO products (id, json) VALUES ('p1', '{}')")
	e.exec("INSERT INTO cache_meta (key, value) VALUES ('version', '9')")
	return e
}

func (e *env) exec(stmt string) {
	e.t.Helper()
	execOn(e.t, filepath.Join(e.realData, "engine.db"), stmt)
}

func execOn(t *testing.T, dbPath, stmt string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(stmt); err != nil {
		t.Fatal(err)
	}
}

func rowCount(t *testing.T, dbPath, table string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM "` + table + `"`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) options() Options {
	return Options{Root: e.root, RealDataDir: e.realData, Home: e.home, Engine: e.engine,
		PromptPath: e.prompt, When: []string{"today"}, Scan: e.fake.scan,
		Now: func() time.Time { return e.now }}
}

func (e *env) prepare(o Options) Result {
	e.t.Helper()
	res, err := Prepare(context.Background(), o)
	if err != nil {
		e.t.Fatalf("Prepare: %v", err)
	}
	return res
}

func TestPrepareRefusesAnExistingRunFolder(t *testing.T) {
	e := newEnv(t, 2)
	e.prepare(e.options())
	if _, err := Prepare(context.Background(), e.options()); !errors.Is(err, ErrRunExists) {
		t.Fatalf("second Prepare in the same second: err = %v, want ErrRunExists", err)
	}
}

func TestPrepareRefusesARunRootThatTheAppWouldScan(t *testing.T) {
	cases := []struct {
		name string
		root func(e *env) string
	}{
		{"inside a chosen code folder", func(e *env) string { return filepath.Join(e.code, "runs-here") }},
		{"the chosen code folder itself", func(e *env) string { return e.code }},
		{"inside the real data folder", func(e *env) string { return filepath.Join(e.realData, "dryrun") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, 2)
			o := e.options()
			o.Root = c.root(e)
			if _, err := Prepare(context.Background(), o); !errors.Is(err, ErrBadRoot) {
				t.Fatalf("err = %v, want ErrBadRoot", err)
			}
			if _, err := os.Stat(filepath.Join(o.Root, "runs")); err == nil {
				t.Errorf("a refused root got a runs folder")
			}
		})
	}
}

// The walk of the engine skips <home>/Library and <home>/.Trash when it
// comes from a chosen folder above them (R293), so a run root there is never
// scanned, even when the home folder is a chosen code folder. A dot folder of
// the home is not skipped, so a root there is refused.
func TestPrepareChecksTheRunRootAgainstWhatTheWalkEnters(t *testing.T) {
	cases := []struct {
		name string
		root func(e *env) string
		ok   bool
	}{
		{"inside Library below a chosen home folder", func(e *env) string { return filepath.Join(e.home, "Library", "flare-dry-run") }, true},
		{"inside the trash below a chosen home folder", func(e *env) string { return filepath.Join(e.home, ".Trash", "flare-dry-run") }, true},
		{"a dot folder below a chosen home folder", func(e *env) string { return filepath.Join(e.home, ".flare-dry-run") }, false},
		{"a Library folder that is a chosen folder itself", func(e *env) string { return filepath.Join(e.home, "Library", "chosen", "x") }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, 2)
			folders := []string{e.home}
			if !c.ok {
				folders = append(folders, filepath.Join(e.home, "Library", "chosen"))
			}
			if err := os.MkdirAll(filepath.Join(e.home, "Library", "chosen"), 0o755); err != nil {
				t.Fatal(err)
			}
			db, err := edb.Open(filepath.Join(e.realData, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SaveSettings(edb.Settings{Folders: folders}); err != nil {
				t.Fatal(err)
			}
			db.Close()
			o := e.options()
			o.Root = c.root(e)
			_, err = Prepare(context.Background(), o)
			if c.ok && err != nil {
				t.Fatalf("Prepare: %v", err)
			}
			if !c.ok && !errors.Is(err, ErrBadRoot) {
				t.Fatalf("err = %v, want ErrBadRoot", err)
			}
		})
	}
}

func TestPrepareFailsClearlyWhenThePromptIsMissing(t *testing.T) {
	e := newEnv(t, 2)
	o := e.options()
	o.PromptPath = filepath.Join(e.base, "missing.md")
	if _, err := Prepare(context.Background(), o); !errors.Is(err, ErrNoPrompt) {
		t.Fatalf("err = %v, want ErrNoPrompt", err)
	}
	if _, err := os.Stat(e.root); err == nil {
		t.Errorf("a failed prepare made the run root")
	}
}

func TestPrepareRemovesTheRunFolderWhenItFails(t *testing.T) {
	e := newEnv(t, 2)
	e.fake.err = errors.New("scan broke")
	if _, err := Prepare(context.Background(), e.options()); err == nil {
		t.Fatal("Prepare succeeded with a failing scan")
	}
	entries, _ := os.ReadDir(filepath.Join(e.root, "runs"))
	if len(entries) != 0 {
		t.Errorf("a failed prepare left %d run folder(s)", len(entries))
	}
}

// TestEveryTableOfTheEngineDatabaseHasAClass fails when edb gets a table that
// the split does not name, so a new table cannot carry old state into a run.
func TestEveryTableOfTheEngineDatabaseHasAClass(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	db, err := edb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	names, err := tableNames(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
		if TableClasses[n] == 0 {
			t.Errorf("the engine database has the table %q, which TableClasses does not name", n)
		}
	}
	for n := range TableClasses {
		if !have[n] {
			t.Errorf("TableClasses names %q, which the engine database does not have", n)
		}
	}
}

func TestPrepareCopiesFeedStateAndOwnerMarksAndEmptiesScanState(t *testing.T) {
	e := newEnv(t, 2)
	res := e.prepare(e.options())
	realDB := filepath.Join(e.realData, "engine.db")
	copyDB := filepath.Join(res.Dir, "data", "engine.db")
	for table, class := range TableClasses {
		got, want := rowCount(t, copyDB, table), rowCount(t, realDB, table)
		switch class {
		case ClassFeed, ClassOwner:
			if got != want {
				t.Errorf("%s: the copy has %d row(s), the real database %d; the copy must keep them", table, got, want)
			}
		case ClassScan:
			if got != 0 {
				t.Errorf("%s: the copy has %d row(s), want none", table, got)
			}
		}
	}
	// The fixture must have something in each kept table, or the loop above
	// proves nothing about them.
	for _, table := range []string{"feed_meta", "eol", "products", "marks"} {
		if rowCount(t, realDB, table) == 0 {
			t.Errorf("fixture: the real %s table is empty", table)
		}
	}
	if rowCount(t, realDB, "last_output") == 0 || rowCount(t, realDB, "cache_meta") == 0 {
		t.Errorf("fixture: the real scan state is empty")
	}
}

func TestPrepareWritesTheSettingsOfTheRunAndNoAlertState(t *testing.T) {
	e := newEnv(t, 2)
	res := e.prepare(e.options())
	db, err := edb.OpenReadOnly(filepath.Join(res.Dir, "data", "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := db.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if !s.AgentAccess {
		t.Errorf("agent access is off in the copy; the MCP server would refuse every tool")
	}
	if want := []string{filepath.Join(res.Dir, "work", "repos")}; len(s.Folders) != 1 || s.Folders[0] != want[0] {
		t.Errorf("folders = %v, want %v", s.Folders, want)
	}
	as, err := db.AlertState()
	if err != nil {
		t.Fatal(err)
	}
	if !as.FirstScan.IsZero() {
		t.Errorf("the copy kept the alert state of the real database")
	}
}

func TestPrepareDoesNotChangeTheRealDatabase(t *testing.T) {
	e := newEnv(t, 2)
	listing := func() []string {
		entries, err := os.ReadDir(e.realData)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, en := range entries {
			names = append(names, en.Name())
		}
		sort.Strings(names)
		return names
	}
	realDB := filepath.Join(e.realData, "engine.db")
	before, err := os.ReadFile(realDB)
	if err != nil {
		t.Fatal(err)
	}
	names := listing()
	res := e.prepare(e.options())
	// Checked before Finish too: a later read-only open of the database
	// would delete files that an earlier one left, and hide the earlier one.
	if got := listing(); strings.Join(got, ",") != strings.Join(names, ",") {
		t.Errorf("after prepare the real data folder holds %v, was %v", got, names)
	}
	if _, err := Finish(context.Background(), res.Dir, FinishOptions{Scan: e.fake.scan, Now: func() time.Time { return e.now }}); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	after, err := os.ReadFile(realDB)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("the real engine.db changed")
	}
	if got := listing(); strings.Join(got, ",") != strings.Join(names, ",") {
		t.Errorf("the real data folder holds %v, was %v", got, names)
	}
}

// TestPrepareReadsADatabaseThatAnotherProcessHasOpen covers the app running
// while a dry run is prepared: its data is in the WAL file, which the copy
// must read, and the real folder must keep its files as they were.
func TestPrepareReadsADatabaseThatAnotherProcessHasOpen(t *testing.T) {
	e := newEnv(t, 2)
	app, err := edb.Open(filepath.Join(e.realData, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if err := app.SetFeed("keyhash", 9); err != nil {
		t.Fatal(err)
	}
	wal := filepath.Join(e.realData, "engine.db-wal")
	if fi, err := os.Stat(wal); err != nil || fi.Size() == 0 {
		t.Fatalf("fixture: the WAL file has no data (%v)", err)
	}
	mainBefore, _ := os.ReadFile(filepath.Join(e.realData, "engine.db"))
	walBefore, _ := os.ReadFile(wal)

	res := e.prepare(e.options())
	cp, err := edb.OpenReadOnly(filepath.Join(res.Dir, "data", "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	if _, seq, err := cp.FeedState(); err != nil || seq != 9 {
		t.Errorf("the copy has feed seq %d (err %v), want 9 from the WAL", seq, err)
	}
	mainAfter, _ := os.ReadFile(filepath.Join(e.realData, "engine.db"))
	walAfter, _ := os.ReadFile(wal)
	if string(mainBefore) != string(mainAfter) || string(walBefore) != string(walAfter) {
		t.Errorf("a file of the real database changed while it was open")
	}
}

func TestPrepareScansOnlyTheDataFolderOfTheRun(t *testing.T) {
	e := newEnv(t, 2)
	res := e.prepare(e.options())
	if len(e.fake.dataDirs) != 1 || e.fake.dataDirs[0] != filepath.Join(res.Dir, "data") {
		t.Errorf("the baseline scan used %v, want only the data folder of the run", e.fake.dataDirs)
	}
}

func TestPrepareWritesTheMCPConfigAndThePromptWithTheRunPaths(t *testing.T) {
	e := newEnv(t, 2)
	res := e.prepare(e.options())
	var cfg struct {
		McpServers map[string]struct {
			Command string
			Args    []string
			Env     map[string]string
		}
	}
	b, err := os.ReadFile(filepath.Join(res.Dir, "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	srv, ok := cfg.McpServers["flare"]
	if len(cfg.McpServers) != 1 || !ok {
		t.Fatalf("servers = %v, want only flare", cfg.McpServers)
	}
	if srv.Command != filepath.Join(res.Dir, "bin", "flare-engine") {
		t.Errorf("command = %q, want the engine copy of the run", srv.Command)
	}
	want := []string{"mcp", "--frozen-feed", "--data", filepath.Join(res.Dir, "data")}
	if strings.Join(srv.Args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("args = %v, want %v", srv.Args, want)
	}
	if _, err := os.Stat(srv.Command); err != nil {
		t.Errorf("the engine copy is missing: %v", err)
	}
	// The server writes its temporary files and builds in the run, and reads
	// the module cache that the agent's `go get` fills.
	wantEnv := map[string]string{"TMPDIR": filepath.Join(res.Dir, "tmp"), "GOCACHE": filepath.Join(res.Dir, "gocache"),
		"GOMODCACHE": filepath.Join(res.Dir, "work", ".cache", "go", "mod")}
	for k, v := range wantEnv {
		if srv.Env[k] != v {
			t.Errorf("env %s = %q, want %q", k, srv.Env[k], v)
		}
	}
	p, err := os.ReadFile(filepath.Join(res.Dir, "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(p), "{{") {
		t.Errorf("a placeholder is left in the prompt: %s", p)
	}
	work := filepath.Join(res.Dir, "work")
	for _, s := range []string{work, filepath.Join(work, "repos"), filepath.Join(work, "report.md")} {
		if !strings.Contains(string(p), s) {
			t.Errorf("the prompt does not hold %s", s)
		}
	}
	// The agent never sees a path of the run folder outside its work folder.
	if strings.Contains(strings.ReplaceAll(string(p), work, ""), res.Dir) {
		t.Errorf("the prompt names a path of the run folder outside work: %s", p)
	}
}

func TestPrepareCopiesTheReposOfTheThingsWithTheGivenTimeWord(t *testing.T) {
	cases := []struct {
		name string
		when []string
		want []string
	}{
		{"today", []string{"today"}, []string{"alpha"}},
		{"later", []string{"later"}, []string{"beta"}},
		{"today and later", []string{"today", "later"}, []string{"alpha", "beta"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, 2)
			o := e.options()
			o.When = c.when
			res := e.prepare(o)
			entries, err := os.ReadDir(filepath.Join(res.Dir, "work", "repos"))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, en := range entries {
				got = append(got, en.Name())
			}
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Errorf("copied %v, want %v", got, c.want)
			}
		})
	}
}

func TestPrepareStopsWhenNoRepoIsPickedAndLeavesNothingBehind(t *testing.T) {
	e := newEnv(t, 2)
	o := e.options()
	o.When = []string{"this_week"}
	if _, err := Prepare(context.Background(), o); !errors.Is(err, ErrNoRepos) {
		t.Fatalf("err = %v, want ErrNoRepos", err)
	}
	if _, err := os.Stat(e.root); err == nil {
		t.Errorf("a prepare that picked no repo left the run root")
	}
}

func TestPrepareCopiesTheGivenReposAndSuffixesASecondOfTheSameName(t *testing.T) {
	e := newEnv(t, 2)
	other := makeRepo(t, filepath.Join(e.home, "work", "alpha"))
	o := e.options()
	o.Repos = []string{filepath.Join(e.code, "alpha"), other}
	res := e.prepare(o)
	for _, n := range []string{"alpha", "alpha-2"} {
		if _, err := os.Stat(filepath.Join(res.Dir, "work", "repos", n, ".git")); err != nil {
			t.Errorf("repos/%s is missing: %v", n, err)
		}
	}
	for _, s := range res.Baseline.Sources {
		if s.Head == "" || s.Copy == "" {
			t.Errorf("source %+v lacks its HEAD or its copy", s)
		}
	}
}

func TestPrepareDoesNotCopyARepoThatCannotBeReproduced(t *testing.T) {
	e := newEnv(t, 2)
	alpha := filepath.Join(e.code, "alpha")
	gitIn(t, alpha, "worktree", "add", "-q", "-b", "feature", filepath.Join(e.base, "elsewhere", "wt"))
	if err := os.MkdirAll(filepath.Join(e.home, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The home folder is a repo here, so that only the home rule refuses it.
	makeRepo(t, e.home)
	cases := []struct{ name, path, code string }{
		{"the home folder", e.home, CodeHome},
		{"a linked worktree checkout", filepath.Join(e.base, "elsewhere", "wt"), CodeWorktree},
		{"a folder that is not a repo root", filepath.Join(e.home, "plain"), CodeNoRepo},
		{"a folder that does not exist", filepath.Join(e.home, "missing"), CodeUnreadable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := e.options()
			o.Repos = []string{c.path}
			o.Root = filepath.Join(e.base, "root-"+strings.ReplaceAll(c.name, " ", "-"))
			res := e.prepare(o)
			if nr := res.Baseline.NotReproduced; len(nr) != 1 || nr[0].Code != c.code {
				t.Fatalf("not_reproduced = %v, want one entry with the code %s", nr, c.code)
			}
			entries, _ := os.ReadDir(filepath.Join(res.Dir, "work", "repos"))
			if len(entries) != 0 {
				t.Errorf("a repo that cannot be reproduced got a copy: %v", entries)
			}
		})
	}
}

func TestPrepareRepairsALinkedWorktreeInsideTheRepoAndTheSourceStaysAsItWas(t *testing.T) {
	e := newEnv(t, 2)
	alpha := filepath.Join(e.code, "alpha")
	gitIn(t, alpha, "worktree", "add", "-q", "-b", "feature", filepath.Join(alpha, ".worktrees", "feat"))
	// An outside worktree must be dropped from the copy, not followed.
	gitIn(t, alpha, "worktree", "add", "-q", "-b", "outer", filepath.Join(e.base, "elsewhere", "outer"))

	adminBefore := readTree(t, filepath.Join(alpha, ".git", "worktrees"))
	featBefore := gitIn(t, alpha, "rev-parse", "feature")
	wtFileBefore, _ := os.ReadFile(filepath.Join(alpha, ".worktrees", "feat", ".git"))

	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	cp := filepath.Join(res.Dir, "work", "repos", "alpha")
	wt := filepath.Join(cp, ".worktrees", "feat")

	// The pointers of the copy are inside the run folder.
	for _, args := range [][]string{{"rev-parse", "--absolute-git-dir"}, {"rev-parse", "--git-common-dir"}} {
		got := gitIn(t, wt, args...)
		if !filepath.IsAbs(got) {
			got = filepath.Join(wt, got)
		}
		if !inside(res.Dir, got) {
			t.Errorf("git %v in the copied worktree gives %s, outside the run folder", args, got)
		}
	}
	// A commit in the copied worktree moves the branch of the copy only.
	gitIn(t, wt, "commit", "-q", "--allow-empty", "-m", "in the copy")
	if got := gitIn(t, cp, "rev-parse", "feature"); got == featBefore {
		t.Errorf("the commit in the copied worktree did not reach the copy's branch")
	}
	if got := gitIn(t, alpha, "rev-parse", "feature"); got != featBefore {
		t.Errorf("the source branch moved: a command in the copy reached the source repo")
	}
	if got := readTree(t, filepath.Join(alpha, ".git", "worktrees")); got != adminBefore {
		t.Errorf("the worktree administration of the source changed")
	}
	if wtFileAfter, _ := os.ReadFile(filepath.Join(alpha, ".worktrees", "feat", ".git")); string(wtFileAfter) != string(wtFileBefore) {
		t.Errorf("the .git file of the source worktree changed")
	}
	// The outside worktree is not in the copy, and the drop is recorded.
	if _, err := os.Stat(filepath.Join(cp, ".git", "worktrees", "outer")); err == nil {
		t.Errorf("the copy still has the administration of the outside worktree")
	}
	found := false
	for _, n := range res.Baseline.Removed {
		found = found || n.Code == CodeOutsideWT
	}
	if !found {
		t.Errorf("the dropped outside worktree is not recorded: %v", res.Baseline.Removed)
	}
}

// readTree returns the names and contents of the files under dir as one
// string, to compare before and after.
func readTree(t *testing.T, dir string) string {
	t.Helper()
	var sb strings.Builder
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sb.WriteString(p + "\x00" + string(b) + "\x00")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// A link is rewritten only when it is absolute and points into its own
// source repo; then the copy does not reach back to the source. Every other
// link stays as it is: the agent's writes are sandboxed, and a removed link
// breaks a real setup (the bin/python of a virtual environment).
func TestPrepareRewritesALinkIntoItsSourceToTheCopyAndKeepsEveryOtherLink(t *testing.T) {
	e := newEnv(t, 2)
	alpha := filepath.Join(e.code, "alpha")
	outside := filepath.Join(e.base, "outside.txt")
	writeFile(t, outside, "private\n")
	mk := func(target, link string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	mk(outside, filepath.Join(alpha, "abs-out"))
	mk(filepath.Join(alpha, "package-lock.json"), filepath.Join(alpha, "abs-to-source"))
	mk(filepath.Join(alpha, "node_modules", "pkg"), filepath.Join(alpha, "node_modules", "abs-dir-in-source"))
	mk("../../../../../../../outside.txt", filepath.Join(alpha, "rel-out"))
	mk("package-lock.json", filepath.Join(alpha, "rel-in"))
	mk(filepath.Join(e.code, "beta", "package-lock.json"), filepath.Join(alpha, "abs-to-sibling"))

	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	cp := filepath.Join(res.Dir, "work", "repos", "alpha")
	want := map[string]string{
		"abs-out":                        outside,
		"abs-to-source":                  filepath.Join(cp, "package-lock.json"),
		"node_modules/abs-dir-in-source": filepath.Join(cp, "node_modules", "pkg"),
		"rel-out":                        "../../../../../../../outside.txt",
		"rel-in":                         "package-lock.json",
		"abs-to-sibling":                 filepath.Join(e.code, "beta", "package-lock.json"),
	}
	for l, target := range want {
		got, err := os.Readlink(filepath.Join(cp, l))
		if err != nil {
			t.Errorf("%s: %v (a link must stay a link)", l, err)
		} else if got != target {
			t.Errorf("%s points to %s, want %s", l, got, target)
		}
	}
	rewritten := map[string]bool{}
	for _, n := range res.Baseline.Rewritten {
		rewritten[n.Path] = n.Code == CodeLink
	}
	if len(rewritten) != 2 || !rewritten["abs-to-source"] || !rewritten["node_modules/abs-dir-in-source"] {
		t.Errorf("rewritten_links = %v, want the two links into the source", res.Baseline.Rewritten)
	}
	if b, _ := os.ReadFile(outside); string(b) != "private\n" {
		t.Errorf("the target of a link changed")
	}
	// The source is untouched: its link still points at the source.
	if got, _ := os.Readlink(filepath.Join(alpha, "abs-to-source")); got != filepath.Join(alpha, "package-lock.json") {
		t.Errorf("the link in the source changed to %s", got)
	}
}

func TestPrepareSetsAPushURLThatCannotWorkOnEveryRemote(t *testing.T) {
	e := newEnv(t, 2)
	alpha := filepath.Join(e.code, "alpha")
	gitIn(t, alpha, "remote", "add", "up.stream", "https://example.invalid/y.git")
	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	cp := filepath.Join(res.Dir, "work", "repos", "alpha")
	for _, r := range []string{"origin", "up.stream"} {
		if got := gitIn(t, cp, "config", "--get", "remote."+r+".pushurl"); got != pushURL {
			t.Errorf("remote %s pushurl = %q, want %q", r, got, pushURL)
		}
		// The URL has no transport, so a push fails before any network use.
		cmd := exec.Command("git", "-C", cp, "push", r, "HEAD")
		cmd.Env = append(gitEnv(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if err := cmd.Run(); err == nil {
			t.Errorf("git push %s worked in the copy", r)
		}
	}
	// The config of the source is not touched.
	out, err := exec.Command("git", "-C", alpha, "config", "--get-regexp", "pushurl|pushinsteadof").CombinedOutput()
	if err == nil {
		t.Errorf("the source repo got a push setting: %s", out)
	}
}

// A push to a URL that no remote names must fail too, in the top repo, in a
// nested repo and in a repo whose .git is a file (a worktree or a submodule).
// The server stands for the whole network: any request to it fails the test.
func TestPrepareMakesAPushToAnExplicitURLFailInEveryRepoOfTheCopy(t *testing.T) {
	var requests int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()
	e := newEnv(t, 2)
	alpha := filepath.Join(e.code, "alpha")
	nested := makeRepo(t, filepath.Join(alpha, "vendor-src", "inner"))
	_ = nested
	gitIn(t, alpha, "worktree", "add", "-q", "-b", "feature", filepath.Join(alpha, ".worktrees", "feat"))
	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	cp := filepath.Join(res.Dir, "work", "repos", "alpha")
	for _, dir := range []string{cp, filepath.Join(cp, "vendor-src", "inner"), filepath.Join(cp, ".worktrees", "feat")} {
		cmd := exec.Command("git", "-C", dir, "push", srv.URL+"/x.git", "HEAD")
		cmd.Env = append(gitEnv(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if err := cmd.Run(); err == nil {
			t.Errorf("a push to an explicit URL worked in %s", dir)
		}
		for _, prefix := range pushInsteadOfPrefixes {
			cmd := exec.Command("git", "-C", dir, "config", "--get-all", "url."+pushInsteadOfBase+".pushInsteadOf")
			out, err := cmd.Output()
			if err != nil || !strings.Contains(string(out), prefix) {
				t.Errorf("%s: pushInsteadOf has no %s (%v)", dir, prefix, err)
			}
		}
	}
	if n := atomic.LoadInt32(&requests); n != 0 {
		t.Errorf("%d request(s) reached the server", n)
	}
}

func TestPrepareWarnsWhenACopyHasOtherFindingsThanTheSavedScan(t *testing.T) {
	cases := []struct {
		name         string
		realFindings int
		warn         bool
	}{
		{"same count", 2, false},
		{"other count", 5, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, c.realFindings)
			var seen []string
			o := e.options()
			o.Warn = func(w string) { seen = append(seen, w) }
			res := e.prepare(o)
			if got := len(res.Baseline.Warnings) > 0; got != c.warn {
				t.Errorf("warnings = %v, want a warning: %v", res.Baseline.Warnings, c.warn)
			}
			if len(seen) != len(res.Baseline.Warnings) {
				t.Errorf("Warn got %d warning(s), baseline has %d", len(seen), len(res.Baseline.Warnings))
			}
		})
	}
}

func TestFinishFailsTheIsolationProofWhenSomethingOutsideTheRunChanged(t *testing.T) {
	cases := []struct {
		name   string
		change func(e *env, run string)
		fail   bool
	}{
		{"nothing changed", func(*env, string) {}, false},
		{"another repo of the same folder changed", func(e *env, _ string) {
			writeFile(t, filepath.Join(e.code, "gamma", "x"), "x\n")
		}, false},
		{"a source repo got a commit", func(e *env, _ string) {
			gitIn(t, filepath.Join(e.code, "alpha"), "commit", "-q", "--allow-empty", "-m", "outside")
		}, true},
		{"a source repo got a new file", func(e *env, _ string) {
			writeFile(t, filepath.Join(e.code, "alpha", "new.txt"), "x\n")
		}, true},
		{"a source file lost a file", func(e *env, _ string) {
			if err := os.Remove(filepath.Join(e.code, "alpha", "package-lock.json")); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"a source file got other bytes of the same size", func(e *env, _ string) {
			writeFile(t, filepath.Join(e.code, "alpha", "package-lock.json"), "[]\n")
			bumpTime(t, filepath.Join(e.code, "alpha", "package-lock.json"))
		}, true},
		{"a source file got a new mode", func(e *env, _ string) {
			if err := os.Chmod(filepath.Join(e.code, "alpha", "package-lock.json"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"a source file under node_modules changed", func(e *env, _ string) {
			writeFile(t, filepath.Join(e.code, "alpha", "node_modules", "p", "index.js"), "x\n")
			bumpTime(t, filepath.Join(e.code, "alpha", "node_modules", "p", "index.js"))
		}, true},
		{"a source link got a new target", func(e *env, _ string) {
			ln := filepath.Join(e.code, "alpha", "ln")
			if err := os.Remove(ln); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("elsewhere", ln); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"the real database names the run folder", func(e *env, run string) {
			db, err := edb.Open(filepath.Join(e.realData, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SaveSettings(edb.Settings{Folders: []string{e.code, filepath.Join(run, "work", "repos")}}); err != nil {
				t.Fatal(err)
			}
			db.Close()
		}, true},
		{"the real saved scan names a copy", func(e *env, run string) {
			db, err := edb.Open(filepath.Join(e.realData, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SaveOutput([]byte(`{"things":[{"id":"repo|`+run+`/work/repos/alpha"}]}`), e.now); err != nil {
				t.Fatal(err)
			}
			db.Close()
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, 2)
			// Entries that a case changes later exist at prepare time.
			writeFile(t, filepath.Join(e.code, "alpha", "node_modules", "p", "index.js"), "y\n")
			writeFile(t, filepath.Join(e.code, "gamma", "x"), "y\n")
			if err := os.Symlink("here", filepath.Join(e.code, "alpha", "ln")); err != nil {
				t.Fatal(err)
			}
			o := e.options()
			o.Repos = []string{filepath.Join(e.code, "alpha")}
			res := e.prepare(o)
			c.change(e, res.Dir)
			s, err := Finish(context.Background(), res.Dir, FinishOptions{Scan: e.fake.scan, Now: func() time.Time { return e.now }})
			if c.fail {
				if !errors.Is(err, ErrIsolation) || s.Isolation.Pass || len(s.Isolation.Failures) == 0 {
					t.Fatalf("err = %v, proof = %+v; want ErrIsolation with a failure", err, s.Isolation)
				}
				if strings.HasPrefix(c.name, "a source") && (len(s.Isolation.Sources) != 1 || len(s.Isolation.Sources[0].Paths) == 0) {
					t.Errorf("the proof does not name the changed path: %+v", s.Isolation.Sources)
				}
			} else if err != nil || !s.Isolation.Pass {
				t.Fatalf("err = %v, proof = %+v; want a pass", err, s.Isolation)
			}
			if _, err := os.Stat(filepath.Join(res.Dir, "summary.json")); err != nil {
				t.Errorf("summary.json is missing: %v", err)
			}
		})
	}
}

func TestFinishReportsEachUpdateBeforeAndAfterAndTheDiffOfEachCopy(t *testing.T) {
	e := newEnv(t, 2)
	o := e.options()
	o.When = []string{"today", "later"}
	writeFile(t, filepath.Join(e.code, "alpha", "gone.txt"), "x\n")
	writeFile(t, filepath.Join(e.code, "alpha", "same-size.txt"), "aaaa\n")
	writeFile(t, filepath.Join(e.code, "alpha", "node_modules", "p", "a.js"), "a\n")
	writeFile(t, filepath.Join(e.code, "alpha", "node_modules", "p", "b.js"), "b\n")
	res := e.prepare(o)
	if got := res.Baseline.Counts.Things["today"]; got != 2 {
		t.Fatalf("fixture: baseline today things = %d, want 2", got)
	}
	// The run fixes alpha (done), beta falls to later, and the copy of alpha
	// is changed: a changed file, an added file, a removed file, and many
	// changes under node_modules.
	e.fake.done["alpha"] = true
	e.fake.gone["alpha"] = true
	e.fake.when["beta"] = "later"
	cp := filepath.Join(res.Dir, "work", "repos", "alpha")
	writeFile(t, filepath.Join(cp, "package-lock.json"), `{"fixed":true}`+"\n")
	writeFile(t, filepath.Join(cp, "new.txt"), "n\n")
	writeFile(t, filepath.Join(cp, "same-size.txt"), "bbbb\n")
	if err := os.Remove(filepath.Join(cp, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(cp, "node_modules", "p", "a.js"), "changed\n")
	if err := os.Remove(filepath.Join(cp, "node_modules", "p", "b.js")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(cp, "node_modules", "q", "c.js"), "c\n")

	s, err := Finish(context.Background(), res.Dir, FinishOptions{Scan: e.fake.scan, Now: func() time.Time { return e.now }})
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	got := map[string]string{}
	for _, u := range s.Updates {
		got[u.Name] = u.Before + ">" + u.After
	}
	if got["alpha"] != "today>done" || got["beta"] != "today>later" {
		t.Errorf("updates = %v, want alpha today>done and beta today>later", got)
	}
	if s.Before.Things["today"] != 2 || s.After.Things["today"] != 0 || s.After.Done != 1 || len(s.Done) != 1 {
		t.Errorf("counts before %+v, after %+v, done %d", s.Before, s.After, len(s.Done))
	}
	diffs := map[string]RepoDiff{}
	for _, d := range s.Repos {
		diffs[filepath.Base(d.Copy)] = d
	}
	a := diffs["alpha"]
	files := map[string]string{}
	for _, f := range a.Files {
		files[f.Path] = f.Change
	}
	want := map[string]string{"package-lock.json": "changed", "new.txt": "added", "gone.txt": "removed", "same-size.txt": "changed"}
	for p, c := range want {
		if files[p] != c {
			t.Errorf("alpha: %s is %q in the diff, want %q (files %v)", p, files[p], c, a.Files)
		}
	}
	// Nothing of node_modules is listed; it is only counted. The .git folder
	// is bulk too, so only the node_modules count is exact.
	if len(a.Files) != len(want) {
		t.Errorf("alpha lists %d file(s), want %d: %v", len(a.Files), len(want), a.Files)
	}
	var nm BulkCount
	for _, b := range a.Bulk {
		if b.Name == "node_modules" {
			nm = b
		}
	}
	if nm.Added != 2 || nm.Removed != 1 || nm.Changed != 1 { // q, q/c.js; b.js; a.js
		t.Errorf("node_modules count = %+v, want 2 added, 1 removed, 1 changed", nm)
	}
	if b := diffs["beta"]; b.Added+b.Removed+b.Changed != 0 {
		t.Errorf("beta has a diff: %+v", b)
	}
}

func TestFinishRefusesAFolderThatIsNotARun(t *testing.T) {
	e := newEnv(t, 2)
	res := e.prepare(e.options())
	moved := filepath.Join(e.base, "moved")
	if err := os.Rename(res.Dir, moved); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{e.base, moved} {
		if _, err := Finish(context.Background(), dir, FinishOptions{Scan: e.fake.scan}); !errors.Is(err, ErrNotARun) {
			t.Errorf("Finish(%s) err = %v, want ErrNotARun", dir, err)
		}
	}
}

func TestCleanRemovesTheCopiesAndKeepsTheReportAndRefusesOtherFolders(t *testing.T) {
	e := newEnv(t, 2)
	res := e.prepare(e.options())
	writeFile(t, filepath.Join(res.Dir, "work", "report.md"), "report\n")

	// A folder outside the root, even one that holds a baseline.json, stays.
	stranger := filepath.Join(e.base, "stranger")
	writeFile(t, filepath.Join(stranger, "baseline.json"), "{}")
	// A folder under the runs folder that is not a run stays.
	notRun := filepath.Join(e.root, "runs", "20200101T000000Z")
	writeFile(t, filepath.Join(notRun, "keep.txt"), "x")
	// A genuine run folder under another root is refused too: only the root
	// check stops it, because its baseline.json is right.
	o2 := e.options()
	o2.Root = filepath.Join(e.base, "other-root")
	res2 := e.prepare(o2)
	for _, dir := range []string{stranger, notRun, e.root, e.base, filepath.Join(res.Dir, "work", "repos"), res2.Dir} {
		if err := Clean(e.root, dir, true); !errors.Is(err, ErrNotARun) {
			t.Errorf("Clean(%s) err = %v, want ErrNotARun", dir, err)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("Clean(%s) removed it: %v", dir, err)
		}
	}

	// The agent's folder holds a report, other files, and a module cache with
	// read-only folders, as `go mod download` leaves it.
	writeFile(t, filepath.Join(res.Dir, "work", "problems.json"), "[]\n")
	writeFile(t, filepath.Join(res.Dir, "work", "notes.txt"), "scratch\n")
	mod := filepath.Join(res.Dir, "work", ".cache", "go", "mod", "example.com", "m@v1.0.0")
	writeFile(t, filepath.Join(mod, "m.go"), "package m\n")
	for _, d := range []string{mod, filepath.Dir(mod)} {
		defer os.Chmod(d, 0o755)
	}
	for _, p := range []string{filepath.Join(mod, "m.go"), mod, filepath.Dir(mod)} {
		if err := os.Chmod(p, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	if err := Clean(e.root, res.Dir, false); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"work/repos", "work/.cache", "work/notes.txt", "data", "bin", "tmp", "gocache", "sources.json"} {
		if _, err := os.Stat(filepath.Join(res.Dir, gone)); err == nil {
			t.Errorf("%s is still there after clean", gone)
		}
	}
	for _, kept := range []string{"work/report.md", "work/problems.json", "baseline.json", "prompt.md"} {
		if _, err := os.Stat(filepath.Join(res.Dir, kept)); err != nil {
			t.Errorf("%s was removed by clean without --all: %v", kept, err)
		}
	}
	// The source repos are untouched.
	if _, err := os.Stat(filepath.Join(e.code, "alpha", ".git")); err != nil {
		t.Errorf("a source repo is gone: %v", err)
	}
	if err := Clean(e.root, res.Dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(res.Dir); err == nil {
		t.Errorf("the run folder is still there after clean --all")
	}
}

func TestSandboxRefusesAPathOutsideTheRunFolder(t *testing.T) {
	sb := sandbox{dir: "/run/one"}
	cases := []struct {
		path string
		ok   bool
	}{
		{"/run/one/data/engine.db", true},
		{"/run/one/repos/x/../y", true},
		{"/run/one", false},
		{"/run/one-two/data", false},
		{"/run/other", false},
		{"/run/one/../other/x", false},
		{"data/engine.db", false},
		{"/", false},
	}
	for _, c := range cases {
		if err := sb.check(c.path); (err == nil) != c.ok {
			t.Errorf("check(%q) = %v, want ok %v", c.path, err, c.ok)
		}
	}
}

// TestExecScanPassesTheFlagsAndTheRunFoldersAndAcceptsExitCodeTwo uses a shell
// script as the engine: it records its arguments and answers like a scan with
// a failed area (exit 2, output still written). The arguments are a contract
// between the two programs: the scan must use the frozen feed and record
// (--notify), as the dry run needs done rows (ruling R640).
func TestExecScanPassesTheFlagsAndTheRunFoldersAndAcceptsExitCodeTwo(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not on PATH")
	}
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	script := filepath.Join(dir, "engine")
	envFile := filepath.Join(dir, "env")
	writeFile(t, script, "#!/bin/sh\necho \"$@\" > '"+args+"'\necho \"$TMPDIR|$GOCACHE|$GOMODCACHE\" > '"+envFile+"'\necho '{\"things\":[]}'\nexit $FAKE_EXIT\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(dir, "data")

	t.Setenv("FAKE_EXIT", "2")
	out, err := ExecScan(context.Background(), script, data, dir)
	if err != nil || !strings.Contains(string(out), "things") {
		t.Fatalf("exit 2: out %q, err %v; want the output and no error", out, err)
	}
	got, _ := os.ReadFile(args)
	if strings.TrimSpace(string(got)) != "scan --frozen-feed --notify --data "+data {
		t.Errorf("the engine got %q, want scan --frozen-feed --notify --data <run data>", got)
	}
	// The temporary files, the build cache and the module cache of the
	// engine are in the run, and the module cache is the agent's.
	wantEnv := filepath.Join(dir, "tmp") + "|" + filepath.Join(dir, "gocache") + "|" + filepath.Join(dir, "work", ".cache", "go", "mod")
	if gotEnv, _ := os.ReadFile(envFile); strings.TrimSpace(string(gotEnv)) != wantEnv {
		t.Errorf("the engine's TMPDIR, GOCACHE and GOMODCACHE are %q, want %q", gotEnv, wantEnv)
	}

	t.Setenv("FAKE_EXIT", "1")
	if _, err := ExecScan(context.Background(), script, data, dir); !errors.Is(err, ErrScanFailed) {
		t.Errorf("exit 1: err = %v, want ErrScanFailed", err)
	}
}

// TestSandboxDatabaseRefusesATableThatTheSplitDoesNotName covers the run
// time guard behind the table list test: a database of a newer build has a
// table that could hold old state, so the copy is refused, not kept.
func TestSandboxDatabaseRefusesATableThatTheSplitDoesNotName(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "engine.db")
	db, err := edb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	execOn(t, path, "CREATE TABLE a_newer_table (x TEXT)")
	err = sandboxDatabase(context.Background(), sandbox{dir: dir}, path, edb.Settings{})
	if !errors.Is(err, ErrUnknownTable) {
		t.Fatalf("err = %v, want ErrUnknownTable", err)
	}
}

// TestPrepareAndFinishLeaveARealDatabaseWithALeftoverWalAsItWas covers a
// crashed app: the real folder holds a database and a WAL file that has
// frames, and no process has them open. A read-only open must not write a
// -shm file, check the WAL in or delete it.
func TestPrepareAndFinishLeaveARealDatabaseWithALeftoverWalAsItWas(t *testing.T) {
	e := newEnv(t, 2)
	app, err := edb.Open(filepath.Join(e.realData, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SetFeed("keyhash", 9); err != nil {
		t.Fatal(err)
	}
	// Copy the files while the writer is open, so the WAL has frames; then
	// the writer closes and only the copy is used as the real folder.
	crashed := filepath.Join(e.base, "support", "Flare", "crashed")
	if err := os.MkdirAll(crashed, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"engine.db", "engine.db-wal"} {
		b, err := os.ReadFile(filepath.Join(e.realData, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(crashed, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app.Close()
	if fi, err := os.Stat(filepath.Join(crashed, "engine.db-wal")); err != nil || fi.Size() == 0 {
		t.Fatalf("fixture: the WAL file has no frames (%v)", err)
	}
	e.realData = crashed
	snapshot := func() string { return readTree(t, crashed) }
	before := snapshot()

	res := e.prepare(e.options())
	if got := snapshot(); got != before {
		t.Errorf("prepare changed the real folder")
	}
	cp, err := edb.OpenReadOnly(filepath.Join(res.Dir, "data", "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, seq, err := cp.FeedState(); err != nil || seq != 9 {
		t.Errorf("the copy has feed seq %d (err %v), want 9 from the WAL", seq, err)
	}
	cp.Close()
	if _, err := Finish(context.Background(), res.Dir, FinishOptions{Scan: e.fake.scan, Now: func() time.Time { return e.now }}); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if got := snapshot(); got != before {
		t.Errorf("finish changed the real folder")
	}
}

// TestNoGitCommandRunsInASourceOrACopy puts a program in the git config of a
// source repo (core.fsmonitor runs on status and diff, as hooks and filters
// run on other commands). Neither prepare nor finish may start it, because a
// repo's config is the repo's own code.
func TestNoGitCommandRunsInASourceOrACopy(t *testing.T) {
	e := newEnv(t, 2)
	alpha := filepath.Join(e.code, "alpha")
	marker := filepath.Join(e.base, "program-ran")
	script := filepath.Join(e.base, "fsmonitor.sh")
	writeFile(t, script, "#!/bin/sh\ntouch '"+marker+"'\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, alpha, "config", "core.fsmonitor", script)
	// The setup above ran no status; make sure of it, then start the test.
	_ = os.Remove(marker)
	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	if _, err := Finish(context.Background(), res.Dir, FinishOptions{Scan: e.fake.scan, Now: func() time.Time { return e.now }}); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Errorf("a program of a repo's git config ran")
	}
}

// The agent may write only in work. What the harness runs (the engine) or
// trusts (the proof's snapshots, the baseline, the settings, the database)
// must be outside it, or the agent could replace a program that finish starts.
func TestTheAgentFolderHoldsOnlyTheReposAndItsCachesAndEverythingElseIsOutside(t *testing.T) {
	e := newEnv(t, 2)
	res := e.prepare(e.options())
	if _, err := Finish(context.Background(), res.Dir, FinishOptions{Scan: e.fake.scan, Now: func() time.Time { return e.now }}); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(res.Dir, "work"))
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		if en.Name() != "repos" && en.Name() != ".cache" {
			t.Errorf("work holds %s, which the agent does not need", en.Name())
		}
	}
	for _, n := range []string{"bin", "data", "baseline.json", "sources.json", "mcp.json", "prompt.md", "gitconfig", "tmp", "gocache", "summary.json"} {
		if _, err := os.Stat(filepath.Join(res.Dir, n)); err != nil {
			t.Errorf("%s is not in the run folder: %v", n, err)
		}
	}
	for _, eng := range e.fake.engines {
		if eng != filepath.Join(res.Dir, "bin", "flare-engine") {
			t.Errorf("a scan ran %s, not the engine copy outside work", eng)
		}
	}
	if len(e.fake.engines) != 2 {
		t.Errorf("want the baseline scan and the scan after, got %d", len(e.fake.engines))
	}
}

func TestPrepareWritesAGitConfigWithOnlyTheOwnersNameAndEmail(t *testing.T) {
	e := newEnv(t, 2)
	o := e.options()
	o.GitIdentity = func(context.Context) (string, string) { return "A Person", "a@example.invalid" }
	res := e.prepare(o)
	cfg := filepath.Join(res.Dir, "gitconfig")
	out, err := exec.Command("git", "config", "--file", cfg, "--list").Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(out)), "\n")
	sort.Strings(got)
	want := []string{"user.email=a@example.invalid", "user.name=A Person"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("gitconfig holds %v, want only %v", got, want)
	}
}

// The owner's hides name a repo by path (a key mark holds a finding key, a
// thing mark holds the thing ID, the place and the keys). In the copy they
// must name the copy, so that they hide there what they hide in the real
// repo; a row of a repo that is not copied stays as it is.
func TestPrepareMovesTheRepoPathsOfTheOwnersMarksToTheCopies(t *testing.T) {
	e := newEnv(t, 2)
	alpha, beta := filepath.Join(e.code, "alpha"), filepath.Join(e.code, "beta")
	alphaLong := filepath.Join(e.code, "alpha-long")
	key := func(repo string) string { return "pkg|npm|left-pad|" + repo + ":package-lock.json|1.0.0|CVE-2099-7" }
	db, err := edb.Open(filepath.Join(e.realData, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, repo := range []string{alpha, beta, alphaLong} {
		if err := db.AddMark(edb.MarkRecord{Scope: edb.ScopeKey, Value: key(repo), Who: edb.WhoOwner, Verdict: edb.VerdictIrrelevant,
			Reason: "r", Tier: "list", Facts: json.RawMessage(`{}`)}); err != nil {
			t.Fatal(err)
		}
		if err := db.AddThingMarks([]edb.ThingMark{{ThingID: "repo|" + repo, FlawID: "CVE-2099-7",
			Place: "pkg|npm|left-pad|" + repo + ":package-lock.json", Reason: "r", Tier: "list", Facts: json.RawMessage(`{}`),
			Keys: []string{key(repo)}}}); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	cp := filepath.Join(res.Dir, "work", "repos", "alpha")

	cdb, err := edb.OpenReadOnly(filepath.Join(res.Dir, "data", "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cdb.Close()
	marks, err := cdb.Marks()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, m := range marks {
		if m.Scope == edb.ScopeKey {
			have[m.Value] = true
		}
	}
	for _, want := range []string{key(cp), key(beta), key(alphaLong)} {
		if !have[want] {
			t.Errorf("the copy has no key mark %q (have %v)", want, have)
		}
	}
	if have[key(alpha)] {
		t.Errorf("the copy still has the key mark of the real repo")
	}
	tms, bad, err := cdb.ThingMarks()
	if err != nil || len(bad) != 0 {
		t.Fatalf("thing marks: %v, unreadable rows %v", err, bad)
	}
	got := map[string]edb.ThingMark{}
	for _, m := range tms {
		got[m.ThingID] = m
	}
	m, ok := got["repo|"+cp]
	if !ok || m.Place != "pkg|npm|left-pad|"+cp+":package-lock.json" || len(m.Keys) != 1 || m.Keys[0] != key(cp) {
		t.Errorf("the thing mark of alpha was not moved to the copy: %+v (all %v)", m, got)
	}
	if _, ok := got["repo|"+alpha]; ok {
		t.Errorf("the copy still has the thing mark of the real repo")
	}
	for _, other := range []string{beta, alphaLong} {
		if m, ok := got["repo|"+other]; !ok || m.Keys[0] != key(other) {
			t.Errorf("the thing mark of the repo that is not copied changed: %+v", m)
		}
	}
}

func TestPrepareKeepsAnAlternateObjectStoreOutsideTheRunAndRecordsIt(t *testing.T) {
	e := newEnv(t, 2)
	alpha := filepath.Join(e.code, "alpha")
	shared := filepath.Join(e.base, "shared-objects")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(alpha, ".git", "objects", "info", "alternates"), shared+"\n# a comment\n")
	// A second repo, nested, borrows from a relative path inside the repo.
	inner := makeRepo(t, filepath.Join(alpha, "inner"))
	writeFile(t, filepath.Join(inner, ".git", "objects", "info", "alternates"), "../../../.git/objects\n")
	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	if len(res.Baseline.NotReproduced) != 0 {
		t.Fatalf("an alternate made the copy unsafe: %v", res.Baseline.NotReproduced)
	}
	if len(res.Baseline.Alternates) != 1 || res.Baseline.Alternates[0].Path != shared || res.Baseline.Alternates[0].Code != CodeAlternate {
		t.Errorf("alternates = %+v, want only %s", res.Baseline.Alternates, shared)
	}
	cp := filepath.Join(res.Dir, "work", "repos", "alpha")
	if b, _ := os.ReadFile(filepath.Join(cp, ".git", "objects", "info", "alternates")); !strings.Contains(string(b), shared) {
		t.Errorf("the alternate was removed from the copy: %q", b)
	}
}

func TestPrepareFillsTheModuleCacheOfTheRunFromTheOwnersDownloadCacheWithNoNetwork(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH")
	}
	e := newEnv(t, 2)
	// A module cache whose download folder holds one module, as a proxy.
	realMod := filepath.Join(e.base, "gomod")
	dl := filepath.Join(realMod, "cache", "download", "example.com", "m", "@v")
	writeFile(t, filepath.Join(dl, "list"), "v1.0.0\n")
	writeFile(t, filepath.Join(dl, "v1.0.0.info"), `{"Version":"v1.0.0","Time":"2020-01-01T00:00:00Z"}`)
	writeFile(t, filepath.Join(dl, "v1.0.0.mod"), "module example.com/m\n\ngo 1.20\n")
	zipPath := filepath.Join(dl, "v1.0.0.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for name, body := range map[string]string{"example.com/m@v1.0.0/go.mod": "module example.com/m\n\ngo 1.20\n", "example.com/m@v1.0.0/m.go": "package m\n"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	zw.Close()
	zf.Close()
	alpha := filepath.Join(e.code, "alpha")
	writeFile(t, filepath.Join(alpha, "go.mod"), "module example.com/app\n\ngo 1.20\n\nrequire example.com/m v1.0.0\n")
	// A second module that the cache does not hold: a warning, not a stop.
	writeFile(t, filepath.Join(alpha, "sub", "go.mod"), "module example.com/sub\n\ngo 1.20\n\nrequire example.com/missing v1.0.0\n")
	o := e.options()
	o.Repos = []string{alpha}
	o.RealGoModCache = realMod
	res := e.prepare(o)
	// go makes the module cache read-only; the temporary folder must be removable.
	t.Cleanup(func() { makeWritable(res.Dir) })
	if _, err := os.Stat(filepath.Join(res.Dir, "work", ".cache", "go", "mod", "example.com", "m@v1.0.0", "m.go")); err != nil {
		t.Errorf("the module is not in the module cache of the run: %v", err)
	}
	if len(res.Baseline.Warnings) != 1 {
		t.Errorf("warnings = %v, want one for the module that the cache lacks", res.Baseline.Warnings)
	}
	// The owner's cache was only read.
	if _, err := os.Stat(filepath.Join(realMod, "example.com")); err == nil {
		t.Errorf("a module was written into the owner's module cache folder")
	}
}

func TestACompareNamesAtMostTwentyChangedPaths(t *testing.T) {
	before := sourceSnapshot{Path: "/x", Entries: map[string]string{}}
	after := sourceSnapshot{Path: "/x", Entries: map[string]string{}}
	for i := 0; i < 100; i++ {
		after.Entries[filepath.Join("new", string(rune('a'+i%26)), string(rune('A'+i/26)))] = "h"
	}
	c := compareSnapshots(before, after)
	if c == nil || c.Added != 100 || len(c.Paths) != maxListed {
		t.Fatalf("change = %+v, want 100 added and %d paths named", c, maxListed)
	}
	if compareSnapshots(after, after) != nil {
		t.Errorf("equal snapshots differ")
	}
}
