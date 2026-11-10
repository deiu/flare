# Docker Images Group Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Scale:** 12 tasks, with two refactor commits (Task 1, and Step 0 of Task 7). Tasks 4, 6, 7 and 8 are the ones most likely to need Opus; the others are built against the plan (Sonnet). Run it subagent-driven, one implementer per task, a review after each task, and one review of the whole change before the owner's check (`docs/QA.md` section 4p, which Task 12 writes).

**Goal:** the Docker findings show as one group, "Docker images", laid out by what the person changes (Dockerfiles by repo and `FROM` line, then containers, then unused images), with the command of each entry; images that nothing runs or ships are never urgent; Ignore acts on one entry.

**Architecture:** the Docker scan learns how each local image is used (containers in any state, Compose `image:` lines, `FROM` lines with their stage role) and puts that use on each image package component (`inventory.Component.Docker`, kept out of the match hash), and the end-of-life finding of a `FROM` line gets its stage role. A new fact `ImageUnused` caps the tier at `list` and stops alerts. Inside the engine each entry of the group is a thing of its own (its own ID, stored row, done row, kept body, thing marks and follow), chosen per finding by `things.IDOf`; the output composes the entries into one group thing `docker` with sections. The file use of folders that a scan could not read comes from a new table `docker_files`. The MCP server and the app read the group; Ignore and Show again act on entry IDs with the existing `mark --app --thing`.

**Tech Stack:** Go (SQLite through `internal/edb`, `gopkg.in/yaml.v3` for Compose files, the Docker Engine API over the local socket), Swift 6.1 and SwiftUI (macOS 15 and later), Swift Testing.

**Spec:** `docs/superpowers/specs/2026-11-10-docker-group-design.md` (approved by the owner on 2026-11-10, with section 6, points 1 to 9; the owner chose layout A). It is the authority; read it with this plan. Also read `docs/superpowers/specs/2026-11-10-popover-redesign-design.md` sections 3 and 4 (the popover that holds the group, and Ignore), and rulings R436, R437, R457, R458, R471, R474, R521, R534 to R552 (with their build changes in `TODO.md` section 1.3) in `docs/superpowers/rulings.md`.

