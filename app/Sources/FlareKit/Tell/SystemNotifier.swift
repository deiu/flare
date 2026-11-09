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
    /// The userInfo key of the thing ID of a notification.
    private nonisolated static let thingKey = "thing"

    private let center: UNUserNotificationCenter

    /// A click that came before the app set onOpen. A click on a
    /// notification can launch Flare, and macOS gives that click before the
    /// app's model exists, so the notifier keeps it until a handler is set.
    private var pendingClick: Click?
    private var hasHandler = false

    private struct Click {
        let thingID: Thing.ID?
    }

    /// Called with the thing ID of a clicked notification; nil is the main
    /// view. Setting it gives it a click that came before it.
    public var onOpen: (Thing.ID?) -> Void = { _ in } {
        didSet {
            hasHandler = true
            if let click = pendingClick {
                pendingClick = nil
                onOpen(click.thingID)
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

    public func askPermission() async -> NotifyPermission {
        // The answer of the request is not the permission: a provisional
        // permission also says yes. The status read after it is what the
        // app goes by. An error of the request leaves the status as it was.
        _ = try? await center.requestAuthorization(options: [.alert, .sound])
        return await permission()
    }

    public func post(_ content: NotificationContent) async throws {
        let body = UNMutableNotificationContent()
        body.title = content.title
        body.body = content.body
        body.threadIdentifier = content.thread
        // The person allowed sound when they allowed Flare's notifications;
        // an alert that needs action today should be heard.
        body.sound = .default
        if let thingID = content.thingID {
            body.userInfo = [Self.thingKey: thingID]
        }
        try await center.add(UNNotificationRequest(identifier: content.id, content: body, trigger: nil))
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

    // macOS calls the delegate off the main actor, so both methods are
    // nonisolated; Swift 6 strict checking fails the build otherwise.

    /// Flare is a menu bar app and is often the active app; without this,
    /// macOS would hide its notifications then.
    public nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }

    public nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse
    ) async {
        // The ID is read here, because the response does not cross to the
        // main actor.
        let thingID = response.notification.request.content.userInfo[Self.thingKey] as? String
        await open(thingID)
    }

    private func open(_ thingID: Thing.ID?) {
        if hasHandler {
            onOpen(thingID)
        } else {
            pendingClick = Click(thingID: thingID)
        }
    }
}
