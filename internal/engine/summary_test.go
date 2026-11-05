package engine

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/match"
)

// seedCriticalApp saves a scan output with one critical, exposed Mac app
// finding, which has tier notify but is no alert, so it is a summary item.
func seedCriticalApp(t *testing.T, dir string, now time.Time) finding.Finding {
	t.Helper()
	f := finding.Finding{
		Key:        "app|exposedapp|1.0|CVE-2026-0001",
		Component:  inventory.Component{Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "exposedapp", Version: "1.0"},
		VulnID:     "CVE-2026-0001",
		Kind:       finding.KindVuln,
		Severity:   feed.Severity{Level: feed.SeverityCritical},
		Exposed:    true,
		Confidence: match.Certain,
		FirstSeen:  now,
	}
	f.Facts = finding.FactsOf(f)
	f.Tier = finding.Tier(f.Facts)
	if f.Tier != finding.Notify {
		t.Fatalf("seed tier = %q, want notify", f.Tier)
	}
	out := finding.NewOutput()
	out.Generated = now
	out.Findings = []finding.Finding{f}
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveOutput(body, now); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSummaryRecordsOnlyWhenDueAndAsked(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	f := seedCriticalApp(t, dir, now.Add(-time.Hour))
	o := Options{DataDir: dir}

	// Without record nothing is written, so a second look is the same.
	for range 2 {
		s, err := Summary(o, false, now)
		if err != nil {
			t.Fatal(err)
		}
		if !s.Due || len(s.New) != 1 || len(s.New[0].FindingKeys) != 1 || s.New[0].FindingKeys[0] != f.Key {
			t.Fatalf("summary = %+v, want the finding as new", s)
		}
	}
	if st := readState(t, dir); !st.LastSummary.IsZero() {
		t.Fatalf("LastSummary = %v after a read, want zero", st.LastSummary)
	}

	s, err := Summary(o, true, now)
	if err != nil || !s.Due {
		t.Fatalf("record: %+v, %v", s, err)
	}
	st := readState(t, dir)
	if !st.LastSummary.Equal(now) {
		t.Errorf("LastSummary = %v, want %v", st.LastSummary, now)
	}
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := sentRows(db)
	db.Close()
	if err == nil && rows[f.Key].Facts != f.Facts {
		t.Fatalf("recorded facts = %+v, want the facts of the finding %+v", rows[f.Key].Facts, f.Facts)
	}
	if err != nil || rows[f.Key].Channel != finding.ChannelSummary {
		t.Fatalf("rows = %+v, %v; want the finding on the summary channel", rows, err)
	}

	// The same finding is told now. A record that is not due writes nothing,
	// not even the time.
	later := now.Add(time.Hour)
	s, err = Summary(o, true, later)
	if err != nil || s.Due || s.Open != 1 {
		t.Fatalf("second summary = %+v, %v; want not due, 1 open", s, err)
	}
	if st := readState(t, dir); !st.LastSummary.Equal(now) {
		t.Errorf("LastSummary = %v after a summary that was not due, want %v", st.LastSummary, now)
	}
}

func readState(t *testing.T, dir string) edb.AlertState {
	t.Helper()
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st, err := db.AlertState()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSummaryWithNoSavedScanIsErrNoScan(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	empty := t.TempDir()
	withDatabase := t.TempDir()
	db, err := edb.Open(filepath.Join(withDatabase, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	for name, dir := range map[string]string{
		"no data folder": filepath.Join(empty, "gone"), "no database": empty, "no saved output": withDatabase,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Summary(Options{DataDir: dir}, true, now); !errors.Is(err, ErrNoScan) {
				t.Fatalf("err = %v, want ErrNoScan", err)
			}
		})
	}
	if st := readState(t, withDatabase); !st.LastSummary.IsZero() {
		t.Errorf("LastSummary = %v, want nothing recorded", st.LastSummary)
	}
}

func TestSummaryTakesTheEngineLock(t *testing.T) {
	dir := t.TempDir()
	seedCriticalApp(t, dir, time.Date(2026, 11, 5, 8, 0, 0, 0, time.UTC))
	release, err := lock.Acquire(filepath.Join(dir, "engine.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := Summary(Options{DataDir: dir}, false, time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)); !errors.Is(err, lock.ErrLocked) {
		t.Fatalf("err = %v, want lock.ErrLocked", err)
	}
}
