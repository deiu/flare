package finding

import (
	"strings"
	"testing"
	"time"
)

// TestTheSummaryNamesTheMostUrgentOpenItem checks Summary.Top, which the
// weekly reminder shows (ruling R703): the action of the first open due item
// in the order of a summary, told or not, so a weekly summary with nothing
// new still has one.
func TestTheSummaryNamesTheMostUrgentOpenItem(t *testing.T) {
	fs := summaryFindings()
	fresh, _ := BuildSummary(fs, nil, time.Time{}, now)
	if len(fresh.New) != 2 {
		t.Fatalf("setup: new = %+v", fresh.New)
	}
	top := fresh.New[0]
	for _, n := range fresh.New {
		if SummaryRank(n) < SummaryRank(top) || (SummaryRank(n) == SummaryRank(top) && n.VulnID < top.VulnID) {
			top = n
		}
	}
	want := strings.TrimSuffix(top.Action, ".")
	if want == "" {
		t.Fatal("setup: the top item has no action")
	}
	if fresh.Top != want {
		t.Errorf("new items: Top = %q, want %q", fresh.Top, want)
	}
	weekly, _ := BuildSummary(fs, rowsOf(fs, ChannelSummary, day0.Add(-30*24*time.Hour)), day0.Add(-8*24*time.Hour), day0)
	if !weekly.Weekly || weekly.Top != want {
		t.Errorf("weekly: %+v, want Top %q", weekly, want)
	}
	none, _ := BuildSummary(nil, nil, time.Time{}, day0)
	if none.Top != "" {
		t.Errorf("nothing open: Top = %q, want empty", none.Top)
	}
}
