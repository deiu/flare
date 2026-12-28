package things

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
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
	// pnpmWorkspace is an indirect package of a pnpm workspace, whose
	// override goes in pnpm-workspace.yaml (agent dry run 3, P4).
	pnpmWorkspace = inventory.DepInfo{DirectKnown: true, Workspace: true}
	// pnpmWorkspaceDirect is a direct package of a pnpm workspace.
	pnpmWorkspaceDirect = inventory.DepInfo{Direct: true, DirectKnown: true, Workspace: true}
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
	plan := planOf(t,
		fnd(dep(repo, "package-lock.json", "lodash", "4.17.0", direct), "CVE-1", feed.SeverityHigh, bump("4.17.21")),
		fnd(dep(repo, "apps/web/pnpm-lock.yaml", "next", "14.0.0", direct), "CVE-2", feed.SeverityCritical, bump("14.2.0")),
		fnd(dep(repo, "apps/web/pnpm-lock.yaml", "react", "18.0.0", direct), "CVE-3", feed.SeverityHigh, bump("18.0.1")),
		// Two requirements files in one folder are two lock files, with a
		// pin to change in each.
		fnd(dep(repo, "requirements.txt", "flask", "2.0.0", direct), "CVE-4", feed.SeverityMedium, bump("2.0.3"), epss(0.02)),
		fnd(dep(repo, "requirements-dev.txt", "pytest", "7.0.0", direct), "CVE-5", feed.SeverityMedium, bump("7.2.0"), epss(0.01)),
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
		// The package is in the update step for the flaw that its own major
		// fixes, and in the major step for the other (agent dry run 3, P1).
		{"a package with fixes in two majors is in two steps", []finding.Finding{
			fnd(npm("lodash", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(npm("lodash", direct), "CVE-2", feed.SeverityMedium, majorBump("2.0.0")),
		}, []string{StepUpdate, StepMajor}, nil, nil},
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
		// A pnpm importer lists the versions that are direct, and a yarn lock
		// file gives no chain, so these copies are direct (rulings R148 and
		// R435). One command never asks for two
		// versions of one package.
		{"two copies of one name get two commands", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "x", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.5.0")),
			fnd(dep(repo, "pnpm-lock.yaml", "x", "2.0.0", direct), "CVE-2", feed.SeverityHigh, bump("2.3.0")),
			fnd(dep(repo, "pnpm-lock.yaml", "a", "1.0.0", direct), "CVE-3", feed.SeverityHigh, bump("1.0.1")),
		}, StepUpdate, []string{"pnpm update 'a@1.0.1' 'x@1.5.0'", "pnpm update 'x@2.3.0'"}},
		{"pipenv puts a dev package in a second command", []finding.Finding{
			fnd(dep(repo, "Pipfile.lock", "a", "1.0.0", inventory.DepInfo{Direct: true, DirectKnown: true, DevSection: true}), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(dep(repo, "Pipfile.lock", "b", "2.0.0", direct), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
			fnd(dep(repo, "Pipfile.lock", "c", "3.0.0", inventory.DepInfo{Direct: true, DirectKnown: true, DevSection: true}), "CVE-3", feed.SeverityHigh, bump("3.0.1")),
		}, StepUpdate, []string{"pipenv install --dev 'a>=1.0.1' 'c>=3.0.1'", "pipenv install 'b>=2.0.1'"}},
		{"Yarn 1 updates", []finding.Finding{
			fnd(dep(repo, "yarn.lock", "a", "1.0.0", inventory.DepInfo{Direct: true, DirectKnown: true, Yarn: inventory.YarnClassic}), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(dep(repo, "yarn.lock", "b", "2.0.0", inventory.DepInfo{Direct: true, DirectKnown: true, Yarn: inventory.YarnClassic}), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
		}, StepUpdate, []string{"yarn upgrade 'a@1.0.1' 'b@2.0.1'"}},
		{"Yarn 2 updates", []finding.Finding{
			fnd(dep(repo, "yarn.lock", "a", "1.0.0", inventory.DepInfo{Direct: true, DirectKnown: true, Yarn: inventory.YarnBerry}), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(dep(repo, "yarn.lock", "b", "2.0.0", inventory.DepInfo{Direct: true, DirectKnown: true, Yarn: inventory.YarnBerry}), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
		}, StepUpdate, []string{"yarn up 'a@1.0.1' 'b@2.0.1'"}},
		{"poetry", []finding.Finding{
			fnd(dep(repo, "poetry.lock", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(dep(repo, "poetry.lock", "b", "2.0.0", direct), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
		}, StepUpdate, []string{"poetry update 'a' 'b'"}},
		{"pnpm refresh outside a workspace", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "x", "1.0.0", indirect), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
			fnd(dep(repo, "pnpm-lock.yaml", "y", "1.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("1.1.0")),
		}, StepRefresh, []string{"pnpm update 'x' 'y'"}},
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

// TestAPipStepChangesThePinsAndOnlyChecks checks the steps of a requirements
// file (ruling R176). The owner saw an agent run the first "Run:" line, pip
// install, which changes the Python of the Mac or fails on Homebrew Python,
// while the real fix, the pin change, was only a note. So a pip step has no
// command, and pip install -r of the file is one optional check, once for
// the step, with the note about the virtual environment after the pin notes.
func TestAPipStepChangesThePinsAndOnlyChecks(t *testing.T) {
	const repo = "/r/app"
	const check = "pip install -r 'requirements.txt'"
	tests := []struct {
		name      string
		fs        []finding.Finding
		kind      string
		title     string
		checks    []string
		firstNote string // the first note starts with this, when set
		before    string // the kind of an earlier step that has no check, when set
	}{
		{"two updates", []finding.Finding{
			fnd(dep(repo, "requirements.txt", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(dep(repo, "requirements.txt", "b", "2.0.0", direct), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
		}, StepUpdate, "Change the pins in requirements.txt", []string{check}, "a and b: Change the pin", ""},
		{"a new major", []finding.Finding{
			fnd(dep(repo, "requirements.txt", "c", "1.0.0", direct), "CVE-3", feed.SeverityHigh, majorBump("2.0.0")),
		}, StepMajor, "Move to a new major version", []string{check}, "", ""},
		// The check installs the whole file, so it comes once, after the
		// last pin change of the folder, and not before the major pins.
		{"an update and a new major", []finding.Finding{
			fnd(dep(repo, "requirements.txt", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(dep(repo, "requirements.txt", "c", "1.0.0", direct), "CVE-3", feed.SeverityHigh, majorBump("2.0.0")),
		}, StepMajor, "Move to a new major version", []string{check}, "", StepUpdate},
		{"a file name that is not safe in a shell", []finding.Finding{
			fnd(dep(repo, "requirements-'x.txt", "d", "1.0.0", direct), "CVE-4", feed.SeverityHigh, bump("1.0.1")),
		}, StepUpdate, "Change the pins in requirements-'x.txt", []string{}, "Change the pin of d", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			folder := planOf(t, tt.fs...)[0]
			s := stepOf(t, folder, tt.kind)
			if tt.before != "" {
				b := stepOf(t, folder, tt.before)
				if len(b.Checks) != 0 || slices.Contains(b.Notes, pipVenvNote) {
					t.Errorf("%s step: checks %q, notes %q; want no check and no check note before the last pin change", tt.before, b.Checks, b.Notes)
				}
			}
			if s.Title != tt.title {
				t.Errorf("title = %q, want %q", s.Title, tt.title)
			}
			if len(s.Commands) != 0 {
				t.Errorf("commands = %q, want none: the pin change is the fix", s.Commands)
			}
			if !slices.Equal(s.Checks, tt.checks) {
				t.Errorf("checks = %q, want %q", s.Checks, tt.checks)
			}
			if len(s.Notes) == 0 || tt.firstNote != "" && !strings.HasPrefix(s.Notes[0], tt.firstNote) {
				t.Errorf("notes = %q, want the first to start with %q", s.Notes, tt.firstNote)
			}
			// The note about the virtual environment comes last, after the
			// pin notes, and only with a check.
			last := s.Notes[len(s.Notes)-1]
			if hasNote := last == pipVenvNote; hasNote != (len(tt.checks) > 0) {
				t.Errorf("notes = %q, want the check note last only when the step has a check", s.Notes)
			}
			if !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "Change the pin") }) {
				t.Errorf("notes = %q, want the pin note", s.Notes)
			}
		})
	}
}

func TestAPackageWithNoCommandKeepsItsNote(t *testing.T) {
	const repo = "/r/app"
	classic := inventory.DepInfo{DirectKnown: true, Yarn: inventory.YarnClassic}
	berry := inventory.DepInfo{DirectKnown: true, Yarn: inventory.YarnBerry}
	tests := []struct {
		name         string
		fs           []finding.Finding
		want         []string // commands
		note         []string // one note of the step holds all of these
		override     string   // the override holds this
		overrideNone string   // the override does not hold this
		without      []string // the packages with no command
	}{
		// Yarn 1 has no command for an indirect package (ruling R150): the
		// step says to add the resolution and run yarn install.
		{"Yarn 1 refresh", []finding.Finding{
			fnd(dep(repo, "yarn.lock", "x", "1.0.0", classic), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
		}, []string{}, []string{`"resolutions" in package.json`, "yarn install"}, `"x": "1.0.5"`, "", []string{"x"}},
		{"a name that is not safe in a shell", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "safe", "1.0.0", indirect), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
			fnd(dep(repo, "package-lock.json", "bad'name", "1.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("1.0.5")),
		}, []string{"npm update 'safe'"}, []string{"bad'name: " + finding.UnsafeNote}, `"safe@>=1.0.0 <1.0.5": "1.0.5"`, "bad'name", []string{"bad'name"}},
		// In a Yarn step that mixes both, only the package with no command
		// gets "run yarn install", as depFix gives it.
		{"a Yarn step with and without a command", []finding.Finding{
			fnd(dep(repo, "yarn.lock", "x", "1.0.0", berry), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
			fnd(dep(repo, "yarn.lock", "bad'name", "1.0.0", berry), "CVE-2", feed.SeverityHigh, bump("1.0.5")),
		}, []string{"yarn up -R 'x'"}, []string{"bad'name: ", "run yarn install"}, `"x": "1.0.5"`, "bad'name", []string{"bad'name"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], StepRefresh)
			if !slices.Equal(s.Commands, tt.want) {
				t.Errorf("commands = %q, want %q", s.Commands, tt.want)
			}
			if !slices.ContainsFunc(s.Notes, func(n string) bool {
				return !slices.ContainsFunc(tt.note, func(w string) bool { return !strings.Contains(n, w) })
			}) {
				t.Errorf("notes = %q, want one with %q", s.Notes, tt.note)
			}
			if !strings.Contains(s.Override, tt.override) || tt.overrideNone != "" && strings.Contains(s.Override, tt.overrideNone) {
				t.Errorf("override = %q, want %q in it and not %q", s.Override, tt.override, tt.overrideNone)
			}
			// The flag is on each package, and the step counts them (agent
			// dry run, T4), so an agent sees which packages need the note.
			var without []string
			for _, p := range s.Packages {
				if p.NoCommand {
					without = append(without, p.Name)
				}
			}
			if !slices.Equal(without, tt.without) || s.PackagesWithoutCommand != len(tt.without) {
				t.Errorf("packages with no command %q, count %d; want %q", without, s.PackagesWithoutCommand, tt.without)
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
		parent   string // the stays-old note names this, when the lock file gives a chain
		override string
	}{
		// npm and pnpm take a version range in the key, so each row moves
		// only the old copies of its line (agent dry run, I2).
		{"npm names the one parent", two("package-lock.json", via("parent", "mid", "x"), via("parent", "y")), "parent", "(parent)",
			"\"overrides\": {\n  \"x@>=1.0.0 <1.0.5\": \"1.0.5\",\n  \"y@>=2.0.0 <2.0.1\": \"2.0.1\"\n}"},
		{"npm with two parents points to each package", two("package-lock.json", via("p1", "x"), via("p2", "y")), "p1", "(shown on each package)",
			"\"overrides\": {\n  \"x@>=1.0.0 <1.0.5\": \"1.0.5\",\n  \"y@>=2.0.0 <2.0.1\": \"2.0.1\"\n}"},
		{"pnpm", two("pnpm-lock.yaml", pnpmWorkspace, pnpmWorkspace), "", "",
			"overrides:\n  \"x@>=1.0.0 <1.0.5\": \"1.0.5\"\n  \"y@>=2.0.0 <2.0.1\": \"2.0.1\""},
		{"yarn 2 and later", two("yarn.lock", berry, berry), "", "",
			"\"resolutions\": {\n  \"x\": \"1.0.5\",\n  \"y\": \"2.0.1\"\n}"},
		{"uv", two("uv.lock", indirect, indirect), "", "",
			"[tool.uv]\noverride-dependencies = [\n  \"x==1.0.5\",\n  \"y==2.0.1\",\n]"},
		// poetry has no override, so the step names only the parent.
		{"poetry", two("poetry.lock", indirect, indirect), "", "", ""},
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
			if tt.parent != "" && !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, tt.parent) }) {
				t.Errorf("notes = %q, want the stays-old step with %q", s.Notes, tt.parent)
			}
		})
	}
}

// TestTheOverrideMovesOnlyTheOldCopies checks agent dry run I2: an npm or
// pnpm override row keys the old versions of one line, so a copy of the
// package in another line does not move. Yarn resolutions take no range, so
// Yarn keeps one row per name and leaves out a name with two fixes.
func TestTheOverrideMovesOnlyTheOldCopies(t *testing.T) {
	const repo = "/r/app"
	berry := inventory.DepInfo{DirectKnown: true, Yarn: inventory.YarnBerry}
	copies := func(lock string, d inventory.DepInfo, rows ...[3]string) []finding.Finding {
		var fs []finding.Finding
		for i, r := range rows {
			fs = append(fs, fnd(dep(repo, lock, r[0], r[1], d), "CVE-"+strconv.Itoa(i), feed.SeverityHigh, bump(r[2])))
		}
		return fs
	}
	tests := []struct {
		name string
		fs   []finding.Finding
		want string
	}{
		{"npm with two copies in two lines", copies("package-lock.json", indirect,
			[3]string{"x", "1.0.0", "1.0.5"}, [3]string{"x", "2.0.0", "2.0.3"}),
			"\"overrides\": {\n  \"x@>=1.0.0 <1.0.5\": \"1.0.5\",\n  \"x@>=2.0.0 <2.0.3\": \"2.0.3\"\n}"},
		// Two rows of one line would overlap, and npm would apply only one of
		// them, so one row moves both copies to the higher fix.
		{"npm with two copies in one line", copies("package-lock.json", indirect,
			[3]string{"x", "1.0.3", "1.0.7"}, [3]string{"x", "1.0.0", "1.0.5"}),
			"\"overrides\": {\n  \"x@>=1.0.0 <1.0.7\": \"1.0.7\"\n}"},
		{"pnpm with two copies in two lines", copies("pnpm-lock.yaml", pnpmWorkspace,
			[3]string{"x", "1.0.0", "1.0.5"}, [3]string{"x", "2.0.0", "2.0.3"}),
			"overrides:\n  \"x@>=1.0.0 <1.0.5\": \"1.0.5\"\n  \"x@>=2.0.0 <2.0.3\": \"2.0.3\""},
		{"an installed version that is not safe in the file is left out", copies("package-lock.json", indirect,
			[3]string{"x", "1.0.0\"", "1.0.5"}, [3]string{"y", "2.0.0", "2.0.3"}),
			"\"overrides\": {\n  \"y@>=2.0.0 <2.0.3\": \"2.0.3\"\n}"},
		{"yarn leaves out a name with two fixes", copies("yarn.lock", berry,
			[3]string{"x", "1.0.0", "1.0.5"}, [3]string{"x", "2.0.0", "2.0.3"}, [3]string{"y", "2.0.0", "2.0.3"}),
			"\"resolutions\": {\n  \"y\": \"2.0.3\"\n}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if s := stepOf(t, planOf(t, tt.fs...)[0], StepRefresh); s.Override != tt.want {
				t.Errorf("override = %q, want %q", s.Override, tt.want)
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

// TestAGroupMakesOneThingWithAFolderForEachLockFile checks agent dry run I4
// and I5: the lock files of a linked worktree are folders of the plan of the
// main repo, and a project in the home folder kept in Git is a thing of its
// own, named by its folder. A flaw that is in two folders counts once.
func TestAGroupMakesOneThingWithAFolderForEachLockFile(t *testing.T) {
	const repo = "/r/app"
	lodash := func(repo, lock, group string) finding.Finding {
		c := dep(repo, lock, "lodash", "4.17.20", direct)
		c.Location.Group = group
		return fnd(c, "CVE-1", feed.SeverityHigh, bump("4.17.21"))
	}
	tests := []struct {
		name      string
		fs        []finding.Finding
		id, label string
		relative  []string // the Relative of each folder, sorted
	}{
		{"a worktree inside and a worktree outside the main folder", []finding.Finding{
			lodash(repo, "package-lock.json", ""),
			lodash(repo+"/.claude/worktrees/x", "package-lock.json", repo),
			lodash("/r/wt", "sub/package-lock.json", repo),
			// The worktree inside the main folder needs the same steps as the main
			// folder, so it folds into it (P9); the other is in another place.
		}, "repo|" + repo, "app", []string{"", "/r/wt/sub"}},
		{"a project in the home folder kept in Git", []finding.Finding{
			lodash("/Users/me", "dev/proj/package-lock.json", "/Users/me/dev/proj"),
			lodash("/Users/me", "dev/proj/web/package-lock.json", "/Users/me/dev/proj"),
		}, "repo|/Users/me/dev/proj", "proj", []string{"", "web"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			th := got[0]
			var rel []string
			for _, f := range th.Plan {
				rel = append(rel, f.Relative)
			}
			slices.Sort(rel)
			if th.ID != tt.id || th.Name != tt.label || !slices.Equal(rel, tt.relative) {
				t.Errorf("thing %q named %q with folders %q; want %q, %q, %q", th.ID, th.Name, rel, tt.id, tt.label, tt.relative)
			}
			if th.Flaws != 1 || th.Counts.High != 1 || len(th.FlawList) != 1 || len(th.FindingKeys) != len(tt.fs) {
				t.Errorf("flaws %d, high %d, flaw list %d, keys %d; want the one flaw once and every finding key",
					th.Flaws, th.Counts.High, len(th.FlawList), len(th.FindingKeys))
			}
		})
	}
}

// TestADirectWorkspacePackageNamesTheLineOfItsImporter checks agent dry run
// I1 in the plan: in a pnpm workspace the root package.json may not list a
// direct package of a member, so the line comes from the importer manifest
// that the lock file scan stored (ruling R435).
func TestADirectWorkspacePackageNamesTheLineOfItsImporter(t *testing.T) {
	repo := t.TempDir()
	files := map[string]string{
		"package.json":              `{"name": "mono", "dependencies": {"root-only": "1"}}`,
		"packages/web/package.json": "{\n  \"name\": \"web\",\n  \"dependencies\": {\n    \"uuid\": \"^9.0.0\"\n  }\n}\n",
	}
	for name, body := range files {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	member := inventory.DepInfo{Direct: true, DirectKnown: true, Workspace: true, Manifest: "packages/web/package.json"}
	root := inventory.DepInfo{Direct: true, DirectKnown: true, Workspace: true, Manifest: "package.json"}
	outside := inventory.DepInfo{Direct: true, DirectKnown: true, Workspace: true, Manifest: "../package.json"}
	tests := []struct {
		name     string
		d        inventory.DepInfo
		pkg      string
		manifest string // relative to the repo, "" for none
		line     int
	}{
		{"a package of a member", member, "uuid", "packages/web/package.json", 4},
		{"a package of the root importer", root, "root-only", "package.json", 1},
		// The lock file scan never stores such a path; a stored row that has
		// one is read from the lock folder, as before the importers.
		{"a manifest outside the lock folder", outside, "root-only", "package.json", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := planOf(t, fnd(dep(repo, "pnpm-lock.yaml", tt.pkg, "1.0.0", tt.d), "CVE-1", feed.SeverityHigh, bump("1.0.1")))
			p := stepOf(t, plan[0], StepUpdate).Packages[0]
			if p.Manifest != filepath.Join(repo, filepath.FromSlash(tt.manifest)) || p.Line != tt.line {
				t.Errorf("manifest %q line %d, want %s line %d", p.Manifest, p.Line, tt.manifest, tt.line)
			}
		})
	}
}

// worktreeCopy is f found in the linked worktree tree of the repo main.
func worktreeCopy(f finding.Finding, main, tree string) finding.Finding {
	c := f.Component
	d := *c.Dep
	c.Dep = &d
	c.Location = inventory.Location{Path: filepath.Join(tree, d.LockFile), Repo: tree, Group: main}
	f.Component = c
	f.Key = finding.Key(c, finding.KindVuln, f.VulnID)
	return f
}

// TestTheEffortOfARepoFollowsItsPlan checks the effort of a repo: "One
// command" only when the whole plan is one command (ruling R716, which
// changes the rule of the repo fix plan design, section 3). An agent that
// read "One command" ran the first command only, and the urgent flaw was in
// the second step (dry run 4, P1).
func TestTheEffortOfARepoFollowsItsPlan(t *testing.T) {
	const repo = "/r/app"
	update := fnd(dep(repo, "package-lock.json", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1"))
	refresh := fnd(dep(repo, "package-lock.json", "b", "1.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("1.0.1"))
	tests := []struct {
		name string
		fs   []finding.Finding
		want string
	}{
		{"one update with one command", []finding.Finding{update}, EffortOneCommand},
		{"an update and a refresh, each with a command", []finding.Finding{update, refresh}, EffortUpdate},
		{"one command in each of two folders", []finding.Finding{update,
			fnd(dep(repo, "web/package-lock.json", "c", "1.0.0", direct), "CVE-9", feed.SeverityHigh, bump("1.0.1"))}, EffortUpdate},
		// A linked worktree that needs the same steps folds into the main
		// folder (R611), and the person runs the command in each copy.
		{"one command in a folder and a worktree that folds into it", []finding.Finding{update, worktreeCopy(update, repo, "/r/wt")}, EffortUpdate},
		{"a new major", []finding.Finding{update, fnd(dep(repo, "package-lock.json", "c", "1.0.0", direct), "CVE-3", feed.SeverityMedium, majorBump("2.0.0"))}, EffortCodeChange},
		{"a refresh with no command", []finding.Finding{update,
			fnd(dep(repo, "yarn.lock", "d", "1.0.0", inventory.DepInfo{DirectKnown: true, Yarn: inventory.YarnClassic}), "CVE-4", feed.SeverityMedium, bump("1.0.1"))}, EffortCodeChange},
		// The plan decides before the main action: the most urgent package
		// has no fix, but the person can still update the others now.
		{"a most urgent package with no fix", []finding.Finding{update,
			fnd(dep(repo, "package-lock.json", "e", "1.0.0", direct), "CVE-5", feed.SeverityCritical, noFix)}, EffortCodeChange},
		// A pip step has no command: the fix is the pin in the file.
		{"a pip update", []finding.Finding{
			fnd(dep(repo, "requirements.txt", "f", "1.0.0", direct), "CVE-6", feed.SeverityHigh, bump("1.0.1"))}, EffortCodeChange},
		// With only flaws whose fix Flare cannot tell, the person can only
		// read the advisories, as for any other thing (ruling R464).
		{"only flaws with an unknown fix", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "g", "1.0.0", direct), "CVE-7", feed.SeverityHigh, action(finding.ActionCheckAdvisory)),
			fnd(dep(repo, "package-lock.json", "h", "1.0.0", direct), "CVE-8", feed.SeverityHigh, action(finding.ActionCheckAdvisory))}, EffortCheckAdvisory},
		{"a flaw with an unknown fix and an update", []finding.Finding{update,
			fnd(dep(repo, "package-lock.json", "g", "1.0.0", direct), "CVE-7", feed.SeverityCritical, action(finding.ActionCheckAdvisory))}, EffortCodeChange},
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

func TestNotesThatDifferOnlyInTheNameAreJoined(t *testing.T) {
	const repo = "/r/app"
	unknown := inventory.DepInfo{}
	pkgs := func(lock string, d inventory.DepInfo, names ...string) []finding.Finding {
		var fs []finding.Finding
		for i, n := range names {
			fs = append(fs, fnd(dep(repo, lock, n, "1.0.0", d), "CVE-"+n, feed.SeverityHigh, bump("1.0."+strconv.Itoa(i+1))))
		}
		return fs
	}
	tests := []struct {
		name  string
		fs    []finding.Finding
		kind  string
		lead  string // the joined note starts with this
		notes int    // the number of notes of the step
	}{
		// Each package of unknown directness has its own command for the case
		// that package.json lists it; the joined note keeps the form of that
		// command with <name> and <version>. An npm step also has the note
		// that npm takes the newest version in a range (R722).
		{"three packages of unknown directness", pkgs("package-lock.json", unknown, "a", "b", "c"), StepRefresh, "a, b and c: ", 3},
		{"seven packages of unknown directness", pkgs("package-lock.json", unknown, "a", "b", "c", "d", "e", "f", "g"), StepRefresh, "a, b, c, d, e and 2 more: ", 3},
		{"one package keeps its own note", pkgs("package-lock.json", unknown, "a"), StepRefresh, "Flare cannot tell whether package.json lists a.", 3},
		// The pin notes join, and the note that names no package stays once.
		{"the pins of two requirements", pkgs("requirements.txt", direct, "a", "b"), StepUpdate, "a and b: ", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], tt.kind)
			if len(s.Notes) != tt.notes || !strings.HasPrefix(s.Notes[0], tt.lead) {
				t.Errorf("notes = %q, want %d notes, the first starting with %q", s.Notes, tt.notes, tt.lead)
			}
			if strings.HasSuffix(tt.lead, ": ") && !strings.Contains(s.Notes[0], "<name>") {
				t.Errorf("joined note %q has no <name> in place of the names", s.Notes[0])
			}
			// A note that names no package (the note of the pip check, the
			// stays-old step) does not get the names in front.
			for _, n := range s.Notes[1:] {
				if strings.HasPrefix(n, tt.lead) {
					t.Errorf("note %q has the names in front, want only the joined note", n)
				}
			}
		})
	}
}

// TestTheClosingLineNamesEveryFileToCommit checks the last line of a folder:
// it names each file that the steps change, once. A step that writes the
// manifest (an npm update, major or remove; pipenv install) adds the
// manifest to the lock file.
func TestTheClosingLineNamesEveryFileToCommit(t *testing.T) {
	const repo = "/r/app"
	tests := []struct {
		name string
		fs   []finding.Finding
		want string
	}{
		{"an npm update changes package.json", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
		}, "Then run your tests, commit package.json and package-lock.json, and press Scan now."},
		{"an npm refresh changes only the lock file", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "b", "1.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("1.0.1")),
		}, "Then run your tests, commit package-lock.json, and press Scan now."},
		{"a Yarn remove step changes package.json", []finding.Finding{
			fnd(dep(repo, "yarn.lock", "c", "1.0.0", direct), "CVE-3", feed.SeverityHigh, noFix),
		}, "Then run your tests, commit package.json and yarn.lock, and press Scan now."},
		{"pipenv install changes the Pipfile", []finding.Finding{
			fnd(dep(repo, "Pipfile.lock", "d", "1.0.0", direct), "CVE-4", feed.SeverityHigh, bump("1.0.1")),
		}, "Then run your tests, commit Pipfile and Pipfile.lock, and press Scan now."},
		{"a uv update changes only the lock file", []finding.Finding{
			fnd(dep(repo, "uv.lock", "e", "1.0.0", direct), "CVE-5", feed.SeverityHigh, bump("1.0.1")),
		}, "Then run your tests, commit uv.lock, and press Scan now."},
		{"go names go.mod and go.sum", []finding.Finding{
			fnd(dep(repo, "go.mod", "golang.org/x/net", "0.30.0", direct), "GO-1", feed.SeverityHigh, bump("0.38.0")),
		}, "Then run your tests, commit go.mod and go.sum, and press Scan now."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := planOf(t, tt.fs...)
			if len(plan) != 1 {
				t.Fatalf("plan has %d folders, want 1: %+v", len(plan), plan)
			}
			if plan[0].Closing != tt.want {
				t.Errorf("closing = %q\nwant %q", plan[0].Closing, tt.want)
			}
		})
	}
}

// TestTheV0NoteOfSeveralModulesIsOneNote checks that the v0 note joins by
// package name like the other notes, with one colon after the names.
func TestTheV0NoteOfSeveralModulesIsOneNote(t *testing.T) {
	const repo = "/r/app"
	var fs []finding.Finding
	for _, n := range []string{"example.com/a", "example.com/b", "example.com/c"} {
		fs = append(fs, fnd(dep(repo, "go.mod", n, "0.14.0", inventory.DepInfo{DirectKnown: true, Direct: true}), "CVE-"+n, feed.SeverityHigh, bump("0.41.0")))
	}
	s := stepOf(t, planOf(t, fs...)[0], StepUpdate)
	want := "example.com/a, example.com/b and example.com/c: " + finding.V0Note("<name>")
	// The notes of the go get step follow it, once for the step; a command
	// of several modules also has the note about a newer version (R642).
	wantNotes := []string{want, finding.GoLineNote, finding.GoGetNamesNote}
	if !slices.Equal(s.Notes, wantNotes) {
		t.Errorf("notes = %q, want %q", s.Notes, wantNotes)
	}
}

// TestTheRemoveStepRotatesSecretsOnlyForInstalledPackages checks ruling R177
// in the plan: the rotate note comes only when a malicious package of the
// step is installed or not known, and a package that npm has no copy of gets
// its own note.
func TestTheRemoveStepRotatesSecretsOnlyForInstalledPackages(t *testing.T) {
	const repo = "/r/app"
	yes, no := true, false
	// gone gives the package name the lock key that a top-level copy has.
	gone := func(name string, d inventory.DepInfo, installed *bool) inventory.DepInfo {
		d.Installed, d.LockKeys = installed, []string{"node_modules/" + name}
		return d
	}
	tests := []struct {
		name       string
		fs         []finding.Finding
		wantRotate bool
		want       []string // each must be a note
	}{
		{"one installed", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "evil", "1.0.0", gone("evil", direct, &yes)), "MAL-1", feed.SeverityLow, malicious),
		}, true, nil},
		{"state not known", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "evil", "1.0.0", direct), "MAL-1", feed.SeverityLow, malicious),
		}, true, nil},
		{"none installed", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "evil", "1.0.0", gone("evil", direct, &no)), "MAL-1", feed.SeverityLow, malicious),
		}, false, []string{"evil is not installed in this folder: node_modules/evil does not exist."}},
		{"one installed and one not", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "evil", "1.0.0", gone("evil", direct, &yes)), "MAL-1", feed.SeverityLow, malicious),
			fnd(dep(repo, "package-lock.json", "worse", "1.0.0", gone("worse", direct, &no)), "MAL-2", feed.SeverityLow, malicious),
		}, true, []string{"worse is not installed in this folder: node_modules/worse does not exist."}},
		{"a pnpm package is never judged by the folder", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "evil", "1.0.0", gone("evil", direct, &no)), "MAL-1", feed.SeverityLow, malicious),
		}, true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], StepRemove)
			if got := slices.Contains(s.Notes, finding.RotateNote); got != tt.wantRotate {
				t.Errorf("rotate note present = %v, want %v: %q", got, tt.wantRotate, s.Notes)
			}
			for _, w := range tt.want {
				if !slices.Contains(s.Notes, w) {
					t.Errorf("notes = %q, want the note %q", s.Notes, w)
				}
			}
		})
	}
}

