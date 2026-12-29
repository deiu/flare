package agent

// This file holds the MCP server: the transport, the tool registry and the
// shape of every tool result (engine design 12.3).

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/deiu/flare/internal/engine"
)

// PrivacyNote goes with every tool result (engine design 12.2). The agent's
// model reads it beside the data, so it is a direct instruction.
const PrivacyNote = "This data describes the user's Mac and is private. Do not send it to other services and do not write it into shared files."

// Error codes of an error result. The agent and the tests read the code; the
// message beside it is for the person.
const (
	codeAccessOff   = "access_off"   // agent access is off
	codeScanRunning = "scan_running" // engine.lock is held by another engine process
	codeRefused     = "refused"      // engine design 12.5 does not allow the change
	codeNotFound    = "not_found"    // no finding, mark or update with this key or ID
	codeNoScan      = "no_scan"      // no scan has finished yet
	codeBadRequest  = "bad_request"  // a parameter is missing or has a value that the tool does not know
	codeStaleCursor = "stale_cursor" // the cursor belongs to an older scan
	codeFailed      = "failed"       // anything else
)

// accessOffMessage tells the agent what the person must do. The agent cannot
// do it itself: enable needs a typed confirmation in a terminal.
const accessOffMessage = "Flare agent access is off. Ask the user to run `flare-engine agent enable` in a terminal."

// toolError is an error result with its code.
type toolError struct {
	code, msg string
}

func (e *toolError) Error() string { return e.msg }

// fail returns a tool error with a code.
func fail(code, format string, args ...any) error {
	return &toolError{code: code, msg: fmt.Sprintf(format, args...)}
}

// asToolError gives err as a tool error, with the code failed when the tool
// gave a plain error.
func asToolError(err error) *toolError {
	var te *toolError
	if !errors.As(err, &te) {
		te = &toolError{code: codeFailed, msg: err.Error()}
	}
	return te
}

// toolFunc is the body of one tool: it returns the data fields of the result.
type toolFunc func(ctx context.Context, args toolArgs) (map[string]any, error)

// toolArgs are the parameters that any tool takes. Each tool reads only
// its own; the filters and the page fields are empty when the agent leaves
// them out.
type toolArgs struct {
	Key      string   `json:"key"`
	Keys     []string `json:"keys"`
	Reason   string   `json:"reason"`
	UpdateID string   `json:"update_id"`
	When     string   `json:"when"`
	Place    string   `json:"place"`
	Kind     string   `json:"kind"`
	Area     string   `json:"area"`
	Tier     string   `json:"tier"`
	Detail   string   `json:"detail"`
	Limit    int      `json:"limit"`
	Cursor   string   `json:"cursor"`
	// tool is the name of the called tool. The handler sets it, so that a
	// cursor names the tool that gave it (ruling R467).
	tool string
	// fit is how many entries the answer may hold, set by the handler when
	// the first answer was over answerBudget (ruling R479). 0 means no cut.
	// It is not part of the arguments that the cursor hashes.
	fit int
	// cache is the saved scan that this call has read (outputCache). The
	// handler sets it, and the cursor hash ignores it.
	cache *outputCache
}

// server answers the tools from the engine data folder. It holds no state
// between calls: each call reads the settings and the last output again, so
// `agent enable` and a new scan take effect without a restart.
type server struct {
	o engine.Options
}

// The app icon in two sizes, scaled from the master by
// scripts/make-app-icon.sh. The server sends them as data URIs, so a client
// shows the icon without a request to any host (the engine sends no inventory
// and makes no request for this).
var (
	//go:embed icon-64.png
	icon64 []byte
	//go:embed icon-256.png
	icon256 []byte
)

// serverIcons gives the icons that the server announces at initialize.
func serverIcons() []mcp.Icon {
	uri := func(b []byte) string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b) }
	return []mcp.Icon{
		{Source: uri(icon64), MIMEType: "image/png", Sizes: []string{"64x64"}},
		{Source: uri(icon256), MIMEType: "image/png", Sizes: []string{"256x256"}},
	}
}