## Global Constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. This plan touches all eleven: `comments-explain-why.md`, `tests-sit-beside-the-code.md`, `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `prove-each-new-test.md`, `unit-tests-do-not-sleep.md`, `doubt-means-not-sure.md`, `hide-only-on-evidence.md`, `inventory-stays-on-the-mac.md`, `one-change-at-a-time.md`, `docs-in-simple-english.md`.
- No change to how image packages are matched, to their finding keys or to their severity (spec 2, non-goals). `finding.Key` does not change; `Component.Docker` stays out of `componentID` (as `Exposure` does) and out of the key. `BaseImageInfo.Stage` is part of a Dockerfile component, which the scan reads again every time, so it may stay in the hash; it never enters the key. A finding keeps its own action text ("Rebuild <ref> on a newer tag") in notifications and `flare_finding`; only the entries have the new words.
- Flare runs no command (spec 2). It shows commands; the app copies them; the person or an agent runs them.
- Anti-goals (spec 2): no `docker build` in a folder that did not build the image, no `docker compose up -d` in a folder that does not hold the container's Compose project, no "Used in real attacks" on an image that nothing runs and nothing ships.
- Doubt shows and keeps urgency: a use that Flare has not proven counts as used (spec 6, point 2; `doubt-means-not-sure.md`). A real flaw with no fix stays, but never interrupts (`hide-only-on-evidence.md`).
- Text from Docker, Compose files, Dockerfiles or image labels enters a command only when it passes the checks of R562. An image label never enters a command or the output (R561).
- The Docker scan reads the Docker API over the local socket only when Docker already runs (`docker.Connect`). Every test uses a fake `docker.API` (`fakeDocker` in `internal/engine/docker_test.go`, `goldenDockerAPI` in `internal/harness/golden.go`) or the test socket servers of `internal/inventory/docker/docker_test.go`. No test talks to the Docker of the Mac that runs it.
- Exact words: the group name "Docker images"; section titles "Dockerfiles", "Containers", "Built on this Mac", "No fix yet", "Other images", "Unused images", "Flare cannot check these"; the line "Docker is not running"; the stage words "Build stage, not shipped"; the reason label "Not used on this Mac" (code `unused`); the effort labels "Pull a new copy" (code `pull`) and "Remove the images" (code `remove`); the short words "Pull" and "Remove"; the sign words "Unused"; the note "If you still need one, pull a new copy: docker pull <ref>". The titles of R562 and R564.
- Final values at the end of the plan: engine `cacheVersion` 26 (Task 6), `edb.schemaVersion` 6 (the new table is made with `CREATE TABLE IF NOT EXISTS`, as R509 and R534), output `schema` 4 (Task 8), the app's `knownSchema` 4 (Task 10). The output change is **not additive**: the `image` things and the Dockerfile parts of repo things leave `things`, a new kind `docker` holds nested things, and `progress` counts entries. An older app reads schema 4 as "needs update"; the new app reads an older saved output as a failed `last` and waits for its scan (R171).
- Landmines (`AGENTS.md`): never run the installed app, `make install`, `make notarize`, the pipeline (`make feed`, `flare-pipeline run`), Docker services, `docker compose`, `make docker-*`, the feed workflow, `wrangler`, or any request to the owner's bucket or domain. Never run `flare-engine scan`, `mark`, `tomorrow`, `scan --notify` or `summary --record` against the owner's real engine database: every engine command in a task uses a `--data` folder under `t.TempDir()` or the scratchpad, and `--areas mac,code` unless a fake Docker is injected in a Go test. The owner's live check is `docs/QA.md` section 4p (Task 12).
- Verification before each commit, all three: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`.
- Each task is one commit on `main` unless the task says otherwise: `git add <exact files>`, a plain English message, no `Co-Authored-By` line and no AI attribution. Do not push; the controller decides.
- Rulings R553 to R572 (below) are this plan's builder calls. R531 stays unused. Task 12 writes them to `docs/superpowers/rulings.md`; until then cite them in code comments by number.

## Review Focus

1. **Docker stops after a scan that saw containers.** The containers, pull and unused entries keep their stored bodies with the reason "Docker is not running", the `FROM` tag entries are built again from the Dockerfiles, nothing counts as done, and when Docker answers again no done row and no new notification comes. Test: Task 8, `TestDockerOffKeepsTheImageEntriesAndRecordsNoDone`.
2. **An unused image with a certain KEV finding that has a fix.** No notification, no summary item, tier `list`, reason `unused`; when a container starts from that image, the next recording scan alerts once. Test: Task 6, `TestAnUnusedImageNeverAlertsUntilAContainerUsesIt`.
3. **A chosen folder that cannot be read in one scan, after a scan that read it.** An unused image with a KEV flaw stays `list` and silent, because the `folder` row of that folder keeps the proof complete; without the stored rows the image would count as used and alert. Test: Task 6, `TestAFolderThatCannotBeReadKeepsAnUnusedImageQuiet`.
4. **Ignore of one entry of an image that has both no-fix and fixed packages.** Only the flaws of that entry hide; the no-fix entry stays; the same flaw in a new image shows. Test: Task 8, `TestIgnoreHidesOnlyTheFlawsOfOneEntry`.
5. **Hostile or odd text in Docker data**: a container name, a Compose path or a tag with a quote, a control character or a leading "-", and a source label on a pulled image. No command holds such a value, and no label text reaches the output. Test: Task 7, `TestNoCommandHoldsAnUnsafeValue`.

## Rulings this plan makes (Task 12 writes them)

- **R553.** Each entry of the group is a thing inside the engine, with its own ID, row in `things`, done row, kept body (the R521 stamp included), thing marks, follow (R537) and "Tomorrow" mark (R474). The output composes the entries into one group thing (R568). Entry IDs never hold a version or a digest: `docker|from|<Dockerfile path>|<FROM ref as written>|tag`, `docker|from|<Dockerfile path>|<FROM ref>|pull`, `docker|containers|<image ref>`, `docker|built|<image ref>`, `docker|no_fix|<distro>|<source package>` (distro is the ecosystem before ":"), `docker|image|<image ref>` and `docker|unused`. The image ref is `Location.ImageRef` (the first sorted tag). Entries have kind `docker_entry`; a `FROM` entry has place `code` (so the owner-folder branch of `thingStep` and the progress of the code place apply to it), every other entry place `mac`. Why: the done rows, kept bodies, ignores and follows already work per thing. Cost if wrong: the done list names entries, not the group.
- **R554.** A `FROM` line gives up to two entries: `tag` owns its end-of-life finding (the Dockerfile part of the scan) and `pull` owns the image package findings of the local image with that reference (the image part). The two parts fail apart (Docker off, one unreadable Dockerfile), so an entry whose findings all come from one part keeps a whole stored body while the other part is not checked. The app shows both under one `FROM` line heading. Cost if wrong: two Ignore buttons on one line.
- **R555.** One entry owns each finding, in this order (spec 6, points 4, 8 and 9): an image package finding with `Fix.NoFix` goes to its `no_fix` entry; else to the `pull` entry of the first shipped `FROM` line (by Dockerfile path, then ref) that names the image; else to the `containers` entry of the image (one entry for all its containers, running first, then by name); else to the `built` entry of a built image whose repo is proven; else to the `pull` entry of the first build-stage `FROM` line; else to the `built` entry of a built image with no repo; else to `unused` when the use is proven unused; else to `docker|image|<ref>` ("Flare cannot tell what uses it"). The other entries that use the same image name the owner in `also_used_by` and count none of its findings. A `FROM` end-of-life finding always goes to its `tag` entry. An image package finding with no `Component.Docker` (stored by an older build) keeps the ID `image|<ref>`. Cost if wrong: a finding listed under a less useful entry.
- **R556.** An image is used when a container of it exists in any state, a Compose `image:` line in a chosen folder names it, or a `FROM` line names it whose stage is shipped (R559); it is build stage only when only build-stage `FROM` lines name it; else unused. `Component.Docker.Use` is set to `build_stage` or `unused` only when it is proven: Docker answered with the full container list (`all=1`) in this scan, and every chosen folder was read by the Dockerfile walk in this scan or has a `folder` row in `docker_files` from an earlier scan. Else `Use` is `used` or `""`, and `""` counts as used. Section 4 of the spec says that only a shipped stage or a running container can notify; points 6 and 7 came later and make a stopped container and a Compose line count as use, so those can notify too. Cost if wrong: an image that a folder never read uses is capped at `list` until that folder is read once.
- **R557.** The use of files is stored in a new table `docker_files` (`path` primary key, `kind` `dockerfile`, `compose` or `folder`, `json`, `read_at`), made with `CREATE TABLE IF NOT EXISTS`, so `schemaVersion` stays 6 and the table survives a `cacheVersion` change (the `inputs` cache does not). A scan replaces the rows under each folder that its walk read in full, adds a `folder` row for that folder, and drops rows under no chosen folder. Containers are not stored: image findings exist only in a scan where Docker answered (with Docker off the image part gives no components), and a kept entry shows the containers of its last checked scan from its stored body. This is how point 2 of the spec is met. Cost if wrong: one more table to clean.
- **R558.** This changes a rule that the owner approved: the tier table of the engine design, section 3.3 ("KEV notifies at any severity"), and the alert rule of R69, no longer apply to an image that nothing uses, to an image used only in a build stage, or to an image package flaw with no fix. `finding.Tier` returns `list` at most when `Facts.Class` is `image` and `Facts.ImageUnused` or `Facts.NoFix` is set (a `hidden` result stays `hidden`), and `finding.Alerts` returns false when `Facts.ImageUnused` is set (the no-fix case already waits by `lacksFix`). `FixUnknown` is not part of the cap: point 9 names flaws with no fix, and R450, R452 and R485 already decide an unknown fix. The owner chose it in spec 6, points 5 and 9. A tier that rises when the image comes into use is `MoreUrgent`, so a mark comes back and the alert comes then. Cost if wrong: an unused image with an exploited flaw waits for the person to look.
- **R559.** A stage is shipped unless Flare proves it is only a build stage: it is not the last stage, a later stage copies from it (`COPY --from=<name or index>`, or `RUN --mount=...,from=<name or index>`), no shipped stage is built on it through `FROM <stage>` (its parent chain), and no Compose `build.target` in a chosen folder names it or a stage built on it. A stage whose role is not proven counts as shipped (spec 6, point 7). One Dockerfile can name one ref on several lines: the component of that ref is shipped when any of its lines is. A digest in a `FROM` line is kept for the image match (R560) and still left out of the end-of-life tag. Cost if wrong: a test stage that nothing copies counts as shipped.
- **R560.** A reference is compared in its normal form (`docker.NormalizeRef`): the prefixes `docker.io/`, `index.docker.io/` and `registry-1.docker.io/` and then `library/` are dropped, and `:latest` is added when the reference has no tag and no digest. A `FROM` or Compose reference matches a local image by any of its tags (`docker.Image.Tags`, from the live image list, not the one tag of the components), or by its digest against any of `docker.Image.Digests`. A reference with a variable matches nothing. Cost if wrong: a tag written two ways misses its image.
- **R561.** A built image (no registry digest) is linked to a repo only by evidence (spec 2): a Compose service in a chosen folder with both `image:` (that tag) and `build:` gives the repo of the Compose file, its build folder, its Dockerfile and its target; or the label `org.opencontainers.image.source`, read only for a built image, gives the repo found in the chosen folders whose GitHub page (`things.DependabotURL` without `/security/dependabot`) equals the page of the label. The label only picks among repos that Flare found; its text never enters a command, the output or a log. Compose default names (`<project>-<service>`) are not guessed. Cost if wrong: a built image with no Compose file and no label shows under "Built on this Mac" with no folder.
- **R562.** Commands and titles. A ref goes into a command only when it matches `^[A-Za-z0-9][A-Za-z0-9._/:@-]*$` with at most one "@", and a path only when it passes `finding`'s `safeInQuotes` and goes in single quotes; the folder to run in goes in `DockerCommand.Folder`, never in the command. A value that fails gives the entry its steps with no command. An entry whose findings all have `Fix.Unknown` takes the action `check_advisory` with the step of its most urgent finding and the effort `check_advisory`, as R464 does for a repo, because a pull or a rebuild would promise a fix that the data does not name. The entries:
  - `tag`: the action of `finding.rebuildAction` (R457), with no change.
  - `pull`: title "Pull <ref> again and rebuild"; with a Compose build that uses this Dockerfile, the command `docker build --pull -t '<tag>' -f '<Dockerfile>' '<context>'` in the folder of the Compose file; else the step "Rebuild the image of <Dockerfile> with docker build --pull." and no command.
  - `containers`: title "Pull <ref> and start <names> again", command `docker pull <ref>`, then for each Compose project folder from the labels `com.docker.compose.project.working_dir` the command `docker compose up -d` in that folder; a container with no project gets the step "Stop <name> and start it again from the new image." For a built image (point 8) the pull is replaced by the rebuild of `built`, and with no proven repo by the step "Rebuild <ref> with docker build --pull in the folder that builds it." Never `docker pull` for a built image.
  - `built`: title "Rebuild <ref>", the Compose rebuild command as for `pull`, else the step above.
  - `unused`: title "Remove the images that nothing uses", command `docker rmi <refs>` (the safe refs, sorted), and the note of the Global Constraints.
  - `image`: title "Pull a new copy of <ref>", command `docker pull <ref>`, and the step "Flare cannot tell what uses this image."
  Cost if wrong: an entry with steps where a command was possible.
- **R563.** A finding with `Facts.ImageUnused` never counts for the reasons `malicious`, `exploited`, `reachable` or `critical` in `things.reason`; a thing whose findings of its top tier all have it has the new reason `unused`, "Not used on this Mac" (my call; the owner checks the words). Effort: `pull` "Pull a new copy" for `pull` and `containers` of a pulled image, `rebuild` for `built` and the rebuild of a built image, `remove` "Remove the images" for `unused`, `no_fix` for `no_fix`, and `tag` keeps the effort of its action (`code_change`). The app: short words "Pull" and "Remove", sign `unused` with "archivebox" and the words "Unused". Cost if wrong: words.
- **R564.** One `no_fix` entry for each distro and source package across all images (spec 6, point 9), with the `Fix.NoFix` findings only: title "No fix yet for <package>", steps "In <images>." and "Wait for a fix, or move these images to another base image.", no command, never urgent (R558). Point 9 (owner, later) wins over section 3.1, which let a shipped and reachable no-fix image be urgent. Cost if wrong: a reachable flaw with no fix waits for the person to look.
- **R565.** The `FROM` lines whose image is not on this Mac get a not checked entry with the new reason `image_not_pulled` (kind `base_image`, `Name` the ref as written, `Location` the Dockerfile), only in a scan where Docker answered. The group lists each with the command `docker pull <ref>` (spec 3.1) when the ref passes the check of R562 (`DockerFrom.Command`), in the app and in `flare_update`. Its sentence: "Image not pulled: Flare has no package data for this image. Pull it with docker pull, and the next scan checks it." It never blocks a thing from being done (`blocksDone` false), because it hides no finding. With Docker off the group has `docker_off` true and lists no such line. Unused images with no findings are not listed (spec 6, point 3). Cost if wrong: a line in the not checked list for each `FROM` of a base image that the person never pulls.
- **R566.** Repo things keep only code packages (spec 6, point 1): a base image no longer gives `repo|...`, and `buildPlan` drops its Dockerfile folders and `toolDocker`. A repo with only Dockerfiles leaves the list. The old things leave by R471: `cacheVersion` 26 records no done row in the first recording scan. Ignores and "Tomorrow" marks: by R537 and R474 an old `image|<ref>` thing and a repo thing whose findings were all base images are orphans. The rows of a Dockerfile-only repo follow to each `tag` entry whose keys they all hold, and still hide its flaws, because the place of a base image does not change. The rows of an old image thing can follow too, but their place has no image ref (R567), so they hide nothing and the image's flaws show again once. A "Tomorrow" mark follows by R474 the same way and holds, because it is on the thing and not on a place. A repo thing that keeps code findings is no orphan: its ignore stays on its code flaws and does not follow its Dockerfile findings, which show again once in the group. This is the safe side; a follow by finding key is not built, because it would hide a flaw under an entry that the person never saw. Cost if wrong: the owner ignores a few Docker flaws again once.
- **R567.** `finding.MarkPlace` of an image package adds `Location.ImageRef`, so an ignore of an entry that spans images (`unused`, `no_fix`) hides a flaw only in the images that it saw, and a new pull of the same tag (a new digest) stays hidden. A thing mark of an image thing made before this build no longer matches its findings, and the thing shows again once (the safe side). Cost if wrong: one more ignore after the update.
- **R568.** The output `things` holds one group thing (`id` `docker`, kind `docker`, place `mac`, name "Docker images") at the place of its most urgent entry, and no entry at the top level. Its `when`, `reason`, `not_sure`, `detail`, `effort` and `action` are those of its first entry in the order of `things.Build`; `flaws`, `critical` and `counts` count each flaw ID once over all entries; `finding_keys` holds every key; `flaw_list` is empty (each entry has its own); `actions` holds the main action of each entry; `not_checked` is set when every entry is kept as not checked. `docker` holds the sections (`things.DockerGroup`). An entry is a whole thing. Ignore of the group ID is refused (`ErrBadOptions`, exit 64), so Ignore acts on one entry only (popover spec 4.2). `ignored` lists ignored entries with kind `docker_entry`. `progress` counts entries (`things.Count` over the flat list). `out.Actions` has one `ActionGroup` for each entry in place of the groups of its findings (spec 4, "one action per entry"), in tier order, then the order of the list. Cost if wrong: the agent sees one update and many actions.
- **R569.** The order of the group view: "Dockerfiles" (each repo by name, each `FROM` line by Dockerfile and ref, the build-stage lines with "Build stage, not shipped" after the shipped ones, and the `built` entries of the repo last under the line "Built on this Mac"), "Containers", "Built on this Mac" (no repo), "No fix yet", "Other images", "Unused images", then "Flare cannot check these" (R565), or the line "Docker is not running". The summary counts: Dockerfiles and repos with an entry, running and stopped containers of the `containers` entries, and the images of `unused`. Cost if wrong: one change in `things.Compose`.
- **R570.** MCP: `flare_updates` gives the group in its small form plus `entry_count` and `summary`; its `kind` filter takes `docker` (and keeps `image`, the kind of an older saved scan). `flare_update` with `docker` gives the group without its big fields and its entries one page at a time (5 when `limit` is left out, at most 20, in the order of R569), each entry with its section, ID, title, commands, counts, `finding_count` and its 3 most urgent findings in brief; `flare_update` with an entry ID gives that entry as any update with its findings. `flare_actions` takes the group ID (every entry) or an entry ID, and names the entry ID in `update_id`. Every reader of saved things by ID goes through `things.Flatten`. The 24,000 byte budget applies as it does (R479). Cost if wrong: the agent pages twice for a big group.
- **R571.** App: the group is one row in the tab of its `when`. A pending ignore of an entry hides that entry in the group view, and the row's tab comes from the most urgent `when` of its visible entries; with no visible entry the row hides. The card of the group shows the summary line and the step lines of its main entry, "View finding" opens the group view, and it has no Ignore button. The tab count and the menu bar count count the group once. A click on a notification of a Docker finding opens the detail of the entry that holds the finding (`Presenter.thing` reads `allThings`). The progress line counts entries: N is the sum of `done` (done entries count one each), and M adds the group's Urgent entries in place of its one row, so N and M count the same units. Cost if wrong: a count that the person reads as off by a few.
- **R572.** The app's Docker fixture is written by a Go test, `TestWriteTheAppDockerFixture` in `internal/engine`, which runs only with `FLARE_WRITE_FIXTURE=1` and writes `app/Tests/FlareKitTests/Fixtures/docker-output.json` from a scan with a fake Docker, a temp Dockerfile and a temp Compose file, with the temp paths rewritten to `/Users/you/code/...`. The CLI never fakes Docker, so `scripts/app-fixture.sh` cannot make it; the script runs the test after the main fixture. Cost if wrong: a fixture that drifts from the engine until `make fixture` runs.

## File map

| File | Task | Responsibility |
|---|---|---|
| `internal/things/things.go`, `internal/things/ignored.go`, `internal/engine/things.go`, `internal/engine/thingmarks.go`, `internal/engine/tomorrow.go` | 1 | `things.IDOf` (refactor) |
| `internal/inventory/docker/client.go`, `images.go`, `docker_test.go`, `internal/engine/docker_test.go`, `internal/harness/golden.go` | 2 | Containers in every state, names, Compose labels; all tags, digests and the source label of an image |
| `internal/inventory/docker/dockerfile.go`, `compose.go` (+ test), `testdata/` | 3 | Stages and their roles, Compose files, the file use of a walk |
| `internal/inventory/inventory.go`, `internal/inventory/docker/use.go` (+ test), `internal/engine/engine.go` (`componentID`) | 4 | `inventory.DockerUse`, `NormalizeRef`, `UseOf`, `image_not_pulled` |
| `internal/finding/tier.go`, `finding.go`, `alert.go`, `key.go` (+ tests) | 5 | `ImageUnused`, the cap, no alert, the mark place |
| `internal/edb/schema.sql`, `internal/edb/dockerfiles.go` (+ test), `internal/engine/engine.go`, `internal/engine/docker.go` (+ `docker_test.go`), `internal/engine/checked.go`, `internal/things/texts.go`, `testdata/golden/layer1/docker-images/` | 6 | The use in a scan, `docker_files`, `cacheVersion` 26, the golden case |
| `internal/things/docker.go` (+ `docker_test.go`), `things.go`, `plan.go` (+ tests) | 7 | Entry IDs, entry things, commands; repo things without base images |
| `internal/things/compose.go` (+ test), `internal/finding/output.go`, `internal/engine/things.go`, `engine.go`, `thingmarks.go`, `tomorrow.go` (+ tests) | 8 | The group in the output, schema 4, ignore and follow of entries |
| `internal/agent/tools.go`, `page.go` (+ tests) | 9 | The group in the MCP tools |
| `app/Sources/FlareKit/Model/ScanOutput.swift`, `Present/Presenter.swift`, `Ignore/PendingIgnores.swift`, `Present/DockerWords.swift`, `app/Tests/FlareKitTests/Fixtures/docker-output.json`, `scripts/app-fixture.sh`, `internal/engine/fixture_test.go` | 10 | Read the group; tabs, counts, pending ignores |
| `app/Sources/FlareKit/Views/DockerGroupView.swift`, `Views/DetailView.swift`, `Views/NextUpCard.swift`, `Present/CardSteps.swift`, `Present/RowWords.swift`, `Views/ThingIcon.swift`, `Views/PopoverView.swift` (+ tests) | 11 | The group view, the row, the card |
| `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `AGENTS.md`, `docs/diagrams/engine.html`, `TODO.md` | 12 | Docs |

