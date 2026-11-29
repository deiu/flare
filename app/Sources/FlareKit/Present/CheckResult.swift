import Foundation

// The result of "Check again" (check again design, sections 4 and 5; ruling
// R674). The app compares the thing as the person saw it at the press with
// the output after the check. Only a done row of the thing, written by a
// scan that ran after the scan that showed it, says "fixed"; a thing that is
// merely gone is "no longer on the list" (hide-only-on-evidence).

/// CouldNotCheck is why a check gave no answer for a thing.
public enum CouldNotCheck: Equatable, Sendable {
    case dockerOff, folderGone, folderUnreadable, busy, needsUpdate, other

    /// The reason of a not checked code. A code that this app does not know
    /// reads as `other`, so a later engine reason still says "could not check".
    /// A browser folder that macOS keeps Flare out of (ruling R709) is a
    /// folder that Flare cannot read, and its words ("Allow access, then
    /// check again.") are the step the person takes.
    init(code: String) {
        switch code {
        case "docker_not_running": self = .dockerOff
        case "folder_not_found": self = .folderGone
        case "folder_not_readable", "browser_data_not_readable": self = .folderUnreadable
        default: self = .other
        }
    }
}

/// CheckOutcome is what a check says about one thing.
public enum CheckOutcome: Equatable, Sendable {
    /// The thing has a done row of the check: no known flaws now.
    case fixed
    /// Some flaws are gone. `still` holds the flaw IDs that remain, the new
    /// ones too, in the order of the thing's flaw list.
    case partly(fixed: Int, of: Int, still: [Flaw.ID])
    /// No flaw of the thing is gone; `count` is how many it has now.
    case notFixed(count: Int)
    case couldNotCheck(CouldNotCheck)
    /// The thing is not in the list and has no done row of the check.
    case leftList
}

/// checkOutcome works out R674 for one thing. `shownAt` is
/// `partTime(of: before.kind)` of the output that showed the thing. `shownID`
/// is the ID that the thing has after the check when it is still listed (a
/// new ID by a shared finding key), else nil.
public func checkOutcome(
    before: Thing, shownAt: Date, result: ScanResult
) -> (outcome: CheckOutcome, shownID: Thing.ID?) {
    let output: ScanOutput
    switch result {
    case .output(let o): output = o
    case .locked: return (.couldNotCheck(.busy), nil)
    case .needsUpdate: return (.couldNotCheck(.needsUpdate), nil)
    case .failed: return (.couldNotCheck(.other), nil)
    }
    // The thing, as the output after the check lists it. The Docker group is
    // never the match of a key: it holds the keys of every entry, so it
    // would answer for another entry (R568).
    let candidates = output.allThings.filter { $0.kind != "docker" }
    let keys = Set(before.findingKeys)
    let found =
        candidates.first { $0.id == before.id }
        ?? candidates.first { !keys.isDisjoint(with: $0.findingKeys) }

    if let reason = output.check?.notChecked[before.id] {
        return (.couldNotCheck(CouldNotCheck(code: reason)), found?.id)
    }
    guard let found else {
        // Not listed. Only a done row that a scan after the shown one wrote
        // is proof; an older row is the row of an earlier fix of a thing
        // that came back.
        let done = output.done.contains { $0.id == before.id && $0.doneAt > shownAt }
        return (done ? .fixed : .leftList, nil)
    }
    if let reason = found.notChecked {
        return (.couldNotCheck(CouldNotCheck(code: reason)), found.id)
    }
    let old = before.flawList.map(\.id)
    let now = found.flawList.map(\.id)
    let gone = Set(old).subtracting(now).count
    // With no flaw list to compare, the old IDs prove nothing: say not fixed,
    // never partly or fixed.
    if gone == 0 || now.isEmpty {
        return (.notFixed(count: found.flawList.isEmpty ? found.flaws : now.count), found.id)
    }
    return (.partly(fixed: gone, of: Set(old).count, still: now), found.id)
}

/// UpdateNote is the note of a thing that was updated, or whose check left
/// flaws in doubt: what the update was, and what stays open. `sure` is false when a flaw is
/// in doubt, and the box takes its color from it. `title` is nil for a thing
/// with no update whose check left flaws in doubt: the box has only the
/// headline.
public struct UpdateNote: Equatable, Sendable {
    public let title: String?
    public let headline: String
    public let sure: Bool
}

