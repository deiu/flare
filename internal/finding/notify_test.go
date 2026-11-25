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
	devCritical := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode, Dev: true}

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
		// Ruling R668: a dev critical flaw was list and is top now. A mark
		// stored at list sees a higher tier with the same facts, so the
		// finding comes back once, with its mark (engine design 6.3).
		{"a dev critical marked at list comes back at top", factsJSON(t, devCritical), List, edb.WhoAgent, edb.VerdictIrrelevant, "", devCritical, false, true},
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
		notes, rec := Notifications(fs, sent, now, false, nil)
		maps.Copy(sent, rec)
		return notes
	}

	// A critical code dependency is Urgent, so it alerts at once (ruling
	// R788): one alert for the CVE in two repos.
	wantKeys := keysOf(scan(critical))
	if first := run(scan(critical)); len(first) != 1 || !slices.Equal(first[0].FindingKeys, wantKeys) {
		t.Fatalf("the first sight sent %+v, want one alert for both repos", first)
	}

	kev := run(scan(withKEV(critical)))
	if len(kev) != 1 {
		t.Fatalf("scan after the KEV change sent %d alerts, want one for the CVE in two repos", len(kev))
	}
	n := kev[0]
	if n.VulnID != "CVE-2021-23337" || !slices.Equal(n.FindingKeys, wantKeys) {
		t.Errorf("alert = %+v, want CVE-2021-23337 with keys %v", n, wantKeys)
	}
	if n.Title != "Command injection in lodash" || n.Severity != feed.SeverityCritical || !n.KEV || n.Action != "Update lodash to 4.17.21" {
		t.Errorf("alert = %+v, want the summary, severity, KEV and action of the finding", n)
	}

	if again := run(scan(withKEV(critical))); len(again) != 0 {
		t.Errorf("the next scan sent %+v, want nothing", again)
	}

	exposed := run(scan(withExposed(withKEV(critical))))
	if len(exposed) != 1 || !slices.Equal(exposed[0].FindingKeys, wantKeys) {
		t.Errorf("scan after the exposure change sent %+v, want one alert for both repos", exposed)
	}
}

// TestNotificationsSendOnlyFindingsThatAlert checks which findings alert
// against the rows of earlier scans (rulings R69 and R788, main design 7.2).
func TestNotificationsSendOnlyFindingsThatAlert(t *testing.T) {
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
		{"a KEV finding that was never sent is sent", nil, highKEV, true},
		{"a critical code dependency at tier notify is sent", nil, critical, true},
		{"a top finding is never sent", nil, criticalTool, false},
		{"a list finding that becomes exposed is not sent", nil, withExposed(medium), false},
		{"a sent finding that is more urgent but no longer notify is not sent", &Sent{VulnID: "CVE-2021-23337", Tier: Notify, Facts: highKEV}, criticalTool, false},
		{"a sent finding whose only change is a new exposure is sent again", &Sent{VulnID: "CVE-2021-23337", Tier: Notify, Facts: highKEV}, withExposed(highKEV), true},
		{"a sent finding with no change is not sent", &Sent{VulnID: "CVE-2021-23337", Tier: Notify, Facts: highKEV}, highKEV, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := repoFinding("/code/app", "CVE-2021-23337", tc.cur)
			sent := map[string]Sent{}
			if tc.sent != nil {
				sent[f.Key] = *tc.sent
			}
			notes, rec := Notifications([]Finding{f}, sent, now, false, nil)
			if got := len(notes) == 1; got != tc.want {
				t.Fatalf("sent = %v (%+v), want %v", got, notes, tc.want)
			}
			if _, ok := rec[f.Key]; ok != tc.want {
				t.Errorf("recorded as sent = %v, want %v", ok, tc.want)
			}
			if tc.want && (rec[f.Key].VulnID != f.VulnID || rec[f.Key].Tier != Notify || rec[f.Key].Facts != tc.cur || rec[f.Key].Channel != ChannelAlert) {
				t.Errorf("recorded %+v, want the vulnerability ID, the current tier and facts and the alert channel", rec[f.Key])
			}
		})
	}
}

