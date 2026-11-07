package engine

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedtrust"
	"github.com/deiu/flare/internal/testfeed"
)

// testKeys gives the test key as the keys of the build.
func testKeys(t *testing.T) func() ([]ed25519.PublicKey, error) {
	t.Helper()
	pub, err := feed.LoadPublicKey(testfeed.PubKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	return func() ([]ed25519.PublicKey, error) { return []ed25519.PublicKey{pub}, nil }
}

func TestTheEngineReadsNoKeyFromThePipelineFolder(t *testing.T) {
	repo := t.TempDir()
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	// The home folder has no flare-pipeline folder, and no --pubkey is given.
	o.PubKeyPath = ""
	o.BuildKeys = testKeys(t)
	if _, err := os.Stat(filepath.Join(o.Home, "Library")); err == nil {
		t.Fatal("the test home folder must have no Library folder")
	}
	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("scan with the keys of the build: %v", err)
	}
	if out.FeedSeq != 1 || len(out.Findings) != 1 {
		t.Errorf("FeedSeq = %d, findings = %v, want seq 1 and the lodash finding", out.FeedSeq, keysOf(out.Findings))
	}
}

func TestTheKeysOfTheBuildAreUsedOrRefused(t *testing.T) {
	_, other, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		keys func() ([]ed25519.PublicKey, error)
		want error
	}{
		{"no key in the build", func() ([]ed25519.PublicKey, error) { return nil, nil }, ErrNoKey},
		{"a build key of another feed", func() ([]ed25519.PublicKey, error) {
			return []ed25519.PublicKey{other.Public().(ed25519.PublicKey)}, nil
		}, ErrFeedRefused},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := codeOptions(t, builtFeed(t, "seq1"))
			o.PubKeyPath = ""
			o.BuildKeys = tc.keys
			if _, _, err := Run(context.Background(), o); !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
		})
	}
	t.Run("a scan with no sync needs no key", func(t *testing.T) {
		o := codeOptions(t, builtFeed(t, "seq1"))
		o.PubKeyPath = ""
		o.NoSync = true
		o.BuildKeys = func() ([]ed25519.PublicKey, error) { return nil, nil }
		if _, _, err := Run(context.Background(), o); err != nil {
			t.Errorf("error = %v, want none", err)
		}
	})
}

func TestTheFeedURLOrder(t *testing.T) {
	home := t.TempDir()
	build, _ := feedtrust.URL(home)
	tests := []struct {
		name string
		feed string
		want string
	}{
		{"--feed first", "/some/folder", "/some/folder"},
		{"--feed with a URL", "https://other.example/feed/", "https://other.example/feed/"},
		{"no --feed gives the URL of the build", "", build},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FeedLocation(Options{FeedURL: tc.feed, FeedHome: home}, nil)
			if err != nil || got.URL != tc.want || got.Fixed != (tc.feed != "") {
				t.Errorf("FeedLocation = %+v, %v, want %q, fixed %v", got, err, tc.want, tc.feed != "")
			}
		})
	}
	// --home changes the scanned home, not the feed.
	other := t.TempDir()
	if got, _ := FeedLocation(Options{Home: other, FeedHome: home}, nil); got.URL != build {
		t.Errorf("FeedLocation with another Home = %q, want %q", got.URL, build)
	}
}

func TestTheFallbackFeedSyncsWhenNoFeedIsGiven(t *testing.T) {
	repo := t.TempDir()
	writeLodash(t, repo)
	o := codeOptions(t, "", repo)
	o.PubKeyPath = ""
	o.BuildKeys = testKeys(t)
	o.FeedHome = o.Home
	fallback, err := url.Parse(feedtrust.FallbackURL(o.Home))
	if err != nil {
		t.Fatal(err)
	}
	testfeed.Build(t, fallback.Path, "seq1")
	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("scan from the fallback feed: %v", err)
	}
	if out.FeedSeq != 1 || out.FeedSource != "folder" {
		t.Errorf("FeedSeq = %d, FeedSource = %q, want 1 and folder", out.FeedSeq, out.FeedSource)
	}
}

func TestTheOutputNamesTheFeedSourceAndTimes(t *testing.T) {
	dir := builtFeed(t, "seq1")
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "http://")

	tests := []struct {
		name string
		feed string
		want string
	}{
		{"an http feed names its host and port", server.URL + "/", host},
		{"a folder is the word folder", dir, "folder"},
		{"a file URL is the word folder", "file://" + dir, "folder"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			writeLodash(t, repo)
			o := codeOptions(t, tc.feed, repo)
			out, _, err := Run(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			if out.FeedSource != tc.want {
				t.Errorf("FeedSource = %q, want %q", out.FeedSource, tc.want)
			}
			if out.FeedChecked == nil || !out.FeedChecked.Equal(testNow) {
				t.Errorf("FeedChecked = %v, want %v", out.FeedChecked, testNow)
			}
			if out.FeedExpires != nil {
				t.Errorf("FeedExpires = %v, want none: the frozen feed has no expiry", out.FeedExpires)
			}
			raw, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), dir) {
				t.Errorf("the output holds the feed folder %q", dir)
			}

			// With --no-sync the source and the times come from the database.
			db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			exp := testNow.Add(48 * time.Hour)
			if err := db.SetFeedExpires(exp); err != nil {
				t.Fatal(err)
			}
			db.Close()
			o.NoSync = true
			o.FeedURL = filepath.Join(t.TempDir(), "gone")
			again, _, err := Run(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			if again.FeedSource != tc.want {
				t.Errorf("FeedSource with no sync = %q, want %q", again.FeedSource, tc.want)
			}
			if again.FeedExpires == nil || !again.FeedExpires.Equal(exp) {
				t.Errorf("FeedExpires = %v, want %v", again.FeedExpires, exp)
			}
		})
	}
}

