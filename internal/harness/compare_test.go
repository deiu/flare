package harness

import (
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

func TestJoinIDsJoinsNamesOfOneRecordAndChains(t *testing.T) {
	ids := JoinIDs(
		[]string{"CVE-2021-23337", "GHSA-35jh-r3h4-6jhm"},
		[]string{"GHSA-35jh-r3h4-6jhm", "OSV-2021-1"},
		[]string{"CVE-2020-1", "GHSA-other"},
	)
	cases := []struct {
		name string
		a, b []string
		want bool
	}{
		{"cve and ghsa of one record", []string{"CVE-2021-23337"}, []string{"GHSA-35jh-r3h4-6jhm"}, true},
		{"two groups that share an ID chain together", []string{"CVE-2021-23337"}, []string{"OSV-2021-1"}, true},
		{"case does not matter", []string{"cve-2021-23337"}, []string{"ghsa-35jh-r3h4-6jhm"}, true},
		{"any ID of the lists may match", []string{"X-1", "CVE-2021-23337"}, []string{"Y-1", "OSV-2021-1"}, true},
		{"different vulnerabilities", []string{"CVE-2021-23337"}, []string{"CVE-2020-1"}, false},
		{"unknown IDs are the same only as themselves", []string{"CVE-9"}, []string{"CVE-9"}, true},
		{"unknown IDs that differ", []string{"CVE-9"}, []string{"CVE-10"}, false},
		{"empty lists", nil, []string{"CVE-9"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ids.Same(c.a, c.b); got != c.want {
				t.Errorf("Same(%v, %v) = %v, want %v", c.a, c.b, got, c.want)
			}
		})
	}
	var none *IDSets
	if !none.Same([]string{"CVE-9"}, []string{"CVE-9"}) || none.Same([]string{"CVE-9"}, []string{"CVE-8"}) {
		t.Error("a nil set joins nothing but still equates equal IDs")
	}
}

func mkFinding(eco, name, version, vulnID string, aliases []string, tier, confidence string) finding.Finding {
	c := inventory.Component{
		Ecosystem: eco, Name: name, Version: version,
		Location: inventory.Location{Path: "/repo/package-lock.json", Repo: "/repo"},
	}
	return finding.Finding{
		Key:       finding.Key(c, finding.KindVuln, vulnID),
		Component: c, Kind: finding.KindVuln, VulnID: vulnID, RecordID: vulnID, Aliases: aliases,
		Severity: feed.Severity{Level: "high"}, Fix: match.Fix{Version: "4.17.21"},
		Tier: tier, Confidence: confidence,
	}
}

func TestCompareTypes(t *testing.T) {
	lodashAliases := []string{"GHSA-35jh-r3h4-6jhm"}
	flare := []finding.Finding{
		// Agrees with npm audit, which names it by its GHSA ID.
		mkFinding("npm", "lodash", "4.17.20", "CVE-2021-23337", lodashAliases, finding.Notify, "certain"),
		// No tool reports these two.
		mkFinding("npm", "left-pad", "1.0.0", "CVE-2020-1", nil, finding.Top, "certain"),
		mkFinding("npm", "right-pad", "1.0.0", "CVE-2020-2", nil, finding.List, "not_sure"),
		// Hidden, and a tool reports it: neither flare-only nor missed.
		mkFinding("npm", "hidden-pkg", "1.0.0", "CVE-2020-3", nil, finding.Hidden, "certain"),
		// Hidden and no tool reports it: not a flare-only difference.
		mkFinding("npm", "quiet-pkg", "1.0.0", "CVE-2020-5", nil, finding.Hidden, "certain"),
		// Agrees, but the tool says a different fix.
		mkFinding("PyPI", "Django", "4.2", "CVE-2023-1", nil, finding.Top, "certain"),
	}
	tools := []ToolFinding{
		{Tool: "npm-audit", Ecosystem: "npm", Package: "lodash", Version: "4.17.20",
			Location: "/repo/package-lock.json", IDs: []string{"GHSA-35jh-r3h4-6jhm"}, Severity: "high", Fixed: "4.17.21"},
		{Tool: "osv-scanner", Ecosystem: "npm", Package: "hidden-pkg", Version: "1.0.0", IDs: []string{"CVE-2020-3"}},
		{Tool: "osv-scanner", Ecosystem: "npm", Package: "express", Version: "4.0.0", IDs: []string{"GHSA-xxxx", "CVE-2020-4"}},
		{Tool: "osv-scanner", Ecosystem: "PyPI", Package: "django", Version: "4.2", IDs: []string{"CVE-2023-1"}, Fixed: "4.2.9"},
	}
	ids := JoinIDs(FindingIDs(flare[0]), tools[0].IDs, tools[2].IDs)

	got := Compare(flare, tools, ids)

	byKey := map[string]Difference{}
	for _, d := range got {
		byKey[d.Type+" "+d.Key] = d
	}
	want := []string{
		FlareOnlyCertain + " " + flare[1].Key,
		FlareOnlyNotSure + " " + flare[2].Key,
		Missed + " npm|express|4.0.0|CVE-2020-4",
		UrgencyDiffers + " " + flare[5].Key,
	}
	if len(got) != len(want) {
		t.Fatalf("want %d differences, got %d: %+v", len(want), len(got), got)
	}
	for _, k := range want {
		if _, ok := byKey[k]; !ok {
			t.Errorf("missing difference %q; got %+v", k, got)
		}
	}
	if d := byKey[UrgencyDiffers+" "+flare[5].Key]; len(d.Tools) != 1 || d.Flare == nil {
		t.Errorf("urgency difference must carry the Flare finding and the tool finding: %+v", d)
	}
}

func TestCompareLocationOnlyCountsWhenToolGivesOne(t *testing.T) {
	f := mkFinding("npm", "lodash", "4.17.20", "CVE-2021-23337", nil, finding.Notify, "certain")
	base := ToolFinding{Ecosystem: "npm", Package: "lodash", Version: "4.17.20", IDs: []string{"CVE-2021-23337"}, Severity: "high", Fixed: "4.17.21"}
	cases := []struct {
		name     string
		location string
		want     []string
	}{
		{"no location agrees", "", nil},
		{"lock file path agrees", "/repo/package-lock.json", nil},
		{"folder of the lock file agrees", "/repo", nil},
		{"another place is a different finding", "/other/package-lock.json", []string{FlareOnlyCertain, Missed}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tf := base
			tf.Location = c.location
			var types []string
			for _, d := range Compare([]finding.Finding{f}, []ToolFinding{tf}, JoinIDs()) {
				types = append(types, d.Type)
			}
			if len(types) != len(c.want) {
				t.Fatalf("got %v, want %v", types, c.want)
			}
			for i := range types {
				if types[i] != c.want[i] {
					t.Fatalf("got %v, want %v", types, c.want)
				}
			}
		})
	}
}

