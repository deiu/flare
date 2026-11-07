package feedsync

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/testfeed"
)

// keyPair makes a signing key for a test.
func keyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

// publishAs writes a feed folder that holds the seq1 test feed, signed by
// priv with the given seq and manifest changes. The shard files do not depend
// on the key, so the test feed can be signed again by any key.
func publishAs(t *testing.T, priv ed25519.PrivateKey, seq int64, edit func(*feed.Manifest)) string {
	t.Helper()
	out := t.TempDir()
	feedAt(t, out, priv, seq, edit)
	return out
}

// feedAt is publishAs into a folder that a host may already serve.
func feedAt(t *testing.T, out string, priv ed25519.PrivateKey, seq int64, edit func(*feed.Manifest)) {
	t.Helper()
	m := testfeed.Build(t, out, filepath.Join(testfeed.Root(), "seq1"))
	m.Seq = seq
	if edit != nil {
		edit(&m)
	}
	env, err := feed.SignManifest(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "manifest.json"), env, 0o644); err != nil {
		t.Fatal(err)
	}
}

func announce(next ed25519.PublicKey) func(*feed.Manifest) {
	return func(m *feed.Manifest) { m.NextKey = base64.StdEncoding.EncodeToString(next) }
}

func trustOf(keys ...ed25519.PublicKey) Trust { return Trust{Keys: keys} }

func syncWith(t *testing.T, db *edb.DB, dir string, tr Trust) error {
	t.Helper()
	_, err := Sync(context.Background(), db, folder(t, dir), tr, []string{"npm"}, t.TempDir(), testAt)
	return err
}

