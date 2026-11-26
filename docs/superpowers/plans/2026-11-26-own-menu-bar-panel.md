# Own Menu Bar Item and Panel Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Flare owns its menu bar item and its popover panel, so a notification click and "Open Flare" open the popover with public macOS calls only.

**Architecture:** A pure state type (`MenuBarState`) and a pure position function (`panelOrigin`) in FlareKit hold every decision, with table tests. An AppKit controller (`MenuBarController`, FlareKit) owns the `NSStatusItem` and an `NSPanel` that hosts today's SwiftUI popover content, and applies the decisions. The `Flare` target drops the `MenuBarExtra` scene and wires the controller in place of `openPopover` and the private call of R792.

**Tech Stack:** Swift 6.1+ (strict concurrency), AppKit, SwiftUI, Swift Testing. macOS 15 and later.

**Spec:** `docs/superpowers/specs/2026-11-26-own-menu-bar-panel-design.md` (approved by the owner on 2026-11-26, "yes go"). Read it in full before each task; its appendix holds the facts of the test app that the owner checked.

## Global Constraints

- Read `AGENTS.md` (root) and `app/AGENTS.md`. Their Landmines apply: never run the installed app, never `make install`, never open a built app, never run `flare-engine` against the real database, never start services. Only the owner tests the menu bar live.
- Platforms: `.macOS(.v15)`; the package must still build with Swift 6.1 (Xcode 16.4) and Swift 6.2 (owner decision of 2026-11-09). Only this Mac's toolchain (Swift 6.4.2, macOS 27.2 SDK) is installed, so the builder proves the gate by reading, and says so.
- The macOS 27 calls (`expandedInterfaceDelegate`, `NSStatusItemExpandedInterfaceDelegate`, `NSStatusItemExpandedInterfaceSession`, `expandedInterfaceSession`) sit inside `#if compiler(>=6.4)` (the compile gate, a design call) and inside `if #available(macOS 27, *)` (the run time check). Outside the gate, or before macOS 27, the button has a target and an action.
- No private AppKit call, no `NSSelectorFromString`, no `perform(_:)` of an AppKit selector, and no search of `NSApp.windows` for an AppKit object that Flare does not own.
- No change to `PopoverView` or any view inside it, except comment lines that the change makes false.
- Conventions (open each before writing): `docs/conventions/comments-explain-why.md`, `docs/conventions/tests-sit-beside-the-code.md`, `docs/conventions/tests-earn-their-place.md`, `docs/conventions/tests-check-meaning-not-words.md`, `docs/conventions/prove-each-new-test.md`, `docs/conventions/unit-tests-do-not-sleep.md`, `docs/conventions/one-change-at-a-time.md`, `docs/conventions/docs-in-simple-english.md`.
- Values from the spec: the guard time is 0.3 s; the gap between the icon's bottom edge and the panel's top edge is 4 points; the panel keeps 4 points from the left and right edges of the visible frame; the launch retry tries for about 2 seconds.
- Verification of every task: `cd app && swift test`; `NODE_OPTIONS= node scripts/check-agent-docs.mjs` (from the repo root); `go vet ./... && go test -race ./...` (repo root, unchanged code, still the gate). Task 3 also runs `make app` (build only).
- Implementers do not commit. The main session reviews each task and commits it (`AGENTS.md`, "Commit when the work is checked"), with no AI attribution line.

## Review Focus

1. A click on the icon right after an open from code (a notification click) on macOS 27: there is no session, the click gives "lost key" then a session begin 30 ms later. Expected: one close. Pinned by the `MenuBarState` rows "a session begin right after a close by lost key is cancelled" (Task 1) and a QA step (Task 3).
2. A notification click that launches Flare, before the item has a usable rectangle. Expected: the panel opens once the item exists, within about 2 seconds, else the route stays. Pinned by the reuse of the tested `waitForPanel` (Task 2) and a QA step (Task 3).
3. The icon hidden by the person (menu bar settings) or on no screen. Expected: no panel at a guessed place; the route stays. Pinned by the `panelOrigin` row "an icon on no screen gives no place" (Task 1).
4. An icon near the right or left edge of the screen, or on a second screen. Expected: the panel stays inside that screen's visible frame. Pinned by the `panelOrigin` rows (Task 1).
5. An open of Settings from the panel (gear, ⌘,, "Learn more", "Flare cannot see"). Expected: the panel closes before the Settings window comes to the front. Pinned by the existing `SettingsFrontTests` rows with the fake `PopoverControl` (unchanged), the controller's `closed()` that closes at once (Task 2), and a QA step (Task 3).

