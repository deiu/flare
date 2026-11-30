import Foundation
import Testing

@testable import FlareKit

private let oneDay = Duration.seconds(24 * 3600)
private let fiveMinutes = Duration.seconds(300)

// The first part runs a real child process; the time limit makes a runner
// that blocks fail the test instead of hanging it. The limit is 5 minutes and
// not 1, because this test is on the main actor: it waits its turn there
// with every render test, so its time is the time of the whole test run,
// which passed 1 minute when the renders of the two-part panel came.
@MainActor
@Test(.timeLimit(.minutes(5)))
func exitThreeIsLockedAndRetriesEveryFiveMinutes() async throws {
    // Exit code 3 means another engine process runs (the owner's terminal or
    // an agent's scan). It is not an error.
    let engine = try EngineRunner(
        executable: fakeEngine(), killGrace: .seconds(5),
        environment: ["FAKE_STDERR": "flare-engine: another scan runs\n", "FAKE_EXIT": "3"])
    #expect(await engine.scan(record: false).isLocked)

    // The scheduler tries again 5 minutes after each locked result, and the
    // first result that is not locked ends the retries.
    let clock = TestClock()
    let runner = ScriptedRunner([.locked, .locked], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    var results: [ScanResult] = []
    var starts = 0
    scheduler.onResult = { result, _, _ in results.append(result) }
    scheduler.onScanStart = { _ in starts += 1 }
    scheduler.start()
    await eventually("the first scan") { results.count == 1 }
    #expect(scheduler.retryPending)

    for retry in 1...2 {
        // The daily wait and the retry.
        await clock.waitForSleepers(2)
        clock.advance(by: fiveMinutes - .seconds(1))
        await settle()
        #expect(runner.calls == retry, "retry \(retry) came early")
        clock.advance(by: .seconds(1))
        await eventually("retry \(retry)") { results.count == retry + 1 }
    }
    #expect(results.map(\.isLocked) == [true, true, false])
    #expect(!scheduler.retryPending, "an output must end the retries")

    // Only the daily scan comes next, a day after the start of the last
    // scan, the second retry.
    clock.advance(by: oneDay - .seconds(1))
    await settle()
    #expect(runner.calls == 3)
    clock.advance(by: .seconds(1))
    await eventually("the daily scan") { results.count == 4 }
    // The scan at start, both retries and the daily scan each tell the app
    // that a scan starts, so "Scan now" shows that each one runs.
    #expect(starts == 4)
}

@MainActor
@Test func scanNowIsIgnoredWhileAScanRuns() async throws {
    let gate = Gate()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    var results: [ScanResult] = []
    var starts = 0
    scheduler.onResult = { result, _, _ in results.append(result) }
    scheduler.onScanStart = { _ in starts += 1 }
    scheduler.start()
    await eventually("the first scan to start") { runner.calls == 1 }
    // The start comes while the scan runs, before its result.
    #expect(starts == 1)

    // Two engine processes would only meet the engine lock (exit code 3).
    // A click that starts no scan tells the app nothing.
    scheduler.scanNow()
    scheduler.scanNow()
    await settle()
    #expect(runner.calls == 1)
    #expect(starts == 1)

    gate.open()
    await eventually("the first result") { results.count == 1 }
    // After the scan, "Scan now" works again.
    scheduler.scanNow()
    await eventually("the second result") { results.count == 2 }
    #expect(runner.calls == 2)
    #expect(starts == 2)
}

// The person can turn notifications off at any time, so the scheduler asks
// the gate at the start of every scan and never keeps an answer (R180). The
// scan at start, the locked retry and "Scan now" each ask; a scan records
// only with a yes, and onResult says whether it recorded.
@MainActor
@Test func theGateIsAskedAtTheStartOfEveryScan() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner([.locked], fallback: .output(try smallOutput()))
    var answers = [true, false, true]
    let scheduler = Scheduler(runner: runner, clock: clock, mayRecord: { answers.removeFirst() })
    var recorded: [Bool] = []
    scheduler.onResult = { _, record, _ in recorded.append(record) }
    scheduler.start()
    await eventually("the scan at start") { recorded.count == 1 }

    // The daily wait and the locked retry.
    await clock.waitForSleepers(2)
    clock.advance(by: fiveMinutes)
    await eventually("the locked retry") { recorded.count == 2 }

    scheduler.scanNow()
    await eventually("the scan of Scan now") { recorded.count == 3 }
    #expect(recorded == [true, false, true])
    #expect(runner.records == [true, false, true])
}