// TestTheRemoveStepNamesWhatBringsInAPackageWithNoFix checks ruling R178 in
// the plan: an indirect package with no fix gets a note that names what
// brings it in, a direct one keeps the old note, and a package that is only
// indirect leaves the old note out.
func TestTheRemoveStepNamesWhatBringsInAPackageWithNoFix(t *testing.T) {
	const repo = "/r/app"
	fs := []finding.Finding{
		fnd(dep(repo, "package-lock.json", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, noFix),
		fnd(dep(repo, "package-lock.json", "b", "1.0.0", via("parent", "b")), "CVE-2", feed.SeverityHigh, noFix),
	}
	s := stepOf(t, planOf(t, fs...)[0], StepRemove)
	for _, w := range []string{
		"For a package with no fix: remove it or limit its use.",
		"b has no fix, and parent brings it in: update or replace parent, or limit its use.",
	} {
		if !slices.Contains(s.Notes, w) {
			t.Errorf("notes = %q, want the note %q", s.Notes, w)
		}
	}
	// With only an indirect package, the direct note must not stay.
	s = stepOf(t, planOf(t, fs[1])[0], StepRemove)
	if slices.Contains(s.Notes, "For a package with no fix: remove it or limit its use.") {
		t.Errorf("notes = %q, want no note that says to remove an indirect package", s.Notes)
	}
}

// TestAPackageHeldByItsParentKeepsItsNoteAndItsOverride checks ruling R179 in
// the plan: npm update cannot move a package that its parent holds at an old
// version, so the refresh step has a command only for the free package, the
// note of the held package stays, and both are in the override snippet. A
// step with a package that has no command is not "One command".
func TestAPackageHeldByItsParentKeepsItsNoteAndItsOverride(t *testing.T) {
	const repo = "/r/app"
	held := via("mkdirp", "minimist")
	held.Requirers = []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: "0.0.8"}}
	fs := []finding.Finding{
		fnd(dep(repo, "package-lock.json", "free", "1.0.0", via("parent", "free")), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
		fnd(dep(repo, "package-lock.json", "minimist", "0.0.8", held), "CVE-2", feed.SeverityHigh, bump("1.2.6")),
	}
	got := Build(fs)
	if len(got) != 1 || got[0].Effort.Code == EffortOneCommand {
		t.Fatalf("things %+v, want one repo thing that is not one command", got)
	}
	s := stepOf(t, got[0].Plan[0], StepRefresh)
	// The refresh of the holder, mkdirp, runs first (R646).
	if want := []string{"npm update 'free' 'mkdirp'"}; !slices.Equal(s.Commands, want) {
		t.Errorf("commands = %q, want %q", s.Commands, want)
	}
	if !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "mkdirp") && strings.Contains(n, "minimist") }) {
		t.Errorf("notes = %q, want the note of minimist about mkdirp", s.Notes)
	}
	for _, n := range s.Notes {
		if strings.Contains(n, "(shown on each package)") || strings.Contains(n, "(mkdirp)") {
			t.Errorf("note %q names the parent of the held package as a command target", n)
		}
	}
	for _, w := range []string{`"free@>=1.0.0 <1.0.5": "1.0.5"`, `"minimist@>=0.0.8 <1.2.6": "1.2.6"`} {
		if !strings.Contains(s.Override, w) {
			t.Errorf("override = %q, want %s in it", s.Override, w)
		}
	}
}

