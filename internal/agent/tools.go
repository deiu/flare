package agent

// This file holds the fourteen tools (engine design 12.4 and 12.5, and the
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
const keyParam = "The finding key, as flare_update, flare_actions, flare_advisories or flare_marked gives it."

// updateParam and repoParam describe the update ID parameter of flare_update
// and of flare_repo_plan.
const (
	updateParam = "The ID of an update, as flare_updates gives it, or the ID of an entry of the Docker group, as flare_update of docker gives it."
	repoParam   = "The ID of a repo update, as flare_updates gives it (repo|<path>)."
)

// namedTool is one tool with its body. A read tool answers from the saved
// scan and changes nothing.
type namedTool struct {
	tool *mcp.Tool
	fn   toolFunc
	read bool
	out  fields
}

// The top-level fields that the tools share: the time of the saved scan
// and the page fields.
var (
	scanField = fields{"last_scan": "string"}
	pageField = fields{"total": "integer", "limit": "integer", "next_cursor": nullable("string"), "page_note": "string"}
)

// statusFields are the fields of flare_status and of flare_scan.
var statusFields = fields{
	"last_scan": nullable("string"), "feed_seq": "integer", "stale_shards": "object", "missing_shards": "array",
	"errors": "array", "complete": "boolean", "agent_access": "boolean", "agent_access_since": "string",
	"findings": "integer", "marked": "integer", "not_checked": "integer", "not_checked_unmapped_apps": "integer", "actions": "integer",
	"advisories": "integer",
	"feed_generated": "string", "feed_age_hours": "integer", "message": "string", "area_scans": "object",
}

// toolTitles are the names that a client shows for the tools. Without a title
// a client turns flare_update into "Flare update". The tool names stay as they
// are, because agents and configs use them.
var toolTitles = map[string]string{
	"flare_status":          "Flare status",
	"flare_actions":         "Fix actions",
	"flare_updates":         "Updates to do",
	"flare_update":          "Details of one update",
	"flare_advisories":      "Advisories",
	"flare_findings":        "Findings by key",
	"flare_repo_plan":       "Repo fix plan",
	"flare_finding":         "Details of one finding",
	"flare_marked":          "Marked findings",
	"flare_not_checked":     "What Flare could not check",
	"flare_notifications":   "Flare notifications",
	"flare_scan":            "Run a Flare scan",
	"flare_mark_irrelevant": "Mark a finding as not relevant",
	"flare_unmark":          "Remove a mark",
}

