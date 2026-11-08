# Agent Dry Run Fixes Implementation Plan

> **For agentic workers:** use superpowers:subagent-driven-development. Each task is one commit unless the task says otherwise.

**Goal:** fix the problems that the agent dry run of 2026-11-08 found in the data of the Flare MCP server, and make the MCP server usable by a normal MCP client.

**Source:** the owner asked on 2026-11-08: "Fix all the issues and make the necessary improvements", after the dry run report. The report items have the IDs A1 to A7 (MCP service), M1 to M5 (matching and pipeline data), I1 to I7 (inventory) and T1 to T6 (things and actions). This plan uses the same IDs.

**Not in this plan:** a live pipeline run, a live scan of the owner's Mac, the app, Docker, the launchd job. The owner checks the result live (`docs/QA.md`, section 4g).

## Global constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. The ones that this plan touches most: `doubt-means-not-sure.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`, `tests-check-meaning-not-words.md`, `comments-explain-why.md`, `one-change-at-a-time.md`.
- The engine output schema stays 3. Every change to the scan output JSON is additive: no field that the Swift app decodes changes its name or type, and no string value that the app switches on changes (`when`, `place`, `kind`, `effort.code`, `reason.code`, `PlanStep.kind`). The app ignores unknown fields.
- A finding key must not change for a finding that stays. The key is `kind|ecosystem|name|location|version|id`, and the location of a lock file holds `Location.Repo`. A changed key loses marks and `first_seen`. So no task changes `Location.Repo`, `Location.Path` or a component version as the scanner reads it.
- A thing ID may change only when the old thing leaves with no done row. `internal/engine/things.go` drops an old thing with no done row when one of its finding keys is still a finding of the scan. A task that changes thing IDs proves it with a test.
- No test uses the network. Clocks are injected.
- Never run the pipeline, the launchd job, Docker, the app or `make install`. Never call the real feed.
- Verification before each commit: `go vet ./... && go test -race ./...`, `(cd app && swift test)` and `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
- Implementers work in their own Git worktree and commit there, one commit per task, files added by path, a plain English sentence as the message, with no AI attribution line of any kind. They do not edit `AGENTS.md`, `docs/DECISIONS.md`, `docs/superpowers/rulings.md`, `docs/QA.md` or `README.md`: they give the controller the doc lines and the rulings, and the controller writes them.
- Rulings: each task has a range of numbers. Use them in order, and report the unused ones.

## Waves

| Wave | Tasks | Packages |
|---|---|---|
| 1 (parallel) | 1, 2, 3, 4 | `internal/source/cvelist`, `internal/osvjson`, `internal/source/nodejs`; `internal/match`, `internal/version`; `internal/inventory/...`; `internal/agent` |
| 2 | 5 | `internal/finding` |
| 3 | 6 | `internal/things`, `internal/engine` (thing IDs only) |
| 4 | 7 | docs, QA section, fixture |

## Task 1: pipeline conversion (M1, M5). Rulings R426 to R429.

1. **M1. A bound that is not a version.** In `internal/source/cvelist/convert.go`, a `version`, `lessThan` or `lessThanOrEqual` value with no digit at all (for example `publication`, `unknown`, `next`) is unusable, like the placeholders today. Use the same path as the other `unusable lessThan` cases. Microsoft records use `lessThan: "publication"`; such an entry gives no range. Check and say in the ruling what the record becomes when every entry of a product is unusable: the wanted result is an `affected` entry with no range (the engine then gives `no_version_range`, `not_sure`, and with Task 5 an unknown fix), not a dropped record and not a range that matches every version as `certain`.
2. **Golden case.** Add `testdata/golden/pipeline/cvelist/less-than-word/` (written by hand, in the shape of a Microsoft record for a mapped product such as `vscode`), with `why.txt`. Its `want.json` has no `fixed: "publication"`.
3. **Converter version.** Add a converter version to the `extra` state of the cvelist source (next to `MappingHash`). When the stored version differs from the code, the next run is a full conversion, as for a mapping change. Start it at 2 (no stored value counts as 1). This makes the M1 fix reach the published feed at the next run with no `--full`.
4. **M5. Summary cut at a word.** The three cuts at 200 runes (`internal/osvjson/osvjson.go`, `internal/source/cvelist/convert.go`, `internal/source/nodejs/nodejs.go`) cut at the last space at or before rune 200 and add `…`. With no space in the first 200 runes, cut at 200 and add `…`. One shared function, in `internal/feed` (the feed format owns the summary). Run the golden sets with `-update` and check each changed `want.json` by eye: only summaries may change.

Tests: a table row per branch of the bound check; the golden case; a test that a changed converter version makes the mode full; a table test of the summary cut.

## Task 2: matching (M2, M4). Rulings R430 to R433.

1. **M2. Inverted range.** In `internal/match`, a range in which a closing event (`fixed`, `last_affected`, `limit`) written right after an `introduced` event has a lower version than that `introduced` is inverted. An inverted range proves nothing. It does not count as a hit. When the record has no other usable range, the match is a doubt match with the new reason `range_inverted` (confidence `not_sure`), in the same way as `version_not_comparable`. A fixed version of an inverted range is not a fix.
2. **M4. A build number in a version.** In `internal/version`, the dotted compare of the Flare ecosystems ignores a trailing build part in parentheses that holds only digits: `7.1.9 (88375)` compares as `7.1.9`. `1.0 (beta)` stays not comparable. `Major` follows the same rule. The version string of the component does not change (it is part of the finding key).

Tests: rows in the table tests of `affects` and `version` for each branch, including the Cursor shape (`introduced 1.17, fixed 1.3`, installed `3.29.9`) and the Zoom shape (`7.1.9 (88375)` against `fixed 5.2.0`).

## Task 3: inventory (I1 scan part, I3, I4, I5, I6, T3 scan part). Rulings R434 to R441.

1. **I3. Dependency caches.** Add `.cargo`, `.rustup`, `.pnpm-store` and `managed_components` to `skipDirs` in `internal/inventory/walk.go`. These folders hold downloaded code of other projects, not the person's projects.
2. **I1. pnpm importers.** In `internal/inventory/lockfiles/direct.go`, read every importer of a pnpm lock file: the keys of `dependencies`, `devDependencies` and `optionalDependencies`, with their `specifier`. A package that an importer lists is direct and known, and `DepInfo` keeps the manifest of the first importer that lists it (`<lock folder>/<importer>/package.json`, `.` is the lock folder). A package that no importer lists is known not direct, because the lock file lists every importer in full. The plan (Task 6) reads the manifest line from that manifest.
3. **I4 and I5. Group of a repo.** Add `Location.Group` (`json:"group,omitempty"`). It is the folder that the things group by, and it never changes the key. `inventory.GroupOf` (beside `RepoOf`) gives:
   - for a linked Git worktree (`.git` is a file with `gitdir: <main>/.git/worktrees/<name>`): the working folder of the main repo, when it can be read; else empty;
   - for a repo whose folder is above every chosen folder that holds the file (for example the home folder as a dotfiles repo): the first folder below that chosen folder on the path of the file (`/Users/x/dev/proj` for `/Users/x/dev/proj/package-lock.json` with the chosen folder `/Users/x/dev`);
   - for a lock file directly in the chosen folder under such a repo: the chosen folder;
   - else empty (the things use `Repo`).
   Set it for lock files and Dockerfiles. Never read more than the first line of a `.git` file.
4. **I6. Base images.** In `internal/inventory/docker/dockerfile.go`, in this order:
   1. `gcr.io/distroless/<name>-debian<N>` maps to Debian cycle N, whatever the tag;
   2. the codename rules: `debian` and `ubuntu` with a codename tag map as today; for a product that is not in the table, a tag whose last `-` part is a known Debian or Ubuntu codename (`bookworm`, `noble`, `jammy` and the others of the table) maps to that distro cycle;
   3. then an empty tag, `latest`, or a tag with no digit that is not a codename (for example `alpine`, `nonroot`, `slim`) gives `no_tag`;
   4. then a product that is not in the table gives `eol_product_unknown`, as today.
5. **T3 scan part. Go toolchains in the module cache.** In `internal/inventory/runtimes`, a Go toolchain found under `<home>/go/pkg/mod/golang.org/toolchain@...` gets the new manager `gotoolchain` (not `goroot`). A `go.mod` `toolchain` line or `GOTOOLCHAIN` downloaded it; nobody installed it. Grep every use of `managerGoroot` and of the string `goroot` (for example the reason `go_line_is_a_floor` in `internal/match`) and give the new manager the same treatment there.

Tests: rows for each branch (skip list, importers, each `GroupOf` case including a worktree outside the main folder and an unreadable `.git` file, each base image case, the manager).

## Task 4: MCP server (A1 to A7). Rulings R442 to R449.

All in `internal/agent`. The read tools answer from the saved scan as today.

1. **A1. `flare_things` small.** Each thing keeps only: `id`, `name`, `kind`, `place`, `location`, `when`, `reason`, `effort`, `action`, `counts`, `critical`, `not_sure`, `flaws`, `note`, `not_checked`, `tomorrow_until`, `dependabot_url`, and the new `finding_count`. It leaves out `actions`, `finding_keys`, `flaw_list` and `plan`. It takes the optional filters `when`, `place` and `kind`.
2. **A1. New tool `flare_thing`** (`thing_id`, optional `limit` and `cursor`): the full thing without `flaw_list` and `plan`, with its `actions`, and its findings in the brief form (key, title, component, version, vuln_id, tier, severity, confidence, fix version), most urgent first, one page at a time, with `total` and `next_cursor`.
3. **A2. Filters and pages.** `flare_actions` takes `thing_id`, `tier`, `limit` and `cursor`, and each action names its `thing_id`. `limit` is 25 by default and at most 100 in every tool that pages. A cursor holds the time of the scan and an offset; a cursor of an older scan gives the error code `stale_cursor`.
4. **A3. New tool `flare_findings`** (`keys`, 1 to 50 keys): the findings, and the keys that the scan does not have in `not_found`.
5. **A4. Typed output.** Each tool declares an `outputSchema` and returns the same object as `structuredContent`, and still as JSON text. An error result has no `structuredContent`. Clients (the TypeScript SDK in Claude Code) check every `structuredContent` against the schema and reject a result that does not match, so the schema must be loose: root `type: object` with `additionalProperties: true`; only top-level properties are typed; a nested value is typed only as `object` or `array`, with no `items` or inner properties; a top-level field that can be null has the type `["<type>", "null"]`. A test checks the real output of every tool (also the large scan of item 8) against its declared schema with `github.com/google/jsonschema-go`, which go-sdk already uses.
6. **A6. `flare_not_checked` grouped.** With no `reason`, it gives groups: reason, kind, count, the reason sentence and up to 5 sample locations. With `reason`, it gives the items of that reason, one page at a time.
7. **A7. Notifications.** `vuln_id` is the record ID from the end of the finding key. When the stored notify ID differs (a macOS update, a grouped app), it is in the new field `group`.
8. **Size limit.** A test with a large saved scan (for example 50 things with 300 findings each) proves that the default answer of every read tool stays under 100 KB.

9. **T1 for agents.** In `flare_things` and `flare_thing`, a repo thing also gets `plan_steps` (the number of steps of its plan, over all folders) and `first_command` (the first command of the plan, with its folder), so that the agent sees the next command without the plan. The scan output and the app stay as they are: the app shows `action.title` in its list, so the title of a repo action does not change.

The privacy note stays on every answer: it is part of engine design 12 and of `inventory-stays-on-the-mac.md`, and it costs 124 bytes (ruling). The tool count goes from 11 to 13. Update the descriptions so that each tool says which other tool gives the details.

## Task 5: findings (M3, T2, T3 action part). Rulings R450 to R457. Needs Tasks 2 and 3 on `main`.

1. **M3. "Fix unknown" is not "no fix".** Add `Fix.Unknown` (`json:"unknown,omitempty"`) and `Facts.FixUnknown`. A finding has an unknown fix when `ChooseFix` gives no fix and the match has one of the reasons `no_version_range`, `version_not_comparable` or `range_inverted`. Then `NoFix` is false. "No fix" stays only where the data proves it: a comparable installed version, a usable range, and no fixed version above the installed one.
   `Facts.NoFix` also decides the alert rule (`Alerts` in `alert.go`: `Exploited && !NoFix`) and the "a fix came" news (`fixCame` and `MoreUrgent` in `notify.go`). Treat `FixUnknown` exactly like `NoFix` in all three, so that a stored finding that goes from `NoFix` to `FixUnknown` at the first scan after this change is not news (no "a fix came" line, no alert). One table row proves it.
2. **M3. Its action.** The new action type `check_advisory`: title "Flare cannot tell which versions of <name> have this flaw: check the advisory", with one step that names the first proof link. `remove_or_mitigate` stays for a proven "no fix".
3. **M3. Its tier.** A `not_sure` finding with an unknown fix is tier `list`, not `top`, also when it is high or critical (a malicious package keeps its rule). This changes the tier table of the engine design, section 3.3, which the owner approved: the row "`not_sure` high or critical gives `top`" now excludes an unknown fix. The ruling says so in those words.
4. **T2. One action per package line.** `Group` in `internal/finding/actions.go` merges the actions of one component in one place with the same type when their fixes are in the same major line (no `OtherMajor`): the group takes the highest fix and its title. The actions that move to another major merge into one group too, with the highest fix. `update_os` keeps its rule.
5. **T3. Runtime actions.**
   - Manager `apple` (the Python of the Command Line Tools): `update_os`-like action with the title "Update the Command Line Tools", the command `softwareupdate --list`, and steps: install the Command Line Tools update in System Settings, Software Update; if there is none, Apple has not shipped a fix yet, so use a Python from python.org, Homebrew or pyenv for your work.
   - Manager `gotoolchain`: the title "Raise the Go toolchain line to <fix>", no command, and steps: find the `go.mod` files whose `toolchain` line (or the `GOTOOLCHAIN` setting) names this version, raise it to `go<fix>` or later, then remove the old toolchain from the module cache (`go clean -modcache` removes all of the cache).
6. **I1 action part.** With the importers of Task 3, a pnpm workspace package that an importer lists is direct, so the note "Flare cannot tell whether package.json lists X" goes away for it. Check that the direct command of a pnpm workspace is `pnpm update -r 'x@<fix>'`.

Tests: rows in the tables of the fix state, the action type and title, the tier (with the owner rule change as its own row), the group merge (nanoid 3.3.16 and 3.3.18 in one place gives one action to 3.3.18; two places stay two actions; 3.10 and 3.12 majors), and each runtime action.

## Task 6: things and plans (T4, T5, T6, I2, I4, I5, I1 plan part). Rulings R458 to R465. Needs Task 5 on `main`.

1. **I4 and I5. Group by `Location.Group`.** The repo thing of a component is `repo|<Group>` when `Group` is set, else `repo|<Repo>` as today. A worktree's lock files become folders of the main repo's plan, with `relative` from the group folder. The flaw counts of a thing count one flaw once, also when it is in two folders. A test in `internal/engine` proves that the old worktree thing, the old home folder thing and the old `runtime|goroot|stdlib|<line>` thing of a module cache toolchain (Task 3 item 5) leave with no done row.
2. **I1 plan part.** The manifest line of a direct pnpm workspace package comes from the importer manifest that Task 3 stores.
3. **I2. Overrides with a range.** For npm and pnpm, each row of the override snippet of a refresh step has the key `<name>@>=<from> <<to>` and the value `<to>`, so only the old copies move and no other line of the package moves. Two copies of one package in other lines give two rows. Yarn keeps one row per name and leaves out a name with two fixes (Yarn resolutions do not take a version range). Check the key syntax against the local npm (`npm` is installed: read its `@npmcli/arborist` override code) and the pnpm documentation, and write the result in the ruling.
4. **T1.** Moved to Task 4, item 9: the app shows `action.title` in its list, so the scan output does not change for it.
5. **T2 things part.** `Thing.Actions` uses the merged groups of Task 5, not one action per finding.
6. **T4. `no_command`.** Move the flag from the step to each package (`PlanPackage.no_command`), and give a step the new field `packages_without_command` (a count). `oneCommand` reads the packages. The app does not read this field.
7. **T5. Notes after an earlier step.** When a refresh note says that a parent holds a package, and an earlier step of the same folder updates that parent, the note says that the earlier step moves the parent to its new version, and to run the refresh after it; only if the lock file still has the old version, use the override.
8. **T6. The reason names the time word.** The reason of a thing comes from its findings of the highest tier. "Reachable" counts only for a finding whose tier is `top` or `notify`. So a thing in "later" never has the reason "Reachable from the internet".

Tests: rows for each branch, and the engine test of item 1.

## Task 7: docs, fixture and QA (controller)

- `AGENTS.md` rows of the changed packages, the tool count, `README.md` (agent access), `docs/DECISIONS.md` (status and the owner rule change of Task 5), `docs/superpowers/rulings.md` (R426 to R465), `docs/diagrams/engine.html` if a part changes.
- `make fixture` when the output changes, then `(cd app && swift test)`.
- `docs/QA.md` section 4g: the owner's live check. Say that the next pipeline run converts every cvelist record again (the converter version of Task 1) and publishes one large delta, because the summaries change (rebuild the pipeline binary and let one run convert again; rebuild the app; scan; read the MCP tools through the agent; the expected changes for VS Code, iTerm, OpenSSL, Zoom, Cursor, Python 3.9, the Go toolchains, the worktrees, the home repo and a pnpm workspace).
- A review pass by a fresh agent over the whole diff against the conventions.

## Review focus

1. No finding key changes for a finding that stays.
2. Doubt still means `not_sure`. No change hides a finding that the data proves. The tier change of Task 5 moves a finding from `top` to `list`, never to `hidden`.
3. The scan output stays readable by the app (schema 3, additive).
4. Every MCP read tool answers under 100 KB by default.
