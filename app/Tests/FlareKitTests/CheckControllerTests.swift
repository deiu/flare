import Foundation
import Synchronization
import Testing

@testable import FlareKit

// The controller of "Check again" (check again plan, Task 6; R674). It holds
// what the card says while a check runs and after it, and the card that stays
// when the thing leaves the list. A wrong state here says "Fixed" for a thing
// that Flare did not check, so each state is a test.

private func thingJSON(
    _ id: String, name: String = "Arc", kind: String = "app", flaws: [String] = ["CVE-1", "CVE-2"],
    when: String = "today"
) -> String {
    let list = flaws.map { "{\"id\": \"\($0)\", \"title\": \"t\"}" }.joined(separator: ", ")
    return """
        {"id": "\(id)", "place": "mac", "kind": "\(kind)", "name": "\(name)", "location": "", "when": "\(when)",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"},
         "action": {"type": "update_app", "title": "Update \(name)", "command": "", "steps": null},
         "actions": null, "flaws": \(flaws.count), "critical": 0, "flaw_list": [\(list)],
         "finding_keys": ["k|\(id)"]}
        """
}

private func output(things: [String] = [], done: [String] = [], progress: String = "{}") throws -> ScanOutput {
    try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [\(things.joined(separator: ", "))],
         "done": [\(done.joined(separator: ", "))], "progress": \(progress)}
        """.utf8))
}

private func done(_ id: String, kind: String = "app") -> String {
    """
    {"id": "\(id)", "name": "Arc", "place": "mac", "kind": "\(kind)", "when": "today",
     "done_at": "2026-11-16T09:05:00Z"}
    """
}

private func thing(_ id: String = "app|Arc", name: String = "Arc", kind: String = "app", flaws: [String] = ["CVE-1", "CVE-2"]) throws -> Thing {
    try output(things: [thingJSON(id, name: name, kind: kind, flaws: flaws)]).things[0]
}

private let shownAt = ISO8601DateFormatter().date(from: "2026-11-16T09:00:00Z")!

/// FakeChecker answers each check with the next result, after its gate
/// opens, and counts the calls.
private final class FakeChecker: CheckRequesting, Sendable {
    private let state = Mutex<(results: [ScanResult], areas: [ScanArea])>(([], []))
    let gate: Gate?

    init(_ results: [ScanResult], gate: Gate? = nil) {
        self.gate = gate
        state.withLock { $0.results = results }
    }

    var areas: [ScanArea] { state.withLock { $0.areas } }

    func check(_ area: ScanArea) async -> ScanResult {
        // Only the first call waits, so a second call that the controller
        // wrongly lets through fails the test and does not hang it.
        let first = state.withLock { s in
            s.areas.append(area)
            return s.areas.count == 1
        }
        if first { await gate?.wait() }
        return state.withLock { $0.results.isEmpty ? .failed("none") : $0.results.removeFirst() }
    }
}

/// untilChecking lets the check start on the main actor before the test
/// looks at it, with no sleep: a yield per turn until the state shows.
@MainActor
private func untilChecking(_ controller: CheckController, _ id: Thing.ID) async {
    for _ in 0..<1000 where controller.state(for: id) == nil { await Task.yield() }
}

@MainActor
@Test func aCheckShowsCheckingUntilItsResult() async throws {
    let gate = Gate()
    let arc = try thing()
    let controller = CheckController(
        checker: FakeChecker([.output(try output(things: [thingJSON(arc.id)]))], gate: gate))
    let run = Task { await controller.check(arc, shownAt: shownAt, tab: nil, group: nil, after: { nil }) }
    await untilChecking(controller, arc.id)
    #expect(controller.state(for: arc.id) == .checking(name: "Arc"))
    gate.open()
    await run.value
    #expect(controller.state(for: arc.id) == .done(.notFixed(count: 2), name: "Arc", imagesLeft: nil))
}

@MainActor
@Test func aFixedCardIsHeldUntilNextThing() async throws {
    let arc = try thing()
    let controller = CheckController(checker: FakeChecker([.output(try output(done: [done(arc.id)]))]))
    await controller.check(arc, shownAt: shownAt, tab: .urgent, group: nil, after: { nil })
    #expect(controller.held?.outcome == .fixed)
    #expect(controller.held?.id == arc.id)
    #expect(controller.held?.snapshot.name == "Arc")
    controller.dismissHeld()
    #expect(controller.held == nil)
}

@MainActor
@Test func aPartlyFixedResultIsShownOnTheThingAfterTheCheck() async throws {
    // The thing got a new ID after the check (R474), so the card is held by
    // the new one, which the views look up in the new output.
    let arc = try thing()
    let moved = try output(things: [thingJSON("app|Arc2", flaws: ["CVE-2"]).replacingOccurrences(of: "k|app|Arc2", with: "k|\(arc.id)")])
    let controller = CheckController(checker: FakeChecker([.output(moved)]))
    await controller.check(arc, shownAt: shownAt, tab: .urgent, group: nil, after: { nil })
    #expect(controller.held?.id == "app|Arc2")
    #expect(controller.held?.outcome == .partly(fixed: 1, of: 2, still: ["CVE-2"]))
}

@MainActor
@Test func aResultThatArrivesAfterTheCloseKeepsItsStateButHoldsNoCard() async throws {
    // The popover closed during the check (clear). The result still says what
    // happened to the thing, but a card must not be held for a popover that
    // the person has already left.
    let gate = Gate()
    let arc = try thing()
    let controller = CheckController(checker: FakeChecker([.output(try output(done: [done(arc.id)]))], gate: gate))
    let run = Task { await controller.check(arc, shownAt: shownAt, tab: .urgent, group: nil, after: { nil }) }
    await untilChecking(controller, arc.id)
    controller.clear()
    #expect(controller.state(for: arc.id) == .checking(name: "Arc"))
    gate.open()
    await run.value
    #expect(controller.state(for: arc.id) == .done(.fixed, name: "Arc", imagesLeft: nil))
    #expect(controller.held == nil)
}

/// dockerGroup is a Docker group of `count` entries, web:1 first.
private func dockerGroup(_ count: Int) throws -> ShownDockerGroup {
    let entries = (1...count).map { thingJSON("docker|containers|web:\($0)", name: "web:\($0)", kind: "docker_entry") }
    let json = """
        {"id": "docker", "place": "mac", "kind": "docker", "name": "Docker images", "location": "",
         "when": "today", "reason": {"code": "critical", "label": "Critical"}, "not_sure": false,
         "effort": {"code": "pull", "label": "Pull"}, "action": {"type": "pull", "title": "Pull"},
         "flaws": 1, "critical": 1, "finding_keys": [], "docker": {"containers": [\(entries.joined(separator: ","))]}}
        """
    let group = try output(things: [json]).things[0].docker!
    return try #require(shownDockerGroup(group, hidden: [], now: shownAt))
}

@MainActor
@Test func aGroupCheckFollowsItsMainEntryAndCountsTheEntriesLeft() async throws {
    let before = try dockerGroup(5)
    let after = try dockerGroup(4)
    let checker = FakeChecker([.output(try output(done: [done(before.main.id, kind: "docker_entry")]))])
    let controller = CheckController(checker: checker)
    await controller.check(
        before.main, shownAt: shownAt, tab: .urgent, group: before, after: { after })
    #expect(checker.areas == [.docker])
    #expect(controller.state(for: before.main.id) == .done(.fixed, name: "web:1", imagesLeft: 4))
    // A group check is held like any card check: the card keeps the entry
    // that was checked, with its result, until "Next" (R674).
    #expect(controller.held?.snapshot.id == before.main.id)
    #expect(controller.held?.outcome == .fixed)
}

@MainActor
@Test func aGroupThatIsGoneAfterTheCheckIsHeldWithNoEntriesLeft() async throws {
    let entry = try thing("docker|containers|web:1", name: "web:1", kind: "docker_entry")
    let checker = FakeChecker([.output(try output(done: [done(entry.id, kind: "docker_entry")]))])
    let controller = CheckController(checker: checker)
    await controller.check(
        entry, shownAt: shownAt, tab: .urgent, group: try dockerGroup(1), after: { nil })
    #expect(controller.state(for: entry.id) == .done(.fixed, name: "web:1", imagesLeft: 0))
    #expect(controller.held?.snapshot.id == entry.id)
}

@MainActor
@Test func theNextEntryOfAGroupShowsWithNoResultAfterNextThing() async throws {
    let before = try dockerGroup(5)
    let controller = CheckController(
        checker: FakeChecker([.output(try output(done: [done(before.main.id, kind: "docker_entry")]))]))
    await controller.check(
        before.main, shownAt: shownAt, tab: .urgent, group: before, after: { try? dockerGroup(4) })
    let next = try thing("docker|containers|web:2", name: "web:2", kind: "docker_entry")
    let lookup: (Thing.ID) -> Thing? = { $0 == next.id ? next : nil }
    let held = mainCard(held: controller.held, stepperCurrent: next.id, thing: lookup)
    #expect(held?.thing.id == before.main.id)
    #expect(held?.outcome == .fixed)
    controller.dismissHeld()
    let after = mainCard(held: controller.held, stepperCurrent: next.id, thing: lookup)
    #expect(after?.thing.id == next.id)
    #expect(after?.outcome == nil)
}

private struct ShownRow: Sendable, CustomTestStringConvertible {
    let name: String
    let state: CheckState?
    let held: Bool
    let shows: Bool
    var testDescription: String { name }
}

// A result shows on a card only for the card that was checked: while it is
// held, or while it runs. After "Next" the same state must not show
// on the entry that the card shows next.
@Test(arguments: [
    ShownRow(name: "a running check shows", state: .checking(name: "A"), held: false, shows: true),
    ShownRow(name: "a result of a held card shows", state: .done(.fixed, name: "A", imagesLeft: nil), held: true, shows: true),
    ShownRow(name: "a result of a card that is not held does not show", state: .done(.notFixed(count: 1), name: "A", imagesLeft: nil), held: false, shows: false),
    ShownRow(name: "no state shows nothing", state: nil, held: true, shows: false),
])
private func aCardShowsAResultOnlyWhileItIsHeldOrRuns(row: ShownRow) {
    #expect((shownCheck(row.state, held: row.held) != nil) == row.shows)
}

private struct ActionsRow: Sendable, CustomTestStringConvertible {
    let name: String
    let state: CheckState?
    let offers: Bool
    var testDescription: String { name }
}

// A fixed card and one that left the list are only snapshots: no saved
// thing backs an Ignore or a check of them (R538).
@Test(arguments: [
    ActionsRow(name: "no result offers both", state: nil, offers: true),
    ActionsRow(name: "a running check offers both", state: .checking(name: "A"), offers: true),
    ActionsRow(name: "a fixed card offers none", state: .done(.fixed, name: "A", imagesLeft: nil), offers: false),
    ActionsRow(name: "a left-list card offers none", state: .done(.leftList, name: "A", imagesLeft: nil), offers: false),
    ActionsRow(name: "a not fixed card offers both", state: .done(.notFixed(count: 1), name: "A", imagesLeft: nil), offers: true),
    ActionsRow(name: "a could not check card offers both", state: .done(.couldNotCheck(.busy), name: "A", imagesLeft: nil), offers: true),
])
private func aSnapshotCardOffersNoIgnoreAndNoCheck(row: ActionsRow) {
    #expect(offersCardActions(row.state) == row.offers)
}

@MainActor
@Test func aSecondPressWhileCheckingDoesNothing() async throws {
    let gate = Gate()
    let arc = try thing()
    let checker = FakeChecker([.output(try output(things: [thingJSON(arc.id)]))], gate: gate)
    let controller = CheckController(checker: checker)
    let first = Task { await controller.check(arc, shownAt: shownAt, tab: nil, group: nil, after: { nil }) }
    await untilChecking(controller, arc.id)
    await controller.check(arc, shownAt: shownAt, tab: nil, group: nil, after: { nil })
    gate.open()
    await first.value
    #expect(checker.areas.count == 1)
}

private struct CardRow: Sendable, CustomTestStringConvertible {
    let name: String
    let held: String?
    let stepper: String?
    let want: String?
    let wantOutcome: CheckOutcome?
    var testDescription: String { name }
}

@Test(arguments: [
    CardRow(name: "no held card gives the stepper's thing", held: nil, stepper: "app|Other", want: "Other", wantOutcome: nil),
    CardRow(name: "a fixed card gives its snapshot", held: "fixed", stepper: nil, want: "Arc", wantOutcome: .fixed),
    CardRow(name: "a partly fixed card gives the thing after the check", held: "partly", stepper: nil, want: "Arc after", wantOutcome: .partly(fixed: 1, of: 2, still: ["CVE-2"])),
    CardRow(name: "a held card wins over another stepper thing", held: "fixed", stepper: "app|Other", want: "Arc", wantOutcome: .fixed),
    CardRow(name: "a held card with no stepper thing (all clear or an empty tab) still shows", held: "partly", stepper: nil, want: "Arc after", wantOutcome: .partly(fixed: 1, of: 2, still: ["CVE-2"])),
])
private func mainCardKeepsTheCheckedCard(row: CardRow) throws {
    let snapshot = try thing(name: "Arc")
    let after = try thing(name: "Arc after")
    let other = try thing("app|Other", name: "Other")
    let held = row.held.map { kind in
        HeldCard(id: snapshot.id, snapshot: snapshot, outcome: kind == "fixed" ? .fixed : .partly(fixed: 1, of: 2, still: ["CVE-2"]), tab: .urgent)
    }
    let card = mainCard(held: held, stepperCurrent: row.stepper, thing: { id in
        id == snapshot.id ? after : (id == other.id ? other : nil)
    })
    #expect(card?.thing.name == row.want)
    #expect(card?.outcome == row.wantOutcome)
}

@Test func mainCardKeepsTheSnapshotOfAThingThatLeftTheList() throws {
    let snapshot = try thing()
    let held = HeldCard(id: snapshot.id, snapshot: snapshot, outcome: .leftList, tab: .urgent)
    #expect(mainCard(held: held, stepperCurrent: nil, thing: { _ in try? thing(name: "Newer") })?.thing.name == "Arc")
}

// The fix of the last Urgent thing moves the shown tab to High (R542), and
// the fix of the last thing makes the view all clear. The held card must
// still show with the label and the progress line of the tab where the
// person pressed, and above the all clear view (R674).
@MainActor
@Test func aHeldCardKeepsTheTabOfThePressWhenTheFixEmptiesIt() async throws {
    let arc = try thing()
    let later = thingJSON("app|Zed", name: "Zed", when: "this_week")
    let before = try output(things: [thingJSON(arc.id), later], progress: #"{"mac": {"done": 0, "left": 1}}"#)
    let after = try output(things: [later], done: [done(arc.id)], progress: #"{"mac": {"done": 1, "left": 0}}"#)
    let presenter = Presenter()
    presenter.apply(.output(before), now: shownAt)
    #expect(presenter.shownTab == .urgent)
    let controller = CheckController(checker: FakeChecker([.output(after)]))
    await controller.check(arc, shownAt: shownAt, tab: .urgent, group: nil, after: { nil })
    presenter.apply(.output(after), now: shownAt.addingTimeInterval(60))
    #expect(presenter.shownTab == .high)
    #expect(cardTab(held: controller.held, shown: presenter.shownTab) == .urgent)
    #expect(presenter.progress != nil)
    controller.dismissHeld()
    #expect(cardTab(held: controller.held, shown: presenter.shownTab) == .high)
}

@MainActor
@Test func aHeldCardShowsAboveTheAllClearView() async throws {
    let arc = try thing()
    let after = try output(done: [done(arc.id)], progress: #"{"mac": {"done": 1, "left": 0}}"#)
    let presenter = Presenter()
    presenter.apply(.output(try output(things: [thingJSON(arc.id)])), now: shownAt)
    let controller = CheckController(checker: FakeChecker([.output(after)]))
    await controller.check(arc, shownAt: shownAt, tab: .urgent, group: nil, after: { nil })
    presenter.apply(.output(after), now: shownAt.addingTimeInterval(60))
    #expect(presenter.screen.state == .allClear)
    #expect(drawsHeldCard(state: presenter.screen.state, held: controller.held))
    controller.dismissHeld()
    #expect(!drawsHeldCard(state: presenter.screen.state, held: controller.held))
}

// The person went on while the check ran: a step, a tab change or an Ignore
// let go of the card. The result must not pull the card back, but the state
// is still recorded for the detail view.
@MainActor
@Test func aResultThatArrivesAfterTheCardWasLetGoHoldsNoCard() async throws {
    let gate = Gate()
    let arc = try thing()
    let controller = CheckController(checker: FakeChecker([.output(try output(done: [done(arc.id)]))], gate: gate))
    let run = Task { await controller.check(arc, shownAt: shownAt, tab: .urgent, group: nil, after: { nil }) }
    await untilChecking(controller, arc.id)
    controller.dismissHeld()
    gate.open()
    await run.value
    #expect(controller.state(for: arc.id) == .done(.fixed, name: "Arc", imagesLeft: nil))
    #expect(controller.held == nil)
}

// Two card checks run at once: the one that ends last must not take the card
// from the one that the card holds.
@MainActor
@Test func aCheckThatEndsAfterAnotherHeldACardDoesNotTakeIt() async throws {
    let gate = Gate()
    let arc = try thing()
    let zed = try thing("app|Zed", name: "Zed")
    let controller = CheckController(checker: FakeChecker(
        [.output(try output(done: [done(zed.id)])), .output(try output(done: [done(arc.id)]))], gate: gate))
    let first = Task { await controller.check(arc, shownAt: shownAt, tab: .urgent, group: nil, after: { nil }) }
    await untilChecking(controller, arc.id)
    await controller.check(zed, shownAt: shownAt, tab: .high, group: nil, after: { nil })
    #expect(controller.held?.snapshot.id == zed.id)
    gate.open()
    await first.value
    #expect(controller.held?.snapshot.id == zed.id)
    #expect(controller.state(for: arc.id) == .done(.fixed, name: "Arc", imagesLeft: nil))
}

// The gone view drops a check result that an output listing the thing again
// made old, so the controller keeps the time of the output that each ended
// check decided from (R734).
@MainActor
@Test func anEndedCheckKeepsTheTimeOfItsOutput() async throws {
    let after = try decodeScanOutput(Data(
        #"{"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [], "area_scans": {"mac": "2026-11-16T09:20:00Z"}}"#
            .utf8))
    let controller = CheckController(checker: FakeChecker([.output(after)]))
    let arc = try thing()
    await controller.check(arc, shownAt: shownAt, tab: nil, group: nil, after: { nil })
    #expect(controller.decidedAt(for: arc.id) == after.partTime(of: "app"))
    #expect(after.partTime(of: "app") != after.generated)

    let failing = CheckController(checker: FakeChecker([.failed("no")]))
    await failing.check(arc, shownAt: shownAt, tab: nil, group: nil, after: { nil })
    #expect(failing.decidedAt(for: arc.id) == nil)
}
