package macapps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacAppsSystemSafariLinkIsSkippedWithoutANote(t *testing.T) {
	root, home := newRoot(t)
	outside := t.TempDir()
	target := writeApp(t, outside, "Safari.app", map[string]any{
		"CFBundleIdentifier": "com.apple.Safari", "CFBundleShortVersionString": "18",
	})
	for _, dir := range []string{filepath.Join(root, "Applications"), filepath.Join(home, "Applications")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "Safari.app")); err != nil {
			t.Fatal(err)
		}
	}

	res := scan(t, root, home, nil, nil)

	// The system Safari is read by the Apple OS scanner. A link of the same
	// name in the home folder is a link of the person, so it is still listed.
	if len(res.Components) != 0 || len(res.NotChecked) != 1 || res.NotChecked[0].Location != filepath.Join(home, "Applications", "Safari.app") {
		t.Fatalf("components %+v, not checked %+v", res.Components, res.NotChecked)
	}
}

type failingProcs struct{ t *testing.T }

func (f failingProcs) Running() ([]Process, error) {
	f.t.Error("the process table must not be read when there is no app")
	return nil, nil
}

func TestMacAppsProcessTableIsNotReadWithoutApps(t *testing.T) {
	root, home := newRoot(t)
	scan(t, root, home, failingProcs{t}, nil)
}
