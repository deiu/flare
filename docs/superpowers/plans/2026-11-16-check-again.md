# Check Again Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Scale:** 8 tasks: 3 in the engine (Tasks 1 to 3), 4 in the app (Tasks 4 to 7), 1 for the docs (Task 8). Tasks 1, 2 and 5 need Opus (the merge of one area into the saved output, the scan that writes it, and the scheduler order). The others are built against the plan (Sonnet). Run it subagent-driven: one implementer per task, a review after each task, and one review of the whole change before the owner's check (`docs/QA.md` section 4ad, which Task 8 writes).

**Goal:** a "Check again" button on the Next up card and in the detail view scans only the area of one thing, and says at once whether its fix worked: fixed, partly fixed, not fixed, could not check, or no longer on the list.

**Architecture:** the engine gets `flare-engine scan --merge`: a one-area scan with the stored code folders that saves its state (`--notify` or `--keep-state`), then merges its area into the saved output. The things, findings, marked findings and not checked entries of the checked area come from the check; those of the other areas stay as the saved output has them; the done things, progress, actions, ignored list, texts, notifications and banner are made again from the merged parts. The merged output goes to standard output too, so the popover takes it the way it takes any scan. The app gets a check queue in the `Scheduler`, a pure function that compares the thing before the check with the output after it, a `CheckController` that holds the result of each check, and the new button row.

**Tech Stack:** Go (the engine, `internal/things`, `internal/agent`), Swift 6.1 and SwiftUI (macOS 15 and later), Swift Testing.

**Precondition:** the plan was checked against `main` at `d0242c6`. The tree must have no open change in a file that a task commits before that task starts.

**Spec:** `docs/superpowers/specs/2026-11-16-check-again-design.md` (approved by the owner on 2026-11-16). It is the authority; read it with this plan. Also read engine design `docs/superpowers/specs/2026-11-04-flare-engine-design.md` section 12.4, and rulings R42, R73, R189, R466, R474, R476, R538, R547, R568, R571, R577, R591, R592, R593, R669 and R670 in `docs/superpowers/rulings.md`.

