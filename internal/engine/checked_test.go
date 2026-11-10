package engine

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

// thingOf builds the one thing that a finding on c makes, with things.Build,
// so that the tests judge the Paths and keys that the engine will get.
func thingOf(t *testing.T, c inventory.Component) things.Thing {
	t.Helper()
	f := finding.Finding{
		Key: finding.Key(c, finding.KindVuln, "CVE-1"), Component: c, Kind: finding.KindVuln,
		VulnID: "CVE-1", Tier: finding.Top, Action: finding.Action{Steps: []string{}},
	}
	got := things.Build([]finding.Finding{f})
	if len(got) != 1 {
		t.Fatalf("Build gave %d things, want 1", len(got))
	}
	return got[0]
}

func appComp(path string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: filepath.Base(path), Version: "1.0",
		Location: inventory.Location{Path: path},
	}
}

func lockPkg(lockFile string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "npm", Name: "left-pad", Version: "1.0.0",
		Location: inventory.Location{Path: lockFile, Repo: filepath.Dir(lockFile)},
	}
}

func imagePkg(ref string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: "openssl", Version: "3.0.0",
		Location: inventory.Location{ImageRef: ref},
	}
}

func baseImage(dockerfile string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindBaseImage, Ecosystem: "Flare:eol", Name: "node", Version: "16",
		Location: inventory.Location{Path: dockerfile, Repo: filepath.Dir(dockerfile)},
	}
}

func coversAll(string, string) bool { return true }

// errsOf files error lines the way Run does, area by area.
func errsOf(lines map[string][]string) scanErrors {
	e := newScanErrors()
	for area, ls := range lines {
		for _, l := range ls {
			e.add(area, l)
		}
	}
	return e
}

type checkWant struct {
	ok     bool
	reason string
}

func checkThing(t *testing.T, check func(things.Thing) (bool, string), th things.Thing, want checkWant) {
	t.Helper()
	ok, reason := check(th)
	if ok != want.ok || reason != want.reason {
		t.Errorf("thing %s: checked %v, reason %q; want %v, %q", th.ID, ok, reason, want.ok, want.reason)
	}
}

func TestOneBrokenLockFileDoesNotStopAnotherRepo(t *testing.T) {
	errs := errsOf(map[string][]string{AreaCode: {"/f/broken/package-lock.json: cannot parse the lock file: x"}})
	check := checkedPlace(coversAll, nil, errs, nil)
	checkThing(t, check, thingOf(t, lockPkg("/f/good/package-lock.json")), checkWant{ok: true})
	checkThing(t, check, thingOf(t, lockPkg("/f/broken/package-lock.json")), checkWant{reason: things.NotCheckedScanIncomplete})
}

func TestAnErrorLineWithNoPathChecksNothingInItsArea(t *testing.T) {
	errs := errsOf(map[string][]string{AreaMac: {"process list: x"}})
	check := checkedPlace(coversAll, nil, errs, nil)
	checkThing(t, check, thingOf(t, appComp("/Applications/Arc.app")), checkWant{reason: things.NotCheckedScanIncomplete})
	// The error is the mac area's, so a repo in the code area stays checked.
	checkThing(t, check, thingOf(t, lockPkg("/f/good/package-lock.json")), checkWant{ok: true})
}

func TestAFolderErrorCoversTheThingsUnderIt(t *testing.T) {
	errs := errsOf(map[string][]string{AreaMac: {"/Applications: permission denied"}})
	check := checkedPlace(coversAll, nil, errs, nil)
	checkThing(t, check, thingOf(t, appComp("/Applications/Arc.app")), checkWant{reason: things.NotCheckedScanIncomplete})
	// A sibling folder whose name starts with the same letters is not under it.
	checkThing(t, check, thingOf(t, appComp("/ApplicationsOld/Arc.app")), checkWant{ok: true})
}

func TestAnErrorInsideTheFolderOfAThingCoversTheThing(t *testing.T) {
	errs := errsOf(map[string][]string{AreaMac: {"/Applications/Arc.app/Contents/Info.plist: bad plist"}})
	check := checkedPlace(coversAll, nil, errs, nil)
	checkThing(t, check, thingOf(t, appComp("/Applications/Arc.app")), checkWant{reason: things.NotCheckedScanIncomplete})
}

