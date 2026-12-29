import SwiftUI

// The keys of the two-part panel (plan of the two-part panel, Task 8; M7,
// M22, B9, B10, B11). Each key is a hidden button of the panel, so it works
// only while its button is in the view tree and enabled. Each key has one
// owner (`owner`), the control that draws its hidden button: the action bar
// holds Return, ⌘I and ⌘K, so each runs the very press of the button that it
// stands for and exists only while that button shows; the note of an Ignore
// holds ⌘Z; the root holds the others. `isEnabled` is the one rule of where
// a key works: a key that fires in the wrong place acts on something that the
// person does not see.

/// PanelCommand is one key of the panel.
public enum PanelCommand: CaseIterable, Sendable {
    case up, down, mainButton, tab1, tab2, tab3, search, find, ignore, checkAgain, undo, scanNow, settings, quit,
        escape

    /// The key of the command (M22).
    public var key: KeyEquivalent {
        switch self {
        case .up: .upArrow
        case .down: .downArrow
        case .mainButton: .return
        case .tab1: "1"
        case .tab2: "2"
        case .tab3: "3"
        case .search: "/"
        case .find: "f"
        case .ignore: "i"
        case .checkAgain: "k"
        case .undo: "z"
        case .scanNow: "r"
        case .settings: ","
        case .quit: "q"
        case .escape: .escape
        }
    }

    /// The modifier keys of the command: ⌘ for the commands of a Mac app,
    /// none for the keys that the prototype gives with no modifier (the
    /// arrows, Return, 1 2 3, `/` and Escape).
    public var modifiers: EventModifiers {
        switch self {
        case .up, .down, .mainButton, .tab1, .tab2, .tab3, .search, .escape: []
        case .find, .ignore, .checkAgain, .undo, .scanNow, .settings, .quit: .command
        }
    }

    /// The control that draws the hidden button of the key (`KeyButtons`).
    var owner: PanelKeyOwner {
        switch self {
        case .mainButton, .ignore, .checkAgain: .bar
        case .undo: .note
        case .up, .down, .tab1, .tab2, .tab3, .search, .find, .scanNow, .settings, .quit, .escape: .root
        }
    }

    /// isEnabled says whether the hidden button of the key works in `state`.
    ///
    /// Up and down need a row that the list draws and that a person can
    /// select. Return needs a main button in the action bar; while the search
    /// field has the focus, its hidden button is off and the field's own
    /// submit is the one path of Return (`PanelKeyState.submits`), so one
    /// press never runs twice, whichever of the two takes the key first. The
    /// tabs need the tab bar or the Ignored list. While the search field has
    /// the focus, 1 2 3, `/`, ⌘I, ⌘K and ⌘Z leave the key to the field (B9). `/` opens the search, so it is
    /// off while the search shows; ⌘F then gives the field the focus. ⌘I and
    /// ⌘K need the button of the bar, which the bar shows only where the pane
    /// may offer it (`paneOffer`, `panelActions`), so a key never ignores or
    /// checks an update that the pane does not show, nor the Docker group,
    /// which has no "Ignore" (B11). ⌘Z needs the Undo of the note. ⌘R does
    /// not start a scan while one runs, as the scan button does not, or when
    /// no scan can run (a notice). ⌘, and ⌘Q work everywhere. Escape works
    /// while there is something to leave, first the search, then Settings,
    /// then the status view, then the Ignored list (M22, R838 point 4); else
    /// it is off, so the panel's own `cancelOperation` closes the panel, as
    /// today. While the status view shows, its bar has no "Ignore" and no
    /// "Check again", so ⌘I and ⌘K are off, and Return is its "Scan Now"
    /// when it offers one. While Settings shows (R838, point 5), up, down,
    /// 1 2 3, `/`, Return, ⌘I and ⌘K are off: the time field of General
    /// takes digits, arrows and Return (Return ends an edit there, so "Done"
    /// does not answer it), and the pane shows no update to step through or
    /// act on. ⌘F still opens the search, which closes Settings; ⌘R, ⌘,, ⌘Q
    /// and ⌘Z keep their own rules.
    public func isEnabled(_ state: PanelKeyState) -> Bool {
        switch self {
        case .up, .down: state.hasRows && !state.settingsShows
        case .mainButton: state.mainButton && !state.searchFocused && !state.settingsShows
        case .tab1, .tab2, .tab3: state.tabs && !state.searchFocused && !state.settingsShows
        case .search: state.canSearch && !state.searchShows && !state.searchFocused && !state.settingsShows
        case .find: state.canSearch
        case .ignore: state.canIgnore && !state.searchFocused && !state.settingsShows
        case .checkAgain: state.canCheck && !state.searchFocused && !state.settingsShows
        case .undo: state.canUndo && !state.searchFocused
        case .scanNow: !state.scanning && !state.notice
        case .settings, .quit: true
        case .escape: state.searchShows || state.settingsShows || state.statusShows || state.mode != .updates
        }
    }

