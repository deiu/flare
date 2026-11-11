package finding

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// This file holds the action of a Go toolchain in the module cache (manager
// gotoolchain, R438). Go downloads such a toolchain by itself when a go.mod
// or GOTOOLCHAIN asks for a newer Go than the local one, and Flare finds it
// only because its folder exists. So the step that closes the update is the
// removal of that folder; raising the go.mod lines only stops Go from
// downloading it again (R664, which changes R455).

// isGoToolchain reports whether c is a Go toolchain in the module cache.
func isGoToolchain(c inventory.Component) bool {
	return c.Kind == inventory.KindRuntime && c.Runtime != nil && c.Runtime.Manager == managerGoToolchain
}

// goToolchainTitle is the title of the toolchain action. It names the
// installed version, because the removal of that copy closes the update; the
// steps name the fixed version. ApplyGoToolchains finds the action by it, so
// a toolchain finding that kept its own action (no fix, a malicious record)
// is never changed.
func goToolchainTitle(c inventory.Component) string {
	return "Remove the old Go toolchain " + goVersionNumber(c.Version)
}

// toolchainScan is what only the scan of this Mac knows about a toolchain:
// the go.mod files that ask for its version (named relative to scope, or by
// their absolute path when scope is ""), whether every code folder was read,
// and the command that removes the folder. runtimeAction has none of it, so
// its action claims nothing that the scan has not seen.
type toolchainScan struct {
	usersKnown bool
	scope      string
	users      []string
	command    string
}

// goToolchainAction builds the action of a toolchain with fixed version fix.
// It has three steps, so that the card, which shows four lines (cardLines in
// the app), still shows the command after them. The first step says that Go
// downloaded this copy, because the person did not install it and would look
// for a Go of their own. go clean -modcache is only a note in the last step:
// it removes the whole cache, which the person does not need.
func goToolchainAction(c inventory.Component, typ, fix string, s toolchainScan) Action {
	installed, fixed := "go"+goVersionNumber(c.Version), "go"+goVersionNumber(fix)
	var first string
	switch {
	case len(s.users) > 0:
		first = toolchainUsersStep(installed, fixed, s.scope, s.users)
	case s.usersKnown:
		first = toolchainNoUsersStep(installed, fixed)
	default:
		first = toolchainUnknownUsersStep(installed, fixed)
	}
	again := " If something still asks for " + installed + ", Go downloads it again and this update comes back." +
		" You do not need go clean -modcache, which removes the whole cache."
	last := "Then run the command. It removes only this toolchain from the module cache, and that closes this update." + again
	if s.command == "" {
		// With no command the folder is named in words, so the person still
		// knows what to remove. Go writes the module cache read-only.
		last = "Then remove the folder " + c.Location.Path + ". Go made its files read-only, so make them writable first. That closes this update." + again
	}
	return Action{Type: typ, Title: goToolchainTitle(c), Command: s.command, Steps: []string{
		first,
		"Run go env GOTOOLCHAIN. If it names " + installed + ", change it to " + fixed + " or later, or to auto.",
		last,
	}}
}

// toolchainDownloaded starts the first step: Go downloaded this copy by
// itself, so it is not a Go that the person installed.
func toolchainDownloaded(installed string) string {
	return "Go downloaded " + installed + " by itself; it is not a Go that you installed."
}

// toolchainUsersStep names the go.mod files that ask for the installed
// version, relative to scope when it is not "". Go asks for the higher of the
// go line and the toolchain line; the version that Flare compares is the one
// that OSV-Scalibr gives, the toolchain line when there is one, else the go
// line. Either way the Go version of the file must be raised; the command of
// R651 does that, and it is named only for a fix in the form of a Go release.
func toolchainUsersStep(installed, fixed, scope string, files []string) string {
	where := ": "
	if scope != "" {
		where = " in " + scope + ": "
	}
	what, their := "a go.mod that asks", "its"
	if len(files) > 1 {
		what, their = "go.mod files that ask", "their"
	}
	s := toolchainDownloaded(installed) + " Flare saw " + what + " for it" + where + nameFiles(files) +
		". Raise " + their + " Go version to " + fixed + " or later."
	if cmd := goToolchainCommand(fixed); cmd != "" {
		s += " In the folder of each go.mod, " + cmd + " does this."
	}
	return s
}

// toolchainNoUsersStep says that no go.mod of the code folders asks for the
// version. Flare reads no go.mod outside those folders and no go.work, and
// go install or go run of a tool at a version (m@v) reads the go.mod of that
// tool, so any of them may still ask for it.
func toolchainNoUsersStep(installed, fixed string) string {
	return toolchainDownloaded(installed) + " Flare saw no go.mod in your code folders that asks for it." +
		" A go.work, a go.mod in another folder, or a go install or go run of a tool may still ask for it: raise that Go version to " + fixed + " or later."
}

// toolchainUnknownUsersStep is the go.mod step when Flare did not read every
// code folder, so it can say nothing about the go.mod files there. It names
// every cause that Go knows: a go.mod, a go.work, the GOTOOLCHAIN setting,
// and go install or go run of a tool whose go.mod needs a newer Go.
func toolchainUnknownUsersStep(installed, fixed string) string {
	return toolchainDownloaded(installed) + " A go.mod, a go.work, the GOTOOLCHAIN setting, or a go install or go run of a tool asked for it." +
		" Raise that Go version to " + fixed + " or later."
}

