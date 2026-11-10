package match

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/version"
)

// trimRows are the shapes that B2 decides (design 5.2): each is an entry and
// the versions list that must stay after the trim. The equality test below
// runs every row too.
var trimRows = []struct {
	name  string
	entry feed.Affected
	want  []string
}{
	{"a version inside introduced 0, fixed 2.0 goes", feed.Affected{Ecosystem: "PyPI", Package: "p",
		Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}, Versions: []string{"1.0"}}, nil},
	{"the fixed version itself stays", feed.Affected{Ecosystem: "PyPI", Package: "p",
		Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}, Versions: []string{"2.0"}}, []string{"2.0"}},
	{"a version above every range stays", feed.Affected{Ecosystem: "PyPI", Package: "p",
		Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}, Versions: []string{"3.0"}}, []string{"3.0"}},
	{"the kept versions keep their order", feed.Affected{Ecosystem: "PyPI", Package: "p",
		Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}, Versions: []string{"3.0", "1.0", "2.0", "1.5"}}, []string{"3.0", "2.0"}},
	{"a version that cannot be compared stays", feed.Affected{Ecosystem: "npm", Package: "p",
		Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("2.0.0"))}, Versions: []string{"latest", "1.0.0"}}, []string{"latest"}},
	{"a last_affected bound goes", feed.Affected{Ecosystem: "npm", Package: "p",
		Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), last("1.2.0"))}, Versions: []string{"1.2.0", "1.3.0"}}, []string{"1.3.0"}},
	{"a version inside an ordered pair of an inverted range goes", feed.Affected{Ecosystem: "npm", Package: "p",
		Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), fixed("2.0.0"), intro("5.0.0"), fixed("3.0.0"))}, Versions: []string{"1.5.0"}}, nil},
	{"a version that only the inverted part covers stays", feed.Affected{Ecosystem: "npm", Package: "p",
		Ranges: []feed.Range{rng("SEMVER", intro("1.0.0"), fixed("2.0.0"), intro("5.0.0"), fixed("3.0.0"))}, Versions: []string{"4.0.0"}}, []string{"4.0.0"}},
	{"a version that a range proves beside a range that cannot be compared goes", feed.Affected{Ecosystem: "npm", Package: "p",
		Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("not-a-version")), rng("SEMVER", intro("0"), fixed("2.0.0"))}, Versions: []string{"1.0.0", "3.0.0"}}, []string{"3.0.0"}},
	{"an entry with no ranges is unchanged", feed.Affected{Ecosystem: "npm", Package: "p",
		Versions: []string{"1.0.0", "2.0.0"}}, []string{"1.0.0", "2.0.0"}},
	{"a Go stdlib version below the fix goes and the fix stays", feed.Affected{Ecosystem: "Go", Package: "stdlib",
		Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("1.22.3"))}, Versions: []string{"1.22.2", "1.22.3"}}, []string{"1.22.3"}},
	{"a version below a limit goes and the limit itself stays", feed.Affected{Ecosystem: "npm", Package: "p",
		Ranges: []feed.Range{rng("SEMVER", intro("0"), limit("2.0.0"))}, Versions: []string{"1.0.0", "2.0.0"}}, []string{"2.0.0"}},
	{"an entry with only a GIT range keeps its list", feed.Affected{Ecosystem: "npm", Package: "p",
		Ranges: []feed.Range{rng("GIT", intro("0"), fixed("abc123"))}, Versions: []string{"1.0.0", "2.0.0"}}, []string{"1.0.0", "2.0.0"}},
	{"an entry of an ecosystem that no compare reads keeps its list", feed.Affected{Ecosystem: "Hackage", Package: "p",
		Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}, Versions: []string{"1.0", "3.0"}}, []string{"1.0", "3.0"}},
	{"a Homebrew entry keeps its list", feed.Affected{Ecosystem: "Homebrew", Package: "p",
		Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}, Versions: []string{"1.0", "3.0"}}, []string{"1.0", "3.0"}},
}

func TestTrimCoveredVersionsKeepsOnlyWhatTheRangesCannotProve(t *testing.T) {
	for _, tc := range trimRows {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.entry.Versions)
			got := TrimCoveredVersions(tc.entry)
			if !slices.Equal(got.Versions, tc.want) || (tc.want == nil) != (got.Versions == nil) {
				t.Fatalf("versions %q, want %q", got.Versions, tc.want)
			}
			// The pipeline keeps the full record beside the slim one, so
			// the trim must not write into the list it reads.
			if !slices.Equal(tc.entry.Versions, before) {
				t.Fatalf("the full entry changed to %q", tc.entry.Versions)
			}
		})
	}
}

// errorClass is what the matcher does with an answer of Affects: a proven
// answer, a doubt with the reason version_not_comparable, a doubt with the
// reason range_inverted, or an error that stops the scan.
func errorClass(err error) string {
	switch {
	case err == nil:
		return "nil"
	case errors.Is(err, ErrRangeInverted):
		return "range_inverted"
	case errors.Is(err, version.ErrNotComparable):
		return "not_comparable"
	}
	return "other"
}

