# Feed hosting: decouple the app from the pipeline, then host the feed on Cloudflare R2

Date: 2026-11-07. State: draft for the owner; changed the same day after the owner's answer ("add moved_to to the design, skip all CF setup for now and let's just focus on decoupling the app from the pipeline first"). No code is written yet. The plan of phase 1 is `docs/superpowers/plans/2026-11-07-feed-decoupling.md`.

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**. A "my call" has its reason and its cost if wrong. Every number is measured in the repo or on the owner's Mac on 2026-11-07, or it is marked as an estimate. Each design area names its phase (section 3).

## 1. Goal

Today the feed is a folder on the Mac that runs the pipeline, and the engine reads that folder and the public key next to it. The goal is a feed that any number of Flare apps on other Macs can read, at minimal cost, with the same trust as today: the engine checks the signature of the manifest and the size and hash of every file.

Main design section 3, goal 6, said: "The pipeline can move to external infrastructure later. The only change is the address that the engine downloads from." This design keeps that promise for the data. It adds what a feed on another host needs: a key and a feed address that the app carries, a signed move to a new address, freshness, conditional requests and, in phase 3, an upload, cache rules and a cleanup of old files.

## 2. Owner decisions

From `docs/DECISIONS.md`, section 3, the bullet of 2026-11-07:

- The host is Cloudflare R2 behind its CDN, with a custom domain on the bucket. The aim is minimal cost for any number of apps **(owner)**.
- The feed stays as static signed files: the manifest, the snapshots and the deltas. There is no RSS for the data. An Atom changelog file sits next to the manifest, for people and tools. The app does not use it **(owner)**.
- The `signals` shard is split into `kev`, `epss` and `severity`, so an app can check each one separately **(owner)**.
- The pipeline uploads with its own Go code through the S3 API of R2. Wrangler (the Cloudflare command line tool) is only for the one-time setup: the bucket, the custom domain and the token. The launchd job needs no Node **(owner)**.
- Privacy: the engine keeps downloading only the shards that it needs, from the public CDN. The owner accepts that the CDN logs show which shards an IP address downloads. Flare has no accounts, so the shard list is tied to an IP address and not to a person **(owner)**.

From the owner's answer to the first draft (2026-11-07):

- The signed manifest can name a new feed address, `moved_to` (section 5.2) **(owner)**.
- The work comes in phases. Phase 1 decouples the app from the pipeline, with no Cloudflare work. The Cloudflare setup waits **(owner)**.

## 3. Phases

| Phase | What | Sections |
|---|---|---|
| 1, now | Decouple the app from the pipeline. The engine reads no key and no setting from `~/Library/Application Support/flare-pipeline/` at run time: the trusted keys and the feed address come from the build (`trust.json`), with key rotation (`next_key`), `moved_to`, the signed `expires` field and its Health words, conditional requests, and the `feed_source` output field with the "Feed: <host>" line. The pipeline side is only what the engine needs: `expires`, `next_key` and `moved_to` in the signed manifest, and their configuration. No Cloudflare work. | 5.1 to 5.6 |
| 2 | The `signals` split and the Atom changelog. | 5.7, 5.8 |
| 3 | Cloudflare: the R2 upload, the cache headers, the deletion of old files, the bucket checks, the credentials, the Cloudflare setup, the cost estimate, the license check of the sources, the pipeline sentence of the convention `inventory-stays-on-the-mac`, and the rule change "an older seq is not newer". | 5.9 to 5.15 |

Phase 1 works against any static host of the feed folder: the local folder, `flare-pipeline serve`, or a web server. Phase 1 keeps today's rule for a lower seq: `ErrSeqBackward` fails the scan (section 5.11 has the phase 3 change) **(owner, for the split into phases; my call, for the line between them)**.

## 4. Current state

- **Feed format** (`internal/feed/`): a manifest (`manifest.go`) with `version` 1, `generated`, `seq` and one `ShardInfo` for each shard (snapshot, deltas, `records`). It is signed with Ed25519 inside an envelope (`body`, `sig`). Shard files are zstd JSON lines (`codec.go`). The fixed shard names are `signals`, `eol` and `mapping` (`shard.go`).
- **Publish** (`internal/publish/publish.go`): it writes `shards/<shard>/snapshot-<seq>.jsonl.zst` and `shards/<shard>/delta-<from>-<to>.jsonl.zst`, then `manifest.json` last, then deletes every file that the new manifest does not list (`removeUnlisted`). A new snapshot comes when the deltas are more than half the snapshot or the snapshot is older than the retention (168 h). Deltas older than the retention go once the snapshot has passed them (`keepDeltas`). The R68 drop check refuses a shard that lost more than 100 records and more than 10% (exit code 4). An emptied shard stays listed.
- **Run** (`internal/pipeline/pipeline.go`): the sources, then publish, then compaction. The run history (R298 to R308, `internal/store/runs.go`) records each run with its result: `published`, `partial`, `refused`, `stopped` or `failed`. Exit codes: 0, 1, 2, 3, 4 and 64. `flare-pipeline serve` serves the feed folder with `http.FileServer`, which sends `Last-Modified` and answers `If-Modified-Since`, but sends no ETag.
- **Signals**: the sources `cvelist` (CNA and ADP severity), `nvd`, `kev`, `sofa` (Apple's note), `chromerel` (Google's note) and `epss` fill the table `cve_facts` in `pipeline.db`. The last source, `signals` (`internal/source/signals/signals.go`), writes one `feed.Signal` per CVE into the `signals` shard.
- **Engine sync** (`internal/feedsync/`): `Open` takes a folder, a `file://` URL or an `http(s)://` base URL. The HTTP client refuses a redirect to another host or from https to http, accepts only status 200 and has an idle timeout of 60 s. `Sync` reads `manifest.json` (at most 8 MiB), verifies it with one key, and refuses with `ErrSeqBackward` when the stored key hash differs or the seq is lower than the stored seq. It downloads only the shards in need, at most 4 at a time, and checks the size and SHA-256 of each file.
- **Engine defaults** (`internal/engine/config.go`): the feed is the folder `~/Library/Application Support/flare-pipeline/feed`, and the public key is `feed.key.pub` next to it. `flare-engine scan`, `sync` and `mcp` take `--feed` and `--pubkey`. The golden tests (`internal/harness/golden.go`) give the frozen test feed and its test key.
- **App**: `scripts/build-app.sh` builds the engine with a plain `go build` and puts it in `Contents/MacOS`. The app passes no `--feed` and no `--pubkey`. The Health tab (`app/Sources/FlareKit/Present/Health.swift`) explains old data with the R297 words and infers the cause from times, because "the output has no field that says whether its scan synced". Ruling R309 (commit 94a2f58) adds a light before "Last scan".
- **Keys on the owner's Macs**: `docs/DECISIONS.md` section 2 says that on 2026-11-04 the second Mac chose a new feed with its own key. So the two Macs may sign with two keys.
- **The owner's feed on 2026-11-07**: seq 9, 46 shards, 110 files, 41 MB. `manifest.json` is 28,952 bytes. The largest file is `shards/npm/snapshot-1.jsonl.zst` (6,798,238 bytes). The `signals` shard has 86,674 records; its snapshot is 1,096,947 bytes, and its largest delta (`delta-2-3`, the first EPSS day) is 992,229 bytes.

