// Package osv syncs one OSV ecosystem from the public OSV bucket.
package osv

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/osvjson"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

// maxIncremental is the number of changed IDs above which a full sync is
// cheaper than fetching records one by one.
const maxIncremental = 5000

type osvSource struct {
	eco, name string
}

// New returns the source for one OSV ecosystem, for example "npm". The source
// name, which is also the store source name, is "osv:<ecosystem>".
func New(ecosystem string) source.Source {
	return &osvSource{eco: ecosystem, name: "osv:" + ecosystem}
}

func (s *osvSource) Name() string { return s.name }

// result is the outcome of decoding one record.
type result struct {
	id        string
	recs      map[string]feed.Record
	warns     []string
	withdrawn bool
	gone      bool // the record file does not exist
	bad       bool // the record could not be decoded
	err       error
}

type run struct {
	s      *osvSource
	env    *source.Env
	log    *slog.Logger
	stats  source.Stats
	shards []string // shards of this source before an incremental sync
}

// Sync runs a full or an incremental sync.
func (s *osvSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	start := time.Now()
	r := &run{s: s, env: env, log: log}
	st, err := env.Store.SourceState(s.name)
	if err != nil {
		return source.Stats{}, err
	}
	mode := "full"
	cursor, cerr := time.Parse(time.RFC3339Nano, st.Cursor)
	if !env.Full && st.Cursor != "" && cerr == nil {
		mode = "incremental"
		err = r.incremental(ctx, st, cursor)
		if errors.Is(err, errTooMany) {
			mode = "full"
			r.stats = source.Stats{Warnings: r.stats.Warnings}
			err = r.full(ctx, st)
		}
	} else {
		err = r.full(ctx, st)
	}
	if err != nil {
		return r.stats, fmt.Errorf("%s: %w", s.name, err)
	}
	log.Info("osv sync", "ecosystem", s.eco, "mode", mode, "puts", r.stats.Puts,
		"deletes", r.stats.Deletes, "warnings", r.stats.Warnings, "duration", time.Since(start))
	return r.stats, nil
}

var errTooMany = errors.New("too many changed records")

func (r *run) url(parts ...string) string {
	u := strings.TrimRight(r.env.Cfg.Sources.OSV, "/") + "/" + url.PathEscape(r.s.eco)
	for _, p := range parts {
		u += "/" + url.PathEscape(p)
	}
	return u
}

func (r *run) warn(msg string) {
	r.stats.Warnings++
	r.log.Warn(msg, "source", r.s.name)
}

// csvLines streams modified_id.csv (newest first) and calls fn for each line
// until fn returns false. The body is closed as soon as reading stops.
func (r *run) csvLines(ctx context.Context, fn func(ts time.Time, id string) bool) error {
	resp, err := r.env.Fetch.Get(ctx, r.url("modified_id.csv"), fetch.Conditional{}, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue
		}
		tsText, id, ok := strings.Cut(text, ",")
		t, perr := time.Parse(time.RFC3339Nano, tsText)
		if !ok || perr != nil || id == "" {
			r.warn("skipping malformed modified_id.csv line")
			continue
		}
		if !fn(t, id) {
			return nil
		}
	}
	return sc.Err()
}

