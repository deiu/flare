# Flare Pipeline Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build `flare-pipeline`, a Go program that collects vulnerability data from all sources in the design, normalizes it, adds severity, urgency facts and actions, and publishes signed, sharded snapshots and deltas to a local folder that it can serve on localhost.

**Architecture:** Sources write slim records into a local SQLite store. Each write is deduplicated by content hash and logged with the run's sequence number. A publisher turns the change log into per-shard zstd JSON Lines snapshots and deltas, and writes one signed manifest. Per-CVE facts (severity by CNA, CISA ADP, NVD; KEV; Apple "actively exploited"; EPSS) go into a separate `signals` shard, so daily EPSS changes do not rewrite vulnerability records.

**Tech Stack:** Go 1.25, `modernc.org/sqlite` (pure Go, no cgo), `github.com/klauspost/compress/zstd`, `gopkg.in/yaml.v3`, `github.com/pandatix/go-cvss`, `github.com/Masterminds/semver/v3`, `golang.org/x/time/rate`, `log/slog`, the `git` CLI (for the two Git sources).

**Spec:** `docs/superpowers/specs/2026-11-03-flare-design.md` (sections 6.1, 10, 11.2 for this plan). Read it before you start.

## Global Constraints

- Go module path: `github.com/deiu/flare`. Go 1.25. The engine (a later plan) lives in the same module and imports `internal/feed`.
- Pipeline resource limits (spec 11.2): process large zips one ecosystem at a time; memory under 1 GB; workers default `max(1, min(4, NumCPU/2))`, configurable; at most 8 concurrent HTTP downloads; NVD at most 5 requests per 30 seconds without a key (50 with a key); never clone `cvelistV5` with Git; hourly runs use only change lists; full download only on first run or `--full`.
- The process lowers its own priority (`nice` 10) by default.
- Signing: Ed25519. The engine rejects all files if the manifest signature is not valid (spec 6.2).
- Action types (spec 6.1 step 5), exact strings: `relaunch`, `update_app`, `update_os`, `brew_upgrade`, `bump_dependency`, `rebuild_image`, `remove_or_mitigate`, `remove_package`. The pipeline never emits `relaunch`; the engine upgrades `update_app` to `relaunch` from local state.
- Severity levels, exact strings: `critical`, `high`, `medium`, `low`, `unknown`. CVSS v3/v4 bands: 9.0 to 10.0 critical, 7.0 to 8.9 high, 4.0 to 6.9 medium, 0.1 to 3.9 low. CVSS v2: 7.0 and up high, 4.0 to 6.9 medium, below 4.0 low.
- CVE severity preference (spec 6.1 step 4): CNA, then CISA ADP, then NVD.
- Severity order for the engine (a later plan): use `signals.Severity` of the record's CVE aliases first (highest of them), then `Record.Severity`.
- Records are written in a slim form of the OSV schema (`feed.Record`), not full OSV documents with Flare fields in `database_specific`. It keeps only the fields the engine needs (spec 6.1 step 6).
- HTTP User-Agent: `flare-pipeline/0.1`. Never send an email address or any local inventory.
- No telemetry. All outbound requests go only to the configured source URLs.
- No `TODO` stubs in committed code. Each task ends with `go test ./...` and `go vet ./...` passing.

## Review Focus

1. **Run killed during publish.** Expect: the previous manifest stays valid, and every file it lists exists with the listed SHA-256. Test `TestPublishCrashKeepsOldManifest` in Task 16.
2. **One source fails (HTTP 500 or timeout).** Expect: other sources still publish, the failed source's records are not swept, the run exits with code 2. Test `TestRunPartialFailure` in Task 17.
3. **Two runs at the same time (launchd and a manual run).** Expect: the second run exits at once with code 3 and does not open the store. Test `TestRunAlreadyRunning` in Task 17.
4. **Malformed source data** (bad JSON, bad CVSS vector, version `n/a`). Expect: the bad record is skipped or gets `unknown` severity, a warning count goes up, the rest of the ecosystem is processed. Tests in Tasks 7 and 9.
5. **Change-list boundary.** Records whose timestamp equals the saved cursor must be processed again (idempotent), never skipped; more than 5000 changes falls back to a full download. Tests in Task 8.

## File Structure

```
go.mod
cmd/flare-pipeline/main.go          CLI: run, serve, keygen, mapping-candidates
internal/config/config.go           pipeline.yaml loading, defaults
internal/lock/lock.go               single-run file lock (flock)
internal/feed/                      shared with the engine
  types.go                          Record, Affected, Range, Event, Action, Severity, Signal, KEVInfo, EOLCycle, Product, Entry
  shard.go                          ShardID, special shard names
  codec.go                          zstd JSON Lines Writer and ReadEntries
  manifest.go                       Manifest, FileRef, DeltaRef, SignManifest, VerifyManifest, key files
internal/store/store.go             SQLite: records, change log, source state, CVE facts, publish state
internal/fetch/fetch.go             HTTP client: concurrency limit, per-host rate limit, conditional GET, download to file
internal/severity/severity.go       CVSS vector and label to feed.Severity
internal/actions/actions.go         action rules per ecosystem
internal/mapping/mapping.go         products.yaml loader and matcher
mapping/products.yaml               the curated product list
internal/osvjson/osvjson.go         minimal OSV JSON structs and Convert
internal/source/source.go           Env and Source interface
internal/source/gitsync/gitsync.go  shallow clone and changed files
internal/source/osv/                OSV ecosystems (full and incremental)
internal/source/cvelist/            CVE List v5 convert and sync
internal/source/homebrew/           Homebrew advisory database
internal/source/nodejs/             Node.js security-wg data
internal/source/sofa/               macOS and Safari
internal/source/kev/ epss/ nvd/ eol/ mappingsrc/ signals/
internal/publish/publish.go         snapshots, deltas, manifest, retention
internal/pipeline/pipeline.go       run order, error handling, report
deploy/launchd/com.flare.pipeline.plist
```

Test fixtures live in `testdata/` folders next to each package.

### Task 1: Scaffold, configuration, run lock

**Files:**
- Create: `go.mod`, `cmd/flare-pipeline/main.go`, `internal/config/config.go`, `internal/lock/lock.go`, `pipeline.example.yaml`
- Test: `internal/config/config_test.go`, `internal/lock/lock_test.go`

**Interfaces:**
- Produces:
  - `config.Config{CacheDir, OutDir, DBPath, SigningKey, MappingFile string; OSVEcosystems, EOLProducts []string; Workers, HTTPConcurrency int; NVD NVDConfig; DeltaRetention time.Duration; Sources SourceURLs}`
  - `config.NVDConfig{Enabled bool; APIKeyEnv string; MaxLookupsPerRun int}` (defaults: false, `FLARE_NVD_API_KEY`, 200)
  - `config.SourceURLs{OSV, CVEListReleasesAPI, KEV, EPSS, SOFAMacOS, SOFASafari, HomebrewGit, NodeSecurityGit, NodeDistIndex, EOL, NVD string}`
  - `config.Load(path string) (Config, error)`; `config.DefaultWorkers(numCPU int) int`
  - `lock.Acquire(path string) (release func(), err error)`; `lock.ErrLocked`

