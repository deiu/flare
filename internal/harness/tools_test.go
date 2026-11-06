package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "tools", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func withID(t *testing.T, fs []ToolFinding, id string) ToolFinding {
	t.Helper()
	for _, f := range fs {
		for _, x := range f.IDs {
			if x == id {
				return f
			}
		}
	}
	t.Fatalf("no finding with ID %s in %+v", id, fs)
	return ToolFinding{}
}

func hasID(f ToolFinding, id string) bool {
	for _, x := range f.IDs {
		if x == id {
			return true
		}
	}
	return false
}

func TestNPMAuditReportGetsItsInstalledVersionFromTheLockFile(t *testing.T) {
	got, err := parseNPMAudit(fixture(t, "npm-audit.json"), fixture(t, "npm-audit-project/package-lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("want one finding per advisory (4), got %d: %+v", len(got), got)
	}
	f := withID(t, got, "GHSA-35jh-r3h4-6jhm")
	if f.Ecosystem != "npm" || f.Package != "lodash" || f.Version != "4.17.20" {
		t.Errorf("component wrong: %+v", f)
	}
	if f.Severity != "high" || f.Fixed != "4.17.21" {
		t.Errorf("severity or fixed version wrong: %+v", f)
	}
	if withID(t, got, "GHSA-29mw-wpgm-hmr9").Severity != "medium" {
		t.Error("npm moderate must read as medium")
	}
}

func TestNPMAuditNestedNodeUsesTheVersionOfThatNode(t *testing.T) {
	report := `{"vulnerabilities":{"lodash":{"name":"lodash","via":[
	  {"name":"lodash","url":"https://github.com/advisories/GHSA-aaaa-bbbb-cccc","severity":"low","range":"<=4.17.0"},
	  "other-package"],
	  "nodes":["node_modules/a/node_modules/lodash"]}}}`
	lock := `{"packages":{"node_modules/lodash":{"version":"4.17.21"},"node_modules/a/node_modules/lodash":{"version":"4.0.0"}}}`
	got, err := parseNPMAudit([]byte(report), []byte(lock))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Version != "4.0.0" {
		t.Fatalf("want one finding for the nested node at 4.0.0, got %+v", got)
	}
	if got[0].Fixed != "" {
		t.Errorf("a <= range names no fixed version, got %q", got[0].Fixed)
	}
}

// npm audit gives one entry per package name, with every advisory of that
// name in "via" and every vulnerable node in "nodes". Live layer 2 (NodeGoat)
// showed lodash 4.17.21 paired with GHSA-35jh-r3h4-6jhm, which 4.17.21 fixes,
// because another node of lodash was in its range.
func TestNPMAuditAdvisoryGoesOnlyToNodesInsideItsRange(t *testing.T) {
	report := `{"vulnerabilities":{"lodash":{"name":"lodash","via":[
	  {"name":"lodash","url":"https://github.com/advisories/GHSA-35jh-r3h4-6jhm","severity":"high","range":"<4.17.21"},
	  {"name":"lodash","url":"https://github.com/advisories/GHSA-old0-old0-old0","severity":"low","range":">=3.0.0 <3.5.0 || <2.0.0"},
	  {"name":"lodash","url":"https://github.com/advisories/GHSA-weir-dran-ge00","severity":"low","range":"between two moons"}],
	  "nodes":["node_modules/lodash","node_modules/a/node_modules/lodash"]}}}`
	lock := `{"packages":{"node_modules/lodash":{"version":"4.17.21"},"node_modules/a/node_modules/lodash":{"version":"4.17.20"}}}`
	got, err := parseNPMAudit([]byte(report), []byte(lock))
	if err != nil {
		t.Fatal(err)
	}
	var pairs []string
	for _, f := range got {
		pairs = append(pairs, f.Version+" "+f.IDs[0])
	}
	slices.Sort(pairs)
	// A range the parser cannot read keeps every node: a lost pair would
	// hide a finding that Flare missed.
	want := []string{
		"4.17.20 GHSA-35jh-r3h4-6jhm",
		"4.17.20 GHSA-weir-dran-ge00",
		"4.17.21 GHSA-weir-dran-ge00",
	}
	if !slices.Equal(pairs, want) {
		t.Errorf("pairs = %v, want %v", pairs, want)
	}
}

func TestNPMAuditRangeWithOrNamesNoFix(t *testing.T) {
	report := `{"vulnerabilities":{"x":{"name":"x","via":[
	  {"name":"x","url":"https://github.com/advisories/GHSA-aaaa-bbbb-cccc","severity":"low","range":"<1.2.3 || >=2.0.0 <2.1.0"}],
	  "nodes":["node_modules/x"]}}}`
	got, err := parseNPMAudit([]byte(report), []byte(`{"packages":{"node_modules/x":{"version":"2.0.5"}}}`))
	if err != nil || len(got) != 1 || got[0].Fixed != "" {
		t.Fatalf("a || range must leave Fixed empty: %+v %v", got, err)
	}
}

func TestNPMAuditNodeMissingFromLockIsSkippedWithAnError(t *testing.T) {
	report := `{"vulnerabilities":{"x":{"name":"x","via":[
	  {"name":"x","url":"https://github.com/advisories/GHSA-aaaa-bbbb-cccc","severity":"low","range":"<1.0.0"}],
	  "nodes":["node_modules/x","node_modules/gone/node_modules/x"]}}}`
	got, err := parseNPMAudit([]byte(report), []byte(`{"packages":{"node_modules/x":{"version":"0.5.0"}}}`))
	if !errors.Is(err, ErrUnresolvedVersion) {
		t.Fatalf("want ErrUnresolvedVersion, got %v", err)
	}
	if len(got) != 1 || got[0].Version != "0.5.0" {
		t.Fatalf("the resolvable node must stay, the other must go: %+v", got)
	}
}

func TestNPMAuditErrorReportIsAnError(t *testing.T) {
	_, err := parseNPMAudit([]byte(`{"error":{"code":"ENOLOCK","summary":"no lock"}}`), []byte(`{}`))
	if err == nil {
		t.Fatal("an npm error report must not read as an empty result")
	}
}

func TestOSVScannerSourceJoinsIDsOfOneGroup(t *testing.T) {
	got, err := parseOSVScanner(fixture(t, "osv-scanner-source.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("want 4 groups, got %d", len(got))
	}
	f := withID(t, got, "CVE-2021-23337")
	if !hasID(f, "GHSA-35jh-r3h4-6jhm") {
		t.Errorf("the group must carry both names: %v", f.IDs)
	}
	if f.Ecosystem != "npm" || f.Package != "lodash" || f.Version != "4.17.20" || f.Severity != "high" {
		t.Errorf("finding wrong: %+v", f)
	}
	if filepath.Base(f.Location) != "package-lock.json" {
		t.Errorf("location should be the lock file, got %q", f.Location)
	}
}

func TestOSVScannerGoModuleUsesFeedEcosystem(t *testing.T) {
	got, err := parseOSVScanner(fixture(t, "osv-scanner-go.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := withID(t, got, "CVE-2021-38561")
	if f.Ecosystem != "Go" || f.Package != "golang.org/x/text" || f.Version != "0.3.5" {
		t.Errorf("finding wrong: %+v", f)
	}
	if !hasID(f, "GO-2021-0113") || !hasID(f, "GHSA-ppp9-7jff-5vj2") {
		t.Errorf("IDs wrong: %v", f.IDs)
	}
}

func TestGovulncheckStreamGivesOneFindingPerModuleAndVulnerability(t *testing.T) {
	got, err := parseGovulncheck(fixture(t, "govulncheck.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("module, package and call level findings must collapse to 4, got %d: %+v", len(got), got)
	}
	f := withID(t, got, "GO-2021-0113")
	if f.Ecosystem != "Go" || f.Package != "golang.org/x/text" || f.Version != "v0.3.5" || f.Fixed != "v0.3.7" {
		t.Errorf("finding wrong: %+v", f)
	}
	if !hasID(f, "CVE-2021-38561") {
		t.Errorf("the OSV message aliases must be added: %v", f.IDs)
	}
}

func TestBrewVulnsUsesTheFirstReleasedFix(t *testing.T) {
	got, err := parseBrewVulns(fixture(t, "brew-vulns.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("want 4 findings for gh, got %d", len(got))
	}
	f := withID(t, got, "CVE-2026-64652")
	if f.Ecosystem != "Homebrew" || f.Package != "gh" || f.Version != "2.96.0" {
		t.Errorf("finding wrong: %+v", f)
	}
	if f.Severity != "low" || f.Fixed != "2.97.0" {
		t.Errorf("severity or fix wrong (a commit hash is not a fix): %+v", f)
	}
	if !hasID(f, "GHSA-cg6r-mpgc-h9mm") {
		t.Errorf("aliases missing: %v", f.IDs)
	}
	u := withID(t, got, "CVE-2026-64653")
	if u.Severity != "" || u.Fixed != "" {
		t.Errorf("UNKNOWN severity and hash-only fixes must read as empty: %+v", u)
	}
}

func TestDockerScoutSarifMapsPurlsToFeedEcosystems(t *testing.T) {
	got, err := parseDockerScout(fixture(t, "docker-scout.sarif"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("the Maven package is outside Flare's ecosystems, so want 3 findings, got %d: %+v", len(got), got)
	}
	deb := withID(t, got, "CVE-2023-5363")
	if deb.Ecosystem != "Debian:12" || deb.Package != "openssl" || deb.Version != "3.0.11-1~deb12u1" {
		t.Errorf("Debian finding wrong: %+v", deb)
	}
	if deb.Severity != "high" || deb.Fixed != "3.0.11-1~deb12u2" {
		t.Errorf("Debian severity or fix wrong: %+v", deb)
	}
	apk := withID(t, got, "CVE-2024-2511")
	if apk.Ecosystem != "Alpine:v3.20" || apk.Package != "musl" || apk.Fixed != "" || apk.Severity != "low" {
		t.Errorf("Alpine finding wrong (the rule purl is used when the location is not a purl): %+v", apk)
	}
	npm := withID(t, got, "GHSA-35jh-r3h4-6jhm")
	if npm.Ecosystem != "npm" || npm.Package != "lodash" || npm.Version != "4.17.20" {
		t.Errorf("npm finding wrong: %+v", npm)
	}
}

func TestParsePurlKeepsScopedAndGoPaths(t *testing.T) {
	cases := []struct {
		name, purl, eco, pkg, ver string
		ok                        bool
	}{
		{"scoped npm", "pkg:npm/%40babel/core@7.0.0", "npm", "@babel/core", "7.0.0", true},
		{"go module", "pkg:golang/golang.org/x/text@v0.3.5", "Go", "golang.org/x/text", "v0.3.5", true},
		{"pypi", "pkg:pypi/Django@4.2", "PyPI", "Django", "4.2", true},
		{"ubuntu is not covered", "pkg:deb/ubuntu/curl@8.0?os_version=22.04", "", "", "", false},
		{"not a purl", "image", "", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eco, pkg, ver, ok := parsePurl(c.purl)
			if eco != c.eco || pkg != c.pkg || ver != c.ver || ok != c.ok {
				t.Errorf("got %q %q %q %v", eco, pkg, ver, ok)
			}
		})
	}
}

func TestRunToolKeepsOutputOfAScannerThatExitsNonZero(t *testing.T) {
	out, err := runTool(context.Background(), "", "sh", "-c", "echo found; exit 1")
	if err != nil || string(out) != "found\n" {
		t.Fatalf("exit 1 with output is a finding, not a failure: %q %v", out, err)
	}
	if _, err := runTool(context.Background(), "", "sh", "-c", "echo broken >&2; exit 2"); err == nil {
		t.Fatal("a non-zero exit without output must be an error")
	}
}

func TestFoldersWithSkipsDependencyFoldersAndLinks(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"a", "node_modules/x", "b/vendor"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, d, "go.mod"), []byte("module m\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "a"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	got, err := foldersWith(root, "go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != filepath.Join(root, "a") {
		t.Fatalf("want only a, got %v", got)
	}
}

func TestOSVScannerRepoFindingsInSkippedFoldersAreDropped(t *testing.T) {
	root := "/r/repo"
	fs := []ToolFinding{
		{Package: "kept-root", Location: "/r/repo/package-lock.json"},
		{Package: "kept-tests", Location: "/r/repo/tests/e2e/package-lock.json"},
		{Package: "dropped-testdata", Location: "/r/repo/internal/x/testdata/npm/package-lock.json"},
		{Package: "dropped-vendor", Location: "/r/repo/vendor/a/go.mod"},
		// A skip folder name above the root is not part of the repo walk.
		{Package: "kept-above", Location: "/r/testdata/repo2/package-lock.json"},
	}
	var got []string
	for _, f := range dropSkipped(root, fs) {
		got = append(got, f.Package)
	}
	want := []string{"kept-root", "kept-tests", "kept-above"}
	if !slices.Equal(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}
