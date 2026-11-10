package docker

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// dockerHubHosts are the names of the default registry. Docker writes an
// image of Docker Hub without them, so a reference that names them is the
// same image (ruling R560).
var dockerHubHosts = []string{"docker.io/", "index.docker.io/", "registry-1.docker.io/"}

// NormalizeRef returns an image reference in the normal form that the use of
// an image compares (ruling R560): the Docker Hub host and then "library/"
// are dropped, and ":latest" is added when the reference has no tag and no
// digest. A reference with a variable is returned as written, so that it
// matches nothing: its value is known only at build time.
func NormalizeRef(ref string) string {
	if ref == "" || strings.Contains(ref, "$") {
		return ref
	}
	name, tag, digest := parseRef(ref)
	out := name
	if tag != "" {
		out += ":" + tag
	}
	if digest != "" {
		out += "@" + digest
	}
	if tag == "" && digest == "" {
		out += ":latest"
	}
	return out
}

// parseRef splits a reference into its name in normal form, its tag and its
// digest.
func parseRef(ref string) (name, tag, digest string) {
	if i := strings.Index(ref, "@"); i >= 0 {
		ref, digest = ref[:i], ref[i+1:]
	}
	name, tag = splitRef(ref)
	for _, h := range dockerHubHosts {
		if rest, ok := strings.CutPrefix(name, h); ok {
			name = rest
			break
		}
	}
	// "library/" is the folder of the official images on Docker Hub only; on
	// another registry it is a part of the name.
	return strings.TrimPrefix(name, "library/"), tag, digest
}

// refMatches says whether a reference of a FROM or Compose line names a
// local image (ruling R560). A reference with a digest names that content
// whatever its tag says, as Docker reads it, so it matches by the digest
// alone, also under another registry name: a mirror holds the same image, and
// a miss would make a used image look unused. Any other reference matches by
// any tag of the image, in normal form.
func refMatches(ref string, img Image) bool {
	if ref == "" || strings.Contains(ref, "$") {
		return false
	}
	_, _, digest := parseRef(ref)
	if digest != "" {
		if img.Digest == digest {
			return true
		}
		for _, d := range img.Digests {
			if _, dg, ok := strings.Cut(d, "@"); ok && dg == digest {
				return true
			}
		}
		return false
	}
	want := NormalizeRef(ref)
	for _, t := range img.Tags {
		if NormalizeRef(t) == want {
			return true
		}
	}
	return false
}

// UseInput is what the use of the images is worked out from: the image and
// container lists of a scan where Docker answered, the use of each
// Dockerfile and Compose file of the chosen folders (from this scan and the
// stored rows of folders that it did not read), and FilesComplete, which says
// that every chosen folder was read in full now or before (rulings R573 and
// R574). RepoPage gives the GitHub page of a repo folder, "" when it has
// none; it is a parameter so that this package reads no Git file. A nil
// RepoPage links no image by its label.
type UseInput struct {
	Images        []Image
	Containers    []Container
	Files         []FileUse
	FilesComplete bool
	RepoPage      func(repo string) string
}

// UseOf returns the use of each image by image ID, untagged images included,
// and a not checked entry with the reason image_not_pulled for each FROM
// reference of each Dockerfile that names no local image (ruling R565). The
// caller calls it only in a scan where Docker answered, because only then do
// the lists hold every image and every container (all=1).
//
// An image is used when a container of it exists in any state (a stopped
// container keeps its image, and docker rmi would fail), a Compose image:
// line names it or a shipped FROM line names it (ruling R556). It is a build
// stage image or unused only on proof: when FilesComplete is false, a file
// that Flare did not read could name it, so it counts as used
// (docs/conventions/hide-only-on-evidence.md).
func UseOf(in UseInput) (map[string]inventory.DockerUse, []inventory.NotChecked) {
	builds := buildsByDockerfile(in.Files)
	pages := map[string]string{}
	uses := make(map[string]inventory.DockerUse, len(in.Images))
	for _, img := range in.Images {
		u := inventory.DockerUse{Built: img.Digest == "" && len(img.Digests) == 0}
		if len(img.Tags) > 0 {
			u.Tags = slices.Clone(img.Tags)
			slices.Sort(u.Tags)
		}
		containers := containersOf(img.ID, in.Containers)
		for _, c := range containers {
			u.Containers = append(u.Containers, containerRef(c))
		}
		shipped := false
		for _, f := range in.Files {
			for _, r := range f.Refs {
				if !refMatches(r.Ref, img) {
					continue
				}
				switch r.Role {
				case RoleShipped, RoleBuildStage:
					u.Froms = addFrom(u.Froms, f, r, builds)
					shipped = shipped || r.Role == RoleShipped
				case RoleComposeImage:
					u.Compose = append(u.Compose, composeRef(f, r))
				}
			}
		}
		slices.SortFunc(u.Froms, func(a, b inventory.FromRef) int {
			return cmp.Or(strings.Compare(a.Dockerfile, b.Dockerfile), strings.Compare(a.Ref, b.Ref))
		})
		slices.SortFunc(u.Compose, compareCompose)
		switch {
		case len(u.Containers) > 0 || len(u.Compose) > 0 || shipped || !in.FilesComplete:
			u.Use = inventory.UseUsed
		case len(u.Froms) > 0:
			u.Use = inventory.UseBuildStage
		default:
			u.Use = inventory.UseUnused
		}
		if u.Built {
			u.Repo, u.Build = linkBuilt(img, in, pages)
		} else {
			// A built image came from no registry, so it has nothing to
			// pull: docker pull of its tag could fetch an unrelated image
			// of the same name (spec 6, point 8).
			u.Pull = pullRef(img, u.Tags, containers)
		}
		uses[img.ID] = u
	}
	return uses, notPulled(in)
}

