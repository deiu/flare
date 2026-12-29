package things

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// fnd makes a certain finding of vuln on c, with the tier that its facts give,
// as finding.Build does. The changes run before the tier is computed, so a
// test sets the facts and gets the tier that the engine would give them.
func fnd(c inventory.Component, vuln, sev string, changes ...func(*finding.Finding)) finding.Finding {
	loc := c.Location.Path
	if c.Location.ImageRef != "" {
		loc = c.Location.ImageRef
	}
	f := finding.Finding{
		Key:        strings.Join([]string{finding.KindVuln, c.Ecosystem, c.Name, loc, c.Version, vuln}, "|"),
		Component:  c,
		Kind:       finding.KindVuln,
		VulnID:     vuln,
		Severity:   feed.Severity{Level: sev},
		Confidence: match.Certain,
		Exposed:    c.Exposure.Exposed,
		Action:     finding.Action{Type: finding.ActionUpdateApp, Title: "Update " + c.Name, Steps: []string{}},
	}
	for _, ch := range changes {
		ch(&f)
	}
	f.Facts = finding.FactsOf(f)
	f.Tier = finding.Tier(f.Facts)
	return f
}

func notSure(f *finding.Finding) { f.Confidence = match.NotSure }
func kev(f *finding.Finding)     { f.KEV = &feed.KEVInfo{DateAdded: "2026-11-01"} }
func exposed(f *finding.Finding) { f.Exposed = true }
func malicious(f *finding.Finding) {
	f.Kind = finding.KindMalicious
	f.Action = finding.Action{Type: finding.ActionRemovePackage, Title: "Remove " + f.Component.Name}
}
func eol(f *finding.Finding) {
	f.Kind = finding.KindEOL
	f.Severity = feed.Severity{Level: feed.SeverityUnknown}
}

// notCalled sets the Go call result of a package to "not called", on a copy
// of its dependency data.
func notCalled(f *finding.Finding) {
	d := *f.Component.Dep
	called := false
	d.GoCalled = &called
	f.Component.Dep = &d
}
func action(typ string) func(*finding.Finding) {
	return func(f *finding.Finding) { f.Action.Type = typ }
}
func fix(v string) func(*finding.Finding) {
	return func(f *finding.Finding) {
		f.Fix = match.Fix{Version: v}
		f.Action.Title = "Update " + f.Component.Name + " to " + v
	}
}

func app(path, version string) inventory.Component {
	name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".app")
	return inventory.Component{
		Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: strings.ToLower(name), Version: version,
		Location: inventory.Location{Path: path}, App: &inventory.AppInfo{BundleID: "com.example." + name},
	}
}

func engineOf(path, host string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "chrome", Version: "140.0.1",
		Location: inventory.Location{Path: path}, App: &inventory.AppInfo{HostProduct: host},
	}
}

func brew(kind inventory.Kind, name string) inventory.Component {
	return inventory.Component{
		Kind: kind, Ecosystem: "Homebrew", Name: name, Version: "1.0", SourceID: name,
		Location: inventory.Location{Path: "/opt/homebrew/Cellar/" + name + "/1.0"},
	}
}

func runtime(manager, name, version string) inventory.Component {
	eco := "Flare:runtime"
	if name == "stdlib" {
		eco = "Go"
	}
	return inventory.Component{
		Kind: inventory.KindRuntime, Ecosystem: eco, Name: name, Version: version, SourceID: name,
		Location: inventory.Location{Path: "/Users/me/.nvm/versions/node/v" + version},
		Runtime:  &inventory.RuntimeInfo{Manager: manager},
	}
}

func pkg(repo, name string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "npm", Name: name, Version: "1.0.0",
		Location: inventory.Location{Path: repo + "/package-lock.json", Repo: repo},
		Dep:      &inventory.DepInfo{LockFile: "package-lock.json"},
	}
}

func devPkg(repo, name string) inventory.Component {
	c := pkg(repo, name)
	c.Dep.Dev = true
	return c
}

func baseImage(repo, dockerfile string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindBaseImage, Name: "node", Version: "16", SourceID: "node:16",
		Location:  inventory.Location{Path: dockerfile, Repo: repo},
		BaseImage: &inventory.BaseImageInfo{Product: "nodejs", Cycle: "16"},
	}
}

// grouped gives c the group folder that the lock file and Dockerfile scans
// set for a linked worktree or a project in the home folder kept in Git.
func grouped(c inventory.Component, group string) inventory.Component {
	c.Location.Group = group
	return c
}

func imagePkg(ref, name string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: name, Version: "3.0.11",
		Location: inventory.Location{ImageRef: ref, ImageDigest: "sha256:abc"},
	}
}

func extension(path, id, version string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindExtension, Ecosystem: "VSCode", Name: id, Version: version, SourceID: id,
		Location: inventory.Location{Path: path},
	}
}

func osComp(name string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindOS, Ecosystem: "Flare:apple-os", Name: name, Version: "15.1", SourceID: name,
		Location: inventory.Location{Path: "/System/Library/CoreServices/SystemVersion.plist"},
	}
}

func ids(ts []Thing) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return out
}

func TestOneAppUpdateIsOneThingWhateverTheFixVersions(t *testing.T) {
	chrome := app("/Applications/Google Chrome.app", "149.0")
	got := Build([]finding.Finding{
		fnd(chrome, "CVE-2026-1", feed.SeverityHigh, fix("150.1")),
		fnd(chrome, "CVE-2026-2", feed.SeverityCritical, fix("150.2")),
		fnd(chrome, "CVE-2026-3", feed.SeverityHigh, fix("151.0")),
	})
	if len(got) != 1 {
		t.Fatalf("things = %q, want one thing for the app", ids(got))
	}
	th := got[0]
	if th.ID != "app|/Applications/Google Chrome.app" || th.Place != PlaceMac || th.Kind != KindApp {
		t.Errorf("thing = %s %s %s, want the app at its path on this Mac", th.ID, th.Place, th.Kind)
	}
	if th.Flaws != 3 || th.Critical != 1 || len(th.FindingKeys) != 3 {
		t.Errorf("flaws %d, critical %d, keys %d; want 3, 1, 3", th.Flaws, th.Critical, len(th.FindingKeys))
	}
}

