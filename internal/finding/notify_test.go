package finding

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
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
				t.Errorf("mark = %+v, want the owner's mark with its reason and date", got.Mark)
			}
		})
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
		notes, now := Notifications(fs, sent)
		maps.Copy(sent, now)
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
		{"a sent finding that is more urgent but no longer notify is not sent", &Sent{Tier: Notify, Facts: highKEV}, criticalTool, false},
		{"a sent finding whose only change is a new exposure is sent again", &Sent{Tier: Notify, Facts: highKEV}, withExposed(highKEV), true},
		{"a sent finding with no change is not sent", &Sent{Tier: Notify, Facts: critical}, critical, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := repoFinding("/code/app", "CVE-2021-23337", tc.cur)
			sent := map[string]Sent{}
			if tc.sent != nil {
				sent[f.Key] = *tc.sent
			}
			notes, now := Notifications([]Finding{f}, sent)
			if got := len(notes) == 1; got != tc.want {
				t.Fatalf("sent = %v (%+v), want %v", got, notes, tc.want)
			}
			if _, ok := now[f.Key]; ok != tc.want {
				t.Errorf("recorded as sent = %v, want %v", ok, tc.want)
			}
			if tc.want && (now[f.Key].Tier != Notify || now[f.Key].Facts != tc.cur) {
				t.Errorf("recorded %+v, want the current tier and facts", now[f.Key])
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

	notes, _ := Notifications([]Finding{plain, urgent}, map[string]Sent{})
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
