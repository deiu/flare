package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestGocallSubcommandRunsTheAnalysis proves that flare-harness answers as
// the child of the Go call check: engine.Run in a harness run starts this
// binary with `gocall`, and a binary without the subcommand exits with the
// usage code, which leaves every Go finding without call data.
func TestGocallSubcommandRunsTheAnalysis(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not on PATH")
	}
	// The child normally gets these from gocall.Check; here the subcommand
	// runs in the test process, and the fixture vendors its dependency.
	t.Setenv("GOFLAGS", "-mod=vendor")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	db := t.TempDir()
	rec := `{"id":"GO-2099-0001","modified":"2026-01-02T00:00:00Z","details":"","affected":[{"package":{"ecosystem":"Go","name":"example.com/vulnlib"},` +
		`"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.1.0"}]}],` +
		`"ecosystem_specific":{"imports":[{"path":"example.com/vulnlib/parse","symbols":["Unsafe"]}]}}]}`
	if err := os.WriteFile(filepath.Join(db, "GO-2099-0001.json"), []byte(rec), 0o600); err != nil {
		t.Fatal(err)
	}
	module := filepath.Join("..", "..", "internal", "gocall", "testdata", "mod")
	var stdout, stderr bytes.Buffer
	if code := dispatch([]string{"gocall", module, db}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitOK, stderr.String())
	}
	if !bytes.Contains(stdout.Bytes(), []byte(`"finding"`)) {
		t.Errorf("stdout has no govulncheck finding message")
	}
}
