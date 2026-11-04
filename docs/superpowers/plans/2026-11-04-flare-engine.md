# Flare Engine and Test Harness Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build `flare-engine`, a Go program that syncs the signed feed, scans the Mac, code folders and Docker, matches the inventory against the feed, writes findings as JSON and serves them to the user's local agent over MCP; and `flare-harness`, which measures the engine against a golden set and reference tools.

**Architecture:** The engine verifies and applies the feed into its own SQLite database, with an index on (ecosystem, normalized package). Scanners produce `inventory.Component` values; a resolver maps Mac apps to products; the matcher evaluates OSV ranges per ecosystem and gives a confidence; the finding builder adds severity, signals, blast radius, an urgency tier, an action and a stable key. Marks, reviews and notification state live in the same database. The harness runs the engine in process, runs reference tools, joins IDs and compares.

**Tech Stack:** Go 1.26.3 or later, `github.com/google/osv-scalibr` v0.5.3 (lock file extractors, dpkg and apk extractors, image layer scanning, `semantic` version compare), `golang.org/x/vuln` v1.9.0 (`scan` package, Go call check), `howett.net/plist` (Info.plist), `modernc.org/sqlite`, `github.com/klauspost/compress/zstd`, `log/slog`. The existing `internal/feed`, `internal/store`, `internal/publish` and `internal/lock` packages.

**Spec:** `docs/superpowers/specs/2026-11-04-flare-engine-design.md` (the engine design, including section 12, agent access) and `docs/superpowers/specs/2026-11-03-flare-design.md` sections 6.2, 7, 8, 9, 11.1 (the main design). Read both before you start. `docs/DECISIONS.md` sections 3 to 5 give the owner decisions and the pipeline rulings.

## Global Constraints

- Module `github.com/deiu/flare`. Task 1 raises the `go` line to `1.26.3` (osv-scalibr v0.5.3 requires it). Pin `google.golang.org/grpc` to v1.85.0 or later if it is in the build graph (v1.81 does not build on Go 1.27).
- Do not import the root package `github.com/google/osv-scalibr` or `.../plugin/list`: they link every plugin (58 MB binary). Construct each extractor with its own `New(&cpb.PluginConfig{})` and call `FileRequired` and `Extract` directly. If one area cannot work without the root package, stop and record a ruling with the binary size.
- Engine resource limits (main design 11.1): `GOMEMLIMIT` 256 MiB unless the environment sets one (`debug.SetMemoryLimit`); background mode (`--background`) sets `GOMAXPROCS=2` and 2 workers; a user scan uses at most `max(1, NumCPU/2)` workers; at most 4 downloads at the same time; one engine process at a time (file lock `engine.lock` in the data folder).
- The engine never runs `brew`, `npm`, `pip`, `docker` or `go` for the inventory. It reads files. Exceptions: one `lsof` call per scan for ports (Task 16), and the Go call check (Task 22), which needs the `go` command and runs only when `go.mod` or `go.sum` changed.
- Docker: use the Docker API only if the socket answers within 2 s. Never start Docker Desktop. The engine never pulls images. Scan one image at a time, only when its digest changed.
- File walk: only selected folders; never follow a symbolic link; skip `node_modules`, `.git`, `vendor`, `dist`, `build`, `target`, `.venv`, `venv`, `__pycache__`, `.next`, `.cache`, `Pods`, `DerivedData`, `.terraform`, `.gradle`.
- The inventory never leaves the Mac. The engine makes network requests only to the configured feed URL. The harness runs reference tools only when someone starts it. The one exception is agent access (Task 21, engine design section 12): off by default, and on only after a person confirms in a terminal.
- Confidence values, exact strings: `certain`, `not_sure`. Tier values, exact strings: `notify`, `top`, `list`, `hidden` (engine design 3.3). Verdicts: `irrelevant`, `flare_wrong`, `tool_wrong`, `accepted`. Who: `owner`, `builder`.
- Confidence reasons, exact strings: the feed hints as they are (`no_version_range`, `partial_version_range`, `mapping_not_exact`, `homebrew_confidence_low`, `homebrew_confidence_medium`, `homebrew_range_<state>`), plus `version_not_comparable`, `homebrew_vs_upstream`, `vendor_build`, `chrome_channel_<channel>`.
- Severity order (pipeline ruling 1): the highest `signals` severity of the record's CVE IDs (ID and aliases), else `Record.Severity`. `kind: malicious` is `critical` (ruling 2).
- No `TODO` stubs in committed code. Each task ends with `go test ./...` and `go vet ./...` passing, and a commit on `main`, pushed when GitHub access works (if the push fails, keep the commit local, say so in the task report, and go on). Commit messages are plain English sentences, with no co-author trailer.

## Review Focus

1. **A malformed or huge lock file** (truncated JSON, a 200 MB file). Expect: that file is skipped with an entry in `errors`, the other files are scanned, no crash. Test `TestScanMalformedLockFile` in Task 10.
2. **An app with a missing or strange Info.plist** (no version, version `1.0 (beta)`). Expect: no crash; a mapped app with a version that cannot be compared gives `not_sure` with `version_not_comparable`; an unmapped app goes to `not_checked`. Test `TestMacAppsOddPlist` in Task 13.
3. **The feed folder while the pipeline publishes** (the manifest lists a file that is missing or has another hash). Expect: that shard is refused, its old local data stays, the other shards apply, and the output says which shard is stale. Test `TestSyncMissingFile` in Task 4.
4. **A Docker socket that exists but does not answer** (Docker Desktop quit, stale socket). Expect: the Docker area is skipped after 2 s with a note; nothing starts Docker. Test `TestDockerSocketTimeout` in Task 17.
5. **A symbolic link loop, or a link out of a selected folder.** Expect: not followed, no hang. Test `TestWalkSymlinks` in Task 10.

## File Structure

```
cmd/flare-engine/main.go             CLI: sync, scan, mark, gocall (hidden)
cmd/flare-harness/main.go            CLI: run, review, report
internal/engine/config.go            engine options, defaults, data paths
internal/engine/engine.go            Run: inventory, sync, resolve, match, findings, output
internal/edb/                        engine SQLite: feed data, inputs cache, findings, marks, notified
internal/feedsync/                   manifest fetch, verify, snapshot and delta apply
internal/testfeed/                   builds the signed frozen feed for tests (uses internal/store and internal/publish)
internal/version/                    version compare per ecosystem, majors
internal/inventory/                  Component and NotChecked types, walker, fingerprints
internal/inventory/lockfiles/        code dependencies (SCALIBR extractors, direct and dev data)
internal/inventory/macapps/          apps, channels, pending relaunch
internal/inventory/homebrew/         formulae and casks
internal/inventory/runtimes/         nvm, pyenv, asdf, Homebrew, official installers, Go
internal/inventory/extensions/       VS Code, Cursor, Chrome, Firefox
internal/inventory/appleos/          macOS and Safari versions
internal/inventory/ports/            lsof listeners, process to component
internal/inventory/docker/           Docker API, images, containers, Dockerfiles
internal/match/                      resolve products, range evaluation, fix choice, confidence
internal/finding/                    Finding, key, severity, tier, actions, grouping, notifications, JSON
internal/gocall/                     Go call check with golang.org/x/vuln
internal/agent/                      agent access: settings commands, MCP server over stdio, privacy note
internal/harness/                    golden layer 1 runner, tools, ID join, compare, reviews, report
testdata/golden/feed/                frozen feed source entries and the test key pair
testdata/golden/layer1/<case>/       one input tree and expected.json per case
harness/layer2/targets.yaml          public repos (URL, commit) and images (ref, digest)
harness/layer2/reviews.json          layer 2 reviews (public names only)
```

### Task 1: Toolchain, scaffold, feed reader limits

**Files:**
- Modify: `go.mod`, `go.sum`, `internal/feed/codec.go`, `internal/lock/lock.go`, `docs/DECISIONS.md` (section 2, step 1: "Go 1.26.3 or later")
- Create: `cmd/flare-engine/main.go`, `internal/engine/config.go`
- Test: `internal/feed/feed_test.go`, `internal/engine/config_test.go`

**Interfaces:**
- Produces:
  - `engine.Options{DataDir, FeedURL, PubKeyPath string; Folders []string; Areas []string; Background bool; Workers int; Home, Root string; Now func() time.Time; NoNotifyState bool}`. `Areas` values: `mac`, `code`, `docker` (default all three). `Home` and `Root` default to the real home folder and `/`; tests point them at fixture trees.
  - `engine.DefaultOptions() Options`: `DataDir` `~/Library/Application Support/Flare/engine`, `FeedURL` `~/Library/Application Support/flare-pipeline/feed`, `PubKeyPath` `~/Library/Application Support/flare-pipeline/feed.key.pub`, `Workers` `max(1, NumCPU/2)`.
  - `engine.ApplyResourceLimits(o Options)`: sets the memory limit and, in background mode, `GOMAXPROCS(2)` and `Workers=2`.
  - `feed.ReadEntries` keeps its signature and now builds its decoder with `zstd.WithDecoderMaxMemory(64<<20)` and `zstd.WithDecoderConcurrency(1)` (pipeline ruling 8).
  - `lock.ErrLocked` message changes to "another run holds the lock" (shared by both programs).
  - Exit codes of `flare-engine`: 0 done, 1 fatal, 2 one or more areas failed (output still written), 3 locked, 4 feed refused, 64 usage.

- [ ] **Step 1: Write failing tests**
  - `TestReadEntriesRefusesHugeWindow`: a zstd frame whose header declares a 1 GiB window (build it with `zstd.WithWindowSize(1<<30)` on the encoder) makes `ReadEntries` return an error.
  - `TestDefaultOptions`: paths above, expanded to the real home folder; `Areas` is `[mac code docker]`.
  - `TestApplyResourceLimitsBackground`: `Background: true` gives `Workers==2` and `runtime.GOMAXPROCS(0)==2` (restore after the test).
