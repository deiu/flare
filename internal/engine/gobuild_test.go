package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

func stdlibOf(version string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "Go", Name: "stdlib", Version: version,
		Location: inventory.Location{Path: "/repo/go.mod"}, Dep: &inventory.DepInfo{LockFile: "go.mod"},
	}
}

func readerOf(goMod string) func(string) ([]byte, error) {
	return func(string) ([]byte, error) { return []byte(goMod), nil }
}

func TestResolveStdlibTakesTheBuildGoWhenEveryLocalGoAgrees(t *testing.T) {
	auto := func(v string) LocalGo { return LocalGo{Version: v, Toolchain: "auto"} }
	tests := []struct {
		name   string
		locals []LocalGo
		goMod  string
		want   string
	}{
		{"a local Go above the go line builds the module", []LocalGo{auto("go1.25.0")}, "module m\n\ngo 1.24\n", "1.25.0"},
		{"a toolchain line above the local Go builds the module", []LocalGo{auto("go1.25.0")}, "module m\n\ngo 1.24\n\ntoolchain go1.25.5\n", "1.25.5"},
		{"a toolchain line above both local Gos gives one answer", []LocalGo{auto("go1.25.0"), auto("go1.27.1")}, "module m\n\ngo 1.24\n\ntoolchain go1.28.0\n", "1.28.0"},
		{"a setting that ends in +auto still follows the newest", []LocalGo{{Version: "go1.25.0", Toolchain: "go1.24.0+auto"}}, "module m\n\ngo 1.24\n", "1.25.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveStdlib([]inventory.Component{stdlibOf("1.24")}, tt.locals, readerOf(tt.goMod))
			if got[0].Version != tt.want || !got[0].Dep.StdlibBuild {
				t.Errorf("version = %q, StdlibBuild = %v; want %q, true", got[0].Version, got[0].Dep.StdlibBuild, tt.want)
			}
		})
	}
}

func TestResolveStdlibTakesAFullVersionFromGoMod(t *testing.T) {
	locals := []LocalGo{{"go1.27.3", "auto"}}
	for goMod, want := range map[string]string{
		"module m\n\ngo 1.24\n\ntoolchain go1.28.2\n": "1.28.2",
		"module m\n\ngo 1.28.2\n":                     "1.28.2",
	} {
		got := resolveStdlib([]inventory.Component{stdlibOf("1.24")}, locals, readerOf(goMod))
		if got[0].Version != want || !got[0].Dep.StdlibBuild {
			t.Errorf("%q: version = %q, StdlibBuild = %v; want %q, true", goMod, got[0].Version, got[0].Dep.StdlibBuild, want)
		}
	}
}

func TestResolveStdlibKeepsTheGoLineWhenGoModNeedsAGoWithNoPatchNumber(t *testing.T) {
	got := resolveStdlib([]inventory.Component{stdlibOf("1.24")}, []LocalGo{{"go1.27.3", "auto"}}, readerOf("module m\n\ngo 1.28\n"))
	if got[0].Version != "1.24" || got[0].Dep.StdlibBuild {
		t.Errorf("version = %q, StdlibBuild = %v; want 1.24, false", got[0].Version, got[0].Dep.StdlibBuild)
	}
}

