import Foundation

// The presses of the pane that act on the selection and on a controller
// (plan of the two-part panel, Tasks 4 and 8; M13, M16, R808, R810), the
// keys and the search of the panel (Task 8, B10, M22), and the click on a
// notification (Task 9, M15). Each
// press is one function that the pane, its keys and the tests all call, so a
// test proves the order of its steps: the model learns of the press before
// the controller acts, because the app applies the output before a check or
// an ignore ends. Each press that waits for a controller and can move the selection (a
// "Check again", Ignore, Undo, an entry's "Check again" or Ignore) settles
// the model itself when the controller is done, so the end state does not
// depend on whether the view settled first; "Next" of a held result settles
// as it moves on (`moveOnFromHeld`). "Next" of a gone result
// (`PanelModel.moveOn`) waits for nothing and changes no rows, and "Show
// again" selects no row, so the settle of the view at the next screen is
// enough for them. Each press on the shown update first
// makes its row the person's choice (`claim`, R810, each press claims its
// row). The rows and the held result after the wait are read from the
// presenter and the controller, never from the view, because the press
// outlives the view that started it (a tab change, a close of the panel).

/// PanelCheckTarget is what one press of "Check again" in the pane checks.
struct PanelCheckTarget {
    /// The thing of the pane, which `CheckController.check` takes.
    let thing: Thing
    /// The Docker group of the thing, whose main entry the check runs on.
    let group: ShownDockerGroup?
    /// The tab of the press, which holds the result.
    let tab: UrgencyTab
    /// The selected row of the list at the press: the group row for the
    /// Docker group.
    let row: Thing.ID
    /// The ID that the check runs on: the main entry of the Docker group,
    /// else the thing.
    let checked: Thing.ID
    /// The time of the part of the output that showed the checked thing
    /// (R674), or the distant past with no output.
    let shownAt: Date
}

/// panelCheckTarget gives the target of a press of "Check again" on `thing`,
/// as the old card ran it: the check of the Docker group runs on its main entry,
/// with the time of the part of the output that showed that entry (R674).
func panelCheckTarget(
    thing: Thing, row: Thing.ID, tab: UrgencyTab, group: ShownDockerGroup?, output: ScanOutput?
) -> PanelCheckTarget {
    let target = group?.main ?? thing
    return PanelCheckTarget(
        thing: thing, group: group, tab: tab, row: row, checked: target.id,
        shownAt: output?.partTime(of: target.kind) ?? .distantPast)
}

/// panelOutputRows gives the rows of each tab as the output lists them,
/// without the row of a held result: the rows that `PanelModel.settle`
/// takes (R810).
@MainActor
func panelOutputRows(_ presenter: Presenter) -> [UrgencyTab: [Thing.ID]] {
    presenter.panelRows(held: nil, presses: [:])
}

/// settlePanel fits the selection of each tab to the rows that the output
/// lists, the one settle of the panel: `PanelView` calls it at each new
/// screen and at each open, and the presses when they end. While the search
/// is open, it also pins the preview: when the pick is nil (the words found
/// nothing when they were typed) or no longer a result (a scan took the
/// picked update out), the pick becomes the result that the preview shows
/// now, the first result (`panelPreview`), or nil when there is none. A
/// preview with no pick is the first result, so a later scan that adds a
/// result above it would move the preview and the pane with no step of the
/// person (R813, point 6); a later scan that lists the old pick again does
/// not bring it back either.
@MainActor
func settlePanel(_ model: PanelModel, presenter: Presenter) {
    model.settle(rows: panelOutputRows(presenter))
    model.settleAdvisories(presenter.advisoryKeys)
    model.settleNetwork(presenter.networkKeys)
    if let search = model.search {
        let preview: String?
        if model.mode == .advisories {
            preview = advisoryPreview(search.pick, in: advisorySearchList(search.query, advisories: presenter.advisories))
        } else {
            preview = panelPreview(search.pick, in: presenter.panelSearchList(search.query))?.id
        }
        if preview != search.pick { model.pickResult(preview) }
    }
}

/// PanelClickTarget is what a click on a notification of one update shows in
/// the panel (M15, `Presenter.panelClickTarget`).
enum PanelClickTarget: Equatable {
    /// A row that `tab` lists: the update, or the Docker group that shows
    /// the clicked entry, which then opens (`entry`). An entry that the
    /// group lists but does not show (put aside until tomorrow,
    /// `tomorrowUntil`) gives the group with no entry, so the pane opens on
    /// its main entry and never claims to show an entry that it does not
    /// draw.
    case row(Thing.ID, tab: UrgencyTab, entry: Thing.ID?)
    /// An update or a Docker group that the output lists but that no tab
    /// shows, because it is put aside until tomorrow (`Presenter.screen(for:pending:now:)`): its
    /// tab, with no change of the selection. It did not leave, so a gone
    /// result would say that Flare has no proof of a fix, and the panel never
    /// shows an update that the person or their agent put aside.
    case tab(UrgencyTab)
    /// An update that the person ignored and no scan applied yet: the
    /// Ignored list, where its row has "Show again". Its gone result would
    /// say that Flare has no proof of a fix, which is not why it left.
    case ignored
    /// The gone result of the row in `tab`: the update that the output no
    /// longer lists, or the Docker group that the output lists with the entry
    /// but that has no entry left to show (`noDockerEntryLeft`), which its
    /// pane says.
    case gone(Thing.ID, tab: UrgencyTab)
}

