package docker

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

// worktreeOfMain makes a main repo with a linked worktree "wt" inside it,
// writes the given files (paths relative to the top folder), and returns the
// main folder and the worktree folder, resolved.
func worktreeOfMain(t *testing.T, files map[string]string) (main, wt string) {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, wt = filepath.Join(top, "main"), filepath.Join(top, "main", "wt")
	for _, dir := range []string{filepath.Join(main, ".git", "worktrees", "wt"), wt} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := "gitdir: " + filepath.Join(main, ".git", "worktrees", "wt") + "\n"
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte(link), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		p := filepath.Join(wt, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return main, wt
}

// TestASkippedWorktreeIsReadForTheUseOfImagesOnly checks ruling R659 for the
// image use proof (R573, R574): a Dockerfile in a linked worktree that the
// setting leaves out may still use an image, so the walk reads it for its
// image references. The chosen folder keeps its proof, and the file gives no
// input, no component, no not checked entry and no error. The worktree itself
// is listed once as not checked.
func TestASkippedWorktreeIsReadForTheUseOfImagesOnly(t *testing.T) {
	main, wt := worktreeOfMain(t, map[string]string{
		"Dockerfile":   "FROM alpine:3.19\n",
		"compose.yaml": "services:\n  web:\n    image: nginx:1.27\n",
	})
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main}).SkipWorktrees())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Inputs) != 0 || len(res.Components) != 0 || len(res.Errors) != 0 {
		t.Errorf("inputs %d, components %d, errors %v, want none of the skipped Dockerfile", len(res.Inputs), len(res.Components), res.Errors)
	}
	if len(res.Skipped) != 0 {
		t.Errorf("Skipped = %q, want none: the worktree was read for its uses", res.Skipped)
	}
	if !slices.Contains(res.Read, main) {
		t.Errorf("Read = %q, want %s read in full", res.Read, main)
	}
	var uses []string
	for _, f := range res.Files {
		// Each file of a skipped worktree is marked, so that UseOf keeps it
		// to the use state.
		if !f.Worktree {
			t.Errorf("file %s is not marked as a worktree read", f.Path)
		}
		for _, r := range f.Refs {
			uses = append(uses, f.Path+" "+r.Ref)
		}
	}
	slices.Sort(uses)
	want := []string{filepath.Join(wt, "Dockerfile") + " alpine:3.19", filepath.Join(wt, "compose.yaml") + " nginx:1.27"}
	slices.Sort(want)
	if !slices.Equal(uses, want) {
		t.Errorf("uses = %q, want %q", uses, want)
	}
	var worktrees []string
	for _, e := range res.NotChecked {
		if e.Reason == inventory.ReasonLinkedWorktree {
			worktrees = append(worktrees, e.Location)
		}
	}
	if !slices.Equal(worktrees, []string{wt}) {
		t.Errorf("linked_worktree entries = %q, want %s once", worktrees, wt)
	}
}

// TestAFolderSkippedInsideASkippedWorktreeStillGivesNoProof checks that the
// read of a skipped worktree keeps the rule of R573: a Dockerfile under a
// folder that the walk skips by name (here vendor) inside the worktree is not
// read, so the chosen folder proves no image unused.
func TestAFolderSkippedInsideASkippedWorktreeStillGivesNoProof(t *testing.T) {
	main, wt := worktreeOfMain(t, map[string]string{"vendor/Dockerfile": "FROM alpine:3.19\n"})
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main}).SkipWorktrees())
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(wt, "vendor", "Dockerfile"); !slices.Contains(res.Skipped, want) {
		t.Errorf("Skipped = %q, want %s", res.Skipped, want)
	}
}

