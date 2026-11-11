package docker

import (
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseComposeReadsImageAndBuild(t *testing.T) {
	tests := []struct {
		name string
		file string
		want []ComposeService
	}{
		{"image only", "image-only.yaml", []ComposeService{{Name: "db", Image: "postgres:16"}}},
		{"build string", "build-string.yaml", []ComposeService{{Name: "web", Build: &ComposeBuild{Context: "./web"}}}},
		{"build long form with target", "build-long-with-target.yaml", []ComposeService{{
			Name: "app", Image: "app:dev",
			Build: &ComposeBuild{Context: "../src", Dockerfile: "docker/Dockerfile.prod", Target: "final"},
		}}},
		// A variable is kept as written, so that it matches nothing (R560).
		{"a variable stays as written", "variable.yaml", []ComposeService{{
			Name: "app", Image: "registry.example/app:${TAG}",
			Build: &ComposeBuild{Context: "${CTX:-.}", Target: "${TARGET}"},
		}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := os.Open("testdata/compose/" + tt.file)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			got, err := ParseCompose(f)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseCompose = %+v, want %+v", got, tt.want)
			}
		})
	}
	t.Run("a file over the size limit is an error", func(t *testing.T) {
		big := "services:\n  a:\n    image: x\n" + strings.Repeat("# padding\n", maxDockerfileSize/10)
		if _, err := ParseCompose(strings.NewReader(big)); err == nil {
			t.Error("a file over the size limit gave no error")
		}
	})
	t.Run("a service of the wrong shape is an error", func(t *testing.T) {
		if _, err := ParseCompose(strings.NewReader("services:\n  a:\n    build: [x]\n")); err == nil {
			t.Error("a build that is a list gave no error")
		}
	})
}

// TestTheWatchNamesMatchEveryNameTheScanReads checks that the app, which
// watches the chosen folders for these names, never misses a Dockerfile or a
// Compose file that the scan reads, and that no glob matches a name that is
// no Dockerfile or Compose file. The globs use only `*`, so that Go's
// path.Match and the fnmatch of macOS agree.
func TestTheWatchNamesMatchEveryNameTheScanReads(t *testing.T) {
	globs := WatchNames()
	for _, g := range globs {
		if strings.ContainsAny(g, `?[]\`) {
			t.Errorf("glob %q holds a character other than `*` that a pattern can mean", g)
		}
	}
	tests := []struct {
		name  string
		reads bool
	}{
		{"Dockerfile", true},
		{"dockerfile", true},
		{"Containerfile", true},
		{"Dockerfile.dev", true},
		{"Dockerfile-api", true},
		{"Containerfile.prod", true},
		{"api.Dockerfile", true},
		{"api.dockerfile", true},
		{"compose.yaml", true},
		{"compose.yml", true},
		{"docker-compose.yaml", true},
		{"docker-compose.yml", true},
		{"compose.override.yaml", true},
		{"docker-compose.prod.yml", true},
		{"compose.dev.yml", true},
		{"docker-compose.prod.yaml", true},
		{"README.md", false},
		{"go.sum", false},
		{"package-lock.json", false},
		{"docker-compose.txt", false},
		{"Dockerfiles", false},
		{"compose.json", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isDockerfile(tt.name) || isComposeFile(tt.name); got != tt.reads {
				t.Fatalf("the scan reads %q = %v, the table says %v", tt.name, got, tt.reads)
			}
			matched := slices.ContainsFunc(globs, func(g string) bool {
				ok, err := path.Match(g, tt.name)
				if err != nil {
					t.Fatalf("glob %q: %v", g, err)
				}
				return ok
			})
			if matched != tt.reads {
				t.Errorf("a glob matches %q = %v, the scan reads it = %v", tt.name, matched, tt.reads)
			}
		})
	}
}
