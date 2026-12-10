package edb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Settings are what the engine keeps for the person before the app exists
// (engine design 12.3). The zero value is the default: agent access is off
// and no code folder is selected.
type Settings struct {
	// AgentAccess lets the user's local agent read the findings over MCP. It
	// is off until a person turns it on in a terminal (engine design 12.2).
	AgentAccess      bool
	AgentAccessSince time.Time
	// Folders are the code folders that a scan reads when it is given none,
	// so a scan that the agent starts reads the same folders as the owner's.
	Folders []string
	// ScanWorktrees makes the code scan read the linked Git worktrees below
	// a chosen folder. It is off by default: a flaw on a branch reaches the
	// main tree only through a merge, and Flare sees it then (ruling R659).
	ScanWorktrees bool
	// ExcludedFolders are folders inside the code folders that no scan
	// reads (ruling R843): absolute paths, in the order that the person
	// added them.
	ExcludedFolders []string
}

// Setting keys in the settings table.
const (
	settingAgentAccess      = "agent_access"
	settingAgentAccessSince = "agent_access_since"
	settingFolders          = "folders"
	settingScanWorktrees    = "scan_worktrees"
	settingExcludedFolders  = "excluded_folders"
)

// Settings returns the stored settings. A key with no row keeps its default,
// so a new database has agent access off.
func (d *DB) Settings() (Settings, error) {
	rows, err := d.rd.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return Settings{}, err
	}
	defer rows.Close()
	var s Settings
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return Settings{}, err
		}
		switch k {
		case settingAgentAccess:
			// Only the exact stored word turns access on: a damaged value
			// must leave the findings on the Mac.
			s.AgentAccess = v == "on"
		case settingAgentAccessSince:
			if v == "" {
				continue
			}
			if s.AgentAccessSince, err = time.Parse(time.RFC3339Nano, v); err != nil {
				return Settings{}, fmt.Errorf("edb: setting %s has a bad date %q: %w", k, v, err)
			}
		case settingScanWorktrees:
			// Only the exact stored word turns it on, as for agent access:
			// a damaged value leaves the default, which is off.
			s.ScanWorktrees = v == "on"
		case settingFolders:
			if err := json.Unmarshal([]byte(v), &s.Folders); err != nil {
				return Settings{}, fmt.Errorf("edb: setting %s cannot be read: %w", k, err)
			}
		case settingExcludedFolders:
			// A list that cannot be read is an error, as for the folders: a
			// scan that read it as empty would read every excluded folder.
			if err := json.Unmarshal([]byte(v), &s.ExcludedFolders); err != nil {
				return Settings{}, fmt.Errorf("edb: setting %s cannot be read: %w", k, err)
			}
		}
	}
	return s, rows.Err()
}

// SaveSettings stores all the settings in one transaction, so a reader never
// sees access on with the date of an older change.
func (d *DB) SaveSettings(s Settings) error {
	access, since := "off", ""
	if s.AgentAccess {
		access = "on"
	}
	if !s.AgentAccessSince.IsZero() {
		since = s.AgentAccessSince.UTC().Format(time.RFC3339Nano)
	}
	folders := s.Folders
	if folders == nil {
		folders = []string{}
	}
	body, err := json.Marshal(folders)
	if err != nil {
		return err
	}
	worktrees := "off"
	if s.ScanWorktrees {
		worktrees = "on"
	}
	excluded := s.ExcludedFolders
	if excluded == nil {
		excluded = []string{}
	}
	excludedBody, err := json.Marshal(excluded)
	if err != nil {
		return err
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{settingAgentAccess: access, settingAgentAccessSince: since, settingFolders: string(body), settingScanWorktrees: worktrees, settingExcludedFolders: string(excludedBody)} {
		if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AlertState is what the alert rules remember between scans (ruling R69). It
// lives in the settings table under its own keys, which Settings ignores and
// SaveSettings never touches. A zero time means that the event has not
// happened yet.
type AlertState struct {
	// LastSummary is when the last summary was recorded as sent.
	LastSummary time.Time
	// LastComplete is the end of the last complete scan.
	LastComplete time.Time
	// BlindSince is when Flare first saw that it had no new feed or no
	// complete scan; a later scan confirms it.
	BlindSince time.Time
	// BlindAlerted is true once the "Flare cannot see" alert was sent for
	// the current blind period.
	BlindAlerted bool
	// FirstScan is the end of the first scan that recorded its
	// notifications. The first scan never alerts, so while it is zero the
	// next scan is the first one.
	FirstScan time.Time
}

const (
	alertLastSummary  = "last_summary"
	alertLastComplete = "last_complete_scan"
	alertBlindSince   = "blind_since"
	alertBlindAlerted = "blind_alerted"
	alertFirstScan    = "first_scan"
)

// AlertState returns the stored alert state; a new database gives the zero
// value.
func (d *DB) AlertState() (AlertState, error) {
	rows, err := d.rd.Query(`SELECT key, value FROM settings WHERE key IN (?, ?, ?, ?, ?)`,
		alertLastSummary, alertLastComplete, alertBlindSince, alertBlindAlerted, alertFirstScan)
	if err != nil {
		return AlertState{}, err
	}
	defer rows.Close()
	var s AlertState
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return AlertState{}, err
		}
		if k == alertBlindAlerted {
			s.BlindAlerted = v == "true"
			continue
		}
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return AlertState{}, fmt.Errorf("edb: setting %s has a bad date %q: %w", k, v, err)
		}
		switch k {
		case alertLastSummary:
			s.LastSummary = t
		case alertLastComplete:
			s.LastComplete = t
		case alertBlindSince:
			s.BlindSince = t
		case alertFirstScan:
			s.FirstScan = t
		}
	}
	return s, rows.Err()
}

// SaveAlertState stores the whole alert state in one transaction.
func (d *DB) SaveAlertState(s AlertState) error {
	enc := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339Nano)
	}
	alerted := "false"
	if s.BlindAlerted {
		alerted = "true"
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{
		alertLastSummary: enc(s.LastSummary), alertLastComplete: enc(s.LastComplete),
		alertBlindSince: enc(s.BlindSince), alertBlindAlerted: alerted,
		alertFirstScan: enc(s.FirstScan),
	} {
		if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveOutput stores the output of a scan as JSON in place of the last one.
// The body stays raw here for the reason that StoredFinding.JSON does: the
// finding package depends on edb, so edb cannot name finding.Output.
func (d *DB) SaveOutput(body []byte, generated time.Time) error {
	_, err := d.db.Exec(`INSERT INTO last_output (id, generated, json) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET generated = excluded.generated, json = excluded.json`,
		generated.UTC().Format(time.RFC3339Nano), string(body))
	return err
}

// LastOutput returns the JSON output of the last scan. The bool is false when
// no scan has finished yet.
func (d *DB) LastOutput() ([]byte, bool, error) {
	var body string
	err := d.rd.QueryRow(`SELECT json FROM last_output WHERE id = 1`).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return []byte(body), true, nil
}
