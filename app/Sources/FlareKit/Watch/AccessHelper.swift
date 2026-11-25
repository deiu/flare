import AppKit
import Foundation

// The drag helper of "Open Settings" on the Chrome note (owner, 2026-11-24;
// R770 to R774, R786). The press opens Full Disk Access in System Settings,
// but Flare is not in that list, so the person must add it. Other Mac apps
// show a small floating window near System Settings with their icon, and the
// person drags the icon into the list. This controller decides when that
// window shows, where it goes and when it closes; `AccessHelperPanel.swift`
// holds the AppKit window and the drag.
//
// It sits beside `ChromeAccessCheck`, which starts and ends it, because both
// serve the one press. It is not in `Views/`, which holds the SwiftUI views
// of the popover: the helper is an AppKit window of its own, and its rules
// (the look for System Settings, the following, the close) are watch rules.
//
// Privacy (inventory-stays-on-the-mac): the helper reads the owner PID, the
// layer and the bounds of the windows on screen, to find the one window of
// System Settings, and never their names: `kCGWindowName` needs Screen
// Recording, and Flare needs no window title. Nothing it reads is logged,
// stored or sent (R771).

/// AccessHelping is the drag helper as `ChromeAccessCheck` sees it, so a
/// test gives a fake and no window shows.
@MainActor
public protocol AccessHelping: AnyObject {
    /// show starts the helper, or places it again when it shows already.
    func show()
    /// close ends the helper. It does nothing when no helper shows.
    func close()
}

/// HelperScreen is one screen in Cocoa coordinates (origin at the bottom
/// left of the main screen): its whole frame and the part that the menu bar
/// and the Dock leave free.
struct HelperScreen: Equatable, Sendable {
    var frame: CGRect
    var visible: CGRect
}

/// The space between the bottom of the System Settings window and the top of
/// the helper, in points.
let helperGap: CGFloat = 12
/// The least space between the helper and the edge of the visible frame, so
/// that the helper never touches the Dock or the edge of the screen.
let helperEdge: CGFloat = 8

/// helperOrigin gives the bottom-left corner of the helper in Cocoa
/// coordinates (R771). `window` is the System Settings window in CG
/// coordinates (origin at the top left of the main screen, y down), as
/// `CGWindowListCopyWindowInfo` gives it; `screens` starts with the main
/// screen (`NSScreen.screens[0]`, the screen whose top-left corner is the CG
/// origin). The helper goes just under the window, centered on it, inside
/// the visible frame of the screen that holds most of the window; a window
/// too low puts the helper at the bottom of that frame. With no window, the
/// helper goes to the bottom center of the main screen's visible frame. With
/// no screen there is no place, and the answer is nil.
func helperOrigin(window: CGRect?, screens: [HelperScreen], panel: CGSize) -> CGPoint? {
    guard let main = screens.first else { return nil }
    guard let window else {
        let visible = main.visible
        return CGPoint(x: visible.midX - panel.width / 2, y: visible.minY + helperEdge)
    }
    // CG y runs down from the top of the main screen, Cocoa y up from its
    // bottom, so the flip uses the main screen's height for every screen.
    let cocoa = CGRect(
        x: window.minX, y: main.frame.maxY - window.maxY, width: window.width, height: window.height)
    let screen = screenOf(cocoa, screens: screens) ?? main
    let room = screen.visible.insetBy(dx: helperEdge, dy: helperEdge)
    var x = cocoa.midX - panel.width / 2
    var y = cocoa.minY - helperGap - panel.height
    x = min(max(x, room.minX), room.maxX - panel.width)
    y = min(max(y, room.minY), room.maxY - panel.height)
    return CGPoint(x: x, y: y)
}

/// screenOf gives the screen that holds the largest part of `rect`, or nil
/// when no screen holds any of it.
private func screenOf(_ rect: CGRect, screens: [HelperScreen]) -> HelperScreen? {
    var best: (screen: HelperScreen, area: CGFloat)?
    for screen in screens {
        let part = screen.frame.intersection(rect)
        guard !part.isNull, part.width > 0, part.height > 0 else { continue }
        let area = part.width * part.height
        if area > (best?.area ?? 0) { best = (screen, area) }
    }
    return best?.screen
}

