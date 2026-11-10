package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/pipeline"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/store"
	"github.com/deiu/flare/internal/upload"
)

const testBucketName = "feed-bucket"

// fakeBucket answers the S3 requests of "upload --check": GET of the
// manifest and HEAD of each file. A path in missing answers 404; a path in
// noMeta answers with no x-amz-meta-sha256. It records every request.
type fakeBucket struct {
	srv      *httptest.Server
	manifest []byte
	missing  map[string]bool
	noMeta   map[string]bool
	wrong    map[string]bool

	mu       sync.Mutex
	requests []string
	stored   map[string]storedObject // what a PUT stored
}

type storedObject struct {
	body []byte
	meta string
}

// newFakeBucket returns a bucket whose manifest names paths, one shard each.
// With no paths it has no manifest.
func newFakeBucket(t *testing.T, paths []string) *fakeBucket {
	t.Helper()
	b := &fakeBucket{missing: map[string]bool{}, noMeta: map[string]bool{}, wrong: map[string]bool{}, stored: map[string]storedObject{}}
	b.srv = httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(b.srv.Close)
	if len(paths) == 0 {
		return b
	}
	m := feed.Manifest{Version: 1, Seq: 7, Shards: map[string]feed.ShardInfo{}}
	for i, p := range paths {
		m.Shards[fmt.Sprintf("shard%d", i)] = feed.ShardInfo{Seq: 7, Snapshot: feed.FileRef{Path: p, SHA256: strings.Repeat("a", 64), Size: 3, Seq: 7}}
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if b.manifest, err = feed.SignManifest(m, priv); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *fakeBucket) serve(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/"+testBucketName+"/")
	body, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests = append(b.requests, r.Method+" "+r.URL.Path)
	if r.Method == http.MethodPut {
		b.stored[key] = storedObject{body: body, meta: r.Header.Get("X-Amz-Meta-Sha256")}
		w.WriteHeader(http.StatusOK)
		return
	}
	if o, ok := b.stored[key]; ok {
		w.Header().Set("X-Amz-Meta-Sha256", o.meta)
		w.Header().Set("Content-Length", strconv.Itoa(len(o.body)))
		w.Header().Set("ETag", `"abc"`)
		if r.Method == http.MethodGet {
			w.Write(o.body)
		}
		return
	}
	switch {
	case r.Method == http.MethodGet && key == "manifest.json" && b.manifest != nil:
		w.Write(b.manifest)
	case r.Method == http.MethodHead && b.manifest != nil && !b.missing[key]:
		switch {
		case b.wrong[key]:
			w.Header().Set("X-Amz-Meta-Sha256", strings.Repeat("b", 64))
		case !b.noMeta[key]:
			w.Header().Set("X-Amz-Meta-Sha256", strings.Repeat("a", 64))
		}
		w.Header().Set("Content-Length", "3")
		w.Header().Set("ETag", `"abc"`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (b *fakeBucket) requestList() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.requests...)
}

// uploadConfig adds an upload block to the test config and returns the
// credentials file it names. The values are fake.
func uploadConfig(t *testing.T, cfgPath, endpoint string, enabled bool) {
	t.Helper()
	creds := filepath.Join(t.TempDir(), "r2.credentials")
	if err := os.WriteFile(creds, []byte("access_key_id=AKIDTEST\nsecret_access_key=test-secret-0123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(cfgPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "upload:\n  enabled: %v\n  bucket: %s\n  endpoint: %s\n  public_url: https://feed.example.test/\n  credentials_file: %s\n  account_id: acct\n",
		enabled, testBucketName, endpoint, creds)
}

func withNoRetries(t *testing.T) {
	t.Helper()
	old := uploadRetries
	uploadRetries = -1
	t.Cleanup(func() { uploadRetries = old })
}

func TestUploadCheckExitCode(t *testing.T) {
	withNoRetries(t)
	const a, b, c = "shards/a/snapshot-7.jsonl.zst", "shards/b/snapshot-7.jsonl.zst", "shards/c/snapshot-7.jsonl.zst"
	cases := []struct {
		name  string
		set   func(*fakeBucket)
		want  int
		lines []string // output lines that must be there
		none  []string // output text that must not be there
	}{
		{"nothing missing", func(*fakeBucket) {}, 0,
			[]string{"checked manifest seq=7 files=3 missing=0 wrong_bytes=0\n", "files with no x-amz-meta-sha256: 0\n"},
			[]string{"missing:", "wrong bytes:"}},
		{"one missing", func(f *fakeBucket) { f.missing[b] = true }, 1,
			[]string{"missing: " + b + "\n", "curl -sI https://feed.example.test/" + a + "\n"},
			[]string{"missing: " + a, "missing: " + c}},
		{"one with other bytes", func(f *fakeBucket) { f.wrong[b] = true }, 1,
			[]string{"wrong bytes: " + b + "\n"}, []string{"missing:"}},
		{"no metadata is counted and is no failure", func(f *fakeBucket) { f.noMeta[c] = true }, 0,
			[]string{"files with no x-amz-meta-sha256: 1\n"}, nil},
	}
	for _, tc := range cases {
		bucket := newFakeBucket(t, []string{a, b, c})
		tc.set(bucket)
		cfg, _ := writeConfig(t)
		uploadConfig(t, cfg, bucket.srv.URL, true)
		var out, errw bytes.Buffer
		if code := dispatch([]string{"upload", "--check", "--config", cfg}, &out, &errw); code != tc.want {
			t.Errorf("%s: exit code %d, want %d; stderr %q", tc.name, code, tc.want, errw.String())
		}
		got := out.String()
		for _, want := range append(tc.lines,
			"curl -sI https://feed.example.test/manifest.json\n",
			"-H 'If-None-Match: <etag from the first call>' https://feed.example.test/manifest.json\n") {
			if !strings.Contains(got, want) {
				t.Errorf("%s: output lacks %q:\n%s", tc.name, want, got)
			}
		}
		for _, bad := range tc.none {
			if strings.Contains(got, bad) {
				t.Errorf("%s: output has %q:\n%s", tc.name, bad, got)
			}
		}
		// One GET of the manifest and one HEAD for each file, all in the bucket.
		reqs := bucket.requestList()
		if len(reqs) != 4 {
			t.Errorf("%s: requests = %q, want a GET and three HEAD", tc.name, reqs)
		}
		for _, r := range reqs {
			if !strings.Contains(r, "/"+testBucketName+"/") {
				t.Errorf("%s: request %q is outside the bucket", tc.name, r)
			}
		}
	}
}

// With the upload off, neither form of the command sends a request.
func TestUploadCommandsRefuseWhenTheUploadIsOff(t *testing.T) {
	b := newFakeBucket(t, nil)
	cfg, _ := writeConfig(t)
	uploadConfig(t, cfg, b.srv.URL, false)
	for _, args := range [][]string{{"upload", "--config", cfg}, {"upload", "--check", "--config", cfg}} {
		var out, errw bytes.Buffer
		if code := dispatch(args, &out, &errw); code != 1 {
			t.Errorf("%v: exit code %d, want 1", args, code)
		}
	}
	if n := len(b.requestList()); n != 0 {
		t.Fatalf("%d requests with upload.enabled false", n)
	}
}

func TestTheUploadCommandWaitsForTheLock(t *testing.T) {
	withNoRetries(t)
	b := newFakeBucket(t, nil)
	cfg, dir := writeConfig(t)
	uploadConfig(t, cfg, b.srv.URL, true)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"keygen", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("keygen: %d %s", code, errw.String())
	}
	dbPath := filepath.Join(dir, "state", "pipeline.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	release, err := lock.Acquire(dbPath + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	errw.Reset()
	if code := dispatch([]string{"upload", "--config", cfg}, &out, &errw); code != 3 {
		t.Fatalf("exit code %d, want 3; stderr %q", code, errw.String())
	}
	if n := len(b.requestList()); n != 0 {
		t.Errorf("%d requests while another run holds the lock", n)
	}
	if _, err := os.Stat(dbPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("store file: %v, want it not created", err)
	}
}

// The upload command uploads the local feed and records no run.
func TestTheUploadCommandUploadsTheLocalFeedAndRecordsNoRun(t *testing.T) {
	withNoRetries(t)
	b := newFakeBucket(t, nil)
	cfg, dir := writeConfig(t)
	uploadConfig(t, cfg, b.srv.URL, true)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"keygen", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("keygen: %d %s", code, errw.String())
	}
	key, err := feed.LoadPrivateKey(filepath.Join(dir, "keys", "feed.key"))
	if err != nil {
		t.Fatal(err)
	}
	// A local feed with one shard file and the changelog, signed by the key.
	snap := []byte("abc")
	sum := sha256.Sum256(snap)
	const snapPath = "shards/kev/snapshot-1.jsonl.zst"
	m := feed.Manifest{Version: 1, Seq: 1, Shards: map[string]feed.ShardInfo{
		"kev": {Seq: 1, Records: 1, Snapshot: feed.FileRef{Path: snapPath, SHA256: hex.EncodeToString(sum[:]), Size: 3, Seq: 1}}}}
	env, err := feed.SignManifest(m, key)
	if err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "feed")
	if err := os.MkdirAll(filepath.Join(outDir, "shards", "kev"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{snapPath: snap, "manifest.json": env, "changes.atom": []byte("<feed/>")} {
		if err := os.WriteFile(filepath.Join(outDir, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	errw.Reset()
	if code := dispatch([]string{"upload", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("exit code %d, want 0; stdout %q stderr %q", code, out.String(), errw.String())
	}
	if !strings.Contains(out.String(), "upload files=") {
		t.Errorf("stdout %q has no upload line", out.String())
	}
	if got := b.stored["manifest.json"].body; !bytes.Equal(got, env) {
		t.Errorf("the bucket does not hold the local manifest")
	}
	runs, err := store.ReadRuns(filepath.Join(dir, "state", "pipeline.db"), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("history has %d runs, want none", len(runs))
	}
}

// A feed folder with no manifest is a setup error of the command (exit 1),
// and the command sends no request for it.
func TestTheUploadCommandWithNoLocalFeedIsASetupError(t *testing.T) {
	withNoRetries(t)
	b := newFakeBucket(t, nil)
	cfg, _ := writeConfig(t)
	uploadConfig(t, cfg, b.srv.URL, true)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"keygen", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("keygen: %d %s", code, errw.String())
	}
	if code := dispatch([]string{"upload", "--config", cfg}, &out, &errw); code != 1 {
		t.Fatalf("exit code %d, want 1; stderr %q", code, errw.String())
	}
}

func TestUploadExitMapsEachOutcome(t *testing.T) {
	drop := &publish.DropError{Drops: []publish.Drop{{Shard: "npm", Was: 150, Now: 20}}}
	cases := []struct {
		name       string
		err        error
		want       int
		wantStdout string
	}{
		{"uploaded", nil, 0, "upload files=2 bytes=3.0KB deleted=0 duration=2s\n"},
		{"changelog late is no failure", fmt.Errorf("%w: boom", upload.ErrChangelogUpload), 0, "upload files=2 "},
		{"notice late is no failure", fmt.Errorf("%w: boom", upload.ErrNoticeUpload), 0, "upload files=2 "},
		{"drop refusal", drop, 4, "refused: shard npm has 20 records, the last publish had 150;"},
		{"failed", errors.New("PUT shards/x: status 500"), 5, "upload error: PUT shards/x: status 500\n"},
		{"a bucket that is ahead keeps the state out of the save", fmt.Errorf("%w: seq 9", upload.ErrBucketAhead), 6, "upload error:"},
		{"a local feed that does not match is a setup error", fmt.Errorf("%w: manifest.json", upload.ErrLocalFeed), 1, ""},
	}
	for _, c := range cases {
		var out, errw bytes.Buffer
		got := uploadExit(&out, &errw, upload.Stats{Files: 2, Bytes: 3000}, 2*time.Second, c.err)
		if got != c.want || !strings.Contains(out.String(), c.wantStdout) {
			t.Errorf("%s: exit %d stdout %q, want %d and %q", c.name, got, out.String(), c.want, c.wantStdout)
		}
	}
}

func TestHintsNameWhatARetryDoesNotFix(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: x", pipeline.ErrBucketUnreadable), "upload.account_id, upload.endpoint"},
		{fmt.Errorf("%w: x", upload.ErrBucketAhead), "does not fix this"},
		{fmt.Errorf("%w: x", upload.ErrPathReused), "upload --check"},
		{errors.New("status 500"), ""},
		{nil, ""},
	}
	for _, c := range cases {
		got := hintFor(c.err)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("hintFor(%v) = %q, want it to contain %q", c.err, got, c.want)
		}
	}
}

// A local feed that is behind the bucket makes "upload" exit 6, the code that
// tells the workflow not to save the state, through the real command and the
// real check against the bucket's manifest.
func TestTheUploadCommandExitsSixWhenTheBucketIsAhead(t *testing.T) {
	withNoRetries(t)
	b := newFakeBucket(t, []string{"shards/x/snapshot-7.jsonl.zst"}) // the bucket is at seq 7
	cfg, dir := writeConfig(t)
	uploadConfig(t, cfg, b.srv.URL, true)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"keygen", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("keygen: %d %s", code, errw.String())
	}
	key, err := feed.LoadPrivateKey(filepath.Join(dir, "keys", "feed.key"))
	if err != nil {
		t.Fatal(err)
	}
	snap := []byte("abc")
	sum := sha256.Sum256(snap)
	const snapPath = "shards/kev/snapshot-1.jsonl.zst"
	m := feed.Manifest{Version: 1, Seq: 1, Shards: map[string]feed.ShardInfo{
		"kev": {Seq: 1, Records: 1, Snapshot: feed.FileRef{Path: snapPath, SHA256: hex.EncodeToString(sum[:]), Size: 3, Seq: 1}}}}
	env, err := feed.SignManifest(m, key)
	if err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "feed")
	if err := os.MkdirAll(filepath.Join(outDir, "shards", "kev"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{snapPath: snap, "manifest.json": env} {
		if err := os.WriteFile(filepath.Join(outDir, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	errw.Reset()
	if code := dispatch([]string{"upload", "--config", cfg}, &out, &errw); code != exitBucketAhead {
		t.Fatalf("exit code %d, want %d; stderr %q", code, exitBucketAhead, errw.String())
	}
}
