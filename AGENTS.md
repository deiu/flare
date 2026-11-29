# Flare: agent guide

A guide for AI-assisted work on this repo, whatever harness reads it. Flare
tells a developer on macOS which known vulnerabilities affect the tools on
their Mac, the dependencies in their code and their Docker images, how urgent
each one is, and what to do. It has three parts: a Go pipeline that collects
the sources and publishes a signed feed (built), a Go engine that syncs the
feed, scans the Mac and matches on the Mac (built; live QA pending), and a Swift menu bar app
(stages 1, 3 and 4 built, and the two-part panel in place of the popover since 2026-11-29, waiting for the owner's live check; in `app/`). Everything runs on the owner's Mac for now.

## How instructions are organized

- This file: the index of the sub-systems, the landmines, verification and
  the working agreements. Every session reads it in full.
- One `AGENTS.md` in the folder of each sub-system ("Sub-systems" below):
  what it is, its entry points, commands and exit codes, its data, its
  safety rules and the facts that the code does not make plain. Read the one
  of each folder that your task touches. Each has a `CLAUDE.md` beside it
  that holds only `@AGENTS.md`, so Claude Code loads it too.
- `README.md`: the getting started guide for people (publish the feed, build
  and install the app, set up agent access). Keep it true when a command or a
  step changes.
- `docs/conventions/`: the code conventions, one rule per file ("Conventions"
  below).
- `docs/DECISIONS.md`: where the work is, the owner decisions, the decisions
  that wait for the owner, and how to continue on another Mac. Read it right
  after this file in a new session.
- `TODO.md`: the work that is left and the build notes of a running plan.
  Read it after `docs/DECISIONS.md`.
- `docs/superpowers/specs/` (the approved designs), `docs/superpowers/plans/`,
  `docs/superpowers/rulings.md` (every ruling made during a build, with its
  reason and its cost if wrong; it holds the history and the R-numbers that
  the sub-system files leave out) and `docs/superpowers/reports/` (live run
  numbers). These are dated records; do not rewrite them to match later code.
- `deploy/README.md` and `deploy/docker/README.md`: how the owner installs the
  pipeline with launchd or Docker.
- `docs/RELEASES.md`: how a release is made (`/release`), the owner's steps,
  key rotation and the Sparkle facts. Keep it true when a step changes.
- `docs/diagrams/`: architecture diagrams as HTML pages. Update one when its
  part of the system changes.
- `docs/design/ui/README.md`: the UI design talk for the app.
- `docs/QA.md`: the live QA plans, one section for each live check, the
  owner's "please verify" lists and the decisions that wait for the owner.

## Sub-systems

In these files, a name with a folder part from the repo root (`internal/feed/`) is written from the repo root, and the docs gate checks it. Other names, such as a bare file name or a folder-relative name, are relative to the guide's own folder (in `app/AGENTS.md`, to the folder of its section), and the gate does not check them.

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
- `internal/agent/AGENTS.md`: the MCP server and agent access.
- `internal/gocall/AGENTS.md`: the Go call check.
- `internal/watch/AGENTS.md`: the watch list of the app.
- `internal/version/AGENTS.md`: version compare.

App:
- `app/AGENTS.md`: the Swift package, with one section for each folder under `app/Sources/` (no guide may sit there: SwiftPM warns about it).

Release and homepage:
- `cmd/flare-release/AGENTS.md`, `internal/release/AGENTS.md`: the release command.
- `release/AGENTS.md`: the release files, and the facts of `site/`, the homepage. `site/` has no agent file, because Cloudflare Pages would publish it.
- `.claude/skills/release/SKILL.md`: the owner's `/release` and `/release rotate`, the ten steps of spec 6. It has `disable-model-invocation: true`, so only the owner starts it.

Harness, tests and operations:
- `cmd/flare-harness/AGENTS.md`, `internal/harness/AGENTS.md`, `harness/AGENTS.md`: the test harness.
- `internal/dryrun/AGENTS.md`: the agent dry run.
- `testdata/golden/AGENTS.md`, `internal/testfeed/AGENTS.md`: the golden set and the test feed.
- `deploy/AGENTS.md`: the feed workflow (`.github/workflows/feed.yml`, `deploy/ci/`), Docker (`Dockerfile`, the compose files, `deploy/docker/`) and launchd.
- `scripts/AGENTS.md`: the build, release and helper scripts.

The `Makefile` gives short names for builds and tests (`make help`). Some
targets act for real, and the Landmines name them: `feed` (one run, `FULL=1`
adds `--full`), `docker-start` and `docker-rebuild` (after
`scripts/docker-guard.sh`; `FLARE_PROJECT` sets the project, default
`flare`, and only `NEW_FEED=1` starts on an empty volume), `docker-stop`,
`notarize`, `install` (quits Flare, replaces `/Applications/Flare.app` with
`build/Flare.app`, opens it; it does not build) and `dry-run`. `docker-build`,
`release-tool`, `app` (with `build/Flare.mcpb`), `mcpb` and `site-images`
(test data only) only build. `make live PKG=<package>` runs one live test. No other target runs the
launchd job or the app, or installs anything.

## Landmines

- **Never** start, stop or install the launchd job, and never start a long
  `flare-pipeline serve`. The owner runs them (`deploy/README.md`).
- **`docker compose up` publishes the real feed.** With the owner's key (the
  default secret) and the volume `flare_feed-data`, the `pipeline` service
  publishes the owner's feed, and next to the launchd job it is a second
  writer. Never start it, and never run `docker compose run` or `exec` without
  `-p flare-test` and a test `FLARE_SIGNING_KEY`. An agent may build the
  image, and may run one-off containers only with `-p flare-test` (so the
  volume is `flare-test_feed-data`) and `FLARE_SIGNING_KEY` set to a test key
  in the scratchpad. Remove those containers and volumes after
  (`docker compose -p flare-test down --volumes`), and the
  `flare-test-pipeline` and `flare-test-feed` images with `docker rmi`.
