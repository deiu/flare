import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The list column of the two-part panel (plan of the two-part panel, Task 2):
// the group headings in their tones, the Docker row, the "Not sure" group, a
// long list, a held fixed row, the progress line, an empty tab, the Ignored
// list and the no-code row, drawn in both schemes at 780 by 580 points, to
// compare with the prototype's shots/dark.png, dark-ignored.png and
// dark-fixed.png. The names are generic, because the PNG files go into Git
// (inventory-stays-on-the-mac).

/// listThing is one thing of the engine output, with the reason and the
/// effort that a row of the list shows.
private func listThing(
    _ id: String, kind: String = "app", name: String, when: String = "today",
    reason: (String, String) = ("exploited", "Used in real attacks"),
    effort: (String, String) = ("update", "Update, a few min"), notSure: Bool = false
) -> [String: Any] {
    ["id": id, "place": kind == "repo" ? "code" : "mac", "kind": kind, "name": name,
     "location": kind == "app" ? "/Applications/\(name).app" : "/Users/example/dev/\(name)", "when": when,
     "reason": ["code": reason.0, "label": reason.1], "not_sure": notSure,
     "effort": ["code": effort.0, "label": effort.1],
     "action": ["type": "update_app", "title": "Update \(name)", "steps": [String]()], "flaws": 1, "critical": 1,
     "finding_keys": ["key|\(id)"]]
}

/// listOutput makes an output of `things`, with the other top keys of
/// `extra` (progress, done, ignored).
private func listOutput(_ things: [[String: Any]], extra: [String: Any] = [:]) throws -> ScanOutput {
    var body: [String: Any] = ["schema": 4, "generated": "2026-11-28T09:39:00Z", "things": things]
    body.merge(extra) { _, new in new }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

/// dockerGroupThing is the Docker group of the app's fixture, so the row is
/// signed by its main entry and shows the effort of that entry (R571).
private func dockerGroupThing() throws -> [String: Any] {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    let body = try #require(try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    let things = try #require(body["things"] as? [[String: Any]])
    return try #require(things.first { $0["kind"] as? String == "docker" })
}

/// groupThings is an Urgent tab with a heading in each tone: two threats in
/// red (with the Docker group), a calm one, two apricot ones, the "Not sure"
/// group and a reason that this app does not know.
private func groupThings() throws -> [[String: Any]] {
    [
        listThing("macos", kind: "macos", name: "macOS", effort: ("restart", "Restart, about 20 min")),
        try dockerGroupThing(),
        listThing(
            "repo|web", kind: "repo", name: "web", reason: ("malicious", "Malicious package"),
            effort: ("code_change", "Code change")),
        listThing(
            "runtime|node", kind: "runtime", name: "node 26", reason: ("reachable", "Reachable from the internet"),
            effort: ("one_command", "One command")),
        listThing("app|notes", name: "Example Notes", reason: ("critical", "Critical flaw")),
        listThing(
            "repo|tools", kind: "repo", name: "tools", reason: ("critical_dev", "Critical flaw in a dev dependency"),
            effort: ("code_change", "Code change")),
        listThing("app|player", name: "Example Player", notSure: true),
        listThing("app|fonts", name: "Example Fonts", reason: ("brand_new", "A reason of a newer engine")),
        listThing("app|mail", name: "Example Mail", when: "this_week", reason: ("security_fix", "Security fix")),
    ]
}

/// panel draws the panel of `presenter` with the file check of a render
/// test, because the apps of the output are not on the Mac that draws it.
@MainActor
private func panel(
    _ presenter: Presenter, model: PanelModel = PanelModel(), now: Date, ignore: IgnoreController? = nil,
    checks: CheckController? = nil, noCodeFolders: Bool = false
) -> PanelView {
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, ignore: ignore, checks: checks,
        noCodeFolders: noCodeFolders)
    view.exists = { _ in true }
    return view
}

/// shown makes a presenter that shows `output` two minutes after it.
@MainActor
private func shown(_ output: ScanOutput) -> (Presenter, Date) {
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    return (presenter, now)
}

// Every heading tone, the Docker row and the "Not sure" group: red for the
// threats, apricot for the critical flaws, calm for the rest (O7, B6).
@MainActor
@Test func theGroupsOfTheListRender() async throws {
    let (presenter, now) = shown(try listOutput(try groupThings()))
    let model = PanelModel()
    try await renderPanel(panel(presenter, model: model, now: now), name: "list-groups")
    let titles = presenter.panelGroups(of: .urgent, held: nil, press: nil).map(\.title)
    #expect(titles.contains("Not sure") && titles.contains("A reason of a newer engine"))
    #expect(model.selected[.urgent] == "macos")
}