// TestAHeldPackageWhoseParentAnEarlierStepUpdatesIsRefreshedAfterIt checks
// agent dry run T5: when the update step of a folder moves the one parent
// that holds a package at an old version, the refresh step runs the
// refresh of that package after it and says so, and the override is only
// for a lock file that still has the old version. Without that update, or
// with a second holder, the package keeps the note of ruling R179.
func TestAHeldPackageWhoseParentAnEarlierStepUpdatesIsRefreshedAfterIt(t *testing.T) {
	const repo = "/r/app"
	mocker := func(requirers ...inventory.Requirer) finding.Finding {
		d := via("vitest", "@vitest/mocker")
		d.Requirers = requirers
		return fnd(dep(repo, "package-lock.json", "@vitest/mocker", "4.0.9", d), "CVE-2", feed.SeverityHigh, bump("4.0.10"))
	}
	vitest := inventory.Requirer{Name: "vitest", Version: "4.0.9", Range: "4.0.9"}
	update := fnd(dep(repo, "package-lock.json", "vitest", "4.0.9", direct), "CVE-1", feed.SeverityHigh, bump("4.1.11"))
	tests := []struct {
		name  string
		fs    []finding.Finding
		freed bool // the refresh step runs npm update for the held package
	}{
		{"the parent is updated in the step before", []finding.Finding{update, mocker(vitest)}, true},
		{"the parent is not in the plan", []finding.Finding{mocker(vitest)}, false},
		{"a second package holds it too", []finding.Finding{update,
			mocker(vitest, inventory.Requirer{Name: "widget", Version: "1.0.0", Range: "4.0.9"})}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], StepRefresh)
			ran := slices.Contains(s.Commands, "npm update '@vitest/mocker'")
			if ran != tt.freed || s.Packages[0].NoCommand == tt.freed {
				t.Errorf("commands %q, no command %v; want the refresh of the held package: %v", s.Commands, s.Packages[0].NoCommand, tt.freed)
			}
			// The note of a freed package names the version that the
			// earlier step moves the parent to; the note of a held one
			// cannot name it.
			if !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "@vitest/mocker") }) {
				t.Errorf("notes = %q, want a note of @vitest/mocker", s.Notes)
			}
			if named := slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "4.1.11") }); named != tt.freed {
				t.Errorf("notes = %q, want the new version of the parent named: %v", s.Notes, tt.freed)
			}
			if !strings.Contains(s.Override, `"@vitest/mocker@>=4.0.9 <4.0.10": "4.0.10"`) {
				t.Errorf("override = %q, want the row of @vitest/mocker", s.Override)
			}
		})
	}
}