- [ ] **Step 1: Write failing tests**
  - `TestDefaultWorkers`: `DefaultWorkers(1)==1`, `(2)==1`, `(8)==4`, `(16)==4`, `(6)==3`.
  - `TestLoadDefaults`: empty YAML file gives `HTTPConcurrency==8`, `DeltaRetention==168*time.Hour`, `OSVEcosystems` equal to `[npm PyPI Go crates.io Maven RubyGems Packagist VSCode Debian Ubuntu Alpine]`, `EOLProducts` equal to `[nodejs python go debian ubuntu alpine]`, `Sources.OSV=="https://storage.googleapis.com/osv-vulnerabilities"`, `Sources.KEV=="https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json"`, `Sources.EPSS=="https://epss.empiricalsecurity.com/epss_scores-current.csv.gz"`, `Sources.SOFAMacOS=="https://sofafeed.macadmins.io/v2/macos_data_feed.json"`, `Sources.SOFASafari=="https://sofafeed.macadmins.io/v2/safari_data_feed.json"`, `Sources.CVEListReleasesAPI=="https://api.github.com/repos/CVEProject/cvelistV5/releases"`, `Sources.HomebrewGit=="https://github.com/Homebrew/advisory-database.git"`, `Sources.NodeSecurityGit=="https://github.com/nodejs/security-wg.git"`, `Sources.NodeDistIndex=="https://nodejs.org/dist/index.json"`, `Sources.EOL=="https://endoflife.date/api/v1/products"`, `Sources.NVD=="https://services.nvd.nist.gov/rest/json/cves/2.0"`, and paths under `~/Library/Caches/flare-pipeline` (cache) and `~/Library/Application Support/flare-pipeline` (`feed`, `pipeline.db`, `feed.key`) expanded to the real home folder.
  - `TestLoadWorkersZeroMeansDefault`: `workers: 0` gives `DefaultWorkers(runtime.NumCPU())`.
  - `TestLockExclusive`: second `Acquire` on the same path returns `ErrLocked`; after `release()`, `Acquire` works.
- [ ] **Step 2: Run** `go test ./internal/config/ ./internal/lock/` and confirm FAIL (undefined).
- [ ] **Step 3: Implement** `config.Load` (YAML via `gopkg.in/yaml.v3`, `~` expansion, defaults) and `lock.Acquire` (`syscall.Flock` with `LOCK_EX|LOCK_NB` on an open file). `main.go` has subcommands `run`, `serve`, `keygen`, `mapping-candidates` that print "not implemented" and exit 1 for now. `pipeline.example.yaml` lists every key with its default.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "Add pipeline scaffold, config and run lock"`

### Task 2: Feed format (shared with the engine)

**Files:**
- Create: `internal/feed/types.go`, `shard.go`, `codec.go`, `manifest.go`
- Test: `internal/feed/feed_test.go`

**Interfaces:**
- Produces (all JSON field names in `snake_case`, `omitempty` on optional fields):
  - `Record{ID string; Aliases []string; Modified time.Time; Kind string; Summary string; Severity Severity; Affected []Affected; ConfidenceHints []string; Refs []string}`; kinds `KindVuln="vuln"`, `KindMalicious="malicious"`, `KindOSRelease="os_release"`
  - `Affected{Ecosystem, Package string; Ranges []Range; Versions []string; Action Action}`
  - `Range{Type string; Events []Event}` (types `SEMVER`, `ECOSYSTEM`, `GIT`); `Event{Introduced, Fixed, LastAffected, Limit string}`
  - `Action{Type string; FixedVersions []string}` plus the eight action constants (`ActionRelaunch` ... `ActionRemovePackage`)
  - `Severity{Level, Vector, Source string}` plus level constants
  - `Signal{CVE string; Severity Severity; KEV *KEVInfo; AppleExploited bool; EPSS, Percentile float64}`; `KEVInfo{DateAdded, RequiredAction string; Ransomware bool}`
  - `EOLCycle{Product, Cycle string; EOL bool; EOLDate, Latest string; Purls []string}`
  - `Product{ID, Kind, Name string; BundleIDs, Casks, ExtensionIDs []string; CVEProducts []VendorProduct; CPEs []string; VersionScheme string; Exact bool; Exposed string; SelfUpdates bool}`; `VendorProduct{Vendor, Product string}`
  - `Entry{Op, ID string; Vuln *Record; Signal *Signal; EOL *EOLCycle; Product *Product}`; ops `OpPut="put"`, `OpDel="del"`
  - `ShardID(ecosystem string) string`; constants `ShardSignals="signals"`, `ShardEOL="eol"`, `ShardMapping="mapping"`; Flare ecosystems `EcoMacApp="Flare:macapp"`, `EcoBrowserExt="Flare:browser-extension"`, `EcoRuntime="Flare:runtime"`, `EcoAppleOS="Flare:apple-os"`
  - `NewWriter(w io.Writer) (*Writer, error)`, `(*Writer).Write(Entry) error`, `(*Writer).Close() error`; `ReadEntries(r io.Reader, fn func(Entry) error) error`
  - `Manifest{Version int; Generated time.Time; Seq int64; Shards map[string]ShardInfo}`; `ShardInfo{Seq int64; Snapshot FileRef; Deltas []DeltaRef}`; `FileRef{Path, SHA256 string; Size, Seq int64}`; `DeltaRef{From, To int64; Path, SHA256 string; Size int64; Created time.Time}`
  - `SignManifest(m Manifest, key ed25519.PrivateKey) ([]byte, error)`: returns the envelope `{"body":"<base64 of manifest JSON>","sig":"<base64 Ed25519 signature of those bytes>"}`
  - `VerifyManifest(envelope []byte, pub ed25519.PublicKey) (Manifest, error)`; `ErrBadSignature`
  - `GenerateKeyFiles(privPath, pubPath string) error` (base64 seed, mode 0600; base64 public key; refuses to overwrite); `LoadPrivateKey(path string) (ed25519.PrivateKey, error)`; `LoadPublicKey(path string) (ed25519.PublicKey, error)`

- [ ] **Step 1: Write failing tests**
  - `TestShardID`: `"npm"→"npm"`, `"PyPI"→"pypi"`, `"crates.io"→"crates.io"`, `"Ubuntu:22.04:LTS"→"ubuntu-22.04-lts"`, `"Debian:12"→"debian-12"`, `"Alpine:v3.20"→"alpine-v3.20"`, `"Flare:macapp"→"flare-macapp"`, `"Ubuntu:Pro:22.04:LTS"→"ubuntu-pro-22.04-lts"`. Rule: lowercase, each rune outside `[a-z0-9.]` becomes `-`.
  - `TestCodecRoundTrip`: write 3 entries (one put Vuln, one put Signal, one del), read back equal, file starts with zstd magic `28 b5 2f fd`.
  - `TestManifestSignVerify`: sign then verify returns equal manifest.
  - `TestManifestTamper`: change one byte in the decoded body and re-encode; `VerifyManifest` returns `ErrBadSignature`. A wrong public key also returns `ErrBadSignature`.
  - `TestGenerateKeyFilesRefusesOverwrite`: second call returns an error; private key file mode is `0600`.
- [ ] **Step 2: Run** `go test ./internal/feed/`; FAIL.
- [ ] **Step 3: Implement** the types and functions above.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add shared feed format, codec and manifest signing"`

### Task 3: Store

**Files:**
- Create: `internal/store/store.go`, `internal/store/schema.sql` (embedded)
- Test: `internal/store/store_test.go`

