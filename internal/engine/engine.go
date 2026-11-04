package engine

// This file holds Run: one scan from the inventory to the output that the
// harness, the agent and the app read.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/lockfiles"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/match"
)

// ErrFeedRefused means the feed failed verification: a bad signature, or a
// seq or key that goes back from the stored feed. It wraps the feedsync
// error, so errors.Is finds both. The run stops, because data that cannot be
// trusted must not give findings.
var ErrFeedRefused = errors.New("engine: the feed was refused")

// ErrBadOptions means Run was given options it cannot work with.
var ErrBadOptions = errors.New("engine: bad options")

// allAreas is every scan area. An empty Options.Areas means all of them.
var allAreas = []string{AreaMac, AreaCode, AreaDocker}

// areaResult is what one scan area found. Errors names each input the area
// could not read; the rest of the area still counts.
type areaResult struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	Errors     []string
}

// areaScanner scans one area. An error means the whole area failed.
type areaScanner func(ctx context.Context, o Options) (areaResult, error)

// areaScanners are the areas that have a scanner, in the order they run. An
// area adds its scanner here and nowhere else. A selected area with no
// scanner finds nothing, which is not an error.
var areaScanners = []struct {
	name string
	scan areaScanner
}{
	{AreaCode, scanCode},
}

// Run does one scan: it takes engine.lock, scans the selected areas, syncs
// the shards their ecosystems need, matches, builds the findings, stores them
// and returns the output.
//
// An area that fails, or an input that an area cannot read, adds a line to
// Output.Errors and the run goes on, because the other areas still give true
// findings. A refused feed returns ErrFeedRefused, a held lock returns
// lock.ErrLocked, and any other error stops the run with no output: a
// partial match would read as fewer problems.
func Run(ctx context.Context, o Options) (finding.Output, error) {
	areas, err := checkOptions(o)
	if err != nil {
		return finding.Output{}, err
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}

	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return finding.Output{}, err
	}
	release, err := lock.Acquire(filepath.Join(o.DataDir, "engine.lock"))
	if err != nil {
		return finding.Output{}, err
	}
	defer release()
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		return finding.Output{}, err
	}
	defer db.Close()

	out := finding.NewOutput()
	out.Generated = now()

	// clean holds each selected area that gave no error. A selected area
	// with no scanner yet is clean: it found nothing, and holds no stored
	// findings either.
	clean := map[string]bool{}
	for _, name := range areas {
		clean[name] = true
	}
	var comps []inventory.Component
	for _, a := range areaScanners {
		if !slices.Contains(areas, a.name) {
			continue
		}
		res, err := a.scan(ctx, o)
		if err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", a.name, err))
			clean[a.name] = false
			continue
		}
		comps = append(comps, res.Components...)
		out.NotChecked = append(out.NotChecked, res.NotChecked...)
		for _, e := range res.Errors {
			out.Errors = append(out.Errors, a.name+": "+e)
			clean[a.name] = false
		}
	}
	// A cancelled scan stops here, so that it cannot store a partial result
	// as if it were the whole Mac.
	if err := ctx.Err(); err != nil {
		return finding.Output{}, err
	}

	seq, stale, err := syncFeed(ctx, o, db, comps)
	if err != nil {
		return finding.Output{}, err
	}
	out.FeedSeq = seq
	maps.Copy(out.Stale, stale)

	// The ecosystems come from the database after the sync: a shard that the
	// feed does not list, or that never arrived, has no records, so its
	// components go to the not checked list (doubt-means-not-sure).
	feedEcos, err := db.Ecosystems()
	if err != nil {
		return finding.Output{}, err
	}
	products, err := db.Products()
	if err != nil {
		return finding.Output{}, err
	}
	resolved, notChecked := match.Resolve(products, feedEcos, comps)
	out.NotChecked = append(out.NotChecked, notChecked...)

	ms, err := match.MatchAll(db, resolved)
	if err != nil {
		return finding.Output{}, err
	}
	sig, err := db.Signals(signalIDs(ms))
	if err != nil {
		return finding.Output{}, err
	}
	fs := finding.Build(ms, sig, out.Generated)

	if err := storeFindings(db, fs, coverage(o, clean, out.Stale)); err != nil {
		return finding.Output{}, err
	}
	out.Findings = fs
	out.Actions = finding.Group(fs)
	return out, nil
}

// checkOptions returns the areas to scan. An empty Home or DataDir is
// refused: the scanners join paths to Home, and an empty one would scan the
// folder the engine started in; an empty DataDir would put engine.lock and
// the database there.
func checkOptions(o Options) ([]string, error) {
	if o.Home == "" || o.DataDir == "" {
		return nil, fmt.Errorf("%w: the home folder and the data folder must be set", ErrBadOptions)
	}
	areas := o.Areas
	if len(areas) == 0 {
		areas = allAreas
	}
	for _, a := range areas {
		if !slices.Contains(allAreas, a) {
			return nil, fmt.Errorf("%w: unknown area %q", ErrBadOptions, a)
		}
	}
	return areas, nil
}

