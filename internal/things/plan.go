package things

// This file holds the plan of a repo thing (repo fix plan design, section 3):
// a short plan for each project folder in place of one action for each
// package. The plan only combines what finding.FixOfDep gives for each
// package (rulings R148 to R150); it never makes a command form of its own.

import (
	"cmp"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/version"
)

// PlanFolder is the plan of one project folder: one lock file, one go.mod, or
// the Dockerfiles of one folder. The JSON names are the contract that the app
// and flare_repo_plan read.
type PlanFolder struct {
	// Folder is the absolute path of the folder, and Relative that folder
	// relative to the repo, "" at the repo root.
	Folder   string `json:"folder"`
	Relative string `json:"relative"`
	// Tool is npm, pnpm, yarn, uv, poetry, pipenv, pip, go or docker, or ""
	// for a lock file whose tool Flare does not know.
	Tool string `json:"tool"`
	// LockFile is the base name of the lock file, "" for a Dockerfile folder.
	LockFile string     `json:"lock_file"`
	Steps    []PlanStep `json:"steps"`
	// Closing is the last line of the folder: test, commit and scan again.
	Closing string `json:"closing"`
}

// Step kinds, in the order in which a folder shows its steps.
const (
	StepRemove  = "remove"
	StepUpdate  = "update"
	StepRefresh = "refresh"
	StepMajor   = "major"
	StepOther   = "other"
)

// stepOrder ranks the step kinds (design section 3: remove, update direct
// packages, refresh indirect packages, new majors, then the Dockerfile and Go
// version steps as they were).
var stepOrder = map[string]int{StepRemove: 0, StepUpdate: 1, StepRefresh: 2, StepMajor: 3, StepOther: 4}

// PlanStep is one step of a folder.
type PlanStep struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Commands are the combined commands of the step, empty when its tool has
	// none. The person runs them in the folder, in this order.
	Commands []string `json:"commands"`
	Notes    []string `json:"notes"`
	// Override is the override snippet of the tool for a refresh step, with
	// every package of the step at its fixed version, else "".
	Override string        `json:"override,omitempty"`
	Packages []PlanPackage `json:"packages"`
}

// PlanPackage is one package of a step: one name and installed version.
type PlanPackage struct {
	Name string `json:"name"`
	From string `json:"from"`
	// To is the version that fixes every finding of the package, "" when no
	// fix exists or the package is malicious.
	To string `json:"to"`
	// Via is the package that brings it in, the top of its chain. Only npm
	// lock files give a chain.
	Via       string `json:"via,omitempty"`
	Dev       bool   `json:"dev,omitempty"`
	Malicious bool   `json:"malicious,omitempty"`
	// Manifest is the absolute path of the manifest of a direct package, and
	// Line the 1-based line of the package in it, 0 when not found.
	Manifest string `json:"manifest,omitempty"`
	Line     int    `json:"line,omitempty"`
	// ReleaseURL is the version list of a package that moves to a new major,
	// so the person can read what changed.
	ReleaseURL string `json:"release_url,omitempty"`
}

// toolDocker is the tool of a folder of Dockerfiles.
const toolDocker = "docker"

// planRow is one name and installed version in one folder, with its
// findings, most urgent first.
type planRow struct {
	c         inventory.Component
	fs        []finding.Finding
	kind      string
	to        string
	malicious bool
	action    otherAction // the action of an other step
}

// planGroup is the rows of one folder while the plan is built.
type planGroup struct {
	folder     PlanFolder
	top        finding.Finding
	rows       []*planRow
	byKey      map[string]*planRow
	lockFile   string   // absolute, for the manifest
	dockerfile []string // base names, for the closing line
}

