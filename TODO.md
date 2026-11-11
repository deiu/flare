# Flare: what is left

Date: 2026-11-10. This file holds the work that is not done yet, and the build notes that until now lived only in the git-ignored folder `.superpowers/` of one Mac. A new session reads `AGENTS.md`, then `docs/DECISIONS.md`, then this file. `docs/DECISIONS.md` section 1, "Next", stays the order of the owner's checks; this file adds what an agent needs to build the rest. Remove a section when its work is done, and delete the file when it is empty.

## 1. The popover redesign: built, waiting for the owner's check

- Built, reviewed and pushed on 2026-11-10: Tasks 1 to 12 of `docs/superpowers/plans/2026-11-10-popover-redesign.md`, the final review of the whole change and its one fix wave (`67fe2d2`, `2ed2b7f`: an ignore from the app sends the keys the person saw, `--seen`, and exit 7 means the thing changed; Show again also removes the rows that a dry scan followed). Go, Swift and Docs pass.
- The rulings of the build are in `docs/superpowers/rulings.md`, section "Popover redesign (plan 2026-11-10)", R534 to R552 with their additions. Those that change or narrow an approved rule are named there and in `docs/DECISIONS.md` (items 18 and 19).
- **Owner:** run `make app` and `make install`, then `docs/QA.md` section 4o. The first scan after the update is slow and counts nothing as done (R541).
- **Warning:** Docker group Task 8 raises the output `schema` to 4 and Task 10 raises the app's `knownSchema` to 4. Between those two commits a build of `main` gives an app that refuses the engine's output. Tasks 10 and 11 are done, so `main` builds a whole app again (the redesign and the Docker group); `docs/QA.md` gets the Docker check in Task 12.

### 1.1 Parked points of the redesign (small commits, or drop them)

- `savedThings` in `internal/engine/thingmarks.go` repeats the read of the saved scan in `Tomorrow`: one refactor commit (`docs/conventions/one-change-at-a-time.md`).
- Tests: a table test of Task 1 branches on the case name (`tests-check-meaning-not-words.md`); a row name of `internal/things/ignored_test.go` names a cause the function never sees.
- Comments: the `DeleteThingMarks` comment says what, not why.
- Safe-side gaps, accepted: keys of ignored rows are written again on every recording scan; a split thing copies all rows to each part (R537); orphan rows that nothing follows stay in the table.
- The `--seen` help text of `flare-engine mark` says "required with --app", but `--app` with no `--seen` exits 7, not 64: fix the words.
- A refused ignore (exit 7) starts no scan, so a second press is refused too until the next scan. A small follow-up: start one scan after the `changed` result.
- The `changed` case of `CommandResult` adds a branch to `FoldersModel` and `AgentModel` that never runs.
- Deferred minors of the task reviews, none blocking: a weak all-clear render test, no test of the scan start and end order in `FlareApp`, the icon lookup is not cached, O(n²) row lookup in the whole list, no words in an empty ignored list, the Ignored heading padding.

## 2. The Docker images group

