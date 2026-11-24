package upload

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/store"
)

var (
	tBase = time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	grace = 48 * time.Hour
)

// feedEnv is a store and a feed folder made by the real publish code, with a
// signing key made in the test from a fixed seed.
type feedEnv struct {
	t   *testing.T
	st  *store.Store
	out string
	key ed25519.PrivateKey
	pub ed25519.PublicKey
	// parallel is Options.parallel; the tests that need a fixed order of
	// requests set it to 1.
	parallel int
}

func newFeedEnv(t *testing.T, seedText string) *feedEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	seed := sha256.Sum256([]byte(seedText))
	key := ed25519.NewKeyFromSeed(seed[:])
	return &feedEnv{t: t, st: st, out: filepath.Join(dir, "out"), key: key, pub: key.Public().(ed25519.PublicKey)}
}

// publish runs one publish. Each shard gets n records with long summaries, so
// that a later change makes a small delta and not a new snapshot.
func (e *feedEnv) publish(shards map[string]int) feed.Manifest {
	e.t.Helper()
	seq, err := e.st.BeginRun()
	if err != nil {
		e.t.Fatal(err)
	}
	for shard, n := range shards {
		for i := range n {
			id := fmt.Sprintf("%s-%d-%d", shard, seq, i)
			summary := id
			if seq == 1 {
				summary = strings.Repeat(id+" ", 60)
			}
			ent := feed.Entry{Op: feed.OpPut, ID: id, Vuln: &feed.Record{ID: id, Modified: tBase, Kind: feed.KindVuln,
				Summary: summary, Severity: feed.Severity{Level: feed.SeverityUnknown}}}
			if _, err := e.st.Put("osv", shard, ent, seq); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	m, err := publish.Publish(e.st, e.out, seq, e.key, 168*time.Hour, tBase.Add(time.Duration(seq)*time.Hour), false, publish.Fields{})
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

func (e *feedEnv) opts() Options {
	return Options{OutDir: e.out, Pub: e.pub, Grace: grace, parallel: e.parallel}
}

func (e *feedEnv) manifestBytes() []byte {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

func (e *feedEnv) upload(f *fakeS3, now time.Time) (Stats, error) {
	return Upload(context.Background(), e.st, newTestClient(f), e.opts(), now)
}

func (e *feedEnv) mustUpload(f *fakeS3, now time.Time) Stats {
	e.t.Helper()
	s, err := e.upload(f, now)
	if err != nil {
		e.t.Fatalf("upload: %v", err)
	}
	return s
}

// firstFile returns the first snapshot or delta path of the local manifest.
func firstFile(t *testing.T, m feed.Manifest) feed.FileRef {
	t.Helper()
	files := listedFiles(m)
	if len(files) == 0 {
		t.Fatal("the test feed lists no file")
	}
	return files[0]
}

func md5Hex(b []byte) string {
	s := md5.Sum(b)
	return hex.EncodeToString(s[:])
}

func putKeys(f *fakeS3) []string {
	var keys []string
	for _, r := range f.Requests() {
		if r.Method == http.MethodPut {
			keys = append(keys, r.Key)
		}
	}
	return keys
}

// otherFeedManifest returns the manifest bytes of an unrelated feed, signed
// by another key, with seqs publishes.
func otherFeedManifest(t *testing.T, seqs int) []byte {
	t.Helper()
	o := newFeedEnv(t, "another feed")
	for range seqs {
		o.publish(map[string]int{"npm": 2})
	}
	return o.manifestBytes()
}

func TestUploadSendsShardFilesBeforeTheManifest(t *testing.T) {
	e := newFeedEnv(t, "k1")
	m := e.publish(map[string]int{"npm": 3, "pypi": 3})
	f := newFakeS3(t)

	stats := e.mustUpload(f, tBase)

	keys := putKeys(f)
	n := len(listedFiles(m))
	if n != 2 || len(keys) != n+3 {
		t.Fatalf("PUT keys = %v, want %d shard files, the manifest, the changelog and the notice", keys, n)
	}
	for _, k := range keys[:n] {
		if !strings.HasPrefix(k, "shards/") {
			t.Fatalf("a PUT of %q comes before the manifest: %v", k, keys)
		}
	}
	if keys[n] != "manifest.json" || keys[n+1] != "changes.atom" || keys[n+2] != "NOTICE.md" {
		t.Fatalf("the PUTs after the shard files are %v, want manifest.json, changes.atom, then NOTICE.md", keys[n:])
	}
	if stats.Files != n+3 || stats.Bytes <= 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if o, _ := f.Object("manifest.json"); !bytes.Equal(o.Body, e.manifestBytes()) {
		t.Fatal("the manifest in the bucket is not the local one")
	}
}

func TestASecondUploadSendsNoPut(t *testing.T) {
	e := newFeedEnv(t, "k1")
	e.publish(map[string]int{"npm": 3})
	f := newFakeS3(t)
	e.mustUpload(f, tBase)
	puts := f.Count(http.MethodPut)

	stats := e.mustUpload(f, tBase.Add(time.Hour))

	if got := f.Count(http.MethodPut); got != puts {
		t.Fatalf("the second upload sent %d PUTs", got-puts)
	}
	if stats.Files != 0 || stats.Bytes != 0 {
		t.Fatalf("stats = %+v, want nothing sent", stats)
	}
	// The time of the upload state is when the manifest went up.
	if us, _, _ := e.st.UploadState(); !us.UploadedAt.Equal(tBase) {
		t.Fatalf("uploaded_at = %v, want the time of the first upload %v", us.UploadedAt, tBase)
	}
}

func TestAnUploadCutHalfwayKeepsTheOldManifest(t *testing.T) {
	e := newFeedEnv(t, "k1")
	// One file at a time gives a fixed order of requests, so that the number
	// of the failing request is known.
	e.parallel = 1
	shards := map[string]int{"a": 20, "b": 20, "c": 20}
	m1 := e.publish(shards)
	f := newFakeS3(t)
	e.mustUpload(f, tBase)
	oldManifest := e.manifestBytes()
	m2 := e.publish(map[string]int{"a": 1, "b": 1, "c": 1})
	var newFiles []string
	for _, ref := range listedFiles(m2) {
		if _, listed := listedByPath(m1)[ref.Path]; !listed {
			newFiles = append(newFiles, ref.Path)
		}
	}
	if len(newFiles) != 3 {
		t.Fatalf("setup: the second publish added %v, want 3 deltas", newFiles)
	}

	// Request 1 is the GET of the manifest, then a HEAD and a PUT for each
	// file: the third PUT is request 1 + 2*3.
	base := f.Count("")
	f.FailRequest(base+7, http.StatusInternalServerError)
	_, err := e.upload(f, tBase.Add(time.Hour))
	if err == nil {
		t.Fatal("the cut upload returned no error")
	}

	if o, _ := f.Object("manifest.json"); !bytes.Equal(o.Body, oldManifest) {
		t.Fatal("the manifest in the bucket changed although a file was missing")
	}
	for p := range listedByPath(m1) {
		if _, ok := f.Object(p); !ok {
			t.Fatalf("the old manifest names %s, which is not in the bucket", p)
		}
	}

	putsBefore := f.Count(http.MethodPut)
	e.mustUpload(f, tBase.Add(2*time.Hour))
	sent := putKeys(f)[putsBefore:]
	// Two deltas went up before the cut, so one file is missing now. The
	// notice did not change since the first upload, so it is not sent.
	if len(sent) != 3 || sent[1] != "manifest.json" || sent[2] != "changes.atom" || !strings.HasPrefix(sent[0], "shards/") {
		t.Fatalf("the next upload sent %v, want the one missing file, the manifest and the changelog", sent)
	}
	if o, _ := f.Object("manifest.json"); !bytes.Equal(o.Body, e.manifestBytes()) {
		t.Fatal("the next upload did not bring the new manifest")
	}
}

func listedByPath(m feed.Manifest) map[string]feed.FileRef {
	out := map[string]feed.FileRef{}
	for _, r := range listedFiles(m) {
		out[r.Path] = r
	}
	return out
}

func TestUnlistedFilesAreDeletedAfterTheGraceTime(t *testing.T) {
	const old = "shards/gone/snapshot-1.jsonl.zst"
	tests := []struct {
		name       string
		ago        time.Duration
		listed     bool // the row is the one of a file that the manifest names
		failDelete bool
		wantGone   bool
	}{
		{"47 hours after unlisting", 47 * time.Hour, false, false, false},
		{"49 hours after unlisting", 49 * time.Hour, false, false, true},
		{"49 hours but listed again", 49 * time.Hour, true, false, false},
		{"a failed delete", 49 * time.Hour, false, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFeedEnv(t, "k1")
			m := e.publish(map[string]int{"npm": 3})
			f := newFakeS3(t)
			e.mustUpload(f, tBase)

			now := tBase.Add(100 * time.Hour)
			key := old
			row := store.UploadedFile{Path: key, SHA256: strings.Repeat("0", 64), Size: 3, UploadedAt: tBase, UnlistedAt: now.Add(-tt.ago)}
			if tt.listed {
				ref := firstFile(t, m)
				key = ref.Path
				row = store.UploadedFile{Path: key, SHA256: ref.SHA256, Size: ref.Size, UploadedAt: tBase, UnlistedAt: now.Add(-tt.ago)}
			} else {
				f.Seed(key, []byte("old"), nil)
			}
			if err := e.st.AddUploadedFile(row); err != nil {
				t.Fatal(err)
			}
			if tt.failDelete {
				// The GET of the manifest is the first request, and the
				// DELETE is the second: nothing else is missing.
				f.FailRequest(f.Count("")+2, http.StatusInternalServerError)
			}

			stats, err := e.upload(f, now)
			if err != nil {
				t.Fatalf("upload: %v", err)
			}

			_, inBucket := f.Object(key)
			rows, _ := e.st.UploadedFiles()
			_, hasRow := rows[key]
			if inBucket == tt.wantGone || hasRow == tt.wantGone {
				t.Fatalf("in bucket = %v, row = %v, want gone = %v", inBucket, hasRow, tt.wantGone)
			}
			if wantDeleted := map[bool]int{true: 1}[tt.wantGone]; stats.Deleted != wantDeleted {
				t.Fatalf("Deleted = %d, want %d", stats.Deleted, wantDeleted)
			}
			if tt.listed && !rows[key].UnlistedAt.IsZero() {
				t.Fatal("a file that the manifest names again kept its unlisted time")
			}
			if tt.failDelete {
				// The next run tries again and succeeds.
				if _, err := e.upload(f, now.Add(time.Minute)); err != nil {
					t.Fatal(err)
				}
				if _, ok := f.Object(key); ok {
					t.Fatal("the next run did not delete the file")
				}
			}
		})
	}
}

func TestTheBucketAheadIsRefused(t *testing.T) {
	tests := []struct {
		name    string
		bucket  func(e *feedEnv) []byte
		wantErr bool
	}{
		{"a higher seq", func(*feedEnv) []byte { return otherFeedManifest(t, 3) }, true},
		{"the same seq with other bytes", func(*feedEnv) []byte { return otherFeedManifest(t, 1) }, true},
		{"the same seq and the same bytes", func(e *feedEnv) []byte { return e.manifestBytes() }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFeedEnv(t, "k1")
			e.publish(map[string]int{"npm": 3})
			f := newFakeS3(t)
			f.Seed("manifest.json", tt.bucket(e), nil)

			_, err := e.upload(f, tBase)

			if tt.wantErr {
				if !errors.Is(err, ErrBucketAhead) {
					t.Fatalf("err = %v, want ErrBucketAhead", err)
				}
				if f.Count(http.MethodPut) != 0 {
					t.Fatalf("PUTs after a refusal: %v", putKeys(f))
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			for _, k := range putKeys(f) {
				if k == "manifest.json" {
					t.Fatal("the manifest that is already up was sent again")
				}
			}
		})
	}
}

func TestAReusedPathIsRefused(t *testing.T) {
	other := []byte("other bytes")
	tests := []struct {
		name string
		// seed makes the state of the bucket and the store for file ref.
		seed    func(t *testing.T, e *feedEnv, f *fakeS3, ref feed.FileRef, body []byte)
		wantErr bool
		// wantFilePut says whether the file itself is sent.
		wantFilePut bool
	}{
		{"another SHA-256 in the bucket", func(t *testing.T, e *feedEnv, f *fakeS3, ref feed.FileRef, body []byte) {
			f.Seed(ref.Path, other, http.Header{"X-Amz-Meta-Sha256": {sumHex(other)}})
		}, true, false},
		{"no SHA-256 and another ETag", func(t *testing.T, e *feedEnv, f *fakeS3, ref feed.FileRef, body []byte) {
			f.Seed(ref.Path, other, nil)
		}, true, false},
		{"no SHA-256 and the ETag of the same bytes", func(t *testing.T, e *feedEnv, f *fakeS3, ref feed.FileRef, body []byte) {
			f.Seed(ref.Path, body, nil)
		}, false, false},
		{"a multipart ETag of the same bytes", func(t *testing.T, e *feedEnv, f *fakeS3, ref feed.FileRef, body []byte) {
			f.Seed(ref.Path, body, nil)
			f.SetETag(ref.Path, `"`+md5Hex(body)+`-3"`)
		}, true, false},
		{"an uppercase ETag of the same bytes", func(t *testing.T, e *feedEnv, f *fakeS3, ref feed.FileRef, body []byte) {
			f.Seed(ref.Path, body, nil)
			f.SetETag(ref.Path, `"`+strings.ToUpper(md5Hex(body))+`"`)
		}, false, false},
		{"another SHA-256 in the store", func(t *testing.T, e *feedEnv, f *fakeS3, ref feed.FileRef, body []byte) {
			err := e.st.AddUploadedFile(store.UploadedFile{Path: ref.Path, SHA256: sumHex(other), Size: 3, UploadedAt: tBase})
			if err != nil {
				t.Fatal(err)
			}
		}, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFeedEnv(t, "k1")
			m := e.publish(map[string]int{"npm": 3})
			ref := firstFile(t, m)
			body, err := os.ReadFile(filepath.Join(e.out, filepath.FromSlash(ref.Path)))
			if err != nil {
				t.Fatal(err)
			}
			f := newFakeS3(t)
			tt.seed(t, e, f, ref, body)

			_, err = e.upload(f, tBase)

			if tt.wantErr {
				if !errors.Is(err, ErrPathReused) {
					t.Fatalf("err = %v, want ErrPathReused", err)
				}
				for _, k := range putKeys(f) {
					if k == "manifest.json" || k == ref.Path {
						t.Fatalf("a PUT of %s although a path was reused", k)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got := putKeys(f); len(got) != 3 || got[0] != "manifest.json" {
				// Only the manifest, the changelog and the notice go up:
				// the file is the same bytes and gets only its row.
				t.Fatalf("PUTs = %v", got)
			}
			rows, _ := e.st.UploadedFiles()
			if rows[ref.Path].SHA256 != ref.SHA256 {
				t.Fatalf("the row of %s is %+v", ref.Path, rows[ref.Path])
			}
		})
	}
}

func TestTheBucketDropCheckRefusesALoss(t *testing.T) {
	// The bucket holds a manifest of seq 0 with a big npm shard; the local
	// feed has only pypi, so npm lost every record.
	bucketManifest := func(t *testing.T, e *feedEnv) []byte {
		t.Helper()
		env, err := feed.SignManifest(feed.Manifest{Version: 1, Generated: tBase, Seq: 0,
			Shards: map[string]feed.ShardInfo{"npm": {Records: 1000}, "pypi": {Records: 3}}}, e.key)
		if err != nil {
			t.Fatal(err)
		}
		return env
	}
	tests := []struct {
		name     string
		accept   bool
		retired  []string
		wantDrop bool
	}{
		{"a loss is refused", false, nil, true},
		{"accept drops uploads", true, nil, false},
		{"a retired shard is not a drop", false, []string{"npm"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFeedEnv(t, "k1")
			e.publish(map[string]int{"pypi": 3})
			f := newFakeS3(t)
			f.Seed("manifest.json", bucketManifest(t, e), nil)
			o := e.opts()
			o.AcceptDrops, o.Retired = tt.accept, tt.retired

			_, err := Upload(context.Background(), e.st, newTestClient(f), o, tBase)

			if tt.wantDrop {
				var de *publish.DropError
				if !errors.As(err, &de) || len(de.Drops) != 1 || de.Drops[0].Shard != "npm" {
					t.Fatalf("err = %v, want a DropError for npm", err)
				}
				if f.Count(http.MethodPut) != 0 {
					t.Fatalf("PUTs after a refusal: %v", putKeys(f))
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if o, _ := f.Object("manifest.json"); !bytes.Equal(o.Body, e.manifestBytes()) {
				t.Fatal("the manifest did not go up")
			}
		})
	}
}

// The bucket holds seq 1 and the local feed is seq 2, which lost 150 of 400
// records with no withdrawal. Run 3 then withdrew 150 more and was refused,
// so its withdrawals are in the store but not in the feed of seq 2. They
// must not hide the loss of seq 2 from the upload (R785).
func TestTheUploadCountsNoWithdrawalAfterTheLocalFeed(t *testing.T) {
	e := newFeedEnv(t, "k1")
	e.publish(map[string]int{"npm": 400})
	bucketManifest := e.manifestBytes()

	seq, err := e.st.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 150 {
		if _, err := e.st.Delete("osv", "npm", fmt.Sprintf("npm-1-%d", i), seq); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := publish.Publish(e.st, e.out, seq, e.key, 168*time.Hour, tBase.Add(2*time.Hour), true, publish.Fields{}); err != nil {
		t.Fatal(err)
	}
	refused, err := e.st.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	for i := 150; i < 300; i++ {
		if _, err := e.st.Withdraw("osv", "npm", fmt.Sprintf("npm-1-%d", i), refused); err != nil {
			t.Fatal(err)
		}
	}
	f := newFakeS3(t)
	f.Seed("manifest.json", bucketManifest, nil)

	_, err = e.upload(f, tBase)

	var de *publish.DropError
	if !errors.As(err, &de) || len(de.Drops) != 1 || de.Drops[0] != (publish.Drop{Shard: "npm", Was: 400, Now: 250}) {
		t.Fatalf("err = %v, want a DropError for npm 400 -> 250", err)
	}
	if f.Count(http.MethodPut) != 0 {
		t.Fatalf("PUTs after a refusal: %v", putKeys(f))
	}
}

// An upload that fails before its manifest is in the bucket must keep the
// withdrawals: the bucket still holds the old manifest, so the next upload
// compares with it again and needs them (R785).
func TestAFailedUploadKeepsTheWithdrawalsForTheNextUpload(t *testing.T) {
	e := newFeedEnv(t, "k1")
	e.parallel = 1
	e.publish(map[string]int{"npm": 400})
	f := newFakeS3(t)
	e.mustUpload(f, tBase)
	oldManifest := e.manifestBytes()

	seq, err := e.st.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 300 {
		if _, err := e.st.Withdraw("osv", "npm", fmt.Sprintf("npm-1-%d", i), seq); err != nil {
			t.Fatal(err)
		}
	}
	m, err := publish.Publish(e.st, e.out, seq, e.key, 168*time.Hour, tBase.Add(2*time.Hour), false, publish.Fields{})
	if err != nil {
		t.Fatal(err)
	}
	// Request 1 is the GET of the manifest, then a HEAD and a PUT for the one
	// new shard file, then the PUT of the manifest.
	missing := 0
	for _, ref := range listedFiles(m) {
		if _, ok := f.Object(ref.Path); !ok {
			missing++
		}
	}
	if missing != 1 {
		t.Fatalf("setup: %d new files, want 1", missing)
	}
	f.FailRequest(f.Count("")+4, http.StatusInternalServerError)
	if _, err := e.upload(f, tBase.Add(time.Hour)); err == nil || errors.Is(err, publish.ErrShardDrop) {
		t.Fatalf("the cut upload: err = %v, want a failed manifest PUT", err)
	}
	if o, _ := f.Object("manifest.json"); !bytes.Equal(o.Body, oldManifest) {
		t.Fatal("setup: the manifest in the bucket changed")
	}

	e.mustUpload(f, tBase.Add(2*time.Hour))
	if o, _ := f.Object("manifest.json"); !bytes.Equal(o.Body, e.manifestBytes()) {
		t.Fatal("the next upload did not bring the new manifest")
	}
}

func TestEachFileGetsItsCacheHeaders(t *testing.T) {
	e := newFeedEnv(t, "k1")
	e.publish(map[string]int{"npm": 20})
	e.publish(map[string]int{"npm": 1})
	f := newFakeS3(t)
	e.mustUpload(f, tBase)

	tests := []struct {
		name        string
		match       func(key string) bool
		cache, kind string
	}{
		{"the manifest", func(k string) bool { return k == "manifest.json" }, "public, max-age=300, stale-if-error=86400", "application/json"},
		{"the changelog", func(k string) bool { return k == "changes.atom" }, "public, max-age=300", "application/atom+xml"},
		{"the notice", func(k string) bool { return k == "NOTICE.md" }, "public, max-age=300", "text/markdown; charset=utf-8"},
		{"a snapshot", func(k string) bool { return strings.Contains(k, "/snapshot-") }, "public, max-age=31536000, immutable", "application/zstd"},
		{"a delta", func(k string) bool { return strings.Contains(k, "/delta-") }, "public, max-age=31536000, immutable", "application/zstd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen := 0
			for _, r := range f.Requests() {
				if r.Method != http.MethodPut || !tt.match(r.Key) {
					continue
				}
				seen++
				if got := r.Header.Get("Cache-Control"); got != tt.cache {
					t.Errorf("%s: Cache-Control = %q, want %q", r.Key, got, tt.cache)
				}
				if got := r.Header.Get("Content-Type"); got != tt.kind {
					t.Errorf("%s: Content-Type = %q, want %q", r.Key, got, tt.kind)
				}
				// A CDN must not decompress zstd data.
				if _, set := r.Header["Content-Encoding"]; set {
					t.Errorf("%s: Content-Encoding is set", r.Key)
				}
				o, _ := f.Object(r.Key)
				if got := r.Header.Get("X-Amz-Meta-Sha256"); got != sumHex(o.Body) {
					t.Errorf("%s: x-amz-meta-sha256 = %q", r.Key, got)
				}
			}
			if seen == 0 {
				t.Fatal("no PUT of this kind")
			}
		})
	}
}

func TestALocalFileWithAWrongHashIsNotUploaded(t *testing.T) {
	tests := []struct {
		name   string
		damage func(t *testing.T, e *feedEnv, ref feed.FileRef)
		pub    func(e *feedEnv) ed25519.PublicKey
	}{
		{"other bytes of the same size", func(t *testing.T, e *feedEnv, ref feed.FileRef) {
			writeLocal(t, e, ref, bytes.Repeat([]byte{'x'}, int(ref.Size)))
		}, nil},
		{"a shorter file", func(t *testing.T, e *feedEnv, ref feed.FileRef) {
			writeLocal(t, e, ref, []byte("short"))
		}, nil},
		{"a missing file", func(t *testing.T, e *feedEnv, ref feed.FileRef) {
			if err := os.Remove(filepath.Join(e.out, filepath.FromSlash(ref.Path))); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"a manifest of another key", func(*testing.T, *feedEnv, feed.FileRef) {},
			func(*feedEnv) ed25519.PublicKey { return newFeedEnv(t, "k2").pub }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFeedEnv(t, "k1")
			// One file at a time: without the check before the first PUT, the
			// good file would go up before the damaged one is read.
			e.parallel = 1
			// Two shards: the damaged file is the last in the order of the
			// upload, and the good one before it must not go up either.
			m := e.publish(map[string]int{"npm": 3, "pypi": 3})
			files := listedFiles(m)
			tt.damage(t, e, files[len(files)-1])
			f := newFakeS3(t)
			o := e.opts()
			if tt.pub != nil {
				o.Pub = tt.pub(e)
			}

			_, err := Upload(context.Background(), e.st, newTestClient(f), o, tBase)

			if !errors.Is(err, ErrLocalFeed) {
				t.Fatalf("err = %v, want ErrLocalFeed", err)
			}
			if f.Count(http.MethodPut) != 0 {
				t.Fatalf("PUTs: %v", putKeys(f))
			}
		})
	}
}

func writeLocal(t *testing.T, e *feedEnv, ref feed.FileRef, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.out, filepath.FromSlash(ref.Path)), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBucketSeqReadsTheManifestOfTheBucket(t *testing.T) {
	f := newFakeS3(t)
	if _, ok, err := BucketSeq(context.Background(), newTestClient(f)); err != nil || ok {
		t.Fatalf("empty bucket: ok = %v, err = %v", ok, err)
	}
	f.Seed("manifest.json", otherFeedManifest(t, 2), nil)
	seq, ok, err := BucketSeq(context.Background(), newTestClient(f))
	if err != nil || !ok || seq != 2 {
		t.Fatalf("seq = %d, ok = %v, err = %v, want 2", seq, ok, err)
	}
}

func TestAnEmptiedBucketGetsEveryFileThatTheManifestNames(t *testing.T) {
	e := newFeedEnv(t, "k1")
	m := e.publish(map[string]int{"npm": 3, "pypi": 3})
	e.mustUpload(newFakeS3(t), tBase)
	// The store now holds rows for a bucket that is gone.
	fresh := newFakeS3(t)

	e.mustUpload(fresh, tBase.Add(time.Hour))

	for _, ref := range listedFiles(m) {
		if _, ok := fresh.Object(ref.Path); !ok {
			t.Fatalf("the manifest went up but %s is not in the bucket", ref.Path)
		}
	}
	for _, k := range []string{"changes.atom", "NOTICE.md"} {
		if _, ok := fresh.Object(k); !ok {
			t.Fatalf("%s is not in the new bucket", k)
		}
	}
}

func TestABucketManifestFromElsewhereDoesNotMakeTheRowsTrusted(t *testing.T) {
	e := newFeedEnv(t, "k1")
	m := e.publish(map[string]int{"npm": 3})
	f := newFakeS3(t)
	e.mustUpload(f, tBase)
	// Someone else's older manifest replaces ours, and a file is gone.
	f.Seed("manifest.json", otherFeedManifestBelow(t, e), nil)
	ref := firstFile(t, m)
	if err := newTestClient(f).Delete(context.Background(), ref.Path); err != nil {
		t.Fatal(err)
	}

	e.mustUpload(f, tBase.Add(time.Hour))

	if _, ok := f.Object(ref.Path); !ok {
		t.Fatal("a file that the manifest names was not sent again")
	}
}

// otherFeedManifestBelow returns a manifest with seq 0 that is not ours.
func otherFeedManifestBelow(t *testing.T, e *feedEnv) []byte {
	t.Helper()
	env, err := feed.SignManifest(feed.Manifest{Version: 1, Generated: tBase, Seq: 0}, e.key)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestAListedRowWithAnUnlistedTimeGetsAHead(t *testing.T) {
	e := newFeedEnv(t, "k1")
	m := e.publish(map[string]int{"npm": 3})
	f := newFakeS3(t)
	e.mustUpload(f, tBase)
	ref := firstFile(t, m)
	// A DELETE may have worked in the bucket and returned an error, with the
	// row kept and then listed again.
	err := e.st.AddUploadedFile(store.UploadedFile{Path: ref.Path, SHA256: ref.SHA256, Size: ref.Size, UploadedAt: tBase, UnlistedAt: tBase.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	before := len(f.Requests())

	e.mustUpload(f, tBase.Add(2*time.Hour))

	var heads []string
	for _, r := range f.Requests()[before:] {
		if r.Method == http.MethodHead {
			heads = append(heads, r.Key)
		}
	}
	if len(heads) != 1 || heads[0] != ref.Path {
		t.Fatalf("HEADs = %v, want one for %s", heads, ref.Path)
	}
	rows, _ := e.st.UploadedFiles()
	if !rows[ref.Path].UnlistedAt.IsZero() {
		t.Fatal("the row kept its unlisted time")
	}
}

func TestAFailedChangelogPutStillRunsTheCleanup(t *testing.T) {
	e := newFeedEnv(t, "k1")
	e.publish(map[string]int{"npm": 3})
	f := newFakeS3(t)
	const old = "shards/gone/snapshot-1.jsonl.zst"
	f.Seed(old, []byte("old"), nil)
	if err := e.st.AddUploadedFile(store.UploadedFile{Path: old, SHA256: strings.Repeat("0", 64), Size: 3, UploadedAt: tBase, UnlistedAt: tBase}); err != nil {
		t.Fatal(err)
	}
	// The requests of an empty bucket: GET manifest, HEAD and PUT of the one
	// snapshot, PUT manifest, PUT changelog.
	f.FailRequest(5, http.StatusInternalServerError)

	_, err := e.upload(f, tBase.Add(100*time.Hour))

	if !errors.Is(err, ErrChangelogUpload) {
		t.Fatalf("err = %v, want ErrChangelogUpload", err)
	}
	if o, _ := f.Object("manifest.json"); !bytes.Equal(o.Body, e.manifestBytes()) {
		t.Fatal("the manifest is not up")
	}
	if _, ok := f.Object(old); ok {
		t.Fatal("the cleanup did not run after the failed changelog PUT")
	}
	if us, _, _ := e.st.UploadState(); us.AtomSHA256 != "" {
		t.Fatal("the state says the changelog is up")
	}
}

// NOTICE.md goes up again only when it did not go up or its bytes changed
// (R420). A failed PUT of it is ErrNoticeUpload and not a changelog error,
// and the next upload sends it.
func TestTheNoticeGoesUpAgainOnlyAfterAFailureOrAChange(t *testing.T) {
	e := newFeedEnv(t, "k1")
	e.publish(map[string]int{"npm": 3})
	f := newFakeS3(t)
	f.OnPut = func(key string) int {
		if key == noticeKey {
			return http.StatusInternalServerError
		}
		return 0
	}

	_, err := e.upload(f, tBase)

	if !errors.Is(err, ErrNoticeUpload) || errors.Is(err, ErrChangelogUpload) {
		t.Fatalf("err = %v, want ErrNoticeUpload alone", err)
	}
	if _, ok := f.Object("manifest.json"); !ok {
		t.Fatal("the manifest is not up")
	}
	if us, _, _ := e.st.UploadState(); us.NoticeSHA256 != "" {
		t.Fatal("the state says the notice is up")
	}

	f.OnPut = nil
	steps := []struct {
		name   string
		change func()
		want   []string
	}{
		{"after the failure", func() {}, []string{noticeKey}},
		{"with no change", func() {}, nil},
		{"after a change of its bytes", func() {
			if err := os.WriteFile(filepath.Join(e.out, noticeKey), []byte("# Another notice\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, []string{noticeKey}},
	}
	for i, st := range steps {
		st.change()
		before := f.Count(http.MethodPut)
		e.mustUpload(f, tBase.Add(time.Duration(i+1)*time.Hour))
		if got := putKeys(f)[before:]; !slices.Equal(got, st.want) {
			t.Fatalf("%s: PUTs = %v, want %v", st.name, got, st.want)
		}
	}
	if o, _ := f.Object(noticeKey); string(o.Body) != "# Another notice\n" {
		t.Fatal("the bucket does not hold the changed notice")
	}
}

// When the changelog PUT fails and a store step fails after it, the store
// error is the one that comes back: ErrChangelogUpload alone means "the feed
// is up", and the caller would then hide the store error.
func TestAStoreErrorAfterAFailedChangelogPutIsNotAChangelogError(t *testing.T) {
	e := newFeedEnv(t, "k1")
	e.publish(map[string]int{"npm": 3})
	f := newFakeS3(t)
	f.OnPut = func(key string) int {
		if key != atomKey {
			return 0
		}
		// The store fails for every step after the changelog PUT.
		if err := e.st.Close(); err != nil {
			t.Error(err)
		}
		return http.StatusInternalServerError
	}

	_, err := e.upload(f, tBase)

	if err == nil || errors.Is(err, ErrChangelogUpload) {
		t.Fatalf("err = %v, want the store error and not ErrChangelogUpload", err)
	}
	if _, ok := f.Object("manifest.json"); !ok {
		t.Fatal("the manifest is not up")
	}
}

func TestAManifestPathOutsideTheFolderIsRefused(t *testing.T) {
	for _, bad := range []string{"/etc/passwd", "../outside", "shards/../x", "shards//x", ""} {
		t.Run(bad, func(t *testing.T) {
			e := newFeedEnv(t, "k1")
			env, err := feed.SignManifest(feed.Manifest{Version: 1, Generated: tBase, Seq: 1, Shards: map[string]feed.ShardInfo{
				"npm": {Snapshot: feed.FileRef{Path: bad, SHA256: strings.Repeat("0", 64), Size: 1}}}}, e.key)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(e.out, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(e.out, "manifest.json"), env, 0o644); err != nil {
				t.Fatal(err)
			}
			f := newFakeS3(t)

			_, err = e.upload(f, tBase)

			if !errors.Is(err, ErrLocalFeed) || f.Count(http.MethodPut) != 0 {
				t.Fatalf("err = %v, PUTs = %v, want ErrLocalFeed and none", err, putKeys(f))
			}
		})
	}
}

func TestABucketManifestThatDoesNotParseStopsTheUpload(t *testing.T) {
	e := newFeedEnv(t, "k1")
	e.publish(map[string]int{"npm": 3})
	f := newFakeS3(t)
	f.Seed("manifest.json", []byte("not a manifest"), nil)

	_, err := e.upload(f, tBase)

	if err == nil || errors.Is(err, ErrBucketAhead) {
		t.Fatalf("err = %v, want a plain error", err)
	}
	if f.Count(http.MethodPut) != 0 {
		t.Fatalf("PUTs: %v", putKeys(f))
	}
}

// TestAFailedPutInTheMiddleOfManyFilesKeepsTheRowsExact runs the real 4
// workers on 12 files. The fake holds each PUT until the test lets it go, so
// the test sees how many run together without any sleep.
func TestAFailedPutInTheMiddleOfManyFilesKeepsTheRowsExact(t *testing.T) {
	e := newFeedEnv(t, "k1")
	shards := map[string]int{}
	for i := range 12 {
		shards[fmt.Sprintf("s%02d", i)] = 1
	}
	m := e.publish(shards)
	files := listedFiles(m)
	if len(files) != 12 {
		t.Fatalf("setup: %d files", len(files))
	}
	// The last file in the order of the upload fails. It starts after eight
	// others have finished, and the test holds it until their rows are in.
	failKey := files[11].Path

	f := newFakeS3(t)
	var (
		inFlight, maxInFlight atomic.Int32
		arrived               = make(chan string, 12)
		done                  = make(chan struct{}, 12)
		release, failGo       = make(chan struct{}), make(chan struct{})
	)
	f.OnPut = func(key string) int {
		n := inFlight.Add(1)
		for {
			cur := maxInFlight.Load()
			if n <= cur || maxInFlight.CompareAndSwap(cur, n) {
				break
			}
		}
		arrived <- key
		if key == failKey {
			<-failGo
			inFlight.Add(-1)
			return http.StatusInternalServerError
		}
		<-release
		inFlight.Add(-1)
		done <- struct{}{}
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := Upload(ctx, e.st, newTestClient(f), e.opts(), tBase)
		result <- err
	}()

	// Four PUTs arrive together and wait: the pool is full.
	for range 4 {
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Fatal("four PUTs did not arrive")
		}
	}
	// A pool that is too big would start more workers now. Giving up the
	// processor many times is the only way to let them come without a sleep.
	for range 300000 {
		runtime.Gosched()
	}
	close(release)
	for range 11 {
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("the other eleven PUTs did not finish")
		}
	}
	// Wait, without a sleep, until the upload has written the 11 rows.
	for {
		rows, err := e.st.UploadedFiles()
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 11 {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("only %d rows", len(rows))
		}
		runtime.Gosched()
	}
	close(failGo)

	if err := <-result; err == nil {
		t.Fatal("the upload returned no error")
	}
	if got := maxInFlight.Load(); got != 4 {
		t.Fatalf("most PUTs at one time = %d, want 4", got)
	}
	want := map[string]bool{}
	for _, r := range f.Requests() {
		if r.Method == http.MethodPut {
			if r.Key == "manifest.json" {
				t.Fatal("the manifest was sent although a file failed")
			}
			if r.Status == http.StatusOK {
				want[r.Key] = true
			}
		}
	}
	rows, _ := e.st.UploadedFiles()
	if len(rows) != len(want) || len(rows) != 11 {
		t.Fatalf("rows = %d, PUTs that returned 200 = %d, want 11 of each", len(rows), len(want))
	}
	for p := range rows {
		if !want[p] || p == failKey {
			t.Fatalf("a row for %s, which had no 200", p)
		}
	}
}
