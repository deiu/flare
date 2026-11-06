import Foundation

// The daily summary (app stages 3 and 4 plan, Task 6; rulings R69, R184 and
// R187). The engine decides what the summary holds and records it as shown
// (`flare-engine summary --record`); the app decides when it runs, because
// only the app knows the time that the person chose, and posts its banner.

/// SummaryLoop runs the daily summary once a day, at the chosen time or at
/// the first check after it. It runs on the main actor, because it reads the
/// scheduler, the presenter and the teller there.
@MainActor
public final class SummaryLoop {
    /// checkEvery is the longest sleep between two checks, so a change of
    /// the summary time, of the time zone or of the clock is seen within 15
    /// minutes (ruling R184).
    nonisolated static let checkEvery: TimeInterval = 15 * 60

    /// lockedRetry is the wait after a summary that met the engine lock, as
    /// for a scan (app stages design, section 3).
    nonisolated static let lockedRetry: Duration = .seconds(300)

    /// The key of the last run in the app's UserDefaults: the seconds since
    /// 1970, as text.
    static let lastRunKey = "summaryLastRun"

    private let runner: any SummaryRunning
    private let scheduler: Scheduler
    private let teller: Teller
    private let presenter: Presenter
    private let store: any ChoiceStore
    private let calendar: Calendar
    private let now: () -> Date
    private let sleep: @Sendable (Duration) async throws -> Void
    private var started = false
    /// True while a check runs. The start loop, a wake and a locked retry
    /// each call check, and two checks side by side would run two summaries.
    private var checking = false
    /// True while a retry after a locked summary waits, so a second locked
    /// result does not add a second retry.
    private var retryPending = false
    /// When the loop last asked for a scan because the scan on screen was
    /// missing or overdue. While it is younger than a regular interval, the
    /// loop asks for no more (ruling R214): when scans fail, each check
    /// would else start a full scan, every 15 minutes.
    private var lastScanAsked: Date?

    /// Makes a loop that runs the summary with `runner`. It waits for the
    /// scans of `scheduler`, asks `teller` whether it may record and posts
    /// through it, reads the scan on screen from `presenter`, and keeps the
    /// time and the last run in `store`. `calendar` gives the wall clock of
    /// the Mac, `now` the time and `sleep` the waits, so a test sets them.
    public init(
        runner: some SummaryRunning, scheduler: Scheduler, teller: Teller, presenter: Presenter,
        store: some ChoiceStore, calendar: Calendar, now: @escaping () -> Date,
        sleep: @escaping @Sendable (Duration) async throws -> Void
    ) {
        self.runner = runner
        self.scheduler = scheduler
        self.teller = teller
        self.presenter = presenter
        self.store = store
        self.calendar = calendar
        self.now = now
        self.sleep = sleep
    }

    /// start checks now, then sleeps until the next summary time, at most 15
    /// minutes, and checks again. A second call does nothing. The app also
    /// calls check when the Mac wakes, because a sleep of the Mac can pass
    /// the summary time.
    public func start() {
        guard !started else { return }
        started = true
        Task { [sleep] in
            while true {
                await check()
                let time = SummaryTime.load(from: store)
                let date = now()
                let untilNext = time.next(after: date, calendar: calendar).timeIntervalSince(date)
                // The floor of one second keeps the loop from spinning when
                // the wall clock and the sleep clock disagree by a moment.
                let wait = max(1, min(untilNext, Self.checkEvery))
                do { try await sleep(.milliseconds(Int64(wait * 1000))) } catch { return }
            }
        }
    }

    /// check runs the summary when it is due and Flare may record it, and
    /// does nothing else. A day counts as run only when the engine answered
    /// with a summary, so a day without permission, or with a failed run,
    /// gets its summary at a later check.
    public func check() async {
        guard !checking else { return }
        checking = true
        defer { checking = false }

        let date = now()
        guard let lastRun = storedLastRun() else {
            // The first launch of stage 3 (ruling R184): the first summary
            // comes at the chosen time, not at launch.
            store.set(String(date.timeIntervalSince1970), forKey: Self.lastRunKey)
            return
        }
        // One summary for all the missed times: a Mac that slept through three
        // summary times gets one at wake (plan Review Focus 5).
        let due = SummaryTime.load(from: store).latest(atOrBefore: date, calendar: calendar)
        guard due > lastRun else { return }
        // Without permission the day does not count, so a person who
        // allows notifications at 10:00 gets that day's summary at the next
        // check (ruling R180). The read comes before a scan is waited for,
        // so a summary that cannot run never starts a scan.
        guard await teller.mayRecord() else { return }

        // The summary reads the saved scan, so it must not run next to the
        // app's own scan: that would only meet the engine lock (plan Review
        // Focus 5). A missed scan would give old news, and with no scan on
        // screen the app cannot tell how old the saved scan is, so a scan
        // runs first then (ruling R214). A failed scan still leaves the
        // saved scan, and the summary uses it.
        let stale = presenter.output == nil || presenter.screen.scanIsOverdue(now: date)
        let askedRecently = lastScanAsked.map {
            date.timeIntervalSince($0) < TimeInterval(Scheduler.regularInterval.components.seconds)
        } ?? false
        // After a scan that the loop asked for in the last regular interval,
        // a stale screen means that the scans fail. The summary then runs
        // on the saved scan at once rather than wait: another scan would
        // most likely fail too, and the day's summary would wait up to 4
        // hours for nothing (ruling R214).
        let askForScan = stale && !askedRecently
        if scheduler.isScanning || askForScan {
            if askForScan { lastScanAsked = date }
            // A scan that met the lock means another engine process runs;
            // a summary now would meet the lock too. The next check, or the
            // retry of the scheduler, does the work (ruling R218).
            if case .locked = await scheduler.scanResult() { return }
            // The scan can take minutes, and the gate must be read right
            // before the run that records (ruling R180).
            guard await teller.mayRecord() else { return }
        }

        switch await runner.summary(record: true) {
        case .summary(let summary):
            // The engine has recorded a due summary, so the day counts as run
            // before the post, and also when the post fails (ruling R187).
            // A summary that the engine says is not due shows nothing and
            // counts too (ruling R69).
            store.set(String(now().timeIntervalSince1970), forKey: Self.lastRunKey)
            guard let content = summaryNotification(summary, things: presenter.output?.things ?? []) else {
                return
            }
            // The run can take a minute, and a person who turned banners off
            // since the gate would get the summary only in the Notification
            // Center list, as for a scan (ruling R212).
            guard await teller.mayRecord(), await teller.post(content) else {
                presenter.summaryNotShown(cause: nil)
                return
            }
        case .locked:
            // Another engine process holds the lock; it is held only while
            // that process runs.
            guard !retryPending else { return }
            retryPending = true
            Task { [sleep] in
                do { try await sleep(Self.lockedRetry) } catch { return }
                retryPending = false
                await check()
            }
        case .failed(let message):
            // The engine records a due summary before it writes its output,
            // so a run that gave nothing that the app can read may have
            // recorded it (ruling R213). The day does not count: the next
            // check runs the summary again, and the engine says "not due"
            // then if it had recorded. The footer is the only word the
            // person gets of a summary that may be lost.
            presenter.summaryNotShown(cause: message)
        }
    }

    /// storedLastRun gives the time of the last summary run, or nil when
    /// none is stored or it cannot be read; the loop then starts again as at
    /// the first launch.
    private func storedLastRun() -> Date? {
        guard let text = store.string(forKey: Self.lastRunKey), let seconds = Double(text) else { return nil }
        return Date(timeIntervalSince1970: seconds)
    }
}
