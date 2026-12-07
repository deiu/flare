import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The header, the status zone and the states with no list of the two-part
// panel (plan of the two-part panel, Task 7), drawn in both schemes at 780 by
// 580 points, to compare with the prototype's shots/dark-first.png,
// dark-clear.png, dark-menu.png, dark-problem-status.png and dark.png. The
// zone names replace the old header renders (`header-*`, the time moved to
// the status line, O4) and the old renders of the line "Notifications are
// off". The names are generic, because the PNG files go into Git
// (inventory-stays-on-the-mac).

/// statusThing is one update of the status renders.
private func statusThing(_ id: String, name: String, when: String = "today") -> [String: Any] {
    ["id": id, "place": "mac", "kind": "app", "name": name, "location": "/Applications/\(name).app", "when": when,
     "reason": ["code": "exploited", "label": "Used in real attacks"], "not_sure": false,
     "effort": ["code": "update", "label": "Update, a few min"],
     "action": ["type": "update_app", "title": "Update \(name)", "steps": [String]()], "flaws": 1, "critical": 1]
}

/// The time of the scan of every status render.
private let scanTime = "2026-11-28T09:39:00Z"

/// statusOutput makes an output of `things`, with data of the time of the
/// scan unless `dataDaysOld` says otherwise (nil: the engine did not know
/// the age of the data), and the other top keys of `extra` (not_checked,
/// done, ignored).
private func statusOutput(
    _ things: [[String: Any]] = [statusThing("app|browser", name: "Example Browser")], dataDaysOld: Int? = 0,
    extra: [String: Any] = [:]
) throws -> ScanOutput {
    let generated = try #require(ISO8601DateFormatter().date(from: scanTime))
    var body: [String: Any] = ["schema": 4, "generated": scanTime, "things": things]
    if let dataDaysOld {
        body["feed_generated"] = ISO8601DateFormatter().string(
            from: generated.addingTimeInterval(-Double(dataDaysOld) * 86400))
    }
    body.merge(extra) { _, new in new }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

/// notChecked gives the not checked entry of a reason, for the Docker line
/// and the Chrome note.
private func notChecked(_ reason: String) -> [String: Any] {
    reason == "docker_not_running"
        ? ["kind": "docker", "name": "Docker images", "location": "", "reason": reason]
        : ["kind": "extension", "name": "Chrome", "location": "/Users/example/Library/Application Support/Google/Chrome",
           "reason": reason]
}

/// shown gives a presenter that shows `output`, and the time two minutes
/// after the scan, or `after` seconds after it.
@MainActor
private func shown(_ output: ScanOutput, after: TimeInterval = 120) -> (Presenter, Date) {
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(after)
    presenter.apply(.output(output), now: now)
    return (presenter, now)
}

/// tellerWith gives a teller whose last read of a fake notifier gave
/// `permission`, as the app's teller after a read.
@MainActor
private func tellerWith(_ permission: NotifyPermission) async -> Teller {
    let teller = Teller(notifier: FakeNotifier(permission), clock: TestClock())
    await teller.refreshPermission()
    return teller
}

/// panel makes the panel with the Settings of the app, so a message shows
/// "Learn more", and with the controllers that a render gives.
@MainActor
private func panel(
    _ presenter: Presenter, now: Date, model: PanelModel = PanelModel(), notice: String? = nil,
    teller: Teller? = nil, findDocker: (() -> URL?)? = nil, dockerLaunch: DockerLaunch? = nil,
    chromeAccess: ChromeAccessCheck? = nil, update: String? = nil, noCodeFolders: Bool = false,
    codeFolders: Int? = nil
) -> PanelView {
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, notice: notice, teller: teller,
        findDocker: findDocker, dockerLaunch: dockerLaunch,
        chromeAccess: chromeAccess, update: update, noCodeFolders: noCodeFolders, codeFolders: codeFolders)
    view.exists = { _ in true }
    return view
}

// MARK: The status line

