package match

import (
	"errors"
	"fmt"
	"path/filepath"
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
	// ReasonRangeInverted marks a record with a range that closes below
	// where it opens, such as "introduced 1.17, fixed 1.3", when nothing in
	// the record proves a hit (rulings R430 and R470). Such a range is a
	// data error and cannot rule the installed version out.
	ReasonRangeInverted      = "range_inverted"
	ReasonHomebrewVsUpstream = "homebrew_vs_upstream"
	ReasonVendorBuild        = "vendor_build"
	// ReasonCaskVersionMayLag marks a cask of a self-updating app: the
	// Caskroom version can be older than the app on disk (ruling R10).
	ReasonCaskVersionMayLag = "cask_version_may_lag"
	// ReasonChromeChannelPrefix is followed by the Chrome channel, for example
	// chrome_channel_extended.
	ReasonChromeChannelPrefix = "chrome_channel_"
	// ReasonGoLineIsAFloor marks the standard library of a go.mod: the go
	// line is the lowest Go that may build the module, not the Go that does.
	ReasonGoLineIsAFloor = "go_line_is_a_floor"
	// ReasonBrowserEngine marks a finding of the engine that an app ships
	// (Chromium in Arc, Gecko in Zen): the records are those of Chrome or
	// Firefox, and the app may build, patch or lag its engine in its own way.
	ReasonBrowserEngine = "browser_engine"
)

// Feed hints that the engine reads or adds.
const (
	hintMappingNotExact = "mapping_not_exact"
	// HintNoVersionRange marks an entry with no range. It is exported because
	// such a match says nothing about a fix, and the finding tells that apart
	// from "no fix" (agent dry run, M3).
	HintNoVersionRange = "no_version_range"
)

// ErrNoEcosystem means a component that must be checked against records
// reached the matcher with no ecosystem. Skipping it would drop it without a
// word, so the match stops instead.
var ErrNoEcosystem = errors.New("component has no ecosystem")

// Match is one component affected by one record. Affected is the entry of the
// record that names the component, less the fixed versions that only an
// inverted range names (ruling R431). Version is the version that decided the
// match: the running version of an app or the version on disk (ruling R12);
// the fix choice, the finding key and the relaunch action use it. Confidence
// is Certain only when Reasons is empty.
type Match struct {
	Component  inventory.Component
	Record     feed.Record
	Affected   feed.Affected
	Version    string
	Confidence string
	Reasons    []string
	// Target is the clean fix target of the match, set only when it differs
	// from the fix that ChooseFix gives or still has a flaw (ruling R603).
	// It is computed here because only here are all records of the package
	// at hand, and it is kept in the stored match row.
	Target *Target
}