func TestNotificationTakesTheMostUrgentFinding(t *testing.T) {
	critical := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode, KEV: true}
	plain := repoFinding("/code/app", "CVE-2021-23337", critical)
	urgent := repoFinding("/code/tools", "CVE-2021-23337", withExposed(critical))
	urgent.Exposed = true
	urgent.Summary = ""
	urgent.Action.Title = "Update lodash in tools"

	notes, _ := Notifications([]Finding{plain, urgent}, map[string]Sent{}, now, false, nil)
	if len(notes) != 1 {
		t.Fatalf("notifications = %+v, want one for the CVE", notes)
	}
	n := notes[0]
	// The exposed finding is the most urgent; it has no summary, so the
	// title names the CVE and the component.
	if n.Title != "CVE-2021-23337 in lodash" || !n.KEV || n.Action != "Update lodash in tools" {
		t.Errorf("notification = %+v, want the title, KEV and action of the exposed finding", n)
	}
	// The keys are sorted, so only Key tells the app which finding the
	// action is of, and so which thing a click opens.
	if n.Key != urgent.Key || n.FindingKeys[0] == urgent.Key {
		t.Errorf("key = %q of keys %v, want the exposed finding's key %q, which does not sort first", n.Key, n.FindingKeys, urgent.Key)
	}
}

// TestNotifyOncePerVulnID checks ruling R28: a notification is per primary
// ID, so a finding with a new key for a CVE that was already notified stays
// quiet unless it is more urgent than what was sent for that CVE.
func TestNotifyOncePerVulnID(t *testing.T) {
	const cve = "CVE-2021-23337"
	critical := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode}
	app := repoFinding("/code/app", cve, withKEV(critical))
	bumped := app
	bumped.Key = "vuln|npm|lodash|/code/app:package-lock.json|4.17.20-patch|" + cve
	exposedImage := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassImage, Exposed: true}
	image := func(digest string) Finding {
		f := imageFinding(1, digest, Notify, feed.SeverityCritical)
		f.VulnID, f.Facts, f.Tier, f.KEV = cve, withKEV(exposedImage), Tier(withKEV(exposedImage)), &feed.KEVInfo{}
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
		{"a repo first read in a later scan does not notify again", sentFor(app), []Finding{app, repoFinding("/code/tools", cve, withKEV(critical))}, nil},
		{"a CVE told once as KEV and once as exposed is not news when it is both",
			map[string]Sent{"k1": {VulnID: cve, Tier: Notify, Facts: withKEV(critical)}, "k2": {VulnID: cve, Tier: Notify, Facts: exposedImage}},
			[]Finding{func() Finding {
				f := image("sha256:ccc")
				f.Facts = withKEV(exposedImage)
				f.KEV = &feed.KEVInfo{}
				return f
			}()}, nil},
		{"a new KEV entry notifies once for the CVE", sentFor(repoFinding("/code/app", cve, critical)), []Finding{repoFinding("/code/app", cve, withKEV(critical)), repoFinding("/code/tools", cve, withKEV(critical))},
			[]string{"vuln|npm|lodash|/code/app:package-lock.json|4.17.20|" + cve, "vuln|npm|lodash|/code/tools:package-lock.json|4.17.20|" + cve}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			notes, rec := Notifications(tc.cur, tc.sent, now, false, nil)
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
	facts := Facts{Severity: level, KEV: kev, Exposed: true, Confidence: "certain", Class: ClassTool, NoFix: fix == ""}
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
		f.Fix = match.Fix{NoFix: true}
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
	got, rec := Notifications(fs, nil, now, false, nil)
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
	if n.Key != fs[7].Key {
		t.Errorf("key = %q, want %q, the key of the finding whose action the notification shows", n.Key, fs[7].Key)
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
	// The KEV member with no fix is the most urgent, and a KEV finding with
	// no fix waits for the summary (ruling R69), so the summary shows it.
	fs := []Finding{
		appVuln("Chrome", "CVE-2026-0001", "", feed.SeverityCritical, true),
		appVuln("Chrome", "CVE-2026-0002", "121.0", feed.SeverityCritical, false),
	}
	s, _ := BuildSummary(fs, nil, time.Time{}, now)
	got := s.New
	if len(got) != 1 || got[0].Action != "Update Chrome to 121.0" {
		t.Errorf("a member with a fix must give the action: %+v", got)
	}
}

func TestTwoAppsGiveTwoNotifications(t *testing.T) {
	fs := []Finding{
		appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityHigh, true),
		appVuln("Firefox", "CVE-2026-0001", "122.0", feed.SeverityHigh, true),
	}
	got, _ := Notifications(fs, nil, now, false, nil)
	if len(got) != 2 || got[0].VulnID == got[1].VulnID {
		t.Fatalf("one CVE in two apps is two updates: %+v", got)
	}
}

func TestAppGroupNotifiesAgainOnlyWhenItBecomesMoreUrgent(t *testing.T) {
	first := []Finding{
		appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityHigh, true),
		appVuln("Chrome", "CVE-2026-0002", "121.0", feed.SeverityHigh, true),
	}
	notes, sent := Notifications(first, nil, now, false, nil)
	if len(notes) != 1 {
		t.Fatalf("the first alert = %+v, want one for the group", notes)
	}

	same := append(slices.Clone(first), appVuln("Chrome", "CVE-2026-0003", "121.0", feed.SeverityHigh, true))
	if got, _ := Notifications(same, sent, now, false, nil); len(got) != 0 {
		t.Errorf("a new KEV member at the same severity is not more urgent: %+v", got)
	}

	critical := append(slices.Clone(same), appVuln("Chrome", "CVE-2026-0004", "121.0", feed.SeverityCritical, true))
	got, _ := Notifications(critical, sent, now, false, nil)
	if len(got) != 1 || !got[0].KEV || len(got[0].FindingKeys) != 4 {
		t.Errorf("a new critical KEV member must alert the group again, with every member: %+v", got)
	}
}

