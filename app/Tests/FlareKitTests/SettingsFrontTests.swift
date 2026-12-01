import AppKit
import Testing
import os

@testable import FlareKit

// The Settings window comes to the front on every open: Flare is a regular
// app (with a Dock icon) while Settings is open, and an accessory app again
// after the last window of Flare closes (R765). A Dock icon that stays is a
// bug, and a join of the window with no open must change nothing (R193). No
// test can show the real window order or the Dock, so these check what
// SettingsFront asks of a fake system during the last step of a row: the
// windows it brings forward and the activation changes. The fake never
// activates the test process, never shows a window and never sleeps.

/// FakeSettingsSystem records what SettingsFront asks for. Its pause counts
/// the looks and yields, so that two opens can look at the same time. Its
/// clock moves only when SettingsFront pauses (50 ms) or waits, so no test
/// sleeps.
@MainActor
private final class FakeSettingsSystem: SettingsFrontSystem {
    var regular: [Bool] = []
    var brought: [NSWindow] = []
    var shown: [NSWindow] = []
    var looks = 0
    /// Runs at each look with the count of looks so far.
    var onLook: (Int) -> Void = { _ in }
    /// The bring after which the window becomes key; 0 for never.
    var keyAfterBrings = 1
    /// The bring after which Flare is active.
    var activeAfterBrings = 1
    var time: TimeInterval = 0
    private var focus: (@MainActor (FocusEvent) -> Void)?
    /// Whether the front still observes the focus.
    var focusObserved: Bool { focus != nil }

    func setRegular(_ regular: Bool) -> Bool {
        self.regular.append(regular)
        return true
    }
    func activate() {}
    func isActive() -> Bool { brought.count >= activeAfterBrings }
    func windows() -> [NSWindow] { shown }
    /// The steps of the popover close and the brings, in order.
    var events: [String] = []
    func bring(_ window: NSWindow) {
        brought.append(window)
        events.append("bring")
        if keyAfterBrings > 0, brought.count >= keyAfterBrings, let window = window as? ShownWindow {
            window.key = true
        }
    }
    func pause() async {
        looks += 1
        onLook(looks)
        await advance(by: 0.05)
    }
    func clock() -> TimeInterval { time }
    func wait(_ seconds: TimeInterval) async { await advance(by: seconds) }
    func observeFocus(_ handler: @escaping @MainActor (FocusEvent) -> Void) -> AnyObject {
        focus = handler
        return NSObject()
    }
    func stopObserving(_ token: AnyObject) { focus = nil }

    /// advance moves the clock, then yields, so that another open runs.
    private func advance(by seconds: TimeInterval) async {
        time += seconds
        await Task.yield()
    }
}

/// ShownWindow is a window that is never put on screen but can say that it
/// shows and that it is key, as a window does after SwiftUI opens it.
private final class ShownWindow: NSWindow {
    var shows = false
    var key = false
    var asSheet = false
    override var isVisible: Bool { shows }
    override var isKeyWindow: Bool { key }
    override var isSheet: Bool { asSheet }
}

/// FrontCase is one row. The windows: 0 is the Settings window, 1 the
/// welcome window, 2 another window of Flare (an update window, or a second
/// Settings window that SwiftUI makes), 3 the window of "Keep open in a
/// window". `brought` lists the windows that the
/// last step brings forward, in order; `regular` lists the activation changes
/// of the last step (true for regular, false for accessory).
struct FrontCase: Sendable, CustomTestStringConvertible {
    enum Step: Sendable {
        /// An open whose `openSettings` shows `shows` at the look `atLook`
        /// (0: at once), and whose anchor joins the first of them when
        /// `joins` is true.
        case open(shows: [Int], atLook: Int = 0, joins: Bool = false)
        /// An open that shows no window and is not waited for.
        case openNoWait
        /// Waits until the fake has counted this many looks in all.
        case waitLooks(Int)
        /// The anchor joins a window with no open.
        case join(Int)
        /// A window shows, or hides with no close (SwiftUI drops it).
        case show(Int)
        /// A window shows as a sheet.
        case showSheet(Int)
        case hide(Int)
        /// The person closes a window.
        case close(Int)
        /// The welcome window shows at launch in the window `in` (1 has the
        /// identifier "welcome", 2 has none) and its view hands it to the
        /// front; with `wait`, the step waits for the brings.
        case welcome(in: Int = 1, wait: Bool = true)
        /// "Open Flare" ends the welcome before it closes the window, and
        /// waits for the popover's open.
        case openFlare
        /// An open whose `openSettings` shows the Settings window (0) only
        /// at the look `atLook`, and is not waited for.
        case openShowsLater(atLook: Int)
        /// The window of "Keep open in a window" (3) shows and its
        /// controller hands it to the front; with `wait`, the step waits for
        /// the brings.
        case holdWindow(wait: Bool = true)
        /// "Back to the menu bar" ends the hold of the window (3) before
        /// the controller closes it, and waits for the open of the panel.
        case backToMenuBar
    }

