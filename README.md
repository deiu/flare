# Flare

Flare is a menu bar app for developers on macOS. It tells you which known vulnerabilities affect the tools on your Mac, the dependencies in your code and your Docker images, how urgent each one is, and what to do.

- On the Mac: macOS, the apps, Homebrew packages, language runtimes, and the extensions of browsers, VS Code and Cursor.
- In your code: the lock files in the folders that you choose. Flare reads npm, Yarn and pnpm lock files, Python requirements files, Poetry, uv and Pipfile locks, and Go modules. For Go, it also checks if your code calls the vulnerable function.
- In Docker: the images that you use, and the base images of your Dockerfiles.

Each finding comes with an urgency and the steps or the command to fix it. A flaw that attackers already use is more urgent, and so is one in a tool that other machines can reach over the network. Flare never runs a fix itself.

## Install

Flare needs macOS 15 or later on Apple silicon.

The simplest way is the release from the homepage. It is signed with a Developer ID and notarized by Apple, so macOS opens it with no warning.

1. Go to [flarescan.dev](https://flarescan.dev) and download `Flare.dmg`.
2. Open it and drag Flare to the Applications folder.
3. Open Flare from Applications.

Flare checks for a new version every hour and tells you when one is ready. You can also check in Settings, About.

To build the app yourself instead, see "Build from source" below. A build of your own does not update itself.

## Get started

At the first launch, a welcome window opens while the first scan runs. In it you choose the folders that hold your code, turn on notifications, choose to start Flare at login, and turn on agent access if you want it. You can skip each page and change everything later.

After that, Flare lives in the menu bar. Click its icon to open the panel: the list of updates is on the left, and the fix of the selected update is on the right. The "…" menu of the panel has Settings (⌘,), the status of Flare, and "Keep open in a window".

## Use Flare with an agent (MCP)

Flare has an MCP server, so a local agent can read your findings and fix them. Turn on agent access in Settings, Agent Access. The app asks you before it turns access on, and the tab shows the setup for Claude Code, Claude Desktop, Cursor, Codex and the ChatGPT desktop app.

For Claude Code you can add the server by hand:

```sh
claude mcp add --scope user flare -- /Applications/Flare.app/Contents/MacOS/flare-engine mcp
```

Or install the Claude plugin in `claude-plugin/` (Claude Code and Cowork on the Mac). It starts the same engine through a small launcher. Chat on claude.ai does not run that local server.

For Claude Desktop, click "Connect to Claude Desktop" in the same tab. It installs the Flare Desktop Extension. If `~/Library/Application Support/Claude/claude_desktop_config.json` already has a `flare` entry under `mcpServers`, remove it first, or Claude Desktop runs two Flare servers. Without the extension, that entry is the other way to connect: the command `/Applications/Flare.app/Contents/MacOS/flare-engine` with the argument `mcp`.

In a terminal, `/Applications/Flare.app/Contents/MacOS/flare-engine agent setup` prints the setup lines for each agent. Point an agent at the app in `/Applications`, not at `build/Flare.app`, which `make clean` removes.

## Privacy

Flare downloads a signed feed of vulnerability data and does the matching on your Mac. It sends no names or versions of your apps, tools or packages. It downloads only the parts of the feed that it needs, so the feed host can see which parts an IP address downloaded.

## For developers

### How it works

The pipeline (`flare-pipeline`, Go) downloads the vulnerability sources and publishes a signed feed of static files. A GitHub workflow runs it two times a day for the public feed, `https://feed.flarescan.dev/`.

The engine (`flare-engine`, Go) downloads the feed, scans the Mac and matches what it finds. The app runs it, and you can run it in a terminal too.

The app (`Flare.app`, Swift) lives in the menu bar and shows the results.

The feed comes from OSV.dev and the databases that it collects, the CVE List, the NVD, CISA KEV, EPSS, SOFA, endoflife.date and others. Each source keeps its own license; the Sources tab of Settings lists them, and `internal/publish/NOTICE.md` has the full notice.

### Build from source

You need:

- macOS 15 or later, Git, and Go 1.26.3 or later.
- Xcode 16.4 or later, or its Command Line Tools, with Swift 6.1 or later.
- Node, only for the docs check.
- An "Apple Development" signing identity, if you want the app to turn on agent access and set the code folders by itself. Without one, the app is signed ad hoc, and you use `flare-engine agent enable` and `flare-engine folders set <folder>` in a terminal.

Build and install:

```sh
make app       # builds build/Flare.app, with the engine inside
make install   # quits Flare, replaces /Applications/Flare.app and opens it
```

`make app` prints the feed address that it built in. With no setting, it is the public feed. To use another feed, run `FLARE_FEED_URL=<url> make app`, or put the address on the first line of `feed-url.local` (Git ignores it).

To install by hand, quit Flare, remove `/Applications/Flare.app`, then copy the new app with `ditto`. Do not copy it over the old app with `cp -R`: macOS keeps the code signature of each file in memory, and then stops the engine with "Code Signature Invalid".

A local build has no update keys, so it never checks for updates.

`make help` lists every short command.

### The engine in a terminal

```sh
alias flare-engine=/Applications/Flare.app/Contents/MacOS/flare-engine
flare-engine last        # the last saved scan, as JSON
flare-engine settings    # agent access and code folders
flare-engine summary     # the daily summary of the last scan
```

`flare-engine sync --reset` deletes the stored feed data and downloads it again. Use it when a scan says that the feed has another key than the stored feed.

### Run your own feed

The app trusts only the public keys in `internal/feedtrust/trust.json`. A feed that you publish needs a key of your own:

```sh
make pipeline
mkdir -p ~/Library/Application\ Support/flare-pipeline
cp pipeline.example.yaml ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
bin/flare-pipeline keygen --config ~/Library/Application\ Support/flare-pipeline/pipeline.yaml
```

Put the content of `feed.key.pub` in the `keys` list of `trust.json` before you build the app. Never put `feed.key` in Git.

`make feed` reads `pipeline.local.yaml` in the repo folder, which Git ignores. Put in it only the keys that you want to change, for example `osv_ecosystems: [npm, PyPI, Go, Debian, Alpine]`. Every other key keeps its default, so it uses the same database, feed folder and key as a Docker or launchd job; give both the same `osv_ecosystems`. Publish with `make feed FULL=1` the first time (about 25 minutes), and `make feed` after that.

To read that feed from the app, build it with `FLARE_FEED_URL=file:///Users/<you>/Library/Application%20Support/flare-pipeline/feed make app`. The pipeline must then run on the same Mac.

To publish every hour, run the pipeline in Docker or as a launchd job, never both: two writers make two different feeds. `deploy/README.md` has the steps for both, the upload to Cloudflare R2, and how to serve the feed on this Mac.

### Develop

```sh
make check   # Go vet and race tests, Swift tests and the docs check
```

`AGENTS.md` is the map of the repo and its rules, and each folder has its own `AGENTS.md` with the details. `docs/DESIGN.md` holds the design principles and the product decisions. `CONTRIBUTING.md` says how to help, and `SECURITY.md` says how to report a vulnerability.

The maintainer makes the releases (`docs/RELEASES.md`).

## License

Flare is under the MIT License (`LICENSE`). The data of the feed keeps the license of each source.
