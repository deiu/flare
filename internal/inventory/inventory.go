// Package inventory holds what the engine found on the Mac: the components it
// checks against the feed and the inputs it could not check. The inventory
// never leaves the Mac (docs/conventions/inventory-stays-on-the-mac.md).
package inventory

import "time"

// Kind says where a component came from. The finding class (tool, code or
// image) and the fix action depend on it.
type Kind string

// Component kinds.
const (
	KindApp          Kind = "app"
	KindFormula      Kind = "formula"
	KindCask         Kind = "cask"
	KindExtension    Kind = "extension"
	KindPackage      Kind = "package"
	KindImagePackage Kind = "image_package"
	KindOS           Kind = "os"
	KindRuntime      Kind = "runtime"
	KindBaseImage    Kind = "base_image"
)

// Component is one installed thing with a version. Ecosystem and Name are the
// feed's names for it; for an app, cask or extension they are set by
// match.Resolve from the product mapping, and SourceID keeps the raw identity
// that the scanner saw (bundle ID, cask, extension ID, formula, image ref).
type Component struct {
	Kind      Kind           `json:"kind"`
	Ecosystem string         `json:"ecosystem"`
	Name      string         `json:"name"`
	Version   string         `json:"version"`
	SourceID  string         `json:"source_id"`
	Location  Location       `json:"location"`
	Dep       *DepInfo       `json:"dep,omitempty"`
	App       *AppInfo       `json:"app,omitempty"`
	Runtime   *RuntimeInfo   `json:"runtime,omitempty"`
	BaseImage *BaseImageInfo `json:"base_image,omitempty"`
	Exposure  Exposure       `json:"exposure"`
	// Docker is the use of the image that holds an image package: who runs
	// it and which files name it (set by the engine after the scan, nil for
	// every other kind and for a component of an older build). Like
	// Exposure it can change with no change to the image, so componentID
	// leaves it out.
	Docker *DockerUse `json:"docker,omitempty"`
	// SelfUpdates is set by match.Resolve on a cask whose product updates
	// itself: the Caskroom folder then holds the version that brew installed,
	// which can be older than the app that updated itself (ruling R10). It
	// must stay in the JSON: componentID hashes the component as JSON, so a
	// stored match is found again only when this flag is part of its identity.
	SelfUpdates bool `json:"self_updates,omitempty"`
}

// Location says where a component was found: a path on disk, the repository
// it belongs to, or the Docker image that holds it.
type Location struct {
	Path        string `json:"path"`
	Repo        string `json:"repo"`
	ImageRef    string `json:"image_ref"`
	ImageDigest string `json:"image_digest"`
	// Group is the folder that the things group a lock file or a Dockerfile
	// by, when it is not Repo: the main working folder of a linked Git
	// worktree, or a project folder under the home folder kept in Git (or a
	// repo above the home) when that repo holds more than the chosen folder
	// (GroupOf, ruling R436). It is "" when the things use Repo. It is never part of a
	// finding key, which keeps Repo, so marks and first seen times stay.
	Group string `json:"group,omitempty"`
	// Branch is the branch that a linked Git worktree has checked out
	// (WorktreeBranch), "" for the main tree, a detached HEAD, a HEAD that Flare cannot read and every file
	// that is no worktree's. The plan shows it as a label (ruling R654). It
	// is never part of a finding key, and no command holds it.
	Branch string `json:"branch,omitempty"`
	// Detached is true for a file in a linked worktree whose HEAD is a bare
	// commit. A worktree whose HEAD Flare cannot read has neither Branch nor
	// Detached, and the plan says that it cannot read the branch.
	Detached bool `json:"detached,omitempty"`
}

// Override is one entry of the overrides map of a pnpm lock file: Range is
// the range of the key ("uuid@>=8.0.0 <11.1.1" has ">=8.0.0 <11.1.1"), "" for
// a key that is the name only, and Value is what the entry sets.
type Override struct {
	Range string `json:"range,omitempty"`
	Value string `json:"value"`
}

