package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	scalibrfs "github.com/google/osv-scalibr/fs"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/things"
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
		middleAbsent bool // the middle scan finds no Docker on the Mac
		fixFile      bool // the middle scan sees the Dockerfile on a supported tag
		pick         func(finding.Finding) bool
		want         time.Time
	}{
		{"a scan with Docker stopped keeps an image finding", false, false, false, false, false, isImage, t1},
		// That Docker is gone is a guess from the files of the Mac, and no
		// proof that its images are.
		{"a scan that finds no Docker keeps an image finding", false, false, false, true, false, isImage, t1},
		{"a scan that lists no image clears an image finding", true, false, false, false, false, isImage, t3},
		// Ubuntu has no shard in the feed. A missing shard of one distro
		// must not stop the findings of another image from clearing (R36).
		{"an image of a distro not in the feed does not keep a removed image's finding", false, true, false, false, false, isImage, t3},
		// A running container keeps using an image whose tag a newer pull
		// took; its findings may still be true.
		{"a running image that lost its tag keeps its finding", false, false, true, false, false, isImage, t1},
		{"a scan with Docker stopped still clears a fixed Dockerfile", false, false, false, false, true, isBase, t3},
		{"a scan with Docker stopped keeps a Dockerfile finding it saw again", false, false, false, false, false, isBase, t1},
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
			case tc.middleAbsent:
				middle = func(context.Context, string) (docker.API, error) { return nil, docker.ErrNotInstalled }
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
// other; only a stale shard that every finding uses turns coverage off. The
// browser extension shard is not one of those (ruling R710).
func TestStaleShardKeepsOnlyTheFindingsOfItsEcosystem(t *testing.T) {
	const (
		npmKey    = "vuln|npm|lodash|/r:package-lock.json|4.17.20|CVE-2021-23337"
		debianKey = "vuln|Debian:12|openssl|sha256:d1|3.0.11-1~deb12u2|CVE-2024-5535"
		extPath   = "/h/Extensions/" + chromeExtID
		extKey    = "vuln|Flare:browser-extension|testext|" + extPath + "|1.0|CVE-2024-99901"
	)
	clean := map[string]bool{AreaMac: true, AreaCode: true, AreaDocker: true}
	dock := dockerCoverage{images: true}
	repo := resolved(t, t.TempDir())
	o := Options{Folders: []string{repo}}
	tests := []struct {
		name                     string
		stale                    map[string]string
		missing                  []string
		wantNil                  bool
		wantNPM, wantDb, wantExt bool // whether each stored finding may be deleted
	}{
		{"a stale npm shard keeps only npm findings", map[string]string{"npm": "hash"}, nil, false, false, true, true},
		{"a missing Ubuntu shard keeps nothing else", map[string]string{"ubuntu-24.04": "not in the feed"}, []string{"ubuntu-24.04"}, false, true, true, true},
		{"a missing kev shard covers nothing", map[string]string{"kev": "not in the feed"}, []string{"kev"}, true, false, false, false},
		{"a missing severity shard covers nothing", map[string]string{"severity": "not in the feed"}, []string{"severity"}, true, false, false, false},
		{"a stale epss shard covers nothing", map[string]string{"epss": "hash"}, nil, true, false, false, false},
		{"a stale flare shard covers nothing", map[string]string{"flare-macapp": "hash"}, nil, true, false, false, false},
		// Without the eol data every end-of-life finding would read as fixed
		// (ruling R36b).
		{"a missing eol shard covers nothing", map[string]string{"eol": "not in the feed"}, []string{"eol"}, true, false, false, false},
		{"a missing flare shard keeps only its own findings", map[string]string{"flare-macapp": "not in the feed"}, []string{"flare-macapp"}, false, true, true, true},
		// Only the findings of browser extensions read their shard, so a
		// stale one keeps only them, as a stale package shard does. A scan
		// needs it as soon as the Mac has a browser extension, also when the
		// database never held it (ruling R710).
		{"a stale browser extension shard keeps only its own findings", map[string]string{"flare-browser-extension": "hash"}, nil, false, true, true, false},
		// The apps shard is guidance only: no finding depends on it, so a
		// feed without it, or a failed sync of it, still clears every fixed
		// finding (R508).
		{"a missing apps shard keeps the coverage", map[string]string{"apps": "not in the feed"}, []string{"apps"}, false, true, true, true},
		{"a stale apps shard keeps the coverage", map[string]string{"apps": "hash"}, nil, false, true, true, true},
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
			if g := got(extKey, AreaMac, extPath); g != tc.wantExt {
				t.Errorf("browser extension finding covered = %v, want %v", g, tc.wantExt)
			}
		})
	}
}