func TestCodeFindingsStayOneNotificationPerVulnerability(t *testing.T) {
	facts := Facts{Severity: feed.SeverityHigh, KEV: true, Confidence: "certain", Class: ClassCode}
	fs := []Finding{
		repoFinding("/code/a", "CVE-2026-0001", facts),
		repoFinding("/code/a", "CVE-2026-0002", facts),
	}
	got, _ := Notifications(fs, nil, now, false, nil)
	if len(got) != 2 || got[0].VulnID != "CVE-2026-0001" || got[1].VulnID != "CVE-2026-0002" {
		t.Errorf("code findings keep one notification per vulnerability: %+v", got)
	}
}

func TestAMaliciousExtensionIsNeverHiddenInAnAppGroup(t *testing.T) {
	f := appVuln("Chrome", "MAL-2026-1", "", feed.SeverityHigh, false)
	f.Kind = KindMalicious
	f.Facts.Malicious = true
	f.Tier = Tier(f.Facts)
	got, _ := Notifications([]Finding{f}, nil, now, false, nil)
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

// folderTool is a tool whose location folder holds its version. It is in
// KEV with a fix, so it alerts (ruling R69) and the group tests can see its
// group.
func folderTool(kind inventory.Kind, name, version, path string) Finding {
	f := appVuln(name, "CVE-2026-0001", "9.0", feed.SeverityCritical, true)
	f.Component.Kind = kind
	f.Component.Version = version
	f.Component.Location.Path = path
	return f
}

func TestAFormulaThatIsStillBehindKeepsItsGroupQuiet(t *testing.T) {
	notes, sent := Notifications([]Finding{folderTool(inventory.KindFormula, "foo", "1.0", "/opt/homebrew/Cellar/foo/1.0")}, nil, now, false, nil)
	if len(notes) != 1 {
		t.Fatalf("the first alert = %+v, want one", notes)
	}
	later := folderTool(inventory.KindFormula, "foo", "1.1", "/opt/homebrew/Cellar/foo/1.1")
	later.Key += "|later"
	if got, _ := Notifications([]Finding{later}, sent, now, false, nil); len(got) != 0 {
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
	notes, sent := Notifications([]Finding{first}, nil, now, false, nil)
	if len(notes) != 1 {
		t.Fatalf("the first alert = %+v, want one", notes)
	}
	later := folderTool(inventory.KindFormula, "openssl", "3.6.5", "/opt/homebrew/Cellar/openssl@3/3.6.5_1")
	later.Key += "|later"
	if got, _ := Notifications([]Finding{later}, sent, now, false, nil); len(got) != 0 {
		t.Errorf("same formula, same urgency, new version folder: %+v", got)
	}
}

func TestARuntimeFolderWithAVPrefixKeepsItsGroupQuiet(t *testing.T) {
	notes, sent := Notifications([]Finding{folderTool(inventory.KindRuntime, "node", "20.1.0", "/Users/a/.nvm/versions/node/v20.1.0")}, nil, now, false, nil)
	if len(notes) != 1 {
		t.Fatalf("the first alert = %+v, want one", notes)
	}
	later := folderTool(inventory.KindRuntime, "node", "20.2.0", "/Users/a/.nvm/versions/node/v20.2.0")
	later.Key += "|later"
	if got, _ := Notifications([]Finding{later}, sent, now, false, nil); len(got) != 0 {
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
			got, _ := Notifications([]Finding{tc.a, b}, nil, now, false, nil)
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
	got, _ := Notifications([]Finding{a, b, dup}, nil, now, false, nil)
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
		// Flare cannot know whether Arc has shipped the newer engine, so the
		// action says to check for an update, not that an update fixes it.
		if tc.fixed != nil && (f.Action.Title != "Check Arc for an update" ||
			!slices.Equal(f.Action.Steps, []string{"Open Arc and look for an update."})) {
			t.Errorf("fixed %v: action = %+v, want \"Check Arc for an update\" with its step (no engine version, no \"chrome\")", tc.fixed, f.Action)
		}
		if tc.fixed == nil && f.Action.Title != "No fix exists: remove Arc or limit its use" {
			t.Errorf("no fix: title = %q, want it to name Arc, not chrome", f.Action.Title)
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
	facts := Facts{Severity: level, KEV: kev, Exposed: true, Confidence: "not_sure", Class: ClassTool, NoFix: fix == ""}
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
		Action:     Action{Type: ActionUpdateApp, Title: "Check Arc for an update"},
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
// engine group of a host browser alerts once, marked not sure, when a
// finding with the only reason browser_engine would notify if it were
// certain. Any other doubt, or a tier below notify, stays quiet.
func TestEngineOfAHostBrowserNotifiesWhenItIsBehind(t *testing.T) {
	be := match.ReasonBrowserEngine
	critical := arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, true, be)
	high := arcEngine("CVE-2026-0002", "155.0.7700.1", feed.SeverityHigh, false, be)
	formula := folderTool(inventory.KindFormula, "openssl", "3.6.4", "/opt/homebrew/Cellar/openssl@3/3.6.4_1")
	formula.Confidence, formula.Reasons = "not_sure", []string{match.ReasonHomebrewVsUpstream}
	formula.Facts.Confidence = "not_sure"
	formula.Tier = Tier(formula.Facts)
	unexposed := arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, false, be)
	unexposed.Facts.Exposed, unexposed.Exposed = false, false
	unexposed.Tier = Tier(unexposed.Facts)
	own := arcOwn("CVE-2026-0100", feed.SeverityCritical, true)

	tests := []struct {
		name        string
		fs          []Finding
		wantTitle   string // empty means no notification
		wantNotSure bool
	}{
		{"an exposed critical KEV engine finding alerts the group, not sure",
			[]Finding{critical, high},
			"arc: Chromium 154.0.8037.98 is behind Chrome 155.0.7800.10, 2 vulnerabilities, 1 critical, KEV, not sure", true},
		{"a second reason means the engine is not known to be behind",
			[]Finding{arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, true, "no_version_range", be), high}, "", false},
		{"a not sure finding that is not an engine never notifies", []Finding{formula}, "", false},
		{"an engine finding that would be top if certain does not notify", []Finding{unexposed, high}, "", false},
		{"a hidden engine finding never makes a notification, even with KEV",
			[]Finding{arcEngine("CVE-2026-0003", "155.0.7800.10", feed.SeverityMedium, true, be)}, "", false},
		{"Arc's own certain finding keeps the app title",
			[]Finding{own, critical, high}, "arc: 3 vulnerabilities, 2 critical, KEV", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, rec := Notifications(tc.fs, nil, now, false, nil)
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
			if !strings.Contains(n.Action, "Arc") || strings.Contains(n.Action, "Chrome") || n.Severity != feed.SeverityCritical {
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
// ruling R66 under ruling R788: an alert told the engine group, so the same
// state stays quiet; a KEV entry alerts, not sure; and the rows hold the real
// tier top, so Arc's own certain KEV finding is more urgent and alerts again.
func TestEngineNotificationFollowsTheNotifyOnceRule(t *testing.T) {
	be := match.ReasonBrowserEngine
	first := []Finding{
		arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, false, be),
		arcEngine("CVE-2026-0002", "155.0.7700.1", feed.SeverityHigh, false, be),
	}
	alert, sent := Notifications(first, nil, now, false, nil)
	// The alert records the high member too: it is in the High tab, which
	// the summary now lists (ruling R789), and the group alert lists it.
	if len(alert) != 1 || !alert[0].NotSure || len(sent) != 2 || sent[first[1].Key].Tier != Top {
		t.Fatalf("the first alert is %+v and recorded %v, want one alert, not sure, for the critical finding, that records both members", alert, sent)
	}

	if got, _ := Notifications(first, sent, now, false, nil); len(got) != 0 {
		t.Errorf("the same findings again sent %+v, want nothing", got)
	}

	kev := slices.Clone(first)
	kev[0] = arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, true, be)
	got, rec := Notifications(kev, sent, now, false, nil)
	if len(got) != 1 || !got[0].KEV || !got[0].NotSure {
		t.Fatalf("a new KEV entry sent %+v, want one KEV alert, not sure", got)
	}
	maps.Copy(sent, rec)

	if got, _ := Notifications(kev, sent, now, false, nil); len(got) != 0 {
		t.Errorf("the KEV engine group again sent %+v, want nothing", got)
	}
	own := append(slices.Clone(kev), arcOwn("CVE-2026-0100", feed.SeverityCritical, true))
	got, _ = Notifications(own, sent, now, false, nil)
	if len(got) != 1 || got[0].NotSure || got[0].Title != "arc: 3 vulnerabilities, 2 critical, KEV" {
		t.Errorf("Arc's own KEV finding sent %+v, want one sure alert with the app title", got)
	}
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

// kevMacOS is a certain macOS release finding in KEV with a fix: a proven
// threat that alerts (ruling R69).
func kevMacOS() Finding {
	return notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)
}

// maliciousNpm is a certain malicious npm package, which alerts with no fix.
func maliciousNpm() Finding {
	facts := Facts{Malicious: true, Confidence: "certain", Class: ClassCode, NoFix: true}
	f := repoFinding("/code/app", "MAL-2026-1", facts)
	f.Kind = KindMalicious
	f.Fix = match.Fix{NoFix: true}
	return f
}

// TestEveryNewUrgentFindingAlerts checks ruling R788, which changes R69: a
// new Urgent finding interrupts the person whether it is a proven threat or
// not.
func TestEveryNewUrgentFindingAlerts(t *testing.T) {
	tests := []struct {
		name string
		f    Finding
		want int
	}{
		{"a certain critical exposed Chrome finding alerts", appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityCritical, false), 1},
		{"a certain KEV macOS release with a fix alerts", kevMacOS(), 1},
		{"a certain malicious npm package alerts", maliciousNpm(), 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, rec := Notifications([]Finding{tc.f}, nil, now, false, nil)
			if len(got) != tc.want || len(rec) != tc.want {
				t.Fatalf("alerts %+v and recorded %v, want %d", got, rec, tc.want)
			}
			if tc.want == 1 && rec[tc.f.Key].Channel != ChannelAlert {
				t.Errorf("recorded on channel %q, want %q", rec[tc.f.Key].Channel, ChannelAlert)
			}
		})
	}
}

// TestTheFirstScanNeverAlerts checks ruling R69: the first scan shows nothing
// at once. It records what would alert on channel first, so the next scan
// does not alert about the same thing either.
func TestTheFirstScanNeverAlerts(t *testing.T) {
	f := kevMacOS()
	got, rec := Notifications([]Finding{f}, nil, now, true, nil)
	if len(got) != 0 {
		t.Errorf("the first scan alerted: %+v", got)
	}
	if s, ok := rec[f.Key]; !ok || s.Channel != ChannelFirst || s.VulnID != macGroupID {
		t.Fatalf("recorded %v, want the finding on channel %q under its group", rec, ChannelFirst)
	}
	if again, _ := Notifications([]Finding{f}, rec, now.Add(time.Hour), false, nil); len(again) != 0 {
		t.Errorf("the second scan with the same facts alerted: %+v", again)
	}
}

// TestAlertsDoNotWaitForTheSummary checks that alerts start at the second
// scan, although no summary was ever recorded.
func TestAlertsDoNotWaitForTheSummary(t *testing.T) {
	old := appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityCritical, false)
	_, rec := Notifications([]Finding{old, maliciousNpm()}, nil, now, true, nil)
	got, _ := Notifications([]Finding{old, maliciousNpm(), kevMacOS()}, rec, now.Add(time.Hour), false, nil)
	if len(got) != 1 || got[0].VulnID != macGroupID {
		t.Errorf("alerts = %+v, want one for the new KEV macOS release", got)
	}
}

// TestTheAlertRowsOfEarlierScans checks which rows keep a KEV finding with a
// fix quiet, and when a row does not.
func TestTheAlertRowsOfEarlierScans(t *testing.T) {
	f := kevMacOS()
	noFix := f.Facts
	noFix.NoFix = true
	row := func(facts Facts, ch string) map[string]Sent {
		return map[string]Sent{f.Key: {VulnID: macGroupID, Tier: Notify, Facts: facts, Date: now.Add(-24 * time.Hour), Channel: ch}}
	}
	tests := []struct {
		name string
		sent map[string]Sent
		want int
	}{
		// TestASummaryRowSilencesAnAlertWithTheSameFacts: the first summary
		// told the person already.
		{"a summary row silences an alert with the same facts", row(f.Facts, ChannelSummary), 0},
		// TestAFixThatComesAfterTheSummaryAlerts (Review Focus 5): the
		// finding waited in the summary because it had no fix.
		{"a fix that comes after the summary alerts", row(noFix, ChannelSummary), 1},
		// TestAnAlertIsNotRepeated.
		{"an alert is not repeated", row(f.Facts, ChannelAlert), 0},
		// TestARowOfTheOldRuleKeepsAKEVFindingQuiet (Review Focus 2): a row
		// from before this build reads as channel alert.
		{"a row of the old rule keeps a KEV finding quiet", row(f.Facts, ""), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, rec := Notifications([]Finding{f}, tc.sent, now, false, nil)
			if len(got) != tc.want || len(rec) != tc.want {
				t.Errorf("alerts %+v and recorded %v, want %d", got, rec, tc.want)
			}
		})
	}
}

