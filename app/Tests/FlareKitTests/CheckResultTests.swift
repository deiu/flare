import Foundation
import Testing

@testable import FlareKit

// The result of a "Check again" (check again plan, Task 4; R674): what the
// app says about one thing after a one-area scan. A wrong branch here says
// "Fixed" for a thing that Flare did not check, so each branch is a row.

/// A thing as the output after the check lists it. `flaws` are flaw IDs in
/// `flaw_list` order; `kind` decides the area.
private func thingJSON(
    _ id: String, kind: String = "app", flaws: [String] = [], keys: [String] = [], notChecked: String = ""
) -> String {
    let list = flaws.map { "{\"id\": \"\($0)\", \"title\": \"t\"}" }.joined(separator: ", ")
    let keyList = keys.map { "\"\($0)\"" }.joined(separator: ", ")
    let nc = notChecked.isEmpty ? "" : #", "not_checked": "\#(notChecked)""#
    return """
        {"id": "\(id)", "place": "mac", "kind": "\(kind)", "name": "Arc", "location": "", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"},
         "action": {"type": "update_app", "title": "Update Arc", "command": "", "steps": null},
         "actions": null, "flaws": \(flaws.count), "critical": 0, "flaw_list": [\(list)],
         "finding_keys": [\(keyList)]\(nc)}
        """
}

private func doneJSON(_ id: String, at: String, kind: String = "app") -> String {
    """
    {"id": "\(id)", "name": "Arc", "place": "mac", "kind": "\(kind)", "when": "today", "done_at": "\(at)"}
    """
}

