package match

import "github.com/deiu/flare/internal/version"

// Fix is the fixed version to recommend for an installed version.
type Fix struct {
	Version string `json:"version"`
	// OtherMajor is true when Version is in a higher major line than the
	// installed version, so the advice is "upgrade to a supported major".
	OtherMajor bool `json:"other_major"`
	// NoFix is true when no fixed version qualifies.
	NoFix bool `json:"no_fix"`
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
