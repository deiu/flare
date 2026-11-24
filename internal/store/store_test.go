package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"modernc.org/sqlite"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func vuln(id string, mod time.Time, summary string, aliases ...string) feed.Entry {
	return feed.Entry{Op: feed.OpPut, ID: id, Vuln: &feed.Record{
		ID: id, Aliases: aliases, Modified: mod, Kind: feed.KindVuln, Summary: summary,
	}}
}

func collectChanges(t *testing.T, s *Store, shard string, after, upTo int64) []feed.Entry {
	t.Helper()
	var out []feed.Entry
	err := s.Changes(shard, after, upTo, func(e feed.Entry) error { out = append(out, e); return nil })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBeginRun(t *testing.T) {
	s := openTemp(t)
	for want := int64(1); want <= 3; want++ {
		got, err := s.BeginRun()
		if err != nil || got != want {
			t.Fatalf("BeginRun = %d, %v; want %d", got, err, want)
		}
	}
}

func TestLastRunSeq(t *testing.T) {
	s := openTemp(t)
	if got, err := s.LastRunSeq(); err != nil || got != 0 {
		t.Fatalf("fresh LastRunSeq = %d, %v; want 0", got, err)
	}
	s.BeginRun()
	s.BeginRun()
	for range 2 {
		if got, err := s.LastRunSeq(); err != nil || got != 2 {
			t.Fatalf("LastRunSeq = %d, %v; want 2 (read only)", got, err)
		}
	}
}

func TestPutDedup(t *testing.T) {
	s := openTemp(t)
	seq, _ := s.BeginRun()
	e := vuln("GHSA-1", time.Unix(100, 0).UTC(), "a")
	if ch, err := s.Put("osv", "sh", e, seq); err != nil || !ch {
		t.Fatalf("first put changed=%v err=%v", ch, err)
	}
	if ch, err := s.Put("osv", "sh", e, seq); err != nil || ch {
		t.Fatalf("second put changed=%v err=%v", ch, err)
	}
	if got := collectChanges(t, s, "sh", 0, seq); len(got) != 1 {
		t.Fatalf("changes = %d, want 1", len(got))
	}
	e2 := vuln("GHSA-1", time.Unix(200, 0).UTC(), "a")
	if ch, err := s.Put("osv", "sh", e2, seq); err != nil || ch {
		t.Fatalf("modified-only put changed=%v err=%v", ch, err)
	}
	if e2.Vuln.Modified != time.Unix(200, 0).UTC() {
		t.Fatal("caller value mutated")
	}
	e3 := vuln("GHSA-1", time.Unix(300, 0).UTC(), "b")
	if ch, err := s.Put("osv", "sh", e3, seq); err != nil || !ch {
		t.Fatalf("content change changed=%v err=%v", ch, err)
	}
}

func TestChangesLatestState(t *testing.T) {
	s := openTemp(t)
	if _, err := s.Put("osv", "sh", vuln("X", time.Unix(1, 0).UTC(), "one"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put("osv", "sh", vuln("X", time.Unix(2, 0).UTC(), "two"), 2); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Delete("osv", "sh", "X", 3); err != nil || !ok {
		t.Fatalf("delete ok=%v err=%v", ok, err)
	}
	got := collectChanges(t, s, "sh", 0, 3)
	if len(got) != 1 || got[0].Op != feed.OpDel || got[0].ID != "X" || got[0].Vuln != nil {
		t.Fatalf("Changes(0,3) = %+v", got)
	}
	got = collectChanges(t, s, "sh", 0, 2)
	if len(got) != 1 || got[0].Op != feed.OpPut || got[0].Vuln.Summary != "two" ||
		!got[0].Vuln.Modified.Equal(time.Unix(2, 0)) {
		t.Fatalf("Changes(0,2) = %+v", got)
	}
	if got = collectChanges(t, s, "sh", 3, 3); len(got) != 0 {
		t.Fatalf("Changes(3,3) = %+v", got)
	}
	if ok, err := s.Delete("osv", "sh", "X", 4); err != nil || ok {
		t.Fatalf("second delete ok=%v err=%v", ok, err)
	}
}

func TestAll(t *testing.T) {
	s := openTemp(t)
	s.Put("a", "sh", vuln("B", time.Unix(1, 0).UTC(), "b"), 1)
	s.Put("b", "sh", vuln("A", time.Unix(1, 0).UTC(), "a"), 1)
	s.Put("b", "other", vuln("C", time.Unix(1, 0).UTC(), "c"), 1)
	var ids []string
	if err := s.All("sh", func(e feed.Entry) error { ids = append(ids, e.ID); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "A" || ids[1] != "B" {
		t.Fatalf("All = %v", ids)
	}
}

func TestDeleteMissingScopedBySource(t *testing.T) {
	s := openTemp(t)
	m := time.Unix(1, 0).UTC()
	s.Put("cvelist", "flare-runtime", vuln("C1", m, "x"), 1)
	s.Put("nodejs", "flare-runtime", vuln("N1", m, "x"), 1)
	s.Put("nodejs", "flare-runtime", vuln("N2", m, "x"), 1)
	n, err := s.DeleteMissing("nodejs", "flare-runtime", map[string]struct{}{}, 2)
	if err != nil || n != 2 {
		t.Fatalf("DeleteMissing = %d, %v", n, err)
	}
	var ids []string
	s.All("flare-runtime", func(e feed.Entry) error { ids = append(ids, e.ID); return nil })
	if len(ids) != 1 || ids[0] != "C1" {
		t.Fatalf("remaining = %v", ids)
	}
	n, err = s.DeleteMissing("cvelist", "flare-runtime", map[string]struct{}{"C1": {}}, 3)
	if err != nil || n != 0 {
		t.Fatalf("keep-seen DeleteMissing = %d, %v", n, err)
	}
}

func TestShards(t *testing.T) {
	s := openTemp(t)
	m := time.Unix(1, 0).UTC()
	s.Put("a", "s2", vuln("1", m, "x"), 1)
	s.Put("a", "s1", vuln("2", m, "x"), 1)
	s.Put("b", "s3", vuln("3", m, "x"), 1)
	all, _ := s.Shards()
	if len(all) != 3 || all[0] != "s1" || all[2] != "s3" {
		t.Fatalf("Shards = %v", all)
	}
	of, _ := s.ShardsOf("a")
	if len(of) != 2 || of[0] != "s1" || of[1] != "s2" {
		t.Fatalf("ShardsOf = %v", of)
	}
	// A shard whose records were all deleted still has pending changes.
	s.Delete("b", "s3", "3", 2)
	if of, _ = s.ShardsOf("b"); len(of) != 1 || of[0] != "s3" {
		t.Fatalf("ShardsOf(b) after delete = %v", of)
	}
}

func TestPruneChanges(t *testing.T) {
	s := openTemp(t)
	m := time.Unix(1, 0).UTC()
	s.Put("a", "sh", vuln("1", m, "x"), 1)
	s.Put("a", "sh", vuln("2", m, "x"), 2)
	s.Put("a", "sh", vuln("3", m, "x"), 3)
	if err := s.PruneChanges(2); err != nil {
		t.Fatal(err)
	}
	got := collectChanges(t, s, "sh", 0, 3)
	if len(got) != 1 || got[0].ID != "3" {
		t.Fatalf("after prune = %+v", got)
	}
	n := 0
	s.All("sh", func(feed.Entry) error { n++; return nil })
	if n != 3 {
		t.Fatalf("records after prune = %d, want 3", n)
	}
}

// The drop check subtracts withdrawals (R785), so only a withdrawal that still
// stands may count: not a plain delete, not a record that came back, and not
// one after the seq that the check compares with.
func TestWithdrawnBetweenCountsOnlyWithdrawalsThatStand(t *testing.T) {
	s := openTemp(t)
	m := time.Unix(1, 0).UTC()
	for _, id := range []string{"a", "b", "c", "d"} {
		if _, err := s.Put("osv", "s", vuln(id, m, "x"), 1); err != nil {
			t.Fatal(err)
		}
	}
	steps := []struct {
		withdraw bool
		id       string
		seq      int64
	}{{true, "a", 2}, {false, "b", 2}, {true, "c", 2}, {true, "d", 4}}
	for _, st := range steps {
		del := s.Delete
		if st.withdraw {
			del = s.Withdraw
		}
		if ok, err := del("osv", "s", st.id, st.seq); err != nil || !ok {
			t.Fatalf("delete %s: %v, %v", st.id, ok, err)
		}
	}
	if _, err := s.Put("osv", "s", vuln("c", m, "back"), 3); err != nil {
		t.Fatal(err)
	}
	between := func(after, upTo int64) map[string]int64 {
		t.Helper()
		got, err := s.WithdrawnBetween(after, upTo)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got, want := between(1, 3), map[string]int64{"s": 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("WithdrawnBetween(1, 3) = %v, want %v (a only)", got, want)
	}
	if got, want := between(1, 4), map[string]int64{"s": 2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("WithdrawnBetween(1, 4) = %v, want %v (a and d)", got, want)
	}
	// A withdrawal is an ordinary del for the feed.
	if got := collectChanges(t, s, "s", 3, 4); len(got) != 1 || got[0].ID != "d" || got[0].Op != feed.OpDel {
		t.Fatalf("changes of seq 4 = %+v, want one del of d", got)
	}
	if got, want := between(2, 4), map[string]int64{"s": 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("WithdrawnBetween(2, 4) = %v, want %v (d only)", got, want)
	}
	// The publish prunes the change log before the upload of the same run
	// reads the withdrawals, so that prune must not touch them.
	if err := s.PruneChanges(4); err != nil {
		t.Fatal(err)
	}
	if got, want := between(1, 4), map[string]int64{"s": 2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after PruneChanges(4): WithdrawnBetween(1, 4) = %v, want %v", got, want)
	}
	if err := s.PruneWithdrawals(2); err != nil {
		t.Fatal(err)
	}
	if got, want := between(0, 4), map[string]int64{"s": 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after PruneWithdrawals(2): WithdrawnBetween(0, 4) = %v, want %v (d only)", got, want)
	}
}

func TestSourceAndPublishState(t *testing.T) {
	s := openTemp(t)
	if st, err := s.SourceState("nvd"); err != nil || st != (State{}) {
		t.Fatalf("missing source state = %+v, %v", st, err)
	}
	want := State{ETag: "e", LastModified: "lm", Cursor: "c", Extra: "x"}
	if err := s.SetSourceState("nvd", want); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.SourceState("nvd"); st != want {
		t.Fatalf("source state = %+v", st)
	}
	if p, err := s.PublishState("sh"); err != nil || p.SnapshotSeq != 0 || p.Deltas != nil {
		t.Fatalf("missing publish state = %+v, %v", p, err)
	}
	p := PublishState{
		SnapshotSeq: 5, LastPublishedSeq: 7,
		Snapshot:        feed.FileRef{Path: "p", SHA256: "h", Size: 3, Seq: 5},
		SnapshotCreated: time.Unix(50, 0).UTC(),
		Deltas:          []feed.DeltaRef{{From: 5, To: 7, Path: "d", Created: time.Unix(60, 0).UTC()}},
	}
	if err := s.SetPublishState("sh", p); err != nil {
		t.Fatal(err)
	}
	got, _ := s.PublishState("sh")
	if got.SnapshotSeq != 5 || got.LastPublishedSeq != 7 || got.Snapshot != p.Snapshot ||
		!got.SnapshotCreated.Equal(p.SnapshotCreated) || len(got.Deltas) != 1 || got.Deltas[0].To != 7 {
		t.Fatalf("publish state = %+v", got)
	}
}

func TestPublishedShards(t *testing.T) {
	s := openTemp(t)
	if got, err := s.PublishedShards(); err != nil || len(got) != 0 {
		t.Fatalf("empty store = %v, %v", got, err)
	}
	for _, sh := range []string{"pypi", "npm"} {
		if err := s.SetPublishState(sh, PublishState{LastPublishedSeq: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetPublishState("npm", PublishState{LastPublishedSeq: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put("osv", "go", vuln("GO-1", time.Unix(1, 0).UTC(), "x"), 1); err != nil {
		t.Fatal(err)
	}
	got, err := s.PublishedShards()
	if err != nil || len(got) != 2 || got[0] != "npm" || got[1] != "pypi" {
		t.Fatalf("PublishedShards = %v, %v", got, err)
	}
}

func TestCVEFactsOnlyReferencedOrKEV(t *testing.T) {
	s := openTemp(t)
	sev := func(l string) feed.Severity { return feed.Severity{Level: l, Source: "cna"} }
	err := s.SetCVESeverities([]CVESeverity{
		{CVE: "CVE-1", CNA: sev("high")},
		{CVE: "CVE-2", CNA: sev("low"), ADP: sev("medium")},
		{CVE: "CVE-3", CNA: sev("critical")},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Put("osv", "sh", vuln("GHSA-1", time.Unix(1, 0).UTC(), "x", "CVE-1", "GHSA-zzz"), 1)
	if err := s.ReplaceKEV(map[string]feed.KEVInfo{"CVE-2": {DateAdded: "2024-01-01", Ransomware: true}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceAppleExploited([]string{"CVE-1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceEPSS([]EPSSRow{{CVE: "CVE-1", EPSS: 0.5, Percentile: 0.9}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNVDSeverity("CVE-1", sev("medium"), time.Unix(99, 0).UTC()); err != nil {
		t.Fatal(err)
	}
	got := map[string]CVEFacts{}
	if err := s.CVEFacts(func(f CVEFacts) error { got[f.CVE] = f; return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["CVE-1"].CVE == "" || got["CVE-2"].CVE == "" {
		t.Fatalf("facts = %+v", got)
	}
	f1, f2 := got["CVE-1"], got["CVE-2"]
	if f1.CNA.Level != "high" || f1.ADP.Level != "unknown" || f1.NVD.Level != "medium" ||
		!f1.NVDChecked.Equal(time.Unix(99, 0)) || f1.KEV != nil || !f1.AppleExploited ||
		f1.EPSS != 0.5 || f1.Percentile != 0.9 {
		t.Fatalf("CVE-1 = %+v", f1)
	}
	if f2.KEV == nil || !f2.KEV.Ransomware || f2.ADP.Level != "medium" || f2.AppleExploited || !f2.NVDChecked.IsZero() {
		t.Fatalf("CVE-2 = %+v", f2)
	}
	// Replacing KEV drops old entries; deleting the record drops the reference.
	s.ReplaceKEV(map[string]feed.KEVInfo{})
	s.Delete("osv", "sh", "GHSA-1", 2)
	n := 0
	s.CVEFacts(func(CVEFacts) error { n++; return nil })
	if n != 0 {
		t.Fatalf("facts after clearing = %d", n)
	}
}

func TestCVEFactsNameTheShardsThatReferenceEachCVE(t *testing.T) {
	s := openTemp(t)
	if err := s.SetCVESeverities([]CVESeverity{{CVE: "CVE-1", CNA: feed.Severity{Level: "high", Source: "cna"}}}); err != nil {
		t.Fatal(err)
	}
	// Two records of one shard name CVE-1, so the shard is named once.
	for _, r := range []struct{ shard, id string }{{"npm", "GHSA-1"}, {"npm", "GHSA-2"}, {"debian-12", "DSA-1"}} {
		if _, err := s.Put("osv", r.shard, vuln(r.id, time.Unix(1, 0).UTC(), "x", "CVE-1"), 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ReplaceKEV(map[string]feed.KEVInfo{"CVE-2": {DateAdded: "2024-01-01"}}); err != nil {
		t.Fatal(err)
	}
	got := map[string]CVEFacts{}
	if err := s.CVEFacts(func(f CVEFacts) error { got[f.CVE] = f; return nil }); err != nil {
		t.Fatal(err)
	}
	if want := []string{"debian-12", "npm"}; !slices.Equal(got["CVE-1"].Shards, want) {
		t.Fatalf("CVE-1 shards = %v, want %v", got["CVE-1"].Shards, want)
	}
	if got["CVE-2"].CVE == "" || got["CVE-2"].Shards != nil {
		t.Fatalf("CVE-2 = %+v, want its facts with nil shards", got["CVE-2"])
	}
}

// commitCount counts the commits of every SQLite connection that opens after
// countCommits ran, so that a test can say how many transactions a call made
// without timing it.
var commitCount atomic.Int64
var countCommitsOnce sync.Once

func countCommits(t *testing.T) {
	t.Helper()
	countCommitsOnce.Do(func() {
		sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
			if h, ok := conn.(sqlite.HookRegisterer); ok {
				h.RegisterCommitHook(func() int32 {
					commitCount.Add(1)
					return 0
				})
			}
			return nil
		})
	})
}

// ReplaceEPSS must write all rows in one transaction: a commit for each row
// would make the daily EPSS replace of about 300,000 rows take minutes. The
// test counts commits, which does not depend on the speed of the machine.
func TestReplaceEPSSBatch(t *testing.T) {
	countCommits(t)
	s := openTemp(t)
	const total = 20000
	rows := make([]EPSSRow, total)
	for i := range rows {
		rows[i] = EPSSRow{CVE: "CVE-2024-" + strconv.Itoa(i), EPSS: 0.1, Percentile: 0.2}
	}
	before := commitCount.Load()
	if err := s.ReplaceEPSS(rows); err != nil {
		t.Fatal(err)
	}
	if got := commitCount.Load() - before; got != 1 {
		t.Fatalf("ReplaceEPSS made %d commits for %d rows, want 1", got, total)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM cve_facts WHERE epss > 0`).Scan(&n); err != nil || n != total {
		t.Fatalf("rows = %d, %v", n, err)
	}
	// A second replace zeroes CVEs that left the feed.
	if err := s.ReplaceEPSS(rows[:10]); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM cve_facts WHERE epss > 0`).Scan(&n); err != nil || n != 10 {
		t.Fatalf("rows after second replace = %d, %v", n, err)
	}
}

func TestCVEFactsCallbackMayPut(t *testing.T) {
	s := openTemp(t)
	s.Put("osv", "sh", vuln("G", time.Unix(1, 0).UTC(), "x", "CVE-1"), 1)
	s.SetCVESeverities([]CVESeverity{{CVE: "CVE-1", CNA: feed.Severity{Level: "high"}}})
	done := make(chan error, 1)
	go func() {
		done <- s.CVEFacts(func(f CVEFacts) error {
			_, err := s.Put("sig", "signals", feed.Entry{ID: f.CVE, Signal: &feed.Signal{CVE: f.CVE}}, 2)
			return err
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CVEFacts callback calling Put deadlocked")
	}
	if got := collectChanges(t, s, "signals", 0, 2); len(got) != 1 || got[0].Op != feed.OpPut {
		t.Fatalf("signals = %+v", got)
	}
}

func TestAllCallbackMayDelete(t *testing.T) {
	s := openTemp(t)
	m := time.Unix(1, 0).UTC()
	for _, id := range []string{"A", "B", "C"} {
		s.Put("osv", "sh", vuln(id, m, "x"), 1)
	}
	done := make(chan error, 1)
	seen := 0
	go func() {
		done <- s.All("sh", func(e feed.Entry) error {
			seen++
			_, err := s.Delete("osv", "sh", e.ID, 2)
			return err
		})
	}()
	select {
	case err := <-done:
		if err != nil || seen != 3 {
			t.Fatalf("err=%v seen=%d", err, seen)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("All callback calling Delete deadlocked")
	}
	n := 0
	s.All("sh", func(feed.Entry) error { n++; return nil })
	if n != 0 {
		t.Fatalf("records left = %d", n)
	}
}

func TestPutForcesOpPut(t *testing.T) {
	s := openTemp(t)
	e := vuln("A", time.Unix(1, 0).UTC(), "x")
	e.Op = ""
	s.Put("osv", "sh", e, 1)
	got := collectChanges(t, s, "sh", 0, 1)
	if len(got) != 1 || got[0].Op != feed.OpPut {
		t.Fatalf("got %+v", got)
	}
}

// skipSlow skips a large test under -short or the race detector, so that
// `go test -race ./...` stays fast. The plain `go test ./...` runs it.
func skipSlow(t *testing.T) {
	t.Helper()
	if testing.Short() || raceEnabled {
		t.Skip("slow: skipped under -short and -race")
	}
}

func TestPutThroughput(t *testing.T) {
	skipSlow(t)
	s := openTemp(t)
	m := time.Unix(1, 0).UTC()
	start := time.Now()
	for i := 0; i < 100000; i++ {
		id := "GHSA-" + strconv.Itoa(i)
		if _, err := s.Put("osv", "sh", vuln(id, m, "x", "CVE-2024-"+strconv.Itoa(i)), 1); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("100000 sequential Put calls: %v", time.Since(start))
}

func TestReaderIsReadOnly(t *testing.T) {
	s := openTemp(t)
	if _, err := s.rd.Exec(`INSERT INTO run_seq (id, seq) VALUES (1, 1)`); err == nil {
		t.Fatal("write through reader succeeded")
	}
}

func TestPing(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(); err != nil {
		t.Fatalf("Ping on an open store = %v", err)
	}
	s.Close()
	if err := s.Ping(); err == nil {
		t.Fatal("Ping on a closed store = nil, want an error")
	}
}

// One shard cannot hold the same ID from two sources: the change log and the
// published files key records by ID only.
func TestPutRejectsIDOfAnotherSource(t *testing.T) {
	s := openTemp(t)
	m := time.Unix(1, 0).UTC()
	if _, err := s.Put("cvelist", "flare-runtime", vuln("CVE-1", m, "x"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put("nodejs", "flare-runtime", vuln("CVE-1", m, "y"), 1); !errors.Is(err, ErrIDTaken) {
		t.Fatalf("err = %v, want ErrIDTaken", err)
	}
	// The same ID in another shard, and the same source again, are fine.
	if _, err := s.Put("nodejs", "other", vuln("CVE-1", m, "y"), 1); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.Put("cvelist", "flare-runtime", vuln("CVE-1", m, "z"), 2); err != nil || !changed {
		t.Fatalf("update by the owner: changed %v err %v", changed, err)
	}
	var bodies []string
	s.All("flare-runtime", func(e feed.Entry) error { bodies = append(bodies, e.Vuln.Summary); return nil })
	if len(bodies) != 1 || bodies[0] != "z" {
		t.Fatalf("flare-runtime = %v", bodies)
	}
}

func TestTheStoreKeepsEveryGoogleExploitedCVE(t *testing.T) {
	s := openTemp(t)
	// The blog feed keeps only recent posts, so a CVE of a post that left the
	// feed must stay marked.
	if err := s.ReplaceKEV(map[string]feed.KEVInfo{"CVE-A": {}, "CVE-B": {}, "CVE-C": {}}); err != nil {
		t.Fatal(err)
	}
	for _, batch := range [][]string{{"CVE-A"}, {"CVE-B"}, nil} {
		if err := s.AddGoogleExploited(batch); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]bool{}
	if err := s.CVEFacts(func(f CVEFacts) error { got[f.CVE] = f.GoogleExploited; return nil }); err != nil {
		t.Fatal(err)
	}
	if !got["CVE-A"] || !got["CVE-B"] || got["CVE-C"] {
		t.Fatalf("google flags = %v, want A and B only", got)
	}
}

func TestAnOlderStoreGetsTheGoogleColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	// The table as the owner's pipeline.db has it: no google column.
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE cve_facts (
		cve TEXT PRIMARY KEY, cna TEXT NOT NULL DEFAULT '', adp TEXT NOT NULL DEFAULT '',
		nvd TEXT NOT NULL DEFAULT '', nvd_checked INTEGER NOT NULL DEFAULT 0, kev TEXT,
		apple INTEGER NOT NULL DEFAULT 0, epss REAL NOT NULL DEFAULT 0,
		percentile REAL NOT NULL DEFAULT 0) WITHOUT ROWID;
		INSERT INTO cve_facts (cve, kev, apple) VALUES ('CVE-OLD', '{"date_added":"2026-01-01"}', 1)`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open of an older store: %v", err)
	}
	defer s.Close()
	var facts []CVEFacts
	if err := s.CVEFacts(func(f CVEFacts) error { facts = append(facts, f); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0].CVE != "CVE-OLD" || !facts[0].AppleExploited || facts[0].GoogleExploited {
		t.Fatalf("facts = %+v, want the old row kept with no google flag", facts)
	}
	if err := s.AddGoogleExploited([]string{"CVE-OLD"}); err != nil {
		t.Fatal(err)
	}
	// A second Open must not try to add the column again.
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	s2.Close()
}

func TestARecordedRunComesBackWithItsSourcesNewestFirst(t *testing.T) {
	s := openTemp(t)
	start := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	want := RunRecord{
		Start: start, End: start.Add(90 * time.Second), Full: true, Seq: 4,
		Result: ResultPartial, Error: "", Publish: 3 * time.Second, Compact: 1500 * time.Millisecond,
		Sources: []SourceRun{
			{Name: "kev", Duration: 2 * time.Second, Puts: 5, Deletes: 1, Warnings: 2, Requests: 3, Bytes: 12345},
			{Name: "homebrew", Duration: time.Second, Requests: Unknown, Bytes: Unknown},
			{Name: "nvd", Duration: 40 * time.Second, Error: "status 500", Requests: 9, Bytes: 0,
				LimiterWait: 6500 * time.Millisecond, LimiterBlocked: 4, RateLimitBackoff: 14 * time.Second,
				RateLimitStop: true, Skipped: 120},
		},
	}
	if err := s.RecordRun(want); err != nil {
		t.Fatal(err)
	}
	later := want
	later.Start, later.Seq, later.Sources = start.Add(time.Hour), 5, nil
	later.End = later.Start.Add(time.Second)
	if err := s.RecordRun(later); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListRuns(10)
	if err != nil || len(got) != 2 {
		t.Fatalf("ListRuns = %d runs, %v; want 2", len(got), err)
	}
	if got[0].Seq != 5 || got[1].Seq != 4 {
		t.Fatalf("seqs %d, %d; want newest first (5, 4)", got[0].Seq, got[1].Seq)
	}
	if !reflect.DeepEqual(got[1], want) {
		t.Fatalf("run read back = %+v\nwant %+v", got[1], want)
	}
	if one, err := s.ListRuns(1); err != nil || len(one) != 1 || one[0].Seq != 5 {
		t.Fatalf("ListRuns(1) = %+v, %v", one, err)
	}
}

func TestRecordRunDeletesRunsOlderThanRetention(t *testing.T) {
	s := openTemp(t)
	now := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	src := []SourceRun{{Name: "kev", Requests: Unknown, Bytes: Unknown}}
	old := RunRecord{Start: now.Add(-RunRetention - time.Hour), End: now.Add(-RunRetention), Seq: 1, Result: ResultPublished, Sources: src}
	fresh := RunRecord{Start: now.Add(-RunRetention + time.Hour), End: now.Add(-RunRetention + 2*time.Hour), Seq: 2, Result: ResultPublished, Sources: src}
	for _, r := range []RunRecord{old, fresh} {
		// Each is recorded as if at its own time, so retention does not hit the other.
		if err := s.RecordRun(r); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.ListRuns(10); len(got) != 2 {
		t.Fatalf("%d runs before retention, want 2", len(got))
	}
	if err := s.RecordRun(RunRecord{Start: now, End: now, Seq: 3, Result: ResultPublished}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListRuns(10)
	if err != nil || len(got) != 2 || got[0].Seq != 3 || got[1].Seq != 2 {
		t.Fatalf("runs after retention = %+v, %v; want seqs 3 and 2", got, err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM run_sources`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d source rows, %v; want 1 (the old run's rows must go with it)", n, err)
	}
}

func TestReadRunsMakesNoFileAndAddsNoTableToAnOldDatabase(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "none.db")
	if got, err := ReadRuns(missing, 5); err != nil || got != nil {
		t.Fatalf("missing file: %v, %v; want no runs, no error", got, err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ReadRuns created the file: %v", err)
	}

	// A database from an older build: it has tables, but no run history.
	old := filepath.Join(dir, "old.db")
	db, err := sql.Open("sqlite", "file:"+old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE run_seq (id INTEGER PRIMARY KEY, seq INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if got, err := ReadRuns(old, 5); err != nil || got != nil {
		t.Fatalf("old database: %v, %v; want no runs, no error", got, err)
	}
	db, err = sql.Open("sqlite", "file:"+old+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name LIKE 'run%'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("tables after ReadRuns: %d, %v; want only run_seq (no schema step)", n, err)
	}

	s, err := Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	if err := s.RecordRun(RunRecord{Start: start, End: start.Add(time.Second), Seq: 9, Result: ResultPublished}); err != nil {
		t.Fatal(err)
	}
	// Read while the writer is still open, as when the job runs.
	got, err := ReadRuns(filepath.Join(dir, "state.db"), 5)
	if err != nil || len(got) != 1 || got[0].Seq != 9 {
		t.Fatalf("ReadRuns beside an open writer = %+v, %v", got, err)
	}
}

func TestDropShardLeavesNoChangeLog(t *testing.T) {
	s := openTemp(t)
	m := time.Unix(1, 0).UTC()
	// "gone" holds records, a pending change and a publish state; "kept"
	// must come through untouched.
	if _, err := s.Put("osv", "gone", vuln("G-1", m, "x", "CVE-2026-0001"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put("osv", "gone", vuln("G-2", m, "x"), 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put("osv", "kept", vuln("K-1", m, "x", "CVE-2026-0002"), 2); err != nil {
		t.Fatal(err)
	}
	for _, sh := range []string{"gone", "kept"} {
		if _, err := s.Put("osv", sh, vuln("W-"+sh, m, "x"), 1); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Withdraw("osv", sh, "W-"+sh, 2); err != nil {
			t.Fatal(err)
		}
	}
	for _, sh := range []string{"gone", "kept"} {
		if err := s.SetPublishState(sh, PublishState{LastPublishedSeq: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DropShard("gone"); err != nil {
		t.Fatal(err)
	}
	if got := collectChanges(t, s, "gone", 0, 10); len(got) != 0 {
		t.Fatalf("changes of a dropped shard = %+v", got)
	}
	n := 0
	if err := s.All("gone", func(feed.Entry) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("records of a dropped shard = %d", n)
	}
	shards, _ := s.Shards()
	published, _ := s.PublishedShards()
	if len(shards) != 1 || shards[0] != "kept" || len(published) != 1 || published[0] != "kept" {
		t.Fatalf("Shards = %v, PublishedShards = %v", shards, published)
	}
	if got := collectChanges(t, s, "kept", 0, 10); len(got) != 2 {
		t.Fatalf("changes of the kept shard = %+v", got)
	}
	if got, err := s.WithdrawnBetween(0, 10); err != nil || !reflect.DeepEqual(got, map[string]int64{"kept": 1}) {
		t.Fatalf("withdrawals after the drop = %v, %v; want only the kept shard", got, err)
	}
	var aliases int
	if err := s.db.QueryRow(`SELECT count(*) FROM aliases WHERE shard='gone'`).Scan(&aliases); err != nil || aliases != 0 {
		t.Fatalf("aliases of a dropped shard = %d, %v", aliases, err)
	}
	if err := s.DropShard("never-existed"); err != nil {
		t.Fatalf("a shard with no rows is a no-op: %v", err)
	}
}

func TestDropShardFindsAShardThatHasOnlyChangesOrOnlyAPublishState(t *testing.T) {
	m := time.Unix(1, 0).UTC()
	tests := []struct {
		name  string
		setup func(s *Store)
	}{
		{"only a publish state", func(s *Store) {
			s.SetPublishState("gone", PublishState{LastPublishedSeq: 1})
		}},
		{"only pending changes", func(s *Store) {
			s.Put("osv", "gone", vuln("G-1", m, "x"), 1)
			s.Delete("osv", "gone", "G-1", 2)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := openTemp(t)
			tt.setup(s)
			if err := s.DropShard("gone"); err != nil {
				t.Fatal(err)
			}
			shards, _ := s.Shards()
			published, _ := s.PublishedShards()
			if len(shards) != 0 || len(published) != 0 {
				t.Fatalf("Shards = %v, PublishedShards = %v", shards, published)
			}
		})
	}
}

// createOldRuns makes a pipeline.db as a build before the upload columns
// left it: the run history tables with no upload column.
func createOldRuns(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT, start_ms INTEGER NOT NULL, end_ms INTEGER NOT NULL,
		full INTEGER NOT NULL, seq INTEGER NOT NULL, result TEXT NOT NULL, error TEXT NOT NULL DEFAULT '',
		publish_ms INTEGER NOT NULL DEFAULT 0, compact_ms INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE run_sources (
		id INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
		name TEXT NOT NULL, duration_ms INTEGER NOT NULL, puts INTEGER NOT NULL, deletes INTEGER NOT NULL,
		warnings INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '', requests INTEGER, bytes INTEGER,
		limiter_wait_ms INTEGER NOT NULL DEFAULT 0, limiter_blocked INTEGER NOT NULL DEFAULT 0,
		backoff_ms INTEGER NOT NULL DEFAULT 0, rate_limit_stop INTEGER NOT NULL DEFAULT 0,
		skipped INTEGER NOT NULL DEFAULT 0);
		INSERT INTO runs (start_ms, end_ms, full, seq, result) VALUES (1794042000000, 1794042060000, 0, 4, 'published')`); err != nil {
		t.Fatal(err)
	}
}

func TestAnOldStoreGetsTheUploadColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	createOldRuns(t, path)
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open of an older store: %v", err)
	}
	defer s.Close()
	start := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	want := UploadRun{Duration: 1500 * time.Millisecond, Files: 3, Bytes: 4096, Deleted: 2, Error: "put refused"}
	if err := s.RecordRun(RunRecord{Start: start, End: start.Add(time.Minute), Seq: 5, Result: ResultNotUploaded, Upload: want}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListRuns(10)
	if err != nil || len(got) != 2 {
		t.Fatalf("ListRuns = %d runs, %v; want 2", len(got), err)
	}
	if got[0].Upload != want || got[0].Result != ResultNotUploaded {
		t.Fatalf("new run = %+v, want the upload fields back", got[0])
	}
	if got[1].Upload != (UploadRun{}) {
		t.Fatalf("old run upload = %+v, want zero values", got[1].Upload)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open must not add the columns again: %v", err)
	}
	s2.Close()
}

func TestReadRunsReadsADatabaseFromBeforeTheUploadColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	createOldRuns(t, path)
	got, err := ReadRuns(path, 5)
	if err != nil || len(got) != 1 || got[0].Seq != 4 || got[0].Upload != (UploadRun{}) {
		t.Fatalf("ReadRuns = %+v, %v; want the old run with zero upload fields", got, err)
	}
	// Read-only: the columns must still be missing.
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('runs') WHERE name LIKE 'upload%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("upload columns after ReadRuns: %d, %v; want 0 (no migration)", n, err)
	}
}

func TestStartAfterMovesOnlyANewStore(t *testing.T) {
	tests := []struct {
		name    string
		used    bool // a run has already taken a seq
		after   int64
		want    int64
		wantErr bool
	}{
		{"a new store starts at seq+1", false, 41, 42, false},
		{"a new store may start after 0", false, 0, 1, false},
		{"a store with a run is refused", true, 41, 0, true},
		{"a store with a run is refused also for seq 0", true, 0, 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := openTemp(t)
			if tc.used {
				if _, err := s.BeginRun(); err != nil {
					t.Fatal(err)
				}
			}
			err := s.StartAfter(tc.after)
			if tc.wantErr {
				if !errors.Is(err, ErrStoreHasRuns) {
					t.Fatalf("StartAfter = %v, want ErrStoreHasRuns", err)
				}
				if seq, _ := s.BeginRun(); seq != 2 {
					t.Fatalf("a refused StartAfter moved the seq: next = %d, want 2", seq)
				}
				return
			}
			if err != nil {
				t.Fatalf("StartAfter = %v, want no error", err)
			}
			if seq, err := s.BeginRun(); err != nil || seq != tc.want {
				t.Fatalf("BeginRun = %d, %v; want %d", seq, err, tc.want)
			}
		})
	}
}
