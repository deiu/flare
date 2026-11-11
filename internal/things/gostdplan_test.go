package things

import (
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// The step of the Go version has its steps as general notes, and it does not
// repeat the folder of the plan (dry run 2, P11).
func TestTheGoVersionStepHasGeneralNotesAndNoRunInStep(t *testing.T) {
	const repo = "/r/app"
	std := dep(repo, "sub/go.mod", "stdlib", "1.25.0", direct)
	runIn := finding.RunInStep("sub")
	notes := []string{runIn, "Update Go on this Mac.", "Commit go.mod."}
	plan := planOf(t,
		fnd(dep(repo, "sub/go.mod", "example.com/a", "0.1.0", direct), "GO-1", feed.SeverityHigh, bump("0.2.0")),
		fnd(std, "GO-2", feed.SeverityHigh, func(f *finding.Finding) {
			bump("1.25.5")(f)
			f.Action = finding.Action{Type: finding.ActionUpdateApp, Title: "Update Go to 1.25.5", Command: "go mod edit -toolchain=go1.25.5", Steps: notes}
		}),
	)
	s := stepOf(t, plan[0], StepOther)
	if slices.Contains(s.Notes, runIn) {
		t.Errorf("notes = %q, want no Run this in step", s.Notes)
	}
	if !slices.Contains(s.Notes, "Update Go on this Mac.") || !slices.Contains(s.Notes, "Commit go.mod.") {
		t.Errorf("notes = %q, want the other steps", s.Notes)
	}
	if s.NotePackages != nil && len(s.NotePackages) != len(s.Notes) {
		t.Errorf("note_packages = %v for %d notes, want them aligned", s.NotePackages, len(s.Notes))
	}
	if !slices.Equal(s.Commands, []string{"go mod edit -toolchain=go1.25.5"}) {
		t.Errorf("commands = %q, want the toolchain command", s.Commands)
	}
}

// A name that the thing leaves out of its command is said in a step, so that
// the thing does not look fixed while the finding stays (dry run 2, P19).
func TestAHomebrewThingSaysWhenAPackageHasNoCommand(t *testing.T) {
	up := func(f *finding.Finding) {
		f.Action = finding.Action{Type: finding.ActionBrewUpgrade, Title: "Upgrade", Steps: []string{}}
	}
	mk := func(name string) inventory.Component {
		return inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: name, SourceID: name, Version: "1.0.0"}
	}
	th := Build([]finding.Finding{
		fnd(mk("jq"), "CVE-1", feed.SeverityHigh, up),
		fnd(mk("--cask"), "CVE-2", feed.SeverityHigh, up),
	})[0]
	if th.Action.Command != "brew upgrade jq" || !slices.Contains(th.Action.Steps, finding.BrewNoCommandStep) {
		t.Errorf("action = %+v, want the command for jq and the step for the other package", th.Action)
	}
	for _, s := range th.Action.Steps {
		if s != finding.BrewNoCommandStep {
			t.Errorf("step = %q, want only the no command step", s)
		}
	}
	all := Build([]finding.Finding{fnd(mk("jq"), "CVE-1", feed.SeverityHigh, up)})[0]
	if len(all.Action.Steps) != 0 {
		t.Errorf("steps = %q, want none when every name has a command", all.Action.Steps)
	}
}
