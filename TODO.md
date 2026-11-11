# Flare: what is left

Date: 2026-11-10. This file holds the work that is not done yet, and the build notes that until now lived only in the git-ignored folder `.superpowers/` of one Mac. A new session reads `AGENTS.md`, then `docs/DECISIONS.md`, then this file. `docs/DECISIONS.md` section 1, "Next", stays the order of the owner's checks; this file adds what an agent needs to build the rest. Remove a section when its work is done, and delete the file when it is empty.

## 1. The popover redesign: built, waiting for the owner's check

- Built, reviewed and pushed on 2026-11-10: Tasks 1 to 12 of `docs/superpowers/plans/2026-11-10-popover-redesign.md`, the final review of the whole change and its one fix wave (`67fe2d2`, `2ed2b7f`: an ignore from the app sends the keys the person saw, `--seen`, and exit 7 means the thing changed; Show again also removes the rows that a dry scan followed). Go, Swift and Docs pass.
- The rulings of the build are in `docs/superpowers/rulings.md`, section "Popover redesign (plan 2026-11-10)", R534 to R552 with their additions. Those that change or narrow an approved rule are named there and in `docs/DECISIONS.md` (items 18 and 19).
- **Owner:** run `make app` and `make install`, then `docs/QA.md` section 4o. The first scan after the update is slow and counts nothing as done (R541).

### 1.1 Parked points of the redesign (small commits, or drop them)

- `savedThings` in `internal/engine/thingmarks.go` repeats the read of the saved scan in `Tomorrow`: one refactor commit (`docs/conventions/one-change-at-a-time.md`).
- Tests: a table test of Task 1 branches on the case name (`tests-check-meaning-not-words.md`); a row name of `internal/things/ignored_test.go` names a cause the function never sees.
- Comments: the `DeleteThingMarks` comment says what, not why.
- Safe-side gaps, accepted: keys of ignored rows are written again on every recording scan; a split thing copies all rows to each part (R537); orphan rows that nothing follows stay in the table.
- The `--seen` help text of `flare-engine mark` says "required with --app", but `--app` with no `--seen` exits 7, not 64: fix the words.
- A refused ignore (exit 7) starts no scan, so a second press is refused too until the next scan. A small follow-up: start one scan after the `changed` result.
- The `changed` case of `CommandResult` adds a branch to `FoldersModel` and `AgentModel` that never runs.
- Deferred minors of the task reviews, none blocking: a weak all-clear render test, no test of the scan start and end order in `FlareApp`, the icon lookup is not cached, O(n²) row lookup in the whole list, no words in an empty ignored list, the Ignored heading padding.

## 2. The Docker images group: built, waiting for the owner's check

- Built, reviewed and pushed on 2026-11-11: Tasks 1 to 12 of `docs/superpowers/plans/2026-11-10-docker-group.md`, the final review of the whole change (engine and app) and its one fix wave (`549ebd7`, `8fb76fc`, `9311dd9`: an image is unused only when this scan read and understood every file that could use it). Go, Swift (325 tests) and Docs pass. The engine `cacheVersion` is 26, the output `schema` 4, the app's `knownSchema` 4.
- The rulings are in `docs/superpowers/rulings.md`, section of the Docker group (R553 to R577, R579 to R583, with the additions of the build). Each approved rule that the build changes, and the owner's questions, are in `docs/DECISIONS.md` section 4, item 20.
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4p (it also covers the redesign's section 4o, which needs the same build). The first scan after the update reads every input again, records no done rows, and an image that looked unused before can count as used and alert once.
- **Owner decision (recommendation: b):** with the safe rules, one Dockerfile or Compose file anywhere under a folder that the walk skips (`node_modules`, `vendor/`, `build/`, `dist/`, `target/`, `testdata/`) keeps every image of that repo counted as used, so on a real Mac the "unused" state may rarely show. (a) Keep it. (b) Let the dependency folders (`node_modules`, `.pnpm-store`, `vendor/`, `.cargo`, `.rustup`, `managed_components`) not block the proof, because no one builds an image from another project's files; keep `build/`, `dist/`, `target/` and `testdata/` blocking. (b) also removes the cost of listing those folders on every scan (1.76 s for a `node_modules` of 184,000 files).

### 2.1 Left from the final review (small commits)

- Important, not a regression: in a `--folders` scan whose folder holds an owner folder, `unreadInSkipped` (`internal/inventory/docker/dockerfile.go`) stops at its first hit outside the owner folder, so an image used only by `proj/vendor/y/Dockerfile` can be proven unused. Fix: in a `--folders` scan, give the proof only to an owner folder that is a root of the walk. The same class: an owner folder under `~/Library` in a `scan --folders ~` counts as read in full.
- Still not read as Dockerfiles or Compose files: `Dockerfile_*`, `*.containerfile`, and Compose files that need `-f` (`docker-compose-prod.yml`). Folders that the walk skips by path under a chosen home (R574) are not listed.
- The listing of skipped folders has no cap and no context (cancel); see the owner decision above.
- Deferred minors of the task reviews, none blocking: from the final review: the MCP `not_pulled` list can repeat a FROM line once per stage; `ShownDockerGroup` flaw counts no view reads; a few test gaps); from the task reviews of Tasks 2 to 11 (no engine test of a `--folders` scan of the owner folder; the label check matches whole labels; one row per stage of `not_checked`).

## 3. Scans that follow events

