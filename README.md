# Flare

Flare tells a developer on macOS which known vulnerabilities affect the tools on the Mac, the dependencies in their code and their Docker images, how urgent each one is, and what to do.

It has three parts:

- **The pipeline** (`flare-pipeline`, Go) downloads the vulnerability sources and publishes a signed feed of static files. It runs in Docker, as a launchd job, or by hand.
- **The engine** (`flare-engine`, Go) downloads the feed, scans the Mac and matches what it finds. It runs inside the app, and you can also run it in a terminal.
- **The app** (`Flare.app`, Swift) is the menu bar app. It runs the engine and shows the results.

The app reads the feed from an address that is built into it. The address comes from `FLARE_FEED_URL`, `feed-url.local` or `feed_url` in `internal/feedtrust/trust.json`. `trust.json` holds the public feed, `https://feed.flarescan.dev/`, so a build with no `FLARE_FEED_URL` and no `feed-url.local` reads that feed. An app with a feed address shares no files with the pipeline. To read the local feed folder of the pipeline, `~/Library/Application Support/flare-pipeline/feed`, build with `FLARE_FEED_URL=file:///Users/<you>/Library/Application%20Support/flare-pipeline/feed`. The pipeline must then run on the same Mac.

## What you need

- macOS 15 or later. Flare releases run only on Apple silicon (no Intel build yet, Task 10).
- Git, and a clone of this repo (the build reads its commit).
- Go 1.26.3 or later.
- Xcode 16.4 or later, or its Command Line Tools, with Swift 6.1 or later (`swift --version`).
- Node, only for the docs check (`make docs`).
- Docker Desktop, to run the feed service in Docker.
- An "Apple Development" signing identity in your keychain. Without one, the app is signed ad hoc, and the app cannot turn on agent access or set the code folders by itself. Then use `flare-engine agent enable` and `flare-engine folders set <folder>` in a terminal (each asks you to type `yes`).

`make help` lists every short command.

## 1. The feed (pipeline)

### Make the configuration and the signing key

```sh
make pipeline
mkdir -p ~/Library/Application\ Support/flare-pipeline
cp pipeline.example.yaml ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

The signing key signs the feed. The app trusts only the public keys in `internal/feedtrust/trust.json`, which has the owner's keys. Only the owner has their private keys, so a feed that you publish needs a key of your own. Never put `feed.key` in Git.

To start your own feed, run `bin/flare-pipeline keygen --config ~/Library/Application\ Support/flare-pipeline/pipeline.yaml`, then put the content of `feed.key.pub` in the `keys` list of `internal/feedtrust/trust.json` before you build the app.

For `make feed`, make a file `pipeline.local.yaml` in the repo folder. Git ignores it. It can set only the sources that you want, for example:

```yaml
osv_ecosystems: [npm, PyPI, Go, Debian, Alpine]
```

All other keys use the defaults, so it uses the same database, feed folder and key as the job below. Set the same `osv_ecosystems` in `pipeline.local.yaml` and in the job's `pipeline.yaml`, so that both publish the same sources to the one feed.

### Publish the feed one time

```sh
make feed            # downloads only the changes since the last run
make feed FULL=1     # downloads every source again
```

Run `make feed FULL=1` the first time. It takes about 25 minutes. NVD lookups take about 20 minutes of each run until the severity gap is filled. The run publishes a feed of about 40 MB; the database and the download cache need more disk space (about 1 GB each after some days of runs). `bin/flare-pipeline runs --config pipeline.local.yaml` shows the time, the bytes and the result of the recent runs.

### Publish the feed every hour with Docker

`docker-compose.yml` runs two services on one persistent volume (`flare_feed-data`), which holds the database, the feed and the download cache:

- `pipeline` runs the pipeline once an hour. A failed run does not stop it.
- `feed` serves the feed on `http://127.0.0.1:8787/`, on this Mac only.

The signing key stays on the Mac. Compose gives it to `pipeline` as a secret, from `~/Library/Application Support/flare-pipeline/feed.key` (set `FLARE_SIGNING_KEY` to use another file). It is never in the image.

