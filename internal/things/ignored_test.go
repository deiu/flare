package things

import (
	"testing"
	"time"

	"github.com/deiu/flare/internal/finding"
)

func TestIgnoredThingsListsOnlyThingsWithNoActiveFinding(t *testing.T) {
	d1 := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	d2 := d1.Add(time.Hour)
	marked := func(who string, d time.Time) func(*finding.Finding) {
		return func(f *finding.Finding) { f.Mark = &finding.Mark{Who: who, Verdict: "irrelevant", Date: d} }
	}
	hidden := func(f *finding.Finding) { f.Tier = finding.Hidden }
	a := app("/Applications/A.app", "1.0")
	repo := "/code/r"
	tests := []struct {
		name                        string
		marked                      []finding.Finding
		shown                       map[string]bool
		want                        int
		at                          time.Time
		byAgent                     bool
		place, kind, location, when string
	}{
		{"every finding marked by the owner", []finding.Finding{
			fnd(a, "CVE-1", "high", marked("owner", d1)), fnd(a, "CVE-2", "high", marked("owner", d2)),
		}, nil, 1, d2, false, PlaceMac, KindApp, "/Applications/A.app", Later},
		{"one finding still active", []finding.Finding{fnd(a, "CVE-1", "high", marked("owner", d1))},
			map[string]bool{"app|/Applications/A.app": true}, 0, time.Time{}, false, "", "", "", ""},
		{"a finding marked by the agent", []finding.Finding{
			fnd(pkg(repo, "x"), "CVE-1", "high", marked("agent", d1)),
		}, nil, 1, d1, true, PlaceCode, KindRepo, repo, Later},
		{"a hidden finding of the agent next to a visible one of the owner", []finding.Finding{
			fnd(pkg(repo, "x"), "CVE-1", "high", marked("owner", d1)), fnd(pkg(repo, "y"), "CVE-2", "low", hidden, marked("agent", d2)),
		}, nil, 1, d1, false, PlaceCode, KindRepo, repo, Later},
		{"only hidden findings", []finding.Finding{fnd(a, "CVE-1", "low", hidden, marked("owner", d1))}, nil, 0, time.Time{}, false, "", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IgnoredThings(tt.marked, tt.shown)
			if len(got) != tt.want {
				t.Fatalf("got %d ignored things (%+v), want %d", len(got), got, tt.want)
			}
			if tt.want == 0 {
				return
			}
			if !got[0].IgnoredAt.Equal(tt.at) || got[0].ByAgent != tt.byAgent || got[0].ID == "" || got[0].Name == "" ||
				got[0].Place != tt.place || got[0].Kind != tt.kind || got[0].Location != tt.location || got[0].When != tt.when {
				t.Errorf("got %+v, want ignored_at %v and by_agent %v", got[0], tt.at, tt.byAgent)
			}
		})
	}
}
