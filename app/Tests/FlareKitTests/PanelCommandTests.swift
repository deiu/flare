import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The keys of the two-part panel (plan of the two-part panel, Task 8; M22,
// B9, B11). A key that fires in the wrong place acts on something that the
// person does not see, so each rule of `PanelCommand.isEnabled` is a row, and
// so are the rules that make the key state from what the panel draws. The
// key and the modifiers are the contract; the words of a hidden button are
// not.

// The table of M22: the arrows, Return, 1 2 3 and `/` with no modifier,
// the commands of a Mac app with ⌘, and Escape. The sign of each key,
// which the tooltips and the menu show, names the same key.
@Test func eachKeyHasItsCommand() {
    let want: [(PanelCommand, KeyEquivalent, EventModifiers, String)] = [
        (.up, .upArrow, [], "↑"),
        (.down, .downArrow, [], "↓"),
        (.mainButton, .return, [], "↩"),
        (.tab1, "1", [], "1"),
        (.tab2, "2", [], "2"),
        (.tab3, "3", [], "3"),
        (.search, "/", [], "/"),
        (.find, "f", .command, "⌘F"),
        (.ignore, "i", .command, "⌘I"),
        (.checkAgain, "k", .command, "⌘K"),
        (.undo, "z", .command, "⌘Z"),
        (.scanNow, "r", .command, "⌘R"),
        (.settings, ",", .command, "⌘,"),
        (.quit, "q", .command, "⌘Q"),
        (.escape, .escape, [], "⎋"),
    ]
    #expect(want.count == PanelCommand.allCases.count)
    for (command, key, modifiers, sign) in want {
        #expect(command.key == key, "\(command)")
        #expect(command.modifiers == modifiers, "\(command)")
        #expect(command.sign == sign, "\(command)")
    }
    #expect(PanelCommand.tab1.tab == .urgent && PanelCommand.tab2.tab == .high && PanelCommand.tab3.tab == .low)
}

/// state gives the key state of the list of a tab with rows, the tab bar,
/// the search offered and nothing else; a row changes what it is about.
private func state(_ change: (inout PanelKeyState) -> Void = { _ in }) -> PanelKeyState {
    var state = PanelKeyState()
    state.hasRows = true
    state.tabs = true
    state.canSearch = true
    change(&state)
    return state
}

@MainActor
@Test(arguments: [
    "up and down need rows",
    "Return needs a main button",
    "the tabs need the tab bar or the Ignored list",
    "the focused field takes 1 2 3, /, ⌘I, ⌘K and ⌘Z",
    "the focused field leaves up, down, Return, Escape and the ⌘ keys of the app",
    "/ opens the search, ⌘F also focuses it",
    "the search needs the search of the header",
    "⌘I and ⌘K need their button in the bar",
    "the bar of the Docker group has no ⌘I",
    "⌘Z needs the Undo of the note",
    "⌘R not while scanning or with a notice",
    "⌘, and ⌘Q always",
    "the bar of the status view: Return is Scan Now, never Scanning",
    "Settings: the keys of the list and of an update are off, also Return of Done",
    "Escape: the search, then the status view, then the Ignored list, else the panel",
])
func eachKeyWorksOnlyWhereItCan(row: String) throws {
    switch row {
    case "up and down need rows":
        for command in [PanelCommand.up, .down] {
            #expect(command.isEnabled(state()), "\(command)")
            #expect(!command.isEnabled(state { $0.hasRows = false }), "\(command)")
        }
    case "Return needs a main button":
        #expect(!PanelCommand.mainButton.isEnabled(state()))
        #expect(PanelCommand.mainButton.isEnabled(state { $0.mainButton = true }))
        #expect(!state { $0.mainButton = true }.submits)
        // Return acts in the focused field too (B9), by one path only:
        // the field's submit, while the hidden button is off.
        let focused = state { $0.mainButton = true; $0.searchFocused = true }
        #expect(!PanelCommand.mainButton.isEnabled(focused))
        #expect(focused.submits)
        #expect(!state { $0.searchFocused = true }.submits)
    case "the tabs need the tab bar or the Ignored list":
        for command in [PanelCommand.tab1, .tab2, .tab3] {
            #expect(command.isEnabled(state()), "\(command)")
            #expect(!command.isEnabled(state { $0.tabs = false }), "\(command)")
        }
    case "the focused field takes 1 2 3, /, ⌘I, ⌘K and ⌘Z":
        let open = state { $0.canIgnore = true; $0.canCheck = true; $0.canUndo = true }
        var focused = open
        focused.searchFocused = true
        focused.searchShows = true
        var shownNotFocused = open
        shownNotFocused.searchShows = true
        for command in [PanelCommand.tab1, .tab2, .tab3, .ignore, .checkAgain, .undo] {
            #expect(command.isEnabled(shownNotFocused), "\(command)")
            #expect(!command.isEnabled(focused), "\(command)")
        }
        var unfocused = open
        unfocused.searchFocused = false
        #expect(PanelCommand.search.isEnabled(unfocused))
        unfocused.searchFocused = true
        #expect(!PanelCommand.search.isEnabled(unfocused))
    case "the focused field leaves up, down, Return, Escape and the ⌘ keys of the app":
        let focused = state { $0.mainButton = true; $0.searchShows = true; $0.searchFocused = true }
        for command in [PanelCommand.up, .down, .escape, .find, .scanNow, .settings, .quit] {
            #expect(command.isEnabled(focused), "\(command)")
        }
        #expect(focused.submits)
    case "/ opens the search, ⌘F also focuses it":
        #expect(PanelCommand.search.isEnabled(state()))
        #expect(PanelCommand.find.isEnabled(state()))
        #expect(!PanelCommand.search.isEnabled(state { $0.searchShows = true }))
        #expect(PanelCommand.find.isEnabled(state { $0.searchShows = true }))
    case "the search needs the search of the header":
        for command in [PanelCommand.search, .find] {
            #expect(!command.isEnabled(state { $0.canSearch = false }), "\(command)")
        }
    case "⌘I and ⌘K need their button in the bar":
        // The bar's buttons are the one rule: a bar with them turns the
        // keys on, the ring of a check that runs is no "Check again",
        // and a bar of only "Next" (a held fixed result) turns both off.
        let full = state().bar(PanelActions(left: [.ignore, .checkAgain], main: .end(.copyPrompt)))
        #expect(PanelCommand.ignore.isEnabled(full))
        #expect(PanelCommand.checkAgain.isEnabled(full))
        #expect(PanelCommand.mainButton.isEnabled(full))
        let checking = state().bar(PanelActions(left: [.ignore, .checking(turns: true)], main: nil))
        #expect(PanelCommand.ignore.isEnabled(checking))
        #expect(!PanelCommand.checkAgain.isEnabled(checking))
        #expect(!PanelCommand.mainButton.isEnabled(checking))
        let next = state { $0.canIgnore = true; $0.canCheck = true }.bar(PanelActions(left: [], main: .next))
        #expect(!PanelCommand.ignore.isEnabled(next))
        #expect(!PanelCommand.checkAgain.isEnabled(next))
        #expect(PanelCommand.mainButton.isEnabled(next))
        // A gone result offers "Check again" with no "Ignore".
        let gone = state().bar(PanelActions(left: [.checkAgain, .showAgain], main: .next))
        #expect(!PanelCommand.ignore.isEnabled(gone))
        #expect(PanelCommand.checkAgain.isEnabled(gone))
    case "the bar of the Docker group has no ⌘I":
        // B11: the group has no "Ignore" (M2), and ⌘K checks its main
        // entry, as the bar's "Check again" does.
        let group = try #require(try searchPresenter().thing("docker"))
        let bar = panelActions(
            thing: group, check: nil, canIgnore: true, canCheck: true, end: .copyPrompt, reduceMotion: true)
        #expect(!PanelCommand.ignore.isEnabled(state().bar(bar)))
        #expect(PanelCommand.checkAgain.isEnabled(state().bar(bar)))
    case "⌘Z needs the Undo of the note":
        #expect(!PanelCommand.undo.isEnabled(state().note(nil)))
        #expect(PanelCommand.undo.isEnabled(state().note(IgnoreNote(text: "Example ignored", undo: "a"))))
        // A note of a failure has no Undo.
        #expect(!PanelCommand.undo.isEnabled(state().note(IgnoreNote(text: "It did not work", undo: nil))))
    case "⌘R not while scanning or with a notice":
        #expect(PanelCommand.scanNow.isEnabled(state()))
        #expect(!PanelCommand.scanNow.isEnabled(state { $0.scanning = true }))
        #expect(!PanelCommand.scanNow.isEnabled(state { $0.notice = true }))
    case "⌘, and ⌘Q always":
        let nothing = PanelKeyState()
        var everything = state { $0.scanning = true; $0.notice = true; $0.searchFocused = true }
        everything.mode = .ignored
        for command in [PanelCommand.settings, .quit] {
            #expect(command.isEnabled(nothing) && command.isEnabled(everything), "\(command)")
        }
    case "the bar of the status view: Return is Scan Now, never Scanning":
        // Plan Task 11: the bar has no "Ignore" and no "Check again", so ⌘I
        // and ⌘K are off; Return presses "Scan Now", and "Scanning…" takes
        // no press, as the ring of a check takes none.
        let offered = state().bar(statusBar(offers: true, scanning: false, notice: false, reduceMotion: false))
        #expect(PanelCommand.mainButton.isEnabled(offered))
        #expect(!PanelCommand.ignore.isEnabled(offered) && !PanelCommand.checkAgain.isEnabled(offered))
        let scanning = state().bar(statusBar(offers: true, scanning: true, notice: false, reduceMotion: false))
        #expect(!PanelCommand.mainButton.isEnabled(scanning))
        let none = state().bar(statusBar(offers: false, scanning: false, notice: false, reduceMotion: false))
        #expect(!PanelCommand.mainButton.isEnabled(none))
    case "Settings: the keys of the list and of an update are off, also Return of Done":
        // R838, point 5: the time field of General takes digits, arrows and
        // Return, and the pane shows no update. The state has every part
        // that would turn a key on, so only Settings turns it off; the same
        // state with no Settings has each key on.
        let settings = settingsBar
        #expect(settings.main?.takesPress == true)
        func full(_ shows: Bool) -> PanelKeyState {
            var keys = state { $0.settingsShows = shows }.bar(settings)
            keys.canIgnore = true
            keys.canCheck = true
            return keys.note(IgnoreNote(text: "Example ignored", undo: "a"))
        }
        let off: [PanelCommand] = [.up, .down, .tab1, .tab2, .tab3, .search, .mainButton, .ignore, .checkAgain]
        let on: [PanelCommand] = [.find, .scanNow, .settings, .quit, .undo, .escape]
        #expect(Set(off + on) == Set(PanelCommand.allCases))
        for command in off {
            #expect(!command.isEnabled(full(true)), "\(command)")
            #expect(command.isEnabled(full(false)), "\(command)")
        }
        for command in on {
            #expect(command.isEnabled(full(true)), "\(command)")
        }
        // "Done" shows no sign of Return, and its tooltip names Escape.
        #expect(settings.main?.showsReturnSign == false)
        #expect(PanelMainButton.scanNow.showsReturnSign)
        #expect(SettingsDoneWords.help.contains(PanelCommand.escape.sign))
    default:
        // With nothing to leave the key is off, so the panel takes it
        // and closes, as today (`MenuPanel.cancelOperation`).
        #expect(!PanelCommand.escape.isEnabled(state()))
        #expect(PanelCommand.escape.isEnabled(state { $0.searchShows = true }))
        #expect(PanelCommand.escape.isEnabled(state { $0.statusShows = true }))
        #expect(PanelCommand.escape.isEnabled(state { $0.settingsShows = true }))
        #expect(PanelCommand.escape.isEnabled(state { $0.mode = .ignored }))
    }
}

// The order of Escape (M22, R838 point 4): the search, then Settings, then
// the status view, then the Ignored list. The model never shows two looks,
// so the key states here claim more than one at a time, and each press must
// close only the first in the order.
@MainActor
@Test func escapeClosesTheSearchThenSettingsThenTheStatusViewThenTheIgnoredList() {
    let model = PanelModel()
    model.showIgnored()
    model.openSettings(tab: nil)
    var keys = PanelKeyState()
    keys.mode = .ignored
    keys.statusShows = true
    keys.settingsShows = true
    keys.searchShows = true
    // The search goes first: Settings stays.
    pressEscape(keys: keys, model: model)
    #expect(model.settings != nil)
    keys.searchShows = false
    pressEscape(keys: keys, model: model)
    #expect(model.settings == nil && model.mode == .ignored)
    model.openStatus(at: .top)
    keys.settingsShows = false
    pressEscape(keys: keys, model: model)
    #expect(model.status == nil && model.mode == .ignored)
    keys.statusShows = false
    pressEscape(keys: keys, model: model)
    #expect(model.mode == .updates)
}

// The root makes the key state from what the list column draws: the tab
// keys in the list of updates, and in the Ignored list over a list of
// updates, which a tab key shows as the prototype's `tab()` does; none
// where the list column, or the list under the Ignored list, has no tab
// bar; rows only when up and down have one to select.
@Test(arguments: ["tab bar", "rows"])
func theKeyStateComesFromTheList(row: String) {
    let offer = PanelHeaderOffer(search: true, scan: true, ignored: false)
    let one = [PanelKeyRow(tab: .urgent, id: "a")]
    func keys(_ list: PanelList, under: PanelList = .updates, rows: [PanelKeyRow] = one) -> PanelKeyState {
        panelKeyState(
            list: list, under: under, offer: offer, keyRows: rows, searchShows: false, searchFocused: false,
            scanning: false, notice: false, mode: list == .ignored ? .ignored : .updates)
    }
    switch row {
    case "tab bar":
        #expect(keys(.updates).tabs)
        #expect(keys(.ignored).tabs)
        for list in [PanelList.allClear, .placeholder, .none] {
            #expect(!keys(list, under: list).tabs, "\(list)")
            // The Ignored list over a list with no tabs: a tab key would
            // show nothing.
            #expect(!keys(.ignored, under: list).tabs, "\(list)")
        }
    default:
        #expect(keys(.updates).hasRows)
        #expect(!keys(.updates, rows: []).hasRows)
    }
}

// Up and down move in the rows that the list draws: the rows of the tab
// with a held row at its place, or the results of the search across the
// tabs; none where the list has no row that a person can select.
@Test(arguments: [
    "the rows of the tab", "the results of the search", "a search with no match", "a list with no rows to select",
])
func upAndDownMoveInTheRowsThatTheListDraws(row: String) {
    let results: [(tab: UrgencyTab, ids: [Thing.ID])] = [(.urgent, ["a"]), (.high, ["h1", "h2"])]
    switch row {
    case "the rows of the tab":
        let rows = panelKeyRows(list: .updates, search: .off, tab: .high, rows: ["h1", "h2"])
        #expect(rows == [PanelKeyRow(tab: .high, id: "h1"), PanelKeyRow(tab: .high, id: "h2")])
    case "the results of the search":
        let rows = panelKeyRows(list: .updates, search: .results(results), tab: .low, rows: ["l1"])
        #expect(rows.map(\.id) == ["a", "h1", "h2"])
        #expect(rows.map(\.tab) == [.urgent, .high, .high])
    case "a search with no match":
        #expect(panelKeyRows(list: .updates, search: .noMatch(total: 3), tab: .urgent, rows: ["a"]).isEmpty)
    default:
        for list in [PanelList.ignored, .allClear, .placeholder, .none] {
            #expect(panelKeyRows(list: list, search: .off, tab: .urgent, rows: ["a"]).isEmpty, "\(list)")
        }
    }
}

// Return in the focused search field is a request that names the pane at
// the press by its key: only the bar of that pane answers it, only with
// a main button, and only while the search shows and the field has the
// focus.
@Test(arguments: ["the bar of its row", "the bar of another row", "no main button", "the search closed", "no request"])
func aReturnOfTheFieldIsAnsweredOnlyByTheBarOfItsRow(row: String) {
    var keys = PanelKeyState()
    keys.mainButton = true
    keys.searchShows = true
    keys.searchFocused = true
    let request = PanelSubmit(token: 1, row: .row("a"))
    let main = PanelMainButton.end(.copyPrompt)
    switch row {
    case "the bar of its row":
        #expect(panelSubmitPress(request, row: .row("a"), keys: keys, main: main) == .end)
        #expect(panelSubmitPress(request, row: .row("a"), keys: keys, main: .next) == .next)
    case "the bar of another row":
        #expect(panelSubmitPress(request, row: .row("b"), keys: keys, main: main) == nil)
        #expect(panelSubmitPress(request, row: nil, keys: keys, main: main) == nil)
    case "no main button":
        #expect(panelSubmitPress(request, row: .row("a"), keys: keys, main: nil) == nil)
    case "the search closed":
        keys.searchShows = false
        #expect(panelSubmitPress(request, row: .row("a"), keys: keys, main: main) == nil)
    default:
        #expect(panelSubmitPress(nil, row: .row("a"), keys: keys, main: main) == nil)
    }
}

// A request names the pane by its key: the marked row, else the ID of
// the gone result that the pane shows, whose "Next" takes Return too; a
// pane with no update and no gone result has none. When the key changes,
// only a request that names the new pane stays.
@Test(arguments: [
    "a row", "a gone result", "no Docker entry left", "an empty tab", "an update and its gone result",
    "the pane changed",
])
func aRequestNamesThePaneByItsKey(row: String) {
    func pane(_ shown: PaneShown, selection: Thing.ID? = nil) -> PaneSight {
        PaneSight(tab: .urgent, rows: [], selection: selection, held: nil, shown: shown, preview: nil)
    }
    let request = PanelSubmit(token: 1, row: .row("a"))
    switch row {
    case "a row":
        #expect(panelSubmitKey(pane(.nothing, selection: "a")) == .row("a"))
    case "a gone result":
        #expect(panelSubmitKey(pane(.gone("a"))) == .gone("a"))
    case "no Docker entry left":
        #expect(panelSubmitKey(pane(.noDockerEntryLeft("a", gone: true))) == .gone("a"))
    case "an empty tab":
        #expect(panelSubmitKey(pane(.empty(.urgent))) == nil)
    case "an update and its gone result":
        // A request that the bar of the update did not answer (no main
        // button) must not press "Next" of its gone result later.
        #expect(panelSubmitKey(pane(.gone("a"))) != panelSubmitKey(pane(.nothing, selection: "a")))
    default:
        #expect(panelSubmitKept(request, key: .row("a")) == request)
        #expect(panelSubmitKept(request, key: .gone("a")) == nil)
        #expect(panelSubmitKept(request, key: .row("b")) == nil)
        #expect(panelSubmitKept(request, key: nil) == nil)
    }
}

// The step of up and down: the next row, nothing at the edge, from a gone
// result the row that "Next" gives (down) or the row before its place
// (up), and the first row when no row of the list is selected and no gone
// result shows (the update that the pane keeps while its check runs).
@Test(arguments: [
    "down", "up", "at the edges", "no selected row", "from a gone result", "from a gone last row", "no rows",
    "another key",
])
func eachArrowStepsOneRow(row: String) {
    let rows = ["a", "b", "c"].map { PanelKeyRow(tab: .urgent, id: $0) }
    switch row {
    case "from a gone result":
        // The gone row was at place 1, between a and b.
        #expect(panelStep(.down, rows: rows, selection: nil, gone: 1)?.id == "b")
        #expect(panelStep(.up, rows: rows, selection: nil, gone: 1)?.id == "a")
        #expect(panelStep(.up, rows: rows, selection: nil, gone: 0) == nil)
        #expect(panelStep(.down, rows: rows, selection: nil, gone: 0)?.id == "a")
    case "from a gone last row":
        // The gone row was the last of four: "Next" gives the last row.
        #expect(panelStep(.down, rows: rows, selection: nil, gone: 3)?.id == "c")
        #expect(panelStep(.up, rows: rows, selection: nil, gone: 3)?.id == "c")
    case "down": #expect(panelStep(.down, rows: rows, selection: "a")?.id == "b")
    case "up": #expect(panelStep(.up, rows: rows, selection: "c")?.id == "b")
    case "at the edges":
        #expect(panelStep(.up, rows: rows, selection: "a") == nil)
        #expect(panelStep(.down, rows: rows, selection: "c") == nil)
    case "no selected row":
        #expect(panelStep(.down, rows: rows, selection: nil)?.id == "a")
        #expect(panelStep(.up, rows: rows, selection: "gone")?.id == "a")
    case "no rows": #expect(panelStep(.down, rows: [], selection: "a") == nil)
    default: #expect(panelStep(.mainButton, rows: rows, selection: "a") == nil)
    }
}
