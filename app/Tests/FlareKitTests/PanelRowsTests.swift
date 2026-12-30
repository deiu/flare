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

// A result that ends the update has no eyebrow: a fixed update is not the
// thing to do first (R808).
@Test(arguments: [
    ("the first row of the Urgent tab", UrgencyTab.urgent, 0 as Int?, nil as CheckState?,
     cardLabel(tab: .urgent, index: 0) as String?),
    ("the second row of the Urgent tab", .urgent, 1, nil, nil),
    ("the first row of the High tab", .high, 0, nil, nil),
    ("a thing that the Urgent tab does not list", .urgent, nil, nil, nil),
    ("the first Urgent row with a fixed result", .urgent, 0, .done(.fixed, name: "Example", imagesLeft: nil), nil),
    ("the first Urgent row with a result that left the list", .urgent, 0,
     .done(.leftList, name: "Example", imagesLeft: nil), nil),
    ("the first Urgent row with a not fixed result", .urgent, 0,
     .done(.notFixed(count: 1), name: "Example", imagesLeft: nil), cardLabel(tab: .urgent, index: 0)),
])
func onlyTheFirstUrgentRowHasTheEyebrow(
    name: String, tab: UrgencyTab, index: Int?, check: CheckState?, want: String?
) {
    #expect(paneEyebrow(tab: tab, index: index, check: check) == want, "\(name)")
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
        // The press is kept for the checked ID, the ID of the snapshot.
        name: "a result under a new ID that the tab does not list comes back under that ID, at its place",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1), id: "c2"), press: press("c", at: 1),
        want: [["a", "c2", "b"]]),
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
// The ignored entries of the Docker group pane leave out the tab, as the old
// group view did.
@Test(arguments: [
    ("an Urgent row that the person ignored", "today", false, true, "Urgent"),
    ("a High row that the agent ignored", "this_week", true, true, "High · by your agent"),
    ("a row of a time word that this app does not know", "someday", false, true, "Low"),
    ("a Docker entry that the person ignored", "today", false, false, ""),
    ("a Docker entry that the agent ignored", "today", true, false, "by your agent"),
])
func anIgnoredRowSaysItsTabAndTheAgent(name: String, when: String, byAgent: Bool, tab: Bool, want: String) {
    let row = IgnoredRow(
        id: "x", name: "Example", kind: "app", location: "", when: when, byAgent: byAgent, pending: false)
    #expect(ignoredRowNote(row, tab: tab) == want, "\(name)")
}

// "Ignored N" shows only with an ignored thing (R549).
@Test(arguments: [("nothing ignored", 0, nil as Int?), ("three ignored", 3, 3)])
func theIgnoredLinkShowsOnlyWithAnIgnoredThing(name: String, count: Int, want: Int?) {
    #expect(ignoredLinkCount(count) == want, "\(name)")
}

// A first selection is no move: the list of a tab brings the row into view
// at once when it had no selected row, and animates only a change from one
// row to another.
@Test(arguments: [
    ("the first settle at an open selects the first row", nil as Thing.ID?, false),
    ("a key or a click moves to another row", "app|1" as Thing.ID?, true),
])
func onlyAMoveFromARowAnimatesTheScrollOfTheList(name: String, old: Thing.ID?, want: Bool) {
    #expect(selectionScrollAnimates(from: old) == want, "\(name)")
}

// The calm block of an empty tab shows only for an empty tab of a list
// (Part B row 40); the other states have their own blocks (`PaneShown`).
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

// What the list column shows (M21, R804): the Ignored list in every state,
// because the more menu opens it everywhere (B16); no list with a notice or
// an engine that needs an update; the dim rows of the first scan only while
// the first scan runs and has not failed, as the ring of its tile turns
// (`firstScanTileTurns`), because dim rows say that a list comes; "Fixed
// lately" in the all clear state, except while a held result draws its row,
// which stays at its place (R800).
private func listScreen(_ state: Screen.State, scanning: Bool = false, failed: Bool = false) -> Screen {
    var screen = Screen.initial
    screen.state = state
    screen.scanning = scanning
    screen.footerError = failed ? Presenter.scanFailedLine : nil
    return screen
}

@Test(arguments: [
    ("the Ignored list wins in a list", PanelModel.Mode.ignored, listScreen(.things), false, ["a"], PanelList.ignored),
    ("the Ignored list wins with a notice", .ignored, listScreen(.firstScan), true, [], .ignored),
    ("the Ignored list wins over all clear", .ignored, listScreen(.allClear), false, [], .ignored),
    ("a notice has no list", .updates, listScreen(.firstScan, scanning: true), true, [], PanelList.none),
    ("a notice wins over a list", .updates, listScreen(.things), true, ["a"], PanelList.none),
    ("the first scan that runs has dim rows", .updates, listScreen(.firstScan, scanning: true), false, [],
     .placeholder),
    ("a first scan that failed has no rows", .updates, listScreen(.firstScan, failed: true), false, [],
     PanelList.none),
    ("the retry of a failed first scan has no rows", .updates, listScreen(.firstScan, scanning: true, failed: true),
     false, [], PanelList.none),
    ("the first scan before it starts has no rows", .updates, listScreen(.firstScan), false, [], PanelList.none),
    ("an engine that needs an update has no list", .updates, listScreen(.needsUpdate), false, [], PanelList.none),
    ("all clear has Fixed lately", .updates, listScreen(.allClear), false, [], .allClear),
    ("all clear with a held row keeps the tabs", .updates, listScreen(.allClear), false, ["held"], .updates),
    ("a list has the tabs", .updates, listScreen(.things), false, ["a"], .updates),
    ("an empty tab of a list has the tabs", .updates, listScreen(.things), false, [], .updates),
] as [(String, PanelModel.Mode, Screen, Bool, [Thing.ID], PanelList)])
func eachStateGivesItsList(
    name: String, mode: PanelModel.Mode, screen: Screen, notice: Bool, rows: [Thing.ID], want: PanelList
) {
    #expect(panelList(mode: mode, screen: screen, notice: notice, rows: rows) == want, "\(name)")
}

// The header offers no search and no scan with a notice, since no scan can
// run (Part B row 1), and the search only while the scan lists updates. The
// item "Ignored updates" of the more menu is off while nothing is ignored,
// because the list would be empty, with no words (the old gear had no way
// to an empty Ignored list).
@Test(arguments: [
    ("a notice offers neither", Screen.State.firstScan, true, 0,
     PanelHeaderOffer(search: false, scan: false, ignored: false)),
    ("a list offers both and the Ignored list", .things, false, 2,
     PanelHeaderOffer(search: true, scan: true, ignored: true)),
    ("nothing ignored turns the Ignored item off", .things, false, 0,
     PanelHeaderOffer(search: true, scan: true, ignored: false)),
    ("the first scan offers the scan only", .firstScan, false, 0,
     PanelHeaderOffer(search: false, scan: true, ignored: false)),
    ("all clear offers the scan and the Ignored list", .allClear, false, 1,
     PanelHeaderOffer(search: false, scan: true, ignored: true)),
    ("an engine that needs an update offers the scan only", .needsUpdate, false, 0,
     PanelHeaderOffer(search: false, scan: true, ignored: false)),
    ("a pending Ignore with a notice still opens the Ignored list", .firstScan, true, 1,
     PanelHeaderOffer(search: false, scan: false, ignored: true)),
] as [(String, Screen.State, Bool, Int, PanelHeaderOffer)])
func theHeaderOffersOnlyWhatCanWork(
    name: String, state: Screen.State, notice: Bool, ignoredCount: Int, want: PanelHeaderOffer
) {
    #expect(panelHeaderOffer(state: state, notice: notice, ignoredCount: ignoredCount) == want, "\(name)")
}

// Only the Urgent tab is lit, and only while it has updates: its dot in the
// tab bar and the ember spark of the mark in the header are one signal, so
// neither shows for an empty Urgent tab or for the updates of another tab.
@Test(arguments: [
    ("the Urgent tab with updates is lit", UrgencyTab.urgent, [UrgencyTab.urgent: ["a"]], true),
    ("an empty Urgent tab is not lit", .urgent, [.urgent: [], .high: ["h"]], false),
    ("an Urgent tab with no rows at all is not lit", .urgent, [:], false),
    ("another tab with updates is not lit", .high, [.urgent: ["a"], .high: ["h"]], false),
] as [(String, UrgencyTab, [UrgencyTab: [Thing.ID]], Bool)])
func onlyTheUrgentTabWithUpdatesIsLit(name: String, tab: UrgencyTab, tabs: [UrgencyTab: [Thing.ID]], want: Bool) {
    #expect(panelTabLit(tab, tabs: tabs) == want, "\(name)")
}

// MARK: The pane of one update (Task 3)

/// paneThing makes a thing from the base fields of an app, with `fields`
/// put over them, so a row names only what it is about.
private func paneThing(_ fields: [String: Any]) throws -> Thing {
    var body: [String: Any] = [
        "id": "x", "place": "mac", "kind": "app", "name": "Example", "location": "/Applications/Example.app",
        "when": "today", "reason": ["code": "exploited", "label": "Used in real attacks"], "not_sure": false,
        "effort": ["code": "update", "label": "Update, a few min"],
        "action": ["type": "update_app", "title": "Update Example to 2.0", "steps": [String]()],
        "flaws": 1, "critical": 0,
    ]
    body.merge(fields) { _, new in new }
    // The output decoder reads the dates of the engine, which a plain
    // decoder of one thing does not.
    let output: [String: Any] = ["schema": 4, "generated": "2027-01-15T09:00:00Z", "things": [body]]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: output)).things[0]
}

/// paneFlaw makes one flaw of a flaw list.
private func paneFlaw(
    _ id: String, level: String = "high", exploited: Bool = false, likely: Bool = false, malicious: Bool = false,
    notSure: Bool = false, url: String = "", fixed: String = "2.0", fixedIn: String = ""
) -> [String: Any] {
    ["id": id, "title": "Flaw \(id)", "level": level, "exploited": exploited, "likely": likely,
     "malicious": malicious, "not_sure": notSure, "url": url, "fixed": fixed, "fixed_in": fixedIn]
}

// The dashed tile of doubt reads the reason sign, as the tone does: the
// engine's mark of doubt and the code that always means doubt both give it,
// and a certain thing never does (Part B row 14).
@Test(arguments: [
    ("a certain thing", "exploited", false, false),
    ("a thing that the engine marks not sure", "exploited", true, true),
    ("the code may_be_behind with no mark", "may_be_behind", false, true),
])
func onlyAThingInDoubtHasTheDashedTile(name: String, code: String, notSure: Bool, want: Bool) throws {
    let thing = try paneThing(["reason": ["code": code, "label": "words"], "not_sure": notSure])
    #expect(panelInDoubt(thing) == want, "\(name)")
}

// The links of the header: the release notes of an app only (R515), and
// the Dependabot page of a repo only (Part B rows 29 and 30), as a link of
// its own only with no editor button: with one, the page is in the menu of
// that button (R698), and before the editor list is loaded the pane cannot
// tell yet, so it shows no link that would then move. The words are the
// contract of the links, so the test reads them.
private let paneEditorApp = EditorApp(
    id: "com.example.editor", name: "Example Editor", url: URL(fileURLWithPath: "/Applications/Example Editor.app"))

@Test(arguments: [
    ("an app with release notes", "app", true, false, nil as EditorApp?, true, ["Release notes"]),
    ("an app with no release notes", "app", false, false, nil, true, []),
    ("a runtime with release notes", "runtime", true, false, nil, true, []),
    ("an app with a Dependabot page", "app", false, true, nil, true, []),
    ("a repo with release notes and a Dependabot page", "repo", true, true, nil, true, ["Dependabot"]),
    ("a repo with no Dependabot page", "repo", false, false, nil, true, []),
    ("a repo with an editor has Dependabot in its menu", "repo", false, true, paneEditorApp, true, []),
    ("a repo before its editor list is loaded", "repo", false, true, nil, false, []),
    ("an app before the editor list is loaded", "app", true, false, nil, false, ["Release notes"]),
])
func theHeaderLinksAreTheReleaseNotesOfAnAppAndDependabotOfARepo(
    name: String, kind: String, notes: Bool, dependabot: Bool, editor: EditorApp?, loaded: Bool, want: [String]
) throws {
    var fields: [String: Any] = ["kind": kind]
    if notes { fields["release_notes_url"] = "https://example.com/notes" }
    if dependabot { fields["dependabot_url"] = "https://example.com/dependabot" }
    let links = paneLinks(try paneThing(fields), editor: editor, editorsLoaded: loaded)
    #expect(links.map(\.words) == want, "\(name)")
    let urls = links.map(\.url.absoluteString)
    #expect(
        urls == want.map { $0 == "Dependabot" ? "https://example.com/dependabot" : "https://example.com/notes" },
        "\(name)")
}