// TestAHostBrowserEngineAlertsNotSure checks rulings R66 and R788: the due
// engine finding of a host browser alerts, not sure, whether attackers use
// the flaw or not.
func TestAHostBrowserEngineAlertsNotSure(t *testing.T) {
	be := match.ReasonBrowserEngine
	for _, kev := range []bool{false, true} {
		f := arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, kev, be)
		got, _ := Notifications([]Finding{f}, nil, now, false, nil)
		if len(got) != 1 || !got[0].NotSure {
			t.Errorf("KEV %v: alerts = %+v, want one alert, not sure", kev, got)
		}
	}
}

// TestAnAlertRecordsEveryTodayMemberOfItsGroup checks that a group alert
// (rulings R59 and R31) records all its members that are due for the
// summary, because the alert lists them. Else the next summary would show
// the same group as new, for a critical member that did not alert itself.
func TestAnAlertRecordsEveryTodayMemberOfItsGroup(t *testing.T) {
	fs := []Finding{
		appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityHigh, true),
		appVuln("Chrome", "CVE-2026-0002", "121.0", feed.SeverityCritical, false),
	}
	got, rec := Notifications(fs, nil, now, false, nil)
	if len(got) != 1 || len(rec) != 2 {
		t.Fatalf("alerts %+v and recorded %v, want one alert that records both members", got, rec)
	}
	for key, s := range rec {
		f := fs[slices.Index(keysOf(fs), key)]
		if s.Channel != ChannelAlert || s.Facts != f.Facts || s.VulnID != got[0].VulnID {
			t.Errorf("recorded %+v for %s, want the member's own facts on the alert channel", s, key)
		}
	}
	if s, _ := BuildSummary(fs, rec, now.Add(-time.Hour), now.Add(time.Hour)); len(s.New) != 0 {
		t.Errorf("the next summary shows the group as new: %+v", s.New)
	}
}