// buildPlan makes the plan of a repo from its findings, most urgent first.
// The same package in two folders is a row in each, because each folder has
// its own lock file and the person fixes each one (design review focus 2).
func buildPlan(fs []finding.Finding) []PlanFolder {
	groups := map[string]*planGroup{}
	var order []*planGroup
	for _, f := range fs {
		key, g := groupOf(f)
		if have, ok := groups[key]; ok {
			g = have
		} else {
			groups[key] = g
			order = append(order, g)
		}
		g.add(f)
	}
	slices.SortStableFunc(order, func(a, b *planGroup) int {
		if c := compareUrgency(a.top, b.top); c != 0 {
			return -c
		}
		return cmp.Or(strings.Compare(a.folder.Folder, b.folder.Folder), strings.Compare(a.folder.Tool, b.folder.Tool),
			strings.Compare(a.folder.LockFile, b.folder.LockFile))
	})
	manifests := map[string]map[string]int{}
	paths := map[string]string{}
	out := make([]PlanFolder, 0, len(order))
	for _, g := range order {
		out = append(out, g.build(func(lockFile, tool string) (string, map[string]int) {
			if _, ok := manifests[lockFile]; !ok {
				paths[lockFile], manifests[lockFile] = manifestLines(lockFile, tool)
			}
			return paths[lockFile], manifests[lockFile]
		}))
	}
	return out
}

// groupOf returns the folder key of a finding and a new group for it. A
// Dockerfile goes in a folder of its own kind, so a Dockerfile next to a lock
// file does not mix with the lock file's steps.
func groupOf(f finding.Finding) (string, *planGroup) {
	c := f.Component
	g := &planGroup{top: f, byKey: map[string]*planRow{}}
	if c.Kind == inventory.KindBaseImage {
		dir := filepath.Dir(c.Location.Path)
		g.folder = PlanFolder{Folder: dir, Relative: relativeTo(repoOf(c), dir), Tool: toolDocker}
		return dir + "\x00" + toolDocker, g
	}
	p := finding.FixOfDep(c, c.Name, f.Fix.Version)
	lock := c.Location.Path
	base := ""
	if c.Dep != nil && c.Dep.LockFile != "" {
		base = filepath.Base(c.Dep.LockFile)
	}
	if p.Folder != "" && base != "" {
		lock = filepath.Join(p.Folder, base)
	} else {
		p.Folder = filepath.Dir(lock)
	}
	g.folder = PlanFolder{Folder: p.Folder, Relative: p.Relative, Tool: p.Tool, LockFile: base}
	g.lockFile = lock
	return lock, g
}

// relativeTo returns dir relative to repo, or "" at the repo root or outside
// it.
func relativeTo(repo, dir string) string {
	if repo == "" {
		return ""
	}
	r, err := filepath.Rel(repo, dir)
	if err != nil || r == "." || strings.HasPrefix(r, "..") {
		return ""
	}
	return r
}

// add puts a finding in the row of its package.
func (g *planGroup) add(f finding.Finding) {
	c := f.Component
	key := c.Name + "\x00" + c.Version + "\x00" + c.Location.Path
	r, ok := g.byKey[key]
	if !ok {
		r = &planRow{c: c}
		g.byKey[key] = r
		g.rows = append(g.rows, r)
		if c.Kind == inventory.KindBaseImage {
			g.dockerfile = append(g.dockerfile, filepath.Base(c.Location.Path))
		}
	}
	r.fs = append(r.fs, f)
}

// classify gives a row its step and its fixed version. A package needs the
// strongest step of its findings: a malicious record is removed, a flaw with
// no fix makes the package one to remove or limit, and a fix in another
// major makes it a new major. The fixed version is the highest that any
// finding needs, because one update must fix them all. A Dockerfile base
// image and the Go version keep the action they have today.
func (r *planRow) classify() {
	if r.c.Kind == inventory.KindBaseImage || goVersion(r.c) {
		r.kind, r.action = StepOther, highestAction(r.fs)
		r.to = r.action.fix
		return
	}
	var best finding.Finding
	noFix, other := false, false
	for _, f := range r.fs {
		switch f.Action.Type {
		case finding.ActionRemovePackage:
			r.malicious = true
		case finding.ActionRemoveOrMitigate:
			noFix = true
		case finding.ActionBumpDependency:
			if best.Fix.Version == "" || above(r.c, f.Fix.Version, best.Fix.Version) {
				best = f
			}
		default:
			other = true
		}
		r.malicious = r.malicious || f.Kind == finding.KindMalicious
	}
	switch {
	case r.malicious || noFix:
		r.kind = StepRemove
	case other && best.Fix.Version == "":
		r.kind, r.action = StepOther, highestAction(r.fs)
		r.to = r.action.fix
	case best.Fix.OtherMajor:
		r.kind, r.to = StepMajor, best.Fix.Version
	default:
		r.to = best.Fix.Version
		r.kind = StepUpdate
		if finding.FixOfDep(r.c, r.c.Name, r.to).Refresh {
			r.kind = StepRefresh
		}
	}
}