extension Presenter {
    /// panelClickTarget decides what a click on a notification of `id`
    /// shows (M15). The row of an entry of the Docker group is the group
    /// (R810, point 10). A row is listed when the output lists it in a tab,
    /// as the settle sees the rows (`panelOutputRows`). The tab of a gone
    /// result is the tab of the update as the app last saw it (the output, or
    /// the item that a scan dropped, `lastShown`), or the tab of the group row
    /// for an entry that left the group, else the shown tab, for a click that
    /// launched Flare on an update that its first output no longer lists.
    func panelClickTarget(_ id: Thing.ID) -> PanelClickTarget {
        if pendingIgnores.contains(where: { $0.thingID == id && $0.state.hidesThing }) { return .ignored }
        let row = panelRow(of: id)
        let lists = panelOutputRows(self)
        if let tab = UrgencyTab.allCases.first(where: { lists[$0]?.contains(row) == true }) {
            let shown = row != id && dockerGroup(row)?.entries.contains { $0.id == id } == true
            return .row(row, tab: tab, entry: shown ? id : nil)
        }
        // A Docker group that the output lists but no tab shows is put aside
        // as a whole, unless no entry of it is left to show, which its gone
        // pane says (`noDockerEntryLeft`).
        if let listed = thing(row), !noDockerEntryLeft(row) {
            return .tab(UrgencyTab.of(when: listed.when))
        }
        let known = thing(row) ?? lastShown(row)?.thing
        // An entry that left the Docker group was seen in the pane of the
        // group, so its gone result shows in the tab of the group row, and
        // "Next" goes back there; the tab of its own urgency can be a tab
        // that does not list the group.
        if known?.kind == "docker_entry",
            let tab = UrgencyTab.allCases.first(where: { tab in
                lists[tab]?.contains { thing($0)?.kind == dockerGroupKind } == true
            })
        {
            return .gone(row, tab: tab)
        }
        return .gone(row, tab: known.map { UrgencyTab.of(when: $0.when) } ?? shownTab)
    }
}

/// settleAndShow is the settle of the panel view, at each open, each change
/// of the rows that the output lists, each click on a notification and each
/// change of the gate below (`panelShowsGone`): `settlePanel`, then the
/// click that waits (`PanelModel.show(thing:)`, M15). The click resolves
/// after the settle, so it wins over the first row that the settle gives a
/// tab at the first open (O2). It waits while the screen shows no results of
/// a scan (the first scan, an engine that needs an update), because a click
/// that launches Flare comes before the first output, and "not listed" would
/// then be a guess; an all clear output ends the wait with no change of the
/// rows, so the change of the gate is a trigger too. It is a step of the
/// person: the tab changes through `pressTab` (which ends a held result,
/// closes the search and leaves the Ignored list) and the row through
/// `pressRow`, so R810 holds as for a click on the tab bar and on the row. An
/// entry of the Docker group selects the group row first, then opens the
/// entry, or the main entry for an entry that the group does not show, and
/// asks the pane to scroll it into sight (`revealEntry`); a gone update shows
/// its gone result with no row (`clickGone`); an update that the person
/// ignored shows the Ignored list; an update that is put aside until
/// tomorrow shows only its tab.
@MainActor
func settleAndShow(model: PanelModel, checks: CheckController?, presenter: Presenter) {
    settlePanel(model, presenter: presenter)
    guard model.clicked != nil, panelShowsGone(presenter.screen.state), let id = model.takeClick() else { return }
    // The person can open the status view or Settings between the click
    // and this settle; the click asks the pane for its update, so the look
    // closes for every target, also the Ignored list, which changes no pane
    // by itself (R838, point 4).
    model.closeStatus()
    model.closeSettings()
    switch presenter.panelClickTarget(id) {
    case .row(let row, let tab, let entry):
        pressTab(tab, model: model, checks: checks, presenter: presenter)
        pressRow(row, tab: tab, model: model, checks: checks, presenter: presenter)
        // The row of an entry is its Docker group. An entry that the group
        // does not show opens the main entry, so an entry that the person
        // opened before does not stay open under a click on another one.
        if row != id { model.revealEntry(entry.map { .entry($0) } ?? .main, of: row) }
    case .ignored:
        model.showIgnored()
    case .tab(let tab):
        pressTab(tab, model: model, checks: checks, presenter: presenter)
    case .gone(let row, let tab):
        pressTab(tab, model: model, checks: checks, presenter: presenter)
        model.clickGone(row, in: tab)
    }
}

/// pressCheckAgain is the whole press of "Check again" in the action bar:
/// the row becomes the person's choice and the model keeps the press
/// (`checkStarted`), the check runs and holds its result with the tab of the
/// press, then the press settles the model on the rows of the output. A
/// result under a new ID selects the row of the new ID (`renamed`, R810, a
/// result under a new ID): the held result names it, and with no hold the
/// rule of the check itself finds it (`checkOutcome`, R474), so
/// `CheckController` needs no accessor. When no result is held, of this check
/// or of another one, and the person's selection followed the update to
/// another tab, the shown tab moves with it (`panelTabAfterPress`), as a tab
/// choice (`tabChosen`).
@MainActor
func pressCheckAgain(
    _ target: PanelCheckTarget, model: PanelModel, checks: CheckController, presenter: Presenter
) async {
    // The bar shows the ring while the check runs, and the controller refuses
    // a second check; a second press must not count a second check.
    if checks.state(for: target.checked)?.isChecking == true { return }
    model.claim(target.row)
    let token = model.checkStarted(
        tab: target.tab, row: target.row, checked: target.checked,
        keepsTab: target.tab == panelShownTab(model: model, checks: checks, presenter: presenter),
        held: checks.held, shown: target.thing)
    await checks.check(
        target.thing, shownAt: target.shownAt, tab: target.tab, group: target.group,
        after: { presenter.dockerGroup(target.thing.id) })
    // No other job of the main actor runs between the end of the check and
    // this line: the controller sets its held result and returns with no
    // wait, so a click cannot come in between.
    let run = model.checkStopped(token)
    let rows = panelOutputRows(presenter)
    let held = checks.held.flatMap { $0.tab == target.tab && $0.snapshot.id == target.checked ? $0 : nil }
    var row = target.row
    // The group row stays the row of a check of its main entry (R811 point
    // 9), so only a thing that is its own row can come back under a new ID.
    if target.row == target.checked,
        let new = held?.id
            ?? presenter.output.flatMap({
                checkOutcome(before: target.thing, shownAt: target.shownAt, result: .output($0)).shownID
            })
    {
        model.renamed(target.row, to: new, in: target.tab, rows: rows)
        row = new
    } else {
        model.settle(rows: rows)
    }
    if let tab = panelTabAfterPress(
        run: run, held: checks.held != nil, mode: model.mode, followedTo: model.followed(row, from: target.tab))
    {
        // The move is a tab choice (R810, point 12), so another check that
        // still runs no longer keeps the tab of the press over it.
        model.tabChosen()
        presenter.chooseTab(tab)
    }
}

