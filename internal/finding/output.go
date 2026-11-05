package finding

import (
	"time"

	"github.com/deiu/flare/internal/inventory"
)

// SchemaVersion is the version of the Output JSON. The app reads it, so a
// change that breaks a reader raises it.
const SchemaVersion = 1

// Output is the JSON that the harness, the agent and the app read (main
// design 8).
type Output struct {
	Schema    int               `json:"schema"`
	Generated time.Time         `json:"generated"`
	FeedSeq   int64             `json:"feed_seq"`
	Stale     map[string]string `json:"stale"`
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
	Errors        []string               `json:"errors"`
	Storage       Storage                `json:"storage"`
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
	// NotSure is true when no due finding of the notification is certain:
	// it exists only for the engine of a host browser (ruling R66). It is
	// left out of the JSON when false, so every other notification keeps
	// its form.
	NotSure bool `json:"not_sure,omitempty"`
	// Reminder is true for the reminder of ruling R67: the engine of a host
	// browser looks stuck since its last notification. The app can show it
	// apart from a new problem.
	Reminder bool `json:"reminder,omitempty"`
}