```sh
make docker-build                                      # docker compose build
launchctl bootout gui/$(id -u)/com.flare.pipeline      # stop the launchd job, if it runs
launchctl disable gui/$(id -u)/com.flare.pipeline      # and keep it off after a restart
```

Then, one time only, copy your existing database and feed into the volume. This keeps the feed that your apps already read. Without it, the volume starts a new feed at seq 1. An app that read the old feed then keeps its old data, and each scan shows "The feed host served an older feed (seq X); Flare kept the data of seq Y.", until you run `flare-engine sync --reset` on that Mac.

```sh
docker compose run --rm --no-deps \
  -v "$HOME/Library/Application Support/flare-pipeline:/import:ro" \
  --entrypoint flare-import pipeline
```

Start the services and look at them:

```sh
make docker-start                               # docker compose up -d, with two checks
docker compose logs -f pipeline                 # the run log
docker compose exec pipeline flare-pipeline runs   # the recent runs
curl -I http://127.0.0.1:8787/manifest.json
```

`make docker-start` refuses while the launchd job is loaded, and while the volume holds no database and no feed (then it prints the import command above). To start a new feed on purpose, run `make docker-start NEW_FEED=1`. `make docker-stop` stops the services (a run that goes stops without a publish; the data stays). After a `git pull`, `make docker-rebuild` builds the image again with new base images and restarts the services on the same volume.

Then build the app with this address: `FLARE_FEED_URL=http://127.0.0.1:8787/ make app`, or put the address in `feed-url.local`. A build with no address reads the public feed of `trust.json`, not this service.

The feed workflow (`.github/workflows/feed.yml`, `deploy/ci/README.md`) is the one writer of the public feed. The Docker service is the fallback of the public feed, and it is stopped. For a feed of your own, use the Docker service or the launchd job. Run the Docker service or the launchd job, never both, and do not run `make feed` while the service runs: two writers make two different feeds, and nothing warns you. `deploy/docker/README.md` step 4 shows how to rename the old database on the Mac, so that a launchd run or `make feed` stops at once. `deploy/docker/README.md` says how to change the port, the sources (a config folder of your own, `FLARE_PIPELINE_CONFIG_DIR`) and the NVD key (`.env`).

### Publish the feed every hour with launchd

Or install the pipeline as a launchd job. The steps are in `deploy/README.md`, sections 1 to 5. In short:

```sh
sudo mkdir -p /usr/local/bin
sudo install -m 0755 bin/flare-pipeline /usr/local/bin/flare-pipeline
cp deploy/launchd/com.flare.pipeline.plist ~/Library/LaunchAgents/
# Replace each /Users/YOU in the plist with your home folder, then:
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.flare.pipeline.plist
launchctl kickstart gui/$(id -u)/com.flare.pipeline   # first run now
```

The log is `~/Library/Logs/flare-pipeline.log`. To stop the job: `launchctl bootout gui/$(id -u)/com.flare.pipeline`.

### Upload the feed to Cloudflare R2 (optional)

The pipeline can copy the feed to an R2 bucket after each run, so that a CDN can serve it. It is off by default. A failed upload gives exit code 5 and the next run tries again; a bucket that is ahead gives exit code 6, and a file with other bytes gives 5; both need you, and the run says so. `deploy/README.md`, "Upload the feed to Cloudflare R2", has the config, the credentials file, and the commands `flare-pipeline upload` and `flare-pipeline upload --check`.

### Serve the feed over HTTP without Docker (optional)

```sh
bin/flare-pipeline serve --config ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

This serves the feed folder on `http://127.0.0.1:8787/` (`--addr` changes it). Stop it with Control-C. An app built with `FLARE_FEED_URL=http://127.0.0.1:8787/` reads the feed from there.

### Data sources and licenses