## 5. Design

### 5.1 The key and the feed address in the build (phase 1)

- **Embedded trust** **(my call)**: a new package `internal/feedtrust` embeds a committed file `trust.json` with `go:embed`. It holds a list of trusted public keys (base64, as in `feed.key.pub`) and a feed URL, which is empty until phase 3. The owner's public key is public, so the file can be in Git. Reason: a committed file shows each key change in a commit and in review, and every build (the app, `make engine`, the tests) gets the same keys. Cost if wrong: a fork must change one file.
- **Keys come only from `trust.json`** **(my call)**. The engine never reads `feed.key.pub` at run time. `--pubkey <file>` stays on `scan`, `sync` and `mcp` and replaces the embedded keys for that run, for the tests, the harness and a Mac whose local feed has another key. With `--pubkey`, the stored `accepted_key` is not used, and a `next_key` is not stored. A build whose `trust.json` has no key refuses to sync without `--pubkey`, with a clear error.
- **The feed URL of a build** **(my call)**, in this order:
  1. `scripts/build-app.sh` takes the URL from the environment variable `FLARE_FEED_URL`, or, when it is not set, from the first line of the git-ignored file `feed-url.local` at the repo root. It passes the URL to the engine build with `-ldflags -X` on a variable of `internal/feedtrust`, and prints the URL that it embeds.
  2. Else the URL in `trust.json` (empty until phase 3).
  3. Else the **development fallback**: the local feed folder as a file URL, `file://<home>/Library/Application%20Support/flare-pipeline/feed`, computed at run time from the home folder. It is for development builds only. `scripts/build-app.sh --notarize` refuses to build when the URL is empty or is not `https://`, so a build for other people never has the fallback.
  - Reason: until a host exists, the owner's own build keeps working with no step, and the owner can point a build at `flare-pipeline serve` or any web server with one variable. A URL in the build script and not in `trust.json` lets the owner test a host without a commit. Cost if wrong: two places can hold a URL; the script prints which one it used.
  - The fallback still reads the feed files from the pipeline's folder, as any host would serve them. It reads no key and no configuration there.
- **Order of the URL at run time** **(my call)**: `--feed` wins; else the URL that a signed move stored (section 5.2); else the URL of the build; else the fallback.
- **Key rotation, the simplest safe scheme** **(my call)**:
  - The manifest gets an optional signed field `next_key`. The pipeline sets it from a public key file named in `pipeline.yaml` (`next_key`), during an announce time of at least 90 days.
  - The engine trusts the embedded keys and one stored key (`feed_meta` key `accepted_key`, with the key that announced it). When a manifest that a trusted key signed names `next_key`, the engine stores it. A manifest verifies when any embedded key or the accepted key signed it.
  - The engine keeps `accepted_key` only while the build embeds that key or the key that announced it. A normal rotation keeps it; a build that drops a stolen key also drops the key that the thief announced.
  - When the publisher switches to the new key, the next build embeds both keys, and later builds drop the old one.
  - The stored feed identity changes from "the hash of the one key" to "the hash of the key that signed the stored manifest". A manifest signed by the accepted key is the same feed, so `ErrSeqBackward` does not fire for a planned rotation, and no reset is needed. A lower seq still gives `ErrSeqBackward` in phase 1.
  - Reason: an app that is not updated during the announce time keeps working, and a new build works before and after the switch. Cost if wrong: an app that was off for the whole announce time and is not updated stops at the switch, with a signature error in the Health tab, until it is updated.
- **What the scheme does not cover**: a lost key and a stolen key. With a lost key, no manifest can name a next key. With a stolen key, the thief can sign a manifest that names the thief's own `next_key`, or a `moved_to` (section 5.2). Both need a new build with a new embedded key that no longer embeds the old one. Until the person updates the app, a lost key stops the sync, and a stolen key lets the thief serve signed data to the apps that are not updated. Flare has no update channel of its own, so this is a real limit. Keep `feed.key` off any machine except the pipeline Mac, as `AGENTS.md` already says.
- **A new pipeline Mac**: `docs/DECISIONS.md` section 2, step 6, says that a new Mac may "Start a new feed" with `keygen`, "because no engine uses the feed yet". Once a build embeds the key, that is false: a new key breaks every build that does not embed it. A new pipeline Mac must get `feed.key` through a safe channel, or the old Mac must rotate to the new Mac's key first. The phase 1 plan changes that step.

### 5.2 `moved_to`: a signed move to a new feed address (phase 1)

The decision to have the field is the owner's **(owner)**. The details are **(my call)**.

