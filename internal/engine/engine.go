package engine

// This file holds Run: one scan from the inventory to the output that the
// harness, the agent and the app read.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/appleos"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/extensions"
	"github.com/deiu/flare/internal/inventory/homebrew"
	"github.com/deiu/flare/internal/inventory/lockfiles"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/inventory/ports"
	"github.com/deiu/flare/internal/inventory/runtimes"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/things"
)

// ErrFeedRefused means the feed failed verification: a bad signature, or a
// seq or key that goes back from the stored feed. It wraps the feedsync
// error, so errors.Is finds both. The run stops, because data that cannot be
// trusted must not give findings.
var ErrFeedRefused = errors.New("engine: the feed was refused")

// ErrBadOptions means Run was given options it cannot work with.
var ErrBadOptions = errors.New("engine: bad options")

// allAreas is every scan area. An empty Options.Areas means all of them.
// cacheVersion is the version of the rules that made the stored inputs and
// matches (ruling R25). A database with another version loses both caches
// when a scan opens it, so a new build never reuses rows that old rules made.
// Raise it with any change to the match rules (internal/match), the version
// compare (internal/version), edb.NormalizeName, Resolve, or how a scanner
// fills the fields of a Component or computes a fingerprint. Version 24: the
// image scan lists the packages whose source the feed leaves out instead of
// giving them as components (ruling R523), so every image is read again.
// Version 25: the output lists the ignored things. The stored things and the
// saved output come from the rules of the build that made them, so an older
// one has no ignored list and the bump makes the next scan build both again;
// the version also stamps the stored things, so the first recording scan
// records no done rows (ruling R541). Version 26: the components carry the
// Docker use and the base images their stage, and the things come from new
// rules (R553, R566), so the first recording scan records no done rows
// (R471). Version 27: a match keeps the clean fix target that the match step
// worked out from every record of the package (R614), so a stored row of an
// older build has no target and its finding would keep the lowest fix.
// Version 28: a pnpm package carries its chain, its parents and whether an
// importer lists its name (agent dry run 3, P3), so every pnpm lock file is
// read again. Version 29: a pnpm package carries the override that the
// "overrides" map of its lock file gives it, and a fix that the override keeps
// out has no command and a note (harness dry run 2, P2), so every pnpm lock
// file is read again and the stored findings get the new actions. Version 30:
// a component of a lock file in a linked Git worktree carries its branch, and
// a pnpm package says when the lock file shows it only as an auto-installed
// peer (agent dry run 2, P6 and P13), so the lock files are read again.
// Version 31: the code scan skips linked Git worktrees unless the setting is
// on (R659). The stored things of older builds were made with worktrees
// read, and a database with no stamp of the setting reads as off, so the bump
// makes the first recording scan record no done rows for the worktree
// findings that leave (R661). Version 32: an image that Docker records as
// built here is read as built also when it has a registry digest (a
// containerd image store), so the Docker entry IDs of such images change
// (docker|built|... in place of docker|image|...) and the stored things come
// from other rules (R471). The App Store receipt of R737 needs no bump: an
// app with a receipt gets a new part in its fingerprint, so its stored input
// is read again, an app with none keeps a stored input that is still true,
// componentID leaves the flag out, and no thing ID or finding key changes.
// Version 33: a range value "ESR68.6" is read as 68.6, so the Firefox matches
// (also of Gecko engines) are made again. Version 34: a date in a range of a
// Mac app is the fix of another version line, a listed value that is not a
// version matches only as text, and a fix that is only such a date is unknown
// (2026-12-07), so the matches of unchanged Mac apps (Cursor) and their things
// are made again.
const cacheVersion = 34

var allAreas = []string{AreaMac, AreaCode, AreaDocker}

// The time that one scan may spend reading Docker images (ruling R47). An
// image export can take minutes, so without a limit a Mac with many new
// images would hold engine.lock, and the agent's scan, for a long time; the
// images not reached are read by the next scans. A background scan gets
// less, like the Go call check (ruling R38). They are variables, and
// dockerClock is time.Now, so that tests can spend the budget without
// waiting.
var (
	dockerBudgetUser       = 5 * time.Minute
	dockerBudgetBackground = 2 * time.Minute
	dockerClock            = time.Now
)

// areaResult is what one scan area found. Errors names each input the area
// could not read; the rest of the area still counts. Inputs holds every input
// the scanner went through, read or taken from the cache.
type areaResult struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	Errors     []string
	Inputs     []inventory.Input
	// docker is what the docker area covered. Its two parts fail apart: the
	// images need a running Docker and the Dockerfiles do not, so an error
	// in one must not keep the stored findings of the other.
	docker dockerCoverage
	// dockerRaw is what the docker area read for the use of each image.
	dockerRaw dockerRaw
	// notCovered is true when the area gave no error but did not read what
	// it stands for (the code area with no folder). The area is then not
	// clean, so the scan deletes none of its stored findings.
	notCovered bool
	// partial is true when a chosen folder of the area is gone or cannot
	// be read (ruling R290). The area is clean for the folders it read. The
	// last known path of such a folder can be wrong (a link inside a volume
	// that is gone), so the cleanup could take its stored findings for
	// those of a removed folder, and the scan cleans up nothing (ruling
	// R294). A folder that only the walk could not list (unread) does not
	// set it: its path is the one the walk met, a true path. That is a
	// folder inside a chosen folder that was read, or a chosen folder that
	// changed after the resolve (access taken away, deleted), which is then
	// itself the unread entry at its resolved path.
	partial bool
	// unread holds the folders inside the chosen folders that the walk of
	// the area could not list (ruling R292). Run adds them to its folders
	// before the coverage, the things step and the cleanup.
	unread inventory.Folders
}

// dockerCoverage says which part of the docker area ran with no error:
// images only when Docker answered and every image was read, Dockerfiles
// when every Dockerfile under the folders was read.
type dockerCoverage struct {
	images, dockerfiles bool
}

// areaScanner scans one area. An error means the whole area failed.
//
// A scanner plugs in with one line in areaScanners and one function, and
// keeps this contract so that a scan with few changes stays fast (main
// design 11.1):
//
//   - For each input it computes the fingerprint first and asks
//     env.Cache(kind); on a hit it uses the stored components and not
//     checked entries and does not read the input again.
//   - It returns every input it went through in areaResult.Inputs, a cache
//     hit too. The engine stores them for the next scan, and deletes a stored
//     input of its kinds that a clean scan of its area did not return.
//   - An input that gave an error line is not returned, so it is read again
//     in every scan and its error stays; a cache hit would drop the error.
//   - State that the fingerprint does not cover is applied after a cache hit
//     too: App.RunningVersion and App.UpdatePending (from the running
//     processes), Exposure (from the open ports). A cached component holds
//     the values of the scan that stored it, which may be stale.
//   - Its input kinds are listed in its registry line, and the component
//     kinds it finds in areaOf.
type areaScanner func(ctx context.Context, o Options, env scanEnv) (areaResult, error)

// areaScanners are the scanners, in the order they run. An area may have
// several, each with its own input kinds. A selected area with no scanner
// finds nothing, which is not an error.
var areaScanners = []struct {
	area  string
	kinds []string // the inventory.Input kinds the scanner returns
	scan  areaScanner
}{
	{AreaMac, []string{macapps.InputKind, homebrew.KindHomebrew, runtimes.KindRuntime, extensions.KindExtension, appleos.KindOSInput}, scanMac},
	{AreaCode, []string{lockfiles.KindLockfile}, scanCode},
	{AreaDocker, []string{docker.KindImage, docker.KindDockerfile}, scanDocker},
}

// Stats counts the work a scan did and the work it took from the last scans
// (main design 11.1). It is a debugging aid for the text output and is not
// part of the output JSON.
type Stats struct {
	// Matched counts the components matched against the records in this
	// scan, and Reused those whose stored matches were still true.
	Matched, Reused int
	// InputsRead counts the inputs that the scanners returned, and
	// InputsCached those of them that came from the cache: their
	// fingerprint had not changed, so the input was not read again.
	// InputsCached is never above InputsRead.
	InputsRead, InputsCached int
	// FeedInfo is the line that says the feed names a move and --feed was
	// given. Only `scan --format text` prints it.
	FeedInfo string
}

// scanEnv is what a scanner gets from the engine besides the options.
type scanEnv struct {
	cache *inputCache
	// folders is the one resolve of the code folders in this scan (ruling
	// R290). The scanners read it, and coverage judges by it, so that a
	// volume mounted during the scan does not make the scan cover a folder
	// that no scanner read.
	folders inventory.Folders
}

