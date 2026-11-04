package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/inventory/ports"
	"github.com/deiu/flare/internal/match"
)

type noProcs struct{}

type noPorts struct{}

func (noPorts) Listening(context.Context) ([]ports.Listener, error) { return nil, nil }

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