// TestAChosenWorktreeInsideAChosenMainIsReadOnce checks that a worktree that
// the person chose is read through its own root and is not listed as not
// checked, also when a chosen main folder holds it.
func TestAChosenWorktreeInsideAChosenMainIsReadOnce(t *testing.T) {
	main, wt := worktreeOfMain(t, map[string]string{"Dockerfile": "FROM alpine:3.19\n"})
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main, wt}).SkipWorktrees())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Inputs) != 1 {
		t.Errorf("inputs = %d, want the Dockerfile read once", len(res.Inputs))
	}
	for _, e := range res.NotChecked {
		if e.Reason == inventory.ReasonLinkedWorktree {
			t.Errorf("not checked = %+v, want no linked_worktree entry for a chosen folder", e)
		}
	}
	if len(res.Skipped) != 0 {
		t.Errorf("Skipped = %q, want none", res.Skipped)
	}
}

// TestAWorktreeUseCountsOnlyAsUse checks ruling R659 for UseOf: a Dockerfile
// of a skipped worktree keeps its image from being proven unused, but it is
// no FROM line of the image (so the rebuild action and the place stay with
// the real Dockerfiles), and it gives no image_not_pulled entry.
func TestAWorktreeUseCountsOnlyAsUse(t *testing.T) {
	pulled := Image{ID: "sha256:a", Tags: []string{"alpine:3.19"}, Digest: "sha256:a"}
	wt := dockerfileUse("/code/app/wt/Dockerfile", "/code/app", RefUse{Ref: "alpine:3.19", Role: RoleShipped, Image: "alpine"})
	wt.Worktree = true
	real := dockerfileUse("/code/app/Dockerfile", "/code/app", RefUse{Ref: "alpine:3.19", Role: RoleShipped, Image: "alpine"})
	other := dockerfileUse("/code/app/wt/svc/Dockerfile", "/code/app", RefUse{Ref: "notpulled:9", Role: RoleShipped, Image: "notpulled"})
	other.Worktree = true

	uses, nc := UseOf(UseInput{Images: []Image{pulled}, Files: []FileUse{wt, other}, FilesComplete: true})
	if u := uses[pulled.ID]; u.Use != inventory.UseUsed || len(u.Froms) != 0 {
		t.Errorf("image used only by a worktree: use %q, froms %+v, want used with no FROM line", u.Use, u.Froms)
	}
	if len(nc) != 0 {
		t.Errorf("not checked = %+v, want no image_not_pulled for a worktree Dockerfile", nc)
	}
	uses, _ = UseOf(UseInput{Images: []Image{pulled}, Files: []FileUse{wt, real}, FilesComplete: true})
	if u := uses[pulled.ID]; len(u.Froms) != 1 || u.Froms[0].Dockerfile != real.Path {
		t.Errorf("froms = %+v, want only %s", u.Froms, real.Path)
	}

	// A build-stage ref of a worktree makes an unused image a build stage
	// image, with no FROM line; a Compose image of a worktree makes it used,
	// with no Compose entry.
	stage := dockerfileUse("/code/app/wt/Dockerfile", "/code/app", RefUse{Ref: "alpine:3.19", Role: RoleBuildStage, Image: "alpine"})
	stage.Worktree = true
	uses, _ = UseOf(UseInput{Images: []Image{pulled}, Files: []FileUse{stage}, FilesComplete: true})
	if u := uses[pulled.ID]; u.Use != inventory.UseBuildStage || len(u.Froms) != 0 {
		t.Errorf("worktree build stage: use %q, froms %+v, want build_stage with no FROM line", u.Use, u.Froms)
	}
	svc := composeUse("/code/app/wt/compose.yaml", "/code/app", RefUse{Ref: "alpine:3.19", Role: RoleComposeImage, Service: "web", Image: "alpine"})
	svc.Worktree = true
	uses, _ = UseOf(UseInput{Images: []Image{pulled}, Files: []FileUse{svc}, FilesComplete: true})
	if u := uses[pulled.ID]; u.Use != inventory.UseUsed || len(u.Compose) != 0 {
		t.Errorf("worktree Compose image: use %q, compose %+v, want used with no Compose entry", u.Use, u.Compose)
	}
	// A worktree Compose service that builds a real Dockerfile is no build
	// of its FROM line.
	buildsReal := composeUse("/code/app/wt/compose.yaml", "/code/app", RefUse{Role: RoleComposeBuild, Service: "web", Context: "/code/app", Dockerfile: real.Path, ComposeFiles: []string{"/code/app/wt/compose.yaml"}})
	buildsReal.Worktree = true
	uses, _ = UseOf(UseInput{Images: []Image{pulled}, Files: []FileUse{real, buildsReal}, FilesComplete: true})
	if u := uses[pulled.ID]; len(u.Froms) != 1 || u.Froms[0].Build != nil {
		t.Errorf("froms = %+v, want the FROM line with no build from a worktree file", u.Froms)
	}
	// A shipped use of a real file wins over a worktree build stage.
	uses, _ = UseOf(UseInput{Images: []Image{pulled}, Files: []FileUse{stage, real}, FilesComplete: true})
	if u := uses[pulled.ID]; u.Use != inventory.UseUsed {
		t.Errorf("use = %q, want used", u.Use)
	}
}