## Global Constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. Each task names the conventions that it touches most.
- No change to "Scan now", to the event scans or to the daily safety scan (spec 2, non-goals). A check never runs a fix (spec 2).
- A thing never shows as fixed when Flare did not check it (spec 2, anti-goals; `hide-only-on-evidence.md`, `doubt-means-not-sure.md`). "Fixed" needs a done row of the thing that the check made.
- A check never makes the popover or the saved output show less than before for the areas that it did not scan (spec 2, anti-goals; spec 6).
- Only a scan with `--merge` changes the saved output by one area. A scan with `--folders`, a harness run and a dry scan (no `--notify` and no `--keep-state`) never merge (spec 6).
- A check and a full scan never run at once (spec 5).
- Exact words (spec 3 and 4): the main button "Details" with tooltip "View finding"; the icon button `eye.slash` with tooltip and VoiceOver label "Ignore"; the icon button `arrow.clockwise` with tooltip and VoiceOver label "Check again"; "Copy prompt" as now. Results: "Checking <name>…"; "Fixed. <name> has no known flaws now."; the button "Next thing"; "3 of 5 flaws fixed. 2 are still there:"; "None of the 5 flaws is fixed yet."; "Flare could not check this: Docker is not running. Start Docker, then check again."; "<name> is no longer on the list."; "4 images still need action.". Every other word of this plan is a builder choice and is marked so.
- Values: the scan reason `checkAgain` with the words "Check again"; at most 5 flaws in the red box, then "and N more" (builder); new exit code none (a missing saved output is the existing `exitNoScan = 6`).
- Landmines (`AGENTS.md`): never run the installed app, `make install`, `make notarize`, the pipeline, Docker services, `docker compose`, `make docker-*`, the feed workflow, `wrangler`, or any request to the owner's bucket or feed domain. No test reads the owner's engine database, talks to the Docker of the Mac, or calls the network: Go tests use `t.TempDir()` data folders, the test feed of `internal/testfeed` and the fake Docker of `internal/engine/docker_test.go`; Swift tests use `ScriptedRunner`, `TestClock`, `Gate` and `fake-engine.sh`.
- No new test sleeps for real (`unit-tests-do-not-sleep.md`). Each new test is seen to fail once (`prove-each-new-test.md`). Tests assert outcomes and the exact words only where the spec fixes them (`tests-check-meaning-not-words.md`).
- Verification before each commit, all three: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`. No live run.
- Each task is one commit on `main`: `git add <exact files>`, a plain English sentence as the message, no `Co-Authored-By` line and no AI attribution. Do not push.
- Rulings R671 to R675 (below) are this plan's builder calls. Task 8 writes them to `docs/superpowers/rulings.md`; until then cite them in comments by number. Test names state behaviour, never a ruling number.

## Review Focus

1. **A check of one area after a full scan that found nothing new.** The saved output must equal the one before the check in things, findings, actions, progress and ignored, and in not checked entries as a set. A merge that reorders or drops a part shows as a changed popover with no change on the Mac. Test: Task 2, `TestACheckThatFindsNoChangeLeavesTheSavedScanAsItWas`, one row per area.
2. **An ignore pressed before a check, of a thing in another area.** The check applies no thing marks in the other areas, so the pending ignore must stay, and the thing must stay hidden until the next full scan. Test: Task 6, `aCheckSettlesOnlyTheIgnoresOfItsArea`.
3. **A Docker check while Docker is off.** The image things, their findings and their actions stay as the saved scan had them, the card says "could not check", and nothing reads as fixed. Tests: Task 2, `TestADockerCheckWithDockerOffKeepsTheImageThings`; Task 4, the row "an image that the check could not read" of `checkOutcomeFollowsTheOutputAfterTheCheck`.
4. **An agent that pages through a list while a check runs.** Its cursor must turn stale, not give a mixed page. Test: Task 3, `TestACursorOfTheSavedScanIsStaleAfterACheck`.
5. **"Scan now", the daily summary or a feed event during a check.** None is lost, the safety scan does not move, and the Health reason line keeps the last full scan. Tests: Task 5, `scanNowDuringACheckQueuesAFullScan`, `scanResultDuringACheckWaitsForAFullScan`, `aCheckDoesNotMoveTheSafetyScan`; the rows of `resultStepsFollowTheKindOfScan`.

## Rulings this plan makes (Task 8 writes them)

- **R671 (merge of a check into the saved output; this changes the rule of engine design 12.4, as the code applies it, that only a scan of the whole Mac replaces the saved output, and adds to R42).** Owner decision of 2026-11-16 with builder choices. `flare-engine scan --merge` reads the saved output under the engine lock before it scans. After the scan it writes one merged output in one `SaveOutput`. From the check: the things whose area is the checked area (`things.KindArea`), the findings and the marked findings whose component kind is of that area (`areaOf`), the not checked entries whose kind is of that area, the done things, the notifications and the banner. From the saved output: the things, findings, marked findings and not checked entries of the other areas, and `generated`, `feed_seq`, the feed times and source, `stale`, `missing`, `errors`, `failed_areas` and `storage`, so the header time, the Health tab and its reason line stay those of the last full scan. Made again from the merged parts: the order of the things (`things.Order`), the Docker group (`things.Compose`), `progress` (`things.Count`), `ignored` (`things.IgnoredThings`), `actions` (`actionGroups`), `texts` (`things.Texts(reasonCodes(...))`), and the worktree entries (`dedupeWorktrees`). Findings and marked findings are sorted by key, as `Run` sorts them. The new field `area_scans` (map of area to time) says when each area's part was scanned: a whole-Mac scan sets each area to its `generated`, and a merge sets the checked area to the time of the check; a saved output with no `area_scans` counts each area at its `generated`. A thing of the checked area that the check kept as not checked (`not_checked` set, no active finding of its keys) and that the saved output holds comes from the saved output, with the saved findings and marked findings of its `finding_keys`, so a check that could not read its place changes nothing (spec 2, anti-goals; spec 4, result 4); the check block names it with its reason (R672). Such a thing that the saved output lacks comes from the check, with its reason. Builder choices: a mac check gives the Go toolchain card of `ApplyGoToolchains` with no code components, so it never says that no go.mod needs a toolchain (`codeReadInFull` is false), and a code check gives the go line note of `NameGoDockerfiles` with no Dockerfile names; both come back at the next full scan. Reason: the owner chose one store over a second store for checks; Ignore compares the seen keys with the saved output (R538), and a restart must keep a fixed thing fixed. Cost if wrong: for the time between a check and the next full scan, the saved output mixes two scan times (which `area_scans` names), and a check card of a Go toolchain or a go.mod can say less than the full scan said.
- **R672 (the check scan).** `--merge` needs exactly one area in `--areas`, no `--folders`, and `--notify` or `--keep-state`; else `ErrBadOptions`, exit 64. A missing saved output, one that does not parse, or one of another `schema` gives `ErrNoScan` before any area is scanned, exit 6, and nothing is written. Standard output is the merged output with the block `check` (`area`; `generated`, the time of the check; `errors`, the check's own error lines; `not_checked`, the ID and reason of each thing of the area that the check kept as not checked; `feed_seq`, the seq that the check's sync stored); the saved copy has no `check` block. The exit code is 2 when `check.errors` is not empty, else 0. A merge never counts as a complete scan for the blind alert (`checkBlind` gets `complete` false with `Merge`); other one-area scans keep the rule of R73 as it is. No R189 check of the parent process: `scan --notify` and `scan --keep-state` already change the same stored state with no check, and a merge writes only what the scan saw on this Mac. Cost if wrong: an agent that runs `scan --areas docker --merge --keep-state` by hand changes the saved output by one true area.
- **R673 (the check queue of the app).** `Scheduler.check(area)` runs a one-area scan with the reason `checkAgain` when no scan runs. While a scan runs, the check waits; when that scan ends, a pending full scan runs first and answers every waiting check (a full scan covers each area), else the checks run one at a time, one per area, in the order mac, code, docker, and each answers the checks of its area that wait. A check does not move the safety wait, does not change `lastScanFailed` or the owed retry, and is not tried again after a locked result. "Scan now" during a check asks for a full scan after it (today it is dropped while a scan runs). `scanResult()` during a check asks for a full scan and waits for it, so the daily summary never reads a check. A check runs without `--background`, because the person waits for it. `onScanStart` gets the reasons of the scan; for a check the app runs `ignore.scanStarted()` (R547 needs the start of every scan) but not `presenter.scanStarted()`, so the header never shows "Scanning…" for a check and a failed check cannot leave it there; the card says "Checking…". The sync of a check stores the seq of the manifest, so the 30 minute feed check (R595) would no longer see a newer feed whose shards the check did not need: when `check.feed_seq` is above the `feed_seq` of the merged output (the saved one), the app asks for a full scan with the reason `feed`. A check asks `mayRecord` as every scan does, so it passes `--notify` or `--keep-state` by the gate of R669 and R670. In `FlareApp.onResult`, a check result never saves the reason record of R592, never reaches the blind watch or the event watch, and only `.output` and `.needsUpdate` reach the presenter and the teller; a failed or locked check shows only on its card. Cost if wrong: a check that waits behind a long full scan waits for that scan.
- **R674 (the result of a check).** The app compares the thing as the person saw it at the press with the output after the check: (1) a result that is not `.output` is "could not check"; (2) the check block names the thing ID in `not_checked`: "could not check" with that reason; else the thing by its ID, else the first thing (never the Docker group) that shares a finding key with it (R474); found with `not_checked`, "could not check"; found, then by flaw IDs: none of the old IDs gone is "not fixed", some gone is "partly fixed", and a flaw ID that is new counts as still there; (3) not found, a done row with its ID and a `done_at` after the scan time of the part of the output that showed the thing (`area_scans` of its area, else `generated`) is "fixed", so a full scan that answers a check counts too, and an older done row of a thing that came back does not; (4) else "no longer on the list". The words of the spec, and these builder words: "1 of 1 flaw fixed. 1 is still there:" (singular "flaw" when the count before is 1, "is" when one is still there); not fixed counts the flaws the thing has now, with "The flaw is not fixed yet." for one; "1 image still needs action."; could not check: "another scan is running. Check again in a minute." (locked), "its folder is not there. Connect it or choose it again, then check again." (`folder_not_found`), "Flare cannot read its folder. Allow access, then check again." (`folder_not_readable`), "Flare needs an update." (needs update), and "the check did not finish. Check again later." for any other reason. The red box lists at most 5 flaws, in the order of `flaw_list`, then "and N more". The card that was checked stays the card of the main view with its result, whatever tab, all clear view or tab move the new output gives (R542), until the person presses "Next thing" (fixed, no longer on the list), steps, changes tab or closes the popover: a fixed thing and one no longer on the list show as they were at the press, the others as the output after the check has them. In the detail view a fixed thing replaces "The last scan no longer has this thing". The Docker group card checks its main entry, keeps the group, and adds the count of the group's entries after the check when it is more than 0. Cost if wrong: words.
- **R675 (pending ignores and the agent after a check).** `reconcile` (R547) settles only the entries whose kind is of the checked area (`output.check.area`); entries of the other areas stay as they are, because the check applied no thing marks there. The agent: the cursor stamp of a list from the saved scan is `generated` and each `area_scans` time (R466 as extended), so a cursor made before a check is `stale_cursor` after it; `flare_status` gives `area_scans`. Cost if wrong: an agent page after a check starts again from the first page.

## File map

| File | Task | Responsibility |
|---|---|---|
| `internal/things/things.go`, `internal/things/order.go` (new), tests, `app/Tests/FlareKitTests/Fixtures/thing-areas.json` (new), `internal/finding/output.go`, `internal/engine/merge.go` (new), `internal/engine/merge_test.go` (new) | 1 | The area of a thing, the order of a merged list, the merge |
| `internal/engine/config.go`, `internal/engine/engine.go`, `internal/engine/check_test.go` (new), `internal/engine/thingmarks_test.go`, `cmd/flare-engine/scan.go`, `cmd/flare-engine/scan_test.go` | 2 | The check scan and its flag |
| `internal/agent/page.go`, `internal/agent/tools.go`, tests | 3 | Cursor stamp, `flare_status` |
| `app/Sources/FlareKit/Model/ScanArea.swift` (new), `Model/ScanOutput.swift`, `Present/CheckResult.swift` (new), tests | 4 | Areas, the result of a check, its words |
| `Engine/ScanReason.swift`, `Engine/EngineRunner.swift`, `Engine/Scheduler.swift`, `Engine/ResultSteps.swift` (new), `TestSupport.swift`, tests | 5 | Reason, runner arguments, the check queue |
| `Check/CheckController.swift` (new), `Ignore/PendingIgnores.swift`, `app/Sources/Flare/FlareApp.swift`, tests | 6 | The controller, the ignores, the wiring |
| `Views/NextUpCard.swift`, `Views/CheckViews.swift` (new), `Views/PopoverView.swift`, `Views/DetailView.swift`, `RenderTests.swift` | 7 | The button row and the results |
| `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `AGENTS.md`, `TODO.md`, `docs/design/ui/README.md`, `docs/diagrams/engine.html` | 8 | Docs |

