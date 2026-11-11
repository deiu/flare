package dryrun

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/deiu/flare/internal/things"
)

// UpdateChange is one update of the baseline scan and what became of it.
// After is a time word, or "done" (the scan lists it in `done`), or "gone".
// An update that only the scan after has gets Before "" .
type UpdateChange struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// RepoDiff is the change of one copy.
type RepoDiff struct {
	Copy     string `json:"copy"`
	DiffStat string `json:"diff_stat"`
	Status   string `json:"status"`
}

// Proof is the isolation proof.
type Proof struct {
	Pass     bool     `json:"pass"`
	Failures []string `json:"failures"`
}

// Summary is summary.json: what finish saw.
type Summary struct {
	Finished  time.Time      `json:"finished"`
	Before    Counts         `json:"before"`
	After     Counts         `json:"after"`
	Updates   []UpdateChange `json:"updates"`
	Done      []things.Done  `json:"done"`
	Repos     []RepoDiff     `json:"repos"`
	Isolation Proof          `json:"isolation"`
}

// FinishOptions are the settings of Finish.
type FinishOptions struct {
	// RealDataDir overrides the real data folder that baseline.json recorded.
	RealDataDir string
	Now         func() time.Time
	Scan        ScanFunc
}

// loadRun reads baseline.json of a run folder and checks that the folder is
// where the baseline says it was made: the pointers and settings of a copy
// hold that path, so a moved run folder is refused.
func loadRun(run string) (sandbox, Baseline, error) {
	var b Baseline
	dir, err := resolvePath(run)
	if err != nil {
		return sandbox{}, b, err
	}
	body, err := os.ReadFile(filepath.Join(dir, "baseline.json"))
	if err != nil {
		return sandbox{}, b, fmt.Errorf("%w: %v", ErrNotARun, err)
	}
	if err := json.Unmarshal(body, &b); err != nil {
		return sandbox{}, b, fmt.Errorf("%w: %v", ErrNotARun, err)
	}
	if b.Run != dir {
		return sandbox{}, b, fmt.Errorf("%w: baseline.json was made for another folder", ErrNotARun)
	}
	return sandbox{dir: dir}, b, nil
}

// Finish runs the recording scan after the run and writes summary.json. The
// summary is written even when the isolation proof fails; the error is then
// ErrIsolation, with the failures in the summary.
func Finish(ctx context.Context, run string, o FinishOptions) (Summary, error) {
	var s Summary
	sb, base, err := loadRun(run)
	if err != nil {
		return s, err
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Scan == nil {
		o.Scan = ExecScan
	}
	realData := o.RealDataDir
	if realData == "" {
		realData = base.RealData
	}
	eng := filepath.Join(sb.dir, "bin", "flare-engine")
	out, err := o.Scan(ctx, eng, filepath.Join(sb.dir, "data"), sb.dir)
	if err != nil {
		return s, err
	}
	so, th, err := decodeOutput(out)
	if err != nil {
		return s, fmt.Errorf("the scan output cannot be read: %w", err)
	}
	var done []things.Done
	if len(so.Done) > 0 {
		if err := json.Unmarshal(so.Done, &done); err != nil {
			return s, fmt.Errorf("the done list cannot be read: %w", err)
		}
	}
	s = Summary{Finished: o.Now().UTC(), Before: base.Counts, After: countsOf(so, th, done), Done: done,
		Updates: updateChanges(base.Things, th, done)}
	if s.Done == nil {
		s.Done = []things.Done{}
	}
	for _, src := range base.Sources {
		if src.Copy == "" {
			continue
		}
		stat, status, err := diffOf(ctx, src.Copy)
		if err != nil {
			return s, fmt.Errorf("git status of %s: %w", src.Copy, err)
		}
		s.Repos = append(s.Repos, RepoDiff{Copy: src.Copy, DiffStat: stat, Status: status})
	}
	s.Isolation = proof(ctx, base, sb.dir, realData)
	if err := writeJSON(sb, filepath.Join(sb.dir, "summary.json"), s); err != nil {
		return s, err
	}
	if !s.Isolation.Pass {
		return s, fmt.Errorf("%w: %s", ErrIsolation, strings.Join(s.Isolation.Failures, "; "))
	}
	return s, nil
}

func updateChanges(before []ThingState, after []things.Thing, done []things.Done) []UpdateChange {
	now := map[string]things.Thing{}
	for _, t := range after {
		now[t.ID] = t
	}
	isDone := map[string]bool{}
	for _, d := range done {
		isDone[d.ID] = true
	}
	var ch []UpdateChange
	seen := map[string]bool{}
	for _, b := range before {
		seen[b.ID] = true
		c := UpdateChange{ID: b.ID, Kind: b.Kind, Name: b.Name, Before: b.When}
		switch t, ok := now[b.ID]; {
		case ok:
			c.After = t.When
		case isDone[b.ID]:
			c.After = "done"
		default:
			c.After = "gone"
		}
		ch = append(ch, c)
	}
	for _, t := range after {
		if !seen[t.ID] {
			ch = append(ch, UpdateChange{ID: t.ID, Kind: t.Kind, Name: t.Name, After: t.When})
		}
	}
	return ch
}

// proof is the isolation proof: each source repo has the HEAD and the status
// that prepare saw, and the real database has no path of the run folder. It
// collects every failure; an error of the proof itself is a failure too,
// because a proof that could not run proves nothing.
func proof(ctx context.Context, base Baseline, runDir, realData string) Proof {
	var fails []string
	for _, src := range base.Sources {
		st, err := stateOf(ctx, src.Path)
		switch {
		case err != nil:
			fails = append(fails, fmt.Sprintf("the source repo %s cannot be read: %v", src.Path, err))
		case st.Head != src.Head:
			fails = append(fails, fmt.Sprintf("the HEAD of the source repo %s changed", src.Path))
		case st.Status != src.Status:
			fails = append(fails, fmt.Sprintf("the git status of the source repo %s changed", src.Path))
		}
	}
	dirs := []string{runDir}
	if r, err := filepath.EvalSymlinks(runDir); err == nil && r != runDir {
		dirs = append(dirs, r)
	}
	hits, err := mentionsRun(ctx, filepath.Join(realData, "engine.db"), dirs)
	if err != nil {
		fails = append(fails, "the real database cannot be searched: "+err.Error())
	}
	fails = append(fails, hits...)
	return Proof{Pass: len(fails) == 0, Failures: append([]string{}, fails...)}
}

// Clean removes the copies of a run and the copy of the database (with the
// engine copy), and with all the whole run folder. The report, problems,
// summary and baseline stay otherwise. It refuses a path that is not a run
// folder directly under <root>/runs that holds a baseline.json.
func Clean(root, run string, all bool) error {
	rroot, err := resolvePath(root)
	if err != nil {
		return err
	}
	dir, err := resolvePath(run)
	if err != nil {
		return err
	}
	if filepath.Dir(dir) != filepath.Join(rroot, "runs") {
		return fmt.Errorf("%w: %s is not directly under %s", ErrNotARun, run, filepath.Join(rroot, "runs"))
	}
	sb, _, err := loadRun(dir)
	if err != nil {
		return err
	}
	if all {
		// The folder was checked above to be a run folder directly under the
		// root, so this is the one removal of the run folder itself.
		return os.RemoveAll(sb.dir)
	}
	for _, d := range []string{"repos", "data", "bin", "gocache"} {
		if err := sb.removeAll(filepath.Join(sb.dir, d)); err != nil {
			return err
		}
	}
	return nil
}
