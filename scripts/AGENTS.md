# scripts: build, release and helper scripts

Each script checks its inputs and says what it refuses; read the script for the full list. This file holds the reasons and the rules that the code does not make plain. The `*_test.go` files test the scripts with fake tools only. Several scripts are for the owner alone, or send a request: the root Landmines list them.

## `build-app.sh`: build `build/Flare.app`

- It installs and launches nothing. It puts `build/Flare.mcpb` (from `scripts/build-mcpb.sh`), `LICENSE` and `app/Resources/THIRD_PARTY_NOTICES.txt` into the bundle before the signing, so the signature covers them.
- Sparkle: `Sparkle.framework` goes into every build. Its inner parts are signed one by one in the order of Sparkle's "Sandboxing and code signing", then the framework, the engine, the optional Network filter and the app. Never `--deep`.
- Signing: the first "Apple Development" identity, else ad hoc, always with the hardened runtime. An ad hoc build needs the entitlement `com.apple.security.cs.disable-library-validation` to load Sparkle, and prints `library validation: off`. A build with an identity, or `--notarize`, must never carry it, and the script refuses one that does.
- Both `FLARE_APP_PROFILE` and `FLARE_FILTER_PROFILE` opt the build into the Network filter. `scripts/network-bundle.py` checks the profiles before it stages the system extension. No profiles means scan only. See `docs/RELEASES.md`.
- Feed URL: `FLARE_FEED_URL`, else the git-ignored `feed-url.local`, embedded with `-ldflags -X` on `internal/feedtrust`. With neither, it only prints and checks `feed_url` of `internal/feedtrust/trust.json`, because the engine reads that file itself. `--notarize` refuses an empty or non-`https://` URL.
- Version: the newest tag `v<x.y.z>`, else 0.0.0 (`scripts/app-version.sh`); the build number is the commit count. The engine is built with `-s -w` in the one `-ldflags` that holds the `-X` value (owner decision, 2026-11-16).
- Only a build with no option gets `-Xswiftc -DFLARE_PREVIEW` (the empty state preview of `app/AGENTS.md`), on every `swift build` call, also `--show-bin-path`. Tested by `scripts/appplist_test.go`.
- `--release <x.y.z>` implies `--notarize`. Only a release build gets the five Sparkle update keys (`scripts/app-plist.sh`; `SUEnableAutomaticChecks` is false, because the app runs its own probe, R791), so a local build never checks for updates. After the signing and before any upload to Apple it refuses when `HEAD` changed or the tree has changes (no test: it needs a fake `swift` and `codesign`).

## `release-build.sh <x.y.z>`: the build of a release

- Run only by the owner's `/release`. Every file goes into the git-ignored `build/release/<x.y.z>/`.
- It refuses a tree with changes, so `FlareCommit` is never `-dirty`. It refuses a folder that holds `appcast.xml`: a prepared release goes to the upload, never to a new build. A folder with no `appcast.xml` is built again; its old `.dmg` and certificate go first, and `notes.txt` (which the skill writes) stays.
- It uses the Sparkle `sign_update` in a `bin/` folder under `app/.build/artifacts`, never the one in `old_dsa_scripts/`, with `--account <ed_account>` of `release/config.json`, so a rotated key signs. It stops when the printed length is not the file size.
- `BUILD_APP`, `FLARE_RELEASE` and `SIGN_UPDATE` replace the tools for tests only (`scripts/release_test.go`).

## `make-dmg.sh <app> <out.dmg>`: the release disk image

- Its one request is the download of dmgbuild and its packages from PyPI through `uv`, every hash pinned in `app/Resources/dmg/requirements.txt`, with `--no-config` so that no uv config file of the Mac changes the index. It uses a Python 3.10 or later that uv does not download. It signs and uploads nothing.
- `app/Resources/dmg/settings.py` has no `hide_extensions`: Finder information on the app breaks `codesign --verify --strict`, which the engine's parent check needs.
- It checks the mounted copy with `mtree` (not `diff -r`, which skips the folders behind the links of `Sparkle.framework`) and with `codesign --verify --strict` when the source passes it.
- An interrupt during dmgbuild can leave dmgbuild's writable image attached at `/Volumes/Flare`, or a `.temp…` file next to the output; the script does not clean those.
- `app/Resources/dmg/background.svg` is the picture (no words), rendered to `background.png` with `rsvg-convert -z 2` and marked 144 DPI with `sips`.