### Task 1: The area of a thing and the merge of one area

Conventions: `tests-sit-beside-the-code.md`, `tests-earn-their-place.md`, `comments-explain-why.md`, `hide-only-on-evidence.md`. Rulings: R671, R568, R577, R474.

**Files:**
- Modify: `internal/things/things.go`, `internal/things/things_test.go`, `internal/finding/output.go`
- Create: `internal/things/order.go`, `internal/things/order_test.go`, `app/Tests/FlareKitTests/Fixtures/thing-areas.json`, `internal/engine/merge.go`, `internal/engine/merge_test.go`

**Interfaces:**
- Produces (package `things`):
  - `func KindArea(kind string) string`: `KindRepo` is `"code"`; `KindImage`, `KindDockerEntry` and `KindDocker` are `"docker"`; every other kind, a kind that a later build adds too, is `"mac"`. It is the area of the scan that checks a thing of that kind, for a thing read back from JSON, which has no `Paths`.
  - `func Order(list []Thing, active []finding.Finding) []Thing`: the order of `Build` (time word, then the urgency of the most urgent active finding of the thing, then ID) for each thing with an active finding among its `FindingKeys`, and each other thing after the things of its time word in its given order, as `Merge` places a kept thing. For a list that `Merge(Build(active), kept)` made, it gives the same list.
- Produces (package `finding`): on `Output`, `AreaScans map[string]time.Time \`json:"area_scans,omitempty"\`` and `Check *CheckInfo \`json:"check,omitempty"\``; `type CheckInfo struct { Area string \`json:"area"\`; Generated time.Time \`json:"generated"\`; Errors []string \`json:"errors"\`; NotChecked map[string]string \`json:"not_checked"\`; FeedSeq int64 \`json:"feed_seq"\` }` (R672; `NotChecked` maps a thing ID to its reason). `SchemaVersion` stays 4: both fields are optional and the app ignores a key it does not know.
- Produces (package `engine`): `func mergeArea(saved, check finding.Output, area string) (finding.Output, error)` (R671). It reads `Things` of both through `things.Flatten`, and `Done` of the check. It sets `AreaScans` and `Check` (`Area`; `Generated`, `Errors` and `FeedSeq` of the check, `Errors` never nil; `NotChecked` from the things of the area that the check kept as not checked).
- Fixture `thing-areas.json`: `{"app": "mac", "macos": "mac", "safari": "mac", "homebrew": "mac", "runtime": "mac", "extension": "mac", "repo": "code", "image": "docker", "docker_entry": "docker", "docker": "docker", "a_later_kind": "mac"}` (the last row is the fallback of a kind that a later build adds). Task 4 reads it in Swift.

