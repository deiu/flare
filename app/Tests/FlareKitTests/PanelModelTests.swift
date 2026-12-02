import Foundation
import Testing

@testable import FlareKit

// The selection of the two-part panel (R799, R810; plan M13, M14 and R543).
// The table plays settles, choices of the person, "Next" and the steps of
// the presses of the pane on a model, then checks the selected row and the
// gone result of each tab. The settles get the rows that the output lists,
// never the row of a held result (`settlePanel`). The whole presses, with
// their controllers and both orders of a settle and the end, are in
// `PanelWalkTests`.

private enum SettleStep: Sendable {
    case settle([UrgencyTab: [Thing.ID]])
    case select(Thing.ID, UrgencyTab)
    case moveOn(UrgencyTab)
    /// A press on the pane of the row (`claim`).
    case claim(Thing.ID)
    /// "Next" of a held result whose row was drawn at the index, or had no
    /// row, with the rows that the output lists.
    case heldNext(Int?, rows: [UrgencyTab: [Thing.ID]])
    /// The end of a check in the Urgent tab that found the update under a
    /// new ID, with the rows that the output lists.
    case renamed(Thing.ID, Thing.ID, rows: [UrgencyTab: [Thing.ID]])
    /// The press of "Ignore" on a row of the Urgent tab.
    case ignoreStarted(Thing.ID)
    /// The end of its write, with the rows that the output lists then.
    case ignoreEnded(Thing.ID, rows: [UrgencyTab: [Thing.ID]])
    /// The end of an Undo in the Urgent tab, with the rows of that tab.
    case undone(Thing.ID, rows: [Thing.ID])
}

/// play plays `steps` on `model`.
@MainActor
private func play(_ steps: [SettleStep], on model: PanelModel) {
    for step in steps {
        switch step {
        case .settle(let rows): model.settle(rows: rows)
        case .select(let id, let tab): model.select(id, in: tab)
        case .moveOn(let tab): model.moveOn(tab: tab)
        case .claim(let id): model.claim(id)
        case .heldNext(let index, let rows): model.moveOnFromHeld(tab: .urgent, at: index, rows: rows)
        case .renamed(let old, let new, let rows): model.renamed(old, to: new, in: .urgent, rows: rows)
        case .ignoreStarted(let id): model.ignoreStarted(id, in: .urgent)
        case .ignoreEnded(let id, let rows): model.ignoreEnded(id, in: .urgent, rows: rows)
        case .undone(let id, let rows): model.undone(id, in: .urgent, rows: rows)
        }
    }
}

private struct SettleRow: Sendable, CustomTestStringConvertible {
    let name: String
    let steps: [SettleStep]
    let selected: [UrgencyTab: Thing.ID]
    let gone: [UrgencyTab: Thing.ID]

    var testDescription: String { name }
}

private let abcd: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "b", "c", "d"], .high: ["h1", "h2"]]
private let abcde: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "b", "c", "d", "e"], .high: ["h1", "h2"]]
private let abde: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "b", "d", "e"], .high: ["h1", "h2"]]
private let abd: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "b", "d"], .high: ["h1", "h2"]]
private let abc: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "b", "c"], .high: ["h1", "h2"]]
/// ac2bd is `abcd` after a check found c under the new ID c2, at another
/// place (R474).
private let ac2bd: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "c2", "b", "d"], .high: ["h1", "h2"]]

