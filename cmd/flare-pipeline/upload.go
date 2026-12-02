package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/pipeline"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/store"
	"github.com/deiu/flare/internal/upload"
)

// defaultUploadTimeout ends a stalled upload, so it cannot hold the run lock
// for ever. A full upload of the feed takes minutes.
const defaultUploadTimeout = time.Hour

// hintFor returns what the owner must do about the errors that a retry does
// not fix, or "" for any other error. It is printed on stderr after the
// error, by the run and by the upload command.
func hintFor(err error) string {
	switch {
	case errors.Is(err, pipeline.ErrBucketUnreadable):
		return "flare-pipeline: the first run of a new store, and a run with --publish-only, must read the bucket, to use a seq after it. Check upload.account_id, upload.endpoint, upload.bucket and the credentials file, then run again"
	case errors.Is(err, upload.ErrBucketAhead):
		return "flare-pipeline: a new run does not fix this. Restore the newer pipeline.db and feed folder, or move both away, so that the next run starts after the bucket"
	case errors.Is(err, upload.ErrPathReused):
		return "flare-pipeline: a new run does not fix this. Run \"flare-pipeline upload --check\" to find the file with other bytes, delete that object in the bucket, then run \"flare-pipeline upload\""
	}
	return ""
}

// signalContext returns a context that ends on a stop signal or after
// timeout (0 means no limit). After the first signal the default handling
// comes back, so that a second Control-C ends the process at once.
func signalContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() { <-sigCtx.Done(); stop() }()
	if timeout <= 0 {
		return sigCtx, stop
	}
	ctx, cancel := context.WithTimeoutCause(sigCtx, timeout, fmt.Errorf("deadline of %v passed", timeout))
	return ctx, func() { cancel(); stop() }
}

// uploadRetries is fetch.Options.Retries of the upload commands: 0 is the
// default. Tests set it to -1, so that a failing request does not wait.
var uploadRetries = 0

// uploadClient loads the config and builds the client of the bucket as the run
// does. With upload.enabled false it fails before any file or request: the
// owner asked for an upload that the config turns off.
func uploadClient(configPath, name string, stderr io.Writer) (config.Config, *upload.Client, bool) {
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return cfg, nil, false
	}
	if !cfg.Upload.Enabled {
		fmt.Fprintf(stderr, "flare-pipeline %s: the upload is off; set upload.enabled to true in %s\n", name, configPath)
		return cfg, nil, false
	}
	c, err := pipeline.NewUploadClient(cfg, uploadRetries, time.Now)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline %s: %v\n", name, err)
		return cfg, nil, false
	}
	return cfg, c, true
}

// uploadCmd uploads the local feed to the bucket with no run. It takes the
// run lock, so it never goes at the same time as a run, and it records no run
// in the history. Exit codes: 0, 1 (set up or fatal), 3 (locked), 4 (drop
// refusal), 5 (the upload failed) and 6 (the bucket is ahead).
func uploadCmd(f cmdFlags, stdout, stderr io.Writer) int {
	cfg, client, ok := uploadClient(f.config, "upload", stderr)
	if !ok {
		return exitFatal
	}
	key, err := feed.LoadPrivateKey(cfg.SigningKey)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline upload: load signing key: %v\n", err)
		return exitFatal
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
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline upload: open store: %v\n", err)
		return exitFatal
	}
	defer st.Close()

	ctx, stop := signalContext(f.timeout)
	defer stop()
	start := time.Now()
	stats, err := upload.Upload(ctx, st, client, pipeline.UploadOptions(cfg, key, f.acceptDrops), start)
	dur := time.Since(start)
	if err != nil && ctx.Err() != nil {
		// As in the run: a stop or the deadline is exit 1, not a failed upload.
		fmt.Fprintf(stderr, "flare-pipeline upload: stopped: %v\n", context.Cause(ctx))
		return exitFatal
	}
	return uploadExit(stdout, stderr, stats, dur, err)
}

