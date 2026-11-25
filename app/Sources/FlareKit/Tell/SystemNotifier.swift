import Foundation
// Swift 6.1 with the macOS 15 SDK does not mark UNNotificationSettings and
// UNUserNotificationCenter Sendable, so strict checking refuses to hand
// them between the main actor and the center's async calls (the build
// fails). The app keeps the center on the main actor and reads only enum
// values of the settings, so the import turns off the Sendable checks of
// the UserNotifications types, in this file only (ruling R492).
@preconcurrency import UserNotifications

/// SystemNotifier is the real notifier: macOS notifications through
/// UNUserNotificationCenter. It is also the delegate of the center, so it
/// shows banners while Flare is the active app and gives a click to onOpen.
/// No test may make one (see makeIfBundled); the tests use a fake.
@MainActor
public final class SystemNotifier: NSObject, Notifying, UNUserNotificationCenterDelegate {
    private let center: UNUserNotificationCenter

    /// A click that came before the app set onOpen. A click on a
    /// notification can launch Flare, and macOS gives that click before the
    /// app's model exists, so the notifier keeps it until a handler is set.
    private var pendingClick: Click?
    private var hasHandler = false

    private struct Click {
        let target: NotificationTarget
    }

    /// True while the popover is open. The app sets it from the popover's
    /// appear and leave, because a summary that comes while the person looks
    /// at the popover shows there and needs no banner (ruling R703).
    public var panelOpen = false

    /// Called with the target of a clicked notification. Setting it gives it
    /// a click that came before it.
    public var onOpen: (NotificationTarget) -> Void = { _ in } {
        didSet {
            hasHandler = true
            if let click = pendingClick {
                pendingClick = nil
                onOpen(click.target)
            }
        }
    }

    private init(center: UNUserNotificationCenter) {
        self.center = center
        super.init()
    }

    /// makeIfBundled makes the notifier and sets it as the delegate of the
    /// notification center, or gives nil when the program has no app bundle.
    /// UNUserNotificationCenter.current() stops a process that runs without
    /// an app bundle (`swift test`, `swift run`), so the check comes before
    /// the first call to it. A bundle ID alone is not enough: a test runner
    /// can have one without being an app, so the main bundle must also be an
    /// `.app` folder. The center keeps its delegate weak, so the caller must
    /// keep the notifier. The app calls this in
    /// applicationWillFinishLaunching, so that a click that launches Flare
    /// finds its delegate.
    public static func makeIfBundled() -> SystemNotifier? {
        guard Bundle.main.bundleIdentifier != nil, Bundle.main.bundleURL.pathExtension == "app" else {
            return nil
        }
        let notifier = SystemNotifier(center: .current())
        notifier.center.delegate = notifier
        return notifier
    }

    public func permission() async -> NotifyPermission {
        let settings = await center.notificationSettings()
        return Self.permission(status: settings.authorizationStatus, alertStyle: settings.alertStyle)
    }

    /// reading maps one `notificationSettings()` read to both values, so a
    /// gate or a refresh makes one call and the permission and the style
    /// are from the same moment (R790).
    public func reading() async -> NotifyReading {
        let settings = await center.notificationSettings()
        return NotifyReading(
            permission: Self.permission(status: settings.authorizationStatus, alertStyle: settings.alertStyle),
            style: Self.style(alertStyle: settings.alertStyle))
    }

    public func style() async -> NotifyStyle {
        Self.style(alertStyle: await center.notificationSettings().alertStyle)
    }

    public func askPermission() async -> NotifyPermission {
        // The answer of the request is not the permission: a provisional
        // permission also says yes. The status read after it is what the
        // app goes by. An error of the request leaves the status as it was.
        // No sound is asked for, because no Flare notification plays one
        // (owner, 2026-11-25, ruling R788).
        _ = try? await center.requestAuthorization(options: [.alert])
        return await permission()
    }

    public func post(_ content: NotificationContent) async throws {
        let body = UNMutableNotificationContent()
        body.title = content.title
        body.body = content.body
        body.threadIdentifier = content.thread
        // No notification has a sound (owner, 2026-11-25, ruling R788), so
        // `sound` stays nil. The level stays the default "active" for every
        // kind: "passive" may show no banner, and the summary must stay in
        // view.
        body.userInfo = content.userInfo
        try await center.add(UNNotificationRequest(identifier: content.id, content: body, trigger: nil))
    }

    /// remove takes the notification off the screen and out of the list.
    /// `post` uses no trigger, so macOS keeps no pending request; a post that
    /// waits for the display waits in the Teller, which drops it itself.
    public func remove(id: String) {
        center.removeDeliveredNotifications(withIdentifiers: [id])
    }

    /// permission maps the settings of macOS to the app's three states. Only
    /// `.authorized` with a banner or alert style is allowed. A provisional
    /// notification, and one whose style is none, goes only to
    /// Notification Center, and the app must not record a notification that
    /// the person did not see (ruling R180).
    nonisolated static func permission(status: UNAuthorizationStatus, alertStyle: UNAlertStyle) -> NotifyPermission {
        switch status {
        case .authorized: alertStyle == .none ? .denied : .allowed
        case .notDetermined: .notAsked
        default: .denied
        }
    }

    /// style maps the alert style of macOS: alerts stay, banners go away.
    nonisolated static func style(alertStyle: UNAlertStyle) -> NotifyStyle {
        switch alertStyle {
        case .alert: .persistent
        case .banner: .temporary
        default: .unknown
        }
    }

    // macOS calls the delegate off the main actor, so both methods are
    // nonisolated; Swift 6 strict checking fails the build otherwise.

    /// Flare is a menu bar app and is often the active app; without this,
    /// macOS would hide its notifications then. A summary that comes while
    /// the popover is open goes to the list only (ruling R703).
    public nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        let kind = (notification.request.content.userInfo[NotificationTarget.kindKey] as? String)
            .flatMap(NotificationKind.init(rawValue:)) ?? .alert
        let look = NotificationLook.of(kind, panelOpen: await panelOpen)
        return look.banner ? [.banner, .list] : [.list]
    }

    public nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse
    ) async {
        // The target is read here, because the response does not cross to
        // the main actor.
        let target = NotificationTarget(userInfo: response.notification.request.content.userInfo)
        await open(target)
    }

    private func open(_ target: NotificationTarget) {
        if hasHandler {
            onOpen(target)
        } else {
            pendingClick = Click(target: target)
        }
    }
}
