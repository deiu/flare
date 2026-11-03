// Package sofa turns the SOFA macOS and Safari feeds into one os_release
// record per Apple security release, and records the CVEs Apple reports as
// actively exploited.
package sofa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/deiu/flare/internal/actions"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

const (
	name  = "sofa"
	shard = "flare-apple-os"
)

type sofaSource struct{}

// New returns the SOFA source. Its name is "sofa"; its records go to the
// "flare-apple-os" shard, under the store source names "sofa:macos" and
// "sofa:safari".
func New() source.Source { return sofaSource{} }

func (sofaSource) Name() string { return name }

// feedSpec describes one of the two feeds.
type feedSpec struct {
	key     string // cache file name, ETag key in State.Extra, store source suffix
	pkg     string // Affected.Package
	idStem  string // record ID prefix
	url     func(source.Env) string
	extract func([]byte) ([]release, error)
}

var feeds = []feedSpec{
	{"macos", "macOS", "SOFA-macOS-", func(e source.Env) string { return e.Cfg.Sources.SOFAMacOS }, extractMacOS},
	{"safari", "Safari", "SOFA-Safari-", func(e source.Env) string { return e.Cfg.Sources.SOFASafari }, extractSafari},
}

func (f feedSpec) storeName() string { return name + ":" + f.key }

// release is one security release of a feed.
type release struct {
	UpdateName            string
	ProductVersion        string
	ReleaseDate           string
	SecurityInfo          string
	CVEs                  map[string]json.RawMessage
	ActivelyExploitedCVEs []string
}

func extractMacOS(body []byte) ([]release, error) {
	var d struct {
		OSVersions []struct{ SecurityReleases []release }
	}
	if err := json.Unmarshal(body, &d); err != nil {
		return nil, err
	}
	var out []release
	for _, o := range d.OSVersions {
		out = append(out, o.SecurityReleases...)
	}
	return out, nil
}

func extractSafari(body []byte) ([]release, error) {
	var d struct {
		AppVersions []struct{ SecurityReleases []release }
	}
	if err := json.Unmarshal(body, &d); err != nil {
		return nil, err
	}
	var out []release
	for _, a := range d.AppVersions {
		out = append(out, a.SecurityReleases...)
	}
	return out, nil
}

type run struct {
	env   *source.Env
	log   *slog.Logger
	stats source.Stats
}

func (r *run) warn(msg string) {
	r.stats.Warnings++
	r.log.Warn(msg, "source", name)
}

// Sync downloads both feeds (or reads the cached copy when the server answers
// 304), writes the records and sweeps removed releases per feed. The
// exploited-CVE set needs both feeds, so it is replaced only when both
// succeeded. A feed that fails is not swept; the other feed is still written,
// and the error is returned.
func (sofaSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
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
	etags := map[string]string{}
	_ = json.Unmarshal([]byte(st.Extra), &etags) // bad state: ask without validators
	if etags == nil {
		etags = map[string]string{}
	}
	var errs []error
	exploited := map[string]struct{}{}
	complete := true // every feed gave releases, fresh or cached
	for _, f := range feeds {
		rels, newETag, err := r.load(ctx, f, etags[f.key])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.storeName(), err))
			// The exploited set needs both feeds: use the last good body of
			// this one for it, but not for records or the sweep.
			cached, cerr := r.cachedReleases(f)
			if cerr != nil {
				complete = false
				continue
			}
			addExploited(exploited, cached)
			continue
		}
		addExploited(exploited, rels)
		if err := r.apply(f, rels); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.storeName(), err))
			continue
		}
		etags[f.key] = newETag
	}
	// Save the validators of the feeds that were processed.
	extra, err := json.Marshal(etags)
	if err != nil {
		return r.stats, err
	}
	if string(extra) != st.Extra {
		st.Extra = string(extra)
		if err := env.Store.SetSourceState(name, st); err != nil {
			return r.stats, err
		}
	}
	if complete {
		if err := r.replaceExploited(exploited); err != nil {
			return r.stats, errors.Join(append(errs, err)...)
		}
		log.Info("sofa sync", "exploited", len(exploited), "puts", r.stats.Puts, "deletes", r.stats.Deletes,
			"warnings", r.stats.Warnings, "duration", time.Since(start))
	}
	return r.stats, errors.Join(errs...)
}

func addExploited(set map[string]struct{}, rels []release) {
	for _, rel := range rels {
		for _, c := range rel.ActivelyExploitedCVEs {
			set[c] = struct{}{}
		}
	}
}

// cachedReleases parses the cached body of a feed.
func (r *run) cachedReleases(f feedSpec) ([]release, error) {
	b, err := os.ReadFile(filepath.Join(r.env.Cfg.CacheDir, name, f.key+".json"))
	if err != nil {
		return nil, err
	}
	return parse(f, b)
}

// replaceExploited stores the exploited set. An empty set while the store
// holds a non-empty one is not trusted: it is warned about and skipped.
func (r *run) replaceExploited(set map[string]struct{}) error {
	if len(set) == 0 {
		had := false
		err := r.env.Store.CVEFacts(func(f store.CVEFacts) error {
			had = had || f.AppleExploited
			return nil
		})
		if err != nil {
			return err
		}
		if had {
			r.warn("feeds list no exploited CVEs; keeping the stored set")
			return nil
		}
	}
	list := make([]string, 0, len(set))
	for c := range set {
		list = append(list, c)
	}
	slices.Sort(list)
	return r.env.Store.ReplaceAppleExploited(list)
}

