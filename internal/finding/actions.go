package finding

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/version"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Action types. The first group comes from the pipeline (main design 6.1
// step 5); the engine adds relaunch, remove_package, remove_or_mitigate and
// check_advisory.
const (
	ActionBrewUpgrade      = "brew_upgrade"
	ActionBumpDependency   = "bump_dependency"
	ActionRemovePackage    = "remove_package"
	ActionUpdateOS         = "update_os"
	ActionUpdateApp        = "update_app"
	ActionRelaunch         = "relaunch"
	ActionRebuildImage     = "rebuild_image"
	ActionRemoveOrMitigate = "remove_or_mitigate"
	// ActionCheckAdvisory is the action of a finding whose fix is unknown
	// (match.Fix.Unknown): the data cannot tell which versions have the flaw,
	// so the person reads the advisory. remove_or_mitigate would claim that
	// no fix exists, which the data does not prove (agent dry run, M3).
	ActionCheckAdvisory = "check_advisory"
)

// Action is what the person does to fix a finding. Flare shows the command
// and never runs it (main design 6.1). Folder is the absolute folder to run
// the command in, set for a code dependency: one repo can hold many lock
// files, and the command itself never changes folder.
type Action struct {
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Command string   `json:"command"`
	Folder  string   `json:"folder,omitempty"`
	Steps   []string `json:"steps"`
}

// buildAction picks the action of a match. A malicious package is removed,
// whatever the feed says. With an unknown fix the person reads the advisory,
// and with no usable fix there is nothing to update to. Otherwise the pipeline's action stands, except that an app whose update is
// already on disk needs only a relaunch.
func buildAction(m match.Match, fix match.Fix) Action {
	c := m.Component
	name := c.Name
	// The engine of an app is the app to the person: with no fix, they
	// remove or limit Arc, not a "chrome" that is not on the Mac.
	if host := hostProduct(c); host != "" {
		name = host
	}
	// An app is named as the person knows it ("Cursor", "Google Chrome"),
	// not by its mapping ID ("cursor", "chrome"). The engine component of a
	// host browser has the path of the host, so it gets the host's name.
	if c.Kind == inventory.KindApp {
		name = appName(c, name)
	}
	hasFixed := len(m.Affected.Action.FixedVersions) > 0

	typ := m.Affected.Action.Type
	switch {
	case m.Record.Kind == feed.KindMalicious:
		typ = ActionRemovePackage
	case fix.Unknown:
		typ = ActionCheckAdvisory
	case fix.NoFix || !hasFixed:
		typ = ActionRemoveOrMitigate
	case typ == ActionUpdateApp && relaunchFixes(m, fix):
		typ = ActionRelaunch
	}

	// The engine of an app is fixed by updating the app. The fixed version is
	// a Chrome or Firefox version, which the person never sees on the app.
	// Flare cannot know whether the maker has shipped that engine yet,
	// because it never asks the vendor (inventory-stays-on-the-mac), so the
	// action says to check for an update, not that an update fixes it. The
	// type stays update_app, because Group joins the engine findings by it.
	// With no fix, the normal no-fix action stays: an update would not help.
	// With an unknown fix, the advisory action stays: Flare has no fixed
	// engine version to tell the person about.
	if host := hostProduct(c); host != "" && typ != ActionRemoveOrMitigate && typ != ActionRemovePackage && typ != ActionCheckAdvisory {
		return Action{
			Type:  ActionUpdateApp,
			Title: "Check " + name + " for an update",
			Steps: []string{"Open " + name + " and look for an update."},
		}
	}

	if ra, ok := runtimeAction(c, typ, fix); ok {
		return ra
	}

	a := Action{Type: typ, Steps: []string{}}
	switch typ {
	case ActionRemovePackage:
		a.Title = "Remove " + name
		if path, ok := NotInstalled(c); ok {
			// npm has no copy on disk now, so the steps say only that and
			// leave out the rotate step (ruling R177). The folder of a lock
			// file below the repo root is named, because the steps run from
			// the repo. A malicious record can cover only the hijacked
			// versions of a real package, so a safe version stays a step.
			if _, rel := lockFolder(c); rel != "" {
				path = rel + "/" + path
			}
			a.Steps = []string{NotInstalledNote(name, path), notInstalledRemoveStep(c), "Change to a safe version if one exists."}
		} else {
			a.Steps = []string{
				"Remove " + name + " from the project.",
				"Change to a safe version if one exists.",
				RotateNote,
			}
		}
	case ActionRemoveOrMitigate:
		switch note := NoFixNote(c, name); {
		case hasFixed:
			a.Title = "No fix in your major version: update to a new major version, or remove " + name
		case note != "":
			// A person cannot remove an indirect package, so the title and
			// the step name what brings it in (ruling R178).
			a.Title = "No fix exists: replace what brings in " + name + ", or limit its use"
			a.Steps = []string{note}
		default:
			a.Title = "No fix exists: remove " + name + " or limit its use"
		}
	case ActionCheckAdvisory:
		if fix.LastAffected != "" {
			// The data names the last version with the flaw, so the person
			// checks the advisory for a newer release or another fix; no
			// upgrade target is promised, and the wording never claims that
			// no fix exists anywhere (R483, R450).
			a.Title = "No upgrade target for " + name + " in the data: check the advisory"
			a.Steps = append(a.Steps,
				"Versions up to "+fix.LastAffected+" have this flaw, and the data names no upgrade target for "+name+". Check the advisory for a newer release or another fix.",
			)
		} else {
			a.Title = "Flare cannot tell which versions of " + name + " have this flaw: check the advisory"
		}
		if note := AdvisoryIndirectNote(c, name); note != "" {
			a.Steps = append(a.Steps, note)
		}
		if note := advisoryGoCallNote(c); note != "" {
			a.Steps = append(a.Steps, note)
		}
		a.Steps = append(a.Steps, advisoryStep(m.Record))
	case ActionBrewUpgrade:
		a.Title = fmt.Sprintf("Upgrade %s to %s", name, fix.Version)
		// Every name in a brew command is checked, here and in the thing
		// (R650), so a card never shows a command that the thing refuses.
		if c.Kind == inventory.KindCask {
			a = brewCaskAction(c, a)
		} else {
			a = brewUpgradeAction(c, a)
		}
	case ActionBumpDependency:
		a.Title = fmt.Sprintf("Update %s to %s", name, fix.Version)
		why := targetNote(name, m.Target, fix)
		if c.Ecosystem == "Go" {
			// The action is built from one match, so it names that record;
			// the repo plan names every record of the module (R652).
			if p := PseudoNote(name, fix.Version, []string{PrimaryID(m.Record)}); p != "" {
				why = strings.TrimSpace(why + " " + p)
			}
		}
		a.Command, a.Folder, a.Steps = depFixWith(c, name, fix.Version, why)
	case ActionUpdateOS:
		product := osProduct(name)
		a.Title = osTitle(product, fix.Version)
		// Group keeps the steps of the first finding, and every finding of
		// one OS component has the same ones.
		a.Steps = []string{
			"Open System Settings, General, Software Update.",
			"Install the update.",
			"Restart the Mac when it asks.",
		}
	case ActionUpdateApp:
		a.Title = fmt.Sprintf("Update %s to %s", name, fix.Version)
		// A formula or a Homebrew runtime that the mapping links to a
		// product has update_app, but brew upgrade is how it is updated.
		if isBrewFormula(c) {
			a = brewUpgradeAction(c, a)
		}
		if isGoModGo(c) {
			a = goModGoAction(c, fix.Version, a)
		}
	case ActionRelaunch:
		a.Title = "Relaunch " + name
	case ActionRebuildImage:
		a.Title = imageTitle(c)
	default:
		a.Title = fmt.Sprintf("Update %s to %s", name, fix.Version)
	}

	// A fix in a higher major is a bigger step than the person may expect,
	// so the title says it. It does not call the old major unsupported,
	// because Flare does not know that. A relaunch has no version to choose.
	if fix.OtherMajor && typ != ActionRelaunch && typ != ActionRemovePackage && typ != ActionRemoveOrMitigate && !(typ == ActionUpdateApp && isGoModGo(c)) {
		a.Title = fmt.Sprintf("Update %s to %s (a new major version)", name, fix.Version)
	}
	return a
}

