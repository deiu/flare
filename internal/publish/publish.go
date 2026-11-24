// Package publish turns the store into static feed files: zstd JSON-lines
// snapshots and deltas per shard, and one Ed25519-signed manifest.
//
// Every file is written to a temp file in its folder, synced and renamed.
// manifest.json is written after all shard files, so a crash leaves the old
// manifest and every file it lists in place.
package publish

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/store"
)

// Test hooks, nil in production. beforeManifest runs right before
// manifest.json is written; afterManifest runs after its rename, before the
// publish state is saved.
var beforeManifest, afterManifest func() error

// ErrSeqBehindFeed means the run seq is not greater than the seq of the
// manifest.json already in the feed folder: the store is older than the feed,
// for example because pipeline.db was deleted or restored from a backup.
var ErrSeqBehindFeed = errors.New("publish: run seq is not after the published feed")

// ErrCleanup wraps a failure to delete unlisted files. The publish itself is
// complete when Publish returns it; the next run deletes the files left.
var ErrCleanup = errors.New("publish: cleanup failed")

// ErrShardDrop means a shard lost many records since the last publish, so
// Publish wrote nothing. The error is a *DropError that lists the shards.
var ErrShardDrop = errors.New("publish: shards lost many records")

// Drop is one shard that lost many records: Was is its count in the last
// manifest, Now its count in the store (0 when the shard has no records).
type Drop struct {
	Shard    string
	Was, Now int64
}

// Excused is a shard whose loss the drop check would refuse, but that records
// withdrawn upstream explain (R785): Was is its count in the last manifest,
// Now its count in the store, and Withdrawn the withdrawals since that
// manifest. The run reports it, so the owner sees the loss that went out.
type Excused struct {
	Shard               string
	Was, Now, Withdrawn int64
}

// DropError is the refusal of a publish because of shard drops (ruling R68).
type DropError struct {
	Drops []Drop
}

// Error names each shard as "<shard> <was> -> <now>", so the log line says
// which shard to look at and by how much it fell.
func (e *DropError) Error() string {
	parts := make([]string, len(e.Drops))
	for i, d := range e.Drops {
		parts[i] = fmt.Sprintf("%s %d -> %d", d.Shard, d.Was, d.Now)
	}
	return ErrShardDrop.Error() + ": " + strings.Join(parts, ", ")
}

// Unwrap lets callers match the refusal with errors.Is(err, ErrShardDrop).
func (e *DropError) Unwrap() error { return ErrShardDrop }

// A drop is a loss of more than dropMinRecords records and more than
// 1/dropMinShare of the last count. Both must hold: the count alone would
// refuse normal churn in a large shard, and the share alone would refuse a
// small shard that loses a few records.
const (
	dropMinRecords = 100
	dropMinShare   = 10
)

const (
	manifestName = "manifest.json"
	shardsDir    = "shards"
	tmpMarker    = ".tmp-"
)

// Fields are the signed manifest fields that the operator sets (feed hosting
// spec 5.1 to 5.3). The zero value gives a manifest in the old form: no
// expiry, no key announcement and no move.
type Fields struct {
	// ValidFor sets expires to now plus ValidFor. Zero or less sets none.
	ValidFor time.Duration
	// NextKey is the base64 public key that the manifest announces.
	NextKey string
	// MovedTo is the base URL that the manifest points to.
	MovedTo string
	// Retired lists shards that leave the feed. Publish does not list them,
	// skips them in the R68 drop check, drops their store rows with
	// DropShard after the manifest is in place, and removeUnlisted deletes
	// their files (spec 5.7, R383).
	Retired []string
	// Filters is the filter set that the manifest names (feed.FilterSet,
	// ruling R521). Empty sets none, as a pipeline before the field did.
	Filters string
}