// tools returns the fourteen tools in the order tools/list shows them.
func (s *server) tools() []namedTool {
	read := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
	noParams := schema()
	return []namedTool{
		{&mcp.Tool{Name: "flare_status", Annotations: read, InputSchema: noParams,
			Description: "The scan state: the time of the last scan, the feed seq and its age, stale feed shards, the shards the feed does not have (missing_shards, a known gap and not an error), scan errors, whether agent access is on, and counts. not_checked counts every input that Flare could not check; it is the sum of the counts of the groups of flare_not_checked, and not_checked_unmapped_apps says how many of them are apps that are not in the product mapping (flare_not_checked gives those only as a count). findings and marked count the findings and the marked findings, actions the action groups, and advisories the advisory items of flare_advisories (flaws with no upgrade to run). area_scans says when each area (mac, code, docker) was last scanned; a check of one area moves only that area's time, so it can be newer than the time of the last scan."}, s.status, true, statusFields},
		{&mcp.Tool{Name: "flare_actions", Annotations: read, InputSchema: schema(
			text("update_id", "Only the actions of this update, as flare_updates gives its ID. The ID of the Docker group (docker) gives the actions of every entry, and the ID of one of its entries gives that entry's.", false),
			text("tier", "Only the actions of this tier: notify, top or list.", false),
			limitParam, cursorParam),
			Description: "What to do, most urgent first, one page at a time: each action (with its fix command or steps), its tier, the ID of its update, the number of findings it fixes and the three most urgent of them, with their key, title, tier, severity, confidence and fix version. flare_update with the update ID gives every finding of the update, and flare_finding or flare_findings the details of a finding. The ID of the Docker group (docker) gives the actions of every entry of the group, and the ID of an entry the actions of that entry. An action has the tier of its most urgent finding (notify, top or list); the update that holds it has its time word from the same rule (today is notify, this_week is top, later is list), and its reason names the worst flaw, not the time word."}, s.actions, true, join(scanField, pageField, fields{"actions": "array"})},
		{&mcp.Tool{Name: "flare_updates", Annotations: read, InputSchema: schema(
			text("when", "Only the updates of this time word: today, this_week or later.", false),
			text("place", "Only the updates of this place: mac (apps and tools) or code.", false),
			text("kind", "Only the updates of this kind: app, macos, safari, homebrew, runtime, extension, image (the kind of an older scan), docker (the group of Docker images) or repo.", false),
			limitParam, cursorParam),
			Description: "The updates to do, in the order of the app, one page at a time: each update with its ID, place, kind, time word (today, this_week, later), reason (a reachable update also says why it is reachable, in detail), effort, main action, counts (flaws by level, used in real attacks, likely to be used soon), the number of its findings and, for a host browser, a note on its engine. When an update also has advisories with no upgrade to run, advisory_count counts those advisory flaws (call flare_advisories with the update ID to see them). An app also gives a one-sentence description. A repo update also gives the number of steps of its fix plan and its first command with the folder to run it in, the number of its step and the step's tier (a long command is left out and long is true; flare_update gives it). The steps are numbered from 1 over every folder of the plan. When the last step that fixes a flaw of the plan's highest tier is another step, urgent_step names it: the first command alone does not fix every flaw of that tier. Run the steps in plan order up to and including it, because a step can need the one before it. The first page also gives the updates done since the last summary, with the same when, place and kind filters, each with its finding_count and done_at; not_recorded true (with done_note) means that only a scan that records no update as done, such as flare_scan, found it done, so done_at is the time of that scan and is not kept yet. Every page gives the progress counts: progress counts the Today updates only, by place (mac, code), as done since the day began and left; updates of this_week and later are not in it. flare_update with an update ID gives the actions and the findings of the update, and flare_repo_plan the fix plan of a repo. An update with not_checked set was not looked at again in the last scan; it never means safe. The Docker images are one update of kind docker, with the number of its entries and a summary of its counts; flare_update with its ID gives the entries. The agent cannot put an update aside until tomorrow." + whenNote}, s.updates, true, join(scanField, pageField, fields{"updates": "array", "done": "array", "done_note": "string", "progress": "object"})},
		{&mcp.Tool{Name: "flare_update", Annotations: read, InputSchema: schema(text("update_id", updateParam, true), limitParam, cursorParam),
			Description: "One update with every field except its flaw list and its fix plan (an app also gives its description, its release notes link and its home page, and the update steps of its actions): its actions (the first 25 and their count; flare_actions with the update ID gives all of them, except the one combined action of a repo or of Homebrew, Update the dependencies of <repo> or Upgrade Homebrew packages, which the list and action_count hold too; a repo with a fix plan gives in their place its plan steps in order, steps, each with its number, folder, kind, tier and commands, at most 10, and counts in actions_left_out the actions that flare_actions with the update ID gives; an other step also gives its title, and when it has no command, such as check_advisory, its notes and packages; an npm step of a repo whose Dependabot file asks for a cooldown also gives cooldown_commands, the same commands with --before so that they keep the cooldown of cooldown_days: run one form, not both) and its findings in brief form (key, title, component, version, vulnerability ID, tier, severity, confidence, fix version), most urgent first, one page at a time. When the same place also has advisories with no upgrade to run, advisory_count counts those advisory flaws (call flare_advisories with this update_id to read them). flare_findings or flare_finding gives all the fields of a finding, and flare_repo_plan the fix plan of a repo. The ID of the Docker group (docker) gives the group and its entries, 5 at a time (at most 20), each with its section, its commands and its 3 most urgent findings. Each command comes with the folder to run it in: run it there (cd '<folder>' && <command>), because a Compose command names its files with no path and acts on the wrong project in another folder. Flare never runs a command: show it to the user, or run it only when the user asks; the ID of an entry gives that entry as any update, with its findings. The ID of an update that is done gives done_update in place of update (its name, place, kind, time word, done_at, finding_count and, when no scan recorded it yet, not_recorded) with a message, and no actions and no findings. An update that is ignored or whose findings are marked is not done: its ID gives not_found. A repo update, open or done, also gives images_not_checked (at most 10, with images_not_checked_count) when a Dockerfile in the repo has a base image that is not on this Mac: the update does not cover it. In the Docker group summary, dockerfiles counts the Dockerfiles that have a base image entry, so a Dockerfile whose only images are not on this Mac is in not_pulled and not counted there." + whenNote}, s.update, true, join(scanField, pageField, fields{"update": "object", "findings": "array", "entries": "array", "done_update": "object", "message": "string", "advisory_count": "integer", "images_not_checked": "array", "images_not_checked_count": "integer", "images_not_checked_note": "string"})},
		{&mcp.Tool{Name: "flare_advisories", Annotations: read, InputSchema: schema(
			text("area", "Only the advisories of this area: mac, code or docker.", false),
			text("update_id", "Only the advisories of this update or place ID (for example repo|<path>, app|<path>, homebrew, or docker for all Docker advisories).", false),
			limitParam, cursorParam),
			Description: "The advisories with no upgrade to run (flaws where Flare cannot tell whether the installed copy is affected, or where it is affected and the data names no upgrade target yet), one page at a time. Each item groups the advisories of one app, repo, Docker entry or Homebrew formula, with its key, update_id (shared by all Homebrew formulas and used to link from flare_updates), area, name, version, location and flaws. Each flaw gives its flaw details, whether it is confirmed, the plain-English reason Flare has no update for it, and the finding_keys to inspect with flare_finding or flare_findings, or mark with flare_mark_irrelevant. flaw_count is the total number of advisory flaws across all matching items. Advisories do not count as updates and have no fix command to run."}, s.advisories, true, join(scanField, pageField, fields{"advisories": "array", "flaw_count": "integer"})},
		{&mcp.Tool{Name: "flare_findings", Annotations: read, InputSchema: schema(param{name: "keys", required: true, schema: map[string]any{
			"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": maxKeys,
			"description": "1 to 50 finding keys, as flare_update, flare_actions or flare_advisories gives them."}}),
			Description: "Up to 50 findings with all their fields, as flare_finding gives one, in the order of the keys, and the keys that the last scan does not have in not_found. An answer is at most 24,000 bytes: when the findings do not fit, the keys left out are in not_given; ask for them again."}, s.findings, true, join(scanField, fields{"findings": "array", "not_found": "array", "not_given": "array", "page_note": "string"})},
		{&mcp.Tool{Name: "flare_repo_plan", Annotations: read, InputSchema: schema(text("update_id", repoParam, true), detailParam, planLimitParam, cursorParam),
			Description: "The fix plan of one repo, a few project folders at a time (5 when limit is left out): for each project folder (one lock file, go.mod or Dockerfile folder, most urgent first), the folder, its tool and lock file, and its steps in order (remove, update, refresh, major, other). Each step has its commands, notes, the optional checks to run after the change (a pip check runs in the virtual environment of the project; the last step of an npm or pnpm folder has the test and build scripts of its package.json), the cooldown_commands of an npm step of a repo whose Dependabot file asks for a cooldown (the same commands with --before, to keep the cooldown of cooldown_days; run one form, not both), the override snippet of a refresh step, and its packages with the installed and fixed versions, the parent that brings an indirect package in (via) and the parents that ask for it (via_all, with via_more counting the rest), the manifest line of a direct package, the release notes link of a new major, and for an advisory package fix_unknown, last_affected and advisory_url. The short form (the default) gives only the urgent packages of each step (tier notify and top, plus all packages of an other step) and counts the others, and gives the notes that matter for them, each once on a page; send detail full for every package and note. Then the Dependabot page of the repo when it has a GitHub remote. When a Dockerfile in the repo has a base image that is not on this Mac, images_not_checked lists it (at most 10, with images_not_checked_count): the plan does not cover that image. Flare never runs a command: show it to the user or run it only when the user asks."}, s.repoPlan, true, join(scanField, pageField, fields{"update_id": "string", "name": "string", "location": "string", "plan": "array", "dependabot_url": "string", "detail": "string", "detail_note": "string", "images_not_checked": "array", "images_not_checked_count": "integer", "images_not_checked_note": "string"})},
		{&mcp.Tool{Name: "flare_finding", Annotations: read, InputSchema: schema(text("key", keyParam, true)),
			Description: "One finding with all its fields: the component and where it is, the vulnerability, severity, KEV and EPSS, the blast radius, the confidence and its reasons, the proof links and the fix. flare_findings gives up to 50 at once."}, s.finding, true, fields{"finding": "object"}},
		{&mcp.Tool{Name: "flare_marked", Annotations: read, InputSchema: schema(limitParam, cursorParam),
			Description: "The findings marked irrelevant, one page at a time, with who marked each one (owner or agent), why and when. flare_finding gives the details of one."}, s.marked, true, join(scanField, pageField, fields{"marked": "array"})},
		{&mcp.Tool{Name: "flare_not_checked", Annotations: read, InputSchema: schema(
			text("reason", "Give the inputs of this reason, as a group gives it, one page at a time. A reason that Flare does not know is an error that names the reasons of the last scan. Leave it out for the groups.", false),
			limitParam, cursorParam),
			Description: "What Flare found but could not check. With no reason: the groups, by reason and kind, the biggest first, each with its count, the sentence that explains the reason and up to 5 sample locations. With a reason: the inputs of that reason, one page at a time. Apps that are not in the product mapping are given only as a count. Not checked never means safe. The counts of the groups add up to not_checked of flare_status. With a reason, the apps that are not in the mapping are one entry that holds their count in its name, so total there counts that entry once."}, s.notChecked, true, join(scanField, pageField, fields{"groups": "array", "reason": "string", "text": "string", "not_checked": "array"})},
		{&mcp.Tool{Name: "flare_notifications", Annotations: read, InputSchema: schema(limitParam, cursorParam),
			Description: "The notifications Flare sent the user, the newest first, one page at a time, with the finding key, the vulnerability ID, tier, date and channel (alert, summary, reminder, or first: recorded at the first scan and never shown, so not told). When one notification covers a whole macOS or app update, group is the ID of that update. flare_finding gives the details of a finding."}, s.notifications, true, join(pageField, fields{"notifications": "array"})},
		{&mcp.Tool{Name: "flare_scan", InputSchema: noParams,
			Description: "Start a new scan, for example to check that a fix worked, and wait for it (up to 10 minutes). If a scan already runs, the answer says so at once; wait and call flare_status. A scan started here records no notification as sent and no update as done. An update that it finds done shows with not_recorded true and the time of this scan, which the next scan of the Flare app records. The answer has the same fields as flare_status, and since_last_scan, the change against the scan saved before it (left out when there was none): since (the time of that scan, or of its newest area after a check of one area), the updates that left (updates_left: each ID with its finding_count and done; done is true only when this scan found the update done. False means that Flare did not record a fix: it can have left with no fix (a mark, a new ID), or Flare had not stored the update, for example when only scans started here saw it. At most 25, and updates_left_more counts the rest), updates_came, and the findings that are gone and new. Each finding that is gone is in one count: findings_marked (marked or ignored now, not fixed), findings_not_checked (the scan could not check its place; its update is still listed with not_checked, and it is not fixed), or findings_left, which splits into the findings of the updates that left, findings_left_in_open_updates (in an update that is still open) and findings_left_outside_updates (in no update, such as findings of tier hidden, which no update shows). Each new finding is in findings_unmarked (marked before) or findings_came; findings_came_outside_updates counts those of findings_came in no update. So the findings of flare_status went down by findings_left + findings_not_checked + findings_marked - findings_came - findings_unmarked. A fix plan ends with the same call."}, s.scan, false, join(statusFields, fields{"since_last_scan": "object"})},
		{&mcp.Tool{Name: "flare_mark_irrelevant", InputSchema: schema(text("key", keyParam, true), text("reason", "Why the finding does not matter on this Mac.", true)),
			Description: "Mark a finding irrelevant, with a reason. It moves to the marked list at the next scan and comes back if it becomes more urgent. Findings that notify because of KEV or a malicious package cannot be marked by the agent, nor can a finding that notifies before the user got its notification."}, s.mark, false, fields{"marked": "string", "who": "string", "next": "string"}},
		{&mcp.Tool{Name: "flare_unmark", InputSchema: schema(text("key", keyParam, true)),
			Description: "Remove a mark that the agent made. Marks that the user made cannot be removed by the agent."}, s.unmark, false, fields{"unmarked": "string", "next": "string"}},
	}
}

// outputCache holds the saved scan that one call of a tool has read, so that
// the passes of the budget loop in the handler do not read and parse it
// again. It lives for one call only: a later call reads the database again,
// so a new scan takes effect at once. A tool must not change what it gets.
type outputCache struct {
	out finding.Output
	ok  bool
	// noScan is set when the call found no saved scan, so that the data
	// state of the same call cannot read a scan that ended a moment later
	// and give its errors and complete flag with a no_scan answer.
	noScan bool
}

// lastOutput returns the output of the last scan, or a no_scan error. A call
// reads it once, whatever number of times the handler runs the tool.
func (s *server) lastOutput(a toolArgs) (finding.Output, error) {
	if a.cache != nil && a.cache.ok {
		return a.cache.out, nil
	}
	if a.cache != nil && a.cache.noScan {
		return finding.Output{}, fail(codeNoScan, "no scan has finished yet; call flare_scan")
	}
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
		if a.cache != nil {
			a.cache.noScan = true
		}
		return finding.Output{}, fail(codeNoScan, "no scan has finished yet; call flare_scan")
	}
	dropRunIn(&out)
	if a.cache != nil {
		a.cache.out, a.cache.ok = out, true
	}
	return out, nil
}

