import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The status view of the pane (plan of the two-part panel, Task 11), drawn
// in both schemes at 780 by 580 points, to compare with the prototype's
// shots/dark-status.png and dark-problem-status.png. The states are those of
// `healthPresenter`, the states that the Health tab of Settings drew until
// plan Task 12 removed it. The paths are made up.

/// statusView makes the panel of `presenter` with the status view open at
/// its top, and with the rows `open` open; `store` holds the reasons of the
/// last scan; `notice` is the notice of a bundle with no engine.
@MainActor
private func statusView(
    _ presenter: Presenter, now: Date, open: Set<HealthRow> = [], store: (any ChoiceStore)? = nil,
    notice: String? = nil
) -> PanelView {
    let model = PanelModel()
    model.openStatus(at: .top)
    if !open.isEmpty { model.setStatusRows(open) }
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, notice: notice, settings: SettingsNavigation(),
        reasonStore: store)
    view.exists = { _ in true }
    return view
}

// Each state of the Health page in the status view: the verdict with the
// tile in the tone of the lamp, the facts, "Problems" or "Notes" and "What
// Flare did not check", and the bar with "Scan Now" only when a scan can
// help, or "Scanning…" while a scan runs. The long state has its error row
// and its not checked row open, so the view scrolls inside the pane.
@MainActor
@Test(arguments: [
    ("clean", "clear"), ("aging", "aging"), ("fixture", "old-data"), ("failed", "scan-failed"),
    ("failed fresh", "scan-failed-fresh-data"), ("problems", "problems"), ("long", "long"), ("none", "no-scan"),
    ("publisher", "feed-not-published"), ("publisher and parts", "feed-and-parts"), ("no scan", "no-recent-scan"),
    ("scanning", "no-recent-scan-scanning"), ("expired", "feed-expired"), ("not read", "feed-not-read"),
    ("first scan", "first-scan"),
] as [(String, String)])
func theStatusViewRenders(output: String, name: String) async throws {
    let (presenter, now) = try healthPresenter(output)
    let open: Set<HealthRow> = output == "long" ? [.problem("errors"), .notChecked("not_in_mapping")] : []
    try await renderPanel(statusView(presenter, now: now, open: open), name: "status-view-\(name)")
}

// With a notice (the engine is missing), the head of the view names it
// under "Flare needs attention", and the bar has no "Scan Now".
@MainActor
@Test func theStatusViewNamesTheNotice() async throws {
    let (presenter, now) = try healthPresenter("none")
    try await renderPanel(
        statusView(presenter, now: now, notice: noticeWords),
        name: "status-view-notice")
}

// A row of the status view opens in place: a problem to its raw lines, and a
// not checked row to its inputs with their places.
@MainActor
@Test func theStatusViewOpensARowInPlace() async throws {
    let (presenter, now) = try healthPresenter("problems")
    try await renderPanel(
        statusView(presenter, now: now, open: [.problem("errors"), .notChecked("folder_not_found")]),
        name: "status-view-open")
}

// An open row of "What Flare did not check" shows its inputs, each with its
// place, in a panel tall enough to show the whole row under the problems.
@MainActor
@Test func theStatusViewShowsTheInputsOfAnOpenRow() async throws {
    let (presenter, now) = try healthPresenter("problems")
    try await renderPanel(
        statusView(presenter, now: now, open: [.notChecked("not_in_mapping")]), name: "status-view-inputs",
        size: CGSize(width: Theme.panelWidth, height: 1_000))
}