// Publish writes the files for run seq to outDir and returns the new manifest.
// A shard with no snapshot gets one at seq. A shard with changes since its last
// publish gets one delta to seq. A shard gets a new snapshot when its deltas
// since the snapshot are more than half the snapshot size, or when the snapshot
// is older than retention. Deltas older than retention are dropped once the
// snapshot has passed them.
//
// The manifest lists every shard with records or changes, and every shard
// published before, so an emptied shard stays listed, except a retired shard
// (fields.Retired), which is never listed. seq must be greater than every
// saved LastPublishedSeq.
//
// After manifest.json is in place, Publish saves the publish state, drops the
// store rows of the retired shards, prunes the change log up to seq and
// writes the changelog row of seq and changes.atom (spec 5.8, R385), writes
// NOTICE.md with the source licenses (R420) and deletes unlisted snapshot and
// delta files. If one of those last three steps fails, Publish returns the
// manifest and an error that wraps ErrChangelog, ErrNotice or ErrCleanup (or
// more than one); the publish is complete.
//
// A reader whose seq has no listed delta that starts at it must download the
// snapshot.
//
// Each listed shard carries its record count. When a shard holds far fewer
// records than the manifest in outDir says it had (see Drop), Publish returns
// a *DropError and writes nothing, unless acceptDrops is set (ruling R68).
// Records that their source withdrew since that manifest do not count as
// lost (R785).
//
// fields sets the expires, next_key, moved_to and filters of the manifest.
func Publish(st *store.Store, outDir string, seq int64, key ed25519.PrivateKey, retention time.Duration, now time.Time, acceptDrops bool, fields Fields) (feed.Manifest, error) {
	m, _, err := PublishWithExcused(st, outDir, seq, key, retention, now, acceptDrops, fields)
	return m, err
}

