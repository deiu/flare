import Combine
import Foundation
import Synchronization
import Testing

@testable import FlareKit

// The walks of the selection around a press (R810): each test plays an order
// of events through the real press functions of the pane, with a checker
// whose output the test applies and ends at its own time, so a settle can
// come before or after the end of a check, as in the app (the scheduler
// applies the output, then awaits `afterResult`, then the check resumes).
// The wanted end states are written out by hand.

/// walkThing makes one app of the list in the tab of `when`, with its own
/// finding key and flaw, so a check can find it under a new ID by the key
/// (R474) and compare its flaws (R674).
func walkThing(_ id: String, when: String = "today", key: String? = nil, flaw: String? = nil) -> [String: Any] {
    [
        "id": id, "place": "mac", "kind": "app", "name": "Example \(id)", "location": "/Applications/\(id).app",
        "when": when, "reason": ["code": "exploited", "label": "Used in real attacks"], "not_sure": false,
        "effort": ["code": "update", "label": "Update, a few min"],
        "action": ["type": "update_app", "title": "Update Example \(id)", "steps": ["Open it, then update it."]],
        "flaws": 1, "critical": 0, "finding_keys": [key ?? "key|\(id)"],
        "counts": ["exploited": 1, "likely": 0, "critical": 0, "high": 1, "medium": 0, "low": 0, "unknown": 0],
        "flaw_list": [
            ["id": flaw ?? "CVE-\(id)", "title": "A flaw", "level": "high", "exploited": true, "likely": false,
             "fixed": "2.0", "url": ""]
        ],
    ]
}

/// walkDone is the done row of `id` that the scan of a check wrote, after
/// the output that showed it; `at` must be after the time of that output
/// (R674).
func walkDone(_ id: String, kind: String = "app", at: String = "2026-11-28T09:44:00Z") -> [String: Any] {
    ["id": id, "name": "Example \(id)", "place": "mac", "kind": kind, "when": "today", "done_at": at,
     "finding_count": 1]
}

/// walkOutput makes an output of `things`, with the other top keys of
/// `extra` (done, ignored). Each later output is one minute newer.
func walkOutput(_ things: [[String: Any]], minute: Int = 39, extra: [String: Any] = [:]) throws -> ScanOutput {
    var body: [String: Any] = [
        "schema": 4, "generated": String(format: "2026-11-28T09:%02d:00Z", minute), "texts": [String: String](),
        "things": things,
    ]
    body.merge(extra) { _, new in new }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

/// The list of most walks: a, b, c and d in the Urgent tab, h1 and h2 in
/// the High tab.
func walkList(urgent: [String] = ["a", "b", "c", "d"], high: [String] = ["h1", "h2"]) -> [[String: Any]] {
    urgent.map { walkThing($0) } + high.map { walkThing($0, when: "this_week") }
}

/// WalkMarks answers each mark command with the next planned result, done
/// when none is left, and waits on the gate planned with it, so a test can
/// act while one write runs.
final class WalkMarks: MarkRunning {
    private let state = Mutex<(plans: [(CommandResult, Gate?)], calls: Int)>(([], 0))

    /// plan gives the answer of the next command, after `gate` opens.
    func plan(_ result: CommandResult, gate: Gate? = nil) {
        state.withLock { $0.plans.append((result, gate)) }
    }

    /// The count of the commands that started.
    var calls: Int { state.withLock { $0.calls } }

    func ignore(thing: Thing.ID, reason: String, seen: [String]) async -> CommandResult {
        await next()
    }

    func showAgain(thing: Thing.ID) async -> CommandResult {
        await next()
    }

    private func next() async -> CommandResult {
        let (result, gate) = state.withLock { s in
            s.calls += 1
            return s.plans.isEmpty ? (CommandResult.done, nil) : s.plans.removeFirst()
        }
        await gate?.wait()
        return result
    }
}

/// PlannedCheck is the answer of one check of the walk: the scheduler
/// applies `result` when the test opens `apply`, and the check resumes when
/// the test opens `end`, so the test can settle in between.
@MainActor
final class PlannedCheck {
    let result: ScanResult
    let apply = Gate()
    let end = Gate()
    fileprivate(set) var applied = false
    fileprivate(set) var started = false

    init(_ result: ScanResult) {
        self.result = result
    }
}

/// WalkChecker answers each check with the next planned check, as the app's
/// scheduler does: it applies the result to the presenter first, then waits
/// for `afterResult` (the `end` gate), then gives the result.
@MainActor
final class WalkChecker: CheckRequesting {
    let presenter: Presenter
    var plans: [PlannedCheck] = []
    private var minute = 50

    init(presenter: Presenter) {
        self.presenter = presenter
    }

    func check(_ area: ScanArea) async -> ScanResult {
        let plan = plans.removeFirst()
        plan.started = true
        await plan.apply.wait()
        minute += 1
        presenter.apply(plan.result, now: walkStart.addingTimeInterval(TimeInterval(minute * 60)))
        plan.applied = true
        await plan.end.wait()
        return plan.result
    }
}

/// Flag is a mark that a task sets for the test.
@MainActor
final class Flag {
    var on = false
}

/// The time of the first output of a walk.
let walkStart = ISO8601DateFormatter().date(from: "2026-11-28T09:40:00Z")!

/// PanelWalk is the panel of one walk: the presenter, the model, both
/// controllers and the presses as the views call them. The app gives the
/// presenter the pending ignores at each change of the entries, and the view
/// settles only when the test says so (`settle`), so a test picks the order.
@MainActor
final class PanelWalk {
    let presenter = Presenter()
    let model = PanelModel()
    let checker: WalkChecker
    let checks: CheckController
    let marks: WalkMarks
    let ignore: IgnoreController
    private var sink: AnyCancellable?
    private var minute = 40

    /// Makes the panel with `output` shown and settled, as at an open: the
    /// model chooses the first row of each tab. With `select` the person
    /// clicks that row. With no output the panel shows what it shows before
    /// the first result.
    init(_ output: ScanOutput?, select: Thing.ID? = nil, marks: WalkMarks = WalkMarks()) {
        checker = WalkChecker(presenter: presenter)
        checks = CheckController(checker: checker)
        self.marks = marks
        ignore = IgnoreController(
            runner: marks, store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { walkStart },
            sleep: { try await ManualSleep().sleep($0) }, scanNow: {})
        if let output { presenter.apply(.output(output), now: walkStart) }
        let presenter = presenter
        sink = ignore.$entries.sink { presenter.setPending($0) }
        settle()
        if let select { click(select) }
    }

    convenience init(_ things: [[String: Any]], select: Thing.ID? = nil, marks: WalkMarks = WalkMarks()) throws {
        self.init(try walkOutput(things), select: select, marks: marks)
    }

    /// scan applies a scan result that is not a check.
    func scan(_ output: ScanOutput) {
        minute += 1
        presenter.apply(.output(output), now: walkStart.addingTimeInterval(TimeInterval(minute * 60)))
    }

    /// plan makes the answer of the next check.
    func plan(_ result: ScanResult) -> PlannedCheck {
        let plan = PlannedCheck(result)
        checker.plans.append(plan)
        return plan
    }

    /// applied lets the check apply its output, and waits until it did.
    func applied(_ plan: PlannedCheck) async {
        plan.apply.open()
        await eventually("the output is applied") { plan.applied }
    }

    /// end lets the check end, and waits for the press.
    func end(_ plan: PlannedCheck, _ press: Task<Void, Never>) async {
        plan.apply.open()
        plan.end.open()
        await press.value
    }

    // MARK: What the panel shows

    /// The tab that the list and the pane show (`panelTab`).
    var tab: UrgencyTab { panelShownTab(model: model, checks: checks, presenter: presenter) }

    /// The rows that the list draws in `tab`, with a held row put back.
    func rows(_ tab: UrgencyTab) -> [Thing.ID] {
        presenter.panelGroups(of: tab, held: checks.held, presses: model.presses).flatMap(\.ids)
    }

    /// The row that the list marks (`PanelSight.selection`): the preview
    /// while results of the search show.
    var marked: Thing.ID? { sight.selection }

    /// listMark is the row that the list would mark in `tab`.
    func listMark(_ tab: UrgencyTab) -> Thing.ID? {
        panelSelection(
            tab: tab, selected: model.selected[tab], held: checks.held, state: presenter.screen.state, rows: rows(tab),
            kept: presenter.panelKept(in: tab, model: model)?.row)
    }

    /// The pane in short words: "gone " for a gone result, the ID, the kind
    /// of its result block, "checking" while its check runs and "next" when
    /// the bar's main button is "Next"; "none left" for the Docker group with
    /// no entry left; "empty" for an empty tab; the words of the state for a
    /// pane with no update ("all clear", "first scan", "needs update",
    /// "notice"), "status" for the status view, "settings" for Settings, and
    /// "nothing" for none.
    var pane: String {
        switch shown {
        case .update(let thing):
            return describe(thing, kept: false)
        case .advisory(let advisory):
            return "advisory \(advisory.key)"
        case .networkItem(let item):
            return "network \(item.id)"
        case .networkEmpty:
            return "network empty"
        case .networkSettings:
            return "network settings"
        case .checking(let thing):
            return describe(thing, kept: true)
        case .gone(let id):
            let result = goneResult(
                id: id, shown: presenter.lastShown(id), output: presenter.output, askedBack: presenter.askedBack,
                check: checks.state(for: id), checkDecidedAt: checks.decidedAt(for: id))
            return Self.words(["gone", id, Self.kind(result), "next"])
        case .noDockerEntryLeft(_, let gone):
            return gone ? "none left next" : "none left"
        case .empty:
            return "empty"
        case .notice:
            return "notice"
        case .firstScan:
            return "first scan"
        case .needsUpdate:
            return "needs update"
        case .allClear:
            return "all clear"
        case .nothing:
            return "nothing"
        case .status:
            return "status"
        case .settings:
            return "settings"
        }
    }

    /// shown is what the pane shows, as the root gives it to the pane.
    private var shown: PaneShown { sight.pane.shown }

    /// describe gives the short words of the pane of one update.
    private func describe(_ thing: Thing, kept: Bool) -> String {
        let pane = sight.pane
        let held = pane.held
        let group = presenter.paneDockerGroup(thing, kept: kept, now: walkStart)
        let check = panelShownCheck(thing: thing, groupMain: group?.main, held: held) { self.checks.state(for: $0) }
        let id = pane.row ?? thing.id
        let result = paneTopResult(
            check: check, thing: thing, group: group, docker: model.dockerState(of: id),
            state: { self.checks.state(for: $0) }, now: walkStart)
        let offer = presenter.paneOffer(for: shown, canIgnore: true, canCheck: true)
        let actions = panelActions(thing: thing, check: check, offer: offer, end: .copyPrompt, reduceMotion: true)
        return Self.words([thing.id, result.map(Self.kind), check?.isChecking == true ? "checking" : nil,
            actions.main == .next ? "next" : nil])
    }

    private static func words(_ parts: [String?]) -> String {
        parts.compactMap { $0 }.joined(separator: " ")
    }

    private static func kind(_ result: PaneResult) -> String {
        switch result {
        case .box: "box"
        case .line(let line): "\(line.kind)"
        }
    }

    private static func kind(_ result: GoneResult) -> String {
        switch result {
        case .checkFixed, .fixed: "fixed"
        case .checkLeftList: "leftList"
        case .ignored: "ignored"
        case .noProof: "noProof"
        }
    }

    /// The left buttons of the action bar of the pane of one update, as the
    /// pane gives them.
    var offers: [PanelLeftButton] {
        guard let thing = paneThing else { return [] }
        let offer = presenter.paneOffer(for: shown, canIgnore: true, canCheck: true)
        let group = presenter.paneDockerGroup(thing, kept: offer.kept, now: walkStart)
        let check = panelShownCheck(thing: thing, groupMain: group?.main, held: sight.pane.held) {
            self.checks.state(for: $0)
        }
        return panelActions(thing: thing, check: check, offer: offer, end: .copyPrompt, reduceMotion: true).left
    }

    /// entryChecks says whether the entries of the Docker group in the pane
    /// offer their own "Check again", as the pane gives it.
    var entryChecks: Bool {
        presenter.paneOffer(for: shown, canIgnore: true, canCheck: true).entryCheck
    }

    /// The thing that the pane shows, for its presses.
    private var paneThing: Thing? {
        switch shown {
        case .update(let thing), .checking(let thing): thing
        default: nil
        }
    }

    /// The row of the pane: the selection, else the thing.
    private var paneRow: Thing.ID? { sight.pane.row }

    // MARK: The presses, as the views call them

    /// settle is the settle of `PanelView` at a change of the rows, at an
    /// open, at a click on a notification and at a change of the gate of the
    /// click (`panelShowsGone`): it also resolves the click that waits
    /// (`settleAndShow`).
    func settle() {
        settleAndShow(model: model, checks: checks, presenter: presenter)
    }

    /// notify is a click on a notification that names `id`, or no update for
    /// nil (`PanelModel.show(thing:)`); the next settle resolves it.
    func notify(_ id: Thing.ID?) {
        model.show(thing: id)
    }

    /// click is a click on a row of the list.
    func click(_ id: Thing.ID) {
        pressRow(id, tab: tab, model: model, checks: checks, presenter: presenter)
    }

    /// showTab is a click on a tab of the tab bar.
    func showTab(_ tab: UrgencyTab) {
        pressTab(tab, model: model, checks: checks, presenter: presenter)
    }

    /// closeAndOpen is a close of the panel (`leavePanel`, as `PanelView`
    /// runs it) and the next open.
    func closeAndOpen() {
        leavePanel(model: model, checks: checks)
        settle()
    }

    /// pressCheck is "Check again" in the action bar on the update of the
    /// pane; it runs until the test ends its check.
    func pressCheck() async throws -> Task<Void, Never> {
        let thing = try #require(paneThing)
        let row = try #require(paneRow)
        let target = panelCheckTarget(
            thing: thing, row: row, tab: tab, group: presenter.dockerGroup(thing.id), output: presenter.output)
        let model = model
        let checks = checks
        let presenter = presenter
        return await reach { await pressCheckAgain(target, model: model, checks: checks, presenter: presenter) }
    }

    /// reach starts a press and waits until it reached its check (the
    /// checker took a planned answer) or ended, so the steps of the test come
    /// after the steps that the press takes before it waits.
    private func reach(_ press: @escaping @MainActor () async -> Void) async -> Task<Void, Never> {
        let before = checker.plans.count
        let done = Flag()
        let task = Task { @MainActor in
            await press()
            done.on = true
        }
        await eventually("the press reached its check") { checker.plans.count < before || done.on }
        return task
    }

    /// pressCheck(on:in:) is "Check again" on another row with no click. No
    /// button or key can press it so (⌘K needs the button of the pane); the
    /// walks keep it to show that the press function holds even so.
    func pressCheck(on id: Thing.ID, in tab: UrgencyTab) async throws -> Task<Void, Never> {
        let thing = try #require(presenter.thing(id))
        let target = panelCheckTarget(
            thing: thing, row: id, tab: tab, group: presenter.dockerGroup(id), output: presenter.output)
        let model = model
        let checks = checks
        let presenter = presenter
        return await reach { await pressCheckAgain(target, model: model, checks: checks, presenter: presenter) }
    }

    /// pressIgnore is "Ignore" in the action bar on the update of the pane.
    func pressIgnore() async throws {
        let thing = try #require(paneThing)
        await FlareKit.pressIgnore(
            thing, tab: tab, model: model, checks: checks, ignore: ignore, presenter: presenter)
    }

    /// pressIgnore(on:in:) is "Ignore" of another row with no click, which no
    /// button or key can press either; see `pressCheck(on:in:)`.
    func pressIgnore(on id: Thing.ID, in tab: UrgencyTab) async throws {
        let thing = try #require(presenter.thing(id))
        await FlareKit.pressIgnore(thing, tab: tab, model: model, checks: checks, ignore: ignore, presenter: presenter)
    }

    /// next is "Next" of the bar: of a held result, of a gone result, or of
    /// the Docker group with no entry left.
    func next() {
        pressBar(
            .next, pane: sight.pane, model: model, checks: checks, ignore: ignore, presenter: presenter, now: walkStart)
    }

    /// clickMain is a click on the main button of the bar that the pane
    /// draws (`paneBar`), as `ActionBar.run` runs it: the press of that
    /// button with the effect of an end button, which counts in
    /// `endPresses`. It gives nil when the bar has no main button.
    func clickMain() -> Task<Void, Never>? {
        let sight = sight
        guard let main = bar(sight).main else { return nil }
        return pressBar(
            PanelBarPress(main: main), pane: sight.pane, model: model, checks: checks, ignore: ignore,
            presenter: presenter, now: walkStart, effect: { self.endPresses += 1 })
    }

    /// barButtons are the left buttons of the bar that the pane draws
    /// (`paneBar`), for every pane: also a gone result.
    var barButtons: [PanelLeftButton] { bar(sight).left }

    /// showAgainOfGone is "Show again" of the gone pane, a press of the bar
    /// as `ActionBar` runs it.
    func showAgainOfGone() async {
        await pressBar(
            .showAgain, pane: sight.pane, model: model, checks: checks, ignore: ignore, presenter: presenter,
            now: walkStart)?.value
    }

    /// undo is "Undo" of the note.
    func undo(_ id: Thing.ID) async {
        await pressUndo(id, model: model, checks: checks, ignore: ignore, presenter: presenter)
    }

    /// showAgain is "Show again" of the row `id` in the Ignored list: the
    /// Undo of a pending row.
    func showAgain(_ id: Thing.ID) async throws {
        let row = try #require(
            ignoredRows(output: presenter.output?.ignored ?? [], pending: ignore.entries).first {
                $0.id == id
            })
        await pressShowAgain(row, ignore: ignore, presenter: presenter)
    }

    /// stable says that a second settle with the same rows changes nothing
    /// that the panel shows (R810, settle twice at each end state).
    var stable: Bool {
        let before = (pane, marked, model.selected, model.gone.mapValues(\.id))
        settle()
        settle()
        return before == (pane, marked, model.selected, model.gone.mapValues(\.id))
    }

    /// pressGoneCheck is "Check again" of the gone pane: it runs against the
    /// update as it was shown, with no tab, as the pane runs it (R734).
    func pressGoneCheck() async throws -> Task<Void, Never> {
        let id = try #require(model.gone[tab]?.id)
        let tab = tab
        let model = model
        let checks = checks
        let presenter = presenter
        return await reach {
            await FlareKit.pressGoneCheck(id, tab: tab, model: model, checks: checks, presenter: presenter)
        }
    }

    /// copy is "Copy" of a command, or the main button, on the pane.
    func copy() {
        pressPane(pane: sight.pane, model: model, checks: checks, presenter: presenter)
    }

    /// pressEntryCheck is "Check again" of one entry of the Docker group.
    func pressEntryCheck(_ entry: Thing) async -> Task<Void, Never> {
        let row = paneRow ?? "docker"
        let model = model
        let checks = checks
        let presenter = presenter
        let tab = tab
        return await reach {
            await FlareKit.pressEntryCheck(
                entry, group: row, tab: tab, model: model, checks: checks, presenter: presenter)
        }
    }

    // MARK: The keys, as the root, the action bar and the note run them

    /// The search field has the focus (B9), as a walk sets it, and as `/`
    /// and ⌘F give it. A field that does not show has no focus, as
    /// `PanelView` makes it when `PanelSight.searchShows` turns false.
    var searchFocused: Bool {
        get { focused && sight(focused: false).searchShows }
        set { focused = newValue }
    }
    private var focused = false
    /// The count of the effects of an end button (open, copy) that a key
    /// ran, as the action bar runs them.
    var endPresses = 0

    /// sight is what the panel shows, as the root draws it.
    var sight: PanelSight { sight(focused: searchFocused) }

    private func sight(focused: Bool) -> PanelSight {
        presenter.panelSight(model: model, held: checks.held, notice: notice != nil, searchFocused: focused)
    }

    /// The notice of a bundle with no engine, as the app gives it to the
    /// panel, or nil; the sight, the bar and the copy of the details read it.
    var notice: String?

    /// keys is the key state as the panel makes it: the root's, with the
    /// buttons of the bar that the pane draws (`paneBar`, the end button of
    /// a repo or an app with no Claude: "Copy prompt") and the Undo of the
    /// note.
    var keys: PanelKeyState {
        let sight = sight
        return sight.keys.bar(bar(sight)).note(ignore.note)
    }

    /// bar is the action bar of the pane (`paneBar`).
    private func bar(_ sight: PanelSight) -> PanelActions {
        presenter.paneBar(
            sight.pane.shown, held: sight.pane.held, checks: checks, canIgnore: true, end: { _, _ in .copyPrompt },
            reduceMotion: true, now: walkStart, notice: notice != nil)
    }

    /// key presses a key as the panel runs it, by the control that owns it
    /// (`PanelCommand.owner`): a key of the root by `pressKey`, a key of the
    /// bar by `pressBar` while the bar's key state enables it (Return on an
    /// end button only makes the row the person's choice, as the press of
    /// that button does before it opens or copies), and ⌘Z by `pressUndo`.
    /// It waits until the press reached its check or ended.
    func key(_ command: PanelCommand) async -> Task<Void, Never> {
        let run = press(command)
        return await reach { await run()?.value }
    }

    /// keyTwice presses a key twice in one turn: both presses read the
    /// panel as it was drawn before the first, as two presses of a hidden
    /// button before SwiftUI draws again.
    func keyTwice(_ command: PanelCommand) async {
        let run = press(command)
        let first = run()
        let second = run()
        await first?.value
        await second?.value
    }

    /// The key of the pane at the last draw (`draw`), and whether the panel
    /// drew at all.
    private var drawnKey: PanelSubmitKey?
    private var drew = false
    /// The open request of Return in the focused search field, as
    /// `PanelView` keeps it, and the token of the last request.
    private var request: PanelSubmit?
    private var tokens = 0

    /// returnInField is Return in the focused search field, with no draw:
    /// the request of the field (`panelSubmitRequest`) as the root makes it,
    /// from the panel as it is at the press. A walk passes the sight of an
    /// earlier draw (`pressed`) to play a request that names a pane that no
    /// bar answers.
    func returnInField(at pressed: PanelSight? = nil) {
        tokens += 1
        request = panelSubmitRequest(sight: pressed ?? sight, token: tokens)
    }

    /// draw is one draw of the panel after a change, as `PanelView` and
    /// `ActionBar` run it: when the key of the pane changed, the root keeps
    /// only a request that names the new pane (`panelSubmitKept`); then the
    /// bar of the pane answers the open request with the press of
    /// `panelSubmitPress`. The bar here looks at the request at each draw,
    /// which is more often than the view does (when the request changes or
    /// the bar appears), so a walk that shows that nothing runs is not
    /// weaker for it. It waits until the press reached its check or ended.
    func draw() async -> Task<Void, Never> {
        let sight = sight
        let key = panelSubmitKey(sight.pane)
        if drew, key != drawnKey { request = panelSubmitKept(request, key: key) }
        drew = true
        drawnKey = key
        let bar = bar(sight)
        let keys = sight.keys.bar(bar).note(ignore.note)
        guard let request, let press = panelSubmitPress(request, row: key, keys: keys, main: bar.main)
        else { return Task {} }
        self.request = nil
        let model = model
        let checks = checks
        let ignore = ignore
        let presenter = presenter
        return await reach {
            await pressBar(
                press, pane: sight.pane, model: model, checks: checks, ignore: ignore, presenter: presenter,
                now: walkStart, effect: { self.endPresses += 1 })?.value
        }
    }

    /// submit is Return in the focused search field on the panel as it is
    /// drawn now: a draw, the request, and the draw that follows, in which
    /// the bar of the pane answers it.
    func submit() async -> Task<Void, Never> {
        await draw().value
        returnInField()
        return await draw()
    }

    /// press gives the press of `command` on the panel as it is drawn now.
    private func press(_ command: PanelCommand) -> () -> Task<Void, Never>? {
        let sight = sight
        let bar = bar(sight)
        let keys = sight.keys.bar(bar).note(ignore.note)
        let model = model
        let checks = checks
        let ignore = ignore
        let presenter = presenter
        return { [weak self] in
            switch command.owner {
            case .root:
                pressKey(
                    command, sight: sight, model: model, checks: checks, presenter: presenter,
                    effects: PanelKeyEffects(focusSearch: { self?.searchFocused = true }))
                return nil
            case .bar:
                guard command.isEnabled(keys), let press = PanelBarPress(command, main: bar.main) else { return nil }
                return pressBar(
                    press, pane: sight.pane, model: model, checks: checks, ignore: ignore, presenter: presenter,
                    now: walkStart, effect: { self?.endPresses += 1 })
            case .note:
                guard command.isEnabled(keys), let id = ignore.note?.undo else { return nil }
                return Task {
                    await pressUndo(id, model: model, checks: checks, ignore: ignore, presenter: presenter)
                }
            }
        }
    }

    /// type puts `query` in the search field, as the person types.
    func type(_ query: String) {
        typeSearch(query, model: model, presenter: presenter)
    }

    /// clickResult is a click on the row `id` of the results of the search.
    func clickResult(_ id: Thing.ID) {
        model.pickResult(id)
    }

    /// pressEntryIgnore is "Ignore" of one entry of the Docker group.
    func pressEntryIgnore(_ entry: Thing) async {
        await FlareKit.pressEntryIgnore(
            entry, group: paneRow ?? "docker", model: model, checks: checks, ignore: ignore, presenter: presenter)
    }
}