## `build-mcpb.sh`: the Claude Desktop Extension

Builds `build/Flare.mcpb` (an MCP Bundle) from `app/Resources/mcpb/manifest.json` and the launcher `claude-plugin/server/flare-mcp` (shared with the Claude directory plugin), so that Claude Desktop shows the Flare icon. The bundle holds no engine: the entry point runs `/Applications/Flare.app/Contents/MacOS/flare-engine mcp` with `exec`, so the extension never runs an older engine than the app. `npx -y @anthropic-ai/mcpb@2.1.2 validate build/mcpb` checks it (a download). It installs, opens and runs nothing.

## Icons and pictures

- `make-app-icon.sh`: writes the app icons from the master `app/Resources/AppIcon-1024.png`. Run it only after a new master, and commit what it writes.
- `extract-panel-flare.py`: takes the flare and smoke from the master without the tile and writes `app/Sources/FlareKit/Views/PanelFlareData.swift`. After a new master, check the mask in the script and the panel renders in both schemes.
- `extract-icons.py`: cuts the master out of the owner's design image `app/Resources/icon-design.png` and writes the menu bar glyph masks into `app/Sources/FlareKit/Views/MenuGlyphData.swift`. Its numbers were measured on that image, so run it only for a new design image or a change to the traced glyph, then run `make-app-icon.sh`. Command: `uv run -q --with pillow --with numpy python -I scripts/extract-icons.py app/Resources/icon-design.png`.
- `embed-art.py`: writes the text of `app/Resources/art/all-clear.svg`, the all clear illustration that the owner edits, into `app/Sources/FlareKit/Views/AllClearArtData.swift`. Run it after each edit of the file: `python3 -I scripts/embed-art.py`. A test fails while the two differ.
- `make-share-image.py`: writes the same preview to `site/images/share.png` and `docs/github-social-preview.png`, and makes `site/images/apple-touch-icon.png`. Run it after a change to the list picture or the words: `uv run -q --with pillow python -I scripts/make-share-image.py`. GitHub needs a manual upload when the preview changes.

## Other scripts

- `app-plist.sh` writes the version keys and `NSUserNotificationAlertStyle` (`alert`, in every build), and the Sparkle keys for a release only. `app-version.sh` prints the version of a build. Tested by `scripts/appplist_test.go`.
- `dry-run.sh`: the agent dry run (`make dry-run`; only the owner starts it). It runs `flare-harness dryrun prepare`, writes `<run>/settings.json` (the Bash sandbox with no escape hatch, the network limited to the package registries, writes only in the run, the agent's temporary folder in the run through `CLAUDE_CODE_TMPDIR`, and `denyWrite` on `/tmp/claude-<uid>` and `/tmp/claude`), starts a fresh `claude -p` with only the sandbox MCP server, then runs `finish` (exit 2: the isolation proof failed). It never cleans. `--self-test` (the default; `--no-self-test` skips it) first proves with six short `claude -p` calls that the sandbox refuses and allows what it should; it removes only a temporary folder that it made. `--prepare-only` stops before the agent. `FLARE_DRY_RUN_ROOT` sets the root. Tested by `scripts/dryrun_test.go` with a fake `claude`. `FLARE_DRY_RUN_BUDGET=<dollars>` sets a cost limit for the agent.
- `app-fixture.sh`: writes the app's fixtures from a real `flare-engine scan` of golden layer 1 inputs and the test feed (`scripts/build-test-feed/`), with a temp data folder. `docker-output.json` comes from `TestWriteTheAppDockerFixture` with `FLARE_WRITE_FIXTURE=1`, because the CLI never fakes Docker.
- `docker-guard.sh`: the checks of `make docker-start` and `make docker-rebuild`; it starts no service. It fails closed on a loaded launchd job (any `launchctl print` code other than 113). `LAUNCHD_DOMAIN` is for a test only. It looks into the volume and checks the config folder only when the volume exists and `NEW_FEED` is not 1.
- `check-agent-docs.mjs`: the docs gate (root "Verification").
- `third-party-notices/`: writes `app/Resources/THIRD_PARTY_NOTICES.txt`, the license files of the engine's modules, the Go runtime and Sparkle. Run `go run ./scripts/third-party-notices` after a change of `go.mod` or of the Sparkle pin, after one `swift build`. `scripts/notices_test.go` fails while the module part is not current.