func TestTheSyncTrustsTheRightKeys(t *testing.T) {
	owner, ownerPriv := keyPair(t)
	next, nextPriv := keyPair(t)
	other, otherPriv := keyPair(t)
	thief, thiefPriv := keyPair(t)

	// rotated is a database that took next as its accepted key from owner.
	rotated := func(t *testing.T) *edb.DB {
		db := openDB(t)
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, announce(next)), trustOf(owner)); err != nil {
			t.Fatal(err)
		}
		return db
	}
	accepted := func(t *testing.T, db *edb.DB) (ed25519.PublicKey, ed25519.PublicKey, bool) {
		t.Helper()
		k, a, ok, err := db.AcceptedKey()
		if err != nil {
			t.Fatal(err)
		}
		return k, a, ok
	}

	t.Run("a manifest signed by an embedded key", func(t *testing.T) {
		db := openDB(t)
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, nil), trustOf(owner)); err != nil {
			t.Fatal(err)
		}
		if hash, _, _ := db.FeedState(); hash != keyHash(owner) {
			t.Errorf("stored hash = %q, want the hash of the signing key", hash)
		}
	})
	t.Run("a manifest signed by an unknown key is refused", func(t *testing.T) {
		db := openDB(t)
		err := syncWith(t, db, publishAs(t, thiefPriv, 1, nil), trustOf(owner))
		if !errors.Is(err, ErrBadSignature) {
			t.Fatalf("err = %v, want ErrBadSignature", err)
		}
		if _, _, ok := accepted(t, db); ok {
			t.Error("a key was stored")
		}
	})
	t.Run("a build with no key cannot sync", func(t *testing.T) {
		err := syncWith(t, openDB(t), publishAs(t, ownerPriv, 1, nil), Trust{})
		if !errors.Is(err, ErrNoTrustedKey) || errors.Is(err, ErrBadSignature) {
			t.Fatalf("err = %v, want ErrNoTrustedKey", err)
		}
	})
	t.Run("a next_key is stored with its announcer", func(t *testing.T) {
		k, a, ok := accepted(t, rotated(t))
		if !ok || !k.Equal(next) || !a.Equal(owner) {
			t.Fatalf("accepted = %x by %x (%v), want next by owner", k, a, ok)
		}
	})
	t.Run("a manifest signed by the next key is the same feed", func(t *testing.T) {
		db := rotated(t)
		if err := syncWith(t, db, publishAs(t, nextPriv, 2, nil), trustOf(owner)); err != nil {
			t.Fatalf("the rotation needed a reset: %v", err)
		}
		hash, seq, _ := db.FeedState()
		if hash != keyHash(next) || seq != 2 {
			t.Errorf("FeedState = %q, %d, want the hash of the next key and seq 2", hash, seq)
		}
		// The old key is in the build and the next key is the stored accepted
		// key, so both are this feed; the seq check still holds.
		if err := syncWith(t, db, publishAs(t, ownerPriv, 3, nil), trustOf(owner)); err != nil {
			t.Errorf("the old key after the switch: %v", err)
		}
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, nil), trustOf(owner)); err != nil {
			t.Errorf("a lower seq after the switch: err = %v, want none (not newer)", err)
		}
		if _, seq, _ := db.FeedState(); seq != 3 {
			t.Errorf("stored seq = %d, want 3 after a lower seq", seq)
		}
	})
	t.Run("a build that embeds both keys follows the switch", func(t *testing.T) {
		db := openDB(t)
		both := trustOf(owner, next)
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, announce(next)), both); err != nil {
			t.Fatal(err)
		}
		if err := syncWith(t, db, publishAs(t, nextPriv, 2, nil), both); err != nil {
			t.Fatalf("the switch needed a reset: %v", err)
		}
		if err := syncWith(t, db, publishAs(t, nextPriv, 1, nil), both); err != nil {
			t.Errorf("a lower seq: err = %v, want none (not newer)", err)
		}
		if _, seq, _ := db.FeedState(); seq != 2 {
			t.Errorf("stored seq = %d, want 2 after a lower seq", seq)
		}
	})
	t.Run("an app that missed the announce time recovers with a build of both keys", func(t *testing.T) {
		db := openDB(t)
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, nil), trustOf(owner)); err != nil {
			t.Fatal(err)
		}
		if err := syncWith(t, db, publishAs(t, nextPriv, 2, nil), trustOf(owner, next)); err != nil {
			t.Fatalf("the updated app needed a reset: %v", err)
		}
	})
	t.Run("a key that is not in the build is another feed", func(t *testing.T) {
		db := openDB(t)
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, nil), trustOf(owner)); err != nil {
			t.Fatal(err)
		}
		if err := syncWith(t, db, publishAs(t, otherPriv, 2, nil), trustOf(other)); !errors.Is(err, ErrSeqBackward) {
			t.Fatalf("err = %v, want ErrSeqBackward", err)
		}
	})
	t.Run("a lower seq from the next key is not newer", func(t *testing.T) {
		db := rotated(t)
		if err := syncWith(t, db, publishAs(t, nextPriv, 0, nil), trustOf(owner)); err != nil {
			t.Fatalf("err = %v, want none (not newer)", err)
		}
		if _, seq, _ := db.FeedState(); seq != 1 {
			t.Errorf("stored seq = %d, want 1", seq)
		}
	})
	t.Run("a lower seq from the same key is not newer", func(t *testing.T) {
		db := openDB(t)
		if err := syncWith(t, db, publishAs(t, ownerPriv, 5, nil), trustOf(owner)); err != nil {
			t.Fatal(err)
		}
		if err := syncWith(t, db, publishAs(t, ownerPriv, 4, nil), trustOf(owner)); err != nil {
			t.Fatalf("err = %v, want none (not newer)", err)
		}
		if _, seq, _ := db.FeedState(); seq != 5 {
			t.Errorf("stored seq = %d, want 5", seq)
		}
	})
	t.Run("a next_key with exact trust is not stored", func(t *testing.T) {
		db := openDB(t)
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, announce(next)), Trust{Keys: []ed25519.PublicKey{owner}, Exact: true}); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := accepted(t, db); ok {
			t.Error("a key was stored with exact trust")
		}
	})
	t.Run("exact trust ignores a stored key and keeps it", func(t *testing.T) {
		db := rotated(t)
		err := syncWith(t, db, publishAs(t, nextPriv, 2, nil), Trust{Keys: []ed25519.PublicKey{owner}, Exact: true})
		if !errors.Is(err, ErrBadSignature) {
			t.Fatalf("err = %v, want ErrBadSignature", err)
		}
		if _, _, ok := accepted(t, db); !ok {
			t.Error("exact trust cleared the stored key")
		}
	})
	t.Run("a stored key is dropped when the build embeds neither it nor its announcer", func(t *testing.T) {
		db := rotated(t)
		err := syncWith(t, db, publishAs(t, nextPriv, 2, nil), trustOf(other))
		if !errors.Is(err, ErrBadSignature) {
			t.Fatalf("err = %v, want ErrBadSignature", err)
		}
		if _, _, ok := accepted(t, db); ok {
			t.Error("the stored key stayed")
		}
	})
	t.Run("a stored key is kept when the build embeds the key", func(t *testing.T) {
		db := rotated(t)
		if err := syncWith(t, db, publishAs(t, nextPriv, 2, nil), trustOf(next)); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := accepted(t, db); !ok {
			t.Error("the stored key was dropped")
		}
	})
	t.Run("a stored key is kept when the build embeds the announcer", func(t *testing.T) {
		db := rotated(t)
		if err := syncWith(t, db, publishAs(t, nextPriv, 2, nil), trustOf(owner, other)); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := accepted(t, db); !ok {
			t.Error("the stored key was dropped")
		}
	})
	t.Run("a build that drops a stolen key drops what the thief announced", func(t *testing.T) {
		db := openDB(t)
		if err := syncWith(t, db, publishAs(t, thiefPriv, 1, announce(other)), trustOf(thief, owner)); err != nil {
			t.Fatal(err)
		}
		// The next build embeds the owner key only.
		err := syncWith(t, db, publishAs(t, otherPriv, 2, nil), trustOf(owner))
		if !errors.Is(err, ErrBadSignature) {
			t.Fatalf("err = %v, want ErrBadSignature", err)
		}
	})
	t.Run("only an embedded key announces", func(t *testing.T) {
		db := rotated(t)
		if err := syncWith(t, db, publishAs(t, nextPriv, 2, announce(other)), trustOf(owner)); err != nil {
			t.Fatal(err)
		}
		if k, _, _ := accepted(t, db); !k.Equal(next) {
			t.Errorf("the accepted key changed to %x, a stored key announced a key", k)
		}
	})
	t.Run("a next_key that is already embedded is not stored", func(t *testing.T) {
		db := openDB(t)
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, announce(next)), trustOf(owner, next)); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := accepted(t, db); ok {
			t.Error("an embedded key was stored as accepted")
		}
	})
	t.Run("a next_key that is not a key is ignored", func(t *testing.T) {
		db := openDB(t)
		bad := func(m *feed.Manifest) { m.NextKey = "not a key" }
		if err := syncWith(t, db, publishAs(t, ownerPriv, 1, bad), trustOf(owner)); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := accepted(t, db); ok {
			t.Error("a key was stored")
		}
	})
	t.Run("a database that today's code synced with the owner key still syncs", func(t *testing.T) {
		db := openDB(t)
		// The old code stored the hash of the key and the seq, nothing else.
		// The hash is computed here and not with keyHash, so a change of the
		// hash function fails this test (the stored hash of every owner Mac).
		sum := sha256.Sum256(owner)
		if err := db.SetFeed(hex.EncodeToString(sum[:]), 1); err != nil {
			t.Fatal(err)
		}
		if err := syncWith(t, db, publishAs(t, ownerPriv, 2, nil), trustOf(owner)); err != nil {
			t.Fatalf("the first scan after the update needs a reset: %v", err)
		}
	})
}

