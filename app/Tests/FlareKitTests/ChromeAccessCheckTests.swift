import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// "Open Settings" of the Chrome note (owner, 2026-11-24; R766 to R769): the
// press opens Full Disk Access in System Settings, and the next time the
// panel shows, Flare checks the Mac area once when it still cannot
// read Chrome's data. The opener and the checker are fakes, so no test opens
// System Settings or runs a scan, and nothing sleeps.

/// The not checked reasons of a scan that could not read Chrome's data.
private let chromeBlocked: Set<String> = ["browser_data_not_readable"]

/// AreaChecker records the area of each check and gives `result`. With a
/// gate, a check waits until the test opens it.
@MainActor
private final class AreaChecker: CheckRequesting {
    var areas: [ScanArea] = []
    var gate: Gate?
    var result: ScanResult = .locked

    func check(_ area: ScanArea) async -> ScanResult {
        areas.append(area)
        await gate?.wait()
        return result
    }
}

/// FakeHelper is the drag helper as a flag, so no window shows.
@MainActor
private final class FakeHelper: AccessHelping {
    var shows = false

    func show() { shows = true }
    func close() { shows = false }
}

/// AccessRig is one controller with its fakes.
@MainActor
private final class AccessRig {
    let checker = AreaChecker()
    let helper = FakeHelper()
    var opened: [URL] = []
    var opens = true
    var access: ChromeAccessCheck!

    init() {
        access = ChromeAccessCheck(
            checker: checker,
            open: { [unowned self] url in
                opened.append(url)
                return opens
            },
            helper: helper)
    }
}

// The press opens the fixed Full Disk Access URL, and only the next panel
// show decides the check: one check of the Mac area when the reason is
// still there, none when a scan in between read the folder, none with no
// press, and none when nothing opened. A second show never checks again,
// because the show that came first cleared the mark (R768).
@MainActor
@Test(arguments: [
    ("the reason still there gives one check of the Mac", true, true, chromeBlocked, [ScanArea.mac]),
    ("the reason gone clears the mark with no check", true, true, Set<String>(), []),
    ("no press gives no check", false, true, chromeBlocked, []),
    ("an open that failed marks nothing", true, false, chromeBlocked, []),
] as [(String, Bool, Bool, Set<String>, [ScanArea])])
func theNextPanelShowAfterThePressChecksTheMacOnce(
    row: String, press: Bool, opens: Bool, reasons: Set<String>, want: [ScanArea]
) async {
    let rig = AccessRig()
    rig.opens = opens
    if press { rig.access.openSettings() }
    #expect(rig.opened == (press ? [ChromeAccessCheck.settingsURL] : []), "\(row)")
    #expect(rig.checker.areas.isEmpty, "\(row): the press itself checked")

    rig.access.panelShown(reasons: reasons)
    await settle()
    // The second show still has the reason, so only a mark that the first
    // show left behind could check here.
    rig.access.panelShown(reasons: chromeBlocked)
    await settle()
    #expect(rig.checker.areas == want, "\(row)")
    #expect(!rig.access.checking, "\(row)")
}

// One check at a time: a second press before the person comes back (possible
// only when the panel did not close) only opens System Settings again, and the line waits with no button while the
// check runs, also when the panel shows again during it (R766, R768).
@MainActor
@Test func aSecondPressOpensAgainAndTheLineWaitsWhileTheOneCheckRuns() async {
    let rig = AccessRig()
    let gate = Gate()
    rig.checker.gate = gate
    rig.access.openSettings()
    rig.access.openSettings()
    #expect(rig.opened == [ChromeAccessCheck.settingsURL, ChromeAccessCheck.settingsURL])

    rig.access.panelShown(reasons: chromeBlocked)
    await eventually("the check") { rig.checker.areas == [.mac] }
    #expect(rig.access.checking)
    rig.access.panelShown(reasons: chromeBlocked)
    await settle()
    #expect(rig.checker.areas == [.mac])

    gate.open()
    await eventually("the end of the check") { !rig.access.checking }
    #expect(rig.checker.areas == [.mac])
}

