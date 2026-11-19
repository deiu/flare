package things

// This file holds the entries of the Docker group (Docker group design,
// sections 3 and 6): which entry owns each Docker finding, and the title,
// steps, commands and effort of each entry. Inside the engine each entry is
// a thing of its own (ruling R553), so done rows, kept bodies, ignores and
// "Tomorrow" marks work per entry; the output puts them into one group.

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// The kind of the group thing, the kind of every entry, and the ID of the
// group (ruling R568).
const (
	KindDocker      = "docker"
	KindDockerEntry = "docker_entry"
	GroupID         = "docker"
)

// Entry kinds: what the person changes for the entry (spec 3, rulings R554,
// R555, R564 and R576).
const (
	// EntryFromTag is the end-of-life finding of a FROM line: change its
	// tag.
	EntryFromTag = "from_tag"
	// EntryFromPull is the image package findings of the local image that a
	// FROM line names: pull it again and rebuild.
	EntryFromPull = "from_pull"
	// EntryContainers is an image that containers run.
	EntryContainers = "containers"
	// EntryCompose is an image that a Compose image: line names and no
	// container runs.
	EntryCompose = "compose"
	// EntryBuilt is an image built on this Mac.
	EntryBuilt = "built"
	// EntryNoFix is one source package with no fix, across every image.
	EntryNoFix = "no_fix"
	// EntryImage is an image whose use Flare cannot tell.
	EntryImage = "image"
	// EntryUnused is every image that nothing uses.
	EntryUnused = "unused"
)

// ReasonUnused is the reason of an entry whose most urgent findings are all
// in images that nothing uses (ruling R563). ReasonBuildOnly is the reason
// when some of those images are used only by a build stage: such an image
// runs while the person builds, so "cannot do harm now" would be false
// (controller ruling on Task 7). The cap of R558 is the same for both.
const (
	ReasonUnused    = "unused"
	ReasonBuildOnly = "build_only"
)

// The effort codes of the entries that no other thing has (ruling R563).
const (
	EffortPull   = "pull"
	EffortRemove = "remove"
	// EffortMoveTag and EffortWaitRebuild are the efforts of an entry whose
	// image a pull cannot fix (rules R686 and R687).
	EffortMoveTag     = "move_tag"
	EffortWaitRebuild = "wait_rebuild"
)

// DockerEntry is what an entry of the Docker group says on top of its
// thing: which FROM line, image or package it is about, the containers of
// its image, the owners of its images when they are other entries
// (AlsoUsedBy, R555), and its commands.
// Commands is never nil, so the JSON is [] for an entry with only steps.
type DockerEntry struct {
	Entry      string `json:"entry"`
	Dockerfile string `json:"dockerfile,omitempty"`
	Repo       string `json:"repo,omitempty"`
	Ref        string `json:"ref,omitempty"`
	Stage      string `json:"stage,omitempty"`
	// StageID is the stage of a FROM line, its name else its index: the
	// part of the entry ID that tells two lines of one Dockerfile apart. A
	// not checked line covers only the entries of its own stage, and the
	// group view keys a line by it (controller ruling on Task 8).
	StageID    string                   `json:"stage_id,omitempty"`
	Images     []string                 `json:"images,omitempty"`
	Package    string                   `json:"package,omitempty"`
	Containers []inventory.ContainerRef `json:"containers,omitempty"`
	AlsoUsedBy []string                 `json:"also_used_by,omitempty"`
	Commands   []DockerCommand          `json:"commands"`
}

// DockerCommand is one command of an entry and the folder to run it in. The
// folder is never part of the command: the app copies it as
// cd '<folder>' && <command>, as it does for a plan (ruling R562).
type DockerCommand struct {
	Folder  string `json:"folder,omitempty"`
	Command string `json:"command"`
}

// entryKey is the entry of one finding, with the fields that every finding
// of the entry shares. The ID is never split again to read them back,
// because a path may hold "|".
type entryKey struct {
	id, place, entry string
	// dockerfile, repo, ref and stage are the FROM line of a from_tag or
	// from_pull entry; ref is the image ref of any other image entry.
	dockerfile, repo, ref, stage string
	// stageID is the stage of the FROM line, its name else its index, as
	// the entry ID holds it.
	stageID string
	// from is the FROM line of a from_pull entry.
	from *inventory.FromRef
	// distro and pkg are the source package of a no_fix entry.
	distro, pkg string
}

