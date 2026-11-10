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

// markCmd runs `flare-engine mark`. With --key it adds or removes the owner's
// irrelevant mark on one finding key (engine design 6.3): the finding leaves
// the list and the notifications until it becomes more urgent. With --thing
// it ignores or shows again a whole thing of the last saved scan (R538). A
// person confirms either in a terminal; the Flare app runs only the --thing
// form, with --app, in place of the typed yes (R189).
func markCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("mark", flag.ContinueOnError)
	set.SetOutput(stderr)
	key := set.String("key", "", "the finding key to mark, from the scan output")
	thing := set.String("thing", "", "the ID of a thing to ignore, from the scan output, in place of --key")
	reason := set.String("reason", "", "why the finding or thing is irrelevant")
	remove := set.Bool("remove", false, "remove the owner's mark on the key, or show the thing again")
	app := set.Bool("app", false, "run for the Flare app (only with --thing)")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	// The app check comes first (R538, R189): a shell that passes --app is
	// refused before any other check, so it can never change a mark.
	if *app {
		if err := fromApp(); err != nil {
			return confirmCode(stderr, "mark", err)
		}
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine mark: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	switch {
	case *key != "" && *thing != "":
		fmt.Fprintln(stderr, "flare-engine mark: use --key or --thing, not both")
		return exitUsage
	case *key == "" && *thing == "":
		fmt.Fprintln(stderr, "flare-engine mark: --key or --thing is required")
		return exitUsage
	case *app && *thing == "":
		fmt.Fprintln(stderr, "flare-engine mark: --app works only with --thing")
		return exitUsage
	}

	// The reason is checked before the prompt, so the person never types
	// yes for a mark that then fails.
	if !*remove && strings.TrimSpace(*reason) == "" {
		fmt.Fprintln(stderr, "flare-engine mark: --reason is required")
		return exitUsage
	}
	// Engine design 12.6: a mark acts for the owner, so a person confirms it,
	// and an agent that runs this command by mistake is stopped here. The
	// app already confirmed in its own window.
	if !*app {
		target := *key
		if *thing != "" {
			target = *thing
		}
		prompt := fmt.Sprintf("Mark %s as irrelevant for you? Type yes: ", target)
		if *remove {
			prompt = fmt.Sprintf("Remove your mark on %s? Type yes: ", target)
		}
		if err := confirm(stderr, prompt); err != nil {
			return confirmCode(stderr, "mark", err)
		}
	}

	o := def
	o.DataDir = *dataDir
	var err error
	switch {
	case *thing != "" && *remove:
		// Only the app removes the agent's marks too (R538); the check
		// above proved that --app came from the app.
		err = engine.UnignoreThing(o, *thing, *app)
	case *thing != "":
		err = engine.IgnoreThing(o, *thing, *reason)
	case *remove:
		err = engine.Unmark(o, *key)
	default:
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
	target := *key
	if *thing != "" {
		target = *thing
	}
	if *remove {
		fmt.Fprintf(stdout, "removed the mark on %s\n", target)
	} else {
		fmt.Fprintf(stdout, "marked %s as irrelevant\n", target)
	}
	return exitOK
}
