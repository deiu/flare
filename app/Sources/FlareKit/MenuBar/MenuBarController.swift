import AppKit
import SwiftUI

// Flare owns its menu bar item and its panel (ruling R794, spec
// "Flare's own menu bar item and panel"). No macOS version has a public call
// that opens a MenuBarExtra window from code, so a notification click could
// open the popover only through a click on SwiftUI's status button (R183)
// or a private call (R792). With its own NSStatusItem and NSPanel, Flare
// shows its own window from code with public calls only, on macOS 15, 26
// and 27. The calls copy the panel test app that the owner checked live on
// macOS 27.2.1 (spec, appendix). The decisions of when to open and close
// are in MenuBarState and panelOrigin, where table tests reach them; this
// file only applies them, and no test makes its status item or panel.

/// MenuBarController owns Flare's menu bar item, its panel and the open
/// state, for the life of the app. Every event goes through one
/// `MenuBarState`, and the controller does what the state answers.
@MainActor
public final class MenuBarController: NSObject, PopoverControl {
    private var menuState = MenuBarState()
    private var statusItem: NSStatusItem?
    private var panel: MenuPanel?
    /// The hosting view of the content, made at the first show of the panel
    /// or at the first lend to the window. A hosting view in a panel that
    /// never showed could run the first appear of the panel's view at
    /// launch, and the view takes that appear as an open (it tells the
    /// notifier that the panel is open, R703). So the first appear waits for
    /// the first open of a surface, as it did in the MenuBarExtra window.
    /// It is the one content view of the app: it moves into the window of
    /// "Keep open in a window" and back with its state (R827, point 2).
    private var host: NSHostingView<PanelRoot>?
    /// Called when the state answers `.bringWindow`: the app gives the show
    /// of its `PanelWindowController`, so this controller does not know the
    /// window type.
    public var bringWindow: (@MainActor () -> Void)?
    /// The icon rectangle of the last show of the panel. `topLeft` uses it
    /// when the icon has no place now: with "Automatically hide and show
    /// the menu bar", the bar may hide while the person moves from the icon
    /// into the panel and presses "Settings…" (R795).
    private var lastIcon: CGRect?
    /// True when macOS 27 sends the clicks on the icon as sessions to this
    /// controller. Then the button has no action, and macOS highlights the
    /// icon during a session itself.
    private var usesSessions = false
    /// The content and the icon that come before `install()`. The app makes
    /// the controller before AppKit can make a status item, so it keeps
    /// them until then.
    private var content = AnyView(EmptyView())
    private var icon: (image: NSImage, label: String)?
    /// True when `show()` came before `install()`: the click on a
    /// notification that launched Flare (R207; R794 replaces the retry of
    /// R221). `install()` runs it.
    private var pendingShow = false
    /// When `install()` made the status item. A show from code that finds no
    /// place in the first `launchTime` after it tries again (`retryShow`).
    private var installedAt: ContinuousClock.Instant?
    /// True while `retryShow` runs, so one loop runs at a time.
    private var retrying = false
    /// How long after `install()` a show from code that finds no place
    /// tries again. The item gets its place a short time after it is made,
    /// and the click that launched Flare can come after the launch ends.
    private static let launchTime: Duration = .seconds(2)
    /// The global mouse-down monitor while the panel shows (`watchClicks`),
    /// at most one.
    private var clickMonitor: Any?

    /// init makes no AppKit object, so the app can make the controller
    /// before the app finishes launching.
    public override init() {
        super.init()
    }

    /// setContent gives the view of the panel. Before the first show it is
    /// kept; after it, the root of the hosting view changes, on the surface
    /// that holds it now.
    public func setContent<Content: View>(_ content: Content) {
        self.content = AnyView(content)
        if let host {
            host.rootView = PanelRoot(content: self.content, surface: host.rootView.surface)
        }
    }

    /// setIcon gives the image of the menu bar icon and its VoiceOver label.
    /// The image has no count, so the label says it (R423).
    public func setIcon(_ image: NSImage, label: String) {
        icon = (image, label)
        applyIcon()
    }

