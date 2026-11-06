package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/finding"
)

// copyGolden copies the files of a golden layer 1 code folder into dir.
func copyGolden(t *testing.T, name, dir string) {
	t.Helper()
	src := layer1Code(t, name)
	for _, f := range []string{"package.json", "package-lock.json"} {
		body, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTheRotateStepFollowsTheNodeModulesFolderOnEveryScan checks ruling R177
// with a real lock file: the malicious package evil-pkg gets the rotate step
// while its node_modules folder exists, and the not installed steps once the
// folder is gone, although the second scan reads the lock file from the scan
// cache. The folder is not a fact of the lock file, so a check inside the
// scanner would keep the first answer. The reverse holds too.
func TestTheRotateStepFollowsTheNodeModulesFolderOnEveryScan(t *testing.T) {
	repo := resolved(t, t.TempDir())
	copyGolden(t, "code-malicious", repo)
	copyFolder := filepath.Join(repo, "node_modules", "evil-pkg")
	if err := os.MkdirAll(copyFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	o := codeOptions(t, builtFeed(t, "seq1"), repo)

	steps := func(wantCached bool) []string {
		t.Helper()
		out, stats, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if wantCached && stats.InputsCached == 0 {
			t.Fatalf("stats = %+v, want the lock file to come from the cache", stats)
		}
		for _, f := range out.Findings {
			if f.Kind == finding.KindMalicious && f.Component.Name == "evil-pkg" {
				return f.Action.Steps
			}
		}
		t.Fatalf("no finding for evil-pkg in %q", keysOf(out.Findings))
		return nil
	}

	if got := steps(false); !slices.Contains(got, finding.RotateNote) {
		t.Errorf("installed: steps = %q, want the rotate step", got)
	}
	if err := os.RemoveAll(filepath.Join(repo, "node_modules")); err != nil {
		t.Fatal(err)
	}
	got := steps(true)
	if slices.Contains(got, finding.RotateNote) {
		t.Errorf("not installed: steps = %q, want no rotate step", got)
	}
	if !slices.Contains(got, finding.NotInstalledNote("evil-pkg", "node_modules/evil-pkg")) {
		t.Errorf("not installed: steps = %q, want the not installed step", got)
	}
	if err := os.MkdirAll(copyFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := steps(true); !slices.Contains(got, finding.RotateNote) {
		t.Errorf("installed again: steps = %q, want the rotate step back", got)
	}
}

// TestOnlyAKnownFolderThatDoesNotExistIsAbsent checks that only "does not
// exist" for a clean key inside node_modules counts as not installed. Keys
// that are not known (a lockfileVersion 1 file gives none), a key that leaves
// node_modules, and a path that cannot be looked at (here node_modules is a
// file) are not known, and the rotate step stays (doubt-means-not-sure).
func TestOnlyAKnownFolderThatDoesNotExistIsAbsent(t *testing.T) {
	file := t.TempDir()
	if err := os.WriteFile(filepath.Join(file, "node_modules"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	present := t.TempDir()
	if err := os.MkdirAll(filepath.Join(present, "node_modules", "a", "node_modules", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name                     string
		folder                   string
		keys                     []string
		wantKnown, wantInstalled bool
	}{
		{"no keys are known", t.TempDir(), nil, false, false},
		{"a folder that does not exist", t.TempDir(), []string{"node_modules/x"}, true, false},
		{"a path that cannot be read", file, []string{"node_modules/x"}, false, false},
		{"a nested copy that exists", present, []string{"node_modules/x", "node_modules/a/node_modules/x"}, true, true},
		{"a key with ..", t.TempDir(), []string{"node_modules/../x"}, false, false},
		{"a key that is not clean", t.TempDir(), []string{"node_modules//x"}, false, false},
		{"a key outside node_modules", t.TempDir(), []string{"packages/x"}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			known, installed := nodeModulesState(tt.folder, tt.keys)
			if known != tt.wantKnown || installed != tt.wantInstalled {
				t.Errorf("known, installed = %v, %v, want %v, %v", known, installed, tt.wantKnown, tt.wantInstalled)
			}
		})
	}
}
