package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// rawResult is a tool result as the wire carries it.
type rawResult struct {
	text       string
	structured json.RawMessage
	isError    bool
}

// raw calls one tool and returns its text and its structured content.
func (c *client) raw(name string, args map[string]any) rawResult {
	c.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	}
	if err := json.Unmarshal(c.call("tools/call", map[string]any{"name": name, "arguments": args}), &res); err != nil {
		c.t.Fatal(err)
	}
	if len(res.Content) != 1 {
		c.t.Fatalf("%s: %d content items, want one", name, len(res.Content))
	}
	return rawResult{text: res.Content[0].Text, structured: res.StructuredContent, isError: res.IsError}
}

// outputSchemas returns the output schema of each tool, as tools/list gives
// it.
func (c *client) outputSchemas() map[string]json.RawMessage {
	c.t.Helper()
	var list struct {
		Tools []struct {
			Name         string          `json:"name"`
			OutputSchema json.RawMessage `json:"outputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(c.call("tools/list", map[string]any{}), &list); err != nil {
		c.t.Fatal(err)
	}
	out := map[string]json.RawMessage{}
	for _, tl := range list.Tools {
		out[tl.Name] = tl.OutputSchema
	}
	return out
}

// largeMonorepo is the repo of largeScan whose plan has many folders.
const largeMonorepo = "/Users/dev/code/monorepo"

// inFolder moves a finding of depFinding to the lock file of the folder sub
// of its repo, as a lock file of one package of a monorepo.
func inFolder(f finding.Finding, sub string) finding.Finding {
	repo := f.Component.Location.Repo
	dep := *f.Component.Dep
	dep.LockFile = filepath.Join(sub, "package-lock.json")
	f.Component.Dep = &dep
	f.Component.Location.Path = filepath.Join(repo, dep.LockFile)
	f.Key = finding.Key(f.Component, f.Kind, f.VulnID)
	f.Action.Folder = filepath.Join(repo, sub)
	return f
}

// largeScan is the saved scan of a big Mac: 25 repos with 300 vulnerable
// packages each, a monorepo with 60 lock files of 50 packages each, 25 apps
// with 300 flaws each and 250 apps with one flaw (18250 findings in 301
// updates, more than the owner's Mac), 600 Cargo.lock files and 50 unmapped
// apps that Flare could not check, and a notification for every finding.
// The actions, the updates and the plans come from the real builders, so
// each tool answers from the sizes that a scan writes.
func largeScan(t *testing.T) (engine.Options, finding.Output) {
	t.Helper()
	return scanOfSize(t, scanSize{folders: 60, smallApps: 250, repos: 25, packages: 300, bigApps: 25, flaws: 300, advisories: 60})
}

// scanSize is the shape of a saved scan that scanOfSize builds.
type scanSize struct{ folders, smallApps, repos, packages, bigApps, flaws, advisories int }

// mediumScan is a scan one sixteenth the size of largeScan: every tool still
// has to cut its pages, but a call reads the saved scan quickly, so a test
// that walks all the pages of a list takes seconds, also under the race
// detector.
func mediumScan(t *testing.T) (engine.Options, finding.Output) {
	t.Helper()
	return scanOfSize(t, scanSize{folders: 12, smallApps: 60, repos: 3, packages: 100, bigApps: 2, flaws: 80, advisories: 45})
}

// scanOfSize builds the scan that largeScan describes, with the sizes of sz.
func scanOfSize(t *testing.T, sz scanSize) (engine.Options, finding.Output) {
	t.Helper()
	var fs []finding.Finding
	for d := range sz.folders {
		folder := fmt.Sprintf("packages/workspace-package-%02d", d)
		for p := range 50 {
			f := depFinding(largeMonorepo, fmt.Sprintf("@scope/package-number-%03d", p), fmt.Sprintf("GHSA-m%02d%02d-abcd-efgh", d, p), finding.List, feed.SeverityHigh)
			fs = append(fs, inFolder(f, folder))
		}
	}
	for a := range sz.smallApps {
		fs = append(fs, appFinding(fmt.Sprintf("Tool %03d", a), fmt.Sprintf("CVE-2026-9%04d", a), finding.List, feed.SeverityMedium))
	}
	for r := range sz.repos {
		repo := fmt.Sprintf("/Users/dev/code/project-%02d", r)
		for p := range sz.packages {
			tier := finding.List
			if p%50 == 0 {
				tier = finding.Top
			}
			fs = append(fs, depFinding(repo, fmt.Sprintf("@scope/package-number-%03d", p), fmt.Sprintf("GHSA-%02d%03d-abcd-efgh", r, p), tier, feed.SeverityHigh))
		}
	}
	for a := range sz.bigApps {
		for v := range sz.flaws {
			fs = append(fs, appFinding(fmt.Sprintf("Browser %02d", a), fmt.Sprintf("CVE-2026-%02d%03d", a, v), finding.Top, feed.SeverityCritical))
		}
	}
	for a := range sz.advisories {
		c := inventory.Component{
			Kind: inventory.KindApp, Ecosystem: "macOS-app", Name: fmt.Sprintf("AdvisoryApp %03d", a), Version: "1.0",
			Location: inventory.Location{Path: fmt.Sprintf("/Applications/AdvisoryApp %03d.app", a)},
		}
		for v := range 2 {
			fs = append(fs, advisoryFinding(c, fmt.Sprintf("CVE-2026-8%03d%d", a, v), feed.SeverityHigh, "not_sure", nil, ""))
		}
	}
	o := testOptions(t)
	enable(t, o)
	out := outputOf(t, fs, testNow)
	for i := range 600 {
		out.NotChecked = append(out.NotChecked, inventory.NotChecked{Kind: inventory.KindPackage, Name: "Cargo.lock",
			Location: fmt.Sprintf("/Users/dev/code/rust/crate-%03d/Cargo.lock", i), Reason: inventory.ReasonEcosystemNotInFeed})
	}
	for i := range 50 {
		out.NotChecked = append(out.NotChecked, inventory.NotChecked{Kind: inventory.KindApp, Name: fmt.Sprintf("App %d", i),
			Location: fmt.Sprintf("/Applications/App %d.app", i), Reason: inventory.ReasonNotInMapping})
	}
	saveOutput(t, o, out)
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows := make([]edb.NotifiedRow, 0, len(fs))
	for _, f := range fs {
		rows = append(rows, edb.NotifiedRow{Key: f.Key, VulnID: finding.NotifyID(f), Tier: f.Tier, Facts: json.RawMessage(`{}`), Date: testNow, Channel: "first"})
	}
	if err := db.SaveNotified(rows); err != nil {
		t.Fatal(err)
	}
	return o, out
}

// biggest returns the ID of the update of kind with the most findings.
func biggest(t *testing.T, out finding.Output, kind string) string {
	t.Helper()
	list, err := thingsOf(out.Things)
	if err != nil {
		t.Fatal(err)
	}
	id, most := "", -1
	for _, th := range list {
		if field(th, "kind") == kind && len(keysOf(th)) > most {
			id, most = field(th, "id"), len(keysOf(th))
		}
	}
	if id == "" {
		t.Fatalf("no %s update", kind)
	}
	return id
}

// biggestPlan returns the ID of the repo update whose plan has the most
// folders.
func biggestPlan(t *testing.T, out finding.Output) string {
	t.Helper()
	list, err := thingsOf(out.Things)
	if err != nil {
		t.Fatal(err)
	}
	id, most := "", -1
	for _, th := range list {
		var plan []json.RawMessage
		_ = json.Unmarshal(th["plan"], &plan)
		if field(th, "kind") == "repo" && len(plan) > most {
			id, most = field(th, "id"), len(plan)
		}
	}
	if id == "" {
		t.Fatal("no repo thing")
	}
	return id
}

// defaultArgs are the arguments of the default call of each tool on a saved
// scan: only what the tool requires, from the biggest update and the first
// findings.
func defaultArgs(t *testing.T, out finding.Output) map[string]map[string]any {
	keys := []string{}
	for _, f := range out.Findings[:min(maxKeys, len(out.Findings))] {
		keys = append(keys, f.Key)
	}
	return map[string]map[string]any{
		"flare_update":    {"update_id": biggest(t, out, "repo")},
		"flare_repo_plan": {"update_id": biggestPlan(t, out)},
		"flare_finding":   {"key": out.Findings[0].Key},
		"flare_findings":  {"keys": keys},
	}
}

// largestArgs are the arguments that ask each read tool for the most it
// gives: the biggest page, the most keys, and for flare_not_checked the
// reason with the most inputs.
func largestArgs(t *testing.T, out finding.Output) map[string]map[string]any {
	args := defaultArgs(t, out)
	for _, name := range []string{"flare_actions", "flare_updates", "flare_update", "flare_advisories", "flare_marked", "flare_notifications"} {
		if args[name] == nil {
			args[name] = map[string]any{}
		}
		args[name]["limit"] = maxLimit
	}
	args["flare_not_checked"] = map[string]any{"reason": inventory.ReasonEcosystemNotInFeed, "limit": maxLimit}
	args["flare_repo_plan"]["limit"] = planMaxLimit
	return args
}

// answerEntries is how many entries the text of an answer gives.
func answerEntries(t *testing.T, body string) int {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, k := range listFields {
		var list []json.RawMessage
		if json.Unmarshal(m[k], &list) == nil {
			n += len(list)
		}
	}
	return n
}

// TestEveryReadToolStaysInTheAnswerBudget checks C4 of the plan: on the saved
// scan of a big Mac, the answer of every read tool, with its default
// arguments and with its largest, is at most answerBudget bytes, so that the
// text and its structured copy together stay under the 50,000 characters
// after which Claude Code saves a result to a file. A page of one entry may
// be bigger, because a page never gives none (rulings R479 and R490). The scan has 301
// updates, so flare_updates must page, and flare_repo_plan reads the monorepo
// with 60 plan folders, so the plan must page too.
func TestEveryReadToolStaysInTheAnswerBudget(t *testing.T) {
	o, out := largeScan(t)
	s := &server{o: o}
	defaults := defaultArgs(t, out)
	for _, set := range []struct {
		name string
		args map[string]map[string]any
	}{{"default", defaults}, {"largest", largestArgs(t, out)}} {
		for _, tl := range s.tools() {
			if !tl.read {
				continue
			}
			name := tl.tool.Name
			// A call reads the whole saved scan, which is slow under the
			// race detector, so a tool whose largest call is its default
			// call is asked once.
			if set.name == "largest" && reflect.DeepEqual(set.args[name], defaults[name]) {
				continue
			}
			calls := 0
			counted := func(ctx context.Context, a toolArgs) (map[string]any, error) {
				calls++
				return tl.fn(ctx, a)
			}
			raw, err := json.Marshal(set.args[name])
			if err != nil {
				t.Fatal(err)
			}
			req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: name, Arguments: raw}}
			res, err := s.handler(counted, true)(t.Context(), req)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			text := res.Content[0].(*mcp.TextContent).Text
			if res.IsError {
				t.Errorf("%s: error %s", name, text)
			}
			size := len(text)
			t.Logf("%s with the %s arguments: %d bytes, %d calls", name, set.name, size, calls)
			if calls > 1+maxPasses {
				t.Errorf("%s ran %d times, want at most %d", name, calls, 1+maxPasses)
			}
			if size <= answerBudget {
				continue
			}
			// A page never gives none, so an answer over the budget is
			// allowed only with one entry. The fit is an estimate from the
			// mean entry, so one entry can be over the budget although
			// neither it nor the fixed part is alone; the test logs which
			// of the three it is (rulings R479 and R490).
			entries, entryBytes := answerEntries(t, text), listBytes(t, text)
			fixed := size - entryBytes
			if entries > 1 {
				t.Errorf("%s answers %d bytes and %d entries with the %s arguments, want at most %d bytes", name, size, entries, set.name, answerBudget)
				continue
			}
			switch {
			case entryBytes > answerBudget:
				t.Logf("%s: the one entry alone is %d bytes, over the budget", name, entryBytes)
			case fixed > answerBudget:
				t.Logf("%s: the fixed part alone is %d bytes, over the budget", name, fixed)
			default:
				t.Logf("%s: the one entry (%d bytes) and the fixed part (%d bytes) are over the budget together", name, entryBytes, fixed)
			}
		}
	}
}

// listBytes is the number of bytes of the list fields of the text of an
// answer.
func listBytes(t *testing.T, body string) int {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, k := range listFields {
		var list []json.RawMessage
		if json.Unmarshal(m[k], &list) == nil {
			n += len(m[k])
		}
	}
	return n
}

// TestACutPageStillWalksEveryEntryOnce checks C4: when the budget cuts a
// page, next_cursor starts at the first entry that it left out, so a walk
// with cursors gives every entry once. It also checks the page fields: the
// size that the page used, and the note that says why it is short.
func TestACutPageStillWalksEveryEntryOnce(t *testing.T) {
	o, out := mediumScan(t)
	c := startServer(t, o)
	// One repo of 100 packages, so that the walk of its pages is short.
	const oneRepo = "repo|/Users/dev/code/project-00"
	tests := []struct {
		tool, list string
		args       map[string]any
		// cuts says that the budget must cut a page of 100 entries (20 for
		// the plan). The inputs of a reason are small (the 18000 notifications are
		// left out, because their walk takes minutes),
		// so their pages fit and the walk only checks the paging.
		cuts bool
	}{
		{"flare_actions", "actions", map[string]any{"update_id": oneRepo}, true},
		{"flare_updates", "updates", map[string]any{}, true},
		{"flare_update", "findings", map[string]any{"update_id": oneRepo}, true},
		{"flare_advisories", "advisories", map[string]any{}, true},
		{"flare_not_checked", "not_checked", map[string]any{"reason": inventory.ReasonEcosystemNotInFeed}, false},
		{"flare_repo_plan", "plan", map[string]any{"update_id": biggestPlan(t, out)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			args := map[string]any{"limit": maxLimit}
			if tt.tool == "flare_repo_plan" {
				args["limit"] = planMaxLimit
			}
			for k, v := range tt.args {
				args[k] = v
			}
			seen := map[string]bool{}
			cut, total, pages := false, -1, 0
			for {
				r := c.tool(tt.tool, args)
				if r.isError {
					t.Fatalf("page %d: error %s", pages, r.body["error"])
				}
				var entries []json.RawMessage
				var next *string
				var used int
				var note string
				decode(t, r, tt.list, &entries)
				decode(t, r, "next_cursor", &next)
				decode(t, r, "total", &total)
				decode(t, r, "limit", &used)
				_ = json.Unmarshal(r.body["page_note"], &note)
				if len(entries) == 0 {
					t.Fatalf("page %d holds no entry", pages)
				}
				if next != nil && (len(entries) != used || len(entries) < min(args["limit"].(int), maxLimit) && note == "") {
					t.Errorf("page %d gives %d entries with limit %d and note %q", pages, len(entries), used, note)
				}
				cut = cut || note != ""
				for _, e := range entries {
					if seen[string(e)] {
						t.Fatalf("an entry came twice: %.80s", e)
					}
					seen[string(e)] = true
				}
				pages++
				if next == nil {
					break
				}
				args["cursor"] = *next
			}
			if len(seen) != total {
				t.Errorf("the walk gave %d entries of %d", len(seen), total)
			}
			if tt.cuts && !cut {
				t.Errorf("the budget cut no page of %d entries, so the walk proved nothing", total)
			}
			t.Logf("%s: %d entries in %d pages", tt.tool, total, pages)
		})
	}
}

// TestFindingsOverTheBudgetNameTheKeysTheyLeftOut checks C4: flare_findings
// with 50 findings that do not fit gives the first ones, in the order of the
// keys, and the keys it left out in not_given with a note.
func TestFindingsOverTheBudgetNameTheKeysTheyLeftOut(t *testing.T) {
	// 60 findings of about 1.5 KB each, so that 50 keys pass the budget; a
	// scan of this size reads in milliseconds, where largeScan takes seconds.
	var fs []finding.Finding
	for i := range 60 {
		f := depFinding("/code/a", fmt.Sprintf("pkg%02d", i), fmt.Sprintf("CVE-2026-%04d", i), finding.List, feed.SeverityMedium)
		f.Summary = strings.Repeat("a long summary ", 60)
		fs = append(fs, f)
	}
	o, out := savedScan(t, fs)
	c := startServer(t, o)
	var keys []string
	for _, f := range out.Findings[:maxKeys] {
		keys = append(keys, f.Key)
	}
	r := c.tool("flare_findings", map[string]any{"keys": keys})
	var given []finding.Finding
	var notGiven []string
	var note string
	decode(t, r, "findings", &given)
	decode(t, r, "not_given", &notGiven)
	decode(t, r, "page_note", &note)
	if len(given) == 0 || len(notGiven) == 0 || note == "" {
		t.Fatalf("%d findings, not_given %v, note %q; want some of each", len(given), notGiven, note)
	}
	var order []string
	for _, f := range given {
		order = append(order, f.Key)
	}
	if got := append(order, notGiven...); !slices.Equal(got, keys) {
		t.Errorf("findings then not_given = %v, want the keys in their order", got)
	}
	// Asking again for the keys that were left out gives them.
	r = c.tool("flare_findings", map[string]any{"keys": notGiven})
	decode(t, r, "findings", &given)
	if len(given) == 0 || given[0].Key != notGiven[0] {
		t.Errorf("the second call gave %d findings, want it to start at %s", len(given), notGiven[0])
	}

	// One finding is given even when it alone is over the budget.
	big := out.Findings[0]
	big.Summary = strings.Repeat("x", answerBudget*2)
	out.Findings = []finding.Finding{big}
	saveOutput(t, o, out)
	r = c.tool("flare_findings", map[string]any{"keys": []string{big.Key}})
	decode(t, r, "findings", &given)
	if len(given) != 1 {
		t.Errorf("a finding over the budget alone: %d given, want 1", len(given))
	}
}

// TestAPageSaysWhenItIsShorterThanAsked checks C4: every page gives the
// size it used, 25 or 5 when the agent left it out, and a limit above the
// cap is cut with a note and not in silence (this changes ruling R444).
func TestAPageSaysWhenItIsShorterThanAsked(t *testing.T) {
	o, out := savedScan(t, twoRepos())
	c := startServer(t, o)
	plan := biggestPlan(t, out)
	tests := []struct {
		name, tool string
		args       map[string]any
		limit      int
		note       bool
	}{
		{"a list with no limit", "flare_actions", map[string]any{}, defaultLimit, false},
		{"a plan with no limit", "flare_repo_plan", map[string]any{"update_id": plan}, planLimit, false},
		{"a limit in range", "flare_actions", map[string]any{"limit": 7}, 7, false},
		{"a limit above the cap", "flare_actions", map[string]any{"limit": maxLimit + 1}, maxLimit, true},
		{"a plan limit above the cap", "flare_repo_plan", map[string]any{"update_id": plan, "limit": planMaxLimit + 1}, planMaxLimit, true},
	}
	for _, tt := range tests {
		r := c.tool(tt.tool, tt.args)
		var limit int
		var note string
		decode(t, r, "limit", &limit)
		_ = json.Unmarshal(r.body["page_note"], &note)
		if limit != tt.limit || (note != "") != tt.note {
			t.Errorf("%s: limit %d and note %q, want limit %d and a note: %v", tt.name, limit, note, tt.limit, tt.note)
		}
	}
}

// TestEveryToolAnswersWithItsSchema checks item A4 of the plan: each tool
// declares a loose output schema, and every answer that is not an error
// carries the same object as structured content and matches the schema, as
// a client checks it; an error has no structured content. It runs on the
// saved scan of a real scan (with the write tools), of a big Mac and of an
// empty output, where a nil list could become null.
func TestEveryToolAnswersWithItsSchema(t *testing.T) {
	realScan := func(t *testing.T) (engine.Options, map[string]map[string]any) {
		o := testOptions(t)
		enable(t, o)
		c := startServer(t, o)
		if r := c.tool("flare_scan", nil); r.isError {
			t.Fatalf("flare_scan: %s", r.body["error"])
		}
		out := lastOutput(t, o)
		args := defaultArgs(t, out)
		key := keyOf(t, out, "requests")
		args["flare_mark_irrelevant"] = map[string]any{"key": key, "reason": "only a test"}
		args["flare_unmark"] = map[string]any{"key": key}
		args["flare_scan"] = map[string]any{}
		return o, args
	}
	large := func(t *testing.T) (engine.Options, map[string]map[string]any) {
		o, out := largeScan(t)
		return o, defaultArgs(t, out)
	}
	empty := func(t *testing.T) (engine.Options, map[string]map[string]any) {
		o := testOptions(t)
		enable(t, o)
		saveOutput(t, o, finding.Output{Generated: testNow})
		return o, map[string]map[string]any{"flare_findings": {"keys": []string{"k"}}}
	}
	// strict says that every tool must answer; in the other rows a tool
	// whose parameter has no value gives an error, which must then have no
	// structured content.
	tests := []struct {
		name   string
		setup  func(*testing.T) (engine.Options, map[string]map[string]any)
		strict bool
	}{{"a real scan", realScan, true}, {"a big Mac", large, false}, {"an empty output", empty, false}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, args := tt.setup(t)
			c := startServer(t, o)
			schemas := c.outputSchemas()
			// The order of tools/list: flare_mark_irrelevant comes before
			// flare_unmark, so the unmark finds the agent's mark.
			for _, tl := range (&server{o: o}).tools() {
				name := tl.tool.Name
				schema := looseSchema(t, name, schemas[name])
				a, ok := args[name]
				if name == "flare_scan" && !ok {
					continue // a scan would replace the saved scan of this row
				}
				r := c.raw(name, a)
				if r.isError {
					if tt.strict {
						t.Errorf("%s: error %s, want an answer", name, r.text)
					}
					if r.structured != nil {
						t.Errorf("%s: an error result has structured content", name)
					}
					continue
				}
				var fromText, structured any
				if err := json.Unmarshal([]byte(r.text), &fromText); err != nil {
					t.Fatalf("%s: the text is not JSON: %v", name, err)
				}
				if err := json.Unmarshal(r.structured, &structured); err != nil {
					t.Fatalf("%s: structured content %q: %v", name, r.structured, err)
				}
				if !reflect.DeepEqual(fromText, structured) {
					t.Errorf("%s: the structured content differs from the text", name)
				}
				if err := schema.Validate(structured); err != nil {
					t.Errorf("%s: the answer does not match its output schema: %v", name, err)
				}
			}
		})
	}
	// The error of a tool has no structured content either.
	o := testOptions(t)
	if r := startServer(t, o).raw("flare_status", nil); !r.isError || r.structured != nil {
		t.Errorf("flare_status with access off: error %v, structured content %s; want an error with none", r.isError, r.structured)
	}
}

// looseSchema resolves the output schema of a tool and checks that it is as
// loose as a client needs: an object that allows any other field, and each
// top-level field typed with nothing nested inside.
func looseSchema(t *testing.T, name string, raw json.RawMessage) *jsonschema.Resolved {
	t.Helper()
	var shape struct {
		Type                 string                     `json:"type"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             []string                   `json:"required"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatalf("%s: output schema %s: %v", name, raw, err)
	}
	if shape.Type != "object" || shape.AdditionalProperties == nil || !*shape.AdditionalProperties || len(shape.Required) > 0 {
		t.Errorf("%s: output schema %s is not a loose object", name, raw)
	}
	for field, prop := range shape.Properties {
		var p map[string]any
		if err := json.Unmarshal(prop, &p); err != nil || len(p) != 1 || p["type"] == nil {
			t.Errorf("%s: field %s has the schema %s, want only a type", name, field, prop)
		}
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	resolved, err := s.Resolve(nil)
	if err != nil {
		t.Fatalf("%s: resolve the output schema: %v", name, err)
	}
	return resolved
}

// callHandler runs the handler of a tool body that the test injects, on a
// server with agent access on and no saved scan, and returns the result with
// its text decoded.
func callHandler(t *testing.T, fn toolFunc) (*mcp.CallToolResult, map[string]json.RawMessage) {
	t.Helper()
	o := testOptions(t)
	enable(t, o)
	s := &server{o: o}
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "flare_test", Arguments: json.RawMessage(`{}`)}}
	res, err := s.handler(fn, true)(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &body); err != nil {
		t.Fatal(err)
	}
	return res, body
}

// listTool is a tool body with n entries of entryBytes bytes each and a fixed
// part of fixedBytes bytes that no cut removes. It counts its calls and takes
// fewer entries when the handler sets fit, as the real tools do.
func listTool(n, entryBytes, fixedBytes int, calls *int) toolFunc {
	return func(_ context.Context, a toolArgs) (map[string]any, error) {
		*calls++
		take := n
		if a.fit > 0 {
			take = min(n, a.fit)
		}
		entries := make([]string, take)
		for i := range entries {
			entries[i] = strings.Repeat("e", entryBytes)
		}
		return map[string]any{"updates": entries, "update": strings.Repeat("f", fixedBytes)}, nil
	}
}

// TestAFailureInALaterPassGivesTheErrorBody checks the budget loop of ruling
// R479: when the tool fails on the second pass (a scan saved between the
// passes makes a cursor stale), the result is the error body. The first
// pass is over the budget and has no error field, so sending it with
// isError set would hide why the call failed.
func TestAFailureInALaterPassGivesTheErrorBody(t *testing.T) {
	calls := 0
	res, body := callHandler(t, func(_ context.Context, a toolArgs) (map[string]any, error) {
		calls++
		if calls > 1 {
			return nil, fail(codeStaleCursor, "the cursor belongs to an older scan")
		}
		return map[string]any{"updates": []string{strings.Repeat("e", answerBudget), strings.Repeat("e", 100)}}, nil
	})
	if !res.IsError {
		t.Error("isError is false, want true")
	}
	var code string
	_ = json.Unmarshal(body["error_code"], &code)
	if code != codeStaleCursor {
		t.Errorf("error_code = %q, want %q; body has %d fields", code, codeStaleCursor, len(body))
	}
	if len(res.Content[0].(*mcp.TextContent).Text) > answerBudget {
		t.Error("the error result is the body of the first pass")
	}
}

// TestAFixedPartOverTheBudgetNeedsFewPasses checks the budget loop: the fit
// comes from the bytes of the entries only, so a fixed part (the update of
// flare_update, with its actions) is not cut again and again. A fixed part
// that is over the budget alone gives one entry at once, and the number of
// passes never goes over maxPasses.
func TestAFixedPartOverTheBudgetNeedsFewPasses(t *testing.T) {
	tests := []struct {
		name                 string
		entryBytes, fixed    int
		wantCalls, wantFinal int // the final entry count; 0 means any that fits the budget
	}{
		{"a fixed part of a third of the budget", 300, 8000, 2, 0},
		{"a fixed part over the budget", 300, answerBudget + 1000, 2, 1},
		{"a big first entry", 3000, 100, 1 + maxPasses, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			res, body := callHandler(t, listTool(200, tt.entryBytes, tt.fixed, &calls))
			var updates []string
			_ = json.Unmarshal(body["updates"], &updates)
			size := len(res.Content[0].(*mcp.TextContent).Text)
			if calls > 1+maxPasses || (tt.wantCalls < 1+maxPasses && calls != tt.wantCalls) {
				t.Errorf("the tool ran %d times, want %d", calls, tt.wantCalls)
			}
			if tt.wantFinal > 0 && len(updates) != tt.wantFinal {
				t.Errorf("%d entries, want %d", len(updates), tt.wantFinal)
			}
			if size > answerBudget && len(updates) > 1 {
				t.Errorf("%d bytes with %d entries, want at most %d", size, len(updates), answerBudget)
			}
		})
	}
}

// TestFindingsGiveAFoundKeyAlthoughAMissingKeyComesFirst checks ruling R481:
// the keys that were not found are no findings, so they never use the room
// of the one finding that the answer always gives.
func TestFindingsGiveAFoundKeyAlthoughAMissingKeyComesFirst(t *testing.T) {
	o, out := savedScan(t, twoRepos())
	big := out.Findings[0]
	big.Summary = strings.Repeat("x", answerBudget*2)
	out.Findings = []finding.Finding{big}
	saveOutput(t, o, out)
	c := startServer(t, o)
	r := c.tool("flare_findings", map[string]any{"keys": []string{"no-such-key", big.Key}})
	var given []finding.Finding
	decode(t, r, "findings", &given)
	if len(given) != 1 || given[0].Key != big.Key {
		t.Errorf("%d findings given, want the found one", len(given))
	}
	// The tool alone, asked for one finding, also skips the missing key.
	res, err := (&server{o: o}).findings(t.Context(), toolArgs{Keys: []string{"no-such-key", big.Key}, fit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := res["findings"].([]finding.Finding); len(got) != 1 {
		t.Errorf("fit 1 gave %d findings, want 1", len(got))
	}
}

// TestFindingsNameAMissingKeyAfterTheCutAsNotFound checks ruling R490: every
// key that the scan does not have is in not_found, also when it comes after
// the cut. In not_given it would send the agent to ask again for a key that
// can never be found.
func TestFindingsNameAMissingKeyAfterTheCutAsNotFound(t *testing.T) {
	o, out := savedScan(t, twoRepos())
	if len(out.Findings) < 2 {
		t.Fatalf("the saved scan has %d findings, want 2 or more", len(out.Findings))
	}
	first, second := out.Findings[0].Key, out.Findings[1].Key
	res, err := (&server{o: o}).findings(t.Context(), toolArgs{Keys: []string{first, second, "no-such-key"}, fit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := res["not_found"].([]string); !slices.Equal(got, []string{"no-such-key"}) {
		t.Errorf("not_found = %q, want the missing key only", got)
	}
	if got := res["not_given"].([]string); !slices.Equal(got, []string{second}) {
		t.Errorf("not_given = %q, want the found key that the cut left out", got)
	}
}

// TestTheLastPassGivesOneEntry checks the cap of ruling R490: a tool whose
// entries are too uneven for the estimate of fitOf (here, one that drops one
// entry a pass and honours only a fit of 1) still ends after maxPasses
// passes, and the last pass gives one entry.
func TestTheLastPassGivesOneEntry(t *testing.T) {
	calls := 0
	res, body := callHandler(t, func(_ context.Context, a toolArgs) (map[string]any, error) {
		calls++
		take := 50 - (calls - 1)
		if a.fit == 1 {
			take = 1
		}
		entries := make([]string, take)
		for i := range entries {
			entries[i] = strings.Repeat("e", 1000)
		}
		return map[string]any{"updates": entries}, nil
	})
	var updates []string
	_ = json.Unmarshal(body["updates"], &updates)
	if calls != 1+maxPasses {
		t.Errorf("the tool ran %d times, want %d", calls, 1+maxPasses)
	}
	if len(updates) != 1 {
		t.Errorf("%d entries, want 1", len(updates))
	}
	if res.IsError {
		t.Error("isError is true, want false")
	}
}

func TestTheServerAnnouncesTheAppIconAsDataURIs(t *testing.T) {
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := NewServer(engine.Options{}).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	icons := cs.InitializeResult().ServerInfo.Icons
	if len(icons) == 0 {
		t.Fatal("the server announces no icon")
	}
	const prefix = "data:image/png;base64,"
	for _, ic := range icons {
		if strings.HasPrefix(ic.Source, "http") {
			t.Errorf("icon source %.30s would make a client fetch from a host", ic.Source)
		}
		b64, ok := strings.CutPrefix(ic.Source, prefix)
		if !ok {
			t.Fatalf("icon source %.30s is not a PNG data URI", ic.Source)
		}
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		b := img.Bounds()
		if got := fmt.Sprintf("%dx%d", b.Dx(), b.Dy()); len(ic.Sizes) != 1 || ic.Sizes[0] != got {
			t.Errorf("icon says sizes %v but the image is %s", ic.Sizes, got)
		}
	}
}

func TestEveryToolHasATitleInPlainWords(t *testing.T) {
	want := map[string]string{
		"flare_status": "Flare status", "flare_actions": "Fix actions", "flare_updates": "Updates to do",
		"flare_update": "Details of one update", "flare_advisories": "Advisories",
		"flare_findings": "Findings by key", "flare_repo_plan": "Repo fix plan",
		"flare_finding": "Details of one finding", "flare_marked": "Marked findings",
		"flare_not_checked": "What Flare could not check", "flare_notifications": "Flare notifications",
		"flare_scan": "Run a Flare scan", "flare_mark_irrelevant": "Mark a finding as not relevant", "flare_unmark": "Remove a mark",
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := NewServer(engine.Options{}).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	got := map[string]string{}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		got[tool.Name] = tool.Title
		if tool.Annotations != nil && tool.Annotations.Title != tool.Title {
			t.Errorf("%s: the annotation title %q differs from the title %q", tool.Name, tool.Annotations.Title, tool.Title)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tool titles = %v, want %v", got, want)
	}
}

// TestTheServerNamesNoToolOrFieldAfterAThing checks the owner's decision of
// 2026-11-09: a client sees "update" for what the engine calls a thing, in
// every tool name, parameter and top-level answer field.
func TestTheServerNamesNoToolOrFieldAfterAThing(t *testing.T) {
	o := testOptions(t)
	enable(t, o)
	var list struct {
		Tools []struct {
			Name         string          `json:"name"`
			InputSchema  json.RawMessage `json:"inputSchema"`
			OutputSchema json.RawMessage `json:"outputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(startServer(t, o).call("tools/list", map[string]any{}), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) == 0 {
		t.Fatal("the server lists no tool")
	}
	// names collects every property name of a schema, at any depth, so that
	// a parameter inside an object or an array is found too.
	var names func(v any, into *[]string)
	names = func(v any, into *[]string) {
		switch x := v.(type) {
		case map[string]any:
			if props, ok := x["properties"].(map[string]any); ok {
				for k := range props {
					*into = append(*into, k)
				}
			}
			for _, child := range x {
				names(child, into)
			}
		case []any:
			for _, child := range x {
				names(child, into)
			}
		}
	}
	for _, tl := range list.Tools {
		all := []string{tl.Name}
		for _, raw := range []json.RawMessage{tl.InputSchema, tl.OutputSchema} {
			var v any
			if len(raw) > 0 && json.Unmarshal(raw, &v) == nil {
				names(v, &all)
			}
		}
		for _, n := range all {
			if strings.Contains(strings.ToLower(n), "thing") {
				t.Errorf("%s: %q says thing; the agent surface says update", tl.Name, n)
			}
		}
	}
}
