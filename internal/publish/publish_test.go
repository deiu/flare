package publish

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/store"
)

var t0 = time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)

type env struct {
	t   *testing.T
	st  *store.Store
	out string
	pub ed25519.PublicKey
	key ed25519.PrivateKey
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	seed := sha256.Sum256([]byte("publish test key"))
	key := ed25519.NewKeyFromSeed(seed[:])
	return &env{t: t, st: st, out: filepath.Join(dir, "out"), pub: key.Public().(ed25519.PublicKey), key: key}
}

// noise returns incompressible text for id and n.
func noise(id string, n int) string {
	var b bytes.Buffer
	for i := 0; b.Len() < n; i++ {
		s := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", id, i)))
		b.WriteString(hex.EncodeToString(s[:]))
	}
	return b.String()[:n]
}

func vuln(id, summary string) feed.Entry {
	return feed.Entry{Op: feed.OpPut, ID: id, Vuln: &feed.Record{
		ID: id, Modified: t0, Kind: feed.KindVuln, Summary: summary,
		Severity: feed.Severity{Level: feed.SeverityUnknown},
	}}
}

func (e *env) begin() int64 {
	e.t.Helper()
	seq, err := e.st.BeginRun()
	if err != nil {
		e.t.Fatal(err)
	}
	return seq
}

func (e *env) put(shard, id, summary string, seq int64) {
	e.t.Helper()
	if _, err := e.st.Put("osv", shard, vuln(id, summary), seq); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) del(shard, id string, seq int64) {
	e.t.Helper()
	if ok, err := e.st.Delete("osv", shard, id, seq); err != nil || !ok {
		e.t.Fatalf("delete %s: ok=%v err=%v", id, ok, err)
	}
}

func (e *env) publish(seq int64, retention time.Duration, now time.Time) feed.Manifest {
	e.t.Helper()
	m, err := Publish(e.st, e.out, seq, e.key, retention, now, false, Fields{})
	if err != nil {
		e.t.Fatalf("publish seq %d: %v", seq, err)
	}
	e.checkDisk(m)
	return m
}

// checkDisk verifies manifest.json against the public key, compares it to m
// and checks the SHA-256 and size of every listed file.
func (e *env) checkDisk(m feed.Manifest) {
	e.t.Helper()
	got := e.readManifest()
	if !reflect.DeepEqual(normalize(e.t, got), normalize(e.t, m)) {
		e.t.Fatalf("manifest on disk differs from returned manifest:\n%+v\n%+v", got, m)
	}
	e.checkFiles(got)
}

func (e *env) readManifest() feed.Manifest {
	e.t.Helper()
	raw, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil {
		e.t.Fatal(err)
	}
	m, err := feed.VerifyManifest(raw, e.pub)
	if err != nil {
		e.t.Fatalf("verify manifest: %v", err)
	}
	return m
}

func (e *env) checkFiles(m feed.Manifest) {
	e.t.Helper()
	for shard, si := range m.Shards {
		e.checkFile(shard, si.Snapshot.Path, si.Snapshot.SHA256, si.Snapshot.Size)
		for _, d := range si.Deltas {
			e.checkFile(shard, d.Path, d.SHA256, d.Size)
		}
	}
}

func (e *env) checkFile(shard, path, sum string, size int64) {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.out, filepath.FromSlash(path)))
	if err != nil {
		e.t.Fatalf("shard %s: %v", shard, err)
	}
	s := sha256.Sum256(data)
	if hex.EncodeToString(s[:]) != sum || int64(len(data)) != size {
		e.t.Fatalf("shard %s file %s: sha/size mismatch (size %d, want %d)", shard, path, len(data), size)
	}
}