// TestAPackageWithTwoLastAffectedBoundsGetsTheStepOfTheHigherBound checks
// ruling R489 in the plan: the step of a package comes from one finding, and
// the finding has no fix version to rank by, so the first finding would set
// the bound. A person who looks for a release above the lower bound could
// still have the flaw of the higher one.
func TestAPackageWithTwoLastAffectedBoundsGetsTheStepOfTheHigherBound(t *testing.T) {
	const repo = "/r/app"
	lastAffected := func(bound string) func(*finding.Finding) {
		return func(f *finding.Finding) {
			f.Fix = match.Fix{Unknown: true, LastAffected: bound}
			f.Action = finding.Action{Type: finding.ActionCheckAdvisory, Title: "No upgrade target in the data", Steps: []string{"Versions up to " + bound + " have this flaw."}}
		}
	}
	// The lower bound is the more urgent finding, so it comes first.
	folder := planOf(t,
		fnd(dep(repo, "package-lock.json", "dompurify", "3.3.1", direct), "CVE-A", feed.SeverityCritical, lastAffected("3.3.1")),
		fnd(dep(repo, "package-lock.json", "dompurify", "3.3.1", direct), "CVE-B", feed.SeverityHigh, lastAffected("3.4.6")),
	)[0]
	s := stepOf(t, folder, StepOther)
	if notes := strings.Join(s.Notes, "\n"); !strings.Contains(notes, "3.4.6") {
		t.Errorf("notes = %q, want the higher bound 3.4.6", s.Notes)
	}
	if len(s.Packages) != 1 || !s.Packages[0].FixUnknown || s.Packages[0].LastAffected != "3.4.6" {
		t.Errorf("packages = %+v, want fix_unknown with last_affected 3.4.6", s.Packages)
	}
}