// TestAWorktreeComposeFileNeverLinksABuiltImage checks that the repo link and
// the build of a built image (R561) come from real Compose files only: a
// worktree copy of the same service does not make the link doubtful, and a
// worktree-only service gives no build in the worktree.
func TestAWorktreeComposeFileNeverLinksABuiltImage(t *testing.T) {
	built := Image{ID: "sha256:app", Tags: []string{"app:dev"}}
	page := func(repo string) string { return "https://github.com/owner/" + filepath.Base(repo) }
	svc := func(dir string) RefUse {
		return RefUse{Ref: "app:dev", Role: RoleComposeImage, Service: "web", Context: dir, Dockerfile: dir + "/Dockerfile", ComposeFiles: []string{dir + "/compose.yaml"}}
	}
	real := composeUse("/code/app/compose.yaml", "/code/app", svc("/code/app"))
	wt := composeUse("/code/app/wt/compose.yaml", "/code/app", svc("/code/app/wt"))
	wt.Worktree = true

	uses, _ := UseOf(UseInput{Images: []Image{built}, Files: []FileUse{real, wt}, FilesComplete: true, RepoPage: page})
	if u := uses[built.ID]; u.Repo != "/code/app" || u.Build == nil || !slices.Equal(u.Build.Files, []string{real.Path}) {
		t.Errorf("repo %q, build %+v, want the link of the real file", u.Repo, u.Build)
	}
	uses, _ = UseOf(UseInput{Images: []Image{built}, Files: []FileUse{wt}, FilesComplete: true, RepoPage: page})
	if u := uses[built.ID]; u.Repo != "" || u.Build != nil || u.Use != inventory.UseUsed {
		t.Errorf("worktree only: repo %q, build %+v, use %q, want no link and used", u.Repo, u.Build, u.Use)
	}
}

// TestAChosenFolderInsideASkippedWorktreeIsReadInFull checks that the use-only
// read of a skipped worktree leaves out every path under a chosen folder: the
// chosen folder's own walk reads its Dockerfile in full, so its base image is
// still found (ruling R659).
func TestAChosenFolderInsideASkippedWorktreeIsReadInFull(t *testing.T) {
	main, wt := worktreeOfMain(t, map[string]string{
		"sub/Dockerfile": "FROM node:16\n",
		"Dockerfile":     "FROM alpine:3.19\n",
	})
	sub := filepath.Join(wt, "sub")
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main, sub}).SkipWorktrees())
	if err != nil {
		t.Fatal(err)
	}
	var images []string
	for _, c := range res.Components {
		images = append(images, c.Name+":"+c.Version)
	}
	if !slices.Equal(images, []string{"node:16"}) {
		t.Errorf("base images = %q, want only node:16 of the chosen folder", images)
	}
	for _, f := range res.Files {
		if f.Path == filepath.Join(sub, "Dockerfile") && f.Worktree {
			t.Errorf("the chosen file %s is marked as a worktree read", f.Path)
		}
	}
	listed := 0
	for _, e := range res.NotChecked {
		if e.Reason == inventory.ReasonLinkedWorktree && e.Location == wt {
			listed++
		}
	}
	if listed != 1 {
		t.Errorf("the worktree is listed %d times, want once: the rest of it is not checked", listed)
	}
}

