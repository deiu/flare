# Flare: decisions and status

Last update: 2026-11-07 (app stages 1, 3 and 4 built; repo fix plan built; phase 1 of the feed hosting, the feed decoupling, built; the Docker feed service built; phase 2 of the feed hosting, the `signals` split and the Atom changelog, built; phase 3 of the feed hosting, the upload to Cloudflare R2 and "an older seq is not newer", built). Use this file to continue the work on a different computer.

## 1. Where the work is

| Step (spec section 12) | State |
|---|---|
| 1. Pipeline (Go) | Done. On `main`, all tests pass (also with `-race`). Two full live runs and one incremental live run passed. The test harness plan (`docs/superpowers/plans/2026-11-05-pipeline-test-harness.md`) adds a golden set, a publish check and a round trip test. |
| 2. Engine (Go): sync, scan, match | Tasks 1 to 22 done, reviewed and on `main`. Task 23, the live QA: layers 2 and 3 pass with no open difference (2026-11-05). The owner's nine QA decisions are built (plan `docs/superpowers/plans/2026-11-05-qa-decisions-and-storage-bounds.md`, rulings R56 to R65) and checked live. Left for the owner: step 8 (agent check), the container part of step 7, and the "Still open for the owner" list of the report. The alert rules (R69 to R72, plan `docs/superpowers/plans/2026-11-05-alert-rules.md`) are built. The engine work for design D is built (things, done things, "Tomorrow"; plan `docs/superpowers/plans/2026-11-05-things.md`, rulings R76 to R103). The numbers are in `docs/superpowers/reports/2026-11-engine-first-run.md`. The QA plan is `docs/QA.md`. |
| 3. UI design talk with the owner | Started 2026-11-05. The owner chose a direction (option D, "Focus") and the app icon (the arc flare) for now. The boards, renders and briefs are in `docs/design/ui/`. The alert rules and the daily summary are decided (ruling R69). The engine changes that the design needs are built (plan `docs/superpowers/plans/2026-11-05-things.md`). It ended for stage 1: the owner approved the app stages spec on 2026-11-06, and stage 1 is built from design D. The design is not final, so later stages may change details (`docs/design/ui/README.md`). |
| 4. App (Swift, SwiftUI) | Stage 1 is built and waits for the owner's live check (plan `docs/superpowers/plans/2026-11-05-app-stage-1.md`, spec `docs/superpowers/specs/2026-11-05-app-stages-design.md`, rulings R104 to R136; the repo fix plan on top of it, spec `docs/superpowers/specs/2026-11-06-repo-fix-plan-design.md`, rulings R151 to R168, and the later app changes R169 to R173 and R176; the plan fixes after the owner's dry run of the agent prompt are R174 to R179). Stages 3 ("Tell": macOS notifications, the daily summary, the app's "Flare cannot see" alert) and 4 ("Settings": a Settings window with the summary time, start at login, the code folders, agent access and the Health tab) are built and wait for the owner's live check too (plan `docs/superpowers/plans/2026-11-06-app-stages-3-4.md`, Tasks 1 to 19, rulings R180 to R267 without R230 and R254, the later app rulings R291, R295 to R297, R309 and R380, and the engine rulings R254 and R290 of the code folders). The Swift package is in `app/`; `scripts/build-app.sh` makes `build/Flare.app`. The owner's steps are in `docs/QA.md`, section 4b (stage 1) and section 4c (stages 3 and 4). |
| Feed hosting, phase 1: decouple the app from the pipeline | Built (2026-11-07), on `main`, all tests pass. It waits for the owner's live check in `docs/QA.md`, section 4d. An agent ran the engine part of section 4d in isolation on 2026-11-07, with test keys and a scratch feed: all its checks passed and it found no bug (report `docs/superpowers/reports/2026-11-07-feed-decoupling-agent-qa.md`). The app steps and the steps with the owner's real data still wait for the owner. The engine takes its trusted keys (`internal/feedtrust/trust.json`, the key of this Mac only) and its feed address from its build, and reads no key or setting from the pipeline's folder. A build with no address reads the local feed folder (the development fallback); `scripts/build-app.sh --notarize` refuses it. The pipeline signs `expires`, `next_key` and `moved_to`. The engine follows a signed key rotation and one signed move, asks for the manifest with conditional requests, and gives `feed_expires`, `feed_checked` and `feed_source`, which the Health tab shows. Spec `docs/superpowers/specs/2026-11-07-feed-hosting-design.md` (phases 2 and 3 have their own row), plan `docs/superpowers/plans/2026-11-07-feed-decoupling.md` (Tasks 1 to 12), rulings R310 to R360 without R326 to R329 and R335 to R337, which are unused. |
| Feed service in Docker | Built (2026-11-07), on `main`. It is an alternative to the launchd job: `Dockerfile`, `docker-compose.yml` and `deploy/docker/` run the pipeline once an hour and serve the feed on `127.0.0.1:8787` from a Docker volume; `flare-import` copies the data of a launchd install into the volume, `make docker-start` and `make docker-rebuild` start it after the checks of `scripts/docker-guard.sh`, and `make docker-stop` stops it. An agent tested it with a test key and test volumes only. It waits for the owner's check in `docs/QA.md`, section 4e. Steps in `deploy/docker/README.md`, rulings R361 to R379. There is no plan file. |
| Feed hosting, phases 2 and 3: the `signals` split, the Atom changelog, Cloudflare R2 | Phase 2 is built (2026-11-07), on `main`, all tests pass: Tasks 1 to 8 of plan `docs/superpowers/plans/2026-11-07-feed-hosting-phases-2-3.md`, rulings R381 to R386 and R398 to R406. It waits for the owner's check in `docs/QA.md`, section 4f, part A. The `signals` source writes the shards `kev`, `epss` and `severity`, and the old `signals` shard while `legacy_signals` is true (the default), for apps of an older build. The engine reads only the three new shards; its database goes to schema 6, which keeps the marks and needs no `sync --reset`. Publish writes `changes.atom`, an unsigned Atom changelog of the last 100 publishes that changed a record, next to the manifest; Flare apps do not read it. Phase 3 is built (2026-11-07), on `main`, all tests pass: Tasks 9 to 20, rulings R387 to R397 and R407 to R417. With `upload.enabled` (off by default), each run uploads the published feed to a Cloudflare R2 bucket through the S3 API, with its own Go code (`internal/upload`): the shard files first, then the manifest, then `changes.atom`, then the cleanup of old files after `delete_grace` (48 hours). The order of a run is sources, publish, upload, compaction. A failed upload is exit code 5 and the result `not_uploaded`; the next run uploads what is missing. `flare-pipeline upload` uploads with no run, and `upload --check` checks the bucket. The Docker feed service uploads through `docker-compose.upload.yml`. The engine treats an older manifest of the same feed as "not newer": it keeps its data and the scan shows one line (R394). Both phases wait for the owner's steps in `docs/QA.md`, section 4f: part A (phase 2), then part B (phase 3, the Cloudflare setup and the first upload). The owner has not run part A yet. |

Next, in this order (keep this list current; remove a line when its work is done):

1. Feed hosting, the owner's checks: `docs/QA.md` section 4f, part A, steps 1 to 11 (phase 2, the `signals` split and the changelog). Then part B, steps 1 to 14 (phase 3: the Cloudflare setup, the first upload, the failed upload and the cleanup). Part B needs part A first.
2. Feed hosting, the agents' commits. The commit "Keep the tests off the feed URL of trust.json" is done (R418). The controller commits "Embed the feed URL of the CDN" (plan `docs/superpowers/plans/2026-11-07-feed-hosting-phases-2-3.md`, "Execution notes"). It is a data change of `feed_url` in `internal/feedtrust/trust.json`, plus the doc lines that it makes false, and `make check` must pass with the URL in place. A build with no override then reads the CDN. The lines that the embed commit fixes:
   - the `internal/feedtrust/` row of `AGENTS.md`;
   - `docs/QA.md` section 2.3 (`bin/flare-engine` reads the local feed), section 4b step 1 (the fallback line), and section 4d steps 1, 10 and 11 (the "development fallback" line, "until phase 3", and the command `FLARE_FEED_URL= scripts/build-app.sh --notarize`, which then builds the app and uploads it to Apple);
   - `deploy/docker/README.md` section 7, and `README.md` (the intro and section 1, "a build with no address reads the folder", and the fallback line of section 2);
   - the phase 1 row of this file.

   A build that reads the local folder then needs `FLARE_FEED_URL=file:///Users/<you>/Library/Application%20Support/flare-pipeline/feed`.
3. Feed hosting, the owner's checks after the embed: `docs/QA.md` section 4f, part B, steps 15 to 17.
4. The owner's other live checks. App stage 1 and the repo fix plan: `docs/QA.md` section 4b, steps 1 to 33 (steps 32 and 33 check the plan fixes of 2026-11-06: `testdata` skipped, the pip pin step, Go v0 updates, "Rotate the secrets" only for an installed npm package, the parent of a held npm package, and what brings in a package with no fix). App stages 3 and 4: `docs/QA.md` section 4c, steps 1 to 30. The feed decoupling: `docs/QA.md` section 4d, steps 1 to 11 (an agent proved the engine part with test data; the app steps and the steps with the owner's real data wait). The Docker feed service: `docs/QA.md` section 4e, steps 1 to 10.
5. App stage 2, "Act", after the owner's check of stages 3 and 4 (spec `docs/superpowers/specs/2026-11-05-app-stages-design.md`): "Tomorrow", "Not relevant…" for a whole thing (an engine change), the progress line, and the scans that record the thing state without notifications. "Copy" is already built (R151). It needs a plan first.
6. Open engine checks for the owner (row 2): QA step 8 (agent check), the container part of step 7, and the "Still open for the owner" list of the engine report.
7. Feed hosting: end the `signals` overlap with `legacy_signals: false` in the owner's configs, after part A of section 4f passes on every Mac that runs Flare, and before a build that other people use carries the feed URL (section 4, item 11).

