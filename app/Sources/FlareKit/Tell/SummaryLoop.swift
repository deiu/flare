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

    /// timeChangeGrace is the wait after a change of the summary time
    /// before the loop reads it. The time picker sends a value for each
    /// typed digit and each arrow step, and a value on the way (01:30 on the
    /// way to 18:30) must not start a summary that records.
    nonisolated static let timeChangeGrace: Duration = .seconds(2)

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

    /// isChecking is true while a check runs, which can run `summary
    /// --record`. The display wake reads it, so its catch up scan does not
    /// meet the summary at the engine lock (R735).
    public var isChecking: Bool { checking }
    /// True while a retry after a locked summary waits, so a second locked
    /// result does not add a second retry.
    private var retryPending = false
    /// When the loop last asked for a scan because the scan on screen was
    /// missing or overdue. While it is younger than a safety interval, the
    /// loop asks for no more (ruling R214): when scans fail, each check
    /// would else start a full scan, every 15 minutes.
    private var lastScanAsked: Date?
    /// The sleep of the start loop while it waits for the next check. A
    /// change of the summary time cancels it, so the loop checks at once and
    /// then sleeps until the new time.
    private var nap: Task<Void, any Error>?
    /// True when the summary time changed since the start loop began its
    /// last check, so the loop checks again before it sleeps: the check
    /// that ran may have read the old time.
    private var wakePending = false
    /// The grace after the last change of the summary time; the next
    /// change cancels it and starts a new one.
    private var grace: Task<Void, Never>?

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
    /// the summary time, and when the display wakes, because the gate holds
    /// a summary while the display sleeps (R735).
    public func start() {
        guard !started else { return }
        started = true
        Task { [sleep] in
            while true {
                wakePending = false
                await check()
                if wakePending { continue }
                let time = SummaryTime.load(from: store)
                let date = now()
                let untilNext = time.next(after: date, calendar: calendar).timeIntervalSince(date)
                // The floor of one second keeps the loop from spinning when
                // the wall clock and the sleep clock disagree by a moment.
                let wait = max(1, min(untilNext, Self.checkEvery))
                // The sleep runs in a task of its own, so timeChanged can
                // end it without cancelling a check, whose engine run must
                // not stop half way.
                let nap = Task { try await sleep(.milliseconds(Int64(wait * 1000))) }
                self.nap = nap
                let slept = await nap.result
                self.nap = nil
                // Only timeChanged cancels the sleep. A sleep that fails for
                // another cause would fail again at once, so the loop ends
                // rather than spin.
                if case .failure = slept, !wakePending { return }
            }
        }
    }

    /// timeChanged tells the loop that the person chose a new summary time
    /// (the Settings window, Task 14). After a grace of 2 seconds with no
    /// other change, a running loop checks at once and then sleeps until
    /// the new time, so the change needs no restart and a time a few minutes
    /// ahead is not up to 15 minutes late. A loop that has not started reads
    /// the time when it starts.
    ///
    /// A check that a wake or a locked retry runs at that moment may have
    /// read the old time already. The guard of `check` then skips the
    /// loop's own check, and the new time waits for the next check, at most
    /// 15 minutes. No summary is lost.
    public func timeChanged() {
        grace?.cancel()
        grace = Task { [sleep] in
            do { try await sleep(Self.timeChangeGrace) } catch { return }
            // A change that came while this task waited for the main actor
            // has its own grace.
            guard !Task.isCancelled else { return }
            grace = nil
            applyTimeChange()
        }
    }

    /// applyTimeChange reads the time that the person chose and wakes the
    /// loop.
    ///
    /// Ruling R237: after today's summary, a new time waits for tomorrow,
    /// whether it has passed today or comes later today, so a day never gets
    /// a second summary (R69, R184). `check` alone would run one at once for
    /// a time that has passed after the run, and one at a time later today.
    /// So today counts as run up to the new time of today. "Today's summary"
    /// is the stored last run, which on the day of the first launch is the
    /// marker of R184; a change of the time on that day then waits for
    /// tomorrow too.
    private func applyTimeChange() {
        let date = now()
        if let lastRun = storedLastRun(), calendar.isDate(lastRun, inSameDayAs: date) {
            let time = SummaryTime.load(from: store)
            let todaysTime = time.next(after: calendar.startOfDay(for: date).addingTimeInterval(-1), calendar: calendar)
            if todaysTime > lastRun {
                store.set(String(todaysTime.timeIntervalSince1970), forKey: Self.lastRunKey)
            }
        }
        wakePending = true
        nap?.cancel()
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
            date.timeIntervalSince($0) < TimeInterval(Scheduler.safetyInterval.components.seconds)
        } ?? false
        // After a scan that the loop asked for in the last safety interval,
        // a stale screen means that the scans fail. The summary then runs
        // on the saved scan at once rather than wait: another scan would
        // most likely fail too, and the day's summary would wait up to a
        // day for nothing (rulings R214 and R594).
        let askForScan = stale && !askedRecently
        if scheduler.isScanning || askForScan {
            if askForScan { lastScanAsked = date }
            // A scan that met the lock means another engine process runs;
            // a summary now would meet the lock too. The next check, or the
            // retry of the scheduler, does the work (ruling R218).
            var result = await scheduler.scanResult()
            // A scan that waited for this one starts as this result comes
            // (R591), so the summary waits for it too; else the two would
            // race for the engine lock.
            while scheduler.isScanning {
                result = await scheduler.scanResult()
            }
            if case .locked = result { return }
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
            guard let content = summaryNotification(summary, things: presenter.output?.allThings ?? []) else {
                return
            }
            // The run can take a minute, and a person who turned banners off
            // since the gate would get the summary only in the Notification
            // Center list, as for a scan (ruling R212). A display that went
            // to sleep holds the summary until it wakes, which counts as
            // told (R735).
            guard await teller.tell(content) != .missed else {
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
