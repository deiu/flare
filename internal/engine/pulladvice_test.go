package engine

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/things"
)

// pulledDocker is a fake Docker with the Alpine image of dir pulled as tag,
// tagged at tagged, with a registry digest of its name so that the tag is
// the pull ref (R575).
func pulledDocker(dir, tag string, tagged time.Time, containers ...docker.Container) *fakeDocker {
	name, _, _ := strings.Cut(tag, ":")
	return &fakeDocker{
		images: []docker.Image{{
			ID: "sha256:n1", Digest: "sha256:d1", Digests: []string{name + "@sha256:d1"}, Tags: []string{tag}, LastTagTime: tagged,
		}},
		fs:         map[string]string{"sha256:n1": dir},
		containers: containers,
	}
}

// pullOptions gives the options of a recording docker area scan after the
// first scan, which never alerts (R69), so that a scan of the test can.
func pullOptions(t *testing.T) Options {
	t.Helper()
	o := ownerDockerOptions(t)
	runFirstScan(t, at(o, -1))
	o.NoNotifyState = false
	return o
}

// scanWith runs one scan at testNow plus after with the fake Docker.
func scanWith(t *testing.T, o Options, d *fakeDocker, after time.Duration) finding.Output {
	t.Helper()
	o.Docker = d.connect
	o.Now = func() time.Time { return testNow.Add(after) }
	return mustRun(t, o)
}

// imageEntry returns the one Docker entry of an output.
func imageEntry(t *testing.T, out finding.Output) things.Thing {
	t.Helper()
	var entries []things.Thing
	for _, th := range mustThings(t, out) {
		if th.Kind == things.KindDockerEntry {
			entries = append(entries, th)
		}
	}
	if len(entries) != 1 {
		t.Fatalf("Docker entries = %v, want one", thingIDs(entries))
	}
	return entries[0]
}

// commandsOf gives every command field of an output, wherever it sits: the
// actions of the findings and things, and the commands of the entries.
func commandsOf(t *testing.T, out finding.Output) []string {
	t.Helper()
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	var cmds []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				if s, ok := x.(string); ok && k == "command" {
					cmds = append(cmds, s)
				}
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(v)
	return cmds
}

// waitStep is the spec sentence of rule 2 for a pull of tag at tagged.
func waitStep(tag string, tagged time.Time) string {
	return "You pulled " + tag + " on " + tagged.In(time.Local).Format("2 January 2006") +
		". The flaws are still in that copy, so a new pull helps only after the image is rebuilt."
}

// stoppedNodeContainer is a stopped container of node:22: the image is used,
// and no container of it runs.
var stoppedNodeContainer = docker.Container{Name: "app", State: "exited", ImageRef: "node:22", ImageID: "sha256:n1"}

func TestAnOutOfSupportTagMovesWithNoPull(t *testing.T) {
	o := pullOptions(t)
	out := scanWith(t, o, pulledDocker(alpineImage(t), "node:16", time.Time{}), 0)
	e := imageEntry(t, out)
	if e.Effort.Code != things.EffortMoveTag {
		t.Errorf("effort = %q, want %q", e.Effort.Code, things.EffortMoveTag)
	}
	if !strings.Contains(e.Action.Title, "node:22") {
		t.Errorf("title = %q, want it to name node:22", e.Action.Title)
	}
	for _, c := range commandsOf(t, out) {
		if strings.Contains(c, "docker pull") {
			t.Errorf("command %q pulls the tag of a release out of support", c)
		}
	}
}

func TestAPullAfterTheFlawsWereShownWaits(t *testing.T) {
	o := pullOptions(t)
	dir := alpineImage(t)
	out := scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stoppedNodeContainer), 0)
	if e := imageEntry(t, out); e.Effort.Code != things.EffortPull || e.When != things.Today {
		t.Fatalf("before the pull: effort %q, when %q; want %q and %q", e.Effort.Code, e.When, things.EffortPull, things.Today)
	}

	tagged := testNow.Add(time.Hour)
	out = scanWith(t, o, pulledDocker(dir, "node:22", tagged, stoppedNodeContainer), 24*time.Hour)
	e := imageEntry(t, out)
	if e.Effort.Code != things.EffortWaitRebuild {
		t.Errorf("effort = %q, want %q", e.Effort.Code, things.EffortWaitRebuild)
	}
	if want := waitStep("node:22", tagged); !slices.Contains(e.Action.Steps, want) {
		t.Errorf("steps = %q, want %q", e.Action.Steps, want)
	}
	if e.When != things.Later {
		t.Errorf("when = %q, want %q", e.When, things.Later)
	}
	if f := muslFinding(t, out); f.Tier != finding.List {
		t.Errorf("tier of the musl finding = %q, want %q", f.Tier, finding.List)
	}
}

