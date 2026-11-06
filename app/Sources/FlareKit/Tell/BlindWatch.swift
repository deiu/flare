import Foundation

// The app's own "Flare cannot see" alert (app stages 3 and 4 plan, Task 7;
// ruling R186). The engine gives its blind alert only from a recording scan
// that reaches its end (ruling R73), so it cannot see scans that give no
// output at all: exit 1 or 4, a timeout, a lock that never ends, an engine
// that does not start. The app covers those, with the numbers of the
// engine's alert (internal/finding/blind.go).

/// BlindWatch alerts once per episode when no scan has given an output for
/// 72 hours and scans have failed for 12 hours. It keeps its state in the
/// app's UserDefaults, so a relaunch knows the last good scan and the first
/// failure. It records nothing in the engine.
@MainActor
public final class BlindWatch {
    /// blindAfter is how old the last good scan must be, as `blindAfter` of
    /// the engine (ruling R69).
    nonisolated static let blindAfter: TimeInterval = 72 * 3600
    /// blindConfirm is how old the first failure that finds the last good
    /// scan 72 hours old must be, as `blindConfirm` of the engine: a Mac
    /// that was off for days gets the time to scan once before Flare says
    /// that it cannot see.
    nonisolated static let blindConfirm: TimeInterval = 12 * 3600

    /// The keys in the app's UserDefaults. Each time is the seconds since
    /// 1970, as text, as `summaryLastRun` (ruling R216).
    static let lastGoodKey = "blindLastGood"
    static let firstFailureKey = "blindFirstFailure"
    static let alertedForKey = "blindAlertedFor"

    private let store: any ChoiceStore
    private let teller: Teller
    /// True while an alert waits for the permission or the post, so a
    /// second failure in that time does not post a second alert.
    private var alerting = false

    /// Makes a watch that keeps its state in `store` and posts through
    /// `teller`, which reads the permission first.
    public init(store: some ChoiceStore, teller: Teller) {
        self.store = store
        self.teller = teller
    }

    /// sawOutput takes the `generated` time of a scan output, or of the
    /// saved output of `last`, so a relaunch knows the last good scan. Only
    /// a newer time ends the episode: `last` gives the same old time at each
    /// launch, and an app that relaunches more often than every 12 hours
    /// would else never alert.
    public func sawOutput(generated: Date) {
        if let lastGood = time(forKey: Self.lastGoodKey), generated <= lastGood { return }
        store.set(text(generated), forKey: Self.lastGoodKey)
        store.set(nil, forKey: Self.firstFailureKey)
    }

    /// scanFailed takes a failed or locked scan result at `now`, and alerts
    /// when Flare has been blind long enough. The first failure that finds
    /// the last good scan 72 hours old only starts the wait.
    public func scanFailed(at now: Date) async {
        // With no output ever known, the watch cannot say how long Flare
        // has been blind, and doubt gives no alarm. A value that cannot be
        // read counts as none, for the same reason.
        guard let lastGoodText = store.string(forKey: Self.lastGoodKey),
            let lastGood = time(forKey: Self.lastGoodKey)
        else { return }
        // The wait of 12 hours starts only when Flare is blind. A failure
        // from before the Mac was off for days would else let the first
        // scan after wake alert at once, with no time to scan again.
        guard now.timeIntervalSince(lastGood) >= Self.blindAfter else { return }
        guard let firstFailure = time(forKey: Self.firstFailureKey) else {
            store.set(text(now), forKey: Self.firstFailureKey)
            return
        }
        guard now.timeIntervalSince(firstFailure) >= Self.blindConfirm,
            store.string(forKey: Self.alertedForKey) != lastGoodText,
            !alerting
        else { return }
        alerting = true
        defer { alerting = false }
        // The alert needs a banner that the person sees, as every
        // notification of Flare (ruling R180); `mayRecord` reads it now, with
        // the limit of the gate (ruling R210). An alert that was not shown
        // is not given: the next failed scan tries again. The engine recorded
        // nothing, so there is nothing to tell in the footer.
        let days = Int(now.timeIntervalSince(lastGood) / (24 * 3600))
        guard await teller.mayRecord() else { return }
        // The read can take up to 10 seconds. An output that came in that
        // time ends the episode, so this alert is no longer true.
        guard store.string(forKey: Self.lastGoodKey) == lastGoodText else { return }
        guard await teller.post(blindNotification(days: days)) else { return }
        store.set(lastGoodText, forKey: Self.alertedForKey)
    }

    /// time reads a stored time, or nil when none is stored or it cannot be
    /// read.
    private func time(forKey key: String) -> Date? {
        guard let text = store.string(forKey: key), let seconds = Double(text) else { return nil }
        return Date(timeIntervalSince1970: seconds)
    }

    /// text gives a time in the stored form, which `time` reads back.
    private func text(_ date: Date) -> String {
        String(date.timeIntervalSince1970)
    }
}
