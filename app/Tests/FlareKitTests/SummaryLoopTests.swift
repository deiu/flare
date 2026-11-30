import Foundation
import Synchronization
import Testing

@testable import FlareKit

// The summary loop runs the daily summary once a day at the chosen time
// (rulings R184, R187 and R180). A wrong branch records a summary that the
// person never sees (the spec's anti-goal), shows it twice, or runs a second
// engine process next to the app's own scan (plan Review Focus 5).

/// ScriptedSummaryRunner gives the summary results that the test lists, one
/// per run, and then `fallback`. It keeps the `record` flag of each run and
/// the number of scans that had started when each run began, so a test can
/// see whether the summary came after a scan. `onRun` runs at the start of
/// each run, so a test can change the world while the summary runs.
private final class ScriptedSummaryRunner: SummaryRunning {
    private let state: Mutex<(results: [SummaryResult], records: [Bool], scansBefore: [Int])>
    private let hook = Mutex<(@MainActor @Sendable () -> Void)?>(nil)
    private let fallback: SummaryResult
    private let scans: ScriptedRunner?

    init(_ results: [SummaryResult], fallback: SummaryResult, scans: ScriptedRunner? = nil) {
        state = Mutex((results, [], []))
        self.fallback = fallback
        self.scans = scans
    }

    /// The number of summaries that ran.
    var calls: Int { state.withLock { $0.records.count } }
    /// The `record` flag of each run.
    var records: [Bool] { state.withLock { $0.records } }
    /// The number of scans that had started when each run began.
    var scansBefore: [Int] { state.withLock { $0.scansBefore } }
    /// What runs at the start of each run.
    var onRun: (@MainActor @Sendable () -> Void)? {
        get { hook.withLock { $0 } }
        set { hook.withLock { $0 = newValue } }
    }

    func summary(record: Bool) async -> SummaryResult {
        let scansSoFar = scans?.calls ?? 0
        if let onRun { await onRun() }
        return state.withLock { s in
            s.records.append(record)
            s.scansBefore.append(scansSoFar)
            return s.results.isEmpty ? fallback : s.results.removeFirst()
        }
    }
}

/// Now is the wall clock of a test; the test moves it by hand.
@MainActor
private final class Now {
    var date: Date
    init(_ date: Date) { self.date = date }
}

/// The calendar of the tests: a zone with daylight saving time.
private func calendar() -> Calendar {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Europe/Bucharest")!
    return calendar
}

/// at gives a local time in the test calendar.
private func at(_ day: Int, _ hour: Int, _ minute: Int = 0, month: Int = 11) -> Date {
    calendar().date(from: DateComponents(year: 2026, month: month, day: day, hour: hour, minute: minute))!
}

/// A due summary with one new item and its banner, as the engine writes it.
private func dueSummary() throws -> SummaryOutput {
    try decodeSummary(Data(
        """
        {"due": true, "weekly": false, "open": 1,
         "new": [{"vuln_id": "CVE-2026-0001", "title": "A flaw used in attacks", "action": "Update Chrome",
                  "finding_keys": ["vuln|chrome|1.0|CVE-2026-0001"]}],
         "banner": {"title": "Daily summary: 1 new problem", "body": "A flaw used in attacks\\nUpdate Chrome", "count": 1}}
        """.utf8))
}