// The reason box: the engine's sentence of the reason, the detail only when
// it says something, and the not checked line with the sentence of its own
// code (Part B rows 16 and 27). The two codes have different sentences, so a
// swapped pair fails.
@Test(arguments: [
    ("a reason with its sentence", "exploited", nil as String?, nil as String?, "S-exploited" as String?, nil as String?, false, nil as String?),
    ("a reason with no sentence", "brand_new", nil, nil, nil, nil, false, nil),
    ("an empty detail shows no line", "exploited", "", nil, "S-exploited", nil, false, nil),
    ("a detail", "exploited", "A process listens on port 3000.", nil, "S-exploited", "A process listens on port 3000.", false, nil),
    ("a place that was not checked", "exploited", nil, "unreadable", "S-exploited", nil, true, "S-unreadable"),
    ("a place that was not checked with no sentence", "exploited", nil, "other_code", "S-exploited", nil, true, nil),
])
func theReasonBoxSaysItsSentenceDetailAndWhatWasNotChecked(
    name: String, code: String, detail: String?, notChecked: String?, sentence: String?, wantDetail: String?,
    wantNotChecked: Bool, notCheckedSentence: String?
) throws {
    var fields: [String: Any] = ["reason": ["code": code, "label": "Label of \(code)"]]
    if let detail { fields["detail"] = detail }
    if let notChecked { fields["not_checked"] = notChecked }
    let texts = ["exploited": "S-exploited", "unreadable": "S-unreadable"]
    let reason = paneReason(try paneThing(fields), sentence: { texts[$0] })
    #expect(reason.label == "Label of \(code)", "\(name)")
    #expect(reason.sentence == sentence, "\(name)")
    #expect(reason.detail == wantDetail, "\(name)")
    #expect((reason.notChecked != nil) == wantNotChecked, "\(name)")
    #expect(reason.notChecked?.sentence == notCheckedSentence, "\(name)")
}

/// FixWant is what a row of the fix test expects: the main title, the
/// count of steps, the commands with their copy text, whether the commands
/// come first, the titles of the other fixes with their command counts, and
/// the line of commands as the pane first shows it, with the rows of "Other
/// fixes" that are open at first.
private struct FixWant: Sendable {
    var title: String? = nil
    var steps = 0
    var commands: [String] = []
    var copies: [String?] = []
    var folders: [String] = []
    var commandsFirst = false
    var others: [String] = []
    var otherCommands: [Int] = []
    var neverRuns = false
    var empty = false
}

/// FixRow is one row of the fix test: the fields of the thing as JSON text,
/// because a dictionary of Any cannot cross into a test argument.
private struct FixRow: Sendable, CustomTestStringConvertible {
    let name: String
    let fields: Data
    let want: FixWant

    init(_ name: String, _ fields: [String: Any], _ want: FixWant) {
        self.name = name
        self.fields = (try? JSONSerialization.data(withJSONObject: fields)) ?? Data()
        self.want = want
    }

    var testDescription: String { name }
}

// The fix of the pane (plan, Task 3; Part B row 36): every step of the main
// action, its command with the text of its Copy, the commands of a Docker
// entry first with their folders (R562), the other actions of every kind,
// and the line "Flare never runs a command." only when a block has a
// command.
private let fixRows: [FixRow] = [
    FixRow("an app with steps and no command", [
        "action": ["type": "update_app", "title": "Update Example to 2.0", "steps": ["Open it.", "Update it."]],
    ], FixWant(steps: 2)),
    FixRow("a tool with one command", [
        "kind": "homebrew", "name": "node",
        "action": ["type": "brew_upgrade", "title": "Update node to 26.3.1", "command": "brew upgrade node"],
    ], FixWant(commands: ["brew upgrade node"], copies: ["brew upgrade node"], folders: [""], neverRuns: true)),
    FixRow("a command with a control character shows with no Copy", [
        "action": ["type": "brew_upgrade", "title": "Update Example to 2.0", "command": "brew upgrade\u{7}node"],
    ], FixWant(commands: ["brew upgrade\u{7}node"], copies: [nil], folders: [""], neverRuns: true)),
    FixRow("a Homebrew group with another fix", [
        "kind": "homebrew", "name": "Homebrew",
        "action": ["type": "brew_upgrade", "title": "Upgrade Homebrew packages", "command": "brew upgrade node"],
        "actions": [
            ["type": "brew_upgrade", "title": "Upgrade Homebrew packages", "command": "brew upgrade node"],
            ["type": "brew_upgrade", "title": "Upgrade node to 20.12.2", "command": "brew upgrade node"],
        ],
    ], FixWant(
        commands: ["brew upgrade node"], copies: ["brew upgrade node"], folders: [""],
        others: ["Upgrade node to 20.12.2"], otherCommands: [1], neverRuns: true)),
    FixRow("a runtime whose other fix has steps only", [
        "kind": "runtime", "name": "node 16",
        "action": ["type": "update_app", "title": "Update node to 16.20.2", "steps": ["Install 16.20.2."]],
        "actions": [
            ["type": "update_app", "title": "Update node to 16.20.2", "steps": ["Install 16.20.2."]],
            ["type": "update_app", "title": "Update node to 22.9.0", "steps": ["Install 22.9.0."]],
            ["type": "check_advisory", "title": "Read the advisory", "steps": ["Read it."]],
        ],
    ], FixWant(steps: 1, others: ["Update node to 22.9.0", "Read the advisory"], otherCommands: [0, 0])),
    FixRow("a repo with no plan names its action, which its title does not say", [
        "kind": "repo", "name": "web", "place": "code", "location": "/Users/example/dev/web",
        "action": ["type": "bump_dependency", "title": "Update the dependencies of web"],
        "actions": [
            ["type": "bump_dependency", "title": "Update the dependencies of web"],
            ["type": "bump_dependency", "title": "Update lodash to 4.17.21", "command": "npm install 'lodash@4.17.21'"],
        ],
    ], FixWant(
        title: "Update the dependencies of web", others: ["Update lodash to 4.17.21"], otherCommands: [1],
        neverRuns: true)),
    FixRow("a Docker entry gives its commands first, with their folders", [
        "kind": "docker_entry", "name": "worker:1", "place": "code",
        "action": ["type": "rebuild_image", "title": "Pull worker:1 again", "command": "docker compose pull",
                   "steps": ["Start the containers again."]],
        "docker_entry": ["entry": "compose", "commands": [
            ["folder": "/tmp/example/app", "command": "docker compose pull"],
            ["folder": "", "command": "docker image prune"],
        ]],
    ], FixWant(
        steps: 1, commands: ["docker compose pull", "docker image prune"],
        copies: ["cd '/tmp/example/app' && docker compose pull", "docker image prune"],
        folders: ["/tmp/example/app", ""], commandsFirst: true, neverRuns: true)),
    FixRow("an action with nothing to show", [
        "action": ["type": "update_app", "title": "Update Example to 2.0"],
    ], FixWant(empty: true)),
    // The shapes of real data (RealShape): an advisory to read is titled by
    // the name, so its sentence heads its fix; a runtime is titled by its
    // action, so its fix has no title; a fix with no step and no command is
    // empty, so the pane draws no heading for it.
    FixRow("an app with an advisory to read gives the sentence to its fix", RealShape.advisoryApp.fields, FixWant(
        title: "Flare cannot tell which versions of Example Browser have this flaw: check the advisory", steps: 1)),
    FixRow("the Homebrew group with an advisory to read and two other fixes", RealShape.advisoryHomebrew.fields,
        FixWant(
            title: "No upgrade target for example-lib in the data: check the advisory", steps: 2,
            others: ["Upgrade Homebrew packages", "Update example-a to 3.5.10"], otherCommands: [1, 1],
            neverRuns: true)),
    FixRow("a runtime whose title lacks its name has no fix title", RealShape.runtimeLead.fields, FixWant(
        steps: 3, commands: ["softwareupdate --list"], copies: ["softwareupdate --list"], folders: [""],
        neverRuns: true)),
    FixRow("a runtime with no command and no step has an empty fix", RealShape.runtimeNoSteps.fields,
        FixWant(empty: true)),
    FixRow("an advisory to read whose name is its title has no fix title", [
        "name": "Read the advisory",
        "action": ["type": "check_advisory", "title": "Read the advisory", "steps": ["Read it."]],
    ], FixWant(steps: 1)),
    FixRow("an advisory to read of a thing with no name keeps the title in the header", [
        "name": "",
        "action": ["type": "check_advisory", "title": "Read the advisory", "steps": ["Read it."]],
    ], FixWant(steps: 1)),
    FixRow("a Docker entry with an advisory to read keeps no fix title", [
        "kind": "docker_entry", "name": "worker:1", "place": "code",
        "action": ["type": "check_advisory", "title": "No upgrade target for example-lib in the data: check the advisory",
                   "steps": ["Read it."]],
    ], FixWant(steps: 1)),
]

@Test(arguments: fixRows)
private func thePaneShowsEveryFixWithItsCommands(row: FixRow) throws {
    let (name, want) = (row.name, row.want)
    let fields = try #require(try JSONSerialization.jsonObject(with: row.fields) as? [String: Any])
    let fix = paneFix(try paneThing(fields))
    #expect(fix.main.title == want.title, "\(name)")
    #expect(fix.main.steps.count == want.steps, "\(name)")
    #expect(fix.main.commands.map(\.command) == want.commands, "\(name)")
    #expect(fix.main.commands.map(\.copy) == want.copies, "\(name)")
    #expect(fix.main.commands.map(\.folder) == want.folders, "\(name)")
    #expect(fix.main.commandsFirst == want.commandsFirst, "\(name)")
    #expect(fix.others.map(\.title) == want.others.map { Optional($0) }, "\(name)")
    #expect(fix.others.map(\.commands.count) == want.otherCommands, "\(name)")
    #expect(fix.neverRuns(open: OtherFixFolds().open(fix)) == want.neverRuns, "\(name)")
    #expect(fix.isEmpty == want.empty, "\(name)")
}

// The updated box with no check (Part B row 22): only a thing that was
// updated has it; it lists the first 5 flaws that stay open with "and N
// more", and has the look of doubt when a flaw is not sure. A thing that
// was not updated has none, also with a flaw in doubt (`updateNote` gives a
// note with no title only to a check).
@Test(arguments: [
    ("a thing that was not updated, with a flaw in doubt", false, 3, 1, nil as Bool?, 0, nil as Int?),
    ("an updated thing with 7 sure flaws", true, 7, 0, true, 5, 2),
    ("an updated thing with 3 flaws, one in doubt", true, 3, 1, false, 3, nil),
    ("an updated thing with no flaw list", true, 0, 0, false, 0, nil),
    ("an updated thing with exactly 5 sure flaws", true, 5, 0, true, 5, nil),
])
func anUpdatedThingShowsItsBoxWithNoCheck(
    name: String, updated: Bool, flaws: Int, doubtful: Int, sure: Bool?, listed: Int, more: Int?
) throws {
    let now = try #require(ISO8601DateFormatter().date(from: "2027-01-15T09:00:00Z"))
    // The first flaws carry each tag, so the rows of the box show which
    // tags they say: all of them, in the order of `flawTags` (R807).
    var fields: [String: Any] = [
        "flaws": max(flaws, 4),
        "flaw_list": (0..<flaws).map {
            paneFlaw(
                "CVE-\($0)", exploited: $0 == 0 || $0 == 2, likely: $0 == 1 || $0 == 2, malicious: $0 == 2,
                notSure: $0 >= flaws - doubtful)
        },
    ]
    if updated {
        fields["version"] = "2.0"
        fields["updated_from"] = "1.9"
        fields["updated_at"] = "2027-01-15T07:00:00Z"
    }
    let box = paneUpdated(try paneThing(fields), now: now)
    #expect(box?.note.sure == sure, "\(name)")
    #expect(box?.note.title?.hasPrefix("Updated to 2.0") ?? !updated, "\(name)")
    #expect((box?.rows ?? []).map(\.flaw.id) == (0..<listed).map { "CVE-\($0)" }, "\(name)")
    let tags: [[FlawTag]] = [[.exploited], [.likely], [.malicious, .exploited], [], []]
    #expect((box?.rows ?? []).map(\.tags) == Array(tags.prefix(listed)), "\(name)")
    #expect(box?.more == more, "\(name)")
}

// The flaws fold after 5 (M19, R802): the first 5 and "Show all N flaws",
// which counts every flaw, then every flaw and "Show the first 5", which
// folds them again, as the prototype has it. The words are the contract of
// the link, so the test reads them.
@Test(arguments: [
    ("no flaw", 0, false, 0, nil as String?),
    ("3 flaws", 3, false, 3, nil),
    ("5 flaws have no link", 5, false, 5, nil),
    ("5 flaws unfolded have no link", 5, true, 5, nil),
    ("6 flaws folded", 6, false, 5, "Show all 6 flaws"),
    ("6 flaws unfolded", 6, true, 6, "Show the first 5"),
    ("60 flaws folded", 60, false, 5, "Show all 60 flaws"),
    ("60 flaws unfolded", 60, true, 60, "Show the first 5"),
])
func theFlawsFoldAfterFiveAndFoldBack(name: String, total: Int, showAll: Bool, count: Int, words: String?) {
    let shown = paneFlawsShown(total: total, showAll: showAll)
    #expect(shown.count == count, "\(name)")
    #expect(shown.link?.words == words, "\(name)")
}