- **`.env` in the repo folder applies to every compose command there**, also
  to a `-p flare-test` test. It may set `COMPOSE_FILE` (with the upload
  override), `FLARE_PIPELINE_CONFIG_DIR` (upload on) and
  `FLARE_R2_CREDENTIALS`, so a test container could upload a test feed to the
  owner's public bucket. A test sets in its shell (the shell wins over
  `.env`) `COMPOSE_FILE=docker-compose.yml` (plus its own override files),
  `FLARE_PIPELINE_CONFIG_DIR` to a folder whose `pipeline.yaml` is a test
  config with the upload off, and, only when it needs the upload override,
  `FLARE_R2_CREDENTIALS` to a fake file in the scratchpad. Or it runs in a
  worktree, which has no `.env`.
- **`make docker-start` and `make docker-rebuild` publish the real feed**
  with the owner's key. Agents never run them with the default project, and
  run `make docker-stop` only when the owner asks. A test uses its own
  project name (`FLARE_PROJECT`), a test `FLARE_SIGNING_KEY`, a
  `FLARE_FEED_PORT` other than the owner's (8787 by default; `.env` may set
  another), the shell values of the `.env` bullet above, and a `COMPOSE_FILE`
  that adds an override that limits the run (else it is a full run of every
  source). Set `LAUNCHD_JOB` to another label only to see the refusal. A
  volume made with `docker volume create` is not removed by
  `down --volumes`; remove it with `docker volume rm`.
- **Commands are never data.** No text of the feed or of `mapping/apps.yaml`
  goes into a command, except two names from which the engine builds a
  `brew upgrade` command: a cask token that passes `feed.ValidCaskToken` and
  names a folder in the Caskroom of this Mac (`brew upgrade --cask <token>`),
  and a formula name that passes `feed.ValidFormulaName` and is the name of
  the Cellar folder where the scan found the formula or the Homebrew runtime.
  Every `brew upgrade` command, on a card and in the combined command of a
  thing, goes through these checks, and a name that fails gets no command
  and a step. The engine also builds `go mod edit -toolchain=go<version>`
  for the Go version of a go.mod, only from a version in the form of a Go
  release, and `chmod -R u+w '<folder>' && rm -rf '<folder>'` for a Go
  toolchain in the module cache, only from the folder that the runtime scan
  of this Mac found, when the path is clean and absolute, its parent is
  `runtimes.ToolchainFolder(home)`, its name is
  `toolchain@v0.0.1-go<release>.<os>-<arch>` of the same version, and it
  passes `SafeInQuotes`. The last step of an npm or pnpm plan folder gets the
  fixed checks `npm test`, `npm run build`, `pnpm test` and `pnpm run build`;
  only the presence of the script key in package.json decides which. An npm
  update or refresh step also gets `cooldown_commands`, its commands with
  ` --before=<YYYY-MM-DD>`, the UTC date of the scan minus the days of the
  Dependabot file, built from a whole number of 1 to 365 and never from text
  of the file.
