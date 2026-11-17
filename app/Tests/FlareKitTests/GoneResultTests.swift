import Foundation
import Testing

@testable import FlareKit

// What the gone view says when a scan drops the item of an open detail
// (R734, which extends R674). A wrong branch says "Fixed" with no proof, or
// hides that the person ignored the item, so each branch is a row.

private func time(_ text: String) -> Date { ISO8601DateFormatter().date(from: text)! }

/// The time of the output that last listed the item.
private let shownAt = time("2026-11-17T09:00:00Z")

private func thingJSON(_ id: String, kind: String = "repo", flaws: Int = 3, when: String = "today") -> String {
    """
    {"id": "\(id)", "place": "code", "kind": "\(kind)", "name": "web", "location": "", "when": "\(when)",
     "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
     "effort": {"code": "update", "label": "Update"},
     "action": {"type": "bump_dependency", "title": "Update web", "command": "", "steps": null},
     "actions": null, "flaws": \(flaws), "critical": 0}
    """
}

private func output(
    generated: String = "2026-11-17T10:00:00Z", things: [String] = [], done: [String] = [], ignored: [String] = []
) throws -> ScanOutput {
    try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "\(generated)", "things": [\(things.joined(separator: ", "))],
         "done": [\(done.joined(separator: ", "))], "ignored": [\(ignored.joined(separator: ", "))]}
        """.utf8))
}

private func doneJSON(
    _ id: String = "repo|/web", at: String, findings: Int? = 5, notRecorded: Bool = false, when: String = "today"
) -> String {
    let count = findings.map { #", "finding_count": \#($0)"# } ?? ""
    let dry = notRecorded ? #", "not_recorded": true"# : ""
    return """
        {"id": "\(id)", "name": "web (row)", "place": "code", "kind": "repo", "when": "\(when)",
         "done_at": "\(at)"\(count)\(dry)}
        """
}

private func ignoredJSON(_ id: String = "repo|/web") -> String {
    """
    {"id": "\(id)", "place": "code", "kind": "repo", "name": "web (ignored)", "location": "", "when": "today",
     "ignored_at": "2026-11-17T09:30:00Z", "by_agent": false}
    """
}

/// The item as the output before showed it.
private func shown(
    kind: String = "repo", flaws: Int = 3, when: String = "today", proof: [String] = []
) throws -> ShownThing {
    let thing = try output(things: [thingJSON("repo|/web", kind: kind, flaws: flaws, when: when)]).things[0]
    return ShownThing(thing: thing, shownAt: shownAt, proof: try output(done: proof).done)
}

/// The kind of a result with its values, so a row can name what it expects.
private enum Want: Equatable {
    case checkFixed(String), checkLeftList(String)
    case fixed(String, FixedCount?, Date?, UrgencyTab)
    case ignored(String, askedBack: Bool)
    case noProof(String, checkable: Bool, check: CheckState?)
}

private func want(_ result: GoneResult) -> Want {
    switch result {
    case .checkFixed(let name): .checkFixed(name)
    case .checkLeftList(let name): .checkLeftList(name)
    case .fixed(let name, let count, let doneAt, let tab): .fixed(name, count, doneAt, tab)
    case .ignored(let name, _, let askedBack): .ignored(name, askedBack: askedBack)
    case .noProof(let name, let checkable, let check): .noProof(name, checkable: checkable, check: check)
    }
}

private struct Row {
    let name: String
    var shown: ShownThing?
    var output: ScanOutput?
    var askedBack: Set<Thing.ID> = []
    var check: CheckState?
    var checkDecidedAt: Date?
    let want: Want
}

@Test func theGoneViewSaysWhatItHasProofOf() throws {
    let later = "2026-11-17T09:45:00Z"
    let rows: [Row] = [
        Row(
            name: "a check that found the item fixed keeps its own result over the output",
            shown: try shown(), output: try output(ignored: [ignoredJSON()]),
            check: .done(.fixed, name: "web (check)", imagesLeft: nil), want: .checkFixed("web (check)")),
        Row(
            name: "a check whose output came after the item was last shown keeps its result",
            shown: try shown(), output: try output(), check: .done(.fixed, name: "web (check)", imagesLeft: nil),
            checkDecidedAt: time("2026-11-17T09:30:00Z"), want: .checkFixed("web (check)")),
        Row(
            name: "a check result that an output listing the item again made old says nothing",
            shown: try shown(), output: try output(), check: .done(.fixed, name: "web (check)", imagesLeft: nil),
            checkDecidedAt: time("2026-11-17T08:30:00Z"), want: .noProof("web", checkable: true, check: nil)),
        Row(
            name: "a kept row of proof older than the shown output proves nothing",
            shown: try shown(proof: [doneJSON(at: "2026-11-17T08:00:00Z")]), output: try output(),
            want: .noProof("web", checkable: true, check: nil)),
        Row(
            name: "a check that found the item gone with no proof keeps its own result",
            shown: try shown(), output: try output(done: [doneJSON(at: later)]),
            check: .done(.leftList, name: "web (check)", imagesLeft: nil), want: .checkLeftList("web (check)")),
        Row(
            name: "a done row after the shown output is a fix, with the flaws that the person saw and its time",
            shown: try shown(flaws: 3, when: "this_week"), output: try output(done: [doneJSON(at: later)]),
            want: .fixed("web", .flaws(3), time(later), .high)),
        Row(
            name: "a done row of a dry scan is a fix with no time",
            shown: try shown(), output: try output(done: [doneJSON(at: later, notRecorded: true)]),
            want: .fixed("web", .flaws(3), nil, .urgent)),
        Row(
            name: "a done row before the shown output is an earlier fix and proves nothing",
            shown: try shown(), output: try output(done: [doneJSON(at: "2026-11-17T08:00:00Z")]),
            want: .noProof("web", checkable: true, check: nil)),
        Row(
            name: "with no shown item any done row is a fix, with the row's name and its finding count",
            output: try output(done: [doneJSON(at: "2026-11-17T08:00:00Z", when: "later")]),
            want: .fixed("web (row)", .findings(5), time("2026-11-17T08:00:00Z"), .low)),
        Row(
            name: "with no count at all the fix has only its time",
            output: try output(done: [doneJSON(at: later, findings: nil)]),
            want: .fixed("web (row)", nil, time(later), .urgent)),
        Row(
            name: "an ignored item is ignored, also with a done row of the day",
            shown: try shown(), output: try output(done: [doneJSON(at: later)], ignored: [ignoredJSON()]),
            want: .ignored("web", askedBack: false)),
        Row(
            name: "an ignored item that the person asked back says so",
            output: try output(ignored: [ignoredJSON()]), askedBack: ["repo|/web"],
            want: .ignored("web (ignored)", askedBack: true)),
        Row(
            name: "an item with no proof can be checked again when the app kept it",
            shown: try shown(), output: try output(), want: .noProof("web", checkable: true, check: nil)),
        Row(
            name: "a check that runs from the gone view stays in the no proof view",
            shown: try shown(), output: try output(), check: .checking(name: "web"),
            want: .noProof("web", checkable: true, check: .checking(name: "web"))),
        Row(
            name: "a check that could not run stays in the no proof view with its state",
            shown: try shown(), output: try output(), check: .done(.couldNotCheck(.busy), name: "web", imagesLeft: nil),
            want: .noProof("web", checkable: true, check: .done(.couldNotCheck(.busy), name: "web", imagesLeft: nil))),
        Row(
            name: "the Docker group with no proof cannot be checked, because it answers for every entry",
            shown: try shown(kind: "docker"), output: try output(),
            want: .noProof("web", checkable: false, check: nil)),
        Row(
            name: "an item that the app never saw is This item and cannot be checked",
            output: try output(), want: .noProof(CheckWords.unknownName, checkable: false, check: nil)),
        Row(
            name: "with no output at all the item is This item",
            want: .noProof(CheckWords.unknownName, checkable: false, check: nil)),
    ]
    for row in rows {
        let result = goneResult(
            id: "repo|/web", shown: row.shown, output: row.output, askedBack: row.askedBack, check: row.check,
            checkDecidedAt: row.checkDecidedAt)
        #expect(want(result) == row.want, "\(row.name)")
    }
}

// The newest done row decides the time, so a fix that came after an earlier
// fix of the same day shows its own time.
@Test func theNewestDoneRowGivesTheTimeOfTheFix() throws {
    let result = goneResult(
        id: "repo|/web", shown: try shown(),
        output: try output(done: [doneJSON(at: "2026-11-17T09:20:00Z"), doneJSON(at: "2026-11-17T09:50:00Z"),
                                  doneJSON(at: "2026-11-17T09:30:00Z")]),
        askedBack: [], check: nil)
    #expect(want(result) == .fixed("web", .flaws(3), time("2026-11-17T09:50:00Z"), .urgent))
}

// The presenter keeps an item that a scan drops as the scan before showed
// it, and through later scans, until a scan lists it again (R734). Without
// this the gone view could not name the item or check it again.
@MainActor
@Test func thePresenterKeepsAnItemThatAScanDropped() throws {
    let presenter = Presenter()
    let now = time("2026-11-17T12:00:00Z")
    let first = try output(generated: "2026-11-17T09:00:00Z", things: [thingJSON("repo|/web"), thingJSON("repo|/api")])
    presenter.apply(.output(first), now: now)
    #expect(presenter.lastShown("repo|/web") == nil)

    presenter.apply(.output(try output(generated: "2026-11-17T10:00:00Z", things: [thingJSON("repo|/api")])), now: now)
    #expect(presenter.lastShown("repo|/web")?.thing.name == "web")
    #expect(presenter.lastShown("repo|/web")?.shownAt == first.generated)
    #expect(presenter.lastShown("repo|/api") == nil)

    // A later scan that still does not list it keeps it as it was shown.
    presenter.apply(.output(try output(generated: "2026-11-17T11:00:00Z", things: [])), now: now)
    #expect(presenter.lastShown("repo|/web")?.shownAt == first.generated)
    #expect(presenter.lastShown("repo|/api") != nil)

    // Listed again, it is no longer gone.
    presenter.apply(.output(try output(generated: "2026-11-17T11:30:00Z", things: [thingJSON("repo|/web")])), now: now)
    #expect(presenter.lastShown("repo|/web") == nil)
}

// The kept items have a limit, and the most recently shown ones stay.
@Test func theKeptItemsKeepTheMostRecentlyShown() throws {
    let old = try output(generated: "2026-11-17T09:00:00Z", things: [thingJSON("repo|/old")])
    let kept = departedThings(kept: [:], old: old, new: try output(), limit: 1)
    let newer = try output(generated: "2026-11-17T10:00:00Z", things: [thingJSON("repo|/new")])
    let next = departedThings(kept: kept, old: newer, new: try output(), limit: 1)
    #expect(Set(next.keys) == ["repo|/new"])
}

// The engine lists a done row only until the next daily summary, so the
// proof that an output gave stays with the kept item: a view left open
// overnight still says "Fixed" (R734).
@MainActor
@Test func theProofOfAFixStaysAfterTheOutputDropsItsDoneRow() throws {
    let presenter = Presenter()
    let now = time("2026-11-18T08:00:00Z")
    presenter.apply(.output(try output(generated: "2026-11-17T09:00:00Z", things: [thingJSON("repo|/web")])), now: now)
    presenter.apply(
        .output(try output(generated: "2026-11-17T10:00:00Z", done: [doneJSON(at: "2026-11-17T10:00:00Z")])), now: now)
    let morning = try output(generated: "2026-11-18T07:00:00Z")
    presenter.apply(.output(morning), now: now)
    let result = goneResult(
        id: "repo|/web", shown: presenter.lastShown("repo|/web"), output: morning, askedBack: [], check: nil)
    #expect(want(result) == .fixed("web", .flaws(3), time("2026-11-17T10:00:00Z"), .urgent))
}

// A result that the app cannot read keeps the items that left, because the
// router keeps their open views through it (R734).
@MainActor
@Test func aResultThatNeedsAnUpdateKeepsTheItemsThatLeft() throws {
    let presenter = Presenter()
    let now = time("2026-11-17T12:00:00Z")
    presenter.apply(.output(try output(generated: "2026-11-17T09:00:00Z", things: [thingJSON("repo|/web")])), now: now)
    presenter.apply(.output(try output(generated: "2026-11-17T10:00:00Z")), now: now)
    presenter.apply(.needsUpdate(schema: 99), now: now)
    #expect(presenter.lastShown("repo|/web")?.thing.name == "web")
}

// Only a done row newer than the output that last showed the item goes into
// its kept proof; an older row is an earlier fix of an item that came back.
@Test func aKeptItemTakesOnlyDoneRowsAfterItWasShown() throws {
    let old = try output(generated: "2026-11-17T09:00:00Z", things: [thingJSON("repo|/web")])
    let new = try output(done: [doneJSON(at: "2026-11-17T08:00:00Z")])
    #expect(departedThings(kept: [:], old: old, new: new)["repo|/web"]?.proof.isEmpty == true)
    let later = try output(done: [doneJSON(at: "2026-11-17T09:30:00Z")])
    #expect(departedThings(kept: [:], old: old, new: later)["repo|/web"]?.proof.map(\.id) == ["repo|/web"])
}

/// A Docker group with two entries, as the output lists it.
private func groupJSON() -> String {
    let entries = ["docker|a", "docker|b"].map { thingJSON($0, kind: "docker_entry") }.joined(separator: ", ")
    return thingJSON("docker", kind: "docker").replacingOccurrences(
        of: #""critical": 0}"#, with: #""critical": 0, "docker": {"containers": [\#(entries)]}}"#)
}

// The engine writes done rows for the entries of the Docker group and never
// for the group, so the group is fixed only when each entry it held has a
// done row after it was shown, and the proof stays when the rows go (R734).
@MainActor
@Test func theDockerGroupIsFixedWhenEachOfItsEntriesIs() throws {
    let before = try output(generated: "2026-11-17T09:00:00Z", things: [groupJSON()])
    #expect(before.allThings.count == 3)
    func result(_ done: [String]) throws -> Want {
        let presenter = Presenter()
        let now = time("2026-11-17T12:00:00Z")
        presenter.apply(.output(before), now: now)
        let after = try output(done: done.map { doneJSON($0, at: "2026-11-17T09:30:00Z") })
        presenter.apply(.output(after), now: now)
        let morning = try output(generated: "2026-11-18T07:00:00Z")
        presenter.apply(.output(morning), now: now)
        return want(goneResult(id: "docker", shown: presenter.lastShown("docker"), output: morning, askedBack: [], check: nil))
    }
    #expect(try result(["docker|a"]) == .noProof("web", checkable: false, check: nil))
    #expect(try result(["docker|a", "docker|b"]) == .fixed("web", .flaws(3), time("2026-11-17T09:30:00Z"), .urgent))
    // With no kept group no row names the group, so nothing proves it.
    let alone = goneResult(
        id: "docker", shown: nil, output: try output(done: [doneJSON("docker|a", at: "2026-11-17T09:30:00Z")]),
        askedBack: [], check: nil)
    #expect(want(alone) == .noProof(CheckWords.unknownName, checkable: false, check: nil))
}