// MARK: The defects of the selection change (R810), one test each

/// fixedC is the output after a fix of c: c gone, with its done row.
private func fixedC(minute: Int = 44) throws -> ScanOutput {
    try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: minute, extra: ["done": [walkDone("c")]])
}

// D1: a result under a new ID. The check finds c as c2 by its finding key,
// at another place. The row of c2 is the person's choice, so a close and an
// open keep it, and when c2 leaves later its gone result shows. With no
// hold, the pane shows c2 and not "c is not on the list".
@MainActor
@Test func aResultUnderANewIDSelectsTheNewRow() async throws {
    for held in [true, false] {
        let walk = try PanelWalk(walkList(), select: "c")
        let renamed = try walkOutput(
            [walkThing("a"), walkThing("c2", key: "key|c", flaw: "CVE-c"), walkThing("b"), walkThing("d")]
                + walkList(urgent: [], high: ["h1", "h2"]), minute: 44)
        let check = walk.plan(.output(renamed))
        let press = try await walk.pressCheck()
        if !held { walk.showTab(.high) }
        await walk.applied(check)
        walk.settle()
        await walk.end(check, press)
        walk.settle()
        if !held { walk.showTab(.urgent) }
        #expect(walk.marked == "c2", "held \(held)")
        walk.closeAndOpen()
        #expect(walk.pane == "c2", "held \(held)")
        walk.scan(try walkOutput(
            walkList(urgent: ["a", "b", "d"]), minute: 46,
            extra: ["done": [walkDone("c2", at: "2026-11-28T09:45:30Z")]]))
        walk.settle()
        #expect(walk.pane == "gone c2 fixed next", "held \(held)")
    }
}

// D2, as R810 makes it: a click on the held row of a fixed result ends the
// hold and leaves the gone result, "Fixed" with "Next", which the person
// ends with "Next"; then no "Fixed" shows again.
@MainActor
@Test func aClickOnTheHeldRowLeavesTheGoneResultUntilNext() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "c fixed next")
    walk.click("c")
    walk.settle()
    #expect(walk.pane == "gone c fixed next")
    walk.next()
    walk.settle()
    #expect(walk.pane == "d")
    walk.closeAndOpen()
    #expect(walk.pane == "d")
}

// D3: a check that ends while the engine needs an update. The tabs empty,
// the result is held as could-not-check, and when the tabs fill again the
// person's update is selected again, with its held result, also after the
// hold ends; an update that the full list no longer lists shows its gone
// result.
@MainActor
@Test func aCheckThatEndsInNeedsUpdateKeepsThePersonsUpdate() async throws {
    for listed in [true, false] {
        let walk = try PanelWalk(walkList(), select: "c")
        let check = walk.plan(.needsUpdate(schema: 9))
        let press = try await walk.pressCheck()
        await walk.applied(check)
        walk.settle()
        await walk.end(check, press)
        walk.settle()
        walk.scan(try walkOutput(walkList(urgent: listed ? ["a", "b", "c", "d"] : ["a", "b", "d"]), minute: 46))
        walk.settle()
        #expect(walk.marked == "c", "listed \(listed)")
        #expect(walk.pane == "c couldNotCheck", "listed \(listed)")
        // The hold ends with the close of the panel; the update stays the
        // person's, so it stays selected, or its gone result shows.
        walk.closeAndOpen()
        #expect(walk.pane == (listed ? "c" : "gone c noProof next"), "listed \(listed)")
    }
}

// D4: the rows change between the press and the result. A queued scan puts
// c first, then the check's output drops it, fixed and held. "Next" selects
// the row after the place where the held row draws, in both orders.
@MainActor
@Test func nextAfterAHeldResultDoesNotDependOnTheOrder() async throws {
    for settleFirst in [true, false] {
        let walk = try PanelWalk(walkList(), select: "c")
        let check = walk.plan(.output(try fixedC(minute: 45)))
        let press = try await walk.pressCheck()
        walk.scan(try walkOutput(walkList(urgent: ["c", "a", "b", "d"]), minute: 42))
        walk.settle()
        await walk.applied(check)
        if settleFirst { walk.settle() }
        await walk.end(check, press)
        walk.settle()
        #expect(walk.pane == "c fixed next", "settle first \(settleFirst)")
        let place = walk.rows(.urgent).firstIndex(of: "c")
        walk.next()
        walk.settle()
        #expect(place == 2, "settle first \(settleFirst) \(walk.rows(.urgent))")
        #expect(walk.pane == "d", "settle first \(settleFirst)")
    }
}

// D5: between the output and the end of the check, the pane keeps the
// update with "Checking…" and shows no other row; an Ignore of another row
// in that time does not lose the "Fixed" of the check.
@MainActor
@Test func theUpdateStaysUntilItsCheckEnds() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "c checking")
    try await walk.pressIgnore(on: "d", in: .urgent)
    walk.settle()
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "c fixed next")
    #expect(walk.rows(.urgent) == ["a", "b", "c"])
}

// D5, the second press: a "Check again" of another row of the same tab in
// that time does not move the held row of the first check from its place.
@MainActor
@Test func aSecondPressInTheTabKeepsThePlaceOfTheFirstHeldRow() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    let other = walk.plan(.output(try fixedC(minute: 45)))
    let second = try await walk.pressCheck(on: "a", in: .urgent)
    await eventually("the second check started") { other.started }
    await walk.end(check, press)
    walk.settle()
    #expect(walk.rows(.urgent) == ["a", "b", "c", "d"])
    await walk.end(other, second)
}

// D6: a held result that did not fix the update, which moved to another
// tab, is followed there once the hold ends.
@MainActor
@Test func aHeldUpdateThatMovedIsFollowedToItsTab() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let moved = try walkOutput(walkList(urgent: ["a", "b", "d"]) + [walkThing("c", when: "this_week")], minute: 44)
    let check = walk.plan(.output(moved))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    // In the window the pane keeps c, which moved, with "Checking…".
    #expect(walk.pane == "c checking")
    #expect(walk.marked == nil)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "c box")
    walk.showTab(.high)
    walk.settle()
    #expect(walk.model.selected[.high] == "c")
    // The result that did not end the update still shows on it (R808).
    #expect(walk.pane == "c box")
}

// D7: "Next" on a held result makes the next row the person's choice, as
// "Next" on a gone result does: when that row leaves, its gone result shows.
@MainActor
@Test func nextOnAHeldResultIsThePersonsChoice() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.settle()
    walk.next()
    walk.settle()
    #expect(walk.pane == "d")
    walk.scan(try walkOutput(
        walkList(urgent: ["a", "b"]), minute: 46, extra: ["done": [walkDone("d", at: "2026-11-28T09:45:30Z")]]))
    walk.settle()
    #expect(walk.pane == "gone d fixed next")
}

// D9: the Undo of an Ignore during its write, while the note of an earlier
// failure still shows, is no failed Ignore: a row that the person clicked
// after it stays selected. The note offers no Undo while the write runs, so
// the person takes the update back with "Show again" of its pending row in
// the Ignored list, which is its Undo.
@MainActor
@Test func aStaleFailureNoteDoesNotTurnAnUndoIntoAFailure() async throws {
    let gate = Gate()
    let marks = WalkMarks()
    marks.plan(.failed("A reason."))
    marks.plan(.done, gate: gate)
    let walk = try PanelWalk(walkList(), select: "a", marks: marks)
    try await walk.pressIgnore()
    walk.settle()
    // The note of the failure still shows: its wait never ends here.
    #expect(walk.ignore.note != nil && walk.ignore.note?.undo == nil)
    walk.click("c")
    let press = Task { try? await walk.pressIgnore() }
    await eventually("the write runs") { marks.calls == 2 }
    walk.settle()
    walk.model.showIgnored()
    try await walk.showAgain("c")
    walk.model.showUpdates()
    walk.click("b")
    gate.open()
    await press.value
    walk.settle()
    #expect(walk.marked == "b")
}

// D10: each tab keeps the place of its own last press. A press in another
// tab with no click (no key can make it, because ⌘K needs the button of the
// pane) does not move the held row of the first tab to the end of its group.
@MainActor
@Test func aPressInAnotherTabKeepsThePlaceOfTheHeldRow() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.rows(.urgent) == ["a", "b", "c", "d"])
    let other = walk.plan(.output(try fixedC(minute: 45)))
    let second = try await walk.pressCheck(on: "h2", in: .high)
    await eventually("the second check started") { other.started }
    #expect(walk.rows(.urgent) == ["a", "b", "c", "d"])
    await walk.end(other, second)
}

// D11: at an open the model selects the first row, and the person acts on
// it with no click. A press on the pane (here "Copy" of its command) makes
// the row the person's choice, so when a scan removes it, the pane says
// "Fixed" and does not show the next row with no words.
@MainActor
@Test func aPressOnTheFirstRowMakesItThePersonsChoice() async throws {
    let walk = try PanelWalk(walkList())
    #expect(walk.marked == "a")
    walk.copy()
    walk.scan(try walkOutput(walkList(urgent: ["b", "c", "d"]), minute: 44, extra: ["done": [walkDone("a")]]))
    walk.settle()
    #expect(walk.pane == "gone a fixed next")
}

/// FirstRowStep is what the person does with the first row that the model
/// selected at an open: nothing, a click on it, or a press in its pane.
enum FirstRowStep: Sendable {
    case none, click, copy
}

// R533 (2a) in the panel: a new more urgent update is never hidden behind a
// row that the person did not choose. A scan that lists a new update above
// the first row that the model selected at the open shows the new update,
// with "Do this first"; a row that the person clicked or pressed on stays,
// and the new update is the row above it.
@MainActor
@Test(arguments: [FirstRowStep.none, .click, .copy])
func aNewFirstUpdateShowsUnlessThePersonChoseTheRow(step: FirstRowStep) throws {
    let walk = try PanelWalk(walkList())
    #expect(walk.marked == "a")
    switch step {
    case .none: break
    case .click: walk.click("a")
    case .copy: walk.copy()
    }
    walk.scan(try walkOutput(walkList(urgent: ["n", "a", "b", "c", "d"]), minute: 44))
    walk.settle()
    let want: Thing.ID = step == .none ? "n" : "a"
    #expect(walk.tab == .urgent)
    #expect(walk.marked == want)
    #expect(walk.pane == want)
    let pane = walk.sight.pane
    let eyebrow = pane.row.flatMap { row in
        paneEyebrow(tab: pane.tab, index: pane.rows.firstIndex(of: row), check: walk.checks.state(for: row))
    }
    #expect((eyebrow != nil) == (step == .none), "only the first row of the Urgent tab says \"Do this first\"")
    #expect(walk.stable)
}

// MARK: The walks of R810

// Walk (a): check, fixed, held, "Next", in both orders of the settle and the
// end of the check. The pane keeps the update with "Checking…" until the
// end, then says "Fixed" with "Next" at the row's place, and "Next" selects
// the row after it.
@MainActor
@Test(arguments: [true, false])
func walkAFixedHeldThenNext(settleFirst: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    if settleFirst {
        walk.settle()
        #expect(walk.pane == "c checking")
    }
    await walk.end(check, press)
    #expect(walk.pane == "c fixed next")
    #expect(walk.rows(.urgent) == ["a", "b", "c", "d"])
    #expect(walk.stable)
    walk.next()
    #expect(walk.pane == "d")
    #expect(walk.stable)
}

// Walk (b): check, fixed, a tab change during the check, then back. The tab
// change ends any hold, so the gone result "Fixed" shows at the place, with
// "Next".
@MainActor
@Test(arguments: [true, false])
func walkBFixedWithATabChangeDuringTheCheck(settleFirst: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    walk.showTab(.high)
    await walk.applied(check)
    if settleFirst { walk.settle() }
    await walk.end(check, press)
    #expect(walk.checks.held == nil)
    #expect(walk.pane == "h1")
    walk.showTab(.urgent)
    #expect(walk.pane == "gone c fixed next")
    #expect(walk.stable)
    walk.next()
    #expect(walk.pane == "d")
}

