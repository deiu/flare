package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feedtrust"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/inventory/ports"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/testfeed"
)

var testNow = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

// layer1Code returns the code folder of a golden layer 1 case.
func layer1Code(name string) string {
	return filepath.Join(filepath.Dir(testfeed.Root()), "layer1", name, "input", "code")
}

// testOptions are the options of a whole scan (every area, so its output is
// saved for the server) of an empty Mac and of two code folders: the pypi
// case (a KEV notify finding for pillow and a list finding for requests) and
// the malicious case (evil-pkg). The folders are stored as the owner's, so
// that the agent's scan reads them.
func testOptions(t *testing.T) engine.Options {
	t.Helper()
	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	o := engine.Options{
		DataDir:    t.TempDir(),
		FeedURL:    feedDir,
		PubKeyPath: testfeed.PubKeyPath(),
		Workers:    1,
		Home:       t.TempDir(),
		Root:       t.TempDir(),
		Now:        func() time.Time { return testNow },
		// No test reads the process table of the real Mac, runs lsof on it or
		// connects to its Docker.
		Procs:  noProcs{},
		Ports:  noPorts{},
		Docker: func(context.Context, string) (docker.API, error) { return nil, docker.ErrNotRunning },
	}
	if err := SetFolders(o, []string{layer1Code("code-pypi"), layer1Code("code-malicious")}); err != nil {
		t.Fatal(err)
	}
	return o
}

type noProcs struct{}

func (noProcs) Running() ([]macapps.Process, error) { return nil, nil }

type noPorts struct{ err error }

func (p noPorts) Listening(context.Context) ([]ports.Listener, error) { return nil, p.err }

// client talks JSON-RPC to the server over pipes, the way an agent does over
// stdio, so the wire format is what the tests check.
type client struct {
	t   *testing.T
	enc *json.Encoder
	dec *json.Decoder
	id  int
}