    /// The tab of the keys 1, 2 and 3, or nil for any other key.
    var tab: UrgencyTab? {
        switch self {
        case .tab1: .urgent
        case .tab2: .high
        case .tab3: .low
        default: nil
        }
    }

    /// The sign of the key, as a tooltip or a menu shows it ("⌘I", "/"). It
    /// is made from `key` and `modifiers`, so a sign never names another key.
    var sign: String {
        let key: String
        switch self.key {
        case .return: key = "↩"
        case .escape: key = "⎋"
        case .upArrow: key = "↑"
        case .downArrow: key = "↓"
        default: key = String(self.key.character).uppercased()
        }
        return (modifiers.contains(.command) ? "⌘" : "") + key
    }

    /// The SF Symbol of the sign of the key, for a key that a button shows
    /// as a glyph: Return, on the main button of the action bar (the
    /// prototype's corner-down-left; SF's "return" is larger than the sign
    /// holds). The other keys show their `sign` in words.
    var symbol: String? {
        self == .mainButton ? "arrow.turn.down.left" : nil
    }

    /// help gives the tooltip of a button with the sign of its key, in the
    /// prototype's form: "Ignore (⌘I)".
    func help(_ words: String) -> String {
        "\(words) (\(sign))"
    }
}

/// PanelKeyOwner is the control that draws the hidden button of a key.
enum PanelKeyOwner: CaseIterable {
    /// The root of the panel: the keys of the list and of the app.
    case root
    /// The action bar of the pane.
    case bar
    /// The note of an Ignore.
    case note
}

/// PanelKeyState is what the keys of the panel depend on. The root makes it
/// with the state of the list; the action bar adds what it shows (`bar`) and
/// the note of an Ignore its Undo (`note`), because each of those keys is a
/// hidden button of the control that it stands for.
public struct PanelKeyState: Equatable {
    /// The list draws a row that up and down can select (`panelKeyRows`).
    var hasRows = false
    /// The action bar has a main button.
    var mainButton = false
    /// The action bar shows "Ignore".
    var canIgnore = false
    /// The action bar shows "Check again" that takes a press (not the ring
    /// of a check that runs).
    var canCheck = false
    /// The note of an Ignore shows with its Undo.
    var canUndo = false
    var scanning = false
    /// The panel shows a notice and no scan can run.
    var notice = false
    /// The header offers the search (`panelHeaderOffer`).
    var canSearch = false
    /// The search field shows (`panelSearchShows`).
    var searchShows = false
    /// The search field has the focus.
    var searchFocused = false
    /// The list column shows the tab bar, or the Ignored list over a list
    /// of updates, which a tab key leaves for that tab, as the prototype's
    /// `tab()` does. All clear, the first scan, a notice and a list column
    /// with no list have no tab bar, also under the Ignored list.
    var tabs = false
    /// What the list column shows.
    var mode: PanelModel.Mode = .updates
    /// The status view shows in the pane (plan Task 11), which Escape
    /// closes.
    var statusShows = false
    /// Settings shows in the pane (R838), which Escape closes and which
    /// turns off the keys of the list and of an update (`isEnabled`).
    var settingsShows = false

    /// submits says whether Return in the focused search field presses the
    /// main button of the bar, through the field's submit: the path of
    /// Return while the field has the focus, when the hidden button is off
    /// (`PanelCommand.isEnabled`). It needs no rule for Settings: the
    /// search never shows with Settings (R838, point 2), and each reader
    /// (`panelSubmitRequest`, `panelSubmitPress`) also needs the search to
    /// show.
    var submits: Bool { mainButton && searchFocused }