// atCursor is the set of IDs already processed at exactly the cursor time.
func atCursor(st store.State) map[string]bool {
	var ids []string
	_ = json.Unmarshal([]byte(st.Extra), &ids)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func (r *run) full(ctx context.Context, old store.State) error {
	// Read the cursor before the download: a record changed during the
	// download is then fetched again by the next incremental run. Reading
	// stops at the first line with an older timestamp.
	var newest time.Time
	var newestIDs []string
	err := r.csvLines(ctx, func(t time.Time, id string) bool {
		if newest.IsZero() {
			newest = t
		}
		if !t.Equal(newest) {
			return false
		}
		newestIDs = append(newestIDs, id)
		return true
	})
	if err != nil {
		return err
	}
	dest := filepath.Join(r.env.Cfg.CacheDir, "osv", r.s.eco, "all.zip")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	res, err := r.env.Fetch.Download(ctx, r.url("all.zip"), dest, fetch.Conditional{})
	if err != nil {
		return err
	}
	zr, err := zip.OpenReader(dest)
	if err != nil {
		return fmt.Errorf("open %s: %w", dest, err)
	}
	defer zr.Close()

	var files []*zip.File
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() && strings.HasSuffix(f.Name, ".json") {
			files = append(files, f)
		}
	}
	seen := map[string]map[string]struct{}{}
	keep := map[string]struct{}{} // IDs of records that did not parse
	err = consumeJobs(ctx, r, r.env.Workers, files, func(ctx context.Context, f *zip.File) result {
		return r.decodeZipEntry(f)
	}, func(res result) error {
		if res.bad {
			keep[res.id] = struct{}{} // keep stored copies through the sweep
			return nil
		}
		if res.withdrawn {
			return nil // not stored; the sweep removes older copies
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
		return nil
	})
	if err != nil {
		return err
	}
	shards, err := r.env.Store.ShardsOf(r.s.name)
	if err != nil {
		return err
	}
	for _, shard := range shards {
		if seen[shard] == nil {
			seen[shard] = map[string]struct{}{}
		}
		for id := range keep {
			seen[shard][id] = struct{}{}
		}
		n, err := r.env.Store.DeleteMissing(r.s.name, shard, seen[shard], r.env.Seq)
		if err != nil {
			return err
		}
		r.stats.Deletes += n
	}
	st := store.State{ETag: res.ETag, LastModified: res.LastModified, Cursor: old.Cursor}
	if !newest.IsZero() {
		extra, err := json.Marshal(newestIDs)
		if err != nil {
			return err
		}
		st.Cursor = newest.Format(time.RFC3339Nano)
		st.Extra = string(extra)
	}
	return r.env.Store.SetSourceState(r.s.name, st)
}

func (r *run) decodeZipEntry(f *zip.File) result {
	id := strings.TrimSuffix(filepath.Base(f.Name), ".json")
	// A damaged archive entry is not a bad record: stop before the sweep.
	rc, err := f.Open()
	if err != nil {
		return result{id: id, err: fmt.Errorf("zip entry %s: %w", f.Name, err)}
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return result{id: id, err: fmt.Errorf("zip entry %s: %w", f.Name, err)}
	}
	res := r.decode(id, b)
	if !res.bad && res.id != id {
		res.warns = append(res.warns, fmt.Sprintf("zip entry %s holds record %s", f.Name, res.id))
	}
	return res
}

func (r *run) decode(id string, b []byte) result {
	v, err := osvjson.Parse(b)
	if err != nil {
		return result{id: id, bad: true, warns: []string{fmt.Sprintf("bad record %s: %v", id, err)}}
	}
	if v.ID == "" {
		return result{id: id, bad: true, warns: []string{fmt.Sprintf("bad record %s: no id", id)}}
	}
	if v.Withdrawn != nil {
		return result{id: v.ID, withdrawn: true}
	}
	recs, warns := osvjson.Convert(v, r.s.eco)
	return result{id: v.ID, recs: recs, warns: warns}
}

// consumeJobs runs work on every job with n goroutines and passes the results to
// apply on the calling goroutine, the only one that writes to the store. The
// first error from work or apply stops the run.
func consumeJobs[J any](ctx context.Context, r *run, n int, jobs []J,
	work func(context.Context, J) result, apply func(result) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	n = max(1, n)
	in := make(chan J)
	out := make(chan result)
	go func() {
		defer close(in)
		for _, j := range jobs {
			select {
			case in <- j:
			case <-ctx.Done():
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range in {
				res := work(ctx, j)
				select {
				case out <- res:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() { wg.Wait(); close(out) }()

	var first error
	for res := range out {
		if first != nil {
			continue // drain
		}
		if res.err != nil {
			first = res.err
			cancel()
			continue
		}
		for _, w := range res.warns {
			r.warn(w)
		}
		if err := apply(res); err != nil {
			first = err
			cancel()
		}
	}
	if first == nil {
		first = ctx.Err()
		if first != nil && context.Cause(ctx) != nil {
			first = context.Cause(ctx)
		}
	}
	return first
}

func (r *run) put(shard, id string, rec feed.Record) error {
	changed, err := r.env.Store.Put(r.s.name, shard, feed.Entry{Op: feed.OpPut, ID: id, Vuln: &rec}, r.env.Seq)
	if changed {
		r.stats.Puts++
	}
	return err
}

func (r *run) incremental(ctx context.Context, st store.State, cursor time.Time) error {
	done := atCursor(st)
	var ids []string
	listed := map[string]bool{}
	var newest time.Time
	var newestIDs []string
	tooMany := false
	err := r.csvLines(ctx, func(t time.Time, id string) bool {
		if t.Before(cursor) {
			return false
		}
		if newest.IsZero() {
			newest = t
		}
		if t.Equal(newest) {
			newestIDs = append(newestIDs, id)
		}
		if t.Equal(cursor) && done[id] {
			return true
		}
		if listed[id] {
			return true
		}
		listed[id] = true
		ids = append(ids, id)
		if len(ids) > maxIncremental {
			tooMany = true
			return false
		}
		return true
	})
	if err != nil {
		return err
	}
	if tooMany {
		return errTooMany
	}
	if newest.IsZero() {
		return nil // empty list or nothing at or after the cursor
	}

	r.shards, err = r.env.Store.ShardsOf(r.s.name)
	if err != nil {
		return err
	}
	conc := r.env.Cfg.HTTPConcurrency
	err = consumeJobs(ctx, r, conc, ids, r.fetchOne, r.applyIncremental)
	if err != nil {
		return err // cursor stays where it was
	}
	extra, err := json.Marshal(newestIDs)
	if err != nil {
		return err
	}
	st.Cursor = newest.Format(time.RFC3339Nano)
	st.Extra = string(extra)
	return r.env.Store.SetSourceState(r.s.name, st)
}

func (r *run) fetchOne(ctx context.Context, id string) result {
	resp, err := r.env.Fetch.Get(ctx, r.url(id+".json"), fetch.Conditional{}, nil)
	if err != nil {
		var se *fetch.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			return result{id: id, gone: true, warns: []string{fmt.Sprintf("record %s listed but not found", id)}}
		}
		return result{id: id, err: err}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return result{id: id, err: fmt.Errorf("read %s: %w", id, err)}
	}
	res := r.decode(id, b)
	res.id = id // listed ID is the key for stale-shard cleanup
	return res
}

func (r *run) applyIncremental(res result) error {
	if res.bad {
		return nil // keep what we have
	}
	recs := res.recs
	if res.withdrawn || res.gone {
		recs = nil
	}
	for shard, rec := range recs {
		if err := r.put(shard, res.id, rec); err != nil {
			return err
		}
	}
	for _, shard := range r.shards {
		if _, ok := recs[shard]; ok {
			continue
		}
		deleted, err := r.env.Store.Delete(r.s.name, shard, res.id, r.env.Seq)
		if err != nil {
			return err
		}
		if deleted {
			r.stats.Deletes++
		}
	}
	return nil
}
