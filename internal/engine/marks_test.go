package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// mustRun runs one scan and fails the test on an error.
func mustRun(t *testing.T, o Options) finding.Output {
	t.Helper()
	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out
}

func TestNotifyStateIsReadButNotWrittenWithNoNotifyState(t *testing.T) {
	repoA, repoB := resolved(t, t.TempDir()), resolved(t, t.TempDir())
	writeLodash(t, repoA)
	writeLodash(t, repoB)
	o := codeOptions(t, builtFeed(t, "seq1"), repoA, repoB)

	steps := []struct {
		name          string
		noNotifyState bool
		want          int // notifications
	}{
		{"a dry run notifies", true, 1},
		{"a second dry run notifies again, because nothing was recorded", true, 1},
		{"a normal run notifies and records it", false, 1},
		{"the next normal run does not notify again", false, 0},
		{"a dry run reads what was recorded", true, 0},
	}
	for _, s := range steps {
		o.NoNotifyState = s.noNotifyState
		out := mustRun(t, o)
		if len(out.Notifications) != s.want {
			t.Fatalf("%s: notifications = %+v, want %d", s.name, out.Notifications, s.want)
		}
		if s.want == 1 && len(out.Notifications[0].FindingKeys) != 2 {
			t.Errorf("%s: notification = %+v, want one for the CVE in both repos", s.name, out.Notifications[0])
		}
	}
}

func TestMarkHidesAStoredFindingUntilRemoved(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	// A dry run stores the finding without recording a notification, so the
	// run after the mark shows whether the mark stops it.
	o.NoNotifyState = true
	first := mustRun(t, o)
	if len(first.Findings) != 1 || first.Findings[0].Tier != finding.Notify {
		t.Fatalf("findings = %v, want the one notify lodash finding", keysOf(first.Findings))
	}
	key := first.Findings[0].Key

	if err := Mark(o, key, "not used in production"); err != nil {
		t.Fatalf("Mark: %v", err)
	}
	marked := mustRun(t, o)
	if len(marked.Findings) != 0 || len(marked.Actions) != 0 || len(marked.Notifications) != 0 {
		t.Errorf("after the mark: findings %v, actions %d, notifications %d, want none",
			keysOf(marked.Findings), len(marked.Actions), len(marked.Notifications))
	}
	if got := keysOf(marked.Marked); !slices.Equal(got, []string{key}) {
		t.Fatalf("marked = %v, want %s", got, key)
	}
	if m := marked.Marked[0].Mark; m == nil || m.Who != edb.WhoOwner || m.Verdict != edb.VerdictIrrelevant {
		t.Errorf("mark = %+v, want the owner's irrelevant mark", m)
	}

	if err := Unmark(o, key); err != nil {
		t.Fatalf("Unmark: %v", err)
	}
	back := mustRun(t, o)
	if got := keysOf(back.Findings); !slices.Equal(got, []string{key}) || len(back.Marked) != 0 {
		t.Errorf("after the removal: findings %v, marked %v, want the finding active again", got, keysOf(back.Marked))
	}

	if err := Mark(o, "vuln|npm|nothing|x|1|CVE-1", "typo"); !errors.Is(err, ErrNoFinding) {
		t.Errorf("Mark of an unknown key error = %v, want ErrNoFinding", err)
	}
	if err := Unmark(o, key); !errors.Is(err, edb.ErrNoMark) {
		t.Errorf("second Unmark error = %v, want edb.ErrNoMark", err)
	}
}

// TestUnmarkLeavesAnOwnerReview checks that removing the owner's mark never
// removes a harness review that the owner gave the same key: both are owner
// records on one scope and value, and only the irrelevant one is a mark.
func TestUnmarkLeavesAnOwnerReview(t *testing.T) {
	o := Options{DataDir: t.TempDir()}
	key := "vuln|npm|lodash|/repo:package-lock.json|4.17.20|CVE-2021-23337"
	review := edb.MarkRecord{Scope: edb.ScopeKey, Value: key, Who: edb.WhoOwner, Verdict: edb.VerdictToolWrong,
		Reason: "the tool reads another tracker", Date: testNow}
	if err := withDB(o, func(db *edb.DB) error { return db.AddMark(review) }); err != nil {
		t.Fatal(err)
	}
	if err := Unmark(o, key); !errors.Is(err, edb.ErrNoMark) {
		t.Errorf("Unmark on an owner review error = %v, want edb.ErrNoMark", err)
	}
	var marks []edb.MarkRecord
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		marks, err = db.Marks()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(marks) != 1 || marks[0].Verdict != edb.VerdictToolWrong {
		t.Errorf("marks after Unmark = %+v, want the owner review kept", marks)
	}
}

