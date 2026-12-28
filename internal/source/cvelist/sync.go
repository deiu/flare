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
	"bytes"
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
// Version 5 reads "All versions prior to V" and "V and earlier", and gives
// a fixed version from the maker's release dates to lessThan "publication"
// and to the maker's records with no version (design 2026-12-07). Version 6
// takes the ranges of the CISA ADP entries for a product whose CNA entries
// give no version (fillFromCISA).
const converterVersion = 6

// extra is the JSON kept in State.Extra.
type extra struct {
	BaselineDate string `json:"baseline_date"`
	MappingHash  string `json:"mapping_hash"`
	// ConverterVersion is 0 in a state written before the field existed,
	// which converter reads as version 1.
	ConverterVersion int `json:"converter_version,omitempty"`
	// ReleaseDates is the last good release list of each product with a
	// date rule. It is kept so that a failed fetch does not drop it.
	ReleaseDates ReleaseDates `json:"release_dates,omitempty"`
	// Waiting holds the raw records that a date rule applied to but no
	// release bounded yet, by CVE ID. They are converted again when the
	// release list changes, because a new release of the product is not a
	// change of the record, so no delta brings them back.
	Waiting map[string]json.RawMessage `json:"waiting,omitempty"`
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
	// State is GitHub's upload state ("uploaded" when ready, "starter" while
	// uploading). Empty when a test or another server omits it.
	State string `json:"state"`
}

type releaseInfo struct {
	Tag    string  `json:"tag_name"`
	Draft  bool    `json:"draft"`
	Assets []asset `json:"assets"`
}

func (r releaseInfo) date() string { return tagPattern.FindStringSubmatch(r.Tag)[1] }

