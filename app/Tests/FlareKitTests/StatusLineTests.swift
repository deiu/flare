import Foundation
import Testing

@testable import FlareKit

// The status zone at the bottom of the list column of the two-part panel
// (plan of the two-part panel, Task 7; M17, B8, B18, R801): a message of
// `bottomMessage` wins; else the red lamp of a notice or an engine that
// needs an update, the scan words of the first scan or of a scan with Reduce
// motion, or the lamp with the verdict of the status view and the time of
// the last scan, and no line at all while Flare works fine.

private let now = Date(timeIntervalSinceReferenceDate: 800_000_000)
private let working = HealthVerdict(light: .fresh, words: HealthVerdict.working, line: nil)
private let attention = HealthVerdict(light: .stale, words: HealthVerdict.attention, line: nil)
private let noLight = HealthVerdict(light: nil, words: HealthVerdict.working, line: nil)
private let yellow = HealthVerdict(light: .aging, words: HealthVerdict.working, line: nil)
// The tab never pairs a red light with "Flare is working"; the row keeps the
// light alone, so a rule that reads only the words fails it.
private let redLight = HealthVerdict(light: .stale, words: HealthVerdict.working, line: nil)
// A part that failed after a good output: the light is green and the tab
// says "Flare needs attention", so the words alone make the lamp red.
private let attentionGreen = HealthVerdict(light: .fresh, words: HealthVerdict.attention, line: nil)

/// statusScreen gives a screen of the results of a scan, with its last scan
/// `ago` seconds before `now` (none for nil).
private func statusScreen(
    state: Screen.State = .things, ago: TimeInterval? = 120, scanning: Bool = false
) -> Screen {
    var screen = Screen.initial
    screen.state = state
    screen.lastScan = ago.map { now.addingTimeInterval(-$0) }
    screen.scanning = scanning
    return screen
}

