// Package extensions reads the editor and browser extensions installed in the
// home folder: VS Code and Cursor (extensions.json), Chrome (one manifest per
// installed version) and Firefox (extensions.json of each profile). It reads
// files only and never follows a symbolic link (engine design, section 4).
//
// Which editor or browser a component came from is kept in Location.Path:
// `/.vscode/`, `/.cursor/`, `/.vscode-insiders/` or `/.vscode-oss/` for the
// editors, `/Google/Chrome/` or `/Firefox/`
// for the browsers. Matching the browser extensions to products is the job of
// match.Resolve, so they carry no ecosystem here.
package extensions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// KindExtension is the Input kind of an extension folder or file.
const KindExtension = "extension"

// EcosystemVSCode is the feed ecosystem of VS Code and Cursor extensions.
const EcosystemVSCode = "VSCode"

// maxFileSize keeps one huge file from using the memory budget of the engine.
const maxFileSize = 32 << 20

// Result is what one scan of the extensions found.
type Result struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	// Errors names each file that could not be read and the problem. One bad
	// file never stops the scan.
	Errors []string
	// Inputs are the files and folders that were read, for the cache of the
	// next scan.
	Inputs []inventory.Input
}

// Scan reads the extensions under home. A nil cache means no cache: every
// input is read again.
func Scan(home string, cache inventory.Cache) (Result, error) {
	var res Result
	for _, editor := range []string{".vscode", ".cursor", ".vscode-insiders", ".vscode-oss"} {
		scanEditor(filepath.Join(home, editor, "extensions"), cache, &res)
	}
	chrome := filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	for _, profile := range chromeProfiles(chrome, &res) {
		scanChrome(filepath.Join(chrome, profile), cache, &res)
	}
	for _, p := range firefoxProfiles(filepath.Join(home, "Library", "Application Support", "Firefox")) {
		scanFirefox(p, cache, &res)
	}
	return res, nil
}

// regularFile returns the file info of path when it is a regular file and not
// a link.
func regularFile(path string) (os.FileInfo, bool) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	return fi, true
}

func readLimited(path string, fi os.FileInfo) ([]byte, error) {
	if fi.Size() > maxFileSize {
		return nil, fmt.Errorf("file is larger than %d bytes", maxFileSize)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxFileSize))
}

// fileFingerprint changes whenever the file is written again.
func fileFingerprint(fi os.FileInfo) string {
	return strconv.FormatInt(fi.Size(), 10) + ":" + strconv.FormatInt(fi.ModTime().UnixNano(), 10)
}

func cached(cache inventory.Cache, path, fp string, res *Result) bool {
	if cache == nil {
		return false
	}
	in, ok := cache.Get(path, fp)
	if !ok {
		return false
	}
	res.Components = append(res.Components, in.Components...)
	res.NotChecked = append(res.NotChecked, in.NotChecked...)
	res.Inputs = append(res.Inputs, in)
	return true
}

func record(res *Result, path, fp string, comps []inventory.Component) {
	res.Components = append(res.Components, comps...)
	res.Inputs = append(res.Inputs, inventory.Input{
		Path: path, Kind: KindExtension, Fingerprint: fp, Components: comps,
	})
}

// readJSONInput reads one JSON file that is a cacheable input. It returns
// false when the file is missing, cached or unreadable.
func readJSONInput(path string, cache inventory.Cache, res *Result) ([]byte, string, bool) {
	fi, ok := regularFile(path)
	if !ok {
		return nil, "", false
	}
	fp := fileFingerprint(fi)
	if cached(cache, path, fp, res) {
		return nil, "", false
	}
	data, err := readLimited(path, fi)
	if err != nil {
		res.Errors = append(res.Errors, path+": "+err.Error())
		return nil, "", false
	}
	return data, fp, true
}

