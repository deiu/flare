package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feedsync"
)

const feedCheckUsage = `usage: flare-engine feed-check [--feed URL] [--pubkey FILE] [--data DIR]

Asks the feed host once whether the feed has a newer seq than the stored
feed, and changes nothing. Exit code 0: the feed is newer, or no scan has run
yet. 8: not newer. 4: the feed failed verification. 1: the check failed.`

// feedCheckTimeout is the longest a check may run. It reads one small file,
// so a check that takes longer has a host that does not answer.
const feedCheckTimeout = 2 * time.Minute

// feedCheckCmd runs `flare-engine feed-check` (R584): the app runs it every
// 30 minutes and starts a scan only when it exits 0, so that the app never
// speaks HTTP itself (event scans design 3).
//
// It opens the database read-only and takes no engine lock (R585), so it
// answers while a scan runs, and it writes nothing, so a check never changes
// what the next sync does. With no database it sends no request and exits 0:
// no scan has run, so one is due. It never creates the data folder.
func feedCheckCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("feed-check", flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() {
		fmt.Fprintln(stderr, feedCheckUsage)
		set.PrintDefaults()
	}
	feedURL := set.String("feed", "", "feed folder, file:// URL or http(s):// base URL; empty means the address of this build")
	pubKey := set.String("pubkey", "", "the one public key file that verifies the manifest, instead of the keys of this build; empty means the keys of this build")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine feed-check: unexpected arguments %v\n", set.Args())
		return exitUsage
	}

	db, err := edb.OpenReadOnly(filepath.Join(*dataDir, "engine.db"))
	if errors.Is(err, edb.ErrNoDatabase) {
		fmt.Fprintln(stdout, "no stored feed: a scan is due")
		return exitOK
	} else if err != nil {
		// A database of a newer Flare (edb.ErrNewerSchema) ends here too:
		// this Flare cannot know what it holds.
		fmt.Fprintf(stderr, "flare-engine feed-check: %v\n", err)
		return exitFatal
	}
	defer db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, feedCheckTimeout)
	defer cancel()
	res, err := runFeedCheck(ctx, engine.Options{FeedURL: *feedURL, PubKeyPath: *pubKey, DataDir: *dataDir, FeedHome: def.FeedHome, BuildKeys: buildKeys}, db)
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine feed-check: %v\n", err)
		if errors.Is(err, feedsync.ErrBadSignature) || errors.Is(err, feedsync.ErrSeqBackward) {
			return exitFeedRefused
		}
		return exitFatal
	}
	if !res.Newer {
		fmt.Fprintln(stdout, "not newer")
		return exitNotNewer
	}
	fmt.Fprintf(stdout, "feed seq %d is newer than the stored seq %d\n", res.Seq, res.StoredSeq)
	return exitOK
}

// runFeedCheck checks the feed at the address that a sync would read: --feed,
// else a signed move that a sync stored, else the address of the build.
func runFeedCheck(ctx context.Context, o engine.Options, db *edb.DB) (feedsync.CheckResult, error) {
	trust, err := engine.FeedTrust(o)
	if err != nil {
		return feedsync.CheckResult{}, err
	}
	addr, err := engine.FeedLocation(o, db)
	if err != nil {
		return feedsync.CheckResult{}, err
	}
	src, err := feedsync.Open(addr.URL)
	if err != nil {
		return feedsync.CheckResult{}, err
	}
	return feedsync.Check(ctx, db, src, trust)
}
