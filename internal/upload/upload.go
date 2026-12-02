package upload

import (
	"context"
	"crypto/ed25519"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/store"
)

var (
	// ErrBucketAhead means the bucket holds a manifest with a higher seq, or
	// the same seq with other bytes, than the local feed (spec 5.11).
	ErrBucketAhead = errors.New("upload: the bucket holds a newer feed than this Mac")
	// ErrPathReused means a file in the bucket has other bytes than the local
	// file of the same path. An object with no SHA-256 is judged by its ETag:
	// it is the same file only when the ETag is the MD5 of the local bytes, so
	// a multipart ETag or another MD5 means other bytes.
	ErrPathReused = errors.New("upload: a file in the bucket has other bytes at the same path")
	// ErrLocalFeed means the local manifest does not verify, or a local file
	// does not match the size or SHA-256 that the manifest lists.
	ErrLocalFeed = errors.New("upload: the local feed does not match its manifest")
	// ErrChangelogUpload means the manifest and every file are up and the
	// cleanup ran, but changes.atom did not go up. The caller treats it as
	// R385 treats ErrChangelog: a warning, not a failed upload. The next run
	// sends the changelog again.
	ErrChangelogUpload = errors.New("upload: the changelog did not go up")
	// ErrNoticeUpload means the manifest and every file are up and the
	// cleanup ran, but NOTICE.md did not go up. The caller treats it as
	// ErrChangelogUpload: a warning, not a failed upload. The next run sends
	// the notice again (R420).
	ErrNoticeUpload = errors.New("upload: NOTICE.md did not go up")
)

const (
	manifestKey = "manifest.json"
	atomKey     = "changes.atom"
	noticeKey   = "NOTICE.md"

	cacheShard    = "public, max-age=31536000, immutable"
	cacheManifest = "public, max-age=300, stale-if-error=86400"
	cacheAtom     = "public, max-age=300"
	cacheNotice   = "public, max-age=300"

	typeNotice = "text/markdown; charset=utf-8"
)

// defaultParallel is how many shard files go up at one time.
const defaultParallel = 4

// Options set one upload.
type Options struct {
	// OutDir is the feed folder that Publish wrote: manifest.json,
	// changes.atom, NOTICE.md and shards/.
	OutDir string
	Pub    ed25519.PublicKey // the public key of the signing key
	Grace  time.Duration     // how long an unlisted file stays in the bucket
	// AcceptDrops lets the upload go on when the R68 check against the
	// manifest of the bucket finds a shard that lost many records (the
	// --accept-drops flag).
	AcceptDrops bool
	// Retired lists shards that the feed no longer carries on purpose. The R68
	// check skips them (R383).
	Retired []string

	// parallel is how many shard files go up at one time; 0 means
	// defaultParallel. Only tests set it, to get a fixed order of requests.
	parallel int
}

// Stats counts what one upload did.
type Stats struct {
	Files   int   // files sent with PUT
	Bytes   int64 // the bytes of those bodies
	Deleted int   // files deleted from the bucket
}

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// BucketSeq reads the bucket's manifest through the S3 API and returns its
// seq; ok is false when the bucket has none. The signature is not checked,
// as for publish.FeedSeq: the seq only guards against going backward.
func BucketSeq(ctx context.Context, c *Client) (seq int64, ok bool, err error) {
	_, seq, ok, err = BucketManifest(ctx, c)
	return seq, ok, err
}

// BucketManifest is BucketSeq with the bytes of the manifest, for a caller
// that must also know whether the bucket holds the manifest of the local
// feed (LocalManifest).
func BucketManifest(ctx context.Context, c *Client) (raw []byte, seq int64, ok bool, err error) {
	raw, ok, err = c.Get(ctx, manifestKey)
	if err != nil || !ok {
		return nil, 0, false, err
	}
	m, err := publish.ParseManifest(raw)
	if err != nil {
		return nil, 0, false, fmt.Errorf("upload: read the manifest of the bucket: %w", err)
	}
	return raw, m.Seq, true, nil
}

// LocalManifest reads the bytes of the manifest of the feed in outDir, the
// bytes that Upload puts in the bucket.
func LocalManifest(outDir string) ([]byte, error) {
	return os.ReadFile(filepath.Join(outDir, manifestKey))
}