### Task 1: The thing ID of a finding in one helper (refactor)

**Files:**
- Modify: `internal/things/things.go`, `internal/things/ignored.go`, `internal/engine/things.go`, `internal/engine/thingmarks.go`, `internal/engine/tomorrow.go`

**Interfaces:**
- Produces (package `things`): `func IDOf(f finding.Finding) (id, place, kind string)`, which returns `ID(f.Component)` in this task. Every caller that has a finding calls it: `Build` (`things.go:307`), `makeThing` (`things.go:351`, on its most urgent finding), `IgnoredThings` (`ignored.go:31`), `thingStep` (`engine/things.go:100`, `:106`), `engine/thingmarks.go:125`, `:200`, `:227` and `engine/tomorrow.go:185`, `:224`, `:278`. `ID(c)` stays for callers with a component only.

- [ ] **Step 1: Change the call sites** with no change of behaviour; the doc comment of `IDOf` says that a later rule needs the finding, not only its component (R555).
- [ ] **Step 2: Run** the three verification commands. Expected: PASS with no test change.
- [ ] **Step 3: Commit** the five files: "Take the thing ID from the finding".

### Task 2: Containers in every state, and every tag, digest and source label of an image

**Files:**
- Modify: `internal/inventory/docker/client.go`, `internal/inventory/docker/images.go`, `internal/inventory/docker/docker_test.go`, `internal/engine/docker_test.go` (`fakeDocker`), `internal/harness/golden.go` (`goldenContainer`, `goldenImage`)

