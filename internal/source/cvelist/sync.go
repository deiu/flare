package cvelist

// Archive layout (checked against the release cve_2026-11-03_1500Z):
//
//	Release assets: <date>_all_CVEs_at_midnight.zip.zip (the baseline, a zip
//	that holds one zip), <date>_delta_CVEs_at_<HHMM>Z.zip, release_notes.md.
//	Delta zip: every entry is deltaCves/CVE-<year>-<number>.json.
//	Baseline outer zip: one entry, the inner zip (about 720 MB, 418823 files).
//	Baseline inner zip: cves/<year>/<number/1000>xxx/CVE-<year>-<number>.json, plus the non-record
//	files cves/delta.json and cves/deltaLog.json.
//
// Entries that are not CVE records (for example cves/delta.json) are skipped:
// only .json entries whose file name starts with "CVE-" are read.

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

const (
	sourceName     = "cvelist"
	severityBatch  = 1000
	baselineSuffix = "_all_CVEs_at_midnight.zip.zip"
	releasesPerAPI = 100
)

var (
	tagPattern   = regexp.MustCompile(`^cve_(\d{4}-\d{2}-\d{2})_\d{4}Z$`)
	deltaPattern = regexp.MustCompile(`_delta_CVEs_at_\d{4}Z\.zip$`)
)

// flareShards are the shards this source writes to.
var flareShards = []string{
	feed.ShardID(feed.EcoMacApp),
	feed.ShardID(feed.EcoRuntime),
	feed.ShardID(feed.EcoBrowserExt),
}

type cveSource struct{}

// New returns the CVE List v5 source. Its name, which is also the store source
// name, is "cvelist".
func New() source.Source { return &cveSource{} }

func (*cveSource) Name() string { return sourceName }

// converterVersion is the version of the conversion rules of Convert. A run
// whose stored state has another version converts every record again, as
// for a mapping change, because the stored records were made by the old
// rules and an incremental run converts only the records that changed
// upstream (ruling R427). Raise it with every change to Convert that changes
// a record. Version 2 is the rule that a version word with no digit is not a
// version (ruling R426) and the summary cut at a word (ruling R428): both
// reach the feed in the same run, so one raise covers both. Version 3 is the
// upper bound read from the words "before V" and "prior to V" (ruling R649).
// Version 4 adds the Chrome milestone bound "before Blink M<N>" (ruling R708).
const converterVersion = 4

// extra is the JSON kept in State.Extra.
type extra struct {
	BaselineDate string `json:"baseline_date"`
	MappingHash  string `json:"mapping_hash"`
	// ConverterVersion is 0 in a state written before the field existed,
	// which converter reads as version 1.
	ConverterVersion int `json:"converter_version,omitempty"`
}

// converter is the version of the conversion rules that wrote the state.
func (e extra) converter() int {
	if e.ConverterVersion == 0 {
		return 1
	}
	return e.ConverterVersion
}

type asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

type releaseInfo struct {
	Tag    string  `json:"tag_name"`
	Assets []asset `json:"assets"`
}

func (r releaseInfo) date() string { return tagPattern.FindStringSubmatch(r.Tag)[1] }

func (r releaseInfo) asset(match func(string) bool) (asset, bool) {
	for _, a := range r.Assets {
		if match(a.Name) {
			return a, true
		}
	}
	return asset{}, false
}

// job is one zip entry to decode.
type job struct {
	f  *zip.File
	id string // from the file name
}

// result is the outcome of decoding one entry.
type result struct {
	id    string
	res   Result
	bad   bool
	warns []string
}

type run struct {
	env   *source.Env
	log   *slog.Logger
	stats source.Stats
	dir   string // <CacheDir>/cvelist

	// Tracked during a full sync for the final sweep.
	seen map[string]map[string]struct{}
	keep map[string]struct{} // IDs whose record did not parse

	sevs            []store.CVESeverity
	platformSkipped int // affected entries dropped for not naming macOS
}

