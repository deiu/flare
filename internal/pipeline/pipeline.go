// Package pipeline runs every source into the store, one after the other, and
// then publishes the signed feed.
package pipeline

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"slices"
	"time"

	"github.com/deiu/flare/internal/appguide"
	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/source/appsrc"
	"github.com/deiu/flare/internal/source/chromerel"
	"github.com/deiu/flare/internal/source/cvelist"
	"github.com/deiu/flare/internal/source/eol"
	"github.com/deiu/flare/internal/source/epss"
	"github.com/deiu/flare/internal/source/homebrew"
	"github.com/deiu/flare/internal/source/kev"
	"github.com/deiu/flare/internal/source/mappingsrc"
	"github.com/deiu/flare/internal/source/nodejs"
	"github.com/deiu/flare/internal/source/nvd"
	"github.com/deiu/flare/internal/source/osv"
	"github.com/deiu/flare/internal/source/signals"
	"github.com/deiu/flare/internal/source/sofa"
	"github.com/deiu/flare/internal/store"
	"github.com/deiu/flare/internal/upload"
	mappingdata "github.com/deiu/flare/mapping"
)

// signalsName is the source that always runs: it derives the kev, epss and
// severity shards (and the signals shard while legacy_signals is true) from
// the facts the other sources stored.
const signalsName = "signals"

// gitOnlySources are the sources whose data comes only through Git, which
// does not use the fetch client, so their download counts are unknown (R298).
var gitOnlySources = map[string]bool{"homebrew": true}

// ErrBucketUnreadable means the run could not read the seq of the bucket and
// must know it: a new store, with no run and no feed folder, or else its
// first seq could be one that the bucket already holds; and any store with
// Options.PublishOnly. Such a run uses one seq, and the early save of the
// workflow keeps it. A stale store that cannot see the bucket would thus
// gain one seq with each run, pass the seq of the bucket after enough runs,
// and then publish over it (R839).
var ErrBucketUnreadable = errors.New("the bucket could not be read")

// ErrUnknownSource means Options.Only names a source that is not in the run.
var ErrUnknownSource = errors.New("unknown source")

// Options controls one run.
type Options struct {
	Full bool     // force a full sync of every source
	Only []string // run only these sources (and signals); empty runs all
	// AcceptDrops publishes even when shards lost many records since the
	// last publish (ruling R68). The owner sets it for one run, after a look
	// at the source.
	AcceptDrops bool
	// PublishOnly stops the run after the local publish and the compaction,
	// and leaves the upload to a later "flare-pipeline upload" (R839). The
	// feed workflow saves the state between the two, so the saved state is
	// never behind the bucket. It needs upload.enabled; the command refuses
	// it with the upload off.
	PublishOnly bool
}

// Report is the outcome of one run.
type Report struct {
	Seq      int64
	Stats    map[string]source.Stats // per source that ran
	Errors   map[string]error        // per source that failed
	Manifest feed.Manifest           // the published manifest
	// CompactNote says why the full VACUUM was skipped (low disk space), and
	// CompactErr is the error of the compaction. Both come after a publish
	// that already succeeded, so neither fails the run or changes the exit
	// code.
	CompactNote string
	CompactErr  error
	// Drops lists the shards that lost many records when the publish was
	// refused for them, or when the upload was refused for them by the drop
	// check against the bucket (the local feed is then published); Run
	// returns the *publish.DropError in both cases.
	Drops []publish.Drop
	// Excused lists the shards whose loss the drop check would refuse, but
	// that records withdrawn upstream explain, so the publish went out
	// (R785).
	Excused []publish.Excused
	// Start and End are the times of the run on the injected clock. They are
	// set on every return, also when the run failed or stopped.
	Start, End time.Time
	// Sources has the timing and the download counts of each source that ran
	// (the same keys as Stats), and PublishDuration and CompactDuration are
	// the times of those two steps; both are zero when the step did not run.
	Sources                          map[string]store.SourceRun
	PublishDuration, CompactDuration time.Duration
	// Upload, UploadDuration and UploadErr are the upload of the published
	// feed to the bucket. They stay zero when upload.enabled is false or the
	// run did not publish. An upload error does not stop the run, because
	// the local feed is published; the result is then not_uploaded. A failed
	// changes.atom or NOTICE.md is not an upload error (R385, R420).
	Upload         upload.Stats
	UploadDuration time.Duration
	UploadErr      error
	// UploadRan is true when the upload step ran, also for one that did
	// nothing because the bucket was current.
	UploadRan bool
	// UploadLater is true when the run published with Options.PublishOnly
	// and left the upload to a later step; the result is then upload_later.
	UploadLater bool
}

