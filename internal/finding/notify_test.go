package finding

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// repoFinding makes a lodash finding of vuln in one repo, with the tier that
// the facts give and the KEV and severity fields that match them.
func repoFinding(repo, vuln string, facts Facts) Finding {
	c := npmComp("lodash", "4.17.20")
	c.Location = inventory.Location{Path: repo + "/package-lock.json", Repo: repo}
	f := Finding{
		Key:       "vuln|npm|lodash|" + repo + ":package-lock.json|4.17.20|" + vuln,
		Component: c,
		Kind:      KindVuln,
		VulnID:    vuln,
		RecordID:  "GHSA-" + vuln,
		Aliases:   []string{vuln},
		Summary:   "Command injection in lodash",
		Severity:  feed.Severity{Level: facts.Severity},
		Action:    Action{Type: ActionBumpDependency, Title: "Update lodash to 4.17.21"},
		Facts:     facts,
		Tier:      Tier(facts),
	}
	if facts.KEV {
		f.KEV = &feed.KEVInfo{DateAdded: "2026-11-01"}
	}
	return f
}

// factsJSON is the stored form of facts, as a mark or a sent row holds it.
func factsJSON(t *testing.T, f Facts) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func keysOf(fs []Finding) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Key)
	}
	return out
}

func TestMarkHidesUntilMoreUrgent(t *testing.T) {
	high := Facts{Severity: feed.SeverityHigh, Confidence: "certain", Class: ClassTool}
	unknownDoubt := Facts{Severity: feed.SeverityUnknown, Confidence: "not_sure", Class: ClassTool}
	lowDoubt := Facts{Severity: feed.SeverityLow, Confidence: "not_sure", Class: ClassTool}

	tests := []struct {
		name       string
		markFacts  json.RawMessage
		markTier   string
		who        string
		verdict    string
		markKey    string // empty means the key of the finding
		cur        Facts
		wantMarked bool
		wantMark   bool // the finding carries the mark for display
	}{
		{"an owner mark with the same facts keeps the finding marked", factsJSON(t, high), List, edb.WhoOwner, edb.VerdictIrrelevant, "", high, true, true},
		{"a new KEV entry brings the finding back with its mark", factsJSON(t, high), List, edb.WhoOwner, edb.VerdictIrrelevant, "", withKEV(high), false, true},
		{"a rise from unknown to low stays marked, because the finding is hidden", factsJSON(t, unknownDoubt), Hidden, edb.WhoOwner, edb.VerdictIrrelevant, "", lowDoubt, true, true},
		{"mark facts that cannot be read bring the finding back", json.RawMessage(`not json`), List, edb.WhoOwner, edb.VerdictIrrelevant, "", high, false, true},
		{"an agent mark hides the finding like an owner mark", factsJSON(t, high), List, edb.WhoAgent, edb.VerdictIrrelevant, "", high, true, true},
		{"an agent mark lets a new KEV entry bring the finding back", factsJSON(t, high), List, edb.WhoAgent, edb.VerdictIrrelevant, "", withKEV(high), false, true},
		{"a builder review does not move the finding", factsJSON(t, high), List, edb.WhoBuilder, edb.VerdictAccepted, "", high, false, false},
		{"an owner review that is not irrelevant does not move the finding", factsJSON(t, high), List, edb.WhoOwner, edb.VerdictFlareWrong, "", high, false, false},
		{"a mark on another key does not touch the finding", factsJSON(t, high), List, edb.WhoOwner, edb.VerdictIrrelevant, "vuln|npm|other|x|1|CVE-1", high, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := repoFinding("/code/app", "CVE-2021-23337", tc.cur)
			key := tc.markKey
			if key == "" {
				key = f.Key
			}
			m := edb.MarkRecord{Scope: edb.ScopeKey, Value: key, Who: tc.who, Verdict: tc.verdict,
				Reason: "only used in tests", Date: now, Tier: tc.markTier, Facts: tc.markFacts}
			active, marked := ApplyMarks([]Finding{f}, []edb.MarkRecord{m})
			if len(active)+len(marked) != 1 {
				t.Fatalf("active %d and marked %d, want the one finding in one list", len(active), len(marked))
			}
			got := append(active, marked...)[0]
			if (len(marked) == 1) != tc.wantMarked {
				t.Errorf("marked = %v, want %v", len(marked) == 1, tc.wantMarked)
			}
			if (got.Mark != nil) != tc.wantMark {
				t.Fatalf("mark = %+v, want a mark: %v", got.Mark, tc.wantMark)
			}
			if got.Mark != nil && (got.Mark.Who != tc.who || got.Mark.Reason != m.Reason || !got.Mark.Date.Equal(now)) {
				t.Errorf("mark = %+v, want the mark of %s with its reason and date", got.Mark, tc.who)
			}
		})
	}
}

// TestOwnerMarkShowsOverAgentMark checks that a finding that the owner and
// the agent both marked shows the owner's mark. The store gives the marks in
// who order, so the agent's comes first, and the app would otherwise say
// "marked by your agent" on the owner's decision.
func TestOwnerMarkShowsOverAgentMark(t *testing.T) {
	high := Facts{Severity: feed.SeverityHigh, Confidence: "certain", Class: ClassTool}
	f := repoFinding("/code/app", "CVE-2021-23337", high)
	mark := func(who string) edb.MarkRecord {
		return edb.MarkRecord{Scope: edb.ScopeKey, Value: f.Key, Who: who, Verdict: edb.VerdictIrrelevant,
			Reason: who + " says no", Date: now, Tier: List, Facts: factsJSON(t, high)}
	}
	_, marked := ApplyMarks([]Finding{f}, []edb.MarkRecord{mark(edb.WhoAgent), mark(edb.WhoOwner)})
	if len(marked) != 1 || marked[0].Mark == nil || marked[0].Mark.Who != edb.WhoOwner {
		t.Errorf("marked = %+v, want the finding with the owner's mark", marked)
	}
}