// entryOf returns the entry of a component, and false for a component that
// is not part of the Docker group. noFix says that the finding has no fix
// (ownsNoFix): only that part of the order of ruling R555 needs the finding
// and not its component.
//
// An image package finding goes, in this order, to: unused, when the image
// is proven unused, also with no fix, so that the one docker rmi of the
// unused entry removes every image it lists; no_fix; the pull entry of the
// first shipped FROM line that names the image; the containers of the
// image; a Compose image: line; a built image with a proven repo; the pull
// entry of the first build-stage FROM line; a built image with no repo; and
// last the image itself, "Flare cannot tell what uses it". An image package
// with no Docker use was stored by an older build and keeps its image thing
// (ruling R555).
func entryOf(c inventory.Component, noFix bool) (entryKey, bool) {
	switch {
	case c.Kind == inventory.KindBaseImage:
		ref := fromRefOf(c)
		stage, stageName := inventory.StageShipped, ""
		if c.BaseImage != nil {
			stageName = c.BaseImage.StageName
			if c.BaseImage.Stage == inventory.StageBuild {
				stage = inventory.StageBuild
			}
		}
		return entryKey{
			id: fromID(c.Location.Path, stageName, ref, "tag"), place: PlaceCode, entry: EntryFromTag,
			dockerfile: c.Location.Path, repo: dockerRepo(c.Location), ref: ref, stage: stage, stageID: stageName,
		}, true
	case c.Kind != inventory.KindImagePackage || c.Docker == nil:
		return entryKey{}, false
	}
	d, ref := c.Docker, c.Location.ImageRef
	image := func(entry string) entryKey {
		return entryKey{id: "docker|" + entry + "|" + ref, place: PlaceMac, entry: entry, ref: ref}
	}
	switch {
	case d.Use == inventory.UseUnused:
		return entryKey{id: "docker|unused", place: PlaceMac, entry: EntryUnused}, true
	case noFix:
		distro, _, _ := strings.Cut(c.Ecosystem, ":")
		return entryKey{id: "docker|no_fix|" + distro + "|" + c.Name, place: PlaceMac, entry: EntryNoFix, distro: distro, pkg: c.Name}, true
	}
	if from, ok := firstFrom(d.Froms, true); ok {
		return pullEntry(from), true
	}
	switch {
	case len(d.Containers) > 0:
		return image(EntryContainers), true
	case len(d.Compose) > 0:
		return image(EntryCompose), true
	case d.Built && d.Repo != "":
		return image(EntryBuilt), true
	}
	if from, ok := firstFrom(d.Froms, false); ok {
		return pullEntry(from), true
	}
	if d.Built {
		return image(EntryBuilt), true
	}
	return image(EntryImage), true
}

// entryOfFinding is entryOf with the no-fix part of the order read from the
// finding.
func entryOfFinding(f finding.Finding) (entryKey, bool) {
	return entryOf(f.Component, ownsNoFix(f))
}

// ownsNoFix says whether a finding goes to the no_fix entry of its package.
// A malicious package has no fix either, but "Wait for a fix" is the wrong
// step for it and the no_fix entry is never urgent: it stays with the use of
// its image and keeps its tier, as the cap of ruling R558 lets it (builder
// ruling on Task 7, after the controller ruling on Task 5).
func ownsNoFix(f finding.Finding) bool {
	return f.Fix.NoFix && f.Kind != finding.KindMalicious
}

// pullEntry is the from_pull entry of one FROM line.
func pullEntry(from inventory.FromRef) entryKey {
	stage := inventory.StageBuild
	if from.Shipped {
		stage = inventory.StageShipped
	}
	return entryKey{
		id: fromID(from.Dockerfile, from.Stage, from.Ref, "pull"), place: PlaceCode, entry: EntryFromPull,
		dockerfile: from.Dockerfile, repo: from.Repo, ref: from.Ref, stage: stage, stageID: from.Stage, from: &from,
	}
}

// fromID is the ID of an entry of a FROM line: the Dockerfile, the stage of
// the line (its name, else its index) and the image name with no tag and no
// digest. The tag and the digest are the version of the line, so a new tag
// or a Renovate digest bump keeps the entry, with its ignore, its
// "Tomorrow" mark and no false done row (controller ruling on Task 7, which
// narrows R553: popover spec 4.2, "the ignore holds when the version
// changes"). Two lines of one image name in one stage would share an entry;
// a stage has one FROM line, so only a stored row of an older build, with
// no stage, can do that.
func fromID(dockerfile, stage, ref, part string) string {
	return "docker|from|" + dockerfile + "|" + stage + "|" + finding.ImageName(ref) + "|" + part
}