// TestMarkKeepsAnOwnerReview checks the mirror of the harness rule: the store
// keeps one record per scope, value and who, so an owner mark on a key that
// has the owner's harness review would replace the review and lose the
// answer that the harness needs.
func TestMarkKeepsAnOwnerReview(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	o.NoNotifyState = true
	key := mustRun(t, o).Findings[0].Key
	review := edb.MarkRecord{Scope: edb.ScopeKey, Value: key, Who: edb.WhoOwner, Verdict: edb.VerdictAccepted,
		Reason: "the backport is in this build", Date: testNow}
	if err := withDB(o, func(db *edb.DB) error { return db.AddMark(review) }); err != nil {
		t.Fatal(err)
	}
	if err := Mark(o, key, "not used"); !errors.Is(err, ErrWouldReplaceReview) {
		t.Errorf("Mark on an owner review error = %v, want ErrWouldReplaceReview", err)
	}
	var marks []edb.MarkRecord
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		marks, err = db.Marks()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(marks) != 1 || marks[0].Verdict != edb.VerdictAccepted {
		t.Errorf("marks after Mark = %+v, want the owner review kept", marks)
	}
}

// storeFinding writes one finding into the stored findings, as a scan
// would, so a mark test can choose its tier and confidence directly.
func storeFinding(t *testing.T, o Options, f finding.Finding) {
	t.Helper()
	body, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := withDB(o, func(db *edb.DB) error {
		return db.SaveFindings([]edb.StoredFinding{{Key: f.Key, Area: AreaCode, FirstSeen: testNow, JSON: body}}, nil)
	}); err != nil {
		t.Fatal(err)
	}
}

// TestAgentMarkRefusals checks which stored findings the agent may mark
// (engine design 12.5, main design 7.2 and 7.4, ruling R44). sent lists the
// notification IDs of the notified rows.
func TestAgentMarkRefusals(t *testing.T) {
	kev := &feed.KEVInfo{}
	npm := inventory.Component{Kind: inventory.KindPackage, Ecosystem: "npm", Name: "pkg", Version: "1.0.0"}
	macOS := inventory.Component{Kind: inventory.KindOS, Ecosystem: "Flare:apple", Name: "macos", Version: "15.1"}
	osGroup := finding.NotifyID(finding.Finding{Component: macOS, Action: finding.Action{Type: finding.ActionUpdateOS}})
	// The engine of Arc (ruling R60): an exposed critical finding whose only
	// doubt is the engine is due from tier top (ruling R66).
	arcEngine := finding.Finding{
		Component: inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "chrome", Version: "154.0.8037.98",
			Location: inventory.Location{Path: "/Applications/Arc.app"}, App: &inventory.AppInfo{HostProduct: "arc"}},
		Kind: finding.KindVuln, Confidence: "not_sure", Reasons: []string{"browser_engine"},
		Severity: feed.Severity{Level: feed.SeverityCritical}, Exposed: true, Tier: finding.Top,
		FirstSeen: testNow.Add(24 * time.Hour),
	}
	arcGroup := finding.NotifyID(arcEngine)
	// The same finding, first seen before the group notification, so it was
	// a member of that notification (ruling R59).
	arcEngineOld := arcEngine
	arcEngineOld.FirstSeen = testNow.Add(-24 * time.Hour)
	// ownRow in sent stands for a notified row of the finding's own key,
	// under its notification ID.
	const ownRow = "own row"
	tests := []struct {
		name    string
		f       finding.Finding
		sent    []string
		refused bool
	}{
		{"certain malicious is refused", finding.Finding{Component: npm, Kind: finding.KindMalicious, Confidence: "certain", Tier: finding.Notify}, []string{"ID-1"}, true},
		{"not sure malicious is a top finding the agent may mark", finding.Finding{Component: npm, Kind: finding.KindMalicious, Confidence: "not_sure", Tier: finding.Top}, nil, false},
		{"KEV notify is refused", finding.Finding{Component: npm, Kind: finding.KindVuln, Confidence: "certain", Tier: finding.Notify, KEV: kev}, []string{"ID-1"}, true},
		{"KEV top may be marked", finding.Finding{Component: npm, Kind: finding.KindVuln, Confidence: "not_sure", Tier: finding.Top, KEV: kev}, nil, false},
		{"list finding may be marked", finding.Finding{Component: npm, Kind: finding.KindVuln, Confidence: "certain", Tier: finding.List}, nil, false},
		{"notify finding never sent is refused", finding.Finding{Component: npm, Kind: finding.KindVuln, Confidence: "certain", Tier: finding.Notify}, nil, true},
		{"notify finding sent under another ID is refused", finding.Finding{Component: npm, Kind: finding.KindVuln, Confidence: "certain", Tier: finding.Notify}, []string{"ID-2"}, true},
		{"notify finding already sent may be marked", finding.Finding{Component: npm, Kind: finding.KindVuln, Confidence: "certain", Tier: finding.Notify}, []string{"ID-1"}, false},
		{"OS notify finding sent for its group may be marked", finding.Finding{Component: macOS, Kind: finding.KindOSRelease, Confidence: "certain", Tier: finding.Notify,
			Action: finding.Action{Type: finding.ActionUpdateOS}}, []string{osGroup}, false},
		{"an engine finding that is due and never sent is refused", arcEngine, nil, true},
		{"an engine finding that is due is refused when its group was sent before it came", arcEngine, []string{arcGroup}, true},
		{"an engine finding that is due may be marked when its group was sent after it came", arcEngineOld, []string{arcGroup}, false},
		{"an engine finding that is due may be marked with its own row", arcEngine, []string{ownRow}, false},
		{"OS notify finding sent only under its release ID is refused", finding.Finding{Component: macOS, Kind: finding.KindOSRelease, Confidence: "certain", Tier: finding.Notify,
			Action: finding.Action{Type: finding.ActionUpdateOS}}, []string{"ID-1"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := Options{DataDir: t.TempDir(), Now: func() time.Time { return testNow }}
			tt.f.Key = "vuln|npm|pkg|/repo:package-lock.json|1.0.0|ID-1"
			tt.f.VulnID = "ID-1"
			storeFinding(t, o, tt.f)
			var rows []edb.NotifiedRow
			for i, id := range tt.sent {
				key := fmt.Sprintf("other-%d", i)
				if id == ownRow {
					key, id = tt.f.Key, finding.NotifyID(tt.f)
				}
				rows = append(rows, edb.NotifiedRow{Key: key, VulnID: id, Tier: finding.Notify, Facts: []byte("{}"), Date: testNow})
			}
			if err := withDB(o, func(db *edb.DB) error { return db.SaveNotified(rows) }); err != nil {
				t.Fatal(err)
			}
			err := AgentMark(o, tt.f.Key, "only a test")
			if tt.refused != errors.Is(err, ErrAgentRefused) || !tt.refused && err != nil {
				t.Errorf("AgentMark error = %v, want refused %v", err, tt.refused)
			}
		})
	}
}

