package docker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/osv-scalibr/artifact/image/layerscanning/image"
	cpb "github.com/google/osv-scalibr/binary/proto/config_go_proto"
	"github.com/google/osv-scalibr/extractor/filesystem"
	"github.com/google/osv-scalibr/extractor/filesystem/os/apk"
	apkmeta "github.com/google/osv-scalibr/extractor/filesystem/os/apk/metadata"
	"github.com/google/osv-scalibr/extractor/filesystem/os/dpkg"
	dpkgmeta "github.com/google/osv-scalibr/extractor/filesystem/os/dpkg/metadata"
	scalibrfs "github.com/google/osv-scalibr/fs"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// KindImage is the Input kind of a Docker image. Its Path is the image ID and
// its Fingerprint the registry digest, or the image ID for an image that has
// no registry digest.
const KindImage = "image"

// Result is what one Docker scan found.
type Result struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	// Errors names each image or file that could not be read and the
	// problem. One bad image never stops the scan.
	Errors []string
	// Inputs are the images or Dockerfiles that were read, for the cache of
	// the next scan.
	Inputs []inventory.Input
	// Partial says that an image in use was not read: a running container
	// uses an image that has lost its tag (a newer pull took the tag). Its
	// stored findings may still be true, so the scan must not count the
	// images as covered.
	Partial bool
	// Unread holds the folders inside the chosen folders that the
	// Dockerfile walk could not list (ruling R292). They are in NotChecked
	// or Errors too; the engine adds them to its folders, so that it covers
	// no path in them. The image scan leaves it empty.
	Unread inventory.Folders
	// Images and Containers are the lists that the scan read from Docker,
	// for the use of each image (a container in any state is a use).
	Images     []Image
	Containers []Container
	// Files holds the use of each Dockerfile and Compose file that the
	// Dockerfile walk read, and Read the chosen folders that it read in full
	// (ruling R573): the files that it met there are understood, so their
	// stored rows can be replaced. Skipped holds each file with a Dockerfile
	// or Compose name in a folder that the walk skips by name, such a folder
	// that cannot be listed in full, and each excluded folder that the walk
	// did not enter (ruling R843): a chosen folder that holds one
	// is in Read when the walk understood the rest, but it gives no proof
	// that no other file there uses an image.
	Files   []FileUse
	Read    []string
	Skipped []string
}

// API is what the image scan needs from Docker. *Client is the real one,
// over the socket; the engine tests and the golden cases give a fake, so that
// no test ever talks to the Docker of the Mac that runs it.
type API interface {
	Images(ctx context.Context) ([]Image, error)
	Containers(ctx context.Context) ([]Container, error)
	// ImageFS returns the final file system of one image and a function that
	// removes what reading it left on disk. The caller calls it when done.
	ImageFS(ctx context.Context, id string) (scalibrfs.FS, func(), error)
}

// Budget is the time that ScanImages may spend reading images (ruling R47).
// Each new image needs an export of the whole image, so a Mac with many new
// or large images could hold engine.lock for a long time; the images not
// reached are read by the next scans. A zero Limit means no limit. Now is the
// clock, time.Now when nil; tests give a fake one.
type Budget struct {
	Limit time.Duration
	Now   func() time.Time
}

// maxImageSize is the largest image that the scan exports. A larger image
// would need several gigabytes of temporary disk twice over (the export and
// the copy that layerscanning makes), so it is listed as not checked instead.
const maxImageSize = 2 << 30

