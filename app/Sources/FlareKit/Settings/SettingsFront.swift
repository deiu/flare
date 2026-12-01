import AppKit
import SwiftUI
import os

// The Settings window comes to the front on every open (R765, which changes
// R193). The owner saw it open behind the window of the app in front (macOS
// 27.2), and Flare has no Dock icon and is not in Command-Tab, so a person
// cannot bring it forward. A first fix with only the calls of R748
// (`activate(ignoringOtherApps:)`, `makeKeyAndOrderFront` and
// `orderFrontRegardless` one turn later) failed in the owner's live test of
// 2026-11-24. So Flare now becomes a regular app (with a Dock icon) while
// Settings is open, which is the fallback that R748 named: macOS brings a
// regular app's window forward, and refuses it for an accessory app.
//
// The welcome window of the first launch had only the calls of R748, which
// nobody saw work, so it gets the same fallback (R775, which changes R748):
// Flare is a regular app while the welcome shows too. The window of "Keep
// open in a window" (O8) is held the same way, because it is a normal window
// that a person must reach from the Dock and Command-Tab. This front owns the
// activation policy for all of these windows, so the close of one never takes
// the Dock icon from another.

/// SettingsFrontSystem is what `SettingsFront` asks of AppKit. The app uses
/// `AppKitSettingsSystem`; a test gives a fake, so that no test changes the
/// activation of the test process, shows a window or sleeps.
@MainActor
public protocol SettingsFrontSystem {
    /// Makes Flare a regular app (true: a Dock icon, and macOS lets it come
    /// to the front) or an accessory app again (false: no Dock icon), and
    /// says whether macOS took the change.
    func setRegular(_ regular: Bool) -> Bool
    /// Asks macOS to make Flare the active app.
    func activate()
    /// Whether Flare is the active app now.
    func isActive() -> Bool
    /// The windows of the app (`NSApp.windows`).
    func windows() -> [NSWindow]
    /// Makes `window` the key window and puts it in front.
    func bring(_ window: NSWindow)
    /// Waits a short time between two looks for the window.
    func pause() async
    /// The time now, in seconds from any fixed start (the system uptime).
    func clock() -> TimeInterval
    /// Waits `seconds`.
    func wait(_ seconds: TimeInterval) async
    /// Starts to tell `handler` of each change of the active app, and gives
    /// a token for `stopObserving`.
    func observeFocus(_ handler: @escaping @MainActor (FocusEvent) -> Void) -> AnyObject
    /// Ends the observation that `observeFocus` started with `token`.
    func stopObserving(_ token: AnyObject)
}

/// PopoverControl is the popover of the menu bar icon, as `SettingsFront`
/// sees it: whether its panel shows, a close of the panel itself, and a
/// line of its state for the log. The app gives its `MenuBarController`
/// (R794); a test gives a fake.
@MainActor
public protocol PopoverControl {
    /// Whether the popover's panel shows now.
    func shows() -> Bool
    /// Hides the popover's panel and puts the menu bar button back to its
    /// normal state.
    func close()
    /// Tells the app that an open of Settings closes the popover. The app's
    /// controller closes the panel at once (R794).
    func closed()
    /// The panel's window number, visibility and level, and whether the app
    /// takes the popover as open, with no user data, for the log.
    func state() -> String
}

/// FocusEvent is one change of the active app that `SettingsFront` logs.
public enum FocusEvent: Sendable {
    /// Flare stopped being the active app.
    case flareResigned
    /// An app became the active app; `isFlare` says whether it is Flare.
    case activated(bundleID: String?, isFlare: Bool)
}