// TestAFixThatComesForAGroupMemberAlerts checks Review Focus 5 for a group
// (ruling R71): the merged rows of a group have a fix when any member had
// one, so the finding's own row must show that its fix came.
func TestAFixThatComesForAGroupMemberAlerts(t *testing.T) {
	waiting := appVuln("Chrome", "CVE-2026-0001", "", feed.SeverityHigh, true)
	other := appVuln("Chrome", "CVE-2026-0002", "121.0", feed.SeverityCritical, false)
	sent := rowsOf([]Finding{waiting, other}, ChannelSummary, now.Add(-24*time.Hour))

	fixed := appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityHigh, true)
	got, rec := Notifications([]Finding{fixed, other}, sent, now, false, nil)
	if len(got) != 1 || !got[0].KEV {
		t.Fatalf("alerts = %+v, want one KEV alert for the group", got)
	}
	if _, ok := rec[fixed.Key]; !ok {
		t.Errorf("recorded %v, want the finding whose fix came", rec)
	}
}

// urgentCode is a certain critical code dependency of lodash: tier notify (an
// Urgent finding), not KEV and not malicious, so not a proven threat. The
// guard keeps a fixture change from making it a threat or moving its tier,
// which would let the tests below pass for the wrong reason.
func urgentCode(t *testing.T, vuln string) Finding {
	t.Helper()
	f := repoFinding("/code/app", vuln, Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode})
	if f.Tier != Notify || Alerts(f) {
		t.Fatalf("fixture %s has tier %q and Alerts %v, want an Urgent finding that is not a proven threat", vuln, f.Tier, Alerts(f))
	}
	return f
}

