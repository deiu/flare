package harness

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
)

var update = flag.Bool("update", false, "rewrite the golden report files")

var reportDate = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

func TestErrorLevels(t *testing.T) {
	notify := mkFinding("npm", "a", "1.0.0", "CVE-2020-1", nil, finding.Notify, "certain")
	top := mkFinding("npm", "b", "1.0.0", "CVE-2020-2", nil, finding.Top, "not_sure")
	list := mkFinding("npm", "c", "1.0.0", "CVE-2020-3", nil, finding.List, "certain")
	urgent := mkFinding("npm", "d", "1.0.0", "CVE-2020-4", nil, finding.Top, "certain")
	tool := ToolFinding{Tool: "npm-audit", Ecosystem: "npm", Package: "e", Version: "1.0.0", IDs: []string{"CVE-2020-5"}}
	diffs := []Difference{
		{Type: FlareOnlyCertain, Key: notify.Key, Flare: &notify},
		{Type: FlareOnlyNotSure, Key: top.Key, Flare: &top},
		{Type: FlareOnlyCertain, Key: list.Key, Flare: &list},
		{Type: UrgencyDiffers, Key: urgent.Key, Flare: &urgent},
		{Type: Missed, Key: toolKey(tool), Tools: []ToolFinding{tool}},
	}
	marks := []edb.MarkRecord{
		mkMark(edb.ScopeKey, notify.Key, edb.WhoOwner, edb.VerdictFlareWrong),
		mkMark(edb.ScopeKey, top.Key, edb.WhoBuilder, edb.VerdictFlareWrong),
		mkMark(edb.ScopeKey, list.Key, edb.WhoOwner, edb.VerdictFlareWrong),
		mkMark(edb.ScopeKey, urgent.Key, edb.WhoBuilder, edb.VerdictFlareWrong),
		// A missed finding that Flare got wrong is an M, not an E level.
		mkMark(edb.ScopeVuln, "CVE-2020-5", edb.WhoBuilder, edb.VerdictFlareWrong),
	}
	r := BuildReport(2, reportDate, nil, diffs, marks, nil)
	want := map[string]int{"E1": 1, "E2": 1, "E3": 1, "E4": 1}
	for level, n := range want {
		if r.Errors[level] != n {
			t.Errorf("Errors[%s] = %d, want %d (all: %v)", level, r.Errors[level], n, r.Errors)
		}
	}
	if len(r.Errors) != len(want) {
		t.Errorf("Errors = %v, want only E1 to E4", r.Errors)
	}
	if len(r.OpenFlareWrong) != len(diffs) {
		t.Errorf("OpenFlareWrong has %d differences, want %d", len(r.OpenFlareWrong), len(diffs))
	}

	// A verdict other than flare_wrong is not an error.
	accepted := []edb.MarkRecord{mkMark(edb.ScopeKey, notify.Key, edb.WhoOwner, edb.VerdictAccepted)}
	if r := BuildReport(2, reportDate, nil, diffs[:1], accepted, nil); r.Errors["E1"] != 0 {
		t.Errorf("an accepted difference counts as E1: %v", r.Errors)
	}
}