The feed holds converted and changed data of outside sources (OSV.dev and the databases that it collects, the CVE List, the NVD, CISA KEV, EPSS, SOFA, endoflife.date and others). Each publish writes `NOTICE.md` next to the manifest, and the upload sends it to the bucket. It names each source, what Flare takes from it, its license with a link, the copyright and credit lines, and the license of each shard: the `ubuntu-*` and `alpine-*` shards are CC BY-SA 4.0. The text is `internal/publish/NOTICE.md`, which the pipeline builds in. The app shows the same list in short form, with the NVD notice, in the Sources tab of Settings (`app/Sources/FlareKit/Settings/DataSources.swift`). When you add or remove a source, change both files: a Go test fails when their source names differ.

## 2. The app

### Build

```sh
make app
```

This builds the engine and the app into `build/Flare.app`. It prints the signing identity and the feed address that it built in:

- `feed: <url> (from FLARE_FEED_URL)`, `(from feed-url.local)` or `(from trust.json)`: the app reads the feed from that address. The script uses `feed_url` of `internal/feedtrust/trust.json` only when the other two give no address. With neither, it prints `feed: https://feed.flarescan.dev/ (from trust.json)`.
- `feed: development fallback: the local feed folder`: no address was given and `trust.json` has no URL. The app then reads the local feed folder. This does not occur while `trust.json` holds the public feed.

To build in an address, run `FLARE_FEED_URL=https://feed.example.org/ make app`, or put the address on the first line of `feed-url.local` in the repo folder (Git ignores it). `make notarize` needs an `https://` address, a "Developer ID Application" identity of the owner's team and the notary credentials, stored once with `xcrun notarytool store-credentials flare-notary --apple-id <apple id> --team-id <team id>`. It uploads the app to Apple, so run it only when you mean to.

A `make app` build can show the empty states of the panel on a Mac that has updates. Quit Flare first, because `open` gives no argument to an app that runs, then run `open /Applications/Flare.app --args -FlarePreview all-clear` (or `all-clear-ignored`, or `empty-tab`). This hides things only from what the app shows, for that launch; a normal launch shows the real results. A notarized or released build does not have it.

Every build embeds Sparkle (`Sparkle.framework` in `Contents/Frameworks`), but only a release build checks for updates: a local build has no update keys, so it shows no update line and no update controls.

### Install

```sh
make install
```

This quits Flare (`killall Flare`) and waits about 5 seconds until it exits. Then it removes `/Applications/Flare.app`, copies `build/Flare.app` there with new files and opens it. It does not build: run `make app` (or `make notarize`) first. When `build/Flare.app` is missing or is not a valid signed build, it stops before it quits Flare or removes anything. When Flare does not quit, it stops and changes nothing.

The same steps by hand: quit Flare (choose "Quit Flare" in the more menu (the "…" button) of the panel, press ⌘Q while the panel is open, or run `killall Flare`), then run:

```sh
rm -rf /Applications/Flare.app
ditto build/Flare.app /Applications/Flare.app
open /Applications/Flare.app
```

Do not copy the new app over the old one with `cp -R`. macOS keeps the code signature of each file in memory, and a new binary in an old file makes macOS stop the engine with "Code Signature Invalid" (the app then says that the scan stopped on signal 9). If this happens, run `make install`, or quit Flare and run the three commands above. A restart of the Mac also clears it.

If macOS blocks the app, open it from System Settings, Privacy & Security.

### First steps in the app