    let name: String
    let steps: [Step]
    var keyAfterBrings = 1
    var activeAfterBrings = 1
    let brought: [Int]
    let regular: [Bool]
    /// The opens of the panel that the last step asks for.
    var opens = 0

    var testDescription: String { name }
}

private let frontCases: [FrontCase] = [
    FrontCase(
        name: "the first open brings the window forward with a Dock icon",
        steps: [.open(shows: [0], joins: true)], brought: [0], regular: [true]),
    // SwiftUI can keep the window after a close, so the anchor does not join
    // again on a reopen, and the open itself must front it.
    FrontCase(
        name: "a reopen of the kept window",
        steps: [.open(shows: [0], joins: true), .close(0), .open(shows: [0])], brought: [0], regular: [true]),
    FrontCase(
        name: "the close takes the Dock icon away",
        steps: [.open(shows: [0], joins: true), .close(0)], brought: [], regular: [false]),
    FrontCase(
        name: "a close after a second open while Settings shows takes the Dock icon away",
        steps: [.open(shows: [0], joins: true), .open(shows: [0]), .close(0)], brought: [], regular: [false]),
    FrontCase(
        name: "an open that shows no window takes the Dock icon away after its looks",
        steps: [.open(shows: [])], brought: [], regular: [true, false]),
    FrontCase(name: "a join with no open changes nothing", steps: [.show(0), .join(0)], brought: [], regular: []),
    // The anchor may never join: the one window that showed after the open
    // is the Settings window.
    FrontCase(
        name: "a new window is found when the anchor never joins",
        steps: [.open(shows: [0])], brought: [0], regular: [true]),
    // The welcome window is not taken for Settings; it still shows after
    // the looks, so Flare keeps its Dock icon for it.
    FrontCase(
        name: "the welcome window is never taken for Settings",
        steps: [.open(shows: [1])], brought: [], regular: [true]),
    // Two new windows: none is brought, rather than the wrong one. The Dock
    // icon stays while they show, and goes with the last of them.
    FrontCase(
        name: "two new windows bring none, and the Dock icon goes with the last",
        steps: [.open(shows: [0, 2]), .close(0), .close(2)], brought: [], regular: [false]),
    FrontCase(
        name: "a window that shows only at a later look is brought",
        steps: [.open(shows: [0], atLook: 5)], brought: [0], regular: [true]),
    FrontCase(
        name: "a bring that leaves the window not key is tried again",
        steps: [.open(shows: [0], joins: true)], keyAfterBrings: 2, brought: [0, 0], regular: [true]),
    FrontCase(
        name: "a bring that leaves Flare not active is tried again",
        steps: [.open(shows: [0], joins: true)], activeAfterBrings: 2, brought: [0, 0], regular: [true]),
    FrontCase(
        name: "the brings stop at their limit",
        steps: [.open(shows: [0], joins: true)], keyAfterBrings: 0,
        brought: Array(repeating: 0, count: SettingsFront.maxBrings), regular: [true]),
    FrontCase(
        name: "an old, closed window is never brought back",
        steps: [.open(shows: [0], joins: true), .close(0), .open(shows: [])], brought: [], regular: [true, false]),
    // Another window of Flare keeps the Dock icon after Settings closes,
    // and its own close takes it away.
    FrontCase(
        name: "another window of Flare keeps the Dock icon after the close",
        steps: [.open(shows: [0], joins: true), .show(2), .close(0)], brought: [], regular: []),
    FrontCase(
        name: "the close of the last other window takes the Dock icon away",
        steps: [.open(shows: [0], joins: true), .show(2), .close(0), .close(2)], brought: [], regular: [false]),
    // A sheet ends with no willClose, so it must not keep the Dock icon.
    FrontCase(
        name: "a sheet does not keep the Dock icon after the close",
        steps: [.open(shows: [0], joins: true), .showSheet(2), .close(0)], brought: [], regular: [false]),
    // SwiftUI moves the content to a new window after the open found the
    // old one; the close of the new window ends the open.
    FrontCase(
        name: "a new window joins after an earlier window was found, then closes",
        steps: [.open(shows: [0], joins: true), .hide(0), .show(2), .join(2), .close(2)], brought: [],
        regular: [false]),
    // An older open that shows no window times out while a newer open still
    // looks; it must not take the Dock icon away.
    FrontCase(
        name: "an older open's timeout leaves a newer open alone",
        steps: [
            .openNoWait, .waitLooks(SettingsFront.maxLooks - 5), .open(shows: [0], atLook: SettingsFront.maxLooks + 20),
        ],
        brought: [0], regular: [true]),
    // The welcome window of the first launch gets the Dock icon of Settings
    // (R775): one front owns the policy of both windows, so the close of one
    // never takes the Dock icon from the other.
    FrontCase(
        name: "the welcome brings its window forward with a Dock icon",
        steps: [.welcome()], brought: [1], regular: [true]),
    FrontCase(
        name: "the welcome's close alone takes the Dock icon away",
        steps: [.welcome(), .close(1)], brought: [], regular: [false]),
    // "Open Flare" ends the welcome before it closes the window and opens
    // the popover, so the policy does not change after the popover opens.
    FrontCase(
        name: "Open Flare takes the Dock icon away before the window closes",
        steps: [.welcome(), .openFlare], brought: [], regular: [false]),
    // Another window of Flare that shows with no open (an update window, or
    // Settings from the app menu) keeps the Dock icon after the welcome.
    FrontCase(
        name: "the welcome's close while another window shows keeps the Dock icon",
        steps: [.welcome(), .show(2), .close(1)], brought: [], regular: []),
    FrontCase(
        name: "Settings' close after the welcome's close takes the Dock icon away",
        steps: [.welcome(), .open(shows: [0], joins: true), .close(1), .close(0)], brought: [], regular: [false]),
    FrontCase(
        name: "Settings' close while the welcome shows keeps the Dock icon",
        steps: [.welcome(), .open(shows: [0], joins: true), .close(0)], brought: [], regular: []),
    // After Settings closes, two observers see the welcome's close: the
    // welcome's own and the one for other windows. Only one change.
    FrontCase(
        name: "the welcome's close after Settings' close takes the Dock icon away once",
        steps: [.welcome(), .open(shows: [0], joins: true), .close(0), .close(1)], brought: [], regular: [false]),
    FrontCase(
        name: "a welcome bring that leaves the window not key is tried again",
        steps: [.welcome()], keyAfterBrings: 0, brought: Array(repeating: 1, count: SettingsFront.maxBrings),
        regular: [true]),
    FrontCase(
        name: "a welcome bring that leaves Flare not active is tried again",
        steps: [.welcome()], activeAfterBrings: 2, brought: [1, 1], regular: [true]),
    // "Open Flare" before the first bring: the brings stop, so the closing
    // window is not brought forward.
    FrontCase(
        name: "a welcome that ended before its brings is not brought",
        steps: [.welcome(wait: false), .openFlare], brought: [], regular: [false]),
    // A welcome window that SwiftUI gives no "welcome" identifier and that
    // shows after an open of Settings is not taken for Settings.
    FrontCase(
        name: "a held welcome is never taken for Settings",
        steps: [.openShowsLater(atLook: 10), .welcome(in: 2)], brought: [2, 0], regular: [true]),
    // A minimized welcome is not visible, but the person reaches it from
    // the Dock, so it keeps the Dock icon after Settings closes.
    FrontCase(
        name: "a minimized welcome keeps the Dock icon after Settings closes",
        steps: [.welcome(), .hide(1), .open(shows: [0], joins: true), .close(0)], brought: [], regular: []),
    // A Settings open that SwiftUI has not shown yet keeps the Dock icon
    // when the welcome closes; the open's own end decides.
    FrontCase(
        name: "the welcome's close while an open of Settings looks keeps the Dock icon",
        steps: [.welcome(), .openShowsLater(atLook: 10), .waitLooks(3), .close(1)], brought: [0], regular: []),
    // The window of "Keep open in a window" has the Dock icon while it
    // shows, by the same rules as the welcome (R827).
    FrontCase(
        name: "the held window comes forward with a Dock icon",
        steps: [.holdWindow()], brought: [3], regular: [true]),
    FrontCase(
        name: "a window bring that leaves the window not key is tried again",
        steps: [.holdWindow()], keyAfterBrings: 0, brought: Array(repeating: 3, count: SettingsFront.maxBrings),
        regular: [true]),
    FrontCase(
        name: "a window bring that leaves Flare not active is tried again",
        steps: [.holdWindow()], activeAfterBrings: 2, brought: [3, 3], regular: [true]),
    // A second hold of the same window (a click on the icon, a click on a
    // notification) while the loop of the first one waits ends that loop,
    // so the window is brought no more often than one loop brings it.
    FrontCase(
        name: "a second hold of the window ends the brings of the first",
        steps: [.holdWindow(wait: false), .waitLooks(1), .holdWindow()], keyAfterBrings: 0,
        brought: Array(repeating: 3, count: SettingsFront.maxBrings), regular: [true]),
    // A close before the first bring: the brings stop, so the closed window
    // does not come back on screen.
    FrontCase(
        name: "a window that closed before its brings is not brought",
        steps: [.holdWindow(wait: false), .close(3)], brought: [], regular: [false]),
    FrontCase(
        name: "the held window's close alone takes the Dock icon away",
        steps: [.holdWindow(), .close(3)], brought: [], regular: [false]),
    // It shows after an open of Settings as the one new window, and is
    // still not taken for Settings.
    FrontCase(
        name: "the held window is never taken for Settings",
        steps: [.openShowsLater(atLook: 10), .holdWindow()], brought: [3, 0], regular: [true]),
    FrontCase(
        name: "a minimized held window keeps the Dock icon after Settings closes",
        steps: [.holdWindow(), .hide(3), .open(shows: [0], joins: true), .close(0)], brought: [], regular: []),
    FrontCase(
        name: "Settings' close while the window is held keeps the Dock icon",
        steps: [.holdWindow(), .open(shows: [0], joins: true), .close(0)], brought: [], regular: []),
    FrontCase(
        name: "the window's close after Settings' close takes the Dock icon away",
        steps: [.holdWindow(), .open(shows: [0], joins: true), .close(0), .close(3)], brought: [], regular: [false]),
    FrontCase(
        name: "the window's close while Settings is open keeps the Dock icon",
        steps: [.holdWindow(), .open(shows: [0], joins: true), .close(3)], brought: [], regular: []),
    FrontCase(
        name: "Settings' close after the window's close takes the Dock icon away",
        steps: [.holdWindow(), .open(shows: [0], joins: true), .close(3), .close(0)], brought: [], regular: [false]),
    // A Settings open that SwiftUI has not shown yet keeps the Dock icon
    // when the window closes; the open's own end decides.
    FrontCase(
        name: "the window's close while an open of Settings looks keeps the Dock icon",
        steps: [.holdWindow(), .openShowsLater(atLook: 10), .waitLooks(3), .close(3)], brought: [0], regular: []),
    // The welcome and the window can be held at one time; each end leaves
    // the other's Dock icon in place.
    FrontCase(
        name: "the welcome's close while the window is held keeps the Dock icon",
        steps: [.welcome(), .holdWindow(), .close(1)], brought: [], regular: []),
    FrontCase(
        name: "the window's close after the welcome's close takes the Dock icon away",
        steps: [.welcome(), .holdWindow(), .close(1), .close(3)], brought: [], regular: [false]),
    FrontCase(
        name: "the window's close while the welcome is held keeps the Dock icon",
        steps: [.welcome(), .holdWindow(), .close(3)], brought: [], regular: []),
    FrontCase(
        name: "the welcome's close after the window's close takes the Dock icon away",
        steps: [.welcome(), .holdWindow(), .close(3), .close(1)], brought: [], regular: [false]),
    // The window lives as long as the app; once closed, it no longer counts,
    // even though it still exists.
    FrontCase(
        name: "a closed window no longer keeps the Dock icon after Settings closes",
        steps: [.holdWindow(), .close(3), .open(shows: [0], joins: true), .close(0)], brought: [], regular: [false]),
    // "Back to the menu bar" ends the hold before the window closes and
    // opens the panel one pause later, so the policy does not change after
    // the panel opens (the panel closes when Flare stops being active).
    FrontCase(
        name: "Back to the menu bar takes the Dock icon away, then opens the panel",
        steps: [.holdWindow(), .backToMenuBar], brought: [], regular: [false], opens: 1),
    FrontCase(
        name: "Back to the menu bar while Settings is open keeps the Dock icon and opens the panel",
        steps: [.holdWindow(), .open(shows: [0], joins: true), .backToMenuBar], brought: [], regular: [], opens: 1),
    FrontCase(
        name: "a window that went back before its brings is not brought",
        steps: [.holdWindow(wait: false), .backToMenuBar], brought: [], regular: [false], opens: 1),
]

