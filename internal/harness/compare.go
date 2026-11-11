package harness

import (
	"path/filepath"
	"strings"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// Difference types (engine design 4.3).
const (
	FlareOnlyCertain  = "flare_only_certain"
	FlareOnlyNotSure  = "flare_only_not_sure"
	Missed            = "missed"
	UrgencyDiffers    = "urgency_differs"
	confidenceCertain = "certain"
)

// Difference is one place where Flare and the reference tools do not agree.
// Key is the finding key for a difference that has a Flare finding, and a key
// made of ecosystem, name, version and ID for a missed finding.
type Difference struct {
	Type  string
	Key   string
	Flare *finding.Finding
	Tools []ToolFinding
}

// FindingIDs returns every ID that names the finding's vulnerability, for
// the groups that JoinIDs takes.
func FindingIDs(f finding.Finding) []string {
	return unionIDs([]string{f.VulnID, f.RecordID}, f.Aliases)
}

func versionKey(v string) string { return strings.TrimPrefix(v, "v") }

func componentKey(ecosystem, name, version string) string {
	v := versionKey(version)
	if ecosystem == "PyPI" {
		v = pep440Release(v)
	}
	return ecosystem + "|" + edb.NormalizeName(ecosystem, name) + "|" + v
}

// pep440Release writes a version that is only a release number in one form:
// PEP 440 reads each part as a number and calls "2.10", "2.10.0" and
// "02.010" equal, and osv-scanner writes the second for a requirements.txt
// pin of the first. So leading zeros and trailing zero parts go. A version
// with any other part is kept as it is.
func pep440Release(v string) string {
	parts := strings.Split(v, ".")
	for i, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return v
		}
		if parts[i] = strings.TrimLeft(p, "0"); parts[i] == "" {
			parts[i] = "0"
		}
	}
	for len(parts) > 1 && parts[len(parts)-1] == "0" {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, ".")
}

// locationAgrees is true when the tool gives no location, or when it names
// the place of the component: its path, lock file, image or the folder that
// holds one of them. Tools name a folder or a file, and Flare keeps both.
func locationAgrees(toolLoc string, c inventory.Component) bool {
	if toolLoc == "" {
		return true
	}
	places := []string{c.Location.Path, c.Location.ImageRef, c.Location.ImageDigest}
	if c.Dep != nil && c.Dep.LockFile != "" {
		lock := c.Dep.LockFile
		places = append(places, lock)
		if !filepath.IsAbs(lock) && c.Location.Repo != "" {
			places = append(places, filepath.Join(c.Location.Repo, lock))
		}
	}
	// osv-scanner names an image by its tag and digest ("alpine:3.12.0@sha256:…"),
	// and Flare keeps the digest apart, so the digest decides.
	if d := c.Location.ImageDigest; d != "" && strings.HasSuffix(toolLoc, "@"+d) {
		return true
	}
	clean := filepath.Clean(toolLoc)
	// osv-scanner names a Go module by its go.sum, and Flare by its go.mod.
	// Both files of one folder are the same module.
	if filepath.Base(clean) == "go.sum" && filepath.Base(c.Location.Path) == "go.mod" &&
		filepath.Dir(filepath.Clean(c.Location.Path)) == filepath.Dir(clean) {
		return true
	}
	for _, p := range places {
		if p == "" {
			continue
		}
		if p == toolLoc || filepath.Clean(p) == clean || filepath.Dir(p) == clean {
			return true
		}
	}
	return false
}

// cellarFormula returns the formula folder and the version folder of a
// mapped Homebrew formula component (ruling R61), read from the path
// ".../Cellar/<formula>/<version>". Flare names such a component by the
// upstream product, so the Cellar path is the only trace of the formula name
// that `brew vulns` uses. It returns empty strings for any other component.
func cellarFormula(c inventory.Component) (formula, version string) {
	if c.Kind != inventory.KindFormula || c.Ecosystem != "Flare:macapp" {
		return "", ""
	}
	parts := strings.Split(filepath.ToSlash(filepath.Clean(c.Location.Path)), "/")
	for i, p := range parts {
		if p == "Cellar" && i+2 < len(parts) {
			return parts[i+1], parts[i+2]
		}
	}
	return "", ""
}

// withoutRevision drops the Homebrew revision ("3.6.4_1" is "3.6.4"), which
// the mapped component's version already lacks.
func withoutRevision(v string) string {
	if i := strings.LastIndex(v, "_"); i > 0 {
		return v[:i]
	}
	return v
}

// agreeMappedFormula is true when a `brew vulns` item is the same finding as
// the mapped formula finding f: same formula folder, same installed version
// and the same vulnerability.
func agreeMappedFormula(f finding.Finding, t ToolFinding, ids *IDSets) bool {
	formula, version := cellarFormula(f.Component)
	return t.Ecosystem == "Homebrew" && formula != "" && formula == t.Package &&
		versionKey(withoutRevision(version)) == versionKey(withoutRevision(t.Version)) &&
		ids.Same(FindingIDs(f), t.IDs)
}

func agree(f finding.Finding, t ToolFinding, ids *IDSets) bool {
	return agreeMappedFormula(f, t, ids) || componentKey(f.Component.Ecosystem, f.Component.Name, f.Component.Version) ==
		componentKey(t.Ecosystem, t.Package, t.Version) &&
		locationAgrees(t.Location, f.Component) &&
		ids.Same(FindingIDs(f), t.IDs)
}

