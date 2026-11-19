package docker

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/inventory"
)

func TestNormalizeRefDropsTheDefaultRegistry(t *testing.T) {
	tests := []struct {
		name, ref, want string
	}{
		{"a bare name gets latest", "node", "node:latest"},
		{"the Docker Hub registry and library go", "docker.io/library/node:22", "node:22"},
		{"the index host goes too", "index.docker.io/library/node:22", "node:22"},
		{"a user image on Docker Hub keeps its user", "registry-1.docker.io/someone/app", "someone/app:latest"},
		{"a registry port is not a tag", "localhost:5000/app", "localhost:5000/app:latest"},
		{"library stays off Docker Hub", "ghcr.io/library/tool:1", "ghcr.io/library/tool:1"},
		{"a digest ref keeps its digest", "docker.io/library/node:22@sha256:aaa", "node:22@sha256:aaa"},
		{"a digest with no tag gets no latest", "node@sha256:aaa", "node@sha256:aaa"},
		{"a ref with a variable stays as written", "docker.io/library/node:${V}", "docker.io/library/node:${V}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizeRef(tt.ref); got != tt.want {
				t.Errorf("NormalizeRef(%q) = %q, want %q", tt.ref, got, tt.want)
			}
		})
	}

	img := Image{ID: "sha256:img", Tags: []string{"node:22"}, Digests: []string{"node@sha256:aaa"}}
	matches := []struct {
		name string
		ref  string
		want bool
	}{
		{"a digest ref matches a RepoDigests entry of the same name", "docker.io/library/node@sha256:aaa", true},
		{"a tag and a digest match by the digest", "node:20@sha256:aaa", true},
		{"a tag written another way matches", "docker.io/library/node:22", true},
		{"another tag does not match", "node:20", false},
		{"another digest does not match", "node@sha256:bbb", false},
		{"a variable matches nothing", "node:${V}", false},
		{"an empty ref matches nothing", "", false},
	}
	for _, tt := range matches {
		t.Run(tt.name, func(t *testing.T) {
			if got := refMatches(tt.ref, img); got != tt.want {
				t.Errorf("refMatches(%q) = %v, want %v", tt.ref, got, tt.want)
			}
		})
	}
}

// The files of a repo at /code/app: its Dockerfile and its Compose file.
const (
	appDockerfile = "/code/app/Dockerfile"
	appCompose    = "/code/app/compose.yaml"
)

func dockerfileUse(path, repo string, refs ...RefUse) FileUse {
	return FileUse{Path: path, Kind: KindFileDockerfile, Repo: repo, Refs: refs}
}

func composeUse(path, repo string, refs ...RefUse) FileUse {
	return FileUse{Path: path, Kind: KindFileCompose, Repo: repo, Refs: refs}
}

func withComposeLabels(img Image) Image {
	img.ComposeLabels = true
	return img
}

