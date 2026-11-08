package match

import (
	"testing"

	"github.com/deiu/flare/internal/feed"
)

// TestIntervalCloserNamesTheEventThatClosesTheHoldingInterval checks ruling
// R483: only the interval that holds the version counts, and a bound that
// equals the version still holds it when it is a last_affected bound.
func TestIntervalCloserNamesTheEventThatClosesTheHoldingInterval(t *testing.T) {
	tests := []struct {
		name      string
		r         feed.Range
		installed string
		wantKind  string
		wantBound string
	}{
		{"fixed above", rng("SEMVER", intro("0"), fixed("2.0.0")), "1.0.0", CloserFixed, "2.0.0"},
		{"last affected above", rng("SEMVER", intro("0"), last("3.4.6")), "3.3.1", CloserLastAffected, "3.4.6"},
		{"limit above", rng("SEMVER", intro("0"), limit("2.0.0")), "1.0.0", CloserLimit, "2.0.0"},
		{"open", rng("SEMVER", intro("0")), "1.0.0", CloserOpen, ""},
		{"last affected equal to the version still holds it", rng("SEMVER", intro("0"), last("4.3.1")), "4.3.1", CloserLastAffected, "4.3.1"},
		{"fixed equal to the version does not hold it", rng("SEMVER", intro("0"), fixed("4.3.1")), "4.3.1", CloserNone, ""},
		{"above last affected", rng("SEMVER", intro("0"), last("4.3.0")), "4.3.1", CloserNone, ""},
		{"the second interval holds it", rng("SEMVER", intro("0"), fixed("1.0.0"), intro("2.0.0"), last("2.5.0")), "2.1.0", CloserLastAffected, "2.5.0"},
		{"the first interval holds it", rng("SEMVER", intro("0"), last("1.5.0"), intro("2.0.0")), "1.1.0", CloserLastAffected, "1.5.0"},
		{"fixed wins a tie at one version", rng("SEMVER", intro("0"), last("2.0.0"), fixed("2.0.0")), "1.0.0", CloserFixed, "2.0.0"},
		{"an inverted range uses the ordered pair that holds it", rng("SEMVER", intro("1.0.0"), last("1.5.0"), intro("2.0.0"), fixed("1.9.0")), "1.2.0", CloserLastAffected, "1.5.0"},
		{"an inverted range with no ordered pair that holds it", rng("SEMVER", intro("1.0.0"), last("1.5.0"), intro("2.0.0"), fixed("1.9.0")), "2.5.0", CloserNone, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, bound := IntervalCloser("npm", tt.r, tt.installed)
			if kind != tt.wantKind || bound != tt.wantBound {
				t.Errorf("IntervalCloser = %q, %q, want %q, %q", kind, bound, tt.wantKind, tt.wantBound)
			}
		})
	}
}

// TestLastAffectedBoundNeedsEveryHoldingIntervalToClose checks the safe
// direction of ruling R483: an open interval proves that every later version
// has the flaw, so it keeps "no fix" even beside a last_affected interval.
func TestLastAffectedBoundNeedsEveryHoldingIntervalToClose(t *testing.T) {
	tests := []struct {
		name string
		a    feed.Affected
		want string
		ok   bool
	}{
		{"one range closed by last affected", feed.Affected{Ecosystem: "npm", Ranges: []feed.Range{rng("SEMVER", intro("0"), last("3.4.6"))}}, "3.4.6", true},
		{"the highest bound of two ranges", feed.Affected{Ecosystem: "npm", Ranges: []feed.Range{
			rng("SEMVER", intro("0"), last("3.4.6")), rng("ECOSYSTEM", intro("0"), last("3.9.0"))}}, "3.9.0", true},
		{"an open range beside it keeps no fix", feed.Affected{Ecosystem: "npm", Ranges: []feed.Range{
			rng("SEMVER", intro("0"), last("3.4.6")), rng("SEMVER", intro("0"))}}, "", false},
		{"a holding interval closed only by limit keeps no fix", feed.Affected{Ecosystem: "npm", Ranges: []feed.Range{rng("SEMVER", intro("0"), limit("5.0.0"))}}, "", false},
		{"a limit range beside a last affected range gives the bound", feed.Affected{Ecosystem: "npm", Ranges: []feed.Range{
			rng("SEMVER", intro("0"), limit("5.0.0")), rng("ECOSYSTEM", intro("0"), last("3.4.6"))}}, "3.4.6", true},
		{"an open interval that does not hold the version gives the bound", feed.Affected{Ecosystem: "npm", Ranges: []feed.Range{
			rng("SEMVER", intro("0"), last("3.4.6"), intro("5.0.0"))}}, "3.4.6", true},
		{"a fixed range alone is not a last affected bound", feed.Affected{Ecosystem: "npm", Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("3.4.6"))}}, "", false},
		{"the versions list never decides", feed.Affected{Ecosystem: "npm", Versions: []string{"3.3.1"}}, "", false},
		{"a range of another type is ignored", feed.Affected{Ecosystem: "npm", Ranges: []feed.Range{rng("GIT", intro("0"), last("3.4.6"))}}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := LastAffectedBound(tt.a, "3.3.1")
			if got != tt.want || ok != tt.ok {
				t.Errorf("LastAffectedBound = %q, %v, want %q, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}
