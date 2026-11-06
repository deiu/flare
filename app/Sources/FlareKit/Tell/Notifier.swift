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
    /// Where a click goes; nil is the main view.
    public let thingID: Thing.ID?

    /// init makes a notification from its five parts.
    public init(id: String, thread: String, title: String, body: String, thingID: Thing.ID?) {
        self.id = id
        self.thread = thread
        self.title = title
        self.body = body
        self.thingID = thingID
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
    /// Called with the thing ID of a notification that the person clicked.
    var onOpen: (Thing.ID?) -> Void { get set }
}
