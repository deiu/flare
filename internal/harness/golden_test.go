package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/testfeed"
)

// TestGolden runs every case folder under testdata/golden/layer1. Each case
// pins the findings of one rule against the frozen feed (engine design 4.1).
func TestGolden(t *testing.T) {
	root := filepath.Join(filepath.Dir(testfeed.Root()), "layer1")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		ran++
		t.Run(e.Name(), func(t *testing.T) {
			t.Parallel()
			RunGolden(t, dir)
		})
	}
	if ran == 0 {
		t.Fatalf("no golden cases in %s", root)
	}
}
