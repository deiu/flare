import Combine
import Foundation
import Testing

@testable import FlareKit

// The Teller decides when a run may record its notifications as sent, and
// posts the banner of a scan that recorded (app stages 3 and 4 plan, Task 5;
// rulings R180, R187, R209 and R210). A wrong branch here either records an alert
// that the person never sees (the spec's anti-goal) or tells the person
// twice.


// Review Focus 1: with notifications denied or not yet allowed, and in a
// build without a notifier, every scan runs without --notify.
@MainActor
@Test(arguments: [NotifyPermission?.some(.denied), .some(.notAsked), .none])
func aDeniedPermissionNeverRecords(permission: NotifyPermission?) async throws {
    let notifier = permission.map { FakeNotifier($0) }
    let teller = Teller(notifier: notifier, clock: TestClock())
    let runner = ScriptedRunner([], fallback: .output(try bannerOutput()))
    let scheduler = Scheduler(runner: runner, clock: TestClock(), mayRecord: teller.mayRecord)
    var recorded: [Bool] = []
    scheduler.onResult = { _, record, _ in recorded.append(record) }
    scheduler.scanNow()
    await eventually("the scan") { recorded.count == 1 }
    #expect(runner.records == [false])
    #expect(recorded == [false])
}

// The person can turn notifications off in System Settings while Flare runs;
// the next scan reads the permission again and records no notification.
@MainActor
@Test func aPermissionTurnedOffLaterMakesTheNextScanRecordNothing() async throws {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    let runner = ScriptedRunner([], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: TestClock(), mayRecord: teller.mayRecord)
    var results = 0
    scheduler.onResult = { _, _, _ in results += 1 }

    scheduler.scanNow()
    await eventually("the first scan") { results == 1 }
    notifier.current = .denied
    scheduler.scanNow()
    await eventually("the second scan") { results == 2 }

    #expect(runner.records == [true, false])
    // The main view reads the permission of the last read (Task 10).
    #expect(teller.permission == .denied)
}

@MainActor
@Test func aRecordedScanWithABannerPostsOnce() async throws {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    let output = try bannerOutput()
    #expect(await teller.scanFinished(.output(output), recorded: true))
    #expect(notifier.posted == [try #require(scanNotification(output))])
}

// The engine did not record the banner of a scan without --notify, so the
// next recording scan gives it again; posting it now would tell the person
// twice.
@MainActor
@Test func aScanThatRecordedNothingPostsNoBanner() async throws {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    #expect(await teller.scanFinished(.output(try bannerOutput()), recorded: false))
    #expect(notifier.posted.isEmpty)
}

@MainActor
@Test func aRecordedScanWithoutABannerPostsNothing() async throws {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    #expect(await teller.scanFinished(.output(try bannerOutput(banner: false)), recorded: true))
    #expect(notifier.posted.isEmpty)
}

// Ruling R187: the engine recorded the alert before macOS refused the post,
// so the footer says so until the next output, and the Today list shows it.
@MainActor
@Test func aFailedPostShowsAFooterError() async throws {
    let notifier = FakeNotifier(.allowed)
    notifier.failPosts = true
    let teller = Teller(notifier: notifier, clock: TestClock())
    let presenter = Presenter()
    let output = try bannerOutput()
    presenter.apply(.output(output), now: Date())
    if !(await teller.scanFinished(.output(output), recorded: true)) {
        presenter.notificationFailed()
    }
    #expect(presenter.screen.footerError != nil)
    presenter.apply(.output(try smallOutput()), now: Date())
    #expect(presenter.screen.footerError == nil)
}

// Ruling R209: a scan that was asked to record and gave no output that the
// app can read may have recorded alerts that the app cannot post. A locked
// scan recorded nothing (R203), and a scan without --notify never records.
@MainActor
@Test(arguments: [
    ("a recorded failure", ScanResult.failed("Flare could not read the scan result"), true, false),
    ("a recorded unknown schema", ScanResult.needsUpdate(schema: 5), true, false),
    ("a recorded lock", ScanResult.locked, true, true),
    ("a failure that recorded nothing", ScanResult.failed("boom"), false, true),
])
func aRecordingScanWithNoOutputMayHaveMissedANotification(
    name: String, result: ScanResult, recorded: Bool, nothingMissed: Bool
) async {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    #expect(await teller.scanFinished(result, recorded: recorded) == nothingMissed, "\(name)")
    #expect(notifier.posted.isEmpty, "\(name)")
}

