# Popover Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the popover shows the things by urgency in three tabs (Urgent, High, Low) with one card, a short "Then" list and a whole list, and one click on Ignore hides a thing, with Undo, across version changes, until a new flaw or a more urgent flaw brings it back.

**Architecture:** the engine gets thing marks: one row per (thing ID, flaw ID) in a new table `thing_marks`, applied in `engine.applyMarks` before the things are built, so the scan, the summary and the notifications all honour them. `flare-engine mark --app --thing <id> [--remove]` writes and removes them under the R189 check, and the scan output lists the ignored things. The app keeps a small list of pending ignores on disk, hides those things at once, writes the marks and retries after a locked engine; the presenter splits the things into tabs, and new views draw the tab bar, the card, "Then", the whole list and the Undo note, with app icons from an injected icon source.

**Tech Stack:** Go (SQLite through `internal/edb`), Swift 6.1 and SwiftUI (macOS 15 and later), Swift Testing, `NSWorkspace` for the icons.

**Spec:** `docs/superpowers/specs/2026-11-10-popover-redesign-design.md` (approved by the owner on 2026-11-10). It is the authority; read it with this plan. Also read board D in `docs/design/ui/README.md`, `docs/superpowers/specs/2026-11-05-app-stages-design.md` and rulings R151, R189, R236, R458, R474 and R533 in `docs/superpowers/rulings.md`.

