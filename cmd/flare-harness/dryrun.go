package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/deiu/flare/internal/dryrun"
)

const dryrunUsage = `usage:
  flare-harness dryrun prepare [--when today] [--repo PATH]... [--engine PATH] [--prompt PATH] [--root DIR]
  flare-harness dryrun finish RUN
  flare-harness dryrun clean RUN [--all] [--root DIR]`

// dryrunTimeout bounds one prepare or finish: the copies and a recording
// scan.
const dryrunTimeout = 2 * time.Hour

// repoList is a repeatable --repo flag.
type repoList []string

func (r *repoList) String() string     { return strings.Join(*r, ",") }
func (r *repoList) Set(v string) error { *r = append(*r, v); return nil }

func dryrunCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, dryrunUsage)
		return exitUsage
	}
	switch args[0] {
	case "prepare":
		return dryrunPrepare(args[1:], stdout, stderr)
	case "finish":
		return dryrunFinish(args[1:], stdout, stderr)
	case "clean":
		return dryrunClean(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "flare-harness dryrun: unknown subcommand %q\n%s\n", args[0], dryrunUsage)
	return exitUsage
}

// dryrunRoot is the run root. It is a variable so that a test can point the
// command at a temporary folder; the real one is never used by a test.
var dryrunRoot = dryrun.DefaultRoot

// dryrunOptions lets a test replace the real data folder and the home folder.
var dryrunOptions = dryrun.DefaultOptions

func dryrunPrepare(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("dryrun prepare", flag.ContinueOnError)
	set.SetOutput(stderr)
	when := set.String("when", "today", "comma-separated time words of the repo things to copy: today, this_week, later")
	var repos repoList
	set.Var(&repos, "repo", "a repo folder to copy (repeatable); with none, the repos of the saved scan are used")
	engineBin := set.String("engine", "", "the engine binary (default bin/flare-engine of the current folder)")
	prompt := set.String("prompt", filepath.Join("harness", "dryrun", "prompt.md"), "the prompt template")
	rootFlag := set.String("root", "", "the run root (default ~/.flare-dry-run); runs are made in <root>/runs")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-harness dryrun prepare: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if *engineBin == "" {
		def := filepath.Join("bin", "flare-engine")
		if _, err := os.Stat(def); err != nil {
			fmt.Fprintln(stderr, "flare-harness dryrun prepare: no --engine and no bin/flare-engine in the current folder")
			return exitFatal
		}
		*engineBin = def
	}
	absEngine, err := filepath.Abs(*engineBin)
	if err != nil {
		fmt.Fprintf(stderr, "flare-harness dryrun prepare: %v\n", err)
		return exitFatal
	}
	o := dryrunOptions()
	o.Root = dryrunRoot()
	if *rootFlag != "" {
		o.Root = *rootFlag
	}
	o.Engine = absEngine
	o.PromptPath = *prompt
	o.Repos = repos
	o.When = splitList(*when)
	o.Warn = func(w string) { fmt.Fprintln(stderr, "warning:", w) }

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, dryrunTimeout)
	defer cancel()
	res, err := dryrun.Prepare(ctx, o)
	if err != nil {
		fmt.Fprintf(stderr, "flare-harness dryrun prepare: %v\n", err)
		return exitFatal
	}
	b := res.Baseline
	for _, s := range b.Sources {
		if s.Copy != "" {
			fmt.Fprintf(stdout, "copy: %s\n", s.Copy)
		}
	}
	fmt.Fprintf(stdout, "copy method: %s\n", b.CopyMethod)
	fmt.Fprintf(stdout, "baseline: %d findings, things %v\n", b.Counts.Findings, b.Counts.Things)
	// The script reads the last line of standard output.
	fmt.Fprintln(stdout, res.Dir)
	return exitOK
}

func dryrunFinish(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("dryrun finish", flag.ContinueOnError)
	set.SetOutput(stderr)
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil || set.NArg() != 1 {
		fmt.Fprintln(stderr, dryrunUsage)
		return exitUsage
	}
	run := set.Arg(0)
	o := dryrunOptions()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, dryrunTimeout)
	defer cancel()
	s, err := dryrun.Finish(ctx, run, dryrun.FinishOptions{RealDataDir: o.RealDataDir, Now: o.Now, Scan: o.Scan})
	if errors.Is(err, dryrun.ErrIsolation) {
		fmt.Fprintf(stderr, "flare-harness dryrun finish: %v\n", err)
		return exitFailed
	}
	if err != nil {
		fmt.Fprintf(stderr, "flare-harness dryrun finish: %v\n", err)
		return exitFatal
	}
	fmt.Fprintf(stdout, "before: %d findings, things %v\nafter: %d findings, things %v, %d done\nisolation: pass\n",
		s.Before.Findings, s.Before.Things, s.After.Findings, s.After.Things, s.After.Done)
	return exitOK
}

func dryrunClean(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("dryrun clean", flag.ContinueOnError)
	set.SetOutput(stderr)
	all := set.Bool("all", false, "remove the whole run folder, the report too")
	rootFlag := set.String("root", "", "the run root that the run was made under (default ~/.flare-dry-run)")
	// Go's flag package stops at the first argument that is not a flag, so
	// RUN may come before --all: parse the flags on each side.
	var rest []string
	for len(args) > 0 {
		if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
			return exitOK
		} else if err != nil {
			return exitUsage
		}
		args = set.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	if len(rest) != 1 {
		fmt.Fprintln(stderr, dryrunUsage)
		return exitUsage
	}
	root := dryrunRoot()
	if *rootFlag != "" {
		root = *rootFlag
	}
	if err := dryrun.Clean(root, rest[0], *all); err != nil {
		fmt.Fprintf(stderr, "flare-harness dryrun clean: %v\n", err)
		return exitFatal
	}
	return exitOK
}
