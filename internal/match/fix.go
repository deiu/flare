package match

import (
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/version"
)

// usableFixedVersions returns the fixed versions of a without each one that
// only an inverted range names, unless it closes an ordered pair of that
// range (rulings R431 and R470). The pipeline builds the list from the fixed
// events of every range, so a range such as "introduced 1.17, fixed 1.3"
// would offer 1.3 as the fix to a person on 1.0. In an inverted range only
// the closer of an ordered pair is a fix, because only such a pair can prove
// a hit; a version that a usable range also names stays. The list is filtered, not rebuilt from the
// ranges, because a converter may add a fixed version that no range event
// holds. The engine does this, and not only the pipeline, because a feed that
// is already published keeps the wrong range until its record changes.
func usableFixedVersions(ecosystem string, a feed.Affected) []string {
	dropped, backed := map[string]bool{}, map[string]bool{}
	for _, r := range a.Ranges {
		if r.Type != "SEMVER" && r.Type != "ECOSYSTEM" {
			continue
		}
		if isInverted(ecosystem, r) {
			for _, e := range r.Events {
				if e.Fixed != "" {
					dropped[e.Fixed] = true
				}
			}
			for _, p := range orderedPairs(ecosystem, r) {
				if p[1].Fixed != "" {
					backed[p[1].Fixed] = true
				}
			}
			continue
		}
		for _, e := range r.Events {
			if e.Fixed != "" {
				backed[e.Fixed] = true
			}
		}
	}
	if len(dropped) == 0 {
		return a.Action.FixedVersions
	}
	var out []string
	for _, f := range a.Action.FixedVersions {
		if dropped[f] && !backed[f] {
			continue
		}
		out = append(out, f)
	}
	return out
}

// Fix is the fixed version to recommend for an installed version.
type Fix struct {
	Version string `json:"version"`
	// OtherMajor is true when Version is in a higher major line than the
	// installed version, so the title says "(a new major version)" (R604).
	OtherMajor bool `json:"other_major"`
	// NoFix is true when no fixed version qualifies.
	NoFix bool `json:"no_fix"`
	// Unknown is true when the data cannot tell whether a fix exists: the
	// matched entry has no range, the installed version cannot be compared,
	// or an inverted range leaves the match in doubt (ruling R472). NoFix is then false, because "no fix" is a
	// claim that only a usable range can prove (agent dry run, M3). ChooseFix
	// never sets it; the finding does, from the reasons of the match.
	Unknown bool `json:"unknown,omitempty"`
	// LastAffected is set with Unknown when the interval that holds the
	// installed version closes with a last_affected event: it is the version
	// X up to which the data says the flaw is present. The data names no
	// version that fixes it, and it does not prove that none exists (ruling
	// R483). ChooseFix never sets it.
	LastAffected string `json:"last_affected,omitempty"`
	// Lowest is the lowest version that fixes this flaw, set only when
	// Version moved up to a version that no known record affects (ruling
	// R614). ChooseFix never sets it; Fix.WithTarget does.
	Lowest string `json:"lowest,omitempty"`
	// StillHas lists the IDs of the records that still affect Version when
	// the walk to a clean target could not clear them (ruling R614).
	StillHas []string `json:"still_has,omitempty"`
	// NeededBy is the Go module whose fix version requires Version of this
	// module, and NeededByVersion is that fix version. They are set only when
	// the engine raised Version for that reason (ruling R641); go get refuses
	// a command that names a lower version.
	NeededBy        string `json:"needed_by,omitempty"`
	NeededByVersion string `json:"needed_by_version,omitempty"`
}

// ChooseFix picks the lowest fixed version above installed in the same major
// line (pipeline ruling 3). With none, it picks the lowest fixed version in a
// higher major with OtherMajor set. It never picks a lower major, because that
// would tell the person to downgrade.
//
// A fixed version that cannot be compared is skipped: it cannot be shown to be
// above installed, and a guess could point at a version that is not a fix.
// Ecosystems with no major rule (Debian, Alpine, Ubuntu) take the lowest fixed
// version above installed. If only the major of installed is unknown, the
// same rule applies, without a claim about the line.
func ChooseFix(ecosystem, installed string, fixed []string) Fix {
	var above []string
	for _, f := range fixed {
		// The list holds the raw event values, so "ESR68.6" is read as 68.6
		// here, and the fix that is named has no prefix (the same rule as the
		// range check).
		f = eventValue(f)
		// A date is the fix of another version line when installed does not
		// start with a year (design 2026-12-07), so it is never named here.
		if dateOfOtherLine(ecosystem, f, installed) {
			continue
		}
		c, err := version.Compare(ecosystem, f, installed)
		if err == nil && c > 0 {
			above = append(above, f)
		}
	}
	if len(above) == 0 {
		return Fix{NoFix: true}
	}

	installedMajor, err := version.Major(ecosystem, installed)
	if err != nil || installedMajor == "" {
		return Fix{Version: lowest(ecosystem, above)}
	}

	var same, other []string
	for _, f := range above {
		m, err := version.Major(ecosystem, f)
		switch {
		case err != nil:
			// The major of this fix cannot be named, so it cannot be placed in a line.
		case m == installedMajor:
			same = append(same, f)
		default:
			other = append(other, f)
		}
	}
	if len(same) > 0 {
		return Fix{Version: lowest(ecosystem, same)}
	}
	if len(other) > 0 {
		return Fix{Version: lowest(ecosystem, other), OtherMajor: true}
	}
	return Fix{NoFix: true}
}

// lowest returns the lowest of versions. ChooseFix compared each against
// installed, so they are comparable with each other except two with equal
// numbers and other suffixes ("1.1.1za" and "1.1.1zg", ruling R65); of such
// a pair the first stays, which is still a fixed version above installed.
func lowest(ecosystem string, versions []string) string {
	best := versions[0]
	for _, v := range versions[1:] {
		if c, err := version.Compare(ecosystem, v, best); err == nil && c < 0 {
			best = v
		}
	}
	return best
}