// dropRunIn leaves out, in every action of the output, the first step when
// it is the "Run this in" step of the action's own folder: the action gives
// `folder`, so the step only repeats it (agent dry run 3, P12). The step is
// found by comparing with finding.RunInStepOf of a component that has that
// folder, not by its words. It changes the copy that the tools read; the saved
// scan keeps the step, because the app reads it.
func dropRunIn(out *finding.Output) {
	type key struct{ folder, step string }
	repeats := map[key]bool{}
	for _, list := range [][]finding.Finding{out.Findings, out.Marked} {
		for _, f := range list {
			if folder, step := finding.RunInStepOf(f.Component); step != "" {
				repeats[key{folder, step}] = true
			}
		}
	}
	if len(repeats) == 0 {
		return
	}
	trim := func(a finding.Action) (finding.Action, bool) {
		if a.Folder == "" || len(a.Steps) == 0 || !repeats[key{a.Folder, a.Steps[0]}] {
			return a, false
		}
		a.Steps = slices.Clone(a.Steps[1:])
		return a, true
	}
	for _, list := range [][]finding.Finding{out.Findings, out.Marked} {
		for i := range list {
			list[i].Action, _ = trim(list[i].Action)
		}
	}
	for i := range out.Actions {
		out.Actions[i].Action, _ = trim(out.Actions[i].Action)
	}
	// The updates are raw JSON: read them only to change an action, and keep
	// the bytes of an update that has none to change.
	var list []map[string]json.RawMessage
	if json.Unmarshal(out.Things, &list) != nil {
		return
	}
	changed := false
	trimRaw := func(raw json.RawMessage) (json.RawMessage, bool) {
		var a finding.Action
		if json.Unmarshal(raw, &a) != nil {
			return raw, false
		}
		a, ok := trim(a)
		if !ok {
			return raw, false
		}
		body, err := json.Marshal(a)
		return body, err == nil
	}
	for _, t := range list {
		if raw, ok := trimRaw(t["action"]); ok {
			t["action"], changed = raw, true
		}
		var actions []json.RawMessage
		if json.Unmarshal(t["actions"], &actions) != nil {
			continue
		}
		touched := false
		for i, raw := range actions {
			if r, ok := trimRaw(raw); ok {
				actions[i], touched = r, true
			}
		}
		if touched {
			t["actions"], _ = json.Marshal(actions)
			changed = true
		}
	}
	if changed {
		if body, err := json.Marshal(list); err == nil {
			out.Things = body
		}
	}
}

