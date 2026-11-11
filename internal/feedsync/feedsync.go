// Package feedsync downloads the signed feed, verifies it and applies the
// shards a scan needs to the engine database.
//
// The manifest is verified before any other file is read. Every file is then
// checked against the size and SHA-256 that the signed manifest lists, so a
// feed host (or anything between it and the Mac) can change no byte of data
// without the signature failing.
package feedsync

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
)

const (
	manifestPath = "manifest.json"
	// maxManifestSize stops a hostile host from filling memory with a manifest.
	maxManifestSize = 8 << 20
	// maxDownloads is the most files that are read at the same time (main
	// design 11.1).
	maxDownloads = 4
)

// ErrBadSignature means the manifest was not signed by the public key.
// It wraps feed.ErrBadSignature.
var ErrBadSignature = fmt.Errorf("feedsync: %w", feed.ErrBadSignature)

// ErrSeqBackward means the manifest is signed by a key that the stored feed
// does not accept, so it is another feed. It is refused and nothing changes;
// a reset is the only way in. A lower seq of the same feed is no error: it is
// "not newer" (Result.NotNewer, R394).
var ErrSeqBackward = errors.New("feedsync: the feed has another key than the stored feed")

// staleOlderFeed is the reason of a needed shard that the database does not
// hold when the host served an older manifest of the feed (R394).
const staleOlderFeed = "the feed host served an older feed"

// ErrMoveTargetOlder means the address that a signed move names serves an
// older manifest than the one that named the move, or than the stored feed.
// The move is not followed (R351); it is no "not newer" case, because only
// the host being read may be a cache that has not caught up.
var ErrMoveTargetOlder = errors.New("feedsync: the move target serves an older feed")

// notNewerError is checkSameFeed's answer for a manifest of the stored feed
// with a lower seq. It is unexported so that no caller can mistake it for a
// refusal: syncFrom turns it into a result, and a move target turns it into
// ErrMoveTargetOlder.
type notNewerError struct{ stored, got int64 }

func (e notNewerError) Error() string {
	return fmt.Sprintf("feedsync: the manifest has seq %d, the stored feed has seq %d", e.got, e.stored)
}

// ErrNotModifiedWithoutManifest means a host answered 304 where the sync has
// no manifest to reuse: none is stored for this location, or no condition was
// sent, so the answer is not one to any request of ours.
var ErrNotModifiedWithoutManifest = errors.New("feedsync: the feed host answered 304 but there is no stored manifest to reuse")

// Result describes one sync.
type Result struct {
	Seq int64 // the seq of the verified manifest
	// Applied lists the shards that were written, sorted. A shard that was
	// already current is in neither Applied nor Stale.
	Applied []string
	// Stale maps a shard that could not be brought up to date to the reason.
	// Its rows from before stay as they were.
	Stale map[string]string
	// Missing lists needed shards that the manifest does not list.
	Missing []string
	// Changes merges what every applied shard changed.
	Changes edb.Changes
	// Expires is the signed expiry of the manifest; zero when it has none.
	Expires time.Time
	// URL is the base URL that the shards came from.
	URL string
	// Moved is true when this run stored a signed move to a new address.
	Moved bool
	// NotNewer is true when the host served a manifest of the stored feed
	// with a lower seq (a cache that has not caught up, feed hosting design
	// 5.11, R394). The sync applied nothing and stored nothing from it, so
	// Seq is the stored seq.
	NotNewer bool
	// Notes are the lines about a move that the feed asked for and that this
	// run did not follow, and the line of an older manifest of the stored
	// feed, for the output errors (feed hosting design 5.2 and 5.11).
	Notes []string
	// Info is the line that only a person at a terminal needs: the feed
	// names a move, but --feed was given.
	Info []string
}

// ErrNoTrustedKey means the sync has no key to verify with: the build embeds
// none and no key was given. It is not a bad signature, so a caller can tell
// "this build cannot sync" from "this feed is not signed by a key I trust".
var ErrNoTrustedKey = errors.New("feedsync: no trusted key to verify the feed with")

