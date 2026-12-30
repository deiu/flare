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
    /// Red too: a critical flaw, also one only in dev dependencies, which
    /// is a critical flaw heading (B6, R802). It has the red of an attack,
    /// because both must take the person's attention (owner, 2026-12-10).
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
/// heading that has only the code: red only for an attack and for a critical
/// flaw, and calm for every other code, a doubt too, so that a
/// color always means one thing (R690, O7).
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
/// none: the label of `cardLabel`, "Do this first" only on the first row of
/// the Urgent tab (O2). A selected thing that the tab does not list (`index`
/// nil) is no first row, so it has none, and neither has a result that ends
/// the update (`CheckState.endsTheCard`): a fixed update is not the thing to
/// do first. `check` is the check that the pane shows (`panelShownCheck`).
func paneEyebrow(tab: UrgencyTab, index: Int?, check: CheckState?) -> String? {
    guard check?.endsTheCard != true, let index else { return nil }
    return cardLabel(tab: tab, index: index)
}

// MARK: The list column (Task 2)

/// PanelPress is a "Check again" press of the pane (`PanelModel.checkStarted`).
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
/// only for a press of the same tab whose `checked` is the checked ID of the
/// held result, `held.snapshot.id`, which differs from `held.id` for a
/// result under a new ID (`PanelModel.presses`, keyed by the checked ID, so
/// a later press of another row keeps it); any other held result goes last
/// in its group. A sign that no group of the tab has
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
    let place = press.flatMap { $0.tab == held.tab && $0.checked == held.snapshot.id ? $0.index : nil } ?? Int.max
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
/// so the list must mark its row, whatever row the model holds, also over
/// the gone result of the same update (R810, a held result draws over the
/// selection). A held Docker entry whose group row is still listed has no
/// row of its own (`panelGroups`), so the model's selection, the group row,
/// stays. While the pane keeps the update of a running check (`kept`,
/// `PanelModel.kept`), the list marks no row, because the pane shows no row
/// of the list. Else it is the model's selection of the tab. It is derived,
/// not kept: the model never counts the held row (`PanelModel.settle`), so
/// when the held result goes, the model's selection or gone result shows
/// again.
func panelSelection(
    tab: UrgencyTab, selected: Thing.ID?, held: HeldCard?, state: Screen.State, rows: [Thing.ID],
    kept: Thing.ID? = nil
) -> Thing.ID? {
    guard let held, held.tab == tab, drawsHeldCard(state: state, held: held), rows.contains(held.id) else {
        return kept == nil ? selected : nil
    }
    return held.id
}

