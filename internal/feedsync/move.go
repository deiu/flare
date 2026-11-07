package feedsync

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
)

// FeedAddress is where a sync reads the feed. Fixed is true for --feed: then
// a move that the feed names is neither followed nor stored (feed hosting
// design 5.2, ruling R347).
type FeedAddress struct {
	URL   string
	Fixed bool
}

// SyncFeed reads the manifest at addr, follows at most one signed move to a
// new address, and syncs from the address that it ends at. The move is
// followed in the same run: the manifest at the new address must verify with a
// trusted key, be the same feed (or a rotation) and have a seq that is not
// lower. Only then is the move stored, so a host that cannot be read, or that
// does not verify, leaves the feed where it was. A move that is refused or
// that fails is a line in Result.Notes and the sync goes on from the old
// address. open makes the Source of an address; a test gives its own.
//
// Only a signature moves the feed. A redirect is still refused by the HTTP
// source, so a CDN or a proxy cannot move it.
func SyncFeed(ctx context.Context, db *edb.DB, addr FeedAddress, open func(string) (Source, error), trust Trust, need []string, tmpDir string, at time.Time) (Result, error) {
	src, err := open(addr.URL)
	if err != nil {
		return Result{}, err
	}
	mv := &mover{open: open, fixed: addr.Fixed}
	return syncFrom(ctx, db, src, trust, need, tmpDir, at, mv)
}

// mover carries what one sync learns about a move.
type mover struct {
	open  func(string) (Source, error)
	fixed bool
	notes []string
	info  []string
}

// target is a new address whose manifest passed every check.
type target struct {
	src    Source
	m      feed.Manifest
	signer ed25519.PublicKey
	env    []byte
	nv     edb.Validators
}

// follow handles the moved_to of a verified manifest m, read from src. It
// returns the target when the move was followed and stored. It returns nil
// and a line in notes or info when the move is already here, fixed, refused
// or failed. An error is only a failure of the database or a cancelled run.
func (mv *mover) follow(ctx context.Context, db *edb.DB, src Source, ks keyState, m feed.Manifest) (*target, error) {
	current := src.Location()
	// The pipeline writes one manifest, so a host that already serves the new
	// address names it on every scan, and the owner keeps the field until
	// nobody reads the old address. That is no move and no problem.
	if sameAddress(m.MovedTo, current) {
		return nil, nil
	}
	if mv.fixed {
		mv.info = append(mv.info, fmt.Sprintf("The feed says that it moved to %s, but --feed was given, so Flare did not follow it.", m.MovedTo))
		return nil, nil
	}
	left, err := db.MovedFrom()
	if err != nil {
		return nil, err
	}
	u, reason := checkTarget(m.MovedTo, current, left)
	if reason != reasonNone {
		mv.notes = append(mv.notes, fmt.Sprintf("The feed says that it moved to %s, but Flare refused the address: %s.", m.MovedTo, reason))
		return nil, nil
	}
	t, err := mv.probe(ctx, db, ks, m.MovedTo, m.Seq)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		mv.notes = append(mv.notes, fmt.Sprintf("The feed says that it moved to %s, but Flare could not read it there: %v.", u.Host, err))
		return nil, nil
	}
	if err := db.SetMovedURL(m.MovedTo, current); err != nil {
		return nil, err
	}
	return t, nil
}

// probe reads and checks the manifest at the target address. It stores
// nothing. The stored validators belong to the old address, so readManifest
// sends none to the new one.
//
// The seq of the new manifest must also not be lower than first, the seq of
// the manifest that named the move: the run never syncs older data than it
// just verified. The next run tries again.
func (mv *mover) probe(ctx context.Context, db *edb.DB, ks keyState, to string, first int64) (*target, error) {
	src, err := mv.open(to)
	if err != nil {
		return nil, err
	}
	m, signer, env, nv, err := readManifest(ctx, db, src, ks.keys)
	if err != nil {
		return nil, err
	}
	if err := checkSameFeed(db, ks, m, signer); err != nil {
		// A target older than the feed is not followed, although the same
		// answer from the host being read is only "not newer".
		var nn notNewerError
		if errors.As(err, &nn) {
			return nil, fmt.Errorf("%w (seq %d, the stored feed has seq %d)", ErrMoveTargetOlder, nn.got, nn.stored)
		}
		return nil, err
	}
	if m.Seq < first {
		return nil, fmt.Errorf("%w (seq %d, the manifest that named the move has seq %d)", ErrMoveTargetOlder, m.Seq, first)
	}
	return &target{src: src, m: m, signer: signer, env: env, nv: nv}, nil
}

// moveReason is why Flare refuses a target. The value is the user-facing
// text, so a test compares the value and not a sentence built from it.
type moveReason string

const (
	reasonNone     moveReason = ""
	reasonBadURL   moveReason = "it is not a valid URL"
	reasonLocal    moveReason = "it names a file or a folder on this Mac"
	reasonScheme   moveReason = "its scheme is not http or https"
	reasonNoHost   moveReason = "it has no host"
	reasonUser     moveReason = "it has a user name"
	reasonQuery    moveReason = "it has a query"
	reasonFragment moveReason = "it has a fragment"
	reasonTLS      moveReason = "it would give up TLS"
	reasonLoop     moveReason = "the feed would move back to an address that it left"
)

// checkTarget says why Flare refuses the address that a feed moved to, or ""
// when it may be followed. current is the address that the feed is read from
// now and left the addresses that it already moved away from (design 5.2). It
// returns the parsed address.
func checkTarget(to, current string, left []string) (*url.URL, moveReason) {
	u, err := url.Parse(to)
	switch {
	case err != nil:
		return nil, reasonBadURL
	case u.Scheme == "" || u.Scheme == "file":
		// A host must never point the engine at a path on the Mac.
		return nil, reasonLocal
	case u.Scheme != "http" && u.Scheme != "https":
		return nil, reasonScheme
	case u.Host == "":
		return nil, reasonNoHost
	case u.User != nil:
		return nil, reasonUser
	case u.RawQuery != "" || strings.Contains(to, "?"):
		return nil, reasonQuery
	case u.Fragment != "" || strings.Contains(to, "#"):
		return nil, reasonFragment
	case u.Scheme == "http" && strings.HasPrefix(current, "https://"):
		return nil, reasonTLS
	case slices.ContainsFunc(left, func(l string) bool { return sameAddress(l, to) }):
		return nil, reasonLoop
	}
	return u, reasonNone
}

// sameAddress compares two feed addresses with no regard to a trailing slash,
// and for an http(s) address to the case of its scheme and host.
func sameAddress(a, b string) bool { return normalizeAddress(a) == normalizeAddress(b) }

func normalizeAddress(s string) string {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return strings.TrimRight(s, "/")
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	u.Path, u.RawPath = strings.TrimRight(u.Path, "/"), ""
	return u.String()
}