1. At the first launch, the welcome window opens while the first scan runs. Its pages say what Flare checks, let you choose the folders that hold your code, ask about notifications and offer to start Flare at login. The last page also has the agent access switch, which asks you before access goes on. You can skip each page, and "Back" goes to the page before. After it, Flare is in the menu bar. When the first launch is from the disk image, the welcome shows its Login page once more at the first launch from Applications, where start at login works.
2. Open Settings with the more menu (the "…" button) of the panel ("Settings…", or ⌘,). Settings shows in the right part of the panel, with five tabs in a strip at its top; each tab shows its settings in groups. "Done" at the bottom closes it:
   - **General:** the switch "Notifications" with the state of macOS notifications, the time of the daily summary, the switch "Scan when something changes" (on: Flare scans when the feed has new data, or when an app, a repo or Docker changes, and once a day; off: once a day and when you press Scan now), start at login, and "Appearance" ("System", "Light" or "Dark").
   - **Code Folders:** the folders that Flare scans for lock files and Dockerfiles, and the switch "Scan Git worktrees".
   - **Agent Access:** turn it on to let your local agent read the results, then pick your agent in "Connect an agent" to see its setup.
   - **Sources:** the data sources, their licenses and the NVD notice.
   - **About:** the version, the update controls of a release build and the contact link.

   The state of Flare itself is not in Settings. To see it, choose "Flare status" in the more menu of the panel. While Flare works fine, the bottom of the list shows no status line. When a line shows there (a warm or red lamp, or "Scanning…" during the first scan), a click on it opens the same view; when a message shows in its place, click the sentence of the message, or its "Learn more". The right part of the panel then shows the verdict ("Flare is working" or "Flare needs attention"), the last scan, the age of the vulnerability data, the feed (`Feed: ...`), the problems and what Flare did not check. Under it are "Copy the technical details", and "Scan Now" when a scan can help.
3. To keep Flare open beside another app, open the more menu of the panel and choose "Keep open in a window". The panel becomes a normal window with the same content, and Flare has a Dock icon while the window shows. A click on the menu bar icon then brings the window to the front. "Back to the menu bar" in the more menu of the window closes the window and opens the panel again; the red button only closes the window.
4. macOS asks about notifications on the Notifications page of the welcome window, when you press "Turn On Notifications". No launch asks. While notifications are off, the panel shows "Notifications are off" with a button that asks macOS, or that opens System Settings when you said no to macOS before. Flare records a notification as sent only while macOS allows its notifications.

## 3. Agent access (MCP)

Turn on agent access in the Agent Access tab of the app (or on the last page of the welcome window), or in a terminal with `/Applications/Flare.app/Contents/MacOS/flare-engine agent enable` (it asks you to type `yes`). Then print the config lines:

```sh
/Applications/Flare.app/Contents/MacOS/flare-engine agent setup
```

It prints the lines for Claude Code, Cursor, and Codex and the ChatGPT desktop app. For Claude Code (`--scope user` makes Flare work in every project, not only the one folder where you ran the line):

```sh
claude mcp add --scope user flare -- /Applications/Flare.app/Contents/MacOS/flare-engine mcp
```

`agent setup` does not print a line for Claude Desktop. For Claude Desktop, install the Flare Desktop Extension. Claude Desktop then shows the Flare icon for the server. The quickest way: in the Flare app, open Settings, Agent Access, pick "Claude Desktop" in "Connect an agent", and click "Connect to Claude Desktop". The app opens its copy of the extension with Claude Desktop, and Claude Desktop shows its own install dialog. The button is off, with a reason, when Claude Desktop is not installed or the app has no extension (a `swift run` build). The steps below do the same by hand.

1. `make app` builds the extension into `build/Flare.mcpb` (and puts a copy in the app). `make mcpb` builds only the extension.
2. If `~/Library/Application Support/Claude/claude_desktop_config.json` has a `flare` entry under `mcpServers`, remove that entry first. Otherwise Claude Desktop runs two Flare servers.
3. Double-click `build/Flare.mcpb`, or drag it into Claude Desktop, Settings, Extensions.

The extension holds no engine. It runs `/Applications/Flare.app/Contents/MacOS/flare-engine mcp`, so install the app first. A new app needs no new extension.

Without the extension, add this to `~/Library/Application Support/Claude/claude_desktop_config.json`, then quit and open Claude Desktop again. Claude Desktop then shows the letter "F" and not the Flare icon:

```json
{
  "mcpServers": {
    "flare": {
      "command": "/Applications/Flare.app/Contents/MacOS/flare-engine",
      "args": ["mcp"]
    }
  }
}
```

