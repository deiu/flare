package docker

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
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

// StageID names a stage as COPY --from does: its name, else its index in
// the file. A Docker stage name starts with a letter, so the two never
// meet.
func (s Stage) StageID() string {
	if s.Name != "" {
		return s.Name
	}
	return strconv.Itoa(s.Index)
}

// heredocWord finds the word that ends the here-document that a word of an
// instruction opens: "<<EOF", "<<-'END'" or "2<<EOF". Only a word that is
// "<<" or "<<-" followed at once by a name or a quoted name opens one, as in
// BuildKit, so "<<<" (a here-string), "<<" with a space after it and a shift
// in "$((1 << n))" do not.
var heredocWord = regexp.MustCompile(`^[0-9]*<<-?(?:"([^"<]+)"|'([^'<]+)'|([A-Za-z_][A-Za-z0-9_]*))$`)

// errUnclosedHeredoc says that a here-document has no closing line, so its
// body could hold any text.
var errUnclosedHeredoc = errors.New("here-document is not closed")

// ParseStages returns the stages of a Dockerfile, in order. Comment lines are
// dropped and continuation lines joined as Docker does (the escape character
// is the one of an "escape" directive in the first comment lines), the lines
// of a here-document are skipped, and a variable in the image is kept as
// written; the caller reports it as not checked. A here-document that is
// never closed is the error errUnclosedHeredoc. A line longer than
// maxDockerfileSize is an error too.
func ParseStages(r io.Reader) ([]Stage, error) {
	return parseStages(r, true)
}