- **The field**: the manifest gets an optional signed field `moved_to`, the new base URL of the feed. The pipeline sets it from `pipeline.yaml` (`moved_to`). The manifest that names it is a normal manifest: it has its seq and all its shards, so an engine of an older build, which ignores the field, still reads valid data. The old host serves this manifest as its last one. The pipeline config check refuses a `moved_to` that is not an absolute `http://` or `https://` URL with a host and no user, query or fragment.
- **What the engine does**, when it reads a verified manifest with `moved_to` and the run has no `--feed`:
  1. It checks the target (below). A refused target leaves the feed where it is: the engine syncs from this manifest as normal and adds an error line: "The feed says that it moved to <URL>, but Flare refused the address: <reason>."
  2. It opens the target and reads its `manifest.json` at once, in the same run. The manifest must verify with a trusted key (section 5.1), its seq must not be lower than the stored seq, and its key must be the same feed (or a rotation).
  3. Only then does it store the target as its feed URL (`feed_meta` key `feed_url`, above the URL of the build) and sync the shards from the new host. The stored ETag and `Last-Modified` belong to the old URL, so they are dropped (section 5.4).
  4. When the new host cannot be read or its manifest fails a check, the engine stores nothing, syncs from the old manifest as normal, and adds an error line: "The feed says that it moved to <host>, but Flare could not read it there: <reason>." The next run tries again, because the old host still serves the move.
- **One hop in a run**: a `moved_to` in the new host's manifest is not followed in the same run. The engine stores the first move; the next run reads the new host and may move again.
- **A loop**: the engine keeps the URLs that it moved away from (`feed_meta` key `moved_from`, at most 10, newest last). A `moved_to` that names the current URL or one of them is a loop: the move is refused (step 1) with the reason "the feed would move back to an address that it left". Reason: two hosts that name each other would make every run move. Cost if wrong: a publisher that really moves back to an old address needs the person to reset the engine.
- **Which targets are refused**: a URL that does not parse; one with no host, or with a user, a query or a fragment; a `file://` URL or a folder path (a host must never point the engine at a path on the Mac); `http://` when the current feed is `https://` (a move must not give up TLS). `http://` is allowed only when the current feed is `http://` or a folder, for development with `flare-pipeline serve`. Any other scheme is refused.
- **Only the signature moves the feed**. An HTTP redirect is still refused as today (`newHTTPClient` in `internal/feedsync/source.go`): a CDN, a proxy or a captive portal cannot move the feed. The `moved_to` field is inside the signed body, so only the holder of a trusted key can move it.
- **`--feed` wins**: with `--feed`, the engine reads only that location. It neither follows nor stores a `moved_to`; `flare-engine sync` and `scan --format text` print one line that names the move. Reason: the tests, the harness and the owner's checks must read exactly the feed they name. Cost if wrong: none known.
- **Reset**: `flare-engine sync --reset` deletes `feed_meta`, which holds `feed_url` and `moved_from`, with the rest of the feed data. The next sync starts from the URL of the build again. If that host still serves the move, the engine moves again, so a reset is always safe. The engine stores the move in `feed_meta` and not in `settings`, so that this one command undoes everything that the feed did.
- **Privacy**: after a move, the engine sends its requests to an address that the person did not configure but that the signed feed named. See section 5.15.
- **What it does not cover**: a stolen key can move every app that is not updated to the thief's host (section 5.1). The new host still has to sign with a trusted key, so the thief needs the key in both cases.

### 5.3 Freshness (phase 1)

- The manifest gets a signed field `expires` (an RFC 3339 time) **(my call)**. Publish sets it to `generated` plus `manifest_valid_for` from `pipeline.yaml`, 48 h by default. Reason: the pipeline publishes once an hour, so 48 h lets the pipeline Mac be off for a day and a night before any app says that the feed is old. It is shorter than the 3 days of the app's age line (R263), so the app learns from the publisher's own signed word before the generic rule. Cost if wrong: a weekend with the pipeline Mac off makes every app say "expired" until the next run.
- The fields `expires`, `next_key` and `moved_to` have `omitempty`. A manifest without them (an old feed, or the frozen test feed) keeps working, and the app keeps the rules of R263 and R297 for it. The manifest `version` stays 1, because no engine reads it, so a bump protects nothing.
- **What the engine does with an expired manifest**: it still uses the data. Nothing is refused. The engine stores `feed_expires` in `feed_meta` with `feed_generated`, and also `feed_checked`: the time of the last sync that read a valid manifest from the host (a 200 or a 304). A scan with `--no-sync` does not change it. The output gets `feed_expires` and `feed_checked` next to `feed_generated`.
- **Why the cause can be trusted**: `generated` and `expires` are signed, so a host or a network in the middle cannot make old data look new. `feed_checked` is set by the engine itself. With both, the app no longer has to infer from times whether a scan read the feed (the gap that R297 names).
- **Health tab words** **(my call)**. A new `DataCause` case, `feedExpired`, shows when `feed_expires` is in the past and `feed_checked` is within the scan interval:
  > "This data expired on <date>. The last scan, <age>, read the feed and found no newer one. The publisher of the feed has not published since <date of generated>. Until it does, Flare keeps using this data."

  With no "Scan now", because a scan finds the same feed. A second new case, `feedNotRead`, shows when `feed_checked` is older than the scan interval:
  > "Flare could not read the feed since <age>. This data may be old. Press Scan now to try again."

  When `feed_expires` is in the past, the age line is warm, also before 3 days, and the light of R309 is red, so the light and the words agree. For an output without `feed_expires` or `feed_checked`, the R297 words stay as they are.

### 5.4 Conditional requests (phase 1)

