// Package dryrun prepares, judges and cleans a dry run: an agent fixes the
// urgent findings of a copy of the owner's repos with the Flare MCP tools,
// against a copy of the engine database, while the real repos and the real
// database stay as they are.
//
// The layout of a run folder separates what the agent may write from what the
// harness runs or trusts. The agent works in <run>/work: the repo copies, its
// package caches and its two report files. Everything else is outside it
// (the engine in bin/, the database in data/, the settings and the proofs),
// so the agent cannot change a program that the harness starts or a file that
// the isolation proof reads.
//
// The safety is the point. Every write goes through sandbox, which refuses a
// path outside the run folder; the real database is only read, never in a way
// that creates a file (openReal); no git command runs in a source repo, and
// none that reads files runs in a copy; and finish proves afterwards that
// every entry of every source repo is as it was.
package dryrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

// Errors that a caller can test for.
var (
	ErrRunExists    = errors.New("dryrun: the run folder exists")
	ErrBadRoot      = errors.New("dryrun: the run root is not allowed")
	ErrNoPrompt     = errors.New("dryrun: the prompt template cannot be read")
	ErrNoEngine     = errors.New("dryrun: the engine binary cannot be read")
	ErrNotARun      = errors.New("dryrun: not a run folder")
	ErrIsolation    = errors.New("dryrun: the isolation proof failed")
	ErrScanFailed   = errors.New("dryrun: the engine scan failed")
	ErrNoSavedScan  = errors.New("dryrun: the real database has no saved scan to pick repos from; give --repo")
	ErrNoRepos      = errors.New("dryrun: no repo was picked, so a run would have nothing to fix; give --repo or another --when")
	errBadWhenWords = errors.New("dryrun: unknown time word")
)

// DefaultRoot is the run root on the owner's Mac. It is outside the repo,
// because a run names the owner's repos, and its path has no space, so that
// no command of an agent needs to quote it.
func DefaultRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".flare-dry-run")
}

// ScanFunc runs `engine scan --frozen-feed --notify --data dataDir` and returns
// its JSON. The feed is frozen so that no request goes to the feed host (R623)
// and every scan reads the same records.
type ScanFunc func(ctx context.Context, engine, dataDir, workDir string) ([]byte, error)

// Options are the settings of Prepare.
type Options struct {
	// Root is the run root; a run is <Root>/runs/<UTC time>.
	Root string
	// RealDataDir is the real engine data folder (read only).
	RealDataDir string
	// Home is the home folder; a repo that is it or above it is not copied.
	Home string
	// RealGoModCache is the module cache of the owner's Go (go env
	// GOMODCACHE). Prepare reads its cache/download folder, never writes it,
	// to fill the module cache of the run with no network. Empty skips that.
	RealGoModCache string
	// GitIdentity returns the user.name and user.email of the owner's global
	// git config, which the run's own global config holds so that commits
	// look normal. Nil means no identity.
	GitIdentity func(context.Context) (name, email string)
	// Engine is the engine binary that the run copies to bin/flare-engine.
	Engine string
	// PromptPath is the prompt template.
	PromptPath string
	// Repos are explicit source repos; when empty the repos of the repo things
	// of the real saved scan are used.
	Repos []string
	// When are the time words (today, this_week, later) of the things to pick.
	When []string
	Now  func() time.Time
	Scan ScanFunc
	// Warn receives each warning as it happens; Prepare also returns them.
	Warn func(string)
}

// DefaultOptions returns the options of a run on the owner's Mac.
func DefaultOptions() Options {
	home, _ := os.UserHomeDir()
	return Options{
		Root:           DefaultRoot(),
		RealDataDir:    engine.DefaultOptions().DataDir,
		Home:           home,
		RealGoModCache: goEnv("GOMODCACHE"),
		GitIdentity:    globalGitIdentity,
		When:           []string{"today"},
		Now:            time.Now,
		Scan:           ExecScan,
	}
}