/// panelTab gives the tab that the list and the pane show: the tab of the
/// press while a check holds a result (`cardTab`), else the tab of a running
/// check that the person started in the shown tab and did not leave
/// (`kept`, `PanelModel.keptTab`), else the shown tab of the presenter. A fix
/// that empties the tab of the press makes the presenter show another tab at
/// once (`Presenter.showResult`), before the check ends and holds its
/// result; the panel keeps the tab of the press until then, so the update
/// stays with "Checking…" and its result shows in the same tab, with no jump
/// to another tab and back.
func panelTab(held: HeldCard?, shown: UrgencyTab, kept: UrgencyTab?) -> UrgencyTab {
    held == nil ? kept ?? shown : cardTab(held: held, shown: shown)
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
    /// when K is more than 0 (R548).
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

/// panelEmptyTab gives the tab whose calm block shows in the pane,
/// or nil for none: an empty tab of a scan that lists updates in
/// another tab (Part B row 40, R549, R804). The all clear state, the first
/// scan and an engine that needs an update have their own blocks
/// (`PaneShown`, `panelList`), so their empty tabs give none, as the old main
/// view drew the empty tab block only in its list of things.
func panelEmptyTab(_ tab: UrgencyTab, state: Screen.State, rows: [Thing.ID]) -> UrgencyTab? {
    state == .things && rows.isEmpty ? tab : nil
}

/// PanelList is what the list column shows under its header.
enum PanelList: Equatable {
    /// The Ignored list (`PanelModel.Mode.ignored`).
    case ignored
    /// The Advisories list (`PanelModel.Mode.advisories`).
    case advisories
    /// The Network list (`PanelModel.Mode.network`).
    case networkList
    /// Nothing: the notice of a bundle with no engine, an engine that needs
    /// an update, and a first scan that does not run have no list to show.
    case none
    /// The dim rows of the first scan (prototype `#first`), which stand for
    /// the list that the running scan will give.
    case placeholder
    /// The all clear list: "Checked", "Fixed lately", "Advisories N",
    /// "Ignored N" and the no-code row (M11, B12).
    case allClear
    /// The tabs, the progress line and the rows of the shown tab.
    case updates
}

/// panelList gives what the list column shows (M21, R804). The Ignored
/// list wins in every state, because the more menu opens it in every state
/// (B16) and its back row is the way out. Advisories works the same way when
/// no notice blocks the panel. A notice comes next: no scan can run, so there
/// is no list. The first scan has the dim rows only while it runs and has not
/// failed (`firstScanRuns`, the condition of the turning ring of its tile with
/// no Reduce motion): dim rows say that a list comes, which is not true after
/// a failure or before the scan starts. In the all clear state a held result
/// that draws its row (`rows`, the rows that the list draws, `panelGroups`)
/// keeps the tabs, so the row of a fixed update stays at its place until the
/// result goes (R800); after that the list shows the all clear list.
func panelList(mode: PanelModel.Mode, screen: Screen, notice: Bool, rows: [Thing.ID]) -> PanelList {
    if mode == .ignored { return .ignored }
    if notice { return .none }
    if mode == .advisories { return .advisories }
    if mode == .network { return .networkList }
    switch screen.state {
    case .firstScan: return firstScanRuns(screen) ? .placeholder : .none
    case .needsUpdate: return .none
    case .allClear: return rows.isEmpty ? .allClear : .updates
    case .things: return .updates
    }
}

/// PanelHeaderOffer is what the header of the list offers besides the mark,
/// the "Update" pill and the more menu, which show in every state.
struct PanelHeaderOffer: Equatable {
    /// The search button, and the search field and its keys.
    let search: Bool
    /// The scan button: the arrow, or the ring while a scan runs.
    let scan: Bool
    /// The item "Ignored updates" of the more menu is on.
    let ignored: Bool
    /// The item "Advisories" of the more menu is on.
    var advisories: Bool = false
}

/// panelTabLit says whether `tab` is lit: only the Urgent tab, and only
/// while it has updates (`tabs`, the rows of each tab). The Urgent tab of the
/// tab bar then has its red dot, and the header, which asks for the Urgent
/// tab, has the ember spark in its mark. The prototype's `.queue.lit` also
/// draws the warm glow of the corner; the panel draws that glow in every
/// state (R833), so it is no signal. The dot and the spark are
/// only a signal; the count of the tab says the same in words.
func panelTabLit(_ tab: UrgencyTab, tabs: [UrgencyTab: [Thing.ID]]) -> Bool {
    tab == .urgent && tabs[tab]?.isEmpty == false
}

/// panelHeaderOffer gives the buttons of the header. With a notice no scan
/// can run, so there is neither (Part B row 1, as the old header had no
/// "Scan now" then). The search shows while the scan lists updates, or while
/// viewing Advisories with at least one advisory. The items "Ignored updates"
/// and "Advisories" are on only while there is at least one entry.
func panelHeaderOffer(
    state: Screen.State, notice: Bool, ignoredCount: Int, advisoryCount: Int = 0, mode: PanelModel.Mode = .updates
) -> PanelHeaderOffer {
    let ignored = ignoredLinkCount(ignoredCount) != nil
    let advisories = advisoriesLinkCount(advisoryCount) != nil
    if notice { return PanelHeaderOffer(search: false, scan: false, ignored: ignored, advisories: false) }
    let search: Bool
    switch mode {
    case .advisories: search = advisories
    case .network: search = false
    case .updates, .ignored: search = state == .things
    }
    return PanelHeaderOffer(search: search, scan: true, ignored: ignored, advisories: advisories)
}

/// ignoredRowNote gives the second line of a row of the Ignored list: the
/// name of its tab, and "by your agent" when the agent ignored it (M11, the
/// line of today's list of every tab). A pending row has no agent. The
/// ignored entries of the Docker group pane leave out the tab (`tab` false),
/// because the pane names the group and not a tab, so such a row can have
/// no second line ("").
func ignoredRowNote(_ row: IgnoredRow, tab: Bool = true) -> String {
    var parts: [String] = []
    if tab { parts.append(UrgencyTab.of(when: row.when).title) }
    if row.byAgent { parts.append("by your agent") }
    return parts.joined(separator: " · ")
}

/// ignoredLinkCount gives the count of the row "Ignored N" at the end of the
/// list, or nil when nothing is ignored and the row does not show: an empty
/// Ignored list has nothing to show again (R549, as the old whole list and
/// the old empty tab block did).
func ignoredLinkCount(_ ignoredCount: Int) -> Int? {
    ignoredCount > 0 ? ignoredCount : nil
}

/// selectionScrollAnimates says whether the list of a tab scrolls with an
/// animation to its selection when the selection changes from `old` to a
/// row. A first selection is no move: when the list marked no row, the
/// person has seen no row to move from, so the row comes into view at once,
/// as at the first draw (`onFirstAppear`), and the list is at its place in
/// the update that selects it. The list marks no row before the first
/// settle at an open, in a tab with no selected row, while a check keeps a
/// pane, while the result of a gone update shows, and for the whole time
/// that the status view shows (`PanelSight.selection`), so a key, a tab or a
/// notification click that closes the status view and selects a row scrolls
/// with no animation too. A change from one marked row to another (a key, a
/// click, a notification) is a move, which the animation lets the eye
/// follow.
func selectionScrollAnimates(from old: Thing.ID?) -> Bool {
    old != nil
}

extension Presenter {
    /// panelGroups gives the groups of `tab` from the shown output, with the
    /// held result put back (`panelGroups(tab:things:docker:held:press:state:)`)
    /// at the place of the press of its check in `presses`. The list column
    /// draws them; the model settles on the rows with no held row
    /// (`settlePanel`).
    func panelGroups(of tab: UrgencyTab, held: HeldCard?, presses: [Thing.ID: PanelPress]) -> [ReasonGroup] {
        let things = (screen.tabs[tab] ?? []).compactMap(thing)
        return FlareKit.panelGroups(
            tab: tab, things: things, docker: dockerGroups(of: things), held: held,
            press: held.flatMap { presses[$0.snapshot.id] }, state: screen.state)
    }

    /// panelRows gives the flat row order of every tab, the order of the
    /// groups: with no held result, the rows that `PanelModel.settle` takes;
    /// with one, the rows that the list draws, for the place of the held row
    /// (`pressHeldNext`).
    func panelRows(held: HeldCard?, presses: [Thing.ID: PanelPress]) -> [UrgencyTab: [Thing.ID]] {
        Dictionary(
            uniqueKeysWithValues: UrgencyTab.allCases.map { tab in
                (tab, panelGroups(of: tab, held: held, presses: presses).flatMap(\.ids))
            })
    }

    /// panelRow gives the row of the list of `id`: the Docker group that the
    /// output lists with `id` among its entries, else `id`. The pane shows an
    /// entry for the held result of the group's main entry (R811 point 9),
    /// and the Undo of an entry names the entry, but the row of the list is
    /// always the group (R810, the Docker group row).
    func panelRow(of id: Thing.ID) -> Thing.ID {
        let group = output?.things.first { group in
            group.kind == dockerGroupKind && group.docker?.entries.contains { $0.id == id } == true
        }
        return group?.id ?? id
    }

    /// panelThing gives the thing of a row: the one of the shown output, else
    /// the snapshot of the held result, whose row has the ID `held.id`.
    func panelThing(_ id: Thing.ID, held: HeldCard?) -> Thing? {
        thing(id) ?? (held?.id == id ? held?.snapshot : nil)
    }
}

// MARK: The pane of one update (Task 3)

/// panelInDoubt says whether the pane draws `thing` with the look of doubt:
/// a dashed tile (Part B row 14). It reads the code of the reason sign, as
/// `panelTone` does, so a thing that the engine marks not sure, and the code
/// `may_be_behind`, which always means doubt, look the same
/// (doubt-means-not-sure).
func panelInDoubt(_ thing: Thing) -> Bool {
    ReasonSign.of(thing).code == "not_sure"
}

/// PaneLink is a link of the header of the pane: its words and the web page
/// that it opens in the default browser.
struct PaneLink: Equatable {
    let words: String
    let url: URL
}

/// paneLinks gives the links of the header of the pane, in their order:
/// "Release notes" of an app (`releaseNotesLink`, R515, Part B row 30), and
/// "Dependabot" of a repo with no editor button (Part B row 29). `editor` is
/// the editor of the editor button of a repo (`RepoActions.editor`), and
/// `editorsLoaded` says whether the pane asked for the editor list yet. A
/// repo with an editor has its Dependabot page in the menu of that button,
/// as "Open Dependabot on GitHub" (`editorMenuItems`, R698), so it gets no
/// link of its own. Until the list is loaded the pane cannot tell a repo with
/// no editor from one whose list is coming, so it shows no link that would
/// then move into the menu. Every link opens only a web page that `webLink`
/// let through when the output was read.
func paneLinks(_ thing: Thing, editor: EditorApp? = nil, editorsLoaded: Bool = true) -> [PaneLink] {
    var links: [PaneLink] = []
    if let notes = releaseNotesLink(for: thing) {
        links.append(PaneLink(words: "Release notes", url: notes))
    }
    if thing.kind == "repo", editor == nil, editorsLoaded, let dependabot = thing.dependabotURL {
        links.append(PaneLink(words: "Dependabot", url: dependabot))
    }
    return links
}

/// editorMenuWords gives the words of the arrow of the editor button, which
/// has no words of its own: the VoiceOver label (the short form) and the
/// tooltip, after what its menu holds (`editorMenuItems`).
func editorMenuWords(_ items: [EditorMenuItem]) -> (label: String, help: String) {
    let hasEditors = items.contains { if case .editor = $0 { true } else { false } }
    let hasDependabot = items.contains { if case .dependabot = $0 { true } else { false } }
    switch (hasEditors, hasDependabot) {
    case (true, true): return ("Other editors and Dependabot", "Open in another editor, or open Dependabot on GitHub")
    case (false, true): return ("Dependabot", EditorMenuItem.dependabotWords)
    default: return ("Other editors", "Open in another editor")
    }
}

/// PaneReason is what the reason box of the pane says, in its order: the
/// engine's label and its sentence, the engine's detail (why a reachable
/// thing is reachable), and the not checked line when the place of the thing
/// was not checked (Part B rows 16 and 27).
struct PaneReason: Equatable {
    /// The engine's label of the reason.
    let label: String
    /// The engine's sentence of the reason code, or nil when the output has
    /// none.
    let sentence: String?
    /// The engine's detail, or nil when it gives none or an empty one.
    let detail: String?
    /// The not checked line, or nil when the place was checked.
    let notChecked: PaneNotChecked?
    /// The engine's words of the effort.
    let effort: String
}

/// PaneNotChecked is the line of a thing whose place Flare did not check in
/// this scan: its list may be missing items, so the box says so, with the
/// engine's sentence of the code (the words of the old detail view).
struct PaneNotChecked: Equatable {
    static let title = "Not checked in the last scan"
    /// The engine's sentence of the not checked code, or nil.
    let sentence: String?
}

/// paneReason gives the reason box of `thing`. `sentence` gives the engine's
/// sentence of a code (`Presenter.sentence(for:)`), for the reason and for
/// the not checked code; a code with no sentence shows the label alone, so a
/// reason that this app does not know still reads.
func paneReason(_ thing: Thing, sentence: (String) -> String?) -> PaneReason {
    let detail = thing.detail.flatMap { $0.isEmpty ? nil : $0 }
    return PaneReason(
        label: thing.reason.label, sentence: sentence(thing.reason.code), detail: detail,
        notChecked: thing.notChecked.map { PaneNotChecked(sentence: sentence($0)) }, effort: thing.effort.label)
}

/// PaneCommand is one command of a fix in the pane: the folder that it runs
/// in ("" for none), the command as it shows, and what its Copy gives, or nil
/// for no Copy button (a control character, R291).
struct PaneCommand: Equatable {
    let folder: String
    let command: String
    let copy: String?
}

/// PaneFixBlock is one fix of the pane: its title, its numbered steps and its
/// commands.
struct PaneFixBlock: Equatable {
    /// The title of the fix, or nil when the title of the pane already says
    /// it (`PaneTitle.saysAction`). An other fix always has its title, the
    /// words of its row.
    let title: String?
    let steps: [String]
    let commands: [PaneCommand]
    /// True when the commands come before the steps: a Docker entry gives
    /// its commands first and its steps after them (R562).
    let commandsFirst: Bool

    /// isEmpty says whether the block has nothing to show, so the pane leaves
    /// out its heading too.
    var isEmpty: Bool { title == nil && steps.isEmpty && commands.isEmpty }

    /// opens says whether the row of an other fix opens: only with a step or
    /// a command under its title. A row with nothing under it is plain
    /// words with no arrow, as a row of the status view with nothing to show
    /// (`StatusFold.opens`), so no click opens an empty box.
    var opens: Bool { !steps.isEmpty || !commands.isEmpty }

    /// untitled is the block with no title: the open part of the row of an
    /// other fix, whose row already shows the title.
    var untitled: PaneFixBlock {
        PaneFixBlock(title: nil, steps: steps, commands: commands, commandsFirst: commandsFirst)
    }
}

/// PaneFix is the fix of the pane of an update that is not a repo with a plan
/// and not the Docker group: "How to fix" and "Other fixes".
struct PaneFix: Equatable {
    let main: PaneFixBlock
    let others: [PaneFixBlock]

    /// isEmpty says whether the pane has no fix to show: no main block and
    /// no other fix, so the section leaves out its headings too.
    var isEmpty: Bool { main.isEmpty && others.isEmpty }

    /// neverRuns says whether the line "Flare never runs a command." shows
    /// when the rows of "Other fixes" at `open` show open: only when a
    /// command box shows, of the main fix or of an open row. The line says
    /// that the app runs none of the commands, so it sits under them; with
    /// every command in a closed row there is nothing in sight for it to
    /// speak of. The source is the prototype, whose line shows only with
    /// commands (`thingPane` in `app.js`; R807).
    func neverRuns(open: Set<Int>) -> Bool {
        !main.commands.isEmpty
            || others.indices.contains { open.contains($0) && others[$0].opens && !others[$0].commands.isEmpty }
    }
}

/// otherFixesOpenAtFirst gives the rows of "Other fixes" that show open
/// before the person presses one: none, so the pane shows one fix, as the
/// prototype does, except that when the main fix has no command, the first
/// other fix with a command opens. Then the pane of an advisory to read
/// (the Homebrew group with no fixed version) still shows the one command
/// that the person can run, and never more than one command box of a fix
/// shows before a press.
func otherFixesOpenAtFirst(_ fix: PaneFix) -> Set<Int> {
    guard fix.main.commands.isEmpty,
        let first = fix.others.firstIndex(where: { $0.opens && !$0.commands.isEmpty })
    else {
        return []
    }
    return [first]
}

/// OtherFixFolds is which rows of "Other fixes" show open: the view state of
/// the pane of one selected update, kept by `UpdateContent` in
/// `Panel/Pane.swift`, so it starts again for each selected update, as the
/// folds of the plan do. A new scan can change the other fixes of the same
/// update, also while the pane does not draw them (a result hides the fix),
/// and a view sees no such change, so the choice keeps the other fixes that
/// it was made for and counts only for that list. It counts again when a
/// later scan gives that same list again, because its rows are then the
/// rows that the person left open.
struct OtherFixFolds: Equatable {
    /// Choice is a press of the person: the rows left open, and the other
    /// fixes that they are rows of.
    struct Choice: Equatable {
        let rows: Set<Int>
        let others: [PaneFixBlock]
    }

    /// The last choice of the person; nil until the first press, so the
    /// start (`otherFixesOpenAtFirst`) comes from the fix of the moment.
    private(set) var chosen: Choice?

    /// open gives the rows of `fix` that show open. Several rows may be
    /// open at once, as the rows of the status view. A choice made for
    /// other fixes than those of `fix` counts for nothing, because its
    /// indices would open the rows of another list; the rows open at first
    /// show then.
    func open(_ fix: PaneFix) -> Set<Int> {
        let rows = chosen.flatMap { $0.others == fix.others ? $0.rows : nil } ?? otherFixesOpenAtFirst(fix)
        return rows.filter { fix.others.indices.contains($0) && fix.others[$0].opens }
    }

    /// toggle is a click on the row at `index`: it opens a closed row and
    /// closes an open one, and leaves the other rows as they show. A row
    /// that does not open (`PaneFixBlock.opens`) does not change.
    mutating func toggle(_ index: Int, in fix: PaneFix) {
        guard fix.others.indices.contains(index), fix.others[index].opens else { return }
        chosen = Choice(rows: open(fix).symmetricDifference([index]), others: fix.others)
    }
}

/// paneFix gives the fix of `thing` as the pane shows it.
///
/// The main fix is the action of the thing: its steps, all of them as the
/// old detail view showed them, and its command, or the commands of a Docker entry
/// with their folders (`dockerCommands`, R562). Its title shows only when the
/// title of the pane does not say it (`paneTitle`, the rule of the header
/// too, so the two never disagree): a repo, whose title is its name (R172),
/// and an advisory to read, whose title is the name of the thing, so the
/// sentence of the advisory heads its fix.
///
/// "Other fixes" are the other actions of the thing (`otherActions`), each
/// with its title, steps and command, for every kind: the old detail view
/// listed them only for a repo, but the old card of a Homebrew group or of a
/// runtime with an update in another major named them (R749), and the card
/// is gone, so the pane is their place now (inventory Part A,
/// `card-fixes-*`, R807). The copied prompt
/// (`fixPromptActions`) holds the other fixes only for a repo, as today
/// (R666), because an agent that gets the other fix of a runtime could
/// apply the update to another major version by itself; so for the
/// Homebrew group and such a runtime the pane shows more than the prompt
/// holds (R807).
func paneFix(_ thing: Thing) -> PaneFix {
    let docker = dockerCommands(of: thing)
    let mainCommands: [PaneCommand] =
        docker.isEmpty
        ? paneCommands(thing.action)
        : docker.map { PaneCommand(folder: $0.folder, command: $0.command, copy: $0.copy) }
    let title = paneTitle(thing).saysAction(of: thing) ? nil : thing.action.title
    let main = PaneFixBlock(
        title: title, steps: thing.action.steps, commands: mainCommands, commandsFirst: !docker.isEmpty)
    let others = otherActions(of: thing).map {
        PaneFixBlock(title: $0.title, steps: $0.steps, commands: paneCommands($0), commandsFirst: false)
    }
    return PaneFix(main: main, others: others)
}

/// paneCommands gives the one command of an action, with the text of its
/// Copy (`actionCopyText`), or none.
private func paneCommands(_ action: Action) -> [PaneCommand] {
    action.command.isEmpty ? [] : [PaneCommand(folder: "", command: action.command, copy: actionCopyText(action))]
}

/// paneCommandLines is how many lines of a long command the command box of
/// the pane shows before "Show the full command".
let paneCommandLines = 4

/// CommandBoxPlace is where a command box of the panel sits, which decides
/// how wide it is (`commandBoxWidth`) and so how many characters one of its
/// lines holds (`commandLineChars`).
enum CommandBoxPlace: CaseIterable, Sendable {
    /// The commands of "How to fix" (`Panel/FixSection.swift`).
    case pane
    /// The commands of an open entry of the Docker group, and the pull
    /// command of a FROM line that Flare cannot check
    /// (`Panel/DockerPane.swift`). The body of an open entry has no indent,
    /// as the prototype's `.entry-body`, so its box is as wide as the box of
    /// "How to fix". It is a place of its own so that an indent of the entry
    /// body changes only this case of `CommandBoxMeasure.indent`.
    case dockerEntry
    /// A command of an open row of "Other fixes" (`Panel/FixSection.swift`),
    /// whose body sits inside the box of the row, with the padding of a
    /// folder box of the plan on each side.
    case otherFix
    /// A command, a check or a cooldown command of an open step of the repo
    /// plan (`Panel/PlanPane.swift`).
    case planStep
    /// The override snippet of a step of the repo plan, which has no "$" in
    /// front (the prototype's `.cmd.snippet`).
    case planSnippet
}

/// CommandBoxMeasure holds the named parts of the width of a command box and
/// of one character in it, from the views and the prototype.
enum CommandBoxMeasure {
    /// The padding of the pane on each side (`Pane.swift`, the prototype's
    /// `.pane-scroll`).
    static let paneInset: CGFloat = 24
    /// The padding of a folder box of the plan, and of the open row of an
    /// other fix, on each side (the prototype's `.fold-body`).
    static let foldInset: CGFloat = 12
    /// The indent of the body of a plan step (the prototype's `.step-body`).
    static let stepIndent: CGFloat = 30
    /// The padding of the well at the left and at the right of the text
    /// (`CommandBox`).
    static let wellLeading: CGFloat = 12
    static let wellTrailing: CGFloat = 9
    /// The advance of one character of the mono font of 12 points.
    static let advance: CGFloat = 7.42
    /// "$ " in front of a command: two characters of the mono font.
    static let prompt: CGFloat = 2 * advance

    /// indent is what the place of a box takes from the pane's content, on
    /// both sides together.
    static func indent(_ place: CommandBoxPlace) -> CGFloat {
        switch place {
        case .pane, .dockerEntry: return 0
        case .otherFix: return 2 * foldInset
        case .planStep, .planSnippet: return 2 * foldInset + stepIndent
        }
    }
}

/// commandBoxWidth is the widest that a command box at `place` can be on
/// `surface`: the widest pane (`PanelSurface.widestPane`) less the padding of
/// the pane and the indent of the place.
func commandBoxWidth(_ place: CommandBoxPlace, on surface: PanelSurface) -> CGFloat {
    surface.widestPane - 2 * CommandBoxMeasure.paneInset - CommandBoxMeasure.indent(place)
}

/// commandLineChars is the most characters that one line of a command box at
/// `place` can hold on `surface`, for the cap of a long command
/// (`paneCommandIsLong`). The line of a box is widest with no Copy button (a
/// command with a control character, R291): the box less the well and, for a
/// command, "$ ". The count rounds down, so no line holds more characters
/// than it says, and a command that the cap calls long always draws past
/// `paneCommandLines` lines. A box with Copy is narrower and wraps sooner,
/// which keeps that true. The results are 52, 52, 49, 45 and 47 on the menu
/// bar panel (`PanelRowsTests`), and 61, 61, 58, 54 and 56 on the window
/// (`aLineOfTheCountFitsTheDrawnBoxAndOneMoreWraps` checks each count
/// against the drawn text).
func commandLineChars(_ place: CommandBoxPlace, on surface: PanelSurface) -> Int {
    let text = commandBoxWidth(place, on: surface) - CommandBoxMeasure.wellLeading - CommandBoxMeasure.wellTrailing
        - (place == .planSnippet ? 0 : CommandBoxMeasure.prompt)
    return Int((text / CommandBoxMeasure.advance).rounded(.down))
}

/// paneCommandIsLong says whether a command of the pane is long: more than
/// `paneCommandLines` lines once each line wraps at `lineChars`, the count
/// of its box (`commandLineChars`; a line of up to that count is one line, a
/// longer one is that many more, an empty line is one). The count is the
/// least number of lines that the box can draw, because a line never holds
/// more characters than that, so a long command always draws past 4 lines
/// and its button always shows more. Only a long command shows its first
/// lines and "Show the full command"; any other shows whole, also when it
/// wraps to more lines, so the box never hides text without a button. It
/// counts and never measures, so it is the same on every draw (R662).
/// `CodeBlock.isLong` keeps its own cap for the narrower boxes of Settings.
func paneCommandIsLong(_ command: String, lineChars: Int) -> Bool {
    let lines = command.split(separator: "\n", omittingEmptySubsequences: false)
    return lines.reduce(0) { $0 + max(1, ($1.count + lineChars - 1) / lineChars) } > paneCommandLines
}

// MARK: The repo plan (Task 5)

/// PaneBody is what the pane shows under the reason box of an update.
enum PaneBody: Equatable {
    /// The fix plan of a repo (`Panel/PlanPane.swift`), in place of "How to
    /// fix". `neverRuns` says whether "Flare never runs a command." closes
    /// it.
    case plan(neverRuns: Bool)
    /// "How to fix" and "Other fixes" (`paneFix`).
    case fix(PaneFix)
    /// The sections and the entries of the Docker group
    /// (`Panel/DockerPane.swift`), in place of "How to fix" and of the flaws
    /// of the group: each entry shows its own fix and flaws when it opens
    /// (M18). `neverRuns` says whether "Flare never runs a command." closes
    /// them.
    case docker(neverRuns: Bool)

    /// showsFlaws says whether the pane shows the flaws section of its thing
    /// under this body: not for the Docker group, whose flaws show inside
    /// each entry (M18).
    var showsFlaws: Bool {
        if case .docker = self { return false }
        return true
    }
}

/// paneBody gives the body of the pane of `thing`. A repo with a fix plan
/// (`showsPlan`) shows its plan in place of its action, as the old detail
/// view did (repo fix plan design, section 4.0); its other actions are
/// steps of the plan already, so they get no "Other fixes". A repo from an
/// older engine with no plan, and every other kind, shows `paneFix`, with
/// "Other fixes" (R807). The line "Flare never runs a command." closes the
/// plan only when a step of any folder has a command, an optional check or
/// a cooldown command, as it closes `paneFix` only with a command in sight
/// (`PaneFix.neverRuns(open:)`, R807): a plan of notes alone (a Dockerfile
/// to change) has nothing to run.
///
/// The Docker group with entries that show (`group`, the shown group of
/// `Presenter.dockerGroup`) shows its sections (Task 6). The engine gives
/// the group thing counts and no flaw list, and the counts cover the entries
/// that a pending ignore hides, so the group has no flaws section of its
/// own; the flaws of an entry show inside it (M18). The line "Flare never
/// runs a command." closes the sections when an entry or a FROM line that
/// Flare cannot check has a command, by the rule of `paneFix` (R807).
func paneBody(_ thing: Thing, group: ShownDockerGroup? = nil) -> PaneBody {
    if thing.kind == dockerGroupKind, let group {
        let entries = group.entries.contains { !dockerEntryFix($0).commands.isEmpty }
        let lines = !group.sections.dockerOff && group.sections.notChecked.contains { !$0.command.isEmpty }
        return .docker(neverRuns: entries || lines)
    }
    guard showsPlan(thing) else {
        return .fix(paneFix(thing))
    }
    let runs = thing.plan.contains { folder in
        folder.steps.contains { !$0.commands.isEmpty || !$0.checks.isEmpty || !$0.cooldownCommands.isEmpty }
    }
    return .plan(neverRuns: runs)
}

/// PlanPackagesShown is how many packages an open step shows, and the words
/// of the button that shows the rest, or nil for none.
struct PlanPackagesShown: Equatable {
    let count: Int
    let moreWords: String?
}

/// The packages that an open step shows before "Show all N packages" (mockup
/// 4.1, controller ruling on Task 6 of the repo plan build). The prototype of
/// 2026-11-28 shows 6; the number of the old plan view stays (R797).
let planPackagesFolded = 4

/// planPackagesShown gives the packages of an open step of `total` packages:
/// all of them up to `planPackagesFolded`, else the first ones and "Show all
/// N packages", which counts every package of the step, until the person
/// presses it (`showAll`). As today, the button does not fold the list
/// again. A malicious package never waits behind the button
/// (hide-only-on-evidence): the step shows at least its first `malicious`
/// packages, the count of `planMaliciousEnd`, so a step of 5 malicious
/// packages shows 5. This changes the rule of the old plan view, which
/// always showed 4 (R698, R809).
func planPackagesShown(total: Int, malicious: Int = 0, showAll: Bool) -> PlanPackagesShown {
    let folded = max(planPackagesFolded, malicious)
    if showAll || total <= folded {
        return PlanPackagesShown(count: total, moreWords: nil)
    }
    return PlanPackagesShown(count: folded, moreWords: "Show all \(total) packages")
}

/// planMaliciousEnd gives how many packages from the start of a step reach
/// its last malicious package, or 0 with none; `malicious` holds the mark of
/// each package in the order of the step. The engine puts the malicious
/// packages first (`planGroup.prepare` in internal/things/plan.go), so this
/// is their count; the place of the last one is used, so that a malicious
/// package stays in view also when an engine orders a step in another way.
func planMaliciousEnd(_ malicious: [Bool]) -> Int {
    (malicious.lastIndex(of: true) ?? -1) + 1
}

/// manifestHelp gives the tooltip of the small link "line N" of a package
/// (`manifestWords`). The link opens the file, not the line: an editor has
/// no common way to open at a line, and Flare keeps no list of editors
/// (repo fix plan design, section 4.0). So with an editor (`opens`) the
/// tooltip names the file and the line to look at, and never promises to
/// open at the line; with no editor the words are plain text, and the
/// tooltip only names the place.
func manifestHelp(_ package: PlanPackage, opens: Bool) -> String {
    let file = (package.manifest as NSString).lastPathComponent
    if opens {
        return package.line > 0 ? "Open \(file); the package is on line \(package.line)" : "Open \(file)"
    }
    return package.line > 0 ? "\(file), line \(package.line)" : file
}

/// PaneUpdated is the box of the flaws that stay open: the box of a thing
/// that was updated and still has flaws, which the pane shows with no check
/// too (Part B row 22), as the old card did, and the box of a "partly" or "not
/// fixed" result of "Check again" (Part B row 21). It holds the note (the
/// note of `updateNote`, or for a sure result with no update, the headline of
/// the red box), and the flaws that stay open, at most `stillThereShown` of
/// them, then "and N more" (R674).
struct PaneUpdated: Equatable {
    let note: UpdateNote
    /// The flaws that the box lists, each with its tags.
    let rows: [PaneFlawLine]
    /// The count of "and N more", or nil when the box lists every flaw.
    let more: Int?
}

/// PaneFlawLine is one flaw of the updated box with the words after its
/// level. The box shows every tag of `flawTags` with the plain level word,
/// as the flaw rows of the pane do, so one flaw reads the same in both
/// places; the old box showed only "Exploited", with the level word in
/// apricot (R807).
struct PaneFlawLine: Equatable {
    let flaw: Flaw
    let tags: [FlawTag]

    /// Two lines are the same when they name the same flaw with the same
    /// tags. `Flaw` is the decoded engine record and is not Equatable; its ID
    /// names it in the output.
    static func == (a: PaneFlawLine, b: PaneFlawLine) -> Bool {
        a.flaw.id == b.flaw.id && a.tags == b.tags
    }
}

/// paneUpdated gives the box of the flaws that stay open of `thing`, or nil
/// when it has none. With no check (`outcome` nil), `updateNote` gives nil
/// only when the thing was not updated (it has no `updated_at` or no
/// version); an updated thing always has the box, whatever its flaws,
/// because it is on the list. Its flaws are those that a "not fixed" check
/// would list (`flawsStillThere`), with the count that the old card used:
/// the length of the flaw list, else the count of flaws.
///
/// For a "partly" or a "not fixed" result, `thing` is the thing as the output
/// after the check has it, and the box is the updated box of `updateNote`
/// when it gives one (an update, or flaws in doubt, which give the calm
/// look), else the red box
/// with the headline of the result, `CheckWords.partly` or
/// `CheckWords.notFixed`. Every other outcome has no box. A thing with no flaw
/// list shows the headline only, with no "more".
func paneUpdated(_ thing: Thing, outcome: CheckOutcome? = nil, now: Date) -> PaneUpdated? {
    let note: UpdateNote
    let left: (flaws: [Flaw], remaining: Int)
    switch outcome {
    case nil:
        guard let updated = updateNote(thing, outcome: nil, now: now) else { return nil }
        let count = thing.flawList.isEmpty ? thing.flaws : thing.flawList.count
        note = updated
        left = flawsStillThere(.notFixed(count: count), thing: thing)
    case .partly(let fixed, let of, let still)?:
        note =
            updateNote(thing, outcome: outcome, now: now)
            ?? UpdateNote(title: nil, headline: CheckWords.partly(fixed: fixed, of: of, still: still.count), sure: true)
        left = flawsStillThere(.partly(fixed: fixed, of: of, still: still), thing: thing)
    case .notFixed(let count)?:
        note =
            updateNote(thing, outcome: outcome, now: now)
            ?? UpdateNote(title: nil, headline: CheckWords.notFixed(count: count), sure: true)
        left = flawsStillThere(.notFixed(count: count), thing: thing)
    case .fixed?, .couldNotCheck?, .leftList?:
        return nil
    }
    let listed = left.flaws.prefix(stillThereShown).map { PaneFlawLine(flaw: $0, tags: flawTags($0)) }
    let more = !listed.isEmpty && left.remaining > listed.count ? left.remaining - listed.count : nil
    return PaneUpdated(note: note, rows: listed, more: more)
}

/// PaneFlawsShown is how many flaw rows the pane shows, and the link under
/// them, or nil for none (M19).
struct PaneFlawsShown: Equatable {
    let count: Int
    let link: PaneFlawsLink?
}

/// PaneFlawsLink is the link under the flaw rows of the pane.
enum PaneFlawsLink: Equatable {
    /// "Show all N flaws": unfolds every flaw in place.
    case showAll(Int)
    /// "Show the first 5": folds the list again, as the prototype has it.
    case showFirst

    /// The words of the link. The number of "Show the first" is the cap
    /// itself, so the words never name another count than the rows.
    var words: String {
        switch self {
        case .showAll(let total): "Show all \(total) flaws"
        case .showFirst: "Show the first \(paneFlawsFolded)"
        }
    }
}

/// The flaw rows that the pane shows before "Show all N flaws" (M19, R802).
let paneFlawsFolded = 5

/// paneFlawsShown gives the flaw rows of a list of `total` flaws. A list of
/// no more than `paneFlawsFolded` flaws shows them all with no link. A longer
/// list shows the first ones and "Show all N flaws", which counts every flaw
/// of the list, and once the person unfolded it (`showAll`), every flaw and
/// "Show the first 5", which folds it again.
func paneFlawsShown(total: Int, showAll: Bool) -> PaneFlawsShown {
    if total <= paneFlawsFolded {
        return PaneFlawsShown(count: total, link: nil)
    }
    if showAll {
        return PaneFlawsShown(count: total, link: .showFirst)
    }
    return PaneFlawsShown(count: paneFlawsFolded, link: .showAll(total))
}

/// FlawTag is a word of the second line of a flaw row after its level.
enum FlawTag: Equatable {
    case malicious, exploited, likely

    /// The words of the tag. "Used in real attacks" is the plan's word for
    /// an exploited flaw (Task 3), the words of the reason that the panel
    /// shows everywhere else.
    var words: String {
        switch self {
        case .malicious: "Malicious"
        case .exploited: "Used in real attacks"
        case .likely: "Likely to be used soon"
        }
    }

    /// True for a tag in the attack color: only an attack or a malicious
    /// package is red (R690).
    var attack: Bool { self != .likely }
}

/// flawTags gives the tags of a flaw row, in today's order: "Malicious", then
/// "Used in real attacks", or "Likely to be used soon" for a flaw that is
/// likely but not yet used, because a used flaw says more.
func flawTags(_ flaw: Flaw) -> [FlawTag] {
    var tags: [FlawTag] = []
    if flaw.malicious { tags.append(.malicious) }
    if flaw.exploited {
        tags.append(.exploited)
    } else if flaw.likely {
        tags.append(.likely)
    }
    return tags
}

/// FlawMark is the small square in front of a flaw row.
enum FlawMark: Equatable {
    /// Red: used in real attacks, or a malicious package.
    case attack
    /// Red too: a critical flaw.
    case critical
    /// The critical red mixed with gray: a high flaw.
    case high
    /// Quiet: a medium or a low flaw.
    case quiet
    /// A dashed outline: a level that is not rated, or that this app does
    /// not know, as today's square draws it.
    case unrated
}

/// flawMark gives the square of a flaw row: the attack color first, then the
/// level, after the prototype's `.lv`. The prototype makes only an exploited
/// flaw red; a malicious package is red too, because it is an attack
/// wherever the panel shows it (`panelTone(code:)`, R807). Medium and low
/// share one square on purpose: the level word beside it tells them apart,
/// and the square only marks what needs care first.
func flawMark(_ flaw: Flaw) -> FlawMark {
    if flaw.exploited || flaw.malicious { return .attack }
    switch flaw.level {
    case "critical": return .critical
    case "high": return .high
    case "medium", "low": return .quiet
    default: return .unrated
    }
}

/// flawTooltip gives the tooltip of a flaw row: what the row may cut or leave
/// out, the full title and the fix in words (`flawFixWords`, which names the
/// browser of a host browser's flaw), and the address of the advisory, so
/// the person sees where the row goes.
func flawTooltip(_ flaw: Flaw) -> String {
    var lines = [flaw.title, flawFixWords(flaw)]
    if let link = webLink(flaw.url) { lines.append(link.absoluteString) }
    return lines.joined(separator: "\n")
}

// MARK: The actions and the results of the pane (Task 4)

/// PanelLeftButton is a button at the left of the action bar.
enum PanelLeftButton: Equatable {
    /// "Ignore" (R538, R547).
    case ignore
    /// "Check again" (R674).
    case checkAgain
    /// The check runs: `CheckAgainLook.checkingWords` beside the ring, which
    /// turns only when `turns` (it stands still with Reduce motion on). It
    /// takes no press, as the controller refuses a second check.
    case checking(turns: Bool)
    /// "Show again" of a gone update that is ignored (R734).
    case showAgain
    /// "Copy the technical details" of the status view (plan Task 11), with
    /// "Copied" for 2 seconds after a press.
    case copyDetails
}

/// PanelMainButton is the main button at the right of the action bar, with
/// the sign of Return (M7, R798).
enum PanelMainButton: Equatable {
    /// The end button (`cardEndButton`, B4, B5; its name keeps the word of
    /// the old card): open, "Open in <Agent>" or "Copy prompt". Never `.none`, which gives no main button.
    case end(CardEndButton)
    /// "Next" (`CheckWords.next`): after a result that ends the update, or
    /// on a gone result.
    case next
    /// "Scan Now" of the status view, when a scan can help (plan Task 11).
    case scanNow
    /// "Scanning…" of the status view while a scan runs, with the ring,
    /// which turns only when `turns`: the words that the button of the
    /// Health tab had then. It takes no press, as the ring of a check takes none.
    case scanning(turns: Bool)
    /// "Done" of Settings in the pane (R838, point 6): it closes Settings.
    case done

    /// takesPress says whether the button runs a press: every main button
    /// but "Scanning…". Return works only where the key rule also allows it
    /// (`PanelCommand.isEnabled`), which keeps it off for "Done".
    var takesPress: Bool {
        if case .scanning = self { return false }
        return true
    }

    /// showsReturnSign says whether the button shows the sign of Return.
    /// "Done" shows none, because Return does not press it: Return in the
    /// time field of General ends an edit (R838, points 5 and 6).
    var showsReturnSign: Bool {
        self != .done
    }
}

/// SettingsDoneWords are the words of "Done" in the bar of Settings in the
/// pane (R838, point 6). Its tooltip names Escape, its key, with the sign of
/// `PanelCommand.escape`, so the tooltip never names another key.
enum SettingsDoneWords {
    static let title = "Done"
    static var help: String { PanelCommand.escape.help("Close Settings") }
}

/// PanelActions is what the action bar of the pane shows.
struct PanelActions: Equatable {
    let left: [PanelLeftButton]
    let main: PanelMainButton?

    /// True when the bar has no button; the pane then draws no bar (Part B
    /// row 38), and the note of an Ignore sits at its bottom (B14).
    var isEmpty: Bool { left.isEmpty && main == nil }
}

/// checkButton gives the check button of the bar for the state of its check.
private func checkButton(_ state: CheckState?, reduceMotion: Bool) -> PanelLeftButton {
    guard state?.isChecking == true else { return .checkAgain }
    return .checking(turns: CheckAgainLook.of(checking: true, reduceMotion: reduceMotion).turns)
}

/// PaneOffer is what the pane of one update may offer, on the update and on
/// the entries of its Docker group (`paneOffer`). The pane and the tests
/// take it from one rule, so no view decides it on its own.
struct PaneOffer: Equatable {
    /// The update is the one that the pane keeps while its check runs
    /// (`PaneShown.checking`): the bar shows the ring (`panelActions`).
    let kept: Bool
    /// "Ignore" on the update and on its entries.
    let ignore: Bool
    /// "Check again" on the update, in the bar.
    let check: Bool
    /// "Check again" on the entries of its Docker group.
    let entryCheck: Bool
}

/// paneOffer gives what the pane offers: "Ignore" only with an ignore
/// controller (`canIgnore`), not on the update that the pane keeps as it was
/// shown while its check runs (`kept`), and not on a thing that the output
/// does not list (`listed`: the snapshot of a held result over a scan that
/// removed the update), because an Ignore marks what the person saw in the
/// output (R538, R810); "Check again" in the bar with a check controller
/// (`canCheck`; the bar of the kept update shows the ring in its place); and
/// "Check again" on the entries of a Docker group only when the group is not
/// the kept one, whose entries are those that the press saw, and whose view
/// state the settle dropped.
func paneOffer(kept: Bool, listed: Bool, canIgnore: Bool, canCheck: Bool) -> PaneOffer {
    PaneOffer(kept: kept, ignore: canIgnore && !kept && listed, check: canCheck, entryCheck: canCheck && !kept)
}

extension Presenter {
    /// paneOffer gives what the pane offers for what it shows (`paneShown`):
    /// kept for `.checking`, and listed when the output lists the thing. A
    /// pane that shows no update offers nothing, so the pane needs no
    /// fallback of its own.
    func paneOffer(for shown: PaneShown, canIgnore: Bool, canCheck: Bool) -> PaneOffer {
        switch shown {
        case .update(let thing):
            FlareKit.paneOffer(kept: false, listed: self.thing(thing.id) != nil, canIgnore: canIgnore, canCheck: canCheck)
        case .checking(let thing):
            FlareKit.paneOffer(kept: true, listed: self.thing(thing.id) != nil, canIgnore: canIgnore, canCheck: canCheck)
        default:
            FlareKit.paneOffer(kept: false, listed: false, canIgnore: false, canCheck: false)
        }
    }
}

/// panelActions gives the action bar of the pane of `thing`, whose shown
/// check is `check` (`panelShownCheck`). The left buttons follow the rules
/// of the old card: "Ignore" only when it may be offered (`canIgnore`, which the
/// pane takes from `paneOffer`), for a thing that has one (`showsIgnore`: not
/// the Docker group, M2), "Check
/// again" only with a check controller (`canCheck`), and neither after a
/// fixed or a left-list result, which are only snapshots (`offersCardActions`,
/// R538). The main button is "Next" after such a result (R674), else the end
/// button `end` (`cardEndButton`), and none for `.none` (Part B row 38).
func panelActions(
    thing: Thing, check: CheckState?, canIgnore: Bool, canCheck: Bool, end: CardEndButton, reduceMotion: Bool,
    kept: Bool = false
) -> PanelActions {
    var left: [PanelLeftButton] = []
    if offersCardActions(check) {
        if canIgnore && showsIgnore(thing) { left.append(.ignore) }
        // The kept update always shows the ring: a check of the pane runs,
        // also when it is the check of another entry of the Docker group
        // than the one whose state the bar shows.
        let shown = kept ? CheckState.checking : check
        if canCheck { left.append(checkButton(shown, reduceMotion: reduceMotion)) }
    }
    let main: PanelMainButton?
    if check?.endsTheCard == true {
        main = .next
    } else {
        main = end == .none ? nil : .end(end)
    }
    return PanelActions(left: left, main: main)
}

/// panelActions gives the action bar of the pane of `thing` with what the
/// pane may offer (`paneOffer`): the one way the pane and the tests ask it.
func panelActions(
    thing: Thing, check: CheckState?, offer: PaneOffer, end: CardEndButton, reduceMotion: Bool
) -> PanelActions {
    panelActions(
        thing: thing, check: check, canIgnore: offer.ignore, canCheck: offer.check, end: end,
        reduceMotion: reduceMotion, kept: offer.kept)
}

extension Presenter {
    /// paneBar gives the action bar of what the pane shows (`shown`): of one
    /// update (`PaneShown.thing`, also the update that the pane keeps while
    /// its check runs) by `panelActions` with what the pane offers (`paneOffer`) and
    /// the check that it shows (`panelShownCheck`), of a gone result by
    /// `goneActions`, of a Docker group with no entry left by
    /// `noDockerEntryActions`, and none for the rest. The pane draws it and
    /// the keys of the bar read it (`PanelKeyState.bar`), so the two never
    /// differ. `end` gives the end button of an update and its Docker group
    /// (`cardEndButton`, which needs the file check and installed agents of the
    /// view).
    func paneBar(
        _ shown: PaneShown, held: HeldCard?, checks: CheckController?, canIgnore: Bool,
        end: (Thing, ShownDockerGroup?) -> CardEndButton, reduceMotion: Bool, now: Date, notice: Bool = false
    ) -> PanelActions {
        if let thing = shown.thing {
            let offer = paneOffer(for: shown, canIgnore: canIgnore, canCheck: checks != nil)
            let group = paneDockerGroup(thing, kept: offer.kept, now: now)
            let check = panelShownCheck(thing: thing, groupMain: group?.main, held: held) { checks?.state(for: $0) }
            return panelActions(
                thing: thing, check: check, offer: offer, end: end(thing, group), reduceMotion: reduceMotion)
        }
        switch shown {
        case .gone(let id):
            return goneActions(
                paneGoneResult(id, checks: checks), canShowAgain: canIgnore, canCheck: checks != nil,
                reduceMotion: reduceMotion)
        case .noDockerEntryLeft(_, let gone):
            return noDockerEntryActions(gone: gone)
        case .settings:
            return settingsBar
        case .status:
            let reading = healthReading(page: healthPage(output), screen: screen, now: now)
            return statusBar(
                offers: offersScanNow(page: reading.page, problems: reading.problems, now: now),
                scanning: screen.scanning, notice: notice, reduceMotion: reduceMotion)
        case .update, .checking, .advisory, .networkItem, .networkEmpty, .networkSettings, .empty, .notice, .firstScan, .needsUpdate,
            .allClear, .nothing:
            return PanelActions(left: [], main: nil)
        }
    }

    /// paneGoneResult gives the gone result of `id` as the gone pane shows
    /// it: against the update as it was shown, and with the state of its
    /// own check.
    func paneGoneResult(_ id: Thing.ID, checks: CheckController?) -> GoneResult {
        goneResult(
            id: id, shown: lastShown(id), output: output, askedBack: askedBack, check: checks?.state(for: id),
            checkDecidedAt: checks?.decidedAt(for: id))
    }
}

/// settingsBar is the action bar of Settings in the pane (R838, point 6):
/// one main button, "Done", and nothing else, because Settings acts on no
/// update.
let settingsBar = PanelActions(left: [], main: .done)

/// statusBar gives the action bar of the status view (plan Task 11):
/// "Copy the technical details" always, and at the right "Scan Now" only
/// when a scan can help (`offers`, `offersScanNow`), as the main button,
/// which Return presses; while a scan runs, "Scanning…" with the ring in
/// its place, also when no scan could help, as the button of the Health tab
/// showed it before plan Task 12, so a scan that the person started stays in
/// sight until it ends. With a notice (the engine is
/// missing) no scan can run, as ⌘R and the scan button of the header say,
/// so there is no "Scan Now".
func statusBar(offers: Bool, scanning: Bool, notice: Bool, reduceMotion: Bool) -> PanelActions {
    let main: PanelMainButton?
    if notice {
        main = nil
    } else if scanning {
        main = .scanning(turns: !reduceMotion)
    } else {
        main = offers ? .scanNow : nil
    }
    return PanelActions(left: [.copyDetails], main: main)
}

/// goneActions gives the action bar of a gone result (R734, M13). An ignored
/// update offers "Show again" until the person pressed it (`askedBack`),
/// with an ignore controller; an update with no proof offers "Check again"
/// when the app kept it as it was shown (`checkable`), with a check
/// controller. "Next" (`PanelModel.moveOn`) shows for every result, also
/// when the tab has no row left, because no row is selected while the result
/// shows and "Next" is its only way out: with no row it clears the result,
/// and the pane shows the tab as it is (R808). The old gone view had "Next"
/// only for "Fixed", and none when no next item was left (R734); R808
/// changes that for the panel.
func goneActions(_ result: GoneResult, canShowAgain: Bool, canCheck: Bool, reduceMotion: Bool) -> PanelActions {
    var left: [PanelLeftButton] = []
    switch result {
    case .ignored(_, _, let askedBack):
        if canShowAgain && !askedBack { left.append(.showAgain) }
    case .noProof(_, let checkable, let check):
        if checkable && canCheck { left.append(checkButton(check, reduceMotion: reduceMotion)) }
    case .checkFixed, .checkLeftList, .fixed:
        break
    }
    return PanelActions(left: left, main: .next)
}

/// panelShowsGone says whether the pane may show the gone result of a tab
/// in `state`: only while the screen shows the results of a scan (a list,
/// or all clear after the last fix), as the held result does
/// (`drawsHeldCard`). An engine that needs an update empties every tab for a
/// time, so the person's selection is gone there too, but the update did not
/// leave, and "not on the list" with "no proof" would be wrong words; the
/// first scan has no list yet. `PanelModel` keeps the gone result, so it
/// shows again when the results come back and the update is still gone.
func panelShowsGone(_ state: Screen.State) -> Bool {
    state == .things || state == .allClear
}

/// panelShownCheck gives the check result that the pane of `thing` shows.
/// `state` is `CheckController.state(for:)`.
///
/// - A held result shows by the ID of its snapshot, as on the old card.
/// - The Docker group shows the state of its main entry (a check of the
///   group runs on it, R674) only while it runs, through the gate that the
///   old card used (`shownCheck`): its state is the state of one entry, and a done
///   state of an entry shows under that entry in the group's pane
///   (`dockerEntryResult`), as in the old group view.
/// - Any other thing shows its own state while its check runs, and a done
///   state that does not end the update ("partly", "not fixed", "could not
///   check"), as the old detail view did, which the pane replaces. So a
///   result that the person left during the check, or after it ("Next" of a
///   held result, a click on another row), shows again when the update is
///   selected. A done state that ends the update shows only when held,
///   because its bar would be only "Next" with nothing to dismiss. The old
///   card showed such a thing only while its check ran; the pane takes the
///   place of both the old card and the old detail view, so it takes the
///   rule of the old detail view (R808).
func panelShownCheck(
    thing: Thing, groupMain: Thing?, held: HeldCard?, state: (Thing.ID) -> CheckState?
) -> CheckState? {
    if let held { return shownCheck(state(held.snapshot.id), held: true) }
    if let groupMain { return shownCheck(state(groupMain.id), held: false) }
    guard let check = state(thing.id), !check.endsTheCard else { return nil }
    return check
}

/// PaneParts says which parts of the pane of one update show under its
/// header and its result block.
struct PaneParts: Equatable {
    /// True when the reason box and the fix show: the update still needs
    /// its fix.
    let fix: Bool
    /// The heading of the flaws section (`flawsHeading`), or nil for no
    /// flaws section.
    let flawsHeading: String?
}

/// paneParts gives the parts of the pane of a thing with `flaws` flaws whose
/// shown check is `check` (`panelShownCheck`). A fixed result is a snapshot
/// with nothing left to fix, so it has no reason box and no fix, as the old
/// card hid its details (`CheckState.endsTheCard`); it shows the flaws of the
/// snapshot under "Fixed N flaws", the approved picture of the fixed pane
/// (`shots/dark-fixed.png` of the prototype). A result that left the list
/// has no proof of a fix, so it shows no flaws either. Every other state
/// shows the whole pane, with "Fixes N flaws".
func paneParts(check: CheckState?, flaws: Int) -> PaneParts {
    switch check {
    case .done(.fixed, _, _)?:
        PaneParts(fix: false, flawsHeading: flawsHeading(flaws, fixed: true))
    case .done(.leftList, _, _)?:
        PaneParts(fix: false, flawsHeading: nil)
    default:
        PaneParts(fix: true, flawsHeading: flawsHeading(flaws))
    }
}

/// PaneResultLine is a result of the pane that has no flaws to list: its
/// kind, which gives its glyph and its tone, its headline and the lines
/// under it.
struct PaneResultLine: Equatable {
    enum Kind: Equatable {
        /// "Fixed. <name> has no known flaws now.", in the green of a done
        /// act (`#fixed`).
        case fixed
        /// "<name> is no longer on the list.", with no proof of a fix.
        case leftList
        /// "Flare could not check this: <reason>".
        case couldNotCheck
        /// "<name> is ignored." (R734).
        case ignored
        /// "<name> is not on the list after the last scan." (R734).
        case noProof
    }

    let kind: Kind
    let headline: String
    /// The quiet lines under the headline: the count of Docker images that
    /// still need action, what the fix removed and when, "Flare has no proof
    /// that it is fixed.", or "Flare shows it again after the next scan.".
    let lines: [String]
}

/// PaneResult is one result block at the top of the pane.
enum PaneResult: Equatable {
    /// The box of the flaws that stay open (`paneUpdated`).
    case box(PaneUpdated)
    /// A result with no flaws to list.
    case line(PaneResultLine)
}

/// paneResult gives the result block at the top of the pane of `thing`, or
/// nil for none, the switch of the old result view of the card for a done
/// check: "Fixed", "no longer on the list" and "could not check" with the count of
/// Docker images that still need action (`CheckWords.imagesLeft`), and the
/// box of the flaws that stay open for "partly" and "not fixed"
/// (`paneUpdated`). With no result, and while the check runs, it is the
/// updated box of a thing that was updated, as the old card showed it with
/// no press; a running check shows in the action bar ("Checking…",
/// `CheckAgainLook.checkingWords`). This changes the old rule of that
/// result view, whose card showed "Checking <name>…" in place of the box
/// while the check ran (R808):
/// the bar says it now, so the box keeps its place. The result
/// replaces the updated box, so a fixed snapshot of an updated app never
/// also says that its flaws are still open. `thing` is the thing that the
/// pane shows (`mainCard`): the snapshot of a fixed or left result, else the
/// thing after the check.
func paneResult(check: CheckState?, thing: Thing, now: Date) -> PaneResult? {
    guard case .done(let outcome, let name, let imagesLeft)? = check else {
        return paneUpdated(thing, now: now).map(PaneResult.box)
    }
    let left = imagesLeft.flatMap(CheckWords.imagesLeft).map { [$0] } ?? []
    switch outcome {
    case .fixed:
        return .line(PaneResultLine(kind: .fixed, headline: CheckWords.fixed(name), lines: left))
    case .leftList:
        return .line(PaneResultLine(kind: .leftList, headline: CheckWords.leftList(name), lines: left))
    case .couldNotCheck(let why):
        return .line(PaneResultLine(kind: .couldNotCheck, headline: CheckWords.couldNotCheck(why), lines: left))
    case .partly, .notFixed:
        return paneUpdated(thing, outcome: outcome, now: now).map(PaneResult.box)
    }
}

/// paneGone gives the result blocks of a gone result (R734, Part B row 18),
/// with the words of the old gone view: "Fixed" with what the fix removed
/// and when (`CheckWords.fixedCount`, with `checkedAgo` of the done time,
/// none for a row of a dry scan), the ignored line and, after "Show again",
/// "Flare shows it again after the next scan.", and the no proof lines. A
/// check of an update with no proof that ended with no done row adds its own
/// result under them (`paneResult` of `shown`, the update as it was shown),
/// as the old gone view did; a running check shows in the action bar.
func paneGone(_ result: GoneResult, shown: Thing?, now: Date) -> [PaneResult] {
    switch result {
    case .checkFixed(let name):
        return [.line(PaneResultLine(kind: .fixed, headline: CheckWords.fixed(name), lines: []))]
    case .checkLeftList(let name):
        return [.line(PaneResultLine(kind: .leftList, headline: CheckWords.leftList(name), lines: []))]
    case .fixed(let name, let count, let doneAt, _):
        let line = CheckWords.fixedCount(count, ago: doneAt.map { checkedAgo($0, now: now) })
        return [.line(PaneResultLine(kind: .fixed, headline: CheckWords.fixed(name), lines: line.map { [$0] } ?? []))]
    case .ignored(let name, _, let askedBack):
        return [
            .line(
                PaneResultLine(
                    kind: .ignored, headline: CheckWords.ignored(name),
                    lines: askedBack ? [CheckWords.showsAgainAfterScan] : []))
        ]
    case .noProof(let name, _, let check):
        var results: [PaneResult] = [
            .line(PaneResultLine(kind: .noProof, headline: CheckWords.notOnList(name), lines: [CheckWords.noProof]))
        ]
        if case .done? = check, let shown, let result = paneResult(check: check, thing: shown, now: now) {
            results.append(result)
        }
        return results
    }
}

/// SmallNoteLook is what the small note of an Ignore says and how (O6, Part B
/// row 12).
struct SmallNoteLook: Equatable {
    let text: String
    /// The thing that "Undo" shows again, or nil for a note with no Undo.
    let undo: Thing.ID?
    /// True for a note that says that an Ignore or a Show again did not
    /// happen: it has the attack tone, so it never reads as a done ignore
    /// (R550).
    let failed: Bool
    /// The most lines of the words, or nil for no limit: a failed Ignore
    /// gives the engine's reason in full (R550; ruling of the Task 3
    /// review), and a done ignore takes two lines at most.
    let lineLimit: Int?
}

/// smallNote gives the small note of `note`, the note of the bottom line of
/// the old popover (R550): a note with Undo is a done ignore, and a note
/// with no Undo says that Flare did not do what the person asked.
func smallNote(_ note: IgnoreNote) -> SmallNoteLook {
    let failed = note.undo == nil
    return SmallNoteLook(text: note.text, undo: note.undo, failed: failed, lineLimit: failed ? nil : 2)
}

// MARK: What the pane shows

/// PanelSight is what the panel shows at one moment
/// (`Presenter.panelSight`): what the list column draws, what the pane
/// shows, and the state of the keys of the root. `PanelView` draws it and the
/// keys read it at a press, and the walks of the tests read the same, so a
/// key acts on what the person sees.
struct PanelSight {
    /// What the list column shows (`panelList`).
    let list: PanelList
    /// What the header offers (`panelHeaderOffer`).
    let offer: PanelHeaderOffer
    /// The search field shows (`panelSearchShows`).
    let searchShows: Bool
    /// What the list shows for the search (`panelSearchList`): `.off`
    /// while the field does not show.
    let search: PanelSearchList
    /// Grouped advisories for the Advisories list, and the filtered search
    /// state while searching inside Advisories.
    let advisoryGroups: [AdvisoryGroup]
    let advisorySearch: AdvisorySearchList
    /// The selected advisory key in the Advisories list, or nil when covered
    /// by a look or when nothing matches.
    let selectedAdvisory: Advisory.ID?
    /// Grouped Network items and selection for the dedicated Network view.
    let networkSections: [NetworkSection]
    let selectedNetwork: NetworkItem.ID?
    /// A live match can make Network available before the first scan finishes.
    let showsModeSwitch: Bool
    /// The tab of the list (`panelTab`).
    let tab: UrgencyTab
    /// The tab that the tab bar raises: the tab of the list, and none while
    /// the results of a search, or its words of no match, show, because
    /// they come from every tab (the prototype raises no tab then).
    let raisedTab: UrgencyTab?
    /// The groups of the tab, with a held row at its place.
    let groups: [ReasonGroup]
    /// The rows of the groups, in their order.
    let rows: [Thing.ID]
    /// The row that the list marks: the preview while results show, else
    /// the selection of the tab (`panelSelection`); none while the status
    /// view or Settings shows.
    let selection: Thing.ID?
    /// The row from which up and down step (`panelStep`): the row that the
    /// list marks, and under the status view the selection of the tab that
    /// the view covers, so a step acts as with no status view.
    let stepFrom: Thing.ID?
    /// The status view shows in the pane (plan Task 11): the status line
    /// looks pressed. False while Settings shows, which covers it.
    let statusShows: Bool
    /// Settings shows in the pane (R838): the views and the keys read it.
    let settingsShows: Bool
    /// What the pane shows, and for which tab and row.
    let pane: PaneSight
    /// The rows of up and down (`panelKeyRows`).
    let keyRows: [PanelKeyRow]
    /// The place of the gone result that the pane shows in its tab, from
    /// which up and down go on (`panelStep`), or nil.
    let gone: Int?
    /// The key state of the root (`panelKeyState`); the action bar and the
    /// note add their parts (`PanelKeyState.bar`, `note`).
    let keys: PanelKeyState
}

/// PaneSight is what the pane shows, with the tab, the rows and the held
/// result that its presses act on. While the search previews a result, it is
/// that update in its own tab as the output lists it, with no held result,
/// and `preview` names it, so the first press that acts commits it first
/// (`commitPreview`).
struct PaneSight {
    /// The tab of the pane: the tab of the list, or the tab of the preview.
    let tab: UrgencyTab
    /// The rows of that tab, for the place of the shown row
    /// (`paneEyebrow`).
    let rows: [Thing.ID]
    /// The row that the list marks for the pane, the group row for the
    /// Docker group, or nil.
    let selection: Thing.ID?
    /// The held result that the pane may show, nil for a preview.
    let held: HeldCard?
    /// What the pane shows.
    let shown: PaneShown
    /// The result of the search that the pane previews, or nil.
    let preview: PanelKeyRow?

    /// row is the row that a press of the pane acts on and makes the
    /// person's choice: for a pane of an update, `row(showing:)`; else the
    /// marked row, or nil.
    var row: Thing.ID? {
        switch shown {
        case .update(let thing), .checking(let thing): row(showing: thing)
        // The status view, Settings and an advisory act on no update row: a
        // press there claims none.
        case .status, .settings, .advisory, .networkItem, .networkEmpty, .networkSettings: nil
        default: selection
        }
    }

    /// row(showing:) is the row of a pane that shows `thing`: the marked row
    /// (the group row for the Docker group), else the update itself, which
    /// the pane keeps while its check runs with no row of the list marked.
    func row(showing thing: Thing) -> Thing.ID {
        selection ?? thing.id
    }
}

/// PaneShown is what the pane of a tab shows.
enum PaneShown {
    /// The selected update, as `mainCard` gives it.
    case update(Thing)
    /// The selected advisory in the Advisories list: neutral details with no
    /// action prompts.
    case advisory(Advisory)
    /// The selected Network item in the dedicated Network view: flow card and
    /// trace details kept visually apart from CVE updates.
    case networkItem(NetworkItem)
    /// Calm empty state shown when the person opens Network and nothing is flagged.
    case networkEmpty
    /// The filter has its own controls because its lifetime is independent of scans.
    case networkSettings
    /// The update of a "Check again" of the pane that still runs while the
    /// tab of the press no longer lists it (it was fixed, left the list, or
    /// moved to another tab): the update as it was shown
    /// (`PanelRun.shown`, the thing of the pane at the press, else
    /// `Presenter.lastShown`), with the ring in the bar (R810, the update
    /// stays until its check ends).
    case checking(Thing)
    /// The gone result of a selection of the person that left (M13).
    case gone(Thing.ID)
    /// The calm block of an empty tab.
    case empty(UrgencyTab)
    /// The Docker group that the output still lists with no entry left to
    /// show: every entry is ignored or put aside (Part B row 25). `gone` is
    /// true when its row left the list and no row is selected, so "Next" is
    /// the way on.
    case noDockerEntryLeft(Thing.ID, gone: Bool)
    /// The notice of a bundle with no engine, in the warning block (Part B
    /// row 1): no scan can run, so it is the one thing to say.
    case notice
    /// The block of the first scan (`firstScanMessage`, Part B row 3).
    case firstScan
    /// The block of an engine that needs an update (`NeedsUpdateWords`,
    /// Part B row 2).
    case needsUpdate
    /// The all clear block (`allClearWords`).
    case allClear
    /// Nothing: the results of a scan list rows, and no row is selected
    /// yet (the moment before the first settle).
    case nothing
    /// The status view (plan Task 11, O3), which covers every other pane
    /// while it shows, in every state of the screen.
    case status
    /// Settings (R838, point 1), which covers every other pane while it
    /// shows, also the status view, in every state of the screen. Its tab is
    /// `PanelModel.settings`, the one place that keeps it.
    case settings

    /// thing is the update of a pane of one update: the selected update, or
    /// the update that the pane keeps while its check runs; nil for every
    /// other pane. The bar of the pane (`Presenter.paneBar`) and the press
    /// of its main button (`pressBar`) both read it, so the bar never draws
    /// a main button that its press does not run (R810, point 13).
    var thing: Thing? {
        switch self {
        case .update(let thing), .checking(let thing): thing
        default: nil
        }
    }
}

/// paneShown gives what the pane of `tab` shows, in this order: the notice
/// of a bundle with no engine (`notice`), which wins over every state
/// because no scan can run (the old popover showed only the notice); the
/// update of the selected row (`selection`, with `thing` from `mainCard`,
/// nil when no thing backs it); else, when no row is selected and the screen
/// shows the results of a scan (`panelShowsGone`), the update as it was shown
/// (`checking`) while the check that took it off the tab still runs, or the
/// gone result of the tab (`gone`); else the calm block of an empty tab
/// (`panelEmptyTab`); else the block of the state with no list (M21, R804):
/// the first scan, an engine that needs an update, or all clear, also after
/// "Next" on a gone result in the all clear state; else nothing.
///
/// The app applies the output of a check before the check ends (the
/// scheduler awaits `afterResult` in between), so for a moment the update
/// is gone and its result is not there yet. The gone result would say
/// "Fixed" with "Next", or "no proof", before the check ends, and its "Next"
/// would end a result that the person has not seen; so the pane keeps the
/// update with "Checking…" until the held result or the gone result takes
/// its place (R810, the update stays until its check ends). The same holds
/// for an update that moved to another tab: the follow of the settle gives
/// the tab of the press the row at its place, which would show with its own
/// buttons before the result comes. `checking` is the kept update
/// (`PanelModel.kept`, `Presenter.paneShown`).
///
/// The Docker group whose entries are all ignored or put aside
/// (`noDockerEntry`, `Presenter.noDockerEntryLeft`) says so in place of
/// its pane, or of its gone result, as the old group view did ("No Docker
/// entry is left to show"): the output still lists the group, so "not on the
/// list" and "no proof" would be wrong words. Its row leaves the list then,
/// so after the Ignore of the last entry the selection of the person becomes
/// the gone result of the group, and an Undo selects the group again (the
/// settle of a gone thing that its tab lists again).
func paneShown(
    tab: UrgencyTab, selection: Thing.ID?, thing: Thing?, gone: Thing.ID?, state: Screen.State, rows: [Thing.ID],
    checking: Thing? = nil, noDockerEntry: (Thing.ID) -> Bool = { _ in false }, notice: Bool = false
) -> PaneShown {
    if notice { return .notice }
    if let selection, let thing {
        return noDockerEntry(selection) ? .noDockerEntryLeft(selection, gone: false) : .update(thing)
    }
    if selection == nil, panelShowsGone(state) {
        if let checking { return .checking(checking) }
        if let gone { return noDockerEntry(gone) ? .noDockerEntryLeft(gone, gone: true) : .gone(gone) }
    }
    if let empty = panelEmptyTab(tab, state: state, rows: rows) { return .empty(empty) }
    switch state {
    case .firstScan: return .firstScan
    case .needsUpdate: return .needsUpdate
    case .allClear: return .allClear
    case .things: return .nothing
    }
}

extension Presenter {
    /// paneShown gives what the pane of `tab` shows for the selection of
    /// the list (`panelSelection`) and its rows: the thing of the selection
    /// as `mainCard` gives it, the gone result of the model, and the update
    /// as it was shown while a "Check again" that took it off the tab still
    /// runs (`panelKept`). The pane and the tests both call it.
    func paneShown(
        tab: UrgencyTab, selection: Thing.ID?, rows: [Thing.ID], held: HeldCard?, model: PanelModel,
        notice: Bool = false
    ) -> PaneShown {
        let kept = panelKept(in: tab, model: model)
        return FlareKit.paneShown(
            tab: tab, selection: selection,
            thing: selection.flatMap { mainCard(held: held, stepperCurrent: $0, thing: thing)?.thing },
            gone: model.gone[tab]?.id, state: screen.state, rows: rows,
            checking: kept.flatMap { $0.shown ?? lastShown($0.row)?.thing },
            noDockerEntry: noDockerEntryLeft, notice: notice)
    }

    /// panelSight gives what the panel shows now, from the model, the held
    /// result, the notice and the focus of the search field: the list column
    /// (`panelList`, `panelHeaderOffer`, the search, the tab of `panelTab`
    /// with its groups and rows, a held row at its place, and the row that
    /// the list marks), the pane, and the key state of the root. With no
    /// search, or an empty query, the list and the pane are those of the tab
    /// (`panelSelection`, `paneShown`). While results show, the list marks
    /// the preview (`panelPreview`) and the pane shows that update in its tab
    /// as the output lists it, with no held result and no kept pane, which
    /// show again when the search closes (B10). With no match the pane shows
    /// nothing and has no bar, so no key of the bar acts. While the status
    /// view shows, the pane is the status view (`.status`), before every
    /// other pane, and the list marks no row; Settings (`.settings`) covers
    /// the pane in the same way, also over the status view (R838). `PanelView` draws it, and the
    /// walks of the tests read it.
    func panelSight(model: PanelModel, held: HeldCard?, notice: Bool, searchFocused: Bool = false) -> PanelSight {
        let tab = panelTab(held: held, shown: shownTab, kept: model.keptTab)
        let groups = panelGroups(of: tab, held: held, presses: model.presses)
        let rows = groups.flatMap(\.ids)
        let list = panelList(mode: model.mode, screen: screen, notice: notice, rows: rows)
        let offer = panelHeaderOffer(
            state: screen.state, notice: notice, ignoredCount: ignoredCount, advisoryCount: advisoryCount,
            mode: model.mode)
        let searchShows = panelSearchShows(search: model.search?.query, list: list, offer: offer)
        let search: PanelSearchList = list == .updates && searchShows ? panelSearchList(model.search?.query) : .off
        let allAdvisoryGroups = list == .advisories ? advisoryGroups(advisories) : []
        let advisorySearch: AdvisorySearchList =
            list == .advisories && searchShows ? advisorySearchList(model.search?.query, advisories: advisories) : .off
        let advisoryRows = allAdvisoryGroups.flatMap { $0.advisories.map(\.key) }
        let allNetworkSections = list == .networkList ? FlareKit.networkSections(networkItems) : []
        let networkRowIDs = allNetworkSections.flatMap { $0.items.map(\.id) }
        let pane: PaneSight
        let pickedAdvisory: Advisory.ID?
        let pickedNetwork: NetworkItem.ID?
        if list == .advisories {
            pickedNetwork = nil
            switch advisorySearch {
            case .off:
                pickedAdvisory = model.selectedAdvisory.flatMap { advisoryRows.contains($0) ? $0 : nil }
                    ?? advisoryRows.first
            case .results, .noMatch:
                pickedAdvisory = advisoryPreview(model.search?.pick, in: advisorySearch)
            }
            let shown = advisories.first { $0.key == pickedAdvisory }.map(PaneShown.advisory) ?? .nothing
            pane = PaneSight(tab: tab, rows: rows, selection: nil, held: nil, shown: shown, preview: nil)
        } else if list == .networkList {
            pickedAdvisory = nil
            pickedNetwork = model.selectedNetwork.flatMap { networkRowIDs.contains($0) ? $0 : nil } ?? networkRowIDs.first
            let shown = networkItems.first { $0.id == pickedNetwork }.map(PaneShown.networkItem) ?? .networkEmpty
            pane = PaneSight(tab: tab, rows: rows, selection: nil, held: nil, shown: shown, preview: nil)
        } else {
            pickedAdvisory = nil
            pickedNetwork = nil
            switch search {
            case .off:
                let selection = panelSelection(
                    tab: tab, selected: model.selected[tab], held: held, state: screen.state, rows: rows,
                    kept: panelKept(in: tab, model: model)?.row)
                pane = PaneSight(
                    tab: tab, rows: rows, selection: selection, held: held,
                    shown: paneShown(tab: tab, selection: selection, rows: rows, held: held, model: model, notice: notice),
                    preview: nil)
            case .results:
                pane = panePreview(panelPreview(model.search?.pick, in: search), tab: tab, notice: notice)
            case .noMatch:
                pane = PaneSight(tab: tab, rows: rows, selection: nil, held: nil, shown: .nothing, preview: nil)
            }
        }
        let keyRows = panelKeyRows(
            list: list, search: search, tab: tab, rows: rows, advisoryRows: advisoryRows,
            advisorySearch: advisorySearch, networkRows: networkRowIDs)
        var gone: Int?
        switch pane.shown {
        case .gone, .noDockerEntryLeft(_, gone: true): gone = model.gone[tab]?.index
        default: gone = nil
        }
        // The list under the Ignored, Advisories or Network list, which a tab key would show.
        let under = panelList(mode: .updates, screen: screen, notice: notice, rows: rows)
        let keys = panelKeyState(
            list: list, under: under, offer: offer, keyRows: keyRows, searchShows: searchShows,
            searchFocused: searchFocused, scanning: screen.scanning, notice: notice, mode: model.mode)
        let raised: UrgencyTab?
        if case .off = search { raised = tab } else { raised = nil }
        // The status view and Settings cover the pane of the tab, in every
        // state of the screen (plan Task 11, R838 point 1). Each is a look:
        // the list marks no row, and the pane under it, with its selection,
        // its held result and its gone result, stays as it is, so up and down
        // step from that selection and from the place of that gone result,
        // and the pane shows it again when the look closes. The model never
        // shows both; if both were set, Settings covers the status view, so
        // the sight still gives one answer and the keys of one look.
        let settingsShows = model.settings != nil
        let statusShows = model.status != nil && !settingsShows
        let editingNetwork = list == .networkList && model.networkSettings
        let look: PaneShown? = settingsShows ? .settings : statusShows ? .status : editingNetwork ? .networkSettings : nil
        let shownPane =
            look.map { PaneSight(tab: tab, rows: rows, selection: nil, held: nil, shown: $0, preview: nil) } ?? pane
        let visibleAdvisory = look == nil ? pickedAdvisory : nil
        let visibleNetwork = look == nil ? pickedNetwork : nil
        let stepFrom: String?
        switch list {
        case .advisories: stepFrom = pickedAdvisory
        case .networkList: stepFrom = pickedNetwork
        default: stepFrom = pane.selection
        }
        // A new connection is reviewable even if the scan hasn't returned yet.
        let showsModeSwitch = list == .updates || list == .allClear || list == .networkList
            || (!notice && model.mode == .updates && !inbox.items.isEmpty)
        var lookKeys = keys
        lookKeys.statusShows = statusShows
        // The address field must receive digits and arrows just like a field in Settings.
        lookKeys.settingsShows = settingsShows || editingNetwork
        return PanelSight(
            list: list, offer: offer, searchShows: searchShows, search: search,
            advisoryGroups: allAdvisoryGroups, advisorySearch: advisorySearch, selectedAdvisory: visibleAdvisory,
            networkSections: allNetworkSections, selectedNetwork: visibleNetwork, showsModeSwitch: showsModeSwitch,
            tab: tab, raisedTab: raised,
            groups: groups, rows: rows, selection: shownPane.selection, stepFrom: stepFrom,
            statusShows: statusShows, settingsShows: settingsShows, pane: shownPane, keyRows: keyRows, gone: gone,
            keys: lookKeys)
    }

    /// panePreview gives the pane of the result `preview` of the search: the
    /// update in its own tab as the output lists it, with no held result
    /// and no gone result, or nothing when no result is previewed.
    private func panePreview(_ preview: PanelKeyRow?, tab: UrgencyTab, notice: Bool) -> PaneSight {
        guard let preview else {
            return PaneSight(tab: tab, rows: [], selection: nil, held: nil, shown: .nothing, preview: nil)
        }
        let rows = panelGroups(of: preview.tab, held: nil, presses: [:]).flatMap(\.ids)
        let shown = FlareKit.paneShown(
            tab: preview.tab, selection: preview.id,
            thing: mainCard(held: nil, stepperCurrent: preview.id, thing: thing)?.thing, gone: nil,
            state: screen.state, rows: rows, noDockerEntry: noDockerEntryLeft, notice: notice)
        return PaneSight(tab: preview.tab, rows: rows, selection: preview.id, held: nil, shown: shown, preview: preview)
    }

    /// panelKept gives the run of a "Check again" that still runs and whose
    /// row the rows of `tab` in the output no longer hold (`PanelModel.kept`):
    /// the pane keeps the update of the run as it was shown, and the list
    /// marks no row. The pane, the list and the tests all ask it. A held
    /// result of the tab needs no rule here: when it draws a row, that row is
    /// the selection (`panelSelection`), which the pane shows first.
    func panelKept(in tab: UrgencyTab, model: PanelModel) -> PanelModel.PanelRun? {
        model.kept(in: tab, listed: panelGroups(of: tab, held: nil, presses: [:]).flatMap(\.ids))
    }

    /// paneDockerGroup gives the shown Docker group of `thing` in the pane:
    /// the group of the output, or, for the update that the pane keeps while
    /// its check runs (`PaneShown.checking`), the group as it was shown,
    /// which the output no longer lists or lists in another tab with other
    /// entries. It is nil for any other thing.
    func paneDockerGroup(_ thing: Thing, kept: Bool, now: Date) -> ShownDockerGroup? {
        if !kept, let group = dockerGroup(thing.id) { return group }
        guard kept, thing.kind == dockerGroupKind, let docker = thing.docker else { return nil }
        let hidden = Set(pendingIgnores.filter(\.state.hidesThing).map(\.thingID))
        return shownDockerGroup(docker, hidden: hidden, now: now)
    }
}

extension Presenter {
    /// askedBack gives the IDs of the things that the person asked back with
    /// Undo or "Show again" while their marks are not yet removed
    /// (`PendingIgnore.State.asksBack`): a gone result of such a thing says
    /// "Flare shows it again after the next scan." (`goneResult`).
    var askedBack: Set<Thing.ID> {
        Set(pendingIgnores.filter(\.state.asksBack).map(\.thingID))
    }
}

// MARK: The Docker group (Task 6)

/// PaneHeaderWords are the title, the count beside it and the subtitle of
/// the header of the pane.
struct PaneHeaderWords: Equatable {
    let title: String
    /// The words of the count beside the title ("· 6"), or nil for none.
    var count: String? = nil
    let subtitle: String?
}

/// PaneTitle is what the title of the pane of an update says, the one rule
/// that the header (`paneHeaderWords`) and the fix (`paneFix`) read.
enum PaneTitle: Equatable {
    /// The title of the action, with the name of the thing in front
    /// (`lead`) only for a Docker entry whose title does not hold it.
    case action(lead: String?)
    /// The name of the thing alone.
    case name

    /// saysAction says whether the header shows the title of the action of
    /// `thing`, so the main fix needs no title of its own.
    func saysAction(of thing: Thing) -> Bool {
        switch self {
        case .action: true
        case .name: thing.name == thing.action.title
        }
    }
}

/// paneTitle gives the title of the pane of `thing`.
///
/// A repo with a name is its name, as its row (R172). An advisory to read
/// (`check_advisory`) with a name is its name too: the engine's title of
/// such an action is a whole sentence that holds the name ("Flare cannot
/// tell which versions of <name> have this flaw: check the advisory"), too
/// long for a title, and a name in front of it would say the name twice; the
/// sentence heads the fix instead (`paneFix`). Every other update is the
/// title of its action alone, with no name in front, because the subtitle
/// under it names the thing (`detailSubtitle`: "python 3.9 · <place>"), and
/// a name in front would say it twice ("python 3.9 Update the Command Line
/// Tools").
///
/// The Docker group and a Docker entry are outside this rule and keep the
/// words of `rowTitle`: the header of the group is its own
/// (`paneHeaderWords`), and the pane of a held main entry has the name in
/// front when the title of the entry does not hold it.
func paneTitle(_ thing: Thing) -> PaneTitle {
    switch thing.kind {
    case dockerGroupKind, "docker_entry":
        return .action(lead: rowTitle(thing).lead)
    case "repo":
        return thing.name.isEmpty ? .action(lead: nil) : .name
    default:
        return thing.action.type == "check_advisory" && !thing.name.isEmpty ? .name : .action(lead: nil)
    }
}

/// paneHeaderWords gives the title and the subtitle of the pane of `thing`:
/// the title of `paneTitle`, and under it `detailSubtitle` (M10) when the
/// title is the action's, or the place alone (none with no place) when the
/// title is the name, so the header never says the name twice (R830). The
/// Docker group is the exception:
/// the engine gives it the title of one entry, and its pane shows every
/// entry, so its title is its name ("Docker images", the title of the old
/// group view) and its subtitle the summary line of the entries that show
/// (`dockerSummaryLine`, the first line of the old group view; the
/// prototype's subtitle too). A group with every count at 0, or with no
/// entry left to show, has no subtitle, as the old view had no line then.
/// Beside its title the group has the count of the entries that show, in
/// the words of the header of the old group view ("Docker images · 6").
func paneHeaderWords(_ thing: Thing, group: ShownDockerGroup?) -> PaneHeaderWords {
    if thing.kind == dockerGroupKind {
        let summary = group.map { dockerSummaryLine($0.sections.summary, dockerOff: $0.sections.containersSeenBefore) } ?? ""
        return PaneHeaderWords(
            title: thing.name, count: group.map { "· \($0.entries.count)" }, subtitle: summary.isEmpty ? nil : summary)
    }
    switch paneTitle(thing) {
    case .name:
        return PaneHeaderWords(title: thing.name, subtitle: thing.location.isEmpty ? nil : thing.location)
    case .action(let lead):
        return PaneHeaderWords(
            title: [lead, thing.action.title].compactMap { $0 }.joined(separator: " "), subtitle: detailSubtitle(thing))
    }
}

/// paneReasonThing gives the thing whose reason the reason box of the pane of
/// `thing` shows: the main entry of the Docker group, whose sign and effort
/// the group row shows too (R571), so that a pending ignore of the entry that
/// is used in real attacks takes "Used in real attacks" out of the pane at
/// once, as it takes the row out of that group; else the thing itself.
func paneReasonThing(_ thing: Thing, group: ShownDockerGroup?) -> Thing {
    thing.kind == dockerGroupKind ? group?.main ?? thing : thing
}

/// paneTileInDoubt says whether the tile of the pane header has the dashed
/// outline of doubt. It reads the thing of the reason box
/// (`paneReasonThing`: the shown main entry for the Docker group), so the
/// tile and the reason box never disagree on doubt.
func paneTileInDoubt(_ thing: Thing, group: ShownDockerGroup?) -> Bool {
    panelInDoubt(paneReasonThing(thing, group: group))
}

/// dockerEntryReason gives the reason parts of an open entry of the Docker
/// group, which the entry shows above its fix: the engine's sentence of its
/// reason, its detail and its not checked line (`paneReason`), as the old
/// detail view of an entry did. A place that Flare did not check is never
/// shown without a word (doubt-means-not-sure). The main entry gives none,
/// because the reason box at the top of the pane shows its reason already
/// (`paneReasonThing`).
func dockerEntryReason(_ entry: Thing, group: ShownDockerGroup, sentence: (String) -> String?) -> PaneReason? {
    entry.id == group.main.id ? nil : paneReason(entry, sentence: sentence)
}

/// dockerCheckStates gives the state of the check of each entry that has
/// one, by its ID, for the pane to draw. Two entries with one ID (an output
/// that this app does not expect) keep the first, and never stop the app.
func dockerCheckStates(_ entries: [Thing], state: (Thing.ID) -> CheckState?) -> [Thing.ID: CheckState] {
    Dictionary(
        entries.compactMap { entry in state(entry.id).map { (entry.id, $0) } }, uniquingKeysWith: { first, _ in first })
}

/// dockerEntryToggle gives the open entry after a click on the row of
/// `entry`, when `open` is the entry that is open now: one entry is open at
/// a time, so a click opens the row and closes the open one, and a click on
/// the open row closes it (R697).
func dockerEntryToggle(open: Thing.ID?, entry: Thing.ID) -> DockerViewState.Open {
    open == entry ? .none : .entry(entry)
}

/// ReasonWordInk is the color of the reason word of a row: the words color
/// of a tone, or `t2` for a calm reason.
enum ReasonWordInk: Equatable {
    case tone(PanelTone)
    case t2
}

/// dockerReasonWordInk gives the color of the reason word on the second
/// line of an entry: only a threat has a color (O7), and a calm word is
/// `t2`, not `t1`, so it stays quieter than the title above it.
func dockerReasonWordInk(_ entry: Thing) -> ReasonWordInk {
    let tone = panelTone(of: entry)
    return tone == .calm ? .t2 : .tone(tone)
}

/// dockerEntryFix gives the fix of an open entry of the Docker group: its
/// commands first, with their folders (`dockerCommands`, R562), then the
/// steps that the old group view showed (`dockerEntrySteps`: the visible
/// steps, and the one plain step of an advisory to read). An entry of an
/// older engine with no commands shows the command of its action, as the
/// old detail view of the entry did (`paneFix`), because the pane has no
/// "Details" any more (O1). The row of the entry names it, so the fix has no
/// title.
func dockerEntryFix(_ entry: Thing) -> PaneFixBlock {
    let fix = paneFix(entry).main
    return PaneFixBlock(
        title: nil, steps: dockerEntrySteps(entry), commands: fix.commands, commandsFirst: fix.commandsFirst)
}

/// dockerEntryResult gives the result block under an open entry: the result
/// of a check of that entry that ended (`paneResult`), and nothing while it
/// runs (the button of the entry says "Checking…", R808) or with no check.
/// `paneResult` gives the updated box with no result, which the old group
/// view never showed under an entry.
func dockerEntryResult(_ state: CheckState?, entry: Thing, now: Date) -> PaneResult? {
    guard case .done? = state else { return nil }
    return paneResult(check: state, thing: entry, now: now)
}

/// paneTopResult gives the result block at the top of the pane of `thing`
/// whose shown check is `check` (`panelShownCheck`): `paneResult`, and for
/// the Docker group with none, the result of the last "Check again" of an
/// entry whose entry left the group (`dockerLostResult`: fixed, or no longer
/// on the list), because its row and the result under it are gone (R697).
/// `state` is `CheckController.state(for:)`, and `docker` the view state of
/// the group's pane, which keeps that entry.
func paneTopResult(
    check: CheckState?, thing: Thing, group: ShownDockerGroup?, docker: DockerViewState,
    state: (Thing.ID) -> CheckState?, now: Date
) -> PaneResult? {
    if let result = paneResult(check: check, thing: thing, now: now) { return result }
    guard let group, let checked = docker.checked,
        let lost = dockerLostResult(checked: checked, in: group, state: state(checked.id))
    else { return nil }
    return paneResult(check: lost, thing: checked, now: now)
}

/// notCheckedCopyText gives what Copy gives for the pull command of a FROM
/// line that Flare cannot check, or nil for no Copy: the command as it is,
/// and nil with a control character, because a terminal takes a pasted
/// control character as a key (R291).
func notCheckedCopyText(_ from: DockerFrom) -> String? {
    from.command.isEmpty || Copied.holdsControl(from.command) ? nil : from.command
}

/// DockerRepoTitles are the headings of one repo in the pane of the Docker
/// group: its Dockerfiles, and the images built from it.
struct DockerRepoTitles: Equatable {
    let dockerfiles: String
    let built: String
}

/// dockerRepoTitles gives the headings of `repo`: "Dockerfiles · <repo>" and
/// "Built on this Mac · <repo>", with the name of the repo, else its path, so
/// a row needs only its line (R697, controller ruling 3).
func dockerRepoTitles(_ repo: DockerRepo) -> DockerRepoTitles {
    let name = repo.name.isEmpty ? repo.location : repo.name
    return DockerRepoTitles(
        dockerfiles: "\(DockerSection.dockerfiles.title) · \(name)", built: "\(DockerSection.built.title) · \(name)")
}

/// The words of the pane of a Docker group with no entry left to show (Part
/// B row 25), the words of the old group view.
enum NoDockerEntryWords {
    static let title = "No Docker entry is left to show"
}

/// noDockerEntryActions gives the action bar of a Docker group with no entry
/// left to show: "Next" when its row left the list and no row is selected,
/// the one way on of a gone result (R808); none while its row is still the
/// selection, which lasts only until the next settle.
func noDockerEntryActions(gone: Bool) -> PanelActions {
    PanelActions(left: [], main: gone ? .next : nil)
}

extension Presenter {
    /// noDockerEntryLeft says whether the output lists `id` as the Docker
    /// group and no entry of it shows (every entry is ignored or put aside),
    /// so its pane says so (`paneShown`).
    func noDockerEntryLeft(_ id: Thing.ID) -> Bool {
        thing(id)?.kind == dockerGroupKind && dockerGroup(id) == nil
    }

    /// dockerIgnoredRows gives the ignored entries of the Docker group, which
    /// its pane lists with "Show again", as the old group view did: the rows
    /// of every tab of the Ignored list (`ignoredRows`) that are Docker
    /// entries.
    var dockerIgnoredRows: [IgnoredRow] {
        ignoredRows(output: screen.ignored, pending: pendingIgnores).filter { $0.kind == "docker_entry" }
    }
}