- `feedsync.Source` gets a second method for the manifest only **(my call)**: `GetManifest(ctx, validators) (body, newValidators, notModified, err)`. The validators are the ETag and the `Last-Modified` time that the host sent with the stored manifest. The HTTP source sends `If-None-Match` when it has an ETag, else `If-Modified-Since` when it has a `Last-Modified` time, and accepts 200 and 304. Reason: a CDN sends an ETag, and `flare-pipeline serve` (`http.FileServer`) sends only `Last-Modified`, so both work. The folder source ignores the validators and always reads the file. Shard files keep `Get`, with no condition: their paths never change.
- **Stored state** **(my call)**: `feed_meta` gets `manifest_env` (the full verified envelope, about 29 KB today), `manifest_etag`, `manifest_last_modified` and `manifest_url` (the URL that the validators belong to). Reason: a 304 has no body, but the sync still needs the manifest to plan the shards that the inventory needs now (a new lock file can need a new shard), to retry a stale shard, and to mark the shards as needed (`MarkShardsNeeded`). Cost if wrong: about 29 KB more in the database.
- **On 304**: the engine verifies the stored envelope again with the trusted keys (one Ed25519 check is fast), records `feed_checked` and goes on as after a 200. On 200, it verifies the new envelope and stores it with its validators only after the verify succeeds. A body that fails the verify never replaces the stored one. The engine sends the validators only when `manifest_url` is the URL of this run, so a move or a `--feed` run never uses validators of another host.
- A weak ETag (`W/"..."`, which a CDN gives when it compresses the manifest) goes back as it came.
- `ResetFeed` already deletes all of `feed_meta`, so a reset also clears the validators and the envelope.

### 5.5 What the app changes (phase 1)

- **Changes**: the model of the engine output reads `feed_expires`, `feed_checked` and `feed_source` (all optional). The Health tab gets the words of section 5.3 and one line under the age line: "Feed: <host>" for an `http(s)` feed, or "Feed: a folder on this Mac" for a folder. `feed_source` is the host with its port for an `http(s)` feed, and the word `folder` for a folder or a `file://` URL. It is never a path of the Mac. The fixture is made again with `scripts/app-fixture.sh`.
- **No change**: the scan schedule, the notifications, the popover, the settings and the way the app starts the engine. The app passes no `--feed` and no `--pubkey`, so the engine uses the build's values. The app never reads `changes.atom`.

### 5.6 Local mode (phase 1, and true in every phase)

- `make feed`, `flare-pipeline serve`, `--feed <folder>` and `--pubkey <file>` keep working for tests and development. The golden tests and `internal/testfeed` keep the frozen test feed and its test key, and give `--feed` and `--pubkey` as today.
- In phase 3, `upload.enabled` is false by default **(my call)**, so a run without R2 is exactly what it is today.

### 5.7 The signals split (phase 2)

- **Shards** **(owner for the split; my call for what goes where)**:

| Shard | Fields of `feed.Signal` | Filled from |
|---|---|---|
| `kev` | `kev`, `apple_exploited`, `google_exploited` | `kev` (CISA KEV), `sofa` (Apple's note), `chromerel` (Google's note) |
| `epss` | `epss`, `percentile` | `epss` |
| `severity` | `severity` | `cvelist` (CNA and ADP), `nvd` |

  Apple's and Google's notes go in `kev`, because R69 counts them like KEV: all three say "attackers use this". The owner's name `kev` stays. Reason: an app that wants to know "is a new flaw used by attackers" downloads only `kev`, which holds only the CVEs with one of the three notes. Cost if wrong: the name `kev` covers more than CISA's list; the field names inside say which note it is.
- **Entries**: each shard uses the same `feed.Entry` with `Signal`, keyed by CVE, with only the fields of that shard. A CVE is in a shard only when it has data for it. `Signal.Severity` gets `omitzero`, so a `kev` entry carries no empty severity **(builder for the exact form)**. The source `signals` stays the last source and writes the three shards from `cve_facts`.
- **Engine**: the engine database stores the three parts, and the reader joins them into one `feed.Signal`, as today **(builder for the schema; the schema version goes up by one)**. `NeededShards`, `prunable`, `clearShard`, `applyEntry`, the table list of `ResetFeed`, `coreShard` and `globalShard` name the three new shards in place of `signals`. A missing or stale `kev`, `epss` or `severity` turns coverage off, as a missing `signals` does today (R36b).
- **Migration** **(my call)**: the pipeline publishes the old `signals` shard next to the three new ones while `legacy_signals` is true (the default in the first release of phase 2). The new engine never asks for `signals`. Reason: an engine of an older build would otherwise see a missing core shard (R36b): no findings would clear, and KEV would be gone, so no alert would fire, until the app is rebuilt. The old shard costs about 1.1 MB of snapshot plus its deltas, and a few seconds of each run. Cost if wrong: one more shard for the overlap time.
- **The end of the overlap**: a later change sets `legacy_signals` to false. Publish then drops a shard in a new list of retired shards from the manifest and from `publish_state`. The R68 check skips a retired shard, so the end of the overlap is not a drop. Without that list, the emptied `signals` shard would stay listed with 0 records, and the R68 check would refuse the publish.
- **R68 for the new shards**: a new shard has no count in the last manifest, so its first publish is never a drop (`findDrops`). From the second publish on, each of the three has its own check. The thresholds (100 records and 10%) stay.
- **Order of the change for the owner**: the pipeline with the split runs first (it keeps `signals`), then the new app is built. The new engine reports the three new shards as missing until the pipeline publishes them.

### 5.8 The Atom changelog (phase 2)

- **File** **(my call)**: `changes.atom` next to `manifest.json`. Publish writes it to the local folder after the manifest, so `flare-pipeline serve` shows it too. In phase 3, the upload sends it after the manifest, with `Cache-Control: public, max-age=300`.
- **One entry** for each published seq that changed at least one record:
  - The title: "Feed <seq>: <n> records changed" and, when there are some, "<k> new KEV entries".
  - `updated`: the `generated` time of the manifest. `id`: a stable IRI that does not name the host, because the feed can move (section 5.2) **(builder for the form)**.
  - The content: for each shard with changes, its puts and deletes, counted from the entries of the delta of this seq. A shard that has a new snapshot and no delta at this seq (a new shard, or a restart) shows "new snapshot, <n> records". Then the IDs of the CVEs that entered the `kev` shard in this seq (new KEV, Apple or Google notes).
  - A relative link to `manifest.json`.