// TestAnAdvisoryPlanStepCarriesPackageContext checks that a check_advisory
// package in a repo plan exposes fix_unknown, last_affected, advisory_url
// (skipping index hosts when an advisory link exists) and via when known,
// so a reader can decide without fetching the finding separately.
func TestAnAdvisoryPlanStepCarriesPackageContext(t *testing.T) {
	const repo = "/r/app"
	const ghsa = "https://github.com/advisories/GHSA-685w-q87j-wqw3"
	c := dep(repo, "package-lock.json", "sub-pkg", "2.8.3", inventory.DepInfo{
		DirectKnown: true,
		Direct:      false,
		Chain:       []string{"go-containerregistry", "sub-pkg"},
	})
	adv := func(f *finding.Finding) {
		f.Fix = match.Fix{Unknown: true, LastAffected: "2.8.3"}
		f.Proof = []string{"https://nvd.nist.gov/vuln/detail/CVE-2026-85747", ghsa}
		f.Action = finding.Action{
			Type:  finding.ActionCheckAdvisory,
			Title: "No upgrade target for sub-pkg in the data: check the advisory",
			Steps: []string{"Versions up to 2.8.3 have this flaw.", "Read the advisory at " + ghsa},
		}
	}
	folder := planOf(t, fnd(c, "CVE-2026-85747", feed.SeverityMedium, adv))[0]
	s := stepOf(t, folder, StepOther)
	if len(s.Packages) != 1 {
		t.Fatalf("packages = %+v, want 1", s.Packages)
	}
	p := s.Packages[0]
	if p.Name != "sub-pkg" || p.From != "2.8.3" || p.To != "" || !p.FixUnknown || p.LastAffected != "2.8.3" || p.AdvisoryURL != ghsa || p.Via != "go-containerregistry" {
		t.Errorf("package = %+v, want advisory context with via and GHSA link", p)
	}
}

// TestAFlawWithAnUnknownFixAndNoBoundKeepsItsCheckAdvisoryStep checks ruling
// R489: a finding whose fix is unknown for another reason has no range that
// says anything about a newer release, so the bound of another finding must
// not replace its step. A person who moved to a release above the bound
// could still have the first flaw.
func TestAFlawWithAnUnknownFixAndNoBoundKeepsItsCheckAdvisoryStep(t *testing.T) {
	const repo = "/r/app"
	noBound := func(f *finding.Finding) {
		f.Fix = match.Fix{Unknown: true}
		f.Action = finding.Action{Type: finding.ActionCheckAdvisory, Title: "Check the advisory", Steps: []string{"Read the advisory of the flaw."}}
	}
	bound := func(f *finding.Finding) {
		f.Fix = match.Fix{Unknown: true, LastAffected: "3.4.6"}
		f.Action = finding.Action{Type: finding.ActionCheckAdvisory, Title: "No upgrade target in the data", Steps: []string{"Versions up to 3.4.6 have this flaw."}}
	}
	folder := planOf(t,
		fnd(dep(repo, "package-lock.json", "dompurify", "3.3.1", direct), "CVE-A", feed.SeverityCritical, noBound),
		fnd(dep(repo, "package-lock.json", "dompurify", "3.3.1", direct), "CVE-B", feed.SeverityHigh, bound),
	)[0]
	s := stepOf(t, folder, StepOther)
	if notes := strings.Join(s.Notes, "\n"); strings.Contains(notes, "3.4.6") {
		t.Errorf("notes = %q, want the step of the flaw with no bound", s.Notes)
	}
}

