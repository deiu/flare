package dryrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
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
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{when: map[string]string{}, gone: map[string]bool{}, done: map[string]bool{}, findings: 2}
}

func (f *fakeEngine) scan(_ context.Context, _, dataDir, _ string) ([]byte, error) {
	f.dataDirs = append(f.dataDirs, dataDir)
	if f.err != nil {
		return nil, f.err
	}
	entries, _ := os.ReadDir(filepath.Join(filepath.Dir(dataDir), "repos"))
	out := finding.NewOutput()
	var th []things.Thing
	var done []things.Done
	for _, e := range entries {
		path := filepath.Join(filepath.Dir(dataDir), "repos", e.Name())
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
	if want := []string{filepath.Join(res.Dir, "repos")}; len(s.Folders) != 1 || s.Folders[0] != want[0] {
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
	want := []string{"mcp", "--no-sync", "--data", filepath.Join(res.Dir, "data")}
	if strings.Join(srv.Args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("args = %v, want %v", srv.Args, want)
	}
	if _, err := os.Stat(srv.Command); err != nil {
		t.Errorf("the engine copy is missing: %v", err)
	}
	p, err := os.ReadFile(filepath.Join(res.Dir, "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(p), "{{") {
		t.Errorf("a placeholder is left in the prompt: %s", p)
	}
	for _, s := range []string{res.Dir, filepath.Join(res.Dir, "repos"), filepath.Join(res.Dir, "report.md")} {
		if !strings.Contains(string(p), s) {
			t.Errorf("the prompt does not hold %s", s)
		}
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
		{"this week has none", []string{"this_week"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, 2)
			o := e.options()
			o.When = c.when
			res := e.prepare(o)
			entries, err := os.ReadDir(filepath.Join(res.Dir, "repos"))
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

func TestPrepareCopiesTheGivenReposAndSuffixesASecondOfTheSameName(t *testing.T) {
	e := newEnv(t, 2)
	other := makeRepo(t, filepath.Join(e.home, "work", "alpha"))
	o := e.options()
	o.Repos = []string{filepath.Join(e.code, "alpha"), other}
	res := e.prepare(o)
	for _, n := range []string{"alpha", "alpha-2"} {
		if _, err := os.Stat(filepath.Join(res.Dir, "repos", n, ".git")); err != nil {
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
			entries, _ := os.ReadDir(filepath.Join(res.Dir, "repos"))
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
	cp := filepath.Join(res.Dir, "repos", "alpha")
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
	for _, n := range res.Baseline.RemovedLinks {
		found = found || n.Code == CodeOutsideWT
	}
	if !found {
		t.Errorf("the dropped outside worktree is not recorded: %v", res.Baseline.RemovedLinks)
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

func TestPrepareRemovesALinkThatLeavesTheRunFolderAndRecordsIt(t *testing.T) {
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
	mk("../../../../../../../outside.txt", filepath.Join(alpha, "rel-out"))
	mk(outside, filepath.Join(alpha, "node_modules", "pkg", "deep-out"))
	mk("package-lock.json", filepath.Join(alpha, "rel-in"))
	mk("../../package-lock.json", filepath.Join(alpha, "node_modules", "pkg", "rel-in-deep"))

	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	cp := filepath.Join(res.Dir, "repos", "alpha")
	gone := []string{"abs-out", "abs-to-source", "rel-out", "node_modules/pkg/deep-out"}
	kept := []string{"rel-in", "node_modules/pkg/rel-in-deep"}
	for _, l := range gone {
		if _, err := os.Lstat(filepath.Join(cp, l)); err == nil {
			t.Errorf("%s is still in the copy", l)
		}
		recorded := false
		for _, n := range res.Baseline.RemovedLinks {
			recorded = recorded || (n.Path == l && n.Code == CodeLink)
		}
		if !recorded {
			t.Errorf("%s is not recorded in removed_links", l)
		}
	}
	for _, l := range kept {
		if _, err := os.Lstat(filepath.Join(cp, l)); err != nil {
			t.Errorf("%s stays inside the run folder and must stay: %v", l, err)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "private\n" {
		t.Errorf("the target of a removed link changed")
	}
}

func TestPrepareSetsAPushURLThatCannotWorkOnEveryRemote(t *testing.T) {
	e := newEnv(t, 2)
	alpha := filepath.Join(e.code, "alpha")
	gitIn(t, alpha, "remote", "add", "up.stream", "https://example.invalid/y.git")
	o := e.options()
	o.Repos = []string{alpha}
	res := e.prepare(o)
	cp := filepath.Join(res.Dir, "repos", "alpha")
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
	out, err := exec.Command("git", "-C", alpha, "config", "--get-regexp", "pushurl").CombinedOutput()
	if err == nil {
		t.Errorf("the source repo got a push URL: %s", out)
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
		{"a source repo got a commit", func(e *env, _ string) {
			gitIn(t, filepath.Join(e.code, "alpha"), "commit", "-q", "--allow-empty", "-m", "outside")
		}, true},
		{"a source repo got a new file", func(e *env, _ string) {
			writeFile(t, filepath.Join(e.code, "alpha", "new.txt"), "x\n")
		}, true},
		{"the real database names the run folder", func(e *env, run string) {
			db, err := edb.Open(filepath.Join(e.realData, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SaveSettings(edb.Settings{Folders: []string{e.code, filepath.Join(run, "repos")}}); err != nil {
				t.Fatal(err)
			}
			db.Close()
		}, true},
		{"the real saved scan names a copy", func(e *env, run string) {
			db, err := edb.Open(filepath.Join(e.realData, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SaveOutput([]byte(`{"things":[{"id":"repo|`+run+`/repos/alpha"}]}`), e.now); err != nil {
				t.Fatal(err)
			}
			db.Close()
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, 2)
			res := e.prepare(e.options())
			c.change(e, res.Dir)
			s, err := Finish(context.Background(), res.Dir, FinishOptions{Scan: e.fake.scan, Now: func() time.Time { return e.now }})
			if c.fail {
				if !errors.Is(err, ErrIsolation) || s.Isolation.Pass || len(s.Isolation.Failures) == 0 {
					t.Fatalf("err = %v, proof = %+v; want ErrIsolation with a failure", err, s.Isolation)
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
	res := e.prepare(o)
	if got := res.Baseline.Counts.Things["today"]; got != 2 {
		t.Fatalf("fixture: baseline today things = %d, want 2", got)
	}
	// The run fixes alpha (done), beta falls to later, and a change is made
	// in the copy of alpha.
	e.fake.done["alpha"] = true
	e.fake.gone["alpha"] = true
	e.fake.when["beta"] = "later"
	writeFile(t, filepath.Join(res.Dir, "repos", "alpha", "package-lock.json"), `{"fixed":true}`+"\n")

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
	if !strings.Contains(diffs["alpha"].DiffStat, "package-lock.json") || diffs["beta"].DiffStat != "" {
		t.Errorf("diffs = %+v, want a diff for alpha only", diffs)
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
	writeFile(t, filepath.Join(res.Dir, "report.md"), "report\n")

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
	for _, dir := range []string{stranger, notRun, e.root, e.base, filepath.Join(res.Dir, "repos"), res2.Dir} {
		if err := Clean(e.root, dir, true); !errors.Is(err, ErrNotARun) {
			t.Errorf("Clean(%s) err = %v, want ErrNotARun", dir, err)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("Clean(%s) removed it: %v", dir, err)
		}
	}

	if err := Clean(e.root, res.Dir, false); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"repos", "data", "bin"} {
		if _, err := os.Stat(filepath.Join(res.Dir, gone)); err == nil {
			t.Errorf("%s is still there after clean", gone)
		}
	}
	for _, kept := range []string{"report.md", "baseline.json", "prompt.md"} {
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

// TestExecScanPassesTheRunFoldersAndAcceptsExitCodeTwo uses a shell script as
// the engine: it records its arguments and answers like a scan with a failed
// area (exit 2, output still written).
func TestExecScanPassesTheRunFoldersAndAcceptsExitCodeTwo(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not on PATH")
	}
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	script := filepath.Join(dir, "engine")
	writeFile(t, script, "#!/bin/sh\necho \"$@\" > '"+args+"'\necho '{\"things\":[]}'\nexit $FAKE_EXIT\n")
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
	if strings.TrimSpace(string(got)) != "scan --no-sync --data "+data {
		t.Errorf("the engine got %q, want scan --no-sync --data <run data>", got)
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