func TestPassRule(t *testing.T) {
	certain := mkFinding("npm", "a", "1.0.0", "CVE-2020-1", nil, finding.Notify, "certain")
	notSure := mkFinding("npm", "b", "1.0.0", "CVE-2020-2", nil, finding.List, "not_sure")
	tool := ToolFinding{Tool: "osv-scanner", Ecosystem: "npm", Package: "e", Version: "1.0.0", IDs: []string{"CVE-2020-5"}}
	certainDiff := Difference{Type: FlareOnlyCertain, Key: certain.Key, Flare: &certain}
	notSureDiff := Difference{Type: FlareOnlyNotSure, Key: notSure.Key, Flare: &notSure}
	missed := Difference{Type: Missed, Key: toolKey(tool), Tools: []ToolFinding{tool}}

	cases := []struct {
		name           string
		diffs          []Difference
		marks          []edb.MarkRecord
		wantPass       bool
		wantUnreviewed int
		wantOpen       int
	}{
		{"no differences", nil, nil, true, 0, 0},
		{"an unreviewed certain difference fails", []Difference{certainDiff}, nil, false, 1, 0},
		{"unreviewed not sure and missed differences pass", []Difference{notSureDiff, missed}, nil, true, 2, 0},
		{"a certain difference the owner accepted passes", []Difference{certainDiff},
			[]edb.MarkRecord{mkMark(edb.ScopeKey, certain.Key, edb.WhoOwner, edb.VerdictAccepted)}, true, 0, 0},
		{"a certain difference only the builder accepted fails", []Difference{certainDiff},
			[]edb.MarkRecord{mkMark(edb.ScopeKey, certain.Key, edb.WhoBuilder, edb.VerdictAccepted)}, false, 1, 0},
		{"an open flare_wrong on a missed difference fails", []Difference{missed},
			[]edb.MarkRecord{mkMark(edb.ScopeKey, missed.Key, edb.WhoBuilder, edb.VerdictFlareWrong)}, false, 0, 1},
		{"a builder flare_wrong on a certain difference is open and still waits for the owner", []Difference{certainDiff},
			[]edb.MarkRecord{mkMark(edb.ScopeKey, certain.Key, edb.WhoBuilder, edb.VerdictFlareWrong)}, false, 1, 1},
		{"an agent mark changes nothing", []Difference{certainDiff},
			[]edb.MarkRecord{mkMark(edb.ScopeKey, certain.Key, "agent", edb.VerdictIrrelevant)}, false, 1, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := BuildReport(3, reportDate, nil, c.diffs, c.marks, nil)
			if r.Pass != c.wantPass || len(r.Unreviewed) != c.wantUnreviewed || len(r.OpenFlareWrong) != c.wantOpen {
				t.Errorf("Pass %v, unreviewed %d, open %d; want %v, %d, %d",
					r.Pass, len(r.Unreviewed), len(r.OpenFlareWrong), c.wantPass, c.wantUnreviewed, c.wantOpen)
			}
		})
	}
}

func TestReportMarkdown(t *testing.T) {
	certain := mkFinding("npm", "lodash", "4.17.4", "CVE-2021-23337", nil, finding.Top, "certain")
	notSure := mkFinding("PyPI", "jinja2", "2.10", "CVE-2019-10906", nil, finding.List, "not_sure")
	wrong := mkFinding("npm", "minimist", "0.0.8", "CVE-2021-44906", nil, finding.Notify, "certain")
	hidden := mkFinding("npm", "ms", "0.7.0", "CVE-2017-20162", nil, finding.Hidden, "not_sure")
	tool := ToolFinding{Tool: "osv-scanner", Ecosystem: "Go", Package: "golang.org/x/net", Version: "0.0.0-20200324143707-d3edc9973b7e",
		IDs: []string{"GO-2022-0969", "CVE-2022-27664"}}
	tool2 := ToolFinding{Tool: "npm-audit", Ecosystem: "npm", Package: "qs", Version: "6.5.1", IDs: []string{"GHSA-hrpp-h998-j3pp"}}
	diffs := []Difference{
		{Type: Missed, Key: toolKey(tool), Tools: []ToolFinding{tool}},
		{Type: FlareOnlyNotSure, Key: notSure.Key, Flare: &notSure},
		{Type: FlareOnlyCertain, Key: certain.Key, Flare: &certain},
		{Type: FlareOnlyCertain, Key: wrong.Key, Flare: &wrong},
		{Type: Missed, Key: toolKey(tool2), Tools: []ToolFinding{tool2}},
	}
	marks := []edb.MarkRecord{
		mkMark(edb.ScopeKey, wrong.Key, edb.WhoOwner, edb.VerdictFlareWrong),
		mkMark(edb.ScopeVuln, "GHSA-hrpp-h998-j3pp", edb.WhoBuilder, edb.VerdictToolWrong),
	}
	findings := []finding.Finding{certain, notSure, wrong, hidden}
	r := BuildReport(2, reportDate, findings, diffs, marks, []string{"govulncheck: not installed"})

	got := r.Markdown()
	golden := filepath.Join("testdata", "report", "layer2.golden.md")
	if *update {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("Markdown differs from %s; run with -update after checking.\ngot:\n%s", golden, got)
	}
}