// Source is one source repo of a run. Its HEAD is only information; the
// isolation proof compares every entry of the folder (sources.json). Copy is
// empty when the repo was not reproduced.
type Source struct {
	Path string `json:"path"`
	Copy string `json:"copy,omitempty"`
	Head string `json:"head"`
	// RealFindings and BaselineFindings are the package findings of the repo
	// in the real saved scan and of its copy in the baseline scan; -1 when
	// the real saved scan was not there.
	RealFindings     int `json:"real_findings"`
	BaselineFindings int `json:"baseline_findings"`
}

// ThingState is one update of a scan.
type ThingState struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	When string `json:"when"`
}

// Baseline is baseline.json: what prepare saw.
type Baseline struct {
	Run        string    `json:"run"`
	Root       string    `json:"root"`
	Prepared   time.Time `json:"prepared"`
	RealData   string    `json:"real_data"`
	CopyMethod string    `json:"copy_method"`
	Sources    []Source  `json:"sources"`
	// NotReproduced are the repos that no copy holds.
	NotReproduced []Note `json:"not_reproduced"`
	// Removed are the linked worktrees that a copy had to drop. Rewritten
	// are the absolute links into a source that now point into its copy.
	// Alternates are the object stores outside the run that a copied repo
	// borrows from (git only reads them).
	Removed    []Note       `json:"removed"`
	Rewritten  []Note       `json:"rewritten_links"`
	Alternates []Note       `json:"alternates"`
	Counts     Counts       `json:"counts"`
	Things     []ThingState `json:"things"`
	Warnings   []string     `json:"warnings"`
}

// Result is what Prepare returns.
type Result struct {
	Dir      string
	Baseline Baseline
}

// whenWords are the time words of a thing (`when` in the scan output).
var whenWords = map[string]bool{"today": true, "this_week": true, "later": true}

func (o *Options) check() error {
	switch {
	case o.Root == "" || o.RealDataDir == "" || o.Home == "" || o.Engine == "" || o.PromptPath == "":
		return errors.New("dryrun: the root, the real data folder, the home folder, the engine and the prompt must be set")
	case o.Now == nil || o.Scan == nil:
		return errors.New("dryrun: the clock and the scan function must be set")
	}
	for _, w := range o.When {
		if !whenWords[w] {
			return fmt.Errorf("%w %q", errBadWhenWords, w)
		}
	}
	return nil
}

// checkRoot refuses a run root that is the real data folder or inside it, or
// that the engine's walk would enter from a chosen code folder of the real
// settings: the installed app would then scan the copies into the real
// database. A root that the walk never enters is allowed: it is below a path
// that the walk skips from the chosen folder (the app data, the trash and the
// cloud folders of the home, which inventory.Folders.SkipPaths gives), so the
// walk has the same rule as the engine's.
func checkRoot(root, realData, home string, folders []string) error {
	if err := checkRootData(root, realData); err != nil {
		return err
	}
	f := inventory.ResolveFolders(folders).SkipHomeData(home)
	skips := f.SkipPaths()
	for _, chosen := range f.All() {
		rc, err := resolvePath(chosen)
		if err != nil {
			return err
		}
		if !inside(rc, root) {
			continue
		}
		entered := true
		for _, s := range skips {
			if s != rc && inside(rc, s) && inside(s, root) {
				entered = false
			}
		}
		if entered {
			return fmt.Errorf("%w: it is inside the chosen code folder %s, so the app would scan the copies; use --root", ErrBadRoot, rc)
		}
	}
	return nil
}

// checkRootData is the part of checkRoot that needs no setting of the real
// database, so that it runs before any folder is made.
func checkRootData(root, realData string) error {
	if inside(realData, root) {
		return fmt.Errorf("%w: it is the real engine data folder or inside it", ErrBadRoot)
	}
	return nil
}

// missingDirs returns the folders from p upward that do not exist, deepest
// first, so that a failed prepare can remove the ones it made.
func missingDirs(p string) []string {
	var out []string
	for {
		if _, err := os.Lstat(p); err == nil {
			return out
		}
		out = append(out, p)
		parent := filepath.Dir(p)
		if parent == p {
			return out
		}
		p = parent
	}
}