**Interfaces:**
- Produces (package `docker`):
  - `Image` gains `Digests []string` (every `RepoDigests` entry whole, `name@sha256:...`; `Digest` stays the first digest) and `Source string` (the value of the label `org.opencontainers.image.source`, "" when absent; no other label is kept).
  - `Container` gains `Name string` (the first of `Names`, without the leading "/"), `State string` (`running`, `exited`, `created`, `paused`, as the daemon says), `ImageRef string` (the `Image` field), `Project string` and `WorkingDir string` (the labels `com.docker.compose.project` and `com.docker.compose.project.working_dir`).
  - `Containers` asks `GET /containers/json?all=1`. `exposureByImage` and the `running` map of `ScanImages` read only containers whose `State` is `running` (a stopped container publishes nothing).
  - `Result` gains `Images []Image` and `Containers []Container`: the lists that `ScanImages` read, for the use (Task 4).
  - `goldenContainer` gains `name`, `state` (default `running` when empty, so the existing cases keep their meaning), `project`, `working_dir`; `goldenImage` gains `digests` and `source`.

- [ ] **Step 1: Write the failing tests** in `docker_test.go`, with the test socket server the file already uses: `TestContainersListsEveryStateWithItsComposeFolder` (the request has `all=1`; a running and an exited container come back with name, state, project and folder); `TestImagesKeepEveryDigestAndOnlyTheSourceLabel` (two `RepoDigests`, a `Labels` map with the source label and another label: `Digests` has both, `Source` is set, nothing else is kept); `TestAStoppedContainerExposesNothing` (rows of `exposureByImage`: "a running container with a public port", "an exited container with a public port" gives no exposure).
- [ ] **Step 2: Run** `go test ./internal/inventory/docker/ -run 'EveryState|EveryDigest|StoppedContainer'`. Expected: FAIL.
- [ ] **Step 3: Implement** the fields and the filter. The fakes give `State: "running"` where a test means a running container.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS (the golden cases unchanged).
- [ ] **Step 5: Commit** the five files: "Read stopped containers, their Compose folders and every tag of an image".

### Task 3: Dockerfile stages and Compose files

**Files:**
- Modify: `internal/inventory/docker/dockerfile.go`, `internal/inventory/docker/docker_test.go`, `internal/inventory/inventory.go` (`BaseImageInfo.Stage`)
- Create: `internal/inventory/docker/compose.go`, `internal/inventory/docker/compose_test.go`, `internal/inventory/docker/testdata/compose/` (cases)

**Interfaces:**
- Produces:
  - `inventory.BaseImageInfo` gains `Stage string \`json:"stage,omitempty"\`` with `inventory.StageShipped = "shipped"` and `inventory.StageBuild = "build"`.
  - `type Stage struct{ Index int; Name, Ref, Image, Tag, Digest string; Line int; Parent int; CopiedFrom bool }` (`Parent` is the index of the stage that `FROM <stage>` names, -1 for an image; `Image`, `Tag`, `Digest` are empty for `scratch` and a stage parent); `func ParseStages(r io.Reader) ([]Stage, error)` replaces `ParseFrom` (same comment, continuation and size rules); `COPY --from=` and `RUN --mount=...from=` set `CopiedFrom` on the named or numbered earlier stage.
  - `func BuildOnly(stages []Stage, targets []string) []bool`: true for each stage that R559 proves build only.
  - `type ComposeService struct{ Name, Image string; Build *ComposeBuild }`, `type ComposeBuild struct{ Context, Dockerfile, Target string }` (absolute, from the folder of the Compose file; `build: ./dir` and the long form both), `func ParseCompose(r io.Reader) ([]ComposeService, error)` with `gopkg.in/yaml.v3`, the size limit of a Dockerfile, and a variable in a value kept as written (it matches nothing, R560).
  - Compose file names: `compose.yaml`, `compose.yml`, `docker-compose.yaml`, `docker-compose.yml`, and `compose.*.y(a)ml`, `docker-compose.*.y(a)ml` overrides.
  - `type FileUse struct{ Path, Kind, Repo string; Refs []RefUse }` and `type RefUse struct{ Ref, Role, Service, Image, Context, Dockerfile, Target string }` with JSON names in snake case; `Kind` is `dockerfile` or `compose`; `Role` is `shipped`, `build_stage` (a `FROM` line) or `compose_image` (an `image:` line; with `build:` it also names the build). `Repo` is `Location.Group`, else `Location.Repo`, as the base images have.
  - `ScanDockerfiles` walks once, parses the Compose files first, then each Dockerfile with the targets that the Compose builds name for it, and returns `Result.Files []FileUse` and `Result.Read inventory.Folders` (the chosen folders that the walk read in full: resolved and not in `Unread`). `scanDockerfile` gives one base image component per ref with `Stage` shipped when any line of that ref is (R559), and keeps the digest out of the tag.

- [ ] **Step 1: Write the failing tests:** `TestStageRolesFollowR559` (table, rows: "one stage is shipped", "a builder copied from is build only", "a stage that nothing copies is shipped", "the parent of the last stage is shipped", "a Compose target makes a copied stage shipped", "COPY --from by index", "RUN --mount from", "the same ref as a build stage and as the last stage is shipped"); `TestParseStagesKeepsTheDigest`; `TestParseComposeReadsImageAndBuild` (rows: "image only", "build string", "build long form with target", "a variable stays as written", "a file over the size limit is an error"); `TestScanDockerfilesGivesTheFileUseOfEachFile` (a repo with a Compose file that builds `app:dev` from `./Dockerfile` with target `final`; the `Files` rows, their roles, and `Read`).
- [ ] **Step 2: Run** `go test ./internal/inventory/docker/ -run 'Stage|Compose|FileUse'`. Expected: FAIL.
- [ ] **Step 3: Implement.** The existing `ParseFrom` tests move to `ParseStages` (rename the test functions to sentences when you touch them).
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the changed and new files: "Read the stages of a Dockerfile and the services of a Compose file".

### Task 4: The use of each image

**Files:**
- Modify: `internal/inventory/inventory.go`, `internal/inventory/reasons_test.go` (only if the reason list test needs the new constant), `internal/engine/engine.go` (`componentID` only), `internal/engine/incremental_test.go` (the `componentID` test)
- Create: `internal/inventory/docker/use.go`, `internal/inventory/docker/use_test.go`