func TestArcAndItsEngineAreOneThing(t *testing.T) {
	const path = "/Applications/Arc.app"
	own := fnd(app(path, "1.2"), "CVE-2026-10", feed.SeverityHigh)
	// The engine finding is not sure (browser_engine) and so at tier top,
	// but it would notify if it were certain: EngineDue (ruling R66).
	engine := fnd(engineOf(path, "arc"), "CVE-2026-11", feed.SeverityCritical, notSure, exposed, func(f *finding.Finding) {
		f.Reasons = []string{match.ReasonBrowserEngine}
		f.Action = finding.Action{Type: finding.ActionUpdateApp, Title: "Check Arc for an update", Steps: []string{}}
	})
	if engine.Tier != finding.Top || !finding.EngineDue(engine) {
		t.Fatalf("setup: engine finding tier %s, due %v; want top and due", engine.Tier, finding.EngineDue(engine))
	}
	got := Build([]finding.Finding{own, engine})
	if len(got) != 1 {
		t.Fatalf("things = %q, want Arc and its engine as one thing", ids(got))
	}
	if got[0].ID != "app|"+path {
		t.Errorf("ID = %q, want app|%s", got[0].ID, path)
	}
	if got[0].When != Today {
		t.Errorf("when = %q, want today: a due engine finding of a host browser counts as today", got[0].When)
	}
}

func TestAllHomebrewIsOneThingWithOneCommand(t *testing.T) {
	up := func(typ string) func(*finding.Finding) {
		return func(f *finding.Finding) { f.Action = finding.Action{Type: typ, Title: "Update " + f.Component.Name} }
	}
	// A mapped formula or cask has the product ID as its name and keeps the
	// Homebrew name in SourceID (match.Resolve); its records give update_app.
	mapped := func(kind inventory.Kind, product, token string) inventory.Component {
		c := brew(kind, token)
		c.Ecosystem, c.Name = "Flare:macapp", product
		return c
	}
	brewNode := runtime("homebrew", "node", "20.11.0")
	brewNode.Location.Path = "/opt/homebrew/Cellar/node@20/20.11.0"
	tests := []struct {
		name string
		fs   []finding.Finding
		want string
	}{
		{"formulas and a cask with brew_upgrade actions", []finding.Finding{
			fnd(brew(inventory.KindFormula, "openssl@3"), "CVE-2026-20", feed.SeverityHigh, up(finding.ActionBrewUpgrade)),
			fnd(brew(inventory.KindFormula, "jq"), "CVE-2026-21", feed.SeverityHigh, up(finding.ActionBrewUpgrade)),
			fnd(brew(inventory.KindCask, "firefox"), "CVE-2026-22", feed.SeverityCritical, up(finding.ActionBrewUpgrade)),
		}, "brew upgrade jq openssl@3 && brew upgrade --cask firefox"},
		{"a mapped cask with an update_app action", []finding.Finding{
			fnd(mapped(inventory.KindCask, "chrome", "google-chrome"), "CVE-2026-23", feed.SeverityHigh, up(finding.ActionUpdateApp)),
		}, "brew upgrade --cask google-chrome"},
		{"a mapped formula with an update_app action", []finding.Finding{
			fnd(mapped(inventory.KindFormula, "openssl", "openssl@3"), "CVE-2026-24", feed.SeverityHigh, up(finding.ActionUpdateApp)),
		}, "brew upgrade openssl@3"},
		{"a Homebrew runtime is named by its formula", []finding.Finding{
			fnd(brewNode, "CVE-2026-25", feed.SeverityHigh, up(finding.ActionUpdateApp)),
		}, "brew upgrade node@20"},
		{"a formula with no fix is left out", []finding.Finding{
			fnd(brew(inventory.KindFormula, "openssl@3"), "CVE-2026-26", feed.SeverityHigh, up(finding.ActionBrewUpgrade)),
			fnd(brew(inventory.KindFormula, "jq"), "CVE-2026-27", feed.SeverityMedium, up(finding.ActionRemoveOrMitigate)),
		}, "brew upgrade openssl@3"},
		{"a name that is not a safe word is left out", []finding.Finding{
			fnd(brew(inventory.KindFormula, "jq"), "CVE-2026-28", feed.SeverityHigh, up(finding.ActionBrewUpgrade)),
			fnd(brew(inventory.KindFormula, "--cask"), "CVE-2026-29", feed.SeverityHigh, up(finding.ActionBrewUpgrade)),
		}, "brew upgrade jq"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one Homebrew thing", ids(got))
			}
			th := got[0]
			if th.ID != "homebrew" || th.Kind != KindHomebrew {
				t.Errorf("thing = %s %s, want homebrew", th.ID, th.Kind)
			}
			if th.Action.Command != tt.want || th.Action.Type != finding.ActionBrewUpgrade {
				t.Errorf("action = %s %q, want brew_upgrade %q", th.Action.Type, th.Action.Command, tt.want)
			}
			if th.Effort.Code != EffortOneCommand {
				t.Errorf("effort = %q, want %q", th.Effort.Code, EffortOneCommand)
			}
		})
	}
}

func TestARepoLeadsWithTheNoFixActionAndHomebrewWithItsUpgrade(t *testing.T) {
	const repo = "/r/app"
	bump := action(finding.ActionBumpDependency)
	noFix := action(finding.ActionRemoveOrMitigate)
	upgrade := func(f *finding.Finding) {
		f.Action = finding.Action{Type: finding.ActionBrewUpgrade, Command: "brew upgrade " + f.Component.Name}
	}
	tests := []struct {
		name               string
		fs                 []finding.Finding
		wantMain, wantNext string // action types: the main one and the next one
		wantEffort         string
	}{
		{"a repo with a malicious package", []finding.Finding{
			fnd(pkg(repo, "evil"), "MAL-1", feed.SeverityCritical, malicious),
			fnd(pkg(repo, "lodash"), "CVE-1", feed.SeverityHigh, bump),
		}, finding.ActionRemovePackage, finding.ActionBumpDependency, EffortCodeChange},
		{"a repo whose most urgent finding has no fix", []finding.Finding{
			fnd(pkg(repo, "minimist"), "CVE-1", feed.SeverityCritical, noFix),
			fnd(pkg(repo, "lodash"), "CVE-2", feed.SeverityHigh, bump),
		}, finding.ActionRemoveOrMitigate, finding.ActionBumpDependency, EffortCodeChange},
		{"Homebrew whose most urgent finding has no fix", []finding.Finding{
			fnd(brew(inventory.KindFormula, "jq"), "CVE-1", feed.SeverityCritical, noFix),
			fnd(brew(inventory.KindFormula, "openssl@3"), "CVE-2", feed.SeverityHigh, upgrade),
		}, finding.ActionRemoveOrMitigate, finding.ActionBrewUpgrade, EffortNoFix},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 || len(got[0].Actions) < 2 {
				t.Fatalf("things %+v, want one with at least two actions", got)
			}
			th := got[0]
			if th.Action.Type != tt.wantMain || th.Actions[0].Type != tt.wantMain || th.Actions[1].Type != tt.wantNext {
				t.Errorf("main %s, actions %s %s; want %s, then %s", th.Action.Type, th.Actions[0].Type, th.Actions[1].Type, tt.wantMain, tt.wantNext)
			}
			if th.Effort.Code != tt.wantEffort {
				t.Errorf("effort = %q, want %q", th.Effort.Code, tt.wantEffort)
			}
			// The upgrade names only the products that it fixes.
			for _, a := range th.Actions {
				if a.Type == finding.ActionBrewUpgrade && a.Command != "brew upgrade "+tt.fs[1].Component.Name {
					t.Errorf("command = %q, want brew upgrade %s", a.Command, tt.fs[1].Component.Name)
				}
			}
		})
	}
}