// Cache returns the input cache for one input kind. Inputs are stored by
// kind and path, because two scanners can read the same path (a Cellar
// folder is a formula and a runtime) and must not get each other's
// components.
func (e scanEnv) Cache(kind string) inventory.Cache {
	return kindCache{c: e.cache, kind: kind}
}

// Previous returns the input of kind stored for path by the last scan that
// read it, whatever its fingerprint. A Mac app scan reads the version of the
// last scan from it: a copy that still runs is that version until a
// relaunch.
func (e scanEnv) Previous(kind, path string) (inventory.Input, bool, error) {
	return e.cache.db.Input(kind, path)
}

// inputCache answers the cache lookups of every scanner from the inputs
// table and remembers the hits. Scanners may look up from several
// goroutines.
type inputCache struct {
	db   *edb.DB
	mu   sync.Mutex
	hits map[inputKey]bool
	err  error
}

// inputKey names one input as read: a hit counts only when the scanner
// returns the input with the same fingerprint.
type inputKey struct{ kind, path, fingerprint string }

// cached counts the returned inputs that came from the cache.
func (c *inputCache) cached(ins []inventory.Input) int {
	n := 0
	for _, in := range ins {
		if c.hits[inputKey{in.Kind, in.Path, in.Fingerprint}] {
			n++
		}
	}
	return n
}

// kindCache is the inventory.Cache of one input kind.
type kindCache struct {
	c    *inputCache
	kind string
}

// Get returns the stored input when its fingerprint is unchanged. A database
// error is kept for Run and counts as a miss, because the Cache interface has
// no error and a miss only reads the input again.
func (k kindCache) Get(path, fingerprint string) (inventory.Input, bool) {
	in, ok, err := k.c.db.Input(k.kind, path)
	k.c.mu.Lock()
	defer k.c.mu.Unlock()
	if err != nil {
		if k.c.err == nil {
			k.c.err = err
		}
		return inventory.Input{}, false
	}
	if !ok || in.Fingerprint != fingerprint {
		return inventory.Input{}, false
	}
	k.c.hits[inputKey{k.kind, path, fingerprint}] = true
	return in, true
}

