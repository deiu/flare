package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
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

// fromApp says whether the Flare app started this engine, which `--app` on
// `folders set`, `agent enable` and `mark --thing` needs in place of the typed yes (ruling
// R189). Tests replace it, because the test binary is never the app.
var fromApp = agent.FromApp

// confirm asks the person at the terminal to type yes. The prompt goes to
// stderr, because stdout of some commands is JSON.
func confirm(stderr io.Writer, prompt string) error {
	return agent.Confirm(confirmIn, stderr, stdinIsTerminal(), prompt)
}

// confirmCode returns the exit code of a failed confirmation and says why.
func confirmCode(stderr io.Writer, cmd string, err error) int {
	switch {
	case errors.Is(err, agent.ErrNoTerminal):
		fmt.Fprintf(stderr, "flare-engine %s: this acts for you, so run it yourself in a terminal; an agent cannot confirm it\n", cmd)
	case errors.Is(err, agent.ErrNotTheApp):
		fmt.Fprintf(stderr, "flare-engine %s: --app is for the Flare app; run the command without --app in a terminal (%v)\n", cmd, err)
	default:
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

const agentUsage = "usage: flare-engine agent <enable [--app]|disable|setup [--format text|json]> [--data DIR]"

// enginePath gives the path of this program, which `agent setup` names in the
// lines it prints. Tests replace it, because the test binary is no engine.
var enginePath = os.Executable

// agentCmd runs `flare-engine agent`: it turns agent access on (after the
// warning and a typed yes) or off, or prints the configuration lines for the
// common agents (engine design 12.3).
func agentCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, agentUsage)
		return exitUsage
	}
	set := flag.NewFlagSet("agent "+args[0], flag.ContinueOnError)
	// Only enable has --app: disable needs no person, and setup changes
	// nothing.
	app := new(bool)
	if args[0] == "enable" {
		app = set.Bool("app", false, "skip the warning and the typed yes; works only when the Flare app starts the engine")
	}
	// Only setup has --format: the app reads the JSON form, a terminal the
	// text (R700).
	format := new(string)
	if args[0] == "setup" {
		format = set.String("format", "text", "output format: text or json")
	}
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
		if *app {
			// The app showed its own warning and its own confirmation
			// (ruling R191), so the engine shows neither.
			if err := fromApp(); err != nil {
				return confirmCode(stderr, "agent enable", err)
			}
		} else {
			fmt.Fprint(stderr, agent.Warning)
			if err := confirm(stderr, "Type yes to turn on agent access: "); err != nil {
				return confirmCode(stderr, "agent enable", err)
			}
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
		if *format != "text" && *format != "json" {
			fmt.Fprintf(stderr, "flare-engine agent setup: unknown format %q, use text or json\n", *format)
			return exitUsage
		}
		path, err := enginePath()
		if err == nil {
			path, err = filepath.Abs(path)
		}
		if err != nil {
			fmt.Fprintf(stderr, "flare-engine agent setup: cannot find this program's path: %v\n", err)
			return exitFatal
		}
		if *format == "json" {
			out, err := json.Marshal(agent.Snippets(path))
			if err != nil {
				fmt.Fprintf(stderr, "flare-engine agent setup: %v\n", err)
				return exitFatal
			}
			fmt.Fprintf(stdout, "%s\n", out)
		} else if err := agent.Setup(stdout, path); err != nil {
			return exitFatal
		}
	default:
		fmt.Fprintf(stderr, "flare-engine agent: unknown command %q\n%s\n", args[0], agentUsage)
		return exitUsage
	}
	return exitOK
}

const foldersUsage = "usage: flare-engine folders <set a,b|exclude a,b|show> [--data DIR]\n       flare-engine folders set --app [--data DIR] -- [folder ...]  (the Flare app only)\n       flare-engine folders exclude --app [--data DIR] -- [folder ...]  (the Flare app only)"

// foldersCmd runs `flare-engine folders`: it stores the code folders that a
// scan given none reads, so a scan that the agent starts covers the same code
// (engine design 12.3), or the folders inside them that no scan reads (ruling
// R843), or shows both.
func foldersCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, foldersUsage)
		return exitUsage
	}
	set := flag.NewFlagSet("folders "+args[0], flag.ContinueOnError)
	app := new(bool)
	change := args[0] == "set" || args[0] == "exclude"
	if change {
		app = set.Bool("app", false, "skip the typed yes, and take each argument as one folder; works only when the Flare app starts the engine")
	}
	dataDir, code := dataFlags(set, args[1:], stderr)
	if code >= 0 {
		return code
	}
	o := engine.DefaultOptions()
	o.DataDir = dataDir
	switch {
	case change && (*app || set.NArg() == 1):
		cmd := "folders " + args[0]
		var folders []string
		if *app {
			// Ruling R190: the app passes each folder as its own argument
			// after --, so a comma or a leading dash in a name stays in the
			// name. No argument at all is the empty list: the person
			// removed the last folder.
			// The parent check goes first, so every --app from a shell
			// exits 5, whatever its arguments.
			if err := fromApp(); err != nil {
				return confirmCode(stderr, cmd, err)
			}
			folders = set.Args()
			if slices.Contains(folders, "") {
				fmt.Fprintf(stderr, "flare-engine %s: an empty folder name\n", cmd)
				return exitUsage
			}
		} else {
			// Engine design 12.5 and 12.6: the folders decide what the
			// owner's and the agent's scans read, so changing them acts for
			// the owner and a person confirms it. The excluded folders
			// narrow what the scans read, and an agent could hide a folder
			// from the owner's scans with them, so they need the same yes.
			folders = splitList(set.Arg(0))
			prompt := fmt.Sprintf("Scan these folders for code: %v? Type yes: ", folders)
			if args[0] == "exclude" {
				prompt = fmt.Sprintf("Never read these folders inside your code folders: %v? Type yes: ", folders)
			}
			if err := confirm(stderr, prompt); err != nil {
				return confirmCode(stderr, cmd, err)
			}
		}
		save := agent.SetFolders
		if args[0] == "exclude" {
			save = agent.SetExcludedFolders
		}
		if err := save(o, folders); err != nil {
			return writeCode(stderr, cmd, err)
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
		// The excluded folders follow under their own line, and only when
		// there are some, so the output of a person with none is as before.
		if len(st.ExcludedFolders) > 0 {
			fmt.Fprintln(stdout, "excluded:")
		}
		for _, f := range st.ExcludedFolders {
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
	feedURL := set.String("feed", "", "feed folder, file:// URL or http(s):// base URL; empty means the address that a signed move stored, else the address of this build")
	pubKey := set.String("pubkey", "", "the one public key file that verifies the manifest, instead of the keys of this build; empty means the keys of this build")
	dataDir := set.String("data", def.DataDir, "engine data folder")
	noSync := set.Bool("no-sync", false, "the flare_scan tool scans with the feed data already stored and sends no request")
	frozen := set.Bool("frozen-feed", false, "for the dry run: the flare_scan tool scans with the stored feed, sends no request, and treats the stored feed as current")
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine mcp: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	if !frozenFlagsOK("mcp", *noSync, *frozen, *dataDir, def.DataDir, stderr) {
		return exitUsage
	}
	o := def
	o.FeedURL, o.PubKeyPath, o.DataDir = *feedURL, *pubKey, *dataDir
	o.BuildKeys = buildKeys
	o.NoSync = *noSync
	o.FrozenFeed = *frozen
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
