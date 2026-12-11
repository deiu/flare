# Flare: decisions and status

This file holds only the high-level decisions and the state of the work. The full history of decisions up to 2026-12-02 is in `git log` of this file and in `docs/superpowers/rulings.md`. Each decision of section 3 is the owner's. In section 4, (my call) marks a call of an agent that holds until the owner answers. Read `AGENTS.md` first: this file does not repeat its landmines or its commands.

## 1. Where the work is

- **Pipeline (Go):** built, with a golden set, a publish check and a round trip test through the engine.
- **Feed hosting:** built and live. The feed workflow (`.github/workflows/feed.yml`) is the one writer of the public feed since the handover of 2026-11-10. It runs two times a day and uploads to the R2 bucket behind `https://feed.flarescan.dev/`. The Docker feed service of the second Mac is stopped and is the fallback (`deploy/ci/README.md`). Owner's checks that are left: `docs/QA.md` sections 4f (part B), 4i and 4n.
- **Engine (Go):** built: sync, scan, match, alerts, the fix plan of a repo, the Docker images group, the MCP server for agents. Harness layers 2 and 3 passed with no open difference on 2026-11-05. Owner's checks that are left: `docs/QA.md` sections 3 (steps 7 and 8) and 4.
- **App (Swift):** the two-part panel replaces the popover since 2026-11-29, and its three stages are built. Settings shows in the pane of the panel (section 3). The owner did the live checks of the panel (`docs/QA.md` sections 4bt to 4bz) and said on 2026-12-02 that they have no open point, so `main` is for a release. Older sections of `docs/QA.md` (4b to 4bs) name the popover, the card or the detail view: read such a step as a check of the same data in the pane.
- **Releases:** built. Flare 0.1.0 and 0.1.1 are live, and the update from 0.1.0 to 0.1.1 proved the updater (2026-11-18). The homepage is live at `https://flarescan.dev`. Not started: the Intel build.
- **Harness:** built: the test harness (three layers) and the agent dry run.

`TODO.md` holds the work that is left. `docs/QA.md` holds every live check.

## 2. Continue on another Mac

1. Install Go 1.26.3 or later and Git. The app also needs Swift 6.1 or later (Xcode 16.4).
2. Clone: `git clone git@github.com:deiu/flare.git && cd flare`
3. Test: `make check` (`AGENTS.md`, "Verification").
4. Build: `go build -o bin/flare-pipeline ./cmd/flare-pipeline`. For the app: `make app`.
5. Only for pipeline work: make the git-ignored `pipeline.local.yaml` with `osv_ecosystems: [npm, PyPI, Go, VSCode, Debian, Alpine]`.
6. Signing key. The key of the public feed is in the GitHub Secrets of the feed workflow and in `~/Library/Application Support/flare-pipeline/` on the second Mac, nowhere else. Copy `feed.key` and `feed.key.pub` only through a safe channel, and only when this Mac must become the writer. Never put the key in Git. A new key from `bin/flare-pipeline keygen` signs a feed that no app accepts: a build trusts only the keys in `internal/feedtrust/trust.json`.
7. First run, only for pipeline work: `bin/flare-pipeline run --config pipeline.local.yaml --full`. Read the Landmines of `AGENTS.md` first.

`pipeline.db`, the feed folder and the cache are local data. A new Mac makes them with its first full run. Never copy them between Macs, and never start a second writer of one feed: to move the writer, stop the old writer first (`deploy/ci/README.md`). The owner installs and starts the launchd job and the Docker services, never an agent.

## 3. Decisions that hold

### Product and scope

- Flare is a native macOS app for developers. It tells them which known vulnerabilities affect their Mac and their code, and what to do (2026-11-03).
- It has three scans: the tools on the Mac, the lock-file dependencies of the code folders, and Docker.
- The success test is correct findings on the owner's Mac and repos, with no false positives.
- The app must look very good.
- Flare never runs a fix. It shows the steps or the command, and the person runs it.
- The feed carries no data that a person cannot act on. The pipeline filters it, from a fact of the source record and never from a guess (2026-11-09).
- The guidance of an app (update steps, description, links) is data in the feed, so a change needs no new build (2026-11-09).
- The app runs on macOS 15 and later (2026-11-09). A release is for Apple silicon only until an Intel build exists.
- Flare is open source under the MIT License, in the public repo `deiu/flare` (2026-12-11). The name, the icon, the feed key and the update key stay the owner's.

