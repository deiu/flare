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
    /// The things that the Next up card steps through, most urgent first:
    /// the Today things in the engine order, so its first one is `nextUp`.
    /// With no Today thing it holds only the first This week thing.
    public var cycle: [Thing.ID]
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
    /// True when `flare-engine last` said that no scan has finished on this
    /// Mac. Only then is the first scan of the app really the first, and
    /// the main view may say "for the first time"; while `last` has not
    /// answered, or after it failed, Flare does not know (ruling R170).
    public var noSavedScan: Bool
    /// True when a scan after the shown output gave no output: it failed or
    /// met the lock. The Health tab then does not blame the feed's
    /// publisher for old data, because the sync may be what failed (ruling
    /// R297). An output clears it.
    public var laterScanGaveNoOutput: Bool

    static let initial = Screen(
        state: .firstScan, nextUp: nil, cycle: [], thisWeek: [], later: [],
        lastScan: nil, footerWarning: nil, footerError: nil, icon: .noResult, scanning: false, noSavedScan: false,
        laterScanGaveNoOutput: false)

    // The app scans every 4 hours. The 30 minutes more cover a scan that
    // runs up to the runner's 10 minute timeout, so a schedule that runs as
    // planned never turns the header time warm; only a missed scan does.
    // The Health tab (dataCauses) reads it too: a scan in time read the
    // feed, so its feed time is the publisher's newest.
    nonisolated static let overdueAfter = TimeInterval(Scheduler.regularInterval.components.seconds) + 30 * 60

    /// scanIsOverdue tells whether the last result is more than 4 hours 30
    /// minutes older than `now`, which means that a regular scan was missed
    /// (the header time then turns warm). Before the first result it is
    /// false, because the header shows no time then.
    public func scanIsOverdue(now: Date) -> Bool {
        guard let lastScan else { return false }
        return now.timeIntervalSince(lastScan) > Self.overdueAfter
    }
}

/// IconState is the menu bar icon: dim while there is no scan result to
/// show, quiet when Today is empty, or marked when Today has things. The
/// count is not drawn; VoiceOver reads it (ruling R423).
public enum IconState: Sendable, Equatable {
    /// No scan result to show: the screen is `.firstScan` or `.needsUpdate`
    /// (ruling R424).
    case noResult
    case idle
    case attention(count: Int)
}

/// Presenter keeps the last good scan output and the screen made from it.
@MainActor public final class Presenter: ObservableObject {
    @Published public private(set) var screen = Screen.initial
    @Published public private(set) var output: ScanOutput?
    /// Which thing the Next up card shows. It is made again with each
    /// output, so a new scan shows the first thing again.
    @Published private(set) var stepper = NextUpStepper(ids: [])

    // The feed is old after 3 days: the pipeline publishes daily, so a feed
    // this old means that the sync is stuck or that the publisher has not
    // published, and the findings may be out of date. The Health tab says
    // which (dataCauses, ruling R297).
    // The Health page (feedAge) uses the same limit, and both places also
    // count an expired feed as old (dataIsOld), so the two never differ.
    nonisolated static let staleFeedDays = 3
    nonisolated static let secondsPerDay: TimeInterval = 86_400

    public init() {}

    /// todayRows are the Today things that the rows below the card hold: all
    /// of the Today things but the one that the card shows, in the engine
    /// order, split into "Apps and tools" and "In your code". A place that
    /// this app does not know goes to "Apps and tools", for the same reason as
    /// an unknown time word (ruling R131). With the card on the first thing
    /// this is Today minus the first, as before the card could step.
    var todayRows: (mac: [Thing.ID], code: [Thing.ID]) {
        let rest = screen.cycle.filter { $0 != stepper.current }
        return (rest.filter { thing($0)?.place != "code" }, rest.filter { thing($0)?.place == "code" })
    }

    /// popoverOpened shows the first thing in the Next up card again. The
    /// app calls it when the popover's window opens, because that window
    /// keeps its views between opens.
    public func popoverOpened() {
        stepper = NextUpStepper(ids: stepper.ids)
    }

