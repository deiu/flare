package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// Results of a run, as stored in the run history.
const (
	ResultPublished = "published" // every source went well
	ResultPartial   = "partial"   // published, but at least one source failed
	ResultRefused   = "refused"   // the shard drop check refused the publish (R68)
	ResultStopped   = "stopped"   // the context ended: a signal or --timeout
	ResultFailed    = "failed"    // any other fatal error

	// ResultNotUploaded: the feed is published in the local folder, but the
	// upload to the bucket failed (R392).
	ResultNotUploaded = "not_uploaded"
	// ResultUploadLater: the feed is published in the local folder, and the
	// run left the upload to a later "flare-pipeline upload" (--publish-only,
	// R839). Its exit code is 0, or 2 when a source failed.
	ResultUploadLater = "upload_later"
)

// RunRetention is how long a run stays in the history. An hourly job keeps
// about 2,200 rows in that time, which is small.
const RunRetention = 90 * 24 * time.Hour

// Unknown is the value of SourceRun.Requests or SourceRun.Bytes when the
// count is not known. It is stored as NULL, not as 0.
const Unknown int64 = -1

// SourceRun is one source in a recorded run.
type SourceRun struct {
	Name                    string
	Duration                time.Duration
	Puts, Deletes, Warnings int
	Error                   string // empty when the source went well
	// Requests and Bytes are the HTTP requests and the response body bytes of
	// the fetch client during the source, or Unknown.
	Requests, Bytes int64
	// LimiterWait is the time the source waited in the rate limiter, in
	// LimiterBlocked waits; RateLimitBackoff is the retry backoff after a 429
	// or 503 answer.
	LimiterWait      time.Duration
	LimiterBlocked   int64
	RateLimitBackoff time.Duration
	// RateLimitStop and Skipped: the source stopped early because of a rate
	// limit answer, and did not look up Skipped items.
	RateLimitStop bool
	Skipped       int
}

// nullable returns n, or nil (NULL) for Unknown.
func nullable(n int64) any {
	if n == Unknown {
		return nil
	}
	return n
}

// UploadRun is the upload of a run. The zero value means that no upload ran,
// which is also what a run of an older build reads as.
type UploadRun struct {
	Duration time.Duration
	Files    int   // objects put
	Bytes    int64 // bytes put
	Deleted  int   // objects deleted after the grace time
	Error    string
}

// RunRecord is one recorded pipeline run. Times keep a millisecond.
type RunRecord struct {
	Start, End time.Time
	Full       bool
	Seq        int64 // the seq the run tried; 0 when it failed before it knew
	Result     string
	Error      string // the fatal error, empty when there was none
	Publish    time.Duration
	Compact    time.Duration
	Upload     UploadRun
	Sources    []SourceRun // in run order
}