// dataState returns the errors of the saved scan and whether it was
// complete: no error line and no stale shard. A missing shard does not count
// (completeOf). With no saved scan there is nothing complete to answer from.
func (s *server) dataState(a toolArgs) ([]string, bool, error) {
	out, err := s.lastOutput(a)
	var te *toolError
	if errors.As(err, &te) && te.code == codeNoScan {
		return []string{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return orEmptyList(out.Errors), completeOf(out), nil
}

// orEmptyList and orEmptyMap give an empty list or object for a nil one. A
// field that a tool declares as an array or an object must never be null:
// the client checks the result against the output schema and refuses it.
func orEmptyList(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func orEmptyMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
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
// to update to, empty when the finding has none. FixUnknown tells the two
// empty cases apart: it is set when the data cannot say whether a fix exists
// (ruling R450), so an agent does not tell the person "no fix yet" when
// Flare only cannot see the fixed versions.
type brief struct {
	Key        string `json:"key"`
	Title      string `json:"title"`
	Component  string `json:"component"`
	Version    string `json:"version"`
	VulnID     string `json:"vuln_id"`
	Tier       string `json:"tier"`
	Severity   string `json:"severity"`
	Confidence string `json:"confidence"`
	FixVersion string `json:"fix_version"`
	FixUnknown bool   `json:"fix_unknown,omitempty"`
	// Notes explain the title of the finding (R726, R727): a package that
	// the component bundles, or a summary that names only another OS. The
	// brief form keeps them, because the title alone misleads an agent.
	Notes []string      `json:"notes,omitempty"`
	Mark  *finding.Mark `json:"mark,omitempty"`
}

func briefOf(f finding.Finding) brief {
	title := f.Summary
	if title == "" {
		title = f.VulnID + " in " + f.Component.Name
	}
	return brief{
		Key: f.Key, Title: title, Component: f.Component.Name, Version: f.Component.Version, VulnID: f.VulnID,
		Tier: f.Tier, Severity: f.Severity.Level, Confidence: f.Confidence, FixVersion: f.Fix.Version,
		FixUnknown: f.Fix.Unknown, Notes: f.Notes, Mark: f.Mark,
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
	advisories, err := advisoriesOf(out.Advisories)
	if err != nil {
		return nil, err
	}
	data := map[string]any{
		"last_scan":                 out.Generated,
		"feed_seq":                  seq,
		"stale_shards":              orEmptyMap(out.Stale),
		"missing_shards":            orEmptyList(out.Missing),
		"errors":                    orEmptyList(out.Errors),
		"complete":                  completeOf(out),
		"agent_access":              st.AgentAccess,
		"agent_access_since":        st.AgentAccessSince,
		"findings":                  len(out.Findings),
		"marked":                    len(out.Marked),
		"not_checked":               len(out.NotChecked),
		"not_checked_unmapped_apps": unmappedApps(out.NotChecked),
		"actions":                   len(out.Actions),
		"advisories":                len(advisories),
	}
	if len(out.AreaScans) > 0 {
		data["area_scans"] = out.AreaScans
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

func (s *server) status(_ context.Context, a toolArgs) (map[string]any, error) {
	st, err := LoadSettings(s.o)
	if err != nil {
		return nil, err
	}
	out, err := s.lastOutput(a)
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
// flare_update with the update ID gives every finding of the update.
type actionEntry struct {
	Action       finding.Action `json:"action"`
	Tier         string         `json:"tier"`
	UpdateID     string         `json:"update_id"`
	FindingCount int            `json:"finding_count"`
	TopFindings  []brief        `json:"top_findings"`
}

// topFindings is how many findings an entry of flare_actions names.
const topFindings = 3

// groupTiers are the tiers that an action can have: a hidden finding makes
// no action.
var groupTiers = []string{finding.Notify, finding.Top, finding.List}

// actions gives the actions of the saved scan, most urgent first, one page
// at a time, and only those of one update or one tier when the agent asks.
// The update of an action comes from the saved updates and not from the
// components, so that the ID is the one that flare_updates gave the agent.
func (s *server) actions(_ context.Context, a toolArgs) (map[string]any, error) {
	if err := oneOf("tier", a.Tier, groupTiers); err != nil {
		return nil, err
	}
	out, err := s.lastOutput(a)
	if err != nil {
		return nil, err
	}
	p, err := pageOf(a, scanStamp(out))
	if err != nil {
		return nil, err
	}
	list, err := thingsOf(orEmpty(out.Things, `[]`))
	if err != nil {
		return nil, err
	}
	// The group ID names every entry (R570); an entry ID names one.
	flat, err := flattenRaw(list)
	if err != nil {
		return nil, err
	}
	in := func(id string) bool { return id == a.UpdateID }
	if g := thingByID(list, a.UpdateID); g != nil && field(g, "kind") == things.KindDocker {
		members := map[string]bool{}
		entries, _, err := groupEntries(g)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			members[field(e.thing, "id")] = true
		}
		in = func(id string) bool { return members[id] }
	} else if a.UpdateID != "" && thingByID(flat, a.UpdateID) == nil {
		return nil, noThing(a.UpdateID)
	}
	thingOf := thingOfKeys(flat)
	type picked struct {
		g      finding.ActionGroup
		update string
	}
	var groups []picked
	for _, g := range out.Actions {
		if a.Tier != "" && g.Tier != a.Tier {
			continue
		}
		// An action belongs to the update of its findings. The findings of
		// one action are of one component, so they share an update; the first
		// key that has an update names it.
		update, wanted := "", a.UpdateID == ""
		for _, k := range g.FindingKeys {
			id := thingOf[k]
			if update == "" {
				update = id
			}
			wanted = wanted || in(id)
		}
		if wanted {
			groups = append(groups, picked{g, update})
		}
	}
	page, fields := paged(groups, p)
	byKey := findingsByKey(out.Findings)
	entries := make([]actionEntry, 0, len(page))
	for _, p := range page {
		var fs []finding.Finding
		for _, k := range p.g.FindingKeys {
			if f, ok := byKey[k]; ok {
				fs = append(fs, f)
			}
		}
		e := actionEntry{Action: p.g.Action, Tier: p.g.Tier, UpdateID: p.update, FindingCount: len(p.g.FindingKeys), TopFindings: briefs(mostUrgent(fs), topFindings)}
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

// mostUrgent sorts fs most urgent first, in the order in which the update
// builder picked the main action of an update.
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

// thingWhens, thingPlaces and thingKinds are the values that the filters of
// flare_updates take. They are the strings that the app switches on, so they
// do not change (the plan of 2026-11-08, global constraints).
var (
	thingWhens  = []string{things.Today, things.ThisWeek, things.Later}
	thingPlaces = []string{things.PlaceMac, things.PlaceCode}
	thingKinds  = []string{things.KindApp, things.KindMacOS, things.KindSafari, things.KindHomebrew,
		things.KindRuntime, things.KindExtension, things.KindImage, things.KindDocker, things.KindRepo}
)

// smallFields are the fields that an update keeps in flare_updates (ruling
// R443). The list is closed: the dry run of 2026-11-08 read 763 KB of updates
// on the owner's Mac, and one monorepo update alone was 136 KB with its 193
// actions and 312 finding keys, more than a client takes. So a field that
// the scan adds later reaches the agent only when it is added here, and the
// lists of an update come from flare_update, one page at a time. detail stays
// beside reason, because it is one sentence and says why an update is
// reachable.
var smallFields = []string{
	"id", "name", "description", "kind", "place", "location", "when", "reason", "detail", "effort", "action", "counts",
	"critical", "not_sure", "flaws", "note", "not_checked", "tomorrow_until", "dependabot_url",
}

// bigFields are the fields of an update that flare_update leaves out or gives
// in another form: the flaw list and the plan are too big (ruling R147), the
// finding keys are in the findings of the page, and the actions are cut to
// thingActions (ruling R447), or, for a repo with a plan, given as its plan
// steps (R717).
var bigFields = []string{"flaw_list", "plan", "finding_keys", "actions", "docker"}

// thingActions is how many actions flare_update gives of an update that is
// not a repo with a plan (R447; such a repo gives its plan steps, R717). An
// update can have an action for each package, as the Homebrew update does,
// and a repo of an older scan with no plan; flare_actions with the update ID
// gives all of them, one page at a time.
const thingActions = 25

// updates gives the updates of the saved scan in their order, each in its
// small form, one page at a time, with the done updates and the progress
// counts on every page. The small form is about 450 to 700 bytes, so a scan
// of 180 updates went over 100 KB in one answer. The agent only
// reads them: it has no tool for the "Tomorrow" mark, because an agent that
// hides an alert for a day hides it from the person (things design,
// section 5).
func (s *server) updates(_ context.Context, a toolArgs) (map[string]any, error) {
	for _, f := range []struct {
		name, value string
		known       []string
	}{{"when", a.When, thingWhens}, {"place", a.Place, thingPlaces}, {"kind", a.Kind, thingKinds}} {
		if err := oneOf(f.name, f.value, f.known); err != nil {
			return nil, err
		}
	}
	out, err := s.lastOutput(a)
	if err != nil {
		return nil, err
	}
	list, err := thingsOf(orEmpty(out.Things, `[]`))
	if err != nil {
		return nil, err
	}
	advisories, err := advisoriesOf(out.Advisories)
	if err != nil {
		return nil, err
	}
	p, err := pageOf(a, scanStamp(out))
	if err != nil {
		return nil, err
	}
	var picked []map[string]json.RawMessage
	for _, t := range list {
		if a.When != "" && field(t, "when") != a.When || a.Place != "" && field(t, "place") != a.Place || a.Kind != "" && field(t, "kind") != a.Kind {
			continue
		}
		picked = append(picked, t)
	}
	page, fields := paged(picked, p)
	small := make([]map[string]any, 0, len(page))
	for _, t := range page {
		m := map[string]any{}
		for _, name := range smallFields {
			if v, ok := t[name]; ok {
				m[name] = v
			}
		}
		if err := addCounts(m, t, advisories, false); err != nil {
			return nil, err
		}
		small = append(small, m)
	}
	fields["last_scan"], fields["updates"] = out.Generated, small
	fields["progress"] = orEmpty(out.Progress, `{}`)
	// The done updates come on the first page only, and follow the filters
	// of the open ones (agent dry run 3, P10; this changes R468): a later
	// page would repeat them, and a filter on one kind would still give the
	// old rows of every other kind.
	if p.offset == 0 {
		done, err := doneOf(out.Done, a)
		if err != nil {
			return nil, err
		}
		fields["done"] = done
		// The note comes only with an update whose time is not recorded,
		// so that the agent does not read a time that moves at each of its
		// scans as the time of the fix (R723).
		if slices.ContainsFunc(done, func(d json.RawMessage) bool {
			var v struct {
				NotRecorded bool `json:"not_recorded"`
			}
			return json.Unmarshal(d, &v) == nil && v.NotRecorded
		}) {
			fields["done_note"] = notRecordedNote
		}
	}
	return fields, nil
}

// notRecordedNote says what not_recorded of a done update means (R723).
const notRecordedNote = "An update with not_recorded true was found done by a scan that records no update as done, such as flare_scan: its done_at is the time of that scan, and the next such scan gives its own time. The next scan of the Flare app records the update as done, and its done_at then stays."

// doneOf gives the done updates of the saved scan that pass the when, place
// and kind filters of a.
func doneOf(raw json.RawMessage, a toolArgs) ([]json.RawMessage, error) {
	var list []map[string]json.RawMessage
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("read the done updates of the saved scan: %w", err)
		}
	}
	out := []json.RawMessage{}
	for _, d := range list {
		kind := field(d, "kind")
		// The agent never sees an entry as a thing of its own, so a done
		// entry belongs to the kind of its group.
		if kind == things.KindDockerEntry {
			kind = things.KindDocker
		}
		if a.When != "" && field(d, "when") != a.When || a.Place != "" && field(d, "place") != a.Place || a.Kind != "" && kind != a.Kind {
			continue
		}
		body, err := json.Marshal(d)
		if err != nil {
			return nil, err
		}
		out = append(out, body)
	}
	return out, nil
}

// firstCommand is the first command of the fix plan of a repo, with the
// folder to run it in. In flare_updates, a command longer than
// longCommand is left out and Long is set: the update step joins the
// packages of a folder in one command, which is 11 KB for 300 packages, and
// a cut command would be wrong to run. flare_update always gives it whole.
// Step and Tier name the step that the command comes from (ruling R715): in
// dry run 4 the first command fixed only flaws of tier list, and the agent
// did not see that the critical flaw was in the next step.
type firstCommand struct {
	Folder  string `json:"folder"`
	Command string `json:"command,omitempty"`
	Long    bool   `json:"long,omitempty"`
	Step    int    `json:"step"`
	Tier    string `json:"tier,omitempty"`
}

// stepRef names the last step of a repo plan that holds a package of the
// highest tier of the plan, when the first command does not come from it
// (ruling R715). It gives no command: the steps run in plan order, because
// a refresh step can need the update step before it (R465, R645), so the
// agent gets the commands from flare_update or flare_repo_plan.
type stepRef struct {
	Folder     string `json:"folder"`
	Step       int    `json:"step"`
	Kind       string `json:"kind"`
	Tier       string `json:"tier"`
	HasCommand bool   `json:"has_command"`
}

// planStep is one step of a repo plan in flare_update, in place of the
// actions of each package (ruling R717). Commands is empty when the step
// has none, and also when Long is set: the commands of the step are longer
// than longCommand together, and flare_repo_plan gives them.
type planStep struct {
	Step     int      `json:"step"`
	Folder   string   `json:"folder"`
	Kind     string   `json:"kind"`
	Tier     string   `json:"tier,omitempty"`
	Title    string   `json:"title,omitempty"`
	Commands []string `json:"commands"`
	Notes    []string `json:"notes,omitempty"`
	// CooldownCommands are the commands again in the form that keeps the
	// cooldown of the repo, and CooldownDays that cooldown (R728).
	CooldownCommands []string `json:"cooldown_commands,omitempty"`
	CooldownDays     int      `json:"cooldown_days,omitempty"`
	// Packages is set for an other step with no command (such as
	// check_advisory), so flare_update gives the package name, installed
	// version, last_affected, advisory_url and via without a second call.
	Packages []things.PlanPackage `json:"packages,omitempty"`
	Long     bool                 `json:"long,omitempty"`
}

// longCommand is the longest first command that flare_updates gives, in
// bytes. A longer command is left out and marked `long`, because a cut
// command is unsafe to run; flare_update gives the long one whole.
const longCommand = 400

// advisoryStepBudget caps the notes and packages JSON of one command-less
// other step in flare_update, so 10 advisory steps stay inside answerBudget.
const advisoryStepBudget = 1600

// planStepsGiven is how many plan steps flare_update gives (ruling R717).
// The steps are part of the update, which the budget loop of the handler
// cannot cut (R479), so their number is capped here: a step with its folder
// and a command of up to longCommand bytes is about 600 bytes.
const planStepsGiven = 10

// stepTierRank orders the tiers of plan steps. A tier that this code does
// not know, or none (a plan of an older scan), ranks 0 and never names an
// urgent step.
var stepTierRank = map[string]int{finding.Hidden: 1, finding.List: 2, finding.Top: 3, finding.Notify: 4}

// planOf reads the fix plan of a saved update, nil when it has none.
func planOf(t map[string]json.RawMessage) []things.PlanFolder {
	var plan []things.PlanFolder
	_ = json.Unmarshal(t["plan"], &plan)
	return plan
}

// addCounts adds to the agent's form of an update the number of its findings,
// the count of its advisory flaws when it has any, and, for a repo, the number
// of steps of its plan and its first command (ruling R449), with the step it
// comes from, and the last step of the highest tier of the plan when it is
// another one (R715). The steps are numbered from 1 over every folder of the
// plan, in plan order, the same count as plan_steps. The agent then sees the
// next command without the plan, which flare_repo_plan gives. The scan
// output does not change: the app reads the plan itself. It fails only for a
// Docker group that does not decode, whose entry count would read as no
// entry.
func addCounts(m map[string]any, t map[string]json.RawMessage, advisories []things.Advisory, whole bool) error {
	m["finding_count"] = len(keysOf(t))
	if n := advisoryFlawCountFor(advisories, field(t, "id")); n > 0 {
		m["advisory_count"] = n
	}
	if field(t, "kind") == things.KindDocker {
		_, g, err := groupEntries(t)
		if err != nil {
			return err
		}
		m["entry_count"], m["summary"] = len(g), orEmpty(dockerPart(t, "summary"), `{}`)
		return nil
	}
	if field(t, "kind") != things.KindRepo {
		return nil
	}
	plan := planOf(t)
	// The highest tier of the plan is the tier of its most urgent step: the
	// scan gives each step the most urgent tier of its packages.
	top := ""
	for _, f := range plan {
		for _, st := range f.Steps {
			if stepTierRank[st.Tier] > stepTierRank[top] {
				top = st.Tier
			}
		}
	}
	steps := 0
	var first *firstCommand
	var urgent *stepRef
	for _, f := range plan {
		for _, st := range f.Steps {
			steps++
			if first == nil && len(st.Commands) > 0 {
				first = &firstCommand{Folder: f.Folder, Command: st.Commands[0], Step: steps, Tier: st.Tier}
			}
			// The last step of the highest tier, so that the steps up to
			// and including it fix every flaw of that tier.
			if top != "" && st.Tier == top {
				urgent = &stepRef{Folder: f.Folder, Step: steps, Kind: st.Kind, Tier: st.Tier, HasCommand: len(st.Commands) > 0}
			}
		}
	}
	m["plan_steps"] = steps
	if first != nil && !whole && len(first.Command) > longCommand {
		first.Command, first.Long = "", true
	}
	if first != nil {
		m["first_command"] = first
	}
	if urgent != nil && (first == nil || first.Step != urgent.Step) {
		m["urgent_step"] = urgent
	}
	return nil
}

// planSteps gives the first planStepsGiven steps of a plan in plan order,
// numbered as addCounts numbers them, and how many it left out.
func planSteps(plan []things.PlanFolder) ([]planStep, int) {
	out := []planStep{}
	n := 0
	for _, f := range plan {
		for _, st := range f.Steps {
			n++
			if len(out) == planStepsGiven {
				continue
			}
			p := planStep{Step: n, Folder: f.Folder, Kind: st.Kind, Tier: st.Tier, Commands: []string{}}
			// Both forms count, so that a step gives both whole or neither.
			size := 0
			for _, c := range slices.Concat(st.Commands, st.CooldownCommands) {
				size += len(c)
			}
			if size > longCommand {
				p.Long = true
			} else {
				p.Commands = append(p.Commands, st.Commands...)
				if len(st.CooldownCommands) > 0 {
					p.CooldownCommands, p.CooldownDays = st.CooldownCommands, st.CooldownDays
				}
			}
			if st.Kind == things.StepOther {
				p.Title = st.Title
				if len(st.Commands) == 0 {
					nb, _ := json.Marshal(st.Notes)
					pb, _ := json.Marshal(st.Packages)
					if len(nb)+len(pb) > advisoryStepBudget {
						p.Long = true
					} else {
						if len(st.Notes) > 0 {
							p.Notes = append([]string{}, st.Notes...)
						}
						if len(st.Packages) > 0 {
							p.Packages = append([]things.PlanPackage{}, st.Packages...)
						}
					}
				}
			}
			out = append(out, p)
		}
	}
	return out, n - len(out)
}

// stepsNote tells the agent where the actions of a repo went (R717).
const stepsNote = "The actions of this repo repeat its plan steps, one for each package copy, so steps gives the plan steps in their place; flare_actions with this update_id gives the actions. Run the steps in order, because a step can need the one before it. flare_repo_plan gives the packages and notes of each step, the commands of a step marked long, and the steps after the first 10."

// update gives one update of the saved scan with its actions, or the steps
// of its plan for a repo with a plan (R717), and its findings, most urgent
// first, one page at a time.
func (s *server) update(_ context.Context, a toolArgs) (map[string]any, error) {
	id := strings.TrimSpace(a.UpdateID)
	if id == "" {
		return nil, fail(codeBadRequest, "update_id is required")
	}
	out, err := s.lastOutput(a)
	if err != nil {
		return nil, err
	}
	p, err := pageOf(a, scanStamp(out))
	if err != nil {
		return nil, err
	}
	list, err := thingsOf(orEmpty(out.Things, `[]`))
	if err != nil {
		return nil, err
	}
	flat, err := flattenRaw(list)
	if err != nil {
		return nil, err
	}
	advisories, err := advisoriesOf(out.Advisories)
	if err != nil {
		return nil, err
	}
	t := thingByID(list, id)
	if t == nil {
		t = thingByID(flat, id)
	}
	if t == nil {
		// An update whose findings are marked, or that is ignored, has no
		// open update, and its done row would read as fixed: the person put
		// it aside, and its flaws are still there (R724).
		quiet, err := quietUpdate(out, id)
		if err != nil {
			return nil, err
		}
		if quiet {
			return nil, fail(codeNotFound, "the last scan has update %q only as ignored or with marked findings, so it is not done; flare_marked gives the marked findings", id)
		}
		d, ok, err := s.doneUpdate(out, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			if advisoryFlawCountFor(advisories, id) > 0 {
				return nil, fail(codeNotFound, "the last scan has %q only as an advisory with no upgrade to run; call flare_advisories with this update_id", id)
			}
			return nil, noThing(id)
		}
		done := map[string]any{"last_scan": out.Generated, "done_update": d, "message": doneMessage(d)}
		if n := advisoryFlawCountFor(advisories, d.ID); n > 0 {
			done["advisory_count"] = n
		}
		// The harm of an unchecked Dockerfile is after the fix, when the
		// repo reads as done.
		if d.Kind == things.KindRepo {
			addImagesNotChecked(done, out, d.ID)
		}
		return done, nil
	}
	if field(t, "kind") == things.KindDocker {
		return s.dockerGroup(a, out, t, advisories)
	}
	m := map[string]any{}
	for name, v := range t {
		if !slices.Contains(bigFields, name) {
			m[name] = v
		}
	}
	actions := []json.RawMessage{}
	_ = json.Unmarshal(t["actions"], &actions)
	// A repo with a plan gives its plan steps in place of its actions
	// (ruling R717, which changes R447 for such a repo): in dry run 4 the
	// 12 actions of one repo repeated its 2 steps, and one of them named a
	// weaker command than the plan. The saved scan keeps the actions, which
	// the app reads. The count of the actions left out is the number that
	// flare_actions with this update ID gives (R725, which changes R717):
	// the actions of the update also hold its one combined action, which is
	// no action group of the scan, so their number was one more.
	if plan := planOf(t); field(t, "kind") == things.KindRepo && len(plan) > 0 {
		steps, left := planSteps(plan)
		n := actionGroupsOf(out, flat, id)
		m["steps"], m["action_count"], m["actions_left_out"], m["actions_note"] = steps, n, n, stepsNote
		if left > 0 {
			m["steps_left_out"] = left
		}
	} else {
		m["action_count"] = len(actions)
		m["actions"] = actions[:min(len(actions), thingActions)]
	}
	if err := addCounts(m, t, advisories, true); err != nil {
		return nil, err
	}

	byKey := findingsByKey(out.Findings, out.Marked)
	var fs []finding.Finding
	for _, k := range keysOf(t) {
		if f, ok := byKey[k]; ok {
			fs = append(fs, f)
		}
	}
	page, fields := paged(mostUrgent(fs), p)
	fields["last_scan"], fields["update"], fields["findings"] = out.Generated, m, briefs(page, 0)
	if field(t, "kind") == things.KindRepo {
		addImagesNotChecked(fields, out, id)
	}
	return fields, nil
}

// advisoryAreas are the scan area codes that flare_advisories accepts.
var advisoryAreas = []string{"mac", "code", "docker"}

// advisoryEntry is one item of flare_advisories: the engine's things.Advisory
// with thing_id renamed to update_id so the MCP surface never says "thing".
type advisoryEntry struct {
	Key      string             `json:"key"`
	UpdateID string             `json:"update_id"`
	Area     string             `json:"area"`
	Context  string             `json:"context,omitempty"`
	Name     string             `json:"name"`
	Version  string             `json:"version,omitempty"`
	Location string             `json:"location,omitempty"`
	Flaws    []advisoryFlawItem `json:"flaws"`
}

// advisoryFlawItem is one flaw of an advisory item with the keys of its
// underlying findings, so the agent can inspect them with flare_finding or
// mark one irrelevant without a separate lookup.
type advisoryFlawItem struct {
	Flaw        things.Flaw `json:"flaw"`
	Confirmed   bool        `json:"confirmed,omitempty"`
	Reason      string      `json:"reason"`
	FindingKeys []string    `json:"finding_keys,omitempty"`
}

// advisoriesOf decodes the advisories of the saved scan, giving an empty list
// for an older scan that has none. A corrupt field is an error so it never
// reads as zero advisories (doubt-means-not-sure).
func advisoriesOf(raw json.RawMessage) ([]things.Advisory, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []things.Advisory{}, nil
	}
	var list []things.Advisory
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("read the advisories of the saved scan: %w", err)
	}
	if list == nil {
		return []things.Advisory{}, nil
	}
	return list, nil
}

// advisoryMatchesUpdate reports whether adv belongs to the update ID id. The
// Docker group ID matches every Docker advisory so the count on docker and
// flare_advisories with update_id "docker" agree, including Docker images
// that have only advisories and no open update.
func advisoryMatchesUpdate(adv things.Advisory, id string) bool {
	if id == things.KindDocker {
		return adv.Area == "docker" || adv.ThingID == things.KindDocker
	}
	return adv.ThingID == id
}

// advisoryFlawCountFor returns the number of advisory flaws linked to id.
func advisoryFlawCountFor(rows []things.Advisory, id string) int {
	n := 0
	for _, adv := range rows {
		if advisoryMatchesUpdate(adv, id) {
			n += len(adv.Flaws)
		}
	}
	return n
}

// advisoryFindingKeys maps each (advisory item key, vulnerability ID) pair to
// the finding keys of its active advisory findings, preserving scan order.
func advisoryFindingKeys(fs []finding.Finding) map[[2]string][]string {
	out := map[[2]string][]string{}
	for _, f := range fs {
		if !things.IsAdvisory(f) {
			continue
		}
		k := [2]string{things.AdvisoryKey(f), f.VulnID}
		if !slices.Contains(out[k], f.Key) {
			out[k] = append(out[k], f.Key)
		}
	}
	return out
}

// advisories returns the advisory items of the saved scan, one page at a time,
// filtered by area or update_id when requested.
func (s *server) advisories(_ context.Context, a toolArgs) (map[string]any, error) {
	if err := oneOf("area", a.Area, advisoryAreas); err != nil {
		return nil, err
	}
	out, err := s.lastOutput(a)
	if err != nil {
		return nil, err
	}
	rows, err := advisoriesOf(out.Advisories)
	if err != nil {
		return nil, err
	}
	p, err := pageOf(a, scanStamp(out))
	if err != nil {
		return nil, err
	}
	if a.UpdateID != "" {
		list, err := thingsOf(orEmpty(out.Things, `[]`))
		if err != nil {
			return nil, err
		}
		flat, err := flattenRaw(list)
		if err != nil {
			return nil, err
		}
		known := thingByID(list, a.UpdateID) != nil || thingByID(flat, a.UpdateID) != nil ||
			slices.ContainsFunc(rows, func(adv things.Advisory) bool { return advisoryMatchesUpdate(adv, a.UpdateID) })
		if !known {
			return nil, fail(codeNotFound, "the last scan has no update or advisory with ID %q; call flare_updates or flare_advisories for the IDs", a.UpdateID)
		}
	}
	var picked []things.Advisory
	flawCount := 0
	for _, adv := range rows {
		if a.Area != "" && adv.Area != a.Area {
			continue
		}
		if a.UpdateID != "" && !advisoryMatchesUpdate(adv, a.UpdateID) {
			continue
		}
		picked = append(picked, adv)
		flawCount += len(adv.Flaws)
	}
	page, fields := paged(picked, p)
	keysByFlaw := advisoryFindingKeys(out.Findings)
	entries := make([]advisoryEntry, 0, len(page))
	for _, adv := range page {
		flaws := make([]advisoryFlawItem, 0, len(adv.Flaws))
		for _, fl := range adv.Flaws {
			flaws = append(flaws, advisoryFlawItem{
				Flaw:        fl.Flaw,
				Confirmed:   fl.Confirmed,
				Reason:      fl.Reason,
				FindingKeys: keysByFlaw[[2]string{adv.Key, fl.Flaw.ID}],
			})
		}
		entries = append(entries, advisoryEntry{
			Key:      adv.Key,
			UpdateID: adv.ThingID,
			Area:     adv.Area,
			Context:  adv.Context,
			Name:     adv.Name,
			Version:  adv.Version,
			Location: adv.Location,
			Flaws:    flaws,
		})
	}
	fields["last_scan"], fields["advisories"], fields["flaw_count"] = out.Generated, entries, flawCount
	return fields, nil
}

// maxKeys is how many findings flare_findings gives in one call. A finding
// with all its fields is about 1.5 KB, so the budget often cuts 50 (the page_note says so).
const maxKeys = 50

// findings gives the findings of the keys, in the order of the keys, and
// the keys that the saved scan does not have.
func (s *server) findings(_ context.Context, a toolArgs) (map[string]any, error) {
	var keys []string
	for _, k := range a.Keys {
		if k = strings.TrimSpace(k); k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 || len(keys) > maxKeys {
		return nil, fail(codeBadRequest, "keys must hold 1 to %d finding keys", maxKeys)
	}
	out, err := s.lastOutput(a)
	if err != nil {
		return nil, err
	}
	byKey := findingsByKey(out.Findings, out.Marked)
	// When the handler found the answer over the budget it asks again with
	// fit set (ruling R479): the keys after the first fit findings are left
	// out and named in not_given, so the agent can ask for them again. A key
	// that is not found is no finding and is always in not_found, whatever
	// the cut, so it does not count: with a found
	// key in the list, the answer always has at least one finding (R481).
	notGiven := []string{}
	found, missing := []finding.Finding{}, []string{}
	for _, k := range keys {
		f, ok := byKey[k]
		switch {
		case !ok:
			missing = append(missing, k)
		case a.fit > 0 && len(found) >= a.fit:
			notGiven = append(notGiven, k)
		default:
			found = append(found, f)
		}
	}
	data := map[string]any{"last_scan": out.Generated, "findings": found, "not_found": missing, "not_given": notGiven}
	if len(notGiven) > 0 {
		data["page_note"] = fmt.Sprintf("The answer is limited to %d bytes, so these are the first %d findings only. Ask for the keys in not_given again.", answerBudget, len(found))
	}
	return data, nil
}

// thingsOf reads the updates of the saved scan field by field.
func thingsOf(raw json.RawMessage) ([]map[string]json.RawMessage, error) {
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("read the updates of the saved scan: %w", err)
	}
	return list, nil
}

// field returns a string field of a saved update, or "" when it has none.
func field(t map[string]json.RawMessage, name string) string {
	var v string
	_ = json.Unmarshal(t[name], &v)
	return v
}

// keysOf returns the finding keys of a saved update.
func keysOf(t map[string]json.RawMessage) []string {
	var keys []string
	_ = json.Unmarshal(t["finding_keys"], &keys)
	return keys
}

// thingByID returns the saved update with the ID, or nil.
func thingByID(list []map[string]json.RawMessage, id string) map[string]json.RawMessage {
	for _, t := range list {
		if field(t, "id") == id {
			return t
		}
	}
	return nil
}

// thingOfKeys maps each finding key of the saved updates to its update ID.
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

// groupEntry is one entry of the Docker group as saved, with the section of
// the group view that it is in.
type groupEntry struct {
	section string
	thing   map[string]json.RawMessage
}

// groupEntries returns the entries of a saved group thing in the order of
// the group view (R569), and the same entries as the things of a flat list.
// The sections are the machine names of the view: dockerfiles (the FROM
// lines and the images built from a repo), containers, built, no_fix, other
// and unused. The group is read from raw fields, so a field that a later
// build adds to an entry reaches the agent only through the lists below. A
// group that does not decode is an error, as a list of updates that does
// not decode is (thingsOf): no entry with no error would read as nothing to
// do (doubt-means-not-sure).
func groupEntries(g map[string]json.RawMessage) ([]groupEntry, []map[string]json.RawMessage, error) {
	var d struct {
		Repos []struct {
			Lines []struct {
				Entries []map[string]json.RawMessage `json:"entries"`
			} `json:"lines"`
			Built []map[string]json.RawMessage `json:"built"`
		} `json:"repos"`
		Containers []map[string]json.RawMessage `json:"containers"`
		Built      []map[string]json.RawMessage `json:"built"`
		NoFix      []map[string]json.RawMessage `json:"no_fix"`
		Others     []map[string]json.RawMessage `json:"other"`
		Unused     []map[string]json.RawMessage `json:"unused"`
	}
	if err := json.Unmarshal(g["docker"], &d); err != nil {
		return nil, nil, fmt.Errorf("read the Docker group of the saved scan: %w", err)
	}
	var out []groupEntry
	add := func(section string, list []map[string]json.RawMessage) {
		for _, t := range list {
			out = append(out, groupEntry{section, t})
		}
	}
	for _, r := range d.Repos {
		for _, l := range r.Lines {
			add("dockerfiles", l.Entries)
		}
		add("dockerfiles", r.Built)
	}
	add("containers", d.Containers)
	add("built", d.Built)
	add("no_fix", d.NoFix)
	add("other", d.Others)
	add("unused", d.Unused)
	flat := make([]map[string]json.RawMessage, 0, len(out))
	for _, e := range out {
		flat = append(flat, e.thing)
	}
	return out, flat, nil
}

// dockerPart returns one field of the sections of a saved group thing.
func dockerPart(g map[string]json.RawMessage, name string) json.RawMessage {
	var d map[string]json.RawMessage
	_ = json.Unmarshal(g["docker"], &d)
	return d[name]
}

// flattenRaw returns the saved updates with the group thing replaced by its
// entries, as things.Flatten does for the engine (R570), so that every
// reader of an update by its ID finds an entry too.
func flattenRaw(list []map[string]json.RawMessage) ([]map[string]json.RawMessage, error) {
	out := make([]map[string]json.RawMessage, 0, len(list))
	for _, t := range list {
		if field(t, "kind") != things.KindDocker || len(t["docker"]) == 0 {
			out = append(out, t)
			continue
		}
		_, flat, err := groupEntries(t)
		if err != nil {
			return nil, err
		}
		out = append(out, flat...)
	}
	return out, nil
}

// entryLimit is the number of entries that a page of the group gives when
// the agent gives no limit, and entryMaxLimit the most it can ask for (R570).
// An entry holds its commands, its actions and three findings, so it is far
// bigger than one update of flare_updates, as a plan folder is (R468).
const (
	entryLimit    = 5
	entryMaxLimit = 20
)

// notPulledLimit is how many FROM lines with an image that is not on the Mac
// the group answer names; the count says how many there are (R565).
const notPulledLimit = 20

// dockerGroup gives the Docker group of the saved scan: the group without its
// big fields, and its entries one page at a time, each with its section, its
// commands, its actions and its 3 most urgent findings (R570). The entries are
// the units the person fixes, so an agent that wants every finding of one
// asks flare_update with the entry ID. Commands are the ones that the engine
// built from checked values (R562); the agent only reads them.
func (s *server) dockerGroup(a toolArgs, out finding.Output, g map[string]json.RawMessage, advisories []things.Advisory) (map[string]any, error) {
	p, err := pageSized(a, scanStamp(out), entryLimit, entryMaxLimit)
	if err != nil {
		return nil, err
	}
	entries, _, err := groupEntries(g)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	for name, v := range g {
		if !slices.Contains(bigFields, name) {
			m[name] = v
		}
	}
	var actions []json.RawMessage
	_ = json.Unmarshal(g["actions"], &actions)
	m["action_count"] = len(actions)
	if err := addCounts(m, g, advisories, true); err != nil {
		return nil, err
	}
	m["docker_off"] = string(dockerPart(g, "docker_off")) == "true"
	var notPulled []json.RawMessage
	_ = json.Unmarshal(dockerPart(g, "not_checked"), &notPulled)
	m["not_pulled_count"] = len(notPulled)
	m["not_pulled"] = notPulled[:min(len(notPulled), notPulledLimit)]
	if notPulled == nil {
		m["not_pulled"] = []json.RawMessage{}
	}

	byKey := findingsByKey(out.Findings, out.Marked)
	page, fields := paged(entries, p)
	list := make([]map[string]any, 0, len(page))
	for _, e := range page {
		list = append(list, entryOf(e, byKey, advisories))
	}
	fields["last_scan"], fields["update"], fields["entries"] = out.Generated, m, list
	return fields, nil
}

// entryOf is the form of one entry in the page of the group: the small fields
// of an update, its section, the title of its action, its commands apart from
// the rest of what the entry says, its actions (as many as flare_update gives
// of any update) and its three most urgent findings.
func entryOf(e groupEntry, byKey map[string]finding.Finding, advisories []things.Advisory) map[string]any {
	t := e.thing
	m := map[string]any{"section": e.section}
	for _, name := range smallFields {
		if v, ok := t[name]; ok {
			m[name] = v
		}
	}
	var act finding.Action
	_ = json.Unmarshal(t["action"], &act)
	m["title"] = act.Title
	var detail map[string]json.RawMessage
	_ = json.Unmarshal(t["docker_entry"], &detail)
	m["commands"] = orEmpty(detail["commands"], `[]`)
	delete(detail, "commands")
	m["docker_entry"] = detail
	actions := []json.RawMessage{}
	_ = json.Unmarshal(t["actions"], &actions)
	m["action_count"] = len(actions)
	m["actions"] = actions[:min(len(actions), thingActions)]
	m["finding_count"] = len(keysOf(t))
	if n := advisoryFlawCountFor(advisories, field(t, "id")); n > 0 {
		m["advisory_count"] = n
	}
	var fs []finding.Finding
	for _, k := range keysOf(t) {
		if f, ok := byKey[k]; ok {
			fs = append(fs, f)
		}
	}
	m["top_findings"] = briefs(mostUrgent(fs), topFindings)
	return m
}

// actionGroupsOf counts the action groups of the scan that belong to the
// update id, by the same rule as flare_actions: a group belongs to the
// update of any of its finding keys.
func actionGroupsOf(out finding.Output, flat []map[string]json.RawMessage, id string) int {
	thingOf := thingOfKeys(flat)
	n := 0
	for _, g := range out.Actions {
		if slices.ContainsFunc(g.FindingKeys, func(k string) bool { return thingOf[k] == id }) {
			n++
		}
	}
	return n
}

// quietUpdate says whether the saved scan holds the update id only as
// ignored or through marked findings (R724).
func quietUpdate(out finding.Output, id string) (bool, error) {
	for _, f := range out.Marked {
		if tid, _, _ := things.IDOf(f); tid == id {
			return true, nil
		}
	}
	var ignored []things.Ignored
	if len(out.Ignored) > 0 && string(out.Ignored) != "null" {
		if err := json.Unmarshal(out.Ignored, &ignored); err != nil {
			return false, fmt.Errorf("read the ignored updates of the saved scan: %w", err)
		}
	}
	return slices.ContainsFunc(ignored, func(i things.Ignored) bool { return i.ID == id }), nil
}

// doneUpdate gives the done update with the ID (ruling R724): first from the
// done list of the saved scan, which alone holds what a dry scan (R39, R70)
// found done, then from the done rows of the database, which stay 7
// days, while the saved scan lists only the updates done since the last
// daily summary. When the ID was done more than once, the newest wins. A
// done row that cannot be read is left out, as the engine leaves it out of
// its done list (ruling R103).
func (s *server) doneUpdate(out finding.Output, id string) (things.Done, bool, error) {
	var list []things.Done
	if len(out.Done) > 0 && string(out.Done) != "null" {
		if err := json.Unmarshal(out.Done, &list); err != nil {
			return things.Done{}, false, fmt.Errorf("read the done updates of the saved scan: %w", err)
		}
	}
	var found things.Done
	var ok bool
	for _, d := range list {
		if d.ID == id && (!ok || !d.DoneAt.Before(found.DoneAt)) {
			found, ok = d, true
		}
	}
	if ok {
		return found, true, nil
	}
	var rows []edb.DoneRow
	err := readDB(s.o, func(db *edb.DB) error {
		var err error
		rows, err = db.DoneSince(time.Time{})
		return err
	})
	if err != nil && !errors.Is(err, edb.ErrNoDatabase) {
		return things.Done{}, false, err
	}
	// The rows come oldest first, so the last one with the ID is the newest.
	for _, r := range rows {
		var t things.Thing
		if r.ID != id || json.Unmarshal(r.Body, &t) != nil {
			continue
		}
		found = things.Done{ID: r.ID, Name: t.Name, Place: t.Place, Kind: t.Kind, When: r.When, DoneAt: r.DoneAt, FindingCount: len(t.FindingKeys)}
		ok = true
	}
	return found, ok, nil
}

// doneMessage says that an update is done, so that the answer does not read
// as an open update with nothing to do.
func doneMessage(d things.Done) string {
	msg := "This update is done: a scan that checked its place found none of its findings. It has no actions and no findings now."
	if d.NotRecorded {
		msg += " " + notRecordedNote
	}
	return msg
}

// noThing is the error for an update ID that the saved scan does not have.
func noThing(id string) error {
	return fail(codeNotFound, "the last scan has no update with ID %q; call flare_updates for the IDs", id)
}

// repoPlan gives the plan of one repo update of the saved scan, as the scan
// wrote it, a few folders at a time, with its name, location and Dependabot
// page (repo fix plan design, section 3). A monorepo plan has a folder for
// each lock file, and the whole plan of the test of a big Mac was 313 KB,
// so the folders come in pages (ruling R468). The plan holds package names
// and paths of the Mac, so the handler adds the privacy note as it does to
// every result.
func (s *server) repoPlan(_ context.Context, a toolArgs) (map[string]any, error) {
	id := strings.TrimSpace(a.UpdateID)
	if id == "" {
		return nil, fail(codeBadRequest, "update_id is required")
	}
	out, err := s.lastOutput(a)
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
		return nil, fail(codeBadRequest, "the update %q is not a repo; only a repo has a fix plan", id)
	}
	// The form is one of the filters that the cursor hashes (ruling R467),
	// so an empty detail is set to the default first: a cursor of the
	// short form is bad_request for the full form, and the other way round.
	detail, err := detailOf(a)
	if err != nil {
		return nil, err
	}
	a.Detail = detail
	p, err := pageSized(a, scanStamp(out), planLimit, planMaxLimit)
	if err != nil {
		return nil, err
	}
	var folders []json.RawMessage
	if err := json.Unmarshal(orEmpty(t["plan"], `[]`), &folders); err != nil {
		return nil, fmt.Errorf("read the plan of %s: %w", id, err)
	}
	page, fields := paged(folders, p)
	if page, err = agentPlanWords(page); err != nil {
		return nil, err
	}
	fields["detail"] = detail
	if detail == detailShort {
		if page, err = shortPlan(page); err != nil {
			return nil, err
		}
		fields["detail_note"] = detailNote
	}
	fields["last_scan"], fields["update_id"], fields["name"], fields["location"] = out.Generated, id, field(t, "name"), field(t, "location")
	fields["plan"], fields["dependabot_url"] = page, field(t, "dependabot_url")
	addImagesNotChecked(fields, out, id)
	return fields, nil
}

// whenNote says how the time word of an update, the tiers of its findings and
// its reason relate (ruling R657). It is in the descriptions of the tools that
// give an update or an action.
const whenNote = " The time word (when) comes from the most urgent finding of the update: tier notify is today, tier top is this_week and tier list is later, and a host browser whose engine is due is today although its tier is top. So today does not mean that a finding has the tier notify, and an update can be today with no notify action. The reason names the worst flaw among the findings of the highest tier; it does not give the time word, so a critical flaw can be in an update that is later."

// scanButtonWords and scanToolWords are the closing words of a plan for the
// app and for the agent (ruling R657). The app has a "Scan now" button; the
// agent has the tool flare_scan.
const (
	scanButtonWords = "press Scan now"
	scanToolWords   = "call flare_scan"
)

// agentPlanWords gives the folders of a plan page with the closing line in
// the words of the agent: the scan keeps "press Scan now" for the app, and an
// agent has no button (ruling R657, as R502 does for update and thing). Only
// the closing field changes; a folder that does not parse is kept as it is.
func agentPlanWords(folders []json.RawMessage) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(folders))
	for _, raw := range folders {
		var folder map[string]json.RawMessage
		var closing string
		if json.Unmarshal(raw, &folder) != nil || json.Unmarshal(folder["closing"], &closing) != nil ||
			!strings.Contains(closing, scanButtonWords) {
			out = append(out, raw)
			continue
		}
		body, err := json.Marshal(strings.ReplaceAll(closing, scanButtonWords, scanToolWords))
		if err != nil {
			return nil, err
		}
		folder["closing"] = body
		whole, err := json.Marshal(folder)
		if err != nil {
			return nil, err
		}
		out = append(out, whole)
	}
	return out, nil
}

// orEmpty gives raw, or empty when the saved output has no value for the
// field. An output saved before schema 3 has no updates, done or progress,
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
	out, err := s.lastOutput(a)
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
	out, err := s.lastOutput(a)
	if err != nil {
		return nil, err
	}
	p, err := pageOf(a, scanStamp(out))
	if err != nil {
		return nil, err
	}
	page, fields := paged(out.Marked, p)
	fields["last_scan"], fields["marked"] = out.Generated, briefs(page, 0)
	return fields, nil
}

