package finding

import (
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// A fix that is a pseudo-version is an untagged commit, and the action says so
// (dry run 2, P15).
func TestAGoFixThatIsAPseudoVersionSaysItHasNoReleaseTag(t *testing.T) {
	mod := inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "Go", Name: "example.com/a", Version: "0.1.0",
		Dep:      &inventory.DepInfo{LockFile: "go.mod", Direct: true, DirectKnown: true},
		Location: inventory.Location{Repo: "/work/app", Path: "/work/app/go.mod"},
	}
	const pseudo = "0.1.1-0.20261009181718-2f1f834330b2"
	tests := []struct {
		name     string
		fixed    string
		wantNote bool
	}{
		{"a pseudo-version", pseudo, true},
		{"a release tag", "0.2.0", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := Build([]match.Match{npmMatch(mod, "GO-2026-0001", tt.fixed)}, nil, now)[0].Action
			steps := strings.Join(a.Steps, " ")
			if got := strings.Contains(steps, "no release tag yet"); got != tt.wantNote {
				t.Errorf("steps = %q, want the note: %v", a.Steps, tt.wantNote)
			}
			if tt.wantNote && !strings.Contains(steps, "GO-2026-0001") {
				t.Errorf("steps = %q, want the record named", a.Steps)
			}
			if !strings.HasPrefix(a.Command, "go get 'example.com/a@v") {
				t.Errorf("command = %q, want the go get command to stay", a.Command)
			}
		})
	}
}

func TestPseudoNoteNeedsAPseudoVersion(t *testing.T) {
	if PseudoNote("example.com/a", "v1.2.3", nil) != "" || PseudoNote("example.com/a", "1.2.4-rc.1", nil) != "" {
		t.Error("a tag or a pre-release has no pseudo-version note")
	}
	n := PseudoNote("example.com/a", "v0.1.1-0.20261009181718-2f1f834330b2", []string{"B", "A", "B"})
	if !strings.Contains(n, "A, B.") {
		t.Errorf("note = %q, want the record IDs once and in order", n)
	}
}
