package gocall

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
)

// TestMain lets the test binary stand in for `flare-engine gocall`
// (MainForTests says why).
func TestMain(m *testing.M) {
	os.Exit(MainForTests(m))
}

// useTestChild skips the test when the go command, which the analysis needs,
// is not on PATH.
func useTestChild(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not on PATH")
	}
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
	// govulncheck does not report (its package is in the graph, so the
	// import check cannot call it "not called"); one with no import paths;
	// and one with two entries of which only one names import paths. Written
	// alone, that one entry would give "not called" while the other entry is
	// the one the code calls.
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
	got, err := Check(context.Background(), filepath.Join("testdata", "mod"), recs, tmp, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[Key]bool{
		{ID: "GO-2099-0001", Module: "example.com/vulnlib"}: true,
		{ID: "GO-2099-0002", Module: "example.com/vulnlib"}: false,
	}
	if len(got) != len(want) {
		t.Errorf("Check = %v, want %v", got, want)
	}
	for k, called := range want {
		if v, ok := got[k]; !ok || v != called {
			t.Errorf("%v: called = %v (present %v), want %v", k, v, ok, called)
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
			// The package scan reads imports only, so the type error shows
			// in the symbol scan; the module imports the vulnerable package.
			name: "a module with a type error in the symbol scan",
			module: func(t *testing.T) string {
				files := map[string]string{"broken.go": "package main\n\nfunc broken() { var n int = \"text\"; _ = n }\n"}
				for p, b := range readTree(t, fixture) {
					rel, err := filepath.Rel(fixture, p)
					if err != nil {
						t.Fatal(err)
					}
					files[rel] = string(b)
				}
				return writeModule(t, files)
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
			// `go list -deps` fails, so the import check gives no data.
			name: "a module that imports a package no module provides",
			module: func(t *testing.T) string {
				return writeModule(t, map[string]string{
					"go.mod":  "module example.com/missing\n\ngo 1.22\n",
					"main.go": "package main\n\nimport _ \"example.com/nothere\"\n\nfunc main() {}\n",
				})
			},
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
			got, err := Check(context.Background(), dir, recs, t.TempDir(), "")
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

// TestCheckTellsAMissingChildAndATimeoutFromAFailedAnalysis covers the
// errors that the engine treats apart: a child that is not there or is not a
// gocall child says nothing about the module, and a timeout is not a quick
// failure. The child is a shell, so the rows need no go command.
func TestCheckTellsAMissingChildAndATimeoutFromAFailedAnalysis(t *testing.T) {
	recs := []feed.Record{goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe")}
	tests := []struct {
		name string
		// script is the shell script of the child; empty means a child
		// binary that does not exist.
		script string
		// parentTimeout ends ctx itself, as the engine's time budget does.
		parentTimeout time.Duration
		want          error
		notWant       []error
	}{
		{name: "a child binary that does not exist", want: ErrChildUnavailable},
		{name: "a child that does not know the gocall subcommand", script: "exit 64", want: ErrChildUnavailable},
		{name: "a child whose analysis fails", script: "echo cannot load >&2; exit 1", notWant: []error{ErrChildUnavailable, ErrTimeout}},
		{name: "a child that runs past the time limit", script: "sleep 5", want: ErrTimeout},
		{name: "a caller that ends the check", script: "sleep 5", parentTimeout: 20 * time.Millisecond,
			want: context.DeadlineExceeded, notWant: []error{ErrTimeout}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			oldCmd, oldTimeout := childCommand, childTimeout
			t.Cleanup(func() { childCommand, childTimeout = oldCmd, oldTimeout })
			childCommand = func() ([]string, error) {
				if tc.script == "" {
					return []string{filepath.Join(t.TempDir(), "missing")}, nil
				}
				return []string{"/bin/sh", "-c", tc.script, "gocall"}, nil
			}
			childTimeout = 30 * time.Millisecond
			ctx := context.Background()
			if tc.parentTimeout > 0 {
				childTimeout = time.Minute
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.parentTimeout)
				defer cancel()
			}
			got, err := Check(ctx, filepath.Join("testdata", "mod"), recs, t.TempDir(), "")
			if err == nil || got != nil {
				t.Fatalf("Check = %v, %v, want an error and no data", got, err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
			for _, nw := range tc.notWant {
				if errors.Is(err, nw) {
					t.Errorf("error = %v, must not be %v", err, nw)
				}
			}
		})
	}
}

// TestChildStoppedByTheMemoryLimitLeavesNoProcessBehind: the child exits
// with exitMemory while a process that it started (go list, in the real
// child) still runs in its process group. Check must kill that process too.
// The child is a shell that leaves a sleep behind and writes its pid.
func TestChildStoppedByTheMemoryLimitLeavesNoProcessBehind(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	oldCmd, oldTimeout := childCommand, childTimeout
	t.Cleanup(func() { childCommand, childTimeout = oldCmd, oldTimeout })
	childTimeout = time.Minute
	script := `sleep 30 >/dev/null 2>&1 & echo $! > "$0"; exit 3`
	childCommand = func() ([]string, error) { return []string{"/bin/sh", "-c", script, pidFile}, nil }

	recs := []feed.Record{goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe")}
	if _, err := Check(context.Background(), filepath.Join("testdata", "mod"), recs, t.TempDir(), ""); !errors.Is(err, ErrMemoryLimit) {
		t.Fatalf("Check error = %v, want ErrMemoryLimit", err)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	// A killed process stays a zombie until launchd reaps it, which takes a
	// moment; a live one would run for 30 seconds.
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; {
		if time.Now().After(deadline) {
			t.Fatalf("process %d of the child still runs after Check returned", pid)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestChildFindsTheGoCommandTheEngineFound checks ruling R45 in the child:
// the engine may find go outside a minimal PATH (launchd, the app), and the
// analysis runs `go list` by name, so the folder of that go command comes
// first in the child's PATH.
func TestChildFindsTheGoCommandTheEngineFound(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	tests := []struct {
		name  string
		goDir string
		want  string
	}{
		{"a go found outside PATH", "/opt/homebrew/bin", "/opt/homebrew/bin:/usr/bin:/bin"},
		{"a go found on PATH", "", "/usr/bin:/bin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var paths []string
			for _, kv := range childEnviron(t.TempDir(), tt.goDir) {
				if v, ok := strings.CutPrefix(kv, "PATH="); ok {
					paths = append(paths, v)
				}
			}
			if len(paths) != 1 || paths[0] != tt.want {
				t.Errorf("PATH = %q, want one PATH %q", paths, tt.want)
			}
		})
	}
}

// TestWatchMemoryStopsOnceAboveTheLimit reads 100, 200 and 300 with a limit
// of 250: the third read is the first above it.
func TestWatchMemoryStopsOnceAboveTheLimit(t *testing.T) {
	reads := []uint64{100, 200, 300}
	var n, stops atomic.Int32
	read := func() uint64 { return reads[min(int(n.Add(1))-1, len(reads)-1)] }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	watchMemory(ctx, 250, time.Millisecond, read, func() { stops.Add(1) })
	if stops.Load() != 1 || n.Load() != 3 {
		t.Errorf("stop called %d times after %d reads, want once after 3", stops.Load(), n.Load())
	}
}

// TestReadMemoryLeavesOutMemoryGivenBackToTheOS: after 64 MB of heap is
// freed and given back, the watchdog must not count it, while the total of
// the runtime still does.
func TestReadMemoryLeavesOutMemoryGivenBackToTheOS(t *testing.T) {
	buf := make([]byte, 64<<20)
	for i := range buf {
		buf[i] = 1
	}
	runtime.KeepAlive(buf)
	buf = nil
	debug.FreeOSMemory()
	held := readMemory()
	total := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
	metrics.Read(total)
	if got := total[0].Value.Uint64(); got < held+32<<20 {
		t.Errorf("readMemory = %d, total = %d: want the released 64 MB left out", held, got)
	}
}

// useFakeChild makes the test binary child write the output of fakeChild:
// the import paths of the package graph, and the mode that exits with
// exitMemory. It returns the file that lists the scans the child was asked
// for.
func useFakeChild(t *testing.T, graph, memoryMode string) string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "scans.log")
	t.Setenv(fakeLogEnv, log)
	t.Setenv(fakeImportedEnv, graph)
	t.Setenv(fakeMemoryEnv, memoryMode)
	return log
}

// TestNotImportedPackageIsNotCalledWithoutTheSymbolScan: the package graph
// has the vulnerable path of one of two records. The other one is not
// imported, so it is not called, and the symbol scan gets only the first.
func TestNotImportedPackageIsNotCalledWithoutTheSymbolScan(t *testing.T) {
	log := useFakeChild(t, "example.com/app,example.com/vulnlib/parse", "")
	recs := []feed.Record{
		goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe"),
		goRecord("GO-2099-0002", "example.com/vulnlib/render", "Unsafe"),
	}
	got, err := Check(context.Background(), t.TempDir(), recs, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[Key]bool{
		{ID: "GO-2099-0001", Module: "example.com/vulnlib"}: true,
		{ID: "GO-2099-0002", Module: "example.com/vulnlib"}: false,
	}
	if len(got) != len(want) || got[Key{"GO-2099-0001", "example.com/vulnlib"}] != true ||
		got[Key{"GO-2099-0002", "example.com/vulnlib"}] != false {
		t.Errorf("Check = %v, want %v", got, want)
	}
	b, _ := os.ReadFile(log)
	if wantLog := "imports GO-2099-0001,GO-2099-0002\nsymbol GO-2099-0001\n"; string(b) != wantLog {
		t.Errorf("scans = %q, want %q", b, wantLog)
	}
}

// TestNoImportedPackageSkipsTheSymbolScan: with no vulnerable path in the
// graph at all, the call analysis, the costly one, does not start.
func TestNoImportedPackageSkipsTheSymbolScan(t *testing.T) {
	log := useFakeChild(t, "example.com/app", "")
	recs := []feed.Record{goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe")}
	got, err := Check(context.Background(), t.TempDir(), recs, t.TempDir(), "")
	if err != nil || len(got) != 1 || got[Key{"GO-2099-0001", "example.com/vulnlib"}] {
		t.Fatalf("Check = %v, %v, want one record, not called", got, err)
	}
	if b, _ := os.ReadFile(log); string(b) != "imports GO-2099-0001\n" {
		t.Errorf("scans = %q, want the import check only", b)
	}
}

// TestImportedPackageThatTheSymbolScanDoesNotReportHasNoEntry: the vulnerable
// path is in the graph, but govulncheck reports nothing for the record (its
// own version compare says the module is not affected). That must never
// become "not called" (convention doubt-means-not-sure).
func TestImportedPackageThatTheSymbolScanDoesNotReportHasNoEntry(t *testing.T) {
	useFakeChild(t, "example.com/vulnlib/parse", "")
	t.Setenv(fakeSilentEnv, "1")
	recs := []feed.Record{goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe")}
	got, err := Check(context.Background(), t.TempDir(), recs, t.TempDir(), "")
	if err != nil || len(got) != 0 {
		t.Errorf("Check = %v, %v, want no entry", got, err)
	}
}

// TestModuleWithATypeErrorAndNoVulnerableImportIsNotCalled: `go list -deps`
// reads imports and does not type check, so a module that does not build but
// whose graph has no vulnerable path is "not called". It runs the real go.
func TestModuleWithATypeErrorAndNoVulnerableImportIsNotCalled(t *testing.T) {
	useTestChild(t)
	dir := writeModule(t, map[string]string{
		"go.mod":  "module example.com/broken\n\ngo 1.22\n",
		"main.go": "package main\n\nfunc main() { var n int = \"text\"; _ = n }\n",
	})
	recs := []feed.Record{goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe")}
	got, err := Check(context.Background(), dir, recs, t.TempDir(), "")
	if err != nil || len(got) != 1 || got[Key{"GO-2099-0001", "example.com/vulnlib"}] {
		t.Errorf("Check = %v, %v, want one record, not called", got, err)
	}
}

// TestChildStoppedByTheMemoryLimitGivesNoCallData: a child that exits with
// exitMemory, in either scan, makes Check return ErrMemoryLimit and no data.
func TestChildStoppedByTheMemoryLimitGivesNoCallData(t *testing.T) {
	for _, mode := range []string{scanImports, scanSymbol} {
		t.Run(mode, func(t *testing.T) {
			useFakeChild(t, "example.com/vulnlib/parse", mode)
			recs := []feed.Record{goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe")}
			got, err := Check(context.Background(), t.TempDir(), recs, t.TempDir(), "")
			if !errors.Is(err, ErrMemoryLimit) || got != nil {
				t.Errorf("Check = %v, %v, want ErrMemoryLimit and no data", got, err)
			}
		})
	}
}

// TestCheckTellsModulesThatAreNotDownloaded: a module whose requirement is
// not in the module cache fails in a way that the person can mend with
// `go mod download`, so Check says so with its own error.
func TestCheckTellsModulesThatAreNotDownloaded(t *testing.T) {
	useTestChild(t)
	t.Setenv("GOMODCACHE", t.TempDir())
	dir := writeModule(t, map[string]string{
		"go.mod":  "module example.com/app\n\ngo 1.22\n\nrequire example.com/absent v1.0.0\n",
		"main.go": "package main\n\nimport _ \"example.com/absent\"\n\nfunc main() {}\n",
	})
	recs := []feed.Record{goRecord("GO-2099-0001", "example.com/vulnlib/parse", "Unsafe")}
	if _, err := Check(context.Background(), dir, recs, t.TempDir(), ""); !errors.Is(err, ErrModulesNotDownloaded) {
		t.Errorf("Check error = %v, want ErrModulesNotDownloaded", err)
	}
}