// The lamp with the verdict and the time of the last scan (B18): no line at
// all two minutes after a scan, while Flare works fine; the warm lamp a day
// after it (the safety scan was missed); no line during a later scan with
// motion, where the ring of the header says it; the scan words with the
// still ring of the header during a scan with Reduce motion (R784); and the
// quiet dot when the status view draws no light.
@MainActor
@Test func theStatusLineRenders() async throws {
    let output = try statusOutput()
    let (presenter, now) = shown(output)
    try await renderPanel(panel(presenter, now: now), name: "status-working")

    let (late, lateNow) = shown(output, after: 25 * 3600)
    #expect(late.screen.scanIsOverdue(now: lateNow))
    try await renderPanel(panel(late, now: lateNow), name: "status-late")

    let (scanning, scanNow) = shown(output)
    scanning.scanStarted()
    try await renderPanel(panel(scanning, now: scanNow), name: "status-scanning")
    try await renderPanel(
        panel(scanning, now: scanNow).environment(\.panelReduceMotion, true), name: "status-scanning-still")

    // With no age of the data the status view draws no light, so the lamp is
    // the quiet dot.
    let (noLight, noLightNow) = shown(try statusOutput(dataDaysOld: nil))
    try await renderPanel(panel(noLight, now: noLightNow), name: "status-no-light")
}

// The time of the last scan at three ages, which the old header showed
// beside the gear (`header-45-min`, `header-3-hours`, `header-23-hours`):
// the longest words still fit the line of the list. The data has no age, so
// the lamp is the quiet dot and the line shows; with the green lamp the zone
// draws nothing.
@MainActor
@Test(arguments: [
    (45 * 60.0, "45-min"), (3 * 3600.0, "3-hours"), (23 * 3600.0, "23-hours"),
] as [(TimeInterval, String)])
func theTimeOfTheLastScanRenders(age: TimeInterval, name: String) async throws {
    let (presenter, now) = shown(try statusOutput(dataDaysOld: nil), after: age)
    try await renderPanel(panel(presenter, now: now), name: "status-checked-\(name)")
}

// A line of the status zone is as high as the action bar of the pane, so
// the hairline over the warm lamp and the hairline over the bar are one line
// across the panel. Each is found in the picture as the first change of
// color down a column of plain ground: at the left edge of the list, and at
// the left edge of the pane.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theHairlineOfTheZoneMeetsTheHairlineOfTheBar(scheme: ColorScheme) async throws {
    let (late, lateNow) = shown(try statusOutput(), after: 25 * 3600)
    let hosted = await HostedPanel(panel(late, now: lateNow), scheme: scheme)
    let picture = try await hosted.image()
    let height = hosted.size.height
    let zone = try #require(hairlineY(picture, x: 4, from: height - 120, to: height), "no hairline over the zone")
    let bar = try #require(
        hairlineY(picture, x: Theme.listWidth + 4, from: height - 120, to: height), "no hairline over the bar")
    #expect(zone == bar)
    #expect(bar == height - ActionBar.height)
}

// The no-code row and the action bar share one line too. With no status
// line the row is the last block of the list column and its hairline is the
// line of the bar; under the warm lamp the zone holds that line, and the row
// above it keeps its own height, as it does over the box of a message. All
// clear has no action bar in the pane, so there the line is where the bar of
// every other pane starts. The pictures of the warm lamp are
// `panel-<list>-no-code-late`.
@MainActor
@Test(arguments: [("list", true), ("all-clear", false)])
func theNoCodeRowMeetsTheLineOfTheBar(list: String, updates: Bool) async throws {
    let output = try updates ? statusOutput() : statusOutput([])
    let (fine, fineNow) = shown(output)
    let (late, lateNow) = shown(output, after: 25 * 3600)
    #expect(fine.screen.state == (updates ? .things : .allClear))
    let teller = await tellerWith(.denied)
    for scheme in [ColorScheme.dark, .light] {
        let hosted = await HostedPanel(panel(fine, now: fineNow, noCodeFolders: true), scheme: scheme)
        let picture = try await hosted.image()
        let height = hosted.size.height
        let line = height - ActionBar.height
        let row = try #require(hairlineY(picture, x: 4, from: height - 120, to: height), "no hairline over the row")
        #expect(row == line, "\(scheme): the row starts \(line - row) over the line of the bar")
        if updates {
            #expect(hairlineY(picture, x: Theme.listWidth + 4, from: height - 120, to: height) == line)
        }

        let lateHosted = await HostedPanel(panel(late, now: lateNow, noCodeFolders: true), scheme: scheme)
        let latePicture = try await lateHosted.image()
        let lateRow = try #require(
            hairlineY(latePicture, x: 4, from: height - 140, to: height), "no hairline over the row")
        let zone = try #require(
            hairlineY(latePicture, x: 4, from: lateRow + 2, to: height), "no hairline over the zone")
        #expect(zone == line, "\(scheme): the zone starts \(line - zone) over the line of the bar")
        #expect(zone - lateRow == noCodeRowOwnHeight, "\(scheme): the row is \(zone - lateRow) high")

        // The message comes from the teller, which only the slot observes,
        // so the row must read the line of the slot to see the box under it.
        let boxHosted = await HostedPanel(
            panel(fine, now: fineNow, teller: teller, noCodeFolders: true), scheme: scheme)
        let boxPicture = try await boxHosted.image()
        let boxRow = try #require(
            hairlineY(boxPicture, x: 4, from: height - 200, to: height), "no hairline over the row")
        let box = try #require(
            hairlineY(boxPicture, x: 4, from: boxRow + 2, to: height), "no hairline over the box")
        #expect(box < line, "\(scheme): the box of the message is not higher than the bar")
        #expect(box - boxRow == noCodeRowOwnHeight, "\(scheme): the row over the box is \(box - boxRow) high")
    }
    try await renderPanel(panel(late, now: lateNow, noCodeFolders: true), name: "\(list)-no-code-late")
}