// The runtime managers whose fix is not an update of the runtime itself, as
// the runtime scan stores them in Runtime.Manager (agent dry run, T3).
const (
	managerApple       = "apple"
	managerGoToolchain = inventory.ManagerGoToolchain
)

// runtimeAction is the action of a runtime that nobody updates as a runtime,
// and false for any other component. Both actions keep their title for a fix
// in another line, so the "new major version" title never replaces them.
//
// The Python of the Command Line Tools comes from Apple, which ships its
// fixes as a Command Line Tools update in Software Update; a python.org
// version number is only the line that the fix is in. Its type is update_os,
// because it is a system update and Group then makes one action of all its
// findings, whatever the fix.
//
// A Go toolchain in the module cache was downloaded because a go.mod or
// GOTOOLCHAIN named its version; an update of an installed Go would not touch
// it (ruling R438). Flare finds it only by its folder, so the removal of that
// folder closes the update, after the lines that ask for it are raised
// (goToolchainAction, R664). The action built here knows nothing of the
// scan; ApplyGoToolchains adds the go.mod folders and the command.
//
// A finding with no fix, an unknown fix or a malicious record keeps its own
// action: these steps need a fixed version to point at. The end-of-life
// finding of such a runtime uses this action too (eolFinding), so that its
// thing has one action.
func runtimeAction(c inventory.Component, typ string, fix match.Fix) (Action, bool) {
	if c.Kind != inventory.KindRuntime || c.Runtime == nil || fix.Version == "" {
		return Action{}, false
	}
	switch typ {
	case ActionRemovePackage, ActionRemoveOrMitigate, ActionCheckAdvisory:
		return Action{}, false
	}
	switch c.Runtime.Manager {
	case managerApple:
		// The steps name no other Python and leave out the Low step:
		// only ApplyCommandLineToolsPython sees the scan and the tiers
		// (R667).
		return Action{
			Type:    ActionUpdateOS,
			Title:   cltTitle,
			Command: "softwareupdate --list",
			Steps:   cltSteps(nil, false),
		}, true
	case managerGoToolchain:
		return goToolchainAction(c, typ, fix.Version, toolchainScan{}), true
	}
	return Action{}, false
}

// goVersionNumber returns a Go version without a "go" or "v" prefix, so that
// "go" can be put in front of a version in any of the forms the data uses.
func goVersionNumber(v string) string {
	return strings.TrimPrefix(strings.TrimPrefix(v, "go"), "v")
}

// advisoryStep is the advisory link step of check_advisory. It names the
// first proof link of the record, which is the advisory that the source gave
// first. A record with no link gets its ID, so that the step still says what
// to look up; the step never guesses a URL, because a made-up address can
// lead the person to a page that is not the advisory.
func advisoryStep(rec feed.Record) string {
	if len(rec.Refs) > 0 {
		return "Read the advisory at " + rec.Refs[0] + ": it says which versions have the flaw and which version fixes it."
	}
	return "Look up the advisory of " + rec.ID + ": it says which versions have the flaw and which version fixes it."
}

// RotateNote is the step of a malicious package that may have run its install
// script on this Mac.
const RotateNote = "Rotate the secrets on this Mac, because install scripts can already have run."

// NotInstalled says that the lock file lists a package that npm has not put on
// disk, and gives the path where npm would have put it, relative to the folder
// of the lock file. Only a package of an npm lock file has such a folder: pnpm
// keeps its packages in a store and Yarn Plug'n'Play has no node_modules, so
// one folder cannot show that they are absent. The engine sets Installed only
// when the folder is known not to exist; a missing answer is not "absent"
// (doubt-means-not-sure), so it keeps the steps that assume an install.
func NotInstalled(c inventory.Component) (path string, ok bool) {
	if c.Dep == nil || c.Dep.Installed == nil || *c.Dep.Installed || toolOf(c) != ToolNPM {
		return "", false
	}
	if len(c.Dep.LockKeys) == 0 {
		return "", false
	}
	return c.Dep.LockKeys[0], true
}

// NotInstalledNote says that a package is not on disk now. The sentence stops
// at the fact: it never says that no install script ran, because Flare sees
// one folder and nothing of what ran before.
func NotInstalledNote(name, path string) string {
	return name + " is not installed in this folder: " + path + " does not exist."
}

// notInstalledRemoveStep says how to remove a package that is in the lock
// file only. A package that a parent brings in is removed by changing the
// parent, and one that is direct or not known to be indirect by changing the
// manifest.
func notInstalledRemoveStep(c inventory.Component) string {
	lock := "package-lock.json"
	if c.Dep != nil && c.Dep.LockFile != "" {
		lock = filepath.Base(c.Dep.LockFile)
	}
	d := c.Dep
	switch {
	case len(d.Chain) > 0:
		return "Remove the package that brings it in (" + d.Chain[0] + ") from package.json, and update " + lock + "."
	case d.DirectKnown && !d.Direct:
		return "Remove the package that brings it in from package.json, and update " + lock + "."
	}
	return "Remove it from " + lock + " and package.json."
}

// NoFixNote is the step for a package with no fix that is not a direct
// dependency, or "" when the package is direct or not known to be indirect: a
// person can remove that one, and the old words stay. An indirect package
// cannot be removed, so the note names what brings it in (ruling R178).
func NoFixNote(c inventory.Component, name string) string {
	d := c.Dep
	if d == nil || !d.DirectKnown || d.Direct || c.Kind != inventory.KindPackage {
		return ""
	}
	if toolOf(c) == ToolGo {
		note := name + " is an indirect module with no fix. "
		if module.CheckPath(c.Name) == nil {
			where := "the folder of go.mod"
			if _, rel := lockFolder(c); rel != "" {
				where = rel + ", the folder of go.mod"
			}
			note += "To see which module requires it, run go mod why -m '" + c.Name + "' in " + where + ". The command reads the module cache and can download modules. Then "
		} else {
			note += "Find the module that requires it. Then "
		}
		return note + "update or replace that module, or limit the use of the vulnerable code."
	}
	if len(d.Chain) > 0 {
		return name + " has no fix, and " + d.Chain[0] + " brings it in: update or replace " + d.Chain[0] + ", or limit its use."
	}
	return name + " has no fix. Update or replace the package that brings it in, or limit its use."
}

// AdvisoryIndirectNote is the why-here step for a check_advisory package that
// is not a direct dependency, or "" when the package is direct or not known
// to be indirect. It names the parent when the chain holds one, and states
// the doubt openly when Flare does not know which parent brings it in. For a
// Go module with no chain it gives the go mod why hint as prose only (never
// as a command), gated on module.CheckPath just like NoFixNote.
func AdvisoryIndirectNote(c inventory.Component, name string) string {
	d := c.Dep
	if d == nil || !d.DirectKnown || d.Direct || c.Kind != inventory.KindPackage {
		return ""
	}
	kind := "package"
	if toolOf(c) == ToolGo {
		kind = "module"
	}
	if len(d.Chain) > 0 {
		return name + " is an indirect " + kind + " brought in by " + d.Chain[0] + ". Flare cannot tell whether " + d.Chain[0] + " has moved off it."
	}
	note := name + " is an indirect " + kind + ", and Flare does not know which " + kind + " brings it in."
	if toolOf(c) == ToolGo && module.CheckPath(c.Name) == nil {
		where := "the folder of go.mod"
		if _, rel := lockFolder(c); rel != "" {
			where = rel + ", the folder of go.mod"
		}
		note += " To see which module requires it, run go mod why -m '" + c.Name + "' in " + where + ". The command reads the module cache and can download modules."
	}
	return note
}

// advisoryGoCallNote says what Flare knows about whether a Go module's
// vulnerable API is called on a check_advisory finding, or "" for any other
// component. Doubt is said when the Go call check gave no answer, so the
// person does not mistake a missing answer for proof either way.
func advisoryGoCallNote(c inventory.Component) string {
	if c.Kind != inventory.KindPackage || c.Ecosystem != "Go" || c.Dep == nil {
		return ""
	}
	if c.Name == "stdlib" || c.Name == "toolchain" {
		return ""
	}
	if c.Dep.GoCalled == nil {
		return "Flare does not know whether this code calls the vulnerable API."
	}
	if !*c.Dep.GoCalled {
		return "The Go call check found no call to the vulnerable API."
	}
	return "The Go call check found a call to the vulnerable API."
}