**Interfaces:**
- Consumes: `feed.Entry`, `feed.Severity`, `feed.KEVInfo`, `feed.DeltaRef`
- Produces:
  - `Open(path string) (*Store, error)` (WAL mode, `busy_timeout` 5000), `(*Store).Close() error`
  - `BeginRun() (int64, error)`: next global sequence number
  - `Put(source, shard string, e feed.Entry, seq int64) (changed bool, err error)`: SHA-256 of the entry JSON with `Vuln.Modified` set to the zero time (sources re-export records with a new `modified` and no other change); same hash is a no-op; else upsert and log a change. Also refreshes the alias index (CVE IDs in `Vuln.ID` and `Vuln.Aliases`).
  - `Delete(source, shard, id string, seq int64) (bool, error)`
  - `DeleteMissing(source, shard string, seen map[string]struct{}, seq int64) (int, error)`: deletes records of that source and shard whose ID is not in `seen`
  - `ShardsOf(source string) ([]string, error)`, `Shards() ([]string, error)`
  - `Changes(shard string, after, upTo int64, fn func(feed.Entry) error) error`: latest state per ID changed in `(after, upTo]`, as put (with body) or del
  - `All(shard string, fn func(feed.Entry) error) error`
  - `SourceState(name string) (State, error)`, `SetSourceState(name string, s State) error`; `State{ETag, LastModified, Cursor, Extra string}`
  - CVE facts: `SetCVESeverities([]CVESeverity) error` with `CVESeverity{CVE string; CNA, ADP feed.Severity}`; `SetNVDSeverity(cve string, s feed.Severity, checked time.Time) error`; `ReplaceKEV(map[string]feed.KEVInfo) error`; `ReplaceAppleExploited([]string) error`; `ReplaceEPSS([]EPSSRow) error` with `EPSSRow{CVE string; EPSS, Percentile float64}`; `CVEFacts(fn func(CVEFacts) error) error` iterating only CVEs that are referenced by a record or are in KEV; `CVEFacts{CVE string; CNA, ADP, NVD feed.Severity; NVDChecked time.Time; KEV *feed.KEVInfo; AppleExploited bool; EPSS, Percentile float64}`
  - `PublishState(shard string) (PublishState, error)`, `SetPublishState(shard string, p PublishState) error`; `PublishState{SnapshotSeq, LastPublishedSeq int64; Snapshot feed.FileRef; SnapshotCreated time.Time; Deltas []feed.DeltaRef}`
  - Large batches (EPSS has about 300,000 rows) run in one transaction.

- [ ] **Step 1: Write failing tests**
  - `TestPutDedup`: same entry twice: first `changed==true`, second `false`; `Changes(shard,0,seq)` yields 1 entry. Same content with a different `Modified`: `changed==false`.
  - `TestChangesLatestState`: put at seq 1, put modified at seq 2, delete at seq 3: `Changes(s,0,3)` yields one `del`; `Changes(s,0,2)` yields the modified put.
  - `TestDeleteMissingScopedBySource`: shard `flare-runtime` has records from sources `cvelist` and `nodejs`; `DeleteMissing("nodejs", ...)` with empty `seen` deletes only the nodejs records.
  - `TestCVEFactsOnlyReferencedOrKEV`: three CVEs with severities, one referenced by a record alias, one in KEV, one neither: iteration returns exactly the first two.
  - `TestReplaceEPSSBatch`: 300,000 rows complete in under 5 seconds on the dev Mac.
- [ ] **Step 2: Run** `go test ./internal/store/`; FAIL.
- [ ] **Step 3: Implement** with `modernc.org/sqlite`. Tables (exact schema is yours): records, changes, aliases, source_state, cve_facts, publish_state, run_seq.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add SQLite store with change log and CVE facts"`

### Task 4: HTTP fetch client

**Files:**
- Create: `internal/fetch/fetch.go`
- Test: `internal/fetch/fetch_test.go`

**Interfaces:**
- Produces:
  - `New(o Options) *Client`; `Options{Concurrency int; RateLimits map[string]Limit; Retries int; Timeout time.Duration}`; `Limit{Requests int; Per time.Duration}`
  - `Conditional{ETag, LastModified string}`
  - `(*Client).Get(ctx, url string, c Conditional, hdr http.Header) (*Response, error)`; `Response{Status int; Body io.ReadCloser; ETag, LastModified string}`. 304 returns `Status==304` with a nil body.
  - `(*Client).Download(ctx, url, dest string, c Conditional) (Result, error)`; `Result{NotModified bool; ETag, LastModified string; Size int64}`. Writes to `dest+".part"`, then renames.
  - User-Agent `flare-pipeline/0.1` on every request. Retries (default 3, exponential backoff from 1 s) only on network errors, 429 and 5xx; honors `Retry-After`.

- [ ] **Step 1: Write failing tests** (all with `httptest.Server`)
  - `TestConcurrencyLimit`: 20 parallel `Get` with `Concurrency:8`; server counts max in-flight; assert `<=8`.
  - `TestRateLimit`: `Limit{Requests:5, Per:30*time.Second}` scaled down in test to `Per:300*time.Millisecond`; 6 requests take at least 300 ms.
  - `TestConditional304`: server returns 304 when `If-None-Match` matches; `Download` returns `NotModified==true` and leaves the existing file unchanged.
  - `TestDownloadAtomic`: server closes the connection mid-body; `dest` does not exist after the error.
  - `TestUserAgent`: server sees `flare-pipeline/0.1`.
  - `TestRetry503`: two 503 then 200: success with 3 calls.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement** with a semaphore channel and `golang.org/x/time/rate` per host.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add HTTP fetch client with limits and conditional GET"`

### Task 5: Severity and action rules

**Files:**
- Create: `internal/severity/severity.go`, `internal/actions/actions.go`
- Test: `internal/severity/severity_test.go`, `internal/actions/actions_test.go`

**Interfaces:**
- Produces:
  - `severity.FromVector(vector, source string) (feed.Severity, error)`: detects `CVSS:4.0/`, `CVSS:3.0/`, `CVSS:3.1/`, or a bare v2 vector; computes the base score with `github.com/pandatix/go-cvss`; maps to a level with the bands in Global Constraints.
  - `severity.FromLabel(label, source string) feed.Severity`: case-insensitive `critical`, `high`, `moderate`/`medium`, `low`/`negligible`; anything else `unknown`.
  - `severity.Best(cands ...feed.Severity) feed.Severity`: first candidate whose level is not `unknown`, else `unknown`.
  - `actions.For(ecosystem, pkg, recordID string, fixed []string) feed.Action`

