package finding

import (
	"encoding/json"
	"time"

	"github.com/deiu/flare/internal/inventory"
)

// SchemaVersion is the version of the Output JSON. The app reads it, so a
// change that breaks a reader raises it. Version 2: notifications hold
// alerts only (ruling R69) and the output has the banner. Version 3: the
// output has the things, the done things, the progress counts and the
// sentences of the reason codes (things design, section 6). Version 4: the
// image things and the Dockerfile parts of the repo things leave the things
// for one group thing of kind docker, which holds its entries as things, and
// the progress and the actions count entries (Docker group, ruling R568).
const SchemaVersion = 4

// Output is the JSON that the harness, the agent and the app read (main
// design 8).
type Output struct {
	Schema    int       `json:"schema"`
	Generated time.Time `json:"generated"`
	FeedSeq   int64     `json:"feed_seq"`
	// FeedGenerated is the publish time of the feed that the scan used. It
	// is null when the database has no feed time, so the app can say that
	// it does not know instead of showing a made-up date.
	FeedGenerated *time.Time `json:"feed_generated"`
	// FeedExpires is the signed expiry of the manifest, FeedChecked the
	// time of the last sync that read it, and FeedSource where it came
	// from: host[:port] for an http(s) feed, "folder" for a folder or a
	// file URL, never a path (R317). All three are left out when unknown.
	FeedExpires *time.Time        `json:"feed_expires,omitempty"`
	FeedChecked *time.Time        `json:"feed_checked,omitempty"`
	FeedSource  string            `json:"feed_source,omitempty"`
	Stale       map[string]string `json:"stale"`
	// Missing lists the needed shards that the feed does not list at all
	// (ruling R46), such as an ecosystem the pipeline does not collect. It
	// is a known gap of the feed, not a broken scan, so it is apart from
	// Stale; the components of such a shard are in NotChecked.
	Missing       []string               `json:"missing"`
	Actions       []ActionGroup          `json:"actions"`
	Findings      []Finding              `json:"findings"`
	Marked        []Finding              `json:"marked"`
	NotChecked    []inventory.NotChecked `json:"not_checked"`
	Notifications []Notification         `json:"notifications"`
	// Banner groups the alerts of the scan into one message. It is left
	// out when the scan has no alert.
	Banner *Banner  `json:"banner,omitempty"`
	Errors []string `json:"errors"`
	// FailedAreas lists, sorted, each area whose scanner failed as a whole
	// (ruling R73). The error line of one input never adds an area, so the
	// app can tell "an area is blind" from "one lock file is broken".
	FailedAreas []string `json:"failed_areas"`
	// DockerNotInstalled says that the docker area found no Docker on this
	// Mac, so it lists no entry that Docker did not run. The images still
	// count as not read: the app must not list Docker as checked, and the
	// stored image findings stay. Optional, so the schema stays 4.
	DockerNotInstalled bool    `json:"docker_not_installed,omitempty"`
	Storage            Storage `json:"storage"`
	// Things, Done and Progress hold the JSON of the things.Thing list, the
	// things.Done list and the things.Progress counts. They are raw here
	// because package things imports this package, so this package cannot
	// name its types; the engine fills them and a reader unmarshals them
	// into the things types.
	Things   json.RawMessage `json:"things"`
	Done     json.RawMessage `json:"done"`
	Progress json.RawMessage `json:"progress"`
	// Advisories holds the things.Advisory items for findings with no upgrade
	// to run (unverified, or confirmed with no upgrade target), one item for
	// each app, repo or formula. The findings stay in Findings but make no
	// update.
	Advisories json.RawMessage `json:"advisories,omitempty"`
	// Network holds the network.Item list for outgoing network events and
	// passive leak-surface checks shown in the Network view of the app.
	// Optional so schema 4 stays backwards-compatible.
	Network json.RawMessage `json:"network,omitempty"`
	// Ignored holds the JSON of the things.Ignored list: the things that a
	// person marked whole and that have no active finding (R540).
	Ignored json.RawMessage `json:"ignored"`
	// Texts gives the plain sentence of each reason code in this output
	// (things design, section 3.4), so the app shows no code to the person.
	Texts map[string]string `json:"texts"`
	// AreaScans gives, for each scan area, when its part of this output was
	// scanned. A check of one area merges into the saved output (R671), so
	// Generated stays the time of the last full scan and only this map
	// says that one part is newer. An output with no map has each area at
	// Generated. Both fields are optional, so the schema stays 4.
	AreaScans map[string]time.Time `json:"area_scans,omitempty"`
	// Check is set only on the output of a check (R672), for the app that
	// started it; the saved copy has none.
	Check *CheckInfo `json:"check,omitempty"`
}