## Global Constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. This plan touches: `comments-explain-why.md`, `tests-sit-beside-the-code.md`, `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `prove-each-new-test.md`, `unit-tests-do-not-sleep.md`, `hide-only-on-evidence.md`, `doubt-means-not-sure.md`, `inventory-stays-on-the-mac.md`, `one-change-at-a-time.md`, `docs-in-simple-english.md`.
- An ignore never hides a new flaw (spec 2, anti-goals). A marked flaw that becomes more urgent comes back (`finding.MoreUrgent`, as every mark does). Doubt shows the thing: facts that cannot be read, or a mark that cannot follow a thing, show the thing again.
- The main view never shows vulnerability IDs, the tier names `notify`, `top`, `list`, `hidden`, or the words "KEV" or "CVE".
- The app reads icons only from this Mac (`NSWorkspace`). It downloads nothing, sends nothing and runs no fix command.
- The popover stays 360 points wide (`popoverWidth`) and takes every color from `app/Sources/FlareKit/Views/Theme.swift`.
- The detail view, the flaw list, the repo plan view, the Settings window and the notifications do not change (spec 2, non-goals), except the kind glyph of Homebrew (R546).
- Exact words (spec 3 to 6): tabs "Urgent", "High", "Low"; card label "Do this first" (first thing of Urgent), else the tab name; buttons "View finding" and "Ignore"; "‹ Previous", "1 of 9", "Next ›"; heading "Then"; links "N more after these ›" and "See the whole list ›"; empty Urgent block "Nothing urgent left." with the line "Fixed, or ignored by you."; "Ignored · N ›"; all clear with ignored things "Nothing to fix"; note "<name> ignored" with "Undo"; "Show again"; "by your agent"; progress "N of M fixed" and "· K ignored"; VoiceOver "Flare, 4 urgent things" and "Flare, 1 urgent thing"; mark reason "Ignored in the Flare app on <date>".
- Short effort words (rows) by effort code: `relaunch` "1 min", `update` "A few min", `restart` "20 min", `one_command` "1 command", `code_change` "Code change", `rebuild` "Rebuild", `no_fix` "No fix yet", `app_store` "App Store", `download` "Download", `check_update` "Check", `check_advisory` "Advisory". An unknown code shows the engine's full words. The card keeps the full words.
- Sign words (rows): `exploited` no words (bolt alone), `malicious` "Malicious", `reachable` "Internet", `critical` "Critical", `out_of_support` "No support", `security_fix` "Fix", a thing with `not_sure` "Not sure" in place of its reason sign.
- Final values at the end of the plan: engine `cacheVersion` 25 (R541), `edb.schemaVersion` 6, output `schema` 3, the app's `knownSchema` 3. The output change is additive: one new field `ignored`.
- No test uses the network or the real Mac's apps. Clocks and sleeps are injected. The render tests use a fixed icon source.
- Landmines (`AGENTS.md`): never run the installed app, `make install`, `make notarize`, the pipeline (`make feed`, `flare-pipeline run`), Docker services, the feed workflow, `wrangler` or any request to the owner's bucket or domain. Never run `flare-engine mark`, `tomorrow`, `scan --notify` or `summary --record` against the owner's real engine database: every engine command in a task uses a `--data` folder under `t.TempDir()` or the scratchpad. The owner's live check is `docs/QA.md` section 4o (Task 12).
- Verification before each commit, all three: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`.
- Each task is one commit on `main` unless the task says otherwise: `git add <exact files>`, a plain English message, no `Co-Authored-By` line and no AI attribution. Do not push; the controller decides.
- Rulings R534 to R552 (below) are this plan's builder calls. R531 stays unused. Task 12 writes them to `docs/superpowers/rulings.md`; until then cite them in code comments by number.

## Review Focus

1. **Ignore while a scan holds the lock, then quit Flare before the scan ends.** At the next launch the saved scan still lists the thing, and the thing must stay hidden; the marks are written after the first scan of that launch ends, and no extra scan starts. Test: Task 7, `aLockedIgnoreSurvivesARelaunchAndIsWrittenAfterTheNextScan`.
2. **A thing whose ID changes in the scan after the ignore** (a repo that gets a group, R458). It must stay ignored, and a dry scan must show the same result without storing the move. Test: Task 3, `TestAnIgnoreFollowsItsThingToANewID`.
3. **Show again on a thing that only the agent's key marks hide.** From the app it shows again; from a terminal without `--app` the agent's marks stay (spec 4.4). Test: Task 2, `TestUnignoreRemovesTheAgentsMarksOnlyWhenAsked`, and Task 5, row "remove from the app also removes the agent's marks".
4. **The shown tab empties on a new result** (the person chose High and fixed every High thing). The tab stays, shows its empty block with the link to the next tab, and switches only when a more urgent tab gets a new thing. Test: Task 9, row "the chosen tab empties and stays" of `theShownTabFollowsTheRuleOfR542`.
5. **An ignored thing that came back with a new flaw while the app still holds its pending entry.** The pending entry must not hide it. Test: Task 7, row "written, and a scan that started after the write lists it as active" of `reconcileDropsAnEntryOnlyOnEvidence`.

## Rulings this plan makes (Task 12 writes them)

- **R534.** Thing marks have their own table, `thing_marks` (`thing_id`, `flaw_id`, `place`, `reason`, `date`, `tier`, `facts`, `keys`; primary key `thing_id, flaw_id, place`), made by `CREATE TABLE IF NOT EXISTS` with no new schema version, as `app_guides` (R509). Only the owner makes them (the app, or a terminal with a typed yes), so the table has no `who`. An older engine ignores the table: the ignored things show again while it runs. Cost if wrong: the owner sees ignored things under an older build.
- **R535.** The flaw ID of a thing mark is `finding.VulnID`, the last part of the finding key. Its place is the lock file of a code package, the `<repo>:<lock file>` part of the key (`locationOf` in `internal/finding/key.go`, used when `Dep.LockFile` is set), and empty for every other kind. A scan hides a finding when `things.ID(f.Component)`, `f.VulnID` and its place match a row, whatever the version. The row keeps the tier and facts of the most urgent finding of that flaw and place in the thing at the time of the ignore (`things.MoreUrgent`), and each finding of that flaw is compared with them. The same flaw in a lock file that the ignore did not see brings the thing back **(owner, 2026-11-10, "bring it back")**: a new lock file is a new place where the flaw can do harm. A version change in the same lock file stays hidden. An OS release finding has the release as its ID, so a new macOS release is a new flaw and brings macOS back. Cost if wrong: a lock file that moves inside the repo brings the repo back once.
- **R536.** A thing mark is not a harness review (this changes engine design 6.3, "a mark is also a reviewed answer for the harness", for thing marks only): the harness reads `marks` and never `thing_marks`. A thing mark has no cleanup: it stays until Show again, as a pattern mark does. Cost if wrong: an ignored finding still counts as a difference in layer 3, and rows of removed apps stay in the database.
- **R537.** An ignore follows its thing to a new thing ID by the rule of R474. Each row keeps `keys`, the finding keys that it hid in the last recording scan that hid one (the ignore sets the first keys). In a scan, a thing ID with rows and no finding is an orphan; a thing ID with findings, no rows of its own and every finding key among the keys of one orphan takes copies of that orphan's rows. A recording scan stores the copies, deletes the orphan's rows and refreshes `keys`, in one transaction; a dry scan applies the copies in memory only. Cost if wrong: a version change and an ID change in the same scan lose the ignore, and the thing shows again (the safe side).
- **R538.** `flare-engine mark` takes `--thing <id>` in place of `--key`. `--app` is allowed only with `--thing`; with `--app` the R189 check (`fromApp`) runs right after the flag parse, before any other check, so every `--app` from a shell exits 5. Without `--app`, `--thing` asks for the typed yes as `--key` does. `--reason` is required to mark; the app sends "Ignored in the Flare app on 2026-11-10" (the local date as `yyyy-MM-dd`, so the words do not depend on the language of the Mac). `--thing --remove` deletes the thing's rows and the owner's irrelevant key marks on the finding keys of the thing (in `things` and in `marked` of the saved scan), and with `--app` also the agent's (this changes engine design 12.5: the app may remove the agent's marks). A remove with nothing to remove exits 0, because the state is the one asked for. Cost if wrong: a terminal Show again leaves an agent mark.
- **R539.** `IgnoreThing` never returns `ErrWouldReplaceReview`: thing marks sit in their own table and replace no review. The CLI keeps exit 64 for it on `--key`. The app shows any failed command (exit 64, 1 or another) as a short note and hides nothing. Cost if wrong: none known.
- **R540.** The output field `ignored` lists, in the order of `things.Build`, each thing of the marked findings (not hidden) that has no thing in `things`: `id`, `place`, `kind`, `name`, `location`, `when`, `ignored_at` (the newest `Mark.Date` of its findings) and `by_agent` (true when a finding shows an agent mark). Key marks of the agent and the owner count, so a thing that the agent marked whole is in it too. A thing that came back with a new flaw is in `things` and not in `ignored`. Cost if wrong: a thing that a pattern mark hides is listed as ignored and Show again cannot bring it back.
- **R541.** `cacheVersion` goes from 24 to 25, as the brief asks for an output change. The version also stamps the stored things (R471), so the first recording scan after the update records no done rows, and every input and image is read again. Cost if wrong: one slow scan and one scan with no progress.
- **R542.** Tabs: `today` is Urgent, `this_week` is High, any other `when` is Low (R131). The popover opens on the most urgent tab with things, else Urgent. The person's choice holds while the app runs. A new scan result clears the choice only when a tab more urgent than the shown one has a thing ID that the previous result did not have in that tab; the first result of a launch, and the saved result, count as new. Cost if wrong: one more click to come back to a tab.
- **R543.** Each tab has its own `NextUpStepper`, with the keep rule of R533 (2a). This changes R533 points 2 and 3: each tab steps through its own things, and "Then" holds the 3 things after the card (spec 3.5), not the first thing in the card's place. "N more after these ›" counts the things after the "Then" rows; when it is 0 the link says "See the whole list ›". The heading "Then" hides with no row. A click on a row of the whole list moves the card to that thing, which counts as a step. Cost if wrong: one change in `CardWindow`.
- **R544.** The card's step lines: a thing with a plan (`DetailView.showsPlan`) takes, folder by folder, each step title then each command of that step; any other thing takes `action.steps` then `action.command`. At most 4 lines show; with more, a fifth quiet line "…" follows. A command is one line, in a `CodeBlock` with Copy (a plan command copies the `cd` line of `planCopyLines`). Cost if wrong: a repo card shows the first folder only.
- **R545.** Sign glyphs (SF Symbols): `exploited` and `malicious` "bolt.fill", `reachable` "globe", `critical` "exclamationmark", `out_of_support` "clock", `security_fix` "checkmark.shield", not sure "questionmark", an unknown code "info.circle" with the engine's label as words. A thing whose reason is `may_be_behind` has `not_sure` and gets the not sure sign. The color is `ReasonPill.color(of:)`, and `Theme.notSure` for not sure. Cost if wrong: one glyph.
- **R546.** Icons: an `IconSource` gives an `NSImage` or nil; nil draws the stage 1 glyph tile without the severity square. `app` reads `NSWorkspace.icon(forFile:)` only for a location that starts with "/", ends with ".app" and exists. By bundle ID (`urlForApplication(withBundleIdentifier:)`): `macos` "com.apple.systempreferences", `safari` "com.apple.Safari", `image` "com.docker.docker" (else the box glyph); an extension by a part of its location: `/.vscode/` "com.microsoft.VSCode", `/.vscode-insiders/` "com.microsoft.VSCodeInsiders", `/.vscode-oss/` "com.vscodium", `/.cursor/` "com.todesktop.230313mzl4w4u92", `/Google/Chrome/` "com.google.Chrome", `/Firefox/` "org.mozilla.firefox" (else the puzzle glyph). `homebrew` and `runtime` get the terminal glyph, and the cup glyph goes everywhere, also in the detail tile, which keeps its square. The Cursor and Docker IDs were read on the owner's Mac on 2026-11-10. Cost if wrong: an extension of another host shows the puzzle glyph.
- **R547.** Pending ignores: each entry has the thing ID, name, `when`, kind, location, the press time and a state: `toWrite`, `written(at:)`, `toRemove` or `removed(at:)`. Ignore adds `toWrite` and hides the thing at once. A locked engine keeps the state; the next scan result of the scheduler writes it (or removes it), and no extra scan starts. Undo of `toWrite` only drops the entry; Undo of `written` removes the marks and drops it. Show again on an entry of `ignored` (a scan applied the marks) removes the marks, sets `removed(at:)` and starts one scan, so the thing comes back soon. An entry is dropped on evidence only, on a scan result of the scheduler: the spec's two cases (the result does not list the thing in `things`, or lists it in `ignored`) for `toWrite` and `written`, and also a `written(at:)` entry when the scan started after that time (it applied the marks, so its answer is the truth, also for a thing that came back with a new flaw); a `removed(at:)` entry when a scan started after that time. Any failure but a lock drops the entry and shows a note. Cost if wrong: the one scan after Show again.
- **R548.** The progress line shows on the Urgent tab only, when M > 0: N is the sum of `done` of the engine's `progress`, M is the Urgent things shown (after the Tomorrow and pending filters) plus N, and "· K ignored" adds K when K > 0: the `ignored` entries with `when` `today` and `ignored_at` on the local day, plus the pending entries of Urgent. The bar fills N of M. Cost if wrong: a count off by the things that the app hides.
- **R549.** An empty tab shows "Nothing urgent left." (Urgent), "Nothing left in High." or "Nothing left in Low.", the line "Fixed, or ignored by you.", and a link "<Tab> · N ›" to the next less urgent tab with things, else the more urgent one. "Ignored · N ›" counts every ignored thing (output and pending, all tabs) and opens one list of them, most urgent tab first. The all-clear view with ignored things has the title "Nothing to fix", no second line, and that link; with none it keeps the stage 1 words. Cost if wrong: words.
- **R550.** The note shows for 5 seconds above the footer: "<name> ignored" with "Undo", or after a failure "Flare could not ignore <name>." with the engine's reason and no Undo. A new note replaces the shown one. The wait is an injected sleep. Cost if wrong: none known.
- **R551.** The menu bar icon counts the Urgent things shown (after the Tomorrow and pending filters), and VoiceOver reads "Flare, N urgent things" ("Flare, 1 urgent thing"). Cost if wrong: none known.
- **R552.** The whole list of a tab groups its things by sign, in the order in which each group first appears in the tab; a group title is the sign, the engine's reason label and the count. A row has the icon, the name, the action title, the short effort and a chevron; the thing on the card has a thin accent bar at its leading edge. The end of the list has "Ignored" with the tab's entries of `ignored` and its pending entries, each with "Show again", and "by your agent" when `by_agent`. Cost if wrong: one change in `wholeListGroups`.

## File map

| File | Task | Responsibility |
|---|---|---|
| `internal/edb/schema.sql`, `internal/edb/thingmarks.go` (+ test) | 1 | The `thing_marks` table and its accessors |
| `internal/engine/tomorrow.go` | 2 | `thingFindings`, extracted from `thingFacts` (refactor commit) |
| `internal/engine/thingmarks.go` (+ test), `internal/engine/marks.go`, `internal/engine/summary.go` | 2, 3 | Ignore, Show again, apply, follow |
| `internal/engine/engine.go` | 3, 4 | Store the follow and the keys; `cacheVersion` 25 |
| `internal/things/ignored.go` (+ test), `internal/finding/output.go`, `internal/engine/things.go` | 4 | The `ignored` output |
| `cmd/flare-engine/mark.go`, `cmd/flare-engine/main_test.go` | 5 | `mark --thing`, `--app`, `--remove` |
| `app/Sources/FlareKit/Model/ScanOutput.swift`, `Engine/EngineRunner.swift`, `Tests/FlareKitTests/Fixtures/output.json` | 6 | Decode `ignored` and `progress`; the mark commands |
| `app/Sources/FlareKit/Ignore/PendingIgnores.swift`, `Ignore/IgnoreController.swift` | 7 | Pending ignores, Undo, retry |
| `app/Sources/FlareKit/Present/RowWords.swift`, `Views/ThingIcon.swift`, `Views/Glyphs.swift` | 8 | Short words, signs, icons |
| `app/Sources/FlareKit/Present/Presenter.swift`, `Present/Urgency.swift`, `Present/NextUpStepper.swift`, `Views/MenuIcon.swift` | 9 | Tabs, card window, progress, icon count |
| `app/Sources/FlareKit/Views/PopoverView.swift`, `Views/NextUpCard.swift`, `Views/TabBar.swift`, `Views/ThenList.swift`, `Views/IgnoreNoteView.swift`, `Views/AllClearView.swift`, `Sources/Flare/FlareApp.swift` | 10 | The main view and the app wiring |
| `app/Sources/FlareKit/Present/WholeList.swift`, `Views/WholeListView.swift`, `Present/PopoverRouter.swift` | 11 | The whole list and the ignored list |
| `AGENTS.md`, `docs/QA.md`, `docs/DECISIONS.md`, `docs/design/ui/README.md`, `docs/design/ui/renders/`, `docs/diagrams/engine.html`, `docs/superpowers/rulings.md` | 12 | Docs |

### Task 1: The thing marks table

**Files:**
- Modify: `internal/edb/schema.sql` (after `things_tomorrow`)
- Create: `internal/edb/thingmarks.go`, `internal/edb/thingmarks_test.go`

**Interfaces:**
- Produces (package `edb`):
  - `type ThingFlaw struct{ ThingID, FlawID, Place string }`
  - `type ThingMark struct { ThingID, FlawID, Place, Reason string; Date time.Time; Tier string; Facts json.RawMessage; Keys []string }` (`Facts` is a JSON `finding.Facts`, raw for the reason `MarkRecord` gives)
  - `func (d *DB) AddThingMarks(ms []ThingMark) error`: one transaction; a row with the same thing and flaw replaces the stored one
  - `func (d *DB) ThingMarks() ([]ThingMark, error)`: ordered by `thing_id, flaw_id, place`
  - `func (d *DB) DeleteThingMarks(thingID string) (int64, error)`: the count deleted, 0 is no error
  - `func (d *DB) UpdateThingMarks(carry map[string]string, keys map[ThingFlaw][]string) error`: one transaction; for each new ID → old ID in `carry`, copy the old rows under the new ID when the new ID has none, then delete the rows of every old ID that gave a copy; then set `keys` of each named row (R537)

- [ ] **Step 1: Write the failing tests** in `thingmarks_test.go`: `TestThingMarksRoundTrip` (two rows with keys, read back equal, order by thing then flaw); `TestAddThingMarksReplacesTheSameFlaw`; `TestDeleteThingMarksLeavesOtherThings` (count 2 for the thing, the other thing's row stays); `TestUpdateThingMarksMovesAndRefreshesInOneStep` (table: "a carry copies and deletes the old rows", "a new ID with rows of its own keeps them and the old rows stay", "two new IDs from one old ID both get copies", "keys of a named row change and others stay"); `TestAnOlderDatabaseGetsTheTableWithNoNewVersion` (open a v6 file made before the table, the table exists, `PRAGMA user_version` is still 6).
- [ ] **Step 2: Run** `go test ./internal/edb/ -run 'ThingMark|OlderDatabaseGetsTheTable'`. Expected: FAIL (undefined).
- [ ] **Step 3: Add the table** to `schema.sql` with a comment that names R534 and R537, and write the four methods in `thingmarks.go`. `keys` is a JSON array of strings; dates are RFC 3339 nano in UTC, as `marks`.
- [ ] **Step 4: Run** the tests again, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** `internal/edb/schema.sql internal/edb/thingmarks.go internal/edb/thingmarks_test.go`: "Add the table of the thing marks".

### Task 2: Ignore a thing, and apply its marks in a scan

**Files:**
- Modify: `internal/engine/tomorrow.go` (refactor commit first)
- Create: `internal/engine/thingmarks.go`, `internal/engine/thingmarks_test.go`
- Modify: `internal/engine/marks.go` (`applyMarks`), `internal/engine/summary.go` (call site), `internal/engine/engine.go` (call site only)

**Interfaces:**
- Consumes: Task 1.
- Produces (package `engine`):
  - `func thingFindings(db *edb.DB, saved []finding.Finding, keys []string) ([]finding.Finding, error)`: the findings of the keys with `Facts` filled (`finding.FactsOf`), from the saved output, else the store; a key that neither has is left out. `thingFacts` calls it.
  - `func IgnoreThing(o Options, thingID, reason string) error`: `ErrBadOptions` for an empty reason or a thing that is not in `things` of the last saved scan, `ErrNoScan` with no database or no saved scan (as `Tomorrow`), `lock.ErrLocked` from `withDB`
  - `func UnignoreThing(o Options, thingID string, alsoAgent bool) error` (R538)
  - `func expandThingMarks(marks []edb.ThingMark, fs []finding.Finding) []edb.MarkRecord`: one `MarkRecord{Scope: edb.ScopeKey, Value: f.Key, Who: edb.WhoOwner, Verdict: edb.VerdictIrrelevant, ...}` per finding whose thing ID and `VulnID` match a row, with the row's reason, date, tier and facts
  - `applyMarks(db *edb.DB, fs []finding.Finding) (active, marked []finding.Finding, err error)` keeps its signature in this task and passes `db.Marks()` plus `expandThingMarks(...)` to `finding.ApplyMarks`, so `summary.go` honours ignores with no change of its own.

- [ ] **Step 1: Refactor commit.** Extract `thingFindings` from `thingFacts` with no change of behaviour. Run the three verification commands. Commit `internal/engine/tomorrow.go`: "Read the findings of a thing in one helper".
- [ ] **Step 2: Write the failing tests** in `thingmarks_test.go`, with `tomorrowOptions`, `scanAt` and `writePillow` of the existing tests (`requirements.txt` in a stored folder; the test feed has GHSA-j7hp-h8jx-5ppr for `pillow` fixed in 10.0.1 and GHSA-9wx4-h78v-vm56 for `requests` fixed in 2.32.0):
  - `TestIgnoreHidesEveryFlawOfTheThing`: `pillow==9.5.0` and `requests==2.31.0`; ignore the repo; the next scan has both findings in `Marked` with `Mark.Who == "owner"` and the reason, and no repo thing in `things`; no notification names either key.
  - `TestAnIgnoreHoldsWhenTheVersionChanges`: ignore with `pillow==9.5.0`, write `pillow==9.6.0`; the new finding key differs and is in `Marked`.
  - `TestANewFlawBringsTheThingBack`: ignore with pillow only, add `requests==2.31.0`; the repo thing is in `things` with only the requests key in `FindingKeys`, and pillow stays in `Marked`.
  - `TestAMarkedFlawThatBecomesMoreUrgentComesBack`: ignore, then set the row's tier to `list` and facts to `{}` through `edb`; the next scan has pillow active with its `Mark` set.
  - `TestTheSummaryLeavesOutAnIgnoredThing`: after the ignore, `Summary` names neither key.
  - `TestIgnoreRefusesAThingThatIsNotInTheLastScan`: `errors.Is(err, ErrBadOptions)`; no rows.
  - `TestIgnoreStoresOneRowForEachFlawAndLockFile`: two `requirements.txt` files in two subfolders of the one stored folder, which has a `.git` folder at its root, so `inventory.RepoOf` gives one repo and one repo thing; both with `pillow==9.5.0` and one also with `requests==2.31.0`; three rows (pillow in each lock file, and requests), each with its place; each pillow row holds its one key and the tier and facts of its finding.
  - `TestANewLockFileBringsAnIgnoredRepoBack` (R535, owner): ignore the repo with one `requirements.txt` holding `pillow==9.5.0`; add a second `requirements.txt` in another subfolder with `pillow==9.5.0`; the next scan has the repo thing in `things` with only the finding of the new lock file active, and the old finding still in `Marked`.
  - `TestUnignoreRemovesTheAgentsMarksOnlyWhenAsked`: pillow and requests; ignore the repo, then an agent key mark (`AgentMark`) on the requests key and an owner key mark (`Mark`) on the pillow key. Use requests for the agent: the pillow flaw notifies because attackers use it, so `AgentMark` refuses it (R72). `UnignoreThing(o, id, false)` removes the rows and the owner's mark and keeps the agent's; `UnignoreThing(o, id, true)` removes the agent's; a third call returns nil.
- [ ] **Step 3: Run** `go test ./internal/engine/ -run 'Ignore|Unignore|MarkedFlaw|NewFlaw'`. Expected: FAIL (undefined).
- [ ] **Step 4: Implement** `IgnoreThing`, `UnignoreThing` and `expandThingMarks` in `thingmarks.go`, and the change of `applyMarks` (R534, R535, R538). The thing ID of a finding is `things.ID(f.Component)`.
- [ ] **Step 5: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 6: Commit** `internal/engine/thingmarks.go internal/engine/thingmarks_test.go internal/engine/marks.go`: "Ignore a whole thing with marks on its flaws".

### Task 3: An ignore follows its thing, and keeps its keys current

**Files:**
- Modify: `internal/engine/thingmarks.go`, `internal/engine/thingmarks_test.go`, `internal/engine/marks.go`, `internal/engine/summary.go`, `internal/engine/engine.go`

**Interfaces:**
- Consumes: Tasks 1 and 2.
- Produces:
  - `func followThingMarks(orphans map[string][]string, found map[string][]string) map[string]string`: `orphans` is old thing ID → the union of its rows' keys; `found` is thing ID → finding keys of this scan for IDs with no rows; the result is new ID → old ID (R537). A new ID with no keys takes nothing; with two orphans that both hold its keys it takes the smaller old ID, so two scans agree.
  - `type thingMarkState struct{ carry map[string]string; keys map[edb.ThingFlaw][]string }`
  - `applyMarks(db *edb.DB, fs []finding.Finding) (active, marked []finding.Finding, state thingMarkState, err error)`: it groups the non-hidden findings by thing ID, follows, expands with the followed rows, and gives in `state.keys` the keys each row hid in this scan (rows that hid nothing are left out). `summary.go` drops `state`.
  - `Run` calls `db.UpdateThingMarks(state.carry, state.keys)` only when `!o.NoNotifyState`; a failure is an error line ("the thing marks were not updated: ..."), because the marks already hid the findings in memory.

- [ ] **Step 1: Write the failing tests:** `TestFollowThingMarks` (table: "a new ID whose keys are all in the orphan takes it", "one key outside the orphan takes nothing", "an ID that has rows of its own is never in found", "a split of one orphan gives both new IDs", "a new ID with no keys takes nothing", "two orphans that hold the keys give the smaller old ID"); `TestAnIgnoreFollowsItsThingToANewID` (ignore the repo, rename its rows in `thing_marks` to `repo|/old/place` as if the old ID; a dry scan still has pillow in `Marked` and the rows keep the old ID; a recording scan has pillow in `Marked` and the rows carry the real ID only); `TestARecordingScanRefreshesTheKeysOfAThingMark` (ignore, change the version; a dry scan keeps the old key in `keys`, a recording scan has the new key only).
- [ ] **Step 2: Run** `go test ./internal/engine/ -run 'Follow|RefreshesTheKeys'`. Expected: FAIL.
- [ ] **Step 3: Implement** the follow, the state and the call in `Run`, right after `applyMarks` and before `thingStep`.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the five files: "Keep an ignore on its thing when the thing ID changes".

### Task 4: The scan output lists the ignored things

**Files:**
- Create: `internal/things/ignored.go`, `internal/things/ignored_test.go`
- Modify: `internal/finding/output.go`, `internal/engine/things.go` (`fillThings`), `internal/engine/engine.go` (call and `cacheVersion`), `internal/engine/thingmarks_test.go`

**Interfaces:**
- Consumes: Task 2.
- Produces:
  - `things.Ignored struct { ID string "id"; Place "place"; Kind "kind"; Name "name"; Location "location"; When "when"; IgnoredAt time.Time "ignored_at"; ByAgent bool "by_agent" }` (the JSON names are the contract)
  - `func IgnoredThings(marked []finding.Finding, shown map[string]bool) []Ignored` (R540; `shown` is the IDs of the thing list of the scan)
  - `finding.Output.Ignored json.RawMessage` with the tag `json:"ignored"`; `NewOutput` sets `[]`
  - `fillThings(out *finding.Output, list []things.Thing, done []things.Done, ignored []things.Ignored) error`
  - `cacheVersion = 25`, with its comment line for version 25 naming R541

- [ ] **Step 1: Write the failing tests:** `TestIgnoredThingsListsOnlyThingsWithNoActiveFinding` (table: "every finding marked by the owner" listed with `by_agent` false and `ignored_at` the newest mark date, "one finding still active" not listed, "a finding marked by the agent" listed with `by_agent` true, "only hidden findings" not listed); `TestTheOutputListsTheIgnoredThing` in the engine (after the ignore, the scan's `ignored` has the repo with `kind` `repo`, its `when` and `ignored_at` equal to the ignore time of `o.Now`; after `TestANewFlawBringsTheThingBack`'s step, `ignored` is empty).
- [ ] **Step 2: Run** `go test ./internal/things/ ./internal/engine/ -run 'Ignored'`. Expected: FAIL.
- [ ] **Step 3: Implement** with `Build(marked)` minus `shown`, then raise `cacheVersion`.
- [ ] **Step 4: Run** the tests, then the three verification commands. A golden or MCP test that compares the whole output JSON may need `"ignored": []`; update its expected bytes only for that field. Expected: PASS.
- [ ] **Step 5: Commit** the changed files: "List the ignored things in the scan output".

### Task 5: `flare-engine mark --thing`, `--app` and `--remove`

**Files:**
- Modify: `cmd/flare-engine/mark.go`, `cmd/flare-engine/main_test.go`

**Interfaces:**
- Consumes: `engine.IgnoreThing`, `engine.UnignoreThing` (Task 2), `fromApp`, `confirm`, `confirmCode` (`cmd/flare-engine/agent.go`).
- Produces the command lines that the app runs (Task 6): `mark --app --thing <id> --reason <text>` and `mark --app --thing <id> --remove`. Exit codes: 0 done; 3 locked; 5 not the app or not confirmed; 64 usage, `ErrBadOptions` or `ErrWouldReplaceReview`; 1 any other failure (R538, R539).

- [ ] **Step 1: Write the failing tests:** `TestMarkThingCommandExitCodes` (steps on one data folder after a whole scan of a pillow repo, `withApp(t, nil)` where a row needs it: "--key and --thing together is a usage error" 64, "--app with --key is a usage error" 64, "--thing with no reason is a usage error" 64, "--thing with no terminal is refused" 5, "--thing from the app is done" 0 and `thing_marks` has a row, "--thing from the app on an unknown thing" 64, "remove from the app is done" 0 and no rows, "remove with nothing to remove is done" 0, "remove from the app also removes the agent's marks" with an `AgentMark` on the requests key of a pillow and requests repo before it, because `AgentMark` refuses the pillow flaw); add `{"mark", "--app", "--thing", "x", "--reason", "r", "--data", data}` to `TestTheAppPathIsRefusedOutsideTheApp` (exit 5, no database rows).
- [ ] **Step 2: Run** `go test ./cmd/flare-engine/ -run 'Mark|AppPath'`. Expected: FAIL.
- [ ] **Step 3: Implement** the flags in `markCmd` (R538); the usage line and the doc comment name both forms. `TestMarkCommandExitCodes` must stay green as it is.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** `cmd/flare-engine/mark.go cmd/flare-engine/main_test.go`: "Let the Flare app ignore a whole thing".

### Task 6: The app reads the ignored things and runs the mark commands

**Files:**
- Modify: `app/Sources/FlareKit/Model/ScanOutput.swift`, `app/Sources/FlareKit/Engine/EngineRunner.swift`, `app/Tests/FlareKitTests/ScanOutputTests.swift`, `app/Tests/FlareKitTests/EngineRunnerTests.swift`, `app/Tests/FlareKitTests/Fixtures/output.json`

**Interfaces:**
- Consumes: the output of Task 4 and the commands of Task 5.
- Produces:
  - `public struct IgnoredThing: Decodable, Sendable, Identifiable { id, place, kind, name, location, when: String; ignoredAt: Date; byAgent: Bool }`
  - `public struct PlaceProgress: Decodable, Sendable, Equatable { done, left: Int }`
  - `ScanOutput.ignored: [IgnoredThing]` and `ScanOutput.progress: [String: PlaceProgress]`, both `decodeIfPresent` with `[]` and `[:]` for an older engine
  - `public protocol MarkRunning: Sendable { func ignore(thing: Thing.ID, reason: String) async -> CommandResult; func showAgain(thing: Thing.ID) async -> CommandResult }`, with `EngineRunner: MarkRunning` through `commandResult` and `settingsTimeout`
  - `static let ignoreArguments = ["mark", "--app", "--thing"]`; `ignore` adds `id, "--reason", reason`; `showAgain` adds `id, "--remove"`

- [ ] **Step 1: Write the failing tests:** `anOutputWithIgnoredThingsDecodes` and `anOlderOutputHasNoIgnoredThingsAndNoProgress` in `ScanOutputTests`; `theMarkCommandsSendTheThingAndTheReason` in `EngineRunnerTests` (the fake engine records its arguments, as the folder tests read them; exit 0 is `.done`, 3 `.locked`, 5 `.refused`, 64 `.failed`).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'Ignored|MarkCommands')`. Expected: FAIL.
- [ ] **Step 3: Implement** the model and the runner. Run `make fixture` so `Fixtures/output.json` carries `ignored` and `progress` from the engine of Tasks 1 to 5.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the five files: "Read the ignored things and run the mark commands in the app".