// Walk (c): check, not fixed (held), then a scan removes the update. The
// held result stays over the scan until the hold ends (R674), then the gone
// result shows.
@MainActor
@Test func walkCNotFixedThenAScanRemovesIt() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 44)))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    #expect(walk.pane == "c box")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 46))
    walk.settle()
    #expect(walk.pane == "c box")
    #expect(walk.stable)
    walk.closeAndOpen()
    #expect(walk.pane == "gone c noProof next")
}

// Walk (d): check, not fixed, a click on another row, a click back, then a
// scan removes the update: its gone result shows.
@MainActor
@Test func walkDNotFixedClickAwayClickBackThenItLeaves() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 44)))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.click("a")
    #expect(walk.pane == "a")
    walk.click("c")
    #expect(walk.pane == "c box")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 46))
    walk.settle()
    #expect(walk.pane == "gone c noProof next")
    #expect(walk.stable)
}

// Walk (e): a check in the Urgent tab, then a check in the High tab before
// the first ends, in both end orders. The tab change ended the hold of the
// first check, so its fix shows as a gone result; the second check holds its
// result.
@MainActor
@Test(arguments: [true, false])
func walkETwoChecksInTwoTabs(firstEndsFirst: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let first = walk.plan(.output(try fixedC()))
    let one = try await walk.pressCheck()
    walk.showTab(.high)
    #expect(walk.pane == "h1")
    let second = walk.plan(.output(try fixedC(minute: 45)))
    let two = try await walk.pressCheck()
    if firstEndsFirst {
        await walk.end(first, one)
        await walk.end(second, two)
    } else {
        await walk.end(second, two)
        await walk.end(first, one)
    }
    walk.settle()
    #expect(walk.pane == "h1 box")
    walk.click("h1")
    walk.showTab(.urgent)
    #expect(walk.pane == "gone c fixed next")
    #expect(walk.stable)
}

// Walk (f), not held: the panel closes during the check, so the result is
// not held, and the update moved to the High tab. The selection follows it,
// and the shown tab goes with it, so the person sees the result of their
// press (R810, the tab of a moved update).
@MainActor
@Test func walkFAnUpdateThatMovedWithNoHold() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let moved = try walkOutput(walkList(urgent: ["a", "b", "d"]) + [walkThing("c", when: "this_week")], minute: 44)
    let check = walk.plan(.output(moved))
    let press = try await walk.pressCheck()
    walk.closeAndOpen()
    await walk.applied(check)
    walk.settle()
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "c checking")
    await walk.end(check, press)
    #expect(walk.checks.held == nil)
    #expect(walk.tab == .high)
    #expect(walk.pane == "c box")
    #expect(walk.model.selected[.urgent] == "d")
    #expect(walk.stable)
}

// Walk (h): a result under a new ID at the same place, held and not held:
// the row of the new ID is the person's choice.
@MainActor
@Test(arguments: [true, false])
func walkHANewIDAtTheSamePlace(held: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let renamed = try walkOutput(
        [walkThing("a"), walkThing("b"), walkThing("c2", key: "key|c", flaw: "CVE-c"), walkThing("d")]
            + walkList(urgent: [], high: ["h1", "h2"]), minute: 44)
    let check = walk.plan(.output(renamed))
    let press = try await walk.pressCheck()
    if !held { walk.closeAndOpen() }
    await walk.applied(check)
    walk.settle()
    await walk.end(check, press)
    #expect(walk.marked == "c2", "held \(held)")
    #expect(walk.model.gone[.urgent] == nil, "held \(held)")
    // A held result names the new ID and shows; with no hold the state of
    // the check stays keyed by the old ID, so the new row shows no result
    // block (`PanelModel.renamed`).
    #expect(walk.pane == (held ? "c2 box" : "c2"), "held \(held)")
    #expect(walk.stable)
}

// Walk (i): an Ignore while the check of the same row runs. The Ignore moves
// on, so the check holds no result and the row at the place is selected, in
// both orders of the settle and the end of the check.
@MainActor
@Test(arguments: [true, false])
func walkIAnIgnoreDuringTheCheckOfItsRow(settleFirst: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 44)))
    let press = try await walk.pressCheck()
    #expect(walk.pane == "c checking")
    try await walk.pressIgnore()
    // The Ignore moves on at once, while the check still runs: the pane no
    // longer keeps the ignored update.
    #expect(walk.pane == "d")
    #expect(walk.marked == "d")
    if settleFirst { walk.settle() }
    await walk.end(check, press)
    walk.settle()
    #expect(walk.checks.held == nil)
    #expect(walk.pane == "d")
    #expect(walk.stable)
}

// Walk (j): Ignore, then Undo; a failed Ignore; the Ignore of the last row
// of a tab.
@MainActor
@Test func walkJIgnoreUndoAndAFailure() async throws {
    var walk = try PanelWalk(walkList(), select: "c")
    try await walk.pressIgnore()
    #expect(walk.pane == "d")
    #expect(walk.ignore.note?.undo == "c")
    await walk.undo("c")
    #expect(walk.pane == "c")
    let marks = WalkMarks()
    marks.plan(.failed("A reason."))
    walk = try PanelWalk(walkList(), select: "c", marks: marks)
    try await walk.pressIgnore()
    #expect(walk.pane == "c")
    #expect(walk.stable)
    walk = try PanelWalk(walkList(urgent: ["a"]), select: "a")
    try await walk.pressIgnore()
    #expect(walk.pane == "empty")
    #expect(walk.stable)
}

// Walk (l): a gone result, then "Check again" from the gone pane with each
// result, then "Next". The gone result stays while that check runs (it is
// not the press of the action bar), and its result shows there; an update
// that is listed again is selected again.
@MainActor
@Test(arguments: ["fixed", "left", "not fixed", "could not check"])
func walkLACheckFromTheGonePane(result: String) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 42))
    walk.settle()
    #expect(walk.pane == "gone c noProof next")
    let answer: ScanResult =
        switch result {
        case "fixed": .output(try fixedC())
        case "left": .output(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 44))
        case "not fixed": .output(try walkOutput(walkList(), minute: 44))
        default: .locked
        }
    let check = walk.plan(answer)
    let press = try await walk.pressGoneCheck()
    await walk.applied(check)
    walk.settle()
    // While the check runs, the gone result stays and says what the output
    // says (a done row is "Fixed"); an output that lists the update again
    // selects it, with its check running.
    let running =
        switch result {
        case "fixed": "gone c fixed next"
        case "not fixed": "c checking"
        default: "gone c noProof next"
        }
    #expect(walk.pane == running, "\(result)")
    await walk.end(check, press)
    walk.settle()
    let want =
        switch result {
        case "fixed": "gone c fixed next"
        case "left": "gone c leftList next"
        case "not fixed": "c box"
        default: "gone c noProof next"
        }
    #expect(walk.pane == want, "\(result)")
    #expect(walk.stable)
    if result != "not fixed" {
        walk.next()
        #expect(walk.pane == "d", "\(result)")
    }
}

// Walk (l), the end: "Next" of a gone result with no row left shows the tab
// as it is, empty.
@MainActor
@Test func walkLNextWithNoRowLeft() async throws {
    let walk = try PanelWalk(walkList(urgent: ["c"]), select: "c")
    walk.scan(try walkOutput(walkList(urgent: []), minute: 42, extra: ["done": [walkDone("c")]]))
    walk.settle()
    walk.presenter.chooseTab(.urgent)
    #expect(walk.pane == "gone c fixed next")
    walk.next()
    #expect(walk.pane == "empty")
}

// Walk (l), all clear: "Next" of a gone result when the scan left no update
// at all shows the all clear pane, not a blank pane.
@MainActor
@Test func walkLNextWhenAllIsClearShowsAllClear() async throws {
    let walk = try PanelWalk(walkList(urgent: ["c"], high: []), select: "c")
    walk.scan(try walkOutput([], minute: 42, extra: ["done": [walkDone("c")]]))
    walk.settle()
    #expect(walk.presenter.screen.state == .allClear)
    #expect(walk.pane == "gone c fixed next")
    walk.next()
    #expect(walk.pane == "all clear")
}

// Walk (m): a scan that removes the selected row while its check runs and
// the panel is closed. The pane keeps the update with "Checking…" until the
// check ends, then shows the gone result.
@MainActor
@Test func walkMAScanRemovesTheRowDuringItsCheck() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC(minute: 45)))
    let press = try await walk.pressCheck()
    walk.closeAndOpen()
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 42))
    walk.settle()
    #expect(walk.pane == "c checking")
    await walk.end(check, press)
    #expect(walk.pane == "gone c fixed next")
    #expect(walk.stable)
}

// MARK: The defects of the walk review of R810

/// movedC is the output after a check that did not fix c and moved it to
/// the High tab.
private func movedC(high: [String] = ["h1", "h2"], minute: Int = 44) throws -> ScanOutput {
    try walkOutput(walkList(urgent: ["a", "b", "d"], high: high) + [walkThing("c", when: "this_week")], minute: minute)
}

// A click on another row of the tab after the output of the check moved
// the update to the High tab and the settle followed it there, with no hold
// (the panel closed during the check): the follow alone would move the tab
// when the check ends, so only the end of the keep by the click stops the
// move, and the panel stays on the tab of the person.
@MainActor
@Test func aClickOnAnotherRowAfterTheOutputMovesNoTab() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try movedC()))
    let press = try await walk.pressCheck()
    walk.closeAndOpen()
    await walk.applied(check)
    walk.settle()
    #expect(walk.model.selected[.high] == "c")
    walk.click("b")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "b")
}

// The same move with no hold (the panel closed during the check) while the
// Ignored list shows: the list column shows the Ignored list, so the tab
// does not move.
@MainActor
@Test func aCheckThatEndsWhileTheIgnoredListShowsMovesNoTab() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try movedC()))
    let press = try await walk.pressCheck()
    walk.model.showIgnored()
    walk.closeAndOpen()
    await walk.applied(check)
    walk.settle()
    await walk.end(check, press)
    walk.settle()
    #expect(walk.model.selected[.high] == "c")
    #expect(walk.tab == .urgent)
}

// Between the output and the end of the check, an update that moved to
// another tab stays in the pane of the tab of the press with "Checking…",
// held or not, and the list marks no row there; the held result then shows
// in its place.
@MainActor
@Test(arguments: [true, false])
func theMovedUpdateStaysWhileItsCheckRuns(held: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try movedC()))
    let press = try await walk.pressCheck()
    if !held { walk.closeAndOpen() }
    await walk.applied(check)
    walk.settle()
    #expect(walk.tab == .urgent, "held \(held)")
    #expect(walk.pane == "c checking", "held \(held)")
    #expect(walk.marked == nil, "held \(held)")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "c box", "held \(held)")
    #expect(walk.tab == (held ? .urgent : .high), "held \(held)")
}

// A fix that empties the tab of the press: the presenter shows another tab
// at once, but the panel keeps the tab of the running check until it ends,
// so the update stays with "Checking…" and then "Fixed" shows in the same
// tab, with no jump to another tab and back.
@MainActor
@Test func theTabOfARunningCheckStaysWhenTheFixEmptiesIt() async throws {
    let walk = try PanelWalk(walkList(urgent: ["c"]), select: "c")
    let check = walk.plan(.output(try walkOutput(walkList(urgent: []), minute: 44, extra: ["done": [walkDone("c")]])))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "c checking")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "c fixed next")
    walk.next()
    walk.settle()
    #expect(walk.tab == .high)
    #expect(walk.pane == "h1")
}

// Walk (h), the new ID in another tab with no hold: the selection follows
// the new ID there, and the shown tab goes with it.
@MainActor
@Test func aNewIDInAnotherTabWithNoHoldMovesTheTab() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let renamed = try walkOutput(
        walkList(urgent: ["a", "b", "d"]) + [walkThing("c2", when: "this_week", key: "key|c", flaw: "CVE-c")],
        minute: 44)
    let check = walk.plan(.output(renamed))
    let press = try await walk.pressCheck()
    walk.closeAndOpen()
    await walk.applied(check)
    walk.settle()
    await walk.end(check, press)
    walk.settle()
    #expect(walk.model.selected[.high] == "c2")
    #expect(walk.model.selected[.urgent] == "d")
    #expect(walk.tab == .high)
    #expect(walk.marked == "c2")
}

// Walk (l) with a new ID: "Check again" of a gone result finds the update
// under a new ID in the same tab. The row of the new ID is selected, and the
// gone result ends.
@MainActor
@Test func aGoneCheckUnderANewIDSelectsTheNewRow() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 44))
    walk.settle()
    #expect(walk.pane == "gone c noProof next")
    let renamed = try walkOutput(
        [walkThing("a"), walkThing("b"), walkThing("c2", key: "key|c", flaw: "CVE-c"), walkThing("d")]
            + walkList(urgent: [], high: ["h1", "h2"]), minute: 45)
    let check = walk.plan(.output(renamed))
    let press = try await walk.pressGoneCheck()
    await walk.applied(check)
    // A second press while the check runs (a click and ⌘K in one turn) does
    // nothing: the gone result stays until the first check ends.
    let second = try await walk.pressGoneCheck()
    await second.value
    #expect(walk.model.gone[.urgent]?.id == "c")
    await walk.end(check, press)
    // The press settles the model itself, with no settle of the view.
    #expect(walk.marked == "c2")
    #expect(walk.model.gone[.urgent] == nil)
    #expect(walk.stable)
}

// Walk (l) with a move: "Check again" of a gone result finds the update,
// not fixed, in the High tab. The selection follows it there, the tab of the
// press gets the row at the place, and the shown tab stays (the person looks
// at a gone result, so no tab move).
@MainActor
@Test func aGoneCheckThatFindsTheUpdateInAnotherTabFollowsIt() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 44))
    walk.settle()
    let check = walk.plan(.output(try movedC(minute: 45)))
    let press = try await walk.pressGoneCheck()
    await walk.applied(check)
    await walk.end(check, press)
    // The press settles the model itself, with no settle of the view.
    #expect(walk.model.selected[.high] == "c")
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "d")
    #expect(walk.stable)
}

// The place of a held row under a new ID: the check finds c as c2 in the
// High tab, not fixed, so the Urgent tab draws the held row c2 at the place
// of the press, also while a second check of it runs and after it ends.
@MainActor
@Test func aHeldRowUnderANewIDKeepsThePlaceOfThePress() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let renamed = try walkOutput(
        walkList(urgent: ["a", "b", "d"]) + [walkThing("c2", when: "this_week", key: "key|c", flaw: "CVE-c")],
        minute: 44)
    let check = walk.plan(.output(renamed))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.checks.held?.id == "c2")
    #expect(walk.rows(.urgent) == ["a", "b", "c2", "d"])
    let again = walk.plan(.output(renamed))
    let second = try await walk.pressCheck()
    #expect(walk.rows(.urgent) == ["a", "b", "c2", "d"])
    await walk.end(again, second)
    walk.settle()
    #expect(walk.rows(.urgent) == ["a", "b", "c2", "d"])
}

// Walk (j), a failed Ignore of the last row of a tab: the view settles while
// the write runs, so the tab has no row; the failure brings the row back,
// and the settle of the press gives it as the first row, which the end of
// the Ignore makes the person's choice. So when a scan later removes it,
// the tab keeps its gone result (the presenter then shows another tab,
// because the Urgent tab is empty).
@MainActor
@Test func aFailedIgnoreOfTheLastRowKeepsItThePersons() async throws {
    let gate = Gate()
    let marks = WalkMarks()
    marks.plan(.failed("A reason."), gate: gate)
    let walk = try PanelWalk(walkList(urgent: ["a"]), marks: marks)
    let press = Task { try? await walk.pressIgnore() }
    await eventually("the write runs") { marks.calls == 1 }
    walk.settle()
    #expect(walk.model.selected[.urgent] == nil)
    gate.open()
    await press.value
    #expect(walk.marked == "a")
    walk.scan(try walkOutput(walkList(urgent: []), minute: 44, extra: ["done": [walkDone("a")]]))
    walk.settle()
    #expect(walk.model.gone[.urgent]?.id == "a")
}

// A held result that did not fix the update, over a scan that removed the
// update: the output no longer lists the thing, so the pane offers no
// "Ignore" (as for the kept update of a running check); "Check again" stays.
@MainActor
@Test func aHeldResultOfAnUnlistedThingOffersNoIgnore() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 44)))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "c box")
    #expect(walk.offers == [.ignore, .checkAgain])
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 46))
    walk.settle()
    #expect(walk.pane == "c box")
    #expect(walk.offers == [.checkAgain])
}

// MARK: The walks of the walk review of R810

// Walk (w): the same move as `aRowThatTheModelSelectsInAnotherTabMovesNoTab`
// with no hold, after the person chose another tab during the check: the
// tab of the person stays.
@MainActor
@Test func aCheckThatEndsAfterATabChangeMovesNoTab() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try movedC()))
    let press = try await walk.pressCheck()
    walk.closeAndOpen()
    await walk.applied(check)
    walk.settle()
    walk.showTab(.low)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.model.selected[.high] == "c")
    #expect(walk.tab == .low)
}

// Walk (w), the rule itself: the tab moves only after a check that is not
// held, while the list shows the updates, when the person neither selected
// another row nor chose a tab during the check, and the person's selection
// followed the update to another tab.
@MainActor
@Test func theTabMovesOnlyWithTheFollowOfThePersonsSelection() {
    func run(pane: Bool = true, tab: Bool = true) -> PanelModel.PanelRun {
        PanelModel.PanelRun(token: 1, tab: .urgent, row: "c", checked: "c", keepsPane: pane, keepsTab: tab)
    }
    let rows: [(String, PanelModel.PanelRun?, Bool, PanelModel.Mode, UrgencyTab?, UrgencyTab?)] = [
        ("the person's selection followed the update", run(), false, .updates, .high, .high),
        ("the result is held", run(), true, .updates, .high, nil),
        ("the Ignored list shows", run(), false, .ignored, .high, nil),
        ("the person selected another row", run(pane: false), false, .updates, .high, nil),
        ("the person chose a tab", run(tab: false), false, .updates, .high, nil),
        ("the model selects the row in the other tab by chance", run(), false, .updates, nil, nil),
        ("no run", nil, false, .updates, .high, nil),
    ]
    for (name, run, held, mode, followedTo, want) in rows {
        #expect(panelTabAfterPress(run: run, held: held, mode: mode, followedTo: followedTo) == want, "\(name)")
    }
}

