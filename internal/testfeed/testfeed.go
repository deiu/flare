// Package testfeed builds the frozen test feed that the engine tests read.
//
// The feed is kept in Git as plain JSON lines (testdata/golden/feed), so a
// reviewer can read every record. Build turns those lines into a signed feed
// with the real pipeline publish code, so the files have exactly the format
// the pipeline ships.
package testfeed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/store"
)

const (
	// source is the one store source name of every test entry.
	source = "testfeed"
	// retention is the pipeline's default, so that a delta stays listed.
	retention = 168 * time.Hour
)

// epoch is the publish time of seq 0. Each seq adds one hour, so that the
// bytes of a built feed are the same on every run.
var epoch = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

// Root returns the absolute path of testdata/golden/feed. It finds the repo
// root from the location of this source file, so it works from the test
// folder of any package. (A build with -trimpath would hide that location;
// the tests are never built that way.)
func Root() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("testfeed: cannot locate the source file")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "testdata", "golden", "feed")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("testfeed: no go.mod above " + file)
		}
		dir = parent
	}
}

// PubKeyPath returns the absolute path of the test public key.
func PubKeyPath() string { return filepath.Join(Root(), "test.key.pub") }

// Build publishes the seq folders to outDir, in the order given, and returns
// the manifest of the last one. It is BuildFeed for a test: any error fails
// the test.
func Build(t testing.TB, outDir string, seqDirs ...string) feed.Manifest {
	t.Helper()
	m, err := BuildFeed(outDir, seqDirs...)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// BuildFeed publishes the seq folders to outDir, in the order given, and
// returns the manifest of the last one. A folder name that is not absolute is
// taken relative to Root. One pipeline store lives across all folders, so a
// later folder holds only its changes: a put adds or replaces a record and a
// del removes one. Each folder is one publish, and the feed seq follows the
// order, not the folder name. It returns errors instead of failing a test, so
// that a program outside the tests (scripts/app-fixture.sh) can build the
// same feed.
//
// The feed is signed with the committed test key, which must never sign a
// real feed.
func BuildFeed(outDir string, seqDirs ...string) (feed.Manifest, error) {
	key, err := feed.LoadPrivateKey(filepath.Join(Root(), "test.key"))
	if err != nil {
		return feed.Manifest{}, err
	}
	// The pipeline store is scratch: only the published feed is kept.
	tmp, err := os.MkdirTemp("", "testfeed-")
	if err != nil {
		return feed.Manifest{}, err
	}
	defer os.RemoveAll(tmp)
	st, err := store.Open(filepath.Join(tmp, "pipeline.db"))
	if err != nil {
		return feed.Manifest{}, err
	}
	defer st.Close()
	var m feed.Manifest
	for _, dir := range seqDirs {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(Root(), dir)
		}
		seq, err := st.BeginRun()
		if err != nil {
			return feed.Manifest{}, err
		}
		if err := applyDir(st, dir, seq); err != nil {
			return feed.Manifest{}, err
		}
		m, err = publish.Publish(st, outDir, seq, key, retention, epoch.Add(time.Duration(seq)*time.Hour), false, publish.Fields{})
		if err != nil {
			return feed.Manifest{}, fmt.Errorf("publish seq %d of %s: %w", seq, dir, err)
		}
	}
	return m, nil
}

// applyDir applies every <shard>.jsonl file of dir to st at seq.
func applyDir(st *store.Store, dir string, seq int64) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no .jsonl files in %s", dir)
	}
	for _, f := range files {
		shard := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		raw, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		// Unknown fields are an error, so that a typo in a field name
		// cannot silently drop data from a fixture.
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		for line := 1; ; line++ {
			var e feed.Entry
			if err := dec.Decode(&e); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return fmt.Errorf("%s entry %d: %w", f, line, err)
			}
			if err := apply(st, f, shard, e, seq); err != nil {
				return err
			}
		}
	}
	return nil
}

// apply stores one entry. A del of a record that is not there is a mistake in
// the fixture, because it would publish no delta.
func apply(st *store.Store, file, shard string, e feed.Entry, seq int64) error {
	switch e.Op {
	case feed.OpPut:
		if e.Vuln != nil && !slices.ContainsFunc(e.Vuln.Affected, func(a feed.Affected) bool {
			return feed.ShardID(a.Ecosystem) == shard
		}) {
			return fmt.Errorf("%s: %s has no affected package of shard %s", file, e.ID, shard)
		}
		if _, err := st.Put(source, shard, e, seq); err != nil {
			return fmt.Errorf("%s: put %s: %w", file, e.ID, err)
		}
	case feed.OpDel:
		ok, err := st.Delete(source, shard, e.ID, seq)
		if err != nil {
			return fmt.Errorf("%s: del %s: %w", file, e.ID, err)
		}
		if !ok {
			return fmt.Errorf("%s: del %s: no such record in shard %s", file, e.ID, shard)
		}
	default:
		return fmt.Errorf("%s: %s has unknown op %q", file, e.ID, e.Op)
	}
	return nil
}
