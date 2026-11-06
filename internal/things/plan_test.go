package things

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// dep makes a code package of repo in the lock file lock (relative to the
// repo, as the lock file scan stores it), with the ecosystem of that file.
func dep(repo, lock, name, ver string, d inventory.DepInfo) inventory.Component {
	eco := "npm"
	switch filepath.Base(lock) {
	case "uv.lock", "poetry.lock", "Pipfile.lock":
		eco = "PyPI"
	case "go.mod":
		eco = "Go"
	}
	if strings.Contains(filepath.Base(lock), "requirements") {
		eco = "PyPI"
	}
	d.LockFile = lock
	return inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: eco, Name: name, Version: ver,
		Location: inventory.Location{Path: filepath.Join(repo, lock), Repo: repo},
		Dep:      &d,
	}
}

var (
	direct   = inventory.DepInfo{Direct: true, DirectKnown: true}
	indirect = inventory.DepInfo{DirectKnown: true}
)

// via is an indirect package that chain brings in, from the direct
// dependency at its top to the package itself.
func via(chain ...string) inventory.DepInfo {
	return inventory.DepInfo{DirectKnown: true, Chain: chain}
}

// bump gives a finding the dependency fix v, as finding.Build does for a
// fix in the installed major.
func bump(v string) func(*finding.Finding) {
	return func(f *finding.Finding) {
		f.Fix = match.Fix{Version: v}
		f.Action = finding.Action{Type: finding.ActionBumpDependency, Title: "Update " + f.Component.Name + " to " + v, Steps: []string{}}
	}
}

// majorBump gives a finding a fix in a higher major.
func majorBump(v string) func(*finding.Finding) {
	return func(f *finding.Finding) {
		bump(v)(f)
		f.Fix.OtherMajor = true
	}
}

func noFix(f *finding.Finding) {
	f.Fix = match.Fix{NoFix: true}
	f.Action = finding.Action{Type: finding.ActionRemoveOrMitigate, Title: "No fix exists", Steps: []string{}}
}

// planOf builds the one repo thing of fs and returns its plan.
func planOf(t *testing.T, fs ...finding.Finding) []PlanFolder {
	t.Helper()
	got := Build(fs)
	if len(got) != 1 || got[0].Kind != KindRepo {
		t.Fatalf("things = %q, want one repo thing", ids(got))
	}
	return got[0].Plan
}

// stepOf returns the step of a kind in a folder, or fails.
func stepOf(t *testing.T, f PlanFolder, kind string) PlanStep {
	t.Helper()
	for _, s := range f.Steps {
		if s.Kind == kind {
			return s
		}
	}
	t.Fatalf("folder %s has no %s step: %+v", f.Folder, kind, f.Steps)
	return PlanStep{}
}

func names(ps []PlanPackage) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Name+"@"+p.From)
	}
	return out
}