// The rule of "Next" of a held result: it stays in the tab of the result
// only when the panel would show a less urgent tab and the tab of the result
// lists rows. A more urgent tab shows for a new thing there (R542), and
// "Next" must not hide it.
@Test func nextOfAHeldResultStaysInItsTabOnlyWhenTheTabHasRows() {
    let rows: [(String, UrgencyTab, UrgencyTab, [Thing.ID]?, UrgencyTab?)] = [
        ("an Undo brought a row back to the emptied tab", .urgent, .high, ["b"], .urgent),
        ("a fix emptied the tab", .urgent, .high, [], nil),
        ("the output lists no such tab", .urgent, .high, nil, nil),
        ("the panel shows the tab of the result", .urgent, .urgent, ["b"], nil),
        ("a new thing came to a more urgent tab during the hold", .high, .urgent, ["b"], nil),
        ("the less urgent tab shows though the tab has rows", .high, .low, ["b"], .high),
    ]
    for (name, held, shown, list, want) in rows {
        #expect(panelTabAfterNext(held: held, shown: shown, rows: list) == want, "\(name)")
    }
}

// Walk (q): a click on the held row of a result that did not fix the
// update ends the hold and selects the row, which shows its result.
@MainActor
@Test func walkQAClickOnTheHeldRowOfANotFixedResult() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 44)))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.checks.held != nil)
    #expect(walk.pane == "c box")
    walk.click("c")
    walk.settle()
    #expect(walk.checks.held == nil)
    #expect(walk.marked == "c")
    #expect(walk.pane == "c box")
    #expect(walk.stable)
}

// Walk (r): a step of the person between the output and the end of the
// check. A click on another row shows that row, and the check then holds
// nothing (a click ends the hold); a tab change shows that tab, which
// stays; a Copy in the kept pane changes nothing, and "Fixed" comes.
@MainActor
@Test(arguments: ["click", "tab", "copy"])
func walkRAStepInTheWindow(step: String) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "c checking", "\(step)")
    switch step {
    case "click": walk.click("b")
    case "tab": walk.showTab(.high)
    default: walk.copy()
    }
    walk.settle()
    let window = ["click": "b", "tab": "h1", "copy": "c checking"][step]
    #expect(walk.pane == window, "\(step)")
    await walk.end(check, press)
    walk.settle()
    let end = ["click": "b", "tab": "h1", "copy": "c fixed next"][step]
    #expect(walk.pane == end, "\(step)")
    #expect(walk.tab == (step == "tab" ? .high : .urgent), "\(step)")
    #expect(walk.stable)
}

// Walk (j): two Ignores in one tab before the first ends. The model keeps
// one record for each tab, so the second Ignore replaces the record of the
// first: when the first one fails, its update comes back but is not
// selected again; the selection stays on the row that the second Ignore
// gave. The note says why the first one failed.
@MainActor
@Test func twoIgnoresInOneTabKeepOneRecord() async throws {
    let first = Gate()
    let marks = WalkMarks()
    marks.plan(.failed("A reason."), gate: first)
    let walk = try PanelWalk(walkList(), select: "c", marks: marks)
    let one = Task { try? await walk.pressIgnore() }
    await eventually("the first write runs") { marks.calls == 1 }
    walk.settle()
    #expect(walk.pane == "d")
    try await walk.pressIgnore()
    walk.settle()
    #expect(walk.pane == "b")
    first.open()
    await one.value
    walk.settle()
    #expect(walk.rows(.urgent) == ["a", "b", "c"])
    #expect(walk.marked == "b")
}

// The press helper that the pane puts in the environment
// (`PanePress.claiming`) makes the row of the pane the person's choice
// before the press acts: with the row that the model selected at the open,
// it runs its effect, and when a scan removes the row, its gone result
// shows. That each view (a link, a fold, a flaw row, Copy) calls the helper
// is read in review: no test here can press a view.
@MainActor
@Test func thePressHelperOfThePaneClaimsItsRow() throws {
    let walk = try PanelWalk(walkList())
    #expect(walk.marked == "a")
    let ran = Flag()
    PanePress.claiming(pane: walk.sight.pane, model: walk.model, checks: walk.checks, presenter: walk.presenter)({
        ran.on = true
    })
    #expect(ran.on)
    walk.scan(try walkOutput(walkList(urgent: ["b", "c", "d"]), minute: 44, extra: ["done": [walkDone("a")]]))
    walk.settle()
    #expect(walk.pane == "gone a fixed next")
}

// Undo of the note while a held "Fixed" emptied the Urgent tab, so the
// presenter shows the High tab but the panel shows the Urgent tab of the
// held result: the Undo selects its update in the tab that the panel shows,
// and "Next" stays in that tab, which has a row again, so the update that
// the person brought back shows.
@MainActor
@Test func anUndoSelectsItsUpdateInTheTabThatThePanelShows() async throws {
    let walk = try PanelWalk(walkList(urgent: ["b", "c"]), select: "b")
    try await walk.pressIgnore()
    walk.settle()
    #expect(walk.pane == "c")
    #expect(walk.ignore.note?.undo == "b")
    let fixed = try walkOutput(walkList(urgent: ["b"]), minute: 44, extra: ["done": [walkDone("c")]])
    let check = walk.plan(.output(fixed))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "c fixed next")
    await walk.undo("b")
    walk.settle()
    // The held "Fixed" still draws over the selection until "Next".
    #expect(walk.model.selected[.urgent] == "b")
    #expect(walk.model.gone[.urgent] == nil)
    walk.next()
    walk.settle()
    #expect(walk.tab == .urgent)
    #expect(walk.marked == "b")
    #expect(walk.pane == "b")
}

// The unfolded flaws of an update stay while the pane keeps it during its
// check ("Show all N flaws" does not fold under "Checking…"). When the run
// ends, they stay over the gone result of a fix, and fold when the update
// moved to another tab, as a follow folds them.
@MainActor
@Test(arguments: [true, false])
func theUnfoldedFlawsStayInTheKeptPane(fixed: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    pressPane(pane: walk.sight.pane, model: walk.model, checks: walk.checks, presenter: walk.presenter) {
        walk.model.showAllFlaws(of: "c")
    }
    let check = walk.plan(.output(fixed ? try fixedC() : try movedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "c checking", "fixed \(fixed)")
    #expect(walk.model.allFlaws == "c", "fixed \(fixed)")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.model.allFlaws == (fixed ? "c" : nil), "fixed \(fixed)")
}

// The Ignore of the only row of the Urgent tab while its check runs: the
// Ignore ends the keep of the pane but makes no tab choice, so the panel
// keeps the tab of the press until the check ends, though the output of the
// check, with the row hidden, makes the presenter show another tab; then
// the panel shows that tab, with no tab move by the press.
@MainActor
@Test func anIgnoreDuringTheCheckOfTheLastRowKeepsTheTabUntilTheCheckEnds() async throws {
    let walk = try PanelWalk(walkList(urgent: ["c"]), select: "c")
    let check = walk.plan(.output(try walkOutput(walkList(urgent: ["c"]), minute: 44)))
    let press = try await walk.pressCheck()
    try await walk.pressIgnore()
    await walk.applied(check)
    walk.settle()
    #expect(walk.presenter.shownTab == .high)
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "empty")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.tab == .high)
    #expect(walk.pane == "h1")
}

// MARK: The keys (Task 8)

// The keys of the bar act only on what the pane shows (R810). ⌘K checks the
// update of the pane. While the pane
// keeps the update of its running check ("Checking…"), ⌘I and ⌘K are off,
// so no key ignores it or checks it a second time; on the held "Fixed" only
// "Next" shows, and Return presses it, as the button does.
@MainActor
@Test func theKeysOfTheBarDoNothingWhileThePaneKeepsTheUpdate() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = await walk.key(.checkAgain)
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "c checking")
    #expect(!PanelCommand.ignore.isEnabled(walk.keys))
    #expect(!PanelCommand.checkAgain.isEnabled(walk.keys))
    await walk.key(.ignore).value
    await walk.key(.checkAgain).value
    #expect(walk.marks.calls == 0)
    #expect(walk.pane == "c checking")
    await walk.end(check, press)
    #expect(walk.pane == "c fixed next")
    #expect(!PanelCommand.ignore.isEnabled(walk.keys))
    #expect(!PanelCommand.checkAgain.isEnabled(walk.keys))
    await walk.key(.mainButton).value
    #expect(walk.pane == "d")
    #expect(walk.stable)
}

// The main button of the pane that keeps the update of its running check
// acts on that update, as on the update itself: R810, point 13, takes away
// only "Ignore" and the "Check again" of the entries. A click on the button
// and Return each run the effect of the end button once, and neither changes
// a selection. The update was fixed, or it moved to the High tab, where the
// settle follows the person's selection.
@MainActor
@Test(arguments: ["fixed", "moved"])
func theMainButtonOfTheKeptUpdateActsOnIt(after: String) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let output =
        after == "fixed"
        ? try fixedC()
        : try walkOutput(walkList(urgent: ["a", "b", "d"]) + [walkThing("c", when: "this_week")], minute: 44)
    let check = walk.plan(.output(output))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "c checking", "\(after)")
    let selected = walk.model.selected
    let gone = walk.model.gone.mapValues(\.id)
    #expect(PanelCommand.mainButton.isEnabled(walk.keys), "\(after)")
    await walk.clickMain()?.value
    #expect(walk.endPresses == 1, "\(after)")
    await walk.key(.mainButton).value
    #expect(walk.endPresses == 2, "\(after)")
    #expect(walk.pane == "c checking", "\(after)")
    #expect(walk.model.selected == selected, "\(after)")
    #expect(walk.model.gone.mapValues(\.id) == gone, "\(after)")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == (after == "fixed" ? "c fixed next" : "c box"), "\(after)")
}

// R810, point 12: the move of the shown tab after a check is a tab choice,
// so it also ends the kept tab of another check that the person started in
// the same tab and that still runs. Else the panel shows the tab of the
// press until that other check ends. The check of b starts first, then a
// click on c ends its kept pane, and the check of c moves c to the High tab
// with no held result (the panel closed and opened while it ran).
@MainActor
@Test func aTabMoveAfterACheckEndsTheKeptTabOfAnotherCheck() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let moved = { (minute: Int) in
        try walkOutput(walkList(urgent: ["a", "b", "d"]) + [walkThing("c", when: "this_week")], minute: minute)
    }
    let other = walk.plan(.output(try moved(45)))
    let second = try await walk.pressCheck()
    walk.click("c")
    let check = walk.plan(.output(try moved(44)))
    let press = try await walk.pressCheck()
    walk.closeAndOpen()
    await walk.applied(check)
    walk.settle()
    await walk.end(check, press)
    #expect(walk.checks.held == nil)
    #expect(walk.tab == .high)
    #expect(walk.pane == "c box")
    await walk.end(other, second)
    walk.settle()
    #expect(walk.tab == .high)
}

// "Show again" of the gone result of an update that a scan ignored is a
// press of the bar, as each button of the bar (R810): it asks the update
// back, so the gone result says that it shows again after the next scan and
// offers "Show again" no more, and the selection stays.
@MainActor
@Test func showAgainOfAGoneResultAsksTheUpdateBack() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let ignored: [String: Any] = [
        "id": "c", "place": "mac", "kind": "app", "name": "Example c", "location": "/Applications/c.app",
        "when": "today", "ignored_at": "2026-11-28T09:41:00Z", "by_agent": false,
    ]
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 42, extra: ["ignored": [ignored]]))
    walk.settle()
    #expect(walk.pane == "gone c ignored next")
    #expect(walk.barButtons == [.showAgain])
    await walk.showAgainOfGone()
    walk.settle()
    #expect(walk.presenter.askedBack == ["c"])
    #expect(walk.barButtons == [])
    #expect(walk.pane == "gone c ignored next")
}

// A leave of the panel closes the search as Escape does (R813, point 2), so
// the next open shows the tab and its selection as they were before the
// search, and never the old words hours later. The Ignored list stays open
// over a leave.
@MainActor
@Test func aLeaveClosesTheSearchAndKeepsTheIgnoredList() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h2")
    #expect(walk.pane == "h2")
    walk.closeAndOpen()
    #expect(!walk.sight.searchShows)
    #expect(walk.tab == .urgent)
    #expect(walk.marked == "b")
    #expect(walk.pane == "b")
    walk.model.showIgnored()
    walk.closeAndOpen()
    #expect(walk.model.mode == .ignored)
}

// ⌘I ignores the update of the pane and no other row: the row at its place
// is then selected, as after a click on "Ignore", and ⌘Z is the Undo of the
// note, which selects the update again.
@MainActor
@Test func theKeysIgnoreAndUndoTheUpdateOfThePane() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    #expect(PanelCommand.ignore.isEnabled(walk.keys))
    #expect(!PanelCommand.undo.isEnabled(walk.keys))
    await walk.key(.ignore).value
    #expect(walk.marks.calls == 1)
    #expect(walk.ignore.note?.undo == "b")
    #expect(walk.pane == "c")
    #expect(PanelCommand.undo.isEnabled(walk.keys))
    await walk.key(.undo).value
    #expect(walk.pane == "b")
    #expect(walk.stable)
}

// The keys of a gone result are its buttons: ⌘K is its "Check again", which
// runs against the update as it was shown (R734), Return its "Next", and ⌘I
// is off, because a gone update has no "Ignore".
@MainActor
@Test(arguments: [true, false])
func theKeysOfAGoneResultAreItsButtons(check: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 42))
    walk.settle()
    #expect(walk.pane == "gone c noProof next")
    #expect(!PanelCommand.ignore.isEnabled(walk.keys))
    guard check else {
        await walk.key(.mainButton).value
        #expect(walk.pane == "d")
        return
    }
    let planned = walk.plan(.output(try walkOutput(walkList(), minute: 44)))
    let press = await walk.key(.checkAgain)
    await walk.applied(planned)
    walk.settle()
    #expect(walk.pane == "c checking")
    await walk.end(planned, press)
    walk.settle()
    #expect(walk.pane == "c box")
    #expect(walk.stable)
}

// Up and down select a row as a click does (`pressRow`): the row is the
// person's choice, so its gone result shows when it leaves, a held result
// ends, and nothing moves at the first row. From a gone result, the arrows
// go on from its place: up gives the row before it.
@MainActor
@Test func theArrowsSelectAsAClickDoes() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.down).value
    #expect(walk.pane == "c")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 42))
    walk.settle()
    #expect(walk.pane == "gone c noProof next")
    await walk.key(.up).value
    #expect(walk.pane == "b")
    await walk.key(.up).value
    #expect(walk.pane == "a")
    await walk.key(.up).value
    #expect(walk.pane == "a")
    // A held result that did not fix its update ends at a key, as at a
    // click on another row.
    walk.click("b")
    let check = walk.plan(.output(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 44)))
    let press = try await walk.pressCheck()
    await walk.end(check, press)
    #expect(walk.pane == "b box")
    await walk.key(.down).value
    #expect(walk.checks.held == nil)
    #expect(walk.pane == "d")
}

// Down from a gone result selects the row that "Next" selects: the row at
// the place of the gone row.
@MainActor
@Test func downFromAGoneResultSelectsTheRowOfNext() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 42))
    walk.settle()
    #expect(walk.pane == "gone c noProof next")
    await walk.key(.down).value
    #expect(walk.pane == "d")
    #expect(walk.model.gone[.urgent] == nil)
}

// B10: typing previews the first result, in its own tab, while the tab and
// its selection stay. Return then acts on that result: it becomes the
// selection of its tab as the person's choice, the search closes, and the
// main button acts on it. By the hidden button while the field has no focus,
// and by the field's submit while it has the focus, when the hidden button
// is off.
@MainActor
@Test(arguments: ["hidden button", "field"])
func returnActsOnThePreviewInItsTab(path: String) async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h")
    #expect(walk.marked == "h1")
    #expect(walk.pane == "h1")
    #expect(walk.tab == .urgent)
    #expect(walk.model.selected[.urgent] == "b")
    // `/` gave the field the focus.
    #expect(walk.searchFocused)
    if path == "field" {
        #expect(!PanelCommand.mainButton.isEnabled(walk.keys))
        #expect(walk.keys.submits)
        await walk.submit().value
    } else {
        // The person clicks the pane, so the field has no focus.
        walk.searchFocused = false
        #expect(!walk.keys.submits)
        await walk.key(.mainButton).value
    }
    #expect(walk.model.search == nil)
    #expect(walk.tab == .high)
    #expect(walk.model.selected[.high] == "h1")
    #expect(walk.pane == "h1")
    // The selection is the person's: when the update leaves, its gone
    // result shows.
    walk.scan(try walkOutput(walkList(high: ["h2"]), minute: 42))
    walk.settle()
    #expect(walk.pane == "gone h1 noProof next")
}

// Up, down and a click move the preview in the results and stop at their
// edges; no tab, no selection of a tab and no choice of the person changes.
// Escape then shows the tab and its selection as they were: the model's
// first row of the High tab is still the model's, so when it leaves, the
// row at its place shows, with no gone result.
@MainActor
@Test func browsingTheResultsChangesNoTabAndNoSelection() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h")
    await walk.key(.down).value
    #expect(walk.marked == "h2")
    #expect(walk.pane == "h2")
    await walk.key(.down).value
    #expect(walk.marked == "h2")
    await walk.key(.up).value
    #expect(walk.marked == "h1")
    await walk.key(.up).value
    #expect(walk.marked == "h1")
    walk.clickResult("h2")
    #expect(walk.pane == "h2")
    #expect(walk.tab == .urgent)
    #expect(walk.presenter.shownTab == .urgent)
    #expect(walk.model.selected == [.urgent: "b", .high: "h1"])
    await walk.key(.escape).value
    #expect(walk.model.search == nil)
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "b")
    #expect(!PanelCommand.escape.isEnabled(walk.keys))
    walk.scan(try walkOutput(walkList(high: ["h2"]), minute: 42))
    walk.settle()
    #expect(walk.model.selected[.high] == "h2")
    #expect(walk.model.gone[.high] == nil)
}

// A held "Fixed" stays under the search: the preview shows the result as
// the output lists it, and Escape shows the held "Fixed" again with "Next".
@MainActor
@Test func escapeShowsTheHeldResultAgain() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = await walk.key(.checkAgain)
    await walk.end(check, press)
    #expect(walk.pane == "c fixed next")
    await walk.key(.search).value
    walk.type("h2")
    #expect(walk.pane == "h2")
    #expect(walk.checks.held != nil)
    await walk.key(.escape).value
    #expect(walk.pane == "c fixed next")
    #expect(walk.tab == .urgent)
}

