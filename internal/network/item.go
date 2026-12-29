// Package network builds Network findings for outgoing network monitoring and
// passive leak-surface checks. Everything stays local to this Mac and sends
// no request off the Mac (docs/conventions/inventory-stays-on-the-mac.md).
package network

import (
	"slices"
	"strings"
	"time"
)

// Kind constants separate runtime events captured by a monitored run from
// passive leak-surface checks discovered during a normal scan.
const (
	KindEvent    = "event"
	KindExposure = "exposure"
)

// Area constants match the engine's scan areas so one-area merges can replace
// only the checked area's Network items.
const (
	AreaDocker = "docker"
	AreaCode   = "code"
	AreaMac    = "mac"
)

// Verdict constants describe the state of a Network item so the app renders the
// right icon, badge and tone without inspecting prose.
const (
	VerdictBlocked  = "blocked"
	VerdictObserved = "observed"
	VerdictAllowed  = "allowed"
	VerdictPassive  = "passive"
)

// Detail tone constants mark trace steps that represent a blocked action or a
// warning, while an empty tone renders as a neutral fact.
const (
	ToneStop = "stop"
	ToneWarn = "warn"
)

// Item is one row in the Network view of the app and its flow detail pane.
// Runtime events (blocked secret reads, unexpected outbound hosts) and passive
// leak-surface checks (sensitive Docker host mounts, risky install scripts)
// share this contract so the panel renders them consistently while keeping
// them apart from CVE updates.
type Item struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Area      string     `json:"area"`
	Verdict   string     `json:"verdict"`
	Urgent    bool       `json:"urgent,omitempty"`
	NotSure   bool       `json:"not_sure,omitempty"`
	Target    string     `json:"target"`
	Origin    string     `json:"origin"`
	OriginSub string     `json:"origin_sub,omitempty"`
	TargetSub string     `json:"target_sub,omitempty"`
	FlowLabel string     `json:"flow_label,omitempty"`
	FlowMeta  string     `json:"flow_meta,omitempty"`
	Badge     string     `json:"badge"`
	Summary   string     `json:"summary"`
	SeenAt    *time.Time `json:"seen_at,omitempty"`
	Details   []Detail   `json:"details,omitempty"`
	Steps     []string   `json:"steps,omitempty"`
	Snippet   string     `json:"snippet,omitempty"`
	Host      string     `json:"host,omitempty"`
	BytesSent int64      `json:"bytes_sent,omitempty"`
	BytesRecv int64      `json:"bytes_recv,omitempty"`
	ThingID   string     `json:"thing_id,omitempty"`
}

// Detail is one structured fact or trace line shown below the flow card in the
// Network detail pane.
type Detail struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Tone  string `json:"tone,omitempty"`
}

// MergeByArea replaces the Network items of one scan area with those from a
// fresh check while preserving items from other areas, sorted deterministically
// so the Network list never shuffles between scans.
func MergeByArea(saved, check []Item, area string) []Item {
	out := make([]Item, 0, len(saved)+len(check))
	for _, item := range saved {
		if item.Area != area {
			out = append(out, item)
		}
	}
	for _, item := range check {
		if item.Area == area {
			out = append(out, item)
		}
	}
	SortItems(out)
	return out
}

// SortItems puts runtime events before passive exposure checks, urgent items
// first, then orders deterministically by ID so tests and the panel never
// depend on Docker or filesystem map order.
func SortItems(items []Item) {
	slices.SortFunc(items, func(a, b Item) int {
		if a.Kind != b.Kind {
			if a.Kind == KindEvent {
				return -1
			}
			if b.Kind == KindEvent {
				return 1
			}
		}
		if a.Urgent != b.Urgent {
			if a.Urgent {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
}