/// SettingsFront opens the Settings window and brings it to the front. Every
/// place in Flare that opens Settings goes through `open`, so they cannot
/// drift. The one exception is the "Settings…" item that SwiftUI adds to the
/// app menu (⌘, while a Flare window other than the popover is key): Flare is
/// already the active app there, so the window comes forward anyway.
///
/// An open makes Flare a regular app, activates it, opens the window, then
/// looks for the window from the next turn of the main actor on, for at most
/// `maxLooks` looks. When it finds it, it brings it to the front, and brings
/// it again (at most `maxBrings` times in all) while Flare is not active or
/// the window is not key. It watches the window: its close ends the open.
/// When no window shows in that time, the open ends too. At the end of an
/// open, Flare becomes an accessory app again once no other window of Flare
/// shows (the welcome window, an update window), so a Dock icon never stays
/// after the last of them.
///
/// The welcome window goes through `holdWelcome` (R775), and the window of
/// "Keep open in a window" through `holdPanelWindow`: Flare is a regular app
/// while each shows, and its close ends that by the same rule, once no other
/// window of Flare shows. One front owns the policy of every window, so they
/// never disagree about the Dock icon.
@MainActor
public final class SettingsFront {
    /// How many times an open looks for the window. With the pause of
    /// `AppKitSettingsSystem`, 60 looks are about 3 seconds; a first open of
    /// Settings takes well under a second.
    nonisolated static let maxLooks = 60
    /// How many times an open brings the window forward when Flare is still
    /// not active or the window not key after a bring. The owner's live log
    /// showed one bring enough; the others cover a slow activation.
    nonisolated static let maxBrings = 4
    /// How long after the last bring the focus changes are logged.
    nonisolated static let watchTime: TimeInterval = 2
    /// When, in seconds after the open request, the key state of the
    /// window and the state of the popover are logged.
    nonisolated static let checkTimes: [TimeInterval] = [0.1, 0.25, 0.5, 1]

    /// The window of the Settings scene, as the anchor last saw it. It is
    /// weak, so a window that SwiftUI lets go is not kept alive here.
    private weak var anchored: NSWindow?
    /// The window whose close ends the open, and the observer token.
    private weak var watched: NSWindow?
    private var closeObserver: (any NSObjectProtocol)?
    /// The observer of every window close, while Flare stays a regular app
    /// for another window of Flare after Settings.
    private var othersObserver: (any NSObjectProtocol)?
    /// The welcome window while `holdWelcome` holds it, and the observer of
    /// its close. They are apart from `watched`, because `find` takes the
    /// watched window for Settings, and the welcome must never be brought
    /// as Settings.
    private weak var welcome: NSWindow?
    private var welcomeObserver: (any NSObjectProtocol)?
    /// The window of "Keep open in a window" while `holdPanelWindow` holds
    /// it, and the observer of its close. They are apart from `watched` for
    /// the reason of `welcome`. The window lives as long as the app, so its
    /// end drops it here; a window kept after its close would keep the Dock
    /// icon for good.
    private weak var panelWindow: NSWindow?
    private var panelWindowObserver: (any NSObjectProtocol)?
    /// Counts the holds of the window of "Keep open in a window", so that
    /// only the loop of the newest hold brings the window. Each show of the
    /// window holds it again, and an older loop that still runs could pull
    /// the window forward after the person clicked another app.
    private var panelWindowHolds = 0
    /// True from an open until the Settings window closes or the open finds
    /// no window. Only then does a window that the anchor joins get watched,
    /// so a window that SwiftUI shows with no open (the app menu item)
    /// changes nothing (R193).
    private var inEffect = false
    /// True while this front has made Flare a regular app.
    private var regularNow = false
    /// Counts the opens, so that only the last open's timeout ends the open;
    /// an older open's look must not take the Dock icon away while a newer
    /// open still looks.
    private var generation = 0
    /// The time of the open request, for the times in the focus lines.
    private var openedAt: TimeInterval = 0
    /// The time of the last bring; the focus lines run until `watchTime`
    /// after it.
    private var lastBringAt: TimeInterval = 0
    /// The token of the focus observer, while one runs.
    private var focusToken: AnyObject?
    /// The popover of the current open, when it opened from the popover.
    private var popover: (any PopoverControl)?
    private let system: any SettingsFrontSystem
    /// Gives the top-left corner, in screen coordinates, for a window of the
    /// given width under the menu bar icon, or nil when the icon has no place
    /// (R795). The app sets it; nil (the default) never moves a window. It
    /// gives the top corner and not the origin, because the height of the
    /// Settings window may not be final at the join and changes with each
    /// tab (R738), while the top edge does not depend on it.
    public var place: (@MainActor (CGFloat) -> CGPoint?)?
    /// The lines of each step, for the owner's live check (`docs/QA.md`
    /// section 4bj): the open, the policy, how the window was found, each
    /// bring and the state after it, the popover's state (window number,
    /// visibility, level, the button's state) around its close, the key
    /// state of Settings and whether the popover shows at `checkTimes`, and
    /// each resign of Flare and app activation with its time since the
    /// open. They are at the level notice, because macOS keeps info and
    /// debug lines only in memory, and `log show` would miss them later.
    /// They hold numbers and flags only; the bundle ID of an activated app
    /// is private, so the log does not name it, and no path or user data
    /// is logged. The welcome window (`docs/QA.md` section 4az) and the
    /// window of "Keep open in a window" write their lines here too, because
    /// the policy lines of every window come from one `setRegular`, and one
    /// `log show` must hold the whole story of the Dock icon.
    private let log: Logger

