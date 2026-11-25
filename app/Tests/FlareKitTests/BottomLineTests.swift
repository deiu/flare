import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The one line at the bottom of the popover (redesign proposal 5.2). A
// message that lasts for months ("Notifications are off")
// must never take the line from a scan error or old data, and the note of
// an Ignore takes it only while the note lasts: when the note goes, the
// function runs again with no note and the status comes back. "Docker was
// not running" comes after "Notifications are off" (controller ruling of
// 2026-11-16 on R693), and the note of the Chrome folder that Flare cannot
// read is the lowest of all (R712), with "Open Settings" when the popover can
// open Full Disk Access (R766).

/// screen gives a screen with the footer error, the data warning and the
/// not checked reasons that a row asks for.
private func screen(error: Bool, oldData: Bool, notChecked: Set<String> = []) -> Screen {
    var screen = Screen.initial
    screen.state = .things
    screen.notCheckedReasons = notChecked
    if error {
        screen.footerError = Presenter.scanFailedLine
        screen.footerErrorDetail = "feedsync: read manifest: offline"
    }
    if oldData {
        screen.footerWarning = "The vulnerability data is 11 days old"
        screen.footerWarningPart = .top
    }
    return screen
}

/// The kind of a message, so a row names what wins and not its words.
enum BottomLineKind: Equatable {
    case ignored, error, data, notificationsOff, dockerOff, notChecked
}

private func kind(_ message: BottomMessage?) -> BottomLineKind? {
    switch message {
    case .ignored?: .ignored
    case .error?: .error
    case .data?: .data
    case .notificationsOff?: .notificationsOff
    case .dockerOff?: .dockerOff
    case .notChecked?: .notChecked
    case nil: nil
    }
}

// The ready update has its own line at the top of the main view (R791), so
// the bottom line shows the next message of the order, or none.
@Test func theBottomLineHasNoUpdateMessage() {
    let alone = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false), mainView: true,
        notifications: .allowed, notice: false)
    #expect(alone == nil)
    let withOff = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false), mainView: true,
        notifications: off, notice: false)
    #expect(kind(withOff) == .notificationsOff)
}

private let note = IgnoreNote(text: "Example ignored", undo: "app|/Applications/Example.app")
private let off = MacNotificationsLine.needed(.turnOn)
/// The reason of the Chrome data folder that Flare cannot read (R709).
private let chrome: Set<String> = ["browser_data_not_readable"]
/// The reasons of a scan with Docker off and the Chrome folder that Flare
/// cannot read.
private let dockerAndChrome: Set<String> = ["docker_not_running", "browser_data_not_readable"]

// The columns: the note, an error, old data, the main view, a
// notice, notifications off, the reasons of the not checked inputs, and the
// message that wins. The Chrome folder that Flare cannot read is in every
// row but the last two, so each row proves that its note does not win
// where another message shows (R712). Docker off is in the rows that name
// it, so each proves where it ranks (controller ruling of 2026-11-16 on
// R693).
@Test(arguments: [
    ("the note wins over an error", true, true, true, true, false, true, dockerAndChrome, BottomLineKind?.some(.ignored)),
    ("an error wins over old data", false, true, true, true, false, true, dockerAndChrome, .error),
    ("old data wins over notifications off", false, false, true, true, false, true, dockerAndChrome, .data),
    ("notifications off wins over Docker off", false, false, false, true, false, true, dockerAndChrome, .notificationsOff),
    ("notifications off wins over the Chrome note", false, false, false, true, false, true, chrome, .notificationsOff),
    ("Docker off wins over the Chrome note", false, false, false, true, false, false, dockerAndChrome, .dockerOff),
    ("Docker off shows outside the main view", false, false, false, false, false, true, dockerAndChrome, .dockerOff),
    ("an error wins over Docker off outside the main view", false, true, false, false, false, false, dockerAndChrome, .error),
    ("a notice hides Docker off", false, false, false, true, true, false, dockerAndChrome, nil),
    ("the Chrome note when nothing else shows", false, false, false, true, false, false, chrome, .notChecked),
    ("notifications off only in the main view", false, false, false, false, false, true, chrome, nil),
    ("the Chrome note only in the main view", false, false, false, false, false, false, chrome, nil),
    ("a notice shows only the note", false, true, true, true, true, true, chrome, nil),
    ("another not checked reason gives no note", false, false, false, true, false, false, ["folder_not_readable"], nil),
    ("nothing to say gives nil", false, false, false, true, false, false, [], nil),
] as [(String, Bool, Bool, Bool, Bool, Bool, Bool, Set<String>, BottomLineKind?)])
func bottomLineShowsTheMostSeriousMessage(
    row: String, hasNote: Bool, error: Bool, oldData: Bool, mainView: Bool, notice: Bool,
    notificationsOff: Bool, notChecked: Set<String>, want: BottomLineKind?
) {
    let message = bottomMessage(
        note: hasNote ? note : nil, screen: screen(error: error, oldData: oldData, notChecked: notChecked),
        mainView: mainView,
        notifications: notificationsOff ? off : .allowed, notice: notice)
    #expect(kind(message) == want, "\(row)")
}

