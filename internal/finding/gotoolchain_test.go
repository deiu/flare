package finding

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// toolchainCache is the golang.org folder of a made-up module cache.
const toolchainCache = "/Users/me/go/pkg/mod/golang.org"

// toolchainAt is a Go toolchain that the runtime scan found in a folder.
func toolchainAt(path, version string) inventory.Component {
	c := runtimeComp("Go", "stdlib", version, "gotoolchain")
	c.Location.Path = path
	return c
}

// goModStdlib is the Go version of a go.mod, as the code scan gives it.
func goModStdlib(repo, group, goMod, version string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "Go", Name: "stdlib", Version: version,
		Dep:      &inventory.DepInfo{LockFile: "go.mod"},
		Location: inventory.Location{Repo: repo, Group: group, Path: goMod},
	}
}

// toolchainFindings builds the findings of one flaw of a toolchain, fixed in
// 1.27.4, as the engine does before the pass.
func toolchainFindings(c inventory.Component) []Finding {
	m := npmMatch(c, "GO-2026-0001", "1.27.4")
	m.Affected.Action.Type = ActionUpdateApp
	return Build([]match.Match{m}, nil, now)
}

// TestTheToolchainCommandRemovesOnlyAToolchainFolderOfTheModuleCache checks
// the checks of the one command that removes a folder (R664): the path comes
// from the scan of this Mac, and the command is built only for a folder whose
// name has the strict form of a Go toolchain, whose parent is the golang.org
// folder that the runtime scan reads, and which is safe in single quotes.
// Every other folder is named in words. The command is the contract: the
// person pastes it.
func TestTheToolchainCommandRemovesOnlyAToolchainFolderOfTheModuleCache(t *testing.T) {
	good := toolchainCache + "/toolchain@v0.0.1-go1.25.11.darwin-arm64"
	quoted := "/Users/it's/go/pkg/mod/golang.org"
	spaced := "/Users/John Doe/go/pkg/mod/golang.org"
	tests := []struct {
		name, cache, path, version string
		wantCommand                string
	}{
		{"a toolchain folder of the cache", toolchainCache, good, "1.25.11",
			"chmod -R u+w '" + good + "' && rm -rf '" + good + "'"},
		{"a release candidate", toolchainCache, toolchainCache + "/toolchain@v0.0.1-go1.27rc1.darwin-amd64", "1.27rc1",
			"chmod -R u+w '" + toolchainCache + "/toolchain@v0.0.1-go1.27rc1.darwin-amd64' && rm -rf '" + toolchainCache + "/toolchain@v0.0.1-go1.27rc1.darwin-amd64'"},
		// A space is safe in single quotes, and a home folder may have one.
		{"a home folder with a space", spaced, spaced + "/toolchain@v0.0.1-go1.25.11.darwin-arm64", "1.25.11",
			"chmod -R u+w '" + spaced + "/toolchain@v0.0.1-go1.25.11.darwin-arm64' && rm -rf '" + spaced + "/toolchain@v0.0.1-go1.25.11.darwin-arm64'"},
		{"a folder of another cache", "/Users/me/other/golang.org", good, "1.25.11", ""},
		{"a folder below a toolchain folder", toolchainCache, good + "/toolchain@v0.0.1-go1.25.11.darwin-arm64", "1.25.11", ""},
		{"a quote in the path", quoted, quoted + "/toolchain@v0.0.1-go1.25.11.darwin-arm64", "1.25.11", ""},
		{"a name off the pattern", toolchainCache, toolchainCache + "/toolchain@v0.0.1-go1.25.11.darwin-arm64 x", "1.25.11", ""},
		{"another module version", toolchainCache, toolchainCache + "/toolchain@v0.0.2-go1.25.11.darwin-arm64", "1.25.11", ""},
		{"a folder of another version", toolchainCache, toolchainCache + "/toolchain@v0.0.1-go1.25.12.darwin-arm64", "1.25.11", ""},
		{"a path that is not clean", toolchainCache, toolchainCache + "/../golang.org/toolchain@v0.0.1-go1.25.11.darwin-arm64", "1.25.11", ""},
		{"a relative cache", "go/pkg/mod/golang.org", "go/pkg/mod/golang.org/toolchain@v0.0.1-go1.25.11.darwin-arm64", "1.25.11", ""},
		{"no cache folder", "", good, "1.25.11", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The finding is made by hand, because the fix choice of a
			// release candidate is not what this test is about.
			c := toolchainAt(tt.path, tt.version)
			fs := []Finding{{Component: c, Fix: match.Fix{Version: "1.27.4"}, Action: goToolchainAction(c, ActionUpdateApp, "1.27.4", toolchainScan{})}}
			ApplyGoToolchains(fs, nil, tt.cache, true)
			a := fs[0].Action
			if a.Command != tt.wantCommand {
				t.Errorf("command = %q, want %q", a.Command, tt.wantCommand)
			}
			// The command deletes the folder, so the action names no folder
			// to run it in: the app would put a cd into it first.
			if a.Folder != "" {
				t.Errorf("folder = %q, want none", a.Folder)
			}
			if tt.wantCommand == "" && !slices.ContainsFunc(a.Steps, func(s string) bool { return strings.Contains(s, tt.path) }) {
				t.Errorf("steps = %q, want one to name the folder %s", a.Steps, tt.path)
			}
		})
	}
}

