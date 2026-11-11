package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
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