// Run does one scan: it takes engine.lock, scans the selected areas, syncs
// the shards their ecosystems need, matches, builds the findings, stores them,
// moves the marked ones to Output.Marked, makes the things and the done
// things, adds the notifications that are due and returns the output. Inputs
// and matches that did not change are taken from the last scans; Stats counts
// that work.
//
// An area that fails, or an input that an area cannot read, adds a line to
// Output.Errors and the run goes on, because the other areas still give true
// findings. A refused feed returns ErrFeedRefused, a sync with no feed key (none in the
// build and no --pubkey) returns ErrNoKey, a held lock returns
// lock.ErrLocked, and any other error stops the run with no output: a
// partial match would read as fewer problems.
func Run(ctx context.Context, o Options) (finding.Output, Stats, error) {
	areas, err := checkOptions(o)
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}

	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return finding.Output{}, Stats{}, err
	}
	release, err := lock.Acquire(filepath.Join(o.DataDir, "engine.lock"))
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	defer release()
	// Whatever a crashed or cancelled scan left in tmp is useless now, and
	// the lock proves that no other engine process uses the folder.
	// A failure only leaves files in tmp, so it is an error line (below) and
	// does not stop the scan.
	tmpErr := emptyTmp(filepath.Join(o.DataDir, "tmp"))
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	defer db.Close()
	// A check reads the output that it merges into before anything else
	// reads or writes, so a check with nothing to merge into scans nothing,
	// records nothing and leaves the saved output as it was (R672).
	var saved finding.Output
	if o.Merge {
		if saved, err = savedForMerge(db); err != nil {
			return finding.Output{}, Stats{}, err
		}
	}
	if err := db.UseCacheVersion(cacheVersion); err != nil {
		return finding.Output{}, Stats{}, err
	}
	// Engine design 12.3: a scan given no folders reads the folders the owner
	// stored, so a scan that the agent starts covers the same code as the
	// owner's. The folders are resolved once, before anything scans, and
	// that one resolve feeds the scanners and the coverage rules (R290).
	wholeMac := len(o.Folders) == 0 && coversAllAreas(areas)
	settings, err := db.Settings()
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	if len(o.Folders) == 0 {
		o.Folders = settings.Folders
	}
	// A scan given other folders reads the owner's folders for the proof
	// that nothing uses an image, and stores no use of files (R574).
	ownFolders := slices.Equal(settings.Folders, o.Folders)

	out := finding.NewOutput()
	out.Generated = now()
	if tmpErr != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("the tmp folder was not emptied: %v", tmpErr))
	}
	// A failed VACUUM leaves a valid database with a large file; say so, once
	// per scan, until a later Open succeeds.
	if err := db.VacuumErr(); err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("the database file was not compacted: %v", err))
	}

	// clean holds each selected area that gave no error. A selected area
	// with no scanner yet is clean: it found nothing, and holds no stored
	// findings either.
	clean := map[string]bool{}
	for _, name := range areas {
		clean[name] = true
	}
	// errored holds each area that gave an error. Unlike clean it is not
	// set by an area that is only not covered (no code folder) or that did
	// not read some folders (partial): that area gave a complete answer
	// for what it read, the stored inputs stand for the rest (ruling
	// R294), and a pruning decision needs only that.
	errored := map[string]bool{}
	// partialChosen is set when a chosen code folder is gone or cannot be
	// read, which stops the cleanup (areaResult.partial, ruling R294).
	partialChosen := false
	// areaFailed is set by an area that could not run at all (its scanner
	// returned an error). Unlike errored it ignores an error line about one
	// input, because the blind alert asks whether the scan finished, and one
	// broken lock file must not keep a scan from counting (ruling R73).
	areaFailed := false
	// ran holds each selected area that read what it stands for: its scanner
	// returned no error and it is not notCovered. Unlike clean, an error line
	// about one input does not remove an area, because the things step judges
	// those inputs one by one with scanErrs, so that one broken lock file does
	// not stop another repo from being done (things design, section 4).
	ran := maps.Clone(clean)
	// scanErrs keeps the error lines of each area apart, with no prefix, so
	// that the things step can tell which inputs this scan checked again.
	scanErrs := newScanErrors()
	var dockerCov dockerCoverage
	var stats Stats
	// The walks of the code folders leave the app data and the trash of
	// the home out (ruling R293). Home comes from the options, so that
	// tests scan a fake home.
	folders := inventory.ResolveFolders(o.Folders).SkipHomeData(o.Home)
	// The setting is read at the start of each scan, like the folders. With
	// it off (the default) the walks do not enter a linked Git worktree
	// below a chosen folder (ruling R659).
	if !settings.ScanWorktrees {
		folders = folders.SkipWorktrees()
	}
	chosen := folders
	if !ownFolders {
		chosen = inventory.ResolveFolders(settings.Folders)
	}
	var dockerRaw dockerRaw
	env := scanEnv{cache: &inputCache{db: db, hits: map[inputKey]bool{}}, folders: folders}
	kindArea := map[string]string{}
	var comps []inventory.Component
	var inputs []inventory.Input
	for _, a := range areaScanners {
		for _, k := range a.kinds {
			kindArea[k] = a.area
		}
		if !slices.Contains(areas, a.area) {
			continue
		}
		res, err := a.scan(ctx, o, env)
		if err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", a.area, err))
			clean[a.area], errored[a.area] = false, true
			areaFailed = true
			out.FailedAreas = append(out.FailedAreas, a.area)
			ran[a.area] = false
			scanErrs.wide[a.area] = true
			continue
		}
		if a.area == AreaDocker {
			dockerCov, dockerRaw = res.docker, res.dockerRaw
		}
		if res.notCovered {
			clean[a.area], ran[a.area] = false, false
		}
		if res.partial {
			partialChosen = true
		}
		// A folder that a walk could not list is not read, like a chosen
		// folder that is gone, so the scan covers no path in it (ruling
		// R292). Each area lists its own not checked entry for it; folders
		// keeps each folder once.
		folders = folders.With(res.unread)
		comps = append(comps, res.Components...)
		out.NotChecked = append(out.NotChecked, res.NotChecked...)
		inputs = append(inputs, res.Inputs...)
		for _, e := range res.Errors {
			out.Errors = append(out.Errors, a.area+": "+e)
			clean[a.area], errored[a.area] = false, true
			scanErrs.add(a.area, e)
		}
	}
	// A cancelled scan stops here, so that it cannot store a partial result
	// as if it were the whole Mac. The inputs read so far are stored first,
	// with no deletion (ruling R47): they are caches that stay true on their
	// own, and without them a scan that is always cancelled (the agent's
	// time limit on a Mac with many new images) would read the same images
	// again every time and never finish.
	if err := ctx.Err(); err != nil {
		if serr := db.SaveInputs(inputs, nil); serr != nil {
			return finding.Output{}, Stats{}, errors.Join(err, serr)
		}
		return finding.Output{}, Stats{}, err
	}
	if err := env.cache.err; err != nil {
		return finding.Output{}, Stats{}, err
	}
	stats.InputsRead, stats.InputsCached = len(inputs), env.cache.cached(inputs)
	// The use of each image goes on its components before anything reads
	// them. It is not part of the component's identity (componentID), so a
	// reused match gets the use of now, and finding.Build gives the tier of
	// now.
	comps, dockerNC, dockerRows, err := applyDockerUse(db, o, chosen, dockerRaw, comps)
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	out.NotChecked = append(out.NotChecked, dockerNC...)

	feedRes, err := syncFeed(ctx, o, db, comps, now())
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	// A move that the feed asked for and Flare did not follow is a line of the
	// output; the --feed line is only for a person at a terminal (R348).
	out.Errors = append(out.Errors, feedRes.notes...)
	stats.FeedInfo = strings.Join(feedRes.info, "\n")
	if pkgs, distro := mayPruneShards(o, wholeMac, errored, dockerCov); pkgs {
		if err := pruneUnusedShards(db, comps, now(), distro); err != nil {
			// A failed prune only leaves old shards in the file.
			out.Errors = append(out.Errors, fmt.Sprintf("unused feed data was not removed: %v", err))
		}
	}
	out.FeedSeq = feedRes.seq
	slices.Sort(out.FailedAreas)
	if t, ok, err := db.FeedGenerated(); err != nil {
		return finding.Output{}, Stats{}, err
	} else if ok {
		out.FeedGenerated = &t
	}
	if t, ok, err := db.FeedExpires(); err != nil {
		return finding.Output{}, Stats{}, err
	} else if ok {
		out.FeedExpires = &t
	}
	if t, ok, err := db.FeedChecked(); err != nil {
		return finding.Output{}, Stats{}, err
	} else if ok {
		out.FeedChecked = &t
	}
	if out.FeedSource, err = FeedSource(db); err != nil {
		return finding.Output{}, Stats{}, err
	}
	maps.Copy(out.Stale, feedRes.stale)
	// Ruling R46: a missing shard is a known gap of the feed (an ecosystem
	// the pipeline does not collect), not a broken scan, so it goes to
	// Missing and not to Stale, and the agent's complete flag ignores it.
	// The coverage rules still see both (gaps), because neither has the
	// records that could prove a stored finding fixed (R36, R36b).
	out.Missing = append(out.Missing, feedRes.missing...)
	slices.Sort(out.Missing)
	gaps := maps.Clone(out.Stale)
	for _, shard := range feedRes.missing {
		gaps[shard] = "not in the feed"
	}

	// The ecosystems come from the database after the sync: a shard that the
	// feed does not list, or that never arrived, has no records, so its
	// components go to the not checked list (doubt-means-not-sure).
	feedEcos, err := db.Ecosystems()
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	products, err := db.Products()
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	// A formula that the Homebrew records cover is checked with them only
	// (ruling R61), so Resolve needs to know which formulas those are.
	brewNames, err := db.PackageNames("Homebrew")
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	// Exposure is applied outside the scanners' cache, because open ports
	// change with no file change. The port part runs on the raw components,
	// so the end-of-life findings below see it too; the internet content
	// part needs the product IDs that Resolve sets, so it runs on the result.
	// Both come before matching, and finding.Build reads the live component
	// on every scan, so a change of exposure alone changes the tier next scan.
	if slices.Contains(areas, AreaMac) {
		comps = applyPorts(ctx, o, comps, &out)
	}
	// The standard library of a go.mod is matched at the Go that builds the
	// module when every local Go agrees on it (ruling R58).
	localsOf := o.LocalGos
	if localsOf == nil {
		localsOf = func() []LocalGo { return localGos(o.Home) }
	}
	locals := localsOf()
	resolved, notChecked := match.Resolve(products, feedEcos, brewNames, resolveStdlib(comps, locals, os.ReadFile))
	resolved = ports.Apply(resolved, nil, nil, products)
	out.NotChecked = append(out.NotChecked, rollupImages(rollupExtensions(notChecked), comps)...)

	mr, err := matchChanged(db, resolved)
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	stats.Matched, stats.Reused = len(mr.fresh), mr.reused
	// The findings are built again from every match with the signals of
	// now, so a KEV or EPSS change reaches a reused match, and the places of
	// each finding are counted over the whole scan, as a full match would.
	sig, err := db.Signals(signalIDs(mr.matches))
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	// Whether a malicious npm package is on disk is read on every scan, for
	// the same reason as the ports: the node_modules folder can come and go
	// while the lock file, and so the cached component, stays the same.
	applyInstalled(mr.matches)
	// The ranges of the parents of a pnpm package are read on every scan for
	// the same reason (pnpmranges.go).
	applyParentRanges(mr.matches)
	// The same goes for the go.mod files of the module cache, which raise the
	// fix target of a Go module that another fix target needs (R641).
	applyGoRequires(db, mr.matches, goModCache(o.Home))
	// The Go call check sets GoCalled on the matches before Build reads it,
	// and needs the signals to know which findings it could lower. The
	// stored matches hold no component, so they never keep a result.
	goNC, err := applyGoCalls(ctx, o, db, mr.matches, sig, now())
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	out.NotChecked = append(out.NotChecked, goNC...)
	fs := finding.Build(mr.matches, sig, out.Generated)
	// End-of-life findings come from the runtimes and the eol data, not from
	// matches, so they are added after Build and the list is sorted again.
	eolFs, err := finding.BuildEOL(comps, db.EOL, out.Generated)
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	fs = append(fs, eolFs...)
	slices.SortFunc(fs, func(a, b finding.Finding) int { return strings.Compare(a.Key, b.Key) })
	// A record title that names a bundled package or only another OS gets a
	// note (R726, R727). Only the raw scan says which names a lock file
	// lists, so the note is made on every scan and is never in a stored
	// match; it changes no tier, so cacheVersion stays.
	finding.ApplyRecordNotes(fs, comps, out.NotChecked)
	// App updates get their steps from the apps shard, and the brew command
	// from a cask folder of this Mac, before the findings are stored, so the
	// stored findings, the things and flare_actions all read the same action
	// (spec 5.3 and 5.4, R511). The cask tokens come from the raw scan,
	// because Resolve drops the cask component of an app in /Applications
	// (R510). With no apps shard the built-in defaults apply. The stored
	// matches hold no action, so cacheVersion does not change (R512).
	// Guidance that cannot be read never stops the scan or its coverage,
	// as a missing apps shard does not (R508): the built-in defaults apply
	// and one line says why.
	guides, err := db.AppGuides()
	if err != nil {
		guides = nil
		out.Errors = append(out.Errors, fmt.Sprintf("the app update steps could not be read, so the default steps are shown: %v", err))
	}
	finding.ApplyAppGuides(fs, finding.NewAppGuides(guides, products, homebrew.CaskTokens(comps, out.NotChecked)))
	// The go line note names the Dockerfiles that use a golang base image,
	// which only the scan knows (R653).
	finding.NameGoDockerfiles(fs, comps)
	// A Go toolchain in the module cache gets the go.mod files that ask for
	// it and the command that removes its folder, which only the scan knows
	// (R664). The raw components keep the version that each go.mod names;
	// resolveStdlib gives Resolve a copy with the Go that builds it.
	finding.ApplyGoToolchains(fs, comps, runtimes.ToolchainFolder(o.Home), codeReadInFull(clean, out.NotChecked))
	// The Command Line Tools Python gets another Python of this Mac to work
	// with, which only the scan knows (R667). The end-of-life data says which
	// lines are supported. When the scan found that Python, BuildEOL above
	// read the same rows and would have stopped the scan on an error, so an
	// error here is not expected; without the data the pass only takes a
	// higher line, which it can still prove.
	pythonCycles, err := db.EOL("python")
	if err != nil {
		pythonCycles = nil
	}
	finding.ApplyCommandLineToolsPython(fs, comps, pythonCycles)
	// A pull that cannot fix an image flaw gets another step, and rule 2
	// lowers its tier (R686, R687). The pass runs before storeFindings,
	// because the stored JSON of a finding, and the facts that FactsOf gives
	// a mark and a sent row from it, must see the rule as the list does. The
	// clock of rule 2 is the first sight of each flaw on each tag (R688),
	// which a scan that saves writes below. A sight that cannot be read
	// leaves rule 2 out, the side of doubt, and rule 1 still applies.
	firstShown := map[finding.ImageFlaw]time.Time{}
	if rows, err := db.ImageFlawsShown(); err != nil {
		firstShown = nil
		out.Errors = append(out.Errors, fmt.Sprintf("the first sight of the image flaws could not be read, so no pull waits for a new copy: %v", err))
	} else {
		for _, r := range rows {
			firstShown[finding.ImageFlaw{Ref: r.Ref, Flaw: r.Flaw}] = r.FirstShown
		}
	}
	if err := finding.ApplyPullAdvice(fs, db.EOL, firstShown, time.Local); err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("the end-of-life data of image tags could not be read, so their pull steps stay: %v", err))
	}

	// A browser folder that Flare may not list gives no error line, so the
	// mac area stays clean; its place is left out here (ruling R709).
	covered := withoutUnreadMac(coverage(o, folders, clean, dockerCov, gaps, feedRes.missing), out.NotChecked)
	if err := storeFindings(db, fs, findingCoverage(covered, gaps, feedRes.missing)); err != nil {
		return finding.Output{}, Stats{}, err
	}
	// The use of files is a cache of facts, as the inputs are, so every scan
	// stores it. A scan of other folders stores no row (R574), and only drops
	// the rows under no folder of the owner.
	readInFull := dockerRaw.readInFull
	if !ownFolders {
		dockerRows, readInFull = nil, func(string) bool { return false }
	}
	if err := db.SaveDockerFiles(dockerRows, readInFull, chosen.All()); err != nil {
		return finding.Output{}, Stats{}, err
	}
	// Inputs and matches are caches whose rows stay true on their own, so
	// they are stored after the findings, each in its own transaction: a
	// crash between them costs only work that the next scan does again.
	var inputCovered func(kind, path string) bool
	if covered != nil {
		inputCovered = func(kind, path string) bool {
			area, ok := kindArea[kind]
			return ok && covered(area, path)
		}
	}
	if err := db.SaveInputs(inputs, inputCovered); err != nil {
		return finding.Output{}, Stats{}, err
	}
	if err := db.SaveMatches(mr.fresh, mr.current, covered); err != nil {
		return finding.Output{}, Stats{}, err
	}
	// Marked findings are stored above like the others, so their first_seen
	// survives and the mark command finds their key; they leave only the
	// list and the notifications.
	active, marked, marksState, err := applyMarks(db, fs, true)
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	// A thing mark row that cannot be read hides nothing, so its thing
	// shows; one line says so, because the person's ignore no longer holds.
	if n := len(marksState.unread); n > 0 {
		out.Errors = append(out.Errors, fmt.Sprintf("%d ignore rows could not be read, so their things show: %v", n, marksState.unread[0]))
	}
	// saves is a scan that keeps its state: a recording scan, and one that
	// keeps it without telling (KeepState, R670). tells is only a recording
	// scan: it alone writes what says that the person was told.
	saves, tells := !o.NoNotifyState || o.KeepState, !o.NoNotifyState
	// The thing marks already hid the findings in memory, so a failed write
	// is an error line and not the end of the scan: the next scan that saves
	// follows the thing again from the same rows (R537).
	if saves && (len(marksState.carry) > 0 || len(marksState.keys) > 0) {
		if err := db.UpdateThingMarks(marksState.carry, marksState.keys); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("the thing marks were not updated: %v", err))
		}
	}
	// Only a scan that saves writes the first sight of each image flaw, at
	// its own time: a dry scan showed nothing that the person keeps (R688).
	// Only a scan that covered the images, with feed data that can give
	// every finding of the images, drops the sights that it did not show, so
	// Docker off, a check of another area and a stale shard keep the clock.
	// A failed write keeps the rows of the last scan that wrote them, so it
	// is an error line.
	if saves {
		drop := dockerCov.images && imageFeedWhole(o, comps, gaps, feedRes.missing)
		if err := db.SaveImageFlawsShown(imageFlawsShown(fs, out.Generated), drop); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("the first sight of the image flaws was not saved: %v", err))
		}
	}
	// The code area and the docker area both list a skipped worktree, so
	// that each alone does; the person sees it once (ruling R659).
	out.NotChecked = dedupeWorktrees(out.NotChecked)
	// The things come after the marks, because a marked finding makes no
	// thing and its thing is never done, and before the notifications. The
	// not checked list is complete here (the Go call entries and the
	// rollups are in it), and the check reads it. The owner's folders are
	// read even when the scan was given others, because only a folder that
	// the owner removed lets a repo leave with no word (things design,
	// section 4).
	checked := thingChecked(o, folders, ran, dockerCov, gaps, feedRes.missing, scanErrs, out.NotChecked)
	// The owner's folders are the scan's folders, from the same resolve,
	// unless the scan was given others.
	owner := folders
	if !slices.Equal(settings.Folders, o.Folders) {
		owner = inventory.ResolveFolders(settings.Folders)
	}
	// A holder that a repo plan moves to the fix of the packages that it pins
	// gets the version of the plan in its action, after a check of its
	// records (R718, R719). The plan reads the shown findings, so the pass
	// runs after the marks, on the findings that the things read.
	applyLockstep(db, active)
	list, done, carry, err := thingStep(db, active, marked, checked, owner.All(), settings.ScanWorktrees, saves, out.Generated)
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	// The "Tomorrow" marks come after the things, because a mark belongs to
	// a thing and a done thing lost its mark in thingStep, and before the
	// output gets the things, because a mark that holds sets TomorrowUntil.
	// Only the notifications lose the findings of a thing put aside: the
	// findings list and the action groups keep them for the detail view.
	forNotify, returning, endedMarks, err := tomorrowStep(db, list, active, out.Generated, carry)
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	// The ignored things are the marked ones that the list lacks (R540).
	shown := make(map[string]bool, len(list))
	for _, t := range list {
		shown[t.ID] = true
	}
	if err := fillThings(&out, list, done, things.IgnoredThings(marked, shown), out.NotChecked); err != nil {
		return finding.Output{}, Stats{}, err
	}
	out.Texts = things.Texts(reasonCodes(active, marked, list, out.NotChecked))
	// The first scan is read before this scan saves its own output.
	first, err := isFirstScan(db)
	if err != nil {
		return finding.Output{}, Stats{}, err
	}
	if out.Notifications, err = notify(db, forNotify, tells, first, out.Generated, returning); err != nil {
		return finding.Output{}, Stats{}, err
	}
	// A scan that keeps its state without telling shows no notification:
	// the app shows none of it, and a caller must not read one as sent
	// (R670). The next recording scan gives the same alerts again.
	if o.KeepState {
		out.Notifications = []finding.Notification{}
	}
	// A mark that ended is deleted only by a scan that records, and only
	// after its alert is recorded: a dry scan must leave it for the next
	// recording scan, which sends the alert (rulings R39 and R70). A scan
	// that keeps its state without telling leaves it too, for the same
	// reason: its alert was not shown (R670). The ended mark hides nothing
	// and holds no progress back, because tomorrowStep ends it again. The
	// notifications are recorded already, so a failure is an error line; the
	// mark then ends again at the next scan, and an alert twice is the
	// smaller error than an alert lost.
	if tells {
		for _, id := range endedMarks {
			if err := db.DeleteTomorrow(id); err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("the end of the Tomorrow mark of %s was not stored: %v", id, err))
			}
		}
	}
	out.Findings, out.Marked = active, marked
	out.Actions = actionGroups(list, active)
	// The same condition as the shard prune: only a scan that saw the whole
	// Mac has a complete findings list, so only then does a missing key mean
	// "fixed" (ruling R63). A folder that the scan did not read keeps its
	// stored findings, inputs and things, and the rows that Cleanup judges
	// depend on those, so it does not stop the cleanup, except a chosen
	// folder that is gone or cannot be read (partialChosen, ruling R294).
	if pkgs, _ := mayPruneShards(o, wholeMac, errored, dockerCov); pkgs && !partialChosen {
		if err := cleanupStale(db, folders, now()); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("stale rows were not removed: %v", err))
		}
	}
	// The size is read after the cleanup and after tmp is empty, so it is
	// what stays on the disk.
	out.Storage.LimitBytes = StorageLimitBytes
	if out.Storage.DataBytes, err = dataBytes(o.DataDir); err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("the size of the data folder was not read: %v", err))
	}
	// Ruling R69: a scan that records its notifications also tells the person
	// when Flare cannot see. The alert is not a finding, so it has no row.
	// The scan counts as complete when every area ran and no shard is stale
	// (ruling R73). A scan that keeps its state without telling moves the
	// end of the last complete scan and the start of a blind period, so that
	// a long time with notifications off gives no false alert later, but it
	// never records the alert as sent (R670).
	if saves {
		// A check of one area never counts as complete, because the
		// saved output that it leaves holds the other areas of an older
		// scan (R672). Other one-area scans keep the rule of R73.
		if n, err := checkBlind(db, !o.Merge && !areaFailed && len(out.Stale) == 0, out.Generated, tells); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("the state of the blind alert was not stored: %v", err))
		} else if n != nil {
			out.Notifications = append(out.Notifications, *n)
		}
	}
	// One banner groups the alerts. It is made from the final list, after
	// the reminders and the blind alert are in it. A dry scan shows its
	// banner as it shows its notifications. It counts the cards of the
	// things (R788); when they cannot be read, it counts each alert as a
	// card, which may say more items than the person sees but hides none.
	cardOf, err := cardsByKey(out.Things)
	if err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("the cards of the banner were not read: %v", err))
	}
	out.Banner = finding.BannerFor(out.Notifications, cardOf)
	// The MCP server, `last`, `mark --thing` and the app read the saved
	// output (engine design 12.4), so only two kinds of scan write it
	// (R671). A scan of the whole Mac (every area, and the folders the owner
	// stored) replaces it, and says that each area is of its time. A check
	// (Merge) replaces only the part of its one area, so Ignore compares the
	// keys that the person saw after the check (R538) and a restart keeps a
	// fixed thing fixed; the time, the feed fields and the errors of the
	// saved output stay those of the last full scan. Any other scan (one
	// area with no merge, other folders, a harness run) would hide the rest
	// of the Mac from the agent, so it writes nothing. Ruling R42: a whole
	// scan in which an area failed is saved too, with its error lines, so
	// the agent reads it as incomplete; keeping an older output instead
	// would freeze the agent's data while one bad input fails every scan.
	// The notifications are recorded already, so a failure to save is an
	// error line and not a failed run: a lost output would lose them.
	//
	// A merged output keeps the time of the last full scan, and the steps
	// below need the time of this scan.
	scanTime := out.Generated
	switch {
	case o.Merge:
		merged, err := mergeArea(saved, out, areas[0])
		if err != nil {
			// Both outputs were read before the scan and made by Run, so
			// this means a bug; the check fails as a whole, and the saved
			// output stays as it was.
			return finding.Output{}, Stats{}, err
		}
		keep := merged
		keep.Check = nil
		if err := saveOutput(db, keep, !tells); err != nil {
			merged.Check.Errors = append(merged.Check.Errors, fmt.Sprintf("the output for the agent was not saved: %v", err))
		}
		out = merged
	case wholeMac:
		out.AreaScans = make(map[string]time.Time, len(allAreas))
		for _, a := range allAreas {
			out.AreaScans[a] = out.Generated
		}
		if err := saveOutput(db, out, !tells); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("the output for the agent was not saved: %v", err))
		}
	}
	// Ruling R69: a scan that records its notifications ends the first scan,
	// whatever its areas or folders, so the next scan of any kind can alert.
	// A dry run records nothing, so it does not end it, and neither does a
	// scan that keeps its state without telling: it records no row on
	// channel first, so a later end would make the first recording scan
	// alert about all it found at once (R670). The notifications
	// are recorded already, so a failure here is an error line: the next
	// scan is then a first scan again and stays quiet, which is the smaller
	// error than a failed scan. A check never ends it either: the first
	// scan that tells must have seen every area, else the old findings of
	// the other areas alert as new at the next full scan (R672).
	if tells && !o.Merge {
		if err := recordFirstScan(db, scanTime); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("the end of the first scan was not stored: %v", err))
		}
	}
	return out, stats, nil
}

