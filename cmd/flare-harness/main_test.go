package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feedtrust"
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
	if code := dispatch([]string{"gocall", module, db, "symbol"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitOK, stderr.String())
	}
	if !bytes.Contains(stdout.Bytes(), []byte(`"finding"`)) {
		t.Errorf("stdout has no govulncheck finding message")
	}
}

// TestOwnerReviewNeedsAPerson checks ruling R32: an owner review speaks for
// the owner, so it stops before anything is stored unless a person types yes
// in a terminal.
func TestOwnerReviewNeedsAPerson(t *testing.T) {
	cases := []struct {
		name     string
		terminal bool
		typed    string
	}{
		{"no terminal is refused", false, "yes\n"},
		{"y typed in a terminal is refused", true, "y\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oldIn, oldIs := confirmIn, stdinIsTerminal
			confirmIn, stdinIsTerminal = strings.NewReader(tc.typed), func() bool { return tc.terminal }
			defer func() { confirmIn, stdinIsTerminal = oldIn, oldIs }()
			args := []string{"review", "--layer", "2", "--scope", "vuln", "--value", "CVE-2021-23337",
				"--verdict", "accepted", "--reason", "only a test", "--who", "owner"}
			if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != exitNotConfirmed {
				t.Errorf("exit code = %d, want %d", code, exitNotConfirmed)
			}
		})
	}
}

// TestOwnerReviewWithYesIsStored checks the other side of ruling R32: with a
// typed yes in a terminal, the owner review is stored. The home folder and
// the working folder are temp folders, so the test touches no real review
// file or engine data.
func TestOwnerReviewWithYesIsStored(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Chdir(dir)
	reviews := filepath.Join(dir, "harness", "layer2", "reviews.json")
	if err := os.MkdirAll(filepath.Dir(reviews), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reviews, []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldIn, oldIs := confirmIn, stdinIsTerminal
	confirmIn, stdinIsTerminal = strings.NewReader("yes\n"), func() bool { return true }
	defer func() { confirmIn, stdinIsTerminal = oldIn, oldIs }()

	args := []string{"review", "--layer", "2", "--scope", "vuln", "--value", "CVE-2021-23337",
		"--verdict", "accepted", "--reason", "only a test", "--who", "owner"}
	if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("exit code = %d, want %d", code, exitOK)
	}
	body, err := os.ReadFile(reviews)
	if err != nil {
		t.Fatal(err)
	}
	var stored []struct {
		Who     string `json:"who"`
		Verdict string `json:"verdict"`
	}
	if err := json.Unmarshal(body, &stored); err != nil || len(stored) != 1 || stored[0].Who != "owner" || stored[0].Verdict != "accepted" {
		t.Errorf("review file = %s (err %v), want the owner's accepted review", body, err)
	}
}

// TestMain keeps every test off the feed URL of the committed trust.json.
func TestMain(m *testing.M) {
	feedtrust.SetURLForTests("")
	os.Exit(m.Run())
}
