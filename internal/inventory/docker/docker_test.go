package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	scalibrfs "github.com/google/osv-scalibr/fs"

	"github.com/deiu/flare/internal/inventory"
)

// shortTempDir returns a folder with a short path. macOS limits a Unix socket
// path to 104 bytes, and t.TempDir() with the test name can pass that.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "fd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// serveDocker serves h on a Unix socket in a new folder and returns the
// socket path.
func serveDocker(t *testing.T, h http.Handler) string {
	t.Helper()
	sock := filepath.Join(shortTempDir(t), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock
}

func pingOnly() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			io.WriteString(w, "OK")
			return
		}
		http.NotFound(w, r)
	})
}

func TestDockerSocketTimeout(t *testing.T) {
	// A socket that accepts the connection and never answers is what a hung
	// Docker Desktop looks like. Connect must give up, not hang the scan.
	sock := filepath.Join(shortTempDir(t), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		var held []net.Conn
		for {
			c, err := ln.Accept()
			if err != nil {
				for _, c := range held {
					c.Close()
				}
				return
			}
			held = append(held, c)
		}
	}()

	// The outer deadline catches a timeout that is not applied: the call
	// would then end only at 3 s, and the elapsed check fails.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	c, err := connect(ctx, []string{sock}, 50*time.Millisecond)
	elapsed := time.Since(start)
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("connect = %v, %v; want ErrNotRunning", c, err)
	}
	if elapsed > time.Second {
		t.Fatalf("connect took %v; the ping timeout was not applied", elapsed)
	}
	// Something holds the socket, so the error must not let Connect say
	// that Docker is not installed.
	if errors.Is(err, errNothingListens) {
		t.Fatalf("connect = %v; a hung socket must not count as nothing listening", err)
	}
}

func TestConnectUsesFirstSocketThatAnswers(t *testing.T) {
	dir := shortTempDir(t)
	stale := filepath.Join(dir, "stale.sock")
	// A socket file with no listener is what Docker Desktop leaves after it
	// quits.
	ln, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	live := serveDocker(t, pingOnly())
	failing := serveDocker(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "starting", http.StatusInternalServerError)
	}))

	tests := []struct {
		name    string
		sockets []string
		want    string
		// nothingListens is the wanted errNothingListens of a connect that
		// fails: only then may Connect say that Docker is not installed.
		nothingListens bool
	}{
		{"stale then live", []string{filepath.Join(dir, "missing.sock"), stale, live}, live, false},
		{"nothing answers", []string{filepath.Join(dir, "missing.sock"), stale}, "", true},
		{"no candidates", nil, "", true},
		{"a socket that answers with an error", []string{stale, failing}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := connect(context.Background(), tt.sockets, time.Second)
			if tt.want == "" {
				if !errors.Is(err, ErrNotRunning) {
					t.Fatalf("connect = %v; want ErrNotRunning", err)
				}
				if got := errors.Is(err, errNothingListens); got != tt.nothingListens {
					t.Fatalf("connect = %v; nothing listens = %v, want %v", err, got, tt.nothingListens)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.socket != tt.want {
				t.Fatalf("socket = %q, want %q", c.socket, tt.want)
			}
		})
	}
}

