// Command flare-harness compares the Flare engine with the reference tools on
// layer 2 (public projects and images that are vulnerable on purpose) and
// layer 3 (the owner's Mac and repos), stores the reviews of the differences
// and prints the report (engine design 4).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/deiu/flare/internal/agent"
	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/gocall"
	"github.com/deiu/flare/internal/harness"
	"github.com/deiu/flare/internal/lock"
)

// Exit codes.
const (
	exitOK     = 0
	exitFatal  = 1 // any error that stops the command
	exitFailed = 2 // the run finished and the report does not pass
	exitLocked = 3 // another engine process holds engine.lock
	// exitNotConfirmed: an owner review had no terminal or no typed yes
	// (engine design 12.6, ruling R32).
	exitNotConfirmed = 5
	exitUsage        = 64 // no subcommand, an unknown one or bad flags
)

const usage = `usage:
  flare-harness run --layer 2|3 [--folders a,b]
  flare-harness review --layer 2|3 --scope key|vuln|component|image --value V --verdict flare_wrong|tool_wrong|accepted --reason TEXT [--who owner|builder]
  flare-harness report --layer 2|3
  flare-harness dryrun prepare|finish|clean (see flare-harness dryrun)`

// runTimeout bounds a whole run: the clones, the image pulls, the engine
// scan and every tool. It keeps a stuck tool from holding engine.lock for
// ever.
const runTimeout = 2 * time.Hour

// The person's terminal, for the typed confirmation of an owner review;
// tests replace both.
var (
	confirmIn       io.Reader = os.Stdin
	stdinIsTerminal           = func() bool { return agent.IsTerminal(os.Stdin) }
)

func main() {
	os.Exit(dispatch(os.Args[1:], os.Stdout, os.Stderr))
}

func dispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return exitUsage
	}
	switch args[0] {
	case "run":
		return runCmd(args[1:], stdout, stderr)
	case "review":
		return reviewCmd(args[1:], stdout, stderr)
	case "report":
		return reportCmd(args[1:], stdout, stderr)
	case "dryrun":
		return dryrunCmd(args[1:], stdout, stderr)
	case "gocall":
		// The hidden child process of the Go call check. A harness run
		// calls engine.Run in this process, so gocall.Check starts this
		// binary as its child; without this case the child would exit with
		// the usage code and no Go finding would get call data.
		return gocall.Main(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "flare-harness: unknown subcommand %q\n%s\n", args[0], usage)
	return exitUsage
}

// parse parses the flags of one subcommand and checks the layer. It returns
// the exit code to stop with, or -1 to go on.
func parse(set *flag.FlagSet, layer *int, args []string, stderr io.Writer) int {
	set.SetOutput(stderr)
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-harness %s: unexpected arguments %v\n", set.Name(), set.Args())
		return exitUsage
	}
	if *layer != 2 && *layer != 3 {
		fmt.Fprintf(stderr, "flare-harness %s: --layer must be 2 or 3\n", set.Name())
		return exitUsage
	}
	return -1
}

// runCmd runs one layer and prints its report. Layer 2 reads its files from
// harness/layer2, so it runs from the repo root.
func runCmd(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("run", flag.ContinueOnError)
	layer := set.Int("layer", 0, "the layer to run: 2 or 3")
	folders := set.String("folders", "", "comma-separated code folders to scan (layer 3)")
	if code := parse(set, layer, args, stderr); code >= 0 {
		return code
	}
	o := harness.DefaultRunOptions(*layer)
	o.Folders = splitList(*folders)
	if *layer == 2 && len(o.Folders) > 0 {
		fmt.Fprintln(stderr, "flare-harness run: --folders is for layer 3; layer 2 scans its targets")
		return exitUsage
	}
	o.Engine = engine.ApplyResourceLimits(o.Engine)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	r, err := harness.RunLayer(ctx, *layer, o)
	if err != nil {
		fmt.Fprintf(stderr, "flare-harness run: %v\n", err)
		return errorCode(err)
	}
	fmt.Fprint(stdout, r.Markdown())
	if !r.Pass {
		return exitFailed
	}
	return exitOK
}

// reviewCmd stores one review: in harness/layer2/reviews.json for layer 2,
// and in the marks table of the real engine data folder for layer 3.
func reviewCmd(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("review", flag.ContinueOnError)
	layer := set.Int("layer", 0, "the layer of the difference: 2 or 3")
	scope := set.String("scope", "", "key, vuln, component or image")
	value := set.String("value", "", "the finding key, vulnerability ID, ecosystem|name or image digest")
	verdict := set.String("verdict", "", "flare_wrong, tool_wrong or accepted")
	reason := set.String("reason", "", "why, with links to the source records")
	who := set.String("who", edb.WhoBuilder, "owner or builder")
	if code := parse(set, layer, args, stderr); code >= 0 {
		return code
	}
	m := edb.MarkRecord{Scope: *scope, Value: *value, Who: *who, Verdict: *verdict, Reason: *reason}
	// Ruling R32: an owner review speaks for the owner, so a person confirms
	// it in a terminal, and an agent cannot record an owner check by mistake.
	if *who == edb.WhoOwner {
		prompt := fmt.Sprintf("Record your %s review of %s %s? Type yes: ", *verdict, *scope, *value)
		if err := agent.Confirm(confirmIn, stderr, stdinIsTerminal(), prompt); err != nil {
			if errors.Is(err, agent.ErrNoTerminal) {
				fmt.Fprintln(stderr, "flare-harness review: an owner review must be run by the owner in a terminal")
			} else {
				fmt.Fprintf(stderr, "flare-harness review: %v\n", err)
			}
			return exitNotConfirmed
		}
	}
	o := harness.DefaultRunOptions(*layer)
	if err := harness.AddReview(*layer, o, m); err != nil {
		fmt.Fprintf(stderr, "flare-harness review: %v\n", err)
		return errorCode(err)
	}
	fmt.Fprintf(stdout, "stored the %s review of %s %s: %s\n", *who, *scope, *value, *verdict)
	// The count shows a pattern that covers more than meant. It only
	// informs: the review is stored either way.
	if n, err := harness.CoveredByLastReport(*layer, o, m); err != nil {
		fmt.Fprintf(stdout, "no last report to count the covered differences: %v\n", err)
	} else {
		fmt.Fprintf(stdout, "it covers %d open differences of the last report\n", n)
	}
	return exitOK
}

// reportCmd prints the report of the last run of a layer.
func reportCmd(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("report", flag.ContinueOnError)
	layer := set.Int("layer", 0, "the layer: 2 or 3")
	if code := parse(set, layer, args, stderr); code >= 0 {
		return code
	}
	md, err := harness.LastReport(harness.DefaultRunOptions(*layer).RunsDir)
	if err != nil {
		fmt.Fprintf(stderr, "flare-harness report: %v\n", err)
		return exitFatal
	}
	_, _ = stdout.Write(md)
	return exitOK
}

func errorCode(err error) int {
	switch {
	case errors.Is(err, harness.ErrBadReview), errors.Is(err, harness.ErrBadOptions), errors.Is(err, engine.ErrBadOptions):
		return exitUsage
	case errors.Is(err, lock.ErrLocked):
		return exitLocked
	}
	return exitFatal
}

// splitList splits a comma-separated flag value and drops empty items.
func splitList(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
