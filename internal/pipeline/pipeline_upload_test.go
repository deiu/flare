package pipeline

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/store"
	"github.com/deiu/flare/internal/upload"
)

// bucket is a path style S3 bucket in memory for the upload tests. It checks
// no signature (internal/upload has its own vectors) and counts every request.
type bucket struct {
	srv *httptest.Server

	mu       sync.Mutex
	objects  map[string][]byte
	meta     map[string]http.Header
	requests []string // "METHOD key" of each request
	// failGets makes that many GET requests answer 500 before any works.
	failGets int
	// failPut makes the PUT of the key answer 500 and store nothing.
	failPut map[string]bool
	// failAllPuts makes every PUT answer 500.
	failAllPuts bool
}

const testBucket = "feed-bucket"

func newBucket(t *testing.T) *bucket {
	t.Helper()
	b := &bucket{objects: map[string][]byte{}, meta: map[string]http.Header{}, failPut: map[string]bool{}}
	b.srv = httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *bucket) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := strings.TrimPrefix(r.URL.Path, "/"+testBucket+"/")
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests = append(b.requests, r.Method+" "+key)
	switch r.Method {
	case http.MethodPut:
		if b.failAllPuts || b.failPut[key] {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		b.objects[key] = body
		b.meta[key] = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	case http.MethodGet, http.MethodHead:
		if r.Method == http.MethodGet && b.failGets > 0 {
			b.failGets--
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		o, ok := b.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		sum := md5.Sum(o)
		w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
		w.Header().Set("X-Amz-Meta-Sha256", b.meta[key].Get("X-Amz-Meta-Sha256"))
		w.Header().Set("Content-Length", strconv.Itoa(len(o)))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			w.Write(o)
		}
	case http.MethodDelete:
		delete(b.objects, key)
		w.WriteHeader(http.StatusNoContent)
	}
}

// count returns how many requests used the method ("" counts all).
func (b *bucket) count(method string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, r := range b.requests {
		if method == "" || strings.HasPrefix(r, method+" ") {
			n++
		}
	}
	return n
}

func (b *bucket) object(key string) ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.objects[key]
	return o, ok
}

