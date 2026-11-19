import Foundation

/// WelcomeDecision is what the app does at launch about the welcome window.
public enum WelcomeDecision: Equatable, Sendable {
    case show
    case skip
    /// skipAndMark is a person of an older build: no welcome, and the app
    /// writes `welcomeShown` so the answer stays the same later.
    case skipAndMark
}

/// welcomeDecision tells whether the welcome shows at launch. The engine
/// database alone cannot decide: the first scan makes it in its first seconds,
/// so a person who quit during the welcome looks the same as a person of an
/// older build. `started` tells them apart (spec 4).
public func welcomeDecision(shown: Bool, started: Bool, databaseExists: Bool) -> WelcomeDecision {
    if shown { return .skip }
    if started { return .show }
    return databaseExists ? .skipAndMark : .show
}

/// engineDatabaseURL is where the engine keeps its database
/// (`internal/engine/config.go`).
public func engineDatabaseURL(home: URL) -> URL {
    home.appending(path: "Library/Application Support/Flare/engine/engine.db")
}

/// WelcomeRecord keeps the two marks of the welcome window in the app's
/// defaults: `welcomeStarted` when the window opens, `welcomeShown` when it
/// closes by any way.
public struct WelcomeRecord: Sendable {
    private let store: any ChoiceStore

    public init(store: any ChoiceStore) {
        self.store = store
    }

    public var shown: Bool { store.string(forKey: "welcomeShown") != nil }
    public var started: Bool { store.string(forKey: "welcomeStarted") != nil }

    public func markStarted() { store.set("1", forKey: "welcomeStarted") }
    public func markShown() { store.set("1", forKey: "welcomeShown") }
}
