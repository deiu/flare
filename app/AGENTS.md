# app: the menu bar app

The Swift package of the macOS menu bar app. `swift test` here runs the tests.

- Library `FlareKit` (`app/Sources/FlareKit/`): the model of the engine JSON output, the engine runner, the schedule, the watch, the presenter, the SwiftUI views, notifications, Settings and the welcome window.
- Executable `Flare` (`app/Sources/Flare/`): the entry point. Only it links Sparkle 2.6.4, pinned with `exact:` in `app/Package.swift` and `app/Package.resolved`. FlareKit never links Sparkle.
- `app/Resources/`: the app icon `AppIcon.icns` and its master `AppIcon-1024.png` (cut from the owner's design image by `scripts/extract-icons.py`), the `.dmg` window layout `dmg/` (used by `scripts/make-dmg.sh`), and the Desktop Extension `mcpb/` (`manifest.json` stays at version 0.0.0; `TestTheDesktopExtensionListsEveryToolWithItsTitle` in `internal/agent/tools_test.go` ties its tool list to the server).
- Tests: `FlareKitTests` (Swift Testing). The fixtures `output.json` and `docker-output.json` come from `scripts/app-fixture.sh`; `watchlist.json` and `watch-cases.json` are shared with the Go tests of `internal/watch/`. `RenderTests`, `TellRenderTests`, `SettingsRenderTests` and `WelcomeRenderTests` draw views to PNG files in the temporary folder.

## Safety

- The app runs no command of a thing. It only opens and copies (`Places/Opener.swift`), and makes the empty agent folder of the Claude link on a press (`claudeCardPress`, R760). On the press of "Launch Docker" it opens Docker.app, found by the fixed bundle ID `com.docker.docker` (`DockerLaunch.bundleID`), never by text of the feed or of a scan (R761).
- It runs only `flare-engine`: `scan`, `last`, `summary`, `settings`, `watchlist`, `feed-check`, `docker-events`, `mark --app --thing`, `folders set --app`, `worktrees on|off --app`, `agent enable --app`, `agent disable` and `agent setup --format json`.
- The installed app scans the owner's real engine database. Never run it during a task.

## Small folders

- `Model/`: the decoded engine output, `ScanArea`, and the protocols `FeedChecking` and `WatchListReading` (`WatchList.swift`).
- `Check/`: `CheckController` runs "Check again" as a one-area scan and turns the result into a `CheckOutcome`. It holds the checked card, with the tab of the press, until "Next", a step, a tab change or the panel leaves. A release or another hold during the check means no hold. A fixed card has no Ignore and no Check again.
- `Ignore/`: `PendingIgnores` and `IgnoreController` (Ignore, Undo and Show again through `flare-engine mark --app --thing`, and a note of 5 seconds). The app hides a thing at once; the engine applies the mark in the next scan.
- `Places/`: `EditorChooser` (apps that macOS says open both the folder and plain text, by remembered choice, then last use), `Copied` (the `cd` line and the prompts; each prompt holds "Show me each command, and run it only when I agree.", `agreeLine`), `Opener`, and `FolderMaking` with `DiskFolders`, which makes the one folder that the app makes, the agent folder of the Claude link (R760).
- `Update/`: `UpdateModel`. Updates are on only when `UpdateKeys.enabled`: an https `SUFeedURL` and a non-empty `SUPublicEDKey`, which only a release build has. With no `UpdateDriving` it shows nothing. Its `ready` feeds the bottom line and the gear item "Update to Flare X…".

## The folders under `app/Sources/`

No guide sits under `app/Sources/`: SwiftPM warns about every file in a target folder that is not a source or a declared resource, and the docs gate refuses an `AGENTS.md` or `CLAUDE.md` there. So each folder has a section here. Names below are relative to `app/Sources/FlareKit/` unless they say otherwise.

### `app/Sources/Flare/`: the executable

- `FlareApp.swift`: the menu bar entry point, `AppModel`, `AppDelegate` and `NoCodeObserver` (reads the code folders at launch and after each shown result).
- The window "Welcome to Flare" (`id` `welcome`) opens by itself only at a launch where `AppModel.showWelcome` is true (`welcomeDecision` gives `show` or `loginOnly` and the engine is in the bundle), through `defaultLaunchBehavior`, never from a saved window state. It opens centered. "Open Flare" closes it and opens the popover. `WelcomeFront` brings it to the front once, with no raised level.
- A quit never writes `welcomeShown` (`applicationShouldTerminate` sets `terminating`). `applicationShouldHandleReopen` returns false, so a reopen from Finder, or a click on the Dock icon while Settings is open (R765), shows no new window.
- `SparkleUpdater.swift`: the `UpdateDriving` of `UpdateModel`, made only when `UpdateKeys.enabled` is true. Gentle reminders: a scheduled check that finds an update calls `found(version:)` and opens no window. `allowedSystemProfileKeys` is empty, so no system profile is sent. Sparkle loads through the rpath `@executable_path/../Frameworks`.

### `Engine/`: the runner and the schedule

- `EngineRunner.swift` runs `flare-engine` from the bundle and decodes its JSON. Every engine argument list is a constant here.
- `Scheduler.swift`: one scan at a time. A quiet time of 60 seconds merges events into one scan; one pending scan holds the union of the reasons. A safety scan runs 24 hours after the start of the last full scan, with a 30 minute retry after a failure; a check does not move it. `check(area)` queues one-area scans (reason `checkAgain`) in the order mac, code, docker, after a running scan and behind a pending full scan. `untilIdle()` returns once nothing runs or waits. The `Teller` gate (`mayRecordScan`) decides `--notify` or `--keep-state`.
- `ScanReason.swift`: the reason words of the Health tab, `ScanReasonRecord` and `EventScanSetting` (the switch "Scan when something changes").

### `Watch/`: the event watch and the Docker launch

- `EventWatch.swift` runs `flare-engine feed-check` every 30 minutes; a newer feed asks for no scan while `Scheduler.lastScanFailed`. It keeps the `docker-events` stream; `dockerStarted()` starts it with its `ready` not counted, after a launch whose check covers it (R763). It reads `flare-engine watchlist` at its start, when the switch goes on, after a folder change and after each scan; the app keeps no copy of the lists.
- Two FSEvents streams (app folders, code folders) with file events, a latency of 1 second, and only the first 8 exclusions, because FSEvents takes no more.
- `DockerLaunch.swift`: "Launch Docker" of the bottom line. It opens Docker.app, probes with `docker-events` every 5 seconds until the first `ready`, then calls `EventWatch.dockerStarted()` and checks the Docker area once (`Scheduler.check(.docker)`). It never polls with scans. One wait at a time; it gives up after 2 minutes, when Docker.app does not open, or when the engine does not start, and a shown result with the images checked ends it. It is outside `EventWatch` so that it works with the switch "Scan when something changes" off (R761 to R764).
- `WatchRules.swift`: `classify` turns a file event into `apps` or `code`. `app/Tests/FlareKitTests/Fixtures/watch-cases.json` is the table that both `classify` and `internal/watch/` must pass.

### `Present/`: what the views show

- `Presenter.swift`: the screen state. `lastShown` keeps the item that an output drops. A failed scan shows `scanFailedLine`; its raw text goes to the Health tab.
- `Urgency.swift`: the tabs Urgent, High and Low (the engine's `today`, `this_week` and `later`), the tab rule, `CardWindow`, and the progress line, which shows only with news.
- `BottomLine.swift`: the one message of the bottom line, in this order: the Ignore note, an error, old data, a ready update, "Notifications are off", "Docker was not running" (every view), and last the Chrome note (main view only). Docker has its own message so that a Docker that is off for weeks does not hide the update or "Notifications are off" (controller ruling of 2026-11-16). `DockerStart` decides its button: "Launch Docker" when the popover found Docker.app, "Starting Docker…" with no button while a launch waits, else "Learn more" (R761).
- `PopoverRouter.swift`: what a notification click opens; a click on "Flare cannot see" opens Settings only once the popover's panel shows, at most about 1 second (`waitForPanel`, R765), so that the open closes the popover; the Ignored view goes back to the main view when its last row leaves; the Docker view keeps one open entry across Back. `PopoverCommand.swift`: the keys as hidden buttons (⌘R scans; no ⌘C).
- `CardDetails.swift`: the details block of the card: count chips, at most 2 fix lines (the packages of a repo plan once each, most urgent tier first, the Go version named "Go", else the titles of the other actions) and "+N more". `CardSteps.swift`: `cardEndButton` and `cardPrompt`; the Docker group card copies the prompt of the main entry that it shows (owner, 2026-11-17).
- `CheckResult.swift`: `updateNote` gives the "Updated to <version>" note of a thing that was updated and still has flaws. It also gives a note with no title for a "partly" or "not fixed" result of a thing with no update whose flaws are not all sure ("14 flaws may still be open:"); with no check it gives none for such a thing.
- `GoneResult.swift`: what the view of an item that a scan no longer lists says. `PlanFolds.swift`: how the fix plan folds; `PlanFoldsTests` hold the full rule.
- The Docker group (`DockerWords.swift`, `DockerRows.swift`, `ShownDockerGroup.swift`): one row, no Ignore on its card, the card label "Docker images" with "+N more in Docker images", and a notification opens the entry that holds its key.

### `Views/`: the SwiftUI views

- `MenuIcon.swift`: one 20 x 18 point image for each icon state, from `MenuGlyphData.swift` (generated by `scripts/extract-icons.py`; never edit it by hand). The VoiceOver label is "Flare, N urgent items".
- `PopoverView.swift`: "Scan now" is an arrow icon in the main view only; the gear menu has only "Settings…" and "Quit Flare". It asks `findClaude` and `findDocker` each time the panel shows, never on a draw. Every open of Settings from it first calls `closePanel` (`FlareApp.closePopover`, a click on the menu bar icon only while the popover shows), because Flare stays active while Settings is open and the popover would cover it (R765).
- `CheckViews.swift`: the result of a check. `UpdatedBox` replaces the red `StillThereBox` for "partly" and "not fixed" when `updateNote` is not nil; `NextUpCard` draws it with no check too (`now` is a property so a render test fixes the time). Only a flaw in doubt gives it the muted color; a note with no title has no title line. The detail view shows it only in its check result.
- `NextUpCard.swift`: "Details" (tooltip "View finding"), "Ignore", "Check again", and the end button. For an app, macOS or Safari it is a neutral open button with fixed words ("Open app", "Switch to app", "Open Settings", "Open App Store" for the effort `app_store`), whose tooltip and VoiceOver label name the app, and none when the bundle is gone (owner, 2026-11-18). A running Docker.app opens through `docker-desktop://dashboard/open`. For a repo, a Homebrew tool or a runtime with Claude Desktop installed it is the split button "Open in Claude" with "Copy prompt" in its menu; else "Copy prompt". A Homebrew tool and a runtime have no project folder, so their link opens Claude Code in the empty folder `~/Library/Application Support/Flare/agent` (`claudeAgentFolder`, R760), never in the home folder, whose files Claude Code would read without a question. The press makes that folder (`claudeCardPress`, through `FolderMaking`), never a draw; Flare never writes a file into it. A folder that cannot be made gives a copy of the prompt. Its tooltip and VoiceOver label are its own (`ClaudeLinkPlace`).
- The detail view: flaw rows open the advisory ("Attack report" and "Copy ID" in the context menu). Every detail view except the Docker group, an app, macOS and Safari has "Copy prompt" under its fix; a repo with a plan keeps only its own. The plan view names the folders of `same_in`, shows `worktree_note`, and shows `cooldown_commands` with "To keep the cooldown of N days:".
- Repo buttons: an editor menu from `EditorChooser`, with "Open Dependabot on GitHub". With Claude Desktop as the editor, the button opens its Code tab with the full prompt, or the short one when the full one is over `ClaudeLink.maxEncodedPrompt`; the person sends it, whatever the agent access. `claudeCodeOpen` is the one decision for this button and the card. Only a repo has this button, so `editorOpen` gives the link only for a repo; the detail view of a Homebrew tool or a runtime keeps "Copy prompt" (R760).
- `AllClearView.swift` and `NoCodeFoldersRow.swift`: with no code folder, "Nothing to do on your Mac" and the row "Flare checks no code yet.", shown only after a read of `flare-engine settings` that worked found no folder.
- `Buttons.swift`: the looks main, neutral and plain, `CopyLabel` ("Copied" for 2 seconds) and the hover fill of every button. `Theme.swift`: every color is a dark and a light pair.
- Layout: `CappedHeight` and `PinnedTop` give their real height on the first layout pass and keep no measured state. `PanelFit.swift` fits the popover's `NSPanel` to its content in the same layout pass, before AppKit draws, keeps the top edge, and fits at most once after an outside resize.

### `Tell/`: notifications

- `Teller.swift`: the gate. A scan or a summary may record and post only when the switch "Notifications" is on, macOS allows Flare's notifications, and a display is awake (`DisplayState.swift`, read after the permission). A refused scan runs with `--keep-state`. A launch only reads the permission and never asks.
- Held posts: a notification that is ready while the display sleeps waits (the newest of an ID wins) and counts as told. An open gate posts it; a sleeping display or no answer keeps it; the switch off or a "no" of macOS drops it. `DisplayWake.swift` reads the gate at wake, waits the quiet time and while the summary check runs, then asks for one scan (reason `displayWoke`) when a run was held.
- `Notifier.swift`: only an alert has a sound; every kind stays at the level "active"; a summary has no banner while the popover is open; a click on "Flare cannot see" opens the Health tab. `SystemNotifier` is made only in an app bundle.
- Also: `SummaryLoop.swift` (the daily summary, `flare-engine summary --record`), `BlindWatch.swift` (the app's "Flare cannot see" alert), `NotificationsOff.swift`.

### `Settings/`: the Settings window

- Every open of the window from Flare goes through `SettingsFront.open` (owned by `SettingsNavigation`, R765). It makes Flare a regular app (Dock icon from the bundle) and activates it, opens the window, then looks for it for about 3 seconds, makes it key and front, and brings it again (at most 4 times) while Flare is not active or the window not key. The close (`willCloseNotification`) or a timeout with no window ends the open; Flare becomes an accessory app again once no other window of Flare (the welcome, an update window) shows, so no Dock icon stays. The window comes from `SettingsFrontAnchor` in the root of `SettingsView` (only while it shows), else the one new window that is not a panel, a sheet or the welcome. Sheets never keep the Dock icon, because `endSheet` posts no willClose. Tests give the front a disabled log. Its logs: subsystem `dev.deiu.flare`, category `settings-front`. Set the tab or Health part before the open. The exception is the "Settings…" item that SwiftUI adds to the app menu; Flare is active there already.
- Every tab is a grouped `Form` in `SettingsForm`, as tall as its content up to `settingsMaxHeight`; a taller form scrolls. The layout answers its full height to an offer of 0, of infinity or of no height, and takes any other offer. The first group of every tab has no header. A one-line switch is a `LabeledContent` with the toggle's label hidden, so its row has one height on every layout pass.
- `GeneralTab.swift`: the switch "Notifications" (owned by the `Teller`) with the macOS state under it; the summary time is disabled while it is off. "Scan when something changes", "Start Flare at login", and "Appearance" (applied to the whole app through `NSApp.appearance`).
- `FoldersTab.swift`: the code folders (`folders set --app`). "Add Folder…" shows only after a read found no folder. The switch "Scan Git worktrees" runs `worktrees on|off --app`, then asks for a scan; its problem shows under the switch.
- `AgentTab.swift`: one switch (`agent enable --app`, `agent disable`), then "Connect an agent" and only the chosen setup (from `agent setup --format json`). A path with a control character is blocked. The first choice is Claude Desktop when its button can show, else Claude Code. "Connect to Claude Desktop" opens the bundled `Flare.mcpb`.
- `HealthTab.swift` (built by `Present/Health.swift`): a verdict first, "Scan Now" only when a scan can help, then rows that open to their raw lines. "Learn more" of the bottom line opens the row of its part.
- `SourcesTab.swift`: the data sources from `DataSources.swift`, the short form of `internal/publish/NOTICE.md`. A Go test compares their names; change both together.
- `AboutTab.swift`: a build with no release tag shows "Development build (<build>)". The group "Updates" shows only when updates are on.

### `Welcome/`: the welcome window of the first launch

- `WelcomeGate.swift`: `welcomeDecision`, from the defaults keys `welcomeStarted` (written when the window shows), `welcomeShown` (when it closes by any way except a quit) and `welcomeLoginPending` (with it, when it closes outside the Applications folders; cleared when one closes inside them), and whether the engine database exists. `welcomeShown` set: no window, except the Login page and Done when the login is pending, Flare is in Applications and the login item is neither on nor waiting for approval. `welcomeStarted` set: show again. Else show when there is no database; with one, mark it shown with no window (a person of an older build).
- `FolderSuggestions.swift`: folders directly in the home folder with a code name, never a link and never `~/Documents`, `~/Desktop` or `~/Downloads`, with a bounded count of Git repos. It reads folder names and `.git` only.
- `WelcomeModel.swift`: the pages Welcome, Your code, Notifications, Login and Done. "Continue" saves the selected rows with no open panel, and on `locked` waits with `Scheduler.untilIdle()`, at most 5 tries. The Notifications page shows only when macOS has not asked.