func TestUseOfFindsEachKindOfUse(t *testing.T) {
	pulled := Image{ID: "sha256:node", Tags: []string{"node:22-bookworm", "node:22"}, Digests: []string{"node@sha256:aaa"}, Digest: "sha256:aaa"}
	untagged := Image{ID: "sha256:old", Digests: []string{"node@sha256:old"}, Digest: "sha256:old"}
	webBuild := RefUse{Role: RoleComposeBuild, Service: "web", Context: "/code/app", Dockerfile: appDockerfile, ComposeFiles: []string{appCompose}}
	testBuild := RefUse{Role: RoleComposeBuild, Service: "test", Context: "/code/app", Dockerfile: appDockerfile, Target: "test", ComposeFiles: []string{appCompose}}
	tests := []struct {
		name       string
		image      Image
		containers []Container
		files      []FileUse
		complete   bool
		want       inventory.DockerUse
	}{
		{
			name:  "a running container",
			image: pulled,
			containers: []Container{
				{Name: "web", State: "running", ImageRef: "node:22", ImageID: pulled.ID, Project: "app", WorkingDir: "/code/app", ConfigFiles: "/code/app/compose.yaml,/code/app/compose.override.yaml", Ports: []Port{{IP: "0.0.0.0", PublicPort: 8080}}},
				{Name: "a-worker", State: "exited", ImageRef: "node:22", ImageID: pulled.ID},
			},
			complete: true,
			want: inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{
				{Name: "web", State: "running", Folder: "/code/app", Project: "app", ConfigFiles: []string{"/code/app/compose.yaml", "/code/app/compose.override.yaml"}, Exposed: true},
				{Name: "a-worker", State: "exited"},
			}},
		},
		{
			// A container inherits every LABEL of its image, so an image
			// can carry Compose labels that name another folder. They are
			// trusted only when the image names no Compose folder or files
			// of its own (anti-goal 1).
			name:  "a container whose image names a Compose folder has no Compose folder",
			image: withComposeLabels(pulled),
			containers: []Container{
				{Name: "web", State: "running", ImageRef: "node:22", ImageID: pulled.ID, Project: "other", WorkingDir: "/code/other", ConfigFiles: "/code/other/compose.yaml"},
			},
			complete: true,
			want:     inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{{Name: "web", State: "running"}}},
		},
		{
			// The tag went to a newer pull, but the stopped container still
			// holds the old image, so docker rmi would fail on it.
			name:       "an exited container of an image that lost its tag",
			image:      untagged,
			containers: []Container{{Name: "old", State: "exited", ImageRef: "node:22", ImageID: untagged.ID}},
			complete:   true,
			want:       inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{{Name: "old", State: "exited"}}},
		},
		{
			// A tag can move to another image; the container keeps the
			// image it was made from, so only the image ID counts.
			name:       "a container of another image with the same ref is no use",
			image:      pulled,
			containers: []Container{{Name: "web", State: "running", ImageRef: "node:22", ImageID: "sha256:other"}},
			complete:   true,
			want:       inventory.DockerUse{Use: inventory.UseUnused},
		},
		{
			name:     "a Compose image line",
			image:    pulled,
			files:    []FileUse{composeUse(appCompose, "/code/app", RefUse{Ref: "docker.io/library/node:22", Role: RoleComposeImage, Service: "db", ComposeFiles: []string{appCompose}})},
			complete: true,
			want: inventory.DockerUse{Use: inventory.UseUsed, Compose: []inventory.ComposeRef{
				{Files: []string{appCompose}, Service: "db", Image: "docker.io/library/node:22"},
			}},
		},
		{
			// With -f, Compose reads no override file by itself, so every
			// file of the service must reach the command, in merge order.
			name:     "a Compose image line keeps every file of its service",
			image:    pulled,
			files:    []FileUse{composeUse(appCompose, "/code/app", RefUse{Ref: "node:22", Role: RoleComposeImage, Service: "db", ComposeFiles: []string{appCompose, "/code/app/compose.override.yaml"}})},
			complete: true,
			want: inventory.DockerUse{Use: inventory.UseUsed, Compose: []inventory.ComposeRef{
				{Files: []string{appCompose, "/code/app/compose.override.yaml"}, Service: "db", Image: "node:22"},
			}},
		},
		{
			name:  "a shipped FROM by a second tag",
			image: pulled,
			files: []FileUse{dockerfileUse(appDockerfile, "/code/app",
				RefUse{Ref: "node:22-bookworm", Role: RoleShipped},
				RefUse{Ref: "node:22-bookworm", Role: RoleBuildStage},
			)},
			complete: true,
			want: inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{
				{Dockerfile: appDockerfile, Repo: "/code/app", Ref: "node:22-bookworm", Shipped: true},
			}},
		},
		{
			name:     "a FROM by digest",
			image:    pulled,
			files:    []FileUse{dockerfileUse(appDockerfile, "/code/app", RefUse{Ref: "node@sha256:aaa", Role: RoleShipped})},
			complete: true,
			want: inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{
				{Dockerfile: appDockerfile, Repo: "/code/app", Ref: "node@sha256:aaa", Shipped: true},
			}},
		},
		{
			// The build of a service with no image: line is found by its
			// Dockerfile path, and the service with no target builds the
			// last stage, which the rebuild must refresh.
			name:  "a FROM line of a Dockerfile that Compose builds names the service",
			image: pulled,
			files: []FileUse{
				composeUse(appCompose, "/code/app", testBuild, webBuild),
				dockerfileUse(appDockerfile, "/code/app", RefUse{Ref: "node:22", Role: RoleShipped}),
			},
			complete: true,
			want: inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{
				{Dockerfile: appDockerfile, Repo: "/code/app", Ref: "node:22", Shipped: true, Build: &inventory.ComposeRef{
					Files: []string{appCompose}, Service: "web", Context: "/code/app", Dockerfile: appDockerfile,
				}},
			}},
		},
		{
			name:     "only a build stage",
			image:    pulled,
			files:    []FileUse{dockerfileUse(appDockerfile, "/code/app", RefUse{Ref: "node:22", Role: RoleBuildStage})},
			complete: true,
			want: inventory.DockerUse{Use: inventory.UseBuildStage, Froms: []inventory.FromRef{
				{Dockerfile: appDockerfile, Repo: "/code/app", Ref: "node:22"},
			}},
		},
		{
			name:     "only a build stage but the files are not complete gives used",
			image:    pulled,
			files:    []FileUse{dockerfileUse(appDockerfile, "/code/app", RefUse{Ref: "node:22", Role: RoleBuildStage})},
			complete: false,
			want: inventory.DockerUse{Use: inventory.UseUsed, Froms: []inventory.FromRef{
				{Dockerfile: appDockerfile, Repo: "/code/app", Ref: "node:22"},
			}},
		},
		{
			name:     "nothing uses it",
			image:    pulled,
			files:    []FileUse{dockerfileUse(appDockerfile, "/code/app", RefUse{Ref: "node:20", Role: RoleShipped})},
			complete: true,
			want:     inventory.DockerUse{Use: inventory.UseUnused},
		},
		{
			name:     "nothing uses it but the files are not complete gives used",
			image:    pulled,
			complete: false,
			want:     inventory.DockerUse{Use: inventory.UseUsed},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uses, _ := UseOf(UseInput{Images: []Image{tt.image}, Containers: tt.containers, Files: tt.files, FilesComplete: tt.complete})
			got, ok := uses[tt.image.ID]
			if !ok {
				t.Fatalf("no use for image %s: %+v", tt.image.ID, uses)
			}
			got = inventory.DockerUse{Use: got.Use, Containers: got.Containers, Froms: got.Froms, Compose: got.Compose}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("use:\n got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestUseOfLinksABuiltImageOnlyOnEvidence(t *testing.T) {
	built := Image{ID: "sha256:app", Tags: []string{"app:dev"}}
	pages := map[string]string{
		"/code/app":   "https://github.com/owner/app",
		"/code/other": "https://github.com/owner/other",
	}
	page := func(repo string) string { return pages[repo] }
	appBuild := RefUse{Ref: "app:dev", Role: RoleComposeImage, Service: "web", Context: "/code/app", Dockerfile: appDockerfile, Target: "final", ComposeFiles: []string{appCompose}}
	appFiles := []FileUse{dockerfileUse(appDockerfile, "/code/app", RefUse{Ref: "alpine:3.21", Role: RoleShipped})}
	buildOnlyWeb := []FileUse{composeUse(appCompose, "/code/app", RefUse{Role: RoleComposeBuild, Service: "web", Context: "/code/app", Dockerfile: appDockerfile, ComposeFiles: []string{appCompose}})}
	withSource := func(img Image, source string) Image {
		img.Source = source
		return img
	}
	tests := []struct {
		name      string
		image     Image
		files     []FileUse
		page      func(string) string
		wantRepo  string
		wantBuild *inventory.ComposeRef
		// wantUse is checked when it is set.
		wantUse string
	}{
		{
			name:     "Compose image and build",
			image:    built,
			files:    []FileUse{composeUse(appCompose, "/code/app", appBuild)},
			wantRepo: "/code/app",
			wantBuild: &inventory.ComposeRef{
				Files: []string{appCompose}, Service: "web", Image: "app:dev", Context: "/code/app", Dockerfile: appDockerfile, Target: "final",
			},
		},
		{
			// An image: line with no build: names an image that is pulled,
			// not built here, so it proves no repo.
			name:  "a Compose image line with no build",
			image: built,
			files: []FileUse{composeUse(appCompose, "/code/app", RefUse{Ref: "app:dev", Role: RoleComposeImage, Service: "web", ComposeFiles: []string{appCompose}})},
		},
		{
			// Two repos say they build the tag: which one built the image
			// on this Mac is not proven.
			name:  "two repos that build the same tag give no repo",
			image: built,
			files: []FileUse{
				composeUse(appCompose, "/code/app", appBuild),
				composeUse("/code/other/compose.yaml", "/code/other", RefUse{Ref: "app:dev", Role: RoleComposeImage, Service: "web", Context: "/code/other", Dockerfile: "/code/other/Dockerfile", ComposeFiles: []string{"/code/other/compose.yaml"}}),
			},
		},
		{
			// Two projects with no Git folder under one chosen folder share
			// the chosen folder as their repo, but not their build.
			name:  "two folders of one repo that build the same tag give no repo",
			image: built,
			files: []FileUse{
				composeUse("/code/a/compose.yaml", "/code", RefUse{Ref: "app:dev", Role: RoleComposeImage, Service: "web", Context: "/code/a", Dockerfile: "/code/a/Dockerfile", ComposeFiles: []string{"/code/a/compose.yaml"}}),
				composeUse("/code/b/compose.yaml", "/code", RefUse{Ref: "app:dev", Role: RoleComposeImage, Service: "web", Context: "/code/b", Dockerfile: "/code/b/Dockerfile", ComposeFiles: []string{"/code/b/compose.yaml"}}),
			},
		},
		{
			// A worker service often names the image that web builds, with
			// the same build: it is one build.
			name:  "two services of one Compose file with one build link the image",
			image: built,
			files: []FileUse{composeUse(appCompose, "/code/app",
				RefUse{Ref: "app:dev", Role: RoleComposeImage, Service: "worker", Context: "/code/app", Dockerfile: appDockerfile, Target: "final", ComposeFiles: []string{appCompose}},
				appBuild,
			)},
			wantRepo: "/code/app",
			wantBuild: &inventory.ComposeRef{
				Files: []string{appCompose}, Service: "web", Image: "app:dev", Context: "/code/app", Dockerfile: appDockerfile, Target: "final",
			},
		},
		{
			name:     "a source label that matches a found repo",
			image:    withSource(built, "https://github.com/owner/app.git"),
			files:    appFiles,
			page:     page,
			wantRepo: "/code/app",
		},
		{
			name:  "a source label on a pulled image is ignored",
			image: withSource(Image{ID: "sha256:app", Tags: []string{"app:dev"}, Digests: []string{"app@sha256:aaa"}, Digest: "sha256:aaa"}, "https://github.com/owner/app"),
			files: appFiles,
			page:  page,
		},
		{
			name:  "a label that matches no repo",
			image: withSource(built, "https://github.com/owner/nothing"),
			files: appFiles,
			page:  page,
		},
		{
			// Two clones of one GitHub repo: the label cannot say which
			// folder built the image.
			name:  "a label that matches two clones gives no repo",
			image: withSource(built, "https://github.com/owner/app"),
			files: append(slices.Clone(appFiles), dockerfileUse("/code/clone/Dockerfile", "/code/clone", RefUse{Ref: "alpine:3.21", Role: RoleShipped})),
			page: func(repo string) string {
				if repo == "/code/clone" {
					return "https://github.com/owner/app"
				}
				return pages[repo]
			},
		},
		{
			// Compose names the image of such a service <project>-<service>.
			// docker compose up runs it again, so the name makes it used,
			// but a guessed name proves no repo (R561).
			name:    "Compose build with no image line",
			image:   Image{ID: "sha256:app", Tags: []string{"app-web:latest"}},
			files:   buildOnlyWeb,
			page:    page,
			wantUse: inventory.UseUsed,
		},
		{
			name:    "a Compose version 1 name with another tag is used too",
			image:   Image{ID: "sha256:app", Tags: []string{"registry.local/app_web:dev"}},
			files:   buildOnlyWeb,
			wantUse: inventory.UseUsed,
		},
		{
			name:    "a tag that does not end in the service stays unused",
			image:   Image{ID: "sha256:app", Tags: []string{"webapp:latest", "app-web2:latest"}},
			files:   buildOnlyWeb,
			wantUse: inventory.UseUnused,
		},
		{
			name:  "a source label with shell text leaves no text in the use",
			image: withSource(built, "https://github.com/owner/app'; rm -rf ~ #"),
			files: appFiles,
			page:  page,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uses, nc := UseOf(UseInput{Images: []Image{tt.image}, Files: tt.files, FilesComplete: true, RepoPage: tt.page})
			got := uses[tt.image.ID]
			if tt.wantUse != "" && got.Use != tt.wantUse {
				t.Errorf("use = %q, want %q", got.Use, tt.wantUse)
			}
			if got.Repo != tt.wantRepo {
				t.Errorf("repo = %q, want %q", got.Repo, tt.wantRepo)
			}
			if !reflect.DeepEqual(got.Build, tt.wantBuild) {
				t.Errorf("build = %+v, want %+v", got.Build, tt.wantBuild)
			}
			// The label is compared, never copied: no part of it reaches the
			// use or the not checked list.
			body, err := json.Marshal(struct {
				Uses       map[string]inventory.DockerUse
				NotChecked []inventory.NotChecked
			}{uses, nc})
			if err != nil {
				t.Fatal(err)
			}
			if src := tt.image.Source; src != "" {
				_, path, _ := strings.Cut(strings.TrimPrefix(src, "https://"), "/")
				for _, part := range []string{src, path, "github.com"} {
					if strings.Contains(string(body), part) {
						t.Errorf("the label text %q reached the result: %s", part, body)
					}
				}
			}
		})
	}
}