// firstFrom returns the first FROM line, by Dockerfile and then ref, whose
// stage is shipped (or only a build stage, with shipped false). UseOf sorts
// the lines already; the minimum is taken again so that a stored use in
// another order still gives the same owner.
func firstFrom(froms []inventory.FromRef, shipped bool) (inventory.FromRef, bool) {
	var best inventory.FromRef
	found := false
	for _, f := range froms {
		if f.Shipped != shipped {
			continue
		}
		if !found || f.Dockerfile < best.Dockerfile || f.Dockerfile == best.Dockerfile && f.Ref < best.Ref {
			best, found = f, true
		}
	}
	return best, found
}

// fromRefOf returns the reference of a FROM line as the line writes it
// (BaseImageInfo.Ref, ruling R554). A component of an older build has none;
// its SourceID, else its name and tag, stands in, so that the ID keeps the
// tag and never panics on a component with no base image data.
func fromRefOf(c inventory.Component) string {
	if c.BaseImage != nil && c.BaseImage.Ref != "" {
		return c.BaseImage.Ref
	}
	if c.SourceID != "" {
		return c.SourceID
	}
	if c.Version == "" {
		return c.Name
	}
	return c.Name + ":" + c.Version
}

// dockerRepo is the repo of a Dockerfile as the file use gives it (the
// group, else the repo), so that the tag and pull entries of one line name
// the same repo.
func dockerRepo(l inventory.Location) string {
	if l.Group != "" {
		return l.Group
	}
	return l.Repo
}

// entryName returns the name and location of an entry: the ref and the
// Dockerfile of a FROM line, the image ref and its container names, the
// image ref and its Compose file, the image ref of a built image or an
// image, the package and the distro of no_fix, and the words of the
// unused entry.
func entryName(e entryKey, top inventory.Component) (name, location string) {
	switch e.entry {
	case EntryFromTag, EntryFromPull:
		return e.ref, e.dockerfile
	case EntryContainers:
		return e.ref, strings.Join(containerNames(top.Docker.Containers), ", ")
	case EntryCompose:
		if c := top.Docker.Compose; len(c) > 0 && len(c[0].Files) > 0 {
			return e.ref, c[0].Files[0]
		}
		return e.ref, ""
	case EntryNoFix:
		return e.pkg, e.distro
	case EntryUnused:
		return "Unused images", ""
	}
	return e.ref, ""
}

func containerNames(cs []inventory.ContainerRef) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