// errNoCodeFolders fails the code area when it is selected with no folder:
// an empty result would read as code with no problems.
var errNoCodeFolders = errors.New("no code folders selected")

// scanCode reads the lock files under the selected folders. The cache is
// nil, so every lock file is read again.
func scanCode(ctx context.Context, o Options) (areaResult, error) {
	if len(o.Folders) == 0 {
		return areaResult{}, errNoCodeFolders
	}
	res, err := lockfiles.Scan(ctx, o.Folders, nil)
	if err != nil {
		return areaResult{}, err
	}
	return areaResult{Components: res.Components, NotChecked: res.NotChecked, Errors: res.Errors}, nil
}

// syncFeed brings the shards that the components need up to date and
// returns the feed seq and the stale shards. With NoSync it only reads the
// stored seq.
func syncFeed(ctx context.Context, o Options, db *edb.DB, comps []inventory.Component) (int64, map[string]string, error) {
	if o.NoSync {
		_, seq, err := db.FeedState()
		return seq, nil, err
	}
	pub, err := feed.LoadPublicKey(o.PubKeyPath)
	if err != nil {
		return 0, nil, err
	}
	src, err := feedsync.Open(o.FeedURL)
	if err != nil {
		return 0, nil, err
	}
	ecos := map[string]bool{}
	for _, c := range comps {
		if c.Ecosystem != "" {
			ecos[c.Ecosystem] = true
		}
	}
	need := feedsync.NeededShards(slices.Sorted(maps.Keys(ecos)))
	res, err := feedsync.Sync(ctx, db, src, pub, need, filepath.Join(o.DataDir, "tmp"))
	if errors.Is(err, feedsync.ErrBadSignature) || errors.Is(err, feedsync.ErrSeqBackward) {
		return 0, nil, fmt.Errorf("%w: %w", ErrFeedRefused, err)
	}
	if err != nil {
		return 0, nil, err
	}
	// A needed shard that the feed does not list is stale too: its
	// components are not checked, and the output must say why.
	stale := maps.Clone(res.Stale)
	if stale == nil {
		stale = map[string]string{}
	}
	for _, shard := range res.Missing {
		stale[shard] = "not in the feed"
	}
	return res.Seq, stale, nil
}

// signalIDs returns every ID and alias of the matched records, sorted and
// once each. The severity of an OS release reads all its aliases, and KEV
// and EPSS come from any CVE of a record, so no ID is left out.
func signalIDs(ms []match.Match) []string {
	set := map[string]bool{}
	for _, m := range ms {
		set[m.Record.ID] = true
		for _, a := range m.Record.Aliases {
			set[a] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// coverage returns what the scan covered, for SaveFindings (ruling R21): an
// area that gave no error and, for code, a path under a scanned folder. Only
// there is a stored finding that the scan did not see known to be fixed. A
// stale or missing shard covers nothing, because its old or absent data may
// be why a finding is gone. A scan with NoSync covers nothing either: the
// engine cannot know whether its stored shards are current, or whether a
// needed shard was ever synced. It returns nil when nothing is covered.
func coverage(o Options, clean map[string]bool, stale map[string]string) func(area, path string) bool {
	if o.NoSync || len(stale) > 0 {
		return nil
	}
	// The scanner stores paths with links resolved, so the folders are
	// resolved the same way. A folder that cannot be resolved failed the
	// code area already.
	var folders []string
	for _, f := range o.Folders {
		r, err := filepath.EvalSymlinks(f)
		if err != nil {
			continue
		}
		if r, err = filepath.Abs(r); err == nil {
			folders = append(folders, r)
		}
	}
	return func(area, path string) bool {
		if !clean[area] {
			return false
		}
		if area != AreaCode {
			return true
		}
		for _, f := range folders {
			if path == f || strings.HasPrefix(path, f+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
}

// areaOf returns the scan area that finds a component kind. A scanner that
// adds a kind must add it here, or its findings would count as the mac
// area's.
func areaOf(k inventory.Kind) string {
	switch k {
	case inventory.KindPackage:
		return AreaCode
	case inventory.KindImagePackage, inventory.KindBaseImage:
		return AreaDocker
	}
	return AreaMac
}

// storeFindings gives each finding the first time its key was seen, then
// stores the findings with the area and path that found them.
func storeFindings(db *edb.DB, fs []finding.Finding, covered func(area, path string) bool) error {
	seen, err := db.FindingsFirstSeen()
	if err != nil {
		return err
	}
	rows := make([]edb.StoredFinding, 0, len(fs))
	for i := range fs {
		if t, ok := seen[fs[i].Key]; ok {
			fs[i].FirstSeen = t
		}
		body, err := json.Marshal(fs[i])
		if err != nil {
			return err
		}
		c := fs[i].Component
		rows = append(rows, edb.StoredFinding{
			Key: fs[i].Key, Area: areaOf(c.Kind), Path: c.Location.Path, FirstSeen: fs[i].FirstSeen, JSON: body,
		})
	}
	return db.SaveFindings(rows, covered)
}
