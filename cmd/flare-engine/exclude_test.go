package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestFoldersExcludeStoresTheExcludedFolders checks ruling R843: the
// excluded folders change only with a typed yes in a terminal, or from the
// Flare app with --app, where each argument is one folder and no argument
// clears the list. A stored folder that is gone is kept; a new one must
// exist. A refused change stores nothing.
func TestFoldersExcludeStoresTheExcludedFolders(t *testing.T) {
	data, a, b := t.TempDir(), t.TempDir(), t.TempDir()
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		name     string
		args     []string
		terminal bool
		typed    string
		app      error
		useApp   bool
		code     int
		want     []string
	}{
		{"no terminal is refused", []string{a}, false, "yes\n", nil, false, exitNotConfirmed, nil},
		{"a typed no is refused", []string{a}, true, "no\n", nil, false, exitNotConfirmed, nil},
		{"a typed yes stores the list", []string{a + "," + gone}, true, "yes\n", nil, false, exitOK, []string{a, gone}},
		{"a process that is not the app is refused", []string{"--app", "--", b}, true, "yes\n", errors.New("not the app"), true, exitNotConfirmed, []string{a, gone}},
		{"the app adds one, and a stored folder that is gone stays", []string{"--app", "--", a, gone, b}, false, "", nil, true, exitOK, []string{a, gone, b}},
		{"a new folder that does not exist is refused", []string{"--app", "--", a, filepath.Join(gone, "x")}, false, "", nil, true, exitUsage, []string{a, gone, b}},
		{"an empty folder name is a usage error", []string{"--app", "--", a, ""}, false, "", nil, true, exitUsage, []string{a, gone, b}},
		{"no argument from the app clears the list", []string{"--app", "--"}, false, "", nil, true, exitOK, nil},
	}
	for i, s := range steps {
		if i == 4 {
			// The folder goes away after it was stored.
			if err := os.Remove(gone); err != nil {
				t.Fatal(err)
			}
		}
		withTerminal(t, s.terminal, s.typed)
		if s.useApp {
			withApp(t, s.app)
		}
		args := append([]string{"folders", "exclude", "--data", data}, s.args...)
		if code := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); code != s.code {
			t.Errorf("%s: exit code = %d, want %d", s.name, code, s.code)
		}
		if got := loadSettings(t, data).ExcludedFolders; !slices.Equal(got, s.want) {
			t.Errorf("%s: excluded = %v, want %v", s.name, got, s.want)
		}
	}
}

// TestTheExcludedFoldersShow checks that `folders show` gives the excluded
// folders under their own line, and that `settings` always gives the list,
// empty and never null, so the app decodes one shape.
func TestTheExcludedFoldersShow(t *testing.T) {
	data := filepath.Join(t.TempDir(), "engine")
	code, gen := t.TempDir(), t.TempDir()
	read := func() []string {
		out, c := runSettings(t, data)
		if c != exitOK {
			t.Fatalf("settings exit code = %d", c)
		}
		raw, ok := out["excluded_folders"]
		if !ok {
			t.Fatal("excluded_folders is missing from the settings JSON")
		}
		var v []string
		if err := json.Unmarshal(raw, &v); err != nil || v == nil {
			t.Fatalf("excluded_folders = %s, want a list (%v)", raw, err)
		}
		return v
	}
	if got := read(); len(got) != 0 {
		t.Errorf("excluded_folders = %v with no database, want []", got)
	}
	withApp(t, nil)
	for _, args := range [][]string{
		{"folders", "set", "--app", "--data", data, "--", code},
		{"folders", "exclude", "--app", "--data", data, "--", gen},
	} {
		if c := dispatch(args, &bytes.Buffer{}, &bytes.Buffer{}); c != exitOK {
			t.Fatalf("%v: exit code = %d", args, c)
		}
	}
	if got := read(); !slices.Equal(got, []string{gen}) {
		t.Errorf("excluded_folders = %v, want [%s]", got, gen)
	}
	var stdout bytes.Buffer
	if c := dispatch([]string{"folders", "show", "--data", data}, &stdout, &bytes.Buffer{}); c != exitOK {
		t.Fatalf("folders show: exit code = %d", c)
	}
	// The text is for people; the test asks only that the excluded folder
	// shows, after the code folders.
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if c, g := slices.Index(lines, code), slices.Index(lines, gen); c < 0 || g <= c {
		t.Errorf("folders show = %q, want %s and then %s", lines, code, gen)
	}
}
