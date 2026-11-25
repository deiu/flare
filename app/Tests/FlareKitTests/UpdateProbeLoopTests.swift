import Testing

@testable import FlareKit

// The probe loop runs on a test clock, so an hour passes at once and no test
// sleeps (unit-tests-do-not-sleep).

/// ProbeDriver counts the probes that the loop asks for.
@MainActor
private final class ProbeDriver: UpdateDriving {
    var automaticallyChecks = true
    var canCheck = true
    var probes = 0
    func checkForUpdates() {}
    func probe() { probes += 1 }
}

// The first probe comes a few minutes after the launch, and the next ones
// each hour counted from the launch, so the Macs spread their checks by
// their own launch times (spec Part 1, point 1). A Mac that slept through
// several hours probes once at wake, not once for each missed hour.
@MainActor
@Test func theLoopProbesAfterTheFirstDelayAndThenEachHour() async {
    let driver = ProbeDriver()
    let clock = TestClock()
    let loop = UpdateProbeLoop(model: UpdateModel(driver: driver), clock: clock)
    let task = Task { await loop.run() }
    defer { task.cancel() }

    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(119))
    await settle()
    #expect(driver.probes == 0)
    clock.advance(by: .seconds(1))
    await eventually("the first probe") { driver.probes == 1 }

    // The next probe is one hour after the start of the loop, not one hour
    // after the first probe.
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(3600 - 120 - 1))
    await settle()
    #expect(driver.probes == 1)
    clock.advance(by: .seconds(1))
    await eventually("the second probe") { driver.probes == 2 }

    // Five hours pass at once, as in a sleep of the Mac.
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(5 * 3600))
    await eventually("the probe at wake") { driver.probes == 3 }
    await clock.waitForSleepers(1)
    await settle()
    #expect(driver.probes == 3)
    clock.advance(by: .seconds(3600))
    await eventually("the hour after the wake") { driver.probes == 4 }
}

// The About switch turns the probe off; the loop reads it at each hour, so
// a switch turned on again counts from the next hour.
@MainActor
@Test func theLoopDoesNotProbeWhileTheSwitchIsOff() async {
    let driver = ProbeDriver()
    let model = UpdateModel(driver: driver)
    model.automaticallyChecks = false
    let clock = TestClock()
    let loop = UpdateProbeLoop(model: model, clock: clock)
    let task = Task { await loop.run() }
    defer { task.cancel() }

    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(120))
    // The loop sleeps again only after it has passed the first deadline.
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(3600 - 120))
    await clock.waitForSleepers(1)
    #expect(driver.probes == 0)

    model.automaticallyChecks = true
    clock.advance(by: .seconds(3600))
    await eventually("the probe after the switch is on") { driver.probes == 1 }
}