func TestAPullThatBringsANewCopyWithTheSameFlawsWaits(t *testing.T) {
	o := pullOptions(t)
	dir := alpineImage(t)
	first := muslFinding(t, scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stoppedNodeContainer), 0))

	// The pull gave the tag another image: a new ID and digest, with the
	// same file system and so the same flaws.
	d := pulledDocker(dir, "node:22", testNow.Add(time.Hour))
	d.images[0].ID, d.images[0].Digest, d.images[0].Digests = "sha256:n2", "sha256:d2", []string{"node@sha256:d2"}
	d.fs = map[string]string{"sha256:n2": dir}
	d.containers = []docker.Container{{Name: "app", State: "exited", ImageRef: "node:22", ImageID: "sha256:n2"}}
	out := scanWith(t, o, d, 24*time.Hour)
	if f := muslFinding(t, out); f.Key == first.Key {
		t.Fatalf("the finding key %s did not change with the new copy, so this test proves nothing", f.Key)
	}
	if e := imageEntry(t, out); e.Effort.Code != things.EffortWaitRebuild {
		t.Errorf("effort = %q, want %q", e.Effort.Code, things.EffortWaitRebuild)
	}
}

func TestARunningImageUnderAttackKeepsItsTierAfterAPull(t *testing.T) {
	o := pullOptions(t)
	dir := alpineImage(t)
	running := docker.Container{Name: "app", State: "running", ImageRef: "node:22", ImageID: "sha256:n1"}
	scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), running), 0)
	out := scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(time.Hour), running), 24*time.Hour)
	e := imageEntry(t, out)
	if e.Effort.Code != things.EffortWaitRebuild || e.When != things.Today {
		t.Errorf("effort %q, when %q; want %q and %q", e.Effort.Code, e.When, things.EffortWaitRebuild, things.Today)
	}
	if f := muslFinding(t, out); f.Tier != finding.Notify {
		t.Errorf("tier of the musl finding = %q, want %q", f.Tier, finding.Notify)
	}
}

func TestAnAlertAfterAPullNamesTheWaitAndNotAPull(t *testing.T) {
	o := pullOptions(t)
	dir := alpineImage(t)
	// A scan that keeps its state shows the flaw, and so starts its clock,
	// but records no alert, so that the scan after the pull is the one that
	// alerts.
	keep := o
	keep.NoNotifyState, keep.KeepState = true, true
	running := docker.Container{Name: "app", State: "running", ImageRef: "node:22", ImageID: "sha256:n1"}
	scanWith(t, keep, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), running), 0)

	// The pull gives the tag a new copy with the same flaws, which a running
	// container uses, so the flaw that attackers use still alerts (R687).
	d := pulledDocker(dir, "node:22", testNow.Add(time.Hour))
	d.images[0].ID, d.images[0].Digest, d.images[0].Digests = "sha256:n2", "sha256:d2", []string{"node@sha256:d2"}
	d.fs = map[string]string{"sha256:n2": dir}
	d.containers = []docker.Container{{Name: "app", State: "running", ImageRef: "node:22", ImageID: "sha256:n2"}}
	out := scanWith(t, o, d, 24*time.Hour)
	if e := imageEntry(t, out); e.Effort.Code != things.EffortWaitRebuild {
		t.Fatalf("effort = %q, want %q", e.Effort.Code, things.EffortWaitRebuild)
	}
	// The feed of the test is days old by now, so the blind alert comes too;
	// only the alert of the flaw counts here.
	key := muslFinding(t, out).Key
	var alerts []finding.Notification
	for _, n := range out.Notifications {
		if slices.Contains(n.FindingKeys, key) {
			alerts = append(alerts, n)
		}
	}
	if len(alerts) != 1 {
		t.Fatalf("notifications = %+v, want one for %s", out.Notifications, key)
	}
	if a, want := alerts[0].Action, imageEntry(t, out).Action.Title; a != want || strings.Contains(a, "Pull a new copy") {
		t.Errorf("alert action = %q, want the title of the entry, %q", a, want)
	}
}

