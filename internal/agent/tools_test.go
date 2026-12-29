package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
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

// outputOf is the saved output of a scan that found fs: the actions, the
// advisories and the updates come from the real builders, so their sizes and
// links are the ones a scan writes.
func outputOf(t testing.TB, fs []finding.Finding, generated time.Time) finding.Output {
	t.Helper()
	out := finding.NewOutput()
	out.Generated = generated
	out.Findings = fs
	var updates []finding.Finding
	for _, f := range fs {
		if !things.IsAdvisory(f) {
			updates = append(updates, f)
		}
	}
	out.Actions = finding.Group(updates)
	built := things.Build(fs)
	var err error
	if rows := things.Advisories(fs); len(rows) > 0 {
		if out.Advisories, err = json.Marshal(rows); err != nil {
			t.Fatal(err)
		}
	}
	if out.Things, err = json.Marshal(things.Compose(built, nil)); err != nil {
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

// TestFlareActionsFiltersByUpdateAndTier checks the filters of flare_actions
// and that each action names the update that flare_updates gives, counts its
// findings and names only the most urgent of them.
func TestFlareActionsFiltersByUpdateAndTier(t *testing.T) {
	o, _ := savedScan(t, twoRepos())
	c := startServer(t, o)
	type entry struct {
		Tier         string  `json:"tier"`
		UpdateID     string  `json:"update_id"`
		FindingCount int     `json:"finding_count"`
		TopFindings  []brief `json:"top_findings"`
	}
	tests := []struct {
		name        string
		args        map[string]any
		wantUpdates []string // the thing ID of each action, in order
		wantCode    string
	}{
		{"no filter gives every action, most urgent first", nil,
			[]string{"repo|/code/a", "repo|/code/b", "repo|/code/a", "repo|/code/a", "repo|/code/a", "repo|/code/a"}, ""},
		{"an update gives only its actions", map[string]any{"update_id": "repo|/code/b"}, []string{"repo|/code/b"}, ""},
		{"a tier gives only its actions", map[string]any{"tier": "notify"}, []string{"repo|/code/a"}, ""},
		{"an update and a tier together", map[string]any{"update_id": "repo|/code/a", "tier": "top"}, []string{}, ""},
		{"a tier that does not exist is refused", map[string]any{"tier": "urgent"}, nil, codeBadRequest},
		{"an update that the scan does not have", map[string]any{"update_id": "repo|/code/z"}, nil, codeNotFound},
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
				ids = append(ids, e.UpdateID)
				if e.FindingCount != 1 || len(e.TopFindings) != 1 {
					t.Errorf("action of %s: finding_count %d, %d top findings; want 1 and 1", e.UpdateID, e.FindingCount, len(e.TopFindings))
				}
				if tier := tt.args["tier"]; tier != nil && e.Tier != tier {
					t.Errorf("action of tier %s with the tier filter %s", e.Tier, tier)
				}
			}
			if !slices.Equal(ids, tt.wantUpdates) {
				t.Errorf("update IDs = %v, want %v", ids, tt.wantUpdates)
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

// TestFlareUpdatesFiltersByWhenPlaceAndKind checks the filters of
// flare_updates, and that a value the tool does not know is refused (ruling
// R445) and not an empty list.
func TestFlareUpdatesFiltersByWhenPlaceAndKind(t *testing.T) {
	fs := append(twoRepos(), appFinding("Browser", "CVE-2026-1000", finding.List, feed.SeverityHigh))
	o, _ := savedScan(t, fs)
	c := startServer(t, o)
	var all []struct{ ID, When, Place, Kind string }
	decode(t, c.tool("flare_updates", nil), "updates", &all)
	if len(all) != 3 {
		t.Fatalf("%d updates, want the two repos and the app", len(all))
	}
	tests := []struct {
		name     string
		args     map[string]any
		want     func(when, place, kind string) bool
		wantCode string
	}{
		{"when", map[string]any{"when": all[0].When}, func(w, _, _ string) bool { return w == all[0].When }, ""},
		{"place", map[string]any{"place": "mac"}, func(_, p, _ string) bool { return p == "mac" }, ""},
		{"kind", map[string]any{"kind": "repo"}, func(_, _, k string) bool { return k == "repo" }, ""},
		{"place and kind that no thing has together", map[string]any{"place": "mac", "kind": "repo"}, func(string, string, string) bool { return false }, ""},
		{"a time word that does not exist is refused", map[string]any{"when": "this week"}, nil, codeBadRequest},
		{"a place that does not exist is refused", map[string]any{"place": "cloud"}, nil, codeBadRequest},
		{"a kind that does not exist is refused", map[string]any{"kind": "repos"}, nil, codeBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := c.tool("flare_updates", tt.args)
			if tt.wantCode != "" {
				if !r.isError || r.code() != tt.wantCode {
					t.Fatalf("error %v, code %q, want %q", r.isError, r.code(), tt.wantCode)
				}
				return
			}
			var got []struct{ ID string }
			decode(t, r, "updates", &got)
			var want []string
			for _, th := range all {
				if tt.want(th.When, th.Place, th.Kind) {
					want = append(want, th.ID)
				}
			}
			var ids []string
			for _, th := range got {
				ids = append(ids, th.ID)
			}
			if !slices.Equal(ids, want) {
				t.Errorf("updates = %v, want %v", ids, want)
			}
		})
	}

	// The filtered list comes in pages: total counts the updates of the
	// filter, the next page holds the next of them, and a cursor of one
	// filter is refused with another (ruling R467).
	page := func(args map[string]any) (ids []string, total int, next *string) {
		t.Helper()
		r := c.tool("flare_updates", args)
		var got []struct{ ID string }
		decode(t, r, "updates", &got)
		decode(t, r, "total", &total)
		decode(t, r, "next_cursor", &next)
		for _, th := range got {
			ids = append(ids, th.ID)
		}
		return ids, total, next
	}
	first, total, next := page(map[string]any{"kind": "repo", "limit": 1})
	if total != 2 || next == nil {
		t.Fatalf("the first page of the repos: %v, total %d, next cursor %v; want one of 2 and a cursor", first, total, next)
	}
	second, _, last := page(map[string]any{"kind": "repo", "limit": 1, "cursor": *next})
	if want := []string{"repo|/code/a", "repo|/code/b"}; !slices.Equal(append(first, second...), want) || last != nil {
		t.Errorf("the pages of the repos: %v then %v, last cursor %v; want %v and no cursor", first, second, last, want)
	}
	if r := c.tool("flare_updates", map[string]any{"kind": "app", "limit": 1, "cursor": *next}); !r.isError || r.code() != codeBadRequest {
		t.Errorf("a cursor of kind repo with kind app: error %v, code %q; want %q", r.isError, r.code(), codeBadRequest)
	}
}

// TestFlareUpdateGivesItsFindingsMostUrgentFirst checks flare_update: the
// update with its actions and without its flaw list, plan and finding keys,
// and its findings in brief form, most urgent first, one page at a time.
// The brief form tells a finding whose data proves that no fix exists from
// one whose data cannot say (fix_unknown, ruling R450), so an agent does
// not tell the person "no fix yet" when Flare only cannot see the fix. It
// also gives the notes of a finding (R726, R727), so an agent reads them
// beside the title they explain.
func TestFlareUpdateGivesItsFindingsMostUrgentFirst(t *testing.T) {
	// The keys sort in another order than the urgency, so that the order of
	// the answer is the urgency and not the key order of the saved update.
	noFix := depFinding("/code/a", "pkg0", "CVE-2026-0100", finding.List, feed.SeverityLow)
	noFix.Fix = match.Fix{NoFix: true}
	unknownFix := depFinding("/code/a", "pkg2", "CVE-2026-0102", finding.List, feed.SeverityMedium)
	unknownFix.Fix = match.Fix{Unknown: true}
	bundled := depFinding("/code/a", "pkg1", "CVE-2026-0101", finding.List, feed.SeverityHigh)
	bundled.Notes = []string{finding.BundledNote("pkg1", "launch-editor")}
	o, _ := savedScan(t, []finding.Finding{
		noFix,
		bundled,
		unknownFix,
		depFinding("/code/a", "pkg3", "CVE-2026-0103", finding.List, feed.SeverityHigh),
		depFinding("/code/a", "zeta", "CVE-2026-0001", finding.Notify, feed.SeverityCritical),
	})
	c := startServer(t, o)
	type fix struct {
		Version string `json:"fix_version"`
		Unknown bool   `json:"fix_unknown"`
	}
	wantFix := map[string]fix{
		"CVE-2026-0001": {"1.0.1", false}, "CVE-2026-0101": {"1.0.1", false}, "CVE-2026-0103": {"1.0.1", false},
		"CVE-2026-0100": {"", false}, "CVE-2026-0102": {"", true},
	}

	r := c.tool("flare_update", map[string]any{"update_id": "repo|/code/a", "limit": 2})
	var thing map[string]json.RawMessage
	decode(t, r, "update", &thing)
	for _, name := range []string{"flaw_list", "plan", "finding_keys"} {
		if _, ok := thing[name]; ok {
			t.Errorf("the update has %s, want it left out", name)
		}
	}
	// A repo with a plan gives its steps in place of its actions (R717).
	var steps []planStep
	var count, left, findings int
	if json.Unmarshal(thing["steps"], &steps) != nil || len(steps) == 0 || thing["actions"] != nil ||
		json.Unmarshal(thing["action_count"], &count) != nil || count == 0 ||
		json.Unmarshal(thing["actions_left_out"], &left) != nil || left != count ||
		json.Unmarshal(thing["finding_count"], &findings) != nil || findings != 5 {
		t.Errorf("steps %s, actions %s, action_count %s, actions_left_out %s, finding_count %s; want the steps, no action, the count left out and 5 findings",
			thing["steps"], thing["actions"], thing["action_count"], thing["actions_left_out"], thing["finding_count"])
	}
	var total int
	decode(t, r, "total", &total)
	var vulns []string
	for {
		// The page is read through its JSON field names, because they are
		// what the agent reads.
		var page []struct {
			VulnID string   `json:"vuln_id"`
			Notes  []string `json:"notes"`
			fix
		}
		decode(t, r, "findings", &page)
		for _, b := range page {
			vulns = append(vulns, b.VulnID)
			if wantNotes := b.VulnID == "CVE-2026-0101"; (len(b.Notes) == 1) != wantNotes {
				t.Errorf("%s: notes %q, want them only on the finding that has a note", b.VulnID, b.Notes)
			}
			if b.fix != wantFix[b.VulnID] {
				t.Errorf("%s: fix_version %q, fix_unknown %v; want %+v", b.VulnID, b.Version, b.Unknown, wantFix[b.VulnID])
			}
		}
		var next *string
		decode(t, r, "next_cursor", &next)
		if next == nil || len(vulns) > total {
			break
		}
		r = c.tool("flare_update", map[string]any{"update_id": "repo|/code/a", "limit": 2, "cursor": *next})
	}
	want := []string{"CVE-2026-0001", "CVE-2026-0101", "CVE-2026-0103", "CVE-2026-0102", "CVE-2026-0100"}
	if total != 5 || !slices.Equal(vulns, want) {
		t.Errorf("total %d, findings %v; want 5 and %v", total, vulns, want)
	}

	for _, tt := range []struct {
		name, id, code string
	}{
		{"an ID the scan does not have", "repo|/code/z", codeNotFound},
		{"no ID", "", codeBadRequest},
	} {
		if r := c.tool("flare_update", map[string]any{"update_id": tt.id}); !r.isError || r.code() != tt.code {
			t.Errorf("%s: error %v, code %q; want %q", tt.name, r.isError, r.code(), tt.code)
		}
	}
}

// brewFinding is a finding of a Homebrew formula whose upgrade fixes it.
func brewFinding(name, vuln string) finding.Finding {
	c := inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: name, Version: "1.0", SourceID: name,
		Location: inventory.Location{Path: "/opt/homebrew/Cellar/" + name + "/1.0"}}
	return withFix(finding.Finding{
		Key: finding.Key(c, finding.KindVuln, vuln), Component: c, Kind: finding.KindVuln, VulnID: vuln, RecordID: vuln,
		Aliases: []string{}, Summary: "A flaw in " + name + " lets a crafted file run code.",
		Severity: feed.Severity{Level: feed.SeverityMedium}, Confidence: "certain", Reasons: []string{}, Tier: finding.List,
		Proof: []string{"https://osv.dev/vulnerability/" + vuln},
	}, "1.1", finding.Action{Type: finding.ActionBrewUpgrade, Title: "Upgrade " + name, Command: "brew upgrade " + name, Steps: []string{}})
}

// TestFlareUpdateCutsTheActionsOfABigUpdate checks ruling R447 for an update
// that is not a repo with a plan (R717): one with an action for each
// package gives thingActions of them and their count, and flare_actions with
// the update ID gives all of them.
func TestFlareUpdateCutsTheActionsOfABigUpdate(t *testing.T) {
	var fs []finding.Finding
	for i := range thingActions + 5 {
		fs = append(fs, brewFinding(fmt.Sprintf("formula%02d", i), fmt.Sprintf("CVE-2026-2%03d", i)))
	}
	o, _ := savedScan(t, fs)
	c := startServer(t, o)
	var thing struct {
		Actions     []finding.Action `json:"actions"`
		ActionCount int              `json:"action_count"`
	}
	decode(t, c.tool("flare_update", map[string]any{"update_id": things.KindHomebrew}), "update", &thing)
	if len(thing.Actions) != thingActions || thing.ActionCount <= thingActions {
		t.Errorf("%d actions of %d, want %d and a higher count", len(thing.Actions), thing.ActionCount, thingActions)
	}
	var total int
	decode(t, c.tool("flare_actions", map[string]any{"update_id": things.KindHomebrew}), "total", &total)
	if total != len(fs) {
		t.Errorf("flare_actions of the update has %d actions, want %d", total, len(fs))
	}
}

// TestARepoUpdateNamesItsFirstCommand checks item T1 of the plan: a repo
// update gives the number of steps of its plan and its first command, so
// that the agent sees the next command without the plan. A long command is
// left out of flare_updates and whole in flare_update (ruling R449).
func TestARepoUpdateNamesItsFirstCommand(t *testing.T) {
	long := "npm install " + strings.Repeat("'some-package@1.0.1' ", 30)
	saved := `[{"id":"repo|/r/app","kind":"repo","finding_keys":["k1","k2"],"plan":[` +
		`{"folder":"/r/app/docs","steps":[{"kind":"other","commands":[]}]},` +
		`{"folder":"/r/app/web","steps":[{"kind":"update","commands":["pnpm update 'a@1.0.1'","pnpm install"]},{"kind":"refresh","commands":["pnpm update b"]}]}]},` +
		`{"id":"app|/Applications/Zed.app","kind":"app","finding_keys":["k3"]},` +
		`{"id":"repo|/r/mono","kind":"repo","finding_keys":["k4"],"plan":[{"folder":"/r/mono","steps":[{"kind":"update","commands":["` + long + `"]}]}]},` +
		// The urgent step comes before the first command and has none: a
		// malicious package to remove (R715).
		`{"id":"repo|/r/mal","kind":"repo","finding_keys":["k5","k6"],"plan":[{"folder":"/r/mal","steps":[{"kind":"remove","tier":"notify","commands":[]},{"kind":"update","tier":"list","commands":["npm install 'c@1.0.1'"]}]}]},` +
		// The urgent step is the last step of the highest tier, so that "run
		// the steps up to and including it" fixes every flaw of that tier.
		`{"id":"repo|/r/three","kind":"repo","finding_keys":["k7"],"plan":[` +
		`{"folder":"/r/three/a","steps":[{"kind":"update","tier":"list","commands":["npm install 'd@1.0.1'"]}]},` +
		`{"folder":"/r/three/b","steps":[{"kind":"update","tier":"notify","commands":["npm install 'e@1.0.1'"]}]},` +
		`{"folder":"/r/three/c","steps":[{"kind":"refresh","tier":"notify","commands":["npm update 'f'"]}]}]},` +
		`{"id":"repo|/r/later","kind":"repo","finding_keys":["k8"],"plan":[{"folder":"/r/later","steps":[` +
		`{"kind":"update","tier":"notify","commands":["npm install 'g@1.0.1'"]},{"kind":"refresh","tier":"notify","commands":["npm update 'h'"]}]}]}]`
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	out.Things = json.RawMessage(saved)
	saveOutput(t, o, out)
	c := startServer(t, o)

	type small struct {
		ID           string        `json:"id"`
		FindingCount int           `json:"finding_count"`
		PlanSteps    *int          `json:"plan_steps"`
		FirstCommand *firstCommand `json:"first_command"`
		UrgentStep   *stepRef      `json:"urgent_step"`
	}
	var list []small
	decode(t, c.tool("flare_updates", nil), "updates", &list)
	var one small
	decode(t, c.tool("flare_update", map[string]any{"update_id": "repo|/r/app"}), "update", &one)
	// The steps are numbered over every folder, as plan_steps counts them
	// (R715); this plan of an older scan has no tiers.
	wantFirst := firstCommand{Folder: "/r/app/web", Command: "pnpm update 'a@1.0.1'", Step: 2}
	for _, got := range []small{list[0], one} {
		if got.FindingCount != 2 || got.PlanSteps == nil || *got.PlanSteps != 3 || got.FirstCommand == nil || *got.FirstCommand != wantFirst {
			t.Errorf("repo update = %+v, want 2 findings, 3 plan steps and the first command %+v", got, wantFirst)
		}
	}
	if list[0].UrgentStep != nil || list[2].UrgentStep != nil {
		t.Errorf("urgent_step = %+v and %+v, want none for a plan with no tiers", list[0].UrgentStep, list[2].UrgentStep)
	}
	mal := list[3]
	if f := mal.FirstCommand; f == nil || f.Step != 2 || f.Tier != finding.List {
		t.Errorf("first_command = %+v, want step 2 of tier list", f)
	}
	if u := mal.UrgentStep; u == nil || *u != (stepRef{Folder: "/r/mal", Step: 1, Kind: things.StepRemove, Tier: finding.Notify}) {
		t.Errorf("urgent_step = %+v, want the remove step 1 with no command", u)
	}
	for _, tt := range []struct {
		got        small
		first      int
		wantUrgent stepRef
	}{
		{list[4], 1, stepRef{Folder: "/r/three/c", Step: 3, Kind: things.StepRefresh, Tier: finding.Notify, HasCommand: true}},
		{list[5], 1, stepRef{Folder: "/r/later", Step: 2, Kind: things.StepRefresh, Tier: finding.Notify, HasCommand: true}},
	} {
		if f := tt.got.FirstCommand; f == nil || f.Step != tt.first {
			t.Errorf("%s: first_command = %+v, want step %d", tt.got.ID, f, tt.first)
		}
		if u := tt.got.UrgentStep; u == nil || *u != tt.wantUrgent {
			t.Errorf("%s: urgent_step = %+v, want %+v", tt.got.ID, u, tt.wantUrgent)
		}
	}
	if app := list[1]; app.FindingCount != 1 || app.PlanSteps != nil || app.FirstCommand != nil {
		t.Errorf("app update = %+v, want 1 finding and no plan fields", app)
	}
	decode(t, c.tool("flare_update", map[string]any{"update_id": "repo|/r/mono"}), "update", &one)
	if f := list[2].FirstCommand; f == nil || *f != (firstCommand{Folder: "/r/mono", Long: true, Step: 1}) {
		t.Errorf("the long command in flare_updates = %+v, want only its folder and long", f)
	}
	if f := one.FirstCommand; f == nil || *f != (firstCommand{Folder: "/r/mono", Command: long, Step: 1}) {
		t.Errorf("the long command in flare_update = %+v, want it whole", f)
	}
}

// indirectFinding is a finding of an indirect npm package of repo that
// parent brings in, which the plan puts in its refresh step.
func indirectFinding(repo, parent, name, vuln, tier, level string) finding.Finding {
	f := depFinding(repo, name, vuln, tier, level)
	f.Component.Dep = &inventory.DepInfo{LockFile: "package-lock.json", DirectKnown: true, Chain: []string{parent, name}}
	f.Key = finding.Key(f.Component, finding.KindVuln, vuln)
	f.Action.Title, f.Action.Command = "Refresh "+name+" to 1.0.1", "npm update '"+name+"'"
	return f
}

// TestARepoUpdateNamesTheStepOfItsUrgentFlaw checks rulings R715 to R717
// with the shape of dry run 4: the first command of the plan updates a
// direct package of tier list, and the only notify flaw is in the refresh
// step after it. The agent read "One command", ran the first command only,
// and npm still said "1 critical" (P1). The plan order stays, because a
// refresh step can need the update step before it (R465, R645).
func TestARepoUpdateNamesTheStepOfItsUrgentFlaw(t *testing.T) {
	const repo = "/code/web"
	fs := []finding.Finding{
		depFinding(repo, "vite", "CVE-2026-3001", finding.List, feed.SeverityMedium),
		depFinding(repo, "postcss", "CVE-2026-3002", finding.List, feed.SeverityLow),
		indirectFinding(repo, "express", "proxy-addr", "CVE-2026-3003", finding.Notify, feed.SeverityCritical),
	}
	o, _ := savedScan(t, fs)
	c := startServer(t, o)
	id := "repo|" + repo

	var list []struct {
		ID           string        `json:"id"`
		Effort       things.Label  `json:"effort"`
		FirstCommand *firstCommand `json:"first_command"`
		UrgentStep   *stepRef      `json:"urgent_step"`
	}
	decode(t, c.tool("flare_updates", nil), "updates", &list)
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("updates = %+v, want the one repo", list)
	}
	got := list[0]
	if got.Effort.Code == things.EffortOneCommand {
		t.Errorf("effort = %q, but the plan has two commands", got.Effort.Code)
	}
	if f := got.FirstCommand; f == nil || f.Step != 1 || f.Tier != finding.List || f.Command != "npm install 'vite@1.0.1' 'postcss@1.0.1'" {
		t.Errorf("first_command = %+v, want step 1 of tier list", f)
	}
	if u := got.UrgentStep; u == nil || *u != (stepRef{Folder: repo, Step: 2, Kind: things.StepRefresh, Tier: finding.Notify, HasCommand: true}) {
		t.Errorf("urgent_step = %+v, want the refresh step 2 of tier notify", u)
	}

	var one struct {
		Steps          []planStep        `json:"steps"`
		Actions        []json.RawMessage `json:"actions"`
		ActionCount    int               `json:"action_count"`
		ActionsLeftOut int               `json:"actions_left_out"`
		UrgentStep     *stepRef          `json:"urgent_step"`
	}
	decode(t, c.tool("flare_update", map[string]any{"update_id": id}), "update", &one)
	want := []planStep{
		{Step: 1, Folder: repo, Kind: things.StepUpdate, Tier: finding.List, Commands: []string{"npm install 'vite@1.0.1' 'postcss@1.0.1'"}},
		{Step: 2, Folder: repo, Kind: things.StepRefresh, Tier: finding.Notify, Commands: []string{"npm update 'proxy-addr'"}},
	}
	if !reflect.DeepEqual(one.Steps, want) {
		t.Errorf("steps = %+v, want %+v", one.Steps, want)
	}
	if one.Actions != nil || one.ActionCount == 0 || one.ActionsLeftOut != one.ActionCount {
		t.Errorf("%d actions given, %d left out of %d; want none given and all counted", len(one.Actions), one.ActionsLeftOut, one.ActionCount)
	}
	if one.UrgentStep == nil || one.UrgentStep.Step != 2 {
		t.Errorf("flare_update urgent_step = %+v, want step 2", one.UrgentStep)
	}
	var total int
	decode(t, c.tool("flare_actions", map[string]any{"update_id": id}), "total", &total)
	if total != len(fs) {
		t.Errorf("flare_actions gives %d actions of the update, want one for each package, %d", total, len(fs))
	}
	// The count of the actions left out is what flare_actions gives, not the
	// actions of the update, which also hold its combined action (R725).
	if one.ActionsLeftOut != total {
		t.Errorf("actions_left_out = %d, flare_actions gives %d; want the same", one.ActionsLeftOut, total)
	}

	// When the first command is in the urgent step, no urgent_step is given.
	o2, _ := savedScan(t, []finding.Finding{depFinding(repo, "vite", "CVE-2026-3001", finding.Notify, feed.SeverityCritical),
		indirectFinding(repo, "express", "proxy-addr", "CVE-2026-3003", finding.List, feed.SeverityLow)})
	var same []struct {
		FirstCommand *firstCommand `json:"first_command"`
		UrgentStep   *stepRef      `json:"urgent_step"`
	}
	decode(t, startServer(t, o2).tool("flare_updates", nil), "updates", &same)
	if len(same) != 1 || same[0].UrgentStep != nil || same[0].FirstCommand == nil || same[0].FirstCommand.Tier != finding.Notify {
		t.Errorf("updates = %+v, want the first command of tier notify and no urgent_step", same)
	}
}

// TestFlareUpdateOfAManyFolderRepoStaysInTheBudget checks the limits of
// ruling R717: the steps that flare_update gives in place of the actions
// are not a list that the budget loop can cut, so their number and the
// length of their commands are capped, and the answer stays inside
// answerBudget.
func TestFlareUpdateOfAManyFolderRepoStaysInTheBudget(t *testing.T) {
	const repo = "/code/mono"
	var fs []finding.Finding
	for i := range 30 {
		for j := range 20 {
			f := depFinding(repo, fmt.Sprintf("a-rather-long-package-name-%02d", j), fmt.Sprintf("CVE-2026-%02d%02d", i, j), finding.List, feed.SeverityMedium)
			lock := fmt.Sprintf("packages/p%02d/package-lock.json", i)
			f.Component.Location.Path, f.Component.Dep.LockFile = filepath.Join(repo, lock), lock
			f.Key = finding.Key(f.Component, finding.KindVuln, f.VulnID)
			fs = append(fs, f)
		}
	}
	o, _ := savedScan(t, fs)
	c := startServer(t, o)
	r := c.tool("flare_update", map[string]any{"update_id": "repo|" + repo})
	var one struct {
		Steps        []planStep `json:"steps"`
		PlanSteps    int        `json:"plan_steps"`
		StepsLeftOut int        `json:"steps_left_out"`
	}
	decode(t, r, "update", &one)
	if len(one.Steps) != planStepsGiven || one.StepsLeftOut != one.PlanSteps-planStepsGiven || one.PlanSteps != 30 {
		t.Errorf("%d steps given, %d left out of %d; want %d given", len(one.Steps), one.StepsLeftOut, one.PlanSteps, planStepsGiven)
	}
	for _, st := range one.Steps {
		if !st.Long || len(st.Commands) != 0 {
			t.Errorf("step %d gives %d commands, long %v; want a long command left out", st.Step, len(st.Commands), st.Long)
		}
	}
	body, err := json.Marshal(r.body)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > answerBudget {
		t.Errorf("the answer is %d bytes, over the budget of %d", len(body), answerBudget)
	}
}

// TestFlareUpdateWithALongFirstCommandStaysInTheBudget checks the worst
// case of the caps of ruling R717 with R449: a first command of 11 KB, which
// flare_update gives whole, and 10 steps whose commands are just under the
// long limit. The findings page is the only list that the budget loop can
// cut, so the steps and the first command must leave room for it.
func TestFlareUpdateWithALongFirstCommandStaysInTheBudget(t *testing.T) {
	const repo = "/code/big"
	var fs []finding.Finding
	var keys []string
	for i := range 30 {
		f := depFinding(repo, fmt.Sprintf("pkg%02d", i), fmt.Sprintf("CVE-2026-4%03d", i), finding.List, feed.SeverityMedium)
		fs, keys = append(fs, f), append(keys, f.Key)
	}
	first := "npm install " + strings.Repeat("'some-package-name@1.0.1' ", 11000/26)
	near := "npm update " + strings.Repeat("'a-package-name' ", 22)
	type step struct {
		Kind     string   `json:"kind"`
		Tier     string   `json:"tier"`
		Commands []string `json:"commands"`
	}
	steps := []step{{"update", finding.List, []string{first}}}
	for range planStepsGiven {
		steps = append(steps, step{"refresh", finding.List, []string{near}})
	}
	thing := map[string]any{"id": "repo|" + repo, "kind": "repo", "name": "big", "finding_keys": keys,
		"plan": []map[string]any{{"folder": repo, "steps": steps}}}
	saved, err := json.Marshal([]any{thing})
	if err != nil {
		t.Fatal(err)
	}
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated, out.Findings, out.Things = testNow, fs, saved
	saveOutput(t, o, out)
	r := startServer(t, o).tool("flare_update", map[string]any{"update_id": "repo|" + repo})
	var one struct {
		FirstCommand firstCommand `json:"first_command"`
		Steps        []planStep   `json:"steps"`
	}
	decode(t, r, "update", &one)
	if one.FirstCommand.Command != first || len(near) >= longCommand || len(one.Steps) != planStepsGiven || len(one.Steps[1].Commands) != 1 {
		t.Fatalf("first command of %d bytes and %d steps, want the whole first command and %d steps", len(one.FirstCommand.Command), len(one.Steps), planStepsGiven)
	}
	body, err := json.Marshal(r.body)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > answerBudget {
		t.Errorf("the answer is %d bytes, over the budget of %d", len(body), answerBudget)
	}
}

// TestFlareFindingsGivesTheFindingsAndTheKeysItLacks checks flare_findings:
// the findings in the order of the keys, the keys that the scan does not
// have, and the limits of the key list.
func TestFlareFindingsGivesTheFindingsAndTheKeysItLacks(t *testing.T) {
	fs := twoRepos()
	o, _ := savedScan(t, fs)
	c := startServer(t, o)
	many := make([]string, maxKeys+1)
	for i := range many {
		many[i] = fmt.Sprintf("k%d", i)
	}
	tests := []struct {
		name        string
		keys        []string
		wantFound   []string
		wantMissing []string
		wantCode    string
	}{
		{"found and missing keys", []string{fs[5].Key, "vuln|npm|gone|/x|1|CVE-1", fs[0].Key},
			[]string{fs[5].Key, fs[0].Key}, []string{"vuln|npm|gone|/x|1|CVE-1"}, ""},
		{"a key twice gives one finding", []string{fs[1].Key, fs[1].Key}, []string{fs[1].Key}, []string{}, ""},
		{"no key is refused", []string{}, nil, nil, codeBadRequest},
		{"more than the cap is refused", many, nil, nil, codeBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := c.tool("flare_findings", map[string]any{"keys": tt.keys})
			if tt.wantCode != "" {
				if !r.isError || r.code() != tt.wantCode {
					t.Fatalf("error %v, code %q, want %q", r.isError, r.code(), tt.wantCode)
				}
				return
			}
			var found []finding.Finding
			var missing []string
			decode(t, r, "findings", &found)
			decode(t, r, "not_found", &missing)
			var keys []string
			for _, f := range found {
				keys = append(keys, f.Key)
				if len(f.Proof) == 0 {
					t.Errorf("finding %s has no proof links, want all its fields", f.Key)
				}
			}
			if !slices.Equal(keys, tt.wantFound) || !slices.Equal(missing, tt.wantMissing) {
				t.Errorf("findings %v, not_found %v; want %v and %v", keys, missing, tt.wantFound, tt.wantMissing)
			}
		})
	}
}

