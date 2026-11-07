package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/deiu/flare/internal/fetch"
)

const (
	// region is what R2 asks for in the scope of a signature.
	region = "auto"
	// maxGetBytes caps Get, because the fetch client puts no limit on a body
	// and Get is only for manifests and small checks.
	maxGetBytes = 8 << 20
)

var (
	// ErrObjectTooLarge means Get found a body above 8 MiB.
	ErrObjectTooLarge = errors.New("upload: the object is larger than 8 MiB")
	// ErrBodyHash means Put got a SHA-256 that is not the hash of the body.
	ErrBodyHash = errors.New("upload: the SHA-256 given is not the hash of the body")
)

// Client calls the S3 API of one bucket, path style
// (<endpoint>/<bucket>/<key>), region "auto", through fetch.Client.Send.
type Client struct {
	endpoint *url.URL
	bucket   string
	creds    Credentials
	fetch    *fetch.Client
	now      func() time.Time
}

// NewClient returns a client for bucket at endpoint (for example
// "https://<account>.r2.cloudflarestorage.com"). now gives the time of each
// signature. An endpoint that does not parse gives a client whose every call
// fails, so a bad config shows at the first request and not as a panic.
func NewClient(endpoint, bucket string, c Credentials, f *fetch.Client, now func() time.Time) *Client {
	u, _ := url.Parse(strings.TrimRight(endpoint, "/"))
	return &Client{endpoint: u, bucket: bucket, creds: c, fetch: f, now: now}
}

// Object is what HEAD tells about a stored object.
type Object struct {
	Size   int64
	SHA256 string // the x-amz-meta-sha256 value, "" when the object has none
	// ETag is the ETag without its quotes. R2 may keep no user metadata; then
	// the caller compares the ETag of a single PUT with the MD5 of the bytes.
	ETag string
}

// Put stores body under key. It sets x-amz-meta-sha256 to sha256Hex and sends
// the headers of hdr (Cache-Control, Content-Type) as they are. The
// x-amz-content-sha256 header is the real hash of the body. It refuses, with
// no request, a sha256Hex that is not the SHA-256 of body: the value is what
// a later run trusts when it compares files, so a wrong one must never reach
// the bucket.
func (c *Client) Put(ctx context.Context, key string, body []byte, sha256Hex string, hdr http.Header) error {
	if sum := sha256.Sum256(body); !strings.EqualFold(sha256Hex, hex.EncodeToString(sum[:])) {
		return fmt.Errorf("upload: PUT %s: %w", key, ErrBodyHash)
	}
	h := hdr.Clone()
	if h == nil {
		h = http.Header{}
	}
	h.Set("X-Amz-Meta-Sha256", sha256Hex)
	resp, err := c.do(ctx, http.MethodPut, key, body, h)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// Head returns what the bucket knows of key. ok is false on a 404. R2 also
// answers 404 for a missing bucket, and the client cannot tell that from a
// missing key: Head then says "no object", and the next PUT fails.
func (c *Client) Head(ctx context.Context, key string) (o Object, ok bool, err error) {
	resp, err := c.do(ctx, http.MethodHead, key, nil, nil)
	if isNotFound(err) {
		return Object{}, false, nil
	}
	if err != nil {
		return Object{}, false, err
	}
	defer resp.Body.Close()
	size, err := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	if err != nil || size < 0 {
		return Object{}, false, fmt.Errorf("upload: HEAD %s: the answer has no valid Content-Length", key)
	}
	return Object{
		Size:   size,
		SHA256: resp.Header.Get("X-Amz-Meta-Sha256"),
		ETag:   strings.Trim(strings.TrimPrefix(resp.ETag, "W/"), `"`),
	}, true, nil
}

// Get returns the body of key, at most 8 MiB. ok is false on a 404. As for
// Head, a missing bucket also reads as "no object", and the next PUT fails.
func (c *Client) Get(ctx context.Context, key string) ([]byte, bool, error) {
	resp, err := c.do(ctx, http.MethodGet, key, nil, nil)
	if isNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	// One byte more than the limit tells a body at the limit from a larger one.
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxGetBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("upload: GET %s: read the body: %w", key, err)
	}
	if len(b) > maxGetBytes {
		return nil, false, fmt.Errorf("upload: GET %s: %w", key, ErrObjectTooLarge)
	}
	return b, true, nil
}

// Delete removes key. A 404 is no error: the object is gone either way. R2
// also answers 404 for a missing bucket, so "no error" does not prove that
// the object existed or that the bucket does: a caller deletes only after a
// PUT of the manifest in the same run succeeded, which proves the bucket.
func (c *Client) Delete(ctx context.Context, key string) error {
	resp, err := c.do(ctx, http.MethodDelete, key, nil, nil)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func isNotFound(err error) bool {
	var se *fetch.StatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}

// do signs and sends one request. The error names the method and the key and
// wraps the fetch error, which holds the URL and the status and never a
// header, so no Authorization value reaches an error or a log.
func (c *Client) do(ctx context.Context, method, key string, body []byte, h http.Header) (*fetch.Response, error) {
	if c.endpoint == nil || c.endpoint.Host == "" {
		return nil, fmt.Errorf("upload: %s %s: the endpoint is not a URL", method, key)
	}
	// The signer encodes the decoded path with canonicalPath. RawPath is set
	// to the same encoding so that Go sends exactly the signed bytes; with it
	// empty Go leaves $ + : @ as they are and the signature would not match.
	u := *c.endpoint
	u.Path = strings.TrimRight(c.endpoint.Path, "/") + "/" + c.bucket + "/" + key
	u.RawPath = canonicalPath(u.Path)

	if h == nil {
		h = http.Header{}
	}
	sum := sha256.Sum256(body)
	// The request is signed once, with the time of the first attempt, and
	// fetch.Send retries it with the same headers. A signature stays valid
	// for 15 minutes on S3 and R2. Normal backoff is a few seconds, but three
	// Retry-After waits of up to 60 s plus the timeouts of each attempt can
	// pass 15 minutes; R2 then answers 403 RequestTimeTooSkewed, fetch does
	// not retry a 403, the upload fails safely and the next run sends again.
	// That is rare enough to keep the retry code out of the signer.
	sign(method, &u, h, hex.EncodeToString(sum[:]), c.creds, region, c.now())

	resp, err := c.fetch.Send(ctx, method, u.String(), body, h)
	if err != nil {
		// These two lines are for the owner who runs with debug logs to see
		// which object a slow or failing upload was on. They hold the method,
		// the key and the status, never a header or a credential.
		slog.Debug("upload: request failed", "method", method, "key", key)
		return nil, fmt.Errorf("upload: %s %s: %w", method, key, err)
	}
	slog.Debug("upload: request done", "method", method, "key", key, "status", resp.Status)
	return resp, nil
}
