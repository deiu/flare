import Foundation
import Testing

@testable import FlareKit

// The small rules of the rows and the pane of the two-part panel: the tone of
// a reason (O7, B6), the label over the title of the pane (O2), and the rules
// of the list column (Task 2): the groups with a held result in its place,
// the end of a row, the progress line, the Ignored rows and the empty tab.

/// reasonThing makes a thing with this reason code and doubt.
private func reasonThing(
    _ code: String, notSure: Bool = false, id: String = "x", kind: String = "app", effort: String = "update"
) throws -> Thing {
    let json = """
        {"id": "\(id)", "place": "mac", "kind": "\(kind)", "name": "Example", "location": "/Applications/Example.app",
         "when": "today", "reason": {"code": "\(code)", "label": "words of \(code)"}, "not_sure": \(notSure),
         "effort": {"code": "\(effort)", "label": "words"},
         "action": {"type": "update_app", "title": "Update Example"}, "flaws": 1, "critical": 0}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

/// Item names one thing of a table row: its ID, its reason code and its kind.
private struct Item: Sendable {
    let id: String
    let code: String
    var kind = "app"

    func thing() throws -> Thing { try reasonThing(code, id: id, kind: kind) }
}

private func item(_ id: String, _ code: String, kind: String = "app") -> Item {
    Item(id: id, code: code, kind: kind)
}

@Test(arguments: [
    ("exploited", "exploited", false, PanelTone.attack),
    ("malicious", "malicious", false, .attack),
    ("critical", "critical", false, .critical),
    ("a critical flaw in a dev dependency", "critical_dev", false, .critical),
    ("reachable", "reachable", false, .calm),
    ("a thing in doubt with an exploited code", "exploited", true, .calm),
    ("an unknown code", "something_new", false, .calm),
])
func onlyAThreatGivesTheReasonAColor(name: String, code: String, notSure: Bool, want: PanelTone) throws {
    #expect(panelTone(of: try reasonThing(code, notSure: notSure)) == want, "\(name)")
}

@Test(arguments: [
    ("the first row of the Urgent tab", UrgencyTab.urgent, 0 as Int?, cardLabel(tab: .urgent, index: 0) as String?),
    ("the second row of the Urgent tab", .urgent, 1, nil),
    ("the first row of the High tab", .high, 0, nil),
    ("a thing that the Urgent tab does not list", .urgent, nil, nil),
])
func onlyTheFirstUrgentRowHasTheEyebrow(name: String, tab: UrgencyTab, index: Int?, want: String?) {
    #expect(paneEyebrow(tab: tab, index: index) == want, "\(name)")
}

// The heading of a group takes the tone of the group's sign code (O7, B6),
// not of the engine code of its first thing. `onlyAThreatGivesTheReasonAColor`
// holds the mapping of each code; these rows show only that the group decides:
// a thing in doubt is in the calm "Not sure" group whatever its engine code,
// and a plain group of a threat keeps its color.
@Test(arguments: [
    ("the group of an exploited thing", "exploited", false, PanelTone.attack),
    ("the Not sure group of an exploited thing", "exploited", true, .calm),
])
func onlyTheThreatHeadingsHaveAColor(name: String, code: String, notSure: Bool, want: PanelTone) throws {
    let groups = wholeListGroups([try reasonThing(code, notSure: notSure)])
    #expect(groups.count == 1, "\(name)")
    #expect(panelTone(of: try #require(groups.first)) == want, "\(name)")
}

/// Held names a held result of a table row: its snapshot, the tab of the
/// press, its outcome, and its ID when it differs from the ID of the
/// snapshot (a result under a new ID).
private struct Held: Sendable {
    let item: Item
    var tab = UrgencyTab.urgent
    var outcome = CheckOutcome.fixed
    var id: String? = nil

    func card() throws -> HeldCard {
        let snapshot = try item.thing()
        return HeldCard(id: id ?? snapshot.id, snapshot: snapshot, outcome: outcome, tab: tab)
    }
}

/// press is a press of "Check again" on `row`, which checked `checked`.
private func press(
    _ row: String, at index: Int?, checked: String? = nil, tab: UrgencyTab = .urgent
) -> PanelPress {
    PanelPress(tab: tab, row: row, checked: checked ?? row, index: index)
}

/// GroupRow is one row of the table of `panelGroups`.
private struct GroupRow: Sendable, CustomTestStringConvertible {
    let name: String
    var tab = UrgencyTab.urgent
    var state = Screen.State.things
    let things: [Item]
    var held: Held? = nil
    var press: PanelPress? = nil
    /// The IDs of each group, in order.
    let want: [[Thing.ID]]

    var testDescription: String { name }
}

// The engine order and the order of the groups differ in most rows (an
// exploited thing after a critical one), so a put back into the engine order,
// at the first place or at the last place, fails.
private let groupRows: [GroupRow] = [
    GroupRow(
        name: "no held result changes nothing",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited")],
        want: [["a", "b"], ["x"]]),
    GroupRow(
        name: "a fixed thing at index 2 comes back at index 2 of the groups",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited"), item("d", "exploited")],
        held: Held(item: item("c", "exploited")), press: press("c", at: 2),
        want: [["a", "b", "c", "d"], ["x"]]),
    GroupRow(
        name: "a held thing comes back at its place inside a group that starts later",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited"), item("z", "critical")],
        held: Held(item: item("y", "critical")), press: press("y", at: 3),
        want: [["a", "b"], ["x", "y", "z"]]),
    GroupRow(
        name: "a place before its group gives the start of its group",
        things: [item("a", "exploited"), item("b", "exploited"), item("x", "critical")],
        held: Held(item: item("y", "critical")), press: press("y", at: 0),
        want: [["a", "b"], ["y", "x"]]),
    GroupRow(
        name: "a held thing whose group left comes back as a group of its own at its place",
        things: [item("a", "exploited"), item("e", "critical"), item("f", "reachable")],
        held: Held(item: item("c", "malicious")), press: press("c", at: 1),
        want: [["a"], ["c"], ["e"], ["f"]]),
    GroupRow(
        name: "a thing that left the list comes back at its place",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .leftList), press: press("c", at: 1),
        want: [["a", "c", "b"]]),
    GroupRow(
        name: "a thing that is not fixed and moved to another tab comes back at its place",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 2)), press: press("c", at: 1),
        want: [["a", "c", "b"]]),
    GroupRow(
        name: "a held thing with no press goes last in its group",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited")],
        held: Held(item: item("c", "exploited")),
        want: [["a", "b", "c"], ["x"]]),
    GroupRow(
        name: "a press of another tab is no place",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited")],
        held: Held(item: item("c", "exploited")), press: press("c", at: 0, tab: .high),
        want: [["a", "b", "c"], ["x"]]),
    GroupRow(
        name: "a press of another check is no place",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited")],
        held: Held(item: item("c", "exploited")), press: press("z", at: 0),
        want: [["a", "b", "c"], ["x"]]),
    GroupRow(
        name: "a held result of another tab changes nothing",
        tab: .high, things: [item("h1", "reachable"), item("h2", "security_fix")],
        held: Held(item: item("c", "reachable")), press: press("c", at: 0),
        want: [["h1"], ["h2"]]),
    GroupRow(
        name: "a held thing that is still listed is not added twice",
        things: [item("a", "exploited"), item("c", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1)), press: press("c", at: 0),
        want: [["a", "c"]]),
    GroupRow(
        name: "a result under a new ID that the tab lists adds nothing",
        things: [item("a", "exploited"), item("c2", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1), id: "c2"), press: press("c", at: 1),
        want: [["a", "c2"]]),
    GroupRow(
        name: "a result under a new ID that the tab does not list comes back under that ID, with no place",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1), id: "c2"), press: press("c", at: 1),
        want: [["a", "b", "c2"]]),
    GroupRow(
        name: "no held row comes back over an engine that needs an update",
        state: .needsUpdate, things: [],
        held: Held(item: item("c", "exploited")), press: press("c", at: 0),
        want: []),
    GroupRow(
        name: "a held row comes back over the all clear state",
        state: .allClear, things: [],
        held: Held(item: item("c", "exploited")), press: press("c", at: 0),
        want: [["c"]]),
    GroupRow(
        name: "a held Docker entry keeps the group row",
        things: [item("a", "exploited"), item("docker", "exploited", kind: "docker"), item("x", "critical")],
        held: Held(item: item("entry", "exploited", kind: "docker_entry")),
        press: press("docker", at: 1, checked: "entry"),
        want: [["a", "docker"], ["x"]]),
    GroupRow(
        name: "a held Docker entry whose group left comes back at the place of the group row",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("entry", "exploited", kind: "docker_entry")),
        press: press("docker", at: 1, checked: "entry"),
        want: [["a", "entry", "b"]]),
]

@Test(arguments: groupRows)
private func theGroupsPutTheHeldThingBackAtItsPlace(row: GroupRow) throws {
    let things = try row.things.map { try $0.thing() }
    let groups = panelGroups(
        tab: row.tab, things: things, held: try row.held?.card(), press: row.press, state: row.state)
    #expect(groups.map(\.ids) == row.want)
}

/// SelectionRow is one row of the table of `panelSelection`.
private struct SelectionRow: Sendable, CustomTestStringConvertible {
    let name: String
    var tab = UrgencyTab.urgent
    var state = Screen.State.things
    let selected: Thing.ID?
    var held: Held? = nil
    let rows: [Thing.ID]
    let want: Thing.ID?

    var testDescription: String { name }
}

// While a held result draws, its row is the selection of its tab (R800).
private let selectionRows: [SelectionRow] = [
    SelectionRow(name: "no held result gives the model's selection", selected: "b", rows: ["a", "b"], want: "b"),
    SelectionRow(
        name: "a held result of this tab is the selection", selected: "d",
        held: Held(item: item("c", "exploited")), rows: ["a", "c", "d"], want: "c"),
    SelectionRow(
        name: "a held result under a new ID selects the row of that ID", selected: "a",
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1), id: "c2"), rows: ["a", "c2"],
        want: "c2"),
    SelectionRow(
        name: "a held result of another tab leaves the selection of this tab", tab: .high, selected: "h1",
        held: Held(item: item("c", "exploited")), rows: ["h1", "c"], want: "h1"),
    SelectionRow(
        name: "a held result over an engine that needs an update is no selection", state: .needsUpdate,
        selected: nil, held: Held(item: item("c", "exploited")), rows: ["c"], want: nil),
    SelectionRow(
        name: "a held Docker entry whose group row is listed keeps the group row", selected: "docker",
        held: Held(item: item("entry", "exploited", kind: "docker_entry")), rows: ["a", "docker"], want: "docker"),
]

@Test(arguments: selectionRows)
private func aHeldResultIsTheSelectionOfItsTab(row: SelectionRow) throws {
    let selection = panelSelection(
        tab: row.tab, selected: row.selected, held: try row.held?.card(), state: row.state, rows: row.rows)
    #expect(selection == row.want)
}

// A row never reads blank: a thing with no name shows the words of
// `rowTitle`, as the old rows do.
@Test(arguments: [
    ("a thing with a name shows its name", "Example", "Example"),
    ("a thing with no name shows its title", "", "Update Example"),
])
func aRowShowsItsNameOrItsTitle(name: String, thingName: String, want: String) throws {
    let json = """
        {"id": "x", "place": "mac", "kind": "app", "name": "\(thingName)", "location": "",
         "when": "today", "reason": {"code": "exploited", "label": "words"}, "not_sure": false,
         "effort": {"code": "update", "label": "words"},
         "action": {"type": "update_app", "title": "Update Example"}, "flaws": 1, "critical": 0}
        """
    let thing = try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
    #expect(panelRowName(thing) == want, "\(name)")
}

// The end of a row: the short effort of the thing, or of the main entry for
// the Docker group (R571), and "Fixed" only on the row of a held fixed thing,
// which is the row of `held.id`, not of the ID of its snapshot.
@Test(arguments: [
    ("a thing shows its short effort", "app", nil as String?, nil as CheckOutcome?, "x", "x", PanelRowEnd.effort("A few min")),
    ("the Docker group shows the effort of its main entry", "docker", "pull", nil, "x", "x", .effort("Pull")),
    ("the row of a held fixed thing says Fixed", "app", nil, .fixed, "x", "x", .fixed),
    ("a held thing that is not fixed keeps its effort", "app", nil, .notFixed(count: 2), "x", "x", .effort("A few min")),
    ("a held fixed Docker entry does not mark the group row", "docker", "pull", .fixed, "entry", "entry", .effort("Pull")),
    ("the row of the held ID says Fixed, also when the snapshot has another ID", "app", nil, .fixed, "x", "old", .fixed),
    ("the row of the snapshot ID of a result under a new ID keeps its effort", "app", nil, .fixed, "new", "x", .effort("A few min")),
])
func eachRowEndsWithItsEffortOrFixed(
    name: String, kind: String, mainEffort: String?, outcome: CheckOutcome?, heldID: String, snapshotID: String,
    want: PanelRowEnd
) throws {
    let thing = try reasonThing("exploited", id: "x", kind: kind)
    let main = try mainEffort.map { try reasonThing("exploited", id: "entry", kind: "docker_entry", effort: $0) }
    let held = try outcome.map { outcome in
        let snapshot = try reasonThing("exploited", id: snapshotID, kind: heldID == "entry" ? "docker_entry" : kind)
        return HeldCard(id: heldID, snapshot: snapshot, outcome: outcome, tab: .urgent)
    }
    #expect(panelRowEnd(thing, main: main, held: held) == want, "\(name)")
}

// The progress line shows only on the Urgent tab, and only with news (R548,
// R694).
@Test(arguments: [
    ("the Urgent tab with a fixed thing", UrgencyTab.urgent, UrgentProgress(fixed: 1, total: 4, ignoredToday: 0) as UrgentProgress?, true),
    ("the Urgent tab with a thing ignored today", .urgent, UrgentProgress(fixed: 0, total: 4, ignoredToday: 1), true),
    ("the Urgent tab with no news", .urgent, UrgentProgress(fixed: 0, total: 4, ignoredToday: 0), false),
    ("the High tab with a fixed thing", .high, UrgentProgress(fixed: 1, total: 4, ignoredToday: 0), false),
    ("no progress", .urgent, nil, false),
])
func theProgressLineShowsOnlyOnTheUrgentTabWithNews(
    name: String, tab: UrgencyTab, progress: UrgentProgress?, shows: Bool
) {
    #expect(panelProgress(tab: tab, progress: progress) == (shows ? progress : nil), "\(name)")
}

// The words and the bar of the progress line (R548). The words are the
// contract of the line, so the test reads them.
@Test(arguments: [
    ("fixed only", UrgentProgress(fixed: 3, total: 19, ignoredToday: 0), "3 of 19 fixed", 3.0 / 19),
    ("fixed and ignored", UrgentProgress(fixed: 3, total: 19, ignoredToday: 2), "3 of 19 fixed · 2 ignored", 3.0 / 19),
    ("no total", UrgentProgress(fixed: 0, total: 0, ignoredToday: 1), "0 of 0 fixed · 1 ignored", 0),
])
func theProgressLineSaysWhatIsFixedAndIgnored(name: String, progress: UrgentProgress, words: String, fraction: Double) {
    #expect(progress.words == words, "\(name)")
    #expect(progress.fraction == fraction, "\(name)")
}

// The second line of an Ignored row: its tab, and "by your agent" (M11).
@Test(arguments: [
    ("an Urgent row that the person ignored", "today", false, "Urgent"),
    ("a High row that the agent ignored", "this_week", true, "High · by your agent"),
    ("a row of a time word that this app does not know", "someday", false, "Low"),
])
func anIgnoredRowSaysItsTabAndTheAgent(name: String, when: String, byAgent: Bool, want: String) {
    let row = IgnoredRow(
        id: "x", name: "Example", kind: "app", location: "", when: when, byAgent: byAgent, pending: false)
    #expect(ignoredRowNote(row) == want, "\(name)")
}

// "Ignored N" shows only with an ignored thing (R549).
@Test(arguments: [("nothing ignored", 0, nil as Int?), ("three ignored", 3, 3)])
func theIgnoredLinkShowsOnlyWithAnIgnoredThing(name: String, count: Int, want: Int?) {
    #expect(ignoredLinkCount(count) == want, "\(name)")
}

// The calm block of an empty tab shows only for an empty tab of a list
// (Part B row 40); the other states have their own blocks (Task 7).
@Test(arguments: [
    ("an empty tab of a list", Screen.State.things, [Thing.ID](), UrgencyTab.high as UrgencyTab?),
    ("a tab with rows", .things, ["a"], nil),
    ("all clear", .allClear, [], nil),
    ("the first scan", .firstScan, [], nil),
    ("an engine that needs an update", .needsUpdate, [], nil),
])
func onlyAnEmptyTabOfAListGivesTheCalmBlock(name: String, state: Screen.State, rows: [Thing.ID], want: UrgencyTab?) {
    #expect(panelEmptyTab(.high, state: state, rows: rows) == want, "\(name)")
}