// RecordRun stores r with its sources, and deletes the runs that started more
// than RunRetention before r started, with their sources.
func (s *Store) RecordRun(r RunRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: record run: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO runs (start_ms, end_ms, full, seq, result, error, publish_ms, compact_ms,
			upload_ms, upload_files, upload_bytes, upload_deleted, upload_error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Start.UnixMilli(), r.End.UnixMilli(), r.Full, r.Seq, r.Result, r.Error,
		r.Publish.Milliseconds(), r.Compact.Milliseconds(),
		r.Upload.Duration.Milliseconds(), r.Upload.Files, r.Upload.Bytes, r.Upload.Deleted, r.Upload.Error)
	if err != nil {
		return fmt.Errorf("store: record run: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("store: record run: %w", err)
	}
	for _, sr := range r.Sources {
		if _, err := tx.Exec(`INSERT INTO run_sources (run_id, name, duration_ms, puts, deletes, warnings, error,
				requests, bytes, limiter_wait_ms, limiter_blocked, backoff_ms, rate_limit_stop, skipped)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, sr.Name, sr.Duration.Milliseconds(), sr.Puts, sr.Deletes, sr.Warnings, sr.Error,
			nullable(sr.Requests), nullable(sr.Bytes), sr.LimiterWait.Milliseconds(), sr.LimiterBlocked,
			sr.RateLimitBackoff.Milliseconds(), sr.RateLimitStop, sr.Skipped); err != nil {
			return fmt.Errorf("store: record run source: %w", err)
		}
	}
	// The source rows go with their run (ON DELETE CASCADE).
	if _, err := tx.Exec(`DELETE FROM runs WHERE start_ms < ?`, r.Start.Add(-RunRetention).UnixMilli()); err != nil {
		return fmt.Errorf("store: delete old runs: %w", err)
	}
	return tx.Commit()
}

// ListRuns returns the newest limit runs with their sources, newest first.
func (s *Store) ListRuns(limit int) ([]RunRecord, error) {
	return listRuns(s.rd, limit)
}

// ReadRuns reads the newest limit runs from the database file at path without
// changing its data: it opens the file read-only, never creates the database
// file, and never runs the schema or the migrate step, so it is safe while a
// run holds the lock. SQLite may leave empty -wal and -shm files next to an
// existing database that is in WAL mode. A missing file, or a database from an older build that has no run
// history yet, gives no runs and no error.
func ReadRuns(path string, limit int) ([]RunRecord, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('runs','run_sources')`).Scan(&n); err != nil {
		return nil, fmt.Errorf("store: read runs: %w", err)
	}
	if n < 2 {
		return nil, nil
	}
	return listRuns(db, limit)
}

func listRuns(db *sql.DB, limit int) ([]RunRecord, error) {
	// ReadRuns never migrates, so a database of an older build may lack the
	// upload columns; then the query reads constants in their place.
	var upCols int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('runs') WHERE name IN ('upload_ms', 'upload_files', 'upload_bytes', 'upload_deleted', 'upload_error')`).Scan(&upCols); err != nil {
		return nil, fmt.Errorf("store: list runs: %w", err)
	}
	upload := `0, 0, 0, 0, ''`
	if upCols == 5 {
		upload = `upload_ms, upload_files, upload_bytes, upload_deleted, upload_error`
	}
	rows, err := db.Query(`SELECT id, start_ms, end_ms, full, seq, result, error, publish_ms, compact_ms, `+upload+`
		FROM runs ORDER BY start_ms DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list runs: %w", err)
	}
	defer rows.Close()
	var out []RunRecord
	var ids []int64
	for rows.Next() {
		var (
			id, start, end, pub, comp, upMs int64
			r                               RunRecord
		)
		if err := rows.Scan(&id, &start, &end, &r.Full, &r.Seq, &r.Result, &r.Error, &pub, &comp,
			&upMs, &r.Upload.Files, &r.Upload.Bytes, &r.Upload.Deleted, &r.Upload.Error); err != nil {
			return nil, fmt.Errorf("store: list runs: %w", err)
		}
		r.Start, r.End = time.UnixMilli(start).UTC(), time.UnixMilli(end).UTC()
		r.Publish, r.Compact = time.Duration(pub)*time.Millisecond, time.Duration(comp)*time.Millisecond
		r.Upload.Duration = time.Duration(upMs) * time.Millisecond
		out = append(out, r)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list runs: %w", err)
	}
	for i, id := range ids {
		srows, err := db.Query(`SELECT name, duration_ms, puts, deletes, warnings, error,
				requests, bytes, limiter_wait_ms, limiter_blocked, backoff_ms, rate_limit_stop, skipped
			FROM run_sources WHERE run_id = ? ORDER BY id`, id)
		if err != nil {
			return nil, fmt.Errorf("store: list run sources: %w", err)
		}
		for srows.Next() {
			var (
				sr          SourceRun
				dur, lw, bo int64
				reqs, bytes sql.NullInt64
			)
			if err := srows.Scan(&sr.Name, &dur, &sr.Puts, &sr.Deletes, &sr.Warnings, &sr.Error,
				&reqs, &bytes, &lw, &sr.LimiterBlocked, &bo, &sr.RateLimitStop, &sr.Skipped); err != nil {
				srows.Close()
				return nil, fmt.Errorf("store: list run sources: %w", err)
			}
			sr.Duration = time.Duration(dur) * time.Millisecond
			sr.LimiterWait, sr.RateLimitBackoff = time.Duration(lw)*time.Millisecond, time.Duration(bo)*time.Millisecond
			sr.Requests, sr.Bytes = Unknown, Unknown
			if reqs.Valid {
				sr.Requests = reqs.Int64
			}
			if bytes.Valid {
				sr.Bytes = bytes.Int64
			}
			out[i].Sources = append(out[i].Sources, sr)
		}
		err = srows.Err()
		srows.Close()
		if err != nil {
			return nil, fmt.Errorf("store: list run sources: %w", err)
		}
	}
	return out, nil
}
