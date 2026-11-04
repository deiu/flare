package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/lock"
)

// markCmd runs `flare-engine mark`: it adds or removes the owner's
// irrelevant mark on one finding key (engine design 6.3). The finding leaves
// the list and the notifications until it becomes more urgent.
func markCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("mark", flag.ContinueOnError)
	set.SetOutput(stderr)
	key := set.String("key", "", "the finding key to mark, from the scan output")
	reason := set.String("reason", "", "why the finding is irrelevant")
	remove := set.Bool("remove", false, "remove the owner's mark on the key")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine mark: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if *key == "" {
		fmt.Fprintln(stderr, "flare-engine mark: --key is required")
		return exitUsage
	}

	o := def
	o.DataDir = *dataDir
	var err error
	if *remove {
		err = engine.Unmark(o, *key)
	} else {
		err = engine.Mark(o, *key, *reason)
	}
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine mark: %v\n", err)
		switch {
		case errors.Is(err, engine.ErrBadOptions):
			return exitUsage
		case errors.Is(err, lock.ErrLocked):
			return exitLocked
		}
		return exitFatal
	}
	if *remove {
		fmt.Fprintf(stdout, "removed the mark on %s\n", *key)
	} else {
		fmt.Fprintf(stdout, "marked %s as irrelevant\n", *key)
	}
	return exitOK
}