// normalize drops monotonic clock readings so DeepEqual compares wall times.
func normalize(t *testing.T, m feed.Manifest) feed.Manifest {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out feed.Manifest
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// checkInvariant asserts that a reader at Snapshot.Seq can reach ShardInfo.Seq.
func checkInvariant(t *testing.T, m feed.Manifest) {
	t.Helper()
	for shard, si := range m.Shards {
		if si.Snapshot.Seq > si.Seq {
			t.Fatalf("shard %s: snapshot seq %d > shard seq %d", shard, si.Snapshot.Seq, si.Seq)
		}
		for i := 1; i < len(si.Deltas); i++ {
			if si.Deltas[i].From != si.Deltas[i-1].To {
				t.Fatalf("shard %s: broken chain at %d: %+v", shard, i, si.Deltas)
			}
		}
		if _, err := chainFrom(si, si.Snapshot.Seq); err != nil {
			t.Fatalf("shard %s: %v", shard, err)
		}
	}
}

// chainFrom returns the deltas that take a reader from seq to si.Seq.
func chainFrom(si feed.ShardInfo, seq int64) ([]feed.DeltaRef, error) {
	var out []feed.DeltaRef
	for seq != si.Seq {
		found := false
		for _, d := range si.Deltas {
			if d.From == seq {
				out = append(out, d)
				seq = d.To
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("no delta from seq %d to reach %d: %+v", seq, si.Seq, si.Deltas)
		}
	}
	return out, nil
}

func entryJSON(t *testing.T, e feed.Entry) string {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func applyFile(t *testing.T, data []byte, set map[string]string) {
	t.Helper()
	err := feed.ReadEntries(bytes.NewReader(data), func(e feed.Entry) error {
		switch e.Op {
		case feed.OpPut:
			set[e.ID] = entryJSON(t, e)
		case feed.OpDel:
			delete(set, e.ID)
		default:
			return fmt.Errorf("bad op %q", e.Op)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (e *env) readFile(path string) []byte {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.out, filepath.FromSlash(path)))
	if err != nil {
		e.t.Fatal(err)
	}
	return data
}

// replay applies the snapshot then the chained deltas of a shard.
func (e *env) replay(si feed.ShardInfo) map[string]string {
	e.t.Helper()
	set := map[string]string{}
	applyFile(e.t, e.readFile(si.Snapshot.Path), set)
	chain, err := chainFrom(si, si.Snapshot.Seq)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, d := range chain {
		applyFile(e.t, e.readFile(d.Path), set)
	}
	return set
}

func (e *env) current(shard string) map[string]string {
	e.t.Helper()
	set := map[string]string{}
	err := e.st.All(shard, func(x feed.Entry) error { set[x.ID] = entryJSON(e.t, x); return nil })
	if err != nil {
		e.t.Fatal(err)
	}
	return set
}

func shardFiles(t *testing.T, out, shard string) []string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(out, "shards", shard))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range ents {
		names = append(names, d.Name())
	}
	return names
}

func TestPublishFirstRun(t *testing.T) {
	e := newEnv(t)
	seq := e.begin()
	e.put("npm", "GHSA-1", "one", seq)
	e.put("npm", "GHSA-2", "two", seq)
	e.put("pypi", "PYSEC-1", "three", seq)
	m := e.publish(seq, time.Hour, t0)
	if m.Version != 1 || m.Seq != seq || !m.Generated.Equal(t0) {
		t.Fatalf("manifest header = %d %d %v", m.Version, m.Seq, m.Generated)
	}
	if len(m.Shards) != 2 {
		t.Fatalf("shards = %d, want 2", len(m.Shards))
	}
	for _, shard := range []string{"npm", "pypi"} {
		si, ok := m.Shards[shard]
		if !ok {
			t.Fatalf("missing shard %s", shard)
		}
		want := fmt.Sprintf("shards/%s/snapshot-%d.jsonl.zst", shard, seq)
		if si.Seq != seq || si.Snapshot.Seq != seq || si.Snapshot.Path != want || len(si.Deltas) != 0 {
			t.Fatalf("shard %s = %+v", shard, si)
		}
		if got := e.replay(si); !reflect.DeepEqual(got, e.current(shard)) {
			t.Fatalf("shard %s content = %v", shard, got)
		}
		if names := shardFiles(t, e.out, shard); len(names) != 1 {
			t.Fatalf("shard %s files = %v", shard, names)
		}
		p, err := e.st.PublishState(shard)
		if err != nil || p.SnapshotSeq != seq || p.LastPublishedSeq != seq || p.Snapshot != si.Snapshot {
			t.Fatalf("publish state %s = %+v, %v", shard, p, err)
		}
	}
	info, err := os.Stat(filepath.Join(e.out, "manifest.json"))
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("manifest mode = %v, %v", info.Mode(), err)
	}
}

func TestPublishDeltaOnlyForChangedShards(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", noise("A-1", 2000), s1)
	e.put("b", "B-1", noise("B-1", 2000), s1)
	e.publish(s1, time.Hour, t0)

	s2 := e.begin()
	e.put("a", "A-1", "changed", s2)
	m := e.publish(s2, time.Hour, t0.Add(time.Minute))
	a, b := m.Shards["a"], m.Shards["b"]
	if len(a.Deltas) != 1 || a.Deltas[0].From != s1 || a.Deltas[0].To != s2 || a.Seq != s2 {
		t.Fatalf("shard a = %+v", a)
	}
	if want := fmt.Sprintf("shards/a/delta-%d-%d.jsonl.zst", s1, s2); a.Deltas[0].Path != want {
		t.Fatalf("delta path = %s, want %s", a.Deltas[0].Path, want)
	}
	if !a.Deltas[0].Created.Equal(t0.Add(time.Minute)) {
		t.Fatalf("delta created = %v", a.Deltas[0].Created)
	}
	if len(b.Deltas) != 0 || b.Seq != s1 || b.Snapshot.Seq != s1 {
		t.Fatalf("shard b = %+v", b)
	}
	if m.Seq != s2 {
		t.Fatalf("manifest seq = %d", m.Seq)
	}
	checkInvariant(t, m)
	if got := e.replay(a); !reflect.DeepEqual(got, e.current("a")) {
		t.Fatalf("shard a content = %v", got)
	}
}

func TestPublishDeltaChain(t *testing.T) {
	e := newEnv(t)
	var m feed.Manifest
	for run := 0; run < 5; run++ {
		seq := e.begin()
		for _, shard := range []string{"a", "b"} {
			for i := 0; i < 20; i++ {
				e.put(shard, fmt.Sprintf("%s-%d", shard, i), noise(fmt.Sprintf("%s-%d-%d", shard, i, run), 300), seq)
			}
		}
		m = e.publish(seq, 24*time.Hour, t0.Add(time.Duration(run)*time.Minute))
		checkInvariant(t, m)
	}
	for _, shard := range []string{"a", "b"} {
		si := m.Shards[shard]
		if len(si.Deltas) != 4 {
			t.Fatalf("shard %s deltas = %d, want 4", shard, len(si.Deltas))
		}
		for i := 1; i < len(si.Deltas); i++ {
			if si.Deltas[i].From != si.Deltas[i-1].To {
				t.Fatalf("shard %s chain broken: %+v", shard, si.Deltas)
			}
		}
		if si.Deltas[len(si.Deltas)-1].To != si.Seq || si.Seq != m.Seq {
			t.Fatalf("shard %s chain does not end at %d: %+v", shard, si.Seq, si.Deltas)
		}
		if got := e.replay(si); !reflect.DeepEqual(got, e.current(shard)) {
			t.Fatalf("shard %s content differs", shard)
		}
	}
}

func TestPublishSnapshotRule(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "small", s1)
	m := e.publish(s1, 24*time.Hour, t0)
	first := m.Shards["a"].Snapshot

	s2 := e.begin()
	for i := 0; i < 10; i++ {
		e.put("a", fmt.Sprintf("A-%d", i), noise(fmt.Sprintf("big-%d", i), 1000), s2)
	}
	m = e.publish(s2, 24*time.Hour, t0.Add(time.Minute))
	si := m.Shards["a"]
	if len(si.Deltas) != 1 || si.Deltas[0].Size*2 <= first.Size {
		t.Fatalf("expected one large delta: %+v (first snapshot size %d)", si.Deltas, first.Size)
	}
	if si.Snapshot.Seq != s2 || si.Seq != s2 {
		t.Fatalf("large delta did not trigger a snapshot: %+v", si)
	}
	if si.Deltas[0].From != s1 || si.Deltas[0].To != s2 {
		t.Fatalf("delta = %+v", si.Deltas[0])
	}
	checkInvariant(t, m)

	s3 := e.begin()
	e.put("a", "A-0", "tiny", s3)
	m = e.publish(s3, 24*time.Hour, t0.Add(2*time.Minute))
	si = m.Shards["a"]
	if si.Snapshot.Seq != s2 || si.Seq != s3 || len(si.Deltas) != 2 {
		t.Fatalf("small delta should not snapshot: %+v", si)
	}
	if si.Deltas[1].From != si.Deltas[0].To || si.Deltas[1].To != s3 {
		t.Fatalf("chain broken: %+v", si.Deltas)
	}
	checkInvariant(t, m)
	if got := e.replay(si); !reflect.DeepEqual(got, e.current("a")) {
		t.Fatal("content differs")
	}
	if _, err := os.Stat(filepath.Join(e.out, filepath.FromSlash(first.Path))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old snapshot still on disk: %v", err)
	}
}

func TestPublishRetention(t *testing.T) {
	e := newEnv(t)
	ret := time.Hour
	s1 := e.begin()
	for i := 0; i < 20; i++ {
		e.put("a", fmt.Sprintf("A-%d", i), noise(fmt.Sprintf("A-%d", i), 500), s1)
	}
	e.put("b", "B-1", noise("B-1", 500), s1)
	m := e.publish(s1, ret, t0)
	checkInvariant(t, m)

	s2 := e.begin()
	e.put("a", "A-0", "changed", s2)
	m = e.publish(s2, ret, t0.Add(time.Minute))
	checkInvariant(t, m)
	a := m.Shards["a"]
	if a.Snapshot.Seq != s1 || len(a.Deltas) != 1 {
		t.Fatalf("after change: %+v", a)
	}
	delta := a.Deltas[0]

	// Quiet runs: the snapshot ages out at t0+1h, the delta at t0+1h+1m.
	var seq int64
	for _, at := range []time.Duration{30 * time.Minute, 61 * time.Minute, 90 * time.Minute, 3 * time.Hour} {
		seq = e.begin()
		m = e.publish(seq, ret, t0.Add(at))
		checkInvariant(t, m)
		if m.Shards["a"].Seq != s2 || m.Shards["b"].Seq != s1 {
			t.Fatalf("at %v: shard seqs changed: %+v", at, m.Shards)
		}
		if got := e.replay(m.Shards["a"]); !reflect.DeepEqual(got, e.current("a")) {
			t.Fatalf("at %v: content differs", at)
		}
		if at == 61*time.Minute {
			a = m.Shards["a"]
			if a.Snapshot.Seq != s2 || len(a.Deltas) != 1 {
				t.Fatalf("at %v: want new snapshot at %d and the young delta kept: %+v", at, s2, a)
			}
		}
	}
	a = m.Shards["a"]
	if a.Snapshot.Seq != s2 || len(a.Deltas) != 0 {
		t.Fatalf("old delta still listed: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(e.out, filepath.FromSlash(delta.Path))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old delta still on disk: %v", err)
	}
	if names := shardFiles(t, e.out, "a"); len(names) != 1 {
		t.Fatalf("shard a files = %v", names)
	}
	if b := m.Shards["b"]; b.Snapshot.Seq != s1 || b.Seq != s1 {
		t.Fatalf("shard b = %+v", b)
	}
}

func TestPublishCrashKeepsOldManifest(t *testing.T) {
	t.Cleanup(func() { beforeManifest = nil })
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", noise("A-1", 500), s1)
	e.put("b", "B-1", noise("B-1", 500), s1)
	old := e.publish(s1, time.Hour, t0)
	oldRaw, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}

	s2 := e.begin()
	for i := 0; i < 10; i++ {
		e.put("a", fmt.Sprintf("A-%d", i), noise(fmt.Sprintf("x-%d", i), 1000), s2)
	}
	e.del("b", "B-1", s2)
	boom := errors.New("boom")
	beforeManifest = func() error { return boom }
	if _, err := Publish(e.st, e.out, s2, e.key, time.Hour, t0.Add(2*time.Hour), false, Fields{}); !errors.Is(err, boom) {
		t.Fatalf("publish err = %v, want boom", err)
	}
	raw, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil || !bytes.Equal(raw, oldRaw) {
		t.Fatalf("manifest changed: %v", err)
	}
	e.checkFiles(e.readManifest())
	for _, shard := range []string{"a", "b"} {
		p, err := e.st.PublishState(shard)
		if err != nil || p.LastPublishedSeq != s1 || p.Snapshot != old.Shards[shard].Snapshot {
			t.Fatalf("publish state %s moved: %+v, %v", shard, p, err)
		}
	}

	// The next run publishes everything from the old state.
	beforeManifest = nil
	s3 := e.begin()
	m := e.publish(s3, time.Hour, t0.Add(3*time.Hour))
	checkInvariant(t, m)
	for _, shard := range []string{"a", "b"} {
		if got := e.replay(m.Shards[shard]); !reflect.DeepEqual(got, e.current(shard)) {
			t.Fatalf("shard %s content differs", shard)
		}
	}
}