// The tools name a place in their own way: osv-scanner names a Go module by
// its go.sum and an image by its tag and digest, while Flare keeps the go.mod
// and the image digest. Live layer 2 showed both as a Flare-only finding plus
// a missed one.
func TestLocationAgreesWithTheToolNamesOfTheSamePlace(t *testing.T) {
	goMod := inventory.Component{Location: inventory.Location{Path: "/repo/go.mod", Repo: "/repo"}}
	image := inventory.Component{Location: inventory.Location{
		ImageRef:    "alpine@sha256:1855",
		ImageDigest: "sha256:1855",
	}}
	cases := []struct {
		name    string
		toolLoc string
		c       inventory.Component
		want    bool
	}{
		{"go.sum beside the go.mod agrees", "/repo/go.sum", goMod, true},
		{"go.sum of another module does not agree", "/other/go.sum", goMod, false},
		{"another file beside the go.mod does not agree", "/repo/package-lock.json", goMod, false},
		{"image tag with the same digest agrees", "alpine:3.12.0@sha256:1855", image, true},
		{"image with another digest does not agree", "alpine:3.12.0@sha256:9999", image, false},
		{"a digest prefix is not the digest", "alpine:3.12.0@sha256:185", image, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := locationAgrees(c.toolLoc, c.c); got != c.want {
				t.Errorf("locationAgrees(%q) = %v, want %v", c.toolLoc, got, c.want)
			}
		})
	}
}

func TestCompareSameComponentWithAnotherVulnerabilityDoesNotAgree(t *testing.T) {
	f := mkFinding("npm", "lodash", "4.17.20", "CVE-2021-23337", nil, finding.Notify, "certain")
	tf := ToolFinding{Ecosystem: "npm", Package: "lodash", Version: "4.17.20", IDs: []string{"CVE-1999-1"}}
	got := Compare([]finding.Finding{f}, []ToolFinding{tf}, JoinIDs())
	if len(got) != 2 || got[0].Type != FlareOnlyCertain || got[1].Type != Missed {
		t.Fatalf("want flare_only_certain and missed, got %+v", got)
	}
}