    /// install makes the status item and the panel. A second call does
    /// nothing. It runs a show that came before it.
    public func install() {
        guard statusItem == nil else { return }
        // The item keeps the default autosave name that AppKit gives it, so
        // the person can still move it in the menu bar. The place that the
        // MenuBarExtra item had may not carry over; the owner checks it live
        // (spec, "The icon").
        let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        statusItem = item
        usesSessions = adoptSessions(item)
        if !usesSessions {
            // Before macOS 27, or in a build with an older SDK, the button
            // action is the only way to see a click; it works on macOS 27
            // too (spec, test 4).
            item.button?.target = self
            item.button?.action = #selector(buttonClicked(_:))
            // The action runs at mouse-down, as a menu opens. A click on the
            // icon takes the key state from the panel at mouse-down, so the
            // close by lost key and the action then come together whatever
            // the length of the press, and the guard of 0.3 s holds. At
            // mouse-up, a press longer than the guard would open the panel
            // again.
            item.button?.sendAction(on: [.leftMouseDown])
        }
        applyIcon()

        let panel = MenuPanel(
            contentRect: NSRect(x: 0, y: 0, width: 1, height: 1),
            styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: true)
        // The level of a pop-up menu, as the MenuBarExtra panel had: it shows
        // over every normal window, and SettingsFront finds or leaves out
        // the panel by it as before; onPanelLeave knows it as an NSPanel.
        panel.level = .popUpMenu
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.isReleasedWhenClosed = false
        // MenuBarState alone decides when the panel shows. With the default
        // of a panel (true), AppKit hides it when Flare deactivates and can
        // show it again when Flare activates, while the state says closed;
        // a click outside would then not close it. The drag helper's panel
        // does the same (AccessHelperPanel).
        panel.hidesOnDeactivate = false
        // The panel shows on the Space where the person clicks the icon,
        // also over an app in full screen, as the menu bar does. Without
        // this, a show could take the person to the Space of an earlier
        // show.
        panel.collectionBehavior = [.moveToActiveSpace, .fullScreenAuxiliary]
        panel.delegate = self
        panel.onEscape = { [weak self] in self?.feed(.closeFromCode) }
        self.panel = panel
        installedAt = .now

        if pendingShow {
            pendingShow = false
            retryShow()
        }
    }

    /// show opens the panel under the icon, for a notification click, "Open
    /// Flare" and the click that launched Flare. It says whether the panel
    /// shows after the call, so it is true also when the panel showed
    /// already. Before `install()` it keeps one pending show and gives false.
    /// A show that finds no place in the first 2 seconds after `install()`
    /// gives false and tries again (`retryShow`).
    /// While the window holds the content, the show brings the window and
    /// gives true, with no pending show and no retry: the window needs no
    /// place under the icon.
    @discardableResult
    public func show() -> Bool {
        if menuState.isLent { return showOnce() }
        guard statusItem != nil else {
            pendingShow = true
            return false
        }
        if showOnce() { return true }
        if let installedAt, installedAt.duration(to: .now) < Self.launchTime {
            retryShow()
        }
        return false
    }

    /// showOnce asks the state for one show from code and says whether
    /// Flare shows after it: the panel, or the window that holds the content
    /// and that the state brought to the front.
    private func showOnce() -> Bool {
        feed(.showFromCode)
        return isShown || menuState.isLent
    }

    /// retryShow tries the show again for about 2 seconds (8 pauses of
    /// 250 ms), then gives up as a show with no place does (spec, "Open").
    /// The status item gets its place in the menu bar a short time after it
    /// is made, so the shows near the launch can find no icon rectangle.
    /// One loop runs at a time; a show while it runs adds nothing, because
    /// the loop shows the panel when it can.
    private func retryShow() {
        guard !retrying else { return }
        retrying = true
        Task { @MainActor in
            _ = await waitForPanel(
                shows: { self.showOnce() }, pause: { try? await Task.sleep(for: .milliseconds(250)) },
                maxPauses: 8)
            self.retrying = false
        }
    }

    /// close closes the panel. The open of Settings calls it (R765).
    public func close() {
        feed(.closeFromCode)
    }