- [ ] **Step 2: Run** `go test ./internal/feed/ ./internal/engine/`; FAIL.
- [ ] **Step 3: Implement.** Run `go mod edit -go=1.26.3`, `go get github.com/google/osv-scalibr@v0.5.3 golang.org/x/vuln@v1.9.0 howett.net/plist`, and pin grpc as in Global Constraints if `go build ./...` needs it. `main.go` parses subcommands `sync`, `scan`, `mark`, `gocall`; each prints "not implemented" and exits 1 until its task.
- [ ] **Step 4: Run** `go build ./... && go test ./... && go vet ./...`; PASS (the pipeline tests too).
- [ ] **Step 5: Commit** "Add the engine scaffold, raise Go to 1.26.3 and limit zstd decoder memory"

### Task 2: Engine database (feed data)

**Files:**
- Create: `internal/edb/edb.go`, `internal/edb/schema.sql` (embedded), `internal/edb/normalize.go`
- Test: `internal/edb/edb_test.go`

**Interfaces:**
- Consumes: `feed.Entry`, `feed.Record`, `feed.Signal`, `feed.EOLCycle`, `feed.Product`
- Produces:
  - `edb.Open(path string) (*DB, error)` (WAL, busy timeout 5000 ms, one writer connection, one `query_only` reader, as in `internal/store`), `(*DB).Close() error`
  - `edb.NormalizeName(ecosystem, name string) string`: PyPI lowercase with runs of `-_.` changed to `-`; Homebrew lowercase; every other ecosystem unchanged.
  - `(*DB).FeedState() (pubKeyHash string, seq int64, err error)`; `(*DB).ShardSeq(shard string) (int64, bool, error)`
  - `(*DB).ApplyShard(shard string, snapshot bool, toSeq int64, entries func(fn func(feed.Entry) error) error) (Changes, error)`: one transaction. `snapshot==true` deletes the shard's rows first. `put` upserts, `del` deletes. Sets the shard seq to `toSeq`. Returns the changed keys.
  - `edb.Changes{Packages map[PkgKey]bool; CVEs map[string]bool; All bool}`; `edb.PkgKey{Ecosystem, Name string}` (name normalized). For a record, both the old and the new affected packages count. A snapshot sets `All` for that shard's ecosystems. A `signals` entry adds its CVE to `CVEs`.
  - `(*DB).SetFeed(pubKeyHash string, seq int64) error`; `(*DB).ResetFeed() error` (deletes all feed data and shard seqs)
  - `(*DB).RecordsFor(ecosystem, name string) ([]feed.Record, error)`: indexed query on `affected(ecosystem, name_norm, record_id)`
  - `(*DB).Signals(cves []string) (map[string]feed.Signal, error)`; `(*DB).Products() ([]feed.Product, error)`; `(*DB).EOL(product string) ([]feed.EOLCycle, error)`; `(*DB).Ecosystems() (map[string]bool, error)` (ecosystems that have a shard)

- [ ] **Step 1: Write failing tests**
  - `TestApplySnapshotThenDelta`: snapshot with records A (npm `lodash`) and B (PyPI `Django`), then a delta that deletes A and puts B2 (B with a new range). `RecordsFor("npm","lodash")` is empty; `RecordsFor("PyPI","django")` returns B2; the delta `Changes.Packages` has `{npm lodash}` and `{PyPI django}`; `ShardSeq` is the delta's `toSeq`.
  - `TestApplyRollsBackOnError`: an `entries` function that returns an error after one put leaves the shard rows and seq unchanged.
  - `TestNormalizeName`: `("PyPI","Foo_Bar.baz")=="foo-bar-baz"`, `("Homebrew","OpenSSL@3")=="openssl@3"`, `("npm","@Scope/Pkg")=="@Scope/Pkg"`.
  - `TestSignalsAndProducts`: puts in the `signals` and `mapping` shards are returned by `Signals` and `Products`.
- [ ] **Step 2: Run** `go test ./internal/edb/`; FAIL.
- [ ] **Step 3: Implement** the schema (tables `feed_meta`, `shard_state`, `records(id, shard, json)`, `affected(ecosystem, name_norm, record_id)` with an index, `signals(cve, json)`, `eol(id, product, json)`, `products(id, json)`) and the methods. Store entries as JSON; do not load a whole shard in memory.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** "Add the engine database for feed data"

### Task 3: Frozen test feed

**Files:**
- Create: `internal/testfeed/testfeed.go`, `testdata/golden/feed/test.key`, `testdata/golden/feed/test.key.pub`, `testdata/golden/feed/seq1/<shard>.jsonl` (one file per shard), `testdata/golden/feed/README.md`
- Test: `internal/testfeed/testfeed_test.go`

**Interfaces:**
- Consumes: `store.Open`, `store.Put`, `store.BeginRun`, `publish.Publish`, `feed.LoadPrivateKey`
- Produces:
  - `testfeed.Build(t testing.TB, outDir string, seqDirs ...string) feed.Manifest`: for each seq folder in order, opens one temp pipeline store, puts every entry of every `<shard>.jsonl` (plain JSON lines of `feed.Entry`; the file name is the shard) and calls `publish.Publish` with the committed test key. A later seq folder holds only the changes (puts and dels) for that seq.
  - `testfeed.PubKeyPath() string` (absolute path of `test.key.pub`); `testfeed.Root() string` (absolute path of `testdata/golden/feed`)

- [ ] **Step 1: Write the source entries.** `seq1` has at minimum: `npm.jsonl` (a `lodash` record with range `introduced 0, fixed 4.17.21`, a `MAL-` record for `evil-pkg`, a record with fixes `[5.12.0, 4.4.6]` for an installed 6.x), `pypi.jsonl`, `go.jsonl` (a `stdlib` record), `homebrew.jsonl` (one record with `homebrew_confidence_medium`), `flare-macapp.jsonl` (Chrome, Firefox with `mapping_not_exact`, Firefox ESR, one `no_version_range` record), `flare-runtime.jsonl` (node and python), `flare-apple-os.jsonl` (two macOS releases and one Safari release), `debian-12.jsonl`, `alpine-v3.20.jsonl`, `signals.jsonl` (one KEV CVE, one critical CVE, one EPSS row), `eol.jsonl` (debian 10 EOL, debian 12 supported, node 16 EOL, node 22 supported), `mapping.jsonl` (the products of `mapping/products.yaml` for chrome, firefox, firefox-esr, vscode, docker-desktop). Each later task adds the entries its golden cases need, and says so. Generate the test key once with `feed.GenerateKeyFiles`; the README says it is a test key and must never sign a real feed.
- [ ] **Step 2: Write the failing test** `TestBuildVerifies`: `Build` into a temp folder; `feed.VerifyManifest` with `PubKeyPath()` passes; every shard file in the manifest exists with its SHA-256; a second seq folder `testdata/golden/feed/seq2` (one delete in `npm.jsonl`) gives a manifest with `Seq==2` and one delta for `npm`.
- [ ] **Step 3: Run** `go test ./internal/testfeed/`; FAIL. **Step 4: Implement**, run again; PASS.
- [ ] **Step 5: Commit** "Add the frozen test feed and its test key"

### Task 4: Sync

**Files:**
- Create: `internal/feedsync/feedsync.go`, `internal/feedsync/source.go`
- Modify: `cmd/flare-engine/main.go` (`sync` command)
- Test: `internal/feedsync/feedsync_test.go`

**Interfaces:**
- Consumes: `testfeed.Build`, `edb.DB.ApplyShard`, `edb.DB.ShardSeq`, `edb.DB.FeedState`, `edb.DB.SetFeed`, `edb.DB.ResetFeed`, `feed.VerifyManifest`, `feed.ReadEntries`
- Produces:
  - `feedsync.Open(feedURL string) (Source, error)`: a local folder path, `file://` URL, or `http://`/`https://` base URL. `Source` has `Get(ctx, relPath string) (io.ReadCloser, error)`.
  - `feedsync.Sync(ctx context.Context, db *edb.DB, src Source, pub ed25519.PublicKey, need []string, tmpDir string) (Result, error)`
  - `feedsync.Result{Seq int64; Applied []string; Stale map[string]string; Missing []string; Changes edb.Changes}`. `Stale` maps a shard to the reason it was not updated. `Missing` lists needed shards that are not in the manifest.
  - `feedsync.ErrBadSignature` (wraps `feed.ErrBadSignature`), `feedsync.ErrSeqBackward`
  - `feedsync.NeededShards(ecosystems []string) []string`: always `signals`, `mapping`, `eol`, `flare-macapp`, `flare-runtime`, `flare-apple-os`, `homebrew`; plus `feed.ShardID(e)` for each ecosystem in the inventory.
  - `flare-engine sync [--feed URL] [--pubkey PATH] [--data DIR] [--reset]`

- [ ] **Step 1: Write failing tests** (all with `testfeed.Build`)
  - `TestSyncFirstRun`: empty database, `need` = `[npm signals mapping]`; afterwards `RecordsFor("npm","lodash")` has the record, and no `pypi` rows exist (not needed, not downloaded: count `Get` calls with a wrapping `Source`).
  - `TestSyncDeltaEqualsSnapshot`: sync seq 1, build seq 2, sync again: only the `npm` delta is downloaded, and the database content for `npm` equals a fresh sync of seq 2 from snapshots.
  - `TestSyncBadSignature`: flip one byte of the manifest body; `ErrBadSignature`; nothing applied; a manifest signed with another key gives the same.
  - `TestSyncMissingFile` (Review Focus 3): delete one listed shard file and change another's bytes; those two shards are in `Stale` with their old rows kept; the others apply.
  - `TestSyncSeqBackward`: local seq 2, feed seq 1: `ErrSeqBackward`, nothing changes. With `--reset` (`ResetFeed` first), the sync applies seq 1.
  - `TestSyncHTTP`: the same feed served by `httptest.NewServer(http.FileServer(...))` syncs equal to the folder source; at most 4 requests run at the same time (count with an atomic in the handler).
  - `TestSyncDeletesTempFiles`: `tmpDir` is empty after `Sync`.