func TestAHomebrewAdvisoryLeavesTheUpgradeAlone(t *testing.T) {
	// A check_advisory formula is watched under Advisories; the Homebrew
	// update keeps only the formula that has an upgrade target.
	upgrade := func(f *finding.Finding) {
		f.Action = finding.Action{Type: finding.ActionBrewUpgrade, Title: "Upgrade " + f.Component.Name, Command: "brew upgrade " + f.Component.Name}
		f.Fix = match.Fix{Version: "2.0"}
	}
	advisory := fnd(brew(inventory.KindFormula, "sqlite"), "CVE-1", feed.SeverityCritical, action(finding.ActionCheckAdvisory))
	fixed := fnd(brew(inventory.KindFormula, "python@3.14"), "CVE-2", feed.SeverityHigh, upgrade)
	got := Build([]finding.Finding{advisory, fixed})
	if len(got) != 1 || got[0].Action.Type != finding.ActionBrewUpgrade ||
		got[0].Effort.Code != EffortOneCommand || slices.Contains(got[0].Action.Steps, UpgradeLeavesAnUnknownFix) ||
		!slices.Equal(got[0].FindingKeys, []string{fixed.Key}) {
		t.Fatalf("things %+v, want one brew upgrade of only the fixed formula", got)
	}
	rows := Advisories([]finding.Finding{advisory, fixed})
	if len(rows) != 1 || rows[0].Name != "sqlite" || len(rows[0].Flaws) != 1 || rows[0].ThingID != got[0].ID {
		t.Fatalf("advisory = %+v, want sqlite linked to the Homebrew update", rows)
	}
}

func TestTheMacOSThingNamesTheHighestFixItsFindingsNeed(t *testing.T) {
	update := func(v string) func(*finding.Finding) {
		return func(f *finding.Finding) {
			f.Fix = match.Fix{Version: v}
			f.Action = finding.Action{Type: finding.ActionUpdateOS, Title: "Update macOS to " + v, Steps: []string{}}
		}
	}
	mac := osComp("macOS")
	urgent := fnd(mac, "CVE-2026-40", feed.SeverityCritical, update("15.1"))
	later := fnd(mac, "CVE-2026-41", feed.SeverityHigh, update("15.2"))
	if urgent.Tier != finding.Top || later.Tier != finding.List {
		t.Fatalf("setup: tiers %s and %s, want the 15.1 finding more urgent", urgent.Tier, later.Tier)
	}
	got := Build([]finding.Finding{urgent, later})
	if len(got) != 1 {
		t.Fatalf("things = %q, want one macOS thing", ids(got))
	}
	a := got[0].Action
	if a.Type != finding.ActionUpdateOS || !strings.Contains(a.Title, "15.2") || strings.Contains(a.Title, "15.1") {
		t.Errorf("action = %s %q, want update_os to 15.2, the highest fix", a.Type, a.Title)
	}
}

// TestTheActionsOfAThingAreTheMergedGroups checks agent dry run T2 in the
// things: the actions of a thing are the groups of finding.Group, so one
// update of one package copy is one action, and the main action is the group
// of the most urgent finding, with the highest fix of its line.
func TestTheActionsOfAThingAreTheMergedGroups(t *testing.T) {
	const repo = "/r/app"
	zed := app("/Applications/Zed.app", "1.1.0")
	nanoid := pkg(repo, "nanoid")
	tests := []struct {
		name    string
		fs      []finding.Finding
		main    string
		actions []string // the titles of the actions, in order
	}{
		{"two fixes of one package copy are one action", []finding.Finding{
			fnd(nanoid, "CVE-1", feed.SeverityCritical, bump("1.0.16")),
			fnd(nanoid, "CVE-2", feed.SeverityHigh, bump("1.0.18")),
		}, "Update the dependencies of app", []string{"Update the dependencies of app", "Update nanoid to 1.0.18"}},
		{"an app takes the highest fix of its line", []finding.Finding{
			fnd(zed, "CVE-1", feed.SeverityCritical, fix("1.2.0")),
			fnd(zed, "CVE-2", feed.SeverityHigh, fix("1.2.1")),
		}, "Update zed to 1.2.1", []string{"Update zed to 1.2.1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			var titles []string
			for _, a := range got[0].Actions {
				titles = append(titles, a.Title)
			}
			if got[0].Action.Title != tt.main || !slices.Equal(titles, tt.actions) {
				t.Errorf("main %q, actions %q; want %q, %q", got[0].Action.Title, titles, tt.main, tt.actions)
			}
		})
	}
}

func TestTheThingIDDoesNotChangeWhenTheVersionChanges(t *testing.T) {
	const vscode = "/Users/me/.vscode/extensions"
	tests := []struct {
		name string
		a, b inventory.Component
		same bool
	}{
		{"an app at two versions", app("/Applications/Zed.app", "1"), app("/Applications/Zed.app", "2"), true},
		{"node 20 from nvm at two patch versions", runtime("nvm", "node", "20.1.0"), runtime("nvm", "node", "20.3.0"), true},
		{"node 20 and node 22 from nvm", runtime("nvm", "node", "20.1.0"), runtime("nvm", "node", "22.1.0"), false},
		{"an editor extension whose folder names its version", extension(vscode+"/ms-python.python-1.0.0", "ms-python.python", "1.0.0"),
			extension(vscode+"/ms-python.python-1.1.0", "ms-python.python", "1.1.0"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _, _ := ID(tt.a)
			b, _, _ := ID(tt.b)
			if a == "" || (a == b) != tt.same {
				t.Errorf("IDs %q and %q, want same = %v", a, b, tt.same)
			}
		})
	}
}

