package nodejs

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

// TestLiveNodeSync runs a full sync against the real security-wg repository
// and nodejs.org, with the default cache folder and a temporary store. Run it
// with FLARE_LIVE=1.
func TestLiveNodeSync(t *testing.T) {
	if os.Getenv("FLARE_LIVE") != "1" {
		t.Skip("set FLARE_LIVE=1 to run against the real Node.js sources")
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
	seq, err := st.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	env := &source.Env{
		Store:   st,
		Fetch:   fetch.New(fetch.Options{Concurrency: cfg.HTTPConcurrency}),
		Cfg:     cfg,
		Seq:     seq,
		Full:    true,
		Log:     slog.Default(),
		Workers: cfg.Workers,
	}
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stats = %+v", stats)
	var recs []feed.Record
	if err := st.All(shard, func(e feed.Entry) error {
		recs = append(recs, *e.Vuln)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(recs) == 0 {
		t.Fatal("no records")
	}
	t.Logf("records = %d", len(recs))
	// Newest files have the highest numeric ID.
	sort.Slice(recs, func(i, j int) bool { return idNum(recs[i].ID) > idNum(recs[j].ID) })
	for _, r := range recs[:min(3, len(recs))] {
		a := r.Affected[0]
		t.Logf("%s %v severity=%s affected=%d fixed=%v", r.ID, r.Aliases, r.Severity.Level, len(a.Versions), a.Action.FixedVersions)
	}
}

func idNum(id string) int {
	n := 0
	for _, c := range id[len(idPrefix):] {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}