// Upload sends the local feed in o.OutDir to the bucket. The order is the
// safety: every shard file first, then manifest.json, then changes.atom and
// NOTICE.md, then the cleanup. A reader that gets a manifest finds every file that it names,
// and a failure halfway leaves the old manifest with all its files (spec
// 5.9). It sends no PUT for a feed that is already up.
func Upload(ctx context.Context, st *store.Store, c *Client, o Options, now time.Time) (Stats, error) {
	var stats Stats

	// 1. The local manifest must be signed by our key.
	raw, err := os.ReadFile(filepath.Join(o.OutDir, manifestKey))
	if err != nil {
		return stats, fmt.Errorf("%w: %v", ErrLocalFeed, err)
	}
	m, err := feed.VerifyManifest(raw, o.Pub)
	if err != nil {
		return stats, fmt.Errorf("%w: manifest.json: %v", ErrLocalFeed, err)
	}
	files := listedFiles(m)

	// 2. The bucket must not be ahead of this Mac.
	state, hasState, err := st.UploadState()
	if err != nil {
		return stats, err
	}
	manifestUp := false
	// trusted says that the rows of uploaded_files describe this bucket. It is
	// true only when the manifest in the bucket is the last one that this
	// store put there, or the local one. With no manifest in the bucket (a new
	// or emptied bucket), or with one that this store did not put there, the
	// rows prove nothing, and a manifest sent on them could name a file that
	// is not there.
	trusted := false
	bucketRaw, bucketHas, err := c.Get(ctx, manifestKey)
	if err != nil {
		return stats, err
	}
	if bucketHas {
		bm, err := publish.ParseManifest(bucketRaw)
		if err != nil {
			return stats, fmt.Errorf("upload: read the manifest of the bucket: %w", err)
		}
		switch {
		case bm.Seq > m.Seq:
			return stats, fmt.Errorf("%w: bucket seq %d, local seq %d", ErrBucketAhead, bm.Seq, m.Seq)
		case bm.Seq == m.Seq && string(bucketRaw) != string(raw):
			return stats, fmt.Errorf("%w: seq %d has other bytes in the bucket", ErrBucketAhead, m.Seq)
		case bm.Seq == m.Seq:
			manifestUp = true
		}
		trusted = manifestUp || (hasState && sumHex(bucketRaw) == state.ManifestSHA256)

		// 3. The R68 check against the bucket, for a Mac whose local folder
		// had no earlier manifest to compare with.
		counts := make(map[string]int64, len(m.Shards))
		for name, si := range m.Shards {
			counts[name] = si.Records
		}
		// The records withdrawn upstream between the two manifests do not
		// count as lost (R785). The upper bound keeps out the withdrawals of
		// a later run, refused or not yet published, that this feed lacks.
		withdrawn, err := st.WithdrawnBetween(bm.Seq, m.Seq)
		if err != nil {
			return stats, err
		}
		drops, excused := publish.FindDrops(bm, counts, withdrawn, o.Retired)
		if len(drops) > 0 && !o.AcceptDrops {
			return stats, &publish.DropError{Drops: drops}
		}
		for _, x := range excused {
			slog.Info("upload: a loss of withdrawn records is accepted", "shard", x.Shard,
				"lost", x.Was-x.Now, "withdrawn", x.Withdrawn)
		}
	}

	// 4. The files. A row with other bytes stops the run before any request
	// for a file: the manifest must never name a path whose bytes in the
	// bucket differ. A row counts as held only when the bucket is trusted and
	// the row is listed: a row with an unlisted time may belong to a DELETE
	// that worked in the bucket but returned an error, so the file gets a
	// HEAD, and a PUT when it is gone.
	rows, err := st.UploadedFiles()
	if err != nil {
		return stats, err
	}
	var missing []feed.FileRef
	for _, f := range files {
		row, hasRow := rows[f.Path]
		switch {
		case hasRow && !strings.EqualFold(row.SHA256, f.SHA256):
			return stats, fmt.Errorf("%w: %s", ErrPathReused, f.Path)
		case !hasRow || !trusted || !row.UnlistedAt.IsZero():
			missing = append(missing, f)
		}
	}
	// Every file is checked on disk before the first PUT, so a damaged
	// folder sends nothing.
	for _, f := range missing {
		if _, err := loadFile(o.OutDir, f); err != nil {
			return stats, err
		}
	}
	if err := sendFiles(ctx, st, c, o.OutDir, missing, now, o.parallel, &stats); err != nil {
		return stats, err
	}

	// 5. The manifest, once every file that it names is in the bucket.
	if !manifestUp {
		if err := put(ctx, c, manifestKey, raw, "application/json", cacheManifest, &stats); err != nil {
			return stats, err
		}
	}
	// The time is when the manifest went up, so a run that finds the same
	// manifest already up keeps the old one (spec 5.9).
	if sum := sumHex(raw); !manifestUp || !hasState || state.ManifestSHA256 != sum {
		state.UploadedAt = now
	}
	state.ManifestSeq, state.ManifestSHA256 = m.Seq, sumHex(raw)
	if err := st.SetUploadState(state); err != nil {
		return stats, err
	}
	// The bucket now holds seq m.Seq, so no later check compares with an
	// older manifest and the withdrawals up to it are spent (R785). A row
	// left by a failed prune is harmless, because each check counts only the
	// rows after the manifest it compares with.
	if err := st.PruneWithdrawals(m.Seq); err != nil {
		slog.Warn("upload: old withdrawals not pruned; the next upload tries again", "error", err)
	}

	// 6. The changelog and the notice of the source licenses (R420). A
	// failure here does not stop the cleanup below: the manifest is up, and
	// the next run sends them again.
	var lateErrs []error
	if sum, err := putExtra(ctx, c, o.OutDir, atomKey, "application/atom+xml", cacheAtom, state.AtomSHA256, trusted, &stats); err != nil {
		lateErrs = append(lateErrs, fmt.Errorf("%w: %w", ErrChangelogUpload, err))
	} else if sum != state.AtomSHA256 {
		state.AtomSHA256 = sum
		if err := st.SetUploadState(state); err != nil {
			lateErrs = append(lateErrs, fmt.Errorf("%w: %w", ErrChangelogUpload, err))
		}
	}
	if sum, err := putExtra(ctx, c, o.OutDir, noticeKey, typeNotice, cacheNotice, state.NoticeSHA256, trusted, &stats); err != nil {
		lateErrs = append(lateErrs, fmt.Errorf("%w: %w", ErrNoticeUpload, err))
	} else if sum != state.NoticeSHA256 {
		state.NoticeSHA256 = sum
		if err := st.SetUploadState(state); err != nil {
			lateErrs = append(lateErrs, fmt.Errorf("%w: %w", ErrNoticeUpload, err))
		}
	}
	lateErr := errors.Join(lateErrs...)

	// 7 and 8. The cleanup. It runs only here, after the manifest of this
	// run is in the bucket (just sent, or found there with the same bytes in
	// step 2). R2 answers 404 for a missing bucket as it does for a missing
	// key, so a DELETE in a run that never reached the bucket would prove
	// nothing; the manifest PUT or GET is the proof.
	listed := make(map[string]bool, len(files))
	for _, f := range files {
		listed[f.Path] = true
	}
	if err := st.SetUnlisted(listed, now); err != nil {
		// A store error is the real failure; the changelog and notice
		// errors are only logged, so the caller does not read the result as
		// a mere changelog or notice failure (R385, R420).
		if lateErr != nil {
			slog.Warn("upload: the changelog or the notice did not go up either", "error", lateErr)
		}
		return stats, err
	}
	if err := deleteOld(ctx, st, c, o.Grace, now, &stats); err != nil {
		// A store error is the real failure; the changelog and notice
		// errors are only logged, so the caller does not read the result as
		// a mere changelog or notice failure (R385, R420).
		if lateErr != nil {
			slog.Warn("upload: the changelog or the notice did not go up either", "error", lateErr)
		}
		return stats, err
	}
	return stats, lateErr
}