// savedForMerge reads the saved output that a check merges into (R672). No
// saved output, one that does not parse, one whose things do not parse or
// one of another schema is ErrNoScan: the check has nothing it could merge
// into and must not write a part of one area as the whole Mac.
func savedForMerge(db *edb.DB) (finding.Output, error) {
	var saved finding.Output
	body, ok, err := db.LastOutput()
	if err != nil {
		return saved, err
	}
	if !ok {
		return saved, ErrNoScan
	}
	if err := json.Unmarshal(body, &saved); err != nil {
		return saved, fmt.Errorf("%w: the saved scan cannot be read: %w", ErrNoScan, err)
	}
	if saved.Schema != finding.SchemaVersion {
		return saved, fmt.Errorf("%w: the saved scan has schema %d, not %d", ErrNoScan, saved.Schema, finding.SchemaVersion)
	}
	if _, err := flatThingsOf(saved); err != nil {
		return saved, fmt.Errorf("%w: the things of the saved scan cannot be read: %w", ErrNoScan, err)
	}
	return saved, nil
}

// coversAllAreas reports whether the selected areas are every scan area.
func coversAllAreas(areas []string) bool {
	for _, a := range allAreas {
		if !slices.Contains(areas, a) {
			return false
		}
	}
	return true
}

// saveOutput stores the output as the JSON that the scan command writes. The
// notifications of a run that records none were not sent, so the saved copy
// has none: the agent must not read them as alerts the person got.
func saveOutput(db *edb.DB, out finding.Output, noNotifyState bool) error {
	if noNotifyState {
		out.Notifications = []finding.Notification{}
		out.Banner = nil
	}
	body, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return db.SaveOutput(body, out.Generated)
}

