package things

import (
	"slices"

	"github.com/deiu/flare/internal/finding"
)

// Order puts a list of things in the order of Build: the time word, then the
// urgency of the most urgent active finding of the thing, then the ID. A
// thing with no active finding among its FindingKeys has nothing to rank it
// by, so it goes after the things of its time word in its given order, as
// Merge places a kept thing. A merged output (R671) holds things of two
// scans, and Build cannot make them again, because a kept thing has no
// finding; Order gives the list that a full scan would have given.
func Order(list []Thing, active []finding.Finding) []Thing {
	byKey := make(map[string]finding.Finding, len(active))
	for _, f := range active {
		if f.Tier != finding.Hidden {
			byKey[f.Key] = f
		}
	}
	type ranked struct {
		t   Thing
		top finding.Finding
	}
	var withTop []ranked
	var kept []Thing
	for _, t := range list {
		var top *finding.Finding
		for _, k := range t.FindingKeys {
			if f, ok := byKey[k]; ok && (top == nil || MoreUrgent(f, *top)) {
				top = &f
			}
		}
		if top == nil {
			kept = append(kept, t)
			continue
		}
		withTop = append(withTop, ranked{t: t, top: *top})
	}
	// The same comparison as Build, so a list that Build made comes back
	// as it was.
	slices.SortFunc(withTop, func(a, b ranked) int {
		if a.t.When != b.t.When {
			return whenRank[b.t.When] - whenRank[a.t.When]
		}
		if c := compareUrgency(a.top, b.top); c != 0 {
			return -c
		}
		switch {
		case a.t.ID < b.t.ID:
			return -1
		case a.t.ID > b.t.ID:
			return 1
		}
		return 0
	})
	built := make([]Thing, len(withTop))
	for i, r := range withTop {
		built[i] = r.t
	}
	return Merge(built, kept)
}