## File Structure

- Create `app/Sources/FlareKit/MenuBar/MenuBarState.swift`: `MenuBarEvent`, `MenuBarAction`, `MenuBarState` (pure, no AppKit).
- Create `app/Sources/FlareKit/MenuBar/PanelPlace.swift`: `PanelScreen` and `panelOrigin(icon:panelSize:screens:)` (pure).
- Create `app/Tests/FlareKitTests/MenuBarStateTests.swift` and `app/Tests/FlareKitTests/PanelPlaceTests.swift`.
- Create `app/Sources/FlareKit/MenuBar/MenuBarController.swift`: the AppKit controller and its panel subclass.
- Modify `app/Sources/Flare/FlareApp.swift`: drop the `MenuBarExtra` scene and the old open code; wire the controller.
- Delete `app/Sources/FlareKit/Present/PopoverOpenWay.swift` and `app/Tests/FlareKitTests/PopoverOpenWayTests.swift`.
- Modify docs: `app/AGENTS.md` (a new `MenuBar/` section; the `app/Sources/Flare/`, `Present/`, `Views/` and `Settings/` lines that name `MenuBarExtra`, `openPopover`, `hidePopover` or `MenuBarPopover`), `docs/superpowers/rulings.md` (R794), `docs/DECISIONS.md` (header and a new item of section 4), `docs/QA.md` (a new section 4br; 4bq points to it), and code comments in FlareKit that name the `MenuBarExtra` window (`PanelFit.swift`, `PopoverView.swift`, `PopoverRouter.swift`, `SettingsFront.swift`).

### Task 1: The decisions: `MenuBarState` and `panelOrigin`

**Files:**
- Create: `app/Sources/FlareKit/MenuBar/MenuBarState.swift`
- Create: `app/Sources/FlareKit/MenuBar/PanelPlace.swift`
- Test: `app/Tests/FlareKitTests/MenuBarStateTests.swift`, `app/Tests/FlareKitTests/PanelPlaceTests.swift`

**Interfaces:**
- Produces:
  - `public enum MenuBarEvent: Sendable, Equatable { case showFromCode, closeFromCode, buttonAction, sessionBegan, sessionEnded, lostKey }`
  - `public enum MenuBarAction: Sendable, Equatable { case open, close, cancelSession, nothing }`
  - `public struct MenuBarState: Sendable { public init(guardTime: Duration = .milliseconds(300)); public private(set) var isOpen: Bool; public mutating func handle(_ event: MenuBarEvent, at now: ContinuousClock.Instant) -> MenuBarAction }`
  - `public struct PanelScreen: Sendable, Equatable { public let frame: CGRect; public let visibleFrame: CGRect; public init(frame: CGRect, visibleFrame: CGRect) }`
  - `public func panelOrigin(icon: CGRect, panelSize: CGSize, screens: [PanelScreen]) -> CGPoint?`

Rules of `handle` (from the spec, "Open", "Close", "Two clicks"):
- `showFromCode`: closed gives `.open`; open gives `.nothing`. Never refused by the guard.
- `closeFromCode`: open gives `.close`; closed gives `.nothing`.
- `buttonAction`: open gives `.close`; closed gives `.open`, except less than `guardTime` after a close by `lostKey`, which gives `.nothing`.
- `sessionBegan`: open gives `.nothing`; closed gives `.open`, except less than `guardTime` after a close by `lostKey`, which gives `.cancelSession`.
- `sessionEnded`: open gives `.close`; closed gives `.nothing`.
- `lostKey`: open gives `.close` and records `now` as the time of the close by lost key; closed gives `.nothing` and records nothing.
- `isOpen` follows each `.open` and `.close` that `handle` returns.

