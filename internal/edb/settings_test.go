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
