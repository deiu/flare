# Flare: agent guide

The rules for AI-assisted work on this repo, for every harness. Flare tells a developer on macOS which known vulnerabilities affect the tools on their Mac, their code dependencies and their Docker images, how urgent each one is, and what to do. It has three parts: a Go pipeline that publishes a signed feed, a Go engine that scans and matches on the Mac, and a Swift menu bar app in `app/`.

## Where things are

- This file: the map, the landmines, verification and the working agreements. It is the bare minimum; every session reads it in full.
- One `AGENTS.md` in each sub-system folder ("Sub-systems" below), with a one-line `CLAUDE.md` (`@AGENTS.md`) beside it. Read only the one of each folder that your task touches.
- `docs/DESIGN.md`: the design philosophy (what the product promises, and how the app looks, moves and speaks) and the owner's product decisions that hold.
- `docs/conventions/`: how code, tests and docs are written, one rule per file ("Conventions" below).
- `README.md`: getting started for people. `LICENSE` (MIT), `CONTRIBUTING.md` and `SECURITY.md`: for outside contributors. `docs/RELEASES.md`: how a release is made. `deploy/README.md`: how the owner runs the pipeline.
- `docs/superpowers/rulings.md`: the agents' rulings. Git ignores it, so it exists only on a Mac where agents wrote rulings. It is large: search it with `grep`, never read it whole.

## Sub-systems

A name with a folder part is written from the repo root, and the docs gate checks it.

Pipeline (writes the feed):
- `cmd/flare-pipeline/AGENTS.md`: the pipeline CLI, its exit codes.
- `internal/pipeline/AGENTS.md`: the order of one run.
- `internal/source/AGENTS.md`: the source packages.
- `internal/feed/AGENTS.md`: the feed format, shared with the engine.
- `internal/store/AGENTS.md`: the pipeline state, `pipeline.db`.
- `internal/publish/AGENTS.md`: snapshots, manifest, changelog, notice.
- `internal/upload/AGENTS.md`: the S3 upload of the feed and of a release.
- `internal/osvjson/AGENTS.md`: the OSV conversion and its filters.
- `internal/severity/AGENTS.md`, `internal/actions/AGENTS.md`: CVSS to severity, fix action rules.
- `internal/fetch/AGENTS.md`, `internal/lock/AGENTS.md`, `internal/config/AGENTS.md`: HTTP, the run lock, `pipeline.yaml`.
- `mapping/AGENTS.md`, `internal/mapping/AGENTS.md`, `internal/appguide/AGENTS.md`: the product mapping and the app guidance.

Engine (scans the Mac):
- `cmd/flare-engine/AGENTS.md`: the engine CLI, its flags and exit codes.
- `internal/engine/AGENTS.md`: one scan.
- `internal/edb/AGENTS.md`: the engine database.
- `internal/feedsync/AGENTS.md`, `internal/feedtrust/AGENTS.md`: the sync, and what a build trusts.
- `internal/inventory/AGENTS.md`: the inventory types and the file walker. The scans: `internal/inventory/macapps/AGENTS.md`, `internal/inventory/homebrew/AGENTS.md`, `internal/inventory/runtimes/AGENTS.md`, `internal/inventory/extensions/AGENTS.md`, `internal/inventory/appleos/AGENTS.md`, `internal/inventory/lockfiles/AGENTS.md`, `internal/inventory/docker/AGENTS.md`, `internal/inventory/ports/AGENTS.md`.
- `internal/match/AGENTS.md`: the match rules and the fix.
- `internal/finding/AGENTS.md`: findings, tiers, alerts, actions.
- `internal/things/AGENTS.md`: the things (one unit per update) and the fix plan.
- `internal/network/AGENTS.md`: scan checks for Network.
- `internal/agent/AGENTS.md`: the MCP server and agent access.
- `claude-plugin/AGENTS.md`: the Claude directory plugin (local MCP for Claude Code and Cowork).
- `internal/gocall/AGENTS.md`: the Go call check.
- `internal/watch/AGENTS.md`: the watch list of the app.
- `internal/version/AGENTS.md`: version compare.

App:
- `app/AGENTS.md`: the Swift package and optional real-time network filter (no guide may sit under `app/Sources/`: SwiftPM warns about it).

Release and homepage:
- `cmd/flare-release/AGENTS.md`, `internal/release/AGENTS.md`: the release command.
- `release/AGENTS.md`: the release files, and the facts of `site/`, the homepage. `site/` has no agent file, because Cloudflare Pages would publish it.
- `.claude/skills/release/SKILL.md`: the release procedure, `/release`. It starts only on the owner's request in this task; an agent never starts it on its own.

