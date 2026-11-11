package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/dryrun"
	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
)

// TestDryrunCleanRefusesAPathOutsideTheRunRoot proves the command, not only
// the package: a path outside the root is a fatal error and the folder stays.
func TestDryrunCleanRefusesAPathOutsideTheRunRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	other := filepath.Join(base, "other")
	for _, d := range []string{filepath.Join(root, "runs"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(other, "baseline.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := dryrunRoot
	dryrunRoot = func() string { return root }
	defer func() { dryrunRoot = old }()

	for _, args := range [][]string{
		{"dryrun", "clean", other},
		{"dryrun", "clean", "--all", other},
		{"dryrun", "clean", other, "--all"},
	} {
		var out, errb bytes.Buffer
		if code := dispatch(args, &out, &errb); code != exitFatal {
			t.Errorf("%v: exit code = %d, want %d", args, code, exitFatal)
		}
		if _, err := os.Stat(filepath.Join(other, "baseline.json")); err != nil {
			t.Errorf("%v removed a folder outside the root: %v", args, err)
		}
	}
}

func TestDryrunUsageErrorsExitWithTheUsageCode(t *testing.T) {
	for _, args := range [][]string{
		{"dryrun"},
		{"dryrun", "nope"},
		{"dryrun", "finish"},
		{"dryrun", "clean"},
		{"dryrun", "prepare", "extra"},
	} {
		var out, errb bytes.Buffer
		if code := dispatch(args, &out, &errb); code != exitUsage {
			t.Errorf("%v: exit code = %d, want %d", args, code, exitUsage)
		}
	}
}

// clean finds the run under the root that --root names, and refuses it under
// another root.
func TestDryrunCleanTakesTheRootOfTheRunFromTheFlag(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "custom-root")
	run := filepath.Join(root, "runs", "20260101T000000Z")
	if err := os.MkdirAll(run, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run, "baseline.json"), []byte(`{"run":"`+run+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	old := dryrunRoot
	dryrunRoot = func() string { return filepath.Join(base, "default-root") }
	defer func() { dryrunRoot = old }()

	var out, errb bytes.Buffer
	if code := dispatch([]string{"dryrun", "clean", "--all", run}, &out, &errb); code != exitFatal {
		t.Errorf("without --root: exit code = %d, want %d", code, exitFatal)
	}
	if _, err := os.Stat(run); err != nil {
		t.Fatalf("a run under another root was removed: %v", err)
	}
	if code := dispatch([]string{"dryrun", "clean", "--all", "--root", root, run}, &out, &errb); code != exitOK {
		t.Errorf("with --root: exit code = %d, want %d (%s)", code, exitOK, errb.String())
	}
	if _, err := os.Stat(run); err == nil {
		t.Errorf("the run is still there")
	}
}

// With nothing to fix, prepare stops with the fatal code and leaves no run
// root, so that no paid run starts.
func TestDryrunPrepareExitsWithTheFatalCodeWhenNoRepoIsPicked(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(base, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	saved := finding.NewOutput()
	saved.Things = json.RawMessage(`[]`)
	body, _ := json.Marshal(saved)
	if err := db.SaveOutput(body, time.Now()); err != nil {
		t.Fatal(err)
	}
	db.Close()
	engine := filepath.Join(base, "engine")
	prompt := filepath.Join(base, "prompt.md")
	for _, f := range []string{engine, prompt} {
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(base, "root")
	oldRoot := dryrunRoot
	dryrunRoot = func() string { return filepath.Join(base, "default-root") }
	defer func() { dryrunRoot = oldRoot }()
	old := dryrunOptions
	dryrunOptions = func() dryrun.Options {
		return dryrun.Options{RealDataDir: data, Home: filepath.Join(base, "home"), When: []string{"today"},
			Now: time.Now, Scan: func(context.Context, string, string, string) ([]byte, error) { return nil, errors.New("must not scan") }}
	}
	defer func() { dryrunOptions = old }()
	var out, errb bytes.Buffer
	code := dispatch([]string{"dryrun", "prepare", "--engine", engine, "--prompt", prompt, "--root", root}, &out, &errb)
	if code != exitFatal {
		t.Errorf("exit code = %d, want %d", code, exitFatal)
	}
	if _, err := os.Stat(root); err == nil {
		t.Errorf("a prepare that picked no repo left the run root")
	}
}

// prepare makes its run under the root that --root names, and not under the
// default root.
func TestDryrunPrepareMakesTheRunUnderTheRootOfTheFlag(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(base, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	repo := filepath.Join(base, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v: %s", err, out)
	}
	engine, prompt := filepath.Join(base, "engine"), filepath.Join(base, "prompt.md")
	for _, f := range []string{engine, prompt} {
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root, other := filepath.Join(base, "root"), filepath.Join(base, "default-root")
	oldRoot := dryrunRoot
	dryrunRoot = func() string { return other }
	defer func() { dryrunRoot = oldRoot }()
	old := dryrunOptions
	dryrunOptions = func() dryrun.Options {
		return dryrun.Options{RealDataDir: data, Home: filepath.Join(base, "home"), When: []string{"today"}, Now: time.Now,
			Scan: func(context.Context, string, string, string) ([]byte, error) { return []byte(`{}`), nil }}
	}
	defer func() { dryrunOptions = old }()
	var out, errb bytes.Buffer
	args := []string{"dryrun", "prepare", "--engine", engine, "--prompt", prompt, "--root", root, "--repo", repo}
	if code := dispatch(args, &out, &errb); code != exitOK {
		t.Fatalf("exit code = %d, want %d: %s", code, exitOK, errb.String())
	}
	runs, _ := os.ReadDir(filepath.Join(root, "runs"))
	if len(runs) != 1 {
		t.Errorf("the root of the flag holds %d run(s), want 1", len(runs))
	}
	if _, err := os.Stat(other); err == nil {
		t.Errorf("the default root was used")
	}
}