func TestPatternMark(t *testing.T) {
	facts := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode}
	app := repoFinding("/code/app", "CVE-2021-23337", facts)
	tools := repoFinding("/code/tools", "CVE-2021-23337", facts)
	other := repoFinding("/code/app", "CVE-2020-8203", facts)
	img := imageFinding(1, "sha256:aaa", Top, feed.SeverityCritical)
	img.Component.Ecosystem = "Debian:12"
	all := []Finding{app, tools, other, img}

	tests := []struct {
		name         string
		scope, value string
		want         []string
	}{
		{"a vuln review covers the finding in every repo", edb.ScopeVuln, "CVE-2021-23337", []string{app.Key, tools.Key}},
		{"a vuln review by another ID of the record covers it too", edb.ScopeVuln, "GHSA-CVE-2021-23337", []string{app.Key, tools.Key}},
		{"a component review covers every vulnerability of the package", edb.ScopeComponent, "npm|lodash", []string{app.Key, tools.Key, other.Key}},
		{"an image review covers the packages of that image only", edb.ScopeImage, "sha256:aaa", []string{img.Key}},
		{"a key review covers one finding", edb.ScopeKey, tools.Key, []string{tools.Key}},
		{"a review of an unknown scope covers nothing", "repo", "/code/app", []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := edb.MarkRecord{Scope: tc.scope, Value: tc.value, Who: edb.WhoBuilder, Verdict: edb.VerdictAccepted}
			got := []string{}
			for _, f := range all {
				if MarkCovers(m, f) {
					got = append(got, f.Key)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("covered = %v, want %v", got, tc.want)
			}
		})
	}

	// An owner mark of the same pattern takes the finding out of both repos.
	m := edb.MarkRecord{Scope: edb.ScopeVuln, Value: "CVE-2021-23337", Who: edb.WhoOwner,
		Verdict: edb.VerdictIrrelevant, Date: now, Tier: Notify, Facts: factsJSON(t, facts)}
	active, marked := ApplyMarks(all, []edb.MarkRecord{m})
	if got := keysOf(marked); !slices.Equal(got, []string{app.Key, tools.Key}) {
		t.Errorf("marked = %v, want the finding in both repos", got)
	}
	if got := keysOf(active); !slices.Equal(got, []string{other.Key, img.Key}) {
		t.Errorf("active = %v, want the other findings", got)
	}
}

func TestComponentMarkCoversAnEngineFindingOnlyThroughItsHostApp(t *testing.T) {
	app := func(name, host, vuln string) Finding {
		c := inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: name, Version: "1",
			Location: inventory.Location{Path: "/Applications/" + name + ".app"}}
		if host != "" {
			c.App = &inventory.AppInfo{HostProduct: host}
			c.Location.Path = "/Applications/" + host + ".app"
		}
		return Finding{Key: "vuln|" + name + "|" + host + "|" + vuln, Component: c, Kind: KindVuln, VulnID: vuln}
	}
	chrome := app("chrome", "", "CVE-1")
	arcEngine := app("chrome", "arc", "CVE-1")
	arc := app("arc", "", "CVE-2")
	firefox := app("firefox", "", "CVE-3")
	zenEngine := app("firefox", "zen", "CVE-3")
	all := []Finding{chrome, arcEngine, arc, firefox, zenEngine}

	tests := []struct {
		name  string
		value string
		want  []string
	}{
		{"a chrome mark covers Chrome only, not the engine of Arc", feed.EcoMacApp + "|chrome", []string{chrome.Key}},
		{"a firefox mark covers Firefox only, not the engine of Zen", feed.EcoMacApp + "|firefox", []string{firefox.Key}},
		{"an arc mark covers Arc and its engine", feed.EcoMacApp + "|arc", []string{arcEngine.Key, arc.Key}},
		{"a zen mark covers the engine of Zen", feed.EcoMacApp + "|zen", []string{zenEngine.Key}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := edb.MarkRecord{Scope: edb.ScopeComponent, Value: tc.value, Who: edb.WhoOwner, Verdict: edb.VerdictIrrelevant}
			got := []string{}
			for _, f := range all {
				if MarkCovers(m, f) {
					got = append(got, f.Key)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("covered = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNotifyOnceAndEscalate(t *testing.T) {
	critical := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode}
	scan := func(facts Facts) []Finding {
		return []Finding{
			repoFinding("/code/app", "CVE-2021-23337", facts),
			repoFinding("/code/tools", "CVE-2021-23337", facts),
		}
	}
	sent := map[string]Sent{}
	run := func(fs []Finding) []Notification {
		notes, rec := Notifications(fs, sent, now)
		maps.Copy(sent, rec)
		return notes
	}

	first := run(scan(critical))
	if len(first) != 1 {
		t.Fatalf("first scan sent %d notifications, want one for the CVE in two repos", len(first))
	}
	n := first[0]
	wantKeys := keysOf(scan(critical))
	if n.VulnID != "CVE-2021-23337" || !slices.Equal(n.FindingKeys, wantKeys) {
		t.Errorf("notification = %+v, want CVE-2021-23337 with keys %v", n, wantKeys)
	}
	if n.Title != "Command injection in lodash" || n.Severity != feed.SeverityCritical || n.KEV || n.Action != "Update lodash to 4.17.21" {
		t.Errorf("notification = %+v, want the summary, severity, KEV and action of the finding", n)
	}

	if again := run(scan(critical)); len(again) != 0 {
		t.Errorf("second scan sent %+v, want nothing", again)
	}

	kev := run(scan(withKEV(critical)))
	if len(kev) != 1 || !kev[0].KEV || !slices.Equal(kev[0].FindingKeys, wantKeys) {
		t.Errorf("scan after the KEV change sent %+v, want one KEV notification for both repos", kev)
	}
}

func TestNotificationsSendOnlyNotifyTierFindings(t *testing.T) {
	critical := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode}
	highKEV := Facts{Severity: feed.SeverityHigh, Confidence: "certain", Class: ClassTool, KEV: true}
	criticalTool := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassTool}
	medium := Facts{Severity: feed.SeverityMedium, Confidence: "certain", Class: ClassTool}

	tests := []struct {
		name string
		sent *Sent // nil means never sent
		cur  Facts
		want bool
	}{
		{"a notify finding that was never sent is sent", nil, critical, true},
		{"a top finding is never sent", nil, criticalTool, false},
		{"a list finding that becomes exposed is not sent", nil, withExposed(medium), false},
		{"a sent finding that is more urgent but no longer notify is not sent", &Sent{VulnID: "CVE-2021-23337", Tier: Notify, Facts: highKEV}, criticalTool, false},
		{"a sent finding whose only change is a new exposure is sent again", &Sent{VulnID: "CVE-2021-23337", Tier: Notify, Facts: highKEV}, withExposed(highKEV), true},
		{"a sent finding with no change is not sent", &Sent{VulnID: "CVE-2021-23337", Tier: Notify, Facts: critical}, critical, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := repoFinding("/code/app", "CVE-2021-23337", tc.cur)
			sent := map[string]Sent{}
			if tc.sent != nil {
				sent[f.Key] = *tc.sent
			}
			notes, rec := Notifications([]Finding{f}, sent, now)
			if got := len(notes) == 1; got != tc.want {
				t.Fatalf("sent = %v (%+v), want %v", got, notes, tc.want)
			}
			if _, ok := rec[f.Key]; ok != tc.want {
				t.Errorf("recorded as sent = %v, want %v", ok, tc.want)
			}
			if tc.want && (rec[f.Key].VulnID != f.VulnID || rec[f.Key].Tier != Notify || rec[f.Key].Facts != tc.cur) {
				t.Errorf("recorded %+v, want the vulnerability ID and the current tier and facts", rec[f.Key])
			}
		})
	}
}

