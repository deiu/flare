package main

import (
	"bytes"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/testfeed"
)

// runFeedCheckCmd runs `flare-engine feed-check` with the test key and returns
// its exit code.
func runFeedCheckCmd(t *testing.T, feedURL, data string) int {
	t.Helper()
	args := []string{"feed-check", "--feed", feedURL, "--pubkey", testfeed.PubKeyPath(), "--data", data}
	return dispatch(args, &bytes.Buffer{}, &bytes.Buffer{})
}

// testFeed publishes the given seq folders of the test feed to a new folder.
func testFeed(t *testing.T, seqDirs ...string) string {
	t.Helper()
	out := t.TempDir()
	var dirs []string
	for _, d := range seqDirs {
		dirs = append(dirs, filepath.Join(testfeed.Root(), d))
	}
	testfeed.Build(t, out, dirs...)
	return out
}

// syncedAtSeq1 is a data folder whose database holds the test feed at seq 1.
func syncedAtSeq1(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	if code := runSyncCmd(t, testFeed(t, "seq1"), data); code != exitOK {
		t.Fatalf("sync: exit code = %d", code)
	}
	return data
}

// downHost is the URL of a host that no longer answers.
func downHost(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return srv.URL
}

func TestFeedCheckExitCodes(t *testing.T) {
	for name, tc := range map[string]struct {
		data func(t *testing.T) string
		feed func(t *testing.T) string
		want int
		// empty is true when the data folder must hold no file after the
		// check.
		empty bool
	}{
		"a newer feed is 0": {
			data: syncedAtSeq1,
			feed: func(t *testing.T) string { return testFeed(t, "seq1", "seq2") },
			want: exitOK,
		},
		"the same feed is 8": {
			data: syncedAtSeq1,
			feed: func(t *testing.T) string { return testFeed(t, "seq1") },
			want: exitNotNewer,
		},
		"a feed of another key is 4": {
			data: syncedAtSeq1,
			feed: func(t *testing.T) string {
				dir := testFeed(t, "seq1")
				path := filepath.Join(dir, "manifest.json")
				env, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				pub, err := feed.LoadPublicKey(testfeed.PubKeyPath())
				if err != nil {
					t.Fatal(err)
				}
				m, err := feed.VerifyManifest(env, pub)
				if err != nil {
					t.Fatal(err)
				}
				m.Seq++
				_, priv, err := ed25519.GenerateKey(nil)
				if err != nil {
					t.Fatal(err)
				}
				resigned, err := feed.SignManifest(m, priv)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, resigned, 0o644); err != nil {
					t.Fatal(err)
				}
				return dir
			},
			want: exitFeedRefused,
		},
		"a host that is down is 1": {
			data: syncedAtSeq1,
			feed: downHost,
			want: exitFatal,
		},
		"no database is 0 and makes no file": {
			data: func(t *testing.T) string { return t.TempDir() },
			feed: func(t *testing.T) string {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					t.Errorf("the host got a request for %s", r.URL.Path)
				}))
				t.Cleanup(srv.Close)
				return srv.URL
			},
			want:  exitOK,
			empty: true,
		},
		"a database with no stored feed and a host that is down is 1": {
			data: func(t *testing.T) string {
				data := t.TempDir()
				db, err := edb.Open(filepath.Join(data, "engine.db"))
				if err != nil {
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
				return data
			},
			feed: downHost,
			want: exitFatal,
		},
	} {
		t.Run(name, func(t *testing.T) {
			data := tc.data(t)
			if code := runFeedCheckCmd(t, tc.feed(t), data); code != tc.want {
				t.Errorf("exit code = %d, want %d", code, tc.want)
			}
			if !tc.empty {
				return
			}
			if entries, err := os.ReadDir(data); err != nil || len(entries) != 0 {
				t.Errorf("the data folder holds %v (err %v), want nothing", entries, err)
			}
		})
	}
}

func TestFeedCheckRunsWhileAScanHoldsTheLock(t *testing.T) {
	data := syncedAtSeq1(t)
	release, err := lock.Acquire(filepath.Join(data, "engine.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if code := runFeedCheckCmd(t, testFeed(t, "seq1", "seq2"), data); code != exitOK {
		t.Errorf("exit code = %d, want %d", code, exitOK)
	}
}
