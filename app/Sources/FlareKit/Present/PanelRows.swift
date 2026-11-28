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
/// row, so it has none, and neither has a result that ends the update
/// (`CheckState.endsTheCard`): a fixed update is not the thing to do first.
/// `check` is the check that the pane shows (`panelShownCheck`).
func paneEyebrow(tab: UrgencyTab, index: Int?, check: CheckState?) -> String? {
    guard check?.endsTheCard != true, let index, tab == .urgent, index == 0 else { return nil }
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
/// "Dependabot" of a repo (Part B row 29). Today the Dependabot page of a
/// repo is in the menu of its editor button; Task 5 of the plan brings that
/// button to the pane and decides the link there, so until then the link
/// shows on its own, as it does today with no editor. Every link opens only
/// a web page that `webLink` let through when the output was read.
func paneLinks(_ thing: Thing) -> [PaneLink] {
    var links: [PaneLink] = []
    if let notes = releaseNotesLink(for: thing) {
        links.append(PaneLink(words: "Release notes", url: notes))
    }
    if thing.kind == "repo", let dependabot = thing.dependabotURL {
        links.append(PaneLink(words: "Dependabot", url: dependabot))
    }
    return links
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
/// engine's sentence of the code (the words of today's detail view).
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
    /// it.
    let title: String?
    let steps: [String]
    let commands: [PaneCommand]
    /// True when the commands come before the steps: a Docker entry gives
    /// its commands first and its steps after them (R562).
    let commandsFirst: Bool

    /// isEmpty says whether the block has nothing to show, so the pane leaves
    /// out its heading too.
    var isEmpty: Bool { title == nil && steps.isEmpty && commands.isEmpty }
}

/// PaneFix is the fix of the pane of an update that is not a repo with a plan
/// and not the Docker group: "How to fix", "Other fixes" and whether the line
/// "Flare never runs a command." shows.
struct PaneFix: Equatable {
    let main: PaneFixBlock
    let others: [PaneFixBlock]
    /// True when a block has a command: the line says that the app runs
    /// none of them, so it sits under the commands. The source is the
    /// prototype, whose line shows only with commands (`thingPane` in
    /// `app.js`); it changes today's rule, which always showed it (R807).
    let neverRuns: Bool

    /// isEmpty says whether the pane has no fix to show: no main block and
    /// no other fix, so the section leaves out its headings too.
    var isEmpty: Bool { main.isEmpty && others.isEmpty }
}

/// paneFix gives the fix of `thing` as the pane shows it.
///
/// The main fix is the action of the thing: its steps, all of them as the
/// detail view shows them, and its command, or the commands of a Docker entry
/// with their folders (`dockerCommands`, R562). Its title shows only when the
/// title of the pane (`rowTitle`) does not already say it, which is the case
/// of a repo, whose title is its name (R172).
///
/// "Other fixes" are the other actions of the thing (`otherActions`), each
/// with its title, steps and command, for every kind: today's detail view
/// lists them only for a repo, but the card of a Homebrew group or of a
/// runtime with an update in another major names them (`cardFixTitles`,
/// R749), and the card is gone in the panel, so the pane is their place now
/// (inventory Part A, `card-fixes-*`, R807). The copied prompt
/// (`fixPromptActions`) adds the other fixes only for a repo until the
/// switch task (Task 9) removes that guard, so that the prompt holds what
/// the pane shows (R807).
func paneFix(_ thing: Thing) -> PaneFix {
    let docker = dockerCommands(of: thing)
    let mainCommands: [PaneCommand] =
        docker.isEmpty
        ? paneCommands(thing.action)
        : docker.map { PaneCommand(folder: $0.folder, command: $0.command, copy: $0.copy) }
    let title = rowTitle(thing).title == thing.action.title ? nil : thing.action.title
    let main = PaneFixBlock(
        title: title, steps: thing.action.steps, commands: mainCommands, commandsFirst: !docker.isEmpty)
    let others = otherActions(of: thing).map {
        PaneFixBlock(title: $0.title, steps: $0.steps, commands: paneCommands($0), commandsFirst: false)
    }
    let neverRuns = ([main] + others).contains { !$0.commands.isEmpty }
    return PaneFix(main: main, others: others, neverRuns: neverRuns)
}

/// paneCommands gives the one command of an action, with the text of its
/// Copy (`actionCopyText`), or none.
private func paneCommands(_ action: Action) -> [PaneCommand] {
    action.command.isEmpty ? [] : [PaneCommand(folder: "", command: action.command, copy: actionCopyText(action))]
}

/// paneCommandLines is how many lines of a long command the command box of
/// the pane shows before "Show the full command".
let paneCommandLines = 4

/// paneCommandLineChars is the most characters that one line of the command
/// box of the pane can hold. The pane is at most 780 - 304 = 476 points wide
/// (R803; a smaller screen makes it narrower, never wider), less its padding
/// of 24 on each side: 428. The well takes 12 at the left and 9 at the
/// right: 407. "$ " takes two characters of the mono font of 12 points,
/// whose advance is 7.42 points: 14.84. A command with no Copy button (R291)
/// has the widest line: 407 - 14.84 = 392 points, and 392 / 7.42 = 52.9, so
/// no line holds more than 52 characters. The window of stage 3 (a pane of
/// 860 - 320 points) is wider, and must work this number out again.
let paneCommandLineChars = 52

/// paneCommandIsLong says whether a command of the pane is long: more than
/// `paneCommandLines` lines by its line ends, or more characters than
/// `paneCommandLines` lines of `paneCommandLineChars` can hold, which then
/// always wraps to more lines. Only a long command shows its first lines
/// and "Show the full command"; any other shows whole, also when it wraps to
/// more lines, so the box never hides text without a button. It counts and
/// never measures, so it is the same on every draw (R662). `CodeBlock.isLong`
/// keeps the cap of the narrow popover for the old views and Settings.
func paneCommandIsLong(_ command: String) -> Bool {
    let lines = command.split(separator: "\n", omittingEmptySubsequences: false).count
    return lines > paneCommandLines || command.count > paneCommandLines * paneCommandLineChars
}

/// PaneUpdated is the box of the flaws that stay open: the box of a thing
/// that was updated and still has flaws, which the pane shows with no check
/// too (Part B row 22), as the card did, and the box of a "partly" or "not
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
/// would list (`flawsStillThere`), with the count of the card: the length of
/// the flaw list, else the count of flaws.
///
/// For a "partly" or a "not fixed" result, `thing` is the thing as the output
/// after the check has it, and the box is the one that the old card drew
/// (`CheckResultView`): the updated box of `updateNote` when it gives one (an
/// update, or flaws in doubt, which give the calm look), else the red box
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
    /// Apricot: a critical flaw.
    case critical
    /// A paler apricot: a high flaw.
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
/// the person sees where the row goes. The old flaw row keeps its own copy
/// until the delete task.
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
}

