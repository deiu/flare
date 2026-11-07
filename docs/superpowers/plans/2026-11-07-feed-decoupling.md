# Feed Decoupling (Phase 1) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The app no longer depends on the pipeline's folder. The engine reads no key and no setting from `~/Library/Application Support/flare-pipeline/` at run time: its trusted keys and its feed address come from the build. A signed manifest can rotate the key (`next_key`), move the feed to a new address (`moved_to`) and say until when it is valid (`expires`). The engine asks for the manifest with conditional requests, and the Health tab names the feed host and says when the feed has expired. No Cloudflare work.

**Architecture:** A new package `internal/feedtrust` embeds a committed `trust.json` (the trusted public keys and a feed URL that stays empty in phase 1) and a build URL variable that `scripts/build-app.sh` sets with `-ldflags -X`; a build with no URL falls back to the local feed folder as a `file://` URL, for development builds only. The manifest gets three signed fields. `internal/feedsync` verifies with a set of keys, stores a key that the feed announces, keeps the verified envelope and its validators in `feed_meta` for 304 answers, and follows one signed move per run. The engine picks the URL in this order: `--feed`, the stored move, the build URL, `trust.json`, the fallback. The output gets `feed_expires`, `feed_checked` and `feed_source`, and the app shows them.

**Tech Stack:** Go 1.26.3 (the standard `testing` and `net/http/httptest` packages), Swift 6 and SwiftUI for macOS 26 with Swift Testing, POSIX shell for the build script, Node for the docs gate.

**Spec:** `docs/superpowers/specs/2026-11-07-feed-hosting-design.md`, sections 3 (Phases) and 5.1 to 5.6, with 5.15 (privacy) and 10 (open questions). Read them in full before each task. Also: engine design section 8 rules 7 and 9 (`docs/superpowers/specs/2026-11-04-flare-engine-design.md`), and rulings R36, R36b, R46, R62, R263, R297 and R309 in `docs/superpowers/rulings.md`.

**Owner request (2026-11-07):** "add moved_to to the design, skip all CF setup for now and let's just focus on decoupling the app from the pipeline first".

**Not in this plan:** phases 2 and 3 of the spec: the `signals` split, the Atom changelog, the R2 upload and everything in spec sections 5.7 to 5.14. Phase 1 keeps today's rule for a lower seq: `ErrSeqBackward` fails the scan.

## Global Constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. The ones that this plan touches most are `inventory-stays-on-the-mac.md`, `tests-check-meaning-not-words.md`, `prove-each-new-test.md`, `unit-tests-do-not-sleep.md` and `docs-in-simple-english.md`.
- Never open, print or copy the private signing key of the pipeline, and never use its path in code or tests. A test uses the committed test key in `testdata/golden/feed/` or a key that the test makes with `ed25519.GenerateKey`.
- Never run the pipeline (`make feed`, `flare-pipeline run`, `serve`), the launchd job or the app. Never run `flare-engine` against `~/Library/Application Support/Flare/`; Go tests use temporary data folders.
- No test uses the network. A feed host is an `httptest.Server`; a test of the fallback gives the home folder as a parameter.
- No change to `ErrSeqBackward` for a lower seq (spec section 3). A redirect stays refused (`newHTTPClient` in `internal/feedsync/source.go`).
- The output schema stays 3: the three new output fields are optional, and the app decodes an output without them.
- Clocks: every new function that reads the time takes `now` or `at`. Tests use fixed times.
- Verification before each commit: `NODE_OPTIONS= make check` (it runs `go vet ./... && go test -race ./...`, `(cd app && swift test)` and the docs gate).
- Commits go to `main`, one task per commit, files added by path, a plain English sentence as the message, with no AI attribution line of any kind (no Co-Authored-By, no session link, no "Generated with").
- A question that this plan does not answer becomes a ruling. Number new rulings after the last one in `docs/superpowers/rulings.md` at the time of the task, and tell the controller.
- Each task keeps the docs that it makes false true in the same commit: the row of its package in the repo map of `AGENTS.md`, and the other files that the task names.

## Shared files (another stream works at the same time)

The R309 Health light is on `main` (commit 94a2f58), so Task 11 builds on it. Another stream may still change `docs/DECISIONS.md`, `docs/QA.md` and `docs/superpowers/rulings.md`. Every task rebases on `main` right before its commit.

## Review Focus