func TestAnUnreadableTagTimePutsTheTierBackWithNoNewAlert(t *testing.T) {
	o := pullOptions(t)
	dir := alpineImage(t)
	out := scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stoppedNodeContainer), 0)
	if len(out.Notifications) != 1 {
		t.Fatalf("notifications of the first sight = %+v, want one", out.Notifications)
	}
	out = scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(time.Hour), stoppedNodeContainer), 24*time.Hour)
	if e := imageEntry(t, out); e.Effort.Code != things.EffortWaitRebuild {
		t.Fatalf("after the pull: effort %q, want %q", e.Effort.Code, things.EffortWaitRebuild)
	}

	out = scanWith(t, o, pulledDocker(dir, "node:22", time.Time{}, stoppedNodeContainer), 48*time.Hour)
	if e := imageEntry(t, out); e.Effort.Code != things.EffortPull || e.When != things.Today {
		t.Errorf("effort %q, when %q; want %q and %q", e.Effort.Code, e.When, things.EffortPull, things.Today)
	}
	// The title of the finding goes back with the tier, so the person reads
	// the pull that helps again.
	if f := muslFinding(t, out); !strings.HasPrefix(f.Action.Title, "Pull ") {
		t.Errorf("finding title = %q, want the pull again", f.Action.Title)
	}
	if len(out.Notifications) != 0 {
		t.Errorf("notifications = %+v, want none: the alert of the first sight holds", out.Notifications)
	}
}

func TestTheFirstSightOfAFlawSurvivesScansThatDidNotSeeTheImages(t *testing.T) {
	tests := []struct {
		name string
		// firstDry makes the scan of the first sight a dry scan.
		firstDry bool
		// between is a scan after the first sight and before the pull.
		between func(t *testing.T, o Options) Options
		want    string
	}{
		{
			name: "a scan with Docker off",
			between: func(t *testing.T, o Options) Options {
				o.Docker = dockerStopped
				return o
			},
			want: things.EffortWaitRebuild,
		},
		{
			// A scan that saves and sees Docker with no image drops every
			// sight, so only the dry scan's not saving keeps it.
			name: "a dry scan",
			between: func(t *testing.T, o Options) Options {
				o.Docker, o.NoNotifyState = (&fakeDocker{}).connect, true
				return o
			},
			want: things.EffortWaitRebuild,
		},
		{
			name:     "a dry first scan stores nothing",
			firstDry: true,
			want:     things.EffortPull,
		},
		{
			name: "an image that leaves drops its sight",
			between: func(t *testing.T, o Options) Options {
				o.Docker = (&fakeDocker{}).connect
				return o
			},
			want: things.EffortPull,
		},
		{
			// The image is there with the fix of musl, so the scan shows no
			// musl flaw, but its Alpine shard is stale: the old data may be
			// why, so the sight stays (R36).
			name: "a stale package shard keeps the rows",
			between: func(t *testing.T, o Options) Options {
				fixed := filepath.Join(resolved(t, t.TempDir()), "fixed")
				writeFile(t, filepath.Join(fixed, "etc", "os-release"), "ID=alpine\nVERSION_ID=3.20.3\n")
				writeFile(t, filepath.Join(fixed, "lib", "apk", "db", "installed"), "P:musl\nV:1.2.5-r1\nA:aarch64\n")
				d := pulledDocker(fixed, "node:22", testNow.Add(-24*time.Hour))
				d.images[0].ID, d.images[0].Digest, d.images[0].Digests = "sha256:n2", "sha256:d2", []string{"node@sha256:d2"}
				d.fs = map[string]string{"sha256:n2": fixed}
				d.containers = []docker.Container{{Name: "app", State: "exited", ImageRef: "node:22", ImageID: "sha256:n2"}}
				execDB(t, o, `UPDATE shard_state SET seq = seq - 1 WHERE shard = ?`, feed.ShardID("Alpine:v3.20"))
				o.Docker, o.FrozenFeed = d.connect, true
				return o
			},
			want: things.EffortWaitRebuild,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := pullOptions(t)
			dir := alpineImage(t)
			first := o
			first.NoNotifyState = tt.firstDry
			scanWith(t, first, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stoppedNodeContainer), 0)
			if tt.between != nil {
				mid := at(tt.between(t, o), 12)
				mustRun(t, mid)
			}
			out := scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(time.Hour), stoppedNodeContainer), 24*time.Hour)
			if e := imageEntry(t, out); e.Effort.Code != tt.want {
				t.Errorf("effort = %q, want %q", e.Effort.Code, tt.want)
			}
		})
	}
}

func TestChecksKeepAndUseTheFirstSight(t *testing.T) {
	tests := []struct {
		name string
		// codeCheck runs a check of the code area before the docker check.
		codeCheck bool
	}{
		{name: "a code check keeps the sight", codeCheck: true},
		{name: "a docker check reads it"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, repo, d := groupMac(t)
			// The whole scan of the Mac shows the flaws of worker:1 for the
			// first time, at testNow plus one hour.
			scanAt(t, o, 1, false)
			if tt.codeCheck {
				checkArea(t, o, 2, AreaCode)
			}
			for i := range d.images {
				if slices.Contains(d.images[i].Tags, "worker:1") {
					d.images[i].LastTagTime = testNow.Add(90 * time.Minute)
				}
			}
			out := checkArea(t, o, 3, AreaDocker)
			id := "docker|from|" + repo + "/Dockerfile|1|worker|pull"
			if e := entryWithID(t, mustThings(t, out), id); e.Effort.Code != things.EffortWaitRebuild {
				t.Errorf("effort of %s = %q, want %q", id, e.Effort.Code, things.EffortWaitRebuild)
			}
		})
	}
}