func TestDockerOffIsNotCheckedWithItsReason(t *testing.T) {
	// coverage with Docker off: the image part is not covered, the
	// Dockerfile part is.
	covered := func(area, path string) bool { return area != AreaDocker || filepath.IsAbs(path) }
	off := []inventory.NotChecked{{Kind: inventory.KindImagePackage, Name: "Docker", Reason: inventory.ReasonDockerNotRunning}}
	check := checkedPlace(covered, nil, newScanErrors(), off)
	checkThing(t, check, thingOf(t, imagePkg("nginx:1.25")), checkWant{reason: inventory.ReasonDockerNotRunning})
	checkThing(t, check, thingOf(t, baseImage("/f/app/Dockerfile")), checkWant{ok: true})

	// An image part that is not covered for another reason (an image that
	// could not be read) says only that the scan is incomplete.
	check = checkedPlace(covered, nil, newScanErrors(), nil)
	checkThing(t, check, thingOf(t, imagePkg("nginx:1.25")), checkWant{reason: things.NotCheckedScanIncomplete})
}

func TestAGoCallEntryDoesNotMakeARepoUnchecked(t *testing.T) {
	gomod := inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "Go", Name: "golang.org/x/net", Version: "v0.1.0",
		Location: inventory.Location{Path: "/f/svc/go.mod", Repo: "/f/svc"},
	}
	for _, reason := range []string{inventory.ReasonGoCallCheckFailed, inventory.ReasonGoCallMemoryLimit, inventory.ReasonGoModulesNotDownloaded} {
		t.Run(reason, func(t *testing.T) {
			nc := []inventory.NotChecked{{Kind: inventory.KindPackage, Name: "example.com/svc", Location: "/f/svc/go.mod", Reason: reason}}
			check := checkedPlace(coversAll, nil, newScanErrors(), nc)
			checkThing(t, check, thingOf(t, gomod), checkWant{ok: true})
		})
	}
}

