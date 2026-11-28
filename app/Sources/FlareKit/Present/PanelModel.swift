import Foundation

// The selection of the two-part panel (plan of the two-part panel, Task 1;
// M12 to M15, R799). Each tab keeps its own selected row (R543), and a close
// and a new open keep it, because the panel closes when the person pastes a
// command in a terminal and the next open must show the same update. When the
// selected update leaves the list, the model looks at who chose it: a
// selection that the model chose moves with no words to the row at the same
// place, and a selection that the person chose becomes a gone result, so the
// pane can say what happened to it (R734) until the person moves on. The
// shown tab stays the presenter's (`Presenter.shownTab`, R542).

/// PanelModel holds what the panel shows besides the scan: the selected row
/// of each tab, the gone result of a selection that left, what the list
/// column shows (`mode`), and the last "Check again" press (`press`).
@MainActor public final class PanelModel: ObservableObject {
    /// GoneSelection is a selection of the person that a new screen no
    /// longer lists: its ID, for the gone result of the pane, and its index
    /// in the rows before, so that "Next" selects the row at its place.
    struct GoneSelection: Equatable {
        let id: Thing.ID
        let index: Int
    }

    /// Chooser says who chose a selection, which decides what happens when
    /// it leaves the list (M13).
    private enum Chooser {
        /// The model: the first row of a tab, or the row after one that left.
        case model
        /// The person: a click, a key, "Next" or a notification click.
        case person
    }

    /// The selected row of each tab, or no key when the tab has none.
    @Published private(set) var selected: [UrgencyTab: Thing.ID] = [:]
    /// The selection of the person that left the list of each tab. While a
    /// tab has one, it has no selected row, and the pane shows the gone
    /// result.
    @Published private(set) var gone: [UrgencyTab: GoneSelection] = [:]
    private var chooser: [UrgencyTab: Chooser] = [:]
    /// The rows of each tab at the last settle, for the place of a selection
    /// that leaves.
    private var rows: [UrgencyTab: [Thing.ID]] = [:]

    /// Mode is what the list column shows.
    enum Mode: Equatable {
        /// The updates of the shown tab.
        case updates
        /// The Ignored list (R549). Its rows are not selectable, so the pane
        /// keeps the selection of the shown tab (B13).
        case ignored
    }

    /// What the list column shows.
    @Published private(set) var mode: Mode = .updates
    /// The last "Check again" press of the pane, whose place a held result
    /// of the same check takes (`panelGroups`, M16).
    @Published private(set) var press: PanelPress?

    /// The update whose flaws the person unfolded with "Show all N flaws"
    /// (M19), or nil. The unfolded flaws live as long as their thing is the
    /// thing of the pane, and never come back later: a return to the update
    /// shows the short list again. It is keyed by the thing, so the list of
    /// another update shows folded. It folds when the selection that holds it
    /// moves to another row (`choose`), also when the selection follows its
    /// thing to another tab, because the shown tab stays and its pane then
    /// shows the row at the place (the cheapest true rule: no other tab ever
    /// shows it unfolded). The flaws of a held result under a new ID, which
    /// no tab selects, fold at the next press, "Next" or click (`release`,
    /// `moveOn`, `select`), and at the latest when no tab lists the ID
    /// (`settle`). A change of a tab that does not hold it keeps it.
    @Published private(set) var allFlaws: Thing.ID?

    /// Makes a model with no selection; the first settle selects the first
    /// row of each tab.
    public init() {}

    /// showAllFlaws unfolds every flaw of the update `id` in the pane.
    func showAllFlaws(of id: Thing.ID) {
        allFlaws = id
    }

    /// foldFlaws folds the flaws of the update `id` again ("Show the first
    /// 5"). An ID that is not the unfolded one changes nothing.
    func foldFlaws(of id: Thing.ID) {
        if allFlaws == id {
            allFlaws = nil
        }
    }

    /// dropUnselectedFlaws folds the unfolded flaws when no tab selects
    /// their thing: they belong to a held result whose row the person left.
    private func dropUnselectedFlaws() {
        if let all = allFlaws, !selected.values.contains(all) {
            allFlaws = nil
        }
    }

    /// showIgnored shows the Ignored list in the list column ("Ignored N").
    func showIgnored() {
        mode = .ignored
    }

    /// showUpdates shows the updates of the shown tab again (the back row of
    /// the Ignored list).
    func showUpdates() {
        mode = .updates
    }

    /// leaveIgnoredWhenEmpty shows the updates again when the Ignored list
    /// shows and no row is left in it: a list with no row has nothing more to
    /// do (owner, 2026-11-18; M5). A row that is left, such as one whose Show
    /// again failed, keeps the person on the list, where the note says why
    /// (R550). The view calls it only when the count of rows changes, so a
    /// list that opens empty shows as it is.
    func leaveIgnoredWhenEmpty(rowsLeft: Int) {
        guard mode == .ignored, rowsLeft == 0 else { return }
        mode = .updates
    }

    /// recordPress keeps the "Check again" press of the pane: its tab, the
    /// row that was selected (`row`), the ID that the check runs on
    /// (`checked`, the main entry for the Docker group), and the place of
    /// `row` in the last rows of the tab. A row that the rows do not list (a
    /// check from a gone result) takes the place of that gone result, else
    /// it has none. Task 4 calls it, with `release`, before the check runs,
    /// because the app applies the result before the check ends.
    func recordPress(tab: UrgencyTab, row: Thing.ID, checked: Thing.ID) {
        let index = rows[tab]?.firstIndex(of: row) ?? (gone[tab]?.id == row ? gone[tab]?.index : nil)
        press = PanelPress(tab: tab, row: row, checked: checked, index: index)
    }

