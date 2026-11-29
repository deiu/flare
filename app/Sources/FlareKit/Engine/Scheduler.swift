import Foundation

// When the app scans (event scans design, sections 1 and 2): when it starts,
// when something changes (the feed, an app, a repo, Docker), when the person
// clicks "Scan now", and once a day as a safety scan for an event that was
// missed. The 4 hour timer of app stages design section 4 is gone (R593).
// One scan runs at a time, because a second engine process would only meet
// the engine lock, and at most one more waits for it, so a burst of changes
// never gives a storm of scans (spec 2, anti-goals). A check of one thing
// (check again design, section 5) is a scan of one area that queues beside
// the full scans and never runs at the same time as one (R673).

/// ScanRequesting is the part of the scheduler that the event watch uses: it
/// asks for scans and reads whether one runs. A protocol, so that the tests
/// of the event watch can give a fake.
@MainActor
public protocol ScanRequesting: AnyObject {
    /// True from the start of a scan until the scheduler is done with its
    /// result.
    var isScanning: Bool { get }
    /// True from a failed scan until a scan ends without failure. While it
    /// is true, the safety wait of R593 brings the next scan, so the feed
    /// check asks for none (R595 as narrowed by the final review).
    var lastScanFailed: Bool { get }
    /// request asks for a scan now, or after the running one.
    func request(_ reason: ScanReason)
    /// event asks for a scan after the quiet time with no new event.
    func event(_ reason: ScanReason)
}

/// CheckRequesting is the part of the scheduler that a check of one thing
/// uses. A protocol, so that the tests of the checks can give a fake.
@MainActor
public protocol CheckRequesting: AnyObject {
    /// check scans `area` and gives the result of the run that answers this
    /// check: a check of that area, or a full scan that covers it (R673).
    func check(_ area: ScanArea) async -> ScanResult
}

/// Scheduler decides when the app runs a scan and gives each result to
/// `onResult`. It runs on the main actor, because the views read its results
/// there.
@MainActor
public final class Scheduler: ScanRequesting, CheckRequesting {
    /// onResult gets the result of every scan, on the main actor, whether
    /// that scan was asked to record its notifications as sent (the answer
    /// of `mayRecord`), and the reasons of the scan (R592). A locked scan
    /// recorded nothing. A scan with no output that the app can read (a
    /// failed or "needs update" result) can have recorded with the flag set,
    /// and the app cannot show what it recorded. Only an `.output` result
    /// can be posted, and only when its scan was asked to record: the banner
    /// of a scan that records no notification was never recorded, so posting it would tell the person
    /// again at the next scan.
    public var onResult: (ScanResult, _ recorded: Bool, _ reasons: Set<ScanReason>) -> Void = { _, _, _ in }

    /// afterResult runs after `onResult`, and the scheduler waits for it
    /// before it gives the result to the waiters of `scanResult` and starts
    /// the next scan (R591). The app sets it to the end of the pending
    /// ignores, whose mark writes waited for this scan to end: a next scan
    /// that started at once would take the engine lock from them.
    public var afterResult: @MainActor (ScanResult) async -> Void = { _ in }

    /// onScanStart is called when a scan starts, on the main actor, for
    /// every scan the scheduler runs, with the reasons of that scan. The
    /// header shows that a scan runs from this call until `onResult`, but
    /// not for a check, whose action bar says "Checking…" (R673); the pending
    /// ignores need the start of every scan, a check too (R547).
    public var onScanStart: (Set<ScanReason>) -> Void = { _ in }

    /// safetyInterval is the time from the start of a scan to the next
    /// safety scan (R593). The status line counts a scan as missed from it
    /// (`scanIsOverdue`), so both rules read the same value (R594).
    nonisolated public static let safetyInterval: Duration = .seconds(24 * 3600)

    /// quietTime is the time with no new event after which a burst of events
    /// gives its one scan (spec 2), and the time after a wake that a passed
    /// deadline waits for the network (R593).
    nonisolated public static let quietTime: Duration = .seconds(60)