// Sync runs a full or an incremental sync.
func (s *cveSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	start := time.Now()
	r := &run{env: env, log: log, dir: filepath.Join(env.Cfg.CacheDir, "cvelist")}
	st, err := env.Store.SourceState(sourceName)
	if err != nil {
		return source.Stats{}, err
	}
	releases, err := r.listReleases(ctx)
	if err != nil {
		return source.Stats{}, fmt.Errorf("%s: %w", sourceName, err)
	}
	var old extra
	extraOK := json.Unmarshal([]byte(st.Extra), &old) == nil && old.BaselineDate != ""
	mode := "incremental"
	if env.Full || st.Cursor == "" || !extraOK || old.MappingHash != env.Mapping.Hash() ||
		old.converter() != converterVersion || st.Cursor < releases[0].Tag {
		mode = "full"
		err = r.full(ctx, st, old, extraOK, releases)
	} else {
		err = r.incremental(ctx, st, releases)
	}
	if err != nil {
		return r.stats, fmt.Errorf("%s: %w", sourceName, err)
	}
	log.Info("cvelist sync", "mode", mode, "puts", r.stats.Puts, "deletes", r.stats.Deletes,
		"warnings", r.stats.Warnings, "platform_skipped", r.platformSkipped, "duration", time.Since(start))
	return r.stats, nil
}

func (r *run) warn(msg string) {
	r.stats.Warnings++
	r.log.Warn(msg, "source", sourceName)
}

// githubAPIHost is the only host that gets the GitHub token. It is a variable
// only so that a test can point it at its own server.
var githubAPIHost = "api.github.com"

// listReleases returns the last releases, oldest first. It fails when there are none.
func (r *run) listReleases(ctx context.Context) ([]releaseInfo, error) {
	api := r.env.Cfg.Sources.CVEListReleasesAPI
	sep := "?"
	if strings.Contains(api, "?") {
		sep = "&"
	}
	hdr := http.Header{"Accept": {"application/vnd.github+json"}}
	// GitHub runners share IP addresses, and GitHub allows only 60 requests an
	// hour per address with no token, so a CI job sends its own token. It goes
	// to the GitHub API only: a configured URL on another host never gets it,
	// and the asset downloads never carry it.
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		if u, perr := url.Parse(api); perr == nil && u.Host == githubAPIHost {
			hdr.Set("Authorization", "Bearer "+token)
		}
	}
	resp, err := r.env.Fetch.Get(ctx, fmt.Sprintf("%s%sper_page=%d", api, sep, releasesPerAPI), fetch.Conditional{}, hdr)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var all []releaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&all); err != nil {
		return nil, fmt.Errorf("parse releases: %w", err)
	}
	var out []releaseInfo
	for _, rl := range all {
		if tagPattern.MatchString(rl.Tag) {
			out = append(out, rl)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no releases found")
	}
	slices.SortFunc(out, func(a, b releaseInfo) int { return strings.Compare(a.Tag, b.Tag) })
	return out, nil
}