// Each row: the message of the bottom line, the screen, the notice, Reduce
// motion, the verdict of the status view, and the line that the zone shows
// (nil for no line).
@Test(arguments: [
    ("a message wins over a running scan", BottomMessage.data(words: "Old data", part: .top),
     statusScreen(scanning: true), false, false, working,
     StatusLine?.some(.message(.data(words: "Old data", part: .top)))),
    ("a message shows while Flare works fine", .data(words: "Old data", part: .top), statusScreen(), false,
     false, working, .message(.data(words: "Old data", part: .top))),
    ("the first scan gives the scan words", nil, statusScreen(state: .firstScan, ago: nil, scanning: true), false,
     false, noLight, .scanning),
    ("a scan with Reduce motion gives the scan words", nil, statusScreen(scanning: true), false, true, working,
     .scanning),
    ("a scan with Reduce motion gives the scan words over a warm lamp", nil,
     statusScreen(ago: 25 * 3600, scanning: true), false, true, working, .scanning),
    ("a scan after a last scan while Flare works fine gives no line", nil, statusScreen(scanning: true), false,
     false, working, nil),
    ("a scan after a last scan keeps the warm lamp", nil, statusScreen(ago: 25 * 3600, scanning: true), false,
     false, working, .lamp(tone: .aging, words: "Flare is working. Checked yesterday")),
    ("a scan after a last scan keeps the red lamp", nil, statusScreen(scanning: true), false, false, attention,
     .lamp(tone: .attention, words: "Flare needs attention. Checked 2 min ago")),
    ("a scan after a last scan keeps the quiet lamp", nil, statusScreen(scanning: true), false, false, noLight,
     .lamp(tone: .quiet, words: "Flare is working. Checked 2 min ago")),
    ("a notice gives the red lamp and the attention words alone", nil, statusScreen(state: .firstScan, ago: nil),
     true, false, working, .lamp(tone: .attention, words: HealthVerdict.attention)),
    ("a notice wins over a running scan", nil, statusScreen(state: .firstScan, ago: nil, scanning: true), true,
     true, working, .lamp(tone: .attention, words: HealthVerdict.attention)),
    ("an engine that needs an update gives the red lamp", nil, statusScreen(state: .needsUpdate), false, false,
     working, .lamp(tone: .attention, words: HealthVerdict.attention)),
    ("an engine that needs an update wins over a running scan", nil,
     statusScreen(state: .needsUpdate, scanning: true), false, true, working,
     .lamp(tone: .attention, words: HealthVerdict.attention)),
    ("a working verdict gives no line", nil, statusScreen(), false, false, working, nil),
    ("a late scan gives the warm lamp", nil, statusScreen(ago: 25 * 3600), false, false, working,
     .lamp(tone: .aging, words: "Flare is working. Checked yesterday")),
    ("a scan of 23 hours is not late, so no line", nil, statusScreen(ago: 23 * 3600), false, false, working, nil),
    ("an attention verdict is red, never working", nil, statusScreen(), false, false, attention,
     .lamp(tone: .attention, words: "Flare needs attention. Checked 2 min ago")),
    ("an attention verdict stays red when the scan is late too", nil, statusScreen(ago: 25 * 3600), false, false,
     attention, .lamp(tone: .attention, words: "Flare needs attention. Checked yesterday")),
    ("no last scan gives the verdict words alone", nil, statusScreen(state: .firstScan, ago: nil), false, false,
     attention, .lamp(tone: .attention, words: HealthVerdict.attention)),
    ("no light gives the quiet lamp", nil, statusScreen(), false, false, noLight,
     .lamp(tone: .quiet, words: "Flare is working. Checked 2 min ago")),
    ("a yellow light gives the warm lamp", nil, statusScreen(), false, false, yellow,
     .lamp(tone: .aging, words: "Flare is working. Checked 2 min ago")),
    ("a red light gives the red lamp", nil, statusScreen(), false, false, redLight,
     .lamp(tone: .attention, words: "Flare is working. Checked 2 min ago")),
    ("a late scan with no light gives the warm lamp", nil, statusScreen(ago: 25 * 3600), false, false, noLight,
     .lamp(tone: .aging, words: "Flare is working. Checked yesterday")),
    ("attention with a green light is red", nil, statusScreen(), false, false, attentionGreen,
     .lamp(tone: .attention, words: "Flare needs attention. Checked 2 min ago")),
    ("Reduce motion with no scan changes nothing", nil, statusScreen(), false, true, working, nil),
] as [(String, BottomMessage?, Screen, Bool, Bool, HealthVerdict, StatusLine?)])
func eachStateGivesItsStatusLine(
    row: String, message: BottomMessage?, screen: Screen, notice: Bool, reduceMotion: Bool, verdict: HealthVerdict,
    want: StatusLine?
) {
    #expect(
        statusLine(
            message: message, screen: screen, notice: notice, reduceMotion: reduceMotion, verdict: { verdict },
            now: now) == want,
        "\(row)")
}

// With Reduce motion the ring of the header stands still, so while a scan
// runs and the zone shows a message, the line "Scanning…" shows above the
// message box. With motion the turning ring says it. A lamp or the scan
// words line never gets a second line.
private let docker = StatusLine.message(.dockerOff(.launch))

@Test(arguments: [
    ("a message during a scan with Reduce motion has the words above", docker, true, true, true),
    ("a message during a scan with motion has none", docker, true, false, false),
    ("a message with no scan has none", docker, false, true, false),
    ("the scan words line has no second line", StatusLine.scanning, true, true, false),
    ("a lamp has no second line", StatusLine.lamp(tone: .attention, words: HealthVerdict.attention), true, true,
     false),
    ("no line has no second line", nil, true, true, false),
] as [(String, StatusLine?, Bool, Bool, Bool)])
func theScanWordsShowAboveAMessageOnlyWithReduceMotion(
    row: String, line: StatusLine?, scanning: Bool, reduceMotion: Bool, want: Bool
) {
    #expect(statusScanWordsAbove(line: line, scanning: scanning, reduceMotion: reduceMotion) == want, "\(row)")
}

