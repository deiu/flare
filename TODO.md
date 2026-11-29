# Flare: what is left

Date: 2026-11-11. This file holds the work that is not done yet, and the build notes that until now lived only in the git-ignored folder `.superpowers/` of one Mac. A new session reads `AGENTS.md`, then `docs/DECISIONS.md`, then this file. `docs/DECISIONS.md` section 1, "Next", stays the order of the owner's checks; this file adds what an agent needs to build the rest. Remove a section when its work is done, and delete the file when it is empty.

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

## 3. Scans that follow events: built, waiting for the owner's check

- Built, reviewed and pushed on 2026-11-11: Tasks 1 to 9 of `docs/superpowers/plans/2026-11-11-event-scans.md`, the final review and its one fix wave (`bb6c66f`, `bd1135b`, `4edca58`). Go, Swift (369 tests) and Docs pass.
- The rulings are in `docs/superpowers/rulings.md` (R584 to R602, with the additions of the build); the approved rules that change and the owner's questions are in `docs/DECISIONS.md` section 4, item 21. Among them: the 4-hour timer is gone, so a change of macOS, Safari, a runtime, an extension or an open port can wait up to 24 hours; the header can say "Checked 20 hours ago" on a healthy Mac; while scans fail, a new feed waits for the owed retry (30 minutes), and up to 24 hours when that retry fails too.
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4q (with 4o and 4p, the same build).
- Left, small: the review minors not fixed (the wake order race, a cut Docker stream that gives one scan per feed tick, the exit codes 8 and 9 copied from Go with nothing tying them, `stop()` of the FSEvents source on the caller's thread, `reasonWords` (was `reasonLine`) in `Engine/`, a silent default in `SettingsView.init`).

## 3a. Agent dry run 3 fixes: built, waiting for the owner's check

- Built on 2026-11-11 and merged into `main`: Tasks 1 to 7 of `docs/superpowers/plans/2026-11-11-agent-dry-run-3-fixes.md`, the final review and its fix wave, rulings R603 to R622. Go, Swift and Docs pass. The engine `cacheVersion` is 28; the output `schema` stays 4.
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4r, and `docs/DECISIONS.md` section 4, item 22.
- Left, small: a pnpm lock file older than version 9 gives no parents (R615); the repo plan step notes do not repeat the moved-target step of R614 (the action has it).

## 3b. The dry run harness

- Built on 2026-11-11: `make dry-run` (`scripts/dry-run.sh`, `flare-harness dryrun`, `internal/dryrun`, `harness/dryrun/prompt.md`), plan `docs/superpowers/plans/2026-11-11-dry-run-harness.md`, rulings R623 to R640. README section 3, "A dry run of an agent", says how to run it.
- Not reproduced by a copy (R626): a repo that is the home folder or above, and a linked worktree checkout outside its repo folder. A run lists them in `baseline.json`.
- A copy does not carry the "Tomorrow" marks (`things_tomorrow` is emptied).
- Later, if useful: a compare of two runs (`problems.json` of each), and metrics from `transcript.jsonl`.

## 3c. Dry run 2 fixes: built, waiting for the owner's check

- Built on 2026-11-11 and merged into `main`: the fixes of every Flare problem of the report of dry run 20261111T143001Z (`~/.flare-dry-run/runs/20261111T143001Z/work/report.md`, with its sort in `triage.md`): P1 to P5, P7, P14 and P17 (rulings R641 to R649), then P6, P10 to P13, P15, P16, P18 and P19 (rulings R650 to R658). P8 and P9 were the harness (R640). Go, Swift and Docs pass. The engine `cacheVersion` is 30; the cvelist converter version is 3, so the next feed run converts every record again.
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4s, and `docs/DECISIONS.md` section 4, item 24.
- Left: the owner's choice of how to show worktrees of other branches (P6, R654 labels them only). The action of a holder such as vitest is not raised, only its plan step (R645). A `before V` version text next to a `<` text of another branch still gives a range (R649 covers only two `before` texts).

## 3d. Check again: built, waiting for the owner's check

- Built and reviewed on 2026-11-16: Tasks 1 to 7 of `docs/superpowers/plans/2026-11-16-check-again.md` (the merge of one checked area, `flare-engine scan --merge`, the agent's stamp and `area_scans`, the result of a check, the check queue of the scheduler, the check controller and the card, the detail view and the held cards). Task 8 wrote the docs. Rulings R671 to R675, in `docs/superpowers/rulings.md`, section "Check again (2026-11-16)".
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4ad (steps 1 to 8; step 8 is the time of a check of the code area).
- Left from the reviews (small commits, or drop them): `placeUnread` keeps whole-ignored marks only for failed areas, `docker_not_running` and the folder reasons, not for an error line that covers a path (`merge.go`); `--format text --merge` prints the merged errors and not `check.errors`, which set the exit code; `Run` returns an error when `mergeArea` fails after a `--notify` check recorded its notifications (a bug-only path; R42 prefers an error line); no test for a check that arrives while another check runs, and none for a check that does not use up the owed retry (`Scheduler.swift`); the comments of `Scheduler.swift` say "scan" where they mean "full scan"; the summary loop can ask for one extra full scan while a check is queued; two presses of one area in one turn give two runs, and the buttons are disabled while a check shows; two card checks of different things that finish in turn overwrite `held` (the last wins, untested); the call `dismissHeld()` in the Ignore closure has no unit test.

## 3e. Docker pull advice: built, waiting for the owner's check

- Built and reviewed on 2026-11-16: Tasks 1 to 6 of `docs/superpowers/plans/2026-11-16-docker-pull-advice.md` (the tag time from the image inspect, `ApplyPullAdvice` with rule 1 and rule 2, the Docker entry words and efforts, the first sight table `image_flaws_shown`, and the short effort words in the app). Rulings R686 to R689, in `docs/superpowers/rulings.md`, section "Docker pull advice (2026-11-16)".
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4ag (steps 1 to 7; step 1 is the `golang:1.25` case, and step 2 shows whether a pull that says "Image is up to date" moves the tag time, which R688 depends on).
- Left from the reviews: the image inspect loop does not stop on `ctx.Err()` between images (`internal/inventory/docker/client.go`); the condition at `use_test.go:254` is hard to read.

## 3f. Chrome milestone bound: built, waiting for the owner's check

- Built on 2026-11-17: the cvelist converter reads `before [Blink] M<N>` for the product `chrome` as the bound N (converter version 4). Ruling R708, in `docs/superpowers/rulings.md`, section "Chrome milestone bound (2026-11-17)".
- **Owner:** after the next run of the feed workflow, `make app`, `make install`, then `docs/QA.md` section 4aj (Chrome and Arc have no finding for CVE-2011-2335).

## 3g. Chrome data folder: built, waiting for the owner's check

- Built on 2026-11-17: a Chrome folder that the extension scan has no permission to list gives the not checked reason `browser_data_not_readable` and no error line; the engine store keeps the stored findings and inputs under it (`withoutUnreadMac`), and the things there keep the reason and are never done (`blocksDone`); Check again says "could not check". Ruling R709, in `docs/superpowers/rulings.md`, section "Chrome data folder (2026-11-17)".
- Built on 2026-11-17: the bottom line of the popover says "Flare cannot read Chrome's data, so it did not check the Chrome extensions." with "Learn more", at the lowest place and only in the main view (`BottomMessage.notChecked`, ruling R712) (changed by R766: new words and "Open Settings").
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4ak (steps 1 to 6; step 3 checks the bottom line; step 4 needs Full Disk Access for Flare).
- Left (each a change of its own): a Firefox folder that Flare cannot read is skipped with no word (`firefoxProfiles`, `regularFile`). Fixed on 2026-11-17 by R710 and R711 (section 3h): `neededShards` did not ask for the shard `flare-browser-extension`, and `mapping/products.yaml` had no `browser_extension` product.

## 3h. Browser extension data: built, waiting for the owner's check

- Built on 2026-11-17: a scan syncs the shard `flare-browser-extension` when the Mac has a Chrome extension or a Firefox add-on (`neededShards`), and a stale one keeps only the findings of browser extensions (`globalShard`). `mapping/products.yaml` has 16 `browser_extension` products, with the source of each ID in a comment. Rulings R710 and R711, in `docs/superpowers/rulings.md`, section "Browser extension data (2026-11-17)". The golden case `browser-extension-on-chrome` tests the conversion.
- **Owner:** after the next run of the feed workflow, `make app`, `make install`, then `docs/QA.md` section 4al.
- Left (each a change of its own): the card names an extension by its product ID ("Update hoppscotch-extension to 0.35"; a Low record, such as those of Dark Reader, gives no card); an update of an extension has no steps; a Firefox version with letters is not comparable with the same numbers without letters; Edge and Safari extensions are not scanned; the records of LastPass, 1Password, MetaMask and other extensions are "n/a" with no CPE, so no mapping can reach them.

## 3i. Scan now icon: built, waiting for the owner's check

- Built on 2026-11-17: "Scan now" in the main header of the popover is the arrow icon `arrow.clockwise` in the plain look of the gear (`ScanNowIconButton`), with the tooltip "Scan now"; the arrow turns while a scan runs, and says "Scanning…" with Reduce motion on. The Health tab keeps `ScanNowButton` with words. Ruling R713, in `docs/superpowers/rulings.md`, section "Scan now icon (2026-11-17)".
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4am (steps 1 to 4).

## 3j. Dry run 4 fixes: built, waiting for the owner's check

- Built on 2026-11-17: the fixes of every problem of the agent dry run of 2026-11-17 (`~/.flare-dry-run/runs/20261117T101529Z/work/report.md`), plan `docs/superpowers/plans/2026-11-17-dry-run-4-fixes.md`, Tasks 1 to 5, rulings R714 to R728. Task 1 (P1, P8): `first_command` with its step and tier, `urgent_step`, the effort of a plan with more than one command, the plan steps in `flare_update`. Task 2 (P2, P3, P5, P6, P7): one target for a lockstep holder, checked against the feed, `via_all`, the test and build checks, the cooldown notes, and by owner decision the `cooldown_commands` with `--before` (R728, `docs/QA.md` section 4an). Task 3 (P4): `not_recorded`, `done_update` and `since_last_scan`. Task 4 (P9): the bundled package and other system notes. Task 5: the temporary folder of the dry run agent is in the run (R714).
- **Owner:** check rulings R714 to R728 (`docs/DECISIONS.md` section 4, items 36 to 39; R716 changes the effort rule that the owner approved), decide items 37 and 39, do `docs/QA.md` section 4an, and on the next `make dry-run` check that the self-test says that `$TMPDIR` is in the run.

## 3k. Dry run 5 fixes: built, waiting for the owner's check

- Built on 2026-11-17: the fixes of P3, P5 and P6 of the agent dry run of 2026-11-17 (`~/.flare-dry-run/runs/20261117T141117Z/work/report.md`), at the owner's request; rulings R729 and R730. P3: a local build of the containerd image store is built (from the image's `Identity`), never pulled, and gets the Compose rebuild of its service when a container proves it; `cacheVersion` is 32. P6: the agent tools name the base images that were not checked in a repo. P5: the `flare_updates` description says that `progress` counts the Today updates only. P1, P2, P4, P7, P8 and P9 stay open: the owner chose to leave them for now.
- **Owner:** check rulings R729 and R730 (`docs/DECISIONS.md` section 4, item 40; R729 changes R575), and do `docs/QA.md` section 4ao.

## 3l. Releases: 0.1.0 and 0.1.1 released, the updater proven

- Built on 2026-11-16 on the branch `ui-redesign-and-releases`, and merged into `main` on 2026-11-18: the plan `docs/superpowers/plans/2026-11-16-releases.md`, Tasks 1 to 9 (the update keys of a release build, Sparkle in the app, the record and the appcast, the upload tool, the homepage in `site/`, the release build script, the skill `/release` and `docs/RELEASES.md`). Rulings R677 to R683 and R741 (R708 on the branch). The merge kept main's homepage and its pictures, not the branch's changes to them.
- **Done (2026-11-18):** the one-time steps of `docs/QA.md` section 4ae, Part A; 0.1.0 released (tag `v0.1.0`), installed by the owner, then 0.1.1 released (tag `v0.1.1`), and the owner updated the installed 0.1.0 to 0.1.1 with "Check for updates" in About: the updater is proven. The notary profile `flare-notary` is not seen by `security find-generic-password` on this Mac, but both builds notarized with it.
- **Done (2026-11-18):** the Pages project `flare` (`flare-2mm.pages.dev`) serves `site/` of `main` at `https://flarescan.dev`. The served page equals `site/index.html` byte for byte (so no Email Address Obfuscation or other script was added), it has the two headers of `site/_headers`, and http goes to https. An address that does not exist gives the homepage with status 200, because `site/` has no `404.html`.
- **Owner, next:** the browser checks of `docs/QA.md` section 4ae, Part B, step 12 (the network panel, Reduce motion, JavaScript off, the links).
- **Not built:** Task 10, the Intel build (R685), has not started. The words of the homepage (spec 4) are a draft for the owner. Since 2026-11-18 the homepage says "Apple silicon", because a release has no Intel build yet (final review I1).
- **Owner:** the notifications of R703 and the Docker line of the bottom line, which the same merge kept: `docs/QA.md` section 4ah (`docs/DECISIONS.md` section 4, item 51).

## 3m. The port of R696 to R701: built, waiting for the owner's check

- Built on 2026-11-18 after the merge of `ui-redesign-and-releases` (`1b9b8b1` for R696 to R698 in the popover, `b701a53` for R699 to R701 in Settings). The owner chose the six rulings; the builder calls are ruling R742 (`docs/DECISIONS.md` section 4, item 52).
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4ax.
- Not ported, by the owner's choice: R695, R702, R704 and R705.

## 3n. The welcome window: built, waiting for the owner's check

- Built on 2026-11-19: the welcome window of the first launch (spec `docs/superpowers/specs/2026-11-19-onboarding-design.md`, Tasks 1 to 7 of `docs/superpowers/plans/2026-11-19-onboarding.md`, the final review and its fix wave), rulings R744 to R747 (`docs/DECISIONS.md` section 4, item 54; R744 changes R191, and R745 changes when macOS asks about notifications). Go, Swift and Docs pass. No agent can launch the app, so nobody saw the window open.
- Changed on 2026-11-24: Flare shows its Dock icon while the welcome window is open, so that it comes to the front (R775, which changes R748; `docs/DECISIONS.md` section 4, item 63). Steps 1, 8, 11 and 17 of section 4az check it.
- Changed on 2026-11-24 after the owner's live test: "Back" on every page after the first, two privacy points in place of the count of the first scan on the Done page, and the agent access switch there. The welcome also shows no icons but the app icon and the menu bar picture, and its window is shorter (R776 to R781; `docs/DECISIONS.md` section 4, item 64). Part C of section 4az (steps 20 to 26) checks it.
- **Owner:** `make app`, `make install`, then `docs/QA.md` section 4az.

## 3o. The two-part panel: in build

- The owner said "Go" to the prototype `docs/design/ui/mockups-2026-11-28/` on 2026-11-28, then "Build without spec". The plan is `docs/superpowers/plans/2026-11-28-two-part-panel.md`; the rulings are R796 to R810; the points that wait for the owner are in `docs/DECISIONS.md` section 4, item 72.
- Coding subagents use Opus 5.5 with high effort (owner, 2026-11-28). A subagent never commits; the main session reads the renders, runs a review pass and commits. Nothing is pushed.
- State of the tasks (keep this line current): the plan and the rulings are written and committed; Tasks 0a and 0b (the rules and the shared view pieces moved out of the old view files) are committed; Task 1, the thin slice (the tokens, `PanelModel`, the shell, the rows and the pane of one app, in `Panel/`), is committed, and its render matches the prototype pictures; Task 2, the list column (groups, the Docker row, the held row, the progress line, the empty tab, the Ignored list, the no-code row), is committed; Task 3, the pane of one update (the header links, the reason box, "How to fix" with "Other fixes", the updated box, the flaws with the fold, the command box), is committed, with ruling R807; Task 4, the action bar and the results (Ignore with the note and "Undo", "Check again", the main button, "Next", the result blocks, the gone pane), is committed, with ruling R808; Task 5, the repo plan (the folders, the steps, the packages, the editor button in the header), is committed, with ruling R809; Task 6, the Docker group, is next. Notes from Task 5: `paneBody` gets a Docker case in Task 6 (the group falls to `paneFix` now), `CommandBox` needs its own `lineChars` for the width of an entry box, and the `reveal` of `Pane` scrolls an opened part into view; `EditorChooser.editors` runs on the main thread at each selection of a repo, so Task 8 (the arrow keys) keeps the list for each place in the state of `Pane` above the `.id`, drops the entry at a pick and clears it at a panel open; the delete task (Task 10) removes the old copies of `editorMenuWords`, `planPackagesShown`, `manifestHelp`, the Dependabot gate and the editor presses, the old click test `aFolderThatOpensDoesNotTakeTheFoldsOfTheFolderThatClosed`, and keeps or moves the row "a repo with a plan" of `ViewRulesTests.theCardCopiesThePromptOfItsDetailView`; for the owner's live list of Task 9: with Claude Desktop as the first editor the header and the action bar both say "Open in Claude" and open the same link, the editor menu, and the scroll to an opened step. Notes from Task 4: the presses are `pressCheckAgain` and `pressIgnore` in `Present/PanelPresses.swift`, and the keys of Task 8 call them (Return presses `PanelActions.main`, ⌘Z is the Undo of the note); `paneShown` gives `.nothing` for the first scan, an engine that needs an update and all clear, and Task 7 puts their panes there (after "Next" on a gone result in the all clear state the pane is blank until then); the delete task (Task 10) removes the old copies of the rules that the pane wrote again (`PopoverView.cardContext`, the tone rule of `BottomLineView`, `askedBack` in `PopoverView`) and the test `thePopoverGivesTheLineBackWhenTheNoteGoes`. Notes from Task 3: `Pane` calls `paneFix` and `paneLinks` for every thing, so Task 5 (a repo with a plan) and Task 6 (the Docker group) replace that for their kinds, and Task 5 moves the "Dependabot" link into the repo buttons; the copied prompt keeps its repo guard (`fixPromptActions`, R807 as changed on 2026-11-28), and the doc of `paneFix` must say so (it still names Task 9); stage 3 works out `paneCommandLineChars` again for the wider window. For Task 4: "Check again" calls `model.release(tab:)` and `model.recordPress(tab:row:checked:)` before `checks.check`, and "Ignore" calls `model.release(tab:)`. Notes for the delete task (Task 10): the head comment of `Views/Controls.swift` says "the new panel", and `MenuBar/PanelLeave.swift` names `PanelFit`; both sentences need new words then.
- **Open defect, blocks the switch task (Task 9):** a second review on 2026-11-29 found defects in the selection logic of the Task 4 commit `8f869c2` (the selection after "Check again" and "Ignore": `checkPressed`, `checkEnded`, `pending`, the one `press` in `Present/PanelModel.swift` and `Present/PanelPresses.swift`). Ruling R810 gives the new mechanism. It is built as its own commit after Task 6, with a failing test for each defect first, and a walk review of events reads it before the commit. No release has the defects, because the app does not reach the panel yet.
- Review rule since 2026-11-29: when a fix round after a review adds a new rule or a new file, a second, narrow review reads the fix before the commit.
- Until the switch task (Task 9) the app shows the old interface, and `main` can be released.
- Last on the list (owner, 2026-11-29; parked on 2026-11-28): stage 4 of the plan, the new homepage pictures (Task 19). It starts only when stages 1 to 3 are built and the owner has done the live checks of `docs/QA.md` for them and has no open point. Until then, after the delete task, `make site-images` writes only `agent.png`, and `site/images/` keeps the pictures of the old interface. The task is never pushed by an agent, because a push to `main` deploys `site/`.

## 4. The owner's checks and the watch list

- **The feed workflow restored an old state (fixed 2026-11-11).** Run 42914312276 (scheduled, 2026-11-10 22:24 UTC) restored `states/20261110T151305Z-manual.tar.zst` (seq 34), so the pipeline stopped with "the bucket is at seq 35 but this run would be seq 35" and published nothing. The cause was `state.sh put`. `read_pointer` wrote the old pointer into the file that held the new pointer. Thus each `put` uploaded the old pointer again, and `current` never moved after the handover. The last-modified time of `current` (22:26:12 UTC) was the time of the failed run's save. Fixed in `deploy/ci/state.sh`, with the test `TestStateSecondPutMovesThePointerToItsArchive`. An agent, with the owner's permission for this session, set `current` to `states/20261110T151939Z-42842255415-1.tar.zst` (seq 35, checked with `state.sh get`); the three archives stay in the bucket. Also built with the owner's go: `flare-pipeline` exits 6 when the bucket holds a newer feed, and the workflow then saves no state (`c57ddf9`, `4911f5b`, ruling R578). **Owner:** enable the workflow (`gh workflow enable feed.yml`), and check after two runs that the second one restored the archive of the first. Docker group Task 12 numbers any new ruling from R579.

- The feed workflow is the one writer of the public feed since 2026-11-10 (seq 35, run 42842255415), with two runs a day at 05:17 and 17:17 UTC (commit `a325cec`). The Docker service on the second Mac is stopped: it is the fallback only (`deploy/ci/README.md` section 6). Never start it while the workflow runs.
- Watch the first scheduled runs. A failed run sends GitHub's email; `deploy/ci/README.md` section 5 says what each message means. The cache of the state is about 477 MB (the README says about 125 MB), so check the restore and save times of a few runs (`deploy/ci/README.md` section 3, step 7: the job minus the run step must stay well under 20 minutes; the first run took about 5.5 minutes).
- The handover steps are done: the key check passed on 2026-11-10 (a scan after the run showed no key error), and the copy `~/flare-state-export` is deleted.
- Feed noise filters (`docs/QA.md` section 4n): steps 6 to 9 (the scan, the progress, a malicious package, the harness). The Debian shards and `epss` keep their old snapshots and get smaller at their next snapshot, by 2026-11-16 at the latest.
- The other items of `docs/DECISIONS.md` section 1, "Next", and section 4 (the decisions that wait for the owner) stay as they are, for example the owner's checks after the embed of the feed URL (item 6; the embed itself is done, 2026-11-12) and the key on the other Mac (item 10).
