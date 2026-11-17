package things

// This file reads two local files for the repo plan (repo fix plan design,
// sections 3 and 4.4): the manifest next to a lock file, to find the line of
// a direct package, and the Git config of a repo, to find its GitHub page.
// Both are read on the Mac only, never through a link, and nothing of them
// leaves the Mac (inventory-stays-on-the-mac).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/deiu/flare/internal/finding"
)

// maxLocalFile is the most bytes Flare reads of a manifest or a Git config.
// A real one is a few kilobytes; a bigger file is not read at all, so one odd
// file cannot use the memory of the engine.
const maxLocalFile = 1 << 20

// readLocal reads a regular file of at most maxLocalFile bytes. It never
// follows a link, as the inventory walker does not: Lstat refuses a link that
// is there now, and O_NOFOLLOW refuses one that replaces the file before the
// open. Any problem gives false, because a missing file only means that a
// package row shows no "line N" and the plan has no Dependabot link.
func readLocal(path string) ([]byte, bool) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxLocalFile {
		return nil, false
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLocalFile+1))
	if err != nil || len(data) > maxLocalFile {
		return nil, false
	}
	return data, true
}

// manifestLines reads the manifest next to a lock file once and gives its
// path and the 1-based line of each name that its dependency sections list,
// keyed by manifestKey. lockFile is the absolute path of the lock file, not
// its folder, because a folder can hold two requirements files, and for pip
// and Go the lock file is the manifest. The path is "" when the manifest
// cannot be read, and a name that no dependency section lists has no line.
// The plan asks for many names of one manifest, so it keeps this result.
func manifestLines(lockFile, tool string) (string, map[string]int) {
	return fileLines(manifestPath(lockFile, tool), tool)
}

// fileLines reads the manifest at path once and gives the path and the line
// of each name, as manifestLines does. The plan calls it for the importer
// manifest of a pnpm workspace member, which is not next to the lock file.
func fileLines(path, tool string) (string, map[string]int) {
	if path == "" {
		return "", nil
	}
	data, ok := readLocal(path)
	if !ok {
		return "", nil
	}
	var lines map[string]int
	switch tool {
	case finding.ToolNPM, finding.ToolPnpm, finding.ToolYarn:
		lines = packageJSONLines(data)
	case finding.ToolUV, finding.ToolPoetry:
		lines = tomlLines(data, pyprojectSections)
	case finding.ToolPipenv:
		lines = tomlLines(data, pipfileSections)
	case finding.ToolPip:
		lines = requirementsLines(data)
	case finding.ToolGo:
		lines = goModLines(data)
	}
	return path, lines
}

// manifestPath names the file that lists the direct dependencies of a lock
// file: package.json, pyproject.toml or Pipfile next to it, or the lock file
// itself for a requirements file and a go.mod.
func manifestPath(lockFile, tool string) string {
	dir := filepath.Dir(lockFile)
	switch tool {
	case finding.ToolNPM, finding.ToolPnpm, finding.ToolYarn:
		return filepath.Join(dir, "package.json")
	case finding.ToolUV, finding.ToolPoetry:
		return filepath.Join(dir, "pyproject.toml")
	case finding.ToolPipenv:
		return filepath.Join(dir, "Pipfile")
	case finding.ToolPip, finding.ToolGo:
		return lockFile
	}
	return ""
}

// npmInitTest is the part of the test script that npm init writes, which only
// fails: it is no test to run.
const npmInitTest = "Error: no test specified"

// scriptChecks gives the checks of an npm or pnpm folder from the scripts of
// its package.json (R721): the test command when scripts.test is a string
// that is not empty and not the one of npm init, and the build command when
// scripts.build is a string that is not empty. Only the presence of the keys
// comes from the file; the commands are fixed text, because commands are
// never data (AGENTS.md). Any other tool, and a file that is missing, too big
// or not valid JSON, gives none.
func scriptChecks(path, tool string) []string {
	cmds, ok := scriptCommands[tool]
	if !ok || path == "" {
		return nil
	}
	data, ok := readLocal(path)
	if !ok {
		return nil
	}
	var m struct {
		Scripts map[string]any `json:"scripts"`
	}
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	has := func(name string) bool {
		v, ok := m.Scripts[name].(string)
		return ok && strings.TrimSpace(v) != ""
	}
	var out []string
	if has("test") && !strings.Contains(m.Scripts["test"].(string), npmInitTest) {
		out = append(out, cmds.test)
	}
	if has("build") {
		out = append(out, cmds.build)
	}
	return out
}

