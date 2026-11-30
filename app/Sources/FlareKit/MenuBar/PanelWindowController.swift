import AppKit
import SwiftUI

// "Keep open in a window" (O8, R827): the content of Flare's panel moves into
// a normal titled window that stays open beside another app, with a Dock icon
// while it shows. There is one content view, the hosting view of
// `MenuBarController`, and it shows on one surface at a time, so this
// controller borrows it (`lendContent`) and gives it back after the window
// closes (`takeBackContent`); it never reaches into the panel. While the
// window holds the content, the panel cannot open: the menu bar state brings
// this window instead (`MenuBarState.isLent`). The window is never an
// `NSPanel`, because the observer of `onPanelLeave` takes an `NSPanel` for the
// menu bar panel, and would run the leave at every resign of key. No test
// shows the window; the owner checks it live.

/// PanelWindowController owns the window of "Keep open in a window" for the
/// life of the app. The app makes one and calls `show()`; the close of the
/// window gives the content back to the menu bar.
@MainActor
public final class PanelWindowController {
    /// The frame autosave name of the app's window, so its place holds over
    /// a restart (R827, point 3).
    public static let frameName = "FlarePanelWindow"

    private let menuBar: MenuBarController
    private let front: SettingsFront
    private let autosaveName: String?
    /// The one window, made at the first show. It is kept after a close and
    /// shown again, so the place where the person left it stays.
    private var window: PanelWindow?
    private var closeObserver: (any NSObjectProtocol)?
    /// Counts the shows, so that a way back that a later show overtook does
    /// nothing (`windowWillClose`).
    private var shows = 0

    /// isShown is true from `show()` until the window closes, also while the
    /// window is minimized. It is the controller's own state and not the
    /// window's `isVisible`, which is false for a minimized window and in the
    /// turn before the front brings the window.
    public private(set) var isShown = false

    /// Makes the controller. It makes no window until the first show. The
    /// app gives `frameName` as `autosaveName`; a test gives nil, or a name
    /// of its own, so that it writes no frame into the defaults of the app.
    public init(menuBar: MenuBarController, front: SettingsFront, autosaveName: String? = PanelWindowController.frameName) {
        self.menuBar = menuBar
        self.front = front
        self.autosaveName = autosaveName
    }

    /// show moves the content into the window and shows it, or brings the
    /// window to the front when it shows already, also from the Dock when it
    /// is minimized. The front's hold (`SettingsFront.holdPanelWindow`)
    /// orders the window in, after it made Flare a regular app; the one
    /// other call that puts the window on screen is `deminiaturize`, for a
    /// window that the person minimized, and it runs after the content is
    /// in the window. So the content is in the window before the window
    /// becomes key, and the observer of `onPanelLeave` sees that first
    /// become-key and runs the enter of this show.
    public func show() {
        let window = self.window ?? makeWindow()
        shows += 1
        // The content is in the window while it is lent, also in the turn
        // between a close and the way back that this show cancels.
        if !menuBar.isLent {
            window.contentView = menuBar.lendContent()
        }
        if window.isMiniaturized {
            window.deminiaturize(nil)
        }
        isShown = true
        front.holdPanelWindow(window)
    }

    /// close closes the window, as its red button does. The content goes
    /// back to the menu bar after the leave ran. A close while the window
    /// does not show does nothing. The hosting view stays in a closed window
    /// until the way back one turn later, so a second willClose in that turn
    /// would run the leave a second time. AppKit posts none for a second
    /// close of a closed window on macOS 27.2, but no document promises it,
    /// so the controller's own state decides.
    public func close() {
        guard isShown else { return }
        window?.close()
    }

