package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
)

// TestMacScannerThatFailsKeepsTheOthersAndTheStoredFindings: one sub-scanner
// of the Mac area gives an error line (an unreadable Homebrew folder). The
// runtime findings still come out, there is exactly one error line, and the
// stored finding of a formula that the failed scan did not see is not deleted,
// because the area was not covered (ruling R21).
func TestMacScannerThatFailsKeepsTheOthersAndTheStoredFindings(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	wget := filepath.Join(o.Root, "usr", "local", "Cellar", "wget", "1.24.4")
	node := filepath.Join(o.Home, ".nvm", "versions", "node", "v16.20.0")
	for _, d := range []string{wget, node} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	first, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	var wgetKey string
	for _, f := range first.Findings {
		if f.Component.Name == "wget" {
			wgetKey = f.Key
		}
	}
	if wgetKey == "" || len(first.Errors) != 0 {
		t.Fatalf("first scan: findings %v, errors %q; want the wget finding and no error", keysOf(first.Findings), first.Errors)
	}

	// The wget folder is gone, and another formula folder cannot be read.
	if err := os.RemoveAll(filepath.Dir(wget)); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(o.Root, "usr", "local", "Cellar", "broken")
	if err := os.MkdirAll(filepath.Join(broken, "1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(broken, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(broken, 0o755) })

	second, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Errors) != 1 || !strings.HasPrefix(second.Errors[0], AreaMac+": ") {
		t.Errorf("errors = %q, want one mac error line", second.Errors)
	}
	hasNode := slices.ContainsFunc(second.Findings, func(f finding.Finding) bool { return f.Component.Name == "node" })
	if !hasNode {
		t.Errorf("findings = %v, want the runtime findings of the scanner that worked", keysOf(second.Findings))
	}

	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, ok, err := db.FindingJSON(wgetKey); err != nil || !ok {
		t.Errorf("the stored wget finding is gone after a scan that did not cover the area (found %v, err %v)", ok, err)
	}
}
