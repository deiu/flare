# Run flare-pipeline with launchd

These steps install the pipeline as a launchd job for your user. The job runs once every hour.

To run the pipeline in Docker instead, see "Run the feed service with Docker" at the end.

In every command and file below, replace `YOU` with your macOS user name. launchd does not expand `~` in a plist, so the plist must have full paths.

## 1. Build and install the binary

From the repository root:

```sh
go build -o flare-pipeline ./cmd/flare-pipeline
sudo mkdir -p /usr/local/bin
sudo install -m 0755 flare-pipeline /usr/local/bin/flare-pipeline
```

If you install the binary in a different place, change the first `ProgramArguments` entry in the plist to that path.

## 2. Copy and edit the configuration

```sh
mkdir -p ~/Library/Application\ Support/flare-pipeline
cp pipeline.example.yaml ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

Edit the copy if you need other values. The defaults are correct for most users. An empty `mapping_file` uses the product mapping that is built into the binary. An empty `apps_file` uses the app guidance that is built into the binary.

## 3. Make the signing key

```sh
flare-pipeline keygen --config ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

This writes the private key to the `signing_key` path and the public key to the same path with `.pub` added. Keep the private key secret. The engine reads the public key file only when you give it with `--pubkey`: an app build trusts only the public keys in `internal/feedtrust/trust.json`, so a new key needs its public key there and a new app build, or a key rotation ("Rotate the key or move the feed" below). The command does not overwrite a key that exists.

## 4. Install the job

```sh
cp deploy/launchd/com.flare.pipeline.plist ~/Library/LaunchAgents/
```

Open `~/Library/LaunchAgents/com.flare.pipeline.plist` and replace each `/Users/YOU` with your home folder. There are three: the config path, `StandardOutPath` and `StandardErrorPath`. Then check the file:

```sh
plutil -lint ~/Library/LaunchAgents/com.flare.pipeline.plist
```

## 5. Start the job

```sh
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.flare.pipeline.plist
```

The first run starts one hour after you load the job. To start a run now:

```sh
launchctl kickstart gui/$(id -u)/com.flare.pipeline
```

The first run downloads full data sets and can take a long time. Later runs download only changes.

To run the pipeline one time without the job, run `make feed` in the repo folder. It uses `pipeline.local.yaml`, so it publishes your real feed, and `make feed FULL=1` adds `--full`. It builds and runs `bin/flare-pipeline` from your working tree, not the installed binary of the job. When the job runs at the same time, the pipeline stops with exit code 3 (make prints `Error 3`) and changes no data.

The first `run --full` after the build that bounds the store compacts `pipeline.db` once, with a VACUUM. It needs free disk space of twice the size of the database. It starts after the feed is published, so a failure never loses a run. When the disk is too full, the run prints a note, skips the VACUUM and tries again at the next `run --full`. Later runs give free pages back by themselves.

After you update to a version that keeps Go symbols in the feed, run `flare-pipeline run --full` once, so that the `go` shard is filled again with them.

Each run stops after 3 hours, so that a stalled download cannot hold the lock and block the next runs. A stopped run exits with code 1 and does not publish; the next run continues. To change the limit, add `--timeout` with a duration (for example `--timeout=6h`) to `ProgramArguments`. `--timeout=0` removes the limit.

## Stop the job

```sh
launchctl bootout gui/$(id -u)/com.flare.pipeline
```

## Logs

The job writes its output and its log to `~/Library/Logs/flare-pipeline.log`. Each run prints one line per source and the manifest sequence number. With the upload on, a line `upload files=... bytes=... deleted=... duration=...` or `upload error: ...` follows it. A refused publish prints one `refused:` line per shard instead of the sequence number. A refused upload (the drop check against the bucket) prints `manifest seq=` first, because the local feed was published, then the `refused:` lines. A loss that OSV withdrawals explain prints one `accepted:` line per shard after `manifest seq=` (see "refused: shard X has N records" below).

