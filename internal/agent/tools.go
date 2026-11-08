package agent

// This file holds the eleven tools (engine design 12.4 and 12.5, and the
// repo fix plan design, section 3). The read
// tools answer from the last output and the notified table; none of them
// computes findings. The agent gets the findings, the "not checked" list and
// the notifications, and never the full inventory (engine design 12.2).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/things"
)

// scanTimeout is how long flare_scan waits for its scan. A scan of a Mac with
// few changes takes seconds; the limit keeps a stuck scan from holding the
// agent's call and engine.lock for ever.
const scanTimeout = 10 * time.Minute

// keyParam describes the key parameter of the tools that take one.
const keyParam = "The finding key, as flare_actions or flare_marked gives it."

// thingParam describes the thing ID parameter of flare_repo_plan.
const thingParam = "The ID of a repo thing, as flare_things gives it (repo|<path>)."

// namedTool is one tool with its body. A read tool answers from the saved
// scan and changes nothing.
type namedTool struct {
	tool *mcp.Tool
	fn   toolFunc
	read bool
}

// tools returns the eleven tools in the order tools/list shows them.
func (s *server) tools() []namedTool {
	read := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
	noParams := schema()
	return []namedTool{
		{&mcp.Tool{Name: "flare_status", Annotations: read, InputSchema: noParams,
			Description: "The scan state: the time of the last scan, the feed seq and its age, stale feed shards, the shards the feed does not have (missing_shards, a known gap and not an error), scan errors and whether agent access is on."}, s.status, true},
		{&mcp.Tool{Name: "flare_actions", Annotations: read, InputSchema: schema(
			text("thing_id", "Only the actions of this thing, as flare_things gives its ID.", false),
			text("tier", "Only the actions of this tier: notify, top or list.", false),
			limitParam, cursorParam),
			Description: "What to do, most urgent first, one page at a time: each action (with its fix command or steps), its tier, the ID of its thing, the number of findings it fixes and the three most urgent of them, with their key, title, tier, severity, confidence and fix version. flare_thing with the thing ID gives every finding of the thing, and flare_finding or flare_findings the details of a finding."}, s.actions, true},
		{&mcp.Tool{Name: "flare_things", Annotations: read, InputSchema: noParams,
			Description: "The things to do, as the app shows them: each thing with its place, time word (today, this_week, later), reason (a reachable thing also says why it is reachable, in detail), effort, action, finding keys, counts (flaws by level, used in real attacks, likely to be used soon) and, for a host browser, a note on its engine; the details of each flaw come from flare_finding with a finding key, and the fix plan of a repo from flare_repo_plan with its thing ID. Then the things done since the last summary and the progress counts. A thing with not_checked set was not looked at again in the last scan; it never means safe. The agent cannot put a thing aside until tomorrow."}, s.things, true},
		{&mcp.Tool{Name: "flare_repo_plan", Annotations: read, InputSchema: schema(text("thing_id", thingParam, true)),
			Description: "The fix plan of one repo: for each project folder (one lock file, go.mod or Dockerfile folder, most urgent first), the folder, its tool and lock file, and its steps in order (remove, update, refresh, major, other). Each step has its commands, notes, the optional checks to run after the change (a pip check runs in the virtual environment of the project), the override snippet of a refresh step, and its packages with the installed and fixed versions, the parent that brings an indirect package in, the manifest line of a direct package and the release notes link of a new major. Then the Dependabot page of the repo when it has a GitHub remote. Flare never runs a command: show it to the user or run it only when the user asks."}, s.repoPlan, true},
		{&mcp.Tool{Name: "flare_finding", Annotations: read, InputSchema: schema(text("key", keyParam, true)),
			Description: "One finding with all its fields: the component and where it is, the vulnerability, severity, KEV and EPSS, the blast radius, the confidence and its reasons, the proof links and the fix."}, s.finding, true},
		{&mcp.Tool{Name: "flare_marked", Annotations: read, InputSchema: schema(limitParam, cursorParam),
			Description: "The findings marked irrelevant, one page at a time, with who marked each one (owner or agent), why and when. flare_finding gives the details of one."}, s.marked, true},
		{&mcp.Tool{Name: "flare_not_checked", Annotations: read, InputSchema: noParams,
			Description: "What Flare found but could not check, with the reason. Apps that are not in the product mapping are given as one count. Not checked never means safe."}, s.notChecked, true},
		{&mcp.Tool{Name: "flare_notifications", Annotations: read, InputSchema: noParams,
			Description: "The notifications Flare sent the user, with the finding key, vulnerability ID, tier, date and channel (alert, summary, reminder, or first: recorded at the first scan and never shown, so not told)."}, s.notifications, true},
		{&mcp.Tool{Name: "flare_scan", InputSchema: noParams,
			Description: "Start a new scan, for example to check that a fix worked, and wait for it (up to 10 minutes). If a scan already runs, the answer says so at once; wait and call flare_status. A scan started here records no notification as sent."}, s.scan, false},
		{&mcp.Tool{Name: "flare_mark_irrelevant", InputSchema: schema(text("key", keyParam, true), text("reason", "Why the finding does not matter on this Mac.", true)),
			Description: "Mark a finding irrelevant, with a reason. It moves to the marked list at the next scan and comes back if it becomes more urgent. Findings that notify because of KEV or a malicious package cannot be marked by the agent, nor can a finding that notifies before the user got its notification."}, s.mark, false},
		{&mcp.Tool{Name: "flare_unmark", InputSchema: schema(text("key", keyParam, true)),
			Description: "Remove a mark that the agent made. Marks that the user made cannot be removed by the agent."}, s.unmark, false},
	}
}

