package upload

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The fake S3 server below stands in for a bucket in the tests of this
// package. It does not check the signature: the signer has its own vectors,
// and a fake that used the signer's code would only test the signer against
// itself. It checks only what a bucket needs to see on every request.

const (
	fakeAccessKeyID     = "AKIDTEST"
	fakeSecretAccessKey = "test-secret-0123"
	fakeBucket          = "feed-bucket"
)

type fakeObject struct {
	Body   []byte
	Header http.Header // the headers of the PUT
	ETag   string      // the quoted MD5 hex of Body
}

type fakeRequest struct {
	Method string
	Key    string
	Header http.Header
	URI    string // the request target as it came on the wire
	Status int    // what the fake answered
}

// fakeS3 is a path style S3 bucket in memory. DropMeta is set before the
// first request; the methods are safe for concurrent use.
type fakeS3 struct {
	srv *httptest.Server

	// OnPut, when set, is called with the key of each PUT before the fake
	// handles it, without the fake's lock held, so it may block. A status
	// other than 0 that it returns is the answer, and the PUT stores nothing.
	// Set before the first request.
	OnPut func(key string) int

	// DropMeta makes the fake forget every x-amz-meta-* header of a PUT, as
	// R2 may do.
	DropMeta bool

	mu       sync.Mutex
	objects  map[string]fakeObject
	requests []fakeRequest
	failures map[int]int // 1 based request number to the status to answer
}

func newFakeS3(t *testing.T) *fakeS3 {
	t.Helper()
	f := &fakeS3{objects: map[string]fakeObject{}, failures: map[int]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// URL is the endpoint to give to NewClient.
func (f *fakeS3) URL() string { return f.srv.URL }

// FailRequest makes the nth request (counted from 1, over all methods and
// retries) answer with status and keep no state.
func (f *fakeS3) FailRequest(n, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[n] = status
}

// Object returns the stored object of key.
func (f *fakeS3) Object(key string) (fakeObject, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.objects[key]
	return o, ok
}

// SetETag replaces the ETag of a stored object, for the tests of an ETag that
// is not the MD5 of the bytes (a multipart upload) or has other letter case.
func (f *fakeS3) SetETag(key, etag string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.objects[key]
	o.ETag = etag
	f.objects[key] = o
}

// Seed stores an object without a request, with the headers of a PUT.
func (f *fakeS3) Seed(key string, body []byte, hdr http.Header) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.store(key, body, hdr)
}

// Requests returns the method, key and answer of every request so far.
func (f *fakeS3) Requests() []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeRequest(nil), f.requests...)
}

// Count returns how many requests used the method ("" counts all).
func (f *fakeS3) Count(method string) int {
	n := 0
	for _, r := range f.Requests() {
		if method == "" || r.Method == method {
			n++
		}
	}
	return n
}

func (f *fakeS3) store(key string, body []byte, hdr http.Header) {
	kept := http.Header{}
	for k, vs := range hdr {
		if f.DropMeta && strings.HasPrefix(strings.ToLower(k), "x-amz-meta-") {
			continue
		}
		kept[k] = append([]string(nil), vs...)
	}
	sum := md5.Sum(body)
	f.objects[key] = fakeObject{Body: append([]byte(nil), body...), Header: kept, ETag: `"` + hex.EncodeToString(sum[:]) + `"`}
}

func (f *fakeS3) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := strings.TrimPrefix(r.URL.Path, "/"+fakeBucket+"/")

	override := 0
	if r.Method == http.MethodPut && f.OnPut != nil {
		override = f.OnPut(key)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	status := f.answer(w, r, key, body, override)
	f.requests = append(f.requests, fakeRequest{Method: r.Method, Key: key, Header: r.Header.Clone(), URI: r.RequestURI, Status: status})
}

// answer writes the response and returns its status. The caller holds f.mu.
func (f *fakeS3) answer(w http.ResponseWriter, r *http.Request, key string, body []byte, override int) int {
	reply := func(status int) int { w.WriteHeader(status); return status }

	if status, ok := f.failures[len(f.requests)+1]; ok {
		return reply(status)
	}
	if override != 0 {
		return reply(override)
	}
	if !strings.HasPrefix(r.URL.Path, "/"+fakeBucket+"/") {
		return reply(http.StatusNotFound)
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential="+fakeAccessKeyID+"/") ||
		r.Header.Get("X-Amz-Date") == "" {
		return reply(http.StatusForbidden)
	}
	sum := sha256.Sum256(body)
	if r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) {
		return reply(http.StatusBadRequest)
	}

	switch r.Method {
	case http.MethodPut:
		f.store(key, body, r.Header)
		w.Header().Set("ETag", f.objects[key].ETag)
		return reply(http.StatusOK)
	case http.MethodGet, http.MethodHead:
		o, ok := f.objects[key]
		if !ok {
			return reply(http.StatusNotFound)
		}
		for k, vs := range o.Header {
			if strings.HasPrefix(strings.ToLower(k), "x-amz-meta-") {
				w.Header()[k] = vs
			}
		}
		w.Header().Set("ETag", o.ETag)
		w.Header().Set("Content-Length", strconv.Itoa(len(o.Body)))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(o.Body)
		}
		return http.StatusOK
	case http.MethodDelete:
		// S3 answers 204 whether or not the key was there.
		delete(f.objects, key)
		return reply(http.StatusNoContent)
	}
	return reply(http.StatusMethodNotAllowed)
}
