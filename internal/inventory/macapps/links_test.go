package macapps

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

func TestMacAppsLinkedAppAndFolderAreNotChecked(t *testing.T) {
	root, home := newRoot(t)
	apps := filepath.Join(root, "Applications")
	outside := t.TempDir()
	target := writeApp(t, outside, "Outside.app", map[string]any{
		"CFBundleIdentifier": "com.example.outside", "CFBundleShortVersionString": "9",
	})
	writeApp(t, filepath.Join(outside, "Folder"), "Inner.app", map[string]any{
		"CFBundleIdentifier": "com.example.inner", "CFBundleShortVersionString": "9",
	})
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(apps, "Linked.app")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "Folder"), filepath.Join(apps, "LinkedFolder")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "file.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "file.txt"), filepath.Join(apps, "notes.txt")); err != nil {
		t.Fatal(err)
	}

	res := scan(t, root, home, nil, nil)

	if len(res.Components) != 0 {
		t.Fatalf("nothing behind a link may be read, got %+v", res.Components)
	}
	got := map[string]string{}
	for _, nc := range res.NotChecked {
		got[filepath.Base(nc.Location)] = nc.Reason
	}
	if len(got) != 2 || got["Linked.app"] != inventory.ReasonLinkNotFollowed || got["LinkedFolder"] != inventory.ReasonLinkNotFollowed {
		t.Fatalf("not checked = %+v", res.NotChecked)
	}
}
