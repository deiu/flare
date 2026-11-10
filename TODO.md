# Flare: what is left

Date: 2026-11-10. This file holds the work that is not done yet, and the build notes that until now lived only in the git-ignored folder `.superpowers/` of one Mac. A new session reads `AGENTS.md`, then `docs/DECISIONS.md`, then this file. `docs/DECISIONS.md` section 1, "Next", stays the order of the owner's checks; this file adds what an agent needs to build the rest. Remove a section when its work is done, and delete the file when it is empty.

## 1. The popover redesign: Tasks 6 to 12

- Spec: `docs/superpowers/specs/2026-11-10-popover-redesign-design.md` (approved by the owner on 2026-11-10).
- Plan: `docs/superpowers/plans/2026-11-10-popover-redesign.md` (approved on 2026-11-10, with the changes of R536, R538 and R543).
- Run it subagent-driven, as `AGENTS.md` and `.claude/CLAUDE.md` say: one implementer per task, a review on Opus after each task, a scoped re-review after each fix, and one final review of the whole change before the owner's check (`docs/QA.md` section 4o, which Task 12 writes).
- Model routing of the owner: Sonnet for a task built against the plan, Opus for the reviews and for a task that is hard even with the plan (Tasks 7, 9 and 10 are the ones most likely to need Opus).

### 1.1 State

| Task | State | Commits |
|---|---|---|
| 1. The `thing_marks` table (`internal/edb`) | Done, reviewed | `de394d6` |
| 2. Ignore a thing, apply its marks in a scan (`internal/engine`) | Done, reviewed | `6c8bca8` (refactor), `83ad08b`, `6a64b9a` |
| 3. An ignore follows its thing to a new ID | Done, reviewed | `952ea95`, `483581c` |
| 4. The scan output lists the ignored things | Done, reviewed | `aa94db1`, `92e99cd` |
| 5. `flare-engine mark --thing`, `--app`, `--remove` | Done, reviewed | `9cf4c01`, `c4a6a0c` |
| 6. The app reads `ignored` and `progress` and runs the mark commands | Done, reviewed | `2e27000` |
| 7. Pending ignores, Undo, retry after a locked engine | Done, reviewed | `5a870bc`, `5fcf4e7` |
| 8. Short effort words, reason signs, app icons | Done, reviewed | `2b91d35`, `b7e1d44` |
| 9. Tabs, card window, progress, icon count (presenter) | Done, reviewed | `2ede934` |
| 10. The main view and the app wiring | Done, reviewed | `77cda19`, `074aadb` |
| 11. The whole list and the ignored list | Done, reviewed | `3816e76`, `7b970cf` |
| 12. Docs (rulings R534 to R552, QA 4o, DECISIONS, UI README, AGENTS.md) | Not started | |

The engine part is complete: an app that runs the new engine can already ignore and show again from the command line; nothing in the app uses it yet.

### 1.2 What Tasks 1 to 5 made (the real names, for the briefs of Tasks 6 to 12)