// TestTheSummaryReadsTheDateOfTheNotifiedRows checks that the engine reads
// the date of each notified row: the reminder of ruling R67, which ruling R69
// puts in the summary, counts its 30 days from it, so a lost date would
// remind at every summary.
func TestTheSummaryReadsTheDateOfTheNotifiedRows(t *testing.T) {
	engineFinding := func(vuln string) finding.Finding {
		f := finding.Finding{
			Key: "vuln|Flare:macapp|chrome|/Applications/Arc.app|154.0.8037.98|" + vuln,
			Component: inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "chrome", Version: "154.0.8037.98",
				Location: inventory.Location{Path: "/Applications/Arc.app"}, App: &inventory.AppInfo{HostProduct: "arc"}},
			Kind: finding.KindVuln, VulnID: vuln, Confidence: "not_sure", Reasons: []string{"browser_engine"},
			Severity: feed.Severity{Level: feed.SeverityCritical}, Exposed: true,
			Fix: match.Fix{Version: "157.0.8103.38"}, Action: finding.Action{Type: finding.ActionUpdateApp, Title: "Update arc"},
		}
		f.Facts = finding.FactsOf(f)
		f.Tier = finding.Tier(f.Facts)
		return f
	}
	// The engine is 60 days old at the notification, so only the date of
	// the notified row keeps day 10 quiet; the new finding came after it.
	old, fresh := engineFinding("CVE-2026-0001"), engineFinding("CVE-2026-0002")
	old.FirstSeen = testNow.Add(-60 * 24 * time.Hour)
	fresh.FirstSeen = testNow.Add(5 * 24 * time.Hour)
	o := Options{DataDir: t.TempDir()}
	facts, err := json.Marshal(old.Facts)
	if err != nil {
		t.Fatal(err)
	}
	row := edb.NotifiedRow{Key: old.Key, VulnID: finding.NotifyID(old), Tier: old.Tier, Facts: facts, Date: testNow}
	if err := withDB(o, func(db *edb.DB) error { return db.SaveNotified([]edb.NotifiedRow{row}) }); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		days int
		want int
	}{{10, 0}, {31, 1}} {
		var sent map[string]finding.Sent
		err := withDB(o, func(db *edb.DB) error {
			var err error
			sent, err = sentRows(db)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		// The last summary was a day ago, so only the reminder can make an
		// item.
		at := testNow.Add(time.Duration(tc.days) * 24 * time.Hour)
		s, _ := finding.BuildSummary([]finding.Finding{old, fresh}, sent, at.Add(-24*time.Hour), at)
		if len(s.New) != tc.want {
			t.Errorf("day %d: new = %+v, want %d", tc.days, s.New, tc.want)
		}
	}
}
