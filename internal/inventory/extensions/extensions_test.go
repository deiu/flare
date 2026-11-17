package extensions

import (
	"os"
	"path/filepath"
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
	// The extension is installed even when its manifest cannot be read, so it
	// keeps the version from its folder name.
	if d := got["dddddddddddddddddddddddddddddddd"]; d.Version != "1.0" {
		t.Errorf("a bad manifest must fall back to the folder version: %+v", d)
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

func TestScanReadsInsidersAndVSCodiumExtensions(t *testing.T) {
	res, _ := Scan("testdata/home", nil)
	got := byName(res.Components)
	c := got["ms-vscode.cpptools"]
	if c.Version != "1.20.0" || c.Ecosystem != "VSCode" || !strings.Contains(c.Location.Path, "/.vscode-insiders/") {
		t.Errorf("Insiders extension wrong: %+v", c)
	}
}

func TestScanListsExtensionFoldersWhenExtensionsJSONIsAbsent(t *testing.T) {
	res, _ := Scan("testdata/home", nil)
	got := byName(res.Components)
	py := got["ms-toolsai.jupyter"]
	if py.Version != "2024.2.1" || py.SourceID != "ms-toolsai.jupyter" || !strings.Contains(py.Location.Path, "/.vscode-oss/") {
		t.Errorf("platform suffix not removed: %+v", py)
	}
	var oss []inventory.Component
	for _, c := range res.Components {
		if strings.Contains(c.Location.Path, "/.vscode-oss/") {
			oss = append(oss, c)
		}
	}
	byOSS := byName(oss)
	if byOSS["redhat.java"].Version != "1.30.0" {
		t.Errorf("plain folder wrong: %+v", oss)
	}
	if r := byOSS["rust-lang.rust-analyzer"]; r.Version != "0.4.2-beta.1" {
		t.Errorf("pre-release version wrong: %+v", r)
	}
	if _, ok := byOSS["old.thing"]; ok {
		t.Error("a folder listed in .obsolete must be skipped")
	}
	if len(res.NotChecked) != 1 || res.NotChecked[0].Name != "weird-folder" || res.NotChecked[0].Reason != inventory.ReasonUnparsed {
		t.Errorf("want one unparsed entry, got %+v", res.NotChecked)
	}
}

func TestScanReadsFirefoxProfilesFromProfilesIniOnce(t *testing.T) {
	res, _ := Scan("testdata/home", nil)
	got := byName(res.Components)
	if got["ini@example.org"].Version != "2.0" {
		t.Errorf("profile outside Profiles/ not read: %+v", got["ini@example.org"])
	}
	n := 0
	for _, c := range res.Components {
		if c.Name == "uBlock0@raymondhill.net" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("a profile in both profiles.ini and the glob must be read once, got %d", n)
	}
}

func TestScanFirefoxListsOnlyExtensionTypeAddons(t *testing.T) {
	res, _ := Scan("testdata/home", nil)
	got := byName(res.Components)
	for _, id := range []string{"dark@example.org", "en-US@dictionaries.addons.mozilla.org", "langpack-de@firefox.mozilla.org"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s is not an extension and must be skipped", id)
		}
	}
}

func TestChromeEqualVersionsPickTheHighestFolderSuffix(t *testing.T) {
	res, _ := Scan("testdata/home", nil)
	if v := byName(res.Components)["ffffffffffffffffffffffffffffffff"].Version; v != "1.2.0-second" {
		t.Errorf("1.2.0_10 must beat 1.2.0_9, got %q", v)
	}
}

func TestChromeEmptyExtensionsFolderHasAFingerprint(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "Library", "Application Support", "Google", "Chrome", "Default", "Extensions"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, _ := Scan(home, nil)
	if len(res.Inputs) != 1 || res.Inputs[0].Fingerprint == "" {
		t.Errorf("want one input with a fingerprint, got %+v", res.Inputs)
	}
}

// TestAFolderThatCannotBeReadIsNotCheckedOrAnError checks each folder whose
// silent skip would hide extensions that are there. A Chrome folder that
// Flare has no permission to read (macOS privacy protects it on macOS 27.2)
// is one not checked entry with its reason and no error line (ruling R709),
// so the person sees what to do. Any other error stays an error line
// "path: message", which the engine reads as "this place was not checked"
// (ruling R87); with neither, the things of those extensions would look done.
func TestAFolderThatCannotBeReadIsNotCheckedOrAnError(t *testing.T) {
	chrome := filepath.Join("Library", "Application Support", "Google", "Chrome")
	shut := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, "inside"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		if _, err := os.ReadDir(dir); err == nil {
			t.Skip("this user can read a folder with no permissions (root)")
		}
	}
	// file puts a file where the folder should be, so listing it fails with
	// an error that is not about permission.
	file := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name       string
		dir        string // the folder that cannot be read, under home
		lose       func(t *testing.T, dir string)
		notChecked bool // true: one not checked entry; false: one error line
	}{
		{"no permission for the Extensions folder of a Chrome profile", filepath.Join(chrome, "Default", "Extensions"), shut, true},
		{"no permission for the Chrome folder", chrome, shut, true},
		{"a file in place of the Extensions folder of a Chrome profile", filepath.Join(chrome, "Default", "Extensions"), file, false},
		{"a file in place of the Chrome folder", chrome, file, false},
		{"no permission for a VS Code extensions folder", filepath.Join(".vscode", "extensions"), shut, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(home, tt.dir)
			tt.lose(t, dir)
			res, _ := Scan(home, nil)
			if !tt.notChecked {
				if len(res.Errors) != 1 || !strings.HasPrefix(res.Errors[0], dir+": ") || len(res.NotChecked) != 0 {
					t.Errorf("want one error line for %s and no not checked entry, got errors %v, not checked %+v", dir, res.Errors, res.NotChecked)
				}
				return
			}
			want := inventory.NotChecked{
				Kind: inventory.KindExtension, Name: "Chrome extensions", Location: dir,
				Reason: inventory.ReasonBrowserDataNotReadable,
			}
			if len(res.Errors) != 0 || len(res.NotChecked) != 1 || res.NotChecked[0] != want {
				t.Errorf("want no error line and the not checked entry %+v, got errors %v, not checked %+v", want, res.Errors, res.NotChecked)
			}
			// The folder was not read, so no input stands for it: a cached
			// input would tell the next scan that it was read.
			for _, in := range res.Inputs {
				if strings.HasPrefix(in.Path, dir) {
					t.Errorf("input %s of the folder that was not read", in.Path)
				}
			}
		})
	}
}

func TestAChromeProfileWithNoExtensionsFolderIsNoError(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "Library", "Application Support", "Google", "Chrome", "Default"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, _ := Scan(home, nil)
	if len(res.Errors) != 0 {
		t.Errorf("a missing Extensions folder is normal, got %v", res.Errors)
	}
}
