package edb

// This file holds the work of the last scans that the next scan reuses (main
// design 11.1): the inputs the scanners read, and the matches of each
// component. Both are caches. A row is used only while what it was made from
// is unchanged, so a row that is kept too long costs nothing but space, and a
// row that is deleted too soon costs only the work of making it again.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/deiu/flare/internal/inventory"
)

// storedInput is the JSON of one inputs row. The path, kind and fingerprint
// are columns, so they are not repeated here.
type storedInput struct {
	Components []inventory.Component  `json:"components"`
	NotChecked []inventory.NotChecked `json:"not_checked"`
}

// Input returns the input that the last scan stored for kind and path,
// whatever its fingerprint. The bool is false when none is stored, or when
// the stored row cannot be decoded.
func (d *DB) Input(kind, path string) (inventory.Input, bool, error) {
	var fp, body string
	err := d.rd.QueryRow(`SELECT fingerprint, json FROM inputs WHERE kind = ? AND path = ?`, kind, path).Scan(&fp, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return inventory.Input{}, false, nil
	}
	if err != nil {
		return inventory.Input{}, false, err
	}
	var s storedInput
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		// A row that cannot be decoded is a miss: the scanner reads the
		// input again and the next save overwrites the row. The row is only
		// saved work, so it must never fail a scan.
		return inventory.Input{}, false, nil
	}
	return inventory.Input{Path: path, Kind: kind, Fingerprint: fp, Components: s.Components, NotChecked: s.NotChecked}, true, nil
}