- **Secrets**: `feed.key` in `~/Library/Application Support/flare-pipeline/`
  signs the feed, and `r2.credentials` there writes the public bucket. Never
  commit them, never print them, never copy them into the repo, and never
  mount them into a test container. `testdata/golden/feed/test.key` is a
  committed test key; it must never sign a real feed.
- **Never two writers for one feed.** `pipeline.db`, the feed folder and the
  cache are made by the first `run --full`. Never copy `pipeline.db` or the
  feed folder to a place where a second writer would publish the same feed
  (`flare-import`, `flare-export` and the CI handover copy them on purpose,
  and each is safe only when the old writer stops first; the key of the
  public feed is on the second Mac only, and the other Mac takes it later:
  `docs/DECISIONS.md` section 2, step 6, and section 3, 2026-11-09). A
  `pipeline.db` without its feed folder makes the next publish refuse with
  "this run would be seq N" (`deploy/README.md`).
- **A run publishes the owner's real feed.** `pipeline.local.yaml` sets only
  `osv_ecosystems`, so a run writes to the same `pipeline.db` and feed folder
  as the launchd job and publishes a new seq. A full run
  (`bin/flare-pipeline run --config pipeline.local.yaml --full`) also
  downloads from every source and takes about 25 minutes (about 20 of them
  are NVD lookups), uses about 340 MB of memory and publishes about 40 MB.
  `make feed` is such a run. Run one only when a task asks for a live step.
  `flare-pipeline upload` writes the owner's bucket, and `upload --check`
  sends requests to it: run them only when the owner asks.
- **`pipeline.local.yaml`** is git-ignored and holds the owner's ecosystem
  list (`npm, PyPI, Go, VSCode, Debian, Alpine`). Do not commit it.
- **The installed app scans the real engine database.** The app
  (`build/Flare.app`) runs `flare-engine scan` on the owner's real engine
  database. Never run it during a task, and never run it with an engine you
  changed. Never run `make install`: it replaces the installed app and opens
  it. A layer 3 review (`flare-harness review --layer 3`) writes the marks of
  that real database too.
- **Notarizing uploads the app to Apple.** `make notarize` (or
  `scripts/build-app.sh --notarize`) sends the app to Apple's notary service.
  Run it only when the owner asks. The one exception is `/release`
  (`.claude/skills/release/SKILL.md`), which only the owner starts, and which
  notarizes and uploads to the bucket `flare-downloads` only after the owner's
  "go"; no other agent runs `scripts/release-build.sh`,
  `scripts/build-app.sh --release` or `bin/flare-release upload`.
- **`build/release/` holds the only record of a release** between its upload
  and step 10 of `/release`. `make clean` keeps it; never delete it.
- **The Sparkle private key is in the login keychain; never export it into
  the repo.** Never run `generate_keys` (also `-x`, `-f` and `-p`) or
  `sign_update` for a real key, except in `/release`, which runs
  `generate_keys -p` (step 1), `generate_keys --account` (rotation) and
  `sign_update` (through `scripts/release-build.sh`); no agent runs `-x` or
  `-f`. The owner exports the key once into the password manager
  (`docs/RELEASES.md`).
- **The feed workflow publishes the real feed with the signing key.** Never
  start it (`gh workflow run`, the Actions tab, a push that adds a
  schedule), never add or change its schedule, and never change
  `.github/workflows/feed.yml` or `deploy/ci/` without the owner's go: a
  workflow change can use the key. Never set or read a GitHub secret. The
  state bucket `flare-state` holds the whole pipeline state: never run
  `aws`, `state.sh` or any other command against it. The owner runs
  `state.sh put` once, for the handover (`deploy/ci/README.md`).