func TestDockerOffIsNoErrorAndIsListedOnlyWhenInstalled(t *testing.T) {
	feed := builtFeed(t, "seq1")
	tests := []struct {
		name    string
		connect error
		want    string // the not checked reasons, joined
	}{
		{"not running", docker.ErrNotRunning, inventory.ReasonDockerNotRunning},
		// A Mac with no Docker has no image to check, and the line would ask
		// the person to start a Docker that is not there.
		{"not installed", docker.ErrNotInstalled, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := codeOptions(t, feed)
			o.Areas = []string{AreaDocker}
			o.Docker = func(context.Context, string) (docker.API, error) { return nil, tt.connect }
			out, _, err := Run(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Errors) > 0 {
				t.Errorf("output errors = %q, want none: Docker off is a normal state", out.Errors)
			}
			var reasons []string
			for _, nc := range out.NotChecked {
				reasons = append(reasons, nc.Reason)
			}
			if got := strings.Join(reasons, ","); got != tt.want {
				t.Errorf("not checked reasons = %q, want %q", got, tt.want)
			}
			// The app reads the field to leave Docker out of what Flare
			// checked.
			if want := tt.connect == docker.ErrNotInstalled; out.DockerNotInstalled != want {
				t.Errorf("docker_not_installed = %v, want %v", out.DockerNotInstalled, want)
			}
		})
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

// alpineImage writes the Alpine image of writeAlpineImage to a temp folder:
// its musl finding is certain, in KEV and has a fix, so it alerts when the
// image is used.
func alpineImage(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(resolved(t, t.TempDir()), "alpine")
	writeAlpineImage(t, dir)
	return dir
}

// workerDocker is a fake Docker with the pulled Alpine image worker:1 and
// the given containers.
func workerDocker(dir string, containers ...docker.Container) *fakeDocker {
	return &fakeDocker{
		images:     []docker.Image{{ID: "sha256:w", Digest: "sha256:dw", Digests: []string{"worker@sha256:dw"}, Tags: []string{"worker:1"}}},
		fs:         map[string]string{"sha256:w": dir},
		containers: containers,
	}
}

// ownerDockerOptions gives the options of a docker area scan of the owner's
// stored folders: the scan that stores the use of files, and whose folders
// the proof that nothing uses an image reads (R574). A scan given folders
// with none stored is a scan of other folders.
func ownerDockerOptions(t *testing.T, folders ...string) Options {
	t.Helper()
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaDocker}
	if len(folders) > 0 {
		if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: folders}) }); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

// muslFinding returns the musl finding of the Alpine image.
func muslFinding(t *testing.T, out finding.Output) finding.Finding {
	t.Helper()
	for _, f := range out.Findings {
		if f.Component.Name == "musl" {
			return f
		}
	}
	t.Fatalf("findings = %v, want the musl finding", keysOf(out.Findings))
	return finding.Finding{}
}

// writeFile writes a file and the folders above it.
func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// shut takes away the read access to a folder for the rest of the test.
func shut(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

// TestAnUnusedImageNeverAlertsUntilAContainerUsesIt is Review Focus 2: an
// image that nothing uses has a certain KEV finding with a fix, and it stays
// in the list with no notification and no summary item. When a container of
// the image exists, also a stopped one, the next recording scan alerts once.
// The second scan reuses the stored match of the image, because the use is
// not part of the component's identity, so the tier must come from the use
// of now and not from the stored finding.
func TestAnUnusedImageNeverAlertsUntilAContainerUsesIt(t *testing.T) {
	d := workerDocker(alpineImage(t))
	o := codeOptions(t, builtFeed(t, "seq1"))
	// A whole scan of the Mac saves the output that the summary reads. It
	// reads the owner's folder, whose Dockerfile does not use the image:
	// with no chosen folder nothing proves the image unused.
	o.Areas, o.NoNotifyState = nil, false
	a := filepath.Join(resolved(t, t.TempDir()), "a")
	writeFile(t, filepath.Join(a, "Dockerfile"), "FROM debian:12\n")
	if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: []string{a}}) }); err != nil {
		t.Fatal(err)
	}
	o.Docker = (&fakeDocker{}).connect
	// The first scan never alerts (R69), so the test starts after it.
	mustRun(t, o)

	o.Docker = d.connect
	o.Now = func() time.Time { return testNow.Add(time.Hour) }
	out := mustRun(t, o)
	f := muslFinding(t, out)
	if f.Tier != finding.List {
		t.Errorf("tier of the unused image = %q, want %q", f.Tier, finding.List)
	}
	if len(out.Notifications) != 0 {
		t.Errorf("notifications = %+v, want none for an image that nothing uses", out.Notifications)
	}
	s, err := Summary(o, false, testNow.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range s.New {
		if slices.Contains(n.FindingKeys, f.Key) {
			t.Errorf("the summary names the unused image: %+v", n)
		}
	}

	d.containers = []docker.Container{{Name: "worker", State: "exited", ImageRef: "worker:1", ImageID: "sha256:w"}}
	o.Now = func() time.Time { return testNow.Add(3 * time.Hour) }
	out, stats, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	// No component is matched again, so the tier rose on the stored match.
	if stats.Reused == 0 || stats.Matched != 0 {
		t.Errorf("stats = %+v, want the stored match of the image reused and nothing matched again", stats)
	}
	if got := muslFinding(t, out); got.Tier != finding.Notify {
		t.Errorf("tier of the image with a container = %q, want %q", got.Tier, finding.Notify)
	}
	if len(out.Notifications) != 1 || !slices.Contains(out.Notifications[0].FindingKeys, f.Key) {
		t.Errorf("notifications = %+v, want one for the musl finding", out.Notifications)
	}
}