// storedMatch is one match without its component. The component is the
// identity of the stored row, so the live component is put back on load.
type storedMatch struct {
	Record     feed.Record   `json:"record"`
	Affected   feed.Affected `json:"affected"`
	Version    string        `json:"version"`
	Confidence string        `json:"confidence"`
	Reasons    []string      `json:"reasons"`
	// Target is the clean fix target of the match (R614). A row of an older
	// build has none; the cache version makes such a row be matched again.
	Target *match.Target `json:"target,omitempty"`
}

// matchResult is what matchChanged gives Run: every match of the scan, the
// rows of the components matched again, the identity of every component and
// the number of components whose stored matches were used.
type matchResult struct {
	matches []match.Match
	fresh   []edb.StoredMatches
	current map[string]bool
	reused  int
}

// matchChanged matches only the components that have no stored matches, and
// takes the stored matches of the others (main design 11.1). A match depends
// only on the component as Resolve gave it and on the records of its package.
// The row identity is the component itself, so a changed component, or one
// that a new product mapping resolves another way, has no row; and
// ApplyShard deletes the rows of each package whose records change. A row
// that is left is what MatchAll would give now.
func matchChanged(db *edb.DB, comps []inventory.Component) (matchResult, error) {
	r := matchResult{current: make(map[string]bool, len(comps))}
	for _, c := range comps {
		id, err := componentID(c)
		if err != nil {
			return matchResult{}, err
		}
		r.current[id] = true
		body, ok, err := db.Matches(id)
		if err != nil {
			return matchResult{}, err
		}
		var stored []storedMatch
		// A row that cannot be decoded is matched again and overwritten:
		// it is only saved work, and must never fail a scan.
		if ok && json.Unmarshal(body, &stored) == nil {
			for _, s := range stored {
				r.matches = append(r.matches, match.Match{
					Component: c, Record: s.Record, Affected: s.Affected,
					Version: s.Version, Confidence: s.Confidence, Reasons: s.Reasons,
					Target: s.Target,
				})
			}
			r.reused++
			continue
		}
		ms, err := match.MatchAll(db, []inventory.Component{c})
		if err != nil {
			return matchResult{}, err
		}
		r.matches = append(r.matches, ms...)
		// A component with no match is stored too, as an empty list: most
		// components have none, and each would be matched in every scan.
		stored = make([]storedMatch, 0, len(ms))
		for _, m := range ms {
			stored = append(stored, storedMatch{
				Record: m.Record, Affected: m.Affected, Version: m.Version, Confidence: m.Confidence, Reasons: m.Reasons,
				Target: m.Target,
			})
		}
		body, err = json.Marshal(stored)
		if err != nil {
			return matchResult{}, err
		}
		r.fresh = append(r.fresh, edb.StoredMatches{
			Component: id, Area: areaOf(c.Kind), Path: c.Location.Path,
			Ecosystem: c.Ecosystem, Name: c.Name, JSON: body,
		})
	}
	return r, nil
}

// applyPorts marks the components that listen on a reachable port. One failed
// lsof call adds an error line and leaves every component not exposed by port:
// no exposure is proven, so nothing is raised (it fails closed). It does not
// make the mac area unclean, because the inventory of the area is complete
// without it, and an unclean area would stop the deletion of stored findings
// that are still true.
func applyPorts(ctx context.Context, o Options, comps []inventory.Component, out *finding.Output) []inventory.Component {
	var lister ports.Lister = ports.LsofLister{}
	if o.Ports != nil {
		lister = o.Ports
	}
	execPath := ports.ExecPath
	if o.ExecPath != nil {
		execPath = o.ExecPath
	}
	ls, err := lister.Listening(ctx)
	if err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("ports: %v", err))
		return comps
	}
	return ports.Apply(comps, ls, execPath, nil)
}