// MARK: The messages

// The box of a message grows with its sentence, with its button under it:
// old data, a failed scan, and a failed scan with the notification lines
// after it, the longest message of today.
@MainActor
@Test func theMessagesOfTheScanRender() async throws {
    let (data, dataNow) = shown(try statusOutput(dataDaysOld: 16))
    #expect(data.screen.footerWarning != nil)
    try await renderPanel(panel(data, now: dataNow), name: "status-data")

    let (error, errorNow) = shown(try statusOutput())
    error.apply(.failed("The scan stopped: the engine database is damaged."), now: errorNow)
    try await renderPanel(panel(error, now: errorNow), name: "status-error")

    let (long, longNow) = shown(try statusOutput())
    long.apply(.failed("The scan stopped: the engine database is damaged."), now: longNow)
    long.notificationFailed()
    long.summaryNotShown(cause: nil)
    try await renderPanel(panel(long, now: longNow), name: "status-failed-long")
}

// "Notifications are off" with "Turn on" when macOS has a "no", and with
// "Allow" when macOS has not asked (R198).
@MainActor
@Test(arguments: [(NotifyPermission.denied, "notifications-off"), (.notAsked, "notifications-not-asked")])
func theNotificationsMessageRenders(permission: NotifyPermission, name: String) async throws {
    let (presenter, now) = shown(try statusOutput())
    let teller = await tellerWith(permission)
    try await renderPanel(panel(presenter, now: now, teller: teller), name: "status-\(name)")
}

// The status zone shows "Notifications are off" from the state of the
// teller, which `StatusZoneSlot` observes (R198): the zone with a "no" of
// macOS differs from the zone with notifications allowed, and when macOS
// allows them while the panel shows, the zone becomes the allowed zone
// with no new panel. The rule of the line itself is in `StatusLineTests`;
// this test is the path from the teller to the zone.
@MainActor
@Test func theZoneFollowsTheNotificationsOfTheTeller() async throws {
    let (presenter, now) = shown(try statusOutput())
    let zone = PanelRegion.statusZone(height: 120)
    let allowed = try await HostedPanel(panel(presenter, now: now, teller: await tellerWith(.allowed))).pixels(zone)

    let notifier = FakeNotifier(.denied)
    let teller = Teller(notifier: notifier, clock: TestClock())
    await teller.refreshPermission()
    let hosted = await HostedPanel(panel(presenter, now: now, teller: teller))
    #expect(try await hosted.pixels(zone) != allowed, "the zone does not say that notifications are off")

    notifier.current = .allowed
    await teller.refreshPermission()
    #expect(try await hosted.pixels(zone) == allowed, "the zone did not follow the teller")
}

/// HangingDocker stands in for `flare-engine docker-events` that prints
/// nothing until its task is cancelled, so a launch waits.
private final class HangingDocker: DockerEventStreaming {
    func dockerEvents(_ onLine: @escaping @Sendable (DockerEventLine) -> Void) async -> Int32? {
        let (stop, finish) = AsyncStream<Void>.makeStream()
        await withTaskCancellationHandler {
            for await _ in stop {}
        } onCancel: {
            finish.finish()
        }
        return 0
    }
}

