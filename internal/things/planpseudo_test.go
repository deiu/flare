package things

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
)

// A fix that is a pseudo-version is an untagged commit, and the step says so
// with every record that needs it (dry run 2, P15).
func TestAGoStepNamesTheRecordsOfAPseudoVersionFix(t *testing.T) {
	const repo = "/r/app"
	const pseudo = "0.1.1-0.20261009181718-2f1f834330b2"
	plan := planOf(t,
		fnd(dep(repo, "go.mod", "example.com/a", "0.1.0", direct), "GO-2", feed.SeverityHigh, bump(pseudo)),
		fnd(dep(repo, "go.mod", "example.com/a", "0.1.0", direct), "GO-1", feed.SeverityHigh, bump(pseudo)),
		fnd(dep(repo, "go.mod", "example.com/b", "1.0.0", direct), "GO-3", feed.SeverityHigh, bump("1.0.1")),
	)
	notes := strings.Join(stepOf(t, plan[0], StepUpdate).Notes, "\n")
	if !strings.Contains(notes, "no release tag yet") || !strings.Contains(notes, "GO-1, GO-2.") {
		t.Errorf("notes = %q, want the pseudo-version note with GO-1 and GO-2", notes)
	}
	if strings.Contains(notes, "GO-3") {
		t.Errorf("notes = %q, want only the records of the pseudo-version", notes)
	}
}

// The step takes the go line note that names the Dockerfiles from the
// actions of its findings, and never shows both notes (dry run 2, P12).
func TestAGoStepShowsTheGoLineNoteThatNamesTheDockerfiles(t *testing.T) {
	const repo = "/r/app"
	named := finding.GoLineNoteWith([]string{"Dockerfile", "deploy/api.Dockerfile"})
	plan := planOf(t, fnd(dep(repo, "go.mod", "example.com/a", "0.1.0", direct), "GO-1", feed.SeverityHigh, bump("0.2.0"),
		func(f *finding.Finding) { f.Action.Steps = []string{named} }))
	notes := stepOf(t, plan[0], StepUpdate).Notes
	if !slices.Contains(notes, named) || slices.Contains(notes, finding.GoLineNote) {
		t.Errorf("notes = %q, want only the note that names the Dockerfiles", notes)
	}
}
