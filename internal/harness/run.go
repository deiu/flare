package harness

// This file runs layer 2 (public projects and images that are vulnerable on
// purpose) and layer 3 (the owner's Mac and repos): it runs the engine and
// the reference tools, compares them and writes the report (engine design
// 4.1 to 4.6).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/finding"
)

// ErrBadOptions means RunLayer or a review was given options it cannot work
// with. A missing folder is refused rather than defaulted, so a test can
// never fall back to the owner's real engine data.
var ErrBadOptions = errors.New("harness: bad options")

// Targets is harness/layer2/targets.yaml: the public projects and images of
// layer 2, each pinned so that every Mac checks the same input.
type Targets struct {
	Repos  []RepoTarget  `yaml:"repos"`
	Images []ImageTarget `yaml:"images"`
}

// RepoTarget is one public repo at a fixed commit.
type RepoTarget struct {
	Name      string `yaml:"name"`
	URL       string `yaml:"url"`
	Commit    string `yaml:"commit"`
	Ecosystem string `yaml:"ecosystem"`
}

// ImageTarget is one public image at a fixed digest.
type ImageTarget struct {
	Ref    string `yaml:"ref"`
	Digest string `yaml:"digest"`
}

// PullRef is the reference that pulls exactly the pinned image.
func (i ImageTarget) PullRef() string { return i.Ref + "@" + i.Digest }