// The daily summary asks for the result of a scan (Task 6). It must never
// start a second engine process next to a running scan, so a second waiter
// gets the result of the scan that runs.
@MainActor
@Test func scanResultJoinsTheRunningScan() async throws {
    let gate = Gate()
    let runner = ScriptedRunner([.failed("the first scan")], fallback: .failed("a second scan"), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock(), mayRecord: { true })
    var results: [ScanResult] = []
    scheduler.onResult = { result, _, _ in results.append(result) }

    // With no scan running, scanResult starts one, as "Scan now" does.
    let first = Task { await scheduler.scanResult() }
    await eventually("the scan to start") { runner.calls == 1 }
    #expect(scheduler.isScanning)
    let second = Task { await scheduler.scanResult() }
    await settle()

    gate.open()
    #expect(await first.value.failure == "the first scan")
    #expect(await second.value.failure == "the first scan")
    // The scan of scanResult asks the gate, as every other scan does.
    #expect(runner.records == [true])
    // The scan also goes to onResult, so the popover shows it.
    #expect(results.count == 1)
    #expect(!scheduler.isScanning)
}

/// ReasonLog keeps the reasons of each scan that onResult gets, in order.
@MainActor
private final class ReasonLog {
    var scans: [Set<ScanReason>] = []

    func follow(_ scheduler: Scheduler) {
        scheduler.onResult = { [unowned self] _, _, reasons in scans.append(reasons) }
    }
}

// An install, a clone or an `npm install` writes many files over some
// seconds; each write is an event, and the scheduler must give one scan for
// the whole burst, only after 60 seconds with no new event (R590).
@MainActor
@Test func aBurstOfEventsGivesOneScanAfterSixtySecondsOfQuiet() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)

    scheduler.event(.code)
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(30))
    scheduler.event(.code)
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(29))
    scheduler.event(.code)
    await clock.waitForSleepers(1)
    // The first event's 60 seconds ended at 60 and the second's at 90; only
    // the last one counts.
    clock.advance(by: .seconds(59))
    await settle()
    #expect(runner.calls == 0)
    clock.advance(by: .seconds(1))
    await eventually("the scan after the quiet time") { log.scans.count == 1 }
    await settle()
    #expect(runner.calls == 1)
    #expect(log.scans == [[.code]])
}

// Review Focus 2: a burst that starts while a scan runs gives exactly one
// more scan after that scan, with every reason that came meanwhile, never a
// second engine process and never one scan per reason.
@MainActor
@Test func eventsDuringAScanQueueExactlyOneScanWithEveryReason() async throws {
    let clock = TestClock()
    let gate = Gate()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the scan at start") { runner.calls == 1 }

    scheduler.event(.code)
    // The daily wait of the scan at start, and the quiet time.
    await clock.waitForSleepers(2)
    clock.advance(by: .seconds(60))
    await settle()
    scheduler.event(.docker)
    await clock.waitForSleepers(2)
    clock.advance(by: .seconds(60))
    await settle()
    scheduler.request(.folders)
    await settle()
    #expect(runner.calls == 1, "a scan started while another ran")

    gate.open()
    await eventually("the queued scan") { log.scans.count == 2 }
    await settle()
    #expect(runner.calls == 2)
    #expect(log.scans == [[.launch], [.code, .docker, .folders]])
}