// applyInstalled sets DepInfo.Installed on the matches of malicious npm
// packages, because the steps of such a finding depend on it: with no copy on
// disk, the rotate step is not shown (ruling R177). Only these matches need
// it, so no other package is looked at on disk. The folders are the lock file
// keys of the copies under the folder of the lock file. Only "does not
// exist" for every copy counts as absent; a copy that exists, or any other
// error, or keys that are not known (a lockfileVersion 1 file keeps nested
// copies under their parents, so a folder cannot be guessed from the name),
// leave the answer true or unknown, so the old steps stay
// (doubt-means-not-sure). The component gets its own DepInfo, because the one
// it has is shared with the scan cache.
func applyInstalled(ms []match.Match) {
	for i := range ms {
		c := ms[i].Component
		if ms[i].Record.Kind != feed.KindMalicious || c.Dep == nil || c.Dep.LockFile == "" || c.Location.Path == "" {
			continue
		}
		if base := filepath.Base(c.Location.Path); base != "package-lock.json" && base != "npm-shrinkwrap.json" {
			continue
		}
		dep := *c.Dep
		dep.Installed = nil
		if known, installed := nodeModulesState(filepath.Dir(c.Location.Path), dep.LockKeys); known {
			dep.Installed = &installed
		}
		ms[i].Component.Dep = &dep
	}
}

// nodeModulesState looks for the copies of a package under folder. It says
// installed when one exists, not installed when every one is known not to
// exist, and not known otherwise. A key comes from a lock file that Flare
// does not control, so one that is not a clean path inside node_modules makes
// the answer not known, and nothing outside node_modules is looked at.
func nodeModulesState(folder string, keys []string) (known, installed bool) {
	if len(keys) == 0 {
		return false, false
	}
	for _, k := range keys {
		if filepath.Clean(k) != k || !strings.HasPrefix(k, "node_modules/") || strings.Contains(k, "..") {
			return false, false
		}
	}
	allAbsent := true
	for _, k := range keys {
		if _, err := os.Lstat(filepath.Join(folder, filepath.FromSlash(k))); err == nil {
			return true, true
		} else if !errors.Is(err, fs.ErrNotExist) {
			allAbsent = false
		}
	}
	return allAbsent, false
}

// componentID is the SHA-256 of the component as JSON: every field that a
// match can read is in it, so equal IDs match the same records the same way.
// Exposure, Docker, AppInfo.AppStore and AppInfo.HostVersion are left out
// because no match reads them, and the live component is put back on a
// stored match; with them, a new open port or a container that starts would
// match the component again for nothing. Without AppStore, the stored
// matches of an older build stay valid for an App Store copy, and its
// finding still gets the flag from the live component (R737). Without HostVersion, the stored matches of an older
// build stay valid for an engine component, and an update of its app does not
// match it again for nothing.
func componentID(c inventory.Component) (string, error) {
	c.Exposure = inventory.Exposure{}
	c.Docker = nil
	if c.App != nil && (c.App.AppStore || c.App.HostVersion != "") {
		// App is a pointer that the caller shares, so the copy keeps the
		// caller's component as it is.
		a := *c.App
		a.AppStore = false
		a.HostVersion = ""
		c.App = &a
	}
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// checkOptions returns the areas to scan. An empty Home or DataDir is
// refused: the scanners join paths to Home, and an empty one would scan the
// folder the engine started in; an empty DataDir would put engine.lock and
// the database there.
func checkOptions(o Options) ([]string, error) {
	if o.Home == "" || o.DataDir == "" {
		return nil, fmt.Errorf("%w: the home folder and the data folder must be set", ErrBadOptions)
	}
	if o.KeepState && !o.NoNotifyState {
		return nil, fmt.Errorf("%w: a scan that keeps its state without telling cannot record notifications", ErrBadOptions)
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
	// A check merges one area into the saved output (R672). Other folders
	// would put a part of another scan into it, and a dry scan must never
	// write it, so only the check that the app runs may merge.
	if o.Merge {
		switch {
		case len(o.Areas) != 1:
			return nil, fmt.Errorf("%w: a check merges exactly one area", ErrBadOptions)
		case len(o.Folders) > 0:
			return nil, fmt.Errorf("%w: a check scans the stored folders and takes no others", ErrBadOptions)
		case o.NoNotifyState && !o.KeepState:
			return nil, fmt.Errorf("%w: a check must keep its state, so a dry scan cannot merge", ErrBadOptions)
		}
	}
	return areas, nil
}

// scanMac is the Mac area: the apps, the Homebrew formulae and casks, and the
// language runtimes. A scanner that fails adds one error line and the others
// still count, because their findings are true without it.
func scanMac(_ context.Context, o Options, env scanEnv) (areaResult, error) {
	var procs macapps.ProcessLister = macapps.SystemProcs{}
	if o.Procs != nil {
		procs = o.Procs
	}
	var prevErr error
	previous := func(path string) (inventory.Input, bool) {
		in, ok, err := env.Previous(macapps.InputKind, path)
		if err != nil && prevErr == nil {
			prevErr = err
		}
		return in, ok
	}
	var out areaResult
	apps, err := macapps.Scan(o.Root, o.Home, env.Cache(macapps.InputKind), procs, previous)
	if err == nil {
		err = prevErr
	}
	if err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("apps: %v", err))
	} else {
		out.add(apps.Components, apps.NotChecked, apps.Errors, apps.Inputs)
	}
	brew, err := homebrew.Scan(o.Root, env.Cache(homebrew.KindHomebrew))
	if err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("homebrew: %v", err))
	} else {
		out.add(brew.Components, brew.NotChecked, brew.Errors, brew.Inputs)
	}
	rts, err := runtimes.Scan(o.Root, o.Home, env.Cache(runtimes.KindRuntime))
	if err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("runtimes: %v", err))
	} else {
		out.add(rts.Components, rts.NotChecked, rts.Errors, rts.Inputs)
	}
	exts, err := extensions.Scan(o.Home, env.Cache(extensions.KindExtension))
	if err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("extensions: %v", err))
	} else {
		out.add(exts.Components, exts.NotChecked, exts.Errors, exts.Inputs)
	}
	osv, err := appleos.Scan(o.Root)
	if err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("macOS and Safari: %v", err))
	} else {
		out.add(osv.Components, osv.NotChecked, osv.Errors, osv.Inputs)
	}
	return out, nil
}

// add merges what one scanner found into the area result. The three scanners
// of the Mac area share one result, so that one of them failing leaves the
// findings of the others in place.
func (r *areaResult) add(comps []inventory.Component, nc []inventory.NotChecked, errs []string, ins []inventory.Input) {
	r.Components = append(r.Components, comps...)
	r.NotChecked = append(r.NotChecked, nc...)
	r.Errors = append(r.Errors, errs...)
	r.Inputs = append(r.Inputs, ins...)
}

// scanCode reads the lock files under the selected folders. A lock file
// whose fingerprint is unchanged gives its stored components.
//
// With no folder, the area gives one not checked entry and no error: a person
// who has not chosen folders yet has nothing broken, and an error line would
// make every whole scan fail (exit 2). An empty result must still not read as
// code with no problems, so the entry says why, and the area is not clean.
func scanCode(ctx context.Context, o Options, env scanEnv) (areaResult, error) {
	if len(o.Folders) == 0 {
		return areaResult{notCovered: true, NotChecked: []inventory.NotChecked{{
			Kind: inventory.KindPackage, Name: "code folders", Reason: inventory.ReasonNoCodeFolders,
		}}}, nil
	}
	res, err := lockfiles.Scan(ctx, env.folders, env.Cache(lockfiles.KindLockfile))
	if err != nil {
		return areaResult{}, err
	}
	partial := notAllRead(env.folders)
	return areaResult{Components: res.Components, NotChecked: res.NotChecked, Errors: res.Errors, Inputs: res.Inputs, partial: partial, unread: res.Unread}, nil
}

// notAllRead says whether a folder was not read for a reason that is not an
// error line: it is gone, or Flare has no permission to read it. An error
// line already keeps the area from pruning and cleaning up.
func notAllRead(f inventory.Folders) bool {
	return len(f.Missing)+len(f.Unreadable) > 0
}

