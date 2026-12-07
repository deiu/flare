package mapping

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	mappingdata "github.com/deiu/flare/mapping"
)

const chromeYAML = `products:
  - id: chrome
    kind: macapp
    name: Google Chrome
    bundle_ids: [com.google.Chrome]
    casks: [google-chrome]
    cve_products:
      - {vendor: Google, product: Chrome}
    cpes: ["cpe:2.3:a:google:chrome:"]
    version_scheme: dotted
    exposed: internet_content
    self_updates: true
`

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "products.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func loadString(t *testing.T, content string) (*Mapping, error) {
	t.Helper()
	return Load(writeFile(t, content))
}

func TestMatchVendorProduct(t *testing.T) {
	m, err := loadString(t, chromeYAML)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := m.Match("google", "CHROME ", nil)
	if !ok || p.ID != "chrome" {
		t.Fatalf("got %v %v", p, ok)
	}
	if _, ok := m.Match("google", "chrome os", nil); ok {
		t.Fatal("unexpected match")
	}
}

func TestMatchCPE(t *testing.T) {
	m, err := loadString(t, chromeYAML)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := m.Match("x", "y", []string{"cpe:2.3:a:google:chrome:142.0:*:*:*:*:*:*:*"})
	if !ok || p.ID != "chrome" {
		t.Fatalf("got %v %v", p, ok)
	}
	p, ok = m.Match("x", "y", []string{"CPE:2.3:A:Google:Chrome:142.0:*:*:*:*:*:*:*"})
	if !ok || p.ID != "chrome" {
		t.Fatalf("case-insensitive CPE: got %v %v", p, ok)
	}
	if _, ok := m.Match("x", "y", []string{"cpe:2.3:o:google:chrome_os:1:*:*:*:*:*:*:*"}); ok {
		t.Fatal("chrome_os must not match")
	}
}

func TestMatchFirstInFileOrder(t *testing.T) {
	y := `products:
  - id: a
    kind: macapp
    name: A
    cve_products: [{vendor: V, product: P}]
    version_scheme: dotted
  - id: b
    kind: macapp
    name: B
    cve_products: [{vendor: V, product: P}]
    version_scheme: dotted
`
	m, err := loadString(t, y)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := m.Match("v", "p", nil); p.ID != "a" {
		t.Fatalf("got %s", p.ID)
	}
}

func TestLoadRejectsDuplicateID(t *testing.T) {
	_, err := loadString(t, chromeYAML+strings.TrimPrefix(chromeYAML, "products:\n"))
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("got %v", err)
	}
}

func TestLoadRejectsUnknownKind(t *testing.T) {
	_, err := loadString(t, strings.Replace(chromeYAML, "kind: macapp", "kind: toaster", 1))
	if err == nil || !strings.Contains(err.Error(), "kind") {
		t.Fatalf("got %v", err)
	}
}

func TestLoadValidation(t *testing.T) {
	tests := map[string]struct{ old, new, want string }{
		"no match keys":    {"    cve_products:\n      - {vendor: Google, product: Chrome}\n    cpes: [\"cpe:2.3:a:google:chrome:\"]\n", "", "cve_products"},
		"bad scheme":       {"dotted", "roman", "version_scheme"},
		"bad exposed":      {"internet_content", "lan", "exposed"},
		"cpe prefix":       {"cpe:2.3:a:google:chrome:", "cpe:2.3:a:google:chrome", "cpe"},
		"cpe start":        {"cpe:2.3:a:google:chrome:", "google:chrome:", "cpe"},
		"unknown key":      {"casks:", "cask:", "cask"},
		"empty id":         {"id: chrome", "id: \"\"", "empty id"},
		"cpe too broad":    {"cpe:2.3:a:google:chrome:", "cpe:2.3:", "cpe"},
		"cpe no product":   {"cpe:2.3:a:google:chrome:", "cpe:2.3:a:google:", "cpe"},
		"cpe bad part":     {"cpe:2.3:a:google:chrome:", "cpe:2.3:x:google:chrome:", "cpe"},
		"cpe empty vendor": {"cpe:2.3:a:google:chrome:", "cpe:2.3:a::chrome:", "cpe"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := loadString(t, strings.Replace(chromeYAML, tc.old, tc.new, 1))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("want error")
	}
}

func TestHashAndProducts(t *testing.T) {
	m, err := loadString(t, chromeYAML)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Hash()) != 64 {
		t.Fatalf("hash %q", m.Hash())
	}
	ps := m.Products()
	if len(ps) != 1 || ps[0].CVEProducts[0] != (feed.VendorProduct{Vendor: "Google", Product: "Chrome"}) || !ps[0].SelfUpdates {
		t.Fatalf("products %+v", ps)
	}
}

