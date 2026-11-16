import Foundation

// The pending ignores of the app (popover redesign, spec 4.3, ruling R547).
// A mark takes effect only in the next scan, and `flare-engine last` prints
// the saved scan as the scan saved it. So the app keeps its own small list of
// the ignores and the Show agains that no scan has applied yet, and the views
// use it to hide a thing at once, or to take it out of the ignored list at
// once. The list sits in the app's own settings, so a relaunch that shows the
// saved scan still hides the thing.

/// PendingIgnore is one Ignore, Undo or Show again of the person that no
/// scan has applied yet. The name, `when`, kind and location are copied from
/// the thing at the press, so the views can name the thing while it is hidden
/// from the output.
public struct PendingIgnore: Codable, Sendable, Equatable {
    public let thingID: Thing.ID
    public let name: String
    public let when: String
    public let kind: String
    public let location: String
    /// The time of the press. The mark reason names its date (R538), also
    /// when the write waits for a locked engine.
    public let pressedAt: Date
    /// The keys of the active findings of the thing at the press. A write
    /// that waits for a lock marks the findings of the newest saved scan, so
    /// reconcile drops the entry when that scan found a key that the press
    /// did not see: an ignore never hides a new flaw. A Show again has none.
    public let findingKeys: [String]
    public var state: State

    /// State is how far the engine got with the press.
    public enum State: Codable, Sendable, Equatable {
        /// The person pressed Ignore, and the marks are not written yet: the
        /// engine was locked, or it has not answered yet. The thing is hidden.
        case toWrite
        /// The engine wrote the marks at this time. The thing stays hidden
        /// until a scan that started after this time applies them.
        case written(at: Date)
        /// The person asked to show the thing again, and the marks are not
        /// removed yet, because the engine was locked. The thing is not
        /// hidden, and it leaves the ignored list.
        case toRemove
        /// The engine removed the marks at this time. The thing leaves the
        /// ignored list until a scan that started after this time shows it.
        case removed(at: Date)
    }

    public init(
        thingID: Thing.ID, name: String, when: String, kind: String, location: String,
        pressedAt: Date, findingKeys: [String], state: State
    ) {
        self.thingID = thingID
        self.name = name
        self.when = when
        self.kind = kind
        self.location = location
        self.pressedAt = pressedAt
        self.findingKeys = findingKeys
        self.state = state
    }

    enum CodingKeys: String, CodingKey {
        case thingID, name, when, kind, location, pressedAt, findingKeys, state
    }

    /// An entry stored before the finding keys has none, so any key of the
    /// thing counts as new and a waiting write drops: the safe side.
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        thingID = try c.decode(Thing.ID.self, forKey: .thingID)
        name = try c.decode(String.self, forKey: .name)
        when = try c.decode(String.self, forKey: .when)
        kind = try c.decode(String.self, forKey: .kind)
        location = try c.decode(String.self, forKey: .location)
        pressedAt = try c.decode(Date.self, forKey: .pressedAt)
        findingKeys = try c.decodeIfPresent([String].self, forKey: .findingKeys) ?? []
        state = try c.decode(State.self, forKey: .state)
    }
}

/// PendingIgnoreStore keeps the pending ignores in the app's settings as JSON.
struct PendingIgnoreStore {
    /// The settings key of the list.
    static let key = "pendingIgnores"

    private let store: any ChoiceStore

    init(store: any ChoiceStore) {
        self.store = store
    }

    /// load gives the stored list. A list that cannot be read gives none, so
    /// the app hides nothing by a guess: a thing whose marks the engine
    /// already wrote is hidden by the next scan, and a thing whose write
    /// waited shows until the person ignores it again.
    func load() -> [PendingIgnore] {
        guard let text = store.string(forKey: Self.key) else { return [] }
        return (try? JSONDecoder().decode([PendingIgnore].self, from: Data(text.utf8))) ?? []
    }

