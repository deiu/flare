package cvelist

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/mapping"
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
	res, err := Convert(fixture(t, name), testMapping(t))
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
	res, err := Convert(fixture(t, "CVE-2023-46035.json"), m)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 0 || res.Severity.CVE != "CVE-2023-46035" || res.Severity.CNA.Level != feed.SeverityMedium {
		t.Fatalf("%+v", res)
	}
}

func TestMalformedJSON(t *testing.T) {
	if _, err := Convert([]byte("{not json"), testMapping(t)); err == nil {
		t.Fatal("want error")
	}
}

func cveDoc(cna string, adp string) []byte {
	return []byte(`{"cveMetadata":{"cveId":"CVE-2099-0001","state":"PUBLISHED"},"containers":{"cna":` + cna + `,"adp":[` + adp + `]}}`)
}

func TestInvalidVectorWarnsAndFallsThrough(t *testing.T) {
	cna := `{"descriptions":[{"lang":"fr","value":"bonjour"},{"lang":"en-US","value":"hello"}],
	 "metrics":[{"cvssV3_1":{"vectorString":"garbage"},"cvssV3_0":{"vectorString":"CVSS:3.0/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}}],
	 "affected":[{"vendor":"Google","product":"Chrome","versions":[{"version":"1.0","status":"affected"}]}]}`
	res, err := Convert(cveDoc(cna, ""), testMapping(t))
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
	  {"version":">= 1.0, < 1.5","status":"affected"}]}]}`
	res, err := Convert(cveDoc(cna, ""), testMapping(t))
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
	res, err := Convert(cveDoc(cna, ""), testMapping(t))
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

func TestSummaryTruncatedTo200Runes(t *testing.T) {
	cna := `{"descriptions":[{"lang":"en","value":"` + strings.Repeat("é", 300) + `"}],
	 "affected":[{"vendor":"Google","product":"Chrome","versions":[{"version":"1","status":"affected"}]}]}`
	res, err := Convert(cveDoc(cna, ""), testMapping(t))
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(res.Records["flare-macapp"].Summary)); n != 200 {
		t.Errorf("summary runes %d", n)
	}
}