// Compare finds the differences between Flare's findings and the tools'.
// A hidden Flare finding takes part only in the missed check: a tool finding
// that matches one is not missed, and Flare does not need a tool to agree
// with a finding that it hides.
func Compare(flare []finding.Finding, tools []ToolFinding, ids *IDSets) []Difference {
	// The caller's sets hold the alias groups of the records. Every group of
	// the findings and of the tools is added here, so that a caller who forgot
	// them cannot turn a GHSA-only report of a CVE finding into two false
	// differences.
	groups := make([][]string, 0, len(flare)+len(tools))
	for _, f := range flare {
		groups = append(groups, FindingIDs(f))
	}
	for _, t := range tools {
		groups = append(groups, t.IDs)
	}
	ids = ids.with(groups...)

	// Only vulnerability and malicious findings have a reference-tool
	// counterpart; end-of-life and OS release findings are left out.
	var comparable []finding.Finding
	for _, f := range flare {
		if f.Kind == finding.KindVuln || f.Kind == finding.KindMalicious {
			comparable = append(comparable, f)
		}
	}
	flare = comparable

	// Indexing by component keeps the work near linear on a big scan.
	toolsByComponent := map[string][]int{}
	for i, t := range tools {
		k := componentKey(t.Ecosystem, t.Package, t.Version)
		toolsByComponent[k] = append(toolsByComponent[k], i)
	}
	flareByComponent := map[string][]int{}
	for i, f := range flare {
		k := componentKey(f.Component.Ecosystem, f.Component.Name, f.Component.Version)
		flareByComponent[k] = append(flareByComponent[k], i)
	}
	// A mapped formula joins a Homebrew tool item by the formula name, which
	// the component key does not hold.
	brewTools := map[string][]int{}
	for i, t := range tools {
		if t.Ecosystem == "Homebrew" {
			brewTools[t.Package] = append(brewTools[t.Package], i)
		}
	}
	mappedFlare := map[string][]int{}
	for i, f := range flare {
		if formula, _ := cellarFormula(f.Component); formula != "" {
			mappedFlare[formula] = append(mappedFlare[formula], i)
		}
	}

	var diffs []Difference
	for i := range flare {
		f := &flare[i]
		if f.Tier == finding.Hidden {
			continue
		}
		var matched []ToolFinding
		candidates := toolsByComponent[componentKey(f.Component.Ecosystem, f.Component.Name, f.Component.Version)]
		if formula, _ := cellarFormula(f.Component); formula != "" {
			candidates = append(candidates[:len(candidates):len(candidates)], brewTools[formula]...)
		}
		for _, ti := range candidates {
			if agree(*f, tools[ti], ids) {
				matched = append(matched, tools[ti])
			}
		}
		switch {
		case len(matched) == 0 && f.Confidence == confidenceCertain:
			diffs = append(diffs, Difference{Type: FlareOnlyCertain, Key: f.Key, Flare: f})
		case len(matched) == 0:
			diffs = append(diffs, Difference{Type: FlareOnlyNotSure, Key: f.Key, Flare: f})
		case urgencyDiffers(*f, matched):
			diffs = append(diffs, Difference{Type: UrgencyDiffers, Key: f.Key, Flare: f, Tools: matched})
		}
	}

	for _, t := range tools {
		known := false
		candidates := flareByComponent[componentKey(t.Ecosystem, t.Package, t.Version)]
		if t.Ecosystem == "Homebrew" {
			candidates = append(candidates[:len(candidates):len(candidates)], mappedFlare[t.Package]...)
		}
		for _, fi := range candidates {
			if agree(flare[fi], t, ids) {
				known = true
				break
			}
		}
		if !known {
			diffs = append(diffs, Difference{Type: Missed, Key: toolKey(t), Tools: []ToolFinding{t}})
		}
	}
	return diffs
}

// urgencyDiffers is true when a tool that agrees on the finding names a
// different severity, or a different fixed version. A tool that gives no
// value for one of them is not a disagreement. A tool that names a fix while
// Flare says there is none is.
func urgencyDiffers(f finding.Finding, matched []ToolFinding) bool {
	for _, t := range matched {
		if t.Severity != "" && f.Severity.Level != "" && t.Severity != f.Severity.Level {
			return true
		}
		if t.Fixed == "" {
			continue
		}
		// An unknown fix names no fix either, so a tool that names one is
		// still worth a look, as it was when Flare called it no fix.
		if f.Fix.NoFix || f.Fix.Unknown || (f.Fix.Version != "" && versionKey(f.Fix.OwnVersion()) != versionKey(t.Fixed)) {
			return true
		}
	}
	return false
}

// toolKey is the key of a missed finding: the finding key without the kind
// and the location, which a tool does not give. The CVE ID is the primary ID
// when the tool names one.
func toolKey(t ToolFinding) string {
	id := ""
	for _, x := range t.IDs {
		if strings.HasPrefix(strings.ToUpper(x), "CVE-") {
			id = x
			break
		}
	}
	if id == "" && len(t.IDs) > 0 {
		id = t.IDs[0]
	}
	return strings.Join([]string{t.Ecosystem, t.Package, versionKey(t.Version), id}, "|")
}
