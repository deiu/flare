package engine

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

var (
	savedAt = time.Date(2026, 11, 16, 8, 0, 0, 0, time.UTC)
	checkAt = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)
)

// usedImage is an image package of ref that a running container uses, so its
// findings make an entry of the Docker group.
func usedImage(ref string) inventory.Component {
	c := imagePkg(ref)
	c.Docker = &inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{{Name: ref + "-1", State: "running"}}}
	return c
}

// found is a finding of vuln on c at tier, as Run gives it.
func found(c inventory.Component, vuln, tier string) finding.Finding {
	return finding.Finding{
		Key: finding.Key(c, finding.KindVuln, vuln), Component: c, Kind: finding.KindVuln, VulnID: vuln, Tier: tier,
		Action: finding.Action{Type: finding.ActionUpdateApp, Title: "Update " + c.Name, Steps: []string{}},
	}
}

// markedBy gives a finding the mark of an ignore, as applyMarks does.
func markedBy(f finding.Finding) finding.Finding {
	f.Mark = &finding.Mark{Who: "owner", Verdict: "ignore", Date: savedAt}
	return f
}

// scanOf is what a scan saw: the output that it gives is made with the
// functions of Run.
type scanOf struct {
	at             time.Time
	active, marked []finding.Finding
	// kept are things with no active finding, as thingStep keeps a stored
	// thing whose place the scan could not check; notChecked gives a thing ID
	// its not checked reason.
	kept       []finding.Finding
	notChecked map[string]string
	nc         []inventory.NotChecked
	done       []things.Done
}

// output makes the output of the scan as Run makes it, and reads it back
// from JSON, because mergeArea gets the saved output from the store.
func (s scanOf) output(t *testing.T) finding.Output {
	t.Helper()
	out := finding.NewOutput()
	out.Generated = s.at
	list := things.Merge(things.Build(s.active), things.Build(s.kept))
	shown := map[string]bool{}
	for i := range list {
		list[i].NotChecked = s.notChecked[list[i].ID]
		shown[list[i].ID] = true
	}
	nc := append([]inventory.NotChecked{}, s.nc...)
	out.Findings = append([]finding.Finding{}, s.active...)
	if err := fillThings(&out, list, append([]things.Done{}, s.done...), things.IgnoredThings(s.marked, shown), nc); err != nil {
		t.Fatal(err)
	}
	out.Texts = things.Texts(reasonCodes(s.active, s.marked, list, nc))
	out.Marked = append([]finding.Finding{}, s.marked...)
	out.NotChecked = nc
	out.Actions = actionGroups(list, updateFindings(s.active))
	return roundTrip(t, out)
}

// roundTrip gives the output as a reader of its JSON gets it.
func roundTrip(t *testing.T, out finding.Output) finding.Output {
	t.Helper()
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var back finding.Output
	if err := json.Unmarshal(body, &back); err != nil {
		t.Fatal(err)
	}
	return back
}

// merged runs mergeArea and reads its result back from JSON, as the app and
// the store get it.
func merged(t *testing.T, saved, check finding.Output, area string) finding.Output {
	t.Helper()
	out, err := mergeArea(saved, check, area)
	if err != nil {
		t.Fatal(err)
	}
	return roundTrip(t, out)
}

// flatThings gives the things of an output with the Docker group replaced by
// its entries.
func flatThings(t *testing.T, out finding.Output) []things.Thing {
	t.Helper()
	var list []things.Thing
	if err := json.Unmarshal(out.Things, &list); err != nil {
		t.Fatal(err)
	}
	return things.Flatten(list)
}

// thingByID finds a thing of the list by its ID.
func thingByID(list []things.Thing, id string) (things.Thing, bool) {
	i := slices.IndexFunc(list, func(th things.Thing) bool { return th.ID == id })
	if i < 0 {
		return things.Thing{}, false
	}
	return list[i], true
}

// actionKeys gives the finding keys of every action of the output, sorted.
func actionKeys(out finding.Output) []string {
	var keys []string
	for _, g := range out.Actions {
		keys = append(keys, g.FindingKeys...)
	}
	slices.Sort(keys)
	return keys
}

// idOf gives the thing ID of a finding.
func idOf(f finding.Finding) string {
	id, _, _ := things.IDOf(f)
	return id
}

