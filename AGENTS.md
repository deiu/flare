# Flare: agent guide

A guide for AI-assisted work on this repo, whatever harness reads it. Flare
tells a developer on macOS which known vulnerabilities affect the tools on
their Mac, the dependencies in their code and their Docker images, how urgent
each one is, and what to do. It has three parts: a Go pipeline that collects
the sources and publishes a signed feed (built), a Go engine that syncs the
feed, scans the Mac and matches on the Mac (built; live QA pending), and a Swift menu bar app
(stages 1, 3 and 4 built, waiting for the owner's live check; in `app/`). Everything runs on the owner's Mac for now.

## How instructions are organized

- `README.md`: the getting started guide for people: how to publish the
  feed (one run, the launchd job, `serve`), build and install the app, and
  set up agent access. Keep it true when a command or a step changes.
- This file: the repo map, landmines, verification and working agreements.
- `docs/conventions/`: the code conventions, one rule per file (`name`,
  `subject`, `requirement`, `purpose`). Read the ones whose subject your change
  touches; the review pass checks every diff against them ("Conventions"
  below).
- `docs/DECISIONS.md`: where the work is, the owner decisions, the decisions
  that wait for the owner, and how to continue on another Mac. Read it right
  after this file in a new session.
- `docs/superpowers/specs/`: the approved designs (main design, then the
  engine and test harness design). `docs/superpowers/plans/`: the plans.
  `docs/superpowers/rulings.md`: every ruling made during a build, with its
  reason and its cost if wrong. `docs/superpowers/reports/`: live run
  numbers. These are dated records; do not rewrite them to match later code.
- `deploy/README.md`: how the owner installs the pipeline as a launchd job.
  `deploy/docker/README.md`: how the owner runs it with Docker instead.
- `docs/diagrams/`: architecture diagrams as HTML pages (`overview.html`,
  `pipeline.html`, `engine.html`, `harness.html`). Open them in a browser.
  Update one when its part of the system changes.
- `docs/design/ui/README.md`: the UI design talk for the app: the chosen
  direction, the boards and their renders.
- `docs/QA.md`: the live QA plans (the engine, Task 23, the app stage 1
  check in section 4b, the app stages 3 and 4 check in section 4c, the
  feed decoupling check in section 4d, the Docker feed service check in
  section 4e, the feed hosting phases 2 and 3 check in section 4f,
  parts A and B, and the agent dry run fixes check in section 4g), the
  owner's "please verify" lists
  and the decisions that wait for the owner.

## Repo map

| Path | What |
|---|---|
| `cmd/flare-pipeline/` | Pipeline CLI: `run` (`--accept-drops` accepts a refused shard drop, R68; the summary has the duration, bytes and requests of each source, the `upload` line after `manifest seq=` when the upload ran, and a total line; exit code 5 is a published feed whose upload failed and wins over 2, R392), `runs` (the run history of `pipeline.db`: `--limit`, `--sources`; read-only, no lock, never makes the file; a run that uploaded shows `upload_files=`, `upload_bytes=` and `upload_deleted=`, and `--sources` its `upload error:`), `upload` (uploads the current local feed with no run: takes the run lock, exit 3 while a run holds it, records no run; `--accept-drops`, `--timeout` (default 1h); exit 0, 1 (also a stop and a local feed that is missing or does not match), 4 or 5; `--check` only reads the bucket's manifest and sends a HEAD for each file it names, exit 1 when one is missing, holds other bytes or the bucket cannot be read, and prints the `curl` lines for `public_url` without requesting it, R393), `serve`, `keygen`, `mapping-candidates` |
| `internal/feed/` | The feed format shared by the pipeline and the engine: records, shards (the engine reads the shards `kev`, `epss` and `severity`; the pipeline keeps `signals` only for apps of an older build, while `legacy_signals` is true; `SignalPart` and `MergeSignalPart` in `signalparts.go` are the one rule of which field of a `Signal` goes into which of them, R381), the summary cut (`CutSummary` in `summary.go`, which every converter calls: a text longer than 200 runes is cut at the last white space at or before rune 200 and ends with `…`, R428), zstd codec, signed manifest (its signed body also holds `expires`, `next_key` and `moved_to`; `VerifyManifestWith` checks a set of keys and says which one signed) |
| `internal/store/` | Pipeline SQLite state: records, change log, CVE facts, publish state, `DropShard` (deletes the rows of a retired shard with no change log), the changelog (`changelog`: the newest 100 published seqs that changed a record; `kev_entered`: the CVEs that got a row in the `kev` shard in a run, R384) and the run history (`runs` and `run_sources`: times, result, seq, and per source the duration, downloads and rate limit waits; 90 days; `ReadRuns` reads it read-only; each run also has the upload fields `upload_ms`, `upload_files`, `upload_bytes`, `upload_deleted` and `upload_error`, which an older database reads as zero, and the result `not_uploaded`), the upload state (`uploaded_files`: what the bucket holds, with `unlisted_at` for the delete grace time; `upload_state`: the last manifest, changelog and `NOTICE.md` that went up, R390 and R420; an older database gets the `notice_sha256` column at open) and `StartAfter` (a new store starts its first seq after the bucket's seq, and a store that has used a seq refuses it, R392) |
| `internal/source/` | One package per source (`osv`, `cvelist`, `homebrew`, `nodejs`, `sofa`, `kev`, `epss`, `nvd`, `eol`, `chromerel`, `signals`, `mappingsrc`; `signals` writes the shards `kev`, `epss` and `severity` from the CVE facts, and the old `signals` shard while `legacy_signals` of `pipeline.yaml` is true (the default; false retires it through `publish.Fields.Retired`, R383), and the `kev` source writes only CVE facts; `cvelist` keeps a converter version in its state and converts every record again when the version differs from the code, as for a mapping change (R427), and a version word with no digit, such as Microsoft's `lessThan: "publication"`, gives no range (R426)), plus `gitsync` for the two Git sources |
| `internal/publish/` | Snapshots, deltas, retention, the signed manifest (`Fields` sets its `expires`, `next_key` and `moved_to`, from the `manifest_valid_for`, `next_key` and `moved_to` keys of `pipeline.yaml`, R315), the shard drop check (exit code 4, R68) and retired shards (`Fields.Retired`: left out of the manifest and of the drop check, their store rows dropped with `DropShard` after the manifest, their files and empty folder removed, R383) and `changes.atom`, an unsigned Atom changelog of the last 100 publishes that changed a record, written after the manifest from the `changelog` table (its ids come from a hash of the signing key and never name a host; a failure is `ErrChangelog` and does not fail the publish, R385), and `NOTICE.md`, the unsigned notice of the source licenses (`NOTICE.md` in the package, embedded with `go:embed`; each source has a `### ` heading, which `notice_test.go` compares with the names of the app's `DataSources.swift`), written after the changelog (a failure is `ErrNotice` and does not fail the publish, R420); `ParseManifest` reads a manifest envelope with no signature check (the bucket upload uses it) and `FindDrops` is the drop check with a list of retired shards (R68, R383) |
| `internal/upload/` | The upload of the published feed to an S3 compatible bucket (feed hosting design 5.9 to 5.13): `sigv4.go` signs a request with AWS Signature Version 4 in path style, with our own code and no new module, checked against three vectors of the AWS test suite in `internal/upload/testdata/aws-sigv4/` (R388); `client.go` is the S3 client of one bucket (`Put` with `x-amz-meta-sha256`, `Head` with size, that value and the unquoted ETag, `Get` of at most 8 MiB, `Delete` that takes a 404; region `auto`, signed once per call; an error names the method, the key and the status, never a header); `credentials.go` loads the key file (`LoadCredentials` refuses a mode with a group or other bit and never puts a value of the file in an error); the fake S3 server of the tests is `fakes3_test.go`; `upload.go` has `Upload`, the local feed to the bucket. The order is the safety: it verifies the local manifest (`ErrLocalFeed`; the size and SHA-256 of each file to send are checked on disk before the first PUT, and a path that is not plain and relative is refused), reads the manifest of the bucket through the S3 API and refuses a higher seq or other bytes at the same seq (`ErrBucketAhead`; a manifest that does not parse is a plain error), runs the R68 check against that manifest (`publish.DropError`, `AcceptDrops`, `Retired`), refuses a file whose row or object has other bytes (`ErrPathReused`; an object with no `x-amz-meta-sha256` is the same file only when its ETag is the MD5 of the bytes, so a multipart ETag is refused), then sends the shard files that `uploaded_files` lacks (4 at a time, each after a HEAD; a row is trusted only when the manifest in the bucket is the last one that this store put there or the local one, so a new or emptied bucket gets every listed file and the changelog, and a row with an unlisted time gets a HEAD too), then `manifest.json`, then `changes.atom` and `NOTICE.md`, each only when its SHA-256 differs from `upload_state` or the bucket is not trusted (`ErrChangelogUpload` or `ErrNoticeUpload` when one fails: returned after the cleanup, for the caller to treat as R385 treats `ErrChangelog`, R420), and last marks the unlisted files and deletes those unlisted for more than `delete_grace`, only after the manifest of the run is in the bucket (R2 answers 404 for a missing bucket too); a failed DELETE keeps its row and fails nothing. `BucketSeq` reads the seq of the bucket; `check.go` has `Check`, the HEAD of each file that the bucket's manifest names (the missing ones, those whose `x-amz-meta-sha256` differs from the manifest, the count with no `x-amz-meta-sha256`, and a snapshot for the curl line), for `flare-pipeline upload --check` |
| `internal/pipeline/` | Run order (sources, publish, upload, compaction), error handling, the run report. With `upload.enabled` the run loads the credentials file before any download, reads the bucket's seq before `BeginRun` (a new store with no feed folder starts after it with `StartAfter`; a store behind it stops with `upload.ErrBucketAhead`; an unreadable bucket is a warning for a store with runs, and stops a new store with `ErrBucketUnreadable`), and uploads after a publish that worked (also with `ErrCleanup`, `ErrChangelog` or `ErrNotice`), never after a refused or failed one. An upload error sets `Report.UploadErr` and the result `not_uploaded`, and the compaction still runs; a refused upload (bucket drop check) sets `Report.Drops` and the result `refused`; a failed `changes.atom` or `NOTICE.md` upload is only a warning (R385, R420). With it off the run builds no S3 client and sends no upload request. A stop or deadline during the upload returns an error before the compaction (result `stopped`, exit 1); `Report.UploadRan` says that the upload step ran; `NewUploadClient` and `UploadOptions` build the client and the options for the run and for `flare-pipeline upload` |
| `internal/mapping/`, `mapping/products.yaml`, `mapping/embed.go` | The product mapping that connects Mac apps and runtimes to CVE records; `mapping/embed.go` builds the file into the binary |
| `internal/osvjson/`, `internal/severity/`, `internal/actions/` | OSV parsing, CVSS to severity, fix action rules |
| `internal/fetch/`, `internal/lock/`, `internal/config/` | HTTP with limits (`Get` follows redirects for the sources; `Send` sends any method with a body for the upload, retries like `Get` and never follows a redirect, R387, and returns the response headers; the client counts requests, body bytes and rate limit waits: `Metrics`), the single-run lock, `pipeline.yaml` (its `upload` block, off by default and checked only when on, holds the R2 bucket, the endpoint and the path of the credentials file, never a key, R389) |
| `cmd/flare-engine/` | Engine CLI (`--feed` and `--pubkey` of `sync`, `scan` and `mcp` are overrides for tests and development; with them empty the engine uses the address and the keys of the build, R310 to R312, and with no key in the build it exits 1 and says to use `--pubkey`; a signed move of the feed that `sync` or `scan` stored goes before the address of the build, `--feed` neither follows nor stores a move, and `sync --reset` also clears a stored move, R314; a manifest of the same feed with a lower seq is "not newer": `sync` prints the note and exits 0, and `--reset` is for a key that the feed does not accept, or to undo a move, R394): `sync`, `scan`, `last` (prints the saved output of the last scan without a scan, read-only and without the lock, for the app at launch; exit code 6 when no scan has finished), `mark`, `tomorrow` (puts one thing aside until a time, or `--clear`s it; no MCP tool), `summary` (the daily summary of the last saved scan, with the `banner` that the app shows; `--record` records a due one), `agent` (`enable`, `disable`, `setup`), `folders` (`set`, `show`), `settings` (prints the agent access, the time it was turned on and the code folders as JSON for the app, read-only and without the lock; with no database it prints the defaults and makes no file), `mcp`, and `gocall` (the child process of the Go call check, not for people); `mark`, `tomorrow`, `agent enable` and `folders set` need a typed `yes` in a terminal (`tomorrow --app` skips it, for the Flare app only; `agent enable --app` and `folders set --app -- <folder> …` skip it only when the parent process is the `Flare` binary next to the engine and, checked as a running process, carries the app's identifier and is signed by the team that the engine's own signature proves, else they exit 5, so an ad hoc build such as `bin/flare-engine` refuses them, R189; with `--app` each argument is one folder, never split at commas, and no folder clears the list, R190); `scan` records notifications as sent only with `--notify` (ruling R39), and `summary` only with `--record`; the app runs both, and only when macOS allows Flare's notifications with a style other than None (R180) |
| `internal/engine/` | The engine: options (`FeedLocation` and `FeedTrust` pick the feed address and the keys: `--feed` (fixed: no move is followed), else the address that a signed `moved_to` stored, else the build's URL, else the development fallback; a move that the feed names and Flare refuses or cannot read is a line of the output `errors`, and the `--feed` line is `Stats.FeedInfo`, printed by `scan --format text` and `sync`, R347 to R349; `--pubkey` is one exact key, else the keys of the build; the engine reads no file of `flare-pipeline/` except the fallback feed folder; a scan whose sync was "not newer" scans and covers as after a 304, and the note is a line of `errors` (R394); the output has `feed_expires`, `feed_checked` and `feed_source`, which is a host or `folder`, never a path, R317), resource limits and `Run` (one scan: areas, sync, exposure from open ports and internet content, match, the Go call check, findings (a malicious npm package gets the "not installed" steps instead of "Rotate the secrets" when its `node_modules` folder does not exist, looked at on every scan, R177), marks, things and done things (a thing that leaves while the stored things come from other rules gets no done row, R471), the "Tomorrow" marks (a mark follows its thing to a new ID when each finding of the new thing was in the old one, R474), notifications, output), and the daily summary with the words of its banner (R185); it reads again only changed inputs and matches again only changed components; the `mac` (apps, Homebrew, runtimes, extensions, macOS and Safari), `code` (lock files) and `docker` (images, Dockerfiles) areas have scanners |
| `internal/edb/` | The engine database in SQLite: feed data (records stored zstd-compressed; a package or distro shard that no scan needed for 30 days and that no stored input needs is dropped (R294)), the stored findings, the things of the last scan, the done things and the "Tomorrow" marks (schema v6: the `signal_parts` table holds one row per CVE and signal shard, `Signals` joins them with `feed.MergeSignalPart`, and the v6 upgrade drops the old `signals` table and the state row of the `signals` shard, so marks stay and no `sync --reset` is needed, R386; a done row goes 7 days after it is done, and a Tomorrow row 7 days after its end once its thing has no row; `SaveThings` also writes `things_rules` in `cache_meta`, the cache version of the rules that made the stored things, which `ThingsRules` reads (R471), and copies a Tomorrow mark to a new thing ID (R474)), the marks and reviews, the notified findings with their channel (`alert`, `summary`, `reminder` or `first`), the alert state (first scan, last summary, last complete scan, blind state), the inputs, matches and Go call results that the next scan reuses, the settings (agent access, folders), the last scan output, and the feed state in `feed_meta` that one `ResetFeed` clears (the verified manifest with its validators and URL, the accepted key with its announcer, `feed_checked`, `feed_expires`, the stored move and the addresses that it left; `feedmeta.go`) |
| `internal/agent/` | Agent access (engine design 12): the MCP server on stdio with the thirteen `flare_*` tools (`flare_things` gives each thing in a small form, a closed list of fields with `finding_count` and, for a repo, `plan_steps` and `first_command`, filters by `when`, `place` and `kind`, and gives the done things and the progress counts on every page; `flare_thing` gives one thing with its first 25 actions and its findings, most urgent first; `flare_findings` gives up to 50 findings by key; the brief form of a finding has `fix_unknown` when the data cannot say whether a fix exists, so that an empty `fix_version` is not read as no fix (R450); `flare_finding` gives one, and `flare_repo_plan` the fix plan of a repo, 5 plan folders a page, at most 20 (R468); `flare_actions` filters by `thing_id` and `tier` and names the thing and the three most urgent findings of each action; `flare_not_checked` gives groups by reason and kind, or the inputs of one reason; a notification gives the record ID in `vuln_id`, and the stored notify ID in `group` when it differs; the list tools give pages of 25, at most 100, R444; a cursor holds the tool, a hash of its filters, a stamp of the list and an offset: the stamp is the scan time, and for `flare_notifications` a hash of the ordered rows, because a summary with `--record` changes that table without a scan (R466); a cursor of another tool or other filters is the error `bad_request` (R467), and a cursor of a changed list is `stale_cursor`; each tool declares a loose output schema (only the top-level fields are typed) and gives its answer also as `structuredContent`, never on an error, R476; every default answer stays under 100 KB in the size test (a scan of 301 things and 18250 findings), and one plan folder with more than about 900 vulnerable packages can still go over it, R468; none can use "Tomorrow"), the privacy note on every result, the errors and `complete` flag of the saved scan on every read result, the settings, the typed terminal confirmation for commands that act for the owner, the check that the Flare app started the engine (`app.go`: the parent's path from `kern.procargs2`, then `/usr/bin/codesign`, local only, for the engine's team, checked against the engine's own signature, and for the identifier and team of the running parent process), and the config lines for Claude Code, Cursor and Codex |
| `internal/feedsync/` | Engine sync: downloads the feed from a folder or URL, verifies the signature with a `Trust` (the keys of the build, plus the one key that a signed `next_key` announced and the build still vouches for, unless `Exact` for `--pubkey`; the feed identity is the hash of the signing key, R313), sizes and hashes, asks for the manifest with `If-None-Match` or `If-Modified-Since` (a 304 plans from the stored envelope, R316), a manifest of the same feed with a lower seq is "not newer" (`Result.NotNewer`: nothing applied, stored or followed, the needed shards and `feed_checked` still move, one note, and a needed shard that the database lacks is stale, R394; another key is still `ErrSeqBackward`, and a move target with a lower seq is `ErrMoveTargetOlder`), `SyncFeed` follows one signed `moved_to` (checked, read and verified at the new address first, stored only then, never for a redirect, R314), applies the needed shards to `edb` and stores the verified manifest with its validators, the signed `expires` and the check time |
| `internal/feedtrust/` | What a build trusts about the feed: the public keys in the committed `trust.json` (embedded with `go:embed`, so that the engine needs no key file), and the feed URL (the `-ldflags -X` value `buildURL`, else `feed_url` of `trust.json`, else the development fallback: the local pipeline feed folder as a `file://` URL; `SetURLForTests`, called from `TestMain` of the engine and `cmd/flare-engine` test binaries, makes `URL` ignore both, so no test reads the `feed_url` of `trust.json`) |
| `internal/testfeed/` | Builds the signed test feed from `testdata/golden/feed` for engine tests (`Build`) and for programs (`BuildFeed`) |
| `internal/version/` | Version compare per OSV ecosystem (Homebrew and the Flare dotted ecosystems too; the dotted compare drops a trailing build number in parentheses, `7.1.9 (88375)` is `7.1.9`, R432) and the major line of a version |
| `internal/things/` | The things of app design D: one unit per update (app, macOS, Safari, Homebrew, runtime, extension, image, repo) built from the active findings, with its stable ID (a repo thing is `repo|<Location.Group>` when the scan set a group, else `repo|<Location.Repo>`, R458), place, time word, reason (from the findings of the highest tier; an exposed finding is reachable only at `top` or `notify`, R462), effort (`check_advisory` "Check the advisory" for an unknown fix, R451; `update_os` of a component that is not macOS or Safari is `update`, R454), action and counts, its actions (the groups of `finding.Group`; the main one is the group of the most urgent finding, R461), the flaw list of each thing (with link, ID and counts) and the engine note of a host browser, the fix plan of a repo (`Thing.Plan`: one folder for each lock file, named relative to the group or repo folder, or by its absolute path when it is outside it, steps, notes, the optional check of a pip step, the override snippet of a refresh step (npm and pnpm rows keyed `<name>@>=<from> <<to>`, R460), `no_command` on each package with no command and `packages_without_command` on its step (R463), the refresh of a held npm package after the update step that moves its one parent (R465), and the manifest line of a direct package, read from the pnpm importer manifest when the scan stored one, else from the manifest next to the lock file (R459); it also decides the effort of a repo, `check_advisory` when every finding has an unknown fix, R464), `MoreUrgent` (the urgency order of the findings of a thing, which the MCP server uses too), the plain sentence of each reason code, the done things and the progress counts; it never changes a finding |
| `internal/inventory/` | The inventory types: the components found on the Mac, the inputs that Flare could not check, the shared scan cache contract (`Input`, `Cache`), `RepoOf` (the repo of a path, used by the lock file and Docker scans), `GroupOf` (`Location.Group`, the folder that the things group a lock file or Dockerfile by: the main working folder of a linked Git worktree, or the project folder below the chosen folder when the repo is the home folder or above it; never part of the finding key, R436), `ResolveFolders` (the one resolve of the chosen folders in a scan: which ones the scans read and the coverage covers; a gone or unreadable one is not checked, R290) and the file walker that never follows a link, walks only resolved folders and returns the folders that it cannot list, which the scan does not check either (R292); it skips the dependency caches `.cargo`, `.rustup`, `.pnpm-store` and `managed_components` (R434); from a chosen folder above them it does not enter `<home>/Library` and `<home>/.Trash`, and it lists each cloud folder there (iCloud Drive, CloudStorage) as not checked (`Folders.SkipHomeData`, which also keeps the resolved home for `Folders.Home`, R293), and `releases.go` (the Debian and Ubuntu release names of image tags: `HasReleaseNames`, `ReleaseCycle`, `ReleaseName`, `ReleaseOf`, shared by the Docker scan and the rebuild action of `internal/finding`, R457) |
| `internal/inventory/extensions/` | The extension scan: VS Code and Cursor `extensions.json`, Chrome profile manifests and Firefox `extensions.json`, read from the home folder |
| `internal/inventory/appleos/` | The macOS and Safari versions, read from `SystemVersion.plist` and Safari's `Info.plist` under a root folder |
| `internal/inventory/lockfiles/` | The code dependency scan: finds lock files in the chosen folders, reads them with OSV-Scalibr extractors and adds direct, dev and chain data, and for npm the lock file keys of each package (where npm puts its copies in `node_modules`) and its requirers (the packages that ask for it, with their range); for pnpm the importers of the lock file decide by name and version which packages are direct, also with no `package.json`, and `DepInfo.Manifest` names the `package.json` of the first importer that lists the package, relative to the lock folder (R435) |
| `internal/inventory/macapps/` | The Mac app scan: reads each app's Info.plist in the Applications folders, the Firefox and Chrome update channel, the Chromium or Gecko engine version of a browser and whether an update waits for a relaunch |
| `internal/inventory/homebrew/` | The Homebrew scan: reads the Cellar and Caskroom folders (never runs brew) and gives one formula or cask component per installed version folder |
| `internal/inventory/runtimes/` | The runtime scan: finds node, python and the Go standard library from nvm, pyenv, asdf, Homebrew, the official installers, the Command Line Tools and the Go module cache (manager `gotoolchain`, R438), without running them |
| `internal/inventory/ports/` | Exposure: one `lsof` call lists the listening TCP ports, and a component whose process listens on a non-loopback address, or whose product opens internet content, is marked exposed |
| `internal/inventory/docker/` | The Docker scan: the Docker API over the local socket only when Docker already runs, image OS packages (dpkg, apk) and their exposure from running containers, and Dockerfile base images mapped to end-of-life cycles (also `gcr.io/distroless/<name>-debian<N>` by its name, and an image not in the table by a Debian or Ubuntu release name as the last part of its tag; `BaseImageInfo.CycleIn` says where the reference names the cycle, R437; the release names come from `internal/inventory/releases.go`) |
| `internal/match/` | Match rules: product resolve, whether an installed version is in an OSV range with its confidence (in an inverted range only the pairs that close above where they open count, and each can prove a hit; with no hit, an inverted range makes the match `not_sure` with `range_inverted`, also next to a range that misses, R430 and R470), and which fixed version to recommend (`Fix`; a fixed version that only an inverted pair names is not a fix, R431 and R470; the finding sets `Fix.Unknown`, never `ChooseFix`, R450) |
| `internal/finding/` | Finding severity from the feed signals, the urgency tier (`notify`, `top`, `list`, `hidden`) that decides where a finding shows (`notify` is Today; a `not_sure` high or critical finding with an unknown fix is `list`, R452), the alert rule (R69) that decides which due findings interrupt (the engine of a host browser is due from `top`, R66; no fix and an unknown fix wait alike, R450), the daily summary, the 3-day reminder, the "Flare cannot see" alert, the banner, and the finding record, its key, its fix action (`DepFix.HeldBy` and `FixAfterParent` give the refresh of an npm package after the plan step that updates its one parent, R465; `fix.unknown` when the matched entry has no range (the record hint `no_version_range` alone does not count, R472), the version cannot be compared or an inverted range leaves the match in doubt, with the action `check_advisory`, R450 and R451; the Python of the Command Line Tools gets `update_os` "Update the Command Line Tools" and a Go toolchain in the module cache "Raise the Go toolchain line", also for their end of life, R454 and R455), the end-of-life findings of runtimes and Dockerfile base images (a rebuild changes the part of the reference that names the cycle: the start of the tag, the Debian release of a distroless name, or the release name at the end of the tag, R457), the action groups (one action for the flaws of one package copy in one place whose fixes are in one major line, with the action of the highest fix, and one for those in a higher major, R453; a line whose fixes cannot all be compared is split by fix version, R473), the marks, the notifications and the output JSON |
| `internal/gocall/` | The Go call check: runs the govulncheck source analysis on a Go module against Flare's Go records, in a child process, and says which vulnerable functions the code calls; `Main` is the hidden `gocall` subcommand of flare-engine and flare-harness, and `MainForTests` lets a test binary stand in for the child |
| `internal/harness/` | The test harness: the golden layer 1 runner (`TestGolden`), adapters for the reference tools (`npm audit`, `osv-scanner`, `govulncheck`, `brew vulns`, Docker Scout), the join of vulnerability IDs, the comparison with Flare's findings, the layer 2 and 3 runs, the reviews and the report with its pass rule |
| `cmd/flare-harness/` | Harness CLI: `run`, `review`, `report` for layers 2 and 3 (`review --who owner` needs a typed `yes` in a terminal), and the hidden `gocall` child of the Go call check. Run it from the repo root; reports go to `~/Library/Application Support/flare-harness/layer<N>/runs/`, never into the repo |
| `harness/` | Layer 2 files in Git: `layer2/targets.yaml` (public repos and images, pinned by commit and digest) and `layer2/reviews.json` (reviews with public names only; the clone folder is written as `$LAYER2`). Layer 3 reviews are marks in the real engine database |
| `testdata/golden/` | The golden set: the frozen test feed, its test key and the layer 1 cases in `layer1/<case>/` (`TestGolden` runs them; a case commits a `.git` folder as `dot-git`), and the conversion cases in `pipeline/osv/<case>/` and `pipeline/cvelist/<case>/` (an upstream `input.json`, the converter's `want.json` and a `why.txt`; the tests in `internal/osvjson` and `internal/source/cvelist` run them, `-update` rewrites every `want.json`, and a `known-bug.txt` skips a case) |
| `deploy/launchd/` | The launchd job for the pipeline |
| `Dockerfile`, `.dockerignore`, `docker-compose.yml`, `docker-compose.upload.yml` | The feed service in Docker (the pipeline only): the image (Go build, then Alpine with `git`, the CA certificates and `tzdata`, user `flare` uid 10001, working folder `/etc/flare-pipeline` so `--config` can be left out); compose runs `pipeline` (`flare-hourly`, a run every hour) and `feed` (`serve` on `127.0.0.1:8787`, volume read-only) on the volume `flare_feed-data`, with the signing key as the secret `/run/secrets/feed_key` from `FLARE_SIGNING_KEY` (default the owner's `feed.key`), and the config folder `FLARE_PIPELINE_CONFIG_DIR` (default `./deploy/docker`; a folder that holds `pipeline.yaml`) mounted read-only over `/etc/flare-pipeline` in `pipeline` only: a folder, not a file, because a file mount keeps the old file after `git pull` and every run then fails with `read config` (R419); `feed` reads the image's copy of the config, which needs only `out_dir`, so the service with a port cannot read the folder (R421); the override `docker-compose.upload.yml` (on with `COMPOSE_FILE=docker-compose.yml:docker-compose.upload.yml` in `.env`) adds the R2 credentials file as the secret `/run/secrets/r2_credentials` of `pipeline` only, from `FLARE_R2_CREDENTIALS` (default the owner's `r2.credentials`), and stays out of `docker-compose.yml` because a missing `file:` secret stops `up` (R396) |
| `deploy/docker/` | The container files: `pipeline.yaml` (the container config, every path under `/data`), `hourly.sh` (`flare-hourly`: one run each hour, start to start, logs each exit code, passes a stop signal to the run) and `import.sh` (`flare-import`: copies `pipeline.db` and the feed folder of a launchd install into an empty volume), and the owner's steps (`deploy/docker/README.md`) |
| `app/` | The Swift package of the menu bar app: the library `FlareKit` (the model of the engine JSON output, the engine runner and its schedule, the presenter and the SwiftUI views: the menu bar icon (`Views/MenuIcon`: one 20 x 18 point image for each icon state, from the glyph masks of the generated `Views/MenuGlyphData.swift`, and the VoiceOver label with the Today count, R423 to R425), the header with the scan state and the time of the last scan, the detail view with its open button and flaw list, the fix plan of a repo and the repo buttons: editor menu, "Copy prompt", "Dependabot", "Open the manifest"; `Places/` holds `EditorChooser` (the apps that macOS says can open both the folder and plain text, ordered by the remembered choices and then by last use), `Copied` (the `cd` line and the agent prompt) and `Opener` (open and copy; the app runs no command); `Present/PopoverRouter` (what a notification click opens); `Tell/` (stage 3): `Notifier`, `SystemNotifier` (made only in an app bundle), `AlertContent`, `Teller` (the permission gate), `SummaryTime`, `SummaryLoop` (the daily summary), `BlindWatch` (the app's "Flare cannot see" alert) and `NotificationsOff`); `Settings/` (stage 4, the Settings window of the gear): `SettingsView` and `SettingsNavigation` (the tabs, and which one shows), `GeneralTab` (summary time, notification state), `LoginItem` (start at login), `FoldersModel` and `FoldersTab` (code folders), `AgentModel` and `AgentTab` (agent access), `HealthTab`, whose page `Present/Health` builds from the output, and `SourcesTab` (the sources of the data, their licenses and the NVD notice, from the constant `DataSources`, the short form of `internal/publish/NOTICE.md`, R420); the models read `flare-engine settings` and `agent setup` and change the settings with `folders set --app`, `agent enable --app` and `agent disable`), the executable `Flare` (the menu bar entry point), the committed app icon `Resources/AppIcon.icns` and its master `Resources/AppIcon-1024.png` (cut out of the owner's design image, R422), and the tests `FlareKitTests` (Swift Testing) with the fixture `Fixtures/output.json`; `RenderTests`, `TellRenderTests` and `SettingsRenderTests` draw the views to PNG files in the temporary folder |
| `Makefile` | Short names for builds and tests: `make help` lists them (`help`, `engine`, `pipeline`, `feed`, `docker-build`, `docker-start`, `docker-stop`, `docker-rebuild`, `harness`, `app`, `notarize`, `install`, `test-go`, `test-swift`, `docs`, `test`, `check`, `fixture`, `live PKG=<package>`, `clean`); `make feed` runs the pipeline once (it publishes the real feed; `FULL=1` adds `--full`); `docker-start` and `docker-rebuild` start the Docker services (they publish the real feed; `FLARE_PROJECT` sets the compose project, default `flare`, and stops make when it has a character outside a-z, 0-9, _ and -, and only `NEW_FEED=1` starts on an empty volume) after `scripts/docker-guard.sh`, `docker-stop` stops them, and `docker-build` only builds the image; `install` quits Flare, replaces `/Applications/Flare.app` with `build/Flare.app` (it stops first when the build is missing) and opens it, does not build, and only the owner runs it; no other target runs the launchd job or the app, and no other target installs anything |
| `scripts/build-app.sh` | Builds the engine and the app and makes `build/Flare.app` (the engine in `Contents/MacOS`, `app/Info.plist` as the template, `app/Resources/AppIcon.icns` in `Contents/Resources`, signed with the first "Apple Development" identity, else ad hoc, always with the hardened runtime; `--notarize` signs with the owner's personal Developer ID, notarizes and staples it); it embeds the feed URL from `FLARE_FEED_URL`, else the first line of the git-ignored `feed-url.local`, in the engine with `-ldflags -X` on `internal/feedtrust`; with neither, it reads `feed_url` of `internal/feedtrust/trust.json` with `plutil` and only prints and checks it, because the engine reads that file itself (R397; a set but empty `FLARE_FEED_URL` skips `feed-url.local` but not `trust.json`); with no URL in the three, the engine uses the local feed folder (the development fallback, R311); it prints the URL and where it came from before the build and in the summary; a URL with whitespace stops the script before any build, and `--notarize` stops before the identity search and any build when the URL is empty or not `https://`; it installs and launches nothing |
| `scripts/make-app-icon.sh` | Scales the master `app/Resources/AppIcon-1024.png` with `sips` to the ten files of the iconset, packs them with `iconutil` into `app/Resources/AppIcon.icns` and copies the master to `docs/design/ui/renders/app-icon.png`; run it only after a new master, and commit both files (R422) |
| `scripts/extract-icons.py` | Cuts the app icon out of the owner's design image `docs/design/ui/renders/icon-design.png` (R422) and draws the menu bar glyph from points traced on that image (R425): it writes the master `app/Resources/AppIcon-1024.png` and `app/Sources/FlareKit/Views/MenuGlyphData.swift`, the two glyph masks of the menu bar icon as PNG data (R423). It needs Pillow and NumPy, through `uv`: `uv run -q --with pillow --with numpy python -I scripts/extract-icons.py docs/design/ui/renders/icon-design.png`. Its numbers were measured on that image, so run it only for a new design image or a change to the traced glyph, and then run `scripts/make-app-icon.sh` |
| `scripts/app-fixture.sh` | Writes the app's fixture from a real `flare-engine scan` of golden layer 1 inputs and the test feed, with a temp data folder; `scripts/build-test-feed/` builds that feed |
| `scripts/docker-guard.sh` | The checks of `make docker-start` and `make docker-rebuild`: refuses (exit 1) a project name outside a-z, 0-9, _ and -, a `FLARE_PIPELINE_CONFIG` (gone, R419) in the shell or in `.env`, a Docker that does not answer (`docker info`), a loaded launchd job (`/bin/launchctl print` exit 0; any code other than 113 also refuses, fail closed; `LAUNCHD_DOMAIN` replaces the domain only for a test), and a volume `<project>_feed-data` that is missing or holds no `pipeline.db` and no `feed/`, unless `NEW_FEED=1`; it looks into the volume with a one-off `docker compose run` only when the volume exists, and in the same run checks the config folder (no `pipeline.yaml`; `feed.key`, `r2.credentials` or `pipeline.db` in it; an `out_dir` other than `/data/feed`), so these checks run only when the volume exists and `NEW_FEED` is not 1 (R419); it builds the image first (with its output) when it is missing; it starts no service |
| `scripts/check-agent-docs.mjs` | The docs gate |

## Landmines

- **Never** start, stop or install the launchd job, and never start a long
  `flare-pipeline serve`. The owner runs them (`deploy/README.md`).
- **`docker compose up` publishes the real feed.** With the owner's key (the
  default secret) and the volume `flare_feed-data`, the `pipeline` service
  publishes the owner's feed, and next to the launchd job it is a second
  writer. Never start it, and never run `docker compose run` or `exec`
  without `-p flare-test` and a test `FLARE_SIGNING_KEY`. An agent may
  build the image, and may run one-off containers only with `-p flare-test`
  (so the volume is `flare-test_feed-data`) and `FLARE_SIGNING_KEY` set to
  a test key in the scratchpad. Remove those containers and volumes after
  (`docker compose -p flare-test down --volumes`), and the
  `flare-test-pipeline` and `flare-test-feed` images with `docker rmi`.
- **`.env` in the repo folder applies to every compose command there**, also
  to a `-p flare-test` test. It may set `COMPOSE_FILE` (with the upload
  override), `FLARE_PIPELINE_CONFIG_DIR` (upload on) and `FLARE_R2_CREDENTIALS`,
  so a test container could upload a test feed to the owner's public bucket.
  A test sets in its shell (the shell wins over `.env`)
  `COMPOSE_FILE=docker-compose.yml` (plus its own override files),
  `FLARE_PIPELINE_CONFIG_DIR` to a folder whose `pipeline.yaml` is a test
  config with the upload off, and, only
  when it needs the upload override, `FLARE_R2_CREDENTIALS` to a fake file
  in the scratchpad. Or it runs in a worktree, which has no `.env`.
- **`make docker-start` and `make docker-rebuild` publish the real feed**
  with the owner's key. Agents never run them with the default project, and
  run `make docker-stop` only when the owner asks. A test uses its own
  project name (`FLARE_PROJECT`), a test `FLARE_SIGNING_KEY`, a
  `FLARE_FEED_PORT` other than the owner's (8787 by default; `.env` may set
  another), the shell values of the `.env` bullet above, and a `COMPOSE_FILE`
  that adds an override that limits the run (else it is a full run of every
  source). Set `LAUNCHD_JOB` to another label only to see
  the refusal. A volume made with `docker volume create` is not removed by
  `down --volumes`; remove it with `docker volume rm`.
- **Secrets**: `feed.key` in `~/Library/Application Support/flare-pipeline/`
  signs the feed, and `r2.credentials` there writes the public bucket. Never
  commit them, never print them, never copy them into the repo, and never
  mount them into a test container. `testdata/golden/feed/test.key` is a committed test key; it must never
  sign a real feed.
- **Local data is per Mac.** `pipeline.db`, the feed folder and the cache are
  made by the first `run --full`. Never copy `pipeline.db` or the feed folder
  between Macs (`docs/DECISIONS.md`, section 2, says how a new Mac gets its
  signing key). A `pipeline.db` without its feed folder makes the next publish refuse with
  "this run would be seq N" (`deploy/README.md`).
- **A run publishes the owner's real feed.** `pipeline.local.yaml` sets only
  `osv_ecosystems`, so a run writes to the same `pipeline.db` and feed folder
  as the launchd job and publishes a new seq. A full run
  (`bin/flare-pipeline run --config pipeline.local.yaml --full`) also
  downloads from every source and takes about 25 minutes (about 20 of them
  are NVD lookups), uses about 340 MB of memory and publishes about 40 MB.
  `make feed` is such a run. Run one only
  when a task asks for a live step.
- **`pipeline.local.yaml`** is git-ignored and holds the owner's ecosystem
  list (`npm, PyPI, Go, Debian, Alpine`). Do not commit it.
- **The installed app scans the real engine database.** The app (`build/Flare.app`) runs `flare-engine scan` on the owner's real engine database. Never run it during a task, and never run it with an engine you changed. Never run `make install`: it replaces the installed app and opens it.
- **Notarizing uploads the app to Apple.** `make notarize` (or
  `scripts/build-app.sh --notarize`) sends the app to Apple's notary service.
  Run it only when the owner asks.
- **Cloudflare is the owner's.** Never run Wrangler (`npx wrangler`), and
  never send `curl` or any other request to the owner's R2 bucket or feed
  domain. The owner does the Cloudflare steps of `docs/QA.md` section 4f,
  part B.
- **Live tests download a lot.** The `cvelist` live test downloads about
  650 MB into the real cache. Run a live test only for the package you
  changed.

## Verification (your feedback loop)

Go, Docs and Swift must pass before anything is called done. There is no CI; you are
the gate. Live runs only when the change touches a source or the task asks
for it, and only for that package.

| Layer | Command |
|---|---|
| Go (always) | `go vet ./... && go test -race ./...` |
| Docs (always) | `node scripts/check-agent-docs.mjs` |
| Swift (always) | `(cd app && swift test)` |
| Live (one package) | `FLARE_LIVE=1 go test ./internal/source/<package>/` |

`make check` runs the three always-layers (Go, Swift and Docs).

What tests cannot show (a real run on the owner's Mac, findings the owner must
judge) goes to the owner as an explicit "please verify" list.

## Conventions

How the code is written is one file per rule under `docs/conventions/`:
`name` (the file name, for citing it), `subject` (what it judges),
`requirement` (the rule, and the only authoritative part) and `purpose` (why).
Before you write code, tests or docs, open each file below whose line
describes what you are about to write; every file is listed here (the docs
gate fails on one that is not):

- `docs/conventions/comments-explain-why.md`: comments say why, in full sentences.
- `docs/conventions/tests-sit-beside-the-code.md`: where a test lives, and its sentence name.
- `docs/conventions/tests-earn-their-place.md`: which tests to add, and which never.
- `docs/conventions/tests-check-meaning-not-words.md`: what a test may assert.
- `docs/conventions/prove-each-new-test.md`: break each new test once.
- `docs/conventions/unit-tests-do-not-sleep.md`: clocks and the network in tests.
- `docs/conventions/doubt-means-not-sure.md`: when a match may be `certain`, and what missing data does.
- `docs/conventions/inventory-stays-on-the-mac.md`: what may leave the Mac, and where requests go.
- `docs/conventions/one-change-at-a-time.md`: no refactor folded into a feature.
- `docs/conventions/docs-in-simple-english.md`: how docs, reports and commit messages are written.

- **Check**: the review pass before a commit reads the diff against every
  convention whose subject it touches, and each finding names the convention
  it breaks. A finding that no convention covers is still a finding.
- **Remember**: when the owner corrects the work and the correction applies to
  the next task too, propose it as a convention (a new file, or a sharper
  `requirement` in the file it overlaps). Write it only after the owner
  approves. If it contradicts an existing file, say so and let the owner
  choose.
- A rule an agent needs *before* it acts (a landmine, a command, a process
  step) stays in this file; a rule a reviewer checks on a diff goes under
  `docs/conventions/`. None is in both places.

## Working agreements

- **Integration**: commit and push straight to `main` (owner decision,
  2026-11-03). No feature branches unless the owner asks.
- **Commits** carry no AI co-author trailer.
- **Push**: when `git push` over SSH fails with "Permission denied
  (publickey)", push over HTTPS with the GitHub CLI token instead of asking
  the owner:
  `git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/deiu/flare.git main`.
- **Execution**: plans run subagent-driven, as far as possible without
  questions to the owner, with live tests. A question the plan does not answer
  becomes a ruling in `docs/superpowers/rulings.md` (decision, reason, cost if
  wrong), and the owner checks the rulings later.
- **Owner decisions** go to `docs/DECISIONS.md`. A ruling that changes a rule
  the owner already approved is said so, in those words, when it goes to the
  owner.

## Keep these docs truthful and brief (applies to you, the agent)

If your change makes a line here, in `docs/DECISIONS.md` or under
`docs/conventions/` false, fix it in the same change. A stale line is worse
than a missing one, because the next agent believes it. Add a line only where
it would have saved you time: these files are read in full every session.

Search for the old claim before you finish; do not only write the new one.
`node scripts/check-agent-docs.mjs` checks that every path these docs name
exists. Counts, states ("not started") and numbers are yours to check.

## Harness-specific config

This `AGENTS.md` is the source of truth for how to work here. Harness files
add only harness-specific workflow and state no facts about the repo. The root
`CLAUDE.md` is one line (`@AGENTS.md`), so Claude Code reads this file.
`.claude/CLAUDE.md` adds the Claude-only layer: delegation to subagents and a
review pass before a commit.
