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

// ErrSeqBackward means the feed is older than the one the database holds, or
// is signed by another key than the one the database was built from. Either
// way the feed is refused and nothing changes; a reset is the only way in.
var ErrSeqBackward = errors.New("feedsync: the feed is older than the stored feed or has another key")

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
}

// NeededShards returns the sorted shard names a scan needs: the shards that
// every scan reads, plus the shard of each inventory ecosystem.
func NeededShards(ecosystems []string) []string {
	set := map[string]bool{
		feed.ShardSignals:             true,
		feed.ShardMapping:             true,
		feed.ShardEOL:                 true,
		feed.ShardID(feed.EcoMacApp):  true,
		feed.ShardID(feed.EcoRuntime): true,
		feed.ShardID(feed.EcoAppleOS): true,
		feed.ShardID("Homebrew"):      true,
	}
	for _, e := range ecosystems {
		set[feed.ShardID(e)] = true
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
func Sync(ctx context.Context, db *edb.DB, src Source, pub ed25519.PublicKey, need []string, tmpDir string, at time.Time) (Result, error) {
	m, err := readManifest(ctx, src, pub)
	if err != nil {
		return Result{}, err
	}
	hash := keyHash(pub)
	storedHash, storedSeq, err := db.FeedState()
	if err != nil {
		return Result{}, err
	}
	if storedHash != "" && (storedHash != hash || m.Seq < storedSeq) {
		return Result{}, ErrSeqBackward
	}

	res := Result{Seq: m.Seq, Stale: map[string]string{}, Changes: edb.Changes{
		Packages: map[edb.PkgKey]bool{}, CVEs: map[string]bool{},
	}}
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
	if err := db.SetFeedGenerated(m.Generated); err != nil {
		return res, err
	}
	return res, ctx.Err()
}

// readManifest reads and verifies manifest.json.
func readManifest(ctx context.Context, src Source, pub ed25519.PublicKey) (feed.Manifest, error) {
	rc, err := src.Get(ctx, manifestPath)
	if err != nil {
		return feed.Manifest{}, fmt.Errorf("feedsync: read manifest: %w", err)
	}
	defer rc.Close()
	env, err := io.ReadAll(io.LimitReader(rc, maxManifestSize+1))
	if err != nil {
		return feed.Manifest{}, fmt.Errorf("feedsync: read manifest: %w", err)
	}
	if len(env) > maxManifestSize {
		return feed.Manifest{}, errors.New("feedsync: manifest is too large")
	}
	m, err := feed.VerifyManifest(env, pub)
	if errors.Is(err, feed.ErrBadSignature) {
		return feed.Manifest{}, ErrBadSignature
	}
	return m, err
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