// lastOutput returns the output of the last scan, or a no_scan error.
func (s *server) lastOutput() (finding.Output, error) {
	var out finding.Output
	var ok bool
	err := readDB(s.o, func(db *edb.DB) error {
		body, found, err := db.LastOutput()
		if err != nil || !found {
			return err
		}
		ok = true
		return json.Unmarshal(body, &out)
	})
	if errors.Is(err, edb.ErrNoDatabase) {
		err = nil
	}
	if err != nil {
		return finding.Output{}, err
	}
	if !ok {
		return finding.Output{}, fail(codeNoScan, "no scan has finished yet; call flare_scan")
	}
	return out, nil
}

// dataState returns the errors of the saved scan and whether it was
// complete: no error line and no stale shard. A missing shard does not count
// (completeOf). With no saved scan there is nothing complete to answer from.
func (s *server) dataState() ([]string, bool, error) {
	out, err := s.lastOutput()
	var te *toolError
	if errors.As(err, &te) && te.code == codeNoScan {
		return []string{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return out.Errors, completeOf(out), nil
}

// completeOf reports whether an output covers everything it was asked to:
// no error line (an area, the ports, a save) and no stale shard. A missing
// shard (one the feed never lists, such as Cargo or Ubuntu) is a known gap of
// the feed and leaves the scan complete (ruling R46): with it, a Mac with one
// Ubuntu image would never read as complete. The status names the missing
// shards, and their components are in the not checked list.
func completeOf(out finding.Output) bool {
	return len(out.Errors) == 0 && len(out.Stale) == 0
}

// brief is the short form of a finding in a list. FixVersion is the version
// to update to, empty when the finding has none.
type brief struct {
	Key        string        `json:"key"`
	Title      string        `json:"title"`
	Component  string        `json:"component"`
	Version    string        `json:"version"`
	VulnID     string        `json:"vuln_id"`
	Tier       string        `json:"tier"`
	Severity   string        `json:"severity"`
	Confidence string        `json:"confidence"`
	FixVersion string        `json:"fix_version"`
	Mark       *finding.Mark `json:"mark,omitempty"`
}

func briefOf(f finding.Finding) brief {
	title := f.Summary
	if title == "" {
		title = f.VulnID + " in " + f.Component.Name
	}
	return brief{
		Key: f.Key, Title: title, Component: f.Component.Name, Version: f.Component.Version, VulnID: f.VulnID,
		Tier: f.Tier, Severity: f.Severity.Level, Confidence: f.Confidence, FixVersion: f.Fix.Version, Mark: f.Mark,
	}
}

// statusOf is the scan state of an output (engine design 12.4).
func (s *server) statusOf(out finding.Output, st edb.Settings) (map[string]any, error) {
	var seq int64
	var generated time.Time
	var hasGenerated bool
	err := readDB(s.o, func(db *edb.DB) error {
		var err error
		if _, seq, err = db.FeedState(); err != nil {
			return err
		}
		generated, hasGenerated, err = db.FeedGenerated()
		return err
	})
	if err != nil && !errors.Is(err, edb.ErrNoDatabase) {
		return nil, err
	}
	data := map[string]any{
		"last_scan":          out.Generated,
		"feed_seq":           seq,
		"stale_shards":       out.Stale,
		"missing_shards":     out.Missing,
		"errors":             out.Errors,
		"complete":           completeOf(out),
		"agent_access":       st.AgentAccess,
		"agent_access_since": st.AgentAccessSince,
		"findings":           len(out.Findings),
		"marked":             len(out.Marked),
		"not_checked":        len(agentNotChecked(out.NotChecked)),
		"actions":            len(out.Actions),
	}
	if hasGenerated {
		data["feed_generated"] = generated
		data["feed_age_hours"] = int(s.now().Sub(generated).Hours())
	}
	return data, nil
}

func (s *server) now() time.Time {
	if s.o.Now != nil {
		return s.o.Now()
	}
	return time.Now()
}

func (s *server) status(context.Context, toolArgs) (map[string]any, error) {
	st, err := LoadSettings(s.o)
	if err != nil {
		return nil, err
	}
	out, err := s.lastOutput()
	var te *toolError
	if errors.As(err, &te) && te.code == codeNoScan {
		// The state of the feed and of access is still worth telling.
		data, err := s.statusOf(finding.NewOutput(), st)
		if err != nil {
			return nil, err
		}
		data["last_scan"] = nil
		data["message"] = te.msg
		return data, nil
	}
	if err != nil {
		return nil, err
	}
	return s.statusOf(out, st)
}

// actionEntry is one action with the most urgent findings that it fixes.
// An action of a browser or of macOS fixes hundreds of findings, so the
// entry names only topFindings of them and counts the rest (ruling R446);
// flare_thing with the thing ID gives every finding of the thing.
type actionEntry struct {
	Action       finding.Action `json:"action"`
	Tier         string         `json:"tier"`
	ThingID      string         `json:"thing_id"`
	FindingCount int            `json:"finding_count"`
	TopFindings  []brief        `json:"top_findings"`
}

// topFindings is how many findings an entry of flare_actions names.
const topFindings = 3

// groupTiers are the tiers that an action can have: a hidden finding makes
// no action.
var groupTiers = []string{finding.Notify, finding.Top, finding.List}

// actions gives the actions of the saved scan, most urgent first, one page
// at a time, and only those of one thing or one tier when the agent asks.
// The thing of an action comes from the saved things and not from the
// components, so that the ID is the one that flare_things gave the agent.
func (s *server) actions(_ context.Context, a toolArgs) (map[string]any, error) {
	if err := oneOf("tier", a.Tier, groupTiers); err != nil {
		return nil, err
	}
	out, err := s.lastOutput()
	if err != nil {
		return nil, err
	}
	offset, limit, err := pageOf(a, out.Generated)
	if err != nil {
		return nil, err
	}
	list, err := thingsOf(orEmpty(out.Things, `[]`))
	if err != nil {
		return nil, err
	}
	if a.ThingID != "" && thingByID(list, a.ThingID) == nil {
		return nil, noThing(a.ThingID)
	}
	thingOf := thingOfKeys(list)
	type picked struct {
		g     finding.ActionGroup
		thing string
	}
	var groups []picked
	for _, g := range out.Actions {
		if a.Tier != "" && g.Tier != a.Tier {
			continue
		}
		// An action belongs to the thing of its findings. The findings of
		// one action are of one component, so they share a thing; the first
		// key that has a thing names it.
		thing, in := "", a.ThingID == ""
		for _, k := range g.FindingKeys {
			id := thingOf[k]
			if thing == "" {
				thing = id
			}
			in = in || id == a.ThingID
		}
		if in {
			groups = append(groups, picked{g, thing})
		}
	}
	page, fields := paged(groups, offset, limit, out.Generated)
	byKey := findingsByKey(out.Findings)
	entries := make([]actionEntry, 0, len(page))
	for _, p := range page {
		var fs []finding.Finding
		for _, k := range p.g.FindingKeys {
			if f, ok := byKey[k]; ok {
				fs = append(fs, f)
			}
		}
		e := actionEntry{Action: p.g.Action, Tier: p.g.Tier, ThingID: p.thing, FindingCount: len(p.g.FindingKeys), TopFindings: briefs(mostUrgent(fs), topFindings)}
		entries = append(entries, e)
	}
	fields["last_scan"], fields["actions"] = out.Generated, entries
	return fields, nil
}

// oneOf checks the value of a filter. A value that the tool does not know is
// an error and not an empty list (ruling R445): an agent that wrote
// "this week" for this_week would otherwise tell the person that nothing is
// due this week.
func oneOf(name, value string, known []string) error {
	if value == "" || slices.Contains(known, value) {
		return nil
	}
	return fail(codeBadRequest, "%s must be one of %s", name, strings.Join(known, ", "))
}

// findingsByKey maps each finding of fs to its key.
func findingsByKey(fs ...[]finding.Finding) map[string]finding.Finding {
	out := map[string]finding.Finding{}
	for _, list := range fs {
		for _, f := range list {
			out[f.Key] = f
		}
	}
	return out
}

// mostUrgent sorts fs most urgent first, in the order in which the thing
// builder picked the main action of a thing.
func mostUrgent(fs []finding.Finding) []finding.Finding {
	slices.SortFunc(fs, func(a, b finding.Finding) int {
		switch {
		case things.MoreUrgent(a, b):
			return -1
		case things.MoreUrgent(b, a):
			return 1
		}
		return 0
	})
	return fs
}

// briefs gives the brief form of the first n findings of fs, or of all of
// them when n is 0.
func briefs(fs []finding.Finding, n int) []brief {
	if n > 0 && len(fs) > n {
		fs = fs[:n]
	}
	out := make([]brief, 0, len(fs))
	for _, f := range fs {
		out = append(out, briefOf(f))
	}
	return out
}

// things gives the things, the done things and the progress counts of the
// saved scan as the scan wrote them, except the flaw list and the plan of
// each thing. The
// agent only reads them: it has no tool for the "Tomorrow" mark, because an
// agent that hides an alert for a day hides it from the person (things
// design, section 5).
func (s *server) things(context.Context, toolArgs) (map[string]any, error) {
	out, err := s.lastOutput()
	if err != nil {
		return nil, err
	}
	list, err := withoutDetail(orEmpty(out.Things, `[]`))
	if err != nil {
		return nil, err
	}
	return map[string]any{"last_scan": out.Generated, "things": list,
		"done": orEmpty(out.Done, `[]`), "progress": orEmpty(out.Progress, `{}`)}, nil
}

// withoutDetail removes flaw_list and plan from each thing (ruling R147). A
// browser thing has hundreds of flaws (Arc had 419 on the owner's Mac, about
// 150 KB), and a monorepo has a plan for each of its lock files, which is
// more than an agent's tool result can hold. The counts and the note stay;
// the agent reads each flaw with flare_finding by its finding key, and the
// plan of one repo with flare_repo_plan. Every other field stays as the scan
// wrote it, so a field that this code does not know still reaches the agent.
func withoutDetail(raw json.RawMessage) (json.RawMessage, error) {
	list, err := thingsOf(raw)
	if err != nil {
		return nil, err
	}
	for _, t := range list {
		delete(t, "flaw_list")
		delete(t, "plan")
	}
	return json.Marshal(list)
}

// thingsOf reads the things of the saved scan field by field.
func thingsOf(raw json.RawMessage) ([]map[string]json.RawMessage, error) {
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("read the things of the saved scan: %w", err)
	}
	return list, nil
}

// field returns a string field of a saved thing, or "" when it has none.
func field(t map[string]json.RawMessage, name string) string {
	var v string
	_ = json.Unmarshal(t[name], &v)
	return v
}

// keysOf returns the finding keys of a saved thing.
func keysOf(t map[string]json.RawMessage) []string {
	var keys []string
	_ = json.Unmarshal(t["finding_keys"], &keys)
	return keys
}

// thingByID returns the saved thing with the ID, or nil.
func thingByID(list []map[string]json.RawMessage, id string) map[string]json.RawMessage {
	for _, t := range list {
		if field(t, "id") == id {
			return t
		}
	}
	return nil
}

// thingOfKeys maps each finding key of the saved things to its thing ID.
func thingOfKeys(list []map[string]json.RawMessage) map[string]string {
	out := map[string]string{}
	for _, t := range list {
		id := field(t, "id")
		for _, k := range keysOf(t) {
			out[k] = id
		}
	}
	return out
}

// noThing is the error for a thing ID that the saved scan does not have.
func noThing(id string) error {
	return fail(codeNotFound, "the last scan has no thing with ID %q; call flare_things for the IDs", id)
}

// repoPlan gives the plan of one repo thing of the saved scan, as the scan
// wrote it, with its name, location and Dependabot page (repo fix plan
// design, section 3). The plan holds package names and paths of the Mac, so
// the handler adds the privacy note as it does to every result.
func (s *server) repoPlan(_ context.Context, a toolArgs) (map[string]any, error) {
	id := strings.TrimSpace(a.ThingID)
	if id == "" {
		return nil, fail(codeBadRequest, "thing_id is required")
	}
	out, err := s.lastOutput()
	if err != nil {
		return nil, err
	}
	list, err := thingsOf(orEmpty(out.Things, `[]`))
	if err != nil {
		return nil, err
	}
	t := thingByID(list, id)
	if t == nil {
		return nil, noThing(id)
	}
	if field(t, "kind") != things.KindRepo {
		return nil, fail(codeBadRequest, "the thing %q is not a repo; only a repo has a fix plan", id)
	}
	return map[string]any{"last_scan": out.Generated, "thing_id": id, "name": field(t, "name"), "location": field(t, "location"),
		"plan": orEmpty(t["plan"], `[]`), "dependabot_url": field(t, "dependabot_url")}, nil
}

// orEmpty gives raw, or empty when the saved output has no value for the
// field. An output saved before schema 3 has no things, done or progress,
// and the agent must get the empty list or object that finding.NewOutput
// gives, not null.
func orEmpty(raw json.RawMessage, empty string) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(empty)
	}
	return raw
}

