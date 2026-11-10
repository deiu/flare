package edb

import (
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// The feed_meta keys that hold the stored manifest, the accepted key, the
// stored move and the feed times. They are rows of feed_meta, so ResetFeed
// clears all of them with the rest of the feed state and one command undoes
// everything that a feed did (feed hosting design, 5.2 and 5.4).
const (
	metaManifestEnv     = "manifest_env"
	metaManifestETag    = "manifest_etag"
	metaManifestModTime = "manifest_last_modified"
	metaManifestURL     = "manifest_url"
	metaAcceptedKey     = "accepted_key"
	metaAcceptedFrom    = "accepted_key_announcer"
	metaFeedChecked     = "feed_checked"
	metaFeedExpires     = "feed_expires"
	metaFeedFilters     = "feed_filters"
	metaFeedURL         = "feed_url"
	metaMovedFrom       = "moved_from"
)

// maxMovedFrom is how many left addresses the engine remembers to find a loop.
const maxMovedFrom = 10

// ErrBadFeedState marks a stored feed value that cannot be read back (a
// corrupt row), so a caller can tell it from an I/O error.
var ErrBadFeedState = errors.New("edb: bad stored feed state")

// Validators are the HTTP validators that a feed host sent with the manifest.
// They belong to the URL that the stored manifest came from.
type Validators struct{ ETag, LastModified string }

// querier is what a database and a transaction share for reads of one row.
type querier interface {
	QueryRow(query string, args ...any) *sql.Row
}

// execer is what a database and a transaction share for writes.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// getMeta reads one feed_meta value; the bool is false when the row is absent.
func getMeta(q querier, key string) (string, bool, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM feed_meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func putMeta(e execer, key, value string) error {
	_, err := e.Exec(`INSERT INTO feed_meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func delMeta(e execer, key string) error {
	_, err := e.Exec(`DELETE FROM feed_meta WHERE key = ?`, key)
	return err
}

// StoredManifest returns the verified manifest envelope of the last sync with
// its validators and the URL they belong to. The bool is false when none is
// stored.
func (d *DB) StoredManifest() (env []byte, v Validators, url string, ok bool, err error) {
	// One statement, so the validators always belong to the envelope read.
	rows, err := d.rd.Query(`SELECT key, value FROM feed_meta WHERE key IN (?, ?, ?, ?)`,
		metaManifestEnv, metaManifestETag, metaManifestModTime, metaManifestURL)
	if err != nil {
		return nil, Validators{}, "", false, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, val string
		if err := rows.Scan(&k, &val); err != nil {
			return nil, Validators{}, "", false, err
		}
		// The companion rows may be absent: a host may send no validator.
		switch k {
		case metaManifestEnv:
			env, ok = []byte(val), true
		case metaManifestETag:
			v.ETag = val
		case metaManifestModTime:
			v.LastModified = val
		case metaManifestURL:
			url = val
		}
	}
	if err := rows.Err(); err != nil {
		return nil, Validators{}, "", false, err
	}
	if !ok {
		return nil, Validators{}, "", false, nil
	}
	return env, v, url, true, nil
}

// ManifestURL returns the URL that the stored manifest came from, without
// loading the envelope. The bool is false when none is stored.
func (d *DB) ManifestURL() (string, bool, error) { return getMeta(d.rd, metaManifestURL) }

// SetStoredManifest replaces the stored envelope, its validators and its URL
// in one transaction, so validators never belong to another envelope. An empty
// validator removes its row.
func (d *DB) SetStoredManifest(env []byte, v Validators, url string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := putMeta(tx, metaManifestEnv, string(env)); err != nil {
		return err
	}
	if err := putMeta(tx, metaManifestURL, url); err != nil {
		return err
	}
	for _, p := range []struct{ key, val string }{
		{metaManifestETag, v.ETag}, {metaManifestModTime, v.LastModified},
	} {
		if p.val == "" {
			err = delMeta(tx, p.key)
		} else {
			err = putMeta(tx, p.key, p.val)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AcceptedKey returns the key that a trusted manifest announced and the key
// that announced it. The bool is false when none is stored.
func (d *DB) AcceptedKey() (key, announcer ed25519.PublicKey, ok bool, err error) {
	k, found, err := getMeta(d.rd, metaAcceptedKey)
	if err != nil || !found {
		return nil, nil, false, err
	}
	a, found, err := getMeta(d.rd, metaAcceptedFrom)
	if err != nil {
		return nil, nil, false, err
	}
	if !found {
		return nil, nil, false, fmt.Errorf("%w: accepted key has no announcer", ErrBadFeedState)
	}
	if key, err = decodeKey(k); err != nil {
		return nil, nil, false, err
	}
	if announcer, err = decodeKey(a); err != nil {
		return nil, nil, false, err
	}
	return key, announcer, true, nil
}

func decodeKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: bad stored key", ErrBadFeedState)
	}
	return ed25519.PublicKey(b), nil
}

// SetAcceptedKey stores the announced key with its announcer in one
// transaction.
func (d *DB) SetAcceptedKey(key, announcer ed25519.PublicKey) error {
	if len(key) != ed25519.PublicKeySize || len(announcer) != ed25519.PublicKeySize {
		return fmt.Errorf("edb: a key must be %d bytes", ed25519.PublicKeySize)
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := putMeta(tx, metaAcceptedKey, base64.StdEncoding.EncodeToString(key)); err != nil {
		return err
	}
	if err := putMeta(tx, metaAcceptedFrom, base64.StdEncoding.EncodeToString(announcer)); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearAcceptedKey forgets the accepted key and its announcer.
func (d *DB) ClearAcceptedKey() error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := delMeta(tx, metaAcceptedKey); err != nil {
		return err
	}
	if err := delMeta(tx, metaAcceptedFrom); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) setTime(key string, t time.Time) error {
	return putMeta(d.db, key, t.UTC().Format(time.RFC3339Nano))
}

func (d *DB) getTime(key string) (time.Time, bool, error) {
	v, ok, err := getMeta(d.rd, key)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("%w: bad stored time for %s: %w", ErrBadFeedState, key, err)
	}
	return t, true, nil
}

// SetFeedChecked records when a sync last read a valid manifest from the host.
func (d *DB) SetFeedChecked(t time.Time) error { return d.setTime(metaFeedChecked, t) }

// FeedChecked returns the time of the last sync that read a valid manifest.
func (d *DB) FeedChecked() (time.Time, bool, error) { return d.getTime(metaFeedChecked) }

// SetFeedExpires records the signed expiry of the stored manifest. A zero time
// deletes it, because a manifest without the field has no expiry.
func (d *DB) SetFeedExpires(t time.Time) error {
	if t.IsZero() {
		return delMeta(d.db, metaFeedExpires)
	}
	return d.setTime(metaFeedExpires, t)
}

// FeedExpires returns the signed expiry of the stored manifest.
func (d *DB) FeedExpires() (time.Time, bool, error) { return d.getTime(metaFeedExpires) }

// SetFeedFilters records the signed filter set of the stored manifest
// (ruling R521). An empty set deletes it, because a manifest without the
// field names none. It is a feed_meta row, so ResetFeed clears it too.
// ResetFeed also empties the stamp of each stored thing, so a thing counts
// as done only after a scan checked it with the feed of the reset.
func (d *DB) SetFeedFilters(s string) error {
	if s == "" {
		return delMeta(d.db, metaFeedFilters)
	}
	return putMeta(d.db, metaFeedFilters, s)
}

// FeedFilters returns the filter set of the stored manifest, or "" when none
// is stored.
func (d *DB) FeedFilters() (string, error) {
	s, _, err := getMeta(d.rd, metaFeedFilters)
	return s, err
}

// MovedURL returns the feed URL that a signed move stored.
func (d *DB) MovedURL() (string, bool, error) { return getMeta(d.rd, metaFeedURL) }

// SetMovedURL stores the new feed URL and adds the address that the feed left
// to the list of left addresses, in one transaction. The list keeps the newest
// ten, newest last, so a move back to a left address is found as a loop.
func (d *DB) SetMovedURL(to, from string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var list []string
	s, ok, err := getMeta(tx, metaMovedFrom)
	if err != nil {
		return err
	}
	if ok {
		if err := json.Unmarshal([]byte(s), &list); err != nil {
			return fmt.Errorf("%w: bad stored moved_from: %w", ErrBadFeedState, err)
		}
	}
	list = append(list, from)
	if len(list) > maxMovedFrom {
		list = list[len(list)-maxMovedFrom:]
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if err := putMeta(tx, metaFeedURL, to); err != nil {
		return err
	}
	if err := putMeta(tx, metaMovedFrom, string(b)); err != nil {
		return err
	}
	return tx.Commit()
}

// MovedFrom returns the addresses that the feed left, newest last.
func (d *DB) MovedFrom() ([]string, error) {
	s, ok, err := getMeta(d.rd, metaMovedFrom)
	if err != nil || !ok {
		return nil, err
	}
	var list []string
	if err := json.Unmarshal([]byte(s), &list); err != nil {
		return nil, fmt.Errorf("%w: bad stored moved_from: %w", ErrBadFeedState, err)
	}
	return list, nil
}
