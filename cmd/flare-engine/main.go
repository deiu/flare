// Command flare-engine syncs the signed Flare feed and scans this Mac.
package main

import (
	"crypto/ed25519"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/deiu/flare/internal/gocall"
)

// Exit codes.
const (
	exitOK          = 0
	exitFatal       = 1 // any error that stops the run
	exitAreaFailed  = 2 // one or more areas failed; the output is still written
	exitLocked      = 3 // another engine process holds engine.lock
	exitFeedRefused = 4 // the feed failed verification
	// exitNotConfirmed: a command that acts for the owner had no terminal or
	// no typed yes (engine design 12.6).
	exitNotConfirmed = 5
	// exitNoScan: `last` found no finished scan to print. It is not a
	// failure: the app then knows that its first scan is really the first.
	// `scan --merge` gives it too when there is no saved scan to merge
	// into, and then scanned and wrote nothing (R672).
	exitNoScan = 6
	// exitThingChanged: `mark --thing` refused an ignore, because the thing
	// in the last saved scan holds a flaw that the person did not see
	// (R538): another scan saved the thing after the person looked. Nothing
	// was written. It is its own code, so the app can say that the thing
	// changed, and not show it as a failure of the engine.
	exitThingChanged = 7
	// exitNotNewer: `feed-check` found no newer feed: a 304, or a verified
	// manifest whose seq is not higher than the stored one (R584). It is not
	// a failure: the app then starts no scan. It is not 2, which already
	// means "an area failed" on scan.
	exitNotNewer = 8
	exitUsage    = 64 // no subcommand or an unknown one
)

// buildKeys gives the feed keys of the build to the engine options. Nil means
// feedtrust.Keys; a test replaces it to give the test key or no key.
var buildKeys func() ([]ed25519.PublicKey, error)

const usage = "usage: flare-engine <sync|feed-check|scan|last|mark|tomorrow|summary|agent|folders|worktrees|settings|watchlist|docker-events|mcp> [flags]"

// subcommands has gocall too, which usage does not show: it is the child
// process of the Go call check, which only the engine starts.
var subcommands = []string{"sync", "feed-check", "scan", "last", "mark", "tomorrow", "summary", "agent", "folders", "worktrees", "settings", "watchlist", "docker-events", "mcp", "gocall"}

func main() {
	os.Exit(dispatch(os.Args[1:], os.Stdout, os.Stderr))
}

// dispatch runs one subcommand.
func dispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return exitUsage
	}
	if !slices.Contains(subcommands, args[0]) {
		fmt.Fprintf(stderr, "flare-engine: unknown subcommand %q\n%s\n", args[0], usage)
		return exitUsage
	}
	switch args[0] {
	case "sync":
		return syncCmd(args[1:], stdout, stderr)
	case "feed-check":
		return feedCheckCmd(args[1:], stdout, stderr)
	case "scan":
		return scanCmd(args[1:], stdout, stderr)
	case "last":
		return lastCmd(args[1:], stdout, stderr)
	case "mark":
		return markCmd(args[1:], stdout, stderr)
	case "tomorrow":
		return tomorrowCmd(args[1:], stdout, stderr)
	case "summary":
		return summaryCmd(args[1:], stdout, stderr)
	case "agent":
		return agentCmd(args[1:], stdout, stderr)
	case "folders":
		return foldersCmd(args[1:], stdout, stderr)
	case "worktrees":
		return worktreesCmd(args[1:], stdout, stderr)
	case "settings":
		return settingsCmd(args[1:], stdout, stderr)
	case "watchlist":
		return watchlistCmd(args[1:], stdout, stderr)
	case "docker-events":
		return dockerEventsCmd(args[1:], stdout, stderr)
	case "mcp":
		return mcpCmd(args[1:], stderr)
	case "gocall":
		// The hidden child process of the Go call check (gocall.Check). It
		// is not for people: the engine starts it with its own memory and
		// time limits, so the analysis cannot take the engine down with it.
		return gocall.Main(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "flare-engine %s: not implemented\n", args[0])
	return exitFatal
}