/// settingsWindow gives the bounds, in CG coordinates, of the largest window
/// of System Settings in `list`, the answer of
/// `CGWindowListCopyWindowInfo(.optionOnScreenOnly, kCGNullWindowID)`.
/// `pids` are the process IDs of System Settings. Only a window at layer 0
/// (a normal app window, not a menu or a status item) counts. The largest
/// one is the main window: a sheet or an alert of System Settings is a
/// window of its own at layer 0, in front of the main window and smaller, and
/// the helper must not jump under it. It reads only the owner PID, the
/// layer and the bounds of each entry, never the name (R771).
func settingsWindow(in list: [[String: Any]], pids: Set<pid_t>) -> CGRect? {
    var best: CGRect?
    for entry in list {
        guard let pid = (entry[kCGWindowOwnerPID as String] as? NSNumber)?.int32Value, pids.contains(pid),
            (entry[kCGWindowLayer as String] as? NSNumber)?.intValue == 0,
            let dict = entry[kCGWindowBounds as String] as? NSDictionary,
            let bounds = CGRect(dictionaryRepresentation: dict as CFDictionary),
            // System Settings can keep a window of no size on screen; the
            // helper must not go under it.
            bounds.width >= helperMinWindow, bounds.height >= helperMinWindow
        else { continue }
        if bounds.width * bounds.height > (best.map { $0.width * $0.height } ?? 0) { best = bounds }
    }
    return best
}

/// A window of System Settings smaller than this, in points, is not its main
/// window. The main window is always several hundred points wide.
let helperMinWindow: CGFloat = 100

/// HelperPanelShowing is the window of the helper, so a test gives a fake
/// and no window shows.
@MainActor
protocol HelperPanelShowing: AnyObject {
    /// The size of the panel, for the placement.
    var size: CGSize { get }
    /// The bottom-left corner of the panel, in Cocoa coordinates.
    var origin: CGPoint { get set }
    /// show puts the panel on screen without taking the focus.
    func show()
    /// close takes the panel off the screen for good.
    func close()
}

/// HelperSystem is what the helper needs from macOS: the System Settings
/// window, the screens, the panel and the quit of System Settings.
@MainActor
protocol HelperSystem: AnyObject {
    /// settingsWindowBounds gives the largest window at layer 0 of System
    /// Settings in CG coordinates, or nil when none is on screen.
    func settingsWindowBounds() -> CGRect?
    /// screens gives every screen, the main screen first.
    func screens() -> [HelperScreen]
    /// makePanel makes the panel. `onClose` runs when the person presses its
    /// close button. `onDragEnd` runs when a drag of the icon ends, with
    /// true when a drop took it and false when the drag ended with no drop.
    func makePanel(
        onClose: @escaping @MainActor () -> Void, onDragEnd: @escaping @MainActor (_ accepted: Bool) -> Void
    ) -> any HelperPanelShowing
    /// watchSettingsQuit calls `onQuit` when System Settings quits, until
    /// the returned stop runs.
    func watchSettingsQuit(_ onQuit: @escaping @MainActor @Sendable () -> Void) -> @MainActor () -> Void
}

/// AccessHelper shows the drag helper under the System Settings window after
/// the press of "Open Settings", follows that window, and closes the helper
/// on its close button, on the quit of System Settings, on a drop that takes
/// the drag of the icon (R786), or when `ChromeAccessCheck` sees that Flare
/// can read Chrome. It shows at most one helper. It never activates Flare
/// and never changes its activation policy, so `SettingsFront`, which owns
/// the Dock icon, never sees it (R774).
@MainActor
public final class AccessHelper: AccessHelping {
    /// The bundle ID of System Settings. It is fixed text, so no text of the
    /// feed or of a scan chooses the app whose window the helper follows.
    nonisolated public static let settingsBundleID = "com.apple.systempreferences"
    /// The time between two looks for the System Settings window, before the
    /// helper shows and while it follows the window (R772).
    nonisolated static let followInterval: Duration = .milliseconds(500)
    /// The looks that find no window before the helper shows at the bottom
    /// of the main screen: 6 pauses of 0.5 s, about 3 seconds, the time that
    /// System Settings takes to start on a slow Mac (R771).
    nonisolated static let looksBeforeFallback = 6

