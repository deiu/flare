import Foundation

// The line "Notifications are off" of the main view and what its button does
// (app stages 3 and 4 plan, Task 10; ruling R198). With ruling R180, a scan
// records only when Flare may show its notifications, so a person who said
// no would otherwise get no word that Flare stays quiet.

/// NotificationsOff is the line that the main view shows when Flare may not
/// show its notifications, named by its button.
public enum NotificationsOff: Sendable, Equatable {
    /// macOS has not asked the person yet: "Allow" asks. This is also the
    /// state when the read at launch got no answer within its limit, so the
    /// app did not ask then (ruling R210); the button is the way to ask.
    case allow
    /// macOS has a "no", or a state that shows no banner (ruling R180).
    /// A request for permission then shows no dialog and changes nothing, so
    /// "Turn on" opens Flare's notification settings in System Settings.
    case turnOn

    /// The sentence of the line, the same for both buttons.
    public static let sentence = "Notifications are off. Flare cannot tell you about urgent problems."

    /// Makes the line for `permission`; nil when notifications are allowed,
    /// because then there is nothing to say.
    public init?(_ permission: NotifyPermission) {
        switch permission {
        case .allowed: return nil
        case .notAsked: self = .allow
        case .denied: self = .turnOn
        }
    }

    /// The words of the button.
    public var button: String {
        switch self {
        case .allow: "Allow"
        case .turnOn: "Turn on"
        }
    }
}

/// The Notifications pane of System Settings. On macOS 13 and later the
/// panes are extensions with these IDs; the app needs macOS 15.
private let notificationsPane = "x-apple.systempreferences:com.apple.Notifications-Settings.extension"

/// openNotificationSettings opens the notification settings of the app with
/// `bundleID` in System Settings, through `open` (NSWorkspace in the app, a
/// fake in tests), and says whether something opened. The `id` query selects
/// the app in the pane, so the person sees Flare's switches at once. When
/// macOS does not open that URL, the pane alone is the fallback: the person
/// then finds Flare in its list. A Mac usually opens the URL with the ID
/// even when it does not know the app, so the fallback is for a URL that
/// macOS refuses as a whole.
public func openNotificationSettings(bundleID: String?, open: (URL) -> Bool) -> Bool {
    // A bundle ID holds only letters, digits, hyphens and periods, so it
    // needs no escape in the query.
    let candidates = [bundleID.map { "\(notificationsPane)?id=\($0)" }, notificationsPane]
    // contains stops at the first URL that opens, so the pane opens only
    // when the URL with the ID did not.
    return candidates.compactMap { $0.flatMap(URL.init(string:)) }.contains { open($0) }
}