// TestAnImageThatAFileFlareDidNotReadMayUseKeepsItsUrgency checks the one
// rule of the proof that nothing uses an image (R556, R573 and R574): an
// image is unused only when this scan read, and understood, every file in
// the chosen folders that could use it. Each row leaves one such file unread
// or not understood, so the KEV flaw of the image keeps its tier. A row with
// a change scans twice: its first scan reads every file and proves the image
// unused, and the change after it breaks the proof, because a stored row of
// the folder never vouches for a file that only the later scan met.
func TestAnImageThatAFileFlareDidNotReadMayUseKeepsItsUrgency(t *testing.T) {
	tests := []struct {
		name   string
		files  map[string]string // relative to the root
		chosen []string          // relative to the root
		change func(t *testing.T, root string)
		want   string
	}{
		{"every file read and understood, and none uses the image",
			map[string]string{"a/Dockerfile": "FROM debian:12\n"}, []string{"a"}, nil, finding.List},
		{"a FROM line whose tag is a variable",
			map[string]string{"a/Dockerfile": "ARG V=1\nFROM worker:${V}\n"}, []string{"a"}, nil, finding.Notify},
		{"no chosen code folder", nil, nil, nil, finding.Notify},
		{"a Dockerfile in a folder that the walk skips",
			map[string]string{"a/Dockerfile": "FROM debian:12\n", "a/build/package/Dockerfile": "FROM worker:1\n"}, []string{"a"}, nil, finding.Notify},
		{"a Containerfile",
			map[string]string{"a/Containerfile": "FROM worker:1\n"}, []string{"a"}, nil, finding.Notify},
		{"a new file that Flare cannot read, after a clean read",
			map[string]string{"a/Dockerfile": "FROM debian:12\n"}, []string{"a"},
			func(t *testing.T, root string) {
				writeFile(t, filepath.Join(root, "a", "svc", "Dockerfile"), "ARG BASE=worker:1\nFROM ${BASE}\n")
			}, finding.Notify},
		{"a chosen folder that cannot be read, after a clean read",
			map[string]string{"a/Dockerfile": "FROM debian:12\n", "b/Dockerfile": "FROM debian:12\n"}, []string{"a", "b"},
			func(t *testing.T, root string) { shut(t, filepath.Join(root, "b")) }, finding.Notify},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := resolved(t, t.TempDir())
			for name, body := range tc.files {
				writeFile(t, filepath.Join(root, name), body)
			}
			var chosen []string
			for _, c := range tc.chosen {
				chosen = append(chosen, filepath.Join(root, c))
			}
			o := ownerDockerOptions(t, chosen...)
			o.Docker = workerDocker(alpineImage(t)).connect
			if tc.change != nil {
				if f := muslFinding(t, mustRun(t, o)); f.Tier != finding.List {
					t.Fatalf("tier before the change = %q, want %q: the first scan reads every file", f.Tier, finding.List)
				}
				tc.change(t, root)
				o.Now = func() time.Time { return testNow.Add(time.Hour) }
			}
			if f := muslFinding(t, mustRun(t, o)); f.Tier != tc.want {
				t.Errorf("tier = %q, want %q", f.Tier, tc.want)
			}
		})
	}
}