// scriptCommands are the fixed check commands of each tool that has them.
var scriptCommands = map[string]struct{ test, build string }{
	finding.ToolNPM:  {"npm test", "npm run build"},
	finding.ToolPnpm: {"pnpm test", "pnpm run build"},
}

// manifestKey is the form of a name that two spellings of one package share:
// the PEP 503 form for Python, because pip treats Foo_Bar and foo-bar as one
// package, and the name as it is for npm and Go, whose names are exact.
func manifestKey(tool, name string) string {
	switch tool {
	case finding.ToolUV, finding.ToolPoetry, finding.ToolPipenv, finding.ToolPip:
		return pep503(name)
	}
	return name
}

var pep503Run = regexp.MustCompile(`[-_.]+`)

// pep503 is the normalized form of a Python name (PEP 503).
func pep503(name string) string {
	return strings.ToLower(pep503Run.ReplaceAllString(name, "-"))
}

// lineAt is the 1-based line of a byte offset.
func lineAt(data []byte, off int64) int {
	return bytes.Count(data[:off], []byte("\n")) + 1
}

// npmSections are the package.json keys that list dependencies. overrides
// and resolutions name packages too, but the person does not declare a
// dependency there, so a line in them is not the line of the package.
var npmSections = map[string]bool{
	"dependencies": true, "devDependencies": true, "optionalDependencies": true, "peerDependencies": true,
}

// packageJSONLines reads package.json with the JSON tokenizer, so a key is
// matched whole ("react" is never "react-dom") and only at the first level of
// a dependency section. The decoder offset after a key gives its line. A file
// that is not valid JSON gives what was read before the error.
func packageJSONLines(data []byte) map[string]int {
	out := map[string]int{}
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return out
	}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			return out
		}
		if !npmSections[key] {
			if skipJSON(dec) != nil {
				return out
			}
			continue
		}
		t, err = dec.Token()
		if err != nil {
			return out
		}
		if t != json.Delim('{') {
			// A section that is not an object lists nothing; its first token
			// is already read, so only the rest of an array is skipped.
			if t == json.Delim('[') && skipRest(dec) != nil {
				return out
			}
			continue
		}
		for dec.More() {
			t, err := dec.Token()
			name, ok := t.(string)
			if err != nil || !ok {
				return out
			}
			if _, seen := out[name]; !seen {
				out[name] = lineAt(data, dec.InputOffset())
			}
			if skipJSON(dec) != nil {
				return out
			}
		}
		if _, err := dec.Token(); err != nil {
			return out
		}
	}
	return out
}

// skipJSON reads one whole value.
func skipJSON(dec *json.Decoder) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if t == json.Delim('{') || t == json.Delim('[') {
		return skipRest(dec)
	}
	return nil
}

// skipRest reads to the end of an object or array whose first token is read.
func skipRest(dec *json.Decoder) error {
	for depth := 1; depth > 0; {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
	}
	return nil
}

// tomlSections says which parts of a TOML manifest list dependencies:
// keyTable for a table whose keys are package names (poetry, Pipfile), and
// arrayKey for a key whose array holds PEP 508 requirements (PEP 621 and
// PEP 735, which uv reads).
type tomlSections struct {
	keyTable func(table string) bool
	arrayKey func(table, key string) bool
}

// pyprojectSections are the dependency sections of pyproject.toml: the
// project dependencies and optional dependencies, the dependency groups, the
// uv dev dependencies and the poetry dependency tables. The override and
// constraint lists of uv are not declarations, so they do not count.
var pyprojectSections = tomlSections{
	keyTable: func(table string) bool {
		return table == "tool.poetry.dependencies" || table == "tool.poetry.dev-dependencies" ||
			strings.HasPrefix(table, "tool.poetry.group.") && strings.HasSuffix(table, ".dependencies")
	},
	arrayKey: func(table, key string) bool {
		return table == "project" && key == "dependencies" || table == "project.optional-dependencies" ||
			table == "dependency-groups" || table == "tool.uv" && key == "dev-dependencies"
	},
}

