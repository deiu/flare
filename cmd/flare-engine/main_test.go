package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/gocall"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/testfeed"
)

// TestMain lets this test binary stand in for `flare-engine gocall`: the
// scan tests run engine.Run in this process, and the test binary has no
// gocall subcommand (gocall.MainForTests says why).
func TestMain(m *testing.M) {
	os.Exit(gocall.MainForTests(m))
}

// runSyncCmd runs `flare-engine sync` and returns its exit code.
func runSyncCmd(t *testing.T, feedDir, data string, extra ...string) int {
	t.Helper()
	args := append([]string{"sync", "--feed", feedDir, "--pubkey", testfeed.PubKeyPath(), "--data", data}, extra...)
	return dispatch(args, &bytes.Buffer{}, &bytes.Buffer{})
}

func TestSyncCommandExitCodes(t *testing.T) {
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))

	other := filepath.Join(t.TempDir(), "other.key.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(t.TempDir(), "other.key"), other); err != nil {
		t.Fatal(err)
	}

	t.Run("a good feed is synced", func(t *testing.T) {
		if code := runSyncCmd(t, feedDir, t.TempDir()); code != exitOK {
			t.Errorf("exit code = %d, want %d", code, exitOK)
		}
	})
	t.Run("a feed signed by another key is refused", func(t *testing.T) {
		args := []string{"sync", "--feed", feedDir, "--pubkey", other, "--data", t.TempDir()}
		if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != exitFeedRefused {
			t.Errorf("exit code = %d, want %d", code, exitFeedRefused)
		}
	})
	t.Run("a running engine locks the data folder", func(t *testing.T) {
		data := t.TempDir()
		release, err := lock.Acquire(filepath.Join(data, "engine.lock"))
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if code := runSyncCmd(t, feedDir, data); code != exitLocked {
			t.Errorf("exit code = %d, want %d", code, exitLocked)
		}
	})
	t.Run("a missing feed is fatal", func(t *testing.T) {
		if code := runSyncCmd(t, filepath.Join(t.TempDir(), "none"), t.TempDir()); code != exitFatal {
			t.Errorf("exit code = %d, want %d", code, exitFatal)
		}
	})
}

func TestSyncCommandResetAcceptsAnOlderFeed(t *testing.T) {
	seq1 := filepath.Join(testfeed.Root(), "seq1")
	older, newer := t.TempDir(), t.TempDir()
	testfeed.Build(t, older, seq1)
	testfeed.Build(t, newer, seq1, filepath.Join(testfeed.Root(), "seq2"))
	data := t.TempDir()

	if code := runSyncCmd(t, newer, data); code != exitOK {
		t.Fatalf("sync of the newer feed: exit code = %d", code)
	}
	if code := runSyncCmd(t, older, data); code != exitFeedRefused {
		t.Errorf("older feed: exit code = %d, want %d", code, exitFeedRefused)
	}
	if code := runSyncCmd(t, older, data, "--reset"); code != exitOK {
		t.Errorf("older feed with --reset: exit code = %d, want %d", code, exitOK)
	}
}

func TestScanCommandExitCodeTellsHowTheScanEnded(t *testing.T) {
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	repo := filepath.Join(filepath.Dir(testfeed.Root()), "layer1", "code-malicious", "input", "code")
	other := filepath.Join(t.TempDir(), "other.key.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(t.TempDir(), "other.key"), other); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		extra []string
		lock  bool
		want  int
	}{
		{"a scan with findings is done", nil, false, exitOK},
		{"the text summary is done too", []string{"--format", "text"}, false, exitOK},
		{"a folder that is gone fails the code area", []string{"--folders", filepath.Join(t.TempDir(), "gone")}, false, exitAreaFailed},
		{"a running engine locks the data folder", nil, true, exitLocked},
		{"a feed signed by another key is refused", []string{"--pubkey", other}, false, exitFeedRefused},
		{"an empty home folder is a usage error", []string{"--home", ""}, false, exitUsage},
		{"an unknown area is a usage error", []string{"--areas", "phone"}, false, exitUsage},
		{"an unknown format is a usage error", []string{"--format", "xml"}, false, exitUsage},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := t.TempDir()
			if tc.lock {
				release, err := lock.Acquire(filepath.Join(data, "engine.lock"))
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			// Later flags win, so a row can replace the folder or the key.
			args := append([]string{"scan", "--feed", feedDir, "--pubkey", testfeed.PubKeyPath(), "--data", data,
				"--home", t.TempDir(), "--root", t.TempDir(), "--areas", "code", "--folders", repo, "--no-notify-state"}, tc.extra...)
			var stdout bytes.Buffer
			if code := dispatch(args, &stdout, &bytes.Buffer{}); code != tc.want {
				t.Fatalf("exit code = %d, want %d", code, tc.want)
			}
			if tc.want != exitOK || len(tc.extra) > 0 {
				return
			}
			var out finding.Output
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatalf("stdout is not the output JSON: %v", err)
			}
			if len(out.Findings) != 1 || out.Findings[0].Kind != finding.KindMalicious {
				t.Errorf("findings = %+v, want the evil-pkg finding", out.Findings)
			}
		})
	}
}

func TestMarkCommandExitCodes(t *testing.T) {
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	repo := filepath.Join(filepath.Dir(testfeed.Root()), "layer1", "code-malicious", "input", "code")
	data := t.TempDir()
	var stdout bytes.Buffer
	scan := []string{"scan", "--feed", feedDir, "--pubkey", testfeed.PubKeyPath(), "--data", data,
		"--home", t.TempDir(), "--root", t.TempDir(), "--areas", "code", "--folders", repo, "--no-notify-state"}
	if code := dispatch(scan, &stdout, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("scan: exit code = %d", code)
	}
	var out finding.Output
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || len(out.Findings) != 1 {
		t.Fatalf("scan output = %s (err %v), want one finding", stdout.Bytes(), err)
	}
	key := out.Findings[0].Key

	// The rows run in order on one data folder: the second remove finds no
	// mark, because the first removed it.
	steps := []struct {
		name string
		args []string
		want int
	}{
		{"a mark with no reason is a usage error", []string{"--key", key}, exitUsage},
		{"a mark with no key is a usage error", []string{"--reason", "test only"}, exitUsage},
		{"a mark on a stored finding is done", []string{"--key", key, "--reason", "test only"}, exitOK},
		{"a mark on an unknown key fails", []string{"--key", "vuln|npm|x|y|1|CVE-1", "--reason", "typo"}, exitFatal},
		{"a remove of the mark is done", []string{"--key", key, "--remove"}, exitOK},
		{"a remove with no mark fails", []string{"--key", key, "--remove"}, exitFatal},
	}
	for _, s := range steps {
		args := append([]string{"mark", "--data", data}, s.args...)
		if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != s.want {
			t.Errorf("%s: exit code = %d, want %d", s.name, code, s.want)
		}
	}
}