// Prepare makes a run folder and returns it. On an error it removes the run
// folder it made, and the root folders that it made.
func Prepare(ctx context.Context, o Options) (res Result, err error) {
	if err := o.check(); err != nil {
		return res, err
	}
	tmpl, err := os.ReadFile(o.PromptPath)
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrNoPrompt, err)
	}
	engBytes, err := os.ReadFile(o.Engine)
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrNoEngine, err)
	}
	root, err := resolvePath(o.Root)
	if err != nil {
		return res, err
	}
	realData, err := resolvePath(o.RealDataDir)
	if err != nil {
		return res, err
	}
	home, err := resolvePath(o.Home)
	if err != nil {
		return res, err
	}
	realDB := filepath.Join(realData, "engine.db")
	if _, err := os.Stat(realDB); err != nil {
		return res, ErrNoRealDatabase
	}
	if err := checkRootData(root, realData); err != nil {
		return res, err
	}

	// The run folder. Mkdir refuses an existing one, so the database that
	// the settings write below reaches is always one that this call made.
	// The chosen code folders are read from the copy of the database, which
	// needs the run folder, so the check of the root against them comes
	// after the copy and removes what this call made when it refuses.
	made := missingDirs(filepath.Join(root, "runs"))
	removeMade := func() {
		for _, d := range made {
			_ = os.Remove(d)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0o700); err != nil {
		removeMade()
		return res, err
	}
	dir := filepath.Join(root, "runs", o.Now().UTC().Format("20060102T150405Z"))
	if err := os.Mkdir(dir, 0o700); err != nil {
		removeMade()
		if errors.Is(err, os.ErrExist) {
			return res, fmt.Errorf("%w: %s", ErrRunExists, dir)
		}
		return res, err
	}
	sb := sandbox{dir: dir}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
			removeMade()
		}
	}()

	var warnings []string
	warn := func(format string, args ...any) {
		w := fmt.Sprintf(format, args...)
		warnings = append(warnings, w)
		if o.Warn != nil {
			o.Warn(w)
		}
	}

	// work is the folder of the agent. Nothing that the harness runs or
	// trusts is in it.
	work := filepath.Join(dir, "work")
	reposDir, dataDir, binDir := filepath.Join(work, "repos"), filepath.Join(dir, "data"), filepath.Join(dir, "bin")
	tmpDir, goCache := filepath.Join(dir, "tmp"), filepath.Join(dir, "gocache")
	modCache := filepath.Join(work, ".cache", "go", "mod")
	for _, d := range []string{reposDir, dataDir, binDir, tmpDir, goCache, modCache} {
		if err := sb.mkdirAll(d); err != nil {
			return res, err
		}
	}
	// The copy of the database, with the settings of the run: agent access on
	// and the repos folder as the only code folder. The harness writes these
	// through internal/edb, never through `agent enable` or `folders set`,
	// which need a person at a terminal.
	dbPath := filepath.Join(dataDir, "engine.db")
	if err := copyDatabase(ctx, sb, realDB, dbPath); err != nil {
		return res, fmt.Errorf("copy the database: %w", err)
	}
	real, err := readCopy(dbPath)
	if err != nil {
		return res, fmt.Errorf("read the database copy: %w", err)
	}
	if err := checkRoot(root, realData, home, real.Folders); err != nil {
		return res, err
	}
	sources := o.Repos
	if len(sources) == 0 {
		if real.Out == nil {
			return res, ErrNoSavedScan
		}
		sources = pickRepos(real.Things, o.When)
	}
	if len(sources) == 0 {
		return res, ErrNoRepos
	}
	settings := edb.Settings{AgentAccess: true, AgentAccessSince: o.Now(), Folders: []string{reposDir}}
	if err := sandboxDatabase(ctx, sb, dbPath, settings); err != nil {
		return res, fmt.Errorf("prepare the database copy: %w", err)
	}
	eng := filepath.Join(binDir, "flare-engine")
	if err := sb.writeFile(eng, engBytes, 0o755); err != nil {
		return res, err
	}

	c := &copier{ctx: ctx, sb: sb, home: home, data: realData, repos: reposDir,
		used: map[string]bool{}, clone: true, warn: warn}
	base := Baseline{Run: dir, Root: root, Prepared: o.Now().UTC(), RealData: realData,
		NotReproduced: []Note{}, Removed: []Note{}, Rewritten: []Note{}, Alternates: []Note{}, Warnings: []string{}}
	var pairs []pathPair
	for _, s := range sources {
		r := c.copyOne(s)
		src := Source{Path: r.Source, Copy: r.Copy, Head: r.Head, RealFindings: -1, BaselineFindings: -1}
		if real.Out != nil {
			src.RealFindings = repoFindings(*real.Out, r.Source)
		}
		if r.NotReproduced != nil {
			base.NotReproduced = append(base.NotReproduced, *r.NotReproduced)
			warn("not reproduced: %s: %s", r.NotReproduced.Path, r.NotReproduced.Reason)
		}
		for _, n := range r.Removed {
			base.Removed = append(base.Removed, n)
			warn("removed from the copy: %s: %s", n.Path, n.Reason)
		}
		base.Rewritten = append(base.Rewritten, r.Rewritten...)
		base.Alternates = append(base.Alternates, r.Alternates...)
		for _, n := range r.Alternates {
			warn("kept in the copy: %s: %s", n.Path, n.Reason)
		}
		if r.Copy != "" {
			pairs = append(pairs, pathPair{Src: r.Source, Dst: r.Copy})
			for _, w := range seedGoModules(ctx, o.RealGoModCache, r.Copy, runEnv{Tmp: tmpDir, GoCache: goCache, ModCache: modCache}) {
				warn("%s", w)
			}
		}
		if r.HasState {
			base.Sources = append(base.Sources, src)
		}
	}
	base.CopyMethod = "apfs clone (cp -c)"
	if !c.clone {
		base.CopyMethod = "full copy (the file system has no clones)"
	}
	if err := writeSources(sb, c.snaps); err != nil {
		return res, err
	}
	// The owner's hides apply to the copies as to the real repos.
	if err := rewriteOwnerPaths(ctx, dbPath, pairs); err != nil {
		return res, fmt.Errorf("rewrite the repo paths of the owner's marks: %w", err)
	}
	if err := writeGitConfig(ctx, sb, filepath.Join(dir, "gitconfig"), o.GitIdentity); err != nil {
		return res, err
	}

	// The baseline scan is a recording one, so that finish can tell which
	// things the run made done. It runs with the frozen feed, which sends no
	// request and still covers the Mac as after a sync that found nothing
	// newer: the baseline and every later scan read the same records, so a
	// thing that leaves left because of the agent's change, and plain
	// --no-sync would keep it as not checked.
	out, err := o.Scan(ctx, eng, dataDir, dir)
	if err != nil {
		return res, err
	}
	so, th, err := decodeOutput(out)
	if err != nil {
		return res, fmt.Errorf("the baseline scan output cannot be read: %w", err)
	}
	var done []things.Done
	_ = json.Unmarshal(so.Done, &done)
	base.Counts = countsOf(so, th, done)
	base.Things = thingStates(th)
	for i := range base.Sources {
		s := &base.Sources[i]
		if s.Copy == "" {
			continue
		}
		s.BaselineFindings = repoFindings(so, s.Copy)
		if s.RealFindings >= 0 && s.RealFindings != s.BaselineFindings {
			warn("%s: the copy has %d finding(s) in the baseline scan, the real saved scan has %d (the saved scan may come from an older engine)",
				s.Path, s.BaselineFindings, s.RealFindings)
		}
	}
	// The MCP server of the agent runs outside the agent's sandbox, with the
	// same folders for temporary files and caches as the scans of the harness.
	mcp := map[string]any{"mcpServers": map[string]any{"flare": map[string]any{
		"command": eng,
		"args":    []string{"mcp", "--frozen-feed", "--data", dataDir},
		"env":     engineEnv(dir),
	}}}
	mb, err := json.MarshalIndent(mcp, "", "  ")
	if err != nil {
		return res, err
	}
	if err := sb.writeFile(filepath.Join(dir, "mcp.json"), append(mb, '\n'), 0o600); err != nil {
		return res, err
	}
	// The agent sees only the work folder, so that is {{RUN}} for it.
	prompt := strings.NewReplacer("{{RUN}}", work, "{{REPOS}}", reposDir, "{{REPORT}}", filepath.Join(work, "report.md")).Replace(string(tmpl))
	if err := sb.writeFile(filepath.Join(dir, "prompt.md"), []byte(prompt), 0o600); err != nil {
		return res, err
	}
	base.Warnings = append(base.Warnings, warnings...)
	if err := writeJSON(sb, filepath.Join(dir, "baseline.json"), base); err != nil {
		return res, err
	}
	return Result{Dir: dir, Baseline: base}, nil
}