// TestAScanOfOtherFoldersKeepsTheOwnersUseOfFiles checks the --folders
// branch of R574: a scan given other folders stores no use of files and
// keeps the owner's rows. It did not read the owner's folders, so it proves
// no image unused (this narrows R573), and the next scan of the owner's
// folders proves it again from its own walk, with no done row between.
func TestAScanOfOtherFoldersKeepsTheOwnersUseOfFiles(t *testing.T) {
	root := resolved(t, t.TempDir())
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	writeFile(t, filepath.Join(a, "Dockerfile"), "FROM debian:12\n")
	writeFile(t, filepath.Join(b, "Dockerfile"), "FROM debian:12\n")
	o := ownerDockerOptions(t, a)
	o.Docker = workerDocker(alpineImage(t)).connect
	if f := muslFinding(t, mustRun(t, o)); f.Tier != finding.List {
		t.Fatalf("tier after the owner's scan = %q, want %q", f.Tier, finding.List)
	}

	other := o
	other.Folders = []string{b}
	other.Now = func() time.Time { return testNow.Add(time.Hour) }
	out := mustRun(t, other)
	if f := muslFinding(t, out); f.Tier != finding.Notify {
		t.Errorf("tier in a scan of other folders = %q, want %q: it did not read the owner's folder", f.Tier, finding.Notify)
	}
	if _, done, _ := outThings(t, out); len(done) != 0 {
		t.Errorf("done = %+v, want none after a scan of other folders", done)
	}
	var paths []string
	if err := withDB(o, func(db *edb.DB) error {
		rows, err := db.DockerFiles()
		for _, r := range rows {
			paths = append(paths, r.Path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(a, "Dockerfile")}; !slices.Equal(paths, want) {
		t.Errorf("docker_files rows = %q, want only the owner's %q", paths, want)
	}

	o.Now = func() time.Time { return testNow.Add(2 * time.Hour) }
	out = mustRun(t, o)
	if f := muslFinding(t, out); f.Tier != finding.List {
		t.Errorf("tier in the next owner's scan = %q, want %q", f.Tier, finding.List)
	}
	if _, done, _ := outThings(t, out); len(done) != 0 {
		t.Errorf("done = %+v, want none when the owner's scan proves the image unused again", done)
	}
}

// TestAFileInASkippedFolderLetsTheReadFilesReplaceTheirRows checks that a
// Dockerfile under a folder that the walk skips by name blocks only the
// proof: the files that the walk read are understood in full, so their rows
// are replaced, and a FROM line that changes or goes no longer counts as a
// use. Else the old use would stay for as long as the skipped file exists.
func TestAFileInASkippedFolderLetsTheReadFilesReplaceTheirRows(t *testing.T) {
	root := resolved(t, t.TempDir())
	a := filepath.Join(root, "a")
	writeFile(t, filepath.Join(a, "Dockerfile"), "FROM worker:1\n")
	writeFile(t, filepath.Join(a, "vendor", "x", "Dockerfile"), "FROM other:1\n")
	o := ownerDockerOptions(t, a)
	o.Docker = workerDocker(alpineImage(t)).connect
	if u := muslFinding(t, mustRun(t, o)).Component.Docker; u == nil || len(u.Froms) != 1 {
		t.Fatalf("docker use = %+v, want the FROM line of a/Dockerfile", u)
	}
	writeFile(t, filepath.Join(a, "Dockerfile"), "FROM debian:12\n")
	o.Now = func() time.Time { return testNow.Add(time.Hour) }
	f := muslFinding(t, mustRun(t, o))
	if f.Tier != finding.Notify {
		t.Errorf("tier = %q, want %q: the skipped Dockerfile blocks the proof", f.Tier, finding.Notify)
	}
	if u := f.Component.Docker; u != nil && len(u.Froms) != 0 {
		t.Errorf("froms = %+v, want none: the FROM line that used the image changed", u.Froms)
	}
}

// TestAFolderWithABrokenDockerfileKeepsItsStoredUse checks R573: a folder
// that a scan cannot read in full keeps the use that an earlier scan read
// there, also in a file that the scan read again, because the part that it
// could not read may be the use. Such a folder also blocks the proof that
// nothing uses an image, so the tier holds in any case; the stored use is
// what still ties the image to the file that uses it.
func TestAFolderWithABrokenDockerfileKeepsItsStoredUse(t *testing.T) {
	tests := []struct {
		name   string
		files  map[string]string // relative to the root
		chosen []string          // relative to the root
		change func(t *testing.T, root string)
	}{
		{
			"a Dockerfile grows over the size limit",
			map[string]string{"a/Dockerfile": "FROM worker:1\n", "a/Dockerfile.dev": "FROM debian:12\n"},
			[]string{"a"},
			func(t *testing.T, root string) {
				writeFile(t, filepath.Join(root, "a", "Dockerfile"), "FROM worker:1\n"+strings.Repeat("# padding\n", 1<<17))
			},
		},
		{
			"a Compose image becomes a variable",
			map[string]string{"a/compose.yaml": "services:\n  w:\n    image: worker:1\n"},
			[]string{"a"},
			func(t *testing.T, root string) {
				writeFile(t, filepath.Join(root, "a", "compose.yaml"), "services:\n  w:\n    image: ${TAG}\n")
			},
		},
		{
			"a chosen folder inside another cannot be read",
			map[string]string{"a/Dockerfile": "FROM debian:12\n", "a/b/Dockerfile": "FROM worker:1\n"},
			[]string{"a", "a/b"},
			func(t *testing.T, root string) { shut(t, filepath.Join(root, "a", "b")) },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := resolved(t, t.TempDir())
			for name, body := range tc.files {
				writeFile(t, filepath.Join(root, name), body)
			}
			var chosen []string
			for _, c := range tc.chosen {
				chosen = append(chosen, filepath.Join(root, c))
			}
			o := ownerDockerOptions(t, chosen...)
			o.Docker = workerDocker(alpineImage(t)).connect
			if f := muslFinding(t, mustRun(t, o)); f.Tier != finding.Notify {
				t.Fatalf("tier of the used image = %q, want %q", f.Tier, finding.Notify)
			}
			tc.change(t, root)
			f := muslFinding(t, mustRun(t, o))
			if f.Tier != finding.Notify {
				t.Errorf("tier = %q, want %q", f.Tier, finding.Notify)
			}
			if u := f.Component.Docker; u == nil || len(u.Froms)+len(u.Compose) == 0 {
				t.Errorf("docker use = %+v, want the stored use of the file", u)
			}
		})
	}
}

// TestAnImageWhoseFilesWereNeverReadCountsAsUsed checks R556 and R574: a
// chosen folder that no scan has read could hold a file that uses the
// image, so the image counts as used; a cloud folder that the walk does not
// enter is no chosen folder, so it does not block the proof.
func TestAnImageWhoseFilesWereNeverReadCountsAsUsed(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, o *Options) []string // returns the chosen folders
		want  string
	}{
		{"a chosen folder that no scan ever read", func(t *testing.T, o *Options) []string {
			root := resolved(t, t.TempDir())
			a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
			writeFile(t, filepath.Join(a, "Dockerfile"), "FROM debian:12\n")
			writeFile(t, filepath.Join(b, "Dockerfile"), "FROM debian:12\n")
			shut(t, a)
			return []string{a, b}
		}, finding.Notify},
		{"a cloud folder that the walk does not enter does not block the proof", func(t *testing.T, o *Options) []string {
			writeFile(t, filepath.Join(o.Home, "Library", "Mobile Documents", "com~apple~CloudDocs", "notes.txt"), "x")
			writeFile(t, filepath.Join(o.Home, "code", "Dockerfile"), "FROM debian:12\n")
			return []string{o.Home}
		}, finding.List},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := ownerDockerOptions(t)
			if err := withDB(o, func(db *edb.DB) error {
				return db.SaveSettings(edb.Settings{Folders: tc.setup(t, &o)})
			}); err != nil {
				t.Fatal(err)
			}
			o.Docker = workerDocker(alpineImage(t)).connect
			if f := muslFinding(t, mustRun(t, o)); f.Tier != tc.want {
				t.Errorf("tier = %q, want %q", f.Tier, tc.want)
			}
		})
	}
}

