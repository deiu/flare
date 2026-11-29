import Foundation

// Ignore, Undo and Show again in the panel (popover redesign, spec 4.1 and
// 4.3; rulings R538, R547 and R550). An Ignore acts at once in the app: the
// entry that hides the thing is stored before the engine answers, and the
// engine then writes the marks. A Show again or an Undo stores its entry
// when the engine has answered, because only the answer says whether the
// marks are gone. When a scan holds the engine lock, the entry waits, and the next
// scan result of the scheduler runs it; no extra scan starts for a write,
// because the next scan applies the marks (spec 4.3, which R594 changes: with
// no 4 hour timer, that scan can be a day away).

/// IgnoreNote is the short note above the action bar of the pane (R550,
/// O6): "<name> ignored" with Undo, or a failure with the engine's reason
/// and no Undo.
public struct IgnoreNote: Equatable, Sendable {
    /// The words of the note.
    public let text: String
    /// The thing that Undo shows again; nil for a note with no Undo.
    public let undo: Thing.ID?
}

/// IgnoreController keeps the pending ignores and runs the mark commands.
@MainActor
public final class IgnoreController: ObservableObject {
    /// How long a note shows (R550).
    public nonisolated static let noteDuration: Duration = .seconds(5)

    /// The presses that no scan has applied yet, one for each thing at most.
    @Published public private(set) var entries: [PendingIgnore]
    /// The note that shows now, or nil.
    @Published public private(set) var note: IgnoreNote?

    private let runner: any MarkRunning
    private let store: PendingIgnoreStore
    private let calendar: Calendar
    private let now: () -> Date
    private let sleep: @Sendable (Duration) async throws -> Void
    private let scanNow: () -> Void

    /// The start of the scan that runs now, read by the reconcile of its end.
    private var scanStart: Date?
    /// The ignored things of the last scan result, so an Undo whose entry a
    /// scan already settled can still remove the marks.
    private var lastIgnored: [IgnoredThing] = []
    /// The number of the shown note, so the wait of an older note never
    /// clears a newer one (R550).
    private var noteNumber = 0

    /// Makes the controller with the entries that the store kept. `calendar`
    /// gives the time zone of the date in the mark reason, which is always
    /// Gregorian (ignoreReason). `sleep` is the wait of
    /// a note, and `scanNow` starts a scan through the app's scheduler.
    public init(
        runner: any MarkRunning, store: any ChoiceStore, calendar: Calendar, now: @escaping () -> Date,
        sleep: @escaping @Sendable (Duration) async throws -> Void, scanNow: @escaping () -> Void
    ) {
        self.runner = runner
        self.store = PendingIgnoreStore(store: store)
        self.calendar = calendar
        self.now = now
        self.sleep = sleep
        self.scanNow = scanNow
        entries = self.store.load()
    }

    /// ignore hides the thing at once and writes its marks. The press keeps
    /// the finding keys of the thing, and every write sends them, so the
    /// engine refuses when another scan saved the thing with a flaw that the
    /// person did not see (R538). A locked engine keeps the entry for the
    /// next scan result; any other failure drops it, so the thing shows
    /// again, and the note says why.
    public func ignore(_ thing: Thing) async {
        let pending = PendingIgnore(
            thingID: thing.id, name: thing.name, when: thing.when, kind: thing.kind,
            location: thing.location, pressedAt: now(), findingKeys: thing.findingKeys, state: .toWrite)
        put(pending)
        _ = await write(pending, pressed: true)
    }

