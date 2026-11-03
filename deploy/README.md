# Run flare-pipeline with launchd

These steps install the pipeline as a launchd job for your user. The job runs once every hour.

In every command and file below, replace `YOU` with your macOS user name. launchd does not expand `~` in a plist, so the plist must have full paths.

## 1. Build and install the binary

From the repository root:

```sh
go build -o flare-pipeline ./cmd/flare-pipeline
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

## Stop the job

```sh
launchctl bootout gui/$(id -u)/com.flare.pipeline
```

## Logs

The job writes its output and its log to `~/Library/Logs/flare-pipeline.log`. Each run prints one line per source and the manifest sequence number.

Exit codes:

- 0: the run is complete.
- 1: a fatal error (store, signing key, config, mapping or publish). Look at the log for the cause.
- 2: one or more sources failed. The run still published the feed; a failed source keeps its data from earlier runs.
- 3: another run holds the lock. This run did nothing.
- 64: a usage error.

## Look at the feed

```sh
flare-pipeline serve --config ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

This serves the feed folder on `http://127.0.0.1:8787/`. Use `--addr` to change the address. Stop it with Control-C.