// hostProduct is the product ID of the app that ships the engine a component
// stands for, or "" for any other component.
func hostProduct(c inventory.Component) string {
	if c.App == nil {
		return ""
	}
	return c.App.HostProduct
}

// appName returns the name of an app as the person knows it: the name of its
// bundle without ".app", which is also the name that things.describe gives
// the thing of the app. A path that is not a bundle gives fallback, so the
// title never holds a folder name that is not the app.
func appName(c inventory.Component, fallback string) string {
	base := filepath.Base(c.Location.Path)
	if !strings.HasSuffix(base, ".app") || base == ".app" {
		return fallback
	}
	return strings.TrimSuffix(base, ".app")
}

// relaunchFixes reports whether a relaunch is enough (ruling R14): the
// running copy decided the match, and the version on disk is already at or
// above the fix. A disk copy that is still below the fix needs an update, and
// a version that cannot be compared is not shown to be fixed.
func relaunchFixes(m match.Match, fix match.Fix) bool {
	c := m.Component
	if c.App == nil || !c.App.UpdatePending || m.Version == c.Version {
		return false
	}
	cmp, err := version.Compare(fixEcosystem(c), c.Version, fix.Version)
	return err == nil && cmp >= 0
}

// sourceOr returns the raw identity the scanner saw (the formula or cask
// name), else the component name.
func sourceOr(c inventory.Component) string {
	if c.SourceID != "" {
		return c.SourceID
	}
	return c.Name
}

// imageOr returns the image reference, else the component name.
// imageTitle is the title of the fix of an image package, by the use of
// its image, so that an alert, the banner and the summary say what the
// entry of the Docker group that owns the finding says (rulings R555 and
// R562; the controller's ruling on Task 10). A pulled image in use gets a
// new copy of the same tag, a built one is built again (never pulled, which
// could fetch another image of that name), and an unused one is removed. An
// image used only to build, and one whose use is not proven (or a finding
// stored by an older build), keep the words of before: Flare cannot tell
// which fix fits. Only the title changes; the command stays empty.
func imageTitle(c inventory.Component) string {
	ref := imageOr(c)
	d := c.Docker
	switch {
	case d == nil:
	case d.Use == inventory.UseUnused:
		return "Remove " + ref + ", or pull a new copy before you use it"
	case d.Use != inventory.UseUsed:
	case d.Built:
		return "Rebuild " + ref
	default:
		return "Pull a new copy of " + ref
	}
	return "Rebuild " + ref + " on a newer tag"
}

func imageOr(c inventory.Component) string {
	if c.Location.ImageRef != "" {
		return c.Location.ImageRef
	}
	return c.Name
}

// The tools that write the lock files Flare reads (lockfiles.newScanner).
// bun.lock and bun.lockb are not read, so no component has them.
const (
	ToolNPM    = "npm"
	ToolPnpm   = "pnpm"
	ToolYarn   = "yarn"
	ToolUV     = "uv"
	ToolPoetry = "poetry"
	ToolPipenv = "pipenv"
	ToolPip    = "pip"
	ToolGo     = "go"
)

// toolOf names the tool of a dependency from the name of its lock file,
// because the ecosystem alone sent a pnpm repo to npm (live QA, 2026-11-06).
// With no lock file the ecosystem picks the tool, as it did before.
func toolOf(c inventory.Component) string {
	base := ""
	if c.Dep != nil && c.Dep.LockFile != "" {
		base = filepath.Base(c.Dep.LockFile)
	}
	switch base {
	case "package-lock.json", "npm-shrinkwrap.json":
		return ToolNPM
	case "pnpm-lock.yaml":
		return ToolPnpm
	case "yarn.lock":
		return ToolYarn
	case "uv.lock":
		return ToolUV
	case "poetry.lock":
		return ToolPoetry
	case "Pipfile.lock":
		return ToolPipenv
	case "go.mod":
		return ToolGo
	}
	// The same test as the requirements format of the lock file scan.
	if filepath.Ext(base) == ".txt" && strings.Contains(base, "requirements") {
		return ToolPip
	}
	switch c.Ecosystem {
	case "npm":
		return ToolNPM
	case "PyPI":
		return ToolPip
	case "Go":
		return ToolGo
	}
	return ""
}

// DepFix is the fix of one code dependency in parts. depFix joins the parts
// into the steps of one action; the repo plan (internal/things) combines the
// parts of many packages of one folder, so it needs them apart, and it takes
// every command from here so that it never makes a form of its own (rulings
// R148 to R150).
type DepFix struct {
	// Tool is the tool of the lock file (ToolNPM and the others), or "".
	Tool string
	// Folder is the absolute folder of the lock file, and Relative that
	// folder relative to the repo, "" at the repo root.
	Folder, Relative string
	// Command is the command of this package alone, "" when there is none.
	Command string
	// Refresh is set when Command refreshes the package inside the versions
	// that its parents allow, because it is not known to be direct.
	Refresh bool
	// Unsafe is set when the name or the version is not safe in a shell, so
	// Command is "" and the UnsafeNote step applies.
	Unsafe bool
	// Notes are the steps about this package alone, after the unsafe step.
	Notes []string
	// StaysOld is the step for a refreshed package that stays old, else "".
	StaysOld string
	// Pinned is set for an npm package that a parent holds at an old version:
	// the lock file says the range of the parent has no version at or above
	// the fix, so Command is "" and a note says what to do (ruling R179).
	// Refresh stays set, because the package is still not known to be direct.
	Pinned bool
	// HeldBy is the one package that holds a Pinned package at an old
	// version, when no other package and not the root package.json holds it.
	// The repo plan reads it to see whether an earlier step of the same
	// folder updates that parent (FixAfterParent). It is nil otherwise.
	HeldBy *inventory.Requirer
	// OverrideBlocked is set for a pnpm package whose override, in the lock
	// file, keeps out the fix: Command is "" and a note says to change the
	// override first. The package is in no override snippet, because its
	// override exists already (harness dry run 2, P2).
	OverrideBlocked bool
	// UnknownOverride is the note of an override that Flare cannot read as a
	// range, which is also in Notes, or "". FixAfterParent keeps it.
	UnknownOverride string
	// Lockstep is set when HeldBy asks for exactly its own version of the
	// package and is a direct dependency (isLockstep). Moving the holder to
	// the fix of the package then fixes the package too, which the repo plan
	// uses when its own steps move the holder (ruling R645).
	Lockstep bool
	// TryFirst are the packages that hold a Pinned package, each with the
	// refresh that stays inside its own range, for the repo plan to run
	// before the override (ruling R646). The root is not one of them, and
	// neither is a name that npm does not accept.
	TryFirst []Holder
	// Check is the optional check of a pip package, to run after the pin
	// change in the folder of the requirements file, else "" (ruling R176).
	Check string
}

// Holder is a package that holds another at an old version, with the command
// that refreshes it inside its own range. Direct is set when the chain of the
// held package starts with it, so a pnpm plan can keep the direct names in
// their own command (PnpmSplitNote).
type Holder struct {
	Name    string
	Command string
	Direct  bool
}

// GoLineNote is the note of a go get step. The repo plan uses it too.
const GoLineNote = GoLineNotePrefix + " If it does, raise the Go version of your Dockerfiles and CI to match."

// GoLineNotePrefix is the first sentence of the note. NameGoDockerfiles and
// GoLineNoteOf find the note by it, so a note that names files is still found.
const GoLineNotePrefix = "go get can raise the go line of go.mod."

// RunInStep is the step that names the folder to run a fix in, with the
// folder relative to the group of the finding (see groupRelative). The MCP
// layer calls it too, so that it compares the first step of an action with
// this sentence and never matches on free text. The repo plan names its
// folders in its own fields and does not use it.
func RunInStep(relative string) string {
	return "Run this in " + relative + "."
}

// groupRelative gives abs relative to the group of the component, the folder
// that the person works in: with a repo that is the home folder or above it,
// the repo is a folder that git does not accept, and a step relative to it
// would name "dev/<project>" while the action folder is already the project
// (agent dry run 3, P11). It is "" at the group root, and the absolute path
// when abs is outside the group, as the plan folder does (ruling R458). With
// no group the folder relative to the repo, repoRel, stays. The finding key
// is not touched: only a sentence changes.
func groupRelative(c inventory.Component, abs, repoRel string) string {
	group := c.Location.Group
	if group == "" || abs == "" {
		return repoRel
	}
	r, err := filepath.Rel(group, abs)
	switch {
	case err != nil || r == ".":
		return ""
	case r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)):
		return abs
	}
	return r
}

