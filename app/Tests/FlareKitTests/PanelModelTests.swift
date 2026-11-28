import Testing

@testable import FlareKit

// The selection of the two-part panel (R799; plan M13, M14 and R543). The
// table plays settles, choices of the person and "Next" on a model, then
// checks the selected row and the gone result of each tab.

private enum SettleStep: Sendable {
    case settle([UrgencyTab: [Thing.ID]])
    case select(Thing.ID, UrgencyTab)
    case moveOn(UrgencyTab)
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
        }
    }
    #expect(model.selected == row.selected)
    #expect(model.gone.mapValues(\.id) == row.gone)
}
