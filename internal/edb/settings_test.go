package edb

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestReadOnlyOpenNeverWrites checks the mode the MCP server reads with: a
// missing file is not created, the stored data reads back, and a write
// fails, so nothing the agent asks for changes the store by that path.
func TestReadOnlyOpenNeverWrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "engine.db")
	if _, err := OpenReadOnly(path); !errors.Is(err, ErrNoDatabase) {
		t.Fatalf("OpenReadOnly of a missing file error = %v, want ErrNoDatabase", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("OpenReadOnly created %s (stat error %v)", path, err)
	}

	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	if err := w.SaveSettings(Settings{AgentAccess: true, AgentAccessSince: since, Folders: []string{"/code"}}); err != nil {
		t.Fatal(err)
	}
	w.Close()

	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.Settings()
	if err != nil || !s.AgentAccess || !s.AgentAccessSince.Equal(since) || len(s.Folders) != 1 {
		t.Errorf("Settings = %+v (err %v), want access on since %v with one folder", s, err, since)
	}
	if err := r.SaveSettings(Settings{}); err == nil {
		t.Errorf("SaveSettings on a read-only database succeeded, want an error")
	}
}

func TestTheAlertStateIsStored(t *testing.T) {
	d := openTemp(t)
	zero, err := d.AlertState()
	if err != nil || zero != (AlertState{}) {
		t.Fatalf("AlertState of a new database = %+v, %v, want the zero value", zero, err)
	}
	want := AlertState{
		LastSummary:  time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC),
		LastComplete: time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC),
		BlindSince:   time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC),
		BlindAlerted: true,
		FirstScan:    time.Date(2026, 10, 30, 7, 0, 0, 0, time.UTC),
	}
	if err := d.SaveAlertState(want); err != nil {
		t.Fatal(err)
	}
	got, err := d.AlertState()
	if err != nil {
		t.Fatal(err)
	}
	if !got.LastSummary.Equal(want.LastSummary) || !got.LastComplete.Equal(want.LastComplete) ||
		!got.BlindSince.Equal(want.BlindSince) || !got.BlindAlerted || !got.FirstScan.Equal(want.FirstScan) {
		t.Errorf("AlertState = %+v, want %+v", got, want)
	}

	// The settings of the person and the alert state share one table and
	// must not disturb each other.
	if err := d.SaveSettings(Settings{AgentAccess: true, Folders: []string{"/code"}}); err != nil {
		t.Fatal(err)
	}
	s, err := d.Settings()
	if err != nil || !s.AgentAccess || len(s.Folders) != 1 {
		t.Errorf("Settings = %+v, %v, want the saved settings and no error from the alert keys", s, err)
	}
	if again, err := d.AlertState(); err != nil || !again.LastSummary.Equal(want.LastSummary) || !again.BlindAlerted {
		t.Errorf("AlertState after SaveSettings = %+v, %v, want it kept", again, err)
	}
}