**Interfaces:**
- Consumes: Tasks 2 and 3.
- Produces:
  - `inventory.DockerUse struct { Use string "use,omitempty"; Tags []string "tags,omitempty"; Built bool "built,omitempty"; Containers []ContainerRef "containers,omitempty"; Froms []FromRef "froms,omitempty"; Compose []ComposeRef "compose,omitempty"; Repo string "repo,omitempty"; Build *ComposeRef "build,omitempty" }` with `UseUsed = "used"`, `UseBuildStage = "build_stage"`, `UseUnused = "unused"`; `ContainerRef{Name, State, Folder string; Exposed bool}`; `FromRef{Dockerfile, Repo, Ref string; Shipped bool}`; `ComposeRef{File, Service, Image, Context, Dockerfile, Target string}` (JSON in snake case). `Component.Docker *DockerUse \`json:"docker,omitempty"\``.
  - `inventory.ReasonImageNotPulled = "image_not_pulled"`, added to `Reasons`.
  - `func NormalizeRef(ref string) string` (R560).
  - `type UseInput struct { Images []Image; Containers []Container; Files []FileUse; FilesComplete bool; RepoPage func(repo string) string }` and `func UseOf(in UseInput) (map[string]inventory.DockerUse, []inventory.NotChecked)`: the use of each image by image ID (R556, R561), and the `image_not_pulled` entries of R565 (one per Dockerfile and ref). `Use` is `build_stage` or `unused` only when `FilesComplete`.
  - `componentID` clears `Docker` as it clears `Exposure`, with the same comment reason.

- [ ] **Step 1: Write the failing tests:** `TestNormalizeRefFollowsR560` (rows: `node` gives `node:latest`, `docker.io/library/node:22` gives `node:22`, `localhost:5000/app` keeps the port and gets `:latest`, a digest ref keeps its digest, a ref with `$` stays as written); `TestUseOfFollowsR556` (table, rows: "a running container", "an exited container", "a Compose image line", "a shipped FROM by a second tag", "a FROM by digest", "only a build stage", "nothing uses it", "nothing uses it but the files are not complete gives used"); `TestUseOfLinksABuiltImageOnlyOnEvidence` (rows: "Compose image and build", "a source label that matches a found repo", "a source label on a pulled image is ignored", "a label that matches no repo", "Compose build with no image line"); `TestUseOfListsAFromLineWhoseImageIsNotPulled`; `TestComponentIDLeavesOutTheDockerUse` in `internal/engine` (two components that differ only in `Docker` have one ID).
- [ ] **Step 2: Run** `go test ./internal/inventory/... ./internal/engine/ -run 'NormalizeRef|UseOf|LeavesOutTheDockerUse'`. Expected: FAIL.
- [ ] **Step 3: Implement.** `RepoPage` is a parameter so that this package does not read Git; the engine passes the page rule of R561.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the changed and new files: "Work out how each Docker image is used".

### Task 5: An unused image is never urgent

**Files:**
- Modify: `internal/finding/tier.go`, `internal/finding/finding.go` (`FactsOf`), `internal/finding/alert.go`, `internal/finding/key.go` (`MarkPlace`), `internal/finding/tier_test.go`, `internal/finding/alert_test.go`, `internal/finding/finding_test.go`

**Interfaces:**
- Consumes: `inventory.DockerUse` (Task 4).
- Produces:
  - `Facts.ImageUnused bool \`json:"image_unused,omitempty"\``, set by `FactsOf` when `Component.Docker` is set and its `Use` is `build_stage` or `unused`.
  - `Tier`: the cap of R558, after the existing rules, with a comment that names R558 and says that it changes the tier table of engine design 3.3, which the owner approved.
  - `Alerts`: false when `facts.ImageUnused` (R558).
  - `MarkPlace`: for `inventory.KindImagePackage`, the parts end with `Location.ImageRef` (R567).

- [ ] **Step 1: Write the failing tests:** add rows to the tier table test: "an unused image with a KEV flaw is list", "a build stage only image with a critical exposed flaw is list", "an image package flaw with no fix and KEV is list", "an unused image with a low flaw stays hidden", "an image whose use is not proven keeps notify"; `TestAnUnusedImageNeverAlerts` in `alert_test.go` (a certain KEV finding with a fix and `ImageUnused`: `Alerts` false; without it true); `TestMarkPlaceOfAnImagePackageNamesTheImage` (two findings that differ only in `ImageRef` have two places; two that differ only in digest have one).
- [ ] **Step 2: Run** `go test ./internal/finding/ -run 'Tier|NeverAlerts|MarkPlace'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests, then the three verification commands. A golden case does not change yet: no scan sets `Component.Docker` before Task 6. Expected: PASS.
- [ ] **Step 5: Commit** the seven files: "Keep images that nothing uses out of the urgent tiers".

### Task 6: The use in a scan, and the stored use of files

**Files:**
- Modify: `internal/edb/schema.sql`, `internal/engine/engine.go` (`scanDocker`, `areaResult`, `Run`, `cacheVersion`), `internal/engine/checked.go` (`blocksDone`), `internal/things/texts.go`, `internal/engine/docker_test.go`, `testdata/golden/layer1/docker-images/expected.json` (and `case.json` if a container needs a name)
- Create: `internal/edb/dockerfiles.go`, `internal/edb/dockerfiles_test.go`, `internal/engine/docker.go`

**Interfaces:**
- Consumes: Tasks 2 to 5.
- Produces:
  - `docker_files` (R557) and `type DockerFileRow struct{ Path, Kind string; JSON json.RawMessage; ReadAt time.Time }`, `func (d *DB) DockerFiles() ([]DockerFileRow, error)`, `func (d *DB) SaveDockerFiles(rows []DockerFileRow, read func(path string) bool, chosen []string) error` (one transaction: delete the rows under a read folder that `rows` lacks, delete the rows under no chosen folder, insert or replace `rows`).
  - `areaResult.dockerRaw` with the images, containers, whether Docker answered with every container, the file use and the read folders of the docker area.
  - `func applyDockerUse(db *edb.DB, o Options, chosen inventory.Folders, raw dockerRaw, comps []inventory.Component) ([]inventory.Component, []inventory.NotChecked, []edb.DockerFileRow, error)` in `internal/engine/docker.go`: the stored rows of folders that this scan did not read join the rows of this scan; `chosen` is the owner's stored folders (`owner.All()`, as `thingStep` gets them), never the folders of a `scan --folders` run, so such a run deletes no row of the owner's; `FilesComplete` is true when every one of them is read now or has a `folder` row; the use goes on each image package component (a copy per component, as exposure does), the `image_not_pulled` entries go to the not checked list only when Docker answered; `RepoPage` is `things.DependabotURL` with its `/security/dependabot` end cut. `Run` calls it right after the area loop, before `syncFeed`, and calls `SaveDockerFiles` after `storeFindings`, in every scan (it is a cache of facts, as the inputs are).
  - `blocksDone` returns false for `image_not_pulled`; `texts.go` has its sentence (R565).
  - `cacheVersion = 26`, with its comment line: the components carry the Docker use and the base images their stage, and the things come from new rules (R553, R566), so the first recording scan records no done rows (R471).

- [ ] **Step 1: Write the failing tests:** `TestDockerFilesKeepTheRowsOfAFolderThatWasNotRead` (rows: "a read folder replaces its rows", "a folder that was not read keeps its rows", "a row under no chosen folder goes", "a scan given other folders keeps the owner's rows", "an older database gets the table with no new version"); in `internal/engine/docker_test.go`, with `fakeDocker`, temp folders and the test feed (`writeDebianImage` has openssl with a KEV flaw in the test feed, or use the record that the golden case `docker-images` uses):
  - `TestAnUnusedImageNeverAlertsUntilAContainerUsesIt` (Review Focus 2): no container: the finding is `list`, no notification in a recording scan, `Summary` names it not; then an exited container of the image: tier back as before, one notification.
  - `TestAFolderThatCannotBeReadKeepsAnUnusedImageQuiet` (Review Focus 3): two chosen folders, an image with a KEV flaw and a fix that no file and no container uses; a scan reads both folders; one folder then loses read access (mode 0); the next recording scan keeps the finding `list` and gives no notification.
  - In existing engine tests that expect `notify` for an image with no container, give the fake a running container of that image; do not change the expected tier.
  - `TestAnImageWhoseFilesWereNeverReadCountsAsUsed` (a chosen folder that no scan ever read).
  - `TestAFromLineOfAnImageThatIsNotPulledIsNotChecked` (Docker answered: the entry is there; Docker stopped: no such entry).
  - Update `docker-images/expected.json`: `worker:1` has no container, so its musl finding goes from `notify` to `list`; change only that field, and say why in the case's `why.txt` if the case has one.
- [ ] **Step 2: Run** `go test ./internal/edb/ ./internal/engine/ ./internal/harness/ -run 'DockerFiles|Unused|CannotBeRead|NeverRead|NotPulled|Golden'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the changed and new files: "Use the Docker use of each image in a scan".