### What leaves the Mac, and safety

- The inventory stays on the Mac. `docs/conventions/inventory-stays-on-the-mac.md` holds the rule, and the owner approved each sentence of it.
- The engine downloads only the shards that it needs. The owner accepts that the CDN logs show which shards an IP address downloads, because Flare has no accounts (2026-11-07). Public words say "no names or versions", never "nothing about your Mac" (2026-11-23).
- The person's local agent may read the findings through the MCP server, after a warning. The findings can then go to the model provider of the agent: an accepted exception (2026-11-04).
- A prompt that the person copies or opens in an agent app may hold the findings of one update. The person sends it; the app never does (2026-11-19).
- The engine takes its trusted keys and its feed address from its build, never from the folder of the pipeline (2026-11-07).
- A notarized build uses the owner's personal Developer ID only, never the company identity (2026-11-06).
- Commands are never data: see the Landmines of `AGENTS.md`.

### The feed and its hosting

- The feed is static signed files (a manifest and shards) on Cloudflare R2 behind its CDN (2026-11-07), at `feed.flarescan.dev` (2026-11-09).
- 2026-11-09: the public feed is a new feed with a new signing key, made on the second Mac. The other Mac keeps the key of its own Docker feed, which `trust.json` also trusts, until the owner shares the new key with it.
- 2026-11-09: CI is the writer of the public feed, so that the feed does not depend on one Mac. The signing key, the R2 token and the NVD key are GitHub Secrets; the owner accepts that a workflow change could use the key. Docker stays as the fallback.
- A publish that loses many records of a shard is refused (2026-11-05). A loss that OSV marks as withdrawn passes by itself (2026-11-24). The owner accepts another loss for one run by hand; a scheduled run never does.

### Urgency and matching