// scanDocker is the docker area: the OS packages of the local images, read
// only when Docker already runs (main design 11.1), and the base images of
// the Dockerfiles under the selected folders. Docker not running is a normal
// state, not an error: it gives one not checked entry, and the image part
// does not count as covered, so the stored image findings stay.
func scanDocker(ctx context.Context, o Options, env scanEnv) (areaResult, error) {
	var out areaResult
	connect := o.Docker
	if connect == nil {
		connect = func(ctx context.Context, home string) (docker.API, error) { return docker.Connect(ctx, home) }
	}
	api, err := connect(ctx, o.Home)
	switch {
	case errors.Is(err, docker.ErrNotRunning):
		out.NotChecked = append(out.NotChecked, inventory.NotChecked{
			Kind: inventory.KindImagePackage, Name: "Docker", Reason: inventory.ReasonDockerNotRunning,
		})
	case err != nil:
		out.Errors = append(out.Errors, fmt.Sprintf("images: %v", err))
	default:
		budget := docker.Budget{Limit: dockerBudgetUser, Now: dockerClock}
		if o.Background {
			budget.Limit = dockerBudgetBackground
		}
		res, err := docker.ScanImages(ctx, api, env.Cache(docker.KindImage), budget)
		// Docker answered with every image and every container only when
		// the scan returned no error (the lists come first).
		if err == nil {
			out.dockerRaw.answered = true
			out.dockerRaw.images, out.dockerRaw.containers = res.Images, res.Containers
		}
		if err != nil {
			// The images read before the error are kept for the cache, so a
			// cancelled scan does not read them again (ruling R47). The error
			// line keeps the image part from counting as covered.
			out.Errors = append(out.Errors, fmt.Sprintf("images: %v", err))
			out.Inputs = append(out.Inputs, res.Inputs...)
		} else {
			out.add(res.Components, res.NotChecked, res.Errors, res.Inputs)
			out.docker.images = len(res.Errors) == 0 && !res.Partial
		}
	}
	// With no folder there are no Dockerfiles to read. Unlike the code area
	// this is no error, because the images are the main part of the area.
	if len(o.Folders) > 0 {
		res, err := docker.ScanDockerfiles(env.folders)
		if err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("dockerfiles: %v", err))
		} else {
			out.add(res.Components, res.NotChecked, res.Errors, res.Inputs)
			out.docker.dockerfiles = len(res.Errors) == 0
			out.unread = res.Unread
			out.dockerRaw.files, out.dockerRaw.read, out.dockerRaw.walked = res.Files, res.Read, env.folders
			out.dockerRaw.skipped = res.Skipped
		}
	}
	return out, nil
}

// feedSync is what syncFeed learned.
type feedSync struct {
	seq     int64
	stale   map[string]string
	missing []string
	// notes are the lines about a move that the feed asked for and Flare did
	// not follow, and the line of an older manifest of the stored feed; they
	// go to the output errors. info is the line that only a
	// person at a terminal needs.
	notes, info []string
}

// syncFeed brings the shards that the components need up to date and
// returns the feed seq, the stale shards, the needed shards that the feed
// does not list and the lines about a signed move. With NoSync it only reads
// the stored seq. With FrozenFeed it also sends no request, and it plans from
// the stored manifest as a 304 does (it was verified when it was stored): a
// needed shard that the manifest does not list is missing (R46), and a listed
// shard that the database does not hold, or holds at another seq than the
// manifest, is stale, as feedsync.plan finds after a 304. A listed shard that
// is held at the manifest seq is current.
// With no stored manifest there is nothing to say which shards the feed lists,
// so the scan cannot be covered: the core shard kev is marked stale, which
// turns coverage off, the safe side.
func syncFeed(ctx context.Context, o Options, db *edb.DB, comps []inventory.Component, at time.Time) (feedSync, error) {
	if o.FrozenFeed {
		return frozenSync(db, comps)
	}
	if o.NoSync {
		_, seq, err := db.FeedState()
		return feedSync{seq: seq}, err
	}
	trust, err := FeedTrust(o)
	if err != nil {
		return feedSync{}, err
	}
	addr, err := FeedLocation(o, db)
	if err != nil {
		return feedSync{}, err
	}
	res, err := feedsync.SyncFeed(ctx, db, addr, feedsync.Open, trust, neededShards(comps), filepath.Join(o.DataDir, "tmp"), at)
	if err != nil {
		return feedSync{}, mapSyncError(err)
	}
	return feedSync{seq: res.Seq, stale: res.Stale, missing: res.Missing, notes: res.Notes, info: res.Info}, nil
}

// frozenSync is the part of syncFeed for FrozenFeed.
func frozenSync(db *edb.DB, comps []inventory.Component) (feedSync, error) {
	_, seq, err := db.FeedState()
	if err != nil {
		return feedSync{}, err
	}
	res := feedSync{seq: seq, stale: map[string]string{}}
	env, _, _, ok, err := db.StoredManifest()
	if err != nil {
		return feedSync{}, err
	}
	var m feed.Manifest
	if ok {
		m, err = parseStoredManifest(env)
	}
	if !ok || err != nil {
		res.stale[feed.ShardKEV] = "the stored feed has no readable manifest"
		return res, nil
	}
	for _, shard := range neededShards(comps) {
		if _, listed := m.Shards[shard]; !listed {
			res.missing = append(res.missing, shard)
			continue
		}
		stored, has, err := db.ShardSeq(shard)
		if err != nil {
			return feedSync{}, err
		}
		switch {
		case !has:
			res.stale[shard] = "the stored feed has no data for it"
		case stored != m.Shards[shard].Seq:
			// A sync whose download of the shard failed leaves old rows
			// beside the new manifest, and a real scan plans from the
			// manifest as after a 304 (feedsync.plan), so the old rows are
			// stale here too.
			res.stale[shard] = "the stored data is older than the stored manifest"
		}
	}
	return res, nil
}

// parseStoredManifest reads the body of a manifest envelope with no signature
// check, because the envelope was verified when feedsync stored it. The engine
// does not import internal/publish for this, since that package pulls in the
// pipeline's store.
func parseStoredManifest(env []byte) (feed.Manifest, error) {
	var e struct {
		Body string `json:"body"`
	}
	if err := json.Unmarshal(env, &e); err != nil {
		return feed.Manifest{}, err
	}
	body, err := base64.StdEncoding.DecodeString(e.Body)
	if err != nil {
		return feed.Manifest{}, err
	}
	var m feed.Manifest
	return m, json.Unmarshal(body, &m)
}

// neededShards returns the shards that the components need.
//
// A Chrome extension or a Firefox add-on gets its ecosystem only from the
// mapping, in match.Resolve, which runs after the sync. The records of every
// such extension are in one shard, so any extension with no ecosystem needs
// that shard (ruling R710). A VS Code extension has its ecosystem already.
func neededShards(comps []inventory.Component) []string {
	ecos := map[string]bool{}
	for _, c := range comps {
		switch {
		case c.Ecosystem != "":
			ecos[c.Ecosystem] = true
		case c.Kind == inventory.KindExtension:
			ecos[feed.EcoBrowserExt] = true
		}
	}
	return feedsync.NeededShards(slices.Sorted(maps.Keys(ecos)))
}

// unusedShardAge is how long a package or distro shard may go unneeded
// before a scan drops it (ruling R62).
const unusedShardAge = 30 * 24 * time.Hour

// mayPruneShards says which shards this scan may drop (ruling R62). Only a
// scan of the whole Mac that synced, with no error in the Mac and code areas
// (errored), knows the package shards that the Mac needs; a code area that
// is only not covered (no folder) gave a complete answer, since no code
// needs a shard. A code folder that was not read does not stop the prune:
// the stored inputs of its lock files keep their shards (pruneUnusedShards,
// ruling R294).
// A distro shard is also known only when Docker answered and every image was
// read, so a stopped Docker never drops one.
func mayPruneShards(o Options, wholeMac bool, errored map[string]bool, dock dockerCoverage) (packages, distro bool) {
	if o.NoSync || o.FrozenFeed || !wholeMac || errored[AreaMac] || errored[AreaCode] {
		return false, false
	}
	return true, dock.images && !errored[AreaDocker]
}

// pruneUnusedShards drops the shards that no scan needed for unusedShardAge,
// then gives the freed pages back to the disk. Distro shards are dropped
// only when withDistro is set.
//
// The shards of the stored inputs are kept too (ruling R294). The inputs of
// a folder that the scan did not read stay stored, and the next scan that
// reads the folder may take its components from them, so their shards must
// stay. They are not synced: no finding of such a folder changes until a
// scan reads it, and that scan syncs them before the match. So their
// last_needed time keeps its age, and only this list keeps them. The prune
// runs before this scan stores its inputs, so the list also holds the
// inputs that the store then deletes as gone; their shards go one scan
// later.
func pruneUnusedShards(db *edb.DB, comps []inventory.Component, now time.Time, withDistro bool) error {
	stored, err := db.InputEcosystems()
	if err != nil {
		return err
	}
	needed := neededShards(comps)
	for _, s := range feedsync.NeededShards(stored) {
		if !slices.Contains(needed, s) {
			needed = append(needed, s)
		}
	}
	gone, err := db.PruneShards(needed, now, unusedShardAge, withDistro)
	if err != nil || len(gone) == 0 {
		return err
	}
	return db.IncrementalVacuum()
}