// The note shows with a notice too, because an Undo must stay in reach, and
// each message carries the part of the Health tab that "Learn more" opens:
// for Docker off, the Docker group of the not checked list (R676), and for
// the Chrome note its own group (R712).
@Test func eachMessageCarriesWhatItsButtonNeeds() {
    let withNotice = bottomMessage(
        note: note, screen: screen(error: true, oldData: false), mainView: true, notifications: off,
        notice: true)
    #expect(withNotice == .ignored(note))
    #expect(withNotice?.learnMorePart == nil)
    let docker = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false, notChecked: ["docker_not_running"]), mainView: false,
        notifications: nil, notice: false)
    #expect(docker == .dockerOff(.learnMore))
    #expect(docker?.learnMorePart == .notChecked(reason: "docker_not_running"))
    let chromeNote = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false, notChecked: chrome), mainView: true,
        notifications: nil, notice: false)
    #expect(chromeNote?.learnMorePart == .notChecked(reason: "browser_data_not_readable"))
    let error = bottomMessage(
        note: nil, screen: screen(error: true, oldData: true), mainView: false, notifications: nil,
        notice: false)
    #expect(error == .error(words: Presenter.scanFailedLine, part: .top))
    #expect(error?.learnMorePart == .top)
    let line = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false), mainView: true,
        notifications: .needed(.allow), notice: false)
    #expect(line == .notificationsOff(.allow))
}

// The Docker line offers "Launch Docker" only when the popover found
// Docker.app and can launch it, and nothing while a launch waits, so it
// never shows a live button during the wait (owner, 2026-11-24; R761).
@Test(arguments: [
    ("no Docker.app keeps Learn more", false, false, DockerStart.learnMore),
    ("Docker.app gives Launch Docker", true, false, .launch),
    ("a wait wins over the button", true, true, .starting),
    ("a wait shows also with no Docker.app found now", false, true, .starting),
] as [(String, Bool, Bool, DockerStart)])
func theDockerLineOffersALaunchOnlyWhenItCanStartDocker(
    row: String, canLaunch: Bool, starting: Bool, want: DockerStart
) {
    #expect(DockerStart.of(canLaunch: canLaunch, starting: starting) == want, "\(row)")
}

// The offer changes the button of the Docker line, never its place in the
// order, and only the line with no Docker.app links to the Health tab: a
// line with "Launch Docker" or a wait has no "Learn more" (R761).
@Test(arguments: [
    (DockerStart.learnMore, HealthPart?.some(.notChecked(reason: "docker_not_running"))),
    (.launch, nil),
    (.starting, nil),
] as [(DockerStart, HealthPart?)])
func eachDockerOfferKeepsItsPlaceAndOnlyLearnMoreLinks(offer: DockerStart, link: HealthPart?) {
    let docker = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false, notChecked: dockerAndChrome), mainView: true,
        notifications: .allowed, notice: false, docker: offer)
    #expect(docker == .dockerOff(offer))
    #expect(docker?.learnMorePart == link)
    let notificationsOff = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false, notChecked: dockerAndChrome), mainView: true,
        notifications: off, notice: false, docker: offer)
    #expect(notificationsOff == .notificationsOff(.turnOn))
}

