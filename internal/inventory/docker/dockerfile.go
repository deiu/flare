package docker

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// KindDockerfile is the Input kind of a Dockerfile. Its Fingerprint is the
// SHA-256 of the file.
const KindDockerfile = "dockerfile"

// maxDockerfileSize keeps a huge file that only has a Dockerfile name from
// using the engine's memory. A real Dockerfile is a few kilobytes.
const maxDockerfileSize = 1 << 20

// Stage is one FROM line of a Dockerfile, with what the rest of the file
// does with it. Ref is the reference as the line writes it, digest included
// (the same string as inventory.BaseImageInfo.Ref); Image is its name without
// tag or digest ("docker.io/library/node"), Tag its tag ("" when it has none)
// and Digest its digest ("sha256:..."). Image, Tag and Digest are empty for
// "scratch" and for a line that names an earlier stage; Parent is the index of
// that stage, and -1 for any other line. Line is the line number of the FROM
// instruction. CopiedFrom says that a later stage takes files from this one
// (COPY --from or RUN --mount from=).
type Stage struct {
	Index      int
	Name       string
	Ref        string
	Image      string
	Tag        string
	Digest     string
	Line       int
	Parent     int
	CopiedFrom bool
}

// heredoc finds the word that ends each here-document that an instruction
// opens ("RUN <<EOF", "COPY <<-'END' /x").
var heredoc = regexp.MustCompile(`<<-?\s*(?:"([^"]+)"|'([^']+)'|([A-Za-z_][A-Za-z0-9_]*))`)

// ParseStages returns the stages of a Dockerfile, in order. Comment lines are
// dropped and continuation lines joined as Docker does (the escape character
// is the one of an "escape" directive in the first comment lines), the lines
// of a here-document are skipped, and a variable in the image is kept as
// written; the caller reports it as not checked. A here-document that is
// never closed is an error, because its body could hold any text. A line
// longer than maxDockerfileSize is an error too.
func ParseStages(r io.Reader) ([]Stage, error) {
	var stages []Stage
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxDockerfileSize)
	esc, directives := `\`, true
	lineNo, start := 0, 0
	var inst strings.Builder
	var pending []string // closing words of the here-documents being skipped
	dash := false        // "<<-" lets the closing word have leading tabs
	finish := func() {
		text := inst.String()
		inst.Reset()
		stages = readInstruction(stages, text, start)
		fields := strings.Fields(text)
		if len(fields) == 0 {
			return
		}
		switch strings.ToUpper(fields[0]) {
		case "RUN", "COPY", "ADD":
			for _, m := range heredoc.FindAllStringSubmatch(text, -1) {
				pending = append(pending, m[1]+m[2]+m[3])
			}
			dash = strings.Contains(text, "<<-")
		}
	}
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		if len(pending) > 0 {
			end := line
			if dash {
				end = strings.TrimLeft(end, "\t")
			}
			if end == pending[0] {
				pending = pending[1:]
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if directives {
			if rest, ok := strings.CutPrefix(trimmed, "#"); ok {
				if k, v, ok := strings.Cut(rest, "="); ok && strings.EqualFold(strings.TrimSpace(k), "escape") {
					if v = strings.TrimSpace(v); v == "`" || v == `\` {
						esc = v
					}
				}
			} else if trimmed != "" {
				directives = false
			}
		}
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
		if body, ok := strings.CutSuffix(trimmed, esc); ok {
			inst.WriteString(body)
			inst.WriteByte(' ')
			continue
		}
		inst.WriteString(trimmed)
		finish()
	}
	if err := sc.Err(); err != nil {
		return stages, err
	}
	if inst.Len() > 0 {
		finish()
	}
	if len(pending) > 0 {
		return stages, fmt.Errorf("here-document %q is not closed", pending[0])
	}
	return stages, nil
}