// DepInfo describes a code dependency. DirectKnown is false when the lock file
// cannot say whether the dependency is direct; the blast radius then assumes
// the worst. GoCalled is nil when no Go call data exists.
type DepInfo struct {
	LockFile    string   `json:"lock_file"`
	Direct      bool     `json:"direct"`
	DirectKnown bool     `json:"direct_known"`
	Dev         bool     `json:"dev"`
	Chain       []string `json:"chain"`
	GoCalled    *bool    `json:"go_called"`
	// StdlibBuild is set on the standard library of a go.mod when Flare
	// worked out the Go that builds the module and put its version in
	// Version, instead of the go line (ruling R58).
	StdlibBuild bool `json:"stdlib_build"`
	// Yarn says which Yarn wrote a yarn.lock: YarnClassic (Yarn 1) or
	// YarnBerry (Yarn 2 and later). The two take other commands to update a
	// package, and only the lock file scan has the bytes that tell them
	// apart. It is "" for every other lock file, and when it is not known.
	Yarn string `json:"yarn,omitempty"`
	// Workspace is set when the lock file belongs to a workspace with
	// members (package.json "workspaces" for npm and Yarn, more than one
	// importer for pnpm, which ignores that field, or a uv workspace). A pnpm fix then runs in every member, and only then:
	// pnpm update -r at the root of a plain repo would also update nested
	// projects that are not part of it.
	Workspace bool `json:"workspace,omitempty"`
	// Manifest is the package.json of the first pnpm importer that lists
	// this package, as a slash path relative to the folder of the lock file
	// ("package.json" for the root importer, "packages/web/package.json" for
	// a member). The fix plan reads the line of the package from it, because
	// in a workspace the root package.json may not list a member's package
	// (ruling R435). It is "" for every other lock file, for a package that
	// no importer lists, and for an importer outside the lock folder.
	Manifest string `json:"manifest,omitempty"`
	// DevSection is set when the Pipfile lists the name only under
	// [dev-packages]. Dev cannot say it: Pipfile.lock puts a dev package that
	// a runtime package needs in "default" only, and Dev stays false there
	// because the package is needed at runtime. The pipenv command needs the
	// section, so that it does not add the name to [packages].
	DevSection bool `json:"dev_section,omitempty"`
	// LockKeys holds the "packages" keys of the copies of this package in an
	// npm lock file (node_modules/x, or a nested key such as
	// node_modules/a/node_modules/x), relative to the folder of the lock file.
	// It is empty when the keys are not known: a lockfileVersion 1 file has
	// no keys, and its nested copies sit under their parents, so no folder
	// can be guessed from the name. It comes from the bytes of the lock file
	// only, so the scan cache keeps it true.
	LockKeys []string `json:"lock_keys,omitempty"`
	// Requirers are the packages of an npm lock file that ask for this
	// package, one for each copy that resolves to it the way Node finds it.
	// They tell finding.FixOfDep whether a range stops the refresh command
	// (ruling R179). It is empty when they are not known, as for LockKeys,
	// and it comes from the bytes of the lock file only. A pnpm lock file
	// gives the parents but no range: Range is "" there, which means not
	// known, and the engine fills it from the parent's package.json when
	// that file is on disk (outside the scan cache, as Installed is).
	Requirers []Requirer `json:"requirers,omitempty"`
	// NameDirect is set on a pnpm package whose name an importer of the lock
	// file lists (at any version), or that the root package.json lists when
	// the lock file has no importers. A pnpm refresh command keeps these
	// names apart from the others, because pnpm 10 and 11.0 to 11.7 update
	// only the direct names when one command holds both (agent dry run 3,
	// P3). It comes from the bytes of the lock file and its manifest only.
	NameDirect bool `json:"name_direct,omitempty"`
	// PeerOf is set on a pnpm package that the lock file shows only as an
	// auto-installed peer: the "name@version" of the packages that it is a
	// peer of, sorted (agent dry run 2, P13, ruling R656). An override may
	// not move such a package, and the plan says so. It comes from the bytes
	// of the lock file only, and it is empty when any doubt remains.
	PeerOf []string `json:"peer_of,omitempty"`
	// PeerDirect names the packages of PeerOf, by name, that an importer of
	// the lock file lists. Only for those can the plan say which project
	// lists the parent.
	PeerDirect []string `json:"peer_direct,omitempty"`
	// Overrides are the entries of the "overrides" map of a pnpm lock file
	// whose key names this package, as a plain name or as a name with a
	// range, the entries with a range first. pnpm records there the
	// overrides of pnpm-workspace.yaml and of package.json, and an override
	// changes what every command resolves, so a fix that one keeps out needs
	// the override changed first (harness dry run 2, P2). Which entry
	// applies, and whether it keeps out a fix, is for finding.FixOfDep: it
	// depends on the installed version, the fix and whether the package is
	// direct. A key with a parent selector, and a key or value that is not
	// printable or is over 256 bytes, are left out. It comes from the bytes
	// of the lock file only and is never part of a finding key.
	Overrides []Override `json:"overrides,omitempty"`
	// Installed says whether npm has put a copy of this package on disk next
	// to the lock file. It is nil when it is not known, and for every package
	// that no finding needs it for. It is not a fact of the lock file: the
	// engine sets it again on every scan, outside the scanners' cache,
	// because the node_modules folder can come and go while the lock file
	// stays the same.
	Installed *bool `json:"installed,omitempty"`
}

