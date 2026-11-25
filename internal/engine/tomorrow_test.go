package engine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/things"
)

// tomorrowOptions returns the options of a scan of the whole Mac whose code
// folders are the owner's stored repos, after the first scan, which never
// alerts. Only a whole scan saves the output that Tomorrow reads.
func tomorrowOptions(t *testing.T, repos ...string) Options {
	t.Helper()
	o := codeOptions(t, builtFeed(t, "seq1"))
	runFirstScan(t, o)
	o.Folders, o.Areas, o.NoNotifyState = nil, nil, false
	saveFolders(t, o, repos...)
	return o
}

// scanAt runs one scan at testNow plus h hours; dry is a scan that records
// nothing (Options.NoNotifyState).
func scanAt(t *testing.T, o Options, h int, dry bool) finding.Output {
	t.Helper()
	o = at(o, h)
	o.NoNotifyState = dry
	return mustRun(t, o)
}

// markAt presses "Tomorrow" on a thing at testNow plus h hours, until testNow
// plus until hours.
func markAt(t *testing.T, o Options, h int, id string, until int) {
	t.Helper()
	if err := Tomorrow(at(o, h), id, testNow.Add(time.Duration(until)*time.Hour)); err != nil {
		t.Fatalf("Tomorrow: %v", err)
	}
}

// repoThing returns the thing of the repo in the output.
func repoThing(t *testing.T, out finding.Output, repo string) things.Thing {
	t.Helper()
	list, _, _ := outThings(t, out)
	for _, th := range list {
		if th.Kind == things.KindRepo && th.Location == repo {
			return th
		}
	}
	t.Fatalf("no thing of %s in %+v", repo, list)
	return things.Thing{}
}

// alertKeys returns the finding keys of the alerts of an output that are
// about the given keys, sorted. The blind alert of ruling R69 is about no
// finding, so the age of the frozen feed cannot change the result.
func alertKeys(out finding.Output, keys ...string) []string {
	var got []string
	for _, n := range out.Notifications {
		for _, k := range n.FindingKeys {
			if slices.Contains(keys, k) {
				got = append(got, k)
			}
		}
	}
	slices.Sort(got)
	return got
}

// tomorrows reads the stored "Tomorrow" marks.
func tomorrows(t *testing.T, o Options) map[string]edb.TomorrowRow {
	t.Helper()
	var rows map[string]edb.TomorrowRow
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		rows, err = db.Tomorrows()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return rows
}

// changeMarkFacts changes the facts that a mark stored, as if the thing had
// them when the owner pressed "Tomorrow".
func changeMarkFacts(t *testing.T, o Options, id string, change func(map[string]finding.Sent)) {
	t.Helper()
	if err := withDB(o, func(db *edb.DB) error {
		rows, err := db.Tomorrows()
		if err != nil {
			return err
		}
		row := rows[id]
		var facts map[string]finding.Sent
		if err := json.Unmarshal(row.Facts, &facts); err != nil {
			return err
		}
		change(facts)
		if row.Facts, err = json.Marshal(facts); err != nil {
			return err
		}
		return db.SetTomorrow(row)
	}); err != nil {
		t.Fatal(err)
	}
}

// pillowAlertedAndMarked gives a repo whose pillow finding alerted at hour 1
// and whose thing the owner then put aside until hour until.
func pillowAlertedAndMarked(t *testing.T, until int) (Options, things.Thing) {
	t.Helper()
	repo := resolved(t, t.TempDir())
	writePillow(t, repo)
	o := tomorrowOptions(t, repo)
	out := scanAt(t, o, 1, false)
	th := repoThing(t, out, repo)
	if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
		t.Fatalf("alert keys at hour 1 = %v, want %v", got, th.FindingKeys)
	}
	markAt(t, o, 1, th.ID, until)
	return o, th
}