// rpcMessage is a JSON-RPC response or a notification from the server.
type rpcMessage struct {
	ID     *int            `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// startServer runs the MCP server on pipes and initializes the session.
func startServer(t *testing.T, o engine.Options) *client {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Serve(context.Background(), o, inR, outW)
		outW.Close()
	}()
	t.Cleanup(func() {
		inW.Close()
		// Drain what the server still writes, so it can finish.
		go io.Copy(io.Discard, outR)
		if err := <-done; err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("Serve: %v", err)
		}
	})
	c := &client{t: t, enc: json.NewEncoder(inW), dec: json.NewDecoder(outR)}
	c.call("initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	})
	if err := c.enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized", "params": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	return c
}

// call sends one request and returns its result. Notifications from the
// server are skipped.
func (c *client) call(method string, params any) json.RawMessage {
	c.t.Helper()
	c.id++
	if err := c.enc.Encode(map[string]any{"jsonrpc": "2.0", "id": c.id, "method": method, "params": params}); err != nil {
		c.t.Fatal(err)
	}
	for {
		var m rpcMessage
		if err := c.dec.Decode(&m); err != nil {
			c.t.Fatalf("%s: read the answer: %v", method, err)
		}
		if m.ID == nil || *m.ID != c.id {
			continue
		}
		if m.Error != nil {
			c.t.Fatalf("%s: protocol error %d: %s", method, m.Error.Code, m.Error.Message)
		}
		return m.Result
	}
}

// toolResult is the JSON object inside a tool result, and whether the result
// is an error.
type toolResult struct {
	body    map[string]json.RawMessage
	isError bool
}

// tool calls one tool and decodes the JSON object of its text content.
func (c *client) tool(name string, args map[string]any) toolResult {
	c.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(c.call("tools/call", map[string]any{"name": name, "arguments": args}), &res); err != nil {
		c.t.Fatal(err)
	}
	if len(res.Content) != 1 || res.Content[0].Type != "text" {
		c.t.Fatalf("%s: content = %+v, want one text item", name, res.Content)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(res.Content[0].Text), &body); err != nil {
		c.t.Fatalf("%s: the text is not a JSON object: %v", name, err)
	}
	return toolResult{body: body, isError: res.IsError}
}

// code returns the error code of an error result.
func (r toolResult) code() string {
	var s string
	_ = json.Unmarshal(r.body["error_code"], &s)
	return s
}

func enable(t *testing.T, o engine.Options) {
	t.Helper()
	if err := SetAccess(o, true, testNow); err != nil {
		t.Fatal(err)
	}
}

// lastOutput reads the output that the last scan saved.
func lastOutput(t *testing.T, o engine.Options) finding.Output {
	t.Helper()
	var out finding.Output
	err := readDB(o, func(db *edb.DB) error {
		body, ok, err := db.LastOutput()
		if err != nil || !ok {
			return errors.Join(err, errors.New("no saved output"))
		}
		return json.Unmarshal(body, &out)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// keyOf returns the key of the active finding of a package.
func keyOf(t *testing.T, out finding.Output, name string) string {
	t.Helper()
	for _, f := range out.Findings {
		if f.Component.Name == name {
			return f.Key
		}
	}
	t.Fatalf("no active finding for %s in %d findings", name, len(out.Findings))
	return ""
}

var toolNames = []string{
	"flare_status", "flare_actions", "flare_updates", "flare_update", "flare_advisories", "flare_findings", "flare_repo_plan", "flare_finding",
	"flare_marked", "flare_not_checked", "flare_notifications", "flare_scan", "flare_mark_irrelevant", "flare_unmark",
}

// repoUpdateID returns the ID of a repo update of a saved output.
func repoUpdateID(t *testing.T, out finding.Output) string {
	t.Helper()
	var list []struct{ ID, Kind string }
	if err := json.Unmarshal(out.Things, &list); err != nil {
		t.Fatal(err)
	}
	for _, th := range list {
		if th.Kind == "repo" {
			return th.ID
		}
	}
	t.Fatalf("no repo update in %s", out.Things)
	return ""
}

func TestToolsRefuseWhenAccessOff(t *testing.T) {
	c := startServer(t, testOptions(t))
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(c.call("tools/list", map[string]any{}), &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	want := slices.Sorted(slices.Values(toolNames))
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
	for _, name := range toolNames {
		args := map[string]any{"key": "vuln|npm|x|y|1|CVE-1", "keys": []string{"vuln|npm|x|y|1|CVE-1"}, "reason": "test", "update_id": "repo|/x"}
		if r := c.tool(name, args); !r.isError || r.code() != codeAccessOff {
			t.Errorf("%s with access off: error %v, code %q, want the access off error", name, r.isError, r.code())
		}
	}
}

// TestServerCreatesNothingInAnEmptyDataFolder checks the read-only mode of
// the server: with no engine database, access is off, and no folder or file
// appears, whatever the agent calls.
func TestServerCreatesNothingInAnEmptyDataFolder(t *testing.T) {
	o := engine.Options{DataDir: filepath.Join(t.TempDir(), "none")}
	c := startServer(t, o)
	for _, name := range []string{"flare_status", "flare_scan", "flare_mark_irrelevant"} {
		if r := c.tool(name, map[string]any{"key": "k", "reason": "r"}); !r.isError || r.code() != codeAccessOff {
			t.Errorf("%s with no database: error %v, code %q, want access off", name, r.isError, r.code())
		}
	}
	if _, err := os.Stat(o.DataDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the server created %s (stat error %v)", o.DataDir, err)
	}
}

func TestEveryResultCarriesPrivacyNote(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	c := startServer(t, o)
	if r := c.tool("flare_scan", nil); r.isError {
		t.Fatalf("flare_scan: %s", r.body["error"])
	}
	out := lastOutput(t, o)
	args := map[string]any{"key": keyOf(t, out, "requests"), "keys": []string{keyOf(t, out, "requests")}, "update_id": repoUpdateID(t, out)}
	for _, name := range []string{"flare_status", "flare_actions", "flare_updates", "flare_update", "flare_advisories", "flare_findings", "flare_repo_plan", "flare_finding", "flare_marked", "flare_not_checked", "flare_notifications", "flare_scan"} {
		r := c.tool(name, args)
		var note string
		if err := json.Unmarshal(r.body["privacy_note"], &note); err != nil || note == "" {
			t.Errorf("%s: privacy_note = %s, want the note", name, r.body["privacy_note"])
		}
		if r.isError {
			t.Errorf("%s: error %s", name, r.body["error"])
		}
		var complete bool
		var errs []string
		if json.Unmarshal(r.body["complete"], &complete) != nil || !complete || json.Unmarshal(r.body["errors"], &errs) != nil || len(errs) != 0 {
			t.Errorf("%s: complete %s, errors %s, want a complete scan with no errors", name, r.body["complete"], r.body["errors"])
		}
	}
}

// TestReadToolsSayWhenDataIsPartial checks that every read tool tells the
// agent when the saved scan is partial, here because the open ports could
// not be read, so the agent never presents a partial list as whole.
func TestReadToolsSayWhenDataIsPartial(t *testing.T) {
	o := testOptions(t)
	o.Ports = noPorts{err: errors.New("lsof timed out")}
	enable(t, o)
	c := startServer(t, o)
	if r := c.tool("flare_scan", nil); r.isError {
		t.Fatalf("flare_scan: %s", r.body["error"])
	}
	out := lastOutput(t, o)
	args := map[string]any{"key": keyOf(t, out, "requests"), "keys": []string{keyOf(t, out, "requests")}, "update_id": repoUpdateID(t, out)}
	for _, name := range []string{"flare_status", "flare_actions", "flare_updates", "flare_update", "flare_advisories", "flare_findings", "flare_repo_plan", "flare_finding", "flare_marked", "flare_not_checked", "flare_notifications"} {
		r := c.tool(name, args)
		var complete bool
		var errs []string
		if json.Unmarshal(r.body["complete"], &complete) != nil || complete || json.Unmarshal(r.body["errors"], &errs) != nil || len(errs) != 1 {
			t.Errorf("%s: complete %s, errors %s, want an incomplete scan with the ports error", name, r.body["complete"], r.body["errors"])
		}
	}
}

// saveOutput stores out as the last scan output, as a whole scan does.
func saveOutput(t *testing.T, o engine.Options, out finding.Output) {
	t.Helper()
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveOutput(body, testNow); err != nil {
		t.Fatal(err)
	}
}

// TestMissingShardsLeaveTheScanComplete checks ruling R46: a shard that the
// feed never lists is a known gap, so the agent reads the scan as complete
// and sees the gap by name; a stale shard still makes it incomplete.
func TestMissingShardsLeaveTheScanComplete(t *testing.T) {
	tests := []struct {
		name         string
		stale        map[string]string
		missing      []string
		wantComplete bool
	}{
		{"a missing shard only", nil, []string{"ubuntu-24.04"}, true},
		{"a stale shard", map[string]string{"npm": "hash mismatch"}, nil, false},
		{"neither", nil, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := testOptions(t)
			enable(t, o)
			out := finding.NewOutput()
			out.Generated = testNow
			maps.Copy(out.Stale, tt.stale)
			out.Missing = append(out.Missing, tt.missing...)
			saveOutput(t, o, out)
			r := startServer(t, o).tool("flare_status", nil)
			var complete bool
			var missing []string
			if err := json.Unmarshal(r.body["complete"], &complete); err != nil || complete != tt.wantComplete {
				t.Errorf("complete = %s, want %v", r.body["complete"], tt.wantComplete)
			}
			if err := json.Unmarshal(r.body["missing_shards"], &missing); err != nil || !slices.Equal(missing, out.Missing) {
				t.Errorf("missing_shards = %s, want %v", r.body["missing_shards"], out.Missing)
			}
		})
	}
}

// TestNotCheckedGivesTheAgentACountOfUnmappedApps checks ruling R48 and
// engine design 12.2: the agent does not get the full inventory, so the apps
// that are not in the mapping reach it only as a count, in their group (with
// no sample) and in the inputs of their reason; every other not checked
// entry, and the local output, keep their names.
func TestNotCheckedGivesTheAgentACountOfUnmappedApps(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	out.NotChecked = []inventory.NotChecked{
		{Kind: inventory.KindApp, Name: "Private Diary", Location: "/Applications/Private Diary.app", Reason: inventory.ReasonNotInMapping},
		{Kind: inventory.KindApp, Name: "Banking", Location: "/Applications/Banking.app", Reason: inventory.ReasonNotInMapping},
		{Kind: inventory.KindApp, Name: "Broken", Location: "/Applications/Broken.app", Reason: inventory.ReasonUnparsed},
		{Kind: inventory.KindPackage, Name: "Cargo.lock", Location: "/code/Cargo.lock", Reason: inventory.ReasonEcosystemNotInFeed},
	}
	saveOutput(t, o, out)
	c := startServer(t, o)

	var groups []notCheckedGroup
	decode(t, c.tool("flare_not_checked", nil), "groups", &groups)
	for _, g := range groups {
		if g.Reason == inventory.ReasonNotInMapping && (g.Count != 2 || len(g.Samples) != 0) {
			t.Errorf("the group of unmapped apps = %+v, want a count of 2 and no sample", g)
		}
	}
	if len(groups) != 3 {
		t.Errorf("groups = %+v, want one for each of the 3 reasons", groups)
	}

	tests := []struct {
		reason string
		want   []inventory.NotChecked
	}{
		{inventory.ReasonNotInMapping, []inventory.NotChecked{{Kind: inventory.KindApp, Name: "2 apps not in the mapping", Reason: inventory.ReasonNotInMapping}}},
		{inventory.ReasonUnparsed, []inventory.NotChecked{{Kind: inventory.KindApp, Name: "Broken", Location: "/Applications/Broken.app", Reason: inventory.ReasonUnparsed}}},
		{inventory.ReasonEcosystemNotInFeed, []inventory.NotChecked{{Kind: inventory.KindPackage, Name: "Cargo.lock", Location: "/code/Cargo.lock", Reason: inventory.ReasonEcosystemNotInFeed}}},
	}
	for _, tt := range tests {
		var got []inventory.NotChecked
		decode(t, c.tool("flare_not_checked", map[string]any{"reason": tt.reason}), "not_checked", &got)
		if !slices.Equal(got, tt.want) {
			t.Errorf("not_checked of %s = %+v, want %+v", tt.reason, got, tt.want)
		}
	}
	// The status counts every not checked input, as the counts of the
	// groups add up, and says how many of them are apps that are not in the
	// mapping (R658). The dry run saw a status of 54 beside groups that
	// added up to 123.
	var count, unmapped, sum int
	status := c.tool("flare_status", nil)
	if err := json.Unmarshal(status.body["not_checked"], &count); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(status.body["not_checked_unmapped_apps"], &unmapped); err != nil || unmapped != 2 {
		t.Errorf("status not_checked_unmapped_apps = %d (%v), want 2", unmapped, err)
	}
	for _, g := range groups {
		sum += g.Count
	}
	if count != sum || count != 4 {
		t.Errorf("status not_checked = %d, the groups add up to %d, want both 4", count, sum)
	}
	if local := lastOutput(t, o); len(local.NotChecked) != 4 {
		t.Errorf("the saved output has %d not checked entries, want all 4", len(local.NotChecked))
	}
}

// TestNotCheckedRefusesAReasonFlareDoesNotKnow checks C3 of the plan: a
// reason that is not a code of Flare is bad_request, so a mistyped reason is
// not read as "nothing of this kind", and a code that Flare knows and the
// scan lacks is an empty page with a total of 0. This changes ruling R448.
func TestNotCheckedRefusesAReasonFlareDoesNotKnow(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	out.NotChecked = []inventory.NotChecked{{Kind: inventory.KindPackage, Name: "Cargo.lock", Location: "/code/Cargo.lock", Reason: inventory.ReasonEcosystemNotInFeed}}
	saveOutput(t, o, out)
	c := startServer(t, o)

	r := c.tool("flare_not_checked", map[string]any{"reason": "ecosystem_not_in_the_feed"})
	if !r.isError || r.code() != codeBadRequest {
		t.Fatalf("a mistyped reason: error %v, code %q; want bad_request", r.isError, r.code())
	}
	var msg string
	_ = json.Unmarshal(r.body["error"], &msg)
	if !strings.Contains(msg, inventory.ReasonEcosystemNotInFeed) {
		t.Errorf("the error %q does not name the reasons of the scan", msg)
	}

	r = c.tool("flare_not_checked", map[string]any{"reason": inventory.ReasonNoTag})
	var total int
	var page []inventory.NotChecked
	decode(t, r, "total", &total)
	decode(t, r, "not_checked", &page)
	if total != 0 || len(page) != 0 {
		t.Errorf("a known reason the scan lacks: total %d, %d entries; want an empty page", total, len(page))
	}
}

// TestNotCheckedGroupsAManyInputsReason checks item A6 of the plan: 600
// Cargo.lock files with one reason are one group with their count, the
// sentence of the reason and 5 sample locations, and the inputs of the
// reason come one page at a time.
func TestNotCheckedGroupsAManyInputsReason(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	out.Texts = map[string]string{inventory.ReasonEcosystemNotInFeed: "The feed has no data for this ecosystem."}
	for i := range 600 {
		out.NotChecked = append(out.NotChecked, inventory.NotChecked{Kind: inventory.KindPackage, Name: "Cargo.lock",
			Location: fmt.Sprintf("/code/crate%03d/Cargo.lock", i), Reason: inventory.ReasonEcosystemNotInFeed})
	}
	out.NotChecked = append(out.NotChecked, inventory.NotChecked{Kind: inventory.KindBaseImage, Name: "app:dev", Reason: inventory.ReasonNoTag})
	saveOutput(t, o, out)
	c := startServer(t, o)

	var groups []notCheckedGroup
	decode(t, c.tool("flare_not_checked", nil), "groups", &groups)
	want := []notCheckedGroup{
		{Reason: inventory.ReasonEcosystemNotInFeed, Kind: inventory.KindPackage, Count: 600, Text: out.Texts[inventory.ReasonEcosystemNotInFeed],
			Samples: []string{"/code/crate000/Cargo.lock", "/code/crate001/Cargo.lock", "/code/crate002/Cargo.lock", "/code/crate003/Cargo.lock", "/code/crate004/Cargo.lock"}},
		{Reason: inventory.ReasonNoTag, Kind: inventory.KindBaseImage, Count: 1, Samples: []string{"app:dev"}},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("groups = %+v, want %+v", groups, want)
	}

	r := c.tool("flare_not_checked", map[string]any{"reason": inventory.ReasonEcosystemNotInFeed})
	var page []inventory.NotChecked
	var total int
	var next *string
	decode(t, r, "not_checked", &page)
	decode(t, r, "total", &total)
	decode(t, r, "next_cursor", &next)
	if len(page) != defaultLimit || total != 600 || next == nil {
		t.Errorf("first page: %d inputs of %d, next cursor %v; want %d of 600 and a cursor", len(page), total, next, defaultLimit)
	}
}

func TestAgentCannotMarkKEVOrMalicious(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	c := startServer(t, o)
	if r := c.tool("flare_scan", nil); r.isError {
		t.Fatalf("flare_scan: %s", r.body["error"])
	}
	out := lastOutput(t, o)
	steps := []struct {
		name    string
		pkg     string
		refused bool
	}{
		{"a KEV notify finding is refused", "pillow", true},
		{"a malicious finding is refused", "evil-pkg", true},
		{"a list finding is marked", "requests", false},
	}
	for _, s := range steps {
		r := c.tool("flare_mark_irrelevant", map[string]any{"key": keyOf(t, out, s.pkg), "reason": "only a test"})
		if s.refused && (!r.isError || r.code() != codeRefused) {
			t.Errorf("%s: error %v, code %q, want refused", s.name, r.isError, r.code())
		}
		if !s.refused && r.isError {
			t.Errorf("%s: error %s", s.name, r.body["error"])
		}
	}

	if r := c.tool("flare_scan", nil); r.isError {
		t.Fatalf("second flare_scan: %s", r.body["error"])
	}
	next := lastOutput(t, o)
	if len(next.Marked) != 1 || next.Marked[0].Component.Name != "requests" || next.Marked[0].Mark == nil || next.Marked[0].Mark.Who != edb.WhoAgent {
		t.Errorf("marked = %+v, want requests marked by the agent", next.Marked)
	}
	for _, f := range next.Findings {
		if f.Component.Name == "requests" {
			t.Errorf("requests is still active after the agent mark")
		}
	}
}

func TestAgentCannotRemoveOwnerMark(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	c := startServer(t, o)
	if r := c.tool("flare_scan", nil); r.isError {
		t.Fatalf("flare_scan: %s", r.body["error"])
	}
	out := lastOutput(t, o)
	owners, agents := keyOf(t, out, "pillow"), keyOf(t, out, "requests")
	if err := engine.Mark(o, owners, "the owner's own mark"); err != nil {
		t.Fatal(err)
	}
	if r := c.tool("flare_mark_irrelevant", map[string]any{"key": agents, "reason": "only a test"}); r.isError {
		t.Fatalf("agent mark: %s", r.body["error"])
	}

	if r := c.tool("flare_unmark", map[string]any{"key": owners}); !r.isError || r.code() != codeRefused {
		t.Errorf("unmark of the owner's mark: error %v, code %q, want refused", r.isError, r.code())
	}
	if r := c.tool("flare_unmark", map[string]any{"key": agents}); r.isError {
		t.Errorf("unmark of the agent's own mark: %s", r.body["error"])
	}
	var marks []edb.MarkRecord
	if err := readDB(o, func(db *edb.DB) error {
		var err error
		marks, err = db.Marks()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(marks) != 1 || marks[0].Value != owners || marks[0].Who != edb.WhoOwner {
		t.Errorf("marks = %+v, want only the owner's mark", marks)
	}
}

func TestAgentScanRecordsNoNotifications(t *testing.T) {
	o := testOptions(t)
	// One recording scan of an empty folder ends the first scan, which
	// never alerts (rulings R69 and R70), so the owner's scan below can.
	first := o
	first.Folders = []string{t.TempDir()}
	if _, _, err := engine.Run(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	enable(t, o)
	c := startServer(t, o)
	if r := c.tool("flare_scan", nil); r.isError {
		t.Fatalf("flare_scan: %s", r.body["error"])
	}
	var rows map[string]edb.NotifiedRow
	if err := readDB(o, func(db *edb.DB) error {
		var err error
		rows, err = db.Notified()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Errorf("notified rows after the agent's scan = %v, want none", rows)
	}

	// The owner's scan reads the same stored folders and still notifies.
	out, _, err := engine.Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Notifications) == 0 {
		t.Errorf("the owner's scan after the agent's sent no notification, want the pillow and evil-pkg ones")
	}
}

// The dry run harness starts the server with --no-sync, so that an agent's
// scan works on a copy of the database and reaches no host.
func TestAgentScanWithNoSyncSendsNoRequest(t *testing.T) {
	o := testOptions(t)
	// A first scan with the folder feed stores the feed, as a real database
	// has it.
	if _, _, err := engine.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	enable(t, o)
	for _, tc := range []struct {
		name         string
		noSync       bool
		wantRequests bool
	}{
		{"with no sync the server is never asked", true, false},
		{"without it the server is asked", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				http.Error(w, "no feed here", http.StatusNotFound)
			}))
			defer srv.Close()
			so := o
			so.NoSync = tc.noSync
			so.FeedURL = srv.URL
			c := startServer(t, so)
			r := c.tool("flare_scan", nil)
			if got := requests.Load() > 0; got != tc.wantRequests {
				t.Errorf("requests to the feed server = %d, want some: %v", requests.Load(), tc.wantRequests)
			}
			if tc.noSync && r.isError {
				t.Errorf("flare_scan with no sync: %s", r.body["error"])
			}
		})
	}
}

func TestAgentScanWhileLocked(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	release, err := lock.Acquire(filepath.Join(o.DataDir, "engine.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	c := startServer(t, o)
	start := time.Now()
	r := c.tool("flare_scan", nil)
	if took := time.Since(start); took > time.Second {
		t.Errorf("flare_scan took %v with the lock held, want an answer at once", took)
	}
	if !r.isError || r.code() != codeScanRunning {
		t.Errorf("flare_scan with the lock held: error %v, code %q, want the scan running answer", r.isError, r.code())
	}
}

func TestConfirmNeedsTerminal(t *testing.T) {
	cases := []struct {
		name     string
		terminal bool
		typed    string
		want     error
	}{
		{"no terminal is refused before any prompt", false, "yes\n", ErrNoTerminal},
		{"yes typed in a terminal confirms", true, "yes\n", nil},
		{"y is not yes", true, "y\n", ErrNotConfirmed},
		{"nothing typed is not yes", true, "", ErrNotConfirmed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Confirm(strings.NewReader(tc.typed), &out, tc.terminal, "Type yes: "); !errors.Is(err, tc.want) {
				t.Errorf("Confirm = %v, want %v", err, tc.want)
			}
			if !tc.terminal && out.Len() > 0 {
				t.Errorf("Confirm with no terminal printed %q, want no prompt", out.String())
			}
		})
	}
}

// TestSetupPrintsConfigThatParses checks the snippets against the formats of
// the agents' files: Cursor reads JSON and Codex reads TOML, and a path with
// a space must survive both, and the shell of the Claude Code command.
func TestSetupPrintsConfigThatParses(t *testing.T) {
	path := "/Applications/Flare Engine/bin/flare-engine"
	var out bytes.Buffer
	if err := Setup(&out, path); err != nil {
		t.Fatal(err)
	}
	s := Snippets(path)
	if !strings.Contains(out.String(), s.ClaudeCode) || !strings.Contains(out.String(), s.Cursor) || !strings.Contains(out.String(), s.Codex) || !strings.Contains(out.String(), s.GrokBuild) {
		t.Errorf("Setup output does not hold the four snippets:\n%s", out.String())
	}
	if want := `claude mcp add --scope user flare -- '/Applications/Flare Engine/bin/flare-engine' mcp`; s.ClaudeCode != want {
		t.Errorf("Claude Code line = %s, want %s", s.ClaudeCode, want)
	}
	if want := `grok mcp add flare -- '/Applications/Flare Engine/bin/flare-engine' mcp`; s.GrokBuild != want {
		t.Errorf("Grok Build line = %s, want %s", s.GrokBuild, want)
	}
	// The ChatGPT desktop app reads the Codex file, so the Codex block must
	// name it, or a ChatGPT user would not look there.
	if !strings.Contains(out.String(), "Codex and ChatGPT desktop (add to ~/.codex/config.toml):") {
		t.Errorf("Setup output does not name ChatGPT desktop for the Codex block:\n%s", out.String())
	}
	// Grok Build's Agents Window reads ~/.cursor/mcp.json rather than
	// ~/.grok/config.toml, so the heading points Agents Window users there.
	if !strings.Contains(out.String(), "Grok Build (run in a terminal; for the Agents Window, use the Cursor setup above):") {
		t.Errorf("Setup output does not name the Agents Window note for Grok Build:\n%s", out.String())
	}
	var cursor struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(s.Cursor), &cursor); err != nil {
		t.Fatalf("Cursor entry is not JSON: %v", err)
	}
	if f := cursor.MCPServers["flare"]; f.Command != path || !slices.Equal(f.Args, []string{"mcp"}) {
		t.Errorf("Cursor entry = %+v, want the path and mcp", f)
	}
	var codex struct {
		MCPServers map[string]struct {
			Command string   `toml:"command"`
			Args    []string `toml:"args"`
		} `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(s.Codex, &codex); err != nil {
		t.Fatalf("Codex entry is not TOML: %v", err)
	}
	if f := codex.MCPServers["flare"]; f.Command != path || !slices.Equal(f.Args, []string{"mcp"}) {
		t.Errorf("Codex entry = %+v, want the path and mcp", f)
	}
}