var (
	// A target name becomes a folder name in the cache, so it may not hold a
	// path separator or be "." or "..".
	targetName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	imageDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// LoadTargets reads and checks the layer 2 target list. A branch name or a
// tag in place of a full commit or digest is refused, because the input
// would change under the review file.
func LoadTargets(path string) (Targets, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return Targets{}, err
	}
	var t Targets
	dec := yaml.NewDecoder(bytes.NewReader(body))
	dec.KnownFields(true)
	if err := dec.Decode(&t); err != nil {
		return Targets{}, fmt.Errorf("harness: %s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, r := range t.Repos {
		switch {
		case !targetName.MatchString(r.Name) || seen[r.Name]:
			return Targets{}, fmt.Errorf("harness: %s: bad or repeated repo name %q", path, r.Name)
		case !strings.HasPrefix(r.URL, "https://"):
			return Targets{}, fmt.Errorf("harness: %s: repo %s: the URL must be https", path, r.Name)
		case !commitSHA.MatchString(r.Commit):
			return Targets{}, fmt.Errorf("harness: %s: repo %s: the commit must be a full SHA", path, r.Name)
		case r.Ecosystem == "":
			return Targets{}, fmt.Errorf("harness: %s: repo %s: no ecosystem", path, r.Name)
		}
		seen[r.Name] = true
	}
	for _, i := range t.Images {
		if i.Ref == "" || strings.Contains(i.Ref, "@") || !imageDigest.MatchString(i.Digest) {
			return Targets{}, fmt.Errorf("harness: %s: image %q needs a ref without a digest and a sha256 digest", path, i.Ref)
		}
	}
	return t, nil
}

// Fetcher gets the inputs that the engine and the tools scan: it clones the
// layer 2 repos, pulls the layer 2 images and lists the local images for
// layer 3. Tests give a fake, so no test clones, pulls or asks Docker.
type Fetcher interface {
	Clone(ctx context.Context, url, commit, dir string) error
	Pull(ctx context.Context, ref string) error
	LocalImages(ctx context.Context) ([]string, error)
	// ImagePresent reports whether an image is on the Mac already, so the
	// run removes only the images that it pulled itself.
	ImagePresent(ctx context.Context, ref string) (bool, error)
	RemoveImage(ctx context.Context, ref string) error
}

// EngineFunc runs one engine scan. It is engine.Run outside tests.
type EngineFunc func(ctx context.Context, o engine.Options) (finding.Output, engine.Stats, error)

// RunOptions are the folders, tools and helpers of a run. DefaultRunOptions
// fills them for the owner's Mac; tests set each one.
type RunOptions struct {
	// Folders are the code folders of layer 3.
	Folders []string
	// Engine holds the feed, the public key, the home and the root of the
	// engine scan. RunLayer sets the data folder, folders and areas.
	Engine engine.Options
	// DataDir is the engine data folder of the layer. Layer 3 uses the real
	// one, so the owner's marks and the layer 3 reviews are one store.
	DataDir string
	// CacheDir holds the layer 2 clones.
	CacheDir string
	// RunsDir holds one folder per run with the report files.
	RunsDir string
	// TargetsPath and ReviewsPath are the layer 2 files in Git.
	TargetsPath, ReviewsPath string
	Tools                    []Tool
	Fetch                    Fetcher
	RunEngine                EngineFunc
	Now                      func() time.Time
}

func (o RunOptions) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// DefaultRunOptions returns the options of a run on the owner's Mac. The
// layer 2 files are relative, so the harness runs from the repo root. Layer 3
// keeps every file outside the repo: its reports name private repos and apps
// (inventory-stays-on-the-mac).
func DefaultRunOptions(layer int) RunOptions {
	home, _ := os.UserHomeDir()
	eng := engine.DefaultOptions()
	state := filepath.Join(home, "Library", "Application Support", "flare-harness", fmt.Sprintf("layer%d", layer))
	o := RunOptions{
		Engine:    eng,
		DataDir:   eng.DataDir,
		RunsDir:   filepath.Join(state, "runs"),
		Tools:     Tools(),
		Fetch:     ExecFetcher{},
		RunEngine: engine.Run,
		Now:       time.Now,
	}
	if layer == 2 {
		o.DataDir = filepath.Join(state, "engine")
		o.CacheDir = filepath.Join(home, "Library", "Caches", "flare-harness", "layer2")
		o.TargetsPath = filepath.Join("harness", "layer2", "targets.yaml")
		o.ReviewsPath = filepath.Join("harness", "layer2", "reviews.json")
	}
	return o
}

func (o RunOptions) check(layer int) error {
	switch {
	case layer != 2 && layer != 3:
		return fmt.Errorf("%w: unknown layer %d", ErrBadOptions, layer)
	case o.DataDir == "" || o.RunsDir == "":
		return fmt.Errorf("%w: the engine data folder and the runs folder must be set", ErrBadOptions)
	case o.RunEngine == nil || o.Fetch == nil:
		return fmt.Errorf("%w: the engine and the fetcher must be set", ErrBadOptions)
	case layer == 2 && (o.CacheDir == "" || o.TargetsPath == "" || o.ReviewsPath == ""):
		return fmt.Errorf("%w: layer 2 needs the cache folder, the targets and the review file", ErrBadOptions)
	}
	return nil
}

// plan is what one layer scans: the engine options, the tool targets and
// which engine findings belong to the run.
type plan struct {
	eng     engine.Options
	targets []Target
	keep    func(finding.Finding) bool
	skipped []string
	// pulled are the images that the run pulled and that were not on the
	// Mac before it; the run removes them at its end.
	pulled []string
}

// RunLayer runs layer 2 or 3 and writes the report in a new folder under
// RunsDir. The engine runs in process with NoNotifyState, so a harness run
// never uses up a notification. An input that cannot be fetched, a tool that
// is not installed or fails, and an engine area that fails are listed in
// Skipped, and the run goes on with the rest. A failed engine run or a
// cancelled run returns an error and writes no report, because a report
// without Flare's findings would be all differences.
//
// The layer 2 images that the run pulled are removed at its end, also when
// it fails: the owner's next scan with Docker running would read them and
// alarm about test images that are vulnerable on purpose. An image that was
// on the Mac before the run stays. The report lists what was removed; a
// failed run says it in its error.
func RunLayer(ctx context.Context, layer int, o RunOptions) (rep Report, err error) {
	if err := o.check(layer); err != nil {
		return Report{}, err
	}
	now := o.now()
	// The reviews are read before the long part: a broken review file, or
	// an engine.lock that a scan holds, stops the run at once, and not after
	// an hour of tools with no report. A mark added during the run counts in
	// the next one.
	marks, err := LoadReviews(layer, o)
	if err != nil {
		return Report{}, err
	}
	var p plan
	if layer == 2 {
		p, err = planLayer2(ctx, o)
	} else {
		p = planLayer3(ctx, o)
	}
	if err != nil {
		return Report{}, err
	}
	cleaned := false
	defer func() {
		if cleaned || len(p.pulled) == 0 {
			return
		}
		removed, failed := removeImages(ctx, o.Fetch, p.pulled)
		if len(removed) > 0 {
			err = fmt.Errorf("%w (removed the pulled images %s)", err, strings.Join(removed, ", "))
		}
		if len(failed) > 0 {
			err = fmt.Errorf("%w (%s)", err, strings.Join(failed, "; "))
		}
	}()
	var flare []finding.Finding
	// Empty areas mean every area to the engine, so a layer 2 run whose
	// fetches all failed must not run the engine at all.
	if len(p.eng.Areas) > 0 {
		out, _, err := o.RunEngine(ctx, p.eng)
		if err != nil {
			return Report{}, fmt.Errorf("harness: engine: %w", err)
		}
		for _, e := range out.Errors {
			p.skipped = append(p.skipped, "engine: "+e)
		}
		for _, f := range slices.Concat(out.Findings, out.Marked) {
			if p.keep(f) {
				flare = append(flare, f)
			}
		}
	}

	tools, skipped := runTools(ctx, o.Tools, p.targets)
	p.skipped = append(p.skipped, skipped...)
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	// The tools have scanned the images, so the pulled ones can go now.
	removed, failed := removeImages(ctx, o.Fetch, p.pulled)
	cleaned = true
	p.skipped = append(p.skipped, failed...)
	r := BuildReport(layer, now, flare, Compare(flare, tools, nil), marks, p.skipped)
	r.Removed = append(r.Removed, removed...)
	if _, err := r.write(o.RunsDir); err != nil {
		return Report{}, err
	}
	// The report is safe on disk. A folder that cannot be removed is left
	// for the next run, which counts it again, so the error is dropped.
	_ = pruneRuns(o.RunsDir, keepRuns)
	return r, nil
}

// keepRuns is how many run folders of a layer stay. A layer 3 run is up to
// 5 MB, and nothing else removes them.
const keepRuns = 10

// runFolder is the name that Report.write gives a run folder: its UTC time,
// so the names sort by time.
var runFolder = regexp.MustCompile(`^\d{8}T\d{6}Z$`)

// pruneRuns deletes the run folders in runsDir that are older than the keep
// newest. It touches only real folders whose name has the run folder form: a
// file, a link (never followed, never removed) and any other name stay.
func pruneRuns(runsDir string, keep int) error {
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		// Type() comes from lstat, so a link to a folder is not IsDir.
		if e.Type().IsDir() && runFolder.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	if len(names) <= keep {
		return nil
	}
	sort.Strings(names)
	var errs []error
	for _, n := range names[:len(names)-keep] {
		errs = append(errs, os.RemoveAll(filepath.Join(runsDir, n)))
	}
	return errors.Join(errs...)
}

// planLayer2 fetches the targets and scans only them: the code area on the
// clones and the docker area for the pulled images. The engine also sees the
// other local images, so only findings in a clone or a target image count.
func planLayer2(ctx context.Context, o RunOptions) (plan, error) {
	targets, err := LoadTargets(o.TargetsPath)
	if err != nil {
		return plan{}, err
	}
	p := plan{eng: o.Engine}
	p.eng.DataDir = o.DataDir
	p.eng.NoNotifyState = true
	p.eng.Folders = nil
	p.eng.Areas = nil
	for _, r := range targets.Repos {
		dir := filepath.Join(o.CacheDir, r.Name)
		if err := o.Fetch.Clone(ctx, r.URL, r.Commit, dir); err != nil {
			p.skipped = append(p.skipped, fmt.Sprintf("repo %s: %v", r.Name, err))
			continue
		}
		p.eng.Folders = append(p.eng.Folders, dir)
		p.targets = append(p.targets, Target{Kind: TargetRepo, Path: dir})
	}
	digests := map[string]bool{}
	for _, i := range targets.Images {
		// An image whose presence cannot be checked counts as present, so
		// the run never removes an image of the owner's.
		present, perr := o.Fetch.ImagePresent(ctx, i.PullRef())
		if err := o.Fetch.Pull(ctx, i.PullRef()); err != nil {
			p.skipped = append(p.skipped, fmt.Sprintf("image %s: %v", i.PullRef(), err))
			continue
		}
		if perr == nil && !present {
			p.pulled = append(p.pulled, i.PullRef())
		}
		digests[i.Digest] = true
		p.targets = append(p.targets, Target{Kind: TargetImage, ImageRef: i.PullRef()})
	}
	if len(p.eng.Folders) > 0 {
		p.eng.Areas = append(p.eng.Areas, engine.AreaCode)
	}
	if len(digests) > 0 {
		p.eng.Areas = append(p.eng.Areas, engine.AreaDocker)
	}
	p.keep = func(f finding.Finding) bool {
		loc := f.Component.Location
		if loc.ImageDigest != "" || loc.ImageRef != "" {
			_, digest, _ := strings.Cut(loc.ImageRef, "@")
			return digests[loc.ImageDigest] || digests[digest]
		}
		return within(loc.Path, o.CacheDir) || within(loc.Repo, o.CacheDir)
	}
	return p, nil
}

// planLayer3 scans the real Mac: every area, the given code folders and the
// local images. Docker is asked only for its image list and never started;
// when it does not answer, the images are skipped.
func planLayer3(ctx context.Context, o RunOptions) plan {
	p := plan{eng: o.Engine, keep: func(finding.Finding) bool { return true }}
	p.eng.DataDir = o.DataDir
	p.eng.NoNotifyState = true
	p.eng.Folders = o.Folders
	p.eng.Areas = []string{engine.AreaMac, engine.AreaDocker}
	// Without folders the code area only reports no_code_folders, which is
	// no difference a tool can show, so it is selected only with some.
	if len(o.Folders) > 0 {
		p.eng.Areas = []string{engine.AreaMac, engine.AreaCode, engine.AreaDocker}
	}
	p.targets = []Target{{Kind: TargetMac}}
	for _, f := range o.Folders {
		p.targets = append(p.targets, Target{Kind: TargetRepo, Path: f})
	}
	images, err := o.Fetch.LocalImages(ctx)
	if err != nil {
		p.skipped = append(p.skipped, fmt.Sprintf("local images: %v", err))
	}
	for _, ref := range images {
		p.targets = append(p.targets, Target{Kind: TargetImage, ImageRef: ref})
	}
	return p
}

// removeImages removes the images that the run pulled. It runs after a
// cancel too, so it uses a context of its own: a test image must not stay
// because the run was stopped. A failed removal is a skipped line, so the
// person can remove the image by hand.
func removeImages(ctx context.Context, f Fetcher, refs []string) (removed, failed []string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
	defer cancel()
	for _, ref := range refs {
		if err := f.RemoveImage(ctx, ref); err != nil {
			failed = append(failed, fmt.Sprintf("image %s: not removed: %v", ref, err))
			continue
		}
		removed = append(removed, ref)
	}
	return removed, failed
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// runTools runs every installed tool on every target. A tool that is not
// installed, or that fails on a target, is listed as skipped (engine design
// 4.2). npm audit findings with an unresolved version warning are kept: the
// others in the same report are valid.
func runTools(ctx context.Context, tools []Tool, targets []Target) ([]ToolFinding, []string) {
	var all []ToolFinding
	var skipped []string
	for _, tool := range tools {
		if !tool.Available() {
			skipped = append(skipped, tool.Name()+": not installed")
			continue
		}
		for _, t := range targets {
			if ctx.Err() != nil {
				return all, skipped
			}
			fs, err := tool.Run(ctx, t)
			if err != nil {
				skipped = append(skipped, fmt.Sprintf("%s on %s: %v", tool.Name(), describeTarget(t), err))
				if !errors.Is(err, ErrUnresolvedVersion) {
					continue
				}
			}
			all = append(all, fs...)
		}
	}
	return all, skipped
}

func describeTarget(t Target) string {
	switch t.Kind {
	case TargetRepo:
		return t.Path
	case TargetImage:
		return t.ImageRef
	}
	return "this Mac"
}

// fetchTimeout bounds one git or docker command, so a hung network or a
// Docker that does not answer cannot hold the run for ever.
const fetchTimeout = 10 * time.Minute

// dockerListTimeout bounds the image list: a Docker that is not running
// answers at once, and one that hangs is treated as not running.
const dockerListTimeout = 10 * time.Second

// ExecFetcher fetches with the git and docker commands. Only the CLI uses it.
type ExecFetcher struct{}

// Clone makes dir a checkout of commit. A blobless clone downloads the file
// contents of the pinned commit only. The working tree is reset and cleaned,
// so a tool run of an earlier harness run leaves nothing behind.
func (ExecFetcher) Clone(ctx context.Context, url, commit, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	if _, err := os.Stat(filepath.Join(dir, ".git")); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return err
		}
		if err := git(ctx, "", "clone", "--filter=blob:none", "--no-checkout", url, dir); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if git(ctx, dir, "cat-file", "-e", commit+"^{commit}") != nil {
		if err := git(ctx, dir, "fetch", "--filter=blob:none", "origin", commit); err != nil {
			return err
		}
	}
	if err := git(ctx, dir, "checkout", "--force", "--detach", commit); err != nil {
		return err
	}
	return git(ctx, dir, "clean", "-ffdx")
}

// Pull pulls one image by digest. It fails when Docker is not running; the
// harness never starts it.
func (ExecFetcher) Pull(ctx context.Context, ref string) error {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	_, err := command(ctx, "", nil, "docker", "pull", "--quiet", ref)
	return err
}

// ImagePresent asks Docker whether it has the image. Only "no such image"
// means absent; any other failure is an error, which the run takes as
// present.
func (ExecFetcher) ImagePresent(ctx context.Context, ref string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, dockerListTimeout)
	defer cancel()
	_, err := command(ctx, "", nil, "docker", "image", "inspect", "--format", "{{.Id}}", ref)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "no such image") {
		return false, nil
	}
	return err == nil, err
}

// RemoveImage removes one image by the reference it was pulled with, the
// digest included, so no other tag of the owner's is touched.
func (ExecFetcher) RemoveImage(ctx context.Context, ref string) error {
	_, err := command(ctx, "", nil, "docker", "image", "rm", ref)
	return err
}

// LocalImages lists the tagged local images. Untagged images have no name
// that a tool can scan.
func (ExecFetcher) LocalImages(ctx context.Context) ([]string, error) {
	if !available("docker") {
		return nil, errors.New("docker is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, dockerListTimeout)
	defer cancel()
	out, err := command(ctx, "", nil, "docker", "image", "ls", "--format", "{{.Repository}}:{{.Tag}}")
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.Contains(line, "<none>") && !slices.Contains(refs, line) {
			refs = append(refs, line)
		}
	}
	return refs, nil
}

// git runs one git command. A prompt for a password would hang the run, so
// git is told to fail instead.
func git(ctx context.Context, dir string, args ...string) error {
	_, err := command(ctx, dir, []string{"GIT_TERMINAL_PROMPT=0"}, "git", args...)
	return err
}

func command(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}