Rules of `panelOrigin`: the screen is the first one whose `frame` contains the icon's center; none gives `nil`. `x = icon.midX - panelSize.width / 2`, then kept between `visibleFrame.minX + 4` and `visibleFrame.maxX - panelSize.width - 4`. `y = icon.minY - panelSize.height - 4`.

- [ ] **Step 1: Write the failing tests**

`MenuBarStateTests.swift`, one table test, a row per rule. Each row starts from a fresh `MenuBarState()`, plays a list of `(MenuBarEvent, offset)` before the event under test (offsets from one base instant `let base = ContinuousClock.now`, as `base.advanced(by: .milliseconds(n))`), then checks the action of the last event and `isOpen` after it. No sleep.

```swift
@Test(arguments: [
    (name: "a show from code opens a closed panel", before: [], event: .showFromCode, at: 0, action: .open, open: true),
    (name: "a show from code leaves an open panel", before: [(.showFromCode, 0)], event: .showFromCode, at: 10, action: .nothing, open: true),
    (name: "a click opens a closed panel", before: [], event: .buttonAction, at: 0, action: .open, open: true),
    (name: "a click closes an open panel", before: [(.buttonAction, 0)], event: .buttonAction, at: 1000, action: .close, open: false),
    (name: "a click right after a close by lost key does not open", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .buttonAction, at: 1020, action: .nothing, open: false),
    (name: "a click after the guard time opens", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .buttonAction, at: 1400, action: .open, open: true),
    (name: "a session begin opens a closed panel", before: [], event: .sessionBegan, at: 0, action: .open, open: true),
    (name: "a session begin right after a close by lost key is cancelled", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .sessionBegan, at: 1030, action: .cancelSession, open: false),
    (name: "a session begin after the guard time opens", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .sessionBegan, at: 1400, action: .open, open: true),
    (name: "a session begin leaves an open panel", before: [(.showFromCode, 0)], event: .sessionBegan, at: 50, action: .nothing, open: true),
    (name: "a session end closes an open panel", before: [(.sessionBegan, 0)], event: .sessionEnded, at: 1000, action: .close, open: false),
    (name: "a session end of a closed panel does nothing", before: [], event: .sessionEnded, at: 0, action: .nothing, open: false),
    (name: "a show from code right after a close by lost key opens", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .showFromCode, at: 1020, action: .open, open: true),
    (name: "a close from code closes an open panel", before: [(.showFromCode, 0)], event: .closeFromCode, at: 1000, action: .close, open: false),
    (name: "a lost key of a closed panel sets no guard", before: [(.lostKey, 0)], event: .buttonAction, at: 20, action: .open, open: true),
])
func eachMenuBarEventGivesItsAction(...)
```

The exact parameter shape is the implementer's (a struct for the row is fine); the names, events, offsets and expected values are fixed.

`PanelPlaceTests.swift`, one table test. The main screen is `PanelScreen(frame: CGRect(x: 0, y: 0, width: 1512, height: 982), visibleFrame: CGRect(x: 0, y: 0, width: 1512, height: 948))`; a panel of `CGSize(width: 220, height: 140)`.

| Row name | icon | screens | expected |
|---|---|---|---|
| an icon in the middle centers the panel under it | `(869, 951.5, 29, 29)` | main | `CGPoint(x: 773.5, y: 807.5)` |
| an icon near the right edge keeps the panel inside | `(1490, 951.5, 20, 29)` | main | `CGPoint(x: 1288, y: 807.5)` |
| an icon near the left edge keeps the panel inside | `(10, 951.5, 20, 29)` | main | `CGPoint(x: 4, y: 807.5)` |
| an icon on a second screen places the panel on that screen | `(3000, 1051.5, 29, 29)` | main, `PanelScreen(frame: (1512, 0, 1920, 1080), visibleFrame: (1512, 0, 1920, 1050))` | `CGPoint(x: 2904.5, y: 907.5)` |
| an icon on no screen gives no place | `(-5000, 951.5, 29, 29)` | main | `nil` |

- [ ] **Step 2: Run the tests to see them fail**

Run: `cd app && swift test --filter "MenuBarStateTests|PanelPlaceTests"`
Expected: build failure, because the types do not exist.

- [ ] **Step 3: Implement `MenuBarState` in `MenuBarState.swift` and `PanelScreen` and `panelOrigin` in `PanelPlace.swift`**

