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
    /// The "Check again" press of each tab whose check still runs, while
    /// the selection it released is still the model's: its row and the place
    /// of the row at the press. `checkEnded` reads it. It is kept per tab
    /// and apart from `press`, because a press in another tab replaces
    /// `press`, and the place must not change with the order of the settle
    /// and the end of the check.
    private var pending: [UrgencyTab: (row: Thing.ID, index: Int)] = [:]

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

    /// The view state of the pane of the Docker group (R697, M8): the open
    /// entry, the entry of the last "Check again" of an entry, and the row of
    /// the images that Flare cannot check. It lives here and not in the
    /// view, because a notification click opens an entry (M15, `openEntry`).
    /// It belongs to the group row `dockerRow`, not to one tab: it lives
    /// while a tab selects that row, so a close and a new open, a new scan, a
    /// change of another tab and a move of the row to another tab (the
    /// selection follows it) keep it. It goes when a selection moves from the
    /// row to another row and no tab selects the row any more, and when no
    /// tab lists the row. So the group row that is selected from another row
    /// opens on its main entry (`DockerViewState()`, R697, M8). When the row
    /// moves to another tab, the shown tab stays and shows another row, so
    /// the person finds the state (and a result at its top) only in the new
    /// tab; the selection change of R810 decides that part. The follow holds
    /// only when the group row is the person's choice (a click on it): for
    /// a row that the model selected, the settle selects the row at its
    /// place with no words, and the state drops; R810 makes each press in
    /// the pane the person's choice.
    @Published private(set) var docker = DockerViewState()
    /// The group row whose pane `docker` belongs to, or nil for none.
    private var dockerRow: Thing.ID?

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

    /// dockerState gives the view state of the pane of the group row `row`:
    /// the kept state while it belongs to that row, else the start, with the
    /// main entry open (R697, M8).
    func dockerState(of row: Thing.ID) -> DockerViewState {
        dockerRow == row ? docker : DockerViewState()
    }

    /// setDockerState keeps `state` as the view state of the pane of the
    /// group row `row`, the selection of its tab.
    func setDockerState(_ state: DockerViewState, of row: Thing.ID) {
        docker = state
        dockerRow = row
    }

    /// openEntry opens one entry of the pane of the group row `row`, or the
    /// main entry, or none (`.none` after the person closed the open one).
    /// One entry is open at a time (R697). A notification click on an entry
    /// selects the group row first, then opens the entry here (M15).
    func openEntry(_ open: DockerViewState.Open, of row: Thing.ID) {
        var state = dockerState(of: row)
        state.open = open
        setDockerState(state, of: row)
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
    /// `row` in the last rows of the tab, or none when they do not list it.
    /// `checkPressed` calls it, with `release`.
    func recordPress(tab: UrgencyTab, row: Thing.ID, checked: Thing.ID) {
        press = PanelPress(tab: tab, row: row, checked: checked, index: rows[tab]?.firstIndex(of: row))
    }

    /// release hands the selection of `tab` to the model, so that when its
    /// thing leaves the rows, `settle` selects the row at the same place
    /// with no gone result (M13). The press of "Check again" calls it: while
    /// the result is held, its row is the selection that shows
    /// (`panelSelection`), and when the person goes on ("Next"), the next
    /// row is selected. `ignorePressed` calls it for "Ignore" too, whose note
    /// with "Undo" already says what happened.
    func release(tab: UrgencyTab) {
        if selected[tab] != nil {
            chooser[tab] = .model
        }
        dropUnselectedFlaws()
    }

    /// checkPressed is the press of "Check again" in the pane, before the
    /// check runs, because the app applies the result before the check ends:
    /// it hands the selection of `tab` to the model and keeps the press
    /// (`release`, `recordPress`). So while the result is held its row stays
    /// at its place (M16), and when the person goes on ("Next"), the row at
    /// that place is selected, with no gone result (M13). The press stays
    /// open until `checkEnded`, which gives the choice back to the person.
    func checkPressed(tab: UrgencyTab, row: Thing.ID, checked: Thing.ID) {
        release(tab: tab)
        recordPress(tab: tab, row: row, checked: checked)
        // A row that the last rows do not list has no known place; the
        // first row is its place then, as in `settle`.
        pending[tab] = (row, press?.index ?? 0)
    }

    /// checkEnded gives the selection back to the person after the check of
    /// `checkPressed` ended, because the release at the press was only for a
    /// held result (M16). `rows` are the rows of each tab as the output lists
    /// them, without the row of a held result, and `held` says whether the
    /// check holds its result in `tab`. Only the last press of the tab
    /// counts, and only while the person chose no other row since it:
    ///
    /// - The tab still lists the row and selects it: the choice is the
    ///   person's again, so when the update leaves later (a fix in a
    ///   terminal, a scan), the settle gives the gone result (M13).
    /// - The row left and the result is held: nothing changes; the result
    ///   says what happened, and "Next" moves on.
    /// - The row left and no result is held (the person changed the tab or
    ///   closed the panel during the check): the row leaves as a selection of
    ///   the person (`leave`, as in `settle`), so the gone result shows at
    ///   the place of the press, or the selection follows its thing to
    ///   another tab (R734).
    ///
    /// The app applies the output before the check ends, so a settle can come
    /// before or after this call; both orders give the same selection, because
    /// the place is the place of the press and `leave` sets the selection of
    /// the tab whatever the settle chose.
    func checkEnded(tab: UrgencyTab, row: Thing.ID, held: Bool, rows lists: [UrgencyTab: [Thing.ID]]) {
        guard let at = pending[tab], at.row == row else { return }
        pending[tab] = nil
        let list = lists[tab] ?? []
        if list.contains(row) {
            if selected[tab] == row {
                chooser[tab] = .person
            }
            return
        }
        if held { return }
        leave(row, at: at.index, from: tab, list: list, lists: lists)
    }

    /// ignorePressed is the press of "Ignore" in the pane, before the output
    /// loses the update: the row at the same place is selected with no gone
    /// result, because the note with "Undo" already says what happened (M13).
    func ignorePressed(tab: UrgencyTab) {
        // An Ignore during a check moves on (R547), so the end of that check
        // must not bring its row back as a gone result.
        pending[tab] = nil
        release(tab: tab)
    }

    /// undone selects `id` in `tab` again after an Undo of its Ignore, when
    /// the tab lists it (`rows`): the person undid the ignore of the update
    /// that the pane showed, and the selection had moved on to the row at its
    /// place. An update of another tab does not move the person there, as in
    /// the old popover's `undo` (R550).
    func undone(_ id: Thing.ID, in tab: UrgencyTab, rows: [Thing.ID]) {
        guard rows.contains(id) else { return }
        select(id, in: tab)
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
        // The same for the pane of the Docker group: a group row that no tab
        // lists opens on its main entry when it comes back.
        if let row = dockerRow, !lists.values.contains(where: { $0.contains(row) }) {
            dropDocker()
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
                    leave(id, at: index, from: tab, list: list, lists: lists)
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
        pending[tab] = nil
        choose(id, in: tab, by: .person)
        dropUnselectedFlaws()
    }

    /// moveOn is "Next" of a gone result: it selects the row at the place
    /// of the gone selection in the last rows, else the last row, and clears
    /// the gone result. With no row left it selects nothing, so the pane
    /// shows the tab as it is (R808). "Next" is a press of the person (M13).
    func moveOn(tab: UrgencyTab) {
        guard let left = gone[tab] else { return }
        gone[tab] = nil
        pending[tab] = nil
        choose(Self.row(at: left.index, in: rows[tab] ?? []), in: tab, by: .person)
        dropUnselectedFlaws()
    }

    /// leave is the rule for a selection of the person that `tab` no longer
    /// lists, at `index` in the rows before: when another tab lists the thing
    /// now, it is selected there and `tab` gets the row at its place;
    /// else it becomes the gone result of `tab`, with no selected row (M13).
    private func leave(
        _ id: Thing.ID, at index: Int, from tab: UrgencyTab, list: [Thing.ID], lists: [UrgencyTab: [Thing.ID]]
    ) {
        if let other = Self.tab(listing: id, besides: tab, in: lists) {
            follow(id, to: other)
            choose(Self.row(at: index, in: list), in: tab, by: .model)
        } else {
            gone[tab] = GoneSelection(id: id, index: index)
            choose(nil, in: tab, by: .person)
        }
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
        // The pane of the Docker group starts again when its row is selected
        // from another row (R697, M8). The state belongs to the group row and
        // not to one tab: when the row follows to another tab, `follow`
        // selects it there first, and the old tab then gets another row; that
        // keeps the state, so the result of an entry whose fix moved the
        // group shows at the top of its pane in the new tab
        // (`dockerLostResult`). This holds only for a group row of the
        // person; see `docker` for a row of the model (R810).
        if let row = dockerRow, selected[tab] == row, id != row,
            !selected.contains(where: { $0.key != tab && $0.value == row })
        {
            dropDocker()
        }
        selected[tab] = id
        chooser[tab] = id == nil ? nil : who
    }

    /// dropDocker forgets the view state of the pane of the Docker group.
    private func dropDocker() {
        docker = DockerViewState()
        dockerRow = nil
    }

    /// row gives the row at `index`, else the last row, or nil for no rows.
    private static func row(at index: Int, in list: [Thing.ID]) -> Thing.ID? {
        list.indices.contains(index) ? list[index] : list.last
    }
}
