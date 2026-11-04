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
	"syscall"
	"time"

	"github.com/deiu/flare/internal/agent"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/lock"
)

// The person's terminal. Commands that act for the owner read the typed
// confirmation from it (engine design 12.6); tests replace both.
var (
	confirmIn       io.Reader = os.Stdin
	stdinIsTerminal           = func() bool { return agent.IsTerminal(os.Stdin) }
)

// confirm asks the person at the terminal to type yes. The prompt goes to
// stderr, because stdout of some commands is JSON.
func confirm(stderr io.Writer, prompt string) error {
	return agent.Confirm(confirmIn, stderr, stdinIsTerminal(), prompt)
}

// confirmCode returns the exit code of a failed confirmation and says why.
func confirmCode(stderr io.Writer, cmd string, err error) int {
	if errors.Is(err, agent.ErrNoTerminal) {
		fmt.Fprintf(stderr, "flare-engine %s: this acts for you, so run it yourself in a terminal; an agent cannot confirm it\n", cmd)
	} else {
		fmt.Fprintf(stderr, "flare-engine %s: %v\n", cmd, err)
	}
	return exitNotConfirmed
}

// dataFlags parses the data folder flag of a settings command. It returns
// the exit code to stop with, or -1 to go on.
func dataFlags(set *flag.FlagSet, args []string, stderr io.Writer) (string, int) {
	set.SetOutput(stderr)
	dataDir := set.String("data", engine.DefaultOptions().DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return "", exitOK
	} else if err != nil {
		return "", exitUsage
	}
	return *dataDir, -1
}

// writeCode returns the exit code of a settings write that failed.
func writeCode(stderr io.Writer, cmd string, err error) int {
	fmt.Fprintf(stderr, "flare-engine %s: %v\n", cmd, err)
	switch {
	case errors.Is(err, engine.ErrBadOptions):
		return exitUsage
	case errors.Is(err, lock.ErrLocked):
		return exitLocked
	}
	return exitFatal
}

const agentUsage = "usage: flare-engine agent <enable|disable|setup> [--data DIR]"

// agentCmd runs `flare-engine agent`: it turns agent access on (after the
// warning and a typed yes) or off, or prints the configuration lines for the
// common agents (engine design 12.3).
func agentCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, agentUsage)
		return exitUsage
	}
	set := flag.NewFlagSet("agent "+args[0], flag.ContinueOnError)
	dataDir, code := dataFlags(set, args[1:], stderr)
	if code >= 0 {
		return code
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine agent: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	o := engine.DefaultOptions()
	o.DataDir = dataDir
	switch args[0] {
	case "enable":
		fmt.Fprint(stderr, agent.Warning)
		if err := confirm(stderr, "Type yes to turn on agent access: "); err != nil {
			return confirmCode(stderr, "agent enable", err)
		}
		if err := agent.SetAccess(o, true, time.Now()); err != nil {
			return writeCode(stderr, "agent enable", err)
		}
		fmt.Fprintln(stdout, "agent access is on")
	case "disable":
		// Turning access off gives nothing away, so it needs no person.
		if err := agent.SetAccess(o, false, time.Now()); err != nil {
			return writeCode(stderr, "agent disable", err)
		}
		fmt.Fprintln(stdout, "agent access is off")
	case "setup":
		path, err := os.Executable()
		if err == nil {
			path, err = filepath.Abs(path)
		}
		if err != nil {
			fmt.Fprintf(stderr, "flare-engine agent setup: cannot find this program's path: %v\n", err)
			return exitFatal
		}
		if err := agent.Setup(stdout, path); err != nil {
			return exitFatal
		}
	default:
		fmt.Fprintf(stderr, "flare-engine agent: unknown command %q\n%s\n", args[0], agentUsage)
		return exitUsage
	}
	return exitOK
}

const foldersUsage = "usage: flare-engine folders <set a,b|show> [--data DIR]"

// foldersCmd runs `flare-engine folders`: it stores the code folders that a
// scan given none reads, so a scan that the agent starts covers the same code
// (engine design 12.3), or shows them.
func foldersCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, foldersUsage)
		return exitUsage
	}
	set := flag.NewFlagSet("folders "+args[0], flag.ContinueOnError)
	dataDir, code := dataFlags(set, args[1:], stderr)
	if code >= 0 {
		return code
	}
	o := engine.DefaultOptions()
	o.DataDir = dataDir
	switch {
	case args[0] == "set" && set.NArg() == 1:
		// Engine design 12.5 and 12.6: the folders decide what the owner's
		// and the agent's scans read, so changing them acts for the owner and
		// a person confirms it.
		folders := splitList(set.Arg(0))
		if err := confirm(stderr, fmt.Sprintf("Scan these folders for code: %v? Type yes: ", folders)); err != nil {
			return confirmCode(stderr, "folders set", err)
		}
		if err := agent.SetFolders(o, folders); err != nil {
			return writeCode(stderr, "folders set", err)
		}
		fallthrough
	case args[0] == "show" && set.NArg() == 0:
		st, err := agent.LoadSettings(o)
		if err != nil {
			fmt.Fprintf(stderr, "flare-engine folders: %v\n", err)
			return exitFatal
		}
		if len(st.Folders) == 0 {
			fmt.Fprintln(stdout, "no folders selected")
		}
		for _, f := range st.Folders {
			fmt.Fprintln(stdout, f)
		}
		return exitOK
	}
	fmt.Fprintln(stderr, foldersUsage)
	return exitUsage
}

// mcpCmd runs `flare-engine mcp`: the MCP server on stdin and stdout, which
// the agent starts (engine design 12.3). It answers until the agent closes
// stdin. Stdout is the protocol, so every message of its own goes to stderr.
func mcpCmd(args []string, stderr io.Writer) int {
	def := engine.DefaultOptions()
	set := flag.NewFlagSet("mcp", flag.ContinueOnError)
	set.SetOutput(stderr)
	feedURL := set.String("feed", def.FeedURL, "feed folder, file:// URL or http(s):// base URL")
	pubKey := set.String("pubkey", def.PubKeyPath, "public key file that verifies the manifest")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine mcp: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	o := def
	o.FeedURL, o.PubKeyPath, o.DataDir = *feedURL, *pubKey, *dataDir
	// The server runs beside the person's work for a whole agent session, so
	// it keeps the limits of a background run.
	o.Background = true
	o = engine.ApplyResourceLimits(o)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := agent.Serve(ctx, o, os.Stdin, os.Stdout); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		fmt.Fprintf(stderr, "flare-engine mcp: %v\n", err)
		return exitFatal
	}
	return exitOK
}