func TestEachComponentKindHasItsThingIDAndPlace(t *testing.T) {
	homebrewNode := runtime("homebrew", "node", "22.1.0")
	tests := []struct {
		name                 string
		c                    inventory.Component
		id, place, thingKind string
	}{
		{"an app", app("/Applications/Zed.app", "1"), "app|/Applications/Zed.app", PlaceMac, KindApp},
		{"the engine of a host browser", engineOf("/Applications/Arc.app", "arc"), "app|/Applications/Arc.app", PlaceMac, KindApp},
		{"macOS", osComp("macOS"), "macos", PlaceMac, KindMacOS},
		{"Safari", osComp("Safari"), "safari", PlaceMac, KindSafari},
		{"a formula", brew(inventory.KindFormula, "jq"), "homebrew", PlaceMac, KindHomebrew},
		{"a cask", brew(inventory.KindCask, "firefox"), "homebrew", PlaceMac, KindHomebrew},
		{"a runtime from Homebrew", homebrewNode, "homebrew", PlaceMac, KindHomebrew},
		{"a runtime from nvm", runtime("nvm", "node", "20.1.0"), "runtime|nvm|node|20", PlaceMac, KindRuntime},
		{"the Go standard library from the module cache", runtime("gotoolchain", "stdlib", "1.22.3"), "runtime|gotoolchain|stdlib|1.22", PlaceMac, KindRuntime},
		{"a Firefox extension", extension("/Users/me/Firefox/Profiles/a.default/extensions", "ublock@example", "1.0"),
			"extension|/Users/me/Firefox/Profiles/a.default|ublock@example", PlaceMac, KindExtension},
		{"a code dependency", pkg("/r/app", "lodash"), "repo|/r/app", PlaceCode, KindRepo},
		// A base image is an entry of the Docker group, in the code place
		// (ruling R553).
		{"a Dockerfile base image", baseImage("/r/app", "/r/app/api/Dockerfile"), "docker|from|/r/app/api/Dockerfile||node|tag", PlaceCode, KindDockerEntry},
		// The group of a linked worktree is its main folder, and the group of
		// a project in the home folder kept in Git is the project folder
		// (ruling R436). The things use it in place of the repo.
		{"a code dependency of a linked worktree", grouped(pkg("/r/app/.claude/worktrees/x", "lodash"), "/r/app"), "repo|/r/app", PlaceCode, KindRepo},
		{"a Dockerfile base image of a project in the home repo", grouped(baseImage("/Users/me", "/Users/me/dev/proj/Dockerfile"), "/Users/me/dev/proj"),
			"docker|from|/Users/me/dev/proj/Dockerfile||node|tag", PlaceCode, KindDockerEntry},
		{"a package in a Docker image", imagePkg("api:latest", "openssl"), "image|api:latest", PlaceMac, KindImage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, place, kind := ID(tt.c)
			if id != tt.id || place != tt.place || kind != tt.thingKind {
				t.Errorf("ID = %q %q %q, want %q %q %q", id, place, kind, tt.id, tt.place, tt.thingKind)
			}
		})
	}
}

// TestAGoToolchainThingIsNotNamedAsAnInstalledGo checks that a Go toolchain
// in the module cache does not get the name of a Go that the person
// installed ("go 1.25"), because Go downloaded it by itself (R664). The
// thing ID holds the line only, so two toolchains of one line are one thing,
// and the name holds the line and not the patch release.
func TestAGoToolchainThingIsNotNamedAsAnInstalledGo(t *testing.T) {
	toolchain := runtime(inventory.ManagerGoToolchain, "stdlib", "1.25.11")
	// The runtime scan names a Go by the label "go".
	toolchain.SourceID = "go"
	installed := toolchain
	installed.Runtime = &inventory.RuntimeInfo{Manager: "official"}
	name, _ := describe(toolchain, KindRuntime)
	old, _ := describe(installed, KindRuntime)
	if name == old || !strings.Contains(name, "1.25") || strings.Contains(name, "1.25.11") {
		t.Errorf("name = %q (an installed Go is %q), want another name that holds the line 1.25 and not the patch release", name, old)
	}
}