- **How many**: the last 100 entries (about 4 days of hourly runs). They are kept in a new table `changelog` in `pipeline.db`, so each run writes the file again from the table **(my call)**. Reason: a person or a tool that reads once a day sees every change of the last days. Cost if wrong: a reader that is away for longer misses entries; the manifest is still the truth.
- **Unsigned**: the Atom file has no signature and the engine never reads it. It is for people and tools only. The file says so in its `subtitle`: "For people. Flare apps read the signed manifest.json, not this file."

### 5.9 Upload order and atomicity (phase 3)

- **Order** **(my call)**: the snapshots and deltas first, then `manifest.json`, then `changes.atom`. A reader that gets the new manifest finds every file that it names. Reason: this is the order of the local publish, and the manifest is the only file that makes new data visible. Cost if wrong: none known.
- **What to upload** **(my call)**: a new table `uploaded_files` in `pipeline.db` holds each file in the bucket: `path`, `sha256`, `size`, `uploaded_at` and `unlisted_at` (empty while an uploaded manifest names it). The upload sends each file that the local manifest names and that the table does not hold. It never lists the bucket. Reason: a listing is a Class A operation and is slow for many files, and the table is exact because only this code writes the bucket. Cost if wrong: a file that someone deletes by hand in the dashboard is not uploaded again; `flare-pipeline upload --check` (section 5.13) finds it.
- **Crash safety** **(my call)**: a row goes into `uploaded_files` only after the PUT returns 200. A crash between the PUT and the row leaves a file that the next run sends again with the same bytes. The manifest goes up only after every file that it names has its row. A second table `upload_state` holds the seq, the SHA-256 and the time of the last manifest that went up. Cost if wrong: one extra PUT of a few files after a crash.
- **A failure halfway**: the old manifest stays in the bucket, and every file that it names stays too (section 5.10). Engines keep reading the old feed. The next run uploads the files that are missing and its own new manifest.
- **The local feed folder is the source of the upload** **(my call)**: the upload reads the files from `out_dir` after `Publish` has written them, and checks the SHA-256 of each file against the manifest before the PUT. Reason: the local folder is already crash safe and tested. Cost if wrong: a disk error between publish and upload stops the upload, which the next run repeats.

### 5.10 Deletion of old files in the bucket (phase 3)

- When a manifest goes up, the upload sets `unlisted_at` to the upload time for each row that this manifest does not name, and clears it for each row that it names again **(my call)**.
- A file is deleted from the bucket when its `unlisted_at` is older than the grace time, 48 h **(my call)**. Reason: the grace time must cover the longest time that a reader can still hold a manifest that names the file: the manifest cache time (300 s), the `stale-if-error` time (24 h, section 5.11) and the engine's longest sync (`syncTimeout`, 30 minutes, in `cmd/flare-engine/sync.go`), with a wide margin. Cost if wrong: a reader of a manifest older than 48 h gets a 404, and the shard is stale for that scan.
- **Interaction with the delta retention**: the retention (168 h) decides when a delta leaves the manifest; the grace time decides when its file leaves the bucket. The local folder keeps `removeUnlisted`. The upload never needs a file that the local folder deleted, because it uploads only the files that the newest local manifest names.
- The delete runs after the manifest upload, as the last step. A failed delete leaves the row, and the next run tries again; it does not fail the upload **(my call)**.

### 5.11 Cache headers, immutable paths and the bucket checks (phase 3)

The upload sets these headers on every PUT **(my call)**:

| File | `Cache-Control` | `Content-Type` |
|---|---|---|
| `manifest.json` | `public, max-age=300, stale-if-error=86400` | `application/json` |
| `changes.atom` | `public, max-age=300` | `application/atom+xml` |
| `shards/**/snapshot-*.jsonl.zst`, `shards/**/delta-*.jsonl.zst` | `public, max-age=31536000, immutable` | `application/zstd` |

- **300 s for the manifest**. Reason: the pipeline publishes once an hour, so a new feed reaches every app at most 5 minutes late. Cost if wrong: a shorter time costs more R2 reads; a longer time delays a KEV entry.
- **`stale-if-error=86400`** lets the CDN serve the last manifest for one day when R2 fails. No `stale-while-revalidate`: it would let an app get an older manifest after a newer one, for no gain at one publish an hour.
- **No path is reused with other bytes**. A snapshot name has the seq of its data, and a delta name has its range. Two cases can still repeat a name with other bytes: a `pipeline.db` restored from an older copy (`snapshotAt` in `publish.go` names this case), and a new `pipeline.db` on a new Mac, which starts again at seq 1. Both are fixed in the upload **(my call)**:
  - Before the first PUT of a run, the upload reads `manifest.json` from the bucket through the S3 API (one GET, never the CDN), without the signature check, as `publish.FeedSeq` does locally. If its seq is greater than the local seq, or equal with other bytes, the upload refuses with `ErrBucketAhead`.
  - Before the PUT of a snapshot or delta, a HEAD compares the stored `x-amz-meta-sha256`. Other bytes refuse the upload with `ErrPathReused`; the same bytes only add the row.
  - A new store whose upload is on starts its first seq after the seq of the bucket's manifest. A store that already has runs and is behind the bucket is refused before the sources, as the "this run would be seq N" check does today.
  - Reason: an immutable cache keeps a wrong file for a year. Cost if wrong: one HEAD for each new file, a few dozen an hour.
