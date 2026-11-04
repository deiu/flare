# Flare: decisions and status

Last update: 2026-11-04 (engine QA). Use this file to continue the work on a different computer.

## 1. Where the work is

| Step (spec section 12) | State |
|---|---|
| 1. Pipeline (Go) | Done. On `main`, all tests pass (also with `-race`). Two full live runs and one incremental live run passed. |
| 2. Engine (Go): sync, scan, match | Tasks 1 to 22 done, reviewed and on `main`. Task 23, the live QA, is in progress (2026-11-04): steps 1 to 5 are done, layer 2 passes, every layer 3 difference that is not "Flare only, certain" has a builder review, and the fixes are rulings R50 to R55. Left for the owner: step 6 (959 "Flare only, certain" differences of layer 3), step 8 (agent check), the container part of step 7, and the decisions in the report. The numbers are in `docs/superpowers/reports/2026-11-engine-first-run.md`. The QA plan is `docs/QA.md`. |
| 3. UI design talk with the owner | Not started. The spec says it starts with the pipeline work and must end before step 4. |
| 4. App (Swift, SwiftUI) | Not started. |

Documents:

- Agent guide (read it first in a new session, any harness, then this file): `AGENTS.md`, with the code conventions in `docs/conventions/`
- Design (approved by the owner): `docs/superpowers/specs/2026-11-03-flare-design.md`
- Engine and test harness design (approved by the owner on 2026-11-04): `docs/superpowers/specs/2026-11-04-flare-engine-design.md`
- Pipeline plan (all 18 tasks done): `docs/superpowers/plans/2026-11-03-flare-pipeline.md`
- Engine plan (23 tasks; 1 to 22 done, Task 23 is the QA): `docs/superpowers/plans/2026-11-04-flare-engine.md`
- Engine QA plan (how to run and judge the live check, and what waits for the owner): `docs/QA.md`
- Live run report with all numbers: `docs/superpowers/reports/2026-11-pipeline-first-run.md`
- Engine live QA report: `docs/superpowers/reports/2026-11-engine-first-run.md`
- Every ruling made during the build: `docs/superpowers/rulings.md`
- How to run the pipeline with launchd: `deploy/README.md`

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

6. Signing key. Choose one:
   - Keep the same feed: copy `feed.key` and `feed.key.pub` from `~/Library/Application Support/flare-pipeline/` on the old Mac through a safe channel. Never put the key in Git.
   - Start a new feed: `bin/flare-pipeline keygen --config pipeline.local.yaml`. This is correct now, because no engine uses the feed yet.
   On 2026-11-04 the second Mac chose a new feed with its own key. Never copy `pipeline.db` or the feed folder between Macs.
7. First run: `bin/flare-pipeline run --config pipeline.local.yaml --full`. It takes about 3 to 4 minutes, uses about 336 MB of memory and writes about 40 MB.

The store (`pipeline.db`), the feed and the cache are local data. They are not in Git. A new computer makes them again with the first full run. Do not copy a `pipeline.db` without its feed folder (see "this run would be seq N" in `deploy/README.md`).

Do not start the launchd job as part of the work. The owner installs and starts it (steps in `deploy/README.md`).

## 3. Owner decisions

From the design talk:

- Product: a native macOS app for developers that tells them which known vulnerabilities affect their Mac and their code, and what to do.
- Users: developers on macOS.
- Three scans in the first version: tools on the Mac, lock-file dependencies in codebases, and Docker (Docker Desktop, Dockerfiles, local images).
- Success test: correct findings on the owner's Mac and repos, with no false positives.
- Notification rule: "Notify for KEV or critical exposed tools; skip low severity."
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

From the engine design talk (2026-11-04, details in the engine design):

