# App Guidance in the Feed (`apps` shard) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** every app thing gets numbered update steps, an optional Homebrew command, a description and a release notes link, from a signed `apps` shard that the pipeline publishes from `mapping/apps.yaml`.

**Architecture:** the pipeline checks `mapping/apps.yaml` (package `internal/appguide`) and publishes one `feed.AppGuide` per entry in the shard `apps` (source `internal/source/appsrc`). The engine stores the shard in the table `app_guides`, and after `finding.Build` a post-pass, `finding.ApplyAppGuides`, fills the steps and the command of each app action and tags each app finding with its entry; `things` reads the tag for the description, the links and the effort. The MCP small form of `flare_updates` adds `description`, and the Swift detail view shows the description and a "Release notes" link.

**Tech Stack:** Go 1.x (`gopkg.in/yaml.v3`, SQLite through the existing `internal/edb`), Swift 6.1 with SwiftUI and Swift Testing (macOS 15).

**Spec:** `docs/superpowers/specs/2026-11-09-apps-shard-design.md` (approved by the owner on 2026-11-09). Read it with this plan.

## Global Constraints

- **This plan starts after the rename commit of the MCP tools** (owner, 2026-11-09): `flare_things` is `flare_updates`, `flare_thing` is `flare_update`, the parameter and field `thing_id` is `update_id`, and the `thing` object of an answer is `update`. The plan uses the new names for the MCP tools only. The engine, `internal/things` and the app keep "thing" in their code and JSON (`Thing`, `things.Build`, `"things"` in the scan output). Before Task 1, check with `git log` that the rename commit is on `main`; if it is not, stop and tell the controller.
- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. This plan touches most: `tests-earn-their-place.md`, `prove-each-new-test.md`, `tests-check-meaning-not-words.md`, `tests-sit-beside-the-code.md`, `comments-explain-why.md`, `inventory-stays-on-the-mac.md`, `docs-in-simple-english.md`, `one-change-at-a-time.md`.
- **Commands are never data.** The only command that app guidance makes is `"brew upgrade --cask " + token`, built in Go. The token must pass `feed.ValidCaskToken` (pattern `^[a-z0-9][a-z0-9@._+-]*$`) and be the name of a folder in a Caskroom on this Mac. No field of `apps.yaml` or of the shard is ever put into a command.
- The shard is guidance only: no change to matching, severity, tiers, finding keys or thing IDs. App data never enters `mapping.Mapping` or its `Hash`, so a change to `apps.yaml` never makes `cvelist` convert again.
- The engine output stays additive: new JSON fields are `omitempty`, no existing field changes name or type, no string value that the Swift app switches on changes. The output schema stays 3.
- The engine reads app guidance only from the shard and from `finding.BuiltInAppDefaults()`. It never imports `github.com/deiu/flare/mapping` outside tests.
- Exact values from the spec, section 5.1 and 5.2: `id` matches `^[a-z0-9-]+$`; `description` at most 140 runes; `update_steps` 1 to 6 steps, `relaunch_steps` (when present) 1 to 6 steps, each step at most 200 runes; `updates` is one of `self`, `app_store`, `homebrew_only`, `vendor_download`, `macos`; links start with `https://` and have a host; no control characters in any text; `{name}` is the only placeholder; a bundle ID is in at most one entry; the entries `default` and `default-relaunch` must exist.
- Exact copy: the default steps are "Open {name}.", "In the menu bar, choose {name}, then Check for Updates. Some apps put it under Help or in Settings.", "If {name} came from the App Store, open the App Store and choose Updates instead."; the default relaunch step is "Quit {name} and open it again, so the downloaded update is used."; the Homebrew alternative step is "Or, because Homebrew installed {name}, run the command below."; the effort labels are "Update in the App Store" and "Download the new version"; the Swift link says "Release notes".
- No test uses the network. Clocks are injected. Task 3 may fetch the vendors' public help pages read-only to write the steps; no code does.
- Landmines: never run the pipeline against the real feed (no `make feed`, no `flare-pipeline run` with the owner's config), never start Docker services with the default project, never run the installed app or `make install`, never touch the owner's buckets or feed domain. The owner's live check is `docs/QA.md` section 4j (Task 10).
- Verification before each commit, all three: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`.
- Each task is one commit on `main`: `git add <exact files>`, a plain English message, no `Co-Authored-By` line, no AI attribution.
- Rulings R503 to R516 (below) are this plan's builder calls. Task 10 writes them to `docs/superpowers/rulings.md`; until then cite them in code comments by number.

## Review Focus

1. **A feed with no `apps` shard (an older feed, or a failed sync).** Every app thing still has the default steps, `missing_shards` lists `apps`, and the coverage stays on, so a fixed app finding still leaves. Tests: Task 5 (`TestAMissingOrStaleAppsShardKeepsCoverage`, `TestAFeedWithoutTheAppsShardListsItMissing`) and Task 6 (row "an older feed with no entries").
2. **Arc or Zen on a Mac where Homebrew installed Chrome.** The engine component of Arc has the product name `chrome`; it must get Arc's steps and never `brew upgrade --cask google-chrome`. Test: Task 6, row "host engine of Arc with google-chrome in the Caskroom".
3. **A cask token with a shell character that reached the shard anyway.** No command. Tests: Task 2 refuses it in the file; Task 6, row "a token that fails the pattern".
4. **An update that waits for a relaunch, on an app that Homebrew installed.** Only the relaunch steps, no command. Test: Task 6, row "relaunch with the cask installed".
5. **A broken `apps.yaml` in a pipeline run.** The run stops before any source runs and publishes nothing, so the old feed stays. Test: Task 4 (`TestRunWithABadAppsFileStopsBeforeAnySource`).

## Rulings this plan makes (Task 10 writes them)

- **R503.** Firefox and Firefox ESR share the bundle ID `org.mozilla.firefox` (`mapping/products.yaml`), and the spec allows a bundle ID in one entry only. One entry, `firefox`, covers both, with the casks `firefox` and `firefox@esr`. The pipeline's warning counts a `macapp` product as covered when any of its bundle IDs is in an entry. Cost if wrong: Firefox ESR shows the release notes of Firefox.
- **R504.** The entries `default` and `default-relaunch` hold only `id`, `name` and `update_steps`; any other field on them is an error, so a default never gives a description, a link or a cask to an app it does not know. In a default step, `{name}` is the app's own name (the bundle name, as the action title uses it); in any other entry it is the entry's `name`. Cost if wrong: a later need for default links needs a file and a code change.
- **R505.** The engine component of a host browser (Arc, Zen; `App.HostProduct` set, no bundle ID) finds its entry through the bundle IDs of the host product in the mapping. Its title "Check <app> for an update" and its effort `check_update` stay; its one step "Open <app> and look for an update." is replaced by the entry's steps; its command uses only the casks of the host. Cost if wrong: none known.
- **R506.** The Homebrew command applies to every `updates` value when a cask of the entry (then of the mapped product, in that order, first installed valid token wins) is in the Caskroom. With `homebrew_only` the command is the main way and no "Or" step is added; with any other value the steps come first and the "Or" step is last. A `relaunch` action never gets a command. Cost if wrong: an App Store app with a cask of the same name gets an alternative command; no first entry is such an app.
- **R507.** Effort codes: an app thing whose main action is `update_app` gets `app_store` ("Update in the App Store") for `updates: app_store`, `download` ("Download the new version") for `vendor_download`, and `one_command` for `homebrew_only` when the action has a command. `self`, `macos`, `homebrew_only` without a command, and an app with no entry keep `update`. A relaunch, no fix, check advisory and check update keep their codes.
- **R508.** Every scan needs the `apps` shard (`feedsync.NeededShards`), not only a scan with app components: the raw app components have no ecosystem before `match.Resolve`, and the shard is small. It is not a core or global shard (`engine.coreShard`, `globalShard`) and never pruned (`edb.prunable`): a missing or stale `apps` shard never turns the coverage off. Cost if wrong: a scan of only the code area downloads a few KB it does not use.
- **R509.** The engine database keeps schema version 6. The table `app_guides` is made by `CREATE TABLE IF NOT EXISTS` in `schema.sql`; an older engine ignores it and keeps reading the database, which a version bump would stop (`ErrNewerSchema`). Cost if wrong: none; the migrate log has no line for the table.
- **R510.** The installed cask tokens come from the raw Homebrew scan (`homebrew.CaskTokens`): its cask components and its cask "not checked" entries, because a version folder such as `1.2.3,456` is not a version that Flare can read but the folder is there. They are read before `match.Resolve`, which drops the cask component of an app that is also in `/Applications`.
- **R511.** The guidance is a post-pass over the findings (`finding.ApplyAppGuides`) after `finding.Build`, not a new parameter of `buildAction`. Every reader of an app action (the thing's main action, `flare_actions`, the stored findings) reads `Finding.Action`, so the result is what spec 5.3 asks, and `Build` keeps its signature. `Finding.App` (`json:"-"`, as `Facts`) carries the entry to `internal/things`.
- **R512.** `cacheVersion` (`internal/engine/engine.go`) stays 22: the stored matches hold no action, and the findings and their actions are built again on every scan.
- **R513.** The hand check of `apps.yaml` is a Go test of the file in the repo: `go test ./internal/appguide/`. No new command.
- **R514.** Only the actions `update_app` and `relaunch` of an app get guidance. `remove_or_mitigate`, `check_advisory` and `remove_package` keep their own action: an update would not help, or Flare cannot name one.
- **R515.** The Swift detail view shows the description and the release notes link of the engine; it does not show `homepage_url`, which only the MCP answers give. The link uses the existing `WebLinkLabel` (a SwiftUI `Link`, which the default browser opens) and `webLink`, which keeps only `http` and `https`.
- **R516.** The spec (5.6) puts "commands are never data" in `AGENTS.md`. `AGENTS.md` says that a rule a reviewer checks goes under `docs/conventions/`. This plan follows the spec: one landmine line in `AGENTS.md`. The controller may move it to a convention with the owner's approval.

## File map

| File | Task | Responsibility |
|---|---|---|
| `internal/feed/apps.go`, `internal/feed/shard.go`, `internal/feed/types.go` | 1 | The shard name, `AppGuide`, `Entry.App`, `ValidCaskToken` |
| `internal/appguide/appguide.go` | 2 | Parse and check an apps file; which mapped apps have no entry |
| `mapping/apps.yaml`, `mapping/embed.go`, `mapping/README.md`, `internal/appguide/repo_test.go` | 3 | The first entries, the embed, the hand check |
| `internal/source/appsrc/appsrc.go`, `internal/source/source.go`, `internal/config/config.go`, `internal/pipeline/pipeline.go`, configs, `internal/publish/NOTICE.md` | 4 | Publish the shard |
| `internal/edb/schema.sql`, `internal/edb/edb.go`, `internal/feedsync/feedsync.go`, `internal/engine/engine.go` (comment), `testdata/golden/feed/seq1/apps.jsonl` | 5 | Store and sync the shard |
| `internal/finding/apps.go`, `internal/finding/finding.go`, `internal/inventory/homebrew/homebrew.go`, `internal/engine/engine.go` | 6 | Steps and command of each app action |
| `internal/things/things.go` | 7 | Thing fields and effort |
| `internal/agent/tools.go` | 8 | `description` in the small form |
| `app/Sources/FlareKit/Model/ScanOutput.swift`, `Present/DetailWords.swift`, `Views/DetailView.swift` | 9 | The app |
| `AGENTS.md`, `docs/DECISIONS.md`, `docs/QA.md`, `docs/superpowers/rulings.md`, `docs/diagrams/pipeline.html`, `docs/diagrams/engine.html` | 10 | Docs |

---

### Task 1: The feed format of the `apps` shard

**Files:**
- Create: `internal/feed/apps.go`, `internal/feed/testdata/app-entry.json`
- Modify: `internal/feed/shard.go` (fixed shard names), `internal/feed/types.go` (`Entry`)
- Test: `internal/feed/feed_test.go`

**Interfaces:**
- Produces (later tasks use these names):
  - `const feed.ShardApps = "apps"`
  - `const feed.UpdatesSelf = "self"`, `UpdatesAppStore = "app_store"`, `UpdatesHomebrewOnly = "homebrew_only"`, `UpdatesVendorDownload = "vendor_download"`, `UpdatesMacOS = "macos"`
  - `const feed.AppDefault = "default"`, `feed.AppDefaultRelaunch = "default-relaunch"`, `feed.AppNamePlaceholder = "{name}"`
  - `type feed.AppGuide struct { ID string "id"; Name string "name"; BundleIDs []string "bundle_ids,omitempty"; Description string "description,omitempty"; Updates string "updates,omitempty"; UpdateSteps []string "update_steps"; RelaunchSteps []string "relaunch_steps,omitempty"; Casks []string "casks,omitempty"; ReleaseNotesURL string "release_notes_url,omitempty"; HomepageURL string "homepage_url,omitempty" }` (JSON tags as shown)
  - `feed.Entry` gains `App *AppGuide \`json:"app,omitempty"\``; its doc says a put sets exactly one of Vuln, Signal, EOL, Product or App.
  - `func feed.ValidCaskToken(s string) bool`: true only for `^[a-z0-9][a-z0-9@._+-]*$`.

- [ ] **Step 1: Write the failing tests** in `internal/feed/feed_test.go`:
  - `TestAnAppEntryHasTheBytesOfTheContract`: `json.Marshal(Entry{Op: OpPut, ID: "chrome", App: &AppGuide{...every field set...}})` equals the bytes of `testdata/app-entry.json` (trim the final newline). Write the golden file by hand with the field order of the struct.
  - `TestValidCaskTokenAcceptsOnlyTheHomebrewPattern`, a table: `google-chrome` true, `firefox@esr` true, `intellij-idea-ce` true, `font-fira-code+x` true, `a.b_c` true; `""` false, `-x` false, `@x` false, `Google-Chrome` false, `a b` false, `a;rm -rf ~` false, `a/b` false, `a$(id)` false, `"a\n"` false.
  - Add an app entry to `sampleEntries()`, so `TestCodecRoundTrip` covers it.
- [ ] **Step 2: Run** `go test ./internal/feed/` and see the new tests fail to build (no `AppGuide`).
- [ ] **Step 3: Implement** `internal/feed/apps.go` with the names above and a doc comment on each that cites spec 5.1 and 5.4; add `ShardApps` to the fixed names in `shard.go` and `App` to `Entry`. Compile the regexp once at package level.
- [ ] **Step 4: Run** `go test ./internal/feed/` and see it pass. Break `ValidCaskToken` once (drop the `^`), see a row fail, restore it (`prove-each-new-test.md`).
- [ ] **Step 5: Run the full verification and commit**

```bash
git add internal/feed/apps.go internal/feed/shard.go internal/feed/types.go internal/feed/feed_test.go internal/feed/testdata/app-entry.json
git commit -m "Add the apps shard to the feed format: one app guide per entry, and the cask token pattern"
```

### Task 2: Parse and check an apps file (`internal/appguide`)

**Files:**
- Create: `internal/appguide/appguide.go`
- Test: `internal/appguide/appguide_test.go`

**Interfaces:**
- Consumes: Task 1 (`feed.AppGuide`, `feed.Updates*`, `feed.AppDefault*`, `feed.AppNamePlaceholder`, `feed.ValidCaskToken`).
- Produces:
  - `var appguide.ErrInvalid = errors.New(...)`: every refusal of `Parse` wraps it, with the entry ID and the rule in the message.
  - `type appguide.Guides struct` (unexported fields)
  - `func appguide.Parse(raw []byte, name string) (*Guides, error)`: YAML document `apps:` (a list), decoded with `KnownFields(true)`; `name` names the content in errors, as `mapping.Parse` does.
  - `func appguide.Load(path string) (*Guides, error)`
  - `func (g *Guides) Entries() []feed.AppGuide`: in file order, a copy.
  - `func appguide.Uncovered(g *Guides, products []feed.Product) []string`: the sorted IDs of the products of kind `macapp` none of whose bundle IDs an entry names (R503). Other kinds are never listed. The kind string is `"macapp"`, the kind of `mapping/products.yaml`; a comment says so.

- [ ] **Step 1: Write the failing tests** in `internal/appguide/appguide_test.go`, from one valid base file (a const string in the test) with `default`, `default-relaunch` and two app entries:
  - `TestParseAcceptsAValidFileAndKeepsItsOrder`: `Entries()` equals the expected `[]feed.AppGuide` (IDs in file order, every field). One entry has a description of exactly 140 runes and a step of exactly 200 runes (the limits pass).
  - `TestParseRefusesAFileThatBreaksARule`, a table; each row changes the base in one place and expects `errors.Is(err, ErrInvalid)`. Rows: no id; id `Chrome`; id twice; no name; app entry with no `bundle_ids`; one bundle ID in two entries; empty bundle ID; no description; description of 141 runes; no `updates`; `updates: sometimes`; no `update_steps`; 7 update steps; a step of 201 runes; 7 relaunch steps; a step with `{version}`; a step with a lone `{`; a tab in a step; a newline in a step; a control character in the name; `release_notes_url: http://...`; `homepage_url: javascript:alert(1)`; `release_notes_url: https://` (no host); cask `Google Chrome`; cask `a;rm`; no `default`; no `default-relaunch`; `default` with `bundle_ids`; `default` with `description`; `default` with `casks`; `default-relaunch` with `updates`; an unknown field; an empty file; YAML that does not parse.
  - `TestUncoveredNamesTheMacAppsThatNoEntryNames`: products `chrome` (macapp, `com.google.Chrome`), `firefox` and `firefox-esr` (macapp, both `org.mozilla.firefox`), `python` (runtime), `openssl` (formula); entries name `org.mozilla.firefox` only. Want `["chrome"]`. With an entry for `com.google.Chrome` too, want empty.
- [ ] **Step 2: Run** `go test ./internal/appguide/` and see it fail to build.
- [ ] **Step 3: Implement** `Parse`, `Load`, `Entries`, `Uncovered`. Count lengths in runes (`utf8.RuneCountInString`). The placeholder rule: after removing every `{name}`, the text holds no `{` or `}`. A link passes when `url.Parse` gives scheme `https` and a non-empty host. The two default entries hold only `id`, `name` and `update_steps` (R504). Comments cite spec 5.1 and 5.2.
- [ ] **Step 4: Run** `go test ./internal/appguide/` and see it pass. Prove one row: drop the length check, see the 141-rune row fail, restore.
- [ ] **Step 5: Run the full verification and commit**

```bash
git add internal/appguide/appguide.go internal/appguide/appguide_test.go
git commit -m "Add the check of the apps file: the fields, the limits, the links and the two default entries"
```

### Task 3: The first `mapping/apps.yaml`, its embed and its hand check

**Files:**
- Create: `mapping/apps.yaml`, `mapping/README.md`, `internal/appguide/repo_test.go`
- Modify: `mapping/embed.go`

**Interfaces:**
- Consumes: Task 2 (`appguide.Parse`, `Entries`, `Uncovered`), `mappingdata.Products`, `mapping.Parse`.
- Produces: `var mappingdata.Apps []byte` (`//go:embed apps.yaml`), with a doc comment like the one of `Products` ("The pipeline uses it when the configuration sets no apps_file").

- [ ] **Step 1: Write the failing test** `internal/appguide/repo_test.go`, `TestTheAppsFileOfTheRepoPassesTheChecks`:
  - `appguide.Parse(mappingdata.Apps, "mapping/apps.yaml")` gives no error;
  - `Uncovered(g, products)`, with the products of `mapping.Parse(mappingdata.Products, ...)`, is empty;
  - for each `macapp` product, the casks of its entry hold every cask of the product (so the command can be found from the entry alone, as the owner asked: "an entry holds all the guidance data").
- [ ] **Step 2: Run** `go test ./internal/appguide/` and see it fail (no `Apps`).
- [ ] **Step 3: Write `mapping/apps.yaml`.**
  - A header comment that lists each key and its rule, as `products.yaml` does, and says that the file holds no command, that `{name}` is the only placeholder, and how to check the file (`go test ./internal/appguide/`).
  - The two defaults, with the exact copy of the Global Constraints. Each has `name` (for example "Any app" and "Any app with a downloaded update") and `update_steps` only.
  - One entry for each `macapp` product of `mapping/products.yaml`: `chrome`, `firefox` (covers Firefox ESR, R503: casks `firefox` and `firefox@esr`), `vscode`, `cursor`, `docker-desktop`, `iterm2`, `zoom`, `intellij-idea` (casks `intellij-idea` and `intellij-idea-ce`, both bundle IDs), `arc`, `zen`. Use the bundle IDs and casks of `products.yaml`; for `arc` and `zen`, which have no cask there, add the cask only when `https://formulae.brew.sh/cask/<token>` shows it.
  - Write `name`, `description` (one plain sentence, at most 140 characters), `updates` (`self` for an app with its own updater), 2 to 5 `update_steps` (in the app's own menu words), `relaunch_steps` only when the app's relaunch differs from the default, `release_notes_url` and `homepage_url`, from the vendor's own help page. Fetch each page read-only and put it in a YAML comment above the entry: `# Steps: <url> (read 2026-11-09)`. Starting points to verify: Chrome `https://support.google.com/chrome/answer/95414`; Firefox `https://support.mozilla.org/kb/update-firefox-latest-release`; VS Code `https://code.visualstudio.com/docs/setup/mac`; Docker Desktop `https://docs.docker.com/desktop/settings-and-maintenance/update/`; IntelliJ IDEA `https://www.jetbrains.com/help/idea/update.html`. Find the others on the vendor's site. Plain English (`docs-in-simple-english.md`), no em dashes, no commands.
  - Add `Apps` to `mapping/embed.go`.
- [ ] **Step 4: Write `mapping/README.md`**: what the two files are; that a change to `products.yaml` makes the pipeline convert every CVE record again and a change to `apps.yaml` does not; how to add or change an app entry (the vendor page in a comment, the limits, no command, `{name}` only); the check command `go test ./internal/appguide/`; that a change reaches every Mac at the next publish and scan, with no new app build (the pipeline binary embeds the file, so the writer of the feed needs the new commit).
- [ ] **Step 5: Run** `go test ./internal/appguide/` and see it pass. Prove it: remove the `zen` entry, see `Uncovered` fail the test, restore.
- [ ] **Step 6: Run the full verification and commit**

```bash
git add mapping/apps.yaml mapping/embed.go mapping/README.md internal/appguide/repo_test.go
git commit -m "Add the first app guidance file, with update steps from each vendor's help page"
```

### Task 4: The pipeline publishes the `apps` shard

**Files:**
- Create: `internal/source/appsrc/appsrc.go`, `internal/source/appsrc/appsrc_test.go`
- Modify: `internal/source/source.go` (`Env`), `internal/config/config.go` (`Config`, the `expandHome` list at `Load`), `internal/pipeline/pipeline.go` (`allSources`, `loadApps`, `run`), `pipeline.example.yaml`, `deploy/docker/pipeline.yaml`, `deploy/ci/pipeline.yaml`, `deploy/README.md` (the `mapping_file` sentence of section 2), `internal/publish/NOTICE.md` ("The license of each shard")
- Test: `internal/pipeline/pipeline_test.go`, `internal/config/config_test.go`

**Interfaces:**
- Consumes: Tasks 1 to 3.
- Produces:
  - `source.Env.Apps *appguide.Guides`
  - `config.Config.AppsFile string \`yaml:"apps_file"\`` (empty means the embedded file; `~` expanded)
  - `func appsrc.New() source.Source`, name and shard `apps`
  - `func loadApps(path string) (*appguide.Guides, error)` in `internal/pipeline`, the embedded file (name "built-in apps.yaml") when `path` is empty

- [ ] **Step 1: Write the failing tests:**
  - `appsrc_test.go`, `TestAppsShardPutsChangedEntriesAndDeletesRemovedOnes` (pattern of `mappingsrc_test.go`): a file of the two defaults and 3 apps gives 5 puts and 5 entries in `st.All(feed.ShardApps, ...)` with `App` set; a second sync gives 0 puts and 0 deletes; a file without one app gives 1 delete.
  - `TestTheAppsSourceWarnsForAMacAppWithNoEntry`: with `env.Mapping` holding a `macapp` product that no entry names, `Stats.Warnings == 1`, and the sync still succeeds.
  - `pipeline_test.go`: `TestSources` wants `"apps"` right after `"mapping"`. `TestLoadApps`, as `TestLoadMapping`: empty path gives the embedded entries, a set path is loaded, a missing file is an error. `TestRunWithABadAppsFileStopsBeforeAnySource`: `w.cfg.AppsFile` names a file with an `http://` link; `h.sources` returns a source that records that it ran; `run` returns an error with `errors.Is(err, appguide.ErrInvalid)`, the source did not run, and `OutDir` has no `manifest.json`.
  - `config_test.go`: `apps_file: ~/apps.yaml` loads as `<home>/apps.yaml` (add a row to the existing expand test).
- [ ] **Step 2: Run** `go test ./internal/source/appsrc/ ./internal/pipeline/ ./internal/config/` and see them fail.
- [ ] **Step 3: Implement.** `appsrc.Sync` follows `mappingsrc.Sync`: an error when `env.Apps` is nil; `env.Store.Put(name, feed.ShardApps, feed.Entry{Op: feed.OpPut, ID: g.ID, App: &g}, env.Seq)`; `DeleteMissing`; for each ID of `appguide.Uncovered(env.Apps, env.Mapping.Products())` (skip when `env.Mapping` is nil) a `log.Warn` and `Stats.Warnings++`. `run` calls `loadApps(cfg.AppsFile)` right after `loadMapping`, before the upload client and the store, and sets `env.Apps`. `allSources` puts `appsrc.New()` after `mappingsrc.New()`. Add `apps_file: ""` under `mapping_file` in the three config files, and "An empty `apps_file` uses the app guidance that is built into the binary." to `deploy/README.md`. In `NOTICE.md` add the line "- `apps`: Flare's own app guidance (`mapping/apps.yaml`). It holds no data of a source." after the `mapping` line.
- [ ] **Step 4: Run** the three packages and `go test ./internal/publish/` (the notice test) and see them pass. Prove the run test: move `loadApps` after the sources, see it fail, restore.
- [ ] **Step 5: Run the full verification and commit**

```bash
git add internal/source/appsrc/appsrc.go internal/source/appsrc/appsrc_test.go internal/source/source.go internal/config/config.go internal/config/config_test.go internal/pipeline/pipeline.go internal/pipeline/pipeline_test.go pipeline.example.yaml deploy/docker/pipeline.yaml deploy/ci/pipeline.yaml deploy/README.md internal/publish/NOTICE.md
git commit -m "Publish the app guidance as the apps shard, and stop a run before any download when the file is bad"
```

### Task 5: The engine stores and syncs the `apps` shard

**Files:**
- Create: `testdata/golden/feed/seq1/apps.jsonl`
- Modify: `internal/edb/schema.sql`, `internal/edb/edb.go` (`applyEntry`, `clearShard`, the `ResetFeed` table list, `prunable`, a new reader), `internal/feedsync/feedsync.go` (`NeededShards`), `internal/engine/engine.go` (the doc comment of `coreShard` only), `testdata/golden/feed/README.md` (the body list: add `app`)
- Test: `internal/edb/edb_test.go`, `internal/edb/storage_test.go`, `internal/feedsync/feedsync_test.go`, `internal/testfeed/testfeed_test.go`, `internal/engine/engine_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces:
  - table `app_guides (id TEXT PRIMARY KEY, json TEXT NOT NULL) WITHOUT ROWID`; `schemaVersion` stays 6 (R509)
  - `func (d *DB) AppGuides() ([]feed.AppGuide, error)`, ordered by id; an empty table gives an empty slice and no error
  - `feedsync.NeededShards` always holds `feed.ShardApps` (R508)
  - the golden feed has the shard `apps` with `default`, `default-relaunch` (the exact copy) and `chrome` (bundle `com.google.Chrome`, `updates: self`, two steps that use `{name}`, `relaunch_steps` of one step, casks `[google-chrome]`, a description and both links). There is no entry for `firefox`: Task 6 and the owner's QA use Firefox to see the default steps.

- [ ] **Step 1: Write the failing tests:**
  - `edb_test.go`, `TestTheAppsShardStoresPutsDeletesAndSnapshots`: `ApplyShard("apps", false, ...)` with 2 puts gives 2 `AppGuides()`; a del gives 1; a snapshot with 1 other entry leaves only that one. `TestResetFeedDeletesEverything` also checks that `AppGuides()` is empty.
  - `storage_test.go`: a row in `TestPruneShardsKeepsNeededShardsCoreShardsAndShardsNeverMarkedNeeded`: an `apps` shard last needed long ago and not in `needed` is kept.
  - `feedsync_test.go`: `TestNeededShards` `always` gets `"apps"`; update the `Applied` list near line 220 if the golden feed now applies `apps`.
  - `testfeed_test.go`: `wantShards` gets `"apps"`.
  - `engine_test.go`: `TestAMissingOrStaleAppsShardKeepsCoverage`: `coverage(o, folders, clean, dock, map[string]string{"apps": "not in the feed"}, []string{"apps"})` and the same with `apps` only stale (missing empty) are both non-nil. `TestAFeedWithoutTheAppsShardListsItMissing` (in `internal/engine/macapps_test.go`, set up as `TestMacAppsOddPlistGivesNotSureAndNotChecked`: `codeOptions`, then `Areas = []string{AreaMac}` and `Procs = noProcs{}`, with a `Google Chrome.app` written under `o.Root`): with a feed built from `seq1` without `apps.jsonl` (copy the approach of `feedWithoutNPM`), the scan gives `out.Missing == ["apps"]`, no error, and Chrome findings whose `update_app` action has the three default steps.
- [ ] **Step 2: Run** `go test ./internal/edb/ ./internal/feedsync/ ./internal/testfeed/ ./internal/engine/` and see the new tests fail.
- [ ] **Step 3: Implement.** In `applyEntry` a case `feed.ShardApps` with `applyJSON(tx, put, e.ID, e.App, "DELETE FROM app_guides WHERE id = ?", "INSERT OR REPLACE INTO app_guides (id, json) VALUES (?, ?)")`; in `clearShard` `DELETE FROM app_guides`; add `app_guides` to the `ResetFeed` list; `prunable` returns false for `feed.ShardApps`; `AppGuides` uses `queryJSON`. Add one sentence to the `coreShard` comment: the `apps` shard is guidance only, so it is not core and a missing one keeps the coverage (R508). Comment the schema decision at `schemaVersion` (R509). Write `apps.jsonl` (one JSON line per entry, `{"op":"put","id":...,"app":{...}}`).
- [ ] **Step 4: Run** the four packages and `go test ./internal/harness/ -run TestGolden` and see them pass (the golden cases compare `missing`, so they fail without `apps.jsonl`). Prove the coverage test: add `feed.ShardApps` to `coreShard`, see it fail, restore.
- [ ] **Step 5: Run the full verification and commit**

```bash
git add internal/edb/schema.sql internal/edb/edb.go internal/edb/edb_test.go internal/edb/storage_test.go internal/feedsync/feedsync.go internal/feedsync/feedsync_test.go internal/testfeed/testfeed_test.go internal/engine/engine.go internal/engine/engine_test.go testdata/golden/feed/seq1/apps.jsonl testdata/golden/feed/README.md
git commit -m "Sync and store the apps shard on every scan; a missing apps shard keeps the coverage"
```

### Task 6: Each app action gets its steps and the Homebrew command

**Files:**
- Create: `internal/finding/apps.go`, `internal/finding/apps_test.go`
- Modify: `internal/finding/finding.go` (`Finding`), `internal/inventory/homebrew/homebrew.go`, `internal/engine/engine.go` (`Run`, after the end-of-life findings are added and sorted, before `storeFindings`)
- Test: `internal/inventory/homebrew/homebrew_test.go`, `internal/appguide/repo_test.go`, `internal/engine/macapps_test.go`

**Interfaces:**
- Consumes: Task 1 (`feed.AppGuide`, `feed.ValidCaskToken`, the constants), Task 5 (`(*edb.DB).AppGuides`).
- Produces:
  - `Finding.App *feed.AppGuide \`json:"-"\``: the named entry of the app of the finding (never a default), set by `ApplyAppGuides`; `internal/things` reads it (R511).
  - `type finding.AppGuides struct` (unexported fields)
  - `func finding.NewAppGuides(entries []feed.AppGuide, products []feed.Product, caskroom map[string]bool) AppGuides`: indexes the entries by bundle ID and the products by ID; a missing `default` or `default-relaunch` entry is taken from `BuiltInAppDefaults()`.
  - `func finding.BuiltInAppDefaults() []feed.AppGuide`: the two default entries with the exact copy; the only app guidance in the engine's code.
  - `func (g AppGuides) Entry(c inventory.Component) (feed.AppGuide, bool)`: the entry of `c.App.BundleID`; for a host engine component (`c.App.HostProduct` set) the first entry that names a bundle ID of that product (R505); false for any other component.
  - `func finding.ApplyAppGuides(fs []Finding, g AppGuides)`: changes `fs[i].Action` and `fs[i].App` in place.
  - `func homebrew.CaskTokens(comps []inventory.Component, nc []inventory.NotChecked) map[string]bool`: the folder name of each `KindCask` component (`SourceID`) and of each `KindCask` not checked entry whose `Location` is `<...>/Caskroom/<token>/<version>` (R510).

`ApplyAppGuides`, for each finding whose component is `KindApp` or a host engine component and whose action type is `update_app` or `relaunch` (R514):

```
entry, named := g.Entry(c)
if !named { entry = default (or default-relaunch below) }
nameFill := entry.Name if named, else appName(c, <name that buildAction gives>)   // R504
if type == relaunch:
    steps = entry.RelaunchSteps if named and non-empty, else default-relaunch steps; command = ""
else:
    steps = entry.UpdateSteps (default steps when not named)
    token = first of entry.Casks then product.Casks (product = HostProduct, else c.Name)
            that passes feed.ValidCaskToken and is in caskroom                     // R506
    if token != "":
        command = "brew upgrade --cask " + token
        if !(named && entry.Updates == homebrew_only): append "Or, because Homebrew installed {name}, run the command below."
fill {name} in every step with nameFill; keep the title and the type
fs[i].App = &entry when named
```

- [ ] **Step 1: Write the failing tests:**
  - `apps_test.go`, `TestApplyAppGuidesGivesEachAppActionItsSteps`, one table. Entries: `chrome` (bundle `com.google.Chrome`, self, steps `["Open {name}.", "Choose {name}, then About."]`, relaunch steps `["Click Relaunch in {name}."]`, casks `[google-chrome]`), `arc` (bundle `company.thebrowser.Browser`, self, steps `["Open {name} and choose Check for Updates."]`, no casks, no relaunch steps), `brewonly` (bundle `com.example.brew`, homebrew_only, steps `["Run the command below."]`, casks `[example-brew]`), `firefox` (bundle `org.mozilla.firefox`, casks `[firefox, firefox@esr]`), `bad` (bundle `com.example.bad`, casks `["a;rm"]`), plus the defaults. Products: `chrome` (casks `google-chrome`), `arc` (bundle `company.thebrowser.Browser`), `mystery` (bundle `com.example.mystery`, casks `[mystery]`, no entry). Rows, each asserting `Steps`, `Command`, `Title` unchanged, and whether `App` is set:
    1. chrome `update_app`, empty Caskroom: steps `["Open Google Chrome.", "Choose Google Chrome, then About."]`, no command, `App` is chrome.
    2. chrome `update_app`, Caskroom `{google-chrome}`: those steps plus "Or, because Homebrew installed Google Chrome, run the command below.", command `brew upgrade --cask google-chrome`.
    3. relaunch with the cask installed: chrome `relaunch`, Caskroom `{google-chrome}`: steps `["Click Relaunch in Google Chrome."]`, no command.
    4. arc `relaunch` (no relaunch steps): `["Quit Arc and open it again, so the downloaded update is used."]`.
    5. host engine of Arc with google-chrome in the Caskroom: component `{Kind: app, Name: "chrome", App: {HostProduct: "arc"}, Location: /Applications/Arc.app}`, type `update_app`, title "Check Arc for an update": Arc's steps, no command, `App` is arc.
    6. brewonly, Caskroom `{example-brew}`: steps `["Run the command below."]` (no "Or" step), command `brew upgrade --cask example-brew`.
    7. Firefox ESR: component with `App.Channel: "esr"`, Caskroom `{firefox@esr}`: command `brew upgrade --cask firefox@esr`.
    8. a token that fails the pattern: bad, Caskroom `{"a;rm"}`: no command.
    9. a mapped app with no entry: mystery at `/Applications/Mystery.app`, Caskroom `{mystery}`: the three default steps with "Mystery", the "Or" step, command `brew upgrade --cask mystery`, `App` nil.
    10. an older feed with no entries (`NewAppGuides(nil, products, nil)`): chrome gets the three built-in default steps with "Google Chrome", `App` nil.
    11. a cask in the Caskroom that neither the entry nor the product names (`{google-chrome@beta}`): no command.
    12. chrome `remove_or_mitigate` and chrome `check_advisory`: the action is unchanged.
    13. an npm package finding: unchanged.
  - `homebrew_test.go`, `TestCaskTokensNamesEveryCaskFolder`: a cask component of `.../Caskroom/google-chrome/1.2`, a cask not checked entry at `.../Caskroom/cursor/1.2,abc`, and a formula component give `{google-chrome, cursor}`.
  - `repo_test.go`, `TestTheBuiltInDefaultsAreTheDefaultsOfTheAppsFile`: `finding.BuiltInAppDefaults()` equals the `default` and `default-relaunch` entries of `mappingdata.Apps`.
  - `macapps_test.go`, `TestAChromeThatHomebrewInstalledGetsItsStepsAndTheCaskCommand`: a root with a copy of `mac-apps`' `Google Chrome.app` and a folder `opt/homebrew/Caskroom/google-chrome/100.0.4896.60`, scanned with the golden feed: each Chrome finding has command `brew upgrade --cask google-chrome` and the two steps of the golden chrome entry plus the "Or" step.
- [ ] **Step 2: Run** `go test ./internal/finding/ ./internal/inventory/homebrew/ ./internal/appguide/ ./internal/engine/` and see them fail.
- [ ] **Step 3: Implement** `apps.go`, `CaskTokens` and the `Finding.App` field. In `Run`: `guides, err := db.AppGuides()`, then `finding.ApplyAppGuides(fs, finding.NewAppGuides(guides, products, homebrew.CaskTokens(comps, out.NotChecked)))`, after `fs` is sorted and before `storeFindings`, so the stored findings, the things and `flare_actions` all see it. Leave `cacheVersion` at 22 and say why in the commit body (R512). Comments cite spec 5.3 and 5.4 and the rulings.
- [ ] **Step 4: Run** the packages and `go test ./internal/harness/ -run TestGolden`, and see them pass. Prove row 5: let `Entry` use `c.Name` for a host engine, see the row fail, restore.
- [ ] **Step 5: Run the full verification and commit**

```bash
git add internal/finding/apps.go internal/finding/apps_test.go internal/finding/finding.go internal/inventory/homebrew/homebrew.go internal/inventory/homebrew/homebrew_test.go internal/appguide/repo_test.go internal/engine/engine.go internal/engine/macapps_test.go
git commit -m "Give each app update its steps from the apps shard, and the brew command when Homebrew installed the app"
```

### Task 7: The thing of an app: description, links and effort

**Files:**
- Modify: `internal/things/things.go` (`Thing`, the effort codes and labels, `makeThing`, `effort`)
- Test: `internal/things/things_test.go`

**Interfaces:**
- Consumes: Task 6 (`Finding.App`).
- Produces:
  - `Thing.Description string \`json:"description,omitempty"\``, `Thing.ReleaseNotesURL string \`json:"release_notes_url,omitempty"\``, `Thing.HomepageURL string \`json:"homepage_url,omitempty"\``: set for an app thing from the `App` of its most urgent finding that has one; empty for every other thing.
  - `const things.EffortAppStore = "app_store"` (label "Update in the App Store"), `const things.EffortDownload = "download"` (label "Download the new version"), with a comment that the spec gives the words (spec 5.3, R507).
  - `effort` takes the entry's `updates` as a new last parameter.

- [ ] **Step 1: Write the failing tests:**
  - `TestAnAppThingTakesTheGuideOfItsEntry`: two findings of one app at one path, the less urgent one with `App` set (description, both links): the thing has the three fields; a thing whose findings have no `App` has none; a repo thing has none.
  - Rows in `TestTheEffortFollowsTheMainActionAndTheKind`: app `update_app` with `updates: app_store` gives `app_store`; `vendor_download` gives `download`; `homebrew_only` with a command gives `one_command`; `homebrew_only` without a command gives `update`; `self` with a command gives `update`; `app_store` with a `relaunch` main action gives `relaunch`; the host engine of an app with `vendor_download` gives `check_update`. Each row checks the code and that the label is not empty.
- [ ] **Step 2: Run** `go test ./internal/things/` and see it fail.
- [ ] **Step 3: Implement.** The effort rule comes after the switch on the action type and after the host engine test, only for `kind == KindApp` and `a.Type == finding.ActionUpdateApp`.
- [ ] **Step 4: Run** `go test ./internal/things/ ./internal/engine/ ./internal/agent/` and see them pass. Prove one effort row: swap the two new codes, see it fail, restore.
- [ ] **Step 5: Run the full verification and commit**

```bash
git add internal/things/things.go internal/things/things_test.go
git commit -m "Give an app thing the description and links of its entry, and the effort of how the app updates"
```

### Task 8: The MCP answers carry the description

**Files:**
- Modify: `internal/agent/tools.go` (`smallFields`, the `Description` of `flare_updates` and `flare_update`)
- Test: `internal/agent/tools_test.go`

**Interfaces:**
- Consumes: Task 7 (`Thing.Description`, `ReleaseNotesURL`, `HomepageURL`), Task 6 (`Finding.App`).
- Produces: `flare_updates` gives `description` in the small form (not the links: the small form stays small, spec 5.3); `flare_update` gives all three, because it passes every field that is not in `bigFields`.

- [ ] **Step 1: Write the failing test** `TestAnAppThingGivesItsDescriptionToTheAgent`: findings from `appFinding` with `App` set (description and both links) and an action with two steps, saved with `savedScan`. `flare_updates` gives the update of the app with `description` and without `release_notes_url`; `flare_update` with its `update_id` gives, in the `update` object, `description`, `release_notes_url` and `homepage_url`; `flare_actions` gives the action with its two steps.
  The rename commit may have renamed the test helpers (`appFinding`, `savedScan`, `thingByID`): use the names that `tools_test.go` has then. The output schema of `flare_update` needs no change, because only the top-level fields are typed (R476).
- [ ] **Step 2: Run** `go test ./internal/agent/ -run TestAnAppThingGivesItsDescriptionToTheAgent` and see it fail on `flare_updates`.
- [ ] **Step 3: Implement.** Add `"description"` to `smallFields` after `"name"`. In the `flare_updates` description add "an app also gives a one-sentence description"; in the `flare_update` description add "an app also gives its description, its release notes link and its home page, and the update steps of its actions".
- [ ] **Step 4: Run** `go test ./internal/agent/` and see it pass, the size budget tests too.
- [ ] **Step 5: Run the full verification and commit**

```bash
git add internal/agent/tools.go internal/agent/tools_test.go
git commit -m "Give the description of an app thing in flare_updates, and its links in flare_update"
```

### Task 9: The app shows the description and the release notes link

**Files:**
- Modify: `app/Sources/FlareKit/Model/ScanOutput.swift` (`Thing`), `app/Sources/FlareKit/Present/DetailWords.swift`, `app/Sources/FlareKit/Views/DetailView.swift` (`header`, the row of the open button)
- Test: `app/Tests/FlareKitTests/ScanOutputTests.swift`, `app/Tests/FlareKitTests/DetailWordsTests.swift`, `app/Tests/FlareKitTests/RenderTests.swift`

**Interfaces:**
- Consumes: Task 7 (JSON `description`, `release_notes_url`).
- Produces:
  - `Thing.about: String?` (key `description`; absent or `""` is nil; the name `about` avoids `description`, which reads as `CustomStringConvertible`)
  - `Thing.releaseNotesURL: URL?` (key `release_notes_url`, through `webLink`, as `dependabotURL`)
  - `func releaseNotesLink(for thing: Thing) -> URL?` in `DetailWords.swift`: the URL only for `kind == "app"`.

- [ ] **Step 1: Write the failing tests:**
  - `ScanOutputTests`: a parameterized test `anAppThingDecodesItsDescriptionAndReleaseNotes` with rows: both present (`https://` link kept); `"description": ""` gives nil; a `file:///etc/passwd` link gives nil; both absent give nil.
  - `DetailWordsTests`: `releaseNotesLink` rows: an app with a link gives it; an app without gives nil; a `repo` thing whose JSON has a link gives nil.
  - `RenderTests`: `theDetailOfAnAppWithStepsAndReleaseNotesRenders`, as `theDetailOfAnAppWithFlawsRenders`, with a thing that has a description, a release notes link and an action with three steps.
- [ ] **Step 2: Run** `(cd app && swift test)` and see them fail to build.
- [ ] **Step 3: Implement.** Decode the two fields. In `header`, under `RowTitleText`, show `about` (font 12, `Theme.soft`, up to 3 lines, `fixedSize(horizontal: false, vertical: true)`) before the subtitle. Put the open button and `WebLinkLabel(words: "Release notes", url:)` in one `HStack` (button, `Spacer`, link, as `RepoButtons` lays out Dependabot); when there is a link and no open button, the link shows alone. The app loads no link itself: `Link` hands it to the default browser (R515). `ActionBlock` needs no change.
- [ ] **Step 4: Run** `(cd app && swift test)` and see it pass. Run `scripts/app-fixture.sh`; if `app/Tests/FlareKitTests/Fixtures/output.json` changed, run `swift test` again and add it to the commit.
- [ ] **Step 5: Run the full verification and commit**

```bash
git add app/Sources/FlareKit/Model/ScanOutput.swift app/Sources/FlareKit/Present/DetailWords.swift app/Sources/FlareKit/Views/DetailView.swift app/Tests/FlareKitTests/ScanOutputTests.swift app/Tests/FlareKitTests/DetailWordsTests.swift app/Tests/FlareKitTests/RenderTests.swift
git commit -m "Show the description of an app and a link to its release notes in the detail view"
```

### Task 10: Docs, rulings and the owner's check

**Files:**
- Modify: `AGENTS.md`, `docs/DECISIONS.md`, `docs/QA.md`, `docs/superpowers/rulings.md`, `docs/diagrams/pipeline.html`, `docs/diagrams/engine.html`

- [ ] **Step 1: `AGENTS.md`.** Search for each old claim first. Rows:
  - `internal/feed/`: the `apps` shard (`AppGuide`, `Entry.App`, `ValidCaskToken`).
  - New row `internal/appguide/`: parses and checks an apps file (spec 5.2), `Uncovered`, and `repo_test.go`, the check of `mapping/apps.yaml` (`go test ./internal/appguide/`, R513).
  - `internal/source/`: `appsrc` in the list, which writes the shard `apps` and warns for a `macapp` product with no entry.
  - The `internal/mapping/` row: add `mapping/apps.yaml` (the app guidance; a change does not convert the CVE records again) and `mapping/README.md`; `mapping/embed.go` also embeds `apps.yaml`.
  - `internal/pipeline/`: the apps file is loaded and checked with the mapping, before any download. `internal/config` part of the `internal/fetch/` row: `apps_file`.
  - `internal/edb/`: the table `app_guides`, schema still 6 (R509). `internal/feedsync/` and `internal/engine/`: every scan needs `apps`; it is not core, so a missing one keeps the coverage (R508).
  - `internal/finding/`: `ApplyAppGuides`, `Finding.App`, `BuiltInAppDefaults`, the command rule (R506). `internal/things/`: `description`, `release_notes_url`, `homepage_url`, and the effort codes `app_store` and `download` (R507). `internal/agent/`: `description` in the small form. `internal/inventory/homebrew/`: `CaskTokens`. `app/`: the description and the "Release notes" link of the detail view.
  - Landmines: add "**Commands are never data.** No text of the feed or of `mapping/apps.yaml` goes into a command. The engine builds the one command of app guidance, `brew upgrade --cask <token>`, from a token that passes `feed.ValidCaskToken` and is a folder in the Caskroom." (R516).
  - "How instructions are organized": add "the app guidance check in section 4j" to the `docs/QA.md` line.
- [ ] **Step 2: `docs/DECISIONS.md`.** "Last update" line. Section 1: a row "App guidance in the feed (`apps` shard)": built, plan and spec paths, waits for the owner's check in `docs/QA.md` section 4j. Section 3, dated 2026-11-09 and marked (owner): update steps for apps and the option to open the app; for an app that updates itself and that Homebrew installed, its own steps first and the Homebrew command as the alternative, and no command while an update waits for a relaunch ("go with recommendation"); the guidance is published data, not code; an entry holds all the guidance data for its app. Section 4: item 16, "Check rulings R503 to R516 of the app guidance". Next list: "App guidance, the owner's check: `docs/QA.md` section 4j, steps 1 to 6. Check rulings R503 to R516 (section 4, item 16)." Documents: the spec and the plan.
- [ ] **Step 3: `docs/QA.md` section 4j "App guidance, please verify"**, after 4i, **(owner)**:
  1. **The test feed, with no live feed.** Make a temp folder `<tmp>` and `mkdir -p <tmp>/home`, and give every path below as an absolute path, as `scripts/app-fixture.sh` does. `--data` in `<tmp>` keeps the scan off `~/Library/Application Support/Flare/`, and `--feed` with `--pubkey` keep it off the real feed. `make engine`, `go run ./scripts/build-test-feed <tmp>/feed`, then `bin/flare-engine scan --format json --areas mac --data <tmp>/data --feed <tmp>/feed --pubkey <repo>/testdata/golden/feed/test.key.pub --root <repo>/testdata/golden/layer1/mac-apps/input/root --home <tmp>/home`. The Google Chrome thing has the steps of the test entry, its description and both links. Run it again with the root of `mac-firefox-channels`: Firefox, which the test file does not name, has the three default steps.
  2. **The first publish.** After the commits reach the writer of the feed (the CI workflow or `make docker-rebuild`), the run summary has the source `apps` with 12 puts, and `flare-pipeline runs --sources` shows it.
  3. **The app.** After a scan, the detail view of Chrome and of Arc shows numbered steps, the description under the name and "Release notes". The link opens in the default browser. An app that Homebrew installed shows the `brew upgrade --cask` command as the last way; an app with an update that waits shows only the relaunch step.
  4. **The agent.** `flare_updates` gives the description of the app things; `flare_update` on Chrome gives the steps, the description and both links; `flare_actions` gives the steps.
  5. **A change with no new build.** Change one step of the Chrome entry in `mapping/apps.yaml`, run `go test ./internal/appguide/`, commit and push. After the next publish and one scan, the app shows the new step; the app was not built again. Then undo the change the same way.
  6. **An older feed.** Nothing to do: Task 5 and Task 6 test it. Tell the agent if an app thing ever shows no steps.
- [ ] **Step 4: `docs/superpowers/rulings.md`**: a new section "App guidance (plan 2026-11-09)" with R503 to R516 as this plan words them (decision, reason, cost if wrong). R516 says that it changes where a rule of `AGENTS.md` would put such a rule, in those words.
- [ ] **Step 5: Diagrams.** `docs/diagrams/pipeline.html`: the source `apps` (from `mapping/apps.yaml`) and the shard `apps`. `docs/diagrams/engine.html`: the shard `apps` into the engine database, and the step "app guidance" after the findings are built.
- [ ] **Step 6: Run** `NODE_OPTIONS= node scripts/check-agent-docs.mjs` and the full verification, then commit

```bash
git add AGENTS.md docs/DECISIONS.md docs/QA.md docs/superpowers/rulings.md docs/diagrams/pipeline.html docs/diagrams/engine.html
git commit -m "Document the app guidance: the repo map, the rulings, the owner's decisions and the owner's check"
```
