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
	// ClassOwner tables hold a choice of the owner that has no path in its
	// key, so it applies to the copies in the same way as to the real repos.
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
// The rule for a table that is not feed data: keep it only when its key has
// no path. A row that is keyed by a path or by a thing ID names the real
// repo, so it can never match a copy and would only carry real names into
// the sandbox.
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
	"thing_marks":     ClassScan, // keyed by thing ID, which holds the repo path

	// Owner choices without a path: marks by vulnerability, component or image.
	"marks": ClassOwner,

	"settings": ClassSettings,
}