Each source line also has `duration=`, `bytes=` (the bytes that the HTTP client read from the network for the source: the compressed size on the wire, headers and TLS overhead included) and `requests=` (the HTTP requests, each retry counted). A Git source (`homebrew`) shows `unknown` for both, because it does not download through the HTTP client; `nodejs` shows only its HTTP part. When a source waited for the rate limit, its line adds `limiter_wait=` (time in the limiter), `limiter_waits=` (how many requests waited) and `rate_limit_backoff=` (the retry wait after a 429 or 503 answer). When the NVD lookups stop early because of a rate limit answer, the `nvd` line adds `rate_limit_stop` and `skipped=` (how many CVEs were not looked up). The last line is `run duration=` with the total time, the publish and compaction times, and the sums of the downloads and waits. The log has the same numbers in the `source done`, `published` and `compaction done` lines.

Every run that reached the database is also stored in `pipeline.db` for 90 days: the times, the result (`published`, `partial`, `upload_later`, `not_uploaded`, `refused`, `stopped` or `failed`), the seq and one row per source. To see the newest runs, also those of `make feed`, use:

    bin/flare-pipeline runs [--config pipeline.local.yaml] [--limit 20] [--sources]

It prints one line per run, newest first. When the run uploaded the feed (see "Upload the feed to Cloudflare R2"), the line also has `upload_files=`, `upload_bytes=` and `upload_deleted=`. `--sources` adds one line for each source, the run error and the `upload error:` of a failed upload. The command only reads, takes no lock and works while a run is going. It never makes the database file; SQLite may leave empty `-wal` and `-shm` files next to an existing database. When there is no database yet, or no run was stored yet, it prints `no runs recorded yet`.

Exit codes:

- 0: the run is complete.
- 1: a fatal error (store, signing key, config, mapping or publish), the run deadline (`--timeout`) passed, or the run got a stop signal (Control-C or `launchctl bootout`). Look at the log for the cause. After a stop signal, a second Control-C ends the process at once. With the upload on, two more causes stop the run before it downloads anything: a credentials file that is bad or that group or other may read, and a new store, or a run with `--publish-only` (the feed workflow), that cannot read the bucket (`the bucket could not be read`). A store that is behind the bucket is exit 6, not 1 (see below).
- 2: one or more sources failed. The run still published the feed; a failed source keeps its data from earlier runs.
- 3: another run holds the lock. This run did nothing.
- 4: the run refused to publish, because one or more shards lost many records since the last publish, and records that OSV withdrew do not explain the loss. See "refused: shard ... has ... records" below. The upload to the bucket gives 4 too, when the manifest of the bucket shows such a loss.
- 5: the run published the feed in the local folder, but the upload to the bucket failed. The next run uploads what is missing, which fixes a network or bucket error. One error needs you, and a new run does not fix it: `upload: a file in the bucket has other bytes at the same path` (find the file with `upload --check` and delete that object in the bucket). The run prints a hint for each on stderr. This code wins over 2: a failed upload and a failed source together give 5. A stop signal or `--timeout` during the upload is exit 1, as for any stopped run.
- 6: the bucket holds a newer feed than this store (`upload: the bucket holds a newer feed than this Mac`; before the run the message also has "this run would be seq"), or other bytes at the same seq. The state of this store is behind the public feed, so a caller must not save it: the feed workflow saves no state after a 6 (when the upload step gives the 6, the save before the upload has already run; `deploy/ci/README.md`, section 5). A new run does not fix it: restore the newer `pipeline.db` and feed folder, or move both away. It wins over 5, 2 and 1, also for a stop during the upload.
- 64: a usage error.

### "this run would be seq N" (exit 1)

The run refuses to start when the feed folder holds a newer feed than `pipeline.db` knows. This occurs when `pipeline.db` was deleted, or restored from an older backup, and the feed folder stayed. The refused run changes nothing. To recover, do one of these:

1. Put back the newer `pipeline.db` (and its `-wal` file, if there is one).
2. Start a new feed: stop the job, move the feed folder (`out_dir`) away, and run `flare-pipeline run --full`. The new feed starts again at a lower seq. An app that read the old feed then keeps its old data, and each scan shows "The feed host served an older feed (seq X); Flare kept the data of seq Y.", until you run `flare-engine sync --reset` on each Mac.

When the message names the bucket ("the bucket is at seq N but this run would be seq M"), the store is behind the R2 bucket (`upload: the bucket holds a newer feed than this Mac`). Move both `pipeline.db` (with its `-wal` and `-shm` files) and the feed folder away; the hint line says so too. The next run then starts after the seq of the bucket.

### "refused: shard X has N records" (exit 4)