func TestResolveStdlibKeepsTheGoLineWhenTheBuildGoIsNotOne(t *testing.T) {
	tests := []struct {
		name   string
		locals []LocalGo
	}{
		{"no local Go", nil},
		{"two local Gos that build it differently", []LocalGo{{"go1.25.0", "auto"}, {"go1.27.1", "auto"}}},
		{"a fixed local toolchain", []LocalGo{{"go1.25.0", "local"}}},
		{"a named toolchain", []LocalGo{{"go1.25.0", "go1.26.0"}}},
		{"one of two local Gos has a fixed toolchain", []LocalGo{{"go1.25.0", "auto"}, {"go1.25.0", "local"}}},
		{"a local Go whose version is unknown", []LocalGo{{"", "auto"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comp := stdlibOf("1.24")
			got := resolveStdlib([]inventory.Component{comp}, tt.locals, readerOf("module m\n\ngo 1.24\n"))
			if got[0].Version != "1.24" || got[0].Dep.StdlibBuild {
				t.Errorf("version = %q, StdlibBuild = %v; want 1.24, false", got[0].Version, got[0].Dep.StdlibBuild)
			}
		})
	}
}

func TestResolveStdlibLeavesOtherComponentsAndTheInputAlone(t *testing.T) {
	dep := stdlibOf("1.24")
	other := stdlibOf("1.24")
	other.Name = "golang.org/x/text"
	runtime := stdlibOf("1.24")
	runtime.Location.Path = "/usr/local/go/VERSION"
	in := []inventory.Component{dep, other, runtime}
	got := resolveStdlib(in, []LocalGo{{"go1.25.0", "auto"}}, readerOf("module m\n\ngo 1.24\n"))
	if got[1].Version != "1.24" || got[2].Version != "1.24" {
		t.Errorf("other components changed: %q, %q", got[1].Version, got[2].Version)
	}
	if in[0].Version != "1.24" || in[0].Dep.StdlibBuild {
		t.Errorf("the input component changed: %q, %v", in[0].Version, in[0].Dep.StdlibBuild)
	}
}

func TestResolveStdlibKeepsTheGoLineWhenGoModCannotBeReadOrParsed(t *testing.T) {
	tests := []struct {
		name string
		read func(string) ([]byte, error)
	}{
		{"a go.mod that cannot be read", func(string) ([]byte, error) { return nil, errors.New("gone") }},
		// A go.mod that the strict parser refuses tells nothing about the Go
		// it needs, so it must not read as "needs nothing" (ruling R50).
		{"a go.mod with an unknown directive", readerOf("module m\n\ngo 1.28.0\n\nunknown 1\n")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveStdlib([]inventory.Component{stdlibOf("1.28.0")}, []LocalGo{{"go1.27.1", "auto"}}, tt.read)
			if got[0].Version != "1.28.0" || got[0].Dep.StdlibBuild {
				t.Errorf("version = %q, StdlibBuild = %v; want 1.28.0, false", got[0].Version, got[0].Dep.StdlibBuild)
			}
		})
	}
}

func TestToolchainSettingFollowsTheGoOrderOfPlaces(t *testing.T) {
	dir := t.TempDir()
	goroot := filepath.Join(dir, "goroot")
	userEnv := filepath.Join(dir, "config", "go", "env")
	for p, body := range map[string]string{
		filepath.Join(goroot, "go.env"): "GOPROXY=https://proxy.golang.org,direct\nGOTOOLCHAIN=local\n",
		userEnv:                         "# set by go env -w\nGOTOOLCHAIN=go1.26.0+auto\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := filepath.Join(dir, "config")
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		name, want string
		env        map[string]string
		cfg, root  string
	}{
		{"the variable wins", "go1.20.0", map[string]string{"GOTOOLCHAIN": "go1.20.0"}, cfg, goroot},
		{"then the user go env file", "go1.26.0+auto", nil, cfg, goroot},
		{"the GOENV file replaces the default place", "go1.26.0+auto", map[string]string{"GOENV": userEnv}, "", goroot},
		{"then the go.env of the GOROOT", "local", nil, filepath.Join(dir, "none"), goroot},
		{"else auto", "auto", nil, filepath.Join(dir, "none"), filepath.Join(dir, "none")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := toolchainSetting(env(tt.env), tt.cfg, tt.root); got != tt.want {
				t.Errorf("toolchainSetting = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestStdlibFollowsTheGoOfTheMacAcrossScans: the stdlib of a go.mod is certain
// at the local Go, and a Go update on the Mac reaches the next scan, because
// the stored match belongs to the component with its new version. The frozen
// feed has GO-2024-2887 for stdlib 1.22.0 up to 1.22.3.
func TestStdlibFollowsTheGoOfTheMacAcrossScans(t *testing.T) {
	dir := resolved(t, t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := codeOptions(t, builtFeed(t, "seq1"), dir)
	for _, local := range []string{"go1.22.1", "go1.22.2"} {
		o.LocalGos = func() []LocalGo { return []LocalGo{{Version: local, Toolchain: "auto"}} }
		var got []string
		for _, f := range mustRun(t, o).Findings {
			if f.Component.Name == "stdlib" {
				got = append(got, f.Component.Version+" "+f.Confidence)
			}
		}
		if want := strings.TrimPrefix(local, "go") + " certain"; len(got) != 1 || got[0] != want {
			t.Errorf("local %s: stdlib findings = %q, want [%s]", local, got, want)
		}
	}
}