### Task 7: Pending ignores, Undo and the retry after a locked engine

**Files:**
- Create: `app/Sources/FlareKit/Ignore/PendingIgnores.swift`, `app/Sources/FlareKit/Ignore/IgnoreController.swift`, `app/Tests/FlareKitTests/IgnoreTests.swift`

**Interfaces:**
- Consumes: `MarkRunning`, `CommandResult`, `ScanResult`, `ChoiceStore` (`DictStore` in tests).
- Produces:
  - `public struct PendingIgnore: Codable, Sendable, Equatable { let thingID: Thing.ID; let name, when, kind, location: String; let pressedAt: Date; var state: State }` with `enum State: Codable, Sendable, Equatable { case toWrite, written(at: Date), toRemove, removed(at: Date) }`
  - `struct PendingIgnoreStore { init(store: any ChoiceStore); func load() -> [PendingIgnore]; func save(_: [PendingIgnore]) }`, under the key `pendingIgnores`; JSON that cannot be read loads as `[]`
  - `func reconcile(_ entries: [PendingIgnore], with output: ScanOutput, scanStartedAt: Date) -> [PendingIgnore]` (R547)
  - `func ignoreReason(on date: Date, calendar: Calendar) -> String`: "Ignored in the Flare app on 2026-11-10"
  - `@MainActor public final class IgnoreController: ObservableObject` with `init(runner: any MarkRunning, store: any ChoiceStore, calendar: Calendar, now: @escaping () -> Date, sleep: @escaping @Sendable (Duration) async throws -> Void, scanNow: @escaping () -> Void)`; `@Published private(set) var entries: [PendingIgnore]`; `@Published private(set) var note: IgnoreNote?`; `func ignore(_ thing: Thing) async`; `func undo(_ id: Thing.ID) async`; `func showAgain(_ item: IgnoredThing) async`; `func scanStarted()`; `func scanEnded(_ result: ScanResult) async`
  - `public struct IgnoreNote: Equatable, Sendable { let text: String; let undo: Thing.ID? }`