// RunInStepOf gives the absolute lock folder of a code dependency and the
// "Run this in" step that its action has for that folder, or "" and "" when
// the component has no lock folder or its folder is the group root, which
// gets no such step. The MCP layer compares the first step of an action with
// this step, so it never matches on free text.
func RunInStepOf(c inventory.Component) (folder, step string) {
	abs, repoRel := lockFolder(c)
	if abs == "" {
		return "", ""
	}
	rel := groupRelative(c, abs, repoRel)
	if rel == "" {
		return abs, ""
	}
	return abs, RunInStep(rel)
}

// UnsafeNote is the step of a package whose name or version is not safe to
// paste in a shell.
const UnsafeNote = "Flare gives no command, because the name or the version of this package has characters that are not safe to paste in a shell."

// depFix builds the fix of a code dependency: the command, the folder to run
// it in and the steps, from the parts that FixOfDep gives.
func depFix(c inventory.Component, pkg, fix string) (command, folder string, steps []string) {
	return depFixWith(c, pkg, fix, "")
}

// depFixWith is depFix with one more step, why, that comes right after the
// "Run this in" step: the person reads where to run the command, then why the
// version is not the lowest fix (R614). The "Run this in" step stays first,
// because the MCP layer drops it by position when the action has a folder.
func depFixWith(c inventory.Component, pkg, fix, why string) (command, folder string, steps []string) {
	p := FixOfDep(c, pkg, fix)
	steps = []string{}
	// With no command, the check is all that runs, so the check names its
	// folder and no "Run this in" step leads the pin note.
	checkOnly := p.Command == "" && p.Check != ""
	rel := groupRelative(c, p.Folder, p.Relative)
	if rel != "" && !checkOnly {
		steps = append(steps, RunInStep(rel))
	}
	if why != "" {
		steps = append(steps, why)
	}
	if p.Unsafe {
		steps = append(steps, UnsafeNote)
	}
	steps = append(steps, p.Notes...)
	if p.Check != "" {
		steps = append(steps, checkStep(rel, p.Check))
	}
	if p.StaysOld != "" {
		steps = append(steps, p.StaysOld)
	}
	if strings.HasPrefix(p.Command, "go get ") {
		// go get moves the go line of go.mod up when a module needs a newer
		// Go, and a Dockerfile or a CI file does not follow it (agent dry
		// run 3, P7). Flare cannot see the file, so this is a note.
		steps = append(steps, GoLineNote)
	}
	if c.Dep != nil && c.Dep.LockFile != "" {
		if filepath.Base(c.Dep.LockFile) == "go.mod" {
			// go.mod is not a lock file, and go get changes go.sum too.
			steps = append(steps, goCommitStep)
		} else {
			steps = append(steps, "Commit the updated lock file "+lockFileFrom(c, p.Folder, rel)+".")
		}
	}
	return p.Command, p.Folder, steps
}

// lockFileFrom names the lock file of c from the same base as the "Run this
// in" step: the group when the scan set one, else the repo, where the scan
// stores the lock file already. rel is the folder of that step, folder is
// the absolute lock folder, and a folder outside the group stays absolute.
func lockFileFrom(c inventory.Component, folder, rel string) string {
	if c.Location.Group == "" || folder == "" {
		return c.Dep.LockFile
	}
	return filepath.Join(rel, filepath.Base(c.Dep.LockFile))
}

// RaiseNote says why Flare moved a Go module above its own fix version: the
// fix version of another module of the same go.mod requires it (R641). It is
// "" for a fix that was not raised. The plan uses it too. The names are text
// of the feed and the module cache and go into this sentence only.
func RaiseNote(name string, fix match.Fix) string {
	if fix.NeededBy == "" || fix.Version == "" {
		return ""
	}
	to := "v" + strings.TrimPrefix(fix.Version, "v")
	note := fix.NeededBy + " v" + strings.TrimPrefix(fix.NeededByVersion, "v") + " needs " + name + " " + to +
		", so Flare moves " + name + " to " + to
	// The raised version was checked against the records of the module (R641),
	// and go get cannot work without it, so the flaws that it has are named.
	if len(fix.StillHas) > 0 {
		note += ", which has " + strings.Join(fix.StillHas, ", ")
	}
	return note + "."
}

// GoGetSetsNote is the step of a go get command for a module of a go.mod that
// has go get fixes for other modules too (R642). go get sets the exact version
// of a module, so a later go get can lower a module that an earlier one raised
// (it did this without an error in a test with Go 1.27). The note is only a
// hint, because Flare cannot see which modules the go get commands raise.
const GoGetSetsNote = "go get sets the exact version, so it can lower a module that another go get raised. When you are done, check that go.mod has each module at its fix version or higher."

// GoGetNamesNote is the step of a go get command that names several modules
// (R642). A fix version may need a newer version of another module that the
// command names; go get then stops with a message and changes nothing.
const GoGetNamesNote = "If go get says that a module requires another module at a newer version, use that newer version in the command in place of the older one."

const goCommitStep = "Commit go.mod and go.sum."

// noteGoGetSiblings adds GoGetSetsNote to the go get action of each module of
// a go.mod that has go get fixes for at least two modules (R642). An action
// is built from one match and cannot see its siblings, and Build is the place
// that holds every finding. The note goes before the "Commit" step, which
// stays last. A finding with no go get command, or a hidden one, neither gets
// the note nor counts as a sibling.
func noteGoGetSiblings(fs []Finding) {
	modules := map[string]map[string]bool{}
	for _, f := range fs {
		if folder, ok := goGetFolder(f); ok {
			if modules[folder] == nil {
				modules[folder] = map[string]bool{}
			}
			modules[folder][f.Component.Name] = true
		}
	}
	for i := range fs {
		folder, ok := goGetFolder(fs[i])
		if !ok || len(modules[folder]) < 2 {
			continue
		}
		steps := slices.Clone(fs[i].Action.Steps)
		at := slices.Index(steps, goCommitStep)
		if at < 0 {
			at = len(steps)
		}
		fs[i].Action.Steps = slices.Insert(steps, at, GoGetSetsNote)
	}
}

// goGetFolder gives the lock folder of a finding whose action is a go get
// command, and false for any other finding.
func goGetFolder(f Finding) (string, bool) {
	if f.Tier == Hidden || !strings.HasPrefix(f.Action.Command, "go get ") {
		return "", false
	}
	abs, _ := lockFolder(f.Component)
	return abs, abs != ""
}

// targetNote is the step that says why the target of a fix is above the
// lowest version that fixes the flaw, or why it still has a flaw (R614). It
// is "" when the walk changed nothing. The record IDs are text of the feed and
// go into this sentence only, never into a command.
func targetNote(name string, t *match.Target, fix match.Fix) string {
	// WithTarget applied the target only when the fix is the one that the
	// target was made for, and then Lowest or StillHas is set.
	if t == nil || (fix.Lowest == "" && len(fix.StillHas) == 0) {
		return ""
	}
	// A target that the engine raised for a Go module (R641) was checked
	// once, by the engine, and the raise sentence names what it found; the
	// sentences about the walk stop at the versions that the walk left, and
	// the raise sentence follows them.
	raise := RaiseNote(name, fix)
	if raise != "" && len(t.Passed) == 0 {
		return raise
	}
	var steps []string
	for _, p := range t.Passed {
		steps = append(steps, p.Version+" has "+strings.Join(p.IDs, ", "))
	}
	var b strings.Builder
	b.WriteString(name + " " + t.From + " fixes this flaw")
	if len(steps) > 0 {
		b.WriteString(", but " + strings.Join(steps, "; ") + ".")
	} else {
		b.WriteString(", but it still has " + strings.Join(t.StillHas, ", ") + ".")
	}
	switch {
	case raise != "":
		b.WriteString(" " + raise)
	case len(t.StillHas) == 0:
		b.WriteString(" " + t.Version + " has no known flaw of " + name + ".")
	case t.Blocked != nil:
		b.WriteString(" Flare did not move to " + t.Blocked.Version + ", which has " + strings.Join(t.Blocked.IDs, ", ") + ".")
	case len(steps) > 0:
		b.WriteString(" " + t.Version + " still has " + strings.Join(t.StillHas, ", ") + ", and Flare cannot move past it.")
	default:
		b.WriteString(" Flare cannot move past it.")
	}
	return b.String()
}

