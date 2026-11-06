import Foundation
import Testing

@testable import FlareKit

private let fourHours = Duration.seconds(4 * 3600)
private let fiveMinutes = Duration.seconds(300)

// The first part runs a real child process; the time limit makes a runner
// that blocks fail the test instead of hanging it.
@MainActor
@Test(.timeLimit(.minutes(1)))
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
    scheduler.onResult = { result, _ in results.append(result) }
    scheduler.onScanStart = { starts += 1 }
    scheduler.start()
    await eventually("the first scan") { results.count == 1 }
    #expect(scheduler.retryPending)

    for retry in 1...2 {
        // The 4 hour schedule and the retry.
        await clock.waitForSleepers(2)
        clock.advance(by: fiveMinutes - .seconds(1))
        await settle()
        #expect(runner.calls == retry, "retry \(retry) came early")
        clock.advance(by: .seconds(1))
        await eventually("retry \(retry)") { results.count == retry + 1 }
    }
    #expect(results.map(\.isLocked) == [true, true, false])
    #expect(!scheduler.retryPending, "an output must end the retries")

    // Only the regular scan comes next, 4 hours after the start.
    clock.advance(by: fourHours - fiveMinutes * 2 - .seconds(1))
    await settle()
    #expect(runner.calls == 3)
    clock.advance(by: .seconds(1))
    await eventually("the regular scan") { results.count == 4 }
    // The scan at start, both retries and the regular scan each tell the
    // app that a scan starts, so "Scan now" shows "Scanning…" for each.
    #expect(starts == 4)
}

@MainActor
@Test func scanNowIsIgnoredWhileAScanRuns() async throws {
    let gate = Gate()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    var results: [ScanResult] = []
    var starts = 0
    scheduler.onResult = { result, _ in results.append(result) }
    scheduler.onScanStart = { starts += 1 }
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

@MainActor
@Test func theSchedulerScansAgainAfterFourHours() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    var results: [ScanResult] = []
    scheduler.onResult = { result, _ in results.append(result) }
    scheduler.start()
    await eventually("the scan at start") { results.count == 1 }
    await clock.waitForSleepers(1)

    // A scan that starts too early starts in another task; settle lets it
    // run before the check.
    clock.advance(by: fourHours - .seconds(1))
    await settle()
    #expect(runner.calls == 1)
    clock.advance(by: .seconds(1))
    await eventually("the scan after 4 hours") { results.count == 2 }
    #expect(runner.calls == 2)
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
    scheduler.onResult = { _, record in recorded.append(record) }
    scheduler.start()
    await eventually("the scan at start") { recorded.count == 1 }

    // The 4 hour schedule and the locked retry.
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
    scheduler.onResult = { result, _ in results.append(result) }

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