// The pane that keeps an update while its check runs ("Checking…") stays
// under the search, and shows again at Escape until the check ends.
@MainActor
@Test func escapeShowsTheKeptUpdateAgain() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = await walk.key(.checkAgain)
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "c checking")
    await walk.key(.search).value
    walk.type("h2")
    #expect(walk.pane == "h2")
    await walk.key(.escape).value
    #expect(walk.pane == "c checking")
    await walk.end(check, press)
    #expect(walk.pane == "c fixed next")
}

// A search with no match shows nothing in the pane and has no bar, so no
// key of the bar acts, by the hidden buttons or by the field: Return
// changes nothing.
@MainActor
@Test func aSearchWithNoMatchOffersNoKeyOfTheBar() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("nothing like this")
    #expect(walk.pane == "nothing")
    #expect(walk.marked == nil)
    for command in [PanelCommand.mainButton, .ignore, .checkAgain] {
        #expect(!command.isEnabled(walk.keys), "\(command)")
    }
    await walk.key(.mainButton).value
    walk.searchFocused = true
    #expect(!walk.keys.submits)
    await walk.submit().value
    #expect(walk.model.search?.query == "nothing like this")
    #expect(walk.model.selected[.urgent] == "b")
    #expect(walk.marks.calls == 0)
}

// A scan that takes the previewed update out of the results shows the first
// result, with no gone result, and a later scan that lists it again does not
// bring the preview back; a scan that takes the last result out shows the
// words of no match.
@MainActor
@Test func aScanThatRemovesThePreviewShowsTheFirstResult() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h")
    await walk.key(.down).value
    #expect(walk.marked == "h2")
    walk.scan(try walkOutput(walkList(high: ["h1"]), minute: 42))
    walk.settle()
    #expect(walk.marked == "h1")
    #expect(walk.pane == "h1")
    #expect(walk.model.gone[.high] == nil)
    walk.scan(try walkOutput(walkList(), minute: 43))
    walk.settle()
    #expect(walk.marked == "h1")
    walk.type("h1")
    walk.scan(try walkOutput(walkList(high: ["h2"]), minute: 44))
    walk.settle()
    guard case .noMatch = walk.sight.search else {
        Issue.record("a search whose last result left must say that nothing matches")
        return
    }
    #expect(walk.pane == "nothing")
}

// ⌘I on a previewed update in another tab: the update becomes the selection
// of its tab, the search closes, then the Ignore of the bar runs, so the row
// at its place is selected and Undo brings the update back, as after an
// Ignore in the tab.
@MainActor
@Test func anIgnoreOfThePreviewActsInItsTab() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h1")
    // While the field has the focus, ⌘I is the field's (B9); the person
    // clicks the pane first.
    #expect(!PanelCommand.ignore.isEnabled(walk.keys))
    walk.searchFocused = false
    await walk.key(.ignore).value
    #expect(walk.marks.calls == 1)
    #expect(walk.model.search == nil)
    #expect(walk.tab == .high)
    #expect(walk.pane == "h2")
    #expect(walk.ignore.note?.undo == "h1")
    await walk.key(.undo).value
    #expect(walk.tab == .high)
    #expect(walk.pane == "h1")
    #expect(walk.stable)
}

// A press of the pane on a previewed update (Copy, a link, a fold, the
// editor button, a press of the Docker pane: `PanePress`) commits it first,
// as a press of the bar does: the update becomes the selection of its tab,
// and the search closes.
@MainActor
@Test func aPressOfThePaneOnThePreviewCommitsIt() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h2")
    walk.copy()
    #expect(walk.model.search == nil)
    #expect(walk.tab == .high)
    #expect(walk.model.selected[.high] == "h2")
    #expect(walk.pane == "h2")
}

// ⌘K on a previewed update in another tab that the check fixes: the held
// "Fixed" shows in its tab with "Next", as after "Check again" in the tab.
@MainActor
@Test func aCheckOfThePreviewHoldsItsResultInItsTab() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h1")
    let fixed = try walkOutput(walkList(high: ["h2"]), minute: 44, extra: ["done": [walkDone("h1")]])
    let check = walk.plan(.output(fixed))
    walk.searchFocused = false
    let press = await walk.key(.checkAgain)
    #expect(walk.model.search == nil)
    await walk.end(check, press)
    #expect(walk.tab == .high)
    #expect(walk.pane == "h1 fixed next")
    await walk.key(.mainButton).value
    #expect(walk.pane == "h2")
}

// 1, 2 and 3 leave the Ignored list for their tab, as the prototype's
// `tab()` does.
@MainActor
@Test func aTabKeyLeavesTheIgnoredList() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    walk.model.showIgnored()
    #expect(PanelCommand.tab2.isEnabled(walk.keys))
    await walk.key(.tab2).value
    #expect(walk.model.mode == .updates)
    #expect(walk.tab == .high)
    #expect(walk.pane == "h1")
}

// Two presses of Return in one turn on a held "Fixed": both read the pane
// as it was drawn, with "Next". The first moves on to d; the second finds no
// held result and does nothing, so it never presses the main button of d,
// which was not drawn when it fired.
@MainActor
@Test func twoReturnsInOneTurnMoveOnOnce() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = await walk.key(.checkAgain)
    await walk.end(check, press)
    #expect(walk.pane == "c fixed next")
    await walk.keyTwice(.mainButton)
    #expect(walk.pane == "d")
    #expect(walk.endPresses == 0)
    #expect(walk.stable)
}

// A tab choice closes the search, as in the prototype; the search leaves the
// Ignored list, the Ignored list closes the search, and Escape leaves the
// Ignored list. A click on a notification closes the search.
@MainActor
@Test func aTabChoiceAndTheIgnoredListCloseTheSearch() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.find).value
    walk.type("example")
    // While the field has the focus, 2 types into it (B9).
    #expect(!PanelCommand.tab2.isEnabled(walk.keys))
    walk.searchFocused = false
    await walk.key(.tab2).value
    #expect(walk.model.search == nil)
    #expect(walk.tab == .high)
    await walk.key(.find).value
    walk.model.showIgnored()
    #expect(walk.model.search == nil)
    // The search leaves the Ignored list, as in the prototype.
    await walk.key(.find).value
    #expect(walk.model.mode == .updates)
    #expect(walk.model.search?.query == "")
    walk.model.showIgnored()
    #expect(PanelCommand.escape.isEnabled(walk.keys))
    await walk.key(.escape).value
    #expect(walk.model.mode == .updates)
    #expect(walk.pane == "h1")
    // A click on a notification closes the search too.
    await walk.key(.find).value
    walk.model.show(tab: .low)
    #expect(walk.model.search == nil)
    await walk.key(.find).value
    walk.model.openHealth()
    #expect(walk.model.search == nil)
}

/// walkDocker is the Docker group of the fixture, in the Urgent tab.
func walkDocker() throws -> [String: Any] {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    let json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    return try #require((json["things"] as? [[String: Any]])?.first)
}

// The keys of the Docker group (B11): ⌘I is off, because the group has no
// "Ignore" (M2), and ⌘K checks its main entry and holds that result, as the
// "Check again" of the bar does. When every entry is ignored and the group
// row left, Return is the "Next" of "No Docker entry is left to show".
@MainActor
@Test func theKeysOfTheDockerGroupAreThoseOfItsBar() async throws {
    let walk = try PanelWalk(walkList() + [try walkDocker()], select: "docker")
    let group = try #require(walk.presenter.dockerGroup("docker"))
    #expect(!PanelCommand.ignore.isEnabled(walk.keys))
    #expect(PanelCommand.checkAgain.isEnabled(walk.keys))
    let check = walk.plan(.output(try walkOutput(walkList() + [try walkDocker()], minute: 44)))
    let press = await walk.key(.checkAgain)
    await walk.end(check, press)
    #expect(walk.checks.held?.snapshot.id == group.main.id)
    // The pane shows the main entry as its own update, and its presses act
    // on the row that the list marks, the group row.
    #expect(walk.sight.pane.row == "docker")
    walk.click("docker")
    // The Urgent entries go last, so the group stays in the Urgent tab until
    // its last entry goes, and its row leaves there.
    for entry in group.entries.sorted(by: { ($0.when == "today" ? 1 : 0) < ($1.when == "today" ? 1 : 0) }) {
        await walk.pressEntryIgnore(entry)
    }
    walk.settle()
    #expect(walk.pane == "none left next")
    #expect(PanelCommand.mainButton.isEnabled(walk.keys))
    await walk.key(.mainButton).value
    #expect(walk.pane == "d")
}

// A held result can keep the panel on a tab that the presenter left: a new
// thing came to the Urgent tab while the result of a check in the High tab
// was held (R542). A click or a key on a row of that tab is a choice of the
// tab too, so the row that the person chose stays on screen when the hold
// ends; a click on the held row itself selects it, as the rule of a held
// row that the output lists says. Browsing the search keeps the hold and the
// tab; the commit of the preview selects it in that tab.
@MainActor
@Test(arguments: ["click", "key", "held row", "search"])
func aRowPressKeepsTheTabThatAHoldKept(step: String) async throws {
    let walk = try PanelWalk(walkList(urgent: ["a", "b"], high: ["h1", "h2"]))
    walk.showTab(.high)
    walk.click("h1")
    let check = walk.plan(.output(try walkOutput(walkList(urgent: ["a", "b", "n"], high: ["h1", "h2"]), minute: 44)))
    let press = await walk.key(.checkAgain)
    await walk.end(check, press)
    #expect(walk.pane == "h1 box")
    #expect(walk.tab == .high)
    #expect(walk.presenter.shownTab == .urgent)
    var chosen = "h2"
    switch step {
    case "click":
        walk.click("h2")
    case "key":
        await walk.key(.down).value
    case "held row":
        chosen = "h1"
        walk.click("h1")
    default:
        await walk.key(.search).value
        walk.type("h")
        await walk.key(.down).value
        #expect(walk.pane == "h2")
        #expect(walk.checks.held != nil)
        #expect(walk.model.selected[.high] == "h1")
        await walk.submit().value
        #expect(walk.model.search == nil)
    }
    #expect(walk.checks.held == nil, "step \(step)")
    #expect(walk.model.selected[.high] == chosen, "step \(step)")
    #expect(walk.tab == .high, "step \(step)")
    // The held row keeps the result of its own check, which did not end
    // the update, as any selection of that update does.
    #expect(walk.pane == (step == "held row" ? "h1 box" : chosen), "step \(step)")
}

// "Next" of a held result keeps the jump of R542: when a new thing came to
// the Urgent tab while a fix in the High tab was held, "Next" shows Urgent.
@MainActor
@Test func nextOfAHeldResultStillShowsTheMoreUrgentTab() async throws {
    let walk = try PanelWalk(walkList(urgent: ["a", "b"], high: ["h1", "h2"]))
    walk.showTab(.high)
    walk.click("h1")
    let fixed = try walkOutput(
        walkList(urgent: ["a", "b", "n"], high: ["h2"]), minute: 44, extra: ["done": [walkDone("h1")]])
    let check = walk.plan(.output(fixed))
    let press = await walk.key(.checkAgain)
    await walk.end(check, press)
    #expect(walk.pane == "h1 fixed next")
    #expect(walk.tab == .high)
    await walk.key(.mainButton).value
    #expect(walk.tab == .urgent)
}

// A scan that adds a result above the preview that the words showed first
// keeps the preview and its pane, so Return acts on the update that the
// person sees.
@MainActor
@Test func aScanThatAddsAResultAboveKeepsThePreview() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h")
    #expect(walk.marked == "h1")
    walk.scan(try walkOutput(walkList(high: ["h0", "h1", "h2"]), minute: 42))
    walk.settle()
    #expect(walk.marked == "h1")
    #expect(walk.pane == "h1")
}

// The commit of a preview in the tab that the panel shows is exactly a
// click on its row: a running check of another row that keeps the tab keeps
// it, as after a click, and the search closes.
@MainActor
@Test(arguments: ["click", "search"])
func aCommitInTheShownTabIsAClick(path: String) async throws {
    let walk = try PanelWalk(walkList(), select: "a")
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 44)))
    let press = await walk.key(.checkAgain)
    #expect(walk.model.keptTab == .urgent)
    if path == "click" {
        walk.click("b")
    } else {
        await walk.key(.search).value
        walk.type("b")
        await walk.submit().value
    }
    #expect(walk.model.search == nil, "path \(path)")
    #expect(walk.model.selected[.urgent] == "b", "path \(path)")
    #expect(walk.model.keptTab == .urgent, "path \(path)")
    #expect(walk.pane == "b", "path \(path)")
    await walk.end(check, press)
}

// The field sends the request of Return only while it has the focus and
// the search shows, and the request names the row of the pane at the press,
// the preview.
@MainActor
@Test func aReturnOfTheFieldNamesThePreviewWhileTheFieldHasTheFocus() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h")
    #expect(panelSubmitRequest(sight: walk.sight, token: 1) == PanelSubmit(token: 1, row: .row("h1")))
    walk.searchFocused = false
    #expect(panelSubmitRequest(sight: walk.sight, token: 2) == nil)
    await walk.key(.escape).value
    // The view gives the focus back one draw after the search closes; a
    // Return in between sends nothing.
    let closed = walk.presenter.panelSight(model: walk.model, held: nil, notice: false, searchFocused: true)
    #expect(panelSubmitRequest(sight: closed, token: 3) == nil)
}

// A letter and Return in one turn, before the panel draws again: the request
// names the first result of the new words, and the bar of that result
// answers it once.
@MainActor
@Test func aLetterAndReturnInOneTurnActOnTheNewFirstResult() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h")
    await walk.draw().value
    #expect(walk.pane == "h1")
    walk.type("h2")
    walk.returnInField()
    await walk.draw().value
    #expect(walk.endPresses == 1)
    #expect(walk.model.search == nil)
    #expect(walk.tab == .high)
    #expect(walk.model.selected[.high] == "h2")
    await walk.draw().value
    #expect(walk.endPresses == 1)
}

// A request of Return that no bar answered goes when the pane changes, so a
// backspace back to the row that it names runs nothing.
@MainActor
@Test func aReturnThatNoBarAnsweredNeverActsLater() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    walk.type("h")
    await walk.draw().value
    let before = walk.sight
    walk.type("h2")
    walk.returnInField(at: before)
    await walk.draw().value
    #expect(walk.pane == "h2")
    walk.type("h")
    await walk.draw().value
    #expect(walk.pane == "h1")
    #expect(walk.endPresses == 0)
    #expect(walk.model.search?.query == "h")
}

// Return in the focused field presses "Next" of a gone result once, as the
// hidden Return button does when the field has no focus.
@MainActor
@Test func returnInTheFieldPressesNextOfAGoneResult() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.scan(try walkOutput(walkList(urgent: ["a", "b", "d"]), minute: 42))
    walk.settle()
    #expect(walk.pane == "gone c noProof next")
    await walk.key(.search).value
    #expect(walk.keys.submits)
    await walk.submit().value
    #expect(walk.pane == "d")
    #expect(walk.model.gone[.urgent] == nil)
    await walk.draw().value
    #expect(walk.pane == "d")
    #expect(walk.endPresses == 0)
}

// A click on a held "Fixed" row that the output no longer lists only ends the
// hold, so it chooses the tab as "Next" on the same result does
// (`panelTabAfterNext`). In the first order the High tab shows with no tab
// choice, because Urgent is empty, and the fix empties High, so the panel
// shows Low, the tab of the presenter, and not an empty High. In the second a
// new thing comes to Urgent (R542), which shows. In the third an Undo brought
// a row back into High, so the panel stays there.
@MainActor
@Test(arguments: ["the fix empties the tab", "a new thing came", "an Undo brought a row back"])
func aClickOnAFixedHeldRowChoosesTheTabOfNext(order: String) async throws {
    let low = [walkThing("l1", when: "later")]
    let walk: PanelWalk
    let fixed: ScanOutput
    switch order {
    case "the fix empties the tab":
        walk = try PanelWalk(walkList(urgent: [], high: ["h1"]) + low)
        fixed = try walkOutput(walkList(urgent: [], high: []) + low, minute: 44, extra: ["done": [walkDone("h1")]])
    case "a new thing came":
        walk = try PanelWalk(walkList(urgent: ["a", "b"]))
        walk.showTab(.high)
        fixed = try walkOutput(
            walkList(urgent: ["a", "b", "n"], high: ["h2"]), minute: 44, extra: ["done": [walkDone("h1")]])
    default:
        walk = try PanelWalk(walkList(urgent: [], high: ["h1", "h2"]) + low)
        try await walk.pressIgnore(on: "h2", in: .high)
        // The engine lists h2 until a scan applies the mark; the pending
        // Ignore hides it, so the fix empties High.
        fixed = try walkOutput(
            walkList(urgent: [], high: ["h2"]) + low, minute: 44, extra: ["done": [walkDone("h1")]])
    }
    walk.click("h1")
    let check = walk.plan(.output(fixed))
    let press = await walk.key(.checkAgain)
    await walk.end(check, press)
    #expect(walk.pane == "h1 fixed next", "order \(order)")
    #expect(walk.tab == .high, "order \(order)")
    #expect(walk.presenter.shownTab == (order == "a new thing came" ? .urgent : .low), "order \(order)")
    if order == "an Undo brought a row back" { await walk.undo("h2") }
    walk.click("h1")
    #expect(walk.checks.held == nil, "order \(order)")
    let want: [String: UrgencyTab] = [
        "the fix empties the tab": .low, "a new thing came": .urgent, "an Undo brought a row back": .high,
    ]
    #expect(walk.tab == want[order], "order \(order)")
}

// A preview with no pick of the person stays where it is when a scan adds a
// result above it: after its picked row left, and after words that found
// nothing until a scan added a result.
@MainActor
@Test(arguments: ["the pick left", "no result"])
func aScanThatAddsAResultAboveKeepsThePreviewWithNoPick(order: String) async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.search).value
    let first: Thing.ID
    if order == "the pick left" {
        walk.type("h")
        await walk.key(.down).value
        #expect(walk.marked == "h2")
        walk.scan(try walkOutput(walkList(high: ["h1"]), minute: 42))
        walk.settle()
        first = "h1"
        #expect(walk.marked == first)
        walk.scan(try walkOutput(walkList(high: ["h0", "h1"]), minute: 43))
    } else {
        walk.type("h3")
        #expect(walk.pane == "nothing")
        walk.scan(try walkOutput(walkList(high: ["h1", "h2", "h3"]), minute: 42))
        walk.settle()
        first = "h3"
        #expect(walk.marked == first)
        walk.scan(try walkOutput(walkList(high: ["h1", "h2", "h30", "h3"]), minute: 43))
    }
    walk.settle()
    #expect(walk.marked == first, "order \(order)")
    #expect(walk.pane == first, "order \(order)")
}