// goLangRe is a Go language version with no patch release, as a go line with
// no toolchain line gives it (1.25).
var goLangRe = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)

// askedRelease is the Go release that a go.mod version makes Go download.
// From Go 1.21 on, a go line with no patch release (go 1.25) selects the
// first release of that line, go1.25.0, never a later patch release
// (cmd/go/internal/toolchain/select.go, golang.org/issue/62278). Before 1.21
// no toolchain is downloaded, so the ".0" form only matches no folder.
func askedRelease(v string) string {
	v = goVersionNumber(v)
	if goLangRe.MatchString(v) {
		return v + ".0"
	}
	return v
}

// toolchainFolderRe is the strict name of a toolchain folder of the module
// cache: golang.org/toolchain@v0.0.1-go<release>.<os>-<arch>. The release
// has the form of a Go release, as in goToolchainRe, and nothing else of the
// name may hold a character other than a lower-case letter or a digit.
var toolchainFolderRe = regexp.MustCompile(`^toolchain@v0\.0\.1-go([0-9]+\.[0-9]+(?:\.[0-9]+|(?:rc|beta)[0-9]+))\.[a-z0-9]+-[a-z0-9]+$`)

// toolchainRemoveCommand is the command that removes the toolchain folder of
// c, or "" when any check fails. It is the one command that removes a folder,
// so the path must come from the scan of this Mac and never from the feed,
// it must be the clean, absolute path of a folder directly in cacheDir (the
// golang.org folder of the module cache that the runtime scan reads), its
// name must be a toolchain folder of the same version as c, and it must be
// safe in single quotes. Go writes the cache read-only, so chmod makes the
// files writable first; rm alone would fail on them. A removal is cheap to
// undo: Go downloads the toolchain again when something asks for it.
func toolchainRemoveCommand(c inventory.Component, cacheDir string) string {
	p := c.Location.Path
	if cacheDir == "" || !filepath.IsAbs(cacheDir) || filepath.Clean(cacheDir) != cacheDir ||
		filepath.Clean(p) != p || filepath.Dir(p) != cacheDir {
		return ""
	}
	m := toolchainFolderRe.FindStringSubmatch(filepath.Base(p))
	if m == nil || m[1] != goVersionNumber(c.Version) || !SafeInQuotes(p) {
		return ""
	}
	return "chmod -R u+w '" + p + "' && rm -rf '" + p + "'"
}

// goModScope is the folder that a go.mod is named relative to: its group
// when the scan set one (the main folder of a linked worktree, or a project
// in the home folder kept in Git, R436), else its repo, else its own folder.
func goModScope(c inventory.Component) string {
	switch {
	case c.Location.Group != "":
		return c.Location.Group
	case c.Location.Repo != "":
		return c.Location.Repo
	}
	return filepath.Dir(c.Location.Path)
}

// goModNames names the go.mod files of comps in the shortest form that stays
// unambiguous: relative to their one scope when they share it, which the step
// then names once, else by their absolute paths. Each go.mod is named, not
// only its repo, because one go.mod of a repo can ask for the toolchain while
// the others do not. The names are sorted.
func goModNames(comps []inventory.Component) (scope string, names []string) {
	scopes := map[string]bool{}
	for _, c := range comps {
		scopes[goModScope(c)] = true
		if !slices.Contains(names, c.Location.Path) {
			names = append(names, c.Location.Path)
		}
	}
	slices.Sort(names)
	if len(scopes) != 1 {
		return "", names
	}
	scope = goModScope(comps[0])
	for i, p := range names {
		r, err := filepath.Rel(scope, p)
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return "", names
		}
		names[i] = r
	}
	return scope, names
}

// ApplyGoToolchains gives the action of each Go toolchain in the module cache
// what only the scan knows (R664): the go.mod files that ask for its version,
// from the components of the code scan, so a go.mod whose findings are hidden
// still counts; whether every code folder was read (codeRead), so that "no
// go.mod asks for it" is said only when Flare looked everywhere; and the
// command that removes the toolchain folder, checked against cacheDir. It is
// a pass over the built findings, as NameGoDockerfiles is, because an action
// is built from one match and does not see the other components. The end of
// life finding of a toolchain has the same action (eolFinding), so it gets
// the same change and Group still makes one action.
func ApplyGoToolchains(fs []Finding, comps []inventory.Component, cacheDir string, codeRead bool) {
	asks := map[string][]inventory.Component{}
	for _, c := range comps {
		if isGoModGo(c) {
			v := askedRelease(c.Version)
			asks[v] = append(asks[v], c)
		}
	}
	for i := range fs {
		c := fs[i].Component
		if !isGoToolchain(c) || fs[i].Action.Title != goToolchainTitle(c) {
			continue
		}
		s := toolchainScan{usersKnown: codeRead, command: toolchainRemoveCommand(c, cacheDir)}
		if users := asks[goVersionNumber(c.Version)]; len(users) > 0 {
			s.scope, s.users = goModNames(users)
		}
		fs[i].Action = goToolchainAction(c, fs[i].Action.Type, fs[i].Fix.Version, s)
	}
}
