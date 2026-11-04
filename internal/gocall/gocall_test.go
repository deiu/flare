package gocall

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
)

// childEnv marks a run of this test binary as the child process of Check.
const childEnv = "FLARE_GOCALL_TEST_CHILD"

// TestMain lets the test binary stand in for `flare-engine gocall`. Check
// starts a child process; under `go test` the running binary is not
// flare-engine, so the test points childCommand at this binary, and this
// binary runs the same Child function that the gocall subcommand runs.
func TestMain(m *testing.M) {
	if os.Getenv(childEnv) == "1" {
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "want two arguments: module folder and database folder")
			os.Exit(2)
		}
		if err := Child(context.Background(), os.Args[1], os.Args[2], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// goRecord is a Go record for example.com/vulnlib that names one vulnerable
// symbol. It is affected below v1.1.0, so the fixture's v1.0.0 is in the
// range.
func goRecord(id, pkg, symbol string) feed.Record {
	return feed.Record{
		ID:       id,
		Modified: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		Kind:     feed.KindVuln,
		Severity: feed.Severity{Level: feed.SeverityCritical},
		Affected: []feed.Affected{{
			Ecosystem: "Go",
			Package:   "example.com/vulnlib",
			Ranges: []feed.Range{{Type: "SEMVER", Events: []feed.Event{
				{Introduced: "0"}, {Fixed: "1.1.0"},
			}}},
			Imports: []feed.GoImport{{Path: pkg, Symbols: []string{symbol}}},
		}},
	}
}

func TestCheckCalledAndNotCalled(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not on PATH")
	}
	// The fixture vendors its one dependency, so the go command needs no
	// network and no module cache. GOFLAGS and GOWORK override any setting
	// of this Mac that would turn vendor mode off.
	t.Setenv(childEnv, "1")
	t.Setenv("GOFLAGS", "-mod=vendor")
	t.Setenv("GOWORK", "off")
	old := childCommand
	childCommand = func() ([]string, error) { return []string{os.Args[0]}, nil }
	t.Cleanup(func() { childCommand = old })

	// Two records are missing data and must get no entry, so that they keep
	// their normal tier: one for a version outside the range, which
	// govulncheck does not report, and one with no import paths, which
	// govulncheck could only check at module level.
	outOfRange := goRecord("GO-2099-0003", "example.com/vulnlib/render", "Unsafe")
	outOfRange.Affected[0].Ranges[0].Events = []feed.Event{{Introduced: "2.0.0"}}
	noImports := goRecord("GO-2099-0004", "example.com/vulnlib/parse", "Unsafe")
	noImports.Affected[0].Imports = nil
	recs := []feed.Record{
		goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe"),
		goRecord("GO-2099-0002", "example.com/vulnlib/render", "Unsafe"),
		outOfRange,
		noImports,
	}
	tmp := t.TempDir()
	got, err := Check(context.Background(), filepath.Join("testdata", "mod"), recs, tmp)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"GO-2099-0001": true, "GO-2099-0002": false}
	if len(got) != len(want) {
		t.Errorf("Check = %v, want %v", got, want)
	}
	for id, called := range want {
		if v, ok := got[id]; !ok || v != called {
			t.Errorf("%s: called = %v (present %v), want %v", id, v, ok, called)
		}
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("Check left %d entries in its temporary folder", len(left))
	}
}
