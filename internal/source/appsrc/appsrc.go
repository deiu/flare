// Package appsrc publishes the app guidance as the apps shard.
package appsrc

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/deiu/flare/internal/appguide"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/source"
)

const name = "apps"

type appsSource struct{}

// New returns the apps source. Its name and shard are "apps".
func New() source.Source { return appsSource{} }

func (appsSource) Name() string { return name }

// Sync puts each entry of env.Apps and deletes entries no longer listed. A
// Mac app of the mapping that no entry names is only a warning: it gets the
// default steps, so the shard stays usable (R503, spec 5.2).
func (appsSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	var stats source.Stats
	if env.Apps == nil {
		return stats, fmt.Errorf("apps: no app guidance loaded")
	}
	seen := map[string]struct{}{}
	for _, g := range env.Apps.Entries() {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		g := g
		seen[g.ID] = struct{}{}
		changed, err := env.Store.Put(name, feed.ShardApps, feed.Entry{Op: feed.OpPut, ID: g.ID, App: &g}, env.Seq)
		if err != nil {
			return stats, err
		}
		if changed {
			stats.Puts++
		}
	}
	n, err := env.Store.DeleteMissing(name, feed.ShardApps, seen, env.Seq)
	stats.Deletes = n
	if err != nil {
		return stats, err
	}
	if env.Mapping != nil {
		for _, id := range appguide.Uncovered(env.Apps, env.Mapping.Products()) {
			log.Warn("a Mac app of the mapping has no app guidance entry", "source", name, "product", id)
			stats.Warnings++
		}
	}
	log.Info("apps sync", "source", name, "entries", len(seen), "puts", stats.Puts, "deletes", stats.Deletes)
	return stats, nil
}
