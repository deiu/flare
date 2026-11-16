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

	"github.com/deiu/flare/internal/inventory"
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
	// ExtendsFile and ExtendsService are the file and the service that
	// extends names, as written; ExtendsFile is empty for a service of the
	// same file. ExtendsUnread says that extends has a shape that Flare does
	// not read, so it may name any file (ruling R707).
	ExtendsFile    string
	ExtendsService string
	ExtendsUnread  bool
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
		Image   string          `yaml:"image"`
		Build   *composeSpec    `yaml:"build"`
		Extends *composeExtends `yaml:"extends"`
		// Volumes and Networks are read as nodes, so that a shape that
		// Flare does not know is no parse error of the file.
		Volumes  yaml.Node `yaml:"volumes"`
		Networks yaml.Node `yaml:"networks"`
		Secrets  yaml.Node `yaml:"secrets"`
		Configs  yaml.Node `yaml:"configs"`
	} `yaml:"services"`
	Volumes  yaml.Node `yaml:"volumes"`
	Networks yaml.Node `yaml:"networks"`
	Secrets  yaml.Node `yaml:"secrets"`
	Configs  yaml.Node `yaml:"configs"`
}

// composeOrder reads the names of the services in file order, which the map
// of composeFile loses: the first service of a project file that extends a
// base service is the one whose command the card gives (ruling R707).
type composeOrder struct {
	Services yaml.Node `yaml:"services"`
}

// composeExtends reads the two forms of extends: a service of the same file
// as a string, or a map with the service and an optional file. Any other
// shape is kept as unread and is no error, because the file is still a
// valid Compose file for every other use; an unread extends only takes
// commands away (ruling R707).
type composeExtends struct {
	File, Service string
	Unread        bool
}

func (e *composeExtends) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Decode(&e.Service) != nil {
			e.Unread = true
		}
	case yaml.MappingNode:
		var m struct {
			File    string `yaml:"file"`
			Service string `yaml:"service"`
		}
		if n.Decode(&m) != nil {
			e.Unread = true
			return nil
		}
		e.File, e.Service = m.File, m.Service
	default:
		e.Unread = true
	}
	return nil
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
	p, err := parseCompose(r)
	return p.services, err
}

// parsedCompose is what parseCompose reads from one file: the services
// sorted by name, the place of each service in the file, and whether the
// file has a top-level "include", which adds services from other files.
type parsedCompose struct {
	services []ComposeService
	order    map[string]int
	include  bool
	project  ComposeProject
	// serviceUses holds the named volumes and networks of each service,
	// which a project file that extends the service inherits.
	serviceUses map[string][]string
}

// parseCompose is ParseCompose with the order of the services and the
// include of the file.
func parseCompose(r io.Reader) (parsedCompose, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxDockerfileSize+1))
	if err != nil {
		return parsedCompose{}, err
	}
	if len(data) > maxDockerfileSize {
		return parsedCompose{}, fmt.Errorf("compose file is over the size limit of %d bytes", maxDockerfileSize)
	}
	var f composeFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return parsedCompose{}, fmt.Errorf("compose file: %w", err)
	}
	// The same data parsed again cannot fail where the first parse did not.
	var o composeOrder
	_ = yaml.Unmarshal(data, &o)
	p := parsedCompose{order: map[string]int{}, include: f.Include != nil, serviceUses: map[string][]string{}}
	if o.Services.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(o.Services.Content); i += 2 {
			p.order[o.Services.Content[i].Value] = i / 2
		}
	}
	for name, s := range f.Services {
		svc := ComposeService{Name: name, Image: s.Image, Extends: s.Extends != nil}
		if s.Extends != nil {
			svc.ExtendsFile, svc.ExtendsService, svc.ExtendsUnread = s.Extends.File, s.Extends.Service, s.Extends.Unread
		}
		if s.Build != nil {
			svc.Build = &ComposeBuild{Context: s.Build.Context, Dockerfile: s.Build.Dockerfile, Target: s.Build.Target}
		}
		p.services = append(p.services, svc)
		vols, ok := serviceVolumes(&s.Volumes)
		p.project.Unread = p.project.Unread || !ok
		nets, ok := serviceNetworks(&s.Networks)
		p.project.Unread = p.project.Unread || !ok
		secrets, ok := serviceRefs(&s.Secrets, "secret:")
		p.project.Unread = p.project.Unread || !ok
		configs, ok := serviceRefs(&s.Configs, "config:")
		p.project.Unread = p.project.Unread || !ok
		uses := slices.Concat(vols, nets, secrets, configs)
		p.project.Uses = append(p.project.Uses, uses...)
		p.serviceUses[name] = sortedUnique(uses)
	}
	sort.Slice(p.services, func(i, j int) bool { return p.services[i].Name < p.services[j].Name })
	for _, top := range []struct {
		n    *yaml.Node
		kind string
	}{{&f.Volumes, "volume:"}, {&f.Networks, "network:"}, {&f.Secrets, "secret:"}, {&f.Configs, "config:"}} {
		names, ok := mapKeys(top.n)
		p.project.Unread = p.project.Unread || !ok
		for _, name := range names {
			p.project.Declares = append(p.project.Declares, top.kind+name)
		}
	}
	p.project.Uses = sortedUnique(p.project.Uses)
	p.project.Declares = sortedUnique(p.project.Declares)
	return p, nil
}

