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

Edit the copy if you need other values. The defaults are correct for most users. An empty `mapping_file` uses the product mapping that is built into the binary.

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

The job writes its output and its log to `~/Library/Logs/flare-pipeline.log`. Each run prints one line per source and the manifest sequence number. A refused publish prints one `refused:` line per shard instead of the sequence number.

Each source line also has `duration=`, `bytes=` (the bytes that the HTTP client read from the network for the source: the compressed size on the wire, headers and TLS overhead included) and `requests=` (the HTTP requests, each retry counted). A Git source (`homebrew`) shows `unknown` for both, because it does not download through the HTTP client; `nodejs` shows only its HTTP part. When a source waited for the rate limit, its line adds `limiter_wait=` (time in the limiter), `limiter_waits=` (how many requests waited) and `rate_limit_backoff=` (the retry wait after a 429 or 503 answer). When the NVD lookups stop early because of a rate limit answer, the `nvd` line adds `rate_limit_stop` and `skipped=` (how many CVEs were not looked up). The last line is `run duration=` with the total time, the publish and compaction times, and the sums of the downloads and waits. The log has the same numbers in the `source done`, `published` and `compaction done` lines.

Every run that reached the database is also stored in `pipeline.db` for 90 days: the times, the result (`published`, `partial`, `refused`, `stopped` or `failed`), the seq and one row per source. To see the newest runs, also those of `make feed`, use:

    bin/flare-pipeline runs [--config pipeline.local.yaml] [--limit 20] [--sources]

It prints one line per run, newest first. `--sources` adds one line for each source and the run error. The command only reads, takes no lock and works while a run is going. It never makes the database file; SQLite may leave empty `-wal` and `-shm` files next to an existing database. When there is no database yet, or no run was stored yet, it prints `no runs recorded yet`.

Exit codes:

- 0: the run is complete.
- 1: a fatal error (store, signing key, config, mapping or publish), the run deadline (`--timeout`) passed, or the run got a stop signal (Control-C or `launchctl bootout`). Look at the log for the cause. After a stop signal, a second Control-C ends the process at once.
- 2: one or more sources failed. The run still published the feed; a failed source keeps its data from earlier runs.
- 3: another run holds the lock. This run did nothing.
- 4: the run refused to publish, because one or more shards lost many records since the last publish. See "refused: shard ... has ... records" below.
- 64: a usage error.

### "this run would be seq N" (exit 1)

The run refuses to start when the feed folder holds a newer feed than `pipeline.db` knows. This occurs when `pipeline.db` was deleted, or restored from an older backup, and the feed folder stayed. The refused run changes nothing. To recover, do one of these:

1. Put back the newer `pipeline.db` (and its `-wal` file, if there is one).
2. Start a new feed: stop the job, move the feed folder (`out_dir`) away, and run `flare-pipeline run --full`. The new feed starts again at a lower seq, so every engine that used the old feed must be reset.

### "refused: shard X has N records" (exit 4)

The run refuses to publish when a shard lost more than 100 records and more than 10% of its records since the last publish. A source that changes its format can give far fewer records with no error, and this check stops such a loss before it reaches the engines. The feed stays as it was. The run summary in the log has one line per shard, for example `refused: shard npm has 20 records, the last publish had 150`. The sources kept the new data in `pipeline.db`, so each next run is refused too, until the counts come back or you accept the loss. For an OSV or CVE List source, the counts come back only after a `--full` run (see below).

To find the cause:

1. Look at the source lines of the same run in the log. A source of that shard with an error, warnings, or many deletes is the first suspect.
2. Look at the upstream data of that source (for an OSV shard, the ecosystem on osv.dev). Make sure that the records are really gone.

When the loss is real (for example, a large withdrawal upstream), publish it once:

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

## Look at the feed

```sh
flare-pipeline serve --config ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

This serves the feed folder on `http://127.0.0.1:8787/`. Use `--addr` to change the address. Stop it with Control-C.

`changes.atom` in the feed folder lists the last 100 publishes that changed a record, for people. Flare apps do not read it.

## Run the feed service with Docker

`docker-compose.yml` runs the same pipeline once an hour in Docker Desktop, with the database, the feed and the cache in a Docker volume, and serves the feed on `http://127.0.0.1:8787/`. The steps are in `deploy/docker/README.md`: build, the key, the one-time import of your `pipeline.db` and feed folder, start, logs, stop and update. The short commands are `make docker-build`, `make docker-start`, `make docker-stop` and `make docker-rebuild`. `make docker-start` and `make docker-rebuild` refuse while this launchd job is loaded.

Run the launchd job OR the Docker service, never both, and do not run `make feed` while the Docker service runs. Each one has its own `pipeline.db`, and the run lock works only for one database, so two writers make two feeds that grow apart, with no warning. Before you start the Docker service, stop the job and disable it:

```sh
launchctl bootout gui/$(id -u)/com.flare.pipeline
launchctl disable gui/$(id -u)/com.flare.pipeline
```

`bootout` alone is not enough: launchd loads the plist again at the next login. To use the job again, run `launchctl enable gui/$(id -u)/com.flare.pipeline`, then the `launchctl bootstrap` command of step 5. `deploy/docker/README.md` also says how to rename the old `pipeline.db`, so that a run of the job or of `make feed` stops before it publishes.
