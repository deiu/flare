# Docker Pull Advice Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Scale:** 6 tasks: 4 in the engine (Tasks 1 to 4), 1 in the app (Task 5), 1 for the docs (Task 6). Task 4 needs Opus (the store of the first sight, the order of the passes in `Run`, and the scans over time with the fake Docker). The others are built against the plan (Sonnet). Run it subagent-driven: one implementer per task, a review after each task, and one review of the whole change before the owner's check (`docs/QA.md` section 4ag, which Task 6 writes).

**Goal:** a Docker image card never tells the person to pull a tag when a pull cannot fix its flaws: a tag of a release out of support says "Move to a supported tag", and a tag that the person pulled after Flare showed its flaws says that a new pull helps only after the image is rebuilt, with no command, in the Low tab.

**Architecture:** the Docker client reads the time that each tag was last set (`Metadata.LastTagTime` of the image inspect), and `docker.UseOf` puts it, with the release of the pull tag, on the Docker use of each image. A new finding pass, `finding.ApplyPullAdvice`, runs after `finding.Build` and before the findings are stored: it marks each image package finding with rule 1 (the release of its tag is out of support) or rule 2 (the tag was set after Flare first showed that flaw of that image), and rule 2 caps the tier at list and stops the alert, except for an exploited or malicious flaw of an image that a running container uses. The first sight of each flaw of each image tag lives in a new engine table. `internal/things` gives the Docker entries of such images the new action, steps and effort; the app gets the short words of the two efforts.

**Tech Stack:** Go (the engine, `internal/inventory/docker`, `internal/finding`, `internal/things`, `internal/edb`), Swift 6.1 and Swift Testing (one words file of the app).

**Precondition:** the plan was checked against `main` at `311bb73`. The tree must have no open change in a file that a task commits before that task starts.

**Spec:** `docs/superpowers/specs/2026-11-16-docker-pull-advice-design.md` (approved by the owner on 2026-11-16). It is the authority; read it with this plan. Also read rulings R437, R454, R457, R471, R553 to R577 (the Docker images group, above all R555, R558, R562, R563 and R575), R582 and R674 in `docs/superpowers/rulings.md`.