func TestCompareJoinsIDsItselfWhenTheCallerPassesNone(t *testing.T) {
	// The Flare finding knows only the CVE. npm audit reports only the GHSA.
	// Another tool's finding lists both names, and that is the only link.
	f := mkFinding("npm", "lodash", "4.17.20", "CVE-2021-23337", nil, finding.Notify, "certain")
	npm := ToolFinding{Ecosystem: "npm", Package: "lodash", Version: "4.17.20", IDs: []string{"GHSA-35jh-r3h4-6jhm"}, Severity: "high", Fixed: "4.17.21"}
	osv := ToolFinding{Ecosystem: "npm", Package: "lodash", Version: "4.17.20", IDs: []string{"CVE-2021-23337", "GHSA-35jh-r3h4-6jhm"}, Severity: "high"}
	for name, ids := range map[string]*IDSets{"empty": JoinIDs(), "nil": nil} {
		if got := Compare([]finding.Finding{f}, []ToolFinding{npm, osv}, ids); len(got) != 0 {
			t.Errorf("%s set: a GHSA report of a CVE finding must agree, got %+v", name, got)
		}
	}
}

func TestCompareFindingAliasMeetsGHSAOnlyToolReportWithNoCallerIDs(t *testing.T) {
	f := mkFinding("npm", "lodash", "4.17.20", "CVE-2021-23337", []string{"GHSA-35jh-r3h4-6jhm"}, finding.Notify, "certain")
	tf := ToolFinding{Ecosystem: "npm", Package: "lodash", Version: "4.17.20", IDs: []string{"GHSA-35jh-r3h4-6jhm"}, Severity: "high", Fixed: "4.17.21"}
	for name, ids := range map[string]*IDSets{"empty": JoinIDs(), "nil": nil} {
		if got := Compare([]finding.Finding{f}, []ToolFinding{tf}, ids); len(got) != 0 {
			t.Errorf("%s set: want agreement, got %+v", name, got)
		}
	}
}

func TestCompareLeavesOutEOLAndOSReleaseFindings(t *testing.T) {
	eol := mkFinding("Homebrew", "python@3.9", "3.9.1", "eol:python:3.9", nil, finding.Top, "certain")
	eol.Kind = finding.KindEOL
	osr := mkFinding("macOS", "macos", "13.0", "", nil, finding.Top, "certain")
	osr.Kind = finding.KindOSRelease
	// A tool finding on the same component is still missed: an eol finding
	// does not clear it.
	tf := ToolFinding{Ecosystem: "Homebrew", Package: "python@3.9", Version: "3.9.1", IDs: []string{"eol:python:3.9"}}
	got := Compare([]finding.Finding{eol, osr}, []ToolFinding{tf}, JoinIDs())
	if len(got) != 1 || got[0].Type != Missed {
		t.Fatalf("want only missed, got %+v", got)
	}
}

func TestCompareNormalizesNamesAndGoVersionPrefix(t *testing.T) {
	py := mkFinding("PyPI", "My_Package", "1.0", "CVE-1", nil, finding.Top, "certain")
	goF := mkFinding("Go", "golang.org/x/text", "0.3.5", "CVE-2", nil, finding.Top, "certain")
	goF.Fix = match.Fix{Version: "0.3.7"}
	tools := []ToolFinding{
		{Ecosystem: "PyPI", Package: "my.package", Version: "1.0", IDs: []string{"CVE-1"}},
		{Ecosystem: "Go", Package: "golang.org/x/text", Version: "v0.3.5", IDs: []string{"CVE-2"}, Fixed: "v0.3.7"},
	}
	if got := Compare([]finding.Finding{py, goF}, tools, JoinIDs()); len(got) != 0 {
		t.Fatalf("names and a v prefix must not make differences: %+v", got)
	}
}

// osv-scanner writes the PEP 440 normal form ("2.10.0") of a version that a
// requirements.txt pins as "2.10". Live layer 2 showed each such finding as
// both a Flare-only and a missed difference.
func TestComparePyPIVersionsThatPEP440CallEqualAgree(t *testing.T) {
	f := mkFinding("PyPI", "jinja2", "2.10", "CVE-2019-10906", nil, finding.List, "certain")
	same := ToolFinding{Ecosystem: "PyPI", Package: "jinja2", Version: "2.10.0", IDs: []string{"CVE-2019-10906"}}
	if got := Compare([]finding.Finding{f}, []ToolFinding{same}, JoinIDs()); len(got) != 0 {
		t.Errorf("2.10 and 2.10.0 are one PyPI version: %+v", got)
	}
	padded := ToolFinding{Ecosystem: "PyPI", Package: "jinja2", Version: "02.010", IDs: []string{"CVE-2019-10906"}}
	if got := Compare([]finding.Finding{f}, []ToolFinding{padded}, JoinIDs()); len(got) != 0 {
		t.Errorf("PEP 440 reads release parts as numbers, so 02.010 is 2.10: %+v", got)
	}
	other := ToolFinding{Ecosystem: "PyPI", Package: "jinja2", Version: "2.10.1", IDs: []string{"CVE-2019-10906"}}
	if got := Compare([]finding.Finding{f}, []ToolFinding{other}, JoinIDs()); len(got) != 2 {
		t.Errorf("2.10 and 2.10.1 are two versions, want a Flare-only and a missed difference: %+v", got)
	}
}