// Requirer is one package of an npm lock file that asks for another package
// in its "dependencies" or "optionalDependencies". Range is the string as the
// lock file has it, and Flare never changes it. Root is set for the project
// itself (the "" entry), which has no name or version that a person updates.
type Requirer struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	Range   string `json:"range"`
	Root    bool   `json:"root,omitempty"`
}

// The values of DepInfo.Yarn.
const (
	YarnClassic = "classic"
	YarnBerry   = "berry"
)

// AppInfo describes a Mac app. Channel is the update channel the app reports
// (Firefox "release" or "esr", Chrome "stable" or "extended"), or "" when it
// is unknown. RunningVersion is set when a running copy is older than the
// version on disk, because the running copy is the one exposed until a
// relaunch.
type AppInfo struct {
	BundleID string `json:"bundle_id"`
	Channel  string `json:"channel"`
	// Executable is the main executable in Contents/MacOS (CFBundleExecutable).
	// Only a process of it says which copy of the app runs: a helper of the
	// old copy can outlive a relaunch.
	Executable     string `json:"executable"`
	UpdatePending  bool   `json:"update_pending"`
	RunningVersion string `json:"running_version"`
	// Engine and EngineVersion are the browser engine that the app ships
	// ("chromium" or "gecko", feed.EngineChromium and feed.EngineGecko) and
	// its version, read from the bundle. They are set for any app that has
	// one; Resolve uses them only for a mapped product with an engine.
	Engine        string `json:"engine,omitempty"`
	EngineVersion string `json:"engine_version,omitempty"`
	// HostProduct is set only on the component that Resolve makes from the
	// engine of an app (a Chrome or Firefox component at the path of Arc or
	// Zen). It is the product ID of that app, so the findings of the engine
	// join the app's update and name it in the action.
	HostProduct string `json:"host_product,omitempty"`
	// HostVersion is the version of that app, set with HostProduct. The
	// version of the engine component is the engine's, so a thing needs
	// this to say which version of the app is installed. No match reads
	// it, so componentID leaves it out.
	HostVersion string `json:"host_version,omitempty"`
	// AppStore is true when this copy of the app came from the Mac App
	// Store: its bundle holds the receipt file Contents/_MASReceipt/receipt.
	// The same app can also be a direct download (Slack, Telegram, Word),
	// so the copy decides and not the mapping entry, and the App Store
	// then updates it (R737). No match reads it, so componentID leaves it
	// out, and it is never part of a finding key.
	AppStore bool `json:"app_store,omitempty"`
}

// RuntimeInfo says which manager installed a language runtime: nvm, pyenv,
// asdf, homebrew, official, apple, or gotoolchain for a Go toolchain that a
// go.mod line or GOTOOLCHAIN downloaded into the module cache. A Homebrew or
// Apple build can carry fixes that the upstream version number does not
// show.
type RuntimeInfo struct {
	Manager string `json:"manager"`
}