    /// failedRetry is the safety wait after a scan that failed, once in a
    /// row (R593): a sync that failed at wake, before the network was up,
    /// is tried again soon, but a broken engine does not scan every 30
    /// minutes.
    nonisolated static let failedRetry: Duration = .seconds(1800)

    /// True from the start of a scan until the scheduler is done with its
    /// result: after `afterResult` and the waiters of `scanResult`, and on
    /// through a pending scan that starts then. The daily summary reads it to
    /// wait for a running scan rather than start a second engine process.
    public var isScanning: Bool { scanning }

    /// True from a failed scan (`.failed`) until a scan ends with an output
    /// or "needs update". A locked scan never ran, so it leaves the flag as
    /// it is (R602). A scan that fails before its sync records no seq, so
    /// the host's feed stays newer: the feed check reads this flag, so that
    /// failing scans cannot start one scan every 30 minutes through it.
    public private(set) var lastScanFailed = false

    /// True while a retry after a locked scan waits for its time. Only the
    /// tests read it: it shows whether a retry follows a result.
    private(set) var retryPending = false

    private let runner: any ScanRunning
    // The clock is kept as two closures, its time since the scheduler was
    // made and a sleep until such a time, so that the class needs no generic
    // parameter for the clock type. woke() needs the time to tell whether a
    // deadline has passed.
    private let elapsed: @Sendable () -> Duration
    private let sleepUntil: @Sendable (Duration) async throws -> Void
    private let every: Duration
    private let quiet: Duration
    private let lockedRetry: Duration
    private let mayRecord: @MainActor () async -> Bool
    private var scanning = false
    private var started = false
    /// The reasons of the one scan that waits for the running scan; nil when
    /// none waits.
    private var pending: Set<ScanReason>?
    /// The reasons of the locked scans that the waiting retry runs again.
    private var retryReasons: Set<ScanReason> = []
    /// True after a failed scan until a scan ends without failure or the
    /// retry itself fails: the safety wait then ends at most 30 minutes
    /// after that failure, and a scan that starts in between does not move
    /// it later (R593 as revised in the Task 4 review).
    private var retryOwed = false
    /// True when the owed retry's wait has ended and the next scan to start
    /// is that retry, so that only its own failure counts as the second
    /// failure in a row.
    private var retryDue = false
    /// The reasons of the events of the burst that the quiet time waits for.
    private var gathered: Set<ScanReason> = []
    private var quietTask: Task<Void, Never>?
    private var dailyTask: Task<Void, Never>?
    /// The end of the safety wait, as a time on `elapsed`; nil when no safety
    /// wait runs.
    private var dailyDeadline: Duration?
    /// The callers of scanResult that wait for the running full scan, or,
    /// while a check runs, for the full scan that waits behind it.
    private var waiters: [CheckedContinuation<ScanResult, Never>] = []
    /// The callers of check that wait for a run to start, by area. A run
    /// takes the callers that it answers when it starts, so a check asked
    /// while a scan runs is answered by a later run, which can see a fix
    /// made just before the press (R673).
    private var checkWaiters: [ScanArea: [CheckedContinuation<ScanResult, Never>]] = [:]
    /// True from the start of a check run until the scheduler is done with
    /// its result. "Scan now" and scanResult read it, because a check covers
    /// one area only.
    private var checking = false
    /// The callers of untilIdle that wait for the scheduler to have no run.
    /// A list of its own, because the waiters of scanResult get a result and
    /// adding one can start a scan, which untilIdle must never do.
    private var idleWaiters: [CheckedContinuation<Void, Never>] = []

