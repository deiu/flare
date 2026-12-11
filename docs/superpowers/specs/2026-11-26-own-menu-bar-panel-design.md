# Flare's own menu bar item and panel

Date: 2026-11-26. Owner request, agreed in a design talk on the same day
("go" after the test apps).

## Intent

On macOS 27, a click on a Flare notification did not open the popover
(owner report, 2026-11-26). The cause: Flare opened the `MenuBarExtra`
popover from code with a click on its status button (R183). No macOS
version has a public call that opens a `MenuBarExtra` window from code, so
that method was never supported. macOS 27 changed how the menu bar opens a
window-style status item, and the click stopped working. Commit 9eef669
(R792) replaced the click with a private AppKit call. The owner checked it
live ("works"), but does not want a private call: "either the issue is on
macOS' side, or we implemented the support in a non-standard way and we need
to correct it". It is the second case.

This change makes Flare open its popover with public calls only, on every
macOS that Flare supports (15, 26 and 27). Flare owns its menu bar item and
its panel, so it can show its own window from code, which every macOS
allows.

## Goals

- A click on a Flare notification opens the popover at its target, with
  Flare running or not running.
- "Open Flare" on the Done page of the welcome window opens the popover.
- A click on the menu bar icon opens the popover; the next click closes it.
  One click never gives a close and a new open.
- A click outside the popover, Command-Tab to another app, and an open of
  the Settings window close it.
- The popover shows directly under the icon, centered on it, at every open.
- The popover looks and works as it does today: its content, width, height
  fit, keys (⌘R, the card keys), the icon and its VoiceOver label.
- No private AppKit call, and no search of the window tree for an AppKit
  object that Flare does not own.

## Non-goals

- No change to `PopoverView` or any view inside it.
- No new look. The panel copies today's look; it does not redesign it.
- No refactor of `PanelFit` or `onPanelLeave` in this change. They find the
  panel of the view as an `NSPanel`, and Flare's own panel is one, so they
  keep working. A later change can simplify them (one-change-at-a-time).

## Anti-goals (a failure even if the open works)

- The popover opens at a different place at different opens. The test app
  with `NSPopover` did this.
- A click on the icon of an open popover closes it and opens it again. The
  test app with `NSPopover` did this.
- The popover does not take the keyboard focus, so ⌘R does nothing.
- The Settings window opens behind the popover, or the popover stays over it
  (the bugs that R765 fixed).
- A second menu bar icon, or an icon that disappears.

## Constraints

- The package builds for macOS 15 with Swift 6.1 (Xcode 16.4) and strict
  concurrency, and on the macOS 26 Mac with Swift 6.2 (owner decision of
  2026-11-09). Those SDKs do not have `expandedInterfaceDelegate` or
  `NSStatusItemExpandedInterfaceSession`, and `#available` is only a run
  time check. So the macOS 27 code also needs a compile-time gate that
  leaves it out with an older SDK (my call; the builder picks the form and
  proves it with both toolchains when it can). A build without that code
  uses the button action on every macOS, and the button action works on
  macOS 27 too (test 4 below). `/release` runs on this Mac (macOS 27 SDK), so
  a release has the delegate code.
- The Landmines of `AGENTS.md` apply. The builder never runs the installed
  app or `make install`. Only the owner tests the menu bar live.
- `LSUIElement` is true in `app/Info.plist`, so Flare is an accessory app.
  `SettingsFront` makes it a regular app while Settings or the welcome
  window is open (R765, R775); that does not change.
- The conventions of `docs/conventions/` apply, and the docs of each
  touched folder are updated in the same change.

## What the test apps showed (macOS 27.2.1, 2026-11-26)

Throwaway apps in the session scratchpad, not in the repo:

1. `MenuBarExtra` with `.menuBarExtraStyle(.window)`: the status item is an
   `NSSceneStatusItem`; its `expandedInterfaceDelegate` is SwiftUI's
   `WindowMenuBarExtraBehavior`; the button has no target and no action.
   `performClick` and `accessibilityPerformPress` open nothing.
2. Own `NSStatusItem` and `NSPopover`: the first `show(relativeTo:of:)`
   puts the popover 224 points too low; a second `show` while it shows
   moves it under the icon. A click on the icon of an open popover closes
   it (transient behavior) and macOS starts a new session at once, so it
   opens again. Not usable.
