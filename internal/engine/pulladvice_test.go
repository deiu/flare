package engine

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/finding"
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

// scanWith runs one scan at testNow plus d with the fake Docker.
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

var stopped = docker.Container{Name: "app", State: "exited", ImageRef: "node:22", ImageID: "sha256:n1"}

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
	out := scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stopped), 0)
	if e := imageEntry(t, out); e.Effort.Code != things.EffortPull || e.When != things.Today {
		t.Fatalf("before the pull: effort %q, when %q; want %q and %q", e.Effort.Code, e.When, things.EffortPull, things.Today)
	}

	tagged := testNow.Add(time.Hour)
	out = scanWith(t, o, pulledDocker(dir, "node:22", tagged, stopped), 24*time.Hour)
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
	first := muslFinding(t, scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stopped), 0))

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

func TestAnUnreadableTagTimePutsTheTierBackWithNoNewAlert(t *testing.T) {
	o := pullOptions(t)
	dir := alpineImage(t)
	out := scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stopped), 0)
	if len(out.Notifications) != 1 {
		t.Fatalf("notifications of the first sight = %+v, want one", out.Notifications)
	}
	scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(time.Hour), stopped), 24*time.Hour)

	out = scanWith(t, o, pulledDocker(dir, "node:22", time.Time{}, stopped), 48*time.Hour)
	if e := imageEntry(t, out); e.Effort.Code != things.EffortPull || e.When != things.Today {
		t.Errorf("effort %q, when %q; want %q and %q", e.Effort.Code, e.When, things.EffortPull, things.Today)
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
		between func(o Options, dir string) Options
		want    string
	}{
		{
			name: "a scan with Docker off",
			between: func(o Options, dir string) Options {
				o.Docker = dockerStopped
				return o
			},
			want: things.EffortWaitRebuild,
		},
		{
			// A scan that saves and sees Docker with no image drops every
			// sight, so only the dry scan's not saving keeps it.
			name: "a dry scan",
			between: func(o Options, dir string) Options {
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
			between: func(o Options, dir string) Options {
				o.Docker = (&fakeDocker{}).connect
				return o
			},
			want: things.EffortPull,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := pullOptions(t)
			dir := alpineImage(t)
			first := o
			first.NoNotifyState = tt.firstDry
			scanWith(t, first, pulledDocker(dir, "node:22", testNow.Add(-24*time.Hour), stopped), 0)
			if tt.between != nil {
				mid := at(tt.between(o, dir), 12)
				mustRun(t, mid)
			}
			out := scanWith(t, o, pulledDocker(dir, "node:22", testNow.Add(time.Hour), stopped), 24*time.Hour)
			if e := imageEntry(t, out); e.Effort.Code != tt.want {
				t.Errorf("effort = %q, want %q", e.Effort.Code, tt.want)
			}
		})
	}
}

func TestAChecksKeepAndUseTheFirstSight(t *testing.T) {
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
