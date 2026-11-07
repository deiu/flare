package upload

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deiu/flare/internal/fetch"
)

// newTestClient points a client at the fake. It uses no retries, because the
// fetch client waits a real second before a retry and its own tests cover
// that.
func newTestClient(f *fakeS3) *Client {
	return NewClient(f.URL(), fakeBucket, Credentials{fakeAccessKeyID, fakeSecretAccessKey},
		fetch.New(fetch.Options{Retries: -1}), func() time.Time { return time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC) })
}

func TestTheClientUsesThePathStyleURLAndTheBodyHash(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	body := []byte("zstd bytes")
	hdr := http.Header{"Cache-Control": {"public, max-age=300"}, "Content-Type": {"application/json"}}
	// The key holds characters that Go leaves as they are in a path and that
	// the signer encodes; the wire path must be the signed one.
	const key = "shards/a b$c+d:e@f.zst"

	if err := c.Put(context.Background(), key, body, hexSHA256(body), hdr); err != nil {
		t.Fatal(err)
	}
	// The fake answers 400 when x-amz-content-sha256 is not the hash of the
	// body and 404 when the path is not /<bucket>/<key>, so a stored object
	// proves both.
	o, ok := f.Object(key)
	if !ok || !bytes.Equal(o.Body, body) {
		t.Fatal("the object is not in the bucket")
	}
	req := f.Requests()[0]
	if want := "/" + fakeBucket + "/shards/a%20b%24c%2Bd%3Ae%40f.zst"; req.URI != want {
		t.Fatalf("the wire path is %q, want %q", req.URI, want)
	}
	if got := o.Header.Get("X-Amz-Meta-Sha256"); got != hexSHA256(body) {
		t.Fatalf("x-amz-meta-sha256 is %q", got)
	}
	if o.Header.Get("Cache-Control") != "public, max-age=300" || o.Header.Get("Content-Type") != "application/json" {
		t.Fatal("the headers of the caller did not reach the bucket")
	}
	if hdr.Get("X-Amz-Meta-Sha256") != "" {
		t.Fatal("Put changed the header map of the caller")
	}
	// The scope has the date of the injected clock, region auto and s3.
	authz := req.Header.Get("Authorization")
	if !strings.Contains(authz, "/20261107/auto/s3/aws4_request") {
		t.Fatalf("the scope of the signature is wrong: %q", authz)
	}
}