// hooks holds what tests replace.
type hooks struct {
	log     *slog.Logger
	retries int // fetch.Options.Retries
	now     func() time.Time
	sources func(config.Config) []source.Source
	compact func(st *store.Store, full bool) (string, error)
	// upload sends the published feed to the bucket. Tests point the client
	// at a fake S3 server through upload.endpoint, so the default is used.
	upload func(ctx context.Context, st *store.Store, c *upload.Client, o upload.Options, now time.Time) (upload.Stats, error)
}

func defaultHooks() hooks {
	return hooks{log: slog.Default(), now: time.Now, sources: allSources,
		compact: func(st *store.Store, full bool) (string, error) { return st.Compact(full) },
		upload:  upload.Upload}
}

// allSources returns every source in run order.
func allSources(cfg config.Config) []source.Source {
	out := []source.Source{mappingsrc.New(), appsrc.New(), cvelist.New()}
	for _, eco := range cfg.OSVEcosystems {
		out = append(out, osv.New(eco))
	}
	return append(out, homebrew.New(), nodejs.New(), sofa.New(), kev.New(), epss.New(), nvd.New(), eol.New(), chromerel.New(), signals.New())
}

// Sources returns the names of the sources a run with only would sync, in
// run order. An empty only selects every source; signals is always selected.
// A name that is not a source of cfg gives an error that wraps
// ErrUnknownSource.
func Sources(cfg config.Config, only []string) ([]string, error) {
	srcs, err := selectSources(allSources(cfg), only)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(srcs))
	for i, s := range srcs {
		names[i] = s.Name()
	}
	return names, nil
}

func selectSources(all []source.Source, only []string) ([]source.Source, error) {
	if len(only) == 0 {
		return all, nil
	}
	for _, n := range only {
		if !slices.ContainsFunc(all, func(s source.Source) bool { return s.Name() == n }) {
			return nil, fmt.Errorf("%w %q", ErrUnknownSource, n)
		}
	}
	var out []source.Source
	for _, s := range all {
		if s.Name() == signalsName || slices.Contains(only, s.Name()) {
			out = append(out, s)
		}
	}
	return out, nil
}

// loadMapping loads the mapping file at path, or the mapping built into the
// binary when path is empty.
func loadMapping(path string) (*mapping.Mapping, error) {
	if path == "" {
		return mapping.Parse(mappingdata.Products, "built-in products.yaml")
	}
	return mapping.Load(path)
}

// loadApps loads the app guidance file at path, or the file built into the
// binary when path is empty.
func loadApps(path string) (*appguide.Guides, error) {
	if path == "" {
		return appguide.Parse(mappingdata.Apps, "built-in apps.yaml")
	}
	return appguide.Load(path)
}

// Run syncs the selected sources into the store at cfg.DBPath, then publishes
// the feed to cfg.OutDir.
//
// The signing key, the mapping and the app guidance are loaded first, so a bad key fails the run
// before any download. A source error is logged and recorded in
// Report.Errors, and the run goes on; the source keeps what it stored before.
// If the store fails its check after a source error, or ctx ends, the run
// stops without publishing and Run returns an error. Publish runs after the
// sources, also when some of them failed. A failure to delete old feed files
// is only logged. A publish refused because shards lost many records sets
// Report.Drops and returns the error (ruling R68).
//
// The upload runs after a publish that worked and before the compaction. An
// upload error does not stop the run: it is in Report.UploadErr, the result is
// not_uploaded and the compaction still runs, because the local feed is
// published. An upload that the drop check against the bucket refuses sets
// Report.Drops and returns the *publish.DropError, after the compaction. A
// changes.atom or NOTICE.md that did not go up is only logged (R385, R420). A bad credentials
// file, a bucket that is ahead of the store and, for a new store or with
// Options.PublishOnly, a bucket that cannot be read fail the run before any
// source runs. With Options.PublishOnly the run skips the upload and keeps
// the withdrawals for it (R839).
//
// The caller must hold the run lock.
func Run(ctx context.Context, cfg config.Config, o Options) (Report, error) {
	return run(ctx, cfg, o, defaultHooks())
}

