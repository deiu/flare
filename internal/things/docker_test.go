package things

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// used is an image package of ref with a Docker use, as the engine puts it
// on each component of the image after the scan.
func used(ref, name string, u inventory.DockerUse) inventory.Component {
	c := imagePkg(ref, name)
	c.Docker = &u
	return c
}

// noFixYet gives a finding no fixed version, as finding.Build does.
func noFixYet(f *finding.Finding) {
	f.Fix = match.Fix{NoFix: true}
	f.Action = finding.Action{Type: finding.ActionRemoveOrMitigate, Title: "No fix exists", Steps: []string{}}
}

func unknownFix(f *finding.Finding) {
	f.Fix = match.Fix{Unknown: true}
	f.Action = finding.Action{Type: finding.ActionCheckAdvisory, Title: "Check the advisory of " + f.Component.Name, Steps: []string{"Read the advisory."}}
}

// fromLine is a FROM line of the first stage of a Dockerfile of the repo
// /code/app.
func fromLine(dockerfile, ref string, shipped bool) inventory.FromRef {
	return inventory.FromRef{Dockerfile: dockerfile, Repo: "/code/app", Ref: ref, Shipped: shipped, Stage: "0"}
}

// fromBase is the end-of-life component of one FROM line of the repo
// /code/app, as the Dockerfile scan gives it.
func fromBase(dockerfile, ref, stage string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindBaseImage, Name: "node", Version: "16", SourceID: "node:16",
		Location:  inventory.Location{Path: dockerfile, Repo: "/code/app"},
		BaseImage: &inventory.BaseImageInfo{Product: "nodejs", Cycle: "16", Stage: stage, Ref: ref, StageName: "0"},
	}
}