/// panelShownTab gives the tab that the panel shows (`panelTab`), from the
/// model, the held result and the presenter.
@MainActor
func panelShownTab(model: PanelModel, checks: CheckController?, presenter: Presenter) -> UrgencyTab {
    panelTab(held: checks?.held, shown: presenter.shownTab, kept: model.keptTab)
}

/// panelTabAfterPress gives the tab that the panel shows after a check of
/// the person (`run`, as it was at its end) moved its update out of the tab
/// of the press, or nil. The tab moves only when no result is held (`held`,
/// of this check or of another one: the panel shows the tab of a held result,
/// `cardTab`, so a move would only change the tab behind it), the list column
/// shows the updates and not the Ignored list, the person neither selected
/// another row of the tab of the press nor ignored the update (`keepsPane`)
/// nor chose a tab (`keepsTab`) while the check ran, and the settle moved the person's
/// selection of the update to another tab (`followedTo`,
/// `PanelModel.followed`), never for a row that the model selects there by
/// chance. The person then sees the update and the result of their press in
/// its new tab; there are no words of today for a gone result that says
/// "moved". The presenter keeps the tab as a choice (R542) until a new thing
/// comes to a more urgent tab.
func panelTabAfterPress(
    run: PanelModel.PanelRun?, held: Bool, mode: PanelModel.Mode, followedTo: UrgencyTab?
) -> UrgencyTab? {
    guard let run, !held, mode == .updates, run.keepsPane, run.keepsTab else { return nil }
    return followedTo
}

/// pressTab is a click on a tab of the tab bar, the keys 1, 2 and 3, a click
/// on the way out of an empty tab, a notification that names a tab, or the
/// commit of a preview of the search: a step of the person, so it ends a held
/// check result, as the tab bar of the old popover did, and no running check
/// keeps its tab any more (`PanelModel.tabChosen`). It closes the status
/// view, Settings and the search and leaves the Ignored list, as a tab does
/// in the prototype (`tab()`): the person asks for the list of that tab
/// (R838, point 4).
@MainActor
func pressTab(_ tab: UrgencyTab, model: PanelModel, checks: CheckController?, presenter: Presenter) {
    model.closeStatus()
    model.closeSettings()
    model.closeSearch()
    model.showUpdates()
    checks?.dismissHeld()
    model.tabChosen()
    presenter.chooseTab(tab)
}

/// pressSearchButton is a click on the search button of the header: it
/// opens the search, and closes it while its field shows (`sight`), as in
/// the prototype.
@MainActor
func pressSearchButton(sight: PanelSight, model: PanelModel) {
    if sight.searchShows {
        model.closeSearch()
    } else {
        model.openSearch()
    }
}

@MainActor
func pressAdvisories(selecting key: Advisory.ID? = nil, model: PanelModel, checks: CheckController?) {
    checks?.dismissHeld()
    model.showAdvisories(selecting: key)
}

@MainActor
func pressNetwork(selecting id: NetworkItem.ID? = nil, model: PanelModel, checks: CheckController?) {
    checks?.dismissHeld()
    model.showNetwork(selecting: id)
}

@MainActor
func pressUpdates(model: PanelModel, checks: CheckController?) {
    checks?.dismissHeld()
    model.showUpdates()
}

/// typeSearch keeps the words of the search field: the first result of the
/// new words becomes the pick (`PanelModel.setQuery`), as the prototype's
/// `selectFirst` at each input, so a later scan that adds a result above it
/// does not move the preview, and the preview moves only when its update
/// leaves the results (then the first result, `panelPreview`, which the
/// next settle pins, `settlePanel`). Words that find nothing leave the pick
/// nil until a settle finds a result.
@MainActor
func typeSearch(_ query: String, model: PanelModel, presenter: Presenter) {
    let pick: String?
    if model.mode == .advisories {
        pick = advisoryPreview(nil, in: advisorySearchList(query, advisories: presenter.advisories))
    } else {
        pick = panelPreview(nil, in: presenter.panelSearchList(query))?.id
    }
    model.setQuery(query, pick: pick)
}

/// commitPreview is the first step of a press that acts on the result that
/// the search previews (`pane.preview`): Ignore, Check again, the main
/// button, and every press of the pane (`pressPane`). The update becomes
/// the selection of its tab as a choice of the person, and then the press
/// acts on that row by its own function, so after the action the person is
/// on that update in its tab with the normal list, and every rule of R810
/// holds (B10). A result in the tab that the panel shows is exactly a click
/// on its row: the search closes, then `pressRow`, so a running check of
/// another row keeps what a click would leave it. A result in another tab
/// first makes that tab the person's choice (`pressTab`, which closes the
/// search). With no preview, or a search that a press before this one
/// already closed (a second press from the same drawn pane), it does
/// nothing, so the second press only repeats the action, as a second click
/// does.
@MainActor
func commitPreview(_ pane: PaneSight, model: PanelModel, checks: CheckController?, presenter: Presenter) {
    guard let preview = pane.preview, model.search != nil else { return }
    if preview.tab == panelShownTab(model: model, checks: checks, presenter: presenter) {
        model.closeSearch()
    } else {
        pressTab(preview.tab, model: model, checks: checks, presenter: presenter)
    }
    pressRow(preview.id, tab: preview.tab, model: model, checks: checks, presenter: presenter)
}