// parseStages is ParseStages with the skip of here-documents switched. A file
// with an unclosed here-document is read again with it off, so that its
// base images are still found.
func parseStages(r io.Reader, heredocs bool) ([]Stage, error) {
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
			if !heredocs {
				return
			}
			dash = false
			for _, w := range fields[1:] {
				if m := heredocWord.FindStringSubmatch(w); m != nil {
					pending = append(pending, m[1]+m[2]+m[3])
					dash = dash || strings.Contains(w, "<<-")
				}
			}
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
		return stages, fmt.Errorf("%w: %q", errUnclosedHeredoc, pending[0])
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
// it, no shipped stage is built on it (a stage that nothing copies counts as
// shipped, so it holds its parents), and no target names it. targets are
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
	// A stage that nothing copies, the last stage and a target ship, on
	// their own; the stages that they are built on ship too.
	shipped := make([]bool, n)
	for i, s := range stages {
		shipped[i] = !s.CopiedFrom || i == n-1
	}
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

// dockerfileGlobs lists the same names for the app's watch (WatchNames), as
// globs of `*` and literal characters. A glob may match more than the
// function reads, never fewer; the test of the names ties the two.
var dockerfileGlobs = []string{
	"Dockerfile", "dockerfile", "Containerfile",
	"Dockerfile.*", "Dockerfile-*", "Containerfile.*",
	"*.Dockerfile", "*.dockerfile",
}

// isDockerfile matches the names Docker and its tools use for a Dockerfile:
// Dockerfile and dockerfile, a name that starts with "Dockerfile." or
// "Dockerfile-" or ends with ".Dockerfile" or ".dockerfile", and
// Containerfile, the name of Podman and Buildah, alone or with a "." part.
// The walk reads no other file, and the absence of a use in the files that
// it reads proves an image unused, so a name left out here would make an
// image that only such a file uses look unused (this narrows R559 and R573).
func isDockerfile(base string) bool {
	switch {
	case base == "Dockerfile", base == "dockerfile", base == "Containerfile":
		return true
	case strings.HasPrefix(base, "Dockerfile."), strings.HasPrefix(base, "Dockerfile-"), strings.HasPrefix(base, "Containerfile."):
		return true
	}
	return strings.HasSuffix(base, ".Dockerfile") || strings.HasSuffix(base, ".dockerfile")
}

// FileUse is what one Dockerfile or Compose file says about the images that
// it uses: the input of the use of each image (spec 3.3 and 6). Kind is
// KindFileDockerfile or KindFileCompose; Repo is Location.Group, else
// Location.Repo, as the base images have. Refs is never nil.
type FileUse struct {
	Path string   `json:"path"`
	Kind string   `json:"kind"`
	Repo string   `json:"repo"`
	Refs []RefUse `json:"refs"`
	// Worktree is true for a file of a linked Git worktree that the walk
	// left out and that was read for its image uses only (ruling R659). Its
	// refs keep an image from being proven unused, but they are no FROM line
	// of the image and never name an image that is not pulled.
	Worktree bool `json:"worktree,omitempty"`
	// Extended is set on a Compose file that is, or may be, a base file of
	// extends (ruling R707). It is a field of the file and not of its refs,
	// because the engine merges the stored refs of a folder that is not read
	// in full into the new ones (R573), and a folder with extends never is:
	// a ref of an older build, with no mark, must still give no command.
	Extended *ExtendedFile `json:"extended,omitempty"`
	// Project holds the named volumes, networks, secrets and configs of a
	// Compose file, for the check that a command loads a complete project
	// (controller ruling on R707). Like Extended, it is a field of the file.
	Project *ComposeProject `json:"project,omitempty"`
}

// ComposeProject is what a Compose file says about its named volumes,
// networks, secrets and configs: Uses names those that its services use,
// with those that they inherit through extends, and Declares those that its
// top-level volumes:, networks:, secrets: and configs: declare (an
// external: true entry is declared), as "volume:<name>", "network:<name>",
// "secret:<name>" or "config:<name>", sorted. Unread says that such an
// entry has a shape that Flare does not read, so the file may use a name
// that it does not declare.
type ComposeProject struct {
	Uses     []string `json:"uses,omitempty"`
	Declares []string `json:"declares,omitempty"`
	Unread   bool     `json:"unread,omitempty"`
}

// ExtendedFile says how other Compose files extend a base file (ruling
// R707). The mark is per service (controller ruling on R707): a service of
// the file that no file extends keeps its own command. Services names the
// services that an extends: of another file names, sorted, and By names
// those files, sorted. Whole says that an extends: names this file with a
// service that Flare cannot read (none, or a variable), so every service of
// the file counts as extended. Users gives, for each service of Services,
// the project services that extend it: one for each project file, the
// first of that file in file order, sorted by file. A project service that
// is itself extended stands for the project services that extend it in
// turn. UnsureBy names the files of the same repo with an extends: that
// Flare cannot read, which may reach any service of this file: a service
// that is not in Services may then be extended, and gets no command.
type ExtendedFile struct {
	Services []string                           `json:"services,omitempty"`
	By       []string                           `json:"by,omitempty"`
	Whole    bool                               `json:"whole,omitempty"`
	Users    map[string][]inventory.ComposeUser `json:"users,omitempty"`
	UnsureBy []string                           `json:"unsure_by,omitempty"`
}

// extended says whether a service of the file is, or may be, extended by
// another file for sure: it is named, or the extends: names no service
// that Flare can read.
func (x *ExtendedFile) extended(service string) bool {
	return x != nil && (x.Whole || slices.Contains(x.Services, service))
}

// readableService says whether an extends: names its service as Compose
// reads it: a name with no variable.
func readableService(s string) bool {
	return s != "" && !strings.Contains(s, "$")
}

// The Kind of a FileUse and the Role of a RefUse.
const (
	KindFileDockerfile = "dockerfile"
	KindFileCompose    = "compose"
	RoleShipped        = "shipped"
	RoleBuildStage     = "build_stage"
	RoleComposeImage   = "compose_image"
	RoleComposeBuild   = "compose_build"
)

// RefUse is one use of an image reference. Ref is the reference as written
// (digest included) and Image its name without tag or digest. Role is
// shipped or build_stage for a FROM line. A Compose service gives
// compose_image for each image: value, or compose_build when it has a build:
// and no image: (Ref is then empty); both give the Service and, when the
// service has a build:, the Context, Dockerfile and Target (absolute paths,
// as written when they hold a variable). ComposeFiles lists the Compose
// files of the folder that give a field of the service, in merge order: a
// later "docker compose -f a -f b" command must name every one of them,
// because an override file can hold the build fields. Later tasks look a
// build up by its Dockerfile path. Stages names the stages that the FROM
// lines of the reference start, in file order (Stage.StageID: the name, else
// the index), so that the rebuild of a line can pick the Compose service
// whose target is one of them, and the entry of the line keeps its ID when
// its tag changes.
type RefUse struct {
	Ref          string   `json:"ref"`
	Role         string   `json:"role"`
	Stages       []string `json:"stages,omitempty"`
	Service      string   `json:"service,omitempty"`
	Image        string   `json:"image,omitempty"`
	Context      string   `json:"context,omitempty"`
	Dockerfile   string   `json:"dockerfile,omitempty"`
	Target       string   `json:"target,omitempty"`
	ComposeFiles []string `json:"compose_files,omitempty"`
}

// composeInfo holds what the Compose files of a walk say.
type composeInfo struct {
	uses []FileUse
	// targets maps a Dockerfile path to every target of the builds that use
	// it, from every file (not only the merged one: each file may be used
	// alone with -f). wildcard holds the targets of builds whose Dockerfile
	// is not among the scanned ones: each may name a stage of any Dockerfile.
	targets  map[string][]string
	wildcard []string
	// bad holds the Compose files that could not be read or parsed.
	bad map[string]error
	// unproven holds the Compose files that name a use that Flare cannot
	// read: an image with a variable, extends, include, and a build whose
	// Dockerfile the walk did not read.
	unproven []string
}

// composeKey is the service of a folder across its Compose files.
type composeKey struct{ dir, name string }

// composeMerge is one service across the Compose files of a folder.
type composeMerge struct {
	images  []string
	build   *ComposeBuild
	targets []string
	files   []string
}

// readCompose reads the Compose files of a walk. A service is merged across
// the files of one folder, the base file first, so that an override that
// only sets "target" is tied to the build of the base file; its images and
// targets are the union over the files, because each file may be used alone.
// scanned holds the Dockerfiles that the walk read. repoOf gives the Repo of
// a file use.
func readCompose(paths []string, scanned map[string]bool, repoOf func(string) string) composeInfo {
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
	ci := composeInfo{targets: map[string][]string{}, bad: map[string]error{}}
	parsed := map[string]parsedCompose{}
	for _, p := range paths {
		pc, err := readComposeFile(p)
		if err != nil {
			ci.bad[p] = err
			continue
		}
		parsed[p] = pc
	}
	extended := extendedFiles(paths, parsed, repoOf)
	merged := map[composeKey]*composeMerge{}
	var order []composeKey
	for _, p := range paths {
		pc, ok := parsed[p]
		if !ok {
			continue
		}
		if pc.include {
			ci.unproven = append(ci.unproven, p)
		}
		for _, s := range pc.services {
			if s.Extends || strings.Contains(s.Image, "$") {
				ci.unproven = append(ci.unproven, p)
			}
			if s.Image == "" && s.Build == nil {
				continue
			}
			k := composeKey{filepath.Dir(p), s.Name}
			m := merged[k]
			if m == nil {
				m = &composeMerge{}
				merged[k] = m
				order = append(order, k)
			}
			m.files = append(m.files, p)
			if s.Image != "" && !slices.Contains(m.images, s.Image) {
				m.images = append(m.images, s.Image)
			}
			if s.Build != nil {
				b := ComposeBuild{}
				if m.build != nil {
					b = *m.build
				}
				if s.Build.Context != "" {
					b.Context = s.Build.Context
				}
				if s.Build.Dockerfile != "" {
					b.Dockerfile = s.Build.Dockerfile
				}
				if s.Build.Target != "" {
					b.Target = s.Build.Target
					if !slices.Contains(m.targets, b.Target) {
						m.targets = append(m.targets, b.Target)
					}
				}
				m.build = &b
			}
		}
	}
	fileUse := map[string]*FileUse{}
	for _, p := range paths {
		if _, ok := parsed[p]; ok {
			fileUse[p] = &FileUse{Path: p, Kind: KindFileCompose, Repo: repoOf(p), Refs: []RefUse{}, Extended: extended[p]}
			if pr := parsed[p].project; len(pr.Uses)+len(pr.Declares) > 0 || pr.Unread {
				fileUse[p].Project = &pr
			}
		}
	}
	for _, k := range order {
		m := merged[k]
		ru := RefUse{Role: RoleComposeBuild, Service: k.name, ComposeFiles: m.files}
		if m.build != nil {
			ru.Context, ru.Dockerfile, ru.Target = m.build.Context, m.build.Dockerfile, m.build.Target
			if ctx, df, ok := resolveBuild(k.dir, *m.build); ok {
				ru.Context, ru.Dockerfile = ctx, df
				for _, t := range m.targets {
					if scanned[df] {
						ci.targets[df] = append(ci.targets[df], t)
					} else {
						ci.wildcard = append(ci.wildcard, t)
					}
				}
				if !scanned[df] {
					ci.unproven = append(ci.unproven, m.files...)
				}
			} else {
				ci.wildcard = append(ci.wildcard, m.targets...)
				ci.unproven = append(ci.unproven, m.files...)
			}
		}
		first := fileUse[m.files[0]]
		if len(m.images) == 0 {
			first.Refs = append(first.Refs, ru)
			continue
		}
		for _, img := range m.images {
			r := ru
			r.Role, r.Ref = RoleComposeImage, img
			r.Image, _ = splitRef(img)
			first.Refs = append(first.Refs, r)
		}
	}
	for _, p := range paths {
		if f := fileUse[p]; f != nil {
			ci.uses = append(ci.uses, *f)
		}
	}
	return ci
}

// readComposeFile reads one Compose file, with the size check before the
// read.
func readComposeFile(path string) (parsedCompose, error) {
	f, err := os.Open(path)
	if err != nil {
		return parsedCompose{}, err
	}
	defer f.Close()
	return parseCompose(f)
}

// extendEdge is one service of a project file that extends a service of
// another Compose file of the walk.
type extendEdge struct {
	file, service         string
	order                 int
	baseFile, baseService string
}

// inheritedUses returns the named volumes, networks, secrets and configs of
// one extended service and of every service that it extends in turn; seen
// stops a loop. A service name that Flare cannot read gives nothing here:
// that extends already takes the commands away as doubt.
func inheritedUses(edges []extendEdge, parsed map[string]parsedCompose, file, service string, seen map[string]bool) []string {
	key := file + "\x00" + service
	if !readableService(service) || seen[key] {
		return nil
	}
	seen[key] = true
	out := slices.Clone(parsed[file].serviceUses[service])
	for _, e := range edges {
		if e.file == file && e.service == service {
			out = append(out, inheritedUses(edges, parsed, e.baseFile, e.baseService, seen)...)
		}
	}
	return out
}

// extendedFiles finds the base files of extends among the Compose files that
// parsed (ruling R707). Docker loads a base file only through the file that
// extends it: alone it may lack a volume or network that only the project
// file declares, so no command may load it for a service that another file
// extends. A base file is a file that an extends: file: of another file
// names, resolved from the folder of that file as Compose does; the mark is
// per service (ExtendedFile). An extends: file: that Flare cannot read (a
// variable, a remote path, a shape it does not know) may name any service
// of any file of its repo, so each other file of that repo gets UnsureBy:
// doubt gives no command (docs/conventions/doubt-means-not-sure.md).
func extendedFiles(paths []string, parsed map[string]parsedCompose, repoOf func(string) string) map[string]*ExtendedFile {
	var edges []extendEdge
	var unread []string
	for _, p := range paths {
		pc, ok := parsed[p]
		if !ok {
			continue
		}
		for _, s := range pc.services {
			switch {
			case s.ExtendsUnread || unresolvable(s.ExtendsFile):
				if !slices.Contains(unread, p) {
					unread = append(unread, p)
				}
				continue
			case s.ExtendsFile == "":
				// A service of the same file: no other file is a base.
				continue
			}
			b := s.ExtendsFile
			if !filepath.IsAbs(b) {
				b = filepath.Join(filepath.Dir(p), b)
			}
			b = filepath.Clean(b)
			if _, ok := parsed[b]; !ok || b == p {
				continue
			}
			edges = append(edges, extendEdge{file: p, service: s.Name, order: pc.order[s.Name], baseFile: b, baseService: s.ExtendsService})
		}
	}
	// A file that extends a service inherits its named volumes, networks,
	// secrets and configs, through every extends of the file and up the
	// chain, and Docker refuses the file when it does not declare them, for
	// every service of it (controller ruling on R707). They are folded into
	// the facts of the file, so that its own services and the users below
	// are checked with them.
	for _, p := range paths {
		pc, ok := parsed[p]
		if !ok {
			continue
		}
		var inherited []string
		for _, e := range edges {
			if e.file == p {
				inherited = append(inherited, inheritedUses(edges, parsed, e.baseFile, e.baseService, map[string]bool{})...)
			}
		}
		if len(inherited) > 0 {
			pc.project.Uses = sortedUnique(slices.Concat(pc.project.Uses, inherited))
			parsed[p] = pc
		}
	}
	out := map[string]*ExtendedFile{}
	for _, e := range edges {
		x := out[e.baseFile]
		if x == nil {
			x = &ExtendedFile{}
			out[e.baseFile] = x
		}
		if !slices.Contains(x.By, e.file) {
			x.By = append(x.By, e.file)
		}
		switch {
		case !readableService(e.baseService):
			x.Whole = true
		case !slices.Contains(x.Services, e.baseService):
			x.Services = append(x.Services, e.baseService)
		}
	}
	for b, x := range out {
		slices.Sort(x.By)
		slices.Sort(x.Services)
		for _, e := range edges {
			if e.baseFile != b || !readableService(e.baseService) {
				continue
			}
			if _, done := x.Users[e.baseService]; done {
				continue
			}
			if users := extendUsers(edges, out, parsed, b, e.baseService); len(users) > 0 {
				if x.Users == nil {
					x.Users = map[string][]inventory.ComposeUser{}
				}
				x.Users[e.baseService] = users
			}
		}
	}
	for _, p := range unread {
		for _, q := range paths {
			if _, ok := parsed[q]; !ok || q == p || repoOf(q) != repoOf(p) {
				continue
			}
			x := out[q]
			if x == nil {
				x = &ExtendedFile{}
				out[q] = x
			}
			// A service that is extended for sure keeps its users: an
			// unread extends can only add a project that uses it. Every
			// other service of the file may be extended.
			if !slices.Contains(x.UnsureBy, p) {
				x.UnsureBy = append(x.UnsureBy, p)
				slices.Sort(x.UnsureBy)
			}
		}
	}
	return out
}

// extendUsers returns the project services that extend one service of a
// base file: the first service of each project file in file order, sorted
// by file. A service that another file extends in turn is no project
// either, so it stands for the services that extend it; seen stops a loop
// of files that extend each other. A service name that Flare cannot read (none,
// or a variable) gives no user.
func extendUsers(edges []extendEdge, bases map[string]*ExtendedFile, parsed map[string]parsedCompose, file, service string) []inventory.ComposeUser {
	// One service is enough for each project file: every service that
	// extends the base service builds the same Dockerfile, so one build
	// --pull refreshes the image (owner, 2026-11-16).
	first := map[string]extendEdge{}
	for _, e := range projectEdges(edges, bases, file, service, map[string]bool{}) {
		if old, ok := first[e.file]; !ok || e.order < old.order {
			first[e.file] = e
		}
	}
	out := make([]inventory.ComposeUser, 0, len(first))
	for _, f := range slices.Sorted(maps.Keys(first)) {
		// The project file is checked alone, with what it inherits
		// through each of its extends (folded into its facts above):
		// Docker refuses it when a service uses a name that the file does
		// not declare (controller ruling on R707).
		pr := parsed[f].project
		out = append(out, inventory.ComposeUser{
			File: f, Service: first[f].service,
			Undeclared: missingNames(pr.Uses, pr.Declares, pr.Unread),
		})
	}
	return out
}

// projectEdges returns every service of a project file that extends one
// service of a base file, directly or through other base files.
func projectEdges(edges []extendEdge, bases map[string]*ExtendedFile, file, service string, seen map[string]bool) []extendEdge {
	key := file + "\x00" + service
	if !readableService(service) || seen[key] {
		return nil
	}
	seen[key] = true
	var out []extendEdge
	for _, e := range edges {
		if e.baseFile != file || e.baseService != service {
			continue
		}
		if bases[e.file].extended(e.service) {
			out = append(out, projectEdges(edges, bases, e.file, e.service, seen)...)
			continue
		}
		out = append(out, e)
	}
	return out
}

// lostTargetName is a target that names no stage: with it every stage of a
// Dockerfile counts as shipped (BuildOnly).
const lostTargetName = "$lost"

// targetsFor returns the targets that apply to a Dockerfile. A target of a
// build whose Dockerfile is not known counts only when it names a stage of
// this file or holds a variable, so that a build elsewhere does not make
// every stage here shipped.
func (c composeInfo) targetsFor(path string, stages []Stage) []string {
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
// gave an error or was left out for its size, no folder under it could not
// be listed, and no file names a use that Flare cannot read (a FROM or
// Compose image with a variable, extends, include, a build of a Dockerfile
// that the walk did not read). A folder that is not in Read may hold a use
// that Flare did not understand, so no caller may take the absence of a use
// there as proof. Neither may a caller for a folder that holds a path of
// Skipped (unreadInSkipped): a file there with a Dockerfile or Compose name
// was never read. The Compose files are read before the Dockerfiles, because
// a build target that a Compose file names decides which stage of a
// Dockerfile is shipped; when a Compose file cannot be read, or a folder
// cannot be listed, every stage of every Dockerfile of the same repo counts
// as shipped, because the lost target could name any stage.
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
	var dockerfiles, composes, skipped []string
	unread, err := folders.WalkNoting(nil, func(path string, d fs.DirEntry) error {
		switch {
		case isDockerfile(d.Name()):
			dockerfiles = append(dockerfiles, path)
		case isComposeFile(d.Name()):
			composes = append(composes, path)
		}
		return nil
	}, func(dir string) { skipped = append(skipped, dir) })
	// A folder inside a chosen folder that the walk could not list is not
	// checked like a chosen folder that was not read (ruling R292).
	res.NotChecked = append(res.NotChecked, unread.NotChecked(inventory.KindBaseImage)...)
	// The worktrees that the walk left out are listed as not checked here
	// too, so that a scan of the docker area alone lists them. The engine
	// keeps one entry for each folder, as the entries have the same kind.
	res.NotChecked = append(res.NotChecked, inventory.WorktreeNotChecked(unread.Worktrees, inventory.KindPackage)...)
	// An excluded folder is listed here too, with the kind of the lock file
	// scan, so that the engine keeps one entry for it (ruling R843). Flare
	// did not look inside it, so a file there may use an image: the folder
	// itself goes to Skipped, which blocks the proof that an image is unused
	// for the chosen folder that holds it. It never goes to skipped, whose
	// folders FindName lists.
	res.NotChecked = append(res.NotChecked, inventory.ExcludedNotChecked(unread.Excluded, inventory.KindPackage)...)
	excluded := slices.Clone(unread.Excluded)
	res.Errors = append(res.Errors, unread.Errors...)
	res.Unread = unread
	if err != nil {
		return res, err
	}
	// A skipped worktree is read for the use of images only (ruling R659):
	// its Dockerfiles and Compose files may use an image, and without them
	// no image could be proven unused. Its files give no base image, no
	// component and no error line, because the person turned the worktrees
	// off. A worktree that cannot be read in full stays in skipped, so that
	// it gives no proof (unreadInSkipped).
	inWorktree := map[string]bool{}
	// A worktree met from two chosen folders is read once.
	for _, wt := range slices.Compact(slices.Sorted(slices.Values(unread.Worktrees))) {
		var found []string
		// The chosen folders inside this worktree: the walk of each reads
		// its files in full.
		var inner []string
		for _, r := range resolved {
			if underAnyPath(r, []string{wt}) {
				inner = append(inner, r)
			}
		}
		// The path is one that the walk gave, so it is already resolved; a
		// second resolve could follow a link that appeared during the scan.
		// The walk keeps the exclusions: an excluded folder inside a skipped
		// worktree is not read for use either, and it blocks the proof.
		wf := folders.Within(wt)
		wu, werr := wf.WalkNoting(nil, func(path string, d fs.DirEntry) error {
			// A path under a chosen folder is read in full from that
			// folder's own walk, so the use-only read leaves it alone.
			if (isDockerfile(d.Name()) || isComposeFile(d.Name())) && !underAnyPath(path, inner) {
				found = append(found, path)
			}
			return nil
		}, func(dir string) {
			// A folder under a chosen folder is read in full from that
			// folder's own walk, which reports its own skipped folders, so
			// it must not block the proof here, also when its name is one
			// that the walk skips, such as build (R573).
			if !underAnyPath(dir, inner) {
				skipped = append(skipped, dir)
			}
		})
		excluded = append(excluded, wu.Excluded...)
		if werr != nil || len(unreadFolders(wu)) > 0 {
			skipped = append(skipped, wt)
			continue
		}
		for _, p := range found {
			inWorktree[p] = true
			if isDockerfile(filepath.Base(p)) {
				dockerfiles = append(dockerfiles, p)
			} else {
				composes = append(composes, p)
			}
		}
	}
	// The walk gives each path once, also for nested chosen folders, and the
	// use-only read above leaves out the paths under a chosen folder. This is
	// a guard: a path found twice would give two inputs and components, and a
	// Compose command with the same -f twice. The first sight keeps its
	// place, so the order of the error lines does not change.
	dockerfiles, composes = uniquePaths(dockerfiles), uniquePaths(composes)
	repoOf := func(path string) string { return inventory.RepoOf(path, resolved, repos) }
	groupOf := func(path string) string {
		return inventory.GroupOf(path, repoOf(path), resolved, folders.Home(), groups)
	}
	scanned := map[string]bool{}
	for _, p := range dockerfiles {
		scanned[p] = true
	}
	// The Compose files of the real folders and those of skipped worktrees
	// are read apart, so that a worktree file never gives a target or a
	// wildcard to a real Dockerfile, and never merges with a real service.
	// A Dockerfile is scanned with the Compose files of its own side.
	var realComposes, wtComposes []string
	for _, p := range composes {
		if inWorktree[p] {
			wtComposes = append(wtComposes, p)
		} else {
			realComposes = append(realComposes, p)
		}
	}
	composeRepo := func(p string) string {
		if g := groupOf(p); g != "" {
			return g
		}
		return repoOf(p)
	}
	ci := readCompose(realComposes, scanned, composeRepo)
	ciWorktree := readCompose(wtComposes, scanned, composeRepo)
	// broken holds each path that Flare could not read in full, and lost
	// each repo that has a Compose file or a folder that Flare could not
	// read (a target there could name any stage).
	broken, lost := slices.Concat(ci.unproven, ciWorktree.unproven), map[string]bool{}
	// The order is the one that readCompose sorted the real files into, as
	// before worktrees, so the error lines keep their order.
	for _, p := range slices.Concat(realComposes, wtComposes) {
		bad := ci.bad
		if inWorktree[p] {
			bad = ciWorktree.bad
		}
		if err, ok := bad[p]; ok {
			if !inWorktree[p] {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", p, err))
			}
			broken = append(broken, p)
			lost[repoOf(p)] = true
		}
	}
	for _, p := range unreadFolders(unread) {
		lost[repoOf(filepath.Join(p, "x"))] = true
	}
	res.Files = append(res.Files, ci.uses...)
	for _, u := range ciWorktree.uses {
		u.Worktree = true
		res.Files = append(res.Files, u)
	}
	// A build can cross between the real folders and a skipped worktree. A
	// worktree Dockerfile is scanned with the targets of both sides, which
	// leans to shipped and so only raises the use. A real Dockerfile that a
	// worktree build targets is scanned again with both, and each image of a
	// stage that only the worktree target ships goes as a shipped ref on a
	// worktree Compose file (never as a second use of the same path).
	both := composeInfo{targets: map[string][]string{}}
	for _, side := range []composeInfo{ci, ciWorktree} {
		for df, ts := range side.targets {
			both.targets[df] = append(both.targets[df], ts...)
		}
		both.wildcard = append(both.wildcard, side.wildcard...)
	}
	wtBuilds := len(ciWorktree.targets) > 0 || len(ciWorktree.wildcard) > 0
	var crossed []RefUse
	for _, path := range dockerfiles {
		d, err := fileEntry(path)
		if err != nil {
			if !inWorktree[path] {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
			}
			broken = append(broken, path)
			continue
		}
		repo := repoOf(path)
		loc := inventory.Location{Path: path, Repo: repo, Group: groupOf(path)}
		side := ci
		if inWorktree[path] {
			side = both
		}
		r, err := scanDockerfile(path, d, loc, side, lost[repo])
		if err != nil {
			if !inWorktree[path] {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
			}
			broken = append(broken, path)
			continue
		}
		if inWorktree[path] {
			// Only the use of the file counts. A file that cannot be read
			// in full gives no proof, as for any other file.
			if r.unreadable {
				broken = append(broken, path)
			}
			if r.use != nil {
				u := *r.use
				u.Worktree = true
				res.Files = append(res.Files, u)
			}
			continue
		}
		if wtBuilds && r.use != nil {
			if r2, err := scanDockerfile(path, d, loc, both, lost[repo]); err == nil && r2.use != nil {
				for _, ref := range r2.use.Refs {
					if ref.Role == RoleShipped && !slices.ContainsFunc(r.use.Refs, func(n RefUse) bool { return n.Role == RoleShipped && n.Ref == ref.Ref }) {
						crossed = append(crossed, RefUse{Ref: ref.Ref, Role: RoleShipped, Image: ref.Image})
					}
				}
			}
		}
		if r.problem != "" {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %s", path, r.problem))
		}
		if r.unreadable {
			broken = append(broken, path)
		}
		res.Inputs = append(res.Inputs, r.in)
		res.Components = append(res.Components, r.in.Components...)
		res.NotChecked = append(res.NotChecked, r.in.NotChecked...)
		if r.use != nil {
			res.Files = append(res.Files, *r.use)
		}
	}
	if len(crossed) > 0 {
		// The host is the first worktree Compose file: its use row is one
		// that exists already, so no path gets a second row.
		for i := range res.Files {
			if res.Files[i].Worktree && res.Files[i].Kind == KindFileCompose {
				for _, ref := range crossed {
					if !slices.ContainsFunc(res.Files[i].Refs, func(n RefUse) bool { return n.Role == RoleShipped && n.Ref == ref.Ref }) {
						res.Files[i].Refs = append(res.Files[i].Refs, ref)
					}
				}
				break
			}
		}
	}
	res.Read = readInFull(resolved, broken, unread)
	res.Skipped = append(unreadInSkipped(resolved, skipped, broken, unread, folders), excluded...)
	return res, nil
}

// uniquePaths drops each path that came before, keeping the order of the
// first sight.
func uniquePaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	var out []string
	for _, p := range paths {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// unreadInSkipped returns, for each folder that the walk skipped by name
// (build, vendor, node_modules and the others), the first file there with a
// Dockerfile or Compose name, or the folder itself when it cannot be listed
// in full: Flare did not read that file, so the chosen folder that holds it
// proves no image unused (Result.Skipped; this narrows rulings R559 and
// R573). It does not take the folder out of Read: the files that the walk
// met are understood, so their rows are replaced, else a FROM line that
// changed would stay a use for as long as the skipped file exists. The
// files are listed by name and never read, because a file there is someone
// else's code or a generated one, whose findings the person cannot act on.
// The path of the file, and not its repo, marks the chosen folder: a repo
// can be above the chosen folder, and then it would mark none. A folder
// under a chosen folder that gives no proof already is not listed, because
// its answer would change nothing, and node_modules can hold many files.
// The listing adds no error line and no not checked entry, because a
// skipped folder is no problem to fix.
//
// A skipped folder that is an excluded folder or holds one (ruling R843) is
// not listed: Flare must not look inside an excluded folder, so the folder
// itself is given and blocks the proof.
func unreadInSkipped(chosen, skipped, broken []string, unread, folders inventory.Folders) []string {
	isFile := func(name string) bool { return isDockerfile(name) || isComposeFile(name) }
	var out []string
	for _, dir := range skipped {
		var holding []string
		for _, root := range chosen {
			if strings.HasPrefix(dir, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator)) {
				holding = append(holding, root)
			}
		}
		if len(readInFull(holding, slices.Concat(broken, out), unread)) == 0 {
			continue
		}
		if folders.HoldsExcluded(dir) {
			out = append(out, dir)
			continue
		}
		p, err := inventory.FindName(dir, isFile)
		switch {
		case err != nil:
			out = append(out, dir)
		case p != "":
			out = append(out, p)
		}
	}
	return out
}

// unreadFolders lists the folders that a walk could not list, except the
// cloud folders that it does not enter (ruling R574).
func unreadFolders(unread inventory.Folders) []string {
	out := append(slices.Clone(unread.Missing), unread.Unreadable...)
	for _, line := range unread.Errors {
		// The line names the folder first, then ": ".
		if p, _, ok := strings.Cut(line, ": "); ok {
			out = append(out, p)
		}
	}
	return out
}

// fileEntry returns the directory entry of a path that the walk found. The
// walk gave only the path, and the scan of one file needs the size, which
// the entry holds.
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
	notRead := append(slices.Clone(broken), unreadFolders(unread)...)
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

// dockerfileScan is what scanDockerfile read from one Dockerfile.
type dockerfileScan struct {
	in  inventory.Input
	use *FileUse // nil for a file that was left out for its size
	// unreadable says that the file's use is not known in full: it was left
	// out for its size, its here-document never closes, or a FROM reference
	// holds a variable.
	unreadable bool
	// problem is an error line for a file that was still read.
	problem string
}

// scanDockerfile reads one Dockerfile. loc is the location of its base
// images and ci the Compose files of the walk, for the targets of its
// builds; lostTarget says that a Compose file or folder of its repo could
// not be read, so every stage counts as shipped. The scan reads every
// Dockerfile again in each scan (it takes no cache), so a repo or group that
// changed with the chosen folders is never stale, and the fingerprint needs
// only the bytes.
func scanDockerfile(path string, d fs.DirEntry, loc inventory.Location, ci composeInfo, lostTarget bool) (dockerfileScan, error) {
	info, err := d.Info()
	if err != nil {
		return dockerfileScan{}, err
	}
	if info.Size() > maxDockerfileSize {
		return dockerfileScan{unreadable: true, in: inventory.Input{Path: path, Kind: KindDockerfile, NotChecked: []inventory.NotChecked{{
			Kind: inventory.KindBaseImage, Name: d.Name(), Location: path, Reason: inventory.ReasonUnparsed,
		}}}}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return dockerfileScan{}, err
	}
	sum := sha256.Sum256(data)
	out := dockerfileScan{in: inventory.Input{Path: path, Kind: KindDockerfile, Fingerprint: hex.EncodeToString(sum[:])}}
	in := &out.in
	stages, err := ParseStages(strings.NewReader(string(data)))
	if errors.Is(err, errUnclosedHeredoc) {
		// Read again as ParseFrom did, so that no base image and no
		// end-of-life finding is lost, and call every stage shipped.
		out.unreadable, out.problem = true, err.Error()
		lostTarget = true
		stages, err = parseStages(strings.NewReader(string(data)), false)
	}
	if err != nil {
		return dockerfileScan{}, err
	}
	targets := ci.targetsFor(path, stages)
	if lostTarget {
		targets = append(targets, lostTargetName)
	}
	buildOnly := BuildOnly(stages, targets)
	use := &FileUse{Path: path, Kind: KindFileDockerfile, Repo: loc.Group, Refs: []RefUse{}}
	out.use = use
	if use.Repo == "" {
		use.Repo = loc.Repo
	}
	seen, seenRole := map[string]int{}, map[string]int{}
	stageOf := map[string]string{RoleShipped: inventory.StageShipped, RoleBuildStage: inventory.StageBuild}
	checked := map[string]bool{}
	for i, s := range stages {
		if s.Image == "" {
			// "scratch" or an earlier stage: no image from a registry.
			continue
		}
		if strings.Contains(s.Ref, "$") {
			// The image, its tag or its digest is known only at build
			// time: a use that Flare cannot name. The whole reference is
			// checked, because "node:${V}" matches no local image (R560),
			// so it would prove nothing about the node images that the
			// line may use. A flag such as --platform is not in Ref.
			out.unreadable = true
		}
		role := RoleShipped
		if buildOnly[i] {
			role = RoleBuildStage
		}
		k := s.Ref + "\x00" + role
		j, ok := seenRole[k]
		if !ok {
			j = len(use.Refs)
			seenRole[k] = j
			use.Refs = append(use.Refs, RefUse{Ref: s.Ref, Role: role, Image: s.Image})
		}
		if id := s.StageID(); !slices.ContainsFunc(use.Refs[j].Stages, func(n string) bool { return strings.EqualFold(n, id) }) {
			use.Refs[j].Stages = append(use.Refs[j].Stages, id)
		}
		key := s.Image + ":" + s.Tag
		if j, dup := seen[key]; dup {
			// One component for each name and tag, so that its finding key
			// stays one; it is shipped when any of its lines is.
			if role == RoleShipped {
				in.Components[j].BaseImage.Stage = inventory.StageShipped
			}
			continue
		}
		b, reason := ParseBaseImage(s.Image, s.Tag)
		if reason != "" {
			// One entry for each stage, because the entry keeps from done
			// only the entries of its own stage.
			if k := key + "\x00" + s.StageID(); !checked[k] {
				checked[k] = true
				in.NotChecked = append(in.NotChecked, inventory.NotChecked{
					Kind: inventory.KindBaseImage, Name: s.Image, Version: s.Tag, Location: path, Reason: reason, Stage: s.StageID(),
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
				Stage:     stageOf[role],
				Ref:       s.Ref,
				StageName: s.StageID(),
			},
		})
	}
	return out, nil
}

// underAnyPath says whether path is one of the folders or inside one.
func underAnyPath(path string, folders []string) bool {
	for _, f := range folders {
		if path == f || strings.HasPrefix(path, strings.TrimSuffix(f, string(filepath.Separator))+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
