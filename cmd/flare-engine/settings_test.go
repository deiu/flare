package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/agent"
	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/lock"
)

// runSettings runs `flare-engine settings` and returns its exit code and the
// JSON object it printed, decoded field by field, so a test sees a null and
// an empty list as the app's decoder sees them.
func runSettings(t *testing.T, data string) (map[string]json.RawMessage, int) {
	t.Helper()
	var stdout bytes.Buffer
	code := dispatch([]string{"settings", "--format", "json", "--data", data}, &stdout, &bytes.Buffer{})
	if code != exitOK {
		if stdout.Len() > 0 {
			t.Errorf("exit code %d with stdout %q, want no output", code, stdout.String())
		}
		return nil, code
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("stdout is not the settings JSON: %v (%q)", err, stdout.String())
	}
	return out, code
}

// TestTheSettingsCommandWithNoDatabaseGivesTheDefaults checks ruling R192:
// the app reads the settings before any scan, so a data folder with no
// database gives access off, no date and an empty list (never null, so the
// app decodes one shape), and the read leaves no folder and no file behind
// that a later scan would take for its own.
func TestTheSettingsCommandWithNoDatabaseGivesTheDefaults(t *testing.T) {
	parent := t.TempDir()
	data := filepath.Join(parent, "engine")
	out, code := runSettings(t, data)
	if code != exitOK {
		t.Fatalf("exit code = %d, want %d", code, exitOK)
	}
	want := map[string]string{"agent_access": "false", "agent_access_since": "null", "folders": "[]"}
	for k, v := range want {
		if got := string(out[k]); got != v {
			t.Errorf("%s = %s, want %s", k, got, v)
		}
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > 0 {
		t.Errorf("the run left %d entries in the parent folder, want none", len(entries))
	}
}

// TestTheSettingsCommandShowsTheStoredSettings checks that the command prints
// what the settings store holds, and that it answers while a scan holds
// engine.lock (R192): the app shows the settings during its own scans.
func TestTheSettingsCommandShowsTheStoredSettings(t *testing.T) {
	data, folderA, folderB := t.TempDir(), t.TempDir(), t.TempDir()
	o := engine.DefaultOptions()
	o.DataDir = data
	since := time.Date(2026, 11, 6, 9, 30, 15, 250_000_000, time.UTC)
	if err := agent.SetFolders(o, []string{folderA, folderB}); err != nil {
		t.Fatal(err)
	}
	if err := agent.SetAccess(o, true, since); err != nil {
		t.Fatal(err)
	}
	release, err := lock.Acquire(filepath.Join(data, "engine.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	out, code := runSettings(t, data)
	if code != exitOK {
		t.Fatalf("exit code = %d, want %d", code, exitOK)
	}
	var access bool
	var at time.Time
	var folders []string
	for k, v := range map[string]any{"agent_access": &access, "agent_access_since": &at, "folders": &folders} {
		if err := json.Unmarshal(out[k], v); err != nil {
			t.Fatalf("%s = %s: %v", k, out[k], err)
		}
	}
	if !access {
		t.Error("agent_access = false, want true")
	}
	if !at.Equal(since) {
		t.Errorf("agent_access_since = %v, want %v", at, since)
	}
	if want := []string{folderA, folderB}; !slices.Equal(folders, want) {
		t.Errorf("folders = %v, want %v", folders, want)
	}
}

// TestTheSettingsCommandRefusesANewerDatabase checks that a database made by
// a newer Flare stops the command with exit code 1 and no output, as on the
// other commands (edb.ErrNewerSchema): this Flare cannot know what the newer
// settings mean.
func TestTheSettingsCommandRefusesANewerDatabase(t *testing.T) {
	data := t.TempDir()
	db, err := edb.Open(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	raw, err := sql.Open("sqlite", filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, 1000)); err != nil {
		t.Fatal(err)
	}
	if _, code := runSettings(t, data); code != exitFatal {
		t.Fatalf("exit code = %d, want %d", code, exitFatal)
	}
}