@MainActor
@Test(.serialized, arguments: frontCases)
func theSettingsWindowComesToTheFrontAndTheDockIconGoesAfter(_ row: FrontCase) async {
    let windows = (0..<4).map { _ in
        ShownWindow(
            contentRect: NSRect(x: 0, y: 0, width: 10, height: 10), styleMask: [.titled], backing: .buffered,
            defer: true)
    }
    windows[1].identifier = NSUserInterfaceItemIdentifier("welcome")
    let system = FakeSettingsSystem()
    system.shown = windows
    system.keyAfterBrings = row.keyAfterBrings
    system.activeAfterBrings = row.activeAfterBrings
    // A disabled log keeps the test's lines out of the system log.
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    var pending: [Task<Void, Never>] = []
    // Each open of the panel: the pauses since the call, and the activation
    // changes of the last step at the call's return and at the open.
    var opens: [(pauses: Int, atCall: [Bool], atOpen: [Bool])] = []
    for (index, step) in row.steps.enumerated() {
        if index == row.steps.count - 1 {
            system.brought = []
            system.regular = []
        }
        switch step {
        case .open(let shows, let atLook, let joins):
            let task = front.open {
                let show = {
                    for window in shows { windows[window].shows = true }
                    if joins, let first = shows.first { front.joined(windows[first]) }
                }
                if atLook == 0 {
                    show()
                } else {
                    system.onLook = { if $0 == atLook { show() } }
                }
            }
            await task.value
        case .openNoWait:
            pending.append(front.open {})
        case .waitLooks(let looks):
            // Bounded, so that a broken open that stops looking fails the
            // row instead of hanging the run.
            for _ in 0..<10_000 where system.looks < looks { await Task.yield() }
        case .join(let window):
            front.joined(windows[window])
        case .show(let window):
            windows[window].shows = true
        case .showSheet(let window):
            windows[window].asSheet = true
            windows[window].shows = true
        case .hide(let window):
            windows[window].shows = false
        case .close(let window):
            NotificationCenter.default.post(name: NSWindow.willCloseNotification, object: windows[window])
            windows[window].shows = false
        case .welcome(let window, let wait):
            windows[window].shows = true
            let task = front.holdWelcome(windows[window])
            if wait {
                await task.value
            } else {
                pending.append(task)
            }
        case .openFlare:
            await front.endWelcome(thenOpen: {}).value
        case .openShowsLater(let atLook):
            system.onLook = { if $0 == atLook { windows[0].shows = true } }
            pending.append(front.open {})
        case .holdWindow(let wait):
            windows[3].shows = true
            let task = front.holdPanelWindow(windows[3])
            if wait {
                await task.value
            } else {
                pending.append(task)
            }
        case .backToMenuBar:
            let looks = system.looks
            var atCall: [Bool] = []
            let task = front.endPanelWindow(thenOpen: {
                opens.append((system.looks - looks, atCall, system.regular))
            })
            atCall = system.regular
            NotificationCenter.default.post(name: NSWindow.willCloseNotification, object: windows[3])
            windows[3].shows = false
            await task.value
        }
    }
    for task in pending { await task.value }
    #expect(system.brought.map { brought in windows.firstIndex { $0 === brought } } == row.brought.map { Optional($0) })
    #expect(system.regular == row.regular)
    // The hold ends at the call, and the panel opens one pause later, after
    // every change of the policy.
    #expect(opens.count == row.opens)
    for open in opens {
        #expect(open.pauses == 1)
        #expect(open.atCall == row.regular)
        #expect(open.atOpen == row.regular)
    }
    // The focus lines end with the open's task, so no observer stays.
    #expect(!system.focusObserved)
}

