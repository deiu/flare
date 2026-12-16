// Package engine syncs the signed feed and scans the Mac. This file holds the
// options that every entry point shares and the resource limits.
package engine

import (
	"context"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/inventory/ports"
)

// Scan areas. An empty Areas list means all three.
const (
	AreaMac    = "mac"
	AreaCode   = "code"
	AreaDocker = "docker"
)

const (
	// memoryLimit is the soft memory limit of the engine (main design 11.1).
	// The engine runs next to the owner's work, so it must stay small.
	memoryLimit = 256 << 20
	// backgroundWorkers is the worker count and GOMAXPROCS of a background run.
	backgroundWorkers = 2
)

// Options holds everything a sync or scan needs. Tests point Home and Root at
// fixture trees and Now at a fixed clock.
type Options struct {
	DataDir    string // the engine's state folder, holds engine.lock
	FeedURL    string // --feed: a folder, file:// URL or http(s) base URL; empty means the URL of the build
	PubKeyPath string // --pubkey: the one public key file that verifies the manifest; empty means the keys of the build
	// BuildKeys gives the keys of the build. Nil means feedtrust.Keys; tests
	// give their own so that no test depends on the committed key.
	BuildKeys  func() ([]ed25519.PublicKey, error)
	Folders    []string
	Areas      []string // AreaMac, AreaCode, AreaDocker
	Background bool     // a quiet run for launchd
	Workers    int
	// FeedHome is the home folder that the development fallback feed is under.
	// --home changes the scanned Home and not this.
	FeedHome   string
	Home, Root string // the home folder and the filesystem root to scan
	Now        func() time.Time
	// NoNotifyState stops the run from recording which findings were already
	// notified, so a dry run does not use up a notification.
	NoNotifyState bool
	// KeepState makes a scan with NoNotifyState save all the state that a
	// recording scan saves, except what tells the person: the things, the
	// done rows, the follows of the marks, the end of a complete scan and
	// the start of a blind period are saved, but no notified row, no end of
	// the first scan, no end of a Tomorrow mark and no blind alert, and the
	// output has no notification (R670). The app passes it while it may not
	// show notifications, so the progress stays and the due alerts still
	// come at the first recording scan after they are on again. It needs
	// NoNotifyState, because a scan that tells must also save.
	KeepState bool
	// Merge makes a scan of one area a check: it merges that area into the
	// saved output and saves the merged output, which it also returns with
	// the check block (R671). It needs exactly one area, no Folders, and a
	// scan that keeps its state (a recording scan or KeepState), else Run
	// refuses it with ErrBadOptions; with no saved output to merge into,
	// Run returns ErrNoScan before it scans anything (R672). The app sets
	// it for "Check again", so only a check that it started changes the
	// saved output by one area.
	Merge bool
	// NoSync scans with the feed data already in the database. The app sets
	// it on a network that it must not use (main design 11.1).
	NoSync bool
	// FrozenFeed also sends no request and prunes no shard, but it treats the
	// stored feed as current, as a scan does after a sync that found nothing
	// newer (R394): coverage works, so a thing that leaves is done. The
	// missing and stale shards come from the stored manifest: a listed shard
	// that the database lacks or holds at another seq is stale, and with no
	// stored manifest nothing is covered. It excludes
	// NoSync, which the commands refuse to combine with it. Only the
	// dry run sets it, because there the baseline and every later scan read
	// the same frozen records and a thing can only leave by the agent's
	// change. The app must not, since its stored shards may be old (R88).
	FrozenFeed bool
	// Procs lists the running processes for the pending relaunch check of
	// Mac apps. Nil means the processes of this Mac; tests give a fixed list.
	Procs macapps.ProcessLister
	// Ports lists the listening TCP sockets for the exposure of components,
	// and ExecPath gives the executable path of a process id. Nil means the
	// lsof call and the kernel of this Mac; tests give fixed values. They are
	// used only when the mac area runs.
	Ports    ports.Lister
	ExecPath func(pid int) (string, error)
	// Docker connects to Docker for the image scan. Nil means the Docker
	// socket of this Mac (docker.Connect); tests and the golden cases give a
	// fake, so that no test ever reads the images of the Mac it runs on. It
	// returns an error that wraps docker.ErrNotRunning when Docker is not
	// running, and docker.ErrNotInstalled when this Mac has no Docker.
	Docker func(ctx context.Context, home string) (docker.API, error)
	// LocalGos lists the go commands that the person can type, for the Go
	// that builds a go.mod (ruling R58). Nil means the Gos of this Mac
	// (localGos); tests and the golden cases give a fixed list, so that a
	// result never depends on the Mac that runs them.
	LocalGos func() []LocalGo
}

// DefaultOptions returns the options of a normal run on the owner's Mac.
// A failure to find the home folder leaves the paths relative to it, and the
// first read of them fails with a clear path in the error.
func DefaultOptions() Options {
	home, _ := os.UserHomeDir()
	support := filepath.Join(home, "Library", "Application Support")
	return Options{
		DataDir: filepath.Join(support, "Flare", "engine"),
		Areas:   []string{AreaMac, AreaCode, AreaDocker},
		Workers: max(1, runtime.NumCPU()/2),
		Home:    home,
		Root:    "/",
		Now:     time.Now,
	}
}

// ApplyResourceLimits sets the process limits that main design 11.1 requires
// and returns the options with Workers adjusted. It leaves the memory limit
// alone when GOMEMLIMIT is set, because that is the owner's explicit choice.
// A background run gets two CPUs and two workers so it never competes with
// the owner's work.
func ApplyResourceLimits(o Options) Options {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(memoryLimit)
	}
	if o.Background {
		runtime.GOMAXPROCS(backgroundWorkers)
		o.Workers = backgroundWorkers
	}
	return o
}