- [ ] **Step 1: Write failing tests**
  - `TestFromVector`: `CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H` gives `critical`; `CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:U/C:H/I:N/A:N` gives `medium` (6.5); `CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N` gives `critical`; v2 `AV:N/AC:L/Au:N/C:P/I:P/A:P` gives `high` (7.5); `"garbage"` returns an error.
  - `TestFromLabel`: `MODERATE` gives `medium`, `negligible` gives `low`, `""` gives `unknown`.
  - `TestActionsFor` (table):
    - `("npm","left-pad","MAL-2026-1",nil)` gives `remove_package`
    - `("npm","lodash","GHSA-x",["4.17.21"])` gives `bump_dependency` `[4.17.21]`
    - `("PyPI","x","PYSEC-1",nil)` gives `remove_or_mitigate`
    - `("Go","stdlib","GO-1",["1.25.2"])` gives `update_app`; same for package `toolchain`
    - `("VSCode","ms-python.python","GHSA-y",["2026.1.0"])` gives `update_app`
    - `("Homebrew","openssl@3","BREW-1",["3.6.1"])` gives `brew_upgrade`; with no fixed versions gives `remove_or_mitigate`
    - `("Debian:12","openssl","DEBIAN-CVE-1",["3.0.17-1~deb12u1"])` gives `rebuild_image`; same for `Ubuntu:*` and `Alpine:*`
    - `("Flare:macapp","chrome","CVE-1",["142.0.1"])` and `("Flare:runtime","node","NODE-1",["24.1.0"])` give `update_app`
    - `("Flare:apple-os","macOS","SOFA-macOS-27.2",["27.2"])` gives `update_os`
    - Any ecosystem with no fixed versions gives `remove_or_mitigate`, except `MAL-` (always `remove_package`).
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add severity mapping and action rules"`

### Task 6: Product mapping

**Files:**
- Create: `internal/mapping/mapping.go`, `mapping/products.yaml`
- Test: `internal/mapping/mapping_test.go`

**Interfaces:**
- Consumes: `feed.Product`, `feed.VendorProduct`
- Produces:
  - `mapping.Load(path string) (*Mapping, error)`; `(*Mapping).Products() []feed.Product`; `(*Mapping).Hash() string` (SHA-256 of the file)
  - `(*Mapping).Match(vendor, product string, cpes []string) (feed.Product, bool)`: vendor and product compare case-insensitive after trimming spaces; a CPE matches when it starts with a product CPE prefix (for example `cpe:2.3:a:google:chrome:`)
  - `mapping.Ecosystem(kind string) string`: `macapp`→`Flare:macapp`, `browser_extension`→`Flare:browser-extension`, `runtime`→`Flare:runtime`
  - Validation errors: duplicate `id`, unknown `kind` (allowed: `macapp`, `browser_extension`, `runtime`), no `cve_products` and no `cpes`, unknown `version_scheme` (allowed: `semver`, `dotted`), unknown `exposed` (allowed: empty, `internet_content`).

- [ ] **Step 1: Write failing tests**
  - `TestMatchVendorProduct`: `Match("google","CHROME ",nil)` finds `chrome`.
  - `TestMatchCPE`: `Match("x","y",["cpe:2.3:a:google:chrome:142.0:*:*:*:*:*:*:*"])` finds `chrome`.
  - `TestLoadRejectsDuplicateID` and `TestLoadRejectsUnknownKind`.
  - `TestRepoMappingLoads`: `mapping/products.yaml` loads without error and contains IDs `vscode`, `cursor`, `docker-desktop`, `chrome`, `firefox`, `iterm2`, `postman`, `slack`, `zoom`, `intellij-idea`, `python`.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement** the loader and write `mapping/products.yaml` with the 11 entries above. Starting values (verify in Task 10, step 6): `chrome` bundle `com.google.Chrome`, Google/Chrome, exposed `internet_content`, self_updates true; `firefox` `org.mozilla.firefox`, Mozilla/Firefox, `internet_content`, true; `vscode` `com.microsoft.VSCode`, Microsoft/Visual Studio Code, `internet_content`, true; `cursor` `com.todesktop.230313mzl4w4u92`, cursor/cursor, `internet_content`, true; `docker-desktop` `com.docker.docker`, Docker/Docker Desktop, `internet_content`, true; `iterm2` `com.googlecode.iterm2`; `postman` `com.postmanlabs.mac`; `slack` `com.tinyspeck.slackmacgap`; `zoom` `us.zoom.xos`; `intellij-idea` `com.jetbrains.intellij` and `com.jetbrains.intellij.ce`, JetBrains/IntelliJ IDEA; `python` kind `runtime`, Python Software Foundation/CPython. Set `exact: true` only after Task 10 step 6 confirms the strings.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add product mapping loader and first product list"`

### Task 7: OSV record conversion

**Files:**
- Create: `internal/osvjson/osvjson.go`, `internal/osvjson/testdata/` (real records: one GHSA npm record with a CVSS v3 vector, one `MAL-` npm record, one Debian record with `Debian:11` and `Debian:12` affected entries, one record with an invalid vector, one withdrawn record)
- Test: `internal/osvjson/osvjson_test.go`

**Interfaces:**
- Consumes: `severity.*`, `actions.For`, `feed.*`
- Produces:
  - `osvjson.Vuln` (fields: `id`, `modified`, `withdrawn`, `aliases`, `upstream`, `summary`, `details`, `severity[] {type, score}`, `affected[] {package {ecosystem, name, purl}, ranges[] {type, events[]}, versions[], ecosystem_specific, database_specific}`, `references[] {type, url}`, `database_specific`)
  - `osvjson.Parse(b []byte) (Vuln, error)`
  - `osvjson.Convert(v Vuln, base string) (map[string]feed.Record, []string)`: returns records keyed by shard ID and warnings. Only affected entries whose ecosystem base (text before the first `:`) equals `base` are kept. Each shard gets its own record with only its affected entries.

Rules for `Convert`:
- `Kind`: `malicious` if ID starts with `MAL-`, else `vuln`.
- `Aliases`: `aliases` plus `upstream`, deduplicated, sorted.
- `Severity`: best of the record's vectors (v4, then v3, then v2), then `database_specific.severity` label, then any `severity[]` entry of type `Ubuntu` as a label; invalid vector adds a warning and is skipped.
- `Summary`: `summary`, else first line of `details`; at most 200 runes.
- `Refs`: `https://osv.dev/vulnerability/<id>` first, then up to 4 references, `ADVISORY` and `FIX` types first.
- `Action`: `actions.For(ecosystem, name, id, fixed)` where `fixed` is every `fixed` event in order, deduplicated.

- [ ] **Step 1: Write failing tests**
  - `TestConvertGHSA`: one record in shard `npm`, severity level from the vector, action `bump_dependency` with the fixture's fixed version, `Refs[0]=="https://osv.dev/vulnerability/<id>"`.
  - `TestConvertMalicious`: `Kind=="malicious"`, action `remove_package`.
  - `TestConvertDebianSplitsReleases`: shards `debian-11` and `debian-12`, each with one affected entry of its own release.
  - `TestConvertBadVector`: severity `unknown` (or the label fallback), one warning, no error.
  - `TestParseBadJSON`: returns an error, no panic.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add OSV parsing and conversion to feed records"`

### Task 8: Source framework and OSV source