func TestFeedTrustRefusesAnEmptyKeyList(t *testing.T) {
	_, err := FeedTrust(Options{BuildKeys: func() ([]ed25519.PublicKey, error) { return nil, nil }})
	if !errors.Is(err, ErrNoKey) {
		t.Errorf("error = %v, want ErrNoKey", err)
	}
}

func TestPubkeyReplacesTheBuildKeysAndIsExact(t *testing.T) {
	build := testKeys(t)
	keyFile := filepath.Join(t.TempDir(), "other.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(t.TempDir(), "other.key"), keyFile); err != nil {
		t.Fatal(err)
	}
	given, err := FeedTrust(Options{PubKeyPath: keyFile, BuildKeys: build})
	if err != nil {
		t.Fatal(err)
	}
	if !given.Exact || len(given.Keys) != 1 {
		t.Errorf("--pubkey trust = %+v, want one exact key", given)
	}
	if bk, _ := build(); given.Keys[0].Equal(bk[0]) {
		t.Error("--pubkey gave the key of the build")
	}
	fromBuild, err := FeedTrust(Options{BuildKeys: build})
	if err != nil {
		t.Fatal(err)
	}
	if fromBuild.Exact || len(fromBuild.Keys) != 1 {
		t.Errorf("build trust = %+v, want one key that is not exact", fromBuild)
	}
}

// signMovedTo signs the manifest of the feed folder again with the test key
// and a moved_to, the way the pipeline does for the host that is left.
func signMovedTo(t *testing.T, dir, movedTo string) {
	t.Helper()
	key, err := feed.LoadPrivateKey(filepath.Join(testfeed.Root(), "test.key"))
	if err != nil {
		t.Fatal(err)
	}
	m := testfeed.Build(t, dir, "seq1")
	m.MovedTo = movedTo
	env, err := feed.SignManifest(m, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), env, 0o644); err != nil {
		t.Fatal(err)
	}
}

// movedWorld is a scan of a lock file with no --feed. The feed of the build is
// the fallback folder under the home, and its manifest names a move to an http
// host. That host serves the same manifest as the pipeline writes it: with the
// same moved_to, so the move is "already here" there.
type movedWorld struct {
	o        Options
	fallback string // the fallback feed folder
	host     string // host and port of the new address
	newURL   string
}

func newMovedWorld(t *testing.T, movedTo func(newURL string) string) movedWorld {
	t.Helper()
	repo := t.TempDir()
	writeLodash(t, repo)
	o := codeOptions(t, "", repo)
	o.PubKeyPath = ""
	o.BuildKeys = testKeys(t)
	o.FeedHome = o.Home

	newDir := t.TempDir()
	server := httptest.NewServer(http.FileServer(http.Dir(newDir)))
	t.Cleanup(server.Close)
	signMovedTo(t, newDir, server.URL)

	u, err := url.Parse(feedtrust.FallbackURL(o.Home))
	if err != nil {
		t.Fatal(err)
	}
	signMovedTo(t, u.Path, movedTo(server.URL))
	return movedWorld{o: o, fallback: u.Path, host: strings.TrimPrefix(server.URL, "http://"), newURL: server.URL}
}

func (w movedWorld) movedURL(t *testing.T) (string, bool) {
	t.Helper()
	db, err := edb.Open(filepath.Join(w.o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	u, ok, err := db.MovedURL()
	if err != nil {
		t.Fatal(err)
	}
	return u, ok
}

func TestResetReturnsToTheBuildURL(t *testing.T) {
	w := newMovedWorld(t, func(n string) string { return n })
	if _, _, err := Run(context.Background(), w.o); err != nil {
		t.Fatal(err)
	}

	db, err := edb.Open(filepath.Join(w.o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := FeedLocation(w.o, db); got.URL != w.newURL || got.Fixed {
		t.Errorf("location with a stored move = %+v, want %q, not fixed", got, w.newURL)
	}
	if err := db.ResetFeed(); err != nil {
		t.Fatal(err)
	}
	build, _ := feedtrust.URL(w.o.FeedHome)
	if got, _ := FeedLocation(w.o, db); got.URL != build {
		t.Errorf("location after a reset = %q, want the URL of the build %q", got.URL, build)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// The build's host still serves the move, so the next scan moves again.
	out, _, err := Run(context.Background(), w.o)
	if err != nil {
		t.Fatal(err)
	}
	if out.FeedSource != w.host {
		t.Errorf("FeedSource = %q, want %q", out.FeedSource, w.host)
	}
}