// goVersion reports whether a component is the Go version of a go.mod: its
// fix is a new Go, not a module update.
func goVersion(c inventory.Component) bool {
	return c.Ecosystem == "Go" && (c.Name == "stdlib" || c.Name == "toolchain")
}

// above reports whether fix a is above fix b. Two fixes that cannot be
// compared keep b, the fix of the more urgent finding.
func above(c inventory.Component, a, b string) bool {
	n, err := version.Compare(compareEcosystem(c), a, b)
	return err == nil && n > 0
}

// otherAction is the action of an other step and the fix it moves to.
type otherAction struct {
	finding.Action
	fix string
}

// highestAction returns the action of the finding with the highest fix: one
// new Go or one new base image fixes every finding below it, so the Go
// version of a go.mod is one step and not one step for each release. With no
// fix, the action of the most urgent finding stays.
func highestAction(fs []finding.Finding) otherAction {
	best := fs[0]
	for _, f := range fs[1:] {
		if f.Fix.Version != "" && (best.Fix.Version == "" || above(f.Component, f.Fix.Version, best.Fix.Version)) {
			best = f
		}
	}
	return otherAction{Action: best.Action, fix: best.Fix.Version}
}

// build makes the folder from its rows.
func (g *planGroup) build(manifest func(lockFile, tool string) (string, map[string]int)) PlanFolder {
	for _, r := range g.rows {
		r.classify()
	}
	// Packages in urgency order, then by name; in the remove step the
	// malicious packages come first, because they act on the Mac already.
	slices.SortStableFunc(g.rows, func(a, b *planRow) int {
		if a.malicious != b.malicious {
			if a.malicious {
				return -1
			}
			return 1
		}
		if c := compareUrgency(a.fs[0], b.fs[0]); c != 0 {
			return -c
		}
		return cmp.Or(strings.Compare(a.c.Name, b.c.Name), strings.Compare(a.c.Version, b.c.Version))
	})
	f := g.folder
	byKind := map[string][]*planRow{}
	for _, r := range g.rows {
		byKind[r.kind] = append(byKind[r.kind], r)
	}
	pkgOf := func(r *planRow) PlanPackage {
		p := packageOf(r)
		if r.kind == StepMajor {
			p.ReleaseURL = releaseURL(f.Tool, r.c.Name)
		}
		d := r.c.Dep
		if d != nil && d.DirectKnown && d.Direct && g.lockFile != "" {
			path, lines := manifest(g.lockFile, f.Tool)
			p.Manifest, p.Line = path, lines[manifestKey(f.Tool, r.c.Name)]
		}
		return p
	}
	f.Steps = []PlanStep{}
	if rows := byKind[StepRemove]; len(rows) > 0 {
		f.Steps = append(f.Steps, removeStep(rows, pkgOf))
	}
	for _, kind := range []string{StepUpdate, StepRefresh, StepMajor} {
		if rows := byKind[kind]; len(rows) > 0 {
			f.Steps = append(f.Steps, fixStep(kind, f, rows, pkgOf))
		}
	}
	f.Steps = append(f.Steps, otherSteps(byKind[StepOther], pkgOf)...)
	slices.SortStableFunc(f.Steps, func(a, b PlanStep) int { return stepOrder[a.Kind] - stepOrder[b.Kind] })
	f.Closing = closing(f, g.dockerfile)
	return f
}