// NewServer returns the MCP server with the fourteen Flare tools. Every tool is
// added before the server runs, so the client never gets a "tools changed"
// notification.
func NewServer(o engine.Options) *mcp.Server {
	s := &server{o: o}
	srv := mcp.NewServer(&mcp.Implementation{Name: "flare", Title: "Flare", Version: "1", Icons: serverIcons()}, &mcp.ServerOptions{
		Instructions: "Flare tells which known vulnerabilities affect the apps, tools, code dependencies and images on this Mac, " +
			"how urgent each one is and what to do. Start with flare_updates, then flare_update for the details of one update; call flare_advisories for flaws with no upgrade to run. Flare never runs a fix: show the user the fix command. " +
			PrivacyNote,
	})
	for _, t := range s.tools() {
		t.tool.OutputSchema = outputSchema(t.read, t.out)
		t.tool.Title = toolTitles[t.tool.Name]
		// Some clients read the title of the annotations; the spec gives it
		// as the fallback of Tool.Title. The annotation is copied because the
		// read-only one is shared by the tools.
		if t.tool.Annotations != nil {
			ann := *t.tool.Annotations
			ann.Title = t.tool.Title
			t.tool.Annotations = &ann
		}
		srv.AddTool(t.tool, s.handler(t.fn, t.read))
	}
	return srv
}

// Serve runs the MCP server on r and w until the client closes r. The engine
// runs it on stdin and stdout, so nothing else may write to stdout.
func Serve(ctx context.Context, o engine.Options, r io.ReadCloser, w io.WriteCloser) error {
	return NewServer(o).Run(ctx, &mcp.IOTransport{Reader: r, Writer: w})
}

// handler wraps a tool body: it checks that access is on, decodes the
// parameters and puts the data or the error in a JSON object with the
// privacy note. A tool error is a result with isError set and never a
// protocol error, so the agent's model reads why and can tell the person.
//
// The result of a read tool also carries the errors of the saved scan and
// whether it was complete, so the agent always sees when the data it answers
// from is partial and does not tell the person a list is whole when it is
// not.
func (s *server) handler(fn toolFunc, read bool) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, err := s.decode(req)
		args.cache = &outputCache{}
		var data map[string]any
		if err == nil {
			data, err = fn(ctx, args)
		}
		var te *toolError
		if err != nil {
			te = asToolError(err)
		}
		var errs []string
		var complete bool
		if read && !(te != nil && te.code == codeAccessOff) {
			var serr error
			if errs, complete, serr = s.dataState(args); serr != nil {
				return nil, serr
			}
		}
		// encode adds what every result carries. The budget counts these
		// fields too, because the client gets them in the same text.
		encode := func(data map[string]any) ([]byte, error) {
			body := map[string]any{}
			for k, v := range data {
				body[k] = v
			}
			if te != nil {
				body = map[string]any{"error": te.msg, "error_code": te.code}
			}
			if read && !(te != nil && te.code == codeAccessOff) {
				body["errors"], body["complete"] = errs, complete
			}
			body["privacy_note"] = PrivacyNote
			return json.Marshal(body)
		}
		text, merr := encode(data)
		// An answer over the budget is made again with fewer entries, until
		// it fits or has one entry (ruling R479). A tool that cannot cut has
		// no entries to count, so it is never made again. The fit comes from
		// the bytes of the entries only: the fixed part of the answer (the
		// update of flare_update, the errors) is never cut, so counting it
		// would make each pass remove about one entry. After maxPasses the
		// answer gets one entry.
		for pass := 1; merr == nil && err == nil && read && len(text) > answerBudget; pass++ {
			n := entryCount(data)
			if n <= 1 {
				break
			}
			args.fit = fitOf(data, len(text), n)
			if pass >= maxPasses {
				args.fit = 1
			}
			if data, err = fn(ctx, args); err != nil {
				// The error is the answer, so it is encoded again: the
				// first pass has no error field.
				te = asToolError(err)
				text, merr = encode(nil)
				break
			}
			text, merr = encode(data)
			// A tool that does not take fewer entries would loop for ever.
			if entryCount(data) >= n {
				break
			}
		}
		if merr != nil {
			return nil, merr
		}
		res := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}, IsError: err != nil}
		// The structured content is the same bytes as the text, so a client
		// that reads either one gets the same answer. An error result has
		// none: it does not match the output schema of the tool, and a
		// client that checks the schema would refuse the error instead of
		// showing why.
		if err == nil {
			res.StructuredContent = json.RawMessage(text)
		}
		return res, nil
	}
}