// The app asks at the first launch, once; a person who already answered is
// never asked again by the app (Task 10 has its own button).
@MainActor
@Test func theFirstLaunchAsksForPermissionOnce() async {
    let notifier = FakeNotifier(.notAsked, answer: .allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    await teller.start()
    #expect(teller.permission == .allowed)
    await teller.start()
    #expect(notifier.asked == 1)

    let refused = FakeNotifier(.denied)
    let quiet = Teller(notifier: refused, clock: TestClock())
    await quiet.start()
    #expect(refused.asked == 0)
    #expect(quiet.permission == .denied)
}

// Ruling R210: the scheduler waits for the gate before every scan, so a
// notification center that never answers must not stop the scans. After the
// limit the scan records no notification, and the permission that the main view shows does
// not change, because macOS said nothing.
@MainActor
@Test func aGateThatGetsNoAnswerSaysNoAfterTheLimit() async {
    let notifier = FakeNotifier(.allowed)
    notifier.permissionGate = Gate()
    let clock = TestClock()
    let teller = Teller(notifier: notifier, clock: clock, limit: .seconds(10))
    var answer: Bool?
    Task { answer = await teller.mayRecord() }
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(9))
    await settle()
    #expect(answer == nil, "the gate gave up before the limit")
    clock.advance(by: .seconds(1))
    await eventually("the gate to give up") { answer != nil }
    #expect(answer == false)
    #expect(teller.permission == .notAsked)
}

// The person can change the permission in System Settings while Flare runs.
// The app reads it again when it becomes active or a window of Flare (the
// popover) becomes key, so the line "Notifications are off" (Task 10) is
// true when the person looks. That read must never ask: it runs each time
// the popover opens, and a dialog then would come from nothing that the
// person did.
@MainActor
@Test(arguments: [
    ("turned off in System Settings", NotifyPermission.allowed, NotifyPermission.denied),
    ("turned on in System Settings", .denied, .allowed),
    ("not asked stays not asked", .notAsked, .notAsked),
])
func aRefreshSeesThePermissionOfSystemSettingsAndNeverAsks(
    name: String, before: NotifyPermission, after: NotifyPermission
) async {
    let notifier = FakeNotifier(before)
    let teller = Teller(notifier: notifier, clock: TestClock())
    await teller.refreshPermission()
    #expect(teller.permission == before, "\(name)")
    notifier.current = after
    await teller.refreshPermission()
    #expect(teller.permission == after, "\(name)")
    #expect(notifier.asked == 0, "\(name)")
}

// The popover observes the teller, and the permission is read before each
// scan, for the summary and each time a window of Flare becomes key. A read
// that gives the same permission must not tell the observers, or each read
// redraws the popover. The count of changes is the rule here.
@MainActor
@Test func aReadThatGivesTheSamePermissionChangesNothing() async {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    var changes = 0
    let watch = teller.objectWillChange.sink { changes += 1 }
    #expect(await teller.mayRecord())
    #expect(changes == 1, "the first read changed notAsked to allowed")
    #expect(await teller.mayRecord())
    await teller.refreshPermission()
    await teller.start()
    #expect(changes == 1)
    watch.cancel()
}

// R790: the style of the notifications is read with the permission, so the
// General tab can say when macOS shows them only for a few seconds.
@MainActor
@Test func theTellerReadsTheStyleWithThePermission() async {
    let notifier = FakeNotifier(.allowed)
    notifier.currentStyle = .temporary
    let teller = Teller(notifier: notifier, clock: TestClock())
    #expect(teller.style == .unknown, "nothing is known before the first read")
    await teller.refreshPermission()
    #expect(teller.style == .temporary)
    notifier.currentStyle = .persistent
    #expect(await teller.mayRecord())
    #expect(teller.style == .persistent, "the gate reads it too")
    notifier.currentStyle = .temporary
    await teller.start()
    #expect(teller.style == .temporary, "so does start")
}

// The gate reads the permission before the scan, and the post comes after
// it. A person who turns banners off while the scan runs would get the alert
// only in the Notification Center list, so the teller reads the permission
// again right before the post, and the footer says what may be missed.
@MainActor
@Test func aPermissionTurnedOffDuringTheScanPostsNothing() async throws {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    #expect(await teller.mayRecord())
    notifier.current = .denied
    #expect(await teller.scanFinished(.output(try bannerOutput()), recorded: true) == false)
    #expect(notifier.posted.isEmpty)
    #expect(teller.permission == .denied)
}

