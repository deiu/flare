package engine

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/feedtrust"
)

// ErrNoKey means that the build embeds no feed key and the person gave no
// --pubkey, so no feed can be verified (feed hosting design 5.1).
var ErrNoKey = errors.New("this build has no key for the feed; use --pubkey with the public key file of the feed")

// FeedLocation returns where this run reads the feed, and whether it is fixed:
// --feed, else the address that a signed move stored, else the URL of the
// build, else the development fallback (R310, R311, R312, R347; feed hosting
// design 5.1 and 5.2). A fixed address is never moved. db may be nil, which
// means no stored move. The fallback folder is under FeedHome, never under the
// scanned Home.
func FeedLocation(o Options, db *edb.DB) (feedsync.FeedAddress, error) {
	if o.FeedURL != "" {
		return feedsync.FeedAddress{URL: o.FeedURL, Fixed: true}, nil
	}
	if db != nil {
		moved, ok, err := db.MovedURL()
		if err != nil {
			return feedsync.FeedAddress{}, err
		}
		if ok && moved != "" {
			return feedsync.FeedAddress{URL: moved}, nil
		}
	}
	u, _ := feedtrust.URL(o.FeedHome)
	return feedsync.FeedAddress{URL: u}, nil
}

// FeedTrust returns the keys that this run verifies the feed with. A
// --pubkey file replaces the keys of the build and is exact (R312); without
// it the keys come from the build and never from a file on the Mac.
func FeedTrust(o Options) (feedsync.Trust, error) {
	if o.PubKeyPath != "" {
		pub, err := feed.LoadPublicKey(o.PubKeyPath)
		if err != nil {
			return feedsync.Trust{}, err
		}
		return feedsync.Trust{Keys: []ed25519.PublicKey{pub}, Exact: true}, nil
	}
	keys := feedtrust.Keys
	if o.BuildKeys != nil {
		keys = o.BuildKeys
	}
	ks, err := keys()
	if err != nil {
		return feedsync.Trust{}, err
	}
	if len(ks) == 0 {
		return feedsync.Trust{}, ErrNoKey
	}
	return feedsync.Trust{Keys: ks}, nil
}

// mapSyncError makes a feed that fails the checks ErrFeedRefused. The
// no-key case is decided earlier, by FeedTrust.
func mapSyncError(err error) error {
	switch {
	case errors.Is(err, feedsync.ErrBadSignature), errors.Is(err, feedsync.ErrSeqBackward):
		return fmt.Errorf("%w: %w", ErrFeedRefused, err)
	}
	return err
}

// FeedSource says where the stored manifest came from, for the output: the
// host (with its port) of an http(s) feed, the word "folder" for a folder or
// a file URL, and "" when nothing is stored. It never returns a path (R317).
func FeedSource(db *edb.DB) (string, error) {
	loc, ok, err := db.ManifestURL()
	if err != nil || !ok || loc == "" {
		return "", err
	}
	if strings.HasPrefix(loc, "http://") || strings.HasPrefix(loc, "https://") {
		if u, err := url.Parse(loc); err == nil && u.Host != "" {
			return u.Host, nil
		}
	}
	return "folder", nil
}