// TestAnUrgentFindingThatIsNotAThreatAlerts checks ruling R788: a new Urgent
// finding alerts at once, also when it is not a proven threat.
func TestAnUrgentFindingThatIsNotAThreatAlerts(t *testing.T) {
	f := urgentCode(t, "CVE-2026-2001")
	got, rec := Notifications([]Finding{f}, map[string]Sent{}, now, false, nil)
	if len(got) != 1 || got[0].VulnID != f.VulnID {
		t.Fatalf("alerts = %+v, want one for %s", got, f.VulnID)
	}
	if s, ok := rec[f.Key]; !ok || s.Channel != ChannelAlert || s.VulnID != f.VulnID {
		t.Errorf("recorded %v, want the finding on channel %q", rec, ChannelAlert)
	}
}

// TestATopFindingDoesNotAlert checks that ruling R788 stops at the Urgent
// tier: the same flaw in a dev dependency is tier top (the High tab) and
// waits for the summary.
func TestATopFindingDoesNotAlert(t *testing.T) {
	f := repoFinding("/code/app", "CVE-2026-2001", Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode, Dev: true})
	if f.Tier != Top {
		t.Fatalf("fixture tier = %q, want %q", f.Tier, Top)
	}
	got, rec := Notifications([]Finding{f}, map[string]Sent{}, now, false, nil)
	if len(got) != 0 || len(rec) != 0 {
		t.Errorf("alerts %+v and recorded %v, want none", got, rec)
	}
}