// notCheckedGroup is one reason and kind of the not checked list: how many
// inputs it holds, the sentence of the reason and a few of their locations.
type notCheckedGroup struct {
	Reason  string         `json:"reason"`
	Kind    inventory.Kind `json:"kind"`
	Count   int            `json:"count"`
	Text    string         `json:"text"`
	Samples []string       `json:"samples"`
}

// notCheckedSamples is how many locations a group names.
const notCheckedSamples = 5

// notChecked gives the not checked list in groups, or the inputs of one
// reason, one page at a time (ruling R448). The owner's Mac had 649 inputs,
// 586 of them Cargo.lock files with one reason: the groups say that in a
// few lines, and the agent asks for the inputs of a reason when it needs
// them. A reason that is not a code of Flare (inventory.Reasons) is
// bad_request and the message names the reasons of the saved scan, because
// an empty page for a mistyped reason reads as "nothing of this kind"
// (ruling R477, which changes R448). A code that Flare knows and the saved
// scan lacks gives an empty page with total 0, which is true. A reason that
// the saved scan has is always accepted, so a scan that holds a code that
// this build does not list can still be read.
func (s *server) notChecked(_ context.Context, a toolArgs) (map[string]any, error) {
	out, err := s.lastOutput(a)
	if err != nil {
		return nil, err
	}
	if a.Reason == "" {
		return map[string]any{"last_scan": out.Generated, "groups": notCheckedGroups(out)}, nil
	}
	inScan := func(nc inventory.NotChecked) bool { return nc.Reason == a.Reason }
	if !slices.Contains(inventory.Reasons, a.Reason) && !slices.ContainsFunc(out.NotChecked, inScan) {
		var have []string
		for _, nc := range out.NotChecked {
			if !slices.Contains(have, nc.Reason) {
				have = append(have, nc.Reason)
			}
		}
		slices.Sort(have)
		list := "the last scan has none"
		if len(have) > 0 {
			list = "the reasons of the last scan are: " + strings.Join(have, ", ")
		}
		return nil, fail(codeBadRequest, "%q is not a reason that Flare knows; %s", a.Reason, list)
	}
	p, err := pageOf(a, scanStamp(out))
	if err != nil {
		return nil, err
	}
	items := []inventory.NotChecked{}
	for _, nc := range agentNotChecked(out.NotChecked) {
		if nc.Reason == a.Reason {
			items = append(items, nc)
		}
	}
	page, fields := paged(items, p)
	fields["last_scan"], fields["reason"], fields["text"], fields["not_checked"] = out.Generated, a.Reason, out.Texts[a.Reason], page
	return fields, nil
}