/// pressStep is the key up or down (`command`): it takes the row of
/// `panelStep` in the rows that the list draws (`sight.keyRows`), from the
/// row that the list marks, or from the place of a gone result; under the
/// status view, from the selection of the tab that the view covers
/// (`PanelSight.stepFrom`), as with no status view. A key that works closes
/// the status view, also at an edge where it moves no row, because the
/// person asks for the list. A result of
/// the search becomes the preview (`PanelModel.pickResult`), with no change
/// of a tab, a selection or a held result (B10); a row of the tab is
/// selected as a click does (`pressRow`), so a key ends a held result and
/// makes its row the person's choice. A key that is off, or that moves
/// nothing, does nothing: so while Settings shows, whose keys turn the
/// arrows off for the time field of General (R838, point 5), a step changes
/// nothing, and Settings stays.
@MainActor
func pressStep(
    _ command: PanelCommand, sight: PanelSight, model: PanelModel, checks: CheckController?, presenter: Presenter
) {
    guard command.isEnabled(sight.keys) else { return }
    model.closeStatus()
    guard let row = panelStep(command, rows: sight.keyRows, selection: sight.stepFrom, gone: sight.gone) else {
        return
    }
    if row.result {
        model.pickResult(row.id)
    } else if row.advisory {
        model.selectAdvisory(row.id)
    } else if row.networkItem {
        model.selectNetwork(row.id)
    } else {
        pressRow(row.id, tab: row.tab, model: model, checks: checks, presenter: presenter)
    }
}

/// pressEscape is the key Escape, in the order of M22 and R838 point 4: it
/// closes the search first, then Settings, then the status view, then leaves
/// the Ignored, Advisories or Network list. While it is off (`isEnabled`) the panel
/// gets the key and closes, as today.
@MainActor
func pressEscape(keys: PanelKeyState, model: PanelModel) {
    guard PanelCommand.escape.isEnabled(keys) else { return }
    if keys.searchShows {
        model.closeSearch()
    } else if keys.settingsShows {
        model.closeSettings()
    } else if keys.statusShows {
        model.closeStatus()
    } else if model.mode != .updates {
        model.showUpdates()
    }
}

/// leavePanel is what the content does when the panel stops being key or
/// closes, or the window of "Keep open in a window" closes (`onPanelLeave`
/// of `PanelView`, `panelDuties`): it forgets every check result that ended,
/// also the held one (`CheckController.clear`, R674),
/// and it closes the search as Escape does (`closeSearch`, R813, point 2),
/// with no commit of the preview, so the next open, maybe hours later, shows
/// the tab and its selection as they were before the search, and not the old
/// words. The status view closes too, so a later open shows the updates;
/// a click on "Flare cannot see" opens it again before the panel shows
/// (`PanelModel.openHealth`). Settings does not close, and in this it
/// differs from the search and the status view: the owner decided "keep the
/// settings up until Done" (R838, point 4), so the next open of the panel,
/// also hours later, shows Settings again on the same tab, until the person
/// closes it. The folder dialog of "Add Folder…" needs this too, because it
/// shows as a window of its own and so makes the menu bar panel leave
/// (point 7). The Ignored list and the selection of each tab stay (M14).
@MainActor
func leavePanel(model: PanelModel, checks: CheckController?) {
    checks?.clear()
    model.closeSearch()
    model.closeStatus()
}

/// PanelKeyEffects are the effects of the keys of the root that only a view
/// has: the focus of the search field, a scan and the quit of the app. A
/// test passes the effects that it watches. ⌘, needs none: Settings is a
/// look of the model (R838).
struct PanelKeyEffects {
    var focusSearch: () -> Void = {}
    var scanNow: () -> Void = {}
    var quit: () -> Void = {}
}

/// pressKey runs a key of the root (`PanelCommand.owner`) on what the panel
/// shows (`sight`), while the key state of the root enables it: up and down
/// (`pressStep`), 1 2 3 (`pressTab`), `/` and ⌘F open the search and give
/// its field the focus, ⌘R scans, ⌘, opens Settings in the pane
/// (`pressSettingsItem`), ⌘Q quits, and Escape closes the search, then
/// Settings, then the status view, then the Ignored list (`pressEscape`). The hidden
/// buttons of the root and the walks of the tests both call it. The keys of
/// the bar and of the note run their own presses (`pressBar`, `pressUndo`).
@MainActor
func pressKey(
    _ command: PanelCommand, sight: PanelSight, model: PanelModel, checks: CheckController?, presenter: Presenter,
    effects: PanelKeyEffects
) {
    guard command.owner == .root, command.isEnabled(sight.keys) else { return }
    switch command {
    case .up, .down: pressStep(command, sight: sight, model: model, checks: checks, presenter: presenter)
    case .tab1, .tab2, .tab3:
        if let tab = command.tab { pressTab(tab, model: model, checks: checks, presenter: presenter) }
    case .search, .find:
        // A field that shows already takes the focus here; a new field
        // takes it when it shows (`SearchField`).
        model.openSearch()
        effects.focusSearch()
    case .scanNow: effects.scanNow()
    case .settings: pressSettingsItem(model: model)
    case .quit: effects.quit()
    case .escape: pressEscape(keys: sight.keys, model: model)
    case .mainButton, .ignore, .checkAgain, .undo: break
    }
}

/// PanelBarPress is a press of the action bar: "Ignore", "Check again",
/// "Show again" of a gone result, "Next", or the end button (the open
/// button, "Open in Claude", "Copy prompt"), whose effect only the bar has.
enum PanelBarPress: Equatable {
    case ignore, checkAgain, showAgain, next, end
    /// "Copy the technical details" and "Scan Now" of the bar of the status
    /// view (plan Task 11).
    case copyDetails, scanNow
    /// "Done" of the bar of Settings in the pane (R838, point 6).
    case done

    /// The press of the main button `main`. "Scanning…" takes no press; it
    /// maps to "Scan Now", whose press does nothing while a scan runs
    /// (`pressScanNow`), and its key is off (`PanelKeyState.bar`).
    init(main: PanelMainButton) {
        switch main {
        case .next: self = .next
        case .end: self = .end
        case .scanNow, .scanning: self = .scanNow
        case .done: self = .done
        }
    }

    /// The press of the key `command` of the bar, with the main button of
    /// the bar (`main`), or nil for a key that is no key of the bar.
    init?(_ command: PanelCommand, main: PanelMainButton?) {
        switch command {
        case .ignore: self = .ignore
        case .checkAgain: self = .checkAgain
        case .mainButton:
            guard let main else { return nil }
            self.init(main: main)
        default: return nil
        }
    }
}