**Files:**
- Create: `internal/source/source.go`, `internal/source/osv/osv.go`
- Test: `internal/source/osv/osv_test.go` (fixture server builds `all.zip` and `modified_id.csv` in the test from Task 7's testdata)

**Interfaces:**
- Consumes: `store.Store`, `fetch.Client`, `config.Config`, `mapping.Mapping`, `osvjson.*`
- Produces:
  - `source.Env{Store *store.Store; Fetch *fetch.Client; Cfg config.Config; Mapping *mapping.Mapping; Seq int64; Full bool; Log *slog.Logger; Workers int}`
  - `source.Source` interface: `Name() string`; `Sync(ctx context.Context, env *source.Env) (source.Stats, error)`; `Stats{Puts, Deletes, Warnings int}`
  - `osv.New(ecosystem string) source.Source` (name `osv:<ecosystem>`, store source name the same)

Behavior:
- State per ecosystem: `Cursor` = newest `modified_id.csv` timestamp processed (RFC 3339), `ETag` of `all.zip`.
- Full (no cursor, or `env.Full`): first read only the first line of `modified_id.csv` and keep its timestamp as the new cursor. Then `Download` `<OSV>/<eco>/all.zip` to `<CacheDir>/osv/<eco>/all.zip`. (Reading the cursor before the zip means a record changed during the download is fetched again by the next incremental run.) Open with `archive/zip` (random access on the file, not in memory). Decode entries with `env.Workers` goroutines; send records to one writer goroutine that calls `Store.Put` (SQLite has one writer). Then `DeleteMissing` for each shard of this source. Save the cursor read before the download.
- Incremental: stream `<OSV>/<eco>/modified_id.csv` line by line (`timestamp,id`, newest first). Collect IDs while `timestamp >= Cursor`. Stop reading and close the body at the first older line. If more than 5000 IDs, run a full sync instead. Fetch each `<OSV>/<eco>/<id>.json` (the client limits concurrency to 8). A withdrawn record calls `Delete` in every shard of this source. New `Cursor` = first line's timestamp.
- Stale shards: after each `Convert` in an incremental sync, call `Delete(source, shard, id, seq)` for every shard in `ShardsOf(source)` that is not in the output. (Example: a record corrected from `Debian:11` and `Debian:12` to only `Debian:12` must leave `debian-11`. If it stays, the engine reports a false positive.)
- Bad records: skip, add to `Warnings`, continue.
- `GIT` is a valid ecosystem value (spec 6.1, fallback for Homebrew formulae). It is not in the default list because its size is not measured yet. The engine plan decides how to use it.

- [ ] **Step 1: Write failing tests**
  - `TestOSVFullSync`: fixture `all.zip` with 4 records gives puts in shards `npm`; `SourceState` cursor equals the CSV's first timestamp.
  - `TestOSVIncremental`: after full sync, CSV gets one new line on top and the record file changes; second sync fetches exactly 1 record file (server counts) and produces 1 change.
  - `TestOSVCursorBoundaryInclusive`: a new record has the same timestamp as the cursor; it is fetched and stored.
  - `TestOSVStopsReadingEarly`: the CSV has 2 new lines, then 200,000 old lines (about 9 MB), written by the server in 4 KB chunks with a flush after each; the server counts bytes written before the first write error. Assert fewer than 1 MB were written.
  - `TestOSVFallbackToFull`: 5001 new lines cause one `all.zip` download.
  - `TestOSVWithdrawn`: a withdrawn record deletes it from all its shards.
  - `TestOSVIncrementalDropsShard`: a record in `debian-11` and `debian-12` changes to only `Debian:12`; after the sync it is not in `debian-11` and is still in `debian-12`.
  - `TestOSVFullCursorTakenBeforeZip`: the fixture server adds a new CSV line after it serves `all.zip`; the saved cursor is the timestamp from before the download, so the next incremental sync fetches the new record.
  - `TestOSVBadRecordContinues`: one invalid JSON file in `all.zip`; other records stored, `Warnings==1`.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add source framework and OSV source"`

### Task 9: CVE List v5 conversion

**Files:**
- Create: `internal/source/cvelist/convert.go`, `internal/source/cvelist/testdata/` (real CVE v5 JSON: one Chrome CVE with `lessThan` ranges and CNA CVSS, one with only CISA ADP CVSS, one REJECTED, one with `version: "n/a"`, one Firefox CVE matched only by an ADP CPE)
- Test: `internal/source/cvelist/convert_test.go`

**Interfaces:**
- Consumes: `mapping.Mapping`, `severity.*`, `actions.For`
- Produces: `cvelist.Convert(raw []byte, m *mapping.Mapping) (Result, error)`; `Result{CVE string; Rejected bool; Severity store.CVESeverity; Records map[string]feed.Record; Warnings []string}` (records keyed by shard ID)

Rules:
- CNA severity: first vector found in `containers.cna.metrics` in the order `cvssV4_0`, `cvssV3_1`, `cvssV3_0`, `cvssV2_0`. ADP severity: same, from the `containers.adp[]` entry whose `providerMetadata.shortName` is `CISA-ADP`.
- Products: each `affected[]` of the CNA container, matched by `vendor`/`product`, or by `cpes` from the CNA or any ADP `affected[]`. One record per matched product, ecosystem `mapping.Ecosystem(kind)`, package = product ID.
- Versions: for each `versions[]` entry with `status: affected`: with `lessThan`: `introduced` = `version` (or `"0"` when version is `0`, `*`, empty, `n/a` or `unspecified`), `fixed` = `lessThan`; with `lessThanOrEqual`: `introduced` as above, `last_affected` = that value; else an exact version goes into `Versions` (skip `n/a`, `unspecified`, `*`). `versionType` sets the range type: `semver` gives `SEMVER`, anything else `ECOSYSTEM`.
- Hints: no ranges and no versions adds `no_version_range`; product with `exact: false` adds `mapping_not_exact`.
- Record: `ID` = CVE ID, `Kind` vuln, `Severity` = `severity.Best(CNA, ADP)`, `Summary` from the English description (200 runes), `Refs` = `https://www.cve.org/CVERecord?id=<CVE>` then up to 4 references, `Action` from `actions.For` with the `fixed` values.
- `state: REJECTED` gives `Rejected=true` and no records.

- [ ] **Step 1: Write failing tests** (one per fixture): Chrome gives shard `flare-macapp`, package `chrome`, range `introduced:"0", fixed:"<lessThan>"`, CNA severity; ADP-only gives ADP severity in `Result.Severity.ADP` and the record; REJECTED gives `Rejected`; `n/a` gives hint `no_version_range` and no error; Firefox CPE match gives package `firefox`; an unmapped CVE gives `Records` empty and `Severity` filled.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add CVE List v5 conversion"`

### Task 10: CVE List v5 sync and mapping candidates

**Files:**
- Create: `internal/source/cvelist/sync.go`, `internal/source/cvelist/candidates.go`
- Modify: `cmd/flare-pipeline/main.go` (`mapping-candidates`)
- Test: `internal/source/cvelist/sync_test.go`

**Interfaces:**
- Consumes: `source.Env`, `cvelist.Convert`, `fetch.Client`
- Produces: `cvelist.New() source.Source` (name `cvelist`); `cvelist.Candidates(baselinePath, query string, w io.Writer) error`

Behavior:
- State: `Cursor` = last processed release tag (for example `cve_2026-11-03_1400Z`); `Extra` = JSON `{"baseline_date":"2026-11-03","mapping_hash":"..."}`.
- Full (no state, `env.Full`, mapping hash changed, or the cursor is older than the oldest of the last 100 releases): get the latest release from `<CVEListReleasesAPI>?per_page=100`, download the asset whose name ends in `_all_CVEs_at_midnight.zip.zip` to `<CacheDir>/cvelist/baseline.zip.zip`, extract the single inner zip to `<CacheDir>/cvelist/baseline.zip`, delete the outer file, iterate the inner zip's `.json` entries. A mapping hash change reuses the cached inner zip if it is from today. Then process the same release's delta asset. Then `DeleteMissing` for each Flare shard of this source.
- Incremental: list releases newer than the cursor (`?per_page=100`); for each one, oldest first, download its asset ending in `_delta_CVEs_at_<HHMM>Z.zip` and convert every `.json` entry in it. Puts are idempotent, so overlap between delta files is harmless. Do not depend on the claim that a delta holds all changes since midnight.
- Each converted CVE: `SetCVESeverities` (batched, 1000 per transaction), `Put` each record, and `Delete` the CVE ID from every Flare shard of this source that is not in `Result.Records` (this covers `Rejected` and a product removed from `affected[]`).
- `Candidates`: scan the cached baseline and print `vendor<TAB>product<TAB>count` for pairs where vendor or product contains `query` (case-insensitive), sorted by count.

- [ ] **Step 1: Confirm archive layout.** Run `curl -sL <latest delta asset URL> -o /tmp/d.zip && unzip -l /tmp/d.zip | head`. Record the folder names inside the zip in a comment in `sync.go`. Do the same for the baseline inner zip only by listing the outer zip with `unzip -l` on a downloaded copy (it is about 650 MB).
- [ ] **Step 2: Write failing tests** (fixture server: releases JSON, a nested baseline zip and two delta zips built in the test)
  - `TestCVEListFull`: first sync downloads the baseline once and stores the mapped records and the severities.
  - `TestCVEListIncrementalAllReleases`: cursor on day 1 at 1400Z; releases for day 1 at 2300Z and day 2 at 0100Z and 0200Z; sync downloads exactly those three delta zips, oldest first; the cursor becomes the day 2 0200Z tag.
  - `TestCVEListProductRemoved`: a stored Chrome CVE is updated so that `affected[]` no longer names Chrome; the record leaves `flare-macapp`.
  - `TestCVEListMappingChangeForcesFull`: change the mapping file; next sync processes the baseline again.
  - `TestCVEListRejectedDeletes`: a delta marks a stored CVE as REJECTED; the record is deleted.
- [ ] **Step 3: Run**; FAIL.
- [ ] **Step 4: Implement** sync and candidates; wire `flare-pipeline mapping-candidates --config <path> --query <text>`.
- [ ] **Step 5: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 6: Verify the mapping against real data.** Run a full cvelist sync, then `mapping-candidates` for `chrome`, `firefox`, `visual studio code`, `cursor`, `docker desktop`, `iterm`, `postman`, `slack`, `zoom`, `intellij`, `cpython`. Fix the `cve_products` strings in `mapping/products.yaml`, set `exact: true` where the strings are confirmed, and remove entries that have no CVE records. Re-run `go test ./internal/mapping/` and update `TestRepoMappingLoads` if an entry was removed.
- [ ] **Step 7: Commit** `git commit -m "Add CVE List v5 sync and mapping candidates command"`

### Task 11: Git sync helper and Homebrew source

**Files:**
- Create: `internal/source/gitsync/gitsync.go`, `internal/source/homebrew/homebrew.go`, `internal/source/homebrew/testdata/` (two real advisories, one with `database_specific.confidence: medium`)
- Test: `internal/source/gitsync/gitsync_test.go`, `internal/source/homebrew/homebrew_test.go` (tests create a local Git repo with `git init` and use its `file://` URL)

**Interfaces:**
- Produces:
  - `gitsync.Sync(ctx, url, dir, subdir string) (Changes, error)`; `Changes{Full bool; Changed, Deleted []string}` (paths relative to the repo). First call: `git clone --depth 1`, `Full=true`, `Changed` = all files under `subdir`. Later calls: `git -C dir fetch --depth 1 origin HEAD`, `git diff --name-status HEAD FETCH_HEAD -- subdir`, then `git reset --hard FETCH_HEAD`.
  - `homebrew.New() source.Source` (name `homebrew`, shard `homebrew`)

Rules: parse each `advisories/*.json` with `osvjson.Parse` and `osvjson.Convert(v, "Homebrew")`. Add hint `homebrew_confidence_<value>` when `database_specific.confidence` is not `high`; add hint `homebrew_range_<value>` when `affected[].ecosystem_specific.range_state` is not `affected`. When there is no `fixed` event and `ecosystem_specific.fix` is a string, use it as the fixed version. Deleted files delete their record. A full sync sweeps with `DeleteMissing`.

- [ ] **Step 1: Write failing tests**
  - `TestGitSyncChanges`: commit 2 files, sync (Full, 2 changed); modify one, delete one, commit, sync (1 changed, 1 deleted).
  - `TestHomebrewConvert`: medium-confidence fixture has hint `homebrew_confidence_medium`, action `brew_upgrade` or `remove_or_mitigate` as the fixture's data requires (assert the exact value from the fixture).
  - `TestHomebrewDeletedFile`: record removed after the file is deleted.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement** with `exec.CommandContext("git", ...)`.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add git sync helper and Homebrew advisory source"`

### Task 12: Node.js runtime source

**Files:**
- Create: `internal/source/nodejs/nodejs.go`, `internal/source/nodejs/testdata/` (`index.json` with about 30 versions over 3 majors, and 3 real `vuln/core/*.json` files, one of them with `vulnerable: "8.x || 7.x || 4.x || 6.x || 5.x"` and `patched: "^8.1.4 || ^7.10.1 || ^4.8.4 || ^6.11.1"`)
- Test: `internal/source/nodejs/nodejs_test.go`

**Interfaces:**
- Consumes: `gitsync.Sync` (repo `NodeSecurityGit`, subdir `vuln/core`), `fetch.Client` (`NodeDistIndex`)
- Produces: `nodejs.New() source.Source` (name `nodejs`, shard `flare-runtime`)

Rules:
- Released versions: `index.json` `version` values without the leading `v`, excluding any version with a `-` (prerelease).
- For each vuln file: parse `vulnerable` and `patched` with `semver.NewConstraint`. Affected versions = released versions where `vulnerable` is true and `patched` is false (or `patched` is empty). Record: `ID` = `NODE-<file name without .json>`, `Aliases` = `cve`, `Affected{Ecosystem: "Flare:runtime", Package: "node", Versions: <affected, sorted by semver>}`, `FixedVersions` = for each major that has affected versions, the lowest released version in that major that is above the highest affected version and satisfies `patched`; `Summary` = `description`; `Refs` = `ref`; `Severity` = `FromLabel(severity)` if the file has it.
- If `index.json` changed (ETag), reprocess all files, not only the changed ones.
- A constraint that does not parse: skip the file, add a warning.

- [ ] **Step 1: Write failing tests**
  - `TestNodeAffectedVersions`: for the fixture above with versions `8.1.3, 8.1.4, 7.10.0, 7.10.1`, affected contains `8.1.3` and `7.10.0`, not `8.1.4` or `7.10.1`; fixed versions `[8.1.4 7.10.1]` (major order descending).
  - `TestNodeBadConstraint`: warning, no error.
  - `TestNodeIndexChangeReprocesses`: new version in the index causes all records to be recomputed.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add Node.js runtime source"`

### Task 13: SOFA source (macOS and Safari)

**Files:**
- Create: `internal/source/sofa/sofa.go`, `internal/source/sofa/testdata/` (a trimmed real macOS feed with 2 OS versions and 3 security releases; a trimmed Safari feed)
- Test: `internal/source/sofa/sofa_test.go`

**Interfaces:**
- Produces: `sofa.New() source.Source` (name `sofa`, shard `flare-apple-os`)

Rules:
- macOS feed: for each `OSVersions[].SecurityReleases[]`: record `ID` = `SOFA-macOS-<ProductVersion>`, `Kind` = `os_release`, `Aliases` = keys of `CVEs` sorted, `Affected{Ecosystem: "Flare:apple-os", Package: "macOS", Ranges: [{ECOSYSTEM, [{introduced: "<major>.0"}, {fixed: "<ProductVersion>"}]}]}` where major is the text before the first `.`; action `update_os` `[ProductVersion]`; `Severity` unknown (the engine uses signals); `Refs` = `[SecurityInfo]`; `Summary` = `UpdateName`.
- Safari feed: inspect its structure first (step 1) and apply the same rules with package `Safari` and ID `SOFA-Safari-<version>`.
- Union of all `ActivelyExploitedCVEs` from both feeds: `Store.ReplaceAppleExploited`.
- Conditional GET per feed; on 304 skip that feed. Sweep with `DeleteMissing` after a feed is processed.

- [ ] **Step 1: Inspect the Safari feed.** Run `curl -s https://sofafeed.macadmins.io/v2/safari_data_feed.json | python3 -I -m json.tool | head -60` and write the fixture from it.
- [ ] **Step 2: Write failing tests**
  - `TestSOFAMacOSRecords`: release `27.2` gives `SOFA-macOS-27.2` with range `introduced 27.0, fixed 27.2`, aliases equal to the fixture's CVE keys.
  - `TestSOFAExploited`: `ReplaceAppleExploited` receives the union of both feeds' exploited CVEs.
  - `TestSOFANotModified`: 304 on both feeds gives no changes.
- [ ] **Step 3: Run**; FAIL.
- [ ] **Step 4: Implement.**
- [ ] **Step 5: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 6: Commit** `git commit -m "Add SOFA macOS and Safari source"`

### Task 14: KEV, EPSS and the signals shard

**Files:**
- Create: `internal/source/kev/kev.go`, `internal/source/epss/epss.go`, `internal/source/signals/signals.go`, testdata for each (real KEV JSON trimmed to 3 entries; EPSS CSV gzip with the `#model_version` comment line and 5 rows)
- Test: one `_test.go` per package

**Interfaces:**
- Produces: `kev.New()`, `epss.New()`, `signals.New()` (all `source.Source`; names `kev`, `epss`, `signals`)

Rules:
- KEV: conditional GET; map each `vulnerabilities[]` to `KEVInfo{DateAdded: dateAdded, RequiredAction: requiredAction, Ransomware: knownRansomwareCampaignUse == "Known"}` keyed by `cveID`; `ReplaceKEV`.
- EPSS: conditional GET (follows the redirect); gunzip; skip lines starting with `#` and the `cve,epss,percentile` header; round `epss` and `percentile` to 3 decimals; `ReplaceEPSS`.
- Signals: iterate `Store.CVEFacts`; `Put` one `Signal` per CVE into shard `signals` with `Severity = severity.Best(CNA, ADP, NVD)`, `KEV`, `AppleExploited`, `EPSS`, `Percentile`; then `DeleteMissing("signals", "signals", seen)`. It must run after all other sources.

- [ ] **Step 1: Write failing tests**
  - `TestKEVParse`: 3 entries stored; ransomware flag true only for `Known`.
  - `TestEPSSParse`: 5 rows, values rounded (`0.123456` becomes `0.123`).
  - `TestSignalsOnlyChangedAreLogged`: run signals twice with the same facts; second run logs 0 changes. Change one EPSS value in the third decimal; third run logs exactly 1 change.
  - `TestSignalsSeverityPreference`: CNA unknown, ADP high, NVD critical gives `high`.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add KEV, EPSS and signals shard"`

### Task 15: NVD enrichment, end-of-life data, mapping shard

**Files:**
- Create: `internal/source/nvd/nvd.go`, `internal/source/eol/eol.go`, `internal/source/mappingsrc/mappingsrc.go`, testdata (one NVD 2.0 response; one endoflife.date v1 product response)
- Test: one `_test.go` per package

**Interfaces:**
- Produces: `nvd.New()`, `eol.New()`, `mappingsrc.New()` (names `nvd`, `eol`, `mapping`)

Rules:
- NVD runs only when `Cfg.NVD.Enabled`. Candidates: CVEs from `CVEFacts` whose CNA and ADP are both `unknown` and whose `NVDChecked` is zero or older than 7 days. At most `MaxLookupsPerRun` per run. Request `<NVD>?cveId=<CVE>` with header `apiKey` when the env var is set. Rate limit through the fetch client: host `services.nvd.nist.gov`, 5 per 30 s without a key, 50 per 30 s with a key. Use the first vector in `metrics` in the order `cvssMetricV40`, `cvssMetricV31`, `cvssMetricV30`, `cvssMetricV2`, preferring entries with `type: Primary`. Store with `SetNVDSeverity`, also when no metric exists (to record the check time).
- EOL: for each `Cfg.EOLProducts`, GET `<EOL>/<product>`; for each `result.releases[]` put `EOLCycle{Product, Cycle: name, EOL: isEol, EOLDate: eolFrom, Latest: latest.name, Purls: result.identifiers[type=purl].id}` with ID `<product>:<cycle>` into shard `eol`; sweep.
- Mapping shard: put each `feed.Product` from `env.Mapping` into shard `mapping` with ID = product ID; sweep.

- [ ] **Step 1: Write failing tests**
  - `TestNVDDisabled`: no HTTP calls when disabled.
  - `TestNVDLimitAndHeader`: 3 candidates, `MaxLookupsPerRun: 2` gives 2 calls; with the env var set, the server sees header `apiKey`.
  - `TestNVDSkipsRecentlyChecked`: a CVE checked 1 day ago is not requested.
  - `TestEOLRecords`: fixture `nodejs` release `26` gives `EOLCycle{Product:"nodejs", Cycle:"26", EOL:false, EOLDate:"2029-04-30", Latest:"26.13.0"}` and purls that include `pkg:docker/library/node`.
  - `TestMappingShard`: 11 products gives 11 entries; removing one product from the file and syncing again deletes it.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add NVD enrichment, end-of-life data and mapping shard"`

### Task 16: Publisher

**Files:**
- Create: `internal/publish/publish.go`
- Test: `internal/publish/publish_test.go`

**Interfaces:**
- Consumes: `store.Store` (`Shards`, `All`, `Changes`, `PublishState`), `feed.*`
- Produces: `publish.Publish(st *store.Store, outDir string, seq int64, key ed25519.PrivateKey, retention time.Duration, now time.Time) (feed.Manifest, error)`; test hook `publish.beforeManifest func() error` (package variable, nil in production)

Rules:
- Paths: `shards/<shard>/snapshot-<seq>.jsonl.zst`, `shards/<shard>/delta-<from>-<to>.jsonl.zst`, `manifest.json` (the signed envelope from `feed.SignManifest`).
- Per shard: no snapshot yet: write a snapshot at `seq`. Else if `Changes(shard, LastPublishedSeq, seq)` is not empty: write one delta with `From=LastPublishedSeq`, `To=seq`.
- Then, for every shard, also when it had no changes in this run: write a new snapshot at the shard's current seq when the sum of delta sizes since the last snapshot is more than 50% of the snapshot size, or the snapshot is older than `retention`.
- Deltas form one chain per shard: each delta's `From` equals the previous delta's `To`. Snapshots do not break the chain.
- Drop deltas whose `Created` is older than `retention` from the list. Never drop the delta whose `From` equals `Snapshot.Seq` unless a new snapshot is written in the same publish.
- Invariant after every publish, for every shard: `Snapshot.Seq == ShardInfo.Seq`, or a listed delta has `From == Snapshot.Seq` and the chain reaches `ShardInfo.Seq`.
- Every file: write to a temp file in the same folder, `fsync`, rename. Write `manifest.json` last, also by temp file and rename. Only after the manifest rename, delete files that the new manifest does not list.
- `Manifest.Version` = 1, `Seq` = `seq`, `Generated` = `now`.

- [ ] **Step 1: Write failing tests**
  - `TestPublishFirstRun`: 2 shards give 2 snapshots, no deltas; manifest verifies with the public key; SHA-256 and size of each file match.
  - `TestPublishDeltaOnlyForChangedShards`: change one record in shard A; next publish adds one delta to A, none to B.
  - `TestPublishDeltaChain`: 5 runs with changes; for each shard, `Deltas[i].From == Deltas[i-1].To`.
  - `TestPublishSnapshotRule`: large deltas trigger a new snapshot; the delta chain stays intact.
  - `TestPublishRetention`: deltas older than retention leave the manifest and the disk. Scenario: one change at seq 2, then no changes for longer than `retention`; after each publish, the invariant above holds (a reader at the snapshot seq can reach the current seq).
  - `TestPublishCrashKeepsOldManifest` (Review Focus 1): set `beforeManifest` to return an error on the second publish; the old `manifest.json` still verifies and all files it lists exist with matching SHA-256.
  - `TestPublishReadBack`: snapshot plus deltas, applied in order with `feed.ReadEntries`, give the same set of entries as `Store.All`.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add publisher for signed snapshots and deltas"`

### Task 17: Run orchestration, CLI, launchd, end-to-end test

**Files:**
- Create: `internal/pipeline/pipeline.go`, `deploy/launchd/com.flare.pipeline.plist`, `deploy/README.md`
- Modify: `cmd/flare-pipeline/main.go`
- Test: `internal/pipeline/pipeline_test.go`, `cmd/flare-pipeline/main_test.go`

**Interfaces:**
- Consumes: all sources, `publish.Publish`, `lock.Acquire`
- Produces:
  - `pipeline.Run(ctx context.Context, cfg config.Config, o Options) (Report, error)`; `Options{Full bool; Only []string}`; `Report{Seq int64; Stats map[string]source.Stats; Errors map[string]error; Manifest feed.Manifest}`
  - CLI exit codes: 0 success, 1 fatal error (store, signing key, publish), 2 one or more sources failed, 3 already running.

Behavior:
- Source order: `mapping`, `cvelist`, one `osv:<eco>` per `Cfg.OSVEcosystems` (one after the other), `homebrew`, `nodejs`, `sofa`, `kev`, `epss`, `nvd`, `eol`, `signals`. `Only` limits to the named sources, but `signals` always runs.
- A source error is logged with `slog` and recorded in `Report.Errors`; the run continues. A store error aborts the run.
- Publish always runs after the sources, also after source errors.
- The fetch client is built from config: `Concurrency = Cfg.HTTPConcurrency`; `RateLimits["services.nvd.nist.gov"]` = 5 per 30 s, or 50 per 30 s when the NVD key env var is set. `Env.Workers = Cfg.Workers`.
- `run`: acquire `<DBPath>.lock` before opening the store; on `ErrLocked` exit 3. Lower priority with `syscall.Setpriority(syscall.PRIO_PROCESS, 0, n)` where `--nice` defaults to 10 (0 disables). Print a one-line summary per source.
- `serve --addr` (default `127.0.0.1:8787`): `http.FileServer` on `OutDir`.
- `keygen`: `feed.GenerateKeyFiles(SigningKey, SigningKey+".pub")`.
- launchd plist: label `com.flare.pipeline`, `ProgramArguments` = path to the binary, `run`, `--config`, path; `StartInterval` 3600; `ProcessType` `Background`; `Nice` 10; `LowPriorityIO` true; logs to `~/Library/Logs/flare-pipeline.log`. `deploy/README.md` gives the `launchctl bootstrap gui/$(id -u) ...` command. Do not load it yourself: the owner starts services.

- [ ] **Step 1: Write failing tests**
  - `TestRunEndToEnd`: one `httptest.Server` serves fixtures for every HTTP source; local Git repos serve Homebrew and Node data. First run: manifest verifies; shards `npm`, `flare-macapp`, `flare-apple-os`, `flare-runtime`, `homebrew`, `signals`, `eol`, `mapping` exist. Change one npm record and its CSV line; second run: `npm` gets exactly one delta with one put; no other shard gets a delta except `signals` if facts changed; `Manifest.Seq` increased by 1.
  - `TestRunPartialFailure` (Review Focus 2): KEV URL returns 500; the run returns `Errors["kev"] != nil`; other shards publish; KEV facts from the previous run are still in the store; CLI exit code 2.
  - `TestRunAlreadyRunning` (Review Focus 3): hold the lock, run the CLI, exit code 3, the store file is not created.
  - `TestServeLoopbackDefault`: default address is `127.0.0.1:8787`.
- [ ] **Step 2: Run**; FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...`; PASS.
- [ ] **Step 5: Commit** `git commit -m "Add run orchestration, CLI commands and launchd job"`

### Task 18: Live run and measurements

**Files:**
- Create: `docs/superpowers/reports/2026-11-pipeline-first-run.md`

- [ ] **Step 1: Build** `go build -o bin/flare-pipeline ./cmd/flare-pipeline`.
- [ ] **Step 2: Key and config.** `bin/flare-pipeline keygen --config pipeline.local.yaml` with `osv_ecosystems: [npm, PyPI, Go, Debian, Alpine]`.
- [ ] **Step 3: Full run with measurement.** `/usr/bin/time -l bin/flare-pipeline run --config pipeline.local.yaml --full`. Expected: exit 0 (or 2 with the failing source named); "maximum resident set size" below 1 GB (1,073,741,824 bytes).
- [ ] **Step 4: Incremental run.** Run again without `--full`. Record the duration and the number of changes per shard.
- [ ] **Step 5: Sizes.** Compare each shard snapshot size with the OSV `all.zip` size for that ecosystem (spec target: 5 to 10 times smaller). Record the totals.
- [ ] **Step 5b: Signals churn.** Record the `signals` snapshot size, and the size of the `signals` delta after the next daily EPSS update. If the delta is more than 20% of the snapshot, propose rounding `percentile` to 2 decimals in the report.
- [ ] **Step 6: Spot check.** Pick 3 known records (one npm GHSA with a fix, one `MAL-` npm package, one Chrome CVE) and confirm with `zstd -dc` plus `grep` that each is in the expected shard with the expected action and fixed version.
- [ ] **Step 7: Write the report** with the numbers from steps 3 to 6 and any target that was missed.
- [ ] **Step 8: Commit** `git commit -m "Add first live pipeline run report"`
