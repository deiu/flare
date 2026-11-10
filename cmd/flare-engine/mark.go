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
//
// An ignore with --thing names the finding keys that the person saw, one
// --seen each, and is refused with exit 7 when the saved thing holds another
// key (R538). The app always sends them; a terminal may.
func markCmd(args []string, stdout, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("mark", flag.ContinueOnError)
	set.SetOutput(stderr)
	key := set.String("key", "", "the finding key to mark, from the scan output")
	thing := set.String("thing", "", "the ID of a thing to ignore, from the scan output, in place of --key")
	reason := set.String("reason", "", "why the finding or thing is irrelevant")
	remove := set.Bool("remove", false, "remove the owner's mark on the key, or show the thing again")
	app := set.Bool("app", false, "run for the Flare app (only with --thing)")
	var seen keyList
	set.Var(&seen, "seen", "a finding key of the thing that the person saw; repeat it for each key (only with --thing, to ignore; required with --app)")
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
	case len(seen) > 0 && (*thing == "" || *remove):
		fmt.Fprintln(stderr, "flare-engine mark: --seen works only with --thing, to ignore")
		return exitUsage
	}

	// The reason is checked before the prompt, so the person never types
	// yes for a mark that then fails.
	if !*remove && strings.TrimSpace(*reason) == "" {
		fmt.Fprintln(stderr, "flare-engine mark: --reason is required")
		return exitUsage
	}
	target := *key
	if *thing != "" {
		target = *thing
	}
	// Engine design 12.6: a mark acts for the owner, so a person confirms it,
	// and an agent that runs this command by mistake is stopped here. The
	// app already confirmed in its own window.
	if !*app {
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
		// The app always checks, also with no --seen, so a press that
		// names no key is refused and never marks the newest saved thing.
		err = engine.IgnoreThing(o, *thing, *reason, seen, *app || len(seen) > 0)
	case *remove:
		err = engine.Unmark(o, *key)
	default:
		err = engine.Mark(o, *key, *reason)
	}
	if err != nil {
		fmt.Fprintf(stderr, "flare-engine mark: %v\n", err)
		switch {
		case errors.Is(err, engine.ErrThingChanged):
			return exitThingChanged
		case errors.Is(err, engine.ErrBadOptions), errors.Is(err, engine.ErrWouldReplaceReview):
			return exitUsage
		case errors.Is(err, lock.ErrLocked):
			return exitLocked
		}
		return exitFatal
	}
	if *remove {
		fmt.Fprintf(stdout, "removed the mark on %s\n", target)
	} else {
		fmt.Fprintf(stdout, "marked %s as irrelevant\n", target)
	}
	return exitOK
}

// keyList is a flag that may repeat: each use adds one finding key. A value
// is never split, because a key is data and may hold any character, a comma
// or a space too (R538, as R190 does for a folder).
type keyList []string

func (l *keyList) String() string { return strings.Join(*l, " ") }

func (l *keyList) Set(v string) error {
	*l = append(*l, v)
	return nil
}
