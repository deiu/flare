import Foundation

// The notification side of the app sits behind the Notifying protocol, so
// every test uses a fake: UNUserNotificationCenter.current() stops a process
// that has no app bundle, which is how `swift test` runs (app stages 3 and 4
// plan, Global Constraints).

/// NotifyPermission is what macOS says about Flare's notifications. Only
/// `allowed` lets a scan record (ruling R180), because the app must never
/// record a notification as sent that the person did not see.
public enum NotifyPermission: Sendable, Equatable {
    /// macOS has not asked the person yet.
    case notAsked
    /// The person allowed notifications that show as banners or alerts.
    case allowed
    /// Every other state: the person said no, the person chose the style
    /// none, or macOS shows the notifications only in Notification Center
    /// (provisional).
    case denied
}

/// NotificationKind is what a notification is, which decides its sound, its
/// banner and its click (ruling R703). It is the kind of the engine's
/// notification, not its level: the app gives every kind the default level
/// "active", because the "passive" level may show no banner, and the daily
/// summary is the one channel for everything that is not an alert.
public enum NotificationKind: String, Sendable {
    /// A proven threat, or the banner of several of them (ruling R69).
    case alert
    /// The daily summary and the weekly reminder.
    case summary
    /// "Flare cannot see": the data or the scans are old. Its click opens the
    /// Health page, where the reason is.
    case health
}

/// NotificationTarget is where a click on a notification goes.
public enum NotificationTarget: Equatable, Sendable {
    /// The main view of the popover.
    case main
    /// The detail view of one thing.
    case thing(Thing.ID)
    /// The Health tab of the Settings window.
    case health
}

/// NotificationLook is how one notification shows: whether it plays a sound
/// and whether it comes as a banner (ruling R703).
public struct NotificationLook: Equatable, Sendable {
    public let sound: Bool
    public let banner: Bool

    public init(sound: Bool, banner: Bool) {
        self.sound = sound
        self.banner = banner
    }

    /// Only an alert has a sound: the summary was asked for at a time of the
    /// person's choosing, and "Flare cannot see" is not an emergency. Every
    /// kind comes as a banner, except a summary while the popover is open,
    /// because the popover already shows what the summary says. It stays in
    /// Notification Center in both cases.
    public static func of(_ kind: NotificationKind, panelOpen: Bool) -> NotificationLook {
        NotificationLook(sound: kind == .alert, banner: !(kind == .summary && panelOpen))
    }
}

/// NotificationContent is one macOS notification, in the words of the
/// engine or in the app's fixed words (rulings R181 and R182).
public struct NotificationContent: Sendable, Equatable {
    /// The request ID. A new notification with the ID of an earlier one
    /// replaces it in Notification Center.
    public let id: String
    /// The thread that groups Flare's notifications in Notification Center.
    public let thread: String
    /// The first line, in bold.
    public let title: String
    /// The text under the title.
    public let body: String
    /// The thing that a click opens; nil is the main view, or the Health
    /// page for the kind `health`.
    public let thingID: Thing.ID?
    /// What the notification is, for its sound, banner and click.
    public let kind: NotificationKind

    /// init makes a notification from its parts.
    public init(
        id: String, thread: String, title: String, body: String, thingID: Thing.ID?, kind: NotificationKind = .alert
    ) {
        self.id = id
        self.thread = thread
        self.title = title
        self.body = body
        self.thingID = thingID
        self.kind = kind
    }

    /// Where a click goes.
    public var target: NotificationTarget {
        if kind == .health { return .health }
        return thingID.map(NotificationTarget.thing) ?? .main
    }

    /// The userInfo of the macOS notification: the kind and the thing, which
    /// come back with the click.
    var userInfo: [String: String] {
        var info = [NotificationTarget.kindKey: kind.rawValue]
        if let thingID { info[NotificationTarget.thingKey] = thingID }
        return info
    }
}

extension NotificationTarget {
    static let kindKey = "kind"
    static let thingKey = "thing"

    /// Reads the target from the userInfo of a clicked notification. A
    /// missing or unknown kind is the main view, so a notification of an
    /// older build still opens something.
    init(userInfo: [AnyHashable: Any]) {
        if userInfo[Self.kindKey] as? String == NotificationKind.health.rawValue {
            self = .health
        } else if let thing = userInfo[Self.thingKey] as? String {
            self = .thing(thing)
        } else {
            self = .main
        }
    }
}

/// Notifying shows macOS notifications and reads the permission for them.
/// SystemNotifier is the real one; the tests use a fake.
@MainActor
public protocol Notifying: AnyObject {
    /// The permission as macOS says it now. The app reads it right before
    /// each run that may record, because the person can turn notifications
    /// off at any time (ruling R180).
    func permission() async -> NotifyPermission
    /// Asks the person, when macOS has not asked yet, and gives the answer.
    func askPermission() async -> NotifyPermission
    /// Shows one notification. It throws when macOS refuses it.
    func post(_ content: NotificationContent) async throws
    /// Called with the target of a notification that the person clicked.
    var onOpen: (NotificationTarget) -> Void { get set }
}
