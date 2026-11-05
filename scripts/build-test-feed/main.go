// Command build-test-feed writes the signed test feed of
// testdata/golden/feed (seq1) to a folder. scripts/app-fixture.sh runs it,
// because the engine reads only a signed feed and only the testfeed package
// can build one from the JSON lines in Git.
package main

import (
	"fmt"
	"os"

	"github.com/deiu/flare/internal/testfeed"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: build-test-feed <out-folder>")
		os.Exit(1)
	}
	// Only seq1, as in every layer 1 case, so the fixture sees the feed that
	// the golden cases see.
	if _, err := testfeed.BuildFeed(os.Args[1], "seq1"); err != nil {
		fmt.Fprintf(os.Stderr, "build-test-feed: %v\n", err)
		os.Exit(1)
	}
}
