package docker

import (
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

// TestParseComposeReadsExtends checks the forms of extends (ruling R707):
// only a map with a file names another file, and a shape that Flare does
// not read is kept as unread and is no error, so the file keeps its other
// uses.
func TestParseComposeReadsExtends(t *testing.T) {
	tests := []struct {
		name    string
		extends string
		want    ComposeService
	}{
		{"a service of the same file", "app", ComposeService{Name: "w", Extends: true, ExtendsService: "app"}},
		{"a map with a file", "{file: docker/compose.base.yml, service: app}",
			ComposeService{Name: "w", Extends: true, ExtendsFile: "docker/compose.base.yml", ExtendsService: "app"}},
		{"a map with no file", "{service: app}", ComposeService{Name: "w", Extends: true, ExtendsService: "app"}},
		{"a list", "[app]", ComposeService{Name: "w", Extends: true, ExtendsUnread: true}},
		{"a file of another shape", "{file: [a], service: app}", ComposeService{Name: "w", Extends: true, ExtendsUnread: true}},
		{"null", "null", ComposeService{Name: "w"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseCompose(strings.NewReader("services:\n  w:\n    extends: " + tt.extends + "\n"))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || !reflect.DeepEqual(got[0], tt.want) {
				t.Errorf("ParseCompose = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestABaseFileOfExtendsGivesTheBuildToItsProjectServices is the defect of
// 2026-11-16 (ruling R707): a Compose file that another Compose file reaches
// through extends: file: is a base file, which Docker can refuse as a
// project of its own. The build of its service carries the project services
// that extend it, one for each project file, the first in file order.
func TestABaseFileOfExtendsGivesTheBuildToItsProjectServices(t *testing.T) {
	const (
		base       = "services:\n  app:\n    build:\n      context: .\n    volumes:\n      - node_modules:/app/node_modules\n  other:\n    image: other:1\n    volumes:\n      - cache:/cache\n"
		extendsApp = "    extends:\n      file: docker/compose.base.yml\n      service: app\n"
		declares   = "volumes:\n  node_modules:\n"
	)
	tests := []struct {
		name  string
		files map[string]string
		// want holds the base fields of the build, with paths relative to
		// the root.
		want inventory.ComposeRef
	}{
		{"two project files, the first service of each in file order",
			map[string]string{
				"compose.yml":       "services:\n  setup:\n" + extendsApp + "  api:\n" + extendsApp + declares,
				"compose.extra.yml": "services:\n  worker:\n" + extendsApp + declares,
			},
			inventory.ComposeRef{
				Base: "docker/compose.base.yml", ExtendedBy: []string{"compose.extra.yml", "compose.yml"},
				Users: []inventory.ComposeUser{{File: "compose.extra.yml", Service: "worker"}, {File: "compose.yml", Service: "setup"}},
			}},
		// The mark is per service (controller ruling on R707): a service
		// that no file extends keeps the command of its own file.
		{"a service of the file that no file extends keeps its own build",
			map[string]string{"compose.yml": "services:\n  setup:\n    extends:\n      file: docker/compose.base.yml\n      service: other\n"},
			inventory.ComposeRef{}},
		{"an extends whose service Flare cannot read marks every service of the file",
			map[string]string{"compose.yml": "services:\n  setup:\n    extends:\n      file: docker/compose.base.yml\n      service: ${SERVICE}\n"},
			inventory.ComposeRef{Base: "docker/compose.base.yml", ExtendedBy: []string{"compose.yml"}}},
		{"a project file that reaches the base through another base file",
			map[string]string{
				"compose.yml":            "services:\n  setup:\n    extends:\n      file: docker/compose.mid.yml\n      service: mid\n" + declares,
				"docker/compose.mid.yml": "services:\n  mid:\n    extends:\n      file: compose.base.yml\n      service: app\n",
			},
			inventory.ComposeRef{
				Base: "docker/compose.base.yml", ExtendedBy: []string{"docker/compose.mid.yml"},
				Users: []inventory.ComposeUser{{File: "compose.yml", Service: "setup"}},
			}},
		// A project file is checked with the named volumes of the service
		// that it extends, through every file of the chain (controller
		// ruling on R707): Docker refuses it when it does not declare them.
		{"a project file that does not declare the volume of the base service",
			map[string]string{"compose.yml": "services:\n  setup:\n" + extendsApp},
			inventory.ComposeRef{
				Base: "docker/compose.base.yml", ExtendedBy: []string{"compose.yml"},
				Users: []inventory.ComposeUser{{File: "compose.yml", Service: "setup", Undeclared: []string{"volume:node_modules"}}},
			}},
		{"a project file that does not declare the volume of its other extends",
			map[string]string{"compose.yml": "services:\n  setup:\n" + extendsApp + "  helper:\n    extends:\n      file: docker/compose.base.yml\n      service: other\n" + declares},
			inventory.ComposeRef{
				Base: "docker/compose.base.yml", ExtendedBy: []string{"compose.yml"},
				Users: []inventory.ComposeUser{{File: "compose.yml", Service: "setup", Undeclared: []string{"volume:cache"}}},
			}},
		{"a project file that does not declare the volume of a service in the chain",
			map[string]string{
				"compose.yml":            "services:\n  setup:\n    extends:\n      file: docker/compose.mid.yml\n      service: mid\n" + declares,
				"docker/compose.mid.yml": "services:\n  mid:\n    extends:\n      file: compose.base.yml\n      service: app\n    volumes:\n      - cache:/cache\n",
			},
			inventory.ComposeRef{
				Base: "docker/compose.base.yml", ExtendedBy: []string{"docker/compose.mid.yml"},
				Users: []inventory.ComposeUser{{File: "compose.yml", Service: "setup", Undeclared: []string{"volume:cache"}}},
			}},
		{"an extends: file: that Flare cannot read makes the base file unsure",
			map[string]string{"compose.yml": "services:\n  setup:\n    extends:\n      file: ${BASE}\n      service: app\n"},
			inventory.ComposeRef{Base: "docker/compose.base.yml", BaseUnsure: true, ExtendedBy: []string{"compose.yml"}}},
		{"an extends of the same file makes no base file",
			map[string]string{"compose.yml": "services:\n  setup:\n    image: setup:1\n  web:\n    extends: setup\n"},
			inventory.ComposeRef{}},
	}
	img := Image{ID: "sha256:node", Tags: []string{"node:22"}, Digests: []string{"node@sha256:aaa"}, Digest: "sha256:aaa"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"docker/compose.base.yml": base, "docker/Dockerfile": "FROM node:22\n"}
			for p, body := range tt.files {
				files[p] = body
			}
			writeTree(t, root, files)
			res, err := ScanDockerfiles(inventory.ResolveFolders([]string{root}))
			if err != nil {
				t.Fatal(err)
			}
			uses, _ := UseOf(UseInput{Images: []Image{img}, Files: res.Files})
			froms := uses[img.ID].Froms
			if len(froms) != 1 || froms[0].Build == nil {
				t.Fatalf("froms = %+v, want one with a build", froms)
			}
			b := froms[0].Build
			rel := func(p string) string {
				r, err := filepath.Rel(root, p)
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			got := inventory.ComposeRef{BaseUnsure: b.BaseUnsure}
			if b.Base != "" {
				got.Base = rel(b.Base)
			}
			for _, f := range b.ExtendedBy {
				got.ExtendedBy = append(got.ExtendedBy, rel(f))
			}
			for _, u := range b.Users {
				got.Users = append(got.Users, inventory.ComposeUser{File: rel(u.File), Service: u.Service, Undeclared: u.Undeclared})
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("base of the build = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseComposeReadsImageAndBuild(t *testing.T) {
	tests := []struct {
		name string
		file string
		want []ComposeService
	}{
		{"image only", "image-only.yaml", []ComposeService{{Name: "db", Image: "postgres:16"}}},
		{"build string", "build-string.yaml", []ComposeService{{Name: "web", Build: &ComposeBuild{Context: "./web"}}}},
		{"build long form with target", "build-long-with-target.yaml", []ComposeService{{
			Name: "app", Image: "app:dev",
			Build: &ComposeBuild{Context: "../src", Dockerfile: "docker/Dockerfile.prod", Target: "final"},
		}}},
		// A variable is kept as written, so that it matches nothing (R560).
		{"a variable stays as written", "variable.yaml", []ComposeService{{
			Name: "app", Image: "registry.example/app:${TAG}",
			Build: &ComposeBuild{Context: "${CTX:-.}", Target: "${TARGET}"},
		}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := os.Open("testdata/compose/" + tt.file)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			got, err := ParseCompose(f)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseCompose = %+v, want %+v", got, tt.want)
			}
		})
	}
	t.Run("a file over the size limit is an error", func(t *testing.T) {
		big := "services:\n  a:\n    image: x\n" + strings.Repeat("# padding\n", maxDockerfileSize/10)
		if _, err := ParseCompose(strings.NewReader(big)); err == nil {
			t.Error("a file over the size limit gave no error")
		}
	})
	t.Run("a service of the wrong shape is an error", func(t *testing.T) {
		if _, err := ParseCompose(strings.NewReader("services:\n  a:\n    build: [x]\n")); err == nil {
			t.Error("a build that is a list gave no error")
		}
	})
}

// TestTheWatchNamesMatchEveryNameTheScanReads checks that the app, which
// watches the chosen folders for these names, never misses a Dockerfile or a
// Compose file that the scan reads, and that no glob matches a name that is
// no Dockerfile or Compose file. The globs use only `*`, so that Go's
// path.Match and the fnmatch of macOS agree.
func TestTheWatchNamesMatchEveryNameTheScanReads(t *testing.T) {
	globs := WatchNames()
	for _, g := range globs {
		if strings.ContainsAny(g, `?[]\`) {
			t.Errorf("glob %q holds a character other than `*` that a pattern can mean", g)
		}
	}
	tests := []struct {
		name  string
		reads bool
	}{
		{"Dockerfile", true},
		{"dockerfile", true},
		{"Containerfile", true},
		{"Dockerfile.dev", true},
		{"Dockerfile-api", true},
		{"Containerfile.prod", true},
		{"api.Dockerfile", true},
		{"api.dockerfile", true},
		{"compose.yaml", true},
		{"compose.yml", true},
		{"docker-compose.yaml", true},
		{"docker-compose.yml", true},
		{"compose.override.yaml", true},
		{"docker-compose.prod.yml", true},
		{"compose.dev.yml", true},
		{"docker-compose.prod.yaml", true},
		{"README.md", false},
		{"go.sum", false},
		{"package-lock.json", false},
		{"docker-compose.txt", false},
		{"Dockerfiles", false},
		{"compose.json", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isDockerfile(tt.name) || isComposeFile(tt.name); got != tt.reads {
				t.Fatalf("the scan reads %q = %v, the table says %v", tt.name, got, tt.reads)
			}
			matched := slices.ContainsFunc(globs, func(g string) bool {
				ok, err := path.Match(g, tt.name)
				if err != nil {
					t.Fatalf("glob %q: %v", g, err)
				}
				return ok
			})
			if matched != tt.reads {
				t.Errorf("a glob matches %q = %v, the scan reads it = %v", tt.name, matched, tt.reads)
			}
		})
	}
}

// TestAComposeFileThatUsesAnUndeclaredVolumeIsNoProject checks the
// controller ruling on R707: Docker refuses a Compose file whose services
// use a named volume or network that the files of the command do not
// declare ("refers to undefined volume"), so the build of such a file names
// what is missing, for every service of the file. A declared, external or
// default name, a bind mount and an anonymous volume are no such use.
func TestAComposeFileThatUsesAnUndeclaredVolumeIsNoProject(t *testing.T) {
	const web = "services:\n  web:\n    build: .\n"
	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"an undeclared volume", map[string]string{"compose.yml": web + "    volumes:\n      - node_modules:/app/node_modules\n"},
			[]string{"volume:node_modules"}},
		{"a declared volume", map[string]string{"compose.yml": web + "    volumes:\n      - node_modules:/app/node_modules\nvolumes:\n  node_modules:\n"}, nil},
		{"an external volume", map[string]string{"compose.yml": web + "    volumes:\n      - node_modules:/app/node_modules\nvolumes:\n  node_modules:\n    external: true\n"}, nil},
		{"bind mounts and an anonymous volume", map[string]string{"compose.yml": web + "    volumes:\n      - ./src:/app/src\n      - /data:/data:ro\n      - ~/cache:/cache\n      - /app/tmp\n"}, nil},
		{"the long form of an undeclared volume", map[string]string{"compose.yml": web + "    volumes:\n      - type: volume\n        source: data\n        target: /data\n      - type: bind\n        source: ./x\n        target: /x\n"},
			[]string{"volume:data"}},
		{"an undeclared network", map[string]string{"compose.yml": web + "    networks:\n      - backend\n      - default\n"}, []string{"network:backend"}},
		{"a declared network in the map form", map[string]string{"compose.yml": web + "    networks:\n      backend:\n        aliases: [api]\nnetworks:\n  backend:\n"}, nil},
		{"another service of the file uses it", map[string]string{"compose.yml": web + "  db:\n    image: db:1\n    volumes:\n      - pgdata:/var/lib/postgresql\n"},
			[]string{"volume:pgdata"}},
		{"an override file declares it", map[string]string{
			"compose.yml":          web + "    volumes:\n      - node_modules:/app/node_modules\n",
			"compose.override.yml": "services:\n  web:\n    build:\n      context: .\nvolumes:\n  node_modules:\n",
		}, nil},
		// A name with a variable is known only at run time, so it counts
		// as undeclared, also next to a declaration of the same text
		// (controller ruling on R707: doubt).
		{"volume and network names with a variable", map[string]string{"compose.yml": web + "    volumes:\n      - ${VOL}:/data\n      - $CACHE:/cache\n    networks:\n      - ${NET}\nvolumes:\n  ${VOL}:\n"},
			[]string{"network:${NET}", "volume:$CACHE", "volume:${VOL}"}},
		// A path with a variable is a bind mount: a volume name holds no
		// "/", the command runs in its folder, and HOME is absolute.
		{"bind mounts with a variable", map[string]string{"compose.yml": web + "    volumes:\n      - ${PWD}:/app\n      - $PWD:/app2\n      - $HOME/x:/y\n      - ${PWD}/src:/src\n      - ${SRC:-./src}:/src2\n      - ${HOME}/.aws:/root/.aws:ro\n"}, nil},
		{"an undeclared secret", map[string]string{"compose.yml": web + "    secrets:\n      - api_key\n"}, []string{"secret:api_key"}},
		{"an undeclared config in the long form", map[string]string{"compose.yml": web + "    configs:\n      - source: app_conf\n        target: /etc/app.conf\n"}, []string{"config:app_conf"}},
		// A project file inherits the volumes of the services that it
		// extends, so Docker refuses it for every service.
		{"a plain service of a file that extends a base with an undeclared volume", map[string]string{
			"compose.yml":             web + "  setup:\n    extends:\n      file: docker/compose.base.yml\n      service: app\n",
			"docker/compose.base.yml": "services:\n  app:\n    image: app:1\n    volumes:\n      - node_modules:/app/node_modules\n",
		}, []string{"volume:node_modules"}},
		{"a volumes entry that Flare cannot read", map[string]string{"compose.yml": web + "    volumes: 3\n"}, []string{inventory.ComposeUndeclaredUnread}},
	}
	img := Image{ID: "sha256:node", Tags: []string{"node:22"}, Digests: []string{"node@sha256:aaa"}, Digest: "sha256:aaa"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"Dockerfile": "FROM node:22\n"}
			for p, body := range tt.files {
				files[p] = body
			}
			writeTree(t, root, files)
			res, err := ScanDockerfiles(inventory.ResolveFolders([]string{root}))
			if err != nil {
				t.Fatal(err)
			}
			uses, _ := UseOf(UseInput{Images: []Image{img}, Files: res.Files})
			froms := uses[img.ID].Froms
			if len(froms) != 1 || froms[0].Build == nil {
				t.Fatalf("froms = %+v, want one with a build", froms)
			}
			if got := froms[0].Build.Undeclared; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("undeclared = %q, want %q", got, tt.want)
			}
		})
	}
}