- **The R68 drop check against the bucket** **(my call)**: the upload also runs `findDrops` with the counts of the bucket's manifest, and refuses with exit code 4 unless `--accept-drops`. Reason: the local check sees nothing when the local folder has no manifest (a new Mac). Cost if wrong: the same as R68 today.
- **An older manifest from the CDN** **(my call; this changes an approved rule)**: with a cache, two requests can reach two caches, and the second can hold the manifest before the last one for up to 300 s (or one day with `stale-if-error`). From phase 3 on, a manifest signed by the same feed whose seq is lower than the stored seq is "not newer": the engine applies nothing, keeps the stored data, envelope and validators, and the scan goes on with an error line ("The feed host served an older feed (seq X); Flare kept the data of seq Y."). Reason: a normal cache delay must not fail the scan of every app after each publish. Cost if wrong: a real rollback of the feed is not loud; the data goes stale, and the Health tab says so after the expiry. **This changes the approved rule of the engine design, section 8, rule 7, and of `docs/DECISIONS.md` section 5** ("Refuse a feed whose seq goes backward. Reset the local state when that occurs."). Phase 1 keeps the rule as it is.

### 5.12 The Go S3 client (phase 3)

**Recommendation: a small SigV4 signer of our own, in a new package `internal/upload`** **(my call)**. It needs four calls: PutObject, HeadObject, GetObject and DeleteObject. No multipart: the largest file is 6.8 MB.

| Choice | For | Against |
|---|---|---|
| AWS SDK for Go v2 | Complete and well tested | Many modules for four calls. Recent versions add default checksums that R2 has had trouble with, so it needs extra settings (estimate from public reports). |
| minio-go v7 | Works with R2, one module | Several new modules in `go.mod` for four calls. |
| Own signer | No new module. The `x-amz-content-sha256` header is the SHA-256 of the body, which the manifest already lists. It uses `internal/fetch` for the byte count of R308, the timeouts and the `flare-pipeline` User-Agent. | A signing bug is ours. |

- **Tests**: the signer is checked against the GET Object example of the AWS SigV4 documentation, copied into `internal/upload/testdata/`. The upload logic is tested against a fake S3 server in `httptest`.
- **Live proof**: the first upload to R2 proves that R2 accepts the signature. A signing bug shows as a 403 on the first PUT; it never makes a wrong file.
- Cost if wrong: a few days to switch to minio-go, behind the same small interface.

### 5.13 Credentials, configuration and the upload in the run (phase 3)

- **Token** **(owner, setup)**: an R2 API token with "Object Read & Write" on the one bucket, as an access key ID and a secret access key.
- **Where the job reads it** **(my call)**: a file named in `pipeline.yaml` (`upload.credentials_file`, by default `~/Library/Application Support/flare-pipeline/r2.credentials`), with mode 600. The pipeline refuses a file with a wider mode. Reason: this is how `feed.key` is kept, and it works in a launchd job with no prompt; the keychain through `security` would ask again after each rebuild, and a launchd job cannot answer. Cost if wrong: a process of the owner's user can read it, as it can read `feed.key`.
- **Never in `pipeline.yaml`, never in a log**: the config holds only the path. A test checks that the log of an upload holds neither value.
- **New keys in `pipeline.yaml`**: an `upload` block with `enabled` (false by default), `account_id`, `bucket`, `endpoint` (empty means `https://<account_id>.r2.cloudflarestorage.com`; tests point it at the fake), `public_url`, `credentials_file` and `delete_grace` (48 h); and `legacy_signals` (phase 2).
- **Place in the run** **(my call)**: sources, publish, upload, compaction. The upload runs after a publish with `ErrCleanup`, and never after a refused or failed publish.
- **Run history**: `runs` gets `upload_ms`, `upload_files`, `upload_bytes`, `upload_deleted` and `upload_error`.
- **Result and exit code** **(my call)**: a new result `not_uploaded` and a new exit code 5: "the feed was published in the local folder, but the upload failed". It wins over exit 2. Reason: R299 says that the history follows the exit code, and a stuck public feed must show in the launchd log. Cost if wrong: a run with a failed source and a failed upload shows only as 5.
- **Retry**: the next run uploads all that is missing.
- **`flare-pipeline upload`** **(my call)**: a new subcommand that takes the run lock and uploads the current local feed without a run. With `--check`, it sends a HEAD for each file that the bucket's manifest names and reports what is missing.

### 5.14 Cost estimate (phase 3)

All numbers here are estimates. The R2 prices are the public prices known in 2025; check them during the setup. R2: 10 GB-month of storage, 1 million Class A operations and 10 million Class B operations free each month; then $0.015 per GB-month, $4.50 per million Class A and $0.36 per million Class B. Egress from R2 is free. The CDN on the free plan does not bill bandwidth or requests.

| | 1,000 apps | 10,000 apps |
|---|---|---|
| Manifest requests to the CDN (hourly, mostly 304) | 0.73 million a month | 7.3 million a month |
| Shard file requests to the CDN (about 5 new deltas an hour for each app) | 3.6 million a month | 36 million a month |
| R2 Class B reads (cache misses; about 100 caches and 10 new files an hour) | 1 to 2 million a month | 1 to 2 million a month |
| R2 Class A writes (about 20 PUTs a run, 720 runs a month) | about 15,000 a month | about 15,000 a month |
| Storage (41 MB now; with 168 h of deltas and the 48 h grace) | below 1 GB | below 1 GB |
| Bytes out of the CDN (a first sync of about 15 MB for each app, then about 100 KB an hour) | about 90 GB a month | about 900 GB a month |
| Cost | $0 a month | $0 a month |

- The R2 reads scale with the number of caches and of new files, not with the number of apps.
- The custom domain needs a domain in a Cloudflare zone: about $10 a year if the owner has none.
- The CDN caches by file extension by default, and `.json`, `.atom` and `.zst` are not all in that list. A Cache Rule makes every path of the feed host "eligible for cache" and respects the origin `Cache-Control`. Without it, every request reaches R2: at 10,000 apps about 44 million Class B operations a month, about $12 a month.

### 5.15 Privacy and the convention `inventory-stays-on-the-mac` (phases 1 and 3)