Comments say why (the spec's "Two clicks": a click on the icon takes the key state first; an open from code has no session on macOS 27; the guard of 0.3 s; tests 4 and 5 of the spec). Name ruling R794.

- [ ] **Step 4: Run the tests to see them pass, then prove each test (break once, see it fail, restore)**

Run: `cd app && swift test --filter "MenuBarStateTests|PanelPlaceTests"`
Expected: PASS. Then, per `prove-each-new-test`: make the guard never refuse (the rows "right after a close by lost key" fail), and drop the clamp of `x` (the edge rows fail); restore. Report the failure lines.

- [ ] **Step 5: Run the full verification of the Global Constraints, then hand to the main session for review and commit**

Commit message: `Add the decisions of Flare's own menu bar panel`.

### Task 2: `MenuBarController`

**Files:**
- Create: `app/Sources/FlareKit/MenuBar/MenuBarController.swift`

**Interfaces:**
- Consumes: `MenuBarState`, `MenuBarEvent`, `MenuBarAction`, `PanelScreen`, `panelOrigin` (Task 1); `PopoverControl` (`app/Sources/FlareKit/Settings/SettingsFront.swift`); `waitForPanel(shows:pause:maxPauses:)` (`app/Sources/FlareKit/Present/PopoverRouter.swift`).
- Produces:
  - `@MainActor public final class MenuBarController: NSObject, PopoverControl`
  - `public override init()` (makes no AppKit object)
  - `public func setContent<Content: View>(_ content: Content)` (keeps it until `install()`, or swaps the panel's hosting view's root after it)
  - `public func setIcon(_ image: NSImage, label: String)` (keeps it until `install()`, else sets `button.image` and the button's accessibility label)
  - `public func install()` (makes the `NSStatusItem` and the panel once; a second call does nothing; runs a pending show, see below)
  - `@discardableResult public func show() -> Bool` (true when the panel shows after the call)
  - `public func close()`
  - `public var isShown: Bool { get }`
  - `PopoverControl`: `shows()` gives `isShown`; `close()` closes; `closed()` closes at once (the open of Settings asks for it, R765); `state()` gives one log line with the panel's window number, visibility and level, and `isOpen`, with no user data.

Behavior (spec, "The parts", "The icon", "Open", "Close", "Two clicks", appendix):
- `install()`: `NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)`. Inside the compile gate and on macOS 27, set `expandedInterfaceDelegate = self` and give the button no action; else `button.target = self`, `button.action = #selector(buttonClicked)`. The panel: a private `NSPanel` subclass with `canBecomeKey` true, `styleMask: [.borderless, .nonactivatingPanel]`, `level = .popUpMenu`, `isOpaque = false`, `backgroundColor = .clear`, `hasShadow = true`, `isReleasedWhenClosed = false`, its delegate the controller (`windowDidResignKey`). Its content is an `NSHostingView` of the content from `setContent`. Corners and background match today's `MenuBarExtra` window (builder's call; the owner compares live).
- Every event goes through one `MenuBarState` and `handle(_:at: ContinuousClock.now)`; the controller applies the action: `.open` places and shows the panel; `.close` orders it out, removes the button highlight (macOS 15 and 26), and cancels `expandedInterfaceSession` when one is in effect (macOS 27); `.cancelSession` cancels the session it was given.
- Place and show: the icon rectangle is `button.window.convertToScreen(button.convert(button.bounds, to: nil))`; the screens are `NSScreen.screens` as `PanelScreen`s; the size is the hosting view's fitting size; `panelOrigin` gives the origin; `nil`, or no button window, means no show (`show()` returns false, and the state stays closed: feed it `.closeFromCode` or do not feed `.showFromCode` until a place exists, implementer's choice, but `isOpen` must match the panel). Then `NSApp.activate(ignoringOtherApps: true)` and `makeKeyAndOrderFront(nil)`. On macOS 15 and 26 the button is highlighted while the panel shows.
- `windowDidResignKey` feeds `.lostKey`. The macOS 27 delegate methods feed `.sessionBegan` and `.sessionEnded`. `buttonClicked` feeds `.buttonAction`. `show()` feeds `.showFromCode`; `close()` feeds `.closeFromCode`.
- A pending show (the click that launched Flare, R207, R221): `show()` before `install()` remembers one pending show and returns false. `install()` then runs it in a main-actor task with `waitForPanel(shows: { self.show() }, pause: { try? await Task.sleep(for: .milliseconds(250)) }, maxPauses: 8)` (about 2 seconds).
- Escape: the implementer decides whether Escape closes the panel (a `cancelOperation` on the panel feeding `.closeFromCode` is the obvious form); the owner checks it live.

