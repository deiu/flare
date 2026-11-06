package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/lock"
)

// TestTheLastCommandPrintsTheSavedScanOnly checks `flare-engine last`, the
// command that the app runs at launch to show the saved scan before its own
// scan ends. It must print the stored JSON as it is, give its own exit code
// when there is nothing to show, and only read: it works while a scan holds
// engine.lock, and it creates no database.
func TestTheLastCommandPrintsTheSavedScanOnly(t *testing.T) {
	tests := []struct {
		name string
		// seed prepares the data folder and returns the bytes that stdout
		// must hold, or nil when stdout must be empty.
		seed  func(t *testing.T, data string) []byte
		extra []string
		want  int
	}{
		{"a saved scan prints byte for byte", savedBody, nil, exitOK},
		{"the format json is accepted", savedBody, []string{"--format", "json"}, exitOK},
		{"a saved scan prints while a scan holds the lock", func(t *testing.T, data string) []byte {
			body := savedBody(t, data)
			release, err := lock.Acquire(filepath.Join(data, "engine.lock"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(release)
			return body
		}, nil, exitOK},
		{"a database with no saved scan has no scan", func(t *testing.T, data string) []byte {
			db, err := edb.Open(filepath.Join(data, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.Close()
			return nil
		}, nil, exitNoScan},
		{"a database of a newer Flare is fatal", func(t *testing.T, data string) []byte {
			savedBody(t, data)
			raw, err := sql.Open("sqlite", filepath.Join(data, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if _, err := raw.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, 1000)); err != nil {
				t.Fatal(err)
			}
			return nil
		}, nil, exitFatal},
		{"another format is a usage error", savedBody, []string{"--format", "text"}, exitUsage},
		{"an empty data folder is a usage error", func(*testing.T, string) []byte { return nil }, []string{"--data", ""}, exitUsage},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := t.TempDir()
			want := tc.seed(t, data)
			var stdout bytes.Buffer
			args := append([]string{"last", "--data", data}, tc.extra...)
			if code := dispatch(args, &stdout, &bytes.Buffer{}); code != tc.want {
				t.Fatalf("exit code = %d, want %d", code, tc.want)
			}
			if tc.want != exitOK {
				want = nil
			}
			if !bytes.Equal(stdout.Bytes(), want) {
				t.Errorf("stdout = %q, want %q", stdout.Bytes(), want)
			}
		})
	}
}

// TestTheLastCommandCreatesNoDatabase checks that a data folder that does
// not exist gives the no scan exit code and still does not exist after the
// run: the app runs `last` before any scan, and a read must not leave a
// folder or a file that a later scan would take for its own.
func TestTheLastCommandCreatesNoDatabase(t *testing.T) {
	data := filepath.Join(t.TempDir(), "engine")
	if code := dispatch([]string{"last", "--data", data}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitNoScan {
		t.Fatalf("exit code = %d, want %d", code, exitNoScan)
	}
	if _, err := os.Stat(data); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the data folder exists after the run (stat err = %v)", err)
	}
}

// savedBody saves a scan in the data folder and returns the JSON that the
// database holds for it, which is what `last` must print.
func savedBody(t *testing.T, data string) []byte {
	t.Helper()
	seedSavedScan(t, data)
	db, err := edb.OpenReadOnly(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	body, ok, err := db.LastOutput()
	if err != nil || !ok {
		t.Fatalf("LastOutput: ok %v, err %v", ok, err)
	}
	return body
}