func TestPublishReadBack(t *testing.T) {
	e := newEnv(t)
	ret := 24 * time.Hour
	steps := []func(seq int64){
		func(seq int64) {
			for i := 0; i < 30; i++ {
				e.put("a", fmt.Sprintf("A-%02d", i), noise(fmt.Sprintf("A-%d", i), 400), seq)
			}
		},
		func(seq int64) {
			e.put("a", "A-00", "updated", seq)
			e.put("a", "A-99", "new", seq)
			e.del("a", "A-05", seq)
		},
		func(seq int64) {
			e.put("a", "A-05", "back", seq)
			e.del("a", "A-99", seq)
			e.del("a", "A-10", seq)
		},
		func(seq int64) {
			e.put("a", "A-50", "added then removed", seq)
			e.del("a", "A-50", seq)
			e.put("a", "A-11", "updated again", seq)
		},
	}
	for i, step := range steps {
		seq := e.begin()
		step(seq)
		m := e.publish(seq, ret, t0.Add(time.Duration(i)*time.Minute))
		checkInvariant(t, m)
		si := m.Shards["a"]
		if got, want := e.replay(si), e.current("a"); !reflect.DeepEqual(got, want) {
			t.Fatalf("run %d: replay has %d entries, store has %d", i, len(got), len(want))
		}
	}
}

func TestPublishReaderAtOldSnapshotCatchesUp(t *testing.T) {
	e := newEnv(t)
	ret := 24 * time.Hour
	s1 := e.begin()
	for i := 0; i < 5; i++ {
		e.put("a", fmt.Sprintf("A-%d", i), noise(fmt.Sprintf("A-%d", i), 300), s1)
	}
	m := e.publish(s1, ret, t0)
	first := m.Shards["a"].Snapshot
	held := e.readFile(first.Path)

	var seq int64
	for run := 0; run < 3; run++ {
		seq = e.begin()
		for i := 0; i < 5; i++ {
			e.put("a", fmt.Sprintf("A-%d", i), noise(fmt.Sprintf("A-%d-%d", i, run), 300), seq)
		}
		e.del("a", fmt.Sprintf("A-%d", run), seq)
		m = e.publish(seq, ret, t0.Add(time.Duration(run+1)*time.Hour))
		checkInvariant(t, m)
	}
	si := m.Shards["a"]
	if si.Seq != seq {
		t.Fatalf("shard seq = %d, want %d", si.Seq, seq)
	}
	if si.Snapshot.Seq == first.Seq {
		t.Fatalf("expected the 50%% rule to move the snapshot past %d", first.Seq)
	}
	chain, err := chainFrom(si, first.Seq)
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]string{}
	applyFile(t, held, set)
	for _, d := range chain {
		applyFile(t, e.readFile(d.Path), set)
	}
	if !reflect.DeepEqual(set, e.current("a")) {
		t.Fatalf("reader at %d ends with %d entries, store has %d", first.Seq, len(set), len(e.current("a")))
	}
}