func run(ctx context.Context, cfg config.Config, o Options, h hooks) (rep Report, err error) {
	start := h.now()
	// Every return carries the start and the end, also one before the store
	// is open. The recording defer below sets End first, for the same value
	// in the report and in the history.
	defer func() {
		if rep.End.IsZero() {
			rep.Start, rep.End = start, h.now()
		}
	}()
	srcs, err := selectSources(h.sources(cfg), o.Only)
	if err != nil {
		return rep, err
	}
	key, err := feed.LoadPrivateKey(cfg.SigningKey)
	if err != nil {
		return rep, fmt.Errorf("load signing key: %w", err)
	}
	// The next key is read with the signing key, so a bad file fails before
	// any download.
	fields, err := feedFields(cfg, key)
	if err != nil {
		return rep, err
	}
	m, err := loadMapping(cfg.MappingFile)
	if err != nil {
		return rep, err
	}
	// A bad apps file stops the run here, before any download, so the old
	// feed stays, as with a bad mapping.
	apps, err := loadApps(cfg.AppsFile)
	if err != nil {
		return rep, err
	}
	// With the upload off there is no client and no credentials file: the
	// run sends no request to the upload endpoint (spec 5.13). With it on,
	// a bad credentials file fails here, before any download.
	var uc *upload.Client
	if cfg.Upload.Enabled {
		uc, err = NewUploadClient(cfg, h.retries, h.now)
		if err != nil {
			return rep, err
		}
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return rep, fmt.Errorf("open store: %w", err)
	}
	defer func() {
		if cerr := st.Close(); cerr != nil {
			// Only logged: the next run opens the store again.
			h.log.Warn("could not close the store", "error", cerr)
		}
	}()
	// The run history: one row for every run that got as far as the store,
	// on every return. A failed record is only a warning, never a change of
	// the exit code or of the result of the run. It runs before the store is
	// closed.
	var tried int64           // the seq this run tried, 0 while unknown
	var ran []store.SourceRun // the sources that ran, in run order
	var upRan bool            // the upload step ran, so the history gets its fields
	defer func() {
		// A panic outside a source (publish, compaction) is recorded as a
		// failed run, then goes on up: the history must not lose the run, and
		// the panic must not be hidden.
		pv := recover()
		rep.Start, rep.End = start, h.now()
		rec := store.RunRecord{
			Start: rep.Start, End: rep.End, Full: o.Full, Seq: tried,
			Result: resultOf(ctx, rep, err), Publish: rep.PublishDuration, Compact: rep.CompactDuration,
			Sources: ran,
		}
		if upRan {
			rec.Upload = store.UploadRun{Duration: rep.UploadDuration, Files: rep.Upload.Files,
				Bytes: rep.Upload.Bytes, Deleted: rep.Upload.Deleted}
			if rep.UploadErr != nil {
				rec.Upload.Error = rep.UploadErr.Error()
			}
		}
		if err != nil {
			rec.Error = err.Error()
		}
		if pv != nil {
			rec.Result, rec.Error = store.ResultFailed, fmt.Sprintf("panic: %v", pv)
			h.log.Error("the run panicked", "panic", pv, "stack", string(debug.Stack()))
		}
		if rerr := st.RecordRun(rec); rerr != nil {
			h.log.Warn("could not record the run in the history", "error", rerr)
		}
		if pv != nil {
			panic(pv)
		}
	}()
	// Publish refuses a seq that is not after the feed; check it before the
	// sources, so a store that is behind the feed does not cost a whole run.
	// Check before BeginRun: a refused run must not use up a seq, or enough
	// refused runs would let a stale store publish over the feed.
	last, err := st.LastRunSeq()
	if err != nil {
		return rep, fmt.Errorf("read the run seq: %w", err)
	}
	fseq, feedUp, ferr := publish.FeedSeq(cfg.OutDir)
	if ferr != nil {
		return rep, fmt.Errorf("read the published feed: %w", ferr)
	} else if tried = last + 1; feedUp && tried <= fseq {
		return rep, fmt.Errorf("%w: the feed in %s is at seq %d but this run would be seq %d; "+
			"pipeline.db at %s is older than the feed (deleted or restored?). Restore the newer pipeline.db, "+
			"or move the feed folder away to start a new feed (engines must then be reset)",
			publish.ErrSeqBehindFeed, cfg.OutDir, fseq, last+1, cfg.DBPath)
	}
	// The bucket is read before BeginRun for the same reason. A bucket that
	// cannot be read is only a warning for a whole run: Upload reads it again
	// before its first PUT and stops there if it is ahead. A publish-only run
	// has no upload of its own, and the workflow saves its state before the
	// upload, so it must see the bucket before it uses a seq (R839).
	if uc != nil {
		braw, bseq, bok, berr := upload.BucketManifest(ctx, uc)
		switch {
		case berr != nil:
			if last == 0 && !feedUp {
				// A new store cannot publish a seq that the bucket may
				// already hold: it would be refused for ever after.
				return rep, fmt.Errorf("%w: the first run of a new store needs the seq of the bucket: %w", ErrBucketUnreadable, berr)
			}
			if o.PublishOnly {
				return rep, fmt.Errorf("%w: a publish-only run needs the seq of the bucket: %w", ErrBucketUnreadable, berr)
			}
			h.log.Warn("could not read the manifest of the bucket; the upload checks again", "error", berr)
		case bok && last == 0 && !feedUp:
			// A new store with no feed folder (a new Mac) goes on after the
			// bucket, so its first seq is above every seq that went out.
			if err := st.StartAfter(bseq); err != nil {
				return rep, fmt.Errorf("start after the seq of the bucket: %w", err)
			}
			tried = bseq + 1
		case bok && tried <= bseq:
			return rep, fmt.Errorf("%w: the bucket is at seq %d but this run would be seq %d; "+
				"pipeline.db at %s is older than the bucket (deleted or restored?). "+
				"Move pipeline.db and the feed folder away, so that the next run starts after the bucket",
				upload.ErrBucketAhead, bseq, tried, cfg.DBPath)
		case bok && feedUp && bseq == fseq:
			// The bucket is at the seq of the local feed, so it must hold the
			// manifest that this store published. Other bytes mean that
			// another writer published that seq. Upload refuses other bytes
			// only at the seq that it sends, and this run would send the next
			// one, so the feed of the other writer would be replaced with no
			// error. Stop before a seq is used: no state is saved then, and
			// every run stops here until the owner has stopped the other
			// writer (R839).
			local, lerr := upload.LocalManifest(cfg.OutDir)
			if lerr != nil {
				return rep, fmt.Errorf("read the published feed: %w", lerr)
			}
			if !bytes.Equal(local, braw) {
				return rep, fmt.Errorf("%w: the bucket holds seq %d with other bytes than the feed in %s, "+
					"so another writer published that seq. Stop the other writer before the next run",
					upload.ErrBucketAhead, bseq, cfg.OutDir)
			}
		}
	}
	seq, err := st.BeginRun()
	if err != nil {
		return rep, fmt.Errorf("begin run: %w", err)
	}
	tried = seq
	rep = Report{Seq: seq, Stats: map[string]source.Stats{}, Errors: map[string]error{}, Sources: map[string]store.SourceRun{}}

	withKey := cfg.NVD.APIKeyEnv != "" && os.Getenv(cfg.NVD.APIKeyEnv) != ""
	env := &source.Env{
		Store: st,
		Fetch: fetch.New(fetch.Options{
			Concurrency: cfg.HTTPConcurrency,
			RateLimits:  map[string]fetch.Limit{nvd.Host: nvd.Limit(withKey)},
			Retries:     h.retries,
		}),
		Cfg:     cfg,
		Mapping: m,
		Apps:    apps,
		Seq:     seq,
		Full:    o.Full,
		Log:     h.log,
		Workers: cfg.Workers,
	}
	h.log.Info("run started", "seq", seq, "full", o.Full, "sources", len(srcs))
	for _, s := range srcs {
		name := s.Name()
		sstart := h.now()
		before := env.Fetch.Metrics()
		stats, serr := syncSource(ctx, s, env)
		sr := sourceRun(name, h.now().Sub(sstart), stats, env.Fetch.Metrics().Sub(before), serr)
		rep.Stats[name] = stats
		rep.Sources[name] = sr
		ran = append(ran, sr)
		if serr == nil {
			h.log.Info("source done", append([]any{"source", name, "puts", stats.Puts, "deletes", stats.Deletes,
				"warnings", stats.Warnings, "duration", sr.Duration}, sourceLogAttrs(sr)...)...)
			continue
		}
		if ctx.Err() != nil {
			return rep, fmt.Errorf("run stopped during %s: %w", name, context.Cause(ctx))
		}
		if perr := st.Ping(); perr != nil {
			return rep, fmt.Errorf("store failed during %s: %w", name, errors.Join(serr, perr))
		}
		rep.Errors[name] = serr
		h.log.Error("source failed", append([]any{"source", name, "error", serr, "duration", sr.Duration},
			sourceLogAttrs(sr)...)...)
		var pe *source.PanicError
		if errors.As(serr, &pe) {
			h.log.Error("source panic stack", "source", name, "stack", string(pe.Stack))
		}
	}

	pstart := h.now()
	man, excused, err := publish.PublishWithExcused(st, cfg.OutDir, seq, key, cfg.DeltaRetention, pstart.UTC(), o.AcceptDrops, fields)
	rep.PublishDuration = h.now().Sub(pstart)
	if de := (*publish.DropError)(nil); errors.As(err, &de) {
		// The sources kept what they stored; the next run publishes it once
		// the counts are back, or with AcceptDrops. There is no compaction,
		// as after any failed publish.
		rep.Drops = de.Drops
		h.log.Error("publish refused: shards lost many records", "error", err)
	}
	// Publish returns one error that can wrap all three of these, and the
	// feed is complete either way. The changelog (R385) and the notice of
	// the source licenses (R420) are for people, so a failure to write them
	// is only a warning.
	cleanup, changelog := errors.Is(err, publish.ErrCleanup), errors.Is(err, publish.ErrChangelog)
	notice := errors.Is(err, publish.ErrNotice)
	if changelog {
		h.log.Warn("changes.atom not written; the next run tries again", "error", err)
	}
	if notice {
		h.log.Warn("NOTICE.md not written; the next run tries again", "error", err)
	}
	if cleanup {
		h.log.Warn("old feed files not deleted; the next run tries again", "error", err)
	}
	if cleanup || changelog || notice {
		err = nil
	}
	if err != nil {
		return rep, err
	}
	rep.Manifest = man
	// A loss that withdrawals upstream explain goes out with no check by the
	// owner (R785), so the log and the summary name each one.
	rep.Excused = excused
	for _, x := range excused {
		h.log.Info("a loss of withdrawn records is accepted", "shard", x.Shard,
			"lost", x.Was-x.Now, "withdrawn", x.Withdrawn, "was", x.Was, "now", x.Now)
	}
	if uc == nil {
		// With no upload, no later check compares with a manifest older
		// than this one, so the withdrawals up to it are spent. A row left
		// by a failure is harmless: each check counts only the rows after
		// the manifest it compares with.
		if perr := st.PruneWithdrawals(man.Seq); perr != nil {
			h.log.Warn("old withdrawals not pruned; the next run tries again", "error", perr)
		}
	}
	// The duration is the run so far; the compaction below comes after it and
	// has its own line.
	h.log.Info("published", "seq", man.Seq, "shards", len(man.Shards), "failed_sources", len(rep.Errors),
		"duration", h.now().Sub(start), "publish_duration", rep.PublishDuration)
	// The upload comes after the publish and before the compaction. The
	// local feed is complete here, so an upload error is recorded and the
	// compaction still runs.
	var uploadDrop error
	if uc != nil && o.PublishOnly {
		// The withdrawals stay: the later upload needs them for its drop
		// check against the bucket, and prunes them (R785).
		rep.UploadLater = true
		h.log.Info("upload left to a later step", "seq", man.Seq)
	} else if uc != nil {
		upRan, rep.UploadRan = true, true
		ustart := h.now()
		rep.Upload, rep.UploadErr = h.upload(ctx, st, uc, UploadOptions(cfg, key, o.AcceptDrops), h.now())
		rep.UploadDuration = h.now().Sub(ustart)
		// A stop signal or the deadline during the upload is a stopped run
		// (exit 1), not a failed upload (exit 5): the owner stopped it, and
		// the compaction must not start after a stop.
		if rep.UploadErr != nil && ctx.Err() != nil {
			h.log.Warn("the run stopped during the upload", "error", rep.UploadErr)
			return rep, fmt.Errorf("run stopped during the upload: %w", context.Cause(ctx))
		}
		switch uerr := rep.UploadErr; {
		case uerr == nil:
			h.log.Info("uploaded", "files", rep.Upload.Files, "bytes", rep.Upload.Bytes,
				"deleted", rep.Upload.Deleted, "upload_duration", rep.UploadDuration)
		case errors.Is(uerr, upload.ErrChangelogUpload) || errors.Is(uerr, upload.ErrNoticeUpload):
			// Like ErrChangelog and ErrNotice: the manifest and every file
			// are up.
			h.log.Warn("changes.atom or NOTICE.md not uploaded; the next run tries again", "error", uerr)
			rep.UploadErr = nil
		case errors.Is(uerr, publish.ErrShardDrop):
			var de *publish.DropError
			if errors.As(uerr, &de) {
				rep.Drops = de.Drops
			}
			uploadDrop = uerr
			h.log.Error("upload refused: shards of the bucket lost many records", "error", uerr)
		default:
			h.log.Error("upload failed; the next run tries again", "error", uerr, "upload_duration", rep.UploadDuration)
		}
	}
	// The feed is out, so a compaction problem is only reported: the next
	// run tries again.
	cstart := h.now()
	rep.CompactNote, rep.CompactErr = h.compact(st, o.Full)
	rep.CompactDuration = h.now().Sub(cstart)
	h.log.Info("compaction done", "compact_duration", rep.CompactDuration)
	if rep.CompactNote != "" {
		h.log.Warn(rep.CompactNote)
	}
	if rep.CompactErr != nil {
		h.log.Warn("could not compact the store", "error", rep.CompactErr)
	}
	// A refused upload returns its error after the compaction, so the
	// command exits as for a refused publish (R68).
	return rep, uploadDrop
}

