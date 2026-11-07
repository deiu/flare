package store

import (
	"database/sql"
	"time"
)

// ChangelogRow is one published seq that changed at least one record. Body is
// JSON that publish writes and reads; the store does not look inside it.
type ChangelogRow struct {
	Seq       int64
	Generated time.Time
	Body      string
}

// SetChangelog stores the changelog row of seq. A repeat of a seq replaces
// the row, so a publish that is run again leaves one row.
func (s *Store) SetChangelog(seq int64, generated time.Time, body string) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO changelog (seq, generated, body) VALUES (?, ?, ?)`,
		seq, generated.UnixMilli(), body)
	return err
}

// Changelog returns the newest limit rows, newest first.
func (s *Store) Changelog(limit int) ([]ChangelogRow, error) {
	rows, err := s.db.Query(`SELECT seq, generated, body FROM changelog ORDER BY seq DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChangelogRow
	for rows.Next() {
		var r ChangelogRow
		var ms int64
		if err := rows.Scan(&r.Seq, &ms, &r.Body); err != nil {
			return nil, err
		}
		r.Generated = time.UnixMilli(ms).UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

// TrimChangelog deletes the rows beyond the newest keep rows, and the
// kev_entered rows of seqs older than the oldest row that stays. With no row
// at all it deletes nothing: a run that has no row yet still needs its
// entries.
func (s *Store) TrimChangelog(keep int) error {
	return s.tx(func(tx *sql.Tx) error {
		var oldest sql.NullInt64
		if err := tx.QueryRow(`SELECT MIN(seq) FROM (SELECT seq FROM changelog ORDER BY seq DESC LIMIT ?)`,
			keep).Scan(&oldest); err != nil {
			return err
		}
		if !oldest.Valid {
			return nil
		}
		if _, err := tx.Exec(`DELETE FROM changelog WHERE seq < ?`, oldest.Int64); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM kev_entered WHERE seq < ?`, oldest.Int64)
		return err
	})
}

// AddKEVEntered records the CVEs that got a row in the kev shard in the run
// with this seq (R384).
func (s *Store) AddKEVEntered(seq int64, cves []string) error {
	if len(cves) == 0 {
		return nil
	}
	return s.tx(func(tx *sql.Tx) error {
		for _, c := range cves {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO kev_entered (seq, cve) VALUES (?, ?)`, seq, c); err != nil {
				return err
			}
		}
		return nil
	})
}

// KEVEntered returns, sorted, the CVEs that entered the kev shard in the
// runs with after < seq <= upTo.
func (s *Store) KEVEntered(after, upTo int64) ([]string, error) {
	return s.strings(`SELECT DISTINCT cve FROM kev_entered WHERE seq > ? AND seq <= ? ORDER BY cve`, after, upTo)
}

// IDs returns the IDs of the records that source holds in shard.
func (s *Store) IDs(source, shard string) (map[string]struct{}, error) {
	ids, err := s.strings(`SELECT id FROM records WHERE source=? AND shard=?`, source, shard)
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out, nil
}
