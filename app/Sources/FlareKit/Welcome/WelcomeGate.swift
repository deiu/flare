import Foundation

/// WelcomeDecision is what the app does at launch about the welcome window.
public enum WelcomeDecision: Equatable, Sendable {
    case show
    /// loginOnly shows the welcome at its Login page, then Done: an earlier
    /// welcome ended while Flare ran outside the Applications folders, where
    /// macOS refuses a login item, and Flare now runs from one (R747).
    case loginOnly
    case skip
    /// skipAndMark is a person of an older build: no welcome, and the app
    /// writes `welcomeShown` so the answer stays the same later.
    case skipAndMark
    /// skipAndClearLogin is no welcome, and the app clears
    /// `welcomeLoginPending`: the login item is on, or waits for approval,
    /// so the question of the Login page has its answer. With the mark kept,
    /// a person who later turned the item off would get the Login page at a
    /// launch long after (R747).
    case skipAndClearLogin
}

/// welcomeDecision tells whether the welcome shows at launch. The engine
/// database alone cannot decide: the first scan makes it in its first seconds,
/// so a person who quit during the welcome looks the same as a person of an
/// older build. `started` tells them apart (spec 4). After a welcome that
/// ended, `loginPending` says that it ended outside the Applications
/// folders, and the Login page shows again once Flare runs from one and the
/// login item is not on (`loginOn` counts one that waits for approval as
/// on), which extends the table of spec 4 (R747).
public func welcomeDecision(
    shown: Bool, started: Bool, databaseExists: Bool, loginPending: Bool, inApplications: Bool, loginOn: Bool
) -> WelcomeDecision {
    if shown {
        // Outside the Applications folders the switch still cannot work, so
        // the mark waits for a later launch.
        guard loginPending, inApplications else { return .skip }
        return loginOn ? .skipAndClearLogin : .loginOnly
    }
    if started { return .show }
    return databaseExists ? .skipAndMark : .show
}

/// engineDatabaseURL is where the engine keeps its database: the data folder
/// of `internal/engine/config.go` and the file name that
/// `internal/engine/engine.go` gives it.
public func engineDatabaseURL(home: URL) -> URL {
    home.appending(path: "Library/Application Support/Flare/engine/engine.db")
}

/// WelcomeRecord keeps the marks of the welcome window in the app's
/// defaults: `welcomeStarted` when the window opens, `welcomeShown` when it
/// closes by any way, and `welcomeLoginPending` while the Login page waits
/// for a launch from the Applications folders (R747).
public struct WelcomeRecord: Sendable {
    private static let loginPendingKey = "welcomeLoginPending"

    private let store: any ChoiceStore

    public init(store: any ChoiceStore) {
        self.store = store
    }

    public var shown: Bool { store.string(forKey: "welcomeShown") != nil }
    public var started: Bool { store.string(forKey: "welcomeStarted") != nil }
    public var loginPending: Bool { store.string(forKey: Self.loginPendingKey) != nil }

    public func markStarted() { store.set("1", forKey: "welcomeStarted") }
    public func markShown() { store.set("1", forKey: "welcomeShown") }

    /// markEnded marks a welcome that closed, by any way, as shown. A
    /// welcome that ended outside the Applications folders could not turn
    /// on start at login, so it keeps the Login page for a later launch;
    /// one that ended in Applications asked the question, which clears an
    /// older mark (R747).
    public func markEnded(inApplications: Bool) {
        markShown()
        store.set(inApplications ? nil : "1", forKey: Self.loginPendingKey)
    }

    public func clearLoginPending() { store.set(nil, forKey: Self.loginPendingKey) }
}
