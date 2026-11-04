package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

// writeFakeGo makes a GOROOT folder with a bin/go file and a VERSION file
// under root, and returns the path of the go file.
func writeFakeGo(t *testing.T, root, ver string) string {
	t.Helper()
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "VERSION"), []byte(ver+"\ntime 2026-01-01T00:00:00Z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(bin, "go")
	if err := os.WriteFile(p, []byte("go"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewestGoTakesTheNewestOfAllPlaces(t *testing.T) {
	dir := t.TempDir()
	a := writeFakeGo(t, filepath.Join(dir, "a"), "go1.25.0")
	b := writeFakeGo(t, filepath.Join(dir, "b"), "go1.27.1")
	c := writeFakeGo(t, filepath.Join(dir, "c"), "go1.25.5")
	path, ver, ok := newestGo([]string{a, b, c})
	if !ok || path != b || ver != "go1.27.1" {
		t.Errorf("newestGo = %q, %q, %v; want %q, go1.27.1, true", path, ver, ok, b)
	}
}

func TestGoCandidatesFindsModuleCacheToolchains(t *testing.T) {
	cache := t.TempDir()
	want := writeFakeGo(t, filepath.Join(cache, "golang.org", "toolchain@v0.0.1-go1.25.5.darwin-arm64"), "go1.25.5")
	got := goCandidates(t.TempDir(), cache)
	if !slices.Contains(got, want) {
		t.Errorf("goCandidates = %v, want it to hold %q", got, want)
	}
}

func TestGoModNeedsTakesTheHigherOfGoAndToolchainLines(t *testing.T) {
	tests := []struct{ name, goMod, want string }{
		{"a toolchain line above the go line", "module m\n\ngo 1.25.0\n\ntoolchain go1.25.5\n", "1.25.5"},
		{"a go line alone", "module m\n\ngo 1.24\n", "1.24"},
		{"a go line above the toolchain line", "module m\n\ngo 1.26.0\n\ntoolchain go1.25.5\n", "1.26.0"},
		{"neither line", "module m\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := goModNeeds([]byte(tt.goMod)); got != tt.want || !ok {
				t.Errorf("goModNeeds = %q, %v; want %q, true", got, ok, tt.want)
			}
		})
	}
}

func TestGoCallCheckSkipsAModuleThatNeedsANewerGoThanAnyOnTheMac(t *testing.T) {
	f := &fakeGoCalls{haveGo: true, goVersion: "go1.25.0", called: map[string]bool{"GO-2099-0001": true}}
	useFakeGoCalls(t, f)
	dir := writeGoModule(t, "example.com/vulnlib")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.26.0\n\nrequire example.com/vulnlib v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := mustRun(t, codeOptions(t, builtFeed(t, "seq1"), dir))
	if f.runs != 0 {
		t.Errorf("checks run = %d, want 0", f.runs)
	}
	var reasons []string
	for _, nc := range out.NotChecked {
		if nc.Location == filepath.Join(dir, "go.mod") {
			reasons = append(reasons, nc.Reason)
		}
	}
	if want := []string{inventory.ReasonGoCallCheckFailed}; !slices.Equal(reasons, want) {
		t.Errorf("not checked reasons of the go.mod = %v, want %v", reasons, want)
	}
}
