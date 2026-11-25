import Combine
import Foundation

// The update side of the app that FlareKit owns (release plan Task 2, R678).
// Sparkle itself lives in the `Flare` target only, behind `UpdateDriving`,
// so FlareKit and its tests never link it. A local build has no update keys
// and so no driver: it shows no line and no controls (R677).

/// UpdateKeys says whether a build is a release build that checks for
/// updates.
public enum UpdateKeys {
    /// enabled is true only when the feed address is an https URL with a
    /// host and the public key is not empty, the two keys that only a
    /// release build writes into the bundle. One alone, or an http feed,
    /// could send the check to a place that the key does not vouch for, so
    /// it counts as off.
    public static func enabled(_ info: [String: Any]?) -> Bool {
        guard let feed = info?["SUFeedURL"] as? String,
            let url = URL(string: feed), url.scheme?.lowercased() == "https",
            let host = url.host, !host.isEmpty,
            let key = info?["SUPublicEDKey"] as? String,
            !key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        else { return false }
        return true
    }
}

/// UpdateDriving is what the model needs from the updater. The model cannot
/// observe the driver, so the driver must call `UpdateModel.found(version:)`
/// when a probe finds a version, `noneFound()` when a probe finds none,
/// `sessionEnded()` when the update window closes, and `canCheckChanged()`
/// whenever `canCheck` changes; without the last one the About button keeps
/// a stale enabled state.
@MainActor
public protocol UpdateDriving: AnyObject {
    /// Whether the app's hourly probe runs (R791). The updater's own
    /// schedule is always off.
    var automaticallyChecks: Bool { get set }
    /// False while a check or an update is already in progress.
    var canCheck: Bool { get }
    /// Starts a check that shows the updater's own window.
    func checkForUpdates()
    /// Reads the appcast and shows nothing. It does nothing while a session
    /// that the person started is open, so it never holds an update open.
    func probe()
}

/// UpdateProbeSwitch keeps the switch "Check for updates automatically",
/// which turns the app's hourly probe on and off (R791).
public enum UpdateProbeSwitch {
    /// The defaults key of the switch.
    public static let key = "updateProbeOn"
    /// The defaults key where Sparkle kept its own switch.
    static let sparkleKey = "SUEnableAutomaticChecks"

    /// isOn reads the switch. The first read of this build copies the value
    /// that Sparkle held, so the switch keeps what the person chose. It
    /// reads Sparkle's defaults key, not Sparkle's getter: with no value
    /// there, the getter reads the bundle, whose key is now false, and a
    /// person who never touched the switch would lose the checks. No value
    /// at all is on, as the old bundle said.
    public static func isOn(in defaults: UserDefaults) -> Bool {
        if let on = defaults.object(forKey: key) as? Bool { return on }
        let on = defaults.object(forKey: sparkleKey) as? Bool ?? true
        defaults.set(on, forKey: key)
        return on
    }

    /// set keeps a new value of the switch.
    public static func set(_ on: Bool, in defaults: UserDefaults) {
        defaults.set(on, forKey: key)
    }
}

/// UpdateWords are the words of the update line and the About controls
/// (spec 5).
public enum UpdateWords {
    public static func ready(_ version: String) -> String { "Flare \(version) is available." }
    public static let update = "Update"
    public static let checkNow = "Check for updates"
    public static let automatic = "Check for updates automatically"
}

/// UpdateModel holds the state that the popover and the About tab show.
@MainActor
public final class UpdateModel: ObservableObject {
    private let driver: (any UpdateDriving)?
    private let announcer: UpdateAnnouncer?

    /// The version that the last probe found, or nil.
    @Published public private(set) var ready: String?

    /// init makes the model. With no announcer a found version shows only
    /// the line.
    public init(driver: (any UpdateDriving)?, announcer: UpdateAnnouncer? = nil) {
        self.driver = driver
        self.announcer = announcer
    }

    /// Whether this build checks for updates at all.
    public var isOn: Bool { driver != nil }

    /// Whether the About button may start a check now.
    public var canCheck: Bool { driver?.canCheck ?? false }

    /// found is called by the updater when a probe finds a version. It
    /// shows the line and posts the notification of that version, once
    /// (spec Part 1, point 2). With no driver nothing shows, whatever calls
    /// it.
    public func found(version: String) {
        guard driver != nil else { return }
        ready = version
        Task { [announcer] in await announcer?.announce(version) }
    }

    /// seen is called by the updater when a check that the person started
    /// finds a version. Sparkle's window shows it, so it counts as
    /// announced, and the probe at the end of that session posts nothing.
    /// The line does not change here: only a probe sets it.
    public func seen(version: String) {
        guard driver != nil else { return }
        announcer?.seen(version)
    }

    /// noneFound is called by the updater when a probe finds no version:
    /// the person installed or skipped it, so the line goes, and so does the
    /// notification, which stays on screen until it is removed (R790, R791).
    public func noneFound() {
        ready = nil
        announcer?.clear()
    }

    /// sessionEnded is called when the update window closes. The person
    /// installed, skipped or only closed it, and only a new probe can say
    /// which, so the line stays until that probe answers.
    public func sessionEnded() {
        driver?.probe()
    }

    /// update starts a check that the person starts. It reads the appcast
    /// again, so it offers the newest version, also after two releases.
    public func update() { driver?.checkForUpdates() }

    /// probeNow asks the driver for one probe. The loop calls it only while
    /// the switch is on.
    public func probeNow() { driver?.probe() }

    /// canCheckChanged is called by the driver when `canCheck` changes, so
    /// the About button follows it.
    public func canCheckChanged() { objectWillChange.send() }

    /// checkNow is the About button. The notice goes before the call, as an
    /// ObservableObject expects.
    public func checkNow() {
        objectWillChange.send()
        driver?.checkForUpdates()
    }

    /// The switch "Check for updates automatically", which turns the hourly
    /// probe on and off (R791).
    public var automaticallyChecks: Bool {
        get { driver?.automaticallyChecks ?? false }
        set {
            objectWillChange.send()
            driver?.automaticallyChecks = newValue
        }
    }
}
