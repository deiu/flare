import Foundation

// The line "Notifications are off" of the panel and what its button does
// (app stages 3 and 4 plan, Task 10; ruling R198). With ruling R180, a scan
// records only when Flare may show its notifications, so a person who said
// no would otherwise get no word that Flare stays quiet. A person who turned
// Flare's own switch off chose the quiet, so the line does not show then
// (R669).

/// NotificationsOff is the line that the status zone of the panel shows when
/// Flare may not show its notifications, while the switch "Notifications"
/// is on (R669), named by its button.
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

    /// The tooltip of the button, which says where the button goes: the
    /// words "Allow" and "Turn on" do not say that macOS decides (R733).
    public var help: String {
        switch self {
        case .allow: "Ask macOS to let Flare send notifications"
        case .turnOn: "Open the notification settings of Flare in System Settings"
        }
    }
}

/// NotificationSetting is Flare's own switch "Notifications" in the General
/// tab (R669). It is on until the person turns it off, so only `off` is
/// stored, as for EventScanSetting. Off acts as a macOS "no" (R180): the
/// Teller's gate reads it first, so no run records and nothing is posted.
public enum NotificationSetting {
    public static let key = "notifications"

    public static func isOn(in store: any ChoiceStore) -> Bool {
        store.string(forKey: key) != "off"
    }

    public static func set(_ on: Bool, in store: any ChoiceStore) {
        store.set(on ? nil : "off", forKey: key)
    }
}

/// MacNotificationsLine is what Flare says about the macOS permission, for
/// the switch row of the General tab and for the panel (R669). The
/// panel shows only `needed`, with the words of R198; the switch row shows
/// all three: `allowed`, `needed` and `temporary` (R790). There is no line while the person has turned Flare's own switch
/// off: then Flare is quiet by choice, and a reminder to allow macOS
/// notifications would nag.
public enum MacNotificationsLine: Sendable, Equatable {
    /// macOS shows Flare's notifications.
    case allowed
    /// macOS does not show them; the button of the line says how to change
    /// that.
    case needed(NotificationsOff)
    /// macOS shows them, but as banners that go away after a few seconds
    /// (R790). The button opens the notification settings of Flare.
    case temporary

    /// Makes the line for Flare's switch and the macOS permission; nil when
    /// the switch is off. The style only matters when macOS allows.
    public init?(switchOn: Bool, permission: NotifyPermission, style: NotifyStyle = .unknown) {
        guard switchOn else { return nil }
        if let off = NotificationsOff(permission) {
            self = .needed(off)
        } else {
            self = style == .temporary ? .temporary : .allowed
        }
    }

    /// The words of the button of the `temporary` line.
    public static let temporaryButton = "Open Notification Settings"

    /// The sentence of the switch row.
    public var sentence: String {
        switch self {
        case .allowed: "macOS allows Flare's notifications."
        case .needed(.allow): "macOS has not asked you yet. Allow Flare's notifications to get them."
        case .needed(.turnOn): "macOS does not show Flare's notifications. Turn them on in System Settings."
        case .temporary:
            "Flare's notifications go away after a few seconds. Set them to Persistent to keep them on screen."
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