// "Docker was not running" with "Learn more" when the panel found no
// Docker.app, with "Launch Docker" when it did, and the waiting words with
// no button while the launch waits (R761).
@MainActor
@Test func theDockerMessageRenders() async throws {
    let output = try statusOutput(extra: ["not_checked": [notChecked("docker_not_running")]])
    let (presenter, now) = shown(output)
    let clock = TestClock()
    let launch = DockerLaunch(
        streamer: HangingDocker(), checker: PanelResultChecker(.locked), open: { _ in true }, dockerStarted: {},
        sleep: { try await clock.sleep(for: $0) })
    let app = URL(fileURLWithPath: "/Applications/Docker.app")
    try await renderPanel(panel(presenter, now: now), name: "status-docker-off")
    try await renderPanel(
        panel(presenter, now: now, findDocker: { app }, dockerLaunch: launch), name: "status-docker-launch")
    launch.launch(app: app)
    try await renderPanel(
        panel(presenter, now: now, findDocker: { app }, dockerLaunch: launch), name: "status-docker-starting")
    // The wait ends at its limit, so no task of the test waits after it.
    await clock.waitForSleepers(1)
    clock.advance(by: DockerLaunch.timeout)
    await eventually("the end of the wait") { !launch.starting }
}

/// QuietHelper is the drag helper of "Open Settings" as nothing, so no
/// window shows in a render.
@MainActor
private final class QuietHelper: AccessHelping {
    func show() {}
    func close() {}
}

// The Chrome note with "Learn more" with no controller, with "Open
// Settings" with one, and the waiting words with no button while the check
// after the person's return runs (R766).
@MainActor
@Test func theChromeNoteRenders() async throws {
    let output = try statusOutput(extra: ["not_checked": [notChecked("browser_data_not_readable")]])
    let (presenter, now) = shown(output)
    try await renderPanel(panel(presenter, now: now), name: "status-chrome")
    let gate = Gate()
    let access = ChromeAccessCheck(
        checker: PanelResultChecker(.locked, gate: gate), open: { _ in true }, helper: QuietHelper())
    try await renderPanel(panel(presenter, now: now, chromeAccess: access), name: "status-chrome-open-settings")
    // The press marks one check, and the next show of the panel runs it.
    access.openSettings()
    try await renderPanel(panel(presenter, now: now, chromeAccess: access), name: "status-chrome-checking")
    #expect(access.checking)
    gate.open()
    await eventually("the end of the check") { !access.checking }
}

// The Ignored list with notifications that need "Turn on": the zone shows
// the lamp (M17; `theNotificationsMessageShowsOnlyWithTheUpdates` holds the
// rule). It replaces the old render of a view opened on top
// (`a-view-opened-on-top`).
@MainActor
@Test func theIgnoredListWithNotificationsOffRenders() async throws {
    let output = try statusOutput(extra: [
        "ignored": [
            ["id": "app|old", "place": "mac", "kind": "app", "name": "Example Old", "location": "",
             "when": "today", "ignored_at": "2026-11-28T08:00:00Z", "by_agent": false]
        ]
    ])
    let (presenter, now) = shown(output)
    let model = PanelModel()
    model.showIgnored()
    let teller = await tellerWith(.denied)
    try await renderPanel(
        panel(presenter, now: now, model: model, teller: teller), name: "ignored-list-no-notifications-line")
}

// MARK: The states with no list

// The engine is missing from the bundle: the pane says the notice in the
// warning block, the header has no search and no scan button, and the zone
// the red lamp (Part B row 1, B8). An engine that needs an update says so in
// the pane, with the red lamp too (Part B row 2).
@MainActor
@Test func theStatesOfAnEngineRender() async throws {
    let presenter = Presenter()
    let now = try #require(ISO8601DateFormatter().date(from: scanTime))
    try await renderPanel(
        panel(presenter, now: now, notice: "The engine is missing from the app bundle"), name: "status-notice")

    let (old, oldNow) = shown(try statusOutput())
    old.apply(.needsUpdate(schema: 9), now: oldNow)
    #expect(old.screen.state == .needsUpdate)
    try await renderPanel(panel(old, now: oldNow), name: "status-needs-update")
}

