package cvelist

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/mapping"
	mappingdata "github.com/deiu/flare/mapping"
)

func testMapping(t *testing.T) *mapping.Mapping {
	t.Helper()
	m, err := mapping.Load(filepath.Join("testdata", "products.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func convertFixture(t *testing.T, name string) Result {
	t.Helper()
	res, err := Convert(fixture(t, name), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func oneAffected(t *testing.T, res Result, shard string) (feed.Record, feed.Affected) {
	t.Helper()
	rec, ok := res.Records[shard]
	if !ok {
		t.Fatalf("no record in shard %q: %v", shard, res.Records)
	}
	if len(rec.Affected) != 1 {
		t.Fatalf("want 1 affected, got %+v", rec.Affected)
	}
	return rec, rec.Affected[0]
}

func TestChromeAdpOnly(t *testing.T) {
	res := convertFixture(t, "CVE-2024-7971.json")
	if res.CVE != "CVE-2024-7971" || res.Rejected {
		t.Fatalf("bad result %+v", res)
	}
	if res.Severity.CNA.Level != "" {
		t.Errorf("CNA severity should be empty: %+v", res.Severity.CNA)
	}
	adp := res.Severity.ADP
	if adp.Level != feed.SeverityHigh || adp.Source != "cisa-adp" ||
		adp.Vector != "CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:U/C:H/I:H/A:H" {
		t.Errorf("ADP severity %+v", adp)
	}
	rec, aff := oneAffected(t, res, "flare-macapp")
	if rec.Severity != adp || rec.ID != "CVE-2024-7971" || rec.Kind != feed.KindVuln {
		t.Errorf("record %+v", rec)
	}
	if aff.Ecosystem != feed.EcoMacApp || aff.Package != "chrome" {
		t.Errorf("affected %+v", aff)
	}
	wantRanges := []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "0"}, {Fixed: "128.0.6613.84"}}}}
	if !reflect.DeepEqual(aff.Ranges, wantRanges) {
		t.Errorf("ranges %+v", aff.Ranges)
	}
	if aff.Action.Type != feed.ActionUpdateApp || !slices.Equal(aff.Action.FixedVersions, []string{"128.0.6613.84"}) {
		t.Errorf("action %+v", aff.Action)
	}
	if len(rec.Refs) == 0 || rec.Refs[0] != "https://www.cve.org/CVERecord?id=CVE-2024-7971" || len(rec.Refs) > 5 {
		t.Errorf("refs %v", rec.Refs)
	}
	if rec.Summary == "" {
		t.Error("empty summary")
	}
	if slices.Contains(rec.ConfidenceHints, "no_version_range") {
		t.Errorf("hints %v", rec.ConfidenceHints)
	}
}

func TestCNASeverityAndSemver(t *testing.T) {
	res := convertFixture(t, "CVE-2023-46035.json")
	cna := res.Severity.CNA
	if cna.Level != feed.SeverityMedium || cna.Source != "cna" || cna.Vector != "CVSS:3.1/AV:N/AC:H/PR:N/UI:N/S:U/C:H/I:N/A:N" {
		t.Errorf("CNA severity %+v", cna)
	}
	if res.Severity.ADP.Level != "" {
		t.Errorf("ADP severity %+v", res.Severity.ADP)
	}
	rec, aff := oneAffected(t, res, "flare-macapp")
	if rec.Severity != cna {
		t.Errorf("record severity %+v", rec.Severity)
	}
	want := []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}, {Fixed: "0.3.0"}}}}
	if !reflect.DeepEqual(aff.Ranges, want) {
		t.Errorf("ranges %+v", aff.Ranges)
	}
}

func TestRejected(t *testing.T) {
	res := convertFixture(t, "CVE-2023-46050.json")
	if !res.Rejected || res.CVE != "CVE-2023-46050" || len(res.Records) != 0 {
		t.Fatalf("%+v", res)
	}
}

func TestVersionNotApplicable(t *testing.T) {
	res := convertFixture(t, "CVE-2023-46054.json")
	rec, aff := oneAffected(t, res, "flare-runtime")
	if aff.Package != "na-product" || len(aff.Ranges) != 0 || len(aff.Versions) != 0 {
		t.Errorf("affected %+v", aff)
	}
	if !slices.Contains(rec.ConfidenceHints, "no_version_range") {
		t.Errorf("hints %v", rec.ConfidenceHints)
	}
	if aff.Action.Type != feed.ActionRemoveOrMitigate {
		t.Errorf("action %+v", aff.Action)
	}
}

func TestLessThanOrEqualFromNA(t *testing.T) {
	res := convertFixture(t, "CVE-2023-46067.json")
	_, aff := oneAffected(t, res, "flare-runtime")
	want := []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "0"}, {LastAffected: "1.2.3"}}}}
	if !reflect.DeepEqual(aff.Ranges, want) {
		t.Errorf("ranges %+v", aff.Ranges)
	}
	if len(aff.Action.FixedVersions) != 0 {
		t.Errorf("action %+v", aff.Action)
	}
}

func TestFirefoxByADPCPE(t *testing.T) {
	res := convertFixture(t, "CVE-2024-29943.json")
	rec, aff := oneAffected(t, res, "flare-macapp")
	if aff.Package != "firefox" {
		t.Errorf("package %q", aff.Package)
	}
	want := []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "0"}, {Fixed: "124.0.1"}}}}
	if !reflect.DeepEqual(aff.Ranges, want) {
		t.Errorf("ranges %+v", aff.Ranges)
	}
	if !slices.Contains(rec.ConfidenceHints, "mapping_not_exact") {
		t.Errorf("hints %v", rec.ConfidenceHints)
	}
}