    /// release hands the selection of `tab` to the model, so that when its
    /// thing leaves the rows, `settle` selects the row at the same place
    /// with no gone result (M13). The press of "Check again" calls it: while
    /// the result is held, its row is the selection that shows
    /// (`panelSelection`), and when the person goes on ("Next"), the next
    /// row is selected. Task 4 calls it for "Ignore" too, whose note with
    /// "Undo" already says what happened.
    func release(tab: UrgencyTab) {
        if selected[tab] != nil {
            chooser[tab] = .model
        }
        dropUnselectedFlaws()
    }

    /// settle fits the selection of each tab to its rows, in the shown order.
    /// The view calls it at each new screen and at each open; a settle with
    /// the rows of the last one changes nothing, so an open keeps the
    /// selection (M14). Per tab: a selection that is still listed stays; a
    /// tab with no selection and no gone result gets its first row (O2); a
    /// selection of the model that left gives the row at its old place, else
    /// the last row; a selection of the person that left becomes the gone
    /// result with no selected row (M13). A tab with no rows has no
    /// selection, and keeps a gone result, so the pane can still say what
    /// happened.
    ///
    /// A choice of the person follows its thing. A gone thing that its tab
    /// lists again is selected again: an engine that needs an update empties
    /// every tab for a time (`Presenter.apply(.needsUpdate)`), and the person
    /// must find their update when the tabs fill again. A thing of the person
    /// that another tab lists now, a selection or a gone result, is selected
    /// in that tab, because it moved and did not leave; its old tab then gets
    /// the row at its place, as for a choice of the model. The shown tab does
    /// not change.
    func settle(rows new: [UrgencyTab: [Thing.ID]]) {
        let lists = Dictionary(uniqueKeysWithValues: UrgencyTab.allCases.map { ($0, new[$0] ?? []) })
        // Unfolded flaws whose thing no tab lists any more never come back.
        if let all = allFlaws, !lists.values.contains(where: { $0.contains(all) }) {
            allFlaws = nil
        }
        for tab in UrgencyTab.allCases {
            let list = lists[tab] ?? []
            defer { rows[tab] = list }
            if let id = selected[tab] {
                if list.contains(id) { continue }
                // An ID that the last rows did not hold has no known place;
                // the first row is the place of a model's choice then.
                let index = rows[tab]?.firstIndex(of: id) ?? 0
                if chooser[tab] == .person {
                    if let other = Self.tab(listing: id, besides: tab, in: lists) {
                        follow(id, to: other)
                        choose(Self.row(at: index, in: list), in: tab, by: .model)
                    } else {
                        gone[tab] = GoneSelection(id: id, index: index)
                        choose(nil, in: tab, by: .person)
                    }
                } else {
                    choose(Self.row(at: index, in: list), in: tab, by: .model)
                }
                continue
            }
            if let left = gone[tab] {
                if list.contains(left.id) {
                    gone[tab] = nil
                    choose(left.id, in: tab, by: .person)
                } else if let other = Self.tab(listing: left.id, besides: tab, in: lists) {
                    gone[tab] = nil
                    follow(left.id, to: other)
                    choose(Self.row(at: left.index, in: list), in: tab, by: .model)
                }
                // Else the gone result stays until the person moves on.
                continue
            }
            choose(list.first, in: tab, by: .model)
        }
    }

    /// select records a choice of the person: a click on a row, a key or a
    /// notification click. It clears the gone result of the tab.
    func select(_ id: Thing.ID, in tab: UrgencyTab) {
        gone[tab] = nil
        choose(id, in: tab, by: .person)
        dropUnselectedFlaws()
    }

    /// moveOn is "Next" of a gone result: it selects the row at the place
    /// of the gone selection in the last rows, else the last row, and clears
    /// the gone result. "Next" is a press of the person (M13).
    func moveOn(tab: UrgencyTab) {
        guard let left = gone[tab] else { return }
        gone[tab] = nil
        choose(Self.row(at: left.index, in: rows[tab] ?? []), in: tab, by: .person)
        dropUnselectedFlaws()
    }

    /// follow selects a thing of the person in the tab that lists it now.
    /// A tab that comes later in the settle keeps it, because it is listed.
    private func follow(_ id: Thing.ID, to tab: UrgencyTab) {
        gone[tab] = nil
        choose(id, in: tab, by: .person)
    }

    /// tab gives the tab other than `own` whose rows list `id`, or nil.
    private static func tab(
        listing id: Thing.ID, besides own: UrgencyTab, in lists: [UrgencyTab: [Thing.ID]]
    ) -> UrgencyTab? {
        UrgencyTab.allCases.first { $0 != own && lists[$0]?.contains(id) == true }
    }

    private func choose(_ id: Thing.ID?, in tab: UrgencyTab, by who: Chooser) {
        // The unfolded flaws belong to the selection that showed them; a
        // selection of another tab that changes leaves them as they are.
        if let all = allFlaws, selected[tab] == all, id != all {
            allFlaws = nil
        }
        selected[tab] = id
        chooser[tab] = id == nil ? nil : who
    }

    /// row gives the row at `index`, else the last row, or nil for no rows.
    private static func row(at index: Int, in list: [Thing.ID]) -> Thing.ID? {
        list.indices.contains(index) ? list[index] : list.last
    }
}