The run refuses to publish when a shard lost more than 100 records and more than 10% of its records since the last publish. A source that changes its format can give far fewer records with no error, and this check stops such a loss before it reaches the engines. Records that OSV marks as withdrawn do not count as lost: when they explain the loss, the run publishes and its summary prints one line per shard, for example `accepted: shard debian-11 lost 1113 records, 1050 withdrawn upstream`. Only OSV's `withdrawn` field counts. A record that stops naming a shard and a record that a `--full` run no longer finds still count as lost. A record that answers 404 keeps its stored copy, and it counts as lost only when a later `--full` run no longer finds it. When the check refuses, the feed stays as it was. The run summary in the log has one line per shard, for example `refused: shard npm has 20 records, the last publish had 150`. The sources kept the new data in `pipeline.db`, so each next run is refused too, until the counts come back or you accept the loss. For an OSV or CVE List source, the counts come back only after a `--full` run (see below).

The upload has the same check against the manifest of the bucket (exit 4 too). Then the local feed was already published, and the summary prints `manifest seq=` and the `refused:` lines. No new run is needed: `flare-pipeline upload --accept-drops` uploads the current local feed and accepts the loss for that upload. Without it, each next run is refused at the upload too.

To find the cause:

1. Look at the source lines of the same run in the log. A source of that shard with an error, warnings, or many deletes is the first suspect.
2. Look at the upstream data of that source (for an OSV shard, the ecosystem on osv.dev). Make sure that the records are really gone.

When the loss is real (for example, records that upstream removed with no withdrawn mark), publish it once:

```sh
bin/flare-pipeline run --config pipeline.local.yaml --accept-drops
```

Run it from the repo folder. `pipeline.local.yaml` uses the same `pipeline.db` and feed folder as the job, so this publishes your real feed with the new counts, and the hourly job continues from it. The run downloads only changes, unless you also add `--full`. `--accept-drops` applies only to that run. When the loss is not real, do not use `--accept-drops`: fix the source. After you fix an OSV or CVE List source, run once with `bin/flare-pipeline run --config pipeline.local.yaml --full` (`make feed FULL=1`, without `--accept-drops`): only a `--full` run deletes the missing records and gets all records again, because an hourly run is incremental. That run publishes your real feed.

## Rotate the key or move the feed

Three keys of `pipeline.yaml` put signed words in the manifest. Each run signs them again, so they stay in the feed as long as the key is set.

- `manifest_valid_for` (default `48h`): the manifest says it is valid until the publish time plus this value (`expires`). After that time, the app says that the vulnerability data is outdated. Keep it longer than the longest time that the pipeline Mac may be off.
- `next_key`: the path of a public key file. The manifest announces this key. An engine that reads it stores the key and accepts it later, so the signing key can change with no new app build. The run refuses a `next_key` that is the public key or the private key file of `signing_key`, and a file that looks like a private key: one that group and other cannot read, or one with a `.pub` file beside it. Give it the `.pub` file, never the private file.
- `moved_to`: the new base URL of the feed (`http://` or `https://`, no user name, no query, no fragment). An engine that reads it reads the feed from that address from then on. Serve the same feed at the new address before you set it. A move reaches every app that reads the old address, so set it only when you mean it.

A run with a bad `next_key` or `moved_to` fails before it downloads anything. Keep `moved_to` set until nobody reads the old address any more. An engine keeps a move until `flare-engine sync --reset`, and it refuses a move back to an address that it left, so a move back needs that reset on each Mac.

To rotate the signing key:

1. Make the next key. `flare-pipeline keygen` writes to the `signing_key` path and never overwrites a file, so use a second config file with another `signing_key` path (for example `signing_key: ~/Library/Application Support/flare-pipeline/next.key`) and run `flare-pipeline keygen --config <that file>`. It writes `next.key` (private) and `next.key.pub` (public). Keep `next.key` safe and out of the repo.
2. Set `next_key` in `pipeline.yaml` to the path of `next.key.pub`. Each run now announces it.
3. In the next app build, add the new public key to `internal/feedtrust/trust.json` (spec 5.1). Do this before the switch, so a Mac that is updated later still trusts the new key.
4. After at least 90 days, set `signing_key` to the new private key and remove `next_key`. Every Mac that saw the announcement, or that runs a build with the new key, accepts the feed.