- [ ] **Step 2: Run** `go test ./internal/feedsync/`; FAIL.
- [ ] **Step 3: Implement.** Verify the manifest before any download. Seq rule (plan ruling, see handoff): a feed seq lower than the stored seq, or a public key hash that differs from the stored one, is refused with `ErrSeqBackward` and nothing changes; `--reset` calls `ResetFeed` and syncs from snapshots. For each needed shard: if its stored seq equals the manifest shard seq, skip; if a chain of listed deltas starts at the stored seq and reaches the shard seq, apply the deltas in order; else apply the snapshot. Download each file to `tmpDir`, check size and SHA-256 against the manifest before apply, delete it after apply. A shard listed in `need` that is not in the manifest is not an error; it goes in `Missing`, and `engine.Run` (Task 11) passes the feed ecosystems to `match.Resolve`, which reports those components as not checked.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** "Add feed sync with signature, hash and seq checks"

### Task 5: Version compare

**Files:**
- Create: `internal/version/version.go`
- Test: `internal/version/version_test.go`

**Interfaces:**
- Produces:
  - `version.Compare(ecosystem, a, b string) (int, error)`; `version.ErrNotComparable`
  - `version.Major(ecosystem, v string) (string, error)`: the part that names a major line.
  - Ecosystem rules: `npm`, `Go`, `PyPI`, `Debian:*`, `Alpine:*`, `Ubuntu:*`, `VSCode` use `github.com/google/osv-scalibr/semantic` (`semantic.Parse(v, ecosystem)` then `CompareStr`). `Homebrew`: split a trailing `_N` revision, compare the rest as dotted, then the revision as a number. `Flare:macapp`, `Flare:runtime`, `Flare:apple-os`, `Flare:browser-extension`: dotted (numeric parts, a leading `v` removed, a non-numeric part makes `ErrNotComparable`). Go accepts a leading `v` and `go` (`go1.22.1`).
  - Major rules: semver ecosystems: the first number, except `0.x` where the major is `0.x` (for example `0.4`); Go `stdlib` and `toolchain` and `Flare:runtime`: the first two numbers (`1.22`, `3.12`); `Flare:apple-os`: the first number; Homebrew and Flare apps: the first number; Debian, Alpine, Ubuntu: `""` (no major rule; distro fixes are always in the same release).

- [ ] **Step 1: Write failing tests** `TestCompare` as a table: Debian `1:2.30-1+deb11u1` > `1:2.30-1`; Alpine `1.2.3-r1` < `1.2.3-r10`; PyPI `1.0rc1` < `1.0`; npm `1.2.3-beta.1` < `1.2.3`; Go `1.22.0` > `1.21.9`; Go `go1.22.1` == `1.22.1`; Homebrew `2.9.3_1` > `2.9.3`, `2.9.3_10` > `2.9.3_9`, `3.0` > `2.9.3_9`; dotted `131.0.6778.86` > `131.0.6778.9`; dotted `1.0 (beta)` gives `ErrNotComparable`. `TestMajor`: npm `6.2.1`→`6`, npm `0.4.2`→`0.4`, Go stdlib `1.22.3`→`1.22`, Flare:runtime `3.12.1`→`3.12`, Flare:apple-os `15.5`→`15`, Debian:12 `1.2-3`→`""`.
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run**; PASS.
- [ ] **Step 5: Commit** "Add version compare and major lines for each ecosystem"

### Task 6: Range evaluation and fix choice

**Files:**
- Create: `internal/match/affects.go`, `internal/match/fix.go`
- Test: `internal/match/affects_test.go`, `internal/match/fix_test.go`

**Interfaces:**
- Consumes: `version.Compare`, `version.Major`, `feed.Affected`, `feed.Range`
- Produces:
  - `match.Affects(ecosystem string, a feed.Affected, installed string) (bool, error)`: OSV rules. A version listed in `a.Versions` is affected. For each range, events sorted by version: `introduced` opens, `fixed` closes (not affected at the fixed version), `last_affected` closes after that version, `limit` caps. `introduced: "0"` is the lowest version. An affected entry with no ranges and no versions affects every version (the record has `no_version_range`). A compare error returns `version.ErrNotComparable`.
  - `match.ChooseFix(ecosystem, installed string, fixed []string) Fix`; `match.Fix{Version string; OtherMajor bool; NoFix bool}`. Rule (pipeline ruling 3): the lowest fixed version above `installed` in the same major; else the lowest fixed version in a higher major with `OtherMajor=true` ("upgrade to a supported major"); never a lower major; `NoFix=true` when nothing qualifies.

- [ ] **Step 1: Write failing tests**
  - `TestAffects` table: range `[introduced 0, fixed 4.17.21]`: `4.17.20` true, `4.17.21` false, `5.0.0` false. Range `[introduced 1.0.0, last_affected 1.2.0]`: `1.2.0` true, `1.2.1` false. Two ranges `[0, fixed 3.8.19]` and `[3.9.0, fixed 3.9.19]`: `3.9.18` true, `3.8.19` false. Homebrew `[introduced 2.9.3_1]` with no fix: `2.9.3` false, `2.9.3_1` true, `3.0` true. `Versions: ["1.0.1"]`, no ranges: `1.0.1` true, `1.0.2` false. No ranges, no versions: true. Dotted `1.0 (beta)`: `ErrNotComparable`.
  - `TestChooseFix` table: installed `6.2.0`, fixed `[5.12.0, 4.4.6]` gives `NoFix=true` (both lower). Installed `6.2.0`, fixed `[6.2.5, 7.0.1]` gives `6.2.5`. Installed `6.2.0`, fixed `[5.12.0, 7.0.1]` gives `7.0.1` with `OtherMajor=true`. Installed `4.4.1`, fixed `[5.12.0, 4.4.6]` gives `4.4.6`. Debian, installed `1.2-3`, fixed `[1.2-3+deb12u1]` gives `1.2-3+deb12u1`.
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run**; PASS.
- [ ] **Step 5: Commit** "Add OSV range evaluation and fixed version choice"

### Task 7: Components, product resolve and matcher

**Files:**
- Create: `internal/inventory/inventory.go`, `internal/match/resolve.go`, `internal/match/match.go`
- Test: `internal/match/resolve_test.go`, `internal/match/match_test.go`

**Interfaces:**
- Consumes: `edb.DB.RecordsFor`, `edb.DB.Products`, `edb.DB.Ecosystems`, `match.Affects`
- Produces:
  - `inventory.Kind` constants: `KindApp="app"`, `KindFormula="formula"`, `KindCask="cask"`, `KindExtension="extension"`, `KindPackage="package"`, `KindImagePackage="image_package"`, `KindOS="os"`, `KindRuntime="runtime"`, `KindBaseImage="base_image"`.
  - `inventory.Component{Kind Kind; Ecosystem, Name, Version string; SourceID string; Location Location; Dep *DepInfo; App *AppInfo; Runtime *RuntimeInfo; Exposure Exposure}`. `SourceID` is the raw identity (bundle ID, cask, extension ID, formula, image ref).
  - `inventory.Location{Path, Repo, ImageRef, ImageDigest string}`; `inventory.DepInfo{LockFile string; Direct, DirectKnown, Dev bool; Chain []string; GoCalled *bool}`; `inventory.AppInfo{BundleID, Channel string; UpdatePending bool; RunningVersion string}`; `inventory.RuntimeInfo{Manager string}` (`nvm`, `pyenv`, `asdf`, `homebrew`, `official`, `apple`, `goroot`); `inventory.Exposure{Exposed bool; Reason string; Port int}`
  - `inventory.NotChecked{Kind Kind; Name, Version, Location, Reason string}`. Reasons, exact strings: `not_in_mapping`, `ecosystem_not_in_feed`, `distro_not_in_feed`, `no_tag`, `unparsed`, `eol_product_unknown`.
  - `match.Resolve(products []feed.Product, feedEcos map[string]bool, comps []inventory.Component) ([]inventory.Component, []inventory.NotChecked)`: an app (by bundle ID), cask (by cask name) or extension (by extension ID) found in a product gets `Ecosystem` from `mapping.Ecosystem(kind)` and `Name` = product ID. Firefox: bundle ID `org.mozilla.firefox` gives `firefox-esr` when `App.Channel=="esr"`, else `firefox`. A component whose ecosystem has no shard in the feed goes to not checked (`ecosystem_not_in_feed`, or `distro_not_in_feed` for image packages). An unmapped app, cask or extension goes to not checked (`not_in_mapping`); a cask that maps is dropped when the same product is also found as an app (one component per product and path).
  - `match.Match{Component inventory.Component; Record feed.Record; Affected feed.Affected; Confidence string; Reasons []string}`
  - `match.MatchAll(db *edb.DB, comps []inventory.Component) ([]Match, error)`
  - Confidence rules: `not_sure` when the record has any hint; when `version.ErrNotComparable` (reason `version_not_comparable`, and the component counts as affected); when a `KindRuntime` or `KindFormula` component with `Runtime.Manager` `homebrew` matches a `Flare:runtime` record (`homebrew_vs_upstream`, engine design 5.5); when `Runtime.Manager=="apple"` (`vendor_build`); when `App.Channel` is set, not `stable`, and the product is `chrome` (`chrome_channel_<channel>`). Exception (pipeline ruling 6, plan ruling): the hint `mapping_not_exact` is ignored for `firefox` and `firefox-esr` when `App.Channel` is known, because the channel picks the product. A malicious record is matched like any other. When `App.RunningVersion` is set and lower than `Version` (Task 13), the matcher evaluates the ranges with `RunningVersion`.

- [ ] **Step 1: Write failing tests** (database from `testfeed.Build` plus `feedsync.Sync`)
  - `TestResolveFirefoxChannel`: Firefox app with `Channel` `esr` resolves to `firefox-esr`; with `release` to `firefox`.
  - `TestResolveNotChecked`: an app with bundle ID `com.example.unknown` gives not checked `not_in_mapping`; an npm component when the feed has no `npm` shard gives `ecosystem_not_in_feed`; a `Ubuntu:22.04` image package gives `distro_not_in_feed`.
  - `TestMatchCertainAndNotSure`: npm `lodash@4.17.20` gives one `certain` match; `lodash@4.17.21` gives none; the Homebrew record with `homebrew_confidence_medium` gives `not_sure` with that reason; Homebrew-managed `node` runtime against the `Flare:runtime` node record gives `not_sure` with `homebrew_vs_upstream`; the same version from `nvm` gives `certain`.
  - `TestMatchFirefoxExactWithChannel`: the Firefox record with `mapping_not_exact` and a matching range gives `certain` when the channel is known, `not_sure` when it is empty.
  - `TestMatchChromeExtended`: Chrome with `Channel` `extended` gives `not_sure` with `chrome_channel_extended`.
  - `TestMatchPyPINormalized`: component `PyPI` `Foo_Bar` matches a record for `foo-bar`.
