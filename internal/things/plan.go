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
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/version"
)

// PlanFolder is the plan of one project folder: one lock file or one go.mod.
// The base images of Dockerfiles are entries of the Docker group, not steps
// of a plan (ruling R566). The JSON names are the contract that the app
// and flare_repo_plan read.
type PlanFolder struct {
	// Folder is the absolute path of the folder, and Relative that folder
	// relative to the folder of the repo thing (repoOf: the group, else the
	// repo), "" at its root. A folder outside it, a linked worktree outside
	// the main folder, has its absolute path in Relative too.
	Folder   string `json:"folder"`
	Relative string `json:"relative"`
	// Tool is npm, pnpm, yarn, uv, poetry, pipenv, pip or go, or "" for a
	// lock file whose tool Flare does not know.
	Tool string `json:"tool"`
	// LockFile is the base name of the lock file.
	LockFile string     `json:"lock_file"`
	Steps    []PlanStep `json:"steps"`
	// SameIn lists the folders of linked Git worktrees that need the same
	// steps as this folder of the main tree, as absolute paths. Those
	// worktrees are no folders of the plan.
	SameIn []string `json:"same_in,omitempty"`
	// Worktree is true for a folder in a linked Git worktree that is not
	// folded into the main tree, WorktreeBranch is the branch that the
	// worktree has checked out ("" for a detached HEAD), and WorktreeNote
	// says what to do about it (ruling R654). The label never hides the
	// folder: its flaws are real in that copy.
	Worktree       bool   `json:"worktree,omitempty"`
	WorktreeBranch string `json:"worktree_branch,omitempty"`
	WorktreeNote   string `json:"worktree_note,omitempty"`
	// Closing is the last line of the folder: test, commit and scan again.
	Closing string `json:"closing"`
	// workspace is set when the scan saw a pnpm workspace in the folder of
	// the lock file (inventory.DepInfo.Workspace). It picks the file of the
	// pnpm override; it is not in the JSON, because the override snippet
	// and the notes already say it.
	workspace bool
	// worktree is set when the lock file is in a linked Git worktree of the
	// repo, and treeRel is the folder inside its own working tree. They
	// decide the order and the fold of the folders (ruling R611).
	worktree bool
	treeRel  string
	// detached says that the HEAD of the worktree is a bare commit, which
	// tells it from a branch that Flare cannot read.
	detached bool
	// repo is the working folder of the lock file, where Dependabot reads its
	// file, and cooldown the sentences about the cooldown that it asks for
	// (R722).
	repo     string
	cooldown cooldown
	// now is the time of the scan, from which the date of a cooldown
	// command is counted (R728); zero gives no such command.
	now time.Time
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
// packages, refresh indirect packages, new majors, then the Go version steps
// as they were).
var stepOrder = map[string]int{StepRemove: 0, StepUpdate: 1, StepRefresh: 2, StepMajor: 3, StepOther: 4}

// PlanStep is one step of a folder.
type PlanStep struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Commands are the combined commands of the step, empty when its tool has
	// none. The person runs them in the folder, in this order.
	Commands []string `json:"commands"`
	Notes    []string `json:"notes"`
	// NotePackages has one entry for each note, in the order of Notes: the
	// names of the packages that the note was written for, or an empty entry
	// for a general note of the step. It is left out when every note is
	// general, and a plan of an older scan has none, so a reader that cuts
	// notes by package (the short form of flare_repo_plan, R648) keeps every
	// note of such a step.
	NotePackages [][]string `json:"note_packages,omitempty"`
	// PackagesWithoutCommand counts the packages of an update, refresh or
	// major step that have no command (PlanPackage.NoCommand). Only an update
	// or refresh step with one stops the repo from being "one command", even
	// when other packages of the step have commands (ruling R153, and R179
	// for a package held by its parent). A remove step and an other step
	// never count: they have no command for any package by design.
	PackagesWithoutCommand int `json:"packages_without_command,omitempty"`
	// Checks are the optional checks of the step, to run in the folder after
	// the change, empty when there are none. A pip step has one: its fix is
	// the pin change that a note asks for, so it has no command, and pip
	// install -r only checks the changed file (ruling R176). The last step of
	// an npm or pnpm folder has the test and build scripts of its
	// package.json, in fixed words (R721).
	Checks []string `json:"checks"`
	// CooldownCommands are the commands of an npm step again, in the same
	// order, each with --before set to the date of the scan minus the
	// cooldown of the repo, and CooldownDays is that cooldown (R728). They
	// are another form of Commands, never more steps: the person runs one
	// form. Only an npm update or refresh step of a repo whose Dependabot
	// file asks for a cooldown that its .npmrc does not set has them.
	CooldownCommands []string `json:"cooldown_commands,omitempty"`
	CooldownDays     int      `json:"cooldown_days,omitempty"`
	// Override is the override snippet of the tool for a refresh step, with
	// every package of the step at its fixed version, else "". A major step
	// gives it for the packages that only an override can move (R647).
	Override string        `json:"override,omitempty"`
	Packages []PlanPackage `json:"packages"`
	// Tier is the most urgent tier of the packages of the step (the values
	// of finding.Tier), so a reader can tell a step that fixes an urgent
	// flaw from one that fixes only a list flaw.
	Tier string `json:"tier,omitempty"`
}