func writeJSON(sb sandbox, path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return sb.writeFile(path, append(b, '\n'), 0o600)
}

func thingStates(th []things.Thing) []ThingState {
	s := make([]ThingState, 0, len(th))
	for _, t := range th {
		s = append(s, ThingState{ID: t.ID, Kind: t.Kind, Name: t.Name, When: t.When})
	}
	return s
}

// pickRepos returns the repo folders of the repo things of the saved scan
// whose time word is in when, sorted so that two runs pick in the same order.
func pickRepos(th []things.Thing, when []string) []string {
	want := map[string]bool{}
	for _, w := range when {
		want[w] = true
	}
	seen := map[string]bool{}
	var repos []string
	for _, t := range th {
		p, ok := strings.CutPrefix(t.ID, "repo|")
		if t.Kind != things.KindRepo || !ok || !want[t.When] || seen[p] {
			continue
		}
		seen[p] = true
		repos = append(repos, p)
	}
	sort.Strings(repos)
	return repos
}

// engineEnv is the environment that every engine run of the harness gets,
// beyond the process environment: the scans of prepare and finish and the MCP
// server of the agent. The engine's Docker scan writes and deletes
// flare-image-*.tar in the temporary folder, which must not be the temporary
// folder of the installed app. The Go call check builds into GOCACHE, and it
// reads the same module cache that the agent's `go get` fills, so that it
// sees the agent's new modules as it would on a real Mac.
func engineEnv(runDir string) map[string]string {
	return map[string]string{
		"TMPDIR":     filepath.Join(runDir, "tmp"),
		"GOCACHE":    filepath.Join(runDir, "gocache"),
		"GOMODCACHE": filepath.Join(runDir, "work", ".cache", "go", "mod"),
	}
}