func TestTheStrongestReasonWins(t *testing.T) {
	c := pkg("/r/app", "lodash")
	zed := app("/Applications/Zed.app", "1")
	web := imagePkg("web:1", "openssl")
	devTool := devPkg("/r/app", "rollup")
	noDevFlag := pkg("/r/app", "flatted")
	noDevFlag.Dep = nil
	tests := []struct {
		name    string
		fs      []finding.Finding
		want    string
		notSure bool
	}{
		{"malicious wins over exploited", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityHigh, kev), fnd(c, "MAL-1", feed.SeverityCritical, malicious)}, ReasonMalicious, false},
		{"exploited wins over reachable", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityCritical, exposed), fnd(c, "CVE-2", feed.SeverityMedium, kev)}, ReasonExploited, false},
		{"reachable wins over critical", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityCritical), fnd(c, "CVE-2", feed.SeverityCritical, exposed)}, ReasonReachable, false},
		// The reason names the time word: it comes from the findings of the
		// highest tier, and an exposed finding counts as reachable only at
		// top or notify (agent dry run, T6). A high flaw of an image is
		// listed even when a running container publishes a port.
		{"an exposed finding in the list does not give reachable", []finding.Finding{
			fnd(web, "CVE-1", feed.SeverityHigh, exposed)}, ReasonSecurityFix, false},
		{"an exposed finding in the list does not beat a critical one near the top", []finding.Finding{
			fnd(zed, "CVE-1", feed.SeverityCritical), fnd(zed, "CVE-2", feed.SeverityHigh, exposed)}, ReasonCritical, false},
		{"critical wins over a not sure finding", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityHigh, notSure), fnd(c, "CVE-2", feed.SeverityCritical)}, ReasonCritical, false},
		{"a not sure critical gives may be behind when the certain findings are only high", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityCritical, notSure), fnd(c, "CVE-2", feed.SeverityHigh)}, ReasonMayBeBehind, true},
		{"a not sure exploited finding does not beat a certain critical", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityHigh, notSure, kev), fnd(c, "CVE-2", feed.SeverityCritical)}, ReasonCritical, false},
		{"a not sure malicious package gives may be behind", []finding.Finding{
			fnd(c, "MAL-1", feed.SeverityCritical, malicious, notSure)}, ReasonMayBeBehind, true},
		{"only end of life gives out of support", []finding.Finding{
			fnd(c, "eol:nodejs:16", feed.SeverityUnknown, eol)}, ReasonOutOfSupport, false},
		{"end of life with a flaw gives security fix", []finding.Finding{
			fnd(c, "eol:nodejs:16", feed.SeverityUnknown, eol), fnd(c, "CVE-1", feed.SeverityHigh)}, ReasonSecurityFix, false},
		{"a certain high gives security fix", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityHigh)}, ReasonSecurityFix, false},
		// Ruling R668: the critical flaws that decide the reason are all in
		// dev dependencies.
		{"a critical flaw only in a dev dependency gives critical dev", []finding.Finding{
			fnd(devTool, "CVE-1", feed.SeverityCritical), fnd(c, "CVE-2", feed.SeverityHigh)}, ReasonCriticalDev, false},
		{"a runtime critical beside a dev critical gives critical", []finding.Finding{
			fnd(devTool, "CVE-1", feed.SeverityCritical), fnd(c, "CVE-2", feed.SeverityCritical)}, ReasonCritical, false},
		// The Go check proved that the code calls neither flaw, so both are
		// in the list and decide the reason together: the only way that a
		// certain runtime and a certain dev critical share the highest tier.
		{"a runtime and a dev critical in one tier give critical", []finding.Finding{
			fnd(devTool, "CVE-1", feed.SeverityCritical, notCalled), fnd(c, "CVE-2", feed.SeverityCritical, notCalled)}, ReasonCritical, false},
		// A not sure runtime critical is top too, but only certain flaws
		// give a critical reason (doubt-means-not-sure).
		{"a not sure runtime critical beside a certain dev critical gives critical dev", []finding.Finding{
			fnd(devTool, "CVE-1", feed.SeverityCritical), fnd(c, "CVE-2", feed.SeverityCritical, notSure)}, ReasonCriticalDev, false},
		{"a critical with no dev flag counts as runtime", []finding.Finding{
			fnd(noDevFlag, "CVE-1", feed.SeverityCritical)}, ReasonCritical, false},
		{"a high flaw in a dev dependency gives security fix", []finding.Finding{
			fnd(devTool, "CVE-1", feed.SeverityHigh)}, ReasonSecurityFix, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			if got[0].Reason.Code != tt.want || got[0].NotSure != tt.notSure {
				t.Errorf("reason %q, not sure %v; want %q, %v", got[0].Reason.Code, got[0].NotSure, tt.want, tt.notSure)
			}
		})
	}
}

func TestTheEffortFollowsTheMainActionAndTheKind(t *testing.T) {
	zed := app("/Applications/Zed.app", "1")
	tests := []struct {
		name string
		f    finding.Finding
		want string
	}{
		{"an update on disk needs a relaunch", fnd(zed, "CVE-1", feed.SeverityHigh, action(finding.ActionRelaunch)), EffortRelaunch},
		{"a macOS update needs a restart", fnd(osComp("macOS"), "CVE-1", feed.SeverityHigh, action(finding.ActionUpdateOS)), EffortRestart},
		// The Command Line Tools come through Software Update too, but they
		// install without a restart.
		{"a Command Line Tools update takes a few minutes", fnd(runtime("apple", "python", "3.9.6"), "CVE-1", feed.SeverityHigh, action(finding.ActionUpdateOS)), EffortUpdate},
		{"a Docker image is rebuilt", fnd(imagePkg("api:latest", "openssl"), "CVE-1", feed.SeverityHigh, action(finding.ActionRebuildImage)), EffortRebuild},
		{"a finding with no fix has no fix yet", fnd(zed, "CVE-1", feed.SeverityHigh, action(finding.ActionRemoveOrMitigate)), EffortNoFix},
		{"a Docker image with no fix has no fix yet", fnd(imagePkg("api:latest", "openssl"), "CVE-1", feed.SeverityHigh, action(finding.ActionRemoveOrMitigate)), EffortNoFix},
		{"an app update takes a few minutes", fnd(zed, "CVE-1", feed.SeverityHigh), EffortUpdate},
		// Flare cannot know whether Arc has shipped the newer engine, so the
		// person can only check for an update.
		{"the engine of a host browser is a check for an update", fnd(engineOf("/Applications/Arc.app", "arc"), "CVE-1", feed.SeverityHigh), EffortCheckUpdate},
		{"the engine of a host browser with no fix has no fix yet",
			fnd(engineOf("/Applications/Arc.app", "arc"), "CVE-1", feed.SeverityHigh, action(finding.ActionRemoveOrMitigate)), EffortNoFix},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build([]finding.Finding{tt.f})
			if len(got) != 1 || got[0].Effort.Code != tt.want {
				t.Fatalf("things %+v, want one with effort %q", got, tt.want)
			}
			// The app shows the label, so every effort code needs one.
			if got[0].Effort.Label == "" {
				t.Errorf("effort %q has no label", got[0].Effort.Code)
			}
		})
	}
}

func TestAnAppThingTakesTheGuideOfItsEntry(t *testing.T) {
	zed := app("/Applications/Zed.app", "1")
	guide := &feed.AppGuide{Description: "An editor.", ReleaseNotesURL: "https://zed.dev/releases", HomepageURL: "https://zed.dev"}
	// The less urgent finding holds the entry; the thing still takes it.
	withGuide := fnd(zed, "CVE-2", feed.SeverityHigh, func(f *finding.Finding) { f.App = guide })
	got := Build([]finding.Finding{fnd(zed, "CVE-1", feed.SeverityCritical), withGuide})
	if len(got) != 1 || got[0].Description != guide.Description || got[0].ReleaseNotesURL != guide.ReleaseNotesURL || got[0].HomepageURL != guide.HomepageURL {
		t.Fatalf("things %+v, want one with the three fields of the entry", got)
	}
	// An app with only advisory findings makes no update; Advisories holds it.
	advisory := fnd(zed, "CVE-1", feed.SeverityHigh, action(finding.ActionCheckAdvisory), func(f *finding.Finding) { f.App = guide })
	got = Build([]finding.Finding{advisory})
	if len(got) != 0 {
		t.Fatalf("things %+v, want no update for a pure advisory app", got)
	}
	if rows := Advisories([]finding.Finding{advisory}); len(rows) != 1 || rows[0].Name != "Zed" || len(rows[0].Flaws) != 1 {
		t.Fatalf("advisories = %+v, want the app advisory", rows)
	}
	got = Build([]finding.Finding{fnd(zed, "CVE-1", feed.SeverityHigh)})
	if got[0].Description != "" || got[0].ReleaseNotesURL != "" || got[0].HomepageURL != "" {
		t.Errorf("an app with no entry has %+v, want no guide fields", got[0])
	}
	// A repo never takes a guide, even if a finding carried one.
	got = Build([]finding.Finding{fnd(pkg("/r/api", "left-pad"), "CVE-1", feed.SeverityHigh, func(f *finding.Finding) { f.App = guide })})
	if len(got) != 1 || got[0].Kind != KindRepo || got[0].Description != "" || got[0].ReleaseNotesURL != "" {
		t.Errorf("things %+v, want one repo with no guide fields", got)
	}
}

