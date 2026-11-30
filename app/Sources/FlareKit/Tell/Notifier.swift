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

/// NotifyStyle is how macOS shows Flare's notifications: `persistent` stay
/// on screen until the person acts (the alert style), `temporary` go away
/// after a few seconds (the banner style). Every other state is `unknown`,
/// also a read that has not happened yet (R790).
public enum NotifyStyle: Sendable, Equatable {
    case persistent, temporary, unknown
}

/// NotifyReading is what one read of the settings of macOS gives: the
/// permission and the style from the same moment (R790).
public struct NotifyReading: Sendable, Equatable {
    public let permission: NotifyPermission
    public let style: NotifyStyle

    public init(permission: NotifyPermission, style: NotifyStyle) {
        self.permission = permission
        self.style = style
    }
}

/// NotificationKind is what a notification is, which decides its banner and
/// its click (ruling R703). No kind plays a sound (owner, 2026-11-25). It is
/// the kind of the engine's notification, not its level: the app gives every
/// kind the default level "active", because the "passive" level may show no
/// banner, and the daily summary is the one channel for everything that is
/// not an alert.
public enum NotificationKind: String, Sendable {
    /// The banner of a scan: new Urgent findings with a fix, a 3-day
    /// reminder of a proven threat, or several of them (ruling R788).
    case alert
    /// The daily summary and the weekly reminder.
    case summary
    /// "Flare cannot see": the data or the scans are old. Its click opens the
    /// status view of the panel, where the reason is.
    case health
    /// A new version of Flare, found by the hourly probe (R791). Its click
    /// starts a check that the person starts, which offers the newest
    /// version.
    case update
}

/// NotificationTarget is where a click on a notification goes.
public enum NotificationTarget: Equatable, Sendable {
    /// The list of updates of the panel (`PanelModel.show(thing: nil)`).
    case main
    /// The pane of one update (`PanelModel.show(thing:)`).
    case thing(Thing.ID)
    /// The list of updates on one tab: a banner of several Urgent items, or
    /// a summary with more news than one item.
    case tab(UrgencyTab)
    /// The status view of the panel (`PanelModel.openHealth`, plan Task
    /// 11).
    case health
    /// Sparkle's update window, through `UpdateModel.update()`.
    case update
}

/// NotificationLook is how one notification shows: whether it comes as a
/// banner (ruling R703). It has no sound part, because no Flare
/// notification plays a sound (owner, 2026-11-25, ruling R788).
public struct NotificationLook: Equatable, Sendable {
    public let banner: Bool

    public init(banner: Bool) {
        self.banner = banner
    }

    /// Every kind comes as a banner, except a summary while the panel is
    /// open, because the panel already shows what the summary says. It
    /// stays in Notification Center in both cases. An update keeps its
    /// banner while the panel is open, because the panel does not say it in
    /// every view.
    public static func of(_ kind: NotificationKind, panelOpen: Bool) -> NotificationLook {
        NotificationLook(banner: !(kind == .summary && panelOpen))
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
    /// The thing that a click opens; nil is the tab below, or the list of
    /// updates, or the status view of the panel for the kind `health`.
    public let thingID: Thing.ID?
    /// The tab of the list that a click opens when no thing is named; nil is
    /// the list as the person left it.
    public let tab: UrgencyTab?
    /// What the notification is, for its banner and click.
    public let kind: NotificationKind

    /// init makes a notification from its parts. The tab has a default, so
    /// a notification that names no tab reads as it did before tabs.
    public init(
        id: String, thread: String, title: String, body: String, thingID: Thing.ID?, kind: NotificationKind,
        tab: UrgencyTab? = nil
    ) {
        self.id = id
        self.thread = thread
        self.title = title
        self.body = body
        self.thingID = thingID
        self.kind = kind
        self.tab = tab
    }

    /// Where a click goes.
    public var target: NotificationTarget {
        if kind == .health { return .health }
        if kind == .update { return .update }
        if let thingID { return .thing(thingID) }
        return tab.map(NotificationTarget.tab) ?? .main
    }

    /// The userInfo of the macOS notification: the kind, the thing and the
    /// tab, which come back with the click.
    var userInfo: [String: String] {
        var info = [NotificationTarget.kindKey: kind.rawValue]
        if let thingID { info[NotificationTarget.thingKey] = thingID }
        if let tab { info[NotificationTarget.tabKey] = tab.rawValue }
        return info
    }
}

extension NotificationTarget {
    static let kindKey = "kind"
    static let thingKey = "thing"
    static let tabKey = "tab"

    /// Reads the target from the userInfo of a clicked notification. A
    /// missing or unknown kind, and a tab that this build does not know, is
    /// the list of updates, so a notification of another build still opens
    /// something.
    init(userInfo: [AnyHashable: Any]) {
        let kind = userInfo[Self.kindKey] as? String
        if kind == NotificationKind.health.rawValue {
            self = .health
        } else if kind == NotificationKind.update.rawValue {
            self = .update
        } else if let thing = userInfo[Self.thingKey] as? String {
            self = .thing(thing)
        } else if let tab = (userInfo[Self.tabKey] as? String).flatMap(UrgencyTab.init(rawValue:)) {
            self = .tab(tab)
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
    /// The style as macOS says it now, read with the permission.
    func style() async -> NotifyStyle
    /// The permission and the style from one read of the settings. The
    /// Teller reads this, so the two never come from two moments.
    func reading() async -> NotifyReading
    /// Asks the person, when macOS has not asked yet, and gives the answer.
    func askPermission() async -> NotifyPermission
    /// Shows one notification. It throws when macOS refuses it.
    func post(_ content: NotificationContent) async throws
    /// Takes the notification with `id` off the screen and out of
    /// Notification Center. Flare's notifications stay on screen (R790), so
    /// one that is no longer true must be removed (R791).
    func remove(id: String)
    /// Called with the target of a notification that the person clicked.
    var onOpen: (NotificationTarget) -> Void { get set }
}

extension Notifying {
    /// A notifier that cannot say its style says unknown, so the fakes of
    /// tests need no change (R790).
    public func style() async -> NotifyStyle { .unknown }

    /// A notifier with nothing on screen has nothing to remove, so a fake
    /// needs no change.
    public func remove(id: String) {}

    /// The two reads in turn: a fake has no settings to read twice.
    /// SystemNotifier gives both from one read.
    public func reading() async -> NotifyReading {
        NotifyReading(permission: await permission(), style: await style())
    }
}
