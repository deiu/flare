import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The search of the two-part panel (plan of the two-part panel, Task 8; B10),
// drawn in both schemes to compare with the prototype's shots/dark-search.png:
// the field under the header, the results with the tab names as headings,
// the first result marked and in the pane (the preview), the words of a
// search that found nothing beside a blank pane, and the empty field with
// the focus. The names are generic, because the PNG
// files go into Git (inventory-stays-on-the-mac).

/// searchRenderApp makes a generic app of the list.
private func searchRenderApp(
    _ id: String, name: String, when: String, reason: (String, String) = ("security_fix", "Security fix")
) -> [String: Any] {
    [
        "id": id, "place": "mac", "kind": "app", "name": name, "location": "/Applications/\(name).app",
        "when": when, "reason": ["code": reason.0, "label": reason.1], "not_sure": false,
        "effort": ["code": "update", "label": "Update, a few min"],
        "action": ["type": "update_app", "title": "Update \(name)", "steps": ["Open \(name), then update it."]],
        "flaws": 1, "critical": 0, "finding_keys": ["key|\(id)"],
    ]
}

/// searchRender shows the Docker fixture, whose group has the entry
/// "web:1", and generic apps in the Urgent and High tabs: the query "web"
/// finds the group by its entry and two apps of the High tab.
@MainActor
private func searchRender() throws -> (Presenter, Date) {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    var things = try #require(json["things"] as? [[String: Any]])
    things += [
        searchRenderApp("app|notes", name: "Example Notes", when: "today", reason: ("critical", "Critical flaw")),
        searchRenderApp("app|webcam", name: "Example Webcam", when: "this_week"),
        searchRenderApp("app|webmail", name: "Example Web Mail", when: "this_week"),
        searchRenderApp("app|editor", name: "Example Editor", when: "this_week"),
        searchRenderApp("app|fonts", name: "Example Fonts", when: "later"),
    ]
    json["things"] = things
    json["texts"] = ["security_fix": "An update fixes known flaws."]
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    return (presenter, now)
}

/// searchPanel draws the panel with both controllers, so the bar shows
/// "Ignore" and "Check again".
@MainActor
private func searchPanel(_ presenter: Presenter, model: PanelModel, now: Date) -> PanelView {
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { _ in }, scanNow: {})
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, ignore: ignore,
        checks: CheckController(checker: PanelResultChecker(.locked)))
    view.exists = { _ in true }
    return view
}

// The results of "web" in two tabs, the Docker group found by its entry
// "web:1", and the first result, the group, marked and in the pane (B10, the
// prototype's `selectFirst`); the tab does not change.
@MainActor
@Test func theResultsOfTheSearchRender() async throws {
    let (presenter, now) = try searchRender()
    let model = PanelModel()
    settlePanel(model, presenter: presenter)
    model.openSearch()
    typeSearch("web", model: model, presenter: presenter)
    let sight = presenter.panelSight(model: model, held: nil, notice: false)
    guard case .results(let results) = sight.search else {
        Issue.record("the search must find the updates")
        return
    }
    #expect(results.map(\.tab) == [.urgent, .high])
    #expect(results[0].ids == ["docker"])
    #expect(sight.selection == "docker")
    // The field has the focus, as a person sees it after typing.
    try await renderPanel(
        searchPanel(presenter, model: model, now: now).environment(\.panelSearchFocused, true), name: "search")
    #expect(presenter.shownTab == .urgent)
}

// A search that finds nothing says so with the count of the updates that it
// looked at, beside a blank pane with no action bar.
@MainActor
@Test func aSearchWithNoMatchRenders() async throws {
    let (presenter, now) = try searchRender()
    let model = PanelModel()
    settlePanel(model, presenter: presenter)
    model.openSearch()
    typeSearch("nothing like this", model: model, presenter: presenter)
    try await renderPanel(
        searchPanel(presenter, model: model, now: now).environment(\.panelSearchFocused, true), name: "search-none")
}

// The empty field with the focus: its ring in the accent line, the
// placeholder, and the list of the tab under it, as the prototype shows an
// empty search.
@MainActor
@Test func theEmptySearchFieldRenders() async throws {
    let (presenter, now) = try searchRender()
    let model = PanelModel()
    model.openSearch()
    try await renderPanel(
        searchPanel(presenter, model: model, now: now).environment(\.panelSearchFocused, true), name: "search-empty")
}