/// updateNote gives the note for a thing, or nil when there is none: the
/// thing has nothing to say, or its check says fixed, gone or not done. A
/// thing that was not updated has a note only for a check that left flaws in
/// doubt, with no title.
public func updateNote(_ thing: Thing, outcome: CheckOutcome?, now: Date) -> UpdateNote? {
    let update = thing.updatedAt.flatMap { at in thing.version.isEmpty ? nil : (at, thing.version) }
    // With no update and no check there is nothing to show.
    if update == nil && outcome == nil { return nil }
    let fixed: Int
    let of: Int
    let still: Int
    switch outcome {
    case nil, .notFixed?:
        // Without a flaw list the count is all there is.
        let count = thing.flawList.isEmpty ? thing.flaws : thing.flawList.count
        (fixed, of, still) = (0, count, count)
    case .partly(let gone, let total, let remaining)?:
        (fixed, of, still) = (gone, total, remaining.count)
    default:
        return nil
    }
    // No list means no proof that every flaw applies, so it is not sure.
    let sure = !thing.flawList.isEmpty && !thing.flawList.contains { $0.notSure }
    // The red box of a result is enough for flaws that are sure.
    if update == nil && sure { return nil }
    return UpdateNote(
        title: update.map { CheckWords.updated(version: $0.1, ago: checkedAgo($0.0, now: now)) },
        headline: CheckWords.stillOpen(fixed: fixed, of: of, still: still, sure: sure),
        sure: sure)
}

/// CheckWords holds every word of a check result, so that one test can name
/// them all (spec 4). The words of the spec are exact; the others are the
/// builder words of R674.
public enum CheckWords {
    public static let next = "Next"

    public static func fixed(_ name: String) -> String {
        "Fixed. \(name) has no known flaws now."
    }

    public static func partly(fixed: Int, of: Int, still: Int) -> String {
        let flaws = of == 1 ? "flaw" : "flaws"
        let verb = still == 1 ? "is" : "are"
        return "\(fixed) of \(of) \(flaws) fixed. \(still) \(verb) still there:"
    }

    // The words of the "Updated" note: a thing that was updated and still has
    // flaws. "may" says that Flare is not sure the flaws apply.

    public static func updated(version: String, ago: String) -> String {
        "Updated to \(version) \(ago)"
    }

    public static func stillOpen(fixed: Int, of: Int, still: Int, sure: Bool) -> String {
        if fixed == 0 {
            // Nothing is fixed, so the count of flaws is the headline.
            let flaws = still == 1 ? "flaw" : "flaws"
            return sure
                ? "\(still) \(flaws) \(still == 1 ? "is" : "are") still open:"
                : "\(still) \(flaws) may still be open:"
        }
        let open = sure ? "\(still) \(still == 1 ? "is" : "are") still open:" : "\(still) may still be open:"
        return "\(fixed) of \(of) \(of == 1 ? "flaw" : "flaws") fixed. \(open)"
    }

    public static func notFixed(count: Int) -> String {
        count == 1 ? "The flaw is not fixed yet." : "None of the \(count) flaws is fixed yet."
    }

    public static func couldNotCheck(_ why: CouldNotCheck) -> String {
        let reason: String
        switch why {
        case .dockerOff: reason = "Docker is not running. Start Docker, then check again."
        case .folderGone: reason = "its folder is not there. Connect it or choose it again, then check again."
        case .folderUnreadable: reason = "it cannot read its folder. Allow access, then check again."
        case .busy: reason = "another scan is running. Check again in a minute."
        case .needsUpdate: reason = "Flare needs an update."
        case .other: reason = "the check did not finish. Check again later."
        }
        return "Flare could not check this: \(reason)"
    }

    public static func leftList(_ name: String) -> String {
        "\(name) is no longer on the list."
    }

    /// The count of Docker entries that still need action; nil for none.
    public static func imagesLeft(_ count: Int) -> String? {
        switch count {
        case ..<1: nil
        case 1: "1 image still needs action."
        default: "\(count) images still need action."
        }
    }

    public static func more(_ count: Int) -> String {
        "and \(count) more"
    }

    // The words of the gone result of the pane (R734): the update that the
    // person selected and that a scan no longer lists.