/// A summary with nothing new, which the engine says is not due.
private func quietSummary() throws -> SummaryOutput {
    try decodeSummary(Data(#"{"due": false, "weekly": false, "open": 0, "new": null}"#.utf8))
}

/// A scan output made at `generated`, with no things.
private func output(at generated: Date) throws -> ScanOutput {
    let time = ISO8601DateFormatter().string(from: generated)
    return try decodeScanOutput(Data(#"{"schema": 4, "generated": "\#(time)", "things": []}"#.utf8))
}

/// Rig holds one summary loop and every fake around it.
@MainActor
private struct Rig {
    let now: Now
    let clock = TestClock()
    let notifier: FakeNotifier
    let teller: Teller
    let scans: ScriptedRunner
    let scheduler: Scheduler
    let summaries: ScriptedSummaryRunner
    let presenter = Presenter()
    let store = DictStore()
    let loop: SummaryLoop

    /// init makes a loop at `now`. The last run is stored when given, and
    /// the presenter shows a scan made at `lastScan` when given. The teller
    /// has a clock of its own: its permission timers wait on it forever,
    /// and they must not count as sleeps of the loop.
    init(
        now: Date, lastRun: Date?, lastScan: Date? = nil, permission: NotifyPermission = .allowed,
        summaries results: [SummaryResult] = [], fallback: SummaryResult, scanGate: Gate? = nil,
        scanResult: ScanResult? = nil, scanMayRecord: @escaping @MainActor () async -> Bool = { false },
        display: FakeDisplay? = nil
    ) throws {
        self.now = Now(now)
        notifier = FakeNotifier(permission)
        teller = Teller(notifier: notifier, display: display, clock: TestClock())
        scans = ScriptedRunner([], fallback: try scanResult ?? .output(output(at: now)), gate: scanGate)
        scheduler = Scheduler(runner: scans, clock: TestClock(), mayRecord: scanMayRecord)
        summaries = ScriptedSummaryRunner(results, fallback: fallback, scans: scans)
        if let lastRun {
            store.set(String(lastRun.timeIntervalSince1970), forKey: "summaryLastRun")
        }
        if let lastScan {
            presenter.apply(.output(try output(at: lastScan)), now: now)
        }
        let presenter = presenter
        scheduler.onResult = { result, _, _ in presenter.apply(result, now: Date()) }
        let wall = self.now
        let clock = clock
        loop = SummaryLoop(
            runner: summaries, scheduler: scheduler, teller: teller, presenter: presenter, store: store,
            calendar: calendar(), now: { wall.date }, sleep: { try await clock.sleep(for: $0) })
    }
}

// Ruling R184: the first launch of stage 3 has no last run. The first
// summary comes at the chosen time, not at launch.
@MainActor
@Test func theFirstLaunchWaitsForTheChosenTime() async throws {
    let rig = try Rig(now: at(6, 10), lastRun: nil, lastScan: at(6, 9, 50), fallback: .summary(try dueSummary()))
    await rig.loop.check()
    #expect(rig.summaries.calls == 0)
    rig.now.date = at(7, 8, 59)
    await rig.loop.check()
    #expect(rig.summaries.calls == 0)
    rig.now.date = at(7, 9)
    rig.presenter.apply(.output(try output(at: at(7, 8, 30))), now: rig.now.date)
    await rig.loop.check()
    #expect(rig.summaries.calls == 1)
}

@MainActor
@Test func aDueSummaryRecordsAndPostsOnce() async throws {
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try dueSummary()))
    await rig.loop.check()
    await rig.loop.check()
    #expect(rig.summaries.records == [true])
    #expect(rig.notifier.posted == [try #require(summaryNotification(try dueSummary(), things: []))])
    // A fresh saved scan is used as it is: no scan ran for the summary.
    #expect(rig.scans.calls == 0)
    #expect(rig.presenter.screen.footerError == nil)
}

// R735: a summary that falls due in a maintenance wake, with the display
// asleep, would reach only the Notification Center list. The engine does not
// run, so nothing is recorded and the day does not count; the display wake
// runs it after the catch up scan, and its banner shows.
@MainActor
@Test func aDueSummaryWaitsForTheDisplayToWake() async throws {
    let display = FakeDisplay(awake: false)
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try dueSummary()),
        display: display)
    await rig.loop.check()
    #expect(rig.summaries.calls == 0)
    #expect(rig.store.string(forKey: "summaryLastRun") == String(at(5, 9).timeIntervalSince1970))

    display.isAwake = true
    await displayWoke(teller: rig.teller, scans: rig.scheduler, summary: rig.loop.check, summaryBusy: { false }, sleep: { _ in })
    #expect(rig.summaries.records == [true])
    #expect(rig.summaries.scansBefore == [1], "the summary did not wait for the catch up scan")
    #expect(rig.notifier.posted.count == 1)
}

// R735: the engine recorded the summary, and the display went to sleep while
// it ran. The summary is not lost: the day counts, the footer says nothing,
// and the banner posts at the display wake.
@MainActor
@Test func aSummaryRecordedAsTheDisplaySleptPostsAtTheDisplayWake() async throws {
    let display = FakeDisplay(awake: true)
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try dueSummary()),
        display: display)
    rig.summaries.onRun = { display.isAwake = false }
    await rig.loop.check()
    #expect(rig.summaries.records == [true])
    #expect(rig.notifier.posted.isEmpty)
    #expect(rig.presenter.screen.footerError == nil)

    display.isAwake = true
    await displayWoke(teller: rig.teller, scans: rig.scheduler, summary: rig.loop.check, summaryBusy: { false }, sleep: { _ in })
    #expect(rig.notifier.posted == [try #require(summaryNotification(try dueSummary(), things: []))])
    // The day counted when the engine recorded, so the check at the wake
    // runs no second summary.
    #expect(rig.summaries.calls == 1)
}