func TestTheEffortOfAnAppFollowsHowItUpdates(t *testing.T) {
	zed := app("/Applications/Zed.app", "1")
	with := func(updates, command string, changes ...func(*finding.Finding)) finding.Finding {
		return fnd(zed, "CVE-1", feed.SeverityHigh, append(changes, func(f *finding.Finding) {
			f.App = &feed.AppGuide{Updates: updates}
			f.Action.Command = command
		})...)
	}
	// R737: the receipt of the copy, not the entry, says that the App Store
	// updates it.
	appStore := func(f *finding.Finding) {
		a := *f.Component.App
		a.AppStore = true
		f.Component.App = &a
	}
	host := fnd(engineOf("/Applications/Arc.app", "arc"), "CVE-1", feed.SeverityHigh, func(f *finding.Finding) {
		f.App = &feed.AppGuide{Updates: feed.UpdatesVendorDownload}
	})
	tests := []struct {
		name string
		f    finding.Finding
		want string
	}{
		{"app store", with(feed.UpdatesAppStore, ""), EffortAppStore},
		{"vendor download", with(feed.UpdatesVendorDownload, ""), EffortDownload},
		{"homebrew only with a command", with(feed.UpdatesHomebrewOnly, "brew upgrade --cask zed"), EffortOneCommand},
		{"homebrew only without a command", with(feed.UpdatesHomebrewOnly, ""), EffortUpdate},
		{"self with a command", with(feed.UpdatesSelf, "brew upgrade --cask zed"), EffortUpdate},
		{"app store with a relaunch", with(feed.UpdatesAppStore, "", action(finding.ActionRelaunch)), EffortRelaunch},
		{"host engine with vendor download", host, EffortCheckUpdate},
		{"app store copy of a self entry", with(feed.UpdatesSelf, "", appStore), EffortAppStore},
		{"app store copy with no entry", fnd(zed, "CVE-1", feed.SeverityHigh, appStore), EffortAppStore},
		{"app store copy with a relaunch", with(feed.UpdatesSelf, "", appStore, action(finding.ActionRelaunch)), EffortRelaunch},
		{"app store copy with no fix", with(feed.UpdatesSelf, "", appStore, action(finding.ActionRemoveOrMitigate)), EffortNoFix},
		// R507 limits the entry's update mode to the update action: an
		// entry on a no-fix or relaunch thing keeps its effort. A
		// check_advisory finding is an Advisory, not an update.
		{"app store entry with no fix", with(feed.UpdatesAppStore, "", action(finding.ActionRemoveOrMitigate)), EffortNoFix},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build([]finding.Finding{tt.f})
			if len(got) != 1 || got[0].Effort.Code != tt.want || got[0].Effort.Label == "" {
				t.Fatalf("things %+v, want one with effort %q and a label", got, tt.want)
			}
		})
	}
	if got := Build([]finding.Finding{with(feed.UpdatesVendorDownload, "", action(finding.ActionCheckAdvisory))}); len(got) != 0 {
		t.Fatalf("vendor download with only an unknown fix = %+v, want no update", got)
	}
}

func TestHiddenFindingsMakeNoThing(t *testing.T) {
	zed := app("/Applications/Zed.app", "1")
	low := fnd(zed, "CVE-1", feed.SeverityLow)
	if low.Tier != finding.Hidden {
		t.Fatalf("setup: tier %s, want hidden", low.Tier)
	}
	if got := Build([]finding.Finding{low}); len(got) != 0 {
		t.Errorf("things = %q, want none from a hidden finding", ids(got))
	}
	got := Build([]finding.Finding{low, fnd(zed, "CVE-2", feed.SeverityHigh)})
	if len(got) != 1 || got[0].Flaws != 1 || slices.Contains(got[0].FindingKeys, low.Key) {
		t.Errorf("things %+v, want one thing without the hidden finding", got)
	}
}

func TestThingsAreOrderedByTimeWordThenUrgency(t *testing.T) {
	got := Build([]finding.Finding{
		fnd(app("/Applications/B.app", "1"), "CVE-1", feed.SeverityHigh),                   // later
		fnd(app("/Applications/A.app", "1"), "CVE-2", feed.SeverityHigh),                   // later, same urgency
		fnd(app("/Applications/C.app", "1"), "CVE-3", feed.SeverityCritical),               // this week
		fnd(app("/Applications/D.app", "1"), "CVE-4", feed.SeverityCritical, notSure, kev), // this week, exploited
		fnd(app("/Applications/E.app", "1"), "CVE-5", feed.SeverityMedium, kev),            // today
		// Later too, because the code does not call the flawed function,
		// but critical comes before high in the same tier.
		fnd(pkg("/r/tools", "minimist"), "CVE-6", feed.SeverityCritical, notCalled),
	})
	want := []string{
		"app|/Applications/E.app",
		"app|/Applications/D.app",
		"app|/Applications/C.app",
		"repo|/r/tools",
		"app|/Applications/A.app",
		"app|/Applications/B.app",
	}
	if !slices.Equal(ids(got), want) {
		t.Errorf("order = %q, want %q", ids(got), want)
	}
	var whens []string
	for _, th := range got {
		whens = append(whens, th.When)
	}
	if wantWhen := []string{Today, ThisWeek, ThisWeek, Later, Later, Later}; !slices.Equal(whens, wantWhen) {
		t.Errorf("time words = %q, want %q", whens, wantWhen)
	}
}

