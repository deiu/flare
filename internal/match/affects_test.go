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
		// wantErr is the sentinel that the error must match, or nil.
		wantErr error
	}{
		{"below the fix", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("4.17.21"))}}, "4.17.20", true, nil},
		{"at the fix is not affected", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("4.17.21"))}}, "4.17.21", false, nil},
		{"above the fix", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("4.17.21"))}}, "5.0.0", false, nil},
		{"last affected is included", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), last("1.2.0"))}}, "1.2.0", true, nil},
		{"after last affected", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), last("1.2.0"))}}, "1.2.1", false, nil},
		{"below introduced", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), fixed("1.5.0"))}}, "0.9.0", false, nil},
		{"second range of two", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("0"), fixed("3.8.19")),
			rng("SEMVER", intro("3.9.0"), fixed("3.9.19")),
		}}, "3.9.18", true, nil},
		{"fix of the first of two ranges", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("0"), fixed("3.8.19")),
			rng("SEMVER", intro("3.9.0"), fixed("3.9.19")),
		}}, "3.8.19", false, nil},
		{"events out of order are sorted", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", fixed("2.0.0"), intro("1.0.0"))}}, "1.5.0", true, nil},
		{"several introduced and fixed pairs in one range", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("0"), fixed("1.1.0"), intro("1.5.0"), fixed("1.5.4")),
		}}, "1.3.0", false, nil},
		{"fixed and introduced at one version reopen the range", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("0"), fixed("2.0.0"), intro("2.0.0"), fixed("3.0.0")),
		}}, "2.0.0", true, nil},
		{"introduced and fixed at one version is empty", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.0.0"), fixed("1.0.0")),
		}}, "1.0.0", false, nil},
		{"limit caps an open range", "npm", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.0.0"), limit("2.0.0"))}}, "2.0.0", false, nil},
		{"below the limit is affected", "npm", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.0.0"), limit("2.0.0"))}}, "1.9.9", true, nil},
		{"introduced without a fix stays open", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"))}}, "9.9.9", true, nil},
		{"Homebrew before the introduced revision", "Homebrew", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("2.9.3_1"))}}, "2.9.3", false, nil},
		{"Homebrew at the introduced revision", "Homebrew", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("2.9.3_1"))}}, "2.9.3_1", true, nil},
		{"Homebrew newer version without a fix", "Homebrew", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("2.9.3_1"))}}, "3.0", true, nil},
		{"Debian security suffix is at the fix", "Debian:12", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("1.2-3+deb12u1"))}}, "1.2-3+deb12u1", false, nil},
		{"Go stdlib line", "Go:stdlib", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("1.22.3"))}}, "go1.22.2", true, nil},
		{"listed version", "npm", feed.Affected{Versions: []string{"1.0.1"}}, "1.0.1", true, nil},
		{"version not listed", "npm", feed.Affected{Versions: []string{"1.0.1"}}, "1.0.2", false, nil},
		{"list entry that matches after one that does not compare", "Flare:macapp", feed.Affected{Versions: []string{"x", "1.0.1"}}, "1.0.1", true, nil},
		{"range misses but the list matches", "npm", feed.Affected{
			Ranges:   []feed.Range{rng("SEMVER", intro("0"), fixed("1.0.0"))},
			Versions: []string{"2.0.0"},
		}, "2.0.0", true, nil},
		{"no ranges and no versions affects every version", "npm", feed.Affected{}, "7.7.7", true, nil},
		{"an unevaluable range is ignored beside a good one", "npm", feed.Affected{Ranges: []feed.Range{
			rng("GIT", intro("abc123")),
			rng("SEMVER", intro("0"), fixed("1.0.0")),
		}}, "0.5.0", true, nil},
		{"dotted text in the installed version", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}}, "1.0 (beta)", false, version.ErrNotComparable},
		{"installed text with only introduced zero", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"))}}, "1.0 (beta)", false, version.ErrNotComparable},
		{"event version that does not compare", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0b"))}}, "2.0", false, version.ErrNotComparable},
		{"a letter suffix in the fix with a lower numeric part installed", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("1.19.9b"))}}, "1.14.11b", true, nil},
		{"a version above a range whose bounds differ only in a suffix", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.1.1"), fixed("1.1.1zg"))}}, "3.6.4", false, nil},
		{"a version below a range whose bounds differ only in a suffix", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.1.1"), fixed("1.1.1zg"))}}, "1.1.0", false, nil},
		{"three events with a pair that cannot be ordered stay not comparable", "Flare:macapp", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.0"), intro("2.0.0"), fixed("2.0.0-rc1")),
		}}, "3.0.0", false, version.ErrNotComparable},
		{"a version inside the numeric part of such a range", "Flare:macapp", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.1.1"), fixed("1.1.1zg"))}}, "1.1.1za", false, version.ErrNotComparable},
		{"event version that does not compare, one event", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("latest"))}}, "1.0.0", false, version.ErrNotComparable},
		{"range with no events", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER")}}, "1.0.0", false, version.ErrNotComparable},
		{"event with no version field", "npm", feed.Affected{Ranges: []feed.Range{rng("SEMVER", intro("0"), feed.Event{})}}, "1.0.0", false, version.ErrNotComparable},
		{"only a GIT range", "npm", feed.Affected{Ranges: []feed.Range{rng("GIT", intro("0"), fixed("abc123"))}}, "1.0.0", false, version.ErrNotComparable},
		{"a bad range does not hide a later match", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("latest")),
			rng("SEMVER", intro("0"), fixed("2.0.0")),
		}}, "1.0.0", true, nil},
		{"a bad range with no match stays an error", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("latest")),
			rng("SEMVER", intro("0"), fixed("2.0.0")),
		}}, "3.0.0", false, version.ErrNotComparable},
		// A closer written right after an introduced event and below it is a
		// data error (ruling R430). The Cursor record reads "introduced 1.17,
		// fixed 1.3"; walked in sorted order it would open at 1.17 and never
		// close, so every newer Cursor would be certain and have no fix.
		{"the Cursor shape: a fixed version below its introduced proves nothing", "Flare:macapp", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.17"), fixed("1.3")),
		}}, "3.29.9", false, ErrRangeInverted},
		{"a version between the two bounds of an inverted range proves nothing", "Flare:macapp", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.17"), fixed("1.3")),
		}}, "1.2", false, ErrRangeInverted},
		{"a last affected version below its introduced proves nothing", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("2.0.0"), last("1.5.0")),
		}}, "3.0.0", false, ErrRangeInverted},
		{"a limit below its introduced proves nothing", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("2.0.0"), limit("1.5.0")),
		}}, "3.0.0", false, ErrRangeInverted},
		// The pairs of a range that close above where they open still prove
		// a hit when another pair of the same range is inverted (rulings R430
		// and R470).
		{"a well-ordered pair beside an inverted pair of the same range proves a hit", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("0"), fixed("1.1.0"), intro("1.5.0"), fixed("1.4.0")),
		}}, "1.0.0", true, nil},
		{"a well-ordered pair proves a hit beside a range that misses", "Flare:macapp", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.0"), fixed("1.5"), intro("2.0"), fixed("1.9")),
			rng("ECOSYSTEM", intro("3.0"), fixed("3.1")),
		}}, "1.2", true, nil},
		{"a version outside every well-ordered pair of a range with an inverted pair proves nothing", "Flare:macapp", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.0"), fixed("1.5"), intro("2.0"), fixed("1.9")),
		}}, "1.7", false, ErrRangeInverted},
		{"a well-ordered last affected pair includes its bound beside an inverted pair", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.0.0"), last("1.2.0"), intro("3.0.0"), fixed("2.0.0")),
		}}, "1.2.0", true, nil},
		{"a well-ordered limit pair excludes its bound beside an inverted pair", "npm", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("1.0.0"), limit("1.2.0"), intro("3.0.0"), fixed("2.0.0")),
		}}, "1.2.0", false, ErrRangeInverted},
		{"an inverted range beside a range that hits", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("1.17.0"), fixed("1.3.0")),
			rng("SEMVER", intro("3.0.0"), fixed("3.30.0")),
		}}, "3.29.9", true, nil},
		// A range that cleanly misses does not outweigh an inverted range:
		// the inverted range may hide the real interval (ruling R470).
		{"an inverted range beside a range that misses is still a doubt", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("1.17.0"), fixed("1.3.0")),
			rng("SEMVER", intro("0"), fixed("1.0.0")),
		}}, "3.29.9", false, ErrRangeInverted},
		{"an inverted range beside a range of another type", "npm", feed.Affected{Ranges: []feed.Range{
			rng("GIT", intro("0"), fixed("abc123")),
			rng("SEMVER", intro("1.17.0"), fixed("1.3.0")),
		}}, "3.29.9", false, ErrRangeInverted},
		{"an inverted range beside a range that cannot be compared", "npm", feed.Affected{Ranges: []feed.Range{
			rng("SEMVER", intro("1.17.0"), fixed("1.3.0")),
			rng("SEMVER", intro("latest")),
		}}, "3.29.9", false, version.ErrNotComparable},
		{"an inverted range beside a list that does not hold the version is still a doubt", "npm", feed.Affected{
			Ranges:   []feed.Range{rng("SEMVER", intro("1.17.0"), fixed("1.3.0"))},
			Versions: []string{"2.0.0"},
		}, "3.29.9", false, ErrRangeInverted},
		// The Zoom app writes its build number after the version (ruling R432).
		{"the Zoom shape: a version with a build number above the fix", "Flare:macapp", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("0"), fixed("5.2.0")),
		}}, "7.1.9 (88375)", false, nil},
		{"a version with a build number below the fix", "Flare:macapp", feed.Affected{Ranges: []feed.Range{
			rng("ECOSYSTEM", intro("0"), fixed("7.2.0")),
		}}, "7.1.9 (88375)", true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Affects(tt.eco, tt.affected, tt.installed)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Affects error = %v, want %v", err, tt.wantErr)
				}
				// The two errors give two different reasons, so one must
				// never pass for the other.
				if tt.wantErr == version.ErrNotComparable && errors.Is(err, ErrRangeInverted) {
					t.Fatalf("Affects error = %v, want only ErrNotComparable", err)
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

// The Firefox engine component has the ecosystem of a Mac app.
const firefoxEngineEcosystem = "Flare:macapp"

func TestAnESRFixedValueIsReadAsItsVersion(t *testing.T) {
	both := feed.Affected{Ranges: []feed.Range{
		rng("ECOSYSTEM", intro("0"), fixed("74")),
		rng("ECOSYSTEM", intro("0"), fixed("ESR68.6")),
	}}
	tests := []struct {
		name      string
		a         feed.Affected
		installed string
		want      bool
	}{
		{"Firefox 160 is far above both fixes", both, "160.0.1", false},
		{"an ESR copy below the ESR fix stays affected", both, "68.5", true},
		{"an ESR introduced value is read", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("ESR60.0"), fixed("ESR68.6"))}}, "68.5", true},
		{"an ESR range does not reach a version above its fix", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("ESR60.0"), fixed("ESR68.6"))}}, "160.0.1", false},
		{"an ESR last affected value is included", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), last("ESR68.5"))}}, "68.5", true},
		{"an ESR limit value closes the range", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), limit("ESR68.6"))}}, "68.6", false},
		{"a version below an ESR limit value is affected", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), limit("ESR68.6"))}}, "68.5", true},
		{"an inverted pair with an ESR introduced value does not hide a hit", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("ESR68.6"), fixed("60.0"), intro("0"), fixed("ESR68.6"))}}, "68.5", true},
		{"a pair next to an inverted one reads an ESR introduced value", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("ESR60.0"), fixed("ESR68.6"), intro("70.0"), fixed("65.0"))}}, "68.5", true},
		{"a version above an ESR last affected value is not affected", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), last("ESR68.5"))}}, "68.6", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Affects(firefoxEngineEcosystem, tt.a, tt.installed)
			if err != nil {
				t.Fatalf("Affects returned an error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Affects = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAValueThatIsNotESRAndADigitStaysUnreadable(t *testing.T) {
	for _, x := range []string{"ESR", "esr68.6", "ESRx"} {
		t.Run(x, func(t *testing.T) {
			a := feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed(x))}}
			_, err := Affects(firefoxEngineEcosystem, a, "160.0.1")
			if !errors.Is(err, version.ErrNotComparable) {
				t.Errorf("fixed %q: error = %v, want ErrNotComparable", x, err)
			}
		})
	}
}