    /// Makes a scheduler that scans with `runner` on `clock`: a safety scan
    /// `every` after the start of the last scan, and one scan for a burst of
    /// events after `quiet` with no new event. After each locked scan (exit
    /// code 3), it tries again after `lockedRetry`. `mayRecord` says whether
    /// a scan may record its notifications as sent: true only when macOS lets
    /// the app show them at that moment as banners that the person can see
    /// (rulings R180 and R735). The default says no,
    /// so a scheduler that is given no gate records no notification, and its
    /// scans keep their state (R670). The app gives `ContinuousClock`, which
    /// counts the time that the Mac sleeps, so a day of sleep counts as a day
    /// (R593).
    public init(
        runner: some ScanRunning, clock: some Clock<Duration>, every: Duration = Scheduler.safetyInterval,
        quiet: Duration = Scheduler.quietTime, lockedRetry: Duration = .seconds(300),
        mayRecord: @escaping @MainActor () async -> Bool = { false }
    ) {
        self.runner = runner
        let origin = clock.now
        self.elapsed = { origin.duration(to: clock.now) }
        self.sleepUntil = { try await clock.sleep(until: origin.advanced(by: $0), tolerance: nil) }
        self.every = every
        self.quiet = quiet
        self.lockedRetry = lockedRetry
        self.mayRecord = mayRecord
    }

    /// start runs the scan at launch: the app cannot know what changed while
    /// it did not run, and FSEvents does not replay old events (R593). A
    /// second call does nothing.
    public func start() {
        guard !started else { return }
        started = true
        request([.launch])
    }

    /// scanNow starts a scan, unless a scan runs; then it does nothing, as
    /// before the queue (R590): a click while a scan runs gets that scan's
    /// fresh result. A check covers one area only, so a click during a check
    /// asks for a full scan after it (R673).
    public func scanNow() {
        if checking {
            request([.scanNow])
            return
        }
        // The flag is set here, before the task starts, so that two clicks
        // in one turn of the main actor start one scan.
        guard !scanning else { return }
        launch([.scanNow])
    }

    /// request starts a scan at once when none runs; else the reason joins
    /// the one scan that waits for the running scan (R590). The feed check,
    /// a folder change and a Show again use it: their change is whole, so
    /// they need no quiet time.
    public func request(_ reason: ScanReason) {
        request([reason])
    }

    /// event adds the reason to the burst and starts the quiet time again;
    /// when the quiet time passes with no new event, the burst asks for one
    /// scan with every reason it gathered (R590). File and Docker events use
    /// it, because an install or an `npm install` writes for many seconds.
    public func event(_ reason: ScanReason) {
        gathered.insert(reason)
        waitQuiet(until: elapsed() + quiet)
    }

    /// woke is called when the Mac wakes. A wait counts the time asleep, so
    /// its deadline can pass during sleep and end at wake, before the network
    /// is up. A quiet time that waits starts again, so its burst ends a quiet
    /// time after the wake, and a safety wait whose deadline has passed moves
    /// to the quiet time after the wake; a safety wait still in the future
    /// keeps its time. A wait that already ended started its scan, and a
    /// scan that failed for want of the network is tried again after 30
    /// minutes (R593).
    public func woke() {
        let now = elapsed()
        if quietTask != nil {
            waitQuiet(until: now + quiet)
        }
        if let deadline = dailyDeadline, deadline <= now {
            waitDaily(until: now + quiet)
        }
    }

    /// scanResult gives the result of the running scan, or starts one, as
    /// "Scan now" does, and gives its result. The daily summary calls it, so
    /// that it never runs a second engine process next to the app's own
    /// scan, which would only meet the engine lock. During a check it asks
    /// for a full scan and gives that scan's result, because the summary
    /// reads the whole saved scan and a check scanned one area (R673).
    public func scanResult() async -> ScanResult {
        await withCheckedContinuation { continuation in
            // The waiter is added before a scan can end: both run on the
            // main actor, and the scan starts in a task of its own.
            waiters.append(continuation)
            if checking {
                request([.summary])
            } else if !scanning {
                launch([.summary])
            }
        }
    }

    /// check runs a scan of `area` with the reason `checkAgain` when no scan
    /// runs, and gives its result. While a scan runs it waits: a full scan
    /// that waits runs next and answers it, else the checks run one area at
    /// a time (R673).
    public func check(_ area: ScanArea) async -> ScanResult {
        await withCheckedContinuation { continuation in
            checkWaiters[area, default: []].append(continuation)
            // With no scan running, no full scan waits either, so the next
            // run is this check.
            if !scanning { runNext() }
        }
    }

