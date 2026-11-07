package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/feedtrust"
	"github.com/deiu/flare/internal/gocall"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/testfeed"
)

// TestMain lets this test binary stand in for `flare-engine gocall`, the
// child process that the Go call check of a golden case starts
// (gocall.MainForTests says why).
func TestMain(m *testing.M) {
	// The tests mean the development fallback or a test host, never the URL in
	// the committed trust.json.
	feedtrust.SetURLForTests("")
	os.Exit(gocall.MainForTests(m))
}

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

func TestGoldenDiffFailsWhenAKeyRepeats(t *testing.T) {
	f := goldenFinding{Key: "vuln|npm|lodash|$INPUT/code:package-lock.json|4.17.20|CVE-2021-23337", Confidence: "certain", Tier: "notify"}
	nc := inventory.NotChecked{Kind: inventory.KindPackage, Name: "flask", Reason: inventory.ReasonUnparsed}
	tests := []struct {
		name      string
		want, got []goldenFinding
		wantNC    []inventory.NotChecked
		gotNC     []inventory.NotChecked
	}{
		{"a finding twice in the output", []goldenFinding{f}, []goldenFinding{f, f}, nil, nil},
		{"a finding twice in expected.json", []goldenFinding{f, f}, []goldenFinding{f}, nil, nil},
		{"a not checked entry twice in the output", nil, nil, []inventory.NotChecked{nc}, []inventory.NotChecked{nc, nc}},
		{"a not checked entry twice in expected.json", nil, nil, []inventory.NotChecked{nc, nc}, []inventory.NotChecked{nc}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if goldenDiff(tc.want, tc.got) == "" && goldenNotCheckedDiff(tc.wantNC, tc.gotNC) == "" {
				t.Error("the diff is empty, want a line for the repeated entry")
			}
		})
	}
}
