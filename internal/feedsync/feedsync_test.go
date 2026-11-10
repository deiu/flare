package feedsync

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/testfeed"
)

// countingSource records every path that is read.
type countingSource struct {
	Source
	mu    sync.Mutex
	paths []string
}

func (c *countingSource) Get(ctx context.Context, rel string) (io.ReadCloser, error) {
	c.mu.Lock()
	c.paths = append(c.paths, rel)
	c.mu.Unlock()
	return c.Source.Get(ctx, rel)
}

// shardFiles returns the paths read under shards/, which are the downloads
// other than the manifest.
func (c *countingSource) shardFiles() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, p := range c.paths {
		if strings.HasPrefix(p, "shards/") {
			out = append(out, p)
		}
	}
	return out
}

func testKey(t *testing.T) ed25519.PublicKey {
	t.Helper()
	pub, err := feed.LoadPublicKey(testfeed.PubKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func openDB(t *testing.T) *edb.DB {
	t.Helper()
	db, err := edb.Open(filepath.Join(t.TempDir(), "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func folder(t *testing.T, dir string) Source {
	t.Helper()
	src, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// exact is the trust of --pubkey: this one key and no stored accepted key.
func exact(pub ed25519.PublicKey) Trust {
	return Trust{Keys: []ed25519.PublicKey{pub}, Exact: true}
}

// sync runs Sync with the test key and a fresh temp folder.
// testAt is the time that a test sync marks its shards with.
var testAt = time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)

func syncFeed(t *testing.T, db *edb.DB, src Source, need ...string) (Result, error) {
	t.Helper()
	return syncFeedAt(t, db, src, testAt, need...)
}

func syncFeedAt(t *testing.T, db *edb.DB, src Source, at time.Time, need ...string) (Result, error) {
	t.Helper()
	return Sync(context.Background(), db, src, exact(testKey(t)), need, t.TempDir(), at)
}

func mustSyncAt(t *testing.T, db *edb.DB, src Source, at time.Time, need ...string) Result {
	t.Helper()
	res, err := syncFeedAt(t, db, src, at, need...)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func mustSync(t *testing.T, db *edb.DB, src Source, need ...string) Result {
	t.Helper()
	res, err := syncFeed(t, db, src, need...)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// allShards lists every shard of the test feed.
func allShards(m feed.Manifest) []string {
	var out []string
	for s := range m.Shards {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// packages returns every package that a record of the seq1 test feed lists.
func packages(t *testing.T) []edb.PkgKey {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(testfeed.Root(), "seq1", "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no seq1 files: %v", err)
	}
	seen := map[edb.PkgKey]bool{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		for {
			var e feed.Entry
			if err := dec.Decode(&e); err != nil {
				break
			}
			if e.Vuln == nil {
				continue
			}
			for _, a := range e.Vuln.Affected {
				seen[edb.PkgKey{Ecosystem: a.Ecosystem, Name: a.Package}] = true
			}
		}
	}
	var out []edb.PkgKey
	for k := range seen {
		out = append(out, k)
	}
	return out
}

// dump reads what the database holds for every package of the test feed and
// the sequence of each shard.
func dump(t *testing.T, db *edb.DB, shards []string) map[string]any {
	t.Helper()
	out := map[string]any{}
	for _, k := range packages(t) {
		recs, err := db.RecordsFor(k.Ecosystem, k.Name)
		if err != nil {
			t.Fatal(err)
		}
		out[k.Ecosystem+"/"+k.Name] = recs
	}
	for _, s := range shards {
		seq, ok, err := db.ShardSeq(s)
		if err != nil {
			t.Fatal(err)
		}
		out["seq/"+s] = [2]any{seq, ok}
	}
	return out
}

func recordIDs(t *testing.T, db *edb.DB, eco, name string) []string {
	t.Helper()
	recs, err := db.RecordsFor(eco, name)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range recs {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestSyncFirstRun(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	db := openDB(t)
	src := &countingSource{Source: folder(t, out)}

	res := mustSync(t, db, src, "npm", "kev", "epss", "severity", "mapping")

	if got := recordIDs(t, db, "npm", "lodash"); len(got) == 0 {
		t.Error("npm lodash has no record after the sync")
	}
	if got := recordIDs(t, db, "PyPI", "requests"); len(got) != 0 {
		t.Errorf("pypi rows exist although pypi was not needed: %v", got)
	}
	for _, p := range src.shardFiles() {
		if !slices.Contains([]string{"npm", "kev", "epss", "severity", "mapping"}, strings.Split(p, "/")[1]) {
			t.Errorf("downloaded %s, which was not needed", p)
		}
	}
	if want := []string{"epss", "kev", "mapping", "npm", "severity"}; !reflect.DeepEqual(res.Applied, want) {
		t.Errorf("Applied = %v, want %v", res.Applied, want)
	}
	if res.Seq != 1 || len(res.Stale) != 0 || len(res.Missing) != 0 {
		t.Errorf("Result = %+v", res)
	}
	if !res.Changes.All || len(res.Changes.Packages) == 0 {
		t.Errorf("Changes = %+v, want a snapshot with packages", res.Changes)
	}
	hash, seq, err := db.FeedState()
	if err != nil || hash != keyHash(testKey(t)) || seq != 1 {
		t.Errorf("FeedState = %q, %d, %v", hash, seq, err)
	}
}

func TestSyncDeltaEqualsSnapshot(t *testing.T) {
	seq1 := filepath.Join(testfeed.Root(), "seq1")
	seq2 := filepath.Join(testfeed.Root(), "seq2")
	first, out := t.TempDir(), t.TempDir()
	m1 := testfeed.Build(t, first, seq1)
	db := openDB(t)
	mustSync(t, db, folder(t, first), allShards(m1)...)
	if len(recordIDs(t, db, "npm", "minimist")) == 0 {
		t.Fatal("minimist is missing at seq 1")
	}

	m2 := testfeed.Build(t, out, seq1, seq2)
	if len(m2.Shards["npm"].Deltas) == 0 {
		t.Fatal("the seq 2 feed has no npm delta")
	}
	src := &countingSource{Source: folder(t, out)}
	res := mustSync(t, db, src, allShards(m2)...)

	want := []string{m2.Shards["npm"].Deltas[0].Path}
	if got := src.shardFiles(); !reflect.DeepEqual(got, want) {
		t.Errorf("downloads = %v, want only the npm delta %v", got, want)
	}
	if want := []string{"npm"}; !reflect.DeepEqual(res.Applied, want) {
		t.Errorf("Applied = %v, want %v", res.Applied, want)
	}
	if res.Changes.All {
		t.Error("a delta must not report a whole-shard change")
	}
	if got := recordIDs(t, db, "npm", "minimist"); len(got) != 0 {
		t.Errorf("minimist still has %v after the delete", got)
	}

	// A fresh database reads the snapshot (and any delta after it) of seq 2.
	fresh := openDB(t)
	mustSync(t, fresh, folder(t, out), allShards(m2)...)
	if got, want := dump(t, db, allShards(m2)), dump(t, fresh, allShards(m2)); !reflect.DeepEqual(got, want) {
		t.Errorf("incremental sync and fresh sync differ:\n%v\n%v", got, want)
	}
}

func TestSyncBadSignature(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))

	tampered := t.TempDir()
	if err := os.CopyFS(tampered, os.DirFS(out)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tampered, "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Change one character inside the signed body.
	i := bytes.Index(raw, []byte(`"body":"`)) + len(`"body":"`) + 10
	if raw[i] == 'A' {
		raw[i] = 'B'
	} else {
		raw[i] = 'A'
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	otherPub := filepath.Join(t.TempDir(), "other.key.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(t.TempDir(), "other.key"), otherPub); err != nil {
		t.Fatal(err)
	}
	other, err := feed.LoadPublicKey(otherPub)
	if err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		dir string
		pub ed25519.PublicKey
	}{
		"a changed manifest body":          {tampered, testKey(t)},
		"a manifest signed by another key": {out, other},
	} {
		t.Run(name, func(t *testing.T) {
			db := openDB(t)
			src := &countingSource{Source: folder(t, tc.dir)}
			_, err := Sync(context.Background(), db, src, exact(tc.pub), []string{"npm"}, t.TempDir(), testAt)
			if !errors.Is(err, ErrBadSignature) || !errors.Is(err, feed.ErrBadSignature) {
				t.Fatalf("err = %v, want ErrBadSignature", err)
			}
			if files := src.shardFiles(); len(files) != 0 {
				t.Errorf("downloaded %v before the manifest was verified", files)
			}
			if _, ok, _ := db.ShardSeq("npm"); ok {
				t.Error("a shard was applied")
			}
			if hash, seq, _ := db.FeedState(); hash != "" || seq != 0 {
				t.Errorf("FeedState = %q, %d, want it untouched", hash, seq)
			}
		})
	}
}

func TestSyncMissingFile(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	db := openDB(t)

	// Both stale shards hold an older row that the sync must keep.
	for _, shard := range []string{"pypi", "go"} {
		eco := map[string]string{"pypi": "PyPI", "go": "Go"}[shard]
		old := feed.Record{ID: "OLD-" + shard, Kind: feed.KindVuln, Affected: []feed.Affected{{Ecosystem: eco, Package: "old-" + shard}}}
		_, err := db.ApplyShard(shard, true, 0, func(fn func(feed.Entry) error) error {
			return fn(feed.Entry{Op: feed.OpPut, ID: old.ID, Vuln: &old})
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// go loses its file. pypi gets a valid file of another shard, which only
	// the hash in the manifest can tell from the right one.
	if err := os.Remove(filepath.Join(out, m.Shards["go"].Snapshot.Path)); err != nil {
		t.Fatal(err)
	}
	other, err := os.ReadFile(filepath.Join(out, m.Shards["npm"].Snapshot.Path))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, m.Shards["pypi"].Snapshot.Path), other, 0o644); err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	res, err := Sync(context.Background(), db, folder(t, out), exact(testKey(t)), []string{"npm", "pypi", "go", "kev", "epss", "severity"}, tmp, testAt)
	if err != nil {
		t.Fatal(err)
	}

	for _, shard := range []string{"pypi", "go"} {
		if res.Stale[shard] == "" {
			t.Errorf("%s is not in Stale: %v", shard, res.Stale)
		}
		if got := recordIDs(t, db, map[string]string{"pypi": "PyPI", "go": "Go"}[shard], "old-"+shard); len(got) != 1 {
			t.Errorf("the old %s row is gone: %v", shard, got)
		}
		if seq, _, _ := db.ShardSeq(shard); seq != 0 {
			t.Errorf("%s moved to seq %d although it was not applied", shard, seq)
		}
	}
	if want := []string{"epss", "kev", "npm", "severity"}; !reflect.DeepEqual(res.Applied, want) {
		t.Errorf("Applied = %v, want %v", res.Applied, want)
	}
	if got := recordIDs(t, db, "npm", "lodash"); len(got) == 0 {
		t.Error("npm was not applied")
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("%d files are left in the temp folder", len(left))
	}
}

func TestSyncMissingShardIsNotAnError(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	res := mustSync(t, openDB(t), folder(t, out), "npm", "no-such-shard")
	if want := []string{"no-such-shard"}; !reflect.DeepEqual(res.Missing, want) {
		t.Errorf("Missing = %v, want %v", res.Missing, want)
	}
	if want := []string{"npm"}; !reflect.DeepEqual(res.Applied, want) {
		t.Errorf("Applied = %v, want %v", res.Applied, want)
	}
}

func TestSyncKeepsTheStoredFeedWhenTheHostServesAnOlderOne(t *testing.T) {
	seq1 := filepath.Join(testfeed.Root(), "seq1")
	seq2 := filepath.Join(testfeed.Root(), "seq2")
	newer, older := t.TempDir(), t.TempDir()
	testfeed.Build(t, newer, seq1, seq2)
	testfeed.Build(t, older, seq1)
	db := openDB(t)
	mustSync(t, db, folder(t, newer), "npm")

	env, v, url, _, err := db.StoredManifest()
	if err != nil {
		t.Fatal(err)
	}

	src := &countingSource{Source: folder(t, older)}
	if res, err := syncFeed(t, db, src, "npm"); err != nil || !res.NotNewer {
		t.Fatalf("res, err = %+v, %v, want NotNewer and no error", res, err)
	}
	env2, v2, url2, _, err := db.StoredManifest()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(env, env2) || v != v2 || url != url2 {
		t.Error("the older feed replaced the stored manifest")
	}
	if files := src.shardFiles(); len(files) != 0 {
		t.Errorf("downloaded %v from an older feed", files)
	}
	if _, seq, _ := db.FeedState(); seq != 2 {
		t.Errorf("stored seq = %d, want 2", seq)
	}
	if got := recordIDs(t, db, "npm", "minimist"); len(got) != 0 {
		t.Errorf("the older feed changed the data: minimist has %v", got)
	}

	// The reset that --reset runs lets the older feed in.
	if err := db.ResetFeed(); err != nil {
		t.Fatal(err)
	}
	mustSync(t, db, folder(t, older), "npm")
	if _, seq, _ := db.FeedState(); seq != 1 {
		t.Errorf("stored seq after reset = %d, want 1", seq)
	}
	if got := recordIDs(t, db, "npm", "minimist"); len(got) == 0 {
		t.Error("minimist is missing after the reset sync")
	}
}

func TestSyncRefusesAnotherKeyAfterTheFirstSync(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	db := openDB(t)
	mustSync(t, db, folder(t, out), "npm")

	// Sign the same feed again with a new key: valid for that key, but not the
	// key this database trusts.
	dir := t.TempDir()
	privPath, pubPath := filepath.Join(dir, "k"), filepath.Join(dir, "k.pub")
	if err := feed.GenerateKeyFiles(privPath, pubPath); err != nil {
		t.Fatal(err)
	}
	priv, err := feed.LoadPrivateKey(privPath)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := feed.LoadPublicKey(pubPath)
	if err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := feed.VerifyManifest(env, testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	m.Seq++
	resigned, err := feed.SignManifest(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "manifest.json"), resigned, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = Sync(context.Background(), db, folder(t, out), exact(pub), []string{"npm"}, t.TempDir(), testAt)
	if !errors.Is(err, ErrSeqBackward) {
		t.Fatalf("err = %v, want ErrSeqBackward", err)
	}
	if hash, seq, _ := db.FeedState(); hash != keyHash(testKey(t)) || seq != 1 {
		t.Errorf("FeedState = %q, %d, want it untouched", hash, seq)
	}
}

func TestSyncHTTP(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))

	// The first four downloads wait until four are in flight, so the test
	// sees the real peak. If the client allowed fewer than four, the wait
	// would end by its safety timeout and the peak assertion would fail.
	var inflight, peak atomic.Int32
	fourIn := make(chan struct{})
	var once sync.Once
	files := http.FileServer(http.Dir(out))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/shards/") {
			n := inflight.Add(1)
			defer inflight.Add(-1)
			for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			if n == 4 {
				once.Do(func() { close(fourIn) })
			}
			select {
			case <-fourIn:
			case <-time.After(5 * time.Second):
			}
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()

	httpDB, folderDB := openDB(t), openDB(t)
	src, err := Open(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mustSync(t, httpDB, src, allShards(m)...)
	mustSync(t, folderDB, folder(t, out), allShards(m)...)

	if got := peak.Load(); got != 4 {
		t.Errorf("peak concurrent downloads = %d, want 4", got)
	}
	if got, want := dump(t, httpDB, allShards(m)), dump(t, folderDB, allShards(m)); !reflect.DeepEqual(got, want) {
		t.Errorf("http sync and folder sync differ:\n%v\n%v", got, want)
	}
}

func TestSyncDeletesTempFiles(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	tmp := filepath.Join(t.TempDir(), "tmp") // Sync creates it
	if _, err := Sync(context.Background(), openDB(t), folder(t, out), exact(testKey(t)), allShards(m), tmp, testAt); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("%d entries are left in the temp folder", len(left))
	}
}

// cancelOnShardFile cancels the run when the first shard file is read.
type cancelOnShardFile struct {
	Source
	cancel context.CancelFunc
}

func (c cancelOnShardFile) Get(ctx context.Context, rel string) (io.ReadCloser, error) {
	if strings.HasPrefix(rel, "shards/") {
		c.cancel()
	}
	return c.Source.Get(ctx, rel)
}

func TestSyncStopsWhenCancelled(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tmp := t.TempDir()
	db := openDB(t)
	src := cancelOnShardFile{Source: folder(t, out), cancel: cancel}
	_, err := Sync(ctx, db, src, exact(testKey(t)), allShards(m), tmp, testAt)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("%d entries are left in the temp folder", len(left))
	}
}

func TestNeededShards(t *testing.T) {
	always := []string{"apps", "eol", "epss", "flare-apple-os", "flare-macapp", "flare-runtime", "homebrew", "kev", "mapping", "severity"}
	for name, tc := range map[string]struct {
		in   []string
		want []string
	}{
		"no inventory":                                {nil, always},
		"ecosystem names map to shards":               {[]string{"PyPI", "Debian:12", "npm"}, slices.Concat(always, []string{"debian-12", "epss-debian", "npm", "pypi", "severity-debian"})},
		"duplicates and shards that are always there": {[]string{"npm", "npm", "Homebrew"}, slices.Concat(always, []string{"npm"})},
		// A distro ecosystem also needs the signal shards of its distro
		// (R525); any other ecosystem needs no distro signal shard.
		"a Debian release adds the Debian signal shards":  {[]string{"Debian:12"}, slices.Concat(always, []string{"debian-12", "epss-debian", "severity-debian"})},
		"an Alpine release adds the Alpine signal shards": {[]string{"Alpine:v3.20"}, slices.Concat(always, []string{"alpine-v3.20", "epss-alpine", "severity-alpine"})},
		"npm adds no distro signal shard":                 {[]string{"npm"}, slices.Concat(always, []string{"npm"})},
	} {
		t.Run(name, func(t *testing.T) {
			got := NeededShards(tc.in)
			want := slices.Clone(tc.want)
			slices.Sort(want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("NeededShards(%v) = %v, want %v", tc.in, got, want)
			}
		})
	}
}

func TestOpenFeedLocations(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	for name, loc := range map[string]string{"folder path": out, "file URL": "file://" + out} {
		t.Run(name, func(t *testing.T) {
			src, err := Open(loc)
			if err != nil {
				t.Fatal(err)
			}
			rc, err := src.Get(context.Background(), "manifest.json")
			if err != nil {
				t.Fatal(err)
			}
			rc.Close()
		})
	}
}

func TestSourceRefusesPathOutsideTheFeed(t *testing.T) {
	var hit atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit.Add(1)
	}))
	defer srv.Close()
	httpSrc, err := Open(srv.URL + "/feed")
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]Source{"folder": folder(t, t.TempDir()), "http": httpSrc}
	paths := []string{"../manifest.json", "/etc/passwd", "shards/../../x", "",
		"shards/%2e%2e/x", "shards/100%/x", `shards\..\x`, "shards/x?y", "shards/x#y", "shards/x\ny"}
	for name, src := range sources {
		for _, p := range paths {
			t.Run(name+" "+p, func(t *testing.T) {
				if rc, err := src.Get(context.Background(), p); err == nil {
					rc.Close()
					t.Errorf("Get(%q) succeeded", p)
				}
			})
		}
	}
	if n := hit.Load(); n != 0 {
		t.Errorf("%d requests reached the host for a refused path", n)
	}
}

func TestOpenRefusesFileURLWithAnotherHost(t *testing.T) {
	if _, err := Open("file://example.com/feed"); err == nil {
		t.Error("a file URL with a remote host was accepted")
	}
	if _, err := Open("file://localhost/feed"); err != nil {
		t.Errorf("file://localhost was refused: %v", err)
	}
}

func TestHTTPSourceRefusesRedirectToAnotherHost(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer srv.Close()
	src, err := Open(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if rc, err := src.Get(context.Background(), "shards/npm/snapshot-1.jsonl.zst"); err == nil {
		rc.Close()
		t.Error("a redirect to another host was followed")
	}
	if n := elsewhere.Load(); n != 0 {
		t.Errorf("%d requests reached the other host", n)
	}
}

func TestHTTPSourceFollowsRedirectOnTheSameHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.json" {
			http.Redirect(w, r, "/moved.json", http.StatusFound)
			return
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	src, err := Open(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	rc, err := src.Get(context.Background(), "manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()
}

func TestHTTPSourceStopsAStalledBody(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush() // headers, then nothing
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	src := &httpSource{base: base, client: newHTTPClient(), idle: 10 * time.Millisecond}
	rc, err := src.Get(context.Background(), "manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if _, err := io.ReadAll(rc); !errors.Is(err, errIdle) {
		t.Errorf("err = %v, want errIdle", err)
	}
}

func TestSyncMarksNeededShardsSoAnUnusedOneCanBePrunedLater(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	db := openDB(t)
	start := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	mustSyncAt(t, db, folder(t, out), start, "npm", "pypi", "kev", "epss", "severity", "mapping")
	// A later scan needs npm only, 31 days on.
	later := start.Add(31 * 24 * time.Hour)
	mustSyncAt(t, db, folder(t, out), later, "npm", "kev", "epss", "severity", "mapping")

	gone, err := db.PruneShards([]string{"npm"}, later, 30*24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gone, []string{"pypi"}) {
		t.Errorf("pruned %v, want [pypi]: npm was needed today, pypi 31 days ago", gone)
	}
}

func TestPrunedShardIsSyncedAgainWhenAnImageNeedsIt(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	db := openDB(t)
	start := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	mustSyncAt(t, db, folder(t, out), start, "pypi", "kev", "epss", "severity", "mapping")
	want := recordIDs(t, db, "PyPI", "requests")
	if len(want) == 0 {
		t.Fatal("the test feed has no PyPI requests record")
	}
	if gone, err := db.PruneShards(nil, start.Add(40*24*time.Hour), 30*24*time.Hour, true); err != nil || !slices.Contains(gone, "pypi") {
		t.Fatalf("PruneShards = %v, %v", gone, err)
	}
	if got := recordIDs(t, db, "PyPI", "requests"); len(got) != 0 {
		t.Fatalf("records stay after the prune: %v", got)
	}

	res := mustSync(t, db, folder(t, out), "pypi", "kev", "epss", "severity", "mapping")

	if !slices.Contains(res.Applied, "pypi") {
		t.Errorf("Applied = %v, want the snapshot of pypi again", res.Applied)
	}
	if got := recordIDs(t, db, "PyPI", "requests"); !reflect.DeepEqual(got, want) {
		t.Errorf("records after the second sync = %v, want %v", got, want)
	}
}

// manifestHost serves a test feed folder over HTTP and records the condition
// headers of every manifest request and the status it answered.
type manifestHost struct {
	srv *httptest.Server

	mu       sync.Mutex
	etag     string // sent as the ETag of the manifest, and honoured by If-None-Match
	override []byte // when set, served as the manifest body with status 200
	reqs     []manifestReq
}

type manifestReq struct {
	ifNoneMatch, ifModifiedSince string
	status                       int
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func newManifestHost(t *testing.T, dir string) *manifestHost {
	t.Helper()
	h := &manifestHost{}
	files := http.FileServer(http.Dir(dir))
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/manifest.json" {
			files.ServeHTTP(w, r)
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		req := manifestReq{ifNoneMatch: r.Header.Get("If-None-Match"), ifModifiedSince: r.Header.Get("If-Modified-Since")}
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		switch {
		case h.override != nil:
			if h.etag != "" {
				w.Header().Set("ETag", h.etag)
			}
			w.Write(h.override)
		case h.etag != "":
			w.Header().Set("ETag", h.etag)
			if req.ifNoneMatch == h.etag {
				sw.WriteHeader(http.StatusNotModified)
			} else {
				files.ServeHTTP(sw, r)
			}
		default:
			files.ServeHTTP(sw, r)
		}
		req.status = sw.status
		h.reqs = append(h.reqs, req)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *manifestHost) requests() []manifestReq {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.reqs)
}

func openHTTP(t *testing.T, url string) Source {
	t.Helper()
	src, err := Open(url)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestTheManifestRequestIsConditional(t *testing.T) {
	for name, tc := range map[string]struct {
		etag             string
		anotherURL       bool
		slash            bool
		wantNoneMatch    string
		wantModifiedSeen bool
		wantStatus       int
	}{
		"an ETag gives If-None-Match alone":           {etag: `"abc"`, wantNoneMatch: `"abc"`, wantStatus: 304},
		"a weak ETag goes back as it came":            {etag: `W/"abc"`, wantNoneMatch: `W/"abc"`, wantStatus: 304},
		"Last-Modified alone gives If-Modified-Since": {wantModifiedSeen: true, wantStatus: 304},
		"the validators of another URL are not sent":  {etag: `"abc"`, anotherURL: true, wantStatus: 200},
		"a trailing slash is another location":        {etag: `"abc"`, slash: true, wantStatus: 200},
	} {
		t.Run(name, func(t *testing.T) {
			out := t.TempDir()
			m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
			host := newManifestHost(t, out)
			host.etag = tc.etag
			db := openDB(t)
			mustSync(t, db, openHTTP(t, host.srv.URL), allShards(m)...)

			second := host.srv.URL
			if tc.anotherURL {
				// A second server, on another port, is another location.
				other := newManifestHost(t, out)
				other.etag = tc.etag
				host, second = other, other.srv.URL
			}
			if tc.slash {
				second += "/"
			}
			mustSync(t, db, openHTTP(t, second), allShards(m)...)

			reqs := host.requests()
			got := reqs[len(reqs)-1]
			if tc.anotherURL && len(reqs) != 1 {
				t.Fatalf("the other host saw %d requests, want 1", len(reqs))
			}
			if got.ifNoneMatch != tc.wantNoneMatch {
				t.Errorf("If-None-Match = %q, want %q", got.ifNoneMatch, tc.wantNoneMatch)
			}
			if (got.ifModifiedSince != "") != tc.wantModifiedSeen {
				t.Errorf("If-Modified-Since = %q, want it set: %v", got.ifModifiedSince, tc.wantModifiedSeen)
			}
			if got.status != tc.wantStatus {
				t.Errorf("status = %d, want %d", got.status, tc.wantStatus)
			}
		})
	}
}

func TestA304StillAppliesANewlyNeededShard(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	host := newManifestHost(t, out)
	host.etag = `"v1"`
	db := openDB(t)
	src := openHTTP(t, host.srv.URL)
	mustSyncAt(t, db, src, testAt, "npm", "pypi", "kev", "epss", "severity", "mapping")
	if _, ok, _ := db.ShardSeq("go"); ok {
		t.Fatal("go is applied before a scan needs it")
	}

	later := testAt.Add(31 * 24 * time.Hour)
	res := mustSyncAt(t, db, src, later, "npm", "go", "kev", "epss", "severity", "mapping")

	if reqs := host.requests(); reqs[len(reqs)-1].status != 304 {
		t.Fatalf("the second manifest request answered %d, want 304", reqs[len(reqs)-1].status)
	}
	if !slices.Contains(res.Applied, "go") {
		t.Errorf("Applied = %v, want go: a 304 must not skip a newly needed shard", res.Applied)
	}
	// The marks moved on the 304: npm and go are needed today, pypi 31 days ago.
	gone, err := db.PruneShards([]string{"npm", "go"}, later, 30*24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gone, []string{"pypi"}) {
		t.Errorf("pruned %v, want [pypi]: a 304 must still mark the needed shards", gone)
	}
	if got, ok, _ := db.FeedChecked(); !ok || !got.Equal(later) {
		t.Errorf("feed_checked = %v, want %v after a 304", got, later)
	}
}

func TestA304RetriesAStaleShardFromTheStoredManifest(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	host := newManifestHost(t, out)
	host.etag = `"v1"`
	db := openDB(t)
	src := openHTTP(t, host.srv.URL)

	path := filepath.Join(out, m.Shards["npm"].Snapshot.Path)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if res := mustSync(t, db, src, "npm", "kev", "epss", "severity"); res.Stale["npm"] == "" {
		t.Fatalf("Stale = %v, want npm", res.Stale)
	}
	if err := os.WriteFile(path, good, 0o644); err != nil {
		t.Fatal(err)
	}

	res := mustSync(t, db, src, "npm", "kev", "epss", "severity")

	if reqs := host.requests(); reqs[len(reqs)-1].status != 304 {
		t.Fatalf("the second manifest request answered %d, want 304", reqs[len(reqs)-1].status)
	}
	if !slices.Contains(res.Applied, "npm") || len(res.Stale) != 0 {
		t.Errorf("Applied = %v, Stale = %v, want npm applied after a 304", res.Applied, res.Stale)
	}
}

func TestA200WithABadSignatureKeepsTheStoredManifest(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	host := newManifestHost(t, out)
	host.etag = `"v1"`
	db := openDB(t)
	src := openHTTP(t, host.srv.URL)
	mustSync(t, db, src, allShards(m)...)
	env, v, url, ok, err := db.StoredManifest()
	if err != nil || !ok {
		t.Fatalf("StoredManifest = %v, %v", ok, err)
	}

	raw, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(raw, []byte(`"body":"`)) + len(`"body":"`) + 10
	raw[i] ^= 1 // still a base64 letter, but another one
	host.mu.Lock()
	host.override, host.etag = raw, `"v2"`
	host.mu.Unlock()

	if _, err := syncFeed(t, db, src, allShards(m)...); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("err = %v, want ErrBadSignature", err)
	}

	env2, v2, url2, ok, err := db.StoredManifest()
	if err != nil || !ok {
		t.Fatalf("StoredManifest = %v, %v", ok, err)
	}
	if !bytes.Equal(env, env2) || v != v2 || url != url2 {
		t.Errorf("the stored manifest changed: validators %v -> %v", v, v2)
	}
}

func TestA304WhoseStoredManifestNoLongerVerifiesAsksAgainWithNoCondition(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	host := newManifestHost(t, out)
	host.etag = `"v1"`
	db := openDB(t)
	src := openHTTP(t, host.srv.URL)
	mustSync(t, db, src, allShards(m)...)

	// The trust of the second sync does not hold the key that signed.
	otherPub := filepath.Join(t.TempDir(), "other.key.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(t.TempDir(), "other.key"), otherPub); err != nil {
		t.Fatal(err)
	}
	other, err := feed.LoadPublicKey(otherPub)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Sync(context.Background(), db, src, exact(other), allShards(m), t.TempDir(), testAt)
	if !errors.Is(err, ErrBadSignature) {
		t.Fatalf("err = %v, want ErrBadSignature", err)
	}
	reqs := host.requests()
	if len(reqs) != 3 || reqs[1].status != 304 || reqs[2].ifNoneMatch != "" {
		t.Errorf("requests = %+v, want a 304 and then a request with no condition", reqs)
	}
}

// notModifiedSource answers every manifest request with a 304.
type notModifiedSource struct{ Source }

func (notModifiedSource) GetManifest(context.Context, edb.Validators) ([]byte, edb.Validators, bool, error) {
	return nil, edb.Validators{}, true, nil
}

func (notModifiedSource) Location() string { return "https://feed.example.org/f" }

func TestA304WithNoStoredManifestIsAnErrorThatNamesTheHost(t *testing.T) {
	_, err := Sync(context.Background(), openDB(t), notModifiedSource{}, exact(testKey(t)), []string{"npm"}, t.TempDir(), testAt)
	if !errors.Is(err, ErrNotModifiedWithoutManifest) || !strings.Contains(err.Error(), "feed.example.org") {
		t.Fatalf("err = %v, want ErrNotModifiedWithoutManifest that names the host", err)
	}
}

// alwaysNotModified answers every manifest request with a 304 and counts them.
// A call cap makes a loop fail the test instead of hanging it.
type alwaysNotModified struct {
	Source
	url   string
	calls int
}

func (a *alwaysNotModified) GetManifest(context.Context, edb.Validators) ([]byte, edb.Validators, bool, error) {
	a.calls++
	if a.calls > 5 {
		return nil, edb.Validators{}, false, errors.New("test: too many manifest requests")
	}
	return nil, edb.Validators{}, true, nil
}

func (a *alwaysNotModified) Location() string { return a.url }

func TestA304ToARequestWithNoConditionIsRefusedAfterOneRetry(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	db := openDB(t)
	src := &alwaysNotModified{Source: folder(t, out), url: "https://feed.example.org/f"}
	env, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetStoredManifest(env, edb.Validators{ETag: `"v1"`}, src.url); err != nil {
		t.Fatal(err)
	}
	// The trust does not hold the key that signed the stored manifest.
	otherPub := filepath.Join(t.TempDir(), "other.key.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(t.TempDir(), "other.key"), otherPub); err != nil {
		t.Fatal(err)
	}
	other, err := feed.LoadPublicKey(otherPub)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Sync(context.Background(), db, src, exact(other), allShards(m), t.TempDir(), testAt)

	if !errors.Is(err, ErrNotModifiedWithoutManifest) {
		t.Fatalf("err = %v, want ErrNotModifiedWithoutManifest", err)
	}
	if src.calls != 2 {
		t.Errorf("manifest requests = %d, want 2: the request, then one with no condition", src.calls)
	}
}

// TestFlarePipelineServeAnswers304 uses the handler of `flare-pipeline serve`,
// http.FileServer, which sends Last-Modified and no ETag.
func TestFlarePipelineServeAnswers304(t *testing.T) {
	out := t.TempDir()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	host := newManifestHost(t, out) // no ETag: the FileServer answers alone
	db := openDB(t)
	src := openHTTP(t, host.srv.URL)

	mustSync(t, db, src, allShards(m)...)
	res := mustSync(t, db, src, allShards(m)...)

	reqs := host.requests()
	if len(reqs) != 2 || reqs[0].status != 200 || reqs[1].status != 304 {
		t.Fatalf("manifest requests = %+v, want 200 then 304", reqs)
	}
	if res.Seq != m.Seq || len(res.Applied) != 0 {
		t.Errorf("Seq = %d, Applied = %v, want the stored manifest planned and nothing to apply", res.Seq, res.Applied)
	}
}

// TestAnUpgradedDatabaseSyncsTheThreeShardsWithoutAReset builds the state of
// a schema 5 database with SQL, because no code since schema 6 can sync a
// signals shard. The stored key hash and seq must still name the same feed,
// so the owner needs no sync --reset and keeps the marks that live in the file.
func TestAnUpgradedDatabaseSyncsTheThreeShardsWithoutAReset(t *testing.T) {
	out := t.TempDir()
	testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	path := filepath.Join(t.TempDir(), "engine.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE feed_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID`,
		`CREATE TABLE shard_state (shard TEXT PRIMARY KEY, seq INTEGER NOT NULL, last_needed TEXT) WITHOUT ROWID`,
		`CREATE TABLE signals (cve TEXT PRIMARY KEY, json TEXT NOT NULL) WITHOUT ROWID`,
		`INSERT INTO feed_meta VALUES ('pubkey_hash','` + keyHash(testKey(t)) + `'), ('seq','1')`,
		`INSERT INTO shard_state (shard, seq) VALUES ('signals', 1)`,
		`INSERT INTO signals VALUES ('CVE-2023-4863','{"cve":"CVE-2023-4863"}')`,
		`PRAGMA user_version = 5`,
	} {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
	raw.Close()
	db, err := edb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	res, err := syncFeed(t, db, folder(t, out), "kev", "epss", "severity")
	if err != nil {
		t.Fatalf("Sync: %v (a reset would be needed)", err)
	}

	if want := []string{"epss", "kev", "severity"}; !reflect.DeepEqual(res.Applied, want) {
		t.Errorf("Applied = %v, want %v", res.Applied, want)
	}
	got, err := db.Signals([]string{"CVE-2023-4863"})
	if err != nil {
		t.Fatal(err)
	}
	s := got["CVE-2023-4863"]
	if s.KEV == nil || s.EPSS != 0.94 || s.Severity.Level != feed.SeverityHigh {
		t.Errorf("the joined signal = %+v, want kev, epss and severity from the three shards", s)
	}
	if _, ok, _ := db.ShardSeq("signals"); ok {
		t.Error("the signals shard state survived the upgrade")
	}
}

func TestAnOlderManifestOfTheSameFeedIsNotNewer(t *testing.T) {
	owner, ownerPriv := keyPair(t)
	next, _ := keyPair(t)
	other, otherPriv := keyPair(t)
	later := testAt.Add(31 * 24 * time.Hour)
	const storedSeq = 5

	for name, tc := range map[string]struct {
		signWith ed25519.PrivateKey // nil means the key of the feed
		trust    *Trust             // nil means the key of the feed
		noTime   bool               // the sync gives no time, as a standalone sync does
		edit     func(*feed.Manifest)
		wantErr  error
	}{
		"a lower seq with the key of the feed":                        {},
		"a lower seq with another key is refused":                     {signWith: otherPriv, trust: &Trust{Keys: []ed25519.PublicKey{other}}, wantErr: ErrSeqBackward},
		"an older manifest that names a move stores no move":          {edit: func(m *feed.Manifest) { m.MovedTo = "https://elsewhere.example/feed" }},
		"an older manifest that announces a key stores no key":        {edit: announce(next)},
		"a sync with no time marks no shard and stores no check time": {noTime: true},
		"an older manifest does not move the generated time or the expiry": {
			edit: func(m *feed.Manifest) {
				m.Generated = m.Generated.Add(-48 * time.Hour)
				m.Expires = m.Expires.Add(-48 * time.Hour)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := openDB(t)
			stored := publishAs(t, ownerPriv, storedSeq, func(m *feed.Manifest) {
				m.Generated = testAt
				m.Expires = testAt.Add(72 * time.Hour)
			})
			// npm and pypi are applied and marked at testAt.
			if _, err := Sync(context.Background(), db, folder(t, stored), trustOf(owner), []string{"npm", "pypi"}, t.TempDir(), testAt); err != nil {
				t.Fatal(err)
			}
			env, v, url, _, err := db.StoredManifest()
			if err != nil {
				t.Fatal(err)
			}
			gen, _, _ := db.FeedGenerated()
			exp, _, _ := db.FeedExpires()

			priv := tc.signWith
			if priv == nil {
				priv = ownerPriv
			}
			older := publishAs(t, priv, storedSeq-2, tc.edit)
			src := &countingSource{Source: folder(t, older)}
			tr := trustOf(owner)
			if tc.trust != nil {
				tr = *tc.trust
			}
			at, wantChecked, wantPruned := later, later, []string{"pypi"}
			if tc.noTime {
				// Nothing is marked, so both shards are as old as the first sync.
				at, wantChecked, wantPruned = time.Time{}, testAt, []string{"npm", "pypi"}
			}
			res, err := Sync(context.Background(), db, src, tr, []string{"npm"}, t.TempDir(), at)

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if !res.NotNewer || res.Seq != storedSeq || len(res.Applied) != 0 || res.Moved {
				t.Errorf("Result = %+v, want NotNewer at the stored seq and nothing applied", res)
			}
			if want := "The feed host served an older feed (seq 3); Flare kept the data of seq 5."; !slices.Equal(res.Notes, []string{want}) {
				t.Errorf("Notes = %q, want %q", res.Notes, want)
			}
			if files := src.shardFiles(); len(files) != 0 {
				t.Errorf("downloaded %v from an older feed", files)
			}
			env2, v2, url2, _, err := db.StoredManifest()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(env, env2) || v != v2 || url != url2 {
				t.Error("the older manifest replaced the stored envelope, validators or address")
			}
			if _, seq, _ := db.FeedState(); seq != storedSeq {
				t.Errorf("stored seq = %d, want %d", seq, storedSeq)
			}
			if g, _, _ := db.FeedGenerated(); !g.Equal(gen) {
				t.Errorf("generated = %v, want %v", g, gen)
			}
			if e, _, _ := db.FeedExpires(); !e.Equal(exp) {
				t.Errorf("expires = %v, want %v", e, exp)
			}
			if u, ok, _ := db.MovedURL(); ok {
				t.Errorf("stored move %q from an older manifest", u)
			}
			if _, _, ok, _ := db.AcceptedKey(); ok {
				t.Error("stored a next_key from an older manifest")
			}
			// The host did answer with a signed manifest of this feed, so the
			// check time and the shard marks move: npm is kept, pypi is old.
			if got, ok, _ := db.FeedChecked(); !ok || !got.Equal(wantChecked) {
				t.Errorf("feed_checked = %v, want %v", got, wantChecked)
			}
			gone, err := db.PruneShards(nil, later, 30*24*time.Hour, true)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gone, wantPruned) {
				t.Errorf("pruned %v, want %v", gone, wantPruned)
			}
		})
	}
}

func TestANotNewerSyncMakesANeededShardThatTheDatabaseLacksStale(t *testing.T) {
	owner, ownerPriv := keyPair(t)
	db := openDB(t)
	if _, err := Sync(context.Background(), db, folder(t, publishAs(t, ownerPriv, 5, nil)), trustOf(owner), []string{"npm"}, t.TempDir(), testAt); err != nil {
		t.Fatal(err)
	}
	// pypi is needed for the first time, and the host serves seq 4.
	res, err := Sync(context.Background(), db, folder(t, publishAs(t, ownerPriv, 4, nil)), trustOf(owner), []string{"npm", "pypi"}, t.TempDir(), testAt)
	if err != nil || !res.NotNewer {
		t.Fatalf("res, err = %+v, %v, want NotNewer", res, err)
	}
	if want := map[string]string{"pypi": staleOlderFeed}; !reflect.DeepEqual(res.Stale, want) {
		t.Errorf("Stale = %v, want %v: only the shard that the database lacks", res.Stale, want)
	}
	if len(res.Missing) != 0 {
		t.Errorf("Missing = %v, want none: the feed lists pypi, so it is not an ecosystem that the feed lacks", res.Missing)
	}
}

func TestAnOlderManifestAfterANotModifiedAnswerIsStillNotNewer(t *testing.T) {
	owner, ownerPriv := keyPair(t)
	dir := t.TempDir()
	feedAt(t, dir, ownerPriv, 5, nil)
	host := newManifestHost(t, dir)
	host.etag = `"v5"`
	db := openDB(t)
	do := func() Result {
		t.Helper()
		res, err := Sync(context.Background(), db, openHTTP(t, host.srv.URL), trustOf(owner), []string{"npm"}, t.TempDir(), testAt)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	do()
	if res := do(); res.NotNewer || res.Seq != 5 {
		t.Fatalf("a 304 gave %+v, want the stored feed, not NotNewer", res)
	}
	if reqs := host.requests(); reqs[len(reqs)-1].status != 304 {
		t.Fatalf("second request answered %d, want 304", reqs[len(reqs)-1].status)
	}
	// A cache now serves seq 4 with another ETag.
	env, err := os.ReadFile(filepath.Join(publishAs(t, ownerPriv, 4, nil), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	host.override, host.etag = env, `"v4"`
	if res := do(); !res.NotNewer || res.Seq != 5 {
		t.Fatalf("an older manifest gave %+v, want NotNewer at seq 5", res)
	}
	if _, v, _, _, _ := db.StoredManifest(); v.ETag != `"v5"` {
		t.Errorf("stored ETag = %q, want the one of seq 5", v.ETag)
	}
}

// TestSyncStoresTheFilterSetOfTheManifest checks ruling R521: each applied
// sync stores the signed filter set, so that the next scan compares the
// stamp of its things with the feed that made them. A manifest with none
// deletes the stored one, and a "not newer" manifest is no plan for the
// data, so its filter set is not stored.
func TestSyncStoresTheFilterSetOfTheManifest(t *testing.T) {
	owner, ownerPriv := keyPair(t)
	db := openDB(t)
	stamp := func(f string) func(*feed.Manifest) { return func(m *feed.Manifest) { m.Filters = f } }
	steps := []struct {
		name     string
		seq      int64
		edit     func(*feed.Manifest)
		notNewer bool
		want     string
	}{
		{"seq 1 with the set stores it", 1, stamp("1"), false, "1"},
		{"seq 2 with none deletes it", 2, nil, false, ""},
		{"seq 3 with the set stores it again", 3, stamp("1"), false, "1"},
		{"an older seq 2 with another set keeps it", 2, stamp("2"), true, "1"},
	}
	for _, s := range steps {
		res, err := Sync(context.Background(), db, folder(t, publishAs(t, ownerPriv, s.seq, s.edit)), trustOf(owner), []string{"npm"}, t.TempDir(), testAt)
		if err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if res.NotNewer != s.notNewer {
			t.Fatalf("%s: NotNewer = %v, want %v", s.name, res.NotNewer, s.notNewer)
		}
		got, err := db.FeedFilters()
		if err != nil {
			t.Fatal(err)
		}
		if got != s.want {
			t.Errorf("%s: FeedFilters = %q, want %q", s.name, got, s.want)
		}
	}
}