// PublishWithExcused is Publish that also returns the shards whose loss the
// withdrawals upstream let through the drop check (R785). The run reports
// them; the other callers need only the manifest, so Publish keeps its
// signature. The drop check subtracts, per shard, the records withdrawn
// after the seq of the last manifest.
func PublishWithExcused(st *store.Store, outDir string, seq int64, key ed25519.PrivateKey, retention time.Duration, now time.Time, acceptDrops bool, fields Fields) (feed.Manifest, []Excused, error) {
	if len(key) != ed25519.PrivateKeySize {
		return feed.Manifest{}, nil, errors.New("publish: invalid private key")
	}
	prev, hasPrev, err := readManifest(outDir)
	if err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: %w", err)
	} else if hasPrev && seq <= prev.Seq {
		return feed.Manifest{}, nil, fmt.Errorf("%w: run seq %d, feed seq %d in %s", ErrSeqBehindFeed, seq, prev.Seq, outDir)
	}
	retired := make(map[string]bool, len(fields.Retired))
	for _, sh := range fields.Retired {
		retired[sh] = true
	}
	shards, err := listShards(st, retired)
	if err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: list shards: %w", err)
	}
	states := make(map[string]store.PublishState, len(shards))
	for _, shard := range shards {
		if shard == "" || shard == "." || shard == ".." || strings.ContainsAny(shard, `/\`) {
			return feed.Manifest{}, nil, fmt.Errorf("publish: invalid shard name %q", shard)
		}
		p, err := st.PublishState(shard)
		if err != nil {
			return feed.Manifest{}, nil, fmt.Errorf("publish: state of %s: %w", shard, err)
		}
		if p.LastPublishedSeq >= seq {
			return feed.Manifest{}, nil, fmt.Errorf("publish: seq %d is not after the published seq %d of %s", seq, p.LastPublishedSeq, shard)
		}
		states[shard] = p
	}
	counts, err := st.ShardCounts()
	if err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: count records: %w", err)
	}
	// The withdrawals after the last manifest stay in the store through a
	// refused run, so the next run still subtracts them (R785). With no
	// manifest there is nothing to compare with, and nothing to read.
	withdrawn := map[string]int64{}
	if hasPrev {
		if withdrawn, err = st.WithdrawnBetween(prev.Seq, seq); err != nil {
			return feed.Manifest{}, nil, fmt.Errorf("publish: count withdrawals: %w", err)
		}
	}
	// The check comes before the first folder or file, so a refused publish
	// leaves the feed folder exactly as the last publish left it.
	drops, excused := findDrops(prev, counts, withdrawn, retired)
	if len(drops) > 0 && !acceptDrops {
		return feed.Manifest{}, nil, &DropError{Drops: drops}
	}
	root := filepath.Join(outDir, shardsDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: %w", err)
	}
	m := feed.Manifest{Version: 1, Generated: now, Seq: seq, Shards: make(map[string]feed.ShardInfo, len(shards)),
		NextKey: fields.NextKey, MovedTo: fields.MovedTo, Filters: fields.Filters}
	if fields.ValidFor > 0 {
		m.Expires = now.Add(fields.ValidFor)
	}
	changes := make(map[string]shardChange)
	// The kev shard's last published seq before this run, for the changelog.
	kevFrom := states[feed.ShardKEV].LastPublishedSeq
	for _, shard := range shards {
		p, ch, err := publishShard(st, outDir, shard, states[shard], seq, retention, now)
		if err != nil {
			return feed.Manifest{}, nil, fmt.Errorf("publish: shard %s: %w", shard, err)
		}
		if ch.total() > 0 {
			changes[shard] = ch
		}
		states[shard] = p
		m.Shards[shard] = feed.ShardInfo{Seq: p.LastPublishedSeq, Snapshot: p.Snapshot, Deltas: p.Deltas, Records: counts[shard]}
	}
	if err := syncDir(root); err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: %w", err)
	}
	if beforeManifest != nil {
		if err := beforeManifest(); err != nil {
			return feed.Manifest{}, nil, err
		}
	}
	env, err := feed.SignManifest(m, key)
	if err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: sign manifest: %w", err)
	}
	if _, err := writeFile(outDir, manifestName, func(w io.Writer) (bool, error) {
		_, err := w.Write(env)
		return true, err
	}); err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: write manifest: %w", err)
	}
	if err := syncDir(outDir); err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: %w", err)
	}
	if afterManifest != nil {
		if err := afterManifest(); err != nil {
			return feed.Manifest{}, nil, fmt.Errorf("publish: after manifest: %w", err)
		}
	}
	for _, shard := range shards {
		if err := st.SetPublishState(shard, states[shard]); err != nil {
			return feed.Manifest{}, nil, fmt.Errorf("publish: save state of %s: %w", shard, err)
		}
	}
	// The manifest no longer names a retired shard, so its rows can go. A
	// crash before this point leaves them, and the next publish drops them
	// again; they never reach a reader, because listShards skips them.
	for _, sh := range fields.Retired {
		if err := st.DropShard(sh); err != nil {
			return feed.Manifest{}, nil, fmt.Errorf("publish: drop retired shard %s: %w", sh, err)
		}
	}
	// Every change up to seq is now in a listed snapshot or delta.
	if err := st.PruneChanges(seq); err != nil {
		return feed.Manifest{}, nil, fmt.Errorf("publish: prune changes: %w", err)
	}
	// The changelog comes after the manifest and the state, so a failure
	// here leaves a complete publish. A crash between the manifest and the
	// row leaves a seq with no entry, which R385 accepts. Cleanup still runs
	// when the changelog fails, and each failure keeps its own error.
	var errs []error
	if err := writeChangelog(st, outDir, seq, now, changes, kevFrom, key); err != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrChangelog, err))
	}
	// The notice of the source licenses comes after the manifest for the
	// same reason as the changelog: a failure must leave a complete publish
	// (R420).
	if err := writeNotice(outDir); err != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrNotice, err))
	}
	if err := removeUnlisted(outDir, m, retired); err != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrCleanup, err))
	}
	if len(errs) > 0 {
		return m, excused, errors.Join(errs...)
	}
	return m, excused, nil
}

// FeedSeq returns the seq of the manifest.json in outDir; ok is false when
// there is none. The signature is not checked: the seq only guards against
// publishing a lower one, and the signing key may have changed. A manifest
// that cannot be read is an error, so that it is not overwritten unseen.
func FeedSeq(outDir string) (seq int64, ok bool, err error) {
	m, ok, err := readManifest(outDir)
	return m.Seq, ok, err
}

// readManifest reads the manifest.json in outDir without the signature
// check, for the reasons FeedSeq gives. The drop check trusts it too: only
// the pipeline writes the feed folder.
func readManifest(outDir string) (m feed.Manifest, ok bool, err error) {
	path := filepath.Join(outDir, manifestName)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, false, nil
	}
	if err != nil {
		return m, false, err
	}
	m, err = ParseManifest(raw)
	if err != nil {
		return feed.Manifest{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	return m, true, nil
}

// ParseManifest reads the body of a manifest envelope without the signature
// check, for the reasons that FeedSeq gives. readManifest uses it, and so
// does the upload for the manifest that it reads from the bucket.
func ParseManifest(raw []byte) (feed.Manifest, error) {
	var env struct {
		Body string `json:"body"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return feed.Manifest{}, err
	}
	body, err := base64.StdEncoding.DecodeString(env.Body)
	if err != nil {
		return feed.Manifest{}, err
	}
	var m feed.Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return feed.Manifest{}, err
	}
	return m, nil
}

