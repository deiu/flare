package match

import (
	"slices"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/version"
)

// maxTargetMoves is how many times the walk to a clean fix target may move.
// A package with more chained flaws than this is rare, and the walk must end.
const maxTargetMoves = 10

// Target is the fix target of one match after the check against every record
// of the package (agent dry run 3, P2, ruling R614). ChooseFix gives From, the
// lowest version that fixes this flaw; that version can have a flaw of its
// own (lodash 4.18.0 fixes one flaw and has another that 4.18.1 fixes), and
// a person who updates to it then has to scan and update again. Version is
// the lowest version at or above From, in the line of From, that no record
// affects with proof, else From when the walk cannot reach one.
type Target struct {
	From    string `json:"from"`
	Version string `json:"version"`
	// Passed lists, for each version that the walk left, the IDs of the
	// records that affect it, so that the steps can say why.
	Passed []TargetHit `json:"passed,omitempty"`
	// StillHas lists the IDs of the records that still affect Version when
	// the walk could not clear them: a record has no fix in the line or is
	// malicious (Version is then From), or the limit of moves came first.
	StillHas []string `json:"still_has,omitempty"`
	// Blocked is the version that the walk did not move to, with the records
	// that affect it, when a record there has no fix in the line or is
	// malicious. Version then stays at From.
	Blocked *TargetHit `json:"blocked,omitempty"`
	// NeededBy and NeededByVersion are set when the engine raised Version
	// because the go.mod of another module of the same go.mod file, at its
	// own fix version, requires this module at that version (ruling R641).
	// The match step never sets them, and a stored match never holds them.
	NeededBy        string `json:"needed_by,omitempty"`
	NeededByVersion string `json:"needed_by_version,omitempty"`
}

// TargetHit is the set of records that affect one version that the walk left.
type TargetHit struct {
	Version string   `json:"version"`
	IDs     []string `json:"ids"`
}

// WithTarget returns f with the clean target applied. A target made for
// another fix is ignored, so that a stored match never changes a fix that it
// was not made for. Lowest is set only when the version moved.
func (f Fix) WithTarget(t *Target) Fix {
	if t == nil || f.NoFix || f.Unknown || f.Version == "" || f.Version != t.From {
		return f
	}
	if t.Version != f.Version {
		f.Lowest = f.Version
		f.Version = t.Version
	}
	f.StillHas = slices.Clone(t.StillHas)
	f.NeededBy, f.NeededByVersion = t.NeededBy, t.NeededByVersion
	return f
}

// OwnVersion is the lowest version that fixes the flaw of this fix: Lowest
// when the target moved, else Version.
func (f Fix) OwnVersion() string {
	if f.Lowest != "" {
		return f.Lowest
	}
	return f.Version
}

// targetFor walks the fix of m to a version with no known flaw. recs are
// every record of the package of the component. It gives nil when nothing
// changes: no walk applies, the fix version has no flaw, or the walk could
// not say anything more.
//
// The walk is limited to the packages of a lock file (KindPackage), where the
// person picks any version of the same line and the records name versions
// exactly. A Homebrew formula or a cask moves with its tap, an app with its
// maker, and an image package with its distro release: for them a fixed
// version is not a version that the person can choose between (ruling R614).
// A malicious record and an unknown or missing fix are never changed.
//
// Only a proven hit moves the target (doubt-means-not-sure): a record that
// cannot compare the version, has an inverted range, has no range or carries
// a confidence hint proves nothing about the version, and a guess here would
// send the person to a version that is not better. The walk stays in the
// major line of the fix, because a fix in another major is a bigger step
// than the one that ChooseFix chose, and the line of the action does not
// change (R453).
func targetFor(c inventory.Component, m Match, recs []feed.Record) *Target {
	if c.Kind != inventory.KindPackage || m.Record.Kind != feed.KindVuln {
		return nil
	}
	eco := compareEcosystem(m.Affected)
	fix := ChooseFix(eco, m.Version, m.Affected.Action.FixedVersions)
	if fix.NoFix || fix.Version == "" {
		return nil
	}
	line, err := version.Major(eco, fix.Version)
	if err != nil {
		return nil
	}
	t := &Target{From: fix.Version, Version: fix.Version}
	var fromIDs []string
	for moves := 0; ; moves++ {
		hits := provenHits(c, recs, t.Version)
		if len(hits) == 0 {
			break
		}
		ids := make([]string, len(hits))
		for i, h := range hits {
			ids[i] = h.id
		}
		if moves == 0 {
			fromIDs = ids
		}
		next, ok := nextTarget(eco, hits, t.Version, line)
		if !ok {
			// Every version that the walk left had a hit, so none is clean.
			// Moving on would trade a flaw that has a fix for one that has
			// none, or for a malicious package, so the target goes back to
			// the fix that ChooseFix gave and names what that version has.
			t.Blocked = &TargetHit{Version: t.Version, IDs: ids}
			t.Version, t.Passed, t.StillHas = t.From, nil, fromIDs
			if t.Blocked.Version == t.From {
				t.Blocked = nil
			}
			break
		}
		if moves == maxTargetMoves {
			// Each hit of this version has a fix in the line, so staying
			// here is no worse than the version that the walk started at.
			t.StillHas = ids
			break
		}
		t.Passed = append(t.Passed, TargetHit{Version: t.Version, IDs: ids})
		t.Version = next
	}
	if t.Version == t.From && len(t.StillHas) == 0 {
		return nil
	}
	return t
}

