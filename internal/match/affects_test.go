package match

import (
	"errors"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/version"
)

func intro(v string) feed.Event { return feed.Event{Introduced: v} }
func fixed(v string) feed.Event { return feed.Event{Fixed: v} }
func last(v string) feed.Event  { return feed.Event{LastAffected: v} }
func limit(v string) feed.Event { return feed.Event{Limit: v} }

func rng(typ string, events ...feed.Event) feed.Range {
	return feed.Range{Type: typ, Events: events}
}

func TestAffects(t *testing.T) {
	tests := []struct {
		name      string
		eco       string
		affected  feed.Affected
		installed string
		want      bool
		notComp   bool
	}{
		{"below the fix", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("4.17.21"))}}, "4.17.20", true, false},
		{"at the fix is not affected", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("4.17.21"))}}, "4.17.21", false, false},
		{"above the fix", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("4.17.21"))}}, "5.0.0", false, false},
		{"last affected is included", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), last("1.2.0"))}}, "1.2.0", true, false},
		{"after last affected", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), last("1.2.0"))}}, "1.2.1", false, false},
		{"below introduced", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), fixed("1.5.0"))}}, "0.9.0", false, false},
		{"second range of two", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("0"), fixed("3.8.19")),
			rng("SEMVER", intro("3.9.0"), fixed("3.9.19")),
		}}, "3.9.18", true, false},
		{"fix of the first of two ranges", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("0"), fixed("3.8.19")),
			rng("SEMVER", intro("3.9.0"), fixed("3.9.19")),
		}}, "3.8.19", false, false},
		{"events out of order are sorted", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", fixed("2.0.0"), intro("1.0.0"))}}, "1.5.0", true, false},
		{"several introduced and fixed pairs in one range", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("0"), fixed("1.1.0"), intro("1.5.0"), fixed("1.5.4")),
		}}, "1.3.0", false, false},
		{"fixed and introduced at one version reopen the range", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("0"), fixed("2.0.0"), intro("2.0.0"), fixed("3.0.0")),
		}}, "2.0.0", true, false},
		{"introduced and fixed at one version is empty", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.0.0"), fixed("1.0.0")),
		}}, "1.0.0", false, false},
		{"limit caps an open range", "npm", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.0.0"), limit("2.0.0"))}}, "2.0.0", false, false},
		{"below the limit is affected", "npm", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.0.0"), limit("2.0.0"))}}, "1.9.9", true, false},
		{"introduced without a fix stays open", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"))}}, "9.9.9", true, false},
		{"Homebrew before the introduced revision", "Homebrew", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("2.9.3_1"))}}, "2.9.3", false, false},
		{"Homebrew at the introduced revision", "Homebrew", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("2.9.3_1"))}}, "2.9.3_1", true, false},
		{"Homebrew newer version without a fix", "Homebrew", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("2.9.3_1"))}}, "3.0", true, false},
		{"Debian security suffix is at the fix", "Debian:12", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("1.2-3+deb12u1"))}}, "1.2-3+deb12u1", false, false},
		{"Go stdlib line", "Go:stdlib", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("1.22.3"))}}, "go1.22.2", true, false},
		{"listed version", "npm", feed.Affected{Versions: []string{"1.0.1"}}, "1.0.1", true, false},
		{"version not listed", "npm", feed.Affected{Versions: []string{"1.0.1"}}, "1.0.2", false, false},
		{"list entry that matches after one that does not compare", "Flare:macapp", feed.Affected{Versions: []string{"x", "1.0.1"}}, "1.0.1", true, false},
		{"range misses but the list matches", "npm", feed.Affected{
			Ranges:   []feed.Range{rng("SEMVER", intro("0"), fixed("1.0.0"))},
			Versions: []string{"2.0.0"},
		}, "2.0.0", true, false},
		{"no ranges and no versions affects every version", "npm", feed.Affected{}, "7.7.7", true, false},
		{"an unevaluable range is ignored beside a good one", "npm", feed.Affected{Ranges: []feed.Range{
			rng("GIT", intro("abc123")),
			rng("SEMVER", intro("0"), fixed("1.0.0")),
		}}, "0.5.0", true, false},
		{"dotted text in the installed version", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}}, "1.0 (beta)", false, true},
		{"installed text with only introduced zero", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"))}}, "1.0 (beta)", false, true},
		{"event version that does not compare", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0b"))}}, "2.0", false, true},
		{"a letter suffix in the fix with a lower numeric part installed", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("1.19.9b"))}}, "1.14.11b", true, false},
		{"a version above a range whose bounds differ only in a suffix", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.1.1"), fixed("1.1.1zg"))}}, "3.6.4", false, false},
		{"a version below a range whose bounds differ only in a suffix", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.1.1"), fixed("1.1.1zg"))}}, "1.1.0", false, false},
		{"three events with a pair that cannot be ordered stay not comparable", "Flare:macapp", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.0"), intro("2.0.0"), fixed("2.0.0-rc1")),
		}}, "3.0.0", false, true},
		{"a version inside the numeric part of such a range", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.1.1"), fixed("1.1.1zg"))}}, "1.1.1za", false, true},
		{"event version that does not compare, one event", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("latest"))}}, "1.0.0", false, true},
		{"range with no events", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER")}}, "1.0.0", false, true},
		{"event with no version field", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), feed.Event{})}}, "1.0.0", false, true},
		{"only a GIT range", "npm", feed.Affected{Ranges: []feed.Range{rng("GIT", intro("0"), fixed("abc123"))}}, "1.0.0", false, true},
		{"a bad range does not hide a later match", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("latest")),
			rng("SEMVER", intro("0"), fixed("2.0.0")),
		}}, "1.0.0", true, false},
		{"a bad range with no match stays an error", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("latest")),
			rng("SEMVER", intro("0"), fixed("2.0.0")),
		}}, "3.0.0", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Affects(tt.eco, tt.affected, tt.installed)
			if tt.notComp {
				if !errors.Is(err, version.ErrNotComparable) {
					t.Fatalf("Affects error = %v, want ErrNotComparable", err)
				}
				if got {
					t.Fatal("Affects returned true with an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Affects: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Affects = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAffectsOnlyGitRangeWithListedVersions(t *testing.T) {
	a := feed.Affected{
		Ranges:   []feed.Range{rng("GIT", intro("0"), fixed("abc123"))},
		Versions: []string{"1.0.0"},
	}
	got, err := Affects("npm", a, "1.0.0")
	if err != nil || !got {
		t.Fatalf("Affects = %v, %v; want true, nil", got, err)
	}
	got, err = Affects("npm", a, "1.0.1")
	if err != nil || got {
		t.Fatalf("Affects = %v, %v; want false, nil", got, err)
	}
}