- [ ] **Step 2: Run** `go test ./internal/match/`; FAIL. **Step 3: Implement.** **Step 4: Run**; PASS.
- [ ] **Step 5: Commit** "Add inventory types, product resolve and the matcher"

### Task 8: Severity and urgency tier

**Files:**
- Create: `internal/finding/severity.go`, `internal/finding/tier.go`
- Test: `internal/finding/tier_test.go`

**Interfaces:**
- Consumes: `feed.Record`, `feed.Signal`, `inventory.Component`
- Produces:
  - `finding.Severity(rec feed.Record, sig map[string]feed.Signal) feed.Severity`: highest signal severity among the record ID and aliases that start with `CVE-`; else the record severity; `kind: malicious` gives `critical` with source `malicious`. For an `os_release` record, the highest over all aliases.
  - `finding.Facts{Severity string; KEV bool; Malicious bool; Exposed bool; Confidence string; Class string; Dev bool; GoCalled *bool; EOL bool}`. `Class` values: `tool` (app, cask, formula, extension, runtime, os), `code` (package), `image` (image package, base image).
  - `finding.Tier(f Facts) string`, the rules of engine design 3.3, 5.2, 5.4 and main design 7.2 and 7.4:
    1. `Malicious` gives `notify` (any confidence).
    2. `not_sure`: `top` if severity is `high` or `critical` (KEV included), else `hidden`.
    3. `KEV` gives `notify`.
    4. `EOL` gives `list`.
    5. `low` gives `hidden`.
    6. `critical`: `tool` gives `notify` if `Exposed`, else `top`. `code` gives `notify` if not `Dev` and `GoCalled` is not false, else `list`. `image` gives `notify` if `Exposed`, else `top`.
    7. `high`, `medium`, `unknown` give `list`.
  - `finding.MoreUrgent(old, new Facts, oldTier, newTier string) bool`: true for a higher tier, a new KEV, a higher severity, or not exposed to exposed (engine design 3.3).

- [ ] **Step 1: Write the failing test** `TestTier` as a table with one row per rule branch, at minimum: malicious not_sure dev code gives `notify`; not_sure critical KEV gives `top`; not_sure medium gives `hidden`; certain KEV low code dev gives `notify`; certain critical tool exposed gives `notify`; certain critical tool not exposed gives `top`; certain critical code runtime gives `notify`; certain critical code dev gives `list`; certain critical code with `GoCalled=false` gives `list`; certain critical image not exposed gives `top`; certain critical image exposed gives `notify`; certain high tool exposed gives `list`; certain unknown gives `list`; certain low gives `hidden`; EOL gives `list`. `TestSeverityFromSignals`: a record with severity `medium` and an alias CVE whose signal says `critical` gives `critical`; a malicious record with `unknown` gives `critical`. `TestMoreUrgent`: `list`→`top` true; same tier with a new KEV true; `top`→`list` false.
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run**; PASS.
- [ ] **Step 5: Commit** "Add severity order and urgency tiers"

### Task 9: Finding record, key, actions and output

**Files:**
- Create: `internal/finding/finding.go`, `internal/finding/key.go`, `internal/finding/actions.go`, `internal/finding/output.go`
- Test: `internal/finding/finding_test.go`

**Interfaces:**
- Consumes: `match.Match`, `match.ChooseFix`, `finding.Severity`, `finding.Tier`
- Produces:
  - `finding.Finding{Key string; Component inventory.Component; Kind string; VulnID, RecordID string; Aliases []string; Summary string; Severity feed.Severity; KEV *feed.KEVInfo; AppleExploited bool; EPSS, Percentile float64; Exposed bool; ExposedReason string; Confidence string; Reasons []string; Ranges []feed.Range; Fix match.Fix; Action Action; Proof []string; FirstSeen time.Time; Tier string; Blast Blast; Mark *Mark}` with JSON names in `snake_case`.
  - `finding.Blast{Direct, DirectKnown, Dev bool; Chain []string; Places int; GoCalled *bool}`; `finding.Action{Type, Title, Command string; Steps []string}`; `finding.Mark{Who, Verdict, Reason string; Date time.Time}`
  - `finding.PrimaryID(rec feed.Record) string`: the first `CVE-` ID among the ID and aliases (sorted), else the record ID.
  - `finding.Key(c inventory.Component, kind, primaryID string) string`: `kind|ecosystem|name|location|version|id`, where location is `ImageDigest`, else `Repo + ":" + LockFile` relative to the repo, else `Path`. For an EOL finding, `id` is `eol:<product>:<cycle>` (engine design 6.1).
  - `finding.Build(ms []match.Match, sig map[string]feed.Signal, now time.Time) []Finding`: one finding per (component, primary ID); when two matches give the same key, `certain` wins and the proof lists are joined (for example a Homebrew `node` matched by a Homebrew record and a `Flare:runtime` record). `update_app` becomes `relaunch` when `App.UpdatePending` (main design 6.1 step 5). `Places` counts the findings with the same ecosystem, name, version and ID.
  - Action commands (exact text): `brew_upgrade`: `brew upgrade <formula>` (casks: `brew upgrade --cask <cask>`); `bump_dependency`: npm `npm install <pkg>@<fix>`, PyPI `pip install '<pkg>>=<fix>'`, Go `go get <module>@v<fix>`, each with the lock file in `Steps`; `remove_package`: `Steps` = remove the package, change to a safe version if one exists, rotate secrets on this Mac; `update_os`: `Title` "Update macOS to <fix>" (or Safari); `update_app`: `Title` "Update <product name> to <fix>"; `relaunch`: `Title` "Relaunch <product name>"; `rebuild_image`: `Title` "Rebuild <image> on <newer tag>"; `remove_or_mitigate`: `Title` "No fix exists: remove <name> or limit its use". With `Fix.OtherMajor`, the title says "Upgrade to a supported major (<fix>)". With `Fix.NoFix` (fixes exist only in lower majors, or none), the action type is `remove_or_mitigate` with the title "No fix in your major version: upgrade to a supported major, or remove <name>" when the record has fixed versions, else the `remove_or_mitigate` title above.
  - `finding.Output{Schema int; Generated time.Time; FeedSeq int64; Stale map[string]string; Actions []ActionGroup; Findings []Finding; Marked []Finding; NotChecked []inventory.NotChecked; Notifications []Notification; Errors []string}` with `Schema=1`; `finding.ActionGroup{Action Action; Tier string; FindingKeys []string}`.
  - `finding.Group(fs []Finding) []ActionGroup`: one group per (action type, component name, location, fix version); the tier is the highest tier of its findings; `hidden` findings make no group. Order (main design 7.3): tier, then KEV first, then exposed, then severity, then highest EPSS, then name.

- [ ] **Step 1: Write failing tests**: `TestKeyStable` (same inputs give the same key; another version gives another key; the EOL form); `TestBuildMergesCertainWins`; `TestRelaunch`; `TestGroupOneImageManyCVEs` (40 findings on one image digest with the same `rebuild_image` fix give one group with tier = the highest); `TestGroupOrder` (a `notify` KEV group comes before a `notify` exposed critical group, which comes before a `top` group); `TestOtherMajorTitle`; `TestOutputJSON` (golden JSON of a small `Output`, field names in `snake_case`, `schema` 1).
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run**; PASS.
- [ ] **Step 5: Commit** "Add the finding record, finding key, actions and grouping"

### Task 10: Code dependency scan

**Files:**
- Create: `internal/inventory/walk.go`, `internal/inventory/lockfiles/lockfiles.go`, `internal/inventory/lockfiles/direct.go`, fixtures under `internal/inventory/lockfiles/testdata/`
- Test: `internal/inventory/walk_test.go`, `internal/inventory/lockfiles/lockfiles_test.go`

**Interfaces:**
- Produces:
  - `inventory.Walk(roots []string, skip map[string]bool, fn func(path string, d fs.DirEntry) error) error`: never follows a symbolic link; skips the Global Constraints folder names.
  - `lockfiles.Scan(ctx context.Context, roots []string, cache Cache) (Result, error)`; `lockfiles.Result{Components []inventory.Component; NotChecked []inventory.NotChecked; Errors []string; Inputs []Input}`; `lockfiles.Input{Path, Fingerprint string}` (fingerprint = SHA-256 of the lock file plus its manifest file); `lockfiles.Cache` has `Get(path, fingerprint string) ([]inventory.Component, bool)`.
  - SCALIBR extractors used: `javascript/packagelockjson`, `javascript/yarnlock`, `javascript/pnpmlock`, `python/requirements`, `python/poetrylock`, `python/uvlock`, `python/pipfilelock`, `go/gomod`. Dev data from `osv.DepGroups` (`dev` in the groups).
  - Direct data (SCALIBR has none): npm, yarn, pnpm: the names in `package.json` `dependencies`, `devDependencies`, `optionalDependencies` next to the lock file are direct; `devDependencies` names are `Dev` when the extractor gave no groups. PyPI `requirements*.txt`: all direct. Poetry, uv, Pipfile: direct = names in `pyproject.toml` or `Pipfile` next to it. Go: read `go.mod` yourself; a `require` line with `// indirect` is not direct. When no manifest exists, `DirectKnown=false`.
  - Chain: for `package-lock.json` v2 and v3 only, the shortest path of package names from a direct dependency, from the nested `node_modules/` keys and each package's `dependencies`.
  - Lock files of ecosystems that are not supported here (`Cargo.lock`, `Gemfile.lock`, `composer.lock`, Maven `pom.xml`, Gradle lock files) are reported as `NotChecked` with `ecosystem_not_in_feed`.
  - `Location.Repo` is the nearest parent folder that has `.git`, else the selected root.