    private let system: any HelperSystem
    private let sleep: @Sendable (Duration) async throws -> Void
    private var panel: (any HelperPanelShowing)?
    private var follow: Task<Void, Never>?
    private var stopQuitWatch: (@MainActor () -> Void)?
    /// The number of the last show that began, so that a look of a closed
    /// helper that wakes late changes nothing.
    private var run = 0

    /// Makes the helper of the app. It does nothing until `show`: it makes
    /// no window and watches nothing, because the app makes it at launch.
    public convenience init() {
        self.init(system: LiveHelperSystem(), sleep: { try await Task.sleep(for: $0) })
    }

    /// Makes the helper with `system` and `sleep`, so a test gives fakes
    /// and a test clock, and nothing shows or sleeps.
    init(system: any HelperSystem, sleep: @escaping @Sendable (Duration) async throws -> Void) {
        self.system = system
        self.sleep = sleep
    }

    /// show starts the look for the System Settings window. A show while the
    /// helper shows only places it again, at once, so there is never a
    /// second helper; a show while the first look runs changes nothing.
    public func show() {
        if let panel {
            place(panel)
            return
        }
        guard follow == nil else { return }
        run += 1
        let run = run
        stopQuitWatch = system.watchSettingsQuit { [weak self] in self?.close() }
        follow = Task { [weak self] in await self?.follow(run: run) }
    }

    /// close takes the helper away and stops the look, the following and the
    /// quit watch.
    public func close() {
        run += 1
        follow?.cancel()
        follow = nil
        stopQuitWatch?()
        stopQuitWatch = nil
        panel?.close()
        panel = nil
    }

    /// follow looks for the System Settings window every 0.5 s. The helper
    /// shows at the first look that finds it, or after about 3 seconds with
    /// none. Then each look moves the helper with the window.
    private func follow(run: Int) async {
        var misses = 0
        while run == self.run {
            if let panel {
                place(panel)
            } else {
                let window = system.settingsWindowBounds()
                if window != nil || misses >= Self.looksBeforeFallback {
                    let panel = system.makePanel(
                        onClose: { [weak self] in self?.close() },
                        onDragEnd: { [weak self] accepted in self?.dragEnded(accepted: accepted, run: run) })
                    if let origin = helperOrigin(window: window, screens: system.screens(), panel: panel.size) {
                        panel.origin = origin
                    }
                    self.panel = panel
                    panel.show()
                } else {
                    misses += 1
                }
            }
            do { try await sleep(Self.followInterval) } catch { return }
        }
    }

    /// dragEnded closes the helper when a drop took the drag of the icon:
    /// the person who dropped Flare into the list has no more use for it,
    /// and may never open the popover, whose check would close it (R786).
    /// A drag with no drop keeps it, so the person can try again. `run` is
    /// the show that made the panel, so the late end of a drag of a helper
    /// that closed never closes a newer one.
    private func dragEnded(accepted: Bool, run: Int) {
        guard accepted, run == self.run else { return }
        close()
    }

    /// place moves the helper under the System Settings window. With no
    /// window on screen (minimized, closed, or on another Space), the
    /// helper keeps its place: the fallback place is only for the first
    /// show (R772).
    private func place(_ panel: any HelperPanelShowing) {
        guard let window = system.settingsWindowBounds(),
            let origin = helperOrigin(window: window, screens: system.screens(), panel: panel.size),
            origin != panel.origin
        else { return }
        panel.origin = origin
    }
}
