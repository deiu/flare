import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The one line at the bottom of the popover (redesign proposal 5.2). A
// message that lasts for months ("Notifications are off", a ready update)
// must never take the line from a scan error or old data, and the note of
// an Ignore takes it only while the note lasts: when the note goes, the
// function runs again with no note and the status comes back. The note of
// the Chrome folder that Flare cannot read is the lowest of all (R712).

/// screen gives a screen with the footer error, the data warning and the
/// not checked reason that a row asks for.
private func screen(error: Bool, oldData: Bool, notChecked: String? = nil) -> Screen {
    var screen = Screen.initial
    screen.state = .things
    if let notChecked {
        screen.notCheckedReasons = [notChecked]
    }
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
    case ignored, error, data, update, notificationsOff, notChecked
}

private func kind(_ message: BottomMessage?) -> BottomLineKind? {
    switch message {
    case .ignored?: .ignored
    case .error?: .error
    case .data?: .data
    case .update?: .update
    case .notificationsOff?: .notificationsOff
    case .notChecked?: .notChecked
    case nil: nil
    }
}

private let note = IgnoreNote(text: "Example ignored", undo: "app|/Applications/Example.app")
private let off = MacNotificationsLine.needed(.turnOn)
/// The reason of the Chrome data folder that Flare cannot read (R709).
private let chrome: String? = "browser_data_not_readable"

// The columns: the note, an error, old data, an update, the main view, a
// notice, notifications off, the reason of a not checked input, and the
// message that wins. The Chrome folder that Flare cannot read is in every
// row but the last two, so each row proves that its note does not win
// where another message shows (R712).
@Test(arguments: [
    ("the note wins over an error", true, true, true, true, true, false, true, chrome, BottomLineKind?.some(.ignored)),
    ("an error wins over old data", false, true, true, true, true, false, true, chrome, .error),
    ("old data wins over an update", false, false, true, true, true, false, true, chrome, .data),
    ("an update wins over notifications off", false, false, false, true, true, false, true, chrome, .update),
    ("notifications off wins over the Chrome note", false, false, false, false, true, false, true, chrome, .notificationsOff),
    ("the Chrome note when nothing else shows", false, false, false, false, true, false, false, chrome, .notChecked),
    ("notifications off only in the main view", false, false, false, false, false, false, true, chrome, nil),
    ("an update only in the main view", false, false, false, true, false, false, true, chrome, nil),
    ("the Chrome note only in the main view", false, false, false, false, false, false, false, chrome, nil),
    ("a notice shows only the note", false, true, true, true, true, true, true, chrome, nil),
    ("another not checked reason gives no note", false, false, false, false, true, false, false, "folder_not_readable", nil),
    ("nothing to say gives nil", false, false, false, false, true, false, false, nil, nil),
] as [(String, Bool, Bool, Bool, Bool, Bool, Bool, Bool, String?, BottomLineKind?)])
func bottomLineShowsTheMostSeriousMessage(
    row: String, hasNote: Bool, error: Bool, oldData: Bool, update: Bool, mainView: Bool, notice: Bool,
    notificationsOff: Bool, notChecked: String?, want: BottomLineKind?
) {
    let message = bottomMessage(
        note: hasNote ? note : nil, screen: screen(error: error, oldData: oldData, notChecked: notChecked),
        mainView: mainView,
        update: update ? "1.4.0" : nil, notifications: notificationsOff ? off : .allowed, notice: notice)
    #expect(kind(message) == want, "\(row)")
}

// The note shows with a notice too, because an Undo must stay in reach, and
// each message carries the part of the Health tab that "Learn more" opens.
@Test func eachMessageCarriesWhatItsButtonNeeds() {
    let withNotice = bottomMessage(
        note: note, screen: screen(error: true, oldData: false), mainView: true, update: nil, notifications: off,
        notice: true)
    #expect(withNotice == .ignored(note))
    var docker = screen(error: false, oldData: false)
    docker.footerWarning = "Docker was not running: images not checked"
    docker.footerWarningPart = .notChecked(reason: "docker_not_running")
    let data = bottomMessage(note: nil, screen: docker, mainView: false, update: nil, notifications: nil, notice: false)
    #expect(data == .data(words: "Docker was not running: images not checked", part: .notChecked(reason: "docker_not_running")))
    let error = bottomMessage(
        note: nil, screen: screen(error: true, oldData: true), mainView: false, update: nil, notifications: nil,
        notice: false)
    #expect(error == .error(words: Presenter.scanFailedLine, part: .top))
    let line = bottomMessage(
        note: nil, screen: screen(error: false, oldData: false), mainView: true, update: nil,
        notifications: .needed(.allow), notice: false)
    #expect(line == .notificationsOff(.allow))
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