func scanEditor(dir string, cache inventory.Cache, res *Result) {
	path := filepath.Join(dir, "extensions.json")
	if _, ok := regularFile(path); !ok {
		// The editor writes extensions.json on install, but a copied or
		// repaired folder can lack it; the folder names still say what is
		// installed.
		scanEditorFolders(dir, cache, res)
		return
	}
	data, fp, ok := readJSONInput(path, cache, res)
	if !ok {
		return
	}
	var entries []struct {
		Identifier struct {
			ID string `json:"id"`
		} `json:"identifier"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		res.Errors = append(res.Errors, path+": "+err.Error())
		return
	}
	var comps []inventory.Component
	for _, e := range entries {
		id := strings.ToLower(strings.TrimSpace(e.Identifier.ID))
		if id == "" || e.Version == "" {
			continue
		}
		comps = append(comps, inventory.Component{
			Kind: inventory.KindExtension, Ecosystem: EcosystemVSCode, Name: id,
			Version: e.Version, SourceID: id, Location: inventory.Location{Path: path},
		})
	}
	record(res, path, fp, comps)
}

// folderName is `<publisher>.<name>-<version>` with an optional platform
// suffix such as `-darwin-arm64`. The platform list is closed so that a
// pre-release tag is not taken for a platform.
var folderName = regexp.MustCompile(`^([^.\s]+\.\S+?)-(\d+(?:\.\d+)+(?:-[A-Za-z][0-9A-Za-z.]*)?)(?:-(?:universal|web|(?:darwin|linux|win32|alpine)-[a-z0-9]+))?$`)

// scanEditorFolders lists the extension folders when extensions.json is absent.
func scanEditorFolders(dir string, cache inventory.Cache, res *Result) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		// An editor that is not installed has no folder, which is normal. A
		// folder that is there but cannot be read hides every extension of
		// the editor, so it is reported: silence would read as no
		// extensions, and their things as done (doubt-means-not-sure,
		// ruling R87).
		if !errors.Is(err, fs.ErrNotExist) {
			res.Errors = append(res.Errors, dir+": "+err.Error())
		}
		return
	}
	// The editor lists folders it replaced in .obsolete, and they stay on
	// disk until the next start.
	obsolete := map[string]bool{}
	if fi, ok := regularFile(filepath.Join(dir, ".obsolete")); ok {
		if data, err := readLimited(filepath.Join(dir, ".obsolete"), fi); err == nil {
			_ = json.Unmarshal(data, &obsolete)
		}
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() && !strings.HasPrefix(n, ".") && !obsolete[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	fp := folderFingerprint(names)
	if cached(cache, dir, fp, res) {
		return
	}
	in := inventory.Input{Path: dir, Kind: KindExtension, Fingerprint: fp}
	for _, n := range names {
		m := folderName.FindStringSubmatch(n)
		if m == nil {
			in.NotChecked = append(in.NotChecked, inventory.NotChecked{
				Kind: inventory.KindExtension, Name: n, Location: filepath.Join(dir, n),
				Reason: inventory.ReasonUnparsed,
			})
			continue
		}
		id := strings.ToLower(m[1])
		in.Components = append(in.Components, inventory.Component{
			Kind: inventory.KindExtension, Ecosystem: EcosystemVSCode, Name: id,
			Version: m[2], SourceID: id, Location: inventory.Location{Path: filepath.Join(dir, n)},
		})
	}
	res.Components = append(res.Components, in.Components...)
	res.NotChecked = append(res.NotChecked, in.NotChecked...)
	res.Inputs = append(res.Inputs, in)
}

// folderFingerprint is never empty, so an empty folder is still a cacheable
// input.
func folderFingerprint(names []string) string {
	return "folders:" + strings.Join(names, ",")
}

// firefoxProfiles returns the profile folders from profiles.ini and from the
// Profiles folder, once each.
func firefoxProfiles(firefox string) []string {
	var found []string
	if data, err := os.ReadFile(filepath.Join(firefox, "profiles.ini")); err == nil && len(data) <= maxFileSize {
		found = append(found, iniProfiles(firefox, string(data))...)
	}
	globbed, _ := filepath.Glob(filepath.Join(firefox, "Profiles", "*"))
	found = append(found, globbed...)
	seen := map[string]bool{}
	var out []string
	for _, p := range found {
		fi, err := os.Stat(p)
		if err != nil || !fi.IsDir() {
			continue
		}
		key := p
		if r, err := filepath.EvalSymlinks(p); err == nil {
			key = r
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// iniProfiles reads the Path and IsRelative keys of each [ProfileN] section.
func iniProfiles(firefox, text string) []string {
	var out []string
	inProfile, path, rel := false, "", true
	flush := func() {
		if inProfile && path != "" {
			if rel {
				path = filepath.Join(firefox, path)
			}
			out = append(out, path)
		}
		path, rel = "", true
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "["):
			flush()
			inProfile = strings.HasPrefix(line, "[Profile")
		case strings.HasPrefix(line, "Path="):
			path = strings.TrimPrefix(line, "Path=")
		case strings.HasPrefix(line, "IsRelative="):
			rel = strings.TrimPrefix(line, "IsRelative=") != "0"
		}
	}
	flush()
	return out
}

func scanFirefox(profile string, cache inventory.Cache, res *Result) {
	path := filepath.Join(profile, "extensions.json")
	data, fp, ok := readJSONInput(path, cache, res)
	if !ok {
		return
	}
	var doc struct {
		Addons []struct {
			ID       string `json:"id"`
			Version  string `json:"version"`
			Type     string `json:"type"`
			Location string `json:"location"`
			IsSystem bool   `json:"isSystem"`
		} `json:"addons"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		res.Errors = append(res.Errors, path+": "+err.Error())
		return
	}
	var comps []inventory.Component
	for _, a := range doc.Addons {
		// Built-in add-ons ship with Firefox itself, so Firefox updates cover
		// them; listing them would only add noise.
		if a.IsSystem || a.Location == "app-system-defaults" || a.Location == "app-builtin" {
			continue
		}
		// Themes, dictionaries and language packs are data, not code.
		if a.Type != "extension" || a.ID == "" || a.Version == "" {
			continue
		}
		comps = append(comps, inventory.Component{
			Kind: inventory.KindExtension, Name: a.ID, Version: a.Version, SourceID: a.ID,
			Location: inventory.Location{Path: filepath.Join(profile, "extensions")},
		})
	}
	record(res, path, fp, comps)
}