- [ ] **Step 1: Write failing tests** with fixtures:
  - `TestPackageLockDevDirectChain`: `lodash` direct runtime; `chalk` dev; a transitive `minimist` with chain `[mkdirp minimist]`.
  - `TestPnpmV9DevFromPackageJSON`: a pnpm v9 lock with `vitest` in `devDependencies` gives `Dev=true`.
  - `TestGoModIndirect`: `golang.org/x/text` with `// indirect` gives `Direct=false, DirectKnown=true`; the `stdlib` component from the `go` line exists.
  - `TestUnsupportedLockFile`: `Cargo.lock` gives not checked.
  - `TestScanMalformedLockFile` (Review Focus 1): a truncated `package-lock.json` gives one entry in `Errors` and the other fixture files still give components.
  - `TestWalkSymlinks` (Review Focus 5): a link loop and a link to a folder outside the root are not followed; the walk ends.
  - `TestCacheHit`: a second scan with the same fingerprints calls no extractor (count with a wrapper).
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run**; PASS.
- [ ] **Step 5: Commit** "Add the code dependency scan with direct and dev data"

### Task 11: Engine run, scan command and golden layer 1 runner

**Files:**
- Create: `internal/engine/engine.go`, `internal/harness/golden.go`, `testdata/golden/layer1/code-npm/`, `testdata/golden/layer1/code-pypi/`, `testdata/golden/layer1/code-go/`, `testdata/golden/layer1/code-malicious/`, `testdata/golden/layer1/code-fix-other-major/`, `testdata/golden/layer1/feed-bad-signature/`
- Modify: `cmd/flare-engine/main.go` (`scan`), `internal/edb/` (tables `inputs` and `findings`)
- Test: `internal/harness/golden_test.go`, `internal/engine/engine_test.go`

**Interfaces:**
- Consumes: everything above
- Produces:
  - `engine.Run(ctx context.Context, o Options) (finding.Output, error)`: lock, inventory for the selected areas, `feedsync.NeededShards`, sync, resolve, match, build findings, apply marks (Task 18 fills this in; until then no marks), group, store findings (`FirstSeen` kept from the stored finding with the same key), return the output. An area that fails adds to `Errors` and the run continues (exit code 2).
  - `flare-engine scan [--folders a,b] [--areas mac,code,docker] [--format json|text] [--background] [--no-sync] [--no-notify-state] [--home DIR] [--root DIR]`. `text` prints counts by tier and action, the not checked list and the feed state.
  - Golden case layout: `testdata/golden/layer1/<case>/input/` (a tree with `home/`, `root/`, `code/` folders as needed), `expected.json` = a list of `{key, confidence, tier, action_type, fix}` plus optional `not_checked` and `error` (for example `feed_refused`). `case.json` gives `areas`, the feed seq folders to build, and optional fake ports and Docker data (Tasks 16 and 17).
  - `harness.RunGolden(t *testing.T, caseDir string)`: builds the feed with `testfeed.Build`, runs `engine.Run` with `Home`, `Root` and `Folders` inside the case input and `NoNotifyState`, and compares. A finding that is new, missing, or has another confidence, tier, action type or fix fails, with a diff in the message.
  - `TestGolden` runs every case folder under `testdata/golden/layer1/`.

- [ ] **Step 1: Write the golden cases first** (expected results by hand from the frozen feed): `code-npm` (direct runtime `lodash@4.17.20` critical gives `notify`; the same package as a dev dependency in a second repo gives `list`); `code-pypi`; `code-go` (`stdlib` from the `go` line); `code-malicious` (`evil-pkg` gives `notify` with `remove_package`); `code-fix-other-major` (installed 6.x, fixes only in lower majors: `remove_or_mitigate`, never a downgrade); `feed-bad-signature` (expected error `feed_refused`, no findings).
- [ ] **Step 2: Run** `go test ./internal/harness/ -run TestGolden`; FAIL.
- [ ] **Step 3: Implement** `engine.Run`, the `scan` command and `RunGolden`.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** "Add the engine run, the scan command and the golden layer 1 runner"

### Task 12: Incremental work

**Files:**
- Modify: `internal/engine/engine.go`, `internal/edb/` (inputs cache, stored components)
- Test: `internal/engine/incremental_test.go`

**Interfaces:**
- Produces:
  - Each scanner gets a `Cache` backed by the `inputs` table (`path`, `kind`, `fingerprint`, components as JSON). Fingerprints (main design 11.1): lock file and manifest SHA-256; `Info.plist` modification time and size; image digest; extension folder name; Cellar formula folder listing.
  - After a sync, `engine.Run` matches again only the components whose input changed or whose `edb.PkgKey` is in `Changes.Packages` (all components of an ecosystem when `Changes.All`); stored findings of other components are kept, and their tier is computed again from fresh signals when `Changes.CVEs` has one of their IDs.
  - `engine.Stats{Matched, Reused, InputsRead, InputsCached int}` in the text output.

- [ ] **Step 1: Write failing tests**
  - `TestSecondRunReusesAll`: two runs on the same `code-npm` input with no feed change: the second has `Matched==0`, `InputsCached==InputsRead`, and the same output.
  - `TestDeltaRematchesOnlyChanged`: a seq 2 that changes only the `lodash` record: the second run matches only `lodash` components, and its finding has the new range result.
  - `TestSignalChangeUpdatesTier`: a seq 2 that adds the `lodash` CVE to KEV changes that finding to `notify` with no new match.
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run**; PASS.
- [ ] **Step 5: Commit** "Scan and match again only the inputs and records that changed"

### Task 13: Mac apps

**Files:**
- Create: `internal/inventory/macapps/macapps.go`, `testdata/golden/layer1/mac-apps/`, `testdata/golden/layer1/mac-firefox-channels/`, `testdata/golden/layer1/mac-relaunch/`
- Test: `internal/inventory/macapps/macapps_test.go`

**Interfaces:**
- Produces:
  - `macapps.Scan(root, home string, cache Cache, procs ProcessLister) (Result, error)`: reads `<root>/Applications/*.app/Contents/Info.plist` and `<home>/Applications/*.app/Contents/Info.plist` (one level, plus one level of subfolders such as `Utilities`) with `howett.net/plist`. Version = `CFBundleShortVersionString`, else `CFBundleVersion`. Component `KindApp`, `SourceID` = `CFBundleIdentifier`, `Location.Path` = the `.app` path.
  - Firefox channel: `Contents/Resources/defaults/pref/channel-prefs.js`, the value of `pref("app.update.channel", "<x>")`. Chrome channel: `KSChannelID` in `Info.plist` (missing means `stable`).
  - Pending relaunch: `macapps.ProcessLister` has `Running() ([]Process, error)`, `Process{PID int; ExecPath string; Start time.Time}` (production: `kern.proc.all` and `kern.procargs2` through `golang.org/x/sys/unix`, no subprocess). An app with a running process whose `ExecPath` is in the bundle and whose `Start` is before the `Info.plist` modification time gets `UpdatePending=true`. `RunningVersion` = the version stored for this path at the last scan (plan ruling, see handoff). The matcher uses `RunningVersion` when it is set and lower than `Version`, so the findings fixed by the downloaded update show with the `relaunch` action. With no stored version (first scan), the on-disk version is used.
  - Unmapped apps go to not checked through `match.Resolve` (pipeline ruling 5).

- [ ] **Step 1: Write golden cases**: `mac-hints` (a high `no_version_range` record gives `not_sure`, tier `top`, reason `no_version_range`; a high `partial_version_range` record in range gives `not_sure`; a medium `no_version_range` record gives `hidden`); `mac-apps` (Chrome with an old version gives a KEV finding `notify` with `update_app`; an unknown app is in `not_checked` with `not_in_mapping`; VS Code with a fixed version gives nothing); `mac-firefox-channels` (Firefox `release` and Firefox ESR `esr` each match only their own records, `certain`); `mac-relaunch` (fake process list and a stored older version: the finding has `relaunch`). Add the needed records to `testdata/golden/feed/seq1/flare-macapp.jsonl` and `signals.jsonl`.
- [ ] **Step 2: Write the failing unit test** `TestMacAppsOddPlist` (Review Focus 2): a bundle with no `Info.plist`, one with no version, one with version `1.0 (beta)` for a mapped product: no crash; the mapped one matches with `not_sure` and `version_not_comparable`.
- [ ] **Step 3: Run**; FAIL. **Step 4: Implement.** **Step 5: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 6: Commit** "Add the Mac app scan with channels and pending relaunch"

### Task 14: Homebrew and runtimes

**Files:**
- Create: `internal/inventory/homebrew/homebrew.go`, `internal/inventory/runtimes/runtimes.go`, `testdata/golden/layer1/mac-homebrew/`, `testdata/golden/layer1/mac-runtimes/`
- Test: `internal/inventory/homebrew/homebrew_test.go`, `internal/inventory/runtimes/runtimes_test.go`

**Interfaces:**
- Produces:
  - `homebrew.Scan(root string, cache Cache) (Result, error)`: prefixes `<root>/opt/homebrew` and `<root>/usr/local`. Formulae: `Cellar/<name>/<version>/` (every installed version folder), component `KindFormula`, ecosystem `Homebrew`, name lowercase. Casks: `Caskroom/<cask>/<version>/`, component `KindCask`, `SourceID` = cask name (resolved to a product by `match.Resolve`). The SCALIBR `os/homebrew` extractor may read the Cellar; the folder layout above is the contract.
  - `runtimes.Scan(root, home string) (Result, error)`, components `KindRuntime`:
    - node, ecosystem `Flare:runtime`, name `node`: `<home>/.nvm/versions/node/v<X>` (`nvm`), `<home>/.asdf/installs/nodejs/<X>` (`asdf`), `<root>/opt/homebrew/Cellar/node*/<X>` (`homebrew`), `<root>/usr/local/include/node/node_version.h` (`official`, read `NODE_MAJOR_VERSION`, `NODE_MINOR_VERSION`, `NODE_PATCH_VERSION`).
    - python, ecosystem `Flare:runtime`, name `python`: `<home>/.pyenv/versions/<X>` (`pyenv`), `<home>/.asdf/installs/python/<X>` (`asdf`), `Cellar/python@*/<X>` (`homebrew`), `<root>/Library/Frameworks/Python.framework/Versions/<M.m>/` with the full version from its `Resources/Info.plist` (`official`), the Command Line Tools Python under `<root>/Library/Developer/CommandLineTools/Library/Frameworks/Python3.framework` (`apple`).
    - go, ecosystem `Go`, name `stdlib`: `<root>/usr/local/go/VERSION` (`official`), `Cellar/go/<X>` (`homebrew`), `<home>/go/pkg/mod/golang.org/toolchain@v0.0.1-go<X>.*` (`goroot`).
  - A Homebrew `node`, `python@X` or `go` formula is reported both as a formula (matched against Homebrew records) and as a runtime with `Manager=homebrew` (matched against upstream records as `not_sure`); `finding.Build` merges the same CVE with `certain` winning.
  - Runtime EOL: `finding.Build` adds an EOL finding (kind `eol`, tier `list`, action `update_app` to the latest supported cycle) when the runtime's cycle (`version.Major`) is `eol: true` in the `eol` data for `nodejs`, `python` or `go`.

