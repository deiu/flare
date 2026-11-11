package feedsync

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/testfeed"
)

// builtFeed publishes the given seq folders of the test feed to a new folder
// and returns it. The feed seq is the number of folders.
func builtFeed(t *testing.T, seqDirs ...string) string {
	t.Helper()
	out := t.TempDir()
	var dirs []string
	for _, d := range seqDirs {
		dirs = append(dirs, filepath.Join(testfeed.Root(), d))
	}
	testfeed.Build(t, out, dirs...)
	return out
}

func readManifestFile(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, manifestPath))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCheckSaysNewerOnlyForAHigherSeqOfTheSameFeed(t *testing.T) {
	seq1 := builtFeed(t, "seq1")
	seq12 := builtFeed(t, "seq1", "seq2")

	for name, tc := range map[string]struct {
		// setup returns the database and the source that Check reads, and
		// the host when the source is one.
		setup func(t *testing.T) (*edb.DB, Source, *manifestHost)
		want  CheckResult
		// wantErr is true for a check that must fail.
		wantErr bool
		// wantNoValidator is true when the one request must carry no
		// condition.
		wantNoValidator bool
	}{
		"a 304 is not newer": {
			setup: func(t *testing.T) (*edb.DB, Source, *manifestHost) {
				host := newManifestHost(t, seq1)
				host.etag = `"v1"`
				db := openDB(t)
				mustSync(t, db, openHTTP(t, host.srv.URL), "npm")
				return db, openHTTP(t, host.srv.URL), host
			},
			want: CheckResult{NotModified: true, Seq: 1, StoredSeq: 1},
		},
		"a 200 with the same seq is not newer": {
			setup: func(t *testing.T) (*edb.DB, Source, *manifestHost) {
				host := newManifestHost(t, seq1)
				host.etag = `"v1"`
				db := openDB(t)
				mustSync(t, db, openHTTP(t, host.srv.URL), "npm")
				// The host forgets its ETag, so it answers the stored one with
				// the whole manifest.
				host.mu.Lock()
				host.etag = ""
				host.mu.Unlock()
				return db, openHTTP(t, host.srv.URL), host
			},
			want: CheckResult{Seq: 1, StoredSeq: 1},
		},
		"a lower seq is not newer": {
			setup: func(t *testing.T) (*edb.DB, Source, *manifestHost) {
				db := openDB(t)
				mustSync(t, db, folder(t, seq12), "npm")
				host := newManifestHost(t, seq1)
				host.etag = `"v1"`
				return db, openHTTP(t, host.srv.URL), host
			},
			want: CheckResult{Seq: 1, StoredSeq: 2},
		},
		"a higher seq is newer": {
			setup: func(t *testing.T) (*edb.DB, Source, *manifestHost) {
				host := newManifestHost(t, seq1)
				host.etag = `"v1"`
				db := openDB(t)
				mustSync(t, db, openHTTP(t, host.srv.URL), "npm")
				host.mu.Lock()
				host.override, host.etag = readManifestFile(t, seq12), `"v2"`
				host.mu.Unlock()
				return db, openHTTP(t, host.srv.URL), host
			},
			want: CheckResult{Newer: true, Seq: 2, StoredSeq: 1},
		},
		"a folder feed with the same seq is not newer": {
			setup: func(t *testing.T) (*edb.DB, Source, *manifestHost) {
				db := openDB(t)
				mustSync(t, db, folder(t, seq1), "npm")
				return db, folder(t, seq1), nil
			},
			want: CheckResult{Seq: 1, StoredSeq: 1},
		},
		"no stored feed and a verified manifest is newer": {
			setup: func(t *testing.T) (*edb.DB, Source, *manifestHost) {
				host := newManifestHost(t, seq1)
				host.etag = `"v1"`
				return openDB(t), openHTTP(t, host.srv.URL), host
			},
			want:            CheckResult{Newer: true, Seq: 1},
			wantNoValidator: true,
		},
		"no stored feed and a host that fails is an error": {
			setup: func(t *testing.T) (*edb.DB, Source, *manifestHost) {
				srv := httptest.NewServer(http.NotFoundHandler())
				srv.Close()
				return openDB(t), openHTTP(t, srv.URL), nil
			},
			wantErr: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, src, host := tc.setup(t)
			before := 0
			if host != nil {
				before = len(host.requests())
			}
			got, err := Check(context.Background(), db, src, exact(testKey(t)))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Check = %+v, want an error", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Check = %+v, want %+v", got, tc.want)
			}
			if host == nil {
				return
			}
			reqs := host.requests()[before:]
			if len(reqs) != 1 {
				t.Fatalf("the host saw %d manifest requests, want 1", len(reqs))
			}
			if sent := reqs[0].ifNoneMatch != "" || reqs[0].ifModifiedSince != ""; sent && tc.wantNoValidator {
				t.Errorf("the request carried a validator: %+v", reqs[0])
			}
		})
	}
}