// notCheckedGroups groups the not checked list by reason and kind, the
// biggest group first. The apps that are not in the mapping keep the rule
// of agentNotChecked (ruling R48): their group has their count and no
// sample, because their names and paths are inventory.
func notCheckedGroups(out finding.Output) []notCheckedGroup {
	type key struct {
		reason string
		kind   inventory.Kind
	}
	index := map[key]int{}
	groups := []notCheckedGroup{}
	for _, nc := range out.NotChecked {
		k := key{nc.Reason, nc.Kind}
		i, ok := index[k]
		if !ok {
			i = len(groups)
			index[k] = i
			groups = append(groups, notCheckedGroup{Reason: nc.Reason, Kind: nc.Kind, Text: out.Texts[nc.Reason], Samples: []string{}})
		}
		g := &groups[i]
		g.Count++
		hidden := nc.Kind == inventory.KindApp && nc.Reason == inventory.ReasonNotInMapping
		if !hidden && len(g.Samples) < notCheckedSamples {
			where := nc.Location
			if where == "" {
				where = nc.Name
			}
			g.Samples = append(g.Samples, where)
		}
	}
	slices.SortStableFunc(groups, func(a, b notCheckedGroup) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		if c := strings.Compare(a.Reason, b.Reason); c != 0 {
			return c
		}
		return strings.Compare(string(a.Kind), string(b.Kind))
	})
	return groups
}

