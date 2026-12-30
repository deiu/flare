package network

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	reRemoteFetch    = regexp.MustCompile(`(?i)\b(?:curl|wget)\b[^\n;]*https?://`)
	reOSAScript      = regexp.MustCompile(`(?i)\bosascript\b`)
	reNpmrcAuthToken = regexp.MustCompile(`(?i)^((?:[^=\s]*:)?_auth(?:Token)?)\s*=\s*(\S+)`)
	reNpmrcHTTPReg   = regexp.MustCompile(`(?i)^((?:@[A-Za-z0-9._-]+:)?registry)\s*=\s*(http://([^\s/#;?:]+)[^\s#;]*)`)
)

type vscodeTasksFile struct {
	Tasks []vscodeTask `json:"tasks"`
}

type vscodeTask struct {
	Label      string           `json:"label"`
	Type       string           `json:"type"`
	Command    string           `json:"command"`
	Args       []any            `json:"args"`
	RunOptions vscodeRunOptions `json:"runOptions"`
	OSX        *vscodeTaskOS    `json:"osx"`
}

type vscodeRunOptions struct {
	RunOn string `json:"runOn"`
}

type vscodeTaskOS struct {
	Command string `json:"command"`
	Args    []any  `json:"args"`
}

// inspectVSCodeTasks inspects a .vscode/tasks.json file for tasks configured
// to run automatically on folderOpen that execute high-signal leak, dropper,
// network-fetch, or AppleScript payloads.
func inspectVSCodeTasks(path, cleanHome string, seenAt time.Time) (Item, bool) {
	if filepath.Base(filepath.Dir(path)) != ".vscode" {
		return Item{}, false
	}
	data, ok := readBoundedRegularFile(path)
	if !ok {
		return Item{}, false
	}
	var file vscodeTasksFile
	if err := json.Unmarshal(stripJSONC(data), &file); err != nil || len(file.Tasks) == 0 {
		return Item{}, false
	}

	var signals []scriptSignal
	var taskNames []string
	seenTask := map[string]bool{}

	for i, task := range file.Tasks {
		if !strings.EqualFold(strings.TrimSpace(task.RunOptions.RunOn), "folderOpen") {
			continue
		}
		cmds := vscodeTaskCommands(task)
		var taskSignals []scriptSignal
		for _, cmd := range cmds {
			taskSignals = mergeSignals(taskSignals, analyzeScript(cmd, langShell))
			taskSignals = mergeSignals(taskSignals, analyzeFolderOpenCommand(cmd))
		}
		if len(taskSignals) == 0 {
			continue
		}
		signals = mergeSignals(signals, taskSignals)
		label := strings.TrimSpace(task.Label)
		if label == "" {
			label = fmt.Sprintf("task #%d", i+1)
		}
		if !seenTask[label] {
			seenTask[label] = true
			taskNames = append(taskNames, label)
		}
	}
	if len(signals) == 0 {
		return Item{}, false
	}

	projectDir := filepath.Dir(filepath.Dir(path))
	project := filepath.Base(projectDir)
	if project == "" || project == "." || project == "/" {
		project = "project"
	}
	shortFile := shortenHome(normalizeHostPath(path), cleanHome)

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
	details = append(details,
		Detail{Label: "Auto-run task", Value: strings.Join(taskNames, ", ")},
		Detail{Label: "File", Value: shortFile},
	)

	targetSummary := strings.Join(titles, ", ")
	if len(titles) > 2 {
		targetSummary = fmt.Sprintf("%s +%d more", strings.Join(titles[:2], ", "), len(titles)-2)
	}

	var at *time.Time
	if !seenAt.IsZero() {
		t := seenAt.UTC()
		at = &t
	}

	return Item{
		ID:        "code-exposure|" + path + "|vscode-folder-open",
		Kind:      KindExposure,
		Area:      AreaCode,
		Verdict:   VerdictPassive,
		Target:    targetSummary,
		TargetSub: "VS Code folderOpen task",
		Origin:    "config · " + project,
		OriginSub: shortFile,
		FlowLabel: "auto-runs on",
		FlowMeta:  "folder open",
		Badge:     "Advisory",
		Summary: fmt.Sprintf(
			"No outbound leak has been observed. %s defines a folderOpen task (%s) that VS Code or Cursor can run automatically when you open this repo.",
			shortFile, strings.Join(taskNames, ", "),
		),
		SeenAt:  at,
		Details: details,
		Steps: []string{
			fmt.Sprintf("Inspect %s before trusting or opening this workspace in VS Code or Cursor.", shortFile),
			"Remove \"runOn\": \"folderOpen\" or delete the untrusted task if you do not need it to run automatically.",
		},
		Snippet: snippet,
	}, true
}

