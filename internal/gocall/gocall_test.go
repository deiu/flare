package gocall

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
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

// useTestChild makes Check start this test binary as its child. It skips the
// test when the go command, which the analysis needs, is not on PATH.
func useTestChild(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not on PATH")
	}
	t.Setenv(childEnv, "1")
	old := childCommand
	childCommand = func() ([]string, error) { return []string{os.Args[0]}, nil }
	t.Cleanup(func() { childCommand = old })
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

// TestCheckCalledAndNotCalled runs in the environment of this Mac, with no
// go settings of its own, so it proves that Check alone makes the child find
// the fixture's vendored dependency with no network.
func TestCheckCalledAndNotCalled(t *testing.T) {
	useTestChild(t)

	// Three records are missing data and must get no entry, so that they
	// keep their normal tier: one for a version outside the range, which
	// govulncheck does not report; one with no import paths; and one with
	// two entries of which only one names import paths. Written alone, that
	// one entry would give "not called" while the other entry is the one
	// the code calls.
	outOfRange := goRecord("GO-2099-0003", "example.com/vulnlib/render", "Unsafe")
	outOfRange.Affected[0].Ranges[0].Events = []feed.Event{{Introduced: "2.0.0"}}
	noImports := goRecord("GO-2099-0004", "example.com/vulnlib/parse", "Unsafe")
	noImports.Affected[0].Imports = nil
	partImports := goRecord("GO-2099-0005", "example.com/vulnlib/render", "Unsafe")
	second := partImports.Affected[0]
	second.Imports = nil
	partImports.Affected = append(partImports.Affected, second)
	recs := []feed.Record{
		goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe"),
		goRecord("GO-2099-0002", "example.com/vulnlib/render", "Unsafe"),
		outOfRange,
		noImports,
		partImports,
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

// writeModule writes files (path to content) under a new folder and returns
// the folder.
func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// readTree returns every file under dir with its content.
func readTree(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	tree := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		tree[p] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// TestCheckFailsWithNoDataAndChangesNoFile covers the failure contract: when
// the analysis cannot finish, Check returns an error and no result (so the
// finding keeps its tier), and it never changes the user's module files.
func TestCheckFailsWithNoDataAndChangesNoFile(t *testing.T) {
	fixture, err := filepath.Abs(filepath.Join("testdata", "mod"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		// module returns the module folder to check.
		module func(t *testing.T) string
		// setup changes the environment or a limit for this row.
		setup func(t *testing.T)
	}{
		{
			name: "a module with a type error",
			module: func(t *testing.T) string {
				return writeModule(t, map[string]string{
					"go.mod":  "module example.com/broken\n\ngo 1.22\n",
					"main.go": "package main\n\nfunc main() { var n int = \"text\"; _ = n }\n",
				})
			},
		},
		{
			// With -mod=mod, the go command adds the missing requirement to
			// go.mod, with no network. Check must override the user's flag.
			name: "a user GOFLAGS of -mod=mod on a module that misses a requirement",
			module: func(t *testing.T) string {
				return writeModule(t, map[string]string{
					"go.mod":     "module example.com/untidy\n\ngo 1.22\n\nreplace example.com/dep => ./dep\n",
					"go.sum":     "",
					"main.go":    "package main\n\nimport \"example.com/dep\"\n\nfunc main() { dep.F() }\n",
					"dep/go.mod": "module example.com/dep\n\ngo 1.22\n",
					"dep/dep.go": "package dep\n\n// F is a function.\nfunc F() {}\n",
				})
			},
			setup: func(t *testing.T) { t.Setenv("GOFLAGS", "-mod=mod") },
		},
		{
			name:   "child output above the limit",
			module: func(t *testing.T) string { return fixture },
			setup: func(t *testing.T) {
				old := maxOutput
				maxOutput = 16
				t.Cleanup(func() { maxOutput = old })
			},
		},
	}
	recs := []feed.Record{goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe")}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useTestChild(t)
			if tt.setup != nil {
				tt.setup(t)
			}
			dir := tt.module(t)
			before := readTree(t, dir)
			got, err := Check(context.Background(), dir, recs, t.TempDir())
			if err == nil {
				t.Errorf("Check = %v, want an error", got)
			}
			if got != nil {
				t.Errorf("Check gave data %v with its error", got)
			}
			after := readTree(t, dir)
			if len(after) != len(before) {
				t.Errorf("module has %d files after Check, want %d", len(after), len(before))
			}
			for p, b := range before {
				if !bytes.Equal(after[p], b) {
					t.Errorf("Check changed %s", p)
				}
			}
		})
	}
}
