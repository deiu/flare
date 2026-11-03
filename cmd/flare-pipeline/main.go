// Command flare-pipeline builds the signed Flare advisory feed.
package main

import (
	"flag"
	"fmt"
	"os"
	"slices"
)

var subcommands = []string{"run", "serve", "keygen", "mapping-candidates"}

func main() {
	os.Exit(dispatch(os.Args[1:]))
}

func dispatch(args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "usage: flare-pipeline <%s> [flags]\n", "run|serve|keygen|mapping-candidates")
		return 2
	}
	name := args[0]
	if !slices.Contains(subcommands, name) {
		fmt.Fprintf(os.Stderr, "flare-pipeline: unknown subcommand %q\n", name)
		return 2
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	configPath := fs.String("config", "pipeline.yaml", "path to the configuration file")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	fmt.Fprintf(os.Stderr, "flare-pipeline %s (config %s): not implemented\n", name, *configPath)
	return 1
}