// ScanImages reads the OS packages of each tagged local image. An image whose
// fingerprint is in the cache is not exported again; the others are exported
// one at a time (main design 11.1), so at most one image is on disk.
// Exposure comes from the running containers and is set on every scan, also
// for a cached image, because a container can start or stop without any
// change to the image. A nil cache means no cache.
//
// Reading stops when the budget is spent: each image that still needs a read
// is listed as scan_budget and the result is Partial, so its stored findings
// stay; a cached image is still given. An image whose read the end of the
// budget cuts off is listed the same way. When ctx ends, the result holds
// the images read so far with the error, so the caller can keep them.
func ScanImages(ctx context.Context, api API, cache inventory.Cache, budget Budget) (Result, error) {
	var res Result
	now := budget.Now
	if now == nil {
		now = time.Now
	}
	start := now()
	// One engine runs at a time (engine.lock), so a tarball of this name
	// that is still there was left by a scan that was killed.
	removeStaleTarballs()
	images, err := api.Images(ctx)
	if err != nil {
		return res, err
	}
	containers, err := api.Containers(ctx)
	if err != nil {
		// Without the containers Flare cannot tell which images are exposed,
		// and a guess either way would be wrong
		// (docs/conventions/doubt-means-not-sure.md).
		return res, err
	}
	res.Images = slices.Clone(images)
	res.Containers = containers
	exposed := exposureByImage(containers)
	running := map[string]bool{}
	for _, c := range containers {
		if c.State == stateRunning {
			running[c.ImageID] = true
		}
	}
	slices.SortFunc(images, func(a, b Image) int { return strings.Compare(a.ID, b.ID) })

	for _, img := range images {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if len(img.Tags) == 0 {
			// An untagged image is a replaced build or pull, and a finding
			// needs a name the person knows the image by. One that a
			// running container still uses is listed, because silence
			// about a running image would read as safe.
			if running[img.ID] {
				res.NotChecked = append(res.NotChecked, inventory.NotChecked{
					Kind: inventory.KindImagePackage, Name: img.ID, Location: img.ID, Reason: inventory.ReasonNoTag,
				})
				res.Partial = true
			}
			continue
		}
		tags := slices.Clone(img.Tags)
		slices.Sort(tags)
		ref := tags[0]
		fp := img.Digest
		if fp == "" {
			// A locally built image has no registry digest. Its ID is the
			// hash of its config, which changes with any change of content,
			// so it is a fingerprint too.
			fp = img.ID
		}
		if img.Size > maxImageSize {
			res.NotChecked = append(res.NotChecked, inventory.NotChecked{
				Kind: inventory.KindImagePackage, Name: ref, Location: fp, Reason: inventory.ReasonImageTooLarge,
			})
			continue
		}

		var in inventory.Input
		hit := false
		if cache != nil {
			in, hit = cache.Get(img.ID, fp)
		}
		if !hit {
			left := budget.Limit - now().Sub(start)
			if budget.Limit > 0 && left <= 0 {
				res.NotChecked = append(res.NotChecked, budgetEntry(ref, fp))
				res.Partial = true
				continue
			}
			rctx, cancel := ctx, context.CancelFunc(func() {})
			if budget.Limit > 0 {
				rctx, cancel = context.WithTimeout(ctx, left)
			}
			comps, nc, err := scanImage(rctx, api, img.ID, ref, fp)
			stopped := rctx.Err() != nil
			cancel()
			// Ruling R49: a read that the budget or a cancel stopped may be
			// cut short anywhere, inside the export or inside the package
			// database, whatever err says, so it gives no input: a cut list
			// cached under the digest would hide packages until the image
			// changes. At the end of the budget the image is listed and the
			// result is partial; a cancel returns what was read before it.
			if stopped {
				if err := ctx.Err(); err != nil {
					return res, err
				}
				res.NotChecked = append(res.NotChecked, budgetEntry(ref, fp))
				res.Partial = true
				continue
			}
			if err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s (%s): %v", ref, img.ID, err))
				continue
			}
			in = inventory.Input{Path: img.ID, Kind: KindImage, Fingerprint: fp, Components: comps, NotChecked: nc}
		}
		res.Inputs = append(res.Inputs, in)
		res.NotChecked = append(res.NotChecked, in.NotChecked...)
		ex := exposed[img.ID]
		for _, comp := range in.Components {
			comp.Exposure = ex
			res.Components = append(res.Components, comp)
		}
	}
	return res, nil
}

// budgetEntry is the not checked entry of an image that the budget did not
// reach.
func budgetEntry(ref, fp string) inventory.NotChecked {
	return inventory.NotChecked{Kind: inventory.KindImagePackage, Name: ref, Location: fp, Reason: inventory.ReasonScanBudget}
}

func scanImage(ctx context.Context, api API, id, ref, digest string) ([]inventory.Component, []inventory.NotChecked, error) {
	fsys, cleanup, err := api.ImageFS(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	defer cleanup()
	return componentsFromFS(ctx, fsys, ref, digest)
}

// tarballPattern names the temporary export of one image.
const tarballPattern = "flare-image-*.tar"

func removeStaleTarballs() {
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), tarballPattern))
	for _, p := range old {
		os.Remove(p)
	}
}

