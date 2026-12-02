// Command flare-pipeline builds the signed Flare advisory feed.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/pipeline"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/source/cvelist"
	"github.com/deiu/flare/internal/store"
	"github.com/deiu/flare/internal/upload"
)

// Exit codes.
const (
	exitOK           = 0
	exitFatal        = 1 // store, signing key, config, mapping or publish error
	exitSourceFailed = 2 // the run published, but one or more sources failed
	exitLocked       = 3 // another run holds the lock
	exitShardDrop    = 4 // the publish or the upload was refused because shards lost many records
	exitNotUploaded  = 5 // the run published the feed in the local folder, but the upload failed
	// exitBucketAhead: the store is behind the bucket (or the bucket holds
	// other bytes at the same seq), so the local state has diverged from the
	// public feed. The feed workflow must not save it: a save would replace
	// the good state in the state bucket with a stale one.
	exitBucketAhead   = 6
	exitUsage         = 64 // no subcommand, unknown subcommand or bad flags
	defaultServeAddr  = "127.0.0.1:8787"
	defaultRunsLimit  = 20
	defaultConfigPath = "pipeline.yaml"
	// defaultTimeout ends a stalled run, so it cannot hold the lock forever.
	// A full run takes a few minutes.
	defaultTimeout = 3 * time.Hour
)

const usage = "usage: flare-pipeline <run|runs|upload|serve|keygen|mapping-candidates> [flags]"

var subcommands = []string{"run", "runs", "upload", "serve", "keygen", "mapping-candidates"}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	os.Exit(dispatch(os.Args[1:], os.Stdout, os.Stderr))
}

// cmdFlags holds the parsed flags of one subcommand.
type cmdFlags struct {
	config, query, addr, only         string
	full, acceptDrops, sources, check bool
	publishOnly                       bool
	nice, limit                       int
	timeout                           time.Duration
}

// newFlagSet returns the flag set of subcommand name, bound to f.
func newFlagSet(name string, f *cmdFlags, stderr io.Writer) *flag.FlagSet {
	set := flag.NewFlagSet(name, flag.ContinueOnError)
	set.SetOutput(stderr)
	set.StringVar(&f.config, "config", defaultConfigPath, "path to the configuration file")
	switch name {
	case "run":
		set.BoolVar(&f.full, "full", false, "force a full sync of every source")
		set.BoolVar(&f.acceptDrops, "accept-drops", false, "publish even when shards lost many records since the last publish (this run only)")
		set.StringVar(&f.only, "only", "", "comma-separated sources to run (signals always runs)")
		set.IntVar(&f.nice, "nice", 10, "process priority to set (0 keeps the current priority)")
		set.DurationVar(&f.timeout, "timeout", defaultTimeout, "stop the run after this time (0 means no limit)")
		set.BoolVar(&f.publishOnly, "publish-only", false, "publish the feed in the local folder and leave the upload to a later \"flare-pipeline upload\" (needs upload.enabled)")
	case "runs":
		set.IntVar(&f.limit, "limit", defaultRunsLimit, "how many of the newest runs to show")
		set.BoolVar(&f.sources, "sources", false, "also show one line for each source of each run")
	case "upload":
		set.BoolVar(&f.acceptDrops, "accept-drops", false, "upload even when shards of the bucket lost many records (this upload only)")
		set.DurationVar(&f.timeout, "timeout", defaultUploadTimeout, "stop the upload or the check after this time (0 means no limit)")
		set.BoolVar(&f.check, "check", false, "only check that every file of the manifest of the bucket is there, and print the curl lines for public_url")
	case "serve":
		set.StringVar(&f.addr, "addr", defaultServeAddr, "address to serve the feed folder on")
	case "mapping-candidates":
		set.StringVar(&f.query, "query", "", "text to look for in CVE vendor and product names")
	}
	return set
}

func dispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return exitUsage
	}
	name := args[0]
	if !slices.Contains(subcommands, name) {
		fmt.Fprintf(stderr, "flare-pipeline: unknown subcommand %q\n%s\n", name, usage)
		return exitUsage
	}
	var f cmdFlags
	set := newFlagSet(name, &f, stderr)
	if err := set.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-pipeline %s: unexpected arguments %v\n", name, set.Args())
		return exitUsage
	}
	switch name {
	case "run":
		return runCmd(f, stdout, stderr)
	case "runs":
		return runsCmd(f, stdout, stderr)
	case "upload":
		if f.check {
			return uploadCheckCmd(f.config, f.timeout, stdout, stderr)
		}
		return uploadCmd(f, stdout, stderr)
	case "serve":
		return serveCmd(f.config, f.addr, stderr)
	case "keygen":
		return keygenCmd(f.config, stdout, stderr)
	default:
		return mappingCandidates(f.config, f.query, stdout, stderr)
	}
}

