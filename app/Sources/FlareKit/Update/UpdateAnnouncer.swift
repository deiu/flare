import Foundation

/// UpdateAnnouncer posts one notification for each new version of Flare
/// that a probe finds (spec Part 1, point 2, R791). A probe runs each hour
/// and finds the same version each time, so the announcer keeps the last
/// version it posted in the defaults, across launches.
@MainActor
public final class UpdateAnnouncer {
    /// The defaults key of the last announced version.
    public static let key = "announcedUpdateVersion"

    private let tell: @MainActor (NotificationContent) async -> Teller.TellResult
    private let withdraw: @MainActor (String) -> Void
    private let defaults: UserDefaults
    // The version whose post runs now. A post can wait seconds for the gate,
    // and a second find of the same version in that time must not post it
    // again.
    private var posting: String?

    /// init takes the poster, which is `Teller.tell` in the app, so the post
    /// goes through the gate of the switch "Notifications", the permission
    /// of macOS and the display, and the remover, which is
    /// `Teller.withdraw` in the app. The remover has no default, so the app
    /// cannot forget it and keep an old notification on screen.
    public init(
        tell: @escaping @MainActor (NotificationContent) async -> Teller.TellResult,
        withdraw: @escaping @MainActor (String) -> Void, defaults: UserDefaults
    ) {
        self.tell = tell
        self.withdraw = withdraw
        self.defaults = defaults
    }

    /// announce posts the notification of `version` when it was not
    /// announced yet. A post that the gate dropped is not recorded, so the
    /// next probe tries again. A post that waits for the display counts as
    /// announced, as the Teller says for every held post (R735).
    public func announce(_ version: String) async {
        guard defaults.string(forKey: Self.key) != version, posting != version else { return }
        posting = version
        defer { if posting == version { posting = nil } }
        switch await tell(Self.content(version)) {
        case .told, .held:
            defaults.set(version, forKey: Self.key)
        case .missed:
            break
        }
    }

    /// seen records a version that the person saw in Sparkle's window,
    /// after a check that the person started, so no notification comes for
    /// it (spec Part 1, point 2, R791).
    public func seen(_ version: String) {
        defaults.set(version, forKey: Self.key)
    }

    /// clear removes the notification of a version, because a probe found
    /// none: the person installed or skipped it (R791). Flare's notifications
    /// stay on screen (R790), and a click on this one would then show
    /// "You're up to date". The record stays, so the same version is never
    /// announced again. Removing a notification that is not there does
    /// nothing, so each probe with no find may call it.
    public func clear() {
        withdraw(Self.id)
    }

    /// The ID of every update notification.
    static let id = "update"

    /// content is the notification of one version. The ID is fixed, so a
    /// newer version replaces an older one in Notification Center.
    static func content(_ version: String) -> NotificationContent {
        NotificationContent(
            id: id, thread: "update", title: "Flare \(version) is available", body: "Click to update.",
            thingID: nil, kind: .update)
    }
}
