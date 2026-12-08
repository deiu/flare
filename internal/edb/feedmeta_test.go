package edb

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func testKey(b byte) ed25519.PublicKey { return bytes.Repeat([]byte{b}, ed25519.PublicKeySize) }

func TestResetFeedClearsTheMoveTheKeyAndTheValidators(t *testing.T) {
	d := openTemp(t)
	at := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	if err := d.SetStoredManifest([]byte(`{"env":1}`), Validators{ETag: `"a"`, LastModified: "Sat, 07 Nov 2026 10:00:00 GMT"}, "https://a.example/feed"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetAcceptedKey(testKey(1), testKey(2)); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFeedChecked(at); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFeedExpires(at.Add(48 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := d.SetMovedURL("https://b.example/feed", "https://a.example/feed"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFeedFilters("1"); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveThings([]ThingRow{{ID: "t", Place: "mac", Paths: map[string][]string{}, Body: []byte(`{}`), SeenAt: at, Filters: "1"}}, nil, nil, "1", nil); err != nil {
		t.Fatal(err)
	}

	// Each value reads back before the reset, so an empty read after it
	// means the reset removed it and not that the write never worked.
	if _, _, _, ok, err := d.StoredManifest(); err != nil || !ok {
		t.Fatalf("StoredManifest before reset: ok=%v err=%v", ok, err)
	}
	if _, _, ok, err := d.AcceptedKey(); err != nil || !ok {
		t.Fatalf("AcceptedKey before reset: ok=%v err=%v", ok, err)
	}
	if u, ok, err := d.ManifestURL(); err != nil || !ok || u != "https://a.example/feed" {
		t.Fatalf("ManifestURL before reset: %q %v %v", u, ok, err)
	}
	if u, ok, err := d.MovedURL(); err != nil || !ok || u != "https://b.example/feed" {
		t.Fatalf("MovedURL before reset: %q %v %v", u, ok, err)
	}
	if f, err := d.FeedFilters(); err != nil || f != "1" {
		t.Fatalf("FeedFilters before reset: %q %v", f, err)
	}
	if rows, _, err := d.Things(); err != nil || rows["t"].Filters != "1" {
		t.Fatalf("thing stamp before reset: %+v %v", rows["t"], err)
	}

	if err := d.ResetFeed(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok, err := d.StoredManifest(); ok || err != nil {
		t.Errorf("the stored manifest after a reset: ok=%v err=%v", ok, err)
	}
	if _, ok, err := d.ManifestURL(); ok || err != nil {
		t.Errorf("the manifest URL after a reset: ok=%v err=%v", ok, err)
	}
	if _, _, ok, err := d.AcceptedKey(); ok || err != nil {
		t.Errorf("the accepted key after a reset: ok=%v err=%v", ok, err)
	}
	if _, ok, err := d.FeedChecked(); ok || err != nil {
		t.Errorf("feed_checked after a reset: ok=%v err=%v", ok, err)
	}
	if _, ok, err := d.FeedExpires(); ok || err != nil {
		t.Errorf("feed_expires after a reset: ok=%v err=%v", ok, err)
	}
	if _, ok, err := d.MovedURL(); ok || err != nil {
		t.Errorf("the stored move after a reset: ok=%v err=%v", ok, err)
	}
	if from, err := d.MovedFrom(); len(from) != 0 || err != nil {
		t.Errorf("moved_from after a reset: %v, %v", from, err)
	}
	// A reset is a change of the filter set for each stored thing (ruling
	// R521): the things lose their stamp, so even the same stamped feed
	// synced again differs from it until a scan checks the thing.
	if f, err := d.FeedFilters(); f != "" || err != nil {
		t.Errorf("feed_filters after a reset: %q, %v", f, err)
	}
	if rows, _, err := d.Things(); err != nil || len(rows) != 1 || rows["t"].Filters != "" {
		t.Errorf("things after a reset = %+v, %v; want the row kept with no stamp", rows, err)
	}
}

func TestMovedFromKeepsTheNewestTen(t *testing.T) {
	d := openTemp(t)
	for i := 0; i < 12; i++ {
		if err := d.SetMovedURL(fmt.Sprintf("https://h%d.example", i+1), fmt.Sprintf("https://h%d.example", i)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := d.MovedFrom()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for i := 2; i < 12; i++ {
		want = append(want, fmt.Sprintf("https://h%d.example", i))
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MovedFrom = %v, want the newest ten, newest last: %v", got, want)
	}
	if u, ok, _ := d.MovedURL(); !ok || u != "https://h12.example" {
		t.Errorf("MovedURL = %q, %v", u, ok)
	}
}

func TestAZeroExpiresDeletesTheStoredExpires(t *testing.T) {
	d := openTemp(t)
	at := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	if err := d.SetFeedExpires(at); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := d.FeedExpires(); err != nil || !ok || !got.Equal(at) {
		t.Fatalf("FeedExpires = %v, %v, %v", got, ok, err)
	}
	if err := d.SetFeedExpires(time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := d.FeedExpires(); ok {
		t.Error("a zero time left the stored expires in place")
	}
}

func TestANewStoredManifestDropsValidatorsThatTheHostNoLongerSends(t *testing.T) {
	d := openTemp(t)
	if err := d.SetStoredManifest([]byte("one"), Validators{ETag: `"a"`, LastModified: "x"}, "https://a.example"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetStoredManifest([]byte("two"), Validators{}, "https://b.example"); err != nil {
		t.Fatal(err)
	}
	env, v, url, ok, err := d.StoredManifest()
	if err != nil || !ok {
		t.Fatalf("StoredManifest: ok=%v err=%v", ok, err)
	}
	if string(env) != "two" || url != "https://b.example" || v != (Validators{}) {
		t.Errorf("StoredManifest = %q, %+v, %q; validators of the old host must not stay", env, v, url)
	}
}

func TestACorruptStoredValueIsABadFeedStateNotAnIOError(t *testing.T) {
	cases := []struct {
		name string
		rows map[string]string
		read func(d *DB) error
	}{
		{"a key without its announcer", map[string]string{metaAcceptedKey: "AAAA"},
			func(d *DB) error { _, _, _, err := d.AcceptedKey(); return err }},
		{"a key of the wrong length", map[string]string{metaAcceptedKey: "AAAA", metaAcceptedFrom: "AAAA"},
			func(d *DB) error { _, _, _, err := d.AcceptedKey(); return err }},
		{"a time that does not parse", map[string]string{metaFeedChecked: "yesterday"},
			func(d *DB) error { _, _, err := d.FeedChecked(); return err }},
		{"a moved_from list that is not JSON", map[string]string{metaMovedFrom: "not json"},
			func(d *DB) error { _, err := d.MovedFrom(); return err }},
		{"a moved_from list that is not JSON when a move is stored", map[string]string{metaMovedFrom: "not json"},
			func(d *DB) error { return d.SetMovedURL("https://b.example", "https://a.example") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := openTemp(t)
			for k, v := range c.rows {
				if err := putMeta(d.db, k, v); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.read(d); !errors.Is(err, ErrBadFeedState) {
				t.Errorf("error = %v, want ErrBadFeedState", err)
			}
		})
	}
}

func TestClearAcceptedKeyForgetsTheKeyAndItsAnnouncer(t *testing.T) {
	d := openTemp(t)
	if err := d.SetAcceptedKey(testKey(1), testKey(2)); err != nil {
		t.Fatal(err)
	}
	if err := d.ClearAcceptedKey(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := d.AcceptedKey(); ok || err != nil {
		t.Errorf("after ClearAcceptedKey: ok=%v err=%v", ok, err)
	}
}