func TestNotificationTakesTheMostUrgentFinding(t *testing.T) {
	critical := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode}
	plain := repoFinding("/code/app", "CVE-2021-23337", critical)
	urgent := repoFinding("/code/tools", "CVE-2021-23337", withKEV(critical))
	urgent.Summary = ""
	urgent.Action.Title = "Update lodash in tools"

	notes, _ := Notifications([]Finding{plain, urgent}, map[string]Sent{}, now)
	if len(notes) != 1 {
		t.Fatalf("notifications = %+v, want one for the CVE", notes)
	}
	n := notes[0]
	// The KEV finding is the most urgent; it has no summary, so the title
	// names the CVE and the component.
	if n.Title != "CVE-2021-23337 in lodash" || !n.KEV || n.Action != "Update lodash in tools" {
		t.Errorf("notification = %+v, want the title, KEV and action of the KEV finding", n)
	}
}

// TestNotifyOncePerVulnID checks ruling R28: a notification is per primary
// ID, so a finding with a new key for a CVE that was already notified stays
// quiet unless it is more urgent than what was sent for that CVE.
func TestNotifyOncePerVulnID(t *testing.T) {
	const cve = "CVE-2021-23337"
	critical := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode}
	app := repoFinding("/code/app", cve, critical)
	bumped := app
	bumped.Key = "vuln|npm|lodash|/code/app:package-lock.json|4.17.20-patch|" + cve
	exposedImage := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassImage, Exposed: true}
	image := func(digest string) Finding {
		f := imageFinding(1, digest, Notify, feed.SeverityCritical)
		f.VulnID, f.Facts, f.Tier = cve, exposedImage, Tier(exposedImage)
		return f
	}
	sentFor := func(fs ...Finding) map[string]Sent {
		m := map[string]Sent{}
		for _, f := range fs {
			m[f.Key] = Sent{VulnID: f.VulnID, Tier: f.Tier, Facts: f.Facts}
		}
		return m
	}

	tests := []struct {
		name     string
		sent     map[string]Sent
		cur      []Finding
		wantKeys []string // the keys of the one notification; nil means none
	}{
		{"a version bump that is still affected does not notify again", sentFor(app), []Finding{bumped}, nil},
		{"a rebuilt image with a new digest does not notify again", sentFor(image("sha256:aaa")), []Finding{image("sha256:bbb")}, nil},
		{"a repo first read in a later scan does not notify again", sentFor(app), []Finding{app, repoFinding("/code/tools", cve, critical)}, nil},
		{"a CVE told once as KEV and once as exposed is not news when it is both",
			map[string]Sent{"k1": {VulnID: cve, Tier: Notify, Facts: withKEV(critical)}, "k2": {VulnID: cve, Tier: Notify, Facts: exposedImage}},
			[]Finding{func() Finding {
				f := image("sha256:ccc")
				f.Facts = withKEV(exposedImage)
				f.KEV = &feed.KEVInfo{}
				return f
			}()}, nil},
		{"a new KEV entry notifies once for the CVE", sentFor(app), []Finding{repoFinding("/code/app", cve, withKEV(critical)), repoFinding("/code/tools", cve, withKEV(critical))},
			[]string{"vuln|npm|lodash|/code/app:package-lock.json|4.17.20|" + cve, "vuln|npm|lodash|/code/tools:package-lock.json|4.17.20|" + cve}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			notes, rec := Notifications(tc.cur, tc.sent, now)
			if tc.wantKeys == nil {
				if len(notes) != 0 || len(rec) != 0 {
					t.Errorf("sent %+v and recorded %v, want nothing", notes, rec)
				}
				return
			}
			if len(notes) != 1 || !slices.Equal(notes[0].FindingKeys, tc.wantKeys) {
				t.Errorf("notifications = %+v, want one with keys %v", notes, tc.wantKeys)
			}
		})
	}
}