/// FakePopover is the popover's panel: it shows until a close.
@MainActor
private final class FakePopover: PopoverControl {
    let system: FakeSettingsSystem
    var visible = true

    init(system: FakeSettingsSystem) { self.system = system }

    func shows() -> Bool { visible }
    func close() {
        visible = false
        system.events.append("close")
    }
    func closed() { system.events.append("closed") }
    func state() -> String { "fake" }
}

// The popover must be gone before Settings comes to the front, or its panel
// covers the window (the owner's live tests of 2026-11-24, R765). The open
// calls SwiftUI's dismiss and tells the app (`closed`, which clears the
// open click guard); one turn later, before the bring, a panel that still
// shows is closed. The rows check the order of these steps and the bring.
@MainActor
@Test(.serialized, arguments: [
    (name: "a dismiss that works needs no panel close", dismissWorks: true,
     events: ["dismiss", "closed", "bring"]),
    (name: "a panel that still shows is closed before the bring", dismissWorks: false,
     events: ["dismiss", "closed", "close", "bring"]),
])
func thePopoverClosesBeforeTheBring(name: String, dismissWorks: Bool, events: [String]) async {
    let window = ShownWindow(
        contentRect: NSRect(x: 0, y: 0, width: 10, height: 10), styleMask: [.titled], backing: .buffered, defer: true)
    let system = FakeSettingsSystem()
    system.shown = [window]
    let popover = FakePopover(system: system)
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    await front.open(
        popover: popover,
        dismiss: {
            system.events.append("dismiss")
            if dismissWorks { popover.visible = false }
        }
    ) {
        window.shows = true
        front.joined(window)
    }.value
    #expect(system.events == events)
}