// PlanPackage is one package of a step: one name and installed version.
type PlanPackage struct {
	Name string `json:"name"`
	From string `json:"from"`
	// To is the version that fixes every finding of the package, "" when no
	// fix exists or the package is malicious.
	To string `json:"to"`
	// Via is the package that brings it in, the top of its chain. Only npm
	// and pnpm lock files give a chain. The app shows it as a string.
	Via string `json:"via,omitempty"`
	// ViaAll names the parents that ask for the package in the lock file,
	// the ones on its chain first, at most maxVia, and ViaMore counts the
	// others. Both are left out when they say no more than Via (R720).
	ViaAll    []string `json:"via_all,omitempty"`
	ViaMore   int      `json:"via_more,omitempty"`
	Dev       bool     `json:"dev,omitempty"`
	Malicious bool     `json:"malicious,omitempty"`
	// NoCommand is set on a package of an update, refresh or major step that
	// has no command (a package held back by its parent, an unsafe name, a
	// Yarn 1 refresh): a note of the step says what to do instead. It is on
	// the package and not on the step, so a reader of a step with 51
	// packages knows which ones the note is for (agent dry run, T4).
	NoCommand bool `json:"no_command,omitempty"`
	// Manifest is the absolute path of the manifest of a direct package, and
	// Line the 1-based line of the package in it, 0 when not found.
	Manifest string `json:"manifest,omitempty"`
	Line     int    `json:"line,omitempty"`
	// ReleaseURL is the version list of a package that moves to a new major,
	// so the person can read what changed.
	ReleaseURL string `json:"release_url,omitempty"`
	// FixUnknown is set on a check_advisory package whose upgrade target is
	// unknown in the data, so readers never mistake an empty To for a proven
	// no-fix (ruling R450). LastAffected is the highest last_affected bound
	// when known, and AdvisoryURL is the first advisory link from proof.
	FixUnknown   bool   `json:"fix_unknown,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
	AdvisoryURL  string `json:"advisory_url,omitempty"`
	// Tier is the most urgent tier of the findings that this step fixes for
	// the package: a package in two steps has one tier in each.
	Tier string `json:"tier,omitempty"`
}

// planRow is one name and installed version in one folder, with its
// findings, most urgent first.
type planRow struct {
	c         inventory.Component
	fs        []finding.Finding
	kind      string
	to        string
	malicious bool
	action    otherAction // the action of an other step
	// covers are the held packages that this holder row also fixes (ruling
	// R645), was is its target before the lift, and coveredBy is set on a held
	// row that the step of its holder fixes, so that it has no step of its own.
	covers    []*planRow
	was       string
	coveredBy *planRow
	// checked says that the engine read the records of the holder and found
	// no flaw at the target of the move, and refused is the check that found
	// one, so the holder was not moved (R719).
	checked bool
	refused *finding.Lockstep
}

// planGroup is the rows of one folder while the plan is built.
type planGroup struct {
	folder   PlanFolder
	top      finding.Finding
	rows     []*planRow
	byKey    map[string]*planRow
	lockFile string // absolute, for the manifest
}

// buildPlan makes the plan of a repo from its findings, most urgent first.
// The same package in two folders is a row in each, because each folder has
// its own lock file and the person fixes each one (design review focus 2).
func buildPlan(fs []finding.Finding, now time.Time) []PlanFolder {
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
	// The manifests are read once for each path, because many packages of
	// one plan ask for lines of one manifest.
	manifests := map[string]map[string]int{}
	paths := map[string]string{}
	out := make([]PlanFolder, 0, len(order))
	for _, g := range order {
		g.folder.now = now
		out = append(out, g.build(func(path, tool string) (string, map[string]int) {
			if _, ok := manifests[path]; !ok {
				paths[path], manifests[path] = fileLines(path, tool)
			}
			return paths[path], manifests[path]
		}))
	}
	return foldWorktrees(out)
}

// isWorktree reports whether a lock file is in a linked Git worktree: its
// repo is a working folder other than its group, the main folder. The group
// of a project below a home folder kept in Git also differs from the repo,
// but there the repo is above the group, and the project is the main tree.
func isWorktree(l inventory.Location) bool {
	if l.Group == "" || l.Repo == l.Group {
		return false
	}
	r, err := filepath.Rel(l.Repo, l.Group)
	above := err == nil && r != "." && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
	return !above
}

// foldWorktrees puts the folders of the main tree first, then the folders of
// linked worktrees, each group in the order it came in. A worktree folder
// that needs the same steps as the folder at the same place in the main tree
// is not a folder of its own: the main folder names it in SameIn. Agents
// work in many worktrees of one repo, and each one used to repeat the plan
// of the main tree, so a page of the plan held two of ten folders
// (agent dry run 3, P9).
func foldWorktrees(folders []PlanFolder) []PlanFolder {
	var main, trees []PlanFolder
	for _, f := range folders {
		if f.worktree {
			trees = append(trees, f)
		} else {
			main = append(main, f)
		}
	}
	kept := trees[:0]
	for _, w := range trees {
		i := slices.IndexFunc(main, func(m PlanFolder) bool {
			return m.treeRel == w.treeRel && m.Tool == w.Tool && m.LockFile == w.LockFile && sameSteps(m.Steps, w.Steps)
		})
		if i < 0 {
			w.Worktree = true
			w.WorktreeNote = worktreeNote(w)
			kept = append(kept, w)
			continue
		}
		if !slices.Contains(main[i].SameIn, w.Folder) {
			main[i].SameIn = append(main[i].SameIn, w.Folder)
		}
	}
	for i := range main {
		slices.Sort(main[i].SameIn)
	}
	return append(main, kept...)
}

// worktreeNote is the one general note of a worktree folder that stays in
// the plan: it says where the folder lives and what to do. It names no
// command with a path: git worktree remove deletes ignored files such as .env
// and node_modules with no warning, and a worktree can be in use by an agent
// now, so the words are all (ruling R654). The branch is only in the words.
func worktreeNote(f PlanFolder) string {
	on := "that Flare cannot read the branch of"
	fix := "Fix it where the worktree is"
	switch {
	case f.WorktreeBranch != "":
		on = "on branch " + f.WorktreeBranch
		fix = "Fix it on that branch"
	case f.detached:
		on = "with no branch checked out"
	}
	return "This folder is in a linked Git worktree " + on + ". " + fix +
		", or remove the worktree when you no longer need it (git worktree remove takes it out, but it also deletes the ignored files in it, so check it first)."
}

// sameSteps reports whether two lists of steps ask for the same work: the
// same kinds, commands, and packages with the same versions. Titles, notes
// and manifest lines follow from those, so they are not compared.
func sameSteps(a, b []PlanStep) bool {
	return slices.EqualFunc(a, b, func(x, y PlanStep) bool {
		return x.Kind == y.Kind && slices.Equal(x.Commands, y.Commands) && slices.Equal(x.CooldownCommands, y.CooldownCommands) &&
			slices.EqualFunc(x.Packages, y.Packages, func(p, q PlanPackage) bool {
				return p.Name == q.Name && p.From == q.From && p.To == q.To
			})
	})
}

// groupOf returns the folder key of a finding and a new group for it.
func groupOf(f finding.Finding) (string, *planGroup) {
	c := f.Component
	g := &planGroup{top: f, byKey: map[string]*planRow{}}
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
	g.folder = PlanFolder{Folder: p.Folder, Relative: p.Relative, Tool: p.Tool, LockFile: base,
		workspace: c.Dep != nil && c.Dep.Workspace}
	if c.Location.Group != "" {
		// FixOfDep gives the folder relative to the repo, which is the
		// worktree or the home folder here; the plan is the plan of the
		// group, so its folders are named from there.
		g.folder.Relative = relativeTo(c.Location.Group, p.Folder)
	}
	g.folder.treeRel = g.folder.Relative
	if isWorktree(c.Location) {
		g.folder.worktree = true
		g.folder.treeRel = relativeTo(c.Location.Repo, p.Folder)
		g.folder.WorktreeBranch, g.folder.detached = c.Location.Branch, c.Location.Detached
	}
	g.folder.repo = c.Location.Repo
	g.lockFile = lock
	return lock, g
}

// relativeTo returns dir relative to base, the folder of the repo thing, or
// "" at base. A dir outside base keeps its absolute path: a linked worktree
// can be outside the main folder, and with "" the app would show it under
// the repo name, as if it were the main folder (ruling R458).
func relativeTo(base, dir string) string {
	if base == "" {
		return ""
	}
	r, err := filepath.Rel(base, dir)
	switch {
	case err != nil || r == ".":
		return ""
	case r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)):
		return dir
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
	}
	r.fs = append(r.fs, f)
}

// classify gives a row its step and its fixed version. A package needs the
// strongest step of its findings: a malicious record is removed, a flaw with
// no fix makes the package one to remove or limit, and a fix in another
// major makes it a new major. The fixed version is the highest that any
// finding needs, because one update must fix them all. The Go version keeps
// the action it has today.
//
// A package with fixes in its own major and fixes in another major is in two
// steps, not one: the row keeps the findings of its own major, with the
// highest fix of that major, and classify returns a second row for the major
// step. With one step, the critical flaw that a small update fixes was lost
// in a move to a new major, and an agent that followed the plan never fixed
// it (agent dry run 3, P1).
func (r *planRow) classify() *planRow {
	if goVersion(r.c) {
		r.kind, r.action = StepOther, highestAction(r.fs)
		r.to = r.action.fix
		return nil
	}
	var best, bestMajor finding.Finding
	var otherMajor []finding.Finding
	noFix, other := false, false
	for _, f := range r.fs {
		switch f.Action.Type {
		case finding.ActionRemovePackage:
			r.malicious = true
		case finding.ActionRemoveOrMitigate:
			noFix = true
		case finding.ActionBumpDependency:
			if f.Fix.OtherMajor {
				otherMajor = append(otherMajor, f)
				if bestMajor.Fix.Version == "" || above(r.c, f.Fix.Version, bestMajor.Fix.Version) {
					bestMajor = f
				}
				continue
			}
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
	case other && best.Fix.Version == "" && bestMajor.Fix.Version == "":
		r.kind, r.action = StepOther, highestAction(r.fs)
		r.to = r.action.fix
	case best.Fix.Version == "" && bestMajor.Fix.Version != "":
		r.kind, r.to = StepMajor, bestMajor.Fix.Version
	default:
		r.to = best.Fix.Version
		r.kind = StepUpdate
		if finding.FixOfDep(r.c, r.c.Name, r.to).Refresh {
			r.kind = StepRefresh
		}
		if bestMajor.Fix.Version == "" {
			break
		}
		// The findings that are not bumps stay with the first row, which
		// keeps its place for the notes and the order of the package.
		second := &planRow{c: r.c, kind: StepMajor, to: bestMajor.Fix.Version, fs: otherMajor}
		r.fs = slices.DeleteFunc(slices.Clone(r.fs), func(f finding.Finding) bool {
			return slices.ContainsFunc(otherMajor, func(o finding.Finding) bool { return o.Key == f.Key })
		})
		return second
	}
	return nil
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

// otherAction is the action of an other step, the fix it moves to, and the
// advisory context for check_advisory packages.
type otherAction struct {
	finding.Action
	fix          string
	fixUnknown   bool
	lastAffected string
	advisoryURL  string
}

// highestAction returns the action of the finding with the highest fix: one
// new Go fixes every finding below it, so the Go version of a go.mod is one
// step and not one step for each release. With no fix, the action of the most urgent finding stays, except that the
// highest last_affected bound wins.
func highestAction(fs []finding.Finding) otherAction {
	best := fs[0]
	for _, f := range fs[1:] {
		switch {
		case f.Fix.Version != "" && (best.Fix.Version == "" || above(f.Component, f.Fix.Version, best.Fix.Version)):
			best = f
		case f.Fix.Version == "" && best.Fix.Version == "" && f.Fix.LastAffected != "" &&
			best.Fix.LastAffected != "" && above(f.Component, f.Fix.LastAffected, best.Fix.LastAffected):
			// With no fix version, the higher last_affected bound covers the
			// lower one, so its step is the safe one (ruling R489). A best
			// whose fix is unknown for another reason keeps its step: its
			// range says nothing about a newer release.
			best = f
		}
	}
	oa := otherAction{Action: best.Action, fix: best.Fix.Version}
	if best.Action.Type == finding.ActionCheckAdvisory || best.Fix.Unknown {
		oa.fixUnknown = true
		oa.lastAffected = best.Fix.LastAffected
		oa.advisoryURL = flawURL(best.Proof)
	}
	return oa
}

// prepare gives each row its step and puts the rows in the order of the
// plan. LockstepLifts runs it too, so that the engine and the plan decide the
// move of a holder from the same rows (R718).
func (g *planGroup) prepare() {
	var second []*planRow
	for _, r := range g.rows {
		if extra := r.classify(); extra != nil {
			second = append(second, extra)
		}
	}
	g.rows = append(g.rows, second...)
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
}

// build makes the folder from its rows.
func (g *planGroup) build(manifest func(lockFile, tool string) (string, map[string]int)) PlanFolder {
	g.prepare()
	liftLockstep(g.rows)
	// The row of a name in this folder, for what a step needs to know about
	// a package that is not its own (the pnpm group of a holder, R646).
	rowOf := func(name string) []*planRow {
		var out []*planRow
		for _, r := range g.rows {
			if r.c.Name == name && r.coveredBy == nil {
				out = append(out, r)
			}
		}
		return out
	}
	f := g.folder
	f.cooldown = cooldownOf(f.Tool, f.repo, f.Folder)
	byKind := map[string][]*planRow{}
	for _, r := range g.rows {
		if r.coveredBy != nil {
			continue
		}
		byKind[r.kind] = append(byKind[r.kind], r)
	}
	pkgOf := func(r *planRow) PlanPackage {
		p := packageOf(r)
		if r.kind == StepMajor {
			p.ReleaseURL = releaseURL(f.Tool, r.c.Name)
		}
		d := r.c.Dep
		if d != nil && d.DirectKnown && d.Direct && g.lockFile != "" {
			path, lines := manifest(manifestOf(g.lockFile, f.Tool, r.c), f.Tool)
			p.Manifest, p.Line = path, lines[manifestKey(f.Tool, r.c.Name)]
		}
		return p
	}
	f.Steps = []PlanStep{}
	if rows := byKind[StepRemove]; len(rows) > 0 {
		f.Steps = append(f.Steps, removeStep(rows, pkgOf))
	}
	// The update step comes before the refresh step, so a parent that it
	// moves can free a package that the parent holds (agent dry run, T5).
	updated := map[string][]*planRow{}
	for _, r := range byKind[StepUpdate] {
		updated[r.c.Name] = append(updated[r.c.Name], r)
	}
	// The modules that a go get step can change: go get sets the exact
	// version, so each of these steps can undo another one (R642).
	var goGets goGetScope
	if f.Tool == finding.ToolGo {
		names := map[string]bool{}
		for _, kind := range []string{StepUpdate, StepMajor} {
			for _, r := range byKind[kind] {
				names[r.c.Name] = true
			}
			if len(byKind[kind]) > 0 {
				goGets.steps++
			}
		}
		goGets.modules = len(names)
	}
	for _, kind := range []string{StepUpdate, StepRefresh, StepMajor} {
		if rows := byKind[kind]; len(rows) > 0 {
			f.Steps = append(f.Steps, fixStep(kind, f, rows, pkgOf, updated, rowOf, goGets))
		}
	}
	f.Steps = append(f.Steps, otherSteps(byKind[StepOther], pkgOf)...)
	slices.SortStableFunc(f.Steps, func(a, b PlanStep) int { return stepOrder[a.Kind] - stepOrder[b.Kind] })
	for i, s := range f.Steps {
		for _, p := range s.Packages {
			if tierRank[p.Tier] > tierRank[f.Steps[i].Tier] {
				f.Steps[i].Tier = p.Tier
			}
		}
	}
	lastCheck(f.Steps)
	addScriptChecks(f.Steps, scriptChecks(manifestPath(g.lockFile, f.Tool), f.Tool))
	f.Closing = closing(f)
	return f
}

// manifestOf names the manifest that lists a direct package: the package.json
// of the first pnpm importer that lists it, which the lock file scan stores
// relative to the lock folder (DepInfo.Manifest, ruling R435), else the
// manifest next to the lock file. In a pnpm workspace the root package.json
// may not list a member's package, so the root alone would give no line. A
// stored path that leaves the lock folder is not one that the scan writes,
// so it is not followed and the manifest next to the lock file stands in.
func manifestOf(lockFile, tool string, c inventory.Component) string {
	if d := c.Dep; d != nil && d.Manifest != "" && filepath.IsLocal(filepath.FromSlash(d.Manifest)) {
		return filepath.Join(filepath.Dir(lockFile), filepath.FromSlash(d.Manifest))
	}
	return manifestPath(lockFile, tool)
}

// packageOf is the row of a package without its manifest line.
func packageOf(r *planRow) PlanPackage {
	p := PlanPackage{Name: r.c.Name, From: r.c.Version, To: r.to, Malicious: r.malicious}
	for _, f := range r.fs {
		if tierRank[f.Tier] > tierRank[p.Tier] {
			p.Tier = f.Tier
		}
	}
	if r.kind == StepRemove {
		p.To = ""
	}
	if r.kind == StepOther {
		p.FixUnknown = r.action.fixUnknown
		p.LastAffected = r.action.lastAffected
		p.AdvisoryURL = r.action.advisoryURL
	}
	if d := r.c.Dep; d != nil {
		p.Dev = d.Dev
		if !(d.DirectKnown && d.Direct) && len(d.Chain) > 1 {
			p.Via = d.Chain[0]
			p.ViaAll, p.ViaMore = parentsOf(*d)
		}
	}
	return p
}

// maxVia is how many parents ViaAll names before it counts the rest.
const maxVia = 3

// parentsOf gives the parents that ask for a package in its lock file (npm
// requirers, pnpm snapshots), each name once: the ones on the chain first,
// nearest the top first, because the person moves those through the
// dependency that the manifest lists, then the others in the order of the
// lock file. The root is no parent. It gives nothing when the only parent is
// the top of the chain, which Via names already (dry run 4, P6, R720).
func parentsOf(d inventory.DepInfo) (names []string, more int) {
	var all []string
	for _, r := range d.Requirers {
		if !r.Root && r.Name != "" && !slices.Contains(all, r.Name) {
			all = append(all, r.Name)
		}
	}
	rank := func(name string) int {
		if i := slices.Index(d.Chain, name); i >= 0 {
			return i
		}
		return len(d.Chain)
	}
	slices.SortStableFunc(all, func(a, b string) int { return rank(a) - rank(b) })
	if len(all) == 0 || len(all) == 1 && all[0] == d.Chain[0] {
		return nil, 0
	}
	if len(all) > maxVia {
		return all[:maxVia], len(all) - maxVia
	}
	return all, 0
}

// addNotes appends general notes, which no package owns.
func (s *PlanStep) addNotes(texts ...string) {
	for _, t := range texts {
		s.addOwned(t, nil)
	}
}

// addOwned appends one note with the packages that it was written for.
func (s *PlanStep) addOwned(text string, owners []string) {
	// The slice is kept as long as Notes, so a step built by hand with
	// notes and no owners is padded first.
	for len(s.NotePackages) < len(s.Notes) {
		s.NotePackages = append(s.NotePackages, []string{})
	}
	s.Notes = append(s.Notes, text)
	s.NotePackages = append(s.NotePackages, append([]string{}, owners...))
}

// addList appends the notes of a noteList with their owners.
func (s *PlanStep) addList(l noteList) {
	notes, owners := l.renderOwned()
	for i, n := range notes {
		s.addOwned(n, owners[i])
	}
}

// settleNotes drops NotePackages when every note is general, so that the
// output of a step with no owned note does not change.
func (s *PlanStep) settleNotes() {
	for _, o := range s.NotePackages {
		if len(o) > 0 {
			return
		}
	}
	s.NotePackages = nil
}

// dropNote removes the notes with this text, and their owners.
func (s *PlanStep) dropNote(text string) {
	for i := len(s.Notes) - 1; i >= 0; i-- {
		if s.Notes[i] != text {
			continue
		}
		s.Notes = slices.Delete(s.Notes, i, i+1)
		if i < len(s.NotePackages) {
			s.NotePackages = slices.Delete(s.NotePackages, i, i+1)
		}
	}
	s.settleNotes()
}

// removeStep is the step of the malicious packages and of the packages with
// no fix. Flare has no remove command for any tool, so the step has none.
func removeStep(rows []*planRow, pkgOf func(*planRow) PlanPackage) PlanStep {
	s := PlanStep{Kind: StepRemove, Commands: []string{}, Notes: []string{}, Checks: []string{}, Packages: []PlanPackage{}}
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
	// A malicious package that npm has no copy of on disk now gets a note that
	// says only that, and no rotate note (ruling R177). The rotate note comes
	// when any malicious package of the step is installed or not known.
	var absent, noFixNotes noteList
	rotate, plainNoFix := false, false
	for _, r := range rows {
		switch path, gone := finding.NotInstalled(r.c); {
		case r.malicious && gone:
			absent.add(finding.NotInstalledNote(r.c.Name, path), r.c.Name, "")
		case r.malicious:
			rotate = true
		default:
			// A direct package keeps the old words; an indirect one is
			// removed through what brings it in (ruling R178).
			if note := finding.NoFixNote(r.c, r.c.Name); note != "" {
				noFixNotes.add(note, r.c.Name, "")
			} else {
				plainNoFix = true
			}
		}
	}
	if mal {
		s.addNotes("Remove the malicious packages from the project, and change to a safe version if one exists.")
	}
	if rotate {
		s.addNotes(finding.RotateNote)
	}
	s.addList(absent)
	// The old note names no package, so it is added once and as it is; a
	// package named "fix" must not go through the name matching of noteList.
	if plainNoFix {
		s.addNotes("For a package with no fix: remove it or limit its use.")
	}
	s.addList(noFixNotes)
	s.settleNotes()
	return s
}

// pipVenvNote goes after the pin notes of a step with a pip check. pip
// installs into the Python that runs it, so outside the virtual environment
// of the project the check changes the Python of this Mac, or fails on
// Homebrew Python, which refuses it (PEP 668, ruling R176).
const pipVenvNote = "Optional check, after the change: run the check in the virtual environment of this project. Outside one, pip changes the Python of this Mac, or fails on Homebrew Python."

// lastCheck keeps the checks and their note only on the last step that has
// a check. pip install -r installs the whole file, so a check after the
// update step would run before the pin changes of the major step (ruling
// R176); once, after the last change, it checks them all.
func lastCheck(steps []PlanStep) {
	last := -1
	for i, s := range steps {
		if len(s.Checks) > 0 {
			last = i
		}
	}
	for i := 0; i < last; i++ {
		if len(steps[i].Checks) > 0 {
			steps[i].Checks = []string{}
			steps[i].dropNote(pipVenvNote)
		}
	}
}

// addScriptChecks puts the checks of the scripts of package.json on the last
// step that changes the project, so that they run once, after every change
// (R721). An npm or pnpm folder has no pip check, so lastCheck never drops
// them.
func addScriptChecks(steps []PlanStep, checks []string) {
	for i := len(steps) - 1; i >= 0 && len(checks) > 0; i-- {
		if steps[i].Kind != StepOther {
			steps[i].Checks = append(steps[i].Checks, checks...)
			return
		}
	}
}

// fixStep is an update, refresh or major step: the commands of its packages
// combined, their checks once, their notes joined (noteList), and for a
// refreshed package the step for a package that stays old, with the override
// snippet of the tool in a refresh step. updated holds the rows of the
// update step of the folder by name, for a refresh of a package whose parent
// that step moves. goGets says which modules the go get steps of the folder
// change, in every step.
func fixStep(kind string, f PlanFolder, rows []*planRow, pkgOf func(*planRow) PlanPackage, updated map[string][]*planRow, rowOf func(string) []*planRow, goGets goGetScope) PlanStep {
	s := PlanStep{Kind: kind, Commands: []string{}, Notes: []string{}, Checks: []string{}, Packages: []PlanPackage{}}
	switch kind {
	case StepUpdate:
		s.Title = "Update the direct packages in their major version"
		switch {
		case f.Tool == finding.ToolPip && f.LockFile != "":
			// The fix is an edit of the requirements file, and pip has no
			// command here (ruling R176), so the title names the file.
			s.Title = "Change the pins in " + f.LockFile
		case f.Tool == finding.ToolGo || f.Tool == finding.ToolPip || f.Tool == "":
			// go get sets the version of any module, and so does pip
			// install for a package with no lock file, so this step holds
			// every package that is not a new major.
			s.Title = "Update the packages in their major version"
		}
	case StepRefresh:
		s.Title = "Refresh the indirect packages"
	case StepMajor:
		s.Title = "Move to a new major version"
		s.addNotes("Read the release notes of each package first, and run your tests after this: a new major version can change how a package works.")
	}
	var cmds []planCommand
	var notes noteList
	// The refreshed packages with a command and without one: Yarn says
	// "run yarn install" only for a package that has no command.
	var withCmd, noCmd []*planRow
	// The packages that a parent holds at an old version: their note says
	// why, so the stays-old step does not name them, but the override
	// snippet does, because an override is the way to move them.
	var held []*planRow
	var viasWith, viasNo []string
	// The notes of the held packages that a holder of this step also fixes,
	// and those packages, whose override rows are the fallback (R645).
	var lockstep []string
	var lockstepOwners [][]string
	var covered []*planRow
	// The refreshes of the holders of held packages, added after every row so
	// that a holder that is a row of this step is never added twice (R646).
	type pendingHolder struct {
		finding.Holder
		tier string
	}
	var pending []pendingHolder
	for _, r := range rows {
		pkg := pkgOf(r)
		p := finding.FixOfDep(r.c, r.c.Name, r.to)
		freed := false
		if to, ok := parentMoved(p.HeldBy, updated); ok && kind == StepRefresh {
			p, freed = finding.FixAfterParent(r.c, r.c.Name, r.to, to), true
		}
		if p.Command == "" {
			pkg.NoCommand = true
			s.PackagesWithoutCommand++
		}
		// The held packages that the move of this row also fixes are listed
		// with the version that they will be at, which is the target of the
		// holder, and the command has the most urgent tier of them all.
		var covPkgs []PlanPackage
		var covNames []string
		for _, cov := range r.covers {
			cp := pkgOf(cov)
			if tierRank[cp.Tier] > tierRank[pkg.Tier] {
				pkg.Tier = cp.Tier
			}
			cp.To = r.to
			covPkgs, covNames, covered = append(covPkgs, cp), append(covNames, cov.c.Name), append(covered, cov)
		}
		s.Packages = append(s.Packages, pkg)
		s.Packages = append(s.Packages, covPkgs...)
		cmds = addCommand(cmds, r.c.Name, p.Command, pnpmGroup(f.Tool, r.c, p), tierOf(kind, f.Tool, pkg))
		if len(covNames) > 0 {
			lockstep = append(lockstep, finding.LockstepNote(r.c.Name, covNames, r.to, r.was, f.Tool, finding.OverrideKey(f.Tool, f.workspace), r.checked, true))
			lockstepOwners = append(lockstepOwners, append([]string{r.c.Name}, covNames...))
		}
		if r.refused != nil {
			lockstep = append(lockstep, finding.LockstepRefusedNote(r.c.Name, r.refused.Covers, r.refused.To, r.refused.Has))
			lockstepOwners = append(lockstepOwners, append([]string{r.c.Name}, r.refused.Covers...))
		}
		if kind == StepRefresh && p.Pinned && !freed && !p.OverrideBlocked {
			// A newer holder inside its own range can allow the fix, so its
			// refresh runs before the override (ruling R646). With an
			// override in the lock file that keeps out the fix, a newer
			// holder does not help.
			for _, h := range p.TryFirst {
				pending = append(pending, pendingHolder{h, tierOf(kind, f.Tool, pkg)})
			}
		}
		if p.Check != "" && !slices.Contains(s.Checks, p.Check) {
			s.Checks = append(s.Checks, p.Check)
		}
		if p.Unsafe {
			notes.addNamed(finding.UnsafeNote, r.c.Name)
		}
		for _, n := range p.Notes {
			if p.OverrideBlocked {
				// The note holds the command for this package, and a joined
				// note would show it with <name> and <version> in it.
				notes.addOwn(n, r.c.Name)
				continue
			}
			notes.add(n, r.c.Name, r.to)
		}
		if f.Tool == finding.ToolGo {
			// The records that need an untagged commit are named (R652).
			if n := finding.PseudoNote(r.c.Name, r.to, recordsAt(r.fs, r.to)); n != "" {
				notes.add(n, r.c.Name, r.to)
			}
		}
		if n, cause := raiseOf(r); n != "" {
			notes.addCaused(n, r.c.Name, r.to, cause, slices.ContainsFunc(rows, func(o *planRow) bool { return o.c.Name == cause }))
		}
		if n := peerNote(f.Tool, r); n != "" && kind != StepUpdate {
			notes.addOwn(n, r.c.Name)
		}
		if p.OverrideBlocked {
			// Its override exists, and its note says to change it, so the
			// snippet and the stays-old step must not add a second row.
			continue
		}
		if !p.Refresh {
			continue
		}
		// A package that the update step frees has its own note, which
		// already names the override, so it stays out of the stays-old step
		// as a held package does.
		if p.Pinned || freed {
			held = append(held, r)
			continue
		}
		if p.Command == "" {
			noCmd, viasNo = append(noCmd, r), addVia(viasNo, pkg.Via)
		} else {
			withCmd, viasWith = append(withCmd, r), addVia(viasWith, pkg.Via)
		}
	}
	for _, h := range pending {
		holder := rowOf(h.Name)
		// A holder that the remove step removes is not updated.
		if hasArg(cmds, h.Command) || slices.ContainsFunc(holder, func(r *planRow) bool { return r.kind == StepRemove }) {
			continue
		}
		var row *planRow
		if len(holder) > 0 {
			row = holder[0]
		}
		cmds = addCommand(cmds, h.Name, h.Command, holderGroup(f.Tool, h.Holder, row), h.tier)
	}
	s.Commands = renderCommands(f.Tool, cmds)
	s.addList(notes)
	for i, n := range lockstep {
		s.addOwned(n, lockstepOwners[i])
	}
	if f.Tool == finding.ToolPnpm && len(s.Commands) > 1 && slices.ContainsFunc(cmds, func(c planCommand) bool { return c.group != "" }) {
		s.addNotes(PnpmSplitNote)
	}
	if f.Tool == finding.ToolPnpm && slices.ContainsFunc(s.Commands, func(c string) bool { return strings.HasPrefix(c, "pnpm update ") }) {
		s.addNotes(PnpmRangesNote)
	}
	if tiers := commandTiers(cmds); len(tiers) > 1 {
		s.addNotes(TierSplitNote)
	}
	if slices.ContainsFunc(s.Commands, func(c string) bool { return strings.HasPrefix(c, "go get ") }) {
		// The findings may carry the note with the Dockerfiles named (R653).
		var all []finding.Finding
		for _, r := range rows {
			all = append(all, r.fs...)
		}
		s.addNotes(finding.GoLineNoteOf(all))
		// The go get command of a step holds every module of the step.
		var modules int
		for _, c := range cmds {
			if strings.HasPrefix(c.prefix, "go get ") {
				modules += len(c.args)
			}
		}
		if modules > 1 {
			s.addNotes(finding.GoGetNamesNote)
		}
		// go get sets the exact version, so a step can undo another one:
		// when the folder has several modules and either this step names one
		// module (the others are in other steps) or there is more than one
		// go get step (R642).
		if goGets.modules > 1 && (modules == 1 || goGets.steps > 1) {
			s.addNotes(finding.GoGetSetsNote)
		}
	}
	if len(s.Checks) > 0 {
		// Added here and not through notes, because the note must stay once
		// and as it is: noteList would put a package named "pip" in it.
		s.addNotes(pipVenvNote)
	}
	switch {
	case f.Tool == finding.ToolYarn && len(noCmd) > 0 && len(withCmd) > 0:
		s.addNotes(staysOldNote(f, viasWith, false),
			listNames(rowNames(noCmd))+": "+staysOldNote(f, viasNo, true))
	case len(noCmd)+len(withCmd) > 0:
		vias := viasWith
		for _, v := range viasNo {
			vias = addVia(vias, v)
		}
		s.addNotes(staysOldNote(f, vias, len(withCmd) == 0))
	}
	if kind == StepRefresh && len(noCmd)+len(withCmd)+len(held) > 0 {
		s.Override = overrideSnippet(f, slices.Concat(withCmd, noCmd, held))
	}
	if kind != StepRefresh && len(held)+len(covered) > 0 {
		// A package in another major has no command, because a refresh stays
		// inside the ranges of its parents. The override is the way to move
		// it, so a major step gives the row, and a note that its parents may
		// not work with the new major (ruling R647). A package that its
		// holder brings has its row too, as the fallback of the move of the
		// holder (R645), and no such note: the holder asks for its own
		// version of it. Only a major step has held packages.
		if s.Override = overrideSnippet(f, slices.Concat(held, covered)); s.Override != "" && len(held) > 0 {
			var older noteList
			for _, r := range held {
				older.addNamed(parentsMajorNote, r.c.Name)
			}
			s.addList(older)
		}
	}
	// npm and pnpm take the newest version that a range allows, so a step
	// with a command says so, with the cooldown that the repo asks for
	// (R722). Words only.
	if n := newestNote(kind, f.Tool); n != "" && len(s.Commands) > 0 {
		s.addNotes(n)
		s.addNotes(f.cooldown.notes()...)
		// The second form of the commands keeps the cooldown (R728). The
		// commands are Flare's own, and the option holds only a date that
		// Flare built from a number, so no text of a file goes into it.
		if date := f.cooldown.beforeDate(f.Tool, f.now); date != "" {
			for _, c := range s.Commands {
				s.CooldownCommands = append(s.CooldownCommands, c+" --before="+date)
			}
			s.CooldownDays = f.cooldown.days
			s.addNotes(cooldownCommandNote(f.cooldown.days, f.cooldown.file, date))
		}
	}
	s.settleNotes()
	return s
}

// parentsMajorNote is the note of a package in a major step that only an
// override can move: its parents ask for an older major version.
const parentsMajorNote = "Its parents ask for an older major version, and Flare cannot check that they work with the fixed version. Check how they use it before you set the override, and run your tests after."

// lockstepPair is a held row and the one holder row whose move fixes it.
type lockstepPair struct{ held, holder *planRow }

// lockstepPairs finds the held packages whose one holder asks for exactly its
// own version of them, when an update or major step of the same folder moves
// that holder to a version below the fix of the held package, in the major
// line of that fix (ruling R645). A held package that an override of the lock
// file keeps out is not lifted, because a newer holder does not help it. A
// holder with a second pinning package, one that moves to the fix or above
// already, or two candidate rows, is left to the old rules (R465 and R605).
// The rows must be prepared.
func lockstepPairs(rows []*planRow) []lockstepPair {
	var pairs []lockstepPair
	for _, r := range rows {
		// A held package is a row of the refresh step, or of the major step
		// when its fix is in another major than the version that it has: its
		// holder, with the same version, then moves to that major too.
		if r.kind != StepRefresh && r.kind != StepMajor || r.c.Dep == nil || r.to == "" {
			continue
		}
		p := finding.FixOfDep(r.c, r.c.Name, r.to)
		if !p.Pinned || !p.Lockstep || p.HeldBy == nil || p.OverrideBlocked {
			continue
		}
		var holders []*planRow
		for _, h := range rows {
			if h.kind != StepUpdate && h.kind != StepMajor || h.c.Name != p.HeldBy.Name || h.to == "" {
				continue
			}
			if p.HeldBy.Version != "" && h.c.Version != p.HeldBy.Version {
				continue
			}
			if above(h.c, r.to, h.to) && sameLine(h.c, h.to, r.to) {
				holders = append(holders, h)
			}
		}
		if len(holders) == 1 {
			pairs = append(pairs, lockstepPair{r, holders[0]})
		}
	}
	return pairs
}

// lockstepMove is the move of one holder row: the version that fixes every
// package that it covers, and those packages in row order.
type lockstepMove struct {
	holder *planRow
	to     string
	held   []*planRow
}

// lockstepMoves joins the pairs of each holder row into one move, whose
// target is the highest fix of the packages that it covers.
func lockstepMoves(pairs []lockstepPair) []*lockstepMove {
	var moves []*lockstepMove
	byHolder := map[*planRow]*lockstepMove{}
	for _, p := range pairs {
		m := byHolder[p.holder]
		if m == nil {
			m = &lockstepMove{holder: p.holder, to: p.holder.to}
			byHolder[p.holder] = m
			moves = append(moves, m)
		}
		if above(p.holder.c, p.held.to, m.to) {
			m.to = p.held.to
		}
		m.held = append(m.held, p.held)
	}
	return moves
}

// checkOf gives what the engine found about the version of a move, from the
// findings of the holder row (ApplyLockstep, R719), or nil when no finding
// carries it for that version: a plan of findings that the engine did not
// check keeps the words of R645.
func checkOf(m *lockstepMove) *finding.Lockstep {
	for _, f := range m.holder.fs {
		if f.Lockstep != nil && f.Lockstep.To == m.to {
			return f.Lockstep
		}
	}
	return nil
}

// liftLockstep raises the target of each holder that lockstepPairs finds to
// the fix of the packages that it pins, so that the holder brings them at the
// fixed version, and takes those packages out of their own steps (ruling
// R645). Flare reads no registry, so it cannot prove that the holder has that
// version; the note of the step says what to use when it does not, and the
// step keeps the override row of each package as the fallback. When the
// engine found a flaw of the holder at that version, the holder is not moved
// and its row gets the sentence that names the flaw (R719).
func liftLockstep(rows []*planRow) {
	for _, m := range lockstepMoves(lockstepPairs(rows)) {
		check := checkOf(m)
		if check != nil && !check.Moved() {
			m.holder.refused = check
			continue
		}
		m.holder.was, m.holder.to = m.holder.to, m.to
		m.holder.checked = check != nil && check.Checked
		m.holder.covers = m.held
		for _, h := range m.held {
			h.coveredBy = m.holder
		}
	}
}

// LockstepLifts gives the moves of holders that the repo plans of these
// findings make (R645), for the engine to check against the records of each
// holder and to give to the actions (finding.ApplyLockstep, R718). It reads
// the findings as the things do: hidden findings and advisories are in no plan.
func LockstepLifts(fs []finding.Finding) []finding.LockstepLift {
	// Build gives each thing its findings most urgent first, and buildPlan
	// adds the rows in that order, so the same order here makes the action
	// name the covered packages as the plan does.
	sorted := slices.Clone(fs)
	sort.SliceStable(sorted, func(i, j int) bool { return MoreUrgent(sorted[i], sorted[j]) })
	groups := map[string]*planGroup{}
	var order []*planGroup
	for _, f := range sorted {
		if f.Tier == finding.Hidden || f.Component.Kind != inventory.KindPackage || IsAdvisory(f) {
			continue
		}
		key, g := groupOf(f)
		if have, ok := groups[key]; ok {
			g = have
		} else {
			groups[key] = g
			order = append(order, g)
		}
		g.add(f)
	}
	var out []finding.LockstepLift
	for _, g := range order {
		g.prepare()
		for _, m := range lockstepMoves(lockstepPairs(g.rows)) {
			l := finding.LockstepLift{Holder: m.holder.c, Lockstep: finding.Lockstep{To: m.to, From: m.holder.to}}
			for _, h := range m.held {
				l.Covers = append(l.Covers, h.c.Name)
			}
			out = append(out, l)
		}
	}
	return out
}

// sameLine says that two versions of a package are in one major line. A
// version that cannot be read is in no line, so nothing is joined on a guess.
func sameLine(c inventory.Component, a, b string) bool {
	x, err1 := version.Major(compareEcosystem(c), a)
	y, err2 := version.Major(compareEcosystem(c), b)
	return err1 == nil && err2 == nil && x != "" && x == y
}

// parentMoved returns the version that the update step moves the parent of
// a held package to: the row of that name and, when the lock file names the
// version of the parent, of that version. A name with two copies in the
// update step and no version to tell them apart is not a match, because
// Flare cannot tell which copy holds the package.
func parentMoved(holder *inventory.Requirer, updated map[string][]*planRow) (string, bool) {
	if holder == nil {
		return "", false
	}
	var found []*planRow
	for _, r := range updated[holder.Name] {
		if holder.Version == "" || r.c.Version == holder.Version {
			found = append(found, r)
		}
	}
	if len(found) != 1 || found[0].to == "" {
		return "", false
	}
	return found[0].to, true
}

// addVia adds a parent that the list does not have yet.
func addVia(vias []string, v string) []string {
	if v == "" || slices.Contains(vias, v) {
		return vias
	}
	return append(vias, v)
}

// rowNames gives the names of rows, each once.
func rowNames(rows []*planRow) []string {
	var out []string
	for _, r := range rows {
		if !slices.Contains(out, r.c.Name) {
			out = append(out, r.c.Name)
		}
	}
	return out
}

// maxNoteNames is how many names a joined note lists before "and N more".
const maxNoteNames = 5

// listNames writes names as "a", "a and b", "a, b and c", or after
// maxNoteNames names "a, b, c, d, e and 3 more".
func listNames(names []string) string {
	if len(names) > maxNoteNames {
		return strings.Join(names[:maxNoteNames], ", ") + " and " + strconv.Itoa(len(names)-maxNoteNames) + " more"
	}
	if len(names) <= 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// stepNote is one note of a step while the step is built. One real step had
// 76 notes for 85 packages, almost all the same sentence with another name
// and version (review of the plan, fix round 1), so notes that differ only in
// the package name and fixed version become one note that lists the names.
type stepNote struct {
	// template is the note with the name and the fixed version replaced by
	// <name> and <version>.
	template string
	names    []string
	// texts are the notes as finding.FixOfDep wrote them, each once.
	texts []string
	// named is set for a note that never holds the name (UnsafeNote), so
	// the names always go in front of it.
	named bool
	// also are owners that are not names of the note: the packages that the
	// note explains although it is written for one name (addCaused).
	also []string
	// general is set for a note that has no owner, although one name wrote
	// it, so the short form never cuts it.
	general bool
}

// noteList holds the notes of a step in the order of their first package.
type noteList []*stepNote

// add puts the note of one package in the list.
func (l *noteList) add(text, name, to string) {
	t := replaceToken(text, name, "<name>", nameInside, nameAfter)
	if to != "" {
		t = replaceToken(t, to, "<version>", versionInside, versionAfter)
	}
	l.put(&stepNote{template: t, names: []string{name}, texts: []string{text}})
}

// addCaused puts the note of one package that another package of the step
// causes: both own it, so it stays while either of them is shown. A cause
// that is no row of the step is no owner, and then the note is general, as a
// note with no package to keep it would be cut with its package while the
// command that needs it stays.
func (l *noteList) addCaused(text, name, to, cause string, causeInStep bool) {
	t := replaceToken(text, name, "<name>", nameInside, nameAfter)
	if to != "" {
		t = replaceToken(t, to, "<version>", versionInside, versionAfter)
	}
	n := &stepNote{template: t, names: []string{name}, texts: []string{text}}
	if causeInStep {
		n.also = []string{cause}
	} else {
		n.general = true
	}
	l.put(n)
}

// addNamed puts a note that the names go in front of.
func (l *noteList) addNamed(text, name string) {
	l.put(&stepNote{template: text, names: []string{name}, texts: []string{text}, named: true})
}

// addOwn puts a note that is never joined with the note of another package,
// because it holds a command that must stay whole.
func (l *noteList) addOwn(text, name string) {
	l.put(&stepNote{template: text, names: []string{name}, texts: []string{text}})
}

func (l *noteList) put(n *stepNote) {
	for _, have := range *l {
		if have.template != n.template || have.named != n.named || have.general != n.general {
			continue
		}
		for _, a := range n.also {
			if !slices.Contains(have.also, a) {
				have.also = append(have.also, a)
			}
		}
		if !slices.Contains(have.names, n.names[0]) {
			have.names = append(have.names, n.names[0])
		}
		if !slices.Contains(have.texts, n.texts[0]) {
			have.texts = append(have.texts, n.texts[0])
		}
		return
	}
	*l = append(*l, n)
}

// render writes the notes. A note that names no package is shown once as it
// is; a note of one package keeps its own words; a note of several packages
// lists their names in front of the template.
func (l noteList) render() []string {
	out, _ := l.renderOwned()
	return out
}

// ownersOf are the packages that a note was written for.
func ownersOf(n *stepNote) []string {
	if n.general {
		return []string{}
	}
	return append(slices.Clone(n.names), n.also...)
}

// renderOwned is render with the names of the packages that each note was
// written for, in the same order. The owners come from the packages that
// added the note, never from the words of the note (R648).
func (l noteList) renderOwned() ([]string, [][]string) {
	out := []string{}
	owners := [][]string{}
	for _, n := range l {
		switch {
		case n.named:
			out = append(out, listNames(n.names)+": "+n.template)
			owners = append(owners, ownersOf(n))
		case !strings.Contains(n.template, "<name>"):
			out = append(out, n.texts[0])
			owners = append(owners, ownersOf(n))
		case len(n.names) == 1:
			for _, t := range n.texts {
				out = append(out, t)
				owners = append(owners, ownersOf(n))
			}
		default:
			out = append(out, listNames(n.names)+": "+n.template)
			owners = append(owners, ownersOf(n))
		}
	}
	return out, owners
}

// The characters that can sit next to a name or a version inside the same
// word. A name is a word only when the characters around it are not name
// characters ("a" is not replaced inside "Change"), but "@" may follow it, as
// in 'x@1.2.3'. A "." ends a word only when no letter or digit follows it,
// so "x." at the end of a sentence is the name x, and "x.y" is not.
func nameInside(c byte) bool {
	return isAlnum(c) || strings.IndexByte("-_./@~", c) >= 0
}

func nameAfter(c byte) bool {
	return isAlnum(c) || strings.IndexByte("-_/~", c) >= 0
}

func versionInside(c byte) bool {
	return c >= '0' && c <= '9' || c == '.'
}

func versionAfter(c byte) bool {
	return isAlnum(c)
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// replaceToken replaces each whole-word tok in s with repl. inside tells
// which characters before tok make it part of a longer word, and after which
// characters after it do.
func replaceToken(s, tok, repl string, inside, after func(byte) bool) string {
	if tok == "" {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		j := strings.Index(s[i:], tok)
		if j < 0 {
			b.WriteString(s[i:])
			break
		}
		j += i
		end := j + len(tok)
		before := j == 0 || !inside(s[j-1])
		behind := end == len(s) || !after(s[end]) && (s[end] != '.' || end+1 == len(s) || !isAlnum(s[end+1]))
		if before && behind {
			b.WriteString(s[i:j])
			b.WriteString(repl)
			i = end
			continue
		}
		b.WriteString(s[i : j+1])
		i = j + 1
	}
	return b.String()
}

// otherSteps are the Go version steps, with the action that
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
		s := PlanStep{Kind: StepOther, Title: a.Title, Commands: []string{}, Checks: []string{}, Packages: []PlanPackage{pkgOf(r)}}
		// The steps are general notes, so note_packages stays aligned (R648),
		// and the folder of the plan is not repeated (R613).
		_, runIn := finding.RunInStepOf(r.c)
		for _, n := range a.Steps {
			if runIn == "" || n != runIn {
				s.addNotes(n)
			}
		}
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
	// group keeps commands with one prefix apart: the names of a pnpm
	// refresh that an importer lists (pnpmGroup).
	group string
	// tier keeps the commands of a major step apart by the tier of their
	// packages (tierOf), so that the urgent move can run alone.
	tier string
}

// TierSplitNote says why a major step has several commands that look alike:
// one move to a new major version can break a build, and the urgent ones must
// not wait for the others or carry them (harness dry run 2, P14).
const TierSplitNote = "Run the commands one at a time, first one first. They are in order of urgency, and the first one fixes the most urgent packages without the others."

// tierOf is the tier that keeps a command apart from the commands of other
// tiers: the tier of the package in a major step of a pnpm project, and "" in
// every other step and tool, where one command for all packages stays. npm
// stops with ERESOLVE when a command moves one package of a peer pair (react
// and react-dom) and not the other, yarn and pip can fail the same way, and
// go get sets exact versions, so a second go get can lower a module that the
// first one raised (rulings R642 and R644). pnpm only warns about a peer range.
func tierOf(kind, tool string, p PlanPackage) string {
	if kind != StepMajor || tool != finding.ToolPnpm {
		return ""
	}
	return p.Tier
}

// commandTiers gives the distinct tiers of the commands of a step.
func commandTiers(cmds []planCommand) []string {
	var out []string
	for _, c := range cmds {
		if !slices.Contains(out, c.tier) {
			out = append(out, c.tier)
		}
	}
	return out
}

// PnpmSplitNote says why a pnpm refresh step has two commands that look
// alike. pnpm 10 and 11.0 to 11.7 keep only the direct names of one command
// when it lists one, and then resolve again only their subtrees, so an
// indirect name in the same command does not move (pnpm issue 12103, fixed in
// pnpm 11.8.0). Two commands are right for every pnpm version.
const PnpmSplitNote = "Run all the pnpm update commands, one after the other. They stay apart on purpose: pnpm 10 and early pnpm 11 update only the direct dependencies of a command that lists one."

// PnpmRangesNote is the note of a step with a pnpm update command. pnpm 10
// has no option that keeps the ranges of package.json as they are for
// "pnpm update" (checked with "pnpm update --help"), so the command writes
// the new versions there too, also in a refresh that changes only the lock
// file (agent dry run 2, P10, ruling R655).
const PnpmRangesNote = "pnpm update also writes the new versions into the ranges of package.json. Expect that diff, and commit it with the lock file."

// peerNote is the note of a pnpm package that the lock file shows only as an
// auto-installed peer (DepInfo.PeerOf, ruling R656): an override may not
// move it, because pnpm picks the peer by the version of the project, and
// the sure way is to list the package in the package.json of the project
// that lists its parent, when an importer lists a parent (PeerDirect), else
// the package.json of the project. It is "" for any other row.
func peerNote(tool string, r *planRow) string {
	d := r.c.Dep
	if tool != finding.ToolPnpm || d == nil || len(d.PeerOf) == 0 || r.to == "" {
		return ""
	}
	var parents []string
	for _, p := range d.PeerOf {
		if i := strings.LastIndex(p, "@"); i > 0 && !slices.Contains(parents, p[:i]) {
			parents = append(parents, p[:i])
		}
	}
	if len(parents) == 0 {
		return ""
	}
	where := "your project"
	if len(d.PeerDirect) > 0 {
		where = "the project that lists " + d.PeerDirect[0]
	}
	return "pnpm installed " + r.c.Name + " as a peer of " + listNames(parents) + ". An override may not move it. Add " +
		r.c.Name + " at " + r.to + " or later to the package.json of " + where + "."
}

// holderGroup is the group of the refresh of a holder (R646). Only pnpm has
// groups. The group of the holder's own row in the folder decides, because
// that is the NameDirect that the scan read for the name; with no row, a
// holder that heads the chain of the held package is listed by an importer.
// Flare does not know it for any other holder, so its refresh gets a command
// of its own, never merged with other names, as pnpm 10 would then update
// only the direct ones (PnpmSplitNote).
func holderGroup(tool string, h finding.Holder, row *planRow) string {
	if tool != finding.ToolPnpm {
		return ""
	}
	switch {
	case row != nil && row.c.Dep != nil && row.c.Dep.NameDirect, row == nil && h.Direct:
		return "direct"
	case row != nil && row.c.Dep != nil && row.c.Dep.DirectKnown:
		return ""
	}
	return "own:" + h.Name
}

// pnpmGroup is the group of a refresh command of a pnpm package: "direct" when
// an importer lists the name (at any version, so also for a copy that only a
// parent brings in), else "". Any other command has no group.
func pnpmGroup(tool string, c inventory.Component, p finding.DepFix) string {
	if tool == finding.ToolPnpm && p.Refresh && c.Dep != nil && c.Dep.NameDirect {
		return "direct"
	}
	return ""
}

// addCommand adds the command of one package. Commands that share all text
// before their first quoted argument become one command with all the
// arguments, as the tools allow (npm install, pnpm update, yarn up, poetry
// update, pipenv install, pip install and go get take many packages). One
// name goes in one command only once, so two copies of one name with two
// fixes get two commands, and the tool is never asked for two versions of
// one package at once. A package with no command adds nothing. Commands of
// two groups never join, even with one prefix.
func addCommand(cmds []planCommand, name, cmd, group, tier string) []planCommand {
	if cmd == "" {
		return cmds
	}
	prefix, arg := cmd, ""
	if i := strings.IndexByte(cmd, '\''); i >= 0 {
		prefix, arg = cmd[:i], cmd[i:]
	}
	for i := range cmds {
		c := &cmds[i]
		if c.prefix != prefix || c.group != group || c.tier != tier || arg == "" {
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
	c := planCommand{prefix: prefix, group: group, tier: tier}
	if arg != "" {
		c.args, c.names = []string{arg}, []string{name}
	}
	return append(cmds, c)
}

// hasArg says whether the commands already have the quoted argument of cmd
// after the same text, in any group.
func hasArg(cmds []planCommand, cmd string) bool {
	i := strings.IndexByte(cmd, '\'')
	if i < 0 {
		return false
	}
	return slices.ContainsFunc(cmds, func(c planCommand) bool { return c.prefix == cmd[:i] && slices.Contains(c.args, cmd[i:]) })
}

// renderCommands writes the combined commands. uv takes one package for each
// --upgrade-package option, so the option is repeated
// (https://docs.astral.sh/uv/reference/cli/#uv-lock--upgrade-package). After
// go get, go mod tidy removes what the new versions no longer need
// (https://go.dev/ref/mod#go-mod-tidy).
func renderCommands(tool string, cmds []planCommand) []string {
	// The most urgent tier comes first, and in a tier the names that no
	// importer lists, so that the order of two commands with one prefix does
	// not depend on the order of the packages.
	slices.SortStableFunc(cmds, func(a, b planCommand) int {
		return cmp.Or(tierRank[b.tier]-tierRank[a.tier], strings.Compare(a.group, b.group))
	})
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

// staysOldNote is the step for a refreshed package that stays old, once for
// the packages of a step (once for those with a command and once for those
// without, in a Yarn step that has both): what finding.FixOfDep says for
// each package (rulings R148 and R150), with the parent named when the step
// has one, or pointed to on each row when it has several.
func staysOldNote(f PlanFolder, vias []string, noCommand bool) string {
	tool, lock := f.Tool, f.LockFile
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
	key := finding.OverrideKey(f.Tool, f.workspace)
	if noCommand && tool == finding.ToolYarn {
		return "Update " + parent + ", or set each package to its fixed version or later in " + key + " and run yarn install."
	}
	if key == "" {
		return "If " + lock + " still has an older version of a package, update " + parent + "."
	}
	return "If " + lock + " still has an older version of a package, update " + parent + ", or set it to its fixed version or later in " + key + "."
}

// overridePin is one row of an override snippet: the package name, the
// lowest installed version that the row moves (only for a tool that takes a
// range in the key) and the fixed version.
type overridePin struct{ name, from, to string }

// overrideSnippet is the text that pins the packages of a refresh step at
// their fixed versions in the override key of the tool (the sources are
// those of finding.OverrideKey), or "" for a tool with no override. A
// package whose name or version is not safe in a shell is left out, because
// the snippet is copied into a file as it is.
//
// npm and pnpm take a version range in the key, so their rows move only the
// old copies: "x@>=1.0.0 <1.0.5": "1.0.5" leaves a copy of x 2.x where it
// is (ruling R460). Yarn and uv take only a name, so they keep one row for
// each name, and a name with two different fixes is left out, because one
// row for both copies would move one of them to a version that it was not
// fixed in.
func overrideSnippet(f PlanFolder, rows []*planRow) string {
	tool := f.Tool
	var pins []overridePin
	if tool == finding.ToolNPM || tool == finding.ToolPnpm {
		pins = rangePins(rows)
	} else {
		pins = namePins(rows)
	}
	if len(pins) == 0 {
		return ""
	}
	lines := make([]string, len(pins))
	for i, p := range pins {
		key := p.name
		if p.from != "" {
			key += "@>=" + p.from + " <" + p.to
		}
		lines[i] = `  "` + key + `": "` + p.to + `"`
	}
	switch tool {
	case finding.ToolNPM, finding.ToolYarn:
		key := "overrides"
		if tool == finding.ToolYarn {
			key = "resolutions"
		}
		return `"` + key + `": {` + "\n" + strings.Join(lines, ",\n") + "\n}"
	case finding.ToolPnpm:
		if !f.workspace {
			return "\"pnpm\": {\n  \"overrides\": {\n" + indent(lines) + "\n  }\n}"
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

// indent puts two more spaces before each line of an override row and joins
// the rows with the comma that JSON needs.
func indent(lines []string) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = "  " + l
	}
	return strings.Join(out, ",\n")
}

// pinnable reports whether a row can go into an override snippet: it has a
// fix, and its name and fixed version are safe in a shell.
func pinnable(r *planRow) bool {
	return r.to != "" && !finding.FixOfDep(r.c, r.c.Name, r.to).Unsafe
}

// namePins gives one pin for each name, for a tool whose override key is a
// name only. A name with two different fixes gets no pin.
func namePins(rows []*planRow) []overridePin {
	var pins []overridePin
	skip := map[string]bool{}
	for _, r := range rows {
		if !pinnable(r) || skip[r.c.Name] {
			continue
		}
		if i := slices.IndexFunc(pins, func(p overridePin) bool { return p.name == r.c.Name }); i >= 0 {
			if pins[i].to != r.to {
				pins = slices.Delete(pins, i, i+1)
				skip[r.c.Name] = true
			}
			continue
		}
		pins = append(pins, overridePin{name: r.c.Name, to: r.to})
	}
	return pins
}

// rangePins gives one pin for each name and major line of the fix, from the
// lowest installed version to the highest fix of that line. npm and pnpm
// apply a range key to every dependency whose range intersects it, and when
// two keys of one name intersect one dependency they apply only one of them,
// so two copies of one line get one row, to the highest fix: within one line
// that fix also fixes the lower copy (finding.Group joins the fixes of a
// line in the same way, ruling R453). A refresh step holds only fixes in the
// installed major, so each row stays inside one line, and a copy in another
// line keeps its own row. The installed version goes into the key, so it
// must pass the same shell check as a fixed version.
func rangePins(rows []*planRow) []overridePin {
	var pins []overridePin
	lines := []string{}
	for _, r := range rows {
		if !pinnable(r) || finding.FixOfDep(r.c, r.c.Name, r.c.Version).Unsafe {
			continue
		}
		line, err := version.Major(compareEcosystem(r.c), r.to)
		if err != nil || line == "" {
			// A fix whose line cannot be read is a line of its own, so that
			// no two copies are joined on a guess.
			line = "\x00" + r.to
		}
		line = r.c.Name + "\x00" + line
		i := slices.Index(lines, line)
		if i < 0 {
			lines = append(lines, line)
			pins = append(pins, overridePin{name: r.c.Name, from: r.c.Version, to: r.to})
			continue
		}
		if above(r.c, pins[i].from, r.c.Version) {
			pins[i].from = r.c.Version
		}
		if above(r.c, r.to, pins[i].to) {
			pins[i].to = r.to
		}
	}
	return pins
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
// folder names both files. The folder's steps must be set first, because
// some steps change the manifest too (changesManifest), and a commit of the
// lock file alone would leave that change out.
func closing(f PlanFolder) string {
	files := f.LockFile
	switch {
	case f.Tool == finding.ToolGo:
		files = "go.mod and go.sum"
	case files == "":
		files = "the lock file"
	}
	if changesManifest(f) {
		files = filepath.Base(manifestPath(f.LockFile, f.Tool)) + " and " + files
	}
	return "Then run your tests, commit " + files + ", and press Scan now."
}

// changesManifest reports whether a folder has a step that changes the
// manifest next to its lock file. For npm, pnpm and Yarn, the commands of an
// update and a major step write the new version into package.json, and a
// remove step takes the package out of it; for pipenv, pipenv install writes
// the Pipfile in the same way. A refresh step stays inside the ranges of the
// manifest, and the uv and poetry commands change only the lock file (their
// "raise the constraint" is a note, for when the command is not enough).
// pip and Go have no manifest apart from the file the closing line names.
func changesManifest(f PlanFolder) bool {
	switch f.Tool {
	case finding.ToolNPM, finding.ToolPnpm, finding.ToolYarn, finding.ToolPipenv:
	default:
		return false
	}
	return slices.ContainsFunc(f.Steps, func(s PlanStep) bool {
		return s.Kind == StepRemove || s.Kind == StepUpdate || s.Kind == StepMajor
	})
}

// raiseOf is the sentence that says why the version of a Go module row is
// above its own fix: the fix of another module needs it (R641). It reads the
// finding whose fix is the version of the row, and is "" for any other row. It also gives the module that needs the raise.
func raiseOf(r *planRow) (note, cause string) {
	for _, f := range r.fs {
		if f.Fix.Version == r.to {
			if n := finding.RaiseNote(r.c.Name, f.Fix); n != "" {
				return n, f.Fix.NeededBy
			}
		}
	}
	return "", ""
}

// recordsAt gives the IDs of the findings whose own fix is the version to,
// and of all findings when none is (the version was raised for another
// module, R641).
func recordsAt(fs []finding.Finding, to string) []string {
	var ids, all []string
	for _, f := range fs {
		all = append(all, f.VulnID)
		if strings.TrimPrefix(f.Fix.Version, "v") == strings.TrimPrefix(to, "v") {
			ids = append(ids, f.VulnID)
		}
	}
	if len(ids) == 0 {
		return all
	}
	return ids
}

// goGetScope is what the go get steps of one folder change: how many
// distinct modules (a module with a fix in its own major and in a new major
// is two rows and one module, R608) and how many steps have a go get command.
type goGetScope struct{ modules, steps int }