- The worst error is a false alarm that makes someone act now with no real threat (2026-11-04).
- Doubt means "not sure", and Flare hides a finding only on evidence (`docs/conventions/doubt-means-not-sure.md`, `docs/conventions/hide-only-on-evidence.md`).
- A vulnerable package that the code does not call, or a test-only tool, is a real finding with a lower urgency (2026-11-04).
- The unit that the person fixes in one sitting is one update (the engine says "thing"). It is done only when Flare looked again and did not find it (2026-11-05).
- The app has three tabs: Urgent, High and Low (2026-11-10). The person can put a whole update aside with "Ignore". Flare never hides open flaws by itself (2026-11-23).
- A certain critical flaw of a dev dependency is High, with no alert (2026-11-12).
- A host browser (Arc, Zen) matches through the browser engine that it ships, and its findings stay "not sure" (2026-11-05).
- A CVE List record with no usable version gets a fixed version from the maker's release dates: Microsoft's `lessThan: "publication"`, and a record of the maker's own CNA one year after its date. Such a match is always "not sure" (owner, 2026-12-07).
- Record values that are not versions of the installed line make no finding: a date bound in a Mac app's record when the installed version does not start with a year, and a listed value such as a Git name that has another leading version number than the installed version, or none. The rules are generic, never a fix per app (owner, 2026-12-07).
- Stored data has a bound. The marks of the person survive every cleanup (2026-11-05).
- Harness layer 3 (the owner's Mac and repos) stays on each Mac. The owner checks only the "Flare only, certain" differences (2026-11-04).

### Notifications

- 2026-11-25: a check with a new Urgent finding that has a fix gives one notification. One is enough for several updates.
- 2026-11-25: one daily summary, at a time that the person chooses, announces the new High findings and counts the open Urgent items.
- The first scan never interrupts (2026-11-05).
- 2026-11-25: every notification has the macOS style "Persistent", and none plays a sound.
- Flare alerts once when it has had no new feed or no finished scan for 3 days (2026-11-05).
- 2026-11-25: a new version of Flare gives a normal notification and a sign in the app. The app checks for it every hour with its own probe.

### The app's interface

- 2026-11-28: the interface is one panel with two parts. The list of updates is on the left, and the fix of the selected update, with its steps and commands, is on the right. It replaces the popover, the card and the detail view. The prototype `docs/design/ui/mockups-2026-11-28/` is the design record, and `docs/DESIGN.md` holds the design philosophy.
- 2026-11-28: the status view of the panel replaces the Health tab of Settings, and "Keep open in a window" shows the panel as a normal window.
- 2026-12-01: Settings shows in the pane of the panel, in place of a Settings window. It stays up until the person closes it ("Done").
- 2026-12-07: a `make app` build can hide findings from what the panel shows, for one launch, on the owner's argument `-FlarePreview`, so that the owner can see the empty states. It is the one exception to `docs/conventions/hide-only-on-evidence.md`. A notarized or released build cannot do it, and the preview changes no data.
- A fix that an agent can do has "Open in Claude", with "Copy prompt" in its menu (2026-11-25). An app has an open button in its place (2026-11-18).

### Releases

- 2026-11-16: updates come through Sparkle, and only a release build checks for them. A release starts only on the owner's request in the task: the owner types `/release`, or asks an agent for a release, and the owner's "go" comes before any upload (2026-12-02; `docs/RELEASES.md`).
- The homepage is `site/`, dark only, with no version number (2026-11-18). Its pictures show the two-part panel (owner, 2026-12-02). They go out with the push of the first release that has the panel, so that the page and the download agree.

### How agents work in this repo

- Commit straight to `main` (2026-11-03). Commit when the work is checked, with no question to the owner (2026-11-12). Push only when the owner asks.
- Plans run with subagents, as far as possible without questions. An agent's call that shapes the product or a safety rule becomes a ruling in `docs/superpowers/rulings.md`, and the owner checks the rulings later.
- 2026-12-02: a change is one builder subagent (Opus, medium effort), then one review subagent, then the commit. The main session fixes the findings of the review itself. A new round is a new agent, never a message to an old one (2026-12-01). `.claude/CLAUDE.md` holds the rule.
- No CI runs the tests of a change. The local gate is the gate (2026-11-05).
- 2026-12-02: the docs stay lean. The `AGENTS.md` files hold the bare minimum of rules. This file holds only high-level decisions. `docs/DESIGN.md` holds the design philosophy. The detail of one feature or UI element lives in the code, its tests and `git log`. Builder subagents stay.
- 2026-12-02: the feed workflow must recover from a runner that dies with no step by hand. It saves the state after the local publish and before the upload (R839).

## 4. Open for the owner

- **Live checks:** `docs/QA.md` sections 4bt to 4by, and 4bz (Settings in the pane), gate a release. The older sections with no "QA done" wait too.
- **Rulings:** the agent's rulings since the owner's last check are in `docs/superpowers/rulings.md`. The owner may check them there.
- **Questions that came with rulings** (the agent's call holds until the owner answers): a flaw that may affect only another OS gets a note and keeps its urgency; every browser extension counts as exposed, so its critical flaw can be Urgent; a Firefox folder that Flare cannot read is skipped with no word. The others are in the old section 4 of this file (`git log`).
- **The new panel against approved rules:** the build made calls where the prototype and an approved rule differ (my call), for example that Return presses the main button. They hold until the owner says otherwise.
- **Weekly full sync:** the agent recommends one `run --full` each week. No schedule runs it yet.
- **Size target for Debian and Alpine:** it holds for each downloaded shard, not for the sum of all release shards. The agent recommends to measure it for each shard.
- **EPSS percentile at 2 decimals** (my call): accept or reject.
- **A KEV flaw whose only doubt is the Homebrew build** stays "not sure", High, with no alert. The agent recommends to keep the rule.
- **Engine texts that still say "today"** next to Urgent, High and Low: the owner chooses the words.
- **The key on the other Mac:** when it takes the new key, set `legacy_signals: false` in its configs too. Only one writer may upload to the bucket. The upload refuses a second writer only at a lower or equal seq, so that Mac must start from a new empty volume (`make docker-start NEW_FEED=1`).

## 5. Known gaps

- A release has no Intel build.
- The Mac word check of the CVE List filter can miss the words "osx" or "darwin".
- A failed NVD lookup can replace a stored good severity with "unknown", and failed lookups can take all places of each run.
- When the app stops the engine at its time limit, the child of the Go call check can run on until its own scan ends.
- Fix plan of a repo: only npm lock files tell which parent holds a package, so a pnpm or Yarn package can get a command that cannot reach the fix.
- Fix plan of a repo: a malicious npm package that nothing installed keeps its urgency and its alert.
