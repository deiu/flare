package docker

import (
	"os"
	"reflect"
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