// Plan Review Focus 5: a Mac that slept through three summary times gets one
// summary at wake, not one per day.
@MainActor
@Test func aMacThatSleptThroughNineGetsOneSummaryAtWake() async throws {
    let rig = try Rig(
        now: at(9, 7, 30), lastRun: at(6, 9), lastScan: at(9, 7), fallback: .summary(try dueSummary()))
    await rig.loop.check()
    await rig.loop.check()
    #expect(rig.summaries.calls == 1)
    #expect(rig.notifier.posted.count == 1)
}

// Plan Review Focus 5: the summary never starts a second engine process next
// to the app's own scan, which would only meet the engine lock.
@MainActor
@Test func theSummaryWaitsForARunningScan() async throws {
    let gate = Gate()
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try dueSummary()),
        scanGate: gate)
    rig.scheduler.scanNow()
    await eventually("the scan to start") { rig.scans.calls == 1 }
    var done = false
    Task {
        await rig.loop.check()
        done = true
    }
    await settle()
    #expect(rig.summaries.calls == 0)
    gate.open()
    await eventually("the summary") { done }
    #expect(rig.summaries.calls == 1)
    #expect(rig.scans.calls == 1)
}

// A scan that waited for the running one starts as its result comes
// (R591); the summary waits for that scan too, so the two never race for
// the engine lock.
@MainActor
@Test func theSummaryWaitsForAQueuedScan() async throws {
    let gate = Gate()
    let second = Gate()
    var asks = 0
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try dueSummary()),
        scanGate: gate,
        scanMayRecord: {
            asks += 1
            if asks == 2 { await second.wait() }
            return false
        })
    rig.scheduler.scanNow()
    await eventually("the scan to start") { rig.scans.calls == 1 }
    rig.scheduler.request(.code)
    var done = false
    Task {
        await rig.loop.check()
        done = true
    }
    await settle()
    gate.open()
    await eventually("the queued scan to start") { asks == 2 }
    await settle()
    #expect(rig.summaries.calls == 0, "the summary ran next to the queued scan")
    second.open()
    await eventually("the summary") { done }
    #expect(rig.summaries.scansBefore == [2])
}

// A last scan more than 24 hours 30 minutes old means a missed scan; the
// summary would tell old news, so a scan runs first. With no scan output at
// all the app does not know how old the saved scan is, so a scan runs too.
// A scan that meets the lock means that another engine process runs, so the
// summary waits for a later check (ruling R218); a failed scan leaves the
// saved scan, and the summary uses it.
@MainActor
@Test(arguments: [
    ("an overdue scan", at(5, 8, 29) as Date?, nil as ScanResult?, [1]),
    ("no scan output", nil, nil, [1]),
    ("an overdue scan that fails", at(5, 8, 29), .failed("boom"), [1]),
    ("an overdue scan that meets the lock", at(5, 8, 29), .locked, []),
])
func anOverdueScanRunsBeforeTheSummary(
    name: String, lastScan: Date?, scanResult: ScanResult?, scansBefore: [Int]
) async throws {
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: lastScan, fallback: .summary(try dueSummary()),
        scanResult: scanResult)
    await rig.loop.check()
    #expect(rig.scans.calls == 1, "\(name)")
    #expect(rig.summaries.scansBefore == scansBefore, "\(name)")
}

// Ruling R214: when the scans fail, the screen stays stale, and each check
// would start a full scan every 15 minutes. The loop asks for one scan per
// safety interval; in between, the summary runs on the saved scan.
@MainActor
@Test func failingScansStartOneScanPerSafetyInterval() async throws {
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), summaries: [], fallback: .failed("no saved scan"),
        scanResult: .failed("The scan took more than 10 minutes"))
    for minute in [0, 15, 30, 45] {
        rig.now.date = at(6, 9, minute)
        await rig.loop.check()
    }
    #expect(rig.scans.calls == 1)
    #expect(rig.summaries.calls == 4)
    rig.now.date = at(7, 8, 59)
    await rig.loop.check()
    #expect(rig.scans.calls == 1)
    rig.now.date = at(7, 9)
    await rig.loop.check()
    #expect(rig.scans.calls == 2)
}

