package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
)

type testAtom struct {
	ID      string `xml:"id"`
	Title   string `xml:"title"`
	Updated string `xml:"updated"`
	Entries []struct {
		ID      string `xml:"id"`
		Title   string `xml:"title"`
		Updated string `xml:"updated"`
		Content string `xml:"content"`
	} `xml:"entry"`
}

func (e *env) readAtom() testAtom {
	e.t.Helper()
	raw, err := os.ReadFile(filepath.Join(e.out, atomName))
	if err != nil {
		e.t.Fatal(err)
	}
	var a testAtom
	if err := xml.Unmarshal(raw, &a); err != nil {
		e.t.Fatalf("changes.atom is not XML: %v", err)
	}
	return a
}

// body returns the stored changelog body of seq, and false when seq has no row.
func (e *env) body(seq int64) (changeBody, bool) {
	e.t.Helper()
	rows, err := e.st.Changelog(1000)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, r := range rows {
		if r.Seq == seq {
			b, err := parseBody(r.Body)
			if err != nil {
				e.t.Fatal(err)
			}
			return b, true
		}
	}
	return changeBody{}, false
}

func (e *env) putKEV(id string, ransomware bool, seq int64) {
	e.t.Helper()
	sig := feed.Signal{CVE: id, KEV: &feed.KEVInfo{DateAdded: "2026-01-01", Ransomware: ransomware}}
	if _, err := e.st.Put("signals", "kev", feed.Entry{Op: feed.OpPut, ID: id, Signal: &sig}, seq); err != nil {
		e.t.Fatal(err)
	}
}

func TestTheChangelogCountsTheDeltaOfEachShard(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.put("a", "A-2", "one", s1)
	e.put("a", "A-3", "one", s1)
	e.put("b", "B-1", "one", s1)
	e.publish(s1, time.Hour, t0)

	s2 := e.begin()
	e.put("a", "A-1", "changed", s2)
	e.put("a", "A-4", "new", s2)
	e.del("a", "A-3", s2)
	e.publish(s2, time.Hour, t0.Add(time.Minute))

	got, ok := e.body(s2)
	if !ok {
		t.Fatal("seq 2 has no changelog row")
	}
	want := map[string]shardChange{"a": {Puts: 2, Deletes: 1}}
	if !reflect.DeepEqual(got.Shards, want) {
		t.Fatalf("shards = %+v, want %+v (shard b did not change)", got.Shards, want)
	}
}

func TestAFirstSnapshotShowsAsANewSnapshot(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.put("a", "A-2", "one", s1)
	e.publish(s1, time.Hour, t0)

	got, ok := e.body(s1)
	if !ok {
		t.Fatal("seq 1 has no changelog row")
	}
	want := map[string]shardChange{"a": {Snapshot: true, Records: 2}}
	if !reflect.DeepEqual(got.Shards, want) {
		t.Fatalf("shards = %+v, want %+v", got.Shards, want)
	}
}

func TestASeqWithNoChangeGetsNoEntry(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.publish(s1, time.Hour, t0)
	s2 := e.begin()
	e.publish(s2, time.Hour, t0.Add(time.Minute))

	if _, ok := e.body(s2); ok {
		t.Fatal("seq 2 changed nothing but has a row")
	}
	if n := len(e.readAtom().Entries); n != 1 {
		t.Fatalf("entries = %d, want 1", n)
	}
}