// splitOnly parses the --only list.
func splitOnly(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func runCmd(f cmdFlags, stdout, stderr io.Writer) int {
	cfg, err := config.Load(f.config)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}
	// With the upload off there is no later upload to leave the work to, so
	// the flag is a mistake in the command line. It is refused before any
	// folder, lock or store is made.
	if f.publishOnly && !cfg.Upload.Enabled {
		fmt.Fprintf(stderr, "flare-pipeline run: --publish-only needs upload.enabled true in %s\n", f.config)
		return exitUsage
	}
	only := splitOnly(f.only)
	names, err := pipeline.Sources(cfg, only)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline run: --only: %v\n", err)
		return exitUsage
	}
	if err := os.MkdirAll(filepath.Dir(cfg.DBPath), 0o700); err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}
	release, err := lock.Acquire(cfg.DBPath + ".lock")
	if errors.Is(err, lock.ErrLocked) {
		fmt.Fprintln(stderr, "flare-pipeline: another run is in progress")
		return exitLocked
	}
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}
	defer release()
	if f.nice != 0 {
		if err := syscall.Setpriority(syscall.PRIO_PROCESS, 0, f.nice); err != nil {
			slog.Warn("could not lower the process priority", "nice", f.nice, "error", err)
		}
	}
	if err := os.MkdirAll(cfg.OutDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore the default handling, so that a second
	// Control-C ends the process at once.
	go func() { <-sigCtx.Done(); stop() }()
	ctx := sigCtx
	if f.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(sigCtx, f.timeout, fmt.Errorf("run deadline of %v passed", f.timeout))
		defer cancel()
	}
	rep, err := pipeline.Run(ctx, cfg, pipeline.Options{Full: f.full, Only: only, AcceptDrops: f.acceptDrops, PublishOnly: f.publishOnly})
	printSummary(stdout, names, rep)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
	}
	for _, e := range []error{err, rep.UploadErr} {
		if h := hintFor(e); h != "" {
			fmt.Fprintln(stderr, h)
		}
	}
	return exitCode(rep, err)
}

// printSummary prints one line per source that ran, in run order, with its
// duration and downloads, the manifest sequence number when the run published,
// one line per shard loss that withdrawals let through, one line per shard
// drop that refused the publish, with what the owner can do about it, and a
// last line with the duration of the whole run.
func printSummary(w io.Writer, names []string, rep pipeline.Report) {
	for _, n := range names {
		st, ok := rep.Stats[n]
		if !ok {
			continue
		}
		line := fmt.Sprintf("%s puts=%d deletes=%d warnings=%d", n, st.Puts, st.Deletes, st.Warnings)
		if sr, ok := rep.Sources[n]; ok {
			line += sourceFields(sr)
		}
		if err := rep.Errors[n]; err != nil {
			line += " error: " + err.Error()
		}
		fmt.Fprintln(w, line)
	}
	if rep.Manifest.Seq != 0 {
		fmt.Fprintf(w, "manifest seq=%d\n", rep.Manifest.Seq)
	}
	// A loss that withdrawals upstream explain went out with no check by
	// the owner, so the summary names it (R785).
	for _, x := range rep.Excused {
		fmt.Fprintf(w, "accepted: shard %s lost %d records, %d withdrawn upstream\n", x.Shard, x.Was-x.Now, x.Withdrawn)
	}
	printUpload(w, rep.UploadRan, rep.Upload, rep.UploadDuration, rep.UploadErr)
	if rep.UploadLater {
		fmt.Fprintln(w, "upload left to a later step: run flare-pipeline upload")
	}
	if rep.CompactNote != "" {
		fmt.Fprintln(w, rep.CompactNote)
	}
	if rep.CompactErr != nil {
		fmt.Fprintf(w, "compact error: %v\n", rep.CompactErr)
	}
	printDrops(w, rep.Drops)
	if !rep.End.IsZero() {
		var runs []store.SourceRun
		for _, n := range names {
			if sr, ok := rep.Sources[n]; ok {
				runs = append(runs, sr)
			}
		}
		line := "run duration=" + roundDuration(rep.End.Sub(rep.Start))
		if rep.PublishDuration > 0 {
			line += " publish_duration=" + roundDuration(rep.PublishDuration)
		}
		if rep.CompactDuration > 0 {
			line += " compact_duration=" + roundDuration(rep.CompactDuration)
		}
		fmt.Fprintln(w, line+totalFields(runs))
	}
}