/// pressBar is the press of the action bar on what the pane shows (`pane`),
/// the one place that chooses the press function, which the buttons of the
/// bar, their keys (⌘I, ⌘K, Return) and Return in the focused search field
/// all run. It reads the pane once, at the press, and a press that waits for
/// nothing runs at once; a press that a second one follows in the same turn
/// meets the state that the first left, as a second click does. A press on a
/// preview of the search commits it first (`commitPreview`). "Ignore" acts
/// only on the update of the pane (`pressIgnore`); "Check again" runs the
/// check of the update (`pressCheckAgain`), or of a gone result
/// (`pressGoneCheck`); "Show again" of an ignored gone result removes the
/// marks of its item; "Next" ends a held result (`pressHeldNext`) or a gone
/// result (`moveOn`), also of a Docker group with no entry left; the end
/// button, on the update of the pane or on the update that the pane keeps
/// while its check runs, makes the row the person's choice (`pressPane`) and
/// runs `effect` (it opens or copies). A press that does not fit what the pane shows does
/// nothing. "Copy the technical details" and "Scan Now" of the status view
/// run `pressCopyDetails`, which gives its text to `copy` (the clipboard in
/// the app; a test passes its own) and then runs `effect` (the "Copied" of
/// the button), and `pressScanNow`, whose effect is the scan. `notice` is
/// the notice of a bundle with no engine, which the copied text names. "Done"
/// of Settings closes it (`pressSettingsDone`). While Settings or the status
/// view shows, a press that comes with another pane (read before the look
/// opened, in the same turn) does nothing, because the person does not see
/// that bar. It does not decide what the bar offers: the bar draws only the
/// buttons of `paneBar`, and a key of the bar is off without its button
/// (`PanelKeyState.bar`). It gives the task of a press that waits for a
/// controller (Ignore, Check again, Show again), else nil.
@MainActor
@discardableResult
func pressBar(
    _ press: PanelBarPress, pane: PaneSight, model: PanelModel, checks: CheckController?,
    ignore: IgnoreController?, presenter: Presenter, now: Date, effect: () -> Void = {},
    copy: (String) -> Void = { _ in }, notice: String? = nil
) -> Task<Void, Never>? {
    // A pane read before Settings or the status view opened (a press in the
    // same turn as the open) is a bar that the person no longer sees: only
    // the bar of the look that shows acts (plan Task 11, R838). Settings
    // comes first, because it covers the status view.
    if model.settings != nil {
        guard case .settings = pane.shown else { return nil }
    } else if model.status != nil {
        guard case .status = pane.shown else { return nil }
    }
    let commit = { commitPreview(pane, model: model, checks: checks, presenter: presenter) }
    switch (press, pane.shown) {
    case (.ignore, .update(let thing)):
        guard let ignore else { return nil }
        commit()
        return Task {
            await pressIgnore(thing, tab: pane.tab, model: model, checks: checks, ignore: ignore, presenter: presenter)
        }
    case (.checkAgain, .update(let thing)):
        guard let checks else { return nil }
        commit()
        let target = panelCheckTarget(
            thing: thing, row: pane.row(showing: thing), tab: pane.tab,
            group: presenter.paneDockerGroup(thing, kept: false, now: now), output: presenter.output)
        return Task { await pressCheckAgain(target, model: model, checks: checks, presenter: presenter) }
    case (.checkAgain, .gone(let id)):
        guard let checks else { return nil }
        return Task { await pressGoneCheck(id, tab: pane.tab, model: model, checks: checks, presenter: presenter) }
    case (.showAgain, .gone(let id)):
        // "Show again" of an ignored update that a scan took off its tab
        // removes the marks of the item that the output lists as ignored,
        // as the old gone view did (R734). It selects no row, so the settle
        // of the view at the next screen is enough for it.
        guard let ignore, case .ignored(_, let item, _) = presenter.paneGoneResult(id, checks: checks) else {
            return nil
        }
        return Task { await ignore.showAgain(item) }
    case (.next, .update):
        guard let checks else { return nil }
        commit()
        pressHeldNext(model: model, checks: checks, presenter: presenter)
    case (.next, .gone), (.next, .noDockerEntryLeft):
        model.moveOn(tab: pane.tab)
    case (.copyDetails, .status):
        pressCopyDetails(presenter: presenter, now: now, notice: notice, copy: copy)
        effect()
    case (.scanNow, .status):
        pressScanNow(presenter: presenter, scan: effect)
    case (.done, .settings):
        pressSettingsDone(model: model)
    case (.end, _) where pane.shown.thing != nil:
        // The end button acts on the update of the pane, also on the update
        // that the pane keeps while its check runs: the bar draws it there by
        // the same rule (`PaneShown.thing`, R810, point 13).
        pressPane(pane: pane, model: model, checks: checks, presenter: presenter, effect)
    default:
        break
    }
    return nil
}

/// panelTabAfterNext gives the tab that "Next" of a held result in `held`
/// chooses, or nil. While the result was held, the panel showed its tab
/// (`cardTab`); when the panel would now show a less urgent tab (`shown`)
/// though the tab of the result lists rows again (an Undo brought one back
/// while a fix had emptied the tab), "Next" stays in the tab of the result,
/// as a choice of the person (R542). A tab with no row left gives nil, so the
/// panel shows the tab of today. A more urgent `shown` gives nil too: the
/// presenter goes to a more urgent tab only for a new thing there, and a
/// tab choice here would hide that jump, which R542 gives the person.
func panelTabAfterNext(held: UrgencyTab, shown: UrgencyTab, rows: [Thing.ID]?) -> UrgencyTab? {
    let order = UrgencyTab.allCases
    guard let heldAt = order.firstIndex(of: held), let shownAt = order.firstIndex(of: shown) else { return nil }
    guard shownAt > heldAt, rows?.isEmpty == false else { return nil }
    return held
}