func TestCompareSeverityAndNoFixDifferences(t *testing.T) {
	cases := []struct {
		name string
		edit func(*finding.Finding, *ToolFinding)
		want bool
	}{
		{"same severity and fix", func(*finding.Finding, *ToolFinding) {}, false},
		{"tool severity differs", func(_ *finding.Finding, t *ToolFinding) { t.Severity = "low" }, true},
		{"tool gives no severity", func(_ *finding.Finding, t *ToolFinding) { t.Severity = "" }, false},
		{"tool gives no fix", func(_ *finding.Finding, t *ToolFinding) { t.Fixed = "" }, false},
		{"Flare says no fix and the tool names one", func(f *finding.Finding, _ *ToolFinding) { f.Fix = match.Fix{NoFix: true} }, true},
		{"Flare cannot tell the fix and the tool names one", func(f *finding.Finding, _ *ToolFinding) { f.Fix = match.Fix{Unknown: true} }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := mkFinding("npm", "lodash", "4.17.20", "CVE-1", nil, finding.Top, "certain")
			tf := ToolFinding{Ecosystem: "npm", Package: "lodash", Version: "4.17.20", IDs: []string{"CVE-1"}, Severity: "high", Fixed: "4.17.21"}
			c.edit(&f, &tf)
			got := Compare([]finding.Finding{f}, []ToolFinding{tf}, JoinIDs())
			if (len(got) == 1 && got[0].Type == UrgencyDiffers) != c.want || len(got) > 1 {
				t.Fatalf("want urgency difference %v, got %+v", c.want, got)
			}
		})
	}
}

// Ruling R61 maps a Homebrew formula to its upstream CVE product, so Flare
// names the component by the product ("openssl") while `brew vulns` names it
// by the formula ("openssl@3"). Only the Cellar folder still tells them apart
// from another formula.
func TestCompareBrewVulnsItemJoinsMappedFormulaByCellarFolder(t *testing.T) {
	mapped := func(path string) finding.Finding {
		f := mkFinding("Flare:macapp", "openssl", "3.6.4", "CVE-2026-1", nil, finding.Notify, "certain")
		f.Component.Kind = inventory.KindFormula
		f.Component.Location = inventory.Location{Path: path}
		return f
	}
	tool := ToolFinding{Tool: "brew-vulns", Ecosystem: "Homebrew", Package: "openssl@3", Version: "3.6.4", IDs: []string{"CVE-2026-1"}}
	cases := []struct {
		name string
		path string
		tool ToolFinding
		want []string
	}{
		{"version folder with a revision pairs", "/opt/homebrew/Cellar/openssl@3/3.6.4_1", tool, nil},
		{"version folder without a revision pairs", "/opt/homebrew/Cellar/openssl@3/3.6.4", tool, nil},
		{"another formula folder does not pair", "/opt/homebrew/Cellar/openssl@1.1/3.6.4_1", tool, []string{FlareOnlyCertain, Missed}},
		{"a path outside a Cellar does not pair", "/opt/openssl@3/3.6.4", tool, []string{FlareOnlyCertain, Missed}},
		{"another vulnerability does not pair", "/opt/homebrew/Cellar/openssl@3/3.6.4_1",
			ToolFinding{Tool: "brew-vulns", Ecosystem: "Homebrew", Package: "openssl@3", Version: "3.6.4", IDs: []string{"CVE-2026-2"}},
			[]string{FlareOnlyCertain, Missed}},
		{"another installed version does not pair", "/opt/homebrew/Cellar/openssl@3/3.6.3",
			tool, []string{FlareOnlyCertain, Missed}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var types []string
			for _, d := range Compare([]finding.Finding{mapped(c.path)}, []ToolFinding{c.tool}, JoinIDs()) {
				types = append(types, d.Type)
			}
			if len(types) != len(c.want) {
				t.Fatalf("got %v, want %v", types, c.want)
			}
			for i := range types {
				if types[i] != c.want[i] {
					t.Fatalf("got %v, want %v", types, c.want)
				}
			}
		})
	}
}