// Ruling R69: a summary with nothing new and no week gone by shows nothing,
// and the day counts as run.
@MainActor
@Test func aSummaryWithNothingNewPostsNothingButCountsAsRun() async throws {
    let rig = try Rig(now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try quietSummary()))
    await rig.loop.check()
    await rig.loop.check()
    #expect(rig.summaries.calls == 1)
    #expect(rig.notifier.posted.isEmpty)
}

// Ruling R180: without permission no summary runs, and the day does not
// count, so a person who allows notifications at 10:00 gets that day's
// summary at the next check.
@MainActor
@Test func noPermissionMeansNoSummaryAndNoRun() async throws {
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), permission: .denied,
        fallback: .summary(try dueSummary()))
    await rig.loop.check()
    #expect(rig.summaries.calls == 0)
    #expect(rig.scans.calls == 0)
    rig.notifier.current = .allowed
    rig.now.date = at(6, 10)
    await rig.loop.check()
    #expect(rig.summaries.calls == 1)
}

@MainActor
@Test func aLockedSummaryTriesAgainAfterFiveMinutes() async throws {
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), summaries: [.locked],
        fallback: .summary(try dueSummary()))
    await rig.loop.check()
    #expect(rig.summaries.calls == 1)
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: .seconds(299))
    await settle()
    #expect(rig.summaries.calls == 1)
    rig.clock.advance(by: .seconds(1))
    await eventually("the retry") { rig.summaries.calls == 2 }
    await eventually("the post") { rig.notifier.posted.count == 1 }
}

// The engine records a due summary before it writes the output, so a
// recording summary that gives no output that the app can read (exit 0 with
// output that cannot be read, an encode error, a timeout late in the run)
// may have recorded. The next check runs it again: the engine then says "not
// due" when it had recorded, and that counts the day. The footer is the only
// word the person gets of the summary that may be lost (ruling R213).
@MainActor
@Test func aRecordedSummaryThatCannotBeReadSaysANotificationMayBeMissed() async throws {
    let unreadable = SummaryResult.failed("Flare could not read the daily summary")
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8),
        summaries: [unreadable, unreadable], fallback: .summary(try quietSummary()))
    // The error of a scan stays in front, because it says what to fix.
    let scanError = "Flare could not read the scan result"
    rig.presenter.apply(.failed(scanError), now: rig.now.date)
    await rig.loop.check()
    // A failed scan says so in short, and its raw text stays for the status
    // view of the panel (R693).
    let footer = try #require(rig.presenter.screen.footerError)
    #expect(footer.hasPrefix(String(Presenter.scanFailedLine.dropLast())))
    #expect(rig.presenter.screen.footerErrorDetail == scanError)
    #expect(footer.hasSuffix(Presenter.mayHaveMissedLine))
    #expect(rig.notifier.posted.isEmpty)
    // A summary that fails again at the next check does not add the line
    // again.
    rig.now.date = at(6, 9, 15)
    await rig.loop.check()
    #expect(rig.presenter.screen.footerError == footer)
    // The engine says "not due" when it had recorded, and the day counts.
    rig.now.date = at(6, 9, 30)
    await rig.loop.check()
    await rig.loop.check()
    #expect(rig.summaries.calls == 3)
}

// Ruling R187 and the summary's own read before the post (as R212 for a
// scan): the engine has recorded the summary, so the day counts as run, and
// the footer says that the person did not see it.
@MainActor
@Test(arguments: ["the post fails", "notifications were turned off during the run"])
func aSummaryThatCannotBeShownCountsAsRunAndSaysSo(name: String) async throws {
    let rig = try Rig(now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try dueSummary()))
    if name == "the post fails" {
        rig.notifier.failPosts = true
    } else {
        // The gate before the run says yes; the read before the post says no.
        let notifier = rig.notifier
        rig.summaries.onRun = { @MainActor in notifier.current = .denied }
    }
    await rig.loop.check()
    await rig.loop.check()
    #expect(rig.summaries.calls == 1, "\(name)")
    #expect(rig.notifier.posted.isEmpty, "\(name)")
    #expect(rig.presenter.screen.footerError == Presenter.notShownLine, "\(name)")
}