func TestPublishCleansOnlyOwnFiles(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.publish(s1, time.Hour, t0)
	dir := filepath.Join(e.out, "shards", "a")
	keep := []string{"README", "snapshot-x.json", "notes.jsonl.zst"}
	drop := []string{"snapshot-99.jsonl.zst", "delta-1-99.jsonl.zst", ".delta-1-2.jsonl.zst.tmp-123"}
	for _, name := range append(append([]string{}, keep...), drop...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s2 := e.begin()
	e.publish(s2, time.Hour, t0.Add(time.Minute))
	for _, name := range keep {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s removed: %v", name, err)
		}
	}
	for _, name := range drop {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s not removed: %v", name, err)
		}
	}
}

func TestPublishPrunesChanges(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.put("b", "B-1", "one", s1)
	e.publish(s1, time.Hour, t0)
	s2 := e.begin()
	e.put("a", "A-1", "two", s2)
	e.publish(s2, time.Hour, t0.Add(time.Minute))
	n := 0
	if err := e.st.Changes("a", 0, s2, func(feed.Entry) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("changes left after publish = %d", n)
	}
}

func TestPublishEmptyShardSnapshot(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.publish(s1, time.Hour, t0)
	s2 := e.begin()
	e.del("a", "A-1", s2)
	// The delete is in a delta, and the old snapshot ages out in the same run.
	m := e.publish(s2, time.Hour, t0.Add(2*time.Hour))
	checkInvariant(t, m)
	si := m.Shards["a"]
	if si.Snapshot.Seq != s2 || si.Seq != s2 {
		t.Fatalf("shard a = %+v", si)
	}
	if got := e.replay(si); len(got) != 0 {
		t.Fatalf("empty shard replays to %v", got)
	}
}

func TestPublishShardRevival(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.put("a", "A-2", "two", s1)
	e.put("b", "B-1", "one", s1)
	e.publish(s1, time.Hour, t0)

	// Run 2 deletes every record of a: the manifest lists a delta of dels.
	s2 := e.begin()
	e.del("a", "A-1", s2)
	e.del("a", "A-2", s2)
	m := e.publish(s2, time.Hour, t0.Add(time.Minute))
	checkInvariant(t, m)
	a, ok := m.Shards["a"]
	if !ok || a.Seq != s2 {
		t.Fatalf("emptied shard a = %+v, listed %v", a, ok)
	}
	var last *feed.DeltaRef
	for i := range a.Deltas {
		if a.Deltas[i].To == s2 {
			last = &a.Deltas[i]
		}
	}
	if last == nil || last.From != s1 {
		t.Fatalf("no delta %d-%d: %+v", s1, s2, a.Deltas)
	}
	n := 0
	err := feed.ReadEntries(bytes.NewReader(e.readFile(last.Path)), func(x feed.Entry) error {
		n++
		if x.Op != feed.OpDel {
			return fmt.Errorf("entry %s has op %q, want del", x.ID, x.Op)
		}
		return nil
	})
	if err != nil || n != 2 {
		t.Fatalf("delete delta: %d entries, %v", n, err)
	}

	// Run 3 is quiet: the change log is pruned and a has no records, but a
	// stays listed.
	s3 := e.begin()
	m = e.publish(s3, time.Hour, t0.Add(2*time.Minute))
	checkInvariant(t, m)
	if a, ok := m.Shards["a"]; !ok || a.Seq != s2 || len(e.replay(a)) != 0 {
		t.Fatalf("quiet emptied shard a = %+v, listed %v", a, ok)
	}

	// Run 4 revives a: rule (b) adds a delta and every listed file exists.
	s4 := e.begin()
	e.put("a", "A-3", "three", s4)
	m = e.publish(s4, time.Hour, t0.Add(3*time.Minute))
	checkInvariant(t, m)
	a = m.Shards["a"]
	if a.Seq != s4 || len(a.Deltas) == 0 || a.Deltas[len(a.Deltas)-1].From != s2 {
		t.Fatalf("revived shard a = %+v", a)
	}
	if got := e.replay(a); !reflect.DeepEqual(got, e.current("a")) {
		t.Fatalf("revived shard a content = %v", got)
	}
}

