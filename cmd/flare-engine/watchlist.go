package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/deiu/flare/internal/agent"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/watch"
)

const watchlistUsage = `usage: flare-engine watchlist [--format json] [--data DIR] [--home DIR] [--root DIR]

Prints what the Flare app watches for file events, as JSON: the folders of
the app and Homebrew scans, the chosen code folders, what is left out of them,
the folder names that the scans skip, the file names that count and the
engine data folder. The lists are the scanners' own. It only reads: it works
while a scan runs, and with no database it prints no code folders and makes
no file. --home and --root are for tests.`

// watchlistCmd runs `flare-engine watchlist`: the one list that the app and
// the scanners share (R586). It reads the stored folders through
// agent.LoadSettings, which opens the database read-only and takes no lock.
func watchlistCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("watchlist", flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() {
		fmt.Fprintln(stderr, watchlistUsage)
		set.PrintDefaults()
	}
	format := set.String("format", "json", "output format: json")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	home := set.String("home", def.Home, "home folder (for tests)")
	root := set.String("root", def.Root, "filesystem root (for tests)")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine watchlist: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if *format != "json" {
		fmt.Fprintf(stderr, "flare-engine watchlist: unknown format %q\n", *format)
		return exitUsage
	}

	o := def
	o.DataDir = *dataDir
	st, err := agent.LoadSettings(o)
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine watchlist: %v\n", err)
		if errors.Is(err, engine.ErrBadOptions) {
			return exitUsage
		}
		return exitFatal
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(watch.Build(*home, *root, *dataDir, st.Folders, st.ExcludedFolders)); err != nil {
		fmt.Fprintf(stderr, "flare-engine watchlist: %v\n", err)
		return exitFatal
	}
	return exitOK
}