// FindDrops is findDrops with the shards that a feed retires left out (R68,
// R383). counts maps a shard to its record count now, and withdrawn to the
// records withdrawn upstream since prev (R785). The upload calls it with the
// manifest of the bucket as prev.
func FindDrops(prev feed.Manifest, counts, withdrawn map[string]int64, retired []string) ([]Drop, []Excused) {
	set := make(map[string]bool, len(retired))
	for _, sh := range retired {
		set[sh] = true
	}
	return findDrops(prev, counts, withdrawn, set)
}

// findDrops compares the counts of the last manifest with the store counts
// now and returns the drops and the excused losses, each sorted by shard. A
// retired shard is skipped. A shard with no count in prev (a new shard, or a
// manifest from before the count) is never a drop, because there is nothing
// to compare with.
//
// Only the part of a loss that withdrawals do not explain counts against the
// thresholds (R785): OSV marks a withdrawal itself, while a format change
// upstream drops records with no mark, and that is what the check is for. A
// loss that is a drop only before the subtraction is excused.
func findDrops(prev feed.Manifest, counts, withdrawn map[string]int64, retired map[string]bool) ([]Drop, []Excused) {
	var drops []Drop
	var excused []Excused
	isDrop := func(lost, was int64) bool { return lost > dropMinRecords && lost*dropMinShare > was }
	for shard, si := range prev.Shards {
		// A retired shard leaves on purpose, so its loss is no drop.
		if si.Records <= 0 || retired[shard] {
			continue
		}
		lost := si.Records - counts[shard]
		if !isDrop(lost, si.Records) {
			continue
		}
		if isDrop(lost-withdrawn[shard], si.Records) {
			drops = append(drops, Drop{Shard: shard, Was: si.Records, Now: counts[shard]})
		} else {
			excused = append(excused, Excused{Shard: shard, Was: si.Records, Now: counts[shard], Withdrawn: withdrawn[shard]})
		}
	}
	sort.Slice(drops, func(i, j int) bool { return drops[i].Shard < drops[j].Shard })
	sort.Slice(excused, func(i, j int) bool { return excused[i].Shard < excused[j].Shard })
	return drops, excused
}

// listShards returns the shards with records or changes, and the shards
// published before. An emptied shard stays listed, so readers learn of its
// deletes and its files stay valid if it gets records again. A retired shard
// is the exception: it is left out even when it has rows or a publish state.
func listShards(st *store.Store, retired map[string]bool) ([]string, error) {
	live, err := st.Shards()
	if err != nil {
		return nil, err
	}
	published, err := st.PublishedShards()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(live)+len(published))
	var out []string
	for _, sh := range append(live, published...) {
		if !seen[sh] && !retired[sh] {
			seen[sh] = true
			out = append(out, sh)
		}
	}
	sort.Strings(out)
	return out, nil
}

// publishShard writes the snapshot and delta files of one shard and returns
// its new publish state and what it changed at seq, for the changelog. It
// does not save the state. A first snapshot of an empty shard changes
// nothing, so it is not counted.
func publishShard(st *store.Store, outDir, shard string, p store.PublishState, seq int64, retention time.Duration, now time.Time) (store.PublishState, shardChange, error) {
	var ch shardChange
	dir := filepath.Join(outDir, shardsDir, shard)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return p, ch, err
	}
	if p.Snapshot.Path == "" {
		n, err := writeSnapshot(st, outDir, shard, seq, now, &p)
		if err != nil {
			return p, ch, err
		}
		p.LastPublishedSeq = seq
		if n > 0 {
			ch = shardChange{Snapshot: true, Records: n}
		}
	} else {
		d, c, ok, err := writeDelta(st, outDir, shard, p.LastPublishedSeq, seq, now)
		if err != nil {
			return p, ch, err
		}
		if ok {
			p.Deltas = append(p.Deltas, d)
			p.LastPublishedSeq = seq
			ch = c
		}
	}
	if needSnapshot(p, retention, now) {
		if p.Snapshot.Seq == p.LastPublishedSeq {
			// The listed snapshot already holds the state at this seq;
			// rewriting a file the old manifest lists is not crash safe.
			p.SnapshotCreated = now
		} else if err := snapshotAt(st, outDir, shard, p.LastPublishedSeq, now, &p); err != nil {
			return p, ch, err
		}
	}
	p.Deltas = keepDeltas(p.Deltas, p.Snapshot.Seq, retention, now)
	return p, ch, syncDir(dir)
}