// TestAChosenFolderWithASkippedNameInsideASkippedWorktreeKeepsTheProof
// checks that the use-only read of a skipped worktree does not report a
// chosen folder inside it as skipped when its name is one that the walk
// skips (here build): its own walk reads it in full, so it must not block
// the proof that an image is unused (R573).
func TestAChosenFolderWithASkippedNameInsideASkippedWorktreeKeepsTheProof(t *testing.T) {
	main, wt := worktreeOfMain(t, map[string]string{"build/Dockerfile": "FROM node:16\n"})
	build := filepath.Join(wt, "build")
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main, build}).SkipWorktrees())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) != 0 {
		t.Errorf("Skipped = %q, want none: the chosen folder %s was read in full", res.Skipped, build)
	}
	if len(res.Inputs) != 1 {
		t.Errorf("inputs = %d, want the Dockerfile of the chosen folder read once", len(res.Inputs))
	}
	if !slices.Contains(res.Read, main) || !slices.Contains(res.Read, build) {
		t.Errorf("Read = %q, want %s and %s", res.Read, main, build)
	}
}

// TestAFolderSkippedByNameUnderAChosenFolderInASkippedWorktreeGivesNoProof
// checks the other side: a folder that the walk skips by name below a chosen
// folder inside a skipped worktree is not read, so it still blocks the proof
// (R573). The chosen folder's own walk reports it.
func TestAFolderSkippedByNameUnderAChosenFolderInASkippedWorktreeGivesNoProof(t *testing.T) {
	main, wt := worktreeOfMain(t, map[string]string{"sub/build/Dockerfile": "FROM node:16\n"})
	sub := filepath.Join(wt, "sub")
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main, sub}).SkipWorktrees())
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(sub, "build", "Dockerfile"); !slices.Contains(res.Skipped, want) {
		t.Errorf("Skipped = %q, want %s", res.Skipped, want)
	}
}

