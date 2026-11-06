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
    #expect(await engine.scan().isLocked)

    // The scheduler tries again 5 minutes after each locked result, and the
    // first result that is not locked ends the retries.
    let clock = TestClock()
    let runner = ScriptedRunner([.locked, .locked], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    var results: [ScanResult] = []
    var starts = 0
    scheduler.onResult = { results.append($0) }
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
    scheduler.onResult = { results.append($0) }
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
    scheduler.onResult = { results.append($0) }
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