// A feed check, a folder change and a Show again need no quiet time: the
// change is already whole. While a scan runs they wait for it, where "Scan
// now" would have dropped them (R590).
@MainActor
@Test func aRequestWhileIdleStartsAtOnceAndWhileScanningWaits() async throws {
    let idle = Scheduler(runner: ScriptedRunner([], fallback: .output(try smallOutput())), clock: TestClock())
    let idleLog = ReasonLog()
    idleLog.follow(idle)
    idle.request(.showAgain)
    await eventually("the scan of the request") { idleLog.scans.count == 1 }
    #expect(idleLog.scans == [[.showAgain]])

    let gate = Gate()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()), gate: gate)
    let busy = Scheduler(runner: runner, clock: TestClock())
    let busyLog = ReasonLog()
    busyLog.follow(busy)
    busy.scanNow()
    await eventually("the scan of Scan now") { runner.calls == 1 }
    busy.request(.showAgain)
    await settle()
    #expect(runner.calls == 1)
    gate.open()
    await eventually("the scan of the request") { busyLog.scans.count == 2 }
    #expect(busyLog.scans == [[.scanNow], [.showAgain]])
}

// The safety scan covers an event that was missed. It comes a day after the
// start of the last scan of any kind, so a day with event scans gives no
// extra scan (R593).
@MainActor
@Test func theSafetyScanComesADayAfterTheLastScanStart() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the scan at start") { log.scans.count == 1 }
    await clock.waitForSleepers(1)
    clock.advance(by: oneDay - .seconds(1))
    await settle()
    #expect(runner.calls == 1)
    clock.advance(by: .seconds(1))
    await eventually("the daily scan") { log.scans.count == 2 }
    #expect(log.scans == [[.launch], [.daily]])

    let laterClock = TestClock()
    let laterRunner = ScriptedRunner([], fallback: .output(try smallOutput()))
    let later = Scheduler(runner: laterRunner, clock: laterClock)
    let laterLog = ReasonLog()
    laterLog.follow(later)
    later.start()
    await eventually("the scan at start") { laterLog.scans.count == 1 }
    await laterClock.waitForSleepers(1)
    laterClock.advance(by: .seconds(10 * 3600))
    later.request(.folders)
    await eventually("the scan of the request") { laterLog.scans.count == 2 }
    await laterClock.waitForSleepers(1)
    // The wait of the scan at start would end here.
    laterClock.advance(by: .seconds(14 * 3600))
    await settle()
    #expect(laterRunner.calls == 2)
    laterClock.advance(by: .seconds(10 * 3600) - .seconds(1))
    await settle()
    #expect(laterRunner.calls == 2)
    laterClock.advance(by: .seconds(1))
    await eventually("the daily scan at 34 hours") { laterLog.scans.count == 3 }
    #expect(laterLog.scans == [[.launch], [.folders], [.daily]])
}

// The retry after a locked scan runs the scan that was asked for, so its
// reasons go with it (R590, R218).
@MainActor
@Test func aLockedRetryKeepsItsReasons() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner([.locked], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.request(.feed)
    await eventually("the locked scan") { log.scans.count == 1 }
    // The daily wait and the retry.
    await clock.waitForSleepers(2)
    clock.advance(by: fiveMinutes - .seconds(1))
    await settle()
    #expect(runner.calls == 1)
    clock.advance(by: .seconds(1))
    await eventually("the retry") { log.scans.count == 2 }
    #expect(log.scans == [[.feed], [.feed]])
}