// A long command of the pane (`paneCommandIsLong`): more than 4 lines once
// each line wraps at the widest line of the box (52 characters), which
// always draws past 4 lines. A shorter command shows whole, so the box never
// hides text without a button, and a button always shows more.
@Test(arguments: [
    ("a short command", "brew upgrade node", false),
    ("4 lines", "a\nb\nc\nd", false),
    ("5 lines", "a\nb\nc\nd\ne", true),
    ("5 lines with an empty last line", "a\nb\nc\nd\n", true),
    ("208 characters, just under the count", String(repeating: "a ", count: 104), false),
    ("209 characters, just over the count", String(repeating: "a ", count: 104) + "b", true),
])
func aCommandOfThePaneIsLongPastFourLines(name: String, command: String, want: Bool) {
    #expect(paneCommandIsLong(command, lineChars: commandLineChars(.pane, on: .menuBar)) == want, "\(name)")
}

// The line count of each command box is one rule of the width of its place
// on its surface (`commandLineChars`): the widest pane less the padding of
// the pane, the indent of the place, the well and "$ ", over the advance of
// the mono font, rounded down. The counts of the menu bar panel must stay
// 52, 52, 49, 45 and 47. The counts of the window are checked against the drawn
// text (`aLineOfTheCountFitsTheDrawnBoxAndOneMoreWraps`).
@Test(arguments: [
    ("How to fix", CommandBoxPlace.pane, 52),
    ("a Docker entry", .dockerEntry, 52),
    ("a plan step", .planStep, 45),
    ("a snippet", .planSnippet, 47),
    ("an open row of Other fixes", .otherFix, 49),
])
func eachCommandBoxOfThePanelKeepsItsLineCount(name: String, place: CommandBoxPlace, want: Int) {
    #expect(commandLineChars(place, on: .menuBar) == want, "\(name)")
}

// What the count is for: a command of one line that would wrap to 5 lines
// in the panel is long there and gets "Show the full command", and the same
// command shows whole in the wider pane of the window, where it wraps to 4.
@Test(arguments: [
    ("208 characters", 208, false, false),
    ("209 characters", 209, true, false),
    ("244 characters", 244, true, false),
    ("245 characters", 245, true, true),
])
func aCommandThatIsLongInThePanelCanShowWholeInTheWindow(name: String, length: Int, panel: Bool, window: Bool) {
    let command = String(repeating: "a", count: length)
    #expect(paneCommandIsLong(command, lineChars: commandLineChars(.pane, on: .menuBar)) == panel, "\(name)")
    #expect(paneCommandIsLong(command, lineChars: commandLineChars(.pane, on: .window)) == window, "\(name)")
}

// The command box of an open plan step is narrower than the one of "How to
// fix", so its cap counts its own widest line: 4 x 45 = 180 characters with
// "$", and 4 x 47 = 188 for the snippet with none. A command of the plan
// that the wide box would show whole wraps past 4 lines there.
@Test(arguments: [
    ("180 characters in a step", String(repeating: "a ", count: 90), commandLineChars(.planStep, on: .menuBar), false),
    ("181 characters in a step", String(repeating: "a ", count: 90) + "b", commandLineChars(.planStep, on: .menuBar), true),
    ("188 characters of a snippet", String(repeating: "a ", count: 94), commandLineChars(.planSnippet, on: .menuBar), false),
    ("189 characters of a snippet", String(repeating: "a ", count: 94) + "b", commandLineChars(.planSnippet, on: .menuBar), true),
    ("5 lines in a step", "a\nb\nc\nd\ne", commandLineChars(.planStep, on: .menuBar), true),
    // The line ends are no characters of a line: 4 full lines of 45 draw 4
    // lines, though the text is 183 characters long.
    ("4 lines of 45 in a step", Array(repeating: String(repeating: "a", count: 45), count: 4).joined(separator: "\n"),
     commandLineChars(.planStep, on: .menuBar), false),
    ("one line of 181 in a step", String(repeating: "a", count: 181), commandLineChars(.planStep, on: .menuBar), true),
    ("2 lines that wrap to 5 in a step", String(repeating: "a", count: 90) + "\n" + String(repeating: "a", count: 91),
     commandLineChars(.planStep, on: .menuBar), true),
] as [(String, String, Int, Bool)])
func aCommandOfThePlanIsLongAtItsOwnWidth(name: String, command: String, lineChars: Int, want: Bool) {
    #expect(paneCommandIsLong(command, lineChars: lineChars) == want, "\(name)")
}

// The arrow of the editor button has no words, so its VoiceOver label and
// tooltip say what its menu holds (the rule of today's editor button).
@Test(arguments: [
    ("other editors and Dependabot", true, true, "Other editors and Dependabot"),
    ("only Dependabot", false, true, "Dependabot"),
    ("only other editors", true, false, "Other editors"),
])
func theArrowOfTheEditorButtonSaysWhatItsMenuHolds(name: String, editors: Bool, dependabot: Bool, label: String) {
    var items: [EditorMenuItem] = []
    if editors { items.append(.editor(paneEditorApp)) }
    if dependabot { items.append(.dependabot(URL(string: "https://example.com/dependabot")!)) }
    let words = editorMenuWords(items)
    #expect(words.label == label, "\(name)")
    #expect(words.help.contains("Dependabot") == dependabot, "\(name)")
    #expect(words.help.contains("another editor") == editors, "\(name)")
}

/// planStep makes one step of a plan as the engine writes it.
private func planStep(commands: [String] = [], checks: [String] = [], cooldown: [String] = []) -> [String: Any] {
    ["kind": "update", "title": "Update the packages", "commands": commands, "checks": checks,
     "cooldown_commands": cooldown, "cooldown_days": 14, "notes": ["A note."],
     "packages": [["name": "example-package", "from": "1.0.0", "to": "1.0.1"]]]
}

/// planFolderFields makes one folder of a plan with `steps`.
private func planFolderFields(_ steps: [[String: Any]]) -> [String: Any] {
    ["folder": "/Users/example/dev/example-repo", "relative": "", "tool": "npm", "lock_file": "package-lock.json",
     "closing": "", "steps": steps]
}

// What the pane shows under the reason box: a repo with a fix plan shows the
// plan in place of "How to fix", and the line "Flare never runs a command."
// closes it only when a step has something to run (a command, an optional
// check or a cooldown command, R807); a repo with no plan and every other
// kind show "How to fix" with "Other fixes" (R807).
@Test(arguments: [
    "a repo with a plan and a command", "a repo with a plan of notes only", "a repo with a plan whose step only checks",
    "a repo with a plan whose later folder has a cooldown command", "a repo with no plan", "an app",
])
func aRepoWithAPlanShowsItsPlanInPlaceOfHowToFix(name: String) throws {
    var fields: [String: Any] = [
        "kind": "repo", "name": "example-repo", "place": "code", "location": "/Users/example/dev/example-repo",
        "action": ["type": "bump_dependency", "title": "Update the dependencies of example-repo"],
        "actions": [
            ["type": "bump_dependency", "title": "Update the dependencies of example-repo"],
            ["type": "bump_dependency", "title": "Update example-package to 1.0.1",
             "command": "npm install 'example-package@1.0.1'"],
        ],
    ]
    let want: PaneBody
    switch name {
    case "a repo with a plan and a command":
        fields["plan"] = [planFolderFields([planStep(commands: ["npm update 'example-package'"])])]
        want = .plan(neverRuns: true)
    case "a repo with a plan of notes only":
        fields["plan"] = [planFolderFields([planStep()])]
        want = .plan(neverRuns: false)
    case "a repo with a plan whose step only checks":
        fields["plan"] = [planFolderFields([planStep(checks: ["pip install -r 'requirements.txt'"])])]
        want = .plan(neverRuns: true)
    case "a repo with a plan whose later folder has a cooldown command":
        fields["plan"] = [
            planFolderFields([planStep()]),
            planFolderFields([planStep(cooldown: ["npm update 'example-package' --before=2026-11-14"])]),
        ]
        want = .plan(neverRuns: true)
    case "a repo with no plan":
        let fix = paneFix(try paneThing(fields))
        // The other fixes stay for a repo with no plan (R807).
        #expect(fix.others.map(\.title) == ["Update example-package to 1.0.1"], "\(name)")
        want = .fix(fix)
    default:
        fields = [:]
        want = .fix(paneFix(try paneThing(fields)))
    }
    #expect(paneBody(try paneThing(fields)) == want, "\(name)")
}

// An open step shows its first 4 packages and "Show all N packages", which
// counts every package, until the person presses it; it does not fold back,
// as today (the rule of the old plan view, R698). A malicious package never
// waits behind the button (hide-only-on-evidence): the engine puts them
// first, and the step shows at least all of them.
@Test(arguments: [
    ("no package", 0, 0, false, 0, nil as String?),
    ("4 packages", 4, 0, false, 4, nil),
    ("5 packages", 5, 0, false, 4, "Show all 5 packages"),
    ("85 packages", 85, 0, false, 4, "Show all 85 packages"),
    ("85 packages after the press", 85, 0, true, 85, nil),
    ("5 malicious of 9", 9, 5, false, 5, "Show all 9 packages"),
    ("2 malicious of 9", 9, 2, false, 4, "Show all 9 packages"),
    ("6 malicious of 6", 6, 6, false, 6, nil),
] as [(String, Int, Int, Bool, Int, String?)])
func anOpenStepShowsFourPackagesFirst(
    name: String, total: Int, malicious: Int, showAll: Bool, count: Int, words: String?
) {
    let shown = planPackagesShown(total: total, malicious: malicious, showAll: showAll)
    #expect(shown.count == count, "\(name)")
    #expect(shown.moreWords == words, "\(name)")
}

// A malicious package stays in view wherever a step lists it: the count
// that must show reaches the last malicious package, not only the first
// ones, so an engine that orders a step in another way hides none.
@Test(arguments: [
    ("no malicious package", [false, false, false], 0),
    ("the first two", [true, true, false, false, false], 2),
    ("one at the seventh place", [false, false, false, false, false, false, true, false, false], 7),
    ("no package", [], 0),
] as [(String, [Bool], Int)])
func theMaliciousPackagesOfAStepStayInView(name: String, malicious: [Bool], end: Int) {
    #expect(planMaliciousEnd(malicious) == end, "\(name)")
}

// The tooltip of the "line N" link of a package: with an editor the link
// opens the file and the tooltip names the line to look at, never promising
// to open at the line; with no editor the words are plain text and the
// tooltip names the place (the rule of the old plan view).
@Test(arguments: [
    ("an editor and a line", true, 14, "Open package.json; the package is on line 14"),
    ("an editor and no line", true, 0, "Open package.json"),
    ("no editor and a line", false, 14, "package.json, line 14"),
    ("no editor and no line", false, 0, "package.json"),
])
func theManifestLinkNamesItsFileAndLine(name: String, opens: Bool, line: Int, want: String) throws {
    let json = #"{"name": "example-package", "from": "1.0.0", "to": "1.0.1", "manifest": "/Users/example/dev/example-repo/package.json", "line": \#(line)}"#
    let package = try JSONDecoder().decode(PlanPackage.self, from: Data(json.utf8))
    #expect(manifestHelp(package, opens: opens) == want, "\(name)")
}

// The tags of a flaw row, in today's order: a used flaw does not also say
// that it is likely to be used (Part B row 37).
@Test(arguments: [
    ("a plain flaw", false, false, false, [FlawTag]()),
    ("a flaw likely to be used soon", false, true, false, [.likely]),
    ("a used flaw that was likely", true, true, false, [.exploited]),
    ("a malicious package", false, false, true, [.malicious]),
    ("a malicious package that is used", true, false, true, [.malicious, .exploited]),
    ("a malicious package that is likely", false, true, true, [.malicious, .likely]),
    ("a malicious package that is used and was likely", true, true, true, [.malicious, .exploited]),
])
func eachFlawRowSaysItsTagsInTodaysOrder(
    name: String, exploited: Bool, likely: Bool, malicious: Bool, want: [FlawTag]
) throws {
    let thing = try paneThing(["flaw_list": [paneFlaw("F", exploited: exploited, likely: likely, malicious: malicious)]])
    #expect(flawTags(thing.flawList[0]) == want, "\(name)")
}

// The square of a flaw row: the attack color first, then the level, and the
// dashed outline of a level that is not rated or not known.
@Test(arguments: [
    ("a used critical flaw", "critical", true, false, FlawMark.attack),
    ("a malicious package with no level", "unknown", false, true, .attack),
    ("a critical flaw", "critical", false, false, .critical),
    ("a high flaw", "high", false, false, .high),
    ("a medium flaw", "medium", false, false, .quiet),
    ("a low flaw", "low", false, false, .quiet),
    ("a flaw that is not rated", "unknown", false, false, .unrated),
    ("a level of a newer engine", "severe", false, false, .unrated),
])
func eachFlawHasTheSquareOfItsLevel(name: String, level: String, exploited: Bool, malicious: Bool, want: FlawMark) throws {
    let thing = try paneThing(["flaw_list": [paneFlaw("F", level: level, exploited: exploited, malicious: malicious)]])
    #expect(flawMark(thing.flawList[0]) == want, "\(name)")
}

