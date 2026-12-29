package engine

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/testfeed"
	"github.com/deiu/flare/internal/things"
)

// writeChrome writes Google Chrome at version into the Applications folder
// of root. The frozen feed has two Chrome records: one fixed in
// 116.0.5845.187 (a notify finding, so a Today thing) and one fixed in
// 124.0.6367.201 (a list finding).
func writeChrome(t *testing.T, root, version string) string {
	t.Helper()
	app := filepath.Join(root, "Applications", "Google Chrome.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
		`<key>CFBundleIdentifier</key><string>com.google.Chrome</string>` +
		`<key>CFBundleShortVersionString</key><string>` + version + `</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	return app
}

// thingOptions returns the options of a recording scan of the given areas.
func thingOptions(t *testing.T, areas ...string) Options {
	t.Helper()
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = areas
	o.NoNotifyState = false
	return o
}

// at returns o with its clock at testNow plus h hours, so each scan of a
// test has its own time and the done rows are told apart.
func at(o Options, h int) Options {
	o.Now = func() time.Time { return testNow.Add(time.Duration(h) * time.Hour) }
	return o
}

// outThings reads the things, the done things and the progress of an output.
// The things are flat, with the Docker group replaced by its entries, as the
// engine reads them back (things.Flatten); outGroup reads the top level.
func outThings(t *testing.T, out finding.Output) ([]things.Thing, []things.Done, things.Progress) {
	t.Helper()
	var list []things.Thing
	var done []things.Done
	var p things.Progress
	for _, f := range []struct {
		raw json.RawMessage
		v   any
	}{{out.Things, &list}, {out.Done, &done}, {out.Progress, &p}} {
		if err := json.Unmarshal(f.raw, f.v); err != nil {
			t.Fatalf("output field %s: %v", f.raw, err)
		}
	}
	return things.Flatten(list), done, p
}

// thingState reads the stored things and every done row.
func thingState(t *testing.T, o Options) (map[string]edb.ThingRow, []edb.DoneRow) {
	t.Helper()
	var rows map[string]edb.ThingRow
	var done []edb.DoneRow
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		if rows, _, err = db.Things(); err != nil {
			return err
		}
		done, err = db.DoneSince(time.Time{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return rows, done
}

// thingOfKind returns the one thing of a kind in the list.
func thingOfKind(t *testing.T, list []things.Thing, kind string) things.Thing {
	t.Helper()
	var found []things.Thing
	for _, th := range list {
		if th.Kind == kind {
			found = append(found, th)
		}
	}
	if len(found) != 1 {
		t.Fatalf("things of kind %s = %+v, want one", kind, found)
	}
	return found[0]
}

// saveFolders stores the owner's code folders, as `folders set` does. The
// scans of these tests are given no folders, so they read these.
func saveFolders(t *testing.T, o Options, folders ...string) {
	t.Helper()
	if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: folders}) }); err != nil {
		t.Fatal(err)
	}
}

func TestARemovedAppIsDoneAfterACheckedScan(t *testing.T) {
	o := thingOptions(t, AreaMac)
	app := writeChrome(t, o.Root, "100.0.4896.60")
	first, _, _ := outThings(t, mustRun(t, at(o, 0)))
	chrome := thingOfKind(t, first, things.KindApp)

	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	out := mustRun(t, at(o, 1))
	list, done, _ := outThings(t, out)
	if len(list) != 0 {
		t.Errorf("things = %+v, want none after the app is gone", list)
	}
	want := things.Done{ID: chrome.ID, Name: chrome.Name, Place: things.PlaceMac, Kind: things.KindApp,
		When: things.Today, DoneAt: testNow.Add(time.Hour), FindingCount: len(chrome.FindingKeys)}
	if len(done) != 1 || done[0] != want {
		t.Errorf("done = %+v, want %+v", done, want)
	}
	rows, doneRows := thingState(t, o)
	if len(rows) != 0 || len(doneRows) != 1 || doneRows[0].ID != chrome.ID {
		t.Errorf("stored things %v and done rows %+v, want no thing and the one done row of Chrome", rows, doneRows)
	}

	// The next scan has nothing new to say: the done row is not added again.
	mustRun(t, at(o, 2))
	if _, doneRows := thingState(t, o); len(doneRows) != 1 {
		t.Errorf("done rows after one more scan = %+v, want still one", doneRows)
	}
}

// TestARemovedAppIsDoneWithAFrozenFeedButNotWithNoSync checks the defect of
// the dry run: its scans send no request, and a scan with plain NoSync covers
// nothing, so a thing that left stayed "not checked" and no done row was
// made. A frozen feed sends no request either, but it treats the stored feed
// as current, so the thing is done.
func TestARemovedAppIsDoneWithAFrozenFeedButNotWithNoSync(t *testing.T) {
	tests := []struct {
		name     string
		set      func(*Options)
		wantDone bool
	}{
		{"a frozen feed", func(o *Options) { o.FrozenFeed = true }, true},
		// The contrast row: R88, a scan with no sync covers nothing, is
		// tested on its own above; this row tells the two modes apart.
		{"no sync", func(o *Options) { o.NoSync = true }, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := thingOptions(t, AreaMac)
			app := writeChrome(t, o.Root, "100.0.4896.60")
			mustRun(t, at(o, 0))
			// The baseline of the dry run: a recording scan that sends no request.
			// The feed folder is gone from here on, so a request would fail
			// the scan: the row proves that the mode sends none.
			o.FeedURL = filepath.Join(t.TempDir(), "gone")
			tc.set(&o)
			first, _, _ := outThings(t, mustRun(t, at(o, 1)))
			chrome := thingOfKind(t, first, things.KindApp)
			if err := os.RemoveAll(app); err != nil {
				t.Fatal(err)
			}
			list, done, _ := outThings(t, mustRun(t, at(o, 2)))
			rows, doneRows := thingState(t, o)
			if !tc.wantDone {
				if len(done) != 0 || len(doneRows) != 0 {
					t.Errorf("done = %+v, done rows %+v, want none with no sync", done, doneRows)
				}
				if len(list) != 1 || list[0].ID != chrome.ID || list[0].NotChecked != things.NotCheckedScanIncomplete {
					t.Errorf("things = %+v, want Chrome kept as scan_incomplete", list)
				}
				return
			}
			if len(list) != 0 {
				t.Errorf("things = %+v, want none (no not_checked left over)", list)
			}
			if len(done) != 1 || done[0].ID != chrome.ID {
				t.Errorf("done = %+v, want the thing of Chrome", done)
			}
			if len(rows) != 0 || len(doneRows) != 1 || doneRows[0].ID != chrome.ID {
				t.Errorf("stored things %v and done rows %+v, want no thing and the one done row of Chrome", rows, doneRows)
			}
		})
	}
}

// TestAThingThatLeavesAfterARuleChangeIsNotDone checks ruling R471: the
// stored things were made by the rules of an older build, so a thing that
// leaves at the first recording scan of a new build may leave because the
// rules changed, not because the person fixed it. It leaves with no done
// row. A dry scan comes first, as the app's scans can, because it already
// drops the caches of the old rules and must not use up the rule change.
func TestAThingThatLeavesAfterARuleChangeIsNotDone(t *testing.T) {
	// edit changes the database of the first scan, as another build would
	// have left it.
	edit := func(query string, args ...any) func(*testing.T, *sql.DB) {
		return func(t *testing.T, db *sql.DB) {
			if _, err := db.Exec(query, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	tests := []struct {
		name     string
		edit     func(*testing.T, *sql.DB)
		first    string // the build stamp of the first scan
		build    string // the build stamp of the later scans
		wantDone bool
	}{
		{"the same build and slow version count the thing done", nil, testBuild, testBuild, true},
		{"the things of another build", nil, testBuild, "another build", false},
		{"the things of another slow version", edit(`UPDATE cache_meta SET value = ? WHERE key = 'things_rules'`, fmt.Sprintf("%d:%s", slowCacheVersion-1, testBuild)), testBuild, testBuild, false},
		{"the things of a build that stored only the cache version", edit(`UPDATE cache_meta SET value = ? WHERE key = 'things_rules'`, slowCacheVersion), testBuild, testBuild, false},
		{"the things of a build before the rules version was stored", edit(`DELETE FROM cache_meta WHERE key = 'things_rules'`), testBuild, testBuild, false},
		// Two builds that cannot read their executables may differ.
		{"an engine that cannot read its executable", nil, "", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := thingOptions(t, AreaMac)
			app := writeChrome(t, o.Root, "100.0.4896.60")
			useBuildStamp(t, tc.first)
			mustRun(t, at(o, 0))
			if tc.edit != nil {
				db, err := sql.Open("sqlite", filepath.Join(o.DataDir, "engine.db"))
				if err != nil {
					t.Fatal(err)
				}
				tc.edit(t, db)
				db.Close()
			}
			useBuildStamp(t, tc.build)
			// The app stands in for findings that the new rules no longer
			// give: either way the thing is gone from the scan.
			if err := os.RemoveAll(app); err != nil {
				t.Fatal(err)
			}
			dry := at(o, 1)
			dry.NoNotifyState = true
			if _, done, _ := outThings(t, mustRun(t, dry)); !tc.wantDone && len(done) != 0 {
				t.Errorf("done of the dry scan = %+v, want none", done)
			}
			list, done, _ := outThings(t, mustRun(t, at(o, 2)))
			if len(list) != 0 {
				t.Errorf("things %+v, want none: the app is gone", list)
			}
			rows, doneRows := thingState(t, o)
			if len(rows) != 0 {
				t.Errorf("%d stored things, want the row dropped", len(rows))
			}
			if got := len(done) == 1 && len(doneRows) == 1; got != tc.wantDone {
				t.Errorf("done %+v and %d done rows, want a done thing = %v", done, len(doneRows), tc.wantDone)
			}
		})
	}
}

// stampFeed signs the manifest of the feed folder again with the filter set
// f at the same seq, as a pipeline with other filters would publish it. The
// shards stay, so a sync of it applies nothing and stores only the stamp.
func stampFeed(t *testing.T, dir, f string) {
	t.Helper()
	path := filepath.Join(dir, "manifest.json")
	env, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := feed.LoadPublicKey(testfeed.PubKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	priv, err := feed.LoadPrivateKey(filepath.Join(testfeed.Root(), "test.key"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := feed.VerifyManifest(env, pub)
	if err != nil {
		t.Fatal(err)
	}
	m.Filters = f
	if env, err = feed.SignManifest(m, priv); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, env, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAThingThatLeavesWhenTheFilterSetChangesIsNotDone checks ruling R521
// (Review Focus 5): when the filter set of the feed differs from the stamp
// of a stored thing, the thing may leave only because a new filter removed
// its findings, so it leaves with no done row. A feed that names no set (an
// older pipeline) is a change too, and so is a reset, which empties every
// stamp, even when the same stamped feed is synced again. A dry scan comes
// first, as in the R471 test, and must not use up the change.
func TestAThingThatLeavesWhenTheFilterSetChangesIsNotDone(t *testing.T) {
	tests := []struct {
		name         string
		stored, feed string
		reset        bool
		wantDone     int
	}{
		{"a thing with no stamp and a feed with the set", "", "1", false, 0},
		{"a thing and a feed with the same set", "1", "1", false, 1},
		{"a thing with the set and a feed that names none", "1", "", false, 0},
		{"a thing and a feed with the same set after a reset", "1", "1", true, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := thingOptions(t, AreaMac)
			stampFeed(t, o.FeedURL, tc.stored)
			app := writeChrome(t, o.Root, "100.0.4896.60")
			mustRun(t, at(o, 0))
			stampFeed(t, o.FeedURL, tc.feed)
			if tc.reset {
				// As sync --reset does: the next scan syncs the whole feed
				// again, with the same filter set.
				if err := withDB(o, func(db *edb.DB) error { return db.ResetFeed() }); err != nil {
					t.Fatal(err)
				}
			}
			// The app stands in for findings that a new filter removes:
			// either way the thing is gone from the scan.
			if err := os.RemoveAll(app); err != nil {
				t.Fatal(err)
			}
			dry := at(o, 1)
			dry.NoNotifyState = true
			if _, done, _ := outThings(t, mustRun(t, dry)); len(done) != tc.wantDone {
				t.Errorf("done of the dry scan = %+v, want %d", done, tc.wantDone)
			}
			list, done, _ := outThings(t, mustRun(t, at(o, 2)))
			if len(list) != 0 || len(done) != tc.wantDone {
				t.Errorf("things %+v and done %+v, want no thing and %d done", list, done, tc.wantDone)
			}
			if rows, doneRows := thingState(t, o); len(rows) != 0 || len(doneRows) != tc.wantDone {
				t.Errorf("%d stored things and %d done rows, want none and %d", len(rows), len(doneRows), tc.wantDone)
			}
		})
	}
}

// TestEachThingCountsAsDoneOnceAScanCheckedItWithTheNewFilterSet checks
// that the stamp of ruling R521 is kept per thing. After the filter set
// changes, the first scan has Docker off: it checks the repo with the new
// set, and keeps the image as not checked with its old stamp. In the second
// scan the repo is fixed and the image is gone. The repo is done, because a
// scan checked it with the new set before it left. The image, when Docker
// runs again, leaves with no done row, because its findings may have gone
// only because a filter removed them. When Docker stays off, the image
// stays as not checked, and it must not keep the repo from being done.
func TestEachThingCountsAsDoneOnceAScanCheckedItWithTheNewFilterSet(t *testing.T) {
	for _, dockerOn := range []bool{true, false} {
		name := "Docker off in the second scan"
		if dockerOn {
			name = "Docker on in the second scan"
		}
		t.Run(name, func(t *testing.T) {
			repo := resolved(t, t.TempDir())
			writeLodash(t, repo)
			imgDir := filepath.Join(resolved(t, t.TempDir()), "image")
			writeDebianImage(t, imgDir)
			f := &fakeDocker{
				images: []docker.Image{{ID: "sha256:a", Digest: "sha256:da", Tags: []string{"web:1"}}},
				fs:     map[string]string{"sha256:a": imgDir},
			}
			o := thingOptions(t, AreaCode, AreaDocker)
			saveFolders(t, o, repo)
			o.Docker = f.connect
			first, _, _ := outThings(t, mustRun(t, at(o, 0)))
			repoThing := thingOfKind(t, first, things.KindRepo)
			image := thingOfKind(t, first, things.KindDockerEntry)
			stampFeed(t, o.FeedURL, "1")

			o.Docker = dockerStopped
			list, done, _ := outThings(t, mustRun(t, at(o, 1)))
			if kept := thingOfKind(t, list, things.KindDockerEntry); kept.NotChecked != inventory.ReasonDockerNotRunning || len(done) != 0 {
				t.Fatalf("image %+v and done %+v after the first scan, want the image not checked and nothing done", kept, done)
			}

			// lodash 4.17.21 is the fixed version: the repo has no finding.
			lock := `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
				"":{"name":"app","dependencies":{"lodash":"4.17.21"}},
				"node_modules/lodash":{"version":"4.17.21","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.21.tgz","integrity":"sha512-a"}}}`
			if err := os.WriteFile(filepath.Join(repo, "package-lock.json"), []byte(lock), 0o644); err != nil {
				t.Fatal(err)
			}
			f.images = nil
			if dockerOn {
				o.Docker = f.connect
			}
			list, done, _ = outThings(t, mustRun(t, at(o, 2)))
			if len(done) != 1 || done[0].ID != repoThing.ID {
				t.Errorf("done = %+v, want only the repo %s", done, repoThing.ID)
			}
			var ids []string
			for _, th := range list {
				ids = append(ids, th.ID)
			}
			wantList := []string{image.ID}
			if dockerOn {
				wantList = nil
			}
			if !slices.Equal(ids, wantList) {
				t.Errorf("things = %v, want %v", ids, wantList)
			}
			if _, doneRows := thingState(t, o); len(doneRows) != 1 || doneRows[0].ID != repoThing.ID {
				t.Errorf("done rows = %+v, want only the repo", doneRows)
			}
		})
	}
}

// TestAThingSeenButNotCheckedAfterTheChangeKeepsItsOldStamp checks the
// other half of the per-thing stamp of ruling R521: a thing that the scan
// sees but whose place it cannot check in full keeps its old stamp. After
// the change, one lock file of the repo cannot be read, so its findings were
// not judged with the new filter set. When the repo then leaves, it gets no
// done row.
func TestAThingSeenButNotCheckedAfterTheChangeKeepsItsOldStamp(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	writePillow(t, repo)
	o := thingOptions(t, AreaCode)
	saveFolders(t, o, repo)
	mustRun(t, at(o, 0))
	stampFeed(t, o.FeedURL, "1")

	lock := filepath.Join(repo, "package-lock.json")
	if err := os.WriteFile(lock, []byte(`{"lockfileVersion":3,"packages":{`), 0o644); err != nil {
		t.Fatal(err)
	}
	list, _, _ := outThings(t, mustRun(t, at(o, 1)))
	if r := thingOfKind(t, list, things.KindRepo); r.NotChecked == "" {
		t.Fatalf("repo with a broken lock file = %+v, want it not checked", r)
	}

	// Both lock files are fixed now: the repo leaves, checked.
	fixed := `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
		"":{"name":"app","dependencies":{"lodash":"4.17.21"}},
		"node_modules/lodash":{"version":"4.17.21","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.21.tgz","integrity":"sha512-a"}}}`
	if err := os.WriteFile(lock, []byte(fixed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repo, "requirements.txt")); err != nil {
		t.Fatal(err)
	}
	list, done, _ := outThings(t, mustRun(t, at(o, 2)))
	if len(list) != 0 || len(done) != 0 {
		t.Errorf("things %+v and done %+v, want the repo gone with no done row", list, done)
	}
}

func TestAnAppFoundAgainWithFewerFlawsIsNotDone(t *testing.T) {
	o := thingOptions(t, AreaMac)
	writeChrome(t, o.Root, "100.0.4896.60")
	first, _, _ := outThings(t, mustRun(t, at(o, 0)))
	before := thingOfKind(t, first, things.KindApp)
	if before.Flaws != 2 {
		t.Fatalf("Chrome 100 has %d flaws, want 2", before.Flaws)
	}

	// The update fixes the first flaw and leaves the second.
	writeChrome(t, o.Root, "116.0.5845.187")
	list, done, _ := outThings(t, mustRun(t, at(o, 1)))
	after := thingOfKind(t, list, things.KindApp)
	if after.ID != before.ID || after.Flaws != 1 || after.NotChecked != "" {
		t.Errorf("thing after the update = %+v, want the same ID %s with 1 flaw, checked", after, before.ID)
	}
	if len(done) != 0 {
		t.Errorf("done = %+v, want none: the app is still there", done)
	}
	if rows, doneRows := thingState(t, o); len(rows) != 1 || len(doneRows) != 0 {
		t.Errorf("stored things %v and done rows %+v, want Chrome stored and no done row", rows, doneRows)
	}
}

// TestAThingTheAgentMarkedIsNeverDone is Review Focus 2: the agent marks the
// only finding of a thing as not relevant. The thing leaves the list, but it
// must never show as done, or an agent could make a risk look fixed.
func TestAThingTheAgentMarkedIsNeverDone(t *testing.T) {
	o := thingOptions(t, AreaMac)
	// At this version only the list finding is left, which the agent may
	// mark.
	writeChrome(t, o.Root, "116.0.5845.187")
	out := mustRun(t, at(o, 0))
	if len(out.Findings) != 1 {
		t.Fatalf("findings = %v, want the one Chrome finding", keysOf(out.Findings))
	}
	if err := AgentMark(o, out.Findings[0].Key, "the agent says it is not used"); err != nil {
		t.Fatalf("AgentMark: %v", err)
	}

	out = mustRun(t, at(o, 1))
	list, done, _ := outThings(t, out)
	if len(out.Marked) != 1 || len(list) != 0 {
		t.Fatalf("marked %v and things %+v, want the marked finding and no thing", keysOf(out.Marked), list)
	}
	if len(done) != 0 {
		t.Errorf("done = %+v, want none: a mark is not a fix", done)
	}
	if rows, doneRows := thingState(t, o); len(rows) != 0 || len(doneRows) != 0 {
		t.Errorf("stored things %v and done rows %+v, want the row dropped with no done row", rows, doneRows)
	}
}

func TestDockerOffKeepsTheImageThingAsNotChecked(t *testing.T) {
	dir := filepath.Join(resolved(t, t.TempDir()), "image")
	writeDebianImage(t, dir)
	f := &fakeDocker{
		images: []docker.Image{{ID: "sha256:a", Digest: "sha256:da", Tags: []string{"web:1"}}},
		fs:     map[string]string{"sha256:a": dir},
	}
	o := thingOptions(t, AreaDocker)
	o.Docker = f.connect
	first, _, _ := outThings(t, mustRun(t, at(o, 0)))
	image := thingOfKind(t, first, things.KindDockerEntry)

	o.Docker = dockerStopped
	out := mustRun(t, at(o, 1))
	list, done, _ := outThings(t, out)
	kept := thingOfKind(t, list, things.KindDockerEntry)
	if kept.ID != image.ID || kept.NotChecked != inventory.ReasonDockerNotRunning || kept.Flaws != image.Flaws {
		t.Errorf("thing with Docker off = %+v, want %s with its last flaws and not checked %s", kept, image.ID, inventory.ReasonDockerNotRunning)
	}
	if len(done) != 0 {
		t.Errorf("done = %+v, want none: Flare did not look", done)
	}
	if out.Texts[inventory.ReasonDockerNotRunning] == "" {
		t.Errorf("texts = %v, want the sentence of %s", out.Texts, inventory.ReasonDockerNotRunning)
	}
	rows, doneRows := thingState(t, o)
	if row, ok := rows[image.ID]; !ok || !row.SeenAt.Equal(testNow) || len(doneRows) != 0 {
		t.Errorf("stored things %v and done rows %+v, want the image row kept as the first scan saw it", rows, doneRows)
	}
}

// TestAnImageWithANewFirstTagIsNotDone checks ruling R102. The ID of the
// containers entry of an image holds its first tag (R553), so a new tag
// that sorts first gives the same image a new ID. Its findings (keyed by
// digest) are still there, so the thing under the old ID must not show as
// done.
func TestAnImageWithANewFirstTagIsNotDone(t *testing.T) {
	dir := filepath.Join(resolved(t, t.TempDir()), "image")
	writeDebianImage(t, dir)
	f := &fakeDocker{
		images:     []docker.Image{{ID: "sha256:a", Digest: "sha256:da", Tags: []string{"web:1"}}},
		fs:         map[string]string{"sha256:a": dir},
		containers: []docker.Container{{Name: "web", State: "running", ImageRef: "web:1", ImageID: "sha256:a"}},
	}
	o := thingOptions(t, AreaDocker)
	o.Docker = f.connect
	before := thingOfKind(t, mustThings(t, mustRun(t, at(o, 0))), things.KindDockerEntry)

	// The image gets a tag that sorts first. The scan cache keeps the old
	// ref until the image is read again, which happens when a new slow cache
	// version drops the cache (slowCacheVersion); the test drops it by hand.
	f.images[0].Tags = []string{"web:1", "app:1"}
	db, err := sql.Open("sqlite", filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM inputs`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	list, done, _ := outThings(t, mustRun(t, at(o, 1)))
	after := thingOfKind(t, list, things.KindDockerEntry)
	if after.ID == before.ID || !slices.Equal(after.FindingKeys, before.FindingKeys) {
		t.Fatalf("image after the new tag = %+v, want a new ID with the same finding keys as %s", after, before.ID)
	}
	if len(done) != 0 {
		t.Errorf("done = %+v, want none: the image and its flaws are still there", done)
	}
	if rows, doneRows := thingState(t, o); len(rows) != 1 || len(doneRows) != 0 {
		t.Errorf("stored things %v and done rows %+v, want only the new ID and no done row", rows, doneRows)
	}
}