- [ ] **Step 1: Write the failing tests** with a fake `MarkRunning` that returns a set result and records calls, `DictStore`, a fixed clock and a sleep that waits on a continuation the test resumes:
  - `reconcileDropsAnEntryOnlyOnEvidence` (table, one row per branch of R547: "toWrite, the thing is still in things" kept; "toWrite, the thing is gone" dropped; "toWrite, the thing is in ignored" dropped; "written, and a scan that started after the write lists it as active" dropped; "written, the scan started before the write" kept; "removed, a scan started after" dropped; "toRemove" kept).
  - `anIgnoreHidesAtOnceAndWritesTheMarks` (entry `toWrite` before the runner answers, `written` after `.done`; the runner got the reason of `ignoreReason`; the note is "<name> ignored" with Undo, and after the sleep it is nil).
  - `aLockedIgnoreSurvivesARelaunchAndIsWrittenAfterTheNextScan` (`.locked`: the state stays `toWrite`; a new controller on the same store loads it; `scanEnded` writes it; no `scanNow` call).
  - `aFailedIgnoreHidesNothingAndSaysWhy` (`.failed("x")` and `.refused("y")`: no entry, the note has no Undo).
  - `undoBeforeTheWriteOnlyDropsTheEntry` and `undoAfterTheWriteRemovesTheMarks` (the second calls `showAgain` on the runner; a locked remove becomes `toRemove` and runs after `scanEnded`).
  - `showAgainOnAScanAppliedIgnoreStartsOneScan` (`removed(at:)`, one `scanNow`).