// TestAFromLineTakesTheComposeBuildOfItsStage checks which Compose service
// rebuilds a FROM line: build --pull of a service refreshes only the stages
// that its target needs, so a service whose target names another stage
// would rebuild the wrong thing (spec 2, anti-goal 1).
func TestAFromLineTakesTheComposeBuildOfItsStage(t *testing.T) {
	pulled := Image{ID: "sha256:node", Tags: []string{"node:22"}, Digests: []string{"node@sha256:aaa"}, Digest: "sha256:aaa"}
	build := func(service, target string) RefUse {
		return RefUse{Role: RoleComposeBuild, Service: service, Context: "/code/app", Dockerfile: appDockerfile, Target: target, ComposeFiles: []string{appCompose}}
	}
	tests := []struct {
		name        string
		stages      []string
		builds      []RefUse
		wantService string
	}{
		// An unnamed stage is named by its index, which no target can name.
		{"a stage with no name is its index", []string{"2"}, []RefUse{build("web", ""), build("two", "2")}, "web"},
		{"the service whose target names the stage", []string{"deps"}, []RefUse{build("web", ""), build("deps", "deps")}, "deps"},
		{"a target is compared as Docker does, with no case", []string{"Deps"}, []RefUse{build("web", ""), build("deps", "deps")}, "deps"},
		{"else the service with no target", []string{"deps"}, []RefUse{build("test", "test"), build("web", "")}, "web"},
		{"a line with no stage name takes the service with no target", nil, []RefUse{build("test", "test"), build("web", "")}, "web"},
		{"only a target of another stage gives no build", []string{"deps"}, []RefUse{build("test", "test")}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := []FileUse{
				composeUse(appCompose, "/code/app", tt.builds...),
				dockerfileUse(appDockerfile, "/code/app", RefUse{Ref: "node:22", Role: RoleShipped, Stages: tt.stages}),
			}
			uses, _ := UseOf(UseInput{Images: []Image{pulled}, Files: files, FilesComplete: true})
			froms := uses[pulled.ID].Froms
			if len(froms) != 1 {
				t.Fatalf("froms = %+v, want one", froms)
			}
			got := ""
			if froms[0].Build != nil {
				got = froms[0].Build.Service
			}
			if got != tt.wantService {
				t.Errorf("build service = %q, want %q", got, tt.wantService)
			}
			// The line keeps its first stage, the stage part of the ID of
			// its entry, and no stage when its lines have none.
			wantStage := ""
			if len(tt.stages) > 0 {
				wantStage = tt.stages[0]
			}
			if froms[0].Stage != wantStage {
				t.Errorf("stage = %q, want %q", froms[0].Stage, wantStage)
			}
		})
	}
}