- **The engine sentence** says "The engine sends requests only to the configured feed URL and never sends what it found on the Mac." The URL of the build and a `--feed` URL are configured. A URL that a signed `moved_to` names is not configured by the person: the publisher names it. So with `moved_to` (phase 1), the sentence becomes false. Proposed text **(my call; the owner approves it before it is written)**: "The engine sends requests only to the feed URL of its build or of `--feed`, or to the address that a manifest signed by a trusted key moves the feed to, and never sends what it found on the Mac." The rest stays true: the engine sends only GET requests for the manifest and the shard files, with no query, no cookie and no body; the conditional headers hold only what the host gave; redirects stay refused.
- **What the owner accepted (owner)**: the CDN logs show which shard files an IP address downloads. Flare has no accounts, so this is not tied to a person.
- **The pipeline sentence (phase 3)** says "The pipeline sends requests only to the source URLs in its configuration". The upload sends requests to the R2 endpoint, which is not a source. Proposed text: "The pipeline sends requests only to the source URLs and the upload endpoint in its configuration, with nothing about the Mac; it uploads only the feed files."
- **Source licenses (phase 3)**: the main design, section 10, says "Before the pipeline publishes data to external infrastructure, examine the license of each source." That check is not done.

## 6. Changes per package

| Phase | Package or file | Change |
|---|---|---|
| 1 | `internal/feed/` | `Manifest` gets `expires`, `next_key` and `moved_to` (all `omitempty`). |
| 1 | `internal/config/`, `pipeline.example.yaml` | `manifest_valid_for`, `next_key`, `moved_to`, and their checks. |
| 1 | `internal/publish/`, `internal/pipeline/` | Publish sets the three fields from the config. |
| 1 | `internal/feedtrust/` (new) | The embedded `trust.json`, the build URL variable and the development fallback. |
| 1 | `internal/edb/` | `feed_meta` keys: `manifest_env`, `manifest_etag`, `manifest_last_modified`, `manifest_url`, `accepted_key` with its announcer, `feed_checked`, `feed_expires`, `feed_url`, `moved_from`. |
| 1 | `internal/feedsync/` | `GetManifest` with the validators and 304; a set of trusted keys and `next_key`; the stored `expires` and `feed_checked`; `moved_to`. |
| 1 | `internal/engine/`, `internal/finding/` | `DefaultOptions` from `feedtrust`; the URL order of section 5.1; the output fields `feed_expires`, `feed_checked` and `feed_source`. |
| 1 | `cmd/flare-engine/` | `--pubkey` replaces the embedded keys; the defaults come from `feedtrust`; the line that names a move with `--feed`. |
| 1 | `scripts/build-app.sh`, `.gitignore` | `FLARE_FEED_URL` or `feed-url.local`; `--notarize` needs an `https://` URL. |
| 1 | `app/Sources/FlareKit/` | The model fields, the `feedExpired` and `feedNotRead` causes and the feed line in `Present/Health.swift`; the fixture. |
| 1 | `AGENTS.md`, `deploy/README.md`, `docs/QA.md`, `docs/DECISIONS.md`, `docs/diagrams/` | The new rows and steps; `docs/DECISIONS.md` section 2 step 6 and section 5 ("Ed25519 key in `feed.key.pub`"). |
| 1 | `docs/conventions/inventory-stays-on-the-mac.md` | Only after the owner approves the engine text of section 5.15. |
| 2 | `internal/feed/`, `internal/source/signals/`, `internal/publish/`, `internal/store/`, `internal/feedsync/`, `internal/edb/`, `internal/engine/` | The signals split with `legacy_signals` and the retired shards; `changes.atom` and its table. |
| 3 | `internal/upload/` (new), `internal/store/`, `internal/pipeline/`, `internal/config/`, `cmd/flare-pipeline/` | The upload, its tables and run fields, exit code 5, `flare-pipeline upload`; the bucket checks; the new store seq. |
| 3 | `internal/feedsync/`, `internal/engine/` | "An older seq is not newer". |
| 3 | `internal/feedtrust/trust.json` | The CDN URL. |

## 7. Tests

No test uses the network. The host side is an `httptest` server that answers with ETags, `Last-Modified` and 304; the S3 side of phase 3 is a fake S3 server in `httptest`.

Phase 1:

- **Signed fields** (5.1 to 5.3): `expires`, `next_key` and `moved_to` are inside the signature (a changed field fails the verify); a manifest without them verifies and syncs; the bytes of a signed manifest with the fields are a golden fixture.
- **Keys** (5.1): one table test, a row for each case: a manifest signed by an embedded key; by the accepted key; by an unknown key (refused); `next_key` announced and stored; a manifest signed by the next key accepted with no reset; a `next_key` with `--pubkey` not stored; a stored key dropped when the build embeds neither it nor its announcer, and kept when the build embeds either. A lower seq still gives `ErrSeqBackward`.
- **Build URL** (5.1): the order `--feed`, stored move, build URL, `trust.json`, fallback; the fallback is a `file://` URL of the home folder; a build with no key refuses to sync without `--pubkey`.
- **No read from the pipeline folder** (5.1): a scan with a home folder that has no `flare-pipeline/feed.key.pub` and a feed elsewhere syncs with the embedded test key.
- **Move** (5.2): one table test, a row for each case: a move followed and stored in the same run; the new host down (nothing stored, old data synced, error line); the new host with a lower seq or another key (not stored); a second move in the new host's manifest not followed in the same run; a loop refused; `https` to `http` refused; `http` to `http` from an `http` feed allowed; `file://` and a path refused; a bad URL refused; `--feed` neither follows nor stores; `sync --reset` clears the move; an HTTP redirect still refused.
- **Conditional requests** (5.4): an ETag gives `If-None-Match`; a `Last-Modified` alone gives `If-Modified-Since`; a 304 reuses the stored envelope and still applies a newly needed shard; a 200 with a bad signature keeps the stored envelope and validators; a weak ETag goes back as it came; the validators of another URL are not sent; `feed_checked` moves on a 304 and not with `--no-sync`.
- **Config** (5.2, 5.3): `moved_to` with a query or no host is refused; `manifest_valid_for` sets `expires`.
- **App** (5.3, 5.5): the `dataCauses` table test gets rows for `feedExpired`, `feedNotRead` and an output without the new fields; the feed line for a host and for `folder`.

