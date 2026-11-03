package epss

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/source/kev"
	"github.com/deiu/flare/internal/store"
)

// TestLiveKEVAndEPSS loads the real KEV catalog and EPSS file into a temporary
// store. Run it with FLARE_LIVE=1.
func TestLiveKEVAndEPSS(t *testing.T) {
	if os.Getenv("FLARE_LIVE") != "1" {
		t.Skip("set FLARE_LIVE=1 to run against the real KEV and EPSS feeds")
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
	var warned int
	env := &source.Env{Store: st, Fetch: fetch.New(fetch.Options{Concurrency: cfg.HTTPConcurrency}),
		Cfg: cfg, Log: slog.Default(), Workers: cfg.Workers}
	if env.Seq, err = st.BeginRun(); err != nil {
		t.Fatal(err)
	}
	if _, err := kev.New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	warned = stats.Warnings
	nKEV := 0
	if err := st.CVEFacts(func(f store.CVEFacts) error {
		if f.KEV != nil {
			nKEV++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The store has no row counter: parse the file once more to count rows.
	resp, err := env.Fetch.Get(context.Background(), cfg.Sources.EPSS, fetch.Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rows, bad, _, err := parse(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("KEV entries=%d; EPSS rows=%d (skipped %d); EPSS warnings=%d; EPSS load time=%v", nKEV, len(rows), bad, warned, took)
	if nKEV == 0 || len(rows) == 0 {
		t.Fatal("a feed gave no entries")
	}
}