- **Cloudflare is the owner's.** Never run Wrangler (`npx wrangler`), and
  never send `curl` or any other request to the owner's R2 bucket or feed
  domain. The owner does the Cloudflare steps of `docs/QA.md` section 4f,
  part B. A push to `main` deploys `site/` to the public homepage through
  Cloudflare Pages. `trust.json` holds `https://feed.flarescan.dev/`, so a run
  of the engine (`sync`, `scan`, `mcp`, `feed-check`) or of
  `flare-harness run --layer 2|3` with no override reads that domain. Give
  the engine `--feed <folder>` with `--pubkey`, or, for `scan` and `mcp`,
  `--frozen-feed` (no request at all). The harness has no `--feed` flag:
  build it with `go build -ldflags "-X
  github.com/deiu/flare/internal/feedtrust.buildURL=file://<folder>"` (the
  same flag works for `cmd/flare-engine`; `FLARE_FEED_URL` is read only by
  `scripts/build-app.sh`), and only for a feed whose key is in `trust.json`.
  Tests are safe because each test binary that runs the engine or reads the
  feed URL calls `feedtrust.SetURLForTests` from its `TestMain`; a new one
  must too. `/release` never touches the feed bucket or the feed domain.
- **A dry run starts a real agent.** `make dry-run` (`scripts/dry-run.sh`)
  reads the real engine database, copies repos and starts `claude -p`, which
  costs tokens and runs the code of the copied repos. Only the owner starts
  it, or an agent that the owner asked for a run. The agent never runs
  `flare-harness dryrun prepare` against the real database on its own. A run
  folder holds the owner's data: it stays under `~/.flare-dry-run/` (or the
  root you give), never in the repo, and no file of it is published.
- **Live tests download a lot.** The `cvelist` live test downloads about
  650 MB into the real cache. Run a live test only for the package you
  changed.
- **Some scripts download.** `scripts/make-dmg.sh` installs pinned packages
  from PyPI through `uv`, `scripts/extract-icons.py` and
  `scripts/make-share-image.py` run through `uv run --with`, and the
  validate step of `scripts/build-mcpb.sh` runs `npx`. Run the icon scripts
  only for a new design image or master (`scripts/AGENTS.md`), and never edit
  their output, such as `app/Sources/FlareKit/Views/MenuGlyphData.swift`, by
  hand.
- **`-update` rewrites every golden `want.json`** of
  `testdata/golden/pipeline/`. Check the diff of each one.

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
- `docs/conventions/hide-only-on-evidence.md`: when a finding may be hidden, and where a hidden input goes.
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
  `docs/conventions/`. None is in both places. A fact about one sub-system
  goes in that sub-system's `AGENTS.md`.

## Working agreements

- **Integration**: commit and push straight to `main` (owner decision,
  2026-11-03). No feature branches unless the owner asks.
- **Commits** carry no AI co-author trailer.
- **Commit when the work is checked** (owner, 2026-11-12): when the
  review pass finds nothing that still needs a fix and the verification
  layers pass, commit at once, without asking the owner. Push only when the
  owner asks.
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

If your change makes a line here, in a sub-system's `AGENTS.md`, in
`docs/DECISIONS.md` or under `docs/conventions/` false, fix it in the same
change. A change updates the `AGENTS.md` of each folder that it touches.
A new sub-system gets its `AGENTS.md`, its one-line `CLAUDE.md` and a line in
"Sub-systems"; a removed one loses all three. A stale line is worse than a
missing one, because the next agent believes it. Add a line only where it
would have saved you time, and keep ruling history and R-number lists in
`docs/superpowers/rulings.md`, not in these files.

Search for the old claim before you finish; do not only write the new one.
`node scripts/check-agent-docs.mjs` checks that every path these docs name
from the repo root exists, that no guide sits under `app/Sources/`, that each nested `AGENTS.md` has its `CLAUDE.md` and an index line,
and that each file the index names exists. Counts, states ("not started") and
numbers are yours to check.

## Harness-specific config

This `AGENTS.md` and the nested ones are the source of truth for how to work
here. Harness files add only harness-specific workflow and state no facts
about the repo. The root `CLAUDE.md` and each nested `CLAUDE.md` are one line
(`@AGENTS.md`), so Claude Code reads the guide of each folder; Codex reads the
nearest `AGENTS.md` by itself. `.claude/CLAUDE.md` adds the Claude-only layer:
delegation to subagents and a review pass before a commit.