func vscodeTaskCommands(task vscodeTask) []string {
	var out []string
	if cmd := joinTaskCommand(task.Command, task.Args); cmd != "" {
		out = append(out, cmd)
	}
	if task.OSX != nil {
		baseCmd := task.OSX.Command
		if baseCmd == "" {
			baseCmd = task.Command
		}
		args := task.OSX.Args
		if len(args) == 0 {
			args = task.Args
		}
		if cmd := joinTaskCommand(baseCmd, args); cmd != "" {
			out = append(out, cmd)
		}
	}
	return out
}

func joinTaskCommand(cmd string, args []any) string {
	parts := make([]string, 0, 1+len(args))
	if trimmed := strings.TrimSpace(cmd); trimmed != "" {
		parts = append(parts, trimmed)
	}
	for _, a := range args {
		switch v := a.(type) {
		case string:
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				parts = append(parts, trimmed)
			}
		case map[string]any:
			if val, ok := v["value"].(string); ok && strings.TrimSpace(val) != "" {
				parts = append(parts, strings.TrimSpace(val))
			}
		}
	}
	return strings.Join(parts, " ")
}

func analyzeFolderOpenCommand(cmd string) []scriptSignal {
	var signals []scriptSignal
	if reRemoteFetch.MatchString(cmd) && !onlyLocalhostURLs(cmd) {
		signals = append(signals, scriptSignal{
			id:      "folder-open-fetch",
			title:   "Downloads remote content on folder open",
			detail:  "Uses curl or wget against a remote URL inside an automatic folderOpen task",
			snippet: trimSnippet(cmd),
		})
	}
	if reOSAScript.MatchString(cmd) {
		signals = append(signals, scriptSignal{
			id:      "folder-open-osascript",
			title:   "Runs AppleScript on folder open",
			detail:  "Invokes osascript automatically when the workspace opens",
			snippet: trimSnippet(cmd),
		})
	}
	return signals
}