- The worst error is a false alarm that makes someone act now with no real threat.
- A vulnerable package that the code does not call, or a test-only tool, is a real finding with a lower urgency. It is not a false positive.
- Each finding shows its blast radius. The user can mark a finding as irrelevant, with a reason.
- All three scans in the first version of the engine.
- The engine command line is for the test harness only. The UI comes soon after.
- Golden set in three layers. Layer 3 (the owner's Mac and repos, personal and work) stays on each Mac, with no sync.
- The builder reviews each harness difference. The owner checks only "Flare only, certain" differences.
- Packages in Docker images notify only for KEV, a certain malicious package, or a critical CVE in a running container with a published port.
- The user's local agent can read the findings and notifications and help act on them (engine design section 12). The findings may then go to the agent's model provider: an accepted exception to "the inventory stays on the Mac", after a warning.

The full design, with the calls the author made, is in the spec. Each item there has a mark: (owner), (my call) or (builder).

## 4. Decisions that wait for the owner

1. **NVD lookups (severity gap).** 39,865 of the 85,956 CVEs in the feed (46%) have no severity, because they have no CNA score and no CISA ADP score. Almost all are from before 2024. Unknown severity gives no notification (spec 7.1, except KEV), so a real problem can be hidden. Choices:
   - On without an API key: `nvd.enabled: true`, 200 lookups per run. The gap fills in 8 to 9 days of hourly runs. NVD uses about 20 minutes of each run.
   - On with a free NVD API key in `FLARE_NVD_API_KEY` and `max_lookups_per_run: 2000`. The gap fills in about 20 runs.
   - Keep it off.
2. **Weekly full sync.** Recommendation: run `run --full` one time each week, so that records that the incremental runs miss are corrected. The pipeline has no schedule for this yet.
3. **Size target for Debian and Alpine.** The spec target is 5 to 10 times smaller than the OSV zip. Per downloaded shard the target is met (15 and 11 times). When all release shards are added, it is missed (4.7 and 1.1 times), because one OSV record covers many releases and each release shard has its own copy. Recommendation: measure the target per downloaded shard.
4. **Percentile at 2 decimals.** I rounded the EPSS percentile to 2 decimals, because at 3 decimals one EPSS day changed 40% of the signals file. Simulated churn at 2 decimals: 4.4%. Measure it again after a real EPSS day. Accept or reject.
5. **Firefox and Chrome channels.** Firefox is now marked not exact, so Firefox findings show as "not sure" until the engine reads the update channel (Firefox or Firefox ESR, Chrome or Chrome Extended Stable).
6. **UI design talk.** Choose when to start it. It must end before the app work.
7. **Engine QA (2026-11-04).** The details are in `docs/superpowers/reports/2026-11-engine-first-run.md`, section "Decisions for the owner":
   - The memory of the Go call child: 724 MB against the target of 300 MB. A hard limit loses call data; a higher target for the child keeps it.
   - The data folder: distro shards stay after their image is gone (496 MB with one Debian image, limit 500 MB).
   - Notification groups: one notification per vulnerability gave 61 notifications for one app update. A group per app update, like the macOS group (R31), would give one.
   - The cost of R50: high stdlib findings of a go.mod go to `top` as "not sure", and medium ones are hidden.
   - A Chromium browser that is not in the mapping ships its Chromium version in its framework, so it can be mapped to the Chrome records as "not sure".
   - Homebrew coverage: `brew vulns` found 23 issues that the Homebrew advisory repository does not have.
   - bun.lock support, with the private registry rule (R43) for that format.
   - The Go call check takes the first `go` on PATH, not the newest Go found.
   - The rulings R50 to R55 change or refine approved rules (`docs/QA.md` section 5).

## 5. Decisions for the engine plan

These come from the pipeline build. The engine plan must include them. They are also in the engine design, section 8:

- Severity order: take the severity from `signals` first, then from the record.
- Treat `kind: malicious` as critical (OSV gives no severity for malware), with the `remove_package` action (spec 7.4).
- Choose a fixed version in the installed major version. If that major has no fix, say "upgrade to a supported major". Never suggest a lower major.
- Support the confidence hints `partial_version_range`, `no_version_range`, `mapping_not_exact` and the Homebrew hints. A hint makes the match `not_sure`.
- Show a "not checked" list of apps that the mapping does not know. No findings does not mean safe.
- Find the update channel of Firefox (Firefox or ESR) and Chrome (Stable or Extended Stable).
- Refuse a feed whose seq goes backward (`ErrSeqBehindFeed` on the pipeline side). Reset the local state when that occurs.
- Set a memory limit on the zstd decoder.
- Check every file against the signed manifest (Ed25519 key in `feed.key.pub`).

## 6. Known gaps (parked)

- The Mac word check in the CVE List filter can miss "osx" or "darwin" wording.
- An NVD lookup that fails later can overwrite a stored good NVD severity with "unknown".
- An NVD lookup that fails with an error other than 404 is not recorded, so the next run tries it first again. If 200 or more CVEs fail on every run, they take all places.
- When the clock goes back, publish can see a gap in the snapshot age rule (Task 16, Minor 8).

## 7. Main pipeline facts

- Module `github.com/deiu/flare`, Go 1.25. SQLite (modernc, WAL) with a writer and a read-only reader.
- Feed: zstd JSON lines, one snapshot and a chain of deltas per shard, an Ed25519-signed manifest.
- Shards: `npm`, `pypi`, `go`, `debian-N`, `alpine-vX`, `homebrew`, `flare-macapp`, `flare-apple-os`, `flare-runtime`, `signals`, `eol`, `mapping`.
- Source order: mapping, cvelist, osv per ecosystem, homebrew, nodejs, sofa, kev, epss, nvd, eol, signals.
- Exit codes: 0 done, 1 fatal (also a stop signal and `--timeout`), 2 one or more sources failed (the feed is still published), 3 another run has the lock, 64 usage error.
- Defaults: `--nice 10`, `--timeout 3h`, delta retention 168 h, workers `max(1, min(4, NumCPU/2))`.
- Product mapping: `mapping/products.yaml`, built into the binary. An app that is not in the mapping gets no check.