// full loads the baseline of the newest release and the deltas of that day
// (oldest first), then removes the records that are no longer in the data.
func (r *run) full(ctx context.Context, old store.State, oldExtra extra, oldExtraOK bool, releases []releaseInfo) error {
	newest := releases[len(releases)-1]
	baseDate := newest.date()
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		return err
	}
	baselinePath := filepath.Join(r.dir, "baseline.zip")
	reuse := false
	if !r.env.Full && oldExtraOK && oldExtra.BaselineDate == baseDate {
		_, serr := os.Stat(baselinePath)
		reuse = serr == nil
	}
	download := func() error {
		a, ok := newest.asset(func(n string) bool { return strings.HasSuffix(n, baselineSuffix) })
		if !ok {
			return fmt.Errorf("release %s has no baseline asset", newest.Tag)
		}
		return r.downloadBaseline(ctx, a.URL, baselinePath)
	}
	if !reuse {
		if err := download(); err != nil {
			return err
		}
	}

	r.seen = map[string]map[string]struct{}{}
	r.keep = map[string]struct{}{}
	zr, err := zip.OpenReader(baselinePath)
	if err != nil && reuse {
		// A damaged cached copy (for example after a power loss): download it again once.
		r.warn(fmt.Sprintf("cached baseline %s does not open (%v); downloading it again", baselinePath, err))
		if rerr := os.Remove(baselinePath); rerr != nil && !os.IsNotExist(rerr) {
			return rerr
		}
		if err := download(); err != nil {
			return err
		}
		zr, err = zip.OpenReader(baselinePath)
	}
	if err != nil {
		return fmt.Errorf("open %s: %w", baselinePath, err)
	}
	n, err := r.processZip(ctx, &zr.Reader, false) // the sweep removes what the baseline lacks
	zr.Close()
	if err != nil {
		return err
	}
	if n == 0 {
		// An empty baseline would make the sweep delete every stored record.
		return fmt.Errorf("baseline %s holds no CVE records", baselinePath)
	}
	// The deltas of the baseline's day, oldest first. A release whose delta
	// asset is not attached yet ends the loop; the cursor stays before it.
	last := ""
	for _, rl := range releases {
		if rl.date() != baseDate {
			continue
		}
		ok, err := r.processDelta(ctx, rl)
		if err != nil {
			return err
		}
		if !ok {
			r.warn(fmt.Sprintf("release %s has no delta asset yet; the next run continues there", rl.Tag))
			break
		}
		last = rl.Tag
	}

	shards, err := r.env.Store.ShardsOf(sourceName)
	if err != nil {
		return err
	}
	for _, shard := range shards {
		seen := r.seen[shard]
		if seen == nil {
			seen = map[string]struct{}{}
		}
		for id := range r.keep {
			seen[id] = struct{}{}
		}
		n, err := r.env.Store.DeleteMissing(sourceName, shard, seen, r.env.Seq)
		if err != nil {
			return err
		}
		r.stats.Deletes += n
	}
	ex, err := json.Marshal(extra{BaselineDate: baseDate, MappingHash: r.env.Mapping.Hash(), ConverterVersion: converterVersion})
	if err != nil {
		return err
	}
	return r.env.Store.SetSourceState(sourceName, store.State{
		ETag: old.ETag, LastModified: old.LastModified, Cursor: last, Extra: string(ex)})
}

// incremental processes the deltas of every release newer than the cursor,
// oldest first. A release whose delta asset is not attached yet ends the run
// without an error: the cursor stays on the last release that was applied, and
// the next run continues there.
func (r *run) incremental(ctx context.Context, st store.State, releases []releaseInfo) error {
	var last string
	for _, rl := range releases {
		if rl.Tag <= st.Cursor {
			continue
		}
		ok, err := r.processDelta(ctx, rl)
		if err != nil {
			return err
		}
		if !ok {
			r.warn(fmt.Sprintf("release %s has no delta asset yet; the next run continues there", rl.Tag))
			break
		}
		last = rl.Tag
	}
	if last == "" {
		return nil
	}
	st.Cursor = last // only after the deltas up to here went through
	return r.env.Store.SetSourceState(sourceName, st)
}

// downloadBaseline fetches the outer zip, extracts the inner zip to dest and
// deletes the outer file.
func (r *run) downloadBaseline(ctx context.Context, url, dest string) error {
	outer := dest + ".zip"
	defer os.Remove(outer)
	r.log.Info("downloading CVE baseline", "url", url)
	if _, err := r.env.Fetch.Download(ctx, url, outer, fetch.Conditional{}); err != nil {
		return err
	}
	zr, err := zip.OpenReader(outer)
	if err != nil {
		return fmt.Errorf("open %s: %w", outer, err)
	}
	defer zr.Close()
	var inner *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(f.Name, ".zip") {
			continue
		}
		if inner != nil {
			return fmt.Errorf("%s holds more than one zip", outer)
		}
		inner = f
	}
	if inner == nil {
		return fmt.Errorf("%s holds no zip", outer)
	}
	rc, err := inner.Open()
	if err != nil {
		return fmt.Errorf("open %s in %s: %w", inner.Name, outer, err)
	}
	defer rc.Close()
	part := dest + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, rc)
	if err == nil {
		err = f.Sync() // the rename must not publish a file whose data is not on disk
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(part)
		return fmt.Errorf("extract %s: %w", inner.Name, err)
	}
	return os.Rename(part, dest)
}