// syncSource runs one source and turns a panic in its Sync into a
// *source.PanicError, so a bug in one source fails only that source.
func syncSource(ctx context.Context, s source.Source, env *source.Env) (stats source.Stats, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = source.Recovered(v)
		}
	}()
	return s.Sync(ctx, env)
}

// resultOf names the outcome of a run for the history. It follows the exit
// code of the command: published is 0, partial is 2, refused is 4, and
// stopped and failed are 1. not_uploaded (the feed is published locally but
// the upload failed) is exit code 5 and comes before partial, so a failed
// source never hides a failed upload. upload_later (published locally, the
// upload left to a later step) is exit code 0 or 2; the failed sources of the
// run stay in its source rows.
func resultOf(ctx context.Context, rep Report, err error) string {
	switch {
	case errors.Is(err, publish.ErrShardDrop):
		return store.ResultRefused
	case err != nil && ctx.Err() != nil:
		return store.ResultStopped
	case err != nil:
		return store.ResultFailed
	case rep.UploadErr != nil:
		return store.ResultNotUploaded
	case rep.UploadLater:
		return store.ResultUploadLater
	case len(rep.Errors) > 0:
		return store.ResultPartial
	default:
		return store.ResultPublished
	}
}

// sourceRun builds the history row of one source from its timing, its stats
// and what the fetch client counted during it.
func sourceRun(name string, d time.Duration, stats source.Stats, m fetch.Metrics, serr error) store.SourceRun {
	sr := store.SourceRun{
		Name: name, Duration: d, Puts: stats.Puts, Deletes: stats.Deletes, Warnings: stats.Warnings,
		Requests: m.Requests, Bytes: m.Bytes,
		LimiterWait: m.LimiterWait, LimiterBlocked: m.LimiterBlocked, RateLimitBackoff: m.RateLimitBackoff,
		RateLimitStop: stats.RateLimitStop, Skipped: stats.Skipped,
	}
	if gitOnlySources[name] {
		sr.Requests, sr.Bytes = store.Unknown, store.Unknown
	}
	if serr != nil {
		sr.Error = serr.Error()
	}
	return sr
}

