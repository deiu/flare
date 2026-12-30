import Foundation

// The selection of the two-part panel (plan of the two-part panel, Task 1;
// M12 to M15, R799, R810). Each tab keeps its own selected row (R543), and a
// close and a new open keep it, because the panel closes when the person
// pastes a command in a terminal and the next open must show the same update.
// When the selected update leaves the list, the model looks at who chose it:
// a selection that the model chose moves with no words to the row at the
// same place, and a selection that the person chose becomes a gone result,
// so the pane can say what happened to it (R734) until the person moves on.
// `settle` is the only step that reacts to a row that leaves, and it sees
// only the rows that the output lists: the row of a held result is drawn
// over them (`panelGroups`, `panelSelection`) and never decides a selection,
// so the order of a settle and the end of a check cannot change the end
// state (R810). The one exception is `allFlaws` after a check that fixed
// its update: a settle between the output and the end of the check keeps
// the unfolded flaws (the run still keeps the update when the selection
// becomes the gone result), and with no such settle the settle of the press
// folds them, so the held "Fixed" shows them folded. A press on the pane
// makes its row the person's choice
// (`claim`), so an update that the person acted on never leaves with no
// words. The shown tab stays the presenter's (`Presenter.shownTab`, R542).

/// PanelModel holds what the panel shows besides the scan: the selected row
/// of each tab, the gone result of a selection that left, what the list
/// column shows (`mode`), the status view of the pane (`status`), Settings
/// in the pane (`settings`), and the "Check again" presses (`presses`).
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
        /// The person: a click, a key, "Next", a notification click, or a
        /// press on the pane of the row (`claim`).
        case person
    }

    /// IgnoreMove is the record of an "Ignore" of the selected row of a tab
    /// while its write runs: the row, and the row that the settle selected
    /// in its place when it left, if any. An Ignore moves on with no gone
    /// result, because the note with "Undo" says what happened (M13), and a
    /// failed write brings the row back, so the end of the Ignore selects it
    /// again only while the selection is still the row that the Ignore gave.
    private struct IgnoreMove {
        let id: Thing.ID
        var movedTo: Thing.ID?
        var moved = false
    }

    /// Follow is the record of a selection of the person that the settle
    /// moved with its thing from one tab to another (`follow`). It lives
    /// only while the tab `to` still selects the thing, so a press can ask
    /// whether its own update moved to another tab with the person's
    /// selection (`followed`), and a row that the model selects there by
    /// chance never counts.
    private struct Follow {
        let from: UrgencyTab
        let to: UrgencyTab
    }

    /// PanelRun is one "Check again" of the pane that still runs: the bar's
    /// check of a row, or the check of one entry of the Docker group, which
    /// counts under the group row. While it runs and the tab of its press no
    /// longer lists its row, that tab keeps the update as it was shown, with
    /// "Checking…" (`kept`), because the app applies the output before the
    /// check ends; and while the person stays on the tab of the press, the
    /// panel shows that tab (`keptTab`), because a fix that empties it makes
    /// the presenter show another tab at once.
    struct PanelRun {
        /// The number of the run, which its press gives back at the end.
        let token: Int
        /// The tab of the press.
        let tab: UrgencyTab
        /// The row of the list at the press: the group row for the Docker
        /// group and its entries.
        let row: Thing.ID
        /// The ID that a check of the action bar runs on, whose press keeps
        /// its place (`presses`); nil for the check of an entry.
        let checked: Thing.ID?
        /// The update as the pane showed it at the press (the group for the
        /// Docker group), which the pane keeps while the check runs
        /// (`kept`): the output after the check may list it with new data in
        /// another tab, or not at all.
        var shown: Thing? = nil
        /// True until the person selects a row of the tab of the press
        /// (`select`), or ignores the row of the run (`release`): their own
        /// step then shows.
        var keepsPane = true
        /// True when the press came from the tab that the panel showed,
        /// until the person chooses a tab (`tabChosen`).
        var keepsTab: Bool
    }

    /// The selected row of each tab, or no key when the tab has none.
    @Published private(set) var selected: [UrgencyTab: Thing.ID] = [:]
    /// The selection of the person that left the list of each tab. While a
    /// tab has one, it has no selected row, and the pane shows the gone
    /// result, or the held result of the same update over it.
    @Published private(set) var gone: [UrgencyTab: GoneSelection] = [:]
    private var chooser: [UrgencyTab: Chooser] = [:]
    /// The rows of each tab that the output listed at the last settle,
    /// without the row of a held result, for the place of a selection that
    /// leaves.
    private var rows: [UrgencyTab: [Thing.ID]] = [:]
    /// The Ignore of each tab whose write runs (`ignoreStarted`). There is
    /// one record for each tab: a second Ignore in the same tab before the
    /// first one ended replaces the record, so a failure of the first Ignore
    /// does not select its row again (the note still says why).
    private var ignoring: [UrgencyTab: IgnoreMove] = [:]
    /// The last follow of each thing of the person, while the tab that it
    /// moved to still selects it (`Follow`). There is at most one for each
    /// tab.
    private var follows: [Thing.ID: Follow] = [:]

    /// Mode is what the list column shows.
    enum Mode: Equatable {
        /// The updates of the shown tab.
        case updates
        /// The Ignored list (R549). Its rows are not selectable, so the pane
        /// keeps the selection of the shown tab (B13).
        case ignored
        /// The Advisories list: unverified findings excluded from `things`.
        /// Its rows are selectable and show a neutral advisory pane while
        /// preserving the tab selections underneath.
        case advisories
        /// The Network view: outgoing network events and passive leak-surface
        /// checks, visually separated from CVE updates.
        case network
    }

    /// What the list column shows.
    @Published private(set) var mode: Mode = .updates
    /// The selected advisory in the Advisories list, preserved across mode
    /// switches and refreshes.
    @Published private(set) var selectedAdvisory: Advisory.ID?
    /// The grouped advisory keys from the last settle, so a disappearing
    /// selection steps cleanly to its neighbour.
    private var lastAdvisories: [Advisory.ID] = []
    /// The selected item in the Network view, preserved across mode switches.
    @Published private(set) var selectedNetwork: NetworkItem.ID?
    /// The filter controls cover a selection without changing it, even
    /// while the person leaves the panel to approve the extension in macOS.
    @Published private(set) var networkSettings = false
    private(set) var showNetworkExceptions = false
    /// Ordered Network keys from the last settle, so a disappearing selection
    /// steps cleanly to its neighbour.
    private var lastNetworkItems: [NetworkItem.ID] = []
    /// Search is the search of the list column while it is open (Task 8,
    /// B10): its words, and the result that the person picked.
    struct Search: Equatable {
        /// The words of the field, "" for an empty field.
        var query: String
        /// The result that the words gave first, or that the person picked
        /// with up, down or a click, or nil while the words find nothing. A
        /// settle makes it the first result when it is nil or no longer a
        /// result (`settlePanel`). The search shows it in the pane, the
        /// preview (`panelPreview`), with no change of the selection of a
        /// tab.
        var pick: Thing.ID?
    }

    /// The search, or nil while it is closed.
    @Published private(set) var search: Search?
    /// The last "Check again" press of each checked ID, whose place a held
    /// result of the same check takes in the tab of its press (`panelGroups`,
    /// M16). It is keyed by the checked ID (`HeldCard.snapshot.id`) and not
    /// by the tab, so a press of another row, in this tab or another, never
    /// moves the held row of an earlier press (R810, the place of a press).
    /// It only says where a held row draws. Each new press keeps only the
    /// presses of the checks that still run and of the held result
    /// (`checkStarted`), so it never holds more entries than the checks that
    /// run, plus two.
    @Published private(set) var presses: [Thing.ID: PanelPress] = [:]
    /// The "Check again" presses of the pane that still run (`PanelRun`).
    /// A "Check again" of the gone pane is not one, so its gone result stays
    /// while it runs (R734).
    @Published private(set) var runs: [PanelRun] = []
    /// The token of the last run.
    private var lastRun = 0

    /// The update whose flaws the person unfolded with "Show all N flaws"
    /// (M19), or nil. While a check keeps the update in the pane (`kept`),
    /// its flaws stay unfolded; when the run ends, they fold unless the tab
    /// of the press still selects the update or has it as its gone result.
    /// The unfolded flaws live as long as their thing is the thing of the
    /// pane, and never come back later: a return to the update shows the
    /// short list again. It is keyed by the thing, so the list of another
    /// update shows folded. It folds when the selection that holds it moves
    /// to another row (`choose`), also when the selection follows its thing
    /// to another tab, except while a run keeps it, because the shown tab
    /// stays and its pane then shows the row at the place (the cheapest true
    /// rule: no other tab shows it unfolded, except the tab that a kept
    /// update moved to, while the run keeps it). The flaws of a held result
    /// that no tab selects fold at the next "Next" or click
    /// (`moveOnFromHeld`, `moveOn`, `select`), and at a settle where no tab
    /// lists the ID, no tab has it as its gone result and no run keeps it.
    /// A change of a tab that does not hold it keeps it.
    @Published private(set) var allFlaws: Thing.ID?

    /// The view state of the pane of the Docker group (R697, M8): the open
    /// entry, the entry of the last "Check again" of an entry, and the row of
    /// the images that Flare cannot check. It lives here and not in the
    /// view, because a notification click opens an entry (M15, `revealEntry`,
    /// `settleAndShow`).
    /// It belongs to the group row `dockerRow`, not to one tab: it lives
    /// while a tab selects that row, so a close and a new open, a new scan, a
    /// change of another tab and a move of the row to another tab (the
    /// selection follows it) keep it. It goes when a selection moves from the
    /// row to another row and no tab selects the row any more, and when no
    /// tab lists the row. So the group row that is selected from another row
    /// opens on its main entry (`DockerViewState()`, R697, M8). Each press in
    /// the pane makes the group row the person's choice first (`claim`), so
    /// the follow holds also for a group row that the model selected at an
    /// open (R810).
    @Published private(set) var docker = DockerViewState()
    /// The group row whose pane `docker` belongs to, or nil for none.
    private var dockerRow: Thing.ID?

    /// The tab that a click on a notification asks the panel to show, until
    /// the panel takes it (R788). Only the view can choose the tab (it holds
    /// the presenter and the held check), so the model keeps the request,
    /// also when the click launched Flare before the panel existed. The
    /// panel takes it as a choice of the person (`pressTab`) and clears it.
    @Published public internal(set) var requestedTab: UrgencyTab?
    /// The status view of the pane while it shows, nil while it is closed
    /// (plan Task 11, O3). It is a look, as the preview of the search is
    /// (R813): it covers the pane and changes no selection, no held result,
    /// no kept pane and no tab, so when it closes the pane shows what it
    /// showed before. It is not a mode of the list column, which keeps what
    /// it shows (the updates or the Ignored list).
    @Published private(set) var status: StatusViewState?
    /// Settings in the pane while it shows, nil while it is closed (R838,
    /// point 1). It is a look, as the status view is: it covers the pane in
    /// every state and changes no selection, no held result, no kept pane,
    /// no tab, no Docker state and no mode of the list column, so when it
    /// closes the pane shows what it showed before. The pane shows one look
    /// at a time, so it never shows with the search or the status view.
    @Published private(set) var settings: SettingsViewState? {
        // The question before agent access goes on shows only in the Agent
        // Access tab, so every change that leaves that tab (a tab change, a
        // close of Settings by any way) answers no (R838, point 7). This is
        // the one place for it: a close comes from many presses, and from a
        // notification click while the panel is closed, when no view runs.
        didSet {
            if settings?.tab != .agent { accessQuestion.answer(false) }
        }
    }
    /// The question before agent access goes on, as the Agent Access tab of
    /// the pane draws it (R838, point 7). The app gives it to the confirmer
    /// of `AgentModel` for a question asked on the panel or its window.
    public let accessQuestion = PaneAccessQuestion()
    /// The tab that Settings showed last in this run of the app, which
    /// "Settings…" and ⌘, open again (R838, point 3). It lives only in
    /// memory, so each launch starts on General.
    private var lastSettingsTab: SettingsTab = .general
    /// The update that a click on a notification names, until the next
    /// settle of the panel resolves it (`settleAndShow`, M15). Only that
    /// settle knows the rows, the Docker group of an entry and the held
    /// result, and the click can launch Flare before the panel or the first
    /// output exists, so the model keeps the request. One click waits at a
    /// time: a later click replaces it.
    @Published private(set) var clicked: Thing.ID?

    /// Makes a model with no selection; the first settle selects the first
    /// row of each tab.
    public init() {}

    /// show(thing:) shows the update that a click on a notification names
    /// (R182, R794, M15), or the updates for nil. The Ignored list and the
    /// search leave at once, as the old router dropped the views that were
    /// open. The update itself is selected at the next settle
    /// (`settleAndShow`): a listed update in its tab, the Docker group of an
    /// entry with that entry open, and the gone result of an update that is
    /// not listed. A tab request that the panel has not taken yet is from an
    /// earlier click; it must not move the tab under this one.
    public func show(thing id: Thing.ID?) {
        mode = .updates
        search = nil
        status = nil
        closeSettings()
        requestedTab = nil
        clicked = id
    }

    /// show(tab:) shows the updates of `tab`: a banner of several Urgent
    /// items, or a summary with more news than one item, names a tab and no
    /// one update (spec Part 2, point 3, and Part 2b, point 4). The Ignored
    /// list and the search leave, as the old router dropped the views that
    /// were open, and so does a click on one update that waits.
    public func show(tab: UrgencyTab) {
        mode = .updates
        search = nil
        status = nil
        closeSettings()
        clicked = nil
        requestedTab = tab
    }

    /// openHealth is a click on the alert "Flare cannot see" (R703): it shows
    /// the status view at its top, with the updates in the list column and
    /// no search, as the old router showed the main view. A tab request or a
    /// click on one update that the panel has not taken yet is from an
    /// earlier click; it must not move the panel under this one. The panel
    /// that the click opens shows it; a click while the panel is closed
    /// keeps it until then, because the model lives for the whole app.
    public func openHealth() {
        mode = .updates
        requestedTab = nil
        clicked = nil
        openStatus(at: .top)
    }

    /// openStatus shows the status view and asks for `part` (`asked`): its
    /// row opens and comes into sight, as "Learn more" of a message asks.
    /// The search and Settings close, because the pane shows one thing (the
    /// preview of the search, the status view or Settings, R838 point 2). A
    /// status view that shows keeps the rows that the person opened.
    func openStatus(at part: HealthPart) {
        search = nil
        closeSettings()
        var state = status ?? StatusViewState()
        state.asked = part
        status = state
    }

    /// closeStatus closes the status view: Escape, the click on the status
    /// line, and every step that asks the pane for something else (a row, a
    /// tab, an arrow, the search, a notification click, also the settle that
    /// resolves it) and the leave of the panel. "Next" cannot close it: the
    /// bar of the view has no "Next", and a covered bar does nothing
    /// (`pressBar`). The rows that the person opened are forgotten, as
    /// the Health tab forgot them when Settings closed.
    func closeStatus() {
        status = nil
    }

    /// setStatusRows keeps `rows` as the rows of the status view that show
    /// open, and takes the asked part in, so a later toggle acts on what the
    /// person sees (`statusShownRows`). It keeps the place of the view,
    /// because a row that opens or closes in place does not scroll the view.
    /// A closed view stays closed.
    func setStatusRows(_ rows: Set<HealthRow>) {
        guard let state = status else { return }
        status = StatusViewState(open: rows, asked: nil, place: state.place)
    }

    /// takeStatusAsk is the take-in of an ask that the pane brought into
    /// sight (`statusRevealed`): `rows` show open, and `place` (the row that
    /// the view scrolled to, nil for the top) is where the view is now, so a
    /// later "Learn more" of the top knows whether the top shows. A closed
    /// view stays closed.
    func takeStatusAsk(rows: Set<HealthRow>, place: HealthRow?) {
        guard status != nil else { return }
        status = StatusViewState(open: rows, asked: nil, place: place)
    }

    /// openSettings shows Settings in the pane (R838, point 3): on `tab`,
    /// or, for nil, on the tab that Settings showed last in this run of the
    /// app ("Settings…" and ⌘,). It closes the search and the status view,
    /// because the pane shows one look at a time (point 2). While Settings
    /// shows, it only changes the tab (a named tab) or changes nothing (nil):
    /// "Settings…" and ⌘, never close it. It changes no mode of the list
    /// column, so the Ignored list stays, as it stays under the status view.
    public func openSettings(tab: SettingsTab?) {
        search = nil
        status = nil
        networkSettings = false
        if let tab { lastSettingsTab = tab }
        if settings?.tab != lastSettingsTab {
            settings = SettingsViewState(tab: lastSettingsTab)
        }
    }

    /// setSettingsTab is a click on a tab of the strip of Settings. A closed
    /// Settings stays closed, because a strip that the person does not see
    /// cannot be clicked; a press read before a close must not open it.
    func setSettingsTab(_ tab: SettingsTab) {
        guard settings != nil else { return }
        lastSettingsTab = tab
        settings = SettingsViewState(tab: tab)
    }

    /// closeSettings closes Settings: "Done", Escape, and every step that
    /// asks the pane for something else (a row, a tab, the search, the
    /// status view, a notification click) (R838, point 4). The leave of the
    /// panel does not call it (`leavePanel`). The tab stays the last tab for
    /// the next open.
    func closeSettings() {
        settings = nil
        networkSettings = false
    }

    /// takeClick gives the click that waits and forgets it, so it resolves
    /// once (`settleAndShow`).
    func takeClick() -> Thing.ID? {
        defer { clicked = nil }
        return clicked
    }

    /// clickGone shows the gone result of `id` in `tab`, with no selected
    /// row, for a click on a notification of an update that the output no
    /// longer lists (M15, R734). "Next" goes to the place of the gone result
    /// that the tab shows already (of `id` or of another row), else to the
    /// place of the row that the tab selected, else to the first row, so the
    /// person comes back to where they were. The rows of the last settle
    /// never list `id`, because the click resolves after a settle with the
    /// same rows (`settleAndShow`), so they give no place of `id`. A run
    /// that keeps the pane of another update in `tab` lets it go, as a click
    /// on a row does, because the pane must show the result that the person
    /// asked for; a run that keeps `id` itself keeps it, so its "Checking…"
    /// stays until the check ends and its own result shows (R810, point 4).
    func clickGone(_ id: Thing.ID, in tab: UrgencyTab) {
        let list = rows[tab] ?? []
        let index = gone[tab]?.index ?? selected[tab].flatMap { list.firstIndex(of: $0) } ?? 0
        for at in runs.indices where runs[at].tab == tab && runs[at].row != id {
            runs[at].keepsPane = false
        }
        ignoring[tab] = nil
        choose(nil, in: tab, by: .person)
        gone[tab] = GoneSelection(id: id, index: index)
        dropUnselectedFlaws()
    }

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
        // A new state of the pane, such as the person's own toggle of an
        // entry, is not the open of a click, so the scroll of the click no
        // longer applies.
        reveal = nil
    }

    /// openEntry opens one entry of the pane of the group row `row`, or the
    /// main entry, or none (`.none` after the person closed the open one).
    /// One entry is open at a time (R697).
    func openEntry(_ open: DockerViewState.Open, of row: Thing.ID) {
        var state = dockerState(of: row)
        state.open = open
        setDockerState(state, of: row)
    }

    /// DockerReveal asks the pane of the group row `row` to scroll the entry
    /// that `open` names into sight.
    struct DockerReveal: Equatable {
        let row: Thing.ID
        let open: DockerViewState.Open
    }

    /// The scroll that a click on a notification asks of the pane of the
    /// Docker group (M15), until the pane has scrolled (`revealed`), the
    /// state of the pane goes (`dropDocker`: no tab selects or lists the
    /// group row), or the state of the pane changes in another way. Only the
    /// click path sets it (`revealEntry`): the person's own toggle of an
    /// entry scrolls by itself after the entry opens, and a second scroll at
    /// the open could make the pane jump.
    @Published private(set) var reveal: DockerReveal?

    /// revealEntry opens `open` in the pane of the group row `row` and asks
    /// the pane to scroll it into sight. A notification click on an entry
    /// selects the group row first, then opens the entry here (M15). The
    /// pane of the group may show already, or show first with the click,
    /// and it starts at its top (R837), so only this request scrolls it.
    func revealEntry(_ open: DockerViewState.Open, of row: Thing.ID) {
        openEntry(open, of: row)
        reveal = DockerReveal(row: row, open: open)
    }

    /// revealed says that the pane has scrolled for the request `reveal`.
    func revealed() {
        reveal = nil
    }

    /// dropUnselectedFlaws folds the unfolded flaws when no tab selects
    /// their thing: they belong to a held result whose row the person left.
    private func dropUnselectedFlaws() {
        if let all = allFlaws, !selected.values.contains(all) {
            allFlaws = nil
        }
    }

    /// showIgnored shows the Ignored list in the list column ("Ignored N").
    /// The search closes, as in the prototype: the Ignored list has no
    /// search. A status view and Settings stay: the list column changes,
    /// not the pane.
    func showIgnored() {
        mode = .ignored
        search = nil
    }

    /// showAdvisories opens the Advisories list and optionally focuses a
    /// specific advisory (for example from a mixed update's quiet link).
    /// Because Advisories has its own detail pane, status, Settings and any
    /// open search close so the person lands straight on the advisory.
    func showAdvisories(selecting key: Advisory.ID? = nil) {
        mode = .advisories
        search = nil
        status = nil
        closeSettings()
        if let key {
            selectedAdvisory = key
        }
    }

    /// selectAdvisory selects an advisory row in the Advisories list and
    /// closes any covering look (status or Settings).
    func selectAdvisory(_ key: Advisory.ID) {
        status = nil
        closeSettings()
        selectedAdvisory = key
    }

    /// settleAdvisories keeps the selected advisory valid across refreshes:
    /// a key that stays keeps the selection; a key that left moves to its
    /// neighbour in the grouped order; when advisories drop from non-empty to
    /// empty while viewing Advisories, the list returns to updates.
    func settleAdvisories(_ keys: [Advisory.ID]) {
        defer { lastAdvisories = keys }
        if keys.isEmpty {
            selectedAdvisory = nil
            if mode == .advisories, !lastAdvisories.isEmpty {
                mode = .updates
                search = nil
            }
            return
        }
        if let current = selectedAdvisory {
            if !keys.contains(current) {
                if let index = lastAdvisories.firstIndex(of: current) {
                    selectedAdvisory = Self.row(at: index, in: keys)
                } else {
                    selectedAdvisory = keys.first
                }
            }
        } else {
            selectedAdvisory = keys.first
        }
    }

    /// showNetwork switches the panel to the Network view, closing any open
    /// search or covering pane look.
    func showNetwork(selecting id: NetworkItem.ID? = nil) {
        mode = .network
        search = nil
        status = nil
        closeSettings()
        if let id {
            selectedNetwork = id
        }
    }

    func openNetworkSettings(showExceptions: Bool = false) {
        showNetwork()
        showNetworkExceptions = showExceptions
        networkSettings = true
    }

    /// selectNetwork selects one Network row and closes any covering look.
    func selectNetwork(_ id: NetworkItem.ID) {
        status = nil
        closeSettings()
        selectedNetwork = id
    }

    /// settleNetwork keeps the selected Network row valid across refreshes.
    /// Unlike Advisories, an empty Network view stays open when the person
    /// opened it so they can read its quiet state.
    func settleNetwork(_ keys: [NetworkItem.ID]) {
        defer { lastNetworkItems = keys }
        if keys.isEmpty {
            selectedNetwork = nil
            return
        }
        if let current = selectedNetwork {
            if !keys.contains(current) {
                if let index = lastNetworkItems.firstIndex(of: current) {
                    selectedNetwork = Self.row(at: index, in: keys)
                } else {
                    selectedNetwork = keys.first
                }
            }
        } else {
            selectedNetwork = keys.first
        }
    }

    /// openSearch shows the search field, with the query that it has. From
    /// the Ignored or Network view it returns to updates; in Advisories it
    /// stays in Advisories to search advisories. The status view and Settings
    /// close, because the pane shows one look at a time (R838, point 2).
    func openSearch() {
        if mode == .ignored || mode == .network { mode = .updates }
        status = nil
        closeSettings()
        if search == nil { search = Search(query: "") }
    }

    /// closeSearch hides the search field and forgets its query and its
    /// pick: Escape, the search button, a tab choice (`pressTab`), the
    /// first press that acts on the preview (`commitPreview`), and a leave
    /// of the panel (`leavePanel`). Nothing else
    /// changes, because browsing the results changed nothing else.
    func closeSearch() {
        search = nil
    }

    /// setQuery keeps the words of the search field while it shows, with
    /// `pick`, the first result of the new words (`typeSearch`), as the
    /// prototype's `selectFirst` at each input.
    func setQuery(_ query: String, pick: Thing.ID?) {
        guard search != nil else { return }
        search = Search(query: query, pick: pick)
    }

    /// pickResult keeps the result that up, down or a click picked, or the
    /// result that a settle pins (`settlePanel`), while the search shows. It
    /// changes no selection of a tab.
    func pickResult(_ id: Thing.ID?) {
        guard search != nil else { return }
        search?.pick = id
    }

    /// showUpdates shows the updates of the shown tab again (the back row of
    /// the Ignored and Advisories lists) and closes any search of that list.
    func showUpdates() {
        networkSettings = false
        mode = .updates
        search = nil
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

    /// claim makes `row` the person's choice in each tab that selects it.
    /// Each press on the pane or the action bar of the shown update calls it
    /// before the press acts (R810, each press claims its row): at an open
    /// the model selects
    /// the first row, and the person acts on it with no click, so without
    /// the claim that row would leave with no words after the person's own
    /// press, with no follow to another tab. It changes no selection.
    func claim(_ row: Thing.ID) {
        for (tab, id) in selected where id == row {
            chooser[tab] = .person
        }
    }

    /// checkStarted keeps a press of "Check again" before the check runs,
    /// because the app applies the result before the check ends, and gives
    /// the token of its run (`runs`), which the press gives back to
    /// `checkStopped`. `checked` is the ID that a check of the action bar
    /// runs on (the main entry for the Docker group); the model keeps the
    /// place of the row in the last rows of the tab for it, where a held
    /// result of the same check draws (`presses`). A row that those rows do
    /// not hold (the held row of a result, drawn over them) keeps the place
    /// of its held result, so a second check of it does not move it. The
    /// check of an entry of the Docker group passes no `checked`: it holds no
    /// result. `keepsTab` says whether the press came from the tab that the
    /// panel shows; `held` is the held result at the press.
    @discardableResult
    func checkStarted(
        tab: UrgencyTab, row: Thing.ID, checked: Thing.ID?, keepsTab: Bool, held: HeldCard? = nil,
        shown: Thing? = nil
    ) -> Int {
        if let checked {
            let heldPlace = held.flatMap { $0.id == row && $0.tab == tab ? presses[$0.snapshot.id]?.index : nil }
            let earlier = presses[checked].flatMap { $0.tab == tab ? $0.index : nil }
            let index = rows[tab]?.firstIndex(of: row) ?? heldPlace ?? earlier
            let live = Set(runs.compactMap(\.checked) + [held?.snapshot.id].compactMap { $0 })
            presses = presses.filter { live.contains($0.key) }
            presses[checked] = PanelPress(tab: tab, row: row, checked: checked, index: index)
        }
        lastRun += 1
        runs.append(
            PanelRun(token: lastRun, tab: tab, row: row, checked: checked, shown: shown, keepsTab: keepsTab))
        return lastRun
    }

    /// checkStopped ends the run `token` of `checkStarted`, and gives it as
    /// it was at its end, or nil.
    @discardableResult
    func checkStopped(_ token: Int) -> PanelRun? {
        guard let at = runs.firstIndex(where: { $0.token == token }) else { return nil }
        let run = runs.remove(at: at)
        // The unfolded flaws of a kept update end with its run, as today: they
        // stay only while the tab of the press still selects the update or
        // has it as its gone result (a held result draws over that).
        if allFlaws == run.row, selected[run.tab] != run.row, gone[run.tab]?.id != run.row, !keeps(run.row) {
            allFlaws = nil
        }
        return run
    }

    /// keeps says whether a run keeps the pane of `row` (`kept`), so the
    /// unfolded flaws of that update stay while the pane shows it.
    private func keeps(_ row: Thing.ID) -> Bool {
        runs.contains { $0.row == row && $0.keepsPane }
    }

    /// tabChosen says that the person chose a tab: no run keeps its tab any
    /// more (`keptTab`).
    func tabChosen() {
        for at in runs.indices { runs[at].keepsTab = false }
    }

    /// keptTab gives the tab of a running check that the person started in
    /// the tab that the panel showed and did not leave, or nil
    /// (`panelTab`).
    var keptTab: UrgencyTab? {
        runs.last(where: \.keepsTab)?.tab
    }

    /// kept gives the run whose check runs in `tab` and whose row `listed`,
    /// the rows of the tab that the output lists, no longer holds, while the
    /// person did not select another row there: the pane keeps that update
    /// as it was shown (`PanelRun.shown`) until the check ends (R810, the
    /// update stays until its check ends).
    func kept(in tab: UrgencyTab, listed: [Thing.ID]) -> PanelRun? {
        runs.last { $0.tab == tab && $0.keepsPane && !listed.contains($0.row) }
    }

    /// followed gives the tab to which the settle moved the person's
    /// selection of `id` from `tab`, while that tab still selects it, or nil
    /// (`Follow`). A follow is a choice of the person, and the tab keeps it
    /// until it selects another row, which drops the record.
    func followed(_ id: Thing.ID, from tab: UrgencyTab) -> UrgencyTab? {
        guard let follow = follows[id], follow.from == tab, selected[follow.to] == id else { return nil }
        return follow.to
    }

    /// release says that the person ignored `row`, or an entry of the Docker
    /// group whose row it is, while a check of that row runs: the Ignore
    /// moves on (R547), so the pane does not keep the ignored update, and the
    /// run moves no tab at its end (`panelTabAfterPress` needs `keepsPane`),
    /// because an Ignore makes no tab choice (R550). It is no tab choice
    /// either, so the run still keeps the tab of the press (`keepsTab`) until
    /// the check ends, as any run does.
    func release(_ row: Thing.ID) {
        for at in runs.indices where runs[at].row == row {
            runs[at].keepsPane = false
        }
    }

    /// endKeep says that the person selected a row in `tab`, so no run keeps
    /// the pane of that tab any more.
    private func endKeep(in tab: UrgencyTab) {
        for at in runs.indices where runs[at].tab == tab { runs[at].keepsPane = false }
    }

    /// renamed moves the person's choice of `old` in `tab` to `new`, the ID
    /// under which a check found the same update by a shared finding key
    /// (R474, R674), and shows no gone result for `old` (R810, a result
    /// under a new ID). The state of the check stays keyed by `old`, so with
    /// no held result the pane of the new row shows no result block (a held
    /// result names the new ID and shows). It
    /// acts only while `old` is the selection or the gone result of the tab,
    /// so a person who chose another row during the check keeps it. `lists`
    /// are the rows of each tab that the output lists. A new ID that another
    /// tab lists is followed there, as a moved update is in `settle`.
    func renamed(_ old: Thing.ID, to new: Thing.ID, in tab: UrgencyTab, rows lists: [UrgencyTab: [Thing.ID]]) {
        settle(rows: lists)
        guard old != new, gone[tab]?.id == old || selected[tab] == old else { return }
        let index = gone[tab]?.index ?? rows[tab]?.firstIndex(of: old) ?? 0
        let list = lists[tab] ?? []
        if list.contains(new) {
            gone[tab] = nil
            choose(new, in: tab, by: .person)
        } else if let other = Self.tab(listing: new, besides: tab, in: lists) {
            gone[tab] = nil
            follow(new, to: other, from: tab)
            choose(Self.row(at: index, in: list), in: tab, by: .model)
        }
    }

    /// ignoreStarted is the press of "Ignore" on the selected row `id` of
    /// `tab`, before the output loses it: when it leaves, the settle selects
    /// the row at the same place as the person's choice, with no gone
    /// result, because the note with "Undo" says what happened (M13, R810,
    /// the Ignore moves on). It acts only on that row: a tab that does not
    /// select it keeps no record.
    func ignoreStarted(_ id: Thing.ID, in tab: UrgencyTab) {
        guard selected[tab] == id else { return }
        ignoring[tab] = IgnoreMove(id: id)
    }

    /// ignoreEnded closes the Ignore of `id` in `tab` once its write ended,
    /// with the rows of each tab that the output lists then. It settles
    /// first, so the end state is the same whether the view settled before
    /// the end or not. When the tab lists `id` again (the write failed, or
    /// an Undo came during the write) and the selection is still the row
    /// that the Ignore gave, `id` is selected again, so the note that says
    /// why stands beside its update (R550). When the Ignore took the last
    /// row of the tab, the settle may already have given `id` back as the
    /// first row; it becomes the person's choice too. A row that the person
    /// chose since the press stays: their click ended the record.
    func ignoreEnded(_ id: Thing.ID, in tab: UrgencyTab, rows lists: [UrgencyTab: [Thing.ID]]) {
        settle(rows: lists)
        guard let move = ignoring[tab], move.id == id else { return }
        ignoring[tab] = nil
        if move.moved, selected[tab] == move.movedTo || selected[tab] == id, lists[tab]?.contains(id) == true {
            choose(id, in: tab, by: .person)
        }
    }

    /// undone selects `id` in `tab` again after an Undo of its Ignore, when
    /// the tab lists it (`rows`): the person undid the ignore of the update
    /// that the pane showed, and the selection had moved on to the row at its
    /// place. An update of another tab does not move the person there
    /// (R550). The Undo of an entry of the Docker group passes the group row
    /// (`Presenter.panelRow(of:)`).
    func undone(_ id: Thing.ID, in tab: UrgencyTab, rows: [Thing.ID]) {
        guard rows.contains(id) else { return }
        select(id, in: tab)
    }

    /// settle fits the selection of each tab to its rows, in the shown order,
    /// as the output lists them (`Presenter.panelRows(held: nil, ...)`): the
    /// row of a held result never counts, because it is drawn over the
    /// selection (`panelSelection`). The view calls it at each new screen and
    /// at each open, and each press calls it when it ends; a settle with the
    /// rows of the last one changes nothing, so an open keeps the selection
    /// (M14). Per tab: a selection that is still listed stays, except that a
    /// first row that the last rows of the tab did not hold takes a selection
    /// of the model while no Ignore of the tab runs (R533, point 2a: a new
    /// more urgent update is never hidden behind a row that the person did
    /// not choose); a tab with no selection and no gone result gets its first
    /// row (O2); a selection of the model that left gives the row at its old
    /// place, else the last row; a selection that an Ignore took off gives
    /// the row at its place as the person's choice (`ignoreStarted`); a
    /// selection of the person that left becomes the gone result with no
    /// selected row (M13). A tab with no rows has no selection, and keeps a
    /// gone result, so the pane can still say what happened.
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
        // Unfolded flaws whose thing no tab lists any more never come back;
        // those of a gone result stay, because its held result can show
        // them over it, and so do those of an update that a run keeps in
        // the pane (`keeps`) until the run ends (`checkStopped`).
        if let all = allFlaws, !lists.values.contains(where: { $0.contains(all) }),
            !gone.values.contains(where: { $0.id == all }), !keeps(all)
        {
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
                if list.contains(id) {
                    // A new more urgent update is never hidden behind a row
                    // that the person did not choose (R533, point 2a): a new
                    // first row takes a selection of the model. A row of
                    // the last rows that only moved up does not, so the row
                    // that the model gave at the place of a row that left
                    // stays. A selection of the person never moves. While the
                    // write of an Ignore in the tab runs, its end decides
                    // the selection: after a failed Ignore of the last row,
                    // the settle gives the row back as the model's choice,
                    // and `ignoreEnded` makes it the person's only while it
                    // is still selected (R810, point 15).
                    if chooser[tab] == .model, ignoring[tab] == nil, let first = list.first,
                        rows[tab]?.contains(first) == false
                    {
                        choose(first, in: tab, by: .model)
                    }
                    continue
                }
                // An ID that the last rows did not hold has no known place;
                // the first row is the place of a model's choice then.
                let index = rows[tab]?.firstIndex(of: id) ?? 0
                if var move = ignoring[tab], move.id == id {
                    let next = Self.row(at: index, in: list)
                    move.movedTo = next
                    move.moved = true
                    ignoring[tab] = move
                    choose(next, in: tab, by: .person)
                } else if chooser[tab] == .person {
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
                    follow(left.id, to: other, from: tab)
                    choose(Self.row(at: left.index, in: list), in: tab, by: .model)
                }
                // Else the gone result stays until the person moves on.
                continue
            }
            choose(list.first, in: tab, by: .model)
        }
    }

    /// select records a choice of the person: a click on a row, a key or a
    /// notification click. It clears the gone result of the tab, and ends
    /// the record of an Ignore, so its end does not take the row back.
    func select(_ id: Thing.ID, in tab: UrgencyTab) {
        gone[tab] = nil
        ignoring[tab] = nil
        endKeep(in: tab)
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
        ignoring[tab] = nil
        choose(Self.row(at: left.index, in: rows[tab] ?? []), in: tab, by: .person)
        dropUnselectedFlaws()
    }

    /// moveOnFromHeld is "Next" of a held result in `tab`, after the hold
    /// ended: `index` is the place where the held row was drawn
    /// (`Presenter.panelRows(held:presses:)`), or nil when it had no row of
    /// its own (a held Docker entry while the tab lists its group). It ends
    /// the gone result of the tab, which the held result drew over, and
    /// selects the row at that place in `lists`, the rows that the output
    /// lists, as the person's choice, as "Next" of a gone result does (R810,
    /// "Next" of a held result). The model never counted the held row, so
    /// the end state is
    /// the same whether the settle saw the row leave before the press or
    /// not. With no place, the selection stays and is the person's.
    func moveOnFromHeld(tab: UrgencyTab, at index: Int?, rows lists: [UrgencyTab: [Thing.ID]]) {
        settle(rows: lists)
        gone[tab] = nil
        ignoring[tab] = nil
        if let index {
            choose(Self.row(at: index, in: lists[tab] ?? []), in: tab, by: .person)
        } else if selected[tab] != nil {
            chooser[tab] = .person
        } else {
            choose(lists[tab]?.first, in: tab, by: .person)
        }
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
            follow(id, to: other, from: tab)
            choose(Self.row(at: index, in: list), in: tab, by: .model)
        } else {
            gone[tab] = GoneSelection(id: id, index: index)
            choose(nil, in: tab, by: .person)
        }
    }

    /// follow selects a thing of the person in the tab that lists it now,
    /// and keeps the record of the move from `from` (`follows`). A tab that
    /// comes later in the settle keeps it, because it is listed.
    private func follow(_ id: Thing.ID, to tab: UrgencyTab, from: UrgencyTab) {
        gone[tab] = nil
        choose(id, in: tab, by: .person)
        follows[id] = Follow(from: from, to: tab)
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
        if let all = allFlaws, selected[tab] == all, id != all, !keeps(all) {
            allFlaws = nil
        }
        // The pane of the Docker group starts again when its row is selected
        // from another row (R697, M8). The state belongs to the group row and
        // not to one tab: when the row follows to another tab, `follow`
        // selects it there first, and the old tab then gets another row; that
        // keeps the state, so the result of an entry whose fix moved the
        // group shows at the top of its pane in the new tab
        // (`dockerLostResult`).
        if let row = dockerRow, selected[tab] == row, id != row,
            !selected.contains(where: { $0.key != tab && $0.value == row })
        {
            dropDocker()
        }
        // A follow counts only while its tab selects its thing.
        follows = follows.filter { $0.value.to != tab || $0.key == id }
        selected[tab] = id
        chooser[tab] = id == nil ? nil : who
    }

    /// dropDocker forgets the view state of the pane of the Docker group.
    private func dropDocker() {
        docker = DockerViewState()
        dockerRow = nil
        reveal = nil
    }

    /// row gives the row at `index`, else the last row, or nil for no rows.
    private static func row(at index: Int, in list: [Thing.ID]) -> Thing.ID? {
        list.indices.contains(index) ? list[index] : list.last
    }
}

/// SettingsViewState is the state of Settings in the pane while it shows
/// (R838, point 1): the tab of the strip. The view reads the tab here, so
/// the model is the one place that keeps it.
struct SettingsViewState: Equatable {
    var tab: SettingsTab
}

/// StatusViewState is the state of the status view while it shows (plan
/// Task 11): the rows that the person opened, and the part that "Learn
/// more", the status line or a click on "Flare cannot see" asked for, until
/// the pane has brought it into sight. The asked part is resolved on the
/// page of the moment (`statusAsk`, `statusShownRows`), because a click can
/// come before the output that holds its row. `place` is where the last ask
/// that the pane took in put the view: the row that it scrolled to, or nil
/// for the top, where a view starts. "Learn more" of a part with no row
/// reads it (`learnMoreCloses`), because that part shows only when the view
/// is at its top; the scroll of the person's own hand does not move it.
struct StatusViewState: Equatable {
    var open: Set<HealthRow> = []
    var asked: HealthPart?
    var place: HealthRow?
}