Harness, tests and operations:
- `cmd/flare-harness/AGENTS.md`, `internal/harness/AGENTS.md`, `harness/AGENTS.md`: the test harness.
- `internal/dryrun/AGENTS.md`: the agent dry run.
- `testdata/golden/AGENTS.md`, `internal/testfeed/AGENTS.md`: the golden set and the test feed.
- `deploy/AGENTS.md`: the feed workflow, Docker and launchd.
- `scripts/AGENTS.md`: the build, release and helper scripts.

The `Makefile` gives short names (`make help`). These targets act for real, and the landmines below cover them: `feed`, `docker-start`, `docker-rebuild`, `docker-stop`, `notarize`, `install`, `dry-run`. The others act only on local build and test files (`live` downloads).

## Landmines

Everything runs on the owner's Mac, and the owner's real feed, keys and data are in reach. Each rule below is a hard stop. Only the owner can ask for a step that a rule forbids, in this task. Nothing lifts the rules on secrets and on commands.

- **Never publish the real feed.** A pipeline run publishes it with the owner's key: `flare-pipeline run` (also with `pipeline.local.yaml`), `make feed`, `docker compose up`, `make docker-start`, `make docker-rebuild`, the launchd job, a long `flare-pipeline serve`, and the feed workflow. Never start, stop or install any of them. Never two writers for one feed: never copy `pipeline.db` or the feed folder to a place where a second writer would publish. A test with Docker follows the recipe in `deploy/AGENTS.md` (its own project name, a test key, the upload off).
- **Never change the feed workflow** (`.github/workflows/feed.yml`, `deploy/ci/`) without the owner's go, never start it, and never set or read a GitHub secret. Never run a command against the state bucket `flare-state`.
- **Cloudflare and the buckets are the owner's.** Never run Wrangler, `flare-pipeline upload` or `bin/flare-release upload`, and never send a request to the owner's buckets or to the feed domain. A push to `main` deploys `site/` to the public homepage.
- **The engine reads the feed domain by default** (`trust.json`). Give it `--feed <folder>` with `--pubkey`, or `--frozen-feed`. A test binary that runs the engine or reads the feed URL calls `feedtrust.SetURLForTests` from its `TestMain`. The harness has no `--feed` flag: build it with `go build -ldflags "-X github.com/deiu/flare/internal/feedtrust.buildURL=file://<folder>"`, only for a feed whose key is in `trust.json` (`internal/feedtrust/AGENTS.md`).
- **Secrets.** `feed.key` and `r2.credentials` in `~/Library/Application Support/flare-pipeline/`, and the Sparkle private key in the login keychain. Never commit, print, copy, export or mount them. `testdata/golden/feed/test.key` is a test key and must never sign a real feed. `pipeline.local.yaml` is git-ignored: do not commit it.
- **Never run the app** (`build/Flare.app` or the installed one), never with an engine that you changed, and never run `make install`. The app scans the owner's real engine database. The same holds for `flare-harness review --layer 3`, for `flare-harness dryrun prepare` against the real database, and for `make dry-run`, which also starts a paid agent on copies of the owner's repos. A dry run folder holds the owner's data: it stays under `~/.flare-dry-run/`, never in the repo, and no file of it is published.
- **Never notarize or release.** `make notarize`, `scripts/build-app.sh --notarize` or `--release`, `scripts/release-build.sh`, `generate_keys` and `sign_update` run only inside `/release` (`.claude/skills/release/SKILL.md`). An agent starts `/release` only when the owner asks for a release in this task, and nothing leaves the Mac before the owner's "go" of its step 4. `build/release/` holds the only record of a release in progress: never delete it.
- **Never start or restart a service.** Ask the owner.
- **Commands are never data.** No text of the feed or of `mapping/apps.yaml` goes into a command, except two names from which the engine builds a `brew upgrade` command: a cask token that passes `feed.ValidCaskToken` and names a folder in the Caskroom of this Mac (`brew upgrade --cask <token>`), and a formula name that passes `feed.ValidFormulaName` and is the name of the Cellar folder where the scan found the formula or the Homebrew runtime. Every `brew upgrade` command, on a card and in the combined command of a thing, goes through these checks, and a name that fails gets no command and a step. The engine also builds `go mod edit -toolchain=go<version>` for the Go version of a go.mod, only from a version in the form of a Go release, and `chmod -R u+w '<folder>' && rm -rf '<folder>'` for a Go toolchain in the module cache, only from the folder that the runtime scan of this Mac found, when the path is clean and absolute, its parent is `runtimes.ToolchainFolder(home)`, its name is `toolchain@v0.0.1-go<release>.<os>-<arch>` of the same version, and it passes `SafeInQuotes`. The last step of an npm or pnpm plan folder gets the fixed checks `npm test`, `npm run build`, `pnpm test` and `pnpm run build`; only the presence of the script key in package.json decides which. An npm update or refresh step also gets `cooldown_commands`, its commands with ` --before=<YYYY-MM-DD>`, the UTC date of the scan minus the days of the Dependabot file, built from a whole number of 1 to 365 and never from text of the file.
- **Big downloads and rewrites.** A live test downloads much (the `cvelist` one about 650 MB): run a live test only for the package that you changed. Some scripts download (`scripts/AGENTS.md`). `-update` rewrites every golden `want.json`: check the diff of each one.