- [ ] **Step 2: Run** `(cd app && swift test --filter IgnoreTests)`. Expected: FAIL.
- [ ] **Step 3: Implement.** The controller saves the entries after each change. `scanStarted` keeps the start time that `reconcile` reads; `scanEnded` reconciles on `.output`, then writes the `toWrite` and `toRemove` entries in order.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the three files: "Keep the pending ignores of the app on disk and retry them after a scan".

### Task 8: Short words, signs and icons

**Files:**
- Create: `app/Sources/FlareKit/Present/RowWords.swift`, `app/Sources/FlareKit/Views/ThingIcon.swift`, `app/Tests/FlareKitTests/RowWordsTests.swift`
- Modify: `app/Sources/FlareKit/Views/Glyphs.swift`, `app/Tests/FlareKitTests/ViewRulesTests.swift` (the glyph rows)

**Interfaces:**
- Produces:
  - `func shortEffort(_ effort: CodedLabel) -> String` (the table of Global Constraints)
  - `struct ReasonSign: Equatable { let symbol: String; let words: String?; let code: String }` with `static func of(_ thing: Thing) -> ReasonSign` (R545); `code` is the reason code, or `not_sure`, for the color and the grouping of Task 11
  - `enum IconTarget: Equatable { case file(String), bundle(String) }` and `func iconTarget(for thing: Thing) -> IconTarget?` (R546)
  - `@MainActor public protocol IconSource { func icon(for thing: Thing) -> NSImage? }`; `public struct WorkspaceIcons: IconSource` (reads `iconTarget` with `NSWorkspace`); `struct NoIcons: IconSource` (always nil, the default); an environment value `\.iconSource` that defaults to `NoIcons()`
  - `struct ThingIcon: View { let thing: Thing; let size: CGFloat }`: the source's image, else the glyph tile of `Glyph` with no severity marker
  - `Glyph` loses `.cup`; `homebrew` gives `.terminal`

