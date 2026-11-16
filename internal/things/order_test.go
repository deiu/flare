package things

import (
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
)

// TestOrderGivesTheOrderOfBuild checks that Order puts a list back in the
// order that Build and Merge give, so that a merged output (R671) shows its
// things as a full scan would.
func TestOrderGivesTheOrderOfBuild(t *testing.T) {
	active := []finding.Finding{
		fnd(app("/Applications/A.app", "1"), "CVE-1", feed.SeverityHigh),        // later
		fnd(app("/Applications/C.app", "1"), "CVE-3", feed.SeverityCritical),    // this week
		fnd(app("/Applications/E.app", "1"), "CVE-5", feed.SeverityMedium, kev), // today
		fnd(pkg("/r/tools", "minimist"), "CVE-6", feed.SeverityCritical, notCalled),
	}
	built := Build(active)
	// The kept things have no active finding: a scan could not check them.
	kept := slices.Concat(
		Build([]finding.Finding{fnd(app("/Applications/Y.app", "1"), "CVE-8", feed.SeverityCritical)}), // this week
		Build([]finding.Finding{fnd(app("/Applications/X.app", "1"), "CVE-7", feed.SeverityHigh)}),     // later
	)
	// G was built by an earlier scan, and its finding is no longer active.
	gone := fnd(app("/Applications/G.app", "1"), "CVE-9", feed.SeverityHigh)

	reversed := slices.Clone(built)
	slices.Reverse(reversed)
	tests := []struct {
		name string
		list []Thing
		want []string
	}{
		{"built things only", reversed, ids(built)},
		{"a kept thing goes after the built things of its time word", slices.Concat(kept, reversed), ids(Merge(built, kept))},
		{"a thing whose findings left keeps its place among the kept",
			Merge(Build(append(slices.Clone(active), gone)), kept),
			[]string{
				"app|/Applications/E.app",
				"app|/Applications/C.app",
				"app|/Applications/Y.app",
				"repo|/r/tools",
				"app|/Applications/A.app",
				"app|/Applications/G.app",
				"app|/Applications/X.app",
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ids(Order(tt.list, active)); !slices.Equal(got, tt.want) {
				t.Errorf("order = %q, want %q", got, tt.want)
			}
		})
	}
}