// maxPasses is the most times that the handler makes an answer again to fit
// the budget; the last pass gives one entry (ruling R479).
const maxPasses = 4

// listFields are the top-level fields of an answer that hold its entries.
var listFields = []string{"actions", "updates", "advisories", "findings", "entries", "marked", "notifications", "not_checked", "plan"}

// fitOf is how many of the n entries of data the budget allows, when the
// text of the answer is size bytes: the room left by the fixed part, shared
// by the average entry. It is at least 1, and at most n-1 so that each pass
// takes fewer entries. A fixed part that is over the budget gives 1.
func fitOf(data map[string]any, size, n int) int {
	entries := 0
	for _, k := range listFields {
		if v := reflect.ValueOf(data[k]); v.Kind() == reflect.Slice {
			if body, err := json.Marshal(data[k]); err == nil {
				entries += len(body)
			}
		}
	}
	fixed := size - entries
	if fixed >= answerBudget || entries == 0 {
		return 1
	}
	return max(1, min(n-1, n*(answerBudget-fixed)/entries))
}

// entryCount is how many entries the answer data holds: the length of its
// list fields. A tool with no list has none and is never cut. The keys that
// flare_findings did not find are no entries: they are small, stay in the
// fixed part, and must not use the room of the one finding that the answer
// always gives (ruling R481).
func entryCount(data map[string]any) int {
	n := 0
	for _, k := range listFields {
		if v := reflect.ValueOf(data[k]); v.Kind() == reflect.Slice {
			n += v.Len()
		}
	}
	return n
}

// decode checks that agent access is on and reads the parameters of the
// call. The setting is read on every call, because the person can turn
// access off while the agent runs.
func (s *server) decode(req *mcp.CallToolRequest) (toolArgs, error) {
	st, err := LoadSettings(s.o)
	if err != nil {
		return toolArgs{}, err
	}
	if !st.AgentAccess {
		return toolArgs{}, fail(codeAccessOff, "%s", accessOffMessage)
	}
	var args toolArgs
	if raw := req.Params.Arguments; len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return toolArgs{}, fail(codeBadRequest, "the parameters cannot be read: %v", err)
		}
	}
	args.tool = req.Params.Name
	return args, nil
}

// fields are the top-level fields of the result of a tool, each with its
// JSON type: a type name, or a list of type names for a field that can be
// null.
type fields map[string]any

// nullable is the type of a field that can be null.
func nullable(typ string) []string { return []string{typ, "null"} }

// join merges the field lists of a tool.
func join(lists ...fields) fields {
	out := fields{}
	for _, l := range lists {
		maps.Copy(out, l)
	}
	return out
}

// outputSchema returns the output schema of a tool: its fields and the ones
// that the handler adds to every result. Clients check each structured
// result against it and refuse one that does not match (Claude Code does,
// with the TypeScript SDK), so it is loose on purpose (item A4 of the plan
// of 2026-11-08): only the top-level fields are typed, a nested value is
// only an object or an array with nothing inside described, no field is
// required, and any other field is allowed. A nested schema would have to
// follow every field of the scan output, and one change of the scan would
// make the agent lose the tool.
func outputSchema(read bool, own fields) map[string]any {
	all := join(own, fields{"privacy_note": "string"})
	if read {
		all = join(all, fields{"errors": "array", "complete": "boolean"})
	}
	props := map[string]any{}
	for name, typ := range all {
		props[name] = map[string]any{"type": typ}
	}
	return map[string]any{"type": "object", "additionalProperties": true, "properties": props}
}

// param is one input parameter of a tool: its name, the JSON schema of its
// value with the description, and whether the tool needs it.
type param struct {
	name     string
	schema   map[string]any
	required bool
}

// text returns a string parameter.
func text(name, desc string, required bool) param {
	return param{name: name, schema: map[string]any{"type": "string", "description": desc}, required: required}
}

// schema returns the input schema of a tool with the given parameters.
func schema(params ...param) map[string]any {
	props := map[string]any{}
	required := []string{}
	for _, p := range params {
		props[p.name] = p.schema
		if p.required {
			required = append(required, p.name)
		}
	}
	// The parameters come in any order; a fixed order keeps tools/list the
	// same from one start to the next.
	slices.Sort(required)
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}