// TestTheToolchainStepsNameTheGoModFilesThatAskForIt checks that the steps
// name each go.mod whose Go version asks for the version of the toolchain,
// from the components of the code scan, and say so when none does (R664).
// The go.mod files of one repo or group are named relative to it, and those
// of several by their absolute path, so that no name is ambiguous.
func TestTheToolchainStepsNameTheGoModFilesThatAskForIt(t *testing.T) {
	tc := toolchainAt(toolchainCache+"/toolchain@v0.0.1-go1.25.11.darwin-arm64", "1.25.11")
	tc0 := toolchainAt(toolchainCache+"/toolchain@v0.0.1-go1.25.0.darwin-arm64", "1.25.0")
	other := goModStdlib("/w/other", "", "/w/other/go.mod", "1.26.0")
	// A Go module of the same version string is not the Go version of a
	// go.mod, so it never counts.
	module := inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "Go", Name: "example.com/m", Version: "1.25.11",
		Location: inventory.Location{Repo: "/w/mod", Path: "/w/mod/go.mod"},
	}
	worktree := goModStdlib("/w/main/.claude/worktrees/x", "/w/main", "/w/main/.claude/worktrees/x/go.mod", "v1.25.11")
	many := []inventory.Component{tc}
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		many = append(many, goModStdlib("/m/"+n, "", "/m/"+n+"/go.mod", "1.25.11"))
	}
	tests := []struct {
		name     string
		tc       inventory.Component
		comps    []inventory.Component
		codeRead bool
		wantStep string
	}{
		{"go.mod files of several repos, groups and loose folders", tc, []inventory.Component{
			tc,
			goModStdlib("/w/a", "", "/w/a/go.mod", "1.25.11"),
			goModStdlib("/w/a", "", "/w/a/tools/go.mod", "go1.25.11"),
			worktree,
			goModStdlib("", "", "/loose/svc/go.mod", "1.25.11"),
			other, module,
		}, true, toolchainUsersStep("go1.25.11", "go1.27.4", "",
			[]string{"/loose/svc/go.mod", "/w/a/go.mod", "/w/a/tools/go.mod", "/w/main/.claude/worktrees/x/go.mod"})},
		// The go.mod at the root of the repo asks for another Go, so only
		// the one in tools is named, not the repo as a whole.
		{"one go.mod of a repo", tc, []inventory.Component{
			tc,
			goModStdlib("/w/a", "", "/w/a/go.mod", "1.27.0"),
			goModStdlib("/w/a", "", "/w/a/tools/go.mod", "1.25.11"),
		}, true, toolchainUsersStep("go1.25.11", "go1.27.4", "/w/a", []string{"tools/go.mod"})},
		// A linked worktree that the scan read is named inside its group,
		// so the person sees which worktree asks for the toolchain.
		{"a go.mod of a linked worktree", tc, []inventory.Component{tc, worktree}, true,
			toolchainUsersStep("go1.25.11", "go1.27.4", "/w/main", []string{".claude/worktrees/x/go.mod"})},
		{"more than three go.mod files are cut", tc, many, true,
			toolchainUsersStep("go1.25.11", "go1.27.4", "", []string{"/m/a/go.mod", "/m/b/go.mod", "/m/c/go.mod", "/m/d/go.mod", "/m/e/go.mod"})},
		// A go line with no patch release (1.21 or later) makes Go download
		// the first release of that line, go1.25.0 (golang.org/issue/62278),
		// and never a later patch release.
		{"a go line with no patch release asks for its first release", tc0, []inventory.Component{
			tc0, goModStdlib("/w/line", "", "/w/line/go.mod", "1.25"),
		}, true, toolchainUsersStep("go1.25.0", "go1.27.4", "/w/line", []string{"go.mod"})},
		{"a go line with no patch release does not ask for a later patch release", tc, []inventory.Component{
			tc, goModStdlib("/w/line", "", "/w/line/go.mod", "1.25"),
		}, true, toolchainNoUsersStep("go1.25.11", "go1.27.4")},
		{"no go.mod asks for it", tc, []inventory.Component{tc, other, module}, true,
			toolchainNoUsersStep("go1.25.11", "go1.27.4")},
		// With no code scan, Flare saw no go.mod, and the step claims nothing.
		{"the code folders were not read", tc, []inventory.Component{tc}, false,
			toolchainUnknownUsersStep("go1.25.11", "go1.27.4")},
		// A go.mod that a scan with errors still read is a fact, so it is named.
		{"a go.mod of a code scan with errors", tc, []inventory.Component{tc, goModStdlib("/w/a", "", "/w/a/go.mod", "1.25.11")}, false,
			toolchainUsersStep("go1.25.11", "go1.27.4", "/w/a", []string{"go.mod"})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := toolchainFindings(tt.tc)
			ApplyGoToolchains(fs, tt.comps, toolchainCache, tt.codeRead)
			steps := fs[0].Action.Steps
			if !slices.Contains(steps, tt.wantStep) {
				t.Errorf("steps = %q, want them to hold %q", steps, tt.wantStep)
			}
			// The card of the app shows four lines, so the command shows
			// on it only after at most three steps (cardLineLimit).
			if len(steps) > 3 {
				t.Errorf("steps = %q, want at most three, so that the card shows the command", steps)
			}
		})
	}
}

