package lockfiles

// This file finds the packages that a lock file resolves from somewhere other
// than the public registry (ruling R43).

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/BurntSushi/toml"
	"gopkg.in/yaml.v3"
)

// publicHosts are the hosts of the public registries that the feed's
// advisories are about. A package from any other host is not that package:
// a private package can have the name of a public one, which is how
// dependency confusion works, and a match against the public package's
// records (a MAL record above all) would be a false alarm.
var publicHosts = map[string]map[string]bool{
	"npm":  {"registry.npmjs.org": true, "registry.yarnpkg.com": true},
	"PyPI": {"pypi.org": true, "files.pythonhosted.org": true},
}

// publicURL reports whether raw is an http or https URL on a public host of
// the ecosystem.
func publicURL(eco, raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	return publicHosts[eco][strings.ToLower(u.Hostname())]
}

// foreignPackages returns the "name@version" (name normalized for PyPI) of
// the packages that the lock file resolves from a place that is not the
// public registry: a resolved URL, a tarball, a registry or a source on
// another host, or a source that is no registry at all (git, a path, a URL).
// It reads only the lock file, so it works without the manifest. An entry
// with no resolved URL or source is not in the result: the lock file names
// no other place, and the package manager's default is the public registry.
// A lock file that cannot be decoded gives nothing here; the extractor
// reports it.
func foreignPackages(id string, lock []byte) map[string]bool {
	switch id {
	case fmtNPM:
		return npmForeign(lock)
	case fmtYarn:
		return yarnForeign(lock)
	case fmtPnpm:
		return pnpmForeign(lock)
	case fmtUV:
		return uvForeign(lock)
	case fmtPoetry:
		return poetryForeign(lock)
	}
	return nil
}

// npmV1Dep is one entry of the nested "dependencies" map of a lockfileVersion
// 1 package-lock.json.
type npmV1Dep struct {
	Version      string              `json:"version"`
	Resolved     string              `json:"resolved"`
	Dependencies map[string]npmV1Dep `json:"dependencies"`
}

// npmForeign reads the "resolved" field of every installed package: the
// "packages" map of lockfileVersion 2 and 3, and the nested "dependencies"
// map of version 1. Links and the root are skipped; a local folder is the
// business of npmLockInfo.
func npmForeign(lock []byte) map[string]bool {
	var doc struct {
		Packages     map[string]npmLockEntry `json:"packages"`
		Dependencies map[string]npmV1Dep     `json:"dependencies"`
	}
	out := map[string]bool{}
	if json.Unmarshal(lock, &doc) != nil {
		return out
	}
	for key, e := range doc.Packages {
		if key == "" || e.Link || e.Resolved == "" || strings.HasPrefix(e.Resolved, "file:") {
			continue
		}
		name := e.Name
		if name == "" {
			name = nodeName(key)
		}
		if !publicURL("npm", e.Resolved) {
			out[name+"@"+e.Version] = true
		}
	}
	if len(doc.Packages) == 0 {
		var walk func(map[string]npmV1Dep)
		walk = func(deps map[string]npmV1Dep) {
			for name, d := range deps {
				if d.Resolved != "" && !strings.HasPrefix(d.Resolved, "file:") && !publicURL("npm", d.Resolved) {
					out[name+"@"+d.Version] = true
				}
				walk(d.Dependencies)
			}
		}
		walk(doc.Dependencies)
	}
	return out
}

// yarnClassic says whether Yarn 1 wrote a yarn.lock. Yarn 1 writes the
// "# yarn lockfile v1" header; Yarn 2 and later write another format with
// no such line. The registry check and DepInfo.Yarn both use it, so the two
// never disagree on a file.
func yarnClassic(lock []byte) bool {
	return strings.Contains(string(lock), "# yarn lockfile v1")
}

// yarnForeign reads the "resolved" line of each entry of a classic (v1)
// yarn.lock. The berry format names no URL for a registry package (its
// registry is in .yarnrc.yml), so it gives nothing here.
func yarnForeign(lock []byte) map[string]bool {
	out := map[string]bool{}
	if !yarnClassic(lock) {
		return out
	}
	var name, version, resolved string
	flush := func() {
		if name != "" && version != "" && resolved != "" && !publicURL("npm", resolved) {
			out[name+"@"+version] = true
		}
		name, version, resolved = "", "", ""
	}
	for _, line := range strings.Split(string(lock), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") {
			flush()
			// The header lists the specs of one entry, such as
			// "@acme/utils@^1.0.0", "@acme/utils@^1.1.0":; the name is the
			// first spec up to its last "@".
			first, _, _ := strings.Cut(strings.TrimSuffix(line, ":"), ",")
			first = strings.Trim(strings.TrimSpace(first), `"`)
			if i := strings.LastIndex(first, "@"); i > 0 {
				name = first[:i]
			}
			continue
		}
		t := strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(t, "version "); ok {
			version = strings.Trim(v, `"`)
		} else if v, ok := strings.CutPrefix(t, "resolved "); ok {
			resolved = strings.Trim(v, `"`)
		}
	}
	flush()
	return out
}

