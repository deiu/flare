package docker

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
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
// that there is a chosen folder and that this scan read each one in full,
// with no file left unread in a folder that the walk skips (rulings R573 and
// R574; a stored row gives use, never this proof). RepoPage gives the GitHub page of a repo folder, "" when it has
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
// line names it or a shipped FROM line names it (ruling R556). It is also
// used when one of its tags may be the image of a Compose service that
// builds with no image: line (composeBuilt). It is a build
// stage image or unused only on proof: when FilesComplete is false, a file
// that Flare did not read could name it, so it counts as used
// (docs/conventions/hide-only-on-evidence.md).
//
// The files of a skipped worktree (FileUse.Worktree, ruling R659) are split
// off first. Everything but the use state comes from the real files only: the
// FROM lines, the Compose services, the stages, the builds, the repo link and
// the images that are not pulled. A worktree ref only raises the use state of
// an image, so an image is never unused while a worktree uses it, and its
// Froms can be empty for an image that only a worktree stage uses.
func UseOf(in UseInput) (map[string]inventory.DockerUse, []inventory.NotChecked) {
	var worktree []FileUse
	real := in
	real.Files = nil
	for _, f := range in.Files {
		if f.Worktree {
			worktree = append(worktree, f)
		} else {
			real.Files = append(real.Files, f)
		}
	}
	ext := factsOf(real.Files)
	builds := buildsByDockerfile(real.Files, ext)
	// Every file counts here: the guess only leans to used.
	buildOnly := buildOnlyServices(in.Files)
	pages := map[string]string{}
	uses := make(map[string]inventory.DockerUse, len(in.Images))
	for _, img := range in.Images {
		u := inventory.DockerUse{Built: isBuilt(img)}
		if len(img.Tags) > 0 {
			u.Tags = slices.Clone(img.Tags)
			slices.Sort(u.Tags)
		}
		containers := containersOf(img.ID, in.Containers)
		for _, c := range containers {
			u.Containers = append(u.Containers, containerRef(c, !img.ComposeLabels))
		}
		shipped := false
		stages := map[fromKey][]string{}
		for _, f := range real.Files {
			for _, r := range f.Refs {
				if !refMatches(r.Ref, img) {
					continue
				}
				switch r.Role {
				case RoleShipped, RoleBuildStage:
					u.Froms = addFrom(u.Froms, f, r)
					stages[fromKey{f.Path, r.Ref}] = append(stages[fromKey{f.Path, r.Ref}], r.Stages...)
					shipped = shipped || r.Role == RoleShipped
				case RoleComposeImage:
					u.Compose = append(u.Compose, composeRef(f, r, ext))
				}
			}
		}
		for i := range u.Froms {
			st := stages[fromKey{u.Froms[i].Dockerfile, u.Froms[i].Ref}]
			u.Froms[i].Build = buildOf(builds[u.Froms[i].Dockerfile], st)
			if len(st) > 0 {
				u.Froms[i].Stage = st[0]
			}
		}
		slices.SortFunc(u.Froms, func(a, b inventory.FromRef) int {
			return cmp.Or(strings.Compare(a.Dockerfile, b.Dockerfile), strings.Compare(a.Ref, b.Ref))
		})
		slices.SortFunc(u.Compose, compareCompose)
		switch {
		case len(u.Containers) > 0 || len(u.Compose) > 0 || shipped || !in.FilesComplete || composeBuilt(img.Tags, buildOnly):
			u.Use = inventory.UseUsed
		case len(u.Froms) > 0:
			u.Use = inventory.UseBuildStage
		default:
			u.Use = inventory.UseUnused
		}
		u.Use = raisedByWorktree(u.Use, img, worktree)
		if u.Built {
			u.Repo, u.Build = linkBuilt(img, real, pages, ext)
			if u.Build == nil {
				// A repo from the source label has no service; the
				// Compose labels add it only for that same repo.
				if repo, b := linkByLabel(img, containers, real, ext); b != nil && (u.Repo == "" || u.Repo == repo) {
					u.Repo, u.Build = repo, b
				}
			}
		} else {
			// A built image came from no registry, so it has nothing to
			// pull: docker pull of its tag could fetch an unrelated image
			// of the same name (spec 6, point 8).
			u.Pull = pullRef(img, u.Tags, containers)
			if u.Pull != "" {
				u.TaggedAt = img.LastTagTime
				u.Release = releaseOf(u.Pull)
			}
		}
		uses[img.ID] = u
	}
	return uses, notPulled(real)
}

