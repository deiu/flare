// Package homebrew reads the Homebrew Cellar and Caskroom folders and turns
// each installed version into an inventory component. It reads folder names
// only; it never runs brew (engine design, section 4). Brew keeps old versions
// until a cleanup, so every version folder that exists is a component: an old
// version that is still on disk can still be run.
package homebrew

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// KindHomebrew is the Input kind of one formula or cask folder.
const KindHomebrew = "homebrew"

// ecosystem is the feed ecosystem of Homebrew formulae.
const ecosystem = "Homebrew"

// prefixes are the two places Homebrew installs: Apple silicon and Intel.
var prefixes = []string{"opt/homebrew", "usr/local"}

// Result is what one scan of Homebrew found.
type Result struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	// Errors names each folder that could not be read and the problem. One bad
	// folder never stops the scan.
	Errors []string
	// Inputs are the formula and cask folders that were read, for the cache of
	// the next scan.
	Inputs []inventory.Input
}

// Scan reads the Cellar and the Caskroom under each Homebrew prefix of root
// ("/" on a real Mac). A nil cache means every folder is read again.
func Scan(root string, cache inventory.Cache) (Result, error) {
	var res Result
	for i, dir := range Folders(root) {
		// The folders come in pairs: the Cellar (formulas), then the Caskroom
		// (casks), of each prefix.
		kind := inventory.KindFormula
		if i%2 == 1 {
			kind = inventory.KindCask
		}
		scanDir(dir, kind, cache, &res)
	}
	return res, nil
}

// Folders lists the Cellar and the Caskroom of each Homebrew prefix under
// root, in that order for each prefix. Scan reads them, and the app watches
// the same list for new apps and tools, so there is one list.
func Folders(root string) []string {
	var out []string
	for _, prefix := range prefixes {
		base := filepath.Join(root, filepath.FromSlash(prefix))
		out = append(out, filepath.Join(base, "Cellar"), filepath.Join(base, "Caskroom"))
	}
	return out
}

// scanDir reads every formula or cask folder in one Cellar or Caskroom.
func scanDir(dir string, kind inventory.Kind, cache inventory.Cache, res *Result) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		// A Mac with no Homebrew has no Cellar; that is not a problem.
		if !errors.Is(err, fs.ErrNotExist) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", dir, err))
		}
		return
	}
	for _, e := range entries {
		// Brew keeps bookkeeping folders such as .metadata beside the packages.
		if strings.HasPrefix(e.Name(), ".") || !e.IsDir() {
			continue
		}
		scanPackage(filepath.Join(dir, e.Name()), e.Name(), kind, cache, res)
	}
}

// scanPackage reads the version folders of one formula or cask.
func scanPackage(path, name string, kind inventory.Kind, cache inventory.Cache, res *Result) {
	versions, err := os.ReadDir(path)
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
		return
	}
	h := sha256.New()
	var folders []fs.DirEntry
	for _, v := range versions {
		if strings.HasPrefix(v.Name(), ".") {
			continue
		}
		info, err := v.Info()
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", filepath.Join(path, v.Name()), err))
			continue
		}
		// The names and the modification times are the fingerprint: a version
		// that is added, removed or reinstalled changes one of them.
		fmt.Fprintf(h, "%s\x00%d\x00", v.Name(), info.ModTime().UnixNano())
		folders = append(folders, v)
	}
	// The kind leads the fingerprint because the runtime scan reads some of
	// the same Cellar folders (node, python, go) under the same path; the two
	// inputs must never be taken for each other in the cache.
	fp := KindHomebrew + ":" + hex.EncodeToString(h.Sum(nil))

	if cache != nil {
		if in, ok := cache.Get(path, fp); ok {
			res.Components = append(res.Components, in.Components...)
			res.NotChecked = append(res.NotChecked, in.NotChecked...)
			res.Inputs = append(res.Inputs, in)
			return
		}
	}

	in := inventory.Input{Path: path, Kind: KindHomebrew, Fingerprint: fp}
	for _, v := range folders {
		vpath := filepath.Join(path, v.Name())
		// A link is never followed, so a link cannot be a version we read.
		if !v.IsDir() || !isVersion(v.Name()) {
			in.NotChecked = append(in.NotChecked, inventory.NotChecked{
				Kind: kind, Name: name, Version: v.Name(), Location: vpath, Reason: inventory.ReasonUnparsed,
			})
			continue
		}
		c := inventory.Component{
			Kind: kind, Name: name, Version: v.Name(), SourceID: name,
			Location: inventory.Location{Path: vpath},
		}
		if kind == inventory.KindFormula {
			c.Ecosystem = ecosystem
			c.Name = strings.ToLower(name)
			c.SourceID = c.Name
		}
		in.Components = append(in.Components, c)
	}
	res.Components = append(res.Components, in.Components...)
	res.NotChecked = append(res.NotChecked, in.NotChecked...)
	res.Inputs = append(res.Inputs, in)
}

// isVersion says whether a version folder name is a version. HEAD builds,
// "latest" casks and the like have no version to compare, so the engine must
// say it did not check them instead of guessing (doubt-means-not-sure). A
// real version starts with a digit and holds only letters, digits and
// . - _ +; a cask folder such as "1.2.3,456" holds a build number that the
// version compare cannot read, so it is not checked.
func isVersion(name string) bool {
	if name == "" || name[0] < '0' || name[0] > '9' {
		return false
	}
	for _, r := range name {
		ok := r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			r == '.' || r == '-' || r == '_' || r == '+'
		if !ok {
			return false
		}
	}
	return true
}

// CaskTokens returns the cask tokens installed on this Mac: the folder name
// of each cask component, and of each cask folder whose version Flare cannot
// read (a folder such as "1.2.3,456" is still an installed cask, R510). The
// app guidance builds a brew command only from a token in this set (spec
// 5.4). It takes the raw scan, because match.Resolve drops the cask
// component of an app that is also in /Applications.
func CaskTokens(comps []inventory.Component, nc []inventory.NotChecked) map[string]bool {
	out := map[string]bool{}
	for _, c := range comps {
		if c.Kind == inventory.KindCask && c.SourceID != "" {
			out[c.SourceID] = true
		}
	}
	for _, n := range nc {
		if n.Kind != inventory.KindCask {
			continue
		}
		// The location is <prefix>/Caskroom/<token>/<version>; any other
		// shape is not a folder that this scan made.
		token := filepath.Dir(n.Location)
		if filepath.Base(filepath.Dir(token)) == "Caskroom" {
			out[filepath.Base(token)] = true
		}
	}
	return out
}