    /// bar gives this state with the buttons of `actions`, the action bar
    /// that the pane draws: the one rule of what the bar offers
    /// (`panelActions`, `goneActions`), so a key has no second copy of it.
    /// The ring of a check that runs is no "Check again", and "Scanning…"
    /// is no main button (`takesPress`).
    func bar(_ actions: PanelActions) -> PanelKeyState {
        var state = self
        state.mainButton = actions.main?.takesPress ?? false
        state.canIgnore = actions.left.contains(.ignore)
        state.canCheck = actions.left.contains(.checkAgain)
        return state
    }

    /// note gives this state with the Undo of `note`, the note of an Ignore
    /// that shows: a note of a failure has no Undo.
    func note(_ note: IgnoreNote?) -> PanelKeyState {
        var state = self
        state.canUndo = note?.undo != nil
        return state
    }
}

/// panelKeyState gives the key state of the root: what the list column shows
/// (`list`, with the tab bar in the list of updates, and in the Ignored list
/// when the list under it, `under`, is the list of updates with its tabs,
/// which a tab key shows), what the header offers (`offer`), the rows of up
/// and down (`keyRows`), whether the search field shows and has the focus, a
/// running scan, a notice, and the mode of the list column. The parts of the
/// action bar and of the note are not known here; the bar and the note add
/// them (`bar`, `note`). `Presenter.panelSight` calls it.
func panelKeyState(
    list: PanelList, under: PanelList, offer: PanelHeaderOffer, keyRows: [PanelKeyRow], searchShows: Bool,
    searchFocused: Bool, scanning: Bool, notice: Bool, mode: PanelModel.Mode
) -> PanelKeyState {
    var state = PanelKeyState()
    state.hasRows = !keyRows.isEmpty
    state.scanning = scanning
    state.notice = notice
    state.canSearch = offer.search
    state.searchShows = searchShows
    state.searchFocused = searchFocused
    state.tabs =
        list == .updates || ((list == .ignored || list == .advisories || list == .networkList) && under == .updates)
    state.mode = mode
    return state
}

/// PanelKeyRow is one row that the keys up and down move through: its tab
/// and its ID, whether it is a result of the search (a step moves the
/// preview rather than the tab selection), and whether it is an advisory or
/// Network row.
struct PanelKeyRow: Equatable {
    let tab: UrgencyTab
    let id: Thing.ID
    var result = false
    var advisory = false
    var networkItem = false
}

/// panelKeyRows gives the rows that up and down move through, the rows that
/// the list draws and a person can select: the results of the search when it
/// shows a query (`search`), in their order, else the rows of the shown tab
/// (`rows`, with a held row at its place, `panelGroups`), or the grouped
/// advisory or Network rows. The Ignored list, whose rows
/// are not selectable (B13), the all clear list, the dim rows of the first
/// scan and a list column with no list give none, and so does a search that
/// found nothing, so up and down never move a selection that the person
/// cannot see.
func panelKeyRows(
    list: PanelList, search: PanelSearchList, tab: UrgencyTab, rows: [Thing.ID],
    advisoryRows: [Advisory.ID] = [], advisorySearch: AdvisorySearchList = .off,
    networkRows: [NetworkItem.ID] = []
) -> [PanelKeyRow] {
    switch list {
    case .updates:
        switch search {
        case .results(let groups):
            return groups.flatMap { group in group.ids.map { PanelKeyRow(tab: group.tab, id: $0, result: true) } }
        case .noMatch: return []
        case .off: return rows.map { PanelKeyRow(tab: tab, id: $0) }
        }
    case .advisories:
        switch advisorySearch {
        case .results:
            return advisorySearch.keys.map { PanelKeyRow(tab: tab, id: $0, result: true, advisory: true) }
        case .noMatch: return []
        case .off:
            return advisoryRows.map { PanelKeyRow(tab: tab, id: $0, advisory: true) }
        }
    case .networkList:
        return networkRows.map { PanelKeyRow(tab: tab, id: $0, networkItem: true) }
    case .ignored, .allClear, .placeholder, .none:
        return []
    }
}

