package edb

// This file holds the stored results of the Go call check (engine design
// 5.3). Like the inputs and matches, they are a cache: a row is used only
// while its fingerprint is unchanged.

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// GoCalls is the result of one Go call check of a module. Fingerprint covers
// what the check read. Called maps a record ID to whether the module calls
// the record's vulnerable function; a record with no entry has no call data.
// Failed is true when the check could not finish: then Called is empty, and
// the module keeps no call data until the fingerprint changes.
type GoCalls struct {
	Fingerprint string
	Called      map[string]bool
	Failed      bool
}

// storedGoCalls is the JSON of one gocalls row.
type storedGoCalls struct {
	Called map[string]bool `json:"called"`
	Failed bool            `json:"failed"`
}

// GoCalls returns the stored result for the module whose go.mod is at
// module. The bool is false when none is stored, or when the stored row
// cannot be decoded: the row is only saved work, so a damaged one is a miss
// and the check runs again.
func (d *DB) GoCalls(module string) (GoCalls, bool, error) {
	var fp, body string
	err := d.rd.QueryRow(`SELECT fingerprint, json FROM gocalls WHERE module = ?`, module).Scan(&fp, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return GoCalls{}, false, nil
	}
	if err != nil {
		return GoCalls{}, false, err
	}
	var s storedGoCalls
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		return GoCalls{}, false, nil
	}
	return GoCalls{Fingerprint: fp, Called: s.Called, Failed: s.Failed}, true, nil
}

// SaveGoCalls stores the result for the module whose go.mod is at module,
// replacing the stored one.
func (d *DB) SaveGoCalls(module string, r GoCalls) error {
	body, err := json.Marshal(storedGoCalls{Called: r.Called, Failed: r.Failed})
	if err != nil {
		return err
	}
	_, err = d.db.Exec(`INSERT OR REPLACE INTO gocalls (module, fingerprint, json) VALUES (?, ?, ?)`, module, r.Fingerprint, string(body))
	return err
}
