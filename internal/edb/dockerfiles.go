package edb

import (
	"encoding/json"
	"time"
)

// DockerFileKindFolder is the Kind of the row that an older build wrote to
// say that a scan read a chosen folder in full (R573). A scan no longer
// writes it, because only the walk of the scan itself proves a folder
// complete (this narrows R573 and R574); the engine skips such a row, and
// the next scan that reads its folder in full deletes it as gone. The other
// kinds are those of the file use (dockerfile and compose).
const DockerFileKindFolder = "folder"

// DockerFileRow is one row of docker_files (R557): the use of images that
// one Dockerfile or Compose file gave, as JSON, or the folder row of an
// older build (JSON {}), with the time of the scan that read it.
type DockerFileRow struct {
	Path, Kind string
	JSON       json.RawMessage
	ReadAt     time.Time
}

// DockerFiles returns every stored row, by path.
func (d *DB) DockerFiles() ([]DockerFileRow, error) {
	rows, err := d.rd.Query(`SELECT path, kind, json, read_at FROM docker_files ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DockerFileRow
	for rows.Next() {
		var r DockerFileRow
		var body, at string
		if err := rows.Scan(&r.Path, &r.Kind, &body, &at); err != nil {
			return nil, err
		}
		r.JSON = json.RawMessage(body)
		// A time that does not parse stays zero: no reader decides by it.
		r.ReadAt, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveDockerFiles stores the rows of one scan in one transaction. read says
// whether a path lies in a folder that the scan read in full: a stored row
// there that rows lacks is a file that is gone, so it goes. A stored row in a
// folder that the scan did not read in full stays, because the scan may have
// missed the file (R573). A row under no chosen folder goes, because the
// person removed its folder (R574). Then rows replace the stored rows of
// their paths; a row under no chosen folder is not stored, so a scan of
// other folders cannot add rows that the owner's scans would never judge.
func (d *DB) SaveDockerFiles(rows []DockerFileRow, read func(path string) bool, chosen []string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	keep := make(map[string]bool, len(rows))
	for _, r := range rows {
		keep[r.Path] = true
	}
	stored, err := tx.Query(`SELECT path FROM docker_files`)
	if err != nil {
		return err
	}
	var gone []string
	for stored.Next() {
		var p string
		if err := stored.Scan(&p); err != nil {
			stored.Close()
			return err
		}
		if (read(p) && !keep[p]) || !underAny(p, chosen) {
			gone = append(gone, p)
		}
	}
	if err := closeRows(stored); err != nil {
		return err
	}
	for _, p := range gone {
		if _, err := tx.Exec(`DELETE FROM docker_files WHERE path = ?`, p); err != nil {
			return err
		}
	}
	for _, r := range rows {
		if !underAny(r.Path, chosen) {
			continue
		}
		body := string(r.JSON)
		if body == "" {
			body = "{}"
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO docker_files (path, kind, json, read_at) VALUES (?, ?, ?, ?)`,
			r.Path, r.Kind, body, r.ReadAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