// packageOf is the row of a package without its manifest line.
func packageOf(r *planRow) PlanPackage {
	p := PlanPackage{Name: r.c.Name, From: r.c.Version, To: r.to, Malicious: r.malicious}
	if r.kind == StepRemove {
		p.To = ""
	}
	if d := r.c.Dep; d != nil {
		p.Dev = d.Dev
		if !(d.DirectKnown && d.Direct) && len(d.Chain) > 1 {
			p.Via = d.Chain[0]
		}
	}
	return p
}

// removeStep is the step of the malicious packages and of the packages with
// no fix. Flare has no remove command for any tool, so the step has none.
func removeStep(rows []*planRow, pkgOf func(*planRow) PlanPackage) PlanStep {
	s := PlanStep{Kind: StepRemove, Commands: []string{}, Notes: []string{}, Packages: []PlanPackage{}}
	mal, noFix := false, false
	for _, r := range rows {
		s.Packages = append(s.Packages, pkgOf(r))
		mal, noFix = mal || r.malicious, noFix || !r.malicious
	}
	switch {
	case mal && noFix:
		s.Title = "Remove the malicious packages, and remove or limit the packages with no fix"
	case mal:
		s.Title = "Remove the malicious packages"
	default:
		s.Title = "Remove or limit the packages with no fix"
	}
	if mal {
		s.Notes = append(s.Notes,
			"Remove the malicious packages from the project, and change to a safe version if one exists.",
			"Rotate the secrets on this Mac, because install scripts can already have run.")
	}
	if noFix {
		s.Notes = append(s.Notes, "For a package with no fix: remove it or limit its use.")
	}
	return s
}

// fixStep is an update, refresh or major step: the commands of its packages
// combined, their notes once each, and for a refresh the step for a package
// that stays old with the override snippet of the tool.
func fixStep(kind string, f PlanFolder, rows []*planRow, pkgOf func(*planRow) PlanPackage) PlanStep {
	s := PlanStep{Kind: kind, Commands: []string{}, Notes: []string{}, Packages: []PlanPackage{}}
	switch kind {
	case StepUpdate:
		s.Title = "Update the direct packages in their major version"
		if f.Tool == finding.ToolGo || f.Tool == finding.ToolPip || f.Tool == "" {
			// go get and pip install set the version of any package, so
			// this step holds every package that is not a new major.
			s.Title = "Update the packages in their major version"
		}
	case StepRefresh:
		s.Title = "Refresh the indirect packages"
	case StepMajor:
		s.Title = "Move to a new major version"
		s.Notes = append(s.Notes, "Read the release notes of each package first, and run your tests after this: a new major version can change how a package works.")
	}
	var cmds []planCommand
	var refreshed []*planRow
	var vias []string
	for _, r := range rows {
		s.Packages = append(s.Packages, pkgOf(r))
		p := finding.FixOfDep(r.c, r.c.Name, r.to)
		cmds = addCommand(cmds, r.c.Name, p.Command)
		if p.Unsafe {
			s.Notes = appendOnce(s.Notes, r.c.Name+": "+finding.UnsafeNote)
		}
		for _, n := range p.Notes {
			s.Notes = appendOnce(s.Notes, n)
		}
		if p.Refresh {
			refreshed = append(refreshed, r)
			if v := s.Packages[len(s.Packages)-1].Via; v != "" && !slices.Contains(vias, v) {
				vias = append(vias, v)
			}
		}
	}
	s.Commands = renderCommands(f.Tool, cmds)
	if len(refreshed) > 0 {
		s.Notes = append(s.Notes, staysOldNote(f.Tool, f.LockFile, vias, len(s.Commands) == 0))
		if kind == StepRefresh {
			s.Override = overrideSnippet(f.Tool, refreshed)
		}
	}
	return s
}