3. Own `NSStatusItem` and own `NSPanel`, with Flare as the
   `expandedInterfaceDelegate` on macOS 27, and the panel placed by the app
   under the icon rectangle (`button.window.convertToScreen(...)`, which was
   correct: y 951.5 for a menu bar at the top of a 982 point screen). Six
   opens from code and the owner's clicks: the same position each time,
   directly under the icon; key window and active app each time; a click on
   the icon opens and the next closes; a click outside and Command-Tab close
   it. The owner: "works". An open from code started no session
   (`expandedInterfaceSession` stayed nil); a user click did.

4. The same panel app, more runs with the owner's clicks (2026-11-26):
   - Delegate mode: the first click on the icon after an open from code
     gave "lost key" (a close), then 30 ms later a session began for the
     same click, and the panel opened again. During a session each click
     worked: a click on the open panel gave "lost key", then "session
     ended" (one close); the next click gave "session began" (one open).
   - Button action only (no delegate), on macOS 27: real clicks run the
     action. Some clicks on the open panel gave "lost key", then 15 to 30
     ms later the action saw a closed panel and opened it again; other
     clicks gave the action first and closed it. So both modes need the
     guard of "Two clicks".
5. The panel app with the guard of "Two clicks" (0.3 s), with the owner's
   clicks (2026-11-26). Button action mode: the guard stopped the second
   open two times (19 ms and 24 ms after the close), and every other click
   opened or closed the panel one time; the owner: "Second run is better".
   Delegate mode: 7 opens and 7 closes, one for each click; the owner:
   "Works too". The guard did
   not act in that run, because the owner's first click came before the
   open from code; the case "open from code, then a click on the icon" in
   delegate mode is a step of the live check of the real build.
6. A probe app (2026-11-26): `openSettings` from the SwiftUI environment of
   a view in Flare's own `NSHostingView`, outside every scene, opened the
   `Settings` scene window. So the gear, ⌘, and "Learn more" keep working
   with no change to `PopoverView`. This was macOS 27; the owner checks
   macOS 15 or 26 live.

The panel test app is the reference for the builder. Its facts are in the
appendix, and the plan copies them.

## Approaches

1. **Own `NSStatusItem` and own `NSPanel` (chosen).** Public calls only.
   Flare decides the position and the open and close itself. Cost: Flare
   takes over what `MenuBarExtra` did (the icon, the window, the close
   rules), and many behaviors must be tested live again.
2. **Own `NSStatusItem` and `NSPopover`.** Less code, but the test showed a
   wrong first position and a close click that opens again.
3. **Keep `MenuBarExtra`; a notification click opens a normal window.**
   Smaller, but the same content shows in two places, and it still does not
   open the popover.
4. **Keep the private call of R792.** It works now, but it is not supported,
   and a macOS update can stop it with no warning. The owner rejected it.

## Design

### The parts

- **`MenuBarController`** (FlareKit, `app/Sources/FlareKit/MenuBar/`, a new
  folder with its own section in `app/AGENTS.md`). It owns the
  `NSStatusItem`, the panel and the open state. One instance for the life of
  the app. The `Flare` target makes it and gives it the content view.
- **The state logic** in a small type with no AppKit (for example
  `MenuBarState`), so tests can drive it with a fake clock: show from code,
  a session that begins or ends, a button action, a resign of the key
  state, and the guard of "Two clicks" below.
- **The position** in a pure function (for example `panelOrigin(icon:
  panelSize: visibleFrame:) -> NSPoint`): centered under the icon
  rectangle, the top edge directly under the menu bar, kept inside the
  visible frame of the icon's screen. A table test covers it (a centered
  icon, an icon near the right edge, an icon near the left edge).
- **The panel**: an `NSPanel` subclass that can become key, borderless,
  level `.popUpMenu` (as today, so `SettingsFront.find` and `onPanelLeave`
  keep leaving it out or finding it as now), not released when closed. Its
  content is an `NSHostingView` of the same SwiftUI tree that the
  `MenuBarExtra` holds today (`TimelineView`, `UpdateObserver`,
  `NoCodeObserver`, `PopoverView`, the `iconSource` environment and
  `fitsPanelToContent()`). The views stay alive between opens, as they do
  in a `MenuBarExtra` window today.