func TestTheSyncStoresExpiresAndTheCheckTime(t *testing.T) {
	owner, ownerPriv := keyPair(t)
	expires := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	syncAt := func(db *edb.DB, dir string, at time.Time) Result {
		t.Helper()
		res, err := Sync(context.Background(), db, folder(t, dir), trustOf(owner), []string{"npm"}, t.TempDir(), at)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	db := openDB(t)
	res := syncAt(db, publishAs(t, ownerPriv, 1, func(m *feed.Manifest) { m.Expires = expires }), testAt)
	if !res.Expires.Equal(expires) {
		t.Errorf("Result.Expires = %v, want %v", res.Expires, expires)
	}
	if got, ok, _ := db.FeedExpires(); !ok || !got.Equal(expires) {
		t.Errorf("FeedExpires = %v, %v, want %v", got, ok, expires)
	}
	if got, ok, _ := db.FeedChecked(); !ok || !got.Equal(testAt) {
		t.Errorf("FeedChecked = %v, %v, want %v", got, ok, testAt)
	}

	// A manifest with no expiry removes the stored one.
	later := testAt.Add(time.Hour)
	syncAt(db, publishAs(t, ownerPriv, 2, nil), later)
	if _, ok, _ := db.FeedExpires(); ok {
		t.Error("the old expiry stayed")
	}
	if got, _, _ := db.FeedChecked(); !got.Equal(later) {
		t.Errorf("FeedChecked = %v, want %v", got, later)
	}

	// A sync with a zero time is no scan and stores no check time.
	syncAt(db, publishAs(t, ownerPriv, 3, nil), time.Time{})
	if got, _, _ := db.FeedChecked(); !got.Equal(later) {
		t.Errorf("FeedChecked = %v after a sync with a zero time, want %v", got, later)
	}
}