### Task 7: The entries of the group

**Files:**
- Create: `internal/things/docker.go`, `internal/things/docker_test.go`
- Modify: `internal/things/things.go` (`IDOf`, `ID`, `makeThing`, `describe`, `effort`, `reason`, `reasonLabels`, `effortLabels`, the kinds), `internal/things/plan.go` (the Dockerfile folders go), `internal/things/plan_test.go`, `internal/things/things_test.go`, `internal/engine/things_test.go` (`TestThingsGivesEachComponentKindTheEnginesArea` if it lists the repo case), `internal/finding/actions.go` (refactor commit only)

**Interfaces:**
- Consumes: `inventory.DockerUse`, `BaseImageInfo.Stage` (Tasks 3, 4), `Facts.ImageUnused` (Task 5).
- Produces (package `things`):
  - `KindDocker = "docker"`, `KindDockerEntry = "docker_entry"`, `GroupID = "docker"`; the entry kinds `EntryFromTag = "from_tag"`, `EntryFromPull = "from_pull"`, `EntryContainers = "containers"`, `EntryBuilt = "built"`, `EntryNoFix = "no_fix"`, `EntryImage = "image"`, `EntryUnused = "unused"`; `ReasonUnused = "unused"`; `EffortPull = "pull"`, `EffortRemove = "remove"` with the labels of the Global Constraints.
  - `IDOf` gives the entry IDs of R553 by the order of R555; `ID` no longer sends a base image to a repo.
  - `type DockerEntry struct { Entry string "entry"; Dockerfile string "dockerfile,omitempty"; Repo string "repo,omitempty"; Ref string "ref,omitempty"; Stage string "stage,omitempty"; Images []string "images,omitempty"; Package string "package,omitempty"; Containers []inventory.ContainerRef "containers,omitempty"; AlsoUsedBy []string "also_used_by,omitempty"; Commands []DockerCommand "commands" }`, `type DockerCommand struct{ Folder string "folder,omitempty"; Command string "command" }`, and `Thing.Entry *DockerEntry \`json:"docker_entry,omitempty"\``.
  - `makeThing` of a `docker_entry` builds its `Entry`, its one action (title, steps, `Command` the first command and `Folder` its folder) and `Actions` of that one action (R562, R564), its name and location (`from`: the ref and the Dockerfile; `containers`: the ref and the container names; `built` and `image`: the ref; `no_fix`: the package and the distro; `unused`: "Unused images"), its effort (R563) and its `Paths` (`docker` area: the Dockerfile for `tag`, the image refs for every other entry).
  - `reason` follows R563.
  - `buildPlan` and `effort` of a repo know no base image (R566); delete `toolDocker` and the Dockerfile branches with their tests.

- [ ] **Step 0: Refactor commit.** Export `finding.safeInQuotes` as `finding.SafeInQuotes` (the one quoting rule for a value in single quotes) with no change of behaviour. Run the three verification commands. Commit `internal/finding/actions.go` and its callers: "Export the rule for a value in single quotes".
- [ ] **Step 1: Write the failing tests** in `docker_test.go` (findings made with the helpers of `things_test.go`, components with a `Docker` use):
  - `TestEachFindingHasOneEntryByR555` (table, one row per branch of R555, also "a no-fix finding of a shipped image goes to no_fix", "two shipped FROM lines take the first", "an old finding with no Docker use keeps image|ref").
  - `TestEntryCommandsFollowR562` (rows: pull with a Compose build, pull with no Compose build has no command, containers of a Compose project, a container with no project, a built image that a container runs is rebuilt and never pulled, unused with two refs, image); the commands are the contract, so the test compares them exactly.
  - `TestNoCommandHoldsAnUnsafeValue` (Review Focus 5; rows: a ref with a quote, a ref that starts with "-", a Compose path with a line end, a container name with `;`, a source label with shell text that never appears in any field of the thing).
  - `TestAnUnusedEntryNeverSaysUsedInRealAttacks` (a KEV finding with `ImageUnused`: reason `unused`, not `exploited`).
  - `TestARepoKeepsOnlyItsCodePackages` (a repo with a lock file and a Dockerfile: the repo thing has no base image key, no Dockerfile folder in its plan, and the `tag` entry has the end-of-life finding).
  - Remove the plan tests of Dockerfile folders, and change the rows of `things_test.go` that built a repo from a base image.
- [ ] **Step 2: Run** `go test ./internal/things/ -run 'Entry|UnsafeValue|UsedInRealAttacks|OnlyItsCodePackages'`. Expected: FAIL.
- [ ] **Step 3: Implement** in `docker.go`; `things.go` only dispatches to it. Paths in commands use `finding.SafeInQuotes` (Step 0).
- [ ] **Step 4: Run** the tests, then the three verification commands. Engine tests that counted image or repo things change only where they named an `image|` ID or a Dockerfile in a repo; change those rows to the entry IDs. Expected: PASS.
- [ ] **Step 5: Commit** the changed and new files: "Make the entries of the Docker group from its findings".

### Task 8: The group in the output, and Ignore on one entry

**Files:**
- Create: `internal/things/compose.go`, `internal/things/compose_test.go`
- Modify: `internal/things/ignored.go`, `internal/finding/output.go` (`SchemaVersion`), `internal/engine/things.go` (`fillThings`), `internal/engine/engine.go` (the actions, the call), `internal/engine/thingmarks.go` (`savedThings`), `internal/engine/tomorrow.go`, `internal/engine/thingmarks_test.go`, `internal/engine/things_test.go`, `internal/engine/docker_test.go`

**Interfaces:**
- Consumes: Task 7.
- Produces (package `things`):
  - `type DockerGroup struct { Summary DockerSummary "summary"; Repos []DockerRepo "repos"; Containers []Thing "containers"; Built []Thing "built"; NoFix []Thing "no_fix"; Others []Thing "other"; Unused []Thing "unused"; NotChecked []DockerFrom "not_checked"; DockerOff bool "docker_off" }`, `DockerSummary{Dockerfiles, Repos, Running, Stopped, UnusedImages int}` (snake case), `DockerRepo{Name, Location string; Lines []DockerLine; Built []Thing}`, `DockerLine{Dockerfile, Ref, Stage string; Entries []Thing}`, `DockerFrom{Dockerfile, Ref, Repo, Command string}` (`Command` by R565); `Thing.Docker *DockerGroup \`json:"docker,omitempty"\``.
  - `func Compose(list []Thing, nc []inventory.NotChecked) []Thing` (R568, R569; `docker_off` from the `docker_not_running` entry, `not_checked` from the `image_not_pulled` entries); `func Flatten(list []Thing) []Thing` (the group replaced by its entries, in group order); `func EntryActions(list []Thing, active []finding.Finding) []finding.ActionGroup` (one group per entry, tier the highest of its findings).
  - `fillThings(out *finding.Output, list []things.Thing, done []things.Done, ignored []things.Ignored, nc []inventory.NotChecked) error`: `Things` is `Compose(list, nc)`, `Progress` is `Count(list, done)` (R568).
  - `Run`: `out.Actions` is `finding.Group` of the findings that no entry owns, plus `EntryActions`, sorted stable by tier.
  - `savedThings` and the saved things of `Tomorrow` go through `Flatten`, so `IgnoreThing`, `UnignoreThing` and `Tomorrow` take an entry ID and refuse `docker` (`ErrBadOptions`).
  - `finding.SchemaVersion = 4` with its comment line (the Docker group, R568).

