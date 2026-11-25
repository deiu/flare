import AppKit
import Foundation
import Testing

@testable import FlareKit

// The drag helper of "Open Settings" (owner, 2026-11-24; R770 to R774,
// R786): a small floating panel with Flare's icon under the System
// Settings window. The system, the panel and the clock are fakes, so no
// test shows a window, reads the real window list or sleeps.

/// The size of the fake panel.
private let panelSize = CGSize(width: 320, height: 80)

/// The main screen: 1440 x 900, with a menu bar of 25 points at the top and
/// a Dock of 70 points at the bottom.
private let mainScreen = HelperScreen(
    frame: CGRect(x: 0, y: 0, width: 1440, height: 900), visible: CGRect(x: 0, y: 70, width: 1440, height: 805))

/// A second screen to the right of the main one, at the same bottom.
private let rightScreen = HelperScreen(
    frame: CGRect(x: 1440, y: 0, width: 1920, height: 1080),
    visible: CGRect(x: 1440, y: 0, width: 1920, height: 1055))

/// A second screen to the left of the main one and 200 points higher, so
/// that the flip from CG to Cocoa coordinates and the choice of the screen
/// both show in the answer.
private let leftScreen = HelperScreen(
    frame: CGRect(x: -1920, y: 200, width: 1920, height: 1080),
    visible: CGRect(x: -1920, y: 200, width: 1920, height: 1055))

// The helper goes just under the System Settings window, centered on it,
// inside the visible frame of the window's screen; a window too low or too
// far left keeps it inside that frame; with no window it goes to the bottom
// center of the main screen (R771). The windows are in CG coordinates, as
// the window list gives them.
@Test(arguments: [
    (
        "under the window, centered", CGRect(x: 420, y: 100, width: 600, height: 500),
        [mainScreen], CGPoint(x: 560, y: 208)
    ),
    (
        "a window near the bottom puts it at the bottom of the visible frame",
        CGRect(x: 420, y: 350, width: 600, height: 500), [mainScreen], CGPoint(x: 560, y: 78)
    ),
    (
        "a window past the left edge keeps it on the screen", CGRect(x: -200, y: 100, width: 600, height: 500),
        [mainScreen], CGPoint(x: 8, y: 208)
    ),
    (
        "a window on the second screen", CGRect(x: -1500, y: -200, width: 800, height: 500),
        [mainScreen, leftScreen], CGPoint(x: -1260, y: 508)
    ),
    (
        "a window low on the second screen uses that screen's bottom",
        CGRect(x: -1500, y: 180, width: 800, height: 500), [mainScreen, leftScreen], CGPoint(x: -1260, y: 208)
    ),
    (
        "a window past the right edge keeps it on the screen", CGRect(x: 1200, y: 100, width: 600, height: 500),
        [mainScreen], CGPoint(x: 1112, y: 208)
    ),
    (
        "a window past the top edge keeps it under the menu bar", CGRect(x: 420, y: -480, width: 600, height: 500),
        [mainScreen], CGPoint(x: 560, y: 787)
    ),
    (
        "a window across two screens uses the screen with the larger part",
        CGRect(x: 1200, y: 100, width: 800, height: 500), [mainScreen, rightScreen], CGPoint(x: 1448, y: 208)
    ),
    (
        "a window on no screen uses the main screen", CGRect(x: 5000, y: 100, width: 600, height: 500),
        [mainScreen, leftScreen], CGPoint(x: 1112, y: 208)
    ),
    ("no window gives the bottom center of the main screen", nil, [mainScreen, leftScreen], CGPoint(x: 560, y: 78)),
] as [(String, CGRect?, [HelperScreen], CGPoint)])
func theHelperGoesUnderTheSettingsWindowInsideItsScreen(
    row: String, window: CGRect?, screens: [HelperScreen], want: CGPoint
) {
    #expect(helperOrigin(window: window, screens: screens, panel: panelSize) == want, "\(row)")
}

/// windowEntry is one entry of the window list, with only the keys that the
/// finder may read.
private func windowEntry(pid: pid_t, layer: Int, bounds: CGRect) -> [String: Any] {
    [
        kCGWindowOwnerPID as String: NSNumber(value: pid),
        kCGWindowLayer as String: NSNumber(value: layer),
        kCGWindowBounds as String: bounds.dictionaryRepresentation,
    ]
}