// TestOnlyTheNewFlawOfAnUrgentThingAlerts checks Review Focus 1: a thing that
// is already in Urgent gets a new flaw, and only the new flaw ID alerts. The
// told one never comes again (ruling R28).
func TestOnlyTheNewFlawOfAnUrgentThingAlerts(t *testing.T) {
	told := urgentCode(t, "CVE-2026-2001")
	fresh := urgentCode(t, "CVE-2026-2002")
	sent := rowsOf([]Finding{told}, ChannelSummary, now.Add(-24*time.Hour))
	got, rec := Notifications([]Finding{told, fresh}, sent, now, false, nil)
	if len(got) != 1 || got[0].VulnID != fresh.VulnID {
		t.Fatalf("alerts = %+v, want one for the new flaw %s", got, fresh.VulnID)
	}
	if _, ok := rec[told.Key]; ok {
		t.Errorf("recorded the told flaw again: %v", rec)
	}
}

// TestTheFirstScanRecordsUrgentFindingsWithoutAnAlert checks that the first
// scan stays quiet under ruling R788 too: its Urgent findings go into the
// first summary, recorded on channel first.
func TestTheFirstScanRecordsUrgentFindingsWithoutAnAlert(t *testing.T) {
	f := urgentCode(t, "CVE-2026-2001")
	got, rec := Notifications([]Finding{f}, map[string]Sent{}, now, true, nil)
	if len(got) != 0 {
		t.Errorf("the first scan alerted: %+v", got)
	}
	if s, ok := rec[f.Key]; !ok || s.Channel != ChannelFirst {
		t.Errorf("recorded %v, want the finding on channel %q", rec, ChannelFirst)
	}
}

