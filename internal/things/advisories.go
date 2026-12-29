package things

import (
	"cmp"
	"slices"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/match"
)

// Advisory is one unverified finding. The panel can show it even when
// nothing in the same place needs an update.
type Advisory struct {
	Key      string `json:"key"`
	ThingID  string `json:"thing_id"`
	Area     string `json:"area"`
	Context  string `json:"context"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Location string `json:"location"`
	Reason   string `json:"reason"`
	Flaw     Flaw   `json:"flaw"`
}

// IsAdvisory separates doubt about the installed version from a known
// risk with no upgrade target. A last_affected bound covers this version.
// A mark belongs in Ignored, where the person can still undo it.
func IsAdvisory(f finding.Finding) bool {
	return f.Mark == nil && f.Tier != finding.Hidden && f.Confidence == match.NotSure &&
		f.Action.Type == finding.ActionCheckAdvisory && f.Fix.Unknown && f.Fix.LastAffected == ""
}

// Advisories keeps the finding key and the update ID separate. Two packages
// in the same repo can have the same flaw, but only one may need an update.
func Advisories(active []finding.Finding) []Advisory {
	var rows []Advisory
	for _, f := range active {
		if !IsAdvisory(f) {
			continue
		}
		c := f.Component
		id, _, kind := IDOf(f)
		name, location := describe(c, kind)
		if e, ok := entryOfFinding(f); ok {
			name, location = entryName(e, c)
		}
		flaws, _ := flawList([]finding.Finding{f}, name)
		rows = append(rows, Advisory{
			Key: f.Key, ThingID: id, Area: KindArea(kind), Context: name,
			Name: c.Name, Version: c.Version, Location: cmp.Or(c.Location.ImageRef, c.Location.Path, location),
			Reason: advisoryReason(f), Flaw: flaws[0],
		})
	}
	return rows
}

func advisoryReason(f finding.Finding) string {
	switch {
	case slices.Contains(f.Reasons, match.ReasonRangeInverted):
		return "The advisory gives conflicting version ranges."
	case slices.Contains(f.Reasons, match.ReasonVersionNotComparable):
		return "Flare can’t compare this version with the versions in the advisory."
	case slices.Contains(f.Reasons, match.HintNoVersionRange) && len(f.Ranges) == 0:
		return "The advisory doesn’t say which versions are affected."
	default:
		return "The available version information doesn’t show whether this copy is affected."
	}
}