// needSnapshot reports whether the deltas since the snapshot are more than
// half its size, or the snapshot is older than retention.
func needSnapshot(p store.PublishState, retention time.Duration, now time.Time) bool {
	var sum int64
	for _, d := range p.Deltas {
		if d.From >= p.Snapshot.Seq {
			sum += d.Size
		}
	}
	return 2*sum > p.Snapshot.Size || now.Sub(p.SnapshotCreated) > retention
}

// keepDeltas drops deltas that are older than retention and that end at or
// before the snapshot. Deltas past the snapshot are always kept.
func keepDeltas(deltas []feed.DeltaRef, snapSeq int64, retention time.Duration, now time.Time) []feed.DeltaRef {
	var out []feed.DeltaRef
	for _, d := range deltas {
		if d.To > snapSeq || now.Sub(d.Created) <= retention {
			out = append(out, d)
		}
	}
	return out
}

// writeSnapshot writes every current record of the shard as the snapshot at
// seq and records it in p. It returns the number of records written.
func writeSnapshot(st *store.Store, outDir, shard string, seq int64, now time.Time, p *store.PublishState) (int, error) {
	rel := snapshotPath(shard, seq)
	ref, n, err := writeEntries(outDir, rel, false, func(fn func(feed.Entry) error) error { return st.All(shard, fn) })
	if err != nil {
		return 0, err
	}
	p.Snapshot = feed.FileRef{Path: rel, SHA256: ref.sum, Size: ref.size, Seq: seq}
	p.SnapshotSeq = seq
	p.SnapshotCreated = now
	return n, nil
}

// snapshotAt makes the rule (c) snapshot at seq. If snapshot-<seq> is already
// on disk, an earlier publish wrote it at the same seq (its state was not
// saved), and an old manifest may list it; so Publish uses that file and does
// not rename over it. This relies on seq being unique per run, so that a file
// named for seq holds the data of seq: the store hands out each run seq once,
// and Publish refuses a seq that is not after the manifest (ErrSeqBehindFeed).
// Only a store restored to an older copy can repeat a seq above the manifest
// whose files a failed run left behind.
func snapshotAt(st *store.Store, outDir, shard string, seq int64, now time.Time, p *store.PublishState) error {
	rel := snapshotPath(shard, seq)
	f, err := os.Open(filepath.Join(outDir, filepath.FromSlash(rel)))
	if errors.Is(err, os.ErrNotExist) {
		_, err := writeSnapshot(st, outDir, shard, seq, now, p)
		return err
	}
	if err != nil {
		return err
	}
	defer f.Close()
	hc := &hashCounter{h: sha256.New()}
	if _, err := io.Copy(hc, f); err != nil {
		return err
	}
	p.Snapshot = feed.FileRef{Path: rel, SHA256: hex.EncodeToString(hc.h.Sum(nil)), Size: hc.n, Seq: seq}
	p.SnapshotSeq = seq
	p.SnapshotCreated = now
	return nil
}

func snapshotPath(shard string, seq int64) string {
	return path.Join(shardsDir, shard, fmt.Sprintf("snapshot-%d.jsonl.zst", seq))
}

// writeDelta writes the changes in (from, to] as one delta and counts its
// puts and deletes for the changelog. It reports false and writes nothing
// when there are no changes.
func writeDelta(st *store.Store, outDir, shard string, from, to int64, now time.Time) (feed.DeltaRef, shardChange, bool, error) {
	rel := path.Join(shardsDir, shard, fmt.Sprintf("delta-%d-%d.jsonl.zst", from, to))
	var ch shardChange
	ref, n, err := writeEntries(outDir, rel, true, func(fn func(feed.Entry) error) error {
		return st.Changes(shard, from, to, func(e feed.Entry) error {
			if e.Op == feed.OpDel {
				ch.Deletes++
			} else {
				ch.Puts++
			}
			return fn(e)
		})
	})
	if err != nil || n == 0 {
		return feed.DeltaRef{}, shardChange{}, false, err
	}
	return feed.DeltaRef{From: from, To: to, Path: rel, SHA256: ref.sum, Size: ref.size, Created: now}, ch, true, nil
}

type fileSum struct {
	sum  string
	size int64
}