func (s *server) finding(_ context.Context, a toolArgs) (map[string]any, error) {
	if strings.TrimSpace(a.Key) == "" {
		return nil, fail(codeBadRequest, "key is required")
	}
	out, err := s.lastOutput()
	if err != nil {
		return nil, err
	}
	for _, f := range slices.Concat(out.Findings, out.Marked) {
		if f.Key == a.Key {
			return map[string]any{"finding": f}, nil
		}
	}
	return nil, fail(codeNotFound, "the last scan has no finding with key %q", a.Key)
}

// marked gives the marked findings, one page at a time, in the order of
// the saved scan (by key).
func (s *server) marked(_ context.Context, a toolArgs) (map[string]any, error) {
	out, err := s.lastOutput()
	if err != nil {
		return nil, err
	}
	offset, limit, err := pageOf(a, out.Generated)
	if err != nil {
		return nil, err
	}
	page, fields := paged(out.Marked, offset, limit, out.Generated)
	fields["last_scan"], fields["marked"] = out.Generated, briefs(page, 0)
	return fields, nil
}

func (s *server) notChecked(context.Context, toolArgs) (map[string]any, error) {
	out, err := s.lastOutput()
	if err != nil {
		return nil, err
	}
	return map[string]any{"last_scan": out.Generated, "not_checked": agentNotChecked(out.NotChecked)}, nil
}

