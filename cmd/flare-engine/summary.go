package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/lock"
)

// summaryCmd runs `flare-engine summary`: it gives the daily summary of the
// last saved scan (ruling R69), as JSON for the app or as text. With
// --record a due summary is recorded as shown, so the next one is not due.
// Without it, nothing is written.
func summaryCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("summary", flag.ContinueOnError)
	set.SetOutput(stderr)
	record := set.Bool("record", false, "record a due summary as shown (the app passes it)")
	format := set.String("format", "json", "output format: json or text")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine summary: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if *format != "json" && *format != "text" {
		fmt.Fprintf(stderr, "flare-engine summary: unknown format %q\n", *format)
		return exitUsage
	}

	o := def
	o.DataDir = *dataDir
	s, err := engine.Summary(o, *record, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine summary: %v\n", err)
		switch {
		case errors.Is(err, engine.ErrBadOptions):
			return exitUsage
		case errors.Is(err, lock.ErrLocked):
			return exitLocked
		}
		return exitFatal
	}
	if *format == "text" {
		writeSummaryText(stdout, s)
		return exitOK
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(summaryJSON{Summary: s, Banner: engine.SummaryBanner(s)}); err != nil {
		fmt.Fprintf(stderr, "flare-engine summary: %v\n", err)
		return exitFatal
	}
	return exitOK
}

// summaryJSON is the JSON form of the summary: the fields of
// finding.Summary keep their names, and the banner is added next to them, so
// an app that reads only the old fields still works. The banner is left out
// when the summary is not due, as the banner of a scan with no alert is.
type summaryJSON struct {
	finding.Summary
	Banner *finding.Banner `json:"banner,omitempty"`
}

// writeSummaryText prints one line for each new item and one line with the
// open count.
func writeSummaryText(w io.Writer, s finding.Summary) {
	for _, n := range s.New {
		fmt.Fprintf(w, "new: %s (%s) %s\n", n.VulnID, n.Severity, n.Title)
	}
	fmt.Fprintf(w, "%d open\n", s.Open)
}
