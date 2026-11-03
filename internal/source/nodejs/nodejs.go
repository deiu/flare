// Package nodejs turns the Node.js security working group's core
// vulnerability files into records that list the released Node.js versions
// they affect.
package nodejs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/deiu/flare/internal/actions"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/severity"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/source/gitsync"
	"github.com/deiu/flare/internal/store"
)

const (
	name       = "nodejs"
	shard      = "flare-runtime"
	subdir     = "vuln/core"
	pkg        = "node"
	indexFile  = "index.json" // the directory's own index, not a vulnerability
	idPrefix   = "NODE-"
	maxSummary = 200
	distCache  = "nodejs-dist-index.json" // last index.json body, in the cache dir
)

type nodeSource struct{}

// New returns the Node.js source. Its name is "nodejs"; its records go to the
// "flare-runtime" shard.
func New() source.Source { return nodeSource{} }

func (nodeSource) Name() string { return name }

// vulnFile is the part of a vuln/core file Flare reads.
type vulnFile struct {
	CVE         []string `json:"cve"`
	Ref         string   `json:"ref"`
	Vulnerable  string   `json:"vulnerable"`
	Patched     string   `json:"patched"`
	Description string   `json:"description"`
	Severity    string   `json:"severity"`
}

// result is the outcome of decoding one file.
type result struct {
	id   string
	rec  *feed.Record // nil: the file has no affected released version
	warn []string
	bad  bool // the file could not be used; keep the stored copy
}

type run struct {
	env   *source.Env
	log   *slog.Logger
	stats source.Stats
}

// Sync reads index.json, updates the clone and applies the vulnerability files
// to the store. When index.json changed (or on a full sync) every file is
// processed again, because a new release can change any record. A Git or
// network error returns an error and leaves the store and state unchanged.
func (nodeSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	start := time.Now()
	r := &run{env: env, log: log}
	old, err := env.Store.SourceState(name)
	if err != nil {
		return source.Stats{}, err
	}
	// Read the index first: a network error here leaves the clone and the
	// state as they are.
	releases, newETag, indexChanged, err := r.loadIndex(ctx, old.ETag)
	if err != nil {
		return source.Stats{}, fmt.Errorf("%s: %w", name, err)
	}
	dir := filepath.Join(env.Cfg.CacheDir, "git", "nodejs-security-wg")
	ch, err := source.SyncGit(ctx, env, name, env.Cfg.Sources.NodeSecurityGit, dir, subdir,
		func(ch gitsync.Changes, st *store.State) error {
			st.ETag = newETag
			return r.apply(ctx, dir, ch, releases, indexChanged)
		})
	if err != nil {
		return r.stats, err
	}
	log.Info("nodejs sync", "full", ch.Full, "index_changed", indexChanged, "changed", len(ch.Changed),
		"deleted", len(ch.Deleted), "puts", r.stats.Puts, "deletes", r.stats.Deletes,
		"warnings", r.stats.Warnings, "duration", time.Since(start))
	return r.stats, nil
}

func (r *run) warn(msg string) {
	r.stats.Warnings++
	r.log.Warn(msg, "source", name)
}

// loadIndex returns the released versions, sorted ascending, and the ETag of
// the index. changed is false only when the server answered 304 and the
// cached copy was used. A full sync, or a missing cached copy, asks without
// validators.
func (r *run) loadIndex(ctx context.Context, etag string) (releases []*semver.Version, newETag string, changed bool, err error) {
	cache := filepath.Join(r.env.Cfg.CacheDir, distCache)
	cached, cerr := os.ReadFile(cache)
	useETag := cerr == nil && !r.env.Full && etag != ""
	for {
		cond := fetch.Conditional{}
		if useETag {
			cond.ETag = etag
		}
		resp, err := r.env.Fetch.Get(ctx, r.env.Cfg.Sources.NodeDistIndex, cond, nil)
		if err != nil {
			return nil, "", false, err
		}
		notModified := resp.Status == 304
		if notModified && !useETag {
			return nil, "", false, fmt.Errorf("index.json: server answered 304 to a request without a validator")
		}
		body := cached
		if !notModified {
			body, err = readAll(resp)
		}
		if resp.Body != nil {
			resp.Body.Close()
		}
		if err != nil {
			return nil, "", false, err
		}
		releases, bad, err := parseIndex(body)
		if err != nil {
			if notModified {
				// The cached copy is corrupt: ask again without a validator.
				r.warn("cached index.json is unusable, fetching it again: " + err.Error())
				useETag = false
				continue
			}
			return nil, "", false, err
		}
		if len(bad) > 0 {
			shown := bad[:min(3, len(bad))]
			r.warn(fmt.Sprintf("index.json: %d entries with an unparsable version, first %q", len(bad), shown))
		}
		if notModified {
			return releases, etag, false, nil
		}
		if err := writeAtomic(cache, body); err != nil {
			r.warn("cannot cache index.json: " + err.Error())
		}
		return releases, resp.ETag, true, nil
	}
}

// parseIndex returns the released (not prerelease) versions of an index.json
// body, sorted ascending, and the version strings that did not parse.
func parseIndex(body []byte) ([]*semver.Version, []string, error) {
	var rows []struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, nil, fmt.Errorf("index.json: %w", err)
	}
	var out []*semver.Version
	var bad []string
	for _, row := range rows {
		s := strings.TrimPrefix(row.Version, "v")
		if s == "" || strings.Contains(s, "-") {
			continue
		}
		if v, err := semver.NewVersion(s); err == nil {
			out = append(out, v)
		} else {
			bad = append(bad, row.Version)
		}
	}
	if len(out) == 0 {
		return nil, bad, fmt.Errorf("index.json: no released versions")
	}
	slices.SortFunc(out, func(a, b *semver.Version) int { return a.Compare(b) })
	return out, bad, nil
}