## Global Constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. Each task names the conventions that it touches most.
- No request to a registry, and no new request of any kind other than the image inspect over the local Docker socket (spec 2, non-goals; `inventory-stays-on-the-mac.md`). No automatic pull, and no command that runs.
- No change to the Dockerfile rules (R437, R457), to the image scan, to the matching of packages, or to the ID of any thing or Docker entry, so that done rows, ignores, "Tomorrow" marks and Check again (R674) compare as before.
- A flaw never leaves the list because of these rules (spec 2, anti-goals; `hide-only-on-evidence.md`). Rule 2 caps the tier at list; it never makes a finding hidden.
- Rule 2 never lowers the tier of an exploited or malicious flaw of an image that a running container uses (spec 2, anti-goals).
- No tag time, a tag time at or before the first sight of the flaw, or no stored first sight: rule 2 does not apply (`doubt-means-not-sure.md`). An end-of-life lookup that fails: neither rule applies to that finding.
- Exact words (spec 2): the effort words "Move to a supported tag"; the step "You pulled <tag> on <date>. The flaws are still in that copy, so a new pull helps only after the image is rebuilt." Every other word of this plan is a builder choice, written in R689.
- The app change is the short words of the two new effort codes only, in `app/Sources/FlareKit/Present/RowWords.swift` (`shortEffort`), which is where the effort words of the Docker entries live; `DockerWords.swift` holds no effort words. No view file changes: a UI redesign of the Docker group view runs beside this plan (coordinator, 2026-11-16).
- `cacheVersion` stays 31: the tag time and the release are set on the components by `applyDockerUse` after the input cache, as the Docker use is, and are no part of `componentID`, a fingerprint, a cached input or a stored match. The things rules do not change any ID, so no false done row can come (R471).
- Landmines (`AGENTS.md`): never run the installed app, `make install`, `make notarize`, the pipeline, Docker services, `docker compose`, `make docker-*`, the feed workflow, `wrangler`, or any request to the owner's bucket or feed domain. No test talks to the Docker of the Mac: Go tests use the Unix socket server of `serveDocker` in `internal/inventory/docker/docker_test.go`, the fake Docker of `internal/engine/docker_test.go`, `t.TempDir()` data folders and the test feed of `internal/testfeed`.
- No new test sleeps for real (`unit-tests-do-not-sleep.md`): every time comes from `Options.Now` or a fixed `time.Time`. Each new test is seen to fail once (`prove-each-new-test.md`). Tests assert outcomes, and exact words only for the two spec strings and the builder words of R689 that the app or the person reads as a contract (`tests-check-meaning-not-words.md`).
- Verification before each commit, all three: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`. No live run.
- Each task is one commit on `main`: `git add <exact files>`, a plain English sentence as the message, no `Co-Authored-By` line and no AI attribution. Do not push.
- Rulings R686 to R689 (below) are this plan's builder calls. Task 6 writes them to `docs/superpowers/rulings.md`; until then cite them in comments by number. Test names state behaviour, never a ruling number.

## Review Focus

1. **The owner's case of a pull that brings a new copy with the same flaws.** The new image has a new digest, so every finding key is new and `findings.first_seen` starts again. Rule 2 must still apply, because its clock is the first sight of the flaw on the tag, not on the digest. Test: Task 4, `TestAPullThatBringsANewCopyWithTheSameFlawsWaits`.
2. **A later scan that cannot read the tag time.** The tier goes back to what the rules give, and the flaw does not alert a second time (its sent row holds). Test: Task 4, `TestAnUnreadableTagTimePutsTheTierBackWithNoNewAlert`.
3. **Docker off, a check of another area, or a dry scan.** None of them drops a stored first sight; a dry scan writes none. Tests: Task 4, `TestTheFirstSightOfAFlawSurvivesScansThatDidNotSeeTheImages` and `TestAChecksKeepAndUseTheFirstSight`.
4. **A running container and an attack.** An exploited or malicious flaw of an image that a running container uses keeps its tier and alerts; only the step changes. Tests: Task 2, rows of `TestAPulledImageWaitsInTheListUnlessARunningContainerMeetsAnAttack`; Task 4, `TestARunningImageUnderAttackKeepsItsTierAfterAPull`.
5. **A flaw that is new in the pulled copy.** It was never shown before the pull, so it keeps its tier, and the entry keeps "Pull" while it holds such a flaw. Tests: Task 2, row "a flaw first shown after the pull changes nothing"; Task 3, row "rule 2 on some flaws only keeps the pull".

## Rulings this plan makes (Task 6 writes them)

- **R686 (rule 1, a pulled tag of a release out of support; owner decision of 2026-11-16 with builder choices).** The tag that decides is `DockerUse.Pull` (R575), the tag that `docker pull` would fetch, for every Docker entry of the image (image, containers, compose and from_pull). `docker.UseOf` maps it to a release with `ParseBaseImage` (R437, the table and the release names of `internal/inventory/releases.go`) into `DockerUse.Release`. `finding.ApplyPullAdvice` marks each image package finding of that image with the rule `out_of_support` when the `eol` rows of the product mark that cycle as out of support, and names the line of R457: the highest supported cycle (`latestSupported`), as a tag with the flavour of the old one (`rebuiltRef`, so `node:16-alpine` gives `node:22-alpine`); with no supported cycle, or a form that the table cannot name, it names no tag. A built image, an image with no pull tag and a tag that maps to no release get no rule 1. The tier does not change. A from_pull entry loses its `docker compose build --pull` command too, because that pulls the old tag again; the from_tag entry of the same line (R457) stays as it is. Cost if wrong: a card says "move" for a tag whose maker still rebuilds old lines; the person reads the release in the step.
- **R687 (rule 2, a tag set after Flare showed the flaw; owner decision of 2026-11-16 with builder choices; this changes the tier table of engine design 3.3 and the alert rule R69 for such flaws, as R558 did).** The clock is per flaw and per image tag: the first time that a saving scan showed the flaw ID (`VulnID`) on an image whose `Location.ImageRef` is that tag, with a tier other than hidden. It is stored in the table `image_flaws_shown` (R688). A finding gets the rule `rebuild_pending` when rule 1 does not apply, its image is not built, has a pull tag and a tag time, a first sight of its flaw on its tag is stored, and the tag time is after it. A flaw first shown after the pull gets no rule 2. A tag that maps to no release counts as not out of support, because rule 1 needs proof. `Facts.PullWaits` is true for a rule 2 finding unless its image has a running container and the flaw is malicious or exploited (KEV or a vendor note). `Tier` caps a `PullWaits` finding of the class image at list, and `Alerts` is false for it. The Docker entry takes the rule 2 action only when every finding of the entry has rule 2; else it keeps its pull. The findings of an entry and the stored sights are the same set: a hidden finding makes no thing (`things.Build`) and is never stored as seen, so a low flaw can never keep the pull on an image. No new reason code: the thing keeps the reason of its findings. Cost if wrong: a flaw that a rebuilt copy would fix waits in the Low tab until the next pull, which the person makes only when they look.
- **R688 (the tag time and the first sight, builder ruling).** `Client.Images` sends `GET /images/{id}/json` for each tagged image and keeps `Metadata.LastTagTime` in `Image.LastTagTime`; a failed inspect, a body that does not parse or the zero time `0001-01-01T00:00:00Z` gives the zero time and never fails the list. `docker.API` does not change. `docker.UseOf` copies it into `DockerUse.TaggedAt` (`json:"tagged_at,omitzero"`). The table `image_flaws_shown (ref, flaw, first_shown)` has no schema version of its own, as `thing_marks` (R534). A new table, because no store of `edb` holds the clock: a finding key and a notified row hold the image digest, so a pull that brings a new copy starts them again, and a things row keeps only the last sight, under an entry ID that changes with the use of the image. A scan that saves its state (`--notify` or `--keep-state`, a `--merge` check too) writes, for each image package finding with a tier other than hidden, the earliest of the stored time and the finding's `FirstSeen` (which `storeFindings` sets from `findings.first_seen`); the same scan drops every other row only when the docker area covered the images (`dockerCov.images`). A dry scan reads the table and writes nothing. The dry run empties it in its copy (`ClassScan`). `cacheVersion` stays 31 (Global Constraints). Checked on the owner's Mac on 2026-11-16 (Docker 29.6.2, containerd image store): `golang:1.25` has `LastTagTime` 2026-11-16 13:28:44 UTC, the time of the owner's pull, and `golang:1.26` its own pull time, so the containerd store fills it. Not verified (QA 4ag, step 2): whether a pull that says "Image is up to date" moves `LastTagTime`, and that `docker tag` also moves it, for the image and not for one tag. Cost if wrong: rule 2 does not fire after a pull that does not move the time, so the card keeps "Pull" as today; or a local `docker tag` makes it fire with no pull.
- **R689 (words, builder ruling).** Effort codes `move_tag` ("Move to a supported tag", short "Move tag") and `wait_rebuild` ("Wait for a new copy", short "Wait"). Rule 1 title: "Move <tag> to <to>", or "Move <tag> to a supported tag" when no tag is named. Rule 1 first step: "The release of <tag> is out of support, so its maker no longer gives it security fixes and a pull cannot fix its flaws." Rule 1 second step, with X the new tag, else "a tag of a supported release": image "Use X in place of <tag>, then remove <tag> with docker rmi."; containers "Start <names> again from X in place of <tag>."; compose "Change image: <tag> to X in <first Compose file>, then run docker compose up -d in its folder."; from_pull "Change FROM <ref of the line> to FROM X in <Dockerfile>, then rebuild the image and test it.". Rule 2 title: "Wait for a new copy of <tag>"; its one step is the spec sentence, with the date as `2 January 2006` in the Mac's time zone. Neither rule gives a command. Cost if wrong: words.

## File map

| File | Task | Responsibility |
|---|---|---|
| `internal/inventory/docker/client.go`, `internal/inventory/docker/use.go`, `internal/inventory/inventory.go`, `internal/inventory/docker/docker_test.go`, `internal/inventory/docker/use_test.go` | 1 | The tag time and the release of the pull tag |
| `internal/finding/pulladvice.go` (new), `internal/finding/pulladvice_test.go` (new), `internal/finding/finding.go`, `internal/finding/tier.go`, `internal/finding/alert.go`, `internal/finding/tier_test.go`, `internal/finding/alert_test.go` | 2 | The two rules, the fact, the cap and the alert |
| `internal/things/docker.go`, `internal/things/things.go`, `internal/things/docker_test.go` | 3 | The action, steps and effort of an entry |
| `internal/edb/schema.sql`, `internal/edb/imageflaws.go` (new), `internal/edb/imageflaws_test.go` (new), `internal/dryrun/tables.go`, `internal/engine/engine.go`, `internal/engine/docker.go`, `internal/engine/pulladvice_test.go` (new) | 4 | The first sight store and the wiring in `Run` |
| `app/Sources/FlareKit/Present/RowWords.swift`, `app/Tests/FlareKitTests/RowWordsTests.swift` | 5 | Short effort words |
| `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `AGENTS.md`, `TODO.md` | 6 | Docs |

