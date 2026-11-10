# Feed Noise Filters and Smaller Shards Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the pipeline leaves out the OSV data that can never apply on a Mac or that the source rates as not mattering (A), and publishes the same findings in fewer bytes (B); the engine lists what the filters hide and does not count a thing that left because of a filter as done.

**Architecture:** the filters sit in the OSV conversion (`internal/osvjson`), with one list of left-out source names in `internal/feed` that the engine's image scan also reads. The conversion becomes `ConvertFull` (with the filters) then `Slim` (B2: listed versions that the ranges prove are dropped, with the matcher's own range check; B3: the compact form of a malicious record). The signals source splits `epss` and `severity` by the shards that reference each CVE (B1); the engine syncs the distro signal shards only for a distro ecosystem and expands a compact record when it reads it. The signed manifest carries a `filters` stamp, and the engine records no done rows on the first scan after it changes.

**Tech Stack:** Go (SQLite through `internal/store` and `internal/edb`, zstd through `internal/feed`, `osv-scalibr/semantic` through `internal/version`); Swift 6.1 is only verified, not changed.

**Spec:** `docs/superpowers/specs/2026-11-09-feed-noise-filters-design.md` (approved by the owner on 2026-11-10). Read it with this plan.

## Global Constraints

- **This plan starts after the final review of the app guidance** (design section 3). Before Task 1, check with `git log --oneline` that commit `d9195f2` ("Fix the findings of the final review of the app guidance") is on `main`. If it is not, stop and tell the controller.
- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. This plan touches most: `hide-only-on-evidence.md`, `doubt-means-not-sure.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`, `tests-check-meaning-not-words.md`, `tests-sit-beside-the-code.md`, `comments-explain-why.md`, `one-change-at-a-time.md`, `docs-in-simple-english.md`, `inventory-stays-on-the-mac.md`.
- **Hide only on evidence.** Every filter reads a fact of the source record (ecosystem, source package name, Debian `urgency`, the Alpine fix event). No filter guesses. A real flaw with no fix stays.
- **B changes bytes, never results.** After B, the engine gives the same findings, keys, confidence, reasons, tiers and actions for the records that stay. Task 9's proof test must stay green through Tasks 10 and 11.
- Exact values from the design:
  - Kernel pattern (Debian): `^linux(-[0-9]+\.[0-9]+)?$`, exact. `linux-ftpd`, `linux-atm`, `linuxptp` and `linux-pam` stay.
  - Debian sources left out: `intel-microcode`, `amd64-microcode`, `firmware-nonfree`, `shim`, `zfs-linux`, `nvidia-open-gpu-kernel-modules`. Kept: `qemu`, `xen`, `grub2`, `edk2`, `nvidia-graphics-drivers`.
  - Alpine kernels left out: `linux-lts`, `linux-grsec`, `linux-virt`, `linux-edge`, exact. `linux-pam` and `linux-headers` stay.
  - Debian urgency left out: `unimportant` only. `end-of-life` and `not yet assigned` stay.
  - Alpine fix left out: an entry whose only fix event is `fixed: 0-r0`.
  - Ubuntu: nothing is filtered (design 5b).
  - New shard names: `epss-debian`, `severity-debian`, `epss-alpine`, `severity-alpine`. `kev` stays one shard.
  - New reason code: `source_left_out`.