// sourceLogAttrs are the log fields for the download counts and the rate
// limit waits of a source. The wait fields show only when something waited.
func sourceLogAttrs(sr store.SourceRun) []any {
	var a []any
	if sr.Bytes != store.Unknown {
		a = append(a, "requests", sr.Requests, "bytes", sr.Bytes)
	}
	if sr.LimiterBlocked > 0 || sr.RateLimitBackoff > 0 {
		a = append(a, "limiter_wait", sr.LimiterWait, "limiter_waits", sr.LimiterBlocked,
			"rate_limit_backoff", sr.RateLimitBackoff)
	}
	if sr.RateLimitStop {
		a = append(a, "rate_limit_stop", true, "skipped", sr.Skipped)
	}
	return a
}

// NewUploadClient returns the client of the bucket in cfg, with the
// credentials read from the file that cfg names. The run and the command
// "flare-pipeline upload" both use it, so the two build the client the same
// way. retries is fetch.Options.Retries; now gives the time of each
// signature.
func NewUploadClient(cfg config.Config, retries int, now func() time.Time) (*upload.Client, error) {
	creds, err := upload.LoadCredentials(cfg.Upload.CredentialsFile)
	if err != nil {
		return nil, err
	}
	return upload.NewClient(cfg.Upload.UploadEndpoint(), cfg.Upload.Bucket, creds,
		fetch.New(fetch.Options{Concurrency: cfg.HTTPConcurrency, Retries: retries}), now), nil
}