- [ ] **Step 1: Write golden cases**: `mac-homebrew` (formula `openssl@3` with a vulnerable version gives `brew_upgrade`; the record with `homebrew_confidence_medium` gives `not_sure`, high severity, tier `top`; a cask `google-chrome` resolves to the Chrome product); `mac-runtimes` (nvm `v16.20.0` gives an EOL finding and a `certain` CVE finding; Homebrew `node` with the same CVE in both Homebrew and upstream records gives one `certain` finding; CLT Python gives `not_sure` with `vendor_build`).
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** "Add the Homebrew and runtime scans with runtime end of life"

### Task 15: Extensions, macOS and Safari

**Files:**
- Create: `internal/inventory/extensions/extensions.go`, `internal/inventory/appleos/appleos.go`, `testdata/golden/layer1/mac-extensions/`, `testdata/golden/layer1/mac-os/`
- Test: `internal/inventory/extensions/extensions_test.go`, `internal/inventory/appleos/appleos_test.go`

**Interfaces:**
- Produces:
  - `extensions.Scan(home string, cache Cache) (Result, error)`:
    - VS Code and Cursor: `<home>/.vscode/extensions/extensions.json` and `<home>/.cursor/extensions/extensions.json` (`identifier.id` and `version`), ecosystem `VSCode`, `KindExtension`, name = the lowercase extension ID. Read the file yourself; the SCALIBR extractor reads only the VS Code path.
    - Chrome: every profile folder (`Default`, `Profile *`) under `<home>/Library/Application Support/Google/Chrome/`, `Extensions/<id>/<version>_0/manifest.json`; `SourceID` = extension ID, ecosystem `Flare:browser-extension`.
    - Firefox: every profile in `<home>/Library/Application Support/Firefox/Profiles/*/extensions.json` (`addons[].id`, `version`, skip `location` `app-system-defaults` and `app-builtin`), ecosystem `Flare:browser-extension`.
    - Browser extensions not in the mapping go to not checked as one entry per browser with the count ("12 Chrome extensions", reason `not_in_mapping`), to keep the list short. VS Code extensions use the `vscode` shard when the feed has it; else not checked `ecosystem_not_in_feed`, also as one entry with the count.
  - `appleos.Scan(root string) (Result, error)`: `<root>/System/Library/CoreServices/SystemVersion.plist` `ProductVersion` gives component `KindOS`, ecosystem `Flare:apple-os`, name `macOS`; `<root>/Applications/Safari.app/Contents/Info.plist` gives name `Safari`. Exposure: Safari is `internet_content` (it is not in the mapping file; this is a fixed engine rule).
  - An `os_release` record match makes one finding per release record (for `os_release` records the key ID is the record ID, not a CVE), with severity, KEV and `AppleExploited` from its aliases; `finding.Group` puts all of them in one `update_os` group per OS component with the highest fix.

- [ ] **Step 1: Write golden cases**: `mac-extensions` (a VS Code extension with a record in a test `vscode.jsonl` shard gives `update_app`; three Chrome extensions give one not checked entry with count 3); `mac-os` (macOS `15.5` with two later releases in the frozen feed gives two findings in one `update_os` group; the release whose alias is in KEV makes the group `notify`).
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** "Add the extension, macOS and Safari scans"

### Task 16: Exposure

**Files:**
- Create: `internal/inventory/ports/ports.go`, `testdata/golden/layer1/mac-exposure/`
- Test: `internal/inventory/ports/ports_test.go`

**Interfaces:**
- Produces:
  - `ports.Listener{PID int; Command string; Addr string; Port int}`; `ports.Lister` has `Listening(ctx) ([]Listener, error)`. Production: one call of `lsof -nP -iTCP -sTCP:LISTEN -FpcnT` with a 5 s timeout, parsed from the `-F` field output.
  - `ports.Apply(comps []inventory.Component, ls []Listener, exec func(pid int) (string, error), products []feed.Product) []inventory.Component`: a listener counts only when its address is not loopback (`127.0.0.0/8`, `::1`) (plan ruling, see handoff). Its process executable path (from `kern.procargs2`) is connected to the component whose `Location.Path` is a prefix of it (app bundle, Cellar folder `Cellar/<name>/<version>/`, runtime folder). That component gets `Exposed=true`, `Reason` "listens on port <n>", `Port`. A product with `exposed: internet_content` gets `Exposed=true`, `Reason` "opens internet content", even with no port.
  - `case.json` in golden cases may give `fake_listeners` and `fake_exec_paths`; `engine.Options` gets `Ports ports.Lister` and `ExecPath func(int) (string, error)` for tests.

- [ ] **Step 1: Write the golden case** `mac-exposure`: a Homebrew `redis` with a critical CVE and a listener on `0.0.0.0:6379` gives `notify` with reason "listens on port 6379"; the same on `127.0.0.1:6379` gives `top`; Chrome with a critical non-KEV CVE gives `notify` with "opens internet content".
- [ ] **Step 2: Write failing unit tests**: `TestParseLsofF` (a captured `-F` output with IPv4, IPv6 and `*:` addresses); `TestLoopbackIgnored`.
- [ ] **Step 3: Run**; FAIL. **Step 4: Implement.** **Step 5: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 6: Commit** "Add exposure from listening ports and internet content"

### Task 17: Docker

**Files:**
- Create: `internal/inventory/docker/client.go`, `internal/inventory/docker/images.go`, `internal/inventory/docker/dockerfile.go`, `testdata/golden/layer1/docker-images/`, `testdata/golden/layer1/docker-dockerfile/`
- Test: `internal/inventory/docker/docker_test.go`

**Interfaces:**
- Produces:
  - `docker.Connect(ctx context.Context, home string) (*Client, error)`: the socket from `DOCKER_HOST` (`unix://` only), else `<home>/.docker/run/docker.sock`, else `/var/run/docker.sock`; `GET /_ping` with a 2 s timeout; `docker.ErrNotRunning` when nothing answers. Never start Docker.
  - `(*Client).Images(ctx) ([]Image, error)` (`GET /images/json`), `Image{ID, Digest string; Tags []string}`; `(*Client).Containers(ctx) ([]Container, error)` (`GET /containers/json`), `Container{ImageID string; Ports []Port}`, `Port{IP string; PublicPort int}`.
  - `docker.ScanImages(ctx, c *Client, cache Cache) (Result, error)`: for each image with a tag, if its digest is not in the cache, scan it with `layerscanning/image.FromLocalDockerImage(tag, image.DefaultConfig())`, run the `os/dpkg` and `os/apk` extractors on the final file system, and call `CleanUp`. One image at a time. Components `KindImagePackage`; ecosystem from the extractor (`Debian:12`, `Alpine:v3.20`); name = `SourceName` (dpkg) or `OriginName` (apk) when set, else the package name; version = `SourceVersion` when set, else the package version. `Location.ImageRef`, `Location.ImageDigest`.
  - Exposure (engine design 5.4): an image with a running container that publishes a port on a non-loopback IP gets `Exposed=true`, `Reason` "container publishes port <n>".
  - `docker.ScanDockerfiles(roots []string) (Result, error)`: files named `Dockerfile`, `Dockerfile.*`, `*.Dockerfile` in the selected folders. Each `FROM <image>[:<tag>]` (skip `scratch` and names of earlier build stages). Map image to the `eol` product: `debian`, `ubuntu`, `alpine`, `node` (`nodejs`), `python`, `golang` (`go`). Tag to cycle: the leading version (`18-alpine` gives `18`, `3.9-slim` gives `3.9`, `3.14` gives `3.14`); Debian names `buster` 10, `bullseye` 11, `bookworm` 12, `trixie` 13, `forky` 14; Ubuntu names `focal` 20.04, `jammy` 22.04, `noble` 24.04. Component `KindBaseImage`. An `eol: true` cycle gives an EOL finding with `rebuild_image` to the highest supported cycle, keeping the variant suffix (`node:16-alpine` gives `node:22-alpine`). A tag with `${`, no tag, or `latest` gives not checked `no_tag`; another image gives `eol_product_unknown`.
  - Docker Desktop itself is a Mac app (Task 13).
  - `case.json` may give `fake_docker` (images with an extracted file system folder, containers); `engine.Options` gets `Docker DockerAPI` for tests.

- [ ] **Step 1: Write golden cases**: `docker-images` (a Debian 12 image file system with a vulnerable `openssl` source package gives a critical finding `top`; the same image with a running container on `0.0.0.0:8080` gives `notify`; an Alpine image gives a KEV finding `notify`; an Ubuntu image gives not checked `distro_not_in_feed`); `docker-dockerfile` (`FROM debian:buster` gives EOL `rebuild_image` to `debian:12` or the highest supported cycle in the frozen feed; `FROM node:16-alpine` gives `node:22-alpine`; `FROM ${BASE}` gives `no_tag`).
- [ ] **Step 2: Write failing unit tests**: `TestDockerSocketTimeout` (Review Focus 4: a Unix socket that accepts and never answers gives `ErrNotRunning` in under 3 s); `TestParseFrom` (multi-stage file, `--platform` flag, `AS` names).
- [ ] **Step 3: Run**; FAIL. **Step 4: Implement.** **Step 5: Run** `go test ./... && go vet ./...`; PASS. Then `go build -o /tmp/flare-engine ./cmd/flare-engine` and record the binary size in the commit message.
- [ ] **Step 6: Commit** "Add the Docker scan for images, containers and Dockerfiles"