    /// lendContent gives the one hosting view of the content to the window
    /// of "Keep open in a window" (R827, point 2), with the window surface
    /// in its environment, and closes the panel. In the app the window opens
    /// only from the more menu of the panel, so a hosting view exists then;
    /// the branch that makes one when none exists yet is a defense, and its
    /// first appear of the content is the open of the window, which is a
    /// real open too (R703). The caller puts the view into its window
    /// before the window becomes key, so the enter of that show runs. The
    /// move out of the panel tells the notifier that the content is away
    /// (`panelDuties`, `viewLeft`), until the window becomes key.
    ///
    /// The order matters. The view leaves the panel first, so the observer
    /// of `onPanelLeave` stops observing the panel, and the close of the
    /// panel (its resign of key) runs no leave of the content that the
    /// window shows now. Then the state closes the panel and knows that the
    /// content is lent, so the resign of key finds nothing to do.
    public func lendContent() -> NSView {
        let host = self.host ?? makeHost()
        if let panel, panel.contentView === host {
            panel.contentView = NSView()
        }
        feed(.contentLent)
        host.setSurface(.window)
        return host
    }

    /// takeBackContent puts the hosting view back into the panel with the
    /// menu bar surface, after the window closed and its leave ran. The
    /// caller has taken the view out of its window. With no panel yet (no
    /// `install()`), the view waits in no window, and `present` puts it in.
    /// The panel stays closed; the next click on the icon opens it.
    public func takeBackContent() {
        guard let host, menuState.isLent else { return }
        host.setSurface(.menuBar)
        if let panel {
            panel.contentView = host
        }
        feed(.contentBack)
    }

    /// isLent says whether the window of "Keep open in a window" holds the
    /// content now.
    public var isLent: Bool { menuState.isLent }

    /// isShown says whether the panel shows now.
    public var isShown: Bool {
        panel?.isVisible ?? false
    }

    // MARK: PopoverControl

    /// shows says whether the panel shows now.
    public func shows() -> Bool { isShown }

    /// closed closes the panel at once. SettingsFront calls it when it opens
    /// Settings (R765); the guard of "Two clicks" lives in MenuBarState, so
    /// there is no open click to forget any more.
    public func closed() {
        feed(.closeFromCode)
    }

    /// state gives one line for the log: the panel's window number,
    /// visibility and level, and whether the state takes the panel as open.
    /// It has no user data.
    public func state() -> String {
        let open = "open \(menuState.isOpen)"
        guard let panel else { return "no panel, \(open)" }
        return "panel \(panel.windowNumber) visible \(panel.isVisible) level \(panel.level.rawValue), \(open)"
    }

    // MARK: Events

    @objc private func buttonClicked(_ sender: Any?) {
        feed(.buttonAction)
    }

    /// feed hands one event to the state and applies the answer. The state
    /// changes before the panel does, because `orderOut` of the key panel
    /// calls `windowDidResignKey` at once, and a cancel of the session can
    /// call the end of the session at once: those events then find the
    /// state closed already and do nothing. `cancel` cancels the session of
    /// a session begin, when the state refuses it or the panel finds no
    /// place, so the menu bar does not stay open with no panel (spec, "Two
    /// clicks").
    private func feed(_ event: MenuBarEvent, cancel: (() -> Void)? = nil) {
        switch menuState.handle(event, at: .now) {
        case .open:
            if !present() {
                // A show with no place opens nothing, and the state must
                // match the panel, or the next click would be taken for a
                // close (spec, "Open").
                _ = menuState.handle(.closeFromCode, at: .now)
                cancel?()
            }
        case .close:
            dismiss()
        case .cancelSession:
            cancel?()
        case .bringWindow:
            bringWindow?()
        case .cancelSessionAndBringWindow:
            cancel?()
            bringWindow?()
        case .nothing:
            break
        }
    }

    /// iconAndScreens gives the icon rectangle and the screens of this
    /// moment, so a moved icon or a new screen size gets the right place. It
    /// gives nil when there is no status item or no button window.
    private func iconAndScreens() -> (icon: CGRect, screens: [PanelScreen])? {
        guard let button = statusItem?.button, let window = button.window else { return nil }
        let icon = window.convertToScreen(button.convert(button.bounds, to: nil))
        let screens = NSScreen.screens.map { PanelScreen(frame: $0.frame, visibleFrame: $0.visibleFrame) }
        return (icon, screens)
    }