// The focus lines run from an open until 2 s after its last bring, and only
// the newest open ends them: an older open that ends while a newer one
// still looks must leave them on, or the newer open's lines are lost.
@MainActor
@Test func theFocusLinesEndOnlyWithTheNewestOpen() async {
    let window = ShownWindow(
        contentRect: NSRect(x: 0, y: 0, width: 10, height: 10), styleMask: [.titled], backing: .buffered, defer: true)
    let system = FakeSettingsSystem()
    system.shown = [window]
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    let first = front.open {
        window.shows = true
        front.joined(window)
    }
    // Bounded, so that a broken open fails the test instead of hanging it.
    for _ in 0..<10_000 where system.time < 0.3 { await Task.yield() }
    // The newer open finds its window only after many looks, so the first
    // open ends while the newer one still looks.
    window.shows = false
    let later = system.looks + 30
    system.onLook = { if $0 == later { window.shows = true } }
    let second = front.open {}
    await first.value
    #expect(system.focusObserved)
    await second.value
    #expect(!system.focusObserved)
}

// The window opens under the menu bar icon at every open (R795). `place`
// gives the top-left corner; each test checks one place where it is used,
// or the guard that keeps a later bring from moving the window again.
@MainActor
private func placedWindow() -> ShownWindow {
    ShownWindow(
        contentRect: NSRect(x: 0, y: 0, width: 10, height: 10), styleMask: [.titled], backing: .buffered, defer: true)
}

