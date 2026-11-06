package inventory

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestWalkSkipsLinksAndSkipFolders(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The temp folder is itself behind a link on macOS; Walk resolves it.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a/keep.txt", "a/node_modules/skip.txt", "extra/skip2.txt", "a/testdata/case/package-lock.json"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A loop back to the root, a link to a folder outside it and a link to a
	// file outside it.
	if err := os.Symlink(root, filepath.Join(root, "a", "loop")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}

	var got []string
	err = Walk([]string{root}, map[string]bool{"extra": true}, func(path string, d fs.DirEntry) error {
		rel, _ := filepath.Rel(root, path)
		got = append(got, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != filepath.Join("a", "keep.txt") {
		t.Fatalf("walk visited %v, want only a/keep.txt", got)
	}
}