    /// Makes a front that acts through `system` and writes its lines to
    /// `log`; the app uses the defaults. Tests give a disabled log, so that
    /// the owner's `log show` holds only the app's lines.
    public init(
        system: any SettingsFrontSystem = AppKitSettingsSystem(),
        log: Logger = Logger(subsystem: "dev.deiu.flare", category: "settings-front")
    ) {
        self.system = system
        self.log = log
    }

    /// open makes Flare a regular app, activates it and calls `show` (the
    /// `openSettings` action of a view). Then it looks for the window and
    /// brings it to the front (see the type). It gives back that task, so
    /// that a test can wait for it.
    ///
    /// An open from the popover gives `popover` and `dismiss` (SwiftUI's
    /// dismiss of the popover's view). The popover must close before the
    /// bring: Flare stays active while Settings is open, so nothing else
    /// closes it, and its panel at the level of a pop-up menu would cover
    /// Settings. So the open calls `dismiss` and `PopoverControl.closed`,
    /// which closes Flare's own panel at once (R794); the dismiss closed the
    /// MenuBarExtra window that held the popover before (the owner's live
    /// test of 2026-11-24, 11:44), and may do nothing for Flare's own panel.
    /// One turn later, before the first bring, a panel that still shows is
    /// closed by `PopoverControl.close`. Each step is logged.
    @discardableResult
    public func open(
        popover: (any PopoverControl)? = nil, dismiss: () -> Void = {}, _ show: () -> Void
    ) -> Task<Void, Never> {
        generation += 1
        let mine = generation
        inEffect = true
        log.notice("open requested (\(mine, privacy: .public))")
        openedAt = system.clock()
        self.popover = popover
        if let popover {
            log.notice("popover before dismiss: shows \(popover.shows(), privacy: .public)")
            log.notice("popover before dismiss: \(popover.state(), privacy: .public)")
            dismiss()
            popover.closed()
            log.notice("popover after dismiss: shows \(popover.shows(), privacy: .public)")
        }
        if focusToken == nil {
            focusToken = system.observeFocus { [weak self] event in self?.focusChanged(event) }
        }
        setRegular(true)
        system.activate()
        // The windows that show before the open, so that a window that
        // shows after it can be told apart when the anchor has none.
        let before = Set(system.windows().filter(\.isVisible).map(ObjectIdentifier.init))
        show()
        return Task { @MainActor in
            self.closePopoverBeforeBring()
            var brings = 0
            for _ in 0..<Self.maxLooks {
                guard let window = self.find(shownBefore: before) else {
                    await self.system.pause()
                    continue
                }
                self.watch(window)
                brings += 1
                // Once per open, before the first bring only, so that a
                // later bring never fights a drag of the person.
                // The window of the anchor gets its title and its title bar
                // again, in case SwiftUI set its own when it showed the
                // window again; a window found another way is not known to
                // be the Settings content, so only its place is set.
                if brings == 1 {
                    if window === self.anchored { dressSettingsWindow(window) }
                    self.placeUnderIcon(window)
                }
                self.log.notice(
                    "bring \(brings, privacy: .public) of window \(window.windowNumber, privacy: .public)")
                self.lastBringAt = self.system.clock()
                self.system.bring(window)
                // The state after one more pause, so that a slow activation
                // gets another bring, and a live test that fails shows which
                // part did not happen.
                await self.system.pause()
                let active = self.system.isActive()
                let key = window.isKeyWindow
                let visible = window.isVisible
                self.log.notice("after bring \(brings, privacy: .public): active \(active, privacy: .public)")
                self.log.notice("after bring \(brings, privacy: .public): key \(key, privacy: .public)")
                self.log.notice("after bring \(brings, privacy: .public): visible \(visible, privacy: .public)")
                if (active && key) || brings == Self.maxBrings { break }
            }
            guard brings == 0 else {
                await self.afterBrings(mine)
                return
            }
            // No window showed: SwiftUI did not open one. A newer open looks
            // on its own, and decides for itself.
            guard mine == self.generation else { return }
            self.log.notice("no Settings window after \(Self.maxLooks, privacy: .public) looks")
            self.inEffect = false
            self.endIfAlone(closing: nil)
            self.stopFocus()
        }
    }