// TestOnlyAnEntryThatCouldHideAFindingBlocksDone is the exclude list of the
// controller ruling on Task 3: an entry about one component that could never
// give a finding leaves the thing checked; every other entry blocks.
func TestOnlyAnEntryThatCouldHideAFindingBlocksDone(t *testing.T) {
	const lock = "/f/app/package-lock.json"
	chromeExt := inventory.Component{
		Kind: inventory.KindExtension, Ecosystem: "Flare:chrome-extension", Name: "ext", Version: "1.0", SourceID: "abc",
		Location: inventory.Location{Path: "/Users/me/Library/Application Support/Google/Chrome/Default/Extensions/abc"},
	}
	tests := []struct {
		name  string
		comp  inventory.Component
		entry inventory.NotChecked
		want  checkWant
	}{
		{"a git dependency in the lock file", lockPkg(lock),
			inventory.NotChecked{Kind: inventory.KindPackage, Name: "mylib", Location: lock, Reason: inventory.ReasonNotFromRegistry},
			checkWant{ok: true}},
		{"one unpinned package in the lock file", lockPkg(lock),
			inventory.NotChecked{Kind: inventory.KindPackage, Name: "requests", Location: lock, Reason: inventory.ReasonUnparsed},
			checkWant{ok: true}},
		{"one package of an ecosystem not in the feed", lockPkg(lock),
			inventory.NotChecked{Kind: inventory.KindPackage, Name: "serde", Location: lock, Reason: inventory.ReasonEcosystemNotInFeed},
			checkWant{ok: true}},
		{"the whole lock file could not be read", lockPkg(lock),
			inventory.NotChecked{Kind: inventory.KindPackage, Name: "package-lock.json", Location: lock, Reason: inventory.ReasonUnparsed},
			checkWant{reason: inventory.ReasonUnparsed}},
		{"the whole lock file is of an ecosystem not in the feed", lockPkg(lock),
			inventory.NotChecked{Kind: inventory.KindPackage, Name: "package-lock.json", Location: lock, Reason: inventory.ReasonEcosystemNotInFeed},
			checkWant{reason: inventory.ReasonEcosystemNotInFeed}},
		{"the engine version of the app is unknown", appComp("/Applications/Arc.app"),
			inventory.NotChecked{Kind: inventory.KindApp, Name: "Arc", Location: "/Applications/Arc.app", Reason: inventory.ReasonEngineVersionUnknown},
			checkWant{reason: inventory.ReasonEngineVersionUnknown}},
		{"the app could not be read", appComp("/Applications/Arc.app"),
			inventory.NotChecked{Kind: inventory.KindApp, Name: "Arc", Location: "/Applications/Arc.app", Reason: inventory.ReasonUnparsed},
			checkWant{reason: inventory.ReasonUnparsed}},
		{"other Chrome extensions are not in the mapping", chromeExt,
			inventory.NotChecked{Kind: inventory.KindExtension, Name: "12 Chrome extensions", Location: "/Users/me/Library/Application Support/Google/Chrome", Reason: inventory.ReasonNotInMapping},
			checkWant{ok: true}},
		{"the image is too large", imagePkg("nginx:1.25"),
			inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "nginx:1.25", Location: "sha256:abc", Reason: inventory.ReasonImageTooLarge},
			checkWant{reason: inventory.ReasonImageTooLarge}},
		{"the package database of the image could not be read", imagePkg("nginx:1.25"),
			inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "nginx:1.25", Location: "sha256:abc", Reason: inventory.ReasonUnparsed},
			checkWant{reason: inventory.ReasonUnparsed}},
		{"the image has no package database Flare knows", imagePkg("nginx:1.25"),
			inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "nginx:1.25", Location: "sha256:abc", Reason: inventory.ReasonDistroNotInFeed},
			checkWant{reason: inventory.ReasonDistroNotInFeed}},
		{"another image is too large", imagePkg("nginx:1.25"),
			inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "redis:7", Location: "sha256:def", Reason: inventory.ReasonImageTooLarge},
			checkWant{ok: true}},
		// Only an image entry names its image in Name; a Dockerfile entry
		// names a base image there, which is not the image on this Mac.
		{"a Dockerfile entry whose name looks like the image", imagePkg("nginx:1.25"),
			inventory.NotChecked{Kind: inventory.KindBaseImage, Name: "nginx:1.25", Location: "/f/app/Dockerfile", Reason: inventory.ReasonEOLProductUnknown},
			checkWant{ok: true}},
		{"the image of a FROM line is not pulled", baseImage("/f/app/Dockerfile"),
			inventory.NotChecked{Kind: inventory.KindBaseImage, Name: "redis:7", Location: "/f/app/Dockerfile", Reason: inventory.ReasonImageNotPulled},
			checkWant{ok: true}},
		{"a reason added later", appComp("/Applications/Arc.app"),
			inventory.NotChecked{Kind: inventory.KindApp, Name: "Arc", Location: "/Applications/Arc.app", Reason: "some_new_reason"},
			checkWant{reason: "some_new_reason"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := checkedPlace(coversAll, nil, newScanErrors(), []inventory.NotChecked{tt.entry})
			checkThing(t, check, thingOf(t, tt.comp), tt.want)
		})
	}
}

func TestAStaleShardOfTheThingsEcosystemMakesItUnchecked(t *testing.T) {
	stale := map[string]string{"npm": "3 days old"}
	check := checkedPlace(coversAll, stale, newScanErrors(), nil)
	checkThing(t, check, thingOf(t, lockPkg("/f/app/package-lock.json")), checkWant{reason: things.NotCheckedFeedStale})
	py := lockPkg("/f/py/poetry.lock")
	py.Ecosystem = "PyPI"
	checkThing(t, check, thingOf(t, py), checkWant{ok: true})
}

func TestAScanWithNoCoverageChecksNothing(t *testing.T) {
	check := checkedPlace(nil, nil, newScanErrors(), nil)
	checkThing(t, check, thingOf(t, appComp("/Applications/Arc.app")), checkWant{reason: things.NotCheckedScanIncomplete})
}