// load returns the releases of one feed and the ETag to keep for it. It asks
// the server with the stored ETag when a cached body exists; on 304 it parses
// the cached body. A cached body that is unusable is dropped and the feed is
// fetched once more without a validator.
func (r *run) load(ctx context.Context, f feedSpec, etag string) ([]release, string, error) {
	cache := filepath.Join(r.env.Cfg.CacheDir, name, f.key+".json")
	cached, cerr := os.ReadFile(cache)
	useETag := cerr == nil && !r.env.Full && etag != ""
	for {
		cond := fetch.Conditional{}
		if useETag {
			cond.ETag = etag
		}
		resp, err := r.env.Fetch.Get(ctx, f.url(*r.env), cond, nil)
		if err != nil {
			return nil, "", err
		}
		notModified := resp.Status == 304
		if notModified && !useETag {
			closeBody(resp)
			return nil, "", fmt.Errorf("server answered 304 to a request without a validator")
		}
		body := cached
		if !notModified {
			body, err = io.ReadAll(resp.Body)
		}
		closeBody(resp)
		if err != nil {
			return nil, "", err
		}
		rels, err := parse(f, body)
		if err != nil {
			if notModified {
				r.warn(fmt.Sprintf("cached %s feed is unusable, fetching it again: %v", f.key, err))
				useETag = false
				continue
			}
			return nil, "", err
		}
		if notModified {
			return rels, etag, nil
		}
		if err := writeAtomic(cache, body); err != nil {
			// The ETag must not outlive its body: without a cached copy the
			// next run has to download the feed again.
			r.warn(fmt.Sprintf("cannot cache %s feed: %v", f.key, err))
			return rels, "", nil
		}
		return rels, resp.ETag, nil
	}
}

func closeBody(resp *fetch.Response) {
	if resp.Body != nil {
		resp.Body.Close()
	}
}

// parse decodes a feed body. A feed without any security release is an error.
func parse(f feedSpec, body []byte) ([]release, error) {
	rels, err := f.extract(body)
	if err != nil {
		return nil, err
	}
	if len(rels) == 0 {
		return nil, fmt.Errorf("no security releases")
	}
	return rels, nil
}

// apply writes the records of one feed and deletes the ones that left it.
func (r *run) apply(f feedSpec, rels []release) error {
	src := f.storeName()
	seen := map[string]struct{}{}
	for _, rel := range rels {
		rec, ok := r.record(f, rel)
		if !ok {
			continue
		}
		if _, dup := seen[rec.ID]; dup {
			r.warn("duplicate release " + rec.ID)
			continue
		}
		seen[rec.ID] = struct{}{}
		changed, err := r.env.Store.Put(src, shard, feed.Entry{Op: feed.OpPut, ID: rec.ID, Vuln: &rec}, r.env.Seq)
		if err != nil {
			return err
		}
		if changed {
			r.stats.Puts++
		}
	}
	n, err := r.env.Store.DeleteMissing(src, shard, seen, r.env.Seq)
	r.stats.Deletes += n
	return err
}

// record builds the record of one release; ok is false for a release that
// has no usable version.
func (r *run) record(f feedSpec, rel release) (feed.Record, bool) {
	ver := strings.TrimSpace(rel.ProductVersion)
	major, _, dotted := strings.Cut(ver, ".")
	if ver == "" || !dotted || major == "" {
		r.warn(fmt.Sprintf("%s feed: release %q has no usable version %q, skipped", f.key, rel.UpdateName, rel.ProductVersion))
		return feed.Record{}, false
	}
	id := f.idStem + ver
	var modified time.Time
	if rel.ReleaseDate != "" {
		t, err := time.Parse(time.RFC3339, rel.ReleaseDate)
		if err != nil {
			r.warn(fmt.Sprintf("%s: bad ReleaseDate %q", id, rel.ReleaseDate))
		} else {
			modified = t.UTC()
		}
	}
	aliases := make([]string, 0, len(rel.CVEs))
	for c := range rel.CVEs {
		aliases = append(aliases, c)
	}
	slices.Sort(aliases)
	if len(aliases) == 0 {
		aliases = nil
	}
	introduced := major + ".0"
	// A Safari x.0 release has no earlier security release of its own line to
	// bound a range: Safari lines end when the next major ships, so x.0 fixes
	// what the previous major's line left open. macOS keeps the empty range
	// (introduced x.0, fixed x.0): older macOS lines get their own security
	// releases, and a wider range would flag Macs that are already patched.
	if f.key == "safari" && strings.Count(ver, ".") == 1 && strings.HasSuffix(ver, ".0") {
		if n, err := strconv.Atoi(major); err == nil && n > 0 {
			introduced = strconv.Itoa(n-1) + ".0"
		}
	}
	rec := feed.Record{
		ID:       id,
		Aliases:  aliases,
		Modified: modified,
		Kind:     feed.KindOSRelease,
		Summary:  rel.UpdateName,
		Severity: feed.Severity{Level: feed.SeverityUnknown, Source: name},
		Affected: []feed.Affected{{
			Ecosystem: feed.EcoAppleOS,
			Package:   f.pkg,
			Ranges: []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{
				{Introduced: introduced}, {Fixed: ver},
			}}},
			Action: actions.For(feed.EcoAppleOS, f.pkg, id, []string{ver}),
		}},
	}
	if rel.SecurityInfo != "" {
		rec.Refs = []string{rel.SecurityInfo}
	}
	return rec, true
}

// writeAtomic writes b to path through a temporary file in the same folder.
func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sofa-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return werr
	}
	return os.Rename(tmp.Name(), path)
}