/// panelStep gives the row that up or down selects in `rows`, from the
/// selected row `selection`, or nil when the key moves nothing: the row
/// above or below; nothing at the first row for up and at the last row for
/// down (the prototype stops there). With no row of `rows` selected and a
/// gone result at the place `gone` (its index in the rows before it left),
/// down gives the row at that place, the row that "Next" gives
/// (`PanelModel.moveOn`, the last row past the end), and up the row before
/// that place, so the arrows go on from where the person was. With neither
/// (the update that the pane keeps while its check runs), the first row, as
/// the prototype's `move` does. Any other key moves nothing.
func panelStep(_ command: PanelCommand, rows: [PanelKeyRow], selection: Thing.ID?, gone: Int? = nil) -> PanelKeyRow?
{
    let step: Int
    switch command {
    case .up: step = -1
    case .down: step = 1
    default: return nil
    }
    if let at = rows.firstIndex(where: { $0.id == selection }) {
        let next = at + step
        return rows.indices.contains(next) ? rows[next] : nil
    }
    guard let gone, !rows.isEmpty else { return rows.first }
    if step > 0 { return rows.indices.contains(gone) ? rows[gone] : rows.last }
    let before = min(gone, rows.count) - 1
    return before >= 0 ? rows[before] : nil
}

/// PanelSubmit is a press of Return in the focused search field: a request
/// to the action bar, which is in the other column, for its main button. It
/// names the pane at the press by its key (`row`, `panelSubmitKey`), so no
/// other bar answers it, and has a token, so a bar answers it at most once
/// (`PanelView` drops it when a bar answers it, at the next request, when the
/// key of the pane changes, `panelSubmitKept`, and when the search closes).
struct PanelSubmit: Equatable {
    let token: Int
    let row: PanelSubmitKey
}

/// PanelSubmitKey is the key by which a request of Return names a pane: the
/// row of a pane of an update, or the ID of the gone result that a pane
/// shows. The two kinds differ for one ID: when an update leaves while a
/// request for its pane is open (its bar had no main button, so it did not
/// answer), the key changes, and the request never presses "Next" of the
/// gone result.
enum PanelSubmitKey: Equatable {
    case row(Thing.ID)
    case gone(Thing.ID)
}

/// panelSubmitKey gives the key of `pane`: its row (`PaneSight.row`), else
/// the ID of the gone result that it shows, also of the Docker group with no
/// entry left. A gone result has no row, and its "Next" must take Return
/// too. Nil for a pane with no update and no gone result, which has no main
/// button.
func panelSubmitKey(_ pane: PaneSight) -> PanelSubmitKey? {
    if let row = pane.row { return .row(row) }
    switch pane.shown {
    case .gone(let id), .noDockerEntryLeft(let id, _): return .gone(id)
    default: return nil
    }
}

/// panelSubmitRequest gives the request of a Return in the field of the
/// search with `token`, or nil: the field sends it only while it has the
/// focus and the search shows, for the key of the pane (`panelSubmitKey`).
/// `sight` must be made at the press, from the model as it is then, not the
/// sight of the last draw: a letter typed just before Return changes the
/// preview before the panel draws again, and the request must name the pane
/// that the next draw shows.
func panelSubmitRequest(sight: PanelSight, token: Int) -> PanelSubmit? {
    guard sight.keys.searchFocused, sight.searchShows, let key = panelSubmitKey(sight.pane) else { return nil }
    return PanelSubmit(token: token, row: key)
}

/// panelSubmitKept gives the open request to keep when the key of the pane
/// changes to `key`, or nil: only a request that names the new pane stays,
/// so a request that no bar answered never acts later, when the person comes
/// back to its pane (a backspace, an arrow key).
func panelSubmitKept(_ request: PanelSubmit?, key: PanelSubmitKey?) -> PanelSubmit? {
    request?.row == key ? request : nil
}

/// panelSubmitPress gives the press that the action bar of the pane with the
/// key `row` (`panelSubmitKey`), with the main button `main` and the key
/// state `keys` (the root's with the bar's part), runs for the request
/// `request`, or nil: only the bar of the pane that the request names, only
/// with a main button, and only while the search shows and the field has the
/// focus (`PanelKeyState.submits`), so a request that comes after the search
/// closed, or that a bar of another pane sees, presses nothing. A request
/// that no bar answers goes when the pane changes (`panelSubmitKept`).
func panelSubmitPress(
    _ request: PanelSubmit?, row: PanelSubmitKey?, keys: PanelKeyState, main: PanelMainButton?
) -> PanelBarPress? {
    guard let request, request.row == row, keys.submits, keys.searchShows, let main else { return nil }
    return PanelBarPress(main: main)
}