func TestTheChangelogKeepsTheNewest100Entries(t *testing.T) {
	e := newEnv(t)
	const runs = 105
	for i := range runs {
		s := e.begin()
		e.put("a", "A-1", fmt.Sprintf("v%d", i), s)
		if err := e.st.AddKEVEntered(s, []string{fmt.Sprintf("CVE-2026-%04d", s)}); err != nil {
			t.Fatal(err)
		}
		e.publish(s, 1000*time.Hour, t0.Add(time.Duration(i)*time.Minute))
	}
	rows, err := e.st.Changelog(1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 100 || rows[0].Seq != runs || rows[99].Seq != runs-99 {
		t.Fatalf("rows = %d, newest %d, oldest %d; want 100 rows from seq %d to %d",
			len(rows), rows[0].Seq, rows[len(rows)-1].Seq, runs, runs-99)
	}
	a := e.readAtom()
	if len(a.Entries) != 100 {
		t.Fatalf("atom entries = %d, want 100", len(a.Entries))
	}
	// A kev entry that no kept row can show is not kept either.
	old, err := e.st.KEVEntered(0, runs-100)
	if err != nil {
		t.Fatal(err)
	}
	if len(old) != 0 {
		t.Fatalf("kev entries of dropped seqs stay: %v", old)
	}
}

func TestTheChangelogIsWellFormedAtom(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.publish(s1, time.Hour, t0)
	s2 := e.begin()
	e.put("a", "A-1", "two", s2)
	e.publish(s2, time.Hour, t0.Add(time.Hour))

	a := e.readAtom()
	sum := sha256.Sum256(e.pub)
	wantID := "urn:flare-feed:" + hex.EncodeToString(sum[:])[:16]
	if a.ID != wantID {
		t.Fatalf("feed id = %q, want %q", a.ID, wantID)
	}
	if len(a.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(a.Entries))
	}
	check := func(what, id, title, updated string) {
		t.Helper()
		if id == "" || title == "" {
			t.Errorf("%s has no id or title", what)
		}
		if _, err := time.Parse(time.RFC3339, updated); err != nil {
			t.Errorf("%s updated %q is not RFC 3339: %v", what, updated, err)
		}
		// The feed can move, so no id may name a host (spec 5.2).
		if strings.Contains(id, "/") || strings.Contains(id, "http") {
			t.Errorf("%s id %q names a host", what, id)
		}
	}
	check("feed", a.ID, a.Title, a.Updated)
	for i, en := range a.Entries {
		check(fmt.Sprintf("entry %d", i), en.ID, en.Title, en.Updated)
		if !strings.HasPrefix(en.ID, wantID+":seq:") {
			t.Errorf("entry id %q does not extend the feed id", en.ID)
		}
	}
	// Newest first, and the feed is as new as its newest entry.
	if a.Entries[0].ID != wantID+":seq:2" || a.Updated != a.Entries[0].Updated {
		t.Errorf("order or updated wrong: %+v", a)
	}
}

func TestTheChangelogNamesTheCVEsThatEnteredKEV(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.putKEV("CVE-2026-0001", false, s1)
	// The first snapshot of kev holds this CVE, so the entry does not list it.
	if err := e.st.AddKEVEntered(s1, []string{"CVE-2026-0001"}); err != nil {
		t.Fatal(err)
	}
	e.publish(s1, time.Hour, t0)

	s2 := e.begin()
	e.putKEV("CVE-2026-0002", false, s2)
	if err := e.st.AddKEVEntered(s2, []string{"CVE-2026-0002"}); err != nil {
		t.Fatal(err)
	}
	e.publish(s2, time.Hour, t0.Add(time.Minute))

	// A new ransomware flag on a listed entry changes kev but is not new.
	s3 := e.begin()
	e.putKEV("CVE-2026-0002", true, s3)
	e.publish(s3, time.Hour, t0.Add(2*time.Minute))

	for seq, want := range map[int64][]string{s1: nil, s2: {"CVE-2026-0002"}, s3: nil} {
		got, ok := e.body(seq)
		if !ok {
			t.Fatalf("seq %d has no row", seq)
		}
		if !reflect.DeepEqual(got.NewKEV, want) {
			t.Errorf("seq %d new kev = %v, want %v", seq, got.NewKEV, want)
		}
	}
}