    /// save stores the list. It keeps the default Date coding (seconds as a
    /// double), because reconcile compares these times with the start of a
    /// scan after a relaunch, and ISO 8601 would cut the fraction of a second.
    func save(_ entries: [PendingIgnore]) {
        guard !entries.isEmpty else {
            store.set(nil, forKey: Self.key)
            return
        }
        guard let data = try? JSONEncoder().encode(entries) else { return }
        store.set(String(decoding: data, as: UTF8.self), forKey: Self.key)
    }
}

/// reconcile drops each entry that a scan result makes useless (R547). It
/// drops an entry on evidence only:
///
/// - `toWrite`: also when the result lists the thing with a finding key that
///   the press did not hold. The engine would refuse the waiting write with
///   exit 7 (`--seen`, R538), because an ignore never hides a new flaw (spec
///   2), so the entry goes with no write and no note, and the thing shows. A
///   version change between the press and the retry also drops it; that is
///   the safe side. The engine check covers the results that this one cannot
///   see: a locked or failed scan, and a scan saved by the agent or a
///   terminal.
/// - `toWrite` and `written`: the result does not list the thing in
///   `things` (it was fixed, or the marks hid it), or lists it in `ignored`
///   (spec 4.3).
/// - `written(at:)`: also when the scan started after that time. That scan
///   applied the marks, so its answer is the truth, also for a thing that
///   came back with a new flaw (spec 4.2).
/// - `removed(at:)`: when the scan started after that time, so it read the
///   thing with no marks.
/// - `toRemove` stays: its remove waits, and the controller runs it after
///   the reconcile (R547).
///
/// - A check (`output.check`) settles only the entries whose kind is of the
///   checked area (R675). It applied no thing marks in the other areas, so
///   an entry there has no proof from it and stays as it was. A check of an
///   area that this app does not know settles nothing.
///
/// "After" is strictly after, as R547 says it; a scan that started at the
/// same instant proves nothing.
func reconcile(_ entries: [PendingIgnore], with output: ScanOutput, scanStartedAt: Date) -> [PendingIgnore] {
    // The entries of the Docker group are things of their own that the
    // output holds only inside the group (ruling R568), and an ignore acts
    // on one entry (R577), so the entries count as listed too.
    let keys = Dictionary(output.allThings.map { ($0.id, $0.findingKeys) }, uniquingKeysWith: +)
    let active = Set(keys.keys)
    let ignored = Set(output.ignored.map(\.id))
    return entries.filter { entry in
        if let check = output.check, ScanArea.of(kind: entry.kind) != check.area { return true }
        let settled = !active.contains(entry.thingID) || ignored.contains(entry.thingID)
        switch entry.state {
        case .toWrite:
            let seen = Set(entry.findingKeys)
            return !settled && keys[entry.thingID, default: []].allSatisfy(seen.contains)
        case .written(let at):
            return !settled && !(scanStartedAt > at)
        case .toRemove:
            return true
        case .removed(let at):
            return !(scanStartedAt > at)
        }
    }
}

/// ignoreReason gives the reason of the marks that the app writes (R538):
/// "Ignored in the Flare app on 2026-11-10". The date is the year, month and
/// day as zero-padded ASCII digits, never from a date formatter, so the words
/// do not depend on the language of the Mac (R538, R547). The date is
/// Gregorian in the time zone of `calendar`, whatever calendar the Mac uses,
/// so a Mac set to the Buddhist calendar still writes 2026.
func ignoreReason(on date: Date, calendar: Calendar) -> String {
    var gregorian = Calendar(identifier: .gregorian)
    gregorian.timeZone = calendar.timeZone
    let parts = gregorian.dateComponents([.year, .month, .day], from: date)
    func padded(_ value: Int?, _ width: Int) -> String {
        let digits = String(value ?? 0)
        return String(repeating: "0", count: max(0, width - digits.count)) + digits
    }
    return "Ignored in the Flare app on \(padded(parts.year, 4))-\(padded(parts.month, 2))-\(padded(parts.day, 2))"
}
