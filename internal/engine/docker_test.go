package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	scalibrfs "github.com/google/osv-scalibr/fs"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
)

// dockerStopped is Options.Docker for a Mac where Docker does not run.
func dockerStopped(context.Context, string) (docker.API, error) {
	return nil, docker.ErrNotRunning
}

// fakeDocker serves images whose file systems are folders on disk.
type fakeDocker struct {
	images []docker.Image
	fs     map[string]string // image ID to folder
}

func (f *fakeDocker) Images(context.Context) ([]docker.Image, error)         { return f.images, nil }
func (f *fakeDocker) Containers(context.Context) ([]docker.Container, error) { return nil, nil }
func (f *fakeDocker) ImageFS(_ context.Context, id string) (scalibrfs.FS, func(), error) {
	return scalibrfs.DirFS(f.fs[id]), func() {}, nil
}

func (f *fakeDocker) connect(context.Context, string) (docker.API, error) { return f, nil }

// writeDebianImage writes the file system of a Debian 12 image with openssl
// 3.0.11-1~deb12u2, which the frozen feed has a record for.
func writeDebianImage(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"etc/os-release":      "ID=debian\nVERSION_ID=\"12\"\n",
		"var/lib/dpkg/status": "Package: openssl\nStatus: install ok installed\nVersion: 3.0.11-1~deb12u2\n",
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDockerAreaCoversImagesAndDockerfilesApart checks ruling R21 for the
// docker area: a stored image finding is known to be fixed only when Docker
// answered and listed the images, and a stored Dockerfile finding only when
// its folder was scanned. A scan while Docker is stopped must keep the image
// findings, and must still clear a fixed Dockerfile.
func TestDockerAreaCoversImagesAndDockerfilesApart(t *testing.T) {
	t1, t2, t3 := testNow, testNow.Add(time.Hour), testNow.Add(2*time.Hour)
	feedDir := builtFeed(t, "seq1")
	isImage := func(f finding.Finding) bool { return f.Component.Kind == inventory.KindImagePackage }
	isBase := func(f finding.Finding) bool { return f.Component.Kind == inventory.KindBaseImage }

	tests := []struct {
		name         string
		middleImages bool // the middle scan has Docker running with no images
		fixFile      bool // the middle scan sees the Dockerfile on a supported tag
		pick         func(finding.Finding) bool
		want         time.Time
	}{
		{"a scan with Docker stopped keeps an image finding", false, false, isImage, t1},
		{"a scan that lists no image clears an image finding", true, false, isImage, t3},
		{"a scan with Docker stopped still clears a fixed Dockerfile", false, true, isBase, t3},
		{"a scan with Docker stopped keeps a Dockerfile finding it saw again", false, false, isBase, t1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := resolved(t, t.TempDir())
			imgDir := filepath.Join(root, "image")
			writeDebianImage(t, imgDir)
			code := filepath.Join(root, "code")
			if err := os.MkdirAll(code, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFrom := func(from string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(code, "Dockerfile"), []byte("FROM "+from+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			running := &fakeDocker{
				images: []docker.Image{{ID: "sha256:deb", Digest: "sha256:d1", Tags: []string{"app:1"}}},
				fs:     map[string]string{"sha256:deb": imgDir},
			}
			empty := &fakeDocker{}

			o := codeOptions(t, feedDir, code)
			o.Areas = []string{AreaDocker}
			scan := func(at time.Time, connect func(context.Context, string) (docker.API, error)) finding.Output {
				t.Helper()
				o.Now = func() time.Time { return at }
				o.Docker = connect
				out, _, err := Run(context.Background(), o)
				if err != nil {
					t.Fatal(err)
				}
				if len(out.Errors) > 0 {
					t.Fatalf("output errors = %q", out.Errors)
				}
				return out
			}

			writeFrom("debian:buster")
			scan(t1, running.connect)
			middle := dockerStopped
			if tc.middleImages {
				middle = empty.connect
			}
			if tc.fixFile {
				writeFrom("debian:12")
			}
			scan(t2, middle)
			writeFrom("debian:buster")
			out := scan(t3, running.connect)

			var got *finding.Finding
			for i, f := range out.Findings {
				if tc.pick(f) {
					got = &out.Findings[i]
				}
			}
			if got == nil {
				t.Fatalf("findings = %v, want one of the picked kind", keysOf(out.Findings))
			}
			if !got.FirstSeen.Equal(tc.want) {
				t.Errorf("%s FirstSeen = %v, want %v", got.Key, got.FirstSeen, tc.want)
			}
		})
	}
}

func TestDockerNotRunningIsListedAndIsNoError(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaDocker}
	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Errors) > 0 {
		t.Errorf("output errors = %q, want none: Docker not running is a normal state", out.Errors)
	}
	var reasons []string
	for _, nc := range out.NotChecked {
		reasons = append(reasons, nc.Reason)
	}
	if strings.Join(reasons, ",") != inventory.ReasonDockerNotRunning {
		t.Errorf("not checked reasons = %v, want only %s", reasons, inventory.ReasonDockerNotRunning)
	}
}
