package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/lock"
)

// scanTimeout is the longest a scan may run, sync included. Like the sync
// deadline, it keeps a stuck scan from holding engine.lock for ever.
const scanTimeout = 30 * time.Minute

// scanCmd runs `flare-engine scan` and writes the output as JSON (the format
// the app reads, engine design 7) or as a short text summary for debugging.
func scanCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("scan", flag.ContinueOnError)
	set.SetOutput(stderr)
	folders := set.String("folders", "", "comma-separated folders to scan for code")
	areas := set.String("areas", strings.Join(def.Areas, ","), "comma-separated areas: mac, code, docker")
	format := set.String("format", "json", "output format: json or text")
	background := set.Bool("background", false, "a quiet run with 2 workers, for launchd")
	noSync := set.Bool("no-sync", false, "scan with the feed data already stored")
	frozen := set.Bool("frozen-feed", false, "for the dry run: scan with the stored feed, send no request, and treat the stored feed as current")
	// Ruling R39: only the scans that the app schedules record notifications
	// as sent, so an agent that runs this command cannot use one up.
	notify := set.Bool("notify", false, "record the notifications of this scan as sent (the app passes it)")
	// Ruling R670: while the app may not show notifications, its scans keep
	// the things, the done things and the progress, and record and show no
	// notification, so the due alerts come when notifications are on again.
	keepState := set.Bool("keep-state", false, "save the things, the done things and the progress, but record no notification as sent and show none (the app passes it while notifications are off; not with --notify)")
	// Rulings R671 and R672: "Check again" in the app scans one area and
	// merges it into the saved scan, so Ignore and a restart see the thing
	// as the check found it.
	merge := set.Bool("merge", false, "merge this one area into the saved scan; needs one area and --notify or --keep-state (the app's Check again)")
	home := set.String("home", def.Home, "home folder to scan")
	root := set.String("root", def.Root, "filesystem root to scan")
	feedURL := set.String("feed", "", "feed folder, file:// URL or http(s):// base URL; empty means the address that a signed move stored, else the address of this build")
	pubKey := set.String("pubkey", "", "the one public key file that verifies the manifest, instead of the keys of this build; empty means the keys of this build")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine scan: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if !frozenFlagsOK("scan", *noSync, *frozen, *dataDir, def.DataDir, stderr) {
		return exitUsage
	}
	if *format != "json" && *format != "text" {
		fmt.Fprintf(stderr, "flare-engine scan: unknown format %q\n", *format)
		return exitUsage
	}

	o := def
	o.Folders = splitList(*folders)
	o.Areas = splitList(*areas)
	o.Background = *background
	o.NoSync = *noSync
	o.FrozenFeed = *frozen
	// --notify with --keep-state is a usage error: the engine refuses
	// KeepState without NoNotifyState (ErrBadOptions, exit 64).
	o.NoNotifyState, o.KeepState = !*notify, *keepState
	o.Merge = *merge
	o.Home, o.Root = *home, *root
	o.FeedURL, o.PubKeyPath, o.DataDir = *feedURL, *pubKey, *dataDir
	o.BuildKeys = buildKeys
	o = engine.ApplyResourceLimits(o)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	out, stats, err := engine.Run(ctx, o)
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine scan: %v\n", err)
		switch {
		case errors.Is(err, engine.ErrBadOptions):
			return exitUsage
		case errors.Is(err, lock.ErrLocked):
			return exitLocked
		case errors.Is(err, engine.ErrNoScan):
			// Only a check reads the saved scan before it scans: with none,
			// nothing was scanned or written (R672).
			return exitNoScan
		case errors.Is(err, engine.ErrFeedRefused):
			if errors.Is(err, feedsync.ErrSeqBackward) {
				fmt.Fprintln(stderr, "Run sync with --reset to start again from this feed.")
			}
			return exitFeedRefused
		}
		return exitFatal
	}

	if *format == "text" {
		writeText(stdout, out, stats)
	} else {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(stderr, "flare-engine scan: %v\n", err)
			return exitFatal
		}
	}
	// The errors of a merged output are those of the last full scan; the
	// check's own lines are in its block, and only they say how it ended
	// (R672).
	errs := out.Errors
	if o.Merge && out.Check != nil {
		errs = out.Check.Errors
	}
	if len(errs) > 0 {
		return exitAreaFailed
	}
	return exitOK
}