func statFile(t *testing.T, out, rel string) os.FileInfo {
	t.Helper()
	fi, err := os.Stat(filepath.Join(out, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

func TestPublishFailAfterManifest(t *testing.T) {
	t.Cleanup(func() { beforeManifest, afterManifest = nil, nil })
	e := newEnv(t)
	s1 := e.begin()
	for i := 0; i < 20; i++ {
		e.put("a", fmt.Sprintf("A-%d", i), noise(fmt.Sprintf("A-%d", i), 500), s1)
	}
	e.put("b", "B-1", noise("B-1", 500), s1)
	e.publish(s1, time.Hour, t0)

	// Run 2 fails after the manifest rename: the state is not saved.
	s2 := e.begin()
	e.put("a", "A-0", "changed", s2)
	boom := errors.New("state fail")
	afterManifest = func() error { return boom }
	if _, err := Publish(e.st, e.out, s2, e.key, time.Hour, t0.Add(time.Minute), false, Fields{}); !errors.Is(err, boom) {
		t.Fatalf("publish err = %v, want state fail", err)
	}
	afterManifest = nil
	m2 := e.readManifest()
	e.checkFiles(m2)
	checkInvariant(t, m2)
	if m2.Seq != s2 || m2.Shards["a"].Seq != s2 {
		t.Fatalf("manifest 2 = %+v", m2)
	}
	if p, _ := e.st.PublishState("a"); p.LastPublishedSeq != s1 {
		t.Fatalf("state of a saved: %+v", p)
	}
	raw2, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}

	// Run 3 crashes before the manifest: manifest 2 stays valid.
	s3 := e.begin()
	e.put("b", "B-2", "new", s3)
	beforeManifest = func() error { return boom }
	if _, err := Publish(e.st, e.out, s3, e.key, time.Hour, t0.Add(2*time.Minute), false, Fields{}); !errors.Is(err, boom) {
		t.Fatalf("publish err = %v, want boom", err)
	}
	beforeManifest = nil
	if raw, _ := os.ReadFile(filepath.Join(e.out, "manifest.json")); !bytes.Equal(raw, raw2) {
		t.Fatal("manifest 2 changed")
	}
	e.checkFiles(e.readManifest())

	// Run 4 succeeds and publishes every change since the saved state.
	s4 := e.begin()
	e.put("a", "A-1", "changed too", s4)
	m := e.publish(s4, time.Hour, t0.Add(3*time.Minute))
	checkInvariant(t, m)
	for _, sh := range []string{"a", "b"} {
		if si := m.Shards[sh]; si.Seq != s4 {
			t.Fatalf("shard %s seq = %d, want %d", sh, si.Seq, s4)
		}
		if got := e.replay(m.Shards[sh]); !reflect.DeepEqual(got, e.current(sh)) {
			t.Fatalf("shard %s content differs", sh)
		}
	}
}

func TestPublishReusesExistingSnapshot(t *testing.T) {
	t.Cleanup(func() { afterManifest = nil })
	e := newEnv(t)
	s1 := e.begin()
	for i := 0; i < 20; i++ {
		e.put("b", fmt.Sprintf("B-%d", i), noise(fmt.Sprintf("B-%d", i), 500), s1)
	}
	e.publish(s1, time.Hour, t0)
	s2 := e.begin()
	e.put("b", "B-0", "changed", s2)
	e.publish(s2, time.Hour, t0.Add(time.Minute))

	// Run 3: the snapshot ages out, so rule (c) writes snapshot-2, and the
	// state is not saved.
	s3 := e.begin()
	afterManifest = func() error { return errors.New("state fail") }
	if _, err := Publish(e.st, e.out, s3, e.key, time.Hour, t0.Add(61*time.Minute), false, Fields{}); err == nil {
		t.Fatal("want error")
	}
	afterManifest = nil
	m3 := e.readManifest()
	snap := m3.Shards["b"].Snapshot
	if snap.Seq != s2 {
		t.Fatalf("manifest 3 snapshot = %+v", snap)
	}
	before := statFile(t, e.out, snap.Path)

	// Run 4: rule (c) fires again for the same target. The listed file
	// must not be replaced.
	s4 := e.begin()
	m := e.publish(s4, time.Hour, t0.Add(62*time.Minute))
	checkInvariant(t, m)
	if got := m.Shards["b"].Snapshot; got != snap {
		t.Fatalf("snapshot = %+v, want %+v", got, snap)
	}
	if !os.SameFile(before, statFile(t, e.out, snap.Path)) {
		t.Fatal("existing snapshot file was replaced")
	}
	if got := e.replay(m.Shards["b"]); !reflect.DeepEqual(got, e.current("b")) {
		t.Fatal("content differs")
	}
}

func TestPublishRefreshesSnapshotCreated(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	for i := 0; i < 20; i++ {
		e.put("a", fmt.Sprintf("A-%d", i), noise(fmt.Sprintf("A-%d", i), 500), s1)
	}
	m := e.publish(s1, time.Hour, t0)
	snap := m.Shards["a"].Snapshot
	before := statFile(t, e.out, snap.Path)

	// A quiet run after retention: the snapshot is current, so only its
	// creation time moves.
	s2 := e.begin()
	at := t0.Add(2 * time.Hour)
	m = e.publish(s2, time.Hour, at)
	if got := m.Shards["a"].Snapshot; got != snap {
		t.Fatalf("snapshot = %+v, want %+v", got, snap)
	}
	if !os.SameFile(before, statFile(t, e.out, snap.Path)) {
		t.Fatal("current snapshot file was rewritten")
	}
	p, err := e.st.PublishState("a")
	if err != nil || !p.SnapshotCreated.Equal(at) {
		t.Fatalf("SnapshotCreated = %v, want %v (%v)", p.SnapshotCreated, at, err)
	}

	// A small change soon after: the refreshed snapshot is young, so no new
	// snapshot.
	s3 := e.begin()
	e.put("a", "A-0", "changed", s3)
	m = e.publish(s3, time.Hour, at.Add(time.Minute))
	checkInvariant(t, m)
	if si := m.Shards["a"]; si.Snapshot.Seq != s1 || si.Seq != s3 || len(si.Deltas) != 1 {
		t.Fatalf("shard a = %+v", si)
	}
}

func TestNeedSnapshotBoundary(t *testing.T) {
	p := store.PublishState{
		Snapshot:        feed.FileRef{Seq: 5, Size: 100},
		SnapshotCreated: t0,
		Deltas: []feed.DeltaRef{
			{From: 3, To: 5, Size: 1000}, // before the snapshot: not counted
			{From: 5, To: 6, Size: 20},
			{From: 6, To: 7, Size: 30},
		},
	}
	if needSnapshot(p, time.Hour, t0.Add(time.Hour)) {
		t.Fatal("exactly 50% and exactly retention must not trigger")
	}
	p.Deltas[2].Size = 31
	if !needSnapshot(p, time.Hour, t0) {
		t.Fatal("over 50% must trigger")
	}
	p.Deltas[2].Size = 30
	if !needSnapshot(p, time.Hour, t0.Add(time.Hour+time.Nanosecond)) {
		t.Fatal("older than retention must trigger")
	}
}

func TestPublishRejectsOldSeq(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	s2 := e.begin()
	e.put("b", "B-1", "one", s2)
	e.publish(s2, time.Hour, t0)
	before, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, seq := range []int64{s1, s2} {
		if _, err := Publish(e.st, e.out, seq, e.key, time.Hour, t0.Add(time.Minute), false, Fields{}); err == nil {
			t.Fatalf("publish at seq %d after %d: want error", seq, s2)
		}
	}
	if after, _ := os.ReadFile(filepath.Join(e.out, "manifest.json")); !bytes.Equal(before, after) {
		t.Fatal("manifest changed")
	}
	s3 := e.begin()
	e.publish(s3, time.Hour, t0.Add(time.Minute))
}

func TestPublishCleanupError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.put("b", "B-1", "one", s1)
	e.publish(s1, time.Hour, t0)
	// A folder that no shard writes to, with a stale file that cannot be
	// deleted.
	dir := filepath.Join(e.out, "shards", "old")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "snapshot-99.jsonl.zst"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	s2 := e.begin()
	e.put("a", "A-1", "changed", s2)
	m, err := Publish(e.st, e.out, s2, e.key, time.Hour, t0.Add(time.Minute), false, Fields{})
	if !errors.Is(err, ErrCleanup) {
		t.Fatalf("err = %v, want ErrCleanup", err)
	}
	if m.Seq != s2 {
		t.Fatalf("manifest seq = %d, want %d", m.Seq, s2)
	}
	e.checkDisk(m)
	if p, _ := e.st.PublishState("a"); p.LastPublishedSeq != s2 {
		t.Fatalf("state not saved: %+v", p)
	}
}

// A store that is behind the feed (pipeline.db deleted, feed folder kept)
// must not publish a lower seq: engines with rollback protection would stop
// updating.
func TestPublishRefusesSeqNotAfterFeed(t *testing.T) {
	e := newEnv(t)
	var s int64
	for range 3 {
		s = e.begin()
	}
	e.put("a", "A-1", "x", s)
	e.publish(s, time.Hour, t0)
	before, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}

	fresh, err := store.Open(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	for _, want := range []int64{1, 2, 3} {
		seq, err := fresh.BeginRun()
		if err != nil || seq != want {
			t.Fatalf("seq %d err %v", seq, err)
		}
		_, err = Publish(fresh, e.out, seq, e.key, time.Hour, t0, false, Fields{})
		if !errors.Is(err, ErrSeqBehindFeed) || !strings.Contains(err.Error(), "seq 3") {
			t.Fatalf("seq %d: err = %v, want ErrSeqBehindFeed", seq, err)
		}
	}
	after, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("manifest changed (err %v)", err)
	}
	if got, ok, err := FeedSeq(e.out); err != nil || !ok || got != s {
		t.Fatalf("FeedSeq = %d %v %v", got, ok, err)
	}
}

