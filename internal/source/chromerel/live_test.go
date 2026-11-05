package chromerel

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

// TestLiveChromeReleasesSync runs a sync against the real blog feed with a
// temporary store. Run it with FLARE_LIVE=1. The newest posts may name no
// exploited CVE; the test then reports that and passes, as long as the feed
// parsed.
func TestLiveChromeReleasesSync(t *testing.T) {
	if os.Getenv("FLARE_LIVE") != "1" {
		t.Skip("set FLARE_LIVE=1 to run against the real Chrome Releases feed")
	}
	cfg, err := config.Load(filepath.Join("..", "..", "..", "pipeline.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env := &source.Env{
		Store: st,
		Fetch: fetch.New(fetch.Options{Concurrency: cfg.HTTPConcurrency}),
		Cfg:   cfg,
		Log:   slog.Default(),
	}
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	// CVEFacts lists only CVEs a record or KEV names, so the page is read a
	// second time to show which CVEs Sync marked.
	resp, err := env.Fetch.Get(context.Background(), cfg.Sources.ChromeReleases, fetch.Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	cves, err := parse(buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(cves) == 0 {
		t.Log("the newest posts name no CVE with an exploit in the wild")
		return
	}
	t.Logf("exploited in the wild: %v", cves)
}