// The panel runs the check from its panel-show hook, with the reasons of
// the output that it shows, and its status zone follows the controller:
// "Open Settings" with a controller, "Learn more" with no controller, the
// waiting words while the check runs, and the button again
// when the check ends with the folder still blocked (R766, R768). The
// press goes through the controller, and the hosted panel's first appear is
// the panel show.
@MainActor
@Test func thePanelChecksOnItsNextShowAndFollowsTheCheck() async throws {
    let output = try outputWithChromeBlocked()
    let now = output.generated.addingTimeInterval(120)
    let presenter = Presenter()
    presenter.apply(.output(output), now: now)
    let rig = AccessRig()
    let gate = Gate()
    rig.checker.gate = gate
    // The waiting zone is the waiting words with no button. Its pixels come
    // from the waiting message drawn alone, which shares the branch of the
    // state that it checks; so the proof that it has no button comes from
    // another branch of `statusAction`: the same words with "Open Settings"
    // make a taller box, because the button sits under the sentence. The
    // message of a Docker that starts is no reference, because it shares
    // the branch of the waiting message. Its height is the band that every
    // picture takes.
    let waiting = try await zoneAlone(
        .message(
            .notChecked(
                words: BottomLineWords.chromeChecking, part: .notChecked(reason: "browser_data_not_readable"),
                access: .checking)))
    let withButton = try await zoneAlone(
        .message(
            .notChecked(
                words: BottomLineWords.chromeChecking, part: .notChecked(reason: "browser_data_not_readable"),
                access: .openSettings)))
    #expect(waiting.height < withButton.height, "the waiting zone has a button")
    let zone = PanelRegion.statusZone(height: waiting.height)

    let noController = await HostedPanel(PanelView(presenter: presenter, model: PanelModel(), now: now, scanNow: {}))
    let button = await HostedPanel(
        PanelView(presenter: presenter, model: PanelModel(), now: now, scanNow: {}, chromeAccess: rig.access))
    let openSettings = try await button.pixels(zone)
    #expect(try await noController.pixels(zone) != openSettings, "the zone is the same with no controller")
    #expect(rig.checker.areas.isEmpty, "a show with no press checked")

    rig.access.openSettings()
    let back = await HostedPanel(
        PanelView(presenter: presenter, model: PanelModel(), now: now, scanNow: {}, chromeAccess: rig.access))
    await eventually("the check") { rig.checker.areas == [.mac] }
    #expect(try await back.pixels(zone) == waiting.pixels, "the zone while the check runs is not the words alone")

    gate.open()
    await eventually("the end of the check") { !rig.access.checking }
    #expect(try await back.pixels(zone) == openSettings, "the button did not come back")
    #expect(rig.checker.areas == [.mac])
}

/// CheckAnswer is what the check after the return gives.
enum CheckAnswer: Sendable {
    case locked, chromeRead, chromeBlocked

    func result() throws -> ScanResult {
        switch self {
        case .locked: .locked
        case .chromeRead: .output(try outputWithChromeReadable())
        case .chromeBlocked: .output(try outputWithChromeBlocked())
        }
    }
}

// The drag helper shows only after an open that worked, and closes when
// Flare can read Chrome: a check whose output has no Chrome note, or a panel
// show of an output with no note (a scan in between read the folder). A
// check whose output still has the note, a locked check, and a show of a
// screen with no output (its reasons are empty, but say nothing about
// Chrome) keep it (R770, R773).
@MainActor
@Test(arguments: [
    ("an open that worked shows the helper", true, false, chromeBlocked, true, CheckAnswer.locked, true),
    ("an open that failed shows none", false, false, chromeBlocked, true, .locked, false),
    ("a check that reads Chrome closes it", true, true, chromeBlocked, true, .chromeRead, false),
    ("a check that still cannot read Chrome keeps it", true, true, chromeBlocked, true, .chromeBlocked, true),
    ("a locked check keeps it", true, true, chromeBlocked, true, .locked, true),
    ("a show of an output with the note gone closes it with no check", true, true, Set<String>(), true, .locked, false),
    ("a show with no output keeps it", true, true, Set<String>(), false, .locked, true),
] as [(String, Bool, Bool, Set<String>, Bool, CheckAnswer, Bool)])
func theHelperShowsAfterTheOpenAndClosesWhenFlareReadsChrome(
    row: String, opens: Bool, comesBack: Bool, reasons: Set<String>, outputShown: Bool, answer: CheckAnswer,
    want: Bool
) async throws {
    let rig = AccessRig()
    rig.opens = opens
    rig.checker.result = try answer.result()
    rig.access.openSettings()
    if comesBack {
        rig.access.panelShown(reasons: reasons, outputShown: outputShown)
        await eventually("the end of the check") { !rig.access.checking }
        await settle()
    }
    #expect(rig.helper.shows == want, "\(row)")
}

/// outputWithChromeBlocked is the small fixture with the not checked entry
/// that a scan gives when macOS keeps Flare out of Chrome's data (R709). Its
/// feed is as new as the scan, so the warning of old data does not take the
/// bottom line.
private func outputWithChromeBlocked() throws -> ScanOutput {
    let url = try engineOutputFixture()
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    json["feed_generated"] = json["generated"]
    json["not_checked"] = [
        [
            "kind": "extension", "name": "Chrome extensions",
            "location": "/Users/example/Library/Application Support/Google/Chrome",
            "reason": "browser_data_not_readable",
        ]
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

/// outputWithChromeReadable is the small fixture with no not checked entry,
/// the output of a scan that could read Chrome's data.
private func outputWithChromeReadable() throws -> ScanOutput {
    let url = try engineOutputFixture()
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    json["feed_generated"] = json["generated"]
    json["not_checked"] = [[String: Any]]()
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}