// Trust is the set of keys a sync may accept. Exact is true for --pubkey:
// then the stored accepted key is neither used nor stored (ruling R312), so a
// test or the harness verifies with exactly the key it gave.
type Trust struct {
	Keys  []ed25519.PublicKey
	Exact bool
}

func (t Trust) has(k ed25519.PublicKey) bool {
	return slices.ContainsFunc(t.Keys, func(o ed25519.PublicKey) bool { return o.Equal(k) })
}

// NeededShards returns the sorted shard names a scan needs: the shards that
// every scan reads, plus the shard of each inventory ecosystem and, for a
// Debian or Alpine release, the signal shards of that distro (R525). A feed
// that does not list them yet (it holds those CVEs in epss and severity)
// makes them missing, which changes no coverage. Every scan
// needs the apps shard, not only a scan that found an app, because the raw app
// components have no ecosystem yet when the shards are chosen, and the shard
// is small (R508).
func NeededShards(ecosystems []string) []string {
	set := map[string]bool{
		feed.ShardApps:                true,
		feed.ShardKEV:                 true,
		feed.ShardEPSS:                true,
		feed.ShardSeverity:            true,
		feed.ShardMapping:             true,
		feed.ShardEOL:                 true,
		feed.ShardID(feed.EcoMacApp):  true,
		feed.ShardID(feed.EcoRuntime): true,
		feed.ShardID(feed.EcoAppleOS): true,
		feed.ShardID("Homebrew"):      true,
	}
	for _, e := range ecosystems {
		set[feed.ShardID(e)] = true
		for _, s := range feed.SignalShardsFor(e) {
			set[s] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// keyHash is the lowercase hex SHA-256 of the raw public key. The database
// stores it to notice a feed that is signed by another key.
func keyHash(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])
}

// step is one file to apply to a shard.
type step struct {
	snapshot bool
	to       int64
	path     string
	sha256   string
	size     int64
}

// fetched is the outcome of downloading the files of one shard.
type fetched struct {
	shard string
	steps []step
	files []string // local path of each step, same order
	err   error
}

func (f *fetched) removeFiles() {
	for _, p := range f.files {
		os.Remove(p)
	}
}

// Sync brings the shards in need up to the manifest of src.
//
// The manifest must be signed by a key of trust or, unless trust is Exact, by
// the key that an earlier trusted manifest announced as next_key. A stored
// announced key is dropped first when neither it nor its announcer is in
// trust, so a build that no longer embeds a stolen key also drops what the
// thief announced (ruling R313). The feed identity is the hash of the key that
// signed the stored manifest; the accepted key, announced by the stored key,
// is the same feed, so a planned rotation needs no reset.
//
// A shard whose stored seq equals the manifest seq of the shard is skipped.
// If listed deltas lead from the stored seq to the shard seq, they are
// applied in order. Otherwise the snapshot is applied, followed by the deltas
// from the snapshot to the shard seq (a delta may be newer than the snapshot).
// A shard that cannot be applied, for example because a file is missing or its
// hash is wrong, is reported in Result.Stale and keeps its old rows; the other
// shards still apply. A shard in need that the manifest does not list is
// reported in Result.Missing.
//
// Downloads run at most four at a time. Writes to the database run one shard
// at a time, because the database has a single writer. tmpDir holds the
// downloads and is empty again when Sync returns. at is the time that each
// needed shard is marked as last needed; the caller gives it so that a test
// needs no real clock. A zero at marks nothing: only a scan knows which
// shards its inventory needs, and a standalone sync that marked every shard
// it holds would keep each of them from the prune forever (ruling R62).
func Sync(ctx context.Context, db *edb.DB, src Source, trust Trust, need []string, tmpDir string, at time.Time) (Result, error) {
	return syncFrom(ctx, db, src, trust, need, tmpDir, at, nil)
}

// keyState is what the same-feed check needs about the keys of one sync.
type keyState struct {
	keys      []ed25519.PublicKey
	accepted  ed25519.PublicKey // the stored accepted key; nil when none is used
	announcer ed25519.PublicKey // the key that announced it
}

// checkSameFeed refuses a verified manifest that is not the stored feed
// (ErrSeqBackward) and reports one of the stored feed with a lower seq as a
// notNewerError. The feed is the same when the stored hash belongs to the
// signer, to any key that this sync trusts (a build that embeds the old and
// the new key follows a switch with no reset), or to the announcer of the
// accepted key that signed. With Exact the list holds only the given key.
func checkSameFeed(db *edb.DB, ks keyState, m feed.Manifest, signer ed25519.PublicKey) error {
	storedHash, storedSeq, err := db.FeedState()
	if err != nil {
		return err
	}
	if storedHash == "" {
		return nil
	}
	same := storedHash == keyHash(signer) || slices.ContainsFunc(ks.keys, func(k ed25519.PublicKey) bool { return keyHash(k) == storedHash }) ||
		(ks.accepted != nil && signer.Equal(ks.accepted) && storedHash == keyHash(ks.announcer))
	if !same {
		return ErrSeqBackward
	}
	if m.Seq < storedSeq {
		return notNewerError{stored: storedSeq, got: m.Seq}
	}
	return nil
}

// syncFrom is Sync with the signed move of design 5.2 when mv is not nil.
func syncFrom(ctx context.Context, db *edb.DB, src Source, trust Trust, need []string, tmpDir string, at time.Time, mv *mover) (Result, error) {
	keys, accepted, announcer, err := keysToTry(db, trust)
	if err != nil {
		return Result{}, err
	}
	ks := keyState{keys: keys, accepted: accepted, announcer: announcer}
	m, signer, env, nv, err := readManifest(ctx, db, src, keys)
	if err != nil {
		return Result{}, err
	}
	if err := checkSameFeed(db, ks, m, signer); err != nil {
		var nn notNewerError
		if !errors.As(err, &nn) {
			return Result{}, err
		}
		return notNewer(db, nn, need, at)
	}
	// Only a manifest that passed every check may move the feed, so a move
	// that a refused or unverified manifest names is never looked at.
	moved := false
	if mv != nil && m.MovedTo != "" {
		t, err := mv.follow(ctx, db, src, ks, m)
		if err != nil {
			return Result{}, err
		}
		if t != nil {
			src, m, signer, env, nv, moved = t.src, t.m, t.signer, t.env, t.nv, true
		}
	}
	hash := keyHash(signer)
	if err := storeNextKey(db, trust, m, signer, accepted); err != nil {
		return Result{}, err
	}

	res := Result{Seq: m.Seq, Expires: m.Expires, URL: src.Location(), Moved: moved, Stale: map[string]string{}, Changes: edb.Changes{
		Packages: map[edb.PkgKey]bool{}, CVEs: map[string]bool{},
	}}
	if mv != nil {
		res.Notes, res.Info = mv.notes, mv.info
	}
	var jobs []fetched
	for _, shard := range slices.Compact(slices.Sorted(slices.Values(need))) {
		info, ok := m.Shards[shard]
		if !ok {
			res.Missing = append(res.Missing, shard)
			continue
		}
		stored, has, err := db.ShardSeq(shard)
		if err != nil {
			return Result{}, err
		}
		steps, reason := plan(info, stored, has)
		switch {
		case reason != "":
			res.Stale[shard] = reason
		case len(steps) > 0:
			jobs = append(jobs, fetched{shard: shard, steps: steps})
		}
	}

	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return Result{}, err
	}
	work, err := os.MkdirTemp(tmpDir, "sync-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(work)

	for r := range download(ctx, src, work, jobs) {
		if ctx.Err() != nil {
			r.removeFiles()
			continue
		}
		if r.err != nil {
			res.Stale[r.shard] = r.err.Error()
			continue
		}
		if err := applyShard(db, r, &res.Changes); err != nil {
			res.Stale[r.shard] = err.Error()
			continue
		}
		res.Applied = append(res.Applied, r.shard)
	}
	slices.Sort(res.Applied)

	// A needed shard is marked even when it was up to date or stale: the
	// mark says only that a scan wanted it, which is what keeps PruneShards
	// away from it. A cancelled run marks too, because the scan needed them.
	if !at.IsZero() {
		if err := db.MarkShardsNeeded(need, at); err != nil {
			return res, err
		}
	}

	// Shard seqs are the truth for what is applied, so recording the feed
	// seq is safe even when a shard is stale or the run was cancelled.
	if err := db.SetFeed(hash, m.Seq); err != nil {
		return res, err
	}
	// Only a manifest that passed every check above is stored, so a body that
	// failed the verify or was refused as older leaves the stored one, and its
	// validators, as they were. After a 304 the same envelope is stored again,
	// which is harmless.
	if err := db.SetStoredManifest(env, nv, src.Location()); err != nil {
		return res, err
	}
	if err := db.SetFeedGenerated(m.Generated); err != nil {
		return res, err
	}
	if err := db.SetFeedExpires(m.Expires); err != nil {
		return res, err
	}
	// The filter set is stored with the manifest that names it, so a scan
	// compares its things with the filters of the data that it matched
	// (ruling R521). A "not newer" sync returns before this and keeps it.
	if err := db.SetFeedFilters(m.Filters); err != nil {
		return res, err
	}
	// Like the shard marks, only a caller that gives a time wants the check
	// time stored.
	if !at.IsZero() {
		if err := db.SetFeedChecked(at); err != nil {
			return res, err
		}
	}
	return res, ctx.Err()
}

// notNewer is the result of a sync whose manifest is of the stored feed but
// older (a cache that has not caught up, design 5.11, R394). It applies
// nothing and follows no move or next_key of that manifest, and it keeps the
// stored envelope, validators, seq, generated time and expiry. The host did
// answer with a manifest that this feed signed, so the needed shards are still
// marked and the check time still moves, as after a 304.
//
// The stored data is the data of the last scan, so a scan goes on and covers
// as after a 304. A needed shard that the database does not hold, though, has
// no data to match with and the older manifest is no plan for it, so it is
// stale with the reason (the coverage rules then keep what they cannot judge,
// and the components are not told that no data exists for their kind).
func notNewer(db *edb.DB, nn notNewerError, need []string, at time.Time) (Result, error) {
	res := Result{
		Seq: nn.stored, NotNewer: true, Stale: map[string]string{},
		Notes:   []string{fmt.Sprintf("The feed host served an older feed (seq %d); Flare kept the data of seq %d.", nn.got, nn.stored)},
		Changes: edb.Changes{Packages: map[edb.PkgKey]bool{}, CVEs: map[string]bool{}},
	}
	for _, shard := range slices.Compact(slices.Sorted(slices.Values(need))) {
		_, has, err := db.ShardSeq(shard)
		if err != nil {
			return res, err
		}
		if !has {
			res.Stale[shard] = staleOlderFeed
		}
	}
	if at.IsZero() {
		return res, nil
	}
	if err := db.MarkShardsNeeded(need, at); err != nil {
		return res, err
	}
	return res, db.SetFeedChecked(at)
}

// keysToTry returns the keys that may have signed the manifest: the keys of
// trust, then the stored accepted key. It drops a stored accepted key that the
// build no longer vouches for. The accepted key and its announcer are nil when
// none is used.
func keysToTry(db *edb.DB, trust Trust) (keys []ed25519.PublicKey, accepted, announcer ed25519.PublicKey, err error) {
	keys, accepted, announcer, drop, err := trustedKeys(db, trust)
	// The clear comes before the error of an empty key list, so a build that
	// trusts no key still drops what a key it no longer embeds announced.
	if drop {
		if cerr := db.ClearAcceptedKey(); cerr != nil {
			return nil, nil, nil, cerr
		}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	return keys, accepted, announcer, nil
}

// trustedKeys is the read part of keysToTry: it reads the stored accepted key
// and changes nothing, so that a check that must write nothing can use the
// same rule. drop is true for a stored accepted key that neither it nor its
// announcer is in trust; the key is then not in keys, and only the caller
// decides whether to clear it.
func trustedKeys(db *edb.DB, trust Trust) (keys []ed25519.PublicKey, accepted, announcer ed25519.PublicKey, drop bool, err error) {
	keys = slices.Clone(trust.Keys)
	if !trust.Exact {
		storedKey, storedBy, ok, aerr := db.AcceptedKey()
		switch {
		case aerr != nil:
			return nil, nil, nil, false, aerr
		case ok && !trust.has(storedKey) && !trust.has(storedBy):
			drop = true
		case ok:
			return append(keys, storedKey), storedKey, storedBy, false, nil
		}
	}
	if len(keys) == 0 {
		return nil, nil, nil, drop, ErrNoTrustedKey
	}
	return keys, nil, nil, drop, nil
}

// storeNextKey stores the next_key of a verified manifest as the accepted key.
// Only a key of the build may announce, because an accepted key lives only
// while the build embeds it or its announcer, so a key announced by an
// announced key would be dropped at the next sync. A next_key that cannot be
// read is ignored: the manifest is signed, and the feed itself is still good.
func storeNextKey(db *edb.DB, trust Trust, m feed.Manifest, signer, accepted ed25519.PublicKey) error {
	if trust.Exact || m.NextKey == "" || !trust.has(signer) {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(m.NextKey)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil
	}
	next := ed25519.PublicKey(b)
	if trust.has(next) || next.Equal(accepted) {
		return nil
	}
	return db.SetAcceptedKey(next, signer)
}

// readManifest reads manifest.json and verifies it with keys. It returns the
// key that signed it, the verified envelope and its validators.
//
// Stored validators are sent only to the location they came from. A 304 is
// not "nothing to do": the stored envelope is verified again and the caller
// plans from it as after a 200, so a shard that a scan newly needs, or that
// was stale, is still fetched. A stored envelope that no longer verifies (the
// build dropped its key) is not kept alive by 304s: the manifest is read again
// with no condition.
func readManifest(ctx context.Context, db *edb.DB, src Source, keys []ed25519.PublicKey) (m feed.Manifest, signer ed25519.PublicKey, env []byte, nv edb.Validators, err error) {
	stored, sv, storedURL, ok, err := db.StoredManifest()
	if err != nil {
		return feed.Manifest{}, nil, nil, edb.Validators{}, err
	}
	send := edb.Validators{}
	if ok && storedURL == src.Location() {
		send = sv
	}
	for {
		body, got, notModified, err := src.GetManifest(ctx, send)
		if err != nil {
			return feed.Manifest{}, nil, nil, edb.Validators{}, fmt.Errorf("feedsync: read manifest: %w", err)
		}
		if notModified {
			// With no condition sent (nothing stored, another location, or the
			// retry below), a 304 answers no request of ours.
			if send == (edb.Validators{}) {
				return feed.Manifest{}, nil, nil, edb.Validators{}, fmt.Errorf("%w: %s answered 304 to a request with no condition", ErrNotModifiedWithoutManifest, src.Location())
			}
			body, got = stored, sv
		}
		m, signer, err := feed.VerifyManifestWith(body, keys)
		if errors.Is(err, feed.ErrBadSignature) {
			if notModified {
				send = edb.Validators{}
				continue
			}
			return feed.Manifest{}, nil, nil, edb.Validators{}, ErrBadSignature
		}
		if err != nil {
			return feed.Manifest{}, nil, nil, edb.Validators{}, err
		}
		return m, signer, body, got, nil
	}
}

// plan returns the files that bring a shard from its stored seq to the seq of
// the manifest, or the reason that no plan exists. No steps and no reason
// means the shard is current.
func plan(info feed.ShardInfo, stored int64, has bool) ([]step, string) {
	if has && stored == info.Seq {
		return nil, ""
	}
	if has && stored < info.Seq {
		if ds, ok := chain(info.Deltas, stored, info.Seq); ok {
			return deltaSteps(ds), ""
		}
	}
	// A reader that cannot follow deltas starts from the snapshot. The
	// pipeline publishes a delta without a new snapshot, so the snapshot can
	// be older than the shard and the deltas after it complete the state.
	snap := info.Snapshot
	if snap.Seq > info.Seq {
		return nil, "the snapshot is newer than the shard seq in the manifest"
	}
	steps := []step{{snapshot: true, to: snap.Seq, path: snap.Path, sha256: snap.SHA256, size: snap.Size}}
	if snap.Seq < info.Seq {
		ds, ok := chain(info.Deltas, snap.Seq, info.Seq)
		if !ok {
			return nil, "no listed deltas lead from the snapshot to the shard seq"
		}
		steps = append(steps, deltaSteps(ds)...)
	}
	return steps, ""
}

func deltaSteps(ds []feed.DeltaRef) []step {
	steps := make([]step, len(ds))
	for i, d := range ds {
		steps[i] = step{to: d.To, path: d.Path, sha256: d.SHA256, size: d.Size}
	}
	return steps
}

// chain finds listed deltas that lead from one seq to another. Where two
// deltas start at the same seq it takes the one that goes furthest without
// passing the target.
func chain(deltas []feed.DeltaRef, from, to int64) ([]feed.DeltaRef, bool) {
	var out []feed.DeltaRef
	for cur := from; cur < to; {
		best := -1
		for i, d := range deltas {
			if d.From == cur && d.To > d.From && d.To <= to && (best < 0 || d.To > deltas[best].To) {
				best = i
			}
		}
		if best < 0 {
			return nil, false
		}
		out = append(out, deltas[best])
		cur = deltas[best].To
	}
	return out, true
}

// download fetches the files of every job with a pool of maxDownloads workers
// and sends each finished job on the returned channel. A worker handles one
// shard at a time and its files one after another, so at most maxDownloads
// files are read at once. A worker waits while the caller applies a shard, so
// the temp folder holds only a few shards at a time.
func download(ctx context.Context, src Source, dir string, jobs []fetched) <-chan fetched {
	todo := make(chan fetched)
	out := make(chan fetched)
	go func() {
		defer close(todo)
		for _, j := range jobs {
			select {
			case todo <- j:
			case <-ctx.Done():
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for range min(maxDownloads, len(jobs)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range todo {
				j.fetch(ctx, src, dir)
				select {
				case out <- j:
				case <-ctx.Done():
					j.removeFiles()
					return
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(out)
	}()
	return out
}

// fetch downloads the files of j. On a failure it deletes what it wrote.
func (j *fetched) fetch(ctx context.Context, src Source, dir string) {
	for _, s := range j.steps {
		p, err := fetchFile(ctx, src, dir, s)
		if err != nil {
			j.removeFiles()
			j.files = nil
			j.err = err
			return
		}
		j.files = append(j.files, p)
	}
}

// fetchFile downloads one file into dir and checks its size and SHA-256
// against the manifest. It returns the path of the file.
func fetchFile(ctx context.Context, src Source, dir string, s step) (string, error) {
	rc, err := src.Get(ctx, s.path)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	f, err := os.CreateTemp(dir, "file-")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	// Read one byte more than listed, so a file that is too long is caught
	// without reading all of it.
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(rc, max(s.size, 0)+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && (n != s.size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), s.sha256)) {
		err = fmt.Errorf("feedsync: %s does not match the size or hash in the manifest", s.path)
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// applyShard applies the downloaded files of one shard in order and deletes
// each file once it is applied. Each file is its own transaction, so a failure
// part way leaves the shard consistent at the seq of the last file applied.
func applyShard(db *edb.DB, r fetched, into *edb.Changes) error {
	defer r.removeFiles()
	for i, s := range r.steps {
		path := r.files[i]
		ch, err := db.ApplyShard(r.shard, s.snapshot, s.to, func(fn func(feed.Entry) error) error {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			return feed.ReadEntries(f, fn)
		})
		if err != nil {
			return fmt.Errorf("feedsync: apply %s: %w", s.path, err)
		}
		mergeChanges(into, ch)
		os.Remove(path)
	}
	return nil
}

func mergeChanges(into *edb.Changes, ch edb.Changes) {
	maps.Copy(into.Packages, ch.Packages)
	maps.Copy(into.CVEs, ch.CVEs)
	into.All = into.All || ch.All
}