// FixOfDep gives the fix of a code dependency in parts. Only a direct
// dependency gets a command that sets its version, and no command may write
// a manifest section that the scan cannot see. Any other dependency gets the
// command that refreshes it inside the versions its parents allow, because a
// command that adds it to the manifest would make it a new direct dependency
// on a guess (doubt-means-not-sure); a step then says what to do when that
// is not enough. Go has no such split: go get sets the version of an
// indirect module too. A requirements file gets no command at all: the pin
// in the file is the fix, and pip install -r of the file is only an optional
// check (ruling R176). Every command puts the package in single quotes, and
// a name or version with a character that is not safe there gives no
// command at all (safeForShell).
func FixOfDep(c inventory.Component, pkg, fix string) DepFix {
	d := inventory.DepInfo{}
	if c.Dep != nil {
		d = *c.Dep
	}
	tool := toolOf(c)
	direct := d.DirectKnown && d.Direct
	safe := tool == "" || safeForShell(tool, pkg, fix)
	p := DepFix{Tool: tool, Unsafe: !safe, Notes: []string{}}
	p.Folder, p.Relative = lockFolder(c)
	ov := overrideEffect(tool, d, pkg, c.Version, fix, safe, direct)
	// When the package is unsafe, the command is "" and UnsafeNote leaves
	// out the name. The title and the other steps still name the package, and
	// the repo plan puts the name in front of UnsafeNote, because its package
	// row shows the name anyway: all of these are text to read, never a
	// command to paste.
	lock := "the lock file"
	if d.LockFile != "" {
		lock = filepath.Base(d.LockFile)
	}
	switch {
	case tool == ToolGo || tool == "":
		p.Command = directCommand(tool, d, pkg, fix)
		if c.Ecosystem == "Go" && v0MinorChange(c.Version, fix) {
			p.Notes = append(p.Notes, V0Note(pkg))
		}
	case tool == ToolPip && d.LockFile != "":
		// A requirements file pins every package, so the pin in the file is
		// the fix. A pip install of the package would leave the file as it
		// was, and outside a virtual environment it changes the Python of
		// this Mac or fails on Homebrew Python (ruling R176), so there is no
		// command. The check installs the changed file; it holds no package
		// name, so an odd name is not unsafe here.
		p.Notes = append(p.Notes, "Change the pin of "+pkg+" in "+d.LockFile+" to "+pkg+"=="+fix+".")
		p.Check = pipCheck(d.LockFile)
		p.Unsafe = false
	case tool == ToolPip:
		// With no lock file there is no pin to change, so the install stays.
		p.Command = directCommand(tool, d, pkg, fix)
	case direct:
		p.Command = directCommand(tool, d, pkg, fix)
		if tool == ToolUV || tool == ToolPoetry {
			// The command stays inside the constraint in pyproject.toml, because
			// the scan cannot tell which table of the file holds the package.
			p.Notes = append(p.Notes, "If "+lock+" still has an older version, raise the constraint of "+pkg+" in pyproject.toml to >="+fix+".")
		}
	default:
		p.Refresh = true
		p.Command = refreshCommand(tool, d, pkg)
		pin := ""
		if (tool == ToolNPM || tool == ToolPnpm) && safe {
			pin = pinNote(tool, d, pkg, c.Version, fix, lock)
		}
		if pin == "" && tool == ToolPnpm && safe && d.DirectKnown && !d.Direct {
			// Only a package that is known to be indirect has a parent that
			// holds it; for an unknown one the note below says to try the
			// direct command too.
			pin = pnpmMajorNote(d, pkg, c.Version, fix)
		}
		if pin != "" {
			// A refresh stays inside the range of the parent, so it does
			// nothing here, and the note says why in place of the generic
			// "stays old" step.
			p.Pinned, p.Command = true, ""
			p.Notes = append(p.Notes, pin)
			pins := pinnedBy(tool, d, fix)
			if len(pins) == 1 && !pins[0].Root {
				p.HeldBy = &pins[0]
				p.Lockstep = isLockstep(d, pins[0], c.Version, fix)
			}
			for _, h := range pins {
				if !h.Root && npmNameRe.MatchString(h.Name) {
					p.TryFirst = append(p.TryFirst, Holder{Name: h.Name, Command: refreshCommand(tool, d, h.Name),
						Direct: len(d.Chain) > 0 && d.Chain[0] == h.Name})
				}
			}
		}
		if !d.DirectKnown && safe && !p.Pinned && ov.effect != overrideBlocks {
			if alt := directCommand(tool, d, pkg, fix); alt != "" && alt != p.Command {
				p.Notes = append(p.Notes, "Flare cannot tell whether "+manifestOf(tool)+" lists "+pkg+". If it does, run "+alt+" instead.")
			}
		}
		if !p.Pinned {
			p.StaysOld = indirectStep(tool, d, pkg, fix, lock, p.Command == "" || !safe)
		}
	}
	switch ov.effect {
	case overrideBlocks:
		// Run as it is, the command leaves the old copy next to the new one,
		// and a person who pastes only the command gets that lock file. The
		// note carries the command for after the override. A package that a
		// parent holds is no longer held in the plan: the override keeps it
		// out whatever the parent does, so no refresh after the parent and no
		// second override row are right for it.
		after := directCommand(tool, d, pkg, fix)
		if !direct {
			after = refreshCommand(tool, d, pkg)
		}
		p.Notes = []string{overrideNote(d, ov, pkg, fix, lock, after)}
		p.Command, p.StaysOld, p.OverrideBlocked = "", "", true
		p.Pinned, p.HeldBy, p.Lockstep, p.TryFirst = false, nil, false, nil
	case overrideUnknown:
		p.UnknownOverride = overrideNote(d, ov, pkg, fix, lock, p.Command)
		p.Notes = append(p.Notes, p.UnknownOverride)
	}
	if !safe {
		p.Command = ""
	}
	return p
}

// The effect of an override of the pnpm lock file on a fix.
const (
	overrideNone    = iota // no override applies, or the tool has none in its lock file
	overrideBlocks         // the override is a range that keeps out the fix
	overrideUnknown        // an override names the package, but Flare cannot read its key or value as a range
)

// overrideHit is the entry of the overrides map that decides, with its effect.
type overrideHit struct {
	entry     inventory.Override
	effect    int
	unreadKey bool
}

// overrideEffect says what the overrides that the pnpm lock file records for
// a package do to a fix. Only pnpm records its overrides in the lock file;
// package-lock.json has no such map, so npm keeps its behavior. The data is
// not under Flare's control, so an entry counts only when its key and value
// are short and printable, and nothing goes into a sentence or a command from
// an unsafe package. The entries come with the ranged keys first, and the
// first that applies decides:
//   - a plain name applies to every copy;
//   - a key with a range applies when the installed version is inside it, or
//     equals the value (an override that Flare's own snippet wrote put the
//     package there, at a version outside the key range, and it keeps the
//     package there for every later fix);
//   - a key that Flare cannot read as a range may apply, so it is an unknown
//     override unless another entry decides.
//
// An entry whose value reaches the fix changes nothing. One whose value does
// not reach it blocks, except for a direct package and a key with a range
// that the fix is outside of: pnpm update of the direct package rewrites the
// range that it asks for, and that range no longer meets the key, so the
// command works. A plain name always blocks. A value that is not a range
// (npm:, link:, file:) is unknown: nothing is hidden on doubt, and the
// command stays with a note (doubt-means-not-sure).
func overrideEffect(tool string, d inventory.DepInfo, pkg, installed, fix string, safe, direct bool) overrideHit {
	var unknown *overrideHit
	if tool != ToolPnpm || !safe {
		return overrideHit{}
	}
	for _, e := range d.Overrides {
		if e.Value == "" || len(e.Value) > 256 || len(e.Range) > 256 || !printable(e.Value) || !printable(e.Range) {
			continue
		}
		if e.Range != "" {
			holds, known := npmRangeHolds(e.Range, installed)
			switch {
			case installed == e.Value:
				// The override put the package here.
			case !known:
				if unknown == nil {
					unknown = &overrideHit{entry: e, effect: overrideUnknown, unreadKey: true}
				}
				continue
			case !holds:
				continue
			}
		}
		reaches, known := npmRangeReaches(e.Value, fix)
		switch {
		case !known:
			if unknown == nil {
				unknown = &overrideHit{entry: e, effect: overrideUnknown}
			}
			continue
		case reaches:
			if unknown == nil {
				return overrideHit{}
			}
			// The doubt of an earlier entry stays: only a later entry that
			// blocks changes it.
			continue
		}
		if direct && e.Range != "" {
			if fixHolds, fixKnown := npmRangeHolds(e.Range, fix); fixKnown && !fixHolds {
				// The update of the direct package leaves this key, but a
				// later entry can still hold the package.
				continue
			}
		}
		return overrideHit{entry: e, effect: overrideBlocks}
	}
	if unknown != nil {
		return *unknown
	}
	return overrideHit{}
}