- [ ] **Step 1: Write the failing tests:** `shortEffortWordsFollowTheTable` (one row per code of the table, and an unknown code that gives the full words); `eachReasonHasItsSign` (one row per code of the sign table, the not sure row, `may_be_behind`, and an unknown code with "info.circle" and the engine's label); `eachKindHasItsIconTarget` (rows: an app that exists, an app path that does not exist gives nil (`exists` injected), macOS, Safari, an image, each of the six extension hosts, an extension of an unknown host, Homebrew, a runtime, a repo); change the Homebrew row of the glyph test to `.terminal`.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'RowWords|Glyph')`. Expected: FAIL.
- [ ] **Step 3: Implement.** `iconTarget` takes `exists: (String) -> Bool = FileManager.default.fileExists(atPath:)`, as `openTarget` does. `WorkspaceIcons` uses `NSWorkspace.shared.icon(forFile:)` and `urlForApplication(withBundleIdentifier:)`, and never a network call.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the five files: "Add the short effort words, the reason signs and the app icons".

### Task 9: Tabs, the card window, progress and the icon count in the presenter

**Files:**
- Create: `app/Sources/FlareKit/Present/Urgency.swift`
- Modify: `app/Sources/FlareKit/Present/Presenter.swift`, `app/Sources/FlareKit/Present/NextUpStepper.swift`, `app/Sources/FlareKit/Views/MenuIcon.swift`, `app/Tests/FlareKitTests/PresenterTests.swift`, `app/Tests/FlareKitTests/NextUpStepperTests.swift`, `app/Tests/FlareKitTests/MenuIconTests.swift`

**Interfaces:**
- Consumes: Tasks 6 and 7 (`ScanOutput.ignored`, `.progress`, `PendingIgnore`).
- Produces:
  - `public enum UrgencyTab: String, CaseIterable, Sendable { case urgent, high, low }` with `title` ("Urgent", "High", "Low") and `static func of(when: String) -> UrgencyTab` (R542). Not named `Tab`, which SwiftUI already has.
  - `func tabAfterResult(chosen: UrgencyTab?, old: [UrgencyTab: [Thing.ID]], new: [UrgencyTab: [Thing.ID]]) -> UrgencyTab?`: the choice that holds after a result (nil means the most urgent tab with things)
  - `struct CardWindow: Equatable { let then: [Thing.ID]; let moreAfter: Int }` with `static func of(ids: [Thing.ID], index: Int) -> CardWindow` (R543)
  - `struct UrgentProgress: Equatable { let fixed, total, ignoredToday: Int }` and `func urgentProgress(output: ScanOutput, shownUrgent: Int, pending: [PendingIgnore], now: Date, calendar: Calendar) -> UrgentProgress?` (R548)
  - `NextUpStepper.select(_ id: Thing.ID)`
  - `Screen` keeps `state`, the header and footer fields, `icon`, `scanning`, `noSavedScan` and `laterScanGaveNoOutput`, and replaces `nextUp`, `cycle`, `thisWeek` and `later` with `tabs: [UrgencyTab: [Thing.ID]]` and `ignored: [IgnoredThing]` (output entries minus those that a pending `toRemove` or `removed` entry names)
  - `Presenter`: `shownTab: UrgencyTab`, `stepper(for: UrgencyTab) -> NextUpStepper`, `chooseTab(_:)`, `stepCard(_ direction:)`, `showOnCard(_ id:)`, `cardWindow: CardWindow`, `progress: UrgentProgress?`, `setPending(_ entries: [PendingIgnore])` (which rebuilds the screen from the last output); `todayRows` and `stepNextUp` go
  - `MenuIcon.accessibilityLabel(for:)` gives the words of R551; `.attention(count:)` counts the Urgent things shown
- [ ] **Step 1: Write the failing tests:** `theShownTabFollowsTheRuleOfR542` (table: "no choice opens the most urgent tab with things", "nothing anywhere opens Urgent", "the choice holds when only a less urgent tab changes", "a new thing in a more urgent tab clears the choice", "the same things in the more urgent tab keep the choice", "the chosen tab empties and stays"); `theCardWindowHoldsTheThreeAfterTheCard` (rows: index 0 of 9 gives 3 and 5 more; index 5 of 9 gives 3 and 0; index 7 of 9 gives 1 and 0; one thing gives none and 0); `eachTabKeepsItsOwnPlace` (step High, change to Urgent and back: High keeps its index; a new result keeps a stepped thing only by R533 2a); `aPendingIgnoreLeavesTheTabsTheCountAndTheIcon`; `theProgressCountsOnlyUrgentThings` (rows: no Urgent thing and nothing done gives nil; 2 done and 1 shown gives 2 of 3; an ignore today and one yesterday give `ignoredToday` 1; a pending Urgent entry counts in it); `theVoiceOverLabelSaysUrgent` (1 and 4); rewrite the `todayRows` and `cycle` assertions of `PresenterTests` and `NextUpStepperTests` to the tabs. A thing with `tomorrowUntil` after now stays out of every tab (R110, R136).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'Presenter|NextUp|MenuIcon')`. Expected: FAIL.
- [ ] **Step 3: Implement.** The screen of a tab holds its visible things in the engine order. `.allClear` is every tab empty.
- [ ] **Step 4: Run** the tests, then the three verification commands. The views still build against the new `Screen` in this task: change `PopoverView` only as far as it needs to compile (the Urgent tab's card and the existing rows; `ids(of:)` reads `.thisWeek` from `tabs[.high]` and `.later` from `tabs[.low]` until Task 11 replaces `TimeList`), and leave the new layout to Task 10. Expected: PASS.
- [ ] **Step 5: Commit** the changed files: "Split the things into Urgent, High and Low in the presenter".

### Task 10: The main view and the app wiring

**Files:**
- Create: `app/Sources/FlareKit/Views/TabBar.swift`, `app/Sources/FlareKit/Views/ThenList.swift`, `app/Sources/FlareKit/Views/IgnoreNoteView.swift`, `app/Sources/FlareKit/Present/CardSteps.swift`
- Modify: `app/Sources/FlareKit/Views/NextUpCard.swift`, `app/Sources/FlareKit/Views/PopoverView.swift`, `app/Sources/FlareKit/Views/AllClearView.swift`, `app/Sources/Flare/FlareApp.swift` (the main view stops using the strip and `ThingRow`; Task 11 deletes them), `app/Tests/FlareKitTests/RenderTests.swift`, `app/Tests/FlareKitTests/ViewRulesTests.swift`

**Interfaces:**
- Consumes: Tasks 7, 8 and 9.
- Produces:
  - `enum CardLine: Equatable { case step(number: Int, text: String), command(text: String, copy: String?), more }` and `func cardLines(_ thing: Thing) -> [CardLine]` (R544)
  - `PopoverView.init` gains `ignore: IgnoreController? = nil`; with nil the card has no Ignore button (render tests that are not about it)
  - The main view, top to bottom (spec 3): header (no change), `TabBar` (each tab with its count, a red dot on Urgent when it has things), the progress line (R548), the card or the empty block (R549), "Then" with its rows (icon, name, sign with words, short effort) and its link, `NotificationsOffLine`, the note (R550), the footer
  - The card (`NextUpCard`): `ThingIcon`, the label, `RowTitleText`, the reason line (sign, reason label in the reason color, "· ", full effort words; it wraps), the step lines, "View finding" (accent, opens the detail) and "Ignore" (soft), then the step links of R533 with their arrow keys
  - `FlareApp`: one `IgnoreController` with `EngineRunner`, `DefaultsChoiceStore`, `.autoupdatingCurrent`, `Date.init` and a `ContinuousClock` sleep; `scheduler.onScanStart` also calls `ignore.scanStarted()`; `onResult` calls `ignore.scanEnded(result)` after `presenter.apply`; `presenter.setPending(ignore.entries)` runs once in `AppModel.init`, before `scheduler.start()` and the `last` task, so the entries loaded from disk hide their things in the saved result (Review Focus 1), and again on each change; `.environment(\.iconSource, WorkspaceIcons())` on the popover
- [ ] **Step 1: Write the failing tests:** `cardLinesFollowR544` (rows: an app with 2 steps and a command gives 3 lines; a repo plan with 3 steps of 2 commands gives 4 lines and `.more`; a command with a control character has `copy` nil; no steps and no command gives none) in `ViewRulesTests`; render tests that write PNGs and check the size: `theUrgentTabRendersTheCardAndThen` (`popover`, in place of `thePopoverRendersTheFixture`), `theCardOnAMiddleThingRenders` (`card-middle`, stepped to 2 of 9, link "See the whole list ›" when fewer than 4 remain), `anEmptyUrgentTabWithHighThingsRenders` (`tab-empty`), `theAllClearWithIgnoredThingsRenders` (`all-clear-ignored`), `theUndoNoteRenders` (`note-undo`), `aRowForEachSignRenders` (`signs`, one Then row per sign), `theCardShowsAnAppIcon` (`card-icon`, with a fixed icon source that draws a plain square). Keep `theAllClearPopoverRenders`, the header tests and the detail tests; remove `thePopoverWithOnlyLaterThingsRenders` and `aLongListIsCappedAndNotEmpty`, whose views leave (Task 11 adds the list test back).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'cardLines|Render')`. Expected: FAIL.
- [ ] **Step 3: Implement** the views and the wiring. Layout values are the builder's within board D and `Theme.swift`. The card's commands use `CodeBlock`; no button runs a command.
- [ ] **Step 4: Run** the tests, look at the PNGs in `flare-app-renders` of the temporary folder against spec section 3, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the changed files: "Draw the tabs, the card, Then and the Undo note in the popover".