func TestAFlawThatOnlyADryScanShowedStartsItsClockAtTheFirstSavingScan(t *testing.T) {
	o := pullOptions(t)
	dir := alpineImage(t)
	// A dry scan (an agent's scan) shows the flaw first; it writes
	// findings.first_seen but no sight.
	dry := o
	dry.NoNotifyState = true
	scanWith(t, dry, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stoppedNodeContainer), 0)

	// The tag moves at testNow plus one hour, to the same copy, before any
	// saving scan. The first saving scan has no sight, so the pull stays,
	// and it starts the clock at its own time, testNow plus one day.
	pulled := pulledDocker(dir, "node:22", testNow.Add(time.Hour), stoppedNodeContainer)
	for _, after := range []time.Duration{24 * time.Hour, 48 * time.Hour} {
		if e := imageEntry(t, scanWith(t, o, pulled, after)); e.Effort.Code != things.EffortPull {
			t.Errorf("scan at %v: effort %q, want %q: the pull came before the first saving scan showed the flaw", after, e.Effort.Code, things.EffortPull)
		}
	}

	// A pull after that first saving scan waits.
	out := scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(25*time.Hour), stoppedNodeContainer), 72*time.Hour)
	if e := imageEntry(t, out); e.Effort.Code != things.EffortWaitRebuild {
		t.Errorf("after a pull that follows the first saving scan: effort %q, want %q", e.Effort.Code, things.EffortWaitRebuild)
	}
}

func TestASightIsTheTimeOfTheSavingScanThatShowsTheFlaw(t *testing.T) {
	scan1, scan2 := testNow, testNow.Add(24*time.Hour)
	firstSeen := testNow.Add(-30 * 24 * time.Hour)
	flaw := func(tier string) finding.Finding {
		var f finding.Finding
		f.Component.Kind = inventory.KindImagePackage
		f.Component.Location.ImageRef = "node:22"
		f.VulnID, f.Tier, f.FirstSeen = "CVE-1", tier, firstSeen
		return f
	}
	// The flaw is hidden in the first scan (low, before a KEV listing) and
	// shown in the second: its sight is the second scan, not the first
	// time that a finding of it was seen.
	if got := imageFlawsShown([]finding.Finding{flaw(finding.Hidden)}, scan1); len(got) != 0 {
		t.Errorf("hidden flaw: sights %+v, want none", got)
	}
	got := imageFlawsShown([]finding.Finding{flaw(finding.Top), flaw(finding.List)}, scan2)
	if want := []edb.ImageFlawRow{{Ref: "node:22", Flaw: "CVE-1", FirstShown: scan2}}; !reflect.DeepEqual(got, want) {
		t.Errorf("shown flaw: sights %+v, want %+v", got, want)
	}
}

func TestOnlyAGapThatAnImageReadsKeepsTheSights(t *testing.T) {
	alpine := inventory.Component{Kind: inventory.KindImagePackage, Ecosystem: "Alpine:v3.20", Name: "musl", Version: "1.2.5-r0"}
	ubuntu := inventory.Component{Kind: inventory.KindImagePackage, Ecosystem: "Ubuntu:24.04", Name: "zlib", Version: "1"}
	tests := []struct {
		name    string
		comps   []inventory.Component
		stale   map[string]string
		missing []string
		want    bool
	}{
		{"no gap drops", []inventory.Component{alpine}, nil, nil, true},
		{"a stale package shard of an image keeps", []inventory.Component{alpine}, map[string]string{"alpine-v3.20": "hash"}, nil, false},
		{"a missing package shard of an image keeps", []inventory.Component{alpine, ubuntu}, map[string]string{"ubuntu-24.04": "not in the feed"}, []string{"ubuntu-24.04"}, false},
		{"a stale distro signal shard of an image keeps", []inventory.Component{alpine}, map[string]string{"epss-alpine": "hash"}, nil, false},
		{"a stale kev shard keeps", []inventory.Component{alpine}, map[string]string{feed.ShardKEV: "hash"}, nil, false},
		{"a missing shard of a code ecosystem drops", []inventory.Component{alpine}, map[string]string{"crates.io": "not in the feed"}, []string{"crates.io"}, true},
		{"a missing distro signal shard drops", []inventory.Component{alpine}, map[string]string{"epss-alpine": "not in the feed"}, []string{"epss-alpine"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := imageFeedWhole(Options{}, tt.comps, tt.stale, tt.missing); got != tt.want {
				t.Errorf("drop = %v, want %v", got, tt.want)
			}
		})
	}
}