func TestCheckRefusesABadSignatureAndAnotherKey(t *testing.T) {
	other, otherPriv := keyPair(t)
	byOther := publishAs(t, otherPriv, 2, nil)

	for name, tc := range map[string]struct {
		trust Trust
		want  error
	}{
		"a manifest of a key that is not trusted is a bad signature":              {trust: exact(testKey(t)), want: ErrBadSignature},
		"a manifest of a trusted key that is not the stored feed is another feed": {trust: exact(other), want: ErrSeqBackward},
	} {
		t.Run(name, func(t *testing.T) {
			db := openDB(t)
			mustSync(t, db, folder(t, builtFeed(t, "seq1")), "npm")
			if _, err := Check(context.Background(), db, folder(t, byOther), tc.trust); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// requestLog serves a feed folder and records the method, path and header
// names of every request.
type requestLog struct {
	srv *httptest.Server

	mu   sync.Mutex
	reqs []loggedRequest
}

type loggedRequest struct {
	method, path string
	header       http.Header
}

func newRequestLog(t *testing.T, dir, etag string) *requestLog {
	t.Helper()
	l := &requestLog{}
	files := http.FileServer(http.Dir(dir))
	l.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		l.reqs = append(l.reqs, loggedRequest{method: r.Method, path: r.URL.Path, header: r.Header.Clone()})
		l.mu.Unlock()
		if r.URL.Path == "/"+manifestPath {
			w.Header().Set("ETag", etag)
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(l.srv.Close)
	return l
}

// take returns the requests so far and forgets them.
func (l *requestLog) take() []loggedRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.reqs
	l.reqs = nil
	return out
}

func TestCheckSendsOnlyTheStoredValidatorToItsLocation(t *testing.T) {
	dir := builtFeed(t, "seq1")
	const etag = `"v1"`
	stored := newRequestLog(t, dir, etag)
	db := openDB(t)
	mustSync(t, db, openHTTP(t, stored.srv.URL), "npm")
	stored.take()

	// The only headers a manifest request may carry: nothing that names the
	// Mac or what is on it (docs/conventions/inventory-stays-on-the-mac.md).
	allowed := []string{"User-Agent", "If-None-Match", "If-Modified-Since", "Accept-Encoding"}
	oneManifestRequest := func(t *testing.T, reqs []loggedRequest) http.Header {
		t.Helper()
		if len(reqs) != 1 || reqs[0].method != http.MethodGet || reqs[0].path != "/"+manifestPath {
			t.Fatalf("requests = %+v, want one GET /%s", reqs, manifestPath)
		}
		for name := range reqs[0].header {
			if !slices.Contains(allowed, name) {
				t.Errorf("the request carried the header %s", name)
			}
		}
		return reqs[0].header
	}

	t.Run("the stored address gets the stored validator", func(t *testing.T) {
		if _, err := Check(context.Background(), db, openHTTP(t, stored.srv.URL), exact(testKey(t))); err != nil {
			t.Fatal(err)
		}
		if h := oneManifestRequest(t, stored.take()); h.Get("If-None-Match") != etag {
			t.Errorf("If-None-Match = %q, want %q", h.Get("If-None-Match"), etag)
		}
	})
	t.Run("another address gets no validator", func(t *testing.T) {
		other := newRequestLog(t, dir, etag)
		if _, err := Check(context.Background(), db, openHTTP(t, other.srv.URL), exact(testKey(t))); err != nil {
			t.Fatal(err)
		}
		h := oneManifestRequest(t, other.take())
		if h.Get("If-None-Match") != "" || h.Get("If-Modified-Since") != "" {
			t.Errorf("the other address got a validator: %v", h)
		}
	})
}

func TestCheckWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	w, err := edb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustSync(t, w, folder(t, builtFeed(t, "seq1")), "npm")
	// An accepted key whose announcer this build no longer trusts: a sync
	// would clear it, and the check must leave it for that sync.
	next, _ := keyPair(t)
	announcer, _ := keyPair(t)
	if err := w.SetAcceptedKey(next, announcer); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := edb.OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	state := func() []any {
		env, v, url, ok, err := db.StoredManifest()
		hash, seq, err2 := db.FeedState()
		checked, hasChecked, err3 := db.FeedChecked()
		key, by, hasKey, err4 := db.AcceptedKey()
		if err := errors.Join(err, err2, err3, err4); err != nil {
			t.Fatal(err)
		}
		return []any{env, v, url, ok, hash, seq, checked.UTC(), hasChecked, []byte(key), []byte(by), hasKey}
	}
	before := state()

	// Not exact, so the stored accepted key is read.
	got, err := Check(context.Background(), db, folder(t, builtFeed(t, "seq1", "seq2")), trustOf(testKey(t)))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Newer {
		t.Errorf("Check = %+v, want Newer", got)
	}
	if after := state(); !reflect.DeepEqual(before, after) {
		t.Errorf("the check changed the database:\nbefore %v\nafter  %v", before, after)
	}
}
