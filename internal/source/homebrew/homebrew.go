// Package homebrew syncs Homebrew's advisory database, a Git repository of
// OSV JSON files under advisories/.
package homebrew

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/actions"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/osvjson"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/source/gitsync"
)

const (
	name   = "homebrew"
	subdir = "advisories"
	base   = "Homebrew"

	// Cursor values in the source state. A run that stops between the Git
	// update and the last write leaves stateDirty, and the next run starts
	// from a new clone, because the clone is already ahead of the store.
	stateDirty  = "applying"
	stateSynced = "synced"
)

type homebrewSource struct{}

// New returns the Homebrew advisory source. Its name, and its store shard, is
// "homebrew".
func New() source.Source { return homebrewSource{} }

func (homebrewSource) Name() string { return name }

// result is the outcome of decoding one advisory file.
type result struct {
	id   string // ID of the record; for a bad file, the file name without ".json"
	recs map[string]feed.Record
	warn []string
	bad  bool // the file could not be decoded; keep the stored copy
}

type run struct {
	env   *source.Env
	log   *slog.Logger
	stats source.Stats
}

// Sync updates the clone and applies the changed files to the store. A Git or
// network error returns an error and leaves the store and state unchanged.
func (homebrewSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	start := time.Now()
	r := &run{env: env, log: log}
	st, err := env.Store.SourceState(name)
	if err != nil {
		return source.Stats{}, err
	}
	dir := filepath.Join(env.Cfg.CacheDir, "git", "homebrew-advisories")
	// Mark the run before Git moves the clone. A run that stops anywhere
	// after this leaves the marker, and the next run starts from a new clone.
	// A Git error restores the previous state.
	prev := st
	forceClone := env.Full || st.Cursor != stateSynced
	st.Cursor = stateDirty
	if err := env.Store.SetSourceState(name, st); err != nil {
		return source.Stats{}, err
	}
	fail := func(err error) (source.Stats, error) {
		if rerr := env.Store.SetSourceState(name, prev); rerr != nil {
			err = errors.Join(err, rerr)
		}
		return source.Stats{}, fmt.Errorf("%s: %w", name, err)
	}
	if forceClone {
		if err := os.RemoveAll(dir); err != nil {
			return fail(err)
		}
	}
	ch, err := gitsync.Sync(ctx, env.Cfg.Sources.HomebrewGit, dir, subdir)
	if err != nil {
		return fail(err)
	}
	if err := r.apply(ctx, dir, ch); err != nil {
		return r.stats, fmt.Errorf("%s: %w", name, err)
	}
	st.Cursor = stateSynced
	if err := env.Store.SetSourceState(name, st); err != nil {
		return r.stats, err
	}
	mode := "incremental"
	if ch.Full {
		mode = "full"
	}
	log.Info("homebrew sync", "mode", mode, "changed", len(ch.Changed), "deleted", len(ch.Deleted),
		"puts", r.stats.Puts, "deletes", r.stats.Deletes, "warnings", r.stats.Warnings, "duration", time.Since(start))
	return r.stats, nil
}

func (r *run) warn(msg string) {
	r.stats.Warnings++
	r.log.Warn(msg, "source", name)
}