// ImageFS exports one image to a temporary tarball over the socket that
// Connect found and reads its final file system. layerscanning's
// FromLocalDockerImage is not used: it finds the daemon with the Docker SDK's
// FromEnv, which reads only DOCKER_HOST and otherwise uses
// /var/run/docker.sock, so it fails on a Docker Desktop that keeps its socket
// only in the home folder; it also has no timeout.
func (c *Client) ImageFS(ctx context.Context, id string) (scalibrfs.FS, func(), error) {
	f, err := os.CreateTemp("", tarballPattern)
	if err != nil {
		return nil, nil, err
	}
	tarPath := f.Name()
	// FromTarball copies the files it needs, so the tarball goes as soon as
	// it is loaded: two full copies of a large image are never on disk
	// while the extractors run.
	defer os.Remove(tarPath)
	saveErr := c.saveImage(ctx, id, f)
	if err := f.Close(); err != nil && saveErr == nil {
		saveErr = err
	}
	if saveErr != nil {
		return nil, nil, saveErr
	}
	img, err := image.FromTarball(tarPath, image.DefaultConfig())
	if err != nil {
		return nil, nil, err
	}
	return img.FS(), func() { img.CleanUp() }, nil
}

// fileAPI gives an extractor's FileRequired the path and size of a file.
type fileAPI struct {
	path string
	info fs.FileInfo
}

func (f fileAPI) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f fileAPI) Path() string               { return f.path }

// The package databases that the image scan reads. Only these paths are
// opened, instead of a walk of the whole image, because a walk of a large
// image would read thousands of files for nothing. distroless images keep
// one dpkg file per package in status.d. apk has moved its database between
// Alpine releases; the first path that exists is the one in use, and a
// merged /usr can make the others links to the same file.
var (
	dpkgStatus    = "var/lib/dpkg/status"
	dpkgStatusDir = "var/lib/dpkg/status.d"
	apkInstalled  = []string{"lib/apk/db/installed", "var/lib/apk/db/installed", "usr/lib/apk/db/installed"}
)