// writeCredentials writes a credentials file with fake values and mode 0600.
func writeCredentials(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(p, []byte("access_key_id=AKIDTEST\nsecret_access_key=test-secret-0123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// uploadTo turns the upload of the world on, towards b.
func (w *world) uploadTo(t *testing.T, b *bucket) {
	t.Helper()
	w.cfg.Upload = config.UploadConfig{
		Enabled: true, Bucket: testBucket, Endpoint: b.srv.URL,
		CredentialsFile: writeCredentials(t), DeleteGrace: 25 * time.Hour,
	}
}

func (w *world) runWith(t *testing.T, h hooks, o Options) (Report, error) {
	t.Helper()
	return run(context.Background(), w.cfg, o, h)
}

func (w *world) localManifest(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(w.cfg.OutDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// With the upload off the run builds no client and sends no request to the
// endpoint, whatever the rest of the block says. The count is the rule
// (spec 5.13).
func TestUploadDisabledSendsNoRequest(t *testing.T) {
	w := newWorld(t)
	b := newBucket(t)
	w.uploadTo(t, b)
	w.cfg.Upload.Enabled = false
	w.cfg.Upload.CredentialsFile = filepath.Join(t.TempDir(), "missing") // never read
	rep := w.run(t, Options{})
	if got := b.count(""); got != 0 {
		t.Fatalf("%d requests to the upload endpoint with upload.enabled false", got)
	}
	if rep.Upload != (upload.Stats{}) || rep.UploadErr != nil || rep.UploadDuration != 0 {
		t.Errorf("upload report = %+v, %v, %v; want zero", rep.Upload, rep.UploadErr, rep.UploadDuration)
	}
	if h := w.history(t); len(h) != 1 || h[0].Upload != (store.UploadRun{}) {
		t.Errorf("history = %+v, want one run with no upload fields", h)
	}
}

func TestTheRunUploadsAfterThePublish(t *testing.T) {
	w := newWorld(t)
	b := newBucket(t)
	w.uploadTo(t, b)
	h := testHooks()
	h.now = steppingClock(time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC), time.Second)
	var compactedAfterUpload bool
	h.compact = func(st *store.Store, full bool) (string, error) {
		compactedAfterUpload = b.count("PUT") > 0
		return "", nil
	}
	rep, err := w.runWith(t, h, Options{})
	if err != nil || rep.UploadErr != nil {
		t.Fatalf("run: %v, upload: %v", err, rep.UploadErr)
	}
	got, ok := b.object("manifest.json")
	if !ok || !bytes.Equal(got, w.localManifest(t)) {
		t.Fatalf("the bucket does not hold the local manifest")
	}
	m := w.manifest(t)
	for name, sh := range m.Shards {
		if _, ok := b.object(sh.Snapshot.Path); !ok {
			t.Errorf("shard %s: %s is not in the bucket", name, sh.Snapshot.Path)
		}
	}
	if _, ok := b.object("changes.atom"); !ok {
		t.Error("changes.atom is not in the bucket")
	}
	if rep.Upload.Files == 0 || rep.Upload.Bytes == 0 || rep.UploadDuration <= 0 {
		t.Errorf("report upload = %+v in %v, want files, bytes and a duration", rep.Upload, rep.UploadDuration)
	}
	if !compactedAfterUpload {
		t.Error("the compaction ran before the upload")
	}
	runs := w.history(t)
	if len(runs) != 1 || runs[0].Result != store.ResultPublished {
		t.Fatalf("history = %+v, want one published run", runs)
	}
	if u := runs[0].Upload; u.Files != rep.Upload.Files || u.Bytes != rep.Upload.Bytes || u.Duration != rep.UploadDuration || u.Error != "" {
		t.Errorf("history upload = %+v, want the numbers of the report", u)
	}
}

func TestAFailedUploadIsNotUploaded(t *testing.T) {
	w := newWorld(t)
	b := newBucket(t)
	b.failAllPuts = true
	w.uploadTo(t, b)
	h := testHooks()
	compacted := false
	h.compact = func(st *store.Store, full bool) (string, error) { compacted = true; return "", nil }
	rep, err := w.runWith(t, h, Options{})
	if err != nil {
		t.Fatalf("run: %v, want nil: the local feed is published", err)
	}
	if rep.UploadErr == nil {
		t.Fatal("UploadErr is nil")
	}
	if !compacted {
		t.Error("no compaction after a failed upload")
	}
	if m := w.manifest(t); m.Seq != rep.Seq {
		t.Errorf("local manifest seq %d, want %d", m.Seq, rep.Seq)
	}
	runs := w.history(t)
	if len(runs) != 1 || runs[0].Result != store.ResultNotUploaded || runs[0].Upload.Error == "" {
		t.Fatalf("history = %+v, want one not_uploaded run with an upload error", runs)
	}
}

// A failed changes.atom or NOTICE.md leaves the manifest and every file up,
// so it is no failed upload, as a failed local changelog or notice is no
// failed publish (R385, R420).
func TestAFailedChangelogOrNoticeUploadIsNotAFailedUpload(t *testing.T) {
	for _, file := range []string{"changes.atom", "NOTICE.md"} {
		t.Run(file, func(t *testing.T) {
			w := newWorld(t)
			b := newBucket(t)
			b.failPut[file] = true
			w.uploadTo(t, b)
			rep, err := w.runWith(t, testHooks(), Options{})
			if err != nil || rep.UploadErr != nil {
				t.Fatalf("run: %v, upload: %v; want both nil", err, rep.UploadErr)
			}
			if got, ok := b.object("manifest.json"); !ok || !bytes.Equal(got, w.localManifest(t)) {
				t.Error("the manifest is not in the bucket")
			}
			if runs := w.history(t); len(runs) != 1 || runs[0].Result != store.ResultPublished || runs[0].Upload.Error != "" {
				t.Fatalf("history = %+v, want one published run with no upload error", runs)
			}
		})
	}
}

func TestNoUploadAfterARefusedPublish(t *testing.T) {
	w := newWorld(t)
	b := newBucket(t)
	w.uploadTo(t, b)
	w.setNPMCount(150)
	w.run(t, Options{})
	before := b.count("PUT")
	if before == 0 {
		t.Fatal("the first run uploaded nothing")
	}
	w.setNPMCount(20)
	// The upload step must not even be called; the count is the rule.
	h := testHooks()
	calls := 0
	h.upload = func(ctx context.Context, st *store.Store, c *upload.Client, o upload.Options, now time.Time) (upload.Stats, error) {
		calls++
		return upload.Stats{}, nil
	}
	rep, err := w.runWith(t, h, Options{Full: true})
	if !errors.Is(err, publish.ErrShardDrop) {
		t.Fatalf("err = %v, want ErrShardDrop", err)
	}
	if calls != 0 {
		t.Errorf("the upload step ran %d times after a refused publish", calls)
	}
	if got := b.count("PUT"); got != before {
		t.Errorf("%d PUT requests after a refused publish", got-before)
	}
	if rep.Upload != (upload.Stats{}) || rep.UploadErr != nil {
		t.Errorf("upload report = %+v, %v; want zero", rep.Upload, rep.UploadErr)
	}
	runs := w.history(t)
	if len(runs) != 2 || runs[0].Result != store.ResultRefused || runs[0].Upload != (store.UploadRun{}) {
		t.Fatalf("history = %+v, want a refused run with no upload fields", runs)
	}
}

// withdrawNPM makes OSV withdraw the npm records GHSA-test-from to
// GHSA-test-to, each with a new line on top of the CSV, so an incremental
// run reads them.
func (w *world) withdrawNPM(from, to int, at time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := from; i <= to; i++ {
		id := fmt.Sprintf("GHSA-test-%d", i)
		ts := at.Add(time.Duration(i) * time.Second)
		w.npm[id] = bytes.Replace(npmRecord(id, ts, "1.0.0"), []byte(`{"id":`),
			[]byte(fmt.Sprintf(`{"withdrawn":%q,"id":`, ts.Format(time.RFC3339Nano))), 1)
		w.csv = append([]csvLine{{ts, id}}, w.csv...)
	}
}

// The CI case of 2026-11-24 (R785): OSV withdraws most of a shard. The
// publish prunes the change log before the upload of the same run, and the
// bucket is one seq behind, so the upload must read the withdrawals from
// their own table, or it refuses what the publish let through.
func TestAWithdrawnLossPassesThePublishAndTheUploadOfOneRun(t *testing.T) {
	w := newWorld(t)
	b := newBucket(t)
	w.uploadTo(t, b)
	w.setNPMCount(150)
	w.run(t, Options{})

	w.withdrawNPM(21, 150, t0.Add(24*time.Hour))
	rep, err := w.runWith(t, testHooks(), Options{})
	if err != nil || rep.UploadErr != nil {
		t.Fatalf("run: %v, upload: %v; want both to pass", err, rep.UploadErr)
	}
	if want := []publish.Excused{{Shard: "npm", Was: 150, Now: 20, Withdrawn: 130}}; !slices.Equal(rep.Excused, want) {
		t.Fatalf("excused = %+v, want %+v", rep.Excused, want)
	}
	if got, ok := b.object("manifest.json"); !ok || !bytes.Equal(got, w.localManifest(t)) {
		t.Fatal("the bucket does not hold the local manifest")
	}
	st, err := store.Open(w.cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if left, err := st.WithdrawnBetween(0, rep.Seq); err != nil || len(left) != 0 {
		t.Fatalf("withdrawals after the upload = %v, %v; want them pruned", left, err)
	}
}

// uploadedWorld runs a world n times with its own bucket and returns the
// bucket, so that another world can meet a bucket that is ahead of it.
func uploadedWorld(t *testing.T, n int) *bucket {
	t.Helper()
	w := newWorld(t)
	b := newBucket(t)
	w.uploadTo(t, b)
	for range n {
		w.run(t, Options{})
	}
	return b
}

func TestANewStoreStartsAfterTheBucketSeq(t *testing.T) {
	b := uploadedWorld(t, 3)
	w := newWorld(t)
	w.uploadTo(t, b)
	rep, err := w.runWith(t, testHooks(), Options{})
	if err != nil || rep.UploadErr != nil {
		t.Fatalf("run: %v, upload: %v", err, rep.UploadErr)
	}
	if rep.Seq != 4 {
		t.Fatalf("seq = %d, want 4 (after the bucket at seq 3)", rep.Seq)
	}
	got, _ := b.object("manifest.json")
	if !bytes.Equal(got, w.localManifest(t)) {
		t.Error("the bucket does not hold the manifest of seq 4")
	}
}

func TestAStoreBehindTheBucketIsRefusedBeforeTheSources(t *testing.T) {
	// The store has one run, so its next seq is 2. A bucket at seq 2 is equal
	// and a bucket at seq 3 is ahead; both must refuse.
	for _, tt := range []struct {
		name       string
		bucketRuns int
	}{{"the bucket is at the next seq", 2}, {"the bucket is ahead of the next seq", 3}} {
		t.Run(tt.name, func(t *testing.T) {
			b := uploadedWorld(t, tt.bucketRuns)
			w := newWorld(t)
			w.run(t, Options{}) // seq 1, no upload
			w.uploadTo(t, b)
			hits, puts := w.hits.Load(), b.count("PUT")
			_, err := w.runWith(t, testHooks(), Options{})
			if !errors.Is(err, upload.ErrBucketAhead) {
				t.Fatalf("err = %v, want ErrBucketAhead", err)
			}
			if n := w.hits.Load(); n != hits {
				t.Errorf("%d source requests after the bucket check failed", n-hits)
			}
			if n := b.count("PUT"); n != puts {
				t.Errorf("%d PUT requests, want none", n-puts)
			}
			st, err := store.Open(w.cfg.DBPath)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if last, err := st.LastRunSeq(); err != nil || last != 1 {
				t.Errorf("LastRunSeq = %d, %v; want 1 (the refused run uses no seq)", last, err)
			}
		})
	}
}

// A store that already has runs goes on: Upload reads the bucket again before
// its first PUT.
func TestAnUnreadableBucketDoesNotStopAStoreWithRuns(t *testing.T) {
	w := newWorld(t)
	w.run(t, Options{}) // seq 1, no upload
	b := newBucket(t)
	b.failGets = 1 // the read before the sources fails, the one in Upload works
	w.uploadTo(t, b)
	rep, err := w.runWith(t, testHooks(), Options{})
	if err != nil || rep.UploadErr != nil {
		t.Fatalf("run: %v, upload: %v; want both nil", err, rep.UploadErr)
	}
	if _, ok := b.object("manifest.json"); !ok {
		t.Error("the manifest is not in the bucket")
	}
}

// A new store must know the seq of the bucket. Without it, the first run
// could publish a seq that the bucket holds and be refused for ever after.
func TestAnUnreadableBucketStopsANewStoreBeforeTheSources(t *testing.T) {
	w := newWorld(t)
	b := newBucket(t)
	b.failGets = 1
	w.uploadTo(t, b)
	_, err := w.runWith(t, testHooks(), Options{})
	if !errors.Is(err, ErrBucketUnreadable) {
		t.Fatalf("err = %v, want ErrBucketUnreadable", err)
	}
	if n := w.hits.Load(); n != 0 {
		t.Errorf("%d source requests after the bucket check failed", n)
	}
	if n := b.count("PUT"); n != 0 {
		t.Errorf("%d PUT requests, want none", n)
	}
	st, err := store.Open(w.cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if last, err := st.LastRunSeq(); err != nil || last != 0 {
		t.Errorf("LastRunSeq = %d, %v; want 0 (no seq used)", last, err)
	}
	if _, err := os.Stat(filepath.Join(w.cfg.OutDir, "manifest.json")); err == nil {
		t.Error("a manifest was published")
	}
}

func TestABadCredentialsFileFailsBeforeAnyDownload(t *testing.T) {
	w := newWorld(t)
	b := newBucket(t)
	w.uploadTo(t, b)
	if err := os.Chmod(w.cfg.Upload.CredentialsFile, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := w.runWith(t, testHooks(), Options{})
	if !errors.Is(err, upload.ErrCredentialsMode) {
		t.Fatalf("err = %v, want ErrCredentialsMode", err)
	}
	if n := w.hits.Load(); n != 0 {
		t.Errorf("%d source requests before the credentials check", n)
	}
	if n := b.count(""); n != 0 {
		t.Errorf("%d requests to the bucket, want none", n)
	}
}

// A Mac with no earlier manifest has nothing for the local drop check to
// compare with, so the bucket check refuses what the local one cannot.
func TestAnUploadRefusedForDropsIsRefused(t *testing.T) {
	w1 := newWorld(t)
	w1.setNPMCount(150)
	b := newBucket(t)
	w1.uploadTo(t, b)
	w1.run(t, Options{})
	puts := b.count("PUT")

	w := newWorld(t) // five npm records, a new store, no feed folder
	w.uploadTo(t, b)
	h := testHooks()
	compacted := false
	h.compact = func(st *store.Store, full bool) (string, error) { compacted = true; return "", nil }
	rep, err := w.runWith(t, h, Options{})
	if !errors.Is(err, publish.ErrShardDrop) {
		t.Fatalf("err = %v, want ErrShardDrop", err)
	}
	if want := []publish.Drop{{Shard: "npm", Was: 150, Now: 5}}; !slices.Equal(rep.Drops, want) {
		t.Fatalf("drops = %+v, want %+v", rep.Drops, want)
	}
	if n := b.count("PUT"); n != puts {
		t.Errorf("%d PUT requests after a refused upload", n-puts)
	}
	if !compacted {
		t.Error("no compaction: the local feed is published")
	}
	if runs := w.history(t); len(runs) != 1 || runs[0].Result != store.ResultRefused || runs[0].Upload.Error == "" {
		t.Fatalf("history = %+v, want one refused run with an upload error", runs)
	}
	if got := w.manifest(t); got.Seq != rep.Seq {
		t.Errorf("local manifest seq %d, want %d", got.Seq, rep.Seq)
	}
}

// A failed source must not hide a failed upload: the result is the one the
// owner has to act on.
func TestAFailedUploadComesBeforeAPartialRun(t *testing.T) {
	w := newWorld(t)
	w.setKEVStatus(http.StatusInternalServerError)
	b := newBucket(t)
	b.failAllPuts = true
	w.uploadTo(t, b)
	rep, err := w.runWith(t, testHooks(), Options{})
	if err != nil || rep.UploadErr == nil || len(rep.Errors) == 0 {
		t.Fatalf("run: %v, upload: %v, source errors: %v; want a failed source and a failed upload", err, rep.UploadErr, rep.Errors)
	}
	if runs := w.history(t); len(runs) != 1 || runs[0].Result != store.ResultNotUploaded {
		t.Fatalf("history = %+v, want one not_uploaded run", runs)
	}
}

// A changelog or a notice that the publish could not write is no reason to
// skip the upload: the manifest and the shards are complete (R385, R420).
func TestTheUploadRunsAfterAFailedLocalChangelogOrNotice(t *testing.T) {
	for _, file := range []string{"changes.atom", "NOTICE.md"} {
		t.Run(file, func(t *testing.T) {
			w := newWorld(t)
			b := newBucket(t)
			w.uploadTo(t, b)
			// A folder with a file in it cannot be replaced by the file.
			dir := filepath.Join(w.cfg.OutDir, file)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "x"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			rep, err := w.runWith(t, testHooks(), Options{})
			if err != nil || rep.UploadErr != nil {
				t.Fatalf("run: %v, upload: %v; want both nil", err, rep.UploadErr)
			}
			if got, ok := b.object("manifest.json"); !ok || !bytes.Equal(got, w.localManifest(t)) {
				t.Error("the manifest is not in the bucket")
			}
		})
	}
}

// A stop during the upload is a stopped run: an error, the result stopped,
// and no compaction (exit code 1, not 5).
func TestAStopDuringTheUploadIsAStoppedRun(t *testing.T) {
	w := newWorld(t)
	b := newBucket(t)
	w.uploadTo(t, b)
	ctx, cancel := context.WithCancelCause(context.Background())
	h := testHooks()
	h.upload = func(ctx context.Context, st *store.Store, c *upload.Client, o upload.Options, now time.Time) (upload.Stats, error) {
		cancel(errors.New("stop signal"))
		return upload.Stats{}, context.Cause(ctx)
	}
	compacted := false
	h.compact = func(st *store.Store, full bool) (string, error) { compacted = true; return "", nil }
	_, err := run(ctx, w.cfg, Options{}, h)
	if err == nil || !strings.Contains(err.Error(), "stopped during the upload") {
		t.Fatalf("err = %v, want a stop during the upload", err)
	}
	if compacted {
		t.Error("the compaction ran after a stop")
	}
	if runs := w.history(t); len(runs) != 1 || runs[0].Result != store.ResultStopped {
		t.Fatalf("history = %+v, want one stopped run", runs)
	}
}
