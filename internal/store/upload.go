package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// UploadedFile is one object that this pipeline put into the bucket.
type UploadedFile struct {
	Path       string // the key, relative to the feed root
	SHA256     string
	Size       int64
	UploadedAt time.Time
	// UnlistedAt is when the uploaded manifest stopped naming the file; zero
	// while it names it. The delete grace time counts from here (spec 5.10).
	UnlistedAt time.Time
}

// UploadState is the last manifest, changelog and notice that went up.
type UploadState struct {
	ManifestSeq    int64
	ManifestSHA256 string
	AtomSHA256     string // empty when no changelog went up
	NoticeSHA256   string // empty when no NOTICE.md went up (R420)
	UploadedAt     time.Time
}

// msOrZero stores the zero time as 0, so that "not set" needs no NULL.
func msOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func timeOrZero(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// UploadedFiles returns every row of uploaded_files by path.
func (s *Store) UploadedFiles() (map[string]UploadedFile, error) {
	rows, err := s.rd.Query(`SELECT path, sha256, size, uploaded_at, unlisted_at FROM uploaded_files`)
	if err != nil {
		return nil, fmt.Errorf("store: uploaded files: %w", err)
	}
	defer rows.Close()
	out := map[string]UploadedFile{}
	for rows.Next() {
		var (
			f           UploadedFile
			upAt, unlAt int64
		)
		if err := rows.Scan(&f.Path, &f.SHA256, &f.Size, &upAt, &unlAt); err != nil {
			return nil, fmt.Errorf("store: uploaded files: %w", err)
		}
		f.UploadedAt, f.UnlistedAt = timeOrZero(upAt), timeOrZero(unlAt)
		out[f.Path] = f
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: uploaded files: %w", err)
	}
	return out, nil
}

// AddUploadedFile stores f, and replaces a row of the same path. The caller
// calls it only after the PUT returned 200 (R390).
func (s *Store) AddUploadedFile(f UploadedFile) error {
	_, err := s.db.Exec(`INSERT INTO uploaded_files (path, sha256, size, uploaded_at, unlisted_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(path) DO UPDATE SET sha256 = excluded.sha256, size = excluded.size,
			uploaded_at = excluded.uploaded_at, unlisted_at = excluded.unlisted_at`,
		f.Path, f.SHA256, f.Size, msOrZero(f.UploadedAt), msOrZero(f.UnlistedAt))
	if err != nil {
		return fmt.Errorf("store: add uploaded file: %w", err)
	}
	return nil
}

// SetUnlisted sets unlisted_at to at on each row that the uploaded manifest
// no longer names (listed[path] false or absent) and that has none yet, and
// clears it on each row that it names. A file keeps its first time, so the
// grace time cannot restart at each run.
func (s *Store) SetUnlisted(listed map[string]bool, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		// Mark every row that has no time yet, then clear the listed ones: the
		// two steps in one transaction leave a listed row clear and keep the
		// first time of a row that stays out.
		if _, err := tx.Exec(`UPDATE uploaded_files SET unlisted_at = ? WHERE unlisted_at = 0`, msOrZero(at)); err != nil {
			return err
		}
		for p, ok := range listed {
			if !ok {
				continue
			}
			if _, err := tx.Exec(`UPDATE uploaded_files SET unlisted_at = 0 WHERE path = ?`, p); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteUploadedFile removes the row of path, after the object left the bucket.
func (s *Store) DeleteUploadedFile(path string) error {
	if _, err := s.db.Exec(`DELETE FROM uploaded_files WHERE path = ?`, path); err != nil {
		return fmt.Errorf("store: delete uploaded file: %w", err)
	}
	return nil
}

// UploadState returns the last uploaded manifest, or false when none went up.
func (s *Store) UploadState() (UploadState, bool, error) {
	var (
		u  UploadState
		at int64
	)
	err := s.rd.QueryRow(`SELECT manifest_seq, manifest_sha256, atom_sha256, notice_sha256, uploaded_at
		FROM upload_state WHERE id = 1`).Scan(&u.ManifestSeq, &u.ManifestSHA256, &u.AtomSHA256, &u.NoticeSHA256, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return UploadState{}, false, nil
	}
	if err != nil {
		return UploadState{}, false, fmt.Errorf("store: upload state: %w", err)
	}
	u.UploadedAt = timeOrZero(at)
	return u, true, nil
}

// SetUploadState replaces the one row.
func (s *Store) SetUploadState(u UploadState) error {
	_, err := s.db.Exec(`INSERT INTO upload_state (id, manifest_seq, manifest_sha256, atom_sha256, notice_sha256, uploaded_at)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET manifest_seq = excluded.manifest_seq,
			manifest_sha256 = excluded.manifest_sha256, atom_sha256 = excluded.atom_sha256,
			notice_sha256 = excluded.notice_sha256, uploaded_at = excluded.uploaded_at`,
		u.ManifestSeq, u.ManifestSHA256, u.AtomSHA256, u.NoticeSHA256, msOrZero(u.UploadedAt))
	if err != nil {
		return fmt.Errorf("store: set upload state: %w", err)
	}
	return nil
}
