import Foundation
import Testing

@testable import FlareKit

// The selection of the two-part panel (R799; plan M13, M14 and R543). The
// table plays settles, choices of the person, "Next" and the presses of the
// pane on a model, then checks the selected row and the gone result of each
// tab.

private enum SettleStep: Sendable {
    case settle([UrgencyTab: [Thing.ID]])
    case select(Thing.ID, UrgencyTab)
    case moveOn(UrgencyTab)
    case release(UrgencyTab)
    /// The press of "Check again" on a row of the Urgent tab.
    case checkPressed(Thing.ID)
    /// The end of that check: the row, whether the result is held, and the
    /// rows that the output lists, without the row of a held result.
    case checkEnded(Thing.ID, held: Bool, rows: [UrgencyTab: [Thing.ID]])
    /// The press of "Ignore" in the Urgent tab.
    case ignorePressed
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
        case .release(let tab): model.release(tab: tab)
        case .checkPressed(let id): model.checkPressed(tab: .urgent, row: id, checked: id)
        case .checkEnded(let id, let held, let rows): model.checkEnded(tab: .urgent, row: id, held: held, rows: rows)
        case .ignorePressed: model.ignorePressed(tab: .urgent)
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
        steps: [.settle([.urgent: ["x"]]), .settle([.urgent: ["a", "x", "b"]]), .settle([.urgent: ["a", "b"]])],
        selected: [.urgent: "b"], gone: [:]),
    SettleRow(
        name: "a selection of the model that left from the end gives the last row",
        steps: [.settle([.urgent: ["d"]]), .settle(abcd), .settle([.urgent: ["a", "b"], .high: ["h1", "h2"]])],
        selected: [.urgent: "b", .high: "h1"], gone: [:]),
    SettleRow(
        name: "a selection that the model moved leaves again and moves again",
        steps: [.settle([.urgent: ["x"]]), .settle([.urgent: ["a", "x", "b", "c"]]), .settle([.urgent: ["a", "b", "c"]]),
                .settle([.urgent: ["a", "c"]])],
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
    // The press of "Check again" releases the selection, so when the person
    // goes on from the held result ("Next", `dismissHeld`), its row leaves
    // and the row at its place is selected, with no gone result. The app
    // applies the result before the check ends, so the rows lose the thing,
    // get the held row back (`panelGroups`), then lose it at the dismiss.
    SettleRow(
        name: "Next selects the row at the place of the held row",
        steps: [.settle(abcd), .select("c", .urgent), .release(.urgent), .settle(abd), .settle(abcd), .settle(abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "after the fixed result of the last Docker entry goes, the row at the place of the group is selected",
        steps: [.settle([.urgent: ["a", "docker", "d"]]), .select("docker", .urgent), .release(.urgent),
                .settle([.urgent: ["a", "d"]]), .settle([.urgent: ["a", "entry", "d"]]), .settle([.urgent: ["a", "d"]])],
        selected: [.urgent: "d"], gone: [:]),
    SettleRow(
        name: "after the result of a thing that moved to another tab goes, the row at its place is selected",
        steps: [.settle(abcd), .select("c", .urgent), .release(.urgent),
                .settle([.urgent: ["a", "b", "d"], .high: ["h1", "c", "h2"]]),
                .settle([.urgent: ["a", "b", "c", "d"], .high: ["h1", "c", "h2"]]),
                .settle([.urgent: ["a", "b", "d"], .high: ["h1", "c", "h2"]])],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "after a result under a new ID goes, the row of the new ID at the place is selected",
        steps: [.settle(abcd), .select("c", .urgent), .release(.urgent),
                .settle([.urgent: ["a", "b", "c2", "d"], .high: ["h1", "h2"]]),
                .settle([.urgent: ["a", "b", "c2", "d"], .high: ["h1", "h2"]])],
        selected: [.urgent: "c2", .high: "h1"], gone: [:]),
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
    // "Next" is the only way out of a gone result, also with no row left
    // (R808): it clears the result and selects nothing, so the pane shows
    // the empty tab (`paneShown`).
    SettleRow(
        name: "Next on a gone result with no row left shows the empty tab",
        steps: [.settle([.urgent: ["c"]]), .select("c", .urgent), .settle([.urgent: []]), .moveOn(.urgent)],
        selected: [:], gone: [:]),
    // An Ignore releases the selection, because the note with "Undo" says
    // what happened (M13); an Undo selects the update again when its tab
    // lists it (R550).
    SettleRow(
        name: "after Ignore the row at the same place is selected",
        steps: [.settle(abcd), .select("c", .urgent), .ignorePressed, .settle(abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "Undo selects the update again when its tab lists it",
        steps: [.settle(abcd), .select("c", .urgent), .ignorePressed, .settle(abd), .settle(abcd),
                .undone("c", rows: abcd[.urgent]!)],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    SettleRow(
        name: "Undo of an update that its tab does not list keeps the selection",
        steps: [.settle(abcd), .select("c", .urgent), .ignorePressed, .settle(abd), .undone("c", rows: abd[.urgent]!)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
] + checkEndRows

// The end of a check gives the selection back to the person (`checkEnded`,
// R808). The app applies the output before the check ends, so the settle of
// that output comes before or after the end: each case has both orders, with
// the same want. The settles with a held result list its row (`panelRows`),
// and the end gets the rows of the output, without it.
private let checkEndRows: [SettleRow] = [
    // Not fixed: the row stays listed and is the person's again.
    SettleRow(
        name: "not fixed, then it leaves: the gone result shows (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .settle(abcd),
                .checkEnded("c", held: true, rows: abcd), .settle(abd)],
        selected: [.high: "h1"], gone: [.urgent: "c"]),
    SettleRow(
        name: "not fixed, then it leaves: the gone result shows (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .checkEnded("c", held: true, rows: abcd),
                .settle(abcd), .settle(abd)],
        selected: [.high: "h1"], gone: [.urgent: "c"]),
    // Fixed and held: the held result says it, and "Next" (the dismiss,
    // whose settle loses the held row) gives the row at the place.
    SettleRow(
        name: "fixed and held: Next gives the row at its place (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .settle(abd), .settle(abcd),
                .checkEnded("c", held: true, rows: abd), .settle(abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "fixed and held: Next gives the row at its place (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .checkEnded("c", held: true, rows: abd),
                .settle(abcd), .settle(abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    // Fixed with no hold: the person changed the tab during the check and
    // chose a row there; back in the tab, the gone result shows, at the
    // place of the press.
    SettleRow(
        name: "no hold, fixed, the person returns to the tab: the gone result shows (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .select("h2", .high), .settle(abd),
                .checkEnded("c", held: false, rows: abd)],
        selected: [.high: "h2"], gone: [.urgent: "c"]),
    SettleRow(
        name: "no hold, fixed, the person returns to the tab: the gone result shows (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .select("h2", .high),
                .checkEnded("c", held: false, rows: abd), .settle(abd)],
        selected: [.high: "h2"], gone: [.urgent: "c"]),
    SettleRow(
        name: "no hold, fixed: Next gives the row at the place of the press (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .settle(abd),
                .checkEnded("c", held: false, rows: abd), .moveOn(.urgent)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "no hold, fixed: Next gives the row at the place of the press (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .checkEnded("c", held: false, rows: abd),
                .settle(abd), .moveOn(.urgent)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    // With no hold, a thing that moved to another tab is followed there.
    SettleRow(
        name: "no hold, moved to another tab: the selection follows it (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"),
                .settle([.urgent: ["a", "b", "d"], .high: ["h1", "c", "h2"]]),
                .checkEnded("c", held: false, rows: [.urgent: ["a", "b", "d"], .high: ["h1", "c", "h2"]])],
        selected: [.urgent: "d", .high: "c"], gone: [:]),
    SettleRow(
        name: "no hold, moved to another tab: the selection follows it (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"),
                .checkEnded("c", held: false, rows: [.urgent: ["a", "b", "d"], .high: ["h1", "c", "h2"]]),
                .settle([.urgent: ["a", "b", "d"], .high: ["h1", "c", "h2"]])],
        selected: [.urgent: "d", .high: "c"], gone: [:]),
    // The person clicked another row during the check: they left it.
    SettleRow(
        name: "another row chosen during the check: nothing changes (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .select("a", .urgent), .settle(abd),
                .checkEnded("c", held: false, rows: abd)],
        selected: [.urgent: "a", .high: "h1"], gone: [:]),
    SettleRow(
        name: "another row chosen during the check: nothing changes (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .select("a", .urgent),
                .checkEnded("c", held: false, rows: abd), .settle(abd)],
        selected: [.urgent: "a", .high: "h1"], gone: [:]),
    // A row that left and came back during the check: the model moved the
    // selection, so the row that the model chose stays the model's.
    SettleRow(
        name: "a row that comes back during the check leaves the row of the model as it is",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .settle(abd), .settle(abcd),
                .checkEnded("c", held: false, rows: abcd), .settle([.urgent: ["a", "b", "c"], .high: ["h1", "h2"]])],
        selected: [.urgent: "c", .high: "h1"], gone: [:]),
    // An Ignore during the check moves on, and the note says it (R547).
    SettleRow(
        name: "an Ignore during the check moves on with no gone result (settle first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .ignorePressed, .settle(abd),
                .checkEnded("c", held: false, rows: abd)],
        selected: [.urgent: "d", .high: "h1"], gone: [:]),
    SettleRow(
        name: "an Ignore during the check moves on with no gone result (end first)",
        steps: [.settle(abcd), .select("c", .urgent), .checkPressed("c"), .ignorePressed,
                .checkEnded("c", held: false, rows: abd), .settle(abd)],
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

/// PressRow is one row of the table of `recordPress`.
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
    model.recordPress(tab: row.tab, row: row.row, checked: row.checked)
    #expect(model.press == row.want)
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
    case release(UrgencyTab)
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
    ("a press drops the unfolded flaws of a held row", [.settle(axb), .showAll("x"), .release(.urgent)], nil),
    ("a press keeps the unfolded flaws of the selected row", [.settle(abcd), .showAll("a"), .release(.urgent)], "a"),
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
        case .release(let tab): model.release(tab: tab)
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
        panelGroups(tab: .urgent, things: listed, held: held, press: model.press, state: .things).flatMap(\.ids)
    }
    model.settle(rows: [.urgent: rows(things, held: nil)])
    model.select("c", in: .urgent)
    model.checkPressed(tab: .urgent, row: "c", checked: "c")
    // The fix takes "c" off the output, and the check holds its result.
    // The app applies the output before the check ends, so a settle on the
    // rows without "c" comes first, and the model moves to the row at its
    // place; then the check holds its result.
    let left = things.filter { $0.id != "c" }
    model.settle(rows: [.urgent: rows(left, held: nil)])
    let held = HeldCard(id: "c", snapshot: things[2], outcome: .fixed, tab: .urgent)
    let shownRows = rows(left, held: held)
    model.settle(rows: [.urgent: shownRows])
    model.checkEnded(tab: .urgent, row: "c", held: true, rows: [.urgent: left.map(\.id)])
    let shown = panelSelection(
        tab: .urgent, selected: model.selected[.urgent], held: held, state: .things, rows: shownRows)
    #expect(shown == "c", "a held fixed thing keeps its place until Next")
    #expect(shownRows.firstIndex(of: "c") == 2, "a held fixed thing keeps its place until Next")
    // "Next" lets the result go; its row leaves the list.
    let after = rows(left, held: nil)
    model.settle(rows: [.urgent: after])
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
    case checkPressed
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
    // The press hands the selection to the model (`release`), and the scan
    // of the check takes another row out of the tab: the group row stays
    // listed and selected, so the open entry stays.
    ("a press of Check again on the group keeps the open entry while the scan changes the other rows",
     [.settle(dockerRows), .select("docker", .urgent), .open("e3"), .checkPressed,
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
    // for a row that no tab selects would make one (Task 9 must select the
    // row first, M15); the drop of `settle` keeps such a state from coming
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
        case .checkPressed: model.checkPressed(tab: .urgent, row: "docker", checked: "e1")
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