1. **No key from the pipeline's folder.** After Task 8, no code path of the engine reads `feed.key.pub` or any file under `flare-pipeline/` except the feed files of the development fallback. `grep -rn "feed.key" internal/engine cmd/flare-engine internal/feedsync` finds only comments and tests.
2. **The signature covers the new fields.** `expires`, `next_key` and `moved_to` are in the signed body, never in the envelope. A changed field fails the verify (Task 1).
3. **Only a signature moves the feed.** A redirect, a 3xx with a `Location`, or a host that serves a manifest that does not verify never changes the stored URL. A move is stored only after the new host's manifest verifies with a trusted key and has a seq that is not lower (Task 9).
4. **`--feed` and `--pubkey` are exact.** With `--feed`, no move is followed or stored. With `--pubkey`, the embedded keys and the stored `accepted_key` are not used, and no `next_key` is stored. The harness and the golden tests depend on this (Tasks 6, 8, 9).
5. **A 304 is not "nothing to do".** After a 304, a newly needed shard is still planned from the stored envelope, a stale shard is retried, and `MarkShardsNeeded` still runs (Task 7).
6. **Old feeds keep working.** The frozen test feed has none of the new fields: every golden test passes unchanged (Tasks 1, 6, 8).
7. **The notarized build never has the fallback.** `scripts/build-app.sh --notarize` refuses an empty or non-`https://` URL before any build (Task 10).
8. **The owner's existing engine database keeps its data.** The stored key hash of today's database equals the hash of the embedded owner key, so the first scan after the update needs no reset (Task 6, a test row with a database written by the old code path).

## File Structure

- `internal/feed/manifest.go`: the three fields and `VerifyManifestWith` (a set of keys).
- `internal/feedtrust/` (new): `feedtrust.go`, `trust.json`, `feedtrust_test.go`.
- `internal/edb/edb.go` (or a new `internal/edb/feedmeta.go`): the `feed_meta` accessors.
- `internal/config/config.go`, `pipeline.example.yaml`, `internal/publish/publish.go`, `internal/pipeline/pipeline.go`: the pipeline side.
- `internal/feedsync/feedsync.go`, `internal/feedsync/source.go`, and a new `internal/feedsync/move.go`: keys, conditional requests, the move.
- `internal/engine/config.go`, `internal/engine/engine.go`, `internal/finding/output.go`, `cmd/flare-engine/scan.go`, `sync.go`, `agent.go`: the wiring.
- `scripts/build-app.sh`, `.gitignore`: the build URL.
- `app/Sources/FlareKit/Model/ScanOutput.swift`, `app/Sources/FlareKit/Present/Health.swift`, `app/Sources/FlareKit/Settings/HealthTab.swift`, `app/Tests/FlareKitTests/HealthTests.swift`, the fixture.
- Docs: `AGENTS.md`, `deploy/README.md`, `docs/QA.md` (new section 4d), `docs/DECISIONS.md`, `docs/diagrams/engine.html`, `docs/diagrams/pipeline.html`, `docs/superpowers/rulings.md`.

## Order and parallel work

| Task | Needs | May run in parallel with |
|---|---|---|
| 1 Signed fields (`internal/feed`) | none | 2, 4 |
| 2 Embedded trust (`internal/feedtrust`) | none | 1, 4 |
| 3 The owner's key (controller) | 2 | 1, 4, 5 |
| 4 Feed state in the engine database (`internal/edb`) | none | 1, 2 |
| 5 Pipeline side (`internal/config`, `internal/publish`, `internal/pipeline`) | 1 | 4, 6, 10 |
| 6 Trusted keys and rotation (`internal/feedsync`) | 1, 4 | 5, 10 |
| 7 Conditional requests (`internal/feedsync`) | 6 | 5, 10 |
| 8 Engine wiring (`internal/engine`, `internal/finding`, `cmd/flare-engine`) | 2, 3, 7 | 10 |
| 9 `moved_to` (`internal/feedsync`, `internal/engine`, `cmd/flare-engine`) | 5, 8 | 10, 11 |
| 10 Build URL (`scripts/build-app.sh`) | 2 | 5 to 9, 11 |
| 11 App: Health words and feed line (`app/`) | 8 | 9, 10 |
| 12 Docs and the owner's check list | 1 to 11 | none |

Tasks 6, 7 and 9 all change `internal/feedsync`, so they run one after the other. Tasks 8 and 9 both change `internal/engine` and `cmd/flare-engine`.

### Task 1: Signed fields in the manifest

**Files:**
- Modify: `internal/feed/manifest.go`, `internal/feed/feed_test.go`
- Create: `internal/feed/testdata/manifest-fields.json` (a golden signed envelope)

**Interfaces:**
- Produces:

```go
// In Manifest (spec 5.1 to 5.3). All three are inside the signed body.
Expires time.Time `json:"expires,omitzero"`
NextKey string    `json:"next_key,omitempty"` // base64 Ed25519 public key
MovedTo string    `json:"moved_to,omitempty"` // absolute base URL

// VerifyManifestWith checks the envelope against each key in order and
// returns the manifest and the key that signed it. It returns ErrBadSignature
// when no key verifies.
func VerifyManifestWith(env []byte, keys []ed25519.PublicKey) (Manifest, ed25519.PublicKey, error)
```

