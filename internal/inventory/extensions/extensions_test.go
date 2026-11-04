package extensions

import (
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

type mapCache map[string]inventory.Input

func (m mapCache) Get(path, fp string) (inventory.Input, bool) {
	in, ok := m[path]
	return in, ok && in.Fingerprint == fp
}

func byName(comps []inventory.Component) map[string]inventory.Component {
	out := map[string]inventory.Component{}
	for _, c := range comps {
		out[c.Name] = c
	}
	return out
}

func TestScanReadsVSCodeAndCursorExtensionsWithLowercaseIDs(t *testing.T) {
	res, err := Scan("testdata/home", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := byName(res.Components)
	p, ok := got["esbenp.prettier-vscode"]
	if !ok {
		t.Fatalf("lowercase VS Code extension missing: %+v", res.Components)
	}
	if p.Version != "10.1.0" || p.Ecosystem != "VSCode" || p.Kind != inventory.KindExtension || p.SourceID != p.Name {
		t.Errorf("wrong VS Code component: %+v", p)
	}
	if !strings.Contains(p.Location.Path, "/.vscode/") {
		t.Errorf("VS Code path must say .vscode: %q", p.Location.Path)
	}
	g, ok := got["golang.go"]
	if !ok || !strings.Contains(g.Location.Path, "/.cursor/") || g.Ecosystem != "VSCode" {
		t.Errorf("Cursor extension wrong or missing: %+v", g)
	}
}

func TestScanReadsChromeProfilesAndTheNewestVersion(t *testing.T) {
	res, _ := Scan("testdata/home", nil)
	got := byName(res.Components)
	a := got["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"]
	if a.Version != "1.2.0" {
		t.Errorf("want the newest version folder, got %q", a.Version)
	}
	if a.Ecosystem != "" || a.SourceID != a.Name || a.Kind != inventory.KindExtension {
		t.Errorf("browser extension must have no ecosystem and SourceID = ID: %+v", a)
	}
	if !strings.Contains(a.Location.Path, "/Google/Chrome/Default/Extensions/") {
		t.Errorf("Chrome path wrong: %q", a.Location.Path)
	}
	if got["bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"].Version != "2.0" {
		t.Errorf("Default profile extension wrong: %+v", got["bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"])
	}
	if c := got["cccccccccccccccccccccccccccccccc"]; c.Version != "3.1.4" || !strings.Contains(c.Location.Path, "Profile 1") {
		t.Errorf("Profile 1 extension wrong: %+v", c)
	}
	if _, ok := got["eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"]; ok {
		t.Error("a folder that is not Default or Profile N must not be read")
	}
}

func TestScanSkipsFirefoxBuiltInAddons(t *testing.T) {
	res, _ := Scan("testdata/home", nil)
	got := byName(res.Components)
	u, ok := got["uBlock0@raymondhill.net"]
	if !ok || u.Version != "1.55.0" || u.Ecosystem != "" || !strings.Contains(u.Location.Path, "/Firefox/") {
		t.Fatalf("Firefox add-on wrong or missing: %+v", u)
	}
	for _, id := range []string{"default-theme@mozilla.org", "builtin@mozilla.org", "sys@mozilla.org"} {
		if _, ok := got[id]; ok {
			t.Errorf("built-in add-on %s must be skipped", id)
		}
	}
}

func TestScanKeepsGoingAfterMalformedFiles(t *testing.T) {
	res, err := Scan("testdata/home", nil)
	if err != nil {
		t.Fatal(err)
	}
	// One bad Firefox file and one bad Chrome manifest.
	if len(res.Errors) != 2 {
		t.Fatalf("want 2 errors, got %v", res.Errors)
	}
	got := byName(res.Components)
	if _, ok := got["dddddddddddddddddddddddddddddddd"]; ok {
		t.Error("an extension with a bad manifest must not be listed")
	}
	if _, ok := got["golang.go"]; !ok {
		t.Error("the scan must continue after an error")
	}
	bad, _ := Scan("testdata/bad", nil)
	if len(bad.Errors) != 1 || len(bad.Components) != 0 {
		t.Errorf("malformed VS Code file: errors %v components %v", bad.Errors, bad.Components)
	}
}

func TestScanOfAFolderWithNoExtensionsIsEmpty(t *testing.T) {
	res, err := Scan(t.TempDir(), nil)
	if err != nil || len(res.Components)+len(res.Errors)+len(res.Inputs) != 0 {
		t.Errorf("got %+v, %v", res, err)
	}
}

func TestScanUsesTheCacheForAnUnchangedInput(t *testing.T) {
	first, _ := Scan("testdata/home", nil)
	marker := inventory.Component{Kind: inventory.KindExtension, Name: "from-cache", Version: "1"}
	hit, stale := mapCache{}, mapCache{}
	for _, in := range first.Inputs {
		cached := in
		cached.Components = []inventory.Component{marker}
		hit[in.Path] = cached
		old := cached
		old.Fingerprint = "old"
		stale[in.Path] = old
	}
	// A cached input comes back whole and its files are not read again.
	again, _ := Scan("testdata/home", hit)
	if len(again.Components) != len(first.Inputs) || byName(again.Components)["from-cache"].Version != "1" {
		t.Errorf("cache hit not used: %+v", again.Components)
	}
	// A changed fingerprint reads the input again.
	fresh, _ := Scan("testdata/home", stale)
	if _, ok := byName(fresh.Components)["from-cache"]; ok || len(fresh.Components) != len(first.Components) {
		t.Errorf("a changed fingerprint must read the input again: %+v", fresh.Components)
	}
}

func TestInputsCarryTheExtensionKindAndAFingerprint(t *testing.T) {
	res, _ := Scan("testdata/home", nil)
	if len(res.Inputs) == 0 {
		t.Fatal("no inputs")
	}
	for _, in := range res.Inputs {
		if in.Kind != "extension" || in.Fingerprint == "" {
			t.Errorf("bad input %+v", in)
		}
	}
}
