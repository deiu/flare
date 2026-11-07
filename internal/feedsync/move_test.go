package feedsync

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
)

// relocated says that its folder is at another address, so a test can have an
// https feed with no TLS server.
type relocated struct {
	Source
	loc string
}

func (r relocated) Location() string { return r.loc }

func TestASignedMoveIsFollowedOnce(t *testing.T) {
	pub, priv := keyPair(t)
	_, otherPriv := keyPair(t)
	tr := trustOf(pub)

	tests := []struct {
		name string
		// movedTo is the moved_to that host A signs; nil means the address of B.
		movedTo func(a, b string) string
		// bSeq and bPriv make the manifest of B (default seq 6, the trusted key).
		bSeq  int64
		bPriv ed25519.PrivateKey
		bEdit func(*feed.Manifest)
		bDown bool
		pre   func(t *testing.T, db *edb.DB, a, b string)
		aAs   string // A is read as a folder at this https address
		aDir  bool   // A is a folder, not an HTTP host
		fixed bool

		wantMoved bool
		wantNote  bool // one line in Notes
		wantInfo  bool
	}{
		{name: "a signed move is followed and stored in the same run", wantMoved: true},
		{name: "a folder feed moves to http", aDir: true, wantMoved: true},
		{name: "the address that the feed already has is no move",
			movedTo: func(a, b string) string { return strings.ToUpper(a[:4]) + a[4:] + "/" }},
		{name: "a refused address is a note and no move", movedTo: func(a, b string) string { return b + "/?x=1" }, wantNote: true},
		{name: "https to http is refused", aAs: "https://feed.example.org/f", wantNote: true},
		{name: "a move to an address that the feed left is a loop",
			pre: func(t *testing.T, db *edb.DB, a, b string) {
				if err := db.SetMovedURL("http://elsewhere.example.org", b+"/"); err != nil {
					t.Fatal(err)
				}
			},
			wantNote: true},
		{name: "a host that is down leaves the feed where it is", bDown: true, wantNote: true},
		{name: "a manifest of an untrusted key is not stored", bPriv: otherPriv, wantNote: true},
		{name: "a lower seq than the stored one is not stored", bSeq: 2, wantNote: true,
			pre: func(t *testing.T, db *edb.DB, a, b string) {
				if err := syncWith(t, db, publishAs(t, priv, 5, nil), tr); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "a lower seq than the manifest that named the move is not stored", bSeq: 5, wantNote: true},
		{name: "a second move in the new manifest waits for the next run",
			bEdit:     func(m *feed.Manifest) { m.MovedTo = "http://third.example.org" },
			wantMoved: true},
		{name: "--feed neither follows nor stores", fixed: true, wantInfo: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bDir := t.TempDir()
			bHost := newManifestHost(t, bDir)
			b := bHost.srv.URL
			seq := tc.bSeq
			if seq == 0 {
				seq = 6
			}
			key := priv
			if tc.bPriv != nil {
				key = tc.bPriv
			}
			feedAt(t, bDir, key, seq, tc.bEdit)
			if tc.bDown {
				bHost.srv.Close()
			}

			// A is made first, empty, so that its own address is known when
			// its manifest is signed.
			aDir := t.TempDir()
			a := aDir
			open := Open
			switch {
			case tc.aAs != "":
				a = tc.aAs
				open = func(u string) (Source, error) {
					if u == tc.aAs {
						return relocated{Source: folder(t, aDir), loc: tc.aAs}, nil
					}
					return Open(u)
				}
			case !tc.aDir:
				a = newManifestHost(t, aDir).srv.URL
			}
			movedTo := b
			if tc.movedTo != nil {
				movedTo = tc.movedTo(a, b)
			}
			feedAt(t, aDir, priv, 6, func(m *feed.Manifest) { m.MovedTo = movedTo })

			db := openDB(t)
			if tc.pre != nil {
				tc.pre(t, db, a, b)
			}
			beforeURL, beforeOK, err := db.MovedURL()
			if err != nil {
				t.Fatal(err)
			}

			res, err := SyncFeed(context.Background(), db, FeedAddress{URL: a, Fixed: tc.fixed}, open, tr, []string{"npm"}, t.TempDir(), testAt)
			if err != nil {
				t.Fatalf("SyncFeed: %v", err)
			}

			if res.Moved != tc.wantMoved {
				t.Errorf("Moved = %v, want %v", res.Moved, tc.wantMoved)
			}
			wantURL, wantSeq := a, int64(6)
			if tc.wantMoved {
				wantURL, wantSeq = b, seq
			}
			if res.URL != wantURL || res.Seq != wantSeq {
				t.Errorf("URL, Seq = %q, %d, want %q, %d", res.URL, res.Seq, wantURL, wantSeq)
			}
			if len(res.Applied) == 0 && tc.pre == nil {
				t.Errorf("Applied = %v, want the shards of the host that was used", res.Applied)
			}
			stored, ok, err := db.MovedURL()
			if err != nil {
				t.Fatal(err)
			}
			wantStored, wantOK := beforeURL, beforeOK
			if tc.wantMoved {
				wantStored, wantOK = b, true
			}
			if stored != wantStored || ok != wantOK {
				t.Errorf("stored move = %q, %v, want %q, %v", stored, ok, wantStored, wantOK)
			}
			if tc.wantMoved {
				if from, err := db.MovedFrom(); err != nil || !slices.Equal(from, []string{a}) {
					t.Errorf("MovedFrom = %v, %v, want [%s]", from, err, a)
				}
			}
			if wantNotes := map[bool]int{false: 0, true: 1}[tc.wantNote]; len(res.Notes) != wantNotes {
				t.Errorf("Notes = %q, want %d", res.Notes, wantNotes)
			}
			// A target with a lower seq is refused, not "not newer": only the
			// host being read may be an older cache copy (R394).
			if tc.bSeq != 0 && !strings.Contains(strings.Join(res.Notes, "\n"), ErrMoveTargetOlder.Error()) {
				t.Errorf("Notes = %q, want the refusal %q for a lower seq at the target", res.Notes, ErrMoveTargetOlder)
			}
			if tc.wantInfo != (len(res.Info) == 1 && strings.Contains(res.Info[0], "--feed")) || (!tc.wantInfo && len(res.Info) != 0) {
				t.Errorf("Info = %q, want a --feed line: %v", res.Info, tc.wantInfo)
			}
		})
	}
}