// The finder takes the largest window of System Settings at layer 0 from
// the window list, so a sheet in front of the main window does not pull the
// helper. It skips the windows of other apps, the windows of System Settings
// at another layer, and its windows of no size; with no window of System
// Settings it gives none (R771).
@Test(arguments: [
    ("the main window of System Settings", Set<pid_t>([20]), CGRect(x: 100, y: 100, width: 700, height: 600)),
    ("no window when System Settings has none on screen", Set<pid_t>([30]), nil),
    ("no window when its only window has no size", Set<pid_t>([21]), nil),
    ("a small window after the main window", Set<pid_t>([22]), CGRect(x: 200, y: 150, width: 700, height: 600)),
] as [(String, Set<pid_t>, CGRect?)])
func theFinderTakesTheMainWindowOfSystemSettings(row: String, pids: Set<pid_t>, want: CGRect?) {
    let list = [
        windowEntry(pid: 10, layer: 0, bounds: CGRect(x: 0, y: 0, width: 900, height: 700)),
        windowEntry(pid: 20, layer: 25, bounds: CGRect(x: 1200, y: 0, width: 900, height: 700)),
        windowEntry(pid: 20, layer: 0, bounds: CGRect(x: 0, y: 0, width: 1, height: 1)),
        windowEntry(pid: 21, layer: 0, bounds: CGRect(x: 0, y: 0, width: 1, height: 1)),
        windowEntry(pid: 22, layer: 0, bounds: CGRect(x: 200, y: 150, width: 700, height: 600)),
        windowEntry(pid: 22, layer: 0, bounds: CGRect(x: 300, y: 200, width: 300, height: 200)),
        // A sheet of System Settings, in front of its main window.
        windowEntry(pid: 20, layer: 0, bounds: CGRect(x: 250, y: 130, width: 400, height: 300)),
        windowEntry(pid: 20, layer: 0, bounds: CGRect(x: 100, y: 100, width: 700, height: 600)),
    ]
    #expect(settingsWindow(in: list, pids: pids) == want, "\(row)")
}

/// FakePanel is the helper's window as a few fields.
@MainActor
private final class FakePanel: HelperPanelShowing {
    let size = panelSize
    var origin = CGPoint.zero
    var shown = false
    var closed = false
    let onClose: @MainActor () -> Void
    let onDragEnd: @MainActor (Bool) -> Void

    init(onClose: @escaping @MainActor () -> Void, onDragEnd: @escaping @MainActor (Bool) -> Void) {
        self.onClose = onClose
        self.onDragEnd = onDragEnd
    }

    func show() { shown = true }
    func close() { closed = true }
}

/// FakeSystem gives the System Settings window that the test sets, one main
/// screen, fake panels, and a quit that the test sends.
@MainActor
private final class FakeSystem: HelperSystem {
    var window: CGRect?
    var panels: [FakePanel] = []
    var onQuit: (@MainActor @Sendable () -> Void)?
    /// The number of quit watches that the helper started; one helper needs
    /// one watch.
    var quitWatches = 0

    func settingsWindowBounds() -> CGRect? { window }
    func screens() -> [HelperScreen] { [mainScreen] }

    func makePanel(
        onClose: @escaping @MainActor () -> Void, onDragEnd: @escaping @MainActor (Bool) -> Void
    ) -> any HelperPanelShowing {
        let panel = FakePanel(onClose: onClose, onDragEnd: onDragEnd)
        panels.append(panel)
        return panel
    }

    func watchSettingsQuit(_ onQuit: @escaping @MainActor @Sendable () -> Void) -> @MainActor () -> Void {
        self.onQuit = onQuit
        quitWatches += 1
        return { [weak self] in self?.onQuit = nil }
    }

    /// showing is the one panel on screen, or nil.
    var showing: FakePanel? { panels.last { $0.shown && !$0.closed } }
}

/// HelperRig is one helper with its fakes and a test clock.
@MainActor
private final class HelperRig {
    let system = FakeSystem()
    let clock = TestClock()
    let helper: AccessHelper

    init() {
        let clock = clock
        helper = AccessHelper(system: system, sleep: { try await clock.sleep(for: $0) })
    }

    /// tick waits for the next look's pause and ends it.
    func tick() async {
        await clock.waitForSleepers(1)
        clock.advance(by: AccessHelper.followInterval)
    }
}

/// Two places of the System Settings window, in CG coordinates.
private let firstWindow = CGRect(x: 420, y: 100, width: 600, height: 500)
private let movedWindow = CGRect(x: 100, y: 50, width: 600, height: 500)

private func under(_ window: CGRect) -> CGPoint? {
    helperOrigin(window: window, screens: [mainScreen], panel: panelSize)
}

// The helper shows at the first look that finds the window, under it, and
// then follows its moves every 0.5 s. A look that finds no window (the
// window was minimized or went to another Space) keeps the helper where it
// is (R771, R772).
@MainActor
@Test func theHelperShowsUnderTheWindowAndFollowsIt() async {
    let rig = HelperRig()
    rig.helper.show()
    await rig.tick()
    #expect(rig.system.panels.isEmpty, "a helper showed with no window and before 3 seconds")

    rig.system.window = firstWindow
    await rig.tick()
    await eventually("the helper") { rig.system.showing != nil }
    #expect(rig.system.showing?.origin == under(firstWindow))

    rig.system.window = movedWindow
    await rig.tick()
    await eventually("the move") { rig.system.showing?.origin == under(movedWindow) }

    rig.system.window = nil
    await rig.tick()
    await rig.clock.waitForSleepers(1)
    #expect(rig.system.showing?.origin == under(movedWindow), "the helper left its place with no window")
}

