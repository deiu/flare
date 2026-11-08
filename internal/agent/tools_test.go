package agent

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/things"
)

// depFinding is a finding of a direct npm package in the lock file of repo,
// with an update in the same major as its fix, as finding.Build makes it.
func depFinding(repo, name, vuln, tier, level string) finding.Finding {
	c := inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "npm", Name: name, Version: "1.0.0",
		Location: inventory.Location{Path: filepath.Join(repo, "package-lock.json"), Repo: repo},
		Dep:      &inventory.DepInfo{LockFile: "package-lock.json", Direct: true, DirectKnown: true, Chain: []string{}},
	}
	return withFix(finding.Finding{
		Key: finding.Key(c, finding.KindVuln, vuln), Component: c, Kind: finding.KindVuln, VulnID: vuln, RecordID: vuln,
		Aliases: []string{}, Summary: "A flaw in " + name + " lets a crafted request run code in the process that loads it.",
		Severity: feed.Severity{Level: level}, Confidence: "certain", Reasons: []string{}, Tier: tier,
		Proof: []string{"https://osv.dev/vulnerability/" + vuln},
	}, "1.0.1", finding.Action{
		Type: finding.ActionBumpDependency, Title: "Update " + name + " to 1.0.1",
		Command: "npm install '" + name + "@1.0.1'", Folder: repo, Steps: []string{},
	})
}

// appFinding is a finding of a Mac app whose update fixes it.
func appFinding(app, vuln, tier, level string) finding.Finding {
	c := inventory.Component{Kind: inventory.KindApp, Ecosystem: "macOS-app", Name: app, Version: "1.0",
		Location: inventory.Location{Path: "/Applications/" + app + ".app"}}
	return withFix(finding.Finding{
		Key: finding.Key(c, finding.KindVuln, vuln), Component: c, Kind: finding.KindVuln, VulnID: vuln, RecordID: vuln,
		Aliases: []string{}, Summary: "A use after free in the renderer of " + app + " lets a web page run code.",
		Severity: feed.Severity{Level: level}, Confidence: "certain", Reasons: []string{}, Tier: tier,
		Proof: []string{"https://www.cve.org/CVERecord?id=" + vuln},
	}, "2.0", finding.Action{Type: finding.ActionUpdateApp, Title: "Update " + app + " to 2.0", Steps: []string{}})
}

func withFix(f finding.Finding, fix string, a finding.Action) finding.Finding {
	f.Fix, f.Action, f.FirstSeen = match.Fix{Version: fix}, a, testNow
	return f
}

// outputOf is the saved output of a scan that found fs: the actions and the
// things come from the real builders, so their sizes and links are the ones
// a scan writes.
func outputOf(t testing.TB, fs []finding.Finding, generated time.Time) finding.Output {
	t.Helper()
	out := finding.NewOutput()
	out.Generated = generated
	out.Findings = fs
	out.Actions = finding.Group(fs)
	built := things.Build(fs)
	var err error
	if out.Things, err = json.Marshal(built); err != nil {
		t.Fatal(err)
	}
	if out.Progress, err = json.Marshal(things.Count(built, nil)); err != nil {
		t.Fatal(err)
	}
	return out
}

// savedScan enables access and saves the output of a scan that found fs.
func savedScan(t *testing.T, fs []finding.Finding) (engine.Options, finding.Output) {
	t.Helper()
	o := testOptions(t)
	enable(t, o)
	out := outputOf(t, fs, testNow)
	saveOutput(t, o, out)
	return o, out
}

// decode reads one field of a tool result into v.
func decode(t *testing.T, r toolResult, name string, v any) {
	t.Helper()
	if r.isError {
		t.Fatalf("error result: %s (%s)", r.body["error"], r.code())
	}
	if err := json.Unmarshal(r.body[name], v); err != nil {
		t.Fatalf("%s = %s: %v", name, r.body[name], err)
	}
}

// twoRepos are the findings of two repos: repo a has a notify finding and
// four list findings, repo b one top finding.
func twoRepos() []finding.Finding {
	fs := []finding.Finding{depFinding("/code/a", "alpha", "CVE-2026-0001", finding.Notify, feed.SeverityCritical)}
	for i := range 4 {
		fs = append(fs, depFinding("/code/a", fmt.Sprintf("pkg%d", i), fmt.Sprintf("CVE-2026-010%d", i), finding.List, feed.SeverityMedium))
	}
	return append(fs, depFinding("/code/b", "beta", "CVE-2026-0002", finding.Top, feed.SeverityHigh))
}