// A manifest.json that cannot be read is refused rather than overwritten:
// the publisher writes it atomically, so a damaged one needs a person to look.
func TestPublishRefusesUnreadableManifest(t *testing.T) {
	e := newEnv(t)
	s := e.begin()
	e.put("a", "A-1", "x", s)
	if err := os.MkdirAll(e.out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.out, "manifest.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Publish(e.st, e.out, s, e.key, time.Hour, t0, false, Fields{}); err == nil || !strings.Contains(err.Error(), "manifest.json") {
		t.Fatalf("err = %v", err)
	}
	if _, ok, err := FeedSeq(t.TempDir()); ok || err != nil {
		t.Fatalf("empty folder: ok %v err %v", ok, err)
	}
}

// setCount makes shard hold the records <shard>-0 to <shard>-(n-1), from the
// count it holds now (have), with every put and delete at seq.
func (e *env) setCount(shard string, have, n int, seq int64) {
	e.t.Helper()
	for i := have; i < n; i++ {
		e.put(shard, fmt.Sprintf("%s-%d", shard, i), "x", seq)
	}
	for i := n; i < have; i++ {
		e.del(shard, fmt.Sprintf("%s-%d", shard, i), seq)
	}
}

// withdraw withdraws the last n of the have records of shard at seq, the
// ones that setCount would delete first.
func (e *env) withdraw(shard string, have, n int, seq int64) {
	e.t.Helper()
	for i := have - n; i < have; i++ {
		if ok, err := e.st.Withdraw("osv", shard, fmt.Sprintf("%s-%d", shard, i), seq); err != nil || !ok {
			e.t.Fatalf("withdraw %s-%d: %v, %v", shard, i, ok, err)
		}
	}
}

// dropRecordCounts rewrites manifest.json as a build before the records count
// wrote it: the same manifest with no records field, signed with the test key.
func (e *env) dropRecordCounts() {
	e.t.Helper()
	b, err := json.Marshal(e.readManifest())
	if err != nil {
		e.t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		e.t.Fatal(err)
	}
	for _, si := range raw["shards"].(map[string]any) {
		delete(si.(map[string]any), "records")
	}
	body, err := json.Marshal(raw)
	if err != nil {
		e.t.Fatal(err)
	}
	env, err := json.Marshal(map[string]string{
		"body": base64.StdEncoding.EncodeToString(body),
		"sig":  base64.StdEncoding.EncodeToString(ed25519.Sign(e.key, body)),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.out, "manifest.json"), env, 0o644); err != nil {
		e.t.Fatal(err)
	}
	if m := e.readManifest(); m.Shards["npm"].Records != 0 {
		e.t.Fatalf("rewritten manifest still has a count: %+v", m.Shards["npm"])
	}
}

