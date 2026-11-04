package harness

// This file holds the report of a layer 2 or layer 3 run (engine design 4.5)
// and its pass rule.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
)

// Error levels (engine design 3.1), from the worst.
const (
	E1 = "E1" // a wrong notification
	E2 = "E2" // a wrong item at the top of the list
	E3 = "E3" // a wrong urgency on a real finding
	E4 = "E4" // a wrong low item in the list
)

var errorLevels = []string{E1, E2, E3, E4}

// levelNames are the words the Markdown report gives each level.
var levelNames = map[string]string{
	E1: "wrong notification",
	E2: "wrong item at the top of the list",
	E3: "wrong urgency on a real finding",
	E4: "wrong low item in the list",
}

// typeOrder is the order of the difference lists: the possible false alarms
// first, because they are what the owner must check (engine design 4.5).
var typeOrder = map[string]int{FlareOnlyCertain: 0, FlareOnlyNotSure: 1, UrgencyDiffers: 2, Missed: 3}

// Report is the result of one layer 2 or layer 3 run (engine design 4.5).
// Errors always holds E1 to E4, zero counts too, so that two reports compare
// line by line. Missed counts every missed difference by tool, reviewed or
// not: a miss is not a gate (main design 9), only a number to watch.
type Report struct {
	Layer          int            `json:"layer"`
	Date           time.Time      `json:"date"`
	Errors         map[string]int `json:"errors"`
	Missed         map[string]int `json:"missed"`
	NotSureRate    float64        `json:"not_sure_rate"`
	Unreviewed     []Difference   `json:"unreviewed"`
	OpenFlareWrong []Difference   `json:"open_flare_wrong"`
	Skipped        []string       `json:"skipped"`
	// Removed lists the layer 2 images that the run pulled and removed at
	// its end, so the person knows what left their Docker.
	Removed []string `json:"removed"`
	Pass    bool     `json:"pass"`
}

// BuildReport makes the report of a run from its findings, its differences
// and the reviews of the layer.
//
// An error is a difference whose verdict is flare_wrong. It counts by how
// urgent Flare made it look: on a flare_only difference by the Flare tier
// (notify E1, top E2, list E4), on an urgency_differs difference E3. A
// flare_wrong on a missed difference is a miss, not an E level. The verdict
// for an error is taken from the owner and builder records alike: when the
// builder says Flare is wrong, that needs no owner check, so a builder
// flare_wrong on a flare_only_certain difference is an open error while the
// difference still waits for the owner in Unreviewed.
//
// Every difference of this run is still open: once the rule is fixed, the
// difference is gone. So the run passes when no flare_only_certain
// difference waits for the owner and no flare_wrong verdict exists.
//
// NotSureRate is the share of not_sure findings among all the findings of
// the run, marked and hidden ones too, since every one of them is a match
// that Flare made.
func BuildReport(layer int, date time.Time, findings []finding.Finding, diffs []Difference, marks []edb.MarkRecord, skipped []string) Report {
	r := Report{
		Layer: layer, Date: date.UTC(),
		Errors: map[string]int{}, Missed: map[string]int{},
		Unreviewed: []Difference{}, OpenFlareWrong: []Difference{},
		Skipped: append([]string{}, skipped...),
		Removed: []string{},
		Pass:    true,
	}
	for _, l := range errorLevels {
		r.Errors[l] = 0
	}
	notSure := 0
	for _, f := range findings {
		if f.Confidence != confidenceCertain {
			notSure++
		}
	}
	if len(findings) > 0 {
		r.NotSureRate = float64(notSure) / float64(len(findings))
	}

	for _, d := range diffs {
		if d.Type == Missed && len(d.Tools) > 0 {
			r.Missed[d.Tools[0].Tool]++
		}
		if _, ok := Reviewed(d, marks); !ok {
			r.Unreviewed = append(r.Unreviewed, d)
			if d.Type == FlareOnlyCertain {
				r.Pass = false
			}
		}
		if v, ok := verdictOf(d, marks, false); ok && v == edb.VerdictFlareWrong {
			r.OpenFlareWrong = append(r.OpenFlareWrong, d)
			r.Pass = false
			if l := errorLevel(d); l != "" {
				r.Errors[l]++
			}
		}
	}
	sortDiffs(r.Unreviewed)
	sortDiffs(r.OpenFlareWrong)
	return r
}

// errorLevel returns the level of a flare_wrong verdict on d, or "" when the
// difference is a miss. Compare leaves hidden findings out, so a flare_only
// difference has a visible tier.
func errorLevel(d Difference) string {
	switch d.Type {
	case UrgencyDiffers:
		return E3
	case FlareOnlyCertain, FlareOnlyNotSure:
		switch d.Flare.Tier {
		case finding.Notify:
			return E1
		case finding.Top:
			return E2
		case finding.List:
			return E4
		}
	}
	return ""
}