    /// makeWindow makes the one window: titled, closable and minimizable,
    /// never resizable, because the line counts of the command boxes hold
    /// only at the content width of the window surface (`PanelSurface`).
    private func makeWindow() -> PanelWindow {
        let size = PanelSurface.window.contentSize
        let window = PanelWindow(
            contentRect: NSRect(origin: .zero, size: size), styleMask: [.titled, .closable, .miniaturizable],
            backing: .buffered, defer: true)
        // The app's name is the title: the prototype's title row says "Flare".
        window.title = "Flare"
        // The controller keeps the window and shows it again. With the
        // default, a close would free it under the controller.
        window.isReleasedWhenClosed = false
        // The title bar has the ground of the list column, as the
        // prototype's `.titlebar` (`ink0`). The color is a dynamic NSColor
        // (`Theme` pairs), which AppKit resolves under the window's
        // appearance each time it draws the background, and the window takes
        // the appearance of the app (`NSApp.appearance`, the setting
        // "Appearance"), so the ground follows a change while it shows.
        window.titlebarAppearsTransparent = true
        window.backgroundColor = NSColor(Theme.ink0)
        // The content draws its own hairline under the title bar on the
        // window surface (`drawsTopHairline`), so the window draws none.
        window.titlebarSeparatorStyle = .none
        // One window of its own kind: a tab bar or a merge with the Settings
        // window would change the content size.
        window.tabbingMode = .disallowed
        // Each launch starts in the menu bar (R827, point 3), so macOS must
        // not bring the window back at a launch; the content is in it only
        // after `show()` lends it. The frame autosave name keeps its place.
        window.isRestorable = false
        place(window, size: size)
        closeObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.willCloseNotification, object: window, queue: nil
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.windowWillClose() }
        }
        self.window = window
        return window
    }

    /// place gives the window its place at its making: the stored place when
    /// the autosave name has one, else under the menu bar icon as the panel
    /// is, kept inside the visible frame of its screen, else the middle of
    /// the main screen. The size never comes from the stored frame. AppKit
    /// gives a window that is not resizable only the stored place: on macOS
    /// 27.2, `aStoredFrameGivesThePlaceAndNotTheSize` passes also without
    /// the calls of `setContentSize` and `setFrameTopLeftPoint` below. The
    /// content size is set after the stored frame anyway, with the top-left
    /// corner kept, because no document promises that, and a stored size
    /// would change the line counts.
    private func place(_ window: NSWindow, size: CGSize) {
        var stored = false
        if let autosaveName {
            stored = window.setFrameUsingName(autosaveName)
            window.setFrameAutosaveName(autosaveName)
        }
        let topLeft = CGPoint(x: window.frame.minX, y: window.frame.maxY)
        window.setContentSize(size)
        window.setFrameTopLeftPoint(topLeft)
        guard !stored else { return }
        let screens = NSScreen.screens.map { PanelScreen(frame: $0.frame, visibleFrame: $0.visibleFrame) }
        if let corner = menuBar.topLeft(forWidth: window.frame.width),
            let frame = panelWindowFrame(topLeft: corner, size: window.frame.size, screens: screens)
        {
            window.setFrame(frame, display: false)
        } else {
            window.center()
        }
    }

    /// windowWillClose starts the way back of the content. The leave of the
    /// content runs on this same willClose, through the observer of
    /// `onPanelLeave`, and the order of the observers of one notification is
    /// not promised. A move of the hosting view out of the window inside
    /// this pass detaches that observer before it sees the close, and the
    /// leave does not run; `theCloseOfTheWindowRunsTheLeaveOnceAndGivesTheContentBack`
    /// fails then. So the content goes back one turn of the main actor
    /// later, and only when no show came in between: such a show keeps the
    /// content in the window and holds it again.
    private func windowWillClose() {
        isShown = false
        let closedAt = shows
        Task { @MainActor [weak self] in
            guard let self, self.shows == closedAt, let window = self.window else { return }
            window.contentView = NSView()
            self.menuBar.takeBackContent()
        }
    }
}

/// PanelWindow is the window of "Keep open in a window". It is a plain
/// titled window and never an `NSPanel` (see the file comment).
final class PanelWindow: NSWindow {
    /// Escape that no view of the content took. The content's own Escape
    /// (`PanelCommand.escape`) closes the search, the status view or the
    /// Ignored list, and is off when none shows, so then Escape comes here.
    /// The panel closes in that case (`MenuPanel`), but this window is made
    /// to stay open, so it does nothing; without this, the key would reach
    /// the end of the responder chain and beep. The owner checks it live.
    override func cancelOperation(_ sender: Any?) {}
}
