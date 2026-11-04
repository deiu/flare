package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/gocall"
)

// TestMain lets this test binary stand in for `flare-engine gocall`, in case
// a test reaches the real Go call check (gocall.MainForTests says why).
func TestMain(m *testing.M) {
	os.Exit(gocall.MainForTests(m))
}

// fakeGoCalls replaces the go command lookup and the Go call check for one
// test. The check counts its runs and gives result, or err.
type fakeGoCalls struct {
	runs   int
	result map[string]bool
	err    error
}

func useFakeGoCalls(t *testing.T, haveGo bool, f *fakeGoCalls) {
	t.Helper()
	oldCheck, oldLook := goCallCheck, goLookPath
	t.Cleanup(func() { goCallCheck, goLookPath = oldCheck, oldLook })
	goLookPath = func(string) (string, error) {
		if !haveGo {
			return "", errors.New("no go command")
		}
		return "/usr/local/go/bin/go", nil
	}
	goCallCheck = func(_ context.Context, _ string, _ []feed.Record, _ string) (map[string]bool, error) {
		f.runs++
		return f.result, f.err
	}
}

// writeGoModule writes a go.mod that requires example.com/vulnlib v1.0.0,
// which the frozen feed's two critical GO-2099 records affect, and returns
// the folder.
func writeGoModule(t *testing.T) string {
	t.Helper()
	dir := resolved(t, t.TempDir())
	body := "module example.com/app\n\ngo 1.23\n\nrequire example.com/vulnlib v1.0.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// goTiers returns the tier and the blast go_called of each GO-2099 finding,
// by record ID.
func goTiers(t *testing.T, out finding.Output) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, f := range out.Findings {
		id := f.Key[strings.LastIndex(f.Key, "|")+1:]
		if !strings.HasPrefix(id, "GO-2099-") {
			continue
		}
		called := "nil"
		if f.Blast.GoCalled != nil {
			called = map[bool]string{true: "true", false: "false"}[*f.Blast.GoCalled]
		}
		got[id] = f.Tier + " go_called=" + called
	}
	return got
}

func checkTiers(t *testing.T, step string, got, want map[string]string) {
	t.Helper()
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %s = %q, want %q", step, id, got[id], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%s: findings %v, want %v", step, got, want)
	}
}

func TestGoCallResultIsReusedUntilTheModuleChanges(t *testing.T) {
	f := &fakeGoCalls{result: map[string]bool{"GO-2099-0001": true, "GO-2099-0002": false}}
	useFakeGoCalls(t, true, f)
	dir := writeGoModule(t)
	o := codeOptions(t, builtFeed(t, "seq1"), dir)
	want := map[string]string{
		"GO-2099-0001": "notify go_called=true",
		"GO-2099-0002": "list go_called=false",
	}

	out := mustRun(t, o)
	checkTiers(t, "first scan", goTiers(t, out), want)
	if f.runs != 1 {
		t.Fatalf("first scan ran the check %d times, want 1", f.runs)
	}

	out = mustRun(t, o)
	checkTiers(t, "second scan", goTiers(t, out), want)
	if f.runs != 1 {
		t.Errorf("a scan with no change ran the check again (%d runs)", f.runs)
	}

	if err := os.WriteFile(filepath.Join(dir, "go.sum"), []byte("example.com/vulnlib v1.0.0/go.mod h1:x=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRun(t, o)
	if f.runs != 2 {
		t.Errorf("a new go.sum ran the check %d times in all, want 2", f.runs)
	}
}

func TestGoCallWithoutAResultKeepsTheNormalTier(t *testing.T) {
	noData := map[string]string{
		"GO-2099-0001": "notify go_called=nil",
		"GO-2099-0002": "notify go_called=nil",
	}
	tests := []struct {
		name     string
		haveGo   bool
		fake     fakeGoCalls
		wantRuns int // after two scans
	}{
		// A failed check is stored, so the second scan does not run it again.
		{"a check that fails", true, fakeGoCalls{err: errors.New("build failed")}, 1},
		{"no go command", false, fakeGoCalls{result: map[string]bool{"GO-2099-0002": false}}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.fake
			useFakeGoCalls(t, tc.haveGo, &f)
			o := codeOptions(t, builtFeed(t, "seq1"), writeGoModule(t))
			for i := range 2 {
				out := mustRun(t, o)
				checkTiers(t, "scan", goTiers(t, out), noData)
				if i == 0 && len(out.Errors) > 0 {
					t.Errorf("output errors = %q, want none: the check only lowers urgency", out.Errors)
				}
			}
			if f.runs != tc.wantRuns {
				t.Errorf("checks run = %d, want %d", f.runs, tc.wantRuns)
			}
		})
	}
}