// TestNoLabelTextReachesTheOutput checks R561: the source label of a built
// image may pick a repo that Flare found, but its text never reaches the
// output.
func TestNoLabelTextReachesTheOutput(t *testing.T) {
	const marker = "flare-label-marker-7f3a"
	d := &fakeDocker{
		images: []docker.Image{{ID: "sha256:b", Tags: []string{"app:dev"}, Source: "https://github.com/" + marker + "/app"}},
		fs:     map[string]string{"sha256:b": alpineImage(t)},
	}
	o := ownerDockerOptions(t)
	o.Docker = d.connect
	out := mustRun(t, o)
	if f := muslFinding(t, out); f.Component.Docker == nil || !f.Component.Docker.Built {
		t.Fatalf("docker use = %+v, want the use of a built image", f.Component.Docker)
	}
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), marker) {
		t.Error("the output holds the text of the image label")
	}
}

// TestAFromLineOfAnImageThatIsNotPulledIsNotChecked checks R565: a FROM line
// whose image is not on this Mac is listed as not checked, but only when
// Docker answered, because with Docker off Flare cannot tell.
func TestAFromLineOfAnImageThatIsNotPulledIsNotChecked(t *testing.T) {
	a := filepath.Join(resolved(t, t.TempDir()), "a")
	dockerfile := filepath.Join(a, "Dockerfile")
	writeFile(t, dockerfile, "FROM redis:7\n")
	want := inventory.NotChecked{Kind: inventory.KindBaseImage, Name: "redis:7", Location: dockerfile, Reason: inventory.ReasonImageNotPulled}
	for _, tc := range []struct {
		name    string
		connect func(context.Context, string) (docker.API, error)
		want    bool
	}{
		{"Docker answered", (&fakeDocker{}).connect, true},
		{"Docker stopped", dockerStopped, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := ownerDockerOptions(t, a)
			o.Docker = tc.connect
			out := mustRun(t, o)
			if got := slices.Contains(out.NotChecked, want); got != tc.want {
				t.Errorf("not checked = %+v, want the image_not_pulled entry %v", out.NotChecked, tc.want)
			}
		})
	}
}

// writeDebianPackages writes the file system of a Debian 12 image whose dpkg
// database holds each package: openssl 3.0.11-1~deb12u2, which the frozen
// feed has two fixed flaws for, and glibc, the source of libc6, which it has
// one flaw with no fix for.
func writeDebianPackages(t *testing.T, dir string, glibc bool) {
	t.Helper()
	status := "Package: openssl\nStatus: install ok installed\nVersion: 3.0.11-1~deb12u2\n"
	if glibc {
		status += "\nPackage: libc6\nSource: glibc\nStatus: install ok installed\nVersion: 2.36-9+deb12u4\n"
	}
	writeFile(t, filepath.Join(dir, "etc", "os-release"), "ID=debian\nVERSION_ID=\"12\"\n")
	writeFile(t, filepath.Join(dir, "var", "lib", "dpkg", "status"), status)
}

// dockerImage is one image of a fake Docker: its tag, the folder of its file
// system, and a registry digest of its name, so that a pull ref is proven
// (R575).
func dockerImage(tag, dir string) (docker.Image, string) {
	name, _, _ := strings.Cut(tag, ":")
	id := "sha256:" + name
	return docker.Image{ID: id, Digest: "sha256:d" + name, Digests: []string{name + "@sha256:d" + name}, Tags: []string{tag}}, dir
}

// groupMac is a Mac with one entry in most sections of the Docker group: a
// repo whose Dockerfile builds on node:16-alpine (end of life, not pulled)
// in a build stage and ships worker:1 (musl, in KEV), and whose Compose file
// names db:1 (openssl, and glibc with no fix); a running container api of
// web:1 (musl too); and old:1 and spare:1 (openssl), which nothing uses, so
// the one unused entry holds the flaws of two images. The scans are
// whole scans of the owner's folders, after a first scan, so they alert and
// save their output.
func groupMac(t *testing.T) (Options, string, *fakeDocker) {
	t.Helper()
	root := resolved(t, t.TempDir())
	repo := filepath.Join(root, "app")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "Dockerfile"), "FROM node:16-alpine AS build\nRUN true\n\nFROM worker:1\nCOPY --from=build /a /a\n")
	writeFile(t, filepath.Join(repo, "compose.yaml"), "services:\n  db:\n    image: db:1\n")
	d := &fakeDocker{fs: map[string]string{}}
	add := func(tag string, write func(dir string)) {
		dir := filepath.Join(root, "images", tag)
		write(dir)
		img, dir := dockerImage(tag, dir)
		d.images = append(d.images, img)
		d.fs[img.ID] = dir
	}
	add("worker:1", func(dir string) { writeAlpineImage(t, dir) })
	add("web:1", func(dir string) { writeAlpineImage(t, dir) })
	add("db:1", func(dir string) { writeDebianPackages(t, dir, true) })
	add("old:1", func(dir string) { writeDebianPackages(t, dir, false) })
	add("spare:1", func(dir string) { writeDebianPackages(t, dir, false) })
	d.containers = []docker.Container{{Name: "api", State: "running", ImageRef: "web:1", ImageID: "sha256:web"}}
	o := tomorrowOptions(t, repo)
	o.Docker = d.connect
	return o, repo, d
}