### The icon

- `NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)`.
- The button image is `MenuIcon.image(for: presenter.screen.icon)` and its
  VoiceOver label `MenuIcon.accessibilityLabel(for:)`, updated each time
  the icon state of the presenter changes (today SwiftUI does this through
  the `MenuBarExtra` label).
- Builder's call: the autosave name. The `MenuBarExtra` item may have a
  saved place in the menu bar that the new item does not get, so the icon
  can move once. The owner checks this live.

### Open

- **macOS 27**: Flare is the `expandedInterfaceDelegate` of the item, and
  the button has no action. `statusItem(_:didBegin:)` (a user click) shows
  the panel; `statusItemDidEndExpandedInterfaceSession(_:animated:)`
  closes it.
- **macOS 15 and 26**: the button has a target and an action; the action
  shows the panel when it is closed and closes it when it shows. While the
  panel shows, the button is highlighted (`highlight(true)`), as a menu bar
  item looks while it is open.
- **From code** (a notification click, "Open Flare", the click that
  launched Flare): `MenuBarController.show()`. It positions the panel,
  activates Flare with `NSApp.activate(ignoringOtherApps: true)` (the call
  that worked in the test app and in "Open Flare", R775), and makes the
  panel key and front. It returns at once when the panel already shows.
- Every show computes the position again from the icon rectangle of that
  moment, so a moved icon or a new screen size gets the right place.
- No usable icon rectangle (my call): when the button has no window, or its
  rectangle is not inside the frame of any screen (the item is hidden, the
  menu bar of a full screen Space is hidden), `show()` opens nothing and
  says so (it returns false), and the route stays for the next click on the
  icon, as R183 did. Flare never shows the panel at a guessed place. At
  launch, a show that comes before the item has a usable rectangle waits
  and tries again a few times for about 2 seconds, then gives up the same
  way.

### Close

- The panel resigns the key state (a click outside, Command-Tab, another
  window of Flare becomes key, such as Settings): close.
- macOS 27 ends the session (a second click on the icon, or the menu bar
  closes it): close.
- `MenuBarController.close()` from code: close.
- A close orders the panel out, removes the highlight on macOS 15 and 26,
  and on macOS 27 cancels the session when one is in effect
  (`expandedInterfaceSession?.cancel()`), as the header of
  `NSStatusItemExpandedInterfaceDelegate` asks for a close by other user
  action.
- Builder's call, for the owner to check: whether Escape closes the panel,
  as it may in a `MenuBarExtra` window today.

### Two clicks

A click on the menu bar icon takes the key state from the panel before the
click reaches Flare. So a click on the icon of an open panel can give a
close by "lost key", and 15 to 30 ms later a button action or a session
begin for the same click (tests 4 and 5). Without a guard, the panel opens again
(the anti-goal). The rule: an open that comes from the icon (a button
action, or `statusItem(_:didBegin:)`) less than about 0.3 s after a close by
"lost key" does not open. A session begin that the guard refuses is
cancelled at once (`session.cancel()`), so the menu bar does not stay in an
open state with no panel. An open from code is never refused by the guard.
The state type holds this rule, and a table test drives it with a fake
clock (a row inside and a row after the guard time, for each of the two
sources).

On macOS 27, a panel that code opened has no session, so the icon is not
highlighted. That is how the test app looked, and the owner accepted it.

### What changes in the app

- `FlareApp.body`: the `MenuBarExtra` scene goes. The `Settings` and
  `Window("Welcome to Flare")` scenes stay.
- `AppDelegate`: makes the `MenuBarController` in
  `applicationDidFinishLaunching` (or earlier, when the builder finds it
  safe), with the content view from the model. A show that comes before it
  exists (a click that launched Flare, R207, R221) waits and runs once the
  controller exists; this replaces `openPending` and `openAfterLaunch`.
- The notifier's `onOpen` and "Open Flare" call the controller's `show()`
  in place of `FlareApp.openPopover`. `openPopover(regardless:)` goes.
