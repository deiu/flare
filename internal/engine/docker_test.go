package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	scalibrfs "github.com/google/osv-scalibr/fs"

	"github.com/deiu/flare/internal/edb"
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
	images     []docker.Image
	fs         map[string]string // image ID to folder
	containers []docker.Container
	// onRead, when set, runs before each image read; an error fails the read.
	onRead func(ctx context.Context, id string) error
	// onOpen, when set, runs when the scan opens the dpkg database of an
	// image: inside package extraction, after the image read.
	onOpen func()
}

// openHookFS runs onOpen when the dpkg database is opened.
type openHookFS struct {
	scalibrfs.FS
	onOpen func()
}

func (h openHookFS) Open(name string) (fs.File, error) {
	if name == "var/lib/dpkg/status" {
		h.onOpen()
	}
	return h.FS.Open(name)
}

func (f *fakeDocker) Images(context.Context) ([]docker.Image, error) { return f.images, nil }
func (f *fakeDocker) Containers(context.Context) ([]docker.Container, error) {
	return f.containers, nil
}
func (f *fakeDocker) ImageFS(ctx context.Context, id string) (scalibrfs.FS, func(), error) {
	if f.onRead != nil {
		if err := f.onRead(ctx, id); err != nil {
			return nil, nil, err
		}
	}
	if f.onOpen != nil {
		return openHookFS{FS: scalibrfs.DirFS(f.fs[id]), onOpen: f.onOpen}, func() {}, nil
	}
	return scalibrfs.DirFS(f.fs[id]), func() {}, nil
}

func (f *fakeDocker) connect(context.Context, string) (docker.API, error) { return f, nil }

// writeDebianImage writes the file system of a Debian 12 image with openssl
// 3.0.11-1~deb12u2, which the frozen feed has a record for.
func writeDebianImage(t *testing.T, dir string) {
	t.Helper()
	writeImage(t, dir, "ID=debian\nVERSION_ID=\"12\"\n", "openssl", "3.0.11-1~deb12u2")
}

