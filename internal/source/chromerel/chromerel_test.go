package chromerel

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

func TestASentenceThatSaysAnExploitExistsInTheWildMarksItsCVEs(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"one CVE", "Google is aware that an exploit for CVE-2026-1234 exists in the wild.", []string{"CVE-2026-1234"}},
		{"two CVEs", "Google is aware of reports that exploits for CVE-2026-1001 and CVE-2026-1002 exist in the wild.", []string{"CVE-2026-1001", "CVE-2026-1002"}},
		{"a list of CVEs with no such sentence", "Fixes for CVE-2026-1234 and CVE-2026-5678. Reported by someone.", nil},
		{"the CVE is in another sentence", "Fixes CVE-2026-1234. Google is aware that an exploit exists in the wild.", nil},
		{"a line break ends a sentence", "Fixes CVE-2026-1234\nGoogle is aware that an exploit for CVE-2026-5678 exists in the wild", []string{"CVE-2026-5678"}},
		{"in the wild without exploit", "CVE-2026-1234 was seen in the wild.", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := exploitedCVEs(tc.text); !slices.Equal(got, tc.want) {
				t.Fatalf("exploitedCVEs = %v, want %v", got, tc.want)
			}
		})
	}
}

// The wording of the pages is the real one: Blogger splits the sentence over
// several spans, and one post lists CVEs without any such sentence.
func TestThePostsOfTheTestdataGiveTheKnownCVEs(t *testing.T) {
	tests := []struct {
		file string
		want []string
	}{
		{"wild-march.xml", []string{"CVE-2026-3909", "CVE-2026-3910"}},
		{"wild-september.xml", []string{"CVE-2026-85046"}},
		{"no-exploit.xml", nil},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			got, err := parse(body)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("parse = %v, want %v", got, tc.want)
			}
		})
	}
}

// A list item has no full stop, so the end of its tag must end the sentence:
// the CVE of the first item is not the one that has an exploit.
func TestTwoListItemsAreTwoSentences(t *testing.T) {
	h := "<ul><li>Fixes CVE-2026-1001</li><li>An exploit for CVE-2026-1002 exists in the <b>wild</b></li></ul>"
	got := exploitedCVEs(plainText(h))
	if want := []string{"CVE-2026-1002"}; !slices.Equal(got, want) {
		t.Fatalf("exploitedCVEs = %v, want %v", got, want)
	}
}

type fake struct {
	body []byte
	etag string
}

func setup(t *testing.T, file string) (*source.Env, *fake) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{body: b, etag: `"c1"`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", f.etag)
		if r.Header.Get("If-None-Match") == f.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(f.body)
	}))
	t.Cleanup(srv.Close)
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &source.Env{Store: st, Fetch: fetch.New(fetch.Options{Retries: -1}),
		Cfg: config.Config{Sources: config.SourceURLs{ChromeReleases: srv.URL}},
		Log: slog.New(slog.DiscardHandler)}, f
}

func marked(t *testing.T, st *store.Store) []string {
	t.Helper()
	var out []string
	if err := st.CVEFacts(func(f store.CVEFacts) error {
		if f.GoogleExploited {
			out = append(out, f.CVE)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSyncMarksTheCVEsAndAnUnchangedFeedKeepsThem(t *testing.T) {
	env, _ := setup(t, "wild-march.xml")
	// CVEFacts lists only CVEs that a record or KEV mentions, so KEV lists
	// these two to make them readable.
	kev := map[string]feed.KEVInfo{"CVE-2026-3909": {}, "CVE-2026-3910": {}}
	if err := env.Store.ReplaceKEV(kev); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second run gets a 304
		if _, err := New().Sync(context.Background(), env); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := marked(t, env.Store), []string{"CVE-2026-3909", "CVE-2026-3910"}; !slices.Equal(got, want) {
		t.Fatalf("marked = %v, want %v", got, want)
	}
}