Phase 2: the round trip test (`internal/pipeline/roundtrip_test.go`) carries KEV, Apple, Google, EPSS and severity data through the three shards into the engine's joined signal; a retired shard leaves the manifest without an R68 refusal; the frozen test feed in `testdata/golden/feed` is made again with the three shards; the Atom file is valid, keeps at most 100 entries and counts the puts and deletes of the delta.

Phase 3: upload order and crash; a second upload sends no PUT; the deletion after 48 h (an injected clock); `ErrBucketAhead`, `ErrPathReused` and the bucket drop check; the cache headers; the signer against the AWS example; no secret in a log, and a credentials file with mode 644 refused; exit code 5 and `not_uploaded`; the older manifest that is not newer.

## 8. Live steps for the owner

### 8.1 Phase 1

The steps go into `docs/QA.md` with the phase 1 build. They need no Cloudflare account.

1. Build with `scripts/build-app.sh` and no `FLARE_FEED_URL`. The script says that it uses the development fallback. Scan: the Health tab says "Feed: a folder on this Mac".
2. Move `feed.key.pub` away for one scan and back: the scan still works, because the key comes from the build.
3. In a terminal, run `flare-pipeline serve`. Build with `FLARE_FEED_URL=http://127.0.0.1:8787/`. Scan twice: the Health tab says "Feed: 127.0.0.1:8787", and the output's `feed_checked` moves on each scan.
4. Move test: serve the same folder a second time on another port, set `moved_to` to that address in your pipeline config, run `make feed`, and scan: the Health tab names the new port. Remove `moved_to`, run `make feed`, run `flare-engine sync --reset` with the app's engine, and scan: the Health tab names the first port again.

### 8.2 Phase 3

These need the owner's Cloudflare account. No step here is done by an agent.

1. **Domain**: choose the feed host (for example `feed.<your domain>`) on a domain that is a zone in your Cloudflare account.
2. **Bucket and domain** (Wrangler, one time):

   ```sh
   npx wrangler login
   npx wrangler r2 bucket create flare-feed
   npx wrangler r2 bucket domain add flare-feed --domain feed.<your domain> --zone-id <zone id>
   ```

   Leave the `r2.dev` public URL off.
3. **Cache Rule** (dashboard, zone of the domain, Caching, Cache Rules): when the host is `feed.<your domain>`, set "Eligible for cache" and keep the origin `Cache-Control`.
4. **Token** (dashboard, R2, Manage API tokens): "Object Read & Write", only the bucket `flare-feed`. Write the two values into the credentials file with mode 600:

   ```sh
   cd ~/Library/Application\ Support/flare-pipeline
   (umask 077; printf 'access_key_id=%s\nsecret_access_key=%s\n' '<id>' '<secret>' > r2.credentials)
   ```

5. **Config**: in `pipeline.yaml` (and `pipeline.local.yaml`), set `upload.enabled: true`, `account_id`, `bucket` and `public_url`.
6. **First upload**: `bin/flare-pipeline upload --config <your config>`, then `bin/flare-pipeline upload --check --config <your config>`.
7. **Check with curl**:

   ```sh
   curl -sI https://feed.<your domain>/manifest.json
   # 200, cache-control: public, max-age=300, ..., an etag, cf-cache-status
   curl -s -o /dev/null -w '%{http_code}\n' -H 'If-None-Match: <etag from above>' https://feed.<your domain>/manifest.json
   # 304
   curl -sI https://feed.<your domain>/shards/mapping/<a snapshot name from the manifest>
   # cache-control: public, max-age=31536000, immutable; a second call shows cf-cache-status: HIT
   ```

8. **Engine check with a temporary data folder** (never the real engine database):

   ```sh
   bin/flare-engine sync --feed https://feed.<your domain>/ --data "$(mktemp -d)"
   ```

9. **Embed**: put the feed URL in `internal/feedtrust/trust.json`, commit, and build the app. An app of phase 1 that uses the local folder can move to the CDN with one `moved_to` in the local feed.

## 9. Anti-goals

- No accounts, no tokens in the app, and no request from the engine that carries anything about the Mac.
- No server code: no Worker, no function, no database at the edge. The feed stays static files.
- The engine never trusts the host: every byte is checked against the signed manifest. Only a signature moves the feed; a redirect never does.
- The engine never reads a key or a setting from the pipeline's folder at run time.
- No listing of the bucket in the hourly run (phase 3).
- The upload never overwrites a path with other bytes, and never deletes a file that a recent manifest names (phase 3).
- No RSS or Atom for the data. The Atom file is a changelog for people.

## 10. Open questions for the owner

Phase 1 needs these:

1. **Which key does the build embed?** `docs/DECISIONS.md` section 2 says that the second Mac made its own feed key on 2026-11-04. A build trusts only the keys in `trust.json`, so an app built on one Mac cannot read the local feed of the other. Recommendation: embed the public keys of both Macs in phase 1 (the list allows it), and choose one pipeline Mac before phase 3 drops the other key. Or say which Mac is the pipeline Mac now.
2. **The engine sentence of `inventory-stays-on-the-mac`** (section 5.15). With `moved_to`, the engine can send requests to an address that the signed feed names. Do you approve the proposed text?

These wait for their phase:

3. **Source licenses** (phase 3). Who checks the license of each source before the feed goes public, and must it be done before the first public upload? Recommendation: yes, before a build that other people use carries the feed URL.
4. **An older feed from the CDN** (phase 3, section 5.11). Do you accept the change to the approved rule "Refuse a feed whose seq goes backward. Reset the local state when that occurs."?
5. **The pipeline sentence of `inventory-stays-on-the-mac`** (phase 3, section 5.15). Do you approve the proposed text?
6. **Feed host** (phase 3): which domain and host name?