// ManagerGoToolchain is the manager of a Go toolchain in the module cache
// (<home>/go/pkg/mod/golang.org/toolchain@...), which a go.mod or
// GOTOOLCHAIN made Go download (rulings R438 and R664). The runtime scan
// sets it, and the finding and the things packages read it, so the three
// share this one value.
const ManagerGoToolchain = "gotoolchain"

// BaseImageInfo is the end-of-life identity of a Dockerfile base image: the
// endoflife.date product and cycle its tag names, and the flavour of the tag
// ("-alpine", "-slim") that a rebuild on a supported cycle keeps.
type BaseImageInfo struct {
	Product string `json:"product"`
	Cycle   string `json:"cycle"`
	Variant string `json:"variant"`
	// CycleIn says where the reference names the cycle, so that a rebuild
	// changes that part: "" when the tag starts with the version (node:16),
	// CycleInName when the image name ends with it
	// (gcr.io/distroless/static-debian12), and CycleInCodename when the last
	// part of the tag is the release name of the distro (postgres:16-bookworm).
	// Variant is "" for the last two, because the tag stays as it is apart
	// from that part (ruling R437).
	CycleIn string `json:"cycle_in,omitempty"`
	// Stage says whether the FROM line is shipped or only a build stage of
	// its Dockerfile (StageShipped, StageBuild; R559). "" is a component of
	// an older build, which counts as shipped. Ref is the reference as the
	// line writes it, digest included (R554); it is no part of the key.
	Stage string `json:"stage,omitempty"`
	Ref   string `json:"ref,omitempty"`
	// StageName names the stage of the first FROM line of the component:
	// its name (AS <name>), else its index in the file. It is part of the
	// ID of the entry of the line, so that a new tag or digest on the line
	// keeps the entry (controller ruling on Task 7, which narrows R553).
	StageName string `json:"stage_name,omitempty"`
}

// The values of BaseImageInfo.Stage.
const (
	StageShipped = "shipped"
	StageBuild   = "build"
)

// The values of BaseImageInfo.CycleIn.
const (
	CycleInName     = "name"
	CycleInCodename = "codename"
)

// DockerUse is how one local image is used on this Mac (spec 3 and 6;
// rulings R556, R561 and R575). Use is UseUsed when a container of the image
// exists in any state, a Compose image: line names it, a shipped FROM line
// names it, or one of its tags may be the image of a Compose service that
// builds with no image: line; UseBuildStage when only build-stage FROM lines name it; UseUnused
// when nothing does. The last two are set only when Flare read every file
// that could name the image, so a use that is not proven counts as used;
// "" (a component of an older build) counts as used too. Tags holds every tag
// of the image, sorted. Built says that the image was built on this Mac:
// it has no registry digest, or Docker records a local build and no pull. Repo and Build link a built image to the repo
// that builds it, only on evidence (R561). Pull is the reference that
// docker pull may fetch (R575), "" when none is proven. Froms and Compose
// hold only the files of the chosen folders: a skipped worktree (R659) can
// make the image used or a build stage image with nothing in Froms. No field
// holds the text of an image label.
type DockerUse struct {
	Use        string         `json:"use,omitempty"`
	Tags       []string       `json:"tags,omitempty"`
	Built      bool           `json:"built,omitempty"`
	Containers []ContainerRef `json:"containers,omitempty"`
	Froms      []FromRef      `json:"froms,omitempty"`
	Compose    []ComposeRef   `json:"compose,omitempty"`
	Repo       string         `json:"repo,omitempty"`
	Build      *ComposeRef    `json:"build,omitempty"`
	Pull       string         `json:"pull,omitempty"`
	// TaggedAt and Release are of Pull only: when Docker last set that tag,
	// and the release that the tag names. Both are empty for a built image
	// and for an image with no pull tag. No field holds label text.
	TaggedAt time.Time      `json:"tagged_at,omitzero"`
	Release  *BaseImageInfo `json:"release,omitempty"`
}

// The values of DockerUse.Use.
const (
	UseUsed       = "used"
	UseBuildStage = "build_stage"
	UseUnused     = "unused"
)

