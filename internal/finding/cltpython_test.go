package finding

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// cltCycles is end-of-life data in which the line of the Command Line Tools
// Python (3.9) and 3.10 are out of support, 3.12 and 3.13 are supported, and
// 3.14 is not known.
var cltCycles = []feed.EOLCycle{
	{Product: "python", Cycle: "3.9", EOL: true, Latest: "3.9.25"},
	{Product: "python", Cycle: "3.10", EOL: true, Latest: "3.10.19"},
	{Product: "python", Cycle: "3.12", Latest: "3.12.12"},
	{Product: "python", Cycle: "3.13", Latest: "3.13.9"},
}

// TestTheCommandLineToolsStepsNameOnlyAPythonThatIsCurrent checks which other
// Python the steps of R667 name: only a final release of a known manager,
// higher than Apple's, on a line that the data does not mark as out of
// support. A supported line wins over a line that the data does not know,
// which counts only when it is higher than Apple's line.
func TestTheCommandLineToolsStepsNameOnlyAPythonThatIsCurrent(t *testing.T) {
	apple := runtimeComp(feed.EcoRuntime, "python", "3.9.6", "apple")
	py := func(version, manager string) inventory.Component {
		return runtimeComp(feed.EcoRuntime, "python", version, manager)
	}
	tests := []struct {
		name   string
		comps  []inventory.Component
		cycles []feed.EOLCycle
		want   *otherPython
		flawed []string // the paths of Pythons with a flaw that Flare shows
	}{
		{"no other Python", nil, cltCycles, nil, nil},
		{"the highest supported Python", []inventory.Component{py("3.12.7", "pyenv"), py("3.13.1", "homebrew")}, cltCycles,
			&otherPython{"3.13.1", "Homebrew"}, nil},
		{"the python.org installer", []inventory.Component{py("3.12.7", "official")}, cltCycles,
			&otherPython{"3.12.7", "the python.org installer"}, nil},
		{"a supported line wins over a line the data does not know", []inventory.Component{py("3.14.0", "asdf"), py("3.12.7", "pyenv")}, cltCycles,
			&otherPython{"3.12.7", "pyenv"}, nil},
		{"a higher line that the data does not know", []inventory.Component{py("3.14.0", "asdf")}, cltCycles,
			&otherPython{"3.14.0", "asdf"}, nil},
		{"a higher line with no data at all", []inventory.Component{py("3.12.7", "homebrew")}, nil,
			&otherPython{"3.12.7", "Homebrew"}, nil},
		{"an out of support line is never named", []inventory.Component{py("3.10.14", "pyenv")}, cltCycles, nil, nil},
		{"an older Python is never named", []inventory.Component{py("3.8.18", "pyenv")}, nil, nil, nil},
		{"the same line with no data is never named", []inventory.Component{py("3.9.18", "pyenv")}, nil, nil, nil},
		{"a pre-release is never named", []inventory.Component{py("3.13.0rc1", "homebrew")}, cltCycles, nil, nil},
		{"a manager with no words is never named", []inventory.Component{py("3.13.1", "conda")}, cltCycles, nil, nil},
		{"another Command Line Tools Python is never named", []inventory.Component{py("3.13.1", "apple")}, cltCycles, nil, nil},
		{"a node is never named", []inventory.Component{runtimeComp(feed.EcoRuntime, "node", "22.1.0", "homebrew")}, cltCycles, nil, nil},
		{"a Python with a flaw of its own is never named", []inventory.Component{py("3.13.1", "homebrew")}, cltCycles, nil,
			[]string{"/x/python/3.13.1"}},
		{"a clean Python is named in place of one with a flaw", []inventory.Component{py("3.13.1", "homebrew"), py("3.12.7", "pyenv")}, cltCycles,
			&otherPython{"3.12.7", "pyenv"}, []string{"/x/python/3.13.1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flawed := map[string]bool{}
			for _, p := range tt.flawed {
				flawed[p] = true
			}
			got := pickOtherPython(apple, append([]inventory.Component{apple}, tt.comps...), tt.cycles, flawed)
			if (got == nil) != (tt.want == nil) || got != nil && *got != *tt.want {
				t.Errorf("other Python = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// cltFinding is a finding of one flaw of the Command Line Tools Python, fixed
// in 3.9.25, built as the engine builds it before the pass.
func cltFinding(c inventory.Component, id string, kev bool) Finding {
	m := npmMatch(c, id, "3.9.25")
	m.Affected.Action.Type = ActionUpdateApp
	m.Confidence = match.NotSure
	var sig map[string]feed.Signal
	if kev {
		sig = map[string]feed.Signal{id: {KEV: &feed.KEVInfo{DateAdded: "2026-11-01"}}}
	}
	return Build([]match.Match{m}, sig, now)[0]
}

// TestTheCommandLineToolsPassGivesStepsThatAreTrueForTheCopy checks the steps
// that the pass of R667 gives: the second step names the other Python that
// the scan found, and the last one, that the update stays in the Low list, is
// there only when no finding of the same copy is above the list tier (a flaw
// that attackers use keeps its tier). The pass changes only the action of the
// Command Line Tools: a finding with another action keeps it.
func TestTheCommandLineToolsPassGivesStepsThatAreTrueForTheCopy(t *testing.T) {
	apple := runtimeComp(feed.EcoRuntime, "python", "3.9.6", "apple")
	brew := runtimeComp(feed.EcoRuntime, "python", "3.13.1", "homebrew")
	lowStep := func(steps []string) bool { return len(steps) == 3 }

	t.Run("another Python and only list findings", func(t *testing.T) {
		fs := []Finding{cltFinding(apple, "CVE-2026-0401", false)}
		ApplyCommandLineToolsPython(fs, []inventory.Component{apple, brew}, cltCycles)
		a := fs[0].Action
		if a.Type != ActionUpdateOS || a.Title != cltTitle || a.Command != "softwareupdate --list" {
			t.Fatalf("action = %s %q %q, want the Command Line Tools update", a.Type, a.Title, a.Command)
		}
		if !strings.Contains(a.Steps[1], "3.13.1") || !strings.Contains(a.Steps[1], "Homebrew") || !lowStep(a.Steps) {
			t.Errorf("steps = %q, want the Homebrew Python and the Low step", a.Steps)
		}
	})
	t.Run("no other Python", func(t *testing.T) {
		fs := []Finding{cltFinding(apple, "CVE-2026-0401", false)}
		ApplyCommandLineToolsPython(fs, []inventory.Component{apple}, cltCycles)
		if steps := fs[0].Action.Steps; strings.Contains(steps[1], "3.13.1") || !lowStep(steps) {
			t.Errorf("steps = %q, want no Python named and the Low step", steps)
		}
	})
	t.Run("an exploited flaw of the copy keeps it out of the Low list", func(t *testing.T) {
		fs := []Finding{cltFinding(apple, "CVE-2026-0401", false), cltFinding(apple, "CVE-2026-0402", true)}
		if fs[1].Tier != Top {
			t.Fatalf("tier of the KEV flaw = %q, want top", fs[1].Tier)
		}
		ApplyCommandLineToolsPython(fs, []inventory.Component{apple, brew}, cltCycles)
		for _, f := range fs {
			if lowStep(f.Action.Steps) {
				t.Errorf("steps of %s = %q, want no Low step", f.VulnID, f.Action.Steps)
			}
		}
	})
	t.Run("of two copies only the one with no urgent flaw gets the Low step", func(t *testing.T) {
		older := runtimeComp(feed.EcoRuntime, "python", "3.8.10", "apple")
		fs := []Finding{cltFinding(apple, "CVE-2026-0401", true), cltFinding(older, "CVE-2026-0402", false)}
		ApplyCommandLineToolsPython(fs, []inventory.Component{apple, older, brew}, cltCycles)
		if lowStep(fs[0].Action.Steps) || !lowStep(fs[1].Action.Steps) {
			t.Errorf("steps of the exploited copy = %q, of the other = %q; want the Low step only in the other", fs[0].Action.Steps, fs[1].Action.Steps)
		}
	})
	t.Run("a Python with a shown flaw is not named and one with only hidden flaws is", func(t *testing.T) {
		flawedBrew := runtimeComp(feed.EcoRuntime, "python", "3.12.1", "homebrew")
		quietPyenv := runtimeComp(feed.EcoRuntime, "python", "3.13.1", "pyenv")
		shown := npmMatch(flawedBrew, "CVE-2026-0404", "3.12.6")
		shown.Confidence = match.NotSure
		hidden := npmMatch(quietPyenv, "CVE-2026-0405", "3.13.2")
		hidden.Confidence = match.NotSure
		hidden.Record.Severity = feed.Severity{Level: feed.SeverityMedium}
		fs := append([]Finding{cltFinding(apple, "CVE-2026-0401", false)}, Build([]match.Match{shown, hidden}, nil, now)...)
		if fs[1].Tier == Hidden || fs[2].Tier != Hidden {
			t.Fatalf("tiers = %q and %q, want a shown flaw and a hidden one", fs[1].Tier, fs[2].Tier)
		}
		ApplyCommandLineToolsPython(fs, []inventory.Component{apple, flawedBrew, quietPyenv}, cltCycles)
		if step := fs[0].Action.Steps[1]; !strings.Contains(step, "3.13.1") || strings.Contains(step, "3.12.1") {
			t.Errorf("second step = %q, want the pyenv Python with only hidden flaws, not the Homebrew one", step)
		}
	})
	t.Run("another action and the end of life", func(t *testing.T) {
		noFix := npmMatch(apple, "CVE-2026-0403", "3.9.0")
		noFix.Affected.Action.Type = ActionUpdateApp
		noFix.Confidence = match.NotSure
		fs := Build([]match.Match{noFix}, nil, now)
		eol, err := BuildEOL([]inventory.Component{runtimeComp(feed.EcoRuntime, "python", "3.8.10", "apple")}, eolData, now)
		if err != nil {
			t.Fatal(err)
		}
		fs = append(fs, eol...)
		before := slices.Clone(fs[0].Action.Steps)
		ApplyCommandLineToolsPython(fs, []inventory.Component{apple, brew}, cltCycles)
		if !slices.Equal(fs[0].Action.Steps, before) {
			t.Errorf("steps of the no fix action = %q, want them unchanged %q", fs[0].Action.Steps, before)
		}
		if a := fs[1].Action; a.Title != cltTitle || !strings.Contains(a.Steps[1], "3.13.1") || !lowStep(a.Steps) {
			t.Errorf("end of life action = %q %q, want the steps of the pass", a.Title, a.Steps)
		}
	})
}