func TestARepoOutsideTheOwnersFoldersLeavesWithNoDone(t *testing.T) {
	kept, removed := resolved(t, t.TempDir()), resolved(t, t.TempDir())
	writePillow(t, kept)
	writePillow(t, removed)
	o := thingOptions(t, AreaCode)
	saveFolders(t, o, kept, removed)
	first, _, _ := outThings(t, mustRun(t, at(o, 0)))
	if len(first) != 2 {
		t.Fatalf("things = %+v, want the two repos", first)
	}

	saveFolders(t, o, kept)
	list, done, _ := outThings(t, mustRun(t, at(o, 1)))
	if len(list) != 1 || list[0].Location != kept || list[0].NotChecked != "" {
		t.Errorf("things = %+v, want only the repo that is still in the folders, checked", list)
	}
	if len(done) != 0 {
		t.Errorf("done = %+v, want none: the owner removed the folder, nothing was fixed", done)
	}
	if rows, doneRows := thingState(t, o); len(rows) != 1 || len(doneRows) != 0 {
		t.Errorf("stored things %v and done rows %+v, want the removed repo dropped with no done row", rows, doneRows)
	}
}

// TestAThingWhoseFindingsFellToHiddenLeavesWithNoDone checks the hidden exit
// of things design, section 4: the repo is still there and its flaw is still
// there under the same key, but Flare no longer shows it (the feed rated it
// lower), so the thing leaves the list with no word. It must not show as
// done, because nothing was fixed. thingStep is called directly because the
// frozen feed cannot change the severity of a record between two scans.
func TestAThingWhoseFindingsFellToHiddenLeavesWithNoDone(t *testing.T) {
	db, err := edb.Open(filepath.Join(t.TempDir(), "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const key = "vuln|npm|lodash|/code/app:package-lock.json|4.17.20|CVE-2021-23337"
	stored := things.Thing{ID: "repo|/code/app", Place: things.PlaceCode, Kind: things.KindRepo, Location: "/code/app", FindingKeys: []string{key}}
	body, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 4, 13, 0, 0, 0, time.UTC)
	if err := db.SaveThings([]edb.ThingRow{{ID: stored.ID, Place: stored.Place, Body: body, SeenAt: now}}, nil, nil, thingsStamp(), nil); err != nil {
		t.Fatal(err)
	}
	hidden := []finding.Finding{{Key: key, Tier: finding.Hidden}}
	checked := func(things.Thing) (bool, string) { return true, "" }
	list, done, _, err := thingStep(db, hidden, nil, checked, []string{"/code/app"}, nil, false, true, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 || len(done) != 0 {
		t.Errorf("things %+v and done %+v, want neither: a hidden flaw is not a fix", list, done)
	}
	rows, _, err := db.Things()
	if err != nil {
		t.Fatal(err)
	}
	doneRows, err := db.DoneSince(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 || len(doneRows) != 0 {
		t.Errorf("stored things %v and done rows %+v, want the row dropped with no done row", rows, doneRows)
	}
}

// TestTheFirstScanAfterTheUpgradeHasNoDoneThing is Review Focus 3: a
// database from before the things tables has findings but no stored thing.
// Its first recording scan has nothing to compare with, so it gives no done
// thing and no error, and stores its things for the next scan.
func TestTheFirstScanAfterTheUpgradeHasNoDoneThing(t *testing.T) {
	o := thingOptions(t, AreaMac)
	app := writeChrome(t, o.Root, "100.0.4896.60")
	writeChrome(t, o.Home, "100.0.4896.60")
	mustRun(t, at(o, 0))
	// The old build stored the findings and no thing.
	db, err := sql.Open("sqlite", filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM things`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// One copy of Chrome went away between the last old scan and the first
	// new one; the copy in the home folder stays.
	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	out := mustRun(t, at(o, 1))
	if string(out.Done) != "[]" {
		t.Errorf("done = %s, want an empty list", out.Done)
	}
	list, _, _ := outThings(t, out)
	rows, doneRows := thingState(t, o)
	if len(list) != 1 || len(rows) != 1 || len(doneRows) != 0 {
		t.Errorf("things %+v, stored %v, done rows %+v; want this scan's thing stored and no done row", list, rows, doneRows)
	}
}

func TestADryScanWritesNoThingState(t *testing.T) {
	o := thingOptions(t, AreaMac)
	app := writeChrome(t, o.Root, "100.0.4896.60")
	dry := o
	dry.NoNotifyState = true

	list, _, _ := outThings(t, mustRun(t, at(dry, 0)))
	if rows, _ := thingState(t, o); len(list) != 1 || len(rows) != 0 {
		t.Fatalf("a dry scan gave things %+v and stored %v, want the thing in the output and no row", list, rows)
	}

	recorded, _, _ := outThings(t, mustRun(t, at(o, 1)))
	chrome := thingOfKind(t, recorded, things.KindApp)
	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	// doneItem reads the one done item of a scan as the agent reads it, so
	// that the test sees the JSON fields and not only the Go type.
	doneItem := func(h int, out finding.Output) (doneAt time.Time, count int, notRecorded bool) {
		t.Helper()
		var done []struct {
			ID           string    `json:"id"`
			DoneAt       time.Time `json:"done_at"`
			FindingCount int       `json:"finding_count"`
			NotRecorded  bool      `json:"not_recorded"`
		}
		if err := json.Unmarshal(out.Done, &done); err != nil || len(done) != 1 || done[0].ID != chrome.ID {
			t.Fatalf("scan %d: done = %s (%v), want the app it finds done", h, out.Done, err)
		}
		return done[0].DoneAt, done[0].FindingCount, done[0].NotRecorded
	}
	// Two dry scans show the same done thing, each at its own time and
	// marked as not recorded, because neither records it (dry run 4, P4).
	for h := 2; h <= 3; h++ {
		doneAt, count, notRecorded := doneItem(h, mustRun(t, at(dry, h)))
		if !doneAt.Equal(testNow.Add(time.Duration(h)*time.Hour)) || !notRecorded || count != len(chrome.FindingKeys) {
			t.Errorf("dry scan %d: done at %v, not recorded %v, %d findings; want the time of this scan, not recorded, %d findings",
				h, doneAt, notRecorded, count, len(chrome.FindingKeys))
		}
		if rows, doneRows := thingState(t, o); len(rows) != 1 || len(doneRows) != 0 {
			t.Errorf("dry scan %d: stored things %v and done rows %+v, want the row of the recording scan and no done row", h, rows, doneRows)
		}
	}

	mustRun(t, at(o, 4))
	if rows, doneRows := thingState(t, o); len(rows) != 0 || len(doneRows) != 1 || !doneRows[0].DoneAt.Equal(testNow.Add(4*time.Hour)) {
		t.Errorf("after a recording scan: stored things %v and done rows %+v, want one done row from that scan", rows, doneRows)
	}
	// A dry scan after the recording scan gives the recorded time, and does
	// not say that it is not recorded.
	if doneAt, count, notRecorded := doneItem(5, mustRun(t, at(dry, 5))); !doneAt.Equal(testNow.Add(4*time.Hour)) || notRecorded || count != len(chrome.FindingKeys) {
		t.Errorf("dry scan after the recording scan: done at %v, not recorded %v, %d findings; want the recorded time, recorded, %d findings",
			doneAt, notRecorded, count, len(chrome.FindingKeys))
	}
}

// TestAKeepStateScanRecordsItsDoneThing checks the other branch of R723: a
// KeepState scan saves its state (R670), so the thing it finds done has its
// row and is not marked as not recorded.
func TestAKeepStateScanRecordsItsDoneThing(t *testing.T) {
	o := thingOptions(t, AreaMac)
	app := writeChrome(t, o.Root, "100.0.4896.60")
	mustRun(t, at(o, 0))
	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	keep := o
	keep.NoNotifyState, keep.KeepState = true, true
	_, done, _ := outThings(t, mustRun(t, at(keep, 1)))
	if _, doneRows := thingState(t, o); len(done) != 1 || done[0].NotRecorded || len(doneRows) != 1 {
		t.Errorf("done = %+v, %d done rows; want the app done, recorded, with its row", done, len(doneRows))
	}
}

func TestProgressCountsTodayThingsPerPlace(t *testing.T) {
	today, later := resolved(t, t.TempDir()), resolved(t, t.TempDir())
	// Pillow is in KEV, so its repo is a Today thing; lodash as a dev
	// dependency only is a list finding, so its repo is a Later thing.
	writePillow(t, today)
	writeDevLodash(t, later)
	o := thingOptions(t, AreaMac, AreaCode)
	app := writeChrome(t, o.Root, "100.0.4896.60")
	saveFolders(t, o, today, later)

	_, _, p := outThings(t, mustRun(t, at(o, 0)))
	want := things.Progress{things.PlaceMac: {Left: 1}, things.PlaceCode: {Left: 1}}
	if !maps.Equal(p, want) {
		t.Errorf("progress before = %+v, want %+v", p, want)
	}

	// Chrome is removed (a Today thing) and the Later repo is fixed.
	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"package.json", "package-lock.json"} {
		if err := os.Remove(filepath.Join(later, name)); err != nil {
			t.Fatal(err)
		}
	}
	_, done, p := outThings(t, mustRun(t, at(o, 1)))
	if len(done) != 2 {
		t.Fatalf("done = %+v, want Chrome and the Later repo", done)
	}
	want = things.Progress{things.PlaceMac: {Done: 1}, things.PlaceCode: {Left: 1}}
	if !maps.Equal(p, want) {
		t.Errorf("progress after = %+v, want %+v: only Today things count", p, want)
	}
}

// writeDevLodash writes an npm project whose only dependency is lodash
// 4.17.20 as a dev dependency, which gives a list finding.
func writeDevLodash(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"package.json": `{"name":"app","devDependencies":{"lodash":"4.17.20"}}`,
		"package-lock.json": `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","devDependencies":{"lodash":"4.17.20"}},
			"node_modules/lodash":{"version":"4.17.20","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.20.tgz","integrity":"sha512-a","dev":true}}}`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestABrokenLockFileKeepsItsRepoFromBeingDone checks that a thing keeps
// every path it had while one of them cannot be read. Otherwise the repo
// would be stored with only the lock file that was read, and a later scan
// would find it done while the broken lock file may still hold its flaws.
func TestABrokenLockFileKeepsItsRepoFromBeingDone(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	writePillow(t, repo)
	o := thingOptions(t, AreaCode)
	saveFolders(t, o, repo)
	first, _, _ := outThings(t, mustRun(t, at(o, 0)))
	if r := thingOfKind(t, first, things.KindRepo); r.Flaws != 2 {
		t.Fatalf("repo = %+v, want lodash and pillow", r)
	}

	if err := os.WriteFile(filepath.Join(repo, "package-lock.json"), []byte(`{"lockfileVersion":3,"packages":{`), 0o644); err != nil {
		t.Fatal(err)
	}
	list, _, _ := outThings(t, mustRun(t, at(o, 1)))
	if r := thingOfKind(t, list, things.KindRepo); r.Flaws != 1 || r.NotChecked != things.NotCheckedScanIncomplete {
		t.Errorf("repo with a broken lock file = %+v, want pillow only and not checked", r)
	}

	// Pillow is gone too, and the lock file is still broken.
	if err := os.Remove(filepath.Join(repo, "requirements.txt")); err != nil {
		t.Fatal(err)
	}
	list, done, _ := outThings(t, mustRun(t, at(o, 2)))
	if len(done) != 0 {
		t.Errorf("done = %+v, want none while a lock file of the repo cannot be read", done)
	}
	if r := thingOfKind(t, list, things.KindRepo); r.NotChecked != things.NotCheckedScanIncomplete {
		t.Errorf("repo = %+v, want it kept as not checked", r)
	}
}

func TestTheOutputHasSchema4AndTheTexts(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	apps := filepath.Join(o.Root, "Applications")
	// The beta gives advisories, the older release gives an update, and
	// the app with no Info.plist gives a not checked entry.
	beta := writeChrome(t, o.Root, "1.0 (beta)")
	if err := os.Rename(beta, filepath.Join(apps, "Chrome Beta.app")); err != nil {
		t.Fatal(err)
	}
	writeChrome(t, o.Root, "100.0.4896.60")
	if err := os.MkdirAll(filepath.Join(apps, "Empty.app", "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustRun(t, o)
	// A scan with no sync cannot know that its feed is current, so every
	// thing in it is not checked.
	o.NoSync = true
	out := mustRun(t, o)

	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["schema"]) != "4" {
		t.Errorf("schema = %s, want 4", fields["schema"])
	}
	for name, open := range map[string]byte{"things": '[', "advisories": '[', "done": '[', "progress": '{', "texts": '{'} {
		if v := fields[name]; len(v) == 0 || v[0] != open {
			t.Errorf("field %s = %s, want a JSON value that starts with %c", name, v, open)
		}
	}

	list, _, _ := outThings(t, out)
	if len(list) != 1 || list[0].Version != "100.0.4896.60" || len(advisoryRows(t, out)) == 0 {
		t.Fatalf("expected one release update and separate beta advisories, got %s and %s", out.Things, out.Advisories)
	}
	codes := []string{match.ReasonVersionNotComparable}
	for _, e := range out.NotChecked {
		codes = append(codes, e.Reason)
	}
	for _, th := range list {
		if th.NotChecked != "" {
			codes = append(codes, th.NotChecked)
		}
	}
	if !slices.Contains(codes, things.NotCheckedScanIncomplete) || len(out.NotChecked) == 0 {
		t.Fatalf("codes %v: the scan must give a not checked entry and a thing that is not checked", codes)
	}
	for _, c := range codes {
		if out.Texts[c] == "" {
			t.Errorf("texts has no sentence for %s: %v", c, out.Texts)
		}
	}
}

// execDB runs one SQL statement on the engine database of o, as a damaged
// file or an old build would leave it.
func execDB(t *testing.T, o Options, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%.60s: %v", q, err)
	}
}

// countRows counts the rows of a table of the engine database of o.
func countRows(t *testing.T, o Options, table string) int {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestADamagedStoredRowDoesNotStopTheScan checks ruling R103. Chrome was
// stored by the first scan and is then removed, so a readable row would be
// done. A row that cannot be read is dropped with no done row instead, and a
// done row that cannot be read is left out of the done list; the scan goes on.
func TestADamagedStoredRowDoesNotStopTheScan(t *testing.T) {
	tests := []struct {
		name   string
		damage string // SQL run after the first scan; ? is Chrome's thing ID
	}{
		{"a thing whose body cannot be read", `UPDATE things SET body = '{' WHERE id = ?`},
		{"a thing whose paths cannot be read", `UPDATE things SET paths = '{' WHERE id = ?`},
		{"a thing whose time cannot be read", `UPDATE things SET seen_at = 'soon' WHERE id = ?`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := thingOptions(t, AreaMac)
			app := writeChrome(t, o.Root, "100.0.4896.60")
			chrome := thingOfKind(t, mustThings(t, mustRun(t, at(o, 0))), things.KindApp)
			execDB(t, o, tt.damage, chrome.ID)
			// A done row of an earlier scan that cannot be read.
			execDB(t, o, `INSERT INTO things_done (id, body, "when", done_at) VALUES ('app|/old', '{', 'today', ?)`,
				testNow.Add(30*time.Minute).UTC().Format(time.RFC3339))
			if err := os.RemoveAll(app); err != nil {
				t.Fatal(err)
			}

			list, done, _ := outThings(t, mustRun(t, at(o, 1)))
			if len(list) != 0 || len(done) != 0 {
				t.Errorf("things %+v and done %+v, want neither", list, done)
			}
			// The rows are counted in SQL, because Things leaves out a row
			// whose paths or time cannot be read.
			if n := countRows(t, o, "things"); n != 0 {
				t.Errorf("%d stored things, want the damaged row dropped", n)
			}
		})
	}
}

// idChange is the state of TestAThingWhoseIDChangedToItsGroupLeavesWithNoDone
// and of the tests that build on it: the options of the scans, the output
// of the first scan, the rows that a build before the groups stored (each
// under its old ID), and the new IDs.
type idChange struct {
	o      Options
	out    finding.Output
	rows   []edb.ThingRow
	newIDs []string
}

// storedBeforeTheGroups scans a linked worktree, a project in the home folder
// kept in Git and a Go toolchain in the module cache, and then stores the
// things as a build before agent dry run I4, I5 and T3 did: the worktree was
// a repo thing of its own, the project was the thing of the home folder, and
// the toolchain had the manager goroot. Each old row has the keys and paths
// of its findings. The new IDs are the main repo, the project and the
// toolchain, in that order.
func storedBeforeTheGroups(t *testing.T) idChange {
	t.Helper()
	o := thingOptions(t, AreaCode, AreaMac)
	o.Home = resolved(t, o.Home)
	base := resolved(t, t.TempDir())
	main, wt := filepath.Join(base, "main"), filepath.Join(base, "wt")
	project := filepath.Join(o.Home, "dev", "proj")
	for _, dir := range []string{filepath.Join(main, ".git", "worktrees", "wt"), wt, filepath.Join(o.Home, ".git")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(main, ".git", "worktrees", "wt")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{main, wt, project} {
		writeLodash(t, dir)
	}
	toolchain := filepath.Join(o.Home, "go", "pkg", "mod", "golang.org", "toolchain@v0.0.1-go1.22.1.darwin-arm64")
	writeFakeGo(t, toolchain, "go1.22.1")
	saveFolders(t, o, main, wt, filepath.Join(o.Home, "dev"))

	out := mustRun(t, at(o, 0))
	list, _, _ := outThings(t, out)
	newIDs := []string{"repo|" + main, "repo|" + project, "runtime|gotoolchain|stdlib|1.22"}
	got := map[string]bool{}
	for _, th := range list {
		got[th.ID] = true
	}
	for _, id := range newIDs {
		if !got[id] {
			t.Fatalf("things = %v, want %s among them", slices.Sorted(maps.Keys(got)), id)
		}
	}

	// The rows that the build before the groups stored: each holds the keys
	// and paths of its own findings, under the old ID. The location of a
	// lock file in a key is <repo>:<lock file>, so the repo, not the group.
	old := func(id, place, area, path, keyPart string) edb.ThingRow {
		th := things.Thing{ID: id, Place: place, When: things.Later, FindingKeys: []string{}}
		for _, f := range out.Findings {
			if strings.Contains(f.Key, keyPart) {
				th.FindingKeys = append(th.FindingKeys, f.Key)
			}
		}
		if len(th.FindingKeys) == 0 {
			t.Fatalf("no finding key holds %s: %v", keyPart, keysOf(out.Findings))
		}
		body, err := json.Marshal(th)
		if err != nil {
			t.Fatal(err)
		}
		return edb.ThingRow{ID: id, Place: place, Paths: map[string][]string{area: {path}}, Body: body, SeenAt: testNow}
	}
	rows := []edb.ThingRow{
		old("repo|"+wt, things.PlaceCode, AreaCode, filepath.Join(wt, "package-lock.json"), "|"+wt+":package-lock.json|"),
		old("repo|"+o.Home, things.PlaceCode, AreaCode, filepath.Join(project, "package-lock.json"), "|"+o.Home+":dev/proj/package-lock.json|"),
		old("runtime|goroot|stdlib|1.22", things.PlaceMac, AreaMac, toolchain, "|stdlib|"),
	}
	if err := withDB(o, func(db *edb.DB) error { return db.SaveThings(rows, newIDs[1:], nil, thingsStamp(), nil) }); err != nil {
		t.Fatal(err)
	}
	return idChange{o: o, out: out, rows: rows, newIDs: newIDs}
}

// TestAThingWhoseIDChangedToItsGroupLeavesWithNoDone checks agent dry run I4,
// I5 and T3 for the stored things of a build before them. The findings and
// their keys stay, so each old thing must leave with no done row, and only
// the new IDs stay stored. Each old row has the paths of its findings, so a
// key that no longer matched would make it look done, and the test would
// fail.
func TestAThingWhoseIDChangedToItsGroupLeavesWithNoDone(t *testing.T) {
	c := storedBeforeTheGroups(t)
	o, rows, newIDs := c.o, c.rows, c.newIDs

	_, done, _ := outThings(t, mustRun(t, at(o, 1)))
	if len(done) != 0 {
		t.Errorf("done = %+v, want none: the worktree, the project and the toolchain still have their flaws", done)
	}
	stored, doneRows := thingState(t, o)
	if len(doneRows) != 0 {
		t.Errorf("%d done rows, want none", len(doneRows))
	}
	for _, r := range rows {
		if _, ok := stored[r.ID]; ok {
			t.Errorf("the old thing %s is still stored, want it dropped", r.ID)
		}
	}
	for _, id := range newIDs {
		if _, ok := stored[id]; !ok {
			t.Errorf("stored things = %v, want %s", slices.Sorted(maps.Keys(stored)), id)
		}
	}
}

// TestATomorrowMarkFollowsItsThingToANewID checks ruling R474: a thing whose
// ID changed while its findings stayed keeps its "Tomorrow" mark under the
// new ID, when every finding of the new thing was in the old one. The main
// repo thing also holds findings of its own, which the person never put
// aside, so the mark of the worktree must not hide it. A dry scan carries
// the mark only in its output; the recording scan stores it.
func TestATomorrowMarkFollowsItsThingToANewID(t *testing.T) {
	c := storedBeforeTheGroups(t)
	until := testNow.Add(20 * time.Hour)
	if err := withDB(c.o, func(db *edb.DB) error {
		for _, r := range c.rows {
			var th things.Thing
			if err := json.Unmarshal(r.Body, &th); err != nil {
				return err
			}
			facts, err := thingFacts(db, c.out.Findings, th.FindingKeys)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(facts)
			if err != nil {
				return err
			}
			if err := db.SetTomorrow(edb.TomorrowRow{ThingID: r.ID, Until: until, Facts: raw, Created: testNow}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	main, project, toolchain := c.newIDs[0], c.newIDs[1], c.newIDs[2]
	want := map[string]bool{main: false, project: true, toolchain: true}
	check := func(scan string, out finding.Output) {
		t.Helper()
		for _, th := range mustThings(t, out) {
			held, ok := want[th.ID]
			if !ok {
				continue
			}
			if got := th.TomorrowUntil != nil; got != held {
				t.Errorf("%s scan: %s has a Tomorrow mark %v, want %v", scan, th.ID, got, held)
			}
		}
	}
	marks := func() map[string]edb.TomorrowRow {
		t.Helper()
		var m map[string]edb.TomorrowRow
		if err := withDB(c.o, func(db *edb.DB) error {
			var err error
			m, err = db.Tomorrows()
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return m
	}

	dry := at(c.o, 1)
	dry.NoNotifyState = true
	check("dry", mustRun(t, dry))
	if m := marks(); len(m) != len(c.rows) {
		t.Errorf("marks after the dry scan = %v, want only the %d old ones", slices.Sorted(maps.Keys(m)), len(c.rows))
	}

	check("recording", mustRun(t, at(c.o, 2)))
	m := marks()
	for id, held := range want {
		if _, ok := m[id]; ok != held {
			t.Errorf("stored marks = %v, want a mark of %s: %v", slices.Sorted(maps.Keys(m)), id, held)
		}
	}
}

func TestTheTextsHoldTheReasonOfEveryThing(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	writeChrome(t, o.Root, "100.0.4896.60")
	out := mustRun(t, o)
	list, _, _ := outThings(t, out)
	if len(list) == 0 {
		t.Fatal("the scan gave no thing")
	}
	for _, th := range list {
		if out.Texts[th.Reason.Code] == "" {
			t.Errorf("texts has no sentence for the reason %q of %s: %v", th.Reason.Code, th.ID, out.Texts)
		}
	}
}

// TestARepoWhoseUrgentFlawIsFixedIsDoneWhileAHiddenFlawStays reproduces the
// lost done row of a repo that had one shown flaw and one hidden one. The
// repo has lodash (shown) and
// two-entries (hidden from the start, so it is in no stored thing). The
// person fixes lodash; the hidden flaw stays, as it was. The repo thing
// leaves the list because its shown flaws are gone, and the person did fix
// them, so a done row is due. thingStep once dropped the row with no done row
// because a hidden finding had the same thing ID.
func TestARepoWhoseUrgentFlawIsFixedIsDoneWhileAHiddenFlawStays(t *testing.T) {
	repo := resolved(t, t.TempDir())
	write := func(deps string) {
		files := map[string]string{
			"package.json": `{"name":"app","dependencies":{` + deps + `}}`,
		}
		pk := map[string]string{
			"lodash":      `"node_modules/lodash":{"version":"4.17.20","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.20.tgz","integrity":"sha512-a"}`,
			"two-entries": `"node_modules/two-entries":{"version":"1.0.0","resolved":"https://registry.npmjs.org/two-entries/-/two-entries-1.0.0.tgz","integrity":"sha512-b"}`,
		}
		var entries []string
		for _, n := range []string{"lodash", "two-entries"} {
			if strings.Contains(deps, `"`+n+`"`) {
				entries = append(entries, pk[n])
			}
		}
		files["package-lock.json"] = `{"name":"app","lockfileVersion":3,"requires":true,"packages":{"":{"name":"app","dependencies":{` + deps + `}},` + strings.Join(entries, ",") + `}}`
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(`"lodash":"4.17.20","two-entries":"1.0.0"`)
	o := thingOptions(t, AreaCode)
	saveFolders(t, o, repo)
	first, _, _ := outThings(t, mustRun(t, at(o, 0)))
	r := thingOfKind(t, first, things.KindRepo)

	write(`"two-entries":"1.0.0"`)
	out := mustRun(t, at(o, 1))
	if !slices.ContainsFunc(out.Findings, func(f finding.Finding) bool { return f.Tier == finding.Hidden }) {
		t.Fatalf("findings = %v, want the hidden two-entries flaw to stay", keysOf(out.Findings))
	}
	list, done, _ := outThings(t, out)
	if len(list) != 0 {
		t.Fatalf("things = %+v, want none", list)
	}
	if len(done) != 1 || done[0].ID != r.ID {
		t.Errorf("done = %+v, want the repo %s done: its shown flaws were fixed", done, r.ID)
	}
}

// TestAFrozenFeedReadsTheGapsFromTheStoredManifest checks that a frozen scan
// reads the gaps as a sync does (R46): a needed shard that the stored
// manifest does not list is missing, a listed shard that the database does
// not hold or holds at another seq than the manifest is stale, and with no
// readable stored manifest nothing can be covered, so a core shard is stale.
func TestAFrozenFeedReadsTheGapsFromTheStoredManifest(t *testing.T) {
	tests := []struct {
		name      string
		eco       string
		change    string // SQL run on the database after the first scan
		wantStale string // the shard that must be stale, or ""
		wantMiss  string // the shard that must be missing, or ""
	}{
		{"a shard that the manifest does not list is missing", "crates.io", "", "", "crates.io"},
		{"a listed shard that the database does not hold is stale", "PyPI", `DELETE FROM shard_state WHERE shard = 'pypi'`, "pypi", ""},
		{"a listed shard older than the manifest is stale", "npm", `UPDATE shard_state SET seq = seq - 1 WHERE shard = 'npm'`, "npm", ""},
		{"a listed shard at the seq of the manifest is current", "npm", "", "", ""},
		{"no stored manifest makes the kev shard stale", "npm", `DELETE FROM feed_meta WHERE key = 'manifest_env'`, feed.ShardKEV, ""},
		{"a stored manifest that does not parse makes the kev shard stale", "npm", `UPDATE feed_meta SET value = 'x' WHERE key = 'manifest_env'`, feed.ShardKEV, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := thingOptions(t, AreaCode)
			writeLodash(t, filepath.Join(o.Root, "repo"))
			o.Folders = []string{filepath.Join(o.Root, "repo")}
			mustRun(t, o)
			if tc.change != "" {
				execDB(t, o, tc.change)
			}
			db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			got, err := frozenSync(db, []inventory.Component{{Ecosystem: tc.eco}})
			if err != nil {
				t.Fatal(err)
			}
			var wantMissing []string
			if tc.wantMiss != "" {
				wantMissing = []string{tc.wantMiss}
			}
			if !slices.Equal(got.missing, wantMissing) {
				t.Errorf("missing = %v, want %v", got.missing, wantMissing)
			}
			wantStale := 0
			if tc.wantStale != "" {
				wantStale = 1
			}
			if len(got.stale) != wantStale || (wantStale == 1 && got.stale[tc.wantStale] == "") {
				t.Errorf("stale = %v, want only %q", got.stale, tc.wantStale)
			}
		})
	}
}

// Chrome versions for the update tests: each is below both fixes of the
// frozen feed (116.0.5845.187 and 124.0.6367.201), so the thing of Chrome
// keeps the same two flaws at each of them.
const (
	chromeA = "100.0.4896.60"
	chromeB = "110.0.5481.77"
	chromeC = "115.0.5790.102"
)

// chromeAt writes Chrome at version and runs a saving scan at hour h. It
// returns the thing of Chrome.
func chromeAt(t *testing.T, o Options, h int, version string) things.Thing {
	t.Helper()
	writeChrome(t, o.Root, version)
	return thingOfKind(t, mustThings(t, mustRun(t, at(o, h))), things.KindApp)
}

// wantUpdate fails the test when th does not say that it was updated from
// `from` at hour h, or, for an empty from, when it says any update.
func wantUpdate(t *testing.T, th things.Thing, from string, h int) {
	t.Helper()
	if from == "" {
		if th.UpdatedFrom != "" || th.UpdatedAt != nil {
			t.Errorf("thing updated from %q at %v, want no update", th.UpdatedFrom, th.UpdatedAt)
		}
		return
	}
	want := testNow.Add(time.Duration(h) * time.Hour)
	if th.UpdatedFrom != from || th.UpdatedAt == nil || !th.UpdatedAt.Equal(want) {
		t.Errorf("thing updated from %q at %v, want from %q at %v", th.UpdatedFrom, th.UpdatedAt, from, want)
	}
}

func TestAThingWhoseVersionChangedSaysFromWhichVersionAndWhen(t *testing.T) {
	o := thingOptions(t, AreaMac)
	wantUpdate(t, chromeAt(t, o, 0, chromeA), "", 0)
	got := chromeAt(t, o, 1, chromeB)
	if got.Version != chromeB {
		t.Fatalf("thing version = %q, want %q", got.Version, chromeB)
	}
	wantUpdate(t, got, chromeA, 1)
}

func TestTheUpdateStaysWhileTheVersionStays(t *testing.T) {
	o := thingOptions(t, AreaMac)
	chromeAt(t, o, 0, chromeA)
	chromeAt(t, o, 1, chromeB)
	wantUpdate(t, chromeAt(t, o, 2, chromeB), chromeA, 1)
}

func TestASecondUpdateReplacesTheFirst(t *testing.T) {
	o := thingOptions(t, AreaMac)
	chromeAt(t, o, 0, chromeA)
	chromeAt(t, o, 1, chromeB)
	wantUpdate(t, chromeAt(t, o, 2, chromeC), chromeB, 2)
}

// TestAStoredThingWithNoVersionGivesNoUpdate checks the first scan after the
// build that adds the version: the stored row has none, so the scan cannot
// say that the version changed.
func TestAStoredThingWithNoVersionGivesNoUpdate(t *testing.T) {
	o := thingOptions(t, AreaMac)
	chrome := chromeAt(t, o, 0, chromeA)
	execDB(t, o, `UPDATE things SET body = json_remove(body, '$.version') WHERE id = ?`, chrome.ID)
	wantUpdate(t, chromeAt(t, o, 1, chromeB), "", 0)
}

func TestADryScanShowsTheUpdateButDoesNotStoreIt(t *testing.T) {
	o := thingOptions(t, AreaMac)
	chrome := chromeAt(t, o, 0, chromeA)
	writeChrome(t, o.Root, chromeB)
	dry := at(o, 1)
	dry.NoNotifyState = true
	wantUpdate(t, thingOfKind(t, mustThings(t, mustRun(t, dry)), things.KindApp), chromeA, 1)

	rows, _ := thingState(t, o)
	var stored things.Thing
	if err := json.Unmarshal(rows[chrome.ID].Body, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Version != chromeA || stored.UpdatedFrom != "" || stored.UpdatedAt != nil {
		t.Errorf("stored thing has version %q, updated from %q at %v; want the version of the saving scan and no update",
			stored.Version, stored.UpdatedFrom, stored.UpdatedAt)
	}
}

// TestCheckAgainKeepsTheUpdateOfTheScanBefore checks the owner's case: an
// event scan finds the app at a new version, and then "Check again" merges
// a check of one area into the saved output. The update stays on the thing
// when the check is of its own area, which builds it again, and when the
// check is of another area, which takes it from the saved output.
func TestCheckAgainKeepsTheUpdateOfTheScanBefore(t *testing.T) {
	o, _, _ := checkMac(t)
	scanAt(t, o, 0, false)
	writeChrome(t, o.Root, chromeB)
	scanAt(t, o, 1, false)
	for h, area := range []string{AreaMac, AreaCode} {
		out := checkArea(t, o, h+2, area)
		for name, got := range map[string]finding.Output{"output": out, "saved output": savedOutput(t, o)} {
			list, _, _ := outThings(t, got)
			chrome := thingOfKind(t, list, things.KindApp)
			if chrome.UpdatedFrom != chromeA || chrome.UpdatedAt == nil || !chrome.UpdatedAt.Equal(testNow.Add(time.Hour)) {
				t.Errorf("check of %s, %s: thing updated from %q at %v, want from %q at %v",
					area, name, chrome.UpdatedFrom, chrome.UpdatedAt, chromeA, testNow.Add(time.Hour))
			}
		}
	}
}

// TestCarryUpdateGivesNoUpdateWithoutTwoVersions covers the rows that a scan
// of Chrome does not reach: a stored body that cannot be read, and a thing
// of this scan with no version of its own.
func TestCarryUpdateGivesNoUpdateWithoutTwoVersions(t *testing.T) {
	tests := []struct {
		name    string
		version string
		body    string
	}{
		// The version is read before the bad time, so a body read in part
		// would give an update.
		{"a stored body that cannot be read", chromeB, `{"version": "` + chromeA + `", "updated_at": "soon"}`},
		{"a thing with no version", "", `{"version": "` + chromeA + `"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th := things.Thing{Version: tt.version}
			carryUpdate(&th, []byte(tt.body), testNow)
			wantUpdate(t, th, "", 0)
		})
	}
}