// otherSteps are the Dockerfile and Go version steps, with the action that
// they have today: its title, its command and its steps. Two rows with the
// same action are one step.
func otherSteps(rows []*planRow, pkgOf func(*planRow) PlanPackage) []PlanStep {
	var out []PlanStep
	var actions []finding.Action
	for _, r := range rows {
		a := r.action.Action
		if i := slices.IndexFunc(actions, func(b finding.Action) bool { return sameAction(a, b) }); i >= 0 {
			out[i].Packages = append(out[i].Packages, pkgOf(r))
			continue
		}
		s := PlanStep{Kind: StepOther, Title: a.Title, Commands: []string{}, Notes: append([]string{}, a.Steps...), Packages: []PlanPackage{pkgOf(r)}}
		if a.Command != "" {
			s.Commands = append(s.Commands, a.Command)
		}
		actions = append(actions, a)
		out = append(out, s)
	}
	return out
}

// planCommand is one combined command while it is built: the text before
// the first quoted argument, and the quoted arguments.
type planCommand struct {
	prefix string
	args   []string
	names  []string
}

// addCommand adds the command of one package. Commands that share all text
// before their first quoted argument become one command with all the
// arguments, as the tools allow (npm install, pnpm update, yarn up, poetry
// update, pipenv install, pip install and go get take many packages). One
// name goes in one command only once, so two copies of one name with two
// fixes get two commands, and the tool is never asked for two versions of
// one package at once. A package with no command adds nothing.
func addCommand(cmds []planCommand, name, cmd string) []planCommand {
	if cmd == "" {
		return cmds
	}
	prefix, arg := cmd, ""
	if i := strings.IndexByte(cmd, '\''); i >= 0 {
		prefix, arg = cmd[:i], cmd[i:]
	}
	for i := range cmds {
		c := &cmds[i]
		if c.prefix != prefix || arg == "" {
			continue
		}
		if slices.Contains(c.args, arg) {
			return cmds
		}
		if slices.Contains(c.names, name) {
			continue
		}
		c.args, c.names = append(c.args, arg), append(c.names, name)
		return cmds
	}
	if arg == "" && slices.ContainsFunc(cmds, func(c planCommand) bool { return c.prefix == prefix }) {
		return cmds
	}
	c := planCommand{prefix: prefix}
	if arg != "" {
		c.args, c.names = []string{arg}, []string{name}
	}
	return append(cmds, c)
}

// renderCommands writes the combined commands. uv takes one package for each
// --upgrade-package option, so the option is repeated
// (https://docs.astral.sh/uv/reference/cli/#uv-lock--upgrade-package). After
// go get, go mod tidy removes what the new versions no longer need
// (https://go.dev/ref/mod#go-mod-tidy).
func renderCommands(tool string, cmds []planCommand) []string {
	out := make([]string, 0, len(cmds)+1)
	goGet := false
	for _, c := range cmds {
		if tool == finding.ToolUV && strings.HasSuffix(c.prefix, "--upgrade-package ") {
			base := strings.TrimSuffix(c.prefix, "--upgrade-package ")
			parts := make([]string, len(c.args))
			for i, a := range c.args {
				parts[i] = "--upgrade-package " + a
			}
			out = append(out, base+strings.Join(parts, " "))
			continue
		}
		out = append(out, c.prefix+strings.Join(c.args, " "))
		goGet = goGet || strings.HasPrefix(c.prefix, "go get ")
	}
	if goGet {
		out = append(out, "go mod tidy")
	}
	return out
}

// appendOnce adds a note that the step does not have yet.
func appendOnce(notes []string, n string) []string {
	if slices.Contains(notes, n) {
		return notes
	}
	return append(notes, n)
}