// agentNotChecked is the not checked list as the agent gets it (ruling R48).
// The apps that are not in the mapping are most of the apps on a Mac, and
// their names are inventory, which the agent does not get (engine design
// 12.2); so they become one entry with their count. A not checked app tells
// the agent nothing it can act on beyond that count. Every other entry keeps
// its name, because it names a gap the person may want to close. The local
// JSON output keeps the full list for the app.
func agentNotChecked(list []inventory.NotChecked) []inventory.NotChecked {
	out := make([]inventory.NotChecked, 0, len(list))
	apps := 0
	for _, nc := range list {
		if nc.Kind == inventory.KindApp && nc.Reason == inventory.ReasonNotInMapping {
			apps++
			continue
		}
		out = append(out, nc)
	}
	if apps > 0 {
		name := fmt.Sprintf("%d apps not in the mapping", apps)
		if apps == 1 {
			name = "1 app not in the mapping"
		}
		out = append(out, inventory.NotChecked{Kind: inventory.KindApp, Name: name, Reason: inventory.ReasonNotInMapping})
	}
	return out
}

// sentEntry is one row of the notified table.
type sentEntry struct {
	Key    string    `json:"key"`
	VulnID string    `json:"vuln_id"`
	Tier   string    `json:"tier"`
	Date   time.Time `json:"date"`
	// Channel says how the finding reached the person: alert, summary,
	// reminder or first (told to nobody: the first scan only recorded it).
	Channel string `json:"channel"`
}