// pnpmForeign reads the tarball of each package in pnpm-lock.yaml, and the
// top-level registry of the old lock file formats. pnpm writes a tarball only
// when it is not the default URL of the default registry.
func pnpmForeign(lock []byte) map[string]bool {
	var doc struct {
		Registry string `yaml:"registry"`
		Packages map[string]struct {
			Name       string `yaml:"name"`
			Version    string `yaml:"version"`
			Resolution struct {
				Tarball string `yaml:"tarball"`
			} `yaml:"resolution"`
		} `yaml:"packages"`
	}
	out := map[string]bool{}
	if yaml.Unmarshal(lock, &doc) != nil {
		return out
	}
	allForeign := doc.Registry != "" && !publicURL("npm", doc.Registry)
	v9 := pnpmV9(lock)
	for key, p := range doc.Packages {
		tarball := p.Resolution.Tarball
		// A tarball on codeload.github.com (a git dependency) is on no
		// public registry host either, so it counts too.
		if !allForeign && (tarball == "" || publicURL("npm", tarball)) {
			continue
		}
		name, version := pnpmNameVersion(key, v9)
		if p.Name != "" {
			name = p.Name
		}
		if p.Version != "" {
			version = p.Version
		}
		if name != "" && version != "" {
			out[name+"@"+version] = true
		}
	}
	return out
}

// pnpmNameVersion reads the name and version from a package key the way the
// pnpm extractor does, so the two give the same "name@version". Lockfile v9
// keys are "name@version"; older keys are paths such as "/name/1.0.0",
// "/@scope/name/1.0.0" or "/name@1.0.0", with a registry host in place of the
// leading slash for a package from another registry. A peer suffix
// "(react@18.0.0)" or "_react@18.0.0" is not part of the version.
func pnpmNameVersion(key string, v9 bool) (string, string) {
	key = strings.Trim(key, "'")
	if i := strings.Index(key, "("); i >= 0 {
		key = key[:i]
	}
	if v9 {
		rest, scoped := strings.CutPrefix(key, "@")
		name, version, _ := strings.Cut(rest, "@")
		if scoped {
			name = "@" + name
		}
		return name, version
	}
	parts := strings.Split(key, "/")
	if len(parts) < 2 {
		return "", ""
	}
	parts = parts[1:]
	var name string
	if strings.HasPrefix(parts[0], "@") && len(parts) >= 2 {
		name, parts = parts[0]+"/"+parts[1], parts[2:]
	} else {
		name, parts = parts[0], parts[1:]
	}
	version := ""
	if len(parts) > 0 {
		version = parts[0]
	}
	if version == "" {
		if i := strings.LastIndex(name, "@"); i > 0 {
			name, version = name[:i], name[i+1:]
		}
	}
	version, _, _ = strings.Cut(version, "_")
	return name, version
}

// uvForeign reads the source of each package in uv.lock: a registry on a
// host that is not PyPI, or any source that is not a registry (git, a path,
// a directory, an editable folder, a URL, a virtual project or a workspace
// member).
func uvForeign(lock []byte) map[string]bool {
	var doc struct {
		Package []struct {
			Name    string         `toml:"name"`
			Version string         `toml:"version"`
			Source  map[string]any `toml:"source"`
		} `toml:"package"`
	}
	out := map[string]bool{}
	if _, err := toml.Decode(string(lock), &doc); err != nil {
		return out
	}
	for _, p := range doc.Package {
		if len(p.Source) == 0 {
			continue
		}
		if reg, ok := p.Source["registry"].(string); ok && publicURL("PyPI", reg) {
			continue
		}
		out[normalizePyPI(p.Name)+"@"+p.Version] = true
	}
	return out
}

// poetryForeign reads the source of each package in poetry.lock. A package
// from PyPI has no source table. A "legacy" source whose URL is on a PyPI
// host is a mirror of PyPI's own index and counts as the registry; any other
// source (a private index, git, a file, a folder, a URL) does not.
func poetryForeign(lock []byte) map[string]bool {
	var doc struct {
		Package []struct {
			Name    string `toml:"name"`
			Version string `toml:"version"`
			Source  struct {
				Type string `toml:"type"`
				URL  string `toml:"url"`
			} `toml:"source"`
		} `toml:"package"`
	}
	out := map[string]bool{}
	if _, err := toml.Decode(string(lock), &doc); err != nil {
		return out
	}
	for _, p := range doc.Package {
		src := p.Source
		if src.Type == "" || src.Type == "legacy" && publicURL("PyPI", src.URL) {
			continue
		}
		out[normalizePyPI(p.Name)+"@"+p.Version] = true
	}
	return out
}