- `PopoverRouter`'s `waitForPanel(shows:)` gets the controller's "shows".
- `SettingsFront` (R765): `MenuBarPopover` is replaced by the controller as
  the `PopoverControl` (`shows`, `close`, `closed`, `state`). The open of
  Settings closes the panel through the controller at once. SwiftUI's
  `dismiss` does nothing for a view in Flare's own panel, so the builder
  removes that step or keeps it only if a test needs it; the one-turn-later
  hide stays as the check that the panel is closed. `closed()` has nothing
  to clear any more.
- Removed: `PopoverOpenWay` and its test, the private selectors,
  `statusButton()`, `isPopoverPanel`, `popoverShows`, `hidePopover`,
  `forgetOpenClick`, `lastOpenClick`, `MenuBarPopover`.

### Rulings that this changes

All are builder rulings except where noted; the new ruling names each one:
R183 (the click on the status button), R221 (the retry after launch, now a
pending show), R222 (the panel found by class and level, and the 1 second
guard), R792 (the private call, now gone), and the parts of R765 that
describe `hidePopover`, the button state and `dismiss`. R765 itself (the
owner accepted the Dock icon) does not change.

## Tests

- Unit tests (Swift Testing, beside the code), only those that
  `tests-earn-their-place` allows: the position function (a table, a row per
  edge case), the state logic (a table, a row per event: show from code when
  closed and when open, a session begin and end, a button action when
  closed and when open, a resign of the key state, a button action right
  after a close by resign within and after the guard time). No test makes
  an `NSStatusItem` or the panel.
- The existing tests of `SettingsFront` with the fake `PopoverControl`
  keep passing, or change only where the `dismiss` step goes.
- Live (owner, a new section of `docs/QA.md`): each goal above, on macOS 27;
  and on macOS 15 or 26 when the owner has one of those Macs at hand (the
  owner's Macs run macOS 15 and macOS 26, owner decision of 2026-11-09).

## Left to the builder

- The names of the types and files, inside the folder above.
- The panel's corners, shadow and background, to match today's
  `MenuBarExtra` window; the owner compares them live.
- The gap between the menu bar and the panel's top edge (the test app used
  4 points).
- The exact guard time of "Two clicks", within what the tests prove.
- How the controller observes the presenter's icon state.
- Whether the content view is made at the first show or at launch. Today a
  `MenuBarExtra` makes it at the first click; the model is made at launch
  either way, so the first scan still runs at launch.

## Appendix: the facts of the panel test app

From `panel.swift` of the test, which the owner checked ("works"):

- `NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)`,
  with an SF Symbol image on `item.button`.
- On macOS 27 (and not in the "action" mode), `item.expandedInterfaceDelegate
  = self`, and the button has no target and no action. Else
  `button.target = self` and `button.action = #selector(clicked)`.
- The panel: a subclass of `NSPanel` with `canBecomeKey` true;
  `styleMask: [.borderless, .nonactivatingPanel]`, `backing: .buffered`,
  `defer: true`; `level = .popUpMenu`; `isOpaque = false`,
  `backgroundColor = .clear`, `hasShadow = true`; its delegate observes
  `windowDidResignKey`. The content was an `NSHostingView` with a fixed
  frame and a `.regularMaterial` rounded rectangle.
- The icon rectangle: `button.window!.convertToScreen(button.convert(
  button.bounds, to: nil))`.
- The origin: `x = icon.midX - width / 2`, kept between
  `visibleFrame.minX + 4` and `visibleFrame.maxX - width - 4` of the
  button window's screen; `y = icon.minY - height - 4`.
- A show: set the origin, `NSApp.activate(ignoringOtherApps: true)`,
  `panel.makeKeyAndOrderFront(nil)`.
- A close: `panel.orderOut(nil)`, then on macOS 27
  `item.expandedInterfaceSession?.cancel()`.
- `statusItem(_:didBegin:)` shows the panel when it is not visible;
  `statusItemDidEndExpandedInterfaceSession(_:animated:)` closes it.
- The guard of test 5: `windowDidResignKey` records the time of a close by "lost key" when the panel was visible; a button action or a session begin less than 0.3 s after it does not open, and a refused session begin calls `session.cancel()`.
