// Package mappingsrc publishes the product mapping as the mapping shard.
package mappingsrc

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/source"
)

const name = "mapping"

type mappingSource struct{}

// New returns the mapping source. Its name and shard are "mapping".
func New() source.Source { return mappingSource{} }

func (mappingSource) Name() string { return name }

// Sync puts each product of env.Mapping and deletes products no longer listed.
func (mappingSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	var stats source.Stats
	if env.Mapping == nil {
		return stats, fmt.Errorf("mapping: no product mapping loaded")
	}
	seen := map[string]struct{}{}
	for _, p := range env.Mapping.Products() {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		p := p
		seen[p.ID] = struct{}{}
		changed, err := env.Store.Put(name, feed.ShardMapping, feed.Entry{Op: feed.OpPut, ID: p.ID, Product: &p}, env.Seq)
		if err != nil {
			return stats, err
		}
		if changed {
			stats.Puts++
		}
	}
	n, err := env.Store.DeleteMissing(name, feed.ShardMapping, seen, env.Seq)
	stats.Deletes = n
	if err != nil {
		return stats, err
	}
	log.Info("mapping sync", "source", name, "products", len(seen), "puts", stats.Puts, "deletes", stats.Deletes)
	return stats, nil
}