// volumeNameRe is the form of a named volume as Compose tells it from a
// path in the short syntax: a source that does not start with ".", "/" or
// "~" and holds no "/" is a volume name.
var volumeNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// serviceVolumes returns the named volumes that the volumes: of a service
// uses, as "volume:<name>". A bind mount, an anonymous volume and a tmpfs
// are no named volume. A short source with a variable is a bind mount when
// variableBind says so; else it is known only at run time, so it is kept as
// a name, and missingNames counts it as undeclared (controller ruling on
// R707: doubt). ok is false for a shape that Flare does not read.
func serviceVolumes(n *yaml.Node) (out []string, ok bool) {
	n = deref(n)
	switch n.Kind {
	case 0:
		return nil, true
	case yaml.ScalarNode:
		return nil, n.Tag == "!!null"
	case yaml.SequenceNode:
	default:
		return nil, false
	}
	ok = true
	for _, e := range n.Content {
		e = deref(e)
		switch e.Kind {
		case yaml.ScalarNode:
			// The target in the container is an absolute path, so the
			// source ends at the first ":/"; this keeps a ":" inside a
			// variable such as ${VOL:-data} in the source.
			src, _, found := strings.Cut(e.Value, ":/")
			if !found {
				src, _, found = strings.Cut(e.Value, ":")
			}
			if found && (volumeNameRe.MatchString(src) || (strings.Contains(src, "$") && !variableBind(src))) {
				out = append(out, "volume:"+src)
			}
		case yaml.MappingNode:
			var m struct {
				Type   string `yaml:"type"`
				Source string `yaml:"source"`
			}
			if e.Decode(&m) != nil {
				ok = false
				continue
			}
			if m.Type == "volume" && (volumeNameRe.MatchString(m.Source) || strings.Contains(m.Source, "$")) {
				out = append(out, "volume:"+m.Source)
			}
		default:
			ok = false
		}
	}
	return out, ok
}

// variableBind says whether a volume source with a variable is a bind mount
// (controller ruling on R707): a volume name never holds "/", so a source
// with one is a path, and $PWD and $HOME alone are absolute folders.
func variableBind(src string) bool {
	switch src {
	case "$PWD", "${PWD}", "$HOME", "${HOME}":
		return true
	}
	return strings.Contains(src, "/")
}

// serviceRefs returns the secrets or configs that a service names, in the
// short form (a name) or the long form (a map with source:), as kind plus
// the name. ok is false for a shape that Flare does not read.
func serviceRefs(n *yaml.Node, kind string) (out []string, ok bool) {
	n = deref(n)
	switch n.Kind {
	case 0:
		return nil, true
	case yaml.ScalarNode:
		return nil, n.Tag == "!!null"
	case yaml.SequenceNode:
	default:
		return nil, false
	}
	ok = true
	for _, e := range n.Content {
		e = deref(e)
		switch e.Kind {
		case yaml.ScalarNode:
			if e.Value != "" {
				out = append(out, kind+e.Value)
			}
		case yaml.MappingNode:
			var m struct {
				Source string `yaml:"source"`
			}
			if e.Decode(&m) != nil || m.Source == "" {
				ok = false
				continue
			}
			out = append(out, kind+m.Source)
		default:
			ok = false
		}
	}
	return out, ok
}

// serviceNetworks returns the networks that the networks: of a service
// names, as "network:<name>", in its list or map form. The default network
// always exists, so it is left out. ok is false for a shape that Flare
// does not read.
func serviceNetworks(n *yaml.Node) (out []string, ok bool) {
	n = deref(n)
	var names []string
	switch n.Kind {
	case 0:
		return nil, true
	case yaml.ScalarNode:
		return nil, n.Tag == "!!null"
	case yaml.SequenceNode:
		ok = true
		for _, e := range n.Content {
			if e = deref(e); e.Kind != yaml.ScalarNode {
				ok = false
				continue
			}
			names = append(names, e.Value)
		}
	default:
		names, ok = mapKeys(n)
	}
	for _, name := range names {
		if name != "default" {
			out = append(out, "network:"+name)
		}
	}
	return out, ok
}

// mapKeys returns the keys of a top-level volumes:, networks:, secrets: or
// configs: map. Every
// key declares its name, an external: true entry too. ok is false for a
// shape that Flare does not read.
func mapKeys(n *yaml.Node) (out []string, ok bool) {
	n = deref(n)
	switch n.Kind {
	case 0:
		return nil, true
	case yaml.ScalarNode:
		return nil, n.Tag == "!!null"
	case yaml.MappingNode:
	default:
		return nil, false
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, n.Content[i].Value)
	}
	return out, true
}

// deref follows a YAML alias: a Compose file may share a list or map with an
// anchor (&x) and an alias (*x), and the alias node itself holds no content,
// so reading it as it is would miss a use or read a known shape as unread.
func deref(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	return n
}

// missingNames returns the uses that the declares do not declare, sorted,
// and inventory.ComposeUndeclaredUnread last when unread: Docker refuses a
// project that uses such a name (controller ruling on R707). A name with a
// variable is known only at run time, so it is never declared (doubt).
func missingNames(uses, declares []string, unread bool) []string {
	var out []string
	for _, u := range uses {
		if (strings.Contains(u, "$") || !slices.Contains(declares, u)) && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	slices.Sort(out)
	if unread {
		out = append(out, inventory.ComposeUndeclaredUnread)
	}
	return out
}

// sortedUnique sorts the names and drops repeats, so that the stored facts
// of a file and the names in a step do not depend on the order of its
// services, which a YAML map does not keep.
func sortedUnique(ss []string) []string {
	slices.Sort(ss)
	return slices.Compact(ss)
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
