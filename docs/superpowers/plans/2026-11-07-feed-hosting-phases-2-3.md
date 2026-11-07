# Feed Hosting Phases 2 and 3 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Phase 2 splits the `signals` shard into `kev`, `epss` and `severity`, so an app can check each one separately, and adds an Atom changelog (`changes.atom`) next to the manifest for people and tools. Phase 3 lets the pipeline upload the feed to Cloudflare R2 with its own Go code through the S3 API, with cache headers, a safe order, a cleanup of old files and checks against the bucket. From phase 3, the engine treats an older manifest of the same feed as "not newer" and keeps its data. No step of this plan touches Cloudflare: the setup and the first upload are the owner's.

**Architecture:** Phase 2: `internal/feed` names the three shards and owns the one rule that says which fields of a `feed.Signal` go into which shard. The `signals` source writes the three shards from `cve_facts`, and also the old `signals` shard while `legacy_signals` is true (the default). Publish can retire a shard: it leaves the manifest, its store rows and its files with no change log and no R68 refusal. The engine database stores the parts of each CVE in one table and joins them into one `feed.Signal`, as the old table did; schema 6 drops the old `signals` table. Publish writes a changelog row per changed seq into `pipeline.db` and renders the last 100 rows as `changes.atom` after the manifest. Phase 3: `internal/fetch` gets a method that sends any HTTP method; a new package `internal/upload` holds a SigV4 signer, a small S3 client and the upload logic, which reads the local feed folder and tracks the bucket in two new tables. The run becomes: sources, publish, upload, compaction. A failed upload is the result `not_uploaded` and exit code 5. `internal/feedsync` returns "not newer" for a lower seq of the same feed.

**Tech Stack:** Go 1.26.3 (the standard `testing`, `net/http/httptest`, `encoding/xml`, `crypto/hmac` and `crypto/sha256` packages; no new module), SQLite (modernc), POSIX shell for `deploy/docker/hourly.sh`, Node for the docs gate. No Swift change is planned; `(cd app && swift test)` still runs in the gate.

**Spec:** `docs/superpowers/specs/2026-11-07-feed-hosting-design.md`, sections 3, 4, 5.7 to 5.15, 6 to 10. Read them in full before each task. Also: rulings R36, R36b, R46, R62, R68, R298 to R308, R310 to R318 in `docs/superpowers/rulings.md`, and the phase 1 plan `docs/superpowers/plans/2026-11-07-feed-decoupling.md` (its Global Constraints still apply).

**Owner request (2026-11-07):** spec sections 2 and `docs/DECISIONS.md` section 3: Cloudflare R2 behind its CDN with a custom domain; static signed files; an Atom changelog only, which the app never reads; the `signals` split into `kev`, `epss` and `severity`; the engine downloads only the shards it needs; the upload in Go through the S3 API; Wrangler only for the one-time setup. Answers of 2026-11-07 to the spec's open questions: question 4 ACCEPTED (from phase 3, a manifest of the same feed with a lower seq is "not newer": the engine applies nothing, keeps its stored data, envelope and validators, and the scan goes on with one error line; this changes the approved rule "Refuse a feed whose seq goes backward. Reset the local state when that occurs."); question 5 APPROVED (the pipeline sentence of `docs/conventions/inventory-stays-on-the-mac.md` becomes "The pipeline sends requests only to the source URLs and the upload endpoint in its configuration, with nothing about the Mac; it uploads only the feed files."). Questions 3 (source licenses) and 6 (the domain) stay with the owner. The owner's feed runs in the Docker feed service now (owner, 2026-11-07: containers `flare-feed-1` and `flare-pipeline-1`, volume `flare_feed-data`, port 9787 from `.env`), so the upload from Docker (Task 18) is part of this plan.