// ContainerRef is one container of an image. State is as Docker says it
// (running, exited, created, paused). Folder, Project and ConfigFiles come
// from the Compose labels of the container: the working folder, the project
// name and every config file of the project in the order of the label. A
// Compose command must name each of them with -f, in that order, or it
// loads another config (an override file holds ports, environment and
// build fields). They are empty for a container that Compose did not start.
// Exposed says that the container runs and publishes a port on an address
// other than loopback.
type ContainerRef struct {
	Name        string   `json:"name"`
	State       string   `json:"state"`
	Folder      string   `json:"folder,omitempty"`
	Project     string   `json:"project,omitempty"`
	ConfigFiles []string `json:"config_files,omitempty"`
	Exposed     bool     `json:"exposed,omitempty"`
}

// FromRef is one FROM line that names an image: the Dockerfile, its repo
// (the group, else the repo), the reference as the line writes it and
// whether its stage is shipped (R559). Build is the Compose service whose
// build uses this Dockerfile, nil when none does: the rebuild of the line
// runs through it, so that Compose applies its own context and target
// (R562).
type FromRef struct {
	Dockerfile string      `json:"dockerfile"`
	Repo       string      `json:"repo,omitempty"`
	Ref        string      `json:"ref"`
	Shipped    bool        `json:"shipped,omitempty"`
	Build      *ComposeRef `json:"build,omitempty"`
	// Stage names the stage of the first line of the reference in the
	// Dockerfile, as BaseImageInfo.StageName does.
	Stage string `json:"stage,omitempty"`
}

// ComposeRef is one service of a Compose file: every Compose file of its
// folder that gives a field of the service, in merge order (the first is the
// main file), the service, the image: value as written and, when the
// service has a build:, its context, Dockerfile and target (absolute paths,
// as written when they hold a variable). A Compose command must name each
// file with -f, in that order: with -f, Compose reads no override file by
// itself, and the override can hold the build or its target.
//
// Base names the first file of Files that is a base file of extends for
// this service: another Compose file extends the service through extends:
// file:, so the file may not be a complete project (a volume or network
// that only the project file declares), and Docker can refuse it. No
// command loads it for this service (ruling R707; the mark is per service,
// so a service that no file extends keeps its own command): Users are the
// project services that extend the service, one for each project file, and
// each gets the command in place of the service.
// ExtendedBy names every Compose file that extends a service of the base
// file, for the words of a step. BaseUnsure says that Flare could not read
// an extends: file: of the same repo, which could reach the file, so it may
// be a base file and gets no command; ExtendedBy then names the files with
// that extends.
type ComposeRef struct {
	Files      []string      `json:"files"`
	Service    string        `json:"service"`
	Image      string        `json:"image,omitempty"`
	Context    string        `json:"context,omitempty"`
	Dockerfile string        `json:"dockerfile,omitempty"`
	Target     string        `json:"target,omitempty"`
	Base       string        `json:"base,omitempty"`
	BaseUnsure bool          `json:"base_unsure,omitempty"`
	ExtendedBy []string      `json:"extended_by,omitempty"`
	Users      []ComposeUser `json:"users,omitempty"`
	// Undeclared names the named volumes, networks, secrets and configs
	// that a service of Files uses or inherits through extends and that no
	// file of Files declares at its top level, as "volume:<name>",
	// "network:<name>", "secret:<name>" or "config:<name>", and "unread"
	// for an entry that Flare cannot read. Docker refuses such files as a project ("refers to
	// undefined volume"), so no command loads them (controller ruling on
	// R707).
	Undeclared []string `json:"undeclared,omitempty"`
	// Project is the Compose project of the container that proved the build
	// of a built image by its labels (docker.linkByLabel), "" for every
	// other ref. The command names it with -p, because the image of a
	// service with no image: line is called <project>-<service>.
	Project string `json:"project,omitempty"`
}

// ComposeUndeclaredUnread is the entry of ComposeRef.Undeclared for a
// volumes: or networks: entry that Flare cannot read.
const ComposeUndeclaredUnread = "unread"