- [ ] **Step 1: Write the failing tests.**
  - `things_test.go`: `TestKindAreaAgreesWithThePathsThatBuildGives`, table with a row per component: an app, macOS, Safari, a formula, a runtime, an extension, a lock file package, an image package with a Docker use, an image package with none, a Dockerfile base image. Each row builds one finding, runs `Build`, and asserts that `KindArea(t.Kind)` is the one key of `t.Paths`. `TestTheAppAreaFixtureHoldsTheRuleOfThisEngine`: it reads `../../app/Tests/FlareKitTests/Fixtures/thing-areas.json` and each kind gives its area by `KindArea`, and every `Kind...` thing kind constant of the package is a key.
  - `order_test.go`: `TestOrderGivesTheOrderOfBuild`: rows "built things only" (a shuffled `Build` result comes back as `Build` gave it), "a kept thing goes after the built things of its time word" (equals `Merge(Build(active), kept)`), "a thing whose findings left keeps its place among the kept".
  - `merge_test.go`, with outputs made in the test (`Finding` values with a component kind and a key, their things from `things.Build`), `TestMergeTakesTheCheckedAreaFromTheCheck`, rows:
    - "the things of the other areas come from the saved scan": the saved output has a mac thing without `not_checked`; the check (area `docker`) holds the same thing with `not_checked` `scan_incomplete`; the merged thing has no `not_checked`.
    - "a thing of the checked area that the check lacks leaves": the merged things lack it, and `done` is the check's.
    - "a thing of the checked area that the check could not check stays as saved": the check holds an image entry with `not_checked` `docker_not_running` and none of its findings; the merged output has the saved entry with no `not_checked`, its saved findings and its action, and `check.not_checked` maps its ID to `docker_not_running`.
    - "a not checked thing that the saved scan lacks comes from the check" with its reason.
    - "findings, marked findings and not checked entries split by area": a `KindPackage` worktree entry of the Docker scan and the same entry of the saved code area give one entry.
    - "progress, actions, ignored and texts come from the merged parts": the progress counts a saved mac Today thing and a check docker Today thing; `actions` holds an action of each.
    - "the scan state comes from the saved scan": `generated`, `feed_seq`, `errors`, `failed_areas`, `stale` and `storage` equal the saved ones; `notifications` and `banner` equal the check's.
    - "area_scans": with none saved, the two other areas are the saved `generated` and the checked area is the check's; with some saved, only the checked area changes.
    - "the Docker group is made again": a saved group with two entries and a check that holds one gives a group with one entry; a check with none gives no group thing.
- [ ] **Step 2: Run** `go test ./internal/things/ ./internal/engine/ -run 'KindArea|AreaFixture|Order|Merge'`. Expected: FAIL (undefined names).
- [ ] **Step 3: Implement** `KindArea` beside `areaOf` in `things.go`, `Order` in `order.go`, the two `Output` fields, and `mergeArea` in `merge.go`. Write the fixture.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the files above: "Merge the things of one checked area into a saved scan".

### Task 2: The check scan

Conventions: `hide-only-on-evidence.md`, `doubt-means-not-sure.md`, `tests-check-meaning-not-words.md`, `unit-tests-do-not-sleep.md`, `comments-explain-why.md`. Rulings: R671, R672, R42, R73, R189, R538, R573, R664, R670.

**Files:**
- Modify: `internal/engine/config.go`, `internal/engine/engine.go`, `internal/engine/thingmarks_test.go`, `cmd/flare-engine/scan.go`, `cmd/flare-engine/scan_test.go`
- Create: `internal/engine/check_test.go`

**Interfaces:**
- Consumes: `mergeArea`, `finding.CheckInfo`, `Output.AreaScans` (Task 1); `ErrNoScan` (`internal/engine/summary.go`).
- Produces: `Options.Merge bool` (doc comment: R671, R672); `checkOptions` refuses `Merge` with other than one area, with `Folders` set, or with `NoNotifyState && !KeepState` (`ErrBadOptions`). `Run` with `Merge` reads and parses the saved output right after it opens the database (`ErrNoScan` for none, a parse error, or another `Schema`), returns the merged output and saves it in place of `saveOutput`; with `wholeMac` it sets `AreaScans` of each area to `Generated`. `checkBlind` gets `complete` false when `Merge` is set. `scan --merge` (help: "merge this one area into the saved scan; needs one area and --notify or --keep-state (the app's Check again)"); `ErrNoScan` is exit 6 (`exitNoScan`); with `--merge` the exit code reads `out.Check.Errors`.

