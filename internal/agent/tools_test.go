package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

// outputOf is the saved output of a scan that found fs: the actions and the
// updates come from the real builders, so their sizes and links are the ones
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
// not tell the person "no fix yet" when Flare only cannot see the fix.
func TestFlareUpdateGivesItsFindingsMostUrgentFirst(t *testing.T) {
	// The keys sort in another order than the urgency, so that the order of
	// the answer is the urgency and not the key order of the saved update.
	noFix := depFinding("/code/a", "pkg0", "CVE-2026-0100", finding.List, feed.SeverityLow)
	noFix.Fix = match.Fix{NoFix: true}
	unknownFix := depFinding("/code/a", "pkg2", "CVE-2026-0102", finding.List, feed.SeverityMedium)
	unknownFix.Fix = match.Fix{Unknown: true}
	o, _ := savedScan(t, []finding.Finding{
		noFix,
		depFinding("/code/a", "pkg1", "CVE-2026-0101", finding.List, feed.SeverityHigh),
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
	var actions []finding.Action
	var count, findings int
	if json.Unmarshal(thing["actions"], &actions) != nil || len(actions) == 0 ||
		json.Unmarshal(thing["action_count"], &count) != nil || count != len(actions) ||
		json.Unmarshal(thing["finding_count"], &findings) != nil || findings != 5 {
		t.Errorf("actions %s, action_count %s, finding_count %s; want the actions, their count and 5 findings",
			thing["actions"], thing["action_count"], thing["finding_count"])
	}
	var total int
	decode(t, r, "total", &total)
	var vulns []string
	for {
		// The page is read through its JSON field names, because they are
		// what the agent reads.
		var page []struct {
			VulnID string `json:"vuln_id"`
			fix
		}
		decode(t, r, "findings", &page)
		for _, b := range page {
			vulns = append(vulns, b.VulnID)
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

// TestFlareUpdateCutsTheActionsOfABigRepo checks ruling R447: a repo with an
// action for each package gives thingActions of them and their count, and
// flare_actions with the update ID gives all of them.
func TestFlareUpdateCutsTheActionsOfABigRepo(t *testing.T) {
	var fs []finding.Finding
	for i := range thingActions + 5 {
		fs = append(fs, depFinding("/code/mono", fmt.Sprintf("pkg%02d", i), fmt.Sprintf("CVE-2026-2%03d", i), finding.List, feed.SeverityMedium))
	}
	o, _ := savedScan(t, fs)
	c := startServer(t, o)
	var thing struct {
		Actions     []finding.Action `json:"actions"`
		ActionCount int              `json:"action_count"`
	}
	decode(t, c.tool("flare_update", map[string]any{"update_id": "repo|/code/mono"}), "update", &thing)
	if len(thing.Actions) != thingActions || thing.ActionCount <= thingActions {
		t.Errorf("%d actions of %d, want %d and a higher count", len(thing.Actions), thing.ActionCount, thingActions)
	}
	var total int
	decode(t, c.tool("flare_actions", map[string]any{"update_id": "repo|/code/mono"}), "total", &total)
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
		`{"id":"repo|/r/mono","kind":"repo","finding_keys":["k4"],"plan":[{"folder":"/r/mono","steps":[{"kind":"update","commands":["` + long + `"]}]}]}]`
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
	}
	var list []small
	decode(t, c.tool("flare_updates", nil), "updates", &list)
	var one small
	decode(t, c.tool("flare_update", map[string]any{"update_id": "repo|/r/app"}), "update", &one)
	wantFirst := firstCommand{Folder: "/r/app/web", Command: "pnpm update 'a@1.0.1'"}
	for _, got := range []small{list[0], one} {
		if got.FindingCount != 2 || got.PlanSteps == nil || *got.PlanSteps != 3 || got.FirstCommand == nil || *got.FirstCommand != wantFirst {
			t.Errorf("repo update = %+v, want 2 findings, 3 plan steps and the first command %+v", got, wantFirst)
		}
	}
	if app := list[1]; app.FindingCount != 1 || app.PlanSteps != nil || app.FirstCommand != nil {
		t.Errorf("app update = %+v, want 1 finding and no plan fields", app)
	}
	decode(t, c.tool("flare_update", map[string]any{"update_id": "repo|/r/mono"}), "update", &one)
	if f := list[2].FirstCommand; f == nil || *f != (firstCommand{Folder: "/r/mono", Long: true}) {
		t.Errorf("the long command in flare_updates = %+v, want only its folder and long", f)
	}
	if f := one.FirstCommand; f == nil || *f != (firstCommand{Folder: "/r/mono", Command: long}) {
		t.Errorf("the long command in flare_update = %+v, want it whole", f)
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