// printDrops prints one line per shard that refused a publish or an upload,
// with what the owner can do about it.
func printDrops(w io.Writer, drops []publish.Drop) {
	for _, d := range drops {
		fmt.Fprintf(w, "refused: shard %s has %d records, the last publish had %d; check the source, or run again with --accept-drops\n",
			d.Shard, d.Now, d.Was)
	}
}

// printUpload prints the line of an upload that ran: its counts and duration,
// or its error. It prints nothing when the upload did not run. A refused
// upload has its own "refused:" lines, so it gets no error line here.
func printUpload(w io.Writer, ran bool, st upload.Stats, d time.Duration, err error) {
	switch {
	case !ran:
	case errors.Is(err, publish.ErrShardDrop):
	case err != nil:
		fmt.Fprintf(w, "upload error: %v\n", err)
	default:
		fmt.Fprintf(w, "upload files=%d bytes=%s deleted=%d duration=%s\n", st.Files, humanBytes(st.Bytes), st.Deleted, roundDuration(d))
	}
}

// roundDuration shows d in whole seconds, or in milliseconds below one second.
func roundDuration(d time.Duration) string {
	if d < time.Second {
		return d.Round(time.Millisecond).String()
	}
	return d.Round(time.Second).String()
}

// humanBytes shows n with a decimal unit (1000 bytes to the KB).
func humanBytes(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	f, suffix := float64(n), "B"
	for _, u := range []string{"KB", "MB", "GB", "TB"} {
		f /= unit
		suffix = u
		if f < unit {
			break
		}
	}
	return fmt.Sprintf("%.1f%s", f, suffix)
}

// sourceFields are the words that follow the counts of a source line, with a
// leading space each: the duration, the downloads, the waits of the rate
// limit (only when something waited) and the early stop for a rate limit.
// A count that is unknown (a Git source) says unknown, not 0.
func sourceFields(sr store.SourceRun) string {
	out := " duration=" + roundDuration(sr.Duration)
	if sr.Bytes == store.Unknown {
		out += " bytes=unknown"
	} else {
		out += " bytes=" + humanBytes(sr.Bytes)
	}
	if sr.Requests == store.Unknown {
		out += " requests=unknown"
	} else {
		out += fmt.Sprintf(" requests=%d", sr.Requests)
	}
	out += waitFields(sr.LimiterWait, sr.LimiterBlocked, sr.RateLimitBackoff)
	if sr.RateLimitStop {
		out += fmt.Sprintf(" rate_limit_stop skipped=%d", sr.Skipped)
	}
	return out
}

// waitFields shows the rate limit waits, and nothing when there were none.
func waitFields(wait time.Duration, waits int64, backoff time.Duration) string {
	if waits == 0 && backoff == 0 {
		return ""
	}
	return fmt.Sprintf(" limiter_wait=%s limiter_waits=%d rate_limit_backoff=%s",
		roundDuration(wait), waits, roundDuration(backoff))
}

// totalFields are the downloads and rate limit waits of all the sources of a
// run. A source with unknown counts adds nothing to the sums.
func totalFields(srcs []store.SourceRun) string {
	var bytes, reqs, waits int64
	var wait, backoff time.Duration
	for _, sr := range srcs {
		if sr.Bytes != store.Unknown {
			bytes += sr.Bytes
		}
		if sr.Requests != store.Unknown {
			reqs += sr.Requests
		}
		wait += sr.LimiterWait
		waits += sr.LimiterBlocked
		backoff += sr.RateLimitBackoff
	}
	return fmt.Sprintf(" bytes=%s requests=%d", humanBytes(bytes), reqs) + waitFields(wait, waits, backoff)
}