func TestAPlanHasOneFolderPerLockFile(t *testing.T) {
	const repo = "/r/mono"
	rebuild := func(f *finding.Finding) {
		f.Action = finding.Action{Type: finding.ActionRebuildImage, Title: "Rebuild on node:22", Steps: []string{"Change FROM node:16 to FROM node:22 in /r/mono/Dockerfile."}}
	}
	plan := planOf(t,
		fnd(dep(repo, "package-lock.json", "lodash", "4.17.0", direct), "CVE-1", feed.SeverityHigh, bump("4.17.21")),
		fnd(dep(repo, "apps/web/pnpm-lock.yaml", "next", "14.0.0", direct), "CVE-2", feed.SeverityCritical, bump("14.2.0")),
		fnd(dep(repo, "apps/web/pnpm-lock.yaml", "react", "18.0.0", direct), "CVE-3", feed.SeverityHigh, bump("18.0.1")),
		// Two requirements files in one folder are two lock files, with a
		// pin to change in each.
		fnd(dep(repo, "requirements.txt", "flask", "2.0.0", direct), "CVE-4", feed.SeverityMedium, bump("2.0.3"), epss(0.02)),
		fnd(dep(repo, "requirements-dev.txt", "pytest", "7.0.0", direct), "CVE-5", feed.SeverityMedium, bump("7.2.0"), epss(0.01)),
		// A Dockerfile next to a lock file is a folder of its own kind.
		fnd(baseImage(repo, repo+"/Dockerfile"), "eol:nodejs:16", feed.SeverityUnknown, eol, rebuild),
	)
	type folder struct{ Folder, Relative, Tool, LockFile string }
	var got []folder
	for _, f := range plan {
		got = append(got, folder{f.Folder, f.Relative, f.Tool, f.LockFile})
	}
	// The order is the urgency of the most urgent finding of each folder.
	want := []folder{
		{repo + "/apps/web", "apps/web", "pnpm", "pnpm-lock.yaml"},
		{repo, "", "npm", "package-lock.json"},
		{repo, "", "pip", "requirements.txt"},
		{repo, "", "pip", "requirements-dev.txt"},
		{repo, "", "docker", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("folders = %+v\nwant %+v", got, want)
	}
	if web := plan[0]; !slices.Equal(names(stepOf(t, web, StepUpdate).Packages), []string{"next@14.0.0", "react@18.0.0"}) {
		t.Errorf("apps/web packages = %v, want next and react", names(stepOf(t, web, StepUpdate).Packages))
	}
}

func TestStepsComeInTheFixedOrder(t *testing.T) {
	const repo = "/r/app"
	npm := func(name string, d inventory.DepInfo) inventory.Component {
		return dep(repo, "package-lock.json", name, "1.0.0", d)
	}
	stdlib := dep(repo, "go.mod", "stdlib", "1.25.0", direct)
	goUpdate := func(v string) func(*finding.Finding) {
		return func(f *finding.Finding) {
			f.Fix = match.Fix{Version: v}
			f.Action = finding.Action{Type: finding.ActionUpdateApp, Title: "Update stdlib to " + v, Steps: []string{}}
		}
	}
	tests := []struct {
		name       string
		fs         []finding.Finding
		want       []string // step kinds
		wantRemove []string // the packages of the remove step
		wantOther  []string // the titles of the other steps
	}{
		{"an npm folder, given most urgent first as a major", []finding.Finding{
			fnd(npm("express", direct), "CVE-1", feed.SeverityCritical, majorBump("2.0.0")),
			fnd(npm("debug", indirect), "CVE-2", feed.SeverityHigh, bump("1.0.5")),
			// Used in real attacks, so more urgent than the malicious package;
			// the malicious package still comes first in the remove step.
			fnd(npm("minimist", direct), "CVE-3", feed.SeverityCritical, noFix, kev),
			fnd(npm("lodash", direct), "CVE-4", feed.SeverityMedium, bump("1.0.1")),
			fnd(npm("evil", indirect), "MAL-1", feed.SeverityLow, malicious),
		}, []string{StepRemove, StepUpdate, StepRefresh, StepMajor}, []string{"evil@1.0.0", "minimist@1.0.0"}, nil},
		{"a package whose fix is in another major for one flaw is a major", []finding.Finding{
			fnd(npm("lodash", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(npm("lodash", direct), "CVE-2", feed.SeverityMedium, majorBump("2.0.0")),
		}, []string{StepMajor}, nil, nil},
		// The Go version is one step at the highest fix, as one new Go fixes
		// every finding below it.
		{"a go folder with the Go version", []finding.Finding{
			fnd(stdlib, "GO-1", feed.SeverityCritical, goUpdate("1.25.2")),
			fnd(dep(repo, "go.mod", "golang.org/x/net", "0.30.0", direct), "GO-2", feed.SeverityHigh, bump("0.38.0")),
			fnd(stdlib, "GO-3", feed.SeverityHigh, goUpdate("1.25.5")),
		}, []string{StepUpdate, StepOther}, nil, []string{"Update stdlib to 1.25.5"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := planOf(t, tt.fs...)
			if len(plan) != 1 {
				t.Fatalf("plan has %d folders, want 1", len(plan))
			}
			var kinds, others []string
			for _, s := range plan[0].Steps {
				kinds = append(kinds, s.Kind)
				if s.Kind == StepOther {
					others = append(others, s.Title)
				}
			}
			if !slices.Equal(kinds, tt.want) {
				t.Errorf("steps = %v, want %v", kinds, tt.want)
			}
			if tt.wantRemove != nil {
				if got := names(stepOf(t, plan[0], StepRemove).Packages); !slices.Equal(got, tt.wantRemove) {
					t.Errorf("remove packages = %v, want %v (malicious first)", got, tt.wantRemove)
				}
			}
			if !slices.Equal(others, tt.wantOther) {
				t.Errorf("other steps = %q, want %q", others, tt.wantOther)
			}
		})
	}
}

func TestCommandsOfAStepAreCombined(t *testing.T) {
	const repo = "/r/app"
	ws := inventory.DepInfo{DirectKnown: true, Workspace: true}
	tests := []struct {
		name string
		fs   []finding.Finding
		kind string
		want []string
	}{
		{"npm direct packages", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.2.3")),
			fnd(dep(repo, "package-lock.json", "b", "2.0.0", direct), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
		}, StepUpdate, []string{"npm install 'a@1.2.3' 'b@2.0.1'"}},
		{"pnpm workspace refresh", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "x", "1.0.0", ws), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
			fnd(dep(repo, "pnpm-lock.yaml", "y", "1.0.0", ws), "CVE-2", feed.SeverityHigh, bump("1.1.0")),
		}, StepRefresh, []string{"pnpm update -r 'x' 'y'"}},
		{"uv repeats the option", []finding.Finding{
			fnd(dep(repo, "uv.lock", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.2.3")),
			fnd(dep(repo, "uv.lock", "b", "2.0.0", direct), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
		}, StepUpdate, []string{"uv lock --upgrade-package 'a==1.2.3' --upgrade-package 'b==2.0.1'"}},
		{"go adds go mod tidy", []finding.Finding{
			fnd(dep(repo, "go.mod", "golang.org/x/net", "0.30.0", direct), "GO-1", feed.SeverityHigh, bump("0.38.0")),
			fnd(dep(repo, "go.mod", "golang.org/x/text", "0.3.0", indirect), "GO-2", feed.SeverityHigh, bump("0.3.8")),
		}, StepUpdate, []string{"go get 'golang.org/x/net@v0.38.0' 'golang.org/x/text@v0.3.8'", "go mod tidy"}},
		// pnpm and yarn lock files give no chain, so a nested copy of a direct
		// name stays direct (ruling R148). One command never asks for two
		// versions of one package.
		{"two copies of one name get two commands", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "x", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.5.0")),
			fnd(dep(repo, "pnpm-lock.yaml", "x", "2.0.0", direct), "CVE-2", feed.SeverityHigh, bump("2.3.0")),
			fnd(dep(repo, "pnpm-lock.yaml", "a", "1.0.0", direct), "CVE-3", feed.SeverityHigh, bump("1.0.1")),
		}, StepUpdate, []string{"pnpm update 'a@1.0.1' 'x@1.5.0'", "pnpm update 'x@2.3.0'"}},
		{"a package with two flaws moves to the highest fix", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.3.0")),
			fnd(dep(repo, "package-lock.json", "a", "1.0.0", direct), "CVE-2", feed.SeverityCritical, bump("1.2.0")),
		}, StepUpdate, []string{"npm install 'a@1.3.0'"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := planOf(t, tt.fs...)
			if got := stepOf(t, plan[0], tt.kind).Commands; !slices.Equal(got, tt.want) {
				t.Errorf("commands = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAPackageWithNoCommandKeepsItsNote(t *testing.T) {
	const repo = "/r/app"
	classic := inventory.DepInfo{DirectKnown: true, Yarn: inventory.YarnClassic}
	tests := []struct {
		name         string
		fs           []finding.Finding
		want         []string // commands
		note         string   // a note of the step holds this
		override     string   // the override holds this
		overrideNone string   // the override does not hold this
	}{
		// Yarn 1 has no command for an indirect package (ruling R150): the
		// step says to add the resolution and run yarn install.
		{"Yarn 1 refresh", []finding.Finding{
			fnd(dep(repo, "yarn.lock", "x", "1.0.0", classic), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
		}, []string{}, `"resolutions" in package.json`, `"x": "1.0.5"`, ""},
		{"a name that is not safe in a shell", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "safe", "1.0.0", indirect), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
			fnd(dep(repo, "package-lock.json", "bad'name", "1.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("1.0.5")),
		}, []string{"npm update 'safe'"}, "bad'name: " + finding.UnsafeNote, `"safe": "1.0.5"`, "bad'name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], StepRefresh)
			if !slices.Equal(s.Commands, tt.want) {
				t.Errorf("commands = %q, want %q", s.Commands, tt.want)
			}
			if !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, tt.note) }) {
				t.Errorf("notes = %q, want one with %q", s.Notes, tt.note)
			}
			if !strings.Contains(s.Override, tt.override) || tt.overrideNone != "" && strings.Contains(s.Override, tt.overrideNone) {
				t.Errorf("override = %q, want %q in it and not %q", s.Override, tt.override, tt.overrideNone)
			}
		})
	}
}

func TestTheRefreshStepNamesTheParentAndTheOverride(t *testing.T) {
	const repo = "/r/app"
	berry := inventory.DepInfo{DirectKnown: true, Yarn: inventory.YarnBerry}
	two := func(lock string, dx, dy inventory.DepInfo) []finding.Finding {
		return []finding.Finding{
			fnd(dep(repo, lock, "x", "1.0.0", dx), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
			fnd(dep(repo, lock, "y", "2.0.0", dy), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
		}
	}
	tests := []struct {
		name     string
		fs       []finding.Finding
		via      string // the Via of x
		parent   string // the stays-old note names this
		override string
	}{
		{"npm names the one parent", two("package-lock.json", via("parent", "mid", "x"), via("parent", "y")), "parent", "(parent)",
			"\"overrides\": {\n  \"x\": \"1.0.5\",\n  \"y\": \"2.0.1\"\n}"},
		{"npm with two parents points to each package", two("package-lock.json", via("p1", "x"), via("p2", "y")), "p1", "(shown on each package)",
			"\"overrides\": {\n  \"x\": \"1.0.5\",\n  \"y\": \"2.0.1\"\n}"},
		{"pnpm", two("pnpm-lock.yaml", indirect, indirect), "", "brings it in,",
			"overrides:\n  \"x\": \"1.0.5\"\n  \"y\": \"2.0.1\""},
		{"yarn 2 and later", two("yarn.lock", berry, berry), "", "brings it in,",
			"\"resolutions\": {\n  \"x\": \"1.0.5\",\n  \"y\": \"2.0.1\"\n}"},
		{"uv", two("uv.lock", indirect, indirect), "", "brings it in,",
			"[tool.uv]\noverride-dependencies = [\n  \"x==1.0.5\",\n  \"y==2.0.1\",\n]"},
		// poetry has no override, so the step names only the parent.
		{"poetry", two("poetry.lock", indirect, indirect), "", "brings it in.", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], StepRefresh)
			if s.Override != tt.override {
				t.Errorf("override = %q, want %q", s.Override, tt.override)
			}
			if s.Packages[0].Via != tt.via {
				t.Errorf("via of x = %q, want %q", s.Packages[0].Via, tt.via)
			}
			if !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, tt.parent) }) {
				t.Errorf("notes = %q, want the stays-old step with %q", s.Notes, tt.parent)
			}
		})
	}
}