### Task 1: The tag time and the release of the pull tag

Model: Sonnet. Conventions: `inventory-stays-on-the-mac.md`, `doubt-means-not-sure.md`, `tests-sit-beside-the-code.md`, `comments-explain-why.md`. Rulings: R686, R688, R437, R575.

**Files:**
- Modify: `internal/inventory/docker/client.go`, `internal/inventory/docker/use.go`, `internal/inventory/inventory.go`, `internal/inventory/docker/docker_test.go`, `internal/inventory/docker/use_test.go`

**Interfaces:**
- Produces (package `docker`): `Image.LastTagTime time.Time` (doc comment: when Docker last set a tag on the image, the zero time when unknown; R688). `Client.Images` fills it with one `GET /images/<url.PathEscape(id)>/json` per image that has a tag, read with `getJSON` into `struct{ Metadata struct{ LastTagTime time.Time } }`; any error leaves it zero and the list goes on.
- Produces (package `inventory`): on `DockerUse`, `TaggedAt time.Time \`json:"tagged_at,omitzero"\`` and `Release *BaseImageInfo \`json:"release,omitempty"\``. Doc comment: both are of `Pull` only; no field holds label text.
- Produces: `UseOf` sets, for an image with a `Pull` tag, `TaggedAt` from `Image.LastTagTime`, and `Release` from `ParseBaseImage(splitRef(Pull))` when it gives no reason, with `Product`, `Cycle`, `Variant`, `CycleIn` and `Ref: Pull` (the fields that the FROM line scan sets, `dockerfile.go`). An image with no pull tag gets neither.