// TestANotificationNamesTheRecordAndItsGroup checks item A7 of the plan:
// vuln_id is the record ID at the end of the finding key, and the ID that
// the notification state is kept under goes to group when it differs.
func TestANotificationNamesTheRecordAndItsGroup(t *testing.T) {
	tests := []struct {
		name, key, stored   string
		wantVuln, wantGroup string
	}{
		{"a package keeps its record ID", "vuln|npm|alpha|/code/a:package-lock.json|1.0.0|CVE-2026-0001", "CVE-2026-0001", "CVE-2026-0001", ""},
		{"a macOS update names its group", "vuln|macOS|macos|/|26.0|CVE-2026-0002", "update_os:macOS:macos:/", "CVE-2026-0002", "update_os:macOS:macos:/"},
		{"a grouped app names its group", "vuln|Homebrew|node|/opt/homebrew/Cellar/node/24.1.0|24.1.0|CVE-2026-0003",
			"app|Homebrew|node|/opt/homebrew/Cellar/node#24", "CVE-2026-0003", "app|Homebrew|node|/opt/homebrew/Cellar/node#24"},
		{"a key that is not a finding key keeps its stored ID", "k1", "CVE-2026-0004", "CVE-2026-0004", ""},
	}
	o := testOptions(t)
	enable(t, o)
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []edb.NotifiedRow
	for _, tt := range tests {
		rows = append(rows, edb.NotifiedRow{Key: tt.key, VulnID: tt.stored, Tier: finding.Notify, Facts: json.RawMessage(`{}`), Date: testNow, Channel: "alert"})
	}
	if err := db.SaveNotified(rows); err != nil {
		t.Fatal(err)
	}
	db.Close()
	var got []sentEntry
	decode(t, startServer(t, o).tool("flare_notifications", nil), "notifications", &got)
	byKey := map[string]sentEntry{}
	for _, e := range got {
		byKey[e.Key] = e
	}
	for _, tt := range tests {
		if e := byKey[tt.key]; e.VulnID != tt.wantVuln || e.Group != tt.wantGroup {
			t.Errorf("%s: vuln_id %q, group %q; want %q and %q", tt.name, e.VulnID, e.Group, tt.wantVuln, tt.wantGroup)
		}
	}
}

