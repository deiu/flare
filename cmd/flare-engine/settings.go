package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/deiu/flare/internal/agent"
	"github.com/deiu/flare/internal/engine"
)

const settingsUsage = `usage: flare-engine settings [--format json] [--data DIR]

Prints the agent access, the time it was turned on, the code folders, the
folders inside them that no scan reads (excluded_folders) and whether the
scan reads linked Git worktrees (scan_worktrees), as JSON for the Flare app. It only reads: it works while a scan runs, and with
no database it prints the defaults and makes no file.`

// settingsJSON is the shape that the app decodes (ruling R192). Since is nil
// when access is off, so it is null and never the zero time; Folders is never
// nil, so it is an empty list and never null, and the app decodes one shape.
type settingsJSON struct {
	AgentAccess      bool       `json:"agent_access"`
	AgentAccessSince *time.Time `json:"agent_access_since"`
	Folders          []string   `json:"folders"`
	// ScanWorktrees is always present: false (the default) when the code
	// scan skips linked Git worktrees (ruling R659).
	ScanWorktrees bool `json:"scan_worktrees"`
	// ExcludedFolders is never nil, like Folders (ruling R843).
	ExcludedFolders []string `json:"excluded_folders"`
}

// settingsCmd runs `flare-engine settings`: it prints the stored settings
// for Settings in the app (ruling R192). `folders show` prints text for
// people, and the app needs the access state and its date too.
//
// It reads through agent.LoadSettings, which opens the database read-only
// and never takes engine.lock, so the app can show the settings while its
// own scan runs. It never creates, migrates or writes the database, and with
// no database it creates no folder and no file. It prints the settings only,
// never anything from the findings.
func settingsCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("settings", flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() {
		fmt.Fprintln(stderr, settingsUsage)
		set.PrintDefaults()
	}
	// Only JSON exists: the app reads JSON, and `folders show` is the text
	// form for people. The flag is there, as on last, so that another format
	// can come later without a change for the app.
	format := set.String("format", "json", "output format: json")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine settings: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if *format != "json" {
		fmt.Fprintf(stderr, "flare-engine settings: unknown format %q\n", *format)
		return exitUsage
	}

	o := def
	o.DataDir = *dataDir
	st, err := agent.LoadSettings(o)
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine settings: %v\n", err)
		if errors.Is(err, engine.ErrBadOptions) {
			return exitUsage
		}
		// A database of a newer Flare (edb.ErrNewerSchema) ends here too, as
		// on the other commands: this Flare cannot know what it holds.
		return exitFatal
	}
	out := settingsJSON{AgentAccess: st.AgentAccess, Folders: st.Folders, ScanWorktrees: st.ScanWorktrees, ExcludedFolders: st.ExcludedFolders}
	if out.Folders == nil {
		out.Folders = []string{}
	}
	if out.ExcludedFolders == nil {
		out.ExcludedFolders = []string{}
	}
	if st.AgentAccess && !st.AgentAccessSince.IsZero() {
		since := st.AgentAccessSince.UTC()
		out.AgentAccessSince = &since
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintf(stderr, "flare-engine settings: %v\n", err)
		return exitFatal
	}
	return exitOK
}