// Ruling R180: the gate is read right before the run that records. A scan
// that the summary waits for can take minutes, and a person who turns
// notifications off during it gets no summary, and the day does not count.
@MainActor
@Test func notificationsTurnedOffDuringTheScanMeanNoSummary() async throws {
    let gate = Gate()
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try dueSummary()),
        scanGate: gate)
    rig.scheduler.scanNow()
    await eventually("the scan to start") { rig.scans.calls == 1 }
    var done = false
    Task {
        await rig.loop.check()
        done = true
    }
    await settle()
    rig.notifier.current = .denied
    gate.open()
    await eventually("the check") { done }
    #expect(rig.summaries.calls == 0)
    rig.notifier.current = .allowed
    await rig.loop.check()
    #expect(rig.summaries.calls == 1)
}

// Ruling R184: the loop sleeps at most 15 minutes, so a summary time that
// comes while it sleeps (the person changed the time, or the time zone or
// the clock moved) runs within 15 minutes.
@MainActor
@Test func theLoopChecksAgainWithinFifteenMinutes() async throws {
    let rig = try Rig(
        now: at(6, 10), lastRun: at(6, 9), lastScan: at(6, 9, 50), fallback: .summary(try dueSummary()))
    rig.loop.start()
    await rig.clock.waitForSleepers(1)
    #expect(rig.summaries.calls == 0)
    // The stored time moves to 10:05 with no call of timeChanged, as a
    // summary time that a clock change brings near; the loop sleeps 15
    // minutes from 10:00, since the next 9:00 is a day away. (A change in
    // the Settings window goes through timeChanged and ruling R237.)
    SummaryTime(hour: 10, minute: 5).save(to: rig.store)
    rig.now.date = at(6, 10, 14)
    rig.clock.advance(by: .seconds(14 * 60 + 59))
    await settle()
    #expect(rig.summaries.calls == 0)
    rig.now.date = at(6, 10, 15)
    rig.clock.advance(by: .seconds(1))
    await eventually("the check after the sleep") { rig.summaries.calls == 1 }
}

// Task 14: the person changes the time in the Settings window, and the
// running loop reads it after a grace of 2 seconds (timeChanged), with no
// restart. Here the day had no summary yet, and the new time has passed, so
// the summary runs then.
@MainActor
@Test func aNewTimeBeforeNowMakesTodaysSummaryDue() async throws {
    let rig = try Rig(
        now: at(6, 10), lastRun: at(5, 18), lastScan: at(6, 9, 50), fallback: .summary(try dueSummary()))
    SummaryTime(hour: 18, minute: 0).save(to: rig.store)
    rig.loop.start()
    await rig.clock.waitForSleepers(1)
    #expect(rig.summaries.calls == 0)
    SummaryTime(hour: 8, minute: 0).save(to: rig.store)
    rig.loop.timeChanged()
    await rig.clock.waitForSleepers(2)
    rig.clock.advance(by: SummaryLoop.timeChangeGrace)
    await eventually("the summary at the new time") { rig.summaries.calls == 1 }
}

// Ruling R237: today's summary ran at 9:00, and at 10:00 the person moves
// the time. A time that has passed today, and a time later today, both wait
// for tomorrow: one summary a day (R69, R184).
@MainActor
@Test(arguments: [("a time that has passed", 9, 30), ("a time later today", 11, 0)])
func aNewTimeAfterTodaysRunWaitsForTomorrow(name: String, hour: Int, minute: Int) async throws {
    let rig = try Rig(
        now: at(6, 10), lastRun: at(6, 9), lastScan: at(6, 9, 50), fallback: .summary(try dueSummary()))
    SummaryTime(hour: hour, minute: minute).save(to: rig.store)
    rig.loop.timeChanged()
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: SummaryLoop.timeChangeGrace)
    await settle()
    await rig.loop.check()
    rig.now.date = at(6, 11)
    rig.presenter.apply(.output(try output(at: at(6, 10, 50))), now: rig.now.date)
    await rig.loop.check()
    #expect(rig.summaries.calls == 0, "\(name)")
    rig.now.date = at(7, hour, minute)
    rig.presenter.apply(.output(try output(at: at(7, hour, minute).addingTimeInterval(-600))), now: rig.now.date)
    await rig.loop.check()
    #expect(rig.summaries.calls == 1, "\(name)")
}