func TestUnmappedKeepsSeverity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.yaml")
	y := "products:\n  - id: other\n    kind: macapp\n    name: Other\n    cve_products:\n      - {vendor: acme, product: widget}\n    version_scheme: dotted\n"
	if err := os.WriteFile(path, []byte(y), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := mapping.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(fixture(t, "CVE-2023-46035.json"), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 0 || res.Severity.CVE != "CVE-2023-46035" || res.Severity.CNA.Level != feed.SeverityMedium {
		t.Fatalf("%+v", res)
	}
}

func TestMalformedJSON(t *testing.T) {
	if _, err := Convert([]byte("{not json"), testMapping(t), nil); err == nil {
		t.Fatal("want error")
	}
}

func cveDoc(cna string, adp string) []byte {
	return []byte(`{"cveMetadata":{"cveId":"CVE-2099-0001","state":"PUBLISHED","dateUpdated":"2099-01-02T03:04:05.000Z"},"containers":{"cna":` + cna + `,"adp":[` + adp + `]}}`)
}

func TestInvalidVectorWarnsAndFallsThrough(t *testing.T) {
	cna := `{"descriptions":[{"lang":"fr","value":"bonjour"},{"lang":"en-US","value":"hello"}],
	 "metrics":[{"cvssV3_1":{"vectorString":"garbage"},"cvssV3_0":{"vectorString":"CVSS:3.0/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}}],
	 "affected":[{"vendor":"Google","product":"Chrome","versions":[{"version":"1.0","status":"affected"}]}]}`
	res, err := Convert(cveDoc(cna, ""), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "garbage") {
		t.Errorf("warnings %v", res.Warnings)
	}
	if res.Severity.CNA.Level != feed.SeverityCritical {
		t.Errorf("CNA %+v", res.Severity.CNA)
	}
	rec, aff := oneAffected(t, res, "flare-macapp")
	if rec.Summary != "hello" {
		t.Errorf("summary %q", rec.Summary)
	}
	if !slices.Equal(aff.Versions, []string{"1.0"}) {
		t.Errorf("versions %v", aff.Versions)
	}
}

func TestSkipsUnusableVersionsAndNonAffected(t *testing.T) {
	cna := `{"affected":[{"vendor":"Google","product":"Chrome","defaultStatus":"affected","versions":[
	  {"version":"*","status":"affected"},
	  {"version":"unspecified","status":"affected"},
	  {"version":"2.0","status":"unaffected","lessThan":"3.0"},
	  {"version":"4.0","lessThan":"*","status":"affected"},
	  {"version":"all versions","status":"affected"}]}]}`
	res, err := Convert(cveDoc(cna, ""), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	rec, aff := oneAffected(t, res, "flare-macapp")
	if len(aff.Ranges) != 0 || len(aff.Versions) != 0 {
		t.Errorf("affected %+v", aff)
	}
	if !slices.Contains(rec.ConfidenceHints, "no_version_range") {
		t.Errorf("hints %v", rec.ConfidenceHints)
	}
}

func TestTwoProductsSameShardAndOtherShard(t *testing.T) {
	cna := `{"affected":[
	 {"vendor":"Google","product":"Chrome","versions":[{"version":"0","lessThan":"10","status":"affected","versionType":"semver"}]},
	 {"vendor":"fnando","product":"svg_optimizer","versions":[{"version":"1.0","lessThanOrEqual":"1.5","status":"affected"}]},
	 {"vendor":"Qwerty23","product":"Rocket Font","versions":[{"version":"2.0","status":"affected"}]}]}`
	res, err := Convert(cveDoc(cna, ""), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 2 {
		t.Fatalf("records %v", res.Records)
	}
	mac := res.Records["flare-macapp"]
	if len(mac.Affected) != 2 || mac.Affected[0].Package != "chrome" || mac.Affected[1].Package != "svg-optimizer" {
		t.Fatalf("macapp %+v", mac.Affected)
	}
	if got := mac.Affected[1].Ranges[0].Events[0].Introduced; got != "1.0" {
		t.Errorf("introduced %q", got)
	}
	rt := res.Records["flare-runtime"]
	if len(rt.Affected) != 1 || !slices.Equal(rt.Affected[0].Versions, []string{"2.0"}) {
		t.Errorf("runtime %+v", rt.Affected)
	}
}

func TestSummaryIsTheFeedCutOfTheDescription(t *testing.T) {
	long := strings.Repeat("é", 300)
	cna := `{"descriptions":[{"lang":"en","value":"` + long + `"}],
	 "affected":[{"vendor":"Google","product":"Chrome","versions":[{"version":"1","status":"affected"}]}]}`
	res, err := Convert(cveDoc(cna, ""), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Records["flare-macapp"].Summary; got != feed.CutSummary(long) {
		t.Errorf("summary %q is not the feed cut of the description", got)
	}
}

func chromeCNA(defaultStatus, versions string) string {
	ds := ""
	if defaultStatus != "" {
		ds = `"defaultStatus":"` + defaultStatus + `",`
	}
	return `{"affected":[{"vendor":"Google","product":"Chrome",` + ds + `"versions":[` + versions + `]}]}`
}

func TestDefaultStatusRules(t *testing.T) {
	cases := map[string]struct {
		cna  string
		want bool
	}{
		"unaffected only":               {chromeCNA("unaffected", `{"version":"1.0","status":"unaffected"}`), false},
		"unknown, no affected":          {chromeCNA("unknown", ``), false},
		"no status, no versions":        {chromeCNA("", ``), false},
		"default affected, no versions": {chromeCNA("affected", ``), true},
		"affected version":              {chromeCNA("unaffected", `{"version":"1.0","status":"affected"}`), true},
	}
	for name, c := range cases {
		res, err := Convert(cveDoc(c.cna, ""), testMapping(t), nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(res.Records) == 1; got != c.want {
			t.Errorf("%s: record present = %v, want %v", name, got, c.want)
		}
	}
	res, _ := Convert(cveDoc(chromeCNA("affected", ``), ""), testMapping(t), nil)
	if !slices.Contains(res.Records["flare-macapp"].ConfidenceHints, "no_version_range") {
		t.Errorf("hints %v", res.Records["flare-macapp"].ConfidenceHints)
	}
}

func TestDroppedRangeLeavesNoFixedVersion(t *testing.T) {
	res, err := Convert(cveDoc(chromeCNA("", `{"version":">= 1.0","lessThan":"1.5","status":"affected"}`), ""), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	rec, aff := oneAffected(t, res, "flare-macapp")
	if len(aff.Ranges) != 0 || len(aff.Action.FixedVersions) != 0 || aff.Action.Type != feed.ActionRemoveOrMitigate {
		t.Errorf("affected %+v", aff)
	}
	if len(res.Warnings) != 1 || !slices.Contains(rec.ConfidenceHints, "no_version_range") {
		t.Errorf("warnings %v hints %v", res.Warnings, rec.ConfidenceHints)
	}
}

func TestPartialRangeHint(t *testing.T) {
	res, err := Convert(cveDoc(chromeCNA("", `{"version":"0","lessThan":"3.2","status":"affected"},{"version":"4.0","lessThan":"*","status":"affected"}`), ""), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	rec, aff := oneAffected(t, res, "flare-macapp")
	if len(aff.Ranges) != 1 || !slices.Equal(aff.Action.FixedVersions, []string{"3.2"}) {
		t.Errorf("affected %+v", aff)
	}
	if !slices.Contains(rec.ConfidenceHints, "partial_version_range") || slices.Contains(rec.ConfidenceHints, "no_version_range") {
		t.Errorf("hints %v", rec.ConfidenceHints)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "lessThan") {
		t.Errorf("warnings %v", res.Warnings)
	}
}

func TestSkippedEntryKinds(t *testing.T) {
	for name, v := range map[string]string{
		"git":      `{"version":"abc","lessThan":"def","status":"affected","versionType":"git"}`,
		"changes":  `{"version":"1.0","lessThanOrEqual":"2.0","status":"affected","changes":[{"at":"1.5","status":"unaffected"}]}`,
		"wildcard": `{"version":"6.1.*","status":"affected"}`,
		"x":        `{"version":"1.0","lessThan":"1.x","status":"affected"}`,
	} {
		res, err := Convert(cveDoc(chromeCNA("", `{"version":"0","lessThan":"9","status":"affected"},`+v), ""), testMapping(t), nil)
		if err != nil {
			t.Fatal(err)
		}
		rec, aff := oneAffected(t, res, "flare-macapp")
		if len(aff.Ranges) != 1 || len(aff.Versions) != 0 || len(res.Warnings) != 1 ||
			!slices.Contains(rec.ConfidenceHints, "partial_version_range") {
			t.Errorf("%s: affected %+v warnings %v hints %v", name, aff, res.Warnings, rec.ConfidenceHints)
		}
	}
}

// TestAWordWithNoDigitIsNotAVersion covers ruling R426: a version value with
// no digit (Microsoft's lessThan "publication") makes its entry unusable, so
// it never becomes a range bound, an exact version or a fixed version. When
// it is the only entry, the product keeps an affected entry with no range,
// which the engine reports as not sure.
func TestAWordWithNoDigitIsNotAVersion(t *testing.T) {
	for name, entry := range map[string]string{
		"lessThan word":                  `{"version":"1.0.0","lessThan":"publication","status":"affected","versionType":"custom"}`,
		"lessThanOrEqual word":           `{"version":"1.0","lessThanOrEqual":"next","status":"affected"}`,
		"exact word":                     `{"version":"unknown","status":"affected"}`,
		"comparison word":                `{"version":"< next","status":"affected"}`,
		"start word beside a real bound": `{"version":"unknown","lessThan":"1.5","status":"affected"}`,
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Convert(cveDoc(chromeCNA("", entry), ""), testMapping(t), nil)
			if err != nil {
				t.Fatal(err)
			}
			rec, aff := oneAffected(t, res, "flare-macapp")
			if len(aff.Ranges) != 0 || len(aff.Versions) != 0 || len(aff.Action.FixedVersions) != 0 {
				t.Errorf("affected %+v", aff)
			}
			if !slices.Contains(rec.ConfidenceHints, "no_version_range") || len(res.Warnings) != 1 {
				t.Errorf("hints %v warnings %v", rec.ConfidenceHints, res.Warnings)
			}
		})
	}
}

func TestRangeWithRealStart(t *testing.T) {
	res, err := Convert(cveDoc(chromeCNA("", `{"version":"1.0","lessThan":"2.0","status":"affected"}`), ""), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, aff := oneAffected(t, res, "flare-macapp")
	want := []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "1.0"}, {Fixed: "2.0"}}}}
	if !reflect.DeepEqual(aff.Ranges, want) || len(res.Warnings) != 0 {
		t.Errorf("ranges %+v warnings %v", aff.Ranges, res.Warnings)
	}
}

func TestADPCPEPairing(t *testing.T) {
	cna := `{"affected":[
	 {"vendor":"Mozilla","product":"Firefox","versions":[{"version":"unspecified","lessThan":"124.0.1","status":"affected"}]},
	 {"vendor":"Mozilla","product":"Firefox ESR","versions":[{"version":"unspecified","lessThan":"115.9.1","status":"affected"}]},
	 {"vendor":"Mozilla","product":"Thunderbird","versions":[{"version":"unspecified","lessThan":"115.9.0","status":"affected"}]}]}`
	adp := `{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[
	 {"vendor":"mozilla","product":"firefox","cpes":["cpe:2.3:a:mozilla:firefox:*:*:*:*:*:*:*:*"]},
	 {"vendor":"mozilla","product":"firefox_esr","cpes":["cpe:2.3:a:mozilla:firefox_esr:*:*:*:*:*:*:*:*"]},
	 {"vendor":"mozilla","product":"thunderbird","cpes":["cpe:2.3:a:mozilla:thunderbird:*:*:*:*:*:*:*:*"]}]}`
	res, err := Convert(cveDoc(cna, adp), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, aff := oneAffected(t, res, "flare-macapp")
	want := []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "0"}, {Fixed: "124.0.1"}}}}
	if aff.Package != "firefox" || !reflect.DeepEqual(aff.Ranges, want) {
		t.Errorf("affected %+v", aff)
	}
}