// SaveInputs stores the inputs of one scan in one transaction, replacing the
// stored row of the same kind and path.
//
// A stored input that ins does not hold is deleted only when covered says the
// scan covered its kind and path, the rule of SaveFindings: an input of an
// area that failed or did not run must survive, because the next scan of that
// area still needs it. A nil covered deletes nothing.
func (d *DB) SaveInputs(ins []inventory.Input, covered func(kind, path string) bool) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if covered != nil {
		type key struct{ kind, path string }
		keep := make(map[key]bool, len(ins))
		for _, in := range ins {
			keep[key{in.Kind, in.Path}] = true
		}
		rows, err := tx.Query(`SELECT kind, path FROM inputs`)
		if err != nil {
			return err
		}
		var gone []key
		for rows.Next() {
			var k key
			if err := rows.Scan(&k.kind, &k.path); err != nil {
				rows.Close()
				return err
			}
			if !keep[k] && covered(k.kind, k.path) {
				gone = append(gone, k)
			}
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		for _, k := range gone {
			if _, err := tx.Exec(`DELETE FROM inputs WHERE kind = ? AND path = ?`, k.kind, k.path); err != nil {
				return err
			}
		}
	}
	for _, in := range ins {
		body, err := json.Marshal(storedInput{Components: in.Components, NotChecked: in.NotChecked})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO inputs (kind, path, fingerprint, json) VALUES (?, ?, ?, ?)`,
			in.Kind, in.Path, in.Fingerprint, string(body)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// InputEcosystems returns the ecosystems of the components of every stored
// input, sorted, with no empty one. The shard prune needs them (ruling
// R294): a stored input that a scan did not cover (a lock file in a folder
// that the scan could not read) stays for a later scan, and so must the
// shards that its components need. SQLite reads the JSON, so that no
// component is decoded in Go on every scan. A row that is not valid JSON is
// read as no components, as Input reads it as a miss: the row is only saved
// work, so it must never fail a scan.
func (d *DB) InputEcosystems() ([]string, error) {
	rows, err := d.rd.Query(`SELECT DISTINCT json_extract(c.value, '$.ecosystem') AS eco
		FROM inputs, json_each(CASE WHEN json_valid(inputs.json) THEN inputs.json ELSE '{}' END, '$.components') AS c
		WHERE eco IS NOT NULL AND eco != '' ORDER BY eco`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var eco string
		if err := rows.Scan(&eco); err != nil {
			return nil, err
		}
		out = append(out, eco)
	}
	return out, rows.Err()
}

// StoredMatches is one row of the matches table: the matches of one
// component. Component is the identity of the component as the engine
// matched it, so a component that changed in any way has no row. Ecosystem
// and Name are its package, which ApplyShard uses to delete the row when a
// record of that package changes. Area and Path say which scan area found
// the component and where. JSON is the matches as the engine wrote them; the
// edb package never reads it, because the match package depends on edb.
type StoredMatches struct {
	Component string
	Area      string
	Path      string
	Ecosystem string
	Name      string
	JSON      []byte
}

// Matches returns the stored matches of a component identity. The bool is
// false when there is no row: the component is new or changed, or a record
// of its package changed since the row was stored.
func (d *DB) Matches(component string) ([]byte, bool, error) {
	var body string
	err := d.rd.QueryRow(`SELECT json FROM matches WHERE component = ?`, component).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return []byte(body), true, nil
}

// SaveMatches stores the matches of the components matched in one scan, in
// one transaction. A stored row whose component is not in current, the
// identities of every component of the scan, is deleted only when covered
// says the scan covered its area and path, the rule of SaveFindings. A nil
// covered deletes nothing.
func (d *DB) SaveMatches(fresh []StoredMatches, current map[string]bool, covered func(area, path string) bool) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if covered != nil {
		rows, err := tx.Query(`SELECT component, area, path FROM matches`)
		if err != nil {
			return err
		}
		var gone []string
		for rows.Next() {
			var comp, area, path string
			if err := rows.Scan(&comp, &area, &path); err != nil {
				rows.Close()
				return err
			}
			if !current[comp] && covered(area, path) {
				gone = append(gone, comp)
			}
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		for _, comp := range gone {
			if _, err := tx.Exec(`DELETE FROM matches WHERE component = ?`, comp); err != nil {
				return err
			}
		}
	}
	for _, m := range fresh {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO matches (component, area, path, ecosystem, name_norm, json) VALUES (?, ?, ?, ?, ?, ?)`,
			m.Component, m.Area, m.Path, m.Ecosystem, NormalizeName(m.Ecosystem, m.Name), string(m.JSON)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dropMatches deletes the stored matches of every package that ch lists, in
// the transaction that changed their records. Doing it here, and not in the
// scan that reads Changes, keeps the matches true whatever applied the shard:
// a scan, or `flare-engine sync` on its own, whose Changes no scan sees.
//
// A snapshot lists every package of its shard, often many thousands, so it
// deletes the matches of its whole ecosystems in one statement each. That
// may drop rows that did not change; they are matched again once.
func dropMatches(tx *sql.Tx, ch Changes) error {
	if ch.All {
		ecos := map[string]bool{}
		for k := range ch.Packages {
			ecos[k.Ecosystem] = true
		}
		for eco := range ecos {
			if _, err := tx.Exec(`DELETE FROM matches WHERE ecosystem = ?`, eco); err != nil {
				return err
			}
		}
		return nil
	}
	for k := range ch.Packages {
		if _, err := tx.Exec(`DELETE FROM matches WHERE ecosystem = ? AND name_norm = ?`, k.Ecosystem, k.Name); err != nil {
			return err
		}
	}
	return nil
}

// UseCacheVersion makes the caches belong to cache version v. When the
// stored version is another one, or none, it deletes the stored inputs,
// matches and Go call results, because a build with other rules would make
// other rows from the same input. Feed data and findings stay: they do not
// depend on the rules of the build.
func (d *DB) UseCacheVersion(v int) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var stored string
	err = tx.QueryRow(`SELECT value FROM cache_meta WHERE key = 'version'`).Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	want := strconv.Itoa(v)
	if err == nil && stored == want {
		return nil
	}
	for _, table := range []string{"inputs", "matches", "gocalls"} {
		if _, err := tx.Exec(`DELETE FROM ` + table); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO cache_meta (key, value) VALUES ('version', ?)`, want); err != nil {
		return err
	}
	return tx.Commit()
}