    /// topLeft gives the top-left corner, in screen coordinates, for a window
    /// of `width` under the icon (R795): the x of the panel's place, and the
    /// top edge, which with a height of 0 is the origin's y. When the icon
    /// has no place now, it uses the icon rectangle of the last show of the
    /// panel, which is where the person last saw the icon. It gives nil when
    /// neither has a place.
    public func topLeft(forWidth width: CGFloat) -> CGPoint? {
        let size = CGSize(width: width, height: 0)
        if let (icon, screens) = iconAndScreens(), let origin = panelOrigin(icon: icon, panelSize: size, screens: screens) {
            return origin
        }
        guard let lastIcon else { return nil }
        let screens = NSScreen.screens.map { PanelScreen(frame: $0.frame, visibleFrame: $0.visibleFrame) }
        return panelOrigin(icon: lastIcon, panelSize: size, screens: screens)
    }

    /// hasPanelPlace says whether the panel could open under the icon now:
    /// the item has its panel, and the icon has a rectangle on a screen
    /// that gives the panel a size and a place. It is false for a hidden
    /// item, for the hidden menu bar of a full screen Space or of
    /// "Automatically hide and show the menu bar", and before `install()`.
    /// "Back to the menu bar" asks it before it keeps the state of the
    /// content for a panel that cannot show (`PanelWindowController`).
    public var hasPanelPlace: Bool { placeNow() != nil }

    /// placeNow is the one check of whether the panel has a place now, with
    /// the panel, the icon rectangle, the size and the origin of that place.
    /// `present` and `hasPanelPlace` both use it, so the two cannot differ.
    /// The size and the place come from the screen of the icon, and both
    /// are nil when no screen holds it.
    private func placeNow() -> (panel: MenuPanel, icon: CGRect, size: CGSize, origin: CGPoint)? {
        guard let panel, let (icon, screens) = iconAndScreens(),
            let size = panelSize(icon: icon, screens: screens),
            let origin = panelOrigin(icon: icon, panelSize: size, screens: screens)
        else {
            return nil
        }
        return (panel, icon, size, origin)
    }

    /// present places the panel under the icon and shows it. It gives false
    /// and shows nothing when the icon has no rectangle on a screen: the
    /// item is hidden, or the menu bar of a full screen Space is hidden.
    /// Flare never shows the panel at a guessed place (spec, "Open").
    private func present() -> Bool {
        // This check comes before the first hosting view is made, so a show
        // with no place does not run the panel's first appear.
        guard let (panel, icon, size, origin) = placeNow() else {
            return false
        }
        let host = self.host ?? makeHost()
        // The two-part panel has a fixed size (M20, R803), made again at each
        // show from the screen of the icon, so a new screen or a moved Dock
        // gets the right size. The content fills it, and each part of the
        // content scrolls inside it; the content never sizes the panel. The
        // hosting view may be in no window: it came back from the window
        // before `install()` made the panel, or it was made for the window.
        // The content may also have changed while the panel was closed: a
        // click on a notification selected another row (M15). The layout of
        // `holdContent` applies the updates that wait now, so that the first
        // frame can show that row and not the one before it. No test can
        // show that frame; the owner checks it live (`docs/QA.md` section
        // 4bt, item 62).
        panel.holdContent(host, contentRect: NSRect(origin: origin, size: size))
        lastIcon = icon
        // The panel does not activate Flare by itself, and keys such as ⌘R
        // need Flare active and the panel key. This activation worked in
        // the test app and in "Open Flare" (R775).
        NSApp.activate(ignoringOtherApps: true)
        panel.makeKeyAndOrderFront(nil)
        // The window is clear and its content rounded, so the shadow is made
        // again from what is drawn now, as the drag helper's panel does.
        panel.invalidateShadow()
        watchClicks()
        if !usesSessions {
            // A menu bar item looks pressed while its window is open. On
            // macOS 27 the session does this. The button clears its
            // highlight when its tracking of the click ends, so the highlight
            // is set one turn later, and not when the panel closed between.
            Task { @MainActor [weak self] in
                guard let self, self.isShown else { return }
                self.statusItem?.button?.highlight(true)
            }
        }
        return true
    }