### Task 11: The whole list and the list of ignored things

**Files:**
- Create: `app/Sources/FlareKit/Present/WholeList.swift`, `app/Sources/FlareKit/Views/WholeListView.swift`
- Modify: `app/Sources/FlareKit/Present/PopoverRouter.swift`, `app/Sources/FlareKit/Views/PopoverView.swift`, `app/Tests/FlareKitTests/PopoverRouterTests.swift`, `app/Tests/FlareKitTests/RenderTests.swift`, `app/Tests/FlareKitTests/ViewRulesTests.swift`

**Interfaces:**
- Consumes: Tasks 8 to 10.
- Produces:
  - `struct ReasonGroup: Equatable { let sign: ReasonSign; let title: String; let ids: [Thing.ID] }` and `func wholeListGroups(_ things: [Thing]) -> [ReasonGroup]` (R552)
  - `struct IgnoredRow: Equatable, Identifiable { let id: Thing.ID; let name, kind, location, when: String; let byAgent: Bool; let pending: Bool }` and `func ignoredRows(output: [IgnoredThing], pending: [PendingIgnore], tab: UrgencyTab?) -> [IgnoredRow]` (nil tab is every tab, most urgent first, for "Ignored · N ›")
  - `Route` replaces `.list(TimeList)` with `.list(UrgencyTab)` and adds `.ignored`; `TimeList` goes
  - A row click calls `presenter.showOnCard(id)` and pops to the main view; "Show again" calls `IgnoreController.undo` for a pending row and `showAgain` for an output row