- `internal/edb/thingmarks.go`: `type ThingFlaw struct{ ThingID, FlawID, Place string }`; `type ThingMark struct{ ThingID, FlawID, Place, Reason string; Date time.Time; Tier string; Facts json.RawMessage; Keys []string }`; `AddThingMarks`, `ThingMarks`, `DeleteThingMarks(thingID) (int64, error)`, `UpdateThingMarks(carry map[string]string, keys map[ThingFlaw][]string)`. The table is made with `CREATE TABLE IF NOT EXISTS`; the schema version stays 6.
- `internal/finding/key.go`: `MarkPlace(f Finding) string`, the place of a row: the finding kind, the ecosystem and the name (after `FormulaIdentity`), plus the lock file place of a code package and the Dockerfile path of a base image. It never holds a version, an image digest or a versioned Cellar path.
- `internal/engine/thingmarks.go`: `IgnoreThing(o Options, thingID, reason string) error`, `UnignoreThing(o Options, thingID string, alsoAgent bool) error`, `expandThingMarks`, `followThingMarks`.
- `internal/engine/marks.go`: `applyMarks(db, fs, follow bool) (active, marked []finding.Finding, state thingMarkState, err error)`. `Run` passes `follow` true and stores the follow only in a recording scan; `Summary` passes false.
- `internal/things/ignored.go`: `type Ignored` with the JSON names `id`, `place`, `kind`, `name`, `location`, `when`, `ignored_at`, `by_agent`; `IgnoredThings(marked, shown)`. `finding.Output.Ignored` is `json:"ignored"`, `[]` by default. The engine `cacheVersion` is 25.
- `cmd/flare-engine/mark.go`: `mark --app --thing <id> --reason <text>` and `mark --app --thing <id> --remove`. Exit codes: 0 done (also a remove with nothing to remove), 3 locked, 5 not the app (the R189 check runs right after the flag parse, so a shell `--app` writes nothing) or not confirmed, 64 usage or a bad thing ID, 1 any other failure. `--app --remove` also removes the agent's key marks on the thing; a remove from a terminal (typed yes) keeps them.

### 1.3 Rulings made during the build (Task 12 writes them to `docs/superpowers/rulings.md`)

Task 12 writes R534 to R552 as the plan says, with these changes and additions:

- **R535, changed twice.** The owner (2026-11-10, "bring it back"): a flaw in a lock file that the ignore did not see brings the thing back. Then the Task 2 review found that a new package with the same flaw ID stayed hidden (for example `python@3.13` after an ignore of Homebrew with `python@3.12`). Ruling: the place of a row is `finding.MarkPlace` (section 1.2), so a new package or a new file with the same flaw brings the thing back, and a new version of a package that the ignore saw stays hidden. The "kind" in the place is the finding kind, not the component kind, so a Homebrew runtime and its formula agree. Cost if wrong: a package that is renamed brings the thing back once.
- **R537, additions.** The summary does not follow an ignore (`follow` false): it reads only active saved findings, so every fully ignored thing would look like an orphan. In memory, the old rows that gave a copy are dropped, so a dry scan agrees with the scan after a recording scan. `state.keys` holds only the findings that the row itself hides. No `UpdateThingMarks` call when nothing changed. A finding that a key mark hid before the ignore is in no row's keys, so its thing does not follow to a new ID and shows again (the safe side).
- **R538, addition.** `UnignoreThing` with a database but no saved scan deletes the rows and returns nil. With no `engine.db` at all, `mark --thing --remove` exits 1, not 0; the app cannot reach this case, because it has a database before it can ignore.
- **IgnoreThing:** a thing whose keys give no finding (neither saved nor stored) stores no row and returns nil (doubt shows the thing). A row's first `keys` are all keys of its (flaw, place) group at ignore time.
- **edb:** `UpdateThingMarks` carries in sorted new-ID order, deletes only an old ID that gave a row, and a keys update of a missing row is a no-op.
- **Output (R540):** a hidden-tier marked finding gives no `ignored_at` and no `by_agent`.
- **R547, Task 7 (pending ignores, `app/Sources/FlareKit/Ignore/`).**
  - Each entry also keeps the finding keys of the thing at the press (`findingKeys`). A `toWrite` entry whose next scan result lists the thing with a key that the press did not hold is dropped with no write and no note, because `mark --thing` reads the keys of the newest saved scan and a retry would mark a flaw that the person never saw. An entry stored before the keys loads with none and drops (the safe side). Cost if wrong: an ignore pressed during a scan is lost once when that scan changed the thing.
  - A remove that waited for a lock (`toRemove`) runs in `scanEnded` after the reconcile. On done, when that result lists the thing in `ignored` (or the result has no output), the entry becomes `removed(at: now)` and one scan starts; else the entry goes. A locked Show again adds a `toRemove` entry.
  - A failed Show again or Undo adds no entry, and a failed Undo of `written` keeps it `written` (the marks are still there). **This narrows R547** ("any failure but a lock drops the entry"); say so to the owner. Note: "Flare could not show <name> again." plus the engine's reason. The failure note of an ignore has the same form.
  - The timer of a note clears only its own note. `ignoreReason` uses a Gregorian calendar in the time zone of the calendar it gets, with ASCII digits. A retried write names the date of the press.
  - "Started after" is strictly after. A `scanEnded` with no `scanStarted` proves nothing by time. Waiting writes and removes run after any result and stop at the first lock.
  - An Undo pressed while the marks are being written drops the entry, and the marks are removed again when the write ends. An Undo whose entry a scan already settled runs Show again. A retried write shows no "<name> ignored" note; a locked ignore shows it with Undo.