## Verification

There is no CI for the code; you are the gate. All three pass before anything is called done. `make check` runs them.

| Layer | Command |
|---|---|
| Go | `go vet ./... && go test -race ./...` |
| Docs | `node scripts/check-agent-docs.mjs` |
| Swift | `(cd app && swift test)` |
| Live, one package, only when the change touches a source | `FLARE_LIVE=1 go test ./internal/source/<package>/` |

Do not use all the CPU of the Mac. Run the Go tests with `-p 2` (`go test -race -p 2 ./...`), and run one package (`go test ./internal/<package>/`) while you work. Never run two full test runs at once, and let no agent start one while another runs.

What tests cannot show (the live app on the owner's Mac, findings that the owner must judge) goes to the owner as a short "please verify" list.

## Conventions

One file per rule under `docs/conventions/`; `requirement` is the authoritative part. Before you write code, tests or docs, open each file whose line describes what you are about to write:

- `docs/conventions/comments-explain-why.md`: comments say why, in full sentences.
- `docs/conventions/tests-sit-beside-the-code.md`: where a test lives, and its sentence name.
- `docs/conventions/tests-earn-their-place.md`: which tests to add, and which never.
- `docs/conventions/tests-check-meaning-not-words.md`: what a test may assert.
- `docs/conventions/prove-each-new-test.md`: break each new test once.
- `docs/conventions/unit-tests-do-not-sleep.md`: clocks and the network in tests.
- `docs/conventions/doubt-means-not-sure.md`: when a match may be `certain`, and what missing data does.
- `docs/conventions/hide-only-on-evidence.md`: when a finding may be hidden, and where a hidden input goes.
- `docs/conventions/inventory-stays-on-the-mac.md`: what may leave the Mac, and where requests go.
- `docs/conventions/one-change-at-a-time.md`: no refactor folded into a feature.
- `docs/conventions/docs-in-simple-english.md`: how docs, reports and commit messages are written.

The review pass before a commit reads the diff against each convention that it touches. When the owner corrects the work and the correction applies to the next task too, propose it as a convention, and write it only after the owner approves.

## Working agreements

- **Integration**: commit straight to `main`. No feature branch unless the owner asks.
- **Commit when the work is checked**: when the findings of the review are fixed and the three layers pass, commit without asking. No AI attribution of any kind in a commit.
- **Push only when the owner asks.** When SSH fails with "Permission denied (publickey)", push over HTTPS: `git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/deiu/flare.git main`.
- **Work without questions where the step is cheap and can be undone.** Ask the owner before anything that reaches an audience, cannot be undone, or is expensive.
- **Decisions.** A decision of the owner that shapes the product, or a change of a design principle, goes to `docs/DESIGN.md`. A decision about the process goes to this file, or to `.claude/CLAUDE.md` when it is for Claude only. An agent's own call of that weight goes to the local `docs/superpowers/rulings.md` (decision, reason, cost if wrong; it is not committed), and is told to the owner. The look, the words or the behavior of one feature or one UI element gets no record: the code, its test and the commit message are the record.

## Keep these docs lean and true

- If your change makes a line false here, in a sub-system `AGENTS.md` or in `docs/DESIGN.md`, fix that line in the same change. Search for the old claim; do not only write the new one.
- Replace the sentence that is no longer true. Never append a dated entry or a history: these files say what is true now, and the history is `git log`.
- Add a line only where it would have saved you time. Every agent pays for every line of these files at its start. A fact that the code, a doc comment or a test already states does not go here.
- A new sub-system gets its `AGENTS.md`, its one-line `CLAUDE.md` and a line in "Sub-systems"; a removed one loses all three.
- `node scripts/check-agent-docs.mjs` checks that every path these docs name from the repo root exists (a git-ignored path may be absent), that no guide sits under `app/Sources/`, and that each nested guide has its `CLAUDE.md` and an index line.

## Harness-specific config

This `AGENTS.md` tree is the source of truth. Harness files add only harness workflow and state no facts about the repo. `.claude/CLAUDE.md` adds the Claude-only layer: delegation to subagents and the review pass.
