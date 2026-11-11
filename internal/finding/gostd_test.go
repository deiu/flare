package finding

import (
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// The standard library of a go.mod had update_app, no command and no steps,
// so nobody could follow it (dry run 2, P11).
func TestTheGoVersionOfAGoModHasStepsAndTheToolchainCommand(t *testing.T) {
	mod := func(version string, build bool) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "stdlib", Version: version,
			Dep:      &inventory.DepInfo{LockFile: "go.mod", StdlibBuild: build},
			Location: inventory.Location{Repo: "/work/app", Path: "/work/app/go.mod"},
		}
	}
	tests := []struct {
		name        string
		c           inventory.Component
		fixed       string
		wantCommand string
		wantInSteps []string
	}{
		{"the Go of this Mac builds the module", mod("1.27.3", true), "1.27.4", "go mod edit -toolchain=go1.27.4",
			[]string{"go1.27.3 builds this module", "Update Go on this Mac to go1.27.4", "brew upgrade go", "Commit go.mod"}},
		{"the go line is only a floor", mod("1.25.0", false), "1.25.9", "go mod edit -toolchain=go1.25.9",
			[]string{"lowest Go that may build", "go1.25.9", "Commit go.mod"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := npmMatch(tt.c, "CVE-2026-0400", tt.fixed)
			m.Affected.Action.Type = ActionUpdateApp
			a := Build([]match.Match{m}, nil, now)[0].Action
			if a.Command != tt.wantCommand {
				t.Errorf("command = %q, want %q", a.Command, tt.wantCommand)
			}
			if tt.wantCommand != "" && a.Folder != "/work/app" {
				t.Errorf("folder = %q, want the folder of go.mod", a.Folder)
			}
			if strings.Contains(a.Title, "stdlib") {
				t.Errorf("title = %q, want Go and not stdlib", a.Title)
			}
			steps := strings.Join(a.Steps, " ")
			for _, w := range tt.wantInSteps {
				if !strings.Contains(steps, w) {
					t.Errorf("steps = %q, want them to hold %q", a.Steps, w)
				}
			}
		})
	}
}

// The version of the command is feed text, so only a Go version passes.
func TestOnlyAGoVersionGoesIntoTheToolchainCommand(t *testing.T) {
	for v, want := range map[string]string{
		"1.27.4": "go mod edit -toolchain=go1.27.4", "go1.27.4": "go mod edit -toolchain=go1.27.4", "v1.28": "", "1.28rc1": "go mod edit -toolchain=go1.28rc1", "1.28.0": "go mod edit -toolchain=go1.28.0",
		"1.27.4;rm -rf x": "", "1.27.4 && x": "", "-1.27": "", "1.27": "", "1.27.4\n": "", "": "", "latest": "",
	} {
		if got := goToolchainCommand(v); got != want {
			t.Errorf("goToolchainCommand(%q) = %q, want %q", v, got, want)
		}
	}
}

// The Dockerfiles that use a golang base image are named in the Go version
// action too, where the Go of the image matters most (dry run 2, P11 and P12).
func TestTheGoVersionActionNamesTheDockerfilesOfTheRepo(t *testing.T) {
	c := inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "Go", Name: "stdlib", Version: "1.27.3",
		Dep:      &inventory.DepInfo{LockFile: "go.mod", StdlibBuild: true},
		Location: inventory.Location{Repo: "/work/app", Path: "/work/app/go.mod"},
	}
	m := npmMatch(c, "CVE-2026-0400", "1.27.4")
	m.Affected.Action.Type = ActionUpdateApp
	fs := Build([]match.Match{m}, nil, now)
	NameGoDockerfiles(fs, []inventory.Component{{
		Kind: inventory.KindBaseImage, BaseImage: &inventory.BaseImageInfo{Product: "go"},
		Location: inventory.Location{Repo: "/work/app", Path: "/work/app/build/Dockerfile"},
	}})
	steps := strings.Join(fs[0].Action.Steps, " ")
	if !strings.Contains(steps, "golang base image in build/Dockerfile: give it go1.27.4 or later") {
		t.Errorf("steps = %q, want the Dockerfile named", fs[0].Action.Steps)
	}
	if strings.Contains(steps, "A Dockerfile or a CI job has its own Go") {
		t.Errorf("steps = %q, want the plain step replaced", fs[0].Action.Steps)
	}
}