func TestAReachableThingSaysWhyInItsDetail(t *testing.T) {
	why := func(reason string) func(*finding.Finding) {
		return func(f *finding.Finding) { f.Exposed, f.ExposedReason = true, reason }
	}
	c := pkg("/r/app", "lodash")
	// A mapped cask has the product ID as its name and keeps its Homebrew
	// name in SourceID (match.Resolve), so the two names differ here.
	cask := brew(inventory.KindCask, "google-chrome")
	cask.Ecosystem, cask.Name = "Flare:macapp", "chrome"
	// The exposed findings are critical, so that they notify: an exposed
	// finding counts as reachable only at tier top or notify (agent dry run,
	// T6), and an exposed high flaw is only listed.
	tests := []struct {
		name string
		fs   []finding.Finding
		want string
	}{
		{"a browser opens web pages", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityCritical, why("opens internet content"))}, "app opens web pages"},
		{"a listener names its port", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityCritical, why("listens on port 8080"))}, "app listens on port 8080"},
		{"an unknown reason keeps its engine text", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityCritical, why("is a thing"))}, "app is a thing"},
		{"a not sure finding gives no detail", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityHigh, why("listens on port 1"), notSure)}, ""},
		{"the most urgent exposed finding wins", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityHigh, why("listens on port 1")),
			fnd(c, "CVE-2", feed.SeverityCritical, why("listens on port 2"))}, "app listens on port 2"},
		{"a Homebrew cask that opens web pages is named by its Homebrew name", []finding.Finding{
			fnd(cask, "CVE-1", feed.SeverityCritical, why("opens internet content"))}, "google-chrome opens web pages"},
		{"a Homebrew service that listens is named by its formula", []finding.Finding{
			fnd(brew(inventory.KindFormula, "postgresql@16"), "CVE-1", feed.SeverityCritical, why("listens on port 5432")),
			fnd(brew(inventory.KindFormula, "jq"), "CVE-2", feed.SeverityHigh)}, "postgresql@16 listens on port 5432"},
		{"a thing that is not reachable has no detail", []finding.Finding{
			fnd(c, "CVE-1", feed.SeverityHigh, kev)}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			if got[0].Detail != tt.want {
				t.Errorf("detail %q, want %q", got[0].Detail, tt.want)
			}
		})
	}
}

// builtFinding makes the finding of a package with finding.Build and not by
// hand, so its action is the one that the engine gives, with its command and
// its note about a package that a parent holds.
func builtFinding(t *testing.T, c inventory.Component, vuln, fixed string) finding.Finding {
	t.Helper()
	m := match.Match{
		Component: c,
		Record: feed.Record{ID: vuln, Kind: feed.KindVuln, Severity: feed.Severity{Level: feed.SeverityHigh},
			Refs: []string{"https://example.test/" + vuln}},
		Affected: feed.Affected{Ecosystem: c.Ecosystem, Package: c.Name,
			Action: feed.Action{Type: finding.ActionBumpDependency, FixedVersions: []string{fixed}}},
		Version:    c.Version,
		Confidence: match.Certain,
	}
	return finding.Build([]match.Match{m}, nil, time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC))[0]
}

// TestTheActionsOfAThingAreTheGroupsOfItsFindings checks the plan of the
// agent dry run 2 fixes, Task 1, item 3, at the level that sees the finding
// keys: finding.Group is the one rule that gives the actions of a thing and
// the out.Actions of a scan, so for each thing the groups of its own
// findings must hold the same finding keys as the groups of the whole scan
// that belong to it, and Build must make an action of each group. The scan
// has a package that its parent holds at an old version (ruling R465): the
// parent is updated by an earlier step, which frees the package, and a
// third package of the same lock file has no parent. The thing also has
// the combined action of a repo, which is no group.
func TestTheActionsOfAThingAreTheGroupsOfItsFindings(t *testing.T) {
	const repo = "/r/app"
	held := via("vitest", "@vitest/mocker")
	held.Requirers = []inventory.Requirer{{Name: "vitest", Version: "4.0.9", Range: "4.0.9"}}
	fs := []finding.Finding{
		builtFinding(t, dep(repo, "package-lock.json", "vitest", "4.0.9", direct), "CVE-1", "4.1.11"),
		builtFinding(t, dep(repo, "package-lock.json", "@vitest/mocker", "4.0.9", held), "CVE-2", "4.0.10"),
		builtFinding(t, dep(repo, "package-lock.json", "free", "1.0.0", via("parent", "free")), "CVE-3", "1.0.5"),
		fnd(app("/Applications/Zed.app", "1.0"), "CVE-4", feed.SeverityHigh, fix("1.1")),
	}
	if fs[1].Action.Command != "" {
		t.Fatalf("the held package has the command %q, so it is not held", fs[1].Action.Command)
	}
	keySets := func(groups []finding.ActionGroup) []string {
		var out []string
		for _, g := range groups {
			out = append(out, strings.Join(g.FindingKeys, ","))
		}
		slices.Sort(out)
		return out
	}
	whole := finding.Group(fs)
	built := Build(fs)
	if len(built) != 2 {
		t.Fatalf("things = %q, want the repo and the app", ids(built))
	}
	for _, th := range built {
		mine := map[string]bool{}
		var own []finding.Finding
		for _, f := range fs {
			if slices.Contains(th.FindingKeys, f.Key) {
				mine[f.Key], own = true, append(own, f)
			}
		}
		var fromWhole []finding.ActionGroup
		for _, g := range whole {
			if mine[g.FindingKeys[0]] {
				fromWhole = append(fromWhole, g)
			}
		}
		groups := finding.Group(own)
		if got, want := keySets(groups), keySets(fromWhole); !slices.Equal(got, want) {
			t.Errorf("%s: the groups of its findings hold %q, the groups of the scan that belong to it hold %q", th.ID, got, want)
		}
		for _, g := range groups {
			if !slices.ContainsFunc(th.Actions, func(a finding.Action) bool { return sameAction(a, g.Action) }) {
				t.Errorf("%s: no action of the thing is the action of the group %q", th.ID, g.FindingKeys)
			}
		}
		// Besides the groups, a thing has only its main action and the
		// combined action of a repo or Homebrew.
		extra := 0
		for _, a := range th.Actions {
			if !slices.ContainsFunc(groups, func(g finding.ActionGroup) bool { return sameAction(a, g.Action) }) {
				extra++
			}
		}
		if extra > 1 {
			t.Errorf("%s: %d actions are no group of its findings, want at most the combined one", th.ID, extra)
		}
	}
}

