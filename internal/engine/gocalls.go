package engine

// This file holds the Go call check of a scan (engine design 5.3): for each
// Go module with findings that a "not called" answer could lower, it learns
// whether the module calls the vulnerable functions, and sets
// DepInfo.GoCalled on those matches before the findings are built.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/modfile"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/gocall"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// goCallCheck, goLookPath and goCallClock are gocall.Check, exec.LookPath and
// time.Now. Tests replace them: to count the checks, to run without a go
// command, and to spend the time budget without waiting.
var (
	goCallCheck = gocall.Check
	goLookPath  = exec.LookPath
	goCallClock = time.Now
)

// The limits of the Go call check (ruling R38). A child may run 2 minutes,
// so a Mac with many Go modules could hold engine.lock for a long time; the
// budget is the child time that one scan may spend, and the modules it does
// not reach are checked by the next scans. A failed check that did not time
// out is run again after a day, because its cause (a dependency not yet in
// the module cache, a build error) can go away with no change to go.mod.
// A "not called" answer is checked again after a week, because the code may
// start to call the function with no change to go.mod either.
const (
	goCallBudgetUser       = 4 * time.Minute
	goCallBudgetBackground = 2 * time.Minute
	goCallRetryFailed      = 24 * time.Hour
	goCallRecheckNotCalled = 7 * 24 * time.Hour
)

// goModule is one Go module to check: the records it has lowerable matches
// for, and how many such matches.
type goModule struct {
	path  string // the go.mod
	recs  map[string]feed.Record
	count int
}

// applyGoCalls sets DepInfo.GoCalled on the matches of ms that the Go call
// check has a result for, and returns a not checked entry for each go.mod
// whose check failed. A match without a result keeps a nil GoCalled, and so
// its normal tier: missing data never lowers urgency (engine design 5.3,
// doubt-means-not-sure).
//
// Only matches that a "not called" answer could lower are checked (ruling
// R38): goCallLowerable. The check needs the go command; without it there is
// no call data and no error, because a Mac without Go is normal. A module is
// checked again only when its fingerprint changed or its stored result is
// old (goCallFresh). The modules with the most lowerable matches go first,
// one after another, because each child may use 256 MiB, until the time
// budget is spent.
//
// A failed check adds no line to Output.Errors: the check only lowers
// urgency, so its failure leaves every finding complete at its normal tier,
// and an error line would make the scan exit as if an area had failed. Only
// a database error or a cancelled scan returns an error.
func applyGoCalls(ctx context.Context, o Options, db *edb.DB, ms []match.Match, sig map[string]feed.Signal, now time.Time) ([]inventory.NotChecked, error) {
	goPath, err := goLookPath("go")
	if err != nil {
		return nil, nil
	}
	goID, err := goIdentity(goPath)
	if err != nil {
		return nil, nil
	}

	byPath := map[string]*goModule{}
	for _, m := range ms {
		if !goCallCheckable(m) || !goCallLowerable(m, sig) {
			continue
		}
		mod := byPath[m.Component.Location.Path]
		if mod == nil {
			mod = &goModule{path: m.Component.Location.Path, recs: map[string]feed.Record{}}
			byPath[mod.path] = mod
		}
		mod.recs[m.Record.ID] = m.Record
		mod.count++
	}
	mods := slices.SortedFunc(maps.Values(byPath), func(a, b *goModule) int {
		return cmp.Or(cmp.Compare(b.count, a.count), strings.Compare(a.path, b.path))
	})

	budget := goCallBudgetUser
	if o.Background {
		budget = goCallBudgetBackground
	}
	var spent time.Duration
	var nc []inventory.NotChecked
	results := map[string]map[string]bool{}
	for _, mod := range mods {
		r, run, err := goCallStored(db, mod, goID, now)
		if err != nil {
			return nil, err
		}
		if run {
			if spent >= budget {
				continue
			}
			var used time.Duration
			r, used, err = goCallRun(ctx, o, db, mod, r.Fingerprint, budget-spent, now)
			spent += used
			if err != nil {
				return nil, err
			}
		}
		if r.Failed {
			nc = append(nc, inventory.NotChecked{
				Kind: inventory.KindPackage, Name: goModulePath(mod.path),
				Location: mod.path, Reason: inventory.ReasonGoCallCheckFailed,
			})
		}
		results[mod.path] = r.Called
	}
	setGoCalled(ms, results)
	return nc, nil
}

