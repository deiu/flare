package agent

// This file prints the configuration that connects the common agents to the
// MCP server (engine design 12.3). Flare does not edit the agents' files: the
// person pastes the lines, so nothing changes without them.

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// AgentSnippets are the configuration entries for one engine path.
//
// The JSON tags are a contract with the Flare app, which reads
// `flare-engine agent setup --format json` to show one agent at a time
// (R700); app/Tests/FlareKitTests/Fixtures/agent-setup.json is the shared
// example that both sides test against.
type AgentSnippets struct {
	ClaudeCode string `json:"claude_code"` // a shell command, for every project of the user
	Cursor     string `json:"cursor"`      // a JSON object for ~/.cursor/mcp.json
	Codex      string `json:"codex"`       // a TOML table for ~/.codex/config.toml
	GrokBuild  string `json:"grok_build"`  // a shell command, writing ~/.grok/config.toml for every project of the user
}

// Snippets returns the entries that start `<path> mcp`. The path is quoted
// for each format, because an install folder can hold a space.
func Snippets(path string) AgentSnippets {
	quoted, _ := json.Marshal(path)
	return AgentSnippets{
		ClaudeCode: "claude mcp add --scope user flare -- " + shellQuote(path) + " mcp",
		Cursor:     fmt.Sprintf("{\n  \"mcpServers\": {\n    \"flare\": {\n      \"command\": %s,\n      \"args\": [\"mcp\"]\n    }\n  }\n}", quoted),
		// A JSON string is a valid TOML basic string for every path: both
		// escape the quote, the backslash and the control characters.
		Codex: fmt.Sprintf("[mcp_servers.flare]\ncommand = %s\nargs = [\"mcp\"]", quoted),
		// `grok mcp add` writes to ~/.grok/config.toml (user scope) by default.
		GrokBuild: "grok mcp add flare -- " + shellQuote(path) + " mcp",
	}
}

// Setup prints the four entries for the engine at path. It writes no file.
func Setup(w io.Writer, path string) error {
	s := Snippets(path)
	_, err := fmt.Fprintf(w, `Connect your agent to Flare with one of these. Flare does not edit these files.

Claude Code (run in a terminal):

%s

Cursor (add to ~/.cursor/mcp.json):

%s

Codex and ChatGPT desktop (add to ~/.codex/config.toml):

%s

Grok Build (run in a terminal; for the Agents Window, use the Cursor setup above):

%s

The agent gets no data until agent access is on (in Settings, Agent Access, of the Flare app, or with: flare-engine agent enable).
`, s.ClaudeCode, s.Cursor, s.Codex, s.GrokBuild)
	return err
}

// shellQuote quotes s for a POSIX shell when it holds anything but plain path
// characters.
func shellQuote(s string) string {
	plain := s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+:@", r))
	}) < 0
	if plain {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
