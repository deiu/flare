package engine

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// rollupExtensions turns the not checked entries of extensions into one entry
// for each browser or editor, with the count in the name ("12 Chrome
// extensions"). A Mac has dozens of extensions, and one line each would bury
// the rest of the list. Only two cases are rolled up: a browser extension
// that is not in the mapping, and a VS Code family extension whose ecosystem
// is not in the feed. Every other entry stays as it is.
func rollupExtensions(nc []inventory.NotChecked) []inventory.NotChecked {
	type group struct {
		label, location, reason string
		// ids holds the distinct extensions: one extension installed in two
		// Chrome profiles is one extension, and the name is its ID.
		ids map[string]bool
	}
	groups := map[string]*group{}
	var out []inventory.NotChecked
	for _, e := range nc {
		label, loc, ok := extensionOwner(e)
		if !ok {
			out = append(out, e)
			continue
		}
		key := label + "|" + e.Reason
		g := groups[key]
		if g == nil {
			g = &group{label: label, location: loc, reason: e.Reason, ids: map[string]bool{}}
			groups[key] = g
		}
		g.ids[e.Name] = true
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := groups[k]
		n := len(g.ids)
		noun := "extensions"
		if n == 1 {
			noun = "extension"
		}
		out = append(out, inventory.NotChecked{
			Kind: inventory.KindExtension, Name: fmt.Sprintf("%d %s %s", n, g.label, noun),
			Location: g.location, Reason: g.reason,
		})
	}
	return out
}

// rollupImages turns the not checked entries of the packages of one image
// whose distro is not in the feed into one entry for the image, with the
// count and the distro in the name ("87 packages (Ubuntu:24.04)"), as
// ruling R37 asks: an Ubuntu image has hundreds of packages, and one line
// each would bury the rest of the list. match.Resolve gives such an entry
// the image ref as its location; the ecosystem comes from the components of
// that image, because a not checked entry has none. An entry for a whole
// image (its location is the digest) is not one of these and stays.
func rollupImages(nc []inventory.NotChecked, comps []inventory.Component) []inventory.NotChecked {
	ecoOf := map[string]string{}
	for _, c := range comps {
		if c.Kind == inventory.KindImagePackage && c.Location.ImageRef != "" {
			ecoOf[c.Location.ImageRef] = c.Ecosystem
		}
	}
	pkgs := map[string]map[string]bool{}
	var out []inventory.NotChecked
	for _, e := range nc {
		_, known := ecoOf[e.Location]
		if e.Kind != inventory.KindImagePackage || e.Reason != inventory.ReasonDistroNotInFeed || !known {
			out = append(out, e)
			continue
		}
		if pkgs[e.Location] == nil {
			pkgs[e.Location] = map[string]bool{}
		}
		pkgs[e.Location][e.Name+"@"+e.Version] = true
	}
	refs := make([]string, 0, len(pkgs))
	for ref := range pkgs {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	for _, ref := range refs {
		n := len(pkgs[ref])
		noun := "packages"
		if n == 1 {
			noun = "package"
		}
		out = append(out, inventory.NotChecked{
			Kind: inventory.KindImagePackage, Name: fmt.Sprintf("%d %s (%s)", n, noun, ecoOf[ref]),
			Location: ref, Reason: inventory.ReasonDistroNotInFeed,
		})
	}
	return out
}

// editorFolders maps the home folder of an editor to its name.
var editorFolders = map[string]string{
	".vscode": "VS Code", ".cursor": "Cursor",
	".vscode-insiders": "VS Code Insiders", ".vscode-oss": "VSCodium",
}

// extensionOwner says which browser or editor an entry belongs to, from its
// path, and the folder that holds its extensions. It reports false for an
// entry that is not rolled up.
func extensionOwner(e inventory.NotChecked) (label, location string, ok bool) {
	if e.Kind != inventory.KindExtension {
		return "", "", false
	}
	parts := strings.Split(filepath.ToSlash(e.Location), "/")
	switch e.Reason {
	case inventory.ReasonNotInMapping:
		if i := indexPair(parts, "Google", "Chrome"); i >= 0 {
			return "Chrome", strings.Join(parts[:i+2], "/"), true
		}
		if i := indexPair(parts, "Application Support", "Firefox"); i >= 0 {
			return "Firefox", strings.Join(parts[:i+2], "/"), true
		}
	case inventory.ReasonEcosystemNotInFeed:
		// The editor folder holds `extensions`, which holds the extension
		// folders or extensions.json: <home>/<editor folder>/extensions/...
		for i := 0; i+1 < len(parts); i++ {
			if name, found := editorFolders[parts[i]]; found && parts[i+1] == "extensions" {
				return name, strings.Join(parts[:i+2], "/"), true
			}
		}
	}
	return "", "", false
}

func indexPair(parts []string, a, b string) int {
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == a && parts[i+1] == b {
			return i
		}
	}
	return -1
}
