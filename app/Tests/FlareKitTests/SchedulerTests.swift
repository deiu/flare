import Foundation
import Testing

@testable import FlareKit

private let fourHours = Duration.seconds(4 * 3600)
private let fiveMinutes = Duration.seconds(300)

@MainActor
@Test func exitThreeIsLockedAndRetriesOnce() async throws {
    // Exit code 3 means another engine process runs (the owner's terminal or
    // an agent's scan). It is not an error.
    let engine = try EngineRunner(
        executable: fakeEngine(), killGrace: .seconds(5),
        environment: ["FAKE_STDERR": "flare-engine: another scan runs\n", "FAKE_EXIT": "3"])
    #expect(await engine.scan().isLocked)

    // The scheduler tries again once after 5 minutes. When that try is
    // locked too, it waits for the next regular scan.
    let clock = TestClock()
    let runner = ScriptedRunner([.locked, .locked], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    var results: [ScanResult] = []
    scheduler.onResult = { results.append($0) }
    scheduler.start()
    await eventually("the first scan") { results.count == 1 }
    #expect(scheduler.retryPending)
    // The 4 hour schedule and the retry.
    await clock.waitForSleepers(2)

    clock.advance(by: fiveMinutes - .seconds(1))
    await settle()
    #expect(runner.calls == 1)
    clock.advance(by: .seconds(1))
    await eventually("the retry") { results.count == 2 }
    #expect(results.last?.isLocked == true)
    #expect(!scheduler.retryPending, "a locked retry must not schedule another retry")

    clock.advance(by: fourHours - fiveMinutes)
    await eventually("the regular scan") { results.count == 3 }
    #expect(results.last?.output != nil)
    #expect(runner.calls == 3)
}

@MainActor
@Test func scanNowIsIgnoredWhileAScanRuns() async throws {
    let gate = Gate()
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()), gate: gate)
    let scheduler = Scheduler(runner: runner, clock: TestClock())
    var results: [ScanResult] = []
    scheduler.onResult = { results.append($0) }
    scheduler.start()
    await eventually("the first scan to start") { runner.calls == 1 }

    // Two engine processes would only meet the engine lock (exit code 3).
    scheduler.scanNow()
    scheduler.scanNow()
    await settle()
    #expect(runner.calls == 1)

    gate.open()
    await eventually("the first result") { results.count == 1 }
    // After the scan, "Scan now" works again.
    scheduler.scanNow()
    await eventually("the second result") { results.count == 2 }
    #expect(runner.calls == 2)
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
