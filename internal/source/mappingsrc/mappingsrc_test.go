package mappingsrc

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

func writeMapping(t *testing.T, n int, skip string) *mapping.Mapping {
	t.Helper()
	var b strings.Builder
	b.WriteString("products:\n")
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("app%d", i)
		if id == skip {
			continue
		}
		fmt.Fprintf(&b, "  - id: %s\n    kind: macapp\n    name: App %d\n    cve_products:\n      - {vendor: v%d, product: p%d}\n    version_scheme: dotted\n", id, i, i, i)
	}
	path := filepath.Join(t.TempDir(), "products.yaml")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := mapping.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func ids(t *testing.T, st *store.Store) map[string]feed.Product {
	t.Helper()
	out := map[string]feed.Product{}
	if err := st.All(feed.ShardMapping, func(e feed.Entry) error { out[e.ID] = *e.Product; return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMappingShard(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env := &source.Env{Store: st, Mapping: writeMapping(t, 11, ""), Log: slog.New(slog.DiscardHandler)}
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(t, st); len(got) != 11 || stats.Puts != 11 {
		t.Fatalf("stored %d, puts %d, want 11", len(got), stats.Puts)
	}
	stats, err = New().Sync(context.Background(), env)
	if err != nil || stats.Puts != 0 || stats.Deletes != 0 {
		t.Fatalf("rerun: %+v %v", stats, err)
	}
	env.Mapping = writeMapping(t, 11, "app7")
	stats, err = New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	got := ids(t, st)
	if _, ok := got["app7"]; ok || len(got) != 10 || stats.Deletes != 1 {
		t.Fatalf("after removal: %d entries, deletes %d", len(got), stats.Deletes)
	}
}
