package match

import (
	"errors"
	"fmt"
	"slices"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/version"
)

// Confidence values of a match.
const (
	Certain = "certain"
	NotSure = "not_sure"
)

// Confidence reasons that the engine adds to the feed hints. The feed hints
// are kept as the feed writes them.
const (
	ReasonVersionNotComparable = "version_not_comparable"
	ReasonHomebrewVsUpstream   = "homebrew_vs_upstream"
	ReasonVendorBuild          = "vendor_build"
	// ReasonChromeChannelPrefix is followed by the Chrome channel, for example
	// chrome_channel_extended.
	ReasonChromeChannelPrefix = "chrome_channel_"
)

// Feed hints that the engine reads or adds.
const (
	hintMappingNotExact = "mapping_not_exact"
	hintNoVersionRange  = "no_version_range"
)

// Match is one component affected by one record. Affected is the entry of the
// record that names the component. Confidence is Certain only when Reasons is
// empty.
type Match struct {
	Component  inventory.Component
	Record     feed.Record
	Affected   feed.Affected
	Confidence string
	Reasons    []string
}

// MatchAll matches each resolved component against the records that name its
// package. The result is ordered by component, then by record ID, so two scans
// of the same Mac give the same list.
//
// A version that cannot be compared counts as affected with the reason
// version_not_comparable: hiding a real problem behind a guess is the second
// worst outcome (docs/conventions/doubt-means-not-sure.md). Any other error
// stops the match, because a partial list would read as fewer problems.
func MatchAll(db *edb.DB, comps []inventory.Component) ([]Match, error) {
	var out []Match
	for _, c := range comps {
		// A base image has no ecosystem: it is checked against end-of-life
		// data, not records. Resolve sends every other component without a
		// covered ecosystem to the not checked list.
		if c.Ecosystem == "" {
			continue
		}
		recs, err := db.RecordsFor(c.Ecosystem, c.Name)
		if err != nil {
			return nil, fmt.Errorf("records for %s %s: %w", c.Ecosystem, c.Name, err)
		}
		// RecordsFor already returns the records ordered by ID.
		for _, rec := range recs {
			m, ok, err := matchRecord(c, rec)
			if err != nil {
				return nil, fmt.Errorf("match %s %s against %s: %w", c.Ecosystem, c.Name, rec.ID, err)
			}
			if ok {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// matchRecord checks the entries of rec that name c. A record can name one
// package in several entries; one match per record is enough, and a proven
// match wins over an entry that cannot be compared, the same rule Affects
// follows inside one entry.
func matchRecord(c inventory.Component, rec feed.Record) (Match, bool, error) {
	name := edb.NormalizeName(c.Ecosystem, c.Name)
	var doubtful *feed.Affected
	for i := range rec.Affected {
		a := rec.Affected[i]
		// RecordsFor finds the record by any of its entries, so the entries of
		// other packages and ecosystems are skipped here.
		if a.Ecosystem != c.Ecosystem || edb.NormalizeName(a.Ecosystem, a.Package) != name {
			continue
		}
		eco := compareEcosystem(a)
		hit, err := Affects(eco, a, installedVersion(c, eco))
		switch {
		case errors.Is(err, version.ErrNotComparable):
			if doubtful == nil {
				doubtful = &rec.Affected[i]
			}
		case err != nil:
			return Match{}, false, err
		case hit:
			return newMatch(c, rec, a, false), true, nil
		}
	}
	if doubtful != nil {
		return newMatch(c, rec, *doubtful, true), true, nil
	}
	return Match{}, false, nil
}

// compareEcosystem is the ecosystem to compare versions in (ruling R9). The Go
// standard library and toolchain are lines of their own in the version
// package; every other package uses its feed ecosystem.
func compareEcosystem(a feed.Affected) string {
	if a.Ecosystem == "Go" && (a.Package == "stdlib" || a.Package == "toolchain") {
		return "Go:" + a.Package
	}
	return a.Ecosystem
}

// installedVersion is the version to check. An app that still runs an older
// copy than the one on disk is exposed through the running copy until it is
// relaunched, so that version is checked. A running version that cannot be
// compared proves nothing, and the version on disk is used.
func installedVersion(c inventory.Component, eco string) string {
	if c.App == nil || c.App.RunningVersion == "" {
		return c.Version
	}
	if cmp, err := version.Compare(eco, c.App.RunningVersion, c.Version); err == nil && cmp < 0 {
		return c.App.RunningVersion
	}
	return c.Version
}

func newMatch(c inventory.Component, rec feed.Record, a feed.Affected, notComparable bool) Match {
	reasons := reasonsFor(c, rec, a, notComparable)
	conf := Certain
	if len(reasons) > 0 {
		conf = NotSure
	}
	return Match{Component: c, Record: rec, Affected: a, Confidence: conf, Reasons: reasons}
}

// reasonsFor lists every doubt about a match, the record hints first in record
// order and then the engine reasons, each once. Any reason makes the match
// not_sure.
func reasonsFor(c inventory.Component, rec feed.Record, a feed.Affected, notComparable bool) []string {
	var reasons []string
	add := func(r string) {
		if !slices.Contains(reasons, r) {
			reasons = append(reasons, r)
		}
	}
	for _, h := range rec.ConfidenceHints {
		if h == hintMappingNotExact && channelPicksFirefox(c) {
			continue
		}
		add(h)
	}
	// An entry with no ranges and no versions affects every version, which
	// proves nothing about this one. The OSV converter adds the hint only when
	// it drops every range, so an entry that never had one comes without it.
	if len(a.Ranges) == 0 && len(a.Versions) == 0 {
		add(hintNoVersionRange)
	}
	if notComparable {
		add(ReasonVersionNotComparable)
	}
	// Engine design 5.5: a Homebrew build can carry a backported fix that the
	// upstream records of Node.js and CPython cannot see. A formula is always
	// a Homebrew build. Homebrew records use Homebrew versions, so they are
	// not doubted here.
	homebrew := c.Kind == inventory.KindFormula || (c.Runtime != nil && c.Runtime.Manager == "homebrew")
	if homebrew && a.Ecosystem == feed.EcoRuntime {
		add(ReasonHomebrewVsUpstream)
	}
	// Apple builds its own Python and other tools, with fixes and version
	// numbers of its own.
	if c.Runtime != nil && c.Runtime.Manager == "apple" {
		add(ReasonVendorBuild)
	}
	// Engine design section 8, rule 6: the feed has no data of its own for
	// the Chrome channels other than stable.
	if c.Ecosystem == feed.EcoMacApp && c.Name == "chrome" && c.App != nil && c.App.Channel != "" && c.App.Channel != "stable" {
		add(ReasonChromeChannelPrefix + c.App.Channel)
	}
	return reasons
}

// channelPicksFirefox reports whether the update channel told Resolve which of
// Firefox and Firefox ESR is installed. Then the product is exact and the hint
// mapping_not_exact does not apply (pipeline ruling 6). Only the release and
// esr channels are those two products; a beta, nightly or unknown channel
// keeps the doubt.
func channelPicksFirefox(c inventory.Component) bool {
	if c.Ecosystem != feed.EcoMacApp || c.App == nil {
		return false
	}
	switch {
	case c.Name == "firefox" && c.App.Channel == "release":
		return true
	case c.Name == "firefox-esr" && c.App.Channel == "esr":
		return true
	}
	return false
}