- Spec: `docs/superpowers/specs/2026-11-10-event-scans-design.md` (approved on 2026-11-10).
- Plan: `docs/superpowers/plans/2026-11-11-event-scans.md` (written on 2026-11-11 by an agent, `74627a6` and `d786815`; 9 tasks; rulings R584 to R598; the owner has not read it). Engine commands `feed-check` (exit 0 newer, 8 not newer), `watchlist` and `docker-events` (exit 9 when Docker is off), then the app (FSEvents with 60 s of quiet, the scheduler, the feed check every 30 minutes, the daily safety scan in place of the 4-hour timer, the switch, the Health words), then docs.
- State: a fresh reviewer checked the plan before the build (8 Important points, all settled in `d786815`). The build runs subagent-driven, as for the Docker group; Tasks 1, 4, 6 and 7 likely need Opus.

| Task | State | Commits |
|---|---|---|
| 1. The manifest check | Done, reviewed | `0f5727c`, `cfd0433` |
| 2. The watch list and the names that count | Done, reviewed | `c02da33`, `7ee5767`, `56c7ac2` |
| 3. The Docker event stream | Done, reviewed | `a8b7b90`, `edf6d2f` |
| 4. The scheduler merges, queues and keeps a daily scan | Done, reviewed | `3f3b779`, `0ff2118` |
| 5. The engine commands in the runner | Done, reviewed | `7edea64`, `3d8c23f` |
| 6. The watch rules and the FSEvents source | Done, reviewed | `b354770` |
| 7. The event watch | Done, reviewed | `78cd29a` |
| 8. The switch, the reason line and the wiring | Done, reviewed | `c87a8ae` |
| 9. Docs | Done, reviewed | `384dbd6`, `f3151bb` |

- Rulings made during the build (Task 9 writes them): Task 1: on a 304 the check does not verify the stored manifest again (one request, R585); cost: after a key change it says "not newer" until the next sync. Task 2 for Task 6: FSEvents gets no exclusion that holds a chosen code folder, and `classify` lets the deepest code folder win, so a chosen folder inside `~/Library` (iCloud Drive) still gives events; the token format of `watch-cases.json` is a path or `<token>:<rest>` with `app0`, `app1`, `code0`, `code1`. Task 4 (R593): after a failed scan a retry is owed 30 minutes after it, and a scan in between never moves it later; the daily summary waits for a queued scan. Task 8 must call `scheduler.woke()` from the wake observer (nothing calls it yet).
- The owner questions below move to `docs/DECISIONS.md` section 4 in Task 9. **Owner questions from the plan:** with the 4-hour timer gone (R593), a change of macOS, Safari, a runtime or an extension can wait up to 24 hours for a scan (the spec watches only apps, Homebrew, code and Docker); the header can say "Checked 20 hours ago" on a healthy Mac (R594); a container start or stop starts no scan.

## 4. Small follow-ups (no design needed; `docs/DECISIONS.md`, Next, item 15)

- The image scan maps the Debian source `shim-signed` to `shim`, which `feed.LeftOutSource` names, as R523 does for `linux-signed-<arch>`. `grub2` and `fwupd` are not filtered, so their signed sources need nothing.
- `TestOSVStopsReadingEarly` in `internal/source/osv` sleeps (`docs/conventions/unit-tests-do-not-sleep.md`).
- `TestReplaceEPSSBatch` failed once on wall time (5.03 s against 5 s) in a plain `go test ./...`.

## 5. The owner's checks and the watch list

- **Urgent (2026-11-11): the feed workflow restores an old state.** Run 42914312276 (scheduled, 2026-11-10 22:24 UTC) restored `states/20261110T151305Z-manual.tar.zst` (seq 34), so the pipeline stopped with "the bucket is at seq 35 but this run would be seq 35" and published nothing. Run 42842255415 had saved `states/20261110T151939Z-42842255415-1.tar.zst` (seq 35) and moved `current` to it at 15:19:58 UTC; something wrote `current` back to the manual archive before 22:25 (`state.sh` cannot do that). The failed run then saved a seq-34 copy and moved `current` to it. With `FLARE_STATE_KEEP` 3, the second failed run after it deletes the seq-35 archive. **Owner:** disable the workflow (`gh workflow disable feed.yml`), check the last-modified time of `current` in R2, extract the seq-35 archive into an empty folder and `state.sh put` it (`deploy/ci/README.md` section 3), then enable the workflow again. The workflow is disabled since 2026-11-11 (by the owner). Built on 2026-11-11 with the owner's go: `flare-pipeline` exits 6 when the bucket holds a newer feed, and the workflow then saves no state (`c57ddf9`, `4911f5b`, ruling R578). Docker group Task 12 numbers any new ruling from R579.

- The feed workflow is the one writer of the public feed since 2026-11-10 (seq 35, run 42842255415), with two runs a day at 05:17 and 17:17 UTC (commit `a325cec`). The Docker service on the second Mac is stopped: it is the fallback only (`deploy/ci/README.md` section 6). Never start it while the workflow runs.
- Watch the first scheduled runs. A failed run sends GitHub's email; `deploy/ci/README.md` section 5 says what each message means. The cache of the state is about 477 MB (the README says about 125 MB), so check the restore and save times of a few runs (`deploy/ci/README.md` section 3, step 7: the job minus the run step must stay well under 20 minutes; the first run took about 5.5 minutes).
- The handover steps are done: the key check passed on 2026-11-10 (a scan after the run showed no key error), and the copy `~/flare-state-export` is deleted.
- Feed noise filters (`docs/QA.md` section 4n): steps 6 to 9 (the scan, the progress, a malicious package, the harness). The Debian shards and `epss` keep their old snapshots and get smaller at their next snapshot, by 2026-11-16 at the latest.
- The other items of `docs/DECISIONS.md` section 1, "Next", and section 4 (the decisions that wait for the owner) stay as they are, for example the embed of the feed URL (item 6) and the key on the other Mac (item 11).
