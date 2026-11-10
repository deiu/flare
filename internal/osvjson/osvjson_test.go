package osvjson

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

func load(t *testing.T, name string) Vuln {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	v, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestConvertGHSA(t *testing.T) {
	v := load(t, "ghsa-npm-lodash.json")
	recs, warns := Convert(v, "npm")
	if len(recs) != 1 || len(warns) != 0 {
		t.Fatalf("recs=%d warns=%v", len(recs), warns)
	}
	r := recs["npm"]
	if r.Kind != feed.KindVuln || r.ID != v.ID || !r.Modified.Equal(v.Modified) {
		t.Fatalf("bad record %+v", r)
	}
	if r.Severity.Level != feed.SeverityHigh || r.Severity.Source != "osv" || !strings.HasPrefix(r.Severity.Vector, "CVSS:3.1/") {
		t.Fatalf("severity %+v", r.Severity)
	}
	if r.Refs[0] != "https://osv.dev/vulnerability/"+v.ID || len(r.Refs) > 5 {
		t.Fatalf("refs %v", r.Refs)
	}
	if len(r.Affected) < 1 {
		t.Fatal("no affected")
	}
	a := r.Affected[0]
	if a.Package != "lodash" || a.Action.Type != feed.ActionBumpDependency || len(a.Action.FixedVersions) != 1 || a.Action.FixedVersions[0] != "4.17.21" {
		t.Fatalf("affected %+v", a)
	}
	if len(a.Ranges) != 1 || a.Ranges[0].Type != "SEMVER" || a.Ranges[0].Events[1].Fixed != "4.17.21" {
		t.Fatalf("ranges %+v", a.Ranges)
	}
	if len(r.Aliases) != 1 || r.Aliases[0] != "CVE-2021-23337" {
		t.Fatalf("aliases %v", r.Aliases)
	}
}

func TestConvertMalicious(t *testing.T) {
	recs, _ := Convert(load(t, "mal-npm.json"), "npm")
	r, ok := recs["npm"]
	if !ok || r.Kind != feed.KindMalicious {
		t.Fatalf("%+v", recs)
	}
	// The feed ships the record in the compact form (R529), so the action
	// is what an engine reads after the expansion.
	if !r.Compact {
		t.Fatalf("the record is not compact: %+v", r)
	}
	if a := feed.ExpandRecord(r).Affected[0].Action; a.Type != feed.ActionRemovePackage {
		t.Fatalf("action %+v", a)
	}
}

func TestConvertDebianSplitsReleases(t *testing.T) {
	v := load(t, "debian-curl.json")
	recs, _ := Convert(v, "Debian")
	for _, shard := range []string{"debian-12", "debian-13"} {
		r, ok := recs[shard]
		if !ok {
			t.Fatalf("missing %s in %v", shard, recs)
		}
		eco := "Debian:" + strings.TrimPrefix(shard, "debian-")
		if len(r.Affected) != 1 || r.Affected[0].Ecosystem != eco {
			t.Fatalf("%s affected %+v", shard, r.Affected)
		}
		if r.Affected[0].Action.Type != feed.ActionRebuildImage {
			t.Fatalf("action %+v", r.Affected[0].Action)
		}
	}
	if len(recs) != 3 {
		t.Fatalf("shards %d", len(recs))
	}
	if r := recs["debian-12"]; len(r.Aliases) != 1 || r.Aliases[0] != "CVE-2023-38545" {
		t.Fatalf("aliases %v", r.Aliases)
	}
}

func TestConvertBaseMismatch(t *testing.T) {
	recs, _ := Convert(load(t, "ghsa-npm-lodash.json"), "Debian")
	if len(recs) != 0 {
		t.Fatalf("%v", recs)
	}
}

func TestConvertBadVector(t *testing.T) {
	recs, warns := Convert(load(t, "invalid-vector.json"), "npm")
	if len(warns) != 1 || !strings.Contains(warns[0], "GHSA-35jh-r3h4-6jhm") {
		t.Fatalf("warns %v", warns)
	}
	// Falls back to database_specific.severity (HIGH).
	if s := recs["npm"].Severity; s.Level != feed.SeverityHigh || s.Vector != "" {
		t.Fatalf("severity %+v", s)
	}
}

func TestConvertBadVectorNoFallback(t *testing.T) {
	v := load(t, "invalid-vector.json")
	v.DatabaseSpecific = nil
	recs, warns := Convert(v, "npm")
	if len(warns) != 1 || recs["npm"].Severity.Level != feed.SeverityUnknown {
		t.Fatalf("%v %+v", warns, recs["npm"].Severity)
	}
}

func TestConvertUbuntuSeverityLabel(t *testing.T) {
	v := Vuln{ID: "UBUNTU-CVE-1", Severity: []Severity{{Type: "Ubuntu", Score: "medium"}},
		Affected: []Affected{{Package: Package{Ecosystem: "Ubuntu:22.04:LTS", Name: "x"}}}}
	recs, _ := Convert(v, "Ubuntu")
	if got := recs["ubuntu-22.04-lts"].Severity.Level; got != feed.SeverityMedium {
		t.Fatalf("level %s", got)
	}
}

func TestConvertSummaryAndRefs(t *testing.T) {
	long := strings.Repeat("é", 300)
	v := Vuln{ID: "X-1", Details: long + "\nsecond", Affected: []Affected{{Package: Package{Ecosystem: "npm", Name: "x"}}},
		References: []Reference{{Type: "WEB", URL: "w1"}, {Type: "WEB", URL: "w2"}, {Type: "FIX", URL: "f"}, {Type: "ADVISORY", URL: "a"}, {Type: "WEB", URL: "a"}, {Type: "WEB", URL: "w3"}}}
	r := mustOne(t, v)
	if r.Summary != feed.CutSummary(long) {
		t.Fatalf("summary %q is not the feed cut of the first line", r.Summary)
	}
	want := []string{"https://osv.dev/vulnerability/X-1", "f", "a", "w1", "w2"}
	if strings.Join(r.Refs, ",") != strings.Join(want, ",") {
		t.Fatalf("refs %v", r.Refs)
	}
}

func TestConvertSameShardMergesAndDedupesFixed(t *testing.T) {
	ev := func(f ...string) []Range {
		var es []Event
		for _, x := range f {
			es = append(es, Event{Fixed: x})
		}
		return []Range{{Type: "SEMVER", Events: es}}
	}
	v := Vuln{ID: "X-2", Affected: []Affected{
		{Package: Package{Ecosystem: "npm", Name: "a"}, Ranges: ev("1", "2", "1")},
		{Package: Package{Ecosystem: "npm", Name: "b"}},
	}}
	r := mustOne(t, v)
	if len(r.Affected) != 2 || r.Affected[0].Package != "a" || r.Affected[1].Package != "b" {
		t.Fatalf("%+v", r.Affected)
	}
	if f := r.Affected[0].Action.FixedVersions; len(f) != 2 || f[0] != "1" || f[1] != "2" {
		t.Fatalf("fixed %v", f)
	}
	if r.Affected[1].Action.Type != feed.ActionRemoveOrMitigate {
		t.Fatalf("%+v", r.Affected[1].Action)
	}
}

func mustOne(t *testing.T, v Vuln) feed.Record {
	t.Helper()
	recs, _ := Convert(v, "npm")
	if len(recs) != 1 {
		t.Fatalf("recs %v", recs)
	}
	return recs["npm"]
}

func TestParseWithdrawn(t *testing.T) {
	v := load(t, "withdrawn.json")
	if v.Withdrawn == nil {
		t.Fatal("withdrawn not parsed")
	}
}

func TestParseKeepsSpecificFields(t *testing.T) {
	v := load(t, "debian-curl.json")
	if len(v.Affected[0].EcosystemSpecific) == 0 || len(v.Affected[0].DatabaseSpecific) == 0 {
		t.Fatal("raw fields dropped")
	}
}

func TestParseBadJSON(t *testing.T) {
	if _, err := Parse([]byte("{not json")); err == nil {
		t.Fatal("want error")
	}
}

// PYSEC records carry a GIT range (fixed is a commit hash) next to the
// ECOSYSTEM range. Only the ECOSYSTEM fixed version may reach the action, and
// the GIT range is not published, while the versions list stays. It reads
// the full form, because the ECOSYSTEM range covers the four listed
// versions and the shipped form drops them (design 5.2).
func TestConvertPYSECDropsGitRange(t *testing.T) {
	recs, _ := ConvertFull(load(t, "pysec-calibreweb-git.json"), "PyPI")
	r := recs["pypi"]
	if len(r.Affected) != 1 {
		t.Fatalf("affected %+v", r.Affected)
	}
	a := r.Affected[0]
	if a.Action.Type != feed.ActionBumpDependency || strings.Join(a.Action.FixedVersions, ",") != "0.6.16" {
		t.Fatalf("action %+v", a.Action)
	}
	if len(a.Ranges) != 1 || a.Ranges[0].Type != "ECOSYSTEM" {
		t.Fatalf("ranges %+v", a.Ranges)
	}
	if len(a.Versions) != 4 || len(r.ConfidenceHints) != 0 {
		t.Fatalf("versions %v hints %v", a.Versions, r.ConfidenceHints)
	}
}

// An OSS-Fuzz record with only a GIT range and a versions list: the versions
// list stays, and with no usable fixed version the action is remove_or_mitigate.
func TestConvertGitOnlyWithVersions(t *testing.T) {
	recs, _ := Convert(load(t, "osv-ujson-git-versions.json"), "PyPI")
	r := recs["pypi"]
	a := r.Affected[0]
	if len(a.Ranges) != 0 || len(a.Versions) != 17 {
		t.Fatalf("ranges %+v versions %v", a.Ranges, a.Versions)
	}
	if a.Action.Type != feed.ActionRemoveOrMitigate || len(a.Action.FixedVersions) != 0 {
		t.Fatalf("action %+v", a.Action)
	}
	if len(r.ConfidenceHints) != 0 {
		t.Fatalf("hints %v", r.ConfidenceHints)
	}
}

// A record with only a GIT range and no versions list has no version data
// left, so it gets the no_version_range hint instead of matching every
// version with certainty.
func TestConvertGitOnlyNoVersions(t *testing.T) {
	recs, _ := Convert(load(t, "osv-tensorflow-git-only.json"), "PyPI")
	r := recs["pypi"]
	a := r.Affected[0]
	if len(a.Ranges) != 0 || len(a.Versions) != 0 || a.Action.Type != feed.ActionRemoveOrMitigate {
		t.Fatalf("affected %+v", a)
	}
	if len(r.ConfidenceHints) != 1 || r.ConfidenceHints[0] != "no_version_range" {
		t.Fatalf("hints %v", r.ConfidenceHints)
	}
}

// An entry that has no ranges and no versions in the source is left as it is:
// only a dropped GIT range adds the hint.
func TestConvertNoRangesInSourceNoHint(t *testing.T) {
	r := mustOne(t, Vuln{ID: "X-3", Affected: []Affected{{Package: Package{Ecosystem: "npm", Name: "x"}}}})
	if len(r.ConfidenceHints) != 0 {
		t.Fatalf("hints %v", r.ConfidenceHints)
	}
}

// The Go call check needs the vulnerable import paths and symbols, and only
// Go records carry them.
func TestConvertGoImports(t *testing.T) {
	goSpec := []byte(`{"imports":[{"path":"net/url","goos":["linux"],"symbols":["Parse","URL.String"]},{"path":"example.com/x/y"}]}`)
	recs, warns := Convert(Vuln{ID: "GO-1", Affected: []Affected{{
		Package: Package{Ecosystem: "Go", Name: "stdlib"}, EcosystemSpecific: goSpec,
	}}}, "Go")
	if len(warns) != 0 {
		t.Fatalf("warns %v", warns)
	}
	got := recs["go"].Affected[0].Imports
	want := []feed.GoImport{{Path: "net/url", Symbols: []string{"Parse", "URL.String"}}, {Path: "example.com/x/y"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("imports %+v", got)
	}

	npm := mustOne(t, Vuln{ID: "N-1", Affected: []Affected{{
		Package: Package{Ecosystem: "npm", Name: "x"}, EcosystemSpecific: goSpec,
	}}})
	if len(npm.Affected[0].Imports) != 0 {
		t.Fatalf("npm imports %+v", npm.Affected[0].Imports)
	}

	none, _ := Convert(Vuln{ID: "GO-2", Affected: []Affected{{Package: Package{Ecosystem: "Go", Name: "m"}}}}, "Go")
	if len(none["go"].Affected[0].Imports) != 0 {
		t.Fatalf("imports %+v", none["go"].Affected[0].Imports)
	}

	bad, warns := Convert(Vuln{ID: "GO-3", Affected: []Affected{{
		Package: Package{Ecosystem: "Go", Name: "m"}, EcosystemSpecific: []byte(`{"imports":"nope"}`),
	}}}, "Go")
	if len(bad["go"].Affected) != 1 || len(bad["go"].Affected[0].Imports) != 0 || len(warns) != 1 {
		t.Fatalf("bad ecosystem_specific: %+v warns=%v", bad, warns)
	}
}

// TestConvertFullLeavesOutTheEntriesThatCanNeverApply covers the filters of
// design sections 4.1 to 4.4b and ruling R520: an entry that a filter names
// is skipped, a record keeps its other entries in each shard, and a shard
// with no entry left gets no record. Each row lists the entries it expects
// by shard, as "<ecosystem>/<package>".
func TestConvertFullLeavesOutTheEntriesThatCanNeverApply(t *testing.T) {
	rng := func(events ...Event) []Range { return []Range{{Type: "ECOSYSTEM", Events: events}} }
	intro := func(v string) Event { return Event{Introduced: v} }
	fixed := func(v string) Event { return Event{Fixed: v} }
	entry := func(eco, name string, ranges []Range) Affected {
		return Affected{Package: Package{Ecosystem: eco, Name: name}, Ranges: ranges}
	}
	urgency := func(a Affected, raw string) Affected {
		a.EcosystemSpecific = []byte(raw)
		return a
	}
	versions := func(a Affected, vs ...string) Affected {
		a.Versions = vs
		return a
	}
	debFix := rng(intro("0"), fixed("1.0-1"))
	alpFix := rng(intro("0"), fixed("1.2-r0"))
	zero := rng(intro("0"), fixed("0-r0"))

	rows := []struct {
		name     string
		base     string
		affected []Affected
		want     map[string][]string
	}{
		{"kernel entry alone", "Debian", []Affected{entry("Debian:12", "linux", debFix)}, nil},
		{"versioned kernel entry alone", "Debian", []Affected{entry("Debian:12", "linux-6.12", debFix)}, nil},
		{"kernel entry beside a real package", "Debian", []Affected{
			entry("Debian:12", "linux", debFix), entry("Debian:12", "openssl", debFix),
		}, map[string][]string{"debian-12": {"Debian:12/openssl"}}},
		{"kernel entry in one release, a real package in another", "Debian", []Affected{
			entry("Debian:12", "linux", debFix), entry("Debian:13", "openssl", debFix),
		}, map[string][]string{"debian-13": {"Debian:13/openssl"}}},
		{"intel-microcode", "Debian", []Affected{entry("Debian:12", "intel-microcode", debFix)}, nil},
		{"amd64-microcode", "Debian", []Affected{entry("Debian:12", "amd64-microcode", debFix)}, nil},
		{"firmware-nonfree", "Debian", []Affected{entry("Debian:12", "firmware-nonfree", debFix)}, nil},
		{"shim", "Debian", []Affected{entry("Debian:12", "shim", debFix)}, nil},
		{"zfs-linux", "Debian", []Affected{entry("Debian:12", "zfs-linux", debFix)}, nil},
		{"nvidia-open-gpu-kernel-modules", "Debian", []Affected{entry("Debian:12", "nvidia-open-gpu-kernel-modules", debFix)}, nil},
		{"qemu stays", "Debian", []Affected{entry("Debian:12", "qemu", debFix)},
			map[string][]string{"debian-12": {"Debian:12/qemu"}}},
		{"unimportant", "Debian", []Affected{
			urgency(entry("Debian:12", "botan", debFix), `{"urgency":"unimportant"}`),
			urgency(entry("Debian:13", "botan", debFix), `{"urgency":"low"}`),
		}, map[string][]string{"debian-13": {"Debian:13/botan"}}},
		{"end-of-life stays", "Debian", []Affected{urgency(entry("Debian:12", "botan", debFix), `{"urgency":"end-of-life"}`)},
			map[string][]string{"debian-12": {"Debian:12/botan"}}},
		{"not yet assigned stays", "Debian", []Affected{urgency(entry("Debian:12", "botan", debFix), `{"urgency":"not yet assigned"}`)},
			map[string][]string{"debian-12": {"Debian:12/botan"}}},
		{"an ecosystem_specific that does not parse stays", "Debian", []Affected{urgency(entry("Debian:12", "botan", debFix), `["unimportant"]`)},
			map[string][]string{"debian-12": {"Debian:12/botan"}}},
		{"Alpine introduced 0, fixed 0-r0", "Alpine", []Affected{entry("Alpine:v3.20", "yt-dlp", zero)}, nil},
		{"Alpine introduced 2021.04.11, fixed 0-r0", "Alpine", []Affected{
			entry("Alpine:v3.20", "yt-dlp", rng(intro("2021.04.11"), fixed("0-r0"))),
		}, nil},
		{"Alpine fixed 0-r0 and fixed 1.2-r0 stays", "Alpine", []Affected{
			entry("Alpine:v3.20", "yt-dlp", []Range{zero[0], alpFix[0]}),
		}, map[string][]string{"alpine-v3.20": {"Alpine:v3.20/yt-dlp"}}},
		{"Alpine fixed 0-r0 with a versions list stays", "Alpine", []Affected{
			versions(entry("Alpine:v3.20", "yt-dlp", zero), "2021.04.11-r0"),
		}, map[string][]string{"alpine-v3.20": {"Alpine:v3.20/yt-dlp"}}},
		{"Alpine fixed 0-r0 with last_affected stays", "Alpine", []Affected{
			entry("Alpine:v3.20", "yt-dlp", []Range{zero[0], {Type: "ECOSYSTEM", Events: []Event{intro("2"), {LastAffected: "2.1-r0"}}}}),
		}, map[string][]string{"alpine-v3.20": {"Alpine:v3.20/yt-dlp"}}},
		{"Alpine fixed 0-r0 with limit stays", "Alpine", []Affected{
			entry("Alpine:v3.20", "yt-dlp", rng(intro("0"), fixed("0-r0"), Event{Limit: "3-r0"})),
		}, map[string][]string{"alpine-v3.20": {"Alpine:v3.20/yt-dlp"}}},
		{"Alpine introduced 0, fixed 0-r0, introduced 2.0 stays", "Alpine", []Affected{
			entry("Alpine:v3.20", "yt-dlp", rng(intro("0"), fixed("0-r0"), intro("2.0"))),
		}, map[string][]string{"alpine-v3.20": {"Alpine:v3.20/yt-dlp"}}},
		{"Alpine fixed 0-r0 and an open introduced 2.0 in a second range stays", "Alpine", []Affected{
			entry("Alpine:v3.20", "yt-dlp", []Range{zero[0], {Type: "ECOSYSTEM", Events: []Event{intro("2.0")}}}),
		}, map[string][]string{"alpine-v3.20": {"Alpine:v3.20/yt-dlp"}}},
		{"Alpine linux-lts", "Alpine", []Affected{entry("Alpine:v3.20", "linux-lts", alpFix)}, nil},
		{"Ubuntu linux stays", "Ubuntu", []Affected{entry("Ubuntu:24.04:LTS", "linux", debFix)},
			map[string][]string{"ubuntu-24.04-lts": {"Ubuntu:24.04:LTS/linux"}}},
		{"Ubuntu unimportant stays", "Ubuntu", []Affected{urgency(entry("Ubuntu:24.04:LTS", "botan", debFix), `{"urgency":"unimportant"}`)},
			map[string][]string{"ubuntu-24.04-lts": {"Ubuntu:24.04:LTS/botan"}}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			recs, _ := ConvertFull(Vuln{ID: "X-1", Affected: row.affected}, row.base)
			got := map[string][]string{}
			for shard, rec := range recs {
				// A shard with a record and no entry still shows.
				got[shard] = nil
				for _, a := range rec.Affected {
					got[shard] = append(got[shard], a.Ecosystem+"/"+a.Package)
				}
			}
			want := row.want
			if want == nil {
				want = map[string][]string{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("entries by shard = %v, want %v", got, want)
			}
		})
	}
}