// writeImage writes the file system of a dpkg image with one package.
func writeImage(t *testing.T, dir, osRelease, pkg, version string) {
	t.Helper()
	files := map[string]string{
		"etc/os-release":      osRelease,
		"var/lib/dpkg/status": "Package: " + pkg + "\nStatus: install ok installed\nVersion: " + version + "\n",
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
		middleUbuntu bool // the middle scan has Docker running with only an Ubuntu image
		middleOrphan bool // the middle scan sees the Debian image running with no tag
		fixFile      bool // the middle scan sees the Dockerfile on a supported tag
		pick         func(finding.Finding) bool
		want         time.Time
	}{
		{"a scan with Docker stopped keeps an image finding", false, false, false, false, isImage, t1},
		{"a scan that lists no image clears an image finding", true, false, false, false, isImage, t3},
		// Ubuntu has no shard in the feed. A missing shard of one distro
		// must not stop the findings of another image from clearing (R36).
		{"an image of a distro not in the feed does not keep a removed image's finding", false, true, false, false, isImage, t3},
		// A running container keeps using an image whose tag a newer pull
		// took; its findings may still be true.
		{"a running image that lost its tag keeps its finding", false, false, true, false, isImage, t1},
		{"a scan with Docker stopped still clears a fixed Dockerfile", false, false, false, true, isBase, t3},
		{"a scan with Docker stopped keeps a Dockerfile finding it saw again", false, false, false, false, isBase, t1},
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
			ubuDir := filepath.Join(root, "ubuntu")
			writeImage(t, ubuDir, "ID=ubuntu\nVERSION_ID=\"24.04\"\n", "zlib1g", "1:1.3.dfsg-3.1ubuntu2")
			ubuntu := &fakeDocker{
				images: []docker.Image{{ID: "sha256:ubu", Digest: "sha256:u1", Tags: []string{"tools:1"}}},
				fs:     map[string]string{"sha256:ubu": ubuDir},
			}
			orphan := &fakeDocker{
				images:     []docker.Image{{ID: "sha256:deb", Digest: "sha256:d1"}},
				fs:         map[string]string{"sha256:deb": imgDir},
				containers: []docker.Container{{ImageID: "sha256:deb", State: "running"}},
			}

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
			switch {
			case tc.middleImages:
				middle = empty.connect
			case tc.middleUbuntu:
				middle = ubuntu.connect
			case tc.middleOrphan:
				middle = orphan.connect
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

// TestStaleShardKeepsOnlyTheFindingsOfItsEcosystem checks ruling R36: a stale
// or missing package shard keeps the stored findings of its ecosystem and no
// other; only a stale shard that every finding uses turns coverage off.
func TestStaleShardKeepsOnlyTheFindingsOfItsEcosystem(t *testing.T) {
	const (
		npmKey    = "vuln|npm|lodash|/r:package-lock.json|4.17.20|CVE-2021-23337"
		debianKey = "vuln|Debian:12|openssl|sha256:d1|3.0.11-1~deb12u2|CVE-2024-5535"
	)
	clean := map[string]bool{AreaCode: true, AreaDocker: true}
	dock := dockerCoverage{images: true}
	repo := resolved(t, t.TempDir())
	o := Options{Folders: []string{repo}}
	tests := []struct {
		name            string
		stale           map[string]string
		missing         []string
		wantNil         bool
		wantNPM, wantDb bool // whether each stored finding may be deleted
	}{
		{"a stale npm shard keeps only npm findings", map[string]string{"npm": "hash"}, nil, false, false, true},
		{"a missing Ubuntu shard keeps nothing else", map[string]string{"ubuntu-24.04": "not in the feed"}, []string{"ubuntu-24.04"}, false, true, true},
		{"a missing kev shard covers nothing", map[string]string{"kev": "not in the feed"}, []string{"kev"}, true, false, false},
		{"a missing severity shard covers nothing", map[string]string{"severity": "not in the feed"}, []string{"severity"}, true, false, false},
		{"a stale epss shard covers nothing", map[string]string{"epss": "hash"}, nil, true, false, false},
		{"a stale flare shard covers nothing", map[string]string{"flare-macapp": "hash"}, nil, true, false, false},
		// Without the eol data every end-of-life finding would read as fixed
		// (ruling R36b).
		{"a missing eol shard covers nothing", map[string]string{"eol": "not in the feed"}, []string{"eol"}, true, false, false},
		{"a missing flare shard keeps only its own findings", map[string]string{"flare-macapp": "not in the feed"}, []string{"flare-macapp"}, false, true, true},
		// The apps shard is guidance only: no finding depends on it, so a
		// feed without it, or a failed sync of it, still clears every fixed
		// finding (R508).
		{"a missing apps shard keeps the coverage", map[string]string{"apps": "not in the feed"}, []string{"apps"}, false, true, true},
		{"a stale apps shard keeps the coverage", map[string]string{"apps": "hash"}, nil, false, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := findingCoverage(coverage(o, inventory.ResolveFolders(o.Folders), clean, dock, tc.stale, tc.missing), tc.stale, tc.missing)
			if tc.wantNil {
				if got != nil {
					t.Fatal("coverage is on, want off")
				}
				return
			}
			if got == nil {
				t.Fatal("coverage is off, want on")
			}
			if g := got(npmKey, AreaCode, filepath.Join(repo, "package-lock.json")); g != tc.wantNPM {
				t.Errorf("npm finding covered = %v, want %v", g, tc.wantNPM)
			}
			if g := got(debianKey, AreaDocker, ""); g != tc.wantDb {
				t.Errorf("Debian image finding covered = %v, want %v", g, tc.wantDb)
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

// threeImages returns a fake Docker with three Debian images, a, b and c.
func threeImages(t *testing.T) *fakeDocker {
	t.Helper()
	dir := filepath.Join(resolved(t, t.TempDir()), "image")
	writeDebianImage(t, dir)
	f := &fakeDocker{fs: map[string]string{}}
	for _, id := range []string{"a", "b", "c"} {
		f.images = append(f.images, docker.Image{ID: "sha256:" + id, Digest: "sha256:d" + id, Tags: []string{id + ":1"}})
		f.fs["sha256:"+id] = dir
	}
	return f
}

// TestDockerImageBudgetDependsOnTheScanMode checks ruling R47: a user scan
// reads images for 5 minutes and a background scan for 2; the images not
// reached are scan_budget entries, not error lines.
func TestDockerImageBudgetDependsOnTheScanMode(t *testing.T) {
	tests := []struct {
		name       string
		background bool
		want       []string // the images given scan_budget
	}{
		{"a user scan reads for 5 minutes", false, []string{"c:1"}},
		{"a background scan reads for 2 minutes", true, []string{"b:1", "c:1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := testNow
			old := dockerClock
			t.Cleanup(func() { dockerClock = old })
			dockerClock = func() time.Time { return clock }
			f := threeImages(t)
			// Each read takes 3 minutes of the fake clock.
			f.onRead = func(context.Context, string) error { clock = clock.Add(3 * time.Minute); return nil }
			o := codeOptions(t, builtFeed(t, "seq1"))
			o.Areas = []string{AreaDocker}
			o.Docker = f.connect
			o.Background = tt.background
			out := mustRun(t, o)
			if len(out.Errors) != 0 {
				t.Errorf("Errors = %q, want none", out.Errors)
			}
			var got []string
			for _, nc := range out.NotChecked {
				if nc.Reason == inventory.ReasonScanBudget {
					got = append(got, nc.Name)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("scan_budget entries = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestCancelledScanKeepsTheImagesItRead checks ruling R47: a scan cancelled
// while it reads images stores the images it finished, so the next scan
// takes them from the cache and does not export them again.
func TestCancelledScanKeepsTheImagesItRead(t *testing.T) {
	f := threeImages(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.onRead = func(ctx context.Context, id string) error {
		if id == "sha256:b" {
			cancel()
			return ctx.Err()
		}
		return nil
	}
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaDocker}
	o.Docker = f.connect
	if _, _, err := Run(ctx, o); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", err)
	}

	var read []string
	f.onRead = func(_ context.Context, id string) error { read = append(read, id); return nil }
	mustRun(t, o)
	if want := []string{"sha256:b", "sha256:c"}; !slices.Equal(read, want) {
		t.Errorf("the next scan read %v, want %v: sha256:a was read before the cancel", read, want)
	}
}

// TestImageScanStoppedInsideExtractionKeepsTheStoredImage checks ruling R49
// in the engine: when the budget ends or the scan is cancelled while a new
// digest of an image is read, no input is stored for the cut read, and the
// budget case keeps the image's stored findings.
func TestImageScanStoppedInsideExtractionKeepsTheStoredImage(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancelled %v", cancelled), func(t *testing.T) {
			dir := filepath.Join(resolved(t, t.TempDir()), "image")
			writeDebianImage(t, dir)
			f := &fakeDocker{
				images: []docker.Image{{ID: "sha256:deb", Digest: "sha256:d1", Tags: []string{"app:1"}}},
				fs:     map[string]string{"sha256:deb": dir},
			}
			o := codeOptions(t, builtFeed(t, "seq1"))
			o.Areas = []string{AreaDocker}
			o.Docker = f.connect
			first := mustRun(t, o)
			if len(first.Findings) == 0 {
				t.Fatal("no findings, want the openssl findings")
			}

			// The image is pulled again with a new digest; its read stops
			// inside package extraction.
			f.images[0].Digest = "sha256:d2"
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if cancelled {
				f.onOpen = cancel
			} else {
				old := dockerBudgetUser
				t.Cleanup(func() { dockerBudgetUser = old })
				dockerBudgetUser = 5 * time.Millisecond
				f.onOpen = func() { time.Sleep(20 * time.Millisecond) }
			}
			out, _, err := Run(ctx, o)
			if cancelled != errors.Is(err, context.Canceled) || !cancelled && err != nil {
				t.Fatalf("Run error = %v, want cancelled %v", err, cancelled)
			}
			if !cancelled && len(out.Errors) != 0 {
				t.Errorf("Errors = %q, want none", out.Errors)
			}
			var in inventory.Input
			var seen map[string]time.Time
			if err := withDB(o, func(db *edb.DB) error {
				var err error
				if in, _, err = db.Input(docker.KindImage, "sha256:deb"); err != nil {
					return err
				}
				seen, err = db.FindingsFirstSeen()
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if in.Fingerprint != "sha256:d1" {
				t.Errorf("stored input fingerprint = %q, want the first digest: the cut read must not be stored", in.Fingerprint)
			}
			for _, f := range first.Findings {
				if _, ok := seen[f.Key]; !ok {
					t.Errorf("stored finding %s was deleted by a scan that did not finish reading the image", f.Key)
				}
			}
		})
	}
}
