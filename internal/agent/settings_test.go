package agent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/engine"
)

// TestSetFoldersKeepsAStoredFolderThatIsGone checks ruling R254: the app
// sends the whole list on every change, so a stored folder that is gone now
// (an unplugged volume, a deleted project) must not block an add or a
// remove. Only a folder that is not stored yet must exist and be a folder.
func TestSetFoldersKeepsAStoredFolderThatIsGone(t *testing.T) {
	o := engine.Options{DataDir: t.TempDir()}
	root := t.TempDir()
	a, b, c := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "c")
	for _, f := range []string{a, b, c} {
		if err := os.Mkdir(f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	never := filepath.Join(root, "never")
	steps := []struct {
		name    string
		gone    string // a folder to remove from disk before the step
		set     []string
		wantErr bool
		want    []string
	}{
		{"folders that exist are stored", "", []string{a, b}, false, []string{a, b}},
		{"an add works while a stored folder is gone", b, []string{a, b, c}, false, []string{a, b, c}},
		{"a remove works while a stored folder is gone", "", []string{a, b}, false, []string{a, b}},
		{"with two stored folders gone, one of them is removed", a, []string{b}, false, []string{b}},
		{"the last gone folder is removed", "", nil, false, nil},
		{"a gone folder that is no longer stored is refused", "", []string{a}, true, nil},
		{"a new folder that does not exist is refused", "", []string{never}, true, nil},
		{"a new path that is a file is refused", "", []string{file}, true, nil},
	}
	for _, s := range steps {
		if s.gone != "" {
			if err := os.Remove(s.gone); err != nil {
				t.Fatal(err)
			}
		}
		err := SetFolders(o, s.set)
		if s.wantErr != errors.Is(err, engine.ErrBadOptions) || (!s.wantErr && err != nil) {
			t.Errorf("%s: error = %v, want a bad options error: %v", s.name, err, s.wantErr)
		}
		st, err := LoadSettings(o)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(st.Folders, s.want) {
			t.Errorf("%s: folders = %v, want %v", s.name, st.Folders, s.want)
		}
	}
}

// TestWarningIsFourShortParagraphsAndNamesTheWayOff checks R782: the terminal
// warning keeps the paragraphs of the app's dialog (the first three say the
// same) and ends with the command that turns access off, which is the
// contract of the last paragraph.
func TestWarningIsFourShortParagraphsAndNamesTheWayOff(t *testing.T) {
	paragraphs := strings.Split(strings.TrimSpace(Warning), "\n\n")
	if len(paragraphs) != 4 {
		t.Fatalf("the warning has %d paragraphs, want 4", len(paragraphs))
	}
	if !strings.Contains(paragraphs[3], "flare-engine agent disable") {
		t.Errorf("the last paragraph does not name the command that turns access off")
	}
}
