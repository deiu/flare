package feedsync

import (
	"context"
	"errors"
	"fmt"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
)

// CheckResult says whether the feed at a source has data that the stored feed
// lacks.
type CheckResult struct {
	// Newer is true when the source serves a verified manifest of the stored
	// feed with a higher seq, or any verified manifest while no feed is
	// stored yet. Only then does a scan have new data to read (R584).
	Newer bool
	// NotModified is true when the host answered 304 to the stored validator.
	NotModified bool
	// Seq is the seq of the manifest that the source serves; after a 304 it
	// is the stored seq.
	Seq int64
	// StoredSeq is the seq of the stored feed; zero when none is stored.
	StoredSeq int64
}

// Check reads the manifest of src once and says whether it is newer than the
// stored feed, so that the app can start a scan only for new data without
// speaking HTTP itself (event scans design 3).
//
// It writes nothing (R585): no validators, no check time and no accepted key,
// so it works on a database opened with edb.OpenReadOnly while a scan holds
// the engine lock, and a check never changes what the next sync does. A
// stored accepted key that trust no longer vouches for is skipped, and the
// next sync clears it. The stored validator goes only to the location it came
// from (R316), and the request carries nothing else about the Mac. A move
// that the manifest names is not followed: the sync of the scan follows it.
//
// The refusals are those of Sync: ErrBadSignature for a manifest that no
// trusted key signed, ErrSeqBackward for one of another feed (R313), and
// ErrNotModifiedWithoutManifest for a 304 to a request with no condition. A
// lower seq of the same feed is no error but not newer (R394).
func Check(ctx context.Context, db *edb.DB, src Source, trust Trust) (CheckResult, error) {
	// The drop of trustedKeys is not acted on: the key is left out of the
	// keys, and only the next sync clears it (R585).
	keys, accepted, announcer, _, err := trustedKeys(db, trust)
	if err != nil {
		return CheckResult{}, err
	}
	_, storedSeq, err := db.FeedState()
	if err != nil {
		return CheckResult{}, err
	}
	_, sv, storedURL, ok, err := db.StoredManifest()
	if err != nil {
		return CheckResult{}, err
	}
	send := edb.Validators{}
	if ok && storedURL == src.Location() {
		send = sv
	}
	body, _, notModified, err := src.GetManifest(ctx, send)
	if err != nil {
		return CheckResult{}, fmt.Errorf("feedsync: read manifest: %w", err)
	}
	if notModified {
		if send == (edb.Validators{}) {
			return CheckResult{}, fmt.Errorf("%w: %s answered 304 to a request with no condition", ErrNotModifiedWithoutManifest, src.Location())
		}
		// The host says that the stored manifest is still current. Unlike
		// Sync, the check does not verify the stored envelope again and asks
		// no second time: one request is all it sends, and a stored envelope
		// that no longer verifies is the sync's to read again.
		return CheckResult{NotModified: true, Seq: storedSeq, StoredSeq: storedSeq}, nil
	}
	m, signer, err := feed.VerifyManifestWith(body, keys)
	if errors.Is(err, feed.ErrBadSignature) {
		return CheckResult{}, ErrBadSignature
	}
	if err != nil {
		return CheckResult{}, err
	}
	res := CheckResult{Seq: m.Seq, StoredSeq: storedSeq}
	err = checkSameFeed(db, keyState{keys: keys, accepted: accepted, announcer: announcer}, m, signer)
	var nn notNewerError
	switch {
	case errors.As(err, &nn):
		return res, nil
	case err != nil:
		return CheckResult{}, err
	}
	// Only a higher seq is new data: a 200 with the same seq comes from a
	// folder or from a host that sends no validator or a new ETag. With no
	// stored feed the stored seq is 0, and every published seq is at least 1,
	// so any verified manifest is new data then.
	res.Newer = m.Seq > storedSeq
	return res, nil
}