    /// afterBrings logs the key state of the window and whether the popover
    /// shows at `checkTimes` after the open request, then keeps the focus
    /// lines until `watchTime` after the last bring. It only logs. Only the
    /// newest open stops the focus lines, so an older open does not end
    /// those of a newer one.
    private func afterBrings(_ mine: Int) async {
        let start = openedAt
        for check in Self.checkTimes {
            let left = start + check - system.clock()
            if left > 0 { await system.wait(left) }
            let key = watched?.isKeyWindow ?? false
            log.notice("key \(key, privacy: .public) at \(check, privacy: .public) s after the open")
            if let popover {
                log.notice("popover at \(check, privacy: .public) s: shows \(popover.shows(), privacy: .public)")
            }
        }
        while true {
            let left = lastBringAt + Self.watchTime - system.clock()
            guard left > 0 else { break }
            await system.wait(left)
        }
        guard mine == generation else { return }
        stopFocus()
    }

    /// focusChanged logs a change of the active app with its time since the
    /// open; the bundle ID of another app is private, only whether it is
    /// Flare is public. It only logs: a pull-back to Settings would fight a
    /// person who clicks another app, and no live log showed a need for it.
    private func focusChanged(_ event: FocusEvent) {
        let since = system.clock() - openedAt
        switch event {
        case .activated(let bundleID, let isFlare):
            let app = bundleID ?? "none"
            log.notice("app activated at +\(since, privacy: .public) s: \(app, privacy: .private)")
            log.notice("app activated at +\(since, privacy: .public) s: Flare \(isFlare, privacy: .public)")
        case .flareResigned:
            log.notice("Flare resigned active at +\(since, privacy: .public) s")
        }
    }

    /// closePopoverBeforeBring logs the popover's state one turn after the
    /// dismiss and, when its panel still shows, closes it with
    /// `PopoverControl.close` and logs the result. This close cannot fight
    /// the person: it runs once, before the window comes forward.
    private func closePopoverBeforeBring() {
        guard let popover else { return }
        let shows = popover.shows()
        log.notice("popover before the bring: \(popover.state(), privacy: .public)")
        guard shows else {
            log.notice("popover closed by the dismiss")
            return
        }
        popover.close()
        log.notice("popover closed by the panel close: shows \(popover.shows(), privacy: .public)")
    }

    /// stopFocus ends the focus lines of the open, so that no observer of
    /// the active app stays after the open is logged.
    private func stopFocus() {
        guard let focusToken else { return }
        system.stopObserving(focusToken)
        self.focusToken = nil
    }

    /// joined records the window that the anchor joined, or logs that the
    /// anchor left its window (nil). A window that joins gets its title and
    /// its title bar (`dressSettingsWindow`), and is put under the
    /// menu bar icon, also with no open (R795): that covers the first show,
    /// also from the "Settings…" item of the app menu, which never calls
    /// `open`. SwiftUI keeps the window after a close, so a later show from
    /// that item, with no join and no open, keeps the window's old place.
    /// While an open is in effect, SwiftUI may
    /// move the Settings content to a new window after the open found the
    /// old one; the close of the new window then ends the open, so the
    /// watch follows the anchor. A join with no open changes neither the
    /// activation, nor the window order, nor the watch, so it never shows
    /// Settings (R193); the placement shows nothing.
    func joined(_ window: NSWindow?) {
        guard let window else {
            log.notice("anchor left its window")
            return
        }
        log.notice("anchor joined window \(window.windowNumber, privacy: .public)")
        anchored = window
        dressSettingsWindow(window)
        placeUnderIcon(window)
        if inEffect {
            watch(window)
        }
    }

    /// placeUnderIcon moves `window` so that its top-left corner is under the
    /// menu bar icon, when `place` gives a point. The log holds no user data.
    private func placeUnderIcon(_ window: NSWindow) {
        guard let point = place?(window.frame.width) else {
            log.notice("no place under the icon")
            return
        }
        window.setFrameTopLeftPoint(point)
        log.notice("placed under the icon")
    }