// unmappedApps counts the apps that are not in the product mapping. The
// agent gets them only as this count (ruling R48).
func unmappedApps(list []inventory.NotChecked) int {
	n := 0
	for _, nc := range list {
		if nc.Kind == inventory.KindApp && nc.Reason == inventory.ReasonNotInMapping {
			n++
		}
	}
	return n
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
	Key string `json:"key"`
	// VulnID is the record ID at the end of the finding key. Group is the
	// ID that the notification state is kept under when it is not that
	// record ID: one macOS update or one app update covers all the flaws of
	// the OS or the app (finding.NotifyID), so the agent can tell that the
	// row stands for the whole group.
	VulnID string    `json:"vuln_id"`
	Group  string    `json:"group,omitempty"`
	Tier   string    `json:"tier"`
	Date   time.Time `json:"date"`
	// Channel says how the finding reached the person: alert, summary,
	// reminder or first (told to nobody: the first scan only recorded it).
	Channel string `json:"channel"`
}

// sentOf gives a notified row as the agent reads it (item A7 of the plan of
// 2026-11-08). The record ID is the last part of the finding key
// (finding.Key). A key with no "|" is not a finding key; its stored ID is
// the only ID it has (ruling R449).
func sentOf(r edb.NotifiedRow) sentEntry {
	e := sentEntry{Key: r.Key, VulnID: r.VulnID, Tier: r.Tier, Date: r.Date, Channel: r.Channel}
	if i := strings.LastIndex(r.Key, "|"); i >= 0 {
		e.VulnID = r.Key[i+1:]
		if r.VulnID != e.VulnID {
			e.Group = r.VulnID
		}
	}
	return e
}

