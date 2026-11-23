package match

import (
	"reflect"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// mappingOf reads the products and the feed ecosystems of the synced test feed.
func mappingOf(t *testing.T, db *edb.DB) ([]feed.Product, map[string]bool) {
	t.Helper()
	products, err := db.Products()
	if err != nil {
		t.Fatal(err)
	}
	ecos, err := db.Ecosystems()
	if err != nil {
		t.Fatal(err)
	}
	return products, ecos
}

func app(bundleID, channel, version, path string) inventory.Component {
	return inventory.Component{
		Kind:     inventory.KindApp,
		Name:     bundleID,
		Version:  version,
		SourceID: bundleID,
		Location: inventory.Location{Path: path},
		App:      &inventory.AppInfo{BundleID: bundleID, Channel: channel},
	}
}

func cask(name, version string) inventory.Component {
	return inventory.Component{
		Kind:     inventory.KindCask,
		Name:     name,
		Version:  version,
		SourceID: name,
		Location: inventory.Location{Path: "/opt/homebrew/Caskroom/" + name + "/" + version},
	}
}

// resolved is the part of a resolved component that Resolve decides.
type resolved struct {
	Kind      inventory.Kind
	Ecosystem string
	Name      string
	Path      string
}

func resolvedOf(comps []inventory.Component) []resolved {
	var out []resolved
	for _, c := range comps {
		out = append(out, resolved{c.Kind, c.Ecosystem, c.Name, c.Location.Path})
	}
	return out
}

func TestResolveFirefoxChannel(t *testing.T) {
	products, ecos := mappingOf(t, syncedDB(t))
	tests := []struct {
		name    string
		channel string
		want    string
	}{
		{"esr channel picks firefox-esr", "esr", "firefox-esr"},
		{"release channel picks firefox", "release", "firefox"},
		{"unknown channel stays firefox", "", "firefox"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comps, nc := Resolve(products, ecos, nil, []inventory.Component{
				app("org.mozilla.firefox", tt.channel, "125.0", "/Applications/Firefox.app"),
			})
			want := []resolved{{inventory.KindApp, feed.EcoMacApp, tt.want, "/Applications/Firefox.app"}}
			if got := resolvedOf(comps); !reflect.DeepEqual(got, want) || len(nc) != 0 {
				t.Errorf("Resolve = %+v, not checked %+v; want %+v and none", got, nc, want)
			}
		})
	}
}