func TestAMoveSendsNoValidatorOfTheOldHost(t *testing.T) {
	pub, priv := keyPair(t)
	aDir, bDir := t.TempDir(), t.TempDir()
	a, b := newManifestHost(t, aDir), newManifestHost(t, bDir)
	a.etag, b.etag = `"a1"`, `"a1"`
	feedAt(t, aDir, priv, 5, nil)
	feedAt(t, bDir, priv, 6, nil)
	db := openDB(t)
	open := func(u string) (Source, error) { return Open(u) }
	do := func() Result {
		t.Helper()
		res, err := SyncFeed(context.Background(), db, FeedAddress{URL: a.srv.URL}, open, trustOf(pub), []string{"npm"}, t.TempDir(), testAt)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	do()
	// A now moves; its manifest changed, so its ETag changed too.
	moved := publishAs(t, priv, 6, func(m *feed.Manifest) { m.MovedTo = b.srv.URL })
	env, err := os.ReadFile(filepath.Join(moved, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.override, a.etag = env, `"a2"`
	if res := do(); !res.Moved {
		t.Fatalf("Moved = false, notes %q", res.Notes)
	}
	reqs := b.requests()
	if len(reqs) == 0 || reqs[0].ifNoneMatch != "" || reqs[0].ifModifiedSince != "" {
		t.Errorf("the first request to the new host = %+v, want no condition", reqs)
	}
}

func TestAMoveToAHostThatRedirectsIsRefused(t *testing.T) {
	pub, priv := keyPair(t)
	other := newManifestHost(t, publishAs(t, priv, 6, nil))
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.srv.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(redirecting.Close)
	aDir := t.TempDir()
	a := newManifestHost(t, aDir)
	feedAt(t, aDir, priv, 6, func(m *feed.Manifest) { m.MovedTo = redirecting.URL })

	db := openDB(t)
	res, err := SyncFeed(context.Background(), db, FeedAddress{URL: a.srv.URL}, Open, trustOf(pub), []string{"npm"}, t.TempDir(), testAt)
	if err != nil {
		t.Fatal(err)
	}
	if res.Moved || len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "could not read it there") {
		t.Errorf("Moved = %v, Notes = %q, want a could-not-read note", res.Moved, res.Notes)
	}
	if got := other.requests(); len(got) != 0 {
		t.Errorf("the host behind the redirect saw %d requests, want 0", len(got))
	}
	if _, ok, _ := db.MovedURL(); ok {
		t.Error("a redirect stored a move")
	}
}

func TestCheckTargetGivesTheReasonOfEachRefusal(t *testing.T) {
	tests := []struct {
		name    string
		to      string
		current string
		left    []string
		want    moveReason
	}{
		{"a good https address", "https://feed.example.org/f", "https://old.example.org", nil, reasonNone},
		{"http from a folder", "http://127.0.0.1:8788", "/some/folder", nil, reasonNone},
		{"http from http", "http://127.0.0.1:8788", "http://127.0.0.1:8787", nil, reasonNone},
		{"a bad URL", "http://[::1", "https://old.example.org", nil, reasonBadURL},
		{"no host", "http:///feed", "https://old.example.org", nil, reasonNoHost},
		{"a user name", "https://me:pw@feed.example.org", "https://old.example.org", nil, reasonUser},
		{"a query", "https://feed.example.org/?x=1", "https://old.example.org", nil, reasonQuery},
		{"an empty query", "https://feed.example.org/?", "https://old.example.org", nil, reasonQuery},
		{"a fragment", "https://feed.example.org/#x", "https://old.example.org", nil, reasonFragment},
		{"a file URL", "file:///tmp/feed", "https://old.example.org", nil, reasonLocal},
		{"a path", "/tmp/feed", "https://old.example.org", nil, reasonLocal},
		{"another scheme", "ftp://feed.example.org/f", "https://old.example.org", nil, reasonScheme},
		{"https to http", "http://feed.example.org", "https://old.example.org", nil, reasonTLS},
		{"an address that the feed left", "https://left.example.org/", "https://old.example.org", []string{"https://left.example.org"}, reasonLoop},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, got := checkTarget(tc.to, tc.current, tc.left); got != tc.want {
				t.Errorf("reason = %q, want %q", got, tc.want)
			}
		})
	}
}