func TestATomorrowMarkHidesTheThingFromAlertsUntilItEnds(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writePillow(t, repo)
	o := tomorrowOptions(t, repo)
	// A dry scan saves the output and records nothing, so the alert is
	// still to come when the owner presses "Tomorrow".
	th := repoThing(t, scanAt(t, o, 1, true), repo)
	markAt(t, o, 1, th.ID, 10)

	for _, h := range []int{2, 9} {
		out := scanAt(t, o, h, false)
		if got := alertKeys(out, th.FindingKeys...); len(got) != 0 {
			t.Errorf("hour %d: alerts %v, want none while the mark holds", h, got)
		}
		got := repoThing(t, out, repo)
		if got.TomorrowUntil == nil || !got.TomorrowUntil.Equal(testNow.Add(10*time.Hour)) {
			t.Errorf("hour %d: tomorrow_until = %v, want hour 10", h, got.TomorrowUntil)
		}
		if _, _, p := outThings(t, out); p[things.PlaceCode].Left != 0 {
			t.Errorf("hour %d: progress = %+v, want no code thing left for today", h, p)
		}
		// No row is recorded for a finding put aside, so the next summary
		// and the alert after the mark still have it.
		for _, key := range th.FindingKeys {
			if _, ok := notifiedRows(t, o)[key]; ok {
				t.Errorf("hour %d: %s has a notified row while the mark holds", h, key)
			}
		}
	}

	out := scanAt(t, o, 10, false)
	if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
		t.Errorf("hour 10: alerts %v, want %v when the mark ends", got, th.FindingKeys)
	}
	if got := repoThing(t, out, repo); got.TomorrowUntil != nil {
		t.Errorf("hour 10: tomorrow_until = %v, want none", got.TomorrowUntil)
	}
	if rows := tomorrows(t, o); len(rows) != 0 {
		t.Errorf("marks = %v after the end, want none", rows)
	}
	if got := alertKeys(scanAt(t, o, 11, false), th.FindingKeys...); len(got) != 0 {
		t.Errorf("hour 11: alerts %v, want none after the alert was sent", got)
	}
}

func TestWhenTheMarkEndsTheAlertComesAgain(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writePillow(t, repo)
	o := tomorrowOptions(t, repo)
	out := scanAt(t, o, 1, false)
	th := repoThing(t, out, repo)
	if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
		t.Fatalf("alert keys at hour 1 = %v, want %v", got, th.FindingKeys)
	}
	// The mark lasts past the 72 hours of the reminder, so the reminder
	// must wait for it too. A mark lasts at most 48 hours, so it is pressed
	// a day and a half after the alert.
	markAt(t, o, 40, th.ID, 80)
	if got := alertKeys(scanAt(t, o, 75, false), th.FindingKeys...); len(got) != 0 {
		t.Errorf("hour 75: alerts %v, want no alert and no reminder while the mark holds", got)
	}
	out = scanAt(t, o, 80, false)
	if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
		t.Fatalf("hour 80: alerts %v, want %v again", got, th.FindingKeys)
	}
	for _, n := range out.Notifications {
		if n.Reminder {
			t.Errorf("hour 80: %+v is a reminder, want the alert itself", n)
		}
	}
}

func TestPressingTomorrowEachDayAlertsEachDay(t *testing.T) {
	o, th := pillowAlertedAndMarked(t, 24)
	for _, day := range []struct{ quiet, end, next int }{{12, 24, 48}, {36, 48, 72}} {
		if got := alertKeys(scanAt(t, o, day.quiet, false), th.FindingKeys...); len(got) != 0 {
			t.Errorf("hour %d: alerts %v, want none", day.quiet, got)
		}
		if got := alertKeys(scanAt(t, o, day.end, false), th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
			t.Errorf("hour %d: alerts %v, want %v", day.end, got, th.FindingKeys)
		}
		markAt(t, o, day.end, th.ID, day.next)
	}
}