- [ ] **Step 1: Write the failing tests:** `TestComposeMakesOneGroupInTheOrderOfR569` and `TestFlattenGivesBackTheEntries` in `compose_test.go`; in the engine, with `fakeDocker`, a temp repo with a Dockerfile and a Compose file, and the test feed:
  - `TestTheDockerGroupIsOneThingInTheOutput` (one thing of kind `docker` with the sections; no `image|` and no repo with only Dockerfiles; `progress` counts the Today entries; `actions` has one group for each entry).
  - `TestIgnoreActsOnOneEntryAndRefusesTheGroup` (`IgnoreThing(o, "docker", r)` is `ErrBadOptions`; an entry ID works, the next scan lists it in `ignored` with kind `docker_entry`, and the group keeps its other entries).
  - `TestIgnoreHidesOnlyTheFlawsOfOneEntry` (Review Focus 4: an image with a no-fix and a fixed package, ignore its pull entry; the `no_fix` entry stays; a new image with the same fixed flaw shows).
  - `TestDockerOffKeepsTheImageEntriesAndRecordsNoDone` (Review Focus 1).
  - `TestAnOldImageIgnoreShowsTheImageAgainOnce` (R566: thing marks of `image|<ref>` written by hand in the old form, with the image's keys and a place with no image ref; the next scan shows the image's entries).
  - `TestADockerfileOnlyRepoIgnoreFollowsToItsTagEntries` (R566: an ignored repo whose only findings were base images; after the update the `tag` entries are in `ignored`, and the rows carry their IDs after a recording scan).
  - `TestARepoIgnoreStaysOnItsCodeFlaws` (R566: an ignored repo with a lock file and a Dockerfile: the code flaw stays hidden, the `tag` entry shows).
  - Change `"schema": 3` in the tests that compare it.
- [ ] **Step 2: Run** `go test ./internal/things/ ./internal/engine/ -run 'Compose|Flatten|DockerGroup|OneEntry|OnlyTheFlaws|DockerOff|Follows|AgainOnce|StaysOnItsCode'`. Expected: FAIL.
- [ ] **Step 3: Implement.** The group thing's fields follow R568. `IgnoredThings` needs no change beyond Task 1: it builds entries from the marked findings by `IDOf`.
- [ ] **Step 4: Run** the tests, then the three verification commands. Golden and MCP tests that compare a whole output may need `"schema": 4`; change only that field there. Expected: PASS.
- [ ] **Step 5: Commit** the changed and new files: "Show the Docker entries as one group in the scan output".

### Task 9: The group in the MCP tools

**Files:**
- Modify: `internal/agent/tools.go`, `internal/agent/page.go` (only if the entry page needs its own size constants), `internal/agent/tools_test.go`, `internal/agent/mcp_test.go`

**Interfaces:**
- Consumes: the output of Task 8.
- Produces: R570. `thingKinds` gains `things.KindDocker`; `thingByID` and `thingOfKeys` read `things.Flatten` of the saved updates (they unmarshal into `[]things.Thing` once per call, through the output cache); `update` dispatches a `docker` ID to a new `dockerGroup` answer (`entryLimit = 5`, `entryMaxLimit = 20`, the cursor of `pageSized`); `addCounts` gives `entry_count` and `summary` for the group; `bigFields` gains `docker`, so the part of the answer that is not a list stays small; `actions` accepts the group ID. The tool descriptions of `flare_updates`, `flare_update` and `flare_actions` say how the group works in one sentence each.

