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
/// when a scheduled check finds a version, `sessionEnded()` when the update
/// window closes, and `canCheckChanged()` whenever `canCheck` changes;
/// without the last one the About button keeps a stale enabled state.
@MainActor
public protocol UpdateDriving: AnyObject {
    /// Whether a scheduled check runs by itself.
    var automaticallyChecks: Bool { get set }
    /// False while a check or an update is already in progress.
    var canCheck: Bool { get }
    /// Starts a check that shows the updater's own window.
    func checkForUpdates()
}

/// UpdateWords are the words of the update line and the About controls
/// (spec 5).
public enum UpdateWords {
    public static func ready(_ version: String) -> String { "Flare \(version) is ready." }
    public static let update = "Update…"
    public static let checkNow = "Check for updates"
    public static let automatic = "Check for updates automatically"
}

/// UpdateModel holds the state that the popover and the About tab show.
@MainActor
public final class UpdateModel: ObservableObject {
    private let driver: (any UpdateDriving)?

    /// The version that the updater found, or nil.
    @Published public private(set) var ready: String?

    public init(driver: (any UpdateDriving)?) {
        self.driver = driver
    }

    /// Whether this build checks for updates at all.
    public var isOn: Bool { driver != nil }

    /// Whether the About button may start a check now.
    public var canCheck: Bool { driver?.canCheck ?? false }

    /// found is called by the updater when a scheduled check finds a
    /// version. With no driver nothing shows, whatever calls it.
    public func found(version: String) {
        guard driver != nil else { return }
        ready = version
    }

    /// sessionEnded clears the line when the update window closes, whether
    /// the person installed, skipped or dismissed.
    public func sessionEnded() {
        ready = nil
    }

    /// update opens the updater's window for the ready version.
    public func update() { driver?.checkForUpdates() }

    /// canCheckChanged is called by the driver when `canCheck` changes, so
    /// the About button follows it.
    public func canCheckChanged() { objectWillChange.send() }

    /// checkNow is the About button. The notice goes before the call, as an
    /// ObservableObject expects.
    public func checkNow() {
        objectWillChange.send()
        driver?.checkForUpdates()
    }

    /// The switch "Check for updates automatically".
    public var automaticallyChecks: Bool {
        get { driver?.automaticallyChecks ?? false }
        set {
            objectWillChange.send()
            driver?.automaticallyChecks = newValue
        }
    }
}