func TestAMoreUrgentFindingEndsTheMarkAtOnce(t *testing.T) {
	o, th := pillowAlertedAndMarked(t, 48)
	// At the mark the finding was not in KEV and only a top finding; now it
	// is in KEV, which is more urgent.
	changeMarkFacts(t, o, th.ID, func(m map[string]finding.Sent) {
		for k, s := range m {
			s.Tier, s.Facts.KEV = finding.Top, false
			m[k] = s
		}
	})
	out := scanAt(t, o, 2, false)
	if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
		t.Errorf("alerts %v, want %v at once", got, th.FindingKeys)
	}
	if got := repoThing(t, out, th.Location); got.TomorrowUntil != nil {
		t.Errorf("tomorrow_until = %v, want none", got.TomorrowUntil)
	}
	if rows := tomorrows(t, o); len(rows) != 0 {
		t.Errorf("marks = %v, want the mark ended", rows)
	}
}

func TestAFixThatComesEndsTheMark(t *testing.T) {
	o, th := pillowAlertedAndMarked(t, 48)
	// At the mark the finding had no fix; the feed has one now.
	changeMarkFacts(t, o, th.ID, func(m map[string]finding.Sent) {
		for k, s := range m {
			s.Facts.NoFix = true
			m[k] = s
		}
	})
	out := scanAt(t, o, 2, false)
	if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
		t.Errorf("alerts %v, want %v at once", got, th.FindingKeys)
	}
	if rows := tomorrows(t, o); len(rows) != 0 {
		t.Errorf("marks = %v, want the mark ended", rows)
	}
}

// TestAMarkWhoseEndCannotBeReadEnds checks ruling R103: a mark whose end
// time cannot be read must not stop the scan, and must not hide the thing
// without proof, so it ends and the alert comes again.
func TestAMarkWhoseEndCannotBeReadEnds(t *testing.T) {
	o, th := pillowAlertedAndMarked(t, 48)
	execDB(t, o, `UPDATE things_tomorrow SET until = 'soon' WHERE thing_id = ?`, th.ID)
	out := scanAt(t, o, 2, false)
	if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
		t.Errorf("alerts %v, want %v again", got, th.FindingKeys)
	}
	if rows := tomorrows(t, o); len(rows) != 0 {
		t.Errorf("marks = %v, want the mark ended", rows)
	}
}

// TestAMarkOnOneRepoDoesNotSilenceTheSameCVEInAnotherRepo pins Review Focus
// 4: two repos with the same CVE share one notify ID (ruling R28), and a
// mark on one must leave the alert of the other.
func TestAMarkOnOneRepoDoesNotSilenceTheSameCVEInAnotherRepo(t *testing.T) {
	repoA, repoB := resolved(t, t.TempDir()), resolved(t, t.TempDir())
	writePillow(t, repoA)
	writePillow(t, repoB)
	o := tomorrowOptions(t, repoA, repoB)
	out := scanAt(t, o, 1, true)
	a, b := repoThing(t, out, repoA), repoThing(t, out, repoB)
	markAt(t, o, 1, a.ID, 48)

	both := append(slices.Clone(a.FindingKeys), b.FindingKeys...)
	if got := alertKeys(scanAt(t, o, 2, false), both...); !slices.Equal(got, b.FindingKeys) {
		t.Errorf("hour 2: alerts %v, want only repo B's %v", got, b.FindingKeys)
	}
	// The CVE was told through repo B, and repo A's alert still comes back
	// when its mark ends.
	if got := alertKeys(scanAt(t, o, 48, false), both...); !slices.Equal(got, a.FindingKeys) {
		t.Errorf("hour 48: alerts %v, want only repo A's %v", got, a.FindingKeys)
	}
}