// The Chrome note offers "Open Settings" only when the popover has the
// controller that opens Full Disk Access, and nothing while the check after
// the person's return runs (owner, 2026-11-24; R766).
@Test(arguments: [
    ("no controller keeps Learn more", false, false, ChromeAccess.learnMore),
    ("a controller gives Open Settings", true, false, .openSettings),
    ("a check wins over the button", true, true, .checking),
] as [(String, Bool, Bool, ChromeAccess)])
func theChromeNoteOffersOpenSettingsOnlyWithAController(
    row: String, canOpen: Bool, checking: Bool, want: ChromeAccess
) {
    #expect(ChromeAccess.of(canOpen: canOpen, checking: checking) == want, "\(row)")
}

// The offer changes the button of the Chrome note and, while the check
// runs, its words, never its place: "Notifications are off" and Docker off
// still win, and another not checked reason still gives no note. Only the
// note with no controller links to the Health tab (R766).
@Test(arguments: [
    (ChromeAccess.learnMore, BottomLineWords.chromeNotChecked, HealthPart?.some(.notChecked(reason: "browser_data_not_readable"))),
    (.openSettings, BottomLineWords.chromeNotChecked, nil),
    (.checking, BottomLineWords.chromeChecking, nil),
] as [(ChromeAccess, String, HealthPart?)])
func eachChromeOfferKeepsItsPlaceAndOnlyLearnMoreLinks(offer: ChromeAccess, words: String, link: HealthPart?) {
    let message = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false, notChecked: chrome), mainView: true,
        notifications: .allowed, notice: false, chrome: offer)
    #expect(message == .notChecked(words: words, part: .notChecked(reason: "browser_data_not_readable"), access: offer))
    #expect(message?.learnMorePart == link)
    let notificationsOff = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false, notChecked: chrome), mainView: true,
        notifications: off, notice: false, chrome: offer)
    #expect(notificationsOff == .notificationsOff(.turnOn))
    let docker = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false, notChecked: dockerAndChrome), mainView: true,
        notifications: .allowed, notice: false, chrome: offer)
    #expect(docker == .dockerOff(.learnMore))
    let otherReason = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false, notChecked: ["folder_not_readable"]), mainView: true,
        notifications: .allowed, notice: false, chrome: offer)
    #expect(otherReason == nil)
}

// The popover gives the line back when the note of an Ignore goes after its
// 5 seconds (R550, R693): the line observes the ignore controller, so the
// popover loses the note's line with no other change to redraw it. A
// popover that kept the old drawing stayed 40 points too tall, with the
// note in place, until the next scan.
@MainActor
@Test func thePopoverGivesTheLineBackWhenTheNoteGoes() async throws {
    let output = try smallOutput()
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let sleep = ManualSleep()
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { try await sleep.sleep($0) }, scanNow: {})
    let thing = try #require(try decodeScanOutput(Data(contentsOf: engineOutputFixture())).things.first)
    let popover = { PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, ignore: ignore) }
    let hosting = NSHostingView(rootView: popover())
    let quiet = hosting.fittingSize.height
    await ignore.ignore(thing)
    #expect(ignore.note != nil)
    await layoutTurns(hosting)
    #expect(hosting.fittingSize.height >= quiet + BottomLineView.minHeight)
    for _ in 0..<1_000 where sleep.durations.isEmpty { await Task.yield() }
    sleep.wake(0)
    for _ in 0..<1_000 where ignore.note != nil { await Task.yield() }
    #expect(ignore.note == nil)
    await layoutTurns(hosting)
    #expect(hosting.fittingSize.height == quiet)
}

/// layoutTurns lays the view out and gives the queued tasks their turns,
/// with no sleep, so a change of an observed object reaches the drawing.
@MainActor
private func layoutTurns(_ hosting: NSView) async {
    for _ in 0..<200 {
        hosting.layoutSubtreeIfNeeded()
        await Task.yield()
    }
}

// A failed Ignore gives the engine's reason in full (R550), so its note has
// no line limit; every other message keeps two lines.
@MainActor
@Test func aFailedIgnoreShowsItsWholeReason() {
    let failed = IgnoreNote(text: "Flare could not ignore Example. " + String(repeating: "reason ", count: 40), undo: nil)
    #expect(BottomLineView.lineLimit(.ignored(failed)) == nil)
    #expect(BottomLineView.lineLimit(.ignored(note)) == 2)
    #expect(BottomLineView.lineLimit(.error(words: Presenter.scanFailedLine, part: .top)) == 2)
}