No unit test makes an `NSStatusItem` or the panel (spec, "Tests"); the decisions are tested in Task 1 and the retry in `waitForPanel`'s tests.

- [ ] **Step 1: Implement `MenuBarController.swift` to the interface and behavior above**

Comments say why, with the spec and R794. The compile gate holds only the delegate conformance, the delegate set and the session calls.

- [ ] **Step 2: Build the package and read the gate**

Run: `cd app && swift build`
Expected: `Build complete!` with no warning in the new file. Then confirm by reading that every macOS 27 symbol is inside `#if compiler(>=6.4)`, and state in the report that an older toolchain is not installed on this Mac.

- [ ] **Step 3: Run the full verification of the Global Constraints, then hand to the main session for review and commit**

Commit message: `Add the controller of Flare's own menu bar item and panel`.

### Task 3: Wire the controller into the app and remove the old open

**Files:**
- Modify: `app/Sources/Flare/FlareApp.swift`
- Delete: `app/Sources/FlareKit/Present/PopoverOpenWay.swift`, `app/Tests/FlareKitTests/PopoverOpenWayTests.swift`
- Modify (comments only): `app/Sources/FlareKit/Views/PanelFit.swift`, `app/Sources/FlareKit/Views/PopoverView.swift`, `app/Sources/FlareKit/Present/PopoverRouter.swift`, `app/Sources/FlareKit/Settings/SettingsFront.swift`
- Modify (docs): `app/AGENTS.md`, `docs/superpowers/rulings.md`, `docs/DECISIONS.md`, `docs/QA.md`

**Interfaces:**
- Consumes: `MenuBarController` (Task 2), `MenuIcon.image(for:)`, `MenuIcon.accessibilityLabel(for:)`, `Presenter.$screen` (`@Published`, `screen.icon: IconState`).
- Produces: `AppDelegate.menuBar: MenuBarController` (a `static let`, as `AppDelegate.notifier` is, because the model is made by a property initializer of `FlareApp` that cannot reach the delegate object).

Changes in `FlareApp.swift`:
- `body`: remove the `MenuBarExtra { ... } label: { ... }` and `.menuBarExtraStyle(.window)`. Move its content tree (the `TimelineView`, `UpdateObserver`, `NoCodeObserver`, `PopoverView` with every argument as today, `.environment(\.iconSource, WorkspaceIcons())`, `.fitsPanelToContent()`) into a view in the `Flare` target (for example `struct PopoverContent: View { let model: AppModel }`), with `popover: AppDelegate.menuBar` in place of `MenuBarPopover()`. The `Settings` and `Window("Welcome to Flare")` scenes stay as they are.
- `AppModel.init`: at its end, `AppDelegate.menuBar.setContent(PopoverContent(model: self))`, and a Combine subscription on `presenter.$screen.map(\.icon).removeDuplicates()` that calls `AppDelegate.menuBar.setIcon(MenuIcon.image(for: icon), label: MenuIcon.accessibilityLabel(for: icon))`, kept in the model for its life. The `onOpen` handler calls `_ = AppDelegate.menuBar.show()` in its main-actor task in place of `FlareApp.openPopover()` and `AppDelegate.openAfterLaunch()`; the `.update` case still returns before it.
- `AppDelegate.applicationDidFinishLaunching`: `AppDelegate.menuBar.install()` in place of the `openPending` block.
- "Open Flare": `endWelcome(thenOpen: { _ = AppDelegate.menuBar.show() })`.
- Remove: `openPopover(regardless:)`, `lastOpenClick`, the private selectors, `statusItem(of:)`, `hidePopover()`, `forgetOpenClick()`, `popoverState()`, `isPopoverPanel`, `statusButton()`, `popoverShows()`, `MenuBarPopover`, `AppDelegate.launched`, `openPending`, `openAfterLaunch()`. Comments that name them go or change.

