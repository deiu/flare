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
    /// The model that shows the "Update" pill of the panel. It is weak
    /// because the model owns this driver; FlareApp sets it right after it
    /// makes the model.
    weak var model: UpdateModel?

    // Optional only because the controller needs `self` as its delegate, and
    // `self` exists only after `super.init()`. It is set in the initializer
    // and never cleared.
    private var controller: SPUStandardUpdaterController?
    // The observation of `canCheckForUpdates`, kept as long as the driver.
    private var canCheckObservation: NSKeyValueObservation?
    // True from the start of a probe until its cycle ends. Sparkle calls the
    // same delegate methods for a check that the person starts, and that
    // check shows Sparkle's window and must post nothing (spec Part 1,
    // point 2). A probe starts only when no session is open, and the person
    // cannot start a check while the probe runs, so the flag names the
    // session that is open.
    private var probing = false
    // A probe asked for while a session was open. The end of a session that
    // the person started asks for one at once, but Sparkle tells the end of
    // the window (`standardUserDriverWillFinishUpdateSession`) before it
    // ends the session, so the probe must wait for the end of the cycle.
    private var probeAfterSession = false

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
        // The app's hourly probe replaces Sparkle's own schedule (R791). The
        // probe switch takes Sparkle's old value before Sparkle's is set to
        // false, and Sparkle's is set before the start, so the start
        // schedules no check. It is set at every start, because an older
        // build may have turned it on again.
        _ = UpdateProbeSwitch.isOn(in: .standard)
        controller.updater.automaticallyChecksForUpdates = false
        controller.startUpdater()
    }

    var automaticallyChecks: Bool {
        get { UpdateProbeSwitch.isOn(in: .standard) }
        set { UpdateProbeSwitch.set(newValue, in: .standard) }
    }

    var canCheck: Bool { controller?.updater.canCheckForUpdates ?? false }

    /// checkForUpdates opens Sparkle's window. Flare is an accessory app
    /// (LSUIElement) that is not active while the person works elsewhere, so
    /// it activates first; else the window could open behind other apps.
    /// The check reads the appcast again, so it offers the newest version.
    /// Sparkle refuses it while a probe reads the appcast, which takes a
    /// moment.
    func checkForUpdates() {
        NSApp.activate()
        controller?.checkForUpdates(nil)
    }

    /// probe reads the appcast and shows no window. It never runs while a
    /// session is open: `sessionInProgress` and not `canCheckForUpdates`,
    /// because the second is true again while the update window shows. A
    /// probe asked for then runs when that session ends.
    func probe() {
        guard let updater = controller?.updater else { return }
        guard !updater.sessionInProgress else {
            probeAfterSession = true
            return
        }
        probing = true
        updater.checkForUpdateInformation()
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

    /// A probe that finds a version shows the line and posts its
    /// notification. A check that the person started shows the version in
    /// Sparkle's window, so it only records it as announced, and the probe
    /// at the end of that session posts nothing. Sparkle does not find a
    /// version that the person skipped.
    func updater(_ updater: SPUUpdater, didFindValidUpdate item: SUAppcastItem) {
        if probing {
            model?.found(version: item.displayVersionString)
        } else {
            model?.seen(version: item.displayVersionString)
        }
    }

    /// A probe that finds no version clears the line. A probe that fails,
    /// for example with no network, calls neither method, so the line stays.
    func updaterDidNotFindUpdate(_ updater: SPUUpdater) {
        guard probing else { return }
        model?.noneFound()
    }

    /// The end of every cycle, a probe or a check that the person started.
    /// A probe that waited for the session runs now, one main actor turn
    /// later, so it starts after Sparkle has finished with this cycle. It
    /// runs only when one was asked for, because this method also ends each
    /// probe, and a probe from here each time would never stop.
    func updater(_ updater: SPUUpdater, didFinishUpdateCycleFor updateCheck: SPUUpdateCheck, error: (any Error)?) {
        probing = false
        guard probeAfterSession else { return }
        probeAfterSession = false
        Task { @MainActor [weak self] in self?.probe() }
    }
}

// Sparkle schedules no check (R791), so the gentle reminders of R678 have
// nothing to hold back, and every window comes from a check that the person
// started.
extension SparkleUpdater: @preconcurrency SPUStandardUserDriverDelegate {
    /// The session ends when the person installs, skips or dismisses the
    /// update, or when an error ends it. The model then asks for a probe,
    /// which says whether the line stays.
    func standardUserDriverWillFinishUpdateSession() {
        model?.sessionEnded()
    }
}
