package edb

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestMarksKeepOneVerdictPerScopeValueAndWho(t *testing.T) {
	t1 := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	mark := func(who, verdict, reason string) MarkRecord {
		return MarkRecord{Scope: "vuln", Value: "CVE-2021-23337", Who: who, Verdict: verdict, Reason: reason,
			Date: t1, Tier: "list", Facts: json.RawMessage(`{"severity":"critical"}`)}
	}
	d := openTemp(t)
	for _, m := range []MarkRecord{
		mark("owner", "irrelevant", "first"),
		mark("owner", "irrelevant", "second"), // replaces the first
		mark("builder", "accepted", "backport"),
	} {
		if err := d.AddMark(m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := d.Marks()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("marks = %+v, want the owner mark and the builder review", got)
	}
	byWho := map[string]MarkRecord{}
	for _, m := range got {
		byWho[m.Who] = m
	}
	if o := byWho["owner"]; o.Reason != "second" || !o.Date.Equal(t1) || o.Tier != "list" || string(o.Facts) != `{"severity":"critical"}` {
		t.Errorf("owner mark = %+v, want the second one with its date, tier and facts", o)
	}

	// A delete names the verdict, so removing an irrelevant mark can never
	// remove a review of the same person, and the reverse.
	if err := d.DeleteMark("vuln", "CVE-2021-23337", "owner", "accepted"); !errors.Is(err, ErrNoMark) {
		t.Errorf("delete with another verdict error = %v, want ErrNoMark", err)
	}
	// The owner removes only the owner's own mark; the review stays.
	if err := d.DeleteMark("vuln", "CVE-2021-23337", "owner", "irrelevant"); err != nil {
		t.Fatal(err)
	}
	if got, err = d.Marks(); err != nil || len(got) != 1 || got[0].Who != "builder" {
		t.Errorf("marks after the delete = %+v (err %v), want only the builder review", got, err)
	}
	if err := d.DeleteMark("vuln", "CVE-2021-23337", "owner", "irrelevant"); !errors.Is(err, ErrNoMark) {
		t.Errorf("second delete error = %v, want ErrNoMark", err)
	}
}