/// pressHeldNext is "Next" of a held result ("Fixed", "no longer on the
/// list"): it ends the hold and selects the row at the place where the held
/// row was drawn, as the person's choice, in one step (`moveOnFromHeld`,
/// R810, "Next" of a held result), so "Fixed" does not show a second time as
/// a gone result. It stays in the tab of the result when that tab lists
/// rows and the panel would show a less urgent tab (`panelTabAfterNext`).
@MainActor
func pressHeldNext(model: PanelModel, checks: CheckController, presenter: Presenter) {
    guard let held = checks.held else { return }
    let index = presenter.panelRows(held: held, presses: model.presses)[held.tab]?.firstIndex(of: held.id)
    checks.dismissHeld()
    let rows = panelOutputRows(presenter)
    model.moveOnFromHeld(tab: held.tab, at: index, rows: rows)
    let shown = panelShownTab(model: model, checks: checks, presenter: presenter)
    if let tab = panelTabAfterNext(held: held.tab, shown: shown, rows: rows[held.tab]) {
        model.tabChosen()
        presenter.chooseTab(tab)
    }
}

/// pressRow is a click on a row of the list, a step of up or down, or the
/// commit of a preview: the person's choice (M13). Every click, also on the
/// row that shows, is a step, so it ends a held check result first, as a
/// step of the old card did (R674). A click on a row is also a choice of its
/// tab: when a held result or a running check kept the panel on a tab that
/// the presenter left (a new thing came to a more urgent tab, R542, or a fix
/// emptied the tab), that tab becomes the person's tab choice (`tabChosen`,
/// `chooseTab`, the pair of `pressTab`), so the row that the person chose
/// stays on screen when the hold ends. This holds for a click or a step on
/// another row of that tab, and for a click on a held row that the output
/// still lists. The tab of the panel is read before the hold ends, because
/// the end of the hold changes it; the search and the Ignored list are not
/// touched, because a row of the list shows only in the list of updates and
/// the commit closed the search before.
///
/// A click on the row of a held result that the output no longer lists (a
/// fixed update, put back at its place) only ends the hold: the model never
/// selects a row that its rows do not list, and the gone result of that
/// update then waits in its tab with "Next" (R810, a click on the held row).
/// Such a click selects no row, so it chooses the tab as "Next" on the same
/// result does (`panelTabAfterNext`): it stays in the tab of the result only
/// when that tab lists rows again and the panel would show a less urgent
/// tab; else the panel shows the tab of the presenter, and a fix that
/// emptied the tab does not leave the person on an empty tab. A click on the
/// held row of a result that did not end the update selects it as any row.
@MainActor
func pressRow(
    _ id: Thing.ID, tab: UrgencyTab, model: PanelModel, checks: CheckController?, presenter: Presenter
) {
    // A click on a row asks the pane for that row, also on the row that the
    // status view or Settings covers, so the look closes first (plan Task
    // 11, R838 point 4).
    model.closeStatus()
    model.closeSettings()
    let heldRow = checks?.held.map { $0.id == id && $0.tab == tab } ?? false
    let rows = panelOutputRows(presenter)[tab]
    if heldRow, rows?.contains(id) != true {
        checks?.dismissHeld()
        let shown = panelShownTab(model: model, checks: checks, presenter: presenter)
        if let next = panelTabAfterNext(held: tab, shown: shown, rows: rows) {
            model.tabChosen()
            presenter.chooseTab(next)
        }
        return
    }
    let keptTab = tab == panelShownTab(model: model, checks: checks, presenter: presenter) && tab != presenter.shownTab
    checks?.dismissHeld()
    if keptTab {
        model.tabChosen()
        presenter.chooseTab(tab)
    }
    model.select(id, in: tab)
}

/// pressIgnore is the whole press of "Ignore" in the action bar. An Ignore
/// moves on (R547), so a held result of the same update goes first, and so
/// does the hold of its running check; nothing of another row or another
/// check changes (R810, the Ignore moves on), because `dismissHeld` would
/// also stop the hold of a check that runs for another row (`endHold`). The model records the Ignore
/// (`ignoreStarted`), so when the update leaves, the row at the same place
/// is selected as the person's choice with no gone result; when the write
/// ended, the list after it says whether the update is back (a failure, or
/// an Undo during the write), never the note (`ignoreEnded`). An entry of the
/// Docker group, which the pane shows for the held result of its main entry
/// (R811 point 9), keeps the group row: the row of the list is the group,
/// and when the last entry goes, the gone path says that no entry is left.
@MainActor
func pressIgnore(
    _ thing: Thing, tab: UrgencyTab, model: PanelModel, checks: CheckController?, ignore: IgnoreController,
    presenter: Presenter
) async {
    let row = presenter.panelRow(of: thing.id)
    model.claim(row)
    model.release(row)
    endHold(of: thing.id, checks: checks)
    if row != thing.id {
        await ignore.ignore(thing)
        settlePanel(model, presenter: presenter)
        return
    }
    model.ignoreStarted(row, in: tab)
    await ignore.ignore(thing)
    model.ignoreEnded(row, in: tab, rows: panelOutputRows(presenter))
}

/// endHold ends the held result of `id` and the hold of its running check,
/// before an Ignore of `id`; nothing of another row changes, unless a check
/// of another row runs too, because `dismissHeld` stops the hold of every
/// running check (a limit of `CheckController`).
@MainActor
private func endHold(of id: Thing.ID, checks: CheckController?) {
    guard let checks else { return }
    let ownHold = checks.held.map { $0.id == id || $0.snapshot.id == id } ?? false
    if ownHold || checks.state(for: id)?.isChecking == true { checks.dismissHeld() }
}

/// pressGoneCheck is "Check again" of a gone result: it runs against the
/// update as it was shown (`Presenter.lastShown`), with no tab, so its result
/// shows in the gone pane and is not held (R734), and it is no run of the
/// model, so the gone result stays while it runs. When it ends, the press
/// settles the model: an update that the tab lists again is selected again,
/// and one that another tab lists is followed there, while the shown tab
/// stays (the person looks at a gone result). A not fixed update under a new
/// ID (R474) is selected under that ID and ends the gone result
/// (`renamed`). The Docker group is never found under a new ID.
@MainActor
func pressGoneCheck(
    _ id: Thing.ID, tab: UrgencyTab, model: PanelModel, checks: CheckController, presenter: Presenter
) async {
    // The bar shows the ring while the check runs, and the controller refuses
    // a second check; a second press (a click and ⌘K in one turn) must not
    // settle or rename before the first check ends.
    guard let kept = presenter.lastShown(id), checks.state(for: id)?.isChecking != true else { return }
    await checks.check(kept.thing, shownAt: kept.shownAt, tab: nil, group: nil, after: { nil })
    let rows = panelOutputRows(presenter)
    if kept.thing.kind != dockerGroupKind, let output = presenter.output,
        let new = checkOutcome(before: kept.thing, shownAt: kept.shownAt, result: .output(output)).shownID
    {
        model.renamed(id, to: new, in: tab, rows: rows)
    } else {
        model.settle(rows: rows)
    }
}