// The model selects the group row at an open, and ⌘K holds the result of
// the main entry, which the pane shows as its own update. A second ⌘K there
// checks the main entry again under the group row, the row that the list
// marks (R811, point 9): while it runs, the list marks the group row, and the
// run is the group row's, as for the first check.
@MainActor
@Test func aSecondCheckOfTheHeldMainEntryRunsUnderTheGroupRow() async throws {
    let list = walkList(urgent: [], high: ["h1", "h2"]) + [try walkDocker()]
    let walk = try PanelWalk(list)
    #expect(walk.model.selected[.urgent] == "docker")
    let group = try #require(walk.presenter.dockerGroup("docker"))
    let first = walk.plan(.output(try walkOutput(list, minute: 44)))
    let firstPress = await walk.key(.checkAgain)
    await walk.end(first, firstPress)
    #expect(walk.checks.held?.snapshot.id == group.main.id)
    let second = walk.plan(.output(try walkOutput(list, minute: 46)))
    let press = await walk.key(.checkAgain)
    await walk.applied(second)
    walk.settle()
    #expect(walk.marked == "docker")
    await walk.end(second, press)
    #expect(walk.marked == "docker")
}

// MARK: The click on a notification (Task 9, M15)

// A click on a notification is a step of the person, so it ends a held
// result, as a click on the tab bar does (R810): the clicked update shows,
// and the held result does not draw over it.
@MainActor
@Test func aClickWhileAHeldResultShowsEndsTheHold() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 44)))
    let press = try await walk.pressCheck()
    await walk.end(check, press)
    #expect(walk.checks.held != nil)
    walk.notify("a")
    walk.settle()
    #expect(walk.checks.held == nil)
    #expect(walk.marked == "a")
    #expect(walk.pane == "a")
    #expect(walk.stable)
}

// While a check that took its update off the list keeps the pane and the
// tab, a click on an update of another tab moves the panel there: the click
// chooses the tab, so the end of the check moves no tab, and its result is
// not held. The gone result of the checked update waits in its own tab.
@MainActor
@Test func aClickWhileACheckKeepsThePaneShowsTheClickedUpdate() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "c checking")
    walk.notify("h2")
    walk.settle()
    #expect(walk.tab == .high)
    #expect(walk.pane == "h2")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.checks.held == nil)
    #expect(walk.tab == .high)
    #expect(walk.pane == "h2")
    walk.showTab(.urgent)
    #expect(walk.pane == "gone c fixed next")
}

// A click on the update whose check runs and took it off the list keeps
// "Checking…" until the check ends (R810, point 4); then its gone result
// shows, because the click ended the hold, as a click on the tab bar does.
@MainActor
@Test(arguments: [true, false])
func aClickOnTheUpdateOfARunningCheckKeepsItUntilTheEnd(settleFirst: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    if settleFirst { walk.settle() }
    walk.notify("c")
    walk.settle()
    #expect(walk.pane == "c checking", "settle first \(settleFirst)")
    #expect(walk.marked == nil, "settle first \(settleFirst)")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.tab == .urgent, "settle first \(settleFirst)")
    #expect(walk.pane == "gone c fixed next", "settle first \(settleFirst)")
    walk.next()
    #expect(walk.pane == "d", "settle first \(settleFirst)")
}

// A click on an update that is gone while a check keeps the pane of another
// update in that tab shows the gone result that the person asked for: the
// click ends the keep, as a click on a row does.
@MainActor
@Test func aClickOnAGoneUpdateWhileACheckKeepsThePaneShowsTheGoneResult() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "c checking")
    walk.notify("x")
    walk.settle()
    #expect(walk.pane == "gone x noProof next")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "gone x noProof next")
}

// A click on a gone update in a tab that already shows the gone result of
// another row keeps the place of that row: no row is selected then, and
// "Next" goes back to where the person was, not to the first row.
@MainActor
@Test func nextAfterAClickOnAGoneUpdateGoesToThePlaceOfTheEarlierGoneResult() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.scan(try fixedC())
    walk.settle()
    #expect(walk.pane == "gone c fixed next")
    walk.notify("x")
    walk.settle()
    #expect(walk.pane == "gone x noProof next")
    walk.next()
    #expect(walk.marked == "d")
}

// A click closes the search and leaves the Ignored list at once (R813), and
// the clicked update shows in its tab.
@MainActor
@Test(arguments: ["search", "ignored list"])
func aClickLeavesTheSearchAndTheIgnoredList(shown: String) async throws {
    let walk = try PanelWalk(walkList())
    if shown == "search" {
        await walk.key(.search).value
        walk.type("h")
        #expect(walk.pane == "h1")
    } else {
        walk.model.showIgnored()
    }
    walk.notify("c")
    walk.settle()
    #expect(walk.model.search == nil, "\(shown)")
    #expect(walk.model.mode == .updates, "\(shown)")
    #expect(walk.tab == .urgent, "\(shown)")
    #expect(walk.pane == "c", "\(shown)")
}

// A click that comes before the screen shows the results of a scan (a click
// that launched Flare, an engine that needs an update) waits: "not listed"
// would be a guess. The first output with rows resolves it.
@MainActor
@Test func aClickWaitsForAnOutputWithRows() async throws {
    let walk = try PanelWalk(walkList())
    walk.presenter.apply(.needsUpdate(schema: 9), now: walkStart.addingTimeInterval(600))
    walk.notify("h2")
    walk.settle()
    #expect(walk.model.clicked == "h2")
    walk.scan(try walkOutput(walkList(), minute: 50))
    walk.settle()
    #expect(walk.model.clicked == nil)
    #expect(walk.tab == .high)
    #expect(walk.pane == "h2")
}

// A click that waits for the results of a scan resolves as soon as the
// screen shows them, also when no row changes: an all clear output after an
// engine that needed an update changes the state and no row. The panel's
// own triggers resolve it, so the click never acts much later, at an open
// or at a scan that changes the rows.
@MainActor
@Test func aClickThatWaitsResolvesWhenAnAllClearOutputComes() async throws {
    let walk = try PanelWalk(walkList())
    walk.presenter.apply(.needsUpdate(schema: 9), now: walkStart.addingTimeInterval(600))
    #expect(panelOutputRows(walk.presenter).values.allSatisfy { $0.isEmpty })
    let host = await HostedPanel(
        PanelView(presenter: walk.presenter, model: walk.model, now: walkStart, scanNow: {}, checks: walk.checks))
    walk.notify("h2")
    await host.turns()
    #expect(walk.model.clicked == "h2")
    walk.scan(try walkOutput([], minute: 50))
    #expect(walk.presenter.screen.state == .allClear)
    await host.turns()
    await eventually("the click resolves") { walk.model.clicked == nil }
    // The output after the update of the engine is a first output, which
    // keeps no update of the outputs before it, so the app has no tab for
    // h2: its gone result shows in the shown tab, the first one.
    #expect(walk.tab == .urgent)
    #expect(walk.marked == nil)
    #expect(walk.pane == "gone h2 noProof next")
}

// A click on an update that the output lists only after the next scan shows
// its gone result first; the scan that lists it in that tab selects it, as
// the person's choice (R799, a gone thing that its tab lists again).
@MainActor
@Test func aClickOnAnUpdateThatTheNextScanListsSelectsItThen() async throws {
    let walk = try PanelWalk(walkList())
    walk.notify("n")
    walk.settle()
    #expect(walk.pane == "gone n noProof next")
    #expect(walk.marked == nil)
    walk.scan(try walkOutput(walkList(urgent: ["a", "n", "b", "c", "d"]), minute: 50))
    walk.settle()
    #expect(walk.marked == "n")
    #expect(walk.pane == "n")
}

// Two clicks before the first resolves: the last one wins, also when it
// names a tab and no update.
@MainActor
@Test func theLastOfTwoClicksWins() async throws {
    let walk = try PanelWalk(walkList())
    walk.notify("c")
    walk.notify("h1")
    walk.settle()
    #expect(walk.tab == .high)
    #expect(walk.pane == "h1")
    walk.showTab(.urgent)
    walk.notify("h2")
    walk.model.show(tab: .urgent)
    walk.settle()
    #expect(walk.model.clicked == nil)
    #expect(walk.tab == .urgent)
}

// A click on an update that the person ignored, before a scan applied the
// mark, shows the Ignored list, where its row has "Show again": its gone
// result would say that Flare has no proof of a fix.
@MainActor
@Test func aClickOnAnUpdateThatWaitsForItsIgnoreShowsTheIgnoredList() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    try await walk.pressIgnore()
    walk.notify("c")
    walk.settle()
    #expect(walk.model.mode == .ignored)
}

// MARK: The click on a notification of a Docker entry (M15, R811)

// A click on an entry selects the group row, also over another row, and
// opens that entry; the list marks the group row (R810, point 10).
@MainActor
@Test func aClickOnADockerEntryOpensItInTheGroup() async throws {
    let walk = try PanelWalk(walkList() + [try walkDocker()], select: "a")
    walk.notify("docker|unused")
    walk.settle()
    #expect(walk.marked == "docker")
    #expect(walk.model.dockerState(of: "docker").open == .entry("docker|unused"))
    #expect(walk.pane == "docker")
}

// A click on the main entry while its held result shows (the "Check again"
// of the bar shows the main entry as its own update, R811 point 9) ends the
// hold and shows the group with that entry open.
@MainActor
@Test func aClickOnTheHeldMainEntryShowsItInTheGroup() async throws {
    let walk = try PanelWalk(walkList() + [try walkDocker()], select: "docker")
    let group = try #require(walk.presenter.dockerGroup("docker"))
    let check = walk.plan(.output(try walkOutput(walkList() + [try walkDocker()], minute: 44)))
    let press = await walk.key(.checkAgain)
    await walk.end(check, press)
    #expect(walk.checks.held?.snapshot.id == group.main.id)
    walk.notify(group.main.id)
    walk.settle()
    #expect(walk.checks.held == nil)
    #expect(walk.marked == "docker")
    #expect(walk.pane == "docker")
    #expect(walk.model.dockerState(of: "docker").open == .entry(group.main.id))
}

// A click on an entry that the person ignored, before a scan applied the
// mark, shows the Ignored list, as for any update; the group stays selected.
@MainActor
@Test func aClickOnAnIgnoredDockerEntryShowsTheIgnoredList() async throws {
    let walk = try PanelWalk(walkList() + [try walkDocker()], select: "docker")
    let entry = try #require(walk.presenter.thing("docker|unused"))
    await walk.pressEntryIgnore(entry)
    walk.notify(entry.id)
    walk.settle()
    #expect(walk.model.mode == .ignored)
    #expect(walk.model.selected[.urgent] == "docker")
}

/// withoutEntry gives the Docker group of the fixture with no entry `id` in
/// any of its sections, as after a scan that no longer finds it.
private func withoutEntry(_ id: Thing.ID) throws -> [String: Any] {
    func drop(_ value: Any) -> Any {
        if let list = value as? [Any] {
            return list.filter { ($0 as? [String: Any])?["id"] as? String != id }.map(drop)
        }
        if let object = value as? [String: Any] {
            return object.mapValues(drop)
        }
        return value
    }
    var group = try walkDocker()
    group["docker"] = drop(group["docker"] as Any)
    return group
}

/// putAside is the day after the walks, the end of a mark "until tomorrow".
private let putAside = "2026-11-29T09:00:00Z"

/// withEntryPutAside gives the Docker group of the fixture with the entry
/// `id` put aside until tomorrow, so the group lists it and does not show
/// it.
private func withEntryPutAside(_ id: Thing.ID) throws -> [String: Any] {
    func mark(_ value: Any) -> Any {
        if let list = value as? [Any] { return list.map(mark) }
        if var object = value as? [String: Any] {
            object = object.mapValues(mark)
            if object["id"] as? String == id { object["tomorrow_until"] = putAside }
            return object
        }
        return value
    }
    var group = try walkDocker()
    group["docker"] = mark(group["docker"] as Any)
    return group
}

// A click on an update that a scan dropped while another tab shows: its gone
// result shows in the tab of the update as the app last saw it, not in the
// shown tab.
@MainActor
@Test func aClickOnAGoneUpdateShowsItsResultInItsOwnTab() async throws {
    let walk = try PanelWalk(walkList())
    walk.scan(try walkOutput(walkList(high: ["h1"]), minute: 44))
    walk.settle()
    #expect(walk.tab == .urgent)
    walk.notify("h2")
    walk.settle()
    #expect(walk.tab == .high)
    #expect(walk.marked == nil)
    #expect(walk.pane == "gone h2 noProof next")
}

// A click on an update that is put aside until tomorrow (the output lists it,
// no tab shows it) shows its tab and selects nothing new: it did not leave,
// so no gone result shows, and the panel never shows an update that was put
// aside.
@MainActor
@Test func aClickOnAnUpdatePutAsideShowsOnlyItsTab() async throws {
    var list = walkList()
    let at = try #require(list.firstIndex { $0["id"] as? String == "h2" })
    list[at]["tomorrow_until"] = putAside
    let walk = try PanelWalk(list)
    walk.notify("h2")
    walk.settle()
    #expect(walk.tab == .high)
    #expect(walk.marked == "h1")
    #expect(walk.pane == "h1")
}

// A click on an entry that is put aside until tomorrow selects the group,
// which opens on its main entry: the pane never claims to show an entry that
// it does not draw.
@MainActor
@Test func aClickOnADockerEntryPutAsideShowsTheGroupOnItsMainEntry() async throws {
    let walk = try PanelWalk(walkList() + [try withEntryPutAside("docker|unused")], select: "a")
    #expect(walk.presenter.dockerGroup("docker")?.entries.contains { $0.id == "docker|unused" } == false)
    walk.notify("docker|unused")
    walk.settle()
    #expect(walk.marked == "docker")
    #expect(walk.model.dockerState(of: "docker").open == .main)
}

// Only a click on a notification asks the pane to scroll to an entry: the
// person's own toggle scrolls by itself after the entry opens, and a second
// scroll could make the pane jump. A request that the pane did not take yet
// goes when the person opens another entry or selects another row.
@MainActor
@Test func onlyAClickOnAnEntryAsksThePaneToScroll() async throws {
    let walk = try PanelWalk(walkList() + [try walkDocker()], select: "docker")
    let other = DockerViewState(open: .entry("docker|compose|db:1"))
    pressDockerState(other, row: "docker", model: walk.model)
    #expect(walk.model.reveal == nil)
    walk.notify("docker|unused")
    walk.settle()
    #expect(walk.model.reveal == PanelModel.DockerReveal(row: "docker", open: .entry("docker|unused")))
    pressDockerState(other, row: "docker", model: walk.model)
    #expect(walk.model.reveal == nil)
    walk.notify("docker|unused")
    walk.settle()
    walk.click("a")
    #expect(walk.model.reveal == nil)
}

// The same click while the group row is selected already, with another
// entry open: the pane opens on the main entry, and the entry that was open
// closes, as the doc of the click says.
@MainActor
@Test func aClickOnADockerEntryPutAsideOpensTheMainEntryOfTheShownGroup() async throws {
    let walk = try PanelWalk(walkList() + [try withEntryPutAside("docker|unused")], select: "docker")
    let group = try #require(walk.presenter.dockerGroup("docker"))
    #expect(group.main.id != "docker|compose|db:1")
    pressDockerState(DockerViewState(open: .entry("docker|compose|db:1")), row: "docker", model: walk.model)
    walk.notify("docker|unused")
    walk.settle()
    #expect(walk.marked == "docker")
    #expect(walk.model.dockerState(of: "docker").open == .main)
}

// A click on an entry of a group that is put aside until tomorrow (the output
// lists the group, no tab shows it) shows only the tab of the group: the
// group did not leave, so a gone result ("Fixed" or "no proof") would be
// false.
@MainActor
@Test func aClickOnAnEntryOfAGroupPutAsideShowsOnlyItsTab() async throws {
    var group = try walkDocker()
    group["tomorrow_until"] = putAside
    let walk = try PanelWalk(walkList() + [group], select: "a")
    let when = try #require(walk.presenter.thing("docker")).when
    walk.notify("docker|unused")
    walk.settle()
    #expect(walk.tab == UrgencyTab.of(when: when))
    #expect(walk.marked != "docker")
    #expect(!walk.pane.hasPrefix("gone"))
}

// A click on an entry of a group whose every entry is put aside shows the
// group pane "No Docker entry is left to show" in the tab of the group: the
// group itself is not put aside, and its pane says why nothing shows.
@MainActor
@Test func aClickOnAnEntryOfAGroupWithNoEntryLeftShowsThatNoneIsLeft() async throws {
    var group = try walkDocker()
    func mark(_ value: Any) -> Any {
        if let list = value as? [Any] { return list.map(mark) }
        if var object = value as? [String: Any] {
            object = object.mapValues(mark)
            if object["kind"] as? String == "docker_entry" { object["tomorrow_until"] = putAside }
            return object
        }
        return value
    }
    group["docker"] = mark(group["docker"] as Any)
    let walk = try PanelWalk(walkList() + [group], select: "a")
    #expect(walk.presenter.noDockerEntryLeft("docker"))
    let when = try #require(walk.presenter.thing("docker")).when
    walk.notify("docker|unused")
    walk.settle()
    #expect(walk.tab == UrgencyTab.of(when: when))
    #expect(walk.pane.hasPrefix("none left"))
}

// A click on an entry that left the group shows the gone result of the
// entry, with no row, in the tab of the entry as it was shown; "Next" goes
// to the row at the place of the row that the tab selected.
@MainActor
@Test func aClickOnADockerEntryThatLeftShowsItsGoneResult() async throws {
    let walk = try PanelWalk(walkList() + [try walkDocker()], select: "docker")
    walk.scan(try walkOutput(walkList() + [try withoutEntry("docker|unused")], minute: 44))
    walk.settle()
    #expect(walk.presenter.dockerGroup("docker")?.entries.contains { $0.id == "docker|unused" } == false)
    walk.notify("docker|unused")
    walk.settle()
    #expect(walk.marked == nil)
    #expect(walk.pane.hasPrefix("gone docker|unused "))
    walk.next()
    #expect(walk.marked == "docker")
}

// MARK: The status view (plan Task 11)

extension PanelWalk {
    /// statusShows says that the pane shows the status view.
    var statusShows: Bool { sight.statusShows }

    /// statusLine is a click on the status line, the toggle of the view.
    func statusLine() {
        pressStatusLine(model: model)
    }