func TestACVEThatEnteredKEVInARefusedRunIsNamedByTheNextPublish(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.putKEV("CVE-2026-0001", false, s1)
	e.publish(s1, time.Hour, t0)

	// This run entered a CVE but its publish never happened.
	s2 := e.begin()
	e.putKEV("CVE-2026-0002", false, s2)
	if err := e.st.AddKEVEntered(s2, []string{"CVE-2026-0002"}); err != nil {
		t.Fatal(err)
	}
	s3 := e.begin()
	e.publish(s3, time.Hour, t0.Add(time.Minute))

	got, ok := e.body(s3)
	if !ok || !reflect.DeepEqual(got.NewKEV, []string{"CVE-2026-0002"}) {
		t.Fatalf("seq 3 row = %+v, ok = %v; want the CVE of the unpublished seq 2", got, ok)
	}
}

func TestAChangelogFailureDoesNotFailThePublish(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	// A folder where the file must go makes the rename of changes.atom fail.
	blocker := filepath.Join(e.out, atomName)
	if err := os.MkdirAll(filepath.Join(blocker, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := Publish(e.st, e.out, s1, e.key, time.Hour, t0, false, Fields{})
	if !errors.Is(err, ErrChangelog) {
		t.Fatalf("err = %v, want ErrChangelog", err)
	}
	if m.Seq != s1 {
		t.Fatalf("manifest seq = %d, want %d", m.Seq, s1)
	}
	e.checkDisk(m)
	if p, _ := e.st.PublishState("a"); p.LastPublishedSeq != s1 {
		t.Fatalf("publish state not saved: %+v", p)
	}
}

// The title and the lines of an entry are for people, so their text is the
// contract here.
func TestAnEntryTellsPeopleWhatChanged(t *testing.T) {
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("CVE-2026-%04d", i+1)
		}
		return out
	}
	tests := []struct {
		name        string
		body        changeBody
		title       string
		lines       []string
		listedKEV   int
		wantMoreTag string
	}{
		{
			name: "a delta shard and a snapshot shard",
			body: changeBody{Shards: map[string]shardChange{
				"epss": {Puts: 3, Deletes: 1},
				"kev":  {Snapshot: true, Records: 7},
			}},
			title: "Feed 9: 11 records changed",
			lines: []string{"epss: 3 put, 1 deleted", "kev: new snapshot, 7 records"},
		},
		{
			name:  "one record and one new KEV entry use the singular",
			body:  changeBody{Shards: map[string]shardChange{"kev": {Puts: 1}}, NewKEV: ids(1)},
			title: "Feed 9: 1 record changed, 1 new KEV entry",
			lines: []string{"kev: 1 put, 0 deleted", "New in kev: CVE-2026-0001"},
		},
		{
			name:        "more than 50 new KEV entries are cut and counted",
			body:        changeBody{Shards: map[string]shardChange{"kev": {Puts: 53}}, NewKEV: ids(53)},
			title:       "Feed 9: 53 records changed, 53 new KEV entries",
			lines:       []string{"kev: 53 put, 0 deleted"},
			listedKEV:   50,
			wantMoreTag: " and 3 more",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := entryTitle(9, tt.body); got != tt.title {
				t.Errorf("title = %q, want %q", got, tt.title)
			}
			content := entryContent(tt.body)
			got := strings.Split(content, "\n")
			for i, want := range tt.lines {
				if got[i] != want {
					t.Errorf("line %d = %q, want %q", i, got[i], want)
				}
			}
			if tt.listedKEV == 0 {
				return
			}
			last := got[len(got)-1]
			if n := strings.Count(last, "CVE-2026-"); n != tt.listedKEV {
				t.Errorf("listed %d IDs, want %d", n, tt.listedKEV)
			}
			if !strings.HasSuffix(last, tt.wantMoreTag) {
				t.Errorf("last line %q does not end with %q", last, tt.wantMoreTag)
			}
		})
	}
}

func TestTheCleanupRemovesStaleChangelogTempFiles(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	e.publish(s1, time.Hour, t0)
	stale := filepath.Join(e.out, "."+atomName+tmpMarker+"123")
	if err := os.WriteFile(stale, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s2 := e.begin()
	e.put("a", "A-1", "two", s2)
	e.publish(s2, time.Hour, t0.Add(time.Minute))
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale temp file stays: %v", err)
	}
}