func TestVendorProductMatchBeatsADPCPE(t *testing.T) {
	// svg-optimizer is later in the mapping than chrome, which the ADP CPE matches.
	cna := `{"affected":[{"vendor":"fnando","product":"svg_optimizer","versions":[{"version":"0","lessThan":"5","status":"affected"}]}]}`
	adp := `{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[{"vendor":"fnando","product":"svg_optimizer","cpes":["cpe:2.3:a:google:chrome:*:*:*:*:*:*:*:*"]}]}`
	res, err := Convert(cveDoc(cna, adp), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, aff := oneAffected(t, res, "flare-macapp")
	if aff.Package != "svg-optimizer" {
		t.Errorf("package %q", aff.Package)
	}
}

func TestPlaceholderBesideRangeIsPartial(t *testing.T) {
	res, err := Convert(cveDoc(chromeCNA("", `{"version":"1.0","lessThan":"2.0","status":"affected"},{"version":"*","status":"affected"}`), ""), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	rec, aff := oneAffected(t, res, "flare-macapp")
	if len(aff.Ranges) != 1 || !slices.Contains(rec.ConfidenceHints, "partial_version_range") {
		t.Errorf("affected %+v hints %v", aff, rec.ConfidenceHints)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings %v", res.Warnings)
	}
}

func TestMissingDateNoWarning(t *testing.T) {
	doc := `{"cveMetadata":{"cveId":"CVE-2099-0003","state":"PUBLISHED"},"containers":{"cna":` +
		chromeCNA("", `{"version":"0","lessThan":"5","status":"affected"}`) + `}}`
	res, err := Convert([]byte(doc), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings %v", res.Warnings)
	}
}

func TestBadDateWarns(t *testing.T) {
	doc := `{"cveMetadata":{"cveId":"CVE-2099-0002","state":"PUBLISHED","dateUpdated":"yesterday"},"containers":{"cna":` +
		chromeCNA("", `{"version":"0","lessThan":"5","status":"affected"}`) + `}}`
	res, err := Convert([]byte(doc), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "dateUpdated") {
		t.Errorf("warnings %v", res.Warnings)
	}
}

// chromeWith builds a Chrome CVE with the given description and platforms JSON
// (for example `["Windows"]`, or "" for none) and one version entry.
func chromeWith(t *testing.T, desc, platforms, version string) Result {
	t.Helper()
	pl := ""
	if platforms != "" {
		pl = `"platforms":` + platforms + `,`
	}
	raw := `{"cveMetadata":{"cveId":"CVE-2026-1","state":"PUBLISHED"},"containers":{"cna":{
"descriptions":[{"lang":"en","value":"` + desc + `"}],
"affected":[{"vendor":"Google","product":"Chrome",` + pl + `"versions":[{"version":"` + version + `","status":"affected"}]}]}}}`
	res, err := Convert([]byte(raw), testMapping(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestIOSOnlyRecordIsSkipped(t *testing.T) {
	res := convertFixture(t, "CVE-2020-6497.json")
	if len(res.Records) != 0 || res.PlatformSkipped != 1 {
		t.Fatalf("records %v skipped %d", res.Records, res.PlatformSkipped)
	}
	if res.Severity.CVE != "CVE-2020-6497" {
		t.Errorf("severity row lost: %+v", res.Severity)
	}
}

func TestPlatformFilter(t *testing.T) {
	cases := []struct {
		name, desc, platforms string
		keep                  bool
	}{
		{"windows mac linux", "A flaw in Chrome on Windows, Mac and Linux", "", true},
		{"android only", "A flaw in Chrome on Android", "", false},
		{"chrome os spaced", "A flaw in Chrome on Chrome OS", "", false},
		{"fuchsia", "A flaw on Fuchsia", "", false},
		{"no os word", "A flaw in Chrome V8", "", true},
		{"macos word", "On macOS and on Windows", "", true},
		{"mac os x", "on Linux and Mac OS X", "", true},
		{"substring is no word", "A flaw on Windowsill", "", true},
		{"platforms windows only", "A flaw in Chrome", `["Windows"]`, false},
		{"platforms macOS", "A flaw on Windows", `["Windows","macOS"]`, true},
		{"platforms darwin", "x", `["Darwin"]`, true},
		{"platforms beat description", "A flaw in Chrome on Android", `["Mac"]`, true},
		// Mozilla phrasing (no platforms list).
		{"only affected windows", "This issue only affected Windows operating systems. Other operating systems are unaffected.", "", false},
		{"only affects product on linux", "This bug only affects Firefox for Linux users.", "", false},
		{"only affects windows installs", "The flaw only affects installations of Chrome running Windows.", "", false},
		{"only os is affected", "The archive is extracted outside the target folder. Only Windows is affected.", "", false},
		{"product for os", "Chrome for Android before 120 allows a remote attacker to spoof the UI.", "", false},
		{"product for os and plain product", "This vulnerability affects Chrome < 80 and Chrome for Android < 80.", "", true},
		{"other product for os", "Docker Desktop for Windows before 4.15.0 allows local users to gain privileges.", "", true},
		{"others unaffected", "A crash in the Windows installer. Other operating systems are not affected.", "", false},
		{"others unaffected, no os named", "This bug only affected the application on Apple M series hardware. Other platforms were unaffected.", "", true},
		{"others unaffected, os only in product list", "Certain WebGL operations on Apple silicon could corrupt memory. *This bug only affected the application on Apple M series hardware. Other platforms were unaffected.* This vulnerability affects Chrome < 133 and Chrome for Android < 133.", "", true},
		{"others unaffected, os in the same sentence", "A crash in the sandbox. 32-bit Windows and other operating systems are unaffected.", "", true},
		{"others unaffected, cpu named", "This issue only affected Armv7-A systems. Other operating systems are unaffected.", "", true},
		{"windows and macos", "Chrome for Windows and macOS before 4.15.0 allows local users to gain privileges.", "", true},
		{"only affected mac", "This issue only affected macOS. Other operating systems are unaffected.", "", true},
		// A platforms list decides only when a value names an operating system.
		{"platforms unknown", "A flaw in Chrome", `["Unknown"]`, true},
		{"platforms architecture only", "A flaw in Chrome", `["x64-based Systems","32-bit Systems"]`, true},
		{"platforms architecture, text names windows", "A flaw in Chrome for Windows", `["x64"]`, false},
		{"platforms windows version", "A flaw in Chrome", `["Windows 10 Version 1809 for x64-based Systems"]`, false},
		{"platforms windows and arch", "A flaw in Chrome", `["Windows","x86"]`, false},
		{"platforms MacOS among others", "A flaw in Chrome", `["Android","Linux","MacOS","Windows","iOS"]`, true},
		{"platforms unix", "A flaw in Chrome", `["Linux","Unix"]`, true},
	}
	for _, c := range cases {
		res := chromeWith(t, c.desc, c.platforms, "1.0")
		if got := len(res.Records) > 0; got != c.keep {
			t.Errorf("%s: kept=%v, want %v", c.name, got, c.keep)
		}
		if !c.keep && res.PlatformSkipped != 1 {
			t.Errorf("%s: skipped %d", c.name, res.PlatformSkipped)
		}
	}
}

func TestComparisonVersionText(t *testing.T) {
	from0 := func(end feed.Event) []feed.Range {
		return []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "0"}, end}}}
	}
	for _, c := range []struct {
		text     string
		ranges   []feed.Range
		versions []string
	}{
		{"< 83", from0(feed.Event{Fixed: "83"}), nil},
		{"<83", from0(feed.Event{Fixed: "83"}), nil},
		{"<= 1.2.3", from0(feed.Event{LastAffected: "1.2.3"}), nil},
		{"< 1.19.9b", from0(feed.Event{Fixed: "1.19.9b"}), nil},
		{"<= 2.4", from0(feed.Event{LastAffected: "2.4"}), nil},
		{">= 8.5.0, <= 10.0.1", []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "8.5.0"}, {LastAffected: "10.0.1"}}}}, nil},
		{">=1.0 and <1.5", []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "1.0"}, {Fixed: "1.5"}}}}, nil},
		{"< 1.5, >= 1.0", []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "1.0"}, {Fixed: "1.5"}}}}, nil},
		{"= 1.2.3", nil, []string{"1.2.3"}},
	} {
		res := chromeWith(t, "d", "", c.text)
		_, aff := oneAffected(t, res, "flare-macapp")
		if !reflect.DeepEqual(aff.Ranges, c.ranges) || !slices.Equal(aff.Versions, c.versions) {
			t.Errorf("%q: ranges %+v, versions %v; want %+v, %v", c.text, aff.Ranges, aff.Versions, c.ranges, c.versions)
		}
		if len(res.Warnings) != 0 {
			t.Errorf("%q: warnings %v", c.text, res.Warnings)
		}
	}
	// Text that is not one or two plain comparisons stays unparsed: the
	// entry gives no range and a warning. ">" has no OSV event, because an
	// introduced event includes its own version. A lone ">=" often means
	// "from V, fix not known", so it would make fixed versions certain.
	for _, text := range []string{
		"< 1.x",
		"Fixed in OpenSSL 1.1.1j (Affected 1.1.1-1.1.1i)",
		"all versions",
		"> 1.0",
		">= 2.0",
		"< 1.0, < 2.0",
		"< 1.0,",
		">= 1.0, = 1.2",
	} {
		res := chromeWith(t, "d", "", text)
		_, aff := oneAffected(t, res, "flare-macapp")
		if len(aff.Ranges) != 0 || len(aff.Versions) != 0 || len(res.Warnings) != 1 {
			t.Errorf("%q: ranges %+v, versions %v, warnings %v; want none and one warning", text, aff.Ranges, aff.Versions, res.Warnings)
		}
	}
}

