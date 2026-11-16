package edb

import (
	"reflect"
	"testing"
	"time"
)

func TestImageFlawsShownKeepTheEarliestTimeAndDropOnlyWhenAsked(t *testing.T) {
	d := openTemp(t)
	// t1 is half a second before t2, so the RFC 3339 text of t1 sorts after
	// the text of t2: only a compare of times keeps t1.
	t1 := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(500 * time.Millisecond)
	t3 := t1.Add(time.Hour)
	t4 := t1.Add(48 * time.Hour)
	read := func() []ImageFlawRow {
		t.Helper()
		got, err := d.ImageFlawsShown()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	save := func(rows []ImageFlawRow, dropOthers bool) {
		t.Helper()
		if err := d.SaveImageFlawsShown(rows, dropOthers); err != nil {
			t.Fatal(err)
		}
	}

	save([]ImageFlawRow{{Ref: "a", Flaw: "CVE-1", FirstShown: t2}}, false)
	save([]ImageFlawRow{{Ref: "a", Flaw: "CVE-1", FirstShown: t1}, {Ref: "a", Flaw: "CVE-2", FirstShown: t3}}, false)
	want := []ImageFlawRow{{Ref: "a", Flaw: "CVE-1", FirstShown: t1}, {Ref: "a", Flaw: "CVE-2", FirstShown: t3}}
	if got := read(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after an earlier time: %+v, want %+v", got, want)
	}

	save([]ImageFlawRow{{Ref: "a", Flaw: "CVE-1", FirstShown: t4}}, false)
	if got := read(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after a later time with no drop: %+v, want %+v", got, want)
	}

	save([]ImageFlawRow{{Ref: "a", Flaw: "CVE-1", FirstShown: t4}}, true)
	want = []ImageFlawRow{{Ref: "a", Flaw: "CVE-1", FirstShown: t1}}
	if got := read(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after a save that drops the others: %+v, want %+v", got, want)
	}
}