// StorageLimitBytes is the size that the data folder should stay under (main
// design 11.1). A scan above it says so; it never fails because of it.
const StorageLimitBytes = 500 << 20

// codeWalkKinds are the input kinds that the walk of the code folders
// finds. The cleanup deletes such an input when its path is under no code
// folder, as it deletes the code findings there (ruling R294).
var codeWalkKinds = []string{lockfiles.KindLockfile, docker.KindDockerfile}

// cleanupStale deletes the rows that nothing needs any more (ruling R63). The
// code folders are given in every form (folders.All): as the owner wrote
// them, with links resolved, because the scanners store resolved paths, and
// where the files of a folder that was not read were.
func cleanupStale(db *edb.DB, folders inventory.Folders, now time.Time) error {
	all := folders.All()
	// The notification IDs of the stored findings keep their notified rows
	// quiet (R28, R59). A finding that cannot be read gives no ID.
	_, err := db.Cleanup(now, all, codeWalkKinds, func(body []byte) string {
		var f finding.Finding
		if json.Unmarshal(body, &f) != nil {
			return ""
		}
		return finding.NotifyID(f)
	})
	return err
}

// emptyTmp removes everything in the tmp folder and keeps the folder. A link
// is removed and never followed, so a link in tmp cannot make the scan delete
// files outside the data folder; a tmp that is itself a link or a file is
// removed, and the next user makes the folder again.
func emptyTmp(dir string) error {
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return os.Remove(dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// dataBytes is the size of the files in the data folder: the database with
// its -wal and -shm files, the lock and tmp. A link is not followed and not
// counted. A file that goes away during the walk is skipped.
func dataBytes(dir string) (int64, error) {
	var n int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		n += fi.Size()
		return nil
	})
	return n, err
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

// coverage returns the places the scan covered, for the stored findings,
// inputs and matches (ruling R21, amended by R36): an area that gave no
// error and, for code, a path under a folder that the scanners read
// (folders.Covers, ruling R290). Only there is a stored
// finding that the scan did not see known to be fixed.
//
// The docker area is judged by part. A Dockerfile (an absolute path) is
// judged like code, by folder, when the Dockerfile part gave no error. An
// image (no path in its findings, the image ID as its input path) is covered
// only when Docker answered and every image was read, so that a scan while
// Docker is stopped keeps the image findings.
//
// A stale shard whose data every finding uses (kev, epss, severity, mapping,
// eol, and the flare-* shards except flare-browser-extension, R710) covers
// nothing, because its old data may be why a
// finding is gone; findingCoverage handles a stale package shard and a stale
// distro signal shard (epss-debian and the others), which only the findings
// of one distro use, so it is not core (R525). A missing
// shard (one the feed does not list) turns coverage off only when it is
// kev, epss, severity, mapping or eol (ruling R36b): without it every finding that
// depends on it would read as fixed. A missing package shard, flare-*
// included, keeps only the findings of its ecosystem (findingCoverage), so
// that one Ubuntu image does not stop every other finding from clearing. A
// missing distro signal shard changes no coverage (R525). A
// scan with NoSync covers nothing: the engine cannot know whether its stored
// shards are current; FrozenFeed is the exception, because the dry run
// scans the same stored records every time. It returns nil when nothing is
// covered. The store narrows it with withoutUnreadMac, so that a browser
// folder that Flare may not list keeps its stored rows (ruling R709).
func coverage(o Options, folders inventory.Folders, clean map[string]bool, dock dockerCoverage, stale map[string]string, missing []string) func(area, path string) bool {
	if o.NoSync {
		return nil
	}
	for shard := range stale {
		if coreShard(shard) || (globalShard(shard) && !slices.Contains(missing, shard)) {
			return nil
		}
	}
	return func(area, path string) bool {
		if area == AreaDocker {
			if !filepath.IsAbs(path) {
				return dock.images
			}
			if !dock.dockerfiles {
				return false
			}
		} else if !clean[area] {
			return false
		} else if area != AreaCode {
			return true
		}
		// The folders are the ones that the scanners read, from the same
		// resolve (ruling R290). A folder that is gone or cannot be read
		// covers nothing, so the stored findings under it stay.
		return folders.Covers(path)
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

// coreShard says whether a shard holds data outside any one ecosystem: the
// kev, epss and severity shards give the severity, KEV and EPSS data of a
// finding, the mapping resolves the products, and the eol data gives the
// end-of-life findings. A missing or stale one of the three signal shards
// turns coverage off. Ruling R36b applies to each of them as it did to the
// legacy signals shard (R386): every finding depends on them. The distro
// signal shards are not core: only the findings of one distro read them
// (R525, findingCoverage). The apps shard
// is guidance only and no finding depends on it, so it is not core, and a
// missing or stale one keeps the coverage (R508).
func coreShard(shard string) bool {
	switch shard {
	case feed.ShardKEV, feed.ShardEPSS, feed.ShardSeverity, feed.ShardMapping, feed.ShardEOL:
		return true
	}
	return false
}

// globalShard says whether every finding may depend on a shard: the core
// shards, and the flare-* shards, which hold the records of the Mac apps,
// runtimes and macOS. The shard of the browser extensions is not one: only
// the findings of browser extensions read it, so a stale one keeps only
// their stored findings, as a stale package shard does (ruling R710). A
// scan needs it as soon as the Mac has a browser extension, also when the
// database has never held it, so it must not turn off the coverage of
// everything else.
func globalShard(shard string) bool {
	if shard == feed.ShardID(feed.EcoBrowserExt) {
		return false
	}
	return coreShard(shard) || strings.HasPrefix(shard, "flare-")
}

// findingCoverage narrows the places covered for the stored findings: a
// stored finding whose ecosystem has a stale or missing package shard is
// kept, because the old or absent records may be why the scan did not find
// it (ruling R36). A stale distro signal shard (epss-debian and the others)
// keeps the stored findings of each ecosystem that reads it, in the same way,
// but a missing one keeps nothing (R525): an older feed holds those CVEs in
// epss and severity, so nothing is absent. stale holds the gaps as Run makes
// them, the missing shards included, so missing tells the two apart. The
// stored inputs and matches do not need this: they are caches whose rows
// stay true on their own.
func findingCoverage(place func(area, path string) bool, stale map[string]string, missing []string) func(key, area, path string) bool {
	if place == nil {
		return nil
	}
	return func(key, area, path string) bool {
		if eco := finding.KeyEcosystem(key); eco != "" {
			if _, ok := stale[feed.ShardID(eco)]; ok {
				return false
			}
			if slices.Contains(missing, feed.ShardID(eco)) {
				return false
			}
			for _, s := range feed.SignalShardsFor(eco) {
				if _, ok := stale[s]; ok && !slices.Contains(missing, s) {
					return false
				}
			}
		}
		return place(area, path)
	}
}

// storeFindings gives each finding the first time its key was seen, then
// stores the findings with the area and path that found them.
func storeFindings(db *edb.DB, fs []finding.Finding, covered func(key, area, path string) bool) error {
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

// codeReadInFull reports whether the code area read every go.mod under the
// chosen code folders, so that a go.mod it did not see is not there (R664).
// Go reads a go.mod that Flare could not and still downloads its toolchain,
// so the answer is false when the code area did not run or gave any error
// line (clean: a go.mod or a folder that could not be read or parsed), when a
// go.mod is listed as not checked (too large, declined, a link), and when a
// linked worktree that the walk skipped (R659), a chosen folder that is gone
// or cannot be read (R290, R292) or a cloud folder that the walk does not
// enter (R293) can hold one.
func codeReadInFull(clean map[string]bool, notChecked []inventory.NotChecked) bool {
	if !clean[AreaCode] {
		return false
	}
	return !slices.ContainsFunc(notChecked, func(e inventory.NotChecked) bool {
		switch e.Reason {
		case inventory.ReasonLinkedWorktree, inventory.ReasonFolderNotFound,
			inventory.ReasonFolderNotReadable, inventory.ReasonCloudFolderNotWalked:
			return true
		}
		return e.Kind == inventory.KindPackage && e.Name == "go.mod"
	})
}

// dedupeWorktrees keeps the first linked_worktree entry of each folder and
// every other entry as it is.
func dedupeWorktrees(list []inventory.NotChecked) []inventory.NotChecked {
	seen := map[string]bool{}
	return slices.DeleteFunc(list, func(e inventory.NotChecked) bool {
		if e.Reason != inventory.ReasonLinkedWorktree {
			return false
		}
		dup := seen[e.Location]
		seen[e.Location] = true
		return dup
	})
}