// TestADockerfileErrorStopsItsEntryAndNotTheRepoBesideIt covers a repo
// with a lock file (code area) and a Dockerfile (docker area). The base
// image is an entry of the Docker group (R566), so an error of the
// Dockerfile keeps that entry from being done and leaves the repo checked.
func TestADockerfileErrorStopsItsEntryAndNotTheRepoBesideIt(t *testing.T) {
	f1 := finding.Finding{Key: finding.Key(lockPkg("/f/app/package-lock.json"), finding.KindVuln, "CVE-1"),
		Component: lockPkg("/f/app/package-lock.json"), Kind: finding.KindVuln, VulnID: "CVE-1", Tier: finding.Top}
	f2 := finding.Finding{Key: finding.Key(baseImage("/f/app/Dockerfile"), finding.KindEOL, "eol:node:16"),
		Component: baseImage("/f/app/Dockerfile"), Kind: finding.KindEOL, VulnID: "eol:node:16", Tier: finding.Top}
	got := things.Build([]finding.Finding{f1, f2})
	if len(got) != 2 {
		t.Fatalf("Build gave %d things, want the repo and the entry of the Dockerfile", len(got))
	}
	errs := errsOf(map[string][]string{AreaDocker: {"/f/app/Dockerfile: cannot read"}})
	check := checkedPlace(coversAll, nil, errs, nil)
	for _, th := range got {
		want := checkWant{ok: true}
		if th.Kind == things.KindDockerEntry {
			want = checkWant{reason: things.NotCheckedScanIncomplete}
		}
		checkThing(t, check, th, want)
	}
}

// TestThingsGivesEachComponentKindTheEnginesArea keeps the copy of areaOf in
// package things equal to engine.areaOf, which checkedPlace relies on: a
// thing whose paths sat under the wrong area would be judged by the wrong
// coverage. A kind added to inventory must be added to this list.
func TestThingsGivesEachComponentKindTheEnginesArea(t *testing.T) {
	kinds := []inventory.Kind{
		inventory.KindApp, inventory.KindFormula, inventory.KindCask, inventory.KindExtension,
		inventory.KindPackage, inventory.KindImagePackage, inventory.KindOS, inventory.KindRuntime,
		inventory.KindBaseImage,
	}
	for _, k := range kinds {
		t.Run(string(k), func(t *testing.T) {
			c := inventory.Component{
				Kind: k, Ecosystem: "Eco", Name: "x", Version: "1.0",
				Location: inventory.Location{Path: "/x/" + string(k), Repo: "/x"},
			}
			if k == inventory.KindImagePackage {
				c.Location = inventory.Location{ImageRef: "img:1"}
			}
			th := thingOf(t, c)
			got := slices.Sorted(maps.Keys(th.Paths))
			if want := []string{areaOf(k)}; !slices.Equal(got, want) {
				t.Errorf("things puts kind %s in areas %v; engine.areaOf gives %v", k, got, want)
			}
		})
	}
}

// TestOneBrokenLockFileDoesNotStopAnotherRepoWithTheRealCoverage runs the
// rule through thingChecked, so the coverage is the engine's own: the code
// area ran, and one lock file under the selected folder gave an error line.
func TestOneBrokenLockFileDoesNotStopAnotherRepoWithTheRealCoverage(t *testing.T) {
	// coverage resolves the folders, so the folder must exist and the thing
	// paths must use its resolved form (/var is a link on macOS).
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Folders: []string{dir}}
	ran := map[string]bool{AreaMac: true, AreaCode: true, AreaDocker: true}
	broken := filepath.Join(dir, "broken", "package-lock.json")
	errs := errsOf(map[string][]string{AreaCode: {broken + ": cannot parse the lock file: x"}})
	check := thingChecked(o, inventory.ResolveFolders(o.Folders), ran, dockerCoverage{images: true, dockerfiles: true}, nil, nil, errs, nil)
	checkThing(t, check, thingOf(t, lockPkg(filepath.Join(dir, "good", "package-lock.json"))), checkWant{ok: true})
	checkThing(t, check, thingOf(t, lockPkg(broken)), checkWant{reason: things.NotCheckedScanIncomplete})
}

func TestAMacErrorLineWithNoPathMakesAnAppUncheckedWithTheRealCoverage(t *testing.T) {
	ran := map[string]bool{AreaMac: true}
	arc := thingOf(t, appComp("/Applications/Arc.app"))
	// The same scan with no error line checks the app, so the line is what
	// makes it not checked.
	check := thingChecked(Options{}, inventory.Folders{}, ran, dockerCoverage{}, nil, nil, newScanErrors(), nil)
	checkThing(t, check, arc, checkWant{ok: true})
	errs := errsOf(map[string][]string{AreaMac: {"apps: x"}})
	check = thingChecked(Options{}, inventory.Folders{}, ran, dockerCoverage{}, nil, nil, errs, nil)
	checkThing(t, check, arc, checkWant{reason: things.NotCheckedScanIncomplete})
}

