import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The status view of the pane (plan of the two-part panel, Task 11), drawn
// in both schemes at 780 by 580 points, to compare with the prototype's
// shots/dark-status.png and dark-problem-status.png. The states are those of
// the `settings-health-*` renders (`healthPresenter`), so the two can be put
// side by side until plan Task 12 removes the tab. The paths are made up.

/// statusView makes the panel of `presenter` with the status view open at
/// its top, and with the rows `open` open; `store` holds the reasons of the
/// last scan.
@MainActor
private func statusView(
    _ presenter: Presenter, now: Date, open: Set<HealthRow> = [], store: (any ChoiceStore)? = nil
) -> PanelView {
    let model = PanelModel()
    model.openStatus(at: .top)
    if !open.isEmpty { model.setStatusRows(open) }
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, settings: SettingsNavigation(),
        reasonStore: store)
    view.exists = { _ in true }
    return view
}

// Each state of the Health tab in the status view: the verdict with the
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
] as [(String, String)])
func theStatusViewRenders(output: String, name: String) async throws {
    let (presenter, now) = try healthPresenter(output)
    let open: Set<HealthRow> = output == "long" ? [.problem("errors"), .notChecked("not_in_mapping")] : []
    try await renderPanel(statusView(presenter, now: now, open: open), name: "status-view-\(name)")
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
        size: CGSize(width: PanelTheme.panelWidth, height: 1_000))
}

// "Why the last scan ran" shows only when the app knows the reason of the
// scan shown (R592): with a record of that scan, and with none.
@MainActor
@Test func theStatusViewNamesTheReasonOfTheLastScan() async throws {
    let (presenter, now) = try healthPresenter("clean")
    let store = DictStore()
    ScanReasonRecord(generated: try #require(presenter.output).generated, reasons: [.feed, .code]).save(to: store)
    try await renderPanel(statusView(presenter, now: now, store: store), name: "status-view-reason")
    try await renderPanel(statusView(presenter, now: now), name: "status-view-clear-no-reason")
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
    pressLearnMore(part, model: model)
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