func TestEcosystem(t *testing.T) {
	want := map[string]string{
		"macapp":            feed.EcoMacApp,
		"browser_extension": feed.EcoBrowserExt,
		"runtime":           feed.EcoRuntime,
		"formula":           feed.EcoMacApp,
		"other":             "",
	}
	for k, v := range want {
		if got := Ecosystem(k); got != v {
			t.Errorf("Ecosystem(%q)=%q want %q", k, got, v)
		}
	}
}

func TestRepoMappingLoads(t *testing.T) {
	m, err := Load("../../mapping/products.yaml")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, p := range m.Products() {
		have[p.ID] = true
	}
	for _, id := range []string{"vscode", "cursor", "docker-desktop", "chrome", "firefox", "iterm2", "zoom", "intellij-idea", "python"} {
		if !have[id] {
			t.Errorf("missing %s", id)
		}
	}
	for _, id := range []string{"postman", "slack"} { // no macOS app CVE records exist for these
		if have[id] {
			t.Errorf("%s should not be mapped", id)
		}
	}
}

func TestLoadRejectsEmptyFile(t *testing.T) {
	for _, c := range []string{"", "products: []\n", "# nothing\n"} {
		if _, err := loadString(t, c); err == nil {
			t.Fatalf("want error for %q", c)
		}
	}
}

func TestMatchOrderingCPEVersusVendorProduct(t *testing.T) {
	cpeFirst := `products:
  - id: a
    kind: macapp
    name: A
    cpes: ["cpe:2.3:a:acme:widget:"]
    version_scheme: dotted
  - id: b
    kind: macapp
    name: B
    cve_products: [{vendor: V, product: P}]
    version_scheme: dotted
`
	vpFirst := `products:
  - id: b
    kind: macapp
    name: B
    cve_products: [{vendor: V, product: P}]
    version_scheme: dotted
  - id: a
    kind: macapp
    name: A
    cpes: ["cpe:2.3:a:acme:widget:"]
    version_scheme: dotted
`
	cpes := []string{"cpe:2.3:a:acme:widget:1.0:*:*:*:*:*:*:*"}
	tests := []struct{ name, yaml, want string }{
		{"cpe product first", cpeFirst, "a"},
		{"vendor product first", vpFirst, "b"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, err := loadString(t, tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			p, ok := m.Match("v", "p", cpes)
			if !ok || p.ID != tc.want {
				t.Fatalf("got %q %v, want %q", p.ID, ok, tc.want)
			}
		})
	}
}

func TestRepoMappingMatches(t *testing.T) {
	m, err := Load("../../mapping/products.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := m.Match("x", "y", []string{"cpe:2.3:a:google:chrome:142.0:*:*:*:*:*:*:*"}); !ok || p.ID != "chrome" {
		t.Fatalf("cpe: got %q %v", p.ID, ok)
	}
	if p, ok := m.Match("Microsoft", "Visual Studio Code", nil); !ok || p.ID != "vscode" {
		t.Fatalf("vendor/product: got %q %v", p.ID, ok)
	}
	for _, c := range []struct{ vendor, product, id string }{
		{"iTerm2", "iTerm2", "iterm2"},
		{"Docker Inc.", "Docker Desktop", "docker-desktop"},
		{"getcursor", "cursor", "cursor"},
		{"Python Software Foundation", "CPython", "python"},
		{"Zoom Video Communications Inc", "Zoom Client for Meetings for MacOS", "zoom"},
	} {
		if p, ok := m.Match(c.vendor, c.product, nil); !ok || p.ID != c.id {
			t.Errorf("%s/%s: got %q %v, want %s", c.vendor, c.product, p.ID, ok, c.id)
		}
	}
	if _, ok := m.Match("Google", "ChromeOS", []string{"cpe:2.3:o:google:chrome_os:1:*:*:*:*:*:*:*"}); ok {
		t.Error("ChromeOS must not match chrome")
	}
}