// goCallStored returns the stored result of mod when it can be used, else a
// result that holds only the fingerprint, and true: the check must run.
func goCallStored(db *edb.DB, mod *goModule, goID string, now time.Time) (edb.GoCalls, bool, error) {
	fp, err := goCallFingerprint(mod.path, goID, mod.recs)
	if err != nil {
		// A go.mod that cannot be read now cannot be checked either: no
		// data, and nothing to run.
		return edb.GoCalls{}, false, nil
	}
	stored, ok, err := db.GoCalls(mod.path)
	if err != nil {
		return edb.GoCalls{}, false, err
	}
	if ok && stored.Fingerprint == fp && goCallFresh(stored, now) {
		return stored, false, nil
	}
	return edb.GoCalls{Fingerprint: fp}, true, nil
}

// goCallFresh says whether a stored result with an unchanged fingerprint can
// still be used: a timeout waits for a change, another failure waits a day,
// and a result with a "not called" answer is good for a week.
func goCallFresh(r edb.GoCalls, now time.Time) bool {
	age := now.Sub(r.CheckedAt)
	switch {
	case r.Failed && r.Timeout:
		return true
	case r.Failed:
		return age < goCallRetryFailed
	case slices.Contains(slices.Collect(maps.Values(r.Called)), false):
		return age < goCallRecheckNotCalled
	}
	return true
}

// goCallRun runs the check of mod with at most left of child time, stores
// its result and returns it with the time it used. A check that tells
// nothing about the module stores nothing and gives no data: a child that
// is not there, or the end of the scan's time budget.
func goCallRun(ctx context.Context, o Options, db *edb.DB, mod *goModule, fp string, left time.Duration, now time.Time) (edb.GoCalls, time.Duration, error) {
	tmp := filepath.Join(o.DataDir, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return edb.GoCalls{}, 0, err
	}
	recs := make([]feed.Record, 0, len(mod.recs))
	for _, id := range slices.Sorted(maps.Keys(mod.recs)) {
		recs = append(recs, mod.recs[id])
	}
	bctx, cancel := context.WithTimeout(ctx, left)
	defer cancel()
	start := goCallClock()
	res, cerr := goCallCheck(bctx, filepath.Dir(mod.path), recs, tmp)
	used := goCallClock().Sub(start)
	// A cancelled scan stores nothing: its failure says nothing about the
	// module.
	if err := ctx.Err(); err != nil {
		return edb.GoCalls{}, used, err
	}
	r := edb.GoCalls{Fingerprint: fp, CheckedAt: now}
	switch {
	case cerr == nil:
		r.Called = make(map[string]bool, len(res))
		for k, v := range res {
			r.Called[goCallKey(k.ID, k.Module)] = v
		}
	case errors.Is(cerr, gocall.ErrChildUnavailable):
		return edb.GoCalls{}, used, nil
	case errors.Is(cerr, gocall.ErrTimeout):
		r.Failed, r.Timeout = true, true
	case bctx.Err() != nil:
		return edb.GoCalls{}, used, nil
	default:
		r.Failed = true
	}
	if err := db.SaveGoCalls(mod.path, r); err != nil {
		return edb.GoCalls{}, used, err
	}
	return r, used, nil
}

// goCallKey is the key of one result in edb.GoCalls.Called: a record ID and
// the module that holds the vulnerable code. IDs have no spaces.
func goCallKey(id, module string) string {
	return id + " " + module
}