private let settleRows: [SettleRow] = [
    SettleRow(
        name: "the first settle selects the first row",
        steps: [.settle(abcd)], selected: [.urgent: "a", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a selection that stays listed stays",
        steps: [.settle(abcd), .select("c", .urgent), .settle([.urgent: ["new", "a", "b", "c"], .high: ["h1", "h2"]])],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a selection of the model that left gives the row at its place",
        steps: [.settle([.urgent: ["x", "a"]]), .settle([.urgent: ["a", "x", "b"]]), .settle([.urgent: ["a", "b"]])],
        selected: [.urgent: "b"], gone: [:]),
    SettleRow(
        name: "a selection of the model that left from the end gives the last row",
        steps: [.settle([.urgent: ["d", "a"]]), .settle(abcd), .settle([.urgent: ["a", "b"], .high: ["h1", "h2"]])],
        selected: [.urgent: "b", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a selection that the model moved leaves again and moves again",
        steps: [.settle([.urgent: ["x", "a"]]), .settle([.urgent: ["a", "x", "b", "c"]]),
                .settle([.urgent: ["a", "b", "c"]]), .settle([.urgent: ["a", "c"]])],
        selected: [.urgent: "c"], gone: [:]),
    SettleRow(
        name: "a selection of the person that left becomes gone, with no selected row",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abd), .settle(abd)],
        selected: [.high: "h1"], gone: [.urgent: "c"]),
    SettleRow(
        name: "Next after a gone selection gives the row at its place",
        steps: [.settle(abcde), .select("c", .urgent), .settle(abde), .moveOn(.urgent)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "Next after a gone selection at the end gives the last row",
        steps: [.settle(abcd), .select("d", .urgent), .settle([.urgent: ["a", "b"], .high: ["h1", "h2"]]),
                .moveOn(.urgent)],
        selected: [.urgent: "b", .high: "h1"], gone: [:]),
    SettleRow(
        name: "Next, then that row leaves, gives gone",
        steps: [.settle(abcde), .select("c", .urgent), .settle(abde), .moveOn(.urgent),
                .settle([.urgent: ["a", "b", "e"], .high: ["h1", "h2"]])],
        selected: [.high: "h1"], gone: [.urgent: "d"]),
    SettleRow(
        name: "Next with no gone selection changes nothing",
        steps: [.settle(abcd), .select("c", .urgent), .moveOn(.urgent)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a new selection clears the gone one",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abd), .select("a", .urgent)],
        selected: [.urgent: "a", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a gone selection that its tab lists again is selected again",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abd),
                .settle([.urgent: ["new", "a", "b", "c", "d"], .high: ["h1", "h2"]])],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "the tabs that empty and fill again give back the person's selection",
        steps: [.settle(abcd), .select("c", .urgent), .settle([:]),
                .settle([.urgent: ["new", "a", "b", "c", "d"], .high: ["h1", "h2"]])],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a selection of the person that moved to another tab is selected there",
        steps: [.settle(abcd), .select("c", .urgent), .settle([.urgent: ["a", "b", "d"], .high: ["h1", "c", "h2"]])],
        selected: [.urgent: "d", .high: "c"], gone: [:]),
    SettleRow(
        name: "a gone selection that comes back in another tab is selected there",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abd),
                .settle([.urgent: ["a", "b", "d"], .high: ["h1", "h2", "c"]])],
        selected: [.urgent: "d", .high: "c"], gone: [:]),
    SettleRow(
        name: "an empty tab has no selection",
        steps: [.settle([.urgent: [], .high: ["h1"]])], selected: [.high: "h1"], gone: [:]),
    SettleRow(
        name: "each tab keeps its own selection",
        steps: [.settle(abcd), .select("h2", .high), .select("b", .urgent),
                .settle([.urgent: ["new", "a", "b"], .high: ["h0", "h1", "h2"]])],
        selected: [.urgent: "b", .high: "h2"], gone: [:]),
    SettleRow(
        name: "a settle with the same rows changes nothing",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abcd), .settle(abcd)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    // A new update at the top of a tab shows when the person did not choose
    // the row of the tab (R533, point 2a): only a new first row takes a
    // selection, only one of the model, and only in its own tab. Some rows
    // first move the selection of the model off the top with rows in
    // another order, so a move to the first row would show.
    SettleRow(
        name: "a new first row takes a selection of the model",
        steps: [.settle([.urgent: ["x"]]), .settle([.urgent: ["a", "x"]]), .settle([.urgent: ["b", "a", "x"]])],
        selected: [.urgent: "b"], gone: [:]),
    SettleRow(
        name: "a new first row leaves a selection of the person",
        steps: [.settle([.urgent: ["x"]]), .select("x", .urgent), .settle([.urgent: ["a", "x"]])],
        selected: [.urgent: "x"], gone: [:]),
    SettleRow(
        name: "a new row that is not first leaves a selection of the model",
        steps: [.settle([.urgent: ["x", "a"]]), .settle([.urgent: ["a", "x"]]), .settle([.urgent: ["a", "n", "x"]])],
        selected: [.urgent: "x"], gone: [:]),
    SettleRow(
        name: "the same rows in another order leave a selection of the model",
        steps: [.settle([.urgent: ["x", "a"]]), .settle([.urgent: ["a", "x"]])],
        selected: [.urgent: "x"], gone: [:]),
    SettleRow(
        name: "a first row that is new in another tab leaves this tab",
        steps: [.settle([.urgent: ["x", "u"], .high: ["h1"]]), .settle([.urgent: ["u", "x"], .high: ["h1"]]),
                .settle([.urgent: ["u", "x"], .high: ["h0", "h1"]])],
        selected: [.urgent: "x", .high: "h0"], gone: [:]),
    // "Next" is the only way out of a gone result, also with no row left
    // (R808): it clears the result and selects nothing, so the pane shows
    // the empty tab (`paneShown`).
    SettleRow(
        name: "Next on a gone result with no row left shows the empty tab",
        steps: [.settle([.urgent: ["c"]]), .select("c", .urgent), .settle([.urgent: []]), .moveOn(.urgent)],
        selected: [:], gone: [:]),
] + pressStepRows