// appVuln is a vulnerability of an exposed app, with the fix version and
// severity given. It is at tier notify when it is critical or KEV. Chrome and
// Firefox updates fix many records at once, so the tests make many of them.
func appVuln(app, vuln, fix, level string, kev bool) Finding {
	facts := Facts{Severity: level, KEV: kev, Exposed: true, Confidence: "certain", Class: ClassTool}
	f := Finding{
		Key: "vuln|Flare:macapp|" + app + "|/Applications/" + app + ".app|120.0|" + vuln,
		Component: inventory.Component{
			Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: app, Version: "120.0",
			Location: inventory.Location{Path: "/Applications/" + app + ".app"},
		},
		Kind:     KindVuln,
		VulnID:   vuln,
		Summary:  "A flaw in " + app,
		Severity: feed.Severity{Level: level},
		Fix:      match.Fix{Version: fix},
		Action:   Action{Type: ActionUpdateApp, Title: "Update " + app + " to " + fix},
		Facts:    facts,
		Tier:     Tier(facts),
	}
	if fix == "" {
		f.Action = Action{Type: ActionRemoveOrMitigate, Title: "No fix exists: remove " + app}
	}
	if kev {
		f.KEV = &feed.KEVInfo{DateAdded: "2026-11-01"}
	}
	return f
}

func TestFindingsOfOneAppUpdateGiveOneNotification(t *testing.T) {
	var fs []Finding
	for i := range 61 {
		fix := "121.0.6167.85"
		if i == 7 {
			// The highest fix is neither first nor last, and 121.0.6167.140
			// is above 121.0.6167.85 only by number.
			fix = "121.0.6167.140"
		}
		level, kev := feed.SeverityHigh, true
		if i < 3 {
			level, kev = feed.SeverityCritical, false
		}
		fs = append(fs, appVuln("Chrome", fmt.Sprintf("CVE-2026-%04d", i), fix, level, kev))
	}
	got, rec := Notifications(fs, nil, now)
	if len(got) != 1 {
		t.Fatalf("want one notification, got %d", len(got))
	}
	n := got[0]
	if n.VulnID != "app|Flare:macapp|Chrome|/Applications/Chrome.app" {
		t.Errorf("the notification must carry the group ID, got %q", n.VulnID)
	}
	if n.Title != "Chrome: 61 vulnerabilities, 3 critical, KEV" {
		t.Errorf("title wrong: %q", n.Title)
	}
	if n.Severity != feed.SeverityCritical || !n.KEV || len(n.FindingKeys) != 61 {
		t.Errorf("group facts wrong: %+v", n)
	}
	if n.Action != "Update Chrome to 121.0.6167.140" {
		t.Errorf("the action must be the one of the highest fix, got %q", n.Action)
	}
	for _, s := range rec {
		if s.VulnID != n.VulnID {
			t.Errorf("sent state must be kept under the group ID, got %q", s.VulnID)
		}
	}
	if len(rec) != 61 {
		t.Errorf("every member must be recorded as sent, got %d", len(rec))
	}
}

func TestAMemberWithNoFixNeverGivesTheActionOfAnAppGroup(t *testing.T) {
	fs := []Finding{
		appVuln("Chrome", "CVE-2026-0001", "", feed.SeverityCritical, true),
		appVuln("Chrome", "CVE-2026-0002", "121.0", feed.SeverityCritical, false),
	}
	got, _ := Notifications(fs, nil, now)
	if len(got) != 1 || got[0].Action != "Update Chrome to 121.0" {
		t.Errorf("a member with a fix must give the action: %+v", got)
	}
}

func TestTwoAppsGiveTwoNotifications(t *testing.T) {
	fs := []Finding{
		appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityHigh, true),
		appVuln("Firefox", "CVE-2026-0001", "122.0", feed.SeverityHigh, true),
	}
	got, _ := Notifications(fs, nil, now)
	if len(got) != 2 || got[0].VulnID == got[1].VulnID {
		t.Fatalf("one CVE in two apps is two updates: %+v", got)
	}
}

func TestAppGroupNotifiesAgainOnlyWhenItBecomesMoreUrgent(t *testing.T) {
	first := []Finding{
		appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityCritical, false),
		appVuln("Chrome", "CVE-2026-0002", "121.0", feed.SeverityCritical, false),
	}
	_, sent := Notifications(first, nil, now)

	critical := append(slices.Clone(first), appVuln("Chrome", "CVE-2026-0003", "121.0", feed.SeverityCritical, false))
	if got, _ := Notifications(critical, sent, now); len(got) != 0 {
		t.Errorf("a new critical member that is not KEV is not more urgent: %+v", got)
	}

	exploited := append(slices.Clone(critical), appVuln("Chrome", "CVE-2026-0004", "121.0", feed.SeverityHigh, true))
	got, _ := Notifications(exploited, sent, now)
	if len(got) != 1 || !got[0].KEV || len(got[0].FindingKeys) != 4 {
		t.Errorf("a new KEV member must notify the group again, with every member: %+v", got)
	}
}

func TestCodeFindingsStayOneNotificationPerVulnerability(t *testing.T) {
	facts := Facts{Severity: feed.SeverityHigh, KEV: true, Confidence: "certain", Class: ClassCode}
	fs := []Finding{
		repoFinding("/code/a", "CVE-2026-0001", facts),
		repoFinding("/code/a", "CVE-2026-0002", facts),
	}
	got, _ := Notifications(fs, nil, now)
	if len(got) != 2 || got[0].VulnID != "CVE-2026-0001" || got[1].VulnID != "CVE-2026-0002" {
		t.Errorf("code findings keep one notification per vulnerability: %+v", got)
	}
}

func TestAMaliciousExtensionIsNeverHiddenInAnAppGroup(t *testing.T) {
	f := appVuln("Chrome", "MAL-2026-1", "", feed.SeverityHigh, false)
	f.Kind = KindMalicious
	f.Facts.Malicious = true
	f.Tier = Tier(f.Facts)
	got, _ := Notifications([]Finding{f}, nil, now)
	if len(got) != 1 || got[0].VulnID != "MAL-2026-1" {
		t.Errorf("a malicious package keeps its own notification: %+v", got)
	}
}