func (s *server) notifications(context.Context, toolArgs) (map[string]any, error) {
	var rows map[string]edb.NotifiedRow
	if err := readDB(s.o, func(db *edb.DB) error {
		var err error
		rows, err = db.Notified()
		return err
	}); err != nil && !errors.Is(err, edb.ErrNoDatabase) {
		return nil, err
	}
	list := make([]sentEntry, 0, len(rows))
	for _, r := range rows {
		list = append(list, sentEntry{Key: r.Key, VulnID: r.VulnID, Tier: r.Tier, Date: r.Date, Channel: r.Channel})
	}
	// The newest first, then by key, so two calls give the same list.
	slices.SortFunc(list, func(a, b sentEntry) int {
		if c := b.Date.Compare(a.Date); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return map[string]any{"notifications": list}, nil
}

// scan runs one scan of the stored folders. It is a background run, and it
// records no notification as sent (engine design 12.5): only the owner's
// scans do, so the agent cannot use up a notification before the person
// sees it. A held engine.lock answers at once, because lock.Acquire does not
// wait.
func (s *server) scan(ctx context.Context, _ toolArgs) (map[string]any, error) {
	o := s.o
	o.Folders = nil
	o.Background = true
	o.Workers = 2
	o.NoNotifyState = true
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	out, _, err := engine.Run(ctx, o)
	if errors.Is(err, lock.ErrLocked) {
		return nil, fail(codeScanRunning, "a scan is running; wait, then call flare_status to see when the last scan ended")
	}
	if err != nil {
		return nil, err
	}
	st, err := LoadSettings(s.o)
	if err != nil {
		return nil, err
	}
	return s.statusOf(out, st)
}

// mark stores the agent's irrelevant mark. The finding moves to the marked
// list at the next scan, because the server never computes findings.
func (s *server) mark(_ context.Context, a toolArgs) (map[string]any, error) {
	if strings.TrimSpace(a.Key) == "" || strings.TrimSpace(a.Reason) == "" {
		return nil, fail(codeBadRequest, "key and reason are required")
	}
	if err := engine.AgentMark(s.o, a.Key, a.Reason); err != nil {
		return nil, writeError(err)
	}
	return map[string]any{"marked": a.Key, "who": edb.WhoAgent,
		"next": "The finding moves to the marked list at the next scan; call flare_scan to see it now."}, nil
}

// unmark removes the agent's own mark.
func (s *server) unmark(_ context.Context, a toolArgs) (map[string]any, error) {
	if strings.TrimSpace(a.Key) == "" {
		return nil, fail(codeBadRequest, "key is required")
	}
	if err := engine.AgentUnmark(s.o, a.Key); err != nil {
		return nil, writeError(err)
	}
	return map[string]any{"unmarked": a.Key,
		"next": "The finding is back in the list at the next scan; call flare_scan to see it now."}, nil
}

// writeError gives a mark or unmark error its code.
func writeError(err error) error {
	switch {
	case errors.Is(err, engine.ErrAgentRefused), errors.Is(err, engine.ErrWouldReplaceReview):
		return fail(codeRefused, "%v", err)
	case errors.Is(err, engine.ErrNoFinding), errors.Is(err, edb.ErrNoMark):
		return fail(codeNotFound, "%v", err)
	case errors.Is(err, lock.ErrLocked):
		return fail(codeScanRunning, "a scan is running; try again when it ends")
	}
	return err
}