ChatGPT desktop, the Codex CLI and the Codex IDE extension share `~/.codex/config.toml`, so the Codex lines also connect the ChatGPT desktop app. In the ChatGPT app you can also use Settings, MCP servers, Add server, choose STDIO, command `/Applications/Flare.app/Contents/MacOS/flare-engine`, argument `mcp`, then restart ChatGPT. The Agent Access tab of the app shows this line with your path under the choice "Codex / ChatGPT", once the setup has loaded.

Point the agent to the installed app, not to `build/Flare.app`, so that `make clean` does not break it.

### A dry run of an agent

To see how well an agent fixes your urgent findings with the Flare tools, without a change to your repos, your app or your Flare data:

```sh
make dry-run                         # or: scripts/dry-run.sh --self-test
scripts/dry-run.sh --repo ~/dev/some-repo   # only the repos you name
```

It copies the Today repos and your Flare database into a run folder under `~/.flare-dry-run/runs/` (`FLARE_DRY_RUN_ROOT` sets another root; with your home folder as a code folder, use one under `~/Library`), builds the engine of this checkout, and starts a fresh Claude Code session (`claude -p`) in `<run>/work` that sees only a Flare server on the copy. The session's tools run in the Claude Code sandbox: they cannot write outside `<run>/work`, their temporary folder (`$TMPDIR`) is in `<run>/work/.cache/tmp` (through a short link in `/tmp` that the script removes at the end), a push cannot authenticate, and the network is limited to the package registries. First a self-test proves that (`ARGS=--no-self-test` skips it). Claude Code itself and your own Claude Code hooks are not in the sandbox, and they write their own state as in any session. At the end the script prints the paths of `work/report.md`, `work/problems.json` and `summary.json`, and proves that no file of your repos and nothing of your Flare database changed. Do not work in those repos during a run, and close the editors and git apps that have one open: any change fails the proof, also a safe one such as a commit or an editor that refreshes `.git/index`. The script then prints "ISOLATION PROOF FAILED"; check what changed before you trust the run. Read the report, then remove the copies with the `clean` command that it prints. A run costs tokens; `FLARE_DRY_RUN_BUDGET=<dollars>` sets a limit.

## 4. The engine in a terminal

The engine in the app is `/Applications/Flare.app/Contents/MacOS/flare-engine`. It is not on your `PATH`, so first make a short name for it:

```sh
alias flare-engine=/Applications/Flare.app/Contents/MacOS/flare-engine
```

Useful read-only commands:

```sh
flare-engine last          # the last saved scan (JSON), with no new scan
flare-engine settings      # agent access and code folders
flare-engine summary       # the daily summary of the last scan
```

`flare-engine sync --reset` deletes the stored feed data and the matches, then downloads the feed data again. The next scan takes longer. If it exits with code 3, a scan holds the lock: wait, then run it again. Use it when a scan says that the feed has another key than the stored feed, or to undo a move of the feed. A feed host that serves an older seq of the same feed for a short time, such as a CDN cache, needs no reset: Flare keeps the stored data and the scan says so. When the publisher starts the feed again at a lower seq, each scan says so until you run `flare-engine sync --reset`.

### Make a release

The owner makes a release with the Claude Code skill `/release` (`.claude/skills/release/SKILL.md`): it builds and notarizes the app, uploads the `.dmg` and the Sparkle release file to the bucket `flare-downloads`, and updates the "Release notes" link of the homepage. `docs/RELEASES.md` has the one-time steps, the procedure, the rerun after a failure, key rotation and the cache headers. Only the owner starts it.

## 5. Develop

```sh
make check        # Go (vet and race tests), Swift tests and the docs check
make test-go
make test-swift
```

`AGENTS.md` is the guide for work on this repo: the index of the sub-systems, the rules and the checks. Each sub-system folder has its own `AGENTS.md` with its details. `docs/DESIGN.md` holds the design philosophy and the product decisions that hold.

## License

Flare is under the MIT License (`LICENSE`). `CONTRIBUTING.md` says how to help, and `SECURITY.md` says how to report a vulnerability. The data of the feed keeps the license of each source (section 1, "Data sources and licenses").
