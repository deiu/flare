package things

import (
	"time"

	"github.com/deiu/flare/internal/finding"
)

// Ignored is a thing that the owner or the agent marked whole and that has
// no active finding, so it is not in the thing list (R540). The JSON names
// are the contract with the app.
type Ignored struct {
	ID        string    `json:"id"`
	Place     string    `json:"place"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Location  string    `json:"location"`
	When      string    `json:"when"`
	IgnoredAt time.Time `json:"ignored_at"`
	ByAgent   bool      `json:"by_agent"`
}

// IgnoredThings lists, in the order of Build, each thing of the marked
// findings that is not in shown, the IDs of the thing list of the scan. A
// thing with a new flaw is in the list and so is not here. IgnoredAt is the
// newest mark date of the thing, and ByAgent is true when a finding shows an
// agent mark (R540).
func IgnoredThings(marked []finding.Finding, shown map[string]bool) []Ignored {
	byThing := map[string][]finding.Finding{}
	for _, f := range marked {
		id, _, _ := ID(f.Component)
		byThing[id] = append(byThing[id], f)
	}
	out := []Ignored{}
	for _, t := range Build(marked) {
		if shown[t.ID] {
			continue
		}
		ig := Ignored{ID: t.ID, Place: t.Place, Kind: t.Kind, Name: t.Name, Location: t.Location, When: t.When}
		for _, f := range byThing[t.ID] {
			// A hidden finding makes no thing in Build, so it gives no date
			// and no agent flag either (R540).
			if f.Mark == nil || f.Tier == finding.Hidden {
				continue
			}
			if f.Mark.Date.After(ig.IgnoredAt) {
				ig.IgnoredAt = f.Mark.Date
			}
			if f.Mark.Who == "agent" {
				ig.ByAgent = true
			}
		}
		out = append(out, ig)
	}
	return out
}