    /// The name of an item that the app never saw listed.
    public static let unknownName = "This item"

    /// The line under "Fixed" in the gone result: what the fix removed and
    /// when. `ago` is `checkedAgo` of the done time, nil for a row of a dry
    /// scan (R723); with neither a count nor a time there is no line.
    public static func fixedCount(_ count: FixedCount?, ago: String?) -> String? {
        let when = ago.map { " \($0)" } ?? ""
        switch count {
        case .flaws(let n)?: return "\(n) \(n == 1 ? "flaw" : "flaws") fixed\(when)."
        case .findings(let n)?: return "\(n) \(n == 1 ? "finding" : "findings") fixed\(when)."
        case nil: return ago.map { "Fixed \($0)." }
        }
    }

    public static func ignored(_ name: String) -> String {
        "\(name) is ignored."
    }

    /// The line of an ignored item after "Show again", until a scan brings
    /// it back.
    public static let showsAgainAfterScan = "Flare shows it again after the next scan."

    public static let showAgain = "Show again"

    public static func notOnList(_ name: String) -> String {
        "\(name) is not on the list after the last scan."
    }

    public static let noProof = "Flare has no proof that it is fixed."

    public static let checkAgain = "Check again"
}

/// CheckAgainLook is how "Check again" shows while its check runs. `turns`
/// says whether the ring of the action bar turns: nothing turns with Reduce
/// motion on (R674). `words` is "Checking…" only with Reduce motion on, as
/// the old arrow button said it in place of the ring; the action bar of the
/// panel shows `checkingWords` beside the ring in both cases, so only the
/// tests read `words` now.
struct CheckAgainLook: Equatable {
    let turns: Bool
    let words: String?

    /// The words of a check that runs. The action bar of the panel shows
    /// them beside the ring, so both places say the same.
    static let checkingWords = "Checking…"

    static func of(checking: Bool, reduceMotion: Bool) -> CheckAgainLook {
        guard checking else { return CheckAgainLook(turns: false, words: nil) }
        return reduceMotion
            ? CheckAgainLook(turns: false, words: checkingWords) : CheckAgainLook(turns: true, words: nil)
    }
}

/// stillThereShown is the most flaws that a box of flaws that stay open
/// lists before "and N more" (R674): the box of a check result and the
/// updated box of the pane share it, so they never list a different number.
let stillThereShown = 5

/// flawsStillThere gives the flaws that the red box of a result lists, in
/// the order of the thing's flaw list, and how many remain in all. `thing` is
/// the thing as the output after the check has it, so a new flaw that the
/// check found is in its list (R674).
func flawsStillThere(_ outcome: CheckOutcome, thing: Thing) -> (flaws: [Flaw], remaining: Int) {
    switch outcome {
    case .partly(_, _, let still):
        let byID = Dictionary(thing.flawList.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        return (still.compactMap { byID[$0] }, still.count)
    case .notFixed(let count):
        // With no flaw list the count comes from `flaws`, and the box shows
        // its headline only.
        return (thing.flawList, count)
    default:
        return ([], 0)
    }
}

extension CheckState {
    /// True while the check runs.
    var isChecking: Bool {
        if case .checking = self { true } else { false }
    }

    /// True for a result whose update has nothing left to fix, so the pane
    /// shows no reason box and no fix (`paneParts`). The name keeps the
    /// old card.
    var endsTheCard: Bool {
        switch self {
        case .done(.fixed, _, _), .done(.leftList, _, _): true
        default: false
        }
    }
}

/// shownCheck gives the result that the pane shows through the gate of the
/// old card: the state of a held result, or of a check that runs. A
/// finished result that is not held shows nothing, so the pane of the Docker
/// group never wears the result of the main entry that was checked once the
/// hold ends (R674); that result shows under its entry
/// (`dockerEntryResult`).
func shownCheck(_ state: CheckState?, held: Bool) -> CheckState? {
    guard let state else { return nil }
    return held || state.isChecking ? state : nil
}

/// offersCardActions says whether the action bar shows "Ignore" and "Check
/// again". A fixed result and one that left the list are only snapshots,
/// and no saved thing backs an Ignore or a check of them (R538).
func offersCardActions(_ state: CheckState?) -> Bool {
    state?.endsTheCard != true
}
