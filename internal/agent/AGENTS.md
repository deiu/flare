# internal/agent: agent access (MCP)

The MCP server on stdio (`mcp.go`) with the fourteen `flare_*` tools (`tools.go`), engine design 12. The tools read the saved scan; only `flare_scan` runs one, and it is dry.

## Rules

- The MCP layer says "update" where the engine says "thing". The mapping stays in this package.
- Each tool has a plain `Title`, also in its annotations (`toolTitles`). `TestTheDesktopExtensionListsEveryToolWithItsTitle` ties `app/Resources/mcpb/manifest.json` to them: change both together. `TestTheClaudePluginStartsTheInstalledEngine` ties `claude-plugin/` (`.mcp.json` and `server/flare-mcp`) to the same installed-app launch.
- Every result has the privacy note; every read result has `errors` and `complete` of the saved scan. Each tool declares a loose output schema and also gives `structuredContent`, never on an error.
- No tool can use "Tomorrow".
- `dropRunIn` drops, in every read answer, the "Run this in" step of an action that gives `folder`. `agentPlanWords` says "call flare_scan" in place of "press Scan now". The saved scan keeps the app's words.
- A repo with a plan gives its plan steps in place of actions; `actions_left_out` is the count that `flare_actions` gives. An `other` step also gives its `title`, and when it has no command, its `notes` and `packages` (marked `long` if they exceed `advisoryStepBudget`).
- `flare_update` on a done update gives `done_update` and no actions; on one that is ignored or has marked findings, `not_found`.
- `flare_advisories` reads `out.Advisories`, renames `thing_id` to `update_id`, and joins each flaw's `finding_keys` from `out.Findings` (`things.AdvisoryKey`). Open and done updates carry `advisory_count` when advisories share their `update_id` (`docker` matches all Docker advisories).
- `flare_findings` and the brief form give `fix_unknown`, so an empty `fix_version` is not read as no fix.
- `flare_repo_plan` `detail` `short` (`plan_short.go`) keeps only `notify` and `top` packages (and all packages of an `other` step), and leaves out a note only when all its `note_packages` owners are left out.
- `flare_not_checked` refuses a reason that is not in `inventory.Reasons` or in the saved scan (`bad_request`).
- `flare_scan` gives `since_last_scan` (`scanchange.go`): counts and the updates that left, against the saved scan read before the run; none for a saved scan of another schema.
- Every reader of the Docker group goes through `flattenRaw`.

## Pages and the budget (`page.go`)

- A cursor holds the tool, a hash of its filters, a stamp of the list and an offset. The stamp is `generated` and each `area_scans` time, so a cursor goes stale after a check of an area that did not fail. For `flare_notifications` it is a hash of the rows, because `summary --record` changes them without a scan. Another tool or other filters is `bad_request`; a changed list is `stale_cursor`.
- Each read answer is at most 24,000 bytes of JSON (`answerBudget`). `mcp.go` makes the page again with fewer entries, at most 4 times, with one read of the saved scan. Only a page of one entry may go over.

## Other files

- `settings.go`: the typed terminal confirmation for commands that act for the owner. `Warning` is its text; its first three paragraphs match `AgentModel.warning` in the app (R782).
- `app.go`: the check that the Flare app started the engine (R189): the parent's path from `kern.procargs2`, then `/usr/bin/codesign` (local only) for the team that the engine's own signature proves, and for the identifier and team of the running parent.
- `setup.go`: the setup entries for Claude Code (`--scope user`), Cursor, Codex (the ChatGPT desktop app reads Codex's too) and Grok Build (`grok mcp add`, writing `~/.grok/config.toml`).
- The icon goes out as two embedded data URIs (`icon-64.png`, `icon-256.png`), so no client fetches from a host.