// UploadOptions returns the options of one upload of the feed in cfg.OutDir,
// which key signed.
func UploadOptions(cfg config.Config, key ed25519.PrivateKey, acceptDrops bool) upload.Options {
	pub, _ := key.Public().(ed25519.PublicKey)
	return upload.Options{OutDir: cfg.OutDir, Pub: pub, Grace: cfg.Upload.DeleteGrace,
		AcceptDrops: acceptDrops, Retired: retiredShards(cfg)}
}

// retiredShards returns the shards that publish retires for cfg: signals
// when legacy_signals is false, else none. It is the one list to add a
// shard to when another shard ends its overlap (spec 5.7, R383).
func retiredShards(cfg config.Config) []string {
	if cfg.LegacySignals {
		return nil
	}
	return []string{feed.ShardSignals}
}

// feedFields reads the manifest fields from cfg. Retired is not signed: it
// only tells publish which shards to leave out. Filters is no config key: it
// is the filter set that this build's converters apply, so the manifest
// always names the filters that made its records (ruling R521). The next
// key must be a public key that differs from the signing key: announcing the
// key that already signs would be a rotation that changes nothing.
func feedFields(cfg config.Config, signing ed25519.PrivateKey) (publish.Fields, error) {
	f := publish.Fields{ValidFor: cfg.ManifestValidFor, MovedTo: cfg.MovedTo, Retired: retiredShards(cfg), Filters: feed.FilterSet}
	if cfg.NextKey == "" {
		return f, nil
	}
	// A public key file is world readable (keygen writes 0644) and a private
	// one is not (0600). A private key file reads as a valid 32 byte key, so
	// these two checks keep the seed of the next key out of the manifest.
	info, err := os.Stat(cfg.NextKey)
	if err != nil {
		return publish.Fields{}, fmt.Errorf("%w: load next_key: %w", config.ErrFeedField, err)
	}
	if info.Mode().Perm()&0o044 == 0 {
		return publish.Fields{}, fmt.Errorf("%w: next_key is not readable by group or other, so it looks like a private key file", config.ErrFeedField)
	}
	if _, err := os.Stat(cfg.NextKey + ".pub"); err == nil {
		return publish.Fields{}, fmt.Errorf("%w: next_key has a .pub file beside it, so it looks like a private key file", config.ErrFeedField)
	}
	next, err := feed.LoadPublicKey(cfg.NextKey)
	if err != nil {
		return publish.Fields{}, fmt.Errorf("%w: load next_key: %w", config.ErrFeedField, err)
	}
	if next.Equal(signing.Public()) {
		return publish.Fields{}, fmt.Errorf("%w: next_key is the public key of the signing key", config.ErrFeedField)
	}
	// A private key file also reads as 32 bytes. Announcing the seed of the
	// signing key would publish the secret, so refuse that file by name.
	if bytes.Equal(next, signing.Seed()) {
		return publish.Fields{}, fmt.Errorf("%w: next_key is the private key file of the signing key", config.ErrFeedField)
	}
	f.NextKey = base64.StdEncoding.EncodeToString(next)
	return f, nil
}