    /// stepNextUp moves the Next up card one thing back or forward.
    func stepNextUp(_ direction: NextUpStepper.Direction) {
        stepper.step(direction)
    }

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
            stepper = NextUpStepper(ids: screen.cycle)
        case .locked:
            screen.footerError = "A scan is running elsewhere. Flare tries again in 5 minutes."
            screen.laterScanGaveNoOutput = true
        case .failed(let message):
            screen.footerError = message
            screen.laterScanGaveNoOutput = true
        case .needsUpdate:
            output = nil
            screen = Screen.initial
            screen.state = .needsUpdate
            stepper = NextUpStepper(ids: [])
        }
    }

    /// applySaved shows what `flare-engine last` gave at launch: the output
    /// that the last scan saved, shown as a scan result is, so the person
    /// sees the last answer at once and not an empty "first time" view.
    ///
    /// A scan of this run is newer than anything the database held at
    /// launch, so once a scan gave an answer (an output, or an unknown
    /// schema) the saved result is ignored (ruling R171). A failure or a lock
    /// gives no answer, so the saved output still shows after one, and the
    /// footer keeps that scan's error. A scan that runs keeps "Scanning…":
    /// the app starts its first scan at the same time as `last`, so that
    /// scan usually runs when the saved output comes.
    public func applySaved(_ result: LastResult, now: Date) {
        guard output == nil, screen.state != .needsUpdate else { return }
        switch result {
        case .output(let saved):
            output = saved
            var next = Self.screen(for: saved, now: now)
            next.scanning = screen.scanning
            next.footerError = screen.footerError
            next.laterScanGaveNoOutput = screen.laterScanGaveNoOutput
            screen = next
            stepper = NextUpStepper(ids: next.cycle)
        case .noSavedScan:
            screen.noSavedScan = true
        case .failed:
            // The app knows nothing more than before; the scan that follows
            // gives the answer.
            break
        }
    }

    /// mayHaveMissedLine ends the footer after a run that was asked to
    /// record and gave nothing that the app can read (rulings R209 and
    /// R213). The engine usually recorded nothing then, so the words say
    /// "may".
    public static let mayHaveMissedLine = "Flare may have missed a notification."

    /// notShownLine is the footer after the engine recorded a notification
    /// that macOS did not show (ruling R187): the post failed, or the person
    /// turned notifications off while the run went on (ruling R212).
    public static let notShownLine = "Flare could not show a notification. Open Flare to see what is new."

    /// notificationFailed says in the footer that the person may have missed
    /// a notification that the engine recorded as sent (rulings R187 and
    /// R209). The engine's record cannot be taken back, so the footer is the
    /// only word the person gets. It stays until the next result: an output
    /// builds a new screen, and a failure or a lock writes its own error
    /// over it, because the footer shows one piece of news (R113). The
    /// caller calls it after `apply` of the same result, so a footer error is
    /// the cause of that scan.
    public func notificationFailed() {
        if let cause = screen.footerError {
            // A scan that recorded but gave no output: its cause stays in
            // front, because it says what to fix, and the Today list cannot
            // show the new problem yet.
            screen.footerError = Self.withCause(cause, Self.mayHaveMissedLine)
        } else if screen.state == .needsUpdate {
            // The main view already says that Flare needs an update, and
            // until then Flare cannot show what is new.
            screen.footerError = Self.mayHaveMissedLine
        } else {
            // A post that failed after an output: the Today list shows the
            // problem that the notification was about.
            screen.footerError = Self.notShownLine
        }
    }

    /// summaryNotShown says in the footer that the person may not have seen
    /// the daily summary (ruling R213). With a cause, the recording summary
    /// gave nothing that the app can read, and the engine may have recorded
    /// it; without one, the engine recorded it and macOS did not show it
    /// (rulings R187 and R212). An error that the footer shows already (of
    /// a scan) stays in front, as in notificationFailed, because it says
    /// what to fix. The line is added once: a summary that fails at each
    /// check leaves the footer as it is. It stays until the next scan
    /// result, as the line of a scan does.
    public func summaryNotShown(cause: String?) {
        let line = cause.map { Self.withCause($0, Self.mayHaveMissedLine) } ?? Self.notShownLine
        guard let shown = screen.footerError else {
            screen.footerError = line
            return
        }
        if !shown.hasSuffix(line) {
            screen.footerError = Self.withCause(shown, line)
        }
    }

    /// withCause puts a cause in front of a line, as one sentence each.
    private static func withCause(_ cause: String, _ line: String) -> String {
        let trimmed = cause.hasSuffix(".") ? String(cause.dropLast()) : cause
        return "\(trimmed). \(line)"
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
        let listed = nextUp.map { next in thisWeek.filter { $0.id != next.id } } ?? thisWeek

        var screen = Screen.initial
        screen.state = nextUp == nil && later.isEmpty ? .allClear : .things
        screen.nextUp = nextUp?.id
        screen.cycle = today.isEmpty ? (nextUp.map { [$0.id] } ?? []) : today.map(\.id)
        // A place that this app does not know goes to "Apps and tools", for the
        // same reason as an unknown time word (ruling R131).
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
        // Old data is the rule of the Health tab (dataIsOld): older than 3
        // days, or past the signed end of the feed (R318), so the footer and
        // the tab agree (R263). The words are the tab's age line
        // (dataAgeWords), which says that the data is outdated when the feed
        // has expired before it is 3 days old, without the period that the
        // footer lines do not have.
        if let feed = output.feedGenerated,
            dataIsOld(feedGenerated: feed, feedExpires: output.feedExpires, now: now)
        {
            let words = dataAgeWords(feedGenerated: feed, feedExpires: output.feedExpires, now: now)
            return words.hasSuffix(".") ? String(words.dropLast()) : words
        }
        if !output.failedAreas.isEmpty {
            return "Part of the scan failed"
        }
        return nil
    }
}