// setGoCalled sets GoCalled on each match that has a result in results (by
// go.mod, then key), and on its twins. A twin is another match of the same
// component and version whose record shares an ID or alias with a record
// that has a result, such as the GHSA record of the same CVE, which has no
// import paths. Build merges the twins into one finding and keeps one of
// them, often the twin, so without its value the result would be lost. When
// twins disagree, "called" wins, because a wrong "not called" lowers a real
// finding.
func setGoCalled(ms []match.Match, results map[string]map[string]bool) {
	type place struct{ mod, name, version string }
	direct := make([]*bool, len(ms))
	byAlias := map[place]map[string]bool{}
	for i, m := range ms {
		if !goModDependency(m.Component) {
			continue
		}
		v, ok := results[m.Component.Location.Path][goCallKey(m.Record.ID, m.Component.Name)]
		if !ok {
			continue
		}
		direct[i] = &v
		p := place{m.Component.Location.Path, m.Component.Name, m.Version}
		if byAlias[p] == nil {
			byAlias[p] = map[string]bool{}
		}
		for _, id := range append([]string{m.Record.ID}, m.Record.Aliases...) {
			byAlias[p][id] = byAlias[p][id] || v
		}
	}
	for i := range ms {
		m := &ms[i]
		v := direct[i]
		if v == nil && goModDependency(m.Component) {
			aliases := byAlias[place{m.Component.Location.Path, m.Component.Name, m.Version}]
			for _, id := range append([]string{m.Record.ID}, m.Record.Aliases...) {
				if called, ok := aliases[id]; ok {
					if v == nil {
						v = new(bool)
					}
					*v = *v || called
				}
			}
		}
		if v == nil {
			continue
		}
		// The DepInfo is shared with the other matches of the component and
		// with the stored input, so the match gets its own copy: the result
		// belongs to one record, and a stored component must not change.
		d := *m.Component.Dep
		d.GoCalled = v
		m.Component.Dep = &d
	}
}

// goModDependency says whether a component is a module dependency found in a
// go.mod. The standard library and the toolchain are left out: govulncheck
// judges them by the version of the go command on the Mac, not by the go
// line of go.mod that made the match, so its answer could be about another
// version.
func goModDependency(c inventory.Component) bool {
	return c.Kind == inventory.KindPackage && c.Ecosystem == "Go" && c.Dep != nil &&
		c.Name != "stdlib" && c.Name != "toolchain" && filepath.Base(c.Location.Path) == "go.mod"
}

// goCallCheckable says whether the Go call check can answer for a match: a
// module dependency from a go.mod, matched by an affected entry that names
// vulnerable import paths.
func goCallCheckable(m match.Match) bool {
	return goModDependency(m.Component) && len(m.Affected.Imports) > 0
}

// goCallLowerable says whether a "not called" answer could lower the tier of
// a match (ruling R38, finding.Tier): a certain, critical runtime
// dependency that is not KEV and not malicious. Any other match keeps its
// tier whatever the answer, so checking it would only cost time.
func goCallLowerable(m match.Match, sig map[string]feed.Signal) bool {
	if m.Record.Kind == feed.KindMalicious || m.Confidence != match.Certain || m.Component.Dep.Dev {
		return false
	}
	if finding.Severity(m.Record, sig).Level != feed.SeverityCritical {
		return false
	}
	for _, id := range append([]string{m.Record.ID}, m.Record.Aliases...) {
		if s, ok := sig[id]; ok && s.KEV != nil {
			return false
		}
	}
	return true
}

// goIdentity names the go command the check would run: its real path, size
// and modified time. A new Go version can load a module that the old one
// could not, so it is part of the fingerprint.
func goIdentity(goPath string) (string, error) {
	real, err := filepath.EvalSymlinks(goPath)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\x00%d\x00%d", real, fi.Size(), fi.ModTime().UnixNano()), nil
}

// goCallFingerprint covers everything that the result of a check depends
// on, other than the module's own source files: the go command, go.mod,
// go.sum and vendor/modules.txt (a missing file counts as empty), and each
// record checked, as JSON. The design runs the check again when go.mod or
// go.sum changes (engine design 5.3); the records are in the fingerprint
// too, so that a record added to the feed, or one whose symbols or ranges
// changed, gets a result. The whole record counts, not only its modified
// time, because a change can reach the feed with the same modified time.
// A change to the module's source alone does not run the check again
// before goCallFresh says so.
func goCallFingerprint(mod, goID string, recs map[string]feed.Record) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00", goID)
	dir := filepath.Dir(mod)
	for _, name := range []string{"go.mod", "go.sum", filepath.Join("vendor", "modules.txt")} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !(name != "go.mod" && errors.Is(err, fs.ErrNotExist)) {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(b))
		h.Write(b)
	}
	for _, id := range slices.Sorted(maps.Keys(recs)) {
		b, err := json.Marshal(recs[id])
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%d\x00", len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// goModulePath returns the module path that the go.mod at mod declares, for
// the not checked entry, or "go.mod" when it cannot be read.
func goModulePath(mod string) string {
	b, err := os.ReadFile(mod)
	if err != nil {
		return "go.mod"
	}
	if p := modfile.ModulePath(b); p != "" {
		return p
	}
	return "go.mod"
}