// TestTheToolchainPassChangesOnlyTheToolchainAction checks that the pass
// gives the end-of-life finding of a toolchain the same action as its flaws,
// so Group makes one action with the command, and that it leaves alone a
// toolchain finding with no fix, which keeps its own action.
func TestTheToolchainPassChangesOnlyTheToolchainAction(t *testing.T) {
	path := toolchainCache + "/toolchain@v0.0.1-go1.20.1.darwin-arm64"
	tc := toolchainAt(path, "1.20.1")
	command := "chmod -R u+w '" + path + "' && rm -rf '" + path + "'"

	t.Run("the end of life and the flaws are one action with the command", func(t *testing.T) {
		eol, err := BuildEOL([]inventory.Component{tc}, eolData, now)
		if err != nil || len(eol) != 1 {
			t.Fatalf("got %v, %v; want one finding", eol, err)
		}
		fs := append(toolchainFindings(tc), eol...)
		ApplyGoToolchains(fs, nil, toolchainCache, true)
		// Each finding keeps its own action in the output, so each one,
		// the end of life too, must have the command.
		for _, f := range fs {
			if f.Action.Command != command {
				t.Errorf("finding %s has the command %q, want %q", f.Key, f.Action.Command, command)
			}
		}
		groups := Group(fs)
		if len(groups) != 1 || len(groups[0].FindingKeys) != 2 || groups[0].Action.Command != command {
			t.Errorf("groups = %+v, want one action with the command for both findings", groups)
		}
	})
	t.Run("a flaw with no fix keeps its action", func(t *testing.T) {
		m := npmMatch(tc, "GO-2026-0002")
		m.Affected.Action.Type = ActionUpdateApp
		fs := Build([]match.Match{m}, nil, now)
		before := fs[0].Action
		ApplyGoToolchains(fs, nil, toolchainCache, true)
		if a := fs[0].Action; a.Command != "" || a.Title != before.Title {
			t.Errorf("action = %+v, want it unchanged from %+v", a, before)
		}
	})
}