@MainActor
@Test func anOpenPutsTheWindowUnderTheIconBeforeTheBring() async {
    let window = placedWindow()
    let system = FakeSettingsSystem()
    system.shown = [window]
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    let point = CGPoint(x: 300, y: 700)
    front.place = { _ in
        system.events.append("place")
        return point
    }
    await front.open {
        window.shows = true
    }.value
    #expect(system.events.first == "place")
    #expect(system.events.contains("bring"))
    #expect(window.frame.minX == point.x)
    #expect(window.frame.maxY == point.y)
}

// The window that the anchor joined gets the title "Flare Settings" and the
// title bar on the ground of the tab strip at the join, and again at each
// open, before the first bring, so a title that SwiftUI sets when it shows
// the window again does not stay. The title must not depend on what the
// scene gives.
@MainActor
@Test func anOpenGivesTheWindowOfTheAnchorItsTitleAndItsTitleBar() async {
    let window = placedWindow()
    let system = FakeSettingsSystem()
    system.shown = [window]
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    front.joined(window)
    #expect(window.title == "Flare Settings")
    window.title = "Settings"
    window.titlebarAppearsTransparent = false
    await front.open {
        window.shows = true
    }.value
    #expect(window.title == "Flare Settings")
    #expect(window.titlebarAppearsTransparent)
    #expect(window.titlebarSeparatorStyle == .none)
}

