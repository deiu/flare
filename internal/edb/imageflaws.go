package edb

import (
	"time"
)

// ImageFlawRow is the first time that a saving scan showed the flaw Flaw on
// an image whose tag is Ref (R688): the clock of the pull advice (R687).
type ImageFlawRow struct {
	Ref, Flaw  string
	FirstShown time.Time
}

type imageFlaw struct{ ref, flaw string }

// ImageFlawsShown returns every stored first sight, ordered by tag and flaw.
// A row whose time cannot be read is left out: with no first sight the pull
// advice does not apply, which is the side of doubt
// (docs/conventions/doubt-means-not-sure.md), and the next saving scan
// writes the row again.
func (d *DB) ImageFlawsShown() ([]ImageFlawRow, error) {
	rows, err := d.rd.Query(`SELECT ref, flaw, first_shown FROM image_flaws_shown ORDER BY ref, flaw`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImageFlawRow
	for rows.Next() {
		var r ImageFlawRow
		var at string
		if err := rows.Scan(&r.Ref, &r.Flaw, &at); err != nil {
			return nil, err
		}
		if r.FirstShown, err = time.Parse(time.RFC3339Nano, at); err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveImageFlawsShown stores the first sights in one transaction. Each row
// keeps the earlier of its stored and its given time, because the clock is
// the first sight and a later scan only sees the flaw again. With
// dropOthers, every stored row that rows does not name is deleted: only a
// scan that covered the images may say that a flaw is no longer on a tag.
//
// The times are compared as times and not as text: RFC 3339 text with
// nanoseconds drops trailing zeros, so it does not sort by time. A stored
// time that cannot be read loses to the given one.
func (d *DB) SaveImageFlawsShown(rows []ImageFlawRow, dropOthers bool) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stored := map[imageFlaw]time.Time{}
	q, err := tx.Query(`SELECT ref, flaw, first_shown FROM image_flaws_shown`)
	if err != nil {
		return err
	}
	for q.Next() {
		var k imageFlaw
		var at string
		if err := q.Scan(&k.ref, &k.flaw, &at); err != nil {
			q.Close()
			return err
		}
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
			stored[k] = t
		}
	}
	if err := q.Close(); err != nil {
		return err
	}
	if err := q.Err(); err != nil {
		return err
	}

	// One row for each tag and flaw, at the earliest of the given times and
	// the stored one.
	given := map[imageFlaw]time.Time{}
	for _, r := range rows {
		k := imageFlaw{r.Ref, r.Flaw}
		if t, ok := given[k]; !ok || r.FirstShown.Before(t) {
			given[k] = r.FirstShown
		}
	}
	for k, t := range given {
		if s, ok := stored[k]; ok && s.Before(t) {
			given[k] = s
		}
	}

	if dropOthers {
		if _, err := tx.Exec(`DELETE FROM image_flaws_shown`); err != nil {
			return err
		}
	}
	for k, t := range given {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO image_flaws_shown (ref, flaw, first_shown) VALUES (?, ?, ?)`,
			k.ref, k.flaw, t.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