// The tooltip of a flaw row holds what the row may leave out: the title, the
// fix in words (with the browser of a host browser's flaw) and the web
// address; a link that is not a web page adds no line.
@Test(arguments: [
    ("a flaw with a web advisory", "https://example.com/a/F", "", ["Flaw F", "fixed in 2.0", "https://example.com/a/F"]),
    ("a flaw whose advisory is not a web page", "file:///etc/hosts", "", ["Flaw F", "fixed in 2.0"]),
    ("a flaw of a host browser", "", "Chrome", ["Flaw F", "fixed in Chrome 2.0"]),
])
func theTooltipOfAFlawHoldsItsTitleFixAndAddress(name: String, url: String, fixedIn: String, want: [String]) throws {
    let thing = try paneThing(["flaw_list": [paneFlaw("F", url: url, fixedIn: fixedIn)]])
    #expect(flawTooltip(thing.flawList[0]).split(separator: "\n").map(String.init) == want, "\(name)")
}

// MARK: The actions and the results of the pane (Task 4)

/// The time of the pane in the rows below: 2027-01-15T09:00:00Z, the time
/// of the output of `paneThing`.
private let paneNow = ISO8601DateFormatter().date(from: "2027-01-15T09:00:00Z")!

/// boxThing is an app with `count` flaws in its list, the last `doubtful` of
/// them not sure; `updated` gives it an update two hours before `paneNow`.
private func boxThing(count: Int, doubtful: Int = 0, updated: Bool = false) throws -> Thing {
    var fields: [String: Any] = [
        "name": "Example Notes", "flaws": count,
        "flaw_list": (0..<count).map { paneFlaw("CVE-\($0)", notSure: $0 >= count - doubtful) },
    ]
    if updated {
        fields["version"] = "2.0"
        fields["updated_from"] = "1.9"
        fields["updated_at"] = "2027-01-15T07:00:00Z"
    }
    return try paneThing(fields)
}

// The action bar follows the card of today (Part B row 38, R538, R674): Ignore
// and Check again only with their controllers, no Ignore for the Docker group
// (M2), a ring while the check runs that stands still with Reduce motion on,
// only "Next" after a fixed or left result, and no main button for `.none`.
@MainActor
@Test func theActionBarShowsTheButtonsOfTheCardOfToday() throws {
    let app = try paneThing([:])
    let group = try paneThing(["id": "docker", "kind": "docker", "name": "Docker images"])
    let settings = CardEndButton.open(.openSettings, .softwareUpdate)
    let rows: [(String, Thing, CheckState?, Bool, Bool, CardEndButton, Bool, PanelActions)] = [
        ("an update with both controllers", app, nil, true, true, .copyPrompt, false,
         PanelActions(left: [.ignore, .checkAgain], main: .end(.copyPrompt))),
        ("no ignore controller gives no Ignore", app, nil, false, true, .copyPrompt, false,
         PanelActions(left: [.checkAgain], main: .end(.copyPrompt))),
        ("no check controller gives no Check again", app, nil, true, false, .copyPrompt, false,
         PanelActions(left: [.ignore], main: .end(.copyPrompt))),
        ("the Docker group has no Ignore", group, nil, true, true, .copyPrompt, false,
         PanelActions(left: [.checkAgain], main: .end(.copyPrompt))),
        ("the open button is the main button", app, nil, true, true, settings, false,
         PanelActions(left: [.ignore, .checkAgain], main: .end(settings))),
        ("an update with no end button has no main button", app, nil, true, true, .none, false,
         PanelActions(left: [.ignore, .checkAgain], main: nil)),
        ("a running check turns its ring", app, .checking, true, true, .copyPrompt, false,
         PanelActions(left: [.ignore, .checking(turns: true)], main: .end(.copyPrompt))),
        ("a running check stands still with Reduce motion on", app, .checking, true, true,
         .copyPrompt, true, PanelActions(left: [.ignore, .checking(turns: false)], main: .end(.copyPrompt))),
        ("a fixed result has only Next", app, .done(.fixed, name: "Example", imagesLeft: nil), true, true,
         .copyPrompt, false, PanelActions(left: [], main: .next)),
        ("a result that left the list has only Next", app, .done(.leftList, name: "Example", imagesLeft: nil),
         true, true, .copyPrompt, false, PanelActions(left: [], main: .next)),
        ("a not fixed result keeps the buttons", app, .done(.notFixed(count: 3), name: "Example", imagesLeft: nil),
         true, true, .copyPrompt, false, PanelActions(left: [.ignore, .checkAgain], main: .end(.copyPrompt))),
        ("a check that could not run keeps the buttons", app,
         .done(.couldNotCheck(.busy), name: "Example", imagesLeft: nil), true, true, .none, false,
         PanelActions(left: [.ignore, .checkAgain], main: nil)),
        ("no controller and no end button give an empty bar", app, nil, false, false, .none, false,
         PanelActions(left: [], main: nil)),
    ]
    for (name, thing, check, canIgnore, canCheck, end, reduceMotion, want) in rows {
        let got = panelActions(
            thing: thing, check: check, canIgnore: canIgnore, canCheck: canCheck, end: end, reduceMotion: reduceMotion)
        #expect(got == want, "\(name)")
    }
    // The bar with what the pane may offer (`paneOffer`). The update that
    // the pane keeps as it was shown while its check runs has no "Ignore"
    // (R810), and shows the ring also when the state it shows is not a
    // running check (the check of another entry than the main entry of the
    // Docker group). The snapshot of a held result over a scan that removed
    // the update has no "Ignore" either, and keeps "Check again".
    let kept = paneOffer(kept: true, listed: false, canIgnore: true, canCheck: true)
    let unlisted = paneOffer(kept: false, listed: false, canIgnore: true, canCheck: true)
    let offerRows: [(String, CheckState?, PaneOffer, PanelActions)] = [
        ("the kept update", .checking, kept,
         PanelActions(left: [.checking(turns: true)], main: .end(.copyPrompt))),
        ("the kept group with no running check shown", nil, kept,
         PanelActions(left: [.checking(turns: true)], main: .end(.copyPrompt))),
        ("a thing that is not listed", .done(.notFixed(count: 1), name: "Example", imagesLeft: nil), unlisted,
         PanelActions(left: [.checkAgain], main: .end(.copyPrompt))),
    ]
    for (name, check, offer, want) in offerRows {
        let got = panelActions(thing: app, check: check, offer: offer, end: .copyPrompt, reduceMotion: false)
        #expect(got == want, "\(name)")
    }
}

// What the pane may offer on an update and on the entries of its Docker
// group (`paneOffer`): "Ignore" only on a listed update that is not kept,
// "Check again" in the bar with a controller, and "Check again" on the
// entries only when the group is not the kept one.
@MainActor
@Test func thePaneOffersIgnoreAndCheckByOneRule() {
    let rows: [(String, Bool, Bool, PaneOffer)] = [
        ("a listed update", false, true, PaneOffer(kept: false, ignore: true, check: true, entryCheck: true)),
        ("a thing that is not listed", false, false, PaneOffer(kept: false, ignore: false, check: true, entryCheck: true)),
        ("the kept update", true, false, PaneOffer(kept: true, ignore: false, check: true, entryCheck: false)),
        ("the kept update that another tab lists", true, true,
         PaneOffer(kept: true, ignore: false, check: true, entryCheck: false)),
    ]
    for (name, kept, listed, want) in rows {
        #expect(paneOffer(kept: kept, listed: listed, canIgnore: true, canCheck: true) == want, "\(name)")
    }
    #expect(
        paneOffer(kept: false, listed: true, canIgnore: false, canCheck: false)
            == PaneOffer(kept: false, ignore: false, check: false, entryCheck: false), "no controllers")
}

// The bar of a gone result (R734, M13): "Show again" for an ignored update
// until the person pressed it, "Check again" for an update with no proof
// that the app kept, and "Next" for every result, also with no row left in
// the tab, because it is the only way out (R808; the model's row "Next on a
// gone result with no row left shows the empty tab").
@MainActor
@Test func theBarOfAGoneResultOffersItsWayOn() throws {
    let output = try decodeScanOutput(
        JSONSerialization.data(withJSONObject: [
            "schema": 4, "generated": "2027-01-15T09:00:00Z", "things": [[String: Any]](),
            "ignored": [
                ["id": "x", "place": "mac", "kind": "app", "name": "Example", "location": "/Applications/Example.app",
                 "when": "today", "ignored_at": "2027-01-15T08:00:00Z", "by_agent": false]
            ],
        ] as [String: Any]))
    let item = try #require(output.ignored.first)
    let fixed = GoneResult.fixed(name: "Example", count: nil, doneAt: nil, tab: .urgent)
    let rows: [(String, GoneResult, Bool, Bool, PanelActions)] = [
        ("a fixed update has Next", fixed, true, true, PanelActions(left: [], main: .next)),
        ("the fix of a check has Next", .checkFixed(name: "Example"), true, true,
         PanelActions(left: [], main: .next)),
        ("a check that found it gone has Next", .checkLeftList(name: "Example"), true, true,
         PanelActions(left: [], main: .next)),
        ("an ignored update offers Show again", .ignored(name: "Example", item: item, askedBack: false), true, true,
         PanelActions(left: [.showAgain], main: .next)),
        ("after Show again it offers it no more", .ignored(name: "Example", item: item, askedBack: true), true, true,
         PanelActions(left: [], main: .next)),
        ("no ignore controller gives no Show again", .ignored(name: "Example", item: item, askedBack: false), false,
         true, PanelActions(left: [], main: .next)),
        ("a kept update with no proof offers Check again", .noProof(name: "Example", checkable: true, check: nil),
         true, true, PanelActions(left: [.checkAgain], main: .next)),
        ("its running check turns the ring",
         .noProof(name: "Example", checkable: true, check: .checking), true, true,
         PanelActions(left: [.checking(turns: true)], main: .next)),
        ("no check controller gives no Check again", .noProof(name: "Example", checkable: true, check: nil), true,
         false, PanelActions(left: [], main: .next)),
        ("an update that the app never saw offers no check", .noProof(name: "This item", checkable: false, check: nil),
         true, true, PanelActions(left: [], main: .next)),
    ]
    for (name, result, canShowAgain, canCheck, want) in rows {
        let got = goneActions(result, canShowAgain: canShowAgain, canCheck: canCheck, reduceMotion: false)
        #expect(got == want, "\(name)")
    }
}

// A gone result shows only while the screen shows the results of a scan: an
// engine that needs an update empties the tabs, but no update left, and the
// first scan has no list yet (R734, M13).
@Test(arguments: [
    ("a list", Screen.State.things, true),
    ("all clear after the last fix", .allClear, true),
    ("an engine that needs an update", .needsUpdate, false),
    ("the first scan", .firstScan, false),
])
func aGoneResultShowsOnlyOverTheResultsOfAScan(name: String, state: Screen.State, want: Bool) {
    #expect(panelShowsGone(state) == want, "\(name)")
}

// The pane shows the check of its update (R674, R808): the held result by
// the ID of its snapshot; else, as the old detail view, the state of the
// thing while its check runs or when it is done and does not end the update;
// a done state that ends the update only when held; and the Docker group
// only the running check of its main entry, as the card.
@MainActor
@Test func thePaneShowsTheCheckOfItsUpdate() throws {
    let thing = try paneThing(["id": "new"])
    let group = try paneThing(["id": "docker", "kind": "docker", "name": "Docker images"])
    let entry = try paneThing(["id": "entry", "kind": "docker_entry"])
    let held = HeldCard(id: "new", snapshot: try paneThing(["id": "old"]), outcome: .notFixed(count: 1), tab: .urgent)
    let heldFixed = HeldCard(id: "new", snapshot: try paneThing(["id": "old"]), outcome: .fixed, tab: .urgent)
    let done = CheckState.done(.notFixed(count: 1), name: "Example", imagesLeft: nil)
    let couldNot = CheckState.done(.couldNotCheck(.busy), name: "Example", imagesLeft: nil)
    let fixed = CheckState.done(.fixed, name: "Example", imagesLeft: nil)
    let left = CheckState.done(.leftList, name: "Example", imagesLeft: nil)
    let checking = CheckState.checking
    let rows: [(String, Thing, Thing?, HeldCard?, [Thing.ID: CheckState], CheckState?)] = [
        ("no check shows nothing", thing, nil, nil, [:], nil),
        ("a running check shows", thing, nil, nil, ["new": checking], checking),
        ("not held and not fixed shows", thing, nil, nil, ["new": done], done),
        ("not held and could not check shows", thing, nil, nil, ["new": couldNot], couldNot),
        ("not held and fixed shows nothing", thing, nil, nil, ["new": fixed], nil),
        ("not held and left the list shows nothing", thing, nil, nil, ["new": left], nil),
        ("a held result shows by the ID of its snapshot", thing, nil, held, ["old": done, "new": checking], done),
        ("a held fixed result shows", thing, nil, heldFixed, ["old": fixed], fixed),
        ("a check of the Docker group shows by its main entry", group, entry, nil,
         ["entry": checking, "docker": done], checking),
        ("the Docker group not held shows nothing", group, entry, nil, ["entry": done, "docker": done], nil),
    ]
    for (name, shown, main, held, states, want) in rows {
        let got = panelShownCheck(thing: shown, groupMain: main, held: held) { states[$0] }
        #expect(got == want, "\(name)")
    }
}