// R669: Flare's own switch "Notifications" is on until the person turns it
// off, and the choice outlives a relaunch, which makes a new teller on the
// same store.
@MainActor
@Test func theNotificationsSwitchIsOnUntilThePersonTurnsItOff() {
    let store = DictStore()
    #expect(Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock()).switchOn)
    Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock()).setSwitch(false)
    let relaunched = Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock())
    #expect(!relaunched.switchOn)
    relaunched.setSwitch(true)
    #expect(Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock()).switchOn)
}

// R669: with the switch off a scan records no notification even when macOS
// allows the notifications, so the engine records nothing that the person
// does not see. Turned on again, the next scan records, so the due alerts that were
// not recorded come then, as after a change in System Settings.
@MainActor
@Test func theSwitchOffMakesEveryScanRecordNothingUntilItIsOnAgain() async throws {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, store: DictStore(), clock: TestClock())
    let runner = ScriptedRunner([], fallback: .output(try bannerOutput()))
    let scheduler = Scheduler(runner: runner, clock: TestClock(), mayRecord: teller.mayRecord)
    var results = 0
    scheduler.onResult = { _, _, _ in results += 1 }

    teller.setSwitch(false)
    scheduler.scanNow()
    await eventually("the scan that records nothing") { results == 1 }
    teller.setSwitch(true)
    scheduler.scanNow()
    await eventually("the recording scan") { results == 2 }

    #expect(runner.records == [false, true])
}

// R669: a person who turned the switch off while a scan recorded gets no
// banner, and the footer says that a notification may be missed, as for a
// permission turned off during the scan (R212).
@MainActor
@Test func theSwitchTurnedOffDuringTheScanPostsNothing() async throws {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, store: DictStore(), clock: TestClock())
    #expect(await teller.mayRecord())
    teller.setSwitch(false)
    #expect(await teller.scanFinished(.output(try bannerOutput()), recorded: true) == false)
    #expect(notifier.posted.isEmpty)
}

// R669: with the switch off, the launch does not show the macOS dialog,
// which would contradict the person's choice. The "Allow" button of the
// switch row asks when the person turns it on.
@MainActor
@Test func theLaunchDoesNotAskWhileTheSwitchIsOff() async {
    let notifier = FakeNotifier(.notAsked, answer: .allowed)
    let store = DictStore()
    NotificationSetting.set(false, in: store)
    let teller = Teller(notifier: notifier, store: store, clock: TestClock())
    await teller.start()
    #expect(notifier.asked == 0)
    #expect(teller.permission == .notAsked)
}

// Owner, 2026-11-12: turning the switch on shows the macOS dialog when
// macOS has never asked, and never again once macOS has an answer.
@MainActor
@Test func turningTheSwitchOnAsksMacOSOnlyWhenItNeverAsked() async {
    let notifier = FakeNotifier(.notAsked, answer: .allowed)
    let store = DictStore()
    NotificationSetting.set(false, in: store)
    let teller = Teller(notifier: notifier, store: store, clock: TestClock())
    await teller.turnOn()
    #expect(teller.switchOn)
    #expect(notifier.asked == 1)
    #expect(teller.permission == .allowed)

    let answered = FakeNotifier(.denied, answer: .allowed)
    let other = Teller(notifier: answered, store: DictStore(), clock: TestClock())
    other.setSwitch(false)
    await other.turnOn()
    #expect(answered.asked == 0)
    #expect(other.permission == .denied)
}

// A person who turns the switch off again while macOS is read gets no
// dialog: the dialog would contradict the last choice.
@MainActor
@Test func turningTheSwitchOffDuringTheReadShowsNoDialog() async {
    let notifier = FakeNotifier(.notAsked, answer: .allowed)
    let store = DictStore()
    NotificationSetting.set(false, in: store)
    let teller = Teller(notifier: notifier, store: store, clock: TestClock())
    let gate = Gate()
    notifier.permissionGate = gate
    var done = false
    Task {
        await teller.turnOn()
        done = true
    }
    await settle()
    teller.setSwitch(false)
    gate.open()
    await eventually("turnOn") { done }
    #expect(notifier.asked == 0)
    #expect(!teller.switchOn)
}