// TestAnErrorLineCoversOnlyTheThingsAtItsPlace holds the cases of lineCovers
// that the named tests above do not: the file that lists a thing, and paths
// that hold ": ".
func TestAnErrorLineCoversOnlyTheThingsAtItsPlace(t *testing.T) {
	const profile = "/Users/me/Library/Application Support/Firefox/Profiles/x.default"
	firefoxExt := inventory.Component{
		Kind: inventory.KindExtension, Ecosystem: "Flare:firefox-extension", Name: "ublock", Version: "1.0", SourceID: "ublock",
		Location: inventory.Location{Path: profile + "/extensions"},
	}
	runtime := func(path string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindRuntime, Ecosystem: "PyPI", Name: "python", Version: "3.12.1",
			Location: inventory.Location{Path: path}, Runtime: &inventory.RuntimeInfo{Manager: "pyenv"},
		}
	}
	tests := []struct {
		name string
		area string
		line string
		comp inventory.Component
		want checkWant
	}{
		{"the extensions.json of the Firefox profile", AreaMac, profile + "/extensions.json: unexpected end of JSON input",
			firefoxExt, checkWant{reason: things.NotCheckedScanIncomplete}},
		{"another version folder of a runtime", AreaMac, "/Users/me/.pyenv/versions/3.12.1: permission denied",
			runtime("/Users/me/.pyenv/versions/3.12"), checkWant{ok: true}},
		{"a lock file in a folder named a: b", AreaCode, "/f/a: b/package-lock.json: cannot parse the lock file: x",
			lockPkg("/f/a: b/package-lock.json"), checkWant{reason: things.NotCheckedScanIncomplete}},
		// The line can also be read as an error of the folder /f/a with the
		// message "b/package-lock.json: ...". Flare cannot tell the two
		// apart, so the doubt blocks (doubt-means-not-sure).
		{"a lock file in the folder a, which the line may name", AreaCode, "/f/a: b/package-lock.json: cannot parse the lock file: x",
			lockPkg("/f/a/package-lock.json"), checkWant{reason: things.NotCheckedScanIncomplete}},
		{"a lock file in another folder", AreaCode, "/f/a: b/package-lock.json: cannot parse the lock file: x",
			lockPkg("/f/c/package-lock.json"), checkWant{ok: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := checkedPlace(coversAll, nil, errsOf(map[string][]string{tt.area: {tt.line}}), nil)
			checkThing(t, check, thingOf(t, tt.comp), tt.want)
		})
	}
}

// TestAnErrorOnALinkedFolderCoversTheAppsInIt: the mac app scan names
// ~/Applications as written, a link here, while its apps hold the resolved
// path.
func TestAnErrorOnALinkedFolderCoversTheAppsInIt(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "Applications")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	errs := errsOf(map[string][]string{AreaMac: {link + ": permission denied"}})
	check := checkedPlace(coversAll, nil, errs, nil)
	checkThing(t, check, thingOf(t, appComp(filepath.Join(real, "Arc.app"))), checkWant{reason: things.NotCheckedScanIncomplete})
}

// The feed holds no record of the packages that these two reasons list, so
// they never gave a finding that could have left. The entry must not block
// an image from being done, even when its name is the image ref itself.
func TestAnImageEntryOfLeftOutPackagesDoesNotMakeTheImageUnchecked(t *testing.T) {
	for _, reason := range []string{inventory.ReasonSourceLeftOut, inventory.ReasonKernelHeaders} {
		t.Run(reason, func(t *testing.T) {
			nc := []inventory.NotChecked{{Kind: inventory.KindImagePackage, Name: "nginx:1.25", Location: "sha256:abc", Reason: reason}}
			check := checkedPlace(coversAll, nil, newScanErrors(), nc)
			checkThing(t, check, thingOf(t, imagePkg("nginx:1.25")), checkWant{ok: true})
		})
	}
}
