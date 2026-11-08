package agent

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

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
// things, more than the owner's Mac), 600 Cargo.lock files and 50 unmapped
// apps that Flare could not check, and a notification for every finding.
// The actions, the things and the plans come from the real builders, so
// each tool answers from the sizes that a scan writes.
func largeScan(t *testing.T) (engine.Options, finding.Output) {
	t.Helper()
	var fs []finding.Finding
	for d := range 60 {
		folder := fmt.Sprintf("packages/workspace-package-%02d", d)
		for p := range 50 {
			f := depFinding(largeMonorepo, fmt.Sprintf("@scope/package-number-%03d", p), fmt.Sprintf("GHSA-m%02d%02d-abcd-efgh", d, p), finding.List, feed.SeverityHigh)
			fs = append(fs, inFolder(f, folder))
		}
	}
	for a := range 250 {
		fs = append(fs, appFinding(fmt.Sprintf("Tool %03d", a), fmt.Sprintf("CVE-2026-9%04d", a), finding.List, feed.SeverityMedium))
	}
	for r := range 25 {
		repo := fmt.Sprintf("/Users/dev/code/project-%02d", r)
		for p := range 300 {
			tier := finding.List
			if p%50 == 0 {
				tier = finding.Top
			}
			fs = append(fs, depFinding(repo, fmt.Sprintf("@scope/package-number-%03d", p), fmt.Sprintf("GHSA-%02d%03d-abcd-efgh", r, p), tier, feed.SeverityHigh))
		}
	}
	for a := range 25 {
		for v := range 300 {
			fs = append(fs, appFinding(fmt.Sprintf("Browser %02d", a), fmt.Sprintf("CVE-2026-%02d%03d", a, v), finding.Top, feed.SeverityCritical))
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

// biggest returns the ID of the thing of kind with the most findings.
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
		t.Fatalf("no %s thing", kind)
	}
	return id
}

// biggestPlan returns the ID of the repo thing whose plan has the most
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
// scan: only what the tool requires, from the biggest thing and the first
// findings.
func defaultArgs(t *testing.T, out finding.Output) map[string]map[string]any {
	keys := []string{}
	for _, f := range out.Findings[:min(maxKeys, len(out.Findings))] {
		keys = append(keys, f.Key)
	}
	return map[string]map[string]any{
		"flare_thing":     {"thing_id": biggest(t, out, "repo")},
		"flare_repo_plan": {"thing_id": biggestPlan(t, out)},
		"flare_finding":   {"key": out.Findings[0].Key},
		"flare_findings":  {"keys": keys},
	}
}

// TestEveryReadToolStaysUnder100KB checks item 8 of the plan: on the saved
// scan of a big Mac, the default answer of every read tool is under 100 KB,
// which an MCP client takes. The dry run of 2026-11-08 read 1.3 MB from
// flare_actions on the owner's Mac. The scan has 301 things, so flare_things
// must page, and flare_repo_plan reads the monorepo with 60 plan folders,
// so the plan must page too.
func TestEveryReadToolStaysUnder100KB(t *testing.T) {
	o, out := largeScan(t)
	c := startServer(t, o)
	args := defaultArgs(t, out)
	for _, tl := range (&server{o: o}).tools() {
		if !tl.read {
			continue
		}
		r := c.raw(tl.tool.Name, args[tl.tool.Name])
		if r.isError {
			t.Errorf("%s: error %s", tl.tool.Name, r.text)
		}
		size := len(r.text)
		t.Logf("%s: %d bytes", tl.tool.Name, size)
		if size >= 100*1024 {
			t.Errorf("%s answers %d KB by default, want under 100 KB", tl.tool.Name, size/1024)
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