// runsCmd prints the run history of the database. It only reads: it takes no
// lock, so it works while a run is going, and it makes no file.
func runsCmd(f cmdFlags, stdout, stderr io.Writer) int {
	if f.limit < 1 {
		fmt.Fprintln(stderr, "flare-pipeline runs: --limit must be 1 or more")
		return exitUsage
	}
	cfg, err := config.Load(f.config)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}
	runs, err := store.ReadRuns(cfg.DBPath, f.limit)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline runs: %v\n", err)
		return exitFatal
	}
	if len(runs) == 0 {
		fmt.Fprintln(stdout, "no runs recorded yet")
		return exitOK
	}
	for _, r := range runs {
		kind := "incremental"
		if r.Full {
			kind = "full"
		}
		failed := 0
		// A source that was cut short by a stop or a store failure is not a
		// failed source, as in the exit code of the run.
		if r.Result == store.ResultPublished || r.Result == store.ResultPartial || r.Result == store.ResultRefused || r.Result == store.ResultNotUploaded ||
			r.Result == store.ResultUploadLater {
			for _, sr := range r.Sources {
				if sr.Error != "" {
					failed++
				}
			}
		}
		upRan := r.Upload != (store.UploadRun{})
		upFields := ""
		if upRan {
			upFields = fmt.Sprintf(" upload_files=%d upload_bytes=%s upload_deleted=%d",
				r.Upload.Files, humanBytes(r.Upload.Bytes), r.Upload.Deleted)
		}
		fmt.Fprintf(stdout, "%s duration=%s %s %s seq=%d failed_sources=%d%s%s\n",
			r.Start.Local().Format("2006-01-02 15:04:05"), roundDuration(r.End.Sub(r.Start)),
			kind, r.Result, r.Seq, failed, totalFields(r.Sources), upFields)
		if !f.sources {
			continue
		}
		if r.Error != "" {
			fmt.Fprintf(stdout, "  error: %s\n", r.Error)
		}
		if r.Upload.Error != "" {
			fmt.Fprintf(stdout, "  upload error: %s\n", r.Upload.Error)
		}
		for _, sr := range r.Sources {
			line := fmt.Sprintf("  %s puts=%d deletes=%d warnings=%d%s", sr.Name, sr.Puts, sr.Deletes, sr.Warnings, sourceFields(sr))
			if sr.Error != "" {
				line += " error: " + sr.Error
			}
			fmt.Fprintln(stdout, line)
		}
	}
	return exitOK
}

// exitCode maps the outcome of pipeline.Run to the process exit code.
func exitCode(rep pipeline.Report, err error) int {
	switch {
	case errors.Is(err, pipeline.ErrUnknownSource):
		return exitUsage
	// Before the generic case: a refused publish is not a broken pipeline,
	// and launchd logs must tell the two apart.
	case errors.Is(err, publish.ErrShardDrop):
		return exitShardDrop
	// Before the fatal and upload cases: the bucket is ahead before the run
	// (err) or at the upload after a local publish (rep.UploadErr), and
	// either way the local state is diverged and must not be saved.
	case errors.Is(err, upload.ErrBucketAhead), errors.Is(rep.UploadErr, upload.ErrBucketAhead):
		return exitBucketAhead
	case err != nil:
		return exitFatal
	// Before the failed sources: a stuck public feed must show in the log
	// even when a source failed too (R392).
	case rep.UploadErr != nil:
		return exitNotUploaded
	case len(rep.Errors) > 0:
		return exitSourceFailed
	default:
		return exitOK
	}
}

func serveCmd(configPath, addr string, stderr io.Writer) int {
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           http.FileServer(http.Dir(cfg.OutDir)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	slog.Info("serving the feed", "addr", addr, "dir", cfg.OutDir)
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintf(stderr, "flare-pipeline serve: %v\n", err)
		return exitFatal
	}
	return exitOK
}

func keygenCmd(configPath string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}
	if err := os.MkdirAll(filepath.Dir(cfg.SigningKey), 0o700); err != nil {
		fmt.Fprintf(stderr, "flare-pipeline keygen: %v\n", err)
		return exitFatal
	}
	pub := cfg.SigningKey + ".pub"
	if err := feed.GenerateKeyFiles(cfg.SigningKey, pub); err != nil {
		fmt.Fprintf(stderr, "flare-pipeline keygen: %v\n", err)
		return exitFatal
	}
	fmt.Fprintf(stdout, "private key: %s\npublic key: %s\n", cfg.SigningKey, pub)
	return exitOK
}

// mappingCandidates prints the vendor and product pairs of the cached CVE
// baseline that contain query.
func mappingCandidates(configPath, query string, stdout, stderr io.Writer) int {
	if query == "" {
		fmt.Fprintln(stderr, "flare-pipeline mapping-candidates: --query is required")
		return exitUsage
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}
	baseline := filepath.Join(cfg.CacheDir, "cvelist", "baseline.zip")
	if _, err := os.Stat(baseline); errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(stderr, "no cached CVE baseline; run a full cvelist sync first")
		return exitFatal
	}
	if err := cvelist.Candidates(baseline, query, stdout); err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return exitFatal
	}
	return exitOK
}