func TestSocketCandidates(t *testing.T) {
	home := "/Users/x"
	desktop := "/Users/x/.docker/run/docker.sock"
	tests := []struct {
		name, dockerHost string
		want             []string
	}{
		{"default", "", []string{desktop, "/var/run/docker.sock"}},
		{"unix DOCKER_HOST first", "unix:///tmp/colima.sock", []string{"/tmp/colima.sock", desktop, "/var/run/docker.sock"}},
		// A TCP Docker host can be another machine; asking it about images
		// would send the inventory off the Mac.
		{"tcp DOCKER_HOST ignored", "tcp://10.0.0.5:2375", []string{desktop, "/var/run/docker.sock"}},
		{"ssh DOCKER_HOST ignored", "ssh://me@box", []string{desktop, "/var/run/docker.sock"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := socketCandidates(tt.dockerHost, home); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("socketCandidates = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDockerCountsAsInstalledOnlyOnATraceOfAnInstalledDocker(t *testing.T) {
	// leftovers are what Docker Desktop leaves in the home folder when its
	// app goes to the Trash: the socket file, and the link of its docker
	// command into the app.
	leftovers := func(t *testing.T, root, home string) {
		write(t, filepath.Join(home, ".docker", "run", "docker.sock"))
		link(t, filepath.Join(root, "Applications", "Docker.app", "Contents", "Resources", "bin", "docker"), filepath.Join(home, ".docker", "bin", "docker"))
	}
	tests := []struct {
		name, dockerHost string
		files            func(t *testing.T, root, home string)
		want             bool
	}{
		{"no trace", "", func(*testing.T, string, string) {}, false},
		// A TCP host is never asked, but it says that the person uses Docker.
		{"any DOCKER_HOST", "tcp://10.0.0.5:2375", func(*testing.T, string, string) {}, true},
		{"the leftovers of a removed Docker Desktop", "", leftovers, false},
		{"Docker Desktop that quit, with the same leftovers", "", func(t *testing.T, root, home string) {
			leftovers(t, root, home)
			write(t, filepath.Join(root, "Applications", "Docker.app", "Contents", "Resources", "bin", "docker"))
		}, true},
		{"Docker.app in the home folder", "", func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, "Applications", "Docker.app", "Contents", "Info.plist"))
		}, true},
		{"the docker command of Homebrew, for Colima", "", func(t *testing.T, root, _ string) {
			write(t, filepath.Join(root, "opt", "homebrew", "bin", "docker"))
		}, true},
		// Docker Desktop that was moved out of the Applications folders
		// still has the link of its command.
		{"a link of the docker command whose target exists", "", func(t *testing.T, root, home string) {
			write(t, filepath.Join(root, "Tools", "Docker.app", "Contents", "Resources", "bin", "docker"))
			link(t, filepath.Join(root, "Tools", "Docker.app", "Contents", "Resources", "bin", "docker"), filepath.Join(home, ".docker", "bin", "docker"))
		}, true},
		{"a trace that cannot be checked", "", func(t *testing.T, _, home string) {
			locked := filepath.Join(home, ".orbstack")
			write(t, filepath.Join(locked, "bin", "docker"))
			if err := os.Chmod(locked, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(locked, 0o700) })
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			tt.files(t, root, home)
			if got := installed(tt.dockerHost, installedTraces(root, home)); got != tt.want {
				t.Fatalf("installed = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNoHomeFolderReadsNoTraceInTheWorkingFolder(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Applications", "Docker.app", "Contents", "Info.plist"))
	write(t, filepath.Join(dir, ".docker", "bin", "docker"))
	t.Chdir(dir)
	if installed("", installedTraces(t.TempDir(), "")) {
		t.Fatal("installed = true, want false: a relative path was read in the working folder")
	}
}

// write makes an empty file and its folders.
func write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// link makes a link at path to target, and the folders of path.
func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestComponentsFromImageFS(t *testing.T) {
	const digest = "sha256:abc"
	tests := []struct {
		name       string
		dir        string
		want       []string // ecosystem name version
		notChecked []string // the sorted reasons
	}{
		{
			// Binary packages built from one source package collapse into the
			// source, because Debian advisories name the source package; a
			// binNMU (+b1) uses the source version.
			name: "debian 12",
			dir:  "testdata/debian12",
			want: []string{
				"Debian:12 glibc 2.36-9+deb12u3",
				"Debian:12 libzstd 1.5.4+dfsg2-5",
				"Debian:12 openssl 3.0.11-1~deb12u2",
			},
		},
		{
			name: "alpine 3.20",
			dir:  "testdata/alpine320",
			want: []string{
				"Alpine:v3.20 musl 1.2.5-r0",
				"Alpine:v3.20 openssl 3.3.0-r2",
			},
		},
		{
			// Distroless images keep one file per package in status.d, each
			// with a .md5sums file beside it that is not a package.
			name: "distroless status.d",
			dir:  "testdata/distroless12",
			want: []string{
				"Debian:12 base-files 12.4+deb12u5",
				"Debian:12 tzdata 2024a-0+deb12u1",
			},
		},
		{
			// Debian sid has no VERSION_ID. "Debian" with no release names
			// no feed shard, so the packages must not pass as components.
			name:       "debian with no release",
			dir:        "testdata/debiansid",
			notChecked: []string{inventory.ReasonDistroNotInFeed},
		},
		{
			// The kernel headers of an image are built from the source
			// package linux, but a container runs on the host's kernel, so
			// a kernel flaw says nothing about the image. Only the openssl
			// package stays; the headers are listed once.
			name:       "kernel headers are skipped",
			dir:        "testdata/debian13kernelheaders",
			want:       []string{"Debian:13 openssl 3.0.11-1~deb12u2"},
			notChecked: []string{inventory.ReasonKernelHeaders},
		},
		{
			// The feed leaves out the records of the source package linux,
			// because a container runs on the host's kernel (ruling R523,
			// which changes R517). A kernel image is then listed as left
			// out, never matched, and the headers keep their own reason.
			name:       "a kernel image is listed as left out",
			dir:        "testdata/debian13kernelimage",
			notChecked: []string{inventory.ReasonKernelHeaders, inventory.ReasonSourceLeftOut},
		},
		{
			// The kernel tools perf and bpftool come from the source linux
			// too, so they are left out with the kernel image, while the
			// headers keep their reason and openssl is still checked.
			name:       "kernel image and tools beside the headers",
			dir:        "testdata/debian13kerneltools",
			want:       []string{"Debian:13 openssl 3.5.4-1~deb13u1"},
			notChecked: []string{inventory.ReasonKernelHeaders, inventory.ReasonSourceLeftOut},
		},
		{
			// dpkg records a signed Debian kernel image with the source
			// linux-signed-amd64, which no advisory names; it is the kernel
			// linux signed, so it is left out as the kernel is.
			name:       "a signed kernel image is listed as left out",
			dir:        "testdata/debian13signedkernel",
			want:       []string{"Debian:13 openssl 3.5.4-1~deb13u1"},
			notChecked: []string{inventory.ReasonSourceLeftOut},
		},
		{
			// dpkg records the signed boot loader shim-signed with the source
			// shim-signed, which no advisory names; it is shim signed, so it
			// is left out as shim is (ruling R523).
			name:       "a signed shim is listed as left out",
			dir:        "testdata/debian13signedshim",
			want:       []string{"Debian:13 openssl 3.5.4-1~deb13u1"},
			notChecked: []string{inventory.ReasonSourceLeftOut},
		},
		{
			name:       "an Alpine kernel is listed as left out",
			dir:        "testdata/alpine320kernel",
			want:       []string{"Alpine:v3.20 musl 1.2.5-r0"},
			notChecked: []string{inventory.ReasonSourceLeftOut},
		},
		{
			// An image with no dpkg or apk database (distroless static,
			// scratch, an RPM distro) must be listed, never read as safe.
			name:       "no package database",
			dir:        "",
			notChecked: []string{inventory.ReasonDistroNotInFeed},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := tt.dir
			if dir == "" {
				dir = t.TempDir()
				if err := os.Mkdir(filepath.Join(dir, "etc"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			comps, nc, err := componentsFromFS(context.Background(), scalibrfs.DirFS(dir), "app:1", digest)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, c := range comps {
				got = append(got, c.Ecosystem+" "+c.Name+" "+c.Version)
				if c.Kind != inventory.KindImagePackage || c.Location.ImageRef != "app:1" || c.Location.ImageDigest != digest {
					t.Errorf("component %+v: want kind image_package, ref app:1, digest %s", c, digest)
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("components = %q, want %q", got, tt.want)
			}
			var reasons []string
			for _, n := range nc {
				reasons = append(reasons, n.Reason)
			}
			slices.Sort(reasons)
			if !reflect.DeepEqual(reasons, tt.notChecked) {
				t.Errorf("not checked = %v, want %v", reasons, tt.notChecked)
			}
		})
	}
}

func TestExposureByImage(t *testing.T) {
	tests := []struct {
		name       string
		containers []Container
		want       map[string]inventory.Exposure
	}{
		{"published on all interfaces", []Container{{State: "running", ImageID: "sha256:a", Ports: []Port{{IP: "0.0.0.0", PublicPort: 8080}}}},
			map[string]inventory.Exposure{"sha256:a": {Exposed: true, Reason: "container publishes port 8080", Port: 8080}}},
		{"published on IPv6 any", []Container{{State: "running", ImageID: "sha256:a", Ports: []Port{{IP: "::", PublicPort: 443}}}},
			map[string]inventory.Exposure{"sha256:a": {Exposed: true, Reason: "container publishes port 443", Port: 443}}},
		{"loopback only is not exposed", []Container{{State: "running", ImageID: "sha256:a", Ports: []Port{{IP: "127.0.0.1", PublicPort: 5432}, {IP: "::1", PublicPort: 5432}}}},
			map[string]inventory.Exposure{}},
		{"exposed but not published is not exposed", []Container{{State: "running", ImageID: "sha256:a", Ports: []Port{{IP: "", PublicPort: 0}}}},
			map[string]inventory.Exposure{}},
		{"lowest port of several containers wins", []Container{
			{State: "running", ImageID: "sha256:a", Ports: []Port{{IP: "0.0.0.0", PublicPort: 9000}}},
			{State: "running", ImageID: "sha256:a", Ports: []Port{{IP: "127.0.0.1", PublicPort: 80}, {IP: "0.0.0.0", PublicPort: 3000}}},
		}, map[string]inventory.Exposure{"sha256:a": {Exposed: true, Reason: "container publishes port 3000", Port: 3000}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exposureByImage(tt.containers); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("exposureByImage = %v, want %v", got, tt.want)
			}
		})
	}
}

// imageTarball builds a "docker save" tarball of a one-layer image that holds
// the files under dir, as the daemon would return it.
func imageTarball(t *testing.T, dir string) []byte {
	t.Helper()
	var layer bytes.Buffer
	tw := tar.NewWriter(&layer)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	tw.Close()
	l, err := tarball.LayerFromReader(bytes.NewReader(layer.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	img, err := mutate.AppendLayers(empty.Image, l)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := name.NewTag("app:1")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := tarball.Write(tag, img, &out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

type mapCache map[string]inventory.Input

func (m mapCache) Get(path, fingerprint string) (inventory.Input, bool) {
	in, ok := m[path]
	if !ok || in.Fingerprint != fingerprint {
		return inventory.Input{}, false
	}
	return in, true
}

func TestScanImagesReadsEachDigestOnceAndExposesEveryScan(t *testing.T) {
	saved := imageTarball(t, "testdata/debian12")
	var saves atomic.Int32
	var published atomic.Bool
	published.Store(true)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			io.WriteString(w, "OK")
		case "/images/json":
			json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "sha256:deb", "RepoTags": []string{"app:1"}, "RepoDigests": []string{"app@sha256:d1"}},
				// A dangling image has no tag; the engine never scans it.
				{"Id": "sha256:old", "RepoTags": []string{"<none>:<none>"}, "RepoDigests": []string{}},
				// An untagged image that a container still runs is listed.
				{"Id": "sha256:orphan", "RepoTags": []string{}, "RepoDigests": []string{}},
				// An image above the size limit is listed and never exported.
				{"Id": "sha256:big", "RepoTags": []string{"big:1"}, "RepoDigests": []string{}, "Size": 3 << 30},
			})
		case "/containers/json":
			var ports []map[string]any
			if published.Load() {
				ports = []map[string]any{{"IP": "0.0.0.0", "PrivatePort": 80, "PublicPort": 8080, "Type": "tcp"}}
			}
			json.NewEncoder(w).Encode([]map[string]any{{"ImageID": "sha256:deb", "State": "running", "Ports": ports}, {"ImageID": "sha256:orphan", "State": "running"}})
		case "/images/sha256:deb/get":
			saves.Add(1)
			w.Write(saved)
		default:
			http.NotFound(w, r)
		}
	})
	c, err := connect(context.Background(), []string{serveDocker(t, h)}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// A tarball that a killed scan left behind is removed by the next one.
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	stale := filepath.Join(tmp, "flare-image-123.tar")
	if err := os.WriteFile(stale, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := ScanImages(context.Background(), c, nil, Budget{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale tarball still there: %v", err)
	}
	var nc []string
	for _, n := range res.NotChecked {
		nc = append(nc, n.Name+" "+n.Reason)
	}
	if want := []string{"big:1 image_too_large", "sha256:orphan no_tag"}; !reflect.DeepEqual(nc, want) {
		t.Errorf("not checked = %q, want %q", nc, want)
	}
	// The running untagged image was not read, so the scan is partial and
	// its stored findings must stay.
	if !res.Partial {
		t.Error("Partial = false with a running untagged image, want true")
	}
	if len(res.Errors) != 0 || len(res.Inputs) != 1 {
		t.Fatalf("errors %v, inputs %d; want no errors and one input", res.Errors, len(res.Inputs))
	}
	in := res.Inputs[0]
	if in.Kind != KindImage || in.Path != "sha256:deb" || in.Fingerprint != "sha256:d1" {
		t.Fatalf("input = %s %s %s; want image sha256:deb sha256:d1", in.Kind, in.Path, in.Fingerprint)
	}
	if len(res.Components) != 3 {
		t.Fatalf("got %d components, want 3", len(res.Components))
	}
	for _, comp := range res.Components {
		if !comp.Exposure.Exposed || comp.Exposure.Port != 8080 {
			t.Errorf("%s exposure = %+v; want exposed on 8080", comp.Name, comp.Exposure)
		}
	}
	for _, comp := range in.Components {
		// The stored input must not keep exposure: it depends on the running
		// containers, not on the image digest that keys the cache.
		if comp.Exposure.Exposed {
			t.Errorf("cached component %s keeps exposure", comp.Name)
		}
	}

	// Second scan: the digest is cached, so the image is not saved again,
	// and the container no longer publishes a port.
	published.Store(false)
	res2, err := ScanImages(context.Background(), c, mapCache{in.Path: in}, Budget{})
	if err != nil {
		t.Fatal(err)
	}
	if n := saves.Load(); n != 1 {
		t.Fatalf("image saved %d times, want 1", n)
	}
	if len(res2.Components) != 3 || len(res2.Inputs) != 1 {
		t.Fatalf("cached scan gave %d components, %d inputs; want 3 and 1", len(res2.Components), len(res2.Inputs))
	}
	for _, comp := range res2.Components {
		if comp.Exposure.Exposed {
			t.Errorf("%s is exposed after the container stopped publishing", comp.Name)
		}
	}
}

func TestParseStagesReadsEachFromLineWithItsParentAndCopies(t *testing.T) {
	src := `# syntax=docker/dockerfile:1
ARG BASE=debian:12
FROM --platform=$BUILDPLATFORM golang:1.22-alpine AS Build
RUN go build ./...

from node:16-alpine as web
RUN npm ci

FROM build AS test
FROM scratch
FROM \
  # a comment inside the continuation
  docker.io/library/python:3.9-slim@sha256:0123
FROM ${BASE}
FROM web
COPY --from=Build /out /out
FROM localhost:5000/debian:12
RUN apt-get update && \

    apt-get install -y curl
FROM \

  alpine:3.20
`
	got, err := ParseStages(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []Stage{
		{Index: 0, Name: "Build", Ref: "golang:1.22-alpine", Image: "golang", Tag: "1.22-alpine", Line: 3, Parent: -1, CopiedFrom: true},
		{Index: 1, Name: "web", Ref: "node:16-alpine", Image: "node", Tag: "16-alpine", Line: 6, Parent: -1},
		// A FROM of an earlier stage is no image.
		{Index: 2, Name: "test", Ref: "build", Line: 9, Parent: 0},
		{Index: 3, Ref: "scratch", Line: 10, Parent: -1},
		{Index: 4, Ref: "docker.io/library/python:3.9-slim@sha256:0123", Image: "docker.io/library/python", Tag: "3.9-slim", Digest: "sha256:0123", Line: 11, Parent: -1},
		{Index: 5, Ref: "${BASE}", Image: "${BASE}", Line: 14, Parent: -1},
		{Index: 6, Ref: "web", Line: 15, Parent: 1},
		// A registry port is not a tag.
		{Index: 7, Ref: "localhost:5000/debian:12", Image: "localhost:5000/debian", Tag: "12", Line: 17, Parent: -1},
		// An empty line inside a continuation does not end the instruction.
		{Index: 8, Ref: "alpine:3.20", Image: "alpine", Tag: "3.20", Line: 21, Parent: -1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseStages =\n%+v\nwant\n%+v", got, want)
	}
}

// TestParseStagesKeepsTheDigest checks that the digest stays in Ref, for the
// match with a local image (R560), and out of the tag that the end-of-life
// check reads.
func TestParseStagesKeepsTheDigest(t *testing.T) {
	got, err := ParseStages(strings.NewReader("FROM node:22@sha256:abc\nFROM node@sha256:def\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Stage{
		{Index: 0, Ref: "node:22@sha256:abc", Image: "node", Tag: "22", Digest: "sha256:abc", Line: 1, Parent: -1},
		{Index: 1, Ref: "node@sha256:def", Image: "node", Digest: "sha256:def", Line: 2, Parent: -1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseStages =\n%+v\nwant\n%+v", got, want)
	}
}

// TestParseStagesIgnoresTextInAHereDocumentAndFollowsTheEscapeDirective
// checks that a line that looks like a FROM inside a here-document is no
// stage, because a false last stage would make a real one look like a build
// stage, and that a here-document that never closes is an error.
func TestParseStagesIgnoresTextInAHereDocumentAndFollowsTheEscapeDirective(t *testing.T) {
	src := "# escape=`\nFROM a AS b\nRUN <<EOF\nFROM not-a-stage\nEOF\nRUN echo `\n  hi\nFROM c\n"
	got, err := ParseStages(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, s := range got {
		refs = append(refs, s.Ref)
	}
	if want := []string{"a", "c"}; !reflect.DeepEqual(refs, want) {
		t.Errorf("stages = %q, want %q", refs, want)
	}
	if _, err := ParseStages(strings.NewReader("FROM a\nRUN <<EOF\nFROM b\n")); !errors.Is(err, errUnclosedHeredoc) {
		t.Errorf("an unclosed here-document gave %v, want errUnclosedHeredoc", err)
	}
	// A here-string and a shift open no here-document.
	for _, run := range []string{`RUN cat <<< "$x"`, `RUN tr a b <<<hello`, `RUN echo $((1 << n))`, `RUN echo $((1<<n))`} {
		stages, err := ParseStages(strings.NewReader("FROM a\n" + run + "\nFROM c\n"))
		if err != nil || len(stages) != 2 {
			t.Errorf("%s: stages = %d, err = %v, want 2 stages and no error", run, len(stages), err)
		}
	}
}

func TestAStageIsShippedUnlessProvenBuildOnly(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		targets []string
		want    []bool
	}{
		{"one stage is shipped", "FROM a\n", nil, []bool{false}},
		{"a builder copied from is build only", "FROM a AS b\nFROM c\nCOPY --from=b /x /x\n", nil, []bool{true, false}},
		{"a stage that nothing copies is shipped", "FROM a AS b\nFROM c\n", nil, []bool{false, false}},
		{"the parent of the last stage is shipped", "FROM a AS b\nFROM b AS c\nCOPY --from=b /x /y\n", nil, []bool{false, false}},
		{"a Compose target makes a copied stage shipped", "FROM a AS b\nFROM c\nCOPY --from=b /x /x\n", []string{"b"}, []bool{false, false}},
		{"COPY --from by index", "FROM a\nFROM c\nCOPY --from=0 /x /x\n", nil, []bool{true, false}},
		{"RUN --mount from", "FROM a AS b\nFROM c\nRUN --mount=type=bind,from=b,target=/x ls\n", nil, []bool{true, false}},
		{"the same ref as a build stage and as the last stage is shipped", "FROM a AS b\nFROM c\nCOPY --from=b /x /x\nFROM a\n", nil, []bool{true, false, false}},
		{"a target that names no stage proves nothing", "FROM a AS b\nFROM c\nCOPY --from=b /x /x\n", []string{"${T}"}, []bool{false, false}},
		{"a stage that a stage nobody copies is built on is shipped", "FROM a AS deps\nFROM deps AS dev\nFROM c AS prod\nCOPY --from=deps /x /x\n", nil, []bool{false, false, false}},
		{"a shipped stage on a variable may be built on a stage", "FROM a AS b\nFROM ${X}\nCOPY --from=b /x /x\n", nil, []bool{false, false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stages, err := ParseStages(strings.NewReader(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			if got := BuildOnly(stages, tt.targets); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("BuildOnly = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseBaseImage(t *testing.T) {
	tests := []struct {
		name, image, tag string
		want             BaseImage
		reason           string
	}{
		{name: "node major with variant", image: "node", tag: "16-alpine",
			want: BaseImage{Image: "node", Product: "nodejs", Cycle: "16", Variant: "-alpine"}},
		{name: "node full version keeps the major and drops the release pin", image: "node", tag: "18.20.4-bookworm-slim",
			want: BaseImage{Image: "node", Product: "nodejs", Cycle: "18", Variant: "-slim"}},
		{name: "alpine release pin becomes the plain alpine flavour", image: "node", tag: "16.20-alpine3.18",
			want: BaseImage{Image: "node", Product: "nodejs", Cycle: "16", Variant: "-alpine"}},
		{name: "python minor with variant", image: "python", tag: "3.9-slim",
			want: BaseImage{Image: "python", Product: "python", Cycle: "3.9", Variant: "-slim"}},
		{name: "python release pin after the flavour", image: "python", tag: "3.9-slim-bookworm",
			want: BaseImage{Image: "python", Product: "python", Cycle: "3.9", Variant: "-slim"}},
		{name: "python patch drops to the minor", image: "python", tag: "3.12.1",
			want: BaseImage{Image: "python", Product: "python", Cycle: "3.12"}},
		{name: "python two-digit minor", image: "python", tag: "3.14",
			want: BaseImage{Image: "python", Product: "python", Cycle: "3.14"}},
		{name: "golang maps to go", image: "golang", tag: "1.22-alpine3.19",
			want: BaseImage{Image: "golang", Product: "go", Cycle: "1.22", Variant: "-alpine"}},
		{name: "debian codename", image: "debian", tag: "buster",
			want: BaseImage{Image: "debian", Product: "debian", Cycle: "10"}},
		{name: "debian codename with variant", image: "debian", tag: "bookworm-slim",
			want: BaseImage{Image: "debian", Product: "debian", Cycle: "12", Variant: "-slim"}},
		{name: "an old debian name is no flavour", image: "node", tag: "14-stretch",
			want: BaseImage{Image: "node", Product: "nodejs", Cycle: "14"}},
		{name: "old ubuntu codename", image: "ubuntu", tag: "bionic",
			want: BaseImage{Image: "ubuntu", Product: "ubuntu", Cycle: "18.04"}},
		{name: "backports is no flavour", image: "debian", tag: "stretch-backports",
			want: BaseImage{Image: "debian", Product: "debian", Cycle: "9"}},
		{name: "debian point release", image: "debian", tag: "11.9",
			want: BaseImage{Image: "debian", Product: "debian", Cycle: "11"}},
		{name: "ubuntu codename drops the build date", image: "ubuntu", tag: "jammy-20240101",
			want: BaseImage{Image: "ubuntu", Product: "ubuntu", Cycle: "22.04"}},
		{name: "ubuntu number", image: "ubuntu", tag: "24.04",
			want: BaseImage{Image: "ubuntu", Product: "ubuntu", Cycle: "24.04"}},
		{name: "alpine patch drops to the minor", image: "alpine", tag: "3.20.3",
			want: BaseImage{Image: "alpine", Product: "alpine", Cycle: "3.20"}},
		{name: "docker hub library prefix", image: "docker.io/library/node", tag: "20",
			want: BaseImage{Image: "node", Product: "nodejs", Cycle: "20"}},
		{name: "variable image", image: "${BASE}", tag: "", reason: inventory.ReasonNoTag},
		{name: "variable tag", image: "node", tag: "${NODE_VERSION}-alpine", reason: inventory.ReasonNoTag},
		{name: "no tag", image: "node", tag: "", reason: inventory.ReasonNoTag},
		{name: "latest", image: "python", tag: "latest", reason: inventory.ReasonNoTag},
		{name: "floating name tag", image: "node", tag: "lts-alpine", reason: inventory.ReasonNoTag},
		{name: "unknown debian name", image: "debian", tag: "sid", reason: inventory.ReasonNoTag},
		// python:3 floats over every 3.x release, so no cycle can be named.
		{name: "too short for the cycle", image: "python", tag: "3", reason: inventory.ReasonNoTag},
		{name: "unknown image", image: "nginx", tag: "1.25", reason: inventory.ReasonEOLProductUnknown},
		// Ruling R437: the tag check comes before the product check, so an
		// image that floats says so, whatever the image is.
		{name: "unknown image without tag", image: "nginx", tag: "", reason: inventory.ReasonNoTag},
		{name: "distroless names the debian release in the image name", image: "gcr.io/distroless/static-debian12", tag: "nonroot",
			want: BaseImage{Image: "gcr.io/distroless/static-debian12", Product: "debian", Cycle: "12", CycleIn: inventory.CycleInName}},
		{name: "distroless with no tag", image: "gcr.io/distroless/nodejs20-debian11", tag: "",
			want: BaseImage{Image: "gcr.io/distroless/nodejs20-debian11", Product: "debian", Cycle: "11", CycleIn: inventory.CycleInName}},
		{name: "distroless with no debian release floats", image: "gcr.io/distroless/static", tag: "nonroot", reason: inventory.ReasonNoTag},
		{name: "unknown image with a debian release name last", image: "postgres", tag: "16-bookworm",
			want: BaseImage{Image: "postgres", Product: "debian", Cycle: "12", CycleIn: inventory.CycleInCodename}},
		{name: "unknown image with an ubuntu release name last", image: "eclipse-temurin", tag: "21-jdk-noble",
			want: BaseImage{Image: "eclipse-temurin", Product: "ubuntu", Cycle: "24.04", CycleIn: inventory.CycleInCodename}},
		{name: "unknown image with a release name that is not last", image: "postgres", tag: "bookworm-slim", reason: inventory.ReasonNoTag},
		// A namespaced image is not the official one; its tags may mean anything.
		{name: "namespaced image", image: "bitnami/node", tag: "16", reason: inventory.ReasonEOLProductUnknown},
		{name: "other registry", image: "ghcr.io/acme/node", tag: "16", reason: inventory.ReasonEOLProductUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := ParseBaseImage(tt.image, tt.tag)
			if reason != tt.reason {
				t.Fatalf("reason = %q, want %q", reason, tt.reason)
			}
			if tt.reason == "" && got != tt.want {
				t.Fatalf("ParseBaseImage = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestScanDockerfiles(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"api/Dockerfile":          "FROM node:16-alpine AS deps\nFROM deps\n",
		"tools/Dockerfile.dev":    "FROM debian:buster\n",
		"web/prod.Dockerfile":     "FROM ${BASE}\nFROM nginx:1.25\n",
		"web/README.md":           "FROM python:3.9\n",
		"node_modules/Dockerfile": "FROM python:3.8\n",
	}
	for p, body := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{root}))
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(root)
	var comps []string
	for _, c := range res.Components {
		rel, _ := filepath.Rel(resolved, c.Location.Path)
		if c.Kind != inventory.KindBaseImage {
			t.Errorf("%s kind = %s, want base_image", c.Name, c.Kind)
		}
		if c.BaseImage == nil {
			t.Fatalf("%s has no end-of-life identity", c.Name)
		}
		comps = append(comps, rel+" "+c.Name+":"+c.Version+" "+c.BaseImage.Product+":"+c.BaseImage.Cycle+c.BaseImage.Variant)
	}
	wantComps := []string{
		"api/Dockerfile node:16-alpine nodejs:16-alpine",
		"tools/Dockerfile.dev debian:buster debian:10",
	}
	if !reflect.DeepEqual(comps, wantComps) {
		t.Errorf("components = %q, want %q", comps, wantComps)
	}
	var nc []string
	for _, n := range res.NotChecked {
		rel, _ := filepath.Rel(resolved, n.Location)
		nc = append(nc, rel+" "+n.Name+" "+n.Reason)
	}
	wantNC := []string{
		"web/prod.Dockerfile ${BASE} no_tag",
		"web/prod.Dockerfile nginx eol_product_unknown",
	}
	if !reflect.DeepEqual(nc, wantNC) {
		t.Errorf("not checked = %q, want %q", nc, wantNC)
	}
	if len(res.Inputs) != 3 {
		t.Errorf("got %d inputs, want one per Dockerfile (3)", len(res.Inputs))
	}
}

// TestADockerfileBaseImageCarriesTheRepoOfItsFolder checks that a base image
// names the same repo as the lock files next to it: the nearest folder above
// the Dockerfile that holds .git, also above the selected folder. The things
// of app design D join a repo's packages and base images by this field.
func TestADockerfileBaseImageCarriesTheRepoOfItsFolder(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(top, "app")
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(top, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "api", "Dockerfile"), []byte("FROM node:16\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// top, the folder with .git, is the home kept in Git.
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{root}).SkipHomeData(top))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Components) != 1 {
		t.Fatalf("got %d components, want 1", len(res.Components))
	}
	if got := res.Components[0].Location.Repo; got != top {
		t.Errorf("repo = %q, want the folder with .git %q", got, top)
	}
	// The repo is the home and above the chosen folder, so the base image
	// groups with the lock files of its project folder (ruling R436).
	if got, want := res.Components[0].Location.Group, filepath.Join(root, "api"); got != want {
		t.Errorf("group = %q, want the first folder below the chosen folder %q", got, want)
	}
}

// clockAPI is an API whose image reads take took of a fake clock, so a test
// can spend the scan budget without waiting.
type clockAPI struct {
	images []Image
	now    time.Time
	took   time.Duration
	read   []string
}

func (a *clockAPI) Images(context.Context) ([]Image, error)         { return a.images, nil }
func (a *clockAPI) Containers(context.Context) ([]Container, error) { return nil, nil }
func (a *clockAPI) ImageFS(_ context.Context, id string) (scalibrfs.FS, func(), error) {
	a.read = append(a.read, id)
	a.now = a.now.Add(a.took)
	return scalibrfs.DirFS("testdata/debian12"), func() {}, nil
}

// TestScanImagesStopsReadingAtTheBudget checks ruling R47: the images that
// the budget does not reach are listed as scan_budget and the result is
// partial, so their stored findings stay; an image in the cache is still
// given, because it needs no read.
func TestScanImagesStopsReadingAtTheBudget(t *testing.T) {
	api := &clockAPI{took: 2 * time.Minute, now: time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC), images: []Image{
		{ID: "sha256:a", Digest: "sha256:da", Tags: []string{"a:1"}},
		{ID: "sha256:b", Digest: "sha256:db", Tags: []string{"b:1"}},
		{ID: "sha256:c", Digest: "sha256:dc", Tags: []string{"c:1"}},
		{ID: "sha256:d", Digest: "sha256:dd", Tags: []string{"d:1"}},
		{ID: "sha256:e", Digest: "sha256:de", Tags: []string{"e:1"}},
	}}
	cached := inventory.Input{Path: "sha256:e", Kind: KindImage, Fingerprint: "sha256:de",
		Components: []inventory.Component{{Kind: inventory.KindImagePackage, Name: "openssl"}}}
	res, err := ScanImages(context.Background(), api, mapCache{cached.Path: cached},
		Budget{Limit: 5 * time.Minute, Now: func() time.Time { return api.now }})
	if err != nil {
		t.Fatal(err)
	}
	// a starts at 0, b at 2 and c at 4 minutes; d would start at 6.
	if want := []string{"sha256:a", "sha256:b", "sha256:c"}; !slices.Equal(api.read, want) {
		t.Errorf("read %v, want %v", api.read, want)
	}
	var nc []string
	for _, n := range res.NotChecked {
		nc = append(nc, n.Name+" "+n.Reason)
	}
	if want := []string{"d:1 scan_budget"}; !slices.Equal(nc, want) {
		t.Errorf("not checked = %q, want %q", nc, want)
	}
	if !res.Partial || len(res.Errors) != 0 {
		t.Errorf("partial %v, errors %v; want a partial result with no error", res.Partial, res.Errors)
	}
	var inputs []string
	for _, in := range res.Inputs {
		inputs = append(inputs, in.Path)
	}
	if want := []string{"sha256:a", "sha256:b", "sha256:c", "sha256:e"}; !slices.Equal(inputs, want) {
		t.Errorf("inputs %v, want %v", inputs, want)
	}
}

// TestScanImagesGivesTheInputsReadBeforeACancel checks that a cancelled
// scan still returns the images it read, so the engine can store them and
// the next scan does not read them again (ruling R47).
func TestScanImagesGivesTheInputsReadBeforeACancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	api := &cancelAPI{clockAPI: clockAPI{images: []Image{
		{ID: "sha256:a", Digest: "sha256:da", Tags: []string{"a:1"}},
		{ID: "sha256:b", Digest: "sha256:db", Tags: []string{"b:1"}},
		{ID: "sha256:c", Digest: "sha256:dc", Tags: []string{"c:1"}},
	}}, cancelAt: "sha256:b", cancel: cancel}
	res, err := ScanImages(ctx, api, nil, Budget{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if len(res.Inputs) != 1 || res.Inputs[0].Path != "sha256:a" {
		t.Errorf("inputs = %+v, want only sha256:a", res.Inputs)
	}
}

// cancelAPI cancels the scan when it is asked for one image.
type cancelAPI struct {
	clockAPI
	cancelAt string
	cancel   func()
}

func (a *cancelAPI) ImageFS(ctx context.Context, id string) (scalibrfs.FS, func(), error) {
	if id == a.cancelAt {
		a.cancel()
		return nil, nil, ctx.Err()
	}
	return a.clockAPI.ImageFS(ctx, id)
}

// blockingAPI is an API whose image read waits until its context ends, like
// the export of a very large image.
type blockingAPI struct{ clockAPI }

func (a *blockingAPI) ImageFS(ctx context.Context, _ string) (scalibrfs.FS, func(), error) {
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

// TestScanImagesListsAnImageThatTheBudgetCutsOff checks that a read the end
// of the budget stops is a scan_budget entry and not an error line: the
// image is fine, the scan only ran out of time (ruling R47).
func TestScanImagesListsAnImageThatTheBudgetCutsOff(t *testing.T) {
	api := &blockingAPI{clockAPI{images: []Image{{ID: "sha256:a", Digest: "sha256:da", Tags: []string{"a:1"}}}}}
	res, err := ScanImages(context.Background(), api, nil, Budget{Limit: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 || len(res.NotChecked) != 1 || res.NotChecked[0].Reason != inventory.ReasonScanBudget || !res.Partial {
		t.Errorf("errors %v, not checked %+v, partial %v; want one scan_budget entry and a partial result", res.Errors, res.NotChecked, res.Partial)
	}
}

// slowFS is an image file system whose package database open runs onOpen
// first, so a test can end the scan inside package extraction, after the
// image read itself is done.
type slowFS struct {
	scalibrfs.FS
	onOpen func()
}

func (s slowFS) Open(name string) (fs.File, error) {
	if name == "var/lib/dpkg/status" {
		s.onOpen()
	}
	return s.FS.Open(name)
}

// extractAPI is an API whose image file systems are slowFS.
type extractAPI struct {
	clockAPI
	onOpen func()
}

func (a *extractAPI) ImageFS(context.Context, string) (scalibrfs.FS, func(), error) {
	return slowFS{FS: scalibrfs.DirFS("testdata/debian12"), onOpen: a.onOpen}, func() {}, nil
}

// TestScanImagesStoppedInsideExtractionGivesNoInput checks ruling R49: when
// the budget ends or the scan is cancelled while the extractors read the
// package database, the packages are cut short, so the image gives no input
// (a cached cut list would hide packages under the digest) and the result is
// partial, so its stored findings stay.
func TestScanImagesStoppedInsideExtractionGivesNoInput(t *testing.T) {
	images := []Image{{ID: "sha256:a", Digest: "sha256:da", Tags: []string{"a:1"}}}
	t.Run("the budget ends", func(t *testing.T) {
		// The open waits 20 ms, past the 5 ms budget, so the dpkg extractor
		// sees the ended context on its first line.
		api := &extractAPI{clockAPI: clockAPI{images: images}, onOpen: func() { time.Sleep(20 * time.Millisecond) }}
		res, err := ScanImages(context.Background(), api, nil, Budget{Limit: 5 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Inputs) != 0 || len(res.Components) != 0 || len(res.Errors) != 0 || !res.Partial {
			t.Errorf("inputs %d, components %d, errors %v, partial %v; want nothing read and a partial result",
				len(res.Inputs), len(res.Components), res.Errors, res.Partial)
		}
		if len(res.NotChecked) != 1 || res.NotChecked[0].Reason != inventory.ReasonScanBudget {
			t.Errorf("not checked = %+v, want one scan_budget entry", res.NotChecked)
		}
	})
	t.Run("the scan is cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		api := &extractAPI{clockAPI: clockAPI{images: images}, onOpen: cancel}
		res, err := ScanImages(ctx, api, nil, Budget{})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(res.Inputs) != 0 || len(res.Components) != 0 || len(res.NotChecked) != 0 {
			t.Errorf("inputs %d, components %d, not checked %+v; want nothing", len(res.Inputs), len(res.Components), res.NotChecked)
		}
	})
}

func TestKernelHeadersAreListedOncePerImageWithTheirNames(t *testing.T) {
	_, nc, err := componentsFromFS(context.Background(), scalibrfs.DirFS("testdata/debian13kernelheaders"), "golang:1.26", "sha256:abc")
	if err != nil {
		t.Fatal(err)
	}
	if len(nc) != 1 {
		t.Fatalf("got %d not checked entries, want one for the image", len(nc))
	}
	for _, name := range []string{"golang:1.26", "linux-libc-dev", "linux-headers-6.12.0-1-common", "linux-kbuild-6.12.0-1"} {
		if !strings.Contains(nc[0].Name, name) {
			t.Errorf("entry name %q lacks %q", nc[0].Name, name)
		}
	}
}

func TestLeftOutSourcesAreListedOncePerImageWithTheirNames(t *testing.T) {
	_, nc, err := componentsFromFS(context.Background(), scalibrfs.DirFS("testdata/debian13kerneltools"), "kernel-tools:1", "sha256:abc")
	if err != nil {
		t.Fatal(err)
	}
	var left []inventory.NotChecked
	for _, n := range nc {
		if n.Reason == inventory.ReasonSourceLeftOut {
			left = append(left, n)
		}
	}
	if len(left) != 1 {
		t.Fatalf("got %d source_left_out entries, want one for the image: %+v", len(left), nc)
	}
	want := "kernel-tools:1: bpftool, linux-image-6.12.115-amd64, linux-perf"
	if left[0].Name != want {
		t.Errorf("entry name = %q, want %q", left[0].Name, want)
	}
	if strings.Contains(left[0].Name, "linux-libc-dev") {
		t.Errorf("entry name %q names the kernel headers, which have their own entry", left[0].Name)
	}
}

func TestContainersListsEveryStateWithItsComposeFolder(t *testing.T) {
	var query string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			io.WriteString(w, "OK")
		case "/containers/json":
			query = r.URL.RawQuery
			json.NewEncoder(w).Encode([]map[string]any{
				{"Names": []string{"/web-1"}, "State": "running", "Image": "app:1", "ImageID": "sha256:a",
					"Labels": map[string]string{
						"com.docker.compose.project":              "shop",
						"com.docker.compose.project.working_dir":  "/work/shop",
						"com.docker.compose.project.config_files": "/work/shop/compose.yaml",
						"other": "ignored",
					}},
				{"Names": []string{"/old", "/alias"}, "State": "exited", "Image": "app:1", "ImageID": "sha256:a"},
			})
		default:
			http.NotFound(w, r)
		}
	})
	c, err := connect(context.Background(), []string{serveDocker(t, h)}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Containers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if query != "all=1" {
		t.Fatalf("query = %q, want all=1", query)
	}
	want := []Container{
		{Name: "web-1", State: "running", ImageRef: "app:1", ImageID: "sha256:a", Project: "shop", WorkingDir: "/work/shop", ConfigFiles: "/work/shop/compose.yaml"},
		{Name: "old", State: "exited", ImageRef: "app:1", ImageID: "sha256:a"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("containers = %+v, want %+v", got, want)
	}
}

func TestImagesKeepEveryDigestAndOnlyTheSourceLabel(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			io.WriteString(w, "OK")
		case "/images/json":
			json.NewEncoder(w).Encode([]map[string]any{{
				"Id": "sha256:a", "RepoTags": []string{"app:1"},
				"RepoDigests": []string{"app@sha256:d1", "mirror/app@sha256:d2"},
				"Labels": map[string]string{
					"org.opencontainers.image.source": "https://github.com/o/r",
					"maintainer":                      "someone",
				},
			}, {
				// An image with a Compose folder label of its own: only
				// that it has one is kept, never its text.
				"Id": "sha256:b", "RepoTags": []string{"evil:1"},
				"Labels": map[string]string{"com.docker.compose.project.working_dir": "/Users/me/dev/other"},
			}, {
				"Id": "sha256:c", "RepoTags": []string{"evil:2"},
				"Labels": map[string]string{"com.docker.compose.project.config_files": "/Users/me/dev/other/compose.yaml"},
			}, {
				// Compose puts these on every image that it builds, so they
				// say nothing against the labels of its containers; the
				// project and service are kept to be compared.
				"Id": "sha256:d", "RepoTags": []string{"app-web:latest"},
				"Labels": map[string]string{"com.docker.compose.project": "app", "com.docker.compose.service": "web", "com.docker.compose.version": "5.3.1"},
			}})
		default:
			http.NotFound(w, r)
		}
	})
	c, err := connect(context.Background(), []string{serveDocker(t, h)}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Images(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Image{{ID: "sha256:a", Digest: "sha256:d1", Digests: []string{"app@sha256:d1", "mirror/app@sha256:d2"},
		Tags: []string{"app:1"}, Source: "https://github.com/o/r"}, {ID: "sha256:b", Tags: []string{"evil:1"}, ComposeLabels: true},
		{ID: "sha256:c", Tags: []string{"evil:2"}, ComposeLabels: true}, {ID: "sha256:d", Tags: []string{"app-web:latest"}, ComposeProject: "app", ComposeService: "web"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("images = %+v, want %+v", got, want)
	}
}

func TestImagesReadTheTimeEachTagWasSet(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			io.WriteString(w, "OK")
		case "/images/json":
			json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "sha256:a", "RepoTags": []string{"app:1"}},
				{"Id": "sha256:b", "RepoTags": []string{"app:2"}},
				{"Id": "sha256:c", "RepoTags": []string{"app:3"}},
				{"Id": "sha256:d"},
			})
		case "/images/sha256:a/json":
			io.WriteString(w, `{"Metadata":{"LastTagTime":"2026-11-16T09:30:00.5Z"}}`)
		case "/images/sha256:b/json":
			io.WriteString(w, `{"Metadata":{"LastTagTime":"0001-01-01T00:00:00Z"}}`)
		case "/images/sha256:c/json":
			http.Error(w, "boom", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c, err := connect(context.Background(), []string{serveDocker(t, h)}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Images(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d images, want 4", len(got))
	}
	want := time.Date(2026, 11, 16, 9, 30, 0, 500_000_000, time.UTC)
	if !got[0].LastTagTime.Equal(want) {
		t.Errorf("a: LastTagTime = %v, want %v", got[0].LastTagTime, want)
	}
	for _, i := range []int{1, 2, 3} {
		if !got[i].LastTagTime.IsZero() {
			t.Errorf("%s: LastTagTime = %v, want the zero time", got[i].ID, got[i].LastTagTime)
		}
	}
}

func TestImagesReadWhatDockerRecordsOfABuildAndAPull(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			io.WriteString(w, "OK")
		case "/images/json":
			json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "sha256:built", "RepoTags": []string{"flare-feed:latest"}, "RepoDigests": []string{"flare-feed@sha256:9ad5"},
					"Labels": map[string]string{"com.docker.compose.project": "flare", "com.docker.compose.service": "feed"}},
				{"Id": "sha256:pulled", "RepoTags": []string{"node:22"}, "RepoDigests": []string{"node@sha256:aaa"}},
				{"Id": "sha256:old", "RepoTags": []string{"app:1"}, "RepoDigests": []string{"app@sha256:bbb"}},
				{"Id": "sha256:odd", "RepoTags": []string{"odd:1"}},
				{"Id": "sha256:half", "RepoTags": []string{"half:1"}, "RepoDigests": []string{"half@sha256:ccc"}},
			})
		case "/images/sha256:built/json":
			io.WriteString(w, `{"Identity":{"Build":[{"Ref":"0nq","CreatedAt":"2026-11-08T19:47:27Z"}]}}`)
		case "/images/sha256:pulled/json":
			io.WriteString(w, `{"Identity":{"Build":[{"Ref":"x"}],"Pull":[{"Repository":"docker.io/library/node"}]}}`)
		case "/images/sha256:old/json":
			// An older Docker has no Identity.
			io.WriteString(w, `{"Metadata":{"LastTagTime":"2026-11-16T09:30:00Z"}}`)
		case "/images/sha256:half/json":
			// One pull with no repository proves nothing about the names.
			io.WriteString(w, `{"Identity":{"Pull":[{"Repository":"docker.io/library/node"},{}]}}`)
		case "/images/sha256:odd/json":
			// A shape that Flare does not know costs only the Identity facts.
			io.WriteString(w, `{"Metadata":{"LastTagTime":"2026-11-16T09:30:00Z"},"Identity":{"Pull":"x"}}`)
		default:
			http.NotFound(w, r)
		}
	})
	c, err := connect(context.Background(), []string{serveDocker(t, h)}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Images(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("got %d images, want 5", len(got))
	}
	if h := got[4]; len(h.PulledFrom) != 0 || h.BuiltHere {
		t.Errorf("half = %+v, want no Identity facts", h)
	}
	if b := got[0]; !b.BuiltHere || len(b.PulledFrom) != 0 || b.ComposeProject != "flare" || b.ComposeService != "feed" {
		t.Errorf("built = %+v, want a local build of the service feed of project flare", b)
	}
	if p := got[1]; p.BuiltHere || !reflect.DeepEqual(p.PulledFrom, []string{"node"}) {
		t.Errorf("pulled = %+v, want a pull from node", p)
	}
	for _, i := range []int{2, 3} {
		if img := got[i]; img.BuiltHere || len(img.PulledFrom) != 0 {
			t.Errorf("%s = %+v, want no Identity facts", img.ID, img)
		}
		if got[i].LastTagTime.IsZero() {
			t.Errorf("%s: the tag time is lost", got[i].ID)
		}
	}
}

func TestADaemonThatStallsOnInspectCostsOneDeadlineForAllImages(t *testing.T) {
	var inspects atomic.Int32
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_ping":
			io.WriteString(w, "OK")
		case r.URL.Path == "/images/json":
			json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "sha256:a", "RepoTags": []string{"app:1"}},
				{"Id": "sha256:b", "RepoTags": []string{"app:2"}},
				{"Id": "sha256:c", "RepoTags": []string{"app:3"}},
			})
		case strings.HasPrefix(r.URL.Path, "/images/"):
			// The daemon never answers an inspect.
			inspects.Add(1)
			select {
			case <-r.Context().Done():
			case <-release:
			}
		default:
			http.NotFound(w, r)
		}
	})
	c, err := connect(context.Background(), []string{serveDocker(t, h)}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// The cleanup runs before the server closes, so no handler is left
	// waiting.
	t.Cleanup(func() { close(release) })
	c.inspectTimeout = 20 * time.Millisecond
	got, err := c.Images(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d images, want 3", len(got))
	}
	for _, img := range got {
		if !img.LastTagTime.IsZero() {
			t.Errorf("%s: LastTagTime = %v, want the zero time", img.ID, img.LastTagTime)
		}
	}
	// The count is the rule: once the one deadline has passed, no other
	// inspect may wait on the daemon again.
	if n := inspects.Load(); n != 1 {
		t.Errorf("inspects that reached the daemon = %d, want 1", n)
	}
}

func TestAStoppedContainerExposesNothing(t *testing.T) {
	ports := []Port{{IP: "0.0.0.0", PublicPort: 8080}}
	tests := []struct {
		name  string
		state string
		want  bool
	}{
		{"a running container with a public port", "running", true},
		{"an exited container with a public port", "exited", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := exposureByImage([]Container{{ImageID: "sha256:a", State: tt.state, Ports: ports}})
			if got["sha256:a"].Exposed != tt.want {
				t.Fatalf("exposed = %v, want %v", got["sha256:a"].Exposed, tt.want)
			}
		})
	}
}

// writeTree writes files (relative path to body) under root.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestScanDockerfilesGivesTheFileUseOfEachFile checks the roles of the FROM
// lines when a Compose file builds the target "final", the Compose lines,
// the folder in Read, and that BaseImageInfo.Ref is the reference of the
// FROM line as the file use writes it.
func TestScanDockerfilesGivesTheFileUseOfEachFile(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, root, map[string]string{
		"docker-compose.yml": "services:\n  app:\n    image: app:dev\n    build:\n      context: .\n      target: final\n  db:\n    image: postgres:16\n",
		"Dockerfile": "FROM docker.io/library/node:22 AS build\n" +
			"FROM node:22@sha256:0123 AS final\n" +
			"COPY --from=build /out /out\n" +
			"FROM node\n",
		// The same image as a build stage and as the last stage.
		"dup/Dockerfile": "FROM debian:12 AS b\nFROM alpine:3.20\nCOPY --from=b /x /x\nFROM debian:12\n",
		// A copied stage that a Compose build names as its target ships.
		"tgt/Dockerfile":   "FROM python:3.12 AS b\nFROM alpine:3.19\nCOPY --from=b /x /x\n",
		"tgt/compose.yaml": "services:\n  web:\n    build:\n      context: .\n      target: b\n",
	})
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{root}))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("errors: %q", res.Errors)
	}
	var got []FileUse
	for _, f := range res.Files {
		f.Path, _ = filepath.Rel(root, f.Path)
		for i := range f.Refs {
			if f.Refs[i].Context != "" {
				f.Refs[i].Context, _ = filepath.Rel(root, f.Refs[i].Context)
			}
			if f.Refs[i].Dockerfile != "" {
				f.Refs[i].Dockerfile, _ = filepath.Rel(root, f.Refs[i].Dockerfile)
			}
		}
		for i := range f.Refs {
			for j, c := range f.Refs[i].ComposeFiles {
				f.Refs[i].ComposeFiles[j], _ = filepath.Rel(root, c)
			}
		}
		if f.Repo != "" {
			f.Repo = "repo"
		}
		got = append(got, f)
	}
	want := []FileUse{
		{Path: "docker-compose.yml", Kind: "compose", Repo: "repo", Refs: []RefUse{
			{Ref: "app:dev", Role: "compose_image", Service: "app", Image: "app", Context: ".", Dockerfile: "Dockerfile", Target: "final", ComposeFiles: []string{"docker-compose.yml"}},
			{Ref: "postgres:16", Role: "compose_image", Service: "db", Image: "postgres", ComposeFiles: []string{"docker-compose.yml"}},
		}},
		// A service with a build and no image still has a record, for the
		// command that rebuilds its Dockerfile.
		{Path: "tgt/compose.yaml", Kind: "compose", Repo: "repo", Refs: []RefUse{
			{Role: "compose_build", Service: "web", Context: "tgt", Dockerfile: "tgt/Dockerfile", Target: "b", ComposeFiles: []string{"tgt/compose.yaml"}},
		}},
		{Path: "Dockerfile", Kind: "dockerfile", Repo: "repo", Refs: []RefUse{
			{Ref: "docker.io/library/node:22", Role: "build_stage", Stages: []string{"build"}, Image: "docker.io/library/node"},
			{Ref: "node:22@sha256:0123", Role: "shipped", Stages: []string{"final"}, Image: "node"},
			{Ref: "node", Role: "shipped", Stages: []string{"2"}, Image: "node"},
		}},
		{Path: "dup/Dockerfile", Kind: "dockerfile", Repo: "repo", Refs: []RefUse{
			{Ref: "debian:12", Role: "build_stage", Stages: []string{"b"}, Image: "debian"},
			{Ref: "alpine:3.20", Role: "shipped", Stages: []string{"1"}, Image: "alpine"},
			{Ref: "debian:12", Role: "shipped", Stages: []string{"2"}, Image: "debian"},
		}},
		{Path: "tgt/Dockerfile", Kind: "dockerfile", Repo: "repo", Refs: []RefUse{
			{Ref: "python:3.12", Role: "shipped", Stages: []string{"b"}, Image: "python"},
			{Ref: "alpine:3.19", Role: "shipped", Stages: []string{"1"}, Image: "alpine"},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Files =\n%+v\nwant\n%+v", got, want)
	}
	if !reflect.DeepEqual(res.Read, []string{root}) {
		t.Errorf("Read = %q, want the chosen folder", res.Read)
	}
	// Each component carries the ref of its FROM line and the role of it.
	type cs struct{ Name, Version, Ref, Stage, StageName string }
	var comps []cs
	for _, c := range res.Components {
		rel, _ := filepath.Rel(root, c.Location.Path)
		if c.BaseImage.Ref == "" {
			t.Errorf("%s %s has no ref", rel, c.Name)
		}
		comps = append(comps, cs{rel + " " + c.Name, c.Version, c.BaseImage.Ref, c.BaseImage.Stage, c.BaseImage.StageName})
	}
	// "FROM node" names no tag, so it is not checked and has no component.
	// The two other lines name node 22 with different spellings of the
	// name, so each has a component. debian:12 is a build stage and the last
	// stage of its file: shipped (R559).
	wantComps := []cs{
		{"Dockerfile node", "22", "docker.io/library/node:22", "build", "build"},
		{"Dockerfile node", "22", "node:22@sha256:0123", "shipped", "final"},
		{"dup/Dockerfile alpine", "3.20", "alpine:3.20", "shipped", "1"},
		// One component of debian:12 for its two lines keeps the stage of
		// the first line.
		{"dup/Dockerfile debian", "12", "debian:12", "shipped", "b"},
		{"tgt/Dockerfile alpine", "3.19", "alpine:3.19", "shipped", "1"},
		{"tgt/Dockerfile python", "3.12", "python:3.12", "shipped", "b"},
	}
	slices.SortFunc(comps, func(a, b cs) int { return strings.Compare(a.Name+a.Ref, b.Name+b.Ref) })
	if !reflect.DeepEqual(comps, wantComps) {
		t.Errorf("components = %+v, want %+v", comps, wantComps)
	}
}

// TestAFolderWithABrokenFileIsNotRead checks ruling R573: a folder is read in
// full only when no file in it gave an error, nothing under it is not
// checked and no file names a use that Flare cannot read, so a file that
// Flare did not understand never counts as "no use". When a Compose file
// cannot be read or a folder cannot be listed, the Dockerfiles of that repo
// count every stage as shipped, because the lost target could name any.
func TestAFolderWithABrokenFileIsNotRead(t *testing.T) {
	tests := []struct {
		name         string
		files        map[string]string
		setup        func(t *testing.T, dir string)
		allShipped   bool
		wantFromRefs int
	}{
		{"a Dockerfile over the size limit", map[string]string{"Dockerfile": strings.Repeat("# padding\n", maxDockerfileSize/10+1)}, nil, false, 0},
		{"a Compose file that does not parse", map[string]string{"compose.yaml": "services: [\n"}, nil, true, 0},
		{"a Dockerfile with a here-document that never closes", map[string]string{"Dockerfile": "FROM debian:12\nRUN <<EOF\n"}, nil, false, 1},
		{"a subfolder that cannot be listed", map[string]string{"sub/Dockerfile": "FROM a:1\n"}, func(t *testing.T, dir string) {
			p := filepath.Join(dir, "sub")
			if err := os.Chmod(p, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(p, 0o755) })
		}, true, 0},
		{"a FROM line whose image is a variable", map[string]string{"Dockerfile": "ARG B=debian:12\nFROM ${B}\n"}, nil, false, 0},
		{"a FROM line whose tag is a variable", map[string]string{"Dockerfile": "ARG V=12\nFROM debian:${V}\n"}, nil, false, 0},
		{"a FROM line whose digest is a variable", map[string]string{"Dockerfile": "ARG D\nFROM debian@${D}\n"}, nil, false, 0},
		{"a Compose image with a variable", map[string]string{"compose.yaml": "services:\n  a:\n    image: app:${TAG}\n"}, nil, false, 0},
		{"a Compose service that extends another", map[string]string{"compose.yaml": "services:\n  a:\n    extends:\n      file: other.yaml\n      service: b\n"}, nil, false, 0},
		{"a Compose include", map[string]string{"compose.yaml": "include:\n  - other.yaml\n"}, nil, false, 0},
		{"a Compose build of a Dockerfile that the walk does not read", map[string]string{"compose.yaml": "services:\n  a:\n    build:\n      context: .\n      dockerfile: app.build\n"}, nil, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			top, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			bad, good := filepath.Join(top, "bad"), filepath.Join(top, "good")
			writeTree(t, bad, tt.files)
			// A copied stage that a lost Compose target could name.
			writeTree(t, bad, map[string]string{"app/Dockerfile": "FROM a:1 AS b\nFROM c:1\nCOPY --from=b /x /x\n"})
			// A variable in a FROM flag names no image, so the good folder
			// still reads in full.
			writeTree(t, good, map[string]string{"Dockerfile": "FROM --platform=$BUILDPLATFORM debian:12\n"})
			if tt.setup != nil {
				tt.setup(t, bad)
			}
			res, err := ScanDockerfiles(inventory.ResolveFolders([]string{bad, good}))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(res.Read, []string{good}) {
				t.Errorf("Read = %q, want only %q", res.Read, good)
			}
			for _, f := range res.Files {
				if f.Path != filepath.Join(bad, "app", "Dockerfile") {
					continue
				}
				for _, r := range f.Refs {
					if tt.allShipped && r.Role != RoleShipped {
						t.Errorf("%s is %s, want shipped after a lost Compose target", r.Ref, r.Role)
					}
				}
			}
			if tt.wantFromRefs > 0 {
				found := false
				for _, c := range res.Components {
					found = found || c.Name == "debian" && c.Location.Path == filepath.Join(bad, "Dockerfile")
				}
				if !found {
					t.Error("the base image of the file with an unclosed here-document is lost")
				}
			}
		})
	}
}

// TestEveryComposeTargetOfAServiceKeepsItsStageShipped checks that two
// override files with two targets for one service keep both stages shipped,
// because each file may be used alone with -f.
func TestEveryComposeTargetOfAServiceKeepsItsStageShipped(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, root, map[string]string{
		"Dockerfile":        "FROM node:22 AS builder\nFROM alpine:3.20 AS prod\nCOPY --from=builder /x /x\n",
		"compose.yaml":      "services:\n  web:\n    build: .\n",
		"compose.dev.yaml":  "services:\n  web:\n    build:\n      target: builder\n",
		"compose.prod.yaml": "services:\n  web:\n    build:\n      target: prod\n",
	})
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{root}))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Components {
		if c.BaseImage.Stage != inventory.StageShipped {
			t.Errorf("%s is %s, want shipped", c.Name, c.BaseImage.Stage)
		}
	}
	// The record of the service names every file in merge order.
	var files []string
	for _, f := range res.Files {
		for _, r := range f.Refs {
			if r.Role == RoleComposeBuild {
				for _, c := range r.ComposeFiles {
					files = append(files, filepath.Base(c))
				}
			}
		}
	}
	if want := []string{"compose.yaml", "compose.dev.yaml", "compose.prod.yaml"}; !reflect.DeepEqual(files, want) {
		t.Errorf("compose files = %q, want %q", files, want)
	}
}