    /// statusItem is "Flare status" of the more menu of the header.
    func statusItem() {
        pressStatusItem(model: model)
    }

    /// learnMore is "Learn more" of a message at `part`.
    func learnMore(_ part: HealthPart) {
        pressLearnMore(part, model: model, presenter: presenter)
    }

    /// statusRow is a click on a row of the status view that opens.
    func statusRow(_ row: HealthRow) {
        pressStatusRow(row, model: model, presenter: presenter)
    }

    /// shownRows are the rows of the status view that show open.
    var shownRows: Set<HealthRow> {
        guard let state = model.status else { return [] }
        return statusShownRows(
            state, page: healthPage(presenter.output), scanFailed: presenter.screen.scanFailed)
    }

    /// copyDetails is "Copy the technical details" of the bar of the status
    /// view, as `ActionBar` runs it; it gives the text that went to the
    /// clipboard, and counts the "Copied" in `endPresses`.
    func copyDetails() -> String? {
        var copied: String?
        pressBar(
            .copyDetails, pane: sight.pane, model: model, checks: checks, ignore: ignore, presenter: presenter,
            now: walkStart, effect: { self.endPresses += 1 }, copy: { copied = $0 }, notice: notice)
        return copied
    }

    /// searchButton is a click on the search button of the header.
    func searchButton() {
        pressSearchButton(sight: sight, model: model)
    }

    /// leave is the leave of the panel, with no new open.
    func leave() {
        leavePanel(model: model, checks: checks)
    }

    /// choices are the selection and the gone result of each tab, which no
    /// open and no close of the status view may change.
    var choices: String {
        "\(model.selected.sorted { $0.key.rawValue < $1.key.rawValue }) \(model.gone.mapValues(\.id).sorted { $0.key.rawValue < $1.key.rawValue }) \(tab)"
    }
}

// Each way to open the status view (plan Task 11): the click on the status
// line, "Flare status" of the more menu, "Learn more" of a message at its
// part (whose row opens), and a click on "Flare cannot see" (`openHealth`),
// which also drops a click and a tab request that wait and shows the updates
// in the list. None of them changes the selection of a tab or the tab, and
// the list marks no row while it shows.
@MainActor
@Test(arguments: ["the status line", "Flare status", "Learn more", "Flare cannot see"])
func eachWayOpensTheStatusView(way: String) throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.presenter.apply(.output(try healthProblemsOutput()), now: walkStart)
    walk.settle()
    walk.showTab(.urgent)
    let before = walk.choices
    switch way {
    case "the status line":
        walk.statusLine()
        #expect(walk.shownRows.isEmpty)
    case "Flare status":
        walk.statusItem()
        #expect(walk.shownRows.isEmpty)
    case "Learn more":
        walk.learnMore(.notChecked(reason: "folder_not_found"))
        #expect(walk.shownRows == [.notChecked("folder_not_found")])
    default:
        walk.model.showIgnored()
        walk.model.show(tab: .high)
        walk.model.show(thing: "h1")
        walk.model.openHealth()
        #expect(walk.model.mode == .updates)
        #expect(walk.model.requestedTab == nil && walk.model.clicked == nil)
    }
    #expect(walk.statusShows)
    #expect(walk.pane == "status")
    #expect(walk.marked == nil)
    walk.settle()
    #expect(walk.statusShows)
    #expect(walk.choices == before)
}

// "Flare status" of the more menu opens the status view at its top, also
// while the view shows a part that "Learn more" asked for, and a second
// press leaves the view open: the item says where it goes, so it is no
// toggle, as the status line is. It closes the search, as every open of the
// view does.
@MainActor
@Test func flareStatusOpensTheViewAtItsTopAndNeverClosesIt() throws {
    let walk = try PanelWalk(walkList(), select: "c")
    walk.presenter.apply(.output(try healthProblemsOutput()), now: walkStart)
    walk.settle()
    walk.searchButton()
    #expect(walk.model.search != nil)
    walk.statusItem()
    #expect(walk.statusShows && walk.model.search == nil)
    #expect(walk.model.status?.asked == .top)
    walk.learnMore(.notChecked(reason: "folder_not_found"))
    walk.statusItem()
    #expect(walk.model.status?.asked == .top)
    walk.statusItem()
    #expect(walk.statusShows)
}

// Each way to close the status view, and what the pane shows then: Escape
// and the click on the status line give back the pane as it was; a click on
// a row (also the row that the view covered), a tab, an arrow (a step from
// the covered selection, as with no view), the search (`/`, ⌘F, the search
// button) and the leave of the panel each close it and act as with no view.
// A click on a notification of an update or of a tab closes it at the click,
// before a settle: `theStatusViewOpensAndCloses` in `PanelModelTests` holds
// those rows, and `aClickThatResolvesClosesTheStatusView` the settle.
@MainActor
@Test(arguments: [
    "Escape", "the status line", "a click on the covered row", "a click on another row", "a tab", "the key 2",
    "down", "up", "/", "⌘F", "the search button", "the leave",
])
func eachStepClosesTheStatusView(step: String) async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let before = walk.choices
    walk.statusLine()
    #expect(walk.statusShows)
    var pane = "b"
    switch step {
    case "Escape": await walk.key(.escape).value
    case "the status line": walk.statusLine()
    case "a click on the covered row": walk.click("b")
    case "a click on another row":
        walk.click("d")
        pane = "d"
    case "a tab":
        walk.showTab(.high)
        pane = "h1"
    case "the key 2":
        await walk.key(.tab2).value
        pane = "h1"
    case "down":
        await walk.key(.down).value
        pane = "c"
    case "up":
        await walk.key(.up).value
        pane = "a"
    case "/":
        await walk.key(.search).value
        #expect(walk.model.search != nil)
    case "⌘F":
        await walk.key(.find).value
        #expect(walk.model.search != nil)
    case "the search button":
        walk.searchButton()
        #expect(walk.model.search != nil)
    default:
        walk.closeAndOpen()
    }
    #expect(!walk.statusShows, "\(step)")
    #expect(walk.pane == pane, "\(step)")
    if pane == "b" {
        #expect(walk.choices == before, "\(step)")
        #expect(walk.marked == "b", "\(step)")
    }
}

// An arrow at the edge of the list moves no row and still closes the view,
// because the person asks for the list; the row stays.
@MainActor
@Test func anArrowAtTheEdgeClosesTheStatusViewAndKeepsTheRow() async throws {
    let walk = try PanelWalk(walkList(), select: "a")
    walk.statusLine()
    await walk.key(.up).value
    #expect(!walk.statusShows)
    #expect(walk.pane == "a")
}

// The status view is a look over what the pane keeps (R810, R813): over a
// held result, over the update that a running check keeps, and over a gone
// result, an open and a close change nothing, and the pane shows what it
// showed before.
@MainActor
@Test(arguments: ["a held result", "a kept pane", "a gone result"])
func theStatusViewLeavesWhatThePaneKeeps(kept: String) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    switch kept {
    case "a held result":
        await walk.end(check, press)
        walk.settle()
        #expect(walk.pane == "c fixed next")
    case "a kept pane":
        #expect(walk.pane == "c checking")
    default:
        await walk.end(check, press)
        walk.closeAndOpen()
        #expect(walk.pane == "gone c fixed next")
    }
    let pane = walk.pane
    let marked = walk.marked
    let before = walk.choices
    let held = walk.checks.held?.id
    walk.statusLine()
    #expect(walk.pane == "status", "\(kept)")
    walk.settle()
    walk.statusLine()
    #expect(walk.pane == pane, "\(kept)")
    #expect(walk.marked == marked, "\(kept)")
    #expect(walk.choices == before, "\(kept)")
    #expect(walk.checks.held?.id == held, "\(kept)")
    if kept == "a kept pane" {
        await walk.end(check, press)
        walk.settle()
        #expect(walk.pane == "c fixed next")
    }
}

// A check that ends while the status view shows holds its result under the
// view; the view stays, and its close shows the result.
@MainActor
@Test func aCheckThatEndsUnderTheStatusViewShowsItsResultAfterTheClose() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    walk.statusLine()
    await walk.applied(check)
    walk.settle()
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "status")
    await walk.key(.escape).value
    #expect(walk.pane == "c fixed next")
}

// The Ignored list in the list column: the status view opens over the pane
// and the list stays; a change of the list (back to the updates, and to the
// Ignored list again) keeps the view, because the pane does not change; and
// Escape closes the view first, then the Ignored list, then nothing (the
// panel closes).
@MainActor
@Test func escapeClosesTheStatusViewThenTheIgnoredList() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    walk.model.showIgnored()
    walk.statusLine()
    #expect(walk.sight.list == .ignored && walk.statusShows)
    walk.model.showUpdates()
    walk.model.showIgnored()
    #expect(walk.statusShows)
    await walk.key(.escape).value
    #expect(!walk.statusShows && walk.model.mode == .ignored)
    await walk.key(.escape).value
    #expect(walk.model.mode == .updates)
    #expect(!PanelCommand.escape.isEnabled(walk.keys))
    #expect(walk.pane == "b")
}

// The search and the status view never show together: the view closes the
// search with no commit of its preview, and the search closes the view.
@MainActor
@Test func theSearchAndTheStatusViewCloseEachOther() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    await walk.key(.find).value
    walk.type("Example d")
    #expect(walk.marked == "d")
    walk.statusLine()
    #expect(walk.model.search == nil && walk.statusShows)
    await walk.key(.escape).value
    #expect(walk.pane == "b")
    walk.statusLine()
    await walk.key(.search).value
    #expect(!walk.statusShows && walk.model.search != nil)
    #expect(walk.pane == "b")
}

// A click on "Flare cannot see" while the panel is closed keeps the status
// view until the open, which shows it; the leave closes it, so the open
// after that shows the updates.
@MainActor
@Test func flareCannotSeeWhileThePanelIsClosedShowsTheViewAtTheOpen() throws {
    let walk = try PanelWalk(walkList(), select: "b")
    walk.statusLine()
    walk.leave()
    #expect(!walk.statusShows)
    walk.model.openHealth()
    walk.settle()
    #expect(walk.statusShows)
    walk.closeAndOpen()
    #expect(!walk.statusShows)
    #expect(walk.pane == "b")
}

// The keys while the status view shows (M22): Return presses "Scan Now"
// when the view offers it (a failed scan) and nothing when it does not;
// ⌘I and ⌘K are off; ⌘R scans as always. Nothing of it closes the view.
@MainActor
@Test(arguments: [true, false])
func theKeysOfTheStatusView(offered: Bool) async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    if offered {
        walk.presenter.apply(.failed("The scan stopped."), now: walkStart)
    }
    walk.statusLine()
    #expect(PanelCommand.mainButton.isEnabled(walk.keys) == offered)
    #expect(!PanelCommand.ignore.isEnabled(walk.keys))
    #expect(!PanelCommand.checkAgain.isEnabled(walk.keys))
    #expect(PanelCommand.scanNow.isEnabled(walk.keys))
    await walk.key(.mainButton).value
    #expect(walk.endPresses == (offered ? 1 : 0))
    await walk.key(.ignore).value
    await walk.key(.checkAgain).value
    #expect(walk.marks.calls == 0 && walk.checker.plans.isEmpty)
    #expect(walk.statusShows)
    // While a scan runs, "Scanning…" takes no press.
    walk.presenter.scanStarted()
    #expect(!PanelCommand.mainButton.isEnabled(walk.keys))
    // A press from a bar drawn before the scan started starts no second scan.
    var scans = 0
    pressScanNow(presenter: walk.presenter) { scans += 1 }
    #expect(scans == 0)
}

// A row of the status view opens in place and closes again, also a row that
// "Learn more" opened; "Copy the technical details" gives the text of the
// moment with its raw lines and keeps the view.
@MainActor
@Test func aRowOpensInPlaceAndTheDetailsCopy() throws {
    let walk = try PanelWalk(walkList(), select: "b")
    walk.presenter.apply(.output(try healthProblemsOutput()), now: walkStart)
    walk.settle()
    walk.learnMore(.failedAreas)
    #expect(walk.shownRows == [.problem("partFailed")])
    walk.statusRow(.problem("partFailed"))
    #expect(walk.shownRows.isEmpty)
    walk.statusRow(.problem("errors"))
    walk.statusRow(.notChecked("not_in_mapping"))
    #expect(walk.shownRows == [.problem("errors"), .notChecked("not_in_mapping")])
    // The pane says that it brought the asked part into sight; the open rows
    // stay, and a second ask opens its row too.
    statusRevealed(model: walk.model, presenter: walk.presenter)
    walk.learnMore(.notChecked(reason: "folder_not_found"))
    #expect(walk.shownRows.count == 3)
    // Once the pane brought the second ask into sight, the ask is taken in
    // and its row stays open, so the same ask later scrolls again.
    statusRevealed(model: walk.model, presenter: walk.presenter)
    #expect(walk.model.status?.asked == nil)
    #expect(walk.shownRows.count == 3)
    let text = try #require(walk.copyDetails())
    #expect(text.contains("docker: image \"web:latest\": manifest unknown"))
    #expect(walk.endPresses == 1)
    #expect(walk.statusShows)
}

// R816 with the status view: the view is no step of the person, so after an
// open, a copy of the details and a close, a new first row still takes the
// selection that the model chose at the open.
@MainActor
@Test func theStatusViewMakesNoRowThePersonsChoice() throws {
    let walk = try PanelWalk(walkList())
    #expect(walk.marked == "a")
    walk.statusLine()
    _ = walk.copyDetails()
    walk.statusLine()
    walk.scan(try walkOutput(walkList(urgent: ["n", "a", "b", "c", "d"]), minute: 44))
    walk.settle()
    #expect(walk.marked == "n")
}

// A press of the action bar that comes with the pane of an update while the
// status view shows does nothing (plan Task 11): the press read the pane
// before the view opened, in the same turn, and the person does not see that
// bar. So no Ignore, no check, no "Next" and no end button acts on the
// covered update, and the view stays.
@MainActor
@Test(arguments: [PanelBarPress.ignore, .checkAgain, .end, .next])
func aPressOfACoveredBarDoesNothing(press: PanelBarPress) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    if press == .next {
        // "Next" shows on a gone result.
        let check = walk.plan(.output(try fixedC()))
        let pressed = try await walk.pressCheck()
        await walk.end(check, pressed)
        walk.closeAndOpen()
        #expect(walk.pane == "gone c fixed next")
    }
    // A check that the press could start has an answer, so a wrong press
    // runs and does not stop the test.
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 50)))
    let pane = walk.sight.pane
    let before = walk.choices
    walk.statusLine()
    let task = pressBar(
        press, pane: pane, model: walk.model, checks: walk.checks, ignore: walk.ignore, presenter: walk.presenter,
        now: walkStart, effect: { walk.endPresses += 1 })
    #expect(task == nil, "\(press)")
    #expect(!check.started, "\(press)")
    #expect(walk.endPresses == 0, "\(press)")
    #expect(walk.choices == before, "\(press)")
    #expect(walk.statusShows, "\(press)")
}

// A click on a notification that the next settle resolves closes the status
// view for every target (plan Task 11): the person can open the view between
// the click and that settle, and the clicked update must then show. A listed
// update, a gone update and an update whose Ignore waits (the Ignored list).
@MainActor
@Test(arguments: ["a listed update", "a gone update", "an update whose Ignore waits"])
func aClickThatResolvesClosesTheStatusView(target: String) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    switch target {
    case "a listed update": walk.notify("h2")
    case "a gone update": walk.notify("x")
    default:
        try await walk.pressIgnore()
        walk.notify("c")
    }
    walk.statusLine()
    #expect(walk.statusShows, "\(target)")
    walk.settle()
    #expect(!walk.statusShows, "\(target)")
    if target == "an update whose Ignore waits" {
        #expect(walk.model.mode == .ignored)
    }
}

// ⌘Z under the status view (M22): the note of an Ignore sits under every
// state of the pane, so its Undo acts while the view shows, and the view
// stays; its close shows the update again, as the person's choice.
@MainActor
@Test func theUndoOfANoteActsUnderTheStatusView() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    try await walk.pressIgnore()
    #expect(!walk.rows(.urgent).contains("b"))
    walk.statusLine()
    #expect(PanelCommand.undo.isEnabled(walk.keys))
    await walk.key(.undo).value
    #expect(walk.rows(.urgent).contains("b"))
    #expect(walk.statusShows)
    walk.statusLine()
    #expect(walk.pane == "b")
}

// MARK: "Learn more" and "Scan Now" under the view

extension PanelWalk {
    /// zone is the status zone as the root gives it its inputs, with no
    /// notifications line and no Docker.app, so Docker off has "Learn more":
    /// the message of `bottomMessage`, else the lamp, or nil for no line.
    func zone() -> StatusLine? {
        StatusInputs(
            screen: presenter.screen, mode: model.mode, notice: false, canLaunchDocker: false,
            canOpenChrome: false, output: presenter.output, now: walkStart
        ).line(notifications: nil, dockerStarting: false, chromeChecking: false, reduceMotion: false)
    }

    /// learnMorePart is the part of "Learn more" of the message that the
    /// zone shows now, or nil when the zone has no "Learn more".
    var learnMorePart: HealthPart? {
        guard case .message(let message) = zone(), case .learnMore(let part)? = statusAction(message) else {
            return nil
        }
        return part
    }

    /// scanNowInView is "Scan Now" of the bar of the status view, as the
    /// bar runs it (`pressBar`), with the start of the scan as its effect.
    func scanNowInView() {
        pressBar(
            .scanNow, pane: sight.pane, model: model, checks: checks, ignore: ignore, presenter: presenter,
            now: walkStart, effect: { self.presenter.scanStarted() })
    }
}

/// walkHealthOutput is the list of most walks on a feed published at `feed`,
/// with three apps that the mapping does not know, and Docker not running
/// when `dockerOff`.
private func walkHealthOutput(feed: String, dockerOff: Bool = false, minute: Int = 41) throws -> ScanOutput {
    var notChecked: [[String: String]] = (1...3).map {
        ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
         "location": "/Applications/Tool \($0).app", "reason": "not_in_mapping"]
    }
    if dockerOff {
        notChecked.append(
            ["kind": "docker", "name": "docker", "version": "", "location": "", "reason": Presenter.dockerNotRunning])
    }
    return try walkOutput(
        walkList(), minute: minute,
        extra: [
            "feed_generated": feed, "not_checked": notChecked,
            "texts": ["not_in_mapping": "Flare does not know which vulnerability reports apply to this item."],
        ])
}

