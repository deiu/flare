package finding

// This file holds the one target of a holder that asks for exactly its own
// version of the packages that it brings (ruling R645). The repo plan
// (internal/things) decides the move, because only the plan sees the steps
// of a folder; the engine checks the records of the holder at the new version
// and gives the result to ApplyLockstep, so that the action of the holder
// names the same version as the plan (rulings R718 and R719).

import (
	"strings"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/version"
)

// Lockstep is the move of a holder to a version that fixes the packages that
// it pins to its own version, as the repo plan decides it, with what the
// feed says about that version. It is on every finding of the holder copy
// whose fix is in the line of the move. The plan reads it to word the move,
// and to leave it out when the version has a flaw (R719).
type Lockstep struct {
	// To is the version that the plan moves the holder to, and From the
	// target that the holder had before the move.
	To   string `json:"to"`
	From string `json:"from"`
	// Covers are the names of the held packages that the move fixes.
	Covers []string `json:"covers"`
	// Checked is set when the records of the holder could be read, so the
	// feed was checked at To. Has names the records that affect To with
	// proof; with any, the holder is not moved.
	Checked bool     `json:"checked,omitempty"`
	Has     []string `json:"has,omitempty"`
}

// Moved says that the holder moves to To: the check found no record that
// affects To, or the records could not be read (the old words of R645 then
// say that Flare did not check it).
func (l *Lockstep) Moved() bool {
	return l != nil && len(l.Has) == 0
}

// LockstepLift is one move that the repo plan decides, for the holder copy
// Holder (its name, version and lock file).
type LockstepLift struct {
	Holder inventory.Component
	Lockstep
}

// ApplyLockstep gives each finding of a holder copy that the plan moves the
// move, and the action of the plan: the command of the moved version and the
// sentence that says why, with the fallback (R718). A finding of the holder
// whose fix is in another line keeps its action, because the plan moves only
// the row of that line. A move that the check refused leaves the action as it
// is and adds the sentence that names the records (R719). The finding's own
// fix does not change, so the flaw list and the harness still name the
// version that fixes the flaw itself, and the key does not change.
func ApplyLockstep(fs []Finding, lifts []LockstepLift) {
	for _, l := range lifts {
		for i := range fs {
			f := &fs[i]
			if !sameCopy(f.Component, l.Holder) || f.Action.Type != ActionBumpDependency || f.Fix.Version == "" || !sameMajor(f.Fix.Version, l.To) {
				continue
			}
			ls := l.Lockstep
			ls.Covers = append([]string{}, l.Covers...)
			ls.Has = append([]string(nil), l.Has...)
			f.Lockstep = &ls
			c, name := f.Component, f.Component.Name
			tool := toolOf(c)
			workspace := c.Dep != nil && c.Dep.Workspace
			if !ls.Moved() {
				// The action keeps its own version; the sentence comes after
				// the "Run this in" step, which stays first (R613).
				at := 0
				if _, run := RunInStepOf(c); run != "" && len(f.Action.Steps) > 0 && f.Action.Steps[0] == run {
					at = 1
				}
				steps := append([]string{}, f.Action.Steps[:at]...)
				steps = append(steps, LockstepRefusedNote(name, ls.Covers, ls.To, ls.Has))
				f.Action.Steps = append(steps, f.Action.Steps[at:]...)
				continue
			}
			f.Action.Title = "Update " + name + " to " + ls.To
			if f.Fix.OtherMajor {
				f.Action.Title += " (a new major version)"
			}
			why := LockstepNote(name, ls.Covers, ls.To, ls.From, tool, OverrideKey(tool, workspace), ls.Checked, false)
			f.Action.Command, f.Action.Folder, f.Action.Steps = depFixWith(c, name, ls.To, why)
		}
	}
}

// sameCopy says that two components are one copy of a package: the same
// name and version in the same lock file.
func sameCopy(a, b inventory.Component) bool {
	return a.Ecosystem == b.Ecosystem && a.Name == b.Name && a.Version == b.Version && a.Location.Path == b.Location.Path
}

// sameMajor says that two npm versions are in one major line. A version that
// cannot be read is in no line, so nothing is joined on a guess.
func sameMajor(a, b string) bool {
	x, err1 := version.Major("npm", a)
	y, err2 := version.Major("npm", b)
	return err1 == nil && err2 == nil && x != "" && x == y
}

// joinNames writes names as "a", "a and b" or "a, b and c".
func joinNames(names []string) string {
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	return strings.Join(names, "")
}

// LockstepNote is the sentence of a move of a holder to a version that fixes
// the packages that it pins to its own version (R645). final is that version,
// the highest fix of the packages. Flare reads no registry, so it cannot know
// that the holder has a release at final. A wrong version fails in npm and
// pnpm and changes nothing, so the sentence gives the fallback: the target
// that the holder had before (old, left out when it is not a plain version),
// and the override of the packages, because an urgent flaw must not wait for
// a release. key is the place of the override. checked says that the engine
// read the records of the holder and none affects final (R719); without it
// the sentence says that Flare did not check. inPlan picks the end: a plan
// step has the override snippet, an action has none (R718).
func LockstepNote(holder string, pkgs []string, final, old, tool, key string, checked, inPlan bool) string {
	names := joinNames(pkgs)
	s := holder + " asks for exactly its own version of " + names + ", so Flare moves " + holder + " to " + final +
		", a version that fixes " + names + "."
	if checked {
		s += " The feed has no known flaw of " + holder + " " + final + ". If " + holder + " " + final + " does not exist, " +
			tool + " stops with an error and changes nothing; then "
	} else {
		s += " Flare did not check " + holder + " " + final + " for flaws of its own. If " + holder + " " + final + " does not exist, "
	}
	if versionRe.MatchString(old) {
		s += "use " + holder + " " + old + " and "
	}
	s += "set each of them to its fixed version or later in " + key
	if inPlan {
		return s + " (the snippet of this step)."
	}
	return s + " (the action of each of them names its fixed version)."
}

// LockstepRefusedNote is the sentence of a holder that the plan does not move,
// because the version that would fix the packages that it pins has flaws of
// its own in the feed (R719). The record IDs are text of the feed and go into
// this sentence only.
func LockstepRefusedNote(holder string, pkgs []string, final string, has []string) string {
	names := joinNames(pkgs)
	return holder + " asks for exactly its own version of " + names + ". " + holder + " " + final + " would fix " + names +
		", but it has " + strings.Join(has, ", ") + ", so Flare does not move " + holder + " to it."
}