- [ ] **Step 1: Write the failing tests** in `check_test.go`, with `groupMac(t)` of `docker_test.go` (a fake Docker, a code folder and the test feed) and a whole-Mac `--notify` scan first:
  - `TestACheckThatFindsNoChangeLeavesTheSavedScanAsItWas`, rows `mac`, `code`, `docker`: after `Run` with `Areas: []string{area}`, `Merge`, `KeepState`, the saved output (`db.LastOutput()`) equals the one before in `things`, `findings`, `marked`, `actions`, `progress`, `ignored`, `texts` and `generated`, and in `not_checked` sorted; `area_scans` of the area is the check's time.
  - `TestACheckOfAFixedImageMakesItDone`: the fake Docker drops the image of one entry; after a docker check the entry is in `done` of the returned and the saved output, the progress counts it, and a code thing of the saved output is still there with no `not_checked`.
  - `TestADockerCheckWithDockerOffKeepsTheImageThings`: with `Options.Docker` set to `dockerStopped`, the saved output after equals the one before in `things`, `findings` and `actions`, `done` has no image entry, and the returned `check.not_checked` names each image entry with `docker_not_running`.
  - `TestOnlyACheckOfTheAppChangesTheSavedScan`, rows: "a one-area scan with no merge", "a merge with folders is a bad option", "a merge with two areas is a bad option", "a dry merge is a bad option" (no `KeepState`, `NoNotifyState` true): the saved output has the same bytes after, and the three bad rows give `errors.Is(err, ErrBadOptions)`.
  - `TestACheckWithNoSavedScanScansNothing`: a docker check on a fresh data folder gives `ErrNoScan`, the fake Docker was never connected (the count is the rule here), and no saved output exists after.
  - `TestACheckDoesNotCountAsACompleteScan`: with `Now` fixed, `AlertState().LastComplete` stays the time of the whole scan after a mac check at a later time.
  - `TestAMacCheckNeverSaysThatNoGoModNeedsAToolchain`: a Go toolchain folder of `runtimes.ToolchainFolder(home)` and no go.mod in the code folder; the whole scan gives the "no go.mod" step of `ApplyGoToolchains`, and after a mac check the toolchain action does not give it.
  - `TestACodeCheckKeepsTheStoredDockerFiles`: `db.DockerFiles()` is the same before and after a code check.
  - In `thingmarks_test.go`, `TestIgnoreAfterACheckComparesTheKeysOfTheCheck`: a repo with one flaw; a whole scan; a second flaw is added to its lock file; a code check; `IgnoreThing` with the keys of the check's thing writes the marks, and with only the old keys gives `ErrThingChanged`.
  - In `scan_test.go`, `TestScanMergeExitCodes`, rows: "merge with two areas is 64", "merge with no notify and no keep state is 64", "merge with no saved scan is 6", "a merge prints the merged scan with its check block" (exit 0; the JSON decodes with `check.area` equal to the area and `check.feed_seq` equal to the synced seq; the saved copy has no `check` key).
- [ ] **Step 2: Run** `go test ./internal/engine/ ./cmd/flare-engine/ -run 'Check|Merge|IgnoreAfterACheck'`. Expected: FAIL (`Merge` undefined).
- [ ] **Step 3: Implement.** The merge reads `list`, `done`, `active`, `marked` and the not checked list through the check's own `finding.Output`, so `Run` builds the check's output as today and calls `mergeArea` once before the save. Replace the comment above `if wholeMac` with the rule of R671.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the files above: "Let a scan of one area merge into the saved scan".

### Task 3: The agent sees when each area was scanned

Conventions: `inventory-stays-on-the-mac.md`, `tests-check-meaning-not-words.md`. Rulings: R675, R466, R467, R476.

**Files:**
- Modify: `internal/agent/page.go`, `internal/agent/tools.go`, `internal/agent/page_test.go`, `internal/agent/tools_test.go`

**Interfaces:**
- Consumes: `Output.AreaScans` (Task 1).
- Produces: `func scanStamp(out finding.Output) string` in place of `scanStamp(scan time.Time)`: `generated` in RFC 3339 with nanoseconds, then each area of `area_scans` in sorted order as `|<area>=<time>`. Every caller passes `out`. `statusOf` adds `"area_scans"` when the saved output has it, and the output schema of `flare_status` names it.

- [ ] **Step 1: Write the failing tests:** `TestACursorOfTheSavedScanIsStaleAfterACheck` in `page_test.go` (save an output, take the next cursor of `flare_updates`, save the same output with one `area_scans` time later and the same `generated`: the cursor gives `stale_cursor`); a row "area_scans of a merged scan" in the existing `flare_status` test of `tools_test.go` (the answer holds the map; an output with none gives no key).
- [ ] **Step 2: Run** `go test ./internal/agent/ -run 'Stale|Status'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the four files: "Tell the agent when each area of the saved scan was scanned".

### Task 4: The area of a thing and the result of a check in the app

Conventions: `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `hide-only-on-evidence.md`, `comments-explain-why.md`. Rulings: R674, R474, R568.

**Files:**
- Modify: `app/Sources/FlareKit/Model/ScanOutput.swift`, `app/Tests/FlareKitTests/ScanOutputTests.swift`
- Create: `app/Sources/FlareKit/Model/ScanArea.swift`, `app/Sources/FlareKit/Present/CheckResult.swift`, `app/Tests/FlareKitTests/CheckResultTests.swift`

**Interfaces:**
- Produces:
  - `public enum ScanArea: String, Sendable, CaseIterable { case mac, code, docker }` with `static func of(kind: String) -> ScanArea` (the rule of `things.KindArea`).
  - `ScanOutput`: `public let done: [DoneThing]` (decode if present, else `[]`) with `public struct DoneThing: Decodable, Sendable, Equatable { id, name, place, kind, when: String; doneAt: Date ("done_at") }`, `public let areaScans: [String: Date]` (from `area_scans`, else `[:]`), and `public let check: CheckBlock?` with `public struct CheckBlock: Decodable, Sendable { public let area: ScanArea?; public let notChecked: [String: String]; public let feedSeq: Int64 }` (nil when the block is missing; `area` nil when unknown). `ScanOutput` also decodes `feed_seq` as `feedSeq: Int64` when it does not yet. `func partTime(of kind: String) -> Date`: `areaScans` of `ScanArea.of(kind:)`, else `generated`.
  - `public enum CouldNotCheck: Equatable, Sendable { case dockerOff, folderGone, folderUnreadable, busy, needsUpdate, other }`.
  - `public enum CheckOutcome: Equatable, Sendable { case fixed; case partly(fixed: Int, of: Int, still: [Flaw.ID]); case notFixed(count: Int); case couldNotCheck(CouldNotCheck); case leftList }`.
  - `public func checkOutcome(before: Thing, shownAt: Date, result: ScanResult) -> (outcome: CheckOutcome, shownID: Thing.ID?)`: R674. `shownAt` is `partTime(of: before.kind)` of the output that showed the thing. `shownID` is the ID of the thing after the check when it is still in the list (a new ID by shared key), else nil.
  - `public enum CheckWords` with `static func checking(_ name: String) -> String`, `fixed(_ name:)`, `partly(fixed:of:still:)`, `notFixed(count:)`, `couldNotCheck(_:)`, `leftList(_ name:)`, `imagesLeft(_ count: Int) -> String?` (nil for 0), `more(_ count: Int)`, and `static let nextThing = "Next thing"`. All words of the spec and of R674 are here and nowhere else (spec 4).