// fillEntry sets the entry, the action and the effort of an entry thing
// from its findings, most urgent first (rulings R562 to R564).
func fillEntry(t *Thing, e entryKey, fs []finding.Finding) {
	top := fs[0]
	entry := &DockerEntry{
		Entry: e.entry, Dockerfile: e.dockerfile, Repo: e.repo, Ref: e.ref, Stage: e.stage, StageID: e.stageID, Commands: []DockerCommand{},
	}
	if e.entry != EntryFromTag {
		entry.Images = imageRefs(fs)
	}
	switch e.entry {
	case EntryNoFix:
		entry.Package = e.pkg
	case EntryContainers:
		entry.Containers = slices.Clone(top.Component.Docker.Containers)
	case EntryBuilt:
		entry.Repo = top.Component.Docker.Repo
	}
	if e.entry != EntryFromTag {
		entry.AlsoUsedBy = alsoUsedBy(e.id, fs)
	}

	var a finding.Action
	var effort string
	switch e.entry {
	case EntryFromTag:
		// The action of finding.rebuildAction (ruling R457) stands: the
		// person changes the tag on the line.
		a, effort = top.Action, EffortCodeChange
	case EntryFromPull:
		a, effort = pullAction(e, top.Component.Docker, entry)
	case EntryContainers:
		a, effort = containersAction(e, top.Component.Docker, entry)
	case EntryCompose:
		a, effort = composeAction(e, top.Component.Docker, entry)
	case EntryBuilt:
		a = finding.Action{Type: finding.ActionRebuildImage, Title: "Rebuild " + e.ref, Steps: []string{}}
		a.Steps = rebuild(e.ref, top.Component.Docker, entry, a.Steps)
		effort = EffortRebuild
	case EntryImage:
		a = finding.Action{Type: finding.ActionRebuildImage, Title: "Pull a new copy of " + e.ref, Steps: []string{}}
		a.Steps = pull(top.Component.Docker, entry, a.Steps)
		a.Steps = append(a.Steps, "Flare cannot tell what uses this image.")
		effort = EffortPull
	case EntryNoFix:
		// A fix of the maker never comes to a tag out of support, so its
		// images get the move of rule 1 in place of the wait (R686).
		a = finding.Action{Type: finding.ActionRemoveOrMitigate, Title: "No fix yet for " + e.pkg, Steps: []string{"In " + strings.Join(entry.Images, ", ") + "."}}
		moves, all := movesOf(fs)
		for _, p := range moves {
			a.Steps = append(a.Steps, outOfSupportStep(p.Tag), "Use "+moveName(p)+" in place of "+p.Tag+".")
		}
		if !all {
			a.Steps = append(a.Steps, "Wait for a fix, or move these images to another base image.")
		}
		effort = EffortNoFix
	case EntryUnused:
		// A new pull of a tag out of support brings back the same flaws, so
		// its images name the move, and the pull stays for the others (R686).
		a = finding.Action{Type: finding.ActionRemovePackage, Title: "Remove the images that nothing uses", Steps: []string{}}
		moves, all := movesOf(fs)
		for _, p := range moves {
			a.Steps = append(a.Steps, outOfSupportStep(p.Tag), "If you still need "+p.Tag+", use "+moveName(p)+" in its place.")
		}
		if !all {
			a.Steps = append(a.Steps, "If you still need one, pull a new copy: docker pull <ref>")
		}
		if refs := unusedRefs(fs); len(refs) > 0 {
			entry.Commands = append(entry.Commands, DockerCommand{Command: "docker rmi " + strings.Join(quoteAll(refs), " ")})
		}
		effort = EffortRemove
	}
	pa, pe, advised := pullAdviceAction(e, top, fs, entry)
	if advised {
		a, effort = pa, pe
		entry.Commands = []DockerCommand{}
	}
	// With only flaws whose fix the data cannot tell, a pull or a rebuild
	// would promise a fix that Flare cannot name, so the entry asks the
	// person to read the advisory, as a repo does (rulings R464 and R562).
	// The unused entry keeps its docker rmi: a removed image has no flaw,
	// whatever the advisory says. An image out of support keeps its move: a
	// frozen image cannot be fixed by reading an advisory.
	if e.entry != EntryUnused && !(advised && effort == EffortMoveTag) && !slices.ContainsFunc(fs, func(f finding.Finding) bool { return !f.Fix.Unknown }) {
		a, effort = top.Action, EffortCheckAdvisory
		entry.Commands = []DockerCommand{}
	}
	if len(entry.Commands) > 0 {
		a.Command, a.Folder = entry.Commands[0].Command, entry.Commands[0].Folder
	}
	if a.Steps == nil {
		a.Steps = []string{}
	}
	t.Entry = entry
	t.Action = a
	t.Actions = []finding.Action{a}
	t.Effort = Label{Code: effort, Label: effortLabels[effort]}
}

// pullAdviceAction is the action of an entry whose image a pull cannot fix
// (rules R686 and R687). Rule 1 comes first and needs only the most urgent
// finding: its tag is the tag of the whole image. Rule 2 needs every finding
// of the entry, because one flaw that is new in the pulled copy can still
// be fixed by a pull. Neither gives a command: a command would have to hold
// the tag that the feed's data named, and a pull is what does not help
// (R562). A built image is rebuilt, never pulled, so it is left to its own
// action.
func pullAdviceAction(e entryKey, top finding.Finding, fs []finding.Finding, entry *DockerEntry) (finding.Action, string, bool) {
	d := top.Component.Docker
	switch e.entry {
	case EntryImage, EntryContainers, EntryCompose, EntryFromPull:
	default:
		return finding.Action{}, "", false
	}
	if d == nil || d.Built {
		return finding.Action{}, "", false
	}
	a := finding.Action{Type: finding.ActionRebuildImage, Steps: []string{}}
	if p := top.Pull; p != nil && p.Rule == finding.PullOutOfSupport {
		name := moveName(*p)
		if p.MoveTo == "" {
			a.Title = "Move " + p.Tag + " to a supported tag"
		} else {
			a.Title = "Move " + p.Tag + " to " + p.MoveTo
		}
		a.Steps = append(a.Steps, outOfSupportStep(p.Tag))
		switch e.entry {
		case EntryImage:
			a.Steps = append(a.Steps, "Use "+name+" in place of "+p.Tag+", then remove "+p.Tag+" with docker rmi.")
		case EntryContainers:
			a.Steps = append(a.Steps, "Start "+strings.Join(containerNames(d.Containers), ", ")+" again from "+name+" in place of "+p.Tag+".")
		case EntryCompose:
			file := "the Compose file"
			if len(d.Compose) > 0 && len(d.Compose[0].Files) > 0 {
				file = d.Compose[0].Files[0]
			}
			a.Steps = append(a.Steps, "Change image: "+p.Tag+" to "+name+" in "+file+", then run docker compose up -d in its folder.")
		case EntryFromPull:
			a.Steps = append(a.Steps, "Change FROM "+e.ref+" to FROM "+name+" in "+e.dockerfile+", then rebuild the image and test it.")
		}
		return a, EffortMoveTag, true
	}
	for _, f := range fs {
		if f.Pull == nil || f.Pull.Rule != finding.PullRebuildPending {
			return finding.Action{}, "", false
		}
	}
	p := top.Pull
	a.Title = "Wait for a new copy of " + p.Tag
	a.Steps = append(a.Steps, "You pulled "+p.Tag+" on "+p.PulledOn+". The flaws are still in that copy, so a new pull helps only after the image is rebuilt.")
	return a, EffortWaitRebuild, true
}

