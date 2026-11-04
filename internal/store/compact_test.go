package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

func pragmaInt(t *testing.T, s *Store, name string) int {
	t.Helper()
	var v int
	if err := s.db.QueryRow(`PRAGMA ` + name).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// fillAndEmpty adds about 20 MB to a scratch table and deletes it again, so
// the file keeps free pages.
func fillAndEmpty(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`CREATE TABLE scratch (id INTEGER PRIMARY KEY, b BLOB)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if _, err := s.db.Exec(`INSERT INTO scratch (b) VALUES (zeroblob(1048576))`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(`DELETE FROM scratch`); err != nil {
		t.Fatal(err)
	}
}

func TestCompactGivesBackFreePages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	fillAndEmpty(t, s)
	if _, err := s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	before := fileSize(t, path)
	if before < 20<<20 {
		t.Fatalf("the test needs a file of at least 20 MB, got %d", before)
	}
	if _, err := s.Compact(false); err != nil {
		t.Fatal(err)
	}
	if after := fileSize(t, path); after >= before/2 {
		t.Errorf("file is %d bytes after Compact, was %d: the free pages did not go back", after, before)
	}
}

func TestANewStoreUsesIncrementalVacuum(t *testing.T) {
	s := openTemp(t)
	// 2 is INCREMENTAL.
	if got := pragmaInt(t, s, "auto_vacuum"); got != 2 {
		t.Errorf("auto_vacuum = %d, want 2", got)
	}
	if got := pragmaInt(t, s, "journal_size_limit"); got != 67108864 {
		t.Errorf("journal_size_limit = %d, want 67108864", got)
	}
}

// legacyStore makes a database as the pipeline made it before this change:
// tables, and auto_vacuum off.
func legacyStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(schema); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if got := pragmaInt(t, s, "auto_vacuum"); got != 0 {
		t.Fatalf("a database with tables must stay as it is on Open, auto_vacuum = %d", got)
	}
	return s, path
}

func TestFullCompactTurnsOnIncrementalVacuum(t *testing.T) {
	s, path := legacyStore(t)
	fillAndEmpty(t, s)
	s.freeBytes = func(string) (uint64, error) { return 1 << 40, nil }
	note, err := s.Compact(true)
	if err != nil || note != "" {
		t.Fatalf("Compact(true) = %q, %v", note, err)
	}
	if got := pragmaInt(t, s, "auto_vacuum"); got != 2 {
		t.Errorf("auto_vacuum = %d, want 2", got)
	}
	if size := fileSize(t, path); size > 10<<20 {
		t.Errorf("file is %d bytes after the VACUUM, the free pages stayed", size)
	}
}

func TestACompactWithoutFullLeavesAnOldDatabaseAlone(t *testing.T) {
	s, _ := legacyStore(t)
	if _, err := s.Compact(false); err != nil {
		t.Fatal(err)
	}
	if got := pragmaInt(t, s, "auto_vacuum"); got != 0 {
		t.Errorf("auto_vacuum = %d, a run without --full must not run a VACUUM", got)
	}
}

func TestFullCompactSkipsTheVacuumWhenTheDiskIsTooFull(t *testing.T) {
	s, _ := legacyStore(t)
	fillAndEmpty(t, s)
	s.freeBytes = func(string) (uint64, error) { return 1 << 20, nil }
	note, err := s.Compact(true)
	if err != nil {
		t.Fatalf("a full disk is a note, not an error: %v", err)
	}
	if !strings.Contains(note, "skipped") {
		t.Errorf("note = %q, want a note that the compaction was skipped", note)
	}
	if got := pragmaInt(t, s, "auto_vacuum"); got != 0 {
		t.Errorf("auto_vacuum = %d, the VACUUM must not have run", got)
	}
}