// chromeProfiles returns the profile folders of Chrome: Default and Profile N.
func chromeProfiles(chrome string, res *Result) []string {
	entries, err := os.ReadDir(chrome)
	if err != nil {
		// No Chrome means no folder, which is normal. A Chrome folder that
		// cannot be read hides every profile, as an Extensions folder does
		// for one profile (scanChrome), so it is reported the same way.
		chromeNotRead(chrome, err, res)
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() && (n == "Default" || strings.HasPrefix(n, "Profile ")) {
			out = append(out, n)
		}
	}
	return out
}

// chromeNotRead reports a Chrome folder that could not be listed. A folder
// that is not there is normal and gives nothing. A folder that Flare has no
// permission to list (its mode, or macOS privacy, which since macOS 27.2
// keeps every process without Full Disk Access out of the Chrome folder) is
// one not checked entry with the reason that tells the person what to do,
// and no error line (ruling R709). fs.ErrPermission covers both EACCES and
// EPERM. Any other error stays an error line "path: message", so the engine
// keeps the things under it (ruling R87). The entry, like the error line,
// gives no input, so the next scan lists the folder again.
func chromeNotRead(dir string, err error, res *Result) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case errors.Is(err, fs.ErrPermission):
		res.NotChecked = append(res.NotChecked, inventory.NotChecked{
			Kind: inventory.KindExtension, Name: "Chrome extensions", Location: dir,
			Reason: inventory.ReasonBrowserDataNotReadable,
		})
	default:
		res.Errors = append(res.Errors, dir+": "+err.Error())
	}
}

// chromeVersionDir is one `<version>_<n>` folder of an installed extension.
type chromeVersionDir struct{ name, version string }

func scanChrome(profile string, cache inventory.Cache, res *Result) {
	extDir := filepath.Join(profile, "Extensions")
	ids, err := os.ReadDir(extDir)
	if err != nil {
		// A profile with no extensions has no Extensions folder, which is
		// normal. A folder that is there but cannot be read hides every
		// extension of the profile, so it is reported: silence would read
		// as no extensions (doubt-means-not-sure).
		chromeNotRead(extDir, err, res)
		return
	}
	type found struct {
		id   string
		vers []chromeVersionDir
	}
	var all []found
	var names []string
	for _, id := range ids {
		if !id.IsDir() {
			continue
		}
		subs, err := os.ReadDir(filepath.Join(extDir, id.Name()))
		if err != nil {
			continue
		}
		f := found{id: id.Name()}
		for _, s := range subs {
			if !s.IsDir() {
				continue
			}
			f.vers = append(f.vers, chromeVersionDir{name: s.Name(), version: dirVersion(s.Name())})
			names = append(names, id.Name()+"/"+s.Name())
		}
		all = append(all, f)
	}
	sort.Strings(names)
	// Chrome rewrites a folder name on each update, so the names say whether
	// anything changed without reading any manifest.
	fp := "folders:" + strings.Join(names, ",")
	if cached(cache, extDir, fp, res) {
		return
	}
	var comps []inventory.Component
	for _, f := range all {
		if len(f.vers) == 0 {
			continue
		}
		// Chrome can keep an old version folder next to the new one for a
		// while; the highest version is the one that runs.
		sort.Slice(f.vers, func(i, j int) bool {
			a, b := f.vers[i], f.vers[j]
			if a.version != b.version {
				return versionLess(a.version, b.version)
			}
			return dirSuffix(a.name) < dirSuffix(b.name)
		})
		latest := f.vers[len(f.vers)-1]
		manifest := filepath.Join(extDir, f.id, latest.name, "manifest.json")
		version := latest.version
		// A bad manifest is reported, but the extension is still installed, so
		// the version from the folder name stands in for it.
		if fi, ok := regularFile(manifest); ok {
			data, err := readLimited(manifest, fi)
			if err == nil {
				var m struct {
					Version string `json:"version"`
				}
				if err = json.Unmarshal(data, &m); err == nil && m.Version != "" {
					version = m.Version
				}
			}
			if err != nil {
				res.Errors = append(res.Errors, manifest+": "+err.Error())
			}
		}
		if version == "" {
			continue
		}
		comps = append(comps, inventory.Component{
			Kind: inventory.KindExtension, Name: f.id, Version: version, SourceID: f.id,
			Location: inventory.Location{Path: filepath.Join(extDir, f.id)},
		})
	}
	record(res, extDir, fp, comps)
}

// dirVersion turns the folder name `1.2.3_0` into `1.2.3`.
func dirVersion(name string) string {
	if i := strings.LastIndex(name, "_"); i > 0 {
		return name[:i]
	}
	return name
}

// dirSuffix is the number after the underscore of `1.2.0_1`; Chrome counts it
// up when it installs the same version again.
func dirSuffix(name string) int {
	if i := strings.LastIndex(name, "_"); i > 0 {
		n, _ := strconv.Atoi(name[i+1:])
		return n
	}
	return 0
}

// versionLess compares dotted numbers; a part that is not a number counts as 0.
func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}