// R669: the read of the permission can take up to 10 seconds (R210). A
// person who turns the switch off in that time gets a run that records no
// notification, even when macOS then says that Flare may show its
// notifications.
@MainActor
@Test func theSwitchTurnedOffDuringTheReadRecordsNothing() async {
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, store: DictStore(), clock: TestClock())
    let gate = Gate()
    notifier.permissionGate = gate
    var answer: Bool?
    Task { answer = await teller.mayRecord() }
    await settle()
    teller.setSwitch(false)
    gate.open()
    await eventually("the gate") { answer != nil }
    #expect(answer == false)
}

// R735: macOS shows no banner while the display sleeps, as in a maintenance
// wake (DarkWake), so the gate says no then, even with the switch on and the
// permission allowed. Only that cause is remembered as a hold for the display
// wake: a denied permission or the switch off ask for no catch up. The
// popover line "Notifications are off" reads the permission, so a display
// that slept must not change it.
@MainActor
@Test(arguments: [
    ("an awake display lets the run record", NotifyPermission.allowed, true, true, true, false, NotifyPermission.allowed),
    ("a sleeping display holds the run", .allowed, true, false, false, true, .allowed),
    ("a denied permission holds nothing", .denied, true, false, false, false, .denied),
    ("the switch off holds nothing and reads nothing", .allowed, false, false, false, false, .notAsked),
])
func theGateNeedsAnAwakeDisplay(
    name: String, permission: NotifyPermission, switchOn: Bool, awake: Bool, records: Bool, held: Bool,
    seen: NotifyPermission
) async {
    let teller = Teller(
        notifier: FakeNotifier(permission), store: DictStore(), display: FakeDisplay(awake: awake), clock: TestClock())
    teller.setSwitch(switchOn)
    #expect(await teller.mayRecord() == records, "\(name)")
    #expect(teller.heldForDisplay == held, "\(name)")
    #expect(teller.permission == seen, "\(name)")
}

// R735: the read of the permission can take up to 10 seconds, so the display
// is read after it. A display that goes to sleep during the read holds the
// run.
@MainActor
@Test func theDisplayIsReadAfterThePermission() async {
    let notifier = FakeNotifier(.allowed)
    notifier.permissionGate = Gate()
    let display = FakeDisplay(awake: true)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    var answer: Bool?
    Task { answer = await teller.mayRecord() }
    await settle()
    display.isAwake = false
    notifier.permissionGate?.open()
    await eventually("the gate") { answer != nil }
    #expect(answer == false)
    #expect(teller.heldForDisplay)
}

// R735: a notification that is held twice, as the same alert of two scans,
// posts once at the display wake, with the newest content. A held post keeps
// its kind, so a summary that waited for the display still has no banner
// over an open popover when it posts (R703).
@MainActor
@Test func twoHoldsOfOneNotificationPostOnce() async {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    let first = heldContent("alert.CVE-1", "One flaw")
    let other = heldContent("summary", "Daily summary", kind: .summary)
    let second = heldContent("alert.CVE-1", "Two flaws")
    #expect(await teller.tell(first) == .held)
    #expect(await teller.tell(other) == .held)
    #expect(await teller.tell(second) == .held)

    display.isAwake = true
    await teller.releaseHeld()
    #expect(notifier.posted == [other, second])
    #expect(notifier.posted.map(\.kind) == [.summary, .alert])
}

// R735: the held posts go out at the first open gate, whatever reads it, so
// none waits for the next display wake. A newer notification with the ID of
// a held one takes its place, so an old held summary never posts after a
// newer one.
@MainActor
@Test func anOpenGatePostsTheHeldPostsAndDropsAnOlderCopy() async {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    let alert = heldContent("alert.CVE-1", "One flaw")
    let oldSummary = heldContent("summary", "Yesterday")
    let newSummary = heldContent("summary", "Today")
    #expect(await teller.tell(alert) == .held)
    #expect(await teller.tell(oldSummary) == .held)

    display.isAwake = true
    #expect(await teller.tell(newSummary) == .told)
    #expect(notifier.posted == [alert, newSummary])
}

// A notification that is no longer true (an update that the person
// installed, R791) is removed also when it waits for the display: else it
// would post at the wake. The other held posts stay.
@MainActor
@Test func aWithdrawnNotificationDropsItsHeldCopy() async {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    let alert = heldContent("alert.CVE-1", "One flaw")
    let update = heldContent("update", "Flare 0.5.0 is available", kind: .update)
    #expect(await teller.tell(alert) == .held)
    #expect(await teller.tell(update) == .held)

    teller.withdraw("update")
    #expect(notifier.removed == ["update"])
    display.isAwake = true
    await teller.releaseHeld()
    #expect(notifier.posted == [alert])
}