// The no-code row is as high as the action bar only while the zone shows
// nothing, because then the row is the last block of the list column and its
// hairline must be the line of the bar. Under any line or box it keeps its
// own height, and the zone holds the line of the bar.
@Test(arguments: [
    ("no line: the row is as high as the bar", nil, ActionBar.height),
    ("a lamp: the row keeps its height", StatusLine.lamp(tone: .aging, words: HealthVerdict.attention),
     noCodeRowOwnHeight),
    ("the scan words: the row keeps its height", StatusLine.scanning, noCodeRowOwnHeight),
    ("a message: the row keeps its height", docker, noCodeRowOwnHeight),
] as [(String, StatusLine?, CGFloat)])
func theNoCodeRowMeetsTheBarOnlyWhenTheZoneShowsNothing(row: String, line: StatusLine?, want: CGFloat) {
    #expect(noCodeRowHeight(zone: line) == want, "\(row)")
}

// The verdict reads every input that Flare did not check, so the line asks
// for it only when the lamp decides: never under a message, with a notice
// or an engine that needs an update, or for the scan words of the first
// scan or of a scan with Reduce motion. A scan after a last scan with motion
// asks, because the lamp decides then whether a line shows.
@Test func theLineAsksForTheVerdictOnlyWhenTheLampDecides() {
    var asked = 0
    let verdict = { () -> HealthVerdict in
        asked += 1
        return working
    }
    func line(_ message: BottomMessage?, _ screen: Screen, reduceMotion: Bool = false) {
        _ = statusLine(
            message: message, screen: screen, notice: false, reduceMotion: reduceMotion, verdict: verdict, now: now)
    }
    line(.data(words: "Old data", part: .top), statusScreen())
    line(nil, statusScreen(state: .firstScan, ago: nil, scanning: true))
    line(nil, statusScreen(scanning: true), reduceMotion: true)
    line(nil, statusScreen(state: .needsUpdate))
    #expect(asked == 0)
    line(nil, statusScreen())
    #expect(asked == 1)
    line(nil, statusScreen(scanning: true))
    #expect(asked == 2)
}

// A first scan that is not running has no output, so the verdict of the
// status view is "Flare needs attention" and the line never says that Flare
// works with nothing to show (doubt-means-not-sure). The verdict comes from
// the same three steps as the status view (`healthReading`).
@Test func aFirstScanWithNoOutputIsNotWorking() {
    let screen = statusScreen(state: .firstScan, ago: nil)
    let verdict = statusVerdict(output: nil, screen: screen, now: now)
    #expect(
        statusLine(message: nil, screen: screen, notice: false, reduceMotion: false, verdict: { verdict }, now: now)
            == .lamp(tone: .attention, words: HealthVerdict.attention))
}