- [ ] **Step 1: Write the failing tests** in `CheckResultTests.swift` (outputs from JSON strings, as `AlertContentTests` builds them):
  - `scanAreaFollowsTheAreaOfEachKind`: reads `Fixtures/thing-areas.json`; each kind gives its area.
  - `checkOutcomeFollowsTheOutputAfterTheCheck`, rows: "the same flaws are not fixed" (`.notFixed(count: 5)`), "two of five gone is partly fixed" (`.partly(fixed: 2, of: 5, still: [3 IDs in flaw_list order])`), "a new flaw counts as still there" (before 2, after 1 old and 1 new: `.partly(fixed: 1, of: 2, still: [old, new])`), "a done row after the shown scan is fixed", "a done row from before the shown scan is not fixed" (`.leftList`), "a full scan that started before the press but after the shown scan made it done" (`.fixed`), "the check block names the thing as not checked" (`.couldNotCheck(.dockerOff)` while the thing is still listed as saved), "gone with no done row is no longer on the list", "a new ID that shares a key is the same thing" (`shownID` is the new ID), "an image that the check could not read" (`not_checked` `docker_not_running`: `.couldNotCheck(.dockerOff)`), "a locked result" (`.busy`), "a failed result" (`.other`), "a result that needs an update".
  - `checkWordsSayWhatTheSpecSays`: the exact spec strings (`fixed("Arc")`, `partly(fixed: 3, of: 5, still: 2)`, `notFixed(count: 5)`, `couldNotCheck(.dockerOff)`, `leftList("Arc")`, `imagesLeft(4)`, `checking("Arc")`) and the builder singulars of R674.
  - In `ScanOutputTests.swift`, `aCheckOutputGivesItsAreaAndTheDoneThings`: a JSON with `check`, `area_scans` and `done` decodes them; one with none decodes to `[]`, `[:]` and nil.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'CheckResultTests|ScanOutputTests')`. Expected: FAIL (compile errors).
- [ ] **Step 3: Implement.** `partly` and `notFixed` compare the IDs of `flaw_list`; "still" is the `flaw_list` of the thing after, in its order.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the files above: "Work out the result of a check from the scan after it".

### Task 5: The check queue

Conventions: `unit-tests-do-not-sleep.md`, `tests-earn-their-place.md`, `one-change-at-a-time.md`, `comments-explain-why.md`. Rulings: R673, R590, R591, R592, R593, R669, R670.

**Files:**
- Modify: `app/Sources/FlareKit/Engine/ScanReason.swift`, `Engine/EngineRunner.swift`, `Engine/Scheduler.swift`, `app/Tests/FlareKitTests/TestSupport.swift`, `SchedulerTests.swift`, `EngineRunnerTests.swift`, `app/Tests/FlareKitTests/Fixtures/fake-engine.sh` (only if the argument test needs it)
- Create: `app/Sources/FlareKit/Engine/ResultSteps.swift`

**Interfaces:**
- Consumes: `ScanArea` (Task 4).
- Produces:
  - `ScanReason.checkAgain`, last case, words "Check again".
  - `ScanRunning`: the requirement becomes `func scan(record: Bool, area: ScanArea?) async -> ScanResult`, with an extension `func scan(record: Bool) async -> ScanResult { await scan(record: record, area: nil) }`. `EngineRunner` with an area runs `["scan", "--format", "json", "--areas", area.rawValue, "--merge"]` plus `--notify` or `--keep-state` (no `--background`, R673). `ScriptedRunner` keeps the area of each scan (`areas: [ScanArea?]`).
  - `@MainActor public protocol CheckRequesting: AnyObject { func check(_ area: ScanArea) async -> ScanResult }`, which `Scheduler` adopts.
  - `Scheduler.check(_:)` (R673). `onResult` gets the reasons `[.checkAgain]` for a check run. `onScanStart` becomes `(Set<ScanReason>) -> Void`, called with the reasons of each run.
  - `public struct ResultSteps: Equatable { public var saveReasons, present, tellBlind, reloadWatch, askFeedScan: Bool }` with `public static func of(_ result: ScanResult, reasons: Set<ScanReason>) -> ResultSteps` and `public static func showsScanning(_ reasons: Set<ScanReason>) -> Bool` (R673; `present` means `presenter.apply` and `teller.scanFinished`; for a full scan the first four are true, as `FlareApp.onResult` does today; `askFeedScan` is true only for a check output whose `check.feedSeq` is above its `feedSeq`).
- [ ] **Step 1: Write the failing tests** in `SchedulerTests.swift` with `ScriptedRunner`, `Gate` and `TestClock`:
  - `aCheckRunsOneAreaWithItsOwnReason`: the runner sees area `.docker`, and `onResult` gets `[.checkAgain]`.
  - `aCheckWaitsForTheRunningScanAndThenRuns`: areas seen are `[nil, .code]`; the check's caller gets the second result.
  - `aPendingFullScanAnswersACheck`: a full scan runs, `request(.feed)`, then `check(.mac)`: areas seen are `[nil, nil]`, and the check gets the second result.
  - `twoChecksOfOneAreaShareOneRun`.
  - `aCheckDoesNotMoveTheSafetyScan`: launch at 0, a check at 10 hours, the daily scan still starts at 24 hours.
  - `aLockedCheckIsNotTriedAgainAndDoesNotCountAsAFailure`: `retryPending` false, `lastScanFailed` false.
  - `scanNowDuringACheckQueuesAFullScan` and `scanResultDuringACheckWaitsForAFullScan`.
  - In `EngineRunnerTests.swift`, `aCheckPassesItsAreaAndMerge`: the arguments end with `--areas`, `docker`, `--merge`, `--keep-state`, and hold no `--background`.
  - In a new `@Test` of `SchedulerTests.swift`, `resultStepsFollowTheKindOfScan`, rows: "a full scan with output does the four steps of today", "a check with output only presents", "a failed check does none", "a check that needs an update only presents", "a check that synced a newer feed asks for a full scan"; and `showsScanning` is false for `[.checkAgain]` and true for every other set.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'SchedulerTests|EngineRunnerTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.** Keep the check waiters by area beside `waiters`; `perform` takes whether the run is a check and skips `waitDaily` and the retry switch for it.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS, with the old scheduler tests unchanged except for the new `ScriptedRunner` requirement.
- [ ] **Step 5: Commit** the files above: "Queue a check of one area beside the full scans".

### Task 6: The check controller and the pending ignores

Conventions: `hide-only-on-evidence.md`, `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R674, R675, R547, R571, R591.

