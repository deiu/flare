package dryrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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

// Proof is the isolation proof.
type Proof struct {
	Pass     bool     `json:"pass"`
	Failures []string `json:"failures"`
	// Sources names what changed in each source repo that changed, capped.
	Sources []SourceChange `json:"sources"`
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
	// The proof comes first: the diff of a copy compares it with its source,
	// which means something only while the source is as prepare saw it.
	s.Isolation = proof(ctx, base, sb, realData)
	s.Repos = []RepoDiff{}
	for _, src := range base.Sources {
		if src.Copy != "" {
			s.Repos = append(s.Repos, diffCopy(src.Path, src.Copy))
		}
	}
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

// proof is the isolation proof: every entry of each source repo folder (the
// whole tree, .git and node_modules too) is as prepare saw it in sources.json,
// and the real database has no path of the run folder. It runs no git command,
// so a source repo's own config cannot start a program. It collects every
// failure; an error of the proof itself is a failure too, because a proof
// that could not run proves nothing.
func proof(ctx context.Context, base Baseline, sb sandbox, realData string) Proof {
	var fails []string
	changes := []SourceChange{}
	before, err := readSources(sb.dir)
	if err != nil {
		fails = append(fails, "sources.json cannot be read: "+err.Error())
	}
	snaps := map[string]sourceSnapshot{}
	for _, s := range before {
		snaps[s.Path] = s
	}
	for _, src := range base.Sources {
		prev, ok := snaps[src.Path]
		if !ok {
			if err == nil {
				fails = append(fails, fmt.Sprintf("sources.json has no snapshot of the source repo %s", src.Path))
			}
			continue
		}
		if c := compareSnapshots(prev, takeSnapshot(src.Path)); c != nil {
			changes = append(changes, *c)
			fails = append(fails, fmt.Sprintf("the source repo %s changed: %d added, %d removed, %d changed (first: %s)",
				src.Path, c.Added, c.Removed, c.Changed, strings.Join(c.Paths[:min(len(c.Paths), 3)], ", ")))
		}
	}
	dirs := []string{sb.dir}
	if r, err := filepath.EvalSymlinks(sb.dir); err == nil && r != sb.dir {
		dirs = append(dirs, r)
	}
	hits, err := mentionsRun(ctx, sb, filepath.Join(realData, "engine.db"), dirs)
	if err != nil {
		fails = append(fails, "the real database cannot be searched: "+err.Error())
	}
	fails = append(fails, hits...)
	return Proof{Pass: len(fails) == 0, Failures: append([]string{}, fails...), Sources: changes}
}

// cleanRemoves are the entries of a run folder that plain clean removes: the
// copies, the database copy with the owner's data, the engine copy, the caches,
// the temporary folder, and sources.json, which lists the owner's file names.
// The folder of the agent loses everything except its report files.
var cleanRemoves = []string{"data", "bin", "gocache", "tmp", "sources.json", "gitconfig"}

// cleanKeeps are the files of the agent's folder that clean keeps.
var cleanKeeps = map[string]bool{"report.md": true, "problems.json": true}

// makeWritable gives the owner write and search rights on every folder under
// p, so that RemoveAll can delete a tree with read-only folders, as the Go
// module cache has. It never follows a link.
func makeWritable(p string) {
	_ = filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			if fi, err := d.Info(); err == nil {
				_ = os.Chmod(q, fi.Mode().Perm()|0o700)
			}
		}
		return nil
	})
}

// removeTree deletes p, a folder of the run, whatever its modes.
func (s sandbox) removeTree(p string) error {
	if err := s.check(p); err != nil {
		return err
	}
	makeWritable(p)
	return os.RemoveAll(p)
}

// Clean removes the copies of a run and the copy of the database (with the
// engine copy and the caches), and with all the whole run folder. The report,
// problems, summary, baseline and prompt stay otherwise. It refuses a path
// that is not a run folder directly under <root>/runs that holds a
// baseline.json.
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
		makeWritable(sb.dir)
		return os.RemoveAll(sb.dir)
	}
	for _, d := range cleanRemoves {
		if err := sb.removeTree(filepath.Join(sb.dir, d)); err != nil {
			return err
		}
	}
	work := filepath.Join(sb.dir, "work")
	entries, err := os.ReadDir(work)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if cleanKeeps[e.Name()] {
			continue
		}
		if err := sb.removeTree(filepath.Join(work, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