// outOfSupportStep is the first step of rule 1 (R689), which every entry of
// an image out of support gives in the same words.
func outOfSupportStep(tag string) string {
	return "The release of " + tag + " is out of support, so its maker no longer gives it security fixes and a pull cannot fix its flaws."
}

// moveName names the tag to move to in a step: the tag of rule 1, else the
// words for any supported one.
func moveName(p finding.PullAdvice) string {
	if p.MoveTo == "" {
		return "a tag of a supported release"
	}
	return p.MoveTo
}

// movesOf returns the rule 1 advice of the findings of an entry that spans
// several images, one for each tag and sorted by tag, and whether every
// finding has it. Rule 1 follows the tag, so the findings of one image agree.
func movesOf(fs []finding.Finding) ([]finding.PullAdvice, bool) {
	byTag := map[string]finding.PullAdvice{}
	all := true
	for _, f := range fs {
		if p := f.Pull; p != nil && p.Rule == finding.PullOutOfSupport {
			byTag[p.Tag] = *p
		} else {
			all = false
		}
	}
	moves := make([]finding.PullAdvice, 0, len(byTag))
	for _, tag := range slices.Sorted(maps.Keys(byTag)) {
		moves = append(moves, byTag[tag])
	}
	return moves, all
}

// pullAction is the action of a FROM line whose local image has findings:
// build --pull through the Compose service that builds the Dockerfile, so
// that Compose applies its own context, target and arguments. A bare
// docker build would drop the target and build another stage under the
// Compose tag, and without Compose Flare cannot prove the build folder
// (ruling R562, which changes spec 3.1). The FromRef holds the service of
// the stage of the line (docker.UseOf). An image built on this Mac came
// from no registry, so --pull of it could fetch an unrelated image of that
// name (spec 6, point 8): the person rebuilds it first, with no command.
func pullAction(e entryKey, d *inventory.DockerUse, entry *DockerEntry) (finding.Action, string) {
	if d.Built {
		return finding.Action{
			Type: finding.ActionRebuildImage, Title: "Rebuild " + e.ref + " and then the image of " + filepath.Base(e.dockerfile),
			Steps: []string{"Rebuild " + e.ref + " in the folder that builds it, then rebuild the image of " + e.dockerfile + "."},
		}, EffortRebuild
	}
	a := finding.Action{Type: finding.ActionRebuildImage, Title: "Pull " + e.ref + " again and rebuild", Steps: []string{}}
	switch cmds, step := composeBuild(e.from.Build, pullVerb); {
	case len(cmds) > 0:
		entry.Commands = append(entry.Commands, cmds...)
	case step != "":
		a.Steps = append(a.Steps, step)
	default:
		a.Steps = append(a.Steps, "Rebuild the image of "+e.dockerfile+" with docker build --pull, in the folder that you build it from.")
	}
	return a, EffortPull
}

// containersAction is the action of an image that containers use: a new
// copy of the image, then each container started again. A Compose project
// is started again with docker compose up -d in its folder, with -p for
// its name and -f for each of its config files, only when that folder still
// holds every config file (spec 2, anti-goal 1: a moved folder gets no
// command). A built image is rebuilt, never pulled (spec 6, point 8).
func containersAction(e entryKey, d *inventory.DockerUse, entry *DockerEntry) (finding.Action, string) {
	names := strings.Join(containerNames(d.Containers), ", ")
	a := finding.Action{Type: finding.ActionRebuildImage, Steps: []string{}}
	effort := EffortPull
	if d.Built {
		a.Title = "Rebuild " + e.ref + " and start " + names + " again"
		a.Steps = rebuild(e.ref, d, entry, a.Steps)
		effort = EffortRebuild
	} else {
		a.Title = "Pull " + e.ref + " and start " + names + " again"
		a.Steps = pull(d, entry, a.Steps)
	}
	// An up -d with no new image first only starts the old image again, and
	// as the first command it would be the action of the entry. With no
	// command for the image, each container gets the step.
	image := len(entry.Commands) > 0
	var done []string
	for _, c := range d.Containers {
		if cmd, ok := projectUp(c); ok && image {
			key := cmd.Folder + "\x00" + cmd.Command
			if !slices.Contains(done, key) {
				done = append(done, key)
				entry.Commands = append(entry.Commands, cmd)
			}
			continue
		}
		a.Steps = append(a.Steps, "Stop "+c.Name+" and start it again from the new image.")
	}
	return a, effort
}

