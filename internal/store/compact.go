package store

import (
	"fmt"
	"path/filepath"
	"syscall"
)

// vacuumMargin is the free disk space that a full VACUUM needs beyond twice
// the size of the database, for other writers on the disk. The check assumes
// that the temp folder of SQLite is on the same volume as the database, which
// is true on a default macOS install.
const vacuumMargin = 64 << 20

// freeDiskBytes returns the free disk space that a normal user can use in dir.
func freeDiskBytes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// Compact gives free pages back to the disk. With full (a run --full) and a
// database that is not in incremental auto_vacuum mode, it turns the mode on
// and runs one VACUUM, which is the only way to convert a database that
// already has tables. In WAL mode a VACUUM can need twice the size of the
// database in free disk space (a temp copy, then a WAL of the same size
// before the checkpoint), so when the folder has less than that plus a
// margin it skips the VACUUM and returns a note instead of an error: the
// database stays as it was, and the next full run tries again. Otherwise, when free pages are
// more than 10% of all pages, it runs an incremental vacuum. A checkpoint at
// the end lets the file shrink, because in WAL mode the freed pages leave the
// file only at a checkpoint.
func (s *Store) Compact(full bool) (note string, err error) {
	var mode int
	if err := s.db.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		return "", err
	}
	if full && mode != 2 {
		skip, err := s.lowOnDisk()
		if err != nil {
			return "", err
		}
		if skip != "" {
			return skip, nil
		}
		if _, err := s.db.Exec(`PRAGMA auto_vacuum = INCREMENTAL`); err != nil {
			return "", err
		}
		if _, err := s.db.Exec(`VACUUM`); err != nil {
			return "", fmt.Errorf("store: vacuum: %w", err)
		}
		mode = 2
	}
	if mode == 2 {
		var pages, free int64
		if err := s.db.QueryRow(`PRAGMA page_count`).Scan(&pages); err != nil {
			return "", err
		}
		if err := s.db.QueryRow(`PRAGMA freelist_count`).Scan(&free); err != nil {
			return "", err
		}
		if free*10 > pages {
			if _, err := s.db.Exec(`PRAGMA incremental_vacuum`); err != nil {
				return "", fmt.Errorf("store: incremental vacuum: %w", err)
			}
		}
	}
	// The result row says whether a reader blocked the checkpoint; that is
	// not an error, the next checkpoint finishes the work.
	if _, err := s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return "", fmt.Errorf("store: checkpoint: %w", err)
	}
	return "", nil
}

// lowOnDisk returns a note when the disk of the database cannot take a
// VACUUM, and an empty string when it can.
func (s *Store) lowOnDisk() (string, error) {
	var pages, pageSize int64
	if err := s.db.QueryRow(`PRAGMA page_count`).Scan(&pages); err != nil {
		return "", err
	}
	if err := s.db.QueryRow(`PRAGMA page_size`).Scan(&pageSize); err != nil {
		return "", err
	}
	size := uint64(pages * pageSize)
	free, err := s.freeBytes(filepath.Dir(s.path))
	if err != nil {
		return "", err
	}
	need := 2*size + vacuumMargin
	if free >= need {
		return "", nil
	}
	return fmt.Sprintf("compaction skipped: %d MB of free disk space, a VACUUM needs about %d MB; the next full run tries again",
		free>>20, need>>20), nil
}