// containersOf returns the containers of one image, running first, then by
// name (ruling R555), so that the order of Docker's list never reaches a
// stored body. A container is tied to its image by the image ID only: a tag
// can move to a newer image while the container keeps the old one.
func containersOf(id string, all []Container) []Container {
	var out []Container
	for _, c := range all {
		if c.ImageID == id {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b Container) int {
		ra, rb := a.State == stateRunning, b.State == stateRunning
		if ra != rb {
			if ra {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// containerRef is the part of a container that the entries show and that
// their commands may use after the checks of ruling R562.
func containerRef(c Container) inventory.ContainerRef {
	ref := inventory.ContainerRef{Name: c.Name, State: c.State, Folder: c.WorkingDir, Project: c.Project}
	// Compose writes the config files of a project as one label, joined
	// with commas; the first is the file that the project was started from.
	if first, _, _ := strings.Cut(c.ConfigFiles, ","); strings.TrimSpace(first) != "" {
		ref.ConfigFile = strings.TrimSpace(first)
	}
	if c.State == stateRunning {
		for _, p := range c.Ports {
			if p.PublicPort > 0 && !isLoopback(p.IP) {
				ref.Exposed = true
				break
			}
		}
	}
	return ref
}

// addFrom adds one FROM line to the list, once for each Dockerfile and
// reference: a Dockerfile that names a reference in a shipped stage and in a
// build stage ships it (ruling R559).
func addFrom(froms []inventory.FromRef, f FileUse, r RefUse, builds map[string]inventory.ComposeRef) []inventory.FromRef {
	shipped := r.Role == RoleShipped
	for i := range froms {
		if froms[i].Dockerfile == f.Path && froms[i].Ref == r.Ref {
			froms[i].Shipped = froms[i].Shipped || shipped
			return froms
		}
	}
	from := inventory.FromRef{Dockerfile: f.Path, Repo: f.Repo, Ref: r.Ref, Shipped: shipped}
	if b, ok := builds[f.Path]; ok {
		from.Build = &b
	}
	return append(froms, from)
}

// composeRef is one service of a Compose file as the use holds it.
func composeRef(f FileUse, r RefUse) inventory.ComposeRef {
	return inventory.ComposeRef{
		File: f.Path, Service: r.Service, Image: r.Ref,
		Context: r.Context, Dockerfile: r.Dockerfile, Target: r.Target,
	}
}

func compareCompose(a, b inventory.ComposeRef) int {
	return cmp.Or(strings.Compare(a.File, b.File), strings.Compare(a.Service, b.Service), strings.Compare(a.Image, b.Image))
}

// hasBuild says whether a Compose record comes from a service with a build:.
// The scan sets the context or the Dockerfile of every such service (one of
// them as written when it holds a variable), and neither of any other.
func hasBuild(r RefUse) bool {
	return r.Context != "" || r.Dockerfile != ""
}

// buildsByDockerfile maps each Dockerfile that a Compose service builds to
// one such service, looked up by the Dockerfile path: a service with no
// image: line has a compose_build record with no reference, and it still
// builds the file. When several services build one Dockerfile, a service
// with no target wins, because it builds the last stage, which is the one
// that ships; then the first by file and service, so that the choice does not
// depend on the order of the files.
func buildsByDockerfile(files []FileUse) map[string]inventory.ComposeRef {
	out := map[string]inventory.ComposeRef{}
	for _, f := range files {
		if f.Kind != KindFileCompose {
			continue
		}
		for _, r := range f.Refs {
			if (r.Role != RoleComposeImage && r.Role != RoleComposeBuild) || !hasBuild(r) || r.Dockerfile == "" {
				continue
			}
			c := composeRef(f, r)
			cur, ok := out[r.Dockerfile]
			if !ok || betterBuild(c, cur) {
				out[r.Dockerfile] = c
			}
		}
	}
	return out
}

func betterBuild(a, b inventory.ComposeRef) bool {
	if (a.Target == "") != (b.Target == "") {
		return a.Target == ""
	}
	return compareCompose(a, b) < 0
}

// linkBuilt links a built image to the repo that builds it, only on evidence
// (ruling R561). The first evidence is a Compose service with an image: line
// that names one of its tags and a build:; it gives the repo of the Compose
// file and the service. When services build the same tag in two ways (in
// two folders, or from two Dockerfiles, contexts or targets), which one
// built the image on this Mac is not proven, and the image gets no repo. Else the label org.opencontainers.image.source may pick the one repo
// among those of the files whose GitHub page equals it. The label is only
// compared: its text never goes into the use, so it can never reach a
// command, the output or a log.
func linkBuilt(img Image, in UseInput, pages map[string]string) (string, *inventory.ComposeRef) {
	var found []inventory.ComposeRef
	var builds []composeBuildKey
	for _, f := range in.Files {
		if f.Kind != KindFileCompose {
			continue
		}
		for _, r := range f.Refs {
			if r.Role == RoleComposeImage && hasBuild(r) && refMatches(r.Ref, img) {
				found = append(found, composeRef(f, r))
				k := composeBuildKey{repo: f.Repo, dir: filepath.Dir(f.Path), context: r.Context, dockerfile: r.Dockerfile, target: r.Target}
				if !slices.Contains(builds, k) {
					builds = append(builds, k)
				}
			}
		}
	}
	switch {
	case len(builds) > 1:
		return "", nil
	case len(found) > 0:
		b := slices.MinFunc(found, compareCompose)
		return builds[0].repo, &b
	}
	if img.Source == "" || in.RepoPage == nil {
		return "", nil
	}
	label := labelPage(img.Source)
	var match []string
	for _, f := range in.Files {
		if f.Repo == "" || slices.Contains(match, f.Repo) {
			continue
		}
		page, ok := pages[f.Repo]
		if !ok {
			page = in.RepoPage(f.Repo)
			pages[f.Repo] = page
		}
		if page != "" && strings.EqualFold(page, label) {
			match = append(match, f.Repo)
		}
	}
	// Two clones of one GitHub repo give the same page, and the label
	// cannot say which folder built the image.
	if len(match) != 1 {
		return "", nil
	}
	return match[0], nil
}

// composeBuildKey is one build of a tag. Two services that build the tag
// with the same folder, context, Dockerfile and target build the same image;
// any other pair does not. The repo alone cannot tell them apart: two
// projects with no Git folder under one chosen folder share the chosen folder
// as their repo, and a rebuild in the wrong one is anti-goal 1 of the spec.
type composeBuildKey struct {
	repo, dir, context, dockerfile, target string
}

// labelPage puts a source label in the form of a repo page
// (https://github.com/<owner>/<repo>) for the compare: the label may end in
// ".git" or "/". GitHub names are not case sensitive, so the caller compares
// with EqualFold. A label with any other text equals no page.
func labelPage(source string) string {
	s := strings.TrimSuffix(strings.TrimSpace(source), "/")
	return strings.TrimSuffix(s, ".git")
}

// pullRef returns the reference that docker pull may fetch for a pulled
// image (ruling R575): the tag that a container of the image was started
// from, else the first tag whose name equals the name of one of its registry
// digests, else "". The first sorted tag alone is not enough: it can be a
// local alias, and docker pull of it fetches another image (spec 6, point 8).
// The tag is given as Docker lists it.
func pullRef(img Image, tags []string, containers []Container) string {
	for _, c := range containers {
		want := NormalizeRef(c.ImageRef)
		if c.ImageRef == "" || strings.Contains(want, "$") {
			continue
		}
		for _, t := range tags {
			if NormalizeRef(t) == want {
				return t
			}
		}
	}
	names := map[string]bool{}
	for _, d := range img.Digests {
		if n, _, ok := strings.Cut(d, "@"); ok {
			name, _, _ := parseRef(n)
			names[name] = true
		}
	}
	for _, t := range tags {
		if name, _, _ := parseRef(t); names[name] {
			return t
		}
	}
	return ""
}

// notPulled lists each FROM reference of each Dockerfile that names no local
// image, once for each Dockerfile and reference, sorted by Dockerfile and
// reference (ruling R565). A reference with a variable is left out: the scan
// lists that line already, and its image cannot be named.
func notPulled(in UseInput) []inventory.NotChecked {
	var out []inventory.NotChecked
	seen := map[string]bool{}
	for _, f := range in.Files {
		if f.Kind != KindFileDockerfile {
			continue
		}
		for _, r := range f.Refs {
			if (r.Role != RoleShipped && r.Role != RoleBuildStage) || r.Ref == "" || strings.Contains(r.Ref, "$") {
				continue
			}
			key := f.Path + "\x00" + r.Ref
			if seen[key] || slices.ContainsFunc(in.Images, func(img Image) bool { return refMatches(r.Ref, img) }) {
				continue
			}
			seen[key] = true
			out = append(out, inventory.NotChecked{
				Kind: inventory.KindBaseImage, Name: r.Ref, Location: f.Path, Reason: inventory.ReasonImageNotPulled,
			})
		}
	}
	slices.SortFunc(out, func(a, b inventory.NotChecked) int {
		return cmp.Or(strings.Compare(a.Location, b.Location), strings.Compare(a.Name, b.Name))
	})
	return out
}
