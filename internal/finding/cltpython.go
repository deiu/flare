package finding

import (
	"cmp"
	"regexp"
	"slices"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/version"
)

// This file holds the steps of the Command Line Tools Python (manager apple,
// R454 and R667). Apple ships its fixes as a Command Line Tools update, and
// Flare has no data on when that update comes. When Software Update has none,
// the person can only wait for Apple or use another Python for their work, so
// the steps say which other Python this Mac already has.

// cltTitle is the title of the action of the Command Line Tools Python.
// ApplyCommandLineToolsPython finds the action by it, so a finding that kept
// its own action (no fix, a malicious record, an unknown fix) is never
// changed.
const cltTitle = "Update the Command Line Tools"

// isCommandLineTools reports whether c is a runtime of the Command Line
// Tools. The runtime scan gives the manager apple only to their Python.
func isCommandLineTools(c inventory.Component) bool {
	return c.Kind == inventory.KindRuntime && c.Runtime != nil && c.Runtime.Manager == managerApple
}

// otherPython is a Python of this Mac that the steps may name: its version and
// where it comes from, in the words that a person knows.
type otherPython struct {
	version, source string
}

// pythonSources gives the words of each runtime manager whose Python the
// steps may name. It is a closed list: a manager that is not in it is never
// named, so no word of the scan other than the version reaches a step.
var pythonSources = map[string]string{
	"homebrew": "Homebrew",
	"pyenv":    "pyenv",
	"asdf":     "asdf",
	"official": "the python.org installer",
}

// finalPythonRe is a final Python release: numbers only. A pre-release
// (3.15.0a1) is not a Python to do your work with, so it is never named. The
// check also keeps any other text out of the step.
var finalPythonRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)

// cltSteps are the steps of the action. The card of the app shows about four
// lines and then the command (R664), so there are at most three short steps.
// The second one names other when it is set; else it says to install a
// current Python, and never that this Mac has none, because a runtime folder
// that Flare cannot read can hold one. low adds the last step, which is true
// only when no finding of this copy is above the list tier.
func cltSteps(other *otherPython, low bool) []string {
	second := "If there is none, Apple has not shipped a fix yet: install a current Python (brew install python, python.org or pyenv) and use it for your work."
	if other != nil {
		second = "If there is none, Apple has not shipped a fix yet: use Python " + other.version + " from " + other.source + ", which is on this Mac, for your work."
	}
	steps := []string{
		"Install the Command Line Tools update in System Settings, Software Update.",
		second,
	}
	if low {
		steps = append(steps, "Flare keeps this in the Low list, because only an update from Apple can fix this copy of Python.")
	}
	return steps
}

// pickOtherPython returns the Python of comps that the steps name for the
// Command Line Tools Python apple, or nil. A candidate is a python runtime of
// a manager in pythonSources, with a final version higher than apple's, whose
// line the end-of-life data does not mark as out of support, and whose path is
// not in flawed: a Python with a flaw of its own that Flare shows would send
// the person from one flaw to another, maybe the same one (a Homebrew 3.12.1
// still has a flaw that 3.12.6 fixes). A candidate on a
// line that the data marks as supported wins; with no data on its line, it
// counts only when the line is higher than apple's, because a line that the
// data does not know cannot be shown to get fixes, and a higher line at least
// has the fixes that apple's lacks. The highest version wins, then the path,
// so the choice does not depend on the order of the scan.
func pickOtherPython(apple inventory.Component, comps []inventory.Component, cycles []feed.EOLCycle, flawed map[string]bool) *otherPython {
	appleLine, err := cycleOf("python", feed.EcoRuntime, apple.Version)
	if err != nil {
		return nil
	}
	type candidate struct {
		c         inventory.Component
		supported bool
	}
	var cands []candidate
	for _, c := range comps {
		if c.Kind != inventory.KindRuntime || c.Ecosystem != feed.EcoRuntime || c.Name != "python" || c.Runtime == nil {
			continue
		}
		if _, ok := pythonSources[c.Runtime.Manager]; !ok || !finalPythonRe.MatchString(c.Version) || flawed[c.Location.Path] {
			continue
		}
		if n, err := version.Compare(feed.EcoRuntime, c.Version, apple.Version); err != nil || n <= 0 {
			continue
		}
		line, err := cycleOf("python", feed.EcoRuntime, c.Version)
		if err != nil {
			continue
		}
		known, eol := false, false
		for _, cy := range cycles {
			if cy.Cycle == line {
				known, eol = true, cy.EOL
			}
		}
		switch {
		case eol:
			continue
		case known:
			cands = append(cands, candidate{c, true})
		default:
			if n, err := version.Compare(feed.EcoRuntime, line, appleLine); err == nil && n > 0 {
				cands = append(cands, candidate{c, false})
			}
		}
	}
	if len(cands) == 0 {
		return nil
	}
	best := slices.MaxFunc(cands, func(a, b candidate) int {
		if a.supported != b.supported {
			if a.supported {
				return 1
			}
			return -1
		}
		if n, err := version.Compare(feed.EcoRuntime, a.c.Version, b.c.Version); err == nil && n != 0 {
			return n
		}
		// The lower path wins a tie, so MaxFunc gets the reverse order.
		return cmp.Compare(b.c.Location.Path, a.c.Location.Path)
	})
	return &otherPython{version: best.c.Version, source: pythonSources[best.c.Runtime.Manager]}
}

// ApplyCommandLineToolsPython gives the action of the Command Line Tools
// Python what only the scan knows (R667): another Python of this Mac to work
// with, picked from the raw components, so a Python whose own findings are
// hidden still counts, and whether the last step may say that the update is
// in the Low list. A Python with a flaw or a malicious record of its own that
// is not hidden is never picked; its end of life is not such a flaw, because
// the pick already leaves out a line that is out of support. cycles is the end-of-life data of python, or nil
// when it cannot be read; the pick then only takes a higher line.
//
// The Low step is left out when a finding of the same copy is above the list
// tier (a flaw that attackers use keeps its tier, R667): Group gives every
// finding of the copy one action, so the step must be true for the thing as a
// whole. The end-of-life finding of the copy has the same action (eolFinding),
// so it gets the same change and Group still makes one action.
func ApplyCommandLineToolsPython(fs []Finding, comps []inventory.Component, cycles []feed.EOLCycle) {
	urgent, flawed := map[string]bool{}, map[string]bool{}
	for _, f := range fs {
		if isCommandLineTools(f.Component) && (f.Tier == Top || f.Tier == Notify) {
			urgent[f.Component.Location.Path] = true
		}
		if f.Component.Kind == inventory.KindRuntime && (f.Kind == KindVuln || f.Kind == KindMalicious) && f.Tier != Hidden {
			flawed[f.Component.Location.Path] = true
		}
	}
	for i := range fs {
		c := fs[i].Component
		if !isCommandLineTools(c) || fs[i].Action.Type != ActionUpdateOS || fs[i].Action.Title != cltTitle {
			continue
		}
		fs[i].Action.Steps = cltSteps(pickOtherPython(c, comps, cycles, flawed), !urgent[c.Location.Path])
	}
}