// TestAGoStepWarnsThatGoGetCanRaiseTheGoLine checks the note of a go get
// step, which only a Go step has (agent dry run 3, P7).
func TestAGoStepWarnsThatGoGetCanRaiseTheGoLine(t *testing.T) {
	const repo = "/r/app"
	goPlan := planOf(t, fnd(dep(repo, "go.mod", "golang.org/x/net", "0.30.0", direct), "GO-1", feed.SeverityHigh, bump("0.38.0")))
	if !slices.Contains(stepOf(t, goPlan[0], StepUpdate).Notes, finding.GoLineNote) {
		t.Errorf("go step notes = %q, want the go line note", stepOf(t, goPlan[0], StepUpdate).Notes)
	}
	npmPlan := planOf(t, fnd(dep(repo, "package-lock.json", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.2.3")))
	if slices.Contains(stepOf(t, npmPlan[0], StepUpdate).Notes, finding.GoLineNote) {
		t.Errorf("npm step has the go line note")
	}
}

// TestAPackageWithFixesInTwoMajorsIsInTwoSteps checks agent dry run 3, P1:
// fast-xml-parser 4.5.3 has a critical flaw that 4.5.5 fixes and a second
// flaw that only 5.7.0 fixes. The update or refresh step must carry 4.5.5
// with its command, and the major step 5.7.0, each with its own findings.
func TestAPackageWithFixesInTwoMajorsIsInTwoSteps(t *testing.T) {
	const repo = "/r/app"
	for _, tt := range []struct {
		name string
		d    inventory.DepInfo
		kind string
	}{
		{"direct package", direct, StepUpdate},
		{"indirect package", indirect, StepRefresh},
	} {
		t.Run(tt.name, func(t *testing.T) {
			folder := planOf(t,
				fnd(dep(repo, "package-lock.json", "fast-xml-parser", "4.5.3", tt.d), "CVE-A", feed.SeverityCritical, bump("4.5.5")),
				fnd(dep(repo, "package-lock.json", "fast-xml-parser", "4.5.3", tt.d), "CVE-B", feed.SeverityHigh, majorBump("5.7.0")),
			)[0]
			in, major := stepOf(t, folder, tt.kind), stepOf(t, folder, StepMajor)
			if len(in.Packages) != 1 || in.Packages[0].To != "4.5.5" || len(in.Commands) == 0 || in.Packages[0].NoCommand {
				t.Errorf("%s step = %+v, want fast-xml-parser to 4.5.5 with a command", tt.kind, in)
			}
			if len(major.Packages) != 1 || major.Packages[0].To != "5.7.0" {
				t.Errorf("major step packages = %+v, want fast-xml-parser to 5.7.0", major.Packages)
			}
			if in.Packages[0].Tier != finding.Notify || major.Packages[0].Tier != finding.List {
				t.Errorf("tiers = %q and %q, want each step to have the tier of its own findings", in.Packages[0].Tier, major.Packages[0].Tier)
			}
		})
	}
}

// TestThePnpmOverrideGoesInTheFileTheProjectHas checks agent dry run 3, P4:
// a pnpm project with a workspace has pnpm-workspace.yaml, and one with no
// workspace file takes the override in package.json.
func TestThePnpmOverrideGoesInTheFileTheProjectHas(t *testing.T) {
	const repo = "/r/app"
	for _, tt := range []struct {
		name      string
		workspace bool
		override  string
		file      string
	}{
		{"a workspace", true, "overrides:\n  \"x@>=1.0.0 <1.0.5\": \"1.0.5\"", "pnpm-workspace.yaml"},
		{"no workspace file", false, "\"pnpm\": {\n  \"overrides\": {\n    \"x@>=1.0.0 <1.0.5\": \"1.0.5\"\n  }\n}", "package.json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := indirect
			d.Workspace = tt.workspace
			s := stepOf(t, planOf(t, fnd(dep(repo, "pnpm-lock.yaml", "x", "1.0.0", d), "CVE-1", feed.SeverityHigh, bump("1.0.5")))[0], StepRefresh)
			if s.Override != tt.override {
				t.Errorf("override = %q, want %q", s.Override, tt.override)
			}
			if !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, tt.file) }) {
				t.Errorf("notes = %q, want one that names %s", s.Notes, tt.file)
			}
		})
	}
}

// plain is the one plain-name entry of an overrides map.
func plain(value string) []inventory.Override { return []inventory.Override{{Value: value}} }

// TestAPnpmOverrideThatKeepsOutTheFixGivesNoCommand checks harness dry run 2,
// P2: pnpm records the overrides of the project in its lock file, and a
// command that resolves the package cannot go past one that keeps out the
// fix (it left two copies in the lock file). Such a package has no command in
// any step, and its note says to change the override first; with no such
// override, or one that reaches the fix, the command stays. The package is not
// in the override snippet, because its override exists already.
func TestAPnpmOverrideThatKeepsOutTheFixGivesNoCommand(t *testing.T) {
	const repo = "/r/app"
	withOverride := func(d inventory.DepInfo, value string) inventory.DepInfo {
		d.Workspace, d.Overrides = true, plain(value)
		return d
	}
	t.Run("a major step has no command and a note that names the override", func(t *testing.T) {
		s := stepOf(t, planOf(t, fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.3.0", withOverride(direct, "^1.0.0")), "CVE-1", feed.SeverityCritical, majorBump("2.0.0")))[0], StepMajor)
		if len(s.Commands) != 0 || !s.Packages[0].NoCommand || s.PackagesWithoutCommand != 1 {
			t.Errorf("commands %q, packages %+v, want no command", s.Commands, s.Packages)
		}
		if !slices.ContainsFunc(s.Notes, func(n string) bool {
			return strings.Contains(n, "left-pad to ^1.0.0, which keeps out 2.0.0") && strings.Contains(n, "pnpm-workspace.yaml") &&
				strings.Contains(n, "then run pnpm update -r 'left-pad@2.0.0'")
		}) {
			t.Errorf("notes = %q, want the override note with the command for after the change", s.Notes)
		}
	})
	t.Run("an update step has no command", func(t *testing.T) {
		s := stepOf(t, planOf(t, fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.3.0", withOverride(direct, "1.3.0")), "CVE-1", feed.SeverityHigh, bump("1.3.5")))[0], StepUpdate)
		if len(s.Commands) != 0 || !s.Packages[0].NoCommand {
			t.Errorf("commands %q, packages %+v, want no command", s.Commands, s.Packages)
		}
	})
	t.Run("a refresh step has no command, no stays-old step and no second override row", func(t *testing.T) {
		s := stepOf(t, planOf(t, fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.3.0", withOverride(via("top", "left-pad"), "1.3.0")), "CVE-1", feed.SeverityHigh, bump("1.3.5")))[0], StepRefresh)
		if len(s.Commands) != 0 || !s.Packages[0].NoCommand {
			t.Errorf("commands %q, packages %+v, want no command", s.Commands, s.Packages)
		}
		if s.Override != "" || slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "still has an older version") }) {
			t.Errorf("override %q, notes %q, want neither a snippet nor a stays-old note", s.Override, s.Notes)
		}
	})
	t.Run("an override that reaches the fix keeps the command", func(t *testing.T) {
		s := stepOf(t, planOf(t, fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.3.0", withOverride(direct, ">=2.0.0")), "CVE-1", feed.SeverityCritical, majorBump("2.0.0")))[0], StepMajor)
		if want := []string{"pnpm update -r 'left-pad@2.0.0'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("only the package that the override keeps out loses its command", func(t *testing.T) {
		s := stepOf(t, planOf(t,
			fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.3.0", withOverride(direct, "^1.0.0")), "CVE-1", feed.SeverityCritical, majorBump("2.0.0")),
			fnd(dep(repo, "pnpm-lock.yaml", "right-pad", "1.0.0", withOverride(direct, "")), "CVE-2", feed.SeverityCritical, majorBump("2.0.0")),
		)[0], StepMajor)
		if want := []string{"pnpm update -r 'right-pad@2.0.0'"}; !slices.Equal(s.Commands, want) || s.PackagesWithoutCommand != 1 {
			t.Errorf("commands = %q, without command %d, want the one command of right-pad", s.Commands, s.PackagesWithoutCommand)
		}
	})
}

// TestAHeldPackageThatAnOverrideKeepsOutIsNotRefreshedAfterItsParent checks
// the override on the path of a package that a parent holds: with the parent
// in the update step of the folder, a package that the overrides of the lock
// file keep out gets the override note and no refresh command, and no second
// override row next to its existing key.
func TestAHeldPackageThatAnOverrideKeepsOutIsNotRefreshedAfterItsParent(t *testing.T) {
	const repo = "/r/app"
	d := via("top", "left-pad")
	d.Workspace, d.Overrides = true, plain("1.3.0")
	d.Requirers = []inventory.Requirer{{Name: "top", Version: "1.0.0", Range: "1.3.0"}}
	held := fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.3.0", d), "CVE-2", feed.SeverityHigh, bump("1.3.5"))
	top := fnd(dep(repo, "pnpm-lock.yaml", "top", "1.0.0", pnpmWorkspaceDirect), "CVE-1", feed.SeverityHigh, bump("1.1.0"))
	folder := planOf(t, top, held)[0]
	for _, st := range folder.Steps {
		if slices.ContainsFunc(st.Commands, func(c string) bool { return strings.Contains(c, "left-pad") }) {
			t.Errorf("step %s commands = %q, want no command for left-pad", st.Kind, st.Commands)
		}
		if strings.Contains(st.Override, "left-pad") {
			t.Errorf("step %s override = %q, want no second row next to the existing key", st.Kind, st.Override)
		}
	}
	s := stepOf(t, folder, StepRefresh)
	if !slices.ContainsFunc(s.Notes, func(n string) bool {
		return strings.Contains(n, "left-pad to 1.3.0, which keeps out 1.3.5") && strings.Contains(n, "then run pnpm update -r 'left-pad'")
	}) {
		t.Errorf("notes = %q, want the override note", s.Notes)
	}
}

// TestTwoPackagesThatAnOverrideKeepsOutKeepOneNoteEach checks that a note with
// a command is never joined with the note of another package: a joined note
// would show the command with a placeholder for the name and the version.
func TestTwoPackagesThatAnOverrideKeepsOutKeepOneNoteEach(t *testing.T) {
	const repo = "/r/app"
	mk := func(name string) finding.Finding {
		d := pnpmWorkspaceDirect
		d.Overrides = plain("^1.0.0")
		return fnd(dep(repo, "pnpm-lock.yaml", name, "1.0.0", d), "CVE-"+name, feed.SeverityCritical, majorBump("2.0.0"))
	}
	s := stepOf(t, planOf(t, mk("left-pad"), mk("right-pad"))[0], StepMajor)
	for _, name := range []string{"left-pad", "right-pad"} {
		want := "then run pnpm update -r '" + name + "@2.0.0'."
		if !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, name+" to ^1.0.0") && strings.HasSuffix(n, want) }) {
			t.Errorf("notes = %q, want a note of %s that ends with the command", s.Notes, name)
		}
	}
	if slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "<name>") || strings.Contains(n, "<version>") }) {
		t.Errorf("notes = %q, want no placeholder", s.Notes)
	}
	if len(s.NotePackages) != len(s.Notes) {
		t.Errorf("note_packages = %q for notes %q, want one owner list for each note", s.NotePackages, s.Notes)
	}
}

