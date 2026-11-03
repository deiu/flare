package cvelist

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

// TestLiveFullSync runs a full sync against the real CVE List releases with the
// default sources, the default cache folder (so the baseline is reused by
// mapping-candidates) and the mapping in the repository. It downloads about
// 650 MB. Run it with FLARE_LIVE=1.
func TestLiveFullSync(t *testing.T) {
	if os.Getenv("FLARE_LIVE") != "1" {
		t.Skip("set FLARE_LIVE=1 to run against the real CVE List releases")
	}
	cfg, err := config.Load(filepath.Join("..", "..", "..", "pipeline.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapping.Load(filepath.Join("..", "..", "..", "mapping", "products.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seq, err := st.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	env := &source.Env{
		Store:   st,
		Fetch:   fetch.New(fetch.Options{Concurrency: cfg.HTTPConcurrency}),
		Cfg:     cfg,
		Mapping: m,
		Seq:     seq,
		Full:    true,
		Log:     slog.Default(),
		Workers: cfg.Workers,
	}
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stats: %+v", stats)
	for _, shard := range flareShards {
		n := 0
		counts := map[string]int{}
		err := st.All(shard, func(e feed.Entry) error {
			n++
			for _, a := range e.Vuln.Affected {
				counts[a.Package]++
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("shard %s: %d records, per product %v", shard, n, counts)
	}
}
