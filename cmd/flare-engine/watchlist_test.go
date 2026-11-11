package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/agent"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/watch"
)

// runWatchlist runs the command with a fake home and root, so that a test
// never reads the real /Applications or ~/Library/CloudStorage.
func runWatchlist(t *testing.T, data, home, root string) watch.List {
	t.Helper()
	var stdout bytes.Buffer
	code := dispatch([]string{"watchlist", "--format", "json", "--data", data, "--home", home, "--root", root}, &stdout, &bytes.Buffer{})
	if code != exitOK {
		t.Fatalf("exit code = %d, want %d", code, exitOK)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("stdout is not JSON: %v (%q)", err, stdout.String())
	}
	for k, v := range out {
		if string(v) == "null" {
			t.Errorf("%s is null, want a value or an empty list", k)
		}
	}
	var l watch.List
	if err := json.Unmarshal(stdout.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

// TestWatchlistPrintsTheListAndMakesNoFile checks that the command reads the
// stored folders without writing anything: with no database it prints no
// code folder and makes no file or folder, and with a database it prints the
// folders resolved and leaves the database bytes as they were.
func TestWatchlistPrintsTheListAndMakesNoFile(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Run("a data folder with no database", func(t *testing.T) {
		parent := t.TempDir()
		l := runWatchlist(t, filepath.Join(parent, "engine"), home, root)
		if len(l.CodeFolders) != 0 {
			t.Errorf("code_folders = %v, want none", l.CodeFolders)
		}
		if len(l.SkipNames) == 0 || len(l.CodeNames) == 0 {
			t.Errorf("skip_names %v and code_names %v must not be empty", l.SkipNames, l.CodeNames)
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) > 0 {
			t.Errorf("the run left %d entries in the parent folder, want none", len(entries))
		}
	})
	t.Run("a database with folders", func(t *testing.T) {
		data, project := t.TempDir(), t.TempDir()
		o := engine.DefaultOptions()
		o.DataDir = data
		if err := agent.SetFolders(o, []string{project}); err != nil {
			t.Fatal(err)
		}
		files, err := filepath.Glob(filepath.Join(data, "*"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no database files in %s (%v)", data, err)
		}
		before := map[string][]byte{}
		for _, f := range files {
			if before[f], err = os.ReadFile(f); err != nil {
				t.Fatal(err)
			}
		}
		l := runWatchlist(t, data, home, root)
		resolved, err := filepath.EvalSymlinks(project)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(l.CodeFolders, []string{resolved}) {
			t.Errorf("code_folders = %v, want [%s]", l.CodeFolders, resolved)
		}
		after, err := filepath.Glob(filepath.Join(data, "*"))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(after, files) {
			t.Errorf("files after = %v, before = %v", after, files)
		}
		for f, b := range before {
			got, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, b) {
				t.Errorf("%s changed during the run", f)
			}
		}
	})
}