// TestAWorktreeComposeFileGivesNoTargetToARealDockerfile checks that the
// Compose files of a skipped worktree are read apart: a worktree service that
// builds the main Dockerfile up to the first stage must not make that stage
// shipped there (ruling R659).
func TestAWorktreeComposeFileGivesNoTargetToARealDockerfile(t *testing.T) {
	main, wt := worktreeOfMain(t, map[string]string{
		"compose.yaml": "services:\n  web:\n    build:\n      context: ..\n      dockerfile: Dockerfile\n      target: build\n",
	})
	if err := os.WriteFile(filepath.Join(main, "Dockerfile"), []byte("FROM node:16 AS build\nFROM alpine:3.19\nCOPY --from=build /a /b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main}).SkipWorktrees())
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, f := range res.Files {
		if f.Path != filepath.Join(main, "Dockerfile") {
			continue
		}
		for _, r := range f.Refs {
			roles[r.Ref] = r.Role
		}
	}
	if roles["node:16"] != RoleBuildStage || roles["alpine:3.19"] != RoleShipped {
		t.Errorf("roles = %v, want node:16 as a build stage and alpine:3.19 shipped; the worktree Compose file at %s must not set a target", roles, wt)
	}
}

// usedByScan runs UseOf on the files of a scan for one pulled image.
func usedByScan(res Result, ref string) inventory.DockerUse {
	img := Image{ID: "sha256:img", Tags: []string{ref}, Digest: "sha256:img"}
	uses, _ := UseOf(UseInput{Images: []Image{img}, Files: res.Files, FilesComplete: true})
	return uses[img.ID]
}

const buildStages = "FROM node:16 AS build\nFROM alpine:3.19\nCOPY --from=build /a /b\n"

// TestABuildThatCrossesIntoAWorktreeKeepsItsShippedUse checks that a build
// target that a worktree Compose file gives a real Dockerfile, or that a real
// Compose file gives a worktree Dockerfile, still ships the stage that it
// names, so the image is used and not a build stage image (ruling R659,
// hide-only-on-evidence).
func TestABuildThatCrossesIntoAWorktreeKeepsItsShippedUse(t *testing.T) {
	t.Run("a worktree Compose file builds the real Dockerfile", func(t *testing.T) {
		main, _ := worktreeOfMain(t, map[string]string{
			"compose.yaml": "services:\n  web:\n    build:\n      context: ..\n      dockerfile: Dockerfile\n      target: build\n",
		})
		if err := os.WriteFile(filepath.Join(main, "Dockerfile"), []byte(buildStages), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main}).SkipWorktrees())
		if err != nil {
			t.Fatal(err)
		}
		if u := usedByScan(res, "node:16"); u.Use != inventory.UseUsed {
			t.Errorf("use = %q, want used: the worktree build ships node:16", u.Use)
		}
		paths := map[string]bool{}
		for _, f := range res.Files {
			if paths[f.Path] {
				t.Errorf("two file uses for %s, want one for each path", f.Path)
			}
			paths[f.Path] = true
		}
	})
	t.Run("a real Compose file builds the worktree Dockerfile", func(t *testing.T) {
		main, _ := worktreeOfMain(t, map[string]string{"Dockerfile": buildStages})
		compose := "services:\n  web:\n    build:\n      context: ./wt\n      target: build\n"
		if err := os.WriteFile(filepath.Join(main, "compose.yaml"), []byte(compose), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main}).SkipWorktrees())
		if err != nil {
			t.Fatal(err)
		}
		if u := usedByScan(res, "node:16"); u.Use != inventory.UseUsed {
			t.Errorf("use = %q, want used: the real Compose file ships node:16", u.Use)
		}
	})
}

// TestAWorktreeThatCannotBeReadInFullGivesNoProof checks the R573 guards of
// the use-only read: a use that Flare cannot read in a skipped worktree, or a
// worktree that cannot be listed, keeps the chosen folder from proving an
// image unused, and none of it gives an error line.
func TestAWorktreeThatCannotBeReadInFullGivesNoProof(t *testing.T) {
	tests := []struct {
		name   string
		files  map[string]string
		locked string // a folder of the worktree that gets mode 0
	}{
		{name: "a FROM line with a variable", files: map[string]string{"Dockerfile": "FROM x:${V}\n"}},
		{name: "a Compose service that extends", files: map[string]string{"compose.yaml": "services:\n  web:\n    image: a:1\n    extends:\n      service: base\n"}},
		{name: "a Compose file that cannot be parsed", files: map[string]string{"compose.yaml": "services: [unclosed\n"}},
		{name: "a folder that cannot be listed", files: map[string]string{"Dockerfile": "FROM alpine:3.19\n", "locked/x": ""}, locked: "locked"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			main, wt := worktreeOfMain(t, tc.files)
			if tc.locked != "" {
				dir := filepath.Join(wt, tc.locked)
				if err := os.Chmod(dir, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(dir, 0o755) })
			}
			res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main}).SkipWorktrees())
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Errors) != 0 {
				t.Errorf("errors = %v, want none for a skipped worktree", res.Errors)
			}
			skipped := slices.ContainsFunc(res.Skipped, func(p string) bool { return strings.HasPrefix(p, wt) })
			if slices.Contains(res.Read, main) && !skipped {
				t.Errorf("Read = %q and Skipped = %q: the folder still proves images unused", res.Read, res.Skipped)
			}
		})
	}
}