Rules:
- `VerifyManifest` stays and calls `VerifyManifestWith` with one key, so no caller changes in this task.
- An empty key list is `ErrBadSignature`, never a panic.
- `version` stays 1.

- [ ] **Step 1: Write the failing tests:** `TestNewManifestFieldsAreSigned` (a table: change `expires`, `next_key` or `moved_to` inside the body after signing; each fails with `ErrBadSignature`), `TestManifestWithoutNewFieldsVerifies` (the envelope of `testdata/golden/feed/manifest.json` verifies with the test key, and the three fields are zero), `TestVerifyWithTellsWhichKeySigned` (two keys, the second signs), `TestSignedManifestWithNewFieldsMatchesGoldenBytes` (fixed time and test key; compare with the golden file, `-update` writes it).
- [ ] **Step 2: Run** `go test ./internal/feed/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each new test once (for example, put `MovedTo` in the envelope) and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/feed/` row of `AGENTS.md` names the three signed fields.
- [ ] **Step 6: Commit** "Add expires, next_key and moved_to to the signed manifest".

### Task 2: Embedded trust

**Files:**
- Create: `internal/feedtrust/feedtrust.go`, `internal/feedtrust/trust.json`, `internal/feedtrust/feedtrust_test.go`

**Interfaces:**
- Produces:

```go
// trust.json: {"feed_url": "", "keys": []}
//
// buildURL is set by scripts/build-app.sh with
// -ldflags "-X github.com/deiu/flare/internal/feedtrust.buildURL=<url>".
var buildURL string

// Keys returns the trusted public keys of the build. An entry that is not a
// valid base64 Ed25519 public key is an error, so a bad commit fails every
// test and not only a live sync.
func Keys() ([]ed25519.PublicKey, error)

// URL returns the feed URL of the build: buildURL, else feed_url of
// trust.json, else FallbackURL(home); fallback is true only in the last case.
func URL(home string) (url string, fallback bool)

// FallbackURL is the development fallback: the local feed folder of the
// pipeline as a file URL, with the space of "Application Support" escaped.
func FallbackURL(home string) string
```

Rules (spec 5.1):
- The package reads no file at run time: `trust.json` comes in with `go:embed`.
- `trust.json` has an empty key list in this commit. Task 3 fills it.
- The comments say why the keys are in a committed file and why the fallback is for development builds only.

- [ ] **Step 1: Write the failing tests:** `TestTheBuildURLWinsOverTrustJSON`, `TestNoURLGivesTheFallbackFileURL` (a home with a space; `url.Parse` of the result gives the folder path back), `TestABadKeyInTrustIsAnError` (through an unexported parse function that takes the bytes). The URL tests set and restore `buildURL`.
- [ ] **Step 2: Run** `go test ./internal/feedtrust/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** add a row for `internal/feedtrust/` to the repo map of `AGENTS.md`.
- [ ] **Step 6: Commit** "Add the embedded feed trust of the build".

### Task 3: The owner's public key in `trust.json` (controller)

**Files:**
- Modify: `internal/feedtrust/trust.json`

This task is the controller's, not a builder's. It waits for the owner's answer to open question 1 of the spec (which key or keys).

- [ ] **Step 1:** The controller fills the key from `feed.key.pub` (the public key file only) into the `keys` list of `trust.json`. When the owner chooses both Macs, the controller adds the second Mac's public key from the owner.
- [ ] **Step 2:** Add a test row to `internal/feedtrust/feedtrust_test.go`: `TestTheCommittedTrustHasAKey` (the list is not empty and every key parses).
- [ ] **Step 3: Run** `NODE_OPTIONS= make check`.
- [ ] **Step 4: Commit** "Embed the owner's feed public key".

### Task 4: Feed state in the engine database

**Files:**
- Modify: `internal/edb/edb.go` (or create `internal/edb/feedmeta.go`), `internal/edb/edb_test.go`

**Interfaces:**
- Produces (names are the builder's; the keys are the spec's):

```go
type Validators struct{ ETag, LastModified string }
func (d *DB) StoredManifest() (env []byte, v Validators, url string, ok bool, err error)
func (d *DB) SetStoredManifest(env []byte, v Validators, url string) error
func (d *DB) AcceptedKey() (key, announcer ed25519.PublicKey, ok bool, err error)
func (d *DB) SetAcceptedKey(key, announcer ed25519.PublicKey) error
func (d *DB) ClearAcceptedKey() error
func (d *DB) SetFeedChecked(t time.Time) error
func (d *DB) FeedChecked() (time.Time, bool, error)
func (d *DB) SetFeedExpires(t time.Time) error // zero deletes the key
func (d *DB) FeedExpires() (time.Time, bool, error)
func (d *DB) MovedURL() (string, bool, error)
func (d *DB) SetMovedURL(to, from string) error // appends from to moved_from, at most 10, newest last
func (d *DB) MovedFrom() ([]string, error)
```

Rules (spec 5.1 to 5.4):
- All values are rows of `feed_meta`, so `ResetFeed` clears them with no change. No schema change.
- `SetMovedURL` writes the URL and the list in one transaction.

- [ ] **Step 1: Write the failing tests:** `TestResetFeedClearsTheMoveTheKeyAndTheValidators`, `TestMovedFromKeepsTheNewestTen`, `TestAZeroExpiresDeletesTheStoredExpires`.
- [ ] **Step 2: Run** `go test ./internal/edb/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/edb/` row of `AGENTS.md` names the stored manifest, the accepted key and the stored move.
- [ ] **Step 6: Commit** "Store the feed manifest, accepted key and move in the engine database".

### Task 5: The pipeline side

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`, `pipeline.example.yaml`, `internal/publish/publish.go`, `internal/publish/publish_test.go`, `internal/pipeline/pipeline.go`, `internal/pipeline/roundtrip_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces: config keys `manifest_valid_for` (duration, default 48h), `next_key` (a path to a public key file, default empty) and `moved_to` (a URL, default empty). `Publish` takes them in one options value, for example `publish.Fields{ValidFor time.Duration; NextKey string; MovedTo string}`.

Rules (spec 5.1 to 5.3):
- `expires` is `generated + manifest_valid_for`. `manifest_valid_for` must be greater than 0.
- `next_key` is read when the run starts, with the other keys, so a bad file fails before any download. It must be a valid public key and must not be the public key of the signing key.
- `moved_to` must be an absolute `http://` or `https://` URL with a host and no user, query or fragment.
- `pipeline.example.yaml` shows the three keys with their defaults and a comment each.

