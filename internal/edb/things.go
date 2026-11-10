package edb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ThingRow is one thing of the last scan that recorded its notifications.
// Paths maps an area to the paths the thing covers; Body is the JSON of the
// thing, which stays raw here because the things package depends on edb.
type ThingRow struct {
	ID, Place string
	Paths     map[string][]string
	Body      []byte
	SeenAt    time.Time
}

// DoneRow is a thing that a scan saw done. When is the time word the thing
// had before it was done (today, this_week or later).
type DoneRow struct {
	ID     string
	Body   []byte
	When   string
	DoneAt time.Time
}

// TomorrowRow is a "Tomorrow" mark. Facts is the JSON of the thing's facts at
// the time of the mark, so that a later scan can tell whether it got worse.
type TomorrowRow struct {
	ThingID string
	Until   time.Time
	Facts   []byte
	Created time.Time
}

func thingTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseThingTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("edb: bad stored time %q: %w", s, err)
	}
	return t.UTC(), nil
}

// Things returns the stored things by ID, and the IDs of the rows whose
// paths or time cannot be read. Such a row is left out of the map instead of
// failing the read, because one damaged row must not stop every scan; the
// caller drops it (ruling R103).
func (d *DB) Things() (map[string]ThingRow, []string, error) {
	rows, err := d.rd.Query(`SELECT id, place, paths, body, seen_at FROM things`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := map[string]ThingRow{}
	var bad []string
	for rows.Next() {
		var r ThingRow
		var paths, body, seen string
		if err := rows.Scan(&r.ID, &r.Place, &paths, &body, &seen); err != nil {
			return nil, nil, err
		}
		if json.Unmarshal([]byte(paths), &r.Paths) != nil {
			bad = append(bad, r.ID)
			continue
		}
		if r.SeenAt, err = parseThingTime(seen); err != nil {
			bad = append(bad, r.ID)
			continue
		}
		r.Body = []byte(body)
		out[r.ID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	slices.Sort(bad)
	return out, bad, nil
}

// ThingsRules returns the cache version of the rules that made the stored
// things, which SaveThings writes, or 0 when none is stored: a database of a
// build before ruling R471 has none. It is kept apart from the cache version
// of UseCacheVersion, because a scan that does not record drops the caches
// but writes no things (ruling R471).
func (d *DB) ThingsRules() (int, error) {
	var stored string
	err := d.rd.QueryRow(`SELECT value FROM cache_meta WHERE key = 'things_rules'`).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// A value that cannot be read counts as none, so the caller treats the
	// stored things as made by other rules, which is the safe side.
	v, _ := strconv.Atoi(stored)
	return v, nil
}

// ThingsFilters returns the filter set of the feed that made the stored
// things, which SaveThings writes, or "" when none is stored: a database of a
// build before ruling R521, things made from a feed whose manifest names no
// filter set, or a database after ResetFeed.
func (d *DB) ThingsFilters() (string, error) {
	var stored string
	err := d.rd.QueryRow(`SELECT value FROM cache_meta WHERE key = 'things_filters'`).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return stored, err
}

// SaveThings replaces the rows of the given IDs, deletes the rows of drop, and
// adds the done rows, in one transaction, so that a thing is never both left
// stored and counted done by a half write. A done thing loses its
// "Tomorrow" mark in the same transaction (things design, section 5): a
// thing that comes back later is a new item, and an old mark left behind
// would hide it. rules is the cache version of the rules that made the
// things; it is stored in the same transaction, so that ThingsRules always
// names the rules of the rows that are stored (ruling R471). filters is the
// filter stamp of the stored things, stored the same way for ThingsFilters
// (ruling R521): the feed's filter set, or the old stamp when the scan could
// not judge every thing with the new data (engine thingsStamp).
//
// carry maps a new thing ID to the old ID whose "Tomorrow" mark it takes
// (ruling R474). The mark is copied with its end time and facts, and a new
// ID that has a mark of its own keeps it. The copy is in the same
// transaction as the drop of the old row, because once the old row is gone
// no later scan can tell where its mark belongs. The old mark stays, and
// the cleanup removes it once its thing has no row.
func (d *DB) SaveThings(put []ThingRow, drop []string, done []DoneRow, rules int, filters string, carry map[string]string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT OR REPLACE INTO cache_meta (key, value) VALUES ('things_rules', ?)`, strconv.Itoa(rules)); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO cache_meta (key, value) VALUES ('things_filters', ?)`, filters); err != nil {
		return err
	}
	for _, id := range drop {
		if _, err := tx.Exec(`DELETE FROM things WHERE id = ?`, id); err != nil {
			return err
		}
	}
	for _, r := range put {
		paths, err := json.Marshal(r.Paths)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO things (id, place, paths, body, seen_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET place = excluded.place, paths = excluded.paths,
			body = excluded.body, seen_at = excluded.seen_at`,
			r.ID, r.Place, string(paths), string(r.Body), thingTime(r.SeenAt)); err != nil {
			return err
		}
	}
	for _, r := range done {
		if _, err := tx.Exec(`INSERT INTO things_done (id, body, "when", done_at) VALUES (?, ?, ?, ?)`,
			r.ID, string(r.Body), r.When, thingTime(r.DoneAt)); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM things_tomorrow WHERE thing_id = ?`, r.ID); err != nil {
			return err
		}
	}
	for to, from := range carry {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO things_tomorrow (thing_id, until, facts, created)
			SELECT ?, until, facts, created FROM things_tomorrow WHERE thing_id = ?`, to, from); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DoneSince returns the done rows that came after t, oldest first. A row done
// at exactly t is not later and is left out. A row whose time cannot be read
// is left out too: it cannot say which day it belongs to, and one damaged
// row must not stop every scan (ruling R103).
func (d *DB) DoneSince(t time.Time) ([]DoneRow, error) {
	rows, err := d.rd.Query(`SELECT id, body, "when", done_at FROM things_done`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DoneRow
	for rows.Next() {
		var r DoneRow
		var body, at string
		if err := rows.Scan(&r.ID, &body, &r.When, &at); err != nil {
			return nil, err
		}
		if r.DoneAt, err = parseThingTime(at); err != nil {
			continue
		}
		// The compare is on parsed times: the stored text has a variable
		// number of fraction digits and does not sort as time.
		if !r.DoneAt.After(t) {
			continue
		}
		r.Body = []byte(body)
		out = append(out, r)
	}
	// The stored text does not sort as time (see above), so the order is made
	// here.
	slices.SortFunc(out, func(a, b DoneRow) int {
		if c := a.DoneAt.Compare(b.DoneAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, rows.Err()
}

// Tomorrows returns the "Tomorrow" marks by thing ID. A mark whose end time
// cannot be read comes back with the zero Until, so it counts as ended: a
// mark must not hide a thing without proof (rulings R97 and R103). A created
// time that cannot be read is the zero time; nothing decides on it.
func (d *DB) Tomorrows() (map[string]TomorrowRow, error) {
	rows, err := d.rd.Query(`SELECT thing_id, until, facts, created FROM things_tomorrow`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]TomorrowRow{}
	for rows.Next() {
		var r TomorrowRow
		var until, facts, created string
		if err := rows.Scan(&r.ThingID, &until, &facts, &created); err != nil {
			return nil, err
		}
		// The errors are dropped on purpose: a time that cannot be read
		// stays the zero time (see above).
		r.Until, _ = parseThingTime(until)
		r.Created, _ = parseThingTime(created)
		r.Facts = []byte(facts)
		out[r.ThingID] = r
	}
	return out, rows.Err()
}

// SetTomorrow stores a "Tomorrow" mark. A thing has one mark, so a second one
// replaces the first.
func (d *DB) SetTomorrow(r TomorrowRow) error {
	_, err := d.db.Exec(`INSERT INTO things_tomorrow (thing_id, until, facts, created) VALUES (?, ?, ?, ?)
		ON CONFLICT(thing_id) DO UPDATE SET until = excluded.until, facts = excluded.facts, created = excluded.created`,
		r.ThingID, thingTime(r.Until), string(r.Facts), thingTime(r.Created))
	return err
}

// DeleteTomorrow ends the "Tomorrow" mark of a thing. A thing with no mark is
// not an error: the end of a mark that is already gone is the same state.
func (d *DB) DeleteTomorrow(thingID string) error {
	_, err := d.db.Exec(`DELETE FROM things_tomorrow WHERE thing_id = ?`, thingID)
	return err
}