// notifications gives the notified rows, the newest first, one page at a
// time. The table changes without a new scan: a daily summary with --record
// writes its rows and saves no scan output, and a reminder gives a row a
// new date. So the cursor is dated by the rows themselves, a hash of the
// ordered list (ruling R466), and any change to the rows makes it stale.
func (s *server) notifications(_ context.Context, a toolArgs) (map[string]any, error) {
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
		list = append(list, sentOf(r))
	}
	// The newest first, then by key, so two calls give the same list.
	slices.SortFunc(list, func(a, b sentEntry) int {
		if c := b.Date.Compare(a.Date); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	stamp, err := listStamp(list)
	if err != nil {
		return nil, err
	}
	p, err := pageOf(a, stamp)
	if err != nil {
		return nil, err
	}
	page, fields := paged(list, p)
	fields["notifications"] = page
	return fields, nil
}

// listStamp is a short hash of the JSON of an ordered list. Every field
// counts, so a new row, a removed row and a new date or channel of a row
// each give another stamp.
func listStamp[T any](list []T) (string, error) {
	body, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return shortHash(body), nil
}

// scan runs one scan of the stored folders. It is a background run, and it
// records no notification as sent (engine design 12.5): only the owner's
// scans do, so the agent cannot use up a notification before the person
// sees it. A held engine.lock answers at once, because lock.Acquire does not
// wait.
//
// The answer also gives since_last_scan, the change against the saved scan
// before this one (ruling R725). That scan is read before the run, because
// the run replaces it. With no saved scan before, or one that cannot be
// read, the answer has no change: the scan itself worked, and a change
// against nothing would count every finding as new.
func (s *server) scan(ctx context.Context, _ toolArgs) (map[string]any, error) {
	before, beforeErr := s.lastOutput(toolArgs{})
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
	data, err := s.statusOf(out, st)
	if err != nil {
		return nil, err
	}
	if beforeErr == nil {
		if ch, err := scanChangeOf(before, out); err == nil {
			data["since_last_scan"] = ch
		}
	}
	return data, nil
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