    /// watchClicks starts the global mouse-down monitor while the panel
    /// shows. A click on another app's window takes the key state from the
    /// panel, but a click on another menu bar item or on Control Center can
    /// leave it key, and the panel would stay open. A global monitor sees
    /// only the events of other apps, never those of Flare's own windows.
    /// It feeds `.lostKey`, not `.closeFromCode`, so the guard of "Two
    /// clicks" also covers a click on Flare's own icon that the monitor may
    /// see on macOS 27, where the menu bar draws the icon.
    private func watchClicks() {
        guard clickMonitor == nil else { return }
        clickMonitor = NSEvent.addGlobalMonitorForEvents(
            matching: [.leftMouseDown, .rightMouseDown, .otherMouseDown]
        ) { [weak self] _ in
            self?.feed(.lostKey)
        }
    }

    /// stopWatchingClicks removes the monitor of `watchClicks`. Every close
    /// goes through `dismiss`, which calls it, so no monitor stays.
    private func stopWatchingClicks() {
        guard let clickMonitor else { return }
        NSEvent.removeMonitor(clickMonitor)
        self.clickMonitor = nil
    }

    /// makeHost makes the hosting view of the content at the first show of a
    /// surface (see `host`), on the menu bar surface; the caller puts it in
    /// its window.
    private func makeHost() -> NSHostingView<PanelRoot> {
        let host = Self.panelHost(content)
        self.host = host
        return host
    }

    /// panelHost makes the one kind of hosting view of the content: the
    /// content on the menu bar surface. It is apart from `makeHost` so that a
    /// test hosts what the app hosts (`HostedPanel.init(openedAsThePanel:)`).
    static func panelHost(_ content: AnyView) -> NSHostingView<PanelRoot> {
        let host = NSHostingView(rootView: PanelRoot(content: content, surface: .menuBar))
        // The frame of the panel comes from panelSize, and the root view
        // fills any size. With the default options the hosting view would
        // add the minimum, ideal and maximum sizes of the content as limits
        // of the window, which could fight that frame or move it on a
        // change of the content; with none, the frame alone decides.
        host.sizingOptions = []
        return host
    }

    /// dismiss hides the panel, puts the icon back to normal and ends a
    /// session that is in effect. The header of
    /// NSStatusItemExpandedInterfaceDelegate asks for that cancel when the
    /// window closes by another action of the person.
    private func dismiss() {
        stopWatchingClicks()
        panel?.orderOut(nil)
        if !usesSessions {
            statusItem?.button?.highlight(false)
        }
        cancelCurrentSession()
    }

    private func applyIcon() {
        guard let icon, let button = statusItem?.button else { return }
        button.image = icon.image
        button.setAccessibilityLabel(icon.label)
    }

    /// adoptSessions makes the controller the session delegate of `item`
    /// on macOS 27, and says whether it did. The gate leaves the macOS 27
    /// calls out of a build with an older SDK (Swift 6.1 and 6.2, which the
    /// package must still build with), and `#available` keeps them from
    /// running before macOS 27.
    private func adoptSessions(_ item: NSStatusItem) -> Bool {
        #if compiler(>=6.4)
        if #available(macOS 27, *) {
            item.expandedInterfaceDelegate = self
            return true
        }
        #endif
        return false
    }

    private func cancelCurrentSession() {
        #if compiler(>=6.4)
        if #available(macOS 27, *) {
            statusItem?.expandedInterfaceSession?.cancel()
        }
        #endif
    }
}

extension MenuBarController: NSWindowDelegate {
    /// A click outside the panel, Command-Tab and another key window of
    /// Flare (Settings) take the key state from the panel, and it closes. A
    /// click on the icon does this too, before the click reaches Flare,
    /// which is why MenuBarState has the guard of "Two clicks".
    public func windowDidResignKey(_ notification: Notification) {
        feed(.lostKey)
    }
}

#if compiler(>=6.4)
@available(macOS 27, *)
extension MenuBarController: @preconcurrency NSStatusItemExpandedInterfaceDelegate {
    /// macOS 27 starts a session for a click on the icon. A session that
    /// the state refuses, or that finds no place for the panel, is
    /// cancelled at once.
    public func statusItem(
        _ statusItem: NSStatusItem, didBegin session: NSStatusItemExpandedInterfaceSession
    ) {
        feed(.sessionBegan, cancel: { session.cancel() })
    }