/// PanelMainButton is the main button at the right of the action bar, with
/// the sign of Return (M7, R798).
enum PanelMainButton: Equatable {
    /// The end button of the card (`cardEndButton`, B4, B5): open, "Open in
    /// Claude" or "Copy prompt". Never `.none`, which gives no main button.
    case end(CardEndButton)
    /// "Next" (`CheckWords.next`): after a result that ends the update, or
    /// on a gone result.
    case next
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

/// panelActions gives the action bar of the pane of `thing`, whose shown
/// check is `check` (`panelShownCheck`). The left buttons follow the card
/// of today: "Ignore" only with an ignore controller (`canIgnore`) and for a
/// thing that has one (`showsIgnore`: not the Docker group, M2), "Check
/// again" only with a check controller (`canCheck`), and neither after a
/// fixed or a left-list result, which are only snapshots (`offersCardActions`,
/// R538). The main button is "Next" after such a result (R674), else the end
/// button `end` of the card, and none for `.none` (Part B row 38).
func panelActions(
    thing: Thing, check: CheckState?, canIgnore: Bool, canCheck: Bool, end: CardEndButton, reduceMotion: Bool
) -> PanelActions {
    var left: [PanelLeftButton] = []
    if offersCardActions(check) {
        if canIgnore && showsIgnore(thing) { left.append(.ignore) }
        if canCheck { left.append(checkButton(check, reduceMotion: reduceMotion)) }
    }
    let main: PanelMainButton?
    if check?.endsTheCard == true {
        main = .next
    } else {
        main = end == .none ? nil : .end(end)
    }
    return PanelActions(left: left, main: main)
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
/// - A held result shows by the ID of its snapshot, as on the card.
/// - The Docker group shows the state of its main entry (a check of the
///   group runs on it, R674) only while it runs, through the gate of the
///   card (`shownCheck`): its state is the state of one entry, and the
///   entries of the group are Task 6.
/// - Any other thing shows its own state while its check runs, and a done
///   state that does not end the update ("partly", "not fixed", "could not
///   check"), as the old detail view did, which the pane replaces
///   (`PopoverView`, `DetailView(check:)`). So a result that the person
///   left during the check, or after it ("Next" of a held result, a click on
///   another row), shows again when the update is selected. A done state
///   that ends the update shows only when held, because its bar would be
///   only "Next" with nothing to dismiss.
///
/// The card's rule (`cardContext` in the old `PopoverView`) keeps its copy
/// until the delete task.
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
/// nil for none, the switch of today's `CheckResultView` for a done check:
/// "Fixed", "no longer on the list" and "could not check" with the count of
/// Docker images that still need action (`CheckWords.imagesLeft`), and the
/// box of the flaws that stay open for "partly" and "not fixed"
/// (`paneUpdated`). With no result, and while the check runs, it is the
/// updated box of a thing that was updated, as the card showed it with no
/// press; a running check shows in the action bar ("Checking…",
/// `CheckAgainLook.checkingWords`). This changes the old rule of
/// `CheckResultView`, whose card showed "Checking <name>…"
/// (`CheckWords.checking`) in place of the box while the check ran (R808):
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
/// with the words of today's gone view: "Fixed" with what the fix removed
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
    /// gives the engine's reason in full (`messageLineLimit`, R550).
    let lineLimit: Int?
}

/// smallNote gives the small note of `note`, the note of the bottom line of
/// today (R550): a note with Undo is a done ignore, and a note with no Undo
/// says that Flare did not do what the person asked. The old
/// `BottomLineView` keeps its own copy of this look until the delete task.
func smallNote(_ note: IgnoreNote) -> SmallNoteLook {
    SmallNoteLook(
        text: note.text, undo: note.undo, failed: note.undo == nil, lineLimit: messageLineLimit(.ignored(note)))
}

// MARK: What the pane shows

/// PaneShown is what the pane of a tab shows.
enum PaneShown {
    /// The selected update, as `mainCard` gives it.
    case update(Thing)
    /// The gone result of a selection of the person that left (M13).
    case gone(Thing.ID)
    /// The calm block of an empty tab.
    case empty(UrgencyTab)
    /// Nothing: a state that has its own block (Task 7).
    case nothing
}

/// paneShown gives what the pane of `tab` shows, in this order: the update
/// of the selected row (`selection`, with `thing` from `mainCard`, nil when
/// no thing backs it), else the gone result of the tab (`gone`) when no row
/// is selected and the screen shows the results of a scan
/// (`panelShowsGone`), else the calm block of an empty tab
/// (`panelEmptyTab`), else nothing.
func paneShown(
    tab: UrgencyTab, selection: Thing.ID?, thing: Thing?, gone: Thing.ID?, state: Screen.State, rows: [Thing.ID]
) -> PaneShown {
    if selection != nil, let thing { return .update(thing) }
    if selection == nil, let gone, panelShowsGone(state) { return .gone(gone) }
    if let empty = panelEmptyTab(tab, state: state, rows: rows) { return .empty(empty) }
    return .nothing
}

extension Presenter {
    /// askedBack gives the IDs of the things that the person asked back with
    /// Undo or "Show again" while their marks are not yet removed
    /// (`PendingIgnore.State.asksBack`): a gone result of such a thing says
    /// "Flare shows it again after the next scan." (`goneResult`). The old
    /// `PopoverView` keeps its own copy until the delete task.
    var askedBack: Set<Thing.ID> {
        Set(pendingIgnores.filter(\.state.asksBack).map(\.thingID))
    }
}