// Review Focus 3: a scan that fails (for example its sync at wake, before
// the network is up) is tried again after 30 minutes, but only once in a
// row, so a broken engine does not start a scan every 30 minutes (R593).
@MainActor
@Test func aFailedScanBringsTheNextSafetyScanToThirtyMinutesOnce() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner([.failed("no network"), .failed("still broken")], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the failed scan at start") { log.scans.count == 1 }
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(1800) - .seconds(1))
    await settle()
    #expect(runner.calls == 1)
    clock.advance(by: .seconds(1))
    await eventually("the retry after 30 minutes") { log.scans.count == 2 }

    // The second failure in a row waits the whole day.
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(1800))
    await settle()
    #expect(runner.calls == 2)
    clock.advance(by: oneDay - .seconds(1800) - .seconds(1))
    await settle()
    #expect(runner.calls == 2)
    clock.advance(by: .seconds(1))
    await eventually("the daily scan") { log.scans.count == 3 }
    #expect(log.scans == [[.launch], [.daily], [.daily]])
}

// The waits count the time asleep, so a deadline can pass while the Mac
// sleeps and fire at wake, before the network is up. At wake a quiet time
// that waits starts again, and a daily wait whose deadline has passed moves
// to the quiet time after the wake; a daily wait still in the future keeps
// its time (R593).
@MainActor
@Test func wakeMovesAPassedDeadlineToTheQuietTime() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.event(.apps)
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(30))
    scheduler.woke()
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(30))
    await settle()
    #expect(runner.calls == 0, "the quiet time ended before 60 seconds after the wake")
    clock.advance(by: .seconds(29))
    await settle()
    #expect(runner.calls == 0)
    clock.advance(by: .seconds(1))
    await eventually("the scan 60 seconds after the wake") { log.scans.count == 1 }

    // The scan at 90 seconds starts a daily wait that ends a day later.
    await clock.waitForSleepers(1)
    clock.advance(by: oneDay - .seconds(1))
    scheduler.woke()
    clock.advance(by: .seconds(1))
    await eventually("the daily scan that kept its time") { log.scans.count == 2 }

    // A wake after the deadline, before the wait has run on: the clock's
    // sleep has ended, but the scan waits for the quiet time.
    await clock.waitForSleepers(1)
    clock.advance(by: oneDay + .seconds(10))
    scheduler.woke()
    await clock.waitForSleepers(1)
    await settle()
    #expect(runner.calls == 2, "a daily scan started at wake")
    clock.advance(by: .seconds(59))
    await settle()
    #expect(runner.calls == 2)
    clock.advance(by: .seconds(1))
    await eventually("the daily scan after the quiet time") { log.scans.count == 3 }

    // A quiet deadline that passed during sleep, before its wait has run
    // on, also waits for the quiet time after the wake.
    await clock.waitForSleepers(1)
    scheduler.event(.code)
    await clock.waitForSleepers(2)
    clock.advance(by: .seconds(61))
    scheduler.woke()
    await clock.waitForSleepers(2)
    await settle()
    #expect(runner.calls == 3, "a burst scan started at wake")
    clock.advance(by: .seconds(59))
    await settle()
    #expect(runner.calls == 3)
    clock.advance(by: .seconds(1))
    await eventually("the burst scan after the quiet time") { log.scans.count == 4 }
    await settle()
    #expect(runner.calls == 4)
    #expect(log.scans == [[.apps], [.daily], [.daily], [.code]])
}

// Review Focus 1 and R591: the pending ignores write their marks after a
// scan ends, in afterResult. The next scan must not start until those
// writes end, or it takes the engine lock from them; the waiters of
// scanResult get this result, and a Show again from afterResult gives one
// scan after it.
@MainActor
@Test func theNextScanWaitsForTheEndOfAfterResult() async throws {
    let gate = Gate()
    let runner = ScriptedRunner([.failed("the first scan")], fallback: .failed("a later scan"))
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    let log = ReasonLog()
    log.follow(scheduler)
    var ends = 0
    scheduler.afterResult = { [unowned scheduler] _ in
        ends += 1
        guard ends == 1 else { return }
        await gate.wait()
        scheduler.request(.showAgain)
    }
    var earlyResult: ScanResult?
    Task { earlyResult = await scheduler.scanResult() }
    await eventually("the first result") { log.scans.count == 1 }
    scheduler.request(.folders)
    var lateResult: ScanResult?
    Task { lateResult = await scheduler.scanResult() }
    await settle()
    #expect(runner.calls == 1, "a scan started before afterResult ended")
    #expect(scheduler.isScanning)
    #expect(earlyResult == nil, "a waiter went on before afterResult ended")
    #expect(lateResult == nil)

    gate.open()
    await eventually("the waiters of scanResult") { earlyResult != nil && lateResult != nil }
    #expect(earlyResult?.failure == "the first scan")
    #expect(lateResult?.failure == "the first scan")
    await eventually("the queued scan") { log.scans.count == 2 }
    await settle()
    #expect(runner.calls == 2)
    #expect(log.scans == [[.summary], [.folders, .showAgain]])
    #expect(!scheduler.isScanning)
}

