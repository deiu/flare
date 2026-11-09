package homebrew

import (
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

type mapCache map[string]inventory.Input

func (m mapCache) Get(path, fp string) (inventory.Input, bool) {
	in, ok := m[path]
	return in, ok && in.Fingerprint == fp
}

// rel makes a component line that does not depend on where the checkout is.
func rel(root string, c inventory.Component) string {
	p, _ := filepath.Rel(root, c.Location.Path)
	return strings.Join([]string{string(c.Kind), c.Ecosystem, c.Name, c.Version, c.SourceID, filepath.ToSlash(p)}, "|")
}

func TestScanReadsEveryInstalledVersion(t *testing.T) {
	root, _ := filepath.Abs("testdata/root")
	res, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	var got []string
	for _, c := range res.Components {
		got = append(got, rel(root, c))
	}
	sort.Strings(got)
	want := []string{
		"cask||google-chrome|126.0.6478.127|google-chrome|opt/homebrew/Caskroom/google-chrome/126.0.6478.127",
		"formula|Homebrew|jq|1.7.1|jq|usr/local/Cellar/jq/1.7.1",
		"formula|Homebrew|openssl@3|3.0.13_1|openssl@3|opt/homebrew/Cellar/openssl@3/3.0.13_1",
		"formula|Homebrew|openssl@3|3.3.1|openssl@3|opt/homebrew/Cellar/openssl@3/3.3.1",
		"formula|Homebrew|wget|1.24.5|wget|opt/homebrew/Cellar/Wget/1.24.5",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("components:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestScanReportsVersionsThatAreNotVersionsAsNotChecked(t *testing.T) {
	root, _ := filepath.Abs("testdata/root")
	res, _ := Scan(root, nil)
	got := map[string]string{}
	for _, n := range res.NotChecked {
		if n.Reason != inventory.ReasonUnparsed {
			t.Errorf("%s: reason %q, want unparsed", n.Name, n.Reason)
		}
		got[string(n.Kind)+"|"+n.Name+"|"+n.Version] = n.Location
	}
	for _, key := range []string{"formula|neovim|HEAD-abc1234", "formula|tmux|latest", "cask|some-tool|latest", "cask|odd-cask|1.2.3,456"} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing not-checked entry %s; have %v", key, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("not checked = %v, want exactly 4", got)
	}
}

func TestScanWithNoHomebrewIsEmptyWithoutErrors(t *testing.T) {
	res, err := Scan(t.TempDir(), nil)
	if err != nil || len(res.Components)+len(res.NotChecked)+len(res.Errors)+len(res.Inputs) != 0 {
		t.Fatalf("got %+v, %v; want nothing", res, err)
	}
}

func TestScanSkipsAnUnchangedFolderAndReadsAChangedOne(t *testing.T) {
	root := t.TempDir()
	cellar := filepath.Join(root, "opt", "homebrew", "Cellar")
	for _, d := range []string{"git/2.45.0", "jq/1.7.1"} {
		if err := os.MkdirAll(filepath.Join(cellar, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	first, _ := Scan(root, nil)
	if len(first.Inputs) != 2 {
		t.Fatalf("inputs = %d, want one per formula", len(first.Inputs))
	}

	// A stored input that differs from the disk shows which ones were reused.
	cache := mapCache{}
	for _, in := range first.Inputs {
		in.Components = []inventory.Component{{Kind: inventory.KindFormula, Name: "from-cache"}}
		cache[in.Path] = in
	}
	if err := os.MkdirAll(filepath.Join(cellar, "jq", "1.7.2"), 0o755); err != nil {
		t.Fatal(err)
	}
	second, _ := Scan(root, cache)
	names := map[string]int{}
	for _, c := range second.Components {
		names[c.Name+"@"+c.Version]++
	}
	if names["from-cache@"] != 1 || names["jq@1.7.1"] != 1 || names["jq@1.7.2"] != 1 || len(names) != 3 {
		t.Fatalf("components = %v; want git from cache and jq read again", names)
	}
}

// TestCaskTokensNamesEveryCaskFolder checks R510: the installed cask tokens
// come from the cask components and from the cask folders whose version
// Flare cannot read, because the folder is there all the same; a formula is
// never a cask.
func TestCaskTokensNamesEveryCaskFolder(t *testing.T) {
	caskroom := filepath.Join("/opt", "homebrew", "Caskroom")
	comps := []inventory.Component{
		{Kind: inventory.KindCask, Name: "google-chrome", Version: "1.2", SourceID: "google-chrome",
			Location: inventory.Location{Path: filepath.Join(caskroom, "google-chrome", "1.2")}},
		{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "jq", Version: "1.7.1", SourceID: "jq",
			Location: inventory.Location{Path: filepath.Join("/opt", "homebrew", "Cellar", "jq", "1.7.1")}},
	}
	nc := []inventory.NotChecked{
		{Kind: inventory.KindCask, Name: "cursor", Version: "1.2,abc",
			Location: filepath.Join(caskroom, "cursor", "1.2,abc"), Reason: inventory.ReasonUnparsed},
	}
	got := CaskTokens(comps, nc)
	want := map[string]bool{"google-chrome": true, "cursor": true}
	if !maps.Equal(got, want) {
		t.Errorf("tokens = %v, want %v", got, want)
	}
}