func TestTheNotificationsToolShowsTheChannel(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveNotified([]edb.NotifiedRow{{Key: "k1", VulnID: "CVE-1", Tier: "notify", Facts: json.RawMessage(`{}`), Date: testNow, Channel: "summary"}}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	c := startServer(t, o)
	r := c.tool("flare_notifications", nil)
	if r.isError {
		t.Fatalf("flare_notifications: %s", r.body["error"])
	}
	var list []struct {
		Key     string `json:"key"`
		Channel string `json:"channel"`
	}
	if err := json.Unmarshal(r.body["notifications"], &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Key != "k1" || list[0].Channel != "summary" {
		t.Errorf("notifications = %+v, want k1 on channel summary", list)
	}
}

// TestFlareUpdatesReturnsTheUpdatesOfTheSavedScan checks that the tool gives
// the updates, the done updates and the progress of the saved output, and not
// a list it made itself. An output saved before schema 3 has none of them,
// and the tool gives the empty values of NewOutput. Each update is in its
// small form (ruling R443): the flaw list is left out, because a browser
// update has hundreds of flaws, and its counts and note stay; the plan of a
// repo is left out too (TestFlareUpdatesLeavesOutThePlan is its row); the
// actions, the finding keys and a field that the small form does not list
// are left out, and the number of findings comes in their place.
func TestFlareUpdatesReturnsTheUpdatesOfTheSavedScan(t *testing.T) {
	saved := struct{ things, done, progress string }{
		`[{"id":"app|/Applications/Example.app","name":"Example","when":"today","finding_count":0}]`,
		`[{"id":"app|/Applications/Old.app","name":"Old"}]`,
		`{"mac":{"done":1,"left":1},"code":{"done":0,"left":0}}`,
	}
	tests := []struct {
		name                   string
		things, done, progress json.RawMessage // what the saved output holds
		want                   struct{ things, done, progress string }
	}{
		{"a saved scan with updates", json.RawMessage(`[{"id":"app|/Applications/Example.app","name":"Example","when":"today"}]`),
			json.RawMessage(saved.done), json.RawMessage(saved.progress), saved},
		{"a saved scan from before schema 3", nil, nil, nil, struct{ things, done, progress string }{`[]`, `[]`, `{}`}},
		{"an update with a flaw list gives its counts and note and no flaw list",
			json.RawMessage(`[{"id":"app|/Applications/Arc.app","counts":{"high":2},"note":"Arc uses Chromium 155.","flaw_list":[{"id":"CVE-1"},{"id":"CVE-2"}]}]`),
			json.RawMessage(saved.done), json.RawMessage(saved.progress),
			struct{ things, done, progress string }{
				`[{"id":"app|/Applications/Arc.app","counts":{"high":2},"note":"Arc uses Chromium 155.","finding_count":0}]`, saved.done, saved.progress,
			}},
		{"an update gives the count of its findings and none of its lists",
			json.RawMessage(`[{"id":"app|/Applications/Zed.app","flaws":2,"actions":[{"type":"update_app"}],"finding_keys":["k1","k2"],"paths_seen":["/x"]}]`),
			json.RawMessage(saved.done), json.RawMessage(saved.progress),
			struct{ things, done, progress string }{
				`[{"id":"app|/Applications/Zed.app","flaws":2,"finding_count":2}]`, saved.done, saved.progress,
			}},
		{"TestFlareUpdatesLeavesOutThePlan: a repo update gives its Dependabot page and no plan",
			json.RawMessage(`[{"id":"repo|/r/app","kind":"repo","plan":[{"folder":"/r/app","steps":[]}],"dependabot_url":"https://github.com/o/r/security/dependabot"}]`),
			json.RawMessage(saved.done), json.RawMessage(saved.progress),
			struct{ things, done, progress string }{
				`[{"id":"repo|/r/app","kind":"repo","dependabot_url":"https://github.com/o/r/security/dependabot","finding_count":0,"plan_steps":0}]`, saved.done, saved.progress,
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := testOptions(t)
			enable(t, o)
			out := finding.NewOutput()
			out.Generated = testNow
			out.Things, out.Done, out.Progress = tt.things, tt.done, tt.progress
			saveOutput(t, o, out)
			r := startServer(t, o).tool("flare_updates", nil)
			if r.isError {
				t.Fatalf("flare_updates: %s", r.body["error"])
			}
			for _, f := range []struct{ field, want string }{
				{"updates", tt.want.things}, {"done", tt.want.done}, {"progress", tt.want.progress},
			} {
				var got, want any
				if err := json.Unmarshal(r.body[f.field], &got); err != nil {
					t.Fatalf("%s = %s: %v", f.field, r.body[f.field], err)
				}
				if err := json.Unmarshal([]byte(f.want), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s = %s, want %s", f.field, r.body[f.field], f.want)
				}
			}
			for _, field := range []string{"privacy_note", "errors", "complete"} {
				if _, ok := r.body[field]; !ok {
					t.Errorf("flare_updates result has no %s", field)
				}
			}
		})
	}
}

// TestTheAgentHasNoTomorrowTool checks that the agent cannot put an update
// aside: an agent that hides an alert for a day hides it from the person.
func TestTheAgentHasNoTomorrowTool(t *testing.T) {
	c := startServer(t, testOptions(t))
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(c.call("tools/list", map[string]any{}), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) == 0 {
		t.Fatal("the server lists no tools")
	}
	for _, tl := range list.Tools {
		if strings.Contains(strings.ToLower(tl.Name), "tomorrow") {
			t.Errorf("tool %s lets the agent use Tomorrow", tl.Name)
		}
	}
}

// TestFlareRepoPlanSaysCallFlareScanNotPressAButton checks that the closing
// line of a plan names the tool of the agent. The scan keeps the words of the
// app ("press Scan now"), and an agent has no button (R657).
func TestFlareRepoPlanSaysCallFlareScanNotPressAButton(t *testing.T) {
	const folder = `{"folder":"/r/app","relative":".","tool":"npm","lock_file":"package-lock.json","steps":[],` +
		`"closing":"Then run your tests, commit package-lock.json, and press Scan now."}`
	saved := `[{"id":"repo|/r/app","kind":"repo","name":"app","location":"/r/app","plan":[` + folder + `]}]`
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	out.Things = json.RawMessage(saved)
	saveOutput(t, o, out)
	c := startServer(t, o)
	for _, detail := range []string{"short", "full"} {
		r := c.tool("flare_repo_plan", map[string]any{"update_id": "repo|/r/app", "detail": detail})
		if r.isError {
			t.Fatalf("flare_repo_plan %s: %s", detail, r.body["error"])
		}
		plan := string(r.body["plan"])
		if strings.Contains(plan, "Scan now") {
			t.Errorf("%s plan still names the button: %s", detail, plan)
		}
		if !strings.Contains(plan, "flare_scan") {
			t.Errorf("%s plan does not name the tool flare_scan: %s", detail, plan)
		}
	}
}

// TestFlareRepoPlanReturnsThePlan checks that the tool gives the plan of one
// repo update of the saved scan as the scan wrote it, with its name, location
// and Dependabot page, and a clear error for an ID that the scan does not
// have, for an update that is not a repo and for no ID.
func TestFlareRepoPlanReturnsThePlan(t *testing.T) {
	const web = `{"folder":"/r/app/web","relative":"web","tool":"pnpm","lock_file":"pnpm-lock.yaml",` +
		`"steps":[{"kind":"update","title":"Update","commands":["pnpm update 'a@1.0.1'"],"notes":[],"packages":[{"name":"a","from":"1.0.0","to":"1.0.1"}]}],` +
		`"closing":"Then run your tests, commit package.json and pnpm-lock.yaml, and press Scan now."}`
	const api = `{"folder":"/r/app/api","relative":"api","tool":"npm","lock_file":"package-lock.json","steps":[],"closing":""}`
	const plan = `[` + web + `,` + api + `]`
	// The scan keeps the words of the app; the tool gives the words of the
	// agent (R657). Nothing else of the plan changes.
	wantPlan := strings.ReplaceAll(plan, "press Scan now", "call flare_scan")
	saved := `[{"id":"repo|/r/app","kind":"repo","name":"app","location":"/r/app","plan":` + plan +
		`,"dependabot_url":"https://github.com/o/app/security/dependabot"},` +
		`{"id":"app|/Applications/Zed.app","kind":"app","name":"Zed"}]`
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	out.Things = json.RawMessage(saved)
	saveOutput(t, o, out)
	c := startServer(t, o)

	r := c.tool("flare_repo_plan", map[string]any{"update_id": "repo|/r/app"})
	if r.isError {
		t.Fatalf("flare_repo_plan: %s", r.body["error"])
	}
	for _, f := range []struct{ field, want string }{
		{"plan", wantPlan}, {"update_id", `"repo|/r/app"`}, {"name", `"app"`}, {"location", `"/r/app"`},
		{"dependabot_url", `"https://github.com/o/app/security/dependabot"`},
	} {
		var got, want any
		if err := json.Unmarshal(r.body[f.field], &got); err != nil {
			t.Fatalf("%s = %s: %v", f.field, r.body[f.field], err)
		}
		if err := json.Unmarshal([]byte(f.want), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %s, want %s", f.field, r.body[f.field], f.want)
		}
	}
	var note string
	if json.Unmarshal(r.body["privacy_note"], &note) != nil || note != PrivacyNote {
		t.Errorf("privacy_note = %s, want the note", r.body["privacy_note"])
	}

	// The plan comes one page of folders at a time (ruling R468): the pages
	// give every folder once, in the order of the plan.
	var walked []json.RawMessage
	args := map[string]any{"update_id": "repo|/r/app", "limit": 1}
	for range 3 {
		r := c.tool("flare_repo_plan", args)
		var folders []json.RawMessage
		var total int
		var next *string
		if r.isError || json.Unmarshal(r.body["plan"], &folders) != nil || json.Unmarshal(r.body["total"], &total) != nil ||
			json.Unmarshal(r.body["next_cursor"], &next) != nil || len(folders) != 1 || total != 2 {
			t.Fatalf("a page of the plan: %s, want one folder of 2", r.body)
		}
		walked = append(walked, folders...)
		if next == nil {
			break
		}
		args["cursor"] = *next
	}
	var got, want any
	whole, _ := json.Marshal(walked)
	_ = json.Unmarshal(whole, &got)
	_ = json.Unmarshal([]byte(wantPlan), &want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the pages of the plan gave %s, want %s", whole, plan)
	}

	for _, tt := range []struct {
		name, id, code string
	}{
		{"an ID the scan does not have", "repo|/r/other", codeNotFound},
		{"an update that is not a repo", "app|/Applications/Zed.app", codeBadRequest},
		{"no ID", "", codeBadRequest},
	} {
		if r := c.tool("flare_repo_plan", map[string]any{"update_id": tt.id}); !r.isError || r.code() != tt.code {
			t.Errorf("%s: error %v, code %q; want %q", tt.name, r.isError, r.code(), tt.code)
		}
	}
}

// TestMain keeps every test off the feed URL of the committed trust.json.
func TestMain(m *testing.M) {
	feedtrust.SetURLForTests("")
	os.Exit(m.Run())
}