// readInstruction adds what one joined instruction says to the stages: a
// FROM adds a stage, a COPY --from or RUN --mount from= marks the stage that
// it copies from. Stage names are not case sensitive in Docker.
func readInstruction(stages []Stage, inst string, line int) []Stage {
	fields := strings.Fields(inst)
	if len(fields) < 2 {
		return stages
	}
	switch strings.ToUpper(fields[0]) {
	case "FROM":
		args := fields[1:]
		for len(args) > 0 && strings.HasPrefix(args[0], "--") {
			args = args[1:]
		}
		if len(args) == 0 {
			return stages
		}
		s := Stage{Index: len(stages), Ref: args[0], Line: line, Parent: -1}
		if len(args) >= 3 && strings.EqualFold(args[1], "AS") {
			s.Name = args[2]
		}
		switch i := stageNamed(stages, args[0]); {
		case strings.EqualFold(args[0], "scratch"):
		case i >= 0:
			s.Parent = i
		default:
			s.Image, s.Tag = splitRef(args[0])
			if _, d, ok := strings.Cut(args[0], "@"); ok {
				s.Digest = d
			}
		}
		return append(stages, s)
	case "COPY", "RUN":
		if len(stages) == 0 {
			return stages
		}
		for _, f := range fields[1:] {
			if !strings.HasPrefix(f, "--") {
				break
			}
			var from string
			switch {
			case strings.EqualFold(fields[0], "COPY") && strings.HasPrefix(f, "--from="):
				from = strings.TrimPrefix(f, "--from=")
			case strings.EqualFold(fields[0], "RUN") && strings.HasPrefix(f, "--mount="):
				for _, kv := range strings.Split(strings.TrimPrefix(f, "--mount="), ",") {
					if v, ok := strings.CutPrefix(kv, "from="); ok {
						from = v
					}
				}
			}
			// A name wins over a number, as in Docker.
			i := stageNamed(stages, from)
			if n, err := strconv.Atoi(from); i < 0 && err == nil && n >= 0 && n < len(stages) {
				i = n
			}
			if i >= 0 {
				stages[i].CopiedFrom = true
			}
		}
	}
	return stages
}

// stageNamed finds the stage with a name among the stages that are defined
// so far, or -1.
func stageNamed(stages []Stage, name string) int {
	if name == "" {
		return -1
	}
	for i := len(stages) - 1; i >= 0; i-- {
		if stages[i].Name != "" && strings.EqualFold(stages[i].Name, name) {
			return i
		}
	}
	return -1
}