// overrideTextRe is the text of an override that goes into a note as it is:
// no space, no quote and none of the characters that a shell reads as syntax
// (semicolon, ampersand, pipe, angle brackets, parentheses, dollar, backtick,
// backslash, exclamation mark), so that no text of a lock file can read as a
// second command next to the command of the note. It holds an exact version,
// an alias or a link such as npm:x@1, file:../x or workspace:*, and a tag.
var overrideTextRe = regexp.MustCompile(`^[A-Za-z0-9@*][A-Za-z0-9._/@:+~^*-]*$`)

// overrideShown says whether the text of a key range or a value can go into a
// note: it is a range that Flare reads (comparators of digits and x, which
// have no other character than the operators and spaces), or it matches
// overrideTextRe. Any other text is left out of the sentence.
func overrideShown(s string) bool {
	if overrideTextRe.MatchString(s) {
		return true
	}
	for _, alt := range strings.Split(s, "||") {
		if _, ok := parseNpmAlt(alt); !ok {
			return false
		}
	}
	return true
}

// overrideNote is the note of a pnpm package that an override of the lock
// file concerns. A blocking override gives the command after the change, as a
// sentence and never as the command of the action. The command has passed
// safeForShell with the name and the version, as every command has. For a
// note about an override that Flare cannot read, command is the command of
// the action, or "" when it has none. The range and the value of the entry
// are text of the lock file: one that overrideShown does not accept is left
// out, and the note says so.
func overrideNote(d inventory.DepInfo, ov overrideHit, pkg, fix, lock, command string) string {
	key := OverrideKey(ToolPnpm, d.Workspace)
	subject := "The overrides of this project set " + pkg
	if ov.entry.Range != "" {
		if overrideShown(ov.entry.Range) {
			subject += " (" + ov.entry.Range + ")"
		} else {
			subject += " (under a key that Flare does not print)"
		}
	}
	if overrideShown(ov.entry.Value) {
		subject += " to " + ov.entry.Value
	} else {
		subject += " to a value that Flare does not print"
	}
	if ov.effect == overrideBlocks {
		return subject + ", which keeps out " + fix +
			". Change that override (" + key + ") to " + fix + " or later first, then run " + command + "."
	}
	why := ", which Flare cannot read as a range."
	if ov.unreadKey {
		why = ", and Flare cannot read the key as a range to tell whether it applies."
	}
	if command == "" {
		return subject + why + " Check that override (" + key + ")."
	}
	return subject + why + " If " + lock + " still has an older version after the command, check that override (" + key + ")."
}

// FixAfterParent gives the fix of an npm package that one parent holds at an
// old version (DepFix.HeldBy), for a plan whose earlier step of the same
// folder updates that parent to parentTo (agent dry run, T5). The new parent
// can allow the fix, so the package gets its refresh command, to run after
// that step, and a note that says so; the override is only for a lock file
// that still has the old version after it. Flare cannot see the range of the
// new parent, so the note does not promise that the refresh moves it. A
// package with no HeldBy gets the fix of FixOfDep as it is.
func FixAfterParent(c inventory.Component, pkg, fix, parentTo string) DepFix {
	p := FixOfDep(c, pkg, fix)
	if p.HeldBy == nil || c.Dep == nil {
		return p
	}
	lock := "the lock file"
	if c.Dep.LockFile != "" {
		lock = filepath.Base(c.Dep.LockFile)
	}
	p.Pinned, p.Lockstep, p.TryFirst = false, false, nil
	p.Command = refreshCommand(p.Tool, *c.Dep, pkg)
	p.Notes = []string{afterParentNote(p.Tool, c.Dep.Workspace, *p.HeldBy, pkg, c.Version, fix, lock, parentTo)}
	if p.UnknownOverride != "" {
		p.Notes = append(p.Notes, p.UnknownOverride)
	}
	return p
}

// V0Note is the note of a Go module that moves between two v0 minors. It uses
// a period, not a colon, so that a joined note of several packages has one
// colon, the one after the names.
func V0Note(pkg string) string {
	return pkg + " is a v0 module. Go promises no compatibility before v1, so this update can change how it works. Run your tests after it."
}

// v0MinorChange says whether a Go module moves between two v0 minors. The
// version package keeps both in one line, but Go promises no compatibility
// before v1, so such a jump can still break code. A patch-only change, a
// change to v1 and a version that cannot be read give false.
func v0MinorChange(installed, fix string) bool {
	a, b := semver.MajorMinor(goSemver(installed)), semver.MajorMinor(goSemver(fix))
	return a != "" && b != "" && semver.Major(a) == "v0" && semver.Major(b) == "v0" && a != b
}

// goSemver gives a Go module version the "v" that x/mod/semver needs.
func goSemver(v string) string {
	if strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

// pipCheck is the optional check of a requirements file: pip install -r of
// its base name, run in its folder after the pin change. It is "" when the
// name is not safe in single quotes, because the name comes from the disk
// and the person pastes the check into a shell.
func pipCheck(lockFile string) string {
	base := filepath.Base(lockFile)
	if !SafeInQuotes(base) {
		return ""
	}
	return "pip install -r '" + base + "'"
}

// SafeInQuotes reports whether s can go inside single quotes as it is. It is
// the one rule for a value from the disk or from Docker that a command puts
// in single quotes. A quote would end the quoted text, and a control
// character (a line end, an escape) can run a line early or change the
// terminal, so either makes it unsafe. A name that starts with "-" is safe
// here, because it follows an option such as -r as its value.
func SafeInQuotes(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return r == '\'' || unicode.IsControl(r) })
}

// checkStep is the step of a finding that has an optional check: the check
// comes after the change and runs in the virtual environment of the project,
// because pip outside one changes the Python of this Mac (ruling R176). rel
// is the folder of the check relative to the repo, "" at the repo root.
func checkStep(rel, check string) string {
	if rel != "" {
		check = "in " + rel + ", " + check
	}
	return "Optional check, after the change, in the virtual environment of this project: " + check + "."
}

// npmNameRe is the npm package name rule (an optional @scope/ and a name of
// URL-safe characters), except that a name may not start with "-", "." or
// "_", so that no name reads as an option. Old packages may have capitals.
var npmNameRe = regexp.MustCompile(`^(@[A-Za-z0-9][A-Za-z0-9._~-]*/)?[A-Za-z0-9][A-Za-z0-9._~-]*$`)

// pep508NameRe is the PEP 508 rule for a Python distribution name.
var pep508NameRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`)

// versionRe allows the characters of npm, PEP 440 (with the "!" of an epoch)
// and Go versions. Inside single quotes none of them means anything to the
// shell, and a version that starts with a letter or digit is never an option.
var versionRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+!-]*$`)

// safeForShell reports whether the name and version can go into a command
// in single quotes. The data comes from lock files and the feed, which Flare
// does not control, and the person pastes the command into a shell.
func safeForShell(tool, pkg, fix string) bool {
	if !versionRe.MatchString(strings.TrimPrefix(fix, "v")) {
		return false
	}
	switch tool {
	case ToolNPM, ToolPnpm, ToolYarn:
		return npmNameRe.MatchString(pkg)
	case ToolUV, ToolPoetry, ToolPipenv, ToolPip:
		return pep508NameRe.MatchString(pkg)
	case ToolGo:
		return module.CheckPath(pkg) == nil
	}
	return false
}

