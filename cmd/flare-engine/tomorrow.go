package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/lock"
)

// tomorrowCmd runs `flare-engine tomorrow`: it puts one thing of the last
// saved scan aside until a time, or ends that mark (things design, section
// 5). The app gives the time of the next daily summary.
//
// A person confirms it in a terminal, as with mark, because it hides an
// alert for a while. --app skips the prompt, because the app has no
// terminal. The agent is a trusted client (engine design 12.6), so the flag
// does not stop an agent that wants to pass it; the prompt stops only an
// honest mistake, and the MCP server has no tool for this command.
func tomorrowCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("tomorrow", flag.ContinueOnError)
	set.SetOutput(stderr)
	thing := set.String("thing", "", "the thing ID to put aside, from the scan output")
	until := set.String("until", "", "when the mark ends, as an RFC 3339 time (the time of the next daily summary, at most 48 hours ahead)")
	clearMark := set.Bool("clear", false, "end the mark on the thing now")
	app := set.Bool("app", false, "skip the typed yes; for the Flare app only")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine tomorrow: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if *thing == "" {
		fmt.Fprintln(stderr, "flare-engine tomorrow: --thing is required")
		return exitUsage
	}
	// The flags and the time syntax are checked before the prompt, so the
	// person never types yes for a command line that cannot work. The thing
	// ID, and whether the time is after now and at most 48 hours ahead, are
	// checked by the engine after the prompt, because the ID needs the
	// database and the engine owns the clock.
	var end time.Time
	switch {
	case *clearMark && *until != "":
		fmt.Fprintln(stderr, "flare-engine tomorrow: give --until or --clear, not both")
		return exitUsage
	case !*clearMark:
		var err error
		if end, err = time.Parse(time.RFC3339, *until); err != nil {
			fmt.Fprintln(stderr, "flare-engine tomorrow: --until must be an RFC 3339 time, such as 2026-11-06T09:00:00+01:00")
			return exitUsage
		}
	}
	if !*app {
		prompt := fmt.Sprintf("Put %s aside until %s? Type yes: ", *thing, end.Format(time.RFC3339))
		if *clearMark {
			prompt = fmt.Sprintf("Show %s again now? Type yes: ", *thing)
		}
		if err := confirm(stderr, prompt); err != nil {
			return confirmCode(stderr, "tomorrow", err)
		}
	}

	o := def
	o.DataDir = *dataDir
	var err error
	if *clearMark {
		err = engine.ClearTomorrow(o, *thing)
	} else {
		err = engine.Tomorrow(o, *thing, end)
	}
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine tomorrow: %v\n", err)
		switch {
		case errors.Is(err, engine.ErrBadOptions):
			return exitUsage
		case errors.Is(err, lock.ErrLocked):
			return exitLocked
		}
		return exitFatal
	}
	if *clearMark {
		fmt.Fprintf(stdout, "%s shows again\n", *thing)
	} else {
		fmt.Fprintf(stdout, "put %s aside until %s\n", *thing, end.Format(time.RFC3339))
	}
	return exitOK
}