// Forty Low rows scroll inside the fixed height of the panel (R803).
@MainActor
@Test func aLongListScrollsInsideThePanel() async throws {
    let efforts = [("update", "Update, a few min"), ("relaunch", "Relaunch"), ("one_command", "One command")]
    let things = (1...40).map { n in
        listThing(
            "app|\(n)", name: "Example Tool \(n)", when: "later", reason: ("security_fix", "Security fix"),
            effort: efforts[n % efforts.count])
    }
    let (presenter, now) = shown(try listOutput(things))
    try await renderPanel(panel(presenter, now: now), name: "list-long")
    #expect(presenter.shownTab == .low)
}

// A check that fixes the third row keeps that row at its place, quiet, with
// "Fixed" at its end, and marked as the selection, until the result goes
// (M16, R800); the progress line counts the fix. The check runs as in the
// app: the panel shows, and the scheduler applies the result before the check
// ends, so the row leaves the list first and comes back with the held result.
// When the result goes, the row at its place is selected.
@MainActor
@Test func aHeldFixedRowStaysAtItsPlace() async throws {
    let before = [
        listThing("macos", kind: "macos", name: "macOS", effort: ("restart", "Restart, about 20 min")),
        listThing("app|browser", name: "Example Browser", effort: ("relaunch", "Relaunch")),
        listThing("app|editor", name: "Example Editor"),
        listThing(
            "repo|web", kind: "repo", name: "web", reason: ("malicious", "Malicious package"),
            effort: ("code_change", "Code change")),
        listThing("app|notes", name: "Example Notes", reason: ("critical", "Critical flaw")),
    ]
    let output = try listOutput(before)
    let (presenter, now) = shown(output)
    let after = try listOutput(
        before.filter { $0["id"] as? String != "app|editor" },
        extra: [
            "generated": "2026-11-28T09:45:00Z", "progress": ["mac": ["done": 1, "left": 3]],
            "done": [["id": "app|editor", "name": "Example Editor", "place": "mac", "kind": "app", "when": "today",
                      "done_at": "2026-11-28T09:44:00Z"]],
        ])
    let model = PanelModel()
    // The panel draws between the apply and the end of the check, as in the
    // app, so its settle sees the rows without the fixed thing first.
    let hosted = HostBox()
    let checks = CheckController(checker: PanelResultChecker(.output(after)) {
        presenter.apply(.output(after), now: now.addingTimeInterval(360))
        await hosted.panel?.turns()
    })
    let host = await HostedPanel(panel(presenter, model: model, now: now, checks: checks))
    hosted.panel = host
    // The person selects the editor and presses "Check again" in its pane,
    // as Task 4 wires it.
    model.select("app|editor", in: .urgent)
    model.release(tab: .urgent)
    model.recordPress(tab: .urgent, row: "app|editor", checked: "app|editor")
    #expect(model.press?.index == 2)
    let editor = try #require(presenter.thing("app|editor"))
    await checks.check(editor, shownAt: output.generated, tab: .urgent, group: nil, after: { nil })
    await host.turns()
    #expect(checks.held?.outcome == .fixed)
    let rows = presenter.panelRows(held: checks.held, press: model.press)[.urgent] ?? []
    #expect(rows == ["macos", "app|browser", "app|editor", "repo|web", "app|notes"])
    let selection = panelSelection(
        tab: .urgent, selected: model.selected[.urgent], held: checks.held, state: presenter.screen.state, rows: rows)
    #expect(selection == "app|editor")
    try await renderPanel(panel(presenter, model: model, now: now, checks: checks), name: "list-held")
    // "Next" ends the held result: the row at its place is selected, with
    // no gone result.
    checks.dismissHeld()
    await host.turns()
    #expect(model.selected[.urgent] == "repo|web")
    #expect(model.gone[.urgent] == nil)
}

// The progress line shows under the tabs with news: a fix and an ignore of
// today (R548, R694).
@MainActor
@Test func theProgressLineRenders() async throws {
    let output = try listOutput(
        try groupThings(),
        extra: [
            "progress": ["mac": ["done": 2, "left": 7], "code": ["done": 1, "left": 2]],
            "ignored": [["id": "app|old", "place": "mac", "kind": "app", "name": "Example Old", "location": "",
                         "when": "today", "ignored_at": "2026-11-28T08:00:00Z", "by_agent": false]],
        ])
    let (presenter, now) = shown(output)
    try await renderPanel(panel(presenter, now: now), name: "list-progress")
    let progress = try #require(presenter.progress)
    #expect(showsProgress(progress) && progress.ignoredToday == 1)
}