// otherSpellings are installed values that no list names as written: a low
// version, a pre-release, and each listed version spelled otherwise but read
// as equal by the compare (PyPI 1.0 is 1.0.0, npm 1.2.3 is v1.2.3, Debian
// 1.2-3 is 0:1.2-3). A dropped version must still be found by its range when
// an installed version spells it otherwise (Review Focus 3).
func otherSpellings(a feed.Affected) []string {
	base, _, _ := strings.Cut(a.Ecosystem, ":")
	out := []string{"0.0.1"}
	switch base {
	case "PyPI":
		out = append(out, "1.0rc1")
	case "Debian":
		out = append(out, "1.0~rc1-1")
	default:
		out = append(out, "1.0.0-rc.1")
	}
	for _, v := range a.Versions {
		switch base {
		case "PyPI":
			out = append(out, v+".0")
		case "Debian":
			if !strings.Contains(v, ":") {
				out = append(out, "0:"+v)
			}
		case "npm":
			out = append(out, "v"+v)
		}
	}
	return out
}

// sampleEntries reads the affected entries of one file of the real-shaped
// sample (ruling R526) as the converter keeps them: only SEMVER and
// ECOSYSTEM ranges, and the versions list as written. This package cannot
// call osvjson, because osvjson imports it (ruling R528).
func sampleEntries(t *testing.T, base string) []feed.Affected {
	t.Helper()
	f, err := os.Open(filepath.Join("../../testdata/golden/pipeline/sample", base+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []feed.Affected
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var v struct {
			Affected []struct {
				Package struct {
					Ecosystem string `json:"ecosystem"`
					Name      string `json:"name"`
				} `json:"package"`
				Ranges   []feed.Range `json:"ranges"`
				Versions []string     `json:"versions"`
			} `json:"affected"`
		}
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("sample %s: %v", base, err)
		}
		for _, a := range v.Affected {
			e := feed.Affected{Ecosystem: a.Package.Ecosystem, Package: a.Package.Name, Versions: a.Versions}
			for _, r := range a.Ranges {
				if r.Type == "SEMVER" || r.Type == "ECOSYSTEM" {
					e.Ranges = append(e.Ranges, r)
				}
			}
			out = append(out, e)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// installedValues are the versions to ask both entries about: each listed
// version, each event version, and the other spellings.
func installedValues(a feed.Affected) []string {
	var out []string
	add := func(v string) {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	for _, v := range a.Versions {
		add(v)
	}
	for _, r := range a.Ranges {
		for _, e := range r.Events {
			add(e.Introduced)
			add(e.Fixed)
			add(e.LastAffected)
			add(e.Limit)
		}
	}
	for _, v := range otherSpellings(a) {
		add(v)
	}
	return out
}

// requireSameAnswers fails when Affects answers one installed value
// otherwise on the trimmed entry than on the full one: another bool, or
// another error class, which would change the confidence or the reason.
func requireSameAnswers(t *testing.T, full feed.Affected) {
	t.Helper()
	trimmed := TrimCoveredVersions(full)
	eco := compareEcosystem(full)
	for _, v := range installedValues(full) {
		fh, ferr := Affects(eco, full, v)
		th, terr := Affects(eco, trimmed, v)
		if fh != th || errorClass(ferr) != errorClass(terr) {
			t.Errorf("%s %s %s: full (%v, %s), trimmed (%v, %s)",
				full.Ecosystem, full.Package, v, fh, errorClass(ferr), th, errorClass(terr))
		}
	}
}

func TestTheTrimmedEntryAnswersEveryVersionAsTheFullEntry(t *testing.T) {
	for _, tc := range trimRows {
		t.Run(tc.name, func(t *testing.T) { requireSameAnswers(t, tc.entry) })
	}

	t.Run("PyPI 1.0.0 against a dropped 1.0", func(t *testing.T) {
		full := feed.Affected{Ecosystem: "PyPI", Package: "p",
			Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("2.0"))}, Versions: []string{"1.0", "3.0"}}
		if got := TrimCoveredVersions(full).Versions; slices.Contains(got, "1.0") {
			t.Fatalf("1.0 stays in %q, so this row proves nothing", got)
		}
		requireSameAnswers(t, full)
		if hit, err := Affects("PyPI", TrimCoveredVersions(full), "1.0.0"); !hit || err != nil {
			t.Fatalf("1.0.0 gives (%v, %v), want a proven hit", hit, err)
		}
	})

	for _, base := range []string{"PyPI", "Debian"} {
		t.Run("every "+base+" entry of the sample", func(t *testing.T) {
			dropped := 0
			seen := map[string]bool{}
			for i, a := range sampleEntries(t, base) {
				// A Debian record can name one entry twice in a release,
				// and a copy asks the same questions again. Its long
				// list makes it the slowest part of the test under
				// -race. The ecosystem is part of the key, so an entry
				// is never skipped for a copy that another compare reads.
				key, err := json.Marshal([]any{a.Ecosystem, a.Package, a.Ranges, a.Versions})
				if err != nil {
					t.Fatal(err)
				}
				if seen[string(key)] {
					continue
				}
				seen[string(key)] = true
				t.Run(fmt.Sprintf("%d %s", i, a.Package), func(t *testing.T) {
					t.Parallel()
					requireSameAnswers(t, a)
				})
				dropped += len(a.Versions) - len(TrimCoveredVersions(a).Versions)
			}
			// With no dropped version both entries are the same, and the
			// test would compare nothing.
			if dropped == 0 {
				t.Fatalf("the trim drops no version of the %s sample", base)
			}
		})
	}
}