// CheckInfo says what a check of one area did (R672). Generated, Errors and
// FeedSeq are the check's own, because the merged output keeps those of the
// last full scan. NotChecked maps the ID of each thing of the area that the
// check could not check to its reason, so the app can say "could not check"
// and not "fixed".
type CheckInfo struct {
	Area       string            `json:"area"`
	Generated  time.Time         `json:"generated"`
	Errors     []string          `json:"errors"`
	NotChecked map[string]string `json:"not_checked"`
	FeedSeq    int64             `json:"feed_seq"`
}

// Storage is the size of the engine's data folder after the scan, and the
// size it should stay under (main design 11.1).
type Storage struct {
	DataBytes  int64 `json:"data_bytes"`
	LimitBytes int64 `json:"limit_bytes"`
}

// NewOutput returns an Output whose maps and lists are empty and not nil, so
// the JSON never shows null where a reader expects a list or an object.
func NewOutput() Output {
	return Output{
		Schema:        SchemaVersion,
		Stale:         map[string]string{},
		Missing:       []string{},
		Actions:       []ActionGroup{},
		Findings:      []Finding{},
		Marked:        []Finding{},
		NotChecked:    []inventory.NotChecked{},
		Notifications: []Notification{},
		Errors:        []string{},
		FailedAreas:   []string{},
		Things:        json.RawMessage(`[]`),
		Done:          json.RawMessage(`[]`),
		Progress:      json.RawMessage(`{}`),
		Ignored:       json.RawMessage(`[]`),
		Texts:         map[string]string{},
	}
}

// ActionGroup is one action with the findings it fixes.
type ActionGroup struct {
	Action      Action   `json:"action"`
	Tier        string   `json:"tier"`
	FindingKeys []string `json:"finding_keys"`
}

// Notification is one alert that Flare sends. The notification step fills it.
type Notification struct {
	VulnID      string   `json:"vuln_id"`
	Title       string   `json:"title"`
	Severity    string   `json:"severity"`
	KEV         bool     `json:"kev"`
	Action      string   `json:"action"`
	FindingKeys []string `json:"finding_keys"`
	// Key is the key of the finding whose action the notification shows:
	// the most urgent due finding, or the member of an app group with the
	// highest fix. FindingKeys are sorted, so a reader that opens the thing
	// of the notification looks for this key first: a Docker flaw in two
	// images is in two entries of the Docker group, and the click must open
	// the one that the action names (the controller's ruling on Task 10).
	// It is left out of the JSON when empty, for the engine's blind alert.
	Key string `json:"key,omitempty"`
	// NotSure is true when no due finding of the notification is certain:
	// it exists only for the engine of a host browser (ruling R66). It is
	// left out of the JSON when false, so every other notification keeps
	// its form.
	NotSure bool `json:"not_sure,omitempty"`
	// Reminder is true for the reminder of ruling R67: the engine of a host
	// browser looks stuck since its last notification. The app can show it
	// apart from a new problem.
	Reminder bool `json:"reminder,omitempty"`
	// Malicious is true when a due finding of the notification is a
	// malicious package, and Exploited when attackers use one (KEV or a
	// vendor note, ruling R69). The app orders the alerts of one banner by
	// them, so the proven threats come first. Both are left out of the JSON
	// when false.
	Malicious bool `json:"malicious,omitempty"`
	Exploited bool `json:"exploited,omitempty"`
}

// Summary is the daily summary of ruling R69, as ruling R789 changes it: it
// announces the new findings of the High tab, and the Urgent findings that do
// not alert. It comes when it has a new item, and once a week while findings
// of the Urgent or High tab stay open, so that the person does not forget
// them.
type Summary struct {
	// Due is true when the summary must be shown now.
	Due bool `json:"due"`
	// Weekly is true for a summary that is due only because a week went by:
	// it has no new item, only the open count.
	Weekly bool `json:"weekly"`
	// New lists the items that the person was not told yet, or that became
	// more urgent since.
	New []Notification `json:"new"`
	// NewUrgent is the number of the items of New that are Urgent (tier
	// notify, or EngineDue): an Urgent finding with no fix, which does not
	// alert, or one that the first scan saw (ruling R789). The other items
	// are High. The banner says "high" only when it is 0.
	NewUrgent int `json:"new_urgent"`
	// Open is the number of items of the Urgent and High tabs, by notify ID,
	// told or not, that are still open.
	Open int `json:"open"`
	// OpenUrgent is the number of cards of the Urgent tab that hold an open
	// Urgent finding, after the marks and the "Tomorrow" holds (ruling R789).
	// The engine sets it from the things of the saved scan; BuildSummary
	// leaves it 0.
	OpenUrgent int `json:"open_urgent"`
	// Top is the action title of the most urgent open item, told or not,
	// in the order of SummaryRank. The weekly reminder shows it, because it
	// has no new item to name (ruling R703). Left out when nothing is open.
	Top string `json:"top,omitempty"`
}
