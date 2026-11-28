import Foundation

// The small rules of the rows and the pane of the two-part panel (plan of the
// two-part panel): the tone of a reason, which the reason box of the pane and
// the group headings of the list share (B6), the label over the pane, and the
// rules of the list column (Task 2). The views only map their results to a
// look.

/// PanelTone is the color of a reason in the panel. Only a threat has a
/// color (O7).
enum PanelTone: Equatable {
    /// Red: used in real attacks, or a malicious package.
    case attack
    /// Apricot: a critical flaw, also one only in dev dependencies, which
    /// is a critical flaw heading and apricot today (B6, R802).
    case critical
    /// No color: every other reason, a thing in doubt, and a code that this
    /// app does not know.
    case calm
}

/// panelTone gives the tone of the reason of `thing`. It reads the code of
/// the reason sign (`ReasonSign.of`), so a thing in doubt is calm whatever
/// its engine code (doubt-means-not-sure).
func panelTone(of thing: Thing) -> PanelTone {
    panelTone(code: ReasonSign.of(thing).code)
}

/// panelTone gives the tone of a reason code, or of `not_sure`, for a
/// heading that has only the code. It is the mapping of ReasonColor, which
/// the old views keep until the delete task.
func panelTone(code: String) -> PanelTone {
    switch code {
    case "exploited", "malicious": .attack
    case "critical", "critical_dev": .critical
    default: .calm
    }
}

/// panelTone gives the tone of the heading of a group of the list: the tone
/// of its sign code, so the "Not sure" group and a code that this app does
/// not know are calm (O7, B6).
func panelTone(of group: ReasonGroup) -> PanelTone {
    panelTone(code: group.sign.code)
}

/// paneEyebrow gives the small label over the title of the pane, or nil for
/// none. Only the first row of the Urgent tab has one, "Do this first"
/// (O2), because only that update is the most urgent of all; the card of
/// another tab named its tab, which the tab bar of the panel already shows.
/// A selected thing that the tab does not list (`index` nil) is no first
/// row, so it has none.
func paneEyebrow(tab: UrgencyTab, index: Int?) -> String? {
    guard let index, tab == .urgent, index == 0 else { return nil }
    return cardLabel(tab: tab, index: index)
}

// MARK: The list column (Task 2)

/// PanelPress is a "Check again" press of the pane (`PanelModel.recordPress`).
/// It is keyed by IDs, so a press can never place the result of another
/// check: `panelGroups` uses its place only for the held result of the same
/// tab whose ID is `checked`.
struct PanelPress: Equatable {
    /// The tab of the press.
    let tab: UrgencyTab
    /// The ID of the list row that was selected at the press: the Docker
    /// group for a check of the group.
    let row: Thing.ID
    /// The ID that went to `CheckController.check`: the main entry for the
    /// Docker group, else `row`.
    let checked: Thing.ID
    /// The place of `row` in the flat rows of the tab at the press, or nil
    /// when it had none.
    let index: Int?
}

