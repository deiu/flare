package runtimes

import (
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

func fixture(t *testing.T) (root, home string) {
	t.Helper()
	root, err := filepath.Abs("testdata/root")
	if err != nil {
		t.Fatal(err)
	}
	home, _ = filepath.Abs("testdata/home")
	return root, home
}

func TestScanFindsEveryManagersRuntimes(t *testing.T) {
	root, home := fixture(t)
	res, err := Scan(root, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	var got []string
	for _, c := range res.Components {
		if c.Kind != inventory.KindRuntime || c.Runtime == nil {
			t.Fatalf("component %+v is not a runtime with a manager", c)
		}
		p := c.Location.Path
		if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
			p = "root/" + r
		} else if r, err := filepath.Rel(home, p); err == nil {
			p = "home/" + r
		}
		got = append(got, strings.Join([]string{c.Runtime.Manager, c.Ecosystem, c.Name, c.Version, filepath.ToSlash(p)}, "|"))
	}
	sort.Strings(got)
	want := []string{
		"apple|Flare:runtime|python|3.9.6|root/Library/Developer/CommandLineTools/Library/Frameworks/Python3.framework/Versions/3.9/Resources/Info.plist",
		"asdf|Flare:runtime|node|20.11.1|home/.asdf/installs/nodejs/20.11.1",
		"asdf|Flare:runtime|python|3.11.9|home/.asdf/installs/python/3.11.9",
		"goroot|Go|stdlib|1.22.3|home/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.22.3.darwin-arm64",
		"homebrew|Flare:runtime|node|18.20.3|root/opt/homebrew/Cellar/node@18/18.20.3",
		"homebrew|Flare:runtime|node|22.3.0|root/opt/homebrew/Cellar/node/22.3.0_1",
		"homebrew|Flare:runtime|python|3.12.4|root/opt/homebrew/Cellar/python@3.12/3.12.4",
		"homebrew|Go|stdlib|1.22.3|root/opt/homebrew/Cellar/go/1.22.3",
		"nvm|Flare:runtime|node|16.20.0|home/.nvm/versions/node/v16.20.0",
		"nvm|Flare:runtime|node|22.3.0|home/.nvm/versions/node/v22.3.0",
		"official|Flare:runtime|node|20.11.1|root/usr/local/include/node/node_version.h",
		"official|Flare:runtime|python|3.12.4|root/Library/Frameworks/Python.framework/Versions/3.12/Resources/Info.plist",
		"official|Go|stdlib|1.21.6|root/usr/local/go/VERSION",
		"pyenv|Flare:runtime|python|3.12.4|home/.pyenv/versions/3.12.4",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("components:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestScanReportsFoldersThatAreNotVersionsAsNotChecked(t *testing.T) {
	root, home := fixture(t)
	res, _ := Scan(root, home, nil)
	var got []string
	for _, n := range res.NotChecked {
		if n.Kind != inventory.KindRuntime || n.Reason != inventory.ReasonUnparsed {
			t.Errorf("not checked %+v: want kind runtime, reason unparsed", n)
		}
		got = append(got, n.Name+"|"+n.Version)
	}
	sort.Strings(got)
	want := []string{"node|ref:main", "python|3.13-dev", "python|miniconda3-latest"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("not checked = %v, want %v", got, want)
	}
}

func TestScanWithNoRuntimesIsEmptyWithoutErrors(t *testing.T) {
	res, err := Scan(t.TempDir(), t.TempDir(), nil)
	if err != nil || len(res.Components)+len(res.NotChecked)+len(res.Errors)+len(res.Inputs) != 0 {
		t.Fatalf("got %+v, %v; want nothing", res, err)
	}
}

func TestScanReadsAVersionFileThatHoldsNoVersionAsNotChecked(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "usr", "local", "include", "node")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Only the major number is there, so the version is not whole.
	if err := os.WriteFile(filepath.Join(dir, "node_version.h"), []byte("#define NODE_MAJOR_VERSION 20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := Scan(root, t.TempDir(), nil)
	if len(res.Components) != 0 || len(res.NotChecked) != 1 || res.NotChecked[0].Reason != inventory.ReasonUnparsed {
		t.Fatalf("got %+v", res)
	}
}

func TestScanSkipsAnUnchangedInputAndReadsAChangedOne(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{".nvm/versions/node/v18.0.0", ".pyenv/versions/3.12.4"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	first, _ := Scan(root, home, nil)
	cache := mapCache{}
	for _, in := range first.Inputs {
		in.Components = []inventory.Component{{Name: "from-cache:" + filepath.Base(in.Path)}}
		cache[in.Path] = in
	}
	if err := os.MkdirAll(filepath.Join(home, ".pyenv/versions/3.13.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	second, _ := Scan(root, home, cache)
	var got []string
	for _, c := range second.Components {
		got = append(got, c.Name+"@"+c.Version)
	}
	sort.Strings(got)
	want := "from-cache:node@,python@3.12.4,python@3.13.0"
	if strings.Join(got, ",") != want {
		t.Fatalf("components = %v, want %s", got, want)
	}
}
