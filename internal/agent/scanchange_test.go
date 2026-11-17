package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/things"
)

// writeChrome writes Google Chrome 100.0.4896.60 into the Applications folder
// of root. The test feed has two Chrome records that affect it, so a scan
// makes one app update of two findings.
func writeChrome(t *testing.T, root string) string {
	t.Helper()
	app := filepath.Join(root, "Applications", "Google Chrome.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
		`<key>CFBundleIdentifier</key><string>com.google.Chrome</string>` +
		`<key>CFBundleShortVersionString</key><string>100.0.4896.60</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	return app
}

// doneItem is a done update as the agent reads it.
type doneItem struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Place        string    `json:"place"`
	DoneAt       time.Time `json:"done_at"`
	FindingCount int       `json:"finding_count"`
	NotRecorded  bool      `json:"not_recorded"`
}

// TestADoneUpdateSaysWhetherItsTimeIsRecorded follows dry run 4 (P4): the
// agent fixed an update, called flare_scan twice and saw done_at move, and
// flare_update on the done ID said that the scan had no such update. A scan
// of flare_scan records no done row (R39, R70), so its done time is its own until
// a scan that records stores the row; the answers must say so, and the time of
// the recording scan must then stay.
func TestADoneUpdateSaysWhetherItsTimeIsRecorded(t *testing.T) {
	now := testNow
	o := testOptions(t)
	o.Now = func() time.Time { return now }
	app := writeChrome(t, o.Root)
	enable(t, o)
	c := startServer(t, o)

	// With no saved scan before it, flare_scan has nothing to compare.
	if r := c.tool("flare_scan", nil); r.isError || r.body["since_last_scan"] != nil {
		t.Fatalf("the first flare_scan: error %v, since_last_scan %s; want an answer with no change", r.isError, r.body["since_last_scan"])
	}
	// The owner's scan records the update.
	now = testNow.Add(time.Hour)
	if _, _, err := engine.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	var chromeID string
	var chromeKeys []string
	var list []struct {
		ID          string   `json:"id"`
		Kind        string   `json:"kind"`
		FindingKeys []string `json:"finding_keys"`
	}
	if err := json.Unmarshal(lastOutput(t, o).Things, &list); err != nil {
		t.Fatal(err)
	}
	for _, th := range list {
		if th.Kind == things.KindApp {
			chromeID, chromeKeys = th.ID, th.FindingKeys
		}
	}
	if chromeID == "" || len(chromeKeys) == 0 {
		t.Fatalf("the recording scan has no Chrome update with findings: %+v", list)
	}

	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	doneOfUpdates := func(step string) (doneItem, bool) {
		t.Helper()
		r := c.tool("flare_updates", nil)
		var done []doneItem
		decode(t, r, "done", &done)
		if len(done) != 1 || done[0].ID != chromeID {
			t.Fatalf("%s: done = %+v, want the Chrome update", step, done)
		}
		_, note := r.body["done_note"]
		return done[0], note
	}
	// Two agent scans each find the update done at their own time and say
	// that the time is not recorded.
	for h := 2; h <= 3; h++ {
		now = testNow.Add(time.Duration(h) * time.Hour)
		r := c.tool("flare_scan", nil)
		if r.isError {
			t.Fatalf("flare_scan: %s", r.body["error"])
		}
		if h == 2 {
			var ch scanChange
			decode(t, r, "since_last_scan", &ch)
			want := []leftUpdate{{ID: chromeID, FindingCount: len(chromeKeys), Done: true}}
			if !slices.Equal(ch.UpdatesLeft, want) || ch.FindingsLeft != len(chromeKeys) || !ch.Since.Equal(testNow.Add(time.Hour)) {
				t.Errorf("since_last_scan = %+v, want the Chrome update left, done, with %d findings, since the recording scan", ch, len(chromeKeys))
			}
		}
		d, note := doneOfUpdates(fmt.Sprintf("agent scan %d", h))
		if !d.DoneAt.Equal(now) || !d.NotRecorded || !note || d.FindingCount != len(chromeKeys) {
			t.Errorf("agent scan %d: done %+v, done_note %v; want done at %v, not recorded, a note, %d findings", h, d, note, now, len(chromeKeys))
		}
	}

	// The owner's scan records the row, and later agent scans keep its time.
	recorded := testNow.Add(4 * time.Hour)
	now = recorded
	if _, _, err := engine.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	now = testNow.Add(5 * time.Hour)
	if r := c.tool("flare_scan", nil); r.isError {
		t.Fatalf("flare_scan: %s", r.body["error"])
	}
	if d, note := doneOfUpdates("after the recording scan"); !d.DoneAt.Equal(recorded) || d.NotRecorded || note {
		t.Errorf("after the recording scan: done %+v, done_note %v; want done at %v, recorded, no note", d, note, recorded)
	}

	// flare_update on the done ID says that it is done, with no actions and
	// no findings, in place of not_found.
	r := c.tool("flare_update", map[string]any{"update_id": chromeID})
	if r.isError {
		t.Fatalf("flare_update of the done update: %s (%s)", r.body["error"], r.code())
	}
	var d doneItem
	decode(t, r, "done_update", &d)
	if d.ID != chromeID || !d.DoneAt.Equal(recorded) || d.FindingCount != len(chromeKeys) || d.Place != things.PlaceMac || d.Name == "" {
		t.Errorf("done_update = %+v, want the Chrome update done at %v with %d findings", d, recorded, len(chromeKeys))
	}
	for _, field := range []string{"update", "findings", "actions", "steps"} {
		if _, ok := r.body[field]; ok {
			t.Errorf("the answer for a done update has %s, which reads as an open update", field)
		}
	}
}

// TestFlareUpdateFindsADoneUpdateThatTheSavedScanNoLongerLists checks the
// done rows of the database: after a daily summary the saved scan lists only
// the updates done since then, while the row stays for 7 days.
func TestFlareUpdateFindsADoneUpdateThatTheSavedScanNoLongerLists(t *testing.T) {
	o := testOptions(t)
	app := writeChrome(t, o.Root)
	enable(t, o)
	if _, _, err := engine.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	doneAt := testNow.Add(time.Hour)
	o.Now = func() time.Time { return doneAt }
	if _, _, err := engine.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	out := lastOutput(t, o)
	var done []doneItem
	if err := json.Unmarshal(out.Done, &done); err != nil || len(done) != 1 {
		t.Fatalf("done = %s (%v), want the Chrome update", out.Done, err)
	}
	id := done[0].ID
	// The saved scan after the summary lists no done update.
	out.Done = json.RawMessage(`[]`)
	saveOutput(t, o, out)

	c := startServer(t, o)
	r := c.tool("flare_update", map[string]any{"update_id": id})
	var d doneItem
	decode(t, r, "done_update", &d)
	if d.ID != id || !d.DoneAt.Equal(doneAt) || d.FindingCount != done[0].FindingCount || d.NotRecorded {
		t.Errorf("done_update = %+v, want %+v from the done row", d, done[0])
	}
	if r := c.tool("flare_update", map[string]any{"update_id": "app|/Applications/Nothing.app"}); r.code() != codeNotFound {
		t.Errorf("an ID that is neither open nor done: code %q, want %s", r.code(), codeNotFound)
	}
}

// TestTheScanChangeCountsWhatLeftOutsideTheUpdates is the 19 versus 21 of dry
// run 4 (P4): the done update had 19 findings while 21 left, because the fix
// also removed findings of tier hidden, which no update shows. The change
// must count them, so that the numbers add up.
func TestTheScanChangeCountsWhatLeftOutsideTheUpdates(t *testing.T) {
	before := testNow
	after := testNow.Add(time.Hour)
	shown := []finding.Finding{
		depFinding("/code/a", "alpha", "CVE-2026-0001", finding.Notify, feed.SeverityCritical),
		depFinding("/code/a", "pkg1", "CVE-2026-0101", finding.List, feed.SeverityMedium),
		depFinding("/code/a", "pkg2", "CVE-2026-0102", finding.List, feed.SeverityMedium),
	}
	hidden := []finding.Finding{
		depFinding("/code/a", "pkg3", "CVE-2026-0103", finding.Hidden, feed.SeverityLow),
		depFinding("/code/a", "pkg4", "CVE-2026-0104", finding.Hidden, feed.SeverityLow),
	}
	other := depFinding("/code/b", "beta", "CVE-2026-0002", finding.Top, feed.SeverityHigh)
	// moved is the update of repo a under another ID with the same keys:
	// the group is never part of a finding key (R436).
	moved := slices.Clone(shown)
	for i := range moved {
		moved[i].Component.Location.Group = "/code/a/proj"
	}
	doneA := []things.Done{{ID: "repo|/code/a", Name: "a", Place: things.PlaceCode, Kind: things.KindRepo, When: things.Today, DoneAt: after, FindingCount: 3}}
	// An update of repo a that was done earlier today, came back and left
	// again with no fix this time: its old done row is not this scan's.
	doneEarlier := []things.Done{{ID: "repo|/code/a", Name: "a", Place: things.PlaceCode, Kind: things.KindRepo, When: things.Today, DoneAt: before.Add(-time.Hour), FindingCount: 3}}
	join := func(lists ...[]finding.Finding) []finding.Finding { return slices.Concat(lists...) }

	web := []finding.Finding{
		dockerFinding("web:1", "CVE-2026-0201", finding.Top, feed.SeverityHigh),
		dockerFinding("web:1", "CVE-2026-0202", finding.List, feed.SeverityMedium),
	}
	doneWeb := []things.Done{{ID: "docker|containers|web", Name: "web", Place: things.PlaceMac, Kind: things.KindDockerEntry, When: things.ThisWeek, DoneAt: after, FindingCount: 2}}

	tests := []struct {
		name                    string
		before, after           []finding.Finding
		markedBefore, markedNow []finding.Finding
		done                    []things.Done
		notChecked, entryBefore bool
		want                    scanChange
	}{
		{name: "a fix that also removes hidden findings of the repo",
			before: join(shown, hidden, []finding.Finding{other}), after: []finding.Finding{other}, done: doneA,
			want: scanChange{FindingsLeft: 5, UpdatesLeft: []leftUpdate{{ID: "repo|/code/a", FindingCount: 3, Done: true}}, LeftOutsideUpdates: 2}},
		{name: "a flaw fixed in an update that stays",
			before: join(shown, []finding.Finding{other}), after: join(shown[:2], []finding.Finding{other}),
			want: scanChange{FindingsLeft: 1, UpdatesLeft: []leftUpdate{}, LeftInOpenUpdates: 1}},
		{name: "an update under a new ID left with no fix",
			before: join(shown, []finding.Finding{other}), after: join(moved, []finding.Finding{other}),
			want: scanChange{UpdatesLeft: []leftUpdate{{ID: "repo|/code/a", FindingCount: 3}}, UpdatesCame: 1}},
		{name: "an update that an earlier scan found done left again with no fix",
			before: join(shown, []finding.Finding{other}), after: join(moved, []finding.Finding{other}), done: doneEarlier,
			want: scanChange{UpdatesLeft: []leftUpdate{{ID: "repo|/code/a", FindingCount: 3}}, UpdatesCame: 1}},
		{name: "an update that the scan could not check stays with its findings gone",
			before: join(shown, []finding.Finding{other}), after: []finding.Finding{other}, notChecked: true,
			want: scanChange{UpdatesLeft: []leftUpdate{}, NotCheckedGone: 3}},
		{name: "a hidden finding of a place that the scan could not check is not left",
			before: join(shown, hidden, []finding.Finding{other}), after: []finding.Finding{other}, notChecked: true,
			want: scanChange{UpdatesLeft: []leftUpdate{}, NotCheckedGone: 5}},
		{name: "findings that are marked now did not leave",
			before: join(shown, []finding.Finding{other}), after: []finding.Finding{other}, markedNow: shown,
			want: scanChange{UpdatesLeft: []leftUpdate{{ID: "repo|/code/a", FindingCount: 3}}, Marked: 3}},
		{name: "marked findings that are back did not come",
			before: []finding.Finding{other}, markedBefore: shown, after: join(shown, []finding.Finding{other}),
			want: scanChange{UpdatesLeft: []leftUpdate{}, UpdatesCame: 1, Unmarked: 3}},
		{name: "a Docker entry that is done",
			before: []finding.Finding{other}, entryBefore: true, after: []finding.Finding{other}, done: doneWeb,
			want: scanChange{FindingsLeft: 2, UpdatesLeft: []leftUpdate{{ID: "docker|containers|web", FindingCount: 2, Done: true}}}},
		{name: "a hidden finding and an update came",
			before: []finding.Finding{other}, after: join(shown, hidden[:1], []finding.Finding{other}),
			want: scanChange{FindingsCame: 4, UpdatesLeft: []leftUpdate{}, UpdatesCame: 1, CameOutsideUpdates: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, a := outputOf(t, tt.before, before), outputOf(t, tt.after, after)
			b.Marked, a.Marked = tt.markedBefore, tt.markedNow
			if tt.entryBefore {
				withEntry(t, &b, "docker|containers|web", web)
			}
			if tt.notChecked {
				a.Things = keptNotChecked(t, b, "repo|/code/a", a)
			}
			var err error
			if a.Done, err = json.Marshal(tt.done); err != nil {
				t.Fatal(err)
			}
			got, err := scanChangeOf(b, a)
			if err != nil {
				t.Fatal(err)
			}
			tt.want.Since = before
			if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", tt.want) {
				t.Errorf("change = %+v\nwant     %+v", got, tt.want)
			}
			// The counts add up to the change of flare_status findings: every
			// finding that is gone is marked, not checked, or left in an
			// update that left, in an update that stays, or in no update.
			inLeft := 0
			flat, err := flattenRaw(mustThings(t, b))
			if err != nil {
				t.Fatal(err)
			}
			byKey := thingOfKeys(flat)
			gone := map[string]bool{}
			for _, u := range got.UpdatesLeft {
				gone[u.ID] = true
			}
			afterKeys := keySet(slices.Concat(a.Findings, a.Marked))
			for _, f := range b.Findings {
				if !afterKeys[f.Key] && gone[byKey[f.Key]] {
					inLeft++
				}
			}
			if len(b.Findings)-len(a.Findings) != inLeft+got.LeftInOpenUpdates+got.LeftOutsideUpdates+got.NotCheckedGone+got.Marked-got.FindingsCame-got.Unmarked ||
				got.FindingsLeft != inLeft+got.LeftInOpenUpdates+got.LeftOutsideUpdates {
				t.Errorf("the counts do not add up: %d findings before, %d after, %d left with a left update, change %+v",
					len(b.Findings), len(a.Findings), inLeft, got)
			}
		})
	}

	// A saved scan of another schema gives no change, as the merge of a
	// check refuses one.
	old := outputOf(t, shown, before)
	old.Schema = finding.SchemaVersion - 1
	if _, err := scanChangeOf(old, outputOf(t, nil, after)); !errors.Is(err, errOtherSchema) {
		t.Errorf("a saved scan of schema %d: error %v, want errOtherSchema", old.Schema, err)
	}
	// After a check of one area, since is the time of that area.
	merged := outputOf(t, shown, before)
	merged.AreaScans = map[string]time.Time{"mac": before, "code": before.Add(30 * time.Minute)}
	if got, err := scanChangeOf(merged, outputOf(t, shown, after)); err != nil || !got.Since.Equal(before.Add(30*time.Minute)) {
		t.Errorf("since after a check = %v (%v), want the time of the checked area", got.Since, err)
	}
}

// withEntry adds a Docker entry with the findings fs to out, inside the
// Docker group, as a scan writes it, and adds fs to its findings.
func withEntry(t *testing.T, out *finding.Output, id string, fs []finding.Finding) {
	t.Helper()
	var list []things.Thing
	if err := json.Unmarshal(out.Things, &list); err != nil {
		t.Fatal(err)
	}
	e, g := dockerEntry(id, things.EntryContainers, "web", fs)
	out.Findings = append(out.Findings, fs...)
	out.Actions = append(out.Actions, g)
	body, err := json.Marshal(things.Compose(append(list, e), nil))
	if err != nil {
		t.Fatal(err)
	}
	out.Things = body
}

// mustThings reads the updates of an output.
func mustThings(t *testing.T, out finding.Output) []map[string]json.RawMessage {
	t.Helper()
	list, err := thingsOf(out.Things)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// keptNotChecked gives the updates of after with the update id of before
// added, kept as the engine keeps a stored thing whose place the scan could
// not check: its findings are gone from the scan, and it stays in the list
// with not_checked set.
func keptNotChecked(t *testing.T, before finding.Output, id string, after finding.Output) json.RawMessage {
	t.Helper()
	var was, now []things.Thing
	if err := json.Unmarshal(before.Things, &was); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after.Things, &now); err != nil {
		t.Fatal(err)
	}
	for _, th := range was {
		if th.ID == id {
			th.NotChecked = "unreadable"
			now = append(now, th)
		}
	}
	body, err := json.Marshal(now)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// TestTheScanChangeOfAManyRepoMacStaysInTheBudget checks the limit of the
// list of updates that left: a scan after which 300 repos with long paths
// are gone must still give an answer within the budget of a read answer,
// and count every update that it does not name.
func TestTheScanChangeOfAManyRepoMacStaysInTheBudget(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	var fs []finding.Finding
	const repos = 300
	for i := range repos {
		// An ID of about 500 bytes, so that the cut by bytes comes before
		// the cut by number.
		repo := "/code/" + strings.Repeat("deep-folder-name/", 28) + fmt.Sprintf("repo-%03d", i)
		fs = append(fs, depFinding(repo, "alpha", "CVE-2026-0001", finding.Top, feed.SeverityHigh))
	}
	saveOutput(t, o, outputOf(t, fs, testNow))
	r := startServer(t, o).raw("flare_scan", nil)
	if r.isError {
		t.Fatalf("flare_scan: %s", r.text)
	}
	if len(r.text) > answerBudget {
		t.Errorf("the flare_scan answer is %d bytes, over the budget of %d", len(r.text), answerBudget)
	}
	var body struct {
		Change scanChange `json:"since_last_scan"`
	}
	if err := json.Unmarshal([]byte(r.text), &body); err != nil {
		t.Fatal(err)
	}
	if n := len(body.Change.UpdatesLeft); n == 0 || n >= changeListMax || n+body.Change.UpdatesLeftMore != repos {
		t.Errorf("updates left named %d and counted %d more, want fewer than %d named, by their bytes, and %d in all", n, body.Change.UpdatesLeftMore, changeListMax, repos)
	}
}

// TestFlareUpdateOfAnIDThatIsOpenMarkedOrIgnoredIsNotDone checks R724: a done
// row is given only for an ID that the saved scan has as no open update and
// as nothing that the person put aside. An update that came back after it was
// done is open again, and one whose findings are marked or that is ignored
// still has its flaws.
func TestFlareUpdateOfAnIDThatIsOpenMarkedOrIgnoredIsNotDone(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	out := outputOf(t, twoRepos(), testNow)
	out.Marked = []finding.Finding{depFinding("/code/c", "gamma", "CVE-2026-0003", finding.List, feed.SeverityMedium)}
	ignored := []things.Ignored{{ID: "repo|/code/d", Place: things.PlaceCode, Kind: things.KindRepo, Name: "d", When: things.Later, IgnoredAt: testNow}}
	done := []things.Done{}
	for _, id := range []string{"repo|/code/a", "repo|/code/c", "repo|/code/d", "repo|/code/e"} {
		done = append(done, things.Done{ID: id, Name: id, Place: things.PlaceCode, Kind: things.KindRepo, When: things.Today, DoneAt: testNow, FindingCount: 1})
	}
	var err error
	if out.Ignored, err = json.Marshal(ignored); err != nil {
		t.Fatal(err)
	}
	if out.Done, err = json.Marshal(done); err != nil {
		t.Fatal(err)
	}
	saveOutput(t, o, out)
	c := startServer(t, o)
	tests := []struct {
		name, id, field, code string
	}{
		{"an open update with the ID of a done one is open", "repo|/code/a", "update", ""},
		{"an update whose findings are marked", "repo|/code/c", "", codeNotFound},
		{"an ignored update", "repo|/code/d", "", codeNotFound},
		{"a done update", "repo|/code/e", "done_update", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := c.tool("flare_update", map[string]any{"update_id": tt.id})
			if r.code() != tt.code {
				t.Fatalf("code %q (%s), want %q", r.code(), r.body["error"], tt.code)
			}
			_, update := r.body["update"]
			_, doneUpdate := r.body["done_update"]
			if update != (tt.field == "update") || doneUpdate != (tt.field == "done_update") {
				t.Errorf("update given %v, done_update given %v; want %q", update, doneUpdate, tt.field)
			}
		})
	}
}
