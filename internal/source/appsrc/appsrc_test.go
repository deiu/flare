package appsrc

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/appguide"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

// appsFile writes the two defaults and the apps app1..appN, except skip.
func appsFile(t *testing.T, n int, skip string) *appguide.Guides {
	t.Helper()
	var b strings.Builder
	b.WriteString("apps:\n" +
		"  - {id: default, name: App, update_steps: [\"Open {name}.\"]}\n" +
		"  - {id: default-relaunch, name: App, update_steps: [\"Quit {name}.\"]}\n")
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("app%d", i)
		if id == skip {
			continue
		}
		fmt.Fprintf(&b, "  - {id: %s, name: App %d, bundle_ids: [com.example.%s], description: An app., updates: self, update_steps: [\"Open {name}.\"]}\n", id, i, id)
	}
	g, err := appguide.Parse([]byte(b.String()), "test")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestAppsShardPutsChangedEntriesAndDeletesRemovedOnes(t *testing.T) {
	st := openStore(t)
	env := &source.Env{Store: st, Apps: appsFile(t, 3, ""), Log: slog.New(slog.DiscardHandler)}
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]feed.AppGuide{}
	read := func() {
		got = map[string]feed.AppGuide{}
		if err := st.All(feed.ShardApps, func(e feed.Entry) error { got[e.ID] = *e.App; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if len(got) != 5 || stats.Puts != 5 {
		t.Fatalf("stored %d, puts %d, want 5", len(got), stats.Puts)
	}
	stats, err = New().Sync(context.Background(), env)
	if err != nil || stats.Puts != 0 || stats.Deletes != 0 {
		t.Fatalf("rerun: %+v %v", stats, err)
	}
	env.Apps = appsFile(t, 3, "app2")
	stats, err = New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	read()
	if _, ok := got["app2"]; ok || len(got) != 4 || stats.Deletes != 1 {
		t.Fatalf("after removal: %d entries, deletes %d", len(got), stats.Deletes)
	}
}

func TestTheAppsSourceWarnsForAMacAppWithNoEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "products.yaml")
	body := "products:\n" +
		"  - id: app1\n    kind: macapp\n    name: App 1\n    bundle_ids: [com.example.app1]\n    cve_products:\n      - {vendor: v, product: p}\n    version_scheme: dotted\n" +
		"  - id: lonely\n    kind: macapp\n    name: Lonely\n    bundle_ids: [com.example.lonely]\n    cve_products:\n      - {vendor: v, product: q}\n    version_scheme: dotted\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := mapping.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	env := &source.Env{Store: openStore(t), Apps: appsFile(t, 1, ""), Mapping: m, Log: slog.New(slog.DiscardHandler)}
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatalf("a warning must not fail the sync: %v", err)
	}
	if stats.Warnings != 1 {
		t.Fatalf("Warnings = %d, want 1", stats.Warnings)
	}
}
