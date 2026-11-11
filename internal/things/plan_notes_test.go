package things

import (
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
)

// TestEachNoteOfAStepNamesTheOwnersThatMadeIt checks R648: note_packages has
// one entry for each note, from the packages that made the note and not from
// its words, and a general note has no owner. The pip check note says "pip"
// and a package is named "pip" too, which a match of words cannot tell apart.
func TestEachNoteOfAStepNamesTheOwnersThatMadeIt(t *testing.T) {
	const repo = "/r/app"
	const majorWarning = "Read the release notes of each package first, and run your tests after this: a new major version can change how a package works."
	tests := []struct {
		name    string
		fs      []finding.Finding
		kind    string
		general string // a note that must have no owner
		owned   string // a package that must own a note
	}{
		{"a pip step with a package named pip", []finding.Finding{
			fnd(dep(repo, "requirements.txt", "pip", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
		}, StepUpdate, pipVenvNote, "pip"},
		{"a step that loses its check note to a later step", []finding.Finding{
			fnd(dep(repo, "requirements.txt", "a", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			fnd(dep(repo, "requirements.txt", "c", "1.0.0", direct), "CVE-3", feed.SeverityHigh, majorBump("2.0.0")),
		}, StepUpdate, "", "a"},
		{"a major step", []finding.Finding{
			fnd(dep(repo, "requirements.txt", "c", "1.0.0", direct), "CVE-3", feed.SeverityHigh, majorBump("2.0.0")),
		}, StepMajor, majorWarning, "c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], tt.kind)
			if len(s.NotePackages) != len(s.Notes) {
				t.Fatalf("%d owner entries for %d notes: %q", len(s.NotePackages), len(s.Notes), s.Notes)
			}
			owned := false
			for i, n := range s.Notes {
				if tt.general != "" && n == tt.general && len(s.NotePackages[i]) != 0 {
					t.Errorf("the general note has owners %q", s.NotePackages[i])
				}
				owned = owned || slices.Contains(s.NotePackages[i], tt.owned)
			}
			if !owned {
				t.Errorf("no note is owned by %q: notes %q, owners %q", tt.owned, s.Notes, s.NotePackages)
			}
		})
	}
}
