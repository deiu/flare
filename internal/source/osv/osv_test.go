package osv

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

var t0 = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

func ts(offset int) time.Time { return t0.Add(time.Duration(offset)*time.Second + 123456789) }

// osvRec builds a minimal OSV record with one affected entry per ecosystem.
func osvRec(id string, modified time.Time, ecos ...string) []byte {
	var aff []string
	for _, e := range ecos {
		aff = append(aff, fmt.Sprintf(`{"package":{"ecosystem":%q,"name":"pkg"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.0.0"}]}]}`, e))
	}
	return []byte(fmt.Sprintf(`{"id":%q,"modified":%q,"summary":"s","affected":[%s]}`,
		id, modified.Format(time.RFC3339Nano), strings.Join(aff, ",")))
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "osvjson", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type line struct {
	ts time.Time
	id string
}

// fakeOSV serves /npm/all.zip, /npm/modified_id.csv and /npm/<id>.json.
type fakeOSV struct {
	*httptest.Server
	mu       sync.Mutex
	records  map[string][]byte
	csv      []line // newest first
	padOld   int    // extra old CSV lines
	afterZip func()
	eco      string
	rawZip   []byte // served instead of a generated zip
	failID   string // record whose file returns 500

	zipHits    atomic.Int32
	recordHits atomic.Int32
	// csvSize is the size of the last CSV list that the fake built, so that a
	// test can compare what the client read with the whole list.
	csvSize atomic.Int64
	// csvEnded gets one value each time a CSV response ends, whether the
	// whole list went out or a write failed because the client closed.
	csvEnded chan struct{}
}

func newFake(t *testing.T, eco string) *fakeOSV {
	f := &fakeOSV{records: map[string][]byte{}, eco: eco, csvEnded: make(chan struct{}, 16)}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

// set stores a record and puts a line for it on top of the CSV.
func (f *fakeOSV) set(id string, at time.Time, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records[id] = body
	f.csv = append([]line{{at, id}}, f.csv...)
}

func (f *fakeOSV) serve(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/"+f.eco+"/")
	switch {
	case name == "all.zip":
		f.zipHits.Add(1)
		if f.rawZip != nil {
			w.Write(f.rawZip)
			return
		}
		f.mu.Lock()
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for id, b := range f.records {
			fw, _ := zw.Create(id + ".json")
			fw.Write(b)
		}
		zw.Close()
		f.mu.Unlock()
		w.Header().Set("ETag", `"zip1"`)
		w.Write(buf.Bytes())
		if f.afterZip != nil {
			f.afterZip()
		}
	case name == "modified_id.csv":
		f.serveCSV(w)
	case strings.HasSuffix(name, ".json"):
		f.recordHits.Add(1)
		if f.failID != "" && name == f.failID+".json" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		f.mu.Lock()
		b, ok := f.records[strings.TrimSuffix(name, ".json")]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeOSV) serveCSV(w http.ResponseWriter) {
	defer func() {
		select {
		case f.csvEnded <- struct{}{}:
		default:
		}
	}()
	f.mu.Lock()
	var sb strings.Builder
	for _, l := range f.csv {
		fmt.Fprintf(&sb, "%s,%s\n", l.ts.Format(time.RFC3339Nano), l.id)
	}
	for i := 0; i < f.padOld; i++ {
		fmt.Fprintf(&sb, "2020-01-01T00:00:00.123456789Z,OLD-%06d\n", i)
	}
	f.mu.Unlock()
	data := sb.String()
	f.csvSize.Store(int64(len(data)))
	fl := w.(http.Flusher)
	for len(data) > 0 {
		n := min(4096, len(data))
		if _, err := io.WriteString(w, data[:n]); err != nil {
			return
		}
		fl.Flush()
		data = data[n:]
	}
}

type harness struct {
	t   *testing.T
	f   *fakeOSV
	st  *store.Store
	env *source.Env
	src source.Source
}

func newHarness(t *testing.T) *harness { return newHarnessEco(t, "npm") }

func newHarnessEco(t *testing.T, eco string) *harness {
	f := newFake(t, eco)
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &harness{t: t, f: f, st: st, src: New(eco), env: &source.Env{
		Store:   st,
		Fetch:   fetch.New(fetch.Options{Retries: -1}),
		Cfg:     config.Config{CacheDir: t.TempDir(), HTTPConcurrency: 8, Workers: 2, Sources: config.SourceURLs{OSV: f.URL}},
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Workers: 2,
	}}
}

// waitCSVEnd waits until a CSV response of the fake has ended.
func (h *harness) waitCSVEnd() {
	h.t.Helper()
	select {
	case <-h.f.csvEnded:
	case <-time.After(30 * time.Second):
		h.t.Fatal("the CSV response never ended")
	}
}

func (h *harness) sync() source.Stats {
	h.t.Helper()
	seq, err := h.st.BeginRun()
	if err != nil {
		h.t.Fatal(err)
	}
	h.env.Seq = seq
	s, err := h.src.Sync(context.Background(), h.env)
	if err != nil {
		h.t.Fatal(err)
	}
	return s
}

func (h *harness) ids(shard string) map[string]bool {
	h.t.Helper()
	out := map[string]bool{}
	if err := h.st.All(shard, func(e feed.Entry) error { out[e.ID] = true; return nil }); err != nil {
		h.t.Fatal(err)
	}
	return out
}

func (h *harness) cursor() string {
	st, err := h.st.SourceState("osv:npm")
	if err != nil {
		h.t.Fatal(err)
	}
	return st.Cursor
}

func (h *harness) seedFour() {
	h.f.set("GHSA-35jh-r3h4-6jhm", ts(1), fixture(h.t, "ghsa-npm-lodash.json"))
	h.f.set("MAL-2026-18108", ts(2), fixture(h.t, "mal-npm.json"))
	h.f.set("A-3", ts(3), osvRec("A-3", ts(3), "npm"))
	h.f.set("A-4", ts(4), osvRec("A-4", ts(4), "npm"))
}

func TestOSVFullSync(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	s := h.sync()
	if s.Puts != 4 || s.Deletes != 0 || s.Warnings != 0 {
		t.Fatalf("stats %+v", s)
	}
	if got := h.ids("npm"); len(got) != 4 {
		t.Fatalf("npm shard has %v", got)
	}
	if want := ts(4).Format(time.RFC3339Nano); h.cursor() != want {
		t.Fatalf("cursor %q want %q", h.cursor(), want)
	}
	st, _ := h.st.SourceState("osv:npm")
	if st.ETag != `"zip1"` {
		t.Fatalf("etag %q", st.ETag)
	}
}

func TestOSVIncremental(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	h.f.recordHits.Store(0)
	h.f.set("A-3", ts(10), osvRec("A-3", ts(10), "npm")) // modified field only differs...
	// make the content change for real
	h.f.records["A-3"] = []byte(strings.Replace(string(h.f.records["A-3"]), `"summary":"s"`, `"summary":"changed"`, 1))
	s := h.sync()
	if h.f.recordHits.Load() != 1 {
		t.Fatalf("fetched %d record files, want 1", h.f.recordHits.Load())
	}
	if s.Puts != 1 || s.Deletes != 0 {
		t.Fatalf("stats %+v", s)
	}
	if h.f.zipHits.Load() != 1 {
		t.Fatalf("zip hits %d", h.f.zipHits.Load())
	}
	if want := ts(10).Format(time.RFC3339Nano); h.cursor() != want {
		t.Fatalf("cursor %q want %q", h.cursor(), want)
	}
}

func TestOSVCursorBoundaryInclusive(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	h.f.recordHits.Store(0)
	h.f.set("B-5", ts(4), osvRec("B-5", ts(4), "npm")) // same timestamp as cursor
	s := h.sync()
	if s.Puts != 1 || !h.ids("npm")["B-5"] {
		t.Fatalf("stats %+v ids %v", s, h.ids("npm"))
	}
	if h.f.recordHits.Load() != 1 {
		t.Fatalf("fetched %d, want 1", h.f.recordHits.Load())
	}
}

func TestOSVStopsReadingEarly(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	// The first sync is a full one, which asks for the CSV once. Its handler
	// can signal the end after the sync has returned, so wait for that signal
	// here; else the wait below could take it for the end of the next response.
	h.waitCSVEnd()
	h.f.padOld = 200000
	h.f.set("N-1", ts(11), osvRec("N-1", ts(11), "npm"))
	h.f.set("N-2", ts(12), osvRec("N-2", ts(12), "npm"))
	before := h.env.Fetch.Metrics()
	s := h.sync()
	if s.Puts != 2 {
		t.Fatalf("stats %+v", s)
	}
	// The server ends its CSV response only when the client has closed the
	// connection (a failed write) or when the whole list is out. Waiting for
	// that event, not for a fixed time, also shows that the body was closed.
	// After it the client reads no more, so its byte count is final: net/http
	// can still read part of a closed body after Close has returned.
	h.waitCSVEnd()
	// Count what the client read, not what the server wrote. The server's
	// writes succeed while the socket buffers of the kernel take them, and
	// those buffers grow to some MB on loopback, so a bound on them fails at
	// random. The client needs only the first lines. net/http (Go 1.27 and
	// later) reads up to 256 KiB more of a closed body of unknown length, to
	// keep the connection, so the bound is an eighth of the whole list and not
	// a few KB. The count also holds the two record files, which are small.
	read := h.env.Fetch.Metrics().Sub(before).Bytes
	if full := h.f.csvSize.Load(); read >= full/8 {
		t.Fatalf("client read %d bytes, want < %d (an eighth of the %d byte list)", read, full/8, full)
	}
}

func TestOSVFallbackToFull(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	for i := 0; i < 5001; i++ {
		id := fmt.Sprintf("F-%d", i)
		h.f.set(id, ts(100+i), osvRec(id, ts(100+i), "npm"))
	}
	h.f.recordHits.Store(0)
	h.f.zipHits.Store(0)
	s := h.sync()
	if h.f.zipHits.Load() != 1 || h.f.recordHits.Load() != 0 {
		t.Fatalf("zip %d record %d", h.f.zipHits.Load(), h.f.recordHits.Load())
	}
	if s.Puts != 5001 {
		t.Fatalf("stats %+v", s)
	}
}

func TestOSVWithdrawn(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	h.f.set("GHSA-35jh-r3h4-6jhm", ts(20), fixture(t, "withdrawn.json"))
	s := h.sync()
	if s.Deletes != 1 || h.ids("npm")["GHSA-35jh-r3h4-6jhm"] {
		t.Fatalf("stats %+v ids %v", s, h.ids("npm"))
	}
}

// withdrawnRec is osvRec with the withdrawn field that OSV sets on a record
// it takes back.
func withdrawnRec(id string, modified time.Time, ecos ...string) []byte {
	b := osvRec(id, modified, ecos...)
	return bytes.Replace(b, []byte(`{"id":`), []byte(fmt.Sprintf(`{"withdrawn":%q,"id":`, modified.Format(time.RFC3339Nano))), 1)
}

// withdrawn returns the stored withdrawals of every seq so far.
func (h *harness) withdrawn() map[string]int64 {
	h.t.Helper()
	got, err := h.st.WithdrawnBetween(0, h.env.Seq)
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

// seedDebian stores DSA-1 in debian-11 and debian-12, and DSA-2 in debian-12
// only, with a full sync.
func seedDebian(t *testing.T) *harness {
	t.Helper()
	h := newHarnessEco(t, "Debian")
	h.f.set("DSA-1", ts(1), osvRec("DSA-1", ts(1), "Debian:11", "Debian:12"))
	h.f.set("DSA-2", ts(2), osvRec("DSA-2", ts(2), "Debian:12"))
	h.sync()
	if !h.ids("debian-11")["DSA-1"] || !h.ids("debian-12")["DSA-1"] || !h.ids("debian-12")["DSA-2"] {
		t.Fatal("the full sync did not store the seed")
	}
	return h
}

// A withdrawn record is marked as withdrawn in each shard that held it, so
// the drop check can let its loss through (R785).
func TestAnIncrementalSyncMarksAWithdrawnRecordInEachShard(t *testing.T) {
	h := seedDebian(t)
	h.f.set("DSA-1", ts(20), withdrawnRec("DSA-1", ts(20), "Debian:11", "Debian:12"))
	s := h.sync()
	if s.Deletes != 2 || h.ids("debian-11")["DSA-1"] || h.ids("debian-12")["DSA-1"] {
		t.Fatalf("stats %+v, debian-11 %v, debian-12 %v", s, h.ids("debian-11"), h.ids("debian-12"))
	}
	if got, want := h.withdrawn(), map[string]int64{"debian-11": 1, "debian-12": 1}; !maps.Equal(got, want) {
		t.Fatalf("withdrawn = %v, want %v", got, want)
	}
}

// A full sync marks a withdrawn record of the zip as withdrawn, and the sweep
// of a record that is missing from the zip is no withdrawal (R785).
func TestAFullSyncMarksAWithdrawnRecordAndNotAMissingOne(t *testing.T) {
	h := seedDebian(t)
	h.f.mu.Lock()
	h.f.records["DSA-1"] = withdrawnRec("DSA-1", ts(20), "Debian:11", "Debian:12")
	delete(h.f.records, "DSA-2")
	h.f.mu.Unlock()
	h.env.Full = true
	s := h.sync()
	if s.Deletes != 3 || len(h.ids("debian-11")) != 0 || len(h.ids("debian-12")) != 0 {
		t.Fatalf("stats %+v, debian-11 %v, debian-12 %v", s, h.ids("debian-11"), h.ids("debian-12"))
	}
	if got, want := h.withdrawn(), map[string]int64{"debian-11": 1, "debian-12": 1}; !maps.Equal(got, want) {
		t.Fatalf("withdrawn = %v, want %v", got, want)
	}
}

// A record listed in modified_id.csv that gives 404 keeps its stored copy (the
// 404 can be transient, and hourly runs never sweep); the cursor moves on.
func TestOSVNotFoundKeepsCopy(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	h.f.set("A-3", ts(20), nil)
	h.f.mu.Lock()
	delete(h.f.records, "A-3")
	h.f.mu.Unlock()
	s := h.sync()
	if s.Deletes != 0 || s.Warnings != 1 || !h.ids("npm")["A-3"] {
		t.Fatalf("stats %+v ids %v", s, h.ids("npm"))
	}
	if want := ts(20).Format(time.RFC3339Nano); h.cursor() != want {
		t.Fatalf("cursor %q want %q", h.cursor(), want)
	}
}

// A valid all.zip with no records must fail before the sweep, which would
// otherwise delete every stored record.
func TestOSVFullEmptyZipFails(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	var buf bytes.Buffer
	zip.NewWriter(&buf).Close()
	h.f.rawZip = buf.Bytes()
	h.env.Full = true
	seq, _ := h.st.BeginRun()
	h.env.Seq = seq
	if _, err := h.src.Sync(context.Background(), h.env); err == nil || !strings.Contains(err.Error(), "no records") {
		t.Fatalf("err = %v", err)
	}
	if len(h.ids("npm")) != 4 {
		t.Fatalf("ids %v", h.ids("npm"))
	}
}

func TestOSVFetchErrorKeepsCursor(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	before := h.cursor()
	h.f.set("A-3", ts(20), osvRec("A-3", ts(20), "npm"))
	h.f.failID = "A-3"
	seq, _ := h.st.BeginRun()
	h.env.Seq = seq
	if _, err := h.src.Sync(context.Background(), h.env); err == nil {
		t.Fatal("want error")
	}
	if h.cursor() != before {
		t.Fatalf("cursor moved to %q", h.cursor())
	}
}

func TestOSVIncrementalDropsShard(t *testing.T) {
	h := newHarnessEco(t, "Debian")
	h.f.set("DSA-1", ts(1), osvRec("DSA-1", ts(1), "Debian:11", "Debian:12"))
	seq, _ := h.st.BeginRun()
	h.env.Seq = seq
	if _, err := h.src.Sync(context.Background(), h.env); err != nil {
		t.Fatal(err)
	}
	if !h.ids("debian-11")["DSA-1"] || !h.ids("debian-12")["DSA-1"] {
		t.Fatal("full sync did not store both shards")
	}
	h.f.set("DSA-1", ts(2), osvRec("DSA-1", ts(2), "Debian:12"))
	seq, _ = h.st.BeginRun()
	h.env.Seq = seq
	if _, err := h.src.Sync(context.Background(), h.env); err != nil {
		t.Fatal(err)
	}
	if h.ids("debian-11")["DSA-1"] || !h.ids("debian-12")["DSA-1"] {
		t.Fatalf("debian-11 %v debian-12 %v", h.ids("debian-11"), h.ids("debian-12"))
	}
	// A record that stops naming a shard looks like a format change upstream,
	// so it must not pass the drop check as a withdrawal (R785).
	if got := h.withdrawn(); len(got) != 0 {
		t.Fatalf("withdrawn = %v, want none", got)
	}
}

func TestOSVFullCursorTakenBeforeZip(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.f.afterZip = func() {
		h.f.afterZip = nil
		h.f.set("LATE-1", ts(30), osvRec("LATE-1", ts(30), "npm"))
	}
	h.sync()
	if want := ts(4).Format(time.RFC3339Nano); h.cursor() != want {
		t.Fatalf("cursor %q want %q", h.cursor(), want)
	}
	h.f.recordHits.Store(0)
	s := h.sync()
	if s.Puts != 1 || h.f.recordHits.Load() != 1 || !h.ids("npm")["LATE-1"] {
		t.Fatalf("stats %+v hits %d", s, h.f.recordHits.Load())
	}
}

func TestOSVBadRecordContinues(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.f.records["BAD-1"] = []byte("{not json")
	s := h.sync()
	if s.Puts != 4 || s.Warnings != 1 {
		t.Fatalf("stats %+v", s)
	}
}

func TestOSVForceFull(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	h.f.mu.Lock()
	delete(h.f.records, "A-4")
	h.f.mu.Unlock()
	h.env.Full = true
	s := h.sync()
	if s.Deletes != 1 || h.ids("npm")["A-4"] {
		t.Fatalf("stats %+v", s)
	}
}

func TestOSVIncrementalBadRecordKeepsCopy(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	h.f.set("A-3", ts(20), []byte("{not json"))
	s := h.sync()
	if s.Warnings != 1 || s.Deletes != 0 || !h.ids("npm")["A-3"] {
		t.Fatalf("stats %+v ids %v", s, h.ids("npm"))
	}
	if want := ts(20).Format(time.RFC3339Nano); h.cursor() != want {
		t.Fatalf("cursor %q want %q", h.cursor(), want)
	}
}

func TestOSVFullBadRecordKeepsCopy(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	h.f.records["A-3"] = []byte("{not json")
	h.env.Full = true
	s := h.sync()
	if s.Warnings != 1 || s.Deletes != 0 || !h.ids("npm")["A-3"] || len(h.ids("npm")) != 4 {
		t.Fatalf("stats %+v ids %v", s, h.ids("npm"))
	}
}

func TestOSVFullCorruptZipEntryFails(t *testing.T) {
	h := newHarness(t)
	h.seedFour()
	h.sync()
	before := h.cursor()
	// Stored (uncompressed) entry with a flipped data byte: CRC mismatch.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for id, b := range h.f.records {
		fw, _ := zw.CreateHeader(&zip.FileHeader{Name: id + ".json", Method: zip.Store})
		fw.Write(b)
	}
	zw.Close()
	raw := buf.Bytes()
	i := bytes.Index(raw, []byte(`"summary":"s"`))
	if i < 0 {
		t.Fatal("marker not found")
	}
	raw[i+len(`"summary":"`)] = 'X'
	h.f.rawZip = raw
	h.env.Full = true
	seq, _ := h.st.BeginRun()
	h.env.Seq = seq
	if _, err := h.src.Sync(context.Background(), h.env); err == nil {
		t.Fatal("want error")
	}
	if len(h.ids("npm")) != 4 || h.cursor() != before {
		t.Fatalf("store changed: %v cursor %q", h.ids("npm"), h.cursor())
	}
}

// setExtra rewrites the stored Extra of the source, as an older or newer
// build would have left it.
func (h *harness) setExtra(extra string) {
	h.t.Helper()
	st, err := h.st.SourceState("osv:npm")
	if err != nil {
		h.t.Fatal(err)
	}
	st.Extra = extra
	if err := h.st.SetSourceState("osv:npm", st); err != nil {
		h.t.Fatal(err)
	}
}

// TestOSVConverterVersionChangeForcesFull covers R519: a run whose stored
// converter version differs from the code is full, so every record is
// converted by the current rules, and the run after it is incremental again.
// A bare array is the state of a build before the version, which reads as
// version 1.
func TestOSVConverterVersionChangeForcesFull(t *testing.T) {
	cursorIDs := `"A-4"`
	rows := []struct {
		name     string
		extra    string
		wantFull bool
	}{
		{"a state from before the field (a bare array)", `[` + cursorIDs + `]`, converterVersion != 1},
		{"the current version", fmt.Sprintf(`{"at_cursor":[%s],"converter_version":%d}`, cursorIDs, converterVersion), false},
		{"another version", fmt.Sprintf(`{"at_cursor":[%s],"converter_version":%d}`, cursorIDs, converterVersion+1), true},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			h := newHarness(t)
			h.seedFour()
			h.sync()
			h.setExtra(row.extra)
			h.f.zipHits.Store(0)
			h.sync()
			if full := h.f.zipHits.Load() > 0; full != row.wantFull {
				t.Fatalf("all.zip requested %d times, want a full run: %v", h.f.zipHits.Load(), row.wantFull)
			}
			if row.wantFull {
				st, _ := h.st.SourceState("osv:npm")
				if got := readExtra(st.Extra).ConverterVersion; got != converterVersion {
					t.Fatalf("stored converter version %d, want %d", got, converterVersion)
				}
			}
			// The state that the run wrote holds the current version, so the
			// next run is incremental, not full at every run.
			h.f.zipHits.Store(0)
			h.f.recordHits.Store(0)
			h.sync()
			if n := h.f.zipHits.Load(); n != 0 {
				t.Fatalf("the run after it requested all.zip %d times, want an incremental run", n)
			}
			// The state that the run wrote holds the IDs at the cursor, so
			// the run after it does not read them again.
			if n := h.f.recordHits.Load(); n != 0 {
				t.Fatalf("the run after it fetched %d record files, want 0: an ID at the cursor was read again", n)
			}
		})
	}
}

// TestOSVFullRunWithNoNewerRecordKeepsTheCursor covers the full run that
// reads no line of modified_id.csv: it keeps the old cursor and the IDs at
// that cursor, also those of a bare array, and still writes the version, so
// the next run neither reads those IDs again nor runs full again.
func TestOSVFullRunWithNoNewerRecordKeepsTheCursor(t *testing.T) {
	rows := []struct{ name, extra string }{
		{"a state from before the field (a bare array)", `["A-4"]`},
		{"another version", fmt.Sprintf(`{"at_cursor":["A-4"],"converter_version":%d}`, converterVersion+1)},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			h := newHarness(t)
			h.seedFour()
			h.sync()
			before := h.cursor()
			h.setExtra(row.extra)
			h.f.mu.Lock()
			h.f.csv = nil
			h.f.mu.Unlock()
			h.f.zipHits.Store(0)
			h.sync()
			if h.f.zipHits.Load() == 0 {
				t.Fatal("the run was not full")
			}
			st, err := h.st.SourceState("osv:npm")
			if err != nil {
				t.Fatal(err)
			}
			if st.Cursor != before {
				t.Fatalf("cursor %q, want the old cursor %q", st.Cursor, before)
			}
			got := readExtra(st.Extra)
			if got.ConverterVersion != converterVersion || len(got.AtCursor) != 1 || got.AtCursor[0] != "A-4" {
				t.Fatalf("state extra %+v, want the IDs [A-4] and version %d", got, converterVersion)
			}
		})
	}
}
