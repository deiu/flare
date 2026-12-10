import AppKit
import Testing
import os

@testable import FlareKit

// Flare is a regular app (with a Dock icon) while the welcome window or the
// window of "Keep open in a window" shows, and an accessory app again after
// the last window of Flare closes (R775, R827). A Dock icon that stays is a
// bug. No test can show the real window order or the Dock, so these check
// what SettingsFront asks of a fake system during the last step of a row:
// the windows it brings forward and the activation changes. The fake never
// activates the test process, never shows a window and never sleeps.

/// FakeSettingsSystem records what SettingsFront asks for. Its pause counts
/// the pauses and yields, so that two holds can run at the same time.
@MainActor
private final class FakeSettingsSystem: SettingsFrontSystem {
    var regular: [Bool] = []
    var brought: [NSWindow] = []
    var shown: [NSWindow] = []
    var looks = 0
    /// The bring after which the window becomes key; 0 for never.
    var keyAfterBrings = 1
    /// The bring after which Flare is active.
    var activeAfterBrings = 1

    func setRegular(_ regular: Bool) -> Bool {
        self.regular.append(regular)
        return true
    }
    func activate() {}
    func isActive() -> Bool { brought.count >= activeAfterBrings }
    func windows() -> [NSWindow] { shown }
    func bring(_ window: NSWindow) {
        brought.append(window)
        if keyAfterBrings > 0, brought.count >= keyAfterBrings, let window = window as? ShownWindow {
            window.key = true
        }
    }
    func pause() async {
        looks += 1
        await Task.yield()
    }
}

/// ShownWindow is a window that is never put on screen but can say that it
/// shows and that it is key, as a window does after it opens.
private final class ShownWindow: NSWindow {
    var shows = false
    var key = false
    var asSheet = false
    override var isVisible: Bool { shows }
    override var isKeyWindow: Bool { key }
    override var isSheet: Bool { asSheet }
}

/// FrontCase is one row. The windows: 1 the welcome window, 2 another window
/// of Flare (an update window), 3 the window of "Keep open in a window"; 0 is
/// not used since the Settings window left (R838). `brought` lists the
/// windows that the last step brings forward, in order; `regular` lists the
/// activation changes of the last step (true for regular, false for
/// accessory).
struct FrontCase: Sendable, CustomTestStringConvertible {
    enum Step: Sendable {
        /// Waits until the fake has counted this many pauses in all.
        case waitLooks(Int)
        /// A window shows, or hides with no close.
        case show(Int)
        /// A window shows as a sheet.
        case showSheet(Int)
        case hide(Int)
        /// The person closes a window.
        case close(Int)
        /// The welcome window shows at launch in the window `in` and its
        /// view hands it to the front; with `wait`, the step waits for the
        /// brings.
        case welcome(in: Int = 1, wait: Bool = true)
        /// "Open Flare" ends the welcome before it closes the window, and
        /// waits for the popover's open.
        case openFlare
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
    // The welcome window of the first launch gets the Dock icon (R775): one
    // front owns the policy of every window, so the close of one never takes
    // the Dock icon from another.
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
    // Another window of Flare that shows with no hold (an update window)
    // keeps the Dock icon after the welcome.
    FrontCase(
        name: "the welcome's close while another window shows keeps the Dock icon",
        steps: [.welcome(), .show(2), .close(1)], brought: [], regular: []),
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
    // "Back to the menu bar" ends the hold before the window closes and
    // opens the panel one pause later, so the policy does not change after
    // the panel opens (the panel closes when Flare stops being active).
    FrontCase(
        name: "Back to the menu bar takes the Dock icon away, then opens the panel",
        steps: [.holdWindow(), .backToMenuBar], brought: [], regular: [false], opens: 1),
    FrontCase(
        name: "a window that went back before its brings is not brought",
        steps: [.holdWindow(wait: false), .backToMenuBar], brought: [], regular: [false], opens: 1),
]

@MainActor
@Test(.serialized, arguments: frontCases)
func theHeldWindowsComeToTheFrontAndTheDockIconGoesAfter(_ row: FrontCase) async {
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
        case .waitLooks(let looks):
            // Bounded, so that a broken hold that stops pausing fails the
            // row instead of hanging the run.
            for _ in 0..<10_000 where system.looks < looks { await Task.yield() }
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
            // The open runs after the call returns, so it reads the changes
            // at the return through a box and not through a captured var.
            let atCall = ActivationAtCall()
            let task = front.endPanelWindow(thenOpen: {
                opens.append((system.looks - looks, atCall.regular, system.regular))
            })
            atCall.regular = system.regular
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
}

/// ActivationAtCall holds the activation changes at the return of a call,
/// which the open of the panel reads later.
@MainActor
private final class ActivationAtCall {
    var regular: [Bool] = []
}