**Files:**
- Modify: `app/Sources/FlareKit/Ignore/PendingIgnores.swift`, `app/Sources/Flare/FlareApp.swift`, `app/Tests/FlareKitTests/IgnoreTests.swift`
- Create: `app/Sources/FlareKit/Check/CheckController.swift`, `app/Tests/FlareKitTests/CheckControllerTests.swift`

**Interfaces:**
- Consumes: `CheckRequesting`, `ResultSteps` (Task 5); `checkOutcome`, `CheckOutcome`, `ScanArea` (Task 4).
- Produces:
  - `public enum CheckState: Equatable { case checking(name: String); case done(CheckOutcome, name: String, imagesLeft: Int?) }`.
  - `public struct HeldCard { public let id: Thing.ID; public let snapshot: Thing; public let outcome: CheckOutcome }` (`id` is `shownID` when the thing is still listed, else the ID at the press).
  - `public func mainCard(held: HeldCard?, stepperCurrent: Thing.ID?, thing: (Thing.ID) -> Thing?) -> (thing: Thing, outcome: CheckOutcome?)?` in `Check/CheckController.swift`: the held card first (the thing of its `id` in the new output, else its snapshot; for `.fixed` and `.leftList` always the snapshot), else the stepper's thing with no outcome. `PopoverView` shows its result in the `.things` state and in the `.allClear` state above `AllClearView`, and in place of the empty tab block (R674).
  - `@MainActor public final class CheckController: ObservableObject`, `init(checker: any CheckRequesting, now: @escaping () -> Date = Date.init)`; `@Published public private(set) var held: HeldCard?`; `func state(for id: Thing.ID) -> CheckState?`; `func check(_ thing: Thing, shownAt: Date, tab: UrgencyTab?, group: ShownDockerGroup?, after: @escaping () -> ShownDockerGroup?) async` (with a group, the check follows `group.main`, keys its state by `things.GroupID` (`"docker"`), and `imagesLeft` is the entry count of `after()`); `func dismissHeld()`; `func clear()` (the popover closed). A second press on a thing that is checking does nothing. Every result of a check from a card (a `tab`) sets `held`; for a group check only when the group is gone after it (`after()` is nil), because the group card then shows its next entry (spec 4).
  - `reconcile(_:with:scanStartedAt:)`: when `output.checkArea` is set, an entry whose `ScanArea.of(kind:)` is another area is kept as it is (R675).
  - `FlareApp`: one `CheckController` on the scheduler; `onResult` reads `ResultSteps.of(result, reasons:)` and calls `scheduler.request(.feed)` when `askFeedScan`; `onScanStart` runs `ignore.scanStarted()` always and `presenter.scanStarted()` only when `showsScanning`.