- **Pending states in the presenter (Task 9).** `toWrite` and `written` hide their thing from the tabs, the count, the icon and the progress M; `toRemove` and `removed` hide nothing and take their thing out of the ignored list. K of the progress line counts each thing once.
- **R542, Task 9.** The first result compares with empty tabs; a scan after the saved result compares with the saved result. A cleared choice shows the most urgent tab with things (R542), not the tab that got the new thing (spec 3.2 says "that tab"): say so to the owner. `setPending` never runs the tab rule, so an Ignore of the last Urgent thing leaves Urgent shown with its empty block.
- **R543, Task 9.** After an Ignore on a stepped card, the card keeps its index (clamped), so it shows the next thing. `showOnCard` of a thing in another tab chooses that tab. The presenter keeps the time of the last result and never reads the clock.
- **R544, narrowed (Task 10).** The card shows no step lines for an action whose code is `check_advisory`, and for any other action it leaves out a step line that holds an ID of the thing's flaws or "://"; a command is never left out, and the steps that show are numbered with no gaps. Why: the engine's advisory step names a record ID or a link, and the main view never shows vulnerability IDs. Cost if wrong: an advisory card shows no steps. Say to the owner that this narrows R544.
- **Task 10, wiring.** `IgnoreController` gets a Gregorian calendar in the Mac's time zone. After an Undo, `showOnCard(id)` runs only when the thing is back in the shown tab, so no tab choice is made for the person. `Route.ignored` had a header only and `TimeList` had `urgent`, `thisWeek` and `later`; Task 11 built the rows of `.ignored` and replaced `TimeList` with `.list(UrgencyTab)`.
- **R552, Task 11.** The group of the not sure things has the title "Not sure" (the sign's words), because the group mixes reason codes; other groups use the engine's reason label of their first thing. **This narrows R552** ("the engine's reason label"); say so to the owner. An ignored row has no icon. A thing that is both in the output's `ignored` and pending shows once. `ignoredRows` also leaves out output rows that a pending entry asks back. `ReasonPill` is gone; its color rule is `ReasonColor.of(_:)`.
- **R542, Task 9 (also for the owner).** The tab rule compares with the tabs shown before the result, so a thing that comes back after its Tomorrow time counts as new and clears the choice.
- **R546, Task 8.** `IconSource` is `Sendable`. The shared tile is `GlyphTile`; `ThingTile` adds the severity square for the detail view, and `ThingIcon` falls back to `GlyphTile` with no square.

### 1.4 Notes for Task 12

- Task 12: the `app/` row of `AGENTS.md` must name `Ignore/`; `docs/QA.md` (about line 303) still has the old VoiceOver words "things today"; section 4o says that the words changed.
- The plan's text of R535 says only "the lock file"; the code uses `MarkPlace`. Task 12 writes the ruling of section 1.3, not the plan's text.
- The first recording scan after the update to `cacheVersion` 25 reads every input again and records no done rows (R541). QA 4o says so.

### 1.5 Parked points (no task owns them; do them as small commits after Task 12, or drop them)

- `savedThings` in `internal/engine/thingmarks.go` repeats the read of the saved scan in `Tomorrow`: one refactor commit (`docs/conventions/one-change-at-a-time.md`).
- Tests: a table test of Task 1 branches on the case name (`tests-check-meaning-not-words.md`); a row name of `internal/things/ignored_test.go` names a cause the function never sees.
- Comments: the `DeleteThingMarks` comment says what, not why.
- Safe-side gaps, accepted: keys of ignored rows are written again on every recording scan; a split thing copies all rows to each part (R537); orphan rows that nothing follows stay in the table.

## 2. The Docker images group

- Spec: `docs/superpowers/specs/2026-11-10-docker-group-design.md` (approved on 2026-11-10, with section 6, points 1 to 9). The owner chose layout A of the mockup (repos first: Dockerfiles by repo and `FROM` line, then running containers, then unused images).
- Next step: a plan (`superpowers:writing-plans`), after the popover redesign, because its row and its group view live in the new popover.
- Points for the plan:
  - Ignore acts on one entry of the group, never on the whole group (popover spec, section 4.2).
  - Point 1 of section 6 moves the Dockerfile findings out of the repo things. An ignore of a repo thing that covered those findings does not follow them (the repo thing still exists, so it is no orphan, R537); they show again in the group once. Say so in a ruling, or add a follow by finding key.
  - "Skip this version" is dropped; Ignore replaces it (owner, 2026-11-10).

## 3. Scans that follow events

- Spec: `docs/superpowers/specs/2026-11-10-event-scans-design.md` (approved on 2026-11-10).
- Next step: the builder check of the brainstorming skill, then a plan. It goes after the Docker group, because it touches the schedule, the General tab and the Health tab only.
- Points for the plan: a new engine command for the manifest check (for example `flare-engine feed-check`, exit 0 when the feed is newer, 2 when not), so the app never speaks HTTP; FSEvents on `/Applications`, `~/Applications`, the Homebrew Cellar and Caskroom and the chosen code folders, with 60 seconds of quiet time; the Docker event stream when Docker runs; one safety scan a day; the switch "Scan when something changes" (on by default). The pending ignores of the redesign (Task 7) write their marks after a scan ends and start no extra scan; keep that when events start scans.

## 4. Small follow-ups (no design needed; `docs/DECISIONS.md`, Next, item 15)

- The image scan maps the Debian source `shim-signed` to `shim`, which `feed.LeftOutSource` names, as R523 does for `linux-signed-<arch>`. `grub2` and `fwupd` are not filtered, so their signed sources need nothing.
- `TestOSVStopsReadingEarly` in `internal/source/osv` sleeps (`docs/conventions/unit-tests-do-not-sleep.md`).
- `TestReplaceEPSSBatch` failed once on wall time (5.03 s against 5 s) in a plain `go test ./...`.

## 5. The owner's checks and the watch list

- The feed workflow is the one writer of the public feed since 2026-11-10 (seq 35, run 42842255415), with two runs a day at 05:17 and 17:17 UTC (commit `a325cec`). The Docker service on the second Mac is stopped: it is the fallback only (`deploy/ci/README.md` section 6). Never start it while the workflow runs.
- Watch the first scheduled runs. A failed run sends GitHub's email; `deploy/ci/README.md` section 5 says what each message means. The cache of the state is about 477 MB (the README says about 125 MB), so check the restore and save times of a few runs (`deploy/ci/README.md` section 3, step 7: the job minus the run step must stay well under 20 minutes; the first run took about 5.5 minutes).
- The handover steps are done: the key check passed on 2026-11-10 (a scan after the run showed no key error), and the copy `~/flare-state-export` is deleted.
- Feed noise filters (`docs/QA.md` section 4n): steps 6 to 9 (the scan, the progress, a malicious package, the harness). The Debian shards and `epss` keep their old snapshots and get smaller at their next snapshot, by 2026-11-16 at the latest.
- The other items of `docs/DECISIONS.md` section 1, "Next", and section 4 (the decisions that wait for the owner) stay as they are, for example the embed of the feed URL (item 6) and the key on the other Mac (item 11).