/// pressUndo is "Undo" of the note of an Ignore: it takes the ignore back,
/// then selects its update again when the shown tab lists it, as the old
/// popover's `undo` (R550). The tab is the one that the panel shows
/// (`panelShownTab`), which a held or a running check can keep while the
/// presenter shows another. The Undo of a Docker entry selects its group
/// row, the row of the list (R810, the Docker group row).
@MainActor
func pressUndo(
    _ id: Thing.ID, model: PanelModel, checks: CheckController?, ignore: IgnoreController, presenter: Presenter
) async {
    await ignore.undo(id)
    let rows = panelOutputRows(presenter)
    model.settle(rows: rows)
    let shown = panelShownTab(model: model, checks: checks, presenter: presenter)
    model.undone(presenter.panelRow(of: id), in: shown, rows: rows[shown] ?? [])
}

/// pressPane runs a press of the pane that has no press function of its
/// own (the main button, "Copy" of a command, "Show all N flaws", a plan
/// folder or step that opens, the editor button, a link, a fold, and each
/// press of the Docker pane): it commits a preview of the search first
/// (`commitPreview`), then makes the row of the pane (`pane.row`) the
/// person's choice before the press acts (R810, each press claims its row),
/// so the order of SwiftUI gestures never matters. The views pass the
/// effect; a test passes none.
@MainActor
func pressPane(
    pane: PaneSight, model: PanelModel, checks: CheckController?, presenter: Presenter, _ effect: () -> Void = {}
) {
    commitPreview(pane, model: model, checks: checks, presenter: presenter)
    if let row = pane.row { model.claim(row) }
    effect()
}

/// pressDockerState keeps a new view state of the pane of the Docker group
/// (an entry that opens or closes, the row of the images that Flare cannot
/// check) after it makes the group row the person's choice.
@MainActor
func pressDockerState(_ state: DockerViewState, row: Thing.ID, model: PanelModel) {
    model.claim(row)
    model.setDockerState(state, of: row)
}

/// pressEntryCheck is the press of "Check again" on an open entry of the
/// Docker group, the check of the old group view: it runs on that entry, with
/// no tab and no group, so no result is held and the list row (the group)
/// stays the selection, and its state is keyed by the entry, which the entry
/// shows under its buttons (`dockerEntryResult`). The group's own "Check
/// again" in the action bar is the press of the old card (`pressCheckAgain`,
/// which passes the group, so the controller checks the main entry). The
/// group row becomes the person's choice and the view state of the pane
/// keeps the entry first (`DockerViewState.checked`), because the app applies
/// the result before the check ends: when the fix takes the entry out of the
/// group, its row and its result go, and the pane shows the result at its
/// top (`paneTopResult`). The check counts as a run under the group row
/// (`checkStarted` with no `checked`), so when the fix takes the last entry
/// and the group leaves the list, the pane keeps the group with the ring
/// until the check ends. When the fix moves the group to another tab and the
/// person's selection followed it there, the shown tab goes with it on the
/// conditions of `panelTabAfterPress`, so the person sees that result.
@MainActor
func pressEntryCheck(
    _ entry: Thing, group row: Thing.ID, tab: UrgencyTab, model: PanelModel, checks: CheckController,
    presenter: Presenter
) async {
    // The button shows the ring while the check runs, and the controller
    // refuses a second check; a second press must not move the checked
    // entry.
    if checks.state(for: entry.id)?.isChecking == true { return }
    var state = model.dockerState(of: row)
    state.checked = entry
    pressDockerState(state, row: row, model: model)
    let token = model.checkStarted(
        tab: tab, row: row, checked: nil,
        keepsTab: tab == panelShownTab(model: model, checks: checks, presenter: presenter),
        shown: presenter.thing(row))
    await checks.check(
        entry, shownAt: presenter.output?.partTime(of: entry.kind) ?? .distantPast, tab: nil, group: nil,
        after: { nil })
    let run = model.checkStopped(token)
    model.settle(rows: panelOutputRows(presenter))
    if let next = panelTabAfterPress(
        run: run, held: checks.held != nil, mode: model.mode, followedTo: model.followed(row, from: tab))
    {
        // A tab choice, as after the check of the bar (`pressCheckAgain`).
        model.tabChosen()
        presenter.chooseTab(next)
    }
}

/// pressEntryIgnore is the press of "Ignore" on an open entry of the Docker
/// group. It makes the group row the person's choice and ignores the entry,
/// with no record of an Ignore, so the selection does not move while a tab
/// lists the group row (R810, the Docker group row). As the Ignore of the
/// action bar, it first ends a held result of the entry and the hold of its
/// running check (the bar's check of the main entry, `endHold`), so the pane
/// never shows a result of an entry that the person just ignored. When the
/// last entry that shows goes, the group row leaves, and the settle turns it
/// into a gone result of the person, which the pane shows as "No Docker
/// entry is left to show" (`paneShown`); when the Ignore moves the group to
/// another tab, the selection follows it, and the shown tab stays, because an
/// Ignore makes no tab choice (R550). The Ignore releases every run of the
/// group row, so it also stops the tab move of a running check of another
/// entry: when that check then moves the group, the shown tab stays too, and
/// the rule of the Ignore wins. A failed ignore brings the entry back, and
/// the settle selects the group row again.
@MainActor
func pressEntryIgnore(
    _ entry: Thing, group row: Thing.ID, model: PanelModel, checks: CheckController?, ignore: IgnoreController,
    presenter: Presenter
) async {
    model.claim(row)
    // Any Ignore in the pane of the group is a step of the person on the
    // group row, so every run of that row lets it go, not only a check of
    // this entry: the kept group would hide "No Docker entry is left to
    // show", and an Ignore makes no tab choice (R550).
    model.release(row)
    endHold(of: entry.id, checks: checks)
    await ignore.ignore(entry)
    settlePanel(model, presenter: presenter)
}

