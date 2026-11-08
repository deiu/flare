# Agent Dry Run 2 Fixes Implementation Plan

> **For agentic workers:** use superpowers:subagent-driven-development. Each task is one commit unless the task says otherwise.

**Goal:** fix the problems that the second agent dry run of 2026-11-08 found, after the fixes of plan `docs/superpowers/plans/2026-11-08-agent-dry-run-fixes.md`.

**Source:** the owner asked on 2026-11-08 to fix all gaps and findings of the second dry run report. The report is private (it names repos of the owner's Mac) and stays out of the repo. Its items:

- C1: the `flare` MCP server was not registered in Claude Code. Owner step (`README.md`, section 3). No code.
- C2: the installed app is older than the fixes, so its answers are too big. Owner step (`docs/QA.md`, section 4g, step 2). No code.
- C3: `flare_not_checked` with a `reason` that does not exist gives an empty list with `total: 0` and no error, so an agent can read "nothing is not checked". Task 1.
- C4: with `limit: 100`, `flare_actions` is 108 KB of text and `flare_thing` 49 KB; `flare_findings` with 50 keys is 110 KB of text. A limit above 100 is cut with no word. Task 1.
- D1: a range that closes only with `last_affected` gives "No fix exists: remove X". Task 2.
- D2: a KEV flaw whose only doubt is `homebrew_vs_upstream` stays out of Today. This follows the design. Owner decision (`docs/DECISIONS.md`, section 4, item 14). No code.
- D3: azure-cli with no fix agrees with its source. No change.
- The held package actions: in the stored scan of the old build, the actions of one repo thing and the actions of `flare_actions` did not agree. Task 1 adds a test that they agree with the current code.

**Not in this plan:** a live scan, the app, the pipeline, Docker, `make install`.

## Facts that the plan uses

Claude Code (https://code.claude.com/docs/en/mcp, section "MCP output limits and warnings", read on 2026-11-08):

- It saves a successful text result that is longer than 50,000 characters to a file and gives the agent the file path.
- It warns above 10,000 tokens and saves a result above 25,000 tokens (`MAX_MCP_OUTPUT_TOKENS`) to a file.
- The docs do not say whether `structuredContent` counts toward these limits, or how the tokens are counted.

Flare sends each answer as JSON text and as the same bytes in `structuredContent` (R476), so the bytes on the wire are about twice the text.

## Global constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. The ones that this plan touches most: `doubt-means-not-sure.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`, `tests-check-meaning-not-words.md`, `comments-explain-why.md`, `one-change-at-a-time.md`.
- The engine output schema stays 3. Every change to the scan output JSON is additive: no field that the Swift app decodes changes its name or type, and no string value that the app switches on changes.
- A finding key and a thing ID do not change.
- No test uses the network. Clocks are injected.
- Never run the pipeline, the launchd job, Docker, the app or `make install`. Never call the real feed.
- Bug fixing protocol: write the failing test first, see it fail, then fix.
- Verification before each commit: `go vet ./... && go test -race ./...`, `(cd app && swift test)` and `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
- Implementers do not edit `AGENTS.md`, `docs/DECISIONS.md`, `docs/superpowers/rulings.md`, `docs/QA.md` or `README.md`: they give the controller the doc lines and the rulings, and the controller writes them. They do not commit; the controller reviews and commits.

## Waves

| Wave | Tasks | Packages |
|---|---|---|
| 1 (parallel) | 1, 2 | `internal/agent`; `internal/match`, `internal/finding` (and `internal/things` only if the plan step of an unknown fix needs it) |
| 2 | 3 | docs |

## Task 1: MCP answers (C3, C4, held package check). Rulings R477 to R482.

1. **C3. Unknown reason.** `flare_not_checked` with a `reason` that is not a reason code that Flare knows (the `inventory.Reason*` codes) is `bad_request`, and the message names the reasons of the groups of the saved scan. A known reason that the saved scan does not have still gives an empty page with `total: 0`, because that is true. This changes R448 ("the reason is not checked against a list"). Change the comment of `notChecked`.
2. **C4. A size budget for every answer.** The JSON text of an answer of a read tool is at most 24,000 bytes (`answerBudget`). Then the text and its structured copy together stay under the 50,000 characters of Claude Code, also if the client counts both, and the text alone is far under 25,000 tokens. The budget counts the whole answer that the client gets, with `errors`, `complete` and `privacy_note`.
   - A paged tool (`flare_things`, `flare_actions`, `flare_thing`, `flare_marked`, `flare_notifications`, `flare_not_checked` with a reason, `flare_repo_plan`) whose answer is over the budget gives fewer entries on that page, and its `next_cursor` starts at the first entry that it left out, so a walk with cursors still gives every entry once. A page always holds at least one entry, so the walk ends; one entry that is over the budget alone (a plan folder with hundreds of packages, R468) is sent whole.
   - Each page gives `limit`, the page size that the tool used after the cap (25 or 5 when left out, at most 100 or 20). When the agent asked for more than the cap, or the budget cut the page, the page also gives `page_note`, one sentence that says why the page is shorter and that `next_cursor` gives the rest. This changes R444 (a limit above the cap was cut with no word) and R468 (the size rule was 100 KB for default answers only).
   - `flare_findings` (1 to 50 keys) gives the findings that fit the budget, in the order of the keys, and `not_given`, the keys that it left out, with a `page_note` that says to ask for them again. It still gives at least one finding.
   - Add `limit`, `page_note` and `not_given` to the loose output schemas (R476).
   - The size test (`TestEveryReadToolStaysUnder100KB`) becomes a test of the budget: on the big scan, every read tool, with its default arguments and with its largest arguments (`limit` 100, plan `limit` 20, 50 keys), answers at most `answerBudget` bytes, except a page of one entry. A walk test proves that a list cut by the budget still gives every entry once.
3. **Held package actions.** Add a test on the big scan: for each thing, the finding key sets of the actions that `flare_thing` gives (without the combined action of a repo or Homebrew) are the same as those of the actions that `flare_actions` gives with that `thing_id`. If it fails, find the cause and fix it, with a ruling.

## Task 2: a range that closes with `last_affected` (D1). Rulings R483 to R488.

A range closed by `last_affected X` proves that the versions up to X have the flaw. It does not prove that no later version fixes it: OSV reads the versions above X as not affected. Today `ChooseFix` finds no fixed version above the installed one and the finding says "No fix exists: remove X or limit its use" (`remove_or_mitigate`). For a sanitizer such as DOMPurify that advice makes the app less safe.

1. **The rule.** When `ChooseFix` gives no fix and the interval of the matched entry that holds the installed version closes with a `last_affected` event, the fix is unknown (`Fix.Unknown`), not "no fix". An interval that never closes (only `introduced`, as the azure-cli records of Homebrew) keeps "no fix". A fix that `ChooseFix` finds stays a fix. In an inverted range only an ordered pair counts (R470). The function that says which event closes the interval lives in `internal/match` next to `inRange` and `inPair`, with the same bound rules, and `fixUnknown` in `internal/finding` calls it.
2. **What the finding says.** `Fix.LastAffected` (JSON `last_affected`, omitted when empty) holds X. The action is `check_advisory`, with the title "No fixed version of <name> is known: check the advisory" and two steps: "Versions up to X have this flaw, and the data names no version that fixes it. Look for a newer release of <name>." and the advisory step of today. The plan step of a repo treats it as every other unknown fix (R464).
3. **Tier and alerts.** A `certain` finding keeps its tier. A `not_sure` high or critical finding whose fix is unknown only because of `last_affected` stays `top`: R452 moves a finding to `list` because the data says nothing about the installed version, and here the data says that the installed version has the flaw. Add a fact for this, so that `Tier` can tell the two kinds of unknown fix apart. The alert rule already reads an unknown fix like no fix (`lacksFix`), so no new notification comes.
4. **Cache.** If a cache stores the fix or the action of a finding (not only the match), raise `cacheVersion` of `internal/engine/engine.go` and say why. Else do not, and say why.

Tests: in `internal/match`, a table of the closer of the interval that holds a version (fixed, last_affected, limit, open, equal to the bound, inverted range with an ordered pair); in `internal/finding`, a finding from a match whose range closes with `last_affected` above and at the installed version has `Fix.Unknown`, `check_advisory`, `Fix.LastAffected`, and the tier `top` for a not_sure high one; an open range still has `no_fix`.

## Task 3: docs (controller)

New rulings with "changed by" notes on R444, R448, R452 and R468; the rows of `internal/agent/`, `internal/match/` and `internal/finding/` in `AGENTS.md`; `docs/DECISIONS.md` (the dry run row, the "Next" list, item 14 for D2); `docs/QA.md` section 4g, new steps.

## Review

The review of Tasks 1 and 2 found two bugs and some gaps; the fixes are rulings R489 to R491.
