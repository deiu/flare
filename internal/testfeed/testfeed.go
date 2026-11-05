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
// the manifest of the last one. A folder name that is not absolute is taken
// relative to Root. One pipeline store lives across all folders, so a later
// folder holds only its changes: a put adds or replaces a record and a del
// removes one. Each folder is one publish, and the feed seq follows the
// order, not the folder name.
//
// The feed is signed with the committed test key, which must never sign a
// real feed.
func Build(t testing.TB, outDir string, seqDirs ...string) feed.Manifest {
	t.Helper()
	key, err := feed.LoadPrivateKey(filepath.Join(Root(), "test.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "pipeline.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var m feed.Manifest
	for _, dir := range seqDirs {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(Root(), dir)
		}
		seq, err := st.BeginRun()
		if err != nil {
			t.Fatal(err)
		}
		applyDir(t, st, dir, seq)
		m, err = publish.Publish(st, outDir, seq, key, retention, epoch.Add(time.Duration(seq)*time.Hour), false)
		if err != nil {
			t.Fatalf("publish seq %d of %s: %v", seq, dir, err)
		}
	}
	return m
}

// applyDir applies every <shard>.jsonl file of dir to st at seq.
func applyDir(t testing.TB, st *store.Store, dir string, seq int64) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no .jsonl files in %s", dir)
	}
	for _, f := range files {
		shard := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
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
				t.Fatalf("%s entry %d: %v", f, line, err)
			}
			apply(t, st, f, shard, e, seq)
		}
	}
}

// apply stores one entry. A del of a record that is not there is a mistake in
// the fixture, because it would publish no delta.
func apply(t testing.TB, st *store.Store, file, shard string, e feed.Entry, seq int64) {
	t.Helper()
	switch e.Op {
	case feed.OpPut:
		if e.Vuln != nil && !slices.ContainsFunc(e.Vuln.Affected, func(a feed.Affected) bool {
			return feed.ShardID(a.Ecosystem) == shard
		}) {
			t.Fatalf("%s: %s has no affected package of shard %s", file, e.ID, shard)
		}
		if _, err := st.Put(source, shard, e, seq); err != nil {
			t.Fatalf("%s: put %s: %v", file, e.ID, err)
		}
	case feed.OpDel:
		ok, err := st.Delete(source, shard, e.ID, seq)
		if err != nil {
			t.Fatalf("%s: del %s: %v", file, e.ID, err)
		}
		if !ok {
			t.Fatalf("%s: del %s: no such record in shard %s", file, e.ID, shard)
		}
	default:
		t.Fatalf("%s: %s has unknown op %q", file, e.ID, e.Op)
	}
}