    /// holdWelcome makes Flare a regular app while the welcome window shows,
    /// activates it, and brings `window` to the front (R775). The welcome
    /// opens by itself at launch (`defaultLaunchBehavior`), not from a press,
    /// so its view calls this when it first joins its window. The brings
    /// start one turn of the main actor later, so that SwiftUI's own show of
    /// the window comes first and does not put it back behind the active app
    /// (R748). They stop when Flare is active and the window key, after
    /// `maxBrings`, or when the welcome has ended. The close of the window
    /// ends the hold (`endWelcome`). It gives back the task of the brings, so
    /// that a test can wait for it.
    @discardableResult
    public func holdWelcome(_ window: NSWindow) -> Task<Void, Never> {
        log.notice("welcome joined window \(window.windowNumber, privacy: .public)")
        if let welcomeObserver {
            NotificationCenter.default.removeObserver(welcomeObserver)
        }
        welcome = window
        // AppKit posts willClose on the main thread, and the observer has no
        // queue, so the policy changes before the close goes on.
        welcomeObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.willCloseNotification, object: window, queue: nil
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.endWelcome() }
        }
        setRegular(true)
        system.activate()
        return Task { @MainActor [weak self, weak window] in
            guard let self else { return }
            for brings in 1...Self.maxBrings {
                guard let window, window === self.welcome else { return }
                self.log.notice(
                    "welcome bring \(brings, privacy: .public) of window \(window.windowNumber, privacy: .public)")
                self.system.bring(window)
                await self.system.pause()
                let active = self.system.isActive()
                let key = window.isKeyWindow
                self.log.notice("after welcome bring \(brings, privacy: .public): active \(active, privacy: .public)")
                self.log.notice("after welcome bring \(brings, privacy: .public): key \(key, privacy: .public)")
                if active && key { return }
            }
        }
    }

    /// endWelcome ends the hold of the welcome window. Its close calls it,
    /// and "Open Flare" calls it through `endWelcome(thenOpen:)` before it
    /// closes the window. A second call does nothing. Flare becomes an accessory app again
    /// only when no other window of Flare shows; while an open of Settings
    /// is in effect, the close of Settings decides, so the Dock icon never
    /// goes from under a Settings window that SwiftUI has not shown yet.
    public func endWelcome() {
        guard let welcomeObserver else { return }
        NotificationCenter.default.removeObserver(welcomeObserver)
        self.welcomeObserver = nil
        let window = welcome
        welcome = nil
        log.notice("welcome ends")
        guard !inEffect else {
            log.notice("welcome ends while a Settings open is in effect")
            return
        }
        endIfAlone(closing: window)
    }

    /// endWelcome(thenOpen:) is the end of "Open Flare": it ends the hold
    /// now, and calls `open` (the popover's open) one pause later. The
    /// policy must change before the popover opens, because the popover
    /// closes when Flare stops being the active app, and a deactivation that
    /// the change to accessory causes can come after a click in the same
    /// turn; nothing says either whether SwiftUI's close of the window posts
    /// willClose at once. The caller closes the window right after this
    /// call. It gives back the task of the open, so that a test can wait for
    /// it.
    @discardableResult
    public func endWelcome(thenOpen open: @escaping @MainActor () -> Void) -> Task<Void, Never> {
        endWelcome()
        return Task { @MainActor [weak self] in
            guard let self else { return }
            await self.system.pause()
            // Whether Flare was still the active app before the open, a hint
            // for the live check of "Open Flare" (`docs/QA.md` section 4az,
            // step 8); the popover's keys in that step are the proof.
            self.log.notice("popover opens after the welcome: active \(self.system.isActive(), privacy: .public)")
            open()
        }
    }

    /// holdPanelWindow makes Flare a regular app while the window of "Keep
    /// open in a window" shows, activates it, and brings `window` to the
    /// front, as `holdWelcome` does for the welcome (R775): Flare has no Dock
    /// icon otherwise, so macOS can leave the window behind the active app,
    /// and the person could not reach it from the Dock or Command-Tab. The
    /// caller puts the content into the window first. The brings start one
    /// turn of the main actor later, as the welcome's do, and stop when Flare
    /// is active and the window key, after `maxBrings`, or when the hold has
    /// ended. The close of the window ends the hold (`endPanelWindow`). A
    /// second call while the window is held brings it again with a loop of
    /// its own, and the loop of the first call stops before its next bring,
    /// so the brings of one window never add up past `maxBrings`. It gives
    /// back the task of the brings, so that a test can wait for it.
    @discardableResult
    public func holdPanelWindow(_ window: NSWindow) -> Task<Void, Never> {
        panelWindowHolds += 1
        let mine = panelWindowHolds
        log.notice("panel window held: window \(window.windowNumber, privacy: .public)")
        if let panelWindowObserver {
            NotificationCenter.default.removeObserver(panelWindowObserver)
        }
        panelWindow = window
        // AppKit posts willClose on the main thread, and the observer has no
        // queue, so the policy changes before the close goes on.
        panelWindowObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.willCloseNotification, object: window, queue: nil
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.endPanelWindow() }
        }
        setRegular(true)
        system.activate()
        return Task { @MainActor [weak self, weak window] in
            guard let self else { return }
            for brings in 1...Self.maxBrings {
                guard let window, window === self.panelWindow, mine == self.panelWindowHolds else { return }
                self.log.notice(
                    "panel window bring \(brings, privacy: .public) of window \(window.windowNumber, privacy: .public)")
                self.system.bring(window)
                await self.system.pause()
                let active = self.system.isActive()
                let key = window.isKeyWindow
                self.log.notice("after panel window bring \(brings, privacy: .public): active \(active, privacy: .public)")
                self.log.notice("after panel window bring \(brings, privacy: .public): key \(key, privacy: .public)")
                if active && key { return }
            }
        }
    }

    /// endPanelWindow ends the hold of the window of "Keep open in a window".
    /// Its close and `endPanelWindow(thenOpen:)` call it. A second call does
    /// nothing. Flare becomes an
    /// accessory app again only when no other window of Flare shows; while
    /// an open of Settings is in effect, the close of Settings decides, as
    /// for the welcome (`endWelcome`).
    private func endPanelWindow() {
        guard let panelWindowObserver else { return }
        NotificationCenter.default.removeObserver(panelWindowObserver)
        self.panelWindowObserver = nil
        let window = panelWindow
        panelWindow = nil
        log.notice("panel window ends")
        guard !inEffect else {
            log.notice("panel window ends while a Settings open is in effect")
            return
        }
        endIfAlone(closing: window)
    }

    /// endPanelWindow(thenOpen:) is the end of "Back to the menu bar": it
    /// ends the hold now, and calls `open` (the open of the panel) one pause
    /// later, as `endWelcome(thenOpen:)` does for "Open Flare". The policy
    /// must change before the panel opens, because the panel closes when
    /// Flare stops being the active app, and a deactivation that the change
    /// to accessory causes can come after the open in the same turn. The
    /// caller closes the window right after this call; the window is left
    /// out of the windows that keep the Dock icon, because it is the one that
    /// closes. With a Settings window open, Flare stays a regular app and the
    /// open still runs. It gives back the task of the open, so that a test
    /// can wait for it.
    @discardableResult
    public func endPanelWindow(thenOpen open: @escaping @MainActor () -> Void) -> Task<Void, Never> {
        endPanelWindow()
        return Task { @MainActor [weak self] in
            guard let self else { return }
            await self.system.pause()
            // Whether Flare was still the active app before the open, a hint
            // for the owner's live check of "Back to the menu bar".
            self.log.notice("panel opens after the window: active \(self.system.isActive(), privacy: .public)")
            open()
        }
    }

    /// find gives the Settings window when it shows. First the window of the
    /// anchor, the one sure mark: the anchor is Flare's own view in the
    /// Settings content. Else the window that an earlier open found. Each of
    /// them only when it shows, so an old, closed window is never brought
    /// back; a later look tries again. Else, when the anchor never joined,
    /// the one window that showed after this open: a visible window at the
    /// normal level that is not a panel (the popover, an open panel, an
    /// alert), not the welcome window and not the window of "Keep open in a
    /// window". The welcome window is left out by its identity once
    /// `holdWelcome` holds it (R775), the one sure mark, and the window of
    /// "Keep open in a window" by its identity while `holdPanelWindow` holds
    /// it; that window always shows through the hold.
    /// Before that, the check by identifier works if SwiftUI gives that
    /// window an identifier that starts with its scene id "welcome", which
    /// no document promises; the welcome shows only at launch, so it is
    /// rarely new at an open anyway. When more than one
    /// showed, it gives none rather than bring the wrong window forward. It
    /// never looks for a private SwiftUI identifier of the Settings window
    /// or for its title, which SwiftUI and a language can change.
    private func find(shownBefore before: Set<ObjectIdentifier>) -> NSWindow? {
        if let anchored, anchored.isVisible {
            log.notice("window found by the anchor")
            return anchored
        }
        if let watched, watched.isVisible {
            log.notice("window found as the one an earlier open found")
            return watched
        }
        let new = system.windows().filter {
            isFlareWindow($0) && !($0.identifier?.rawValue.hasPrefix("welcome") ?? false)
                && $0 !== welcome && $0 !== panelWindow && !before.contains(ObjectIdentifier($0))
        }
        if new.count == 1 {
            log.notice("window found as the one new window")
            return new[0]
        }
        return nil
    }

    /// isFlareWindow says whether `window` is a window of Flare that a person
    /// sees and works in: visible, at the normal level, not a panel and not
    /// a sheet. A sheet ends with `endSheet`, which posts no willClose, so a
    /// sheet counted here would keep the Dock icon after it.
    private func isFlareWindow(_ window: NSWindow) -> Bool {
        window.isVisible && window.level == .normal && !(window is NSPanel) && !window.isSheet
            && window.sheetParent == nil
    }

    /// watch makes the close of `window` end the open. AppKit posts
    /// willClose on the main thread, and the observer has no queue, so it
    /// runs at once on that thread.
    private func watch(_ window: NSWindow) {
        guard window !== watched else { return }
        if let closeObserver {
            NotificationCenter.default.removeObserver(closeObserver)
        }
        watched = window
        closeObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.willCloseNotification, object: window, queue: nil
        ) { [weak self, weak window] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.log.notice("Settings window closes")
                self.inEffect = false
                self.endIfAlone(closing: window)
            }
        }
    }

    /// endIfAlone makes Flare an accessory app again when no other window
    /// of Flare shows; `closing` is left out, because it still shows while
    /// its willClose runs. A held welcome window, and a held window of "Keep
    /// open in a window", counts also when it is minimized, which makes it
    /// not visible: the person must reach it from the Dock, and its close
    /// ends the hold (R775). Otherwise Flare stays a regular app, so that the
    /// other window keeps its Dock icon and stays reachable, and the close of
    /// any window checks again; the close of the last one takes the Dock
    /// icon away.
    private func endIfAlone(closing: NSWindow?) {
        let others = system.windows().filter {
            $0 !== closing && (isFlareWindow($0) || $0 === welcome || $0 === panelWindow)
        }
        guard others.isEmpty else {
            log.notice("stays regular while \(others.count, privacy: .public) other windows show")
            guard othersObserver == nil else { return }
            othersObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.willCloseNotification, object: nil, queue: nil
            ) { [weak self] note in
                let window = note.object as? NSWindow
                MainActor.assumeIsolated {
                    guard let self, !self.inEffect else { return }
                    self.endIfAlone(closing: window)
                }
            }
            return
        }
        if let othersObserver {
            NotificationCenter.default.removeObserver(othersObserver)
            self.othersObserver = nil
        }
        if regularNow {
            setRegular(false)
        }
    }

    private func setRegular(_ regular: Bool) {
        regularNow = regular
        let taken = system.setRegular(regular)
        let policy = regular ? "regular" : "accessory"
        log.notice("activation policy \(policy, privacy: .public), taken \(taken, privacy: .public)")
    }
}