// pipfileSections are the two dependency tables of a Pipfile.
var pipfileSections = tomlSections{
	keyTable: func(table string) bool { return table == "packages" || table == "dev-packages" },
	arrayKey: func(string, string) bool { return false },
}

// tomlLines finds the dependency lines of a TOML manifest line by line. A
// full TOML parser gives no line numbers, and the manifests that list
// dependencies use a small part of TOML: table headers, "key = value" lines
// and arrays of strings that can span lines. Comments and multi-line strings
// are skipped, so a name in them does not count.
func tomlLines(data []byte, sec tomlSections) map[string]int {
	out := map[string]int{}
	add := func(name string, line int) {
		k := pep503(name)
		if _, seen := out[k]; !seen && k != "" {
			out[k] = line
		}
	}
	var st tomlArray
	table, multi := "", ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), maxLocalFile)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if multi != "" {
			if strings.Contains(line, multi) {
				multi = ""
			}
			continue
		}
		if st.depth > 0 {
			st.scan(line, n, add)
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			table = tableName(trimmed)
			continue
		}
		key, rest, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key, rest = unquoteKey(strings.TrimSpace(key)), strings.TrimSpace(rest)
		if sec.keyTable(table) {
			add(key, n)
		}
		switch {
		case strings.HasPrefix(rest, "["):
			st = tomlArray{record: sec.arrayKey(table, key)}
			st.scan(rest, n, add)
		case strings.HasPrefix(rest, `"""`), strings.HasPrefix(rest, "'''"):
			if q := rest[:3]; !strings.Contains(rest[3:], q) {
				multi = q
			}
		}
	}
	return out
}

// tableName is the name of a TOML table header, "[tool.poetry.dependencies]"
// or "[[tool.x]]", without brackets, spaces, quotes or a comment.
func tableName(header string) string {
	h := strings.TrimLeft(header, "[")
	if i := strings.Index(h, "]"); i >= 0 {
		h = h[:i]
	}
	parts := strings.Split(h, ".")
	for i, p := range parts {
		parts[i] = unquoteKey(strings.TrimSpace(p))
	}
	return strings.Join(parts, ".")
}

// unquoteKey removes the quotes of a quoted TOML key.
func unquoteKey(k string) string {
	if len(k) >= 2 && (k[0] == '"' && k[len(k)-1] == '"' || k[0] == '\'' && k[len(k)-1] == '\'') {
		return k[1 : len(k)-1]
	}
	return k
}

// tomlArray follows one TOML array across lines. Brackets and braces inside
// a string do not count, so an extra ("foo[bar]") does not end the array.
// Only a string at the first level of a dependency array is a requirement: a
// string in an inline table ({include-group = "dev"}) is not.
type tomlArray struct {
	depth, braces int
	record        bool
}

func (a *tomlArray) scan(s string, line int, add func(string, int)) {
	for i := 0; i < len(s) && (a.depth > 0 || i == 0); i++ {
		switch c := s[i]; c {
		case '#':
			return
		case '[':
			a.depth++
		case ']':
			a.depth--
		case '{':
			a.braces++
		case '}':
			a.braces--
		case '"', '\'':
			end := closingQuote(s, i)
			if a.record && a.depth == 1 && a.braces == 0 {
				add(requirementName(s[i+1:end]), line)
			}
			i = end
		}
	}
}

// closingQuote returns the index of the quote that ends the string opened at
// i, or the end of s. A basic string ("...") can escape a quote; a literal
// string ('...') cannot.
func closingQuote(s string, i int) int {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		if q == '"' && s[j] == '\\' {
			j++
			continue
		}
		if s[j] == q {
			return j
		}
	}
	return len(s)
}

var requirementNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*`)

// requirementName is the name at the start of a PEP 508 requirement
// ("foo-bar[x]>=1; python_version<'3.12'" gives "foo-bar"), or "".
func requirementName(req string) string {
	return strings.TrimRight(requirementNameRe.FindString(strings.TrimSpace(req)), "._-")
}

// requirementsLines finds the requirement lines of a requirements file. A
// comment line and an option line (-r, -e, --hash) name no package, and
// neither does a line that continues the line before it.
func requirementsLines(data []byte) map[string]int {
	out := map[string]int{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), maxLocalFile)
	continued := false
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		cont := continued
		continued = strings.HasSuffix(strings.TrimRight(line, " \t"), `\`)
		if cont {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "-") {
			continue
		}
		if k := pep503(requirementName(trimmed)); k != "" {
			if _, seen := out[k]; !seen {
				out[k] = n
			}
		}
	}
	return out
}

// goModLines finds the require lines of a go.mod, one line or in a block. A
// module that only a replace, exclude or retract line names is not
// required there, and a comment does not count.
func goModLines(data []byte) map[string]int {
	out := map[string]int{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), maxLocalFile)
	block := ""
	for n := 1; sc.Scan(); n++ {
		line, _, _ := strings.Cut(sc.Text(), "//")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		var mod string
		switch {
		case block != "":
			if fields[0] == ")" {
				block = ""
				continue
			}
			if block == "require" {
				mod = fields[0]
			}
		case len(fields) >= 2 && fields[1] == "(":
			block = fields[0]
		case fields[0] == "require" && len(fields) >= 2:
			mod = fields[1]
		}
		if mod = strings.Trim(mod, `"`); mod != "" {
			if _, seen := out[mod]; !seen {
				out[mod] = n
			}
		}
	}
	return out
}

// githubOwnerRe and githubRepoRe are the characters GitHub allows in an
// owner and a repo name. A remote with any other character gives no link, so
// the link never holds text that Flare did not check.
var (
	githubOwnerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)
	githubRepoRe  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// DependabotURL returns the Dependabot page of a repo whose Git config has a
// GitHub remote, else "" (repo fix plan design, section 4.4). It prefers the
// remote "origin", then the first GitHub remote in the file. It reads
// .git/config on the Mac and never runs git; a .git that is a link or a file
// (a worktree points elsewhere) gives "", because Flare does not follow it.
func DependabotURL(repo string) string {
	if repo == "" {
		return ""
	}
	gitDir := filepath.Join(repo, ".git")
	if fi, err := os.Lstat(gitDir); err != nil || !fi.IsDir() {
		return ""
	}
	data, ok := readLocal(filepath.Join(gitDir, "config"))
	if !ok {
		return ""
	}
	first := ""
	remote := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), maxLocalFile)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			remote = ""
			if name, ok := strings.CutPrefix(line, "[remote "); ok {
				remote = strings.Trim(strings.TrimSuffix(name, "]"), `" `)
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if remote == "" || !ok || strings.TrimSpace(key) != "url" {
			continue
		}
		page := githubPage(strings.TrimSpace(value))
		if page == "" {
			continue
		}
		if remote == "origin" {
			return page + "/security/dependabot"
		}
		if first == "" {
			first = page
		}
	}
	if first == "" {
		return ""
	}
	return first + "/security/dependabot"
}

// githubPage returns https://github.com/<owner>/<repo> for a GitHub remote
// URL in the https, ssh or scp form (git@github.com:owner/repo.git), else "".
func githubPage(remote string) string {
	var host, path string
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return ""
		}
		host, path = u.Hostname(), u.Path
	} else {
		h, p, ok := strings.Cut(remote, ":")
		if !ok {
			return ""
		}
		if i := strings.LastIndex(h, "@"); i >= 0 {
			h = h[i+1:]
		}
		host, path = h, p
	}
	if !strings.EqualFold(host, "github.com") && !strings.EqualFold(host, "www.github.com") {
		return ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	owner, repo, ok := strings.Cut(path, "/")
	if !ok || !githubOwnerRe.MatchString(owner) || !githubRepoRe.MatchString(repo) || repo == "." || repo == ".." {
		return ""
	}
	return "https://github.com/" + owner + "/" + repo
}