- [ ] **Step 1: Write the failing tests.**
  - `docker_test.go`, `TestImagesReadTheTimeEachTagWasSet`, a handler on `serveDocker`: `/images/json` lists `sha256:a` (tag `app:1`), `sha256:b` (tag `app:2`), `sha256:c` (tag `app:3`) and `sha256:d` (no tag); `/images/sha256:a/json` answers `{"Metadata":{"LastTagTime":"2026-11-16T09:30:00.5Z"}}`, `sha256:b` answers `{"Metadata":{"LastTagTime":"0001-01-01T00:00:00Z"}}`, `sha256:c` answers status 500, and a request for `sha256:d` fails the test. Assert: no error; `a` has that time; `b` and `c` the zero time. `TestImagesKeepEveryDigestAndOnlyTheSourceLabel` stays as it is: its handler answers 404 to each inspect, and its `want` (zero times) still holds.
  - `use_test.go`, `TestUseOfGivesThePullTagItsReleaseAndTagTime`, rows (each an `Image` with `Digests` that make the tag pullable, unless the row says not): "an official tag of a cycle" (`golang:1.25` gives `Release{Product: "go", Cycle: "1.25", Ref: "golang:1.25"}` and `TaggedAt` equal to `LastTagTime`); "a flavour is kept" (`node:16-alpine` gives `nodejs`, `16`, `Variant: "-alpine"`); "a full Docker Hub name" (`docker.io/library/node:16` gives `nodejs` `16`); "a release name at the end of a tag" (`postgres:16-bookworm` gives `debian` `12` with `CycleIn: "codename"`); "a tag of no release keeps its time" (`worker:1`: `Release` nil, `TaggedAt` set); "a built image has neither" (no digest); "a local alias that is not pullable has neither" (tag `me/web:1`, digest of `node`).
- [ ] **Step 2: Run** `go test ./internal/inventory/docker/ -run 'TagWasSet|ReleaseAndTagTime|KeepEveryDigest'`. Expected: FAIL (unknown fields).
- [ ] **Step 3: Implement** the three fields and the inspect in `Images`, and the two fields in `UseOf`.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS. `TestGolden` and the engine tests must pass with no change of an expected file: their fake images have no tag time.
- [ ] **Step 5: Commit** the five files: "Read when each Docker tag was set and the release of the pull tag".

### Task 2: The two rules in the findings

