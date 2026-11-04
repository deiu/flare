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
			comps, nc := Resolve(products, ecos, []inventory.Component{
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
			comps, nc := Resolve(products, ecos, tt.comps)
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
			comps, _ := Resolve(products, ecos, []inventory.Component{cask(tt.cask, "1.0")})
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
			comps, nc := Resolve(products, ecos, []inventory.Component{tt.comp})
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
	got, nc := Resolve(products, ecos, comps)
	if !reflect.DeepEqual(got, comps) || len(nc) != 0 {
		t.Errorf("Resolve = %+v, not checked %+v; want the input unchanged and none", got, nc)
	}
}