// TestANotificationCursorGoesStaleWhenTheTableChanges checks ruling R466:
// a daily summary with --record writes notified rows with no new scan, so
// the cursor of flare_notifications is dated by the rows themselves. A
// cursor taken before such rows is stale, because its offset would skip or
// repeat entries of the new list.
func TestANotificationCursorGoesStaleWhenTheTableChanges(t *testing.T) {
	o, _ := savedScan(t, twoRepos())
	row := func(key string, date time.Time) edb.NotifiedRow {
		return edb.NotifiedRow{Key: key, VulnID: "CVE-2026-0001", Tier: finding.Notify, Facts: json.RawMessage(`{}`), Date: date, Channel: "summary"}
	}
	save := func(rows ...edb.NotifiedRow) {
		t.Helper()
		db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := db.SaveNotified(rows); err != nil {
			t.Fatal(err)
		}
	}
	save(row("k1", testNow), row("k2", testNow), row("k3", testNow))
	c := startServer(t, o)
	tests := []struct {
		name     string
		change   []edb.NotifiedRow
		wantCode string
	}{
		{"an unchanged table keeps the cursor", nil, ""},
		{"a new row makes it stale", []edb.NotifiedRow{row("k0", testNow.Add(time.Hour))}, codeStaleCursor},
		{"a new date of a row makes it stale", []edb.NotifiedRow{row("k3", testNow.Add(2*time.Hour))}, codeStaleCursor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var next *string
			decode(t, c.tool("flare_notifications", map[string]any{"limit": 1}), "next_cursor", &next)
			if next == nil {
				t.Fatal("the first page has no next cursor")
			}
			if tt.change != nil {
				save(tt.change...)
			}
			r := c.tool("flare_notifications", map[string]any{"limit": 1, "cursor": *next})
			code := ""
			if r.isError {
				code = r.code()
			}
			if code != tt.wantCode {
				t.Errorf("the second page: error code %q, want %q", code, tt.wantCode)
			}
		})
	}
}