// "Learn more" of a part with no row (old data, at the top of the view)
// after an ask that put the view at a row far down: Docker was not running,
// its "Learn more" opens the view at the Docker row and the pane takes the
// ask in, and a click on a row of the view opens it in place, which does not
// move the view. Old data then outranks Docker, and its "Learn more" keeps
// the view and asks for the top, because the top is not in sight; once the
// pane has brought the top into sight, the next "Learn more" closes the view.
@MainActor
@Test func learnMoreOfTheTopAfterAnAskForARowFarDownBringsTheTopFirst() throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let before = walk.choices
    walk.presenter.apply(
        .output(try walkHealthOutput(feed: "2026-11-28T08:00:00Z", dockerOff: true)), now: walkStart)
    walk.settle()
    let docker = try #require(walk.learnMorePart, "Docker off with no Docker.app has Learn more")
    #expect(docker == .notChecked(reason: Presenter.dockerNotRunning))
    walk.learnMore(docker)
    #expect(walk.statusShows)
    statusRevealed(model: walk.model, presenter: walk.presenter)
    walk.statusRow(.notChecked("not_in_mapping"))
    // The data becomes old, and its message outranks Docker.
    walk.scan(try walkHealthOutput(feed: "2026-11-20T00:00:00Z", dockerOff: true, minute: 42))
    walk.settle()
    let old = try #require(walk.learnMorePart, "old data has Learn more")
    #expect(old == .top)
    walk.learnMore(old)
    #expect(walk.statusShows)
    #expect(walk.model.status?.asked == .top)
    statusRevealed(model: walk.model, presenter: walk.presenter)
    walk.learnMore(old)
    #expect(!walk.statusShows)
    #expect(walk.pane == "b")
    #expect(walk.choices == before)
}

// "Learn more" opens the view at its part; the message goes while the view
// shows (the data becomes fresh) and the view stays with the row that the
// person opened; a new message with "Learn more" comes (Docker was not
// running), and its "Learn more" opens its own row and keeps the rows that
// the person opened. A second press of it, while its row shows, closes the
// view, as the prototype's toggle; the selection never changes.
@MainActor
@Test func learnMoreOfANewMessageOpensItsPartAndKeepsTheOpenRows() throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let before = walk.choices
    walk.presenter.apply(.output(try walkHealthOutput(feed: "2026-11-20T00:00:00Z")), now: walkStart)
    walk.settle()
    let old = try #require(walk.learnMorePart, "old data has Learn more")
    walk.learnMore(old)
    #expect(walk.statusShows)
    statusRevealed(model: walk.model, presenter: walk.presenter)
    walk.statusRow(.notChecked("not_in_mapping"))
    let opened = walk.shownRows
    #expect(opened.contains(.notChecked("not_in_mapping")))
    // The data becomes fresh: the message goes, the view and its rows stay.
    walk.scan(try walkHealthOutput(feed: "2026-11-28T08:00:00Z", minute: 42))
    walk.settle()
    #expect(walk.learnMorePart == nil)
    #expect(walk.statusShows)
    #expect(walk.shownRows == opened)
    // Docker was not running: its "Learn more" opens its row, and the rows
    // that the person opened stay open.
    walk.scan(try walkHealthOutput(feed: "2026-11-28T08:00:00Z", dockerOff: true, minute: 43))
    walk.settle()
    let docker = try #require(walk.learnMorePart, "Docker off with no Docker.app has Learn more")
    #expect(docker == .notChecked(reason: Presenter.dockerNotRunning))
    walk.learnMore(docker)
    #expect(walk.statusShows)
    #expect(walk.shownRows == opened.union([.notChecked(Presenter.dockerNotRunning)]))
    statusRevealed(model: walk.model, presenter: walk.presenter)
    walk.learnMore(docker)
    #expect(!walk.statusShows)
    #expect(walk.pane == "b")
    #expect(walk.choices == before)
}

// "Scan Now" under the status view (R816): the scan runs while the view
// shows and ends with a new, more urgent update at the top of the tab. The
// settle of the new rows runs under the view, which stays; after the close,
// a selection that the model chose has moved to the new first row, and a
// row that the person chose stays.
@MainActor
@Test(arguments: [false, true])
func scanNowUnderTheStatusViewKeepsOnlyThePersonsRow(personChose: Bool) throws {
    let walk = try PanelWalk(walkList(), select: personChose ? "b" : nil)
    #expect(walk.marked == (personChose ? "b" : "a"))
    walk.presenter.apply(.failed("The scan stopped."), now: walkStart)
    walk.statusLine()
    #expect(PanelCommand.mainButton.isEnabled(walk.keys), "the bar offers Scan Now")
    walk.scanNowInView()
    #expect(walk.presenter.screen.scanning)
    #expect(walk.statusShows)
    walk.scan(try walkOutput(walkList(urgent: ["n", "a", "b", "c", "d"]), minute: 44))
    walk.settle()
    #expect(!walk.presenter.screen.scanning)
    #expect(walk.statusShows)
    #expect(walk.pane == "status")
    walk.statusLine()
    #expect(!walk.statusShows)
    #expect(walk.marked == (personChose ? "b" : "n"))
}

// With a notice (the engine is missing) the status view opens over the pane
// of the notice and closes back to it; its bar has no "Scan Now", so Return
// is off, and "Copy the technical details" names the notice, the only text
// that says why no scan can run.
@MainActor
@Test func theStatusViewOfANoticeNamesItAndCopiesIt() throws {
    let walk = PanelWalk(ScanOutput?.none)
    walk.notice = noticeWords
    #expect(walk.pane == "notice")
    walk.statusLine()
    #expect(walk.pane == "status")
    #expect(!PanelCommand.mainButton.isEnabled(walk.keys))
    let text = try #require(walk.copyDetails())
    #expect(text.contains(noticeWords))
    #expect(text.contains("Verdict: \(HealthVerdict.attention)"))
    walk.statusLine()
    #expect(walk.pane == "notice")
}

// MARK: Settings in the pane (R838)

extension PanelWalk {
    /// settingsShows says that the pane shows Settings.
    var settingsShows: Bool { sight.settingsShows }

    /// settingsTab is the tab that Settings shows, or nil while it is closed.
    var settingsTab: SettingsTab? { model.settings?.tab }

    /// settingsItem is "Settings…" of the more menu of the header.
    func settingsItem() {
        pressSettingsItem(model: model)
    }

    /// addFolders is "Add folders…" of the no-code row.
    func addFolders() {
        pressAddFolders(model: model)
    }

    /// clickSettingsTab is a click on a tab of the strip of Settings.
    func clickSettingsTab(_ tab: SettingsTab) {
        pressSettingsTab(tab, model: model)
    }

    /// done is "Done" of the bar of Settings, as `ActionBar` runs it.
    func done() {
        pressBar(
            .done, pane: sight.pane, model: model, checks: checks, ignore: ignore, presenter: presenter,
            now: walkStart)
    }
}

// "Settings…" opens Settings over the pane of the selected row, and the list
// marks no row. While it shows, the keys that R838 turns off (point 5) do
// nothing, each pressed as the control that owns it runs it: no row moves,
// no tab changes, the search does not open, no Ignore and no check run, and
// Return does not press "Done". ⌘, does not close it. A step that a view
// would call with the keys off changes nothing either.
@MainActor
@Test func theKeysThatSettingsTurnsOffChangeNothing() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 50)))
    let before = walk.choices
    walk.settingsItem()
    #expect(walk.pane == "settings")
    #expect(walk.settingsTab == .general)
    #expect(walk.marked == nil)
    for command in [PanelCommand.up, .down, .tab1, .tab2, .tab3, .search, .mainButton, .ignore, .checkAgain] {
        await walk.key(command).value
        #expect(walk.settingsShows, "\(command)")
        #expect(walk.choices == before, "\(command)")
        #expect(walk.model.search == nil, "\(command)")
    }
    pressStep(.down, sight: walk.sight, model: walk.model, checks: walk.checks, presenter: walk.presenter)
    await walk.key(.settings).value
    #expect(walk.settingsShows && walk.settingsTab == .general)
    #expect(walk.marks.calls == 0 && !check.started)
    #expect(walk.choices == before)
    #expect(walk.tab == .urgent)
}

// ⌘, opens Settings on the tab that it showed last in this run of the app,
// and "Add folders…" opens Code Folders, also while Settings shows another
// tab. A click on the strip changes the tab and nothing else.
@MainActor
@Test func eachOpenShowsItsTabOfSettings() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let before = walk.choices
    await walk.key(.settings).value
    #expect(walk.settingsTab == .general)
    walk.clickSettingsTab(.agent)
    #expect(walk.settingsTab == .agent)
    walk.addFolders()
    #expect(walk.settingsTab == .folders)
    walk.clickSettingsTab(.sources)
    walk.done()
    #expect(!walk.settingsShows)
    await walk.key(.settings).value
    #expect(walk.settingsTab == .sources)
    #expect(walk.choices == before)
}

// Each way to close Settings, and what the pane shows then (R838, point
// 4): Escape and "Done" give back the pane as it was, with the same row
// marked; a click on a row (also the row that Settings covered) selects that
// row; a click on a tab shows that tab; ⌘F and the search button open the
// search; and the status line and "Flare status" open the status view. The
// leave of the panel does not close it (`theLeaveKeepsSettingsAndClosesTheOtherLooks`).
@MainActor
@Test(arguments: [
    "Escape", "Done", "a click on the covered row", "a click on another row", "a tab", "⌘F", "the search button",
    "the status line", "Flare status",
])
func eachStepClosesSettings(step: String) async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let before = walk.choices
    walk.settingsItem()
    #expect(walk.settingsShows)
    var pane = "b"
    switch step {
    case "Escape": await walk.key(.escape).value
    case "Done": walk.done()
    case "a click on the covered row": walk.click("b")
    case "a click on another row":
        walk.click("d")
        pane = "d"
    case "a tab":
        walk.showTab(.high)
        pane = "h1"
    case "⌘F":
        await walk.key(.find).value
        #expect(walk.model.search != nil)
    case "the search button":
        walk.searchButton()
        #expect(walk.model.search != nil)
    case "the status line":
        walk.statusLine()
        pane = "status"
    case "Flare status":
        walk.statusItem()
        pane = "status"
    default:
        Issue.record("no step \(step)")
    }
    #expect(!walk.settingsShows && walk.model.settings == nil, "\(step)")
    #expect(walk.pane == pane, "\(step)")
    if pane == "b" || pane == "status" {
        #expect(walk.choices == before, "\(step)")
    }
    if pane == "b" {
        #expect(walk.marked == "b", "\(step)")
    }
}

// "Settings…" while the status view shows closes the status view, because
// the pane shows one look at a time (R838, point 2); Escape then closes
// Settings and shows the update, not the status view.
@MainActor
@Test func settingsOverTheStatusViewClosesIt() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let before = walk.choices
    walk.statusLine()
    #expect(walk.statusShows)
    walk.settingsItem()
    #expect(walk.settingsShows && !walk.statusShows && walk.model.status == nil)
    #expect(walk.pane == "settings")
    await walk.key(.escape).value
    #expect(walk.pane == "b")
    #expect(walk.choices == before)
}

// Escape with Settings over the Ignored list closes Settings first and keeps
// the list, then leaves the list, then is off, so the panel closes.
@MainActor
@Test func escapeClosesSettingsThenTheIgnoredList() async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    walk.model.showIgnored()
    walk.settingsItem()
    #expect(walk.sight.list == .ignored && walk.settingsShows)
    await walk.key(.escape).value
    #expect(!walk.settingsShows && walk.model.mode == .ignored)
    await walk.key(.escape).value
    #expect(walk.model.mode == .updates)
    #expect(!PanelCommand.escape.isEnabled(walk.keys))
    #expect(walk.pane == "b")
}

// A click on a notification closes Settings and shows what it names: at
// the click when Settings showed before it, also when Settings stayed over
// the close of the panel (R838, point 4) and the click comes while the panel
// is closed, and at the settle that resolves the click when the person
// opened Settings between the click and that settle, for every target: a
// listed update, a gone update, and an update whose Ignore waits (the
// Ignored list, which changes no pane by itself).
@MainActor
@Test(arguments: [
    "before the click", "before the click, with the panel closed", "a listed update", "a gone update",
    "an update whose Ignore waits",
])
func aClickOnANotificationClosesSettings(target: String) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    var pane: String?
    switch target {
    case "before the click":
        walk.settingsItem()
        walk.notify("h2")
        #expect(!walk.settingsShows)
        pane = "h2"
    case "before the click, with the panel closed":
        walk.addFolders()
        walk.leave()
        #expect(walk.settingsShows && walk.settingsTab == .folders)
        walk.notify("h2")
        // The click closes Settings before the next open settles: that
        // settle shows the tab of the update, which would close it too.
        #expect(!walk.settingsShows && walk.model.settings == nil)
        pane = "h2"
    case "a listed update":
        walk.notify("h2")
        pane = "h2"
    case "a gone update":
        walk.notify("x")
    default:
        try await walk.pressIgnore()
        walk.notify("c")
    }
    if !target.hasPrefix("before the click") {
        walk.settingsItem()
        #expect(walk.settingsShows, "\(target)")
    }
    walk.settle()
    #expect(!walk.settingsShows, "\(target)")
    if let pane { #expect(walk.pane == pane, "\(target)") }
    if target == "an update whose Ignore waits" {
        #expect(walk.model.mode == .ignored)
    }
}

// Settings is a look over what the pane keeps (R810, R838 point 1): over a
// held result, over the update that a running check keeps, and over a gone
// result, an open, a tab change and "Done" change nothing, and the pane
// shows what it showed before.
@MainActor
@Test(arguments: ["a held result", "a kept pane", "a gone result"])
func settingsLeavesWhatThePaneKeeps(kept: String) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let check = walk.plan(.output(try fixedC()))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    switch kept {
    case "a held result":
        await walk.end(check, press)
        walk.settle()
        #expect(walk.pane == "c fixed next")
    case "a kept pane":
        #expect(walk.pane == "c checking")
    default:
        await walk.end(check, press)
        walk.closeAndOpen()
        #expect(walk.pane == "gone c fixed next")
    }
    let pane = walk.pane
    let marked = walk.marked
    let before = walk.choices
    let held = walk.checks.held?.id
    walk.settingsItem()
    #expect(walk.pane == "settings", "\(kept)")
    walk.settle()
    walk.clickSettingsTab(.agent)
    walk.done()
    #expect(walk.pane == pane, "\(kept)")
    #expect(walk.marked == marked, "\(kept)")
    #expect(walk.choices == before, "\(kept)")
    #expect(walk.checks.held?.id == held, "\(kept)")
    if kept == "a kept pane" {
        await walk.end(check, press)
        walk.settle()
        #expect(walk.pane == "c fixed next")
    }
}

// The leave of the panel and the next open, with each look of the pane:
// Settings stays, on its tab, and its keys stay off (R838, point 4: "keep
// the settings up until Done"), while the search and the status view close
// and the pane shows the update again. No look changes a choice.
@MainActor
@Test(arguments: ["Settings", "the search", "the status view"])
func theLeaveKeepsSettingsAndClosesTheOtherLooks(look: String) async throws {
    let walk = try PanelWalk(walkList(), select: "b")
    let before = walk.choices
    switch look {
    case "Settings":
        walk.settingsItem()
        walk.clickSettingsTab(.agent)
    case "the search":
        walk.searchButton()
        #expect(walk.model.search != nil)
    default:
        walk.statusLine()
        #expect(walk.statusShows)
    }
    walk.closeAndOpen()
    #expect(walk.model.search == nil, "\(look)")
    #expect(!walk.statusShows && walk.model.status == nil, "\(look)")
    if look == "Settings" {
        #expect(walk.pane == "settings")
        #expect(walk.settingsShows && walk.settingsTab == .agent)
        #expect(walk.marked == nil)
        for command in [PanelCommand.up, .down, .tab1, .tab2, .tab3, .search, .mainButton, .ignore, .checkAgain] {
            #expect(!command.isEnabled(walk.keys), "\(command)")
        }
        #expect(PanelCommand.escape.isEnabled(walk.keys))
        // The person closes it at last, and the pane shows the update.
        walk.done()
    }
    #expect(!walk.settingsShows, "\(look)")
    #expect(walk.pane == "b", "\(look)")
    #expect(walk.marked == "b", "\(look)")
    #expect(walk.choices == before, "\(look)")
}

// R816 with Settings: Settings is no step of the person, so after an open,
// a tab change and "Done", a new first row still takes the selection that
// the model chose at the open.
@MainActor
@Test func settingsMakesNoRowThePersonsChoice() throws {
    let walk = try PanelWalk(walkList())
    #expect(walk.marked == "a")
    walk.settingsItem()
    walk.clickSettingsTab(.about)
    walk.done()
    walk.scan(try walkOutput(walkList(urgent: ["n", "a", "b", "c", "d"]), minute: 44))
    walk.settle()
    #expect(walk.marked == "n")
}

// A press of the action bar that comes with another pane while Settings
// shows does nothing: the press read the pane before Settings opened, in the
// same turn, and the person does not see that bar. So no Ignore, no check,
// no "Next", no end button and no "Scan Now" of a covered status view acts,
// and Settings stays.
@MainActor
@Test(arguments: [PanelBarPress.ignore, .checkAgain, .end, .next, .scanNow])
func aPressOfABarThatSettingsCoversDoesNothing(press: PanelBarPress) async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    if press == .next {
        // "Next" shows on a gone result.
        let check = walk.plan(.output(try fixedC()))
        let pressed = try await walk.pressCheck()
        await walk.end(check, pressed)
        walk.closeAndOpen()
        #expect(walk.pane == "gone c fixed next")
    }
    if press == .scanNow {
        // The status view offers "Scan Now" after a failed scan.
        walk.presenter.apply(.failed("The scan stopped."), now: walkStart)
        walk.statusLine()
        #expect(walk.pane == "status")
    }
    // A check that the press could start has an answer, so a wrong press
    // runs and does not stop the test.
    let check = walk.plan(.output(try walkOutput(walkList(), minute: 50)))
    let pane = walk.sight.pane
    let before = walk.choices
    walk.settingsItem()
    let task = pressBar(
        press, pane: pane, model: walk.model, checks: walk.checks, ignore: walk.ignore, presenter: walk.presenter,
        now: walkStart, effect: { walk.endPresses += 1 })
    #expect(task == nil, "\(press)")
    #expect(!check.started, "\(press)")
    #expect(walk.endPresses == 0, "\(press)")
    #expect(!walk.presenter.screen.scanning, "\(press)")
    #expect(walk.choices == before, "\(press)")
    #expect(walk.settingsShows, "\(press)")
}
