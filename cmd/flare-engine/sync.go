package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/lock"
)

// syncTimeout is the longest a sync may run. A full first sync of the feed
// is far smaller than this on any link that works at all.
const syncTimeout = 30 * time.Minute

// syncCmd runs `flare-engine sync`. It is the whole of the command: the scan
// calls feedsync itself once it knows which ecosystems it needs.
func syncCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("sync", flag.ContinueOnError)
	set.SetOutput(stderr)
	feedURL := set.String("feed", "", "feed folder, file:// URL or http(s):// base URL; empty means the address of this build")
	pubKey := set.String("pubkey", "", "the one public key file that verifies the manifest, instead of the keys of this build; empty means the keys of this build")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	reset := set.Bool("reset", false, "delete the stored feed data first, to accept a feed of another key or to undo a move")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine sync: unexpected arguments %v\n", set.Args())
		return exitUsage
	}

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		fmt.Fprintf(stderr, "flare-engine sync: %v\n", err)
		return exitFatal
	}
	release, err := lock.Acquire(filepath.Join(*dataDir, "engine.lock"))
	if errors.Is(err, lock.ErrLocked) {
		fmt.Fprintln(stderr, "flare-engine sync: another engine process is running")
		return exitLocked
	} else if err != nil {
		fmt.Fprintf(stderr, "flare-engine sync: %v\n", err)
		return exitFatal
	}
	defer release()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The deadline keeps a stuck sync from holding engine.lock for ever.
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	if err := runSync(ctx, engine.Options{FeedURL: *feedURL, PubKeyPath: *pubKey, DataDir: *dataDir, FeedHome: def.FeedHome, BuildKeys: buildKeys}, *reset, stdout); err != nil {
		fmt.Fprintf(stderr, "flare-engine sync: %v\n", err)
		if errors.Is(err, feedsync.ErrSeqBackward) {
			fmt.Fprintln(stderr, "Run sync with --reset to start again from this feed.")
		}
		if errors.Is(err, feedsync.ErrBadSignature) || errors.Is(err, feedsync.ErrSeqBackward) {
			return exitFeedRefused
		}
		return exitFatal
	}
	return exitOK
}

// runSync syncs the shards a scan always needs, plus the shard of each
// ecosystem the database already holds. A first sync on an empty database
// therefore reads only the shards that every scan needs; a scan adds the
// shards of its own inventory.
func runSync(ctx context.Context, o engine.Options, reset bool, stdout io.Writer) error {
	dataDir := o.DataDir
	trust, err := engine.FeedTrust(o)
	if err != nil {
		return err
	}
	db, err := edb.Open(filepath.Join(dataDir, "engine.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	// Open tries the VACUUM of the storage upgrade (ruling R62) whatever the
	// command, so the sync says when it failed, as a scan does.
	if err := db.VacuumErr(); err != nil {
		fmt.Fprintf(stdout, "the database file was not compacted: %v\n", err)
	}
	// A reset also clears a stored move, so it comes before the address is
	// chosen: the sync starts again from the address of the build.
	if reset {
		if err := db.ResetFeed(); err != nil {
			return err
		}
	}
	addr, err := engine.FeedLocation(o, db)
	if err != nil {
		return err
	}
	known, err := db.Ecosystems()
	if err != nil {
		return err
	}
	var ecosystems []string
	for e := range known {
		ecosystems = append(ecosystems, e)
	}
	// A zero time: this sync is no scan, so it marks no shard as needed and
	// leaves the prune of ruling R62 to the scans.
	res, err := feedsync.SyncFeed(ctx, db, addr, feedsync.Open, trust, feedsync.NeededShards(ecosystems), filepath.Join(dataDir, "tmp"), time.Time{})
	if err != nil {
		return err
	}
	if res.Moved {
		fmt.Fprintf(stdout, "the feed moved to %s\n", res.URL)
	}
	for _, line := range append(slices.Clone(res.Notes), res.Info...) {
		fmt.Fprintln(stdout, line)
	}
	fmt.Fprintf(stdout, "feed seq %d: %d shards updated\n", res.Seq, len(res.Applied))
	for _, shard := range slices.Sorted(maps.Keys(res.Stale)) {
		fmt.Fprintf(stdout, "stale: %s: %s\n", shard, res.Stale[shard])
	}
	for _, shard := range res.Missing {
		fmt.Fprintf(stdout, "not in the feed: %s\n", shard)
	}
	return nil
}