- Final constant values at the end of the plan: OSV `converterVersion` 4, `feed.FilterSet` `"1"`, engine `cacheVersion` 24.
- The engine output stays additive: no field changes name or type, the schema stays 3, and the only new string value is the reason `source_left_out`. The feed contract changes only as Tasks 5, 7 and 11 say.
- No test uses the network. Clocks are injected. The measurement tool (Task 1) reads only the committed sample and, when you set `FLARE_MEASURE_OSV`, the pipeline's OSV cache, read-only.
- Landmines (`AGENTS.md`): never run the pipeline against the real feed (no `make feed`, no `flare-pipeline run` with the owner's config, no `make docker-start` or `make docker-rebuild`), never start Docker services with the default project, never run the installed app or `make install`, never touch the owner's buckets, feed domain or GitHub secrets. The owner's checks are `docs/QA.md` section 4m (Task 12).
- Verification before each commit, all three: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`.
- Each task is one commit on `main`: `git add <exact files>`, a plain English message, no `Co-Authored-By` line, no AI attribution. A task with a size effect writes its numbers in the commit body under "Measured:"; Task 12 copies them into the report.
- Rulings R519 to R530 (below) are this plan's builder calls. Task 12 writes them to `docs/superpowers/rulings.md`; until then cite them in code comments by number.

## Review Focus

1. **A record that names a kernel and a real package.** A Debian record with a `linux` entry and an `openssl` entry in the same release keeps the record with the `openssl` entry only, in the same shard. Test: Task 3, row "kernel entry beside a real package".
2. **A CVE that moves between `epss` and `epss-debian`.** On the first split publish, an engine applies a `del` in `epss` and a `put` in `epss-debian` for the same CVE, in either order. The joined signal keeps its EPSS score. Test: Task 7, `TestACVEThatMovesFromEPSSToEPSSDebianKeepsItsScore`.
3. **An installed version written otherwise than a dropped listed version.** A PyPI entry lists `1.0` and its range proves it, so B2 drops it; an installed `1.0.0` must still match, certain. Test: Task 10, row "PyPI 1.0.0 against a dropped 1.0" of `TestTheTrimmedEntryAnswersEveryVersionAsTheFullEntry`.
4. **An image with a kernel, its headers and a kernel tool.** One `kernel_headers` entry and one `source_left_out` entry for the image, no `linux` component, and the other packages still checked. Test: Task 6, row "kernel image and tools beside the headers".
5. **The scan right after the filter set changes.** A thing whose findings all left gets no done row; the next scan with the same stamp counts done things again; a `sync --reset` (empty stamp) is also a change. Test: Task 5, `TestAThingThatLeavesWhenTheFilterSetChangesIsNotDone`.

## Rulings this plan makes (Task 12 writes them)

- **R519.** The OSV source keeps a converter version in its state, as `cvelist` does (R427). `State.Extra` was a bare JSON array of the IDs at the cursor; it becomes `{"at_cursor":[...],"converter_version":N}`. A bare array reads as version 1. A version that differs from the code makes the run full, which downloads `all.zip` of each OSV ecosystem again (there is no cached baseline as in `cvelist`), so the first run after the change is long. Cost if wrong: one full OSV run more than needed.
- **R520.** The filters sit in `osvjson.ConvertFull`, per affected entry, before the record is built: an entry that a filter removes is skipped, and a record with no entry left for a shard gives no record for that shard, so the sweep (full run) or the shard delete (incremental run) removes the stored copy. The Alpine rule: the entry has no `versions` list, exactly one `fixed` event in all its ranges, that event is `0-r0`, and it has no `last_affected` or `limit` event. A Debian `ecosystem_specific` block that does not parse counts as no urgency (the entry stays). The exact pattern leaves `linux-2.6.24` (8 old entries), `linux-latest-*` and `linux-tools` in the feed. Cost if wrong: a few old kernel entries stay.
- **R521.** The filter stamp: `feed.FilterSet` is `"1"` and goes into the signed manifest as `filters`. The engine stores it in `feed_meta` (`feed_filters`) at each applied sync, and `SaveThings` stores the stamp of the things in `cache_meta` (`things_filters`) in the same transaction as `things_rules`. A difference makes the scan record no done rows, as a rules change does (R471). A `sync --reset` clears the stamp, which counts as a change once. Raise `FilterSet` with every change of `feed.LeftOutSource` or of a filter in `internal/osvjson`, together with the OSV converter version. Cost if wrong: one scan with no done rows.
- **R522.** `store.CVEFacts` gets `Shards`, the sorted record shards whose records name the CVE. A CVE with none (it is only in KEV) gets its `kev` row and no `epss` or `severity` row, and NVD does not look it up. The legacy `signals` shard keeps its old rule. Cost if wrong: an app of an older build loses nothing; a KEV CVE that a later record names gets its rows at that run.
- **R523.** The image scan lists each package whose source `feed.LeftOutSource` names, once per image, with the reason `source_left_out` and the sorted binary names in the entry name, after the kernel headers rule (R517), which keeps its reason. This changes R517: a real kernel package (`linux-image-*`) is no longer matched. `cacheVersion` is 24 so every image is read again. Cost if wrong: a kernel tool flaw is listed, not matched.
- **R524.** The split signal shards: a CVE goes to `epss` and `severity` when a record of a shard with no distro names it; to the `-debian` pair when only `debian-*` shards name it; to the `-alpine` pair when only `alpine-*` shards name it; to both distro pairs when only Debian and Alpine shards name it. An Ubuntu shard counts as no distro (design 5b). `kev` is not split. Cost if wrong: a CVE named by Debian and Alpine costs two rows.
- **R525.** The engine syncs the `-debian` pair for any `Debian:*` ecosystem and the `-alpine` pair for any `Alpine:*` ecosystem. A distro signal shard is never core: a stale one keeps the stored findings of that distro's ecosystems (as a stale package shard does, R36), and a missing one (the feed does not list it: an older feed holds those CVEs in `epss` and `severity`, or the feed has none) changes no coverage. `PruneShards` drops one only with `withDistro`. The test feed moves the Alpine-only CVE `CVE-2024-99302` to the `-alpine` pair; it has no Debian-only CVE, so the `docker-images` case lists the `-debian` pair as missing. Cost if wrong: a stale distro signal shard keeps some fixed image findings one scan longer.
- **R526.** The real-shaped sample is `testdata/golden/pipeline/sample/`: about 150 public OSV records picked from the pipeline's OSV cache by shape, one per line, under the licenses that `NOTICE.md` names. The measurement tool is `TestMeasureConvertedShards`, which skips unless `FLARE_MEASURE=1` and writes nothing. Cost if wrong: the sample misses a shape, and the guard test in Task 1 names it.
- **R527.** The proof of B is `TestTheSlimFeedGivesTheSameFindingsAsTheFullFeed` in `internal/finding`. It applies the golden feed and the sample to two engine databases, one in the full form and one in the slim form, makes one component for each version that an entry names, and compares the whole finding JSON of `match.MatchAll`, `edb.Signals` and `finding.Build`. Cost if wrong: a shape outside the sample is not proven.
- **R528.** B2 lives in `match.TrimCoveredVersions`, beside `Affects`, so it can never use a looser compare than the matcher. `internal/osvjson` imports `internal/match`; that adds `internal/edb`, `internal/inventory`, `internal/version` and `osv-scalibr/semantic` to the pipeline binary (SQLite is already in it). Cost if wrong: a later split of the range check into a leaf package.
- **R529.** The compact malicious form: `"compact":true`, and the record leaves out `summary`, `severity`, the `action` of its one entry and the first ref, each only when it equals the derived value. `Record.Severity` and `Affected.Action` get `omitzero`; every full record of the OSV and CVE List converters has both set, so its bytes do not change; a record of another source (`nodejs`, `sofa`, `homebrew`) with a zero `action` or `severity` would get a new hash once, which costs one delta line and nothing else, because an engine reads a missing field as the same zero value. The engine expands a compact record in `edb.decodeRecord`, so the engine database stays small too and every reader sees the full record. An engine built before this reads a compact record with an empty title and severity (design section 6, accepted). Cost if wrong: an older engine shows empty malicious findings until it is rebuilt.
- **R530.** The first filtered publish is made by the Docker service before the CI handover: `make docker-rebuild`, then one `docker compose exec pipeline flare-pipeline run --accept-drops`. `.github/workflows/feed.yml` does not change. If the handover happens first, the `accept_drops` input of design section 3 needs its own task. Cost if wrong: the owner waits for that task.

## File map

| File | Task | Responsibility |
|---|---|---|
| `testdata/golden/pipeline/sample/*`, `internal/osvjson/measure_test.go` | 1 | The real-shaped sample, its guard test, the measurement tool |
| `internal/source/osv/osv.go` | 2, 3, 10, 11 | The converter version |
| `internal/feed/leftout.go`, `internal/osvjson/osvjson.go`, `testdata/golden/pipeline/osv/*-left-out/` | 3 | The filters |
| `internal/store/store.go`, `internal/source/signals/signals.go`, `internal/source/nvd/nvd.go` | 4 | Signals follow the records |
| `internal/feed/manifest.go`, `internal/publish/publish.go`, `internal/pipeline/pipeline.go`, `internal/feedsync/feedsync.go`, `internal/edb/feedmeta.go`, `internal/edb/things.go`, `internal/engine/things.go` | 5 | The filter stamp |
| `internal/inventory/inventory.go`, `internal/inventory/docker/images.go`, `internal/things/texts.go`, `internal/engine/engine.go` | 6 | Left-out sources in images |
| `internal/feed/shard.go`, `internal/feed/signalparts.go`, `internal/edb/edb.go`, `internal/feedsync/feedsync.go`, `internal/engine/engine.go`, `testdata/golden/feed/seq1/` | 7 | Split signal shards, read side |
| `internal/source/signals/signals.go` | 8 | Split signal shards, write side |
| `internal/osvjson/osvjson.go`, `internal/finding/slimfeed_test.go` | 9 | `ConvertFull`, `Slim`, the proof |
| `internal/match/trim.go`, `internal/osvjson/osvjson.go` | 10 | B2 |
| `internal/feed/compact.go`, `internal/feed/types.go`, `internal/osvjson/osvjson.go`, `internal/edb/edb.go` | 11 | B3 |
| `AGENTS.md`, `internal/publish/NOTICE.md`, `docs/DECISIONS.md`, `docs/QA.md`, `docs/superpowers/rulings.md`, `docs/superpowers/reports/2026-11-10-feed-noise-filters-sizes.md`, `deploy/docker/README.md`, `deploy/ci/README.md`, `docs/diagrams/pipeline.html`, `docs/diagrams/engine.html` | 12 | Docs |

### Task 1: The real-shaped sample and the measurement tool

**Files:**
- Create: `testdata/golden/pipeline/sample/Debian.jsonl`, `Alpine.jsonl`, `npm.jsonl`, `PyPI.jsonl`, `Go.jsonl`, `why.txt`
- Create: `internal/osvjson/measure_test.go`

**Interfaces:**
- Produces: the sample files (one upstream OSV record per line, compact JSON, the file name is the ecosystem base); `measure_test.go` holds `const sampleDir = "../../testdata/golden/pipeline/sample"` and `func readSample(t testing.TB) map[string][]Vuln` (base to records, file order), which later tasks in `internal/osvjson` reuse; Task 9 reads the files itself.

- [ ] **Step 1: Pick the sample.** Write a Python script in the scratchpad (not in the repo; run it with `python3 -I`) that reads `~/Library/Caches/flare-pipeline/osv/<Ecosystem>/all.zip` read-only and writes the five files. Keep the total under 600 KB. Pick by shape, each shape at least once:
  - Debian (about 60): records with a `linux` entry, one with `linux-6.12`, one per left-out firmware source of the Global Constraints, one each of `qemu`, `xen`, `grub2`, `edk2`, `nvidia-graphics-drivers`, `linuxptp`, `linux-atm`, `linux-ftpd`; records with an `unimportant` entry next to another urgency; `end-of-life` and `not yet assigned` entries; entries with a `versions` list; `glibc` and `openssl` records over Debian 12 and 13; a DSA and a DLA record.
  - Alpine (about 20): records with a `fixed: 0-r0` entry, `linux-lts`, `linux-grsec`, `linux-pam`, and entries with a `versions` list.
  - npm (about 40): `MAL-` records of each shape (introduced only and no versions; versions only; introduced with versions; two ranges; `last_affected` with versions; introduced and fixed; with 0, 1 and 4 references; with aliases), and 10 `GHSA-` records with a `versions` list.
  - PyPI (about 20): records with long `versions` lists, with pre-release and post versions, one with only a GIT range and a `versions` list, and one `MAL-` record.
  - Go (about 10): `stdlib` records and module records.
- [ ] **Step 2: Write `why.txt`:** the source (the OSV cache of the pipeline, the date), the pick rule above, and that the records keep the licenses that `internal/publish/NOTICE.md` names per ID prefix.
- [ ] **Step 3: Write the guard test** `TestTheSampleHoldsEveryShapeTheProofNeeds` in `measure_test.go`: it parses every line with `Parse` and asserts each shape of Step 1 by a count (for example at least one Debian entry named `linux`, one with `ecosystem_specific.urgency == "unimportant"`, one Alpine entry whose only fix is `0-r0`, one npm `MAL-` record with no references, one PyPI entry with ranges and more than 20 versions). This test runs in every `go test`; it keeps the proof of Task 9 from becoming empty.
- [ ] **Step 4: Run** `go test ./internal/osvjson/ -run TestTheSampleHoldsEveryShapeTheProofNeeds`. Remove one line of the sample, see the test fail, restore it.
- [ ] **Step 5: Write the tool** `TestMeasureConvertedShards`: it skips unless `FLARE_MEASURE=1`. It converts every sample record with `Convert` for each base and, when `FLARE_MEASURE_OSV` names a folder, every `<Ecosystem>/all.zip` in it (read-only, skip withdrawn records, as the source does). Per source (sample or cache) and per shard it logs with `t.Logf`: records, affected entries, listed versions, JSON bytes, and zstd bytes of the put entries sorted by ID through `feed.NewWriter` (the snapshot format). It writes no file.
- [ ] **Step 6: Run the baseline** `FLARE_MEASURE=1 FLARE_MEASURE_OSV=$HOME/Library/Caches/flare-pipeline/osv go test ./internal/osvjson/ -run TestMeasureConvertedShards -v -timeout 30m` (no `-race`). Keep the output; it is the "before" of Task 3.
- [ ] **Step 7: Verify and commit**

```bash
git add testdata/golden/pipeline/sample internal/osvjson/measure_test.go
git commit -m "Add a sample of real OSV records and a tool that measures the converted shards"
```

The body names the baseline numbers of the shards `debian-12`, `debian-13`, `alpine-v3.20` (or the newest Alpine shard), `npm`, `pypi` and `go`, sample and cache.

### Task 2: The OSV converter version

**Files:**
- Modify: `internal/source/osv/osv.go` (`atCursor`, `Sync`, `full`, `incremental`)
- Test: `internal/source/osv/osv_test.go`

**Interfaces:**
- Produces (unexported, used by Tasks 3, 10 and 11): `const converterVersion = 1`; `type stateExtra struct { AtCursor []string "json:\"at_cursor\""; ConverterVersion int "json:\"converter_version,omitempty\"" }`; `func readExtra(raw string) stateExtra` (a bare JSON array fills `AtCursor`; an object is read as is; anything else is the zero value); `func (e stateExtra) converter() int` (0 reads as 1).

- [ ] **Step 1: Write the failing test** `TestOSVConverterVersionChangeForcesFull`, a table with the harness of `osv_test.go`. Each row seeds four records, syncs once, rewrites the stored `Extra`, syncs again and checks whether `all.zip` was requested (the count is the rule here). Rows: "a state from before the field (a bare array)" → incremental; "the current version" → incremental; "another version" (`converterVersion + 1`) → full, and after it the stored state reads back `converter_version == converterVersion`. Add `TestOSVKeepsTheIDsAtTheCursorOfAnOldState`: an incremental run from a bare-array state does not fetch the IDs at the cursor again.
- [ ] **Step 2: Run** `go test ./internal/source/osv/` and see the "another version" row fail.
- [ ] **Step 3: Implement** the names above. In `Sync`, the incremental branch also needs `readExtra(st.Extra).converter() == converterVersion`. `full` and `incremental` write `stateExtra{AtCursor: newestIDs, ConverterVersion: converterVersion}`. The doc comment of `converterVersion` says: raise it with every change to the conversion that changes a record (R519, as R427 for `cvelist`).
- [ ] **Step 4: Run** the package tests; all old tests pass.
- [ ] **Step 5: Verify and commit**

```bash
git add internal/source/osv/osv.go internal/source/osv/osv_test.go
git commit -m "Keep a converter version in the OSV state, so a conversion change converts every record again"
```

### Task 3: The filters (design 4.1 to 4.4b)

**Files:**
- Create: `internal/feed/leftout.go`, `internal/feed/leftout_test.go`
- Modify: `internal/osvjson/osvjson.go` (`Convert`), `internal/source/osv/osv.go` (`converterVersion = 2`)
- Test: `internal/osvjson/osvjson_test.go`
- Create golden cases: `testdata/golden/pipeline/osv/debian-kernel-left-out/`, `debian-firmware-left-out/`, `debian-unimportant-left-out/`, `alpine-fixed-0-r0-left-out/`, `alpine-kernel-left-out/` (each `input.json` from the OSV cache, `why.txt`, `want.json` from `-update`)

**Interfaces:**
- Produces:
  - `func feed.LeftOutSource(ecosystem, name string) bool`: for a `Debian:*` ecosystem, true when `name` matches `^linux(-[0-9]+\.[0-9]+)?$` or is one of the six Debian sources; for an `Alpine:*` ecosystem, true for the four Alpine kernels; false for every other ecosystem, Ubuntu included. Compile the pattern once. The engine (Task 6) calls it with the source name of an image package.
  - `const feed.FilterSet = "1"` with a comment that says when to raise it (R521). Task 5 publishes it.

- [ ] **Step 1: Run the measure tool** (Task 1, Step 6 command) and keep its output as "before".
- [ ] **Step 2: Write the failing tests.** `TestLeftOutSourceNamesOnlyTheSourcesThatNeverApply`, a table: Debian `linux`, `linux-6.12`, `linux-2.6`, each firmware source → true; Debian `linux-ftpd`, `linux-atm`, `linuxptp`, `linux-pam`, `linux-6`, `linux-6.12.1`, `linux-signed-amd64`, `qemu`, `nvidia-graphics-drivers` → false; Alpine `linux-lts`, `linux-grsec`, `linux-virt`, `linux-edge` → true; Alpine `linux-pam`, `linux-headers`, `linux` → false; `Ubuntu:24.04` `linux` → false; `npm` `linux` → false. In `osvjson_test.go`, `TestConvertLeavesOutTheEntriesThatCanNeverApply`, a table of hand-made `Vuln` values, each checks the shards and entries of `Convert`: kernel entry alone → no record; kernel entry beside a real package in the same release → the record with only the real entry (Review Focus 1); kernel entry in `debian-12` and `openssl` in `debian-13` → only the `debian-13` record; each firmware source → no record; `qemu` → kept; `unimportant` → left out; `end-of-life` and `not yet assigned` → kept; an `ecosystem_specific` that does not parse → kept; Alpine `introduced 0, fixed 0-r0` → left out; Alpine `introduced 2021.04.11, fixed 0-r0` → left out; Alpine `fixed 0-r0` and `fixed 1.2-r0` → kept; Alpine `fixed 0-r0` with a `versions` list → kept; Alpine `linux-lts` → left out; Ubuntu `linux` → kept.
- [ ] **Step 3: Run** `go test ./internal/feed/ ./internal/osvjson/` and see them fail.
- [ ] **Step 4: Implement** one filter group at a time, in this order, and run the measure tool after each one, keeping its output: (a) `feed.LeftOutSource` in `Convert` (filters 1, 2 and 4b); (b) the Debian urgency; (c) the Alpine `0-r0` rule. In `osvjson.go` one unexported `leftOut(a Affected) bool` holds the three, read before the record template is built, with a comment that cites `hide-only-on-evidence.md` and R520. Raise `converterVersion` to 2 in `internal/source/osv/osv.go`.
- [ ] **Step 5: Add the golden cases.** Pick one real record of each shape from the cache into `input.json`, write `why.txt` (what is left out and why), run `go test ./internal/osvjson/ -run TestOSVConversionMatchesTheGoldenSet -update`, and read every rewritten `want.json` against its `why.txt`. A case whose entries are all left out has `"Records": {}`. No other `want.json` may change.
- [ ] **Step 6: Run** the package tests; break `leftOut` once (return false), see the rows fail, restore it.
- [ ] **Step 7: Verify and commit**

```bash
git add internal/feed/leftout.go internal/feed/leftout_test.go internal/osvjson/osvjson.go internal/osvjson/osvjson_test.go internal/source/osv/osv.go testdata/golden/pipeline/osv/debian-kernel-left-out testdata/golden/pipeline/osv/debian-firmware-left-out testdata/golden/pipeline/osv/debian-unimportant-left-out testdata/golden/pipeline/osv/alpine-fixed-0-r0-left-out testdata/golden/pipeline/osv/alpine-kernel-left-out
git commit -m "Leave out the OSV entries of kernels, firmware, Debian unimportant flaws and Alpine 0-r0 fixes"
```

The body has one "Measured:" line per filter group: records and zstd bytes of each Debian and Alpine shard, before and after, sample and cache.

### Task 4: Signals follow the records (design 4.5)

**Files:**
- Modify: `internal/store/store.go` (`CVEFacts`, the `CVEFacts` query), `internal/source/signals/signals.go`, `internal/source/nvd/nvd.go` (`candidates`)
- Test: `internal/store/store_test.go`, `internal/source/signals/signals_test.go`, `internal/source/nvd/nvd_test.go`

**Interfaces:**
- Produces: `store.CVEFacts.Shards []string`: the sorted, distinct record shards whose records name the CVE (from `aliases.shard`), nil when only KEV names it. Task 8 reads it.

- [ ] **Step 1: Write the failing tests.** `TestCVEFactsNameTheShardsThatReferenceEachCVE`: a store with a record in `npm` and one in `debian-12` that both alias `CVE-1`, and KEV data for `CVE-2` only; `CVEFacts` gives `CVE-1` with `["debian-12","npm"]` and `CVE-2` with nil. `TestAKEVCVEThatNoRecordNamesGetsOnlyItsKEVRow`: facts with KEV, EPSS and a CNA severity for a CVE that no record names; after `Sync` the `kev` shard has its row and `epss` and `severity` have none; a CVE whose last record leaves at seq 2 loses its `epss` and `severity` rows and keeps `kev`. `TestNVDSkipsACVEThatNoRecordNames`: a KEV-only CVE with no severity is not looked up.
- [ ] **Step 2: Run** the three packages and see the tests fail.
- [ ] **Step 3: Implement.** The query adds `(SELECT group_concat(DISTINCT shard) FROM aliases a WHERE a.cve = f.cve)`, split at `,` and sorted (shard names hold no comma). In `signals.go`, a fact with no `Shards` writes only the `kev` part (and the legacy `signals` shard as before, R522). In `nvd.go`, `candidates` skips a fact with no `Shards`.
- [ ] **Step 4: Run** the tests; break the `signals.go` rule once, see the test fail, restore it.
- [ ] **Step 5: Verify and commit**

```bash
git add internal/store/store.go internal/store/store_test.go internal/source/signals/signals.go internal/source/signals/signals_test.go internal/source/nvd/nvd.go internal/source/nvd/nvd_test.go
git commit -m "Publish EPSS and severity only for CVEs that a record names, and skip the NVD lookup of the others"
```

### Task 5: The filter stamp and no done rows after it changes (design 5b)

**Files:**
- Modify: `internal/feed/manifest.go`, `internal/publish/publish.go` (`Fields`, `Publish`), `internal/pipeline/pipeline.go` (`feedFields`), `internal/feedsync/feedsync.go` (next to `SetFeedExpires`), `internal/edb/feedmeta.go`, `internal/edb/things.go`, `internal/engine/things.go` (`thingStep`)
- Test: `internal/feed/manifest_fields_test.go`, `internal/publish/publish_test.go`, `internal/pipeline/pipeline_test.go`, `internal/feedsync/feedsync_test.go`, `internal/edb/feedmeta_test.go`, `internal/edb/things_test.go` (and every other `SaveThings` call in tests), `internal/engine/things_test.go`

**Interfaces:**
- Consumes: `feed.FilterSet` (Task 3).
- Produces:
  - `feed.Manifest.Filters string` with tag `json:"filters,omitempty"`, in the signed body, next to `Expires`.
  - `publish.Fields.Filters string`: `Publish` copies it into the manifest. `pipeline.feedFields` sets it to `feed.FilterSet`.
  - `func (d *edb.DB) SetFeedFilters(s string) error` (meta key `feed_filters`; `""` deletes it) and `func (d *edb.DB) FeedFilters() (string, error)` (`""` when none). `feedsync` calls `SetFeedFilters(m.Filters)` where it calls `SetFeedExpires`; a "not newer" sync does not.
  - `func (d *edb.DB) SaveThings(put []ThingRow, drop []string, done []DoneRow, rules int, filters string, carry map[string]string) error` writes `things_filters` in `cache_meta` in the same transaction as `things_rules`; `func (d *edb.DB) ThingsFilters() (string, error)` (`""` when none).

- [ ] **Step 1: Write the failing tests.** `TestTheFilterSetIsSignedInTheManifest` (a manifest with `Filters` verifies and reads it back; one without reads `""`); `TestPublishPutsTheFilterSetInTheManifest`; a row in the `feedFields` test that the fields carry `feed.FilterSet`; `TestSyncStoresTheFilterSetOfTheManifest` (seq 1 with `"1"` stores it, seq 2 with none deletes it, a "not newer" answer keeps it); `TestSaveThingsStoresTheFilterStamp`; `TestAThingThatLeavesWhenTheFilterSetChangesIsNotDone`, a table in `internal/engine` (Review Focus 5): things stored with stamp `""` and feed stamp `"1"` → the thing that leaves has no done row and the stamp becomes `"1"`; stored `"1"`, feed `"1"` → a done row; stored `"1"`, feed `""` (after a reset) → no done row.
- [ ] **Step 2: Run** the packages and see the tests fail to build or fail.
- [ ] **Step 3: Implement.** In `thingStep`, the rule of R471 becomes "the rules or the filter stamp differ" (`rules != cacheVersion || stored != feed`), and `SaveThings` gets the feed stamp. Update the comments of `thingStep` and `SaveThings` (R521). Pass `""` in the old `SaveThings` test calls.
- [ ] **Step 4: Run** the tests; drop the stamp compare once, see the engine test fail, restore it.
- [ ] **Step 5: Verify and commit**

```bash
git add internal/feed/manifest.go internal/feed/manifest_fields_test.go internal/publish/publish.go internal/publish/publish_test.go internal/pipeline/pipeline.go internal/pipeline/pipeline_test.go internal/feedsync/feedsync.go internal/feedsync/feedsync_test.go internal/edb/feedmeta.go internal/edb/feedmeta_test.go internal/edb/things.go internal/edb/things_test.go internal/engine/things.go internal/engine/things_test.go
git commit -m "Sign the filter set in the manifest, and count no thing as done on the first scan after it changes"
```

Add to `git add` every other test file whose `SaveThings` call changed.

### Task 6: The engine lists the image packages whose data the feed leaves out (design 4c)

**Files:**
- Modify: `internal/inventory/inventory.go` (`ReasonSourceLeftOut`, `Reasons`), `internal/inventory/docker/images.go` (`componentsFromFS`), `internal/things/texts.go`, `internal/engine/engine.go` (`cacheVersion = 24` and its comment)
- Create fixtures: `internal/inventory/docker/testdata/debian13kerneltools/` (`etc/os-release`, `var/lib/dpkg/status` with `linux-image-6.12.x-amd64`, `linux-perf` and `bpftool` from source `linux`, `linux-libc-dev`, and `openssl`), `internal/inventory/docker/testdata/alpine320kernel/` (`etc/os-release`, `lib/apk/db/installed` with `linux-lts` and `musl`)
- Test: `internal/inventory/docker/docker_test.go`, `internal/things/texts_test.go`

**Interfaces:**
- Consumes: `feed.LeftOutSource` (Task 3).
- Produces: `const inventory.ReasonSourceLeftOut = "source_left_out"`, in `Reasons`.
- Exact sentence in `texts.go`: "Kernel and firmware packages: Flare leaves out their vulnerability data, because a container runs on the host's kernel. Some of these packages are tools that run in a container, such as perf or bpftool. Rebuild the image from a current base image to get their fixes."

- [ ] **Step 1: Write the failing tests.** In `TestComponentsFromImageFS`, change the field `notChecked string` to `notChecked []string` (the sorted reasons) and the rows: "a kernel image is never skipped" becomes "a kernel image is listed as left out" (no component, reasons `kernel_headers` and `source_left_out`); new row "kernel image and tools beside the headers" with `debian13kerneltools` (component `openssl` only, reasons `kernel_headers` and `source_left_out`, Review Focus 4); new row "an Alpine kernel is listed as left out" with `alpine320kernel` (component `musl` only, reason `source_left_out`). `TestLeftOutSourcesAreListedOncePerImageWithTheirNames`: one `source_left_out` entry whose name holds the image ref and `bpftool`, `linux-image-...`, `linux-perf`, sorted, and no header name. Add `ReasonSourceLeftOut` to `TestEveryReasonCodeHasASentence`.
- [ ] **Step 2: Run** `go test ./internal/inventory/... ./internal/things/` and see them fail.
- [ ] **Step 3: Implement.** In the package loop, after `isKernelHeaders`, a package with `feed.LeftOutSource(p.ecosystem, p.name)` adds `p.binary` to a list and is skipped; after the loop one entry per image, as for the headers. Comment: R523, and that this changes R517. Raise `cacheVersion` to 24 with a line in its comment.
- [ ] **Step 4: Run** the tests, then `go test ./internal/engine/ -run TestGolden`; a layer 1 expected file may change only where an image holds a left-out package.
- [ ] **Step 5: Verify and commit**

```bash
git add internal/inventory/inventory.go internal/inventory/docker/images.go internal/inventory/docker/docker_test.go internal/inventory/docker/testdata/debian13kerneltools internal/inventory/docker/testdata/alpine320kernel internal/things/texts.go internal/things/texts_test.go internal/engine/engine.go
git commit -m "List the kernel and firmware packages of an image as not checked, because the feed leaves out their data"
```

The body says: "This changes ruling R517, which the owner approved: a real kernel package (linux-image-*) of an image is no longer matched; it is listed as not checked."

### Task 7: The split signal shards in the feed format and the engine (design 5.1, read side)

**Files:**
- Modify: `internal/feed/shard.go`, `internal/feed/signalparts.go`, `internal/edb/edb.go` (`prunable`, `PruneShards`, `clearShard`, `applyEntry`), `internal/feedsync/feedsync.go` (`NeededShards`), `internal/engine/engine.go` (`findingCoverage`, `coverage` comments)
- Modify test data: `testdata/golden/feed/seq1/epss.jsonl`, `severity.jsonl` (remove `CVE-2024-99302`), create `testdata/golden/feed/seq1/epss-alpine.jsonl`, `severity-alpine.jsonl` (its two parts), `testdata/golden/feed/README.md` (layout line), `testdata/golden/layer1/docker-images/expected.json` (`missing`)
- Test: `internal/feed/feed_test.go`, `internal/feed/signalparts_test.go`, `internal/edb/signalparts_test.go`, `internal/edb/edb_test.go`, `internal/feedsync/feedsync_test.go`, `internal/engine/engine_test.go`

**Interfaces:**
- Produces in `internal/feed` (Tasks 8 and 9 use them):
  - `const ShardEPSSDebian = "epss-debian"`, `ShardSeverityDebian = "severity-debian"`, `ShardEPSSAlpine = "epss-alpine"`, `ShardSeverityAlpine = "severity-alpine"`; `const DistroDebian = "debian"`, `DistroAlpine = "alpine"`; `var DistroSignalShards = []string{ShardEPSSDebian, ShardSeverityDebian, ShardEPSSAlpine, ShardSeverityAlpine}`.
  - `func SignalBase(shard string) string`: `kev`, `epss` or `severity` for those and for the four distro shards; `""` for any other shard.
  - `func SignalShard(base, distro string) string`: `("epss", "")` → `epss`, `("epss", "debian")` → `epss-debian`; `kev` ignores the distro.
  - `func DistroOfShard(recordShard string) string`: `debian-12` → `debian`, `alpine-v3.20` → `alpine`, any other → `""`.
  - `func SignalHomes(recordShards []string) []string`: nil for none; `[""]` when any shard has no distro; else the sorted distinct distros (R524).
  - `func SignalShardsFor(ecosystem string) []string`: `Debian:*` → the `-debian` pair, `Alpine:*` → the `-alpine` pair, else nil.
  - `SignalPart` and `MergeSignalPart` switch on `SignalBase(shard)`.
- Engine: `NeededShards` adds `SignalShardsFor(e)` for each ecosystem; `applyEntry` and `clearShard` treat every shard with a `SignalBase` as a signal shard; `prunable` is false only for `kev`, `epss`, `severity`, `mapping`, `eol`, `apps` and `flare-*`; `PruneShards` without `withDistro` keeps a distro signal shard; `findingCoverage` treats a stale distro signal shard as stale for every stored finding whose ecosystem gives that shard in `SignalShardsFor`, and ignores one that is only missing (R525). Today the caller passes `gaps` (`internal/engine/engine.go:542`), which merges the stale map with the missing shards under the value "not in the feed"; change it to `findingCoverage(place func(area, path string) bool, stale map[string]string, missing []string)`, so the rule can tell them apart, and keep the package shard rule of R36 for both.

- [ ] **Step 1: Write the failing tests.** `TestSignalBaseNamesTheFieldsOfEachSignalShard` (rows for the seven signal shards, `signals`, `npm`, `debian-12`); `TestSignalHomesPutsACVEWhereEveryReaderFindsIt` (rows: none → nil; `npm` → `[""]`; `debian-12`, `debian-13` → `["debian"]`; `alpine-v3.20` → `["alpine"]`; `debian-12`, `alpine-v3.20` → `["alpine","debian"]`; `debian-12`, `npm` → `[""]`; `ubuntu-24.04` → `[""]`; `debian-12`, `homebrew` → `[""]`); `TestSignalShardsForADistroEcosystem`; rows in the `SignalPart` and `MergeSignalPart` tests for `epss-debian` and `severity-alpine`. In `edb`: `TestADistroSignalShardJoinsLikeItsBase`; `TestACVEThatMovesFromEPSSToEPSSDebianKeepsItsScore` with both apply orders (Review Focus 2); `TestASnapshotOfEPSSDebianLeavesTheEPSSRows`; `TestPruneDropsADistroSignalShardOnlyWithDistro`. In `feedsync`: rows of `NeededShards` for `Debian:12`, `Alpine:v3.20`, `npm`. In `engine`: `TestCoverageOfTheDistroSignalShards` (a stale `epss-debian` keeps a stored Debian image finding and lets a stored npm finding clear; `epss-debian` in the missing list, with its "not in the feed" entry in the gaps as `Run` makes them, keeps nothing extra; a missing `debian-12` still keeps its findings, R36).
- [ ] **Step 2: Run** the packages and see the tests fail.
- [ ] **Step 3: Implement** the names above. Move the two parts of `CVE-2024-99302` into the new golden files and update the README layout line.
- [ ] **Step 4: Run** `go test ./internal/engine/ -run TestGolden`. In `docker-images/expected.json` only `missing` may change, to `["epss-debian", "severity-debian", "ubuntu-24.04"]`; the musl finding keeps its EPSS of 0.5. Any other change is a bug.
- [ ] **Step 5: Run** the tests; break `MergeSignalPart` for the distro names once, see the edb tests fail, restore it.
- [ ] **Step 6: Verify and commit**

```bash
git add internal/feed/shard.go internal/feed/signalparts.go internal/feed/feed_test.go internal/feed/signalparts_test.go internal/edb/edb.go internal/edb/signalparts_test.go internal/edb/edb_test.go internal/feedsync/feedsync.go internal/feedsync/feedsync_test.go internal/engine/engine.go internal/engine/engine_test.go testdata/golden/feed/seq1/epss.jsonl testdata/golden/feed/seq1/severity.jsonl testdata/golden/feed/seq1/epss-alpine.jsonl testdata/golden/feed/seq1/severity-alpine.jsonl testdata/golden/feed/README.md testdata/golden/layer1/docker-images/expected.json
git commit -m "Read EPSS and severity from the Debian and Alpine signal shards when the Mac has such an image"
```

### Task 8: The pipeline writes the split signal shards (design 5.1, write side)

**Files:**
- Modify: `internal/source/signals/signals.go`, `internal/osvjson/measure_test.go`
- Test: `internal/source/signals/signals_test.go`

**Interfaces:**
- Consumes: `store.CVEFacts.Shards` (Task 4); `feed.SignalHomes`, `feed.SignalShard`, `feed.DistroSignalShards` (Task 7).

- [ ] **Step 1: Write the failing tests.** `TestSignalsWritesEachCVEToTheShardsOfItsHomes`, a table over facts with KEV, EPSS and severity and the records that name them: `npm` only → `epss`, `severity`; `debian-12` only → `epss-debian`, `severity-debian`; `alpine-v3.20` only → the `-alpine` pair; `debian-12` and `alpine-v3.20` → both distro pairs; `debian-12` and `npm` → `epss`, `severity`; no record and KEV → `kev` only; every row with KEV data also has its `kev` row. `TestACVEThatGainsANonDistroRecordMovesToTheGeneralShards`: seq 1 Debian only → `epss-debian`; seq 2 adds an npm record → a put in `epss` and a delete in `epss-debian`. The legacy `signals` shard keeps one whole row per CVE as before.
- [ ] **Step 2: Run** `go test ./internal/source/signals/` and see the tests fail.
- [ ] **Step 3: Implement.** The shard list is `kev`, `epss`, `severity`, the four distro shards and, with `legacy_signals`, `signals`. For each fact: the `kev` part as today; for each home, the `epss` and `severity` parts into `feed.SignalShard(base, home)`. `DeleteMissing` runs per shard as today. Comment: R524.
- [ ] **Step 4: Extend the measure tool:** it also logs the count of CVEs per home (none, general, debian, alpine, debian and alpine) over the converted sample and cache records (it sees only OSV records, so the distro counts are an upper bound; say so in the log line), and the zstd bytes of the golden `epss` and `severity` files before and after a split by `SignalHomes` of the golden records.
- [ ] **Step 5: Run** the tests and the measure tool; break the home loop once, see the table fail, restore it.
- [ ] **Step 6: Verify and commit**

```bash
git add internal/source/signals/signals.go internal/source/signals/signals_test.go internal/osvjson/measure_test.go
git commit -m "Write the EPSS and severity of CVEs that only Debian or Alpine records name into their own shards"
```

The body has the "Measured:" CVE counts per home and the golden byte numbers.

### Task 9: The proof that the slim feed gives the same findings (design 5, "Proof for B")

**Files:**
- Modify: `internal/osvjson/osvjson.go`
- Create: `internal/finding/slimfeed_test.go`
- Test: `internal/osvjson/osvjson_test.go`

**Interfaces:**
- Consumes: `feed.SignalHomes`, `feed.SignalShard`, `feed.SignalBase` (Task 7); `edb.Open`, `(*edb.DB).ApplyShard`, `(*edb.DB).Signals`, `match.MatchAll`, `finding.Build` (existing).
- Produces (Tasks 10 and 11 fill `Slim`):
  - `func osvjson.ConvertFull(v Vuln, base string) (map[string]feed.Record, []string)`: today's `Convert` with the filters, before `Slim`.
  - `func osvjson.Slim(r feed.Record) feed.Record`: in this task it returns `r` unchanged; its doc comment says that Tasks 10 and 11 add B2 and B3 and that it must never change what the engine finds.
  - `Convert` is `ConvertFull`, then `Slim` on each record.
  - `internal/osvjson` never imports `internal/finding` or `internal/engine`, so the test import of `osvjson` from `internal/finding` stays one way after Task 10 adds `osvjson` to `match`.

- [ ] **Step 1: Write the test** `TestTheSlimFeedGivesTheSameFindingsAsTheFullFeed` in `internal/finding/slimfeed_test.go` (R527):
  - Records: every `vuln` entry of `testdata/golden/feed/seq1/*.jsonl`, plus `ConvertFull` of every sample record (`testdata/golden/pipeline/sample`) for each base. The full form keeps them as they are; the slim form passes each through `osvjson.Slim`.
  - Signals: every part of the golden signal files, plus for each sample CVE a fake EPSS and severity made from a hash of its ID (so a lost or moved part changes a tier). The full form puts each part into its `SignalBase` shard. The slim form keeps `kev` and puts `epss` and `severity` parts into `SignalShard(base, home)` for each home of `SignalHomes` of the shards that name the CVE (none → no part).
  - Two databases in `t.TempDir()`, each shard applied with `ApplyShard(shard, true, 1, ...)`.
  - Components: for each entry of each full record, one component per version in its `versions` list and per event version other than `0`, with `Ecosystem` and `Name` of the entry, kind `KindImagePackage` for Debian and Alpine (with an image ref location) and `KindPackage` for the rest (with a lock file path location). Both databases get the same components.
  - Subtest "a Mac with Debian and Alpine images": `MatchAll`, then `Signals` of the CVEs of the matched records, then `Build` with one fixed `now`, on each database; `json.Marshal` of both finding lists must be equal; the keys, actions and confidence are named in the failure message.
  - Subtest "a Mac with no image": the slim database gets only the shards that `feedsync.NeededShards` gives for the non-distro ecosystems; compare the findings of the non-distro components.
  - Guards against an empty proof: at least one finding per sample ecosystem, at least one `malicious` finding, and at least one finding whose version is only in a `versions` list.
- [ ] **Step 2: Implement** `ConvertFull`, `Slim` and the new `Convert`. Run `go test ./internal/finding/ -run TestTheSlimFeedGivesTheSameFindingsAsTheFullFeed` and `go test ./internal/osvjson/`; both pass (Slim changes nothing yet).
- [ ] **Step 3: Prove the test.** Make `Slim` drop every `versions` list, see the test fail on a key, restore it. Put one `epss` part of a Debian-only CVE into no shard, see it fail, restore it.
- [ ] **Step 4: Verify and commit**

```bash
git add internal/osvjson/osvjson.go internal/osvjson/osvjson_test.go internal/finding/slimfeed_test.go
git commit -m "Split the OSV conversion into the full form and Slim, and prove that the slim feed gives the same findings"
```

### Task 10: Version lists covered by ranges (design 5.2)

**Files:**
- Create: `internal/match/trim.go`, `internal/match/trim_test.go`
- Modify: `internal/osvjson/osvjson.go` (`Slim`), `internal/source/osv/osv.go` (`converterVersion = 3`)
- Modify golden: `testdata/golden/pipeline/osv/pypi-pep440-versions/want.json` and `why.txt`, and any other `want.json` that `-update` changes

**Interfaces:**
- Produces: `func match.TrimCoveredVersions(a feed.Affected) feed.Affected`: a copy of `a` without each listed version `v` for which `Affects(compareEcosystem(a), feed.Affected{Ecosystem: a.Ecosystem, Package: a.Package, Ranges: a.Ranges}, v)` returns `(true, nil)`. An entry with no ranges is returned unchanged (with no ranges, `Affects` says every version). The kept versions keep their order; an empty list becomes nil.

- [ ] **Step 1: Run the measure tool** and keep the "before".
- [ ] **Step 2: Write the failing tests.** `TestTrimCoveredVersionsKeepsOnlyWhatTheRangesCannotProve`, a table: a version inside `introduced 0, fixed 2.0` dropped; the fixed version itself kept; a version above every range kept; a version that cannot be compared (`latest` in npm) kept; a `last_affected` bound dropped; a version inside an ordered pair of an inverted range dropped; a version that only the inverted part covers kept; an entry with no ranges unchanged; a Go `stdlib` entry trimmed with the `Go:stdlib` line. `TestTheTrimmedEntryAnswersEveryVersionAsTheFullEntry`: for each table entry and for every PyPI and Debian entry of the sample, and for each installed value in the original list, the event versions and a few others (`0.0.1`, a pre-release, `1.0.0` against a listed `1.0` in PyPI, Review Focus 3), `Affects` on the trimmed entry gives the same bool and the same error class (`nil`, `version.ErrNotComparable`, `ErrRangeInverted`) as on the full entry.
- [ ] **Step 3: Run** `go test ./internal/match/` and see them fail.
- [ ] **Step 4: Implement** `TrimCoveredVersions`, call it on each entry in `Slim`, raise `converterVersion` to 3. The comment cites R528 and says why only the matcher's own check may decide.
- [ ] **Step 5: Update the golden cases** with `-update`; read every changed `want.json`; rewrite `pypi-pep440-versions/why.txt` to say which versions stay and why.
- [ ] **Step 6: Run** the full Go tests; the proof of Task 9 must pass. Run the measure tool for the "after".
- [ ] **Step 7: Verify and commit**

```bash
git add internal/match/trim.go internal/match/trim_test.go internal/osvjson/osvjson.go internal/source/osv/osv.go testdata/golden/pipeline/osv
git commit -m "Leave out the listed versions that the ranges of the same entry already prove"
```

The body has the "Measured:" line for `debian-12`, `debian-13`, `pypi` and `npm`, sample and cache.

### Task 11: The compact form of malicious records (design 5.3)

**Files:**
- Create: `internal/feed/compact.go`, `internal/feed/compact_test.go`, `internal/feed/testdata/compact-entry.json`
- Modify: `internal/feed/types.go` (`Record.Compact`, tags), `internal/osvjson/osvjson.go` (`refs` uses `feed.OSVLinkPrefix`; `Slim` compacts), `internal/edb/edb.go` (`decodeRecord`), `internal/source/osv/osv.go` (`converterVersion = 4`)
- Modify golden: `testdata/golden/pipeline/osv/malicious-package/want.json` and `why.txt`
- Test: `internal/edb/edb_test.go`

**Interfaces:**
- Produces:
  - `const feed.OSVLinkPrefix = "https://osv.dev/vulnerability/"`.
  - `Record.Compact bool` with tag `json:"compact,omitempty"`; `Record.Severity` tag becomes `json:"severity,omitzero"` and `Affected.Action` tag `json:"action,omitzero"`.
  - `func feed.CompactRecord(r Record) Record`: returns `r` unchanged unless `r.Kind == KindMalicious`, `len(r.Affected) == 1`, `len(r.Refs) > 0` and `r.Refs[0] == OSVLinkPrefix + r.ID`. Then it sets `Compact`, drops `Refs[0]` (nil when none is left), and drops `Summary` when it equals `fmt.Sprintf("Malicious code in %s (%s)", a.Package, a.Ecosystem)`, `Severity` when it equals `Severity{Level: SeverityUnknown, Source: "osv"}`, and the entry's `Action` when it equals `Action{Type: ActionRemovePackage}`.
  - `func feed.ExpandRecord(r Record) Record`: a record without `Compact` is returned unchanged; else each empty field gets its derived value, the link goes first in `Refs`, and `Compact` is false.
  - `edb.decodeRecord` returns `feed.ExpandRecord` of the stored record, so every reader sees the full record (R529).

- [ ] **Step 1: Run the measure tool** and keep the "before".
- [ ] **Step 2: Write the failing tests.** `TestCompactThenExpandGivesBackTheRecord`: for every record of the golden feed, of `ConvertFull` over the sample, and of a table, `ExpandRecord(CompactRecord(r))` deep-equals `r`. `TestCompactLeavesARecordThatIsNotTheDerivedForm`, rows: kind `vuln`; two entries; no refs; a first ref that is not the link; a summary in another form (the record is compact, the summary stays); a severity with a level (it stays); an action with a fixed version (it stays). `TestExpandLeavesAFullRecordAlone`. `TestACompactEntryHasTheBytesOfTheContract`: `json.Marshal` of a compact put entry equals `testdata/compact-entry.json` (written by hand in field order). In `edb`: `TestACompactRecordReadsBackInFull`: after `ApplyShard` of a compact record, `RecordsFor` gives the full record. Every golden `want.json` of `testdata/golden/pipeline/osv` and `testdata/golden/pipeline/cvelist` other than `malicious-package` must not change: they are the proof that the `omitzero` tags leave full records alone (the test feed byte test only compares a build with itself).
- [ ] **Step 3: Run** `go test ./internal/feed/ ./internal/edb/` and see them fail.
- [ ] **Step 4: Implement** the names above; `Slim` calls `CompactRecord` after the trim; raise `converterVersion` to 4.
- [ ] **Step 5: Update the golden case** `malicious-package` with `-update`; its `want.json` turns compact; rewrite its `why.txt`.
- [ ] **Step 6: Run** the full Go tests; the proof of Task 9 must pass, also through `decodeRecord`. Break `ExpandRecord` once (skip the link), see the proof and the round trip fail, restore it. Run the measure tool for the "after".
- [ ] **Step 7: Verify and commit**

```bash
git add internal/feed/compact.go internal/feed/compact_test.go internal/feed/testdata/compact-entry.json internal/feed/types.go internal/osvjson/osvjson.go internal/edb/edb.go internal/edb/edb_test.go internal/source/osv/osv.go testdata/golden/pipeline/osv/malicious-package
git commit -m "Publish malicious package records in a compact form, and expand them when the engine reads them"
```

The body has the "Measured:" line for `npm` and `pypi`, sample and cache.

### Task 12: Docs

**Files:**
- Modify: `AGENTS.md`, `internal/publish/NOTICE.md`, `docs/DECISIONS.md`, `docs/QA.md`, `docs/superpowers/rulings.md`, `deploy/docker/README.md`, `deploy/ci/README.md`, `docs/diagrams/pipeline.html`, `docs/diagrams/engine.html`
- Create: `docs/superpowers/reports/2026-11-10-feed-noise-filters-sizes.md`

- [ ] **Step 1: Check the writer.** Read the "Feed pipeline in CI" row of `docs/DECISIONS.md` section 1. If it says the handover is done, stop and tell the controller (R530: the `accept_drops` input of design section 3 then needs its own task).
- [ ] **Step 2: `AGENTS.md` rows.** `internal/feed/` (the left-out list and `FilterSet`, the manifest `filters`, the distro signal shards and their helpers, the compact form); `internal/osvjson/` row (the filters, `ConvertFull` and `Slim`); `internal/source/` (the OSV converter version, R519; the signals source writes the distro pairs and gives a CVE that no record names only its `kev` row); `internal/store/` (`CVEFacts.Shards`); `internal/publish/` (`Fields.Filters`, the new `NOTICE.md` section); `internal/feedsync/` (`NeededShards` adds the distro pair, the stored filter stamp); `internal/edb/` (the distro signal shards, the expand in `decodeRecord`, `feed_filters`, `things_filters`, the new `SaveThings` parameter); `internal/match/` (`TrimCoveredVersions`); `internal/engine/` (no done rows when the filter stamp changes; the coverage of the distro signal shards); `internal/inventory/` and `internal/inventory/docker/` (`source_left_out`); `testdata/golden/` (the sample). Search the file for each old claim that these change (for example "kev, epss and severity" lists) and fix it.
- [ ] **Step 3: `NOTICE.md`.** Add the section `## Data that the feed leaves out` after "The license of each shard", with the filters in plain words and no `### ` heading inside. Add the four shards to the shard list: `epss-debian` and `epss-alpine` (EPSS), `severity-debian` and `severity-alpine` (CVE List and NVD). Run `go test ./internal/publish/`.
- [ ] **Step 4: `docs/DECISIONS.md`.** Section 3: the owner decisions of 2026-11-09 ("we need to filter out all the noise that users can't act on"; "There's no point adding more data that is useless and can't be acted on"; the filtering is in the pipeline, for disk space and download size; "Do A and B together") and of 2026-11-10 (the design "approved"; "go with recommendations for the kernel tools"), each marked (owner). Write in those words: "This changes a rule that the owner approved: ruling R517 kept a real kernel package (`linux-image-*`) of an image matched; now it is listed as not checked instead (R523)." Section 1: a row "Feed noise filters and smaller shards" (built, waits for `docs/QA.md` section 4m), and a "Next" item before the CI handover item: section 4m comes before the handover.
- [ ] **Step 5: Rulings.** Append R519 to R530 as written in this plan, in the style of `docs/superpowers/rulings.md`, with the measured numbers where they belong.
- [ ] **Step 6: The report.** `docs/superpowers/reports/2026-11-10-feed-noise-filters-sizes.md`: one table per task with a "Measured:" line (from `git log` of Tasks 1, 3, 8, 10 and 11), sample and cache, before and after, and what the numbers do not show (other sources than OSV).
- [ ] **Step 7: `docs/QA.md` section 4m** "Feed noise filters, please verify", steps **(owner)**:
  1. Note the shard sizes now, with the port of your `.env` (`FLARE_FEED_PORT`, 8787 by default): `curl -s http://127.0.0.1:8787/manifest.json | python3 -c 'import sys,json,base64; m=json.loads(base64.b64decode(json.load(sys.stdin)["body"])); [print(k, v["snapshot"]["size"]) for k,v in sorted(m["shards"].items())]'`.
  2. Rebuild and install the app first (`make app`, `make install`): its engine must know the new shards and the compact form. Until the first filtered publish, the health view may list `epss-debian` and the other new shards as missing; that is expected.
  3. `make docker-rebuild`. The next run converts every OSV record again (it downloads each `all.zip`) and is refused by the drop check (exit code 4; `docker compose logs pipeline` shows "refused: shard ... has N records").
  4. Run once `docker compose exec pipeline flare-pipeline run --accept-drops`. Exit code 3 means the hourly run holds the lock: run it again after that run ends. The run summary shows the publish and the upload.
  5. Run the command of step 1 again: `debian-*`, `npm`, `pypi`, `epss` and `severity` are smaller, and the four new shards are listed. Compare with the report.
  6. Scan. `golang:1.26` and `golang:1.25` show no kernel findings and no Debian `unimportant` glibc findings; their real `glibc` and `openssl` findings stay; an image with `linux-perf` or `bpftool` has one "not checked" line with the reason "Kernel and firmware packages...".
  7. The progress of the day does not count the things that left in step 6 as done.
  8. If an npm package of a code folder is malicious, its finding still has its title and the osv.dev link (`flare_finding` shows `summary` and `proof`).
  9. Only after this, do the CI handover (`docs/QA.md` section 4i).
- [ ] **Step 8: `deploy/docker/README.md`** gets a "Rebuild before the noise filters" line next to the `apps` one: rebuild, the refused run, the one `run --accept-drops`. **`deploy/ci/README.md`** section 3 gets one line: do the handover only after the first filtered publish of `docs/QA.md` section 4m. **Diagrams:** `pipeline.html` and `engine.html` name the distro signal shards next to `epss · severity`, and the engine one says that a compact record is expanded when read.
- [ ] **Step 9: Verify and commit**

```bash
git add AGENTS.md internal/publish/NOTICE.md docs/DECISIONS.md docs/QA.md docs/superpowers/rulings.md docs/superpowers/reports/2026-11-10-feed-noise-filters-sizes.md deploy/docker/README.md deploy/ci/README.md docs/diagrams/pipeline.html docs/diagrams/engine.html
git commit -m "Document the feed noise filters and the smaller shards: the repo map, the notice, the decisions, the rulings and the owner's check"
```

## Self-review notes

- Spec coverage: 4.1 to 4.4b Task 3; 4.5 Tasks 4 and 8; the converter version Tasks 2, 3, 10, 11; `NOTICE.md` Task 12; 4c Task 6; 5.1 Tasks 7 and 8; 5.2 Task 10; 5.3 Task 11; the proof Task 9; 5b Task 5; section 6 rulings R524 and R529 and the QA order; section 7 Task 12; the measurements Tasks 1, 3, 8, 10, 11 and the report.
- Names used across tasks: `feed.LeftOutSource`, `feed.FilterSet`, `feed.SignalBase`, `feed.SignalShard`, `feed.SignalHomes`, `feed.SignalShardsFor`, `feed.DistroOfShard`, `feed.DistroSignalShards`, `feed.CompactRecord`, `feed.ExpandRecord`, `feed.OSVLinkPrefix`, `store.CVEFacts.Shards`, `osvjson.ConvertFull`, `osvjson.Slim`, `match.TrimCoveredVersions`, `edb.SetFeedFilters`, `edb.FeedFilters`, `edb.ThingsFilters`, `inventory.ReasonSourceLeftOut`.