// asset returns the first ready asset whose name matches. GitHub exposes an
// asset with state "starter" while its upload is still in progress, and its
// download URL returns 404 until state is "uploaded".
func (r releaseInfo) asset(match func(string) bool) (asset, bool) {
	for _, a := range r.Assets {
		if a.State != "" && a.State != "uploaded" {
			continue
		}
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
	raw   []byte // the record, only when res.Waiting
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

	dates   ReleaseDates               // given to every Convert of the run
	waiting map[string]json.RawMessage // the Waiting of the state, kept up to date by apply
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
	r.dates = r.fetchReleaseDates(ctx, env.Mapping.DateRules(), old.ReleaseDates)
	mode := "incremental"
	if env.Full || st.Cursor == "" || !extraOK || old.MappingHash != env.Mapping.Hash() ||
		old.converter() != converterVersion || st.Cursor < releases[0].Tag {
		mode = "full"
		// A full run converts every record with the new dates, so the
		// waiting list starts again from what it finds.
		r.waiting = map[string]json.RawMessage{}
		err = r.full(ctx, st, old, extraOK, releases)
	} else {
		r.waiting = map[string]json.RawMessage{}
		for id, raw := range old.Waiting {
			r.waiting[id] = raw
		}
		err = r.incremental(ctx, st, old, releases)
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
		// Draft releases are not published yet and have no public assets.
		if !rl.Draft && tagPattern.MatchString(rl.Tag) {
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
	// asset is not ready yet ends the loop; the cursor stays before it.
	last := ""
	for i, rl := range releases {
		if rl.date() != baseDate {
			continue
		}
		ok, err := r.processDelta(ctx, rl, i == len(releases)-1)
		if err != nil {
			return err
		}
		if !ok {
			r.warn(fmt.Sprintf("release %s delta asset is not ready yet; the next run continues there", rl.Tag))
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
	ex, err := r.extraJSON(baseDate)
	if err != nil {
		return err
	}
	return r.env.Store.SetSourceState(sourceName, store.State{
		ETag: old.ETag, LastModified: old.LastModified, Cursor: last, Extra: ex})
}

// extraJSON is the state of this run: the baseline, the mapping and
// converter it used, and the release dates and waiting records.
func (r *run) extraJSON(baseDate string) (string, error) {
	ex := extra{BaselineDate: baseDate, MappingHash: r.env.Mapping.Hash(), ConverterVersion: converterVersion,
		ReleaseDates: r.dates}
	if len(r.waiting) > 0 {
		ex.Waiting = r.waiting
	}
	b, err := json.Marshal(ex)
	return string(b), err
}

// convertWaiting converts every waiting record again with the dates of this
// run, as if a delta had brought it, and so removes it from the waiting list
// once a release gives its bound.
func (r *run) convertWaiting() error {
	ids := make([]string, 0, len(r.waiting))
	for id := range r.waiting {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		res := r.convert(r.waiting[id], id)
		for _, w := range res.warns {
			r.warn(w)
		}
		if err := r.apply(res, true); err != nil {
			return err
		}
	}
	return r.flushSeverities()
}

// incremental processes the deltas of every release newer than the cursor,
// oldest first. A release whose delta asset is not attached yet ends the run
// without an error: the cursor stays on the last release that was applied, and
// the next run continues there.
//
// When the release dates differ from the stored ones, the waiting records
// are converted again after the deltas. The state is written on every run,
// so that the release dates and the waiting list are kept also when no new
// CVE List release came.
func (r *run) incremental(ctx context.Context, st store.State, old extra, releases []releaseInfo) error {
	var last string
	for i, rl := range releases {
		if rl.Tag <= st.Cursor {
			continue
		}
		ok, err := r.processDelta(ctx, rl, i == len(releases)-1)
		if err != nil {
			return err
		}
		if !ok {
			r.warn(fmt.Sprintf("release %s delta asset is not ready yet; the next run continues there", rl.Tag))
			break
		}
		last = rl.Tag
	}
	if !sameDates(old.ReleaseDates, r.dates) {
		if err := r.convertWaiting(); err != nil {
			return err
		}
	}
	if last != "" {
		st.Cursor = last // only after the deltas up to here went through
	}
	ex, err := r.extraJSON(old.BaselineDate)
	if err != nil {
		return err
	}
	st.Extra = ex
	return r.env.Store.SetSourceState(sourceName, st)
}

// sameDates reports whether two release lists hold the same releases.
func sameDates(a, b ReleaseDates) bool {
	// A stored state with no lists reads back as nil, and a run with none
	// has an empty map: both mean "no dates".
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ja) == string(jb)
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
// reports false, without an error, when the release has no ready delta asset
// yet, or when the newest release's delta returns 404 (GitHub can list an
// asset before its download URL propagates or while CVEProject replaces it).
// A 404 on an older release stays an error so a permanently broken release
// never stalls the cursor silently.
func (r *run) processDelta(ctx context.Context, rl releaseInfo, newest bool) (bool, error) {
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
		var se *fetch.StatusError
		if newest && errors.As(err, &se) && se.Code == http.StatusNotFound {
			return false, nil
		}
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
	return r.convert(b, j.id), nil
}

// convert converts one raw record with the release dates of the run. A
// waiting result keeps the raw record, compacted, for the waiting list.
func (r *run) convert(b []byte, id string) result {
	res, err := Convert(b, r.env.Mapping, r.dates)
	if err != nil {
		return result{id: id, bad: true, warns: []string{fmt.Sprintf("bad record %s: %v", id, err)}}
	}
	if res.CVE == "" {
		return result{id: id, bad: true, warns: []string{fmt.Sprintf("bad record %s: no cveId", id)}}
	}
	out := result{id: res.CVE, res: res, warns: res.Warnings}
	if res.Waiting {
		var buf bytes.Buffer
		if json.Compact(&buf, b) == nil {
			out.raw = buf.Bytes()
		}
	}
	return out
}

func (r *run) apply(res result, deletes bool) error {
	if res.bad {
		if r.keep != nil {
			r.keep[res.id] = struct{}{} // keep the stored copy through the sweep
		}
		return nil // and keep it in an incremental run
	}
	if r.waiting != nil {
		// The latest conversion of a record decides whether it waits.
		if res.raw != nil {
			r.waiting[res.id] = res.raw
		} else {
			delete(r.waiting, res.id)
		}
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
