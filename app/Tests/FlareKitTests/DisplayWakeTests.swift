import Foundation
import Testing

@testable import FlareKit

// The display wake (R735): the held posts go out at once, and the catch up
// scan and the summary check come after the quiet time of R593.

/// FakeScans stands in for the scheduler at a display wake. It notes the
/// posts that the notifier had when each scan was asked for, so a test can
/// see that the held posts went first.
@MainActor
private final class FakeScans: ScanRequesting {
    var isScanning = false
    var lastScanFailed = false
    let notifier: FakeNotifier
    private(set) var requests: [ScanReason] = []
    private(set) var postsAtRequest: [Int] = []

    init(_ notifier: FakeNotifier) {
        self.notifier = notifier
    }

    func request(_ reason: ScanReason) {
        requests.append(reason)
        postsAtRequest.append(notifier.posted.count)
    }

    func event(_ reason: ScanReason) {}
}

// R735: a scan in a maintenance wake records nothing, and the display wake
// asks for one scan that records, with its own reason, before the summary
// check, so the summary waits for that scan. A second wake with nothing held
// asks for no scan, and the summary check runs at each wake.
@MainActor
@Test func theDisplayWakeCatchesUpOnceWhatTheSleepingDisplayHeld() async throws {
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: FakeNotifier(.allowed), display: display, clock: TestClock())
    let runner = ScriptedRunner([], fallback: .output(try bannerOutput()))
    let scheduler = Scheduler(runner: runner, clock: TestClock(), mayRecord: teller.mayRecordScan)
    var scans: [Set<ScanReason>] = []
    scheduler.onResult = { _, _, reasons in scans.append(reasons) }
    scheduler.scanNow()
    await eventually("the scan in the dark") { scans.count == 1 }

    display.isAwake = true
    // Each summary check notes whether a scan runs, which the summary waits
    // for.
    var scanningAtSummary: [Bool] = []
    let summary = { @MainActor in scanningAtSummary.append(scheduler.isScanning) }
    await displayWoke(teller: teller, scans: scheduler, summary: summary, summaryBusy: { false }, sleep: { _ in })
    await eventually("the catch up scan") { scans.count == 2 }
    #expect(scans == [[.scanNow], [.displayWoke]])
    #expect(runner.records == [false, true])

    await displayWoke(teller: teller, scans: scheduler, summary: summary, summaryBusy: { false }, sleep: { _ in })
    await settle()
    #expect(scans.count == 2)
    #expect(scanningAtSummary == [true, false])
}

// R735 and R593: at a lid open the network is not up yet, and a full wake
// also runs the summary check of the Mac's wake at once. So the catch up scan
// and the summary check of the display wake wait the quiet time, while the
// held posts, which need no network, go out at once.
@MainActor
@Test func theCatchUpWaitsTheQuietTimeButTheHeldPostsDoNot() async throws {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    #expect(await teller.scanFinished(.output(try bannerOutput()), recorded: true))
    display.isAwake = true
    let scans = FakeScans(notifier)
    let clock = TestClock()
    var summaries = 0
    var done = false
    Task {
        await displayWoke(
            teller: teller, scans: scans, summary: { summaries += 1 }, summaryBusy: { false }, sleep: { try await clock.sleep(for: $0) })
        done = true
    }
    await clock.waitForSleepers(1)
    #expect(notifier.posted.count == 1)
    clock.advance(by: Scheduler.quietTime - .seconds(1))
    await settle()
    #expect(scans.requests.isEmpty)
    #expect(summaries == 0)
    clock.advance(by: .seconds(1))
    await eventually("the catch up") { done }
    #expect(scans.requests == [.displayWoke])
    #expect(summaries == 1)
}

// R735: the engine recorded the alert of a scan, and the display went to
// sleep before the banner was ready. The banner is not lost: it waits, counts
// as told (no footer), and posts at the display wake, before the catch up
// scan is asked for.
@MainActor
@Test func aBannerReadyWhileTheDisplaySleepsPostsAtTheDisplayWake() async throws {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    var missed = 0
    teller.onHeldMissed = { missed += 1 }
    let output = try bannerOutput()
    #expect(await teller.scanFinished(.output(output), recorded: true), "the footer would say that it may be missed")
    #expect(notifier.posted.isEmpty)

    display.isAwake = true
    let scans = FakeScans(notifier)
    await displayWoke(teller: teller, scans: scans, summary: {}, summaryBusy: { false }, sleep: { _ in })
    #expect(notifier.posted == [try #require(scanNotification(output))])
    #expect(missed == 0)
    #expect(scans.requests == [.displayWoke])
    #expect(scans.postsAtRequest == [1], "the catch up scan was asked for before the held post")
}

// R735: macOS refused a held post at the wake. The footer says so, and the
// catch up scan does not run, because its output would clear that footer.
@MainActor
@Test func aHeldPostThatFailsAtTheWakeSetsTheFooterAndAsksForNoScan() async {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    var missed = 0
    teller.onHeldMissed = { missed += 1 }
    #expect(await teller.tell(heldContent("alert.CVE-1", "One flaw")) == .held)

    display.isAwake = true
    notifier.failPosts = true
    let scans = FakeScans(notifier)
    await displayWoke(teller: teller, scans: scans, summary: {}, summaryBusy: { false }, sleep: { _ in })
    #expect(missed == 1)
    #expect(scans.requests.isEmpty)
}

// R735: the person turned the switch off before the display woke. The held
// posts are dropped, the footer says what may be missed, and no catch up scan
// runs, because its output would clear that footer. A later wake posts
// nothing.
@MainActor
@Test func aHeldPostIsDroppedWhenTheSwitchIsOffAtTheDisplayWake() async throws {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, store: DictStore(), display: display, clock: TestClock())
    var missed = 0
    teller.onHeldMissed = { missed += 1 }
    #expect(await teller.scanFinished(.output(try bannerOutput()), recorded: true))

    teller.setSwitch(false)
    display.isAwake = true
    let scans = FakeScans(notifier)
    await displayWoke(teller: teller, scans: scans, summary: {}, summaryBusy: { false }, sleep: { _ in })
    #expect(missed == 1)
    #expect(scans.requests.isEmpty)

    teller.setSwitch(true)
    await displayWoke(teller: teller, scans: scans, summary: {}, summaryBusy: { false }, sleep: { _ in })
    #expect(notifier.posted.isEmpty)
    #expect(missed == 1)
}

// R735: the scheduler checks only its own scans before it starts one, so a
// catch up scan asked for while the summary loop runs `summary --record`
// would meet it at the engine lock. The display wake waits for the check to
// end, then asks for the scan.
@MainActor
@Test func theCatchUpWaitsForARunningSummaryCheck() async {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    #expect(await teller.mayRecord() == false)
    display.isAwake = true
    let scans = FakeScans(notifier)
    let clock = TestClock()
    var busy = true
    var done = false
    Task {
        await displayWoke(
            teller: teller, scans: scans, summary: {}, summaryBusy: { busy },
            sleep: { try await clock.sleep(for: $0) })
        done = true
    }
    await clock.waitForSleepers(1)
    clock.advance(by: Scheduler.quietTime)
    await clock.waitForSleepers(1)
    #expect(scans.requests.isEmpty)
    busy = false
    clock.advance(by: busyStep)
    await eventually("the catch up") { done }
    #expect(scans.requests == [.displayWoke])
}