// componentsFromFS reads the dpkg and apk databases of an image file system
// and returns its OS packages, one component per source package. Debian and
// Alpine advisories name the source package (openssl), not each binary
// package built from it (libssl3, openssl), so the binaries collapse into
// their source.
//
// When ctx ends during the read, it returns the context error and nothing
// else: an extractor stopped by the context gives an error, and that is not
// an unparsed database but a list cut short (ruling R49).
func componentsFromFS(ctx context.Context, fsys scalibrfs.FS, imageRef, digest string) ([]inventory.Component, []inventory.NotChecked, error) {
	var nc []inventory.NotChecked
	notChecked := func(reason string) {
		nc = append(nc, inventory.NotChecked{
			Kind: inventory.KindImagePackage, Name: imageRef, Location: digest, Reason: reason,
		})
	}
	dpkgEx, err := dpkg.New(&cpb.PluginConfig{})
	if err != nil {
		notChecked(inventory.ReasonUnparsed)
		return nil, nc, nil
	}
	apkEx, err := apk.New(&cpb.PluginConfig{})
	if err != nil {
		notChecked(inventory.ReasonUnparsed)
		return nil, nc, nil
	}

	type job struct {
		path string
		ex   filesystem.Extractor
	}
	var jobs []job
	if exists(fsys, dpkgStatus) {
		jobs = append(jobs, job{dpkgStatus, dpkgEx})
	}
	if entries, err := fsys.ReadDir(dpkgStatusDir); err == nil {
		for _, e := range entries {
			// status.d holds a .md5sums file beside each package file. The
			// dpkg extractor declines it by name; giving it to the extractor
			// would turn every one into a false "unparsed" entry.
			if !e.IsDir() && !strings.HasSuffix(e.Name(), ".md5sums") {
				jobs = append(jobs, job{path.Join(dpkgStatusDir, e.Name()), dpkgEx})
			}
		}
	}
	for _, p := range apkInstalled {
		if exists(fsys, p) {
			jobs = append(jobs, job{p, apkEx})
			break
		}
	}
	if len(jobs) == 0 {
		// No database that Flare reads: a static or distroless image without
		// one, scratch, or an RPM distro. It is listed, so that no findings
		// never read as "safe" for it.
		notChecked(inventory.ReasonDistroNotInFeed)
		return nil, nc, nil
	}

	seen := map[string]bool{}
	var comps []inventory.Component
	unparsed, noRelease := false, false
	var headers, leftOut []string
	for _, j := range jobs {
		pkgs, err := extract(ctx, fsys, j.path, j.ex)
		if cerr := ctx.Err(); cerr != nil {
			return nil, nil, cerr
		}
		if err != nil {
			unparsed = true
			continue
		}
		for _, p := range pkgs {
			name, version := p.name, p.version
			if p.ecosystem == "" {
				// The extractor could not tell the distro (no os-release).
				unparsed = true
				continue
			}
			if !strings.Contains(p.ecosystem, ":") {
				// "Debian" or "Alpine" with no release: os-release has no
				// VERSION_ID (Debian testing or sid, a cut-down image). The
				// feed splits these distros by release, so no advisory can
				// be picked without a guess.
				noRelease = true
				continue
			}
			if isKernelHeaders(p) {
				if !slices.Contains(headers, p.binary) {
					headers = append(headers, p.binary)
				}
				continue
			}
			if feed.LeftOutSource(p.ecosystem, feedSource(p)) {
				// The feed has no record of this source, so a component
				// could never match and would read as safe (ruling R523,
				// which changes R517: a kernel image is no longer matched).
				if !slices.Contains(leftOut, p.binary) {
					leftOut = append(leftOut, p.binary)
				}
				continue
			}
			key := p.ecosystem + "\x00" + name + "\x00" + version
			if seen[key] {
				continue
			}
			seen[key] = true
			comps = append(comps, inventory.Component{
				Kind:      inventory.KindImagePackage,
				Ecosystem: p.ecosystem,
				Name:      name,
				Version:   version,
				SourceID:  imageRef,
				Location:  inventory.Location{ImageRef: imageRef, ImageDigest: digest},
			})
		}
	}
	if noRelease {
		notChecked(inventory.ReasonDistroNotInFeed)
	}
	if unparsed {
		notChecked(inventory.ReasonUnparsed)
	}
	if len(headers) > 0 {
		// One entry for the image, with the package names, so that the
		// person can see what was left out.
		slices.Sort(headers)
		nc = append(nc, inventory.NotChecked{
			Kind: inventory.KindImagePackage, Name: imageRef + ": " + strings.Join(headers, ", "),
			Location: digest, Reason: inventory.ReasonKernelHeaders,
		})
	}
	if len(leftOut) > 0 {
		slices.Sort(leftOut)
		nc = append(nc, inventory.NotChecked{
			Kind: inventory.KindImagePackage, Name: imageRef + ": " + strings.Join(leftOut, ", "),
			Location: digest, Reason: inventory.ReasonSourceLeftOut,
		})
	}
	slices.SortFunc(comps, func(a, b inventory.Component) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Version, b.Version)
	})
	return comps, nc, nil
}

func exists(fsys scalibrfs.FS, p string) bool {
	info, err := fsys.Stat(p)
	return err == nil && !info.IsDir()
}

type osPackage struct {
	ecosystem, name, version string
	// binary is the name of the package as the database lists it, before it
	// is turned into its source name.
	binary string
}

// isKernelHeaders says whether a package is a kernel header package of a
// Debian or Ubuntu image. These are built from the source package linux, so
// the CVEs of the kernel would match them, but a container runs on the host's
// kernel and headers hold no running code (ruling R517). The rule reads the
// binary name and also needs a source that starts with linux, so a package
// of another source is never skipped. A real kernel (linux-image-*) is not a
// header package; the feed leaves out its source, so it is listed with
// source_left_out instead (ruling R523).
// Alpine is left alone: its linux-headers package comes from its own origin
// linux-headers, and its kernel CVEs name linux-lts and the other kernels.
func isKernelHeaders(p osPackage) bool {
	if !strings.HasPrefix(p.ecosystem, "Debian:") && !strings.HasPrefix(p.ecosystem, "Ubuntu:") {
		return false
	}
	if !strings.HasPrefix(p.name, "linux") {
		return false
	}
	return p.binary == "linux-libc-dev" ||
		strings.HasPrefix(p.binary, "linux-headers-") ||
		strings.HasPrefix(p.binary, "linux-kbuild-")
}