func TestResolveCaskOnlyWhenNoAppOfTheSameProduct(t *testing.T) {
	products, ecos := mappingOf(t, syncedDB(t))
	chromeApp := app("com.google.Chrome", "", "120.0", "/Applications/Google Chrome.app")
	tests := []struct {
		name  string
		comps []inventory.Component
		want  []resolved
	}{
		{
			"a cask alone resolves to its product",
			[]inventory.Component{cask("google-chrome", "120.0")},
			[]resolved{{inventory.KindCask, feed.EcoMacApp, "chrome", "/opt/homebrew/Caskroom/google-chrome/120.0"}},
		},
		{
			"a cask is dropped when the app of its product is found, in any order",
			[]inventory.Component{cask("google-chrome", "120.0"), chromeApp},
			[]resolved{{inventory.KindApp, feed.EcoMacApp, "chrome", "/Applications/Google Chrome.app"}},
		},
		{
			"two copies of one app at two paths are both kept",
			[]inventory.Component{chromeApp, app("com.google.Chrome", "", "119.0", "/Users/me/Applications/Google Chrome.app")},
			[]resolved{
				{inventory.KindApp, feed.EcoMacApp, "chrome", "/Applications/Google Chrome.app"},
				{inventory.KindApp, feed.EcoMacApp, "chrome", "/Users/me/Applications/Google Chrome.app"},
			},
		},
		{
			"a cask of another product is kept beside an app",
			[]inventory.Component{chromeApp, cask("visual-studio-code", "1.80.0")},
			[]resolved{
				{inventory.KindApp, feed.EcoMacApp, "chrome", "/Applications/Google Chrome.app"},
				{inventory.KindCask, feed.EcoMacApp, "vscode", "/opt/homebrew/Caskroom/visual-studio-code/1.80.0"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comps, nc := Resolve(products, ecos, nil, tt.comps)
			if got := resolvedOf(comps); !reflect.DeepEqual(got, tt.want) || len(nc) != 0 {
				t.Errorf("Resolve = %+v, not checked %+v; want %+v and none", got, nc, tt.want)
			}
		})
	}
}

func TestResolveMarksACaskOfASelfUpdatingProduct(t *testing.T) {
	products, ecos := mappingOf(t, syncedDB(t))
	tests := []struct {
		cask string
		want bool
	}{
		{"google-chrome", true},
		// iTerm2 has no self_updates in the mapping.
		{"iterm2", false},
	}
	for _, tt := range tests {
		t.Run(tt.cask, func(t *testing.T) {
			comps, _ := Resolve(products, ecos, nil, []inventory.Component{cask(tt.cask, "1.0")})
			if len(comps) != 1 || comps[0].SelfUpdates != tt.want {
				t.Errorf("Resolve = %+v, want one cask with SelfUpdates %v", comps, tt.want)
			}
		})
	}
}

func TestResolveNotChecked(t *testing.T) {
	products, ecos := mappingOf(t, syncedDB(t))
	// The test feed has an npm shard; this scan runs against a feed without one.
	delete(ecos, "npm")

	tests := []struct {
		name string
		comp inventory.Component
		want []inventory.NotChecked
	}{
		{
			"an app the mapping does not know",
			app("com.example.unknown", "", "1.0", "/Applications/Unknown.app"),
			[]inventory.NotChecked{{Kind: inventory.KindApp, Name: "com.example.unknown", Version: "1.0", Location: "/Applications/Unknown.app", Reason: inventory.ReasonNotInMapping}},
		},
		{
			"a cask the mapping does not know",
			cask("some-tool", "2.0"),
			[]inventory.NotChecked{{Kind: inventory.KindCask, Name: "some-tool", Version: "2.0", Location: "/opt/homebrew/Caskroom/some-tool/2.0", Reason: inventory.ReasonNotInMapping}},
		},
		{
			"an extension the mapping does not know",
			inventory.Component{Kind: inventory.KindExtension, Name: "Some Extension", Version: "3.1", SourceID: "abcdefghijklmnop", Location: inventory.Location{Path: "/ext"}},
			[]inventory.NotChecked{{Kind: inventory.KindExtension, Name: "Some Extension", Version: "3.1", Location: "/ext", Reason: inventory.ReasonNotInMapping}},
		},
		{
			"an npm package when the feed has no npm shard",
			inventory.Component{Kind: inventory.KindPackage, Ecosystem: "npm", Name: "lodash", Version: "4.17.20", Location: inventory.Location{Path: "/code/app/package-lock.json"}},
			[]inventory.NotChecked{{Kind: inventory.KindPackage, Name: "lodash", Version: "4.17.20", Location: "/code/app/package-lock.json", Reason: inventory.ReasonEcosystemNotInFeed}},
		},
		{
			"an image package of a distro the feed does not hold",
			inventory.Component{Kind: inventory.KindImagePackage, Ecosystem: "Ubuntu:22.04", Name: "openssl", Version: "3.0.2-0ubuntu1", Location: inventory.Location{ImageRef: "ubuntu:22.04"}},
			[]inventory.NotChecked{{Kind: inventory.KindImagePackage, Name: "openssl", Version: "3.0.2-0ubuntu1", Location: "ubuntu:22.04", Reason: inventory.ReasonDistroNotInFeed}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comps, nc := Resolve(products, ecos, nil, []inventory.Component{tt.comp})
			if len(comps) != 0 || !reflect.DeepEqual(nc, tt.want) {
				t.Errorf("Resolve = %+v, not checked %+v; want none and %+v", comps, nc, tt.want)
			}
		})
	}
}

func TestResolveKeepsCoveredComponentsAsTheyAre(t *testing.T) {
	products, ecos := mappingOf(t, syncedDB(t))
	comps := []inventory.Component{
		{Kind: inventory.KindPackage, Ecosystem: "PyPI", Name: "Foo_Bar", Version: "1.0.0"},
		{Kind: inventory.KindRuntime, Ecosystem: feed.EcoRuntime, Name: "node", Version: "20.12.0", Runtime: &inventory.RuntimeInfo{Manager: "nvm"}},
		{Kind: inventory.KindOS, Ecosystem: feed.EcoAppleOS, Name: "macOS", Version: "14.4"},
		// A base image is checked against end-of-life data, not records, so
		// it has no ecosystem and must not land in the not checked list.
		{Kind: inventory.KindBaseImage, Name: "debian", Version: "12", SourceID: "debian:12"},
	}
	got, nc := Resolve(products, ecos, nil, comps)
	if !reflect.DeepEqual(got, comps) || len(nc) != 0 {
		t.Errorf("Resolve = %+v, not checked %+v; want the input unchanged and none", got, nc)
	}
}

// withEngines adds the Arc and Zen entries to the products of the test feed.
// The frozen feed predates them, and the entries are the ones of the real
// mapping that matter here: no CVE strings, only an engine.
func withEngines(products []feed.Product) []feed.Product {
	return append(append([]feed.Product(nil), products...),
		feed.Product{ID: "arc", Kind: "macapp", Name: "Arc", BundleIDs: []string{"company.thebrowser.Browser"},
			VersionScheme: "dotted", Exposed: "internet_content", SelfUpdates: true, Engine: feed.EngineChromium},
		feed.Product{ID: "zen", Kind: "macapp", Name: "Zen", BundleIDs: []string{"app.zen-browser.zen"},
			VersionScheme: "dotted", Exposed: "internet_content", SelfUpdates: true, Engine: feed.EngineGecko},
	)
}

func appWithEngine(bundleID, version, path, engine, engineVersion string) inventory.Component {
	c := app(bundleID, "", version, path)
	c.App.Engine, c.App.EngineVersion = engine, engineVersion
	return c
}

func TestResolveGivesAnEngineComponentOnlyForAProductWithAnEngine(t *testing.T) {
	products, ecos := mappingOf(t, syncedDB(t))
	products = withEngines(products)
	arc := appWithEngine("company.thebrowser.Browser", "1.167.1", "/Applications/Arc.app", feed.EngineChromium, "120.0.1")
	arc.Exposure = inventory.Exposure{Exposed: true, Reason: "listens on port 8080", Port: 8080}
	zen := appWithEngine("app.zen-browser.zen", "1.14.11b", "/Applications/Zen.app", feed.EngineGecko, "141.0.3")
	// Chrome ships a Chromium framework too, but its product has no engine:
	// its own records already name it, and a second component would double
	// every finding.
	chrome := appWithEngine("com.google.Chrome", "120.0", "/Applications/Google Chrome.app", feed.EngineChromium, "120.0.6099.71")
	noVersion := appWithEngine("company.thebrowser.Browser", "1.0", "/Users/me/Applications/Arc.app", feed.EngineChromium, "")

	comps, nc := Resolve(products, ecos, nil, []inventory.Component{arc, zen, chrome, noVersion})
	// An app whose engine version is unknown is listed, so that a missing
	// engine check never reads as a clean one.
	wantNC := []inventory.NotChecked{{Kind: inventory.KindApp, Name: "arc", Version: "1.0",
		Location: "/Users/me/Applications/Arc.app", Reason: inventory.ReasonEngineVersionUnknown}}
	if !reflect.DeepEqual(nc, wantNC) {
		t.Fatalf("not checked = %+v, want %+v", nc, wantNC)
	}
	type row struct {
		Name, Version, Path, Host string
		Exposed                   bool
	}
	var got []row
	for _, c := range comps {
		host := ""
		if c.App != nil {
			host = c.App.HostProduct
		}
		got = append(got, row{c.Name, c.Version, c.Location.Path, host, c.Exposure.Exposed})
	}
	want := []row{
		{"arc", "1.167.1", "/Applications/Arc.app", "", true},
		{"chrome", "120.0.1", "/Applications/Arc.app", "arc", true},
		{"zen", "1.14.11b", "/Applications/Zen.app", "", false},
		{"firefox", "141.0.3", "/Applications/Zen.app", "zen", false},
		{"chrome", "120.0", "/Applications/Google Chrome.app", "", false},
		{"arc", "1.0", "/Users/me/Applications/Arc.app", "", false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Resolve gave\n%+v\nwant\n%+v", got, want)
	}
	for _, c := range comps {
		if c.App != nil && c.App.HostProduct != "" && (c.Kind != inventory.KindApp || c.Ecosystem != feed.EcoMacApp) {
			t.Errorf("engine component must be an app of Flare:macapp, got %s %s", c.Kind, c.Ecosystem)
		}
	}
}

func formula(name, version string) inventory.Component {
	return inventory.Component{
		Kind:      inventory.KindFormula,
		Ecosystem: "Homebrew",
		Name:      name,
		Version:   version,
		SourceID:  name,
		Location:  inventory.Location{Path: "/opt/homebrew/Cellar/" + name + "/" + version},
	}
}

var opensslFormulaProduct = feed.Product{ID: "openssl", Kind: "formula", Formulas: []string{"openssl@3"}}

func TestResolveMapsAFormulaToItsProductWithoutTheRevision(t *testing.T) {
	ecos := map[string]bool{feed.EcoMacApp: true, "Homebrew": true}
	comps, nc := Resolve([]feed.Product{opensslFormulaProduct}, ecos, nil, []inventory.Component{formula("openssl@3", "3.6.4_1")})
	if len(nc) != 0 || len(comps) != 1 {
		t.Fatalf("got %+v and not checked %+v, want one component", comps, nc)
	}
	c := comps[0]
	if c.Ecosystem != feed.EcoMacApp || c.Name != "openssl" || c.Version != "3.6.4" {
		t.Errorf("got %s %s %s, want Flare:macapp openssl 3.6.4", c.Ecosystem, c.Name, c.Version)
	}
	if c.Kind != inventory.KindFormula || c.SourceID != "openssl@3" || c.Location.Path != "/opt/homebrew/Cellar/openssl@3/3.6.4_1" {
		t.Errorf("the formula keeps its kind, its source and its folder: %+v", c)
	}
}

func TestResolveSkipsAFormulaThatHasHomebrewRecords(t *testing.T) {
	ecos := map[string]bool{feed.EcoMacApp: true, "Homebrew": true}
	have := map[string]bool{"openssl@3": true}
	comps, _ := Resolve([]feed.Product{opensslFormulaProduct}, ecos, have, []inventory.Component{formula("openssl@3", "3.6.4_1")})
	want := []resolved{{inventory.KindFormula, "Homebrew", "openssl@3", "/opt/homebrew/Cellar/openssl@3/3.6.4_1"}}
	if got := resolvedOf(comps); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v: two sources must not give twin findings", got, want)
	}
	if comps[0].Version != "3.6.4_1" {
		t.Errorf("a Homebrew record is compared with the Homebrew version, got %q", comps[0].Version)
	}
}

func TestResolveLeavesAFormulaThatIsNotMappedAsItIs(t *testing.T) {
	ecos := map[string]bool{feed.EcoMacApp: true, "Homebrew": true}
	comps, _ := Resolve([]feed.Product{opensslFormulaProduct}, ecos, nil, []inventory.Component{formula("wget", "1.24.5")})
	want := []resolved{{inventory.KindFormula, "Homebrew", "wget", "/opt/homebrew/Cellar/wget/1.24.5"}}
	if got := resolvedOf(comps); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestTheEngineComponentOfAnAppCarriesTheAppVersion(t *testing.T) {
	products, ecos := mappingOf(t, syncedDB(t))
	products = withEngines(products)
	zen := appWithEngine("app.zen-browser.zen", "1.17.3b", "/Applications/Zen.app", feed.EngineGecko, "160.0.1")
	comps, _ := Resolve(products, ecos, nil, []inventory.Component{zen})
	var engine *inventory.Component
	for i := range comps {
		if comps[i].App != nil && comps[i].App.HostProduct == "zen" {
			engine = &comps[i]
		}
	}
	if engine == nil {
		t.Fatalf("no engine component in %+v", comps)
	}
	if engine.Version != "160.0.1" || engine.App.HostVersion != "1.17.3b" {
		t.Errorf("engine version %q, host version %q; want 160.0.1 and 1.17.3b", engine.Version, engine.App.HostVersion)
	}
}