// The result block at the top of the pane (Part B rows 19 to 22): the words
// of `CheckWords` for each result, the count of Docker images left, and the
// box of the flaws that stay open for "partly" and "not fixed": the updated
// box when `updateNote` gives one (an update, or flaws in doubt, calm), else
// the red box with the headline of the result. With no result, and while the
// check runs, it is the updated box of an updated thing.
@MainActor
@Test func eachCheckResultGivesItsBlock() throws {
    let plain = try boxThing(count: 7)
    let updated = try boxThing(count: 7, updated: true)
    let doubt = try boxThing(count: 3, doubtful: 1)
    let ids = (2..<7).map { "CVE-\($0)" }
    func line(_ kind: PaneResultLine.Kind, _ headline: String, _ lines: [String] = []) -> PaneResult {
        .line(PaneResultLine(kind: kind, headline: headline, lines: lines))
    }
    func done(_ outcome: CheckOutcome, left: Int? = nil) -> CheckState {
        .done(outcome, name: "Example Notes", imagesLeft: left)
    }
    let rows: [(String, CheckState?, Thing, PaneResult?)] = [
        ("no check and no update gives nothing", nil, plain, nil),
        ("fixed", done(.fixed), plain, line(.fixed, CheckWords.fixed("Example Notes"))),
        ("fixed with Docker images left", done(.fixed, left: 4), plain,
         line(.fixed, CheckWords.fixed("Example Notes"), [try #require(CheckWords.imagesLeft(4))])),
        ("fixed with no Docker image left", done(.fixed, left: 0), plain, line(.fixed, CheckWords.fixed("Example Notes"))),
        ("left the list", done(.leftList), plain, line(.leftList, CheckWords.leftList("Example Notes"))),
        ("could not check", done(.couldNotCheck(.busy)), plain,
         line(.couldNotCheck, CheckWords.couldNotCheck(.busy))),
        ("partly, sure, not updated: the red box", done(.partly(fixed: 2, of: 7, still: ids)), plain,
         .box(
            PaneUpdated(
                note: UpdateNote(title: nil, headline: CheckWords.partly(fixed: 2, of: 7, still: 5), sure: true),
                rows: ids.prefix(5).map { id in PaneFlawLine(flaw: plain.flawList.first { $0.id == id }!, tags: []) },
                more: nil))),
        ("not fixed, sure, not updated: the red box with the first 5", done(.notFixed(count: 7)), plain,
         .box(
            PaneUpdated(
                note: UpdateNote(title: nil, headline: CheckWords.notFixed(count: 7), sure: true),
                rows: plain.flawList.prefix(5).map { PaneFlawLine(flaw: $0, tags: []) }, more: 2))),
        ("not fixed with a flaw in doubt: the calm box", done(.notFixed(count: 3)), doubt,
         .box(
            PaneUpdated(
                note: UpdateNote(
                    title: nil, headline: CheckWords.stillOpen(fixed: 0, of: 3, still: 3, sure: false), sure: false),
                rows: doubt.flawList.map { PaneFlawLine(flaw: $0, tags: []) }, more: nil))),
        ("partly on an updated thing: the updated box", done(.partly(fixed: 2, of: 7, still: ids)), updated,
         .box(
            PaneUpdated(
                note: try #require(updateNote(updated, outcome: .partly(fixed: 2, of: 7, still: ids), now: paneNow)),
                rows: updated.flawList.suffix(5).map { PaneFlawLine(flaw: $0, tags: []) }, more: nil))),
    ]
    for (name, check, thing, want) in rows {
        #expect(paneResult(check: check, thing: thing, now: paneNow) == want, "\(name)")
    }
    // With no result, and while the check runs (R808: the bar says
    // "Checking…"), the updated box of the update: its note with a title,
    // sure, the first 5 flaws that stay open and 2 more.
    let first5 = (0..<5).map { "CVE-\($0)" }
    for (name, check) in [
        ("no check on an updated thing gives the updated box", nil as CheckState?),
        ("a running check keeps the updated box", .checking),
    ] {
        guard case .box(let box)? = paneResult(check: check, thing: updated, now: paneNow) else {
            Issue.record("\(name): no box")
            continue
        }
        #expect(box.note.title != nil, "\(name)")
        #expect(box.note.sure, "\(name)")
        #expect(box.rows.map(\.flaw.id) == first5, "\(name)")
        #expect(box.more == 2, "\(name)")
    }
}

// The parts of the pane that a result leaves (R808): every part with no
// result and while the check runs or the update still needs its fix; a
// fixed snapshot keeps only its flaws, under "Fixed N flaws", as the
// approved picture `shots/dark-fixed.png`; a result that left the list,
// with no proof, keeps none.
@Test(arguments: [
    ("no check", nil as CheckState?, PaneParts(fix: true, flawsHeading: flawsHeading(5))),
    ("checking", .checking, PaneParts(fix: true, flawsHeading: flawsHeading(5))),
    ("not fixed", .done(.notFixed(count: 5), name: "Example", imagesLeft: nil),
     PaneParts(fix: true, flawsHeading: flawsHeading(5))),
    ("could not check", .done(.couldNotCheck(.busy), name: "Example", imagesLeft: nil),
     PaneParts(fix: true, flawsHeading: flawsHeading(5))),
    ("fixed", .done(.fixed, name: "Example", imagesLeft: nil),
     PaneParts(fix: false, flawsHeading: flawsHeading(5, fixed: true))),
    ("left the list", .done(.leftList, name: "Example", imagesLeft: nil), PaneParts(fix: false, flawsHeading: nil)),
])
func eachResultLeavesItsPartsOfThePane(name: String, check: CheckState?, want: PaneParts) {
    #expect(paneParts(check: check, flaws: 5) == want, "\(name)")
}

// What the pane shows, in order (R808, R810): the notice of a bundle with no
// engine, the selected update, else the gone result of the tab when no row
// is selected over the results of a scan, or the update as it was shown
// while the check that took it off the list runs, else the calm block of an
// empty tab, else the block of the state with no list (M21: the first scan,
// an engine that needs an update, all clear), else nothing. A Docker group
// with no entry left to show says so in place of its pane or its gone
// result.
@MainActor
@Test func thePaneShowsTheSelectionThenTheGoneResultThenTheEmptyTab() throws {
    let thing = try paneThing(["id": "a"])
    /// shown names a `PaneShown`, which holds a `Thing` that is not
    /// `Equatable`.
    func shown(_ value: PaneShown) -> String {
        switch value {
        case .update(let thing): "update \(thing.id)"
        case .advisory(let advisory): "advisory \(advisory.key)"
        case .networkItem(let item): "network \(item.id)"
        case .networkEmpty: "network empty"
        case .networkSettings: "network settings"
        case .checking(let thing): "checking \(thing.id)"
        case .gone(let id): "gone \(id)"
        case .empty(let tab): "empty \(tab)"
        case .noDockerEntryLeft(let id, let gone): "no entry \(id)\(gone ? " gone" : "")"
        case .notice: "notice"
        case .firstScan: "first scan"
        case .needsUpdate: "needs update"
        case .allClear: "all clear"
        case .nothing: "nothing"
        case .status: "status"
        case .settings: "settings"
        }
    }
    let rows: [(String, Thing.ID?, Thing?, Thing.ID?, Screen.State, [Thing.ID], String)] = [
        ("a selection", "a", thing, nil, .things, ["a"], "update a"),
        ("a gone result against a selection", "a", thing, "g", .things, ["a"], "update a"),
        ("a gone result with no selection", nil, nil, "g", .things, ["a"], "gone g"),
        ("a gone result against an empty tab", nil, nil, "g", .things, [], "gone g"),
        ("a gone result over all clear", nil, nil, "g", .allClear, [], "gone g"),
        ("a gone result in a state that is not a list", nil, nil, "g", .needsUpdate, [], "needs update"),
        ("a gone result before the first scan", nil, nil, "g", .firstScan, [], "first scan"),
        ("an empty tab", nil, nil, nil, .things, [], "empty urgent"),
        ("a selection that no thing backs", "a", nil, "g", .things, [], "empty urgent"),
        ("all clear with nothing", nil, nil, nil, .allClear, [], "all clear"),
        ("a list with no selection yet", nil, nil, nil, .things, ["a"], "nothing"),
        // The Docker group "d" with no entry left to show (Part B row 25):
        // the output still lists it, so its pane says so in place of its
        // fix, or of its gone result once its row left.
        ("the selected group with no entry left", "d", thing, nil, .things, ["d"], "no entry d"),
        ("the gone group with no entry left", nil, nil, "d", .things, ["a"], "no entry d gone"),
        ("the gone group with no entry left in a state that is not a list", nil, nil, "d", .needsUpdate, [],
         "needs update"),
    ]
    for (name, selection, selected, gone, state, tabRows, want) in rows {
        let got = paneShown(
            tab: .urgent, selection: selection, thing: selected, gone: gone, state: state, rows: tabRows,
            noDockerEntry: { $0 == "d" })
        #expect(shown(got) == want, "\(name)")
    }
    // The notice of a bundle with no engine wins over every state, because
    // no scan can run (Part B row 1).
    let noticeRows: [(String, Thing.ID?, Thing?, Thing.ID?, Screen.State, [Thing.ID])] = [
        ("a notice before the first scan", nil, nil, nil, .firstScan, []),
        ("a notice over a selection", "a", thing, nil, .things, ["a"]),
        ("a notice over a gone result", nil, nil, "g", .things, ["a"]),
    ]
    for (name, selection, selected, gone, state, tabRows) in noticeRows {
        let got = paneShown(
            tab: .urgent, selection: selection, thing: selected, gone: gone, state: state, rows: tabRows,
            notice: true)
        #expect(shown(got) == "notice", "\(name)")
    }
    // The update as it was shown, while the "Check again" that took it off
    // the tab still runs (R810, the update stays until its check ends): over
    // the gone result, and also with none (the update moved to another tab
    // and the tab selects no row then), only over the results of a scan, and
    // never over a selection. The presenter gives the kept update of the
    // tab (`PanelModel.kept`).
    let kept = try paneThing(["id": "g"])
    let checkingRows: [(String, Thing.ID?, Thing?, Thing.ID?, Screen.State, String)] = [
        ("a gone result whose check runs", nil, nil, "g", .things, "checking g"),
        ("a gone result whose check runs over all clear", nil, nil, "g", .allClear, "checking g"),
        ("a gone result whose check runs in a state that is not a list", nil, nil, "g", .needsUpdate,
         "needs update"),
        ("an update that moved to another tab while its check runs", nil, nil, nil, .things, "checking g"),
        ("a selection while the check of the gone ID runs", "a", thing, "g", .things, "update a"),
    ]
    for (name, selection, selected, gone, state, want) in checkingRows {
        let got = paneShown(
            tab: .urgent, selection: selection, thing: selected, gone: gone, state: state, rows: ["a"],
            checking: kept)
        #expect(shown(got) == want, "\(name)")
    }
}

// A gone result says what today's gone view says (R734, Part B row 18), and
// a check of an update with no proof that ended adds its own result under
// it, with the update as it was shown.
@MainActor
@Test func eachGoneResultGivesItsBlocks() throws {
    let output = try decodeScanOutput(
        JSONSerialization.data(withJSONObject: [
            "schema": 4, "generated": "2027-01-15T09:00:00Z", "things": [[String: Any]](),
            "ignored": [
                ["id": "x", "place": "mac", "kind": "app", "name": "Example", "location": "/Applications/Example.app",
                 "when": "today", "ignored_at": "2027-01-15T08:00:00Z", "by_agent": false]
            ],
        ] as [String: Any]))
    let item = try #require(output.ignored.first)
    let shown = try boxThing(count: 3)
    // An updated update has a box with no result, so a running check that
    // added a block would show.
    let updatedShown = try boxThing(count: 3, updated: true)
    let doneAt = paneNow.addingTimeInterval(-20 * 60)
    func line(_ kind: PaneResultLine.Kind, _ headline: String, _ lines: [String] = []) -> PaneResult {
        .line(PaneResultLine(kind: kind, headline: headline, lines: lines))
    }
    let noProof = line(.noProof, CheckWords.notOnList("Example"), [CheckWords.noProof])
    let notFixed = CheckState.done(.notFixed(count: 3), name: "Example", imagesLeft: nil)
    let rows: [(String, GoneResult, Thing?, [PaneResult])] = [
        ("the fix of a check", .checkFixed(name: "Example"), nil, [line(.fixed, CheckWords.fixed("Example"))]),
        ("a check that found it gone", .checkLeftList(name: "Example"), nil,
         [line(.leftList, CheckWords.leftList("Example"))]),
        ("fixed by a scan, with the count and the time",
         .fixed(name: "Example", count: .flaws(3), doneAt: doneAt, tab: .urgent), nil,
         [line(.fixed, CheckWords.fixed("Example"),
               [try #require(CheckWords.fixedCount(.flaws(3), ago: checkedAgo(doneAt, now: paneNow)))])]),
        ("fixed by a dry scan with no count", .fixed(name: "Example", count: nil, doneAt: nil, tab: .urgent), nil,
         [line(.fixed, CheckWords.fixed("Example"))]),
        ("ignored", .ignored(name: "Example", item: item, askedBack: false), nil,
         [line(.ignored, CheckWords.ignored("Example"))]),
        ("ignored, after Show again", .ignored(name: "Example", item: item, askedBack: true), nil,
         [line(.ignored, CheckWords.ignored("Example"), [CheckWords.showsAgainAfterScan])]),
        ("no proof", .noProof(name: "Example", checkable: true, check: nil), shown, [noProof]),
        ("no proof while its check runs",
         .noProof(name: "Example", checkable: true, check: .checking), updatedShown, [noProof]),
        ("no proof with a check that ended not fixed", .noProof(name: "Example", checkable: true, check: notFixed),
         shown, [noProof, try #require(paneResult(check: notFixed, thing: shown, now: paneNow))]),
    ]
    for (name, result, kept, want) in rows {
        #expect(paneGone(result, shown: kept, now: paneNow) == want, "\(name)")
    }
}

// The small note of an Ignore (Part B row 12, R550): a done ignore offers
// Undo in two lines at most; a note with no Undo says that Flare did not do
// what the person asked, in the attack tone and with no line limit.
@Test(arguments: [
    ("a done ignore", IgnoreNote(text: "Example ignored", undo: "x"), "x" as Thing.ID?, false, 2 as Int?),
    ("a failed ignore", IgnoreNote(text: "Flare could not ignore Example. A reason.", undo: nil), nil, true, nil),
])
func theSmallNoteOffersUndoOrSaysWhatFailed(
    name: String, note: IgnoreNote, undo: Thing.ID?, failed: Bool, lineLimit: Int?
) {
    let look = smallNote(note)
    #expect(look.undo == undo, "\(name)")
    #expect(look.failed == failed, "\(name)")
    #expect(look.lineLimit == lineLimit, "\(name)")
}

// MARK: The Docker group (Task 6)

/// dockerFixture gives the Docker group of the fixture as the pane shows it,
/// with the group thing. `keep` keeps only the entries of those lists of
/// the group (`repos`, `containers`, `no_fix`, `unused`), so a row can make
/// a group with no command or with every count at 0; `dockerOff` is the
/// Docker off state of the fixture.
@MainActor
private func dockerFixture(
    keep: Set<String>? = nil, dockerOff: Bool = false, keepNotChecked: Bool = false, groupNotSure: Bool = false,
    mainNotSure: Bool = false
) throws -> (Thing, ShownDockerGroup) {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    var things = try #require(json["things"] as? [[String: Any]])
    var docker = try #require(things[0]["docker"] as? [String: Any])
    if let keep {
        for list in ["repos", "containers", "built", "no_fix", "other", "unused"] where !keep.contains(list) {
            docker[list] = [Any]()
        }
    }
    if dockerOff {
        docker["docker_off"] = true
        if !keepNotChecked {
            docker["not_checked"] = [Any]()
        }
    }
    if mainNotSure {
        // The main entry is the first entry of the engine's order.
        let main = try #require((docker["order"] as? [String])?.first)
        var containers = try #require(docker["containers"] as? [[String: Any]])
        let index = try #require(containers.firstIndex { ($0["id"] as? String) == main })
        containers[index]["not_sure"] = true
        docker["containers"] = containers
    }
    things[0]["not_sure"] = groupNotSure
    things[0]["docker"] = docker
    json["things"] = things
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let presenter = Presenter()
    presenter.apply(.output(output), now: output.generated.addingTimeInterval(120))
    return (try #require(presenter.thing("docker")), try #require(presenter.dockerGroup("docker")))
}

/// dockerEntry makes one Docker entry with `fields` over the base fields:
/// a pull with two commands, one of them in a folder.
private func dockerEntry(_ fields: [String: Any] = [:]) throws -> Thing {
    let base: [String: Any] = [
            "id": "docker|containers|example:1", "kind": "docker_entry", "name": "example:1", "location": "",
            "effort": ["code": "pull", "label": "Pull a new copy"],
            "action": [
                "type": "rebuild_image", "title": "Pull example:1 and start example-api again",
                "command": "docker pull 'example:1'", "steps": ["Start example-api again from the new image."],
            ],
            "flaw_list": [paneFlaw("CVE-2026-1000")],
            "docker_entry": [
                "entry": "containers",
                "commands": [
                    ["command": "docker pull 'example:1'"],
                    ["folder": "/Users/example/dev/web", "command": "docker compose -f 'compose.yaml' up -d"],
                ],
            ],
        ]
    return try paneThing(base.merging(fields) { _, new in new })
}

// The header of the Docker group's pane is its name and the summary line of
// the entries that show, because the engine titles the group with one entry;
// every other update has the title of `paneTitle` (thePaneTitleIsShort).
@MainActor
@Test func theDockerGroupPaneIsTitledByItsNameAndItsSummary() throws {
    let (thing, group) = try dockerFixture()
    let (noCounts, noCountsGroup) = try dockerFixture(keep: ["no_fix"])
    let app = try paneThing([:])
    let rows: [(String, Thing, ShownDockerGroup?, PaneHeaderWords)] = [
        ("an app keeps the words of its row and its subtitle", app, nil,
         PaneHeaderWords(title: "Update Example to 2.0", subtitle: "Example · /Applications/Example.app")),
        ("the group is its name with its count, and its summary line", thing, group,
         PaneHeaderWords(
            title: "Docker images", count: "· 6",
            subtitle: "1 Dockerfile in 1 repo · 1 running container · 1 stopped container · 2 unused images")),
        ("the group with every count at 0 has no subtitle", noCounts, noCountsGroup,
         PaneHeaderWords(title: "Docker images", count: "· 1", subtitle: nil)),
        ("the group with no entry left to show has no subtitle", thing, nil,
         PaneHeaderWords(title: "Docker images", subtitle: nil)),
    ]
    #expect(group.entries.count == 6)
    for (name, thing, group, want) in rows {
        #expect(paneHeaderWords(thing, group: group) == want, "\(name)")
    }
}

// The title of the pane is short, and the header never says the name twice:
// an advisory to read is titled by the name with the place alone under it
// (none with no place), every other update by its action with the name and
// the place under it, a repo by its name, and a Docker entry, outside the
// rule, has the name in front when its title does not hold it (the pane of
// a held main entry, `rowTitle`). The fix of the pane gives the main block a title
// exactly when the header does not show the title of the action, because
// both read `paneTitle`.
@Test func thePaneTitleIsShortAndNeverSaysTheNameTwice() throws {
    let rows: [(String, [String: Any], PaneHeaderWords)] = [
        ("an app with an advisory to read", RealShape.advisoryApp.fields,
         PaneHeaderWords(title: "Example Browser", subtitle: "/Applications/Example Browser.app")),
        ("the Homebrew group with no place", RealShape.advisoryHomebrew.fields,
         PaneHeaderWords(title: "Homebrew", subtitle: nil)),
        ("a runtime whose title lacks its name", RealShape.runtimeLead.fields,
         PaneHeaderWords(
            title: "Update the Command Line Tools",
            subtitle: "python 3.9 · /Library/Developer/CommandLineTools/usr/bin/python3")),
        ("a Go toolchain", RealShape.runtimeLongCommand.fields,
         PaneHeaderWords(
            title: "Remove the old Go toolchain 1.26.10", subtitle: "Go toolchain 1.26 · \(RealShape.toolchainFolder)")),
        ("a runtime with no steps", RealShape.runtimeNoSteps.fields,
         PaneHeaderWords(title: "Update stdlib to 1.27.4", subtitle: "go 1.27 · /opt/homebrew/Cellar/go/1.27.2/bin/go")),
        ("an app whose title holds its name", [String: Any](),
         PaneHeaderWords(title: "Update Example to 2.0", subtitle: "Example · /Applications/Example.app")),
        ("an advisory to read of a thing with no name and no place", [
            "kind": "app", "name": "", "location": "",
            "action": ["type": "check_advisory", "title": "Read the advisory"],
        ], PaneHeaderWords(title: "Read the advisory", subtitle: nil)),
        ("a repo is its name", [
            "kind": "repo", "name": "web", "place": "code", "location": "/Users/example/dev/web",
            "action": ["type": "check_advisory", "title": "No upgrade target for example-lib in the data: check the advisory"],
        ], PaneHeaderWords(title: "web", subtitle: "/Users/example/dev/web")),
        ("a Docker entry keeps its name in front", [
            "kind": "docker_entry", "name": "worker:1", "place": "code", "location": "/Users/example/dev/app",
            "action": ["type": "rebuild_image", "title": "Pull the image again"],
        ], PaneHeaderWords(title: "worker:1 Pull the image again", subtitle: "worker:1 · /Users/example/dev/app")),
    ]
    for (name, fields, want) in rows {
        let thing = try paneThing(fields)
        let words = paneHeaderWords(thing, group: nil)
        #expect(words == want, "\(name)")
        #expect(
            (paneFix(thing).main.title == nil) == words.title.hasSuffix(thing.action.title),
            "\(name): the fix and the header disagree on the title of the action")
    }
}

/// OtherFixesWant is what a row of the other fixes test expects: the rows
/// open at first, whether "Flare never runs a command." shows then, the rows
/// open after a click on each row of `clicks` in turn, and the line then;
/// and, when a later scan gives the fields `next`, the rows open on its fix
/// with the same folds.
private struct OtherFixesWant {
    var first: Set<Int> = []
    var firstRuns = false
    var clicks: [Int] = []
    var after: Set<Int> = []
    var afterRuns = false
    var next: [String: Any]? = nil
    var nextOpen: Set<Int> = []
}

/// homebrewWith gives shape B of real data (`RealShape.advisoryHomebrew`)
/// with `others` after its main action, as a later scan can give it.
private func homebrewWith(_ others: [[String: Any]]) -> [String: Any] {
    var fields = RealShape.advisoryHomebrew.fields
    fields["actions"] = [fields["action"] as Any] + others.map { $0 as Any }
    return fields
}

// The rows of "Other fixes" (the pane shows at most one command box of a fix
// before a press): none is open at first, except the first other fix with a
// command when the main fix has none; a click opens a row and a second click
// closes it; a row with nothing under its title never opens; the line
// "Flare never runs a command." shows only while a command box shows. A
// choice counts only for the other fixes that it was made for: when a scan
// changes them, also to as many other fixes, the rows open at first of the
// new list show, so an old index never opens a row of another list.
@Test func theOtherFixesAreRowsThatOpenInPlace() throws {
    let rows: [(String, [String: Any], OtherFixesWant)] = [
        ("the main fix has a command: no row is open", [
            "action": ["type": "brew_upgrade", "title": "Upgrade Homebrew packages", "command": "brew upgrade node"],
            "actions": [
                ["type": "brew_upgrade", "title": "Upgrade Homebrew packages", "command": "brew upgrade node"],
                ["type": "brew_upgrade", "title": "Upgrade node to 20.12.2", "command": "brew upgrade node"],
            ],
        ], OtherFixesWant(firstRuns: true, clicks: [0], after: [0], afterRuns: true)),
        ("an advisory to read opens the first other fix with a command", RealShape.advisoryHomebrew.fields,
         OtherFixesWant(first: [0], firstRuns: true, clicks: [1], after: [0, 1], afterRuns: true)),
        ("a click on the open row closes it, and the line goes with its command", RealShape.advisoryHomebrew.fields,
         OtherFixesWant(first: [0], firstRuns: true, clicks: [0], after: [], afterRuns: false)),
        ("the first other fix with steps only is passed over", [
            "action": ["type": "check_advisory", "title": "Read the advisory", "steps": ["Read it."]],
            "actions": [
                ["type": "check_advisory", "title": "Read the advisory", "steps": ["Read it."]],
                ["type": "update_app", "title": "Update Example to 3.0", "steps": ["Install 3.0."]],
                ["type": "brew_upgrade", "title": "Upgrade Example", "command": "brew upgrade example"],
            ],
        ], OtherFixesWant(first: [1], firstRuns: true, clicks: [0], after: [0, 1], afterRuns: true)),
        ("other fixes with steps only open none, and their line never shows", [
            "action": ["type": "update_app", "title": "Update Example to 2.0", "steps": ["Install 2.0."]],
            "actions": [
                ["type": "update_app", "title": "Update Example to 2.0", "steps": ["Install 2.0."]],
                ["type": "update_app", "title": "Update Example to 3.0", "steps": ["Install 3.0."]],
            ],
        ], OtherFixesWant(clicks: [0], after: [0])),
        ("a row with nothing under its title never opens", [
            "action": ["type": "update_app", "title": "Update Example to 2.0", "steps": ["Install 2.0."]],
            "actions": [
                ["type": "update_app", "title": "Update Example to 2.0", "steps": ["Install 2.0."]],
                ["type": "update_app", "title": "Update Example to 3.0"],
            ],
        ], OtherFixesWant(clicks: [0], after: [])),
        ("a scan that changes the other fixes to as many gives the rows open at first of the new list",
         RealShape.advisoryHomebrew.fields,
         OtherFixesWant(
            first: [0], firstRuns: true, clicks: [1], after: [0, 1], afterRuns: true,
            next: homebrewWith([
                ["type": "update_app", "title": "Update example-c to 1.2", "steps": ["Install example-c 1.2."]],
                ["type": "brew_upgrade", "title": "Update example-d to 4.0", "command": "brew upgrade example-d"],
            ]), nextOpen: [1])),
        ("a scan that changes the count of the other fixes gives the rows open at first of the new list",
         RealShape.advisoryHomebrew.fields,
         OtherFixesWant(
            first: [0], firstRuns: true, clicks: [1], after: [0, 1], afterRuns: true,
            next: homebrewWith([
                ["type": "update_app", "title": "Update example-c to 1.2", "steps": ["Install example-c 1.2."]],
                ["type": "brew_upgrade", "title": "Update example-d to 4.0", "command": "brew upgrade example-d"],
                ["type": "brew_upgrade", "title": "Update example-e to 2.1", "command": "brew upgrade example-e"],
            ]), nextOpen: [1])),
        ("a scan that keeps the other fixes keeps the choice", RealShape.advisoryHomebrew.fields,
         OtherFixesWant(
            first: [0], firstRuns: true, clicks: [0], after: [], afterRuns: false,
            next: RealShape.advisoryHomebrew.fields, nextOpen: [])),
    ]
    for (name, fields, want) in rows {
        let fix = paneFix(try paneThing(fields))
        var folds = OtherFixFolds()
        #expect(folds.open(fix) == want.first, "\(name)")
        #expect(fix.neverRuns(open: folds.open(fix)) == want.firstRuns, "\(name)")
        for index in want.clicks { folds.toggle(index, in: fix) }
        #expect(folds.open(fix) == want.after, "\(name)")
        #expect(fix.neverRuns(open: folds.open(fix)) == want.afterRuns, "\(name)")
        if let next = want.next {
            #expect(folds.open(paneFix(try paneThing(next))) == want.nextOpen, "\(name): after the scan")
        }
    }
}

// The reason box of the group says the reason of its main entry, as its row
// does (R571); every other update says its own.
@MainActor
@Test func theReasonOfTheGroupIsTheReasonOfItsMainEntry() throws {
    let (thing, group) = try dockerFixture()
    let app = try paneThing([:])
    let rows: [(String, Thing, ShownDockerGroup?, Thing.ID)] = [
        ("the group gives its main entry", thing, group, group.main.id),
        ("the group with no entry left gives itself", thing, nil, "docker"),
        ("an app gives itself", app, nil, app.id),
    ]
    for (name, thing, group, want) in rows {
        #expect(paneReasonThing(thing, group: group).id == want, "\(name)")
    }
}

// The body of the group's pane is its sections (no "How to fix" and no flaws
// section of its own), closed by "Flare never runs a command." only when an
// entry or a FROM line that Flare cannot check has a command (R807).
@MainActor
@Test func theDockerGroupShowsItsSectionsWithTheLineOnlyWhenACommandShows() throws {
    let (thing, group) = try dockerFixture()
    let (_, noFixOnly) = try dockerFixture(keep: ["no_fix"])
    let (_, noFixOff) = try dockerFixture(keep: ["no_fix"], dockerOff: true)
    let (_, linesOff) = try dockerFixture(keep: ["no_fix"], dockerOff: true, keepNotChecked: true)
    let rows: [(String, ShownDockerGroup?, PaneBody)] = [
        ("entries with commands", group, .docker(neverRuns: true)),
        ("entries with no command and the pull command of a FROM line", noFixOnly, .docker(neverRuns: true)),
        ("entries with no command and Docker off", noFixOff, .docker(neverRuns: false)),
        // With Docker off the pane says "Docker is not running" in place of
        // the FROM lines (R565), so a pull command of one does not show.
        ("FROM lines with a command while Docker is off", linesOff, .docker(neverRuns: false)),
    ]
    for (name, group, want) in rows {
        let body = paneBody(thing, group: group)
        #expect(body == want, "\(name)")
        #expect(!body.showsFlaws, "\(name)")
    }
    #expect(paneBody(try paneThing([:])).showsFlaws, "an app shows its flaws")
}

// An open entry shows its commands first with their folders, then the steps
// of the old group view: the plain step of an advisory to read, and no step
// that names a flaw. An entry of an older engine with no commands shows the
// command of its action, because the pane has no "Details" (O1).
@Test func anOpenEntryShowsItsCommandsThenItsSteps() throws {
    let rows: [(String, Thing, PaneFixBlock)] = [
        ("an entry with commands", try dockerEntry(),
         PaneFixBlock(
            title: nil, steps: ["Start example-api again from the new image."],
            commands: [
                PaneCommand(folder: "", command: "docker pull 'example:1'", copy: "docker pull 'example:1'"),
                PaneCommand(
                    folder: "/Users/example/dev/web", command: "docker compose -f 'compose.yaml' up -d",
                    copy: "cd '/Users/example/dev/web' && docker compose -f 'compose.yaml' up -d"),
            ], commandsFirst: true)),
        ("an advisory to read", try dockerEntry([
            "action": ["type": "check_advisory", "title": "Check example:1", "steps": ["Read CVE-2026-1000."]],
            "docker_entry": ["entry": "containers", "commands": [Any]()],
         ]),
         PaneFixBlock(title: nil, steps: [dockerAdvisoryStep], commands: [], commandsFirst: false)),
        ("a step that names a flaw", try dockerEntry([
            "action": [
                "type": "rebuild_image", "title": "Pull example:1",
                "steps": ["See CVE-2026-1000.", "Start example-api again."],
            ],
            "docker_entry": ["entry": "containers", "commands": [Any]()],
         ]),
         PaneFixBlock(title: nil, steps: ["Start example-api again."], commands: [], commandsFirst: false)),
        ("an entry of an older engine", try dockerEntry([
            "docker_entry": ["entry": "containers", "commands": [Any]()],
         ]),
         PaneFixBlock(
            title: nil, steps: ["Start example-api again from the new image."],
            commands: [PaneCommand(folder: "", command: "docker pull 'example:1'", copy: "docker pull 'example:1'")],
            commandsFirst: false)),
    ]
    for (name, entry, want) in rows {
        #expect(dockerEntryFix(entry) == want, "\(name)")
    }
}

// Under an open entry only a check that ended shows its result: while it
// runs the button says so, and with no check the entry shows no box. The
// rows with no ended check use an entry that names an update, whose pane
// would show the box of the flaws that stay open: an entry shows only the
// result of its own check.
@Test func anEntryShowsOnlyTheResultOfACheckThatEnded() throws {
    let entry = try dockerEntry()
    let updated = try dockerEntry(["version": "2.0", "updated_from": "1.9", "updated_at": "2027-01-15T07:00:00Z"])
    #expect(paneResult(check: nil, thing: updated, now: paneNow) != nil)
    #expect(paneResult(check: .checking, thing: updated, now: paneNow) != nil)
    let flaw = try #require(entry.flawList.first)
    let rows: [(String, Thing, CheckState?, PaneResult?)] = [
        ("no check", updated, nil, nil),
        ("a check that runs", updated, .checking, nil),
        ("not fixed", entry, .done(.notFixed(count: 1), name: "example:1", imagesLeft: nil),
         .box(PaneUpdated(
            note: UpdateNote(title: nil, headline: "The flaw is not fixed yet.", sure: true),
            rows: [PaneFlawLine(flaw: flaw, tags: flawTags(flaw))], more: nil))),
        ("could not check", entry, .done(.couldNotCheck(.dockerOff), name: "example:1", imagesLeft: nil),
         .line(PaneResultLine(
            kind: .couldNotCheck,
            headline: "Flare could not check this: Docker is not running. Start Docker, then check again.",
            lines: []))),
    ]
    for (name, thing, state, want) in rows {
        #expect(dockerEntryResult(state, entry: thing, now: paneNow) == want, "\(name)")
    }
}

// The pane of the group shows, at its top, the result of the last check of an
// entry whose entry left the group (R697): its row and the result under it
// are gone. An entry that is still there shows its result under it.
@MainActor
@Test func theResultOfAnEntryThatLeftShowsAtTheTopOfTheGroup() throws {
    let (thing, group) = try dockerFixture()
    let gone = try dockerEntry(["id": "docker|containers|gone:1", "name": "gone:1"])
    let listed = group.entries[0]
    let fixed = CheckState.done(.fixed, name: "gone:1", imagesLeft: nil)
    let notFixed = CheckState.done(.notFixed(count: 1), name: listed.name, imagesLeft: nil)
    let groupCheck = CheckState.done(.couldNotCheck(.dockerOff), name: "Docker images", imagesLeft: nil)
    let rows: [(String, CheckState?, Thing?, CheckState?, PaneResult?)] = [
        ("an entry that left, fixed", nil, gone, fixed,
         .line(PaneResultLine(kind: .fixed, headline: "Fixed. gone:1 has no known flaws now.", lines: []))),
        ("an entry that left the list", nil, gone, .done(.leftList, name: "gone:1", imagesLeft: nil),
         .line(PaneResultLine(kind: .leftList, headline: "gone:1 is no longer on the list.", lines: []))),
        ("an entry that left while its check runs", nil, gone, .checking, nil),
        ("an entry that is still there", nil, listed, notFixed, nil),
        ("no check of an entry", nil, nil, nil, nil),
        // The result of the pane's own check (the bar's "Check again")
        // comes first, also when an entry that left has a result.
        ("the result of the pane's own thing wins", groupCheck, gone, fixed,
         .line(PaneResultLine(
            kind: .couldNotCheck,
            headline: "Flare could not check this: Docker is not running. Start Docker, then check again.",
            lines: []))),
    ]
    for (name, check, checked, state, want) in rows {
        let got = paneTopResult(
            check: check, thing: thing, group: group, docker: DockerViewState(checked: checked),
            state: { $0 == checked?.id ? state : nil }, now: paneNow)
        #expect(got == want, "\(name)")
    }
}

// The pull command of a FROM line that Flare cannot check copies as it is,
// and a command with a control character has no Copy (R291).
@Test(arguments: [
    ("a plain command", "docker pull 'example/base:1.2'", "docker pull 'example/base:1.2'" as String?),
    ("a command with a control character", "docker pull 'example/base:1.2'\u{1B}[201~", nil),
    ("no command", "", nil),
])
func aNotCheckedLineCopiesItsPullCommand(name: String, command: String, want: String?) throws {
    let from = try JSONDecoder().decode(
        DockerFrom.self,
        from: JSONSerialization.data(withJSONObject: [
            "dockerfile": "/Users/example/dev/web/Dockerfile", "ref": "example/base:1.2",
            "repo": "/Users/example/dev/web", "command": command,
        ]))
    #expect(notCheckedCopyText(from) == want, "\(name)")
}

// The headings of a repo name it, else its path (R697).
@Test(arguments: [
    ("a repo with a name", "web", "Dockerfiles · web", "Built on this Mac · web"),
    ("a repo with no name", "", "Dockerfiles · /Users/example/dev/web", "Built on this Mac · /Users/example/dev/web"),
])
func theHeadingsOfARepoNameIt(name: String, repoName: String, dockerfiles: String, built: String) {
    let repo = DockerRepo(name: repoName, location: "/Users/example/dev/web", lines: [], built: [])
    #expect(dockerRepoTitles(repo) == DockerRepoTitles(dockerfiles: dockerfiles, built: built), "\(name)")
}

// A group with no entry left to show has "Next" once its row left, its one
// way on (R808), and no bar while its row is still the selection.
@Test(arguments: [
    ("the row left", true, PanelActions(left: [], main: .next)),
    ("the row is still selected", false, PanelActions(left: [], main: nil)),
])
func aGroupWithNoEntryLeftHasNextOnceItsRowLeft(name: String, gone: Bool, want: PanelActions) {
    #expect(noDockerEntryActions(gone: gone) == want, "\(name)")
}

// An open entry that is not the main entry says its reason above its fix:
// the sentence, the detail and the place that Flare did not check, which is
// never left without a word (doubt-means-not-sure). The main entry says
// nothing there, because the reason box at the top already says it.
@MainActor
@Test func anOpenEntryThatIsNotTheMainEntrySaysItsReason() throws {
    let (_, group) = try dockerFixture()
    let texts = [
        "critical": "A flaw here has the highest severity.", "docker_not_running": "Docker was not running.",
        "may_be_behind": "The image may be behind its tag.",
    ]
    let sentence = { (code: String) in texts[code] }
    let other = try dockerEntry([
        "id": "docker|compose|other:1", "reason": ["code": "critical", "label": "Critical flaw"],
        "detail": "Used by the service api.", "not_checked": "docker_not_running",
    ])
    let plain = try dockerEntry([
        "id": "docker|compose|plain:1", "reason": ["code": "critical", "label": "Critical flaw"],
    ])
    let doubt = try dockerEntry([
        "id": "docker|compose|doubt:1", "reason": ["code": "may_be_behind", "label": "May be behind"],
        "not_sure": true,
    ])
    let rows: [(String, Thing, PaneReason?)] = [
        ("the main entry gives nothing", group.main, nil),
        ("another entry with a detail and a place not checked", other,
         PaneReason(
            label: "Critical flaw", sentence: "A flaw here has the highest severity.",
            detail: "Used by the service api.", notChecked: PaneNotChecked(sentence: "Docker was not running."),
            effort: "Pull a new copy")),
        ("another entry with neither gives only its sentence", plain,
         PaneReason(
            label: "Critical flaw", sentence: "A flaw here has the highest severity.", detail: nil, notChecked: nil,
            effort: "Pull a new copy")),
        ("an entry in doubt gives the sentence of its code", doubt,
         PaneReason(
            label: "May be behind", sentence: "The image may be behind its tag.", detail: nil, notChecked: nil,
            effort: "Pull a new copy")),
    ]
    for (name, entry, want) in rows {
        #expect(dockerEntryReason(entry, group: group, sentence: sentence) == want, "\(name)")
    }
}

// A click on the row of an entry opens it and closes the open one; a click
// on the open entry closes it, so no entry is open (R697).
@Test(arguments: [
    ("a closed entry opens", "docker|a" as String?, "docker|b", "entry docker|b"),
    ("no entry open, an entry opens", nil, "docker|b", "entry docker|b"),
    ("the open entry closes", "docker|b", "docker|b", "none"),
])
func aClickOnAnEntryOpensItOrClosesIt(name: String, open: String?, entry: String, want: String) {
    // `DockerViewState.Open` is not `Sendable`, so a row names it in words.
    let got: String
    switch dockerEntryToggle(open: open, entry: entry) {
    case .main: got = "main"
    case .entry(let id): got = "entry \(id)"
    case .none: got = "none"
    }
    #expect(got == want, "\(name)")
}

// The reason word on the second line of an entry has the color of its tone
// only for a threat (O7); a calm word, also one in doubt, is `t2`.
@Test func theReasonWordOfAnEntryHasTheColorOfAThreatOnly() throws {
    let rows: [(String, [String: Any], ReasonWordInk)] = [
        ("used in real attacks", ["reason": ["code": "exploited", "label": "Used in real attacks"]], .tone(.attack)),
        ("a critical flaw", ["reason": ["code": "critical", "label": "Critical flaw"]], .tone(.critical)),
        ("an unused image", ["reason": ["code": "unused", "label": "Unused"]], .t2),
        ("a critical flaw in doubt", ["reason": ["code": "critical", "label": "Critical flaw"], "not_sure": true], .t2),
    ]
    for (name, fields, want) in rows {
        #expect(dockerReasonWordInk(try dockerEntry(fields)) == want, "\(name)")
    }
}

// The pane reads the state of the check of each entry by its ID. Two entries
// with one ID keep the first state and do not stop the app.
@Test func twoEntriesWithOneIDKeepOneCheckState() throws {
    let entry = try dockerEntry()
    let state = CheckState.checking
    let rows: [(String, [Thing], [Thing.ID: CheckState])] = [
        ("one entry with a check", [entry], [entry.id: state]),
        ("two entries with one ID", [entry, entry], [entry.id: state]),
        ("an entry with no check", [try dockerEntry(["id": "docker|compose|other:1"])], [:]),
    ]
    for (name, entries, want) in rows {
        #expect(dockerCheckStates(entries) { $0 == entry.id ? state : nil } == want, "\(name)")
    }
}

// The tile of the pane header has the dashed outline of doubt when the thing
// of the reason box is in doubt: for the Docker group its shown main entry,
// not the group thing, so the tile and the reason box agree.
@MainActor
@Test func theTileOfTheHeaderIsInDoubtWithTheReasonBox() throws {
    let (plain, plainGroup) = try dockerFixture()
    let (mainDoubt, mainDoubtGroup) = try dockerFixture(mainNotSure: true)
    let (groupDoubt, groupDoubtGroup) = try dockerFixture(groupNotSure: true)
    let rows: [(String, Thing, ShownDockerGroup?, Bool)] = [
        ("no doubt", plain, plainGroup, false),
        ("the shown main entry is in doubt and the group thing is not", mainDoubt, mainDoubtGroup, true),
        ("the group thing is in doubt and the shown main entry is not", groupDoubt, groupDoubtGroup, false),
        ("the group with no entry left reads the group thing", groupDoubt, nil, true),
        ("an app in doubt", try paneThing(["not_sure": true]), nil, true),
    ]
    #expect(groupDoubt.notSure && !mainDoubt.notSure && mainDoubtGroup.main.notSure)
    for (name, thing, group, want) in rows {
        #expect(paneTileInDoubt(thing, group: group) == want, "\(name)")
    }
}

// The tab that the panel shows: the tab of a held result, else the tab of a
// running check that the person started in the shown tab and did not leave,
// else the shown tab of the presenter (`panelTab`).
@MainActor
@Test func thePanelShowsTheTabOfAHeldResultThenOfARunningCheck() throws {
    let held = HeldCard(id: "c", snapshot: try paneThing(["id": "c"]), outcome: .fixed, tab: .low)
    let rows: [(String, HeldCard?, UrgencyTab?, UrgencyTab)] = [
        ("a held result keeps the tab of its press", held, .urgent, .low),
        ("a running check keeps the tab of its press", nil, .urgent, .urgent),
        ("else the shown tab", nil, nil, .high),
    ]
    for (name, held, kept, want) in rows {
        #expect(panelTab(held: held, shown: .high, kept: kept) == want, "\(name)")
    }
}

// MARK: The status view (plan Task 11)

// The bar of the status view: "Copy the technical details" always; "Scan
// Now" as the main button only when a scan can help; "Scanning…" with the
// ring while a scan runs, also when no scan could help, as the button of
// the Health tab did, still with Reduce motion; and no scan
// button with a notice, where no scan can run.
@Test(arguments: [
    ("a scan can help", true, false, false, false, PanelMainButton?.some(.scanNow)),
    ("no scan can help", false, false, false, false, nil),
    ("a scan runs", true, true, false, false, .scanning(turns: true)),
    ("a scan runs where no scan could help", false, true, false, false, .scanning(turns: true)),
    ("a scan runs with Reduce motion", true, true, false, true, .scanning(turns: false)),
    ("a notice", true, false, true, false, nil),
] as [(String, Bool, Bool, Bool, Bool, PanelMainButton?)])
func theBarOfTheStatusViewOffersScanNowOnlyWhenItCanHelp(
    row: String, offers: Bool, scanning: Bool, notice: Bool, reduceMotion: Bool, main: PanelMainButton?
) {
    let bar = statusBar(offers: offers, scanning: scanning, notice: notice, reduceMotion: reduceMotion)
    #expect(bar.left == [.copyDetails], "\(row)")
    #expect(bar.main == main, "\(row)")
}

/// statusSight gives what the panel shows in the state `row`, with the
/// status view closed and open: a list of a and b in the Urgent tab with b
/// selected by the person, and the states made from it.
@MainActor
private func statusSight(_ row: String) throws -> (closed: PanelSight, open: PanelSight) {
    let presenter: Presenter
    let model: PanelModel
    if row == "the first scan" {
        presenter = Presenter()
        model = PanelModel()
    } else {
        let walk = try PanelWalk(walkList(urgent: ["a", "b"], high: ["h1"]), select: "b")
        presenter = walk.presenter
        model = walk.model
    }
    switch row {
    case "a gone result":
        presenter.apply(.output(try walkOutput(walkList(urgent: ["a"], high: ["h1"]), minute: 44)), now: walkStart)
        model.settle(rows: panelOutputRows(presenter))
    case "all clear":
        presenter.apply(.output(try walkOutput([], minute: 44)), now: walkStart)
    case "an engine that needs an update":
        presenter.apply(.needsUpdate(schema: 9), now: walkStart)
    default:
        break
    }
    let notice = row == "a notice"
    let closed = presenter.panelSight(model: model, held: nil, notice: notice)
    model.openStatus(at: .top)
    return (closed, presenter.panelSight(model: model, held: nil, notice: notice))
}

// The status view covers the pane in every state of the screen (a list, a
// gone result, all clear, the first scan, an engine that needs an update,
// a notice), before every other pane, and it is a look: the list marks no
// row and the line looks pressed, the rows of up and down and the place
// they step from stay those of the pane under it, its bar acts on no row,
// and the list column does not change.
@MainActor
@Test(arguments: [
    "a list", "a gone result", "all clear", "the first scan", "an engine that needs an update", "a notice",
])
func theStatusViewCoversThePaneInEveryState(row: String) throws {
    let (closed, open) = try statusSight(row)
    guard case .status = open.pane.shown else {
        Issue.record("\(row): the pane does not show the status view")
        return
    }
    #expect(open.statusShows && !closed.statusShows, "\(row)")
    #expect(open.selection == nil, "\(row)")
    #expect(open.pane.row == nil, "\(row)")
    #expect(open.stepFrom == closed.selection, "\(row)")
    #expect(open.keyRows == closed.keyRows, "\(row)")
    #expect(open.gone == closed.gone, "\(row)")
    #expect(open.list == closed.list, "\(row)")
    #expect(open.rows == closed.rows, "\(row)")
    #expect(open.tab == closed.tab, "\(row)")
    #expect(open.keys.statusShows && !closed.keys.statusShows, "\(row)")
    // The place that up and down step from is the person's row, or the
    // place of the gone result of b.
    if row == "a list" { #expect(open.stepFrom == "b") }
    if row == "a gone result" { #expect(open.gone == 1) }
}

// MARK: Settings in the pane (R838)

/// settingsSight gives what the panel shows in the state `row`, with
/// Settings closed and open: a list of a and b in the Urgent tab with b
/// selected by the person, and the states made from it.
@MainActor
private func settingsSight(_ row: String) throws -> (closed: PanelSight, open: PanelSight, presenter: Presenter) {
    let presenter: Presenter
    let model: PanelModel
    if row == "the first scan" {
        presenter = Presenter()
        model = PanelModel()
    } else {
        let walk = try PanelWalk(walkList(urgent: ["a", "b"], high: ["h1"]), select: "b")
        presenter = walk.presenter
        model = walk.model
    }
    let without = try walkOutput(walkList(urgent: ["a"], high: ["h1"]), minute: 44)
    switch row {
    case "a gone result":
        presenter.apply(.output(without), now: walkStart)
        model.settle(rows: panelOutputRows(presenter))
    case "a kept check":
        // A check of b that still runs while the output no longer lists b:
        // the pane keeps b with "Checking…" (R810).
        model.checkStarted(tab: .urgent, row: "b", checked: "b", keepsTab: true)
        presenter.apply(.output(without), now: walkStart)
        model.settle(rows: panelOutputRows(presenter))
    case "the preview of the search":
        model.openSearch()
        typeSearch("Example a", model: model, presenter: presenter)
    case "all clear":
        presenter.apply(.output(try walkOutput([], minute: 44)), now: walkStart)
    case "an engine that needs an update":
        presenter.apply(.needsUpdate(schema: 9), now: walkStart)
    default:
        break
    }
    let notice = row == "a notice"
    let closed = presenter.panelSight(model: model, held: nil, notice: notice)
    model.openSettings(tab: nil)
    return (closed, presenter.panelSight(model: model, held: nil, notice: notice), presenter)
}

// Settings covers the pane in every state of the screen (R838, point 1): a
// list, a gone result, the update that a running check keeps, the preview of
// the search (which the open closes), all clear, the first scan, an engine
// that needs an update and a notice. It is a look: the list marks no row,
// the status view does not show, the rows of up and down and the place they
// step from stay those of the pane under it, its bar acts on no row, and the
// bar is "Done" alone, also while a scan runs and with a notice.
@MainActor
@Test(arguments: [
    "a list", "a gone result", "a kept check", "the preview of the search", "all clear", "the first scan",
    "an engine that needs an update", "a notice",
])
func settingsCoversThePaneInEveryState(row: String) throws {
    let (closed, open, presenter) = try settingsSight(row)
    guard case .settings = open.pane.shown else {
        Issue.record("\(row): the pane does not show Settings")
        return
    }
    #expect(open.settingsShows && !closed.settingsShows, "\(row)")
    #expect(open.keys.settingsShows && !closed.keys.settingsShows, "\(row)")
    #expect(!open.statusShows && !open.keys.statusShows, "\(row)")
    #expect(open.selection == nil, "\(row)")
    #expect(open.pane.row == nil, "\(row)")
    #expect(open.tab == closed.tab, "\(row)")
    if row == "the preview of the search" {
        #expect(closed.searchShows && closed.pane.preview?.id == "a")
        #expect(!open.searchShows)
        if case .off = open.search {} else { Issue.record("the search still shows its results") }
    } else {
        #expect(open.stepFrom == closed.selection, "\(row)")
        #expect(open.keyRows == closed.keyRows, "\(row)")
        #expect(open.gone == closed.gone, "\(row)")
        #expect(open.list == closed.list, "\(row)")
        #expect(open.rows == closed.rows, "\(row)")
    }
    if row == "a list" { #expect(closed.selection == "b" && open.stepFrom == "b") }
    if row == "a gone result" { #expect(open.gone == 1) }
    if row == "a kept check" {
        guard case .checking(let thing) = closed.pane.shown else {
            Issue.record("the pane under Settings does not keep b")
            return
        }
        #expect(thing.id == "b")
    }
    for scanning in [false, true] {
        if scanning { presenter.scanStarted() }
        let bar = presenter.paneBar(
            open.pane.shown, held: nil, checks: nil, canIgnore: true, end: { _, _ in .copyPrompt },
            reduceMotion: false, now: walkStart, notice: row == "a notice")
        #expect(bar == PanelActions(left: [], main: .done), "\(row), scanning \(scanning)")
    }
}
