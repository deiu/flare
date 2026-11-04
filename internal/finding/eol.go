package finding

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/version"
)

// EOLLookup returns the end-of-life cycles of one product, as db.EOL does.
type EOLLookup func(product string) ([]feed.EOLCycle, error)

// runtimeProduct returns the endoflife.date product and the ecosystem to
// compare versions in for a runtime component, or "" when the component is
// not a runtime that has end-of-life data. The Go standard library follows
// the Go release line (ruling R9).
func runtimeProduct(c inventory.Component) (product, compareEco string) {
	if c.Kind != inventory.KindRuntime {
		return "", ""
	}
	switch {
	case c.Ecosystem == feed.EcoRuntime && c.Name == "node":
		return "nodejs", feed.EcoRuntime
	case c.Ecosystem == feed.EcoRuntime && c.Name == "python":
		return "python", feed.EcoRuntime
	case c.Ecosystem == "Go" && c.Name == "stdlib":
		return "go", "Go:stdlib"
	}
	return "", ""
}

// cycleOf returns the release line of a runtime version as the end-of-life
// data names it: node cycles are one number ("16"), python and Go cycles are
// two ("3.9", "1.21"). A version that has no line returns an error.
func cycleOf(product, compareEco, v string) (string, error) {
	major, err := version.Major(compareEco, v)
	if err != nil {
		return "", err
	}
	// Node cycles are the first number, except the old 0.x lines, whose cycle
	// is "0.10" or "0.12": cutting them to "0" would name no cycle.
	if first, _, _ := strings.Cut(major, "."); product == "nodejs" && first != "0" {
		major = first
	}
	return major, nil
}

// BuildEOL makes the end-of-life findings of the runtimes (engine design 3.3
// and 6.1, last paragraph): a runtime whose release line is marked eol in the
// feed data. The finding is certain, because the feed states the end of life
// and no version range is involved; a not_sure one would be hidden by Tier.
// The tier is list: an end-of-life runtime is advice, never an alarm. The fix
// is the latest release of the highest supported line. The result is sorted
// by key.
func BuildEOL(comps []inventory.Component, lookup EOLLookup, now time.Time) ([]Finding, error) {
	cache := map[string][]feed.EOLCycle{}
	var out []Finding
	for _, c := range comps {
		product, eco := runtimeProduct(c)
		if product == "" {
			continue
		}
		cycle, err := cycleOf(product, eco, c.Version)
		if err != nil {
			// A version with no release line cannot be shown to be out of
			// support; the runtime scan already lists folders whose name is
			// not a version as not checked.
			continue
		}
		cycles, ok := cache[product]
		if !ok {
			if cycles, err = lookup(product); err != nil {
				return nil, fmt.Errorf("end of life data for %s: %w", product, err)
			}
			cache[product] = cycles
		}
		var hit *feed.EOLCycle
		for i := range cycles {
			if cycles[i].Cycle == cycle && cycles[i].EOL {
				hit = &cycles[i]
			}
		}
		if hit == nil {
			continue
		}
		out = append(out, eolFinding(c, product, *hit, latestSupported(cycles, eco), now))
	}

	// Places counts the findings of the same version and cycle, as Build does.
	places := map[string]int{}
	placeKey := func(f Finding) string {
		return f.Component.Ecosystem + "|" + f.Component.Name + "|" + f.Component.Version + "|" + f.VulnID
	}
	for _, f := range out {
		places[placeKey(f)]++
	}
	for i := range out {
		out[i].Blast.Places = places[placeKey(out[i])]
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// latestSupported returns the highest cycle that is not end of life, or nil.
// A cycle that cannot be compared is skipped.
func latestSupported(cycles []feed.EOLCycle, eco string) *feed.EOLCycle {
	var best *feed.EOLCycle
	for i := range cycles {
		c := &cycles[i]
		if c.EOL || c.Latest == "" {
			continue
		}
		if best == nil {
			best = c
			continue
		}
		if cmp, err := version.Compare(eco, c.Cycle, best.Cycle); err == nil && cmp > 0 {
			best = c
		}
	}
	return best
}

func eolFinding(c inventory.Component, product string, hit feed.EOLCycle, latest *feed.EOLCycle, now time.Time) Finding {
	id := EOLID(product, hit.Cycle)
	summary := fmt.Sprintf("%s %s is out of support", product, hit.Cycle)
	if hit.EOLDate != "" {
		summary += " since " + hit.EOLDate
	}
	fix := match.Fix{NoFix: true}
	action := Action{Type: ActionUpdateApp, Title: "Move to a supported " + product, Steps: []string{}}
	if latest != nil {
		fix = match.Fix{Version: latest.Latest, OtherMajor: true}
		action.Title = fmt.Sprintf("Update %s to %s", c.Name, latest.Latest)
	}
	facts := Facts{
		Severity:   feed.SeverityUnknown,
		Confidence: certain,
		Class:      ClassOf(c.Kind),
		EOL:        true,
	}
	return Finding{
		Key:           Key(c, KindEOL, id),
		Component:     c,
		Kind:          KindEOL,
		VulnID:        id,
		RecordID:      id,
		Aliases:       []string{},
		Summary:       summary,
		Severity:      feed.Severity{Level: feed.SeverityUnknown, Source: "endoflife.date"},
		Exposed:       c.Exposure.Exposed,
		ExposedReason: c.Exposure.Reason,
		Confidence:    match.Certain,
		Reasons:       []string{},
		Ranges:        []feed.Range{},
		Fix:           fix,
		Action:        action,
		Proof:         []string{},
		FirstSeen:     now,
		Tier:          Tier(facts),
		Blast:         Blast{Chain: []string{}},
		Facts:         facts,
	}
}