// tree lists every path under dir, folders too, so that a refused publish
// that made only a folder still shows.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A source that changes its format can store far fewer records with no
// error; the publish is refused until the owner accepts the loss (R68).
func TestPublishRefusesAShardThatLostManyRecords(t *testing.T) {
	cases := []struct {
		name          string
		first, second map[string]int
		oldManifest   bool // the first manifest has no records counts
		accept        bool
		// withdrawn is how many of the lost records of a shard OSV withdrew;
		// the rest are plain deletes (R785).
		withdrawn map[string]int
		retired   []string
		want      []Drop    // nil: the second publish goes out
		excused   []Excused // the losses that the withdrawals let through
	}{
		{name: "a loss of 150 of 1000 is refused",
			first: map[string]int{"npm": 1000}, second: map[string]int{"npm": 850},
			want: []Drop{{Shard: "npm", Was: 1000, Now: 850}}},
		{name: "a loss of 50 of 1000 publishes",
			first: map[string]int{"npm": 1000}, second: map[string]int{"npm": 950}},
		{name: "a loss of 150 of 1000 publishes when the owner accepts drops",
			first: map[string]int{"npm": 1000}, second: map[string]int{"npm": 850}, accept: true},
		{name: "a loss of 90 of 150 publishes, because it is not more than 100 records",
			first: map[string]int{"npm": 150}, second: map[string]int{"npm": 60}},
		{name: "a loss of 115 of 1200 publishes, because it is not more than 10 percent",
			first: map[string]int{"npm": 1200}, second: map[string]int{"npm": 1085}},
		{name: "a manifest from before the records count is never a drop",
			first: map[string]int{"npm": 1000}, second: map[string]int{"npm": 10}, oldManifest: true},
		{name: "a new shard publishes",
			first: map[string]int{"npm": 10}, second: map[string]int{"npm": 10, "pypi": 500}},
		{name: "a shard of 500 records that is gone from the store is refused",
			first: map[string]int{"npm": 10, "pypi": 500}, second: map[string]int{"npm": 10, "pypi": 0},
			want: []Drop{{Shard: "pypi", Was: 500, Now: 0}}},
		{name: "the loss of 2026-11-24 with no withdrawal is refused",
			first: map[string]int{"debian-11": 2643}, second: map[string]int{"debian-11": 1530},
			want: []Drop{{Shard: "debian-11", Was: 2643, Now: 1530}}},
		{name: "a loss that withdrawals explain up to 63 records publishes",
			first: map[string]int{"debian-11": 2643}, second: map[string]int{"debian-11": 1530},
			withdrawn: map[string]int{"debian-11": 1050},
			excused:   []Excused{{Shard: "debian-11", Was: 2643, Now: 1530, Withdrawn: 1050}}},
		{name: "a loss of 500 of 1000 with 300 withdrawn is refused, because 200 are unexplained",
			first: map[string]int{"npm": 1000}, second: map[string]int{"npm": 500},
			withdrawn: map[string]int{"npm": 300},
			want:      []Drop{{Shard: "npm", Was: 1000, Now: 500}}},
		{name: "a small loss of withdrawn records is no excuse to report",
			first: map[string]int{"npm": 1000}, second: map[string]int{"npm": 950},
			withdrawn: map[string]int{"npm": 50}},
		{name: "a retired shard that is gone is neither a drop nor an excuse",
			first: map[string]int{"old": 2643, "npm": 10}, second: map[string]int{"old": 0, "npm": 10},
			retired: []string{"old"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			s1 := e.begin()
			for shard, n := range c.first {
				e.setCount(shard, 0, n, s1)
			}
			e.publish(s1, time.Hour, t0)
			if c.oldManifest {
				e.dropRecordCounts()
			}
			s2 := e.begin()
			for shard, n := range c.second {
				e.withdraw(shard, c.first[shard], c.withdrawn[shard], s2)
				e.setCount(shard, c.first[shard]-c.withdrawn[shard], n, s2)
			}
			manifestBefore, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			treeBefore := tree(t, e.out)
			statesBefore := map[string]store.PublishState{}
			for shard := range c.second {
				if statesBefore[shard], err = e.st.PublishState(shard); err != nil {
					t.Fatal(err)
				}
			}

			m, excused, err := PublishWithExcused(e.st, e.out, s2, e.key, time.Hour, t0.Add(time.Minute), c.accept, Fields{Retired: c.retired})

			if c.want != nil {
				var de *DropError
				if !errors.Is(err, ErrShardDrop) || !errors.As(err, &de) {
					t.Fatalf("err = %v, want a DropError", err)
				}
				if !reflect.DeepEqual(de.Drops, c.want) {
					t.Fatalf("drops = %+v, want %+v", de.Drops, c.want)
				}
				after, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
				if err != nil || !bytes.Equal(after, manifestBefore) {
					t.Fatalf("manifest.json changed (err %v)", err)
				}
				if got := tree(t, e.out); !reflect.DeepEqual(got, treeBefore) {
					t.Fatalf("feed folder changed:\n%v\nwant:\n%v", got, treeBefore)
				}
				for shard, want := range statesBefore {
					got, err := e.st.PublishState(shard)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("publish state of %s changed: %+v, %v", shard, got, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("publish: %v", err)
			}
			e.checkDisk(m)
			for shard, n := range c.second {
				if slices.Contains(c.retired, shard) {
					continue
				}
				if got := m.Shards[shard].Records; got != int64(n) {
					t.Errorf("shard %s records = %d, want %d", shard, got, n)
				}
			}
			if !reflect.DeepEqual(excused, c.excused) {
				t.Errorf("excused = %+v, want %+v", excused, c.excused)
			}
		})
	}
}

// A refused run saves its withdrawals, and the next run compares with the
// same old manifest, so it must still subtract them (R785).
func TestARunAfterARefusedRunStillSubtractsItsWithdrawals(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.setCount("debian-11", 0, 2643, s1)
	e.setCount("pypi", 0, 500, s1)
	e.publish(s1, time.Hour, t0)

	// Run 2: OSV withdraws most of debian-11, and pypi loses every record
	// with no mark, so the run is refused for pypi only.
	s2 := e.begin()
	e.withdraw("debian-11", 2643, 1050, s2)
	e.setCount("debian-11", 2643-1050, 1530, s2)
	e.setCount("pypi", 500, 0, s2)
	_, _, err := PublishWithExcused(e.st, e.out, s2, e.key, time.Hour, t0.Add(time.Minute), false, Fields{})
	var de *DropError
	if !errors.As(err, &de) || !reflect.DeepEqual(de.Drops, []Drop{{Shard: "pypi", Was: 500, Now: 0}}) {
		t.Fatalf("run 2: err = %v, want a DropError for pypi only", err)
	}

	// Run 3: pypi is back, and debian-11 has no new withdrawal.
	s3 := e.begin()
	e.setCount("pypi", 0, 500, s3)
	m, excused, err := PublishWithExcused(e.st, e.out, s3, e.key, time.Hour, t0.Add(2*time.Minute), false, Fields{})
	if err != nil {
		t.Fatalf("run 3: %v", err)
	}
	e.checkDisk(m)
	if want := []Excused{{Shard: "debian-11", Was: 2643, Now: 1530, Withdrawn: 1050}}; !reflect.DeepEqual(excused, want) {
		t.Fatalf("run 3: excused = %+v, want %+v", excused, want)
	}
}

func TestPublishSetsExpiresNextKeyAndMovedTo(t *testing.T) {
	e := newEnv(t)
	seq := e.begin()
	e.put("npm", "GHSA-1", "one", seq)
	f := Fields{ValidFor: 48 * time.Hour, NextKey: "bmV4dA==", MovedTo: "https://feed.example.test/flare/"}
	if _, err := Publish(e.st, e.out, seq, e.key, time.Hour, t0, false, f); err != nil {
		t.Fatal(err)
	}
	// readManifest verifies the signature, so the fields are signed.
	m := e.readManifest()
	if !m.Expires.Equal(t0.Add(48*time.Hour)) || m.NextKey != f.NextKey || m.MovedTo != f.MovedTo {
		t.Errorf("manifest fields = %v, %q, %q; want %v, %q, %q", m.Expires, m.NextKey, m.MovedTo, t0.Add(48*time.Hour), f.NextKey, f.MovedTo)
	}
}

func TestPublishPutsTheFilterSetInTheManifest(t *testing.T) {
	e := newEnv(t)
	seq := e.begin()
	e.put("npm", "GHSA-1", "one", seq)
	if _, err := Publish(e.st, e.out, seq, e.key, time.Hour, t0, false, Fields{Filters: feed.FilterSet}); err != nil {
		t.Fatal(err)
	}
	// readManifest verifies the signature, so the filter set is signed.
	if m := e.readManifest(); m.Filters != feed.FilterSet {
		t.Errorf("manifest filters = %q, want %q", m.Filters, feed.FilterSet)
	}
}

func TestPublishWithNoFieldsKeepsTheOldManifest(t *testing.T) {
	e := newEnv(t)
	seq := e.begin()
	e.put("npm", "GHSA-1", "one", seq)
	m := e.publish(seq, time.Hour, t0)
	if !m.Expires.IsZero() || m.NextKey != "" || m.MovedTo != "" || m.Filters != "" {
		t.Errorf("manifest fields = %v, %q, %q, %q; want none", m.Expires, m.NextKey, m.MovedTo, m.Filters)
	}
}

// retiredEnv publishes the shards "old" (300 records, so that dropping it
// would be a drop) and "a" at seq 1.
func retiredEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	s1 := e.begin()
	for i := 0; i < 300; i++ {
		e.put("old", fmt.Sprintf("O-%d", i), "x", s1)
	}
	e.put("a", "A-1", "x", s1)
	e.publish(s1, time.Hour, t0)
	return e
}

func TestARetiredShardLeavesTheManifestWithoutADropRefusal(t *testing.T) {
	e := retiredEnv(t)
	before := e.readManifest()
	s2 := e.begin()
	e.put("a", "A-2", "y", s2)
	// The source of the retired shard stops and its records go: without the
	// skip this is a drop of 300 to 0, which R68 refuses.
	for i := 0; i < 300; i++ {
		e.del("old", fmt.Sprintf("O-%d", i), s2)
	}
	m, err := Publish(e.st, e.out, s2, e.key, time.Hour, t0.Add(time.Minute), false, Fields{Retired: []string{"old"}})
	if err != nil {
		t.Fatalf("publish with a retired shard: %v", err)
	}
	if _, listed := m.Shards["old"]; listed {
		t.Fatal("the manifest lists the retired shard")
	}
	if _, listed := e.readManifest().Shards["old"]; listed {
		t.Fatal("the manifest on disk lists the retired shard")
	}
	if _, err := os.Stat(filepath.Join(e.out, "shards", "old")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder of the retired shard: %v", err)
	}
	counts, err := e.st.ShardCounts()
	if err != nil {
		t.Fatal(err)
	}
	if counts["old"] != 0 {
		t.Fatalf("store rows of the retired shard = %d", counts["old"])
	}
	published, _ := e.st.PublishedShards()
	if !reflect.DeepEqual(published, []string{"a"}) {
		t.Fatalf("PublishedShards = %v", published)
	}
	if len(before.Shards) != 2 {
		t.Fatalf("setup: the first manifest lists %d shards, want 2", len(before.Shards))
	}
	if m.Shards["a"].Seq != s2 || m.Shards["a"].Records != 2 {
		t.Fatalf("the other shard is wrong: %+v", m.Shards["a"])
	}
	if got := e.replay(m.Shards["a"]); !reflect.DeepEqual(got, e.current("a")) {
		t.Fatal("the content of the other shard differs from the store")
	}
	e.checkDisk(m)
}

func TestARetiredShardStaysOutAfterACrashBeforeDropShard(t *testing.T) {
	t.Cleanup(func() { afterManifest = nil })
	e := retiredEnv(t)
	retired := Fields{Retired: []string{"old"}}
	s2 := e.begin()
	boom := errors.New("crash")
	afterManifest = func() error { return boom }
	if _, err := Publish(e.st, e.out, s2, e.key, time.Hour, t0.Add(time.Minute), false, retired); !errors.Is(err, boom) {
		t.Fatalf("publish err = %v, want the crash", err)
	}
	afterManifest = nil
	// The crash came after the manifest rename, so the new manifest is
	// already without the shard, while the store still holds its rows.
	if _, listed := e.readManifest().Shards["old"]; listed {
		t.Fatal("the manifest lists the retired shard")
	}
	counts, err := e.st.ShardCounts()
	if err != nil {
		t.Fatal(err)
	}
	if counts["old"] == 0 {
		t.Fatal("the rows went before the crash point")
	}
	s3 := e.begin()
	m, err := Publish(e.st, e.out, s3, e.key, time.Hour, t0.Add(2*time.Minute), false, retired)
	if err != nil {
		t.Fatalf("publish after the crash: %v", err)
	}
	if _, listed := m.Shards["old"]; listed {
		t.Fatal("the next manifest lists the retired shard")
	}
	counts, err = e.st.ShardCounts()
	if err != nil {
		t.Fatal(err)
	}
	if counts["old"] != 0 {
		t.Fatalf("store rows after the next publish = %d", counts["old"])
	}
	if _, err := os.Stat(filepath.Join(e.out, "shards", "old")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder of the retired shard: %v", err)
	}
}

func TestAForeignFileInARetiredShardFolderStaysAndIsNoError(t *testing.T) {
	e := retiredEnv(t)
	foreign := filepath.Join(e.out, "shards", "old", "notes.txt")
	if err := os.WriteFile(foreign, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	s2 := e.begin()
	if _, err := Publish(e.st, e.out, s2, e.key, time.Hour, t0.Add(time.Minute), false, Fields{Retired: []string{"old"}}); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("the foreign file is gone: %v", err)
	}
	if files := shardFiles(t, e.out, "old"); len(files) != 1 {
		t.Fatalf("files left in the retired folder = %v, want only the foreign file", files)
	}
}

func TestParseManifestReadsAnEnvelopeWithADamagedSignature(t *testing.T) {
	e := newEnv(t)
	seq := e.begin()
	e.put("npm", "A-1", "one", seq)
	want := e.publish(seq, time.Hour, t0)
	raw, err := os.ReadFile(filepath.Join(e.out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]string
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	env["sig"] = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 64))
	damaged, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := feed.VerifyManifest(damaged, e.pub); err == nil {
		t.Fatal("setup: the damaged envelope still verifies")
	}

	got, err := ParseManifest(damaged)

	if err != nil || got.Seq != want.Seq || got.Shards["npm"].Records != 1 {
		t.Fatalf("ParseManifest = %+v, %v", got, err)
	}
}