// The Claude directory plugin (claude-plugin/) must start the installed app's
// engine, not a binary shipped in the plugin. A wrong command or a launcher
// that no longer execs Flare.app would give agents an old or missing server.
func TestTheClaudePluginStartsTheInstalledEngine(t *testing.T) {
	root := filepath.Join("..", "..", "claude-plugin")
	raw, err := os.ReadFile(filepath.Join(root, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	flare, ok := cfg.Servers["flare"]
	if !ok {
		t.Fatal("claude-plugin/.mcp.json has no flare server")
	}
	if flare.Command != "${CLAUDE_PLUGIN_ROOT}/server/flare-mcp" {
		t.Errorf("flare command = %q, want the plugin launcher", flare.Command)
	}
	if len(flare.Args) != 0 {
		t.Errorf("flare args = %v, want none", flare.Args)
	}
	script, err := os.ReadFile(filepath.Join(root, "server", "flare-mcp"))
	if err != nil {
		t.Fatal(err)
	}
	const engine = "/Applications/Flare.app/Contents/MacOS/flare-engine"
	if !strings.Contains(string(script), "exec \"$engine\" mcp") || !strings.Contains(string(script), engine) {
		t.Fatalf("claude-plugin/server/flare-mcp does not exec %s mcp", engine)
	}
}

// The Claude Desktop Extension (app/Resources/mcpb/manifest.json, built by
// scripts/build-mcpb.sh) lists the tools for Claude Desktop to show before
// the server runs. A tool that is renamed or added here and not there would
// show a wrong list, so the manifest must name every tool of the server, in
// its order, with its title.
func TestTheDesktopExtensionListsEveryToolWithItsTitle(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "app", "Resources", "mcpb", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	var want, got []string
	for _, tl := range (&server{}).tools() {
		want = append(want, tl.tool.Name+": "+toolTitles[tl.tool.Name])
	}
	for _, tl := range manifest.Tools {
		got = append(got, tl.Name+": "+tl.Description)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the manifest lists\n%s\nbut the server has\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestAnAppUpdateGivesItsDescriptionToTheAgent checks that flare_updates
// keeps the one-sentence description of an app but not its links (the small
// form stays small), and that flare_update gives the links too.
func TestAnAppUpdateGivesItsDescriptionToTheAgent(t *testing.T) {
	f := appFinding("Notes", "CVE-2026-0900", finding.Top, feed.SeverityHigh)
	f.App = &feed.AppGuide{ID: "notes", Name: "Notes", Description: "A note taking app.",
		ReleaseNotesURL: "https://notes.example/releases", HomepageURL: "https://notes.example"}
	f.Action.Steps = []string{"Open Notes.", "Choose Check for Updates."}
	o, _ := savedScan(t, []finding.Finding{f})
	c := startServer(t, o)

	var updates []map[string]any
	decode(t, c.tool("flare_updates", nil), "updates", &updates)
	if len(updates) != 1 {
		t.Fatalf("updates = %v, want one", updates)
	}
	small := updates[0]
	if small["description"] != "A note taking app." {
		t.Errorf("flare_updates description = %v", small["description"])
	}
	if _, ok := small["release_notes_url"]; ok {
		t.Errorf("flare_updates gives the release notes link: %v", small)
	}
	id, _ := small["id"].(string)

	var update map[string]any
	decode(t, c.tool("flare_update", map[string]any{"update_id": id}), "update", &update)
	if update["description"] != "A note taking app." || update["release_notes_url"] != "https://notes.example/releases" ||
		update["homepage_url"] != "https://notes.example" {
		t.Errorf("flare_update = %v, want the description and both links", update)
	}

	var actions []struct {
		Action struct {
			Steps []string `json:"steps"`
		} `json:"action"`
	}
	decode(t, c.tool("flare_actions", nil), "actions", &actions)
	if len(actions) != 1 || len(actions[0].Action.Steps) != 2 {
		t.Errorf("actions = %+v, want one action with two steps", actions)
	}
}

// dockerFinding is an image package finding of the entry with the given
// ID. Only its key and tier matter to the tools.
func dockerFinding(image, vuln, tier, level string) finding.Finding {
	c := inventory.Component{Kind: inventory.KindPackage, Ecosystem: "Debian:12", Name: "libssl", Version: "3.0.1",
		Location: inventory.Location{Path: image, ImageRef: image}}
	return withFix(finding.Finding{
		Key: finding.Key(c, finding.KindVuln, vuln), Component: c, Kind: finding.KindVuln, VulnID: vuln, RecordID: vuln,
		Aliases: []string{}, Summary: "A flaw in libssl of " + image + " lets a crafted request crash it.",
		Severity: feed.Severity{Level: level}, Confidence: "certain", Reasons: []string{}, Tier: tier,
	}, "3.0.2", finding.Action{Type: finding.ActionRebuildImage, Title: "Pull a new copy of " + image, Steps: []string{}})
}

// dockerEntry is one entry of the Docker group with the findings fs, and
// the action group that the scan writes for it.
func dockerEntry(id, kind, name string, fs []finding.Finding) (things.Thing, finding.ActionGroup) {
	keys := make([]string, 0, len(fs))
	for _, f := range fs {
		keys = append(keys, f.Key)
	}
	act := finding.Action{Type: finding.ActionRebuildImage, Title: "Pull a new copy of " + name, Steps: []string{}}
	t := things.Thing{
		ID: id, Place: things.PlaceMac, Kind: things.KindDockerEntry, Name: name, When: things.Today,
		Action: act, Actions: []finding.Action{act}, FindingKeys: keys, FlawList: []things.Flaw{},
		Entry: &things.DockerEntry{Entry: kind, Ref: name, Commands: []things.DockerCommand{{Folder: "/Users/dev/" + name, Command: "docker pull '" + name + "'"}}},
	}
	switch kind {
	case things.EntryContainers:
		t.Entry.Containers = []inventory.ContainerRef{{Name: name, State: "running"}}
	case things.EntryUnused:
		t.Entry.Images = []string{"old:1", "old:2", "old:3"}
	}
	return t, finding.ActionGroup{Action: act, Tier: fs[0].Tier, FindingKeys: keys}
}

// dockerScan saves a scan whose output holds the Docker group of the given
// entries: a containers entry for each name of containers, each with
// perEntry findings, one no_fix entry and one unused entry. The group is
// made by things.Compose, so its shape is the scan's.
func dockerScan(t *testing.T, containers []string, perEntry int) (engine.Options, finding.Output) {
	t.Helper()
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	var list []things.Thing
	add := func(id, kind, name string) {
		var fs []finding.Finding
		for i := range perEntry {
			tier := finding.Top
			if i%2 == 1 {
				tier = finding.List
			}
			fs = append(fs, dockerFinding(name, fmt.Sprintf("CVE-2026-%s-%d", strings.ReplaceAll(id, "|", ""), i), tier, feed.SeverityHigh))
		}
		e, g := dockerEntry(id, kind, name, fs)
		list = append(list, e)
		out.Findings = append(out.Findings, fs...)
		out.Actions = append(out.Actions, g)
	}
	for _, c := range containers {
		add("docker|containers|"+c, things.EntryContainers, c)
	}
	add("docker|no_fix|libssl", things.EntryNoFix, "libssl")
	add("docker|unused", things.EntryUnused, "old images")
	body, err := json.Marshal(things.Compose(list, nil))
	if err != nil {
		t.Fatal(err)
	}
	out.Things = body
	saveOutput(t, o, out)
	return o, out
}

// TestUpdatesGivesTheDockerGroupInSmallForm checks that flare_updates gives
// the group as one update with its entry count and summary, and no entry or
// big field.
func TestUpdatesGivesTheDockerGroupInSmallForm(t *testing.T) {
	o, out := dockerScan(t, []string{"web", "db"}, 2)
	c := startServer(t, o)
	var saved []things.Thing
	if err := json.Unmarshal(out.Things, &saved); err != nil {
		t.Fatal(err)
	}
	var list []map[string]json.RawMessage
	r := c.tool("flare_updates", map[string]any{"kind": "docker"})
	decode(t, r, "updates", &list)
	if len(list) != 1 {
		t.Fatalf("%d updates of kind docker, want 1", len(list))
	}
	g := list[0]
	var count int
	if err := json.Unmarshal(g["entry_count"], &count); err != nil || count != 4 {
		t.Errorf("entry_count = %s, want 4", g["entry_count"])
	}
	var sum things.DockerSummary
	if err := json.Unmarshal(g["summary"], &sum); err != nil || sum != saved[0].Docker.Summary || sum.Running != 2 || sum.UnusedImages != 3 {
		t.Errorf("summary = %s (%v), want 2 running containers and 3 unused images, as the saved group %+v", g["summary"], err, saved[0].Docker.Summary)
	}
	for _, big := range []string{"docker", "docker_entry", "finding_keys", "actions", "flaw_list"} {
		if _, ok := g[big]; ok {
			t.Errorf("the small form of the group has %q", big)
		}
	}
	if r := c.tool("flare_updates", map[string]any{"kind": "image"}); r.isError {
		t.Errorf("kind image is refused: %s", r.body["error"])
	}
}

// dockerEntryPage is the part of an entry of flare_update's group answer
// that these tests read.
type dockerEntryPage struct {
	ID           string                 `json:"id"`
	Section      string                 `json:"section"`
	Title        string                 `json:"title"`
	FindingCount int                    `json:"finding_count"`
	Commands     []things.DockerCommand `json:"commands"`
	Findings     []brief                `json:"top_findings"`
	Entry        json.RawMessage        `json:"docker_entry"`
}

// TestUpdateOfTheGroupPagesItsEntries checks that flare_update of the group
// gives its entries 5 at a time with a cursor, each with its commands and at
// most 3 brief findings, and that a cursor of a new scan is stale.
func TestUpdateOfTheGroupPagesItsEntries(t *testing.T) {
	o, _ := dockerScan(t, []string{"a", "b", "c", "d", "e"}, 5) // 5 containers + no_fix + unused = 7
	c := startServer(t, o)
	args := map[string]any{"update_id": "docker"}
	r1 := c.tool("flare_update", args)
	var p1 []dockerEntryPage
	decode(t, r1, "entries", &p1)
	var next *string
	decode(t, r1, "next_cursor", &next)
	var total int
	decode(t, r1, "total", &total)
	if len(p1) != 5 || next == nil || total != 7 {
		t.Fatalf("page 1 has %d entries, cursor %v, total %d; want 5, a cursor and 7", len(p1), next, total)
	}
	for _, e := range p1 {
		if len(e.Findings) != 3 || e.FindingCount != 5 || len(e.Commands) == 0 || e.Commands[0].Folder == "" || e.Section == "" || e.Title == "" {
			t.Errorf("entry %s = %+v, want 3 brief findings of 5, commands with their folder, a section and a title", e.ID, e)
		}
	}
	var group map[string]json.RawMessage
	decode(t, r1, "update", &group)
	for _, big := range []string{"docker", "flaw_list", "finding_keys", "actions"} {
		if _, ok := group[big]; ok {
			t.Errorf("the group of flare_update has %q", big)
		}
	}
	r2 := c.tool("flare_update", map[string]any{"update_id": "docker", "cursor": *next})
	var p2 []dockerEntryPage
	decode(t, r2, "entries", &p2)
	var next2 *string
	decode(t, r2, "next_cursor", &next2)
	if len(p2) != 2 || next2 != nil {
		t.Errorf("page 2 has %d entries and cursor %v, want 2 and none", len(p2), next2)
	}
	sections := map[string]bool{}
	for _, e := range append(p1, p2...) {
		sections[e.Section] = true
	}
	if !sections["containers"] || !sections["no_fix"] || !sections["unused"] {
		t.Errorf("sections = %v, want containers, no_fix and unused", sections)
	}
	// A new scan makes the cursor stale (R467 and the stamp of the scan).
	saveOutput(t, o, func() finding.Output {
		_, out := dockerScan(t, []string{"a"}, 1)
		out.Generated = testNow.Add(time.Hour)
		return out
	}())
	if r := c.tool("flare_update", map[string]any{"update_id": "docker", "cursor": *next}); !r.isError || r.code() != codeStaleCursor {
		t.Errorf("a cursor of an older scan: error %v, code %q, want %s", r.isError, r.code(), codeStaleCursor)
	}
}

// TestUpdateOfAnEntryGivesItsFindings checks that an entry ID gives that
// entry as an update with its findings.
func TestUpdateOfAnEntryGivesItsFindings(t *testing.T) {
	o, _ := dockerScan(t, []string{"web"}, 4)
	c := startServer(t, o)
	r := c.tool("flare_update", map[string]any{"update_id": "docker|containers|web"})
	var u struct {
		ID           string `json:"id"`
		Kind         string `json:"kind"`
		FindingCount int    `json:"finding_count"`
	}
	decode(t, r, "update", &u)
	var fs []brief
	decode(t, r, "findings", &fs)
	if u.ID != "docker|containers|web" || u.Kind != things.KindDockerEntry || u.FindingCount != 4 || len(fs) != 4 {
		t.Errorf("update %+v with %d findings, want the entry with 4", u, len(fs))
	}
}

// TestActionsTakeTheGroupOrAnEntry checks that flare_actions takes the group
// ID (every entry's action), an entry ID (one) and refuses an unknown ID.
func TestActionsTakeTheGroupOrAnEntry(t *testing.T) {
	o, _ := dockerScan(t, []string{"web", "db"}, 2)
	c := startServer(t, o)
	ids := func(args map[string]any) []string {
		var as []actionEntry
		decode(t, c.tool("flare_actions", args), "actions", &as)
		var got []string
		for _, a := range as {
			got = append(got, a.UpdateID)
		}
		slices.Sort(got)
		return got
	}
	want := []string{"docker|containers|db", "docker|containers|web", "docker|no_fix|libssl", "docker|unused"}
	if got := ids(map[string]any{"update_id": "docker"}); !slices.Equal(got, want) {
		t.Errorf("the group gives the actions of %v, want %v", got, want)
	}
	if got := ids(map[string]any{"update_id": "docker|containers|web"}); !slices.Equal(got, []string{"docker|containers|web"}) {
		t.Errorf("an entry gives the actions of %v, want only itself", got)
	}
	if r := c.tool("flare_actions", map[string]any{"update_id": "docker|containers|nope"}); !r.isError || r.code() != codeNotFound {
		t.Errorf("an unknown entry: error %v, code %q, want %s", r.isError, r.code(), codeNotFound)
	}
}

// TestTheActionsOfAnEntryAndFlareActionsAgree checks that the actions that
// flare_update gives for an entry are the ones that flare_actions gives for
// its ID.
func TestTheActionsOfAnEntryAndFlareActionsAgree(t *testing.T) {
	o, _ := dockerScan(t, []string{"web", "db"}, 2)
	c := startServer(t, o)
	var entries []struct {
		ID      string           `json:"id"`
		Actions []finding.Action `json:"actions"`
	}
	decode(t, c.tool("flare_update", map[string]any{"update_id": "docker"}), "entries", &entries)
	if len(entries) != 4 {
		t.Fatalf("%d entries, want 4", len(entries))
	}
	for _, e := range entries {
		var as []actionEntry
		decode(t, c.tool("flare_actions", map[string]any{"update_id": e.ID}), "actions", &as)
		if len(as) != len(e.Actions) || len(as) == 0 {
			t.Fatalf("entry %s: %d actions of flare_actions and %d of flare_update", e.ID, len(as), len(e.Actions))
		}
		for i := range as {
			if !reflect.DeepEqual(as[i].Action, e.Actions[i]) {
				t.Errorf("entry %s action %d: flare_actions gives %+v, flare_update gives %+v", e.ID, i, as[i].Action, e.Actions[i])
			}
		}
	}
}

// TestAGroupThatDoesNotFitGivesFewerEntries checks the budget (R479) on a
// group whose entries are far bigger than one page can hold.
func TestAGroupThatDoesNotFitGivesFewerEntries(t *testing.T) {
	var names []string
	for i := range 20 {
		names = append(names, fmt.Sprintf("container-%02d-%s", i, strings.Repeat("x", 40)))
	}
	o, out := dockerScan(t, names, 3)
	var list []things.Thing
	if err := json.Unmarshal(out.Things, &list); err != nil {
		t.Fatal(err)
	}
	g := list[0]
	for i := range g.Docker.Containers {
		for j := range 40 {
			g.Docker.Containers[i].Entry.Commands = append(g.Docker.Containers[i].Entry.Commands,
				things.DockerCommand{Folder: "/Users/dev/some/long/folder", Command: fmt.Sprintf("docker compose -f '/Users/dev/some/long/folder/compose.yaml' up -d service-%d", j)})
		}
	}
	var err error
	if out.Things, err = json.Marshal([]things.Thing{g}); err != nil {
		t.Fatal(err)
	}
	saveOutput(t, o, out)
	c := startServer(t, o)
	r := c.tool("flare_update", map[string]any{"update_id": "docker", "limit": 20})
	var es []dockerEntryPage
	decode(t, r, "entries", &es)
	text, _ := json.Marshal(r.body)
	if len(text) > answerBudget || len(es) >= 20 || len(es) == 0 {
		t.Errorf("%d entries in %d bytes, want fewer than 20 and at most %d bytes", len(es), len(text), answerBudget)
	}
	var note string
	decode(t, r, "page_note", &note)
	if note == "" {
		t.Error("a shortened page has no page_note")
	}
}

// TestAGroupThatDoesNotDecodeIsAnError checks that a saved Docker group
// whose sections do not decode gives an error on every tool that reads its
// entries, as a list of updates that does not decode does: an answer with
// no entry and no error would tell the agent that there is nothing to do
// (doubt-means-not-sure).
func TestAGroupThatDoesNotDecodeIsAnError(t *testing.T) {
	o, out := dockerScan(t, []string{"web"}, 1)
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(out.Things, &list); err != nil {
		t.Fatal(err)
	}
	list[0]["docker"] = json.RawMessage(`{"repos": 5}`)
	body, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	out.Things = body
	saveOutput(t, o, out)
	c := startServer(t, o)
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"flare_updates", nil},
		{"flare_update", map[string]any{"update_id": "docker"}},
		{"flare_update", map[string]any{"update_id": "docker|containers|web"}},
		{"flare_actions", map[string]any{"update_id": "docker"}},
		{"flare_actions", nil},
	} {
		if r := c.tool(tc.tool, tc.args); !r.isError {
			t.Errorf("%s %v gave no error for a group that does not decode", tc.tool, tc.args)
		}
	}
}

// withDone saves a scan of fs whose done list is done.
func withDone(t *testing.T, fs []finding.Finding, done []things.Done) engine.Options {
	t.Helper()
	o := testOptions(t)
	enable(t, o)
	out := outputOf(t, fs, testNow)
	var err error
	if out.Done, err = json.Marshal(done); err != nil {
		t.Fatal(err)
	}
	saveOutput(t, o, out)
	return o
}

// TestTheDoneUpdatesFollowTheFiltersAndComeOnTheFirstPageOnly checks that
// flare_updates gives a done update only when it passes the same when, place
// and kind filters as an open one (a filter on kind repo gave 13 old app
// rows in the dry run, agent dry run 3, P10), and only on the first page,
// while the progress counts stay on every page.
func TestTheDoneUpdatesFollowTheFiltersAndComeOnTheFirstPageOnly(t *testing.T) {
	done := []things.Done{
		{ID: "repo|/old", Name: "old", Place: "code", Kind: "repo", When: "today", DoneAt: testNow},
		{ID: "app|Old", Name: "Old", Place: "mac", Kind: "app", When: "later", DoneAt: testNow},
		// The done rows come from the flat list of things, where a Docker
		// entry has its own kind that the filter does not take.
		{ID: "docker|old/img", Name: "old/img", Place: "mac", Kind: "docker_entry", When: "later", DoneAt: testNow},
	}
	o := withDone(t, twoRepos(), done)
	c := startServer(t, o)
	doneIDs := func(args map[string]any) (ids []string, present, progress bool) {
		t.Helper()
		r := c.tool("flare_updates", args)
		var got []struct{ ID string }
		_, present = r.body["done"]
		_, progress = r.body["progress"]
		if present {
			decode(t, r, "done", &got)
		}
		for _, d := range got {
			ids = append(ids, d.ID)
		}
		return ids, present, progress
	}
	tests := []struct {
		name string
		args map[string]any
		want []string
	}{
		{"no filter", nil, []string{"repo|/old", "app|Old", "docker|old/img"}},
		{"kind", map[string]any{"kind": "repo"}, []string{"repo|/old"}},
		{"kind docker gives a done Docker entry", map[string]any{"kind": "docker"}, []string{"docker|old/img"}},
		{"place", map[string]any{"place": "mac"}, []string{"app|Old", "docker|old/img"}},
		{"when", map[string]any{"when": "later"}, []string{"app|Old", "docker|old/img"}},
		{"a filter that no done update passes", map[string]any{"kind": "image"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, present, progress := doneIDs(tt.args)
			if !present || !progress || !slices.Equal(got, tt.want) {
				t.Errorf("done = %v (present %v), progress present %v; want %v", got, present, progress, tt.want)
			}
		})
	}

	r := c.tool("flare_updates", map[string]any{"limit": 1})
	var next *string
	decode(t, r, "next_cursor", &next)
	if next == nil {
		t.Fatal("the first page has no next cursor")
	}
	second := c.tool("flare_updates", map[string]any{"limit": 1, "cursor": *next})
	if _, ok := second.body["done"]; ok {
		t.Errorf("page 2 has done = %s; want no done", second.body["done"])
	}
	if _, ok := second.body["progress"]; !ok {
		t.Error("page 2 has no progress; progress stays on every page")
	}
}

// groupedDep is a finding of a package in a lock file below the group
// folder /code/proj of a repo that is above it, with the steps that the
// scan gives the action: the "Run this in" step first. The scan output has
// this step; the MCP answers leave it out when the action gives the folder
// (agent dry run 3, P12).
func groupedDep(name, vuln, rel string) finding.Finding {
	f := depFinding("/code", name, vuln, finding.Top, feed.SeverityHigh)
	f.Component.Location.Group = "/code/proj"
	f.Component.Dep.LockFile = "proj/" + rel + "/package-lock.json"
	f.Action.Folder = "/code/proj/" + rel
	f.Action.Steps = []string{finding.RunInStep(rel), "Commit the updated lock file."}
	f.Key = finding.Key(f.Component, finding.KindVuln, vuln)
	return f
}

// TestTheMCPAnswersLeaveOutTheRunThisInStepOfTheActionFolder checks that an
// action that gives its folder has no first step that only repeats it, in
// every tool that gives an action, and that the saved scan keeps the step,
// because the app reads it.
func TestTheMCPAnswersLeaveOutTheRunThisInStepOfTheActionFolder(t *testing.T) {
	fs := []finding.Finding{
		groupedDep("alpha", "CVE-2026-0001", "web"),
		// The first step is not the step of the folder of this action.
		groupedDep("beta", "CVE-2026-0002", "api"),
	}
	fs[1].Action.Steps = []string{finding.RunInStep("elsewhere"), "Commit the updated lock file."}
	// The update is saved with no plan, as a scan of an older build saves
	// it, so that flare_update gives its actions and not its plan steps
	// (R717).
	o := testOptions(t)
	enable(t, o)
	saved := outputOf(t, fs, testNow)
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(saved.Things, &list); err != nil {
		t.Fatal(err)
	}
	for _, th := range list {
		delete(th, "plan")
	}
	var err error
	if saved.Things, err = json.Marshal(list); err != nil {
		t.Fatal(err)
	}
	saveOutput(t, o, saved)
	c := startServer(t, o)

	steps := func(a finding.Action) string { return strings.Join(a.Steps, "|") }
	wantAlpha := "Commit the updated lock file."
	wantBeta := finding.RunInStep("elsewhere") + "|Commit the updated lock file."

	var acts []struct{ Action finding.Action }
	decode(t, c.tool("flare_actions", nil), "actions", &acts)
	if len(acts) != 2 {
		t.Fatalf("%d actions, want 2", len(acts))
	}
	for _, e := range acts {
		want := wantAlpha
		if strings.Contains(e.Action.Title, "beta") {
			want = wantBeta
		}
		if got := steps(e.Action); got != want {
			t.Errorf("flare_actions: %s steps = %q, want %q", e.Action.Title, got, want)
		}
	}

	var fnd finding.Finding
	decode(t, c.tool("flare_finding", map[string]any{"key": fs[0].Key}), "finding", &fnd)
	if got := steps(fnd.Action); got != wantAlpha {
		t.Errorf("flare_finding steps = %q, want %q", got, wantAlpha)
	}

	var upd struct {
		Action  finding.Action
		Actions []finding.Action
	}
	decode(t, c.tool("flare_update", map[string]any{"update_id": "repo|/code/proj"}), "update", &upd)
	web := 0
	for _, a := range append([]finding.Action{upd.Action}, upd.Actions...) {
		if a.Folder != "/code/proj/web" {
			continue
		}
		web++
		if steps(a) != wantAlpha {
			t.Errorf("flare_update: web action steps = %q, want %q", steps(a), wantAlpha)
		}
	}
	if web == 0 {
		t.Errorf("flare_update gives no action of the web folder: %+v", upd)
	}

	if got := steps(saved.Findings[0].Action); got != finding.RunInStep("web")+"|"+wantAlpha {
		t.Errorf("the saved scan has steps %q; the app needs the Run this in step", got)
	}
}

// TestStatusGivesTheTimeOfEachAreaOfAMergedScan checks that flare_status
// tells the agent when each area was scanned, and gives no such key for an
// output that no check merged into.
func TestStatusGivesTheTimeOfEachAreaOfAMergedScan(t *testing.T) {
	for _, tt := range []struct {
		name  string
		scans map[string]time.Time
	}{
		{"area_scans of a merged scan", map[string]time.Time{"mac": testNow, "docker": testNow.Add(time.Minute)}},
		{"no area_scans", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := testOptions(t)
			enable(t, o)
			out := outputOf(t, twoRepos(), testNow)
			out.AreaScans = tt.scans
			saveOutput(t, o, out)
			r := startServer(t, o).tool("flare_status", nil)
			raw, has := r.body["area_scans"]
			if tt.scans == nil {
				if has {
					t.Errorf("area_scans = %s, want no key", raw)
				}
				return
			}
			var got map[string]time.Time
			if err := json.Unmarshal(raw, &got); err != nil || len(got) != len(tt.scans) {
				t.Fatalf("area_scans = %s (%v), want %d areas", raw, err, len(tt.scans))
			}
			for area, at := range tt.scans {
				if !got[area].Equal(at) {
					t.Errorf("area_scans[%s] = %v, want %v", area, got[area], at)
				}
			}
		})
	}
}

// TestTheCooldownCommandsOfAStepReachTheAgent checks ruling R728: the second
// form of the commands of an npm step, which keeps the cooldown of the repo,
// is in the steps of flare_update and in both forms of flare_repo_plan. In
// flare_update it counts toward the long rule of a step with its commands,
// so a step never gives one form whole and the other cut.
func TestTheCooldownCommandsOfAStepReachTheAgent(t *testing.T) {
	step := func(cmd string) things.PlanStep {
		return things.PlanStep{Kind: things.StepRefresh, Commands: []string{cmd},
			CooldownCommands: []string{cmd + " --before=2026-11-03"}, CooldownDays: 14}
	}
	short := "npm update 'qs'"
	long := "npm update '" + strings.Repeat("a", longCommand/2) + "'"
	steps, _ := planSteps([]things.PlanFolder{{Folder: "/code/web", Steps: []things.PlanStep{step(short), step(long)}}})
	if want := []string{short + " --before=2026-11-03"}; !slices.Equal(steps[0].CooldownCommands, want) || steps[0].CooldownDays != 14 {
		t.Errorf("step 1 = %+v, want the cooldown form %q of 14 days", steps[0], want)
	}
	if !steps[1].Long || len(steps[1].Commands) != 0 || len(steps[1].CooldownCommands) != 0 {
		t.Errorf("step 2 = %+v, want long with neither form, because both together are over %d bytes", steps[1], longCommand)
	}
	raw, err := json.Marshal(things.PlanFolder{Folder: "/code/web", Steps: []things.PlanStep{step(short)}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := shortPlan([]json.RawMessage{raw})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out[0]), `"cooldown_commands":["npm update 'qs' --before=2026-11-03"]`) {
		t.Errorf("short plan = %s, want the cooldown commands", out[0])
	}
}

// TestARepoWithOnlyCheckAdvisoryFindingsIsNotAnUpdate checks that confirmed
// findings with no upgrade target leave the update list (they are Advisories
// in the app). flare_finding still returns each finding for an agent that
// already has its key.
func TestARepoWithOnlyCheckAdvisoryFindingsIsNotAnUpdate(t *testing.T) {
	const ghsa = "https://github.com/advisories/GHSA-685w-q87j-wqw3"
	goMod := inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "Go", Name: "github.com/docker/distribution", Version: "2.8.3+incompatible",
		Location: inventory.Location{Repo: "/code/flare", Path: "/code/flare/go.mod"},
		Dep:      &inventory.DepInfo{LockFile: "go.mod", DirectKnown: true, Direct: false},
	}
	m := match.Match{
		Component: goMod,
		Record: feed.Record{
			ID: "CVE-2026-85747", Kind: feed.KindVuln, Summary: "Flaw in distribution",
			Severity: feed.Severity{Level: feed.SeverityMedium},
			Refs:     []string{ghsa},
		},
		Affected: feed.Affected{
			Ecosystem: "Go", Package: goMod.Name,
			Ranges: []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}, {LastAffected: "2.8.3+incompatible"}}}},
			Action: feed.Action{Type: finding.ActionBumpDependency},
		},
		Version: goMod.Version, Confidence: match.Certain,
	}
	fs := finding.Build([]match.Match{m}, nil, testNow)
	if len(fs) != 1 || fs[0].Action.Type != finding.ActionCheckAdvisory {
		t.Fatalf("finding = %+v, want check_advisory", fs)
	}

	o := testOptions(t)
	enable(t, o)
	saveOutput(t, o, outputOf(t, fs, testNow))
	c := startServer(t, o)

	if r := c.tool("flare_update", map[string]any{"update_id": "repo|/code/flare"}); !r.isError || r.code() != codeNotFound {
		t.Fatalf("flare_update: error %v code %q, want %s", r.isError, r.code(), codeNotFound)
	}
	var updates []json.RawMessage
	decode(t, c.tool("flare_updates", nil), "updates", &updates)
	if len(updates) != 0 {
		t.Errorf("flare_updates = %s, want no open updates", updates)
	}
	var advisories []advisoryEntry
	decode(t, c.tool("flare_advisories", map[string]any{"update_id": "repo|/code/flare"}), "advisories", &advisories)
	if len(advisories) != 1 || advisories[0].UpdateID != "repo|/code/flare" ||
		len(advisories[0].Flaws) != 1 || !slices.Equal(advisories[0].Flaws[0].FindingKeys, []string{fs[0].Key}) {
		t.Errorf("flare_advisories = %+v, want the repo advisory with its finding key", advisories)
	}
	var one finding.Finding
	decode(t, c.tool("flare_finding", map[string]any{"key": fs[0].Key}), "finding", &one)
	if one.Key != fs[0].Key || one.Action.Type != finding.ActionCheckAdvisory {
		t.Errorf("flare_finding = %+v, want the check_advisory finding", one)
	}

	// An oversized command-less other step marks Long and omits Notes/Packages so flare_update stays within budget.
	huge := things.PlanStep{
		Kind:     things.StepOther,
		Title:    "No upgrade target for big in the data: check the advisory",
		Notes:    []string{strings.Repeat("x", advisoryStepBudget+10)},
		Packages: []things.PlanPackage{{Name: "big", From: "1.0.0", FixUnknown: true}},
	}
	got, _ := planSteps([]things.PlanFolder{{Folder: "/code/big", Steps: []things.PlanStep{huge}}})
	if !got[0].Long || got[0].Title != huge.Title || len(got[0].Notes) != 0 || len(got[0].Packages) != 0 {
		t.Errorf("oversized advisory step = %+v, want Long with title kept and notes/packages omitted", got[0])
	}
}