- Spec: `docs/superpowers/specs/2026-11-10-docker-group-design.md` (approved on 2026-11-10, with section 6, points 1 to 9). The owner chose layout A of the mockup (repos first: Dockerfiles by repo and `FROM` line, then running containers, then unused images).
- Plan: `docs/superpowers/plans/2026-11-10-docker-group.md` (written on 2026-11-10 by an agent, `bb8084a`, `e075368` and `66916db`; 12 tasks; rulings R553 to R577; final values `cacheVersion` 26, output `schema` 4, the app's `knownSchema` 4). The owner has not read it; the owner asked the agents to go on alone. R558 changes the tier table of engine design 3.3 and the alert rule R69, as spec section 6 point 5 says.
- State: a fresh reviewer checked the plan before the build (16 Important points, all settled in `66916db`, with rulings R573 to R577). The build runs subagent-driven, as for the redesign; the plan names the tasks likely to need Opus (4, 6, 7, 8 and 10).

| Task | State | Commits |
|---|---|---|
| 1. The thing ID of a finding in one helper (refactor) | Done, reviewed | `90c679b` |
| 2. Containers in every state, and every tag, digest and source label of an image | Done, reviewed | `d7ce248` |
| 3. Dockerfile stages and Compose files | Done, reviewed | `5b91be0`, `5bba8ce` |
| 4. The use of each image | Done, reviewed | `4ad856f`, `4fa615c` |
| 5. An unused image is never urgent | Done, reviewed | `ce04de5`, `52bfbc5` |
| 6. The use in a scan, and the stored use of files | Done, reviewed | `ce21d1a`, `ad0b2c1` |
| 7. The entries of the group | Done, reviewed | `9fbc28b`, `186a68b`, `de68864`, `48ae6cf`, `a0e5e2a` |
| 8. The group in the output, and Ignore on one entry | Done, reviewed | `c39c43b`, `7d01709`, `83c30bb` |
| 9. The group in the MCP tools | Done, reviewed | `db7e10e`, `5d511cb` |
| 10. The app reads the group | Done, reviewed | `49ac265`, `d52ca59`, `aec4218`, `2e2eea6` |
| 11. The group view, its row and its card | Done, reviewed | `d6978dc`, `cc0b1c1` |
| 12. Docs | Done, reviewed | `fe2d164`, `9cfa728` |

- Rulings made during the build (Task 12 wrote them into `docs/superpowers/rulings.md`, section of the Docker group, R553 to R577 and R579 to R583; the owner's list is `docs/DECISIONS.md` section 4, item 20):
  - Task 3 (R559, R573): a stage that no later stage copies from is shipped, and so is each stage a shipped stage is built on; the targets of a service are the union over its Compose files; a Compose file that does not parse, or a folder that cannot be listed, makes every stage of the same repo shipped; only `<<WORD` or `<<-WORD` opens a here-document, and an unclosed one keeps the `FROM` base images, makes every stage shipped and the folder not read in full; a variable `FROM` or Compose `image:`, Compose `extends` or `include`, and a `dockerfile:` the walk does not read leave the folder not read in full. A Compose service with `build:` gets a use record (`compose_build`) with or without `image:`. One component per name and tag, because two would share one finding key. Known gap: `<< EOF` with a space opens no here-document; the walk's skip list (`build/`, `dist/`, `vendor/`) is unchanged.
  - Task 4 (R556, R562, R575, R576): an image with a tag name that ends in `-<service>` or `_<service>` of a build-only Compose service counts as used, with no repo link (a guess leans to used). **This amends R562 and R576:** a Compose command names one `-f '<file>'` per Compose file of the service, in merge order (`ComposeRef.Files`, `ContainerRef.ConfigFiles`). **This tightens R575:** a tag is the ref to pull only when its name equals the name of one of the image's registry digests. `FROM node` with no tag is listed once, as `no_tag`.
  - Task 5 (R558): the cap is `ImageUnused || (NoFix && !Malicious)`, so a malicious package in a used image keeps its tier and alerts, and in an unused image it is capped and silent. The cap reads the class `image`, because only image packages get a Docker use. **Owner question:** a malicious package in a build stage can do harm during `docker build`, but the cap lowers it; keep or change?
  - Task 6 (R556, R573, R574): a path is read in full only when it is under a folder read in full and the chosen folders cover it; a file read again in a folder not read in full keeps its stored refs; `image_not_pulled` is listed only for files this scan read; a stored row that does not decode makes the proof incomplete; a `--folders` scan writes no rows and drops only rows under no folder of the owner. `inventory.Folders.Chosen()` is new.
  - Task 7: **this narrows R553 and R567:** the ID of a FROM line entry is the Dockerfile, the stage (name, else index) and the image name with no tag and no digest, and `finding.MarkPlace` of an image package is the image name with no tag and no digest, so an ignore holds when the tag or digest changes (the owner's "stay ignored"). Cost, for the owner: two tags of one image name that exist together (`node:18` and `node:22`) are one place, so an ignore of a flaw in one also hides it in the other. A container's Compose labels count only when its image has no `com.docker.compose.project.working_dir` or `config_files` label (an image can carry false labels; Compose puts only the project label on an image it builds). The reason `unused` is only for an unused image; a build-stage entry has the new reason `build_only`, "Used only to build: no container runs this image and no shipped stage starts from it, so its flaws can do harm only while you build." (the owner checks the words). A stage's build command comes from the Compose service whose target names the stage, else one with no target, else no command.
  - Task 8: **this changes R568's words:** the group takes its time word, action, reason and effort from its first entry that is not put aside with Tomorrow, and sits at that entry's place; when every entry is put aside, it takes the earliest end time. A FROM line that cannot be checked (`no_tag`, `eol_product_unknown`) blocks done only for the entries of the same Dockerfile and stage (`NotChecked.Stage`, `DockerEntry.StageID`). No group without an entry; an entry of an unknown kind goes to "Other images".
  - Task 10: a Docker alert opens the entry that holds the alert's finding key (new additive field `Notification.key`); the app leads the group by the engine's order (new additive field `DockerGroup.order`), the first entry that shows. **This narrows the plan's rule that findings keep their action text:** the action title of an image package finding follows the use ("Pull a new copy of <ref>", "Rebuild <ref>", "Remove <ref>, or pull a new copy before you use it"; build-only and unknown use keep "Rebuild <ref> on a newer tag"), so alerts and summaries say the same as the entry. Signs and short words: `unused` "archivebox" "Unused", `build_only` "hammer" "Build only", efforts "Pull" and "Remove" (the owner checks the words). A saved output of schema 3 does not read after the update; the app waits for its own scan (R171).
  - Task 11: the group view shows each entry's steps after its commands; for a Docker entry only, the card, the group view and the detail view show the commands first, then the steps (R562's order); a command that needs a folder shows "In <folder>" and Copy gives the whole `cd '<folder>' && <command>` line; the group's row in the whole list may show its count on two lines, and the Then row stays one line with no count (popover spec 3.5). **Owner questions:** the "Fix" sign next to "No fix yet" (it comes from the engine's reason code), the title of the group card, and a count on the Then row.
- Points the plan settles: Ignore acts on one entry of the group, never on the whole group; the ignores of old image things and of repo things over Dockerfile findings show again once (R566, R567); "Skip this version" is dropped.

## 3. Scans that follow events

- Spec: `docs/superpowers/specs/2026-11-10-event-scans-design.md` (approved on 2026-11-10).
- Next step: the builder check of the brainstorming skill, then a plan. It goes after the Docker group, because it touches the schedule, the General tab and the Health tab only.
- Points for the plan: a new engine command for the manifest check (for example `flare-engine feed-check`, exit 0 when the feed is newer, 2 when not), so the app never speaks HTTP; FSEvents on `/Applications`, `~/Applications`, the Homebrew Cellar and Caskroom and the chosen code folders, with 60 seconds of quiet time; the Docker event stream when Docker runs; one safety scan a day; the switch "Scan when something changes" (on by default). The pending ignores of the redesign (Task 7) write their marks after a scan ends and start no extra scan; keep that when events start scans.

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