// The first scan: the dim rows in the list, the big ring and the words of
// `firstScanMessage` in the pane, and the scan words in the zone. A first
// scan that could not finish has the still tile and its words, and the zone
// the error (Part B row 3).
@MainActor
@Test func theFirstScanRenders() async throws {
    let now = try #require(ISO8601DateFormatter().date(from: scanTime))
    let presenter = Presenter()
    presenter.applySaved(.noSavedScan, now: now)
    presenter.scanStarted()
    try await renderPanel(panel(presenter, now: now), name: "first-scan")

    // The ring takes the place of the still tile while the first scan runs
    // (R784), in both schemes. The pane holds only the tile and the words
    // of `firstScanMessage`, which are the same with and without a scan
    // that runs, so the pane differs only when it draws the ring. The ring
    // turns, so the test asks only for a difference, never for a stored
    // picture. With Reduce motion on, the tile stands still on purpose
    // (`firstScanTileTurns`), so the running pane is the still pane. The
    // test sets Reduce motion through the stand-in of the pane
    // (`panelReduceMotion`), so it does not depend on the setting of the Mac.
    let idle = Presenter()
    idle.applySaved(.noSavedScan, now: now)
    #expect(idle.screen.state == .firstScan && !idle.screen.scanning)
    for scheme in [ColorScheme.dark, .light] {
        for reduceMotion in [false, true] {
            let running = await HostedPanel(
                panel(presenter, now: now).environment(\.panelReduceMotion, reduceMotion), scheme: scheme)
            let still = await HostedPanel(
                panel(idle, now: now).environment(\.panelReduceMotion, reduceMotion), scheme: scheme)
            let same = try await running.pixels(.pane) == still.pixels(.pane)
            #expect(same == reduceMotion, "the ring of the first scan pane, Reduce motion \(reduceMotion), \(scheme)")
        }
    }

    let failed = Presenter()
    failed.applySaved(.noSavedScan, now: now)
    failed.apply(.failed("The scan stopped: the engine database is damaged."), now: now)
    #expect(failed.screen.state == .firstScan && failed.screen.footerError != nil)
    try await renderPanel(panel(failed, now: now), name: "first-scan-failed")
}

/// done is a row of the things that a scan found done, `ago` seconds
/// before the scan.
private func done(_ id: String, name: String, kind: String, ago: TimeInterval) throws -> [String: Any] {
    let generated = try #require(ISO8601DateFormatter().date(from: scanTime))
    return ["id": id, "name": name, "place": kind == "repo" ? "code" : "mac", "kind": kind, "when": "today",
            "done_at": ISO8601DateFormatter().string(from: generated.addingTimeInterval(-ago)), "finding_count": 2]
}

/// ignoredItems gives `count` ignored updates.
private func ignoredItems(_ count: Int) -> [[String: Any]] {
    (0..<count).map { index in
        ["id": "app|ignored\(index)", "place": "mac", "kind": "app", "name": "Example Ignored \(index)",
         "location": "", "when": "this_week", "ignored_at": "2026-11-27T08:00:00Z", "by_agent": false]
    }
}

// All clear: the illustration over today's words (M21), also in the
// shortest panel, with "Ignored N" in the list and no "up
// to date" while the person ignores updates (R549), the words of the Mac
// alone and the no-code row with no code folder (R746, B12), and "Fixed
// lately" with the things that a scan found done (M11). "Checked" leads
// the list in each of them: the Mac, the code when a folder exists, and
// Docker (`checkedAreas`).
@MainActor
@Test func allClearRenders() async throws {
    let (clear, now) = shown(try statusOutput([]))
    #expect(clear.screen.state == .allClear)
    try await renderPanel(panel(clear, now: now, codeFolders: 3), name: "all-clear")
    // The illustration and the words fit in the shortest panel too.
    try await renderPanel(
        panel(clear, now: now, codeFolders: 3), name: "all-clear-short",
        size: CGSize(width: Theme.panelWidth, height: Theme.panelMinHeight))

    let (ignored, ignoredNow) = shown(try statusOutput([], extra: ["ignored": ignoredItems(2)]))
    try await renderPanel(panel(ignored, now: ignoredNow, codeFolders: 3), name: "all-clear-ignored")

    try await renderPanel(panel(clear, now: now, noCodeFolders: true, codeFolders: 0), name: "all-clear-no-code")

    let fixed = try statusOutput(
        [],
        extra: [
            "done": [
                try done("app|vault", name: "Example Vault", kind: "app", ago: 2 * 3600),
                try done("runtime|curl", name: "curl", kind: "runtime", ago: 90 * 60),
                try done("repo|docs", name: "docs-site", kind: "repo", ago: 5 * 60),
            ],
            "ignored": ignoredItems(3),
        ])
    let (lately, latelyNow) = shown(fixed)
    try await renderPanel(
        panel(lately, now: latelyNow, update: "0.5.0", codeFolders: 1), name: "all-clear-fixed-lately")
}