// Review Focus 3: at wake the quiet time and a passed daily deadline end
// together, so a failed scan often has a queued scan right behind it, and
// with no network that scan fails too. The retry is still owed 30 minutes
// after the first failure: a scan that starts in between never moves it
// later, and only the failure of the retry itself waits the whole day.
@MainActor
@Test func aQueuedScanAfterAFailureKeepsTheThirtyMinuteRetry() async throws {
    let clock = TestClock()
    let gate = Gate()
    let runner = ScriptedRunner(
        [.failed("no network"), .failed("no network yet")], fallback: .output(try smallOutput()), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the scan at start") { runner.calls == 1 }
    scheduler.request(.code)
    gate.open()
    await eventually("the queued scan") { log.scans.count == 2 }
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(1800) - .seconds(1))
    await settle()
    #expect(runner.calls == 2)
    clock.advance(by: .seconds(1))
    await eventually("the retry 30 minutes after the first failure") { log.scans.count == 3 }
    #expect(log.scans == [[.launch], [.code], [.daily]])

    // The retry gave an output, so the daily wait starts from it again.
    await clock.waitForSleepers(1)
    clock.advance(by: oneDay - .seconds(1))
    await settle()
    #expect(runner.calls == 3)
    clock.advance(by: .seconds(1))
    await eventually("the daily scan") { log.scans.count == 4 }
}

enum FailureRow: String, CaseIterable, Sendable {
    case failed, failedThenLocked, failedThenNeedsUpdate, failedThenOutput, lockedAlone
}

// The feed check asks for no scan while the last scan failed (R595 as
// narrowed by the final review). A locked scan never ran, so it neither
// sets nor clears the flag (R602); a needs-update result ran to its end, so
// it ends a row of failures as an output does.
@MainActor
@Test(arguments: FailureRow.allCases)
func lastScanFailedHoldsFromAFailureToAScanWithNoFailure(row: FailureRow) async throws {
    let results: [ScanResult]
    let want: Bool
    switch row {
    case .failed: (results, want) = ([.failed("broken")], true)
    case .failedThenLocked: (results, want) = ([.failed("broken"), .locked], true)
    case .failedThenNeedsUpdate: (results, want) = ([.failed("broken"), .needsUpdate(schema: 99)], false)
    case .failedThenOutput: (results, want) = ([.failed("broken"), .output(try smallOutput())], false)
    case .lockedAlone: (results, want) = ([.locked], false)
    }
    let runner = ScriptedRunner(results, fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    var count = 0
    scheduler.onResult = { _, _, _ in count += 1 }
    for scan in 1...results.count {
        scheduler.request(.code)
        await eventually("scan \(scan)") { count == scan && !scheduler.isScanning }
    }
    #expect(scheduler.lastScanFailed == want)
}

// A check of one thing scans only the area of that thing, with its own
// reason, so the app can tell its result from a full scan's (R673). It asks
// the gate as every scan does (R669, R670).
@MainActor
@Test func aCheckRunsOneAreaWithItsOwnReason() async throws {
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: TestClock(), mayRecord: { true })
    let log = ReasonLog()
    log.follow(scheduler)
    var starts: [Set<ScanReason>] = []
    scheduler.onScanStart = { starts.append($0) }

    let result = await scheduler.check(.docker)
    #expect(result.output != nil)
    #expect(runner.areas == [.docker])
    #expect(runner.records == [true])
    #expect(log.scans == [[.checkAgain]])
    #expect(starts == [[.checkAgain]])
    #expect(!scheduler.isScanning)
}