// A range with a calendar date in an event is about another version line of
// the product, such as the CLI build or the server fix of Cursor, when the
// installed version does not start with a year (design 2026-12-07, goal 1).
// A product with calendar versions still compares the date as a version.
func TestADateBoundIsAnotherVersionLine(t *testing.T) {
	tests := []struct {
		name      string
		a         feed.Affected
		installed string
		want      bool
	}{
		{"a dated build with a suffix is not a fix of Cursor 3.31.15", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2025.09.17-25b418f"))}}, "3.31.15", false},
		{"a month, day and year is not a fix of Cursor 3.31.15", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("03/31/2026"))}}, "3.31.15", false},
		{"a range that mixes a version and a date is a miss", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("1.2.0"), fixed("2025.09.17"))}}, "3.31.15", false},
		{"a calendar version below a date bound is affected", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2024.11.05"))}}, "2024.3.1", true},
		{"a calendar version above a date bound is not affected", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2024.1.1"))}}, "2024.3.1", false},
		{"a version bound still compares", feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("3.40.0"))}}, "3.31.15", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Affects("Flare:macapp", tt.a, tt.installed)
			if err != nil {
				t.Fatalf("Affects returned an error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Affects = %v, want %v", got, tt.want)
			}
		})
	}
}

// A listed value that is not a version, such as the Git names that PyPI
// records of torch carry, is the installed version only as text (design
// 2026-12-07, goal 2). It never turns the answer of the ranges into a doubt.
func TestAListedValueThatIsNotAVersionMatchesOnlyAsText(t *testing.T) {
	gitNames := []string{"ciflow/slow/a837609", "v1.13.0"}
	tests := []struct {
		name      string
		eco       string
		a         feed.Affected
		installed string
		want      bool
	}{
		{"a Git name beside a range that misses is a miss", "PyPI", feed.Affected{
			Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.2.0"))}, Versions: gitNames,
		}, "2.14.1", false},
		{"a Git name beside a range that hits is a hit", "PyPI", feed.Affected{
			Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("3.0.0"))}, Versions: gitNames,
		}, "2.14.1", true},
		{"a listed name alone is a miss", "PyPI", feed.Affected{Versions: []string{"trunk"}}, "2.14.1", false},
		// PyPI reads "v2.14.1" as a version, so the text rule is shown in
		// Debian, whose versions never start with a letter.
		{"a v name that does not compare equals the installed version as text", "Debian:12", feed.Affected{Versions: []string{"v2.14.1"}}, "2.14.1", true},
		{"a v name that does not compare and differs as text is a miss", "Debian:12", feed.Affected{Versions: []string{"v2.14.2"}}, "2.14.1", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Affects(tt.eco, tt.a, tt.installed)
			if err != nil {
				t.Fatalf("Affects returned an error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Affects = %v, want %v", got, tt.want)
			}
		})
	}
}