// putExtra sends key, a file of the feed folder that the manifest does not
// list (changes.atom or NOTICE.md), when its SHA-256 is not sum, the one that upload_state says is in
// the bucket. An untrusted bucket gets the file again, because nothing
// proves that the file that sum names is there. It returns the SHA-256 that
// the bucket now holds, for the caller to store: the new one after a PUT,
// else sum. A missing file is no error and sends nothing: an older publish
// wrote none.
func putExtra(ctx context.Context, c *Client, outDir, key, contentType, cache, sum string, trusted bool, stats *Stats) (string, error) {
	body, err := os.ReadFile(filepath.Join(outDir, key))
	if errors.Is(err, os.ErrNotExist) {
		return sum, nil
	}
	if err != nil {
		return sum, fmt.Errorf("upload: read %s: %w", key, err)
	}
	got := sumHex(body)
	if got == sum && trusted {
		return sum, nil
	}
	if err := put(ctx, c, key, body, contentType, cache, stats); err != nil {
		return sum, err
	}
	return got, nil
}

// listedFiles returns every snapshot and delta that m names, by path.
func listedFiles(m feed.Manifest) []feed.FileRef {
	var out []feed.FileRef
	for _, si := range m.Shards {
		out = append(out, si.Snapshot)
		for _, d := range si.Deltas {
			out = append(out, feed.FileRef{Path: d.Path, SHA256: d.SHA256, Size: d.Size, Seq: d.To})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// loadFile reads the local file of f and checks its size and SHA-256 against
// the manifest.
func loadFile(outDir string, f feed.FileRef) ([]byte, error) {
	clean := path.Clean(f.Path)
	if f.Path == "" || clean != f.Path || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return nil, fmt.Errorf("%w: the path %q is not a plain relative path", ErrLocalFeed, f.Path)
	}
	b, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(f.Path)))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrLocalFeed, err)
	}
	if int64(len(b)) != f.Size {
		return nil, fmt.Errorf("%w: %s has %d bytes, the manifest says %d", ErrLocalFeed, f.Path, len(b), f.Size)
	}
	if !strings.EqualFold(sumHex(b), f.SHA256) {
		return nil, fmt.Errorf("%w: %s has other bytes than the manifest lists", ErrLocalFeed, f.Path)
	}
	return b, nil
}