// composeAction is the action of an image that only Compose image: lines
// use: a new copy, then docker compose up -d of each service in the folder
// of its Compose files, which the walk read (ruling R576). A built image is
// rebuilt instead of pulled, as for its containers.
func composeAction(e entryKey, d *inventory.DockerUse, entry *DockerEntry) (finding.Action, string) {
	var services []string
	for _, c := range d.Compose {
		if !slices.Contains(services, c.Service) {
			services = append(services, c.Service)
		}
	}
	a := finding.Action{Type: finding.ActionRebuildImage, Steps: []string{}}
	effort := EffortPull
	if d.Built {
		a.Title = "Rebuild " + e.ref + " for " + strings.Join(services, ", ")
		a.Steps = rebuild(e.ref, d, entry, a.Steps)
		effort = EffortRebuild
	} else {
		a.Title = "Pull " + e.ref + " for " + strings.Join(services, ", ")
		a.Steps = pull(d, entry, a.Steps)
	}
	// As for containers, an up -d comes only after a command that gives the
	// new image. A service that two records name gives one command.
	if len(entry.Commands) == 0 {
		return a, effort
	}
	for _, c := range d.Compose {
		cmds, step := composeCommands(c, "up -d")
		for _, cmd := range cmds {
			if !slices.Contains(entry.Commands, cmd) {
				entry.Commands = append(entry.Commands, cmd)
			}
		}
		if step != "" && !slices.Contains(a.Steps, step) {
			a.Steps = append(a.Steps, step)
		}
	}
	return a, effort
}

// pull adds docker pull of the ref that a container or a registry names
// (ruling R575), or the step that says to pull from where the image came
// from when no such ref is proven or it fails the check of ruling R562.
func pull(d *inventory.DockerUse, entry *DockerEntry, steps []string) []string {
	if safeRef(d.Pull) {
		entry.Commands = append(entry.Commands, DockerCommand{Command: "docker pull " + quote(d.Pull)})
		return steps
	}
	return append(steps, "Pull a new copy of the image from the registry that it came from.")
}

// rebuild adds the Compose rebuild of a built image whose service is proven
// (DockerUse.Build, ruling R561), or the step that names
// docker build --pull --no-cache with no folder. --no-cache is there because
// the flaws of a built image are often in packages that its Dockerfile
// installs: --pull refreshes only the base image, and when its digest did not
// change Docker reuses the cached install layer and keeps the old package
// (ruling R751, which changes the command form of R561 and R562).
func rebuild(ref string, d *inventory.DockerUse, entry *DockerEntry, steps []string) []string {
	switch cmds, step := composeBuild(d.Build, rebuildVerb); {
	case len(cmds) > 0:
		entry.Commands = append(entry.Commands, cmds...)
		return steps
	case step != "":
		return append(steps, step)
	}
	return append(steps, "Rebuild "+ref+" with docker build --pull --no-cache in the folder that builds it.")
}

// The two build verbs. A FROM line pulls its base image, and a new base image
// makes the later layers build again, so it needs no --no-cache. A built
// image keeps its cached install layers unless --no-cache is given (R751).
const (
	pullVerb    = "build --pull"
	rebuildVerb = "build --pull --no-cache"
)

// composeBuild is docker compose build of one service with the given verb,
// as composeCommands gives it.
func composeBuild(b *inventory.ComposeRef, verb string) ([]DockerCommand, string) {
	if b == nil {
		return nil, ""
	}
	return composeCommands(*b, verb)
}