// The "Update" pill of a ready update in the header (O5), in the state of a
// list.
@MainActor
@Test func theUpdatePillRenders() async throws {
    let (presenter, now) = shown(try sliceOutput())
    try await renderPanel(panel(presenter, now: now, update: "0.5.0"), name: "update")
}

// A scan runs with Reduce motion on while the zone shows a message: the ring
// of the header stands still, so the line "Scanning…" shows above the box
// (`statusScanWordsAbove`, R784), also with the "Update" pill in the header,
// whose layout does not change.
@MainActor
@Test func aScanWithReduceMotionSaysItsWordsAboveTheMessage() async throws {
    let (presenter, now) = shown(try statusOutput(extra: ["not_checked": [notChecked("docker_not_running")]]))
    presenter.scanStarted()
    try await renderPanel(
        panel(presenter, now: now).environment(\.panelReduceMotion, true),
        name: "status-scanning-reduce-motion-message")
    try await renderPanel(
        panel(presenter, now: now, update: "0.5.0").environment(\.panelReduceMotion, true),
        name: "status-scanning-reduce-motion-message-pill")
}

// The sentence of a message is the toggle of the status view (the
// prototype's `.notice-text`), and the button of the message is a control of
// its own under it: a real click on the sentence runs the click of the status
// line (`press`) and not the button, and a click on the button runs the
// button (`act`) and not the toggle. The zone holds "Notifications are off"
// with "Turn on" in a window that is ordered in off the screen, so AppKit
// delivers the mouse events of `NSWindow.sendEvent`.
@MainActor
@Test func aClickOnTheSentenceOfAMessageTogglesTheViewAndTheButtonActsAlone() async throws {
    var presses = 0
    var acted: [StatusAction] = []
    let width = Theme.listWidth - 1
    let hosting = NSHostingView(
        rootView: StatusZone(
            line: .message(.notificationsOff(.turnOn)), act: { acted.append($0) }, press: { presses += 1 },
            pressed: false, reduceMotion: true, scanWordsAbove: false
        )
        .frame(width: width)
        .fixedSize(horizontal: false, vertical: true))
    let window = NSWindow(
        contentRect: NSRect(x: 0, y: 0, width: width, height: 200), styleMask: [.borderless], backing: .buffered,
        defer: false)
    window.isReleasedWhenClosed = false
    window.contentView = hosting
    window.setFrameOrigin(NSPoint(x: -10_000, y: -10_000))
    window.orderFrontRegardless()
    defer {
        window.orderOut(nil)
        window.close()
    }
    for _ in 0..<20 {
        hosting.layoutSubtreeIfNeeded()
        window.setContentSize(hosting.fittingSize)
        await Task.yield()
    }
    let height = hosting.bounds.height
    func click(atTop top: CGFloat, x: CGFloat) async {
        // Window points start at the bottom left; `top` counts from the top.
        let point = NSPoint(x: x, y: height - top)
        for type in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            guard
                let event = NSEvent.mouseEvent(
                    with: type, location: point, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                    windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)
            else { continue }
            window.sendEvent(event)
        }
        for _ in 0..<5 { await Task.yield() }
    }
    // The first line of the sentence: 8 points of the zone and 8 of the box
    // above it, past the glyph.
    await click(atTop: 24, x: 80)
    #expect(presses == 1, "the click on the sentence did not toggle the view")
    #expect(acted.isEmpty, "the click on the sentence ran the button")
    // The button: 24 points high, with 5 points of the box and 8 of the zone
    // under it, at the left edge of the sentence.
    await click(atTop: height - 8 - 5 - 12, x: 8 + 10 + 23 + 12)
    #expect(acted == [.notifications(.turnOn)], "the click on the button did not run it")
    #expect(presses == 1, "the click on the button toggled the view")
}