// TestFlareActionsFiltersByThingAndTier checks the filters of flare_actions
// and that each action names the thing that flare_things gives, counts its
// findings and names only the most urgent of them.
func TestFlareActionsFiltersByThingAndTier(t *testing.T) {
	o, _ := savedScan(t, twoRepos())
	c := startServer(t, o)
	type entry struct {
		Tier         string  `json:"tier"`
		ThingID      string  `json:"thing_id"`
		FindingCount int     `json:"finding_count"`
		TopFindings  []brief `json:"top_findings"`
	}
	tests := []struct {
		name       string
		args       map[string]any
		wantThings []string // the thing ID of each action, in order
		wantCode   string
	}{
		{"no filter gives every action, most urgent first", nil,
			[]string{"repo|/code/a", "repo|/code/b", "repo|/code/a", "repo|/code/a", "repo|/code/a", "repo|/code/a"}, ""},
		{"a thing gives only its actions", map[string]any{"thing_id": "repo|/code/b"}, []string{"repo|/code/b"}, ""},
		{"a tier gives only its actions", map[string]any{"tier": "notify"}, []string{"repo|/code/a"}, ""},
		{"a thing and a tier together", map[string]any{"thing_id": "repo|/code/a", "tier": "top"}, []string{}, ""},
		{"a tier that does not exist is refused", map[string]any{"tier": "urgent"}, nil, codeBadRequest},
		{"a thing that the scan does not have", map[string]any{"thing_id": "repo|/code/z"}, nil, codeNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := c.tool("flare_actions", tt.args)
			if tt.wantCode != "" {
				if !r.isError || r.code() != tt.wantCode {
					t.Fatalf("error %v, code %q, want %q", r.isError, r.code(), tt.wantCode)
				}
				return
			}
			var got []entry
			decode(t, r, "actions", &got)
			ids := []string{}
			for _, e := range got {
				ids = append(ids, e.ThingID)
				if e.FindingCount != 1 || len(e.TopFindings) != 1 {
					t.Errorf("action of %s: finding_count %d, %d top findings; want 1 and 1", e.ThingID, e.FindingCount, len(e.TopFindings))
				}
				if tier := tt.args["tier"]; tier != nil && e.Tier != tier {
					t.Errorf("action of tier %s with the tier filter %s", e.Tier, tier)
				}
			}
			if !slices.Equal(ids, tt.wantThings) {
				t.Errorf("thing IDs = %v, want %v", ids, tt.wantThings)
			}
		})
	}
}

// TestAnActionNamesItsMostUrgentFindings checks the cut of ruling R446: an
// update of an app that fixes many findings counts them all and names the
// three most urgent, so a browser does not fill the page.
func TestAnActionNamesItsMostUrgentFindings(t *testing.T) {
	fs := []finding.Finding{
		appFinding("Browser", "CVE-2026-1000", finding.List, feed.SeverityLow),
		appFinding("Browser", "CVE-2026-1001", finding.List, feed.SeverityCritical),
		appFinding("Browser", "CVE-2026-1002", finding.List, feed.SeverityMedium),
		appFinding("Browser", "CVE-2026-1003", finding.List, feed.SeverityHigh),
		appFinding("Browser", "CVE-2026-1004", finding.List, feed.SeverityLow),
	}
	o, _ := savedScan(t, fs)
	var got []struct {
		FindingCount int     `json:"finding_count"`
		TopFindings  []brief `json:"top_findings"`
	}
	decode(t, startServer(t, o).tool("flare_actions", nil), "actions", &got)
	if len(got) != 1 {
		t.Fatalf("%d actions, want the one update", len(got))
	}
	var ids []string
	for _, b := range got[0].TopFindings {
		ids = append(ids, b.VulnID)
	}
	if want := []string{"CVE-2026-1001", "CVE-2026-1003", "CVE-2026-1002"}; got[0].FindingCount != 5 || !slices.Equal(ids, want) {
		t.Errorf("finding_count %d, top findings %v; want 5 and %v", got[0].FindingCount, ids, want)
	}
}