// MatchAll matches each resolved component against the records that name its
// package. The result is ordered by component, then by record ID, so two scans
// of the same Mac give the same list.
//
// A version that cannot be compared counts as affected with the reason
// version_not_comparable: hiding a real problem behind a guess is the second
// worst outcome (docs/conventions/doubt-means-not-sure.md). A record with an
// inverted range and no proven hit counts as affected with the reason
// range_inverted, for the same reason (rulings R430 and R470). Any other error stops
// the match, because a partial list would read as fewer problems.
func MatchAll(db *edb.DB, comps []inventory.Component) ([]Match, error) {
	var out []Match
	for _, c := range comps {
		// A base image is checked against end-of-life data, not records.
		if c.Kind == inventory.KindBaseImage {
			continue
		}
		if c.Ecosystem == "" {
			return nil, fmt.Errorf("%s %q at %q: %w", c.Kind, c.Name, c.Location.Path, ErrNoEcosystem)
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
				m.Target = targetFor(c, m, recs)
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// matchRecord checks the entries of rec that name c, with each version that
// c may run. A record can name one package in several entries; one match per
// record is enough. A proven match wins over an entry or a version that cannot
// be compared, the same rule Affects follows inside one entry, and the running
// version wins over the version on disk because it is the copy that is
// exposed now.
//
// An entry with an inverted range is weaker than one that cannot be
// compared, so the reason version_not_comparable wins. An entry that cleanly
// misses does not outweigh it: the inverted range may hide the real interval,
// so the record stays a doubt (rulings R430 and R470).
func matchRecord(c inventory.Component, rec feed.Record) (Match, bool, error) {
	name := edb.NormalizeName(c.Ecosystem, c.Name)
	var doubtEntry, invertedEntry *feed.Affected
	var doubtVersion, invertedVersion string
	for _, v := range checkedVersions(c) {
		for i := range rec.Affected {
			a := rec.Affected[i]
			// RecordsFor finds the record by any of its entries, so the entries
			// of other packages and ecosystems are skipped here.
			if a.Ecosystem != c.Ecosystem || edb.NormalizeName(a.Ecosystem, a.Package) != name {
				continue
			}
			hit, err := Affects(compareEcosystem(a), a, v)
			switch {
			// This case comes before the generic error case, which would stop
			// the whole scan for one wrong record.
			case errors.Is(err, ErrRangeInverted):
				if invertedEntry == nil {
					invertedEntry, invertedVersion = &rec.Affected[i], v
				}
			case errors.Is(err, version.ErrNotComparable):
				if doubtEntry == nil {
					doubtEntry, doubtVersion = &rec.Affected[i], v
				}
			case err != nil:
				return Match{}, false, err
			case hit:
				return newMatch(c, rec, a, v, ""), true, nil
			}
		}
	}
	if doubtEntry != nil {
		return newMatch(c, rec, *doubtEntry, doubtVersion, ReasonVersionNotComparable), true, nil
	}
	if invertedEntry != nil {
		return newMatch(c, rec, *invertedEntry, invertedVersion, ReasonRangeInverted), true, nil
	}
	return Match{}, false, nil
}

// checkedVersions lists the versions to check, the preferred one first. An app
// that still runs another copy than the one on disk is exposed through the
// running copy until a relaunch, and through the copy on disk after it, so
// both are checked (ruling R12). A running version that cannot be compared is
// checked too: it then counts as affected and not sure, unless a proven match
// is found.
func checkedVersions(c inventory.Component) []string {
	if c.App != nil && c.App.RunningVersion != "" && c.App.RunningVersion != c.Version {
		return []string{c.App.RunningVersion, c.Version}
	}
	return []string{c.Version}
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

// newMatch makes the match of one entry. doubt is the reason that the entry
// could not decide (version_not_comparable or range_inverted), or "" for a
// proven match. The entry keeps only the fixed versions that a usable range
// backs (ruling R431), so every user of the match, the fix choice and the
// action type alike, sees the same list.
func newMatch(c inventory.Component, rec feed.Record, a feed.Affected, v string, doubt string) Match {
	reasons := reasonsFor(c, rec, a, doubt)
	conf := Certain
	if len(reasons) > 0 {
		conf = NotSure
	}
	a.Action.FixedVersions = usableFixedVersions(compareEcosystem(a), a)
	return Match{Component: c, Record: rec, Affected: a, Version: v, Confidence: conf, Reasons: reasons}
}

// reasonsFor lists every doubt about a match, the record hints first in record
// order and then the engine reasons, each once. Any reason makes the match
// not_sure.
func reasonsFor(c inventory.Component, rec feed.Record, a feed.Affected, doubt string) []string {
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
		add(HintNoVersionRange)
	}
	if doubt != "" {
		add(doubt)
	}
	// Engine design 5.5: a Homebrew build can carry a backported fix that the
	// upstream records of Node.js and CPython cannot see. A formula is always
	// a Homebrew build. Homebrew records use Homebrew versions, so they are
	// not doubted here. A formula that Resolve mapped to an upstream product
	// (ecosystem Flare:macapp) is matched with upstream records too.
	homebrew := c.Kind == inventory.KindFormula || (c.Runtime != nil && c.Runtime.Manager == "homebrew")
	if homebrew && (a.Ecosystem == feed.EcoRuntime || a.Ecosystem == feed.EcoMacApp) {
		add(ReasonHomebrewVsUpstream)
	}
	// Ruling R10: a self-updating app updates itself, so the cask folder can
	// show an older version than the one that runs.
	if c.Kind == inventory.KindCask && c.SelfUpdates {
		add(ReasonCaskVersionMayLag)
	}
	// Apple builds its own Python and other tools, with fixes and version
	// numbers of its own.
	if c.Runtime != nil && c.Runtime.Manager == "apple" {
		add(ReasonVendorBuild)
	}
	// The go.mod extractor gives the standard library the version of the go
	// line, but that line is only the lowest Go that may build the module:
	// the local go command, a toolchain line or GOTOOLCHAIN can pick a newer
	// one, which may not have the flaw. govulncheck and osv-scanner never
	// report stdlib from the go line (live QA, 2026-11-04). The standard
	// library of an installed Go is a runtime component and stays certain.
	// The engine sets StdlibBuild when it worked out the Go that builds the
	// module and gave the component that version (ruling R58).
	if c.Kind == inventory.KindPackage && c.Ecosystem == "Go" && c.Name == "stdlib" && filepath.Base(c.Location.Path) == "go.mod" &&
		(c.Dep == nil || !c.Dep.StdlibBuild) {
		add(ReasonGoLineIsAFloor)
	}
	// The engine component of an app is matched with the records of Chrome or
	// Firefox, which do not know the app's own build of the engine.
	if c.App != nil && c.App.HostProduct != "" {
		add(ReasonBrowserEngine)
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
