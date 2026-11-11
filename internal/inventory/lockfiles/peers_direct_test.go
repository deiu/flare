package lockfiles

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

// TestAPeerSaysWhichParentsAnImporterLists checks agent dry run 2, P13: the
// plan may name "the project that lists <parent>" only for a parent that an
// importer lists, so the scan gives those names (PeerDirect) apart from all
// parents (PeerOf). It runs on the lock file that pnpm 10.16.1 wrote for a
// probe with made-up packages.
func TestAPeerSaysWhichParentsAnImporterLists(t *testing.T) {
	dir := t.TempDir()
	lock := "lockfileVersion: '9.0'\n\nsettings:\n  autoInstallPeers: true\n  excludeLinksFromLockfile: false\n\nimporters:\n\n  .:\n    dependencies:\n      widget:\n        specifier: 1.0.0\n        version: 1.0.0(swiper@11.2.10)\n\n" +
		"packages:\n\n  swiper@11.2.10:\n    resolution: {integrity: sha512-x}\n\n  widget@1.0.0:\n    resolution: {integrity: sha512-x}\n    peerDependencies:\n      swiper: ^11.0.0\n\n" +
		"snapshots:\n\n  swiper@11.2.10: {}\n\n  widget@1.0.0(swiper@11.2.10):\n    dependencies:\n      swiper: 11.2.10\n"
	for name, body := range map[string]string{
		"package.json":   `{"name":"probe","version":"1.0.0","dependencies":{"widget":"1.0.0"}}`,
		"pnpm-lock.yaml": lock,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	res, err := Scan(context.Background(), inventory.ResolveFolders([]string{dir}), nil)
	if err != nil {
		t.Fatal(err)
	}
	var swiper *inventory.DepInfo
	for _, c := range res.Components {
		if c.Name == "swiper" {
			swiper = c.Dep
		}
	}
	if swiper == nil || !reflect.DeepEqual(swiper.PeerOf, []string{"widget@1.0.0"}) || !reflect.DeepEqual(swiper.PeerDirect, []string{"widget"}) {
		t.Fatalf("swiper dep = %+v, want PeerOf and PeerDirect with widget", swiper)
	}
	// A parent that no importer lists is in PeerOf only.
	d := depInfo{directNames: map[string]bool{"widget": true}}
	if got := d.peerDirect([]string{"gizmo@3.0.6", "widget@1.0.0"}); !reflect.DeepEqual(got, []string{"widget"}) {
		t.Errorf("peerDirect = %v, want only the listed parent", got)
	}
	if got := d.peerDirect([]string{"gizmo@3.0.6"}); len(got) != 0 {
		t.Errorf("peerDirect = %v, want none", got)
	}
}