func TestNotMacProductName(t *testing.T) {
	cases := []struct {
		name, product, desc string
		want                bool
	}{
		{"product for ios", "Firefox for iOS", "The padlock icon could show HTTPS. This vulnerability affects Firefox for iOS < 131.2.", true},
		{"docker desktop for windows", "Docker Desktop", "Docker Desktop for Windows before 4.15.0 allows local users to gain privileges. Docker Desktop for Windows is affected.", true},
		{"docker desktop also named alone", "Docker Desktop", "Docker Desktop for Windows before 4.15.0 lets Docker Desktop users gain privileges.", false},
		{"docker desktop for windows and macos", "Docker Desktop", "Docker Desktop for Windows and macOS before 4.15.0 allows local users to gain privileges.", false},
		{"word edge", "Zoom", "Zoomer for Windows is affected; Zoom is fine.", false},
		{"product not named", "Zoom", "A flaw in the client.", false},
	}
	for _, c := range cases {
		if got := notMac(affectedEntry{Product: c.product}, c.desc); got != c.want {
			t.Errorf("%s: notMac=%v, want %v", c.name, got, c.want)
		}
	}
}

// TestAUpperBoundInWordsGivesARange covers rulings R649 and R708: a version
// text "before V" or "prior to V" gives a range, one bound only; for Chrome
// only, "before [Blink] M<N>" gives the bound N; the description is never
// read, and two different bounds give none.
func TestAUpperBoundInWordsGivesARange(t *testing.T) {
	withText := func(text, versions string) string {
		return `{"descriptions":[{"lang":"en","value":"` + text + `"}],"affected":[{"vendor":"Google","product":"Chrome","versions":[` + versions + `]}]}`
	}
	cases := map[string]struct {
		cna  string
		want string // the fixed version, or "" for no range
		typ  string
	}{
		"before":                       {chromeCNA("", `{"version":"Before 3.1.2","status":"affected"}`), "3.1.2", "ECOSYSTEM"},
		"prior to":                     {chromeCNA("", `{"version":"prior to 3.1","status":"affected"}`), "3.1", "ECOSYSTEM"},
		"semver type":                  {chromeCNA("", `{"version":"before 3.1","versionType":"semver","status":"affected"}`), "3.1", "SEMVER"},
		"same bound twice":             {chromeCNA("", `{"version":"before 3.1","status":"affected"},{"version":"prior to 3.1","status":"affected"}`), "3.1", "ECOSYSTEM"},
		"two different bounds":         {chromeCNA("", `{"version":"before 3.1.5","status":"affected"},{"version":"before 4.0.2","status":"affected"}`), "", ""},
		"chrome milestone":             {chromeCNA("", `{"version":"before Blink M12","status":"affected"}`), "12", "ECOSYSTEM"},
		"chrome milestone plain":       {chromeCNA("", `{"version":"Prior to M9","status":"affected"}`), "9", "ECOSYSTEM"},
		"milestone of another product": {`{"affected":[{"vendor":"fnando","product":"svg_optimizer","versions":[{"version":"before M12","status":"affected"}]}]}`, "", ""},
		"milestone with a dot":         {chromeCNA("", `{"version":"before M12.1","status":"affected"}`), "", ""},
		"milestone and version":        {chromeCNA("", `{"version":"before M12","status":"affected"},{"version":"before 13.0.1","status":"affected"}`), "", ""},
		"wildcard":                     {chromeCNA("", `{"version":"before 3.x","status":"affected"}`), "", ""},
		"bound only in the text":       {withText("Flaw in Chrome before 3.1.2.", `{"version":"n/a","status":"affected"}`), "", ""},
		"all versions prior to":        {chromeCNA("", `{"version":"All versions prior to Chrome 54","status":"affected"}`), "54", "ECOSYSTEM"},
		// A number among the words is not the bound: "Update 1" is not
		// version 1, and "and 10.0.2" names a second line.
		"all versions, update number": {chromeCNA("", `{"version":"All versions prior to 12.1 Update 1","status":"affected"}`), "", ""},
		"all versions, build number":  {chromeCNA("", `{"version":"All versions prior to version 1.14 Build 20230219","status":"affected"}`), "", ""},
		"all versions, two lines":     {chromeCNA("", `{"version":"All versions before 9.0.55 and 10.0.2","status":"affected"}`), "", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := Convert(cveDoc(c.cna, ""), testMapping(t), nil)
			if err != nil {
				t.Fatal(err)
			}
			rec, aff := oneAffected(t, res, "flare-macapp")
			if c.want == "" {
				if len(aff.Ranges) != 0 || !slices.Contains(rec.ConfidenceHints, "no_version_range") {
					t.Errorf("want no range, got %+v hints %v", aff.Ranges, rec.ConfidenceHints)
				}
				return
			}
			want := []feed.Range{{Type: c.typ, Events: []feed.Event{{Introduced: "0"}, {Fixed: c.want}}}}
			if !reflect.DeepEqual(aff.Ranges, want) || slices.Contains(rec.ConfidenceHints, "no_version_range") || slices.Contains(rec.ConfidenceHints, "partial_version_range") {
				t.Errorf("ranges %+v hints %v", aff.Ranges, rec.ConfidenceHints)
			}
		})
	}
}