// outGroup reads the things of an output as the app does: the top level,
// with the Docker group in one thing.
func outGroup(t *testing.T, out finding.Output) ([]things.Thing, *things.Thing) {
	t.Helper()
	var list []things.Thing
	if err := json.Unmarshal(out.Things, &list); err != nil {
		t.Fatal(err)
	}
	var group *things.Thing
	for i := range list {
		if list[i].Kind == things.KindDocker {
			if group != nil {
				t.Fatalf("things hold two Docker groups: %s", out.Things)
			}
			group = &list[i]
		}
	}
	return list, group
}

// entryWithID returns the thing of the list with the ID.
func entryWithID(t *testing.T, list []things.Thing, id string) things.Thing {
	t.Helper()
	for _, th := range list {
		if th.ID == id {
			return th
		}
	}
	t.Fatalf("no entry %s in %v", id, thingIDs(list))
	return things.Thing{}
}

// thingIDs gives the IDs of the things, in order.
func thingIDs(list []things.Thing) []string {
	out := []string{}
	for _, th := range list {
		out = append(out, th.ID)
	}
	return out
}

func TestTheDockerGroupIsOneThingInTheOutput(t *testing.T) {
	o, repo, _ := groupMac(t)
	dockerfile := filepath.Join(repo, "Dockerfile")
	out := scanAt(t, o, 1, false)
	list, group := outGroup(t, out)
	if group == nil {
		t.Fatalf("things = %v, want the Docker group", thingIDs(list))
	}
	for _, th := range list {
		if th.Kind == things.KindDockerEntry || th.Kind == things.KindRepo || strings.HasPrefix(th.ID, "image|") {
			t.Errorf("top-level thing %s of kind %s, want only the group to hold Docker things", th.ID, th.Kind)
		}
	}
	if group.ID != things.GroupID || group.Name != "Docker images" || group.When != things.Today {
		t.Errorf("group = %s %q %s, want docker \"Docker images\" today", group.ID, group.Name, group.When)
	}

	g := group.Docker
	pull := "docker|from|" + dockerfile + "|1|worker|pull"
	tag := "docker|from|" + dockerfile + "|build|node|tag"
	if len(g.Repos) != 1 || g.Repos[0].Location != repo {
		t.Fatalf("repos = %+v, want the one repo %s", g.Repos, repo)
	}
	var lines [][]string
	for _, l := range g.Repos[0].Lines {
		lines = append(lines, append([]string{l.Ref, l.Stage}, thingIDs(l.Entries)...))
	}
	if want := [][]string{{"worker:1", inventory.StageShipped, pull}, {"node:16-alpine", inventory.StageBuild, tag}}; !reflect.DeepEqual(lines, want) {
		t.Errorf("FROM lines = %v, want %v", lines, want)
	}
	sections := map[string][]string{
		"containers": thingIDs(g.Containers), "no fix": thingIDs(g.NoFix), "unused": thingIDs(g.Unused),
	}
	wantSections := map[string][]string{
		"containers": {"docker|containers|web:1", "docker|compose|db:1"},
		"no fix":     {"docker|no_fix|Debian|glibc"},
		"unused":     {"docker|unused"},
	}
	if !reflect.DeepEqual(sections, wantSections) {
		t.Errorf("sections = %v, want %v", sections, wantSections)
	}
	wantFrom := []things.DockerFrom{{Dockerfile: dockerfile, Ref: "node:16-alpine", Repo: repo, Command: "docker pull 'node:16-alpine'"}}
	if !reflect.DeepEqual(g.NotChecked, wantFrom) || g.DockerOff {
		t.Errorf("not checked = %+v, docker off %v; want %+v with Docker on", g.NotChecked, g.DockerOff, wantFrom)
	}
	if g.Summary.Running != 1 || g.Summary.Dockerfiles != 1 || g.Summary.Repos != 1 || g.Summary.UnusedImages != 2 {
		t.Errorf("summary = %+v", g.Summary)
	}

	// The progress counts each Today entry, not the one group row.
	entries := things.Flatten(list)
	_, _, progress := outThings(t, out)
	today := map[string]int{}
	for _, e := range entries {
		if e.When == things.Today {
			today[e.Place]++
		}
	}
	if today[things.PlaceCode] == 0 || today[things.PlaceMac] == 0 {
		t.Fatalf("Today entries by place = %v, want one in each place", today)
	}
	for place, n := range today {
		if progress[place].Left != n {
			t.Errorf("progress of %s = %+v, want %d left: one for each Today entry", place, progress[place], n)
		}
	}

	// One action group for each entry, with the keys of the entry.
	byKeys := map[string]int{}
	for _, a := range out.Actions {
		byKeys[strings.Join(a.FindingKeys, " ")]++
	}
	for _, e := range entries {
		if n := byKeys[strings.Join(e.FindingKeys, " ")]; n != 1 {
			t.Errorf("entry %s has %d action groups, want 1", e.ID, n)
		}
	}
	if len(out.Actions) != len(entries) {
		t.Errorf("actions = %d, want %d, one for each entry", len(out.Actions), len(entries))
	}
}