- [ ] **Step 1: Write the failing tests:** a table test of the config checks (`TestConfigChecksTheFeedFields`, a row for each refused value), `TestPublishSetsExpiresNextKeyAndMovedTo`, and a row in the round trip test: a feed with `moved_to` and `next_key` set still syncs into the engine with the test key.
- [ ] **Step 2: Run** `go test ./internal/config/ ./internal/publish/ ./internal/pipeline/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each new test once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** `deploy/README.md` gets a short section "Rotate the key or move the feed": what `next_key` and `moved_to` do, that a move or a rotation reaches every app, and that `moved_to` stays set until the old address is no longer read.
- [ ] **Step 6: Commit** "Publish expires, next_key and moved_to from the pipeline config".

### Task 6: Trusted keys and rotation in the sync

**Files:**
- Modify: `internal/feedsync/feedsync.go`, `internal/feedsync/feedsync_test.go`

**Interfaces:**
- Consumes: Tasks 1 and 4.
- Produces:

```go
// Trust is the set of keys a sync may accept. Exact is true for --pubkey:
// then the stored accepted key is neither used nor stored.
type Trust struct {
    Keys  []ed25519.PublicKey
    Exact bool
}
// Sync takes a Trust in place of one key. Result gets Expires time.Time.
```

Rules (spec 5.1, 5.3):
- The keys to try: `Trust.Keys`, then the stored `accepted_key` (unless `Exact`).
- Before the verify, a stored `accepted_key` is dropped when neither it nor its announcer is in `Trust.Keys` (unless `Exact`).
- After the verify: a `next_key` in the manifest is stored as `accepted_key` with the signing key as its announcer (unless `Exact`, or when the key is already trusted).
- The feed identity is the hash of the key that signed. A stored hash that equals the hash of the signing key, or of the stored `accepted_key`'s announcer when the accepted key signed, is the same feed. Every other change of hash, and a lower seq, is `ErrSeqBackward` as today.
- The sync stores `expires` (`SetFeedExpires`; zero when the manifest has none) and `feed_checked` (`SetFeedChecked(at)`), only when the manifest was read from the source in this run. With a zero `at`, it stores no `feed_checked`, as for `MarkShardsNeeded`.

- [ ] **Step 1: Write the failing tests:** `TestTheSyncTrustsTheRightKeys`, one table test with a row for each case of spec section 7 ("Keys"), including "a database that today's code synced with the owner key still syncs after the change" (write the stored hash the old way, then sync with `Trust{Keys: [owner]}`). `TestTheSyncStoresExpiresAndTheCheckTime`.
- [ ] **Step 2: Run** `go test ./internal/feedsync/` and see them fail.
- [ ] **Step 3: Implement.** Update every caller of `Sync` to pass `Trust{Keys: []ed25519.PublicKey{pub}, Exact: true}`, so behaviour stays as it is until Task 8.
- [ ] **Step 4: Run** the tests. Break each row once (for example, skip the announcer check) and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `internal/feedsync/` row of `AGENTS.md`, if it has one; else the `cmd/flare-engine/` or `internal/engine/` row that names the sync.
- [ ] **Step 6: Commit** "Verify the feed with a set of keys and accept an announced next key".

### Task 7: Conditional requests for the manifest

**Files:**
- Modify: `internal/feedsync/source.go`, `internal/feedsync/feedsync.go`, `internal/feedsync/feedsync_test.go`

**Interfaces:**
- Consumes: Tasks 4 and 6.
- Produces:

```go
type Source interface {
    Get(ctx context.Context, relPath string) (io.ReadCloser, error)
    // GetManifest reads manifest.json. With validators from an earlier read,
    // an HTTP source asks the host whether it changed; notModified is true
    // on a 304. A folder source always reads the file.
    GetManifest(ctx context.Context, v edb.Validators) (body []byte, nv edb.Validators, notModified bool, err error)
}
```

Rules (spec 5.4):
- An ETag gives `If-None-Match` with the ETag as stored. Else a `Last-Modified` gives `If-Modified-Since`. A weak ETag is sent as it came.
- The validators are sent only when the stored `manifest_url` equals the base URL of this source.
- On 304: verify the stored envelope with the trusted keys (Task 6), then plan, apply and mark as after a 200. A 304 with no stored envelope is an error that names the host.
- On 200: verify, then store the envelope, the validators and the URL. A body that fails the verify changes nothing that is stored.
- The size limit of 8 MiB stays.

- [ ] **Step 1: Write the failing tests** with an `httptest` host that counts the conditional headers: `TestTheManifestRequestIsConditional` (a table: ETag, `Last-Modified` only, weak ETag, another URL sends none), `TestA304StillAppliesANewlyNeededShard`, `TestA200WithABadSignatureKeepsTheStoredManifest`, `TestFlarePipelineServeAnswers304` (an `httptest` server with `http.FileServer` over a test feed folder: the second sync gets a 304).
- [ ] **Step 2: Run** and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Commit** "Ask for the feed manifest with conditional requests".

### Task 8: Engine wiring

**Files:**
- Modify: `internal/engine/config.go`, `internal/engine/engine.go`, `internal/engine/engine_test.go`, `internal/finding/output.go`, `cmd/flare-engine/scan.go`, `cmd/flare-engine/sync.go`, `cmd/flare-engine/agent.go`, `cmd/flare-engine/main_test.go`
- Check: `scripts/app-fixture.sh` and `internal/harness/golden.go` still pass `--feed` and `--pubkey` (or their options) with the test feed.

**Interfaces:**
- Consumes: Tasks 2, 3, 6 and 7.
- Produces: `Options.FeedURL` empty means "no `--feed`"; `Options.PubKeyPath` empty means "the keys of the build". The output gets:

```go
FeedExpires *time.Time `json:"feed_expires,omitempty"`
FeedChecked *time.Time `json:"feed_checked,omitempty"`
FeedSource  string     `json:"feed_source,omitempty"` // host[:port] for http(s), "folder" for a folder or file URL
```

Rules (spec 5.1, 5.3, 5.5):
- `DefaultOptions` no longer names `flare-pipeline/feed.key.pub` or the feed folder. The URL order is `--feed`, the URL of the build (`feedtrust.URL`), the fallback. Task 9 adds the stored move between the first two.
- Keys: `--pubkey` gives `Trust{Keys: [that key], Exact: true}`; else `Trust{Keys: feedtrust.Keys()}`. No key at all is a clear error (`ErrNoTrustedKey`), exit code 1.
- The flags `--feed` and `--pubkey` of `scan`, `sync` and `mcp` default to empty, and their help text says what empty means.
- `feed_source` never holds a path. With `--no-sync`, it is the source that the last sync used (store it in `feed_meta` with the manifest URL).
- The schema stays 3.

- [ ] **Step 1: Write the failing tests:** `TestTheEngineReadsNoKeyFromThePipelineFolder` (a home folder with no `flare-pipeline` folder, a test feed elsewhere, the build's keys replaced by the test key through a test hook; the scan syncs), `TestTheFeedURLOrder` (a table: `--feed`, build URL, fallback), `TestTheOutputNamesTheFeedSourceAndTimes` (http host with port, folder), and in `cmd/flare-engine/main_test.go` a row for "no trusted key" (exit 1).
- [ ] **Step 2: Run** `go test ./internal/engine/ ./cmd/flare-engine/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests and `go test ./internal/harness/` (the golden tests must pass unchanged). Break each new test once and restore. Run `scripts/app-fixture.sh`, commit the new fixture if it changed, and run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `cmd/flare-engine/` row of `AGENTS.md` (`--feed` and `--pubkey` are overrides of the build), the `internal/engine/` row, and the "Ed25519 key in `feed.key.pub`" line of `docs/DECISIONS.md` section 5 (the key now comes from the build; `--pubkey` replaces it).
- [ ] **Step 6: Commit** "Take the feed keys and address from the build".