// directCommand moves a direct dependency to the fixed version with its
// tool. No command may move the package to another manifest section.
// Sources:
//   - npm: https://docs.npmjs.com/cli/v10/commands/npm-install and
//     https://docs.npmjs.com/cli/v10/using-npm/config#save-prod (--save-prod
//     is needed to move a package out of devDependencies, so a plain install
//     keeps it in its section)
//   - pnpm: https://pnpm.io/cli/update ("pnpm up foo@2"; the new version is
//     written back to the declared range, so the dependency stays where it is)
//   - Yarn 1: https://classic.yarnpkg.com/en/docs/cli/upgrade ("yarn upgrade
//     [package]@[version]" also changes the reference in package.json)
//   - Yarn 2 and later: https://yarnpkg.com/cli/up ("yarn up lodash@1.2.3")
//   - Yarn of unknown version: https://yarnpkg.com/cli/add and
//     https://classic.yarnpkg.com/en/docs/cli/add; both versions have yarn add
//   - uv: https://docs.astral.sh/uv/concepts/projects/sync/
//     (uv lock --upgrade-package <package>==<version>; it stays inside the
//     constraints of the project and writes no table of pyproject.toml)
//   - poetry: https://python-poetry.org/docs/cli/ (poetry update does not
//     modify pyproject.toml)
//   - pipenv: https://pipenv.pypa.io/en/latest/commands.html
//     (pipenv install "requests>=2.20.0"; pipenv install pytest --dev).
//     The option follows the Pipfile section (DevSection), not Dev: a dev
//     package that a runtime package needs is in "default" of Pipfile.lock.
//   - go: https://go.dev/ref/mod#go-get (go get golang.org/x/text@v0.3.2)
func directCommand(tool string, d inventory.DepInfo, pkg, fix string) string {
	switch tool {
	case ToolNPM:
		return "npm install '" + pkg + "@" + fix + "'"
	case ToolPnpm:
		// In a workspace the importer that lists the package can be a member
		// and not the root, and the command runs at the root, so it runs in
		// every member (https://pnpm.io/cli/update: "pnpm --recursive update
		// typescript@latest"). A member that does not list the package is
		// left as it is, because pnpm update adds no dependency.
		if d.Workspace {
			return "pnpm update -r '" + pkg + "@" + fix + "'"
		}
		return "pnpm update '" + pkg + "@" + fix + "'"
	case ToolYarn:
		switch d.Yarn {
		case inventory.YarnClassic:
			return "yarn upgrade '" + pkg + "@" + fix + "'"
		case inventory.YarnBerry:
			return "yarn up '" + pkg + "@" + fix + "'"
		}
		return "yarn add '" + pkg + "@" + fix + "'"
	case ToolUV:
		return "uv lock --upgrade-package '" + pkg + "==" + fix + "'"
	case ToolPoetry:
		return "poetry update '" + pkg + "'"
	case ToolPipenv:
		if d.DevSection {
			return "pipenv install --dev '" + pkg + ">=" + fix + "'"
		}
		return "pipenv install '" + pkg + ">=" + fix + "'"
	case ToolPip:
		return "pip install '" + pkg + ">=" + fix + "'"
	case ToolGo:
		return "go get '" + pkg + "@v" + strings.TrimPrefix(fix, "v") + "'"
	}
	return ""
}

// refreshCommand updates a package that is not known to be direct inside the
// versions that its parents allow, without adding it to the manifest. Yarn 1
// has no documented command for an indirect package, the version of a
// yarn.lock may be unknown, and pipenv update writes the package into the
// Pipfile, so then it is "" and the step says what to do. Sources:
//   - npm: https://docs.npmjs.com/cli/v10/commands/npm-update (npm update
//     does not change package.json by default)
//   - pnpm: https://pnpm.io/cli/update (a name with no version; --depth is
//     Infinity by default, so indirect packages are updated too; -r runs it
//     in every workspace member, where a package without a root entry may be.
//     -r "runs update in all subdirectories with a package.json", so it is
//     used only in a workspace: in a plain repo it would also update nested
//     projects of their own.)
//   - Yarn 2 and later: https://yarnpkg.com/cli/up (-R resolves the ranges
//     again and does not touch the manifests)
//   - uv: https://docs.astral.sh/uv/concepts/projects/sync/
//     (uv lock --upgrade-package <package>)
//   - poetry: https://python-poetry.org/docs/cli/ (poetry update does not
//     modify pyproject.toml)
func refreshCommand(tool string, d inventory.DepInfo, pkg string) string {
	switch tool {
	case ToolNPM:
		return "npm update '" + pkg + "'"
	case ToolPnpm:
		if d.Workspace {
			return "pnpm update -r '" + pkg + "'"
		}
		return "pnpm update '" + pkg + "'"
	case ToolYarn:
		if d.Yarn == inventory.YarnBerry {
			return "yarn up -R '" + pkg + "'"
		}
	case ToolUV:
		return "uv lock --upgrade-package '" + pkg + "'"
	case ToolPoetry:
		return "poetry update '" + pkg + "'"
	}
	return ""
}

// indirectStep says what to do when the refresh cannot reach the fix: the
// parents allow only older versions. It names the package that brings it in
// when the chain is known (only npm lock files give one), and the override
// key of the tool, where the tool has one. Sources of the keys:
//   - npm: https://docs.npmjs.com/cli/v10/configuring-npm/package-json#overrides
//   - pnpm: https://pnpm.io/settings/dependency-resolution (overrides in
//     pnpm-workspace.yaml; older pnpm read pnpm.overrides in package.json)
//   - Yarn: https://classic.yarnpkg.com/en/docs/selective-version-resolutions
//     and https://yarnpkg.com/configuration/manifest#resolutions
//   - uv: https://docs.astral.sh/uv/concepts/resolution/#dependency-overrides
//   - pipenv lock relocks every Pipfile specifier:
//     https://pipenv.pypa.io/en/latest/commands.html
//
// poetry and pipenv have no override, so the step names only the parent.
// With no command, the yarn step is the fix itself.
func indirectStep(tool string, d inventory.DepInfo, pkg, fix, lock string, noCommand bool) string {
	parent := "the package that brings it in"
	if len(d.Chain) > 0 {
		parent += " (" + d.Chain[0] + ")"
	}
	if tool == ToolPipenv {
		return "Run pipenv lock to refresh Pipfile.lock inside the Pipfile ranges. It refreshes every package. If " + pkg + " stays old, update " + parent + "."
	}
	override := OverrideKey(tool, d.Workspace)
	if noCommand && tool == ToolYarn {
		return "Update " + parent + ", or set " + pkg + " to " + fix + " or later in " + override + " and run yarn install."
	}
	if override == "" {
		return "If " + lock + " still has an older version, update " + parent + "."
	}
	return "If " + lock + " still has an older version, update " + parent + ", or set " + pkg + " to " + fix + " or later in " + override + "."
}

// OverrideKey names the override key of a tool and the file that holds it,
// or "" for a tool with none (the sources are those of indirectStep). A pnpm
// project with no workspace has no pnpm-workspace.yaml, so its override goes
// in package.json; workspace is DepInfo.Workspace (agent dry run 3, P4; this
// changes ruling R150, which named pnpm-workspace.yaml for every pnpm
// project). The repo plan uses this function too, so that the steps of an
// action and the override snippet of the plan name one file.
func OverrideKey(tool string, workspace bool) string {
	switch tool {
	case ToolNPM:
		return `"overrides" in package.json`
	case ToolPnpm:
		if !workspace {
			return `"pnpm.overrides" in package.json`
		}
		return `"overrides" in pnpm-workspace.yaml ("pnpm.overrides" in package.json for an older pnpm)`
	case ToolYarn:
		return `"resolutions" in package.json`
	case ToolUV:
		return `"override-dependencies" in [tool.uv] of pyproject.toml`
	}
	return ""
}

// manifestOf names the file that lists the direct dependencies for a tool.
func manifestOf(tool string) string {
	switch tool {
	case ToolUV, ToolPoetry:
		return "pyproject.toml"
	case ToolPipenv:
		return "Pipfile"
	}
	return "package.json"
}

// lockFolder returns the absolute folder of the lock file of a dependency,
// and that folder relative to the repo when it is not the repo root. The
// lock file scan stores LockFile relative to the repo, or absolute when it
// cannot make it relative, so both forms are read, as locationOf does.
func lockFolder(c inventory.Component) (abs, rel string) {
	if c.Dep == nil || c.Dep.LockFile == "" {
		return "", ""
	}
	lock, repo := c.Dep.LockFile, c.Location.Repo
	if !filepath.IsAbs(lock) {
		if repo == "" {
			return "", ""
		}
		lock = filepath.Join(repo, lock)
	}
	abs = filepath.Dir(lock)
	if repo != "" {
		if r, err := filepath.Rel(repo, abs); err == nil && r != "." && !strings.HasPrefix(r, "..") {
			rel = r
		}
	}
	return abs, rel
}

