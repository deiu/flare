import Foundation
import Testing

@testable import FlareKit

// The result of a "Check again" (check again plan, Task 4; R674): what the
// app says about one thing after a one-area scan. A wrong branch here says
// "Fixed" for a thing that Flare did not check, so each branch is a row.

/// A thing as the output after the check lists it. `flaws` are flaw IDs in
/// `flaw_list` order; `kind` decides the area.
private func thingJSON(
    _ id: String, kind: String = "app", flaws: [String] = [], keys: [String] = [], notChecked: String = "",
    version: String = "", updatedFrom: String = "", updatedAt: String = "", notSureFlaws: Set<String> = [],
    flawCount: Int? = nil
) -> String {
    let list = flaws.map {
        "{\"id\": \"\($0)\", \"title\": \"t\"\(notSureFlaws.contains($0) ? #", "not_sure": true"# : "")}"
    }.joined(separator: ", ")
    var update = ""
    if !version.isEmpty { update += #", "version": "\#(version)""# }
    if !updatedFrom.isEmpty { update += #", "updated_from": "\#(updatedFrom)""# }
    if !updatedAt.isEmpty { update += #", "updated_at": "\#(updatedAt)""# }
    let keyList = keys.map { "\"\($0)\"" }.joined(separator: ", ")
    let nc = notChecked.isEmpty ? "" : #", "not_checked": "\#(notChecked)""#
    return """
        {"id": "\(id)", "place": "mac", "kind": "\(kind)", "name": "Arc", "location": "", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"},
         "action": {"type": "update_app", "title": "Update Arc", "command": "", "steps": null},
         "actions": null, "flaws": \(flawCount ?? flaws.count), "critical": 0, "flaw_list": [\(list)],
         "finding_keys": [\(keyList)]\(nc)\(update)}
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
    Row(name: "a browser folder that macOS keeps Flare out of",
        things: [thingJSON("app|Arc", flaws: five)], done: [],
        check: checkBlock(area: "mac", notChecked: ["app|Arc": "browser_data_not_readable"]),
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
    // The builder words of the gone view (R734).
    #expect(CheckWords.fixedCount(.flaws(3), ago: "5 min ago") == "3 flaws fixed 5 min ago.")
    #expect(CheckWords.fixedCount(.findings(4), ago: nil) == "4 findings fixed.")
    #expect(CheckWords.fixedCount(nil, ago: "yesterday") == "Fixed yesterday.")
    #expect(CheckWords.fixedCount(nil, ago: nil) == nil)
    #expect(CheckWords.ignored("Arc") == "Arc is ignored.")
    #expect(CheckWords.notOnList("Arc") == "Arc is not on the list after the last scan.")
}

@Test func checkWordsUseTheSingularWhereOneIsMeant() {
    // Builder words of R674.
    #expect(CheckWords.partly(fixed: 1, of: 1, still: 1) == "1 of 1 flaw fixed. 1 is still there:")
    #expect(CheckWords.partly(fixed: 1, of: 2, still: 1) == "1 of 2 flaws fixed. 1 is still there:")
    #expect(CheckWords.notFixed(count: 1) == "The flaw is not fixed yet.")
    #expect(CheckWords.imagesLeft(1) == "1 image still needs action.")
    #expect(CheckWords.imagesLeft(0) == nil)
    #expect(CheckWords.more(3) == "and 3 more")
    #expect(CheckWords.fixedCount(.flaws(1), ago: "just now") == "1 flaw fixed just now.")
    #expect(CheckWords.fixedCount(.findings(1), ago: nil) == "1 finding fixed.")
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
}

// The engine writes the version of an updated thing, the version it was, the
// time of the update, and a doubt on a flaw. An older engine writes none.
@Test func anUpdatedThingDecodesItsVersionAndTime() throws {
    let updated = try output(things: [
        thingJSON(
            "app|Arc", flaws: ["CVE-1", "CVE-2"], version: "3.31.15", updatedFrom: "3.31.14",
            updatedAt: "2026-11-16T08:48:00Z", notSureFlaws: ["CVE-2"])
    ]).things[0]
    #expect(updated.version == "3.31.15")
    #expect(updated.updatedFrom == "3.31.14")
    #expect(updated.updatedAt == time("2026-11-16T08:48:00Z"))
    #expect(updated.flawList.map(\.notSure) == [false, true])

    let plain = try output(things: [thingJSON("app|Arc", flaws: ["CVE-1"])]).things[0]
    #expect(plain.version == "")
    #expect(plain.updatedFrom == "")
    #expect(plain.updatedAt == nil)
    #expect(plain.flawList.map(\.notSure) == [false])
}

@Test func theUpdateWordsSayWhatTheSpecSays() {
    #expect(CheckWords.updated(version: "3.31.15", ago: "12 min ago") == "Updated to 3.31.15 12 min ago")
    #expect(CheckWords.stillOpen(fixed: 0, of: 2, still: 2, sure: false) == "2 flaws may still be open:")
    #expect(CheckWords.stillOpen(fixed: 0, of: 1, still: 1, sure: true) == "1 flaw is still open:")
    #expect(CheckWords.stillOpen(fixed: 0, of: 2, still: 2, sure: true) == "2 flaws are still open:")
    #expect(
        CheckWords.stillOpen(fixed: 1, of: 3, still: 2, sure: false)
            == "1 of 3 flaws fixed. 2 may still be open:")
    #expect(CheckWords.stillOpen(fixed: 1, of: 1, still: 1, sure: true).hasPrefix("1 of 1 flaw fixed."))
}

private let updateNow = time("2026-11-16T09:00:00Z")
private let updatedAtText = "2026-11-16T08:48:00Z"

private func updatedThing(
    version: String = "3.31.15", at: String = updatedAtText, flaws: [String] = ["CVE-1", "CVE-2"],
    notSureFlaws: Set<String> = [], flawCount: Int? = nil
) throws -> Thing {
    try output(things: [
        thingJSON("app|Arc", flaws: flaws, version: version, updatedAt: at, notSureFlaws: notSureFlaws,
                  flawCount: flawCount)
    ]).things[0]
}

@Test func anUpdateNoteShowsOnlyForAnUpdatedThingThatStillHasFlaws() throws {
    let plain = try output(things: [thingJSON("app|Arc", flaws: ["CVE-1"])]).things[0]
    #expect(updateNote(plain, outcome: nil, now: updateNow) == nil)
    #expect(updateNote(try updatedThing(version: ""), outcome: nil, now: updateNow) == nil)

    let thing = try updatedThing()
    #expect(updateNote(thing, outcome: .fixed, now: updateNow) == nil)
    #expect(updateNote(thing, outcome: .leftList, now: updateNow) == nil)
    #expect(updateNote(thing, outcome: .couldNotCheck(.busy), now: updateNow) == nil)

    let title = "Updated to 3.31.15 12 min ago"
    let none = try #require(updateNote(thing, outcome: nil, now: updateNow))
    #expect(none.title == title)
    #expect(none.headline == "2 flaws are still open:")
    let notFixed = try #require(updateNote(thing, outcome: .notFixed(count: 2), now: updateNow))
    #expect(notFixed.headline == "2 flaws are still open:")
    let partly = try #require(
        updateNote(thing, outcome: .partly(fixed: 1, of: 3, still: ["CVE-1", "CVE-2"]), now: updateNow))
    #expect(partly.headline == "1 of 3 flaws fixed. 2 are still open:")
}

/// A thing with no update, built from `count` flaws; `unsure` marks all of
/// them not sure.
private func plainThing(count: Int, unsure: Bool, listed: Bool = true) throws -> Thing {
    let ids = listed ? (1...count).map { "CVE-\($0)" } : []
    return try output(things: [
        thingJSON("app|Arc", flaws: ids, notSureFlaws: unsure ? Set(ids) : [], flawCount: count)
    ]).things[0]
}

@Test(arguments: [
    ("not fixed, in doubt", CheckOutcome.notFixed(count: 14), 14, true, true, "14 flaws may still be open:"),
    (
        "partly, in doubt", CheckOutcome.partly(fixed: 2, of: 16, still: (1...14).map { "CVE-\($0)" }), 14, true, true,
        "2 of 16 flaws fixed. 14 may still be open:"
    ),
    ("no list", CheckOutcome.notFixed(count: 2), 2, true, false, "2 flaws may still be open:"),
    ("not fixed, sure", CheckOutcome.notFixed(count: 14), 14, false, true, nil),
    ("partly, sure", CheckOutcome.partly(fixed: 2, of: 16, still: (1...14).map { "CVE-\($0)" }), 14, false, true, nil),
    ("no check", nil, 14, true, true, nil),
])
func aDoubtfulResultWithNoUpdateGetsANoteWithNoTitle(
    _ name: String, outcome: CheckOutcome?, count: Int, unsure: Bool, listed: Bool, headline: String?
) throws {
    let thing = try plainThing(count: count, unsure: unsure, listed: listed)
    let note = updateNote(thing, outcome: outcome, now: updateNow)
    #expect(note?.headline == headline, Comment(rawValue: name))
    if let note {
        #expect(note.title == nil)
        #expect(!note.sure)
    }
}

@Test func anUpdateNoteIsSureOnlyWhenNoFlawIsNotSure() throws {
    let doubtful = try updatedThing(flaws: ["CVE-1", "CVE-2", "CVE-3"], notSureFlaws: ["CVE-2"])
    let note = try #require(updateNote(doubtful, outcome: nil, now: updateNow))
    #expect(note.headline == "3 flaws may still be open:")
    #expect(!note.sure)

    let sure = try #require(updateNote(try updatedThing(), outcome: nil, now: updateNow))
    #expect(sure.sure)

    // With no flaw list there is no proof, so the count is not sure.
    let noList = try updatedThing(flaws: [], flawCount: 2)
    let counted = try #require(updateNote(noList, outcome: nil, now: updateNow))
    #expect(counted.headline == "2 flaws may still be open:")
    #expect(!counted.sure)
}