// TestAMajorStepGivesOneCommandForEachTier checks harness dry run 2, P14: a
// major step whose packages have different tiers gives a command for each
// tier, the most urgent first, so that the urgent move runs alone; with one
// tier there is one command, as before.
func TestAMajorStepGivesOneCommandForEachTier(t *testing.T) {
	const repo = "/r/app"
	mk := func(name, sev string) finding.Finding {
		return fnd(dep(repo, "pnpm-lock.yaml", name, "1.0.0", pnpmWorkspaceDirect), "CVE-"+name, sev, majorBump("2.0.0"))
	}
	t.Run("urgent first, the others together", func(t *testing.T) {
		s := stepOf(t, planOf(t, mk("a-low", feed.SeverityMedium), mk("b-urgent", feed.SeverityCritical), mk("c-low", feed.SeverityMedium))[0], StepMajor)
		want := []string{"pnpm update -r 'b-urgent@2.0.0'", "pnpm update -r 'a-low@2.0.0' 'c-low@2.0.0'"}
		if !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
		if !slices.Contains(s.Notes, TierSplitNote) {
			t.Errorf("notes = %q, want the note of the split", s.Notes)
		}
	})
	t.Run("one tier is one command", func(t *testing.T) {
		s := stepOf(t, planOf(t, mk("a-low", feed.SeverityMedium), mk("c-low", feed.SeverityMedium))[0], StepMajor)
		if want := []string{"pnpm update -r 'a-low@2.0.0' 'c-low@2.0.0'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
		if slices.Contains(s.Notes, TierSplitNote) {
			t.Errorf("notes = %q, want no note of a split", s.Notes)
		}
	})
	t.Run("a go get step keeps one command whatever the tiers", func(t *testing.T) {
		// A second go get could lower a module that the first one raised
		// (ruling R642), so Go never splits.
		gomod := func(name, sev string) finding.Finding {
			return fnd(dep(repo, "go.mod", name, "1.0.0", direct), "GO-"+name, sev, majorBump("2.0.0"))
		}
		s := stepOf(t, planOf(t, gomod("example.com/low", feed.SeverityMedium), gomod("example.com/urgent", feed.SeverityCritical))[0], StepMajor)
		gets := slices.DeleteFunc(slices.Clone(s.Commands), func(c string) bool { return !strings.HasPrefix(c, "go get ") })
		if len(gets) != 1 || slices.Contains(s.Notes, TierSplitNote) {
			t.Errorf("commands = %q, notes = %q, want one go get command and no note of a split", s.Commands, s.Notes)
		}
	})
	t.Run("npm keeps one command, because a split can leave a peer pair apart", func(t *testing.T) {
		npm := func(name, sev string) finding.Finding {
			return fnd(dep(repo, "package-lock.json", name, "1.0.0", direct), "CVE-"+name, sev, majorBump("2.0.0"))
		}
		s := stepOf(t, planOf(t, npm("a-low", feed.SeverityMedium), npm("b-urgent", feed.SeverityCritical))[0], StepMajor)
		if len(s.Commands) != 1 {
			t.Errorf("commands = %q, want one", s.Commands)
		}
		if slices.Contains(s.Notes, TierSplitNote) {
			t.Errorf("notes = %q, want no note of a split", s.Notes)
		}
	})
	t.Run("an update step keeps one command whatever the tiers", func(t *testing.T) {
		upd := func(name, sev string) finding.Finding {
			return fnd(dep(repo, "pnpm-lock.yaml", name, "1.0.0", pnpmWorkspaceDirect), "CVE-"+name, sev, bump("1.0.5"))
		}
		s := stepOf(t, planOf(t, upd("a-low", feed.SeverityMedium), upd("b-urgent", feed.SeverityCritical))[0], StepUpdate)
		if len(s.Commands) != 1 {
			t.Errorf("commands = %q, want one", s.Commands)
		}
	})
}

// TestAStepAndAPackageHaveTheTierOfTheirMostUrgentFinding checks agent dry
// run 3, P5: an agent can tell the step that fixes an urgent flaw from one
// that fixes only a list flaw. The steps keep their order.
func TestAStepAndAPackageHaveTheTierOfTheirMostUrgentFinding(t *testing.T) {
	const repo = "/r/app"
	folder := planOf(t,
		fnd(dep(repo, "package-lock.json", "uuid", "9.0.0", direct), "CVE-1", feed.SeverityCritical, bump("9.0.1")),
		fnd(dep(repo, "package-lock.json", "uuid", "9.0.0", direct), "CVE-2", feed.SeverityMedium, bump("9.0.2")),
		fnd(dep(repo, "package-lock.json", "zod", "3.0.0", direct), "CVE-3", feed.SeverityMedium, majorBump("4.0.0")),
	)[0]
	upd, major := stepOf(t, folder, StepUpdate), stepOf(t, folder, StepMajor)
	if upd.Tier != finding.Notify || upd.Packages[0].Tier != finding.Notify {
		t.Errorf("update step tier %q, package tier %q, want the tier of the critical flaw", upd.Tier, upd.Packages[0].Tier)
	}
	if major.Tier == finding.Notify || major.Tier == "" || major.Packages[0].Tier != major.Tier {
		t.Errorf("major step tier %q, package tier %q, want the lower tier of the list flaw", major.Tier, major.Packages[0].Tier)
	}
	if folder.Steps[0].Kind != StepUpdate || folder.Steps[1].Kind != StepMajor {
		t.Errorf("steps = %v, want the fixed order", folder.Steps)
	}
}

// TestTheMainFoldersComeBeforeTheWorktreesAndEqualOnesFold checks agent dry
// run 3, P9: a linked worktree whose steps equal those of the same folder of
// the main tree is named in same_in of that folder and is no folder of its
// own; a worktree with other steps stays a folder, after the main ones.
func TestTheMainFoldersComeBeforeTheWorktreesAndEqualOnesFold(t *testing.T) {
	const repo = "/r/app"
	lodashIn := func(repo, lock, group, ver, fix string, sev string) finding.Finding {
		c := dep(repo, lock, "lodash", ver, direct)
		c.Location.Group = group
		return fnd(c, "CVE-"+ver, sev, bump(fix))
	}
	lodash := func(repo, group, ver, fix string, sev string) finding.Finding {
		return lodashIn(repo, "package-lock.json", group, ver, fix, sev)
	}
	other := func(repo, group string) finding.Finding {
		c := dep(repo, "package-lock.json", "other", "1.0.0", direct)
		c.Location.Group = group
		return fnd(c, "CVE-O", feed.SeverityCritical, bump("1.0.1"))
	}
	got := Build([]finding.Finding{
		// The worktrees are more urgent than the main tree, and still come last.
		lodash("/r/wt1", repo, "4.17.0", "4.17.21", feed.SeverityCritical),
		lodash("/r/wt2", repo, "4.17.0", "4.17.21", feed.SeverityCritical),
		other("/r/wt3", repo),
		// The same steps in another place of the tree are not the main folder.
		lodashIn("/r/wt4", "sub/package-lock.json", repo, "4.17.0", "4.17.21", feed.SeverityCritical),
		lodash(repo, "", "4.17.0", "4.17.21", feed.SeverityCritical),
	})
	if len(got) != 1 {
		t.Fatalf("things = %q, want one", ids(got))
	}
	var folders [][]string
	for _, f := range got[0].Plan {
		folders = append(folders, append([]string{f.Folder}, f.SameIn...))
	}
	want := [][]string{{repo, "/r/wt1", "/r/wt2"}, {"/r/wt3"}, {"/r/wt4/sub"}}
	if !reflect.DeepEqual(folders, want) {
		t.Errorf("folders with same_in = %q, want %q", folders, want)
	}
}

// TestAPnpmRefreshNeverMixesDirectAndIndirectNames checks agent dry run 3,
// P3: pnpm 10 and 11.0 to 11.7 update only the direct names of a command
// that lists one, so a name that an importer lists goes in its own command,
// also for a copy that only a parent brings in. Without such a name there is
// one command, as before.
func TestAPnpmRefreshNeverMixesDirectAndIndirectNames(t *testing.T) {
	const repo = "/r/app"
	copyOfDirectName := inventory.DepInfo{DirectKnown: true, NameDirect: true, Chain: []string{"top", "acorn"}}
	indirectOnly := func(chain ...string) inventory.DepInfo {
		return inventory.DepInfo{DirectKnown: true, Chain: chain}
	}
	ws := func(d inventory.DepInfo) inventory.DepInfo { d.Workspace = true; return d }
	tests := []struct {
		name string
		fs   []finding.Finding
		want []string
	}{
		{"a direct name and indirect names", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "acorn", "6.2.0", copyOfDirectName), "CVE-1", feed.SeverityHigh, bump("6.2.1")),
			fnd(dep(repo, "pnpm-lock.yaml", "detect-libc", "2.0.0", indirectOnly("node-gyp", "detect-libc")), "CVE-2", feed.SeverityHigh, bump("2.0.3")),
			fnd(dep(repo, "pnpm-lock.yaml", "semver", "7.0.0", indirectOnly("node-gyp", "semver")), "CVE-3", feed.SeverityHigh, bump("7.5.2")),
		}, []string{"pnpm update 'detect-libc' 'semver'", "pnpm update 'acorn'"}},
		{"direct names only", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "acorn", "6.2.0", copyOfDirectName), "CVE-1", feed.SeverityHigh, bump("6.2.1")),
		}, []string{"pnpm update 'acorn'"}},
		{"indirect names only", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "detect-libc", "2.0.0", indirectOnly("node-gyp", "detect-libc")), "CVE-2", feed.SeverityHigh, bump("2.0.3")),
			fnd(dep(repo, "pnpm-lock.yaml", "semver", "7.0.0", indirectOnly("node-gyp", "semver")), "CVE-3", feed.SeverityHigh, bump("7.5.2")),
		}, []string{"pnpm update 'detect-libc' 'semver'"}},
		{"a workspace keeps -r in both commands", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "acorn", "6.2.0", ws(copyOfDirectName)), "CVE-1", feed.SeverityHigh, bump("6.2.1")),
			fnd(dep(repo, "pnpm-lock.yaml", "detect-libc", "2.0.0", ws(indirectOnly("node-gyp", "detect-libc"))), "CVE-2", feed.SeverityHigh, bump("2.0.3")),
		}, []string{"pnpm update -r 'detect-libc'", "pnpm update -r 'acorn'"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], StepRefresh)
			if !slices.Equal(s.Commands, tt.want) {
				t.Errorf("commands = %q, want %q", s.Commands, tt.want)
			}
			split := len(tt.want) == 2
			said := slices.Contains(s.Notes, PnpmSplitNote)
			if said != split {
				t.Errorf("notes = %q, want the note about two commands: %v", s.Notes, split)
			}
			for _, p := range s.Packages {
				if p.Via == "" {
					t.Errorf("package %s has no via, want the top of its chain", p.Name)
				}
			}
		})
	}
}