- [ ] **Step 1: Write the failing tests:** `wholeListGroupsFollowR552` (rows: groups in first-appearance order with counts, a not sure thing goes to the not sure group, an unknown code makes its own group); `ignoredRowsOfATab` (output rows of that `when`, pending rows marked `pending`, a `removed` entry left out, nil tab gives all in tab order); rewrite the two router tests to `.list(.high)` and `.list(.low)`; render tests `theWholeListWithAnIgnoredThingRenders` (`list-urgent`, with the card's thing marked and one ignored row "by your agent") and `aLongWholeListIsCappedAndNotEmpty` (the height checks of the old list test).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'wholeList|ignoredRows|Router|Render')`. Expected: FAIL.
- [ ] **Step 3: Implement.** The list uses `CappedScroll` and `PopoverView.maxScrollHeight`, as the stage 1 lists did. Delete the views that no view uses any more (`StripHalf`, `ThingRow`); keep `ThingTile`, `SeverityMarker`, `ReasonPill`, `rowTitle` and `RowTitleText` where the card or the detail view uses them.
- [ ] **Step 4: Run** the tests, look at the PNGs, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the changed files: "Add the whole list of a tab with its ignored things".

### Task 12: Docs

**Files:**
- Modify: `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `docs/design/ui/README.md`, `AGENTS.md`, `docs/diagrams/engine.html`
- Create: `docs/design/ui/renders/app-redesign-urgent.png`, `app-redesign-list.png`, `app-redesign-empty.png`, `app-redesign-note.png` (copies of the PNGs of Tasks 10 and 11, from the test data, generic names only)

- [ ] **Step 1: Rulings.** Add a section "Popover redesign (plan 2026-11-10)" at the end of `docs/superpowers/rulings.md` with R534 to R552 as written above, each with what the build changed, and the sentence that R531 is unused. Name in its words each approved rule that a ruling changes: engine design 6.3 (R536), engine design 12.5 (R538), R533 points 2 and 3 (R543).
- [ ] **Step 2: QA.** Add `docs/QA.md` section "4o. Popover redesign, please verify" before section 5, in the style of 4m: after `make app` and `make install` **(owner)**: the tabs and their counts, and the red dot; the tab rule (choose High, scan, a new Urgent thing switches the tab); the card, its icon, the steps and Copy, "View finding"; Previous and Next per tab; "Then" and its link; the whole list, its groups and the accent bar; Ignore, the note and Undo within 5 seconds; Ignore while "Scanning…" shows, then the marks after the scan; Show again from the whole list; Ignore then a new scan: the thing stays out; a new flaw or an update of the app that keeps the flaw (it stays ignored); an icon for each kind (an app, macOS, Safari, Docker, a VS Code or Cursor extension, Homebrew, a runtime, a repo); the empty tab block and "Nothing to fix" with "Ignored · N ›"; VoiceOver reads "Flare, N urgent things"; the first scan after the update is slow and counts nothing as done (R541). Add "section 4o" to the QA list of `AGENTS.md`.
- [ ] **Step 3: Engine words.** List each engine text that says "today", "this week" or "later" in a way that now reads wrong next to Urgent, High and Low (search `internal/finding/banner.go`, `internal/finding/summary.go`, `internal/things/texts.go`, `internal/agent/tools.go`; for example the banner "need action today"), and add them as one new item of `docs/DECISIONS.md` section 4 for the owner to decide (spec 6). Change no engine text.
- [ ] **Step 4: DECISIONS.** Row 4 (App) gets the redesign built and waiting for section 4o; "Next" item 14 (a) becomes built and waiting for the owner's check; item 9 (stage 2) says that Ignore replaces "Not relevant…" and "Tomorrow" in the app and that the progress line is built; section 4 gets an item that lists, by name, the approved rules that change (spec section 7) and rulings R534 to R552 to check. Update "Last update".
- [ ] **Step 5: UI README.** In `docs/design/ui/README.md`: board D points 2, 5, 6 and 7, the look line (the squares and the tiles), "Words the owner chose" (Ignore, and that "Tomorrow" leaves the app), the menu bar icon line "Flare, 4 things today", the renders table (the four new files, and that the `app-stage-1-*` renders are the record of stage 1), and that stage 2 is partly built. Copy the four PNGs.
- [ ] **Step 6: AGENTS.md rows.** `cmd/flare-engine/` (`mark --thing`, `--app` under the R189 check, `--remove`), `internal/engine/` (thing marks, the follow, `ignored`), `internal/edb/` (`thing_marks`), `internal/things/` (`IgnoredThings`), `internal/agent/` if its `app.go` line names the commands that use the check, and `app/` (tabs, card, "Then", whole list, `Ignore/`, `ThingIcon`, "View finding", the VoiceOver words). In `docs/diagrams/engine.html`, say that findings get marks and thing marks. Search for each old claim ("How to fix", "This week and Later strip", "things today", "cup", "TimeList", "No brand logos") in `AGENTS.md`, `docs/DECISIONS.md` and `docs/design/ui/README.md` and fix the ones that are false.
- [ ] **Step 7: Run** the three verification commands. Expected: PASS.
- [ ] **Step 8: Commit** the docs and the PNGs: "Document the popover redesign".

## Self-review notes

- Spec coverage: 3.1 header (Task 10, no change); 3.2 tabs (9, 10); 3.3 progress (9, 10); 3.4 card (10); 3.5 Then (9, 10); 3.6 whole list (11); 3.7 sections and Tomorrow leave (10; the engine's `tomorrow` stays); 4.1 and 4.3 (7, 10); 4.2 and 4.4 (1 to 5); 5.1 icons (8, 10); 5.2 signs (8); 6 words (8, 9, 10, 12); 7 approved rules (12); 9 verification (each task, 12).
- The Docker images group (spec 4.2, last point) is not built here; its own plan keeps Ignore on one entry.
- Types used across tasks: `edb.ThingMark`, `edb.ThingFlaw`, `thingMarkState`, `things.Ignored`, `IgnoredThing`, `PendingIgnore`, `MarkRunning`, `UrgencyTab`, `CardWindow`, `ReasonSign`, `IconSource`, `CardLine`, `ReasonGroup`, `IgnoredRow`.