## Upload the feed to Cloudflare R2

The pipeline can copy the published feed to a Cloudflare R2 bucket after each run. It is off by default. The design is in `docs/superpowers/specs/2026-11-07-feed-hosting-design.md`, sections 5.9 to 5.13.

1. Make an R2 bucket and an API token with "Object Read & Write" on that bucket only. Write the two values in a file, for example `~/Library/Application Support/flare-pipeline/r2.credentials`, with these lines, and give it mode 600 (`chmod 600`). The pipeline refuses a file that group or other can read.

       access_key_id=<the access key ID>
       secret_access_key=<the secret access key>

2. Add the `upload` block to the `pipeline.yaml` of the job (the block with its comments is in `pipeline.example.yaml`). Never add it to `pipeline.local.yaml`: `make feed` would then upload.

       upload:
         enabled: true
         account_id: <the Cloudflare account ID>
         bucket: <the bucket name>
         public_url: https://feed.example.com/
         credentials_file: ~/Library/Application Support/flare-pipeline/r2.credentials

3. The next run uploads the feed, after the publish. A failed upload gives exit code 5 and the result `not_uploaded`. The local feed is published anyway, and the job retries the upload at its next run (see exit code 5 for the two errors that a retry does not fix).

To upload the current local feed with no run, use `flare-pipeline upload [--config ...] [--accept-drops] [--timeout 1h]`. It takes the run lock, so it stops with exit code 3 while a run goes. `--timeout` (default 1 hour, 0 means no limit) stops a stalled upload. It exits 0 (done), 1 (setup error, for example the upload is off, the credentials file is wrong or the local feed is missing or does not match its manifest; also a stop signal or the timeout), 4 (the manifest of the bucket shows a shard that lost many records; see `--accept-drops` above), 5 (the upload failed) or 6 (the bucket is ahead, as above). It records no run in the history. A failed upload of `changes.atom` or `NOTICE.md` alone is only a warning and exits 0; the next upload sends it again.

To check the bucket, use `flare-pipeline upload --check`. It reads the manifest of the bucket through the S3 API and sends a HEAD for each file that it names. It prints one `missing:` line for each missing file and one `wrong bytes:` line for each file whose `x-amz-meta-sha256` is not the SHA-256 in the manifest. It exits 1 when a file is missing or wrong, or when the bucket cannot be read, else 0. It takes the same `--timeout`. It also prints how many files have no `x-amz-meta-sha256`, which tells you whether R2 keeps that metadata. When `public_url` is set, it ends with three `curl` lines for you to run by hand. The pipeline sends no request to `public_url`. The check only reads and takes no lock.

## Look at the feed

```sh
flare-pipeline serve --config ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

This serves the feed folder on `http://127.0.0.1:8787/`. Use `--addr` to change the address. Stop it with Control-C.

`changes.atom` in the feed folder lists the last 100 publishes that changed a record, for people. `NOTICE.md` lists the sources of the data, their licenses and the license of each shard. Flare apps read neither file.

## Run the feed service with Docker

`docker-compose.yml` runs the same pipeline once an hour in Docker Desktop, with the database, the feed and the cache in a Docker volume, and serves the feed on `http://127.0.0.1:8787/`. The steps are in `deploy/docker/README.md`: build, the key, the one-time import of your `pipeline.db` and feed folder, start, logs, stop and update. The short commands are `make docker-build`, `make docker-start`, `make docker-stop` and `make docker-rebuild`. `make docker-start` and `make docker-rebuild` refuse while this launchd job is loaded.

Run the launchd job OR the Docker service, never both, and do not run `make feed` while the Docker service runs. Each one has its own `pipeline.db`, and the run lock works only for one database, so two writers make two feeds that grow apart, with no warning. Before you start the Docker service, stop the job and disable it:

```sh
launchctl bootout gui/$(id -u)/com.flare.pipeline
launchctl disable gui/$(id -u)/com.flare.pipeline
```

`bootout` alone is not enough: launchd loads the plist again at the next login. To use the job again, run `launchctl enable gui/$(id -u)/com.flare.pipeline`, then the `launchctl bootstrap` command of step 5. `deploy/docker/README.md` also says how to rename the old `pipeline.db`, so that a run of the job or of `make feed` stops before it publishes.