// TestDockerOffKeepsTheImageEntriesAndRecordsNoDone is Review Focus 1: when
// Docker stops after a scan that saw containers, the image entries keep their
// stored bodies as not checked, the FROM tag entry is built again from the
// Dockerfile, nothing is done, and when Docker answers again no done row and
// no new alert comes.
func TestDockerOffKeepsTheImageEntriesAndRecordsNoDone(t *testing.T) {
	o, repo, d := groupMac(t)
	first := scanAt(t, o, 1, false)
	_, group := outGroup(t, first)
	if group == nil {
		t.Fatal("no Docker group in the first scan")
	}
	var imageKeys []string
	for _, f := range first.Findings {
		if f.Component.Kind == inventory.KindImagePackage {
			imageKeys = append(imageKeys, f.Key)
		}
	}
	if len(alertKeys(first, imageKeys...)) == 0 {
		t.Fatalf("notifications = %+v, want the first scan with Docker to alert", first.Notifications)
	}

	o.Docker = dockerStopped
	off := scanAt(t, o, 2, false)
	list, offGroup := outGroup(t, off)
	if offGroup == nil || !offGroup.Docker.DockerOff || len(offGroup.Docker.NotChecked) != 0 {
		t.Fatalf("group = %+v, want it with Docker off and no FROM line as not pulled", offGroup)
	}
	// The tag entry is made again from the Dockerfile, which the scan reads
	// with Docker off; every other entry is kept from the first scan.
	tag := "docker|from|" + filepath.Join(repo, "Dockerfile") + "|build|node|tag"
	for _, e := range things.Flatten(list) {
		if e.ID == tag {
			if e.NotChecked == inventory.ReasonDockerNotRunning || !slices.ContainsFunc(off.Findings, func(f finding.Finding) bool { return slices.Contains(e.FindingKeys, f.Key) }) {
				t.Errorf("tag entry = %+v, want it made again from the Dockerfile", e)
			}
			continue
		}
		if e.NotChecked != inventory.ReasonDockerNotRunning {
			t.Errorf("entry %s not checked = %q, want %q", e.ID, e.NotChecked, inventory.ReasonDockerNotRunning)
		}
	}
	pull := entryWithID(t, things.Flatten(list), "docker|from|"+filepath.Join(repo, "Dockerfile")+"|1|worker|pull")
	if pull.Place != things.PlaceCode || pull.Location != filepath.Join(repo, "Dockerfile") {
		t.Errorf("kept pull entry = %s %s, want it in the code place at its Dockerfile", pull.Place, pull.Location)
	}
	if got, want := sorted(thingIDs(things.Flatten(list))), sorted(thingIDs(things.Flatten([]things.Thing{*group}))); !slices.Equal(got, want) {
		t.Errorf("entries with Docker off = %v, want the entries of the first scan %v", got, want)
	}
	if _, done, _ := outThings(t, off); len(done) != 0 {
		t.Errorf("done = %+v, want none while Docker is off", done)
	}

	o.Docker = d.connect
	back := scanAt(t, o, 3, false)
	if _, done, _ := outThings(t, back); len(done) != 0 {
		t.Errorf("done = %+v, want none when Docker answers again", done)
	}
	if got := alertKeys(back, imageKeys...); len(got) != 0 {
		t.Errorf("alerts = %v, want no new alert when Docker answers again", got)
	}
	if _, rows := thingState(t, o); len(rows) != 0 {
		t.Errorf("done rows = %+v, want none", rows)
	}
}

// TestAFixedFromLineIsDoneBesideALineThatCannotBeChecked checks the
// controller ruling on Task 8: the FROM worker:1 line has no end-of-life
// product, so Flare cannot check it, and that keeps from done only the
// entries of its own stage. A fixed line of another stage is done, and a
// line changed to one that Flare cannot check keeps its entry, on the side
// of doubt.
func TestAFixedFromLineIsDoneBesideALineThatCannotBeChecked(t *testing.T) {
	unknown := func(out finding.Output, dockerfile string) bool {
		return slices.ContainsFunc(out.NotChecked, func(e inventory.NotChecked) bool {
			return e.Name == "worker" && e.Location == dockerfile && e.Reason == inventory.ReasonEOLProductUnknown && e.Stage == "1"
		})
	}
	for _, tc := range []struct {
		name, line string
		done       bool
	}{
		{"a line moved to a supported tag is done", "FROM node:22-alpine AS build", true},
		{"a line moved to an image that Flare cannot check is kept", "FROM mytool:1 AS build", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, repo, _ := groupMac(t)
			dockerfile := filepath.Join(repo, "Dockerfile")
			tag := "docker|from|" + dockerfile + "|build|node|tag"
			first := scanAt(t, o, 1, false)
			list, _, _ := outThings(t, first)
			if e := entryWithID(t, list, tag); e.NotChecked != "" || !unknown(first, dockerfile) {
				t.Fatalf("tag entry = %+v, not checked %+v; want it checked next to the worker:1 line", e, first.NotChecked)
			}

			writeFile(t, dockerfile, tc.line+"\nRUN true\n\nFROM worker:1\nCOPY --from=build /a /a\n")
			out := scanAt(t, o, 2, false)
			if !unknown(out, dockerfile) {
				t.Errorf("not checked = %+v, want the worker:1 line still not checked", out.NotChecked)
			}
			list, done, _ := outThings(t, out)
			isDone := slices.ContainsFunc(done, func(d things.Done) bool { return d.ID == tag })
			if isDone != tc.done {
				t.Errorf("done = %+v, want %s done %v", done, tag, tc.done)
			}
			if !tc.done {
				if e := entryWithID(t, list, tag); e.NotChecked != inventory.ReasonEOLProductUnknown {
					t.Errorf("tag entry = %+v, want it kept as not checked", e)
				}
			}
		})
	}
}