    /// undo takes back an ignore. Before the marks are written it only drops
    /// the entry; after, it removes the marks (spec 4.3).
    public func undo(_ id: Thing.ID) async {
        if note?.undo == id { note = nil }
        guard let pending = entry(id) else {
            // A scan applied the marks and settled the entry while the note
            // still offered Undo, so this is a Show again of that thing.
            if let item = lastIgnored.first(where: { $0.id == id }) { await showAgain(item) }
            return
        }
        switch pending.state {
        case .toWrite:
            drop(id)
        case .written:
            let result = await runner.showAgain(thing: id)
            guard entry(id) == pending else { return }
            switch result {
            case .done:
                drop(id)
            case .locked:
                put(pending.with(.toRemove))
            case .refused(let reason), .failed(let reason):
                // The marks are still there, so the entry stays written and
                // keeps the thing hidden (R547).
                showFailure("Flare could not show \(pending.name) again.", reason)
            case .changed:
                // Only an ignore gives it, so here it is a failure with no
                // reason, and the marks stay as above.
                showFailure("Flare could not show \(pending.name) again.", "")
            }
        case .toRemove, .removed:
            return
        }
    }

    /// showAgain removes the marks of a thing that a scan listed as ignored.
    /// When the engine has removed them, the thing leaves the ignored list,
    /// and one scan starts so that it comes back soon (R547). A locked engine keeps the remove for
    /// the next scan result (R547).
    public func showAgain(_ item: IgnoredThing) async {
        let pending = PendingIgnore(
            thingID: item.id, name: item.name, when: item.when, kind: item.kind,
            location: item.location, pressedAt: now(), findingKeys: [], state: .toRemove)
        switch await runner.showAgain(thing: item.id) {
        case .done:
            put(pending.with(.removed(at: now())))
            scanNow()
        case .locked:
            put(pending)
        case .refused(let reason), .failed(let reason):
            showFailure("Flare could not show \(item.name) again.", reason)
        case .changed:
            // Only an ignore gives it, so here it is a failure with no reason.
            showFailure("Flare could not show \(item.name) again.", "")
        }
    }

    /// scanStarted keeps the start of the scheduler's scan, because only a
    /// scan that started after a write or a remove applied it.
    public func scanStarted() {
        scanStart = now()
    }

    /// scanEnded drops the entries that the result settles, then runs the
    /// writes and removes that waited for the lock, in order. It stops at the
    /// first lock, as the rest would meet it too.
    public func scanEnded(_ result: ScanResult) async {
        // An end with no start proves nothing about the time of the marks.
        let started = scanStart ?? .distantPast
        scanStart = nil
        var output: ScanOutput?
        if case .output(let scanned) = result {
            output = scanned
            lastIgnored = scanned.ignored
            set(reconcile(entries, with: scanned, scanStartedAt: started))
        }
        var startedScan = false
        for pending in entries where pending.state == .toWrite || pending.state == .toRemove {
            // An earlier write or remove of this loop waited for the engine,
            // and the person may have changed this entry meanwhile.
            guard entry(pending.thingID) == pending else { continue }
            if pending.state == .toWrite {
                if await write(pending, pressed: false) == .locked { return }
                continue
            }
            let answer = await runner.showAgain(thing: pending.thingID)
            guard entry(pending.thingID) == pending else { continue }
            switch answer {
            case .done:
                // R547: when this scan applied the marks, it
                // lists the thing as ignored with its marks now gone, so the
                // entry keeps it out of that list and one scan brings it
                // back. A result with no output cannot tell, so it is
                // treated the same way.
                if output.map({ $0.ignored.contains { $0.id == pending.thingID } }) ?? true {
                    put(pending.with(.removed(at: now())))
                    if !startedScan {
                        startedScan = true
                        scanNow()
                    }
                } else {
                    drop(pending.thingID)
                }
            case .locked:
                return
            case .refused(let reason), .failed(let reason):
                drop(pending.thingID)
                showFailure("Flare could not show \(pending.name) again.", reason)
            case .changed:
                // Only an ignore gives it, so here it is a failure with no reason.
                drop(pending.thingID)
                showFailure("Flare could not show \(pending.name) again.", "")
            }
        }
    }

