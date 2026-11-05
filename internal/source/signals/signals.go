// Package signals writes one Signal per relevant CVE into the signals shard.
// It downloads nothing and must run after every other source.
package signals

import (
	"context"
	"log/slog"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/severity"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

const name = "signals"

type signalsSource struct{}

// New returns the signals source. Its name, store source and shard are all
// "signals".
func New() source.Source { return signalsSource{} }

func (signalsSource) Name() string { return name }

// Sync writes a Signal for each CVE the store knows facts about and deletes
// the signals of CVEs no longer listed. Stats count only real changes.
func (signalsSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	var stats source.Stats
	seen := map[string]struct{}{}
	err := env.Store.CVEFacts(func(f store.CVEFacts) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		sig := feed.Signal{
			CVE:             f.CVE,
			Severity:        severity.Best(f.CNA, f.ADP, f.NVD),
			KEV:             f.KEV,
			AppleExploited:  f.AppleExploited,
			GoogleExploited: f.GoogleExploited,
			EPSS:            f.EPSS,
			Percentile:      f.Percentile,
		}
		seen[f.CVE] = struct{}{}
		changed, err := env.Store.Put(name, feed.ShardSignals,
			feed.Entry{Op: feed.OpPut, ID: f.CVE, Signal: &sig}, env.Seq)
		if err != nil {
			return err
		}
		if changed {
			stats.Puts++
		}
		return nil
	})
	if err != nil {
		return stats, err
	}
	n, err := env.Store.DeleteMissing(name, feed.ShardSignals, seen, env.Seq)
	stats.Deletes = n
	if err != nil {
		return stats, err
	}
	log.Info("signals sync", "source", name, "cves", len(seen), "puts", stats.Puts, "deletes", stats.Deletes)
	return stats, nil
}