    /// untilIdle returns once no scan or check runs and none waits, at once
    /// when the scheduler is idle. The welcome window calls it after its
    /// folder change met the engine lock, so it can send the change again
    /// when the first scan ends (welcome design, section 7). It never starts
    /// a run, because a run of its own would take the lock again. It waits
    /// through `afterResult`, whose mark writes take the lock too, and
    /// through the pending scan and the checks that follow, because each
    /// takes the lock in turn. It does not wait for a timer (the quiet time,
    /// the safety wait, the retry after a locked scan): none of them is a
    /// run until it ends, and a wait for the safety scan would be a day. It
    /// knows nothing of another process that holds the lock, such as a
    /// terminal or an agent's scan, so a caller that meets the lock again
    /// must bound its tries.
    public func untilIdle() async {
        // A loop and not one wait: a caller of scanResult or check that
        // goes on at the same idle point can start a new run before this
        // caller gets its turn on the main actor.
        while scanning {
            await withCheckedContinuation { idleWaiters.append($0) }
        }
    }

    /// request starts a scan with `reasons`, or joins them to the pending
    /// scan when one runs. Only one scan waits, whatever the number of
    /// requests (spec 2, anti-goals).
    private func request(_ reasons: Set<ScanReason>) {
        if scanning {
            pending = (pending ?? []).union(reasons)
            return
        }
        launch(reasons)
    }

    /// launch marks a full scan as running and runs it in a task of its
    /// own. The waits only call request, so no scan runs in a task that a
    /// later event or wake cancels. A full scan covers every area, so it
    /// answers every check that waits (R673).
    private func launch(_ reasons: Set<ScanReason>) {
        scanning = true
        checking = false
        let checks = ScanArea.allCases.flatMap { checkWaiters[$0] ?? [] }
        checkWaiters = [:]
        Task { await perform(reasons, area: nil, answering: checks) }
    }

    /// launchCheck marks a check of `area` as running and runs it in a task
    /// of its own. It answers the checks of that area that wait now.
    private func launchCheck(_ area: ScanArea) {
        scanning = true
        checking = true
        let checks = checkWaiters.removeValue(forKey: area) ?? []
        Task { await perform([.checkAgain], area: area, answering: checks) }
    }

    /// runNext starts what waits once no scan runs: the full scan that waits
    /// first, because it answers every check too, then the checks in the
    /// order of `ScanArea` (R673); else the scheduler is idle.
    private func runNext() {
        if let next = pending {
            pending = nil
            launch(next)
        } else if let area = ScanArea.allCases.first(where: { checkWaiters[$0] != nil }) {
            launchCheck(area)
        } else {
            scanning = false
            checking = false
            // This is the one point where the scheduler becomes idle: the
            // pending scan and the waiting checks start above while
            // `scanning` stays true.
            let idle = idleWaiters
            idleWaiters = []
            for waiter in idle { waiter.resume() }
        }
    }

    /// waitQuiet ends the quiet time at `deadline` in place of any earlier
    /// one.
    private func waitQuiet(until deadline: Duration) {
        quietTask?.cancel()
        // The waits hold the scheduler weakly, so a scheduler that nobody
        // keeps (a test's) is not held for a day by its own wait.
        quietTask = Task { [weak self, sleepUntil] in
            do { try await sleepUntil(deadline) } catch { return }
            // A cancel that comes after the clock ended the sleep, but before
            // this task ran on, throws nothing; the wait that replaced this
            // one decides.
            guard !Task.isCancelled, let self else { return }
            quietTask = nil
            let reasons = gathered
            gathered = []
            request(reasons)
        }
    }

    /// waitDaily ends the safety wait at `deadline` in place of any earlier
    /// one.
    private func waitDaily(until deadline: Duration) {
        dailyTask?.cancel()
        dailyDeadline = deadline
        dailyTask = Task { [weak self, sleepUntil] in
            do { try await sleepUntil(deadline) } catch { return }
            // As in waitQuiet: a wait that woke() replaced must not scan.
            guard !Task.isCancelled, let self else { return }
            dailyTask = nil
            dailyDeadline = nil
            if retryOwed { retryDue = true }
            request([.daily])
        }
    }