### Task 18: Marks, reviews and notification state

**Files:**
- Create: `internal/edb/marks.go`, `internal/finding/notify.go`
- Modify: `internal/engine/engine.go`, `cmd/flare-engine/main.go` (`mark`)
- Test: `internal/edb/marks_test.go`, `internal/finding/notify_test.go`, `testdata/golden/layer1/marks/`

**Interfaces:**
- Produces:
  - `edb.MarkRecord{Scope, Value, Who, Verdict, Reason string; Date time.Time; Tier string; Facts json.RawMessage}`. `Facts` holds a JSON `finding.Facts` (raw JSON, because `finding` imports `match`, which imports `edb`). `Scope` values: `key`, `vuln`, `component`, `image` (engine design 4.4). For `vuln` the value is the primary ID; for `component` it is `ecosystem|name`; for `image` it is the digest.
  - `(*DB).AddMark(m MarkRecord) error`, `(*DB).Marks() ([]MarkRecord, error)`, `(*DB).DeleteMark(scope, value, who string) error`
  - `finding.ApplyMarks(fs []Finding, marks []edb.MarkRecord) (active, marked []Finding)`: an `irrelevant` mark from the `owner` moves a finding to `marked` unless `MoreUrgent(mark facts, current facts, mark tier, current tier)`; then the finding returns to `active` and keeps the mark for display. Builder and owner reviews (other verdicts) do not move findings; they are for the harness.
  - Notifications (main design 7.2): `finding.Notifications(active []Finding, sent map[string]Sent) ([]Notification, map[string]Sent)`; `Notification{VulnID, Title, Severity string; KEV bool; Action string; FindingKeys []string}`; one notification per primary ID across all components and repos; a finding is sent one time and again only when `MoreUrgent`. `edb` table `notified(key, tier, facts, date)` (facts as raw JSON). With `NoNotifyState`, the state is read but not written.
  - `flare-engine mark --key K --reason TEXT [--remove]` adds or removes an owner `irrelevant` mark.

- [ ] **Step 1: Write failing tests**: `TestMarkHidesUntilMoreUrgent` (marked at `list`; same facts stay marked; a new KEV returns it to active); `TestPatternMark` (a `vuln` scope review matches findings in two repos); `TestNotifyOnceAndEscalate` (first run sends one notification for a CVE in two repos; second run sends none; after a KEV change, sends again); golden case `marks` (a pre-filled marks file in `case.json` hides one finding and lists it under `marked`).
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** "Add marks, pattern reviews and notify-once state"

### Task 19: Reference tools and the comparison

**Files:**
- Create: `internal/harness/tools.go`, `internal/harness/idjoin.go`, `internal/harness/compare.go`, fixtures of tool output under `internal/harness/testdata/tools/`
- Test: `internal/harness/tools_test.go`, `internal/harness/compare_test.go`

**Interfaces:**
- Produces:
  - `harness.ToolFinding{Tool, Ecosystem, Package, Version, Location string; IDs []string; Severity, Fixed string}`
  - `harness.Tool` interface: `Name() string`, `Available() bool` (`exec.LookPath`), `Run(ctx, target Target) ([]ToolFinding, error)`. `harness.Target{Kind string; Path string; ImageRef string}` (`Kind`: `repo`, `mac`, `image`).
  - Tools and commands: `npm audit --json` (in each folder with `package-lock.json`); `osv-scanner scan source -r --format json <path>` and `osv-scanner scan image --format json <ref>`; `govulncheck -json ./...` (in each folder with `go.mod`; install with `go install golang.org/x/vuln/cmd/govulncheck@v1.9.0` when missing, and say so in the report); `brew vulns --json` (target `mac`); `docker scout cves --format sarif <ref>`. Each parser has a fixture test.
  - `harness.JoinIDs(groups ...[]string) *IDSets`; `(*IDSets).Same(a, b []string) bool`: union of IDs that appear together in one record's ID and aliases (from the engine database) or in one tool finding.
  - `harness.Compare(flare []finding.Finding, tools []ToolFinding, ids *IDSets) []Difference`; `harness.Difference{Type string; Key string; Flare *finding.Finding; Tools []ToolFinding}`. Types, exact strings: `flare_only_certain`, `flare_only_not_sure`, `missed`, `urgency_differs`. Two findings agree when the ecosystem, the normalized name and the version are equal and `Same(ids)` is true; the location is compared only when the tool gives one. `hidden` Flare findings take part only in `missed` checks (a tool finding that matches a `hidden` Flare finding is not `missed`).