**Not in this plan:** the Cloudflare setup itself (Wrangler, the bucket, the domain, the Cache Rule, the token), any real upload, any DNS change, the credentials file (the owner makes it), the license check of the sources, the CDN URL in `internal/feedtrust/trust.json` (the controller adds it after the owner's setup; see "Execution notes"), the end of the `signals` overlap (`legacy_signals: false`; an owner decision, see "Open questions"), and a Worker or any server code (spec section 9).

## Global Constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. The ones that this plan touches most are `inventory-stays-on-the-mac.md`, `tests-check-meaning-not-words.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`, `unit-tests-do-not-sleep.md`, `one-change-at-a-time.md`, `comments-explain-why.md` and `docs-in-simple-english.md`.
- No test uses the network. A feed host is an `httptest.Server`. The S3 side is a fake S3 server in `httptest` (Task 13). The signer is checked against the AWS documentation example, copied into `internal/upload/testdata/`.
- Clocks: every new function that reads the time takes `now` or `at`. Tests use fixed times. The 48 hour grace of the bucket cleanup is tested with an injected clock, never with a wait.
- Never run the pipeline (`make feed`, `flare-pipeline run`, `upload`, `serve`), the launchd job, Docker, the app, Wrangler, `curl` to Cloudflare, or anything that reaches Cloudflare. Never run `flare-engine` against `~/Library/Application Support/Flare/`; Go tests use temporary data folders.
- Never open, print or copy the private signing key, and never make, read or print an R2 credentials file outside a test's temporary folder. A test credentials file holds fake values (for example `access_key_id=AKIDTEST` and `secret_access_key=test-secret-0123`).
- `upload.enabled` is false by default. With it false, a run sends no request to any upload endpoint and is exactly what it is today (spec 5.6). A test proves it (Task 15).
- Phase 2 comes before phase 3. Task 9 starts only after Task 8 is on `main`.
- The engine output schema stays 3. The engine database schema goes from 5 to 6 once (Task 5).
- The store key of `pipeline.db` is `(source, shard, id)`. The shard `kev` is written by the source `signals`, and the source `kev` writes only `cve_facts`, so the shard and the source share a name with no collision. Do not rename either.
- Verification before each commit: `NODE_OPTIONS= make check` (it runs `go vet ./... && go test -race ./...`, `(cd app && swift test)` and the docs gate).
- Commits go to `main`, one task per commit, files added by path, a plain English sentence as the message, with no AI attribution line of any kind (no Co-Authored-By, no session link, no "Generated with").
- A question that this plan does not answer becomes a ruling. Number new rulings after the last one in `docs/superpowers/rulings.md` at the time of the task, and tell the controller. This plan's own rulings are R381 to R397 ("Rulings to record").
- Each task keeps the docs that it makes false true in the same commit: the row of its package in the repo map of `AGENTS.md`, and the other files that the task names. Search for the old claim before you finish (`grep -rn` for the word you changed).

## Shared files (other streams may work at the same time)

When the build starts, the working tree is clean. Parallel tasks share `AGENTS.md` and the docs, so every task rebases on `main` right before its commit and adds only its own files by path.

## Review Focus

1. **The split is lossless.** For every CVE, the engine's joined signal from `kev`, `epss` and `severity` equals the signal of the old `signals` shard (R382). The findings of the golden layer 1 cases do not change (Tasks 5 and 6).
2. **Old apps keep working through the overlap.** While `legacy_signals` is true, the manifest lists `signals` with the same records as before. The new engine never asks for `signals` (Task 5).
3. **The owner's engine database keeps its marks.** The schema 6 upgrade drops only the old `signals` table and its `shard_state` row. Marks, notified rows, settings, findings, `feed_meta` and the last output stay. The first scan after the upgrade needs no `sync --reset` (Task 5).
4. **A retired shard is not a drop and leaves no change log.** The R68 check, local and against the bucket, skips a retired shard, and the store drops its rows without 86,000 delete rows (Tasks 2 and 14).
5. **No request without `upload.enabled`.** With the default config, no code path builds an S3 client or sends a request to an upload endpoint (Task 15).
6. **The bucket never holds a manifest that names a missing file, and a path never gets other bytes.** Shard files go first, the manifest after every file it names has its row, `changes.atom` last. A file at an existing path with other bytes, or with no SHA-256 metadata, stops the upload (Task 14).
7. **No secret in a log, an error or the run history.** The access key ID and the secret never appear in any output (Task 13). The credentials file is refused when group or other may read it (Task 13).
8. **"Not newer" changes only the lower seq of the same feed.** A manifest signed by a key the feed does not accept is still `ErrSeqBackward`. A move target with a lower seq is still refused (Task 17).
9. **Each new test failed once.** The report of each task says how each new test was broken and restored (`prove-each-new-test`).

## File Structure

- `internal/feed/shard.go`, `internal/feed/types.go`, a new `internal/feed/signalparts.go`: the three shard names and the part rule.
- `internal/store/store.go`, `internal/store/schema.sql`, `internal/store/runs.go`, a new `internal/store/changelog.go` and a new `internal/store/upload.go`: `DropShard`, the changelog and `kev_entered` tables, the upload tables, the run history columns, `StartAfter`.
- `internal/publish/publish.go`, a new `internal/publish/changelog.go`: retired shards, the Atom file, `ParseManifest` and `FindDrops`.
- `internal/source/signals/signals.go`: the three shards and the legacy shard.
- `internal/config/config.go`, `pipeline.example.yaml`, `deploy/docker/pipeline.yaml`: `legacy_signals` and the `upload` block.
- `internal/pipeline/pipeline.go`, `internal/pipeline/roundtrip_test.go`: the retired list, the upload in the run.
- `internal/edb/schema.sql`, `internal/edb/edb.go`: the `signal_parts` table, schema 6.
- `internal/feedsync/feedsync.go`, `internal/engine/engine.go`, `internal/engine/feed.go`, `cmd/flare-engine/sync.go`: the needed shards and "not newer".
- `testdata/golden/feed/seq1/` (`signals.jsonl` becomes `kev.jsonl`, `epss.jsonl` and `severity.jsonl`), `testdata/golden/feed/README.md`.
- `internal/fetch/fetch.go`: `Send`.
- `internal/upload/` (new): `sigv4.go`, `client.go`, `credentials.go`, `upload.go`, their tests, `testdata/aws-sigv4/`.
- `cmd/flare-pipeline/main.go`: exit code 5, the `upload` subcommand, the summary and `runs` lines.
- `scripts/build-app.sh`: the feed URL of `trust.json` (Task 19).
- `deploy/docker/hourly.sh`, `deploy/README.md`, `docs/conventions/inventory-stays-on-the-mac.md`, and (Task 18) `docker-compose.upload.yml` with `deploy/docker/README.md`.
- Docs: `AGENTS.md`, `README.md`, `docs/QA.md` (new section 4f), `docs/DECISIONS.md`, `docs/diagrams/engine.html`, `docs/diagrams/pipeline.html`, `docs/superpowers/specs/2026-11-04-flare-engine-design.md` (a dated note only, R395), `docs/superpowers/rulings.md`.

## Order and parallel work

| Task | Needs | May run in parallel with | Same files as |
|---|---|---|---|
| **Phase 2** | | | |
| 1 Signal shards in the feed format (`internal/feed`) | none | 2 | none |
| 2 Retired shards (`internal/store`, `internal/publish`) | none | 1, 4 | 7 (store, publish) |
| 3 The signals source writes three shards (`internal/source/signals`, `internal/config`, `internal/pipeline`) | 1, 2 | 4, 5 | 6, 7 (signals, pipeline); 12 (config) |
| 4 The engine database stores signal parts (`internal/edb`) | 1 | 2, 3 | 5 (edb) |
| 5 The engine reads the three shards; schema 6 (`internal/edb`, `internal/feedsync`, `internal/engine`, `internal/testfeed`, golden feed) | 4 | 3, 7 | 4 (edb); 17 (feedsync, engine) |
| 6 Round trip through the three shards (`internal/pipeline` test) | 3, 5 | 7 | 3 (pipeline) |
| 7 The Atom changelog (`internal/store`, `internal/publish`, `internal/source/signals`) | 2, 3 | 4, 5, 6 | 2, 3 |
| 8 Phase 2 docs and the owner's check | 1 to 7 | none | docs |
| **Phase 3** | | | |
| 9 `fetch.Send` (`internal/fetch`) | 8 | 10, 11, 12, 17, 19 | none |
| 10 SigV4 signer (`internal/upload`) | 8 | 9, 11, 12, 17 | 13, 14 (upload) |
| 11 Upload state in the store (`internal/store`) | 8 | 9, 10, 12, 17 | 15 (store) |
| 12 Upload config (`internal/config`) | 8 | 9, 10, 11, 17 | 3 (config) |
| 13 S3 client and credentials (`internal/upload`) | 9, 10 | 11, 12, 17 | 10, 14 |
| 14 The upload (`internal/upload`, `internal/publish`) | 11, 12, 13 | 17 | 13 |
| 15 The upload in the run (`internal/pipeline`, `internal/store`) | 14 | 17 | 11 |
| 16 Pipeline CLI: exit code 5 and `flare-pipeline upload` (`cmd/flare-pipeline`, `deploy/`) | 15 | 17 | none |
| 17 An older seq is not newer (`internal/feedsync`, `internal/engine`, `cmd/flare-engine`) | 8 | 9 to 16 | 5 |
| 18 Upload from the Docker service (`docker-compose.upload.yml`, `deploy/docker/`) | 16 | 17 | none |
| 19 The build script reads the feed URL of `trust.json` (`scripts/build-app.sh`) | 8 | 9 to 17 | none |
| 20 Phase 3 docs and the owner's check | 9 to 19 | none | docs |

Almost every task changes `AGENTS.md`; each rebases on `main` before its commit. Tasks 4 and 5 both change `internal/edb/edb.go` and `schema.sql`, so they run one after the other. Tasks 10, 13 and 14 all change `internal/upload`, so they run in that order. Tasks 2, 7, 11 and 15 change `internal/store`; 2 and 7 change `internal/publish`.

## Phase 2: the signals split and the Atom changelog

### Task 1: Signal shards in the feed format

**Files:**
- Modify: `internal/feed/shard.go`, `internal/feed/types.go`
- Create: `internal/feed/signalparts.go`, `internal/feed/signalparts_test.go`, `internal/feed/testdata/signal-parts.jsonl` (golden lines)

**Interfaces:**
- Produces:

```go
// In shard.go, next to ShardSignals (which stays for the legacy shard).
const (
	ShardKEV      = "kev"
	ShardEPSS     = "epss"
	ShardSeverity = "severity"
)

// SignalShards are the shards that replace the legacy signals shard, in a
// fixed order (spec 5.7).
var SignalShards = []string{ShardKEV, ShardEPSS, ShardSeverity}

// In types.go: Severity gets omitzero, so a kev or epss entry carries no
// empty severity. A legacy signals entry always has a level, so its bytes do
// not change.
Severity Severity `json:"severity,omitzero"`

// SignalPart returns the part of s that belongs in shard, with CVE set and
// every other field zero, and false when s has no data for that shard.
// kev: KEV, AppleExploited, GoogleExploited; data when any is set.
// epss: EPSS, Percentile; data when either is not 0.
// severity: Severity; data when the level is known (not "" and not unknown).
func SignalPart(shard string, s Signal) (Signal, bool)

// MergeSignalPart copies the fields of shard from part into dst and ignores
// every other field of part, so a feed that puts a field in the wrong shard
// cannot change the joined signal.
func MergeSignalPart(dst *Signal, shard string, part Signal)
```

Rules (spec 5.7, R381):
- This file is the one place that says which field goes where. The pipeline (Task 3) and the engine (Tasks 4 and 5) both call it.
- An unknown shard name in `SignalPart` returns false; in `MergeSignalPart` it changes nothing.

- [ ] **Step 1: Write the failing tests:** `TestEachSignalShardTakesOnlyItsFields` (a table: a full signal into each shard; a signal with only KEV, only an Apple note, only a Google note, only EPSS, only a known severity, only an unknown severity; each row names the shards that get a part and the part's fields), `TestMergeIgnoresFieldsOfAnotherShard` (a `kev` part that also carries a severity and EPSS adds only the KEV fields), `TestSignalPartLinesMatchTheGoldenFile` (the JSON lines of the three parts of two fixed signals equal `testdata/signal-parts.jsonl`; `-update` writes it; this is the feed contract), `TestALegacySignalKeepsItsBytes` (a signal with an unknown level marshals as before, with `severity`).
- [ ] **Step 2: Run** `go test ./internal/feed/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once (for example, put `Percentile` in the `kev` part) and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/feed/` row of `AGENTS.md` names the three signal shards and `SignalPart`.
- [ ] **Step 6: Commit** "Name the kev, epss and severity shards in the feed format".

### Task 2: Retired shards

**Files:**
- Modify: `internal/store/store.go`, `internal/store/store_test.go`, `internal/publish/publish.go`, `internal/publish/publish_test.go`

**Interfaces:**
- Produces:

```go
// DropShard deletes every records, aliases and changes row of shard and its
// publish_state row, in one transaction, with no change log: the shard is
// retired, so no reader gets its deletes (spec 5.7, R383).
func (s *Store) DropShard(shard string) error

// In publish.Fields:
// Retired lists shards that leave the feed. Publish does not list them,
// skips them in the R68 drop check, drops their store rows with DropShard
// after the manifest is in place, and removeUnlisted deletes their files.
Retired []string
```

Rules (spec 5.7, R383):
- `listShards` leaves out every retired shard. `findDrops` skips a retired shard, also when the last manifest lists it with a count.
- `DropShard` runs after the manifest rename and after the publish state of the listed shards is saved. A crash before it leaves the rows; the next publish drops them again. A shard that has no rows is a no-op.
- `removeUnlisted` already deletes the unlisted files of any shard folder. It also removes the folder of a retired shard when the folder is empty.
- With `Retired` empty, a publish is byte for byte what it is today.

- [ ] **Step 1: Write the failing tests:** `TestDropShardLeavesNoChangeLog` (store: a shard with records and pending changes; after `DropShard`, `Changes` and `All` give nothing, and `Shards` and `PublishedShards` do not name it), `TestARetiredShardLeavesTheManifestWithoutADropRefusal` (publish twice: the second with the shard retired; no `*DropError`, the manifest does not list it, its files are gone, the other shards are unchanged), `TestARetiredShardStaysOutAfterACrashBeforeDropShard` (the `afterManifest` hook fails once; the next publish still leaves it out and drops it).
- [ ] **Step 2: Run** `go test ./internal/store/ ./internal/publish/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/publish/` row of `AGENTS.md` names retired shards; the `internal/store/` row names `DropShard`.
- [ ] **Step 6: Commit** "Let publish retire a shard without a drop refusal".

### Task 3: The signals source writes the three shards

**Files:**
- Modify: `internal/source/signals/signals.go`, `internal/source/signals/signals_test.go`, `internal/config/config.go`, `internal/config/config_test.go`, `pipeline.example.yaml`, `deploy/docker/pipeline.yaml`, `internal/pipeline/pipeline.go`, `internal/pipeline/pipeline_test.go`

**Interfaces:**
- Consumes: Tasks 1 and 2.
- Produces: the config key `legacy_signals` (bool, default true). A function in `internal/pipeline`:

```go
// retiredShards returns the shards that publish retires for cfg: signals
// when legacy_signals is false, else none. It is the one list to add a
// shard to when another shard ends its overlap.
func retiredShards(cfg config.Config) []string
```

Rules (spec 5.7, R381, R383):
- For each row of `cve_facts`, the source builds the signal as today, then puts `feed.SignalPart(shard, sig)` into each shard of `feed.SignalShards` that has data, and deletes the CVE from a shard where it has no data (`DeleteMissing` per shard with its own seen set).
- With `env.Cfg.LegacySignals` true, the source also writes the old `signals` shard exactly as today. With it false, the source does not touch the `signals` shard at all (no `DeleteMissing`): the pipeline retires it through `publish.Fields.Retired`.
- `Stats` sum the puts and deletes of every shard that the source wrote.
- `defaults()` sets `LegacySignals: true`, so a config file without the key keeps the old shard. Both YAML files show the key with a comment: it keeps the old shard for apps of an older build, and setting it to false ends that shard for them.
- The pipeline passes `retiredShards(cfg)` in `publish.Fields`.

- [ ] **Step 1: Write the failing tests:** `TestTheSignalsSourceWritesEachPartToItsShard` (a table of `cve_facts` rows: KEV only, Apple only, Google only, EPSS only, a known severity, an unknown severity, all of them; each row names the shards that hold the CVE), `TestACVEThatLosesItsKEVLeavesTheKEVShard`, `TestLegacySignalsDecidesTheOldShard` (a table: true writes `signals` as before; false writes no `signals` row and `retiredShards` returns `signals`; a config file without the key loads as true). Update `wantShards` in `internal/pipeline/pipeline_test.go` and the test that reads `st.All("signals")`.
- [ ] **Step 2: Run** `go test ./internal/source/signals/ ./internal/config/ ./internal/pipeline/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each new row once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/source/` row of `AGENTS.md` (`signals` writes `kev`, `epss`, `severity`, and `signals` while `legacy_signals` is true).
- [ ] **Step 6: Commit** "Write the kev, epss and severity shards from the signals source".

### Task 4: The engine database stores signal parts

**Files:**
- Modify: `internal/edb/schema.sql`, `internal/edb/edb.go`, `internal/edb/edb_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces (table and names are the builder's; this is the proposal):

```sql
-- One row per CVE and signal shard, with only the fields of that shard
-- (feed.SignalPart). Signals joins the rows of a CVE into one feed.Signal.
CREATE TABLE IF NOT EXISTS signal_parts (
    cve   TEXT NOT NULL,
    shard TEXT NOT NULL,
    json  TEXT NOT NULL,
    PRIMARY KEY (cve, shard)
) WITHOUT ROWID;
```

Rules (spec 5.7, R382):
- `applyEntry` handles `kev`, `epss` and `severity`: a put stores `feed.SignalPart` of the entry's signal for that shard (so a field of another shard is dropped), a del deletes the row of that shard only. `clearShard` deletes the rows of that shard only and reports their CVEs in `Changes.CVEs`.
- `Signals(cves)` joins the parts of each CVE with `feed.MergeSignalPart`. When a CVE has a part and no `severity` part, its joined level is `unknown`, so the joined signal equals the legacy signal of the same CVE. A CVE with no part falls back to the old `signals` table in this task only; Task 5 removes the fallback with the table.
- No schema version change in this task: the new table comes with `CREATE TABLE IF NOT EXISTS`. The `signals` shard keeps working as today, because the engine still asks for it until Task 5.
- Update the doc comment of `Changes.CVEs` and of `ApplyShard` (the list of fixed shard names).

- [ ] **Step 1: Write the failing tests:** `TestTheSignalPartsJoinIntoOneSignal` (a table: kev only, epss only, severity only, all three, a kev entry that also carries a severity, a del of the epss part; each row gives the joined signal), `TestASnapshotOfOneSignalShardKeepsTheOthers`, `TestAJoinedSignalEqualsTheLegacySignal` (copy the six lines of `testdata/golden/feed/seq1/signals.jsonl` into `internal/edb/testdata/legacy-signals.jsonl`, because Task 5 deletes the golden file; split them with `SignalPart`, apply, join, and compare with the lines).
- [ ] **Step 2: Run** `go test ./internal/edb/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** none in this task; Task 5 changes the `internal/edb/` row.
- [ ] **Step 6: Commit** "Store the kev, epss and severity parts in the engine database".

### Task 5: The engine reads the three shards; schema 6

**Files:**
- Modify: `internal/edb/edb.go`, `internal/edb/schema.sql`, `internal/edb/edb_test.go`, `internal/edb/storage_test.go`, `internal/feedsync/feedsync.go`, `internal/feedsync/feedsync_test.go`, `internal/engine/engine.go`, `internal/engine/docker_test.go`, `internal/engine/incremental_test.go`, `internal/testfeed/testfeed_test.go`, `testdata/golden/feed/README.md`
- Delete: `testdata/golden/feed/seq1/signals.jsonl`
- Create: `testdata/golden/feed/seq1/kev.jsonl`, `testdata/golden/feed/seq1/epss.jsonl`, `testdata/golden/feed/seq1/severity.jsonl`
- Check: `scripts/app-fixture.sh` (run it; commit `app/Tests/FlareKitTests/Fixtures/output.json` only if it changed)

**Interfaces:**
- Consumes: Task 4.
- Produces: `feedsync.NeededShards` lists `kev`, `epss` and `severity` in place of `signals`. `coreShard` in `internal/engine/engine.go` names the three. `schemaVersion` is 6.

Rules (spec 5.7, R386):
- `NeededShards`, `coreShard` (so `globalShard`), `prunable` and the table list of `ResetFeed` name the three new shards (and the `signal_parts` table) in place of `signals`. The new engine never asks for `signals`.
- A missing or stale `kev`, `epss` or `severity` turns coverage off, as a missing `signals` does today (R36b). Update the comments that say "signals" in `coverage` and `coreShard`.
- `migrate` step for version 6, in the same transaction as the other steps: `DROP TABLE IF EXISTS signals` and `DELETE FROM shard_state WHERE shard = 'signals'` (only when the table `shard_state` exists). Nothing else is touched: marks, notified, settings, findings, `feed_meta`, `last_output`, things and the inputs stay. The three new shards have no `shard_state` row, so the next sync downloads their snapshots. The stored key hash and seq stay, so `checkSameFeed` sees the same feed: no `sync --reset` is needed. `ErrNewerSchema` already refuses an older Flare on a version 6 file.
- `Signals` loses the fallback to the old table. Remove the `signals` table from `schema.sql`.
- The golden feed: the six lines of `seq1/signals.jsonl` become the parts in `kev.jsonl`, `epss.jsonl` and `severity.jsonl`, written with the rule of `feed.SignalPart` (each line only its fields). The README names the three files.
- `go test ./internal/harness/` must pass with no change to any golden case: the findings do not change.

- [ ] **Step 1: Write the failing tests:** `TestTheV6UpgradeKeepsMarksAndDropsTheOldSignals` (a version 5 database with marks, notified rows, settings, a `signals` table with rows and a `shard_state` row `signals`: after `Open`, the marks, notified rows and settings are equal, the `signals` table and its state row are gone, and `user_version` is 6), `TestAnUpgradedDatabaseSyncsTheThreeShardsWithoutAReset` (in `internal/feedsync`: build the version 5 state with SQL, as `storage_test.go` builds old schemas, because no code after this task can sync a `signals` shard: `feed_meta` rows `pubkey_hash` (the hash of the test key) and `seq`, a `shard_state` row `signals`, a `signals` table with rows, `PRAGMA user_version = 5`; then `Open` and `Sync` the test feed with the three shards; no `ErrSeqBackward`, the three shards are applied, the joined signals are there, and `shard_state` has no `signals` row), a row "a missing kev shard covers nothing" in the coverage table test of `internal/engine/docker_test.go` (in place of the `signals` row). Update the shard lists in `feedsync_test.go`, `testfeed_test.go`, `storage_test.go` (`keptTables`) and the KEV change of `incremental_test.go` (it now changes `kev.jsonl`).
- [ ] **Step 2: Run** `go test ./internal/edb/ ./internal/feedsync/ ./internal/engine/ ./internal/testfeed/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests and `go test ./internal/harness/`. Break each new test once and restore. Run `scripts/app-fixture.sh`; commit the fixture only if it changed. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/edb/` row of `AGENTS.md` (schema v6; the `signal_parts` table in place of the signals), the `internal/feedsync/` row if it names the needed shards, and the `testdata/golden/` row if it names `signals.jsonl`.
- [ ] **Step 6: Commit** "Read the kev, epss and severity shards in the engine".

### Task 6: Round trip through the three shards

**Files:**
- Modify: `internal/pipeline/roundtrip_test.go`

**Interfaces:**
- Consumes: Tasks 3 and 5.

Rules (spec 7, phase 2):
- The test world of `roundtrip_test.go` gives `cve_facts` a KEV entry, an Apple note, a Google note, EPSS data and a known severity for the CVEs of its records, through the sources it already serves (or by writing facts in the store before the run, if the world has no fixture for a source).
- The engine's findings carry each value: the `kev`, `apple_exploited`, `google_exploited`, `epss`, `percentile` and `severity` fields of the finding.
- The manifest of that run lists `kev`, `epss`, `severity` and `signals` (the default keeps the legacy shard).

- [ ] **Step 1: Write the failing test:** `TestTheSignalsReachTheEngineThroughTheThreeShards`.
- [ ] **Step 2: Run** `go test ./internal/pipeline/` and see it fail where the world lacks the data, or break the join (for example, skip the `epss` part in `MergeSignalPart`) and see it fail; restore.
- [ ] **Step 3: Run** `NODE_OPTIONS= make check`.
- [ ] **Step 4: Commit** "Prove that the signals reach the engine through the three shards".

### Task 7: The Atom changelog

**Files:**
- Modify: `internal/store/schema.sql`, `internal/store/store.go`, `internal/publish/publish.go`, `internal/publish/publish_test.go`, `internal/source/signals/signals.go`, `internal/source/signals/signals_test.go`, `internal/pipeline/pipeline.go`
- Create: `internal/store/changelog.go`, `internal/store/changelog_test.go`, `internal/publish/changelog.go`, `internal/publish/changelog_test.go`

**Interfaces:**
- Consumes: Tasks 2 and 3.
- Produces (names are the builder's):

```sql
-- One row per published seq that changed at least one record; the body is
-- JSON with the counts of each shard and the CVEs that entered kev.
CREATE TABLE IF NOT EXISTS changelog (
    seq       INTEGER PRIMARY KEY,
    generated INTEGER NOT NULL, -- Unix ms
    body      TEXT NOT NULL
);
-- The CVEs that got a row in the kev shard in a run (R384).
CREATE TABLE IF NOT EXISTS kev_entered (
    seq INTEGER NOT NULL,
    cve TEXT NOT NULL,
    PRIMARY KEY (seq, cve)
) WITHOUT ROWID;
```

```go
// ErrChangelog wraps a failure to write changes.atom or its row. The publish
// is complete when Publish returns it, as with ErrCleanup.
var ErrChangelog = errors.New("publish: changelog not written")
```

Rules (spec 5.8, R384, R385):
- The signals source reads the IDs of its `kev` shard before it writes (about 1,500 rows), and stores each CVE that had no row there and gets one now in `kev_entered` with the run seq.
- Publish counts, for each shard, the puts and deletes of the delta that it writes at this seq, and the records of a first snapshot at this seq when the shard has no delta at this seq. A seq with no delta and no first snapshot gets no row and no entry.
- After the manifest rename and the publish state, publish stores the changelog row of this seq, deletes rows beyond the newest 100 and the `kev_entered` rows of seqs older than the oldest kept row, renders `changes.atom` from the kept rows, and writes it through `writeFile` (temp file, sync, rename). Then `removeUnlisted` runs. A failure here returns the manifest and an error that wraps `ErrChangelog`; the pipeline logs it and goes on, as for `ErrCleanup`.
- `removeUnlisted` also deletes stale temp files of `changes.atom`.
- The Atom file, with `encoding/xml`: the feed `id` is `urn:flare-feed:<the first 16 hex characters of the SHA-256 of the signing public key>`, the entry `id` adds `:seq:<seq>`, so neither names the host (spec 5.2). Feed `title` "Flare feed changes", `subtitle` "For people. Flare apps read the signed manifest.json, not this file.", `updated` (the newest entry's time), `author` "Flare pipeline", and `<link rel="related" href="manifest.json"/>`. Entry `title`: "Feed <seq>: <n> records changed" and, when some CVEs entered `kev` through a delta, ", <k> new KEV entries". Entry `updated`: the `generated` time of that seq. Entry `content` (type `text`): one line per shard, "<shard>: <puts> put, <deletes> deleted" or "<shard>: new snapshot, <n> records", then "New in kev: <IDs>" with at most 50 IDs and "and <m> more". When the `kev` shard has a first snapshot at that seq, the IDs are not listed: the snapshot line covers them.
- The Atom file is unsigned. The engine never reads it (spec 5.8).

- [ ] **Step 1: Write the failing tests:** `TestTheChangelogCountsTheDeltaOfEachShard`, `TestAFirstSnapshotShowsAsANewSnapshot`, `TestASeqWithNoChangeGetsNoEntry`, `TestTheChangelogKeepsTheNewest100Entries`, `TestTheChangelogIsWellFormedAtom` (decode with `encoding/xml` into a struct; the feed and every entry have `id`, `title` and an RFC 3339 `updated`; the ids hold no host), `TestTheChangelogNamesTheCVEsThatEnteredKEV` (a CVE that gets KEV at seq 2 is listed at seq 2 and not at seq 3; a changed KEV entry, for example a new ransomware flag, is not "new"), `TestAChangelogFailureDoesNotFailThePublish` (the folder of `changes.atom` made read-only through a test hook, or a hook that fails; the manifest is in place and the error wraps `ErrChangelog`).
- [ ] **Step 2: Run** `go test ./internal/store/ ./internal/publish/ ./internal/source/signals/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/publish/` row (`changes.atom`, R385), the `internal/store/` row (the `changelog` and `kev_entered` tables), and `deploy/README.md` "Look at the feed" (one sentence: `changes.atom` lists the changes of the last 100 publishes, for people; apps do not read it).
- [ ] **Step 6: Commit** "Write an Atom changelog next to the manifest".

### Task 8: Phase 2 docs and the owner's check

**Files:**
- Modify: `docs/QA.md` (new section 4f, part A, from "Owner please verify list" below), `docs/DECISIONS.md` (section 1: the feed hosting row says phase 2 is built and names this plan; the documents list names this plan; section 4 item 7 names the new rulings; section 7 "Shards" names `kev`, `epss`, `severity` and the legacy `signals`), `docs/diagrams/engine.html` and `docs/diagrams/pipeline.html` (the three shards and `changes.atom`), `docs/superpowers/rulings.md` (R381 to R386 and the builder rulings that Tasks 1 to 7 gave the controller), `README.md` (only if a line names the `signals` shard).

- [ ] **Step 1:** Write section 4f with its part A (phase 2). Leave a line "Part B (phase 3) comes with Task 20."
- [ ] **Step 2:** Search for lines that are now false: `grep -rn "signals" AGENTS.md README.md docs/*.md deploy/ docs/diagrams/*.html testdata/golden/feed/README.md`. A line about the legacy shard stays true; a line that says the engine reads `signals` does not.
- [ ] **Step 3:** Run `NODE_OPTIONS= make check`.
- [ ] **Step 4: Commit** "Update the docs for the signals split and the changelog".

## Phase 3: Cloudflare R2

### Task 9: `fetch.Send`

**Files:**
- Modify: `internal/fetch/fetch.go`, `internal/fetch/fetch_test.go`

**Interfaces:**
- Produces:

```go
// Send sends one request with any method and an optional body, for the
// upload (spec 5.12). It holds a concurrency slot, sets the flare-pipeline
// User-Agent, counts the request in Metrics, and retries a 429 or a 5xx
// answer with the same body, as Get does. It never follows a redirect: a 3xx
// answer is a *StatusError, so a signed request never goes to another host.
// A 2xx answer returns its body; any other answer is a *StatusError, so a
// caller tells a 404 of HEAD from a failure with errors.As.
func (c *Client) Send(ctx context.Context, method, rawURL string, body []byte, hdr http.Header) (*Response, error)
```

Rules (R387):
- `Get` keeps following redirects for the sources; only `Send` refuses them (its own `http.Client` on the same transport, with `CheckRedirect` returning `http.ErrUseLastResponse`).
- A 403 and every other 4xx are not retried.
- `Metrics.Bytes` stays the bytes read. The upload counts the bytes that it sends itself (Task 14).

- [ ] **Step 1: Write the failing tests:** `TestSendRetriesWithTheSameBody` (an `httptest` server that answers 503 once, then 200, and records both bodies), `TestSendDoesNotFollowARedirect` (a 307 to a second server; the second gets no request), `TestSendDoesNotRetryA403`, `TestSendCarriesTheUserAgent` (the convention's User-Agent clause). The backoff uses the client's injected `sleep`, never a real wait.
- [ ] **Step 2: Run** `go test ./internal/fetch/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/fetch/` row of `AGENTS.md` names `Send`.
- [ ] **Step 6: Commit** "Let the fetch client send a request with any method".

### Task 10: SigV4 signer

**Files:**
- Create: `internal/upload/sigv4.go`, `internal/upload/sigv4_test.go`, `internal/upload/testdata/aws-sigv4/SOURCE.md`, and one folder per vector of the AWS Signature Version 4 test suite: `internal/upload/testdata/aws-sigv4/get-vanilla/`, `post-x-www-form-urlencoded/` and `get-header-value-trim/`, each with its `.req`, `.creq`, `.sts` and `.authz` file

**Interfaces:**
- Produces:

```go
// Credentials are the R2 access key ID and secret access key.
type Credentials struct{ AccessKeyID, SecretAccessKey string }

// authorization returns the canonical request, the string to sign and the
// Authorization value for one request, with AWS Signature Version 4. It
// signs the host and every header in h, which must already hold x-amz-date.
// It is pure, so the test suite vectors check it with their own service
// name ("service") and headers.
func authorization(method string, u *url.URL, h http.Header, payloadSHA256 string, c Credentials, region, service string, at time.Time) (creq, sts, authz string)

// sign adds x-amz-date, x-amz-content-sha256 and Authorization to h for one
// request to u, for service s3, through authorization. payloadSHA256 is the
// lowercase hex SHA-256 of the body (of no bytes for GET, HEAD and DELETE).
func sign(method string, u *url.URL, h http.Header, payloadSHA256 string, c Credentials, region string, at time.Time)
```

Rules (spec 5.12, R388):
- The canonical URI encodes each path segment with the RFC 3986 unreserved set and keeps `/`. S3 does not encode it twice. The canonical query is empty for every call of this plan, but the function handles a query in the AWS form.
- Header names are lowercased and sorted, values are trimmed and inner spaces are folded, as the AWS page says.
- The region for R2 is `auto` (Task 13 passes it). The tests use the region of the AWS example.
- The test vectors are not written from memory. The S3 page with the GET Object example (`https://docs.aws.amazon.com/AmazonS3/latest/API/sig-v4-header-based-auth.html`) now redirects to the S3 API welcome page, so the controller downloaded three vectors of the AWS Signature Version 4 test suite, as botocore keeps them (Apache License 2.0), on 2026-11-07, from `https://raw.githubusercontent.com/boto/botocore/develop/tests/unit/auth/aws4_testsuite/<name>/<name>.<ext>`: `get-vanilla`, `post-x-www-form-urlencoded` (a body; its payload hash is the SHA-256 of `Param1=value1`) and `get-header-value-trim` (header values are trimmed and inner spaces folded). The controller gives the builder the folder with the 12 files; the builder copies them byte for byte. The suite's credentials, date, region and service are in `tests/unit/auth/test_sigv4.py` of botocore: access key `AKIDEXAMPLE`, secret `wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY`, 2015-08-30 12:36:00 UTC, region `us-east-1`, service `service`. `SOURCE.md` names the URLs, the date of the copy, the license, and these values. The test parses each `.req` (method, path, headers, body) and compares the output of `authorization` with the `.creq`, `.sts` and `.authz` files. If a test fails, compare with the files before you change the code.

- [ ] **Step 1: Write the failing tests:** `TestTheSignerMatchesTheAWSTestSuite` (a table with one row per vector folder: the canonical request, the string to sign and the `Authorization` value equal the files), `TestSignAddsTheS3Headers` (sign sets `x-amz-date` from `at`, `x-amz-content-sha256` to the body hash, and an `Authorization` whose credential scope ends in `/auto/s3/aws4_request` and whose `SignedHeaders` include both), `TestTheCanonicalPathEncodesEachSegment` (a table: `/a b`, `/a$b`, `/shards/npm/snapshot-1.jsonl.zst`, `/~a/b-c_d.e`).
- [ ] **Step 2: Run** `go test ./internal/upload/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once (for example, sort the headers wrong) and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** add a row for `internal/upload/` to the repo map of `AGENTS.md` (the signer only, for now).
- [ ] **Step 6: Commit** "Add an AWS Signature Version 4 signer for the upload".

### Task 11: Upload state in the store

**Files:**
- Modify: `internal/store/schema.sql`, `internal/store/store.go` (`addMissingColumns`), `internal/store/runs.go`, `internal/store/store_test.go`
- Create: `internal/store/upload.go`, `internal/store/upload_test.go`

**Interfaces:**
- Produces (names are the builder's):

```sql
CREATE TABLE IF NOT EXISTS uploaded_files (
    path        TEXT PRIMARY KEY,
    sha256      TEXT NOT NULL,
    size        INTEGER NOT NULL,
    uploaded_at INTEGER NOT NULL,           -- Unix ms
    unlisted_at INTEGER NOT NULL DEFAULT 0  -- Unix ms; 0 while the uploaded manifest names it
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS upload_state (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    manifest_seq    INTEGER NOT NULL,
    manifest_sha256 TEXT NOT NULL,
    atom_sha256     TEXT NOT NULL DEFAULT '',
    uploaded_at     INTEGER NOT NULL
);
-- runs gets: upload_ms, upload_files, upload_bytes, upload_deleted (INTEGER
-- NOT NULL DEFAULT 0) and upload_error (TEXT NOT NULL DEFAULT '').
```

```go
func (s *Store) UploadedFiles() (map[string]UploadedFile, error)
func (s *Store) AddUploadedFile(f UploadedFile) error
func (s *Store) SetUnlisted(listed map[string]bool, at time.Time) error // sets unlisted_at on rows not listed (if 0), clears it on listed rows
func (s *Store) DeleteUploadedFile(path string) error
func (s *Store) UploadState() (UploadState, bool, error)
func (s *Store) SetUploadState(u UploadState) error

// StartAfter makes the next BeginRun return seq+1 when the store has no run
// yet. It refuses a store that has runs (spec 5.11, R392).
func (s *Store) StartAfter(seq int64) error

// RunRecord gets Upload UploadRun{Duration; Files int; Bytes int64; Deleted int; Error string}.
const ResultNotUploaded = "not_uploaded" // published locally, upload failed
```

Rules (spec 5.9, 5.10, 5.13, R390, R392):
- `addMissingColumns` becomes a list of (table, column, definition) rows; the `google` column of `cve_facts` is its first row. This is the migration of this feature, not a separate refactor: the old function could add only one column.
- `ReadRuns` stays read-only and never migrates. `listRuns` checks with `pragma_table_info('runs')` whether the upload columns exist, and reads zero values when they do not, so `flare-pipeline runs` works on a database of an older build.

- [ ] **Step 1: Write the failing tests:** `TestAnOldStoreGetsTheUploadColumns` (a `pipeline.db` made with the old `runs` table opens, and a run with upload fields records and reads back), `TestReadRunsReadsADatabaseFromBeforeTheUploadColumns`, `TestStartAfterMovesOnlyANewStore` (a table: a new store starts at seq+1; a store with a run is refused), `TestSetUnlistedMarksAndClears` (a file that leaves the manifest gets the time once and keeps it; a file that comes back is cleared).
- [ ] **Step 2: Run** `go test ./internal/store/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/store/` row of `AGENTS.md` (the upload tables and the upload fields of the run history).
- [ ] **Step 6: Commit** "Store the upload state and the upload fields of each run".

### Task 12: Upload config

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`, `pipeline.example.yaml`, `deploy/docker/pipeline.yaml`

**Interfaces:**
- Produces:

```go
// UploadConfig is the R2 upload (spec 5.13). Enabled is false by default.
type UploadConfig struct {
	Enabled         bool          `yaml:"enabled"`
	AccountID       string        `yaml:"account_id"`
	Bucket          string        `yaml:"bucket"`
	Endpoint        string        `yaml:"endpoint"`         // empty: https://<account_id>.r2.cloudflarestorage.com
	PublicURL       string        `yaml:"public_url"`       // printed by upload --check; never requested
	CredentialsFile string        `yaml:"credentials_file"` // default ~/Library/Application Support/flare-pipeline/r2.credentials
	DeleteGrace     time.Duration `yaml:"delete_grace"`     // default 48h
}
// Config gets Upload UploadConfig `yaml:"upload"`.
// UploadEndpoint returns Endpoint, or the R2 endpoint of AccountID.
func (c UploadConfig) UploadEndpoint() string
```

Rules (spec 5.13, R389):
- A block with `enabled: false` is not checked, so the default config loads as today.
- With `enabled: true`: `bucket` is a valid bucket name (3 to 63 characters of `a-z`, `0-9` and `-`, starting and ending with a letter or digit); `account_id` is set unless `endpoint` is set; `endpoint` is `https://`, or `http://` only to `127.0.0.1`, `::1` or `localhost` (for the fake S3 server of the tests); `public_url`, when set, is `https://` with a host; `delete_grace` is at least 25 hours (it must cover the manifest cache time, the one day of `stale-if-error` and the longest engine sync, spec 5.10).
- `credentials_file` expands `~` like the other paths. The config holds only the path, never a key.
- Both YAML files show the block with `enabled: false` and a comment on each key. The Docker file says that the upload from the container needs Task 18.

- [ ] **Step 1: Write the failing test:** `TestConfigChecksTheUploadBlock` (a table, a row per refused value, plus "a disabled block with empty values loads" and "loopback http is allowed").
- [ ] **Step 2: Run** `go test ./internal/config/` and see it fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the test. Break each row once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/fetch/`, `internal/lock/`, `internal/config/` row of `AGENTS.md` names the `upload` block.
- [ ] **Step 6: Commit** "Add the upload block to the pipeline config".

### Task 13: S3 client and credentials

**Files:**
- Create: `internal/upload/client.go`, `internal/upload/credentials.go`, `internal/upload/client_test.go`, `internal/upload/credentials_test.go`, `internal/upload/fakes3_test.go`

**Interfaces:**
- Consumes: Tasks 9 and 10.
- Produces:

```go
// ErrCredentialsMode means group or other may read the credentials file.
var ErrCredentialsMode = errors.New("upload: the credentials file may be read by other users")

// LoadCredentials reads "access_key_id=<id>" and "secret_access_key=<secret>"
// lines. It refuses a file whose mode has any group or other bit, and a file
// that lacks either line. Its errors never hold a value of the file.
func LoadCredentials(path string) (Credentials, error)

// Client calls the S3 API of one bucket, path style
// (<endpoint>/<bucket>/<key>), region "auto", through fetch.Client.Send.
type Client struct{ /* endpoint, bucket, creds, fetch, now */ }
func NewClient(endpoint, bucket string, c Credentials, f *fetch.Client, now func() time.Time) *Client

type Object struct {
	Size   int64
	SHA256 string // the x-amz-meta-sha256 value, "" when the object has none
}
func (c *Client) Put(ctx context.Context, key string, body []byte, sha256Hex string, hdr http.Header) error // sets x-amz-meta-sha256
func (c *Client) Head(ctx context.Context, key string) (Object, bool, error) // false on 404
func (c *Client) Get(ctx context.Context, key string) ([]byte, bool, error)  // false on 404; at most 8 MiB
func (c *Client) Delete(ctx context.Context, key string) error              // a 404 is no error
```

Rules (spec 5.12, 5.13, R388, R389):
- The `x-amz-content-sha256` header is the real SHA-256 of the body.
- An error of the client names the method, the key and the status, never a header value. The `Authorization` header never goes into a log or an error.
- The fake S3 server (test only) keeps objects with their headers in a map, answers PUT, GET, HEAD and DELETE in path style, checks that `Authorization` starts with `AWS4-HMAC-SHA256 Credential=<the test key ID>/`, that `x-amz-date` is there and that `x-amz-content-sha256` equals the SHA-256 of the body. It does not check the signature with the signer's own code (no test of a fake against itself). It can fail the Nth request with a given status, and it records the method and key of each request.

- [ ] **Step 1: Write the failing tests:** `TestCredentialsFileWithAWideModeIsRefused` (a table: 0600 loads; 0640, 0644 and 0604 give `ErrCredentialsMode`; a file without the secret line is refused), `TestTheClientUsesThePathStyleURLAndTheBodyHash`, `TestHeadTellsAMissingObjectFromAFailure` (404 is false with no error; 500 after the retries is an error), `TestNoSecretReachesTheLogOrTheError` (the fake answers 403; the error text and a `slog` handler that records every line of the call hold neither the key ID nor the secret; this is the security rule of spec 5.13, so the absence of the value is the assertion).
- [ ] **Step 2: Run** `go test ./internal/upload/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/upload/` row of `AGENTS.md` (the client and the credentials file).
- [ ] **Step 6: Commit** "Add the S3 client and the credentials file of the upload".

### Task 14: The upload

**Files:**
- Create: `internal/upload/upload.go`, `internal/upload/upload_test.go`
- Modify: `internal/publish/publish.go`, `internal/publish/publish_test.go` (export two functions)

**Interfaces:**
- Consumes: Tasks 11, 12 and 13.
- Produces:

```go
// In internal/publish:
// ParseManifest reads the body of a manifest envelope without the signature
// check, for the reasons that FeedSeq gives. readManifest uses it.
func ParseManifest(raw []byte) (feed.Manifest, error)
// FindDrops is findDrops with the shards that a feed retires left out
// (R68, R383). counts maps a shard to its record count now.
func FindDrops(prev feed.Manifest, counts map[string]int64, retired []string) []Drop

// In internal/upload:
var (
	// ErrBucketAhead means the bucket holds a manifest with a higher seq, or
	// the same seq with other bytes, than the local feed (spec 5.11).
	ErrBucketAhead = errors.New("upload: the bucket holds a newer feed than this Mac")
	// ErrPathReused means a file in the bucket has other bytes than the local
	// file of the same path, or has no SHA-256 to compare.
	ErrPathReused = errors.New("upload: a file in the bucket has other bytes at the same path")
	// ErrLocalFeed means the local manifest does not verify, or a local file
	// does not match the size or SHA-256 that the manifest lists.
	ErrLocalFeed = errors.New("upload: the local feed does not match its manifest")
)

type Options struct {
	OutDir      string
	Pub         ed25519.PublicKey // the public key of the signing key
	Grace       time.Duration
	AcceptDrops bool
	Retired     []string
}
type Stats struct {
	Files   int   // files sent with PUT
	Bytes   int64 // the bytes of those bodies
	Deleted int   // files deleted from the bucket
}

// Upload sends the local feed in outDir to the bucket.
func Upload(ctx context.Context, st *store.Store, c *Client, o Options, now time.Time) (Stats, error)

// BucketSeq reads the bucket's manifest through the S3 API and returns its
// seq; ok is false when the bucket has none. The pipeline uses it before the
// sources (Task 15).
func BucketSeq(ctx context.Context, c *Client) (seq int64, ok bool, err error)
```

Rules (spec 5.9 to 5.11, R390, R391), in this order:
1. Read `manifest.json` from `OutDir` and verify it with `Pub`. A manifest that does not verify is `ErrLocalFeed`.
2. GET the bucket's `manifest.json` through the S3 API (never the CDN), parse it with `publish.ParseManifest`. A higher seq, or the same seq with other bytes, is `ErrBucketAhead`. The same bytes mean the manifest is already up.
3. The R68 check against the bucket: `publish.FindDrops(bucket, counts of the local manifest, Retired)`. A drop returns a `*publish.DropError` unless `AcceptDrops`.
4. A row of `uploaded_files` whose `sha256` differs from the hash that the local manifest lists for the same path is `ErrPathReused`, with no request: the manifest must never name a file whose bytes in the bucket differ. For each snapshot and delta that the local manifest names and `uploaded_files` does not hold: read the local file, check its size and SHA-256 against the manifest (else `ErrLocalFeed`), then HEAD. A 404 gets a PUT; after the 200, add the row. An object with the same `x-amz-meta-sha256` only gets the row. The Cloudflare page of the S3 API lists no `x-amz-meta-*` header for PutObject (read on 2026-11-07), so an object without that header is compared by its `ETag`: a single PUT gives the MD5 of the bytes as its ETag, so an ETag equal to the quoted MD5 hex of the local bytes is the same file and only gets the row. Other bytes (another SHA-256, or no SHA-256 and another ETag) is `ErrPathReused`, and the upload stops before the manifest. At most 4 PUTs run at a time.
5. PUT `manifest.json` (when it is not already up), then `SetUploadState`.
6. PUT `changes.atom` when it exists and its SHA-256 differs from `atom_sha256`.
7. `SetUnlisted` with the paths of the uploaded manifest.
8. DELETE each object whose row has `unlisted_at` older than `now - Grace`, then delete its row. A failed DELETE keeps the row, is logged, and does not fail the upload.

Headers on each PUT (spec 5.11): `manifest.json` gets `Cache-Control: public, max-age=300, stale-if-error=86400` and `Content-Type: application/json`; `changes.atom` gets `public, max-age=300` and `application/atom+xml`; snapshots and deltas get `public, max-age=31536000, immutable` and `application/zstd`. No PUT sets `Content-Encoding`: the files are zstd data, and a CDN must not decompress them. Every PUT sets `x-amz-meta-sha256`.

- [ ] **Step 1: Write the failing tests** against the fake S3 server, each with an injected `now`: `TestUploadSendsShardFilesBeforeTheManifest` (the order of the recorded PUTs: every shard file, then `manifest.json`, then `changes.atom`), `TestASecondUploadSendsNoPut` (the count of PUTs is the rule here), `TestAnUploadCutHalfwayKeepsTheOldManifest` (the fake fails the third PUT; the bucket's manifest is the old one and names only files that are there; the next upload finishes and sends only what is missing), `TestUnlistedFilesAreDeletedAfterTheGraceTime` (a table: 47 hours after unlisting, kept; 49 hours, deleted; a file listed again, kept; a failed DELETE, kept with no error), `TestTheBucketAheadIsRefused` (a table: higher seq; same seq with other bytes; same seq and same bytes is no error), `TestAReusedPathIsRefused` (a table: other SHA-256; no SHA-256 metadata and another ETag; no SHA-256 metadata and the ETag of the same bytes only adds the row), `TestTheBucketDropCheckRefusesALoss` (a table: a loss is refused; `AcceptDrops` uploads; a retired shard is not a drop), `TestEachFileGetsItsCacheHeaders` (a table by path, including no `Content-Encoding`), `TestALocalFileWithAWrongHashIsNotUploaded`.
- [ ] **Step 2: Run** `go test ./internal/upload/ ./internal/publish/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once (for example, PUT the manifest before the shards) and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/upload/` row of `AGENTS.md` (order, the tables, the bucket checks, the cleanup after `delete_grace`); the `internal/publish/` row (`ParseManifest`, `FindDrops`).
- [ ] **Step 6: Commit** "Upload the local feed to the bucket in a safe order".

### Task 15: The upload in the run

**Files:**
- Modify: `internal/pipeline/pipeline.go`, `internal/pipeline/pipeline_test.go`, `internal/store/runs.go` (the result constant, if Task 11 did not add it), `docs/conventions/inventory-stays-on-the-mac.md`

**Interfaces:**
- Consumes: Task 14.
- Produces: `Report` gets `Upload upload.Stats`, `UploadDuration time.Duration` and `UploadErr error`. A hook `upload func(...)` in `hooks`, so tests point it at the fake S3 server through `endpoint`.

Rules (spec 5.11, 5.13, R392):
- With `upload.enabled` false, the run builds no S3 client, loads no credentials file and sends no request to any upload endpoint.
- With it true, the run loads the credentials file with the signing key, before any download. A bad file is a fatal error (exit 1).
- Before `BeginRun`, the run reads the bucket's seq (`upload.BucketSeq`). When the store has no run and the local feed folder has no manifest, the store starts after the bucket's seq (`StartAfter`). When the store has runs and its next seq is not above the bucket's seq, the run stops with `upload.ErrBucketAhead`, as "this run would be seq N" does (exit 1). When the bucket cannot be read (a network error or a 5xx), the run logs a warning and goes on: the upload checks again before its first PUT.
- Order: sources, publish, upload, compaction. The upload runs after a publish that succeeded or that returned `ErrCleanup` or `ErrChangelog`. It never runs after a refused or failed publish, or a stopped run.
- An upload error does not stop the run: it sets `Report.UploadErr`, and the compaction still runs, because the local feed is published. The run history gets `ResultNotUploaded` and the upload fields. An upload refused by the bucket drop check sets `Report.Drops` and the result `refused`.
- The convention: the owner approved the pipeline sentence on 2026-11-07. In this commit, replace the first sentence of the requirement of `docs/conventions/inventory-stays-on-the-mac.md` with "The pipeline sends requests only to the source URLs and the upload endpoint in its configuration, with nothing about the Mac; it uploads only the feed files." and keep the rest, including "its HTTP requests carry the `flare-pipeline` User-Agent" (the upload requests carry it too, through `fetch.Send`).

- [ ] **Step 1: Write the failing tests:** `TestUploadDisabledSendsNoRequest` (a fake S3 server that counts requests stays at 0 with the default config; the count is the rule), `TestTheRunUploadsAfterThePublish`, `TestAFailedUploadIsNotUploaded` (the result in the history, `UploadErr`, the compaction ran), `TestNoUploadAfterARefusedPublish`, `TestANewStoreStartsAfterTheBucketSeq`, `TestAStoreBehindTheBucketIsRefusedBeforeTheSources` (no source ran, no seq used), `TestAnUnreadableBucketDoesNotStopTheRun`, `TestABadCredentialsFileFailsBeforeAnyDownload`.
- [ ] **Step 2: Run** `go test ./internal/pipeline/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/pipeline/` row of `AGENTS.md` (the run order with the upload), the convention as above.
- [ ] **Step 6: Commit** "Upload the feed after each publish when the upload is on".

### Task 16: Pipeline CLI: exit code 5 and `flare-pipeline upload`

**Files:**
- Modify: `cmd/flare-pipeline/main.go`, `cmd/flare-pipeline/main_test.go`, `deploy/docker/hourly.sh`, `deploy/README.md`, `README.md`

**Interfaces:**
- Consumes: Task 15.
- Produces: `exitNotUploaded = 5` ("the run published the feed in the local folder, but the upload failed"). A subcommand `upload` with `--config`, `--accept-drops` and `--check`.

Rules (spec 5.13, R392, R393):
- `exitCode`: a usage error first, then a drop refusal (exit 4, also from the upload), then a fatal error (1), then `UploadErr` (5), then a failed source (2), else 0. So 5 wins over 2.
- The run summary gets one line after `manifest seq=` when the upload ran: `upload files=<n> bytes=<b> deleted=<d> duration=<t>`, or `upload error: <error>`. A drop refusal of the upload prints the same `refused:` lines as a refused publish.
- `runs` prints `upload_files=`, `upload_bytes=` and `upload_deleted=` on a run line when the upload ran, and `upload error:` under `--sources` when it failed. A run of an older build shows none.
- `flare-pipeline upload` takes the run lock (exit 3 when a run holds it), loads the config and the credentials, and uploads the current local feed with no run. It exits 0, 1 (fatal), 4 (drop refusal) or 5 (upload failed). It records no run in the history.
- `flare-pipeline upload --check` reads the bucket's manifest through the S3 API, sends a HEAD for each file that it names, prints one line per missing file, and exits 0 when none is missing and 1 when one is. It also prints one line with the number of files that have no `x-amz-meta-sha256`, so the owner learns whether R2 keeps the metadata (then the ETag check of Task 14 does the work). It then prints the three `curl` lines of `docs/QA.md` section 4f for `public_url`, when set. The pipeline sends no request to `public_url`.
- `hourly.sh`: `meaning()` gets `5) echo "the feed was published in the local folder, but the upload failed" ;;`.
- `deploy/README.md`: exit code 5 in the list; a section "Upload the feed to Cloudflare R2" (the `upload` block, the credentials file with mode 600, `flare-pipeline upload`, `--check`, and that the job retries a failed upload at the next run).

- [ ] **Step 1: Write the failing tests:** rows in the `exitCode` table test ("upload failed and a source failed gives 5", "upload drop refusal gives 4"), `TestTheUploadCommandWaitsForTheLock` (exit 3), `TestUploadCheckReportsAMissingFile` (against the fake S3 server through `endpoint`; exit 1 and the path on stdout), a row in the summary test for the upload line, a row in the `runs` test for the upload fields.
- [ ] **Step 2: Run** `go test ./cmd/flare-pipeline/` and see them fail.
- [ ] **Step 3: Implement.** Check `hourly.sh` by hand with `sh -n deploy/docker/hourly.sh`; do not run Docker.
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `cmd/flare-pipeline/` row of `AGENTS.md` (`upload`, `--check`, exit code 5), the `deploy/docker/` row if it names the exit codes, `README.md` section 1 (one short paragraph that points to `deploy/README.md` for the upload).
- [ ] **Step 6: Commit** "Add exit code 5 and the flare-pipeline upload command".

### Task 17: An older seq is not newer

**Files:**
- Modify: `internal/feedsync/feedsync.go`, `internal/feedsync/feedsync_test.go`, `internal/engine/engine.go`, `internal/engine/engine_test.go`, `cmd/flare-engine/sync.go`, `cmd/flare-engine/main_test.go`, `docs/DECISIONS.md` (sections 3 and 5), `docs/superpowers/specs/2026-11-04-flare-engine-design.md` (a dated note under rule 7 only)

**Interfaces:**
- Produces: `Result` gets `NotNewer bool`. `ErrSeqBackward` keeps its name; its doc comment says that it now means "another key that this feed does not accept".

Rules (spec 5.11, owner answer to open question 4, R394, R395):
- `checkSameFeed` returns a separate unexported value for "same feed, lower seq". `syncFrom` then returns at once with `Result{Seq: <the stored seq>, NotNewer: true, Notes: [line]}` and a nil error. The line: "The feed host served an older feed (seq X); Flare kept the data of seq Y."
- On that path the sync applies nothing and does not call `SetFeed`, `SetStoredManifest`, `SetFeedGenerated` or `SetFeedExpires`: the stored data, envelope, validators, seq and expiry stay. It follows no `moved_to` of the older manifest and stores no `next_key` from it. It still calls `MarkShardsNeeded(need, at)` and `SetFeedChecked(at)` when `at` is not zero, because the host answered with a valid signed manifest of this feed.
- A manifest signed by a key that the feed does not accept is still `ErrSeqBackward`, refused as today. `mover.probe` keeps its check `m.Seq < first`: a move target with a lower seq is not followed.
- In the engine, a scan whose sync was "not newer" covers nothing and prunes nothing, as with `--no-sync`, because it did not read the current feed. The note goes into the output `errors`.
- `flare-engine sync` prints the note and exits 0. Its hint "Run sync with --reset" stays only for `ErrSeqBackward`.
- Docs (R395): in `docs/DECISIONS.md` section 5, the line "Refuse a feed whose seq goes backward (`ErrSeqBehindFeed` on the pipeline side). Reset the local state when that occurs." becomes "Refuse a feed signed by a key that the feed does not accept (`ErrSeqBackward`); reset to read it. A lower seq of the same feed is not newer: keep the stored data and say so in the scan (owner, 2026-11-07, feed hosting design 5.11). The pipeline side still refuses a seq that is not after the feed (`ErrSeqBehindFeed`)." Section 3 already has the owner's answers to spec questions 4 and 5 (added with this plan). In the engine design, rule 7 keeps its words, and a note under the list says: "Note (2026-11-07, owner): from feed hosting phase 3, a lower seq of the same feed is not newer; see feed hosting design 5.11." AGENTS.md calls specs dated records, so the rule is not rewritten.

- [ ] **Step 1: Write the failing tests:** `TestAnOlderManifestOfTheSameFeedIsNotNewer` (a table: a lower seq with the same key keeps the stored envelope, validators, seq, generated and expiry, applies no shard, gives the note, and moves `feed_checked`; a lower seq with a key the feed does not accept is `ErrSeqBackward`; an older manifest with a `moved_to` stores no move; an older manifest with a `next_key` stores no key; a 304 is not affected), `TestANotNewerScanCoversNothing` (in `internal/engine`: a stored finding that the scan does not see stays), a row in `cmd/flare-engine/main_test.go` ("sync of an older feed exits 0 and prints the note").
- [ ] **Step 2: Run** `go test ./internal/feedsync/ ./internal/engine/ ./cmd/flare-engine/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests and `go test ./internal/harness/`. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** as in the rules; the `internal/feedsync/` and `cmd/flare-engine/` rows of `AGENTS.md` (an older seq of the same feed is "not newer"; `--reset` only for another key).
- [ ] **Step 6: Commit** "Keep the stored feed when the host serves an older seq".

### Task 18: Upload from the Docker feed service

The owner's feed runs in Docker now (owner, 2026-11-07), so the upload must work from the `pipeline` container. The landmines of `AGENTS.md` about Docker apply in full: never `docker compose up`, `run` or `exec` with the default project, never `make docker-start` or `make docker-rebuild` with the default project, and a container test only with `-p flare-test` and a test `FLARE_SIGNING_KEY` in the scratchpad, removed after.

**Files:**
- Create: `docker-compose.upload.yml`
- Modify: `deploy/docker/pipeline.yaml` (a commented `credentials_file: /run/secrets/r2_credentials`), `deploy/docker/README.md`, `AGENTS.md`

Rules (R396):
- A compose override file adds the secret `r2_credentials` (`file: ${FLARE_R2_CREDENTIALS:-<the owner's path>}`) to the `pipeline` service only. `docker-compose.yml` does not change, so `make docker-start` works with no credentials file: a `file:` secret whose file is missing stops `docker compose up`.
- The owner enables it with `COMPOSE_FILE=docker-compose.yml:docker-compose.upload.yml` in `.env`, and sets `upload.enabled: true` and `credentials_file: /run/secrets/r2_credentials` in the container config.
- The container config is in the image and bind-mounted (R368); the owner turns the upload on in a copy of `deploy/docker/pipeline.yaml` named by `FLARE_PIPELINE_CONFIG`, never in a tracked file. `deploy/docker/README.md` gives the exact lines.
- `flare-pipeline upload` and `upload --check` run in the container with `docker compose exec pipeline flare-pipeline upload` (the run lock is inside the volume, so it waits for the hourly run).
- No container runs in this task. The builder checks the files with `docker compose -p flare-test -f docker-compose.yml -f docker-compose.upload.yml config --quiet`, which reads the files and starts nothing; it sets `FLARE_SIGNING_KEY` and `FLARE_R2_CREDENTIALS` to files in the scratchpad.

- [ ] **Step 1: Implement.**
- [ ] **Step 2: Docs:** `deploy/docker/README.md` gets a section "Upload to Cloudflare R2"; the `Dockerfile, .dockerignore, docker-compose.yml` row of `AGENTS.md` names the override file.
- [ ] **Step 3: Run** `NODE_OPTIONS= make check`.
- [ ] **Step 4: Commit** "Let the Docker feed service upload with a credentials secret".

### Task 19: The build script reads the feed URL of `trust.json`

**Files:**
- Modify: `scripts/build-app.sh`, `AGENTS.md`, `docs/QA.md` (section 4d, the words of steps 1 and 11 only if they become false)

Rules (spec 5.1, R340, R397):
- Today the script knows only `FLARE_FEED_URL` and `feed-url.local`. With neither, it prints "development fallback: the local feed folder", and `--notarize` refuses. Once the controller puts the CDN URL into `internal/feedtrust/trust.json`, both are false: the engine then uses the URL of `trust.json` (R310), and a notarized build may rely on it (the comment of R340 in the script says so).
- New order in `resolve_feed_url`: `FLARE_FEED_URL` (also when set and empty, R338), else `feed-url.local`, else `feed_url` of `internal/feedtrust/trust.json`, read with `plutil -extract feed_url raw -o - internal/feedtrust/trust.json` (macOS reads JSON with `plutil`; an empty or missing value counts as none). A URL from `trust.json` is not passed with `-ldflags`, because the engine reads it itself; the script only prints `<url> (from trust.json)` and uses it for the `--notarize` check.
- With no URL at all, the line stays "development fallback: the local feed folder".
- No test framework for shell exists. Check by hand without a build: run the URL part in a subshell with a temporary copy of `trust.json` that has an empty `feed_url` and one with `https://feed.example/`, for no override, `FLARE_FEED_URL=http://127.0.0.1:8787/` and `--notarize`. Write the results in the commit body. Do not run the full script: it signs and builds.

- [ ] **Step 1: Implement.**
- [ ] **Step 2: Check by hand** as above.
- [ ] **Step 3: Docs:** the `scripts/build-app.sh` row of `AGENTS.md` names the third source of the URL.
- [ ] **Step 4: Run** `NODE_OPTIONS= make check`.
- [ ] **Step 5: Commit** "Let the app build take the feed URL of trust.json".

### Task 20: Phase 3 docs and the owner's check

**Files:**
- Modify: `docs/QA.md` (section 4f, part B, from the list below), `docs/DECISIONS.md` (section 1: the feed hosting row says phases 2 and 3 are built and wait for the owner's steps in section 4f; section 4 item 7 names R387 to R397 and the builder rulings, and says that R394 changes a rule that the owner approved, by the owner's answer of 2026-11-07; section 4 gets the open questions below), `docs/diagrams/pipeline.html` (the upload after the publish, the bucket and the CDN), `docs/diagrams/overview.html` (the CDN between the pipeline and the apps), `docs/diagrams/engine.html` (an older seq is not newer), `docs/superpowers/rulings.md` (R387 to R397 and the builder rulings).

- [ ] **Step 1:** Write part B of section 4f.
- [ ] **Step 2:** Search for lines that are now false: `grep -rn "exit code\|Exit codes\|seq goes backward\|ErrSeqBackward\|source URLs" AGENTS.md README.md docs/*.md deploy/ docs/diagrams/*.html`.
- [ ] **Step 3:** Run `NODE_OPTIONS= make check`.
- [ ] **Step 4: Commit** "Update the docs for the R2 upload".

## Rulings to record

The controller records these in `docs/superpowers/rulings.md`. R380 is the last ruling on 2026-11-07, so this plan's rulings are R381 to R397. Each line: decision; reason; cost if wrong. They are the spec's "my call" items of phases 2 and 3 and the calls of this plan where the code needed one.

- **R381** (Tasks 1, 3): the `kev` shard holds `kev`, `apple_exploited` and `google_exploited`; `epss` holds `epss` and `percentile`; `severity` holds `severity`. A CVE is in a shard only when it has data for it: any of the three notes for `kev`, a value that is not 0 for `epss`, a known level for `severity`. `feed.SignalPart` is the one place of this rule, and `Signal.Severity` has `omitzero`.; an app that asks "do attackers use this?" downloads only `kev`, and one rule in the shared package keeps the pipeline and the engine the same.; Cost if wrong: the name `kev` covers more than CISA's list.
- **R382** (Task 4): the engine stores each part with only the fields of its shard, and the reader joins the parts of a CVE into one `feed.Signal`, with the level `unknown` when a CVE has no `severity` part, so the joined signal equals the legacy signal.; a field in the wrong shard must not change a finding, and the findings must not change with the split.; Cost if wrong: none known.
- **R383** (Tasks 2, 3): `legacy_signals` is true by default, and the old `signals` shard is published next to the three new ones. When it is false, `signals` is a retired shard: publish leaves it out of the manifest, the R68 check skips it, `store.DropShard` deletes its rows with no change log, and its files go. The retired list is `retiredShards(cfg)` in `internal/pipeline`.; an app of an older build would see a missing core shard (R36b) and lose KEV until it is rebuilt, and without the retire step the emptied shard would stay listed or make a delta of 86,000 deletes.; Cost if wrong: about 1.1 MB of snapshot and its deltas, and a few seconds a run, during the overlap.
- **R384** (Task 7): a "new KEV entry" in the changelog is a CVE that had no row in the `kev` shard before the run and has one after it. The signals source finds them and stores them in `kev_entered`. A first snapshot of `kev` lists no IDs, and an entry lists at most 50.; the change log of the store keeps only the last state of an ID, so it cannot tell a new entry from a changed one.; Cost if wrong: one small table in `pipeline.db`.
- **R385** (Task 7): `changes.atom` is rendered from the newest 100 rows of a `changelog` table, after the manifest and before the cleanup of old files; its ids are `urn:flare-feed:<16 hex of the key hash>` and `:seq:<n>`, with no host; a failure to write it is logged and does not fail the publish (`ErrChangelog`).; the feed can move (5.2), the manifest is the truth, and a changelog for people must never stop a publish.; Cost if wrong: a seq whose run crashed between the manifest and the row has no entry; a key rotation starts a new feed id.
- **R386** (Task 5): engine schema 6 drops the old `signals` table and its `shard_state` row and keeps every other table; the next sync downloads the three new shards with no `sync --reset`. While the feed does not list them, they are missing, coverage is off (R36b), and severity and KEV come only from the records.; marks and reviews cannot be made again, feed data can.; Cost if wrong: an app built before the pipeline publishes the three shards has no KEV alerts until it does, so the owner updates the pipeline first (spec 5.7).
- **R387** (Task 9): `fetch.Client.Send` sends any method with a byte body, retries a 429 or a 5xx with the same body, never retries another 4xx, and never follows a redirect; `upload_bytes` is the sum of the bodies sent, not a `Metrics` difference.; a signed request must not go to another host, and `Metrics.Bytes` counts only what the client reads.; Cost if wrong: an S3 endpoint that redirects needs a config change to its final address.
- **R388** (Tasks 10, 13): an own SigV4 signer in `internal/upload`, with no new module, path style, region `auto`, signing the host and every header that the request sets, and the real body hash in `x-amz-content-sha256`; the test vectors are copied from the AWS page with `source.txt`.; four calls do not need an SDK, and the manifest already lists each body's hash (spec 5.12).; Cost if wrong: a signing bug shows as a 403 on the first PUT; a few days to switch to minio-go behind the same client.
- **R389** (Tasks 12, 13): the `upload` block is off by default and checked only when on; the endpoint is `https://`, or `http://` only to a loopback host; `delete_grace` is at least 25 hours; the credentials file is read at the start of the run and refused when group or other may read it; no value of it reaches a log, an error or the run history. The owner's `pipeline.local.yaml` gets no `upload` block, so `make feed` never uploads.; this is how `feed.key` is kept, a launchd job cannot answer a keychain prompt, and an agent's live run must not reach the public feed.; Cost if wrong: a process of the owner's user can read the file, as it can read `feed.key`.
- **R390** (Task 14): the bucket is tracked in `uploaded_files` and `upload_state`; a row goes in only after the PUT returns 200; the manifest goes up after every file it names has a row, `changes.atom` after the manifest; a HEAD comes before each new snapshot or delta, and other bytes or no SHA-256 metadata stops the upload (`ErrPathReused`); an object leaves the bucket `delete_grace` after the uploaded manifest stops naming it, and a failed DELETE only waits for the next run.; a reader that gets the new manifest finds every file, an immutable cache keeps a wrong file for a year, and a listing of the bucket is slow and costs Class A operations.; Cost if wrong: one extra PUT after a crash, one HEAD per new file, and a file deleted by hand is found only by `upload --check`.
- **R391** (Task 14): before the first PUT, the upload reads the bucket's manifest through the S3 API without the signature check; a higher seq, or the same seq with other bytes, is `ErrBucketAhead`; the R68 check also runs against the bucket's counts, skips retired shards, and refuses with exit 4 unless `--accept-drops`.; a restored or new `pipeline.db` can repeat a seq, and the local check sees nothing when the local folder has no manifest.; Cost if wrong: the same as R68 today.
- **R392** (Tasks 11, 15, 16): the run is sources, publish, upload, compaction; with the upload on, the run reads the bucket's seq before `BeginRun`, a new store starts after it (`StartAfter`), a store with runs that is behind it stops with exit 1, and a bucket that cannot be read only gives a warning; a failed upload is the result `not_uploaded` and exit code 5, which wins over 2; a drop refusal of the upload is `refused` and exit 4; the compaction runs after a failed upload.; the local feed is published either way, the history follows the exit code (R299), and an R2 outage must not stop the local publish.; Cost if wrong: a run with a failed source and a failed upload shows only as 5.
- **R393** (Task 16): `flare-pipeline upload` takes the run lock, uploads the current local feed and records no run; `--check` sends a HEAD for each file of the bucket's manifest, exits 1 when one is missing, and prints `curl` lines for `public_url`; the pipeline never sends a request to `public_url`.; the owner needs a first upload with no run and a check after it, and the approved convention names only the source URLs and the upload endpoint.; Cost if wrong: the CDN side is checked only by the owner's `curl`.
- **R394** (Task 17): a manifest of the same feed with a lower seq is "not newer": the sync applies nothing, keeps the stored data, envelope, validators, seq and expiry, follows no move and stores no key from it, still marks the needed shards and `feed_checked`, and gives one note; that scan covers nothing and prunes nothing. Another key stays `ErrSeqBackward`. This is the owner's answer of 2026-11-07 to spec question 4, and it changes the approved rule of engine design section 8 rule 7 and `docs/DECISIONS.md` section 5.; a normal cache delay must not fail the scan of every app after each publish; the host did answer, so the Health tab must not say that Flare could not read the feed.; Cost if wrong: a real rollback of the feed is not loud: the scans show the note, and the Health tab says the data is outdated after the expiry; a shard that a scan newly needs waits for the next read of the current manifest.
- **R395** (Task 17): the rule change goes into `docs/DECISIONS.md` section 5 as new words, and into the engine design as a dated note under rule 7, not as a rewrite.; `AGENTS.md` calls specs dated records.; Cost if wrong: none.
- **R396** (Task 18): the upload from Docker uses a compose override file with the secret `r2_credentials`, enabled through `COMPOSE_FILE` in `.env`; `docker-compose.yml` does not change.; a `file:` secret whose file is missing stops `docker compose up`, which would break `make docker-start` for an owner without R2.; Cost if wrong: one more file to keep in step with `docker-compose.yml`.
- **R397** (Task 19): `scripts/build-app.sh` takes the feed URL from `FLARE_FEED_URL`, else `feed-url.local`, else `feed_url` of `internal/feedtrust/trust.json` (read with `plutil`); a URL from `trust.json` is only printed and checked by `--notarize`, not passed with `-ldflags`.; once the CDN URL is in `trust.json`, the script must not print "development fallback" for a build that reads the CDN, and a notarized build may rely on `trust.json` (R340).; Cost if wrong: `plutil` reads JSON only on macOS, which is the only place the script runs.

## Owner "please verify" list (for `docs/QA.md`, new section 4f)

Task 8 copies part A, and Task 20 copies part B, into `docs/QA.md` section 4f, "Feed hosting phases 2 and 3, please verify". No agent does these steps.

### Part A: the signals split and the changelog (phase 2)

Spec 5.7 sets the order: the pipeline with the split runs first, and keeps `signals`; then the new app is built. The steps are for the Docker feed service, which runs the owner's feed (2026-11-07). Run them in the repo folder. `<port>` is `FLARE_FEED_PORT` of `.env` (9787 on the owner's Mac; 8787 when `.env` does not set it).

1. Before the update, save what the installed app sees:

   ```sh
   eng=/Applications/Flare.app/Contents/MacOS/flare-engine
   db=~/Library/Application\ Support/Flare/engine/engine.db
   "$eng" last | jq -S '[.findings[], .marked[] | {key, severity: .severity.level, kev: (.kev != null), apple_exploited, google_exploited, epss, percentile, tier}] | sort_by(.key)' > ~/flare-before.json
   sqlite3 -readonly "$db" "select count(*) from marks"
   ```

2. Update the pipeline first: `git pull`, then `make docker-rebuild`. It builds the image with the new code and makes new containers; the first run starts at once. Follow it with `docker compose logs -f pipeline` until the line `flare-hourly: run ended with exit code 0`.
3. `docker compose exec pipeline flare-pipeline runs --limit 1` shows that run as `published`. The first run with the split adds the three new shards; that is not a drop.
4. The manifest lists the three new shards and the old one:

   ```sh
   curl -s http://127.0.0.1:<port>/manifest.json | jq -r .body | base64 -d | jq '.shards | with_entries(select(.key == "kev" or .key == "epss" or .key == "severity" or .key == "signals")) | map_values(.records)'
   ```

   `signals` has about as many records as before (86,674 on 2026-11-07). `kev` has about the number of CISA KEV entries plus the Apple and Google notes (about 1,500). `epss` and `severity` each have fewer records than `signals`.
5. The old app still works. Press "Scan now" with the installed app, before you build the new one. The Health tab shows no missing shard.
6. `curl -s http://127.0.0.1:<port>/changes.atom | xmllint --noout -` prints nothing. `curl -s http://127.0.0.1:<port>/changes.atom | head -40`: the newest entry names the seq of step 3 and has the lines "kev: new snapshot, … records", "epss: new snapshot, …" and "severity: new snapshot, …".
7. Build the new app with the address of the Docker feed: `FLARE_FEED_URL=http://127.0.0.1:<port>/ make app`, then `make install`. Press "Scan now" once. Do not run `flare-engine sync --reset`. The scan finishes with no error about the feed.
8. The database was upgraded and kept its marks: `sqlite3 -readonly "$db" "pragma user_version"` prints 6, and `select count(*) from marks` gives the number of step 1.
9. `"$eng" last | jq '{missing, stale, errors}'` shows no `kev`, `epss`, `severity` or `signals`.
10. Run the command of step 1 again into `~/flare-after.json`, and `diff ~/flare-before.json ~/flare-after.json`. There is no difference, unless a publish between the two scans changed a record or a signal. Tell the agent about any difference that you cannot explain from the feed.
11. Your other Mac: when it runs a Flare app, update that app too (step 7). Then answer "Open questions", item 3.

### Part B: Cloudflare R2 (phase 3)

These need your Cloudflare account. Do them in this order. The Wrangler commands are from the Cloudflare docs of 2026-11-07 (`developers.cloudflare.com/workers/wrangler/commands/r2/`).

1. **Decide first.** The domain and host name of the feed ("Open questions", item 2). The domain must be a zone in the same Cloudflare account as the bucket. The license check of the sources ("Open questions", item 1) must be done before a build that other people use carries the feed URL.
2. **Log in:** `npx wrangler login`, then `npx wrangler whoami`. Note the account ID that it prints.
3. **Bucket:** `npx wrangler r2 bucket create flare-feed`. An optional location hint (`--location <hint>`) is honored only when the bucket is first made.
4. **Custom domain:** in the dashboard, open the zone of your domain and copy its Zone ID from the Overview page. Then run `npx wrangler r2 bucket domain add flare-feed --domain feed.<your domain> --zone-id <zone id> --min-tls 1.2`. It asks you to confirm. `npx wrangler r2 bucket domain list flare-feed` shows the domain; its status goes from Initializing to Active within a few minutes.
5. **No r2.dev address:** `npx wrangler r2 bucket dev-url get flare-feed` says that the r2.dev URL is disabled. If it is enabled, run `npx wrangler r2 bucket dev-url disable flare-feed` (it asks you to confirm).
6. **Cache Rule** (dashboard, the zone of the domain, Caching, Cache Rules, Create rule): the field Hostname equals `feed.<your domain>`; Cache eligibility "Eligible for cache"; Edge TTL "Use cache-control header if present, use default Cloudflare caching behavior if not". Without this rule, the CDN does not cache `.json` and `.atom` (it caches `.zst` by extension), so every manifest request reaches R2 (spec 5.14).
7. **Token** (dashboard, R2 object storage, API Tokens, Manage, Create Account API token): permission "Object Read & Write", scoped to the bucket `flare-feed` only. Copy the Access Key ID and the Secret Access Key; the dashboard shows the secret only once. Write them into the credentials file:

   ```sh
   cd ~/Library/Application\ Support/flare-pipeline
   (umask 077; printf 'access_key_id=%s\nsecret_access_key=%s\n' '<id>' '<secret>' > r2.credentials)
   ls -l r2.credentials
   ```

   `ls` shows `-rw-------`. Keep the file out of the repo and never paste its values into a chat with an agent.
8. **Config of the Docker service:** follow `deploy/docker/README.md`, "Upload to Cloudflare R2" (Task 18): a copy of `deploy/docker/pipeline.yaml` outside the repo with the `upload` block (`enabled: true`, `account_id`, `bucket: flare-feed`, `public_url: https://feed.<your domain>/`, `credentials_file: /run/secrets/r2_credentials`), named by `FLARE_PIPELINE_CONFIG` in `.env`, and `COMPOSE_FILE` and `FLARE_R2_CREDENTIALS` in `.env` for the override file. Then `make docker-rebuild`. Do not add the block to `pipeline.local.yaml` (R389). The first run after the rebuild uploads the feed.
9. **The first upload:** `docker compose logs -f pipeline` shows the run with an `upload files=` line and `flare-hourly: run ended with exit code 0`. Then `docker compose exec pipeline flare-pipeline upload --check` exits 0 with no missing file, and prints how many files have no `x-amz-meta-sha256` (tell the agent the number; 0 means that R2 keeps the metadata).
10. **Check with curl** (the `--check` run prints these lines with your host):

    ```sh
    curl -sI https://feed.<your domain>/manifest.json
    # 200, cache-control: public, max-age=300, stale-if-error=86400, an etag, cf-cache-status
    curl -s -o /dev/null -w '%{http_code}\n' -H 'If-None-Match: <etag from above>' https://feed.<your domain>/manifest.json
    # 304
    curl -sI https://feed.<your domain>/shards/mapping/<a snapshot name from the manifest>
    # cache-control: public, max-age=31536000, immutable; content-type: application/zstd; no content-encoding
    # a second call shows cf-cache-status: HIT
    ```

11. **Engine check with a temporary data folder** (never the real engine database): `make engine`, then `bin/flare-engine sync --feed https://feed.<your domain>/ --data "$(mktemp -d)"`. It prints the feed seq of the bucket and the shards it downloaded, with no error.
12. **The hourly run uploads.** After the next run, `docker compose exec pipeline flare-pipeline runs --limit 1` shows `published` with `upload_files=` and `upload_bytes=`. `curl -s https://feed.<your domain>/manifest.json | jq -r .body | base64 -d | jq .seq` shows the new seq within 5 minutes.
13. **A failed upload:** set `bucket: flare-feed-wrong` in your config copy and run `make docker-rebuild`. The log of the run that starts shows `upload error:` and `flare-hourly: run ended with exit code 5 (the feed was published in the local folder, but the upload failed)`, `runs` shows `not_uploaded`, and `curl -s http://127.0.0.1:<port>/manifest.json` still has the new seq. Set the bucket back and run `make docker-rebuild`; that run uploads what is missing.
14. **Cleanup after 48 hours:** two days later, `docker compose exec pipeline flare-pipeline runs --limit 30` shows runs with `upload_deleted=` above 0, and `upload --check` still exits 0.
15. **Older seq is not newer** (needs no Cloudflare): build the app as usual and press "Scan now" twice within 5 minutes of a publish. No scan fails with "older than the stored feed". If the CDN served the older manifest, the Health tab shows one line "The feed host served an older feed (seq X); Flare kept the data of seq Y." and the next scan has no such line.
16. **Embed the address:** tell the agent the feed URL. The controller puts it into `internal/feedtrust/trust.json` ("Execution notes"). Remove `feed-url.local` from the repo folder (it exists on the owner's Mac on 2026-11-07), then run `make app` with no `FLARE_FEED_URL`: the script prints the URL `(from trust.json)`. Run `make install` and press "Scan now": the Health tab says "Feed: feed.<your domain>". The change of address needs no reset, because it is the same feed with the same key. Another way, for an app that still reads `127.0.0.1:<port>`: set `moved_to: https://feed.<your domain>/` in your config copy and run `make docker-rebuild`; that app moves at its next scan.
17. **Cost:** after a week, check the R2 usage page (Class A and Class B operations, storage) against spec 5.14. Check the R2 prices of that day.

Tell the agent what looks wrong.

## Open questions for the owner

1. **Source licenses** (spec question 3). Who checks the license of each source before the feed goes public? Recommendation: check before a build that other people use carries the feed URL; until then, the bucket may hold the feed for your own apps only. The code does not need the answer.
2. **Feed host** (spec question 6). Which domain and host name? It is config (`public_url`, then `trust.json`); the code does not need it.
3. **When does the `signals` overlap end?** Recommendation: set `legacy_signals: false` in your configs after part A of section 4f passes on every Mac that runs Flare, and before the first public upload, so the public feed never carries the old shard. A later change then makes false the default and deletes the legacy path of the signals source.

## Execution notes

- Phase 2 first. Tasks 1 and 2 start together. Task 4 can start after Task 1, next to Tasks 2 and 3. Task 5 follows Task 4. Task 7 can run next to Tasks 4 to 6, because it touches only the pipeline side. Task 6 needs Tasks 3 and 5. Task 8 ends phase 2.
- The owner's part A of section 4f can run after Task 8 is on `main`. Phase 3 code does not wait for it, but Task 20 should say whether part A passed.
- Phase 3: Tasks 9, 10, 11, 12, 17 and 19 start together after Task 8. Before Task 10, the controller gives the builder the folder with the 12 files of the three test suite vectors (Task 10 rules). Then 13, 14, 15 and 16 run in this order. Task 18 runs after Task 16. Task 20 ends phase 3.
- After the owner's part B steps 1 to 14 pass, the controller (not a builder) puts the feed URL into `feed_url` of `internal/feedtrust/trust.json`, updates the `internal/feedtrust/` row of `AGENTS.md` (a build with no override now reads the CDN, not the local folder; the development fallback is used only when `trust.json` has no URL; Task 19 made the build script print and check that URL), runs `NODE_OPTIONS= make check`, and commits "Embed the feed URL of the CDN". Then the owner does step 16.
- Each task ends with the full gate: `NODE_OPTIONS= make check`.
- No task runs the app, the pipeline, `serve`, Docker containers, Wrangler or a real upload, and no task runs the engine against the owner's data folder. The owner does the steps of section 4f.