private func output(
    things: [String] = [], done: [String] = [], check: String? = nil
) throws -> ScanOutput {
    let checkField = check.map { #", "check": \#($0)"# } ?? ""
    return try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [\(things.joined(separator: ", "))],
         "done": [\(done.joined(separator: ", "))]\(checkField)}
        """.utf8))
}

private func before(
    _ id: String = "app|Arc", kind: String = "app", flaws: [String], keys: [String] = []
) throws -> Thing {
    try output(things: [thingJSON(id, kind: kind, flaws: flaws, keys: keys)]).things[0]
}

private func time(_ text: String) -> Date { ISO8601DateFormatter().date(from: text)! }

private let shownAt = time("2026-11-16T09:00:00Z")

private func checkBlock(area: String = "mac", notChecked: [String: String] = [:]) -> String {
    let nc = notChecked.map { "\"\($0.key)\": \"\($0.value)\"" }.joined(separator: ", ")
    return #"{"area": "\#(area)", "not_checked": {\#(nc)}, "feed_seq": 7}"#
}

private let five = ["CVE-1", "CVE-2", "CVE-3", "CVE-4", "CVE-5"]

@Test func scanAreaFollowsTheAreaOfEachKind() throws {
    // The fixture is the one that the engine's `things.KindArea` test also
    // reads, so the two rules cannot drift apart.
    let url = try #require(
        Bundle.module.url(forResource: "thing-areas", withExtension: "json", subdirectory: "Fixtures"))
    let table = try JSONDecoder().decode([String: String].self, from: Data(contentsOf: url))
    #expect(!table.isEmpty)
    for (kind, area) in table {
        #expect(ScanArea.of(kind: kind).rawValue == area, "kind \(kind)")
    }
}

private struct Row: Sendable, CustomTestStringConvertible {
    let name: String
    let things: [String]
    let done: [String]
    let check: String?
    let want: CheckOutcome
    var testDescription: String { name }
}

@Test(arguments: [
    Row(name: "the same flaws are not fixed",
        things: [thingJSON("app|Arc", flaws: five)], done: [], check: nil, want: .notFixed(count: 5)),
    Row(name: "two of five gone is partly fixed",
        things: [thingJSON("app|Arc", flaws: ["CVE-3", "CVE-4", "CVE-5"])], done: [], check: nil,
        want: .partly(fixed: 2, of: 5, still: ["CVE-3", "CVE-4", "CVE-5"])),
    Row(name: "a new flaw counts as still there",
        things: [thingJSON("app|Arc", flaws: ["CVE-2", "CVE-9"])], done: [], check: nil,
        want: .partly(fixed: 4, of: 5, still: ["CVE-2", "CVE-9"])),
    Row(name: "the check block names the thing as not checked",
        things: [thingJSON("app|Arc", flaws: five)], done: [],
        check: checkBlock(notChecked: ["app|Arc": "docker_not_running"]), want: .couldNotCheck(.dockerOff)),
    Row(name: "a thing that the check kept as not checked",
        things: [thingJSON("app|Arc", flaws: five, notChecked: "folder_not_found")], done: [], check: nil,
        want: .couldNotCheck(.folderGone)),
    Row(name: "an unreadable folder",
        things: [thingJSON("app|Arc", flaws: five, notChecked: "folder_not_readable")], done: [], check: nil,
        want: .couldNotCheck(.folderUnreadable)),
    Row(name: "a reason that this app does not know",
        things: [thingJSON("app|Arc", flaws: five, notChecked: "a_later_reason")], done: [], check: nil,
        want: .couldNotCheck(.other)),
    Row(name: "a done row after the shown scan is fixed",
        things: [], done: [doneJSON("app|Arc", at: "2026-11-16T09:30:00Z")], check: nil, want: .fixed),
    Row(name: "a full scan that started before the press but after the shown scan made it done",
        things: [], done: [doneJSON("app|Arc", at: "2026-11-16T09:00:01Z")], check: nil, want: .fixed),
    Row(name: "a done row from before the shown scan is not fixed",
        things: [], done: [doneJSON("app|Arc", at: "2026-11-15T09:00:00Z")], check: nil, want: .leftList),
    Row(name: "the done row of another thing is not fixed",
        things: [], done: [doneJSON("app|Other", at: "2026-11-16T09:30:00Z")], check: nil, want: .leftList),
    Row(name: "gone with no done row is no longer on the list",
        things: [], done: [], check: nil, want: .leftList),
])
private func checkOutcomeFollowsTheOutputAfterTheCheck(row: Row) throws {
    let thing = try before(flaws: five)
    let after = try output(things: row.things, done: row.done, check: row.check)
    let got = checkOutcome(before: thing, shownAt: shownAt, result: .output(after))
    #expect(got.outcome == row.want)
}

@Test func aNewIDThatSharesAKeyIsTheSameThing() throws {
    let thing = try before(flaws: ["CVE-1", "CVE-2"], keys: ["k1", "k2"])
    let after = try output(things: [
        thingJSON("app|Other", flaws: ["CVE-7"], keys: ["z"]),
        thingJSON("app|ArcNew", flaws: ["CVE-2"], keys: ["k2"]),
    ])
    let got = checkOutcome(before: thing, shownAt: shownAt, result: .output(after))
    #expect(got.outcome == .partly(fixed: 1, of: 2, still: ["CVE-2"]))
    #expect(got.shownID == "app|ArcNew")
}

@Test func theDockerGroupIsNeverTheThingThatSharesAKey() throws {
    // The group holds every entry's keys, so matching it would show the
    // result of another entry (R568).
    let group = thingJSON("docker", kind: "docker", flaws: ["CVE-9"], keys: ["k1"])
    let thing = try before("docker|web", kind: "docker_entry", flaws: ["CVE-1"], keys: ["k1"])
    let after = try output(things: [group])
    let got = checkOutcome(before: thing, shownAt: shownAt, result: .output(after))
    #expect(got.outcome == .leftList)
    #expect(got.shownID == nil)
}

@Test func anImageThatTheCheckCouldNotReadIsNotFixed() throws {
    // Docker is off: the check names the image as not checked, and no done
    // row exists for a thing that was not checked.
    let thing = try before("docker|web", kind: "docker_entry", flaws: five)
    let after = try output(
        things: [], check: checkBlock(area: "docker", notChecked: ["docker|web": "docker_not_running"]))
    let got = checkOutcome(before: thing, shownAt: shownAt, result: .output(after))
    #expect(got.outcome == .couldNotCheck(.dockerOff))
}

@Test func aThingKeptAsSavedStaysShownWhenTheCheckCouldNotCheckIt() throws {
    let thing = try before(flaws: five)
    let after = try output(
        things: [thingJSON("app|Arc", flaws: five)],
        check: checkBlock(notChecked: ["app|Arc": "docker_not_running"]))
    let got = checkOutcome(before: thing, shownAt: shownAt, result: .output(after))
    #expect(got.shownID == "app|Arc")
}

@Test func aResultThatIsNotAnOutputIsCouldNotCheck() throws {
    let thing = try before(flaws: five)
    let rows: [(ScanResult, CheckOutcome)] = [
        (.locked, .couldNotCheck(.busy)),
        (.failed("boom"), .couldNotCheck(.other)),
        (.needsUpdate(schema: 9), .couldNotCheck(.needsUpdate)),
    ]
    for (result, want) in rows {
        #expect(checkOutcome(before: thing, shownAt: shownAt, result: result).outcome == want)
    }
}

@Test func theDoneRowIsComparedWithTheScanThatShowedTheThing() throws {
    // A done row older than the part that showed the repo is the row of an
    // earlier scan, so a thing that came back is not fixed by it.
    let thing = try before("repo|/r", kind: "repo", flaws: five)
    let after = try output(done: [doneJSON("repo|/r", at: "2026-11-16T09:30:00Z", kind: "repo")])
    #expect(checkOutcome(before: thing, shownAt: time("2026-11-16T09:45:00Z"), result: .output(after)).outcome == .leftList)
    #expect(checkOutcome(before: thing, shownAt: shownAt, result: .output(after)).outcome == .fixed)
}

@Test func checkWordsSayWhatTheSpecSays() {
    #expect(CheckWords.checking("Arc") == "Checking Arc…")
    #expect(CheckWords.fixed("Arc") == "Fixed. Arc has no known flaws now.")
    #expect(CheckWords.partly(fixed: 3, of: 5, still: 2) == "3 of 5 flaws fixed. 2 are still there:")
    #expect(CheckWords.notFixed(count: 5) == "None of the 5 flaws is fixed yet.")
    #expect(
        CheckWords.couldNotCheck(.dockerOff)
            == "Flare could not check this: Docker is not running. Start Docker, then check again.")
    #expect(CheckWords.leftList("Arc") == "Arc is no longer on the list.")
    #expect(CheckWords.imagesLeft(4) == "4 images still need action.")
    #expect(CheckWords.next == "Next")
}

@Test func checkWordsUseTheSingularWhereOneIsMeant() {
    // Builder words of R674.
    #expect(CheckWords.partly(fixed: 1, of: 1, still: 1) == "1 of 1 flaw fixed. 1 is still there:")
    #expect(CheckWords.partly(fixed: 1, of: 2, still: 1) == "1 of 2 flaws fixed. 1 is still there:")
    #expect(CheckWords.notFixed(count: 1) == "The flaw is not fixed yet.")
    #expect(CheckWords.imagesLeft(1) == "1 image still needs action.")
    #expect(CheckWords.imagesLeft(0) == nil)
    #expect(CheckWords.more(3) == "and 3 more")
    #expect(
        CheckWords.couldNotCheck(.busy)
            == "Flare could not check this: another scan is running. Check again in a minute.")
    #expect(
        CheckWords.couldNotCheck(.folderGone)
            == "Flare could not check this: its folder is not there. Connect it or choose it again, then check again.")
    #expect(
        CheckWords.couldNotCheck(.folderUnreadable)
            == "Flare could not check this: it cannot read its folder. Allow access, then check again.")
    #expect(CheckWords.couldNotCheck(.needsUpdate) == "Flare could not check this: Flare needs an update.")
    #expect(
        CheckWords.couldNotCheck(.other)
            == "Flare could not check this: the check did not finish. Check again later.")
}

// The red box of a result that is not fixed lists the flaws that are still
// there, as the box of a partly fixed result does, so a new flaw that the
// check found shows (owner decision of 2026-11-16, R674).
@Test func theBoxOfANotFixedResultListsTheFlawsStillThere() throws {
    let found = try output(things: [thingJSON("app|Arc", flaws: ["CVE-1", "CVE-2", "CVE-9"])]).things[0]
    let left = flawsStillThere(.notFixed(count: 3), thing: found)
    #expect(left.flaws.map(\.id) == ["CVE-1", "CVE-2", "CVE-9"])
    #expect(left.remaining == 3)
    let partly = flawsStillThere(.partly(fixed: 1, of: 3, still: ["CVE-2", "CVE-9"]), thing: found)
    #expect(partly.flaws.map(\.id) == ["CVE-2", "CVE-9"])
    #expect(partly.remaining == 2)
}

// The red box lists the most urgent flaws that remain and counts the rest
// (R695): the card lists 3 and sends the rest to Details, and the detail
// view lists 5, because its box sits in the pinned top, and its "and N
// more" opens the flaw page with all of them. A box with no flaw list has
// its headline only.
private let boxRows: [(String, Int, Int, CheckPlace, Int, String?)] = [
    ("the card with 7 still there", 7, 7, .card, 3, "and 4 more, in Details"),
    ("the card with 3 still there", 3, 3, .card, 3, nil),
    ("the detail view with 60 still there", 60, 60, .detail, 5, "and 55 more"),
    ("the detail view with 5 still there", 5, 5, .detail, 5, nil),
    ("a box with no flaw list", 0, 5, .card, 0, nil),
]

@Test(arguments: boxRows)
func theCheckBoxCapsItsFlaws(
    row: String, listed: Int, remaining: Int, place: CheckPlace, shown: Int, more: String?
) throws {
    let ids = (0..<listed).map { "CVE-\($0)" }
    let flaws = try output(things: [thingJSON("app|Arc", flaws: ids)]).things[0].flawList
    let got = StillThereBox.listing(flaws, remaining: remaining, place: place)
    #expect(got.shown.map(\.id) == Array(ids.prefix(shown)), "\(row)")
    #expect(got.more == more, "\(row)")
}

// Nothing turns with Reduce motion on (redesign global constraint): the
// "Check again" arrow says "Checking…" in words in that case.
@Suite struct CheckAgainLookTests {
    @Test(arguments: [
        (true, false, true, nil as String?, "checking"),
        (true, true, false, "Checking…", "checking with Reduce motion"),
        (false, false, false, nil as String?, "idle"),
        (false, true, false, nil as String?, "idle with Reduce motion"),
    ])
    func checkAgainNeverTurnsWithReduceMotion(
        checking: Bool, reduceMotion: Bool, turns: Bool, words: String?, row: String
    ) {
        let look = CheckAgainLook.of(checking: checking, reduceMotion: reduceMotion)
        #expect(look == CheckAgainLook(turns: turns, words: words), Comment(rawValue: row))
    }

    // The button of the detail view has its words (R695): while its check
    // runs it shows a spinner and "Checking…" in place, and with Reduce
    // motion on only the words, because a spinner turns.
    @Test(arguments: [
        (false, false, CheckAgainWordsLook(mark: .arrow, words: "Check again"), "idle"),
        (false, true, CheckAgainWordsLook(mark: .arrow, words: "Check again"), "idle with Reduce motion"),
        (true, false, CheckAgainWordsLook(mark: .spinner, words: "Checking…"), "checking"),
        (true, true, CheckAgainWordsLook(mark: .none, words: "Checking…"), "checking with Reduce motion"),
    ])
    func theCheckButtonWithWordsSaysCheckingInPlace(
        checking: Bool, reduceMotion: Bool, want: CheckAgainWordsLook, row: String
    ) {
        #expect(CheckAgainWordsLook.of(checking: checking, reduceMotion: reduceMotion) == want, Comment(rawValue: row))
    }
}
