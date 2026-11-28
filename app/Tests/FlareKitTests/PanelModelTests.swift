import Testing

@testable import FlareKit

// The selection of the two-part panel (R799; plan M13, M14 and R543). The
// table plays settles, choices of the person and "Next" on a model, then
// checks the selected row and the gone result of each tab.

private enum SettleStep: Sendable {
    case settle([UrgencyTab: [Thing.ID]])
    case select(Thing.ID, UrgencyTab)
    case moveOn(UrgencyTab)
    /// The press of "Check again" in the pane: `release`, as Task 4 does.
    case release(UrgencyTab)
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
        name: "after a fixed result goes, the row at its place is selected",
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
]

@MainActor
@Test(arguments: settleRows)
fileprivate func eachSettleKeepsOrMovesTheSelection(row: SettleRow) {
    let model = PanelModel()
    for step in row.steps {
        switch step {
        case .settle(let rows): model.settle(rows: rows)
        case .select(let id, let tab): model.select(id, in: tab)
        case .moveOn(let tab): model.moveOn(tab: tab)
        case .release(let tab): model.release(tab: tab)
        }
    }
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
        name: "a row that is not listed takes the place of its gone result",
        steps: [.settle(abcd), .select("c", .urgent), .settle(abd)], tab: .urgent, row: "c", checked: "c",
        want: PanelPress(tab: .urgent, row: "c", checked: "c", index: 2)),
    PressRow(
        name: "a row that is not listed and not gone has no place", steps: [.settle(abcd)], tab: .urgent, row: "x",
        checked: "x", want: PanelPress(tab: .urgent, row: "x", checked: "x", index: nil)),
]

@MainActor
@Test(arguments: pressRows)
fileprivate func eachPressRecordsItsRowAndPlace(row: PressRow) {
    let model = PanelModel()
    for step in row.steps {
        switch step {
        case .settle(let rows): model.settle(rows: rows)
        case .select(let id, let tab): model.select(id, in: tab)
        case .moveOn(let tab): model.moveOn(tab: tab)
        case .release(let tab): model.release(tab: tab)
        }
    }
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