// staysOldNote is the step for a refreshed package that stays old, once for
// the whole step: what finding.FixOfDep says for each package (rulings R148
// and R150), with the parent named when the step has one, or pointed to on
// each row when it has several.
func staysOldNote(tool, lock string, vias []string, noCommand bool) string {
	if lock == "" {
		lock = "the lock file"
	}
	parent := "the package that brings it in"
	switch len(vias) {
	case 0:
	case 1:
		parent += " (" + vias[0] + ")"
	default:
		parent += " (shown on each package)"
	}
	if tool == finding.ToolPipenv {
		return "Run pipenv lock to refresh Pipfile.lock inside the Pipfile ranges. It refreshes every package. If a package stays old, update " + parent + "."
	}
	key := finding.OverrideKey(tool)
	if noCommand && tool == finding.ToolYarn {
		return "Update " + parent + ", or set each package to its fixed version or later in " + key + " and run yarn install."
	}
	if key == "" {
		return "If " + lock + " still has an older version of a package, update " + parent + "."
	}
	return "If " + lock + " still has an older version of a package, update " + parent + ", or set it to its fixed version or later in " + key + "."
}

// overrideSnippet is the text that pins every package of a refresh step at
// its fixed version in the override key of the tool (the sources are those
// of finding.OverrideKey), or "" for a tool with no override. A package whose
// name or version is not safe in a shell is left out, because the snippet is
// copied into a file as it is. A name with two different fixes is left out
// too, because one override for both copies would move one of them to a
// version that it was not fixed in.
func overrideSnippet(tool string, rows []*planRow) string {
	type pin struct{ name, to string }
	var pins []pin
	skip := map[string]bool{}
	for _, r := range rows {
		if r.to == "" || finding.FixOfDep(r.c, r.c.Name, r.to).Unsafe || skip[r.c.Name] {
			continue
		}
		if i := slices.IndexFunc(pins, func(p pin) bool { return p.name == r.c.Name }); i >= 0 {
			if pins[i].to != r.to {
				pins = slices.Delete(pins, i, i+1)
				skip[r.c.Name] = true
			}
			continue
		}
		pins = append(pins, pin{r.c.Name, r.to})
	}
	if len(pins) == 0 {
		return ""
	}
	lines := make([]string, len(pins))
	switch tool {
	case finding.ToolNPM, finding.ToolYarn:
		key := "overrides"
		if tool == finding.ToolYarn {
			key = "resolutions"
		}
		for i, p := range pins {
			lines[i] = `  "` + p.name + `": "` + p.to + `"`
		}
		return `"` + key + `": {` + "\n" + strings.Join(lines, ",\n") + "\n}"
	case finding.ToolPnpm:
		for i, p := range pins {
			lines[i] = `  "` + p.name + `": "` + p.to + `"`
		}
		return "overrides:\n" + strings.Join(lines, "\n")
	case finding.ToolUV:
		for i, p := range pins {
			lines[i] = `  "` + p.name + "==" + p.to + `",`
		}
		return "[tool.uv]\noverride-dependencies = [\n" + strings.Join(lines, "\n") + "\n]"
	}
	return ""
}

// releaseURL is the version list of a package on its registry's site, which
// the person opens in their browser; Flare never requests it.
func releaseURL(tool, name string) string {
	segs := strings.Split(name, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	path := strings.Join(segs, "/")
	switch tool {
	case finding.ToolNPM, finding.ToolPnpm, finding.ToolYarn:
		return "https://www.npmjs.com/package/" + path + "?activeTab=versions"
	case finding.ToolUV, finding.ToolPoetry, finding.ToolPipenv, finding.ToolPip:
		return "https://pypi.org/project/" + path + "/#history"
	case finding.ToolGo:
		return "https://pkg.go.dev/" + path + "?tab=versions"
	}
	return ""
}

// closing is the last line of a folder. go get changes go.sum too, so a Go
// folder names both files; a Dockerfile folder names its Dockerfiles.
func closing(f PlanFolder, dockerfiles []string) string {
	if f.Tool == toolDocker {
		return "Then rebuild and test the image, commit " + strings.Join(dockerfiles, " and ") + ", and press Scan now."
	}
	files := f.LockFile
	switch {
	case f.Tool == finding.ToolGo:
		files = "go.mod and go.sum"
	case files == "":
		files = "the lock file"
	}
	return "Then run your tests, commit " + files + ", and press Scan now."
}