// composeCommands gives the docker compose commands of one service. A
// service of a base file of extends gets no command of its own, because
// Docker loads a base file only through the project file that extends it
// and can refuse it alone (ruling R707): it gets one command for each
// project file that extends the service, with that file's own service, in
// the folder of that file. When a project file or service fails a check,
// when no project file extends the service, or when Flare is not sure that
// the file is a base file, the service gets the step of baseStep and no
// command: a command for some of the projects would leave the others on the
// old image. step is empty when the service is no base service; then no
// command means that a value failed a check of R562.
func composeCommands(c inventory.ComposeRef, verb string) (cmds []DockerCommand, step string) {
	if c.Base == "" {
		if len(c.Undeclared) > 0 {
			return nil, undeclaredStep(c.Files, c.Undeclared, verb, c.Service)
		}
		if cmd, ok := composeService(c, verb); ok {
			return []DockerCommand{cmd}, ""
		}
		return nil, ""
	}
	if !c.BaseUnsure && len(c.Users) > 0 {
		for _, u := range c.Users {
			if len(u.Undeclared) > 0 {
				return nil, undeclaredStep([]string{u.File}, u.Undeclared, verb, u.Service)
			}
			cmd, ok := composeService(inventory.ComposeRef{Files: []string{u.File}, Service: u.Service, Project: c.Project}, verb)
			if !ok {
				return nil, baseStep(c)
			}
			cmds = append(cmds, cmd)
		}
		return cmds, ""
	}
	return nil, baseStep(c)
}

// undeclaredStep is the step of a Compose file whose services use or
// inherit a named volume, network, secret or config that the files of its
// command do not declare (controller ruling on R707): Docker refuses such a
// file as a project ("refers to undefined volume"), so it gets no command
// for any of its services. The step says what the command would have done
// and for which service, because the card shows no command. A name from
// the file goes into the words only when it is short and printable: the
// file is data that Flare does not control.
func undeclaredStep(files, names []string, verb, service string) string {
	do := "rebuild"
	if verb == "up -d" {
		do = "start"
	}
	if !sayable(service) {
		service = "the service"
	}
	what := do + " " + service
	var words []string
	unread := false
	for _, n := range names {
		if n == inventory.ComposeUndeclaredUnread {
			unread = true
			continue
		}
		kind, name, _ := strings.Cut(n, ":")
		if sayable(name) {
			words = append(words, "the "+kind+" "+name)
		} else {
			words = append(words, "a "+kind+" whose name Flare does not show")
		}
	}
	list := strings.Join(files, ", ")
	if len(words) == 0 && unread {
		return "Flare gives no command to " + what + ": " + list + " has a volumes:, networks:, secrets: or configs: entry that Flare cannot read, " +
			"so Flare cannot tell whether Docker loads the file. Check that entry, then " + what + " with docker compose in the folder of the file."
	}
	return "Flare gives no command to " + what + ": " + list + " uses " + strings.Join(words, ", ") +
		" and does not declare it at the top level, so Docker refuses the file. Declare it in " + list + ", or " + what +
		" from the Compose project that declares it."
}

