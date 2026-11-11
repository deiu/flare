package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

// TestTheWorktreesCommandSetsTheSetting checks ruling R659: the setting is
// off until a person turns it on, and the command needs a typed yes in a
// terminal, or the Flare app with --app. A wrong word or an extra argument is
// a usage error and changes nothing.
func TestTheWorktreesCommandSetsTheSetting(t *testing.T) {
	data := t.TempDir()
	steps := []struct {
		name     string
		args     []string
		terminal bool
		typed    string
		app      error // the parent check of --app; nil means the app
		useApp   bool
		code     int
		want     bool // the stored setting after the step
	}{
		{"off by default is shown by a no-op off", []string{"off"}, true, "yes\n", nil, false, exitOK, false},
		{"on with no terminal is refused", []string{"on"}, false, "yes\n", nil, false, exitNotConfirmed, false},
		{"on with a typed no is refused", []string{"on"}, true, "no\n", nil, false, exitNotConfirmed, false},
		{"on with a typed yes", []string{"on"}, true, "yes\n", nil, false, exitOK, true},
		{"off with a typed yes", []string{"off"}, true, "yes\n", nil, false, exitOK, false},
		{"on from the app", []string{"on", "--app"}, false, "", nil, true, exitOK, true},
		{"off from a process that is not the app is refused", []string{"off", "--app"}, true, "yes\n", errors.New("not the app"), true, exitNotConfirmed, true},
		{"a bad word is a usage error", []string{"maybe"}, true, "yes\n", nil, false, exitUsage, true},
		{"no word is a usage error", nil, true, "yes\n", nil, false, exitUsage, true},
		{"an extra argument is a usage error", []string{"off", "now"}, true, "yes\n", nil, false, exitUsage, true},
	}
	for _, s := range steps {
		withTerminal(t, s.terminal, s.typed)
		if s.useApp {
			withApp(t, s.app)
		}
		var stdout bytes.Buffer
		args := append([]string{"worktrees"}, s.args...)
		if len(s.args) > 0 && (s.args[0] == "on" || s.args[0] == "off") {
			args = append([]string{"worktrees", s.args[0], "--data", data}, s.args[1:]...)
		}
		if code := dispatch(args, &stdout, &bytes.Buffer{}); code != s.code {
			t.Errorf("%s: exit code = %d, want %d", s.name, code, s.code)
		}
		if got := loadSettings(t, data).ScanWorktrees; got != s.want {
			t.Errorf("%s: stored scan_worktrees = %v, want %v", s.name, got, s.want)
		}
		if s.code == exitOK && stdout.Len() == 0 {
			t.Errorf("%s: no line printed", s.name)
		}
	}
}

// TestTheWorktreesCommandIsRefusedOutsideTheApp checks the R189 parent check
// with the real function: the test binary is not the Flare app.
func TestTheWorktreesCommandIsRefusedOutsideTheApp(t *testing.T) {
	data := t.TempDir()
	withTerminal(t, true, "yes\n")
	code := dispatch([]string{"worktrees", "on", "--app", "--data", data}, &bytes.Buffer{}, &bytes.Buffer{})
	if code != exitNotConfirmed {
		t.Errorf("exit code = %d, want %d", code, exitNotConfirmed)
	}
	if loadSettings(t, data).ScanWorktrees {
		t.Error("the setting changed for a process that is not the app")
	}
}

// TestTheSettingsCommandShowsScanWorktrees checks that the field is always
// there, false by default, and follows the setting (ruling R659).
func TestTheSettingsCommandShowsScanWorktrees(t *testing.T) {
	data := filepath.Join(t.TempDir(), "engine")
	read := func() bool {
		out, code := runSettings(t, data)
		if code != exitOK {
			t.Fatalf("settings exit code = %d", code)
		}
		raw, ok := out["scan_worktrees"]
		if !ok {
			t.Fatal("scan_worktrees is missing from the settings JSON")
		}
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("scan_worktrees = %s: %v", raw, err)
		}
		return v
	}
	if read() {
		t.Error("scan_worktrees = true with no database, want false")
	}
	withTerminal(t, true, "yes\n")
	if code := dispatch([]string{"worktrees", "on", "--data", data}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("worktrees on: exit code = %d", code)
	}
	if !read() {
		t.Error("scan_worktrees = false after worktrees on, want true")
	}
}