// An empty Urgent tab: the list says the tab's calm title, and the pane shows
// the same block with the way to the High tab and to the Ignored list (Part
// B row 40, M21).
@MainActor
@Test func anEmptyTabRenders() async throws {
    let output = try listOutput(
        [
            listThing("app|mail", name: "Example Mail", when: "this_week", reason: ("security_fix", "Security fix")),
            listThing("app|maps", name: "Example Maps", when: "this_week", reason: ("security_fix", "Security fix")),
            listThing("app|fonts", name: "Example Fonts", when: "later", reason: ("security_fix", "Security fix")),
        ],
        extra: [
            "ignored": [
                ["id": "app|old", "place": "mac", "kind": "app", "name": "Example Old", "location": "",
                 "when": "today", "ignored_at": "2026-11-26T08:00:00Z", "by_agent": false],
                ["id": "app|kit", "place": "mac", "kind": "app", "name": "Example Kit", "location": "",
                 "when": "today", "ignored_at": "2026-11-27T08:00:00Z", "by_agent": true],
            ]
        ])
    let (presenter, now) = shown(output)
    presenter.chooseTab(.urgent)
    try await renderPanel(panel(presenter, now: now), name: "list-empty-tab")
    #expect(emptyTabLink(from: .urgent, tabs: presenter.screen.tabs) == .high)
}

// The Ignored list in the column: the back row, a row that the agent
// ignored, a row of another tab, and a pending row that no scan has applied
// yet, each with "Show again" (Part B row 26).
@MainActor
@Test func theIgnoredListRenders() async throws {
    let output = try listOutput(
        try groupThings(),
        extra: [
            "ignored": [
                ["id": "app|old", "place": "mac", "kind": "app", "name": "Example Player Classic", "location": "",
                 "when": "this_week", "ignored_at": "2026-11-25T08:00:00Z", "by_agent": false],
                ["id": "app|kit", "place": "mac", "kind": "app", "name": "Example Fonts Kit", "location": "",
                 "when": "today", "ignored_at": "2026-11-26T08:00:00Z", "by_agent": true],
            ]
        ])
    let (presenter, now) = shown(output)
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { _ in }, scanNow: {})
    await ignore.ignore(try #require(presenter.thing("app|notes")))
    presenter.setPending(ignore.entries)
    let model = PanelModel()
    model.showIgnored()
    try await renderPanel(panel(presenter, model: model, now: now, ignore: ignore), name: "list-ignored")
    let rows = ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: nil)
    // Most urgent tab first (R549): the two Urgent rows, then the High one.
    #expect(rows.map(\.pending) == [false, true, false])
    #expect(model.mode == .ignored)
}

// The no-code row sits at the end of the list column, under the rows (B12).
@MainActor
@Test func theNoCodeRowRenders() async throws {
    let (presenter, now) = shown(try sliceOutput())
    try await renderPanel(panel(presenter, now: now, noCodeFolders: true), name: "list-no-code")
}

// A very long name is cut at its end, and the effort stays whole, also an
// effort of a newer engine that the app shows in the engine's words.
@MainActor
@Test func aLongNameIsCutAndTheEffortStaysWhole() async throws {
    let (presenter, now) = shown(
        try listOutput([
            listThing(
                "app|long", name: "Example Application With A Very Long Name That Cannot Fit In One Row",
                effort: ("brand_new", "Check the vendor")),
            listThing("app|short", name: "Example Notes"),
        ]))
    try await renderPanel(panel(presenter, now: now), name: "row-long")
}

/// PanelResultChecker answers every check with one result, as the app's
/// scheduler answers a check with the run that covers it. It runs `applied`
/// first, because the scheduler gives the result to the presenter before the
/// check ends (`Scheduler.onResult`).
@MainActor
private final class PanelResultChecker: CheckRequesting {
    let result: ScanResult
    let applied: () async -> Void

    init(_ result: ScanResult, applied: @escaping () async -> Void = {}) {
        self.result = result
        self.applied = applied
    }

    func check(_ area: ScanArea) async -> ScanResult {
        await applied()
        return result
    }
}

/// HostBox holds the hosted panel of a test for a fake that is made before
/// it.
@MainActor
private final class HostBox {
    var panel: HostedPanel?
}