// BuildOnly says for each stage whether Flare proves that it is only a build
// stage (ruling R559): it is not the last stage, a later stage copies from
// it, no shipped stage is built on it, and no target names it. targets are
// the build targets that Compose files give for this Dockerfile. A stage
// whose role is not proven is not build only, because it counts as shipped.
// A target that is a variable or that names no stage, and a shipped stage
// whose parent is a variable (it may name a stage), prove nothing, so every
// stage that they could reach counts as shipped.
func BuildOnly(stages []Stage, targets []string) []bool {
	n := len(stages)
	out := make([]bool, n)
	if n == 0 {
		return out
	}
	shipped := make([]bool, n)
	shipped[n-1] = true
	for _, t := range targets {
		if t == "" {
			continue
		}
		i := stageNamed(stages, t)
		if i < 0 {
			// The target is unknown, so any stage may be the one that ships.
			for j := range shipped {
				shipped[j] = true
			}
			break
		}
		shipped[i] = true
	}
	for i := n - 1; i >= 0; i-- {
		if !shipped[i] {
			continue
		}
		if p := stages[i].Parent; p >= 0 {
			shipped[p] = true
		} else if strings.Contains(stages[i].Ref, "$") {
			for j := 0; j < i; j++ {
				shipped[j] = true
			}
		}
	}
	for i, s := range stages {
		out[i] = !shipped[i] && s.CopiedFrom
	}
	return out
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
	if inventory.HasReleaseNames(short) {
		head, rest, _ := strings.Cut(tag, "-")
		if cycle, ok := inventory.ReleaseCycle(short, head); ok {
			return BaseImage{Image: short, Product: ep.product, Cycle: cycle, Variant: flavour(rest)}, ""
		}
	} else if !known {
		parts := strings.Split(tag, "-")
		if product, cycle, ok := inventory.ReleaseOf(parts[len(parts)-1]); ok {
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
	_, _, ok := inventory.ReleaseOf(part)
	return ok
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

// FileUse is what one Dockerfile or Compose file says about the images that
// it uses: the input of the use of each image (spec 3.3 and 6). Kind is
// KindFileDockerfile or KindFileCompose; Repo is Location.Group, else
// Location.Repo, as the base images have.
type FileUse struct {
	Path string   `json:"path"`
	Kind string   `json:"kind"`
	Repo string   `json:"repo"`
	Refs []RefUse `json:"refs"`
}

// The Kind of a FileUse and the Role of a RefUse.
const (
	KindFileDockerfile = "dockerfile"
	KindFileCompose    = "compose"
	RoleShipped        = "shipped"
	RoleBuildStage     = "build_stage"
	RoleComposeImage   = "compose_image"
)

// RefUse is one use of an image reference. Ref is the reference as written
// (digest included) and Image its name without tag or digest. Role is
// shipped or build_stage for a FROM line, and compose_image for an image:
// line, which also gives the Service and, when the service has a build:, the
// Context, Dockerfile and Target (absolute paths, as written when they hold
// a variable).
type RefUse struct {
	Ref        string `json:"ref"`
	Role       string `json:"role"`
	Service    string `json:"service,omitempty"`
	Image      string `json:"image,omitempty"`
	Context    string `json:"context,omitempty"`
	Dockerfile string `json:"dockerfile,omitempty"`
	Target     string `json:"target,omitempty"`
}

// composeFiles holds what the Compose files of a walk say: the services of
// each file, and for each Dockerfile the build targets that name a stage
// of it.
type composeFiles struct {
	uses []FileUse
	// targets maps a Dockerfile path to the targets of the builds that use
	// it. wildcard holds the targets of builds whose Dockerfile is not among
	// the scanned ones (a variable, a remote context, another folder):
	// each one may name a stage of any Dockerfile.
	targets  map[string][]string
	wildcard []string
}

// readCompose reads the Compose files of a walk. A service is merged across
// the files of one folder, the base file first, so that an override that
// only sets "target" is tied to the build of the base file. A file that
// cannot be read or parsed is in bad, with its error.
func readCompose(paths []string, repoOf func(string) string) (composeFiles, map[string]error) {
	sort.SliceStable(paths, func(i, j int) bool {
		di, dj := filepath.Dir(paths[i]), filepath.Dir(paths[j])
		if di != dj {
			return di < dj
		}
		oi, oj := composeOverride.MatchString(filepath.Base(paths[i])), composeOverride.MatchString(filepath.Base(paths[j]))
		if oi != oj {
			return !oi
		}
		return paths[i] < paths[j]
	})
	bad := map[string]error{}
	parsed := map[string][]ComposeService{}
	merged := map[string]ComposeService{} // dir + "\x00" + service
	for _, p := range paths {
		svcs, err := readComposeFile(p)
		if err != nil {
			bad[p] = err
			continue
		}
		parsed[p] = svcs
		for _, s := range svcs {
			k := filepath.Dir(p) + "\x00" + s.Name
			m, ok := merged[k]
			if !ok {
				m = ComposeService{Name: s.Name}
			}
			if s.Image != "" {
				m.Image = s.Image
			}
			if s.Build != nil {
				b := ComposeBuild{}
				if m.Build != nil {
					b = *m.Build
				}
				if s.Build.Context != "" {
					b.Context = s.Build.Context
				}
				if s.Build.Dockerfile != "" {
					b.Dockerfile = s.Build.Dockerfile
				}
				if s.Build.Target != "" {
					b.Target = s.Build.Target
				}
				m.Build = &b
			}
			merged[k] = m
		}
	}
	cf := composeFiles{targets: map[string][]string{}}
	for k, m := range merged {
		if m.Build == nil || m.Build.Target == "" {
			continue
		}
		dir, _, _ := strings.Cut(k, "\x00")
		if _, df, ok := resolveBuild(dir, *m.Build); ok {
			cf.targets[df] = append(cf.targets[df], m.Build.Target)
		} else {
			cf.wildcard = append(cf.wildcard, m.Build.Target)
		}
	}
	for _, p := range paths {
		svcs, ok := parsed[p]
		if !ok {
			continue
		}
		dir := filepath.Dir(p)
		use := FileUse{Path: p, Kind: KindFileCompose, Repo: repoOf(p)}
		for _, s := range svcs {
			if s.Image == "" {
				continue
			}
			name, _ := splitRef(s.Image)
			ru := RefUse{Ref: s.Image, Role: RoleComposeImage, Service: s.Name, Image: name}
			if m := merged[dir+"\x00"+s.Name]; m.Build != nil {
				ru.Context, ru.Dockerfile, ru.Target = m.Build.Context, m.Build.Dockerfile, m.Build.Target
				if ctx, df, ok := resolveBuild(dir, *m.Build); ok {
					ru.Context, ru.Dockerfile = ctx, df
				}
			}
			use.Refs = append(use.Refs, ru)
		}
		cf.uses = append(cf.uses, use)
	}
	return cf, bad
}

// readComposeFile reads one Compose file, with the size check before the
// read.
func readComposeFile(path string) ([]ComposeService, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseCompose(f)
}

// targetsFor returns the targets that apply to a Dockerfile. A target of a
// build whose Dockerfile is not known counts only when it names a stage of
// this file or holds a variable, so that a build elsewhere does not make
// every stage here shipped.
func (c composeFiles) targetsFor(path string, stages []Stage) []string {
	out := slices.Clone(c.targets[path])
	for _, t := range c.wildcard {
		if strings.Contains(t, "$") || stageNamed(stages, t) >= 0 {
			out = append(out, t)
		}
	}
	return out
}

// ScanDockerfiles finds the Dockerfiles and Compose files under the folders
// that were read. It returns one base_image component for each FROM
// reference that maps to an endoflife.date cycle, and a not-checked entry
// for each other FROM. A component carries the image name in Name ("node"),
// the tag as written in Version (never the digest), the reference as written
// in SourceID, the Dockerfile in Location.Path, its repo in Location.Repo and
// the endoflife.date product, cycle and flavour in BaseImage, with the
// reference as the line writes it in BaseImage.Ref and the role of the line
// in BaseImage.Stage (shipped when any line of that reference is, R559), from
// which finding.BuildEOL builds the end-of-life finding and its
// rebuild_image target. The repo follows the rule of the lock file scan
// (inventory.RepoOf), so the packages and the base images of one repo name
// the same folder and make one thing, and so does the group
// (inventory.GroupOf, ruling R436).
//
// Files holds the use of each file, the Compose files first. Read holds each
// chosen folder that the walk read in full (ruling R573): no file under it
// gave an error or was left out for its size, and no folder under it could
// not be listed. A folder that is not in Read may hold a file that Flare did
// not understand, so no caller may take the absence of a use there as proof.
// The Compose files are read before the Dockerfiles, because a build target
// that a Compose file names decides which stage of a Dockerfile is shipped.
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
	var dockerfiles, composes []string
	unread, err := folders.Walk(nil, func(path string, d fs.DirEntry) error {
		switch {
		case isDockerfile(d.Name()):
			dockerfiles = append(dockerfiles, path)
		case isComposeFile(d.Name()):
			composes = append(composes, path)
		}
		return nil
	})
	// A folder inside a chosen folder that the walk could not list is not
	// checked like a chosen folder that was not read (ruling R292).
	res.NotChecked = append(res.NotChecked, unread.NotChecked(inventory.KindBaseImage)...)
	res.Errors = append(res.Errors, unread.Errors...)
	res.Unread = unread
	if err != nil {
		return res, err
	}
	// broken holds each path that Flare could not read in full.
	var broken []string
	repoOf := func(path string) string { return inventory.RepoOf(path, resolved, repos) }
	groupOf := func(path string) string {
		return inventory.GroupOf(path, repoOf(path), resolved, folders.Home(), groups)
	}
	cf, bad := readCompose(composes, func(p string) string {
		if g := groupOf(p); g != "" {
			return g
		}
		return repoOf(p)
	})
	for _, p := range composes {
		if err, ok := bad[p]; ok {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", p, err))
			broken = append(broken, p)
		}
	}
	res.Files = append(res.Files, cf.uses...)
	scanned := map[string]bool{}
	for _, p := range dockerfiles {
		scanned[p] = true
	}
	// A build of a Dockerfile that the walk did not find (another folder, a
	// link) cannot be tied to a file here: its target counts as a wildcard.
	for df, ts := range cf.targets {
		if !scanned[df] {
			cf.wildcard = append(cf.wildcard, ts...)
			delete(cf.targets, df)
		}
	}
	for _, path := range dockerfiles {
		d, err := fileEntry(path)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
			broken = append(broken, path)
			continue
		}
		repo := repoOf(path)
		loc := inventory.Location{Path: path, Repo: repo, Group: groupOf(path)}
		in, use, err := scanDockerfile(path, d, loc, cf)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
			broken = append(broken, path)
			continue
		}
		if len(in.NotChecked) > 0 && in.Fingerprint == "" {
			// Left out for its size: its use is unknown.
			broken = append(broken, path)
		}
		res.Inputs = append(res.Inputs, in)
		res.Components = append(res.Components, in.Components...)
		res.NotChecked = append(res.NotChecked, in.NotChecked...)
		if use != nil {
			res.Files = append(res.Files, *use)
		}
	}
	res.Read = readInFull(resolved, broken, unread)
	return res, nil
}