// osProduct names the product of an OS component the way the person knows it.
func osProduct(name string) string {
	if strings.EqualFold(name, "safari") {
		return "Safari"
	}
	return "macOS"
}

func osTitle(product, fixVersion string) string {
	return fmt.Sprintf("Update %s to %s", product, fixVersion)
}

// groupKey is what makes findings one action: the same step, with the same title, on the same
// thing in the same place. A finding with a fix leaves the title and the fix
// out and gives the installed version and the line of its fix instead, so
// that one update of one copy is one action (lineOf).
type groupKey struct{ typ, title, name, location, fix, version, line string }

// otherLine is the line of every fix in a higher major than the installed
// version: those fixes are one bigger step, whatever major each one names.
const otherLine = "\x00other"

// lineOf returns the line of the fix of f for the group key: otherLine for a
// fix in a higher major, else the major of the fix. A fix whose major cannot
// be read is its own line, so that no two fixes are joined on a guess.
func lineOf(f Finding) string {
	// A toolchain is removed once, after its lines are raised to the highest
	// fix, whatever Go line each fix is in (runtimeAction).
	if r := f.Component.Runtime; r != nil && r.Manager == managerGoToolchain {
		return "\x00toolchain"
	}
	if f.Fix.OtherMajor {
		return otherLine
	}
	m, err := version.Major(fixEcosystem(f.Component), f.Fix.Version)
	if err != nil {
		return "\x00fix " + f.Fix.Version
	}
	return m
}

// Group collects findings into actions (main design 7.3): 40 CVEs in one
// image with the same rebuild are one action, and so are the flaws of one
// package copy that one update fixes, with the action of the highest fix
// (agent dry run, T2). A group takes the highest tier
// of its findings. Hidden findings make no group. The order is tier, then
// KEV or a vendor note first (ruling R69), then exposed, then severity, then the highest EPSS, then name.
func Group(fs []Finding) []ActionGroup {
	type agg struct {
		g       ActionGroup
		kev     bool // KEV or a vendor note
		exposed bool
		sev     int
		epss    float64
		name    string
	}
	// keyOf gives the group key of f, whether the highest fix of the group
	// gives its action, and whether the key joins the fixes of one line.
	keyOf := func(f Finding) (k groupKey, highestWins, line bool) {
		k = groupKey{typ: f.Action.Type, title: f.Action.Title, name: f.Component.Name, location: locationOf(f.Component), fix: f.Fix.Version}
		// A last_affected finding has no fix version, and its action names
		// the bound, so the bound is part of the key: two bounds in one group
		// would give both flaws the action of the first (ruling R489).
		if f.Fix.LastAffected != "" {
			k.fix = "\x00last_affected " + f.Fix.LastAffected
		}
		switch host := hostProduct(f.Component); {
		case f.Action.Type == ActionUpdateOS:
			// Each release of one OS component has its own fix, but the person
			// does one update that covers them all: the highest fix. So the
			// fix and the title stay out of the key.
			k.title, k.fix = "", ""
			highestWins = true
		case host != "" && f.Action.Type == ActionUpdateApp:
			// The engine of a host browser is fixed by one update of the host
			// (ruling R60), and its title names no version, so each Chrome or
			// Firefox fix would otherwise make its own "Check <App> for an
			// update" group (ruling R66). The host's own findings name an app
			// version in their title, so they stay a group of their own.
			k.name, k.fix = host, ""
		case f.Fix.Version != "":
			// One update of one copy to the highest fix of its line fixes
			// every flaw of that line, so they are one action, not one for each
			// fix (agent dry run, T2). The fixes in a higher major are one
			// bigger step together. The title names the fix, so it stays out
			// of the key too; a finding with no fix keeps its title, because
			// two no-fix titles say two different things to do.
			k.title, k.fix = "", ""
			k.version, k.line = f.Component.Version, lineOf(f)
			highestWins, line = true, true
		}
		return k, highestWins, line
	}
	// A line whose fixes cannot all be compared with each other would keep
	// the first fix as the highest (higherFix), and the action could name a
	// lower fix than one of its flaws needs: "1.1.1za" and "1.1.1zg", or
	// "1.1.1" and "1.1.1zg". An app version has no major, so every fix
	// of one app is one line. Such a line is split by fix version, so that
	// no two fixes are joined on a guess (ruling R473).
	lineFixes := map[groupKey][]Finding{}
	for _, f := range fs {
		if k, _, line := keyOf(f); f.Tier != Hidden && line {
			lineFixes[k] = append(lineFixes[k], f)
		}
	}
	split := map[groupKey]bool{}
	for k, lfs := range lineFixes {
		split[k] = !fixesCompare(lfs)
	}

	byKey := map[groupKey]*agg{}
	highest := map[groupKey]Finding{}
	for _, f := range fs {
		if f.Tier == Hidden {
			continue
		}
		k, highestWins, _ := keyOf(f)
		if split[k] {
			k.fix = f.Fix.Version
		}
		a, ok := byKey[k]
		if !ok {
			a = &agg{g: ActionGroup{Action: f.Action, Tier: f.Tier}, name: k.name}
			byKey[k] = a
		}
		if highestWins && higherFix(f, highest[k]) {
			highest[k] = f
			if f.Component.Kind == inventory.KindOS {
				a.g.Action.Title = osTitle(osProduct(f.Component.Name), f.Fix.Version)
			} else {
				// The whole action of the highest fix, so that the title and
				// the command name the same version.
				a.g.Action = f.Action
			}
		}
		a.g.FindingKeys = append(a.g.FindingKeys, f.Key)
		if tierRank[f.Tier] > tierRank[a.g.Tier] {
			a.g.Tier = f.Tier
		}
		a.kev = a.kev || Exploited(FactsOf(f))
		a.exposed = a.exposed || f.Exposed
		a.sev = max(a.sev, rankOf(f.Severity.Level))
		a.epss = max(a.epss, f.EPSS)
	}

	aggs := make([]*agg, 0, len(byKey))
	for _, a := range byKey {
		sort.Strings(a.g.FindingKeys)
		aggs = append(aggs, a)
	}
	sort.Slice(aggs, func(i, j int) bool {
		a, b := aggs[i], aggs[j]
		switch {
		case a.g.Tier != b.g.Tier:
			return tierRank[a.g.Tier] > tierRank[b.g.Tier]
		case a.kev != b.kev:
			return a.kev
		case a.exposed != b.exposed:
			return a.exposed
		case a.sev != b.sev:
			return a.sev > b.sev
		case a.epss != b.epss:
			return a.epss > b.epss
		case a.name != b.name:
			return a.name < b.name
		}
		// The first key is unique to a group, so the order is total.
		return a.g.FindingKeys[0] < b.g.FindingKeys[0]
	})

	out := make([]ActionGroup, len(aggs))
	for i, a := range aggs {
		out[i] = a.g
	}
	return out
}

// fixesCompare reports whether every two different fixes of fs can be
// compared, so that one of them is surely the highest. The findings of one
// line share a component, so they share the ecosystem of the compare. A
// browser can have hundreds of findings with a few fixes, so each fix is
// compared once.
func fixesCompare(fs []Finding) bool {
	var fixes []string
	for _, f := range fs {
		if !slices.Contains(fixes, f.Fix.Version) {
			fixes = append(fixes, f.Fix.Version)
		}
	}
	eco := fixEcosystem(fs[0].Component)
	for i := range fixes {
		for _, g := range fixes[i+1:] {
			if _, err := version.Compare(eco, fixes[i], g); err != nil {
				return false
			}
		}
	}
	return true
}

// higherFix reports whether the fix of f is above the fix of cur. A cur with
// no fix is below any f. Fixes that cannot be compared leave cur in place.
func higherFix(f, cur Finding) bool {
	if cur.Fix.Version == "" {
		return true
	}
	c, err := version.Compare(fixEcosystem(f.Component), f.Fix.Version, cur.Fix.Version)
	return err == nil && c > 0
}