func TestAMajorPackageLinksToItsVersions(t *testing.T) {
	const repo = "/r/app"
	tests := []struct {
		name, lock, pkg, want string
	}{
		{"npm", "package-lock.json", "@scope/x", "https://www.npmjs.com/package/@scope/x?activeTab=versions"},
		{"PyPI", "uv.lock", "Foo_Bar", "https://pypi.org/project/Foo_Bar/#history"},
		{"Go", "go.mod", "golang.org/x/net", "https://pkg.go.dev/golang.org/x/net?tab=versions"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := planOf(t,
				fnd(dep(repo, tt.lock, tt.pkg, "1.0.0", direct), "CVE-1", feed.SeverityHigh, majorBump("2.0.0")),
				fnd(dep(repo, tt.lock, "other", "1.0.0", direct), "CVE-2", feed.SeverityHigh, bump("1.0.1")),
			)
			if got := stepOf(t, plan[0], StepMajor).Packages[0].ReleaseURL; got != tt.want {
				t.Errorf("release URL = %q, want %q", got, tt.want)
			}
			// A package in its own major needs no release notes.
			if got := stepOf(t, plan[0], StepUpdate).Packages[0].ReleaseURL; got != "" {
				t.Errorf("same-major release URL = %q, want none", got)
			}
		})
	}
}