// TestTheMakerDateBoundIsOnlyForARecordThatNamesNoVersion covers goal 2 of the
// design of 2026-12-07: a date bound replaces only a record of the maker that
// names no version. A record that names versions the converter cannot read
// (an open range, a wildcard, two bounds, a git range, changes, an
// unaffected version) says more than "no version", and a date bound would
// hide the versions it names as affected.
func TestTheMakerDateBoundIsOnlyForARecordThatNamesNoVersion(t *testing.T) {
	dates := ReleaseDates{"vscode": {
		{Version: "1.39.2", Date: time.Date(2019, time.October, 24, 12, 0, 0, 0, time.UTC)},
		{Version: "1.45.0", Date: time.Date(2020, time.June, 5, 12, 0, 0, 0, time.UTC)},
		{Version: "1.50.1", Date: time.Date(2020, time.October, 15, 6, 0, 0, 0, time.UTC)},
	}}
	doc := func(versions string) []byte {
		return []byte(`{"cveMetadata":{"cveId":"CVE-2099-0002","state":"PUBLISHED","assignerShortName":"microsoft","datePublished":"2019-03-06T00:00:00.000Z"},` +
			`"containers":{"cna":{"affected":[{"vendor":"Microsoft","product":"Visual Studio Code","versions":[` + versions + `]}]}}}`)
	}
	cases := map[string]struct {
		versions string
		bound    bool
	}{
		"unspecified":                       {`{"version":"unspecified","status":"affected"}`, true},
		"a dash":                            {`{"version":"-","status":"affected"}`, true},
		"an open range":                     {`{"version":">= 1.40.0","status":"affected"}`, false},
		"a wildcard":                        {`{"version":"1.x","status":"affected"}`, false},
		"a bound that is not a version":     {`{"version":"1.40.0","lessThan":"1.47.x","status":"affected"}`, false},
		"a git range":                       {`{"version":"unspecified","lessThan":"1.47.0","versionType":"git","status":"affected"}`, false},
		"two different bounds":              {`{"version":"before 1.47.0","status":"affected"},{"version":"before 1.46.0","status":"affected"}`, false},
		"changes":                           {`{"version":"1.40.0","changes":[{"at":"1.46.0","status":"unaffected"}],"status":"affected"}`, false},
		"a real range beside a placeholder": {`{"version":"1.0.0","lessThan":"1.40.0","status":"affected"},{"version":"unspecified","status":"affected"}`, false},
		"an unaffected version":             {`{"version":"unspecified","status":"affected"},{"version":"1.47.0","status":"unaffected"}`, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := Convert(doc(c.versions), testMapping(t), dates)
			if err != nil {
				t.Fatal(err)
			}
			rec, aff := oneAffected(t, res, "flare-macapp")
			got := slices.Contains(rec.ConfidenceHints, hintFixedFromDate)
			if got != c.bound {
				t.Fatalf("date bound %v, want %v: ranges %+v hints %v", got, c.bound, aff.Ranges, rec.ConfidenceHints)
			}
			if c.bound {
				want := []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "0"}, {Fixed: "1.45.0"}}}}
				if !reflect.DeepEqual(aff.Ranges, want) {
					t.Errorf("ranges %+v, want %+v", aff.Ranges, want)
				}
			}
		})
	}
}

