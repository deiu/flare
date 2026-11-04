# QA decisions and storage bounds Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Carry out the owner decisions of the engine QA (2026-11-04) and put a bound on everything that the engine, the pipeline and the harness store or hold in memory.

**Architecture:** Each task changes one part: the Go call check (`internal/gocall`, `internal/engine/gocalls.go`), the stdlib version of a go.mod, the notification groups (`internal/finding/notify.go`), browser engines (mapping, `internal/inventory/macapps`, `internal/match/resolve.go`), Homebrew formula mapping (mapping, pipeline, resolve), the engine database (`internal/edb`, `internal/feedsync`), and the pipeline and harness data folders. No task changes the feed format, except one new optional field of `feed.Product`.

**Tech Stack:** Go 1.26.3, modernc SQLite, klauspost zstd (already used by `internal/feed`), golang.org/x/vuln, golang.org/x/mod.

**Spec:** `docs/superpowers/specs/2026-11-04-flare-engine-design.md` and the owner decisions in `docs/DECISIONS.md` section 4, item 7, with the evidence in `docs/superpowers/reports/2026-11-engine-first-run.md`.

## Global Constraints

- Read `AGENTS.md` and every file in `docs/conventions/` whose subject your change touches. The review checks the diff against them.
- Tests sit beside the code; a test name is a sentence. Each new test is seen to fail once for the right reason.
- Unit tests do not sleep and do not use the network.
- doubt-means-not-sure: a match is `certain` only when the data proves it. Missing data never lowers urgency.
- inventory-stays-on-the-mac: no new network request. The Go call check keeps `GOPROXY=off`, `GOTOOLCHAIN=local`, `GOSUMDB=off`.
- Raise `cacheVersion` in `internal/engine/engine.go` with any change to the match rules, the version compare, Resolve, or how a scanner fills a Component.
- Every new rule gets a ruling line in `docs/superpowers/rulings.md`, section "Engine live QA", numbered from R56.
- Docs and commit messages in simple English; no em dashes; no AI attribution in commits.
- Verification before each commit: `go vet ./... && go test -race ./...` and `node scripts/check-agent-docs.mjs`.
- Commit straight to `main`.

## Review Focus

1. A distro shard was removed, and later an image of that distro comes back: the next sync must fetch the shard again and match it. (Task 7 test `TestPrunedShardIsSyncedAgainWhenAnImageNeedsIt`.)
2. The database upgrade to compressed records must keep the owner's marks, the notified rows and the settings. (Task 7 test `TestUpgradeToCompressedRecordsKeepsMarksNotifiedAndSettings`.)
3. A Go call child stopped by its memory limit must give no data (the finding keeps its tier), never "not called". (Task 2 test `TestChildStoppedByTheMemoryLimitGivesNoCallData`.)
4. An app group notification must come again when a KEV or a higher severity joins the group, and must not come again for a new list finding. (Task 4 test `TestAppGroupNotifiesAgainOnlyWhenItBecomesMoreUrgent`.)
5. A browser engine finding is never `certain` and never changes the findings of the real Chrome or Firefox app. (Task 5 test `TestEngineComponentIsNotSureAndKeyedByTheHostApp`.)
6. Cleanup must never delete a pattern mark (vuln, component, image), a mark of a finding that still exists, or any harness review; the owner's marks and the QA reviews live in the same table. (Task 8 tests `TestCleanupKeepsPatternMarksAndMarksOfLiveFindings` and `TestCleanupNeverDeletesHarnessReviews`.)

---

### Task 1: Choose the Go command for the Go call check