### Task 9: `moved_to`

**Files:**
- Create: `internal/feedsync/move.go`, `internal/feedsync/move_test.go`
- Modify: `internal/engine/engine.go`, `internal/engine/engine_test.go`, `cmd/flare-engine/sync.go`, `cmd/flare-engine/scan.go`, `cmd/flare-engine/main_test.go`

**Interfaces:**
- Consumes: Tasks 4 to 8.
- Produces (names are the builder's):

```go
// Location is where a sync reads the feed. Fixed is true for --feed: then
// a move is neither followed nor stored.
type Location struct {
    URL   string
    Fixed bool
}
// SyncFeed reads the manifest at loc, follows at most one signed move, and
// syncs. Result gets URL (the base URL that the shards came from), Moved
// (true when this run stored a move) and Notes (the lines of spec 5.2).
func SyncFeed(ctx context.Context, db *edb.DB, loc Location, open func(string) (Source, error), trust Trust, need []string, tmpDir string, at time.Time) (Result, error)
```

Rules (spec 5.2), each a row of one table test:
- Followed and stored in the same run when the target passes the checks and its manifest verifies with a trusted key, is the same feed (or a rotation) and has a seq that is not lower.
- Refused targets: does not parse; no host; a user, query or fragment; `file://` or a path; `http://` from an `https://` feed; another scheme; the current URL or one in `moved_from` (a loop). The engine syncs from the old manifest and adds the note "The feed says that it moved to <URL>, but Flare refused the address: <reason>."
- The new host fails or its manifest fails a check: nothing is stored, the engine syncs from the old manifest, and adds the note "The feed says that it moved to <host>, but Flare could not read it there: <reason>."
- One hop: a `moved_to` in the new host's manifest is not followed in this run.
- `Fixed`: no move is followed or stored; the note says that `--feed` was given.
- A stored move is used before the URL of the build (engine). `sync --reset` clears it (the existing `ResetFeed`).
- The stored validators belong to the old URL, so after a move none are sent (Task 7 rule).
- A 3xx from the old or the new host is still refused.
- Notes go into the output `errors`, except the `--feed` note, which only `sync` and `scan --format text` print.

- [ ] **Step 1: Write the failing tests:** `TestASignedMoveIsFollowedOnce` (the table above, with two `httptest` hosts), and in `internal/engine/engine_test.go` `TestAStoredMoveComesBeforeTheBuildURL` and `TestResetReturnsToTheBuildURL`.
- [ ] **Step 2: Run** and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each row once and restore. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `cmd/flare-engine/` row of `AGENTS.md` (`sync --reset` also clears a stored move). If the owner approved the engine text of spec section 5.15 (open question 2), write it into `docs/conventions/inventory-stays-on-the-mac.md` in this commit; else leave the convention and tell the controller.
- [ ] **Step 6: Commit** "Follow a signed move of the feed to a new address".

### Task 10: The feed URL of the app build

**Files:**
- Modify: `scripts/build-app.sh`, `.gitignore`

Rules (spec 5.1):
- The URL is `FLARE_FEED_URL`, else the first line of `feed-url.local` at the repo root (git-ignored), else empty.
- A URL that is not empty goes into the engine build with `go build -ldflags "-X github.com/deiu/flare/internal/feedtrust.buildURL=<url>"`. An empty URL builds as today, so the engine uses `trust.json` or the development fallback.
- The script prints one line that names the URL that it embeds, or "development fallback: the local feed folder".
- `--notarize` checks the URL before the identity search and before any build: empty, or not `https://`, stops with an error.
- No test framework for shell exists in the repo; the check is by hand in Step 2.

- [ ] **Step 1: Implement.**
- [ ] **Step 2: Check by hand** without building the app: run the URL part of the script in a subshell (or `bash -n scripts/build-app.sh` and a dry function call) for an empty URL, `http://127.0.0.1:8787/` and `--notarize` with no URL. Write the three results in the commit body. Do not run the full script: it signs and builds.
- [ ] **Step 3: Docs:** the `scripts/build-app.sh` row of `AGENTS.md` names `FLARE_FEED_URL`, `feed-url.local` and the `--notarize` check.
- [ ] **Step 4: Run** `NODE_OPTIONS= make check`.
- [ ] **Step 5: Commit** "Let the app build take the feed URL".

### Task 11: The app shows the feed and its expiry

**Files:**
- Modify: `app/Sources/FlareKit/Model/ScanOutput.swift`, `app/Sources/FlareKit/Present/Health.swift`, `app/Sources/FlareKit/Settings/HealthTab.swift`, `app/Tests/FlareKitTests/HealthTests.swift`, `app/Tests/FlareKitTests/SettingsRenderTests.swift`

**Interfaces:**
- Consumes: Task 8 (the output fields) and the R309 light (`freshness` in `Present/Health.swift`).
- Produces: `ScanOutput` gets `feedExpires: Date?`, `feedChecked: Date?`, `feedSource: String?`. `HealthPage` gets the same. `DataCause` gets `feedExpired(expires: Date, published: Date, checked: Date)` and `feedNotRead(since: Date)`.

Rules (spec 5.3, 5.5):
- `feedExpired` when `feedExpires` is in the past and `feedChecked` is within `Screen.overdueAfter`; its words are the first quote of spec 5.3; no "Scan now".
- `feedNotRead` when `feedChecked` is older than `Screen.overdueAfter`; its words are the second quote of spec 5.3; "Scan now".
- When `feedExpires` is in the past, the age line is warm and `freshness` (R309) gives `.stale`, also before 3 days.
- An output without the new fields gives exactly the R297 causes and the R309 light of today.
- The feed line under the age line: "Feed: <feedSource>" for a host, "Feed: a folder on this Mac" for `folder`, no line when the field is missing.

- [ ] **Step 1: Write the failing tests:** rows in the `dataCauses` table test for `feedExpired`, `feedNotRead` and an output without the new fields; a `freshness` row for an expired feed less than 3 days old; `theFeedLineNamesTheHostOrAFolder`. A render test of the tab with an expired feed.
- [ ] **Step 2: Run** `cd app && swift test` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the tests. Break each once and restore. Read the PNG. Run `NODE_OPTIONS= make check`.
- [ ] **Step 5: Docs:** the `app/` row of `AGENTS.md` if it names the Health causes.
- [ ] **Step 6: Commit** "Show the feed host and an expired feed in the Health tab".

### Task 12: Docs and the owner's check list

**Files:**
- Modify: `docs/QA.md` (new section 4d, "Feed decoupling, please verify", from the list below), `docs/DECISIONS.md` (section 1: the "Next" list and the documents list name this plan; section 2 step 6; section 4 item 7: the new rulings to check), `deploy/README.md` (if Task 5 did not cover the reset and the move), `docs/diagrams/engine.html` (the engine reads the keys and the URL from the build; a signed move), `docs/diagrams/pipeline.html` (the three signed fields), `docs/superpowers/rulings.md` (the rulings that the controller gives you).

- [ ] **Step 1:** `docs/DECISIONS.md` section 2 step 6: the option "Start a new feed" with `keygen` breaks every build that embeds the old key. Write that a new pipeline Mac copies `feed.key` through a safe channel, or the old Mac first announces the new Mac's public key with `next_key` (`deploy/README.md`), and that a new key also needs a new `trust.json`.
- [ ] **Step 2:** Search the living docs for lines that are now false: `grep -rn "feed.key.pub\|flare-pipeline/feed\|--pubkey\|no engine uses the feed" AGENTS.md docs/*.md deploy/README.md docs/diagrams/*.html`.
- [ ] **Step 3:** Run `NODE_OPTIONS= make check`.
- [ ] **Step 4: Commit** "Update the docs for the feed decoupling".

## Rulings to record

The controller records these as rulings, numbered after the last one in `docs/superpowers/rulings.md` at that time (R309 is the last on 2026-11-07, so R310 to R318 here). Each line: decision; reason; cost if wrong. They are the spec's "my call" items of phase 1, plus builder calls of this plan.

- **R310** (Task 2): the trusted keys are in a committed `internal/feedtrust/trust.json`; the build URL comes from `-ldflags -X`, set by `scripts/build-app.sh` from `FLARE_FEED_URL` or the git-ignored `feed-url.local`.; a key change shows in a commit and in review, and the owner can try a host without a commit.; Cost if wrong: a fork changes one file; two places can hold a URL, and the script prints which one it used.
- **R311** (Tasks 2, 10): a build with no URL uses the local feed folder as a `file://` URL; `--notarize` refuses an empty or non-`https://` URL.; the owner's own build keeps working with no step, and a build for other people never reads a folder.; Cost if wrong: an owner build without a URL reads the pipeline's feed files as before.
- **R312** (Tasks 6, 8): `--pubkey` replaces the embedded keys, and the stored accepted key is neither used nor stored with it.; the harness and the golden tests must verify with exactly the test key.; Cost if wrong: none known.
- **R313** (Task 6): rotation by a signed `next_key` with an announce time of at least 90 days; the engine keeps the accepted key only while the build embeds it or its announcer; the feed identity is the hash of the signing key.; an app that is not updated keeps working through a planned rotation, and a build that drops a stolen key drops what the thief announced.; Cost if wrong: an app that is off for the whole announce time and not updated stops at the switch.
- **R314** (Task 9): a signed `moved_to` is followed at once, in the same run, one hop only, and stored in `feed_meta` above the build URL; refused targets are a bad URL, `file://` or a path, `https` to `http`, and a loop (the current URL or one of the last 10 left); `--feed` neither follows nor stores; `sync --reset` clears it.; only the signature may move the feed, and a reset must undo everything that the feed did.; Cost if wrong: a publisher that moves back to an old address needs a reset on each Mac.
- **R315** (Task 5): `expires` is `generated` plus 48 h by default (`manifest_valid_for`).; an hourly pipeline may be off for a day and a night, and the app learns from the signed word before its 3 day rule (R263).; Cost if wrong: a weekend with the pipeline Mac off shows "expired" until the next run.
- **R316** (Task 7): the engine stores the verified envelope and its validators (ETag, else `Last-Modified`) with their URL, and sends a condition only to that URL.; a 304 has no body, but the sync still plans from the manifest, and `flare-pipeline serve` sends only `Last-Modified`.; Cost if wrong: about 29 KB more in the engine database.
- **R317** (Tasks 8, 11): `feed_source` is `host[:port]` for an `http(s)` feed and `folder` for a folder or `file://` URL, never a path; the Health tab shows "Feed: <host>" or "Feed: a folder on this Mac".; the person can see where the data comes from, and no path leaves the engine output for the app.; Cost if wrong: none known.
- **R318** (Task 11): an expired feed makes the R309 light red and the age line warm before 3 days; the causes `feedExpired` and `feedNotRead` come from `feed_expires` and `feed_checked`.; the light and the words must agree, and the signed expiry is a cause the app can trust.; Cost if wrong: a publisher that sets a short `manifest_valid_for` makes every app red early.

## Owner "please verify" list (for `docs/QA.md`, new section 4d)

Task 12 copies this list into `docs/QA.md`. Do it after all tasks are on `main`.

1. Build with `scripts/build-app.sh` and no `FLARE_FEED_URL`. The script prints that it uses the development fallback. Install and press "Scan now". The Health tab says "Feed: a folder on this Mac".
2. Rename `~/Library/Application Support/flare-pipeline/feed.key.pub` for one scan, press "Scan now", and rename it back. The scan works, because the key comes from the build.
3. In a terminal, start `bin/flare-pipeline serve --config <your config>`. Build with `FLARE_FEED_URL=http://127.0.0.1:8787/ scripts/build-app.sh` and install. Press "Scan now" twice. The Health tab says "Feed: 127.0.0.1:8787". `flare-engine last` shows `feed_checked` with the time of the second scan.
4. Move check: start a second `serve` on port 8788 (`--addr 127.0.0.1:8788`). Set `moved_to: http://127.0.0.1:8788/` in your pipeline config and run `make feed`. Press "Scan now": the Health tab says "Feed: 127.0.0.1:8788". Remove `moved_to`, run `make feed`, run `/Applications/Flare.app/Contents/MacOS/flare-engine sync --reset`, and press "Scan now": the Health tab says "Feed: 127.0.0.1:8787" again. The reset downloads all shards once.
5. `flare-engine last` shows `feed_expires` 48 hours after `feed_generated`.
6. Stop both `serve` processes. Build again without `FLARE_FEED_URL` (step 1), so the app reads the local folder again until phase 3.
7. Check that `scripts/build-app.sh --notarize` with no `FLARE_FEED_URL` stops at once with an error, before it builds.

## Open questions for the owner

1. **Which key does the build embed?** (spec section 10, question 1). Task 3 waits for it. Recommendation: both Macs' public keys for now.
2. **The engine sentence of `inventory-stays-on-the-mac`** (spec section 10, question 2). Task 9 writes it only after the owner approves it.

## Execution notes

- Tasks 1, 2 and 4 start together. Task 3 is the controller's, after Task 2 and the owner's answer to question 1.
- Tasks 5 and 10 can run next to Tasks 6 and 7, because they touch other packages. Tasks 6, 7, 8 and 9 run in this order.
- Task 11 can run next to Task 9 and Task 10, after Task 8.
- Each task ends with the full gate: `NODE_OPTIONS= make check`.
- No task runs the app, the pipeline or `serve`, and no task runs the engine against the owner's data folder. The owner does the steps of section 4d.