func TestPutRefusesAHashThatIsNotTheHashOfTheBody(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	body := []byte("shard")
	for name, hash := range map[string]string{
		"another body":  hexSHA256([]byte("other")),
		"an empty hash": "",
	} {
		err := c.Put(context.Background(), "k", body, hash, nil)
		if !errors.Is(err, ErrBodyHash) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	if f.Count("") != 0 {
		t.Fatal("a refused PUT sent a request")
	}
}

func TestHeadTellsAMissingObjectFromAFailure(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	ctx := context.Background()

	if _, ok, err := c.Head(ctx, "none"); ok || err != nil {
		t.Fatalf("a missing object: ok=%v err=%v", ok, err)
	}

	body := []byte("shard")
	if err := c.Put(ctx, "k", body, hexSHA256(body), nil); err != nil {
		t.Fatal(err)
	}
	o, ok, err := c.Head(ctx, "k")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if o.Size != int64(len(body)) || o.SHA256 != hexSHA256(body) {
		t.Fatalf("got %+v", o)
	}
	stored, _ := f.Object("k")
	if `"`+o.ETag+`"` != stored.ETag {
		t.Fatalf("the ETag %q is not the unquoted ETag of the bucket", o.ETag)
	}

	// A bucket that keeps no user metadata, as R2 may: no SHA-256, but the
	// ETag is there for the caller to compare with the MD5 of its bytes.
	f.Seed("bare", body, nil)
	if o, ok, err := c.Head(ctx, "bare"); err != nil || !ok || o.SHA256 != "" || o.ETag == "" {
		t.Fatalf("an object without metadata: %+v ok=%v err=%v", o, ok, err)
	}

	f.FailRequest(f.Count("")+1, http.StatusInternalServerError)
	if _, ok, err := c.Head(ctx, "k"); err == nil || ok {
		t.Fatalf("a 500 must be an error: ok=%v err=%v", ok, err)
	}
}

func TestGetReturnsTheBodyAndTellsAMissingObject(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	f.Seed("manifest.json", []byte(`{"seq":1}`), nil)

	got, ok, err := c.Get(context.Background(), "manifest.json")
	if err != nil || !ok || string(got) != `{"seq":1}` {
		t.Fatalf("got %q ok=%v err=%v", got, ok, err)
	}
	if _, ok, err := c.Get(context.Background(), "none"); ok || err != nil {
		t.Fatalf("a missing object: ok=%v err=%v", ok, err)
	}
}

func TestGetRefusesABodyAboveEightMiB(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	f.Seed("exact", make([]byte, maxGetBytes), nil)
	f.Seed("big", make([]byte, maxGetBytes+1), nil)

	if b, ok, err := c.Get(context.Background(), "exact"); err != nil || !ok || len(b) != maxGetBytes {
		t.Fatalf("a body of exactly 8 MiB: len=%d ok=%v err=%v", len(b), ok, err)
	}
	b, _, err := c.Get(context.Background(), "big")
	if !errors.Is(err, ErrObjectTooLarge) || b != nil {
		t.Fatalf("a body above 8 MiB: len=%d err=%v", len(b), err)
	}
}

func TestDeleteOfAMissingObjectIsNoError(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	ctx := context.Background()
	f.Seed("k", []byte("x"), nil)

	if err := c.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.Object("k"); ok {
		t.Fatal("the object is still in the bucket")
	}
	if err := c.Delete(ctx, "k"); err != nil {
		t.Fatalf("second delete: %v", err)
	}
	// A bucket that answers 404 to DELETE is also no error.
	f.FailRequest(f.Count("")+1, http.StatusNotFound)
	if err := c.Delete(ctx, "k"); err != nil {
		t.Fatalf("a 404: %v", err)
	}
	f.FailRequest(f.Count("")+1, http.StatusInternalServerError)
	if err := c.Delete(ctx, "k"); err == nil {
		t.Fatal("a 500 must be an error")
	}
}

func TestAFailedPutReturnsTheStatus(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	f.FailRequest(1, http.StatusServiceUnavailable)
	err := c.Put(context.Background(), "k", []byte("x"), hexSHA256([]byte("x")), nil)
	var se *fetch.StatusError
	if !errors.As(err, &se) || se.Code != http.StatusServiceUnavailable {
		t.Fatalf("want the status error, got %v", err)
	}
}

// recordingHandler keeps every message and attribute of every log call.
type recordingHandler struct {
	mu    sync.Mutex
	lines []string
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool { b.WriteString(" " + a.Key + "=" + a.Value.String()); return true })
	h.mu.Lock()
	h.lines = append(h.lines, b.String())
	h.mu.Unlock()
	return nil
}
func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordingHandler) WithGroup(string) slog.Handler      { return h }

// This is the security rule of spec 5.13: the absence of the key ID and of
// the secret from the error and from the log is the assertion.
func TestNoSecretReachesTheLogOrTheError(t *testing.T) {
	h := &recordingHandler{}
	old := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(old) })

	f := newFakeS3(t)
	c := newTestClient(f)
	ctx := context.Background()
	body := []byte("x")
	var errs []string
	for i, call := range []func() error{
		func() error { return c.Put(ctx, "k", body, hexSHA256(body), nil) },
		func() error { _, _, err := c.Head(ctx, "k"); return err },
		func() error { _, _, err := c.Get(ctx, "k"); return err },
		func() error { return c.Delete(ctx, "k") },
	} {
		f.FailRequest(i+1, http.StatusForbidden)
		err := call()
		if err == nil {
			t.Fatalf("call %d: want an error from the 403", i)
		}
		errs = append(errs, err.Error())
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.lines) == 0 {
		t.Fatal("the client logged nothing, so the log check proves nothing")
	}
	all := strings.Join(append(errs, h.lines...), "\n")
	for _, secret := range []string{fakeAccessKeyID, fakeSecretAccessKey, "AWS4-HMAC-SHA256", "Signature="} {
		if strings.Contains(all, secret) {
			t.Fatalf("the output holds %q", secret[:4]+"...")
		}
	}
}
