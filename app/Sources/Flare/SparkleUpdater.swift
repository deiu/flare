import AppKit
import FlareKit
import Sparkle

/// SparkleUpdater is the one driver of the update model in a release build
/// (release design, section 5, and R678). It lives in the `Flare` target, so
/// FlareKit and its tests never link Sparkle; FlareKit sees it only as an
/// `UpdateDriving`.
///
/// Sparkle calls its delegates on the main thread, but its protocols carry
/// no actor, so the conformances below are `@preconcurrency`: Swift then
/// checks the main thread at run time in place of a compile-time proof.
@MainActor
final class SparkleUpdater: NSObject, UpdateDriving {
    /// The model that shows the popover line. It is weak because the model
    /// owns this driver; FlareApp sets it right after it makes the model.
    weak var model: UpdateModel?

    // Optional only because the controller needs `self` as its delegate, and
    // `self` exists only after `super.init()`. It is set in the initializer
    // and never cleared.
    private var controller: SPUStandardUpdaterController?
    // The observation of `canCheckForUpdates`, kept as long as the driver.
    private var canCheckObservation: NSKeyValueObservation?

    /// init gives nil unless the bundle has the update keys that only a
    /// release build writes (R677), so a local build makes no updater, sends
    /// no request and shows no update line or control.
    init?(info: [String: Any]?) {
        guard UpdateKeys.enabled(info) else { return nil }
        super.init()
        // The updater starts after the observation is in place, so no
        // change of `canCheckForUpdates` is missed.
        let controller = SPUStandardUpdaterController(
            startingUpdater: false, updaterDelegate: self, userDriverDelegate: self)
        self.controller = controller
        // Sparkle sets the property on the main thread, but the KVO handler
        // is not isolated, so the call goes through a main actor task. The
        // hop must stay: `model` is still nil during this initializer, and
        // the task runs only after FlareApp has set it, so the first change
        // reaches the model. A direct call from the handler would lose that
        // change with no error.
        canCheckObservation = controller.updater.observe(\.canCheckForUpdates, options: [.new]) {
            [weak self] _, _ in
            Task { @MainActor in self?.model?.canCheckChanged() }
        }
        controller.startUpdater()
    }

    var automaticallyChecks: Bool {
        get { controller?.updater.automaticallyChecksForUpdates ?? false }
        set { controller?.updater.automaticallyChecksForUpdates = newValue }
    }

    var canCheck: Bool { controller?.updater.canCheckForUpdates ?? false }

    /// checkForUpdates opens Sparkle's window. Flare is an accessory app
    /// (LSUIElement) that is not active while the person works elsewhere, so
    /// it activates first; else the window could open behind other apps.
    /// For an update that a scheduled check held back, the same call brings
    /// that update's window into focus (gentle reminders).
    func checkForUpdates() {
        NSApp.activate()
        controller?.checkForUpdates(nil)
    }
}

extension SparkleUpdater: @preconcurrency SPUUpdaterDelegate {
    /// allowedSystemProfileKeys gives an empty list, so even when the
    /// profile is switched on in the user defaults, Sparkle filters out every
    /// key and the check sends nothing about the Mac (spec 2 and 5). The
    /// bundle also has `SUEnableSystemProfiling` false (R677).
    func allowedSystemProfileKeys(for updater: SPUUpdater) -> [String]? {
        []
    }
}

extension SparkleUpdater: @preconcurrency SPUStandardUserDriverDelegate {
    /// Flare has no Dock icon and no main window, so a scheduled check must
    /// not open a window on its own (spec 5): it uses gentle reminders.
    var supportsGentleScheduledUpdateReminders: Bool { true }

    /// Flare shows every scheduled update itself, as the popover line.
    /// Sparkle does not ask this for a check that the person started; it
    /// shows its window for those at once.
    func standardUserDriverShouldHandleShowingScheduledUpdate(
        _ update: SUAppcastItem, andInImmediateFocus immediateFocus: Bool
    ) -> Bool {
        false
    }

    /// When Sparkle does not show the update, the popover line does. When
    /// Sparkle shows it (a check the person started), its window is already
    /// up and the line would only repeat it.
    func standardUserDriverWillHandleShowingUpdate(
        _ handleShowingUpdate: Bool, forUpdate update: SUAppcastItem, state: SPUUserUpdateState
    ) {
        guard !handleShowingUpdate else { return }
        model?.found(version: update.displayVersionString)
    }

    /// The session ends when the person installs, skips or dismisses the
    /// update, or when an error ends it, so the line goes then.
    func standardUserDriverWillFinishUpdateSession() {
        model?.sessionEnded()
    }
}
