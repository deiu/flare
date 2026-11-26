import Foundation

/// TestNotification is a hidden, one-shot request for one notification at
/// launch (owner, 2026-11-26, "yes, add the test notification"; R793). The
/// owner must check a notification click live (QA 4bq), but Flare posts a
/// summary only with news or once a week, and an alert only for a new Urgent
/// finding with a fix, so there was no way to get one on demand. The owner
/// sets the request with
/// `defaults write dev.deiu.flare postTestNotification -bool true`.
public enum TestNotification {
    /// The defaults key of the request. No view shows it, because it is a
    /// tool for a live check and not a setting of the person.
    public static let key = "postTestNotification"

    /// The notification has fixed words only and names no thing and no tab,
    /// so it holds no data of a scan, and its click opens the main view
    /// through the same path as every other notification click. The kind is
    /// `alert` because an alert keeps its banner while the popover is open,
    /// so the owner sees it also then.
    public static let content = NotificationContent(
        id: "test", thread: "test", title: "Flare test notification", body: "Click to open Flare.",
        thingID: nil, kind: .alert)

    /// take reads the request and removes it in the same call, so the
    /// notification posts once and never again at the next launch. A value
    /// that is not true is removed too, so a wrong form does not stay in the
    /// defaults. `defaults write -bool true` reads as "1" through the string
    /// store; NSString's boolValue gives the same answer as
    /// `UserDefaults.bool(forKey:)` for "1", "true" and "YES".
    public static func take(from store: any ChoiceStore) -> Bool {
        guard let value = store.string(forKey: key) else { return false }
        store.set(nil, forKey: key)
        return (value as NSString).boolValue
    }
}