// TestMergeTakesTheCheckedAreaFromTheCheck checks the merge of a check of one
// area into the saved output (R671): the checked area comes from the check,
// the other areas and the scan state from the saved output, and the parts
// made from the things are made again.
func TestMergeTakesTheCheckedAreaFromTheCheck(t *testing.T) {
	zed := found(appComp("/Applications/Zed.app"), "CVE-1", finding.Notify)
	arc := markedBy(found(appComp("/Applications/Arc.app"), "CVE-2", finding.Top))
	lock := found(lockPkg("/code/app/package-lock.json"), "CVE-3", finding.Top)
	lockMarked := markedBy(found(lockPkg("/code/app/package-lock.json"), "CVE-4", finding.Top))
	web := found(usedImage("web:1"), "CVE-5", finding.Notify)
	web2 := found(usedImage("web:1"), "CVE-6", finding.Top)
	api := found(usedImage("api:1"), "CVE-7", finding.Top)
	webMarked := markedBy(found(usedImage("web:1"), "CVE-8", finding.Top))
	// dbMarked is the only finding of its entry, so the entry is ignored.
	dbMarked := markedBy(found(usedImage("db:1"), "CVE-10", finding.Top))
	zedOnly := map[string]string{idOf(zed): things.NotCheckedScanIncomplete}

	t.Run("the things of the other areas come from the saved scan", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed, web}}.output(t)
		check := scanOf{at: checkAt, active: []finding.Finding{web}, kept: []finding.Finding{zed}, notChecked: zedOnly}.output(t)
		got, ok := thingByID(flatThings(t, merged(t, saved, check, AreaDocker)), idOf(zed))
		if !ok || got.NotChecked != "" {
			t.Errorf("Zed = %+v (found %v), want the saved thing with no not_checked", got, ok)
		}
	})

	t.Run("a thing of the checked area that the check lacks leaves", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed, web, api}}.output(t)
		done := []things.Done{{ID: idOf(api), Name: "api:1", Place: things.PlaceMac, Kind: things.KindDockerEntry, When: things.ThisWeek, DoneAt: checkAt}}
		check := scanOf{at: checkAt, active: []finding.Finding{web}, kept: []finding.Finding{zed}, notChecked: zedOnly, done: done}.output(t)
		out := merged(t, saved, check, AreaDocker)
		if _, ok := thingByID(flatThings(t, out), idOf(api)); ok {
			t.Errorf("the api entry is still a thing")
		}
		if slices.ContainsFunc(out.Findings, func(f finding.Finding) bool { return f.Key == api.Key }) {
			t.Errorf("the finding of the api entry is still there")
		}
		var gotDone []things.Done
		if err := json.Unmarshal(out.Done, &gotDone); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(gotDone, done) {
			t.Errorf("done = %+v, want the check's %+v", gotDone, done)
		}
	})

	t.Run("a thing of the checked area that the check could not check stays as saved", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed, web}}.output(t)
		dockerOff := []inventory.NotChecked{{Kind: inventory.KindImagePackage, Name: "Docker", Reason: inventory.ReasonDockerNotRunning}}
		check := scanOf{at: checkAt, kept: []finding.Finding{zed, web}, notChecked: map[string]string{
			idOf(zed): things.NotCheckedScanIncomplete, idOf(web): inventory.ReasonDockerNotRunning,
		}, nc: dockerOff}.output(t)
		out := merged(t, saved, check, AreaDocker)
		want, _ := thingByID(flatThings(t, saved), idOf(web))
		got, ok := thingByID(flatThings(t, out), idOf(web))
		if !ok || got.NotChecked != "" || !reflect.DeepEqual(got.Action, want.Action) {
			t.Errorf("web entry = %+v (found %v), want the saved entry %+v with no not_checked", got, ok, want)
		}
		if !slices.ContainsFunc(out.Findings, func(f finding.Finding) bool { return f.Key == web.Key }) {
			t.Errorf("the saved finding of the web entry is gone")
		}
		if !slices.Contains(actionKeys(out), web.Key) {
			t.Errorf("no action holds the finding of the web entry")
		}
		if out.Check == nil || !maps.Equal(out.Check.NotChecked, map[string]string{idOf(web): inventory.ReasonDockerNotRunning}) {
			t.Errorf("check = %+v, want the web entry as not checked with docker_not_running", out.Check)
		}
	})

	t.Run("a thing that the check could not check keeps its hidden and marked findings", func(t *testing.T) {
		webHidden := found(usedImage("web:1"), "CVE-13", finding.Hidden)
		saved := scanOf{at: savedAt, active: []finding.Finding{zed, web, webHidden}, marked: []finding.Finding{webMarked}}.output(t)
		dockerOff := []inventory.NotChecked{{Kind: inventory.KindImagePackage, Name: "Docker", Reason: inventory.ReasonDockerNotRunning}}
		check := scanOf{at: checkAt, kept: []finding.Finding{zed, web}, notChecked: map[string]string{
			idOf(zed): things.NotCheckedScanIncomplete, idOf(web): inventory.ReasonDockerNotRunning,
		}, nc: dockerOff}.output(t)
		out := merged(t, saved, check, AreaDocker)
		if !slices.Contains(keysOf(out.Findings), webHidden.Key) {
			t.Errorf("findings = %q, want the hidden finding of the web entry kept", keysOf(out.Findings))
		}
		if !slices.Contains(keysOf(out.Marked), webMarked.Key) {
			t.Errorf("marked = %q, want the marked finding of the web entry kept", keysOf(out.Marked))
		}
	})

	t.Run("a thing ignored whole stays ignored only where the check could not read", func(t *testing.T) {
		lockOnly := markedBy(found(lockPkg("/code/lib/package-lock.json"), "CVE-14", finding.Top))
		for _, tt := range []struct {
			name   string
			area   string
			marked finding.Finding
			nc     []inventory.NotChecked
			failed []string
			absent bool // the check found no Docker on the Mac
			kept   bool
		}{
			{"a Docker entry while Docker is off", AreaDocker, dbMarked,
				[]inventory.NotChecked{{Kind: inventory.KindImagePackage, Name: "Docker", Reason: inventory.ReasonDockerNotRunning}}, nil, false, true},
			// That Docker is gone is a guess from the files of the Mac, and no
			// proof that its images are.
			{"a Docker entry while no Docker is found", AreaDocker, dbMarked, nil, nil, true, true},
			{"a Docker entry that a check with Docker on no longer finds", AreaDocker, dbMarked, nil, nil, false, false},
			{"a repo whose chosen folder is gone", AreaCode, lockOnly,
				[]inventory.NotChecked{{Kind: inventory.KindPackage, Name: "code", Location: "/code", Reason: inventory.ReasonFolderNotFound}}, nil, false, true},
			{"a repo outside the folder that is gone", AreaCode, lockOnly,
				[]inventory.NotChecked{{Kind: inventory.KindPackage, Name: "other", Location: "/other", Reason: inventory.ReasonFolderNotFound}}, nil, false, false},
			{"a repo while the code area failed", AreaCode, lockOnly, nil, []string{AreaCode}, false, true},
		} {
			t.Run(tt.name, func(t *testing.T) {
				saved := scanOf{at: savedAt, active: []finding.Finding{zed}, marked: []finding.Finding{tt.marked}}.output(t)
				check := scanOf{at: checkAt, kept: []finding.Finding{zed}, notChecked: zedOnly, nc: tt.nc}.output(t)
				check.FailedAreas = tt.failed
				check.DockerNotInstalled = tt.absent
				out := merged(t, saved, check, tt.area)
				if got := slices.Contains(keysOf(out.Marked), tt.marked.Key); got != tt.kept {
					t.Errorf("marked holds the ignored finding: %v, want %v", got, tt.kept)
				}
				var ignored []things.Ignored
				if err := json.Unmarshal(out.Ignored, &ignored); err != nil {
					t.Fatal(err)
				}
				if got := slices.ContainsFunc(ignored, func(ig things.Ignored) bool { return ig.ID == idOf(tt.marked) }); got != tt.kept {
					t.Errorf("ignored holds the thing: %v, want %v", got, tt.kept)
				}
			})
		}
	})

	t.Run("whether Docker is installed comes only from a check of the docker area that ran", func(t *testing.T) {
		for _, tt := range []struct {
			name          string
			area          string
			saved, check  bool
			failed, wants bool
		}{
			{"a docker check that finds no Docker", AreaDocker, false, true, false, true},
			{"a docker check that finds Docker again", AreaDocker, true, false, false, false},
			{"a docker check that failed keeps the saved answer", AreaDocker, true, false, true, true},
			{"a check of another area keeps the saved answer", AreaCode, true, false, false, true},
		} {
			t.Run(tt.name, func(t *testing.T) {
				saved := scanOf{at: savedAt, active: []finding.Finding{zed}}.output(t)
				saved.DockerNotInstalled = tt.saved
				check := scanOf{at: checkAt, active: []finding.Finding{zed}}.output(t)
				check.DockerNotInstalled = tt.check
				if tt.failed {
					check.FailedAreas = []string{tt.area}
				}
				if got := merged(t, saved, check, tt.area).DockerNotInstalled; got != tt.wants {
					t.Errorf("docker_not_installed = %v, want %v", got, tt.wants)
				}
			})
		}
	})

	t.Run("a not checked thing that the saved scan lacks comes from the check", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed}}.output(t)
		check := scanOf{at: checkAt, kept: []finding.Finding{zed, api}, notChecked: map[string]string{
			idOf(zed): things.NotCheckedScanIncomplete, idOf(api): inventory.ReasonDockerNotRunning,
		}}.output(t)
		out := merged(t, saved, check, AreaDocker)
		got, ok := thingByID(flatThings(t, out), idOf(api))
		if !ok || got.NotChecked != inventory.ReasonDockerNotRunning {
			t.Errorf("api entry = %+v (found %v), want it with docker_not_running", got, ok)
		}
		if out.Check == nil || out.Check.NotChecked[idOf(api)] != inventory.ReasonDockerNotRunning {
			t.Errorf("check = %+v, want the api entry as not checked", out.Check)
		}
	})

	t.Run("findings, marked findings and not checked entries split by area", func(t *testing.T) {
		worktree := inventory.NotChecked{Kind: inventory.KindPackage, Name: "x", Location: "/code/app/.wt/x", Reason: inventory.ReasonLinkedWorktree}
		savedApp := inventory.NotChecked{Kind: inventory.KindApp, Name: "Foo", Location: "/Applications/Foo.app", Reason: inventory.ReasonNotInMapping}
		savedImage := inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "old", Location: "old:1", Reason: inventory.ReasonDistroNotInFeed}
		checkApp := inventory.NotChecked{Kind: inventory.KindApp, Name: "Bar", Location: "/Applications/Bar.app", Reason: inventory.ReasonNotInMapping}
		checkImage := inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "new", Location: "new:1", Reason: inventory.ReasonDistroNotInFeed}
		saved := scanOf{at: savedAt, active: []finding.Finding{zed, lock, web}, marked: []finding.Finding{arc, lockMarked},
			nc: []inventory.NotChecked{savedApp, worktree, savedImage}}.output(t)
		zedNew := found(appComp("/Applications/Zed.app"), "CVE-9", finding.Top)
		check := scanOf{at: checkAt, active: []finding.Finding{zedNew, web2}, marked: []finding.Finding{webMarked},
			nc: []inventory.NotChecked{worktree, checkImage, checkApp}}.output(t)
		out := merged(t, saved, check, AreaDocker)
		if got, want := keysOf(out.Findings), sortedKeys(zed, lock, web2); !slices.Equal(got, want) {
			t.Errorf("findings = %q, want %q", got, want)
		}
		if got, want := keysOf(out.Marked), sortedKeys(arc, lockMarked, webMarked); !slices.Equal(got, want) {
			t.Errorf("marked = %q, want %q", got, want)
		}
		want := []inventory.NotChecked{savedApp, worktree, checkImage}
		if len(out.NotChecked) != len(want) || slices.ContainsFunc(want, func(e inventory.NotChecked) bool { return !slices.Contains(out.NotChecked, e) }) {
			t.Errorf("not checked = %+v, want the set %+v", out.NotChecked, want)
		}
	})

	t.Run("progress, actions, ignored and texts come from the merged parts", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed}, marked: []finding.Finding{arc},
			nc: []inventory.NotChecked{{Kind: inventory.KindApp, Name: "Foo", Reason: inventory.ReasonNotInMapping}}}.output(t)
		check := scanOf{at: checkAt, active: []finding.Finding{web}, marked: []finding.Finding{dbMarked},
			nc: []inventory.NotChecked{{Kind: inventory.KindImagePackage, Name: "new", Reason: inventory.ReasonDistroNotInFeed}}}.output(t)
		out := merged(t, saved, check, AreaDocker)
		var progress things.Progress
		if err := json.Unmarshal(out.Progress, &progress); err != nil {
			t.Fatal(err)
		}
		left := 0
		for _, p := range progress {
			left += p.Left
		}
		if left != 2 {
			t.Errorf("progress = %+v, want 2 Today things left", progress)
		}
		if got := actionKeys(out); !slices.Contains(got, zed.Key) || !slices.Contains(got, web.Key) {
			t.Errorf("action keys = %q, want %s and %s", got, zed.Key, web.Key)
		}
		var ignored []things.Ignored
		if err := json.Unmarshal(out.Ignored, &ignored); err != nil {
			t.Fatal(err)
		}
		var ignoredIDs []string
		for _, ig := range ignored {
			ignoredIDs = append(ignoredIDs, ig.ID)
		}
		if !slices.Contains(ignoredIDs, idOf(arc)) || !slices.Contains(ignoredIDs, idOf(dbMarked)) {
			t.Errorf("ignored = %q, want %s and %s", ignoredIDs, idOf(arc), idOf(dbMarked))
		}
		for _, code := range []string{inventory.ReasonNotInMapping, inventory.ReasonDistroNotInFeed} {
			if _, ok := out.Texts[code]; !ok {
				t.Errorf("texts lack %s", code)
			}
		}
	})

	t.Run("the scan state comes from the saved scan", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed}}.output(t)
		saved.FeedSeq = 10
		saved.Errors = []string{"a lock file could not be read"}
		saved.FailedAreas = []string{AreaCode}
		saved.Stale = map[string]string{"npm": "old"}
		saved.Storage = finding.Storage{DataBytes: 5, LimitBytes: 9}
		check := scanOf{at: checkAt, active: []finding.Finding{web}}.output(t)
		check.FeedSeq = 11
		check.Errors = []string{"an image could not be read"}
		check.Notifications = []finding.Notification{{VulnID: web.VulnID, Title: "Update openssl", FindingKeys: []string{web.Key}, Key: web.Key}}
		check.Banner = finding.BannerFor(check.Notifications, nil)
		out := merged(t, saved, check, AreaDocker)
		if !out.Generated.Equal(savedAt) || out.FeedSeq != 10 || !slices.Equal(out.Errors, saved.Errors) ||
			!slices.Equal(out.FailedAreas, saved.FailedAreas) || !maps.Equal(out.Stale, saved.Stale) || out.Storage != saved.Storage {
			t.Errorf("scan state = %v %d %q %q %v %+v, want the saved one", out.Generated, out.FeedSeq, out.Errors, out.FailedAreas, out.Stale, out.Storage)
		}
		if !reflect.DeepEqual(out.Notifications, check.Notifications) || !reflect.DeepEqual(out.Banner, check.Banner) {
			t.Errorf("notifications %+v and banner %+v, want the check's", out.Notifications, out.Banner)
		}
		if c := out.Check; c == nil || c.Area != AreaDocker || !c.Generated.Equal(checkAt) || c.FeedSeq != 11 || !slices.Equal(c.Errors, check.Errors) {
			t.Errorf("check = %+v, want area docker, the time, the seq and the errors of the check", c)
		}
	})

	t.Run("the check block of a check with no error has empty lists", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed}}.output(t)
		check := scanOf{at: checkAt, active: []finding.Finding{web}}.output(t)
		check.Errors = nil
		out, err := mergeArea(saved, check, AreaDocker)
		if err != nil {
			t.Fatal(err)
		}
		if out.Check == nil || out.Check.Errors == nil || out.Check.NotChecked == nil {
			t.Errorf("check = %+v, want errors and not_checked that are empty and not null", out.Check)
		}
	})

	t.Run("area_scans", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed}}.output(t)
		check := scanOf{at: checkAt, active: []finding.Finding{web}}.output(t)
		out := merged(t, saved, check, AreaDocker)
		want := map[string]time.Time{AreaMac: savedAt, AreaCode: savedAt, AreaDocker: checkAt}
		if !maps.EqualFunc(out.AreaScans, want, time.Time.Equal) {
			t.Errorf("area_scans with none saved = %v, want %v", out.AreaScans, want)
		}
		// An earlier check of the Docker area made its part newer.
		dockerCheck := savedAt.Add(30 * time.Minute)
		saved.AreaScans = map[string]time.Time{AreaMac: savedAt, AreaCode: savedAt, AreaDocker: dockerCheck}
		out = merged(t, saved, check, AreaCode)
		want = map[string]time.Time{AreaMac: savedAt, AreaCode: checkAt, AreaDocker: dockerCheck}
		if !maps.EqualFunc(out.AreaScans, want, time.Time.Equal) {
			t.Errorf("area_scans with some saved = %v, want %v", out.AreaScans, want)
		}
		if !saved.AreaScans[AreaCode].Equal(savedAt) {
			t.Errorf("the merge changed the area_scans of the saved output")
		}
	})

	t.Run("a check of an area that failed keeps its saved time and not checked entries", func(t *testing.T) {
		// A failed area read nothing, so the agent must not read it as
		// fresh (spec 2, anti-goal 3).
		savedImage := inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "old", Location: "old:1", Reason: inventory.ReasonDistroNotInFeed}
		checkImage := inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "new", Location: "new:1", Reason: inventory.ReasonDistroNotInFeed}
		saved := scanOf{at: savedAt, active: []finding.Finding{zed, web}, nc: []inventory.NotChecked{savedImage}}.output(t)
		check := scanOf{at: checkAt, kept: []finding.Finding{zed, web}, nc: []inventory.NotChecked{checkImage}, notChecked: map[string]string{
			idOf(zed): things.NotCheckedScanIncomplete, idOf(web): things.NotCheckedScanIncomplete,
		}}.output(t)
		check.FailedAreas = []string{AreaDocker}
		out := merged(t, saved, check, AreaDocker)
		if !out.AreaScans[AreaDocker].Equal(savedAt) {
			t.Errorf("area_scans[docker] = %v, want the saved %v", out.AreaScans[AreaDocker], savedAt)
		}
		if !slices.Equal(out.NotChecked, []inventory.NotChecked{savedImage}) {
			t.Errorf("not checked = %+v, want the saved %+v", out.NotChecked, savedImage)
		}
	})

	t.Run("a check that changes nothing leaves the things as saved", func(t *testing.T) {
		// Two entries that the full scan kept with Docker off: no finding
		// ranks them, so their order is the one that thingStep gave, by ID,
		// and the group view gives them in another order.
		from := usedImage("node:16")
		from.Docker.Containers = nil
		from.Docker.Froms = []inventory.FromRef{{Dockerfile: "/code/app/Dockerfile", Repo: "/code/app", Ref: "node:16", Shipped: true, Stage: "0"}}
		pulled := found(from, "CVE-11", finding.Top)
		kept := []finding.Finding{found(usedImage("web:1"), "CVE-12", finding.Top), pulled}
		off := map[string]string{idOf(kept[0]): inventory.ReasonDockerNotRunning, idOf(pulled): inventory.ReasonDockerNotRunning}
		saved := scanOf{at: savedAt, active: []finding.Finding{zed}, kept: kept, notChecked: off}.output(t)
		incomplete := map[string]string{idOf(kept[0]): things.NotCheckedScanIncomplete, idOf(pulled): things.NotCheckedScanIncomplete}
		check := scanOf{at: checkAt, active: []finding.Finding{zed}, kept: kept, notChecked: incomplete}.output(t)
		var want, got []things.Thing
		if err := json.Unmarshal(saved.Things, &want); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(merged(t, saved, check, AreaMac).Things, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("things = %+v, want the saved %+v", got, want)
		}
	})

	t.Run("the Docker group is made again", func(t *testing.T) {
		saved := scanOf{at: savedAt, active: []finding.Finding{zed, web, api}}.output(t)
		for _, tt := range []struct {
			name   string
			active []finding.Finding
			want   []string
		}{
			{"a check that holds one entry", []finding.Finding{web}, []string{idOf(web)}},
			{"a check that holds none", nil, nil},
		} {
			t.Run(tt.name, func(t *testing.T) {
				check := scanOf{at: checkAt, active: tt.active}.output(t)
				out := merged(t, saved, check, AreaDocker)
				_, group := outGroup(t, out)
				switch {
				case tt.want == nil && group != nil:
					t.Errorf("group = %+v, want no group thing", group)
				case tt.want != nil && group == nil:
					t.Errorf("no group thing, want one with %q", tt.want)
				case tt.want != nil && !slices.Equal(thingIDs(things.Flatten([]things.Thing{*group})), tt.want):
					t.Errorf("group entries = %q, want %q", thingIDs(things.Flatten([]things.Thing{*group})), tt.want)
				}
			})
		}
	})
}

// sortedKeys gives the keys of the findings, sorted, as Run sorts them.
func sortedKeys(fs ...finding.Finding) []string {
	return slices.Sorted(slices.Values(keysOf(fs)))
}
