package engine

import (
	"testing"

	"github.com/deiu/flare/internal/finding"
)

// The weekly reminder names the most urgent open item, so that its banner
// says what to do and not only "Open Flare" (the owner's words, ruling R703).
// With no name it has no body, and never a sentence that says nothing.
func TestTheWeeklyReminderNamesTheMostUrgent(t *testing.T) {
	cases := []struct {
		name string
		in   finding.Summary
		want finding.Banner
	}{
		{"with a top item", finding.Summary{Due: true, Weekly: true, Open: 12, Top: "Update macOS to 15.8.3"},
			finding.Banner{Title: "Weekly reminder: 12 problems are still open", Body: "The most urgent: Update macOS to 15.8.3.", Count: 12}},
		{"with one open problem", finding.Summary{Due: true, Weekly: true, Open: 1, Top: "Update Foo to 2.0"},
			finding.Banner{Title: "Weekly reminder: 1 problem is still open", Body: "The most urgent: Update Foo to 2.0.", Count: 1}},
		{"with no top item", finding.Summary{Due: true, Weekly: true, Open: 3},
			finding.Banner{Title: "Weekly reminder: 3 problems are still open", Body: "", Count: 3}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SummaryBanner(c.in); got == nil || *got != c.want {
				t.Fatalf("banner = %+v, want %+v", got, c.want)
			}
		})
	}
}