    /// macOS 27 ends the session for a second click on the icon, or when the
    /// menu bar closes it.
    public func statusItemDidEndExpandedInterfaceSession(_ statusItem: NSStatusItem, animated: Bool) {
        feed(.sessionEnded)
    }
}
#endif

/// PanelRoot is the root view of the one hosting view of the content: the
/// content of `setContent` on a surface. The surface is a value of the
/// environment (`panelSurface`), and the corners are a clip whose radius the
/// surface gives. Both surfaces have this one view type with the same
/// modifiers, so a move from the panel to the window and back changes no
/// view identity, and every `@State` of the content stays (R827, point 2).
struct PanelRoot: View {
    /// The corner radius of the panel. The builder chose it to look like the
    /// MenuBarExtra window that the panel replaces; the owner compares the
    /// two live (spec, "Left to the builder").
    static let panelCornerRadius: CGFloat = 12

    let content: AnyView
    let surface: PanelSurface

    var body: some View {
        // The clip changes no size: the content fills the frame of its
        // window (panelSize on the panel, R803). The titled window has
        // square corners, so its radius is 0, with the same modifier.
        content
            .clipShape(RoundedRectangle(cornerRadius: cornerRadius, style: .continuous))
            .environment(\.panelSurface, surface)
    }

    private var cornerRadius: CGFloat {
        switch surface {
        case .menuBar: return Self.panelCornerRadius
        case .window: return 0
        }
    }
}

extension NSHostingView where Content == PanelRoot {
    /// setSurface puts the same content on `surface`. It is the one step that
    /// changes the surface of the hosting view, so a test can play it.
    func setSurface(_ surface: PanelSurface) {
        rootView = PanelRoot(content: rootView.content, surface: surface)
    }
}

extension NSWindow {
    /// holdContent gives this window the frame of `contentRect` first, then
    /// puts `content` in as its content view when it is not there yet, and
    /// lays it out. The order is the point. The panel is made 1 by 1 point
    /// at `install()`, and SwiftUI runs the first appear of the content, and
    /// the first settle of the selection with it, at the first layout of the
    /// content in its window, which a change of the frame starts. A scroll
    /// by code then (the selected row of a list, the open entry of the
    /// Docker pane) reads the size that the scroll view has at that moment.
    /// In a window that grows from 1 point, the list is 30 points high, so a
    /// row of 36 points that is in sight at rest is not whole, and the
    /// scroll brings it to the top margin: a list longer than its view stays
    /// scrolled past the heading of its first group when the window has its
    /// size. In a window that has its size first, the scroll sees the real
    /// height and leaves a row in sight alone. The layout comes last, so that
    /// the updates that wait (a row that a notification click selected while
    /// the panel was closed) apply before the first frame.
    /// `present` of `MenuBarController` calls it, and
    /// `HostedPanel.init(openedAsThePanel:)` calls it on a panel of 1 by 1
    /// point, as `install()` makes it.
    func holdContent(_ content: NSView, contentRect: NSRect) {
        setFrame(frameRect(forContentRect: contentRect), display: false)
        if contentView !== content {
            contentView = content
        }
        content.layoutSubtreeIfNeeded()
    }
}

/// MenuPanel is the window of the two-part panel. A borderless panel cannot
/// become key by default, and the panel needs the key state for its keys
/// (the hidden key buttons of `Panel/KeyButtons.swift`) and for the focus of
/// its search field.
private final class MenuPanel: NSPanel {
    /// Called for Escape that no view of the panel took. The panel's own
    /// Escape key (`PanelCommand.escape`) closes the search, then leaves the
    /// Ignored list, and is off when there is neither, so then Escape comes
    /// here and closes the panel, as it may in a MenuBarExtra window (M22).
    /// The search field runs Escape itself while it has the focus, with the
    /// same rule. The owner checks it live.
    var onEscape: (@MainActor () -> Void)?

    override var canBecomeKey: Bool { true }

    override func cancelOperation(_ sender: Any?) {
        onEscape?()
    }
}