// With no System Settings window for about 3 seconds, the helper shows at
// the bottom center of the main screen, and moves under the window once it
// shows (R771).
@MainActor
@Test func withNoWindowFor3SecondsTheHelperShowsAtTheBottomOfTheScreen() async {
    let rig = HelperRig()
    rig.helper.show()
    // The first look is at once, so the fifth pause ends at 2.5 s and the
    // sixth at 3 s.
    for _ in 1..<AccessHelper.looksBeforeFallback {
        await rig.tick()
        await settle()
        #expect(rig.system.panels.isEmpty, "the helper showed before 3 seconds")
    }
    await rig.tick()
    await eventually("the helper") { rig.system.showing != nil }
    #expect(rig.system.showing?.origin == helperOrigin(window: nil, screens: [mainScreen], panel: panelSize))

    rig.system.window = firstWindow
    await rig.tick()
    await eventually("the move") { rig.system.showing?.origin == under(firstWindow) }
}

/// HelperClose is one way the helper closes.
enum HelperClose: Sendable {
    case button, settingsQuit, flareReadsChrome, acceptedDrop
}

// The helper closes on its close button, on the quit of System Settings,
// on the close of the controller (Flare reads Chrome), and on a drop that
// takes the drag of the icon. Each close stops the following and the quit
// watch, so a later tick or quit shows nothing (R773, R786).
@MainActor
@Test(arguments: [HelperClose.button, .settingsQuit, .flareReadsChrome, .acceptedDrop])
func eachCloseTakesTheHelperAwayAndStopsTheFollowing(close: HelperClose) async {
    let rig = HelperRig()
    rig.system.window = firstWindow
    rig.helper.show()
    await eventually("the helper") { rig.system.showing != nil }
    let panel = rig.system.panels[0]

    switch close {
    case .button: panel.onClose()
    case .settingsQuit: rig.system.onQuit?()
    case .flareReadsChrome: rig.helper.close()
    case .acceptedDrop: panel.onDragEnd(true)
    }
    #expect(panel.closed, "\(close)")
    #expect(rig.system.onQuit == nil, "\(close): the quit watch stayed")
    await eventually("the end of the following") { rig.clock.sleeperCount == 0 }
    rig.clock.advance(by: .seconds(10))
    await settle()
    #expect(rig.system.panels.count == 1, "\(close): a helper came back")
}

// A drag that ends with no drop (a drop that failed, or a release over
// nothing) keeps the helper, so the person can drag again: it still shows,
// follows the window and watches the quit (R786).
@MainActor
@Test func aDragWithNoDropKeepsTheHelper() async {
    let rig = HelperRig()
    rig.system.window = firstWindow
    rig.helper.show()
    await eventually("the helper") { rig.system.showing != nil }
    let panel = rig.system.panels[0]

    panel.onDragEnd(false)
    #expect(!panel.closed)
    #expect(rig.system.onQuit != nil, "the quit watch stopped")
    rig.system.window = movedWindow
    await rig.tick()
    await eventually("the move") { rig.system.showing?.origin == under(movedWindow) }
}

// The end of a drag reaches the helper through a task, so it comes after
// the drag callback returns. A new press during that gap is not likely,
// because the drag holds the mouse, so the check of the show number is a
// safety check: a late end of an old panel's drag must never close a newer
// helper, which stays and follows (R786).
@MainActor
@Test func aLateDropOfAnOldHelperLeavesTheNewOneAlone() async {
    let rig = HelperRig()
    rig.system.window = firstWindow
    rig.helper.show()
    await eventually("the first helper") { rig.system.showing != nil }
    let old = rig.system.panels[0]
    rig.helper.close()
    await eventually("the end of the first following") { rig.clock.sleeperCount == 0 }

    rig.helper.show()
    await eventually("the second helper") { rig.system.showing != nil && rig.system.panels.count == 2 }
    old.onDragEnd(true)
    #expect(!rig.system.panels[1].closed, "a late drop closed the new helper")
    #expect(rig.system.onQuit != nil, "a late drop stopped the quit watch")
    rig.system.window = movedWindow
    await rig.tick()
    await eventually("the move") { rig.system.showing?.origin == under(movedWindow) }
}

// A close while the helper still looks for the window ends the look, so no
// helper shows later when the window comes (R773).
@MainActor
@Test func aCloseDuringTheLookShowsNoHelperLater() async {
    let rig = HelperRig()
    rig.helper.show()
    await rig.clock.waitForSleepers(1)
    rig.helper.close()
    rig.system.window = firstWindow
    rig.clock.advance(by: .seconds(10))
    await settle()
    #expect(rig.system.panels.isEmpty)
}

// A second press shows no second helper and starts no second quit watch:
// during the look it changes nothing, and while the helper shows it moves
// the helper under the window at once, with no wait for the next look
// (R770, R772).
@MainActor
@Test func aSecondShowMovesTheOneHelperAtOnce() async {
    let rig = HelperRig()
    rig.helper.show()
    rig.helper.show()
    rig.system.window = firstWindow
    await rig.tick()
    await eventually("the helper") { rig.system.showing != nil }

    rig.system.window = movedWindow
    rig.helper.show()
    #expect(rig.system.showing?.origin == under(movedWindow))
    #expect(rig.system.panels.count == 1)
    #expect(rig.system.quitWatches == 1)
}
