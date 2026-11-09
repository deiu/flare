# App guidance in the feed (`apps` shard): design

Date: 2026-11-09. Status: approved by the owner on 2026-11-09 ("approved, build the apps shard").

Marks: **(owner)** the owner decided it; **(my call)** the author chose it, and the owner can change it; **(builder)** left to the builder.

## 1. Why

A dry run of the MCP server in Claude Desktop (2026-11-09) showed that an app thing gives no way to act: for Chrome and Arc, `action.command` and `action.steps` are empty, and the app shows only "Update <app>". An agent can only say "update Chrome".

The owner wants concrete update steps, and wants the knowledge about each app (what it is, how it updates, where its release notes are) to live in data that the feed publishes, not in the code of the Flare app or the engine, "so we can update the contents instead of releasing the app for every change to the apps" **(owner)**. "The app entries should have all the data for each app, so we don't have to hardcode it in the Flare app" **(owner)**.

## 2. Goals, non-goals, anti-goals

Goals:

- Every app thing has numbered update steps, in the app and in the MCP answers (`flare_thing`, `flare_actions`). An agent reads them through the MCP server; app things get no new "Copy prompt" button **(my call)**.
- The guidance of each app comes from a file in the repo, `mapping/apps.yaml`, that the pipeline publishes as a new signed shard, `apps`. A change to the file reaches every Mac at the next publish and sync, with no new app or engine build.
- An app that the file does not name still gets useful general steps.
- An app that Homebrew installed gets the command `brew upgrade --cask <token>`.
- The detail view of an app thing shows the description and a link to the release notes, next to the open button that it already has ("Open <App>", or "Switch to <App>" when an update waits for a relaunch; `app/Sources/FlareKit/Present/DetailWords.swift`).

Non-goals:

- No change to matching, severity or tiers. The `apps` shard is guidance only; the product mapping (`mapping/products.yaml`, the `mapping` shard) stays the only input of the match.
- No move of scanner logic into data (the Firefox channel file, the Chromium and Gecko version reads of `internal/inventory/macapps`). That is how Flare reads a Mac, not guidance for a person.
- No icons or images in the shard.
- No automatic update: Flare still runs nothing.

Anti-goals:

- A request to a vendor's site, or any per-app request: the release notes link is shown and opened by the person's browser only on a click (`docs/conventions/inventory-stays-on-the-mac.md`).
- A command that comes from the feed. A signed feed is the owner's, but a command text in data would let one bad edit hand every agent a command to run. Commands stay built by the engine from checked values (section 5.4) **(my call)**.
- A change to `apps.yaml` that makes the pipeline convert every CVE record again. That is why the data is not in `products.yaml`: a mapping change forces a full `cvelist` conversion.
- An engine that shows nothing when the feed has no `apps` shard yet (an older feed, or a failed sync).

## 3. Constraints

- The feed format, signing, the shard sync and the R68 drop check stay as they are. A new shard name is allowed: an older engine syncs only the shards it needs, so it ignores `apps`.
- The whole shard goes to every Mac (it is small: a few hundred entries at most), so the feed host learns nothing about which apps a Mac has.
- Text in the file is plain English (`docs/conventions/docs-in-simple-english.md`), because people read it in the app and agents quote it.
- The pipeline is the gate for the file: it refuses to publish a file that does not pass the checks of section 5.2.

## 4. What the owner decided

- Update steps for apps, and the option to open the app so the person can follow them **(owner, 2026-11-09)**.
- For an app that updates itself and that Homebrew installed, the app's own steps come first and the Homebrew command is an alternative; no command while an update waits for a relaunch **(owner)**, section 5.4. The open button exists already; it stays.
- The guidance is published data, not code **(owner)**.
- An entry holds all the guidance data for its app **(owner)**.

## 5. The design

### 5.1 The file `mapping/apps.yaml`

One entry per app, keyed by an `id`, matched to installed apps by bundle ID. Fields **(my call)**:

