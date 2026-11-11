package finding

import (
	"path/filepath"
	"regexp"

	"github.com/deiu/flare/internal/inventory"
)

// isGoModGo reports whether a component is the Go version of a go.mod: the
// "stdlib" package of a code scan, whose fix is a new Go and not a module
// update. A Go in the module cache or from an installer is a runtime and has
// its own action (runtimeAction).
func isGoModGo(c inventory.Component) bool {
	return c.Kind == inventory.KindPackage && c.Ecosystem == "Go" && c.Name == "stdlib" &&
		filepath.Base(c.Location.Path) == "go.mod"
}

// goToolchainRe is the shape of a Go release: 1.27.4 or 1.28rc1. A version
// with no patch number, such as 1.28, is a language version and not a release. The
// version of the command is text of the feed, so nothing else passes.
var goToolchainRe = regexp.MustCompile(`^[0-9]+\.[0-9]+(\.[0-9]+|(rc|beta)[0-9]+)$`)

// goToolchainCommand sets the toolchain line of go.mod to a Go version, so
// that the module is built with that Go or a newer one whatever the Go of
// this Mac is. go mod edit writes the line in the local file, with no module
// resolution and no network; go get toolchain@ does the same and also looks
// the version up, and the fix is a version that Flare already knows (R651). It is "" for a version that is not a Go release (R651).
func goToolchainCommand(fix string) string {
	v := goVersionNumber(fix)
	if !goToolchainRe.MatchString(v) {
		return ""
	}
	return "go mod edit -toolchain=go" + v
}

// goModGoAction gives the Go version of a go.mod steps that a person can
// follow, in place of "Update stdlib to X" with nothing under it (dry run 2,
// P11, R651). Flare knows two cases. When it worked out the Go that builds
// the module (DepInfo.StdlibBuild), that Go is the one of this Mac or the one
// that go.mod asks for, so the fix is a newer Go on the Mac, or a toolchain
// line that asks for it. Otherwise the version is the go line, which is only
// the lowest Go that may build the module, and the toolchain line is the one
// thing in the repo that decides. The command sets the toolchain line in both
// cases and runs in the folder of go.mod; it is "" when the fix is not a Go
// version or the folder is not known. Flare never runs it.
func goModGoAction(c inventory.Component, fix string, a Action) Action {
	num := goVersionNumber(fix)
	a.Title = "Update Go to " + num
	a.Command = goToolchainCommand(fix)
	abs, repoRel := lockFolder(c)
	if abs == "" {
		a.Command = ""
	}
	a.Steps = []string{}
	if a.Command != "" {
		a.Folder = abs
		if rel := groupRelative(c, abs, repoRel); rel != "" {
			a.Steps = append(a.Steps, RunInStep(rel))
		}
	}
	if c.Dep != nil && c.Dep.StdlibBuild {
		a.Steps = append(a.Steps,
			"go"+goVersionNumber(c.Version)+" builds this module, and it has this flaw. That is the Go of this Mac, or the Go that go.mod asks for.",
			"Update Go on this Mac to go"+num+" or later. If you installed Go with Homebrew, brew upgrade go does this.",
		)
	} else {
		a.Steps = append(a.Steps,
			"The go line of go.mod ("+goVersionNumber(c.Version)+") is only the lowest Go that may build this module, and Flare cannot tell which Go builds it.",
			"Build the module with go"+num+" or later.",
		)
	}
	if a.Command != "" {
		a.Steps = append(a.Steps,
			"Or run the command to set the toolchain line of go.mod, so that this module asks for go"+num+" even when the Go of this Mac is older. A Go with GOTOOLCHAIN set to local ignores that line.",
			"Commit go.mod.",
		)
	}
	a.Steps = append(a.Steps, goImageStep(num))
	return a
}
