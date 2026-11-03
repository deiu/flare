// Command flare-pipeline builds the signed Flare advisory feed.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/source/cvelist"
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
	set := flag.NewFlagSet(name, flag.ContinueOnError)
	configPath := set.String("config", "pipeline.yaml", "path to the configuration file")
	query := set.String("query", "", "text to look for in CVE vendor and product names (mapping-candidates)")
	if err := set.Parse(args[1:]); err != nil {
		return 2
	}
	if name == "mapping-candidates" {
		return mappingCandidates(*configPath, *query, os.Stdout, os.Stderr)
	}
	fmt.Fprintf(os.Stderr, "flare-pipeline %s (config %s): not implemented\n", name, *configPath)
	return 1
}

// mappingCandidates prints the vendor and product pairs of the cached CVE
// baseline that contain query.
func mappingCandidates(configPath, query string, stdout, stderr io.Writer) int {
	if query == "" {
		fmt.Fprintln(stderr, "flare-pipeline mapping-candidates: --query is required")
		return 2
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return 1
	}
	baseline := filepath.Join(cfg.CacheDir, "cvelist", "baseline.zip")
	if _, err := os.Stat(baseline); errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(stderr, "no cached CVE baseline; run a full cvelist sync first")
		return 1
	}
	if err := cvelist.Candidates(baseline, query, stdout); err != nil {
		fmt.Fprintf(stderr, "flare-pipeline: %v\n", err)
		return 1
	}
	return 0
}