func TestThePullRefIsOneThatAContainerOrARegistryNames(t *testing.T) {
	pulled := Image{ID: "sha256:node", Tags: []string{"node:latest", "alias:1", "node:22"}, Digests: []string{"docker.io/library/node@sha256:aaa"}, Digest: "sha256:aaa"}
	tests := []struct {
		name       string
		image      Image
		containers []Container
		want       string
	}{
		{
			name:       "the container's ref",
			image:      pulled,
			containers: []Container{{Name: "web", State: "running", ImageRef: "node:latest", ImageID: pulled.ID}},
			want:       "node:latest",
		},
		{
			name:       "the container's ref written another way gives the tag",
			image:      pulled,
			containers: []Container{{Name: "web", State: "exited", ImageRef: "docker.io/library/node:latest", ImageID: pulled.ID}},
			want:       "node:latest",
		},
		{
			// A container started from the image ID names no registry.
			name:       "a container started by ID falls back to a digest name",
			image:      pulled,
			containers: []Container{{Name: "web", State: "running", ImageRef: "sha256:node", ImageID: pulled.ID}},
			want:       "node:22",
		},
		{
			name:  "a digest name",
			image: pulled,
			want:  "node:22",
		},
		{
			// docker pull me/web:1 would fetch another image from Docker
			// Hub and move the local tag to it.
			name:       "a container started from a local alias gives the digest name",
			image:      Image{ID: "sha256:node", Tags: []string{"me/web:1", "node:22"}, Digests: []string{"node@sha256:aaa"}, Digest: "sha256:aaa"},
			containers: []Container{{Name: "web", State: "running", ImageRef: "me/web:1", ImageID: "sha256:node"}},
			want:       "node:22",
		},
		{
			name:       "only a local alias gives none",
			image:      Image{ID: "sha256:node", Tags: []string{"alias:1"}, Digests: []string{"node@sha256:aaa"}, Digest: "sha256:aaa"},
			containers: []Container{{Name: "web", State: "running", ImageRef: "alias:1", ImageID: "sha256:node"}},
			want:       "",
		},
		{
			// A built image came from no registry (R562: never docker pull).
			name:       "a built image gives none",
			image:      Image{ID: "sha256:app", Tags: []string{"app:dev"}},
			containers: []Container{{Name: "web", State: "running", ImageRef: "app:dev", ImageID: "sha256:app"}},
			want:       "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uses, _ := UseOf(UseInput{Images: []Image{tt.image}, Containers: tt.containers, FilesComplete: true})
			if got := uses[tt.image.ID].Pull; got != tt.want {
				t.Errorf("pull = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUseOfGivesThePullTagItsReleaseAndTagTime(t *testing.T) {
	at := time.Date(2026, 11, 16, 9, 30, 0, 0, time.UTC)
	pullable := func(tag, digestName string) Image {
		return Image{ID: "sha256:img", Tags: []string{tag}, Digests: []string{digestName + "@sha256:aaa"}, Digest: "sha256:aaa", LastTagTime: at}
	}
	tests := []struct {
		name        string
		image       Image
		wantRelease *inventory.BaseImageInfo
		wantTagged  bool
	}{
		{"an official tag of a cycle", pullable("golang:1.25", "golang"),
			&inventory.BaseImageInfo{Product: "go", Cycle: "1.25", Ref: "golang:1.25"}, true},
		{"a flavour is kept", pullable("node:16-alpine", "node"),
			&inventory.BaseImageInfo{Product: "nodejs", Cycle: "16", Variant: "-alpine", Ref: "node:16-alpine"}, true},
		{"a full Docker Hub name", pullable("docker.io/library/node:16", "docker.io/library/node"),
			&inventory.BaseImageInfo{Product: "nodejs", Cycle: "16", Ref: "docker.io/library/node:16"}, true},
		{"a release name at the end of a tag", pullable("postgres:16-bookworm", "postgres"),
			&inventory.BaseImageInfo{Product: "debian", Cycle: "12", CycleIn: inventory.CycleInCodename, Ref: "postgres:16-bookworm"}, true},
		{"a tag of no release keeps its time", pullable("worker:1", "worker"), nil, true},
		{"a built image has neither", Image{ID: "sha256:img", Tags: []string{"golang:1.25"}, LastTagTime: at}, nil, false},
		{"a local alias that is not pullable has neither", Image{ID: "sha256:img", Tags: []string{"me/web:1"}, Digests: []string{"node@sha256:aaa"}, Digest: "sha256:aaa", LastTagTime: at}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uses, _ := UseOf(UseInput{Images: []Image{tt.image}, FilesComplete: true})
			u := uses[tt.image.ID]
			if !reflect.DeepEqual(u.Release, tt.wantRelease) {
				t.Errorf("release = %+v, want %+v", u.Release, tt.wantRelease)
			}
			if tt.wantTagged != u.TaggedAt.Equal(at) || (!tt.wantTagged && !u.TaggedAt.IsZero()) {
				t.Errorf("tagged_at = %v, want set = %v", u.TaggedAt, tt.wantTagged)
			}
		})
	}
}

func TestUseOfListsAFromLineWhoseImageIsNotPulled(t *testing.T) {
	images := []Image{{ID: "sha256:node", Tags: []string{"node:22"}, Digests: []string{"node@sha256:aaa"}, Digest: "sha256:aaa"}}
	files := []FileUse{
		composeUse(appCompose, "/code/app", RefUse{Ref: "redis:7", Role: RoleComposeImage, Service: "cache", ComposeFiles: []string{appCompose}}),
		dockerfileUse(appDockerfile, "/code/app",
			RefUse{Ref: "golang:1.25-alpine", Role: RoleBuildStage},
			RefUse{Ref: "alpine:3.21", Role: RoleShipped},
			RefUse{Ref: "alpine:3.21", Role: RoleBuildStage},
			RefUse{Ref: "node:${V}", Role: RoleShipped},
			// The scan lists a FROM with no tag as no_tag already.
			RefUse{Ref: "node", Role: RoleBuildStage},
			// A distroless name holds its release, so the scan reads it
			// with no tag and only this list says that it is not pulled.
			RefUse{Ref: "gcr.io/distroless/static-debian12", Role: RoleShipped},
			RefUse{Ref: "docker.io/library/node:22", Role: RoleShipped},
		),
		dockerfileUse("/code/api/Dockerfile", "/code/api", RefUse{Ref: "alpine:3.21", Role: RoleShipped}),
	}
	_, nc := UseOf(UseInput{Images: images, Files: files})
	want := []inventory.NotChecked{
		{Kind: inventory.KindBaseImage, Name: "alpine:3.21", Location: "/code/api/Dockerfile", Reason: inventory.ReasonImageNotPulled},
		{Kind: inventory.KindBaseImage, Name: "alpine:3.21", Location: appDockerfile, Reason: inventory.ReasonImageNotPulled},
		{Kind: inventory.KindBaseImage, Name: "gcr.io/distroless/static-debian12", Location: appDockerfile, Reason: inventory.ReasonImageNotPulled},
		{Kind: inventory.KindBaseImage, Name: "golang:1.25-alpine", Location: appDockerfile, Reason: inventory.ReasonImageNotPulled},
	}
	if !reflect.DeepEqual(nc, want) {
		t.Errorf("not checked:\n got %+v\nwant %+v", nc, want)
	}
}

// The shape of a Mac with the containerd image store: a local Compose build
// has a RepoDigest of its own name, and only Identity says that it was built.
func TestUseOfReadsALocalBuildOfAContainerdStoreAsBuilt(t *testing.T) {
	const compose = "/code/flare/docker-compose.yml"
	built := Image{
		ID: "sha256:feed", Tags: []string{"flare-feed:latest"}, Digests: []string{"flare-feed@sha256:9ad5"}, Digest: "sha256:9ad5",
		BuiltHere: true, ComposeProject: "flare", ComposeService: "feed",
	}
	ct := Container{
		Name: "flare-feed-1", State: "running", ImageRef: "flare-feed", ImageID: built.ID,
		Project: "flare", WorkingDir: "/code/flare", ConfigFiles: compose,
	}
	files := []FileUse{composeUse(compose, "/code/flare",
		RefUse{Role: RoleComposeBuild, Service: "feed", Context: "/code/flare", Dockerfile: "/code/flare/Dockerfile", ComposeFiles: []string{compose}},
		RefUse{Role: RoleComposeBuild, Service: "pipeline", Context: "/code/flare", Dockerfile: "/code/flare/Dockerfile", ComposeFiles: []string{compose}},
	)}
	uses, _ := UseOf(UseInput{Images: []Image{built}, Containers: []Container{ct}, Files: files, FilesComplete: true})
	u := uses[built.ID]
	if !u.Built || u.Pull != "" {
		t.Errorf("built = %v, pull = %q; want a built image with no pull ref", u.Built, u.Pull)
	}
	if u.Repo != "/code/flare" || u.Build == nil || u.Build.Service != "feed" || u.Build.Project != "flare" {
		t.Errorf("repo = %q, build = %+v; want the repo of the file and the service feed", u.Repo, u.Build)
	}
}

func TestUseOfLinksABuiltImageByItsComposeLabelsOnlyOnProof(t *testing.T) {
	const compose, other = "/code/flare/docker-compose.yml", "/code/flare/docker-compose.override.yml"
	built := Image{ID: "sha256:feed", Tags: []string{"flare-feed:latest"}, BuiltHere: true, ComposeProject: "flare", ComposeService: "feed"}
	ct := func(files string) Container {
		return Container{Name: "flare-feed-1", State: "running", ImageRef: "flare-feed", ImageID: built.ID, Project: "flare", WorkingDir: "/code/flare", ConfigFiles: files}
	}
	build := func(path, service string) FileUse {
		return composeUse(path, "/code/flare", RefUse{Role: RoleComposeBuild, Service: service, Context: "/code/flare", Dockerfile: "/code/flare/Dockerfile", ComposeFiles: []string{path}})
	}
	tests := []struct {
		name       string
		image      Image
		containers []Container
		files      []FileUse
		want       bool
	}{
		{"one file of the container with the service", built, []Container{ct(compose)}, []FileUse{build(compose, "feed")}, true},
		{"a file that the container does not name", built, []Container{ct(other)}, []FileUse{build(compose, "feed")}, false},
		{"no service of that name", built, []Container{ct(compose)}, []FileUse{build(compose, "web")}, false},
		{"two files that build the service", built, []Container{ct(compose + "," + other)}, []FileUse{build(compose, "feed"), build(other, "feed")}, false},
		{"no container", built, nil, []FileUse{build(compose, "feed")}, false},
		{"a tag that is not project-service", Image{ID: built.ID, Tags: []string{"flare-base:latest"}, BuiltHere: true, ComposeProject: "flare", ComposeService: "feed"}, []Container{ct(compose)}, []FileUse{build(compose, "feed")}, false},
		{"the project of a container that is not the name of the file", Image{ID: built.ID, Tags: []string{"flare-test-feed:latest"}, BuiltHere: true, ComposeProject: "flare-test", ComposeService: "feed"}, []Container{func() Container { c := ct(compose); c.Project = "flare-test"; return c }()}, []FileUse{build(compose, "feed")}, true},
		{"another project", Image{ID: built.ID, Tags: built.Tags, BuiltHere: true, ComposeProject: "else", ComposeService: "feed"}, []Container{ct(compose)}, []FileUse{build(compose, "feed")}, false},
		{"labels of the image itself make the container untrusted", withComposeLabels(built), []Container{ct(compose)}, []FileUse{build(compose, "feed")}, false},
		{"a worktree file", built, []Container{ct(compose)}, []FileUse{func() FileUse { f := build(compose, "feed"); f.Worktree = true; return f }()}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uses, _ := UseOf(UseInput{Images: []Image{tt.image}, Containers: tt.containers, Files: tt.files, FilesComplete: true})
			u := uses[tt.image.ID]
			if !u.Built {
				t.Fatal("the image is built")
			}
			if linked := u.Build != nil && u.Repo != ""; linked != tt.want {
				t.Errorf("linked = %v, want %v (repo %q, build %+v)", linked, tt.want, u.Repo, u.Build)
			}
			if tt.want && u.Build != nil && (u.Build.Service != "feed" || u.Build.Project != tt.image.ComposeProject) {
				t.Errorf("service = %q, project = %q, want feed of the project of the image", u.Build.Service, u.Build.Project)
			}
		})
	}
}

func TestThePullRefOfAnImageWithRecordedPullsIsOneOfThem(t *testing.T) {
	tests := []struct {
		name  string
		image Image
		want  string
	}{
		{"a pulled tag", Image{ID: "sha256:n", Tags: []string{"node:22"}, Digests: []string{"node@sha256:a"}, Digest: "sha256:a", PulledFrom: []string{"node"}}, "node:22"},
		// A containerd store gives a local alias a digest of its own name.
		{"a local alias with a digest of its own name", Image{ID: "sha256:n", Tags: []string{"me/web:1", "node:22"}, Digests: []string{"me/web@sha256:a", "node@sha256:a"}, Digest: "sha256:a", PulledFrom: []string{"node"}}, "node:22"},
		{"only a local alias", Image{ID: "sha256:n", Tags: []string{"me/web:1"}, Digests: []string{"me/web@sha256:a"}, Digest: "sha256:a", PulledFrom: []string{"node"}}, ""},
		{"no record keeps the digest rule", Image{ID: "sha256:n", Tags: []string{"me/web:1"}, Digests: []string{"me/web@sha256:a"}, Digest: "sha256:a"}, "me/web:1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uses, _ := UseOf(UseInput{Images: []Image{tt.image}, FilesComplete: true})
			if got := uses[tt.image.ID].Pull; got != tt.want {
				t.Errorf("pull = %q, want %q", got, tt.want)
			}
		})
	}
}

// A repo that the source label gave has no service, so the Compose labels
// may add one, but never for another repo.
func TestUseOfAddsTheServiceOfTheComposeLabelsToTheRepoOfTheSourceLabel(t *testing.T) {
	const compose = "/code/flare/docker-compose.yml"
	img := Image{ID: "sha256:feed", Tags: []string{"flare-feed:latest"}, BuiltHere: true, ComposeProject: "flare", ComposeService: "feed", Source: "https://github.com/o/flare"}
	ct := Container{Name: "flare-feed-1", State: "running", ImageID: img.ID, Project: "flare", WorkingDir: "/code/flare", ConfigFiles: compose}
	files := func(repo string) []FileUse {
		return []FileUse{composeUse(compose, repo, RefUse{Role: RoleComposeBuild, Service: "feed", Context: "/code/flare", Dockerfile: "/code/flare/Dockerfile", ComposeFiles: []string{compose}})}
	}
	for _, tt := range []struct {
		name, page string
		wantBuild  bool
	}{
		{"the same repo", "https://github.com/o/flare", true},
		{"another repo", "https://github.com/o/other", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// The label names /code/flare in the first case only.
			in := UseInput{Images: []Image{img}, Containers: []Container{ct}, Files: files("/code/flare"), FilesComplete: true,
				RepoPage: func(string) string { return tt.page }}
			if !tt.wantBuild {
				in.Files = files("/code/flare")
				in.Files = append(in.Files, dockerfileUse("/code/other/Dockerfile", "/code/other"))
				in.RepoPage = func(r string) string {
					if r == "/code/other" {
						return "https://github.com/o/flare"
					}
					return ""
				}
			}
			uses, _ := UseOf(in)
			got := uses[img.ID]
			if (got.Build != nil) != tt.wantBuild {
				t.Errorf("build = %+v, want set = %v (repo %q)", got.Build, tt.wantBuild, got.Repo)
			}
		})
	}
}

// TestAStoredServiceThatListsAFileTwiceGivesItOnce checks the rows that a
// build before the fix stored for nested chosen folders: their list of
// Compose files can hold a file twice, and the command must still name it
// after one -f only.
func TestAStoredServiceThatListsAFileTwiceGivesItOnce(t *testing.T) {
	file := "/work/proj/docker-compose.yml"
	ref := composeRef(FileUse{Path: file}, RefUse{Service: "pipeline", ComposeFiles: []string{file, file}}, fileFacts{})
	if len(ref.Files) != 1 || ref.Files[0] != file {
		t.Errorf("files = %v, want %s once", ref.Files, file)
	}
}