/// AppKitSettingsSystem is the real `SettingsFrontSystem`.
public struct AppKitSettingsSystem: SettingsFrontSystem {
    public init() {}

    /// setRegular sets the activation policy of the app. A regular app has a
    /// Dock icon from the bundle (`CFBundleIconFile`), so no icon is set here.
    public func setRegular(_ regular: Bool) -> Bool {
        NSApp.setActivationPolicy(regular ? .regular : .accessory)
    }

    /// activate uses the older call, which activates "regardless" (its SDK
    /// words), where the plain `activate()` can be refused; the SDK marks it
    /// as deprecated only in a future release, so it gives no warning yet
    /// (R748).
    public func activate() {
        NSApp.activate(ignoringOtherApps: true)
    }

    /// isActive reads the app's state, for the check after a bring.
    public func isActive() -> Bool { NSApp.isActive }

    /// windows are all the app's windows, because the anchor may never join
    /// and the Settings window must then be found among them.
    public func windows() -> [NSWindow] { NSApp.windows }

    /// bring activates the app again and puts the window in front. The
    /// person asked for the window, so Flare may take the front.
    /// orderFrontRegardless puts the window in front also when macOS refuses
    /// the activation. The window keeps its normal level, so it does not
    /// float above other apps later.
    public func bring(_ window: NSWindow) {
        NSApp.activate(ignoringOtherApps: true)
        window.makeKeyAndOrderFront(nil)
        window.orderFrontRegardless()
    }

