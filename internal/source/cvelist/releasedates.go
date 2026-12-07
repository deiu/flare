package cvelist

import (
	"regexp"
	"strings"
	"time"

	"github.com/deiu/flare/internal/version"
)

// Release is one published release of a product: its version and the time
// the maker published it.
type Release struct {
	Version string    `json:"version"`
	Date    time.Time `json:"date"`
}

// ReleaseDates holds the releases of each product that has a date rule in the
// mapping, by product ID, in any order.
type ReleaseDates map[string][]Release

// plainRelease is the only tag shape that may become a fixed version. A
// pre-release tag such as "1.50.0-insider" does not compare with the release
// of the same number, and a "v" or a word would be a fixed version that the
// engine cannot compare with an installed app, so all of them are skipped.
var plainRelease = regexp.MustCompile(`^\d+(\.\d+)*$`)

// boundAfter returns the lowest release version that is higher than every
// release dated before cut, among the releases dated on or after cut. It
// gives false when no such release exists.
//
// The bound must be above everything published before cut, not just the
// first release after it: a maker also ships late patches of an older line
// (1.30.3 after 1.31.0), and such a patch as the bound would make 1.31.0, which
// may hold the flaw, look fixed. A bound that is too high only keeps a
// fixed version as "not sure"; one that is too low hides a real flaw.
func boundAfter(ecosystem string, rels []Release, cut time.Time) (string, bool) {
	var before, bound string
	higher := func(a, b string) bool {
		c, err := version.Compare(ecosystem, a, b)
		return err == nil && c > 0
	}
	var after []string
	for _, r := range rels {
		if r.Date.Before(cut) {
			// Any tag that compares raises the floor, also one that may not
			// be a bound ("v1.31.0"): it still says that 1.31.0 came out
			// before the cut. Leaving it out could only lower the bound.
			v := strings.TrimPrefix(strings.TrimPrefix(r.Version, "v"), "V")
			if _, err := version.Compare(ecosystem, v, v); err != nil {
				continue
			}
			if before == "" || higher(v, before) {
				before = v
			}
			continue
		}
		if !plainRelease.MatchString(r.Version) {
			continue
		}
		if _, err := version.Compare(ecosystem, r.Version, r.Version); err != nil {
			continue
		}
		after = append(after, r.Version)
	}
	for _, v := range after {
		if before != "" && !higher(v, before) {
			continue
		}
		if bound == "" || higher(bound, v) {
			bound = v
		}
	}
	return bound, bound != ""
}