// The steps of the presses of the pane (R810). A press makes its row the
// person's choice; "Next" of a held result selects the row at the place
// where the held row was drawn; a result under a new ID selects the new row;
// an Ignore gives the row at the same place as the person's choice, and its
// end takes the row back only when the write failed and the person chose no
// other row. Each step that ends a press settles first, so a row whose
// settle came before the end and one whose settle came after give the same
// want.
private let pressStepRows: [SettleRow] = [
    SettleRow(
        name: "a first row that the person pressed on becomes gone when it leaves",
        steps: [.settle(abcd), .claim("a"), .settle([.urgent: ["b", "c", "d"], .high: ["h1", "h2"]])],
        selected: [.high: "h1"], gone: [.urgent: "a"]),
    SettleRow(
        name: "a press on a row that no tab selects changes nothing",
        steps: [.settle(abcd), .claim("c"), .settle(abd)],
        selected: [.urgent: "a", .high: "h1"], gone: [:]),
    SettleRow(
        name: "Next of a held result selects the row at its place (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abd), .heldNext(2, rows: abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "Next of a held result selects the row at its place (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .heldNext(2, rows: abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "Next of a held result at the end selects the last row",
        steps: [.settle(abcd), .select("d", .urgent), .settle(abc), .heldNext(3, rows: abc)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "the row that Next of a held result selects is the person's",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abd), .heldNext(2, rows: abd),
                .settle([.urgent: ["a", "b"], .high: ["h1", "h2"]])],
        selected: [.high: "h1"], gone: [.urgent: "d"]),
    SettleRow(
        name: "Next of a held entry whose group row is listed keeps the group row, as the person's",
        steps: [.settle([.urgent: ["docker", "a"]]), .heldNext(nil, rows: [.urgent: ["docker", "a"]]),
                .settle([.urgent: ["a"]])],
        selected: [:], gone: [.urgent: "docker"]),
    SettleRow(
        name: "a result under a new ID selects the new row (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .settle(ac2bd), .renamed("c", "c2", rows: ac2bd)],
        selected: [.urgent: "c2", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a result under a new ID selects the new row (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .renamed("c", "c2", rows: ac2bd)],
        selected: [.urgent: "c2", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a result under a new ID in another tab is followed there",
        steps: [.settle(abcd), .select("c", .urgent),
                .renamed("c", "c2", rows: [.urgent: ["a", "b", "d"], .high: ["h1", "c2", "h2"]])],
        selected: [.urgent: "d", .high: "c2"], gone: [:]),
    SettleRow(
        name: "a result under a new ID keeps a row that the person chose during the check",
        steps: [.settle(abcd), .select("c", .urgent), .select("a", .urgent), .renamed("c", "c2", rows: ac2bd)],
        selected: [.urgent: "a", .high: "h1"], gone: [:]),
    SettleRow(
        name: "after Ignore the row at the same place is selected (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .settle(abd), .ignoreEnded("c", rows: abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "after Ignore the row at the same place is selected (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .ignoreEnded("c", rows: abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "the row that an Ignore selects is the person's",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .ignoreEnded("c", rows: abd),
                .settle([.urgent: ["a", "b"], .high: ["h1", "h2"]])],
        selected: [.high: "h1"], gone: [.urgent: "d"]),
    SettleRow(
        name: "a failed Ignore selects its update again (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .settle(abd), .settle(abcd),
                .ignoreEnded("c", rows: abcd)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a failed Ignore selects its update again (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .settle(abd), .ignoreEnded("c", rows: abcd)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a failed Ignore that no settle saw leaves its update selected",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .ignoreEnded("c", rows: abcd)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    // While the write of an Ignore runs, its end decides the selection of
    // the tab: a failed Ignore of the last row gives the row back as the
    // person's choice (R810, point 15), also when a new row came above it.
    // Once the record ended, the row is the model's like any other.
    SettleRow(
        name: "a new first row during a failed Ignore of the last row leaves the row to the end of the Ignore",
        steps: [.settle([.urgent: ["c"]]), .claim("c"), .ignoreStarted("c"), .settle([.urgent: []]),
                .settle([.urgent: ["c"]]), .settle([.urgent: ["m", "c"]]),
                .ignoreEnded("c", rows: [.urgent: ["m", "c"]]), .settle([.urgent: ["m"]])],
        selected: [:], gone: [.urgent: "c"]),
    SettleRow(
        name: "a new first row takes the row that came back after its Ignore ended",
        steps: [.settle([.urgent: ["c"]]), .claim("c"), .ignoreStarted("c"), .settle([.urgent: []]),
                .ignoreEnded("c", rows: [.urgent: []]), .settle([.urgent: ["c"]]), .settle([.urgent: ["m", "c"]])],
        selected: [.urgent: "m"], gone: [:]),
    SettleRow(
        name: "the end of a failed Ignore keeps a row that the person clicked",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .settle(abd), .select("a", .urgent),
                .ignoreEnded("c", rows: abcd)],
        selected: [.urgent: "a", .high: "h1"], gone: [:]),
    SettleRow(
        name: "an Ignore of a row that the tab does not select changes nothing of the selection",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("d"), .settle(abc), .ignoreEnded("d", rows: abc)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "an Ignore of another row keeps a gone result",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abd), .ignoreStarted("d"),
                .ignoreEnded("d", rows: [.urgent: ["a", "b"], .high: ["h1", "h2"]])],
        selected: [.high: "h1"], gone: [.urgent: "c"]),
    // An Undo selects the update again when its tab lists it (R550).
    SettleRow(
        name: "Undo selects the update again when its tab lists it",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .ignoreEnded("c", rows: abd),
                .settle(abcd), .undone("c", rows: abcd[.urgent]!)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "Undo of an update that its tab does not list keeps the selection",
        steps: [.settle(abcd), .select("c", .urgent), .ignoreStarted("c"), .ignoreEnded("c", rows: abd),
                .undone("c", rows: abd[.urgent]!)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
]

@MainActor
@Test(arguments: settleRows)
fileprivate func eachSettleKeepsOrMovesTheSelection(row: SettleRow) {
    let model = PanelModel()
    play(row.steps, on: model)
    #expect(model.selected == row.selected)
    #expect(model.gone.mapValues(\.id) == row.gone)
}

// The Ignored list goes back to the updates when its last row leaves (owner,
// 2026-11-18; M5). These rows move the rule of
// `theIgnoredViewWithNoRowLeftGoesToTheMainView` and
// `theIgnoredViewWithRowsLeftStays` of the popover's router.
@MainActor
@Test(arguments: [
    ("the Ignored list with no row left goes back to the updates", true, 0, PanelModel.Mode.updates),
    ("the Ignored list with rows left stays", true, 1, .ignored),
])
func theIgnoredListGoesBackWhenItsLastRowLeaves(name: String, ignored: Bool, rowsLeft: Int, want: PanelModel.Mode) {
    let model = PanelModel()
    if ignored { model.showIgnored() }
    model.leaveIgnoredWhenEmpty(rowsLeft: rowsLeft)
    #expect(model.mode == want, "\(name)")
}

// A notification that names a tab asks the panel for it, and the Ignored
// list leaves, as the router dropped the views that were open (R788). The
// rows of `showTabClearsTheStackAndAsksForTheTab` of the popover's router:
// a later click on one thing drops the tab request, and a tab request drops
// a click on one thing that waits, so the last click wins.
@MainActor
@Test func showTabLeavesTheIgnoredListAndAsksForTheTab() {
    let model = PanelModel()
    model.showIgnored()
    model.show(tab: .high)
    #expect(model.mode == .updates)
    #expect(model.requestedTab == .high)
    model.show(thing: "app|chrome")
    #expect(model.requestedTab == nil)
    #expect(model.clicked == "app|chrome")
    model.show(tab: .low)
    #expect(model.clicked == nil)
}

/// ClickBefore is what the panel shows when a click on a notification comes.
private enum ClickBefore: Sendable {
    case list, ignoredList, search
}

/// ClickRow is one click on a notification (M15): the list of the panel
/// (with the Docker group or not), what shows before the click, the ID that
/// the click names (nil for none), the Urgent rows of later scans, and what
/// the panel shows after the settle that resolves it and after each scan.
private struct ClickRow: Sendable, CustomTestStringConvertible {
    let name: String
    var docker = false
    var before = ClickBefore.list
    let click: Thing.ID?
    var later: [[String]] = []
    let tab: UrgencyTab
    let marked: Thing.ID?
    let pane: String
    /// The open entry of the Docker group, in words, for a Docker row.
    var open: String? = nil

    var testDescription: String { name }
}

/// unusedEntry is an entry of the Docker group of the fixture that is not
/// its main entry, so its click must open it.
private let unusedEntry = "docker|unused"

// A click on a notification resolves at the next settle (M15, R799; the
// rule of `settleAndShow`). These rows move the rules of the popover's
// `aClickOnAThingOpensItsDetail`, `aClickWithNoThingOpensTheMainView`, and of
// the card's `aClickedRowMovesTheCardAndCountsAsAStep`,
// `aNewFirstThingShowsWhenThePersonDidNotStep` and
// `aSteppedPositionStaysOnlyWhileTheThingIsInTheNewList`: the clicked update
// is the person's choice in its own tab, a new result keeps it while it is
// listed, and it shows its gone result when it leaves (M13). The other half
// of `aNewFirstThingShowsWhenThePersonDidNotStep`, a new first row that takes
// a selection of the model (R533, point 2a), is in the settle table and in
// `aNewFirstUpdateShowsUnlessThePersonChoseTheRow`.
private let clickRows: [ClickRow] = [
    ClickRow(
        name: "a click on a thing selects it and shows its tab", click: "h2", tab: .high, marked: "h2", pane: "h2"),
    ClickRow(
        name: "a click on a Docker entry selects the group and opens the entry", docker: true, click: unusedEntry,
        tab: .urgent, marked: "docker", pane: "docker", open: "entry \(unusedEntry)"),
    ClickRow(
        name: "a click on a gone thing shows the gone result with no row", click: "x", tab: .urgent, marked: nil,
        pane: "gone x noProof next"),
    ClickRow(
        name: "a click with no thing shows the updates", before: .ignoredList, click: nil, tab: .urgent,
        marked: "a", pane: "a"),
    ClickRow(
        name: "a click with no thing closes the search", before: .search, click: nil, tab: .urgent, marked: "a",
        pane: "a"),
    ClickRow(
        name: "a new result keeps the clicked thing", click: "c", later: [["new", "a", "b", "c", "d"]], tab: .urgent,
        marked: "c", pane: "c"),
    ClickRow(
        name: "the clicked thing that leaves shows its gone result", click: "c",
        later: [["new", "a", "b", "c", "d"], ["new", "a", "b", "d"]], tab: .urgent, marked: nil,
        pane: "gone c noProof next"),
]

@MainActor
@Test(arguments: clickRows)
fileprivate func eachNotificationClickResolvesAtTheNextSettle(row: ClickRow) async throws {
    let walk = try PanelWalk(walkList() + (row.docker ? [try walkDocker()] : []))
    if row.docker {
        #expect(walk.presenter.dockerGroup("docker")?.main.id != unusedEntry, "the entry is not the main entry")
    }
    switch row.before {
    case .list: break
    case .ignoredList: walk.model.showIgnored()
    case .search:
        await walk.key(.search).value
        walk.type("h")
    }
    walk.notify(row.click)
    #expect(walk.model.mode == .updates, "\(row.name)")
    #expect(walk.model.search == nil, "\(row.name)")
    walk.settle()
    for (minute, urgent) in row.later.enumerated() {
        walk.scan(try walkOutput(walkList(urgent: urgent), minute: 50 + minute))
        walk.settle()
    }
    #expect(walk.tab == row.tab, "\(row.name)")
    #expect(walk.marked == row.marked, "\(row.name)")
    #expect(walk.pane == row.pane, "\(row.name)")
    if let open = row.open {
        let words: String
        switch walk.model.dockerState(of: "docker").open {
        case .main: words = "main"
        case .entry(let id): words = "entry \(id)"
        case .none: words = "none"
        }
        #expect(words == open, "\(row.name)")
    }
    #expect(walk.stable, "\(row.name)")
}

// A click on the alert "Flare cannot see" opens the status view at its top
// (plan Task 11, R703), drops a tab request and a click on one update of
// earlier clicks, closes the search and shows the updates in the list. The
// rows of `aClickOnABlindAlertAsksForTheHealthPage` of the popover's router;
// the model keeps the view until the panel shows it, because the model
// lives for the whole app.
@MainActor
@Test func aClickOnABlindAlertOpensTheStatusView() {
    let model = PanelModel()
    model.showIgnored()
    model.show(tab: .high)
    model.openSearch()
    model.show(thing: "app|chrome")
    model.openSearch()
    model.showIgnored()
    model.openHealth()
    #expect(model.status == StatusViewState(open: [], asked: .top))
    #expect(model.requestedTab == nil)
    #expect(model.clicked == nil)
    #expect(model.search == nil)
    #expect(model.mode == .updates)
}

// The state of the status view (plan Task 11): it opens at a part and keeps
// the rows that the person opened when a second part is asked for; the
// search and the status view never show together, because the pane shows
// one thing; a click on a notification closes it; a change of the list
// column (the Ignored list and back) keeps it, because the pane does not
// change; the rows are set only while it shows.
@MainActor
@Test(arguments: [
    "an open asks for its part",
    "a second ask keeps the open rows",
    "the rows take the ask in",
    "a closed view takes no rows",
    "the search closes it",
    "it closes the search",
    "a click on an update closes it",
    "a click on a tab closes it",
    "the Ignored list keeps it",
])
func theStatusViewOpensAndCloses(row: String) {
    let model = PanelModel()
    let errors = HealthRow.problem("errors")
    switch row {
    case "an open asks for its part":
        model.openStatus(at: .failedAreas)
        #expect(model.status == StatusViewState(open: [], asked: .failedAreas))
        model.closeStatus()
        #expect(model.status == nil)
    case "a second ask keeps the open rows":
        model.openStatus(at: .top)
        model.setStatusRows([errors])
        model.openStatus(at: .notChecked(reason: "r"))
        #expect(model.status == StatusViewState(open: [errors], asked: .notChecked(reason: "r")))
    case "the rows take the ask in":
        model.openStatus(at: .top)
        model.setStatusRows([errors])
        #expect(model.status == StatusViewState(open: [errors], asked: nil))
    case "a closed view takes no rows":
        model.setStatusRows([errors])
        #expect(model.status == nil)
    case "the search closes it":
        model.openStatus(at: .top)
        model.openSearch()
        #expect(model.status == nil)
        #expect(model.search != nil)
    case "it closes the search":
        model.openSearch()
        model.openStatus(at: .top)
        #expect(model.search == nil)
        #expect(model.status != nil)
    case "a click on an update closes it":
        model.openStatus(at: .top)
        model.show(thing: "a")
        #expect(model.status == nil)
    case "a click on a tab closes it":
        model.openStatus(at: .top)
        model.show(tab: .low)
        #expect(model.status == nil)
    case "the Ignored list keeps it":
        model.openStatus(at: .top)
        model.showIgnored()
        #expect(model.status != nil)
        model.showUpdates()
        #expect(model.status != nil)
    default:
        Issue.record("no row \(row)")
    }
}

// Settings in the pane (R838): the tab that each open shows (General at
// first, the last tab for "Settings…" and ⌘,, a named tab for "Add
// folders…", a click on the strip), what closes it, the search and the
// status view and Settings closing each other in both directions, and the
// Ignored list keeping it. The leave of the panel is a press
// (`leavePanel`), so its walk is in `PanelWalkTests`.
@MainActor
@Test(arguments: [
    "the item opens General at first",
    "a named tab opens that tab",
    "the item opens the last tab",
    "a click on the strip is the last tab",
    "a click on the strip while it is closed opens nothing",
    "the item while it shows changes nothing",
    "a named tab while it shows changes only the tab",
    "Done closes it",
    "it closes the search",
    "it closes the status view",
    "the search closes it",
    "the status view closes it",
    "a click on Flare cannot see closes it",
    "a click on an update closes it",
    "a click on a tab closes it",
    "the Ignored list keeps it",
])
func settingsInThePaneOpensAndCloses(row: String) {
    let model = PanelModel()
    switch row {
    case "the item opens General at first":
        model.openSettings(tab: nil)
        #expect(model.settings == SettingsViewState(tab: .general))
    case "a named tab opens that tab":
        model.openSettings(tab: .folders)
        #expect(model.settings == SettingsViewState(tab: .folders))
    case "the item opens the last tab":
        model.openSettings(tab: .agent)
        model.closeSettings()
        #expect(model.settings == nil)
        model.openSettings(tab: nil)
        #expect(model.settings == SettingsViewState(tab: .agent))
    case "a click on the strip is the last tab":
        model.openSettings(tab: nil)
        model.setSettingsTab(.sources)
        #expect(model.settings == SettingsViewState(tab: .sources))
        model.closeSettings()
        model.openSettings(tab: nil)
        #expect(model.settings == SettingsViewState(tab: .sources))
    case "a click on the strip while it is closed opens nothing":
        model.setSettingsTab(.about)
        #expect(model.settings == nil)
        model.openSettings(tab: nil)
        #expect(model.settings == SettingsViewState(tab: .general))
    case "the item while it shows changes nothing":
        model.openSettings(tab: .agent)
        model.openSettings(tab: nil)
        #expect(model.settings == SettingsViewState(tab: .agent))
    case "a named tab while it shows changes only the tab":
        model.openSettings(tab: .agent)
        model.openSettings(tab: .folders)
        #expect(model.settings == SettingsViewState(tab: .folders))
    case "Done closes it":
        model.openSettings(tab: nil)
        pressSettingsDone(model: model)
        #expect(model.settings == nil)
    case "it closes the search":
        model.openSearch()
        model.openSettings(tab: nil)
        #expect(model.search == nil && model.settings != nil)
    case "it closes the status view":
        model.openStatus(at: .top)
        model.openSettings(tab: nil)
        #expect(model.status == nil && model.settings != nil)
    case "the search closes it":
        model.openSettings(tab: nil)
        model.openSearch()
        #expect(model.settings == nil && model.search != nil)
    case "the status view closes it":
        model.openSettings(tab: nil)
        model.openStatus(at: .failedAreas)
        #expect(model.settings == nil && model.status != nil)
    case "a click on Flare cannot see closes it":
        model.openSettings(tab: nil)
        model.openHealth()
        #expect(model.settings == nil && model.status != nil)
    case "a click on an update closes it":
        model.openSettings(tab: nil)
        model.show(thing: "a")
        #expect(model.settings == nil)
    case "a click on a tab closes it":
        model.openSettings(tab: nil)
        model.show(tab: .low)
        #expect(model.settings == nil)
    case "the Ignored list keeps it":
        model.openSettings(tab: nil)
        model.showIgnored()
        #expect(model.settings != nil)
        model.showUpdates()
        #expect(model.settings != nil)
    default:
        Issue.record("no row \(row)")
    }
}

// Settings is a look (R838, point 1): no open, tab change or close of it
// changes the selection or the gone result of a tab, the mode of the list
// column, the Docker state, the unfolded flaws, the presses, the runs, a tab
// request or a click that waits.
@MainActor
@Test func settingsChangesNoChoiceOfThePanel() {
    let model = PanelModel()
    model.settle(rows: abcd)
    model.select("c", in: .urgent)
    model.clickGone("g", in: .high)
    model.showAllFlaws(of: "c")
    model.openEntry(.entry("e2"), of: "c")
    model.checkStarted(tab: .urgent, row: "c", checked: "c", keepsTab: true)
    model.showIgnored()
    model.show(thing: "x")
    model.showIgnored()
    func choices() -> String {
        "\(model.selected.sorted { $0.key.rawValue < $1.key.rawValue }) \(model.gone) \(model.mode) \(model.dockerState(of: "c")) \(String(describing: model.allFlaws)) \(model.presses) \(model.runs.map(\.token)) \(String(describing: model.requestedTab)) \(String(describing: model.clicked))"
    }
    let before = choices()
    model.openSettings(tab: nil)
    model.setSettingsTab(.agent)
    model.openSettings(tab: .folders)
    model.closeSettings()
    #expect(model.settings == nil)
    model.openSettings(tab: nil)
    model.closeSettings()
    #expect(choices() == before)
}

/// PressRow is one row of the table of `checkStarted`.
private struct PressRow: Sendable, CustomTestStringConvertible {
    let name: String
    let steps: [SettleStep]
    let tab: UrgencyTab
    let row: Thing.ID
    let checked: Thing.ID
    let want: PanelPress

    var testDescription: String { name }
}

// The press keeps the tab, the row, the checked ID and the place of the row
// in the last rows, so that only the result of the same check takes the
// place (`panelGroups`).
private let pressRows: [PressRow] = [
    PressRow(
        name: "a listed row records its place", steps: [.settle(abcd)], tab: .urgent, row: "c", checked: "c",
        want: PanelPress(tab: .urgent, row: "c", checked: "c", index: 2)),
    PressRow(
        name: "the Docker group records its row and checks its main entry",
        steps: [.settle([.urgent: ["a", "docker", "d"]])], tab: .urgent, row: "docker", checked: "entry",
        want: PanelPress(tab: .urgent, row: "docker", checked: "entry", index: 1)),
    PressRow(
        name: "a press of the High tab records its place in that tab", steps: [.settle(abcd)], tab: .high, row: "h2",
        checked: "h2", want: PanelPress(tab: .high, row: "h2", checked: "h2", index: 1)),
    PressRow(
        name: "a row that is not listed has no place", steps: [.settle(abcd)], tab: .urgent, row: "x",
        checked: "x", want: PanelPress(tab: .urgent, row: "x", checked: "x", index: nil)),
]

@MainActor
@Test(arguments: pressRows)
fileprivate func eachPressRecordsItsRowAndPlace(row: PressRow) {
    let model = PanelModel()
    play(row.steps, on: model)
    model.checkStarted(tab: row.tab, row: row.row, checked: row.checked, keepsTab: true)
    #expect(model.presses[row.checked] == row.want)
}

// A press keeps only the presses that a held row can still need: those of
// the checks that run and of the held result. An earlier press whose check
// ended and whose result is not held goes, so `presses` never grows with
// every row that the person ever checked.
@MainActor
@Test func aPressKeepsOnlyThePressesOfRunningChecksAndOfTheHeldResult() throws {
    let model = PanelModel()
    model.settle(rows: abcd)
    let ended = model.checkStarted(tab: .urgent, row: "a", checked: "a", keepsTab: true)
    model.checkStopped(ended)
    model.checkStarted(tab: .urgent, row: "b", checked: "b", keepsTab: true)
    let held = HeldCard(id: "x", snapshot: try pressThing("x"), outcome: .fixed, tab: .urgent)
    model.checkStarted(tab: .high, row: "h2", checked: "h2", keepsTab: false, held: held)
    #expect(Set(model.presses.keys) == ["b", "h2"])
}

// "Show all N flaws" unfolds the flaws of one update (M19). It stays while
// its selection stays, also over a settle and a change in another tab, and
// folds when the selection that holds it moves to another row, so a return
// to the update shows the short list again.
private enum AllFlawsStep: Sendable {
    case settle([UrgencyTab: [Thing.ID]])
    case select(Thing.ID, UrgencyTab)
    case showAll(Thing.ID)
    case fold(Thing.ID)
    case moveOn(UrgencyTab)
}

/// axb lists a held row "x" between "a" and "b", as `panelRows` lists the row
/// of a held result under a new ID, which no tab selects.
private let axb: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "x", "b"]]

@MainActor
@Test(arguments: [
    ("the unfolded flaws stay over a settle with the same rows",
     [AllFlawsStep.settle(abcd), .showAll("a"), .settle(abcd)], "a" as Thing.ID?),
    ("a click on another row folds them", [.settle(abcd), .showAll("a"), .select("b", .urgent)], nil),
    ("a change in another tab keeps them", [.settle(abcd), .showAll("a"), .select("h2", .high)], "a"),
    ("a selection of the model that moves on folds them",
     [.settle(abcd), .showAll("a"), .settle([.urgent: ["b", "c"], .high: ["h1", "h2"]])], nil),
    ("a selection of the person that leaves folds them",
     [.settle(abcd), .select("c", .urgent), .showAll("c"), .settle(abd)], nil),
    ("a return to the update shows it folded",
     [.settle(abcd), .showAll("a"), .select("b", .urgent), .select("a", .urgent)], nil),
    ("a selection that follows its thing to another tab folds them",
     [.settle(abcd), .select("a", .urgent), .showAll("a"), .settle([.urgent: ["b", "c", "d"], .high: ["a", "h1"]])],
     nil),
    ("Show the first 5 folds them", [.settle(abcd), .showAll("a"), .fold("a")], nil),
    ("a fold of another update keeps them", [.settle(abcd), .showAll("a"), .fold("b")], "a"),
    ("the unfolded flaws of a held row stay while a tab lists it", [.settle(axb), .showAll("x"), .settle(axb)], "x"),
    ("the unfolded flaws of a held row go when no tab lists it",
     [.settle(axb), .showAll("x"), .settle([.urgent: ["a", "b"]])], nil),
    ("a click drops the unfolded flaws of a held row", [.settle(axb), .showAll("x"), .select("b", .urgent)], nil),
    ("the unfolded flaws of a gone result stay, for its held result",
     [.settle(abcd), .select("c", .urgent), .settle(abd), .showAll("c"), .settle(abd)], "c"),
    ("Next drops the unfolded flaws of a held row",
     [.settle([.urgent: ["a", "x", "c", "b"]]), .select("c", .urgent), .settle(axb), .showAll("x"), .moveOn(.urgent)],
     nil),
])
fileprivate func theUnfoldedFlawsStayWithTheirSelection(name: String, steps: [AllFlawsStep], want: Thing.ID?) {
    let model = PanelModel()
    for step in steps {
        switch step {
        case .settle(let rows): model.settle(rows: rows)
        case .select(let id, let tab): model.select(id, in: tab)
        case .showAll(let id): model.showAllFlaws(of: id)
        case .fold(let id): model.foldFlaws(of: id)
        case .moveOn(let tab): model.moveOn(tab: tab)
        }
    }
    #expect(model.allFlaws == want, "\(name)")
}

// A held fixed result keeps the row of the press at its place in the list
// until "Next" (M16, R800): `panelGroups` puts the held row back at the place
// that the press recorded, and that row is the selection that the list marks
// and the pane shows. "Next" then selects the row at that place.

/// pressThing makes the thing `id` of one group (the sign "exploited"), as
/// the list shows it.
private func pressThing(_ id: Thing.ID) throws -> Thing {
    let json = """
        {"id": "\(id)", "place": "mac", "kind": "app", "name": "Example \(id)", "location": "/Applications/\(id).app",
         "when": "today", "reason": {"code": "exploited", "label": "words"}, "not_sure": false,
         "effort": {"code": "update", "label": "words"},
         "action": {"type": "update_app", "title": "Update Example"}, "flaws": 1, "critical": 0}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

@MainActor
@Test func aHeldFixedThingKeepsItsPlaceUntilNext() throws {
    let things = try ["a", "b", "c", "d"].map(pressThing)
    let model = PanelModel()
    /// rows gives the rows of the Urgent tab as the list shows them, with
    /// the held row put back.
    func rows(_ listed: [Thing], held: HeldCard?) -> [Thing.ID] {
        panelGroups(tab: .urgent, things: listed, held: held, press: model.presses["c"], state: .things)
            .flatMap(\.ids)
    }
    model.settle(rows: [.urgent: rows(things, held: nil)])
    model.select("c", in: .urgent)
    model.checkStarted(tab: .urgent, row: "c", checked: "c", keepsTab: true)
    // The fix takes "c" off the output, and the check holds its result. The
    // model settles on the rows of the output, so "c" is a gone result, and
    // the held result draws over it.
    let left = things.filter { $0.id != "c" }
    model.settle(rows: [.urgent: rows(left, held: nil)])
    let held = HeldCard(id: "c", snapshot: things[2], outcome: .fixed, tab: .urgent)
    let shownRows = rows(left, held: held)
    let shown = panelSelection(
        tab: .urgent, selected: model.selected[.urgent], held: held, state: .things, rows: shownRows)
    #expect(shown == "c", "a held fixed thing keeps its place until Next")
    #expect(shownRows.firstIndex(of: "c") == 2, "a held fixed thing keeps its place until Next")
    // "Next" lets the result go and selects the row at its place.
    let after = rows(left, held: nil)
    model.moveOnFromHeld(tab: .urgent, at: shownRows.firstIndex(of: "c"), rows: [.urgent: after])
    #expect(
        panelSelection(tab: .urgent, selected: model.selected[.urgent], held: nil, state: .things, rows: after) == "d")
    #expect(model.gone[.urgent] == nil)
}

// The pane of the Docker group keeps its open entry while the group row is
// the selection of its tab, and opens on its main entry when the group row is
// selected from another row (R697, M8). This row moves the rule of
// `nextToTheDockerGroupOpensItOnTheEntryOfItsCard` of the popover's router.
private enum DockerStep: Sendable {
    case settle([UrgencyTab: [Thing.ID]])
    case select(Thing.ID, UrgencyTab)
    case open(Thing.ID)
    case openIn(Thing.ID, Thing.ID)
}

/// dockerRows lists the group row "docker" between two other rows of the
/// Urgent tab.
private let dockerRows: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "docker", "b"], .high: ["h1", "h2"]]

/// dockerMovedRows has the group row in the High tab, after a scan moved it
/// there.
private let dockerMovedRows: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "b"], .high: ["h1", "docker", "h2"]]

@MainActor
@Test(arguments: [
    ("selecting the group opens its main entry",
     [DockerStep.settle(dockerRows), .select("docker", .urgent), .open("e3"), .select("a", .urgent),
      .select("docker", .urgent)], "main"),
    ("a settle with the same rows keeps the open entry, as a close and a new open",
     [.settle(dockerRows), .select("docker", .urgent), .open("e3"), .settle(dockerRows)], "entry e3"),
    ("a change in another tab keeps the open entry",
     [.settle(dockerRows), .select("docker", .urgent), .open("e3"), .select("h2", .high)], "entry e3"),
    // A scan (the one of a "Check again" too) takes another row out of the
    // tab: the group row stays listed and selected, so the open entry stays.
    ("a scan that takes another row out of the tab keeps the open entry",
     [.settle(dockerRows), .select("docker", .urgent), .open("e3"),
      .settle([.urgent: ["docker", "b"], .high: ["h1", "h2"]])],
     "entry e3"),
    ("a group row that leaves and comes back opens its main entry",
     [.settle(dockerRows), .select("docker", .urgent), .open("e3"), .settle([.urgent: ["a", "b"]]),
      .settle(dockerRows), .select("docker", .urgent)], "main"),
    // The state belongs to the group row, not to its tab: the fix of an
    // entry can move the group to another tab, and its result must show at
    // the top of the group pane there.
    ("the state follows the group to another tab",
     [.settle(dockerRows), .select("docker", .urgent), .open("e3"), .settle(dockerMovedRows)], "entry e3"),
    ("the state drops when the person selects another row and no tab selects the group",
     [.settle(dockerRows), .select("docker", .urgent), .open("e3"), .settle(dockerMovedRows),
      .select("h1", .high)], "main"),
    // No press of today's pane keeps a state for a row that no tab selects:
    // the pane writes the state only for the selected group row, and the
    // `choose` that moves a selection away drops it. A call of `openEntry`
    // for a row that no tab selects would make one (the click on a
    // notification selects the row first, `settleAndShow`, M15); the drop
    // of `settle` keeps such a state from coming
    // back when the row comes back.
    ("the state of a group row that is not selected goes when no tab lists the row",
     [.settle(dockerRows), .select("a", .urgent), .openIn("e3", "docker"), .settle([.urgent: ["a", "b"]]),
      .settle(dockerRows), .select("docker", .urgent)], "main"),
])
fileprivate func theDockerPaneOpensOnItsMainEntryWhenItsRowIsSelected(
    name: String, steps: [DockerStep], want: String
) {
    let model = PanelModel()
    for step in steps {
        switch step {
        case .settle(let rows): model.settle(rows: rows)
        case .select(let id, let tab): model.select(id, in: tab)
        case .open(let entry): model.openEntry(.entry(entry), of: model.selected[.urgent] ?? "")
        case .openIn(let entry, let row): model.openEntry(.entry(entry), of: row)
        }
    }
    // `DockerViewState.Open` is not `Sendable`, so a row names it in words.
    let open: String
    switch model.dockerState(of: "docker").open {
    case .main: open = "main"
    case .entry(let id): open = "entry \(id)"
    case .none: open = "none"
    }
    #expect(open == want, "\(name)")
}

// A follow is the person's selection that the settle moved with its thing to
// another tab, and only it counts for the tab move of a press
// (`panelTabAfterPress`): a row that the model selects there by chance does
// not, and a follow ends when that tab selects another row.
@MainActor
@Test func onlyAFollowOfThePersonsSelectionCounts() {
    let moved: [UrgencyTab: [Thing.ID]] = [.urgent: ["a", "b", "d"], .high: ["c", "h1", "h2"]]
    let followed = PanelModel()
    followed.settle(rows: abcd)
    followed.select("c", in: .urgent)
    followed.settle(rows: moved)
    #expect(followed.followed("c", from: .urgent) == .high, "the person's selection followed c")
    #expect(followed.followed("c", from: .high) == nil, "a follow from another tab")
    followed.select("h1", in: .high)
    #expect(followed.followed("c", from: .urgent) == nil, "the tab selected another row")
    followed.select("c", in: .high)
    #expect(followed.followed("c", from: .urgent) == nil, "a click is no follow")
    let byChance = PanelModel()
    byChance.settle(rows: [.urgent: ["a", "b", "c", "d"], .high: []])
    byChance.select("b", in: .urgent)
    byChance.settle(rows: moved)
    #expect(byChance.selected[.high] == "c")
    #expect(byChance.followed("c", from: .urgent) == nil, "the model selects c in the High tab by chance")
}