    /// pause waits 50 ms between two looks: long enough for SwiftUI to show
    /// a window, short enough that the person sees no wait.
    public func pause() async {
        try? await Task.sleep(for: .milliseconds(50))
    }

    /// clock is the system uptime, which a change of the wall clock does
    /// not move.
    public func clock() -> TimeInterval { ProcessInfo.processInfo.systemUptime }

    /// wait sleeps for real; only the app uses it.
    public func wait(_ seconds: TimeInterval) async {
        try? await Task.sleep(for: .seconds(seconds))
    }

    /// observeFocus watches Flare's own resign (`NotificationCenter.default`)
    /// and every app activation (`NSWorkspace.shared.notificationCenter`,
    /// whose note names the app). The queue `.main` runs the handler on the
    /// main thread.
    public func observeFocus(_ handler: @escaping @MainActor (FocusEvent) -> Void) -> AnyObject {
        let resign = NotificationCenter.default.addObserver(
            forName: NSApplication.didResignActiveNotification, object: nil, queue: .main
        ) { _ in
            MainActor.assumeIsolated { handler(.flareResigned) }
        }
        let flare = ProcessInfo.processInfo.processIdentifier
        let activate = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.didActivateApplicationNotification, object: nil, queue: .main
        ) { note in
            let app = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication
            let bundleID = app?.bundleIdentifier
            let isFlare = app?.processIdentifier == flare
            MainActor.assumeIsolated { handler(.activated(bundleID: bundleID, isFlare: isFlare)) }
        }
        return FocusTokens(resign: resign, activate: activate)
    }

    /// stopObserving removes both observers that `observeFocus` added, so
    /// that no handler runs after the open's focus lines end.
    public func stopObserving(_ token: AnyObject) {
        guard let tokens = token as? FocusTokens else { return }
        NotificationCenter.default.removeObserver(tokens.resign)
        NSWorkspace.shared.notificationCenter.removeObserver(tokens.activate)
    }

    /// FocusTokens holds the two observer tokens of `observeFocus`.
    private final class FocusTokens {
        let resign: any NSObjectProtocol
        let activate: any NSObjectProtocol
        init(resign: any NSObjectProtocol, activate: any NSObjectProtocol) {
            self.resign = resign
            self.activate = activate
        }
    }
}