| Field | Required | What |
|---|---|---|
| `id` | yes | Stable ID, a-z, 0-9 and `-`. |
| `name` | yes | Display name, for example "Google Chrome". |
| `bundle_ids` | yes | One or more macOS bundle IDs. A bundle ID is in at most one entry. |
| `description` | yes | One sentence on what the app is, at most 140 characters. |
| `updates` | yes | How the app updates: `self` (it has its own updater), `app_store`, `homebrew_only`, `vendor_download` (download the new version from the vendor), or `macos` (it updates with macOS). |
| `update_steps` | yes | The numbered steps to update it, 1 to 6 steps, each at most 200 characters. |
| `relaunch_steps` | no | The steps when the update is downloaded and waits for a relaunch (the thing's effort `relaunch`). When absent, the general relaunch step is used. |
| `casks` | no | Homebrew cask tokens that install this app, for the `brew upgrade --cask` command (section 5.4). |
| `release_notes_url` | no | An `https://` link to the vendor's release notes or security page. |
| `homepage_url` | no | An `https://` link to the vendor's page for the app. |

Placeholders: a step may use `{name}` (the entry's name). Nothing else is filled in.

Two default entries, with no `bundle_ids`, give the general steps:

- `default`: for an app that no entry names. Steps such as: "Open {name}.", "In the menu bar, choose {name}, then Check for Updates. Some apps put it under Help or in Settings.", "If {name} came from the App Store, open the App Store and choose Updates instead."
- `default-relaunch`: "Quit {name} and open it again, so the downloaded update is used."

The first version of the file has an entry for each `macapp` product of `mapping/products.yaml` (Chrome, Arc, VS Code, Cursor, Docker Desktop, Firefox and the others there) **(my call)**. Only an app in the product mapping can get a finding and so a thing, so an entry for any other app would never show; adding apps to the mapping is a separate change, because a mapping change makes the pipeline convert every CVE record again. A check in the pipeline (section 5.2) warns when a `macapp` product has no entry. The builder writes the steps from each vendor's own help pages and cites the page in a YAML comment next to the entry. Safari is not in the file: it updates with macOS, and its thing already has the Software Update button.

### 5.2 The pipeline

- A new source, `apps`, next to `mappingsrc`, publishes the file as the shard `apps` (`feed.ShardApps`), one record per entry, with a put for a new or changed entry and a delete for a removed one, as the mapping source does. The file is embedded in the pipeline binary (`mapping/embed.go`), and `pipeline.yaml` may name another file (`apps_file`), as it can for the mapping **(my call)**.
- Checks before publish, each a clear error that stops the run with no publish: the fields of section 5.1, unique IDs, each bundle ID in one entry, the two default entries present, `https://` links only, no control characters, the length limits, only the `{name}` placeholder, cask tokens of `[a-z0-9][a-z0-9@._+-]*`.
- A change to `apps.yaml` never triggers a full run of another source.
- The R68 drop check covers the shard like any other.

### 5.3 The engine

- The engine syncs the `apps` shard on every scan that has app components, and stores it like the other shards.
- When the shard is missing (an older feed), the engine uses a built-in copy of the two default entries, so the steps never go empty. This built-in copy is the only app guidance in the engine's code. `missing_shards` lists `apps`, as for any missing shard **(my call)**.
- The action of each finding of an app (`buildAction` in `internal/finding/actions.go`, which `flare_actions` and the thing's main action both read) gets: the steps of its entry (by bundle ID), else the `default` steps; the `relaunch_steps` when its effort is `relaunch`; the command of section 5.4 when it applies.
- The thing gains `description`, `release_notes_url` and `homepage_url` from its entry, when it has one. The engine output and the MCP answers of `flare_thing` and `flare_things` (small form: `description` only) carry them.
- Findings are built again on each scan, so a changed entry reaches the app after one sync and one scan.
- The change of the effort word: an app with `updates: self` keeps the effort "Update"; `app_store` says "Update in the App Store"; `vendor_download` says "Download the new version" **(builder: the exact effort codes, kept within the existing set when one fits)**.

### 5.4 The Homebrew command

- The engine already scans the Caskroom (`internal/inventory/homebrew`). When a cask that the entry's `casks` names (or the mapping's `casks`, for an app in `products.yaml`) is installed, the app's action gets the command `brew upgrade --cask <token>` **(owner, 2026-11-09, "go with recommendation")**:
  - For an app with `updates: self`, the app's own update steps come first. The Homebrew command is an alternative: a last step says "Or, because Homebrew installed {name}, run the command below.", and the command field carries it. The thing keeps the effort "Update", not "One command", because these apps update themselves faster than the cask and the version that Homebrew knows can be older than the app (R10).
  - For an app with `updates: homebrew_only`, the command is the main way, and the effort is "One command".
  - When the effort is `relaunch` (an update is downloaded and waits), the action has only the relaunch steps and no command.
- The token is used only when it matches the pattern of section 5.2 and is the name of a folder in the Caskroom, so the command can never hold anything else.

### 5.5 The app

- The detail view of an app thing shows the description under the name, and a link button "Release notes" when the thing has `release_notes_url`; it opens the link with the default browser (`NSWorkspace.open`). It never loads the link itself.
- The steps already show as a numbered list (`ActionBlock` in `DetailView.swift`), and the open button exists; neither needs a change beyond the new steps.
- The app reads only what the engine gives; it has no app data of its own.

### 5.6 Docs

- `AGENTS.md`: the new file, source and shard in the repo map; the rule that commands are never data.
- `README.md` or a short `mapping/README.md`: how to add or change an app entry, with a check command (the pipeline's check runs without a publish, for example in a test; the builder chooses).
- `docs/QA.md`: an owner check: Chrome, Arc and an app not in the file show their steps; the release notes link opens in the browser; a change to one step in `apps.yaml` reaches the app after one publish and one scan, with no new build.

## 6. Left to the builder

- The record shape of the shard in `internal/feed` and the store schema in `internal/edb`.
- The exact effort codes of section 5.3.
- How the pipeline's checks are run by hand.
- The steps text of each first entry, from the vendors' help pages.
