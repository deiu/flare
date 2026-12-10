package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/agent"
	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/feedtrust"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/gocall"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/inventory/ports"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/testfeed"
	"github.com/deiu/flare/internal/things"
)

// TestMain lets this test binary stand in for `flare-engine gocall`: the
// scan tests run engine.Run in this process, and the test binary has no
// gocall subcommand (gocall.MainForTests says why).
func TestMain(m *testing.M) {
	// The tests mean the development fallback or a test host, never the URL in
	// the committed trust.json.
	feedtrust.SetURLForTests("")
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
	t.Run("sync of an older feed exits 0 and prints the note", func(t *testing.T) {
		newer := t.TempDir()
		testfeed.Build(t, newer, filepath.Join(testfeed.Root(), "seq1"), filepath.Join(testfeed.Root(), "seq2"))
		data := t.TempDir()
		if code := runSyncCmd(t, newer, data); code != exitOK {
			t.Fatalf("sync of the newer feed: exit code = %d", code)
		}
		var stdout, stderr bytes.Buffer
		args := []string{"sync", "--feed", feedDir, "--pubkey", testfeed.PubKeyPath(), "--data", data}
		if code := dispatch(args, &stdout, &stderr); code != exitOK {
			t.Errorf("exit code = %d, want %d; stderr %q", code, exitOK, stderr.String())
		}
		if want := "The feed host served an older feed (seq 1); Flare kept the data of seq 2."; !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout = %q, want the line %q", stdout.String(), want)
		}
		if strings.Contains(stderr.String(), "--reset") {
			t.Errorf("stderr = %q, want no --reset hint for a feed that is only older", stderr.String())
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

func TestACommandWithNoTrustedKeyNamesPubkey(t *testing.T) {
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	prev := buildKeys
	buildKeys = func() ([]ed25519.PublicKey, error) { return nil, nil }
	t.Cleanup(func() { buildKeys = prev })

	t.Run("sync", func(t *testing.T) {
		o := engine.Options{FeedURL: feedDir, DataDir: t.TempDir(), BuildKeys: buildKeys}
		if err := runSync(context.Background(), o, false, &bytes.Buffer{}); !errors.Is(err, engine.ErrNoKey) {
			t.Errorf("runSync error = %v, want engine.ErrNoKey", err)
		}
		if code := runSyncCmdNoKey(t, feedDir); code != exitFatal {
			t.Errorf("exit code = %d, want %d", code, exitFatal)
		}
	})
	t.Run("scan", func(t *testing.T) {
		args := []string{"scan", "--feed", feedDir, "--data", t.TempDir(), "--home", t.TempDir(), "--root", t.TempDir(), "--areas", "code"}
		if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != exitFatal {
			t.Errorf("exit code = %d, want %d", code, exitFatal)
		}
	})
}

func runSyncCmdNoKey(t *testing.T, feedDir string) int {
	t.Helper()
	return dispatch([]string{"sync", "--feed", feedDir, "--data", t.TempDir()}, &bytes.Buffer{}, &bytes.Buffer{})
}

// movedFeeds makes the fallback feed of a home folder name a move to an http
// host that serves the same feed, and returns the home and the host's URL.
func movedFeeds(t *testing.T) (home, newURL string) {
	t.Helper()
	key, err := feed.LoadPrivateKey(filepath.Join(testfeed.Root(), "test.key"))
	if err != nil {
		t.Fatal(err)
	}
	newDir := t.TempDir()
	server := httptest.NewServer(http.FileServer(http.Dir(newDir)))
	t.Cleanup(server.Close)
	home = t.TempDir()
	u, err := url.Parse(feedtrust.FallbackURL(home))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{newDir, u.Path} {
		m := testfeed.Build(t, dir, filepath.Join(testfeed.Root(), "seq1"))
		m.MovedTo = server.URL
		env, err := feed.SignManifest(m, key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), env, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home, server.URL
}

func TestSyncResetClearsAStoredMove(t *testing.T) {
	home, newURL := movedFeeds(t)
	pub, err := feed.LoadPublicKey(testfeed.PubKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	keys := func() ([]ed25519.PublicKey, error) { return []ed25519.PublicKey{pub}, nil }
	data := t.TempDir()
	o := engine.Options{DataDir: data, FeedHome: home, BuildKeys: keys}
	storedMove := func() (string, bool) {
		db, err := edb.Open(filepath.Join(data, "engine.db"))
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

	var out bytes.Buffer
	if err := runSync(context.Background(), o, false, &out); err != nil {
		t.Fatal(err)
	}
	if u, ok := storedMove(); !ok || u != newURL {
		t.Fatalf("stored move = %q, %v, want %q", u, ok, newURL)
	}
	// A reset clears the move before the address is chosen, and the build's
	// host still names it, so the sync reads the address of the build and
	// moves again. Read from the stored address, the new host would say
	// "already here" and nothing would be stored again.
	if err := runSync(context.Background(), o, true, &out); err != nil {
		t.Fatal(err)
	}
	if u, ok := storedMove(); !ok || u != newURL {
		t.Errorf("stored move after a reset = %q, %v, want %q again, from the address of the build", u, ok, newURL)
	}
}

func TestSyncCommandDoesNotKeepAnUnusedShardFromThePrune(t *testing.T) {
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	data := t.TempDir()
	dbPath := filepath.Join(data, "engine.db")
	pub, err := feed.LoadPublicKey(testfeed.PubKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	src, err := feedsync.Open(feedDir)
	if err != nil {
		t.Fatal(err)
	}
	// A scan 40 days ago was the last one that needed npm.
	db, err := edb.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := feedsync.Sync(context.Background(), db, src, feedsync.Trust{Keys: []ed25519.PublicKey{pub}, Exact: true}, []string{"npm"}, t.TempDir(), time.Now().Add(-40*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// The sync command syncs npm again, because the database holds it, but
	// it is no scan: it must not say that npm was needed today.
	if code := runSyncCmd(t, feedDir, data); code != exitOK {
		t.Fatalf("exit code = %d, want %d", code, exitOK)
	}

	db, err = edb.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gone, err := db.PruneShards(nil, time.Now(), 30*24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(gone, "npm") {
		t.Errorf("pruned %v, want npm: only a scan marks a shard as needed", gone)
	}
}

func TestSyncCommandResetAcceptsAFeedOfAnotherKey(t *testing.T) {
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	data := t.TempDir()
	if code := runSyncCmd(t, feedDir, data); code != exitOK {
		t.Fatalf("sync of the feed: exit code = %d", code)
	}

	// The same feed, signed again by a key that the stored feed does not
	// accept: a lower seq of the same feed is only "not newer" (R394), so the
	// refusal and its --reset hint are for another key.
	dir := t.TempDir()
	privPath, pubPath := filepath.Join(dir, "k"), filepath.Join(dir, "k.pub")
	if err := feed.GenerateKeyFiles(privPath, pubPath); err != nil {
		t.Fatal(err)
	}
	priv, err := feed.LoadPrivateKey(privPath)
	if err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(feedDir, "manifest.json"))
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
	resigned, err := feed.SignManifest(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(feedDir, "manifest.json"), resigned, 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(extra ...string) (int, string) {
		var stderr bytes.Buffer
		args := append([]string{"sync", "--feed", feedDir, "--pubkey", pubPath, "--data", data}, extra...)
		return dispatch(args, &bytes.Buffer{}, &stderr), stderr.String()
	}
	if code, stderr := run(); code != exitFeedRefused || !strings.Contains(stderr, "--reset") {
		t.Errorf("feed of another key: exit code = %d, stderr %q, want %d and the --reset hint", code, stderr, exitFeedRefused)
	}
	if code, _ := run("--reset"); code != exitOK {
		t.Errorf("feed of another key with --reset: exit code = %d, want %d", code, exitOK)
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
		{"a frozen feed with no sync is a usage error", []string{"--frozen-feed", "--no-sync"}, false, exitUsage},
		{"--notify with --keep-state is a usage error", []string{"--notify", "--keep-state"}, false, exitUsage},
		{"a frozen feed is a scan of a data folder of its own", []string{"--frozen-feed"}, false, exitOK},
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
				"--home", t.TempDir(), "--root", t.TempDir(), "--areas", "code", "--folders", repo}, tc.extra...)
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
		"--home", t.TempDir(), "--root", t.TempDir(), "--areas", "code", "--folders", repo}
	if code := dispatch(scan, &stdout, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("scan: exit code = %d", code)
	}
	var out finding.Output
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || len(out.Findings) != 1 {
		t.Fatalf("scan output = %s (err %v), want one finding", stdout.Bytes(), err)
	}
	key := out.Findings[0].Key

	// The rows run in order on one data folder: the second remove finds no
	// mark, because the first removed it. A mark acts for the owner, so it
	// needs a terminal and a typed yes (engine design 12.6).
	steps := []struct {
		name     string
		args     []string
		terminal bool
		typed    string
		want     int
	}{
		{"a mark with no reason is a usage error", []string{"--key", key}, true, "yes\n", exitUsage},
		{"a mark with no key is a usage error", []string{"--reason", "test only"}, true, "yes\n", exitUsage},
		{"a mark with no terminal is refused", []string{"--key", key, "--reason", "test only"}, false, "yes\n", exitNotConfirmed},
		{"a mark answered y is refused", []string{"--key", key, "--reason", "test only"}, true, "y\n", exitNotConfirmed},
		{"a mark on a stored finding is done", []string{"--key", key, "--reason", "test only"}, true, "yes\n", exitOK},
		{"a mark on an unknown key fails", []string{"--key", "vuln|npm|x|y|1|CVE-1", "--reason", "typo"}, true, "yes\n", exitFatal},
		{"a remove with no terminal is refused", []string{"--key", key, "--remove"}, false, "yes\n", exitNotConfirmed},
		{"a remove of the mark is done", []string{"--key", key, "--remove"}, true, "yes\n", exitOK},
		{"a remove with no mark fails", []string{"--key", key, "--remove"}, true, "yes\n", exitFatal},
	}
	for _, s := range steps {
		withTerminal(t, s.terminal, s.typed)
		args := append([]string{"mark", "--data", data}, s.args...)
		if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != s.want {
			t.Errorf("%s: exit code = %d, want %d", s.name, code, s.want)
		}
	}
}

type noProcs struct{}

func (noProcs) Running() ([]macapps.Process, error) { return nil, nil }

type noPorts struct{}

func (noPorts) Listening(context.Context) ([]ports.Listener, error) { return nil, nil }

// TestMarkThingCommandExitCodes checks the --thing form of mark (R538, R539)
// on one data folder after one whole scan of a repo with a pillow and a
// requests pin.
func TestMarkThingCommandExitCodes(t *testing.T) {
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "requirements.txt"), []byte("pillow==9.5.0\nrequests==2.31.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An end-of-life FROM line gives an entry of the Docker group, also
	// with Docker off.
	if err := os.WriteFile(filepath.Join(repo, "Dockerfile"), []byte("FROM node:16\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	// Only a whole scan (every area, the stored folders) saves its output,
	// which the thing marks read, so the folder is stored first.
	withTerminal(t, false, "")
	withApp(t, nil)
	if code := dispatch([]string{"folders", "set", "--app", "--data", data, "--", repo}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("folders set: exit code = %d", code)
	}
	scan := func() finding.Output {
		t.Helper()
		o := engine.Options{
			DataDir: data, FeedURL: feedDir, PubKeyPath: testfeed.PubKeyPath(), Workers: 1,
			Home: t.TempDir(), Root: t.TempDir(), Areas: []string{engine.AreaMac, engine.AreaCode, engine.AreaDocker},
			// No test reads the processes, the ports, the Docker or the Gos of this Mac.
			Procs: noProcs{}, Ports: noPorts{}, LocalGos: func() []engine.LocalGo { return nil },
			Docker: func(context.Context, string) (docker.API, error) { return nil, docker.ErrNotRunning },
		}
		out, _, err := engine.Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		return out
	}
	repoThing := func(raw json.RawMessage) (things.Thing, bool) {
		var list []things.Thing
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		for _, th := range list {
			if th.Kind == things.KindRepo {
				return th, true
			}
		}
		return things.Thing{}, false
	}
	const why = "Ignored in the Flare app on 2026-11-10"
	out := scan()
	th, ok := repoThing(out.Things)
	if !ok || len(th.FindingKeys) != 2 {
		t.Fatalf("things = %s, want one repo thing of two findings", out.Things)
	}
	var top []things.Thing
	if err := json.Unmarshal(out.Things, &top); err != nil {
		t.Fatal(err)
	}
	var entry things.Thing
	for _, e := range things.Flatten(top) {
		if e.Kind == things.KindDockerEntry {
			entry = e
		}
	}
	if entry.ID == "" {
		t.Fatalf("things = %s, want an entry of the Docker group", out.Things)
	}
	entryArgs := []string{"--app", "--thing", entry.ID, "--reason", why}
	for _, k := range entry.FindingKeys {
		entryArgs = append(entryArgs, "--seen", k)
	}
	var requests string
	for _, f := range out.Findings {
		if f.Component.Name == "requests" {
			requests = f.Key
		}
	}
	rows := func() int {
		t.Helper()
		db, err := edb.OpenReadOnly(filepath.Join(data, "engine.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		marks, _, err := db.ThingMarks()
		if err != nil {
			t.Fatal(err)
		}
		return len(marks)
	}
	// The app sends one --seen for each key that the person saw (R538).
	var seenArgs []string
	for _, k := range th.FindingKeys {
		seenArgs = append(seenArgs, "--seen", k)
	}
	steps := []struct {
		name     string
		args     []string
		terminal bool
		app      bool
		want     int
		wantRows func() bool
	}{
		{"--key and --thing together is a usage error", []string{"--key", "k", "--thing", th.ID, "--reason", why}, true, false, exitUsage, nil},
		{"--app with --key is a usage error", []string{"--app", "--key", "k", "--reason", why}, false, true, exitUsage, nil},
		{"--thing with no reason is a usage error", []string{"--thing", th.ID}, true, false, exitUsage, nil},
		{"--thing with no terminal is refused", []string{"--thing", th.ID, "--reason", why}, false, false, exitNotConfirmed, func() bool { return rows() == 0 }},
		{"--thing from the app on an unknown thing is a usage error", []string{"--app", "--thing", "x", "--reason", why}, false, true, exitUsage, func() bool { return rows() == 0 }},
		{"--seen with --remove is a usage error", []string{"--app", "--thing", th.ID, "--remove", "--seen", requests}, false, true, exitUsage, nil},
		{"--seen with --key is a usage error", []string{"--key", "k", "--reason", why, "--seen", requests}, true, false, exitUsage, nil},
		{"--app and --seen from a shell is refused first", []string{"--app", "--thing", th.ID, "--reason", why, "--seen", requests}, false, false, exitNotConfirmed, func() bool { return rows() == 0 }},
		{"--thing from the app with no --seen is refused as changed", []string{"--app", "--thing", th.ID, "--reason", why}, false, true, exitThingChanged, func() bool { return rows() == 0 }},
		{"--thing from the app that saw one of two flaws is refused as changed", []string{"--app", "--thing", th.ID, "--reason", why, "--seen", requests}, false, true, exitThingChanged, func() bool { return rows() == 0 }},
		{"--thing in a terminal that saw one of two flaws is refused as changed", []string{"--thing", th.ID, "--reason", why, "--seen", requests}, true, false, exitThingChanged, func() bool { return rows() == 0 }},
		{"--thing docker from the app is a usage error: Ignore acts on one entry", []string{"--app", "--thing", things.GroupID, "--reason", why}, false, true, exitUsage, func() bool { return rows() == 0 }},
		{"an entry from the app that saw its keys is done", entryArgs, false, true, exitOK, func() bool { return rows() > 0 }},
		{"remove of the entry from the app is done", []string{"--app", "--thing", entry.ID, "--remove"}, false, true, exitOK, func() bool { return rows() == 0 }},
		{"--thing from the app is done", append([]string{"--app", "--thing", th.ID, "--reason", why}, seenArgs...), false, true, exitOK, func() bool { return rows() > 0 }},
		{"remove from the app is done", []string{"--app", "--thing", th.ID, "--remove"}, false, true, exitOK, func() bool { return rows() == 0 }},
		{"remove with nothing to remove is done", []string{"--app", "--thing", th.ID, "--remove"}, false, true, exitOK, func() bool { return rows() == 0 }},
	}
	for _, s := range steps {
		withTerminal(t, s.terminal, "yes\n")
		if s.app {
			withApp(t, nil)
		} else {
			withApp(t, agent.ErrNotTheApp)
		}
		args := append([]string{"mark", "--data", data}, s.args...)
		if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != s.want {
			t.Errorf("%s: exit code = %d, want %d", s.name, code, s.want)
		}
		if s.wantRows != nil && !s.wantRows() {
			t.Errorf("%s: thing marks = %d, not the state that the step asks for", s.name, rows())
		}
	}

	// The owner's ignore and the agent's mark cover one finding. Only a
	// remove from the app clears both, so one scan later the thing is out of
	// ignored (R538).
	o := engine.DefaultOptions()
	o.DataDir = data
	if err := engine.AgentMark(o, requests, "agent test"); err != nil {
		t.Fatalf("AgentMark: %v", err)
	}
	run := func(app, terminal bool, args ...string) int {
		t.Helper()
		withTerminal(t, terminal, "yes\n")
		if app {
			withApp(t, nil)
		} else {
			withApp(t, agent.ErrNotTheApp)
		}
		return dispatch(append([]string{"mark", "--data", data}, args...), &bytes.Buffer{}, &bytes.Buffer{})
	}
	ignore := func() {
		t.Helper()
		if code := run(true, false, append([]string{"--app", "--thing", th.ID, "--reason", why}, seenArgs...)...); code != exitOK {
			t.Fatalf("ignore: exit code = %d", code)
		}
		if got := scan(); len(got.Marked) != 2 {
			t.Fatalf("marked = %d after the ignore, want 2", len(got.Marked))
		}
	}
	ignore()
	// A shell that passes --app is refused before anything else, so it
	// cannot remove the agent's marks, and --app with --key is 5, not 64.
	if code := run(false, false, "--app", "--thing", th.ID, "--remove"); code != exitNotConfirmed {
		t.Errorf("remove with --app from a shell: exit code = %d, want %d", code, exitNotConfirmed)
	}
	if code := run(false, false, "--app", "--key", "k", "--reason", why); code != exitNotConfirmed {
		t.Errorf("--app with --key from a shell: exit code = %d, want %d", code, exitNotConfirmed)
	}
	if got := scan(); len(got.Marked) != 2 || rows() == 0 {
		t.Errorf("marked = %d, thing marks = %d after the refused shell, want 2 and some", len(got.Marked), rows())
	}
	// A person's remove in a terminal clears the owner's rows and keeps the agent's mark.
	if code := run(false, true, "--thing", th.ID, "--remove"); code != exitOK {
		t.Fatalf("remove in a terminal: exit code = %d", code)
	}
	if got := scan(); len(got.Marked) != 1 || got.Marked[0].Key != requests || rows() != 0 {
		t.Errorf("marked = %v, thing marks = %d after the terminal remove, want only the agent's mark", keysOfFindings(got.Marked), rows())
	}
	ignore()
	if code := run(true, false, "--app", "--thing", th.ID, "--remove"); code != exitOK {
		t.Fatalf("remove from the app: exit code = %d", code)
	}
	got := scan()
	if _, listed := repoThing(got.Ignored); listed || len(got.Marked) != 0 {
		t.Errorf("after the remove ignored = %s, marked = %d, want none", got.Ignored, len(got.Marked))
	}
	if _, back := repoThing(got.Things); !back {
		t.Errorf("things = %s, want the repo back", got.Things)
	}
}

func keysOfFindings(fs []finding.Finding) []string {
	var keys []string
	for _, f := range fs {
		keys = append(keys, f.Key)
	}
	return keys
}

// withTerminal makes the commands read a typed answer from a terminal, or
// from no terminal, until the test ends.
func withTerminal(t *testing.T, terminal bool, typed string) {
	t.Helper()
	oldIn, oldIs := confirmIn, stdinIsTerminal
	confirmIn, stdinIsTerminal = strings.NewReader(typed), func() bool { return terminal }
	t.Cleanup(func() { confirmIn, stdinIsTerminal = oldIn, oldIs })
}

// TestAgentEnableNeedsAPerson checks engine design 12.3: access turns on only
// after a typed yes in a terminal, and turning it off needs no person.
func TestAgentEnableNeedsAPerson(t *testing.T) {
	data := t.TempDir()
	steps := []struct {
		name       string
		cmd        string
		terminal   bool
		typed      string
		want       int
		wantAccess bool
	}{
		{"enable with no terminal is refused", "enable", false, "yes\n", exitNotConfirmed, false},
		{"enable answered y is refused", "enable", true, "y\n", exitNotConfirmed, false},
		{"enable with yes in a terminal turns access on", "enable", true, "yes\n", exitOK, true},
		{"disable needs no terminal", "disable", false, "", exitOK, false},
	}
	for _, s := range steps {
		withTerminal(t, s.terminal, s.typed)
		if code := dispatch([]string{"agent", s.cmd, "--data", data}, &bytes.Buffer{}, &bytes.Buffer{}); code != s.want {
			t.Errorf("%s: exit code = %d, want %d", s.name, code, s.want)
		}
		o := engine.DefaultOptions()
		o.DataDir = data
		st, err := agent.LoadSettings(o)
		if err != nil {
			t.Fatal(err)
		}
		if st.AgentAccess != s.wantAccess {
			t.Errorf("%s: agent access = %v, want %v", s.name, st.AgentAccess, s.wantAccess)
		}
	}
}

// TestScanRecordsNotificationsOnlyWithNotify checks ruling R39: a scan
// records its notifications as sent only with --notify, which the app
// passes, so an agent that runs the command cannot use one up before the
// person sees it. The malicious package alerts (ruling R69), and the first
// step is the first scan, of an empty folder, which never alerts. A scan
// with --keep-state, which the app passes while notifications are off,
// shows no notification and records none (R670).
func TestScanRecordsNotificationsOnlyWithNotify(t *testing.T) {
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	repo := filepath.Join(filepath.Dir(testfeed.Root()), "layer1", "code-malicious", "input", "code")
	data, home, root, empty := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	steps := []struct {
		name   string
		folder string
		flag   string // --notify, --keep-state or none
		want   int    // notifications in the output
	}{
		{"the first scan with --notify ends the first scan", empty, "--notify", 0},
		{"a scan without --notify shows the notification", repo, "", 1},
		{"a scan with --keep-state shows none", repo, "--keep-state", 0},
		{"a second scan without --notify shows it again, because nothing was recorded", repo, "", 1},
		{"a scan with --notify sends it and records it", repo, "--notify", 1},
		{"the next scan with --notify sends nothing new", repo, "--notify", 0},
	}
	for _, s := range steps {
		args := []string{"scan", "--feed", feedDir, "--pubkey", testfeed.PubKeyPath(), "--data", data,
			"--home", home, "--root", root, "--areas", "code", "--folders", s.folder}
		if s.flag != "" {
			args = append(args, s.flag)
		}
		var stdout bytes.Buffer
		if code := dispatch(args, &stdout, &bytes.Buffer{}); code != exitOK {
			t.Fatalf("%s: exit code = %d", s.name, code)
		}
		var out finding.Output
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Notifications) != s.want {
			t.Errorf("%s: notifications = %d, want %d", s.name, len(out.Notifications), s.want)
		}
	}
}

// TestFoldersSetNeedsAPerson checks engine design 12.5 and 12.6: the folders
// decide what every scan reads, so only a typed yes in a terminal changes
// them.
func TestFoldersSetNeedsAPerson(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	steps := []struct {
		name        string
		terminal    bool
		typed       string
		want        int
		wantFolders int
	}{
		{"set with no terminal is refused", false, "yes\n", exitNotConfirmed, 0},
		{"set answered y is refused", true, "y\n", exitNotConfirmed, 0},
		{"set with yes in a terminal stores the folder", true, "yes\n", exitOK, 1},
	}
	for _, s := range steps {
		withTerminal(t, s.terminal, s.typed)
		if code := dispatch([]string{"folders", "set", "--data", data, folder}, &bytes.Buffer{}, &bytes.Buffer{}); code != s.want {
			t.Errorf("%s: exit code = %d, want %d", s.name, code, s.want)
		}
		o := engine.DefaultOptions()
		o.DataDir = data
		st, err := agent.LoadSettings(o)
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Folders) != s.wantFolders {
			t.Errorf("%s: folders = %v, want %d", s.name, st.Folders, s.wantFolders)
		}
	}
}

// loadSettings reads the stored settings of a data folder.
func loadSettings(t *testing.T, data string) edb.Settings {
	t.Helper()
	o := engine.DefaultOptions()
	o.DataDir = data
	st, err := agent.LoadSettings(o)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// withApp makes the parent check of --app give err until the test ends.
func withApp(t *testing.T, err error) {
	t.Helper()
	old := fromApp
	fromApp = func() error { return err }
	t.Cleanup(func() { fromApp = old })
}

// TestTheAppPathIsRefusedOutsideTheApp checks ruling R189 with the real
// parent check: the test binary is not the Flare app, so --app exits 5 and
// changes nothing, even with a person who would type yes at a terminal.
func TestTheAppPathIsRefusedOutsideTheApp(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	withTerminal(t, true, "yes\n")
	for _, args := range [][]string{
		{"folders", "set", "--app", "--data", data, "--", folder},
		{"folders", "exclude", "--app", "--data", data, "--", folder},
		{"agent", "enable", "--app", "--data", data},
		{"mark", "--app", "--thing", "x", "--reason", "r", "--data", data},
		{"mark", "--app", "--thing", "x", "--remove", "--data", data},
	} {
		if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != exitNotConfirmed {
			t.Errorf("%v: exit code = %d, want %d", args, code, exitNotConfirmed)
		}
	}
	st := loadSettings(t, data)
	if st.AgentAccess || len(st.Folders) != 0 || len(st.ExcludedFolders) != 0 {
		t.Errorf("settings = %+v, want access off and no folders", st)
	}
}

// TestTheAppPathSetsFoldersAndAccess checks that the app, once the parent
// check passes, sets the folders and turns access on with no terminal, and
// that no folder argument clears the list (ruling R190).
func TestTheAppPathSetsFoldersAndAccess(t *testing.T) {
	data, a, b := t.TempDir(), t.TempDir(), t.TempDir()
	withTerminal(t, false, "")
	withApp(t, nil)
	steps := []struct {
		name        string
		args        []string
		want        int
		wantFolders []string
		wantAccess  bool
	}{
		{"set stores each folder", []string{"folders", "set", "--app", "--data", data, "--", a, b}, exitOK, []string{a, b}, false},
		{"enable turns access on", []string{"agent", "enable", "--app", "--data", data}, exitOK, []string{a, b}, true},
		{"an empty folder name is a usage error", []string{"folders", "set", "--app", "--data", data, "--", a, ""}, exitUsage, []string{a, b}, true},
		{"no folder clears the list", []string{"folders", "set", "--app", "--data", data, "--"}, exitOK, nil, true},
	}
	for _, s := range steps {
		if code := dispatch(s.args, &bytes.Buffer{}, &bytes.Buffer{}); code != s.want {
			t.Errorf("%s: exit code = %d, want %d", s.name, code, s.want)
		}
		st := loadSettings(t, data)
		if !slices.Equal(st.Folders, s.wantFolders) || st.AgentAccess != s.wantAccess {
			t.Errorf("%s: folders = %v, access = %v; want %v, %v", s.name, st.Folders, st.AgentAccess, s.wantFolders, s.wantAccess)
		}
	}
}

// TestTheAppPathKeepsAFolderWithACommaWhole checks ruling R190 and Review
// Focus 8 of the plan: with --app, a comma or a leading dash stays in the
// folder name.
func TestTheAppPathKeepsAFolderWithACommaWhole(t *testing.T) {
	data := t.TempDir()
	t.Chdir(t.TempDir())
	for _, name := range []string{"a,b", "-dash"} {
		if err := os.Mkdir(name, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	withApp(t, nil)
	args := []string{"folders", "set", "--app", "--data", data, "--", "a,b", "-dash"}
	if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("exit code = %d, want %d", code, exitOK)
	}
	want := []string{filepath.Join(wd, "a,b"), filepath.Join(wd, "-dash")}
	if got := loadSettings(t, data).Folders; !slices.Equal(got, want) {
		t.Errorf("folders = %v, want %v", got, want)
	}
}

func TestTextOutputSaysWhenTheDataFolderIsAboveItsLimit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bytes int64
		want  bool
	}{
		{"above the limit", 600 << 20, true},
		{"at the limit", 500 << 20, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := finding.NewOutput()
			out.Storage = finding.Storage{DataBytes: tc.bytes, LimitBytes: 500 << 20}
			var buf bytes.Buffer
			writeText(&buf, out, engine.Stats{})
			// The line is the contract of the owner's request (main design 11.1).
			if got := strings.Contains(buf.String(), "data folder above its limit"); got != tc.want {
				t.Errorf("line printed = %v, want %v", got, tc.want)
			}
			if len(out.Errors) != 0 {
				t.Errorf("the size is not an error, got %v", out.Errors)
			}
		})
	}
}

// seedSavedScan stores a scan output with one critical, exposed Mac app
// finding, a summary item that is no alert, in a data folder. It returns the
// ID of the app's thing, which the output holds too.
func seedSavedScan(t *testing.T, data string) string {
	t.Helper()
	now := time.Date(2026, 11, 5, 8, 0, 0, 0, time.UTC)
	f := finding.Finding{
		Key:        "app|exposedapp|1.0|CVE-2026-0001",
		Component:  inventory.Component{Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "exposedapp", Version: "1.0"},
		VulnID:     "CVE-2026-0001",
		Kind:       finding.KindVuln,
		Severity:   feed.Severity{Level: feed.SeverityCritical},
		Exposed:    true,
		Confidence: "certain",
		FirstSeen:  now,
	}
	f.Facts = finding.FactsOf(f)
	f.Tier = finding.Tier(f.Facts)
	out := finding.NewOutput()
	out.Generated = now
	out.Findings = []finding.Finding{f}
	built := things.Build(out.Findings)
	var err error
	if out.Things, err = json.Marshal(built); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveOutput(body, now); err != nil {
		t.Fatal(err)
	}
	return built[0].ID
}

// runTomorrow runs `flare-engine tomorrow` on a data folder and returns its
// exit code.
func runTomorrow(data, id string, extra ...string) int {
	return dispatch(append([]string{"tomorrow", "--data", data, "--thing", id}, extra...), &bytes.Buffer{}, &bytes.Buffer{})
}

// hasTomorrow reports whether a thing has a "Tomorrow" mark.
func hasTomorrow(t *testing.T, data, id string) bool {
	t.Helper()
	db, err := edb.Open(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	marks, err := db.Tomorrows()
	if err != nil {
		t.Fatal(err)
	}
	_, ok := marks[id]
	return ok
}

// tomorrowUntil is the end time of the command tests. The command reads the
// real clock, and the end must be after now and at most 48 hours later.
var tomorrowUntil = time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)

// TestTomorrowAsksForYesWithoutApp checks that a "Tomorrow" mark acts for
// the owner: with no --app, it needs a typed yes in a terminal, as mark does
// (engine design 12.6). The rows run in order on one data folder.
func TestTomorrowAsksForYesWithoutApp(t *testing.T) {
	data := t.TempDir()
	id := seedSavedScan(t, data)
	steps := []struct {
		name     string
		thing    string
		args     []string
		terminal bool
		typed    string
		want     int
		wantMark bool
	}{
		{"no --until is a usage error", id, nil, true, "yes\n", exitUsage, false},
		{"an --until that is no time is a usage error", id, []string{"--until", "tomorrow"}, true, "yes\n", exitUsage, false},
		{"--until with --clear is a usage error", id, []string{"--until", tomorrowUntil, "--clear"}, true, "yes\n", exitUsage, false},
		{"a mark with no terminal is refused", id, []string{"--until", tomorrowUntil}, false, "yes\n", exitNotConfirmed, false},
		{"a mark answered y is refused", id, []string{"--until", tomorrowUntil}, true, "y\n", exitNotConfirmed, false},
		{"an unknown thing is a usage error", "app|nothing", []string{"--until", tomorrowUntil}, true, "yes\n", exitUsage, false},
		{"a mark with yes in a terminal is stored", id, []string{"--until", tomorrowUntil}, true, "yes\n", exitOK, true},
		{"a clear with no terminal is refused", id, []string{"--clear"}, false, "yes\n", exitNotConfirmed, true},
		{"a clear with yes in a terminal ends the mark", id, []string{"--clear"}, true, "yes\n", exitOK, false},
	}
	for _, s := range steps {
		withTerminal(t, s.terminal, s.typed)
		code := runTomorrow(data, s.thing, s.args...)
		if marked := hasTomorrow(t, data, id); code != s.want || marked != s.wantMark {
			t.Errorf("%s: exit code = %d and mark %v, want %d and %v", s.name, code, marked, s.want, s.wantMark)
		}
	}
}

// TestTomorrowWithAppNeedsNoPrompt checks that the app, which has no
// terminal, marks and clears with --app.
func TestTomorrowWithAppNeedsNoPrompt(t *testing.T) {
	data := t.TempDir()
	id := seedSavedScan(t, data)
	withTerminal(t, false, "")
	if code := runTomorrow(data, id, "--until", tomorrowUntil, "--app"); code != exitOK || !hasTomorrow(t, data, id) {
		t.Fatalf("mark: exit code = %d, want %d and a mark", code, exitOK)
	}
	if code := runTomorrow(data, id, "--clear", "--app"); code != exitOK || hasTomorrow(t, data, id) {
		t.Fatalf("clear: exit code = %d, want %d and no mark", code, exitOK)
	}
}

func runSummary(t *testing.T, data string, extra ...string) (summaryJSON, int) {
	t.Helper()
	var stdout bytes.Buffer
	code := dispatch(append([]string{"summary", "--data", data}, extra...), &stdout, &bytes.Buffer{})
	var s summaryJSON
	if code == exitOK {
		if err := json.Unmarshal(stdout.Bytes(), &s); err != nil {
			t.Fatalf("stdout is not the summary JSON: %v", err)
		}
	}
	return s, code
}

// seedFirstRows saves, for each finding of the saved scan, the row that the
// first scan records on channel first. With no row an Urgent finding alerts
// at the next scan (ruling R788) and is no summary item; the first summary
// lists what the first scan saw.
func seedFirstRows(t *testing.T, data string, at time.Time) {
	t.Helper()
	db, err := edb.Open(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	body, ok, err := db.LastOutput()
	if err != nil || !ok {
		t.Fatalf("saved output: %v, found %v", err, ok)
	}
	var out finding.Output
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	var rows []edb.NotifiedRow
	for _, f := range out.Findings {
		// The saved JSON has no facts, so they come from the finding, as the
		// summary command reads them.
		f.Facts = finding.FactsOf(f)
		facts, err := json.Marshal(f.Facts)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, edb.NotifiedRow{Key: f.Key, VulnID: finding.NotifyID(f), Tier: f.Tier, Facts: facts, Date: at, Channel: finding.ChannelFirst})
	}
	if err := db.SaveNotified(rows); err != nil {
		t.Fatal(err)
	}
}

func TestTheSummaryCommandShowsAndRecords(t *testing.T) {
	data := t.TempDir()
	seedSavedScan(t, data)
	seedFirstRows(t, data, time.Date(2026, 11, 5, 8, 0, 0, 0, time.UTC))
	for _, record := range [][]string{nil, nil} {
		s, code := runSummary(t, data, record...)
		if code != exitOK || !s.Due || len(s.New) != 1 || s.Open != 1 {
			t.Fatalf("summary = %+v, code %d; want one new item, due", s, code)
		}
		if s.Banner == nil || s.Banner.Count != 1 {
			t.Fatalf("banner = %+v; want a banner for the one new item", s.Banner)
		}
	}
	if s, code := runSummary(t, data, "--record"); code != exitOK || !s.Due {
		t.Fatalf("record: %+v, code %d", s, code)
	}
	if s, code := runSummary(t, data); code != exitOK || s.Due || len(s.New) != 0 || s.Open != 1 || s.Banner != nil {
		t.Fatalf("after record: %+v, code %d; want not due, 1 open, no banner", s, code)
	}
	var text bytes.Buffer
	if code := dispatch([]string{"summary", "--data", data, "--format", "text"}, &text, &bytes.Buffer{}); code != exitOK || !strings.Contains(text.String(), "1 open") {
		t.Fatalf("text = %q, code %d; want the open line", text.String(), code)
	}
}

func TestTheSummaryCommandWithNoScanFails(t *testing.T) {
	withDB := t.TempDir()
	db, err := edb.Open(filepath.Join(withDB, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	for name, data := range map[string]string{"no database": t.TempDir(), "no saved scan": withDB} {
		t.Run(name, func(t *testing.T) {
			if _, code := runSummary(t, data, "--record"); code != exitFatal {
				t.Fatalf("exit code = %d, want %d", code, exitFatal)
			}
		})
	}
	if _, code := runSummary(t, t.TempDir(), "--format", "xml"); code != exitUsage {
		t.Fatalf("unknown format: exit code = %d, want %d", code, exitUsage)
	}
}

// TestFrozenFlagsAreRefusedForTheDefaultDataFolderAndNoSync checks
// frozenFlagsOK on its own, so that a broken refusal never runs a scan of the
// real Mac. The temporary folder stands in for the default data folder.
func TestFrozenFlagsAreRefusedForTheDefaultDataFolderAndNoSync(t *testing.T) {
	def := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(def, link); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		noSync bool
		dir    string
		want   bool
	}{
		{"the default folder as it is", false, def, false},
		{"the default folder with a trailing slash", false, def + "/", false},
		{"the default folder with a .. part", false, filepath.Join(def, "sub", ".."), false},
		{"a symlink to the default folder", false, link, false},
		{"no sync together", true, t.TempDir(), false},
		{"another folder", false, t.TempDir(), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if got := frozenFlagsOK("scan", tc.noSync, true, tc.dir, def, &stderr); got != tc.want {
				t.Errorf("frozenFlagsOK = %v, want %v (stderr %q)", got, tc.want, stderr.String())
			}
		})
	}
}
