import Foundation

// The presses of the pane that act on the selection and on a controller
// (plan of the two-part panel, Task 4; M13, M16, R808). Each press is one
// function that the pane and the tests both call, so a test proves the order
// of its steps: the model learns of the press before the controller acts,
// because the app applies the output before a check or an ignore ends, and
// the model takes the selection back after the controller is done. The
// rows and the held result after the wait are read from the presenter and
// the controller, never from the view, because the press outlives the view
// that started it (a tab change, a close of the panel).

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

/// pressCheckAgain is the whole press of "Check again" in the pane: the
/// model keeps the press and releases the selection (`checkPressed`), the
/// check runs and holds its result with the tab of the press, then the model
/// gives the selection back to the person (`checkEnded`), with the rows that
/// the output lists, without the row of a held result.
@MainActor
func pressCheckAgain(
    _ target: PanelCheckTarget, model: PanelModel, checks: CheckController, presenter: Presenter
) async {
    // The bar shows the ring while the check runs, and the controller refuses
    // a second check; a second press must not give the selection back while
    // the first check still runs.
    if checks.state(for: target.checked)?.isChecking == true { return }
    model.checkPressed(tab: target.tab, row: target.row, checked: target.checked)
    await checks.check(
        target.thing, shownAt: target.shownAt, tab: target.tab, group: target.group,
        after: { presenter.dockerGroup(target.thing.id) })
    let held = checks.held.map { $0.tab == target.tab && $0.snapshot.id == target.checked } ?? false
    model.checkEnded(tab: target.tab, row: target.row, held: held, rows: presenter.panelRows(held: nil, press: nil))
}

/// pressIgnore is the whole press of "Ignore" in the pane. An Ignore moves on
/// (R547), so a held result goes first, and the model takes the selection,
/// so that the row at the same place is selected when the update leaves
/// (M13). When the ignore failed, the update shows again, and the model
/// selects it again in `tab` as the choice of the person, by the rule of
/// Undo (`undone`), so the note that says why stands beside its update.
@MainActor
func pressIgnore(
    _ thing: Thing, tab: UrgencyTab, model: PanelModel, checks: CheckController?, ignore: IgnoreController,
    presenter: Presenter
) async {
    checks?.dismissHeld()
    model.ignorePressed(tab: tab)
    await ignore.ignore(thing)
    // A failed ignore drops the entry and shows a note with no Undo. An Undo
    // during the write drops the entry too, but shows no such note, and its
    // own press selects the update again.
    let failed = ignore.note?.undo == nil && ignore.note != nil
        && !ignore.entries.contains { $0.thingID == thing.id }
    if failed {
        model.undone(thing.id, in: tab, rows: presenter.screen.tabs[tab] ?? [])
    }
}