/// panelGroups gives the groups of `tab` as the list column shows them:
/// `wholeListGroups` over the things of the tab (the order and the titles of
/// today, with the "Not sure" group, M4), and the row of a held check result
/// put back in its place (M16, R800), so the row of a fixed update stays
/// where the person pressed "Check again" until the result goes.
///
/// The held row comes back only while the held result draws
/// (`drawsHeldCard`: not over the first scan or an engine that needs an
/// update, as the old main view), only in the tab of the press, and only when
/// the tab no longer lists `held.id`, the ID that `mainCard` reads. Its ID is
/// `held.id` (`panelThing` draws it); it goes into the group of the sign of
/// the snapshot, at the place of the press in the flat order that the person
/// saw (an index in the groups, not in the engine order). The place counts
/// only for a press of the same tab whose `checked` is `held.id`; any other
/// held result goes last in its group. A sign that no group of the tab has
/// gives a group of its own at the first group edge at or after the place. A
/// held Docker entry keeps the group row, because the group is the row: while
/// the tab lists the group, nothing is added. When the group left too (its
/// last entry is fixed), the entry comes back in place of it, so the result
/// still has its row.
func panelGroups(
    tab: UrgencyTab, things: [Thing], docker: [Thing.ID: ShownDockerGroup] = [:], held: HeldCard?,
    press: PanelPress?, state: Screen.State
) -> [ReasonGroup] {
    var groups = wholeListGroups(things, docker: docker)
    guard let held, held.tab == tab, drawsHeldCard(state: state, held: held) else { return groups }
    if things.contains(where: { $0.id == held.id }) { return groups }
    if held.snapshot.kind == "docker_entry" && things.contains(where: { $0.kind == dockerGroupKind }) {
        return groups
    }
    let place = press.flatMap { $0.tab == held.tab && $0.checked == held.id ? $0.index : nil } ?? Int.max
    let sign = wholeListGroups([held.snapshot])[0]
    if let at = groups.firstIndex(where: { $0.sign.code == sign.sign.code }) {
        let start = groups[..<at].reduce(0) { $0 + $1.ids.count }
        var ids = groups[at].ids
        ids.insert(held.id, at: min(max(place - start, 0), ids.count))
        groups[at] = ReasonGroup(sign: groups[at].sign, title: groups[at].title, ids: ids)
        return groups
    }
    var start = 0
    var edge = groups.count
    for (at, group) in groups.enumerated() {
        if start >= place {
            edge = at
            break
        }
        start += group.ids.count
    }
    groups.insert(ReasonGroup(sign: sign.sign, title: sign.title, ids: [held.id]), at: edge)
    return groups
}

/// panelSelection gives the selected row of `tab` as the list highlights it
/// and the pane shows it. While a held result of this tab draws
/// (`drawsHeldCard`), its row is the selection: the pane shows the result,
/// so the list must mark its row, whatever row the model holds. A held
/// Docker entry whose group row is still listed has no row of its own
/// (`panelGroups`), so the model's selection, the group row, stays. Else it
/// is the model's selection of the tab. It is derived, not kept: when the
/// held result goes, the model's selection shows again (`PanelModel.release`).
func panelSelection(
    tab: UrgencyTab, selected: Thing.ID?, held: HeldCard?, state: Screen.State, rows: [Thing.ID]
) -> Thing.ID? {
    guard let held, held.tab == tab, drawsHeldCard(state: state, held: held), rows.contains(held.id) else {
        return selected
    }
    return held.id
}

/// panelRowName gives the name that a row of the list shows: the thing's
/// name, or the words of `rowTitle` for a thing with no name, as the old
/// rows do, so a row never reads blank.
func panelRowName(_ thing: Thing) -> String {
    thing.name.isEmpty ? rowTitle(thing).title : thing.name
}

/// PanelRowEnd is what a row of the list shows at its end.
enum PanelRowEnd: Equatable {
    /// The short words of the effort (`shortEffort`).
    case effort(String)
    /// A held result says that the update is fixed: a check mark and
    /// "Fixed", and the name turns quiet (the prototype's `.row.fixed`).
    case fixed
}

/// panelRowEnd gives the end of the row of `thing`. The row of the Docker
/// group takes the effort of its main entry (`main`), as it takes its sign
/// (R571). Only the row of the held thing itself (`held.id`, the ID of its
/// row) says "Fixed", and only for the outcome `.fixed`: a held Docker entry
/// does not mark the group row,
/// whose other entries still need work, and any other outcome keeps the
/// effort, because the update still needs it.
func panelRowEnd(_ thing: Thing, main: Thing?, held: HeldCard?) -> PanelRowEnd {
    if let held, held.outcome == .fixed, held.id == thing.id {
        return .fixed
    }
    return .effort(shortEffort((main ?? thing).effort))
}