// sendFiles brings each file in the bucket and records its row, at most
// parallel at a time. The first error cancels the rest.
func sendFiles(ctx context.Context, st *store.Store, c *Client, outDir string, files []feed.FileRef, now time.Time, parallel int, stats *Stats) error {
	if parallel <= 0 {
		parallel = defaultParallel
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		sem      = make(chan struct{}, parallel)
	)
	fail := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
	}
	for _, f := range files {
		sem <- struct{}{}
		if ctx.Err() != nil {
			<-sem
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			var local Stats
			if err := sendFile(ctx, st, c, outDir, f, now, &local); err != nil {
				fail(err)
				return
			}
			mu.Lock()
			stats.Files += local.Files
			stats.Bytes += local.Bytes
			mu.Unlock()
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

// sendFile makes sure the bucket holds the bytes of f, then adds its row. The
// row comes only after the PUT returned 200, or after a HEAD showed the same
// bytes (R390).
func sendFile(ctx context.Context, st *store.Store, c *Client, outDir string, f feed.FileRef, now time.Time, stats *Stats) error {
	body, err := loadFile(outDir, f)
	if err != nil {
		return err
	}
	obj, found, err := c.Head(ctx, f.Path)
	if err != nil {
		return err
	}
	if !found {
		if err := put(ctx, c, f.Path, body, "application/zstd", cacheShard, stats); err != nil {
			return err
		}
	} else if !sameBytes(obj, body, f.SHA256) {
		return fmt.Errorf("%w: %s", ErrPathReused, f.Path)
	}
	return st.AddUploadedFile(store.UploadedFile{Path: f.Path, SHA256: strings.ToLower(f.SHA256), Size: f.Size, UploadedAt: now})
}

// sameBytes says whether the object in the bucket holds body. The SHA-256
// that our PUT stored is the first proof. R2 may keep no x-amz-meta-* header,
// so an object without it is compared by ETag: a single PUT gives the MD5 of
// the bytes as its ETag. An object with a SHA-256 is never judged by ETag.
func sameBytes(o Object, body []byte, sha string) bool {
	if o.SHA256 != "" {
		return strings.EqualFold(o.SHA256, sha)
	}
	sum := md5.Sum(body)
	return strings.EqualFold(o.ETag, hex.EncodeToString(sum[:]))
}

// put sends body with the headers of spec 5.11. No Content-Encoding is set:
// the files are zstd data and a CDN must not decompress them.
func put(ctx context.Context, c *Client, key string, body []byte, contentType, cache string, stats *Stats) error {
	hdr := http.Header{}
	hdr.Set("Cache-Control", cache)
	hdr.Set("Content-Type", contentType)
	if err := c.Put(ctx, key, body, sumHex(body), hdr); err != nil {
		return err
	}
	stats.Files++
	stats.Bytes += int64(len(body))
	return nil
}

// deleteOld removes the objects that no uploaded manifest has named for longer
// than grace, and their rows. A failed DELETE keeps the row for the next run.
func deleteOld(ctx context.Context, st *store.Store, c *Client, grace time.Duration, now time.Time, stats *Stats) error {
	rows, err := st.UploadedFiles()
	if err != nil {
		return err
	}
	var old []string
	for p, r := range rows {
		if !r.UnlistedAt.IsZero() && r.UnlistedAt.Before(now.Add(-grace)) {
			old = append(old, p)
		}
	}
	sort.Strings(old)
	for _, p := range old {
		if err := c.Delete(ctx, p); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("upload: delete of an old file failed; the next run tries again", "path", p, "error", err)
			continue
		}
		if err := st.DeleteUploadedFile(p); err != nil {
			return err
		}
		stats.Deleted++
	}
	return nil
}
