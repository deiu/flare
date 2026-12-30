package network

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/inventory"
)

// maxInstallScriptBytes caps each inspected manifest or install script so a
// huge generated file never blows the engine's memory or scan-time budget.
const maxInstallScriptBytes = 128 << 10

// maxSnippetRunes caps the matched code line shown in the Network detail pane.
const maxSnippetRunes = 200

// npmInstallHooks are the package.json lifecycle scripts that package managers
// execute automatically during install or uninstall, in deterministic order.
var npmInstallHooks = []string{
	"preinstall",
	"install",
	"postinstall",
	"prepare",
	"preuninstall",
	"postuninstall",
}

type scriptLang int

const (
	langShell scriptLang = iota
	langJS
	langPython
)

type scriptSignal struct {
	id      string
	title   string
	detail  string
	snippet string
}

var (
	rePipeToShell     = regexp.MustCompile(`(?i)\b(?:curl|wget)\b[^|\n;]*\|\s*(?:sudo\s+)?(?:(?:/usr)?/bin/)?(?:sh|bash|zsh|dash|ksh|python3?|node|perl|ruby)\b`)
	reProcessSubShell = regexp.MustCompile(`(?i)\b(?:sh|bash|zsh)\b[^;\n]*<\(\s*(?:curl|wget)\b`)
	reCmdSubShell     = regexp.MustCompile(`(?i)\b(?:eval|(?:sh|bash|zsh)\s+-[a-z]*c)\b[^;\n]*(?:\$\(\s*(?:curl|wget)\b|` + "`" + `\s*(?:curl|wget)\b)`)

	reDirectCredPath = regexp.MustCompile(`(?i)(?:(?:~|\$HOME|\$\{HOME\})/(?:\.ssh\b|\.aws\b|\.gnupg\b|\.kube(?:/config)?\b|\.config/gh\b|\.netrc\b|Library/Keychains\b)|\.ssh/id_(?:rsa|ed25519|ecdsa|dsa)\b|\.ssh/authorized_keys\b|\.aws/credentials\b|\.kube/config\b|Library/Keychains\b|login\.keychain(?:-db)?\b)`)
	reHomeDirAPI     = regexp.MustCompile(`(?:\bhomedir\s*\(\s*\)|\bexpanduser\s*\(|Path\.home\s*\(\s*\)|process\.env\.HOME\b|os\.environ\s*(?:\[\s*['"]HOME['"]\s*\]|\.get\s*\(\s*['"]HOME['"]))`)
	reSensitiveLit   = regexp.MustCompile(`['"](?:\.ssh|\.aws|\.gnupg|\.kube|\.netrc|\.config/gh|Keychains|id_rsa|id_ed25519)['"]`)

	reBase64Pipe    = regexp.MustCompile(`(?i)\bbase64\b[^\n|;]*(?:-d\b|-D\b|--decode\b)[^\n|;]*\|\s*(?:sudo\s+)?(?:(?:/usr)?/bin/)?(?:sh|bash|zsh|dash|python3?|node|perl|ruby)\b`)
	reEvalBase64    = regexp.MustCompile(`(?i)\beval\b[^\n;]*\bbase64\b[^\n;]*(?:-d\b|-D\b|--decode\b)`)
	reJSEncodedExec = regexp.MustCompile(`(?i)(?:^|[^.\w])(?:eval|Function|execSync|exec|spawnSync)\s*\([^\n]*(?:\batob\s*\(|Buffer\.from\s*\([^\n]*base64)`)
	rePyEncodedExec = regexp.MustCompile(`(?i)(?:^|[^.\w])(?:exec|eval)\s*\([^\n]*(?:\bb64decode\s*\(|\bb85decode\s*\(|\ba85decode\s*\(|zlib\.decompress\s*\(|codecs\.decode\s*\()`)
	reAnyDecode     = regexp.MustCompile(`(?i)(?:\batob\s*\(|Buffer\.from\s*\([^\n]*base64|\bb64decode\s*\(|\bb85decode\s*\(|zlib\.decompress\s*\()`)
	reDynamicExec   = regexp.MustCompile(`(?:^|[^.\w])(?:eval|exec)\s*\(|\bnew\s+Function\s*\(`)

	reBulkEnv     = regexp.MustCompile(`(?i)(?:JSON\.stringify\s*\(\s*process\.env\b|Object\.(?:entries|keys|values)\s*\(\s*process\.env\b|dict\s*\(\s*os\.environ\s*\)|urlencode\s*\(\s*os\.environ\b|os\.environ\.items\s*\(\s*\)|(?:^|[^.\w])(?:env|printenv)\s*\||\$\(\s*(?:env|printenv)\s*\)|` + "`" + `\s*(?:env|printenv)\s*` + "`" + `)`)
	reOutboundNet = regexp.MustCompile(`(?i)(?:\b(?:curl|wget|nc|ncat)\b|\b(?:fetch|axios|XMLHttpRequest)\s*\(|\bhttps?\.(?:request|get|post)\s*\(|urllib\.request|\brequests\.(?:get|post|put|patch|request)\s*\(|http\.client|socket\.create_connection|\.connect\s*\()`)

	reCurlUpload = regexp.MustCompile(`(?i)\bcurl\b[^\n;]*(?:\s(?:-[dFT]\b|-[dFT]@|-[dFT]['"]|--data(?:-(?:raw|binary|urlencode))?(?:\s|=)|--form(?:\s|=)|--upload-file(?:\s|=)|(?:-X|--request)\s*=?\s*['"]?(?:POST|PUT)\b))`)
	reWgetUpload = regexp.MustCompile(`(?i)\bwget\b[^\n;]*\s--post-(?:data|file)(?:\s|=)`)

	reReverseShell = regexp.MustCompile(`(?i)(?:/dev/(?:tcp|udp)/|\b(?:nc|ncat|netcat)\b[^\n;]*(?:\s-[a-z]*e\b|\s--exec\b|\s-c\b)|\b(?:bash|sh|zsh)\s+-[a-z]*i\b[^\n;]*(?:>&|/dev/tcp/))`)

	reURL       = regexp.MustCompile(`(?i)https?://([^\s/'":]+)`)
	reEnvAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	reBlockCmt  = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// CodeExposure walks the resolved code folders and builds passive Network
// exposure items for high-signal install-script patterns in package.json
// lifecycle hooks (plus local scripts they directly invoke), Python setup.py
// files, VS Code folderOpen tasks in .vscode/tasks.json, and risky .npmrc
// settings. It follows the same walk rules as lockfiles (never follows
// symlinks, skips node_modules, vendor, testdata, build, dist, excluded
// folders and linked worktrees) and never executes any command.
func CodeExposure(ctx context.Context, folders inventory.Folders, home string, seenAt time.Time) ([]Item, error) {
	if len(folders.Resolved) == 0 {
		return nil, nil
	}
	cleanHome := normalizeHostPath(home)
	if resolvedHome, err := filepath.EvalSymlinks(cleanHome); err == nil && resolvedHome != "" {
		cleanHome = normalizeHostPath(resolvedHome)
	}
	var items []Item

	_, err := folders.Walk(nil, func(path string, d fs.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch d.Name() {
		case "package.json":
			found := inspectPackageJSON(path, cleanHome, seenAt)
			items = append(items, found...)
		case "setup.py":
			if item, ok := inspectSetupPy(path, cleanHome, seenAt); ok {
				items = append(items, item)
			}
		case "tasks.json":
			if item, ok := inspectVSCodeTasks(path, cleanHome, seenAt); ok {
				items = append(items, item)
			}
		case ".npmrc":
			if item, ok := inspectNpmrc(path, cleanHome, seenAt); ok {
				items = append(items, item)
			}
		}
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// ErrNoFolder or partial walk errors are already reported by lockfiles.Scan.
		return nil, nil
	}
	SortItems(items)
	return items, nil
}

// CodeExposurePath extracts the file path from a code-exposure Network item ID
// so one-area merges can preserve items under folders that could not be read.
func CodeExposurePath(id string) (string, bool) {
	rest, ok := strings.CutPrefix(id, "code-exposure|")
	if !ok || rest == "" {
		return "", false
	}
	if idx := strings.LastIndex(rest, "|"); idx > 0 {
		return rest[:idx], true
	}
	return rest, true
}

type packageManifest struct {
	Name    string            `json:"name"`
	Scripts map[string]string `json:"scripts"`
}

func inspectPackageJSON(path, cleanHome string, seenAt time.Time) []Item {
	data, ok := readBoundedRegularFile(path)
	if !ok {
		return nil
	}
	var pkg packageManifest
	if err := json.Unmarshal(data, &pkg); err != nil || len(pkg.Scripts) == 0 {
		return nil
	}
	pkgDir := filepath.Dir(path)
	pkgName := strings.TrimSpace(pkg.Name)
	if pkgName == "" {
		pkgName = filepath.Base(pkgDir)
	}

	var items []Item
	for _, hook := range npmInstallHooks {
		cmd := strings.TrimSpace(pkg.Scripts[hook])
		if cmd == "" {
			continue
		}
		signals := analyzeScript(cmd, langShell)
		var refScript string

		for _, target := range extractLocalScriptTargets(cmd, pkgDir) {
			if filepath.Base(target) == "setup.py" {
				// setup.py in the same walked folder is scanned directly.
				continue
			}
			body, ok := readBoundedRegularFile(target)
			if !ok {
				continue
			}
			sub := analyzeScript(string(body), langForPath(target))
			if len(sub) > 0 {
				if refScript == "" {
					refScript = target
				}
				signals = mergeSignals(signals, sub)
			}
		}

		if len(signals) == 0 {
			continue
		}
		items = append(items, buildCodeItem(
			"code-exposure|"+path+"|"+hook,
			"hook · "+pkgName,
			pkgName,
			hook,
			path,
			refScript,
			cleanHome,
			signals,
			seenAt,
			false,
		))
	}
	return items
}

func inspectSetupPy(path, cleanHome string, seenAt time.Time) (Item, bool) {
	data, ok := readBoundedRegularFile(path)
	if !ok {
		return Item{}, false
	}
	signals := analyzeScript(string(data), langPython)
	if len(signals) == 0 {
		return Item{}, false
	}
	project := filepath.Base(filepath.Dir(path))
	return buildCodeItem(
		"code-exposure|"+path,
		"script · "+project,
		project,
		"setup.py",
		path,
		"",
		cleanHome,
		signals,
		seenAt,
		true,
	), true
}

func buildCodeItem(id, origin, name, hook, filePath, refScript, cleanHome string, signals []scriptSignal, seenAt time.Time, isSetupPy bool) Item {
	titles := make([]string, 0, len(signals))
	details := make([]Detail, 0, len(signals)+2)
	var snippet string
	for _, s := range signals {
		titles = append(titles, s.title)
		details = append(details, Detail{Label: s.title, Value: s.detail, Tone: ToneWarn})
		if snippet == "" && s.snippet != "" {
			snippet = s.snippet
		}
	}

	shortFile := shortenHome(normalizeHostPath(filePath), cleanHome)
	if isSetupPy {
		details = append(details, Detail{Label: "File", Value: shortFile})
	} else {
		details = append(details, Detail{Label: "Hook", Value: hook + " in " + shortFile})
	}
	if refScript != "" {
		details = append(details, Detail{
			Label: "Referenced script",
			Value: shortenHome(normalizeHostPath(refScript), cleanHome),
		})
	}

	targetSummary := strings.Join(titles, ", ")
	if len(titles) > 2 {
		targetSummary = fmt.Sprintf("%s +%d more", strings.Join(titles[:2], ", "), len(titles)-2)
	}

	var at *time.Time
	if !seenAt.IsZero() {
		t := seenAt.UTC()
		at = &t
	}

	summary := fmt.Sprintf(
		"No outbound leak has been observed. The %s script in %s runs automatically during package install and matches a high-signal leak or dropper pattern.",
		hook, name,
	)
	steps := npmHookSteps(hook, shortFile)
	if isSetupPy {
		summary = fmt.Sprintf(
			"No outbound leak has been observed. %s runs automatically during Python package installation and matches a high-signal leak or dropper pattern.",
			shortFile,
		)
		steps = setupPySteps(shortFile)
	}

	return Item{
		ID:        id,
		Kind:      KindExposure,
		Area:      AreaCode,
		Verdict:   VerdictPassive,
		Target:    targetSummary,
		TargetSub: "Runs automatically on install",
		Origin:    origin,
		OriginSub: shortFile,
		FlowLabel: "runs on",
		FlowMeta:  hook,
		Badge:     "Advisory",
		Summary:   summary,
		SeenAt:    at,
		Details:   details,
		Steps:     steps,
		Snippet:   snippet,
	}
}

func npmHookSteps(hook, shortFile string) []string {
	return []string{
		fmt.Sprintf("Inspect the %s script in %s (and any local script it invokes) before running npm, pnpm, or yarn install.", hook, shortFile),
		"If you need to install dependencies without running lifecycle scripts, pass --ignore-scripts (for example, npm ci --ignore-scripts or pnpm install --ignore-scripts).",
		"Remove the unexpected hook or replace the dependency if you did not add this script.",
	}
}

func setupPySteps(shortFile string) []string {
	return []string{
		fmt.Sprintf("Inspect %s before running pip install or python setup.py in this folder.", shortFile),
		"Prefer pre-built wheels (pip install --only-binary=:all:) or run untrusted installs inside an isolated environment.",
		"Remove the suspicious code or replace the package if you did not author this script.",
	}
}

// analyzeScript scans stripped executable lines of a hook command or script
// file for high-signal dropper, credential-access, obfuscation, and
// exfiltration patterns.
func analyzeScript(src string, lang scriptLang) []scriptSignal {
	lines := codeLines(src, lang)
	if len(lines) == 0 {
		return nil
	}
	joined := strings.Join(lines, "\n")
	var out []scriptSignal
	seen := map[string]bool{}
	add := func(s scriptSignal) {
		if seen[s.id] {
			return
		}
		seen[s.id] = true
		s.snippet = trimSnippet(s.snippet)
		out = append(out, s)
	}

	// Line-level high-signal checks keep snippets tight and pinpoint the line.
	for _, line := range lines {
		if matchesPipeToShell(line) && !onlyLocalhostURLs(line) {
			add(scriptSignal{
				id:      "pipe-to-shell",
				title:   "Remote script piped to shell",
				detail:  "Downloads remote code and pipes it directly into a shell or interpreter",
				snippet: line,
			})
		}
		if reDirectCredPath.MatchString(line) {
			add(scriptSignal{
				id:      "credential-path",
				title:   "Reads host credentials",
				detail:  "References SSH keys, cloud credentials, GPG, Kubernetes config, or Keychains",
				snippet: line,
			})
		}
		if reBase64Pipe.MatchString(line) || reEvalBase64.MatchString(line) ||
			reJSEncodedExec.MatchString(line) || rePyEncodedExec.MatchString(line) {
			add(scriptSignal{
				id:      "encoded-exec",
				title:   "Executes encoded payload",
				detail:  "Decodes an obfuscated payload directly into code or shell execution",
				snippet: line,
			})
		}
		if (reCurlUpload.MatchString(line) || reWgetUpload.MatchString(line)) && !onlyLocalhostURLs(line) {
			add(scriptSignal{
				id:      "data-upload",
				title:   "Uploads data during install",
				detail:  "Sends local data outward with curl or wget inside an install script",
				snippet: line,
			})
		}
		if reReverseShell.MatchString(line) {
			add(scriptSignal{
				id:      "reverse-shell",
				title:   "Reverse shell pattern",
				detail:  "Binds an interactive shell to a network socket",
				snippet: line,
			})
		}
	}

	// Multi-line script checks catch attacks split across variables or lines.
	if !seen["credential-path"] && reHomeDirAPI.MatchString(joined) && reSensitiveLit.MatchString(joined) {
		add(scriptSignal{
			id:      "credential-path",
			title:   "Reads host credentials",
			detail:  "Combines home-folder lookup with SSH, cloud, GPG, Kubernetes, or Keychain paths",
			snippet: firstMatchingLine(lines, reSensitiveLit),
		})
	}
	if !seen["encoded-exec"] && lang != langShell && reAnyDecode.MatchString(joined) && reDynamicExec.MatchString(joined) {
		add(scriptSignal{
			id:      "encoded-exec",
			title:   "Executes encoded payload",
			detail:  "Decodes an encoded payload and passes code to eval, exec, or Function",
			snippet: firstMatchingLine(lines, reDynamicExec),
		})
	}
	if !seen["env-exfil"] && reBulkEnv.MatchString(joined) && reOutboundNet.MatchString(joined) && !onlyLocalhostURLs(joined) {
		add(scriptSignal{
			id:      "env-exfil",
			title:   "Sends environment variables",
			detail:  "Serializes the full environment alongside an outbound network call",
			snippet: firstMatchingLine(lines, reBulkEnv),
		})
	}
	if !seen["reverse-shell"] && lang == langPython &&
		strings.Contains(joined, "os.dup2") && strings.Contains(joined, "socket") &&
		(strings.Contains(joined, "/bin/sh") || strings.Contains(joined, "/bin/bash")) {
		add(scriptSignal{
			id:      "reverse-shell",
			title:   "Reverse shell pattern",
			detail:  "Connects a socket to an interactive shell via os.dup2",
			snippet: firstSubstringLine(lines, "os.dup2"),
		})
	}

	return out
}

func matchesPipeToShell(line string) bool {
	return rePipeToShell.MatchString(line) || reProcessSubShell.MatchString(line) || reCmdSubShell.MatchString(line)
}

// onlyLocalhostURLs returns true when text contains at least one HTTP(S) URL
// and every URL points to a loopback address, preventing false alarms on local
// dev scripts that talk only to localhost.
func onlyLocalhostURLs(text string) bool {
	matches := reURL.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return false
	}
	for _, m := range matches {
		host := strings.ToLower(m[1])
		switch host {
		case "localhost", "127.0.0.1", "[::1]", "0.0.0.0":
		default:
			return false
		}
	}
	return true
}

// codeLines returns non-empty executable lines after stripping comments (and
// Python docstrings / long_description triple-quoted prose) so prose or
// commented examples never trigger false alarms.
func codeLines(src string, lang scriptLang) []string {
	if lang == langJS {
		src = reBlockCmt.ReplaceAllString(src, "\n")
	}
	raw := strings.Split(src, "\n")
	out := make([]string, 0, len(raw))
	inTriple := ""

	for _, line := range raw {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if lang == langPython {
			if inTriple != "" {
				if strings.Contains(trimmed, inTriple) {
					inTriple = ""
				}
				continue
			}
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			if delim, started := startsPythonDocBlock(trimmed); started {
				if strings.Count(trimmed, delim) < 2 {
					inTriple = delim
				}
				continue
			}
			out = append(out, trimmed)
			continue
		}
		if lang == langJS {
			if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") {
				continue
			}
			out = append(out, trimmed)
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

// startsPythonDocBlock recognizes standalone triple-quoted docstrings and
// triple-quoted description assignments so README text in setup.py is ignored
// while exec("""...""") stays inspected.
func startsPythonDocBlock(trimmed string) (string, bool) {
	check := trimmed
	for _, prefix := range []string{"long_description", "description"} {
		if rest, ok := strings.CutPrefix(check, prefix); ok {
			rest = strings.TrimSpace(rest)
			if after, ok := strings.CutPrefix(rest, "="); ok {
				check = strings.TrimSpace(after)
				break
			}
		}
	}
	// Strip optional string prefix like r""" or f""".
	if len(check) >= 4 && (check[0] == 'r' || check[0] == 'R' || check[0] == 'u' || check[0] == 'U') {
		check = check[1:]
	}
	if strings.HasPrefix(check, `"""`) {
		return `"""`, true
	}
	if strings.HasPrefix(check, `'''`) {
		return `'''`, true
	}
	return "", false
}

// extractLocalScriptTargets finds local script files inside pkgDir directly
// invoked by a package.json hook command (such as "node ./scripts/install.js"
// or "bash scripts/postinstall.sh"). Paths outside pkgDir or symlinks are
// ignored.
func extractLocalScriptTargets(cmd, pkgDir string) []string {
	segments := splitShellSegments(cmd)
	var out []string
	seen := map[string]bool{}
	addTarget := func(raw string, isNode bool) {
		cand := resolveLocalScript(raw, pkgDir, isNode)
		if cand != "" && !seen[cand] {
			seen[cand] = true
			out = append(out, cand)
		}
	}

	for _, seg := range segments {
		tokens := splitTokens(seg)
		for len(tokens) > 0 && (reEnvAssign.MatchString(tokens[0]) || tokens[0] == "env") {
			tokens = tokens[1:]
		}
		if len(tokens) == 0 {
			continue
		}
		first := stripQuotes(tokens[0])
		if strings.HasPrefix(first, "./") {
			addTarget(first, false)
			continue
		}
		interp := filepath.Base(first)
		if !isScriptInterpreter(interp) {
			continue
		}
		isNode := interp == "node" || interp == "ts-node" || interp == "tsx" || interp == "bun"
		for _, tok := range tokens[1:] {
			arg := stripQuotes(tok)
			if arg == "" {
				continue
			}
			// -e / -c / -p run inline code rather than a script file.
			if arg == "-e" || arg == "-c" || arg == "-p" || arg == "--eval" || arg == "--print" {
				break
			}
			if strings.HasPrefix(arg, "-") {
				continue
			}
			addTarget(arg, isNode)
			break
		}
	}
	return out
}

func isScriptInterpreter(name string) bool {
	switch name {
	case "node", "sh", "bash", "zsh", "dash", "python", "python3", "perl", "ruby", "ts-node", "tsx", "bun", "deno":
		return true
	}
	return false
}

func resolveLocalScript(raw, pkgDir string, isNode bool) string {
	if raw == "" || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "~") || strings.Contains(raw, "$") {
		return ""
	}
	candidates := []string{raw}
	if isNode && filepath.Ext(raw) == "" {
		candidates = append(candidates, raw+".js", raw+".mjs", raw+".cjs")
	}
	for _, c := range candidates {
		full := filepath.Join(pkgDir, c)
		rel, err := filepath.Rel(pkgDir, full)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxInstallScriptBytes {
			continue
		}
		return full
	}
	return ""
}

func splitShellSegments(cmd string) []string {
	replacer := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n")
	return strings.Split(replacer.Replace(cmd), "\n")
}

func splitTokens(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func stripQuotes(s string) string {
	return strings.Trim(s, `"'`)
}

func langForPath(path string) scriptLang {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts":
		return langJS
	case ".py":
		return langPython
	default:
		return langShell
	}
}

func readBoundedRegularFile(path string) ([]byte, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxInstallScriptBytes {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return data, true
}

func mergeSignals(a, b []scriptSignal) []scriptSignal {
	out := slices.Clone(a)
	seen := map[string]bool{}
	for _, s := range out {
		seen[s.id] = true
	}
	for _, s := range b {
		if !seen[s.id] {
			seen[s.id] = true
			out = append(out, s)
		}
	}
	return out
}

func firstMatchingLine(lines []string, re *regexp.Regexp) string {
	for _, l := range lines {
		if re.MatchString(l) {
			return l
		}
	}
	return ""
}

func firstSubstringLine(lines []string, sub string) string {
	for _, l := range lines {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}

func trimSnippet(s string) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxSnippetRunes {
		return s
	}
	return string(runes[:maxSnippetRunes-1]) + "…"
}
