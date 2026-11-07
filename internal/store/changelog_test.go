package store

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestTrimmingTheChangelogDropsTheKEVEntriesOfDroppedRows(t *testing.T) {
	s := openTemp(t)
	at := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	for seq := int64(1); seq <= 5; seq++ {
		if err := s.SetChangelog(seq, at.Add(time.Duration(seq)*time.Hour), `{}`); err != nil {
			t.Fatal(err)
		}
		if err := s.AddKEVEntered(seq, []string{fmt.Sprintf("CVE-2026-%04d", seq)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.TrimChangelog(3); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Changelog(10)
	if err != nil {
		t.Fatal(err)
	}
	// The count and the order are checked through publish; this test keeps
	// the time round trip and the kev entries that go with the dropped rows.
	if len(rows) == 0 || !rows[0].Generated.Equal(at.Add(5*time.Hour)) {
		t.Fatalf("rows = %+v", rows)
	}
	got, err := s.KEVEntered(0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"CVE-2026-0003", "CVE-2026-0004", "CVE-2026-0005"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("kev entries = %v, want %v", got, want)
	}
}

func TestKEVEntriesAreReadByTheSeqRange(t *testing.T) {
	s := openTemp(t)
	for seq := int64(1); seq <= 3; seq++ {
		if err := s.AddKEVEntered(seq, []string{fmt.Sprintf("CVE-2026-%04d", seq)}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.KEVEntered(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"CVE-2026-0002"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("kev entries in (1, 2] = %v, want %v", got, want)
	}
}

func TestIDsListsTheRecordsOfOneSourceInOneShard(t *testing.T) {
	s := openTemp(t)
	if _, err := s.Put("osv", "kev", vuln("A", time.Time{}, "x"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put("osv", "npm", vuln("B", time.Time{}, "x"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put("other", "kev", vuln("C", time.Time{}, "x"), 1); err != nil {
		t.Fatal(err)
	}
	got, err := s.IDs("osv", "kev")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["A"]; !ok || len(got) != 1 {
		t.Fatalf("ids = %v, want only A", got)
	}
}