// splitList splits a comma-separated flag value and drops empty items, so
// that "" means no items.
func splitList(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// writeText prints the debugging summary of engine design 7: the feed state,
// the work the scan did and reused, the number of findings by tier and by
// action, the not checked list and the errors.
func writeText(w io.Writer, out finding.Output, st engine.Stats) {
	fmt.Fprintf(w, "feed seq %d\n", out.FeedSeq)
	if st.FeedInfo != "" {
		fmt.Fprintln(w, st.FeedInfo)
	}
	fmt.Fprintf(w, "inputs: %d, %d from the cache\n", st.InputsRead, st.InputsCached)
	fmt.Fprintf(w, "components: %d matched, %d reused\n", st.Matched, st.Reused)
	for _, shard := range slices.Sorted(maps.Keys(out.Stale)) {
		fmt.Fprintf(w, "stale: %s: %s\n", shard, out.Stale[shard])
	}
	for _, shard := range out.Missing {
		fmt.Fprintf(w, "not in the feed: %s\n", shard)
	}

	tiers := map[string]int{}
	actions := map[string]int{}
	for _, f := range out.Findings {
		tiers[f.Tier]++
		actions[f.Action.Type]++
	}
	fmt.Fprintf(w, "findings: %d\n", len(out.Findings))
	for _, tier := range []string{finding.Notify, finding.Top, finding.List, finding.Hidden} {
		fmt.Fprintf(w, "  %s: %d\n", tier, tiers[tier])
	}
	fmt.Fprintf(w, "actions: %d\n", len(out.Actions))
	for _, typ := range slices.Sorted(maps.Keys(actions)) {
		fmt.Fprintf(w, "  %s: %d findings\n", typ, actions[typ])
	}

	fmt.Fprintf(w, "not checked: %d\n", len(out.NotChecked))
	for _, nc := range out.NotChecked {
		fmt.Fprintf(w, "  %s %s %s at %s: %s\n", nc.Kind, nc.Name, nc.Version, nc.Location, nc.Reason)
	}
	if out.Storage.DataBytes > out.Storage.LimitBytes {
		fmt.Fprintf(w, "data folder above its limit: %d bytes, limit %d\n", out.Storage.DataBytes, out.Storage.LimitBytes)
	}
	if len(out.Errors) > 0 {
		fmt.Fprintf(w, "errors: %d\n", len(out.Errors))
		for _, e := range out.Errors {
			fmt.Fprintf(w, "  %s\n", e)
		}
	}
}

// sameFolder says whether two paths name one folder: the cleaned absolute
// paths are equal, or both exist and are the same file after links (a symlink
// to the default folder must not get past the refusal).
func sameFolder(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil && filepath.Clean(absA) == filepath.Clean(absB) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// frozenFlagsOK checks --frozen-feed. It is refused with --no-sync, because
// together they would give the stale shards of a frozen scan but no coverage,
// and with the default data folder, because only the dry run sets it and the
// dry run always gives its own copy of the database, so a person or an agent
// cannot run it on the real one by mistake.
func frozenFlagsOK(cmd string, noSync, frozen bool, dataDir, defaultDataDir string, stderr io.Writer) bool {
	switch {
	case !frozen:
		return true
	case noSync:
		fmt.Fprintf(stderr, "flare-engine %s: --frozen-feed and --no-sync cannot be used together\n", cmd)
	case sameFolder(dataDir, defaultDataDir):
		fmt.Fprintf(stderr, "flare-engine %s: --frozen-feed needs --data with a folder other than the default one\n", cmd)
	default:
		return true
	}
	return false
}
