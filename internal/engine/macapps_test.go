package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/testfeed"
)

type noProcs struct{}

func (noProcs) Running() ([]macapps.Process, error) { return nil, nil }

// TestMacAppsOddPlistGivesNotSureAndNotChecked is the matcher half of the odd
// plist test (Review Focus 2): a mapped app whose
// version cannot be ordered is not sure with the reason version_not_comparable,
// and an app with no Info.plist neither crashes the scan nor vanishes.
func TestMacAppsOddPlistGivesNotSureAndNotChecked(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	o.Procs = noProcs{}
	apps := filepath.Join(o.Root, "Applications")
	if err := os.MkdirAll(filepath.Join(apps, "Empty.app", "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	contents := filepath.Join(apps, "Chrome.app", "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
		`<key>CFBundleIdentifier</key><string>com.google.Chrome</string>` +
		`<key>CFBundleShortVersionString</key><string>1.0 (beta)</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}

	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Findings) == 0 {
		t.Fatal("the mapped app must give findings")
	}
	for _, f := range out.Findings {
		if f.Confidence != match.NotSure || !slices.Contains(f.Reasons, match.ReasonVersionNotComparable) {
			t.Errorf("%s: confidence %s, reasons %v", f.Key, f.Confidence, f.Reasons)
		}
	}
	if len(out.NotChecked) != 1 || filepath.Base(out.NotChecked[0].Location) != "Empty.app" {
		t.Errorf("not checked = %+v", out.NotChecked)
	}
}

// TestAFeedWithoutTheAppsShardListsItMissing checks Review Focus 1: a feed
// with no apps shard (an older feed) lists the shard as missing, and the scan
// still gives the app findings with their update action, because the
// guidance changes no match (R508).
func TestAFeedWithoutTheAppsShardListsItMissing(t *testing.T) {
	o := codeOptions(t, feedWithoutApps(t))
	o.Areas = []string{AreaMac}
	o.Procs = noProcs{}
	contents := filepath.Join(o.Root, "Applications", "Google Chrome.app", "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
		`<key>CFBundleIdentifier</key><string>com.google.Chrome</string>` +
		`<key>CFBundleShortVersionString</key><string>100.0.4896.60</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}

	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Missing, []string{"apps"}) {
		t.Errorf("missing = %v, want [apps]", out.Missing)
	}
	// Task 6 adds the check that these actions have the three default steps.
	updates := 0
	for _, f := range out.Findings {
		if f.Action.Type == finding.ActionUpdateApp {
			updates++
		}
	}
	if updates == 0 {
		t.Errorf("no Chrome finding has the update_app action: %v", keysOf(out.Findings))
	}
}

// feedWithoutApps builds the frozen seq1 feed with every shard but apps, as a
// feed of a pipeline from before the apps shard.
func feedWithoutApps(t *testing.T) string {
	t.Helper()
	src := filepath.Join(testfeed.Root(), "seq1")
	dir := t.TempDir()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == "apps.jsonl" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return builtFeed(t, dir)
}
