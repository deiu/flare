package main

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/testfeed"
)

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
