package sofa

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

// TestLiveSOFASync runs a sync against the real SOFA feeds with a temporary
// cache folder and store. Run it with FLARE_LIVE=1.
func TestLiveSOFASync(t *testing.T) {
	if os.Getenv("FLARE_LIVE") != "1" {
		t.Skip("set FLARE_LIVE=1 to run against the real SOFA feeds")
	}
	cfg, err := config.Load(filepath.Join("..", "..", "..", "pipeline.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.CacheDir = t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env := &source.Env{
		Store:   st,
		Fetch:   fetch.New(fetch.Options{Concurrency: cfg.HTTPConcurrency}),
		Cfg:     cfg,
		Log:     slog.Default(),
		Workers: cfg.Workers,
	}
	for run := 1; run <= 2; run++ { // the second run uses the cached bodies on 304
		seq, err := st.BeginRun()
		if err != nil {
			t.Fatal(err)
		}
		env.Seq = seq
		stats, err := New().Sync(context.Background(), env)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("run %d stats = %+v", run, stats)
	}
	counts := map[string]int{}
	if err := st.All(shard, func(e feed.Entry) error {
		counts[strings.SplitN(e.ID, "-", 3)[1]]++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	n := 0
	if err := st.CVEFacts(func(f store.CVEFacts) error {
		if f.AppleExploited {
			n++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("records: macOS=%d Safari=%d; exploited CVEs=%d", counts["macOS"], counts["Safari"], n)
	if counts["macOS"] == 0 || counts["Safari"] == 0 || n == 0 {
		t.Fatal("a feed gave no records or no exploited CVEs")
	}
}
