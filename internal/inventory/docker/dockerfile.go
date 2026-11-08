package docker

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// KindDockerfile is the Input kind of a Dockerfile. Its Fingerprint is the
// SHA-256 of the file.
const KindDockerfile = "dockerfile"

// maxDockerfileSize keeps a huge file that only has a Dockerfile name from
// using the engine's memory. A real Dockerfile is a few kilobytes.
const maxDockerfileSize = 1 << 20

// From is one base image that a Dockerfile builds on. Name is the image as
// written, without tag or digest ("docker.io/library/node"); Tag is "" when
// the line has none. Line is the line number of the FROM instruction.
type From struct {
	Name string
	Tag  string
	Line int
}

// ParseFrom returns the base images of a Dockerfile, in order. It skips
// "scratch" and a FROM that names an earlier build stage, because neither is
// an image from a registry. Comment lines are dropped and continuation lines
// joined as Docker does. A variable in the image is kept as written; the
// caller reports it as not checked.
func ParseFrom(r io.Reader) ([]From, error) {
	var out []From
	stages := map[string]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxDockerfileSize)
	lineNo, start := 0, 0
	var inst strings.Builder
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		// Docker drops comment lines, also inside a continued instruction.
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		// An empty line never ends an instruction: Docker skips it, also
		// inside a continued one.
		if trimmed == "" {
			continue
		}
		if inst.Len() == 0 {
			start = lineNo
		}
		if body, ok := strings.CutSuffix(trimmed, `\`); ok {
			inst.WriteString(body)
			inst.WriteByte(' ')
			continue
		}
		inst.WriteString(trimmed)
		if f, ok := parseFromInstruction(inst.String(), stages); ok {
			f.Line = start
			out = append(out, f)
		}
		inst.Reset()
	}
	if err := sc.Err(); err != nil {
		return out, err
	}
	if inst.Len() > 0 {
		if f, ok := parseFromInstruction(inst.String(), stages); ok {
			f.Line = start
			out = append(out, f)
		}
	}
	return out, nil
}

// parseFromInstruction reads one joined instruction. It records the stage
// name of every FROM, so that a later FROM of that name is not taken for an
// image. Stage names are not case sensitive in Docker.
func parseFromInstruction(inst string, stages map[string]bool) (From, bool) {
	fields := strings.Fields(inst)
	if len(fields) < 2 || !strings.EqualFold(fields[0], "FROM") {
		return From{}, false
	}
	args := fields[1:]
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		args = args[1:]
	}
	if len(args) == 0 {
		return From{}, false
	}
	ref := args[0]
	isStage := stages[strings.ToLower(ref)]
	if len(args) >= 3 && strings.EqualFold(args[1], "AS") {
		stages[strings.ToLower(args[2])] = true
	}
	if isStage || strings.EqualFold(ref, "scratch") {
		return From{}, false
	}
	name, tag := splitRef(ref)
	return From{Name: name, Tag: tag}, true
}

// splitRef splits an image reference into name and tag. A digest is dropped:
// it pins the image but says nothing about its release. The tag is after the
// last colon of the last path part, so a registry port
// ("localhost:5000/app") is not taken for a tag.
func splitRef(ref string) (name, tag string) {
	if i := strings.Index(ref, "@"); i >= 0 {
		ref = ref[:i]
	}
	slash := strings.LastIndex(ref, "/")
	if i := strings.LastIndex(ref, ":"); i > slash {
		return ref[:i], ref[i+1:]
	}
	return ref, ""
}

// BaseImage is a base image that maps to an endoflife.date product and cycle.
// Variant is the flavour of the tag after the version ("-alpine", "-slim"),
// kept so that the fix names the same flavour of a supported cycle. Pins to
// one OS release or build date ("alpine3.18", "bookworm", "20240101") are
// dropped from it, because a newer cycle is built on newer releases and a
// tag that keeps the old pin may not exist.
type BaseImage struct {
	Image   string // the official image name: "node", "debian"
	Product string // the endoflife.date product: "nodejs", "debian"
	Cycle   string // the endoflife.date cycle: "16", "3.9", "22.04"
	Variant string
	CycleIn string // where the reference names the cycle: inventory.BaseImageInfo.CycleIn
}

// eolProduct gives, for each official image Flare checks, its endoflife.date
// product and how many parts of the version name a cycle: Node.js and
// Debian cycles are the major version, the others major.minor.
var eolProduct = map[string]struct {
	product string
	parts   int
}{
	"debian": {"debian", 1},
	"ubuntu": {"ubuntu", 2},
	"alpine": {"alpine", 2},
	"node":   {"nodejs", 1},
	"python": {"python", 2},
	"golang": {"go", 2},
}

// codenames maps the Debian and Ubuntu release names used as tags to their
// endoflife.date cycles.
var codenames = map[string]map[string]string{
	"debian": {"jessie": "8", "stretch": "9", "buster": "10", "bullseye": "11", "bookworm": "12", "trixie": "13", "forky": "14"},
	"ubuntu": {"trusty": "14.04", "xenial": "16.04", "bionic": "18.04", "focal": "20.04", "jammy": "22.04", "noble": "24.04"},
}

var leadingVersion = regexp.MustCompile(`^(\d+(?:\.\d+)*)(.*)$`)

// distroless matches a Google distroless image that names its Debian release
// in the image name ("gcr.io/distroless/static-debian12"). Its tags (latest,
// nonroot, debug) name no version, so the name is what says the release.
var distroless = regexp.MustCompile(`^gcr\.io/distroless/[a-z0-9._-]+-debian(\d+)$`)

// ParseBaseImage maps an image name and tag to an endoflife.date product and
// cycle. When it cannot, it returns the not-checked reason: no_tag when the
// tag does not name one cycle (no tag, "latest", a variable, a tag with no
// digit such as "lts" or "nonroot", or a version too short for the cycle,
// such as python:3), and eol_product_unknown for an image with a version tag
// that is not one of the official images in eolProduct. A variable anywhere
// gives no_tag, because the image is not known until build time.
//
// The order is ruling R437. A distroless image maps by its name, whatever
// the tag. Then the release names: a debian or ubuntu tag that starts with
// one, and, for an image that is not in eolProduct, a tag whose last part
// is one (postgres:16-bookworm runs on Debian 12, and that release has its
// own end of life). Only then does a tag with no version give no_tag, before
// the product check, because "this image floats" is the more useful reason.
func ParseBaseImage(name, tag string) (BaseImage, string) {
	if strings.Contains(name, "$") || strings.Contains(tag, "$") {
		return BaseImage{}, inventory.ReasonNoTag
	}
	if m := distroless.FindStringSubmatch(name); m != nil {
		return BaseImage{Image: name, Product: "debian", Cycle: m[1], CycleIn: inventory.CycleInName}, ""
	}
	short := officialName(name)
	ep, known := eolProduct[short]
	if names, ok := codenames[short]; ok {
		head, rest, _ := strings.Cut(tag, "-")
		if cycle, ok := names[head]; ok {
			return BaseImage{Image: short, Product: ep.product, Cycle: cycle, Variant: flavour(rest)}, ""
		}
	} else if !known {
		parts := strings.Split(tag, "-")
		if product, cycle, ok := releaseOf(parts[len(parts)-1]); ok {
			return BaseImage{Image: short, Product: product, Cycle: cycle, CycleIn: inventory.CycleInCodename}, ""
		}
	}
	// "" and "latest" have no digit either.
	if !strings.ContainsAny(tag, "0123456789") {
		return BaseImage{}, inventory.ReasonNoTag
	}
	if !known {
		return BaseImage{}, inventory.ReasonEOLProductUnknown
	}
	b := BaseImage{Image: short, Product: ep.product}
	m := leadingVersion.FindStringSubmatch(tag)
	if m == nil {
		return BaseImage{}, inventory.ReasonNoTag
	}
	parts := strings.Split(m[1], ".")
	if len(parts) < ep.parts {
		return BaseImage{}, inventory.ReasonNoTag
	}
	b.Cycle = strings.Join(parts[:ep.parts], ".")
	b.Variant = flavour(m[2])
	return b, ""
}

var alpinePin = regexp.MustCompile(`^alpine[0-9][0-9.]*$`)

// flavour keeps the parts of a tag suffix that name a flavour and drops the
// pins: a build date (all digits), a Debian or Ubuntu release name, the
// backports suite of an old release, and the Alpine release of an alpine
// flavour ("alpine3.18" becomes "alpine").
func flavour(suffix string) string {
	var keep []string
	for _, part := range strings.Split(suffix, "-") {
		switch {
		case part == "", part == "backports", strings.Trim(part, "0123456789") == "", isCodename(part):
			continue
		case alpinePin.MatchString(part):
			part = "alpine"
		}
		keep = append(keep, part)
	}
	if len(keep) == 0 {
		return ""
	}
	return "-" + strings.Join(keep, "-")
}

func isCodename(part string) bool {
	_, _, ok := releaseOf(part)
	return ok
}

// releaseOf returns the distro and the endoflife.date cycle of a Debian or
// Ubuntu release name. The keys of codenames are the endoflife.date products.
func releaseOf(part string) (product, cycle string, ok bool) {
	for distro, names := range codenames {
		if c, found := names[part]; found {
			return distro, c, true
		}
	}
	return "", "", false
}

// officialName returns the Docker Hub official image name ("node") for a
// reference to it, with or without the docker.io and library/ prefixes, and
// the name unchanged otherwise. A namespaced or other-registry image is not
// the official one, and its tags may follow other rules.
func officialName(name string) string {
	for _, p := range []string{"docker.io/", "index.docker.io/", "registry-1.docker.io/"} {
		if after, ok := strings.CutPrefix(name, p); ok {
			name = after
			break
		}
	}
	return strings.TrimPrefix(name, "library/")
}

// isDockerfile matches the names Docker and its tools use for a Dockerfile.
func isDockerfile(base string) bool {
	return base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") || strings.HasSuffix(base, ".Dockerfile")
}

// ScanDockerfiles finds the Dockerfiles under the folders that were read and
// returns one base_image component for each FROM that maps to an
// endoflife.date cycle, and a not-checked entry for each other FROM. A
// component carries the image name in Name ("node"), the tag as written in
// Version, the reference as written in SourceID, the Dockerfile in
// Location.Path, its repo in Location.Repo and the endoflife.date product,
// cycle and flavour in BaseImage, from which finding.BuildEOL builds the
// end-of-life finding and its rebuild_image target. The repo follows the
// rule of the lock file scan (inventory.RepoOf), so the packages and the
// base images of one repo name the same folder and make one thing, and so
// does the group (inventory.GroupOf, ruling R436).
func ScanDockerfiles(folders inventory.Folders) (Result, error) {
	var res Result
	// The stored paths are absolute: the engine decides by folder which
	// stored Dockerfile findings a scan covered. A folder that is gone or
	// cannot be read is not checked, and the scan reads the others (ruling
	// R290).
	if err := folders.Err(); err != nil {
		return res, err
	}
	res.NotChecked = append(res.NotChecked, folders.NotChecked(inventory.KindBaseImage)...)
	res.Errors = append(res.Errors, folders.Errors...)
	resolved := folders.Resolved
	repos, groups := map[string]string{}, map[string]string{}
	unread, err := folders.Walk(nil, func(path string, d fs.DirEntry) error {
		if !isDockerfile(d.Name()) {
			return nil
		}
		repo := inventory.RepoOf(path, resolved, repos)
		in, err := scanDockerfile(path, d, inventory.Location{
			Path: path, Repo: repo, Group: inventory.GroupOf(path, repo, resolved, folders.Home(), groups),
		})
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		res.Inputs = append(res.Inputs, in)
		res.Components = append(res.Components, in.Components...)
		res.NotChecked = append(res.NotChecked, in.NotChecked...)
		return nil
	})
	// A folder inside a chosen folder that the walk could not list is not
	// checked like a chosen folder that was not read (ruling R292).
	res.NotChecked = append(res.NotChecked, unread.NotChecked(inventory.KindBaseImage)...)
	res.Errors = append(res.Errors, unread.Errors...)
	res.Unread = unread
	return res, err
}

// scanDockerfile reads one Dockerfile. loc is the location of its base
// images. The scan reads every Dockerfile again in each scan (it takes no
// cache), so a repo or group that changed with the chosen folders is never
// stale, and the fingerprint needs only the bytes.
func scanDockerfile(path string, d fs.DirEntry, loc inventory.Location) (inventory.Input, error) {
	info, err := d.Info()
	if err != nil {
		return inventory.Input{}, err
	}
	if info.Size() > maxDockerfileSize {
		return inventory.Input{Path: path, Kind: KindDockerfile, NotChecked: []inventory.NotChecked{{
			Kind: inventory.KindBaseImage, Name: d.Name(), Location: path, Reason: inventory.ReasonUnparsed,
		}}}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return inventory.Input{}, err
	}
	sum := sha256.Sum256(data)
	in := inventory.Input{Path: path, Kind: KindDockerfile, Fingerprint: hex.EncodeToString(sum[:])}
	froms, err := ParseFrom(strings.NewReader(string(data)))
	if err != nil {
		return inventory.Input{}, err
	}
	seen := map[string]bool{}
	for _, f := range froms {
		key := f.Name + ":" + f.Tag
		if seen[key] {
			continue
		}
		seen[key] = true
		b, reason := ParseBaseImage(f.Name, f.Tag)
		if reason != "" {
			in.NotChecked = append(in.NotChecked, inventory.NotChecked{
				Kind: inventory.KindBaseImage, Name: f.Name, Version: f.Tag, Location: path, Reason: reason,
			})
			continue
		}
		in.Components = append(in.Components, inventory.Component{
			Kind:      inventory.KindBaseImage,
			Name:      b.Image,
			Version:   f.Tag,
			SourceID:  f.Name + ":" + f.Tag,
			Location:  loc,
			BaseImage: &inventory.BaseImageInfo{Product: b.Product, Cycle: b.Cycle, Variant: b.Variant, CycleIn: b.CycleIn},
		})
	}
	return in, nil
}
