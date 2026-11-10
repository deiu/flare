// Package signals writes the signal shards (kev, epss, severity, their
// Debian and Alpine pairs, and the legacy signals shard while legacy_signals
// is true) from the CVE facts. It downloads nothing and must run after every
// other source.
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
// It writes the shards kev, epss and severity, the four distro signal
// shards, and the shard signals while legacy_signals is true.
func New() source.Source { return signalsSource{} }

func (signalsSource) Name() string { return name }

// Sync writes the parts of a Signal for each CVE the store knows facts about.
// The kev part goes into kev. The epss and severity parts go only to a CVE
// that a record names, and only into the pairs of its homes (R524): the
// general epss and severity when a record of a shard with no distro names
// it, else the -debian pair, the -alpine pair or both (feed.SignalHomes). A
// CVE that only KEV names gets its kev row alone (R522). Sync deletes the
// parts of CVEs that no longer belong in a shard, so a CVE whose homes change
// moves with one put and one delete. While legacy_signals is true it also
// writes the old signals shard, one whole row per CVE, as before. Stats count
// only real changes, summed over every shard written.
func (signalsSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	var stats source.Stats
	// With legacy_signals false the source does not touch the signals shard
	// at all: the pipeline retires it, and a DeleteMissing here would write
	// 86,000 deletes into a shard that is leaving (R383).
	shards := append(slices.Clone(feed.SignalShards), feed.DistroSignalShards...)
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
		put := func(sh string, part feed.Signal) error {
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
			return nil
		}
		if part, ok := feed.SignalPart(feed.ShardKEV, sig); ok {
			if err := put(feed.ShardKEV, part); err != nil {
				return err
			}
		}
		// The homes are nil for a CVE that no record names, so it gets no
		// epss or severity row: nothing can match a score of it (R522). A
		// CVE that only distro records name goes to the pairs of those
		// distros, which only an engine with such an image reads (R524).
		for _, home := range feed.SignalHomes(f.Shards) {
			for _, base := range []string{feed.ShardEPSS, feed.ShardSeverity} {
				sh := feed.SignalShard(base, home)
				if part, ok := feed.SignalPart(sh, sig); ok {
					if err := put(sh, part); err != nil {
						return err
					}
				}
			}
		}
		// The legacy shard keeps its old rule: one whole row per CVE.
		if env.Cfg.LegacySignals {
			if err := put(feed.ShardSignals, sig); err != nil {
				return err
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