func TestEachFindingHasOneOwnerEntry(t *testing.T) {
	const df, df2 = "/code/app/Dockerfile", "/code/web/Dockerfile"
	running := inventory.ContainerRef{Name: "web-1", State: "running"}
	compose := inventory.ComposeRef{Files: []string{"/code/app/compose.yaml"}, Service: "cache", Image: "redis:7"}
	build := &inventory.ComposeRef{Files: []string{"/code/app/compose.yaml"}, Service: "web", Image: "app:dev", Context: "/code/app", Dockerfile: df}
	tests := []struct {
		name  string
		f     finding.Finding
		id    string
		place string
	}{
		{"a FROM end-of-life finding goes to the tag entry of its line",
			fnd(fromBase(df, "node:16@sha256:abc", inventory.StageShipped), "eol:nodejs:16", feed.SeverityUnknown, eol),
			"docker|from|" + df + "|0|node|tag", PlaceCode},
		{"a base image of an older build has no stage in its ID",
			fnd(baseImage("/code/app", df), "eol:nodejs:16", feed.SeverityUnknown, eol),
			"docker|from|" + df + "||node|tag", PlaceCode},
		{"an image that nothing uses goes to unused",
			fnd(used("old:1", "openssl", inventory.DockerUse{Use: inventory.UseUnused}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|unused", PlaceMac},
		{"a no-fix finding of an unused image goes to unused",
			fnd(used("old:1", "openssl", inventory.DockerUse{Use: inventory.UseUnused}), "CVE-1", feed.SeverityHigh, noFixYet),
			"docker|unused", PlaceMac},
		{"a no-fix finding of a shipped image goes to no_fix",
			fnd(used("node:22", "glibc", inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{fromLine(df, "node:22", true)}}), "CVE-1", feed.SeverityHigh, noFixYet),
			"docker|no_fix|Debian|glibc", PlaceMac},
		// "Wait for a fix" is the wrong step for a package made to do harm.
		{"a malicious package with no fix stays with the use of its image",
			fnd(used("node:22", "evil", inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{running}}), "MAL-1", feed.SeverityCritical, malicious, noFixYet),
			"docker|containers|node:22", PlaceMac},
		{"a shipped FROM line wins over a container",
			fnd(used("node:22", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{running}, Froms: []inventory.FromRef{fromLine(df, "node:22", true)}}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|from|" + df + "|0|node|pull", PlaceCode},
		{"two shipped FROM lines take the first",
			fnd(used("node:22", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{fromLine(df2, "node:22", true), fromLine(df, "node:22", true)}}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|from|" + df + "|0|node|pull", PlaceCode},
		{"a container wins over a build-stage FROM line",
			fnd(used("node:22", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{running}, Froms: []inventory.FromRef{fromLine(df, "node:22", false)}}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|containers|node:22", PlaceMac},
		{"an image that only a Compose line uses goes to compose",
			fnd(used("redis:7", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Compose: []inventory.ComposeRef{compose}}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|compose|redis:7", PlaceMac},
		{"a built image with a proven repo goes to built",
			fnd(used("app:dev", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Built: true, Repo: "/code/app", Build: build, Froms: []inventory.FromRef{fromLine(df, "app:dev", false)}}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|built|app:dev", PlaceMac},
		{"an image of only a build stage goes to its FROM line",
			fnd(used("golang:1.25", "openssl", inventory.DockerUse{Use: inventory.UseBuildStage, Froms: []inventory.FromRef{fromLine(df, "golang:1.25", false)}}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|from|" + df + "|0|golang|pull", PlaceCode},
		{"a built image with no repo goes to built",
			fnd(used("app:dev", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Built: true}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|built|app:dev", PlaceMac},
		{"an image whose use Flare cannot tell goes to image",
			fnd(used("node:22", "openssl", inventory.DockerUse{Use: inventory.UseUsed}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"docker|image|node:22", PlaceMac},
		{"an old finding with no Docker use keeps image|ref",
			fnd(imagePkg("node:22", "openssl"), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
			"image|node:22", PlaceMac},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, place, kind := IDOf(tt.f)
			wantKind := KindDockerEntry
			if strings.HasPrefix(tt.id, "image|") {
				wantKind = KindImage
			}
			if id != tt.id || place != tt.place || kind != wantKind {
				t.Errorf("IDOf = %q %q %q, want %q %q %q", id, place, kind, tt.id, tt.place, wantKind)
			}
			got := Build([]finding.Finding{tt.f})
			if len(got) != 1 || got[0].ID != tt.id || !slices.Equal(got[0].FindingKeys, []string{tt.f.Key}) {
				t.Errorf("things = %q, want the one thing %q with the finding", ids(got), tt.id)
			}
		})
	}
}

// TestTheTagAndPullEntriesOfOneLineNameTheSameLine checks that the two
// entries of one FROM line agree on the Dockerfile, the ref and the repo:
// the group shows them under one heading keyed by these fields (R554).
func TestTheTagAndPullEntriesOfOneLineNameTheSameLine(t *testing.T) {
	const df = "/code/app/Dockerfile"
	got := Build([]finding.Finding{
		fnd(fromBase(df, "node:16-alpine", inventory.StageShipped), "eol:nodejs:16", feed.SeverityUnknown, eol, action(finding.ActionRebuildImage)),
		fnd(used("node:16-alpine", "musl", inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{fromLine(df, "node:16-alpine", true)}}),
			"CVE-1", feed.SeverityHigh, fix("1.2.5-r1")),
	})
	if len(got) != 2 {
		t.Fatalf("things = %q, want a tag and a pull entry", ids(got))
	}
	type line struct{ Dockerfile, Ref, Repo, Stage string }
	var lines []line
	for _, th := range got {
		if th.Entry == nil {
			t.Fatalf("thing %s has no entry", th.ID)
		}
		lines = append(lines, line{th.Entry.Dockerfile, th.Entry.Ref, th.Entry.Repo, th.Entry.Stage})
	}
	want := line{df, "node:16-alpine", "/code/app", inventory.StageShipped}
	if lines[0] != want || lines[1] != want {
		t.Errorf("lines = %+v, want both %+v", lines, want)
	}
}

// TestANewTagOrDigestOnAFromLineKeepsItsEntry checks that the ID of a FROM
// line entry holds no version: an ignore and a "Tomorrow" mark hold when the
// tag or the digest of the line changes, and no false done row comes
// (popover spec 4.2).
func TestANewTagOrDigestOnAFromLineKeepsItsEntry(t *testing.T) {
	const df = "/code/app/Dockerfile"
	tagID := func(ref, stage string) string {
		c := fromBase(df, ref, inventory.StageShipped)
		c.BaseImage.StageName = stage
		id, _, _ := ID(c)
		return id
	}
	pullID := func(ref, stage string) string {
		f := fromLine(df, ref, true)
		f.Stage = stage
		id, _, _ := ID(used(ref, "openssl", inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{f}}))
		return id
	}
	tests := []struct {
		name string
		a, b string
		same bool
	}{
		{"a new tag keeps the tag entry", tagID("node:16", "build"), tagID("node:18", "build"), true},
		{"a new digest keeps the tag entry", tagID("node:16@sha256:a", "build"), tagID("node:16@sha256:b", "build"), true},
		{"a new tag keeps the pull entry", pullID("node:22", "0"), pullID("node:24", "0"), true},
		{"a new digest keeps the pull entry", pullID("node:22@sha256:a", "0"), pullID("node:22@sha256:b", "0"), true},
		{"another stage is another entry", tagID("node:16", "build"), tagID("node:16", "test"), false},
		{"another image is another entry", tagID("node:16", "build"), tagID("python:3.12", "build"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if (tt.a == tt.b) != tt.same {
				t.Errorf("IDs %q and %q, want same = %v", tt.a, tt.b, tt.same)
			}
		})
	}
}

func TestEachEntryGivesItsCommands(t *testing.T) {
	const df = "/code/app/Dockerfile"
	// A container's Compose folder must exist and hold its config files, so
	// those rows use real folders.
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "compose.prod.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved := t.TempDir()
	withFiles := func(name, proj string, files ...string) inventory.ContainerRef {
		return inventory.ContainerRef{Name: name, State: "running", Folder: project, Project: proj, ConfigFiles: files}
	}
	appBuild := &inventory.ComposeRef{
		Files: []string{"/code/app/compose.yaml", "/code/app/compose.override.yaml"}, Service: "web", Context: "/code/app", Dockerfile: df,
	}
	finalBuild := &inventory.ComposeRef{Files: []string{"/code/app/compose.yaml"}, Service: "web", Image: "app:dev", Context: "/code/app", Dockerfile: df, Target: "final"}
	pullLine := func(b *inventory.ComposeRef) inventory.DockerUse {
		f := fromLine(df, "node:22", true)
		f.Build = b
		return inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22", Froms: []inventory.FromRef{f}}
	}
	containers := func(pull string, cs ...inventory.ContainerRef) inventory.DockerUse {
		return inventory.DockerUse{Use: inventory.UseUsed, Pull: pull, Containers: cs}
	}
	tests := []struct {
		name   string
		fs     []finding.Finding
		entry  string
		title  string
		effort string
		want   []DockerCommand
		steps  []string
	}{
		{"a FROM line keeps the rebuild action of its end of life",
			[]finding.Finding{fnd(fromBase(df, "node:16", inventory.StageShipped), "eol:nodejs:16", feed.SeverityUnknown, eol, func(f *finding.Finding) {
				f.Action = finding.Action{Type: finding.ActionRebuildImage, Title: "Rebuild on node:22", Steps: []string{"Change FROM node:16 to FROM node:22 in " + df + "."}}
			})},
			EntryFromTag, "Rebuild on node:22", EffortCodeChange, nil, []string{"Change FROM node:16 to FROM node:22 in " + df + "."}},
		{"a pull with a Compose build names each Compose file",
			[]finding.Finding{fnd(used("node:22", "openssl", pullLine(appBuild)), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryFromPull, "Pull node:22 again and rebuild", EffortPull,
			[]DockerCommand{{Folder: "/code/app", Command: "docker compose -f 'compose.yaml' -f 'compose.override.yaml' build --pull 'web'"}}, nil},
		{"a pull with no Compose build has no command",
			[]finding.Finding{fnd(used("node:22", "openssl", pullLine(nil)), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryFromPull, "Pull node:22 again and rebuild", EffortPull, nil,
			[]string{"Rebuild the image of " + df + " with docker build --pull, in the folder that you build it from."}},
		// The flaws of a built image are often in packages that its
		// Dockerfile installs, and Docker reuses that cached layer when the
		// base image did not change, so its rebuild has --no-cache. The pull
		// rows above keep build --pull: a new base image rebuilds the later
		// layers anyway (R751).
		{"a Compose build with a target gives docker compose build --pull --no-cache",
			[]finding.Finding{fnd(used("app:dev", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Built: true, Repo: "/code/app", Build: finalBuild}), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryBuilt, "Rebuild app:dev", EffortRebuild,
			[]DockerCommand{{Folder: "/code/app", Command: "docker compose -f 'compose.yaml' build --pull --no-cache 'web'"}}, nil},
		{"a built image with no proven build gives the step",
			[]finding.Finding{fnd(used("app:dev", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Built: true}), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryBuilt, "Rebuild app:dev", EffortRebuild, nil,
			[]string{"Rebuild app:dev with docker build --pull --no-cache in the folder that builds it."}},
		{"containers of a Compose project",
			[]finding.Finding{fnd(used("node:22", "openssl", containers("node:22", withFiles("app-web-1", "app", filepath.Join(project, "compose.yaml"), filepath.Join(project, "compose.prod.yaml")),
				withFiles("app-worker-1", "app", filepath.Join(project, "compose.yaml"), filepath.Join(project, "compose.prod.yaml")))), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryContainers, "Pull node:22 and start app-web-1, app-worker-1 again", EffortPull,
			[]DockerCommand{{Command: "docker pull 'node:22'"}, {Folder: project, Command: "docker compose -p 'app' -f 'compose.yaml' -f 'compose.prod.yaml' up -d"}}, nil},
		{"a container started with -p keeps that project",
			[]finding.Finding{fnd(used("node:22", "openssl", containers("node:22", withFiles("web-1", "custom", filepath.Join(project, "compose.yaml")))), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryContainers, "Pull node:22 and start web-1 again", EffortPull,
			[]DockerCommand{{Command: "docker pull 'node:22'"}, {Folder: project, Command: "docker compose -p 'custom' -f 'compose.yaml' up -d"}}, nil},
		{"a container whose project folder no longer holds its config file gets no up -d",
			[]finding.Finding{fnd(used("node:22", "openssl", containers("node:22", inventory.ContainerRef{
				Name: "web-1", State: "running", Folder: moved, Project: "app", ConfigFiles: []string{filepath.Join(moved, "compose.yaml")},
			})), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryContainers, "Pull node:22 and start web-1 again", EffortPull,
			[]DockerCommand{{Command: "docker pull 'node:22'"}}, []string{"Stop web-1 and start it again from the new image."}},
		{"a container with no project",
			[]finding.Finding{fnd(used("node:22", "openssl", containers("node:22", inventory.ContainerRef{Name: "db", State: "exited"})), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryContainers, "Pull node:22 and start db again", EffortPull,
			[]DockerCommand{{Command: "docker pull 'node:22'"}}, []string{"Stop db and start it again from the new image."}},
		{"a container of an image with no pull ref gets no docker pull",
			[]finding.Finding{fnd(used("me/web:1", "openssl", containers("", inventory.ContainerRef{Name: "db", State: "running"})), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryContainers, "Pull me/web:1 and start db again", EffortPull, nil,
			[]string{"Pull a new copy of the image from the registry that it came from.", "Stop db and start it again from the new image."}},
		// An up -d with no new image first starts the old image again.
		{"a Compose container of an image with no pull ref gets no up -d",
			[]finding.Finding{fnd(used("me/web:1", "openssl", containers("", withFiles("web-1", "app", filepath.Join(project, "compose.yaml")))), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryContainers, "Pull me/web:1 and start web-1 again", EffortPull, nil,
			[]string{"Pull a new copy of the image from the registry that it came from.", "Stop web-1 and start it again from the new image."}},
		{"a built image that a container runs is rebuilt and never pulled",
			[]finding.Finding{fnd(used("app:dev", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Built: true, Repo: "/code/app", Build: finalBuild,
				Containers: []inventory.ContainerRef{{Name: "app", State: "running"}}}), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryContainers, "Rebuild app:dev and start app again", EffortRebuild,
			[]DockerCommand{{Folder: "/code/app", Command: "docker compose -f 'compose.yaml' build --pull --no-cache 'web'"}}, []string{"Stop app and start it again from the new image."}},
		{"a Compose image line that no container runs",
			[]finding.Finding{fnd(used("redis:7", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Pull: "redis:7",
				Compose: []inventory.ComposeRef{{Files: []string{"/code/app/compose.yaml", "/code/app/compose.override.yaml"}, Service: "cache", Image: "redis:7"}}}), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryCompose, "Pull redis:7 for cache", EffortPull,
			[]DockerCommand{{Command: "docker pull 'redis:7'"}, {Folder: "/code/app", Command: "docker compose -f 'compose.yaml' -f 'compose.override.yaml' up -d 'cache'"}}, nil},
		{"a Compose line named twice gives one up -d",
			[]finding.Finding{fnd(used("redis:7", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Pull: "redis:7", Compose: []inventory.ComposeRef{
				{Files: []string{"/code/app/compose.yaml"}, Service: "cache", Image: "redis:7"}, {Files: []string{"/code/app/compose.yaml"}, Service: "cache", Image: "redis:7"}}}),
				"CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryCompose, "Pull redis:7 for cache", EffortPull,
			[]DockerCommand{{Command: "docker pull 'redis:7'"}, {Folder: "/code/app", Command: "docker compose -f 'compose.yaml' up -d 'cache'"}}, nil},
		{"a Compose line of an image with no pull ref gets no up -d",
			[]finding.Finding{fnd(used("me/cache:1", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Compose: []inventory.ComposeRef{
				{Files: []string{"/code/app/compose.yaml"}, Service: "cache", Image: "me/cache:1"}}}), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryCompose, "Pull me/cache:1 for cache", EffortPull, nil,
			[]string{"Pull a new copy of the image from the registry that it came from."}},
		{"unused with two images removes every tag",
			[]finding.Finding{
				fnd(used("b:1", "openssl", inventory.DockerUse{Use: inventory.UseUnused, Tags: []string{"b:1"}}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
				fnd(used("a:2", "glibc", inventory.DockerUse{Use: inventory.UseUnused, Tags: []string{"a:2", "a:latest"}}), "CVE-2", feed.SeverityHigh, noFixYet),
			},
			EntryUnused, "Remove the images that nothing uses", EffortRemove,
			[]DockerCommand{{Command: "docker rmi 'a:2' 'a:latest' 'b:1'"}}, []string{"If you still need one, pull a new copy: docker pull <ref>"}},
		{"an image whose use Flare cannot tell",
			[]finding.Finding{fnd(used("node:22", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22"}), "CVE-1", feed.SeverityHigh, fix("3.0.13"))},
			EntryImage, "Pull a new copy of node:22", EffortPull,
			[]DockerCommand{{Command: "docker pull 'node:22'"}}, []string{"Flare cannot tell what uses this image."}},
		{"no fix yet across images",
			[]finding.Finding{
				fnd(used("node:22", "glibc", inventory.DockerUse{Use: inventory.UseUsed}), "CVE-1", feed.SeverityHigh, noFixYet),
				fnd(used("debian:12", "glibc", inventory.DockerUse{Use: inventory.UseUsed}), "CVE-1", feed.SeverityHigh, noFixYet),
			},
			EntryNoFix, "No fix yet for glibc", EffortNoFix, nil,
			[]string{"In debian:12, node:22.", "Wait for a fix, or move these images to another base image."}},
		// A pull would promise a fix that the data does not name (R562).
		{"an entry whose fixes are all unknown checks the advisory",
			[]finding.Finding{fnd(used("node:22", "openssl", containers("node:22", inventory.ContainerRef{Name: "db", State: "running"})), "CVE-1", feed.SeverityHigh, unknownFix)},
			EntryContainers, "Check the advisory of openssl", EffortCheckAdvisory, nil, []string{"Read the advisory."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 || got[0].Entry == nil {
				t.Fatalf("things = %q, want one entry", ids(got))
			}
			th := got[0]
			if th.Entry.Entry != tt.entry || th.Action.Title != tt.title || th.Effort.Code != tt.effort {
				t.Errorf("entry %q, title %q, effort %q; want %q, %q, %q", th.Entry.Entry, th.Action.Title, th.Effort.Code, tt.entry, tt.title, tt.effort)
			}
			if th.Effort.Label == "" {
				t.Errorf("effort %q has no label", th.Effort.Code)
			}
			want := tt.want
			if want == nil {
				want = []DockerCommand{}
			}
			if !reflect.DeepEqual(th.Entry.Commands, want) {
				t.Errorf("commands =\n%+v\nwant\n%+v", th.Entry.Commands, want)
			}
			steps := tt.steps
			if steps == nil {
				steps = []string{}
			}
			if !slices.Equal(th.Action.Steps, steps) {
				t.Errorf("steps = %q, want %q", th.Action.Steps, steps)
			}
			// The action of the entry is its first command, and its one
			// action.
			first := DockerCommand{}
			if len(want) > 0 {
				first = want[0]
			}
			if th.Action.Command != first.Command || th.Action.Folder != first.Folder || len(th.Actions) != 1 {
				t.Errorf("action command %q in %q with %d actions, want %q in %q and one", th.Action.Command, th.Action.Folder, len(th.Actions), first.Command, first.Folder)
			}
		})
	}
}

// TestABaseFileOfExtendsGetsTheCommandsOfItsProjectFiles is the defect of
// 2026-11-16 (ruling R707): no command loads a Compose base file of extends,
// because Docker can refuse it alone. Each project file that extends the
// service gets one command with its own service, in its own folder. With no
// such project, a project that fails a check, or doubt, the entry gets no
// command and a step that names the base file and the files that extend it.
func TestABaseFileOfExtendsGetsTheCommandsOfItsProjectFiles(t *testing.T) {
	const (
		df    = "/code/app/docker/Dockerfile"
		base  = "/code/app/docker/compose.base.yml"
		main  = "/code/app/compose.yml"
		extra = "/code/app/compose.extra.yml"
	)
	users := []inventory.ComposeUser{{File: extra, Service: "worker"}, {File: main, Service: "setup"}}
	baseRef := func(image string, change func(*inventory.ComposeRef)) *inventory.ComposeRef {
		c := &inventory.ComposeRef{
			Files: []string{base}, Service: "app", Image: image, Context: "/code/app/docker", Dockerfile: df,
			Base: base, ExtendedBy: []string{extra, main}, Users: users,
		}
		if change != nil {
			change(c)
		}
		return c
	}
	pullLine := func(b *inventory.ComposeRef) inventory.DockerUse {
		f := fromLine(df, "node:22", true)
		f.Build = b
		return inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22", Froms: []inventory.FromRef{f}}
	}
	builds := []DockerCommand{
		{Folder: "/code/app", Command: "docker compose -f 'compose.extra.yml' build --pull 'worker'"},
		{Folder: "/code/app", Command: "docker compose -f 'compose.yml' build --pull 'setup'"},
	}
	builtBuilds := []DockerCommand{
		{Folder: "/code/app", Command: "docker compose -f 'compose.extra.yml' build --pull --no-cache 'worker'"},
		{Folder: "/code/app", Command: "docker compose -f 'compose.yml' build --pull --no-cache 'setup'"},
	}
	tests := []struct {
		name  string
		ref   string
		use   inventory.DockerUse
		entry string
		want  []DockerCommand
		// named holds the paths that one step must name; nil wants no step
		// about the base file.
		named []string
	}{
		{"a FROM line builds through each project file", "node:22", pullLine(baseRef("", nil)), EntryFromPull, builds, nil},
		{"a built image builds through each project file", "app:dev",
			inventory.DockerUse{Use: inventory.UseUsed, Built: true, Repo: "/code/app", Build: baseRef("app:dev", nil)}, EntryBuilt, builtBuilds, nil},
		{"a Compose image line starts each project", "redis:7",
			inventory.DockerUse{Use: inventory.UseUsed, Pull: "redis:7", Compose: []inventory.ComposeRef{*baseRef("redis:7", nil)}}, EntryCompose,
			[]DockerCommand{
				{Command: "docker pull 'redis:7'"},
				{Folder: "/code/app", Command: "docker compose -f 'compose.extra.yml' up -d 'worker'"},
				{Folder: "/code/app", Command: "docker compose -f 'compose.yml' up -d 'setup'"},
			}, nil},
		{"a base service that no project service extends", "node:22",
			pullLine(baseRef("", func(c *inventory.ComposeRef) { c.Users = nil })), EntryFromPull, nil, []string{base, extra, main}},
		{"a file that may be a base file", "node:22",
			pullLine(baseRef("", func(c *inventory.ComposeRef) { c.BaseUnsure, c.ExtendedBy = true, []string{main} })), EntryFromPull, nil, []string{base, main}},
		// A command for one project only would leave the other on the old
		// image.
		{"a project service that fails the check", "node:22",
			pullLine(baseRef("", func(c *inventory.ComposeRef) {
				c.Users = []inventory.ComposeUser{{File: extra, Service: "-x"}, {File: main, Service: "setup"}}
			})), EntryFromPull, nil, []string{base, extra, main}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build([]finding.Finding{fnd(used(tt.ref, "openssl", tt.use), "CVE-1", feed.SeverityHigh, fix("3.0.13"))})
			if len(got) != 1 || got[0].Entry == nil {
				t.Fatalf("things = %q, want one entry", ids(got))
			}
			th := got[0]
			if th.Entry.Entry != tt.entry {
				t.Errorf("entry = %q, want %q", th.Entry.Entry, tt.entry)
			}
			want := tt.want
			if want == nil {
				want = []DockerCommand{}
			}
			if !reflect.DeepEqual(th.Entry.Commands, want) {
				t.Errorf("commands =\n%+v\nwant\n%+v", th.Entry.Commands, want)
			}
			for _, c := range th.Entry.Commands {
				if strings.Contains(c.Command, filepath.Base(base)) || strings.Contains(c.Folder, "docker") {
					t.Errorf("command %q in %q loads the base file", c.Command, c.Folder)
				}
			}
			named := slices.ContainsFunc(th.Action.Steps, func(s string) bool {
				return strings.Contains(s, base)
			})
			if named != (tt.named != nil) {
				t.Errorf("steps = %q, want a step about the base file: %v", th.Action.Steps, tt.named != nil)
			}
			for _, s := range th.Action.Steps {
				if !strings.Contains(s, base) {
					continue
				}
				for _, p := range tt.named {
					if !strings.Contains(s, p) {
						t.Errorf("step %q does not name %s", s, p)
					}
				}
			}
		})
	}
}

// TestNoCommandHoldsAnUnsafeValue checks that text from Docker or a Compose
// file goes into a command only when it has the form of its kind of value:
// a quote, a line end or a leading "-" could end the quoted text, run a line
// early or read as an option (Review Focus 5).
func TestNoCommandHoldsAnUnsafeValue(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	quoted := filepath.Join(t.TempDir(), "it's")
	if err := os.Mkdir(quoted, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(quoted, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		use  inventory.DockerUse
		bad  string
		want int // the commands that stay
	}{
		{"a ref with a quote", inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22'; rm -rf ~ #"}, "rm -rf", 0},
		{"a ref that starts with -", inventory.DockerUse{Use: inventory.UseUsed, Pull: "-rf"}, "-rf", 0},
		{"a ref with two digests", inventory.DockerUse{Use: inventory.UseUsed, Pull: "node@sha256:a@sha256:b"}, "@sha256:b", 0},
		{"a Compose path with a line end", inventory.DockerUse{Use: inventory.UseUsed, Pull: "redis:7", Compose: []inventory.ComposeRef{
			{Files: []string{"/code/app/compose\n.yaml"}, Service: "cache", Image: "redis:7"}}}, "\n", 1},
		{"a service name with a space", inventory.DockerUse{Use: inventory.UseUsed, Pull: "redis:7", Compose: []inventory.ComposeRef{
			{Files: []string{"/code/app/compose.yaml"}, Service: "cache; rm", Image: "redis:7"}}}, "rm", 1},
		{"a Compose file in another folder", inventory.DockerUse{Use: inventory.UseUsed, Pull: "redis:7", Compose: []inventory.ComposeRef{
			{Files: []string{"/code/app/compose.yaml", "/tmp/other/compose.yaml"}, Service: "cache", Image: "redis:7"}}}, "compose", 1},
		{"a container name with ;", inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22", Containers: []inventory.ContainerRef{
			{Name: "web;rm -rf ~", State: "running", Folder: project, Project: "app", ConfigFiles: []string{filepath.Join(project, "compose.yaml")}}}}, ";", 2},
		{"a project name with a quote", inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22", Containers: []inventory.ContainerRef{
			{Name: "web", State: "running", Folder: project, Project: "app'x", ConfigFiles: []string{filepath.Join(project, "compose.yaml")}}}}, "app'x", 1},
		{"a project folder with a quote", inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22", Containers: []inventory.ContainerRef{
			{Name: "web", State: "running", Folder: quoted, Project: "app", ConfigFiles: []string{filepath.Join(quoted, "compose.yaml")}}}}, "it's", 1},
		{"a config file outside the project folder", inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22", Containers: []inventory.ContainerRef{
			{Name: "web", State: "running", Folder: project, Project: "app", ConfigFiles: []string{filepath.Join(quoted, "compose.yaml")}}}}, "compose", 1},
		{"an unused image with a quote in a tag", inventory.DockerUse{Use: inventory.UseUnused, Tags: []string{"ok:1", "x:1'; rm"}}, "x:1", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build([]finding.Finding{fnd(used("node:22", "openssl", tt.use), "CVE-1", feed.SeverityHigh, fix("3.0.13"))})
			if len(got) != 1 || got[0].Entry == nil {
				t.Fatalf("things = %q, want one entry", ids(got))
			}
			cmds := got[0].Entry.Commands
			for _, c := range cmds {
				if strings.Contains(c.Command, tt.bad) || strings.Contains(c.Folder, tt.bad) {
					t.Errorf("command %q in %q holds %q", c.Command, c.Folder, tt.bad)
				}
			}
			if len(cmds) != tt.want {
				t.Errorf("commands = %+v, want %d", cmds, tt.want)
			}
		})
	}
}

func TestAnUnusedEntryNeverSaysUsedInRealAttacks(t *testing.T) {
	f := fnd(used("old:1", "openssl", inventory.DockerUse{Use: inventory.UseUnused}), "CVE-2026-1", feed.SeverityCritical, kev, epss(0.6), fix("3.0.13"))
	got := Build([]finding.Finding{f})
	if len(got) != 1 {
		t.Fatalf("things = %q, want one", ids(got))
	}
	th := got[0]
	if th.Reason.Code != ReasonUnused || th.Reason.Label == "" {
		t.Errorf("reason = %+v, want %q with its label", th.Reason, ReasonUnused)
	}
	if len(th.FlawList) != 1 || th.FlawList[0].Exploited || th.FlawList[0].Likely {
		t.Errorf("flaw list = %+v, want one flaw not exploited and not likely", th.FlawList)
	}
	if th.Counts.Exploited != 0 || th.Counts.Likely != 0 || th.Counts.Critical != 1 {
		t.Errorf("counts = %+v, want no exploited or likely flaw and one critical", th.Counts)
	}
	// The same flaw in an image that a container runs is used in real
	// attacks.
	f.Component = used("old:1", "openssl", inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{{Name: "db", State: "running"}}})
	f.Facts = finding.FactsOf(f)
	f.Tier = finding.Tier(f.Facts)
	if th := Build([]finding.Finding{f})[0]; th.Reason.Code != ReasonExploited || th.Counts.Exploited != 1 {
		t.Errorf("used image: reason %q, counts %+v; want exploited with one exploited flaw", th.Reason.Code, th.Counts)
	}
}

// TestTheReasonOfAnImageThatNothingRunsOrShips checks the reasons of
// images whose flaws are capped (R558, R563): unused only when nothing uses
// the image, build_only when a build stage runs it, and doubt first.
func TestTheReasonOfAnImageThatNothingRunsOrShips(t *testing.T) {
	const df = "/code/app/Dockerfile"
	unused := used("old:1", "openssl", inventory.DockerUse{Use: inventory.UseUnused})
	buildStage := used("golang:1.25", "openssl", inventory.DockerUse{Use: inventory.UseBuildStage, Froms: []inventory.FromRef{fromLine(df, "golang:1.25", false)}})
	other := used("rust:1", "glibc", inventory.DockerUse{Use: inventory.UseUnused})
	tests := []struct {
		name    string
		fs      []finding.Finding
		want    string
		notSure bool
	}{
		{"an image that nothing uses", []finding.Finding{fnd(unused, "CVE-1", feed.SeverityCritical, kev, fix("3.0.13"))}, ReasonUnused, false},
		{"an image that only a build stage uses", []finding.Finding{fnd(buildStage, "CVE-1", feed.SeverityCritical, kev, fix("3.0.13"))}, ReasonBuildOnly, false},
		{"a no-fix flaw in two build-stage images", []finding.Finding{
			fnd(buildStage, "CVE-1", feed.SeverityHigh, noFixYet), fnd(used("rust:1", "openssl", inventory.DockerUse{Use: inventory.UseBuildStage}), "CVE-1", feed.SeverityHigh, noFixYet),
		}, ReasonBuildOnly, false},
		{"two unused images", []finding.Finding{fnd(unused, "CVE-1", feed.SeverityHigh, fix("3.0.13")), fnd(other, "CVE-2", feed.SeverityHigh, fix("2.36"))}, ReasonUnused, false},
		{"a not sure flaw of an unused image may be behind", []finding.Finding{fnd(unused, "CVE-1", feed.SeverityHigh, notSure, fix("3.0.13"))}, ReasonMayBeBehind, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			if got[0].Reason.Code != tt.want || got[0].Reason.Label == "" || got[0].NotSure != tt.notSure {
				t.Errorf("reason %+v, not sure %v; want %q with its label, %v", got[0].Reason, got[0].NotSure, tt.want, tt.notSure)
			}
		})
	}
}

// TestAnotherEntryOfAnImageNamesItsOwner checks also_used_by (R555): an
// entry that holds flaws of an image whose other flaws an owner holds names
// that owner, and the owner names none.
func TestAnotherEntryOfAnImageNamesItsOwner(t *testing.T) {
	const df = "/code/app/Dockerfile"
	img := used("node:22", "glibc", inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{fromLine(df, "node:22", true)},
		Containers: []inventory.ContainerRef{{Name: "web", State: "running"}}})
	fixed := img
	fixed.Name = "openssl"
	got := Build([]finding.Finding{fnd(img, "CVE-1", feed.SeverityHigh, noFixYet), fnd(fixed, "CVE-2", feed.SeverityHigh, fix("3.0.13"))})
	also := map[string][]string{}
	for _, th := range got {
		also[th.ID] = th.Entry.AlsoUsedBy
	}
	owner := "docker|from|" + df + "|0|node|pull"
	want := map[string][]string{"docker|no_fix|Debian|glibc": {owner}, owner: nil}
	if !reflect.DeepEqual(also, want) {
		t.Errorf("also used by = %v, want %v", also, want)
	}
}

func TestARepoKeepsOnlyItsCodePackages(t *testing.T) {
	const repo = "/code/app"
	code := fnd(dep(repo, "package-lock.json", "lodash", "4.17.0", direct), "CVE-1", feed.SeverityHigh, bump("4.17.21"))
	base := fnd(fromBase(repo+"/Dockerfile", "node:16", inventory.StageShipped), "eol:nodejs:16", feed.SeverityUnknown, eol, action(finding.ActionRebuildImage))
	got := Build([]finding.Finding{code, base})
	byID := map[string]Thing{}
	for _, th := range got {
		byID[th.ID] = th
	}
	r, ok := byID["repo|"+repo]
	if !ok || len(got) != 2 {
		t.Fatalf("things = %q, want the repo and the tag entry", ids(got))
	}
	if !slices.Equal(r.FindingKeys, []string{code.Key}) {
		t.Errorf("repo keys = %q, want only the code package", r.FindingKeys)
	}
	for _, f := range r.Plan {
		if f.Folder != repo || f.LockFile != "package-lock.json" {
			t.Errorf("plan folder %+v, want only the lock file folder", f)
		}
	}
	if _, ok := r.Paths["docker"]; ok {
		t.Errorf("repo paths = %v, want no Dockerfile", r.Paths)
	}
	tag := byID["docker|from|"+repo+"/Dockerfile|0|node|tag"]
	if !slices.Equal(tag.FindingKeys, []string{base.Key}) || tag.Place != PlaceCode {
		t.Errorf("tag entry = %+v, want the end-of-life finding in the code place", tag)
	}
	if want := map[string][]string{"docker": {repo + "/Dockerfile"}}; !reflect.DeepEqual(tag.Paths, want) {
		t.Errorf("tag paths = %v, want %v", tag.Paths, want)
	}
}

// TestThePullStepFollowsTheRulesInOrder checks that an entry whose image a
// pull cannot fix says so in its action, for each kind of entry that would
// give a pull, and that the entries that a pull does not touch stay as they
// were.
func TestThePullStepFollowsTheRulesInOrder(t *testing.T) {
	const df = "/r/Dockerfile"
	const compose = "/r/compose.yaml"
	const waitStep = "You pulled node:22 on 16 November 2026. The flaws are still in that copy, so a new pull helps only after the image is rebuilt."
	move := func(to string) func(*finding.Finding) {
		return func(f *finding.Finding) {
			f.Pull = &finding.PullAdvice{Rule: finding.PullOutOfSupport, Tag: "node:16", MoveTo: to}
		}
	}
	wait := func(f *finding.Finding) {
		f.Pull = &finding.PullAdvice{Rule: finding.PullRebuildPending, Tag: "node:22", PulledOn: "16 November 2026"}
	}
	// One use for each kind of entry; the tag is the one that a pull fetches.
	uses := map[string]func(tag string) inventory.DockerUse{
		EntryImage: func(tag string) inventory.DockerUse {
			return inventory.DockerUse{Use: inventory.UseUsed, Pull: tag}
		},
		EntryContainers: func(tag string) inventory.DockerUse {
			return inventory.DockerUse{Use: inventory.UseUsed, Pull: tag, Containers: []inventory.ContainerRef{{Name: "web", State: "running"}}}
		},
		EntryCompose: func(tag string) inventory.DockerUse {
			return inventory.DockerUse{Use: inventory.UseUsed, Pull: tag, Compose: []inventory.ComposeRef{{Files: []string{compose}, Service: "cache", Image: tag}}}
		},
		EntryFromPull: func(tag string) inventory.DockerUse {
			f := fromLine(df, "node:16", true)
			f.Build = &inventory.ComposeRef{Files: []string{compose}, Service: "web", Context: "/r", Dockerfile: df}
			return inventory.DockerUse{Use: inventory.UseUsed, Pull: tag, Froms: []inventory.FromRef{f}}
		},
	}
	pullEffort := map[string]struct {
		title   string
		command string
	}{
		EntryImage:      {"Pull a new copy of node:16", "docker pull 'node:16'"},
		EntryContainers: {"Pull node:16 and start web again", "docker pull 'node:16'"},
		EntryCompose:    {"Pull node:16 for cache", "docker pull 'node:16'"},
		EntryFromPull:   {"Pull node:16 again and rebuild", "docker compose -f 'compose.yaml' build --pull 'web'"},
	}
	moveStep := map[string]string{
		EntryImage:      "Use node:22 in place of node:16, then remove node:16 with docker rmi.",
		EntryContainers: "Start web again from node:22 in place of node:16.",
		EntryCompose:    "Change image: node:16 to node:22 in " + compose + ", then run docker compose up -d in its folder.",
		EntryFromPull:   "Change FROM node:16 to FROM node:22 in " + df + ", then rebuild the image and test it.",
	}
	const firstStep = "The release of node:16 is out of support, so its maker no longer gives it security fixes and a pull cannot fix its flaws."
	for _, kind := range []string{EntryImage, EntryContainers, EntryCompose, EntryFromPull} {
		build := func(tag string, changes ...func(*finding.Finding)) []finding.Finding {
			return []finding.Finding{fnd(used(tag, "openssl", uses[kind](tag)), "CVE-1", feed.SeverityHigh, append([]func(*finding.Finding){fix("3.0.13")}, changes...)...)}
		}
		tests := []struct {
			name    string
			fs      []finding.Finding
			effort  string
			title   string
			steps   []string
			command bool
		}{
			{"no rule keeps the pull", build("node:16"), EffortPull, pullEffort[kind].title, nil, true},
			{"rule 1 moves the tag", build("node:16", move("node:22")), EffortMoveTag, "Move node:16 to node:22", []string{firstStep, moveStep[kind]}, false},
			{"rule 1 with no tag named", build("node:16", move("")), EffortMoveTag, "Move node:16 to a supported tag",
				[]string{firstStep, strings.ReplaceAll(moveStep[kind], "node:22", "a tag of a supported release")}, false},
			{"rule 2 waits", build("node:22", wait), EffortWaitRebuild, "Wait for a new copy of node:22", []string{waitStep}, false},
		}
		for _, tt := range tests {
			t.Run(kind+" "+tt.name, func(t *testing.T) {
				got := Build(tt.fs)
				if len(got) != 1 || got[0].Entry == nil || got[0].Entry.Entry != kind {
					t.Fatalf("things = %q, want one %s entry", ids(got), kind)
				}
				th := got[0]
				if th.Effort.Code != tt.effort || th.Action.Title != tt.title {
					t.Errorf("effort %q, title %q; want %q, %q", th.Effort.Code, th.Action.Title, tt.effort, tt.title)
				}
				if th.Effort.Label == "" {
					t.Errorf("effort %q has no label", th.Effort.Code)
				}
				if tt.steps != nil && !slices.Equal(th.Action.Steps, tt.steps) {
					t.Errorf("steps = %q, want %q", th.Action.Steps, tt.steps)
				}
				if tt.command {
					if len(th.Entry.Commands) == 0 || th.Entry.Commands[0].Command != pullEffort[kind].command {
						t.Errorf("commands = %+v, want the pull %q first", th.Entry.Commands, pullEffort[kind].command)
					}
					return
				}
				if len(th.Entry.Commands) != 0 || th.Action.Command != "" {
					t.Errorf("commands = %+v, action command %q; want none", th.Entry.Commands, th.Action.Command)
				}
			})
		}
	}

	t.Run("rule 2 on some flaws only keeps the pull", func(t *testing.T) {
		c := used("node:22", "openssl", uses[EntryContainers]("node:22"))
		got := Build([]finding.Finding{
			fnd(c, "CVE-1", feed.SeverityHigh, fix("3.0.13"), wait),
			fnd(c, "CVE-2", feed.SeverityHigh, fix("3.0.13")),
		})
		if len(got) != 1 || got[0].Effort.Code != EffortPull || len(got[0].Entry.Commands) == 0 || got[0].Entry.Commands[0].Command != "docker pull 'node:22'" {
			t.Errorf("things = %+v, want the pull with its command", got)
		}
	})
	// The unused and no_fix entries span several images, so the move is a
	// step for each image out of support, and the old step stays only for
	// the images that a pull or a fix can still help.
	unused := func(tag string) inventory.DockerUse {
		return inventory.DockerUse{Use: inventory.UseUnused, Pull: tag, Tags: []string{tag}}
	}
	const pullStep = "If you still need one, pull a new copy: docker pull <ref>"
	const waitFix = "Wait for a fix, or move these images to another base image."
	const keepNode16 = "If you still need node:16, use node:22 in its place."
	const useNode22 = "Use node:22 in place of node:16."
	sideTests := []struct {
		name   string
		fs     []finding.Finding
		entry  string
		effort string
		steps  []string
	}{
		{"an unused image out of support names the move and keeps its docker rmi",
			[]finding.Finding{fnd(used("node:16", "openssl", unused("node:16")), "CVE-1", feed.SeverityHigh, fix("3.0.13"), move("node:22"))},
			EntryUnused, EffortRemove, []string{firstStep, keepNode16}},
		{"an unused image out of support with no tag named",
			[]finding.Finding{fnd(used("node:16", "openssl", unused("node:16")), "CVE-1", feed.SeverityHigh, fix("3.0.13"), move(""))},
			EntryUnused, EffortRemove, []string{firstStep, "If you still need node:16, use a tag of a supported release in its place."}},
		{"unused images of which one is out of support keep the pull for the other",
			[]finding.Finding{
				fnd(used("node:16", "openssl", unused("node:16")), "CVE-1", feed.SeverityHigh, fix("3.0.13"), move("node:22")),
				fnd(used("redis:7", "openssl", unused("redis:7")), "CVE-2", feed.SeverityHigh, fix("3.0.13")),
			},
			EntryUnused, EffortRemove, []string{firstStep, keepNode16, pullStep}},
		{"a flaw with no fix in an image out of support names the move",
			[]finding.Finding{fnd(used("node:16", "glibc", uses[EntryContainers]("node:16")), "CVE-1", feed.SeverityHigh, noFixYet, move("node:22"))},
			EntryNoFix, EffortNoFix, []string{"In node:16.", firstStep, useNode22}},
		{"no fix across images of which one is out of support keeps the wait for the other",
			[]finding.Finding{
				fnd(used("node:16", "glibc", uses[EntryContainers]("node:16")), "CVE-1", feed.SeverityHigh, noFixYet, move("node:22")),
				fnd(used("debian:12", "glibc", uses[EntryContainers]("debian:12")), "CVE-1", feed.SeverityHigh, noFixYet),
			},
			EntryNoFix, EffortNoFix, []string{"In debian:12, node:16.", firstStep, useNode22, waitFix}},
	}
	for _, tt := range sideTests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 || got[0].Entry == nil || got[0].Entry.Entry != tt.entry || got[0].Effort.Code != tt.effort {
				t.Fatalf("things = %+v, want one %s entry with effort %s", got, tt.entry, tt.effort)
			}
			if !slices.Equal(got[0].Action.Steps, tt.steps) {
				t.Errorf("steps = %q, want %q", got[0].Action.Steps, tt.steps)
			}
			for _, c := range got[0].Entry.Commands {
				if strings.Contains(c.Command, "docker pull") {
					t.Errorf("command %q pulls a tag", c.Command)
				}
			}
			if tt.entry == EntryUnused && len(got[0].Entry.Commands) == 0 {
				t.Error("the unused entry lost its docker rmi")
			}
		})
	}
	t.Run("rule 1 wins over unknown fixes", func(t *testing.T) {
		got := Build([]finding.Finding{fnd(used("node:16", "openssl", uses[EntryContainers]("node:16")), "CVE-1", feed.SeverityHigh, unknownFix, move("node:22"))})
		if len(got) != 1 || got[0].Effort.Code != EffortMoveTag {
			t.Errorf("things = %+v, want move_tag", got)
		}
	})
	t.Run("a Compose entry with no file still reads as a sentence", func(t *testing.T) {
		u := inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:16", Compose: []inventory.ComposeRef{{Service: "cache", Image: "node:16"}}}
		got := Build([]finding.Finding{fnd(used("node:16", "openssl", u), "CVE-1", feed.SeverityHigh, fix("3.0.13"), move("node:22"))})
		if len(got) != 1 || len(got[0].Action.Steps) != 2 || strings.Contains(got[0].Action.Steps[1], "in ,") {
			t.Errorf("things = %+v, want a step with the Compose file named in words", got)
		}
	})
	t.Run("only unknown fixes check the advisory", func(t *testing.T) {
		got := Build([]finding.Finding{fnd(used("node:22", "openssl", uses[EntryContainers]("node:22")), "CVE-1", feed.SeverityHigh, unknownFix, wait)})
		if len(got) != 1 || got[0].Effort.Code != EffortCheckAdvisory || len(got[0].Entry.Commands) != 0 {
			t.Errorf("things = %+v, want check_advisory", got)
		}
	})
	t.Run("the from_tag entry of the line does not change", func(t *testing.T) {
		rebuild := func(f *finding.Finding) {
			f.Action = finding.Action{Type: finding.ActionRebuildImage, Title: "Rebuild on node:22", Steps: []string{"Change FROM node:16 to FROM node:22 in " + df + "."}}
		}
		got := Build([]finding.Finding{fnd(fromBase(df, "node:16", inventory.StageShipped), "eol:nodejs:16", feed.SeverityUnknown, eol, rebuild)})
		if len(got) != 1 || got[0].Entry.Entry != EntryFromTag || got[0].Effort.Code != EffortCodeChange || got[0].Action.Title != "Rebuild on node:22" {
			t.Errorf("things = %+v, want the from_tag entry as before", got)
		}
	})
}

// TestAComposeFileWithAnUndeclaredVolumeGetsNoCommand checks the controller
// ruling on R707: Docker refuses a Compose file whose services use a named
// volume or network that the files of the command do not declare, so such
// a file gets no command for any of its services, and a step names the file
// and what it does not declare. A project file of a base file gets the same
// check, alone.
func TestAComposeFileWithAnUndeclaredVolumeGetsNoCommand(t *testing.T) {
	const (
		df    = "/code/app/Dockerfile"
		main  = "/code/app/compose.yml"
		extra = "/code/app/compose.extra.yml"
		base  = "/code/app/docker/compose.base.yml"
	)
	build := func(c inventory.ComposeRef) inventory.DockerUse {
		f := fromLine(df, "node:22", true)
		f.Build = &c
		return inventory.DockerUse{Use: inventory.UseUsed, Pull: "node:22", Froms: []inventory.FromRef{f}}
	}
	plain := inventory.ComposeRef{Files: []string{main}, Service: "web", Context: "/code/app", Dockerfile: df}
	withBase := func(extraUndeclared []string) inventory.ComposeRef {
		return inventory.ComposeRef{
			Files: []string{base}, Service: "app", Context: "/code/app/docker", Dockerfile: df,
			Base: base, ExtendedBy: []string{extra, main}, Undeclared: []string{"volume:node_modules"},
			Users: []inventory.ComposeUser{{File: extra, Service: "worker", Undeclared: extraUndeclared}, {File: main, Service: "setup"}},
		}
	}
	withUndeclared := func(names ...string) inventory.ComposeRef {
		c := plain
		c.Undeclared = names
		return c
	}
	undeclared := withUndeclared("volume:node_modules")
	tests := []struct {
		name  string
		use   inventory.DockerUse
		want  []DockerCommand
		named []string // what one step must name; nil wants no such step
	}{
		{"a file that declares what it uses", build(plain),
			[]DockerCommand{{Folder: "/code/app", Command: "docker compose -f 'compose.yml' build --pull 'web'"}}, nil},
		{"a file with an undeclared volume", build(undeclared), nil, []string{main, "node_modules", "web"}},
		{"a base file whose project files declare it", build(withBase(nil)), []DockerCommand{
			{Folder: "/code/app", Command: "docker compose -f 'compose.extra.yml' build --pull 'worker'"},
			{Folder: "/code/app", Command: "docker compose -f 'compose.yml' build --pull 'setup'"},
		}, nil},
		{"a project file that does not declare it", build(withBase([]string{"volume:node_modules"})), nil, []string{extra, "node_modules", "worker"}},
		{"an entry that Flare cannot read", build(withUndeclared(inventory.ComposeUndeclaredUnread)), nil, []string{main, "web"}},
		// A name from the file is data: one that is not printable stays
		// out of the words.
		{"a name that is not printable", build(withUndeclared("volume:bad\x07name")), nil, []string{main, "web"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build([]finding.Finding{fnd(used("node:22", "openssl", tt.use), "CVE-1", feed.SeverityHigh, fix("3.0.13"))})
			if len(got) != 1 || got[0].Entry == nil {
				t.Fatalf("things = %q, want one entry", ids(got))
			}
			th := got[0]
			want := tt.want
			if want == nil {
				want = []DockerCommand{}
			}
			if !reflect.DeepEqual(th.Entry.Commands, want) {
				t.Errorf("commands =\n%+v\nwant\n%+v", th.Entry.Commands, want)
			}
			found := tt.named == nil
			for _, s := range th.Action.Steps {
				all := len(tt.named) > 0
				for _, n := range tt.named {
					all = all && strings.Contains(s, n)
				}
				found = found || all
			}
			if !found {
				t.Errorf("steps = %q, want one that names %q", th.Action.Steps, tt.named)
			}
			for _, s := range th.Action.Steps {
				if strings.ContainsRune(s, '\x07') {
					t.Errorf("step %q holds a character that is not printable", s)
				}
			}
		})
	}
}

// A service with no image: line builds <project>-<service>, so the rebuild of
// a container's image must name the project of that container, or it would
// rebuild the image of the default project of the file (R729).
func TestTheRebuildOfAComposeBuiltImageNamesItsProject(t *testing.T) {
	const compose = "/code/flare/docker-compose.yml"
	build := func(project string) *inventory.ComposeRef {
		return &inventory.ComposeRef{Files: []string{compose}, Service: "feed", Context: "/code/flare", Dockerfile: "/code/flare/Dockerfile", Project: project}
	}
	tests := []struct {
		name    string
		project string
		want    []DockerCommand
	}{
		{"a project", "flare-test", []DockerCommand{{Folder: "/code/flare", Command: "docker compose -p 'flare-test' -f 'docker-compose.yml' build --pull --no-cache 'feed'"}}},
		{"a project that fails the check", "Flare;x", nil},
		{"a ref with no project", "", []DockerCommand{{Folder: "/code/flare", Command: "docker compose -f 'docker-compose.yml' build --pull --no-cache 'feed'"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			use := inventory.DockerUse{Use: inventory.UseUsed, Built: true, Repo: "/code/flare", Build: build(tt.project)}
			got := Build([]finding.Finding{fnd(used("flare-feed:latest", "openssl", use), "CVE-1", feed.SeverityHigh, fix("3.0.13"))})
			if len(got) != 1 || got[0].Entry == nil {
				t.Fatalf("things = %q, want one entry", ids(got))
			}
			cmds := got[0].Entry.Commands
			if len(cmds) == 0 {
				cmds = nil
			}
			if !reflect.DeepEqual(cmds, tt.want) {
				t.Errorf("commands = %+v, want %+v", cmds, tt.want)
			}
		})
	}
}