func TestParseEmbeddedMapping(t *testing.T) {
	m, err := Parse(mappingdata.Products, "embedded products.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fromFile, err := Load("../../mapping/products.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if m.Hash() != fromFile.Hash() || len(m.Products()) != len(fromFile.Products()) {
		t.Fatalf("embedded mapping hash %s with %d products; file hash %s with %d products",
			m.Hash(), len(m.Products()), fromFile.Hash(), len(fromFile.Products()))
	}
}

func TestParseNamesSourceInErrors(t *testing.T) {
	_, err := Parse([]byte("products: []\n"), "inline.yaml")
	if err == nil || !strings.Contains(err.Error(), "inline.yaml") {
		t.Fatalf("err = %v, want one that names inline.yaml", err)
	}
}

// Firefox ESR has the same bundle ID as Firefox. Both entries must be
// exact: false until the engine chooses by update channel.
func TestRepoMappingFirefoxESR(t *testing.T) {
	m, err := Load("../../mapping/products.yaml")
	if err != nil {
		t.Fatal(err)
	}
	esr, ok := m.Match("Mozilla", "Firefox ESR", nil)
	if !ok || esr.ID != "firefox-esr" || esr.Exact || !slices.Equal(esr.Casks, []string{"firefox@esr"}) {
		t.Fatalf("esr = %+v %v", esr, ok)
	}
	ff, ok := m.Match("Mozilla", "Firefox", nil)
	if !ok || ff.ID != "firefox" || ff.Exact {
		t.Fatalf("firefox = %+v %v", ff, ok)
	}
	if !slices.Equal(ff.BundleIDs, esr.BundleIDs) {
		t.Fatalf("bundle ids %v %v", ff.BundleIDs, esr.BundleIDs)
	}
	if p, ok := m.Match("", "", []string{"cpe:2.3:a:mozilla:firefox_esr:115.0:*:*:*:*:*:*:*"}); !ok || p.ID != "firefox-esr" {
		t.Fatalf("esr cpe = %+v %v", p, ok)
	}
}

func TestSharedBundleID(t *testing.T) {
	entry := func(id string, exact bool) string {
		return "  - id: " + id + "\n    kind: macapp\n    name: " + id + "\n    bundle_ids: [org.example.app]\n" +
			"    cve_products: [{vendor: V, product: " + id + "}]\n    version_scheme: dotted\n    exact: " + strconv.FormatBool(exact) + "\n"
	}
	tests := []struct {
		name    string
		a, b    bool
		wantErr bool
	}{
		{"both not exact", false, false, false},
		{"first exact", true, false, true},
		{"second exact", false, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadString(t, "products:\n"+entry("a", tc.a)+entry("b", tc.b))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), "org.example.app") {
				t.Fatalf("error does not name the bundle ID: %v", err)
			}
		})
	}
}

const engineYAML = `products:
  - id: arc
    kind: macapp
    name: Arc
    bundle_ids: [company.thebrowser.Browser]
    engine: chromium
    version_scheme: dotted
    exposed: internet_content
    self_updates: true
`

func TestMappingAcceptsAnEngineEntryWithoutCVEProducts(t *testing.T) {
	m, err := loadString(t, engineYAML)
	if err != nil {
		t.Fatalf("an entry with an engine needs no cve_products: %v", err)
	}
	if got := m.Products(); len(got) != 1 || got[0].Engine != feed.EngineChromium {
		t.Fatalf("engine not kept in the product: %+v", got)
	}
}

func TestMappingRejectsAnEntryWithNeitherEngineNorMatchKeys(t *testing.T) {
	_, err := loadString(t, strings.Replace(engineYAML, "    engine: chromium\n", "", 1))
	if err == nil {
		t.Fatal("an entry with no engine, no cve_products and no cpes must be refused")
	}
}

func TestMappingRejectsAnUnknownEngine(t *testing.T) {
	_, err := loadString(t, strings.Replace(engineYAML, "chromium", "webkit", 1))
	if err == nil {
		t.Fatal("an unknown engine must be refused")
	}
}

const formulaYAML = `products:
  - id: openssl
    kind: formula
    name: OpenSSL
    formulas: [openssl@3]
    cve_products:
      - {vendor: "OpenSSL", product: "OpenSSL"}
    version_scheme: dotted
`

func TestMappingAcceptsAFormulaEntryAndKeepsItsFormulas(t *testing.T) {
	m, err := loadString(t, formulaYAML)
	if err != nil {
		t.Fatal(err)
	}
	ps := m.Products()
	if len(ps) != 1 || !slices.Equal(ps[0].Formulas, []string{"openssl@3"}) {
		t.Fatalf("products %+v", ps)
	}
	if p, ok := m.Match("openssl", "OpenSSL", nil); !ok || p.ID != "openssl" {
		t.Errorf("a record of the upstream product must reach the formula entry: %q %v", p.ID, ok)
	}
}

