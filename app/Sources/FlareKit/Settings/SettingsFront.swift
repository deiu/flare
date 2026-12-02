import AppKit
import SwiftUI
import os

// Flare has no Dock icon (LSUIElement), and macOS refuses to bring the window
// of an accessory app forward (R748, the owner's live test of 2026-11-24).
// So Flare becomes a regular app, with a Dock icon, while the welcome window
// of the first launch shows (R775) and while the window of "Keep open in a
// window" shows (O8): each is a normal window that a person must reach from
// the Dock and Command-Tab. This front owns the activation policy for both,
// so the close of one never takes the Dock icon from the other. It began as
// the front of the Settings window (R765), which left with ruling R838:
// Settings shows in the pane of the panel now, and needs no window.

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
    /// Waits a short time between two brings of a window.
    func pause() async
}

/// SettingsFront holds the welcome window (`holdWelcome`, R775) and the
/// window of "Keep open in a window" (`holdPanelWindow`): Flare is a regular
/// app while each shows, and its close ends that once no other window of
/// Flare shows, so a Dock icon never stays after the last of them. One front
/// owns the policy of every window, so they never disagree about the Dock
/// icon.
@MainActor
public final class SettingsFront {
    /// How many times a hold brings its window forward when Flare is still
    /// not active or the window not key after a bring. The owner's live log
    /// showed one bring enough; the others cover a slow activation.
    nonisolated static let maxBrings = 4

    /// The welcome window while `holdWelcome` holds it, and the observer of
    /// its close.
    private weak var welcome: NSWindow?
    private var welcomeObserver: (any NSObjectProtocol)?
    /// The window of "Keep open in a window" while `holdPanelWindow` holds
    /// it, and the observer of its close. The window lives as long as the
    /// app, so its end drops it here; a window kept after its close would
    /// keep the Dock icon for good.
    private weak var panelWindow: NSWindow?
    private var panelWindowObserver: (any NSObjectProtocol)?
    /// Counts the holds of the window of "Keep open in a window", so that
    /// only the loop of the newest hold brings the window. Each show of the
    /// window holds it again, and an older loop that still runs could pull
    /// the window forward after the person clicked another app.
    private var panelWindowHolds = 0
    /// The observer of every window close, while Flare stays a regular app
    /// for another window of Flare.
    private var othersObserver: (any NSObjectProtocol)?
    /// True while this front has made Flare a regular app.
    private var regularNow = false
    private let system: any SettingsFrontSystem
    /// The lines of each step, for the owner's live checks (`docs/QA.md`
    /// sections 4az and 4bt): each hold, each bring and the state after it,
    /// and the policy. They are at the level notice, because macOS keeps
    /// info and debug lines only in memory, and `log show` would miss them
    /// later. They hold numbers and flags only, and no path or user data.
    /// The policy lines of every window come from one `setRegular`, so one
    /// `log show` holds the whole story of the Dock icon.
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
    /// closes the window. A second call does nothing. Flare becomes an
    /// accessory app again only when no other window of Flare shows.
    public func endWelcome() {
        guard let welcomeObserver else { return }
        NotificationCenter.default.removeObserver(welcomeObserver)
        self.welcomeObserver = nil
        let window = welcome
        welcome = nil
        log.notice("welcome ends")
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
    /// nothing. Flare becomes an accessory app again only when no other
    /// window of Flare shows, as for the welcome (`endWelcome`).
    private func endPanelWindow() {
        guard let panelWindowObserver else { return }
        NotificationCenter.default.removeObserver(panelWindowObserver)
        self.panelWindowObserver = nil
        let window = panelWindow
        panelWindow = nil
        log.notice("panel window ends")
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
    /// closes. With another window of Flare open, Flare stays a regular app
    /// and the open still runs. It gives back the task of the open, so that a test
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

    /// isFlareWindow says whether `window` is a window of Flare that a person
    /// sees and works in: visible, at the normal level, not a panel and not
    /// a sheet. A sheet ends with `endSheet`, which posts no willClose, so a
    /// sheet counted here would keep the Dock icon after it.
    private func isFlareWindow(_ window: NSWindow) -> Bool {
        window.isVisible && window.level == .normal && !(window is NSPanel) && !window.isSheet
            && window.sheetParent == nil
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
                    self?.endIfAlone(closing: window)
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

    /// windows are all the app's windows, because a close checks whether
    /// another window of Flare still shows (`endIfAlone`).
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

    /// pause waits 50 ms between two brings: long enough for macOS to take
    /// the activation, short enough that the person sees no wait.
    public func pause() async {
        try? await Task.sleep(for: .milliseconds(50))
    }
}