// ComposeUser is a service of a project file that extends a service of a
// base file (ruling R707): File is the absolute path of the project file,
// and Undeclared is as in ComposeRef, for that file alone.
type ComposeUser struct {
	File       string   `json:"file"`
	Service    string   `json:"service"`
	Undeclared []string `json:"undeclared,omitempty"`
}

// Exposure says whether a component is reachable from outside, and why.
type Exposure struct {
	Exposed bool   `json:"exposed"`
	Reason  string `json:"reason"`
	Port    int    `json:"port"`
}

// NotChecked is an input that Flare could not check, with the reason. It is
// shown to the person, because no findings must never read as "safe" for an
// input that was never checked (engine design, section 8, rule 5).
//
// Stage is set only for one FROM line of a Dockerfile that Flare cannot
// check (no_tag, eol_product_unknown): the stage of the line, its name else
// its index, as BaseImageInfo.StageName has it. Such a line keeps from done
// only the entries of its own stage (controller ruling on Task 8 of the
// Docker group), so one line that cannot be checked does not keep a fixed
// line of the same file from being done.
type NotChecked struct {
	Kind     Kind   `json:"kind"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Location string `json:"location"`
	Reason   string `json:"reason"`
	Stage    string `json:"stage,omitempty"`
}

// Reasons for a NotChecked entry.
const (
	ReasonNotInMapping       = "not_in_mapping"
	ReasonEcosystemNotInFeed = "ecosystem_not_in_feed"
	ReasonDistroNotInFeed    = "distro_not_in_feed"
	ReasonNoTag              = "no_tag"
	ReasonUnparsed           = "unparsed"
	// ReasonEngineVersionUnknown marks an app whose product ships a browser
	// engine but whose engine version could not be read.
	ReasonEngineVersionUnknown = "engine_version_unknown"
	ReasonNotFromRegistry      = "not_from_registry"
	ReasonEOLProductUnknown    = "eol_product_unknown"
	// ReasonFormatNotSupported says that the file is a lock file of an
	// ecosystem in the feed, in a format that Flare does not read (bun).
	ReasonFormatNotSupported = "format_not_supported"
	// ReasonDockerNotRunning says that no Docker socket answered on a Mac
	// where Docker is installed, so the images were not read. A Mac with no
	// Docker gets no entry (docker.ErrNotInstalled). Flare never starts
	// Docker to read the images.
	ReasonDockerNotRunning = "docker_not_running"
	// ReasonImageTooLarge says that an image is above the size that the scan
	// exports to temporary disk.
	ReasonImageTooLarge = "image_too_large"
	// ReasonLinkNotFollowed marks an app or folder that is a symbolic link:
	// Flare never follows a link out of the folder it scans.
	ReasonLinkNotFollowed = "link_not_followed"
	// ReasonGoCallCheckFailed marks a go.mod whose Go call check could not
	// finish: its findings keep their normal tier, and this entry says why
	// none was lowered (engine design 5.3).
	ReasonGoCallCheckFailed = "go_call_check_failed"
	// ReasonGoCallMemoryLimit marks a go.mod whose Go call check passed its
	// memory limit (ruling R57). No call data was made, and the check is not
	// run again until go.mod, go.sum, the records or the go command change.
	ReasonGoCallMemoryLimit = "go_call_memory_limit"
	// ReasonGoModulesNotDownloaded marks a go.mod whose Go call check failed
	// because a dependency is not in the module cache (ruling R58). The
	// person can run `go mod download` in that folder.
	ReasonGoModulesNotDownloaded = "go_modules_not_downloaded"
	// ReasonNoCodeFolders says that the code area ran with no folder chosen,
	// so no lock file was read. It is a normal state for a person who has
	// not chosen folders yet, not an error, but the code was not checked.
	ReasonNoCodeFolders = "no_code_folders"
	// ReasonFolderNotFound marks a chosen code folder that does not exist
	// now: a volume that is not mounted, or a project folder that was moved
	// or deleted (ruling R290). The other folders are still read, and the
	// stored findings under this one stay until the person removes it.
	ReasonFolderNotFound = "folder_not_found"
	// ReasonFolderNotReadable marks a chosen code folder that Flare has no
	// permission to read (ruling R290): its mode, or macOS privacy for a
	// folder such as Documents or a removable volume. It is kept like a
	// folder that is gone.
	ReasonFolderNotReadable = "folder_not_readable"
	// ReasonCloudFolderNotWalked marks a cloud folder in the home (iCloud
	// Drive, or a folder of ~/Library/CloudStorage such as Dropbox) that the
	// walk of a chosen folder above it did not enter (ruling R293). Reading
	// there can download files and make macOS ask for access, so Flare reads
	// it only when the person chooses it. Its stored findings stay.
	ReasonCloudFolderNotWalked = "cloud_folder_not_walked"
	// ReasonScanBudget marks an image that the scan had no time left to read
	// (ruling R47). A later scan reads it; its stored findings stay.
	ReasonScanBudget = "scan_budget"
	// ReasonKernelHeaders marks the kernel header packages of an image
	// (linux-libc-dev and the like). They are built from the source package
	// linux, so the kernel's CVEs would match them, but a container runs on
	// the host's kernel and headers hold no running code (ruling R517).
	ReasonKernelHeaders = "kernel_headers"
	// ReasonSourceLeftOut marks the packages of an image whose source the
	// feed leaves out (feed.LeftOutSource): the kernel, its tools such as
	// perf and bpftool, firmware and microcode. No record of the feed can
	// match them, so they are listed instead of read as safe (ruling R523,
	// which changes R517: a kernel image is no longer matched).
	ReasonSourceLeftOut = "source_left_out"
	// ReasonImageNotPulled marks a FROM line whose image is not on this
	// Mac, so Flare has no package data for it (ruling R565). It is given
	// only in a scan where Docker answered, and never for a reference with a
	// variable.
	ReasonImageNotPulled = "image_not_pulled"
	// ReasonLinkedWorktree marks a linked Git worktree below a chosen code
	// folder that the walk did not enter, because the setting "scan
	// worktrees" is off (the default, ruling R659). A flaw on a branch
	// reaches the main tree only through a merge, and Flare sees it then.
	ReasonLinkedWorktree = "linked_worktree"
	// ReasonExcludedFolder marks a folder below a chosen code folder that
	// the person excluded in Settings, so the walk did not enter it (ruling
	// R843). Like a skipped worktree, its stored findings leave the scan.
	ReasonExcludedFolder = "excluded_folder"
	// ReasonBrowserDataNotReadable marks the data folder of a browser, or
	// the extensions folder of one of its profiles, that Flare has no
	// permission to list (ruling R709). Since macOS 27.2 the Chrome folder
	// gives "operation not permitted" to a process without Full Disk Access.
	// It is the browser form of folder_not_readable: the extensions in it
	// were not checked, and their stored findings stay until Flare can read
	// the folder.
	ReasonBrowserDataNotReadable = "browser_data_not_readable"
)

// Reasons lists every reason code above. The MCP tool flare_not_checked
// refuses a reason that is not in it, so a new code must be added here;
// TestReasonsHoldEveryReasonConstant fails when one is missing.
var Reasons = []string{
	ReasonNotInMapping, ReasonEcosystemNotInFeed, ReasonDistroNotInFeed, ReasonNoTag, ReasonUnparsed,
	ReasonEngineVersionUnknown, ReasonNotFromRegistry, ReasonEOLProductUnknown, ReasonFormatNotSupported,
	ReasonDockerNotRunning, ReasonImageTooLarge, ReasonLinkNotFollowed, ReasonGoCallCheckFailed,
	ReasonGoCallMemoryLimit, ReasonGoModulesNotDownloaded, ReasonNoCodeFolders, ReasonFolderNotFound,
	ReasonFolderNotReadable, ReasonCloudFolderNotWalked, ReasonScanBudget,
	ReasonKernelHeaders, ReasonSourceLeftOut, ReasonImageNotPulled, ReasonLinkedWorktree,
	ReasonBrowserDataNotReadable, ReasonExcludedFolder,
}