// "Why the last scan ran" shows only when the app knows the reason of the
// scan shown (R592): with a record of that scan, and with none. The two
// draws differ only by that fact, so the content of the pane must end lower
// with the record: the pane passes the store to the rows, and the box of the
// facts is drawn.
@MainActor
@Test func theStatusViewNamesTheReasonOfTheLastScan() async throws {
    let (presenter, now) = try healthPresenter("clean")
    let store = DictStore()
    ScanReasonRecord(generated: try #require(presenter.output).generated, reasons: [.feed, .code]).save(to: store)
    try await renderPanel(statusView(presenter, now: now, store: store), name: "status-view-reason")
    try await renderPanel(statusView(presenter, now: now), name: "status-view-clear-no-reason")
    func bottom(_ store: (any ChoiceStore)?) async throws -> CGFloat {
        let shown = await HostedPanel(statusView(presenter, now: now, store: store))
        // The pane above its action bar and the note slot over the bar.
        let rect = CGRect(
            x: Theme.listWidth, y: 0, width: shown.size.width - Theme.listWidth,
            height: shown.size.height - 2 * ActionBar.height)
        return drawnBottom(try await shown.image(of: rect))
    }
    let without = try await bottom(nil)
    let with = try await bottom(store)
    #expect(with > without + 8, "the content ends at \(without) with no reason and at \(with) with one")
}

// "Learn more" of a message brings its row into sight (plan Task 11, R676).
// On a long page (an open row of 30 error lines), with the view open at its
// top, "Learn more" at the last not checked reason opens its row and scrolls
// to it: the pane must look as the pane of a view that opens on that part,
// and not as the view at its top. In the Docker pane an ID on the direct
// child of a `ForEach` did not scroll (`app/AGENTS.md`), so only pixels show
// that the scroll works.
@MainActor
@Test func learnMoreBringsItsRowIntoSight() async throws {
    let (presenter, now) = try healthPresenter("long")
    let part = HealthPart.notChecked(reason: "not_in_mapping")
    let errors: Set<HealthRow> = [.problem("errors")]
    let model = PanelModel()
    model.openStatus(at: .top)
    model.setStatusRows(errors)
    let shown = await HostedPanel(PanelView(presenter: presenter, model: model, now: now, scanNow: {}))
    await eventually("the top is taken in") { model.status?.asked == nil }
    let top = try await shown.pixels(.pane)
    pressLearnMore(part, model: model, presenter: presenter)
    await shown.turns()
    await eventually("the part is taken in") { model.status?.asked == nil }
    let changed = try await shown.pixels(.pane)
    #expect(model.status?.open == errors.union([.notChecked("not_in_mapping")]))
    let reference = PanelModel()
    reference.openStatus(at: .top)
    reference.setStatusRows(errors)
    reference.openStatus(at: part)
    let opened = await HostedPanel(PanelView(presenter: presenter, model: reference, now: now, scanNow: {}))
    await eventually("the part is taken in") { reference.status?.asked == nil }
    #expect(changed != top, "the view did not scroll to the part")
    #expect(try await changed == opened.pixels(.pane))
}

// A new ask for the top scrolls the view back to its top while it shows
// (R676): the click on "Flare cannot see" (`openHealth`) after "Learn more"
// brought a row far down into sight. The pane must look as a view that
// opens at its top with the same rows open.
@MainActor
@Test func aNewAskForTheTopScrollsTheStatusViewBack() async throws {
    let (presenter, now) = try healthPresenter("long")
    let part = HealthPart.notChecked(reason: "not_in_mapping")
    let rows: Set<HealthRow> = [.problem("errors"), .notChecked("not_in_mapping")]
    let model = PanelModel()
    model.openStatus(at: .top)
    model.setStatusRows([.problem("errors")])
    let shown = await HostedPanel(PanelView(presenter: presenter, model: model, now: now, scanNow: {}))
    pressLearnMore(part, model: model, presenter: presenter)
    await shown.turns()
    await eventually("the part is taken in") { model.status?.asked == nil }
    let atPart = try await shown.pixels(.pane)
    model.openHealth()
    await shown.turns()
    await eventually("the top is taken in") { model.status?.asked == nil }
    let back = try await shown.pixels(.pane)
    #expect(model.status?.open == rows)
    let reference = PanelModel()
    reference.openStatus(at: .top)
    reference.setStatusRows(rows)
    reference.openStatus(at: .top)
    let opened = await HostedPanel(PanelView(presenter: presenter, model: reference, now: now, scanNow: {}))
    await eventually("the top is taken in") { reference.status?.asked == nil }
    #expect(back != atPart, "the view did not leave the part")
    #expect(try await back == opened.pixels(.pane))
}

// An open row draws what it opens to in place, under its words: the raw
// lines of a problem and the inputs of a not checked row. In a panel tall
// enough for the whole view, the content of the pane ends lower with the two
// rows open than with every row closed.
@MainActor
@Test func anOpenRowOfTheStatusViewDrawsItsLines() async throws {
    let (presenter, now) = try healthPresenter("problems")
    let size = CGSize(width: Theme.panelWidth, height: 1_200)
    func bottom(_ open: Set<HealthRow>) async throws -> CGFloat {
        let shown = await HostedPanel(statusView(presenter, now: now, open: open), size: size)
        // The pane above its action bar and the note slot over the bar.
        let rect = CGRect(
            x: Theme.listWidth, y: 0, width: size.width - Theme.listWidth,
            height: size.height - 2 * ActionBar.height)
        return drawnBottom(try await shown.image(of: rect))
    }
    let closed = try await bottom([])
    let open = try await bottom([.problem("errors"), .notChecked("folder_not_found")])
    #expect(open > closed + 30, "the content ends at \(closed) closed and at \(open) open")
}

// The head of the status view shows the light of the data under the verdict
// (R818, point 5): the same rows drawn with no light look different.
@MainActor
@Test func theHeadOfTheStatusViewShowsTheLightOfTheData() async throws {
    let (presenter, now) = try healthPresenter("clean")
    let rows = statusViewRows(page: healthPage(presenter.output), screen: presenter.screen, reason: nil, now: now)
    #expect(rows.light != nil)
    let unlit = StatusViewRows(
        verdict: rows.verdict, lines: rows.lines, tone: rows.tone, light: nil, facts: rows.facts,
        problemsHeading: rows.problemsHeading, problems: rows.problems, notChecked: rows.notChecked)
    func head(_ rows: StatusViewRows) async throws -> Data {
        let pane = StatusPane(rows: rows, open: [], asked: nil, scroll: nil, toggle: { _ in }, revealed: {})
        let size = CGSize(width: Theme.panelWidth - Theme.listWidth, height: 160)
        let shown = await HostedPanel(pane, size: size)
        return try #require(try await shown.image().tiffRepresentation)
    }
    #expect(try await head(rows) != head(unlit), "the light does not show")
}

/// drawnBottom gives how far down `rep` has anything other than its
/// background, in points from the top. The background is the color of the
/// bottom left pixel; a channel that differs by a few steps is the same.
private func drawnBottom(_ rep: NSBitmapImageRep) -> CGFloat {
    guard let data = rep.bitmapData, rep.pixelsHigh > 0 else { return 0 }
    let last = (rep.pixelsHigh - 1) * rep.bytesPerRow
    let pixel = rep.bitsPerPixel / 8
    let background = (0..<pixel).map { data[last + $0] }
    let row = (0..<rep.pixelsHigh).last { row in
        (0..<rep.pixelsWide * pixel).contains {
            abs(Int(data[row * rep.bytesPerRow + $0]) - Int(background[$0 % pixel])) > 4
        }
    }
    return CGFloat((row ?? -1) + 1) * rep.size.height / CGFloat(rep.pixelsHigh)
}
