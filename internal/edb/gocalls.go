package edb

// This file holds the stored results of the Go call check (engine design
// 5.3). Like the inputs and matches, they are a cache: a row is used only
// while its fingerprint is unchanged.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// GoCalls is the result of one Go call check of a module. Fingerprint covers
// what the check read. Called maps a key that the engine makes (a record and
// a module) to whether the module calls the record's vulnerable function; a
// key with no entry has no call data. Failed is true when the check could
// not finish, Timeout when it ran out of time, and MemoryLimit when the
// child passed its memory limit, and ModulesMissing when the modules are not
// downloaded; then Called is empty.
// CheckedAt is when the check ran: the engine runs a failed check, or one
// that found a function not called, again after some time.
type GoCalls struct {
	Fingerprint string
	Called      map[string]bool
	Failed      bool
	Timeout     bool
	MemoryLimit bool
	// ModulesMissing says the check failed because a dependency is not in
	// the module cache.
	ModulesMissing bool
	CheckedAt      time.Time
}

// storedGoCalls is the JSON of one gocalls row.
type storedGoCalls struct {
	Called      map[string]bool `json:"called"`
	Failed      bool            `json:"failed"`
	Timeout     bool            `json:"timeout"`
	MemoryLimit bool            `json:"memory_limit"`
	// ModulesMissing was added later; a row without it reads as false.
	ModulesMissing bool      `json:"modules_missing"`
	CheckedAt      time.Time `json:"checked_at"`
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
	return GoCalls{Fingerprint: fp, Called: s.Called, Failed: s.Failed, Timeout: s.Timeout, MemoryLimit: s.MemoryLimit, ModulesMissing: s.ModulesMissing, CheckedAt: s.CheckedAt}, true, nil
}

// SaveGoCalls stores the result for the module whose go.mod is at module,
// replacing the stored one.
func (d *DB) SaveGoCalls(module string, r GoCalls) error {
	body, err := json.Marshal(storedGoCalls{Called: r.Called, Failed: r.Failed, Timeout: r.Timeout, MemoryLimit: r.MemoryLimit, ModulesMissing: r.ModulesMissing, CheckedAt: r.CheckedAt})
	if err != nil {
		return err
	}
	_, err = d.db.Exec(`INSERT OR REPLACE INTO gocalls (module, fingerprint, json) VALUES (?, ?, ?)`, module, r.Fingerprint, string(body))
	return err
}