// writeEntries streams the entries of iterate into the file rel under outDir
// and returns the number of entries. With skipEmpty and no entries, no file is
// written.
func writeEntries(outDir, rel string, skipEmpty bool, iterate func(func(feed.Entry) error) error) (fileSum, int, error) {
	n := 0
	sum, err := writeFile(filepath.Join(outDir, filepath.Dir(filepath.FromSlash(rel))), path.Base(rel),
		func(w io.Writer) (bool, error) {
			fw, err := feed.NewWriter(w)
			if err != nil {
				return false, err
			}
			err = iterate(func(e feed.Entry) error {
				n++
				return fw.Write(e)
			})
			if cerr := fw.Close(); err == nil {
				err = cerr
			}
			return n > 0 || !skipEmpty, err
		})
	return sum, n, err
}

// hashCounter hashes and counts the bytes written to it.
type hashCounter struct {
	h hash.Hash
	n int64
}

func (c *hashCounter) Write(b []byte) (int, error) {
	c.h.Write(b)
	c.n += int64(len(b))
	return len(b), nil
}

// writeFile writes name in dir through a temp file in dir: fill, sync, close,
// rename. When fill reports false, the temp file is removed and name is not
// touched. It returns the SHA-256 and size of the bytes fill wrote.
func writeFile(dir, name string, fill func(io.Writer) (bool, error)) (fileSum, error) {
	f, err := os.CreateTemp(dir, "."+name+tmpMarker+"*")
	if err != nil {
		return fileSum{}, err
	}
	tmp := f.Name()
	done := false
	defer func() {
		if !done {
			f.Close() // a second Close after a failed one is harmless
			os.Remove(tmp)
		}
	}()
	hc := &hashCounter{h: sha256.New()}
	keep, err := fill(io.MultiWriter(f, hc))
	if err != nil || !keep {
		return fileSum{}, err
	}
	if err := f.Chmod(0o644); err != nil {
		return fileSum{}, err
	}
	if err := f.Sync(); err != nil {
		return fileSum{}, err
	}
	if err := f.Close(); err != nil {
		return fileSum{}, err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		return fileSum{}, err
	}
	done = true
	return fileSum{sum: hex.EncodeToString(hc.h.Sum(nil)), size: hc.n}, nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	return err
}

// ownFile reports whether name in a shard folder is a snapshot, a delta or a
// temp file of one, so that removeUnlisted may delete it.
func ownFile(name string) bool {
	for _, pat := range []string{
		"snapshot-*.jsonl.zst", "delta-*.jsonl.zst",
		".snapshot-*.jsonl.zst" + tmpMarker + "*", ".delta-*.jsonl.zst" + tmpMarker + "*",
	} {
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
	}
	return false
}

// removeUnlisted deletes snapshot, delta and stale temp files under
// outDir/shards that m does not list, the empty folders of retired shards,
// and stale manifest, changes.atom and NOTICE.md temp files.
func removeUnlisted(outDir string, m feed.Manifest, retired map[string]bool) error {
	listed := make(map[string]bool)
	for _, si := range m.Shards {
		listed[si.Snapshot.Path] = true
		for _, d := range si.Deltas {
			listed[d.Path] = true
		}
	}
	root := filepath.Join(outDir, shardsDir)
	dirs, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, d.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, f := range files {
			rel := path.Join(shardsDir, d.Name(), f.Name())
			if !f.Type().IsRegular() || listed[rel] || !ownFile(f.Name()) {
				continue
			}
			if err := os.Remove(filepath.Join(root, d.Name(), f.Name())); err != nil {
				errs = append(errs, err)
			}
		}
		// A retired shard has no files left and no reason for a folder. Only
		// a retired shard's folder goes, and only when it is empty, so a
		// foreign file in it is never lost and never an error.
		if retired[d.Name()] {
			if left, err := os.ReadDir(filepath.Join(root, d.Name())); err == nil && len(left) == 0 {
				if err := os.Remove(filepath.Join(root, d.Name())); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	top, err := os.ReadDir(outDir)
	if err != nil {
		errs = append(errs, err)
	}
	for _, f := range top {
		if !f.Type().IsRegular() || !(strings.HasPrefix(f.Name(), "."+manifestName+tmpMarker) ||
			strings.HasPrefix(f.Name(), "."+atomName+tmpMarker) ||
			strings.HasPrefix(f.Name(), "."+noticeName+tmpMarker)) {
			continue
		}
		if err := os.Remove(filepath.Join(outDir, f.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
