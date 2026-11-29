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
    /// clicks that row.
    init(_ output: ScanOutput, select: Thing.ID? = nil, marks: WalkMarks = WalkMarks()) {
        checker = WalkChecker(presenter: presenter)
        checks = CheckController(checker: checker)
        self.marks = marks
        ignore = IgnoreController(
            runner: marks, store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { walkStart },
            sleep: { try await ManualSleep().sleep($0) }, scanNow: {})
        presenter.apply(.output(output), now: walkStart)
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

    /// The row that the list marks in the shown tab.
    var marked: Thing.ID? { listMark(tab) }

    func listMark(_ tab: UrgencyTab) -> Thing.ID? {
        panelSelection(
            tab: tab, selected: model.selected[tab], held: checks.held, state: presenter.screen.state, rows: rows(tab),
            kept: presenter.panelKept(in: tab, model: model)?.row)
    }

    /// The pane of the shown tab in short words: "gone " for a gone result,
    /// the ID, the kind of its result block, "checking" while its check
    /// runs and "next" when the bar's main button is "Next"; "none left" for
    /// the Docker group with no entry left; "empty" for an empty tab; the
    /// words of the state for a pane with no update ("all clear", "first
    /// scan", "needs update", "notice"), and "nothing" for none.
    var pane: String {
        switch shown {
        case .update(let thing):
            return describe(thing, kept: false)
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
        }
    }

    /// shown is what the pane of the shown tab shows, as the pane asks it.
    private var shown: PaneShown {
        let tab = tab
        return presenter.paneShown(
            tab: tab, selection: listMark(tab), rows: rows(tab), held: checks.held, model: model)
    }

    /// describe gives the short words of the pane of one update.
    private func describe(_ thing: Thing, kept: Bool) -> String {
        let held = checks.held
        let group = presenter.paneDockerGroup(thing, kept: kept, now: walkStart)
        let check = panelShownCheck(thing: thing, groupMain: group?.main, held: held) { self.checks.state(for: $0) }
        let id = listMark(tab) ?? thing.id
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
        let check = panelShownCheck(thing: thing, groupMain: group?.main, held: checks.held) {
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
    private var paneRow: Thing.ID? { listMark(tab) ?? paneThing?.id }

    // MARK: The presses, as the views call them

    /// settle is the settle of `PanelView` at a change of the rows and at an
    /// open.
    func settle() {
        settlePanel(model, presenter: presenter)
    }

    /// click is a click on a row of the list.
    func click(_ id: Thing.ID) {
        pressRow(id, tab: tab, model: model, checks: checks, presenter: presenter)
    }

    /// showTab is a click on a tab of the tab bar.
    func showTab(_ tab: UrgencyTab) {
        pressTab(tab, model: model, checks: checks, presenter: presenter)
    }

    /// close is a close of the panel and the next open.
    func closeAndOpen() {
        checks.clear()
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

    /// pressCheck(on:in:) is "Check again" on another row, as the keys of a
    /// later task press it with no click.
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

    /// pressIgnore(on:in:) is "Ignore" of another row, as the keys press it.
    func pressIgnore(on id: Thing.ID, in tab: UrgencyTab) async throws {
        let thing = try #require(presenter.thing(id))
        await FlareKit.pressIgnore(thing, tab: tab, model: model, checks: checks, ignore: ignore, presenter: presenter)
    }

    /// next is "Next" of the bar: of a held result, of a gone result, or of
    /// the Docker group with no entry left.
    func next() {
        if case .update = shown {
            pressHeldNext(model: model, checks: checks, presenter: presenter)
        } else {
            model.moveOn(tab: tab)
        }
    }

    /// undo is "Undo" of the note.
    func undo(_ id: Thing.ID) async {
        await pressUndo(id, model: model, checks: checks, ignore: ignore, presenter: presenter)
    }

    /// showAgain is "Show again" of the row `id` in the Ignored list: the
    /// Undo of a pending row.
    func showAgain(_ id: Thing.ID) async throws {
        let row = try #require(
            ignoredRows(output: presenter.output?.ignored ?? [], pending: ignore.entries, tab: nil).first {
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
        pressPane(row: paneRow, model: model)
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
// tab, by the keys of a later task with no click, does not move the held row
// of the first tab to the end of its group.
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
    // A second press while the check runs (the keys of a later task) does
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
    PanePress.claiming(row: "a", model: walk.model)({ ran.on = true })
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
    pressPane(row: "c", model: walk.model) { walk.model.showAllFlaws(of: "c") }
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