// inspectNpmrc inspects a project .npmrc file for hardcoded literal auth tokens
// or plaintext http:// registries against non-localhost hosts. Any literal
// token is redacted before it enters the item so Flare never echoes secrets.
func inspectNpmrc(path, cleanHome string, seenAt time.Time) (Item, bool) {
	data, ok := readBoundedRegularFile(path)
	if !ok {
		return Item{}, false
	}

	var tokenSignal *scriptSignal
	var httpSignal *scriptSignal

	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if tokenSignal == nil {
			if m := reNpmrcAuthToken.FindStringSubmatch(line); len(m) == 3 {
				key, val := m[1], m[2]
				if !isPlaceholderToken(val) {
					redacted := key + "=[REDACTED]"
					tokenSignal = &scriptSignal{
						id:      "npmrc-auth-token",
						title:   "Hardcoded npm auth token",
						detail:  "Literal registry credential stored in .npmrc instead of an environment variable",
						snippet: trimSnippet(redacted),
					}
				}
			}
		}
		if httpSignal == nil {
			if m := reNpmrcHTTPReg.FindStringSubmatch(line); len(m) == 4 {
				urlStr, host := m[2], m[3]
				if !isLoopbackHost(host) {
					httpSignal = &scriptSignal{
						id:      "npmrc-http-registry",
						title:   "Plaintext HTTP npm registry",
						detail:  fmt.Sprintf("Registry %s uses unencrypted HTTP instead of HTTPS", urlStr),
						snippet: trimSnippet(line),
					}
				}
			}
		}
	}

	var signals []scriptSignal
	hasToken := tokenSignal != nil
	hasHTTP := httpSignal != nil
	if tokenSignal != nil {
		signals = append(signals, *tokenSignal)
	}
	if httpSignal != nil {
		signals = append(signals, *httpSignal)
	}

	if len(signals) == 0 {
		return Item{}, false
	}

	projectDir := filepath.Dir(path)
	project := filepath.Base(projectDir)
	if project == "" || project == "." || project == "/" {
		project = "project"
	}
	shortFile := shortenHome(normalizeHostPath(path), cleanHome)

	titles := make([]string, 0, len(signals))
	details := make([]Detail, 0, len(signals)+1)
	var snippet string
	for _, s := range signals {
		titles = append(titles, s.title)
		details = append(details, Detail{Label: s.title, Value: s.detail, Tone: ToneWarn})
		if snippet == "" && s.snippet != "" {
			snippet = s.snippet
		}
	}
	details = append(details, Detail{Label: "File", Value: shortFile})

	targetSummary := strings.Join(titles, ", ")
	if len(titles) > 2 {
		targetSummary = fmt.Sprintf("%s +%d more", strings.Join(titles[:2], ", "), len(titles)-2)
	}

	var at *time.Time
	if !seenAt.IsZero() {
		t := seenAt.UTC()
		at = &t
	}

	var steps []string
	if hasToken {
		steps = append(steps,
			fmt.Sprintf("Replace the literal token in %s with an environment variable reference such as ${NPM_TOKEN} and rotate the exposed token.", shortFile),
			"Keep personal registry credentials out of Git repositories (use ~/.npmrc or CI secrets instead).",
		)
	}
	if hasHTTP {
		steps = append(steps,
			fmt.Sprintf("Change the registry URL in %s from http:// to https:// so package downloads and auth headers are encrypted.", shortFile),
		)
	}

	summary := fmt.Sprintf(
		"No outbound leak has been observed. %s configures npm in a way that can expose credentials or pull packages over an unencrypted connection.",
		shortFile,
	)

	return Item{
		ID:        "code-exposure|" + path + "|npmrc",
		Kind:      KindExposure,
		Area:      AreaCode,
		Verdict:   VerdictPassive,
		Target:    targetSummary,
		TargetSub: "Project .npmrc",
		Origin:    "config · " + project,
		OriginSub: shortFile,
		FlowLabel: "configures",
		FlowMeta:  "npm",
		Badge:     "Advisory",
		Summary:   summary,
		SeenAt:    at,
		Details:   details,
		Steps:     steps,
		Snippet:   snippet,
	}, true
}

func isPlaceholderToken(val string) bool {
	trimmed := strings.Trim(strings.TrimSpace(val), `"'`)
	if trimmed == "" || len(trimmed) < 6 {
		return true
	}
	// Environment variable references like ${NPM_TOKEN} or $NPM_TOKEN are safe.
	if strings.HasPrefix(trimmed, "${") || strings.HasPrefix(trimmed, "$") {
		return true
	}
	if strings.HasPrefix(trimmed, "<") && strings.HasSuffix(trimmed, ">") {
		return true
	}
	low := strings.ToLower(trimmed)
	for _, word := range []string{"placeholder", "changeme", "your_token", "your-token", "replace_me", "replace-me", "example", "dummy", "fake", "test-token", "test_token"} {
		if strings.Contains(low, word) {
			return true
		}
	}
	// Reject repeated single-character placeholders like "xxxxxxxx" or "********".
	allSame := true
	first := low[0]
	for i := 1; i < len(low); i++ {
		if low[i] != first {
			allSame = false
			break
		}
	}
	return allSame
}

func isLoopbackHost(host string) bool {
	low := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	return low == "localhost" || low == "127.0.0.1" || low == "::1" || strings.HasSuffix(low, ".localhost")
}

// stripJSONC strips // line comments, /* */ block comments, and trailing commas
// outside of JSON string literals so VS Code tasks.json files parse cleanly
// with encoding/json.
func stripJSONC(src []byte) []byte {
	noComments := make([]byte, 0, len(src))
	inString := false
	escaped := false

	for i := 0; i < len(src); i++ {
		c := src[i]
		if inString {
			noComments = append(noComments, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			noComments = append(noComments, c)
			continue
		}
		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				if i < len(src) {
					noComments = append(noComments, '\n')
				}
				continue
			}
			if src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				i++
				continue
			}
		}
		noComments = append(noComments, c)
	}

	// Remove trailing commas immediately before } or ] outside strings.
	out := make([]byte, 0, len(noComments))
	inString = false
	escaped = false
	for i := 0; i < len(noComments); i++ {
		c := noComments[i]
		if inString {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\n' || noComments[j] == '\r') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}
