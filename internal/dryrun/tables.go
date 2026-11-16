package dryrun

// TableClass says what a dry run does with one table of the engine database
// when it makes the sandbox copy.
type TableClass int

const (
	// ClassFeed tables hold the synced feed. The copy keeps them, so the
	// sandbox engine matches against the same records as the real one and
	// never needs a sync.
	ClassFeed TableClass = iota + 1
	// ClassScan tables hold what a scan wrote about this Mac. The copy
	// empties them, so the run starts with no stored thing, finding or input
	// and the recording baseline scan can tell what the run changed.
	ClassScan
	// ClassOwner tables hold choices of the owner. The copy keeps them, and
	// rewrites each path of a copied repo in them to the path of its copy
	// (rewriteOwnerPaths), so the owner's hides apply to the copies as to
	// the real repos.
	ClassOwner
	// ClassSettings is the settings table. The copy empties it, because it
	// also holds the alert state, and writes the settings of the run.
	ClassSettings
)

// TableClasses names every table of the engine database. A test fails when
// the engine database has a table that is not here, so a new table cannot
// carry old state into a run unseen, and Prepare refuses a database whose
// copy has a table that is not here.
//
// The rule for a table that is not feed data: keep it only when it holds a
// choice of the owner that must apply to the copies, and then rewrite the
// paths of the copied repos in it. A scan state row that names a real repo
// can never match a copy and would only carry real names into the sandbox.
// A row of an owner table for a repo that is not copied stays as it is, and
// cannot match anything.
var TableClasses = map[string]TableClass{
	// Feed data.
	"feed_meta":    ClassFeed,
	"shard_state":  ClassFeed,
	"records":      ClassFeed,
	"affected":     ClassFeed,
	"signal_parts": ClassFeed,
	"eol":          ClassFeed,
	"products":     ClassFeed,
	"app_guides":   ClassFeed,

	// Scan state.
	"inputs":          ClassScan,
	"matches":         ClassScan,
	"gocalls":         ClassScan,
	"cache_meta":      ClassScan,
	"findings":        ClassScan,
	"notified":        ClassScan,
	"last_output":     ClassScan,
	"things":          ClassScan,
	"things_done":     ClassScan,
	"docker_files":    ClassScan,
	"things_tomorrow": ClassScan, // keyed by thing ID, which holds the repo path
	// The first sight of each image flaw: the copy has no stored finding,
	// so the baseline scan of the run starts the clock again (R688).
	"image_flaws_shown": ClassScan,

	// Owner choices: marks (the key scope holds a finding key with the repo
	// path) and the ignores of a whole thing (thing ID, place and keys hold
	// the repo path).
	"marks":       ClassOwner,
	"thing_marks": ClassOwner,

	"settings": ClassSettings,
}
