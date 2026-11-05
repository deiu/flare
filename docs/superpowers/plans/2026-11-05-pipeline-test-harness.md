# Pipeline Test Harness Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the four test gaps that the owner approved on 2026-11-05: a golden set for the pipeline's record conversion, a check that stops a publish when a shard loses many records, one test from the pipeline through the feed into the engine, and a CI job on GitHub.

**Architecture:** The golden set is a folder of real upstream records with the feed records they must give, read by one test per converter. The drop check compares the record count of each shard with the count in the previous manifest, which gets a new `records` field, and refuses the publish before any file is written. The round trip reuses the fake upstream of `internal/pipeline` tests, publishes a real signed feed and runs `engine.Run` on it twice (snapshot, then delta). CI runs vet, the race tests and the docs gate on every push to `main`.

**Tech Stack:** Go 1.26.3, the standard `testing` package, GitHub Actions, Node for the docs gate.

**Spec:** `docs/superpowers/specs/2026-11-03-flare-design.md` (sections 6.1, 9 and 11.2) and `docs/superpowers/specs/2026-11-04-flare-engine-design.md` (section 4). Owner decision 2026-11-05 in chat: "All" for the four gaps listed in the goal.

## Global Constraints

- Read `AGENTS.md` (landmines, verification, working agreements) and the conventions it lists before writing code, tests or docs.
- Never run a real `flare-pipeline run` or `serve`, never start the launchd job, never print or copy `feed.key`, never copy or open `pipeline.db`, the feed folder or the engine database. Reading public upstream records from `~/Library/Caches/flare-pipeline/` is allowed (they are public data).
- No live tests except for a package a task changes, and none of this plan's tasks needs one.
- Commits go straight to `main`, in simple English, with no trailer of any kind (no Co-Authored-By, no Claude-Session, no "Generated with").
- Verification for every task: `go vet ./... && go test -race ./...` and `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
- Each new test is proved once (`docs/conventions/prove-each-new-test.md`). Unit tests never sleep and never call the real clock (`docs/conventions/unit-tests-do-not-sleep.md`).
- A question that this plan does not answer becomes a ruling in `docs/superpowers/rulings.md` (decision; reason; cost if wrong), numbered after the last one (R67 today).

## Review Focus

1. The first publish after this build reads a manifest with no `records` fields: it must publish, never refuse (Task 2 test row).
2. A new shard, or an ecosystem the owner removes from `pipeline.local.yaml`: a new shard must publish; a removed shard with many records is a drop and is refused unless `--accept-drops` (Task 2 test rows; the cost goes into the ruling and `deploy/README.md`).
3. A refused publish must leave the feed folder and the publish state exactly as they were, so the next run (or a run with `--accept-drops`) works (Task 2 test asserts the manifest bytes and the store state).
4. A golden input that the converter refuses (bad JSON) gives an error, never a panic and never an empty record (Task 1 case).
5. CI must never need a secret, the network beyond module downloads, or the owner's data; live tests stay off because `FLARE_LIVE` is unset (Task 4 workflow review).

---

### Task 1: Pipeline golden set for the record conversion

**Files:**
- Create: `testdata/golden/pipeline/osv/<case>/input.json`, `want.json`, `why.txt` (one folder per case)
- Create: `testdata/golden/pipeline/cvelist/<case>/input.json`, `want.json`, `why.txt`
- Create: `internal/osvjson/golden_test.go`
- Create: `internal/source/cvelist/golden_test.go`
- Modify: `AGENTS.md` (the `testdata/golden/` row of the repo map)

**Interfaces:**
- Consumes: `osvjson.Parse(b []byte) (Vuln, error)`, `osvjson.Convert(v Vuln, base string) (map[string]feed.Record, []string)`; `cvelist.Convert(raw []byte, m *mapping.Mapping) (Result, error)` with the embedded mapping (`internal/mapping` load as the cvelist tests already do).
- Produces: nothing other tasks use.

A case folder holds the upstream record copied verbatim (`input.json`), the converter's output as indented JSON (`want.json`), and one sentence in `why.txt`: the shape and the decision the output must show (for example "the 1.1.1zg bound does not make the record not comparable; 3.x ranges stay semver"). For OSV, `want.json` is the map of shard to record plus the warnings; for the CVE List it is the `Result`. Both runners take `-update` (a test flag) that rewrites every `want.json`; without it they compare and print a diff on failure.

Required cases (inputs from `~/Library/Caches/flare-pipeline/cvelist` and `.../osv`; when a record is not in the cache, take it from the upstream repository at a pinned commit and say so in `why.txt`):
- CVE List: CVE-2026-28387 (OpenSSL, `1.1.1zg` bound beside semver ranges); CVE-2024-56732 (harfbuzz, text `>= 8.5.0, <= 10.0.1`); CVE-2026-41431 (Zen, text `< 1.19.9b`); CVE-2024-7971 (Chrome, `lessThan`); one record with `lessThanOrEqual`; one with `defaultStatus: unaffected` and listed affected versions; one for a product that the mapping does not know (no record); one REJECTED record; one mapped product whose text says Windows only (the not-Mac rule); one with text such as `Fixed in OpenSSL 1.1.1j (Affected 1.1.1-1.1.1i)` that stays unparsed; one input that is not valid JSON (the runner expects an error: put `want.json` as `{"error": true}`).
- OSV: one npm SEMVER range; one PyPI record with PEP 440 versions (`rc` or `post`); one Go record with imports and symbols; one Debian record (`Debian:12`); one Alpine record; one withdrawn record; one `MAL-` malicious package; one with `last_affected`; one with affected packages in two ecosystems (two shards). If `internal/source/homebrew` converts its advisories through `osvjson`, add one Homebrew advisory.

- [ ] **Step 1: Copy the inputs and write each `why.txt`.** Write `why.txt` first, from the upstream record and the rulings (R65 for letter bounds and operator text, R61 for mapped formulas, R60 for engines, the OSV ruling lines for distro releases), before you see any output.
- [ ] **Step 2: Write the two runners** `TestOSVConversionMatchesTheGoldenSet` and `TestCVEListConversionMatchesTheGoldenSet`. Each walks its case folders in sorted order, runs one subtest per case, converts `input.json`, marshals the result with `json.MarshalIndent(v, "", "  ")` and compares bytes with `want.json`; `-update` writes instead. A folder with no `want.json` fails ("run with -update and check the output by hand").
- [ ] **Step 3: Run with `-update`, then read every `want.json` against its `why.txt`.** Run: `go test ./internal/osvjson/ ./internal/source/cvelist/ -run Golden -update`. For each case, state in your report whether the output shows the decision in `why.txt`. A case whose output contradicts its `why.txt` is a converter bug: do not fix it in this task (one-change-at-a-time); keep the case, mark the subtest with `t.Skip("known bug: <one line>")`, and list it in the report.
- [ ] **Step 4: Run without `-update`.** Run: `go test ./internal/osvjson/ ./internal/source/cvelist/ -run Golden -v`. Expected: PASS, one subtest per case. Prove the runner once: change one field of one `want.json`, see that subtest fail with a diff, restore.
- [ ] **Step 5: Update the `testdata/golden/` row of `AGENTS.md`** to name `pipeline/` (the conversion golden set and its `-update` flag), and run the docs gate.
- [ ] **Step 6: Commit** (`git add testdata/golden/pipeline internal/osvjson/golden_test.go internal/source/cvelist/golden_test.go AGENTS.md`), message "Add a golden set for the pipeline's record conversion".

### Task 2: Refuse a publish when a shard loses many records

**Files:**
- Modify: `internal/feed/manifest.go` (`ShardInfo`)
- Modify: `internal/store/store.go` (a count per shard)
- Modify: `internal/publish/publish.go` (the check, before any write)
- Modify: `internal/pipeline/pipeline.go` (option, report, summary)
- Modify: `cmd/flare-pipeline/main.go` (flag, exit code)
- Modify: `deploy/README.md`, `docs/superpowers/rulings.md`
- Test: `internal/publish/publish_test.go`, `internal/pipeline/pipeline_test.go`, `cmd/flare-pipeline/main_test.go`

**Interfaces:**
- Produces:
  - `feed.ShardInfo.Records int64` with JSON name `records` (no omitempty; an old manifest reads as 0, which means "unknown").
  - `func (s *Store) ShardCounts() (map[string]int64, error)`: the number of records of each shard now.
  - `publish.Drop struct { Shard string; Was, Now int64 }`, `var ErrShardDrop = errors.New("publish: shards lost many records")`, and `type DropError struct { Drops []Drop }` with `Error()` naming each shard as `<shard> <was> -> <now>` and `Unwrap() error` returning `ErrShardDrop`.
  - `Publish` gets one more parameter at the end: `acceptDrops bool`.
  - `pipeline.Options.AcceptDrops bool`; `pipeline.Report.Drops []publish.Drop`.
  - CLI: `flare-pipeline run --accept-drops`; exit code `exitShardDrop = 4` ("the publish was refused because shards lost many records").

Rule: read the previous manifest in `outDir` without the signature check, the same way `FeedSeq` does. For each shard listed there with `Records > 0`, `now` is its count from `ShardCounts` (0 when the shard is gone). It is a drop when `was - now > 100` and `(was - now) * 10 > was` (more than 100 records and more than 10%). Any drop, and `acceptDrops` false, makes `Publish` return a `*DropError` before it creates a folder or writes a file. A shard with no previous count (a new shard, or a manifest from before this build) is never a drop. Every published shard's `ShardInfo.Records` is its count.

- [ ] **Step 1: Write the failing tests in `internal/publish/publish_test.go`.** `TestPublishRefusesAShardThatLostManyRecords`, table rows (publish once with the first count, then change the store and publish again at the next seq):
  - 1000 then 850 records: refused; `errors.Is(err, ErrShardDrop)`; the `DropError` lists `{npm, 1000, 850}`; `manifest.json` bytes and every `PublishState` are unchanged; no new file in the feed folder.
  - 1000 then 950: published; `Records` is 950.
  - 1000 then 850 with `acceptDrops` true: published.
  - 150 then 60 (a drop of 90, below 101 records): published.
  - a manifest written before this build (rewrite it without `records`, signed with the test key), then 10 records: published.
  - a new shard in the second publish: published.
  - a shard of 500 records removed from the store: refused with `{shard, 500, 0}`.
- [ ] **Step 2: Run them and see them fail.** Run: `go test ./internal/publish/ -run Refuses -v`. Expected: compile errors or FAIL on the missing field and parameter.
- [ ] **Step 3: Implement** `ShardCounts` (one `SELECT shard, count(*) ... GROUP BY shard` on the records table), the `Records` field, `Drop`, `DropError`, `ErrShardDrop` and the check at the start of `Publish`, after the seq check and before `os.MkdirAll`. Update the other callers of `Publish` (the pipeline and any test) with the new parameter.
- [ ] **Step 4: Run the publish tests.** Expected: PASS.
- [ ] **Step 5: Pipeline and CLI.** `Run` passes `o.AcceptDrops`; on a `*DropError` it sets `Report.Drops`, adds the error, skips the compaction, and returns as for any publish error. The run summary prints one line per drop: `refused: shard <shard> has <now> records, the last publish had <was>; check the source, or run again with --accept-drops`. `main.go` maps `ErrShardDrop` to exit code 4, and `run --accept-drops` sets the option for that run only. Tests: in `pipeline_test.go`, `TestRunRefusesAPublishWhenAShardLostManyRecords` (extend the fake world so that it serves 150 npm records, then 20: the second run has one drop, no new seq in the feed, and the third run with `AcceptDrops` publishes); in `main_test.go`, the exit code 4 for a refused run.
- [ ] **Step 6: Docs.** `deploy/README.md`: what exit code 4 means, how to look at the run summary and the source, and when to run `bin/flare-pipeline run --config pipeline.local.yaml --accept-drops` (this publishes the owner's real feed). Ruling R68: the decision (rule, thresholds, the previous manifest as the reference, `--accept-drops` for one run, exit code 4); reason (a source that changes its format can publish far fewer records with no failure); cost if wrong (a real large withdrawal, or an ecosystem removed from the config, stops the hourly publish until the owner runs with `--accept-drops`, so the feed gets old; a slow loss of less than 10% per run is never caught; the check trusts the unsigned previous manifest, which only the pipeline writes).
- [ ] **Step 7: Verify and commit**, message "Refuse a publish when a shard loses many records".

### Task 3: Round trip from the pipeline through the feed into the engine

**Files:**
- Create: `internal/pipeline/roundtrip_test.go`

**Interfaces:**
- Consumes: the `world` of `internal/pipeline/pipeline_test.go` (`newWorld`, `w.run`, `w.setNPM`, `w.cfg`, `w.pub`; npm records `GHSA-test-1` to `GHSA-test-5` for packages `pkg-GHSA-test-N`, fixed in the version given, `1.0.0` by default; the CVE List fixture `CVE-2024-7971`, a Chrome record), and `engine.Run` with `engine.Options` (see `codeOptions` in `internal/engine/engine_test.go` for the fields a test sets: `DataDir`, `FeedURL`, `PubKeyPath`, `Folders`, `Areas`, `Workers`, `Home`, `Root`, `Now`, `NoNotifyState`, `Procs`, `Docker`, `Ports`, `LocalGos`).
- Produces: nothing.

- [ ] **Step 1: Write `TestThePipelineFeedIsReadByTheEngine`.**
  - Run the pipeline world once. Write `w.pub` to a `.pub` file in the format that `feedsync` reads (see how `internal/testfeed` writes its public key, and `cmd/flare-pipeline keygen`).
  - Make a code folder with a `package-lock.json` (lockfile version 3) that has `node_modules/pkg-GHSA-test-1` at version `0.9.0`, and a root folder with `Applications/Google Chrome.app/Contents/Info.plist` (bundle ID `com.google.Chrome`, `CFBundleShortVersionString` below the fix of CVE-2024-7971 in the fixture; read the fixture for the number).
  - Run `engine.Run` with `FeedURL` = the pipeline's out folder, `PubKeyPath` = that file, `Areas` = code and mac, fakes for `Procs`, `Docker` (stopped), `Ports` and `LocalGos` written in this test file (the engine's own fakes are not exported), and a fixed `Now`.
  - Assert: no sync error and no scan error; a finding with `VulnID` `GHSA-test-1` on `pkg-GHSA-test-1`, `certain`, fix `1.0.0`; a finding with `VulnID` `CVE-2024-7971` on the Chrome component (any confidence: the channel rule can make it `not_sure`).
  - Change the record with `w.setNPM("GHSA-test-1", <later time>, "0.9.0")` (the installed 0.9.0 is now fixed), run the pipeline again (the feed now has a delta), and run the engine again with the same `DataDir`. Assert: the engine synced to the new seq through the delta (read the stored seq or the output's `feed_seq`), the `GHSA-test-1` finding is gone, and the Chrome finding stays.
- [ ] **Step 2: Run it.** Run: `go test ./internal/pipeline/ -run TestThePipelineFeedIsReadByTheEngine -v`. Expected: PASS. If it fails because the pipeline and the engine disagree on the feed, that is a real bug: report it with the failing assertion and fix it in its own commit with its own test, before this test's commit.
- [ ] **Step 3: Prove it.** Break the round trip once in each half: sign with another key (the engine must refuse the feed and the test must fail on the sync assertion), and skip the second pipeline run (the test must fail on the gone finding). Restore.
- [ ] **Step 4: Verify and commit**, message "Test the pipeline's feed through the engine".

### Task 4: CI on GitHub

**Files:**
- Create: `.github/workflows/ci.yml`
- Modify: `AGENTS.md` (the Verification section), `docs/superpowers/rulings.md`

**Interfaces:** none.

The repository is private, so a macOS runner costs ten times the minutes of a Linux runner. Use `ubuntu-latest`, unless the tests cannot pass on Linux without changing what they test.

- [ ] **Step 1: Check that every package builds for Linux.** Run: `GOOS=linux go vet ./...` and `GOOS=linux go test -c -o /dev/null ./...` for each package (a loop over `go list ./...`). Expected: no error. A compile error that a small build tag or a portable call fixes is fixed in its own commit; anything larger means the job uses `macos-latest` instead (say why in the ruling).
- [ ] **Step 2: Write `.github/workflows/ci.yml`.** One job `test`: on `push` to `main` and on `pull_request`; `concurrency` per ref with `cancel-in-progress: true`; `permissions: contents: read`; steps: `actions/checkout@v4`, `actions/setup-go@v5` with `go-version-file: go.mod` and the module cache, `go vet ./...`, `go test -race ./...`, `actions/setup-node@v4` (Node 22), `node scripts/check-agent-docs.mjs`. No secrets, no `FLARE_LIVE`, timeout 20 minutes.
- [ ] **Step 3: Push and watch the first run.** Push `main` (the working agreement allows it), then `gh run watch --exit-status` on the new run. A test that fails only on Linux because it depends on macOS behavior (a path, a tool, a file system detail) gets `t.Skip` with the reason only when the code under test is macOS-only by design; otherwise fix the test or the code in its own commit. If more than three tests need this, switch the job to `macos-latest` and say so in the ruling.
- [ ] **Step 4: Docs.** `AGENTS.md`, Verification section: CI runs vet, the race tests and the docs gate on each push to `main`; it does not replace the local gate (the agent still runs both before a commit), and live tests, layers 2 and 3 never run in CI. Replace the line "There is no CI; you are the gate." with the true statement. Ruling R69: the runner choice and its reason; cost if wrong (a macOS-only bug can pass CI on Linux; the private-repo minutes).
- [ ] **Step 5: Verify and commit**, message "Run vet, tests and the docs gate on GitHub", then push and check that the run passes.

### Task 5: Docs and status

**Files:**
- Modify: `docs/DECISIONS.md`

- [ ] **Step 1:** Add a dated owner-decision line (2026-11-05: the four test gaps, plan `docs/superpowers/plans/2026-11-05-pipeline-test-harness.md`, rulings R68 and R69), and update the rulings range lines (R56 to R67 becomes R56 to R69 where they list what waits for the owner). Search `AGENTS.md`, `docs/DECISIONS.md`, `deploy/README.md` and `docs/QA.md` for "no CI", "There is no CI" and the old `Publish` behavior, and fix each false line.
- [ ] **Step 2: Verify and commit**, message "Record the pipeline test harness in the decision log".