// R735: CoreGraphics can still say asleep when the display wake comes. The
// held posts stay, and the next scan's read of the gate posts them.
@MainActor
@Test func aDisplayThatStillSleepsAtTheWakeKeepsTheHeldPostsForTheNextOpenGate() async {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    var missed = 0
    teller.onHeldMissed = { missed += 1 }
    let alert = heldContent("alert.CVE-1", "One flaw")
    #expect(await teller.tell(alert) == .held)

    await teller.releaseHeld()
    #expect(notifier.posted.isEmpty)
    display.isAwake = true
    #expect(await teller.mayRecord())
    #expect(notifier.posted == [alert])
    #expect(missed == 0)
}

// R735 and R210: macOS that does not answer at the wake has not said no, so
// the held posts stay for the next read, which posts them.
@MainActor
@Test func aGateWithNoAnswerAtTheWakeKeepsTheHeldPosts() async {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let clock = TestClock()
    let teller = Teller(notifier: notifier, display: display, clock: clock, limit: .seconds(10))
    var missed = 0
    teller.onHeldMissed = { missed += 1 }
    let alert = heldContent("alert.CVE-1", "One flaw")
    #expect(await teller.tell(alert) == .held)

    display.isAwake = true
    notifier.permissionGate = Gate()
    var released = false
    Task {
        await teller.releaseHeld()
        released = true
    }
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(10))
    await eventually("the gate to give up") { released }
    #expect(teller.heldPosts == [alert])
    #expect(missed == 0)

    notifier.permissionGate = nil
    #expect(await teller.mayRecord())
    #expect(notifier.posted == [alert])
}

// R735: a summary that comes while the held posts go out one by one drops
// the older held summary, also when a held post before it still waits for
// macOS. Else the older summary would post after the newer one, with the
// same request ID, and take its place in Notification Center.
@MainActor
@Test func aTellDuringAReleaseDropsTheOlderHeldCopy() async {
    let notifier = FakeNotifier(.allowed)
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: notifier, display: display, clock: TestClock())
    let alert = heldContent("alert.CVE-1", "One flaw")
    let oldSummary = heldContent("summary", "Yesterday")
    let newSummary = heldContent("summary", "Today")
    #expect(await teller.tell(alert) == .held)
    #expect(await teller.tell(oldSummary) == .held)

    display.isAwake = true
    let slowPost = Gate()
    notifier.postGate = slowPost
    var released = false
    Task {
        await teller.releaseHeld()
        released = true
    }
    await settle()
    #expect(await teller.tell(newSummary) == .told)
    slowPost.open()
    await eventually("the release") { released }
    #expect(notifier.posted == [newSummary, alert])
}

// R735 and R210: macOS can be slow to answer in a maintenance wake too. The
// run records nothing then, and it still counts as held for the display, so
// the display wake catches up.
@MainActor
@Test func aGateWithNoAnswerInTheDarkStillHoldsTheRun() async {
    let notifier = FakeNotifier(.allowed)
    notifier.permissionGate = Gate()
    let clock = TestClock()
    let teller = Teller(notifier: notifier, display: FakeDisplay(awake: false), clock: clock, limit: .seconds(10))
    var answer: Bool?
    Task { answer = await teller.mayRecord() }
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(10))
    await eventually("the gate to give up") { answer != nil }
    #expect(answer == false)
    #expect(teller.heldForDisplay)
}

// R735: a scan that may record tells what a held scan would have told, so it
// clears the hold, and the display wake runs no catch up scan after it. The
// summary and the blind alert record no alert of a scan, so their read keeps
// the hold.
@MainActor
@Test(arguments: [("a scan clears the hold", true, false), ("the summary keeps the hold", false, true)])
func onlyAScanThatMayRecordClearsTheDisplayHold(name: String, scan: Bool, stillHeld: Bool) async {
    let display = FakeDisplay(awake: false)
    let teller = Teller(notifier: FakeNotifier(.allowed), display: display, clock: TestClock())
    #expect(await teller.mayRecordScan() == false)
    #expect(teller.heldForDisplay)
    display.isAwake = true
    let open = scan ? await teller.mayRecordScan() : await teller.mayRecord()
    #expect(open, "\(name)")
    #expect(teller.heldForDisplay == stillHeld, "\(name)")
}