// ExecScan runs the engine of the run on the data folder of the run, with
// engineEnv. Exit code 2 means that an area failed and the output is still
// written, as for the app. The scan uses the frozen feed (--frozen-feed): it
// sends no request (R623), and unlike --no-sync it covers what it scanned, so
// that a thing which left is done and not "not checked" (ruling R640). The
// scan records (--notify), as the app's scans do:
// without it the engine saves no things, so the baseline would leave the
// copy with no stored things, the agent's flare_scan (never a recording one,
// R39) would find nothing done, and neither would finish (ruling R640). The
// notifications that it records as sent are in the copy only.
func ExecScan(ctx context.Context, engineBin, dataDir, workDir string) ([]byte, error) {
	env := engineEnv(workDir)
	sb := sandbox{dir: workDir}
	for _, k := range []string{"TMPDIR", "GOCACHE"} {
		if err := sb.mkdirAll(env[k]); err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, engineBin, "scan", "--frozen-feed", "--notify", "--data", dataDir)
	cmd.Dir = workDir
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 2 {
		err = nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v: %s", ErrScanFailed, err, strings.TrimSpace(tail(errb.String())))
	}
	return out.Bytes(), nil
}

func tail(s string) string {
	if len(s) > 2000 {
		return s[len(s)-2000:]
	}
	return s
}