// raisedByWorktree returns the use state after the files of skipped
// worktrees (ruling R659): a shipped FROM line or a Compose image of the
// image there makes it used, and a build-stage FROM line makes an unused
// image a build stage image. It never lowers the state, and it is the only
// way that a worktree changes the use.
func raisedByWorktree(use string, img Image, worktree []FileUse) string {
	for _, f := range worktree {
		for _, r := range f.Refs {
			if !refMatches(r.Ref, img) {
				continue
			}
			switch r.Role {
			case RoleShipped, RoleComposeImage:
				return inventory.UseUsed
			case RoleBuildStage:
				if use == inventory.UseUnused {
					use = inventory.UseBuildStage
				}
			}
		}
	}
	return use
}

// buildOnlyServices returns the names of the Compose services that build
// with no image: line (a compose_build record with no reference).
func buildOnlyServices(files []FileUse) []string {
	var out []string
	for _, f := range files {
		for _, r := range f.Refs {
			if f.Kind == KindFileCompose && r.Role == RoleComposeBuild && r.Ref == "" && r.Service != "" && !slices.Contains(out, r.Service) {
				out = append(out, r.Service)
			}
		}
	}
	return out
}

// composeBuilt says whether one of the tags may be the image of a Compose
// service that builds with no image: line. Compose names that image
// <project>-<service> (version 1: <project>_<service>), and the project comes
// from name:, COMPOSE_PROJECT_NAME or the folder, so Flare matches only the
// end of the name, with any tag. docker compose up runs that image again with
// its flaws, so a guess here leans to used (controller ruling on Task 4, I1;
// docs/conventions/hide-only-on-evidence.md). It links no repo: R561 does not
// let a guessed name prove which folder built the image.
func composeBuilt(tags, services []string) bool {
	for _, t := range tags {
		name, _, _ := parseRef(t)
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		for _, svc := range services {
			if strings.HasSuffix(name, "-"+svc) || strings.HasSuffix(name, "_"+svc) {
				return true
			}
		}
	}
	return false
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
// their commands may use after the checks of ruling R562. trustCompose is
// false when the image itself carries a Compose folder or files label
// (Image.ComposeLabels): a container inherits every LABEL of its image, so
// its Compose labels may come from the image, and an up -d in the folder
// that they name would be a command for the wrong place (anti-goal 1,
// R561). The container then has no Compose
// project, and its entry says to start it again by hand.
func containerRef(c Container, trustCompose bool) inventory.ContainerRef {
	ref := inventory.ContainerRef{Name: c.Name, State: c.State}
	if trustCompose {
		ref.Folder, ref.Project = c.WorkingDir, c.Project
		// Compose writes the config files of a project as one label,
		// joined with commas, in the order of its -f flags.
		for _, part := range strings.Split(c.ConfigFiles, ",") {
			if p := strings.TrimSpace(part); p != "" {
				ref.ConfigFiles = append(ref.ConfigFiles, p)
			}
		}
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

// fromKey is one FROM reference of one Dockerfile, as a FromRef holds it.
type fromKey struct{ dockerfile, ref string }

// addFrom adds one FROM line to the list, once for each Dockerfile and
// reference: a Dockerfile that names a reference in a shipped stage and in a
// build stage ships it (ruling R559).
func addFrom(froms []inventory.FromRef, f FileUse, r RefUse) []inventory.FromRef {
	shipped := r.Role == RoleShipped
	for i := range froms {
		if froms[i].Dockerfile == f.Path && froms[i].Ref == r.Ref {
			froms[i].Shipped = froms[i].Shipped || shipped
			return froms
		}
	}
	return append(froms, inventory.FromRef{Dockerfile: f.Path, Repo: f.Repo, Ref: r.Ref, Shipped: shipped})
}

// buildOf picks the Compose service that rebuilds a FROM line from the
// services that build its Dockerfile (sorted). build --pull refreshes only
// the stages that the target of the service needs, so the first choice is a
// service whose target is a stage of the line, then a service with no
// target, which builds the last stage. A service whose target names another
// stage may never build the line, so with only such services there is no
// build, and the entry gives no command (controller ruling on Task 7; spec
// 2, anti-goal 1). Stage names are not case sensitive in Docker. A stage
// with no name is listed by its index, which no target can name.
func buildOf(builds []inventory.ComposeRef, stages []string) *inventory.ComposeRef {
	for _, b := range builds {
		if b.Target != "" && slices.ContainsFunc(stages, func(s string) bool { return !stageIndex(s) && strings.EqualFold(s, b.Target) }) {
			return &b
		}
	}
	for _, b := range builds {
		if b.Target == "" {
			return &b
		}
	}
	return nil
}

// composeRef is one service of a Compose file as the use holds it. The scan
// puts the record of a service on the first of its files and lists them all
// in ComposeFiles; a record with no list names its own file. A service with
// a base file of extends among its files gets the mark and the project
// services of ruling R707, looked up by path in ext, so that a ref that an
// older build stored is marked too. A row that an older build stored for
// nested chosen folders can list a file twice, which would give the command
// a second -f, so each file is kept once.
func composeRef(f FileUse, r RefUse, ext fileFacts) inventory.ComposeRef {
	files := uniquePaths(r.ComposeFiles)
	if len(files) == 0 {
		files = []string{f.Path}
	}
	c := inventory.ComposeRef{
		Files: files, Service: r.Service, Image: r.Ref,
		Context: r.Context, Dockerfile: r.Dockerfile, Target: r.Target,
	}
	for _, p := range files {
		x := ext.ext[p]
		var by []string
		switch {
		case x.extended(r.Service):
			by = x.By
		case x != nil && len(x.UnsureBy) > 0:
			// A service that no readable extends names may still be
			// extended by one that Flare cannot read.
			by = x.UnsureBy
			c.BaseUnsure = true
		default:
			// A service that no file extends keeps its own command
			// (controller ruling on R707).
			continue
		}
		if c.Base == "" {
			c.Base = p
		}
		for _, b := range by {
			if !slices.Contains(c.ExtendedBy, b) {
				c.ExtendedBy = append(c.ExtendedBy, b)
			}
		}
		for _, u := range x.Users[r.Service] {
			if !slices.ContainsFunc(c.Users, func(o inventory.ComposeUser) bool { return o.File == u.File && o.Service == u.Service }) {
				c.Users = append(c.Users, u)
			}
		}
	}
	slices.Sort(c.ExtendedBy)
	slices.SortFunc(c.Users, func(a, b inventory.ComposeUser) int {
		return cmp.Or(strings.Compare(a.File, b.File), strings.Compare(a.Service, b.Service))
	})
	c.Undeclared = undeclared(files, ext.proj)
	return c
}

// fileFacts holds, by path, what this scan read about each Compose file as
// a whole: its mark as a base file of extends (FileUse.Extended) and its
// named volumes and networks (FileUse.Project). Both are looked up by path,
// so that a ref that an older build stored gets them too (R573 merges the
// stored refs of a folder that is not read in full).
type fileFacts struct {
	ext  map[string]*ExtendedFile
	proj map[string]*ComposeProject
}

// factsOf builds the fileFacts of the Compose files of the use.
func factsOf(files []FileUse) fileFacts {
	out := fileFacts{ext: map[string]*ExtendedFile{}, proj: map[string]*ComposeProject{}}
	for _, f := range files {
		if f.Kind != KindFileCompose {
			continue
		}
		if f.Extended != nil {
			out.ext[f.Path] = f.Extended
		}
		if f.Project != nil {
			out.proj[f.Path] = f.Project
		}
	}
	return out
}

// undeclared returns the named volumes and networks that the services of
// the files use and that none of the files declares (missingNames), with
// "unread" when a file has an entry that Flare cannot read: a command that
// loads the files with -f is refused by Docker then (controller ruling on
// R707). A file that this scan did not read adds nothing.
func undeclared(files []string, proj map[string]*ComposeProject) []string {
	var uses, declares []string
	unread := false
	for _, p := range files {
		if x := proj[p]; x != nil {
			uses = append(uses, x.Uses...)
			declares = append(declares, x.Declares...)
			unread = unread || x.Unread
		}
	}
	return missingNames(uses, declares, unread)
}

func compareCompose(a, b inventory.ComposeRef) int {
	return cmp.Or(slices.Compare(a.Files, b.Files), strings.Compare(a.Service, b.Service), strings.Compare(a.Image, b.Image))
}

// hasBuild says whether a Compose record comes from a service with a build:.
// The scan sets the context or the Dockerfile of every such service (one of
// them as written when it holds a variable), and neither of any other.
func hasBuild(r RefUse) bool {
	return r.Context != "" || r.Dockerfile != ""
}

// stageIndex says whether a stage is named by its index (Stage.StageID).
func stageIndex(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

// buildsByDockerfile maps each Dockerfile that a Compose service builds to
// every such service, looked up by the Dockerfile path: a service with no
// image: line has a compose_build record with no reference, and it still
// builds the file. The services are sorted by file and service, so that
// buildOf does not depend on the order of the files.
func buildsByDockerfile(files []FileUse, ext fileFacts) map[string][]inventory.ComposeRef {
	out := map[string][]inventory.ComposeRef{}
	for _, f := range files {
		if f.Kind != KindFileCompose {
			continue
		}
		for _, r := range f.Refs {
			if (r.Role != RoleComposeImage && r.Role != RoleComposeBuild) || !hasBuild(r) || r.Dockerfile == "" {
				continue
			}
			out[r.Dockerfile] = append(out[r.Dockerfile], composeRef(f, r, ext))
		}
	}
	for _, list := range out {
		slices.SortFunc(list, compareCompose)
	}
	return out
}

// linkBuilt links a built image to the repo that builds it, only on evidence
// (ruling R561). The first evidence is a Compose service with an image: line
// that names one of its tags and a build:; it gives the repo of the Compose
// file and the service. When services build the same tag in two ways (in
// two folders, or from two Dockerfiles, contexts or targets), which one
// built the image on this Mac is not proven, and the image gets no repo.
// Else the label org.opencontainers.image.source may pick the one repo among
// those of the files whose GitHub page equals it. The label is only
// compared: its text never goes into the use, so it can never reach a
// command, the output or a log.
func linkBuilt(img Image, in UseInput, pages map[string]string, ext fileFacts) (string, *inventory.ComposeRef) {
	var found []inventory.ComposeRef
	var builds []composeBuildKey
	for _, f := range in.Files {
		if f.Kind != KindFileCompose {
			continue
		}
		for _, r := range f.Refs {
			if r.Role == RoleComposeImage && hasBuild(r) && refMatches(r.Ref, img) {
				found = append(found, composeRef(f, r, ext))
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

// isBuilt says whether the image was built on this Mac. An image with no
// registry digest was never pushed or pulled. A containerd image store gives
// every image a digest, so there Docker's own record of the build decides
// (Image.BuiltHere). An image with no such record (an older Docker, or an
// inspect that failed) keeps the digest rule, so a containerd store that
// cannot say still reads a local build as pulled; that is the old weakness,
// and it only shows a docker pull step that the person can see is wrong.
func isBuilt(img Image) bool {
	return img.BuiltHere || (img.Digest == "" && len(img.Digests) == 0)
}

// linkByLabel links a built image to the Compose service that built it when
// Compose's own labels and the files of a container prove it (ruling R561):
// the image carries the project and service labels that Compose writes on an
// image that it builds, a container of the image has Compose labels that are
// trusted (the image has no folder or files label of its own), the same
// project, one tag of the image is <project>-<service> or <project>_<service>
// (the name that Compose gives an image that it builds, which also stops an
// image built FROM such an image and so inheriting its labels), and exactly
// one file that this scan read is one of the container's config files and
// holds a service of that name that builds. The result carries the project
// of the container: a service with no image: line builds <project>-<service>,
// so the rebuild command must name that project with -p, or it would rebuild
// the image of the default project of the file. Any doubt gives
// no link: two matches, a worktree file, no container. The labels are only
// compared; the service in the result is the parsed one from the file, so
// label text never reaches a command.
func linkByLabel(img Image, containers []Container, in UseInput, ext fileFacts) (string, *inventory.ComposeRef) {
	if img.ComposeService == "" || img.ComposeProject == "" || img.ComposeLabels {
		return "", nil
	}
	if !hasComposeTag(img) {
		return "", nil
	}
	var repo string
	var found []inventory.ComposeRef
	for _, c := range containers {
		if c.Project != img.ComposeProject {
			continue
		}
		cfg := containerRef(c, true).ConfigFiles
		for _, f := range in.Files {
			if f.Kind != KindFileCompose || !slices.Contains(cfg, f.Path) {
				continue
			}
			for _, r := range f.Refs {
				if r.Role == RoleComposeBuild && r.Service == img.ComposeService && hasBuild(r) {
					ref := composeRef(f, r, ext)
					ref.Project = img.ComposeProject
					if !slices.ContainsFunc(found, func(o inventory.ComposeRef) bool { return slices.Equal(o.Files, ref.Files) && o.Service == ref.Service }) {
						found = append(found, ref)
						repo = f.Repo
					}
				}
			}
		}
	}
	if len(found) != 1 {
		return "", nil
	}
	return repo, &found[0]
}

// hasComposeTag says whether a tag of the image is the name that Compose
// gives an image that it builds from its project and service.
func hasComposeTag(img Image) bool {
	for _, t := range img.Tags {
		name, _, _ := parseRef(t)
		if name == img.ComposeProject+"-"+img.ComposeService || name == img.ComposeProject+"_"+img.ComposeService {
			return true
		}
	}
	return false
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
// image (ruling R575, as the controller tightened it on Task 4, I3): only a
// tag whose name equals a repository that Docker records a pull from
// (Image.PulledFrom), and with no such record only a tag whose name equals the
// name of one of the image's registry digests, because a local alias (docker tag node:22 me/web:1) names a repository
// that the image never came from, and docker pull of it fetches another
// image (spec 6, point 8). Among those tags, the one that a container of the
// image was started from comes first, then the first sorted one; with none
// it returns "". The tag is given as Docker lists it.
func pullRef(img Image, tags []string, containers []Container) string {
	names := map[string]bool{}
	for _, d := range img.Digests {
		if n, _, ok := strings.Cut(d, "@"); ok {
			name, _, _ := parseRef(n)
			names[name] = true
		}
	}
	// Docker's record of the pulls is better than the digests: a containerd
	// image store gives a local alias a digest of its own name, so the
	// digest rule alone would take the alias for a pulled name. With no
	// record, the digest rule stays, with that weakness.
	if len(img.PulledFrom) > 0 {
		names = map[string]bool{}
		for _, n := range img.PulledFrom {
			names[n] = true
		}
	}
	var pullable []string
	for _, t := range tags {
		if name, _, _ := parseRef(t); names[name] {
			pullable = append(pullable, t)
		}
	}
	for _, c := range containers {
		want := NormalizeRef(c.ImageRef)
		if c.ImageRef == "" || strings.Contains(want, "$") {
			continue
		}
		for _, t := range pullable {
			if NormalizeRef(t) == want {
				return t
			}
		}
	}
	if len(pullable) > 0 {
		return pullable[0]
	}
	return ""
}

// releaseOf maps the pull tag to its release with the rule of the FROM line
// scan (R437), nil when the tag names none. Ref is the tag as written, so
// that a later rule names the tag that a pull would fetch.
func releaseOf(pull string) *inventory.BaseImageInfo {
	b, reason := ParseBaseImage(splitRef(pull))
	if reason != "" {
		return nil
	}
	return &inventory.BaseImageInfo{Product: b.Product, Cycle: b.Cycle, Variant: b.Variant, CycleIn: b.CycleIn, Ref: pull}
}

// notPulled lists each FROM reference of each Dockerfile that names no local
// image, once for each Dockerfile and reference, sorted by Dockerfile and
// reference (ruling R565). A reference that the scan lists as no_tag
// already is left out (one with a variable, or one with no tag, such as
// FROM node), so that one line is not listed twice; a variable also leaves
// the image with no name.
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
			if listedNoTag(r.Ref) {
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

// listedNoTag says whether the Dockerfile scan lists the line of a reference
// as no_tag, with the same rule (ParseBaseImage on the name and tag as
// written).
func listedNoTag(ref string) bool {
	name, tag := splitRef(ref)
	_, reason := ParseBaseImage(name, tag)
	return reason == inventory.ReasonNoTag
}
