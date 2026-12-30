# app: the menu bar app

The Swift package of the macOS menu bar app. `swift test` here runs the tests. This guide holds only what the code does not make plain. For a rule of one view or one press, read the doc comment of its function and its test. For the look, read `docs/DESIGN.md`.

## Safety

- The app runs no command of a thing. It only opens and copies (`Places/Opener.swift`), and makes the empty agent folder of an agent link on a press.
- It runs only `flare-engine` from its bundle. Every subcommand and flag is a constant in `Engine/EngineRunner.swift`; only folder paths, thing keys and areas are appended.
- "Launch Docker" finds Docker.app by the fixed bundle ID `com.docker.docker`, and "Open Settings" of the Chrome note opens one fixed URL (Full Disk Access). Neither comes from text of the feed or of a scan.
- The drag helper of "Open Settings" reads only the owner PID, the layer and the bounds of windows (never a window name), logs none of it, and offers the app bundle for a drag with copy only (`Watch/AccessHelper.swift`).
- The installed app scans the owner's real engine database. Never run it during a task.
- `app/Sources/FlareFilter/` is a macOS system extension. Never run, install or activate it during a task. Its policy and the host controller are in `app/Sources/FlareNetwork/`. Only the app starts the controller. Test with local fixtures, never live traffic.

## Map

Names are relative to `app/Sources/FlareKit/` unless they say otherwise. No guide may sit under `app/Sources/`: SwiftPM warns about it, and the docs gate refuses it.

| Folder | What |
|---|---|
| `app/Sources/Flare/` | The executable: `FlareApp.swift` (entry point, `AppModel`, `AppDelegate`, the scenes), `SparkleUpdater.swift` and `LaunchPreview.swift` (the empty state preview of a local build). Only this target links Sparkle (2.6.4, pinned with `exact:`). It has no tests. |
| `Model/` | The decoded engine output. |
| `Engine/` | `EngineRunner` (runs `flare-engine`) and `Scheduler` (one scan at a time). |
| `Watch/` | File events, the feed check, the Docker launch, the Chrome access check and its drag helper. |
| `Present/` | The rules of what the views show. `ConnectionInbox.swift` groups live matches outside scan output so a scan cannot clear the inbox. |
| `Panel/` | The views of the two-part panel: the list column and the pane. |
| `MenuBar/` | Flare's own status item and panel, and the window of "Keep open in a window". |
| `Views/` | Shared view pieces: `Theme.swift` (the only palette), buttons, form controls, the scroll fade, glyphs. |
| `Settings/` | The five Settings tabs (General, Code Folders, Agent Access, Sources, About) and their models. |
| `Welcome/` | The welcome window of the first launch. |
| `Tell/` | Notifications: the gate (`Teller`), the daily summary, where a click goes. |
| `Check/`, `Ignore/`, `Places/`, `Update/` | "Check again", Ignore and Undo, open and copy, and the update model. |
| `app/Tests/FlareKitTests/` | The tests (Swift Testing). |
| `app/Resources/` | The app icon, the `.dmg` layout, the Desktop Extension and the art of the panel (`art/`). |

## How the app is built

- **Rules in `Present/`, layout in `Panel/`.** One rule is one function with a table test. A view calls the rule and never copies it. `Presenter.panelSight` gives all that the panel shows at one moment; the views draw it and the keys read it.
- **Each press is one function** in `Present/PanelPresses.swift`. The views, the keys and the tests call the same function.
- **`PanelModel` holds the state of the panel** for the life of the app: the selection of each tab, the search, the status view, Settings in the pane. The search, the status view and Settings are looks: they cover the pane and change no selection.
- **Settings is a look of the pane** (ruling R838): `Panel/SettingsPane.swift` draws the strip and the tab, and `SettingsParts` carries what the tabs need from `FlareApp.swift`. The app has no Settings scene; the welcome scene adds "Settings…" to the app menu. `Settings/SettingsFront.swift` only owns the Dock icon of the welcome window and of the window of "Keep open in a window".

## Facts that cost time when you do not know them

- **The panel is not a SwiftUI scene.** `MenuBar/MenuBarController.swift` owns an `NSStatusItem` and a borderless `NSPanel`, because no public call opens a `MenuBarExtra` from code. Use public AppKit calls only.
- **The panel keeps its views between opens**, and closes when it loses the key state. So view state stays over a close, and `onAppear` is not "the panel opened": use `onPanelLeave` and `onFirstAppear` (`MenuBar/PanelLeave.swift`).
- **The panel gets its frame before its content** (`holdContent`). Content that goes in first lays out in a panel of 1 by 1 point, and a scroll by code then goes to a wrong place.
- **One hosting view moves between the panel and the window** of "Keep open in a window". A move changes no view identity. The content reads its surface from the environment (`panelSurface`).
- **The menu bar panel cannot hold a sheet.** A dialog that needs a window shows on the welcome window or on the window of "Keep open in a window", or as a window of its own (`Present/DialogPlace.swift` decides). The question before agent access goes on is drawn in the pane (`PaneAccessQuestion`).
- **Key equivalents run before the first responder.** The hidden buttons of the keys (`Present/PanelCommand.swift`, `isEnabled`) must be off where a field takes the same key.
- **Text draws with no font smoothing.** macOS reads the setting one time in a process, so `drawTextWithoutSmoothing` runs first in `main` and in a constructor of the test bundle.
- **Updates are on only in a release build** (an https feed URL and a public key in the bundle).
- **Only a `make app` build has the empty state preview.** `scripts/build-app.sh` with no option compiles with `FLARE_PREVIEW`; then the launch argument `-FlarePreview all-clear`, `all-clear-ignored` or `empty-tab` hides things from what the app shows, for one launch (`app/Sources/Flare/LaunchPreview.swift`, `Present/EmptyStatePreview.swift`). It changes no data, and the ignore controller and the checks keep the real result. A notarized or released build has no code that reads the argument or calls the filter.
- **Never edit `Views/MenuGlyphData.swift` by hand.** `scripts/extract-icons.py` writes it.
- **Never edit `Views/AllClearArtData.swift` by hand.** `scripts/embed-art.py` writes it from `app/Resources/art/all-clear.svg`. The app replaces the style block of the drawing with the colors of `Theme.allClearArt` for the scheme of the view, because NSImage picks `prefers-color-scheme` by the appearance of the Mac.

## Tests

- Render tests draw views to PNG files in the render folder (`renderFolder` in `TestSupport.swift`), dark and light. Read a PNG to check a look.
- `HostedPanel` (`PanelTestSupport.swift`) holds a panel view in a window that never shows, for tests that measure a place or compare pixels. `init(openedAsThePanel:)` opens it as the app does.
- `PanelWalk` (`PanelWalkTests.swift`) plays presses and keys through the real press functions.
- The fixtures `output.json` and `docker-output.json` come from `scripts/app-fixture.sh`.
- No test makes the real status item, the real panel or a real dialog. What only the live app shows goes to the owner as a "please verify" list.
- A test run can hang. Give it a time limit: `perl -e 'alarm 900; exec @ARGV' swift test`. Use `--filter <name>` while you work, and the whole suite one time before a commit.
