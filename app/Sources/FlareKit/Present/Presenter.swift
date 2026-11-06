import Foundation

// The presenter turns scan results into what the popover shows (app stages
// design, section 4, stage 1). It holds no view code and never reads the
// clock: the caller gives `now`, so a test can set any time.

/// Screen is everything that the popover and the menu bar icon need.
public struct Screen: Sendable, Equatable {
    public enum State: Sendable, Equatable {
        /// No scan has given a result yet.
        case firstScan
        /// The engine output has a schema that this app does not know.
        case needsUpdate
        /// A scan ran and no thing needs the person.
        case allClear
        case things
    }

    public var state: State
    public var nextUp: Thing.ID?
    public var todayMac: [Thing.ID]
    public var todayCode: [Thing.ID]
    public var thisWeek: [Thing.ID]
    public var later: [Thing.ID]
    public var lastScan: Date?
    public var footerWarning: String?
    public var footerError: String?
    public var icon: IconState
    /// True from the start of a scan until its result, of any kind: the
    /// header shows "Scanning…" in place of "Scan now". The icon does not
    /// change (app stages design, section 4).
    public var scanning: Bool

    static let initial = Screen(
        state: .firstScan, nextUp: nil, todayMac: [], todayCode: [], thisWeek: [], later: [],
        lastScan: nil, footerWarning: nil, footerError: nil, icon: .idle, scanning: false)

    // The app scans every 4 hours. The 30 minutes more cover a scan that
    // runs up to the runner's 10 minute timeout, so a schedule that runs as
    // planned never turns the header time warm; only a missed scan does.
    private static let overdueAfter = TimeInterval(Scheduler.regularInterval.components.seconds) + 30 * 60

    /// scanIsOverdue tells whether the last result is more than 4 hours 30
    /// minutes older than `now`, which means that a regular scan was missed
    /// (the header time then turns warm). Before the first result it is
    /// false, because the header shows no time then.
    public func scanIsOverdue(now: Date) -> Bool {
        guard let lastScan else { return false }
        return now.timeIntervalSince(lastScan) > Self.overdueAfter
    }
}

/// IconState is the menu bar icon: quiet, or marked with the Today count.
public enum IconState: Sendable, Equatable {
    case idle
    case attention(count: Int)
}

/// Presenter keeps the last good scan output and the screen made from it.
@MainActor public final class Presenter: ObservableObject {
    @Published public private(set) var screen = Screen.initial
    @Published public private(set) var output: ScanOutput?

    // The feed is old after 3 days: the pipeline publishes daily, so a feed
    // this old means the sync is stuck and the findings may be out of date.
    private static let staleFeedDays = 3
    private static let secondsPerDay: TimeInterval = 86_400

    public init() {}

    /// scanStarted shows that a scan runs. It keeps the last answer on
    /// screen, because the scan may fail and the last good answer must stay.
    public func scanStarted() {
        screen.scanning = true
    }

    /// apply shows one scan result. A failure or a lock keeps the last
    /// screen and only sets the footer error, so a bad scan never hides the
    /// last good answer; an unknown schema drops it, because the app cannot
    /// read the engine any more.
    public func apply(_ result: ScanResult, now: Date) {
        // Every kind of result ends the scan, also a failure or a lock, or
        // the button would stay "Scanning…" until the next scan. The cases
        // that make a new screen start from one that is not scanning.
        screen.scanning = false
        switch result {
        case .output(let new):
            output = new
            screen = Self.screen(for: new, now: now)
        case .locked:
            screen.footerError = "A scan is running elsewhere. Flare tries again in 5 minutes."
        case .failed(let message):
            screen.footerError = message
        case .needsUpdate:
            output = nil
            screen = Screen.initial
            screen.state = .needsUpdate
        }
    }

    public func thing(_ id: Thing.ID) -> Thing? {
        output?.things.first { $0.id == id }
    }

    public func sentence(for code: String) -> String? {
        output?.texts[code]
    }

    private static func screen(for output: ScanOutput, now: Date) -> Screen {
        // A thing put aside until tomorrow stays out of every list until its
        // time has come (things design, section 5). The engine keeps its
        // `when`, so the app must check the time itself.
        let visible = output.things.filter { ($0.tomorrowUntil ?? .distantPast) <= now }
        let today = visible.filter { $0.when == "today" }
        let thisWeek = visible.filter { $0.when == "this_week" }
        // A time word that this app does not know (from a newer engine) goes
        // to Later, so the thing still shows and never gives a false all
        // clear (ruling R131).
        let later = visible.filter { $0.when != "today" && $0.when != "this_week" }

        // The engine order is the display order. Next up is a Today thing
        // when there is one, so the list never repeats it.
        let nextUp = today.first ?? thisWeek.first
        let todayRest = today.dropFirst()
        let listed = nextUp.map { next in thisWeek.filter { $0.id != next.id } } ?? thisWeek

        var screen = Screen.initial
        screen.state = nextUp == nil && later.isEmpty ? .allClear : .things
        screen.nextUp = nextUp?.id
        // A place that this app does not know goes to "Apps on this Mac", for the
        // same reason as an unknown time word (ruling R131).
        screen.todayMac = todayRest.filter { $0.place != "code" }.map(\.id)
        screen.todayCode = todayRest.filter { $0.place == "code" }.map(\.id)
        screen.thisWeek = listed.map(\.id)
        screen.later = later.map(\.id)
        screen.lastScan = output.generated
        screen.footerWarning = warning(for: output, now: now)
        screen.icon = today.isEmpty ? .idle : .attention(count: today.count)
        return screen
    }

    // Only the first warning shows, in the order of what the person can fix
    // fastest. Error lines alone give no warning: the engine reports errors
    // on every normal scan of the owner's Mac (R73, Review Focus 1).
    private static func warning(for output: ScanOutput, now: Date) -> String? {
        if output.notChecked.contains(where: { $0.reason == "docker_not_running" }) {
            return "Docker was not running: images not checked"
        }
        if let feed = output.feedGenerated {
            let age = now.timeIntervalSince(feed)
            if age > Double(staleFeedDays) * secondsPerDay {
                return "The vulnerability data is \(Int(age / secondsPerDay)) days old"
            }
        }
        if !output.failedAreas.isEmpty {
            return "Part of the scan failed"
        }
        return nil
    }
}