Model: Sonnet. Conventions: `doubt-means-not-sure.md`, `hide-only-on-evidence.md`, `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `comments-explain-why.md`. Rulings: R686, R687, R689, R558, R69, R457.

**Files:**
- Create: `internal/finding/pulladvice.go`, `internal/finding/pulladvice_test.go`
- Modify: `internal/finding/finding.go`, `internal/finding/tier.go`, `internal/finding/alert.go`, `internal/finding/tier_test.go`, `internal/finding/alert_test.go`, `internal/finding/summary_test.go`

**Interfaces:**
- Consumes: `DockerUse.TaggedAt`, `DockerUse.Release`, `DockerUse.Pull` (Task 1); `latestSupported` (called with `feed.EcoRuntime`, as `BuildEOL` does for a base image), `rebuiltRef`, `EOLLookup` (`eol.go`, same package, unexported, no export needed).
- Produces (package `finding`):
  - `type PullAdvice struct { Rule string \`json:"rule"\`; Tag string \`json:"tag"\`; MoveTo string \`json:"move_to,omitempty"\`; PulledOn string \`json:"pulled_on,omitempty"\` }` and the constants `PullOutOfSupport = "out_of_support"`, `PullRebuildPending = "rebuild_pending"`. `Tag` is `DockerUse.Pull`; `MoveTo` is the new tag of rule 1 ("" when none is named); `PulledOn` is the date of rule 2 as `2 January 2006` in the given zone.
  - `Finding.Pull *PullAdvice \`json:"pull_advice,omitempty"\``.
  - `type ImageFlaw struct { Ref, Flaw string }` (the image tag as `Location.ImageRef`, and the `VulnID`).
  - `func ApplyPullAdvice(fs []Finding, lookup EOLLookup, shown map[ImageFlaw]time.Time, loc *time.Location) error`: sets `Pull` on each finding of kind `KindImagePackage` by R686, then R687, and sets `Facts` and `Tier` again from `FactsOf`; it caches one lookup per product; a lookup error leaves each finding of that product unchanged (no rule 1 and no rule 2) and the first error is returned after the whole list is done.
  - `Facts.PullWaits bool \`json:"pull_waits,omitempty"\``, set in `FactsOf` (so a stored finding gives the same facts, R687): `f.Pull` has rule 2, and not (a container of `Component.Docker.Containers` has `State == "running"` and (`Malicious` or `Exploited`)).
  - `Tier`: the cap of R558 also takes `f.PullWaits` (class image, notify or top gives list). `Alerts`: false when `PullWaits`, beside `ImageUnused`.

- [ ] **Step 1: Write the failing tests.**
  - `pulladvice_test.go`, `TestPullAdviceFollowsTheTagAndThePullTime`, one image package finding per row (`VulnID` `CVE-1`, `Location.ImageRef` the tag), `eol` rows `nodejs 16` out of support and `nodejs 22` supported with `Latest` `22.9.0`, `loc` `time.UTC`, shown time `S = 2026-11-10T12:00:00Z`; rows and the `Pull` they give:
    - "an out of support tag names the newest supported line": `node:16` gives `{out_of_support, node:16, node:22, ""}`.
    - "a flavour stays": `node:16-alpine` gives `MoveTo` `node:22-alpine`.
    - "no supported line names no tag": only the `16` row in the data gives `MoveTo` "".
    - "rule 1 wins over a later pull": `node:16`, tag time after `S`, gives `out_of_support`.
    - "a pull after the flaw was shown waits": `node:22`, tag time `2026-11-16T09:30:00Z`, gives `{rebuild_pending, node:22, "", "16 November 2026"}`.
    - "a tag of no release waits too": `worker:1`, same times, gives `rebuild_pending`.
    - "a pull before the flaw was shown changes nothing", "a pull at the time it was shown changes nothing", "no tag time changes nothing", "no stored sight changes nothing", "a flaw first shown after the pull changes nothing" (the shown map holds only `CVE-2`), "a built image changes nothing", "an image with no pull tag changes nothing": `Pull` nil.
    - "a lookup error changes nothing and is returned": the lookup fails for `nodejs`; `Pull` nil for `node:16` and for `node:22` with a later pull; the error is returned; a `worker:1` finding in the same list still gets rule 2.
  - `tier_test.go`, `TestAPulledImageWaitsInTheListUnlessARunningContainerMeetsAnAttack`, findings with rule 2 run through `ApplyPullAdvice`, rows with the tier and `Alerts`: "a high flaw of a used image" (`top` before) gives `list`, no alert; "a KEV flaw with a fix and a stopped container" gives `list`, no alert; "a KEV flaw with a fix and a running container" gives `notify`, alerts; "a malicious package and a running container" gives `notify`, alerts; "a low flaw stays hidden"; "rule 1 keeps the tier" (`node:16` high flaw stays `top`). Each row also asserts that `FactsOf` of the finding after a JSON round trip equals `f.Facts`.
  - `alert_test.go`: a row "a pulled image that waits never alerts" in `TestWhichFindingsAlert`, and `TestAPulledImageThatWaitsGetsNoReminder`: a KEV finding with an alert row 4 days old and rule 2 gives no reminder from `Reminders`. In `summary_test.go`, a row of the same finding: `BuildSummary` gives it no item.
- [ ] **Step 2: Run** `go test ./internal/finding/ -run 'PullAdvice|PulledImageWaits|WhichFindingsAlert|PulledImageThatWaits|Summary'`. Expected: FAIL (undefined names).
- [ ] **Step 3: Implement.** For rule 1, `rebuiltRef` gets a component of kind `KindBaseImage` with `Name` the name of the tag, `Version` the tag part, `SourceID` the pull tag and `BaseImage` the release; `repo` is the pull tag without `":"+Version`. Write the comment of the cap in `Tier` as R558's: which rule of engine design 3.3 and R69 it changes and why.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the eight files: "Mark the image flaws that a pull cannot fix".

### Task 3: The action of a Docker entry that a pull cannot fix

Model: Sonnet. Conventions: `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `comments-explain-why.md`. Rulings: R686, R687, R689, R555, R562, R563, R575, R457.

**Files:**
- Modify: `internal/things/docker.go`, `internal/things/things.go`, `internal/things/docker_test.go`

**Interfaces:**
- Consumes: `finding.PullAdvice`, `PullOutOfSupport`, `PullRebuildPending`, `Finding.Pull` (Task 2).
- Produces: constants `EffortMoveTag = "move_tag"` and `EffortWaitRebuild = "wait_rebuild"` beside `EffortPull`, with the labels of R689 in `effortLabels` (under the comment "Not board D words: the Docker pull advice plan gives them (ruling R689)"). In `fillEntry`, for the entries `EntryImage`, `EntryContainers`, `EntryCompose` and `EntryFromPull` of an image that is not built: when `top.Pull` has rule 1, the rule 1 action of R689 (`Type` `ActionRebuildImage`, no command, effort `move_tag`); else when every finding of the entry has a `Pull` with rule 2, the rule 2 action (no command, effort `wait_rebuild`); else the action of today. `entry.Commands` stays `[]` for both rules. The unused, no_fix and built entries do not change, and the only-unknown-fix override of `fillEntry` still comes last.

- [ ] **Step 1: Write the failing test** `TestThePullStepFollowsTheRulesInOrder` in `docker_test.go`, with findings made as the other tests of the file make them. Rows, each asserting the effort code, the title, the steps and `entry.Commands`:
  - For each of image, containers (one running container `web`), compose (one service, file `/r/compose.yaml`) and from_pull (`/r/Dockerfile`, line `node:16`): "no rule keeps the pull" (effort `pull`, a `docker pull` or `docker compose build --pull` command as today); "rule 1 moves the tag" (effort `move_tag`, title "Move node:16 to node:22", the two steps of R689 for that kind, no command); "rule 1 with no tag named" (title "Move node:16 to a supported tag"); "rule 2 waits" (effort `wait_rebuild`, title "Wait for a new copy of node:22", the one step "You pulled node:22 on 16 November 2026. The flaws are still in that copy, so a new pull helps only after the image is rebuilt.", no command, and for containers no `docker compose up -d`).
  - "rule 2 on some flaws only keeps the pull": two findings, one with rule 2 and one with none: effort `pull`, the pull command.
  - "an unused image keeps its docker rmi": a proven unused image with rule 1: entry `unused`, effort `remove`.
  - "a flaw with no fix stays in no_fix": effort `no_fix`.
  - "only unknown fixes check the advisory": rule 2 on every finding and every fix unknown: effort `check_advisory`.
  - "the from_tag entry of the line does not change": an end-of-life base image finding of the same line keeps the action of R457.
- [ ] **Step 2: Run** `go test ./internal/things/ -run PullStepFollowsTheRules`. Expected: FAIL.
- [ ] **Step 3: Implement.** One helper per rule in `docker.go`, called from `fillEntry` before its existing switch gives the pull, so that the other entry kinds read as before.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the three files: "Give a Docker entry the step of a pull that cannot help".

### Task 4: The first sight of each flaw and the scan

Model: Opus. Conventions: `hide-only-on-evidence.md`, `doubt-means-not-sure.md`, `unit-tests-do-not-sleep.md`, `tests-check-meaning-not-words.md`, `comments-explain-why.md`. Rulings: R687, R688, R471, R534, R558, R671, R672.

**Files:**
- Modify: `internal/edb/schema.sql`, `internal/dryrun/tables.go`, `internal/engine/engine.go`, `internal/engine/docker.go`
- Create: `internal/edb/imageflaws.go`, `internal/edb/imageflaws_test.go`, `internal/engine/pulladvice_test.go`

**Interfaces:**
- Consumes: `finding.ApplyPullAdvice`, `finding.ImageFlaw` (Task 2); the entry actions (Task 3); `Image.LastTagTime` (Task 1).
- Produces (package `edb`): the table `image_flaws_shown (ref TEXT NOT NULL, flaw TEXT NOT NULL, first_shown TEXT NOT NULL, PRIMARY KEY (ref, flaw)) WITHOUT ROWID` with `CREATE TABLE IF NOT EXISTS` and a comment as the one of `thing_marks`; `type ImageFlawRow struct { Ref, Flaw string; FirstShown time.Time }`; `func (d *DB) ImageFlawsShown() ([]ImageFlawRow, error)` (a row with a bad time is left out); `func (d *DB) SaveImageFlawsShown(rows []ImageFlawRow, dropOthers bool) error` (one transaction: each row keeps the earlier of the stored and the given time; with `dropOthers`, every row not given is deleted).
- Produces (package `dryrun`): `"image_flaws_shown": ClassScan` in `TableClasses`.
- Produces (package `engine`): `func imageFlawsShown(fs []finding.Finding) []edb.ImageFlawRow` in `docker.go`: for each image package finding with a tier other than hidden, the earliest `FirstSeen` of each `{Location.ImageRef, VulnID}`. In `Run`: read `ImageFlawsShown` before the passes (a read error is an error line, and the pass gets no stored sight); call `finding.ApplyPullAdvice(fs, db.EOL, shown, time.Local)` right after `ApplyCommandLineToolsPython` and before `storeFindings` (an error is the line "the end-of-life data of image tags could not be read, so their pull steps stay: <err>"); after `storeFindings` has set `FirstSeen`, and only when the scan saves (`saves`), call `SaveImageFlawsShown(imageFlawsShown(fs), dockerCov.images)` (an error is an error line, as the write of the thing marks is). `cacheVersion` and its comment do not change.

- [ ] **Step 1: Write the failing tests.**
  - `imageflaws_test.go`, `TestImageFlawsShownKeepTheEarliestTimeAndDropOnlyWhenAsked`: save `{a, CVE-1, t2}`; save `{a, CVE-1, t1}` with `t1` before `t2` and `{a, CVE-2, t3}`: the read gives `t1` and `t3`; save `{a, CVE-1, t4}` later with `dropOthers` false: `t1` and `CVE-2` stay; save only `{a, CVE-1, t4}` with `dropOthers` true: only `{a, CVE-1, t1}` is left.
  - `pulladvice_test.go`, with the fake Docker of `docker_test.go`, the image folder of `alpineImage(t)` (its musl finding is certain, in KEV and has a fix), `ownerDockerOptions`, `Options.Now` fixed per scan and `NoNotifyState` false (a recording scan), as `TestAnUnusedImageNeverAlertsUntilAContainerUsesIt` sets it:
    - `TestAnOutOfSupportTagMovesWithNoPull`: the image tagged `node:16` with `Digests` `node@sha256:d1`: its entry has effort `move_tag`, the title names `node:22`, and no command of the output holds `docker pull`.
    - `TestAPullAfterTheFlawsWereShownWaits`: tag `node:22`, a stopped container (so the image is used and not running). Scan 1 at `T0` with `LastTagTime` `T0` minus one day: effort `pull`, the entry's time word is `today`. Scan 2 at `T0` plus one day with `LastTagTime` `T0` plus one hour: effort `wait_rebuild`, the step names the date of `T0` plus one hour in `time.Local`, the time word is `later`, and the musl finding in `findings` has tier `list`.
    - `TestAPullThatBringsANewCopyWithTheSameFlawsWaits`: as above, but scan 2 lists a new image ID and digest for `node:22` with the same file system: the finding keys are new, and the entry still has effort `wait_rebuild`.
    - `TestARunningImageUnderAttackKeepsItsTierAfterAPull`: as the second test with the container running: the time word stays `today`, the effort is `wait_rebuild`, and the musl finding keeps tier `notify`.
    - `TestAnUnreadableTagTimePutsTheTierBackWithNoNewAlert`: the second test, then scan 3 with `LastTagTime` zero: effort `pull`, time word `today`, and scan 3 gives no notification (the alert of scan 1 holds).
    - `TestTheFirstSightOfAFlawSurvivesScansThatDidNotSeeTheImages`, rows, each after scan 1 and before scan 2 of the second test: "a scan with Docker off" (`dockerStopped`), "a dry scan" (`NoNotifyState` true, no `KeepState`): scan 2 still gives `wait_rebuild`. And "a dry first scan stores nothing": with scan 1 dry, scan 2 gives `pull`. And "an image that leaves drops its sight": a scan with Docker on and no image, then the image back with a later tag time, gives `pull`.
    - `TestAChecksKeepAndUseTheFirstSight`, from `groupMac(t)` and its whole-Mac recording scan, as `check_test.go` starts (a merge needs a saved whole-Mac scan, R672), with its `worker:1` image (a tag of no release; its from_pull entry): rows "a code check keeps the sight" (a code check with `Merge` and `KeepState`, then a docker check with `LastTagTime` after the first scan: effort `wait_rebuild` on the from_pull entry of `worker:1`) and "a docker check reads it" (the docker check alone gives the same).
  - The existing `TestEveryTableOfTheEngineDatabaseHasAClass` of `internal/dryrun` fails until the table is named.
- [ ] **Step 2: Run** `go test ./internal/edb/ ./internal/dryrun/ ./internal/engine/ -run 'ImageFlaws|EveryTableOfTheEngineDatabase|OutOfSupportTag|PullAfter|PullThatBrings|RunningImageUnderAttack|UnreadableTagTime|FirstSightOf|ChecksKeepAndUse'`. Expected: FAIL.
- [ ] **Step 3: Implement.** Write the comment above the new calls in `Run` with R687 and R688: why the pass runs before `storeFindings` (the stored JSON and `FactsOf` of marks and sent rows must see the rule), and why the write comes after it (`FirstSeen`).
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS, with `TestGolden` and the app's Docker fixture unchanged: no fake image of the golden cases or of `groupMac` has a tag time, and their tags (`api:1`, `web:1`, `worker:1`, `db:1`, `old:1`, `spare:1`) map to no release, so neither rule applies (checked at `311bb73`; `node:16-alpine` there is only a FROM line). If a later test adds such an image, run `scripts/app-fixture.sh` and commit the fixture with this task.
- [ ] **Step 5: Commit** the seven files: "Store when Flare first showed each image flaw and apply the pull advice in each scan".

### Task 5: The short words of the two efforts

Model: Sonnet. Conventions: `tests-earn-their-place.md`. Rulings: R689, R545, R563.

**Files:**
- Modify: `app/Sources/FlareKit/Present/RowWords.swift`, `app/Tests/FlareKitTests/RowWordsTests.swift`

**Interfaces:**
- Produces: `shortEffort` gives "Move tag" for `move_tag` and "Wait" for `wait_rebuild`, under the comment of the Docker efforts (rulings R563 and R689). No other app file changes.

- [ ] **Step 1: Write the failing test:** the rows `("move_tag", "Move tag")` and `("wait_rebuild", "Wait")` in the arguments of `shortEffortWordsFollowTheTable`.
- [ ] **Step 2: Run** `(cd app && swift test --filter RowWordsTests)`. Expected: FAIL (the two rows give the engine's words).
- [ ] **Step 3: Implement** the two cases.
- [ ] **Step 4: Run** the tests, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit** the two files: "Give the two new Docker efforts short words in the rows".

### Task 6: Docs

Model: Sonnet. Conventions: `docs-in-simple-english.md`. Rulings: R686 to R689.

**Files:**
- Modify: `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `AGENTS.md`, `TODO.md`

- [ ] **Step 1: Rulings.** Add the section "Docker pull advice (2026-11-16)" at the end, with a short paragraph from spec 1 (the owner's `golang:1.25` case) and R686 to R689 as written in this plan and what the build changed. R687 says, in those words, that it changes the tier table of engine design 3.3 and the alert rule R69, which the owner approved, by owner decision of 2026-11-16.
- [ ] **Step 2: QA.** Add "## 4ag. Docker pull advice, please verify" after the last section, from spec 3: (1) the card of `golang:1.25` says "Move golang:1.25 to golang:<newest supported>", has no `docker pull` command, and its row says "Move tag"; (2) before and after a `docker pull` of a supported tag that has flaws, run `docker image inspect --format '{{.Metadata.LastTagTime}}' <tag>` and tell the agent whether the time moved, also when the pull says "Image is up to date" (R688 depends on it); (3) after that pull, press Check again or Scan now: the card says "You pulled <tag> on <date>. The flaws are still in that copy, so a new pull helps only after the image is rebuilt.", gives no command, and the image is in the Low tab; (4) quit and start Flare: it stays so; (5) an image that a running container uses with a flaw that attackers use keeps its tab after a pull; (6) the reason sign of an image that waits in the Low tab (it keeps the sign of its flaws, R687): tell the agent if it reads wrong. Add "and the Docker pull advice check in section 4ag" to the `docs/QA.md` bullet of `AGENTS.md`.
- [ ] **Step 3: Repo map and status.** In `AGENTS.md`: `internal/inventory/docker/` (`Image.LastTagTime` from the image inspect; `UseOf` sets `TaggedAt` and `Release` of the pull tag), `internal/inventory/` (`DockerUse.TaggedAt`, `DockerUse.Release`), `internal/finding/` (`ApplyPullAdvice` in `pulladvice.go`, `Finding.Pull`, `Facts.PullWaits`, the cap in `Tier` and the stop in `Alerts`, R686 and R687), `internal/things/` (the efforts `move_tag` and `wait_rebuild`, R689), `internal/engine/` (the pass after `ApplyCommandLineToolsPython` and before `storeFindings`, and the write of the first sight, R688), `internal/edb/` (the table `image_flaws_shown`), `app/` (the short effort words). `docs/DECISIONS.md`: the decision of 2026-11-16, "both rules" (owner). `TODO.md`: the build state and the QA step that waits.
- [ ] **Step 4: Run** `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, then the other two verification commands. Expected: PASS. Search the docs for "Pull a new copy" and fix each claim that is no longer always true (dated records under `docs/superpowers/` and the old QA sections stay).
- [ ] **Step 5: Commit** the docs: "Write down the rulings and the owner's check of the Docker pull advice".
