package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/deiu/flare/internal/agent"
	"github.com/deiu/flare/internal/engine"
)

const worktreesUsage = "usage: flare-engine worktrees <on|off> [--app] [--data DIR]"

// worktreesCmd runs `flare-engine worktrees`: it turns the scan of linked
// Git worktrees on or off (ruling R659). Off is the default. The setting
// decides what the owner's and the agent's scans read, so it acts for the
// owner as `folders set` does: a typed yes in a terminal, or --app when the
// Flare app starts the engine (ruling R189).
func worktreesCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "on" && args[0] != "off") {
		fmt.Fprintln(stderr, worktreesUsage)
		return exitUsage
	}
	on := args[0] == "on"
	set := flag.NewFlagSet("worktrees "+args[0], flag.ContinueOnError)
	app := set.Bool("app", false, "skip the typed yes; works only when the Flare app starts the engine")
	dataDir, code := dataFlags(set, args[1:], stderr)
	if code >= 0 {
		return code
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine worktrees: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	o := engine.DefaultOptions()
	o.DataDir = dataDir
	cmd := "worktrees " + args[0]
	if *app {
		if err := fromApp(); err != nil {
			return confirmCode(stderr, cmd, err)
		}
	} else {
		prompt := "Skip linked Git worktrees when scanning code? Type yes: "
		if on {
			prompt = "Scan linked Git worktrees too? Type yes: "
		}
		if err := confirm(stderr, prompt); err != nil {
			return confirmCode(stderr, cmd, err)
		}
	}
	if err := agent.SetScanWorktrees(o, on); err != nil {
		return writeCode(stderr, cmd, err)
	}
	if on {
		fmt.Fprintln(stdout, "scanning linked Git worktrees is on")
	} else {
		fmt.Fprintln(stdout, "scanning linked Git worktrees is off")
	}
	return exitOK
}
