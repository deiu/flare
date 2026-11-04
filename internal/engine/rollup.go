package engine

import (
	"fmt"
	"path/filepath"
	"slices"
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
		n                       int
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
			g = &group{label: label, location: loc, reason: e.Reason}
			groups[key] = g
		}
		g.n++
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := groups[k]
		noun := "extensions"
		if g.n == 1 {
			noun = "extension"
		}
		out = append(out, inventory.NotChecked{
			Kind: inventory.KindExtension, Name: fmt.Sprintf("%d %s %s", g.n, g.label, noun),
			Location: g.location, Reason: g.reason,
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
		if i := slices.Index(parts, "Firefox"); i >= 0 {
			return "Firefox", strings.Join(parts[:i+1], "/"), true
		}
	case inventory.ReasonEcosystemNotInFeed:
		for i, p := range parts {
			if name, found := editorFolders[p]; found {
				return name, strings.Join(parts[:min(i+2, len(parts))], "/"), true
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