- [ ] **Step 1: Write the failing tests:**
  - `CheckControllerTests.swift`, with a fake `CheckRequesting` that a `Gate` holds: `aCheckShowsCheckingUntilItsResult`; `aFixedCardIsHeldUntilNextThing` (`held` holds the thing at the press; `dismissHeld()` clears it); `aPartlyFixedResultIsShownOnTheThingAfterTheCheck` (by `shownID`); `aGroupCheckFollowsItsMainEntryAndCountsTheEntriesLeft` (`imagesLeft` 4); `aSecondPressWhileCheckingDoesNothing` (the fake sees one call); `mainCardKeepsTheCheckedCard`, rows: "no held card gives the stepper's thing", "a fixed card gives its snapshot", "a partly fixed card gives the thing after the check", "a held card wins over another stepper thing", "a held card with no stepper thing (all clear or an empty tab) still shows".
  - `IgnoreTests.swift`: `aCheckSettlesOnlyTheIgnoresOfItsArea`: a `written(at:)` entry of kind `app` and one of kind `docker_entry`, both before the scan start; an output with `check.area` `docker` that still lists both: the `app` entry stays, the `docker_entry` entry goes.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'CheckControllerTests|IgnoreTests')`. Expected: FAIL.
- [ ] **Step 3: Implement**, and wire `FlareApp` (the controller is made with the scheduler and given to `PopoverView` in Task 7; until then keep it in `AppModel`).
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the files above: "Hold the result of each check and keep the ignores of other areas".

### Task 7: The button row and the results on screen

Conventions: `comments-explain-why.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`. Rulings: R674, R571, R666, R550.

**Files:**
- Modify: `app/Sources/FlareKit/Views/NextUpCard.swift`, `Views/PopoverView.swift`, `Views/DetailView.swift`, `app/Sources/Flare/FlareApp.swift`, `app/Tests/FlareKitTests/RenderTests.swift`, comments that name "View finding" in `Present/CardSteps.swift`
- Create: `app/Sources/FlareKit/Views/CheckViews.swift`

**Interfaces:**
- Consumes: `CheckController`, `CheckState`, `HeldCard` (Task 6); `CheckWords` (Task 4).
- Produces:
  - `CardButtons(thing:open:ignore:checkAgain:checking:)`: "Details" (accent, `.help("View finding")`), then the `eye.slash` icon button when `ignore` is set and `showsIgnore(thing)` (`.help("Ignore")`, `.accessibilityLabel("Ignore")`), then the `arrow.clockwise` icon button (`.help("Check again")`, `.accessibilityLabel("Check again")`, disabled and turning while `checking`), then the spacer and "Copy prompt" as now. The icon buttons have the size and soft fill of the old Ignore button (builder).
  - `NextUpCard` gets `check: CheckState?`, `checkAgain: (() -> Void)?` and `nextThing: (() -> Void)?`. The result sits between the reason line and the step lines: `CheckingLine`, `FixedLine` (green, with "Next thing" when `nextThing` is set, and `imagesLeft` under it), `StillThereBox` (red, at most 5 flaws: ID, level word as `FlawListView` shows it, "Exploited" when it is, then `CheckWords.more`), `CheckNoteLine` (grey: could not check, no longer on the list). All in `CheckViews.swift`.
  - `PopoverView(..., checks: CheckController? = nil)`: the card comes from `mainCard` (Task 6); "Next thing", stepping, a tab change and opening a list call `dismissHeld()`; `onDisappear` of the popover calls `clear()`. The detail view and the `gone` view get the state of their ID.
  - `DetailView` gets `checkAgain: (() -> Void)? = nil, check: CheckState? = nil`: the `arrow.clockwise` button sits at the right end of the row of the open button and "Release notes" (the row shows when only the check button is in it), and the result sits under that row, before the repo buttons (builder). The `gone` view shows `FixedLine` or `CheckNoteLine` in place of "The last scan no longer has this thing" when the state of its ID is fixed or left.
- [ ] **Step 1: Write the failing render tests** in `RenderTests.swift` (they draw PNG files, as the others do): `theCardDrawsItsButtonRow` (a repo card, and the Docker group card with no Ignore); `theCardDrawsEachCheckResult` (checking, fixed with "Next thing", partly fixed with 7 flaws so "and 2 more" shows, not fixed, could not check with Docker off, no longer on the list, and the group card fixed with "4 images still need action."); `theDetailViewDrawsItsCheckButtonAndResult` (partly fixed, and the gone view with fixed). They fail first because the new parameters do not exist (`prove-each-new-test.md`).
- [ ] **Step 2: Run** `(cd app && swift test --filter RenderTests)`. Expected: FAIL (compile errors).
- [ ] **Step 3: Implement**, give the controller to `PopoverView` in `FlareApp`, and change the comments that name "View finding".
- [ ] **Step 4: Run** the tests, look at the PNG files of the new renders, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the files above: "Add Check again to the card and the detail view".

### Task 8: Docs

Conventions: `docs-in-simple-english.md`. Rulings: R671 to R675.

**Files:**
- Modify: `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `AGENTS.md`, `TODO.md`, `docs/design/ui/README.md`, `docs/diagrams/engine.html`

- [ ] **Step 1: Rulings.** Add the section "Check again (2026-11-16)" after "Progress while notifications are off", with R671 to R675 as written in this plan and what the build changed. R671 says, in those words, that it changes the rule of engine design 12.4 that only a scan of the whole Mac replaces the saved output, and that the owner chose it on 2026-11-16.
- [ ] **Step 2: QA.** Add "## 4ad. Check again, please verify" after 4ac, from spec 8: (1) fix a thing (for example `docker pull` of an image of the group, or an update of a repo package), press Check again on the card, see "Fixed", the progress line count it, and "Next thing"; (2) check a thing that is not fixed: the red box names the flaws; (3) check a Docker thing with Docker off: "Flare could not check this: Docker is not running. Start Docker, then check again." and nothing changes; (4) quit and start Flare: the fixed thing stays fixed; (5) Ignore a thing right after a check of it: no exit 7 error note; (6) the tooltips and VoiceOver labels of the row; (7) the time of a check of the code area on your Mac (spec 7): tell the agent when it is much longer than a few seconds. Add "and the check again check in section 4ad" to the `docs/QA.md` bullet of `AGENTS.md`.
- [ ] **Step 3: Repo map and status.** In `AGENTS.md`: `cmd/flare-engine/` (`scan --merge`, exit 6), `internal/engine/` (`merge.go`, `mergeArea`, `Options.Merge`, a whole-Mac scan or a merge writes the saved output, `checkBlind` only for every area), `internal/finding/` (`area_scans`, `check`), `internal/things/` (`KindArea`, `Order`), `internal/agent/` (the stamp of R675, `area_scans` in `flare_status`), `app/` (`ScanArea`, `CheckResult`, `CheckController`, `ResultSteps`, the check queue of the scheduler, the button row "Details", Ignore and Check again; remove "View finding" as the card's button word). `docs/DECISIONS.md`: the update line and the decision of 2026-11-16 (owner). `TODO.md`: the build state. `docs/design/ui/README.md`: one line on the new row (owner, 2026-11-16). `docs/diagrams/engine.html`: the saved output takes a merge of one checked area.
- [ ] **Step 4: Run** `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, then the other two verification commands. Expected: PASS. Search the docs for "only a scan of the whole Mac" and "View finding" and fix each claim that is no longer true (dated records under `docs/superpowers/` and the old QA sections stay).
- [ ] **Step 5: Commit** the docs: "Write down the rulings and the owner's check of Check again".
