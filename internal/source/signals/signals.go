// Package signals writes the signal shards (kev, epss, severity, and the
// legacy signals shard while legacy_signals is true) from the CVE facts.
// It downloads nothing and must run after every other source.
package signals

import (
	"context"
	"log/slog"
	"slices"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/severity"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

const name = "signals"

type signalsSource struct{}

// New returns the signals source. Its name and store source are "signals".
// It writes the shards kev, epss and severity, and the shard signals while
// legacy_signals is true.
func New() source.Source { return signalsSource{} }

func (signalsSource) Name() string { return name }

// Sync writes the parts of a Signal for each CVE the store knows facts about
// into the kev, epss and severity shards, and deletes the parts of CVEs that
// no longer have data for a shard. While legacy_signals is true it also
// writes the old signals shard, whole, as before. Stats count only real
// changes, summed over every shard written.
func (signalsSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	var stats source.Stats
	// With legacy_signals false the source does not touch the signals shard
	// at all: the pipeline retires it, and a DeleteMissing here would write
	// 86,000 deletes into a shard that is leaving (R383).
	shards := slices.Clone(feed.SignalShards)
	if env.Cfg.LegacySignals {
		shards = append(shards, feed.ShardSignals)
	}
	seen := make(map[string]map[string]struct{}, len(shards))
	for _, sh := range shards {
		seen[sh] = map[string]struct{}{}
	}
	// The IDs that kev holds before this run, read before the first write, so
	// that a CVE with no row now and one after it is a new KEV entry (R384).
	// About 1,500 rows.
	kevBefore, err := env.Store.IDs(name, feed.ShardKEV)
	if err != nil {
		return stats, err
	}
	var entered []string
	cves := 0
	err = env.Store.CVEFacts(func(f store.CVEFacts) error {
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
		cves++
		for _, sh := range shards {
			part := sig
			// A CVE that no record names gets only its kev row: nothing can
			// match an EPSS score or a severity of it (R522). The legacy
			// shard keeps its old rule.
			if len(f.Shards) == 0 && sh != feed.ShardKEV && sh != feed.ShardSignals {
				continue
			}
			if sh != feed.ShardSignals {
				p, ok := feed.SignalPart(sh, sig)
				if !ok {
					continue
				}
				part = p
			}
			seen[sh][f.CVE] = struct{}{}
			changed, err := env.Store.Put(name, sh,
				feed.Entry{Op: feed.OpPut, ID: f.CVE, Signal: &part}, env.Seq)
			if err != nil {
				return err
			}
			if changed {
				stats.Puts++
			}
			if _, had := kevBefore[f.CVE]; sh == feed.ShardKEV && changed && !had {
				entered = append(entered, f.CVE)
			}
		}
		return nil
	})
	// The entries are stored even when the loop failed, because the kev rows
	// already written stay and the changelog should name them. A failure here
	// only costs a line in a file for people, so it does not fail the source
	// (R385).
	if aerr := env.Store.AddKEVEntered(env.Seq, entered); aerr != nil {
		log.Warn("new KEV entries not recorded for the changelog", "source", name, "error", aerr)
	}
	if err != nil {
		return stats, err
	}
	for _, sh := range shards {
		n, err := env.Store.DeleteMissing(name, sh, seen[sh], env.Seq)
		stats.Deletes += n
		if err != nil {
			return stats, err
		}
	}
	log.Info("signals sync", "source", name, "cves", cves, "puts", stats.Puts, "deletes", stats.Deletes)
	return stats, nil
}