// fileEntry returns the directory entry of a path.
func fileEntry(path string) (fs.DirEntry, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	return fs.FileInfoToDirEntry(info), nil
}

// readInFull returns the chosen folders that the walk read in full (ruling
// R573): none holds a broken file, and none holds a folder that could not be
// listed. A cloud folder that the walk does not enter does not count, because
// Flare reads it only when the person chooses it (ruling R574).
func readInFull(chosen, broken []string, unread inventory.Folders) []string {
	var notRead []string
	notRead = append(notRead, broken...)
	notRead = append(notRead, unread.Missing...)
	notRead = append(notRead, unread.Unreadable...)
	for _, line := range unread.Errors {
		// The line names the folder first, then ": ".
		if p, _, ok := strings.Cut(line, ": "); ok {
			notRead = append(notRead, p)
		}
	}
	var out []string
	for _, root := range chosen {
		ok := true
		for _, p := range notRead {
			if p == root || strings.HasPrefix(p, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator)) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, root)
		}
	}
	return out
}

// scanDockerfile reads one Dockerfile. loc is the location of its base
// images and cf the Compose files of the walk, for the targets of its
// builds. The scan reads every Dockerfile again in each scan (it takes no
// cache), so a repo or group that changed with the chosen folders is never
// stale, and the fingerprint needs only the bytes. The FileUse is nil for a
// file that was left out for its size.
func scanDockerfile(path string, d fs.DirEntry, loc inventory.Location, cf composeFiles) (inventory.Input, *FileUse, error) {
	info, err := d.Info()
	if err != nil {
		return inventory.Input{}, nil, err
	}
	if info.Size() > maxDockerfileSize {
		return inventory.Input{Path: path, Kind: KindDockerfile, NotChecked: []inventory.NotChecked{{
			Kind: inventory.KindBaseImage, Name: d.Name(), Location: path, Reason: inventory.ReasonUnparsed,
		}}}, nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return inventory.Input{}, nil, err
	}
	sum := sha256.Sum256(data)
	in := inventory.Input{Path: path, Kind: KindDockerfile, Fingerprint: hex.EncodeToString(sum[:])}
	stages, err := ParseStages(strings.NewReader(string(data)))
	if err != nil {
		return inventory.Input{}, nil, err
	}
	buildOnly := BuildOnly(stages, cf.targetsFor(path, stages))
	use := &FileUse{Path: path, Kind: KindFileDockerfile, Repo: loc.Group}
	if use.Repo == "" {
		use.Repo = loc.Repo
	}
	seen, seenRole := map[string]int{}, map[string]bool{}
	stageOf := map[string]string{RoleShipped: inventory.StageShipped, RoleBuildStage: inventory.StageBuild}
	checked := map[string]bool{}
	for i, s := range stages {
		if s.Image == "" {
			// "scratch" or an earlier stage: no image from a registry.
			continue
		}
		role := RoleShipped
		if buildOnly[i] {
			role = RoleBuildStage
		}
		if k := s.Ref + "\x00" + role; !seenRole[k] {
			seenRole[k] = true
			use.Refs = append(use.Refs, RefUse{Ref: s.Ref, Role: role, Image: s.Image})
		}
		key := s.Image + ":" + s.Tag
		if j, dup := seen[key]; dup {
			// One component for each reference as the line writes the name
			// and the tag; a line with the same name and tag is shipped when
			// any of its lines is.
			if role == RoleShipped {
				in.Components[j].BaseImage.Stage = inventory.StageShipped
			}
			continue
		}
		b, reason := ParseBaseImage(s.Image, s.Tag)
		if reason != "" {
			if !checked[key] {
				checked[key] = true
				in.NotChecked = append(in.NotChecked, inventory.NotChecked{
					Kind: inventory.KindBaseImage, Name: s.Image, Version: s.Tag, Location: path, Reason: reason,
				})
			}
			continue
		}
		seen[key] = len(in.Components)
		in.Components = append(in.Components, inventory.Component{
			Kind:     inventory.KindBaseImage,
			Name:     b.Image,
			Version:  s.Tag,
			SourceID: s.Image + ":" + s.Tag,
			Location: loc,
			BaseImage: &inventory.BaseImageInfo{
				Product: b.Product, Cycle: b.Cycle, Variant: b.Variant, CycleIn: b.CycleIn,
				Stage: stageOf[role],
				Ref:   s.Ref,
			},
		})
	}
	return in, use, nil
}