Documents:

- Agent guide (read it first in a new session, any harness, then this file): `AGENTS.md`, with the code conventions in `docs/conventions/`
- Design (approved by the owner): `docs/superpowers/specs/2026-11-03-flare-design.md`
- Engine and test harness design (approved by the owner on 2026-11-04): `docs/superpowers/specs/2026-11-04-flare-engine-design.md`
- Pipeline plan (all 18 tasks done): `docs/superpowers/plans/2026-11-03-flare-pipeline.md`
- Pipeline test harness plan (the golden set of the record conversion, the publish check, the round trip test): `docs/superpowers/plans/2026-11-05-pipeline-test-harness.md`
- Engine plan (23 tasks; 1 to 22 done, Task 23 is the QA): `docs/superpowers/plans/2026-11-04-flare-engine.md`
- QA plans (the engine live check, the owner's checks of the app, the feed decoupling, the Docker feed service and the feed hosting phases 2 and 3 with the Cloudflare setup, and what waits for the owner): `docs/QA.md`
- Live run report with all numbers: `docs/superpowers/reports/2026-11-pipeline-first-run.md`
- Engine live QA report: `docs/superpowers/reports/2026-11-engine-first-run.md`
- Every ruling made during the build: `docs/superpowers/rulings.md`
- How to run the pipeline with launchd: `deploy/README.md`
- How to run the pipeline with Docker instead (an hourly service, the feed in a Docker volume, served on `127.0.0.1:8787`): `deploy/docker/README.md`
- UI design (the chosen direction, the boards and their renders): `docs/design/ui/README.md`
- Feed hosting design (the feed decoupled from the pipeline Mac, then hosted on Cloudflare R2, in three phases): `docs/superpowers/specs/2026-11-07-feed-hosting-design.md`
- Feed decoupling plan (phase 1 of the feed hosting; Tasks 1 to 12 done): `docs/superpowers/plans/2026-11-07-feed-decoupling.md`
- Feed hosting phases 2 and 3 plan (the `signals` split, the Atom changelog, the R2 upload; Tasks 1 to 20 done): `docs/superpowers/plans/2026-11-07-feed-hosting-phases-2-3.md`
- The agent's QA run of the feed decoupling (the engine part of `docs/QA.md` section 4d): `docs/superpowers/reports/2026-11-07-feed-decoupling-agent-qa.md`
- Getting started guide for people (publish the feed, build and install the app, set up agent access): `README.md`

## 2. Continue on a different computer

1. Install Go 1.26.3 or later and Git (the engine plan raises the module to Go 1.26.3).
2. Clone: `git clone git@github.com:deiu/flare.git && cd flare`
3. Test: `go test ./...` (the live tests run only with `FLARE_LIVE=1`).
4. Build: `go build -o bin/flare-pipeline ./cmd/flare-pipeline`
5. Make the local config `pipeline.local.yaml` (it is git-ignored). The live runs used:

   ```yaml
   osv_ecosystems: [npm, PyPI, Go, Debian, Alpine]
   ```

   All other keys use the defaults in `pipeline.example.yaml`.

6. Signing key. Copy `feed.key` and `feed.key.pub` from `~/Library/Application Support/flare-pipeline/` on the pipeline Mac through a safe channel. Never put the key in Git. A new key from `bin/flare-pipeline keygen` does not work for the apps: a build trusts only the keys in `internal/feedtrust/trust.json` (owner decision 2026-11-07), so a new key needs its public key there and a new app build, or a key rotation (`deploy/README.md`).
   The second Mac made its own key on 2026-11-04. Its local feed is refused by the builds now, unless the CLI gets `--pubkey` with that key. `cmd/flare-harness` has no key flag, so harness layers 2 and 3 run only on the pipeline Mac. Never copy `pipeline.db` or the feed folder between Macs.
7. First run: `bin/flare-pipeline run --config pipeline.local.yaml --full`. It takes about 25 minutes (about 20 of them are NVD lookups), uses about 340 MB of memory and writes about 40 MB.

The store (`pipeline.db`), the feed and the cache are local data. They are not in Git. A new computer makes them again with the first full run. Do not copy a `pipeline.db` without its feed folder (see "this run would be seq N" in `deploy/README.md`).

Do not start the launchd job or the Docker services (`docker compose up`) as part of the work. The owner installs and starts them (steps in `deploy/README.md` and `deploy/docker/README.md`).

## 3. Owner decisions

From the design talk:

- Product: a native macOS app for developers that tells them which known vulnerabilities affect their Mac and their code, and what to do.
- Users: developers on macOS.
- Three scans in the first version: tools on the Mac, lock-file dependencies in codebases, and Docker (Docker Desktop, Dockerfiles, local images).
- Success test: correct findings on the owner's Mac and repos, with no false positives.
- Notification rule: "Notify for KEV or critical exposed tools; skip low severity." Changed by R69 (see the alert rules below).
- A `not_sure` match of high or critical severity gets a "not sure" label in the list.
- A notification has the severity and how to fix it.
- Architecture: a pipeline collects and processes the sources and publishes static signed files. The app downloads them. A CDN can serve the files later; for now everything is local.
- The pipeline and the engine are in Go. The app is in Swift.
- The first version runs only on the owner's Mac. No external infrastructure until the owner is happy with the results.
- The pipeline must not use too much of the Mac (processes, fan out, memory).
- Check the findings against `npm audit` and other audit tools when the engine exists.
- The app must look very good. The UI talk comes before the app work.
- Distribution and business model: later.
- Execution: subagent-driven, as far as possible without questions, with live tests.
- Integration: push straight to `main` (2026-11-03).
- 2026-11-06 (owner): a notarized build is allowed, with the owner's personal Developer ID (team 9NH9RD9DM5) only; the company identity is never used. This changes the approved app stages spec, which listed notarization as a non-goal. One-time step: `xcrun notarytool store-credentials flare-notary --apple-id <apple id> --team-id 9NH9RD9DM5` (it asks for an app-specific password). Then `scripts/build-app.sh --notarize` builds the notarized app.

From the engine design talk (2026-11-04, details in the engine design):

- The worst error is a false alarm that makes someone act now with no real threat.
- A vulnerable package that the code does not call, or a test-only tool, is a real finding with a lower urgency. It is not a false positive.
- Each finding shows its blast radius. The user can mark a finding as irrelevant, with a reason.
- All three scans in the first version of the engine.
- The engine command line is for the test harness only. The UI comes soon after.
- Golden set in three layers. Layer 3 (the owner's Mac and repos, personal and work) stays on each Mac, with no sync.
- The builder reviews each harness difference. The owner checks only "Flare only, certain" differences.
- Packages in Docker images notify only for KEV, a certain malicious package, or a critical CVE in a running container with a published port. Changed by R69: only a certain malicious package or a KEV (or vendor-noted) finding with a fix alerts; the rest goes into the daily summary.
- The user's local agent can read the findings and notifications and help act on them (engine design section 12). The findings may then go to the agent's model provider: an accepted exception to "the inventory stays on the Mac", after a warning.

From the engine QA (2026-11-05, details in `docs/superpowers/reports/2026-11-engine-first-run.md` and the plan `docs/superpowers/plans/2026-11-05-qa-decisions-and-storage-bounds.md`), all (owner):

- The Go call check first checks imports (33 MB); the call analysis runs only where the vulnerable package is imported, with its own limits (soft 1 GiB, hard 1.5 GiB). The 300 MB target stays for the engine process.
- The engine database stores records compressed, drops a distro shard that no scan needed for 30 days, and cleans up stale rows. Stored data must have a bound, and data that is no longer useful (for example a fixed finding) is discarded. The owner's marks and the harness reviews must survive the cleanup.
- One notification per app update (the group of an alert or a summary item), like the macOS group.
- The cost of R50 is accepted.
- Browsers: Arc and Zen first, through the browser engine they ship; then Edge, Brave, Vivaldi, Opera and Dia. Electron apps later, as "not sure" list items.
- Homebrew: map the formulas that matter most to their CVE products, starting with the formulas on the owner's Mac.
- Go call check: use the newest Go on the Mac, add a "run go mod download" hint for missing modules, and match the stdlib of a go.mod at the Go that builds it.
- Rulings R50 to R55 are approved.
- Rulings R56 to R65 (the build of these decisions), R66 and R67 (the two decisions below), and R68 (the publish check and the other pipeline test decisions, listed below), wait for the owner's check.
- 2026-11-05: a host browser (Arc, Zen) gives one notification when its engine is behind an upstream release that fixes a vulnerability that would notify if the match were certain. Each finding stays `not_sure` and the notification says "not sure" (ruling R66). This changes the approved rule that a not_sure match never notifies. Changed by R69: the group alerts only for a flaw that attackers use and that has a fix; otherwise it is an item of the daily summary.
- 2026-11-05: a host browser's engine group notifies again when the engine looks stuck (the same engine version, a new due finding, and 30 days since the last notification of the group), at most once in 30 days, and never only because Chrome shipped a new major (ruling R67). Changed by R69: the reminder is an item of the daily summary, not an alert.
- 2026-11-05 (owner): the pipeline test gaps are closed by a golden set for the record conversion, a publish check and a round trip test from the pipeline through the engine (plan `docs/superpowers/plans/2026-11-05-pipeline-test-harness.md`). A publish that loses many records of a shard is refused (exit code 4), and `run --accept-drops` accepts it for one run.
- 2026-11-05 (builder, ruling R68): the check refuses a shard that loses more than 100 records and more than 10% since the last manifest. Removing an ecosystem from the config is not a drop today. After a source fix, an OSV or CVE List shard needs one `--full` run to get its records back.
- 2026-11-05 (owner): no CI for now. The local gate (`go vet ./... && go test -race ./...` and the docs gate) runs before each push.

From the UI design talk (2026-11-05, details in `docs/design/ui/README.md`), all (owner):

- The direction is option D, "Focus": the style of option A with the approach of option B (one "Next up" card first, the rest waits), with much less information in the main view. The owner accepted it "for now".
- The soft button next to the main button is "Tomorrow". It moves a thing to tomorrow.
- The app icon is the arc flare (candidate A): a trail that rises to a 4-point spark. The spark is hollow when there is nothing to do and filled when there is.
- The urgent color is warm red `#f7867a` (candidate D). It replaces peach, which looked orange and was too similar to the apricot of "Critical flaw".
- The alert rules (ruling R69). This changes the approved rule "Notify for KEV or critical exposed tools", the critical rules for code and images, and R66. Flare interrupts the person only for a proven threat: a certain finding that is malicious, or that attackers use (KEV, Apple's note, or Google's "exploit exists in the wild" note) and that has a fix. Everything else that is due goes into one daily summary at a time that the person chooses. The first scan never interrupts. An open alert gives one reminder after 3 days. Flare alerts once when it has had no new feed or no finished scan (ruling R73) for 3 days. The plan is `docs/superpowers/plans/2026-11-05-alert-rules.md`. The owner approved the matching text of the convention `doubt-means-not-sure` on 2026-11-05.
- The engine data for design D ("things", spec `docs/superpowers/specs/2026-11-05-things-design.md`), approved "for now"; the owner checks it in the live QA of the app. A thing is one unit that the person fixes in one sitting (one app, macOS, Homebrew, one runtime, one extension, one repo). "Tomorrow" puts a thing aside until the next daily summary; then it shows again with the same urgency, and an alert alerts again. A thing is done only when Flare looked again and did not find it. Two more reason labels: "Out of support" and "Security fix".
- The app is built in stages. Each stage is a working app that the owner can install and test, so the owner does not wait for the final version (owner, 2026-11-05). The owner approved the four stages and the stage 1 plan on 2026-11-06 (spec `docs/superpowers/specs/2026-11-05-app-stages-design.md`, plan `docs/superpowers/plans/2026-11-05-app-stage-1.md`).
- 2026-11-06 (owner feedback on stage 1; this changes the approved stage 1 spec): (1) the time of the last scan sits next to "Scan now" in the header (R141, which changes R115); (2) the popover shows the scan state, a spinner and "Scanning…", while a scan runs; (3) the detail view has a button that opens the app, or Software Update (R142); (4) the detail view lists the flaws that the update fixes, with a link to the details of each and its ID (R137, R139); (5) the same list shows all flaws on its own page. The rulings are R137 to R147.
- 2026-11-06 (owner, "Add the two parts"): at launch the app shows the saved result of the last scan with its time, through the new `flare-engine last`, and then scans as before. "For the first time" shows only when no scan has finished on this Mac. The rulings are R169 to R171.
- 2026-11-06 (owner): the spec of the repo fix plan, a short plan for each project folder of a repo with the right place to open and the right next steps (`docs/superpowers/specs/2026-11-06-repo-fix-plan-design.md`), "looks good".
- 2026-11-06 (owner, "go"; this changes the first design of section 4 of that spec, and moves "Copy" from stage 2 to now): no catalog of editors, terminals or agents. The editor list comes from macOS; "Copy" on a command gives one line with `cd`; one "Copy prompt" works for every agent (ruling R151, others R152 to R165). The owner's steps are in `docs/QA.md`, section 4b.
- 2026-11-06 (owner): the "On this Mac" section of the popover is now "Apps and tools", because it also holds macOS, Safari, Homebrew, runtimes, extensions and Docker images. This changes the approved board D words.
- 2026-11-06 (owner, "it's too big now"): the "How to fix" button of the Next up card is as wide as its words and 28 pt high, under the title, in place of the full-width 44 pt button of board D.
- 2026-11-06 (owner, "let's list the repos/projects instead of the \"Update ..\" text"): a repo shows its name as its title in the lists, the Next up card and the detail view, in place of "Update the dependencies of <repo>". This changes the repo rows of board D (ruling R172).
- 2026-11-06 (owner, "Skip testdata"; this closes the open decision on findings in test files): the code scan and the Dockerfile scan skip every folder named `testdata`, as they skip `node_modules` and `vendor`. The go tool never builds such a folder, so a lock file there is a test input and nothing in it is installed. Folders named `test`, `tests` or `fixtures` are still scanned, because real projects use them. After the next scan, the findings from the test inputs of the flare repo go away; a repo whose only findings were in `testdata` shows as a done thing, although nothing was fixed.
- 2026-11-06 (owner, "Check the code signature"; this changes ruling R189 of the stages 3 and 4 plan): the Flare app may set the folders and turn on agent access without the typed `yes` only when the engine's parent is the `Flare` binary next to it and is signed by the same team as the engine. A program named `Flare` that an agent writes next to the engine does not pass. An ad hoc build cannot use this path.
- 2026-11-06 (builder): the harness compares on the same lock files. npm audit and govulncheck do not run in `testdata`, and the osv-scanner findings under a skipped folder are dropped.
- 2026-11-06 (owner, "turn on NVD (no API key) and gracefully fail (no UI impact) if we reach the cap"; this closes the NVD choice of the severity gap): NVD is on without an API key, 200 lookups per run (`nvd.enabled` is true by default; a key in `FLARE_NVD_API_KEY` still works). 39,865 of the 85,956 CVEs in the feed (46%) had no severity. The gap fills in 8 to 9 days of hourly runs, and NVD uses about 20 minutes of each run. A rate limit answer (HTTP 403 or 429; builder ruling R230 adds 503) stops the NVD lookups for the rest of the run without an error: the run logs one warning, the source does not fail and the exit code does not change. The CVEs that were not looked up are tried first on the next run.
- 2026-11-07 (owner; this ends "for now everything is local" in the architecture line above): the feed is decoupled from the Mac that runs the pipeline. It is hosted on Cloudflare R2 behind its CDN, so any number of apps can read it at low cost. The feed stays as static signed files (manifest and shards); there is no RSS for the data, and an Atom changelog is added next to it for people and tools. The `signals` shard is split into `kev`, `epss` and `severity`, so an app can check each one separately. The pipeline uploads with its own Go code through the S3 API of R2; Wrangler is used only for the one-time setup (bucket, domain, token). The engine downloads only the shards it needs, also from the public CDN: the owner accepts that the CDN logs show which shards an IP address downloads, because Flare has no accounts, so the shard list is not tied to a person. The design is in `docs/superpowers/specs/2026-11-07-feed-hosting-design.md`.
- 2026-11-07 (owner, "add moved_to to the design, skip all CF setup for now and let's just focus on decoupling the app from the pipeline first"): the feed hosting design has three phases, and phase 1 comes first: the engine takes its trusted key and its feed URL from its build, not from the pipeline's folder, and a signed `moved_to` in the manifest can move the feed to a new address (plan `docs/superpowers/plans/2026-11-07-feed-decoupling.md`). The build trusts only the public key of the Mac that runs the pipeline now; the key that the other Mac made on 2026-11-04 is not trusted. The owner approved the new engine sentence of the convention `inventory-stays-on-the-mac` (spec section 5.15): the engine may also send requests to the address that a manifest signed by a trusted key moves the feed to.
- 2026-11-07 (owner, "Go with the warning, but use outdated instead of expired"; this closes the choice of R358): the popover footer keeps the warning for a feed past its signed `expires`, as the Health tab does. The words say "outdated", not "expired": "The vulnerability data is outdated" in both places, and "This data became outdated on <date>" in the Health tab.
- 2026-11-07 (owner, answers to the open questions 4 and 5 of the feed hosting design, section 10): (a) "Accept the change": from phase 3, a manifest of the same feed with a lower seq is "not newer". The engine applies nothing, keeps its stored data, and the scan goes on with one error line, because a CDN cache can serve the manifest before the last one. This changes the approved rule "Refuse a feed whose seq goes backward. Reset the local state when that occurs." (section 5 and the engine design, section 8, rule 7). (b) "Approve the text": the pipeline sentence of the convention `inventory-stays-on-the-mac` becomes "The pipeline sends requests only to the source URLs and the upload endpoint in its configuration, with nothing about the Mac; it uploads only the feed files." It is written in the phase 3 task of the upload. The owner's feed runs in the Docker feed service (2026-11-07), so the upload works from Docker too.

The full design, with the calls the author made, is in the spec. Each item there has a mark: (owner), (my call) or (builder).

## 4. Decisions that wait for the owner

1. **Weekly full sync.** Recommendation: run `run --full` one time each week, so that records that the incremental runs miss are corrected. The pipeline has no schedule for this yet.
2. **Size target for Debian and Alpine.** The spec target is 5 to 10 times smaller than the OSV zip. Per downloaded shard the target is met (15 and 11 times). When all release shards are added, it is missed (4.7 and 1.1 times), because one OSV record covers many releases and each release shard has its own copy. Recommendation: measure the target per downloaded shard.
3. **Percentile at 2 decimals.** I rounded the EPSS percentile to 2 decimals, because at 3 decimals one EPSS day changed 40% of the signals file. Simulated churn at 2 decimals: 4.4%. Measure it again after a real EPSS day. Accept or reject.
4. **Firefox and Chrome channels.** The mapping still marks Firefox not exact. The engine now reads the update channel. A Firefox on the release or ESR channel loses the "not exact" doubt, so it can match as certain; a beta, nightly or unknown channel stays "not sure". A Chrome on a channel other than stable is "not sure". The owner checks real Chrome channel values (`docs/QA.md`, section 4, item 4).
5. **UI design talk.** It started on 2026-11-05 (section 3). The details are in `docs/design/ui/README.md`. Both of its engine parts are decided and built:
   - The engine changes that option D needs. Decided by the owner on 2026-11-05 (spec `docs/superpowers/specs/2026-11-05-things-design.md`, section 3). The engine work is built (plan `docs/superpowers/plans/2026-11-05-things.md`); the owner checks it in the live QA of the app.
   - The daily summary. Decided by the owner on 2026-11-05 (ruling R69, section 3). The engine work is built (plan `docs/superpowers/plans/2026-11-05-alert-rules.md`). The app work is built too (stage 3, plan `docs/superpowers/plans/2026-11-06-app-stages-3-4.md`): the app shows the banner of each scan that recorded, runs the summary once a day, and alerts when scans fail as a whole for 3 days, which the engine cannot see (R186). The summary runs at 9:00 by default; the person chooses the time in the General tab of the Settings window (stage 4, R194).
6. **Engine QA (2026-11-04).** Decided by the owner on 2026-11-05; see section 3. The work is done (plan `docs/superpowers/plans/2026-11-05-qa-decisions-and-storage-bounds.md`).
7. **Check rulings R56 to R68, R70 to R103, R174 to R179, R230, R254, R290 to R297, R298 to R308, R309, R180 to R267 (without R230 and R254), R310 to R360 (without R326 to R329 and R335 to R337, which are unused), R361 to R380, R381 to R386 and R398 to R406, and R387 to R397 and R407 to R418** in `docs/superpowers/rulings.md`. R180 to R267 (without R230, which is the NVD rate limit ruling, and R254) are the rulings of app stages 3 and 4 (plan `docs/superpowers/plans/2026-11-06-app-stages-3-4.md`). R254 and R290 are engine rulings of the code folders: R254 keeps a stored folder that is gone, so the app can still change the list, and R290 makes a scan read the chosen folders that it can and list a gone or unreadable one as not checked. R292 does the same for a folder inside a chosen folder that the walk cannot list. R294 lets the shard prune run while a code folder is not read (the stored inputs keep their shards), and the cleanup while only a folder inside a chosen folder is not read; a chosen folder that is gone or unreadable still stops the cleanup. The cleanup also deletes the stored lock file and Dockerfile inputs outside the code folders. R294 changes builder rulings R62 (3), R63 (3), R290 and R292, and no rule that the owner approved. R293 makes the walk skip `<home>/Library` and `<home>/.Trash` when it comes to them from a chosen folder above them, such as the home folder. R293 changes a rule that the owner approved (doubt-means-not-sure: an input is never skipped without a word) for these two folders. The cloud folders in Library (iCloud Drive and each folder of `~/Library/CloudStorage`) are not walked either, but each one is not checked with the reason `cloud_folder_not_walked`, its stored findings stay, and it is read when the person chooses it. R291 (app) copies no path that holds a control character; it changes a rule that the owner approved (repo fix plan design, section 4.0: "Copy" copies a full cd line, and one "Copy prompt" works for every agent). R297 (app, builder) makes the Health tab say why old data is old: the feed's publisher has not published, a scan has not finished, or some shards were not updated; it changes no rule that the owner approved. R309 (app, builder) adds the light before "Last scan" in the Health tab, which the owner asked for; it changes no rule that the owner approved. R59 refines R28 (one notification per app update), R58 and R65 refine R50 and the version compare, R62 and R63 delete stored data by rule, R66 lets the engine group of a host browser notify although its findings are `not_sure`, R67 reminds when that engine looks stuck (R66 and R67 are owner decisions of 2026-11-05), and R68 refuses a publish when a shard loses many records. R69 (the alert rules) is an owner decision of 2026-11-05 and needs no check. R70 to R75 are rulings of the alert rules plan (the first-scan marker, the members of an alerting group, the agent refusal for Apple and Google notes, the finished scan of the blind alert, the upgrade that needs a notified row, and the summary that leaves a finding that alerts to its alert) and need a check. R73 changes the "complete scan" rule of the blind alert in R69, and R74 changes the upgrade rule of R70. R76 to R103 are rulings of the things plan (the thing rules, the checked test, the "Tomorrow" mark, the agent tool and the final review) and need a check. R100 changes the cleanup rule of R99. None of them changes a rule that the owner approved; the "Tomorrow" alert that goes past notify-once is an owner decision (spec section 5). R174 to R179 are the plan fixes of 2026-11-06 (the Go v0 line, the go get form, the pip pin step, the install check of a malicious npm package, the indirect package with no fix, and the npm package that its parent holds); R174 changes the meaning of "major" in the owner's rule "Choose a fixed version in the installed major version" (section 5) for Go modules, so it changes a rule that the owner approved. R186 changes a rule that the owner approved: R69 and the app stages spec (stage 3) say that the app alerts when no scan ran for 3 days. The app alerts only when scans fail or meet the lock, from 12 hours after the first such scan that finds the last output 3 days old, and never while Flare does not run. R180 adds a condition to the spec line "The scans now pass `--notify`": only when macOS allows Flare's notifications with a style other than None. The spec's anti-goal (the app never records a notification that the person did not see) asks for this, so R180 does not change a rule that the owner approved. R189 is the owner's code signature decision of 2026-11-06 (section 3). R236 makes the owner's code signature rule of R189 exact, and it names two ways around it that stay open: a process that starts the engine and then replaces itself with the real Flare, and a program that signs itself with the owner's identity when the keychain does not ask (`docs/QA.md`, section 4b step 1, has the keychain check). R237 changes a rule that the owner approved: after the day's summary, a new summary time that the person sets in the Settings window waits for tomorrow, also when it comes later that day. This keeps one summary a day (R69). On the day of the first launch, a change of the time can skip that day's summary. R238 changes a rule that the owner approved, for larger text only: the header of the popover says "Checked 3 hours ago" (stage 1 polish), and with a font or text size wider than the system font, the words drop "Checked" when they do not fit next to "Scan now", the gear and the power button. With the system font, all the words fit. R239 (builder): the General tab of the Settings window says "Notifications are on." when Flare may show its notifications. R245 changes plan ruling R197 (start at login), a builder ruling, not a rule that the owner approved. None of the other stage 3 and 4 rulings changes a rule that the owner approved. R230 (builder) stops the NVD lookups of a run at a 503 answer too, next to the 403 and 429 of the owner's NVD decision of 2026-11-06. R310 to R360 are the rulings of the feed decoupling (plan `docs/superpowers/plans/2026-11-07-feed-decoupling.md`): plan rulings R310 to R318 and builder rulings R319 to R325, R330 to R334 and R338 to R360. R313 changes a rule that the owner approved: the key check of the engine design (section 8, rule 7) refuses a feed signed by another key; now a feed signed by another key that the build trusts, or that a key of the build announced with `next_key`, is the same feed. R358 makes an expired feed also show the old-data warning in the popover footer before the data is 3 days old; the owner kept it on 2026-11-07, with the word "outdated" (section 3). R358 changes builder ruling R297 ("The popover footer stays as it is") and the spec's line "No change: ... the popover" (section 5.5), to keep builder ruling R263 ("the two places must agree"). None of the other rulings of the feed decoupling changes a rule that the owner approved.
   R361 to R379 are the builder rulings of the Docker feed service, and R380 is a builder ruling of the Health tab. None of them changes a rule that the owner approved:
   - R361: the image builds with `golang:1.26-alpine` and runs on `alpine:3.23` with `git`, `ca-certificates` and `tzdata`; it holds only `flare-pipeline`.
   - R362: the container runs as the user `flare` (uid 10001), which owns `/data`.
   - R363: only the `pipeline` service gets the signing key, as a `file:` secret; on Linux the key file must be readable by uid 10001.
   - R364: the working folder is `/etc/flare-pipeline`, so `--config` can be left out.
   - R365: the hourly loop counts from start to start; a bad `FLARE_RUN_INTERVAL` falls back to 3600 seconds.
   - R366: the loop logs each exit code with its meaning and goes on.
   - R367: a stop signal reaches the run, which stops without a publish; the loop exits 0.
   - R368: the container config is in the image and bind-mounted; `FLARE_PIPELINE_CONFIG` names a copy of `deploy/docker/pipeline.yaml`.
   - R369: the compose project is `flare` and the volume `flare_feed-data`, with no fixed volume name.
   - R370: both services build from `.`, so a build makes two tags with the same layers.
   - R371: `flare-import` copies `pipeline.db` and `feed/` into an empty volume once; after the Docker feed works, the owner renames the Mac's `pipeline.db`, so a second writer stops at once.
   - R372: the `Dockerfile` has no `VOLUME` line.
   - R373: `.env` is git-ignored and stays out of the build context.
   - R374: `make docker-start` and `make docker-rebuild` run `scripts/docker-guard.sh` first, which refuses on every unclear answer.
   - R375: `LAUNCHD_JOB` is a checked make variable; `LAUNCHD_DOMAIN` exists only for a test.
   - R376: the guard never creates a volume; it builds the image only when the image is missing and the guard must look into a volume.
   - R377: only `NEW_FEED=1` skips the volume check; the Docker and launchd checks always run.
   - R378: `docker-start` runs `up -d`, `docker-rebuild` runs `build --pull` and `up -d --force-recreate`, and no target removes the volume.
   - R379: the compose project is the checked make variable `FLARE_PROJECT` (default `flare`).
   - R380: the whole Health tab scrolls as one, so that a new line is never cut; the owner checks its first size (`docs/QA.md`, section 4c, step 27).
   R381 to R386 are the plan rulings of phase 2 of the feed hosting, and R398 to R406 are its builder rulings (plan `docs/superpowers/plans/2026-11-07-feed-hosting-phases-2-3.md`, Tasks 1 to 7). They implement the owner's decision of 2026-11-07 to split `signals` (section 3), and none of them changes a rule that the owner approved:
   - R381: `kev` holds the KEV, Apple and Google notes, `epss` the EPSS score and percentile, `severity` the level; a CVE is in a shard only when it has data for it; `feed.SignalPart` is the one rule.
   - R382: the engine stores each part with only its fields and joins the parts of a CVE into one signal, with `unknown` when no `severity` part is there.
   - R383: `legacy_signals` is true by default and keeps the old `signals` shard for older apps; false retires it with no drop refusal and no change log.
   - R384: a new KEV entry of the changelog is a CVE that got a row in `kev` since the last publish of `kev`; at most 50 IDs are listed.
   - R385: `changes.atom` holds the newest 100 changed seqs, has ids with no host, and a failure to write it, or to store the new KEV IDs, is only a warning.
   - R386: engine schema 6 drops the old `signals` table and keeps the marks and every other table; no `sync --reset` is needed.
   - R398: the golden file of the signal parts puts the shard name before each line.
   - R399: an empty severity level is no data, like `unknown`.
   - R400: `DropShard` returns at once when the shard has no rows, so a retired shard costs nothing each hour.
   - R401: `ResetFeed` clears the signal parts.
   - R402: a put of a part with no data deletes the old part of that shard.
   - R403: a CVE with no data for any of the three shards is in none of them; a missing signal reads like a zero signal.
   - R404: the pipeline test world serves one more EPSS row, so its feed has an `epss` shard.
   - R405: an empty first snapshot is no change, a seq with no change gets no changelog row, and `changes.atom` is written again on each publish.
   - R406: the changelog titles use the singular for one.
   R387 to R397 are the plan rulings of phase 3 of the feed hosting, and R407 to R417 are its builder rulings (R418 is a later builder ruling on the tests) (same plan, Tasks 9 to 19). They implement the owner's decision of 2026-11-07 to host the feed on Cloudflare R2 (section 3). R394 changes a rule that the owner approved, by the owner's answer of 2026-11-07 to question 4 of the feed hosting design: the engine design (section 8, rule 7) and section 5 of this file said "Refuse a feed whose seq goes backward. Reset the local state when that occurs." None of the other phase 3 rulings changes a rule that the owner approved:
   - R387: `fetch.Send` sends any method with a body, retries a 429 or a 5xx with the same body, and never follows a redirect.
   - R388: an own SigV4 signer, with no new module, checked against three vectors of the AWS test suite, copied from botocore.
   - R389: the `upload` block is off by default and checked only when on; the credentials file must have no group or other bit, and no value of it reaches a log or an error.
   - R390: `uploaded_files` and `upload_state` track the bucket; shard files first, then the manifest, then `changes.atom`; a HEAD before each new file; other bytes at a path stop the upload; a file leaves the bucket 48 hours after the manifest stops naming it.
   - R391: the upload reads the bucket's manifest first and refuses a bucket that is ahead (`ErrBucketAhead`) or a shard that lost many records (exit 4).
   - R392: the run is sources, publish, upload, compaction; a failed upload is `not_uploaded` and exit 5; a new store starts after the bucket's seq, and stops (exit 1) when it cannot read the bucket; a stop during the upload is exit 1 (changed after review).
   - R393: `flare-pipeline upload` uploads with no run; `--check` checks the bucket and prints the `curl` lines for `public_url`, which the pipeline never requests.
   - R394: an older seq of the same feed is "not newer": the engine keeps its data, the scan shows one line, and coverage stays as after a 304 (changed after review). This changes a rule that the owner approved, by the owner's answer of 2026-11-07.
   - R395: the rule change is new words in section 5 and a dated note in the engine design.
   - R396: the Docker upload uses the override file `docker-compose.upload.yml`; `docker-compose.yml` gets no secret.
   - R397: `scripts/build-app.sh` also reads `feed_url` of `trust.json`, after `FLARE_FEED_URL` and `feed-url.local`.
   - R407: `StartAfter` refuses a store that has used a seq.
   - R408: `fetch.Response` has the headers of the answer, for HEAD.
   - R409: a request is signed once and sent with the same headers on each retry; `Put` refuses a wrong body hash.
   - R410: every file to send is checked on disk before the first PUT, and a path must stay inside the feed folder.
   - R411: when the bucket holds the same manifest, only the files without a row get a HEAD, and the upload time stays.
   - R412: a failed upload of `changes.atom` alone is a warning, as a failed `changes.atom` write is (R385).
   - R413: a refused upload runs the compaction, then exits 4; the upload has its own HTTP client.
   - R414: an upload error in the run is exit 5; for the errors that a new run does not fix, the command prints a hint.
   - R415: the upload fields print bytes in the human unit.
   - R416: `ErrSeqBackward` now means "another key"; a move target with a lower seq is `ErrMoveTargetOlder`.
   - R417: to turn the Docker upload off, set `enabled: false` and rebuild first; on Linux the credentials file must be owned by uid 10001.
   - R418: tests never read the `feed_url` of the committed `trust.json`; each test binary that runs the engine calls `feedtrust.SetURLForTests("")` in `TestMain`.
8. **Two defaults of app stages 3 and 4.** (a) After the upgrade to stage 3, the first daily summary waits for the next summary time; it does not come at the first launch (R184). (b) The Health page is a tab of the Settings window, opened from the gear and from "Details" in the popover footer, not a page inside the popover (R193). Both are builder choices; say if either should change.
9. **Source licenses** (feed hosting design, question 3). Who checks the license of each source before the feed is public? The bucket has no access check: from the first upload (QA 4f part B, step 9), anyone who finds `feed.<your domain>` can download the feed. Decide before part B, step 4 (the custom domain), or accept that the feed is open to anyone from step 9. A build that other people use must not carry the feed URL before the check is done. The code does not need the answer.
10. **Feed host** (feed hosting design, question 6). Which domain and host name? It is config (`public_url`, then `trust.json`); the code does not need it. `docs/QA.md` section 4f, part B, step 1.
11. **End of the `signals` overlap.** Recommendation: set `legacy_signals: false` in your configs after part A of `docs/QA.md` section 4f passes on every Mac that runs Flare, and before the feed is public (a build that other people use carries the feed URL), so a public feed never carries the old shard. A later change then makes false the default and deletes the legacy path of the signals source.

## 5. Decisions for the engine plan

These come from the pipeline build. The engine plan must include them. They are also in the engine design, section 8:

- Severity order: take the severity from the `severity` shard first (the `signals` shard before phase 2 of the feed hosting), then from the record.
- Treat `kind: malicious` as critical (OSV gives no severity for malware), with the `remove_package` action (spec 7.4).
- Choose a fixed version in the installed major version. If that major has no fix, say "upgrade to a supported major". Never suggest a lower major.
- Support the confidence hints `partial_version_range`, `no_version_range`, `mapping_not_exact` and the Homebrew hints. A hint makes the match `not_sure`.
- Show a "not checked" list of apps that the mapping does not know. No findings does not mean safe.
- Find the update channel of Firefox (Firefox or ESR) and Chrome (Stable or Extended Stable).
- Refuse a feed signed by a key that the feed does not accept (`ErrSeqBackward`); reset to read it. A lower seq of the same feed is not newer: keep the stored data and say so in the scan (owner, 2026-11-07, feed hosting design 5.11). The pipeline side still refuses a seq that is not after the feed (`ErrSeqBehindFeed`).
- Set a memory limit on the zstd decoder.
- Check every file against the signed manifest (Ed25519 keys embedded in the build, `internal/feedtrust`; `--pubkey` replaces them with one key file).

## 6. Known gaps (parked)

- `cmd/flare-harness` has no `--pubkey` flag, so harness layers 2 and 3 run only on the Mac with the owner's signing key.
- The Mac word check in the CVE List filter can miss "osx" or "darwin" wording.
- An NVD lookup that fails later can overwrite a stored good NVD severity with "unknown".
- An NVD lookup that fails with an error other than 404 is not recorded, so the next run tries it first again. If 200 or more CVEs fail on every run, they take all places. A rate limit answer (403, 429 or 503) also stops the NVD lookups of the run, so one run can leave the rest of its 200 CVEs for later.
- When the clock goes back, publish can see a gap in the snapshot age rule (Task 16, Minor 8).
- App stage 1: after the app stops the engine at its time limit (SIGKILL), the Go call check child can run on until its own scan ends. The child already runs in its own process group (R57), so a kill of the engine does not reach it. A fix makes the app kill that group too, or makes the child stop when the engine is gone.
- App stage 1: the 4 hour scan period moves later by the time of each scan.
- App stage 1: no command line test checks exit 1 for a newer engine database for `scan` and `sync` (`last` and `settings` have one).
- App stage 1: the runner tests for a hung engine and a cancel wait on the real clock (bounded, about 1 second).
- App stage 1: the list render test waits a fixed 20 turns for the list to measure itself. If its height check ever fails at random, wait until the size stops changing.
- App stage 1: most exported Swift fields have no doc comment.
- App stage 1 polish: the notification titles and the reminder still use the mapping ID (for example `arc`). `groupName` is part of `NotifyID`, so only the words may change. Stage 3 did not change them, because they live in `internal/finding`, which another stream changed at that time. Casks keep the mapping ID in titles.
- App stage 1 polish: merged proof links are text sorted, so in rare cases the link is not the best one (R139).
- App stage 1 polish: the high severity square reads grey-brown next to medium.
- App stage 1 polish: a failed app open shows no message.
- App stage 1 polish: a thing stored before this change shows no flaw list and no browser name until a scan checks it again.

- Repo fix plan: the override of a major step with indirect packages has no snippet; its note says to use overrides, and its only command (`npm update`) cannot cross a major (R148).
- Repo fix plan (R177): a malicious npm package that is not installed keeps its tier and its alert; only its steps change. The owner may want a lower urgency for a lock file entry that nothing installed.
- Repo fix plan (R177): pnpm and Yarn packages keep "Rotate the secrets" whatever is installed, because one folder cannot show their install state (the pnpm store, Yarn Plug'n'Play).
- Repo fix plan (R179): only npm lock files give requirers. A pnpm or Yarn package that its parent holds still gets the refresh command, which cannot reach the fix.
- Repo fix plan (R179): the notes of several packages that one parent holds do not join, because each names its own range. A parent that holds many packages gives many notes.
- Repo fix plan (R179): the requirers are also in the finding JSON (a few KB per npm finding at most). If the output grows too big, leave them out of the finding output and keep them in the scan cache.
- Repo fix plan (R176): a PyPI package with no lock file still gets `pip install 'x>=v'`; a real scan never gives one.
- Repo fix plan: the "stays old" sentence of the plan is a copy of the one in `internal/finding/actions.go`, so the two can drift apart.
- Repo fix plan: a note that joins several packages shows `<name>` and `<version>`; each package row shows its own version (R157).
- Repo fix plan: notes join only when they differ by the package name alone; a name that is also a word of the note keeps its note apart.
- Repo fix plan: a repo detail shows no editor button for its first frame, until the editor list is made (QA 4b step 24).
- Repo fix plan: the copied lines (2 and 4 seconds) and the menu clicks have no test; the owner checks them (QA 4b).

- App stage 3: the order of the summary banner (`internal/engine/summary.go`) mirrors `alertRank` in `internal/finding/banner.go`. The two can drift until one moves into the other (R185).
- App stage 3: when the post of a recorded banner or summary fails, the engine's record stays. The person learns about that alert only from the footer line and the popover (R187).
- App stage 3: only the types guard that the banner of `flare-engine last` is never posted. No runtime test covers that wiring in `app/Sources/Flare/FlareApp.swift` (R188).
- App stage 3: the footer line "Flare may have missed a notification." also shows when the engine certainly recorded nothing, and a failure that continues shows it all day (R209, R213).
- App stage 3: the app blind alert (ID `blind`, thread `health`) and the engine blind alert (ID `alert.flare:blind`, thread `alerts`) can both show, one after the other, in one long problem. They have the same title and other day counts (R220).
- App stage 3: a notification click opens the popover through the status item button of `MenuBarExtra`, so it depends on the window tree of `MenuBarExtra` (R183). The app knows that the popover is open from the class and level of the menu bar panel (a visible `NSPanel` at the `.popUpMenu` level). A macOS update can change either; then a click can close the popover that the person reads, or open nothing (R222).
- App stage 3: "Turn on" opens a System Settings URL that Apple does not document. A click that opens nothing in System Settings shows nothing in Flare (R227).

## 7. Main pipeline facts

- Module `github.com/deiu/flare`, Go 1.26.3. SQLite (modernc, WAL) with a writer and a read-only reader.
- Feed: zstd JSON lines, one snapshot and a chain of deltas per shard, an Ed25519-signed manifest, and next to it `changes.atom`, an unsigned Atom changelog of the last 100 publishes that changed a record, for people (Flare apps do not read it).
- Shards: `npm`, `pypi`, `go`, `debian-N`, `alpine-vX`, `homebrew`, `flare-macapp`, `flare-apple-os`, `flare-runtime`, `kev`, `epss`, `severity`, `eol`, `mapping`, and the legacy `signals` while `legacy_signals` is true (the default), for apps of an older build. The engine reads `kev`, `epss` and `severity`, never `signals`. The CVE List source also writes to `flare-browser-extension`, which has no records yet, so the feed has no such shard.
- Source order: mapping, cvelist, osv per ecosystem, homebrew, nodejs, sofa, kev, epss, nvd, eol, chromerel, signals.
- Run order: sources, publish, upload to the R2 bucket (only with `upload.enabled`, off by default), compaction.
- Exit codes: 0 done, 1 fatal (also a stop signal and `--timeout`), 2 one or more sources failed (the feed is still published), 3 another run has the lock, 4 the publish was refused because shards lost many records (R68; `run --accept-drops` publishes it), or the upload was refused by the same check against the bucket (`upload --accept-drops`), 5 the feed was published in the local folder but the upload failed (wins over 2, R392), 64 usage error.
- Defaults: `--nice 10`, `--timeout 3h`, delta retention 168 h, workers `max(1, min(4, NumCPU/2))`.
- Product mapping: `mapping/products.yaml`, built into the binary. An app that is not in the mapping gets no check.