// debianSignedKernel matches the source of a signed Debian kernel image,
// such as linux-signed-amd64 or linux-signed-5.10-amd64 (the signed build of
// linux-5.10). Its first group is the version part of the kernel source.
var debianSignedKernel = regexp.MustCompile(`^linux-signed(-[0-9]+\.[0-9]+)?-[a-z0-9]+$`)

// feedSource is the source name that the feed would file a package under.
// dpkg records a signed Debian kernel image (linux-image-*-amd64) with the
// source linux-signed-amd64, but the advisories name the kernel source
// linux, which the feed leaves out; without this the signed kernel would be
// a component that no record can ever match. The signed boot loader gets the
// same map, from shim-signed to shim. Ubuntu is not filtered (design 5b), so
// only Debian is mapped.
func feedSource(p osPackage) string {
	if strings.HasPrefix(p.ecosystem, "Debian:") {
		// shim-signed is the Microsoft-signed build of shim, whose advisories
		// name the source shim, which the feed leaves out.
		if p.name == "shim-signed" {
			return "shim"
		}
		if m := debianSignedKernel.FindStringSubmatch(p.name); m != nil {
			return "linux" + m[1]
		}
	}
	return p.name
}

// extract runs one extractor on one database file and maps each package to
// its source name and version. A dpkg binNMU (version 1.2-1+b1 from source
// 1.2-1) takes the source version, because the advisories use it.
func extract(ctx context.Context, fsys scalibrfs.FS, p string, ex filesystem.Extractor) ([]osPackage, error) {
	info, err := fsys.Stat(p)
	if err != nil {
		return nil, err
	}
	if !ex.FileRequired(fileAPI{path: p, info: info}) {
		return nil, errors.New("the extractor declines " + p)
	}
	f, err := fsys.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	inv, err := ex.Extract(ctx, &filesystem.ScanInput{FS: fsys, Path: p, Info: info, Reader: f})
	if err != nil {
		return nil, err
	}
	out := make([]osPackage, 0, len(inv.Packages))
	for _, pkg := range inv.Packages {
		op := osPackage{ecosystem: pkg.Ecosystem().String(), name: pkg.Name, version: pkg.Version, binary: pkg.Name}
		switch m := pkg.Metadata.(type) {
		case *dpkgmeta.Metadata:
			if m.SourceName != "" {
				op.name = m.SourceName
			}
			if m.SourceVersion != "" {
				op.version = m.SourceVersion
			}
		case *apkmeta.Metadata:
			if m.OriginName != "" {
				op.name = m.OriginName
			}
		}
		out = append(out, op)
	}
	return out, nil
}

// stateRunning is the State of a container that runs now. Only such a
// container publishes a port or keeps an untagged image listed.
const stateRunning = "running"

// exposureByImage says which images have a running container that publishes
// a port on an address other than loopback (engine design 5.4). A port bound
// to 127.0.0.1 or ::1 is reachable only from the Mac itself. When an image
// publishes several ports, the lowest one is the reason, so the result does
// not depend on the order of the containers.
func exposureByImage(cs []Container) map[string]inventory.Exposure {
	out := map[string]inventory.Exposure{}
	for _, c := range cs {
		if c.State != stateRunning {
			continue
		}
		for _, p := range c.Ports {
			if p.PublicPort <= 0 || isLoopback(p.IP) {
				continue
			}
			if cur, ok := out[c.ImageID]; ok && cur.Port <= p.PublicPort {
				continue
			}
			out[c.ImageID] = inventory.Exposure{
				Exposed: true,
				Reason:  fmt.Sprintf("container publishes port %d", p.PublicPort),
				Port:    p.PublicPort,
			}
		}
	}
	return out
}

// isLoopback treats an empty or unparsable address as reachable: a published
// port whose address Flare cannot read is exposed until shown otherwise.
func isLoopback(ip string) bool {
	if ip == "localhost" {
		return true
	}
	parsed := net.ParseIP(ip)
	return parsed != nil && parsed.IsLoopback()
}