// uploadExit prints the outcome of one upload and returns the exit code.
func uploadExit(stdout, stderr io.Writer, stats upload.Stats, dur time.Duration, err error) int {
	switch {
	case err == nil:
		printUpload(stdout, true, stats, dur, nil)
		return exitOK
	case errors.Is(err, upload.ErrChangelogUpload) || errors.Is(err, upload.ErrNoticeUpload):
		// As in the run: the manifest and every file are up, only the
		// changelog or the notice is late, and the next upload sends it
		// again.
		printUpload(stdout, true, stats, dur, nil)
		fmt.Fprintf(stderr, "flare-pipeline upload: warning: changes.atom or NOTICE.md did not go up; the next upload tries again: %v\n", err)
		return exitOK
	case errors.Is(err, publish.ErrShardDrop):
		var de *publish.DropError
		if errors.As(err, &de) {
			printDrops(stdout, de.Drops)
		}
		fmt.Fprintf(stderr, "flare-pipeline upload: %v\n", err)
		return exitShardDrop
	case errors.Is(err, upload.ErrBucketAhead):
		// The same code as the run, so that a caller can tell a diverged
		// state from a plain failed upload.
		printUpload(stdout, true, stats, dur, err)
		fmt.Fprintf(stderr, "flare-pipeline upload: %v\n", err)
		fmt.Fprintln(stderr, hintFor(err))
		return exitBucketAhead
	case errors.Is(err, upload.ErrLocalFeed):
		// A setup error here: the local feed is missing or does not match
		// its manifest, so no retry helps until the owner publishes. In a
		// run it stays a failed upload, because the next run publishes again.
		fmt.Fprintf(stderr, "flare-pipeline upload: %v\nflare-pipeline upload: the local feed in out_dir is missing or damaged; run flare-pipeline run first\n", err)
		return exitFatal
	default:
		printUpload(stdout, true, stats, dur, err)
		fmt.Fprintf(stderr, "flare-pipeline upload: %v\n", err)
		if h := hintFor(err); h != "" {
			fmt.Fprintln(stderr, h)
		}
		return exitNotUploaded
	}
}

// uploadCheckCmd checks the bucket: every file that its manifest names must
// be there. It only reads, so it takes no lock and works while a run goes.
// It sends requests only to the upload endpoint. The curl lines for
// public_url are printed for the owner to run; the pipeline never requests
// that address (R393).
func uploadCheckCmd(configPath string, timeout time.Duration, stdout, stderr io.Writer) int {
	cfg, client, ok := uploadClient(configPath, "upload --check", stderr)
	if !ok {
		return exitFatal
	}
	ctx, stop := signalContext(timeout)
	defer stop()
	rep, err := upload.Check(ctx, client)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline upload --check: %v\n", err)
		return exitFatal
	}
	for _, p := range rep.Missing {
		fmt.Fprintf(stdout, "missing: %s\n", p)
	}
	for _, p := range rep.WrongBytes {
		fmt.Fprintf(stdout, "wrong bytes: %s\n", p)
	}
	fmt.Fprintf(stdout, "checked manifest seq=%d files=%d missing=%d wrong_bytes=%d\n", rep.Seq, rep.Files, len(rep.Missing), len(rep.WrongBytes))
	fmt.Fprintf(stdout, "files with no x-amz-meta-sha256: %d\n", rep.NoMetadata)
	printCurlLines(stdout, cfg.Upload.PublicURL, rep.Sample)
	if len(rep.Missing) > 0 || len(rep.WrongBytes) > 0 {
		return exitFatal
	}
	return exitOK
}

// printCurlLines prints the three checks of the public side that the owner
// runs by hand (the plan of phases 2 and 3 copies them into docs/QA.md). It prints nothing without a public
// URL.
func printCurlLines(w io.Writer, publicURL, sample string) {
	if publicURL == "" {
		return
	}
	base := strings.TrimRight(publicURL, "/")
	if sample == "" {
		sample = "<a snapshot name from the manifest>"
	}
	fmt.Fprintf(w, "curl -sI %s/manifest.json\n", base)
	fmt.Fprintf(w, "curl -s -o /dev/null -w '%%{http_code}\\n' -H 'If-None-Match: <etag from the first call>' %s/manifest.json\n", base)
	fmt.Fprintf(w, "curl -sI %s/%s\n", base, sample)
}