/// verdictOutput gives an output of a scan two minutes before `now`, with
/// vulnerability data `dataDaysOld` days old.
private func verdictOutput(dataDaysOld: Double) throws -> ScanOutput {
    let iso = ISO8601DateFormatter()
    let generated = now.addingTimeInterval(-120)
    let body: [String: Any] = [
        "schema": 4, "generated": iso.string(from: generated),
        "feed_generated": iso.string(from: generated.addingTimeInterval(-dataDaysOld * 86400)),
        "things": [[String: Any]](),
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

// The verdict of the line reads the output, the screen and the time as the
// status view does: fresh data gives "Flare is working" with the green light,
// old data the red light and "Flare needs attention", and a scan that failed
// after a good output "Flare needs attention" with the green light.
@Test(arguments: [
    ("fresh data works", 0.0, false, HealthVerdict.working, Freshness?.some(.fresh)),
    ("old data needs attention", 20.0, false, HealthVerdict.attention, .stale),
    ("a failed scan needs attention", 0.0, true, HealthVerdict.attention, .fresh),
] as [(String, Double, Bool, String, Freshness?)])
func theVerdictOfTheLineReadsTheOutput(
    row: String, dataDaysOld: Double, failed: Bool, words: String, light: Freshness?
) throws {
    let output = try verdictOutput(dataDaysOld: dataDaysOld)
    var screen = statusScreen()
    if failed {
        screen.footerError = Presenter.scanFailedLine
        screen.footerErrorDetail = "exit status 1"
    }
    let verdict = statusVerdict(output: output, screen: screen, now: now)
    #expect(verdict.words == words, "\(row)")
    #expect(verdict.light == light, "\(row)")
}

private let chromePart = HealthPart.notChecked(reason: "browser_data_not_readable")

// The button under the sentence of a message: no button while a wait
// answers what a press would ask (R761, R766), "Learn more" at the part of
// the message always, because it opens the status view of the panel and
// needs no Settings window (plan Task 11, which changes R812 point 11), and
// the button of its own for notifications, Docker and the Chrome note. The
// glyph is red only for an error and warm for the messages about what the
// results miss.
@Test(arguments: [
    ("an error has Learn more at its part", BottomMessage.error(words: "The last scan failed.", part: .failedAreas),
     StatusAction?.some(.learnMore(.failedAreas)), MessageTone.error),
    ("old data has Learn more", .data(words: "Old data", part: .top), .learnMore(.top), .warning),
    ("notifications off has its own button", .notificationsOff(.turnOn), .notifications(.turnOn), .quiet),
    ("Docker off with Docker.app has Launch Docker", .dockerOff(.launch), .launchDocker, .warning),
    ("Docker off while it starts has no button", .dockerOff(.starting), nil, .warning),
    ("Docker off with no Docker.app has Learn more at the Docker group", .dockerOff(.learnMore),
     .learnMore(.notChecked(reason: "docker_not_running")), .warning),
    ("the Chrome note has Open Settings", .notChecked(words: "Chrome", part: chromePart, access: .openSettings),
     .openSettings, .warning),
    ("the Chrome note while its check runs has no button",
     .notChecked(words: "Chrome", part: chromePart, access: .checking), nil, .warning),
    ("the Chrome note with no controller has Learn more",
     .notChecked(words: "Chrome", part: chromePart, access: .learnMore), .learnMore(chromePart), .warning),
] as [(String, BottomMessage, StatusAction?, MessageTone)])
func eachMessageGivesItsButtonAndTone(row: String, message: BottomMessage, want: StatusAction?, tone: MessageTone) {
    #expect(statusAction(message) == want, "\(row)")
    #expect(message.glyph.tone == tone, "\(row)")
}

// The wait of a Docker launch has its own words, which replace the words
// of the Docker message, so a person sees that Flare waits and not the old
// offer.
@Test func theDockerWaitSaysThatFlareWaits() {
    #expect(BottomMessage.dockerOff(.starting).words == BottomLineWords.dockerStarting)
}

// Only the list of updates is the main view of `bottomMessage` (M17): with
// the Ignored list in the column, notifications that need "Turn on" give
// the lamp, and with the updates they give the message.
@Test(arguments: [
    ("the Ignored list gives the lamp", PanelModel.Mode.ignored, false),
    ("the updates give the message", .updates, true),
] as [(String, PanelModel.Mode, Bool)])
func theNotificationsMessageShowsOnlyWithTheUpdates(row: String, mode: PanelModel.Mode, message: Bool) {
    let inputs = StatusInputs(
        screen: statusScreen(), mode: mode, notice: false, canLaunchDocker: false, canOpenChrome: false, output: nil,
        now: now)
    let line = inputs.line(
        notifications: MacNotificationsLine(switchOn: true, permission: .denied), dockerStarting: false,
        chromeChecking: false, reduceMotion: false)
    if message {
        #expect(line == .message(.notificationsOff(.turnOn)), "\(row)")
    } else {
        #expect(line == .lamp(tone: .attention, words: "Flare needs attention. Checked 2 min ago"), "\(row)")
    }
}

// "Learn more" is a toggle of the status view, as in the prototype
// (`learnMoreCloses`): it closes the view only while the view shows and the
// part of the message shows there already; in every other case it opens the
// view at the part, or brings the part into sight. A part with a row shows
// when its row shows open, also the row of an ask that waits; a part with no
// row (the top, or a part that the page no longer has) shows only at the top:
// the place of an ask that waits decides, else the place where the last ask
// put the view. The top with a failed scan is the row of that failure. The
// page has a failed area and two not checked reasons.
@MainActor
@Test(arguments: [
    ("the view is closed", StatusViewState?.none, HealthPart.notChecked(reason: "folder_not_found"), false, false),
    ("the person opened the row of the part", StatusViewState(open: [.notChecked("folder_not_found")]),
     .notChecked(reason: "folder_not_found"), false, true),
    ("an ask for the part waits", StatusViewState(asked: .notChecked(reason: "folder_not_found")),
     .notChecked(reason: "folder_not_found"), false, true),
    ("only another row shows open", StatusViewState(open: [.problem("partFailed")]),
     .notChecked(reason: "folder_not_found"), false, false),
    ("the person closed the row of the part", StatusViewState(), .failedAreas, false, false),
    ("the top with no ask, the view last went to the top", StatusViewState(place: nil), .top, false, true),
    ("the top with no ask, the view last went to a row far down",
     StatusViewState(place: .notChecked("not_in_mapping")), .top, false, false),
    ("the top while the ask for the top waits", StatusViewState(asked: .top), .top, false, true),
    ("the top while the ask for the top waits, the view last went to a row far down",
     StatusViewState(asked: .top, place: .notChecked("not_in_mapping")), .top, false, true),
    ("the top while an ask for a row far down waits", StatusViewState(asked: .notChecked(reason: "not_in_mapping")),
     .top, false, false),
    ("a part that the page no longer has, with no ask", StatusViewState(),
     .notChecked(reason: "docker_not_running"), false, true),
    ("the top of a failed scan, its row open", StatusViewState(open: [.problem("lastScanFailed")]), .top, true,
     true),
    ("the top of a failed scan, its row closed", StatusViewState(), .top, true, false),
] as [(String, StatusViewState?, HealthPart, Bool, Bool)])
func learnMoreClosesTheViewOnlyWhenItsPartShows(
    row: String, status: StatusViewState?, part: HealthPart, scanFailed: Bool, closes: Bool
) throws {
    let page = healthPage(try healthProblemsOutput())
    #expect(learnMoreCloses(part, status: status, page: page, scanFailed: scanFailed) == closes, "\(row)")
}

// The tooltip of "Learn more" says what the press does now: the rule above
// gives it, as it gives the press, so the two never differ. A message with
// no "Learn more" has none to ask.
@MainActor
@Test func theTooltipOfLearnMoreSaysWhatThePressDoes() throws {
    let (presenter, shown) = try healthPresenter("problems")
    let inputs = StatusInputs(
        screen: presenter.screen, mode: .updates, notice: false, canLaunchDocker: false, canOpenChrome: false,
        output: presenter.output, now: shown)
    let line = inputs.line(notifications: nil, dockerStarting: false, chromeChecking: false, reduceMotion: false)
    guard case .message(let message) = line, let action = statusAction(message), case .learnMore = action else {
        Issue.record("the message has no Learn more: \(String(describing: line))")
        return
    }
    let open = StatusViewState(asked: message.learnMorePart)
    #expect(!inputs.learnMoreClosesView(line, status: nil))
    #expect(action.help(closes: inputs.learnMoreClosesView(line, status: nil)) == StatusLineWords.showDetails)
    #expect(inputs.learnMoreClosesView(line, status: open))
    #expect(action.help(closes: inputs.learnMoreClosesView(line, status: open)) == StatusLineWords.hideDetails)
    let quiet = StatusInputs(
        screen: statusScreen(), mode: .updates, notice: false, canLaunchDocker: false, canOpenChrome: false,
        output: presenter.output, now: shown)
    let notifications = quiet.line(
        notifications: MacNotificationsLine(switchOn: true, permission: .denied), dockerStarting: false,
        chromeChecking: false, reduceMotion: false)
    #expect(notifications == .message(.notificationsOff(.turnOn)))
    #expect(!quiet.learnMoreClosesView(notifications, status: open))
}