- [ ] **Step 1: Write failing tests**: one parser test per tool fixture; `TestJoinIDs` (`CVE-2021-23337`, `GHSA-35jh-r3h4-6jhm` joined by a record's aliases are `Same`); `TestCompareTypes` (one case of each difference type; a GHSA reported by `npm audit` agrees with a Flare finding keyed by its CVE).
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run**; PASS.
- [ ] **Step 5: Commit** "Add reference tool adapters, the ID join and the comparison"

### Task 20: Harness runs, reviews and report

**Files:**
- Create: `internal/harness/run.go`, `internal/harness/review.go`, `internal/harness/report.go`, `cmd/flare-harness/main.go`, `harness/layer2/targets.yaml`, `harness/layer2/reviews.json`
- Test: `internal/harness/review_test.go`, `internal/harness/report_test.go`

**Interfaces:**
- Produces:
  - `harness/layer2/targets.yaml`: `repos: [{name, url, commit, ecosystem}]`, `images: [{ref, digest}]`. The builder picks public projects that are vulnerable on purpose, at least one each for npm, PyPI and Go, and at least one old Debian and one old Alpine image, each pinned (engine design 4.1).
  - `harness.RunLayer(ctx, layer int, o RunOptions) (Report, error)`: layer 2 clones each repo at its commit into `~/Library/Caches/flare-harness/layer2/` and pulls each image by digest (the harness may pull; the engine never does), then runs the engine (in process, `NoNotifyState`) and every available tool, and compares. Layer 2 uses its own engine data folder `~/Library/Application Support/flare-harness/layer2/engine`. Layer 3 uses the real engine data folder (`engine.DefaultOptions().DataDir`), so the owner's marks and the layer 3 reviews are one store (engine design 6.2); it runs on the real home, root and the folders in `RunOptions.Folders`, on local images only.
  - Reviews: layer 2 reads and writes `harness/layer2/reviews.json`; layer 3 uses the `marks` table of the real engine data folder (never in Git, never synced). Same fields as `edb.MarkRecord`.
  - `harness.Reviewed(d Difference, marks []edb.MarkRecord) (verdict string, ok bool)`: a `flare_only_certain` difference is reviewed only when an `owner` record covers it (engine design 4.4); every other type is reviewed by any record. Scope matching as in Task 18.
  - `harness.Report{Layer int; Date time.Time; Errors map[string]int; Missed map[string]int; NotSureRate float64; Unreviewed []Difference; OpenFlareWrong []Difference; Skipped []string; Pass bool}`. Error levels (engine design 3.1): a `flare_wrong` verdict on a `flare_only_*` difference counts by the Flare tier: `notify` is E1, `top` is E2, `list` is E4; a `flare_wrong` verdict on an `urgency_differs` difference is E3. `Pass` = no unreviewed `flare_only_certain` and no open `flare_wrong` (the finding still appears). The report is written as JSON and Markdown in the run folder; `Unreviewed` lists `flare_only_certain` first.
  - `flare-harness run --layer 2|3 [--folders a,b]`; `flare-harness review --layer 2|3 --scope key|vuln|component|image --value V --verdict V --reason TEXT [--who owner|builder]` (default `builder`); `flare-harness report --layer 2|3` prints the last report.

- [ ] **Step 1: Write failing tests**: `TestOwnerNeededForCertainOnly` (a builder review does not clear a `flare_only_certain` difference; an owner review does; a builder review clears a `missed` one); `TestErrorLevels` (one `flare_wrong` per tier gives E1, E2, E4, and one on `urgency_differs` gives E3); `TestPassRule`; `TestReportMarkdown` (golden Markdown).
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** "Add harness runs, reviews and the report"

### Task 21: Agent access

**Files:**
- Create: `internal/agent/settings.go`, `internal/agent/mcp.go`, `internal/agent/tools.go`, `internal/agent/setup.go`
- Modify: `internal/edb/` (table `settings`, table `last_output`), `internal/engine/engine.go` (store the last output; stored folders when `Folders` is empty), `internal/finding/notify.go` (agent marks), `internal/harness/review.go` (ignore agent marks), `cmd/flare-engine/main.go` (`agent`, `folders`, `mcp`; confirmation on `mark`)
- Test: `internal/agent/agent_test.go`, `internal/harness/review_test.go`

**Interfaces:**
- Consumes: `engine.Run`, `edb.DB.AddMark`, `edb.DB.Marks`, `finding.Output`, `finding.Facts`
- Produces:
  - `edb` settings: `(*DB).Settings() (Settings, error)`, `(*DB).SaveSettings(Settings) error`; `edb.Settings{AgentAccess bool; AgentAccessSince time.Time; Folders []string}`. `(*DB).SaveOutput(finding.Output) error` and `(*DB).LastOutput() (finding.Output, bool, error)` (as JSON; `engine.Run` saves every output).
  - `agent.Confirm(in io.Reader, out io.Writer, isTerminal bool, prompt string) error`: returns `agent.ErrNoTerminal` when `isTerminal` is false; else prints the prompt and accepts only the typed word `yes`. Used by `flare-engine agent enable` and `flare-engine mark` (engine design 12.6).
  - `flare-engine agent enable` (shows the warning of engine design 12.2, then `Confirm`), `flare-engine agent disable`, `flare-engine agent setup` (prints, for the absolute path of the running binary: the `claude mcp add flare -- <path> mcp` command for Claude Code, the `mcpServers` JSON entry for Cursor's `~/.cursor/mcp.json`, and the `[mcp_servers.flare]` TOML entry for Codex's `~/.codex/config.toml`; it writes no file). `flare-engine folders set <a,b>` and `flare-engine folders show`.
  - `flare-engine mcp`: an MCP server over stdio. Use the official Go SDK `github.com/modelcontextprotocol/go-sdk` if it builds with the module's Go line; read its source for the current API before writing code. If it does not build, write a minimal JSON-RPC 2.0 stdio server for `initialize`, `tools/list` and `tools/call` only, and record a ruling.
  - Tools (names exact): `flare_status` (last scan time, feed seq and age, stale shards, errors, agent access state); `flare_actions` (the action groups in order, with each finding's key, title, tier, severity, confidence); `flare_finding` (parameter `key`: the full finding); `flare_marked`; `flare_not_checked`; `flare_notifications` (rows of the `notified` table with dates); `flare_scan` (runs `engine.Run` with the stored folders, `Background: true`, `NoNotifyState: true`; waits up to 10 minutes; if `engine.lock` is held, answers "a scan is running" at once); `flare_mark_irrelevant` (parameters `key`, `reason`; stores who `agent`); `flare_unmark` (parameter `key`; removes only a mark with who `agent`).
  - Every tool result is a JSON object with a `privacy_note` field (one fixed sentence: the data describes this Mac, is private, and must not be sent to other services or written into shared files) beside the data.
  - While `AgentAccess` is false, every tool returns an error result that says agent access is off and to run `flare-engine agent enable` in a terminal; the server still answers `initialize` and `tools/list`.
  - Refusals: `flare_mark_irrelevant` on a finding whose tier is `notify` and that is KEV or malicious returns an error result with the reason; `flare_unmark` on an owner mark returns an error result. The agent can reach nothing else (engine design 12.5).
  - `finding.ApplyMarks`: an `irrelevant` mark with who `agent` hides a finding like an owner mark, and `Finding.Mark.Who` is `agent` so the app can label it. `harness.Reviewed` and the error counts ignore marks with who `agent` (engine design 12.5).
  - The MCP server reads from `LastOutput` and the `notified` table. It never computes findings itself.

- [ ] **Step 1: Write failing tests**
  - `TestToolsRefuseWhenAccessOff`: with access off, `tools/list` lists the nine tools and `flare_actions` returns the "agent access is off" error.
  - `TestEveryResultCarriesPrivacyNote`: with access on, each read tool's result has a non-empty `privacy_note`.
  - `TestAgentCannotMarkKEVOrMalicious`: a KEV `notify` finding and a malicious finding are refused; a `list` finding is marked, and the next output has it under `marked` with `mark.who == "agent"`.
  - `TestAgentCannotRemoveOwnerMark`: `flare_unmark` on an owner mark is refused; on its own mark it works.
  - `TestAgentScanRecordsNoNotifications`: after `flare_scan`, the `notified` table is unchanged, and a later owner scan still sends the notification.
  - `TestAgentScanWhileLocked`: with `engine.lock` held, `flare_scan` answers "a scan is running" within 1 s.
  - `TestConfirmNeedsTerminal`: `Confirm` with `isTerminal=false` gives `ErrNoTerminal`; with `yes` typed it passes; with `y` it fails.
  - `TestHarnessIgnoresAgentMarks` (in `internal/harness/review_test.go`): an agent `irrelevant` mark does not clear a `missed` difference and does not take a `flare_wrong` finding out of the error counts.
  - Drive the MCP tests through the server's stdio with `io.Pipe`, sending JSON-RPC requests, so the wire format is tested.
- [ ] **Step 2: Run** `go test ./internal/agent/ ./internal/harness/`; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Live check.** `bin/flare-engine agent setup` prints the three snippets. Ask the owner to add the Claude Code line, run `flare-engine agent enable` in their terminal, and ask their agent "what does Flare say I should fix first?". Record the result in the task report.
- [ ] **Step 6: Commit** "Add agent access over MCP with a privacy note and mark limits"

### Task 22: Go symbols in the feed and the Go call check

**Files:**
- Modify: `internal/feed/types.go`, `internal/osvjson/osvjson.go`, `internal/osvjson/osvjson_test.go`, `internal/inventory/lockfiles/lockfiles.go`, `internal/engine/engine.go`, `cmd/flare-engine/main.go` (`gocall`), `testdata/golden/feed/seq1/go.jsonl`, `deploy/README.md` (one line: a full run after this change)
- Create: `internal/gocall/gocall.go`, `internal/gocall/testdata/mod/` (a small module that calls one vulnerable symbol and imports another package without calling it), `testdata/golden/layer1/code-go-calls/`
- Test: `internal/gocall/gocall_test.go`

**Interfaces:**
- Produces:
  - `feed.Affected` gets `Imports []GoImport \`json:"imports,omitempty"\``; `feed.GoImport{Path string \`json:"path"\`; Symbols []string \`json:"symbols,omitempty"\`}`. `osvjson.Convert` fills it from `affected[].ecosystem_specific.imports[]` (`path`, `symbols`) for the `Go` ecosystem only. The pipeline needs one `run --full` after this change to refill the `go` shard (engine design 5.3); the builder runs it as the live step of this task.
  - `gocall.Check(ctx, moduleDir string, recs []feed.Record, tmpDir string) (map[string]bool, error)`: writes each record as an OSV JSON file `<ID>.json` in a flat folder (fields `id`, `modified`, `aliases`, `affected[].package{ecosystem:"Go", name}`, `ranges` with type `SEMVER` and `v`-less versions as OSV expects, `ecosystem_specific.imports`), then runs `flare-engine gocall` as a child process with `GOMEMLIMIT=256MiB` and a 2 minute timeout. The child runs `scan.Command(ctx, "-C", moduleDir, "-db", "file://"+dir, "-format", "json", "-mode", "source", "-scan", "symbol", "./...")`. The result maps an OSV ID to true (a finding with a non-empty symbol trace) or false (scan done, no symbol-level finding). Any failure returns an error and no data.
  - The engine runs `Check` only when `exec.LookPath("go")` works and the module's `go.mod` or `go.sum` fingerprint changed; the result is kept in the `inputs` cache and set on `DepInfo.GoCalled`. Missing data leaves `GoCalled` nil (engine design 5.3: missing data never lowers urgency).

- [ ] **Step 1: Write failing tests**: `TestConvertGoImports` in `osvjson` (a Go OSV record with `ecosystem_specific.imports` gives `Imports` with the path and symbols; an npm record gives none); `TestCheckCalledAndNotCalled` in `gocall` (skip when `go` is not on PATH): the fixture module gives true for the called symbol's record and false for the imported-only one; golden case `code-go-calls` (a critical record whose symbol is not called gives tier `list`, `blast.go_called=false`; the called one gives `notify`).
- [ ] **Step 2: Run**; FAIL. **Step 3: Implement.** **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Live step.** `go build -o bin/flare-pipeline ./cmd/flare-pipeline && bin/flare-pipeline run --config pipeline.local.yaml --full`; then check that the `go` shard has records with `imports` (`zstd -dc` the snapshot and count lines with `"imports"`). Record the count in the commit message.
- [ ] **Step 6: Commit** "Keep Go symbols in the feed and add the Go call check"

### Task 23: Live verification and the owner checkpoint

**Files:**
- Create: `docs/superpowers/reports/2026-11-engine-first-run.md`
- Modify: `harness/layer2/reviews.json`, `docs/DECISIONS.md` (section 1 and a list of the plan rulings)

**Interfaces:**
- Consumes: the built programs, the live feed on this Mac.

- [ ] **Step 1:** `go build -o bin/flare-engine ./cmd/flare-engine && go build -o bin/flare-harness ./cmd/flare-harness`.
- [ ] **Step 2:** `bin/flare-engine sync` and `bin/flare-engine scan --format text --folders <the owner's code folders>`. Ask the owner for the folder list once, at the start of this task. Record time, peak memory (`/usr/bin/time -l`), local data size, number of findings by tier, and the not checked list. Run the scan a second time and record the time (target: under 10 s with no changes, main design 11.1).
- [ ] **Step 3:** `bin/flare-harness run --layer 2`. Review every difference with `flare-harness review` (builder verdicts with reasons and proof links). Fix each `flare_wrong` (rule, mapping or matcher), add a layer 1 case for each fixed false alarm, and run again until only owner checks remain.
- [ ] **Step 4:** `bin/flare-harness run --layer 3 --folders <same folders>`. Same review loop.
- [ ] **Step 5: Owner checkpoint.** Show the owner the `flare_only_certain` differences of layers 2 and 3 (from `flare-harness report`), one list, each with the finding, the reason Flare gives, and the proof links. The owner records each verdict (`flare-harness review --who owner`). Run both layers again; both reports must show `Pass: true`.
- [ ] **Step 6:** Write the report (numbers from steps 2 to 5, the error counts per level, the missed findings per tool with the reason for each, the `not_sure` rate) and update `docs/DECISIONS.md`.
- [ ] **Step 7: Commit** "Add the first engine verification report"

## Plan rulings (for the owner to check)

These are decisions the plan makes where the specs leave a gap:

1. **Seq going backward (changes approved rule 7 in engine design section 8):** the engine refuses the feed and keeps its data; only `flare-engine sync --reset` starts again from snapshots. A different public key is treated the same way. Reason: an old signed manifest can be replayed; an automatic reset would accept it.
2. **Loopback listeners are not exposed (narrows "listens on a network port" in main design 6.2).** A port bound only to `127.0.0.1` or `::1` does not make a component exposed. Reason: no other machine can reach it, and the owner wants no false alarms.
3. **Pending relaunch version:** the running version of an app with a downloaded update is the version that the engine stored at the last scan. On the first scan, the engine cannot know it and uses the version on disk.
4. **Firefox channel:** when the engine reads the channel, it ignores the `mapping_not_exact` hint on Firefox and Firefox ESR records.
5. **Browser extensions and VS Code extensions with no data** show as one "not checked" line per browser or editor, with a count, not one line each.
6. **Notifications are computed by the engine** (one per CVE, sent once, again only when more urgent), so the harness can test error level E1 before the app exists. A scan that the agent starts never records a notification as sent.
7. **Go is raised to 1.26.3** and SCALIBR is used per extractor, not through its root package, to keep the binary small.