// sayable says whether a name from a Compose file may go into the words of
// a step: short, valid UTF-8 and printable.
func sayable(s string) bool {
	return s != "" && len(s) <= 128 && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// baseStep is the step of a service of a base file of extends that gets no
// command (ruling R707). It names the base file and the files that extend
// it, or that may extend it when Flare is not sure.
func baseStep(c inventory.ComposeRef) string {
	by := strings.Join(c.ExtendedBy, ", ")
	if c.BaseUnsure {
		return "Flare gives no command for " + c.Base + ": it may be a base file that another Compose file extends, because Flare cannot read the extends: line of " +
			by + ". Run the command from the Compose project that uses it."
	}
	verb := "extends"
	if len(c.ExtendedBy) > 1 {
		verb = "extend"
	}
	if len(c.Users) == 0 {
		return "Flare gives no command for " + c.Base + ": it is a base file that " + by + " " + verb +
			", not a Compose project of its own, and Flare found no service that extends " + c.Service + ". Run the command from the Compose project that uses " + c.Service + "."
	}
	return "Flare gives no command for " + c.Base + ": it is a base file that " + by + " " + verb +
		", not a Compose project of its own. Run the command from each of those files, with the service that extends " + c.Service + "."
}

// composeService is one docker compose command of one service, run in the
// folder of its Compose files, with -f for each file in merge order: with
// -f, Compose reads no override file by itself, and an override can hold
// the build, its target or the ports (controller ruling on Task 4, which
// amends R562 and R576). The files of one service are in one folder; a
// file elsewhere or any value that fails the checks gives no command.
func composeService(c inventory.ComposeRef, verb string) (DockerCommand, bool) {
	if !serviceRe.MatchString(c.Service) || len(c.Files) == 0 || (c.Project != "" && !projectRe.MatchString(c.Project)) {
		return DockerCommand{}, false
	}
	dir := filepath.Dir(c.Files[0])
	if !safeFolder(dir) {
		return DockerCommand{}, false
	}
	var b strings.Builder
	b.WriteString("docker compose")
	if c.Project != "" {
		b.WriteString(" -p " + quote(c.Project))
	}
	for _, f := range c.Files {
		name := filepath.Base(f)
		if filepath.Dir(f) != dir || !finding.SafeInQuotes(name) {
			return DockerCommand{}, false
		}
		b.WriteString(" -f " + quote(name))
	}
	b.WriteString(" " + verb + " " + quote(c.Service))
	return DockerCommand{Folder: dir, Command: b.String()}, true
}

// projectUp is docker compose up -d of the Compose project of a container,
// in the working folder that its labels name. It is given only when that
// folder exists and holds every config file of the label, so the command
// loads the project that started the container; -p keeps a project that
// was started with another name than its folder (ruling R562). A file is
// named relative to the folder, and a file outside it gives no command.
func projectUp(c inventory.ContainerRef) (DockerCommand, bool) {
	if !projectRe.MatchString(c.Project) || len(c.ConfigFiles) == 0 || !safeFolder(c.Folder) {
		return DockerCommand{}, false
	}
	if fi, err := os.Stat(c.Folder); err != nil || !fi.IsDir() {
		return DockerCommand{}, false
	}
	var b strings.Builder
	b.WriteString("docker compose -p " + quote(c.Project))
	for _, f := range c.ConfigFiles {
		p := f
		if !filepath.IsAbs(p) {
			p = filepath.Join(c.Folder, p)
		}
		rel, err := filepath.Rel(c.Folder, p)
		if err != nil || !filepath.IsLocal(rel) || !finding.SafeInQuotes(rel) {
			return DockerCommand{}, false
		}
		if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
			return DockerCommand{}, false
		}
		b.WriteString(" -f " + quote(rel))
	}
	b.WriteString(" up -d")
	return DockerCommand{Folder: c.Folder, Command: b.String()}, true
}

// unusedRefs returns every tag of every image of the unused entry that
// passes the check of ruling R562, sorted. docker rmi of one tag of an
// image with two tags only removes that tag, so every tag is named.
func unusedRefs(fs []finding.Finding) []string {
	var out []string
	for _, f := range fs {
		tags := []string{f.Component.Location.ImageRef}
		if d := f.Component.Docker; d != nil && len(d.Tags) > 0 {
			tags = d.Tags
		}
		for _, t := range tags {
			if safeRef(t) && !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	slices.Sort(out)
	return out
}

// imageRefs returns the image refs of the findings of an entry, sorted.
func imageRefs(fs []finding.Finding) []string {
	var out []string
	for _, f := range fs {
		if r := f.Component.Location.ImageRef; r != "" && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return out
}

// alsoUsedBy returns the owners of the images of an entry that are not the
// entry itself, sorted (R555: "the other entries that use the same image
// name the owner"). The owner of an image is the entry of its findings that
// have a fix (entryOf), so a no_fix entry names the FROM line or the
// containers that hold the rest of the flaws of each of its images.
func alsoUsedBy(id string, fs []finding.Finding) []string {
	var out []string
	for _, f := range fs {
		if f.Component.Kind != inventory.KindImagePackage {
			continue
		}
		if o, ok := entryOf(f.Component, false); ok && o.id != id && !slices.Contains(out, o.id) {
			out = append(out, o.id)
		}
	}
	slices.Sort(out)
	return out
}

// The checks of ruling R562 for a value from Docker, a Compose file or a
// Dockerfile that goes into a command. Docker refs and Compose names have
// these forms; a value of any other form gives no command, never a quoted
// guess. A value never starts with "-", so none reads as an option.
var (
	refRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)
	serviceRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	// projectRe is the rule of Compose for a project name.
	projectRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
)

// safeRef reports whether an image reference may go into a command: the
// form of ruling R562, with at most one "@" (the digest).
func safeRef(ref string) bool {
	return refRe.MatchString(ref) && strings.Count(ref, "@") <= 1
}

// safeFolder reports whether a folder may be the folder of a command: an
// absolute path that is safe in single quotes, because the app copies it as
// cd '<folder>'.
func safeFolder(dir string) bool {
	return filepath.IsAbs(dir) && finding.SafeInQuotes(dir)
}

// quote puts a checked value in single quotes. Every value of a command is
// quoted, also a ref whose form needs none, so that no later change of a
// check can let a value split into two words (controller ruling on Task 7).
func quote(s string) string {
	return "'" + s + "'"
}

func quoteAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = quote(s)
	}
	return out
}
