import Foundation

// The presses of the pane that act on the selection and on a controller
// (plan of the two-part panel, Task 4; M13, M16, R808, R810). Each press is
// one function that the pane and the tests both call, so a test proves the
// order of its steps: the model learns of the press before the controller
// acts, because the app applies the output before a check or an ignore ends.
// Each press that waits for a controller and can move the selection (a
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
/// as the card ran it: the check of the Docker group runs on its main entry,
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
/// screen and at each open, and the presses when they end.
@MainActor
func settlePanel(_ model: PanelModel, presenter: Presenter) {
    model.settle(rows: panelOutputRows(presenter))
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
/// another tab, the shown tab moves with it (`panelTabAfterPress`).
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

/// pressTab is a click on a tab of the tab bar, or on the way out of an
/// empty tab: a step of the person, so it ends a held check result, as the
/// tab bar of the popover does, and no running check keeps its tab any more
/// (`PanelModel.tabChosen`).
@MainActor
func pressTab(_ tab: UrgencyTab, model: PanelModel, checks: CheckController?, presenter: Presenter) {
    checks?.dismissHeld()
    model.tabChosen()
    presenter.chooseTab(tab)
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

/// pressRow is a click on a row of the list: the person's choice (M13).
/// Every click, also on the row that shows, is a step, so it ends a held
/// check result first, as a step of the card did (R674). A click on the row
/// of a held result that the output no longer lists (a fixed update, put
/// back at its place) only ends the hold: the gone result of that update
/// then shows with "Next" (R810, a click on the held row), and the model
/// never selects a row that its rows do not list. A click on the held row of
/// a result that did not end the update selects it as any row.
@MainActor
func pressRow(
    _ id: Thing.ID, tab: UrgencyTab, model: PanelModel, checks: CheckController?, presenter: Presenter
) {
    let heldRow = checks?.held.map { $0.id == id && $0.tab == tab } ?? false
    checks?.dismissHeld()
    if heldRow, panelOutputRows(presenter)[tab]?.contains(id) != true { return }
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
    // a second check; a second press (the keys of a later task) must not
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
/// folder or step that opens, the editor button, a link, a fold): it makes
/// `row`, the row of the shown update, the person's choice before the press
/// acts (R810, each press claims its row), so the order of SwiftUI gestures
/// never matters. The views pass the effect; a test passes none.
@MainActor
func pressPane(row: Thing.ID?, model: PanelModel, _ effect: () -> Void = {}) {
    if let row { model.claim(row) }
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
/// again" in the action bar is the press of the card (`pressCheckAgain`,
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