@MainActor
@Test func aSecondOpenPutsAMovedWindowBackUnderTheIcon() async {
    let window = placedWindow()
    let system = FakeSettingsSystem()
    system.shown = [window]
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    let point = CGPoint(x: 300, y: 700)
    front.place = { _ in point }
    await front.open { window.shows = true }.value
    window.setFrameTopLeftPoint(CGPoint(x: 5, y: 50))
    await front.open {}.value
    #expect(window.frame.minX == point.x)
    #expect(window.frame.maxY == point.y)
}

@MainActor
@Test func aPlaceWithNoPointLeavesTheWindowWhereItIs() async {
    let window = placedWindow()
    window.setFrameTopLeftPoint(CGPoint(x: 5, y: 50))
    let before = window.frame
    let system = FakeSettingsSystem()
    system.shown = [window]
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    front.place = { _ in nil }
    await front.open {
        window.shows = true
        front.joined(window)
    }.value
    #expect(window.frame == before)
}

@MainActor
@Test func aJoinWithNoOpenPutsTheWindowUnderTheIconAndBringsNothing() {
    let window = placedWindow()
    let system = FakeSettingsSystem()
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    let point = CGPoint(x: 300, y: 700)
    front.place = { _ in point }
    front.joined(window)
    #expect(window.frame.minX == point.x)
    #expect(window.frame.maxY == point.y)
    #expect(system.brought.isEmpty)
    #expect(system.regular.isEmpty)
}

// A slow activation gives up to 4 brings, 50 ms apart. Only the first one
// places the window, so a later bring never fights a drag of the person.
@MainActor
@Test func onlyTheFirstBringOfAnOpenPutsTheWindowUnderTheIcon() async {
    let window = placedWindow()
    let system = FakeSettingsSystem()
    system.shown = [window]
    system.keyAfterBrings = 3
    let front = SettingsFront(system: system, log: Logger(OSLog.disabled))
    var places = 0
    front.place = { _ in
        places += 1
        return CGPoint(x: 300, y: 700)
    }
    await front.open { window.shows = true }.value
    #expect(system.brought.count == 3)
    #expect(places == 1)
}