func (r *run) apply(ctx context.Context, dir string, ch gitsync.Changes) error {
	seen := map[string]map[string]struct{}{}
	keep := map[string]struct{}{} // IDs of files that did not parse
	var shards []string
	var err error
	if !ch.Full {
		if shards, err = r.env.Store.ShardsOf(name); err != nil {
			return err
		}
	}
	err = source.Consume(ctx, r.env.Workers, ch.Changed,
		func(_ context.Context, rel string) (result, error) {
			return decodeFile(dir, rel)
		}, func(res result) error {
			for _, w := range res.warn {
				r.warn(w)
			}
			if res.bad {
				keep[res.id] = struct{}{}
				return nil
			}
			for shard, rec := range res.recs {
				if seen[shard] == nil {
					seen[shard] = map[string]struct{}{}
				}
				seen[shard][res.id] = struct{}{}
				if err := r.put(shard, res.id, rec); err != nil {
					return err
				}
			}
			if ch.Full {
				return nil // the sweep removes stale copies
			}
			for _, shard := range shards {
				if _, ok := res.recs[shard]; !ok {
					if err := r.del(shard, res.id); err != nil {
						return err
					}
				}
			}
			return nil
		})
	if err != nil {
		return err
	}
	if ch.Full {
		return r.sweep(seen, keep)
	}
	for _, rel := range ch.Deleted {
		id := strings.TrimSuffix(path.Base(rel), ".json")
		if seenAnywhere(seen, id) {
			continue // a moved file: the new copy was stored above
		}
		for _, shard := range shards {
			if err := r.del(shard, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func seenAnywhere(seen map[string]map[string]struct{}, id string) bool {
	for _, ids := range seen {
		if _, ok := ids[id]; ok {
			return true
		}
	}
	return false
}

func (r *run) sweep(seen map[string]map[string]struct{}, keep map[string]struct{}) error {
	shards, err := r.env.Store.ShardsOf(name)
	if err != nil {
		return err
	}
	for _, shard := range shards {
		if seen[shard] == nil {
			seen[shard] = map[string]struct{}{}
		}
	}
	for shard, ids := range seen {
		for id := range keep {
			ids[id] = struct{}{} // keep stored copies through the sweep
		}
		n, err := r.env.Store.DeleteMissing(name, shard, ids, r.env.Seq)
		if err != nil {
			return err
		}
		r.stats.Deletes += n
	}
	return nil
}

func (r *run) put(shard, id string, rec feed.Record) error {
	changed, err := r.env.Store.Put(name, shard, feed.Entry{Op: feed.OpPut, ID: id, Vuln: &rec}, r.env.Seq)
	if changed {
		r.stats.Puts++
	}
	return err
}

func (r *run) del(shard, id string) error {
	deleted, err := r.env.Store.Delete(name, shard, id, r.env.Seq)
	if deleted {
		r.stats.Deletes++
	}
	return err
}

// decodeFile reads and converts one advisory file. A file that cannot be read
// is an error; one that cannot be decoded is a bad record.
func decodeFile(dir, rel string) (result, error) {
	fileID := strings.TrimSuffix(path.Base(rel), ".json")
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return result{}, err
	}
	v, err := osvjson.Parse(b)
	if err != nil {
		return result{id: fileID, bad: true, warn: []string{fmt.Sprintf("bad record %s: %v", fileID, err)}}, nil
	}
	if v.ID == "" {
		return result{id: fileID, bad: true, warn: []string{fmt.Sprintf("bad record %s: no id", fileID)}}, nil
	}
	if v.Withdrawn != nil {
		return result{id: v.ID}, nil
	}
	recs, warns := osvjson.Convert(v, base)
	hints := confidenceHints(v)
	fixes := fixStrings(v)
	for shard, rec := range recs {
		rec.ConfidenceHints = hints
		rec.Affected = useFixStrings(rec, fixes[shard])
		recs[shard] = rec
	}
	return result{id: v.ID, recs: recs, warn: warns}, nil
}

// ecosystemSpecific is the part of affected[].ecosystem_specific Flare reads.
type ecosystemSpecific struct {
	Fix        *string `json:"fix"`
	RangeState string  `json:"range_state"`
}

func parseEcosystemSpecific(raw json.RawMessage) ecosystemSpecific {
	var es ecosystemSpecific
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &es) // a malformed block gives no hints
	}
	return es
}

// confidenceHints returns the hints for a record: the record-level
// database_specific.confidence when it is not "high", then each affected
// entry's range_state when it is neither "affected" nor "fixed". Hints are deduplicated.
func confidenceHints(v osvjson.Vuln) []string {
	var hints []string
	add := func(h string) {
		if !slices.Contains(hints, h) {
			hints = append(hints, h)
		}
	}
	var ds struct {
		Confidence string `json:"confidence"`
	}
	if len(v.DatabaseSpecific) > 0 {
		_ = json.Unmarshal(v.DatabaseSpecific, &ds)
	}
	if ds.Confidence != "" && ds.Confidence != "high" {
		add("homebrew_confidence_" + ds.Confidence)
	}
	for _, a := range v.Affected {
		if !isHomebrew(a) {
			continue
		}
		if rs := parseEcosystemSpecific(a.EcosystemSpecific).RangeState; rs != "" && rs != "affected" && rs != "fixed" {
			add("homebrew_range_" + rs)
		}
	}
	return hints
}

func isHomebrew(a osvjson.Affected) bool {
	b, _, _ := strings.Cut(a.Package.Ecosystem, ":")
	return b == base
}

// fixStrings returns, per shard, the ecosystem_specific.fix of each Homebrew
// affected entry in Convert's output order ("" when there is none or the
// entry already has a fixed event).
func fixStrings(v osvjson.Vuln) map[string][]string {
	out := map[string][]string{}
	for _, a := range v.Affected {
		if !isHomebrew(a) {
			continue
		}
		fix := ""
		if f := parseEcosystemSpecific(a.EcosystemSpecific).Fix; f != nil && hasDigit(*f) && !hasFixedEvent(a) {
			fix = *f
		}
		shard := feed.ShardID(a.Package.Ecosystem)
		out[shard] = append(out[shard], fix)
	}
	return out
}

// hasDigit tells a version from a label such as "bump" or "patch".
func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

func hasFixedEvent(a osvjson.Affected) bool {
	for _, r := range a.Ranges {
		for _, e := range r.Events {
			if e.Fixed != "" {
				return true
			}
		}
	}
	return false
}

// useFixStrings sets the action of each affected entry that has no fixed event
// but a fix string, using the string as the fixed version.
func useFixStrings(rec feed.Record, fixes []string) []feed.Affected {
	out := slices.Clone(rec.Affected)
	for i := range out {
		if i < len(fixes) && fixes[i] != "" {
			out[i].Action = actions.For(out[i].Ecosystem, out[i].Package, rec.ID, []string{fixes[i]})
		}
	}
	return out
}
