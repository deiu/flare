package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
)

const lastUsage = `usage: flare-engine last [--format json] [--data DIR]

Prints the output of the last finished scan, as the scan saved it, without a
new scan. Exit code 6: no scan has finished yet (or no database exists).`

// lastCmd runs `flare-engine last`: it writes the saved output of the last
// scan to stdout, so the app can show it at launch while its own scan runs.
//
// It opens the database read-only, as the MCP server does (agent.readDB):
// it never takes engine.lock, so it answers while a scan runs. It never
// creates, migrates or writes the database, and with no database it creates
// no folder and no file. The open uses query_only and not mode=ro, so while
// it reads an existing database SQLite may make the -wal and -shm files
// beside it; SQLite deletes them at close, and a process killed with
// SIGKILL leaves them behind, which does no harm.
func lastCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("last", flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() {
		fmt.Fprintln(stderr, lastUsage)
		set.PrintDefaults()
	}
	// Only JSON exists: the app reads JSON. The flag is there, as on scan, so
	// that another format can come later without a change for the app.
	format := set.String("format", "json", "output format: json")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine last: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if *format != "json" {
		fmt.Fprintf(stderr, "flare-engine last: unknown format %q\n", *format)
		return exitUsage
	}
	if *dataDir == "" {
		fmt.Fprintln(stderr, "flare-engine last: the data folder must be set")
		return exitUsage
	}

	db, err := edb.OpenReadOnly(filepath.Join(*dataDir, "engine.db"))
	if errors.Is(err, edb.ErrNoDatabase) {
		fmt.Fprintln(stderr, "flare-engine last: no scan has finished yet")
		return exitNoScan
	}
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine last: %v\n", err)
		return exitFatal
	}
	defer db.Close()
	body, ok, err := db.LastOutput()
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine last: %v\n", err)
		return exitFatal
	}
	if !ok {
		fmt.Fprintln(stderr, "flare-engine last: no scan has finished yet")
		return exitNoScan
	}
	// The stored JSON is written as it is, with no decode and no new
	// encoding: the app reads it as it reads a scan, and the bytes must be
	// the ones that the scan saved.
	if _, err := stdout.Write(body); err != nil {
		fmt.Fprintf(stderr, "flare-engine last: %v\n", err)
		return exitFatal
	}
	return exitOK
}