// TestKindAreaAgreesWithThePathsThatBuildGives checks that the area that
// KindArea gives a thing kind is the area of the paths that Build stores for
// the thing, so that a thing read back from JSON, which has no Paths, is
// merged by the same area that the scan checked it in (R671).
func TestKindAreaAgreesWithThePathsThatBuildGives(t *testing.T) {
	inUse := inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{{Name: "web-1", State: "running"}}, Pull: "web:1"}
	tests := []struct {
		name string
		c    inventory.Component
	}{
		{"an app", app("/Applications/Zed.app", "1")},
		{"macOS", osComp("macOS")},
		{"Safari", osComp("Safari")},
		{"a formula", brew(inventory.KindFormula, "jq")},
		{"a runtime", runtime("nvm", "node", "20.1.0")},
		{"an extension", extension("/Users/me/.vscode/extensions", "ms.python", "1.0")},
		{"a lock file package", pkg("/r/app", "lodash")},
		{"an image package with a Docker use", used("web:1", "openssl", inUse)},
		{"an image package with no Docker use", imagePkg("legacy:1", "openssl")},
		{"a Dockerfile base image", baseImage("/r/app", "/r/app/Dockerfile")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build([]finding.Finding{fnd(tt.c, "CVE-1", feed.SeverityHigh, fix("9.9.9"))})
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			th := got[0]
			if len(th.Paths) != 1 {
				t.Fatalf("paths = %v, want one area", th.Paths)
			}
			area := KindArea(th.Kind)
			if _, ok := th.Paths[area]; !ok {
				t.Errorf("KindArea(%q) = %q, but Build stored the paths in %v", th.Kind, area, th.Paths)
			}
		})
	}
}

// TestTheAppAreaFixtureHoldsTheRuleOfThisEngine checks the fixture that the
// app reads (Task 4 of the Check again plan) against KindArea, and that it
// names every thing kind that this package declares, so that a kind added
// later cannot be missing from the app's copy of the rule.
func TestTheAppAreaFixtureHoldsTheRuleOfThisEngine(t *testing.T) {
	body, err := os.ReadFile("../../app/Tests/FlareKitTests/Fixtures/thing-areas.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]string
	if err := json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	for kind, area := range fixture {
		if got := KindArea(kind); got != area {
			t.Errorf("KindArea(%q) = %q, the fixture says %q", kind, got, area)
		}
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, id := range spec.Names {
				if i >= len(spec.Values) {
					continue
				}
				lit, isLit := spec.Values[i].(*ast.BasicLit)
				if isLit && lit.Kind == token.STRING && len(id.Name) > 4 && strings.HasPrefix(id.Name, "Kind") {
					v, _ := strconv.Unquote(lit.Value)
					declared = append(declared, v)
				}
			}
			return true
		})
	}
	if len(declared) == 0 {
		t.Fatal("found no Kind constant in the package")
	}
	for _, kind := range declared {
		if _, ok := fixture[kind]; !ok {
			t.Errorf("the thing kind %q is not in the fixture", kind)
		}
	}
}

func TestAnAppThingHasTheVersionOfItsFindings(t *testing.T) {
	c := app("/Applications/Cursor.app", "3.31.15")
	c.Name = "cursor"
	got := BuildAt([]finding.Finding{
		fnd(c, "CVE-2026-1", feed.SeverityHigh),
		fnd(c, "CVE-2026-2", feed.SeverityHigh),
	}, time.Now())
	if len(got) != 1 || got[0].Version != "3.31.15" {
		t.Fatalf("things = %+v, want one thing with version 3.31.15", got)
	}
}

func TestAThingWithTwoVersionsHasNoVersion(t *testing.T) {
	const path = "/Applications/Cursor.app"
	got := Build([]finding.Finding{
		fnd(app(path, "1.0"), "CVE-2026-1", feed.SeverityHigh),
		fnd(app(path, "2.0"), "CVE-2026-2", feed.SeverityHigh),
	})
	if len(got) != 1 || got[0].Version != "" {
		t.Fatalf("things = %+v, want one thing with no version", got)
	}
}

func TestAnEngineFindingGivesTheVersionOfItsApp(t *testing.T) {
	const path = "/Applications/Zen.app"
	engine := func(hostVersion string) finding.Finding {
		c := engineOf(path, "zen")
		c.Version = "160.0.1"
		c.App.HostVersion = hostVersion
		return fnd(c, "CVE-2026-11", feed.SeverityHigh, notSure)
	}
	own := fnd(app(path, "1.17.3b"), "CVE-2026-10", feed.SeverityHigh)
	tests := []struct {
		name string
		fs   []finding.Finding
		want string
	}{
		{"engine findings only", []finding.Finding{engine("1.17.3b")}, "1.17.3b"},
		{"engine and own findings", []finding.Finding{own, engine("1.17.3b")}, "1.17.3b"},
		{"an engine finding of an older build", []finding.Finding{engine("")}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Build(tc.fs)
			if len(got) != 1 || got[0].Version != tc.want {
				t.Errorf("version = %+v, want %q", got, tc.want)
			}
		})
	}
}

func TestARepoThingHasNoVersion(t *testing.T) {
	got := Build([]finding.Finding{fnd(pkg("/Users/me/code/web", "left-pad"), "CVE-2026-1", feed.SeverityHigh)})
	if len(got) != 1 || got[0].Kind != KindRepo || got[0].Version != "" {
		t.Fatalf("things = %+v, want one repo thing with no version", got)
	}
}

func TestAHomebrewThingHasNoVersionWhenOneProductIsLeft(t *testing.T) {
	tests := []struct {
		name string
		c    inventory.Component
	}{
		{"a formula", brew(inventory.KindFormula, "openssl")},
		{"a cask", brew(inventory.KindCask, "firefox")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Build([]finding.Finding{fnd(tc.c, "CVE-2026-1", feed.SeverityHigh)})
			if len(got) != 1 || got[0].Kind != KindHomebrew || got[0].Version != "" {
				t.Fatalf("things = %+v, want one Homebrew thing with no version", got)
			}
		})
	}
}

func TestAThingOfTwoProductsAtOneVersionHasNoVersion(t *testing.T) {
	got := Build([]finding.Finding{
		fnd(brew(inventory.KindFormula, "openssl"), "CVE-2026-1", feed.SeverityHigh),
		fnd(brew(inventory.KindFormula, "curl"), "CVE-2026-2", feed.SeverityHigh),
	})
	if len(got) != 1 || got[0].Kind != KindHomebrew || got[0].Version != "" {
		t.Fatalf("things = %+v, want one Homebrew thing with no version", got)
	}
}