/// panelProgress gives the progress line of the list column, or nil for
/// none. The engine counts progress only for its Today things, so the line
/// shows only on the Urgent tab (spec 3.3, R548), and only with news
/// (`showsProgress`, R694, M3).
func panelProgress(tab: UrgencyTab, progress: UrgentProgress?) -> UrgentProgress? {
    guard tab == .urgent, let progress, showsProgress(progress) else { return nil }
    return progress
}

extension UrgentProgress {
    /// The words of the progress line: "N of M fixed", with "· K ignored"
    /// when K is more than 0 (R548). The old `UrgentProgressLine` keeps its
    /// own copy until the delete task removes it.
    var words: String {
        let fixed = "\(self.fixed) of \(total) fixed"
        return ignoredToday > 0 ? "\(fixed) · \(ignoredToday) ignored" : fixed
    }

    /// The part of the bar that is full. M is never 0 when the line shows
    /// (`urgentProgress` gives nil then), but the bar must not divide by it
    /// if a later change lets one through.
    var fraction: Double {
        total > 0 ? Double(fixed) / Double(total) : 0
    }
}

/// panelEmptyTab gives the tab whose calm block shows in the list and in
/// the pane, or nil for none: an empty tab of a scan that lists updates in
/// another tab (Part B row 40, R549, R804). The all clear state, the first
/// scan and an engine that needs an update have their own blocks (Task 7),
/// so their empty tabs give none, as the old main view drew the empty tab
/// block only in its list of things.
func panelEmptyTab(_ tab: UrgencyTab, state: Screen.State, rows: [Thing.ID]) -> UrgencyTab? {
    state == .things && rows.isEmpty ? tab : nil
}

/// ignoredRowNote gives the second line of a row of the Ignored list: the
/// name of its tab, and "by your agent" when the agent ignored it (M11, the
/// line of today's list of every tab). A pending row has no agent.
func ignoredRowNote(_ row: IgnoredRow) -> String {
    let tab = UrgencyTab.of(when: row.when).title
    return row.byAgent ? "\(tab) · by your agent" : tab
}

/// ignoredLinkCount gives the count of the row "Ignored N" at the end of the
/// list, or nil when nothing is ignored and the row does not show: an empty
/// Ignored list has nothing to show again (R549, as the whole list and the
/// empty tab block of today).
func ignoredLinkCount(_ ignoredCount: Int) -> Int? {
    ignoredCount > 0 ? ignoredCount : nil
}

extension Presenter {
    /// panelGroups gives the groups of `tab` from the shown output, with the
    /// held result put back (`panelGroups(tab:things:docker:held:press:state:)`).
    /// The list column draws them, and `PanelView` settles the selection on
    /// their flat order, so both use this one call.
    func panelGroups(of tab: UrgencyTab, held: HeldCard?, press: PanelPress?) -> [ReasonGroup] {
        let things = (screen.tabs[tab] ?? []).compactMap(thing)
        return FlareKit.panelGroups(
            tab: tab, things: things, docker: dockerGroups(of: things), held: held, press: press, state: screen.state)
    }

    /// panelRows gives the flat row order of every tab, the order of the
    /// groups, for `PanelModel.settle` and for the keys up and down (Task 8).
    func panelRows(held: HeldCard?, press: PanelPress?) -> [UrgencyTab: [Thing.ID]] {
        Dictionary(
            uniqueKeysWithValues: UrgencyTab.allCases.map { tab in
                (tab, panelGroups(of: tab, held: held, press: press).flatMap(\.ids))
            })
    }

    /// panelThing gives the thing of a row: the one of the shown output, else
    /// the snapshot of the held result, whose row has the ID `held.id`.
    func panelThing(_ id: Thing.ID, held: HeldCard?) -> Thing? {
        thing(id) ?? (held?.id == id ? held?.snapshot : nil)
    }
}