func sortDiffs(ds []Difference) {
	slices.SortStableFunc(ds, func(a, b Difference) int {
		return cmp.Or(cmp.Compare(typeOrder[a.Type], typeOrder[b.Type]), strings.Compare(a.Key, b.Key))
	})
}

// Markdown renders the report for a person. Differences are lists, not
// tables, because a finding key holds the "|" that ends a table cell.
func (r Report) Markdown() string {
	var b strings.Builder
	result := "pass"
	if !r.Pass {
		result = "fail"
	}
	certain := 0
	for _, d := range r.Unreviewed {
		if d.Type == FlareOnlyCertain {
			certain++
		}
	}
	fmt.Fprintf(&b, "# Flare harness report, layer %d\n\n", r.Layer)
	fmt.Fprintf(&b, "- Date: %s\n", r.Date.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "- Result: %s\n", result)
	fmt.Fprintf(&b, "- Unreviewed flare_only_certain differences: %d\n", certain)
	fmt.Fprintf(&b, "- Open flare_wrong differences: %d\n", len(r.OpenFlareWrong))

	b.WriteString("\n## Errors among reviewed differences\n\n")
	for _, l := range errorLevels {
		fmt.Fprintf(&b, "- %s (%s): %d\n", l, levelNames[l], r.Errors[l])
	}

	b.WriteString("\n## Missed findings by tool\n\n")
	if len(r.Missed) == 0 {
		b.WriteString("- none\n")
	}
	for _, tool := range slices.Sorted(maps.Keys(r.Missed)) {
		fmt.Fprintf(&b, "- %s: %d\n", tool, r.Missed[tool])
	}

	b.WriteString("\n## Not sure rate\n\n")
	fmt.Fprintf(&b, "%.1f%% of the findings are not_sure.\n", r.NotSureRate*100)

	fmt.Fprintf(&b, "\n## Unreviewed differences (%d)\n\n", len(r.Unreviewed))
	writeDiffs(&b, r.Unreviewed)
	fmt.Fprintf(&b, "\n## Open flare_wrong differences (%d)\n\n", len(r.OpenFlareWrong))
	writeDiffs(&b, r.OpenFlareWrong)

	b.WriteString("\n## Skipped\n\n")
	if len(r.Skipped) == 0 {
		b.WriteString("- none\n")
	}
	for _, s := range r.Skipped {
		fmt.Fprintf(&b, "- %s\n", s)
	}
	if len(r.Removed) > 0 {
		b.WriteString("\n## Removed images\n\n")
		for _, ref := range r.Removed {
			fmt.Fprintf(&b, "- %s\n", ref)
		}
	}
	return b.String()
}

func writeDiffs(b *strings.Builder, ds []Difference) {
	if len(ds) == 0 {
		b.WriteString("- none\n")
		return
	}
	for _, d := range ds {
		var tools []string
		for _, t := range d.Tools {
			if !slices.Contains(tools, t.Tool) {
				tools = append(tools, t.Tool)
			}
		}
		sort.Strings(tools)
		detail := ""
		if d.Flare != nil {
			detail = fmt.Sprintf(", Flare tier %s, %s", d.Flare.Tier, d.Flare.Confidence)
		}
		if len(tools) > 0 {
			detail += ", tools " + strings.Join(tools, ", ")
		}
		fmt.Fprintf(b, "- %s%s: `%s`\n", d.Type, detail, d.Key)
	}
}

// reportFiles are the names of the report files in a run folder.
const (
	reportJSON = "report.json"
	reportMD   = "report.md"
)

// write stores the report as JSON and Markdown in a new run folder named by
// the run date. The folder is private (0700), because a layer 3 report names
// the owner's apps and repos.
func (r Report) write(runsDir string) (string, error) {
	dir := filepath.Join(runsDir, r.Date.UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	body, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, reportJSON), append(body, '\n'), 0o600); err != nil {
		return "", err
	}
	return dir, os.WriteFile(filepath.Join(dir, reportMD), []byte(r.Markdown()), 0o600)
}

// LastReport returns the Markdown of the newest run in runsDir.
func LastReport(runsDir string) ([]byte, error) {
	dir, err := lastRunDir(runsDir)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(dir, reportMD))
}

// lastReport reads the JSON report of the newest run in runsDir.
func lastReport(runsDir string) (Report, error) {
	dir, err := lastRunDir(runsDir)
	if err != nil {
		return Report{}, err
	}
	body, err := os.ReadFile(filepath.Join(dir, reportJSON))
	if err != nil {
		return Report{}, err
	}
	var r Report
	if err := json.Unmarshal(body, &r); err != nil {
		return Report{}, fmt.Errorf("harness: %s: %w", dir, err)
	}
	return r, nil
}

// lastRunDir returns the newest run folder. Run folders are named by date in
// a form that sorts by time.
func lastRunDir(runsDir string) (string, error) {
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		return "", err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("harness: no report in %s", runsDir)
	}
	sort.Strings(names)
	return filepath.Join(runsDir, names[len(names)-1]), nil
}
