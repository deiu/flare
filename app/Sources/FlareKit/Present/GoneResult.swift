import Foundation

// What the pane says when the update that the person selected is no longer
// listed by a new scan (owner, 2026-11-17; R734, which extends R674): the
// gone result (`GonePane.swift`). The old popover said it when its detail
// view or its flaw list was open. "Fixed" needs a done row, as for "Check again";
// an ignored item says so and offers "Show again"; any other gone item says
// that Flare has no proof, and never the word "fixed" (hide-only-on-evidence).

/// ShownThing is an item as the last output that listed it showed it, kept
/// by the presenter after a scan drops it, so the gone result can name the
/// item and check it again (R734).
public struct ShownThing: Sendable {
    /// The item as the person last saw it.
    public let thing: Thing
    /// `partTime(of: thing.kind)` of the output that last listed the item: a
    /// done row is proof only when a later scan wrote it (R674).
    public let shownAt: Date
    /// The done rows of `proofIDs(thing)` that outputs gave since the item
    /// left, the newest of each ID. The engine lists a done row only until
    /// the next daily summary (`dayStart`), so a view that stays open
    /// overnight keeps its proof here and does not turn from "Fixed" into
    /// "no proof". `goneResult` checks each row against `shownAt` again, so
    /// the rule of R674 lives in one place.
    public var proof: [DoneThing] = []
}

/// proofIDs gives the IDs whose done rows prove that `thing` is fixed. The
/// engine writes done rows for the entries of the Docker group and never for
/// the group, because it finds things done before it puts the entries into
/// the group (R568), so the group is fixed only when each of its entries is.
func proofIDs(_ thing: Thing) -> [Thing.ID] {
    thing.kind == dockerGroupKind ? (thing.docker?.entries.map(\.id) ?? []) : [thing.id]
}

/// FixedCount is what the line under "Fixed" counts. The flaw count of the
/// item as the person saw it comes first, because the pane showed that
/// number; with no such item the engine's finding count is the only count,
/// and it says "findings", because one flaw in two copies of a package is two
/// findings (R734).
public enum FixedCount: Equatable, Sendable {
    case flaws(Int)
    case findings(Int)
}

/// GoneResult is what the gone result of the pane shows for one item.
public enum GoneResult: Equatable, Sendable {
    /// A "Check again" of this item ended with a done row (R674).
    case checkFixed(name: String)
    /// A "Check again" of this item ended with no done row (R674).
    case checkLeftList(name: String)
    /// A scan after the one that showed the item wrote its done row.
    /// `doneAt` is nil for a row of a dry scan, whose time is not the time of
    /// the fix (R723). `tab` is the tab of the item, whose next item "Next"
    /// opens.
    case fixed(name: String, count: FixedCount?, doneAt: Date?, tab: UrgencyTab)
    /// The person or their agent ignored the item. `askedBack` is true when
    /// the person pressed "Show again" or Undo and no scan has applied it.
    case ignored(name: String, item: IgnoredThing, askedBack: Bool)
    /// No proof says why the item is gone. `checkable` is true when the app
    /// kept the item as it was shown and can check it again; `check` is the
    /// state of such a check that has not ended in a done row.
    case noProof(name: String, checkable: Bool, check: CheckState?)
}