// TestADryScanAfterTheEndDoesNotEndTheMark pins Review Focus 5: only a
// recording scan ends a mark, or the alert would never come. A scan that
// keeps its state while notifications are off shows no alert, so it leaves
// the mark too (R670).
func TestADryScanAfterTheEndDoesNotEndTheMark(t *testing.T) {
	tests := []struct {
		name      string
		keepState bool
		shows     bool // the scan shows the alert of the ended mark
	}{
		{"a dry scan", false, true},
		{"a scan that keeps its state", true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o, th := pillowAlertedAndMarked(t, 10)
			before := notifiedRows(t, o)
			quiet := at(o, 11)
			quiet.NoNotifyState, quiet.KeepState = true, tc.keepState
			out := mustRun(t, quiet)
			want := th.FindingKeys
			if !tc.shows {
				want = nil
			}
			if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, want) {
				t.Errorf("first scan after the end: alerts %v, want %v", got, want)
			}
			if _, ok := tomorrows(t, o)[th.ID]; !ok {
				t.Fatal("the scan ended the mark")
			}
			for _, key := range th.FindingKeys {
				if !notifiedRows(t, o)[key].Date.Equal(before[key].Date) {
					t.Errorf("the scan recorded a row for %s", key)
				}
			}
			if got := alertKeys(scanAt(t, o, 12, false), th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
				t.Errorf("recording scan: alerts %v, want %v", got, th.FindingKeys)
			}
			if rows := tomorrows(t, o); len(rows) != 0 {
				t.Errorf("marks = %v after the recording scan, want none", rows)
			}
		})
	}
}

func TestADoneThingTakesItsTomorrowMarkWithIt(t *testing.T) {
	o, th := pillowAlertedAndMarked(t, 48)
	if err := os.Remove(filepath.Join(th.Location, "requirements.txt")); err != nil {
		t.Fatal(err)
	}
	_, done, _ := outThings(t, scanAt(t, o, 2, false))
	if len(done) != 1 || done[0].ID != th.ID {
		t.Fatalf("done = %+v, want the repo", done)
	}
	if rows := tomorrows(t, o); len(rows) != 0 {
		t.Errorf("marks = %v, want the mark gone with the done thing", rows)
	}
}

// TestTheMarkOfAThingThatWasNotCheckedStaysAsItIs checks a kept thing: a
// repo whose only lock file cannot be read has no findings in the scan, so
// the scan has no facts to end its mark with. The mark neither ends nor is
// deleted, and the thing shows TomorrowUntil only while the end time has
// not come.
func TestTheMarkOfAThingThatWasNotCheckedStaysAsItIs(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	o := tomorrowOptions(t, repo)
	th := repoThing(t, scanAt(t, o, 1, false), repo)
	markAt(t, o, 1, th.ID, 10)
	if err := os.WriteFile(filepath.Join(repo, "package-lock.json"), []byte(`{"lockfileVersion":3,"packages":{`), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		h         int
		wantUntil bool
	}{{2, true}, {11, false}} {
		got := repoThing(t, scanAt(t, o, step.h, false), repo)
		if got.NotChecked == "" {
			t.Fatalf("hour %d: repo = %+v, want it kept as not checked", step.h, got)
		}
		if (got.TomorrowUntil != nil) != step.wantUntil {
			t.Errorf("hour %d: tomorrow_until = %v, want set %v", step.h, got.TomorrowUntil, step.wantUntil)
		}
		if _, ok := tomorrows(t, o)[th.ID]; !ok {
			t.Errorf("hour %d: the mark is gone, want it kept until a scan sees the repo", step.h)
		}
	}
}

// TestATomorrowMarkEndsEarlyOnANewFindingOnlyWhenItIsWorse checks the end
// rule as a scan applies it to the stored facts of a mark. The branches of
// one finding are in finding.EndsTomorrow; these rows are the ones that
// pass through the stored JSON.
func TestATomorrowMarkEndsEarlyOnANewFindingOnlyWhenItIsWorse(t *testing.T) {
	now := testNow
	c := lockPkg("/code/app/package-lock.json")
	id, _, _ := things.ID(c)
	// A KEV finding with a fix alerts, so only the notify ID keeps a new
	// key of the same CVE from ending the mark.
	top := finding.Facts{Confidence: "certain", Class: finding.ClassCode, Severity: feed.SeverityHigh, KEV: true}
	f := func(key, vuln, tier string) finding.Finding {
		return finding.Finding{Key: key, VulnID: vuln, Component: c, Tier: tier, Facts: top}
	}
	// The mark stored CVE-1 under the key of left-pad 1.0.0. Its notify ID
	// is the CVE (ruling R28).
	raw, err := json.Marshal(map[string]finding.Sent{"k-1.0.0": {VulnID: "CVE-1", Tier: finding.Top, Facts: top}})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		facts []byte
		fs    []finding.Finding
		want  bool
	}{
		{"the same CVE under a new key with the same facts holds", raw, []finding.Finding{f("k-1.0.1", "CVE-1", finding.Top)}, false},
		{"a new vulnerability at a higher tier ends it", raw, []finding.Finding{f("k-1.0.0", "CVE-1", finding.Top), f("k-1.0.0-2", "CVE-2", finding.Notify)}, true},
		{"facts that cannot be read end it", []byte("{"), []finding.Finding{f("k-1.0.0", "CVE-1", finding.Top)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			marks := map[string]edb.TomorrowRow{id: {ThingID: id, Until: now.Add(time.Hour), Facts: tt.facts}}
			_, ended := decideTomorrows(marks, tt.fs, now)
			if ended[id] != tt.want {
				t.Errorf("ended = %v, want %v", ended[id], tt.want)
			}
		})
	}
}