Decision 7.1. Today `findGo` takes the first `go` on PATH (Go 1.25.0 on the owner's Mac), so a module that needs Go 1.25.5 fails, although Go 1.25.5 and 1.27.1 are on the Mac.

**Files:**
- Modify: `internal/engine/gocalls.go` (`findGo`, `applyGoCalls`, `goIdentity` use)
- Create: `internal/engine/gofind.go`
- Test: `internal/engine/gofind_test.go`

**Interfaces:**
- Produces: `func goCandidates(home, modCache string) []string` (paths of `go` binaries: PATH result, `/usr/local/go/bin/go`, `/opt/homebrew/bin/go`, `/usr/local/bin/go`, `$HOME/go/bin/go`, `$HOME/sdk/go*/bin/go`, `<modCache>/golang.org/toolchain@*/bin/go`); `func goVersionOf(goPath string) (string, error)` (reads the first line of `<GOROOT>/VERSION`, for example `go1.27.1`, where GOROOT is the parent of the `bin` folder of the resolved path; no process is started); `func newestGo(cands []string) (path, version string, ok bool)`; `func goModNeeds(goMod []byte) string` (the higher of the `go` and `toolchain` lines, as `1.25.5`).
- `modCache` is `$GOMODCACHE` when set, else `$HOME/go/pkg/mod`.

- [ ] **Step 1: Write the failing tests** in `gofind_test.go`, with fake GOROOT folders (a `bin/go` file and a `VERSION` file) in `t.TempDir()`:
  - `TestNewestGoTakesTheNewestOfAllPlaces`: candidates with VERSION `go1.25.0`, `go1.27.1`, `go1.25.5` give the `go1.27.1` path.
  - `TestGoCandidatesFindsModuleCacheToolchains`: a folder `golang.org/toolchain@v0.0.1-go1.25.5.darwin-arm64/bin/go` under the fake mod cache is a candidate.
  - `TestGoModNeedsTakesTheHigherOfGoAndToolchainLines`: `go 1.25.0` with `toolchain go1.25.5` gives `1.25.5`; `go 1.24` alone gives `1.24`.
  - `TestGoCallCheckSkipsAModuleThatNeedsANewerGoThanAnyOnTheMac`: newest is 1.25.0, the module needs 1.26.0: no check runs, and the module is a NotChecked entry with reason `go_call_check_failed`.
- [ ] **Step 2: Run** `go test ./internal/engine/ -run 'TestNewestGo|TestGoCandidates|TestGoModNeeds|TestGoCallCheckSkips'`. Expected: FAIL (undefined functions).
- [ ] **Step 3: Implement** in `gofind.go`. `applyGoCalls` uses `newestGo(goCandidates(...))` once per scan; a module whose `goModNeeds` is above that version gets no check. `goIdentity` gets the chosen path. Tests keep replacing `goLookPath`; add `goCandidatesFunc` as a variable that tests can replace.
- [ ] **Step 4: Run** the tests of step 2 and `go test -race ./internal/engine/`. Expected: PASS.
- [ ] **Step 5: Add ruling R56** and raise `cacheVersion`. **Commit:** "Run the Go call check with the newest Go on the Mac".

### Task 2: Import check first, and a hard memory limit for the call analysis

Decisions 1 and 7.2. The call analysis used 724 to 1,134 MB. The import analysis (`-scan package`) used 33 MB and proves "not called" when the vulnerable package is not imported.

**Files:**
- Modify: `internal/gocall/gocall.go` (`Check`, `Child`, `Main`, `runChild`, `childEnviron`, constants)
- Modify: `internal/engine/gocalls.go` (`goCallRun`, `goCallFresh`)
- Modify: `internal/inventory/inventory.go` (new reason)
- Test: `internal/gocall/gocall_test.go`, `internal/engine/gocalls_test.go`

**Interfaces:**
- Produces: `const childMemSoft = "1GiB"` (GOMEMLIMIT of the child) and `const childMemHard = 1536 << 20` (bytes); env `FLARE_GOCALL_MEM_HARD` passes the hard limit to the child; `const exitMemory = 3`; `var ErrMemoryLimit = errors.New("gocall: the analysis passed its memory limit")`; `func watchMemory(ctx context.Context, limit uint64, every time.Duration, read func() uint64, stop func())` (calls `stop` once when `read()` is above `limit`); the child reads `/memory/classes/total:bytes` from `runtime/metrics`.
- `Child(ctx, moduleDir, dbDir, scanMode, stdout, stderr)`: `scanMode` is `package` or `symbol`. `Main` takes it as a third argument.
- `Check` runs the package scan first. A record with no finding in the package scan is `false` (not imported, so not called). Only the records with a package finding go to the symbol scan, with a database of those records only.
- New NotChecked reason `inventory.ReasonGoCallMemoryLimit = "go_call_memory_limit"`.
- `edb.GoCalls` gets `MemoryLimit bool`. `goCallFresh` treats it like a timeout: no new check before the fingerprint changes.

- [ ] **Step 1: Write the failing tests:**
  - `TestWatchMemoryStopsOnceAboveTheLimit`: a fake `read` gives 100, 200, 300 with limit 250: `stop` is called once.
  - `TestNotImportedPackageIsNotCalledWithoutTheSymbolScan`: with the test child (`MainForTests`), a package scan that reports one of two records: the other record is `false`, and the symbol scan gets only one record.
  - `TestChildStoppedByTheMemoryLimitGivesNoCallData`: the test child exits with `exitMemory`: `Check` returns `ErrMemoryLimit`; in `internal/engine`, the match keeps `GoCalled == nil`, the module is NotChecked `go_call_memory_limit`, and a second scan with the same fingerprint does not run the child.
- [ ] **Step 2: Run** `go test ./internal/gocall/ ./internal/engine/ -run 'TestWatchMemory|TestNotImported|TestChildStopped'`. Expected: FAIL.
- [ ] **Step 3: Implement.** The child starts `watchMemory` with every 100 ms and `stop` that writes "gocall: memory limit" to stderr and calls `os.Exit(exitMemory)`. `runChild` maps exit code 3 to `ErrMemoryLimit`. Keep the per-scan time budget as it is.
- [ ] **Step 4: Run** the tests and `go test -race ./internal/gocall/ ./internal/engine/`. Expected: PASS.
- [ ] **Step 5: Add ruling R57** (import check first; soft 1 GiB, hard 1.5 GiB for the child only; the 300 MB target stays for the engine process). Raise `cacheVersion`. **Commit:** "Check imports before the call analysis and stop a child above 1.5 GiB".

### Task 3: The Go that builds a go.mod, and a hint for missing modules

Decisions 7.3 and 7.4. Go selects the toolchain like this: with `GOTOOLCHAIN` unset or `auto` (or `<version>+auto`), the build uses the newest of the local go command, the `go` line and the `toolchain` line. Flare can work out that version, so the stdlib match of a go.mod can be `certain` again. R50 stays for the cases it cannot work out.

**Files:**
- Create: `internal/engine/gobuild.go`
- Modify: `internal/engine/engine.go` (call it on the code components before the match), `internal/inventory/inventory.go` (DepInfo field, reason), `internal/match/match.go` (R50 condition), `internal/engine/gocalls.go` (reason for missing modules)
- Test: `internal/engine/gobuild_test.go`, `internal/match/match_test.go`, `internal/engine/gocalls_test.go`

**Interfaces:**
- Consumes: `goModNeeds` and `goVersionOf` from Task 1. The local go command is the one `findGo` returns (PATH first, then the R45 places), because that is the Go the person runs.
- Produces: `func resolveStdlib(comps []inventory.Component, localGo, toolchainEnv string, readFile func(string) ([]byte, error)) []inventory.Component`. For each `stdlib` package component from a go.mod: with `toolchainEnv` "", `auto` or ending in `+auto`, and `localGo` known, the version becomes the highest of `localGo` and `goModNeeds(go.mod)`, and `DepInfo.StdlibBuild = true`. Otherwise the component is unchanged.
- `inventory.DepInfo.StdlibBuild bool \`json:"stdlib_build"\``. `match.reasonsFor` adds `ReasonGoLineIsAFloor` only when `StdlibBuild` is false.
- New reason `inventory.ReasonGoModulesNotDownloaded = "go_modules_not_downloaded"`: the call check failed and its stderr has "module lookup disabled by GOPROXY=off" or "missing go.sum entry". The person can run `go mod download` in that folder.

- [ ] **Step 1: Write the failing tests:**
  - `TestResolveStdlibTakesTheNewestOfLocalGoAndTheGoMod`: local `1.25.0`, go.mod `go 1.24`: version `1.25.0`, StdlibBuild true. Local `1.25.0`, go.mod `toolchain go1.25.5`: `1.25.5`.
  - `TestResolveStdlibKeepsTheGoLineWhenTheToolchainIsFixedOrUnknown`: env `local`, or env `go1.26.0`, or no local Go: unchanged, StdlibBuild false.
  - In `match_test.go`: `stdlib whose build Go is known is certain` (StdlibBuild true gives Certain).
  - `TestMissingModulesGiveTheDownloadReason`: the test child fails with the GOPROXY text: NotChecked reason `go_modules_not_downloaded`.
- [ ] **Step 2: Run** the new tests. Expected: FAIL.
- [ ] **Step 3: Implement.** `toolchainEnv` is `os.Getenv("GOTOOLCHAIN")`; `Options` gets a field that tests can set, so that `TestGolden` stays the same on every Mac: when the golden runner sets no local Go, `code-go` keeps `not_sure` (do not change its expected.json).
- [ ] **Step 4: Run** the tests and `go test -race ./...`. Expected: PASS.
- [ ] **Step 5: Add ruling R58** (it refines R50). Raise `cacheVersion`. **Commit:** "Match the stdlib of a go.mod at the Go that builds it".

### Task 4: One notification per app update

Decision 3. Today a notification is sent once per vulnerability (R28). One Chrome update gave 61 notifications. macOS already has one group per update (R31).

**Files:**
- Modify: `internal/finding/notify.go` (`NotifyID`, `Notifications`)
- Test: `internal/finding/notify_test.go`

**Interfaces:**
- Produces: for a finding of class tool (`ClassOf(kind) == ClassTool`) that is not an OS release and not EOL, `NotifyID(f) = "app|" + ecosystem + "|" + name + "|" + location.path`. One `Notification` per group: `VulnID` is the group ID, `Title` is "<display name>: N vulnerabilities, K critical" (add "KEV" when any member is KEV), `Severity` the highest, `KEV` any, `Action` the action of the member with the highest fix version, `FindingKeys` all members.
- Re-notification of a group follows the OS group rule: only when the group becomes more urgent (a new KEV, a higher severity, or a higher tier).
- Code and image findings keep one notification per vulnerability.

- [ ] **Step 1: Write the failing tests:**
  - `TestFindingsOfOneAppUpdateGiveOneNotification`: 61 notify findings of one app with two fix versions give one notification with 61 keys and the highest fix in the action.
  - `TestTwoAppsGiveTwoNotifications`.
  - `TestAppGroupNotifiesAgainOnlyWhenItBecomesMoreUrgent`: after the group was sent, a new critical member that is not KEV gives no notification; a new KEV member gives one.
  - `TestCodeFindingsStayOneNotificationPerVulnerability`.
- [ ] **Step 2: Run** `go test ./internal/finding/ -run 'TestFindingsOfOneAppUpdate|TestTwoApps|TestAppGroup|TestCodeFindingsStay'`. Expected: FAIL.
- [ ] **Step 3: Implement** by generalizing the OS group code path, not by copying it.
- [ ] **Step 4: Run** `go test -race ./internal/finding/ ./internal/engine/ ./internal/agent/`. Expected: PASS (R44 uses `NotifyID`, so the agent rule follows).
- [ ] **Step 5: Add ruling R59** (refines R28; notes that a notification sent before this build can come once more, as for R31). **Commit:** "Send one notification per app update".

### Task 5: Browser engines (Arc and Zen)

Decision 5. Arc ships Chromium 154.0.8037.98 in `Contents/Frameworks/ArcCore.framework/Versions/A/Resources/Info.plist` (`CFBundleShortVersionString`). Zen 1.14.11b ships Firefox 141.0.3 in `Contents/Resources/platform.ini` (`Milestone=141.0.3`). Neither is checked now.

**Files:**
- Modify: `mapping/products.yaml` (key `engine`, entries `arc` and `zen`), `internal/mapping/mapping.go` (field, validation: an entry with `engine` needs no `cve_products`), `internal/feed` (`Product.Engine string \`json:"engine,omitempty"\``), `internal/inventory/inventory.go` (`AppInfo.Engine`, `AppInfo.EngineVersion`, `AppInfo.HostProduct`), `internal/inventory/macapps/macapps.go`, `internal/match/resolve.go`, `internal/match/match.go` (reason), `internal/finding/actions.go` (title)
- Test: `internal/inventory/macapps/macapps_test.go`, `internal/match/resolve_test.go`, `internal/match/match_test.go`, `internal/mapping/mapping_test.go`

**Interfaces:**
- `engine` is `chromium` or `gecko`. Engine product IDs: `chromium` matches the `chrome` product records; `gecko` matches the `firefox` product records with channel `release`.
- macapps fills `AppInfo.Engine` and `AppInfo.EngineVersion` for any app: gecko from `Contents/Resources/platform.ini` `Milestone`; chromium from the first `Contents/Frameworks/*.framework` whose `Versions/A/Resources/Info.plist` or `Resources/Info.plist` has a `CFBundleShortVersionString` of four numbers and whose framework has a `Helpers` folder.
- `Resolve` adds, for a resolved product with `Engine` and an app with `EngineVersion`, one more component: `Kind app`, `Ecosystem Flare:macapp`, `Name` the engine product (`chrome` or `firefox`), `Version` the engine version, the same `Location`, `App.HostProduct` the host product ID, and the host's exposure.
- `match.reasonsFor` adds `ReasonBrowserEngine = "browser_engine"` when `App.HostProduct != ""`, so the match is always `not_sure`.
- The action title of such a finding is "Update <host name>"; it names no version.
- Arc and Zen entries: `cve_products` only if `flare-pipeline mapping-candidates --query Arc` and `--query Zen` find real strings; else only `engine`. `exact: false`, `exposed: internet_content`, `self_updates: true`.

- [ ] **Step 1: Write the failing tests:**
  - `TestMacAppsReadsTheChromiumVersionOfAFramework` and `TestMacAppsReadsTheGeckoMilestone`: fixture apps with the layouts above.
  - `TestEngineComponentIsNotSureAndKeyedByTheHostApp`: a resolved Arc with engine version gives a `chrome` component at the Arc path; its match against a Chrome record is `not_sure` with `browser_engine`; the findings of a real Chrome app in the same scan do not change.
  - `TestMappingAcceptsAnEngineEntryWithoutCVEProducts`.
- [ ] **Step 2: Run** the new tests. Expected: FAIL.
- [ ] **Step 3: Implement.** Do the `mapping-candidates` check against the local CVE List cache (no download).
- [ ] **Step 4: Run** `go test -race ./...`. Expected: PASS.
- [ ] **Step 5: Add ruling R60.** Raise `cacheVersion`. **Commit:** "Check Arc and Zen through the browser engine they ship".

### Task 6: Homebrew formulas mapped to CVE products

Decision 6. The Homebrew advisory repository had no records for 9 formulas that `brew vulns` flagged (openssl@3, ruby, boost, harfbuzz, brotli, cairo, jpeg-turbo, librsvg, uv).

**Files:**
- Modify: `mapping/products.yaml` (key `formulas`, kind `formula`), `internal/mapping/mapping.go`, the pipeline code that selects products by kind (find it with `grep -rn '"macapp"' internal/`), `internal/match/resolve.go`, `internal/match/match.go`
- Test: `internal/mapping/mapping_test.go`, `internal/match/resolve_test.go`, `internal/match/match_test.go`

**Interfaces:**
- Kind `formula`: the pipeline publishes its records in the `flare-macapp` shard (ecosystem `Flare:macapp`), as for kind `macapp`.
- `Resolve` maps a component of kind `formula` whose name is in a product's `formulas` to that product: ecosystem `Flare:macapp`, name the product ID, version without the Homebrew revision (`3.6.4_1` gives `3.6.4`). It does this only when the Homebrew shard has no record for that formula name, so the two sources never give twin findings.
- The match is `not_sure` with `ReasonHomebrewVsUpstream`, because a formula can carry patches.
- Entries: the formulas of the list above, plus curl, git, sqlite, libxml2, libssh2, zlib, expat, nghttp2, that are installed on the owner's Mac (`ls /opt/homebrew/Cellar`). Add an entry only when `mapping-candidates` confirms the vendor and product strings. `exact` follows the existing rule.

- [ ] **Step 1: Write the failing tests:** `TestResolveMapsAFormulaToItsProductWithoutTheRevision`, `TestResolveSkipsAFormulaThatHasHomebrewRecords`, and in `match_test.go` `a mapped formula is not sure`.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement** and add the entries.
- [ ] **Step 4: Run** `go test -race ./...`. Expected: PASS. Then `FLARE_LIVE=1 go test ./internal/source/mappingsrc/` if that live test exists.
- [ ] **Step 5: Add ruling R61.** Raise `cacheVersion`. **Commit:** "Map Homebrew formulas to the CVE products they package".

### Task 7: Bounded records in the engine database

Decision 2. Records use 390 MB as plain JSON. A distro shard stays after the last image that needed it is gone.

**Files:**
- Modify: `internal/edb/schema.sql`, `internal/edb/edb.go` (schema version, migration, record read and write, `Open` pragmas), `internal/feedsync/feedsync.go` (last needed), `internal/engine/engine.go` (call the prune after sync)
- Test: `internal/edb/edb_test.go`, `internal/feedsync/feedsync_test.go`

**Interfaces:**
- `records.json` becomes `records.data BLOB`: the record JSON compressed with zstd (level `SpeedDefault`, the decoder with the memory limit of `internal/feed`). `RecordsFor` and every other reader decompress.
- `shard_state` gets `last_needed TEXT` (RFC 3339). `feedsync.Sync` sets it to now for each needed shard.
- Produces: `func (d *DB) PruneShards(needed []string, now time.Time, unusedFor time.Duration) ([]string, error)` drops `records`, `affected`, `shard_state` and the `matches` rows of each shard that is not in `needed` and whose `last_needed` is older than `unusedFor`. The engine calls it after each sync with 30 days, and only for package and distro shards, never for `signals`, `mapping`, `eol` or `flare-*`.
- Schema upgrade: new schema version. The migration drops `records`, `affected`, `shard_state` and the caches (`inputs`, `matches`, `gocalls`), sets `PRAGMA auto_vacuum = INCREMENTAL`, runs `VACUUM` once, and keeps `marks`, `notified`, `settings`, `findings` and `feed_meta` other than the shard state. The next sync downloads the shards again.
- `Open` adds `_pragma=journal_size_limit(67108864)`.

- [ ] **Step 1: Write the failing tests:**
  - `TestRecordsAreStoredCompressed`: a stored record is read back equal, and the stored blob is smaller than its JSON.
  - `TestUpgradeToCompressedRecordsKeepsMarksNotifiedAndSettings`: a database at the old schema with marks, notified rows and settings opens at the new schema with the same rows, and with no records.
  - `TestPruneShardsDropsOnlyShardsUnusedForTheGivenTime`: shard `debian-12` last needed 31 days ago and `alpine-v3.20` 2 days ago, with `unusedFor` 30 days: only `debian-12` goes.
  - `TestPrunedShardIsSyncedAgainWhenAnImageNeedsIt` (feedsync): after a prune, a sync that needs the shard applies its snapshot again.
- [ ] **Step 2: Run** `go test ./internal/edb/ ./internal/feedsync/`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test -race ./...`. Expected: PASS.
- [ ] **Step 5: Add ruling R62.** **Commit:** "Compress stored records and drop shards that no scan needed for 30 days".

### Task 8: Clean up what is no longer useful, and report the data size

The owner asked that the engine discards what it no longer needs, for example a fixed finding. Fixed findings are already deleted when the scan that covers them does not find them again. These rows have no bound today: `notified` rows of fixed findings, `gocalls` rows of go.mod files that are gone, key marks of fixed findings, findings of a code folder that the owner removed from the folder list, and the `tmp` folder.

**Files:**
- Create: `internal/edb/cleanup.go`
- Modify: `internal/engine/engine.go` (call it at the end of a whole-Mac scan), `internal/finding/output.go` (`Output.Storage`)
- Test: `internal/edb/cleanup_test.go`, `internal/engine/engine_test.go`

**Interfaces:**
- Produces: `func (d *DB) Cleanup(now time.Time, codeFolders []string) (CleanupStats, error)` that deletes, in one transaction:
  - `notified` rows whose key is not in `findings` and whose `date` is older than 30 days;
  - `gocalls` rows whose module is not a stored `inputs` path;
  - key-scope `marks` with verdict `irrelevant` whose finding has been gone for 90 days. `marks` gets a column `gone_since TEXT` (empty when the finding exists): Cleanup sets it when it first sees the key without a finding, clears it when the finding is back, and deletes the mark when `gone_since` is older than 90 days. The mark `date` is not used for this, because it is the date of the decision, not of the fix. Cleanup never deletes a harness review (verdicts `accepted`, `tool_wrong`, `flare_wrong`): many of them answer a missed difference, whose key is a tool key and never a finding key, and the layer 3 report needs them while the difference exists. Vuln, component and image marks always stay;
  - `findings` of area `code` whose path is under no folder of `codeFolders`.
  Then, when the free pages are more than 10% of the database, it runs `PRAGMA incremental_vacuum`.
- `CleanupStats{Notified, GoCalls, Marks, Findings int; FreedBytes int64}`.
- The engine empties `<DataDir>/tmp` at the start of each scan.
- `Output.Storage{DataBytes int64 \`json:"data_bytes"\`; LimitBytes int64 \`json:"limit_bytes"\`}` with `LimitBytes` 500 MB (main design 11.1). When `DataBytes` is above the limit, the text output prints one line "data folder above its limit". It is not an error and does not change the exit code.

- [ ] **Step 1: Write the failing tests:** `TestCleanupDeletesOldNotifiedRowsOfFixedFindings`, `TestCleanupDeletesGoCallsOfGoneModules`, `TestCleanupKeepsPatternMarksAndMarksOfLiveFindings` (an irrelevant key mark goes only when its finding has been gone for 91 days by `gone_since`; a mark dated 100 days ago whose finding went away yesterday stays; a finding that comes back clears `gone_since`), `TestCleanupNeverDeletesHarnessReviews` (an `accepted` key review of a missed difference, with a tool key, stays after any time), `TestCleanupDeletesFindingsOfARemovedCodeFolder`, `TestScanReportsTheDataSize`.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test -race ./...`. Expected: PASS.
- [ ] **Step 5: Add ruling R63.** **Commit:** "Clean up stale rows after each scan and report the data size".

### Task 9: Bounded data in the pipeline and the harness

`pipeline.db` is 1.7 GB, and 627 MB of it is free pages (160,634 pages of 4 KB). Each harness run adds a report folder (up to 5 MB each for layer 3), and nothing removes them.

**Files:**
- Modify: `internal/store/store.go` (pragmas, a compaction after publish), `internal/pipeline` (call it), `internal/harness/run.go` (keep the last runs)
- Test: `internal/store/store_test.go`, `internal/harness/run_test.go`

**Interfaces:**
- `store.Open` adds `_pragma=journal_size_limit(67108864)`. A new store sets `auto_vacuum = INCREMENTAL`.
- Produces: `func (s *Store) Compact(full bool) error`: with `full` (a `run --full`), when `auto_vacuum` is not incremental, it sets it and runs `VACUUM`; otherwise, when free pages are more than 10% of the pages, it runs `PRAGMA incremental_vacuum`. The pipeline calls it after a publish.
- The harness keeps the 10 newest run folders of each layer and deletes the older ones after it writes a new run.

- [ ] **Step 1: Write the failing tests:** `TestCompactGivesBackFreePages` (insert and delete rows, then `Compact(false)` makes the file smaller), `TestFullCompactTurnsOnIncrementalVacuum`, `TestHarnessKeepsTheTenNewestRuns`.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test -race ./...`. Expected: PASS.
- [ ] **Step 5: Add ruling R64.** Update `deploy/README.md`: the first `run --full` after this build compacts `pipeline.db` once and needs free disk space of the size of the database. **Commit:** "Give free pages back in the pipeline store and keep ten harness runs".

### Task 10: Live check (the controller does this)

- [ ] Build, run `bin/flare-pipeline run --config pipeline.local.yaml --full` (new mapping entries and the one-time compaction), and record the size of `pipeline.db` before and after.
- [ ] Two scans: time, peak memory of the engine and of the Go call child, data folder size, tiers, notifications.
- [ ] Both harness layers. Review the new differences.
- [ ] Add a section "After the QA decisions" to `docs/superpowers/reports/2026-11-engine-first-run.md`, update `docs/DECISIONS.md` and `docs/QA.md`, commit and push.
