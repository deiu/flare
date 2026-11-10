package engine

import (
	"context"
	"encoding/json"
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
	// A whole scan of the Mac saves the output that the summary reads.
	o.Areas, o.NoNotifyState = nil, false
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
	if stats.Reused == 0 {
		t.Errorf("stats = %+v, want the stored match of the image reused", stats)
	}
	if got := muslFinding(t, out); got.Tier != finding.Notify {
		t.Errorf("tier of the image with a container = %q, want %q", got.Tier, finding.Notify)
	}
	if len(out.Notifications) != 1 || !slices.Contains(out.Notifications[0].FindingKeys, f.Key) {
		t.Errorf("notifications = %+v, want one for the musl finding", out.Notifications)
	}
}

// TestAFolderThatCannotBeReadKeepsAnUnusedImageQuiet is Review Focus 3: a
// chosen folder that one scan cannot read keeps the proof that an earlier
// scan read in it, so an unused image with a KEV flaw stays quiet.
func TestAFolderThatCannotBeReadKeepsAnUnusedImageQuiet(t *testing.T) {
	root := resolved(t, t.TempDir())
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	writeFile(t, filepath.Join(a, "Dockerfile"), "FROM debian:12\n")
	writeFile(t, filepath.Join(b, "Dockerfile"), "FROM debian:12\n")
	o := ownerDockerOptions(t, a, b)
	o.NoNotifyState = false
	o.Docker = (&fakeDocker{}).connect
	mustRun(t, o)

	shut(t, b)
	o.Docker = workerDocker(alpineImage(t)).connect
	o.Now = func() time.Time { return testNow.Add(time.Hour) }
	out := mustRun(t, o)
	if f := muslFinding(t, out); f.Tier != finding.List {
		t.Errorf("tier = %q, want %q: the stored files of the folder prove that nothing uses the image", f.Tier, finding.List)
	}
	if len(out.Notifications) != 0 {
		t.Errorf("notifications = %+v, want none", out.Notifications)
	}
}

// TestAFolderWithABrokenDockerfileKeepsItsStoredUse checks R573: a folder
// that a scan cannot read in full keeps the use that an earlier scan read
// there, also in a file that the scan read again, because the part that it
// could not read may be the use.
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
			if f := muslFinding(t, mustRun(t, o)); f.Tier != finding.Notify {
				t.Errorf("tier = %q, want %q: the stored use holds", f.Tier, finding.Notify)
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