- [ ] **Step 1: Write the failing tests:** `TestUpdatesGivesTheDockerGroupInSmallForm`; `TestUpdateOfTheGroupPagesItsEntries` (a group of 7 entries: page 1 has 5 and a cursor, page 2 has 2; each entry has its commands and at most 3 brief findings); `TestUpdateOfAnEntryGivesItsFindings`; `TestActionsTakeTheGroupOrAnEntry` (rows: group ID gives every entry's action, entry ID gives one, an unknown ID is `not_found`); add the group to the test that proves the actions of a thing and of `flare_actions` agree; a budget row: a group whose entries do not fit 24,000 bytes in one page gives fewer entries and `page_note` (R479).
- [ ] **Step 2: Run** `go test ./internal/agent/ -run 'DockerGroup|PagesItsEntries|AnEntry|GroupOrAnEntry|Agree|Budget'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests, then the three verification commands. `TestTheDesktopExtensionListsEveryToolWithItsTitle` stays green: no tool is added. Expected: PASS.
- [ ] **Step 5: Commit** the changed files: "Give the Docker group to the agent".

### Task 10: The app reads the group

**Files:**
- Modify: `app/Sources/FlareKit/Model/ScanOutput.swift`, `app/Sources/FlareKit/Present/Presenter.swift`, `app/Sources/FlareKit/Ignore/PendingIgnores.swift`, `app/Tests/FlareKitTests/ScanOutputTests.swift`, `app/Tests/FlareKitTests/PresenterTests.swift`, `app/Tests/FlareKitTests/IgnoreTests.swift`, `app/Tests/FlareKitTests/Fixtures/output.json` (`make fixture`), `scripts/app-fixture.sh`
- Create: `app/Sources/FlareKit/Present/DockerWords.swift`, `app/Tests/FlareKitTests/Fixtures/docker-output.json`, `internal/engine/fixture_test.go`

**Interfaces:**
- Consumes: the output of Task 8.
- Produces:
  - `knownSchema = 4`.
  - `public struct DockerGroup: Decodable, Sendable { summary: DockerSummary; repos: [DockerRepo]; containers, built, noFix, other, unused: [Thing]; notChecked: [DockerFrom]; dockerOff: Bool }` with `DockerSummary { dockerfiles, repos, running, stopped, unusedImages: Int }`, `DockerRepo { name, location: String; lines: [DockerLine]; built: [Thing] }`, `DockerLine { dockerfile, ref, stage: String; entries: [Thing] }`, `DockerFrom { dockerfile, ref, repo, command: String }`; `public struct DockerEntry: Decodable, Sendable { entry, dockerfile, repo, ref, stage, package: String; images, alsoUsedBy: [String]; containers: [DockerContainer]; commands: [DockerCommand] }` with `DockerContainer { name, state, folder: String; exposed: Bool }` and `DockerCommand { folder, command: String }` (every string `decodeIfPresent` with "", every list with `[]`); `Thing.docker: DockerGroup?` and `Thing.dockerEntry: DockerEntry?` (`decodeIfPresent`); `extension DockerGroup { var entries: [Thing] }` in the order of R569.
  - `extension ScanOutput { var allThings: [Thing] }` (the group's entries after the top-level things); `Presenter.thing(_:)` and `reconcile` read it, so a pending ignore and the detail of an entry work.
  - `func dockerSummaryLine(_ s: DockerSummary) -> String` in `DockerWords.swift`: "3 Dockerfiles in 2 repos · 1 running container · 2 unused images", each part left out at 0, singular at 1.
  - `Presenter.screen`: the group row's tab by R571; `urgentProgress` adds the group's Urgent entries (R571); the icon counts rows.
  - `TestWriteTheAppDockerFixture` (R572); `scripts/app-fixture.sh` runs it after the main fixture.

- [ ] **Step 1: Write the failing tests:** `theDockerFixtureDecodesTheGroup` and `anOlderSchemaIsUnknown` in `ScanOutputTests`; `aPendingIgnoreOfAnEntryMovesTheGroupRow` (rows: "the only Urgent entry pending moves the row to High", "every entry pending hides the row", "an entry of Low pending keeps the row in Urgent"); `theProgressCountsTheEntriesOfTheGroup`; `reconcileFindsAnEntryInTheGroup` in `IgnoreTests`; `theSummaryLineFollowsTheCounts` (rows for 0, 1 and many).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'Docker|PendingIgnoreOfAnEntry|CountsTheEntries|FindsAnEntry')`. Expected: FAIL.
- [ ] **Step 3: Implement.** Run `FLARE_WRITE_FIXTURE=1 go test ./internal/engine/ -run TestWriteTheAppDockerFixture` and `make fixture`.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the changed and new files: "Read the Docker group in the app".

### Task 11: The group view, its row and its card

**Files:**
- Create: `app/Sources/FlareKit/Views/DockerGroupView.swift`
- Modify: `app/Sources/FlareKit/Views/DetailView.swift`, `app/Sources/FlareKit/Views/NextUpCard.swift`, `app/Sources/FlareKit/Present/CardSteps.swift`, `app/Sources/FlareKit/Present/RowWords.swift`, `app/Sources/FlareKit/Views/ThingIcon.swift`, `app/Sources/FlareKit/Views/Glyphs.swift`, `app/Sources/FlareKit/Views/PopoverView.swift`, `app/Tests/FlareKitTests/RowWordsTests.swift`, `app/Tests/FlareKitTests/ViewRulesTests.swift`, `app/Tests/FlareKitTests/RenderTests.swift`

**Interfaces:**
- Consumes: Tasks 8 and 10, `IgnoreController` and `IgnoredThing` of the popover redesign.
- Produces:
  - `Route.detail(id)` of the group opens `DockerGroupView` (back to the main view); a click on an entry opens `Route.detail(entryID)`, the `DetailView` of that entry, which shows its `dockerEntry.commands` (each in a `CodeBlock` with Copy, with "In <folder>" above when it has a folder) in place of the single command, and its flaw list as any thing.
  - `DockerGroupView`: the sections of R569 with their titles; each entry row has the name, the action title, the short effort, the sign, "Build stage, not shipped" for a build stage, "Also used by …" for `alsoUsedBy`, its commands with Copy, and "Ignore" (soft), which calls `IgnoreController.ignore(entry)`; pending and ignored entries of the group (the output's `ignored` with kind `docker_entry`) show under "Ignored" at the end with "Show again"; the "Flare cannot check these" list, each line with its `docker pull` command and Copy when it has one, or "Docker is not running". It uses `CappedScroll` and `PopoverView.maxScrollHeight`.
  - `cardLines` of the group: the summary line, then the lines of its main entry (R544 rules); `NextUpCard` hides "Ignore" for kind `docker` (R571).
  - `shortEffort`: `pull` "Pull", `remove` "Remove"; `ReasonSign.of`: `unused` "archivebox" with "Unused"; `iconTarget`: `docker` and `docker_entry` take the bundle ID of `image` (`com.docker.docker`), and `Glyph` the box glyph.

- [ ] **Step 1: Write the failing tests:** rows in `shortEffortWordsFollowTheTable` and `eachReasonHasItsSign` for the new codes; `eachKindHasItsIconTarget` rows for `docker` and `docker_entry`; `cardLinesOfTheGroupStartWithTheSummary` and `theGroupCardHasNoIgnore` in `ViewRulesTests`; render tests that write PNGs and check the size: `theDockerGroupRenders` (`docker-group`, from `docker-output.json`), `aDockerEntryDetailRenders` (`docker-entry`), `theDockerGroupWithDockerOffRenders` (`docker-off`), `theUrgentTabWithTheDockerRowRenders` (`docker-row`).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'RowWords|Sign|IconTarget|cardLines|GroupCard|Render')`. Expected: FAIL.
- [ ] **Step 3: Implement** in the style of `PlanViews.swift`, with the colors of `Theme.swift` and the width `popoverWidth`. No button runs a command.
- [ ] **Step 4: Run** the tests, look at the PNGs in `flare-app-renders` of the temporary folder against spec sections 3 and 4, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the changed and new files: "Draw the Docker group, its row and its card".

### Task 12: Docs

**Files:**
- Modify: `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `AGENTS.md`, `docs/diagrams/engine.html`, `TODO.md`

- [ ] **Step 1: Rulings.** Add a section "Docker images group (plan 2026-11-10)" at the end of `docs/superpowers/rulings.md` with R553 to R572 as written above, each with what the build changed, and the sentence that R531 is unused. R558 says in its words that it changes the tier table of engine design 3.3 and the alert rule of R69, which the owner approved.
- [ ] **Step 2: QA.** Add `docs/QA.md` section "4p. Docker images group, please verify" before section 5, in the style of 4o: after `make app` and `make install` **(owner)**: with Docker running, one row "Docker images" with its summary line and the tab of its most urgent entry; the group view and its sections in the order of R569; a Dockerfile `FROM` line with "Pull again" and the build command, a build stage with "Build stage, not shipped"; a running container with `docker pull` and `docker compose up -d` in its folder; a stopped container; a built image linked to its repo, and one with no evidence under "Built on this Mac"; "No fix yet" once per package; "Unused images" with `docker rmi`; a `FROM` image that is not pulled under "Flare cannot check these"; Copy on each command; Ignore on one entry, the note and Undo, and Show again; no notification for an unused image; Docker Desktop quit, then a scan: the entries stay with "Docker is not running" and nothing counts as done; a repo that had only Dockerfiles leaves the list; the agent's answers (`flare_updates`, `flare_update docker`, `flare_actions`) agree with the app; the first scan after the update is slow and counts nothing as done (R471). Add "section 4p" to the QA list of `AGENTS.md`.
- [ ] **Step 3: DECISIONS.** Row 4 (App) and row 2 (Engine) get the Docker group built and waiting for section 4p; "Next" item 14 (b) becomes built and waiting for the owner's check; section 4 gets an item that names R558 (the approved rules that change) and lists R553 to R572 to check. Update "Last update".
- [ ] **Step 4: AGENTS.md rows.** `internal/inventory/docker/` (stopped containers, Compose labels, `ParseStages`, `ParseCompose`, `UseOf`, `NormalizeRef`), `internal/inventory/` (`DockerUse`, `BaseImageInfo.Stage`, `image_not_pulled`), `internal/finding/` (`ImageUnused`, the cap, no alert, `MarkPlace` with the image), `internal/things/` (entries, `IDOf`, `Compose`, `Flatten`, `EntryActions`; repo things without base images), `internal/engine/` (`applyDockerUse`, `docker_files`, the group in the output), `internal/edb/` (`docker_files`), `internal/agent/` (the group in `flare_updates`, `flare_update` and `flare_actions`), `app/` (`DockerGroupView`, `DockerWords`, the fixture `docker-output.json`), `scripts/app-fixture.sh`. Search for each old claim ("image|", "a Dockerfile asks", "Dockerfile folder", "toolDocker", "one image per thing", "rebuild_image target") in `AGENTS.md`, `docs/DECISIONS.md` and `docs/diagrams/engine.html` and fix the ones that are false. In `docs/diagrams/engine.html`, show the Docker use step and the group.
- [ ] **Step 5: TODO.md.** Section 2 says the plan is built and points at QA 4p; keep only what is left.
- [ ] **Step 6: Run** the three verification commands. Expected: PASS.
- [ ] **Step 7: Commit** the docs: "Document the Docker images group".

## Self-review notes

- Spec coverage: 1 and 2 goals (Tasks 7, 8, 11); the never urgent images (5, 6); the repo link of a built image (4, 7); MCP (9); 3.1 Dockerfiles, stages and what to do (3, 7); 3.2 containers (2, 7); 3.3 unused (7); 3.4 built (4, 7); 4 app, MCP and notifications (5, 8 to 11); 6.1 findings move (7, 8; R566); 6.2 Docker off and partial reads (6, 8; R556, R557); 6.3 only what Flare found (6, 8; R565); 6.4 one owner (7; R555); 6.5 the tier change (5; R558); 6.6 stopped containers and Compose lines (2, 4); 6.7 shipped stages (3; R559); 6.8 commands of built images (7; R562); 6.9 no fix once per package (5, 7; R564). "Skip this version" is not built (owner, 2026-11-10: Ignore replaces it).
- The popover spec 4.2: Ignore acts on one entry (Task 8 refuses the group; Task 11 has no Ignore on the group card).
- Types used across tasks: `docker.Stage`, `docker.ComposeService`, `docker.FileUse`, `docker.RefUse`, `docker.UseInput`, `inventory.DockerUse`, `inventory.ContainerRef`, `inventory.FromRef`, `inventory.ComposeRef`, `edb.DockerFileRow`, `things.DockerEntry`, `things.DockerCommand`, `things.DockerGroup`, `things.DockerRepo`, `things.DockerLine`, `things.DockerFrom`, `things.DockerSummary`; Swift `DockerGroup`, `DockerEntry`, `DockerSummary`, `DockerRepo`, `DockerLine`, `DockerFrom`.
