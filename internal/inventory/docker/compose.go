package docker

import (
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ComposeService is one service of a Compose file: the image it names, when
// it does, and how it is built, when it is. Every value is kept as the file
// writes it (a variable stays "${TAG}"), so a value with a variable matches
// nothing (ruling R560).
type ComposeService struct {
	Name  string
	Image string
	Build *ComposeBuild
	// Extends says that the service takes fields from another service or
	// file, so its image and build may not be the ones written here.
	Extends bool
}

// ComposeBuild is the build of a service. ParseCompose gives the values as
// written (the context is relative to the folder of the file; Dockerfile is
// relative to the context); ScanDockerfiles makes them absolute.
type ComposeBuild struct {
	Context, Dockerfile, Target string
}

// composeFile is the part of a Compose file that Flare reads.
type composeFile struct {
	Include  any `yaml:"include"`
	Services map[string]struct {
		Image   string       `yaml:"image"`
		Build   *composeSpec `yaml:"build"`
		Extends any          `yaml:"extends"`
	} `yaml:"services"`
}

// composeSpec reads the two forms of "build": a context string, or a map.
type composeSpec struct {
	Context    string `yaml:"context"`
	Dockerfile string `yaml:"dockerfile"`
	Target     string `yaml:"target"`
}

func (b *composeSpec) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return n.Decode(&b.Context)
	}
	type plain composeSpec
	return n.Decode((*plain)(b))
}

// ParseCompose returns the services of a Compose file, sorted by name. It
// reads at most maxDockerfileSize bytes and gives an error for a larger file,
// and for one that is not valid YAML or whose services do not have the shape
// that Compose requires: the caller never reads such a file as "no use".
func ParseCompose(r io.Reader) ([]ComposeService, error) {
	svcs, _, err := parseCompose(r)
	return svcs, err
}

// parseCompose is ParseCompose that also says whether the file has a
// top-level "include", which adds services from other files.
func parseCompose(r io.Reader) (svcs []ComposeService, include bool, err error) {
	data, err := io.ReadAll(io.LimitReader(r, maxDockerfileSize+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > maxDockerfileSize {
		return nil, false, fmt.Errorf("compose file is over the size limit of %d bytes", maxDockerfileSize)
	}
	var f composeFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, false, fmt.Errorf("compose file: %w", err)
	}
	var out []ComposeService
	for name, s := range f.Services {
		svc := ComposeService{Name: name, Image: s.Image, Extends: s.Extends != nil}
		if s.Build != nil {
			svc.Build = &ComposeBuild{Context: s.Build.Context, Dockerfile: s.Build.Dockerfile, Target: s.Build.Target}
		}
		out = append(out, svc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, f.Include != nil, nil
}

var composeOverride = regexp.MustCompile(`^(docker-)?compose\..+\.ya?ml$`)

// composeGlobs lists the same names for the app's watch, as globs of `*` and
// literal characters (the override pattern has a part that is never empty;
// the glob may match a name with an empty part, never fewer names).
var composeGlobs = []string{
	"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml",
	"compose.*.yaml", "compose.*.yml", "docker-compose.*.yaml", "docker-compose.*.yml",
}

// WatchNames returns the file names that the app watches in the chosen code
// folders for the Docker scan: the Dockerfile and Compose names that the
// scan reads, as globs of `*` and literal characters, sorted (R587).
func WatchNames() []string {
	out := append(slices.Clone(dockerfileGlobs), composeGlobs...)
	slices.Sort(out)
	return out
}

// isComposeFile matches the names that Compose reads by default and its
// override files (compose.override.yaml, docker-compose.prod.yml).
func isComposeFile(base string) bool {
	switch base {
	case "compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml":
		return true
	}
	return composeOverride.MatchString(base)
}

// unresolvable says that a path of a Compose build cannot be tied to a
// folder on this Mac: it holds a variable or is a remote context.
func unresolvable(s string) bool {
	return strings.Contains(s, "$") || strings.Contains(s, "://") || strings.HasPrefix(s, "git@")
}

// resolveBuild makes the context and the Dockerfile of a build absolute from
// the folder of its Compose file. ok is false when either holds a variable
// or the context is remote, so that no Dockerfile on this Mac is named.
func resolveBuild(dir string, b ComposeBuild) (context, dockerfile string, ok bool) {
	ctx := b.Context
	if ctx == "" {
		ctx = "."
	}
	df := b.Dockerfile
	if df == "" {
		df = "Dockerfile"
	}
	if unresolvable(ctx) || unresolvable(df) {
		return "", "", false
	}
	if !filepath.IsAbs(ctx) {
		ctx = filepath.Join(dir, ctx)
	}
	if !filepath.IsAbs(df) {
		df = filepath.Join(ctx, df)
	}
	return filepath.Clean(ctx), filepath.Clean(df), true
}