    /// perform runs the scan that launch or launchCheck marked and gives its
    /// result to `onResult` and to the callers that it answers. `area` is
    /// the area of a check, nil for a full scan.
    private func perform(
        _ reasons: Set<ScanReason>, area: ScanArea?, answering checks: [CheckedContinuation<ScanResult, Never>]
    ) async {
        // Every path to a scan passes here, and only after launch, so a
        // click that starts no scan never shows a scan that runs.
        onScanStart(reasons)
        // The safety scan comes a day after the start of the last scan of
        // any kind, so a day with event scans gives no extra scan (R593).
        // While a retry is owed, a scan start never moves the deadline
        // later: at wake a queued scan right behind a failed one most often
        // fails too, for want of the network. A check scans one area, so it
        // neither moves the safety scan nor takes the place of the owed
        // retry (R673).
        let start = elapsed()
        var isRetry = false
        if area == nil {
            isRetry = retryDue
            retryDue = false
            if !retryOwed {
                waitDaily(until: start + every)
            }
        }
        // The gate is asked for each scan and its answer is never kept: the
        // person can turn notifications off at any time (ruling R180).
        let record = await mayRecord()
        let result = await runner.scan(record: record, area: area)
        switch result {
        case _ where area != nil:
            // The person waits in the pane of a check and can press again,
            // so a locked check is not tried again, and the result of a
            // check shows only in its pane: it changes neither the retry
            // state nor `lastScanFailed`, which the full scans keep (R673).
            break
        case .locked:
            // Another engine process holds the lock: try again after
            // lockedRetry (app stages design, section 3), after every locked
            // result and with no cap. The lock is held only while that
            // process runs, and the footer says "Flare tries again in 5
            // minutes", which must stay true. The retry runs the scan that
            // was asked for, so it keeps its reasons (R590). A retry that
            // already waits is not doubled; it takes these reasons too. A
            // result that is not locked schedules no new retry, so it ends
            // the chain; a retry that already waits still runs once, which
            // costs one extra scan.
            retryReasons.formUnion(reasons)
            if !retryPending {
                retryPending = true
                Task { [weak self, sleepUntil, elapsed, lockedRetry] in
                    do { try await sleepUntil(elapsed() + lockedRetry) } catch { return }
                    guard let self else { return }
                    retryPending = false
                    let again = retryReasons
                    retryReasons = []
                    request(again)
                }
            }
            // The owed retry that met the lock is still the retry, so the
            // next scan to start takes its place.
            if isRetry { retryDue = true }
        case .failed:
            // A locked scan never ran, so it neither counts as a failure nor
            // ends a row of them. Only the failure of the owed retry itself
            // is the second in a row; it waits the whole day, so a broken
            // engine does not scan every 30 minutes. A scan that failed
            // between the first failure and the retry leaves the retry as
            // it is.
            lastScanFailed = true
            if isRetry && retryOwed {
                retryOwed = false
                waitDaily(until: start + every)
            } else if !retryOwed {
                retryOwed = true
                waitDaily(until: elapsed() + Self.failedRetry)
            }
        case .output, .needsUpdate:
            // A scan that ends without failure pays the retry, and the daily
            // wait starts from it.
            lastScanFailed = false
            if retryOwed {
                retryOwed = false
                retryDue = false
                waitDaily(until: start + every)
            }
        }
        // The retry state is set before onResult, so that a reader of the
        // result sees whether a retry follows.
        onResult(result, record, reasons)
        await afterResult(result)
        // From here to the end nothing waits, so no request can come
        // between the waiters and the pending scan. The waiters are taken
        // only now, so a scanResult call made while afterResult ran gets
        // this result and does not wait for the next scan. They go on after
        // onResult, so the panel already shows the result. The waiters of
        // scanResult never get a check's result: they wait for the full scan
        // that they asked for.
        if area == nil {
            let waiting = waiters
            waiters = []
            for waiter in waiting { waiter.resume(returning: result) }
        }
        for check in checks { check.resume(returning: result) }
        runNext()
    }
}