Docs:
- `docs/superpowers/rulings.md`: append `- Ruling R794 (app, owner request and design approved 2026-11-26, spec docs/superpowers/specs/2026-11-26-own-menu-bar-panel-design.md; builder ruling on the calls marked "my call" and "builder's call"; it replaces R183, R221, R222 and R792, and the parts of R765 about hidePopover, the button state and dismiss; R765 itself, which the owner accepted, does not change): ...; <reason>; Cost if wrong: ...` in the one-line shape of R792. Name each call: the compile gate `#if compiler(>=6.4)`, no panel without a usable icon rectangle, no highlight for an open from code on macOS 27, the guard of 0.3 s, the launch retry of about 2 seconds, Escape, the panel look. Add a note at the end of R792: "Replaced on 2026-11-26 by R794."
- `docs/DECISIONS.md`: the "Last update" line names R794; add the next item of section 4 ("Flare's own menu bar item", check R794, the calls you may want to change, the cost, your steps `docs/QA.md` section 4br). Item 69 gets one sentence that R794 replaces R792. The "App stage 3" known-risk line of section 5 changes: the open no longer depends on the window tree of `MenuBarExtra` or on a private call.
- `docs/QA.md`: a new section `## 4br. Flare's own menu bar item, please verify` after 4bq: before the steps, run `make app`, then `make install`. Steps: (1) the icon shows, with its states and VoiceOver label; the icon may move once in the menu bar; (2) a click opens the panel directly under the icon, the next click closes it, ten times, with no close and open from one click; (3) a click outside and Command-Tab close it; (4) a notification click with Flare running opens the panel at its target, and then one click on the icon closes it; (5) the same with Flare not running; (6) "Open Flare" on the welcome; (7) the gear, ⌘, and "Learn more" close the panel and open Settings in front; (8) ⌘R scans and the card keys work; (9) the panel follows its content's height (`PanelFit`) and the appearance setting; (10) Escape (say what it does); (11) the look against the old popover; (12) on the macOS 15 or 26 Mac, steps 2, 3 and 4. A log command for a failure: `/usr/bin/log show --last 5m --info --predicate 'process == "Flare"'`. Section 4bq: one line at its top that R794 replaces R792 and that section 4br holds the new steps.
- `app/AGENTS.md`: a new section `### MenuBar/: the menu bar item and the panel` (the controller, the state, the place, the compile gate, the guard, the pending show, no private call, R794); in `app/Sources/Flare/` replace the lines about `openPopover`, `MenuBarExtra` and the welcome's `openPopover(regardless: true)` with the controller; in `Present/` remove `PopoverOpenWay`; in `Views/` and `Settings/` fix each line that names `MenuBarExtra`, `hidePopover` or `MenuBarPopover`.

- [ ] **Step 1: Make the changes in `FlareApp.swift` and delete the two `PopoverOpenWay` files**

- [ ] **Step 2: Build and search for leftovers**

Run: `cd app && swift build` then `git grep -n "MenuBarExtra\|openPopover\|hidePopover\|MenuBarPopover\|PopoverOpenWay\|_requestExpandedInterfaceSession\|_statusItem\|statusButton\|isPopoverPanel\|openAfterLaunch" -- app/Sources app/Tests app/AGENTS.md`
Expected: `Build complete!`; the search finds no code use, and only comment or doc lines that say why the app no longer uses `MenuBarExtra`.

- [ ] **Step 3: Fix the comments in FlareKit and write the docs above**

Run: `NODE_OPTIONS= node scripts/check-agent-docs.mjs` (repo root)
Expected: the gate line with no error.

- [ ] **Step 4: Run the full verification of the Global Constraints and `make app`**

Run: `cd app && swift test`; the docs gate; `go vet ./... && go test -race ./...`; `make app` (repo root; builds `build/Flare.app`; do not open or install it).
Expected: all pass; `make app` exit 0.

- [ ] **Step 5: Hand to the main session for review and commit**

Commit message: `Open the popover from Flare's own menu bar item, with no private call`.