/// goneResult decides what the gone result of the item `id` says (R734).
///
/// A check that ended for the item keeps its own result, because it is the
/// newest word on the item (R674), unless an output listed the item again
/// after the output that the check decided from (`checkDecidedAt`): then the
/// item came back and the check says nothing about why it is gone now. Then
/// an ignored item is ignored: the output lists only items whose findings are
/// still there, so this is the state now, while a done row may be from
/// earlier in the day. Then done rows are proof of a fix, but with a shown
/// item only rows written after the output that showed it: `things_done`
/// keeps the row of a fix this morning when the item came back and left
/// again with no done row (R674). With no shown item, for example after a
/// click on a notification of an item that was already gone, any done row of
/// the output counts, the newest first. The name is the check's name, else
/// the shown item's, else the name of the row, else `CheckWords.unknownName`.
public func goneResult(
    id: Thing.ID, shown: ShownThing?, output: ScanOutput?, askedBack: Set<Thing.ID>, check: CheckState?,
    checkDecidedAt: Date? = nil
) -> GoneResult {
    var check = check
    if case .done? = check, let shown, let at = checkDecidedAt, shown.shownAt >= at {
        check = nil
    }
    switch check {
    case .done(.fixed, let name, _)?: return .checkFixed(name: name)
    case .done(.leftList, let name, _)?: return .checkLeftList(name: name)
    default: break
    }
    if let item = output?.ignored.first(where: { $0.id == id }) {
        return .ignored(name: shown?.thing.name ?? item.name, item: item, askedBack: askedBack.contains(id))
    }
    if let rows = proof(id: id, shown: shown, output: output), let newest = rows.max(by: { $0.doneAt < $1.doneAt }) {
        let findings = rows.map(\.findingCount).reduce(0 as Int?) { sum, count in
            guard let sum, let count else { return nil }
            return sum + count
        }
        let count: FixedCount? =
            if let flaws = shown?.thing.flaws, flaws > 0 {
                .flaws(flaws)
            } else if let findings, findings > 0 {
                .findings(findings)
            } else {
                nil
            }
        let dry = rows.contains(where: \.notRecorded)
        return .fixed(
            name: shown?.thing.name ?? newest.name, count: count, doneAt: dry ? nil : newest.doneAt,
            tab: UrgencyTab.of(when: shown?.thing.when ?? newest.when))
    }
    // The Docker group holds the entries of every image, so a check of it
    // would answer for another entry (R568); it gets no button.
    let checkable = shown.map { $0.thing.kind != dockerGroupKind } ?? false
    return .noProof(name: shown?.thing.name ?? CheckWords.unknownName, checkable: checkable, check: check)
}

/// proof gives the done rows that prove the item `id` fixed, the newest of
/// each ID of `proofIDs`, or nil when one ID has none. The rows come from the
/// output and from the rows that the presenter kept for the item; with a
/// shown item each row must be newer than the output that showed it.
private func proof(id: Thing.ID, shown: ShownThing?, output: ScanOutput?) -> [DoneThing]? {
    let ids = shown.map { proofIDs($0.thing) } ?? [id]
    guard !ids.isEmpty else { return nil }
    let rows = ((output?.done ?? []) + (shown?.proof ?? [])).filter { row in
        shown.map { row.doneAt > $0.shownAt } ?? true
    }
    var newest: [DoneThing] = []
    for want in ids {
        guard let row = rows.filter({ $0.id == want }).max(by: { $0.doneAt < $1.doneAt }) else { return nil }
        newest.append(row)
    }
    return newest
}

/// departedThings gives the items that the presenter keeps for the gone
/// result after `new` replaces `old`: each item of `old` that `new` does not list,
/// as `old` showed it, and each item kept before that `new` still does not
/// list. An item that `new` lists again leaves the list. Each kept item takes
/// the done rows of `new` that prove its fix (`ShownThing.proof`). At most
/// `limit` items stay, the most recently shown first, so a long run of the
/// app does not keep every item that ever left.
func departedThings(
    kept: [Thing.ID: ShownThing], old: ScanOutput?, new: ScanOutput, limit: Int = departedLimit
) -> [Thing.ID: ShownThing] {
    let listed = Set(new.allThings.map(\.id))
    var next = kept.filter { !listed.contains($0.key) }
    for thing in old?.allThings ?? [] where !listed.contains(thing.id) {
        next[thing.id] = ShownThing(thing: thing, shownAt: old?.partTime(of: thing.kind) ?? .distantPast)
    }
    for (id, item) in next {
        let ids = Set(proofIDs(item.thing))
        var byID = Dictionary(item.proof.map { ($0.id, $0) }, uniquingKeysWith: { a, b in a.doneAt > b.doneAt ? a : b })
        for row in new.done where ids.contains(row.id) && row.doneAt > item.shownAt {
            if row.doneAt > byID[row.id]?.doneAt ?? .distantPast { byID[row.id] = row }
        }
        next[id]?.proof = byID.values.sorted { $0.id < $1.id }
    }
    guard next.count > limit else { return next }
    let newest = next.values.sorted { $0.shownAt > $1.shownAt }.prefix(limit)
    return Dictionary(uniqueKeysWithValues: newest.map { ($0.thing.id, $0) })
}

/// The most items that the presenter keeps after a scan drops them (builder,
/// R734). The gone result needs only the items that the panel showed, and a
/// person rarely sees more than a few items leave between two looks.
let departedLimit = 100
