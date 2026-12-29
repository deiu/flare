package things

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// Advisory is one item of the Advisories list: the flaws of one app, repo or
// Homebrew formula that have no upgrade to run. Flare cannot tell whether the
// installed version is affected, or it is affected and the data names no
// upgrade target yet. The panel shows the item under Advisories, not as an
// update, so the person is not asked to act when there is nothing to do.
type Advisory struct {
	Key      string         `json:"key"`
	ThingID  string         `json:"thing_id"`
	Area     string         `json:"area"`
	Context  string         `json:"context"`
	Name     string         `json:"name"`
	Version  string         `json:"version"`
	Location string         `json:"location"`
	Flaws    []AdvisoryFlaw `json:"flaws"`
}

// AdvisoryFlaw is one flaw of an Advisory, with the reason that Flare has no
// update for it. Confirmed is false when Flare is not sure the flaw affects
// the installed copy.
type AdvisoryFlaw struct {
	Flaw      Flaw   `json:"flaw"`
	Confirmed bool   `json:"confirmed,omitempty"`
	Reason    string `json:"reason"`
}

// IsAdvisory takes a check_advisory finding out of updates and plans when
// Flare has no upgrade or other named fix to run (unverified, or confirmed
// with no upgrade target). A remove_or_mitigate finding still makes an
// update. A certain Docker finding still makes an update when Flare names
// work: move to a supported tag (rule 1), or remove an unused image. An
// unverified one stays an advisory, so doubt never reaches the update list.
// A mark belongs in Ignored, where the person can still undo it.
func IsAdvisory(f finding.Finding) bool {
	if f.Mark != nil || f.Tier == finding.Hidden || f.Action.Type != finding.ActionCheckAdvisory {
		return false
	}
	if f.Confidence == match.Certain {
		if f.Pull != nil && f.Pull.Rule == finding.PullOutOfSupport {
			return false
		}
		if d := f.Component.Docker; d != nil && d.Use == inventory.UseUnused {
			return false
		}
	}
	return true
}

// Advisories groups the advisory findings into items, one for each app, repo
// or Docker entry, so that the advisories of one place are one row. All
// Homebrew formulas share one thing, so each formula is its own item. The
// item key is not the update ID: Homebrew keeps its one thing ID for the
// link from an update, and the key says which formula the item is.
func Advisories(active []finding.Finding) []Advisory {
	var order []string
	byKey := map[string][]finding.Finding{}
	for _, f := range active {
		if !IsAdvisory(f) {
			continue
		}
		k := AdvisoryKey(f)
		if _, ok := byKey[k]; !ok {
			order = append(order, k)
		}
		byKey[k] = append(byKey[k], f)
	}
	rows := make([]Advisory, 0, len(order))
	for _, k := range order {
		rows = append(rows, advisoryItem(k, byKey[k]))
	}
	return rows
}

// AdvisoryKey is the item key of an advisory finding: its thing ID, with the
// formula name added for Homebrew, where one thing holds every formula.
func AdvisoryKey(f finding.Finding) string {
	id, _, kind := IDOf(f)
	if kind == KindHomebrew {
		return id + "|" + f.Component.Name
	}
	return id
}

// advisoryItem builds the row of one item from its findings. The name is the
// app, repo, Docker entry or formula, and the version and location are given
// only when every finding of the item has the same one.
func advisoryItem(key string, fs []finding.Finding) Advisory {
	c := fs[0].Component
	id, _, kind := IDOf(fs[0])
	name, location := describe(c, kind)
	if e, ok := entryOfFinding(fs[0]); ok {
		name, location = entryName(e, c)
	}
	context := ""
	if kind == KindHomebrew {
		name, context = c.Name, "Homebrew"
		location = ""
	}
	version := c.Version
	for _, f := range fs[1:] {
		if f.Component.Version != version {
			version = ""
		}
	}
	flaws, _ := flawList(fs, name)
	items := make([]AdvisoryFlaw, 0, len(flaws))
	for _, fl := range flaws {
		items = append(items, AdvisoryFlaw{Flaw: fl, Confirmed: !fl.NotSure, Reason: flawReason(fs, fl)})
	}
	return Advisory{
		Key: key, ThingID: id, Area: KindArea(kind), Context: context,
		Name: name, Version: version, Location: cmp.Or(c.Location.ImageRef, location, c.Location.Path),
		Flaws: items,
	}
}

// flawReason gives the reason of one flaw of an item. A confirmed flaw takes
// the reason of a certain finding of it, and an unverified one the reason of
// any of its findings, which are all not sure.
func flawReason(fs []finding.Finding, fl Flaw) string {
	confirmed := !fl.NotSure
	for _, f := range fs {
		if f.VulnID == fl.ID && (f.Confidence == match.Certain) == confirmed {
			return advisoryReason(f)
		}
	}
	return advisoryReason(fs[0])
}

func advisoryReason(f finding.Finding) string {
	if f.Confidence == match.Certain {
		if f.Fix.LastAffected != "" {
			return fmt.Sprintf("This version is affected: versions up to %s have this flaw. The data names no upgrade target yet.", f.Fix.LastAffected)
		}
		return "This copy is affected. The data names no upgrade target yet."
	}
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