func TestAnEndOfLifeFindingOfAToolKeepsItsOwnNotificationID(t *testing.T) {
	f := appVuln("node", "unused", "", feed.SeverityHigh, false)
	f.Kind = KindEOL
	f.VulnID = EOLID("node", "18")
	if got := NotifyID(f); got != f.VulnID {
		t.Errorf("an end-of-life finding has no update to group under, got %q", got)
	}
}

// folderTool is a tool whose location folder holds its version.
func folderTool(kind inventory.Kind, name, version, path string) Finding {
	f := appVuln(name, "CVE-2026-0001", "9.0", feed.SeverityCritical, false)
	f.Component.Kind = kind
	f.Component.Version = version
	f.Component.Location.Path = path
	return f
}

func TestAFormulaThatIsStillBehindKeepsItsGroupQuiet(t *testing.T) {
	_, sent := Notifications([]Finding{folderTool(inventory.KindFormula, "foo", "1.0", "/opt/homebrew/Cellar/foo/1.0")}, nil, now)
	later := folderTool(inventory.KindFormula, "foo", "1.1", "/opt/homebrew/Cellar/foo/1.1")
	later.Key += "|later"
	if got, _ := Notifications([]Finding{later}, sent, now); len(got) != 0 {
		t.Errorf("same app, same urgency, new version folder: %+v", got)
	}
}

func TestAMappedFormulaWithARevisionFolderKeepsItsGroupQuiet(t *testing.T) {
	// Resolve gives a mapped formula the version without the Homebrew
	// revision, while the folder keeps it (3.6.4_1).
	first := folderTool(inventory.KindFormula, "openssl", "3.6.4", "/opt/homebrew/Cellar/openssl@3/3.6.4_1")
	if got, want := NotifyID(first), "app|Flare:macapp|openssl|/opt/homebrew/Cellar/openssl@3"; got != want {
		t.Fatalf("group ID = %q, want %q", got, want)
	}
	_, sent := Notifications([]Finding{first}, nil, now)
	later := folderTool(inventory.KindFormula, "openssl", "3.6.5", "/opt/homebrew/Cellar/openssl@3/3.6.5_1")
	later.Key += "|later"
	if got, _ := Notifications([]Finding{later}, sent, now); len(got) != 0 {
		t.Errorf("same formula, same urgency, new version folder: %+v", got)
	}
}

func TestARuntimeFolderWithAVPrefixKeepsItsGroupQuiet(t *testing.T) {
	_, sent := Notifications([]Finding{folderTool(inventory.KindRuntime, "node", "20.1.0", "/Users/a/.nvm/versions/node/v20.1.0")}, nil, now)
	later := folderTool(inventory.KindRuntime, "node", "20.2.0", "/Users/a/.nvm/versions/node/v20.2.0")
	later.Key += "|later"
	if got, _ := Notifications([]Finding{later}, sent, now); len(got) != 0 {
		t.Errorf("same runtime, same urgency, new version folder: %+v", got)
	}
}

func TestARuntimeGroupKeepsTheReleaseLine(t *testing.T) {
	tool := func(kind inventory.Kind, eco, name, version, path string) Finding {
		f := folderTool(kind, name, version, path)
		f.Component.Ecosystem = eco
		return f
	}
	node := func(v string) Finding {
		return tool(inventory.KindRuntime, feed.EcoRuntime, "node", v, "/Users/a/.nvm/versions/node/v"+v)
	}
	python := func(v string) Finding {
		return tool(inventory.KindRuntime, feed.EcoRuntime, "python", v, "/Users/a/.pyenv/versions/"+v)
	}
	golang := func(v string) Finding {
		return tool(inventory.KindRuntime, "Go", "stdlib", v, "/Users/a/.asdf/installs/golang/"+v)
	}
	formula := func(v string) Finding {
		return tool(inventory.KindFormula, "Homebrew", "foo", v, "/opt/homebrew/Cellar/foo/"+v)
	}
	tests := []struct {
		name      string
		a, b      Finding
		sameGroup bool
	}{
		{"node 18 and node 22 under nvm are two lines", node("18.20.0"), node("22.11.0"), false},
		{"an update inside node 22 stays in its group", node("22.11.0"), node("22.12.0"), true},
		{"python 3.12 and 3.13 under pyenv are two lines", python("3.12.1"), python("3.13.0"), false},
		{"an update inside python 3.12 stays in its group", python("3.12.1"), python("3.12.4"), true},
		{"go 1.24 and 1.25 under asdf are two lines", golang("1.24.3"), golang("1.25.0"), false},
		{"a formula keeps one group across majors", formula("1.0"), formula("2.0"), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.b
			b.Key += "|b"
			got, _ := Notifications([]Finding{tc.a, b}, nil, now)
			if want := map[bool]int{true: 1, false: 2}[tc.sameGroup]; len(got) != want {
				t.Errorf("got %d notifications, want %d: %q, %q", len(got), want, NotifyID(tc.a), NotifyID(b))
			}
		})
	}
}

func TestTheTitleAndTheFieldsOfAnAppGroupAgree(t *testing.T) {
	a := appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityCritical, false)
	b := appVuln("Chrome", "CVE-2026-0002", "121.0", feed.SeverityHigh, true)
	// A second finding of the same vulnerability is not a second vulnerability.
	dup := a
	dup.Key += "|again"
	got, _ := Notifications([]Finding{a, b, dup}, nil, now)
	if len(got) != 1 {
		t.Fatalf("want one notification, got %+v", got)
	}
	n := got[0]
	if n.Title != "Chrome: 2 vulnerabilities, 1 critical, KEV" || n.Severity != feed.SeverityCritical || !n.KEV {
		t.Errorf("title and fields disagree: %+v", n)
	}
}