func TestTheSummaryLeavesOutAMarkedThing(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	f := seedCriticalApp(t, dir, now.Add(-time.Hour))
	seedFirstRow(t, dir, f, now.Add(-time.Hour))
	id, _, _ := things.ID(f.Component)
	o := Options{DataDir: dir, Now: func() time.Time { return now }}
	if err := Tomorrow(o, id, now.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}

	s, err := Summary(o, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.New) != 0 || s.Open != 0 {
		t.Errorf("summary = %+v while the mark holds, want the app left out", s)
	}
	if row := notifiedRows(t, o)[f.Key]; row.Channel != finding.ChannelFirst {
		t.Errorf("row = %+v, want only the first scan's row for the app put aside", row)
	}
	s, err = Summary(o, false, now.Add(10*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.New) != 1 || !slices.Equal(s.New[0].FindingKeys, []string{f.Key}) {
		t.Errorf("summary = %+v at the end of the mark, want the app as new", s)
	}
}

func TestTomorrowRefusesAnUnknownThingOrABadTime(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	f := seedCriticalApp(t, dir, now.Add(-time.Hour))
	id, _, _ := things.ID(f.Component)
	o := Options{DataDir: dir, Now: func() time.Time { return now }}
	noOutput := t.TempDir()
	db, err := edb.Open(filepath.Join(noOutput, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	tests := []struct {
		name  string
		clear bool // the row calls ClearTomorrow, not Tomorrow
		o     Options
		id    string
		until time.Time
		want  error
	}{
		{"an ID that the saved scan does not have", false, o, "app|nothing", now.Add(time.Hour), ErrBadOptions},
		{"an end time that is now", false, o, id, now, ErrBadOptions},
		{"an end time in the past", false, o, id, now.Add(-time.Hour), ErrBadOptions},
		{"an end time more than 48 hours after now", false, o, id, now.Add(48*time.Hour + time.Second), ErrBadOptions},
		{"a data folder with no scan", false, Options{DataDir: t.TempDir(), Now: o.Now}, id, now.Add(time.Hour), ErrNoScan},
		{"a clear on a data folder with no scan", true, Options{DataDir: t.TempDir(), Now: o.Now}, id, time.Time{}, ErrNoScan},
		{"a database with no saved output", false, Options{DataDir: noOutput, Now: o.Now}, id, now.Add(time.Hour), ErrNoScan},
		{"an end time 48 hours after now", false, o, id, now.Add(48 * time.Hour), nil},
		{"a thing of the saved scan and a later time", false, o, id, now.Add(time.Hour), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var err error
			if tt.clear {
				err = ClearTomorrow(tt.o, tt.id)
			} else {
				err = Tomorrow(tt.o, tt.id, tt.until)
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			// A wrong data folder must not get an empty database.
			if errors.Is(tt.want, ErrNoScan) && tt.o.DataDir != noOutput {
				if _, err := os.Stat(filepath.Join(tt.o.DataDir, "engine.db")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("engine.db in %s: %v, want none", tt.o.DataDir, err)
				}
			}
		})
	}
	// The mark keeps the tier and facts of the finding, which a later scan
	// compares with.
	row, ok := tomorrows(t, o)[id]
	var facts map[string]finding.Sent
	if !ok || json.Unmarshal(row.Facts, &facts) != nil || facts[f.Key].Tier != finding.Notify || facts[f.Key].Facts != f.Facts ||
		facts[f.Key].VulnID != finding.NotifyID(f) {
		t.Errorf("mark = %+v (facts %+v), want the finding's notify ID, tier and facts", row, facts)
	}
	if err := ClearTomorrow(o, id); err != nil {
		t.Fatal(err)
	}
	if rows := tomorrows(t, o); len(rows) != 0 {
		t.Errorf("marks = %v after ClearTomorrow, want none", rows)
	}
}

// TestAMarkThatEndsWhileDockerIsOffAlertsWhenDockerComesBack checks ruling
// R100: a mark whose end time passes while Flare cannot see the thing stays
// until a scan sees it, also after the 7 days of Cleanup. If Cleanup deleted
// it, the alert put aside would never come again, because its notified row
// keeps it quiet.
func TestAMarkThatEndsWhileDockerIsOffAlertsWhenDockerComesBack(t *testing.T) {
	dir := filepath.Join(resolved(t, t.TempDir()), "image")
	writeAlpineImage(t, dir)
	// A container uses the image, so its flaw may alert (R558).
	running := &fakeDocker{
		images:     []docker.Image{{ID: "sha256:a", Digest: "sha256:da", Tags: []string{"web:1"}}},
		fs:         map[string]string{"sha256:a": dir},
		containers: []docker.Container{{Name: "web", State: "running", ImageRef: "web:1", ImageID: "sha256:a"}},
	}
	o := tomorrowOptions(t)
	o.Docker = running.connect
	out := scanAt(t, o, 1, false)
	th := thingOfKind(t, mustThings(t, out), things.KindDockerEntry)
	if got := alertKeys(out, th.FindingKeys...); len(got) == 0 || !slices.Equal(got, th.FindingKeys) {
		t.Fatalf("alert keys at hour 1 = %v, want %v", got, th.FindingKeys)
	}
	markAt(t, o, 1, th.ID, 10)

	// Docker stops before the end of the mark and stays off for more than a
	// week after it. The last scan is a whole recording scan, so it runs
	// Cleanup.
	o.Docker = dockerStopped
	for _, h := range []int{2, 10 + 7*24 + 1} {
		got := thingOfKind(t, mustThings(t, scanAt(t, o, h, false)), things.KindDockerEntry)
		if got.NotChecked != inventory.ReasonDockerNotRunning {
			t.Fatalf("hour %d: image = %+v, want it kept as not checked", h, got)
		}
	}
	if _, ok := tomorrows(t, o)[th.ID]; !ok {
		t.Fatal("Cleanup deleted the mark of a thing that no scan saw since its end")
	}

	o.Docker = running.connect
	out = scanAt(t, o, 10+7*24+2, false)
	if got := alertKeys(out, th.FindingKeys...); !slices.Equal(got, th.FindingKeys) {
		t.Errorf("alerts when Docker is back = %v, want %v again", got, th.FindingKeys)
	}
	if rows := tomorrows(t, o); len(rows) != 0 {
		t.Errorf("marks = %v, want the mark ended", rows)
	}
}

// writeAlpineImage writes the file system of an Alpine 3.20 image with musl
// 1.2.5-r0. The frozen feed has a record for it that is in KEV and has a
// fix, so its finding alerts (ruling R69).
func writeAlpineImage(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"etc/os-release":       "ID=alpine\nVERSION_ID=3.20.3\n",
		"lib/apk/db/installed": "P:musl\nV:1.2.5-r0\nA:aarch64\n",
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// mustThings returns the things of an output.
func mustThings(t *testing.T, out finding.Output) []things.Thing {
	t.Helper()
	list, _, _ := outThings(t, out)
	return list
}