func (r *run) apply(ctx context.Context, dir string, ch gitsync.Changes, releases []*semver.Version, indexChanged bool) error {
	// A missing folder means upstream moved it. Git then lists every file as
	// deleted, so an incremental pass would delete every stored record too.
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(subdir))); os.IsNotExist(err) {
		return fmt.Errorf("the %s folder is missing from the clone", subdir)
	}
	all := ch.Full || indexChanged
	files := ch.Changed
	if all {
		var err error
		if files, err = listFiles(dir); err != nil {
			return err
		}
	}
	files = slices.DeleteFunc(slices.Clone(files), func(rel string) bool { return path.Base(rel) == indexFile })
	if all && len(files) == 0 {
		// The sweep would delete every stored record.
		return fmt.Errorf("the clone has no vulnerability files under %s", subdir)
	}
	seen := map[string]struct{}{} // IDs with a stored record
	keep := map[string]struct{}{} // IDs of files that could not be used
	err := source.Consume(ctx, r.env.Workers, files,
		func(_ context.Context, rel string) (result, error) {
			return decodeFile(dir, rel, releases)
		}, func(res result) error {
			for _, w := range res.warn {
				r.warn(w)
			}
			switch {
			case res.bad:
				keep[res.id] = struct{}{}
			case res.rec == nil:
				if !all { // a full pass sweeps instead
					return r.del(res.id)
				}
			default:
				seen[res.id] = struct{}{}
				return r.put(res.id, *res.rec)
			}
			return nil
		})
	if err != nil {
		return err
	}
	if all {
		for id := range keep {
			seen[id] = struct{}{}
		}
		n, err := r.env.Store.DeleteMissing(name, shard, seen, r.env.Seq)
		r.stats.Deletes += n
		return err
	}
	for _, rel := range ch.Deleted {
		id := idOf(rel)
		if _, ok := seen[id]; ok {
			continue
		}
		if err := r.del(id); err != nil {
			return err
		}
	}
	return nil
}

// listFiles returns every vulnerability file under subdir, relative to dir.
func listFiles(dir string) ([]string, error) {
	ents, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(subdir)))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, subdir+"/"+e.Name())
		}
	}
	return out, nil
}

func idOf(rel string) string {
	return idPrefix + strings.TrimSuffix(path.Base(rel), ".json")
}

func (r *run) put(id string, rec feed.Record) error {
	changed, err := r.env.Store.Put(name, shard, feed.Entry{Op: feed.OpPut, ID: id, Vuln: &rec}, r.env.Seq)
	if changed {
		r.stats.Puts++
	}
	return err
}

func (r *run) del(id string) error {
	deleted, err := r.env.Store.Delete(name, shard, id, r.env.Seq)
	if deleted {
		r.stats.Deletes++
	}
	return err
}

// decodeFile reads one vulnerability file and computes its record. A file that
// cannot be read is an error; one that cannot be used is a bad file.
func decodeFile(dir, rel string, releases []*semver.Version) (result, error) {
	id := idOf(rel)
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return result{}, err
	}
	badf := func(format string, a ...any) (result, error) {
		return result{id: id, bad: true, warn: []string{fmt.Sprintf("bad record %s: ", id) + fmt.Sprintf(format, a...)}}, nil
	}
	var f vulnFile
	if err := json.Unmarshal(b, &f); err != nil {
		return badf("%v", err)
	}
	vuln, err := parseConstraint(f.Vulnerable)
	if err != nil {
		return badf("vulnerable %q: %v", f.Vulnerable, err)
	}
	var patched *semver.Constraints // nil: nothing is patched
	if strings.TrimSpace(f.Patched) != "" {
		if patched, err = parseConstraint(f.Patched); err != nil {
			return badf("patched %q: %v", f.Patched, err)
		}
	}
	affected, fixed := compute(releases, vuln, patched)
	if len(affected) == 0 {
		return result{id: id}, nil
	}
	rec := feed.Record{
		ID:       id,
		Aliases:  f.CVE,
		Kind:     feed.KindVuln,
		Summary:  truncate(f.Description, maxSummary),
		Severity: feed.Severity{Level: feed.SeverityUnknown, Source: name},
		Affected: []feed.Affected{{
			Ecosystem: feed.EcoRuntime,
			Package:   pkg,
			Versions:  affected,
			Action:    actions.For(feed.EcoRuntime, pkg, id, fixed),
		}},
	}
	if f.Severity != "" {
		rec.Severity = severity.FromLabel(f.Severity, name)
	}
	if f.Ref != "" {
		rec.Refs = []string{f.Ref}
	}
	return result{id: id, rec: &rec}, nil
}

// compute returns the affected versions (vulnerable and not patched) in
// ascending order, and the fixed versions: for each major with affected
// versions, the lowest release of that major above its highest affected
// version that is patched. Majors are in descending order.
func compute(releases []*semver.Version, vuln, patched *semver.Constraints) (affected, fixed []string) {
	isPatched := func(v *semver.Version) bool { return patched != nil && patched.Check(v) }
	highest := map[uint64]*semver.Version{} // per major
	for _, v := range releases {
		if vuln.Check(v) && !isPatched(v) {
			affected = append(affected, v.String())
			highest[v.Major()] = v // releases are ascending
		}
	}
	majors := make([]uint64, 0, len(highest))
	for m := range highest {
		majors = append(majors, m)
	}
	slices.SortFunc(majors, func(a, b uint64) int { return int(b) - int(a) })
	for _, m := range majors {
		for _, v := range releases {
			if v.Major() == m && v.GreaterThan(highest[m]) && isPatched(v) {
				fixed = append(fixed, v.String())
				break
			}
		}
	}
	return affected, fixed
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
