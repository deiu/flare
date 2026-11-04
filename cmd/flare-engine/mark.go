package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/lock"
)

// markCmd runs `flare-engine mark`: it adds or removes the owner's
// irrelevant mark on one finding key (engine design 6.3). The finding leaves
// the list and the notifications until it becomes more urgent. A person
// confirms it in a terminal.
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

	// The reason is checked before the prompt, so the person never types
	// yes for a mark that then fails.
	if !*remove && strings.TrimSpace(*reason) == "" {
		fmt.Fprintln(stderr, "flare-engine mark: --reason is required")
		return exitUsage
	}
	// Engine design 12.6: a mark acts for the owner, so a person confirms it,
	// and an agent that runs this command by mistake is stopped here.
	prompt := fmt.Sprintf("Mark %s as irrelevant for you? Type yes: ", *key)
	if *remove {
		prompt = fmt.Sprintf("Remove your mark on %s? Type yes: ", *key)
	}
	if err := confirm(stderr, prompt); err != nil {
		return confirmCode(stderr, "mark", err)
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
		case errors.Is(err, engine.ErrBadOptions), errors.Is(err, engine.ErrWouldReplaceReview):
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
