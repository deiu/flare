package edb

import (
	"maps"
	"slices"
	"testing"
	"time"
)

func TestSaveFindingsKeepsFirstSeenAndDropsOnlyCoveredFindings(t *testing.T) {
	t1 := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	t2 := t1.Add(24 * time.Hour)
	row := func(key, path string, seen time.Time) StoredFinding {
		return StoredFinding{Key: key, Area: "code", Path: path, FirstSeen: seen, JSON: []byte(`{}`)}
	}
	tests := []struct {
		name     string
		covered  func(key, area, path string) bool
		wantKeys []string
	}{
		{"a scan that covers nothing keeps the findings it did not see", nil, []string{"a", "b"}},
		{"a scan drops the findings it did not see where it covered", func(key, area, path string) bool { return true }, []string{"a"}},
		{"a scan keeps the findings outside what it covered", func(key, area, path string) bool { return path == "/repo-a/x" }, []string{"a", "b"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := openTemp(t)
			if err := d.SaveFindings([]StoredFinding{row("a", "/repo-a/x", t1), row("b", "/repo-b/x", t1)}, nil); err != nil {
				t.Fatal(err)
			}
			if err := d.SaveFindings([]StoredFinding{row("a", "/repo-a/x", t2)}, tc.covered); err != nil {
				t.Fatal(err)
			}
			got, err := d.FindingsFirstSeen()
			if err != nil {
				t.Fatal(err)
			}
			if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, tc.wantKeys) {
				t.Errorf("stored keys = %v, want %v", keys, tc.wantKeys)
			}
			// The second scan saw "a" at t2, but it was first seen at t1.
			if !got["a"].Equal(t1) {
				t.Errorf("first seen of a = %v, want %v", got["a"], t1)
			}
		})
	}
}