// hit is one record that affects a version with proof, with the fixed
// versions of each entry that proves it.
type hit struct {
	id        string
	fixes     [][]string
	eco       string
	malicious bool
}

// provenHits lists the records that affect v with no doubt, ordered by
// record ID as RecordsFor gives them.
func provenHits(c inventory.Component, recs []feed.Record, v string) []hit {
	name := edb.NormalizeName(c.Ecosystem, c.Name)
	var out []hit
	for _, rec := range recs {
		if rec.Kind != feed.KindVuln && rec.Kind != feed.KindMalicious {
			continue
		}
		if slices.ContainsFunc(rec.ConfidenceHints, func(h string) bool { return h != HintNoVersionRange }) {
			continue
		}
		var h hit
		for _, a := range rec.Affected {
			if a.Ecosystem != c.Ecosystem || edb.NormalizeName(a.Ecosystem, a.Package) != name {
				continue
			}
			// An entry with no range affects every version, which proves
			// nothing about v.
			if len(a.Ranges) == 0 && len(a.Versions) == 0 {
				continue
			}
			eco := compareEcosystem(a)
			// An error is a doubt, either a version that cannot be compared
			// or an inverted range, and a doubt moves nothing.
			if ok, err := Affects(eco, a, v); err != nil || !ok {
				continue
			}
			h.id, h.eco, h.malicious = rec.ID, eco, rec.Kind == feed.KindMalicious
			h.fixes = append(h.fixes, usableFixedVersions(eco, a))
		}
		if h.id != "" {
			out = append(out, h)
		}
	}
	return out
}

// ProvenAt lists the IDs of the records of recs that affect version v of the
// package of c with no doubt, in record order, and whether one of them is a
// malicious record. It is the check of one version that the walk to a clean
// target makes (R614), for a version that the engine chose by other means
// (R641): a doubt proves nothing, so it is not listed.
func ProvenAt(c inventory.Component, recs []feed.Record, v string) (ids []string, malicious bool) {
	for _, h := range provenHits(c, recs, v) {
		ids = append(ids, h.id)
		malicious = malicious || h.malicious
	}
	return ids, malicious
}

// DoubtAt says that a record of the package of c may affect version v while
// it does not prove it: the record has a confidence hint other than
// no_version_range, its entry has no range, or the range cannot compare v.
// ProvenAt leaves such a record out, so a caller that would say that the
// feed has no flaw at v asks this too (doubt-means-not-sure, R719).
func DoubtAt(c inventory.Component, recs []feed.Record, v string) bool {
	name := edb.NormalizeName(c.Ecosystem, c.Name)
	for _, rec := range recs {
		if rec.Kind != feed.KindVuln && rec.Kind != feed.KindMalicious {
			continue
		}
		hinted := slices.ContainsFunc(rec.ConfidenceHints, func(h string) bool { return h != HintNoVersionRange })
		for _, a := range rec.Affected {
			if a.Ecosystem != c.Ecosystem || edb.NormalizeName(a.Ecosystem, a.Package) != name {
				continue
			}
			if len(a.Ranges) == 0 && len(a.Versions) == 0 {
				return true
			}
			if ok, err := Affects(compareEcosystem(a), a, v); err != nil || ok && hinted {
				return true
			}
		}
	}
	return false
}

// nextTarget gives the lowest version in the given line that is above cur and
// fixes every hit, or false when a hit has no fix in the line. A hit that two
// entries prove needs the fix of both.
func nextTarget(eco string, hits []hit, cur, line string) (string, bool) {
	next := ""
	for _, h := range hits {
		for _, fixes := range h.fixes {
			low := ""
			for _, f := range fixes {
				// The list holds raw event values, so "ESR68.6" is read as
				// 68.6, the same rule as ChooseFix.
				f = eventValue(f)
				if c, err := version.Compare(h.eco, f, cur); err != nil || c <= 0 {
					continue
				}
				if m, err := version.Major(eco, f); err != nil || m != line {
					continue
				}
				if low == "" || less(h.eco, f, low) {
					low = f
				}
			}
			if low == "" {
				return "", false
			}
			if next == "" || less(h.eco, next, low) {
				next = low
			}
		}
	}
	return next, next != ""
}

// less reports whether a is below b. Versions that cannot be compared are not
// below each other, so the first one found stays.
func less(eco, a, b string) bool {
	c, err := version.Compare(eco, a, b)
	return err == nil && c < 0
}
