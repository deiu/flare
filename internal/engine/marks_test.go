package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/testfeed"
	"github.com/deiu/flare/internal/things"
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

// writePillow writes a Python project that pins pillow 9.5.0, which the
// frozen feed has a KEV record with a fix for: a proven threat that alerts
// (ruling R69).
func writePillow(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte("pillow==9.5.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// layer1Code returns the code folder of a golden layer 1 case.
func layer1Code(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(filepath.Dir(testfeed.Root()), "layer1", name, "input", "code")
}

// runFirstScan runs one recording scan of no folder, so that the scans of
// a test that come after it are not the first scan, which never alerts
// (ruling R69).
func runFirstScan(t *testing.T, o Options) {
	t.Helper()
	o.Folders, o.NoNotifyState = []string{resolved(t, t.TempDir())}, false
	mustRun(t, o)
}

// notifiedRows reads the notified rows of the engine database.
func notifiedRows(t *testing.T, o Options) map[string]edb.NotifiedRow {
	t.Helper()
	var rows map[string]edb.NotifiedRow
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		rows, err = db.Notified()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestNotifyStateIsReadButNotWrittenWithNoNotifyState(t *testing.T) {
	repoA, repoB := resolved(t, t.TempDir()), resolved(t, t.TempDir())
	writePillow(t, repoA)
	writePillow(t, repoB)
	o := codeOptions(t, builtFeed(t, "seq1"), repoA, repoB)
	runFirstScan(t, o)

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

// TestAScanThatKeepsItsStateSavesTheProgressAndTellsNothing checks ruling
// R670: while notifications are off, the app's scans keep the things, the
// done rows, the progress and the end of the last complete scan, but they
// show no alert, record no notified row and do not record the blind alert as
// sent. The first recording scan after that still gives every alert that
// was due. Repo A keeps its pillow finding (KEV, so it alerts); repo B loses
// its own and is done. The frozen feed is 83 hours old at testNow, so Flare
// is blind from the first scan, at testNow, and the blind alert is due from
// hour 12.
func TestAScanThatKeepsItsStateSavesTheProgressAndTellsNothing(t *testing.T) {
	repoA, repoB := resolved(t, t.TempDir()), resolved(t, t.TempDir())
	writePillow(t, repoA)
	writePillow(t, repoB)
	o := tomorrowOptions(t, repoA, repoB)
	first := blindState(t, o).FirstScan
	keep := o
	keep.NoNotifyState, keep.KeepState = true, true

	out := mustRun(t, at(keep, 1))
	if len(out.Notifications) != 0 || out.Banner != nil {
		t.Fatalf("hour 1: notifications %+v and banner %+v, want none", out.Notifications, out.Banner)
	}
	a := repoThing(t, out, repoA)
	if rows, _ := thingState(t, o); len(rows) != 2 {
		t.Fatalf("hour 1: %d stored things, want both repos", len(rows))
	}
	st := blindState(t, o)
	if !st.LastComplete.Equal(testNow.Add(time.Hour)) || !st.BlindSince.Equal(testNow) || st.BlindAlerted || !st.FirstScan.Equal(first) {
		t.Fatalf("hour 1: alert state = %+v", st)
	}

	if err := os.Remove(filepath.Join(repoB, "requirements.txt")); err != nil {
		t.Fatal(err)
	}
	out = mustRun(t, at(keep, 14))
	if len(out.Notifications) != 0 {
		t.Fatalf("hour 14: notifications %+v, want none, also no blind alert", out.Notifications)
	}
	if _, done, p := outThings(t, out); len(done) != 1 || p[things.PlaceCode].Done != 1 {
		t.Fatalf("hour 14: done %+v and progress %+v, want repo B done", done, p)
	}
	if _, doneRows := thingState(t, o); len(doneRows) != 1 {
		t.Fatalf("hour 14: %d done rows, want repo B stored as done", len(doneRows))
	}
	st = blindState(t, o)
	if !st.LastComplete.Equal(testNow.Add(14*time.Hour)) || st.BlindAlerted {
		t.Fatalf("hour 14: alert state = %+v, want the complete scan moved and no blind alert recorded", st)
	}
	if rows := notifiedRows(t, o); len(rows) != 0 {
		t.Fatalf("notified rows = %v after the scans that tell nothing, want none", rows)
	}

	out = scanAt(t, o, 15, false)
	if got := alertKeys(out, a.FindingKeys...); !slices.Equal(got, a.FindingKeys) {
		t.Errorf("hour 15: alerts %v, want %v, which no scan told", got, a.FindingKeys)
	}
	if blindAlerts(out) != 1 {
		t.Errorf("hour 15: notifications %+v, want the blind alert that was due", out.Notifications)
	}
	for _, key := range a.FindingKeys {
		if r, ok := notifiedRows(t, o)[key]; !ok || r.Channel != finding.ChannelAlert {
			t.Errorf("hour 15: the row of %s = %+v, want one on channel %q", key, r, finding.ChannelAlert)
		}
	}
}

// TestTheFirstScanOfTheEngineNeverAlerts checks ruling R69 in a run: the
// first scan that records its notifications gives no alert and records what
// would alert on channel first, and the next scan stays quiet about it.
// Ruling R70: only a recording scan ends the first scan; a dry whole scan
// saves an output but does not. A database from before this build that has
// a saved output and a notified row gets its first scan date from the
// upgrade, so it can alert, but a KEV finding that the old rule told stays
// quiet (Review Focus 2). One with no notified row keeps its first scan
// (ruling R74).
func TestTheFirstScanOfTheEngineNeverAlerts(t *testing.T) {
	feedDir := builtFeed(t, "seq1")
	pypi, mal := resolved(t, t.TempDir()), resolved(t, layer1Code(t, "code-malicious"))
	writePillow(t, pypi)

	t.Run("a new database", func(t *testing.T) {
		o := codeOptions(t, feedDir, pypi)
		o.NoNotifyState = false
		if out := mustRun(t, o); len(out.Notifications) != 0 {
			t.Errorf("the first scan alerted: %+v", out.Notifications)
		}
		rows := notifiedRows(t, o)
		if len(rows) != 1 {
			t.Fatalf("notified rows = %v, want the pillow finding", rows)
		}
		for key, r := range rows {
			if r.Channel != finding.ChannelFirst {
				t.Errorf("row %s is on channel %q, want %q", key, r.Channel, finding.ChannelFirst)
			}
		}
		o.Now = func() time.Time { return testNow.Add(time.Hour) }
		if out := mustRun(t, o); len(out.Notifications) != 0 {
			t.Errorf("the second scan alerted about what the first scan saw: %+v", out.Notifications)
		}
		o.Folders = []string{pypi, mal}
		if out := mustRun(t, o); len(out.Notifications) != 1 || !out.Notifications[0].Malicious {
			t.Errorf("notifications = %+v, want one alert for the new malicious package", out.Notifications)
		}
	})

	t.Run("a database from before this build", func(t *testing.T) {
		o := codeOptions(t, feedDir, pypi)
		// The dry scan stores the pillow finding; the old rule told it, with
		// no channel, and saved an output.
		out := mustRun(t, o)
		if len(out.Findings) != 1 {
			t.Fatalf("findings = %v, want the pillow finding", keysOf(out.Findings))
		}
		f := out.Findings[0]
		facts, err := json.Marshal(f.Facts)
		if err != nil {
			t.Fatal(err)
		}
		if err := withDB(o, func(db *edb.DB) error {
			if err := db.SaveNotified([]edb.NotifiedRow{{Key: f.Key, VulnID: finding.NotifyID(f), Tier: f.Tier, Facts: facts, Date: testNow}}); err != nil {
				return err
			}
			return db.SaveOutput([]byte(`{}`), testNow)
		}); err != nil {
			t.Fatal(err)
		}
		backToVersion3(t, o)
		o.NoNotifyState = false
		o.Folders = []string{pypi, mal}
		got := mustRun(t, o).Notifications
		if len(got) != 1 || !got[0].Malicious {
			t.Errorf("notifications = %+v, want one alert for the malicious package and none for pillow", got)
		}
	})

	// Ruling R74: an old engine that saved an output but never told its
	// person anything has not had the first summary, so the upgrade keeps
	// its first scan and the first recording scan stays quiet.
	t.Run("a database from before this build that never notified", func(t *testing.T) {
		o := codeOptions(t, feedDir, pypi)
		mustRun(t, o)
		if err := withDB(o, func(db *edb.DB) error { return db.SaveOutput([]byte(`{}`), testNow) }); err != nil {
			t.Fatal(err)
		}
		backToVersion3(t, o)
		o.NoNotifyState = false
		o.Folders = []string{pypi, mal}
		if got := mustRun(t, o).Notifications; len(got) != 0 {
			t.Errorf("the first recording scan after the upgrade alerted: %+v", got)
		}
	})

	t.Run("a dry whole scan does not end the first scan", func(t *testing.T) {
		o := codeOptions(t, feedDir)
		o.Areas = nil
		if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: []string{pypi}}) }); err != nil {
			t.Fatal(err)
		}
		mustRun(t, o)
		if err := withDB(o, func(db *edb.DB) error {
			_, ok, err := db.LastOutput()
			if err == nil && !ok {
				err = errors.New("the dry whole scan saved no output")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		o.NoNotifyState = false
		if out := mustRun(t, o); len(out.Notifications) != 0 {
			t.Errorf("the first recording scan after a dry scan alerted: %+v", out.Notifications)
		}
	})

	// Ruling R670: a scan that keeps its state while notifications are off
	// records no row on channel first, so it must not end the first scan
	// either. The first recording scan after it is the first scan: it stays
	// quiet and records on channel first, so the first summary lists what
	// it found and the person gets no flood of alerts.
	t.Run("a scan that keeps its state does not end the first scan", func(t *testing.T) {
		o := codeOptions(t, feedDir, pypi)
		o.KeepState = true
		mustRun(t, o)
		if st := blindState(t, o); !st.FirstScan.IsZero() {
			t.Fatalf("the scan that keeps its state ended the first scan at %v", st.FirstScan)
		}
		o.NoNotifyState, o.KeepState = false, false
		o.Now = func() time.Time { return testNow.Add(time.Hour) }
		if out := mustRun(t, o); len(out.Notifications) != 0 {
			t.Errorf("the first recording scan alerted: %+v", out.Notifications)
		}
		rows := notifiedRows(t, o)
		if len(rows) != 1 {
			t.Fatalf("notified rows = %v, want the pillow finding", rows)
		}
		for key, r := range rows {
			if r.Channel != finding.ChannelFirst {
				t.Errorf("row %s is on channel %q, want %q", key, r.Channel, finding.ChannelFirst)
			}
		}
	})

	// A scan that keeps its state stores the start of a blind period while
	// no first scan is stored, so a real blind period alerts: the first
	// recording scan 12 hours or more later gives the blind alert, and
	// still no finding alert (R670). The frozen feed is 83 hours old.
	t.Run("the first recording scan after a blind period while off gives the blind alert", func(t *testing.T) {
		o := codeOptions(t, feedDir, pypi)
		o.KeepState = true
		mustRun(t, o)
		o.NoNotifyState, o.KeepState = false, false
		o.Now = func() time.Time { return testNow.Add(13 * time.Hour) }
		out := mustRun(t, o)
		if blindAlerts(out) != 1 || len(out.Notifications) != 1 {
			t.Errorf("notifications = %+v, want only the blind alert", out.Notifications)
		}
	})
}

// backToVersion3 puts the engine database of o back to schema version 3,
// which had no first scan date, so the next Open runs the version 4 upgrade
// again.
func backToVersion3(t *testing.T, o Options) {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, q := range []string{`DELETE FROM settings WHERE key = 'first_scan'`, `PRAGMA user_version = 3`} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// TestTheAgentCannotMarkWhatOnlyTheFirstScanSaw checks ruling R44 under
// ruling R69: a row on channel first was never shown, so it does not count
// as told, and the agent may not mark the finding. A finding used by
// attackers is refused anyway (ruling R72), so the rows here are the other
// members that a group alert of the first scan records (ruling R71): a
// critical exposed Chrome finding, and the critical engine finding of Arc
// on the R66 path.
func TestTheAgentCannotMarkWhatOnlyTheFirstScanSaw(t *testing.T) {
	chrome := finding.Finding{
		Key:       "vuln|Flare:macapp|chrome|/Applications/Chrome.app|120.0|CVE-1",
		Component: inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "chrome", Version: "120.0", Location: inventory.Location{Path: "/Applications/Chrome.app"}},
		Kind:      finding.KindVuln, VulnID: "CVE-1", Confidence: "certain", Exposed: true,
		Severity: feed.Severity{Level: feed.SeverityCritical}, Fix: match.Fix{Version: "121.0"},
	}
	engine := finding.Finding{
		Key: "vuln|Flare:macapp|chrome|/Applications/Arc.app|154.0.8037.98|CVE-2",
		Component: inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "chrome", Version: "154.0.8037.98",
			Location: inventory.Location{Path: "/Applications/Arc.app"}, App: &inventory.AppInfo{HostProduct: "arc"}},
		Kind: finding.KindVuln, VulnID: "CVE-2", Confidence: "not_sure", Reasons: []string{"browser_engine"}, Exposed: true,
		Severity: feed.Severity{Level: feed.SeverityCritical}, Fix: match.Fix{Version: "155.0"}, FirstSeen: testNow.Add(-time.Hour),
	}
	for _, f := range []*finding.Finding{&chrome, &engine} {
		f.Facts = finding.FactsOf(*f)
		f.Tier = finding.Tier(f.Facts)
		if f.Tier != finding.Notify && !finding.EngineDue(*f) {
			t.Fatalf("%s is not due, so a group alert would not record it", f.Key)
		}
	}
	tests := []struct {
		name     string
		f        finding.Finding
		channels []string
		refused  bool
	}{
		{"a critical exposed finding with only a first row is refused", chrome, []string{finding.ChannelFirst}, true},
		{"a critical exposed finding that the summary told may be marked", chrome, []string{finding.ChannelSummary}, false},
		{"an engine finding with only a first row is refused", engine, []string{finding.ChannelFirst}, true},
		{"an engine finding that a group alert told may be marked", engine, []string{finding.ChannelAlert}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := Options{DataDir: t.TempDir(), Now: func() time.Time { return testNow }}
			storeFinding(t, o, tt.f)
			var rows []edb.NotifiedRow
			for _, ch := range tt.channels {
				rows = append(rows, edb.NotifiedRow{Key: tt.f.Key, VulnID: finding.NotifyID(tt.f), Tier: tt.f.Tier, Facts: []byte("{}"), Date: testNow, Channel: ch})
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
	withGoogle := func(f finding.Finding) finding.Finding { f.GoogleExploited = true; return f }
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
		{"a notify finding with Apple's note is refused like KEV", finding.Finding{Component: npm, Kind: finding.KindVuln, Confidence: "certain", Tier: finding.Notify, AppleExploited: true}, []string{"ID-1"}, true},
		{"a notify finding with Google's note is refused like KEV", finding.Finding{Component: npm, Kind: finding.KindVuln, Confidence: "certain", Tier: finding.Notify, GoogleExploited: true}, []string{"ID-1"}, true},
		{"an engine finding that is due with Google's note is refused like KEV", withGoogle(arcEngineOld), []string{arcGroup}, true},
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
			Fix: match.Fix{Version: "157.0.8103.38"}, Action: finding.Action{Type: finding.ActionUpdateApp, Title: "Check Arc for an update"},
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

// TestAnOpenAlertIsRemindedOnceAndTheReminderIsRecorded checks that notify
// adds the reminder of an alert that is 3 days old, records it on channel
// reminder under its own key, and does not repeat it.
func TestAnOpenAlertIsRemindedOnceAndTheReminderIsRecorded(t *testing.T) {
	db, err := edb.Open(filepath.Join(t.TempDir(), "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	facts := finding.Facts{KEV: true, Confidence: "certain", Class: finding.ClassCode, Severity: feed.SeverityHigh}
	f := finding.Finding{
		Key:       "vuln|npm|lodash|/code/app|4.17.20|CVE-2026-1",
		Component: inventory.Component{Kind: inventory.KindPackage, Ecosystem: "npm", Name: "lodash", Version: "4.17.20", Location: inventory.Location{Path: "/code/app", Repo: "/code/app"}},
		Kind:      finding.KindVuln, VulnID: "CVE-2026-1", Summary: "Command injection in lodash",
		Severity: feed.Severity{Level: feed.SeverityHigh}, Fix: match.Fix{Version: "4.17.21"}, Facts: facts, Tier: finding.Tier(facts),
	}
	alertAt := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	body, _ := json.Marshal(facts)
	if err := db.SaveNotified([]edb.NotifiedRow{{Key: f.Key, VulnID: finding.NotifyID(f), Tier: f.Tier, Facts: body, Date: alertAt, Channel: finding.ChannelAlert}}); err != nil {
		t.Fatal(err)
	}
	now := alertAt.Add(72 * time.Hour)
	notes, err := notify(db, []finding.Finding{f}, true, false, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || !notes[0].Reminder {
		t.Fatalf("notifications = %+v, want one reminder", notes)
	}
	row, ok := storedRows(t, db)["reminder|"+f.Key]
	if !ok || row.Channel != finding.ChannelReminder || !row.Date.Equal(now) {
		t.Fatalf("reminder row = %+v, want one on channel reminder at now", row)
	}
	if again, err := notify(db, []finding.Finding{f}, true, false, now.Add(time.Hour), nil); err != nil || len(again) != 0 {
		t.Errorf("second notify = %+v, %v, want no reminder", again, err)
	}
}

func storedRows(t *testing.T, db *edb.DB) map[string]edb.NotifiedRow {
	t.Helper()
	rows, err := db.Notified()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// blindState reads the alert state of the engine database.
func blindState(t *testing.T, o Options) edb.AlertState {
	t.Helper()
	var st edb.AlertState
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		st, err = db.AlertState()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

// blindAlerts counts the "Flare cannot see" alerts of an output.
func blindAlerts(out finding.Output) (n int) {
	for _, x := range out.Notifications {
		if x.VulnID == finding.BlindVulnID {
			n++
		}
	}
	return n
}

// TestFlareCannotSeeInARun checks ruling R69 in a run. The frozen feed of
// seq 1 is 83 hours old at testNow, so Flare is blind from the first
// recording scan; the alert waits for a scan 12 hours later, comes once,
// writes no notified row and keeps the other alert state. A dry scan reads
// and writes nothing of it.
func TestFlareCannotSeeInARun(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"), resolved(t, t.TempDir()))
	o.NoNotifyState = false
	at := func(h int) { o.Now = func() time.Time { return testNow.Add(time.Duration(h) * time.Hour) } }

	if out := mustRun(t, o); blindAlerts(out) != 0 {
		t.Fatalf("first scan: %+v", out.Notifications)
	}
	st := blindState(t, o)
	if !st.BlindSince.Equal(testNow) || st.BlindAlerted || !st.LastComplete.Equal(testNow) || st.FirstScan.IsZero() {
		t.Fatalf("state after the first scan = %+v", st)
	}
	st.LastSummary = testNow.Add(-time.Hour)
	if err := withDB(o, func(db *edb.DB) error { return db.SaveAlertState(st) }); err != nil {
		t.Fatal(err)
	}

	at(11)
	if out := mustRun(t, o); blindAlerts(out) != 0 {
		t.Fatalf("after 11 hours: %+v", out.Notifications)
	}
	at(13)
	o.NoNotifyState = true
	if out := mustRun(t, o); blindAlerts(out) != 0 {
		t.Fatalf("a dry scan must not alert: %+v", out.Notifications)
	}
	if blindState(t, o).BlindAlerted {
		t.Fatal("a dry scan stored the alert")
	}
	o.NoNotifyState = false
	out := mustRun(t, o)
	if blindAlerts(out) != 1 {
		t.Fatalf("after 13 hours: %+v", out.Notifications)
	}
	if out.Banner == nil || out.Banner.Count != 1 || out.Banner.Title != out.Notifications[0].Title {
		t.Fatalf("the blind alert is the only alert, banner = %+v", out.Banner)
	}
	st = blindState(t, o)
	if !st.BlindAlerted || !st.BlindSince.Equal(testNow) || !st.LastSummary.Equal(testNow.Add(-time.Hour)) || st.FirstScan.IsZero() {
		t.Fatalf("state after the alert = %+v", st)
	}
	if rows := notifiedRows(t, o); len(rows) != 0 {
		t.Fatalf("the alert is not a finding, rows = %+v", rows)
	}
	at(14)
	if out := mustRun(t, o); blindAlerts(out) != 0 {
		t.Fatalf("the alert must come once: %+v", out.Notifications)
	}
}

// TestOnlyAFinishedScanRefreshesTheLastCompleteScan checks ruling R73 in a
// run: a recording scan in which an area failed as a whole (a folder that is
// gone) leaves the last complete scan as it was, so its age grows and the
// title names the scan. A scan whose areas all ran sets it to now, also when
// one input gave an error line (a lock file that cannot be read).
func TestOnlyAFinishedScanRefreshesTheLastCompleteScan(t *testing.T) {
	good, gone := resolved(t, t.TempDir()), filepath.Join(resolved(t, t.TempDir()), "gone")
	o := codeOptions(t, builtFeed(t, "seq1"), good)
	runFirstScan(t, o)
	old := testNow.Add(-96 * time.Hour)
	seed := edb.AlertState{FirstScan: old, LastComplete: old, BlindSince: testNow.Add(-13 * time.Hour)}
	if err := withDB(o, func(db *edb.DB) error { return db.SaveAlertState(seed) }); err != nil {
		t.Fatal(err)
	}

	o.NoNotifyState, o.Folders = false, []string{gone}
	out := mustRun(t, o)
	if len(out.Errors) == 0 {
		t.Fatal("the scan of a missing folder must have an error line")
	}
	if got := blindState(t, o).LastComplete; !got.Equal(old) {
		t.Fatalf("an incomplete scan moved LastComplete to %v", got)
	}
	var title string
	for _, n := range out.Notifications {
		if n.VulnID == finding.BlindVulnID {
			title = n.Title
		}
	}
	if title != "Flare has not finished a scan for 4 days." {
		t.Fatalf("title = %q", title)
	}

	broken := filepath.Join(good, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "package-lock.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	o.Folders = []string{good}
	if out := mustRun(t, o); len(out.Errors) != 1 {
		t.Fatalf("errors = %q, want one line for the broken lock file", out.Errors)
	}
	if got := blindState(t, o).LastComplete; !got.Equal(testNow) {
		t.Fatalf("a finished scan with one input error left LastComplete at %v", got)
	}
}

// TestABannerGroupsTheAlertsOfADryScanButIsNotSaved checks that a dry scan
// shows its banner as it shows its notifications, while the saved output
// that the agent reads has neither: they were not sent.
func TestABannerGroupsTheAlertsOfADryScanButIsNotSaved(t *testing.T) {
	pypi, mal := resolved(t, t.TempDir()), resolved(t, layer1Code(t, "code-malicious"))
	writePillow(t, pypi)
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas, o.NoNotifyState = nil, false
	folders := func(f ...string) {
		if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: f}) }); err != nil {
			t.Fatal(err)
		}
	}
	folders(pypi)
	mustRun(t, o)
	folders(pypi, mal)
	o.NoNotifyState = true
	out := mustRun(t, o)
	if len(out.Notifications) == 0 || out.Banner == nil || out.Banner.Count != len(out.Notifications) {
		t.Fatalf("notifications = %+v, banner = %+v", out.Notifications, out.Banner)
	}
	var saved []byte
	if err := withDB(o, func(db *edb.DB) (err error) { saved, _, err = db.LastOutput(); return }); err != nil {
		t.Fatal(err)
	}
	var got finding.Output
	if err := json.Unmarshal(saved, &got); err != nil {
		t.Fatal(err)
	}
	if got.Banner != nil || len(got.Notifications) != 0 {
		t.Errorf("the saved output of a dry scan has banner %+v and notifications %+v", got.Banner, got.Notifications)
	}
}