/// settingsWindowTitle is the title of the Settings window: the words of
/// the prototype's title bar, and the words that macOS gives the Settings
/// window of an app with this name.
public let settingsWindowTitle = "Flare Settings"

/// dressSettingsWindow gives the Settings window its title and a title bar
/// on the ground of the tab strip (`ink0`), with no line under it, so the
/// title bar and the strip read as one band with one hairline, the one under
/// the strip. This differs from the prototype, whose `.titlebar` has a
/// hairline of its own between it and `.win-tabs` (R832). The title is set
/// here, so it does not depend on what the scene gives a window with no tab
/// view.
///
/// It uses public AppKit calls only, as the window of "Keep open in a
/// window" does (`PanelWindowController`): a transparent title bar shows the
/// window's ground, and that ground is a dynamic color (a `Theme` pair),
/// which AppKit resolves under the window's appearance each time it draws.
/// The window takes the appearance of the app (`NSApp.appearance`, the
/// setting "Appearance"), so the band follows a change while it shows. The
/// content covers the rest of the ground, so only the title bar shows it.
/// None of this changes what `SettingsFront` reads of a window (visible, the
/// level, a panel, a sheet), so the window is found as before (R765).
@MainActor
func dressSettingsWindow(_ window: NSWindow) {
    window.title = settingsWindowTitle
    window.titlebarAppearsTransparent = true
    window.backgroundColor = NSColor(Theme.ink0)
    window.titlebarSeparatorStyle = .none
}

/// SettingsFrontAnchor is an empty view in the Settings content that tells
/// `front` each time it joins or leaves a window. `onAppear` is not used,
/// because it can run before the view has a window.
struct SettingsFrontAnchor: NSViewRepresentable {
    let front: SettingsFront

    func makeNSView(context: Context) -> AnchorView { AnchorView(front: front) }
    func updateNSView(_ view: AnchorView, context: Context) {}

    /// AnchorView passes its window to the front when it joins one.
    final class AnchorView: NSView {
        private let front: SettingsFront

        init(front: SettingsFront) {
            self.front = front
            super.init(frame: .zero)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { nil }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            front.joined(window)
        }
    }
}