    /// write runs the marks of a `toWrite` entry and gives the engine's
    /// answer. `pressed` is true for the press itself, which shows the
    /// "ignored" note; a retry after a scan shows only a failure. A retry
    /// sends the keys of the press, never those of a later scan, so the
    /// engine judges what the person saw (R538).
    private func write(_ pending: PendingIgnore, pressed: Bool) async -> CommandResult {
        let result = await runner.ignore(
            thing: pending.thingID, reason: ignoreReason(on: pending.pressedAt, calendar: calendar),
            seen: pending.findingKeys)
        let current = entry(pending.thingID)
        let ours = current == pending
        switch result {
        case .done:
            if ours {
                put(pending.with(.written(at: now())))
                if pressed { showIgnored(pending) }
            } else if current == nil {
                // The person pressed Undo while the engine wrote, so the
                // marks landed with no entry and would hide the thing.
                await removeMarks(of: pending)
            }
        case .locked:
            if ours && pressed { showIgnored(pending) }
        case .refused(let reason), .failed(let reason):
            if ours { drop(pending.thingID) }
            showFailure("Flare could not ignore \(pending.name).", reason)
        case .changed:
            // Another scan saved the thing with a flaw that the person did
            // not see, and the engine wrote nothing (R538). The thing shows
            // again with that flaw, so the note offers no Undo.
            if ours { drop(pending.thingID) }
            show(IgnoreNote(text: "\(pending.name) changed since you looked. Flare did not ignore it.", undo: nil))
        }
        return result
    }

    /// removeMarks takes away marks that an Undo during the write left with
    /// no entry. A locked engine keeps the remove for the next scan result.
    private func removeMarks(of pending: PendingIgnore) async {
        let result = await runner.showAgain(thing: pending.thingID)
        guard entry(pending.thingID) == nil else { return }
        switch result {
        case .done:
            return
        case .locked:
            put(pending.with(.toRemove))
        case .refused(let reason), .failed(let reason):
            showFailure("Flare could not show \(pending.name) again.", reason)
        case .changed:
            // Only an ignore gives it, so here it is a failure with no reason.
            showFailure("Flare could not show \(pending.name) again.", "")
        }
    }

    private func showIgnored(_ pending: PendingIgnore) {
        show(IgnoreNote(text: "\(pending.name) ignored", undo: pending.thingID))
    }

    /// showFailure gives the sentence, then the engine's reason when it has
    /// one (R547, R550).
    private func showFailure(_ sentence: String, _ reason: String) {
        let reason = reason.trimmingCharacters(in: .whitespacesAndNewlines)
        show(IgnoreNote(text: reason.isEmpty ? sentence : "\(sentence) \(reason)", undo: nil))
    }

    /// show replaces the shown note and clears it after its own wait (R550).
    private func show(_ next: IgnoreNote) {
        noteNumber += 1
        let number = noteNumber
        note = next
        let sleep = sleep
        Task { [weak self] in
            try? await sleep(Self.noteDuration)
            guard let self, self.noteNumber == number else { return }
            self.note = nil
        }
    }

    private func entry(_ id: Thing.ID) -> PendingIgnore? {
        entries.first { $0.thingID == id }
    }

    /// put replaces the entry of the same thing, or adds it, and stores the
    /// list, so a relaunch sees every change.
    private func put(_ pending: PendingIgnore) {
        var next = entries
        if let index = next.firstIndex(where: { $0.thingID == pending.thingID }) {
            next[index] = pending
        } else {
            next.append(pending)
        }
        set(next)
    }

    private func drop(_ id: Thing.ID) {
        set(entries.filter { $0.thingID != id })
    }

    private func set(_ next: [PendingIgnore]) {
        entries = next
        store.save(next)
    }
}

extension PendingIgnore {
    /// with gives the same press in another state.
    fileprivate func with(_ state: State) -> PendingIgnore {
        var copy = self
        copy.state = state
        return copy
    }
}