// A check and a full scan never run at once (spec 5). A check asked while a
// full scan runs waits for it and then runs, because the full scan started
// before the person pressed and may not see the fix.
@MainActor
@Test func aCheckWaitsForTheRunningScanAndThenRuns() async throws {
    let gate = Gate()
    let runner = ScriptedRunner(
        [.failed("the full scan"), .failed("the check")], fallback: .failed("a later scan"), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the scan at start") { runner.calls == 1 }
    let check = Task { await scheduler.check(.code) }
    await settle()
    #expect(runner.calls == 1, "a check started while a scan ran")

    gate.open()
    #expect(await check.value.failure == "the check")
    #expect(runner.areas == [nil, .code])
    #expect(log.scans == [[.launch], [.checkAgain]])
}

// A full scan covers every area, so a full scan that waits runs first and
// answers the checks that wait with it, with no check run of its own (R673).
@MainActor
@Test func aPendingFullScanAnswersACheck() async throws {
    let gate = Gate()
    let runner = ScriptedRunner(
        [.failed("the scan at start"), .failed("the queued scan")], fallback: .failed("a later scan"), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the scan at start") { runner.calls == 1 }
    scheduler.request(.feed)
    let check = Task { await scheduler.check(.mac) }
    await settle()

    gate.open()
    #expect(await check.value.failure == "the queued scan")
    await settle()
    #expect(runner.areas == [nil, nil])
    // The full scan keeps its own reasons; a check reason would make the app
    // treat a full scan as a check.
    #expect(log.scans == [[.launch], [.feed]])
}

// The checks that wait run one per area, in the order mac, code, docker, and
// each run answers every check of its area that waits (R673).
@MainActor
@Test func twoChecksOfOneAreaShareOneRun() async throws {
    let gate = Gate()
    let runner = ScriptedRunner(
        [.failed("the scan at start"), .failed("the mac check"), .failed("the docker check")],
        fallback: .failed("a later scan"), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the scan at start") { runner.calls == 1 }
    let first = Task { await scheduler.check(.docker) }
    await settle()
    let second = Task { await scheduler.check(.docker) }
    await settle()
    let mac = Task { await scheduler.check(.mac) }
    await settle()

    gate.open()
    #expect(await first.value.failure == "the docker check")
    #expect(await second.value.failure == "the docker check")
    #expect(await mac.value.failure == "the mac check")
    await settle()
    #expect(runner.areas == [nil, .mac, .docker])
    #expect(log.scans == [[.launch], [.checkAgain], [.checkAgain]])
    #expect(!scheduler.isScanning)
}

// The safety scan covers the areas that a check did not scan, so a check
// does not move it: it still comes a day after the last full scan (R673).
@MainActor
@Test func aCheckDoesNotMoveTheSafetyScan() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the scan at start") { log.scans.count == 1 }
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(10 * 3600))
    _ = await scheduler.check(.mac)
    await settle()
    clock.advance(by: .seconds(14 * 3600) - .seconds(1))
    await settle()
    #expect(runner.calls == 2)
    clock.advance(by: .seconds(1))
    await eventually("the daily scan at 24 hours") { log.scans.count == 3 }
    #expect(log.scans == [[.launch], [.checkAgain], [.daily]])
}

// The person waits on the card of a check and can press again, so a locked
// check is not tried again, and a failed check shows only on its card: it
// neither sets the flag that stops the feed check nor brings the safety scan
// to 30 minutes (R673).
@MainActor
@Test func aLockedCheckIsNotTriedAgainAndDoesNotCountAsAFailure() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner(
        [.output(try smallOutput()), .locked, .failed("the check failed")], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    let log = ReasonLog()
    log.follow(scheduler)
    scheduler.start()
    await eventually("the scan at start") { log.scans.count == 1 }
    await clock.waitForSleepers(1)

    #expect(await scheduler.check(.docker).isLocked)
    #expect(!scheduler.retryPending)
    #expect(await scheduler.check(.code).failure == "the check failed")
    #expect(!scheduler.lastScanFailed)
    clock.advance(by: .seconds(1800))
    await settle()
    #expect(runner.calls == 3, "a check was tried again or brought a retry")
    clock.advance(by: oneDay - .seconds(1800))
    await eventually("the daily scan") { log.scans.count == 4 }
    #expect(log.scans == [[.launch], [.checkAgain], [.checkAgain], [.daily]])
}

// "Scan now" during a check is a full scan after it, not a click that does
// nothing: the check covers one area only (R673).
@MainActor
@Test func scanNowDuringACheckQueuesAFullScan() async throws {
    let gate = Gate()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    let log = ReasonLog()
    log.follow(scheduler)
    let check = Task { await scheduler.check(.docker) }
    await eventually("the check to start") { runner.calls == 1 }
    scheduler.scanNow()
    scheduler.scanNow()
    await settle()
    #expect(runner.calls == 1)

    gate.open()
    _ = await check.value
    await eventually("the full scan") { log.scans.count == 2 }
    await settle()
    #expect(runner.areas == [.docker, nil])
    #expect(log.scans == [[.checkAgain], [.scanNow]])
}

// The daily summary reads the whole saved scan, so a scanResult call during
// a check asks for a full scan and gets its result, never the check's
// (R673).
@MainActor
@Test func scanResultDuringACheckWaitsForAFullScan() async throws {
    let gate = Gate()
    let runner = ScriptedRunner(
        [.failed("the check"), .failed("the full scan")], fallback: .failed("a later scan"), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    let log = ReasonLog()
    log.follow(scheduler)
    let check = Task { await scheduler.check(.docker) }
    await eventually("the check to start") { runner.calls == 1 }
    let summary = Task { await scheduler.scanResult() }
    await settle()

    gate.open()
    #expect(await check.value.failure == "the check")
    #expect(await summary.value.failure == "the full scan")
    #expect(runner.areas == [.docker, nil])
    #expect(log.scans == [[.checkAgain], [.summary]])
}

/// checkOutput is an output of a check of Docker: `feedSeq` is the seq of
/// the saved output and `checkSeq` the seq that the check's sync stored.
private func checkOutput(feedSeq: Int64, checkSeq: Int64) throws -> ScanOutput {
    try decodeScanOutput(Data(#"""
        {"schema": 4, "generated": "2026-11-04T12:00:00Z", "things": [], "feed_seq": \#(feedSeq),
         "check": {"area": "docker", "not_checked": {}, "feed_seq": \#(checkSeq)}}
        """#.utf8))
}

enum ResultStepsRow: String, CaseIterable, Sendable {
    case fullScanWithOutput, failedFullScan, checkWithOutput, failedCheck, lockedCheck, checkNeedsUpdate,
        checkSyncedANewerFeed
}

// The app does with a result only the steps that its kind of scan allows
// (R673): a full scan does the four steps of today; a check only shows a
// result it can show, never saves the reasons of the status view, never
// reaches the blind watch or the watch list, and asks for a full scan when
// its sync stored a newer feed than the saved output was scanned with.
@Test(arguments: ResultStepsRow.allCases)
func resultStepsFollowTheKindOfScan(row: ResultStepsRow) throws {
    let full: Set<ScanReason> = [.launch, .feed]
    let check: Set<ScanReason> = [.checkAgain]
    let fourSteps = ResultSteps(
        saveReasons: true, present: true, tellBlind: true, reloadWatch: true, askFeedScan: false)
    let none = ResultSteps(saveReasons: false, present: false, tellBlind: false, reloadWatch: false, askFeedScan: false)
    var presentOnly = none
    presentOnly.present = true
    var presentAndAsk = presentOnly
    presentAndAsk.askFeedScan = true
    let (result, reasons, want): (ScanResult, Set<ScanReason>, ResultSteps)
    switch row {
    case .fullScanWithOutput: (result, reasons, want) = (.output(try smallOutput()), full, fourSteps)
    case .failedFullScan: (result, reasons, want) = (.failed("broken"), full, fourSteps)
    case .checkWithOutput: (result, reasons, want) = (.output(try checkOutput(feedSeq: 7, checkSeq: 7)), check, presentOnly)
    case .failedCheck: (result, reasons, want) = (.failed("broken"), check, none)
    case .lockedCheck: (result, reasons, want) = (.locked, check, none)
    case .checkNeedsUpdate: (result, reasons, want) = (.needsUpdate(schema: 99), check, presentOnly)
    case .checkSyncedANewerFeed:
        (result, reasons, want) = (.output(try checkOutput(feedSeq: 7, checkSeq: 8)), check, presentAndAsk)
    }
    #expect(ResultSteps.of(result, reasons: reasons) == want)
}

// The header shows that a scan runs for every scan but a check, whose card
// says "Checking…", so a failed check cannot leave the header's arrow
// turning (R673).
@Test func onlyACheckDoesNotShowScanning() {
    #expect(!ResultSteps.showsScanning([.checkAgain]))
    for reason in ScanReason.allCases where reason != .checkAgain {
        #expect(ResultSteps.showsScanning([reason]), "\(reason)")
    }
    #expect(ResultSteps.showsScanning([.code, .docker]))
}

// The welcome window waits with untilIdle for the end of the first scan
// before it sends the folders again (spec 7). With no run it returns at once
// and starts no scan, because a scan of its own would take the engine lock
// that the folder change needs.
@MainActor
@Test func untilIdleReturnsAtOnceWhenNothingRuns() async {
    let runner = ScriptedRunner([], fallback: .failed("a scan"))
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    await scheduler.untilIdle()
    await settle()
    #expect(runner.calls == 0)
    #expect(!scheduler.isScanning)
}

/// IdleRow is what holds the engine when untilIdle is called.
enum IdleRow: CaseIterable, Sendable {
    case runningScan
    case queuedScan
    case waitingCheck
    case runningCheck
    case afterResult
}

// untilIdle returns only once no scan or check runs or waits, after the end
// of afterResult, whose mark writes take the engine lock too (R591), and it
// starts no run of its own.
@MainActor
@Test(arguments: IdleRow.allCases)
func untilIdleWaitsForEveryRunAndStartsNone(row: IdleRow) async {
    let gate = Gate()
    let runner = ScriptedRunner(
        [], fallback: .failed("a scan"), gate: row == .afterResult ? nil : gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    if row == .afterResult {
        scheduler.afterResult = { _ in await gate.wait() }
    }
    let wantCalls: Int
    switch row {
    case .runningScan, .afterResult:
        scheduler.start()
        wantCalls = 1
    case .queuedScan:
        scheduler.start()
        scheduler.request(.feed)
        wantCalls = 2
    case .waitingCheck:
        scheduler.start()
        Task { _ = await scheduler.check(.code) }
        wantCalls = 2
    case .runningCheck:
        Task { _ = await scheduler.check(.code) }
        wantCalls = 1
    }
    await eventually("the first run") { runner.calls == 1 }
    var idle: (calls: Int, scanning: Bool)?
    Task {
        await scheduler.untilIdle()
        idle = (runner.calls, scheduler.isScanning)
    }
    await settle()
    #expect(idle == nil, "untilIdle returned while a run held the engine")

    gate.open()
    await eventually("untilIdle to return") { idle != nil }
    #expect(idle?.calls == wantCalls)
    #expect(idle?.scanning == false)
    await settle()
    #expect(runner.calls == wantCalls, "untilIdle started a run")
}
