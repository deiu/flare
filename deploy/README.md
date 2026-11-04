# Run flare-pipeline with launchd

These steps install the pipeline as a launchd job for your user. The job runs once every hour.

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

This writes the private key to the `signing_key` path and the public key to the same path with `.pub` added. Keep the private key secret. Give the public key to the engine. The command does not overwrite a key that exists.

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

The first `run --full` after the build that bounds the store compacts `pipeline.db` once, with a VACUUM. It needs free disk space of twice the size of the database. It starts after the feed is published, so a failure never loses a run. When the disk is too full, the run prints a note, skips the VACUUM and tries again at the next `run --full`. Later runs give free pages back by themselves.

After you update to a version that keeps Go symbols in the feed, run `flare-pipeline run --full` once, so that the `go` shard is filled again with them.

Each run stops after 3 hours, so that a stalled download cannot hold the lock and block the next runs. A stopped run exits with code 1 and does not publish; the next run continues. To change the limit, add `--timeout` with a duration (for example `--timeout=6h`) to `ProgramArguments`. `--timeout=0` removes the limit.

## Stop the job

```sh
launchctl bootout gui/$(id -u)/com.flare.pipeline
```

## Logs

The job writes its output and its log to `~/Library/Logs/flare-pipeline.log`. Each run prints one line per source and the manifest sequence number.

Exit codes:

- 0: the run is complete.
- 1: a fatal error (store, signing key, config, mapping or publish), the run deadline (`--timeout`) passed, or the run got a stop signal (Control-C or `launchctl bootout`). Look at the log for the cause. After a stop signal, a second Control-C ends the process at once.
- 2: one or more sources failed. The run still published the feed; a failed source keeps its data from earlier runs.
- 3: another run holds the lock. This run did nothing.
- 64: a usage error.

### "this run would be seq N" (exit 1)

The run refuses to start when the feed folder holds a newer feed than `pipeline.db` knows. This occurs when `pipeline.db` was deleted, or restored from an older backup, and the feed folder stayed. The refused run changes nothing. To recover, do one of these:

1. Put back the newer `pipeline.db` (and its `-wal` file, if there is one).
2. Start a new feed: stop the job, move the feed folder (`out_dir`) away, and run `flare-pipeline run --full`. The new feed starts again at a lower seq, so every engine that used the old feed must be reset.

## Look at the feed

```sh
flare-pipeline serve --config ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

This serves the feed folder on `http://127.0.0.1:8787/`. Use `--addr` to change the address. Stop it with Control-C.