// TestTomorrowOnTheTodayEntriesMovesTheGroupOffToday checks the controller
// ruling on Task 8: the group row takes its time word and action from its
// first entry that is not put aside, so Tomorrow on every Today entry moves
// the row out of Today.
func TestTomorrowOnTheTodayEntriesMovesTheGroupOffToday(t *testing.T) {
	o, _, _ := groupMac(t)
	list, _, _ := outThings(t, scanAt(t, o, 1, true))
	var today []string
	for _, e := range list {
		if e.When == things.Today {
			today = append(today, e.ID)
			markAt(t, o, 1, e.ID, 20)
		}
	}
	if len(today) == 0 {
		t.Fatal("no Today entry to put aside")
	}
	out := scanAt(t, o, 2, true)
	top, group := outGroup(t, out)
	if group == nil {
		t.Fatalf("things = %v, want the group", thingIDs(top))
	}
	if group.When == things.Today || group.TomorrowUntil != nil {
		t.Fatalf("group when %q, put aside %v; want it out of Today and not put aside", group.When, group.TomorrowUntil)
	}
	// The row's action is the action of an entry that is not put aside and
	// has the row's time word.
	rank := map[string]int{things.Later: 1, things.ThisWeek: 2, things.Today: 3}
	var from []string
	for _, e := range things.Flatten(top) {
		if e.TomorrowUntil != nil {
			continue
		}
		if rank[e.When] > rank[group.When] {
			t.Errorf("entry %s is %q, above the row's %q", e.ID, e.When, group.When)
		}
		if e.When == group.When && e.Action.Title == group.Action.Title {
			from = append(from, e.ID)
		}
	}
	if len(from) == 0 {
		t.Errorf("group action %q is the action of no entry of its time word that is not put aside", group.Action.Title)
	}
}

// TestACommandNeverRunsAComposeBaseFileAsAProject is the defect of
// 2026-11-16 (ruling R707): a Compose file that other Compose files reach
// through extends: file: is a base file, and Docker refuses it as a project
// of its own (a volume that only the project files declare). The rebuild of
// its FROM line goes through each project file that extends it, with the
// first of its services that extends the base service. A row of the base
// file that an older build stored must not bring the old command back: a
// folder with extends is never read in full (R573), so its stored refs are
// merged into the new ones.
func TestACommandNeverRunsAComposeBaseFileAsAProject(t *testing.T) {
	for _, stored := range []bool{false, true} {
		t.Run(fmt.Sprintf("stored row of an older build %v", stored), func(t *testing.T) {
			root := resolved(t, t.TempDir())
			repo := filepath.Join(root, "app")
			if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			base := filepath.Join(repo, "docker", "compose.base.yml")
			writeFile(t, base, "services:\n  app:\n    build:\n      context: .\n      dockerfile: Dockerfile\n    volumes:\n      - node_modules:/app/node_modules\n")
			writeFile(t, filepath.Join(repo, "docker", "Dockerfile"), "FROM worker:1 AS run\n")
			extend := "    extends:\n      file: docker/compose.base.yml\n      service: app\n"
			// setup comes before api in the file, so setup is the service of
			// this file, although api sorts first.
			writeFile(t, filepath.Join(repo, "compose.yml"), "services:\n  setup:\n"+extend+"  api:\n"+extend+"volumes:\n  node_modules:\n")
			writeFile(t, filepath.Join(repo, "compose.extra.yml"), "services:\n  worker:\n"+extend+"volumes:\n  node_modules:\n")
			d := &fakeDocker{fs: map[string]string{}}
			img, dir := dockerImage("worker:1", filepath.Join(root, "images", "worker"))
			writeAlpineImage(t, dir)
			d.images, d.fs[img.ID] = []docker.Image{img}, dir
			o := tomorrowOptions(t, repo)
			o.Docker = d.connect
			if stored {
				// The stored ref differs from the one that this scan
				// reads (no compose_files, which names its own file, and a
				// target), so the merge keeps both, and buildOf picks the
				// old one because its target names the stage of the line.
				// It must be marked by the path of its file.
				old := docker.FileUse{Path: base, Kind: docker.KindFileCompose, Repo: repo, Refs: []docker.RefUse{{
					Role: docker.RoleComposeBuild, Service: "app", Context: filepath.Join(repo, "docker"),
					Dockerfile: filepath.Join(repo, "docker", "Dockerfile"), Target: "run",
				}}}
				body, err := json.Marshal(old)
				if err != nil {
					t.Fatal(err)
				}
				row := edb.DockerFileRow{Path: base, Kind: docker.KindFileCompose, JSON: body, ReadAt: testNow}
				if err := withDB(o, func(db *edb.DB) error {
					return db.SaveDockerFiles([]edb.DockerFileRow{row}, func(string) bool { return false }, []string{repo})
				}); err != nil {
					t.Fatal(err)
				}
			}
			list, _, _ := outThings(t, scanAt(t, o, 1, false))
			var got []things.DockerCommand
			found := false
			for _, th := range list {
				if th.Entry != nil && th.Entry.Entry == things.EntryFromPull {
					got, found = th.Entry.Commands, true
				}
			}
			if !found {
				t.Fatalf("things = %v, want the pull entry of the FROM line", thingIDs(list))
			}
			want := []things.DockerCommand{
				{Folder: repo, Command: "docker compose -f 'compose.extra.yml' build --pull 'worker'"},
				{Folder: repo, Command: "docker compose -f 'compose.yml' build --pull 'setup'"},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("commands = %+v, want %+v", got, want)
			}
		})
	}
}