// In a package ecosystem an event value is a published version of the same
// package, so a date there is a move to calendar versions, not another line:
// an install from before the move is still affected (review of 2026-12-07).
// The date rule is only for a Mac app, whose CVE List record can name a CLI
// build or a server fix by its date.
func TestADateBoundOfAPackageIsAVersion(t *testing.T) {
	for _, eco := range []string{"PyPI", "npm"} {
		t.Run(eco, func(t *testing.T) {
			a := feed.Affected{Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2024.10.15"))}}
			got, err := Affects(eco, a, "1.4.0")
			if err != nil || !got {
				t.Errorf("Affects = %v, %v; want a hit", got, err)
			}
		})
	}
}

// A listed value that does not compare but has the version core of the
// installed version may be that version written another way ("7.1.9-88375"
// for "7.1.9 (88375)", "V3.31.15"), so it is a hit or a doubt, never a clean
// miss; only a value with another core, or none, is a different version
// (review of 2026-12-07).
func TestAListedValueWithTheCoreOfTheInstalledVersionIsNeverACleanMiss(t *testing.T) {
	tests := []struct{ name, listed, installed string }{
		{"a build in another form", "7.1.9-88375", "7.1.9 (88375)"},
		{"a capital V", "V3.31.15", "3.31.15"},
		{"a release suffix", "3.31.15-1", "3.31.15"},
		{"a build suffix", "3.31.15+1", "3.31.15"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := version.Compare(feed.EcoMacApp, tt.installed, tt.listed); err == nil {
				t.Skipf("%q compares with %q, so the row tests nothing", tt.listed, tt.installed)
			}
			got, err := Affects(feed.EcoMacApp, feed.Affected{Versions: []string{tt.listed}}, tt.installed)
			if !got && !errors.Is(err, version.ErrNotComparable) {
				t.Errorf("Affects = %v, %v; want a hit or the doubt of a value that cannot be compared", got, err)
			}
		})
	}
}