func TestEngineFindingJoinsTheUpdateOfTheHostApp(t *testing.T) {
	engine := inventory.Component{
		Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "chrome", Version: "154.0.8037.98",
		Location: inventory.Location{Path: "/Applications/Arc.app"},
		App:      &inventory.AppInfo{HostProduct: "arc"},
	}
	for _, tc := range []struct {
		fixed    []string
		wantType string
	}{
		{[]string{"155.0.1"}, ActionUpdateApp},
		// With no fix, saying that an update fixes it would be false.
		{nil, ActionRemoveOrMitigate},
	} {
		m := match.Match{
			Component: engine, Record: feed.Record{ID: "CVE-2026-9", Kind: feed.KindVuln},
			Affected: feed.Affected{Action: feed.Action{Type: ActionUpdateApp, FixedVersions: tc.fixed}},
			Version:  engine.Version, Confidence: match.NotSure, Reasons: []string{match.ReasonBrowserEngine},
		}
		f := Build([]match.Match{m}, nil, now)[0]
		if f.Action.Type != tc.wantType {
			t.Errorf("fixed %v: action type = %q, want %q", tc.fixed, f.Action.Type, tc.wantType)
		}
		if tc.fixed != nil && f.Action.Title != "Update arc" {
			t.Errorf("fixed %v: title = %q, want \"Update arc\" (no engine version, no \"chrome\")", tc.fixed, f.Action.Title)
		}
		if tc.fixed == nil && f.Action.Title != "No fix exists: remove arc or limit its use" {
			t.Errorf("no fix: title = %q, want it to name arc, not chrome", f.Action.Title)
		}
		// The same group as the findings of Arc itself, not a second group
		// for "chrome" at the Arc path.
		own := appVuln("arc", "CVE-2026-1", "1.168", feed.SeverityHigh, false)
		own.Component.Location.Path = "/Applications/Arc.app"
		if got, want := NotifyID(f), NotifyID(own); got != want {
			t.Errorf("group = %q, want the group of Arc itself %q", got, want)
		}
	}
}

// arcEngine is a finding of the Chromium engine that Arc ships (ruling R60):
// not sure, with the reasons given, exposed like Arc, and with the tier that
// its facts give.
func arcEngine(vuln, fix, level string, kev bool, reasons ...string) Finding {
	facts := Facts{Severity: level, KEV: kev, Exposed: true, Confidence: "not_sure", Class: ClassTool}
	f := Finding{
		Key: "vuln|Flare:macapp|chrome|/Applications/Arc.app|154.0.8037.98|" + vuln,
		Component: inventory.Component{
			Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "chrome", Version: "154.0.8037.98",
			Location: inventory.Location{Path: "/Applications/Arc.app"},
			App:      &inventory.AppInfo{HostProduct: "arc"},
		},
		Kind:       KindVuln,
		VulnID:     vuln,
		Severity:   feed.Severity{Level: level},
		Confidence: "not_sure",
		Reasons:    reasons,
		Fix:        match.Fix{Version: fix},
		Action:     Action{Type: ActionUpdateApp, Title: "Update arc"},
		Facts:      facts,
		Tier:       Tier(facts),
	}
	if kev {
		f.KEV = &feed.KEVInfo{DateAdded: "2026-11-01"}
	}
	return f
}

// arcOwn is a certain finding of Arc itself, in the same group as its engine.
func arcOwn(vuln, level string, kev bool) Finding {
	f := appVuln("arc", vuln, "1.170", level, kev)
	f.Component.Location.Path = "/Applications/Arc.app"
	return f
}

// TestEngineOfAHostBrowserNotifiesWhenItIsBehind checks ruling R66: the
// engine group of a host browser notifies once, marked not sure, when a
// finding with the only reason browser_engine would notify if it were
// certain. Any other doubt, or a tier below notify, stays quiet.
func TestEngineOfAHostBrowserNotifiesWhenItIsBehind(t *testing.T) {
	be := match.ReasonBrowserEngine
	critical := arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, false, be)
	high := arcEngine("CVE-2026-0002", "155.0.7700.1", feed.SeverityHigh, false, be)
	formula := folderTool(inventory.KindFormula, "openssl", "3.6.4", "/opt/homebrew/Cellar/openssl@3/3.6.4_1")
	formula.Confidence, formula.Reasons = "not_sure", []string{match.ReasonHomebrewVsUpstream}
	formula.Facts.Confidence = "not_sure"
	formula.Tier = Tier(formula.Facts)
	unexposed := critical
	unexposed.Facts.Exposed, unexposed.Exposed = false, false
	unexposed.Tier = Tier(unexposed.Facts)
	own := arcOwn("CVE-2026-0100", feed.SeverityCritical, false)
	noFix := critical
	noFix.Fix = match.Fix{}
	noFix.Action = Action{Type: ActionRemoveOrMitigate, Title: "No fix exists: remove arc or limit its use"}

	tests := []struct {
		name        string
		fs          []Finding
		wantTitle   string // empty means no notification
		wantNotSure bool
	}{
		{"an exposed critical engine finding notifies the group, not sure",
			[]Finding{critical, high},
			"arc: Chromium 154.0.8037.98 is behind Chrome 155.0.7800.10, 2 vulnerabilities, 1 critical, not sure", true},
		{"an engine group with no fix names the engine without a fix",
			[]Finding{noFix},
			"arc: Chromium 154.0.8037.98, 1 vulnerability, 1 critical, not sure", true},
		{"a second reason means the engine is not known to be behind",
			[]Finding{arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, false, "no_version_range", be), high}, "", false},
		{"a not sure finding that is not an engine never notifies", []Finding{formula}, "", false},
		{"an engine finding that would be top if certain does not notify", []Finding{unexposed, high}, "", false},
		{"a hidden engine finding never makes a notification, even with KEV",
			[]Finding{arcEngine("CVE-2026-0003", "155.0.7800.10", feed.SeverityMedium, true, be)}, "", false},
		{"Arc's own certain finding keeps the app title",
			[]Finding{own, critical, high}, "arc: 3 vulnerabilities, 2 critical", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, rec := Notifications(tc.fs, nil, now)
			if tc.wantTitle == "" {
				if len(got) != 0 || len(rec) != 0 {
					t.Errorf("sent %+v and recorded %v, want nothing", got, rec)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("notifications = %+v, want one for the group", got)
			}
			n := got[0]
			if n.VulnID != "app|Flare:macapp|arc|/Applications/Arc.app" || n.Title != tc.wantTitle || n.NotSure != tc.wantNotSure {
				t.Errorf("notification = %+v, want the Arc group, title %q and not_sure %v", n, tc.wantTitle, tc.wantNotSure)
			}
			// The action names the host the person updates or removes, never
			// the "chrome" engine, which is not an app on the Mac.
			if !strings.Contains(n.Action, "arc") || strings.Contains(n.Action, "chrome") || n.Severity != feed.SeverityCritical {
				t.Errorf("notification = %+v, want an action on arc and severity critical", n)
			}
			if want := keysOf(tc.fs); !slices.Equal(n.FindingKeys, slices.Sorted(slices.Values(want))) {
				t.Errorf("keys = %v, want every member %v", n.FindingKeys, want)
			}
			for key, s := range rec {
				f := tc.fs[slices.Index(keysOf(tc.fs), key)]
				if s.VulnID != n.VulnID || s.Tier != f.Tier || s.Facts != f.Facts {
					t.Errorf("recorded %+v for %s, want the group ID and the finding's real tier and facts", s, key)
				}
			}
		})
	}
}