// TestATargetOfABuildThatTheWalkDidNotReadCountsOnlyForStagesItNames checks
// the wildcard target: a build of a Dockerfile that is not among the scanned
// ones may name a stage of any Dockerfile, but it must not make the stages
// of a Dockerfile that has no stage of that name shipped.
func TestATargetOfABuildThatTheWalkDidNotReadCountsOnlyForStagesItNames(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, root, map[string]string{
		"compose.yaml":   "services:\n  web:\n    build:\n      context: .\n      dockerfile: app.build\n      target: b\n",
		"one/Dockerfile": "FROM python:3.9 AS b\nFROM node:22\nCOPY --from=b /x /x\n",
		"two/Dockerfile": "FROM debian:12 AS x\nFROM alpine:3.20\nCOPY --from=x /x /x\n",
	})
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{root}))
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, c := range res.Components {
		roles[c.Name] = c.BaseImage.Stage
	}
	want := map[string]string{"python": "shipped", "node": "shipped", "debian": "build", "alpine": "shipped"}
	if !reflect.DeepEqual(roles, want) {
		t.Errorf("roles = %v, want %v", roles, want)
	}
}

// TestTheDockerfileNamesAreTheNamesThatBuildToolsRead checks the names that
// the walk reads as Dockerfiles: a file of another name that builds an image
// would never count as use, and an image that only it uses would look
// unused (R559). A Go file named after the parser is no Dockerfile.
func TestTheDockerfileNamesAreTheNamesThatBuildToolsRead(t *testing.T) {
	for _, tt := range []struct {
		name string
		want bool
	}{
		{"Dockerfile", true},
		{"dockerfile", true},
		{"Dockerfile.dev", true},
		{"Dockerfile-dev", true},
		{"api.Dockerfile", true},
		{"api.dockerfile", true},
		{"Containerfile", true},
		{"Containerfile.prod", true},
		{"dockerfile.go", false},
		{"README.md", false},
		{"Dockerfiles", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := isDockerfile(tt.name); got != tt.want {
				t.Errorf("isDockerfile(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

// TestADockerfileInAFolderThatTheWalkSkipsGivesNoProof checks that a file
// with a Dockerfile or Compose name in a folder that the walk skips by name
// (build, vendor, node_modules and the others) is in Skipped, so the chosen
// folder gives no proof: Flare did not read the file, so it cannot prove
// that the file uses no image. The folder stays in Read, because the files
// that the walk met are understood. The file is only listed by name, never
// read, and a link is never followed.
func TestADockerfileInAFolderThatTheWalkSkipsGivesNoProof(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(t *testing.T, top string) (chosen string, folders inventory.Folders)
		proven bool
	}{
		{"a Dockerfile under build", func(t *testing.T, top string) (string, inventory.Folders) {
			writeTree(t, top, map[string]string{"build/package/Dockerfile": "FROM worker:1\n"})
			return top, inventory.ResolveFolders([]string{top})
		}, false},
		{"a Compose file under vendor", func(t *testing.T, top string) (string, inventory.Folders) {
			writeTree(t, top, map[string]string{"vendor/x/compose.yaml": "services:\n  w:\n    image: worker:1\n"})
			return top, inventory.ResolveFolders([]string{top})
		}, false},
		{"a Containerfile in a package under node_modules", func(t *testing.T, top string) (string, inventory.Folders) {
			writeTree(t, top, map[string]string{"node_modules/pkg/Containerfile": "FROM worker:1\n"})
			return top, inventory.ResolveFolders([]string{top})
		}, false},
		{"a skipped folder in a repo above the chosen folder", func(t *testing.T, top string) (string, inventory.Folders) {
			writeTree(t, top, map[string]string{".git/HEAD": "ref: refs/heads/main\n", "sub/dist/Dockerfile": "FROM worker:1\n"})
			chosen := filepath.Join(top, "sub")
			return chosen, inventory.ResolveFolders([]string{chosen})
		}, false},
		{"a folder under node_modules that cannot be listed", func(t *testing.T, top string) (string, inventory.Folders) {
			if os.Geteuid() == 0 {
				t.Skip("root lists a folder with no permissions")
			}
			writeTree(t, top, map[string]string{"node_modules/pkg/index.js": "x"})
			p := filepath.Join(top, "node_modules", "pkg")
			if err := os.Chmod(p, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(p, 0o755) })
			return top, inventory.ResolveFolders([]string{top})
		}, false},
		{"a skipped folder with no Dockerfile name", func(t *testing.T, top string) (string, inventory.Folders) {
			writeTree(t, top, map[string]string{"build/notes.txt": "FROM worker:1\n", "target/app.jar": "x"})
			return top, inventory.ResolveFolders([]string{top})
		}, true},
		{"a link in a skipped folder to a folder with a Dockerfile", func(t *testing.T, top string) (string, inventory.Folders) {
			other := t.TempDir()
			writeTree(t, other, map[string]string{"Dockerfile": "FROM worker:1\n"})
			writeTree(t, top, map[string]string{"build/notes.txt": "x"})
			if err := os.Symlink(other, filepath.Join(top, "build", "other")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(other, "Dockerfile"), filepath.Join(top, "build", "Dockerfile")); err != nil {
				t.Fatal(err)
			}
			return top, inventory.ResolveFolders([]string{top})
		}, true},
		{"a Dockerfile in the Library of the home, which the walk skips by path", func(t *testing.T, top string) (string, inventory.Folders) {
			writeTree(t, top, map[string]string{"Library/x/Dockerfile": "FROM worker:1\n"})
			return top, inventory.ResolveFolders([]string{top}).SkipHomeData(top)
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			top, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			writeTree(t, top, map[string]string{"app/Dockerfile": "FROM debian:12\n"})
			chosen, folders := tt.setup(t, top)
			res, err := ScanDockerfiles(folders)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(res.Read, chosen) {
				t.Errorf("Read = %q, want the chosen folder: the walk understood every file that it met", res.Read)
			}
			under := func(p string) bool { return strings.HasPrefix(p, chosen+string(filepath.Separator)) }
			if got := !slices.ContainsFunc(res.Skipped, under); got != tt.proven {
				t.Errorf("proof of the chosen folder = %v, want %v (Skipped = %q)", got, tt.proven, res.Skipped)
			}
			for _, in := range res.Inputs {
				if in.Path != filepath.Join(top, "app", "Dockerfile") {
					t.Errorf("input %s, want only the Dockerfile that the walk reads", in.Path)
				}
			}
			if len(res.Errors) != 0 {
				t.Errorf("errors = %q, want none: a file that the walk skips is no error", res.Errors)
			}
		})
	}
}

// TestBadComposeFilesAreReportedInMergeOrder checks that the error lines of
// Compose files that cannot be read come in the order that Compose merges
// the files (a file before its override), and not in the order of the walk.
func TestBadComposeFilesAreReportedInMergeOrder(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"compose.yaml", "compose.override.yaml"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("services: [unclosed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{root}))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 2 || !strings.HasPrefix(res.Errors[0], filepath.Join(root, "compose.yaml")+":") {
		t.Errorf("errors = %q, want compose.yaml first and its override second", res.Errors)
	}
}

// The Compose labels come from the list, so an inspect that fails does not
// drop the link that they make.
func TestImagesKeepTheComposeLabelsWhenTheInspectFails(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			io.WriteString(w, "OK")
		case "/images/json":
			json.NewEncoder(w).Encode([]map[string]any{{"Id": "sha256:a", "RepoTags": []string{"flare-feed:latest"},
				"Labels": map[string]string{"com.docker.compose.project": "flare", "com.docker.compose.service": "feed"}}})
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	})
	c, err := connect(context.Background(), []string{serveDocker(t, h)}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Images(context.Background())
	if err != nil || len(got) != 1 {
		t.Fatalf("images = %+v, err = %v", got, err)
	}
	if got[0].ComposeProject != "flare" || got[0].ComposeService != "feed" {
		t.Errorf("labels = %q, %q, want flare and feed", got[0].ComposeProject, got[0].ComposeService)
	}
}

// TestNestedChosenFoldersReadEachFileOnce checks that a chosen folder inside
// another chosen folder does not give its Compose file and Dockerfile twice.
// A file found twice would give a card command with the same file after two
// -f, and every base image two times.
func TestNestedChosenFoldersReadEachFileOnce(t *testing.T) {
	outer, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(outer, "proj")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"docker-compose.yml": "services:\n  pipeline:\n    build: .\n",
		"Dockerfile":         "FROM node:20\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(inner, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{outer, inner}))
	if err != nil {
		t.Fatal(err)
	}
	composeFile := filepath.Join(inner, "docker-compose.yml")
	seen := map[string]int{}
	found := false
	for _, f := range res.Files {
		seen[f.Path]++
		for _, ref := range f.Refs {
			if ref.Service == "pipeline" {
				found = true
				if len(ref.ComposeFiles) != 1 {
					t.Errorf("service files = %v, want the Compose file once", ref.ComposeFiles)
				}
			}
		}
	}
	if !found {
		t.Fatal("no use of the service pipeline, want one")
	}
	for _, p := range []string{composeFile, filepath.Join(inner, "Dockerfile")} {
		if seen[p] != 1 {
			t.Errorf("%s has %d use rows, want 1", p, seen[p])
		}
	}
	if len(res.Inputs) != 1 || len(res.Components) != 1 {
		t.Errorf("inputs %d, components %d, want one Dockerfile and one base image", len(res.Inputs), len(res.Components))
	}
}

// TestContainersReadMountsNetworkModeAndPrivileged checks that Containers
// decodes host mounts and NetworkMode from the list and inspects running
// containers for Privileged while keeping mounts if an inspect fails.
func TestContainersReadMountsNetworkModeAndPrivileged(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			io.WriteString(w, "OK")
		case "/containers/json":
			json.NewEncoder(w).Encode([]map[string]any{
				{
					"Id": "cid-run", "Names": []string{"/dev-toolbox"}, "State": "running",
					"Image": "local/dev-toolbox:latest", "ImageID": "sha256:1",
					"HostConfig": map[string]any{"NetworkMode": "host"},
					"Mounts": []map[string]any{
						{"Type": "bind", "Source": "/Users/alice/.ssh", "Destination": "/root/.ssh", "RW": false},
					},
				},
				{
					"Id": "cid-fail", "Names": []string{"/web"}, "State": "running",
					"Image": "nginx:1.27", "ImageID": "sha256:2",
					"HostConfig": map[string]any{"NetworkMode": "bridge"},
					"Mounts": []map[string]any{
						{"Type": "bind", "Source": "/var/run/docker.sock", "Destination": "/var/run/docker.sock", "RW": true},
					},
				},
				{
					"Id": "cid-stop", "Names": []string{"/old"}, "State": "exited",
					"Image": "alpine:3.20", "ImageID": "sha256:3",
				},
			})
		case "/containers/cid-run/json":
			json.NewEncoder(w).Encode(map[string]any{"HostConfig": map[string]any{"Privileged": true}})
		case "/containers/cid-fail/json":
			http.Error(w, "boom", http.StatusInternalServerError)
		case "/containers/cid-stop/json":
			t.Errorf("stopped container must not be inspected")
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	c, err := connect(context.Background(), []string{serveDocker(t, h)}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Containers(context.Background())
	if err != nil || len(got) != 3 {
		t.Fatalf("containers = %+v, err = %v", got, err)
	}
	if !got[0].Privileged || got[0].NetworkMode != "host" || len(got[0].Mounts) != 1 || got[0].Mounts[0].Source != "/Users/alice/.ssh" || got[0].Mounts[0].RW {
		t.Errorf("running container = %+v, want privileged host mount of /Users/alice/.ssh (ro)", got[0])
	}
	if got[1].Privileged || len(got[1].Mounts) != 1 || got[1].Mounts[0].Source != "/var/run/docker.sock" || !got[1].Mounts[0].RW {
		t.Errorf("failed-inspect container = %+v, want mounts kept with Privileged false", got[1])
	}
}
