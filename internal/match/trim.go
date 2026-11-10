package match

import (
	"strings"

	"github.com/deiu/flare/internal/feed"
)

// TrimCoveredVersions returns a copy of a without each listed version that
// the ranges of a already prove affected (design 5.2, B2). A version goes
// only when Affects, on the entry with its ranges alone, answers (true, nil):
// the matcher's own range check, with its inverted pairs and last_affected
// bounds (rulings R430, R470 and R483), in the compare line of the entry, so
// Go stdlib versions are read as the Go:stdlib line. It lives beside Affects
// for that reason (ruling R528): a looser compare in the pipeline could drop
// a version that the engine would not find in a range, and a certain match
// would turn into no match or a doubt.
//
// Every other version stays: one that the compare cannot read, one outside
// every range, and one that only the inverted part of a range covers, where
// today the exact list hit is what keeps the match certain. An entry with no
// ranges comes back unchanged, because with no ranges Affects says every
// version and would drop the whole list. The kept versions keep their order,
// and an empty list becomes nil, so the JSON field is left out.
//
// A Homebrew entry comes back unchanged too. The Homebrew compare cannot
// order two versions that differ only in a suffix (1.1.1w and 1.1.1x), so
// in an inverted range a dropped listed version could turn the doubt
// version_not_comparable into range_inverted. Both are not sure, but B must
// never change a reason, and no Homebrew advisory has a versions list to
// trim.
func TrimCoveredVersions(a feed.Affected) feed.Affected {
	if len(a.Ranges) == 0 || len(a.Versions) == 0 {
		return a
	}
	if base, _, _ := strings.Cut(a.Ecosystem, ":"); base == "Homebrew" {
		return a
	}
	eco := compareEcosystem(a)
	ranges := feed.Affected{Ecosystem: a.Ecosystem, Package: a.Package, Ranges: a.Ranges}
	// A new slice, never a.Versions[:0]: the caller keeps the full record,
	// and writing into its array would change it too.
	var kept []string
	for _, v := range a.Versions {
		if hit, err := Affects(eco, ranges, v); hit && err == nil {
			continue
		}
		kept = append(kept, v)
	}
	a.Versions = kept
	return a
}