// advisoryFinding builds a check_advisory finding for component c so tests
// can exercise both confirmed (no upgrade target) and unverified advisories.
func advisoryFinding(c inventory.Component, vuln, level, confidence string, reasons []string, lastAffected string) finding.Finding {
	return finding.Finding{
		Key: finding.Key(c, finding.KindVuln, vuln), Component: c, Kind: finding.KindVuln, VulnID: vuln, RecordID: vuln,
		Aliases: []string{}, Summary: "Advisory flaw " + vuln + " in " + c.Name,
		Severity: feed.Severity{Level: level}, Confidence: confidence, Reasons: reasons, Tier: finding.List,
		Proof:     []string{"https://example.org/advisories/" + vuln},
		Fix:       match.Fix{Unknown: true, LastAffected: lastAffected},
		Action:    finding.Action{Type: finding.ActionCheckAdvisory, Title: "Check the advisory for " + c.Name, Steps: []string{}},
		FirstSeen: testNow,
	}
}

// TestFlareAdvisoriesListsFiltersAndLinksToFindings checks flare_advisories,
// its area and update_id filters, the finding keys on each flaw, the status
// count, the advisory_count link on open and done updates, and paging.
func TestFlareAdvisoriesListsFiltersAndLinksToFindings(t *testing.T) {
	webPkg := func(name string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "npm", Name: name, Version: "1.0.0",
			Location: inventory.Location{Path: "/code/web/package-lock.json", Repo: "/code/web"},
			Dep:      &inventory.DepInfo{LockFile: "package-lock.json", Direct: true, DirectKnown: true, Chain: []string{}},
		}
	}
	brewFormula := func(name string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: name, Version: "1.0",
			Location: inventory.Location{Path: "/opt/homebrew/Cellar/" + name + "/1.0"},
		}
	}
	zoom := inventory.Component{
		Kind: inventory.KindApp, Ecosystem: "macOS-app", Name: "Zoom", Version: "6.0",
		Location: inventory.Location{Path: "/Applications/Zoom.app"},
	}
	worker := inventory.Component{
		Kind: inventory.KindImagePackage, Ecosystem: "Alpine", Name: "openssl", Version: "3.0",
		Location: inventory.Location{ImageRef: "worker:latest", ImageDigest: "sha256:worker"},
		Docker:   &inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{{Name: "worker", State: "running"}}},
	}
	webImg := inventory.Component{
		Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: "libssl", Version: "3.0.1",
		Location: inventory.Location{Path: "web:latest", ImageRef: "web:latest", ImageDigest: "sha256:web"},
		Docker:   &inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{{Name: "web", State: "running"}}},
	}

	webFix := depFinding("/code/web", "parser", "CVE-2026-0001", finding.Top, feed.SeverityHigh)
	cleanFix := depFinding("/code/clean", "okpkg", "CVE-2026-0002", finding.List, feed.SeverityMedium)
	webAdv1 := advisoryFinding(webPkg("router"), "CVE-2026-1001", feed.SeverityMedium, match.Certain, nil, "1.0.0")
	webAdv2 := advisoryFinding(webPkg("codec"), "CVE-2026-1002", feed.SeverityHigh, match.NotSure, []string{match.ReasonVersionNotComparable}, "")
	zoomAdv := advisoryFinding(zoom, "CVE-2026-1003", feed.SeverityHigh, match.NotSure, []string{match.HintNoVersionRange}, "")
	sqliteAdv := advisoryFinding(brewFormula("sqlite"), "CVE-2026-1004", feed.SeverityMedium, match.Certain, nil, "")
	zlibAdv := advisoryFinding(brewFormula("zlib"), "CVE-2026-1005", feed.SeverityMedium, match.Certain, nil, "")
	dockerAdv := advisoryFinding(worker, "CVE-2026-1006", feed.SeverityHigh, match.NotSure, []string{match.ReasonVersionNotComparable}, "")
	dockerFix := withFix(finding.Finding{
		Key: finding.Key(webImg, finding.KindVuln, "CVE-2026-0003"), Component: webImg, Kind: finding.KindVuln,
		VulnID: "CVE-2026-0003", RecordID: "CVE-2026-0003", Aliases: []string{}, Summary: "Flaw in libssl of web",
		Severity: feed.Severity{Level: feed.SeverityHigh}, Confidence: match.Certain, Reasons: []string{}, Tier: finding.Top,
	}, "3.0.2", finding.Action{Type: finding.ActionRebuildImage, Title: "Pull a new copy of web:latest", Steps: []string{}})

	fs := []finding.Finding{webFix, cleanFix, webAdv1, webAdv2, zoomAdv, sqliteAdv, zlibAdv, dockerAdv, dockerFix}
	o := testOptions(t)
	enable(t, o)
	out := outputOf(t, fs, testNow)
	doneRaw, err := json.Marshal([]things.Done{{
		ID: "app|/Applications/Zoom.app", Name: "Zoom", Place: things.PlaceMac, Kind: things.KindApp,
		When: things.ThisWeek, DoneAt: testNow, FindingCount: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	out.Done = doneRaw
	saveOutput(t, o, out)
	c := startServer(t, o)

	// Status reports the count of advisory items.
	var advCount int
	decode(t, c.tool("flare_status", nil), "advisories", &advCount)
	if advCount != 5 {
		t.Errorf("flare_status advisories = %d, want 5", advCount)
	}

	// Unfiltered call returns all 5 items and 6 flaws, maps thing_id to
	// update_id, and attaches finding keys that flare_finding can read.
	allRes := c.tool("flare_advisories", nil)
	if strings.Contains(string(allRes.body["advisories"]), `"thing_id"`) {
		t.Errorf("flare_advisories exposed thing_id: %s", allRes.body["advisories"])
	}
	var all []advisoryEntry
	var total, flawCount int
	decode(t, allRes, "advisories", &all)
	decode(t, allRes, "total", &total)
	decode(t, allRes, "flaw_count", &flawCount)
	if total != 5 || len(all) != 5 || flawCount != 6 {
		t.Fatalf("unfiltered: %d items (total %d), %d flaws; want 5 items and 6 flaws", len(all), total, flawCount)
	}
	for _, item := range all {
		if item.UpdateID == "" {
			t.Errorf("item %s has no update_id", item.Key)
		}
		for _, fl := range item.Flaws {
			if len(fl.FindingKeys) == 0 {
				t.Errorf("item %s flaw %s has no finding_keys", item.Key, fl.Flaw.ID)
			}
		}
	}
	// A finding key returned by flare_advisories resolves via flare_finding.
	var resolved finding.Finding
	decode(t, c.tool("flare_finding", map[string]any{"key": all[0].Flaws[0].FindingKeys[0]}), "finding", &resolved)
	if resolved.Key != all[0].Flaws[0].FindingKeys[0] {
		t.Errorf("flare_finding key = %q, want %q", resolved.Key, all[0].Flaws[0].FindingKeys[0])
	}

	// Filter branches.
	for _, tt := range []struct {
		name      string
		args      map[string]any
		wantKeys  []string
		wantFlaws int
		wantCode  string
	}{
		{"area code", map[string]any{"area": "code"}, []string{"repo|/code/web"}, 2, ""},
		{"area mac", map[string]any{"area": "mac"}, []string{"app|/Applications/Zoom.app", "homebrew|sqlite", "homebrew|zlib"}, 3, ""},
		{"area docker", map[string]any{"area": "docker"}, []string{things.AdvisoryKey(dockerAdv)}, 1, ""},
		{"unknown area is refused", map[string]any{"area": "cloud"}, nil, 0, codeBadRequest},
		{"mixed repo update_id", map[string]any{"update_id": "repo|/code/web"}, []string{"repo|/code/web"}, 2, ""},
		{"homebrew update_id gives every formula", map[string]any{"update_id": "homebrew"}, []string{"homebrew|sqlite", "homebrew|zlib"}, 2, ""},
		{"advisory-only app update_id", map[string]any{"update_id": "app|/Applications/Zoom.app"}, []string{"app|/Applications/Zoom.app"}, 1, ""},
		{"docker group update_id", map[string]any{"update_id": "docker"}, []string{things.AdvisoryKey(dockerAdv)}, 1, ""},
		{"open update with no advisories is empty", map[string]any{"update_id": "repo|/code/clean"}, []string{}, 0, ""},
		{"unknown update_id is not_found", map[string]any{"update_id": "repo|/code/missing"}, nil, 0, codeNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := c.tool("flare_advisories", tt.args)
			if tt.wantCode != "" {
				if !r.isError || r.code() != tt.wantCode {
					t.Fatalf("error %v code %q, want %q", r.isError, r.code(), tt.wantCode)
				}
				return
			}
			var items []advisoryEntry
			var fc int
			decode(t, r, "advisories", &items)
			decode(t, r, "flaw_count", &fc)
			gotKeys := make([]string, 0, len(items))
			for _, it := range items {
				gotKeys = append(gotKeys, it.Key)
			}
			if !slices.Equal(gotKeys, tt.wantKeys) || fc != tt.wantFlaws {
				t.Errorf("keys %v (%d flaws), want %v (%d flaws)", gotKeys, fc, tt.wantKeys, tt.wantFlaws)
			}
		})
	}

	// Open updates link to their advisory count only when they have advisories.
	var updates []map[string]any
	decode(t, c.tool("flare_updates", nil), "updates", &updates)
	counts := map[string]int{}
	for _, u := range updates {
		id, _ := u["id"].(string)
		if v, ok := u["advisory_count"].(float64); ok {
			counts[id] = int(v)
		}
	}
	if counts["repo|/code/web"] != 2 || counts["docker"] != 1 {
		t.Errorf("flare_updates advisory_count = %v, want web=2 and docker=1", counts)
	}
	if _, ok := counts["repo|/code/clean"]; ok {
		t.Errorf("repo|/code/clean has advisory_count in %v, want omitted", counts)
	}

	var webUpdate map[string]any
	decode(t, c.tool("flare_update", map[string]any{"update_id": "repo|/code/web"}), "update", &webUpdate)
	if v, _ := webUpdate["advisory_count"].(float64); int(v) != 2 {
		t.Errorf("flare_update web advisory_count = %v, want 2", webUpdate["advisory_count"])
	}

	// A done update that still has advisories reports advisory_count too.
	var doneAdv int
	decode(t, c.tool("flare_update", map[string]any{"update_id": "app|/Applications/Zoom.app"}), "advisory_count", &doneAdv)
	if doneAdv != 1 {
		t.Errorf("done flare_update Zoom advisory_count = %d, want 1", doneAdv)
	}

	// Paging walks all 5 items in order, and changing a filter rejects the cursor.
	var walked []string
	var next *string
	args := map[string]any{"limit": 2}
	for range 4 {
		r := c.tool("flare_advisories", args)
		var page []advisoryEntry
		decode(t, r, "advisories", &page)
		decode(t, r, "next_cursor", &next)
		for _, it := range page {
			walked = append(walked, it.Key)
		}
		if next == nil {
			break
		}
		args["cursor"] = *next
	}
	if len(walked) != 5 {
		t.Errorf("paged walk gave %v, want 5 items", walked)
	}
	firstPage := c.tool("flare_advisories", map[string]any{"limit": 2})
	decode(t, firstPage, "next_cursor", &next)
	if r := c.tool("flare_advisories", map[string]any{"area": "mac", "cursor": *next}); !r.isError || r.code() != codeBadRequest {
		t.Errorf("cursor with another area: error %v code %q, want %q", r.isError, r.code(), codeBadRequest)
	}
}