func TestAPackageInTwoFoldersShowsInBoth(t *testing.T) {
	const repo = "/r/mono"
	plan := planOf(t,
		fnd(dep(repo, "a/package-lock.json", "lodash", "4.17.0", direct), "CVE-1", feed.SeverityHigh, bump("4.17.21")),
		fnd(dep(repo, "b/package-lock.json", "lodash", "4.17.0", direct), "CVE-1", feed.SeverityHigh, bump("4.17.21")),
	)
	if len(plan) != 2 {
		t.Fatalf("plan has %d folders, want 2: %+v", len(plan), plan)
	}
	for _, f := range plan {
		s := stepOf(t, f, StepUpdate)
		if !slices.Equal(names(s.Packages), []string{"lodash@4.17.0"}) || !slices.Equal(s.Commands, []string{"npm install 'lodash@4.17.21'"}) {
			t.Errorf("folder %s: packages %v, commands %q; want lodash and its command", f.Relative, names(s.Packages), s.Commands)
		}
	}
}

func TestARepoWithOnlyUpdatesIsOneCommand(t *testing.T) {
	const repo = "/r/app"
	update := fnd(dep(repo, "package-lock.json", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1"))
	refresh := fnd(dep(repo, "package-lock.json", "b", "1.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("1.0.1"))
	tests := []struct {
		name string
		fs   []finding.Finding
		want string
	}{
		{"updates and refreshes with commands", []finding.Finding{update, refresh}, EffortOneCommand},
		{"a new major", []finding.Finding{update, fnd(dep(repo, "package-lock.json", "c", "1.0.0", direct), "CVE-3", feed.SeverityMedium, majorBump("2.0.0"))}, EffortCodeChange},
		{"a refresh with no command", []finding.Finding{update,
			fnd(dep(repo, "yarn.lock", "d", "1.0.0", inventory.DepInfo{DirectKnown: true, Yarn: inventory.YarnClassic}), "CVE-4", feed.SeverityMedium, bump("1.0.1"))}, EffortCodeChange},
		{"a Dockerfile step", []finding.Finding{update,
			fnd(baseImage(repo, repo+"/Dockerfile"), "eol:nodejs:16", feed.SeverityUnknown, eol, action(finding.ActionRebuildImage))}, EffortCodeChange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 || got[0].Effort.Code != tt.want {
				t.Fatalf("things %+v, want one with effort %q", got, tt.want)
			}
		})
	}
}