// TestEngineNotificationFollowsTheNotifyOnceRule checks the later scans of
// ruling R66: the sent rows hold the real tier top, so the same state stays
// quiet, while a KEV entry or Arc's own certain notify finding is more
// urgent and notifies again.
func TestEngineNotificationFollowsTheNotifyOnceRule(t *testing.T) {
	be := match.ReasonBrowserEngine
	first := []Finding{
		arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, false, be),
		arcEngine("CVE-2026-0002", "155.0.7700.1", feed.SeverityHigh, false, be),
	}
	notes, sent := Notifications(first, nil, now)
	if len(notes) != 1 || len(sent) != 1 {
		t.Fatalf("first scan sent %+v and recorded %v, want one notification for the critical finding", notes, sent)
	}

	if got, _ := Notifications(first, sent, now); len(got) != 0 {
		t.Errorf("the same findings again sent %+v, want nothing", got)
	}

	kev := slices.Clone(first)
	kev[0] = arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, true, be)
	got, _ := Notifications(kev, sent, now)
	if len(got) != 1 || !got[0].KEV || !got[0].NotSure {
		t.Errorf("a new KEV entry sent %+v, want one KEV notification, not sure", got)
	}

	own := append(slices.Clone(first), arcOwn("CVE-2026-0100", feed.SeverityCritical, false))
	got, _ = Notifications(own, sent, now)
	if len(got) != 1 || got[0].NotSure || got[0].Title != "arc: 3 vulnerabilities, 2 critical" {
		t.Errorf("Arc's own notify finding sent %+v, want one sure notification with the app title", got)
	}
}

