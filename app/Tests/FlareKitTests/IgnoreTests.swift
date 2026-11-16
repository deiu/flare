import Foundation
import Synchronization
import Testing

@testable import FlareKit

// The pending ignores of the app, Undo and the retry after a locked engine
// (popover redesign, spec 4.1 and 4.3; rulings R538, R547 and R550). The
// engine sits behind MarkRunning, the clock and the 5 second wait of the
// note are injected, so no test runs a child process or sleeps.

/// FakeMarks stands in for the engine's mark commands. Each call takes the
/// next listed result of its kind, else `done`, and is recorded, an ignore
/// with the keys that it sent. With a gate, each call waits until the gate
/// opens, so a test can act while the engine runs.
final class FakeMarks: MarkRunning {
    struct Call: Equatable {
        let ignore: Bool
        let thing: Thing.ID
        let reason: String?
    }

    private let state: Mutex<(ignores: [CommandResult], removes: [CommandResult], calls: [Call], seen: [[String]])>
    private let gate: Gate?

    init(ignores: [CommandResult] = [], removes: [CommandResult] = [], gate: Gate? = nil) {
        state = Mutex((ignores, removes, [], []))
        self.gate = gate
    }

    var calls: [Call] { state.withLock { $0.calls } }
    /// The seen keys of each ignore call, in order.
    var seen: [[String]] { state.withLock { $0.seen } }

    func ignore(thing: Thing.ID, reason: String, seen: [String]) async -> CommandResult {
        let result = state.withLock { s in
            s.calls.append(Call(ignore: true, thing: thing, reason: reason))
            s.seen.append(seen)
            return s.ignores.isEmpty ? CommandResult.done : s.ignores.removeFirst()
        }
        if let gate { await gate.wait() }
        return result
    }

    func showAgain(thing: Thing.ID) async -> CommandResult {
        let result = state.withLock { s in
            s.calls.append(Call(ignore: false, thing: thing, reason: nil))
            return s.removes.isEmpty ? CommandResult.done : s.removes.removeFirst()
        }
        if let gate { await gate.wait() }
        return result
    }
}

/// ManualSleep is the wait of the note. Each sleep waits until the test
/// wakes it by its number, so a test can end one sleep and not another.
final class ManualSleep: Sendable {
    private let state = Mutex<(durations: [Duration], waiting: [Int: CheckedContinuation<Void, any Error>])>(([], [:]))

    /// The duration of each sleep that started, in order.
    var durations: [Duration] { state.withLock { $0.durations } }

    func sleep(_ duration: Duration) async throws {
        try await withCheckedThrowingContinuation { continuation in
            state.withLock { s in
                s.waiting[s.durations.count] = continuation
                s.durations.append(duration)
            }
        }
    }

    /// wake ends the sleep with this number (0 is the first).
    func wake(_ number: Int) {
        let continuation = state.withLock { $0.waiting.removeValue(forKey: number) }
        continuation?.resume()
    }
}

/// TestNow is a clock that moves only when the test moves it.
final class TestNow: Sendable {
    private let date: Mutex<Date>
    init(_ start: Date) { date = Mutex(start) }
    var now: Date { date.withLock { $0 } }
    func advance(_ seconds: TimeInterval) { date.withLock { $0 += seconds } }
}

/// The time of the first press in these tests: 2026-11-10T12:00:00Z.
private let start = Date(timeIntervalSince1970: 1_794_312_000)

private let utc: Calendar = {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "UTC")!
    return calendar
}()

private let exampleID = "app|/Applications/Example.app"

/// The finding key of the one flaw that every test thing has at the press.
private let pressKey = "app|com.example|CVE-2026-0001"

private func thingJSON(_ id: String, name: String, keys: [String] = [pressKey]) -> String {
    let list = keys.map { "\"\($0)\"" }.joined(separator: ",")
    return """
    {"id": "\(id)", "place": "mac", "kind": "app", "name": "\(name)", "location": "/Applications/\(name).app",
     "when": "today", "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
     "effort": {"code": "update", "label": "Update"}, "action": {"type": "update_app", "title": "Update \(name)"},
     "flaws": 1, "critical": 1, "finding_keys": [\(list)]}
    """
}