/// pressShowAgain is "Show again" of an ignored row, in the Ignored list and
/// in the pane of the Docker group: the Undo of a row that no scan applied
/// yet (`row.pending`), else a remove of the marks of the item that the
/// output lists as ignored (R547, R549). A row that the output no longer
/// lists does nothing, because the marks are gone already.
@MainActor
func pressShowAgain(_ row: IgnoredRow, ignore: IgnoreController, presenter: Presenter) async {
    if row.pending {
        await ignore.undo(row.id)
    } else if let item = presenter.screen.ignored.first(where: { $0.id == row.id }) {
        await ignore.showAgain(item)
    }
}

// MARK: The status view (plan Task 11)

/// pressStatusLine is the click on the status line at the bottom of the list
/// (the lamp, or "Scanning…"): it opens the status view at its top, and a
/// second click closes it, a toggle (the prototype's `status`). The view is a
/// look (R813): it changes no selection, ends no held result and no kept
/// pane, and moves no tab, so after the close the pane shows what it showed.
@MainActor
func pressStatusLine(model: PanelModel) {
    if model.status == nil {
        model.openStatus(at: .top)
    } else {
        model.closeStatus()
    }
}

/// pressStatusItem is "Flare status" of the more menu of the header: it
/// opens the status view at its top, also when the view shows already at
/// another part. It is not a toggle, as the status line is, because the item
/// says where it goes, and while Flare works fine the status zone draws no
/// line to click. As the line, it changes no selection, no tab and no held
/// result (R813).
@MainActor
func pressStatusItem(model: PanelModel) {
    model.openStatus(at: .top)
}

/// pressLearnMore is "Learn more" of a message of the status zone, a toggle
/// by `learnMoreCloses`: it closes the status view when the part of the
/// message (`learnMorePart`) shows there already, and else opens the view at
/// that part, whose row opens and comes into sight (`statusAsk`), also when
/// the view shows already. It reads the page of the moment, as the tooltip
/// of the button does.
@MainActor
func pressLearnMore(_ part: HealthPart, model: PanelModel, presenter: Presenter) {
    let closes = learnMoreCloses(
        part, status: model.status, page: healthPage(presenter.output), scanFailed: presenter.screen.scanFailed)
    if closes {
        model.closeStatus()
    } else {
        model.openStatus(at: part)
    }
}

/// pressStatusRow is a click on a row of the status view that opens: it
/// opens the row in place to its raw lines, or closes it. It reads the rows
/// that show open now (`statusShownRows`), so a row that "Learn more" opened
/// closes at the first click.
@MainActor
func pressStatusRow(_ row: HealthRow, model: PanelModel, presenter: Presenter) {
    guard let state = model.status else { return }
    var rows = statusShownRows(state, page: healthPage(presenter.output), scanFailed: presenter.screen.scanFailed)
    if rows.contains(row) {
        rows.remove(row)
    } else {
        rows.insert(row)
    }
    model.setStatusRows(rows)
}

/// statusRevealed is what the pane does once it brought the asked part of
/// the status view into sight: the rows that show open stay open, and the
/// asked part is taken in, so a later scan that changes the page moves
/// nothing and the next ask scrolls again. The view is now where the ask
/// scrolled it (`statusAsk`, on the same page as the scroll of the pane), also
/// at the top, so `learnMoreCloses` knows whether the top shows.
@MainActor
func statusRevealed(model: PanelModel, presenter: Presenter) {
    guard let state = model.status, let asked = state.asked else { return }
    let page = healthPage(presenter.output)
    let scanFailed = presenter.screen.scanFailed
    model.takeStatusAsk(
        rows: statusShownRows(state, page: page, scanFailed: scanFailed),
        place: statusAsk(asked, page: page, scanFailed: scanFailed).scroll)
}

/// pressCopyDetails is "Copy the technical details" of the status view: it
/// makes the text at the press, with the lines of that moment
/// (`technicalDetails`), and gives it to `copy`, the clipboard of this Mac in
/// the app. With a notice (the engine is missing) the text names it, as the
/// view does. The text goes nowhere else.
@MainActor
func pressCopyDetails(presenter: Presenter, now: Date, notice: String?, copy: (String) -> Void) {
    copy(technicalDetails(page: healthPage(presenter.output), screen: presenter.screen, now: now, notice: notice))
}

/// pressScanNow is "Scan Now" of the status view: it starts a scan through
/// `scan`, the app's scheduler, unless a scan runs already, so one scan
/// runs at a time. The bar offers it only when a scan can help
/// (`statusBar`). It does not close the status view, which shows the scan.
@MainActor
func pressScanNow(presenter: Presenter, scan: () -> Void) {
    guard !presenter.screen.scanning else { return }
    scan()
}

// MARK: Settings in the pane (R838)

/// pressSettingsItem is "Settings…" of the more menu of the header and ⌘,:
/// it opens Settings in the pane on the tab that it showed last in this run
/// of the app (General at first). It never closes Settings, because the item
/// says where it goes. As every open of a look, it closes the search and the
/// status view, and changes no selection, no tab and no held result, so no
/// row becomes the person's choice (R816).
@MainActor
func pressSettingsItem(model: PanelModel) {
    model.openSettings(tab: nil)
}

/// pressAddFolders is "Add folders…" of the no-code row: it opens Settings
/// in the pane on Code Folders, also when Settings shows another tab
/// (R838, point 3).
@MainActor
func pressAddFolders(model: PanelModel) {
    model.openSettings(tab: .folders)
}

/// pressSettingsTab is a click on a tab of the strip of Settings: it shows
/// that tab, which the next "Settings…" opens again.
@MainActor
func pressSettingsTab(_ tab: SettingsTab, model: PanelModel) {
    model.setSettingsTab(tab)
}

/// pressSettingsDone is "Done" of the bar of Settings, which `pressBar`
/// runs: it closes Settings, and the pane shows what it showed before.
@MainActor
func pressSettingsDone(model: PanelModel) {
    model.closeSettings()
}
