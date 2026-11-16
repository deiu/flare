package engine

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/things"
)

// checkArea runs the check of one area at testNow plus h hours, as the app
// runs "Check again" while notifications are off: one area, merged into
// the saved scan, with the state kept (R670, R672).
func checkArea(t *testing.T, o Options, h int, area string) finding.Output {
	t.Helper()
	o = at(o, h)
	o.Areas, o.Merge = []string{area}, true
	o.NoNotifyState, o.KeepState = true, true
	return mustRun(t, o)
}

// checkMac is the Mac of groupMac with a thing in each area: the Docker
// group, a repo with a Python lock file of pillow 9.5.0 beside its
// Dockerfile, and an old Chrome in the Applications folder.
func checkMac(t *testing.T) (Options, string, *fakeDocker) {
	t.Helper()
	o, repo, d := groupMac(t)
	writeRequirements(t, repo, "pillow==9.5.0\n")
	writeChrome(t, o.Root, "100.0.4896.60")
	return o, repo, d
}

// savedJSON reads the JSON of the saved output.
func savedJSON(t *testing.T, o Options) []byte {
	t.Helper()
	var body []byte
	if err := withDB(o, func(db *edb.DB) error {
		b, ok, err := db.LastOutput()
		if err == nil && !ok {
			err = errors.New("no saved output")
		}
		body = b
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return body
}

// savedOutput reads the saved output as a reader of its JSON gets it.
func savedOutput(t *testing.T, o Options) finding.Output {
	t.Helper()
	var out finding.Output
	if err := json.Unmarshal(savedJSON(t, o), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// savedParts reads each top-level field of the saved output as plain JSON
// values, so two outputs compare by what they say and not by their bytes.
func savedParts(t *testing.T, o Options) map[string]any {
	t.Helper()
	var parts map[string]any
	if err := json.Unmarshal(savedJSON(t, o), &parts); err != nil {
		t.Fatal(err)
	}
	return parts
}

// asSet gives the entries of a JSON list as their sorted JSON texts.
func asSet(t *testing.T, list any) []string {
	t.Helper()
	items, _ := list.([]any)
	out := []string{}
	for _, item := range items {
		b, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	slices.Sort(out)
	return out
}

// areasOf gives the areas that the things of an output belong to.
func areasOf(t *testing.T, out finding.Output) map[string]bool {
	t.Helper()
	list, _, _ := outThings(t, out)
	areas := map[string]bool{}
	for _, th := range list {
		areas[things.KindArea(th.Kind)] = true
	}
	return areas
}

// sameParts reports each named field that differs between two saved
// outputs.
func sameParts(t *testing.T, before, after map[string]any, fields ...string) {
	t.Helper()
	for _, k := range fields {
		if !reflect.DeepEqual(before[k], after[k]) {
			b, _ := json.Marshal(before[k])
			a, _ := json.Marshal(after[k])
			t.Errorf("saved %s changed:\nbefore %s\nafter  %s", k, b, a)
		}
	}
}

func TestACheckThatFindsNoChangeLeavesTheSavedScanAsItWas(t *testing.T) {
	for _, area := range allAreas {
		t.Run(area, func(t *testing.T) {
			o, repo, _ := checkMac(t)
			// A second repo is ignored, so the saved scan has marked
			// findings and an ignored thing: in the checked area for the
			// code row, in another area for the others.
			ignored := resolved(t, t.TempDir())
			writeRequirements(t, ignored, "requests==2.31.0\n")
			saveFolders(t, o, repo, ignored)
			ignoreAt(t, o, 1, repoThing(t, scanAt(t, o, 1, false), ignored).ID)
			scanAt(t, o, 2, false)
			// A saved scan with things in each area shows a merge that
			// drops or reorders the part of another area.
			saved := savedOutput(t, o)
			if got := areasOf(t, saved); len(got) != len(allAreas) {
				t.Fatalf("the saved scan has things of the areas %v, want all of %v", got, allAreas)
			}
			if len(saved.Marked) == 0 || len(outIgnored(t, saved)) == 0 {
				t.Fatalf("the saved scan has %d marked findings and the ignored things %s, want both", len(saved.Marked), saved.Ignored)
			}
			before := savedParts(t, o)

			checkArea(t, o, 3, area)
			after := savedParts(t, o)
			sameParts(t, before, after, "things", "findings", "marked", "actions", "progress", "ignored", "texts", "generated")
			if b, a := asSet(t, before["not_checked"]), asSet(t, after["not_checked"]); !slices.Equal(b, a) {
				t.Errorf("saved not_checked changed:\nbefore %v\nafter  %v", b, a)
			}
			saved = savedOutput(t, o)
			for _, other := range allAreas {
				want := testNow.Add(2 * time.Hour)
				if other == area {
					want = testNow.Add(3 * time.Hour)
				}
				if got := saved.AreaScans[other]; !got.Equal(want) {
					t.Errorf("area_scans[%s] = %v, want %v", other, got, want)
				}
			}
			if saved.Check != nil {
				t.Errorf("the saved output has the check block %+v, want none", saved.Check)
			}
		})
	}
}

func TestACheckOfAFixedImageMakesItDone(t *testing.T) {
	o, repo, d := checkMac(t)
	first := scanAt(t, o, 1, false)
	const entry = "docker|containers|web:1"
	fixed := entryWithID(t, mustThings(t, first), entry)
	if fixed.When != things.Today {
		t.Fatalf("entry %s is %s, want it on Today so that the progress counts it", entry, fixed.When)
	}
	_, _, firstProgress := outThings(t, first)

	// The image is removed, and with it the container that ran it.
	d.images = slices.DeleteFunc(d.images, func(img docker.Image) bool { return slices.Contains(img.Tags, "web:1") })
	d.containers = nil
	out := checkArea(t, o, 2, AreaDocker)

	for name, got := range map[string]finding.Output{"returned": out, "saved": savedOutput(t, o)} {
		_, done, progress := outThings(t, got)
		if !slices.ContainsFunc(done, func(dn things.Done) bool { return dn.ID == entry }) {
			t.Errorf("%s done = %+v, want %s", name, done, entry)
		}
		if want := firstProgress[fixed.Place].Done + 1; progress[fixed.Place].Done != want {
			t.Errorf("%s progress of %s = %+v, want %d done", name, fixed.Place, progress[fixed.Place], want)
		}
		if th := repoThing(t, got, repo); th.NotChecked != "" {
			t.Errorf("%s repo thing is not checked (%s), want it as the whole scan saw it", name, th.NotChecked)
		}
	}
}

func TestADockerCheckWithDockerOffKeepsTheImageThings(t *testing.T) {
	o, _, _ := checkMac(t)
	first := scanAt(t, o, 1, false)
	before := savedParts(t, o)
	if got := mustThings(t, savedOutput(t, o)); !reflect.DeepEqual(got, mustThings(t, first)) {
		t.Fatalf("the saved things differ from the things of the whole scan")
	}

	o.Docker = dockerStopped
	out := checkArea(t, o, 2, AreaDocker)
	sameParts(t, before, savedParts(t, o), "findings", "actions")
	// The things compare by entry: the group itself says now that Docker is
	// off, and drops the FROM line that Docker no longer shows as not
	// pulled, as a whole scan with Docker off does.
	if b, a := mustThings(t, first), mustThings(t, savedOutput(t, o)); !reflect.DeepEqual(b, a) {
		t.Errorf("saved things changed:\nbefore %+v\nafter  %+v", b, a)
	}

	for name, got := range map[string]finding.Output{"returned": out, "saved": savedOutput(t, o)} {
		_, done, _ := outThings(t, got)
		for _, dn := range done {
			if things.KindArea(dn.Kind) == AreaDocker {
				t.Errorf("%s done holds %s, want no Docker thing done while Docker is off", name, dn.ID)
			}
		}
	}
	// Each entry that holds a finding of an image package is named as not
	// checked, so the app says "could not check" and not "fixed".
	images := map[string]bool{}
	for _, f := range first.Findings {
		if f.Component.Kind == inventory.KindImagePackage {
			images[f.Key] = true
		}
	}
	if out.Check == nil {
		t.Fatal("the output of a check has no check block")
	}
	n := 0
	for _, e := range mustThings(t, first) {
		if !slices.ContainsFunc(e.FindingKeys, func(k string) bool { return images[k] }) {
			continue
		}
		n++
		if got := out.Check.NotChecked[e.ID]; got != inventory.ReasonDockerNotRunning {
			t.Errorf("check.not_checked[%s] = %q, want %q", e.ID, got, inventory.ReasonDockerNotRunning)
		}
	}
	if n == 0 {
		t.Fatal("the whole scan has no image entry")
	}
}

func TestOnlyACheckOfTheAppChangesTheSavedScan(t *testing.T) {
	tests := []struct {
		name   string
		change func(o *Options, repo string)
		bad    bool
	}{
		{"a one-area scan with no merge", func(o *Options, _ string) {
			o.Areas, o.NoNotifyState, o.KeepState = []string{AreaCode}, true, true
		}, false},
		{"a merge with folders is a bad option", func(o *Options, repo string) {
			o.Areas, o.Merge, o.NoNotifyState, o.KeepState = []string{AreaCode}, true, true, true
			o.Folders = []string{repo}
		}, true},
		{"a merge with two areas is a bad option", func(o *Options, _ string) {
			o.Areas, o.Merge, o.NoNotifyState, o.KeepState = []string{AreaCode, AreaDocker}, true, true, true
		}, true},
		{"a dry merge is a bad option", func(o *Options, _ string) {
			o.Areas, o.Merge, o.NoNotifyState, o.KeepState = []string{AreaCode}, true, true, false
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := resolved(t, t.TempDir())
			writeRequirements(t, repo, "pillow==9.5.0\n")
			o := tomorrowOptions(t, repo)
			scanAt(t, o, 1, false)
			before := savedJSON(t, o)
			// A second flaw in the repo, so a scan that merged would change
			// the saved scan.
			writeRequirements(t, repo, "pillow==9.5.0\nrequests==2.31.0\n")
			c := at(o, 2)
			tt.change(&c, repo)
			_, _, err := Run(context.Background(), c)
			if tt.bad != errors.Is(err, ErrBadOptions) || (!tt.bad && err != nil) {
				t.Fatalf("Run error = %v, want a bad option: %v", err, tt.bad)
			}
			if after := savedJSON(t, o); string(after) != string(before) {
				t.Errorf("the saved scan changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

func TestACheckWithNoSavedScanScansNothing(t *testing.T) {
	tests := []struct {
		name  string
		saved string // the saved output; empty is a fresh data folder
	}{
		{"a fresh data folder", ""},
		{"a saved scan of another schema", `{"schema":3,"things":[],"done":[]}`},
		{"a saved scan that does not parse", `{"schema":`},
		{"a saved scan whose things do not parse", `{"schema":4,"things":{"a":1},"done":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := codeOptions(t, builtFeed(t, "seq1"))
			if tt.saved != "" {
				saveRaw(t, o, tt.saved)
			}
			// The count is the rule: a check with nothing to merge into
			// must not read the Mac.
			connects := 0
			o.Docker = func(context.Context, string) (docker.API, error) {
				connects++
				return nil, docker.ErrNotRunning
			}
			o.Folders, o.Areas, o.Merge, o.KeepState = nil, []string{AreaDocker}, true, true
			if _, _, err := Run(context.Background(), o); !errors.Is(err, ErrNoScan) {
				t.Fatalf("Run error = %v, want ErrNoScan", err)
			}
			if connects != 0 {
				t.Errorf("Docker was connected %d times, want none", connects)
			}
			var after []byte
			if err := withDB(o, func(db *edb.DB) error {
				var err error
				after, _, err = db.LastOutput()
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if string(after) != tt.saved {
				t.Errorf("saved output = %q, want it as it was: %q", after, tt.saved)
			}
		})
	}
}

// saveRaw stores body as the saved output.
func saveRaw(t *testing.T, o Options, body string) {
	t.Helper()
	if err := withDB(o, func(db *edb.DB) error { return db.SaveOutput([]byte(body), testNow) }); err != nil {
		t.Fatal(err)
	}
}

// lastComplete reads the end of the last complete scan.
func lastComplete(t *testing.T, o Options) time.Time {
	t.Helper()
	var st edb.AlertState
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		st, err = db.AlertState()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return st.LastComplete
}

func TestACheckDoesNotCountAsACompleteScan(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeRequirements(t, repo, "pillow==9.5.0\n")
	o := tomorrowOptions(t, repo)
	scanAt(t, o, 1, false)
	whole := testNow.Add(time.Hour)
	if got := lastComplete(t, o); !got.Equal(whole) {
		t.Fatalf("last complete = %v after the whole scan, want %v", got, whole)
	}
	checkArea(t, o, 5, AreaMac)
	if got := lastComplete(t, o); !got.Equal(whole) {
		t.Errorf("last complete = %v after a check, want the whole scan at %v", got, whole)
	}
}

// TestACheckThatTellsDoesNotEndTheFirstScan checks the controller ruling of
// R672: the first scan that records its notifications must see every area,
// else the old findings of the other areas alert as new at the next full
// scan. The whole scan before the check keeps its state without telling
// (R670), so it does not end the first scan either.
func TestACheckThatTellsDoesNotEndTheFirstScan(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeRequirements(t, repo, "pillow==9.5.0\n")
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Folders, o.Areas = nil, nil
	saveFolders(t, o, repo)
	keep := at(o, 1)
	keep.NoNotifyState, keep.KeepState = true, true
	mustRun(t, keep)

	check := at(o, 2)
	check.Areas, check.Merge, check.NoNotifyState = []string{AreaCode}, true, false
	mustRun(t, check)
	if st := blindState(t, o); !st.FirstScan.IsZero() {
		t.Errorf("first scan ended at %v by a check, want it still open", st.FirstScan)
	}
}

// toolchainFirstStep gives the first step of the action of the Go toolchain
// finding of an output.
func toolchainFirstStep(t *testing.T, out finding.Output) string {
	t.Helper()
	for _, f := range out.Findings {
		if f.Component.Runtime != nil && f.Component.Runtime.Manager == inventory.ManagerGoToolchain && len(f.Action.Steps) > 0 {
			return f.Action.Steps[0]
		}
	}
	t.Fatalf("no Go toolchain finding with steps in %v", keysOf(out.Findings))
	return ""
}

// TestAMacCheckNeverSaysThatNoGoModNeedsAToolchain checks a builder choice of
// R671: a mac check has no code components, so the toolchain step of the
// check must make the claim of a scan that did not read the code folders,
// never the "no go.mod asks for it" claim of the whole scan.
func TestAMacCheckNeverSaysThatNoGoModNeedsAToolchain(t *testing.T) {
	code := resolved(t, t.TempDir())
	o := tomorrowOptions(t, code)
	o.Home = resolved(t, o.Home)
	writeFakeGo(t, filepath.Join(o.Home, "go", "pkg", "mod", "golang.org", "toolchain@v0.0.1-go1.22.1.darwin-arm64"), "go1.22.1")

	noGoMod := toolchainFirstStep(t, scanAt(t, o, 1, false))
	dry := at(o, 2)
	dry.Areas, dry.NoNotifyState = []string{AreaMac}, true
	unread := toolchainFirstStep(t, mustRun(t, dry))
	if noGoMod == unread {
		t.Fatalf("the whole scan and a mac scan give the same step %q, want two claims", noGoMod)
	}

	out := checkArea(t, o, 3, AreaMac)
	for name, got := range map[string]finding.Output{"returned": out, "saved": savedOutput(t, o)} {
		if step := toolchainFirstStep(t, got); step != unread {
			t.Errorf("%s toolchain step = %q, want the step of a scan that did not read the code folders, %q", name, step, unread)
		}
	}
}

func TestACodeCheckKeepsTheStoredDockerFiles(t *testing.T) {
	o, _, _ := checkMac(t)
	scanAt(t, o, 1, false)
	files := func() []edb.DockerFileRow {
		var rows []edb.DockerFileRow
		if err := withDB(o, func(db *edb.DB) error {
			var err error
			rows, err = db.DockerFiles()
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := files()
	if len(before) == 0 {
		t.Fatal("the whole scan stored no Docker file")
	}
	checkArea(t, o, 2, AreaCode)
	if after := files(); !reflect.DeepEqual(after, before) {
		var paths []string
		for _, r := range after {
			paths = append(paths, r.Path)
		}
		t.Errorf("Docker files after a code check = %s, want the rows of the whole scan", strings.Join(paths, ", "))
	}
}
