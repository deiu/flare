package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// testBuild is the build stamp of the engine in tests. TestMain sets it, so
// that no test depends on the hash of the test binary.
const testBuild = "test-build"

// useBuildStamp makes stamp the build stamp of the engine until the test
// ends. An empty stamp stands for an executable that cannot be read.
func useBuildStamp(t *testing.T, stamp string) {
	t.Helper()
	old := buildStamp
	t.Cleanup(func() { buildStamp = old })
	buildStamp = func() string { return stamp }
}

// TestAnExecutableThatCannotBeReadHasNoStamp checks the safe side: an
// executable that cannot be read gives no stamp, never the hash of what was
// read, which another failed read would give again.
func TestAnExecutableThatCannotBeReadHasNoStamp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flare-engine")
	if err := os.WriteFile(path, []byte("build"), 0o644); err != nil {
		t.Fatal(err)
	}
	closed, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	open, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	tests := []struct {
		name string
		f    *os.File
		want bool
	}{
		{"a readable executable has a stamp", open, true},
		{"an executable that could not be opened has none", nil, false},
		{"an executable that cannot be read has none", closed, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := hashFile(tc.f); (got != "") != tc.want {
				t.Errorf("hashFile = %q, want a stamp = %v", got, tc.want)
			}
		})
	}
}