// TestCISARangesFillAProductOnlyWhenTheCNAGivesNoVersion covers fillFromCISA:
// the CISA ADP ranges fill a product that the CNA matched with no version,
// the CNA wins when it gives a range or any data the converter reads, a lone
// CISA version is not used, another ADP provider is not read, a CISA entry of
// another platform or of another product is not used, the CISA range comes
// before the maker's date rule, and an ADP entry never adds a product. It
// uses the repository mapping, because the test mapping matches the MITRE
// "n/a" pair.
func TestCISARangesFillAProductOnlyWhenTheCNAGivesNoVersion(t *testing.T) {
	m, err := mapping.Parse(mappingdata.Products, "embedded products.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r := func(introduced, fixed string) feed.Range {
		return feed.Range{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: introduced}, {Fixed: fixed}}}
	}
	cisaITerm := `{"vendor":"iterm2","product":"iterm2","cpes":["cpe:2.3:a:iterm2:iterm2:*:*:*:*:*:*:*:*"],
	 "versions":[{"version":"0","lessThan":"3.5","status":"affected","versionType":"custom"}]}`
	chromeNoVersion := chromeCNA("", `{"version":"n/a","status":"affected"}`)
	chromeRange := `{"vendor":"google","product":"chrome","versions":[{"version":"0","lessThan":"120","status":"affected"}]}`
	// A maker's record with no version and a release a year later: the
	// date rule would give 0 to 1.45.0, and the CISA range comes first.
	vscodeDates := ReleaseDates{"vscode": {
		{Version: "1.39.2", Date: time.Date(2019, time.October, 24, 12, 0, 0, 0, time.UTC)},
		{Version: "1.45.0", Date: time.Date(2020, time.June, 5, 12, 0, 0, 0, time.UTC)},
	}}
	vscodeDoc := []byte(`{"cveMetadata":{"cveId":"CVE-2099-0004","state":"PUBLISHED","assignerShortName":"microsoft","datePublished":"2019-03-06T00:00:00.000Z"},` +
		`"containers":{"cna":{"affected":[{"vendor":"Microsoft","product":"Visual Studio Code","versions":[{"version":"unspecified","status":"affected"}]}]},` +
		`"adp":[{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[{"vendor":"Microsoft","product":"Visual Studio Code","versions":[{"version":"0","lessThan":"1.32.0","status":"affected"}]}]}]}}`)
	chromeWindows := `{"vendor":"google","product":"chrome","platforms":["Windows"],"versions":[{"version":"0","lessThan":"120","status":"affected"}]}`
	chromeWindowsCPE := `{"vendor":"google","product":"chrome","cpes":["cpe:2.3:a:google:chrome:*:*:*:*:*:windows:*:*"],"versions":[{"version":"0","lessThan":"120","status":"affected"}]}`
	vscodeNoVersion := `{"affected":[{"vendor":"Microsoft","product":"Visual Studio Code","versions":[{"version":"unspecified","status":"affected"}]}]}`
	chromeLone := `{"vendor":"google","product":"chrome","versions":[{"version":"119.0.1","status":"affected"}]}`
	// Two different "before" bounds of the CNA give no range on purpose
	// (ruling R649); CISA's two ranges must not take their place.
	vscodeTwoBefore := []byte(`{"cveMetadata":{"cveId":"CVE-2099-0005","state":"PUBLISHED","assignerShortName":"mitre","datePublished":"2023-03-06T00:00:00.000Z"},` +
		`"containers":{"cna":{"affected":[{"vendor":"Microsoft","product":"Visual Studio Code","versions":[{"version":"before 1.80.1","status":"affected"},{"version":"before 1.79.5","status":"affected"}]}]},` +
		`"adp":[{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[{"vendor":"Microsoft","product":"Visual Studio Code","versions":[{"version":"0","lessThan":"1.80.1","status":"affected"},{"version":"0","lessThan":"1.79.5","status":"affected"}]}]}]}}`)
	// The CNA says that 120 and later are safe, in a form the converter does
	// not read; CISA's narrower range must not hide 110 to 119.
	chromeUnaffected := `{"affected":[{"vendor":"google","product":"chrome","defaultStatus":"affected","versions":[{"version":"120","lessThan":"*","status":"unaffected"}]}]}`
	cases := map[string]struct {
		doc      []byte
		dates    ReleaseDates
		package_ string
		want     []feed.Range // nil: the product has no range
		hint     string       // a hint the record must have, or ""
	}{
		"MITRE n/a, CISA gives a range with a start": {fixture(t, "CVE-2024-38396.json"), nil, "iterm2", []feed.Range{r("3.5.0", "3.5.2")}, ""},
		"MITRE n/a, CISA gives a range from 0":       {fixture(t, "CVE-2023-46321.json"), nil, "iterm2", []feed.Range{r("0", "3.5")}, ""},
		// The Rooms and VDI entries of CISA map to no product, and the two
		// mapped CPE names give one range.
		"Zoom see references, CISA gives a range": {fixture(t, "CVE-2024-39818.json"), nil, "zoom", []feed.Range{r("0", "6.0.0")}, ""},
		// The CNA gives Firefox 124.0.1 and CISA 124.
		"the CNA range wins": {fixture(t, "CVE-2024-29944.json"), nil, "firefox", []feed.Range{r("0", "124.0.1")}, ""},
		// CISA lists the fixed 3.5.2 as the only affected version.
		"a lone CISA version is not used": {fixture(t, "CVE-2024-38395.json"), nil, "iterm2", nil, hintNoVersionRange},
		"another ADP provider gives no version": {
			cveDoc(chromeNoVersion, `{"providerMetadata":{"shortName":"CVE"},"affected":[`+chromeRange+`]}`), nil, "chrome", nil, hintNoVersionRange,
		},
		"CISA gives a range to a product of the CNA": {
			cveDoc(chromeNoVersion, `{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[`+chromeRange+`]}`), nil, "chrome", []feed.Range{r("0", "120")}, "",
		},
		"CISA comes before the maker's date rule": {vscodeDoc, vscodeDates, "vscode", []feed.Range{r("0", "1.32.0")}, ""},
		"a CISA entry of another platform gives no version": {
			cveDoc(chromeNoVersion, `{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[`+chromeWindows+`]}`), nil, "chrome", nil, hintNoVersionRange,
		},
		"a CISA entry of another platform by its CPE gives no version": {
			cveDoc(chromeNoVersion, `{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[`+chromeWindowsCPE+`]}`), nil, "chrome", nil, hintNoVersionRange,
		},
		// iTerm2 maps to a product, but the CNA named only VS Code.
		"a CISA entry of another product neither fills nor adds a product": {
			cveDoc(vscodeNoVersion, `{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[`+cisaITerm+`]}`), nil, "vscode", nil, hintNoVersionRange,
		},
		"two before bounds of the CNA keep their doubt": {vscodeTwoBefore, nil, "vscode", nil, hintNoVersionRange},
		"an unaffected version of the CNA keeps its doubt": {
			cveDoc(chromeUnaffected, `{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[{"vendor":"google","product":"chrome","versions":[{"version":"0","lessThan":"110","status":"affected"}]}]}`), nil, "chrome", nil, hintNoVersionRange,
		},
		"a lone CISA version beside a CISA range leaves a part missing": {
			cveDoc(chromeNoVersion, `{"providerMetadata":{"shortName":"CISA-ADP"},"affected":[`+chromeRange+`,`+chromeLone+`]}`), nil, "chrome", []feed.Range{r("0", "120")}, hintPartialRange,
		},
	}
	// absent names, per case, a package that the record must not have.
	absent := map[string]string{"a CISA entry of another product neither fills nor adds a product": "iterm2"}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := Convert(c.doc, m, c.dates)
			if err != nil {
				t.Fatal(err)
			}
			rec := res.Records["flare-macapp"]
			if p := absent[name]; p != "" && slices.ContainsFunc(rec.Affected, func(a feed.Affected) bool { return a.Package == p }) {
				t.Fatalf("want no %s, got %+v", p, rec.Affected)
			}
			i := slices.IndexFunc(rec.Affected, func(a feed.Affected) bool { return a.Package == c.package_ })
			if i < 0 {
				t.Fatalf("no %s in %+v", c.package_, res.Records)
			}
			aff := rec.Affected[i]
			if !reflect.DeepEqual(aff.Ranges, c.want) || len(aff.Versions) != 0 {
				t.Errorf("affected %+v, want ranges %+v", aff, c.want)
			}
			if c.hint != "" && !slices.Contains(rec.ConfidenceHints, c.hint) {
				t.Errorf("hints %v, want %s", rec.ConfidenceHints, c.hint)
			}
			if c.want != nil && c.hint == "" && (slices.Contains(rec.ConfidenceHints, hintNoVersionRange) || slices.Contains(rec.ConfidenceHints, hintPartialRange) || slices.Contains(rec.ConfidenceHints, hintFixedFromDate)) {
				t.Errorf("hints %v: a published range needs no doubt", rec.ConfidenceHints)
			}
		})
	}
}