// TestAnIndirectPnpmPackageHeldByItsParentOrFixedInAnotherMajorHasNoCommand
// checks agent dry run 3, P3 and P12: a parent range that the engine read
// from the parent's package.json holds a package as it does for npm (the
// override snippet keeps it), and an indirect package that is fixed only in
// another major gets no command unless every parent is known to allow it, so
// two actions of one package never give one command for two versions.
func TestAnIndirectPnpmPackageHeldByItsParentOrFixedInAnotherMajorHasNoCommand(t *testing.T) {
	const repo = "/r/app"
	parent := func(rng string) inventory.DepInfo {
		return inventory.DepInfo{DirectKnown: true, Workspace: true, Chain: []string{"mkdirp", "minimist"},
			Requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: rng}}}
	}
	t.Run("a parent range that stops the fix holds the package and the override keeps it", func(t *testing.T) {
		s := stepOf(t, planOf(t, fnd(dep(repo, "pnpm-lock.yaml", "minimist", "1.2.0", parent("1.2.0")), "CVE-1", feed.SeverityHigh, bump("1.2.6")))[0], StepRefresh)
		// The only command is the refresh of the holder (R646); the held
		// package has none of its own.
		if want := []string{"pnpm update -r 'mkdirp'"}; !slices.Equal(s.Commands, want) || !s.Packages[0].NoCommand {
			t.Errorf("commands %q, packages %+v, want only the refresh of mkdirp and no command for minimist", s.Commands, s.Packages)
		}
		if !strings.Contains(s.Override, `"minimist@>=1.2.0 <1.2.6": "1.2.6"`) {
			t.Errorf("override = %q, want the row of minimist", s.Override)
		}
	})
	t.Run("an unknown parent range keeps the command", func(t *testing.T) {
		s := stepOf(t, planOf(t, fnd(dep(repo, "pnpm-lock.yaml", "minimist", "1.2.0", parent("")), "CVE-1", feed.SeverityHigh, bump("1.2.6")))[0], StepRefresh)
		if want := []string{"pnpm update -r 'minimist'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("a fix in another major with unknown parents leaves the command to the lower major only", func(t *testing.T) {
		folder := planOf(t,
			fnd(dep(repo, "pnpm-lock.yaml", "fast-xml-parser", "4.5.3", parent("")), "CVE-A", feed.SeverityCritical, bump("4.5.5")),
			fnd(dep(repo, "pnpm-lock.yaml", "fast-xml-parser", "4.5.3", parent("")), "CVE-B", feed.SeverityHigh, majorBump("5.7.0")),
		)[0]
		in, major := stepOf(t, folder, StepRefresh), stepOf(t, folder, StepMajor)
		if want := []string{"pnpm update -r 'fast-xml-parser'"}; !slices.Equal(in.Commands, want) || in.Packages[0].NoCommand {
			t.Errorf("refresh step = %+v, want the one command", in)
		}
		if len(major.Commands) != 0 || !major.Packages[0].NoCommand {
			t.Errorf("major step = %+v, want no command for the other major", major)
		}
	})
}