func TestMappingRejectsAFormulaEntryWithNoFormula(t *testing.T) {
	_, err := loadString(t, strings.Replace(formulaYAML, "    formulas: [openssl@3]\n", "", 1))
	if err == nil || !strings.Contains(err.Error(), "formulas") {
		t.Fatalf("got %v", err)
	}
}

func TestRepoMappingMapsFormulasToTheirUpstreamProducts(t *testing.T) {
	m, err := Load("../../mapping/products.yaml")
	if err != nil {
		t.Fatal(err)
	}
	byFormula := map[string]feed.Product{}
	for _, p := range m.Products() {
		if p.Kind != kindFormula {
			continue
		}
		for _, f := range p.Formulas {
			byFormula[f] = p
		}
	}
	for formula, want := range map[string]struct{ id, vendor, product string }{
		"openssl@3":  {"openssl", "OpenSSL", "OpenSSL"},
		"ruby":       {"ruby", "Ruby", "Ruby"},
		"boost":      {"boost", "Boost", "Serialization"},
		"harfbuzz":   {"harfbuzz", "harfbuzz", "harfbuzz"},
		"brotli":     {"brotli", "Google", "Brotli"},
		"cairo":      {"cairo", "cairographics", "Cairo"},
		"jpeg-turbo": {"jpeg-turbo", "n/a", "libjpeg-turbo"},
		"uv":         {"uv", "astral-sh", "uv"},
		"sqlite":     {"sqlite", "SQLite", "SQLite"},
	} {
		p, ok := byFormula[formula]
		if !ok || p.ID != want.id {
			t.Errorf("formula %s: got product %q (found %v), want %s", formula, p.ID, ok, want.id)
			continue
		}
		if got, ok := m.Match(want.vendor, want.product, nil); !ok || got.ID != want.id {
			t.Errorf("%s/%s must reach %s, got %q %v", want.vendor, want.product, want.id, got.ID, ok)
		}
	}
}

func TestMappingRejectsFormulasOnAnEntryThatIsNotAFormula(t *testing.T) {
	_, err := loadString(t, strings.Replace(chromeYAML, "    casks:", "    formulas: [chrome]\n    casks:", 1))
	if err == nil || !strings.Contains(err.Error(), "formulas") {
		t.Fatalf("got %v", err)
	}
}

func TestParseReadsTheDateRuleOfAProduct(t *testing.T) {
	entry := func(kind, keys string) string {
		return `products:
  - id: p
    kind: ` + kind + `
    name: P
    cve_products: [{vendor: V, product: P}]
    version_scheme: dotted
` + keys
	}
	cases := []struct {
		name    string
		yaml    string
		wantErr bool
		want    DateRule
		found   bool
	}{
		{name: "github releases and a CNA give the rule",
			yaml:  entry("macapp", "    releases: github:microsoft/vscode\n    cna: microsoft\n"),
			want:  DateRule{GitHubRepo: "microsoft/vscode", CNA: "microsoft"},
			found: true},
		{name: "github releases with no CNA give a rule with no CNA",
			yaml:  entry("macapp", "    releases: github:microsoft/vscode\n"),
			want:  DateRule{GitHubRepo: "microsoft/vscode"},
			found: true},
		{name: "no keys give no rule", yaml: entry("macapp", "")},
		{name: "a source other than github is refused",
			yaml: entry("macapp", "    releases: gitlab:x/y\n"), wantErr: true},
		{name: "a github source with no repo is refused",
			yaml: entry("macapp", "    releases: github:bad\n"), wantErr: true},
		{name: "a CNA with no releases is refused",
			yaml: entry("macapp", "    cna: microsoft\n"), wantErr: true},
		{name: "a CNA in upper case is refused",
			yaml: entry("macapp", "    releases: github:microsoft/vscode\n    cna: Microsoft\n"), wantErr: true},
		{name: "a browser extension may have releases",
			yaml:  entry("browser_extension", "    releases: github:x/y.z\n"),
			want:  DateRule{GitHubRepo: "x/y.z"},
			found: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := Parse([]byte(c.yaml), "test")
			if c.wantErr {
				if err == nil {
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, ok := m.DateRule("p")
			if ok != c.found || got != c.want {
				t.Fatalf("DateRule = %+v, %v; want %+v, %v", got, ok, c.want, c.found)
			}
			if _, ok := m.DateRules()["p"]; ok != c.found {
				t.Fatalf("DateRules has p = %v, want %v", ok, c.found)
			}
		})
	}
}
