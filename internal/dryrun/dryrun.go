// Package dryrun prepares, judges and cleans a dry run: an agent fixes the
// urgent findings of a copy of the owner's repos with the Flare MCP tools,
// against a copy of the engine database, while the real repos and the real
// database stay as they are.
//
// The safety is the point. Every write goes through sandbox, which refuses a
// path outside the run folder; the real database is only read, through a
// read-only connection; a source repo is only read with git's optional locks
// off; and finish proves it afterwards.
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
	errBadWhenWords = errors.New("dryrun: unknown time word")
)

// DefaultRoot is the run root on the owner's Mac. It is outside the repo,
// because a run names the owner's repos.
func DefaultRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "flare-harness", "dryrun")
}

// ScanFunc runs `engine scan --no-sync --data dataDir` and returns its JSON.
type ScanFunc func(ctx context.Context, engine, dataDir, workDir string) ([]byte, error)

// Options are the settings of Prepare.
type Options struct {
	// Root is the run root; a run is <Root>/runs/<UTC time>.
	Root string
	// RealDataDir is the real engine data folder (read only).
	RealDataDir string
	// Home is the home folder; a repo that is it or above it is not copied.
	Home string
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
		Root:        DefaultRoot(),
		RealDataDir: engine.DefaultOptions().DataDir,
		Home:        home,
		When:        []string{"today"},
		Now:         time.Now,
		Scan:        ExecScan,
	}
}

// Source is one source repo of a run and the state that the isolation proof
// compares. Copy is empty when the repo was not reproduced.
type Source struct {
	Path   string `json:"path"`
	Copy   string `json:"copy,omitempty"`
	Head   string `json:"head"`
	Status string `json:"status"`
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
	Prepared   time.Time `json:"prepared"`
	RealData   string    `json:"real_data"`
	CopyMethod string    `json:"copy_method"`
	Sources    []Source  `json:"sources"`
	// NotReproduced are the repos that no copy holds, and the linked
	// worktrees that a copy had to drop.
	NotReproduced []Note       `json:"not_reproduced"`
	RemovedLinks  []Note       `json:"removed_links"`
	Counts        Counts       `json:"counts"`
	Things        []ThingState `json:"things"`
	Warnings      []string     `json:"warnings"`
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
// inside a chosen code folder of the real settings. Inside a chosen folder the
// installed app would scan the copies into the real database.
func checkRoot(root, realData string, folders []string) error {
	if inside(realData, root) {
		return fmt.Errorf("%w: it is the real engine data folder or inside it", ErrBadRoot)
	}
	for _, f := range folders {
		rf, err := resolvePath(f)
		if err != nil {
			return err
		}
		if inside(rf, root) || inside(f, root) {
			return fmt.Errorf("%w: it is inside a chosen code folder, so the app would scan the copies", ErrBadRoot)
		}
	}
	return nil
}

// Prepare makes a run folder and returns it. On an error it removes the run
// folder it made.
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
	real, err := readReal(realData)
	if err != nil {
		return res, err
	}
	if err := checkRoot(root, realData, real.Folders); err != nil {
		return res, err
	}
	sources := o.Repos
	if len(sources) == 0 {
		if real.Out == nil {
			return res, ErrNoSavedScan
		}
		sources = pickRepos(real.Things, o.When)
	}

	// The run folder. Mkdir refuses an existing one, so the database that
	// the settings write below reaches is always one that this call made.
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0o700); err != nil {
		return res, err
	}
	dir := filepath.Join(root, "runs", o.Now().UTC().Format("20060102T150405Z"))
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return res, fmt.Errorf("%w: %s", ErrRunExists, dir)
		}
		return res, err
	}
	sb := sandbox{dir: dir}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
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

	reposDir, dataDir, binDir := filepath.Join(dir, "repos"), filepath.Join(dir, "data"), filepath.Join(dir, "bin")
	for _, d := range []string{reposDir, dataDir, binDir} {
		if err := sb.mkdirAll(d); err != nil {
			return res, err
		}
	}
	// The copy of the database, with the settings of the run: agent access on
	// and the repos folder as the only code folder. The harness writes these
	// through internal/edb, never through `agent enable` or `folders set`,
	// which need a person at a terminal.
	dbPath := filepath.Join(dataDir, "engine.db")
	if err := copyDatabase(ctx, sb, filepath.Join(realData, "engine.db"), dbPath); err != nil {
		return res, fmt.Errorf("copy the database: %w", err)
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
	base := Baseline{Run: dir, Prepared: o.Now().UTC(), RealData: realData,
		NotReproduced: []Note{}, RemovedLinks: []Note{}, Warnings: []string{}}
	for _, s := range sources {
		r := c.copyOne(s)
		src := Source{Path: r.Source, Copy: r.Copy, Head: r.State.Head, Status: r.State.Status,
			RealFindings: -1, BaselineFindings: -1}
		if real.Out != nil {
			src.RealFindings = repoFindings(*real.Out, r.Source)
		}
		if r.NotReproduced != nil {
			base.NotReproduced = append(base.NotReproduced, *r.NotReproduced)
			warn("not reproduced: %s: %s", r.NotReproduced.Path, r.NotReproduced.Reason)
		}
		for _, n := range r.Removed {
			base.RemovedLinks = append(base.RemovedLinks, n)
			warn("removed from the copy: %s: %s", n.Path, n.Reason)
		}
		if r.HasState {
			base.Sources = append(base.Sources, src)
		}
	}
	base.CopyMethod = "apfs clone (cp -c)"
	if !c.clone {
		base.CopyMethod = "full copy (the file system has no clones)"
	}

	// The baseline scan is a recording one, so that finish can tell which
	// things the run made done.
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
	mcp := map[string]any{"mcpServers": map[string]any{"flare": map[string]any{
		"command": eng,
		"args":    []string{"mcp", "--no-sync", "--data", dataDir},
	}}}
	mb, err := json.MarshalIndent(mcp, "", "  ")
	if err != nil {
		return res, err
	}
	if err := sb.writeFile(filepath.Join(dir, "mcp.json"), append(mb, '\n'), 0o600); err != nil {
		return res, err
	}
	prompt := strings.NewReplacer("{{RUN}}", dir, "{{REPOS}}", reposDir, "{{REPORT}}", filepath.Join(dir, "report.md")).Replace(string(tmpl))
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

// ExecScan runs the engine of the run on the data folder of the run. Exit
// code 2 means that an area failed and the output is still written, as for
// the app. GOCACHE points into the run folder, so the Go call check that a
// scan may start writes no build cache outside it.
func ExecScan(ctx context.Context, engineBin, dataDir, workDir string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, engineBin, "scan", "--no-sync", "--data", dataDir)
	cmd.Dir = workDir
	cmd.Env = append(os.Environ(), "GOCACHE="+filepath.Join(workDir, "gocache"))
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