// The time picker sends a value for each typed digit and each arrow step.
// A value on the way (here 01:30, before now) must not start the summary
// that records: only the time that stays for 2 seconds counts.
@MainActor
@Test func aTimeOnTheWayToTheChosenOneRunsNoSummary() async throws {
    let rig = try Rig(
        now: at(6, 10), lastRun: at(5, 18, 30), lastScan: at(6, 9, 50), fallback: .summary(try dueSummary()))
    SummaryTime(hour: 18, minute: 0).save(to: rig.store)
    rig.loop.start()
    await rig.clock.waitForSleepers(1)
    SummaryTime(hour: 1, minute: 30).save(to: rig.store)
    rig.loop.timeChanged()
    await settle()
    SummaryTime(hour: 18, minute: 30).save(to: rig.store)
    rig.loop.timeChanged()
    await settle()
    rig.clock.advance(by: SummaryLoop.timeChangeGrace)
    await settle()
    #expect(rig.summaries.calls == 0)
}

// A new time later today moves the loop's sleep: the loop slept up to 15
// minutes for the old time, and now wakes at the new time, so the person who
// sets the time a few minutes ahead gets the summary at that time, not up to
// 15 minutes later.
@MainActor
@Test func aNewTimeLaterTodayMovesTheNextCheckToIt() async throws {
    let rig = try Rig(
        now: at(6, 14), lastRun: at(5, 15), lastScan: at(6, 13, 50), fallback: .summary(try dueSummary()))
    SummaryTime(hour: 15, minute: 0).save(to: rig.store)
    rig.loop.start()
    await rig.clock.waitForSleepers(1)
    SummaryTime(hour: 14, minute: 5).save(to: rig.store)
    rig.loop.timeChanged()
    await rig.clock.waitForSleepers(2)
    rig.clock.advance(by: SummaryLoop.timeChangeGrace)
    await settle()
    #expect(rig.summaries.calls == 0)
    rig.now.date = at(6, 14, 5)
    rig.clock.advance(by: .seconds(5 * 60))
    await eventually("the summary at the new time") { rig.summaries.calls == 1 }
}

// Ruling R571: the click on a daily summary of one Docker flaw opens the
// entry that holds it. The output holds the entry only inside the group
// thing, so the loop must give the summary every thing, entries included.
@MainActor
@Test func aSummaryOfADockerFlawOpensItsEntry() async throws {
    let rig = try Rig(now: at(6, 9), lastRun: at(5, 9), fallback: .summary(try dueSummary()))
    let key = "vuln|chrome|1.0|CVE-2026-0001"
    let thing = { (id: String, kind: String, extra: String) in
        """
        {"id": "\(id)", "place": "mac", "kind": "\(kind)", "name": "\(id)", "location": "", "when": "today",
         "reason": {"code": "critical", "label": "Critical"}, "not_sure": false,
         "effort": {"code": "pull", "label": "Pull"}, "action": {"type": "pull", "title": "Pull"},
         "flaws": 1, "critical": 1, "finding_keys": ["\(key)"]\(extra)}
        """
    }
    let entry = thing("docker|containers|web:1", "docker_entry", "")
    let group = thing("docker", "docker", #", "docker": {"containers": [\#(entry)]}"#)
    let time = ISO8601DateFormatter().string(from: at(6, 8))
    rig.presenter.apply(
        .output(try decodeScanOutput(Data(#"{"schema": 4, "generated": "\#(time)", "things": [\#(group)]}"#.utf8))),
        now: rig.now.date)
    await rig.loop.check()
    #expect(rig.notifier.posted.map(\.thingID) == ["docker|containers|web:1"])
}

// R669: with Flare's switch "Notifications" off, the due summary does not
// run, so the engine records nothing and nothing shows, and the day does not
// count. Turned on again, the next check runs that day's summary, as after
// a change of the macOS permission (R180).
@MainActor
@Test func theSwitchOffHoldsTheSummaryUntilItIsOnAgain() async throws {
    let rig = try Rig(
        now: at(6, 9), lastRun: at(5, 9), lastScan: at(6, 8), fallback: .summary(try dueSummary()))
    rig.teller.setSwitch(false)
    await rig.loop.check()
    #expect(rig.summaries.calls == 0)
    #expect(rig.notifier.posted.isEmpty)
    #expect(rig.store.string(forKey: "summaryLastRun") == String(at(5, 9).timeIntervalSince1970))

    rig.teller.setSwitch(true)
    await rig.loop.check()
    #expect(rig.summaries.records == [true])
    #expect(rig.notifier.posted == [try #require(summaryNotification(try dueSummary(), things: []))])
}