// processDelta downloads and converts the delta asset of one release. It
// reports false, without an error, when the release has no delta asset.
func (r *run) processDelta(ctx context.Context, rl releaseInfo) (bool, error) {
	a, ok := rl.asset(deltaPattern.MatchString)
	if !ok {
		return false, nil
	}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		return false, err
	}
	dest := filepath.Join(r.dir, "delta.zip")
	defer os.Remove(dest)
	if _, err := r.env.Fetch.Download(ctx, a.URL, dest, fetch.Conditional{}); err != nil {
		return false, err
	}
	zr, err := zip.OpenReader(dest)
	if err != nil {
		return false, fmt.Errorf("open delta of %s: %w", rl.Tag, err)
	}
	defer zr.Close()
	_, err = r.processZip(ctx, &zr.Reader, true)
	return err == nil, err
}

// isRecordEntry reports whether a zip entry is a CVE record file. Other files
// in the archives (for example cves/delta.json) are not records.
func isRecordEntry(f *zip.File) bool {
	base := path.Base(f.Name)
	return !f.FileInfo().IsDir() && strings.HasSuffix(base, ".json") && strings.HasPrefix(base, "CVE-")
}

// processZip converts every CVE record in the zip and returns how many it
// found. With deletes set, a CVE that gives no record for a shard is removed
// from that shard.
func (r *run) processZip(ctx context.Context, zr *zip.Reader, deletes bool) (int, error) {
	var jobs []job
	for _, f := range zr.File {
		if isRecordEntry(f) {
			jobs = append(jobs, job{f: f, id: strings.TrimSuffix(path.Base(f.Name), ".json")})
		}
	}
	err := source.Consume(ctx, r.env.Workers, jobs, func(_ context.Context, j job) (result, error) {
		return r.decode(j)
	}, func(res result) error {
		for _, w := range res.warns {
			r.warn(w)
		}
		r.platformSkipped += res.res.PlatformSkipped
		return r.apply(res, deletes)
	})
	if err != nil {
		return 0, err
	}
	return len(jobs), r.flushSeverities()
}

func (r *run) decode(j job) (result, error) {
	// A damaged archive entry is not a bad record: it must stop the sync.
	rc, err := j.f.Open()
	if err != nil {
		return result{}, fmt.Errorf("zip entry %s: %w", j.f.Name, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return result{}, fmt.Errorf("zip entry %s: %w", j.f.Name, err)
	}
	res, err := Convert(b, r.env.Mapping, nil)
	if err != nil {
		return result{id: j.id, bad: true, warns: []string{fmt.Sprintf("bad record %s: %v", j.id, err)}}, nil
	}
	if res.CVE == "" {
		return result{id: j.id, bad: true, warns: []string{fmt.Sprintf("bad record %s: no cveId", j.id)}}, nil
	}
	return result{id: res.CVE, res: res, warns: res.Warnings}, nil
}

func (r *run) apply(res result, deletes bool) error {
	if res.bad {
		if r.keep != nil {
			r.keep[res.id] = struct{}{} // keep the stored copy through the sweep
		}
		return nil // and keep it in an incremental run
	}
	r.sevs = append(r.sevs, res.res.Severity)
	if len(r.sevs) >= severityBatch {
		if err := r.flushSeverities(); err != nil {
			return err
		}
	}
	for shard, rec := range res.res.Records {
		changed, err := r.env.Store.Put(sourceName, shard, feed.Entry{Op: feed.OpPut, ID: res.id, Vuln: &rec}, r.env.Seq)
		if err != nil {
			return err
		}
		if changed {
			r.stats.Puts++
		}
		if r.seen != nil {
			if r.seen[shard] == nil {
				r.seen[shard] = map[string]struct{}{}
			}
			r.seen[shard][res.id] = struct{}{}
		}
	}
	if !deletes {
		return nil
	}
	for _, shard := range flareShards {
		if _, ok := res.res.Records[shard]; ok {
			continue
		}
		if r.seen != nil {
			delete(r.seen[shard], res.id) // a later delta overrides the baseline
		}
		gone, err := r.env.Store.Delete(sourceName, shard, res.id, r.env.Seq)
		if err != nil {
			return err
		}
		if gone {
			r.stats.Deletes++
		}
	}
	return nil
}

func (r *run) flushSeverities() error {
	if len(r.sevs) == 0 {
		return nil
	}
	err := r.env.Store.SetCVESeverities(r.sevs)
	r.sevs = r.sevs[:0]
	return err
}