private func ignoredJSON(_ id: String, name: String) -> String {
    """
    {"id": "\(id)", "place": "mac", "kind": "app", "name": "\(name)", "location": "/Applications/\(name).app",
     "when": "today", "ignored_at": "2026-11-10T12:00:00Z", "by_agent": false}
    """
}

private func thing(_ id: String = exampleID, name: String = "Example") throws -> Thing {
    try JSONDecoder().decode(Thing.self, from: Data(thingJSON(id, name: name).utf8))
}

/// output is a scan output that lists these thing IDs as active, with these
/// finding keys, and as ignored; every thing is named Example. `also` is one
/// more active thing with no finding key.
private func output(
    things: [String] = [], keys: [String] = [pressKey], ignored: [String] = [], also: String? = nil
) throws -> ScanOutput {
    let active = (things.map { thingJSON($0, name: "Example", keys: keys) }
        + [also].compactMap { $0.map { thingJSON($0, name: "Other", keys: []) } }).joined(separator: ",")
    let hidden = ignored.map { ignoredJSON($0, name: "Example") }.joined(separator: ",")
    return try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-10T12:00:00Z", "things": [\(active)], "ignored": [\(hidden)]}
        """.utf8))
}

/// Harness holds one controller with its fakes.
@MainActor
private final class Harness {
    let runner: FakeMarks
    let store: DictStore
    let clock: TestNow
    let sleep = ManualSleep()
    var scans = 0
    var controller: IgnoreController!

    init(_ runner: FakeMarks, store: DictStore = DictStore(), clock: TestNow = TestNow(start)) {
        self.runner = runner
        self.store = store
        self.clock = clock
        controller = make()
    }

    /// make gives a new controller on the same store and fakes, as a
    /// relaunch of the app does.
    func make() -> IgnoreController {
        let clock = clock
        let sleep = sleep
        return IgnoreController(
            runner: runner, store: store, calendar: utc, now: { clock.now },
            sleep: { try await sleep.sleep($0) }, scanNow: { [unowned self] in self.scans += 1 })
    }
}

/// entry is the entry of an Ignore of Example at `start`, with the keys of
/// the press; a Show again passes no keys, because it has none.
private func entry(_ state: PendingIgnore.State, id: String = exampleID, keys: [String]? = nil) -> PendingIgnore {
    PendingIgnore(
        thingID: id, name: "Example", when: "today", kind: "app", location: "/Applications/Example.app",
        pressedAt: start, findingKeys: keys ?? [pressKey], state: state)
}

// One row per branch of R547: an entry goes only on evidence from a scan.
struct ReconcileRow: Sendable, CustomTestStringConvertible {
    let name: String
    let state: PendingIgnore.State
    /// The finding keys of the entry at the press; nil gives the usual one.
    var pressKeys: [String]? = nil
    let things: [String]
    /// The finding keys of the thing in the result.
    var keys: [String] = [pressKey]
    let ignored: [String]
    /// The start of the scan, in seconds after the write or remove time.
    let startedAfter: TimeInterval
    let kept: Bool
    var testDescription: String { name }
}

@Test(arguments: [
    ReconcileRow(name: "toWrite, the thing is still in things", state: .toWrite, things: [exampleID], ignored: [], startedAfter: 60, kept: true),
    ReconcileRow(name: "toWrite, the scan that held the lock found a new flaw", state: .toWrite, things: [exampleID], keys: [pressKey, "app|com.example|CVE-2026-0002"], ignored: [], startedAfter: 60, kept: false),
    ReconcileRow(name: "toWrite, the scan found the same flaws in another order", state: .toWrite, pressKeys: ["b", "a"], things: [exampleID], keys: ["a", "b"], ignored: [], startedAfter: 60, kept: true),
    ReconcileRow(name: "toWrite from an older store with no keys", state: .toWrite, pressKeys: [], things: [exampleID], ignored: [], startedAfter: 60, kept: false),
    ReconcileRow(name: "written, the scan started before the write found a new flaw", state: .written(at: start), things: [exampleID], keys: [pressKey, "app|com.example|CVE-2026-0002"], ignored: [], startedAfter: -60, kept: true),
    ReconcileRow(name: "toWrite, the thing is gone", state: .toWrite, things: [], ignored: [], startedAfter: 60, kept: false),
    ReconcileRow(name: "toWrite, the thing is in ignored", state: .toWrite, things: [], ignored: [exampleID], startedAfter: 60, kept: false),
    ReconcileRow(name: "written, the thing is gone", state: .written(at: start), things: [], ignored: [], startedAfter: -60, kept: false),
    ReconcileRow(name: "written, the thing is in ignored", state: .written(at: start), things: [], ignored: [exampleID], startedAfter: -60, kept: false),
    ReconcileRow(name: "written, and a scan that started after the write lists it as active", state: .written(at: start), things: [exampleID], ignored: [], startedAfter: 60, kept: false),
    ReconcileRow(name: "written, the scan started before the write", state: .written(at: start), things: [exampleID], ignored: [], startedAfter: -60, kept: true),
    ReconcileRow(name: "written, the scan started at the instant of the write", state: .written(at: start), things: [exampleID], ignored: [], startedAfter: 0, kept: true),
    ReconcileRow(name: "removed, a scan started after", state: .removed(at: start), things: [exampleID], ignored: [], startedAfter: 60, kept: false),
    ReconcileRow(name: "removed, the scan started before", state: .removed(at: start), things: [], ignored: [exampleID], startedAfter: -60, kept: true),
    ReconcileRow(name: "toRemove", state: .toRemove, things: [], ignored: [exampleID], startedAfter: 60, kept: true),
])
func reconcileDropsAnEntryOnlyOnEvidence(row: ReconcileRow) throws {
    let other = PendingIgnore(
        thingID: "app|/Applications/Other.app", name: "Other", when: "today", kind: "app",
        location: "/Applications/Other.app", pressedAt: start, findingKeys: [], state: .toWrite)
    let mine = entry(row.state, keys: row.pressKeys)
    let result = reconcile(
        [mine, other],
        with: try output(things: row.things, keys: row.keys, ignored: row.ignored, also: other.thingID),
        scanStartedAt: start + row.startedAfter)
    #expect(result == (row.kept ? [mine, other] : [other]))
}

// R538: the reason is the local date in ASCII digits, so its words do not
// depend on the language or the time zone setting of a formatter.
@Test(arguments: [
    ("UTC", start, "Ignored in the Flare app on 2026-11-10"),
    ("Pacific/Kiritimati", start, "Ignored in the Flare app on 2026-11-11"),
    ("UTC", Date(timeIntervalSince1970: 1_767_571_200), "Ignored in the Flare app on 2026-01-05"),
])
func theReasonNamesTheLocalDate(zone: String, date: Date, want: String) throws {
    for identifier in [Calendar.Identifier.gregorian, .buddhist, .japanese] {
        var calendar = Calendar(identifier: identifier)
        calendar.timeZone = try #require(TimeZone(identifier: zone))
        calendar.locale = Locale(identifier: "ar_SA")
        #expect(ignoreReason(on: date, calendar: calendar) == want, "\(identifier)")
    }
}

@Test func aStoreThatCannotBeReadLoadsNoEntries() {
    let store = DictStore()
    store.set("[{\"thingID\": 1}", forKey: PendingIgnoreStore.key)
    #expect(PendingIgnoreStore(store: store).load().isEmpty)
}

@MainActor
@Test func anIgnoreHidesAtOnceAndWritesTheMarks() async throws {
    let gate = Gate()
    let h = Harness(FakeMarks(gate: gate))
    let example = try thing()
    let press = Task { await h.controller.ignore(example) }
    await eventually("the entry before the engine answers") { h.controller.entries == [entry(.toWrite)] }
    h.clock.advance(1)
    gate.open()
    await press.value

    #expect(h.controller.entries == [entry(.written(at: start + 1))])
    #expect(PendingIgnoreStore(store: h.store).load() == h.controller.entries)
    #expect(h.runner.calls == [.init(ignore: true, thing: exampleID, reason: "Ignored in the Flare app on 2026-11-10")])
    #expect(h.controller.note == IgnoreNote(text: "Example ignored", undo: exampleID))
    // The wait of the note starts in its own task, so the test waits for it.
    await eventually("the note waits 5 seconds") { h.sleep.durations == [.seconds(5)] }
    h.sleep.wake(0)
    await eventually("the note goes after its wait") { h.controller.note == nil }
}

@MainActor
@Test func aLockedIgnoreSurvivesARelaunchAndIsWrittenAfterTheNextScan() async throws {
    let h = Harness(FakeMarks(ignores: [.locked, .done]))
    await h.controller.ignore(try thing())
    #expect(h.controller.entries == [entry(.toWrite)])
    #expect(h.controller.note == IgnoreNote(text: "Example ignored", undo: exampleID))

    let relaunched = h.make()
    #expect(relaunched.entries == [entry(.toWrite)])
    // The scan ends on the next day; the reason keeps the date of the press.
    h.clock.advance(86_400)
    relaunched.scanStarted()
    h.clock.advance(60)
    await relaunched.scanEnded(.output(try output(things: [exampleID])))

    #expect(relaunched.entries == [entry(.written(at: start + 86_460))])
    #expect(h.runner.calls.map(\.reason) == ["Ignored in the Flare app on 2026-11-10", "Ignored in the Flare app on 2026-11-10"])
    #expect(h.scans == 0)
}

@MainActor
@Test(arguments: [
    (CommandResult.failed("x"), "Flare could not ignore Example. x"),
    (.refused("y"), "Flare could not ignore Example. y"),
    (.failed(""), "Flare could not ignore Example."),
])
func aFailedIgnoreHidesNothingAndSaysWhy(result: CommandResult, want: String) async throws {
    let h = Harness(FakeMarks(ignores: [result]))
    await h.controller.ignore(try thing())
    #expect(h.controller.entries.isEmpty)
    #expect(PendingIgnoreStore(store: h.store).load().isEmpty)
    #expect(h.controller.note == IgnoreNote(text: want, undo: nil))
}

@MainActor
@Test func undoBeforeTheWriteOnlyDropsTheEntry() async throws {
    let h = Harness(FakeMarks(ignores: [.locked]))
    await h.controller.ignore(try thing())
    await h.controller.undo(exampleID)
    #expect(h.controller.entries.isEmpty)
    #expect(PendingIgnoreStore(store: h.store).load().isEmpty)
    // No marks were written, so nothing is removed.
    #expect(h.runner.calls.map(\.ignore) == [true])
    #expect(h.controller.note == nil)
}

@MainActor
@Test func undoAfterTheWriteRemovesTheMarks() async throws {
    let h = Harness(FakeMarks())
    await h.controller.ignore(try thing())
    await h.controller.undo(exampleID)
    #expect(h.controller.entries.isEmpty)
    #expect(h.runner.calls.map(\.ignore) == [true, false])
    #expect(h.controller.note == nil)
}

// R547: a locked remove runs after the next scan. When that scan did not
// apply the marks, the entry only goes; when it did, the thing is listed as
// ignored with its marks gone, so the app starts one scan to bring it back.
// A scan with no output cannot tell, so it counts as one that applied them.
enum ScanEnd: String, CaseIterable, Sendable {
    case didNotApplyTheMarks, appliedTheMarks, gaveNoOutput
}

@MainActor
@Test(arguments: ScanEnd.allCases)
func aLockedUndoRemovesTheMarksAfterTheNextScan(end: ScanEnd) async throws {
    let h = Harness(FakeMarks(removes: [.locked, .done]))
    await h.controller.ignore(try thing())
    await h.controller.undo(exampleID)
    #expect(h.controller.entries == [entry(.toRemove)])

    h.controller.scanStarted()
    h.clock.advance(60)
    let result: ScanResult = switch end {
    case .didNotApplyTheMarks: .output(try output(things: [exampleID]))
    case .appliedTheMarks: .output(try output(ignored: [exampleID]))
    case .gaveNoOutput: .failed("the scan failed")
    }
    await h.controller.scanEnded(result)

    #expect(h.runner.calls.map(\.ignore) == [true, false, false])
    let comesBack = end != .didNotApplyTheMarks
    #expect(h.controller.entries == (comesBack ? [entry(.removed(at: start + 60))] : []))
    #expect(h.scans == (comesBack ? 1 : 0))
}

@MainActor
@Test func showAgainOnAScanAppliedIgnoreStartsOneScan() async throws {
    let h = Harness(FakeMarks())
    let item = try #require(try output(ignored: [exampleID]).ignored.first)
    await h.controller.showAgain(item)
    #expect(h.runner.calls == [.init(ignore: false, thing: exampleID, reason: nil)])
    #expect(h.controller.entries == [entry(.removed(at: start), keys: [])])
    #expect(h.scans == 1)
}

// R547: a locked Show again takes the thing out of the ignored list at
// once and removes the marks after the scan.
@MainActor
@Test func aLockedShowAgainRemovesTheMarksAfterTheScan() async throws {
    let h = Harness(FakeMarks(removes: [.locked, .done]))
    let item = try #require(try output(ignored: [exampleID]).ignored.first)
    await h.controller.showAgain(item)
    #expect(h.controller.entries == [entry(.toRemove, keys: [])])
    #expect(h.scans == 0)

    h.controller.scanStarted()
    h.clock.advance(60)
    await h.controller.scanEnded(.output(try output(ignored: [exampleID])))
    #expect(h.controller.entries == [entry(.removed(at: start + 60), keys: [])])
    #expect(h.scans == 1)
}

// R547: a remove that fails keeps what the engine still has: the written
// entry stays, and a Show again adds none. The note says why, with no Undo.
@MainActor
@Test func aFailedRemoveKeepsTheMarksAndSaysWhy() async throws {
    let h = Harness(FakeMarks(removes: [.failed("z"), .refused("w")]))
    await h.controller.ignore(try thing())
    await h.controller.undo(exampleID)
    #expect(h.controller.entries == [entry(.written(at: start))])
    #expect(h.controller.note == IgnoreNote(text: "Flare could not show Example again. z", undo: nil))

    let other = try #require(try output(ignored: ["app|/Applications/Other.app"]).ignored.first)
    await h.controller.showAgain(other)
    #expect(h.controller.entries == [entry(.written(at: start))])
    #expect(h.controller.note == IgnoreNote(text: "Flare could not show Example again. w", undo: nil))
    #expect(h.scans == 0)
}

// R550: the wait of an older note must not take away a newer one.
@MainActor
@Test func aNoteWaitClearsOnlyItsOwnNote() async throws {
    let h = Harness(FakeMarks())
    await h.controller.ignore(try thing())
    await h.controller.ignore(try thing("app|/Applications/Second.app", name: "Second"))
    await eventually("both waits") { h.sleep.durations.count == 2 }
    h.sleep.wake(0)
    await settle()
    #expect(h.controller.note == IgnoreNote(text: "Second ignored", undo: "app|/Applications/Second.app"))
    h.sleep.wake(1)
    await eventually("the newer note goes after its own wait") { h.controller.note == nil }
}

// An Undo while the engine writes the marks drops the entry at once; the
// marks then land with no entry, so the controller removes them again.
@MainActor
@Test func undoDuringTheWriteRemovesTheMarksWhenTheyLand() async throws {
    let gate = Gate()
    let h = Harness(FakeMarks(gate: gate))
    let press = Task { await h.controller.ignore(try thing()) }
    await eventually("the write runs") { h.runner.calls.count == 1 }
    await h.controller.undo(exampleID)
    #expect(h.controller.entries.isEmpty)
    gate.open()
    try await press.value

    #expect(h.runner.calls.map(\.ignore) == [true, false])
    #expect(h.controller.entries.isEmpty)
}

// A scan can apply the marks and settle the entry while the note still
// offers Undo; the Undo then shows the thing again from that scan's list.
@MainActor
@Test func anUndoAfterAScanAppliedTheMarksShowsTheThingAgain() async throws {
    let h = Harness(FakeMarks())
    await h.controller.ignore(try thing())
    h.clock.advance(1)
    h.controller.scanStarted()
    h.clock.advance(60)
    await h.controller.scanEnded(.output(try output(ignored: [exampleID])))
    #expect(h.controller.entries.isEmpty)

    await h.controller.undo(exampleID)
    #expect(h.runner.calls.map(\.ignore) == [true, false])
    #expect(h.controller.entries.map(\.state) == [.removed(at: start + 61)])
    #expect(h.scans == 1)
}

// An entry that an older build stored has no finding keys. It loads with
// none, so a waiting write drops on the next scan (the safe side).
@Test func anEntryStoredBeforeTheKeysLoadsWithNone() throws {
    let store = DictStore()
    PendingIgnoreStore(store: store).save([entry(.toWrite)])
    let text = try #require(store.string(forKey: PendingIgnoreStore.key))
    var list = try #require(try JSONSerialization.jsonObject(with: Data(text.utf8)) as? [[String: Any]])
    list[0].removeValue(forKey: "findingKeys")
    let older = try JSONSerialization.data(withJSONObject: list)
    store.set(String(decoding: older, as: UTF8.self), forKey: PendingIgnoreStore.key)
    #expect(PendingIgnoreStore(store: store).load() == [entry(.toWrite, keys: [])])
}

// The scan that held the lock found a new flaw in the thing, so the waiting
// write would mark it too: the entry goes with no write and no new note.
@MainActor
@Test func aWaitingIgnoreIsNotWrittenWhenTheScanFoundANewFlaw() async throws {
    let h = Harness(FakeMarks(ignores: [.locked]))
    await h.controller.ignore(try thing())
    let pressNote = h.controller.note
    h.controller.scanStarted()
    await h.controller.scanEnded(.output(try output(things: [exampleID], keys: [pressKey, "app|com.example|CVE-2026-0002"])))
    #expect(h.controller.entries.isEmpty)
    #expect(h.runner.calls.map(\.ignore) == [true])
    #expect(h.controller.note == pressNote)
}

// I1 of the final review (R538): another scan saved the thing with a flaw
// that the person did not see, so the engine refuses with exit 7. The entry
// goes, the thing shows, and the note says why with no Undo.
@MainActor
@Test func aChangedThingIsNotIgnoredAndTheNoteSaysSo() async throws {
    let h = Harness(FakeMarks(ignores: [.changed]))
    await h.controller.ignore(try thing())
    #expect(h.runner.seen == [[pressKey]])
    #expect(h.controller.entries.isEmpty)
    #expect(PendingIgnoreStore(store: h.store).load().isEmpty)
    #expect(h.controller.note == IgnoreNote(text: "Example changed since you looked. Flare did not ignore it.", undo: nil))
}

/// RetryEnd is a scan end after which a waiting write runs without the
/// reconcile, so only the engine can see that the thing changed.
enum RetryEnd: String, CaseIterable, Sendable {
    case locked, failed
    var result: ScanResult { self == .locked ? .locked : .failed("the scan failed") }
}

// A write that waited for the lock sends the keys of the press, and a thing
// that changed meanwhile drops the entry with the note (I1, R538).
@MainActor
@Test(arguments: RetryEnd.allCases)
func aRetriedWriteSendsThePressKeysAndDropsAChangedThing(end: RetryEnd) async throws {
    let h = Harness(FakeMarks(ignores: [.locked, .changed]))
    await h.controller.ignore(try thing())
    h.controller.scanStarted()
    await h.controller.scanEnded(end.result)
    #expect(h.runner.seen == [[pressKey], [pressKey]])
    #expect(h.controller.entries.isEmpty)
    #expect(h.controller.note == IgnoreNote(text: "Example changed since you looked. Flare did not ignore it.", undo: nil))
    #expect(h.scans == 0)
}

// A retried write that meets the lock again keeps its entry for the next
// scan result, shows no new note and starts no scan (R547).
@MainActor
@Test(arguments: RetryEnd.allCases)
func aRetriedWriteThatMeetsTheLockAgainWaits(end: RetryEnd) async throws {
    let h = Harness(FakeMarks(ignores: [.locked, .locked]))
    await h.controller.ignore(try thing())
    // The note of the press goes first, so a note after the retry is new.
    await eventually("the note of the press waits") { h.sleep.durations.count == 1 }
    h.sleep.wake(0)
    await eventually("the note of the press goes") { h.controller.note == nil }
    h.controller.scanStarted()
    await h.controller.scanEnded(end.result)
    #expect(h.runner.calls.map(\.ignore) == [true, true])
    #expect(h.controller.entries == [entry(.toWrite)])
    #expect(PendingIgnoreStore(store: h.store).load() == [entry(.toWrite)])
    #expect(h.controller.note == nil)
    #expect(h.scans == 0)
}

// An entry of the Docker group is in the output only inside the group thing
// (ruling R568), and an Ignore acts on the entry (R577). A pending ignore of
// an entry must be found there, or the first scan result would drop it as
// "gone" and show the entry again before the marks are written.
@Test func reconcileFindsAnEntryInTheGroup() throws {
    let entryID = "docker|containers|web:1"
    func result(keys: [String]) throws -> ScanOutput {
        let entry = thingJSON(entryID, name: "web:1", keys: keys)
        let group = """
            {"id": "docker", "place": "mac", "kind": "docker", "name": "Docker images", "location": "",
             "when": "today", "reason": {"code": "critical", "label": "Critical"}, "not_sure": false,
             "effort": {"code": "pull", "label": "Pull"}, "action": {"type": "pull", "title": "Pull"},
             "flaws": 1, "critical": 1, "finding_keys": [\(keys.map { "\"\($0)\"" }.joined(separator: ","))],
             "docker": {"containers": [\(entry)]}}
            """
        return try decodeScanOutput(Data(
            #"{"schema": 4, "generated": "2026-11-10T12:00:00Z", "things": [\#(group)]}"#.utf8))
    }
    let waiting = entry(.toWrite, id: entryID)
    #expect(reconcile([waiting], with: try result(keys: [pressKey]), scanStartedAt: start + 60) == [waiting])
    // A new flaw of the entry drops the waiting write, as for any thing.
    #expect(reconcile([waiting], with: try result(keys: [pressKey, "new"]), scanStartedAt: start + 60) == [])
}

// A check applied no thing marks in the other areas, so an entry of another
// area has no proof from it and stays hidden until the next full scan (R675).
@Test func aCheckSettlesOnlyTheIgnoresOfItsArea() throws {
    let entryID = "docker|containers|web:1"
    let app = entry(.written(at: start))
    let image = PendingIgnore(
        thingID: entryID, name: "web:1", when: "today", kind: "docker_entry", location: "",
        pressedAt: start, findingKeys: [pressKey], state: .written(at: start))
    let imageThing = thingJSON(entryID, name: "web:1").replacingOccurrences(
        of: #""kind": "app""#, with: #""kind": "docker_entry""#)
    let result = try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-10T12:00:00Z",
         "things": [\(thingJSON(exampleID, name: "Example")), \(imageThing)],
         "check": {"area": "docker", "not_checked": {}, "feed_seq": 1}}
        """.utf8))
    #expect(reconcile([app, image], with: result, scanStartedAt: start + 60) == [app])
}