// TestAReturningUrgentFindingThatIsNotAThreatStaysQuiet checks Review Focus
// 5: when a "Tomorrow" mark ends, only a proven threat alerts again. An
// Urgent thing that the person puts aside each day must not alert each day.
func TestAReturningUrgentFindingThatIsNotAThreatStaysQuiet(t *testing.T) {
	quiet := urgentCode(t, "CVE-2026-2001")
	threat := kevMacOS()
	tests := []struct {
		name string
		f    Finding
		want int
	}{
		{"an Urgent finding that is not a threat stays quiet", quiet, 0},
		{"a KEV finding alerts again", threat, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sent := rowsOf([]Finding{tc.f}, ChannelAlert, now.Add(-24*time.Hour))
			got, _ := Notifications([]Finding{tc.f}, sent, now, false, map[string]bool{tc.f.Key: true})
			if len(got) != tc.want {
				t.Errorf("alerts = %+v, want %d", got, tc.want)
			}
		})
	}
}

// TestAnUrgentFindingThatIsNotAThreatGetsNoReminder checks that the 3-day
// reminder stays for proven threats only (ruling R788): the summary counts
// an open Urgent finding instead.
func TestAnUrgentFindingThatIsNotAThreatGetsNoReminder(t *testing.T) {
	f := urgentCode(t, "CVE-2026-2001")
	sent := rowsOf([]Finding{f}, ChannelAlert, now.Add(-4*24*time.Hour))
	if got, rec := Reminders([]Finding{f}, sent, now); len(got) != 0 || len(rec) != 0 {
		t.Errorf("reminders %+v and recorded %v, want none", got, rec)
	}
}

// TestAnUrgentFindingWithNoFixDoesNotAlert checks that ruling R788 keeps the
// convention hide-only-on-evidence true: a real flaw with no fix, or with an
// unknown fix, never interrupts the person, also when it is Urgent and
// attackers use it.
func TestAnUrgentFindingWithNoFixDoesNotAlert(t *testing.T) {
	tests := []struct {
		name  string
		facts Facts
	}{
		{"no fix", Facts{NoFix: true}},
		{"an unknown fix", Facts{FixUnknown: true}},
		{"no fix and KEV", Facts{NoFix: true, KEV: true}},
		{"an unknown fix and KEV", Facts{FixUnknown: true, KEV: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			facts := tc.facts
			facts.Severity, facts.Confidence, facts.Class = feed.SeverityCritical, "certain", ClassCode
			f := repoFinding("/code/app", "CVE-2026-2003", facts)
			if f.Tier != Notify {
				t.Fatalf("fixture tier = %q, want %q", f.Tier, Notify)
			}
			got, rec := Notifications([]Finding{f}, map[string]Sent{}, now, false, nil)
			if len(got) != 0 || len(rec) != 0 {
				t.Errorf("alerts %+v and recorded %v, want none", got, rec)
			}
		})
	}
}

// TestAnUrgentFindingAlertsWhenItsFixComes checks that an Urgent finding that
// stayed quiet for lack of a fix alerts at the scan that sees its fix,
// although no row was ever recorded for it (ruling R788).
func TestAnUrgentFindingAlertsWhenItsFixComes(t *testing.T) {
	for _, kev := range []bool{false, true} {
		t.Run(fmt.Sprintf("KEV %v", kev), func(t *testing.T) {
			facts := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode, KEV: kev}
			waiting := facts
			waiting.NoFix = true
			sent := map[string]Sent{}
			got, rec := Notifications([]Finding{repoFinding("/code/app", "CVE-2026-2004", waiting)}, sent, now, false, nil)
			if len(got) != 0 {
				t.Fatalf("alerts = %+v with no fix, want none", got)
			}
			maps.Copy(sent, rec)
			fixed := repoFinding("/code/app", "CVE-2026-2004", facts)
			got, rec = Notifications([]Finding{fixed}, sent, now.Add(time.Hour), false, nil)
			if len(got) != 1 || got[0].VulnID != fixed.VulnID || rec[fixed.Key].Channel != ChannelAlert {
				t.Errorf("alerts %+v and recorded %v when the fix came, want one alert on channel %q", got, rec, ChannelAlert)
			}
		})
	}
}