// TestEngineReminderWhenTheEngineLooksStuck checks ruling R67: a told engine
// group of a host browser is reminded when its installed engine version is
// 30 days old, the last notification is 30 days old and a due engine finding
// came after it; never only because time went by, a member was already in a
// notification, or the group is not an engine.
func TestEngineReminderWhenTheEngineLooksStuck(t *testing.T) {
	be := match.ReasonBrowserEngine
	t0 := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return t0.Add(time.Duration(d) * 24 * time.Hour) }
	// engine is an Arc engine finding first seen on day d.
	engine := func(vuln, fix, level string, kev bool, d int) Finding {
		f := arcEngine(vuln, fix, level, kev, be)
		f.FirstSeen = day(d)
		return f
	}
	// on155 is a finding of the engine after Arc moved it to a Chromium that
	// is still behind: the key holds the new version, first seen on day d.
	on155 := func(f Finding, d int) Finding {
		f.Component.Version = "155.0.7000.1"
		f.Key = strings.Replace(f.Key, "154.0.8037.98", "155.0.7000.1", 1)
		f.FirstSeen = day(d)
		return f
	}
	withFix := func(f Finding, fix string) Finding {
		f.Fix = match.Fix{Version: fix}
		return f
	}
	critical := engine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, false, 0)
	high := engine("CVE-2026-0002", "155.0.7700.1", feed.SeverityHigh, false, 0)
	_, first := Notifications([]Finding{critical, high}, nil, t0)
	if len(first) != 1 || !first[critical.Key].Date.Equal(t0) {
		t.Fatalf("first scan recorded %v, want the critical finding at t0", first)
	}
	new31 := engine("CVE-2026-0003", "157.0.8103.38", feed.SeverityCritical, false, 31)

	// A member first seen on day 10 is in the KEV notification of day 20,
	// which records only the KEV finding.
	member := engine("CVE-2026-0004", "155.0.7800.10", feed.SeverityCritical, false, 10)
	kev20 := engine("CVE-2026-0005", "155.0.7800.10", feed.SeverityHigh, true, 20)
	afterKEV := maps.Clone(first)
	notes, rec := Notifications([]Finding{critical, high, member, kev20}, first, day(20))
	if len(notes) != 1 || !slices.Contains(notes[0].FindingKeys, member.Key) || len(rec) != 1 {
		t.Fatalf("day 20 sent %+v and recorded %v, want a KEV notification with the member and one row", notes, rec)
	}
	maps.Copy(afterKEV, rec)

	formula := func(vuln string) Finding {
		f := folderTool(inventory.KindFormula, "openssl", "3.6.4", "/opt/homebrew/Cellar/openssl@3/3.6.4_1")
		f.VulnID, f.Key = vuln, f.Key+"|"+vuln
		return f
	}
	_, formulaSent := Notifications([]Finding{formula("CVE-2026-0010")}, nil, t0)

	tests := []struct {
		name      string
		sent      map[string]Sent
		fs        []Finding
		at        time.Time
		wantTitle string // empty means no notification
		wantRec   []string
	}{
		{"an unchanged engine with a new finding after 31 days gives a reminder", first,
			[]Finding{critical, high, new31}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, 3 majors behind Chrome 157.0.8103.38, 3 vulnerabilities, 2 critical, not sure",
			[]string{new31.Key}},
		{"29 days give nothing", first,
			[]Finding{critical, high, engine("CVE-2026-0003", "157.0.8103.38", feed.SeverityCritical, false, 29)}, day(29), "", nil},
		{"an engine moved to 155 on day 5 and still behind is reminded on day 40", first,
			[]Finding{on155(critical, 5), on155(high, 5), on155(new31, 40)}, day(40),
			"arc: Chromium 155.0.7000.1 has not changed in 35 days, 2 majors behind Chrome 157.0.8103.38, 3 vulnerabilities, 2 critical, not sure",
			// The critical finding has a new key on 155, first seen after the
			// notification, so it is new by the rule too.
			slices.Sorted(slices.Values([]string{on155(critical, 5).Key, on155(new31, 40).Key}))},
		{"an engine moved to 155 on day 5 is too young on day 30", first,
			[]Finding{on155(critical, 5), on155(high, 5), on155(new31, 30)}, day(30), "", nil},
		{"a member that was in a KEV notification is not new", afterKEV,
			[]Finding{critical, high, member, kev20}, day(50), "", nil},
		{"sent findings that left the list do not silence a reminder", first,
			[]Finding{high, new31}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, 3 majors behind Chrome 157.0.8103.38, 2 vulnerabilities, 1 critical, not sure",
			[]string{new31.Key}},
		{"one major behind is singular", first,
			[]Finding{critical, high, withFix(new31, "155.0.7800.20")}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, 1 major behind Chrome 155.0.7800.20, 3 vulnerabilities, 2 critical, not sure",
			[]string{new31.Key}},
		{"a fix in the same major says only behind", first,
			[]Finding{withFix(critical, "154.0.8037.100"), withFix(high, "154.0.8037.100"), withFix(new31, "154.0.8037.120")}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, behind Chrome 154.0.8037.120, 3 vulnerabilities, 2 critical, not sure",
			[]string{new31.Key}},
		{"no engine fix leaves the behind part out", first,
			[]Finding{withFix(critical, ""), withFix(high, ""), withFix(new31, "")}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, 3 vulnerabilities, 2 critical, not sure",
			[]string{new31.Key}},
		{"no new due engine finding gives nothing", first, []Finding{critical, high}, day(31), "", nil},
		{"a formula group never gets a reminder", formulaSent, []Finding{formula("CVE-2026-0010"), formula("CVE-2026-0011")}, day(31), "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, rec := Notifications(tc.fs, tc.sent, tc.at)
			if tc.wantTitle == "" {
				if len(got) != 0 || len(rec) != 0 {
					t.Errorf("sent %+v and recorded %v, want nothing", got, rec)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("notifications = %+v, want one reminder", got)
			}
			n := got[0]
			if !n.Reminder || !n.NotSure || n.Title != tc.wantTitle {
				t.Errorf("notification = %+v, want a not sure reminder titled %q", n, tc.wantTitle)
			}
			if n.Action != "Update or relaunch arc. If arc is up to date, the delay comes from arc." {
				t.Errorf("action = %q, want the reminder action", n.Action)
			}
			if want := keysOf(tc.fs); !slices.Equal(n.FindingKeys, slices.Sorted(slices.Values(want))) {
				t.Errorf("keys = %v, want every member %v", n.FindingKeys, want)
			}
			if got := slices.Sorted(maps.Keys(rec)); !slices.Equal(got, tc.wantRec) {
				t.Errorf("recorded %v, want %v", got, tc.wantRec)
			}
			for key, r := range rec {
				if !r.Date.Equal(tc.at) || r.Tier != Top {
					t.Errorf("recorded %+v for %s, want tier top dated now", r, key)
				}
			}
		})
	}

	t.Run("a reminder waits 30 days again and needs another new finding", func(t *testing.T) {
		sent := maps.Clone(first)
		_, rec := Notifications([]Finding{critical, high, new31}, sent, day(31))
		maps.Copy(sent, rec)
		another := engine("CVE-2026-0006", "157.0.8103.38", feed.SeverityCritical, false, 32)
		if got, _ := Notifications([]Finding{critical, high, new31, another}, sent, day(32)); len(got) != 0 {
			t.Errorf("day 32 sent %+v, want nothing", got)
		}
		got, _ := Notifications([]Finding{critical, high, new31, another}, sent, day(62))
		if len(got) != 1 || !got[0].Reminder || !strings.Contains(got[0].Title, "has not changed in 62 days") {
			t.Errorf("day 62 sent %+v, want one reminder that counts from the first sight of the engine", got)
		}
	})

	t.Run("a new KEV engine finding notifies on the normal path", func(t *testing.T) {
		// At day 31 a reminder would be due too; the normal path wins.
		for _, d := range []int{10, 31} {
			kev := engine("CVE-2026-0007", "157.0.8103.38", feed.SeverityHigh, true, d)
			got, _ := Notifications([]Finding{critical, high, kev}, first, day(d))
			if len(got) != 1 || got[0].Reminder || !got[0].KEV {
				t.Errorf("day %d sent %+v, want one KEV notification that is not a reminder", d, got)
			}
		}
	})
}

func TestTheMergedSentRowsKeepTheVendorNote(t *testing.T) {
	merged := sentByVuln(map[string]Sent{
		"a": {VulnID: "CVE-1", Facts: Facts{VendorExploited: true, NoFix: true}},
		"b": {VulnID: "CVE-1", Facts: Facts{NoFix: false}},
	})
	if !merged["CVE-1"].Facts.VendorExploited {
		t.Error("the vendor note was lost in the merge")
	}
	if merged["CVE-1"].Facts.NoFix {
		t.Error("NoFix stayed true although one row had a fix")
	}
}
