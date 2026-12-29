import Foundation
import Testing

@testable import FlareKit

// The words of the scan in the popover: the age of the last scan, the
// first-scan block, the all clear block and the quiet row while Flare
// checks no code.

private let scan = Date(timeIntervalSince1970: 1_793_000_000)

@Test(arguments: [
    (30.0, "just now"),
    (60, "1 min ago"),
    (59 * 60, "59 min ago"),
    (3_600, "1 hour ago"),
    (23 * 3_600, "23 hours ago"),
    (24 * 3_600, "yesterday"),
    (3 * 86_400, "3 days ago"),
    (-120, "just now"),
] as [(TimeInterval, String)])
func theHeaderSaysTheAgeOfTheLastScan(age: TimeInterval, want: String) {
    #expect(checkedAgo(scan, now: scan.addingTimeInterval(age)) == want)
}

// Before the first result, the main view says that a scan runs. It says
// "for the first time" only when `flare-engine last` said that no scan has
// finished; when `last` failed or has not answered, Flare does not know.
// Once that scan failed or met the lock, "checking" is no longer true, so it
// says the scan could not finish (ruling R135). The sentences are the
// contract here.
@MainActor
@Test(arguments: [
    ("no saved scan", nil, "Flare is checking your Mac for the first time.", nil),
    ("last failed", nil, "Flare is checking your Mac.", nil),
    ("last has not answered", nil, "Flare is checking your Mac.", nil),
    ("no saved scan", "boom", "Flare could not finish its first scan.", "Click the arrow at the top, or Flare tries again later."),
    ("last failed", "boom", "Flare could not finish its scan.", "Click the arrow at the top, or Flare tries again later."),
    ("last has not answered", "boom", "Flare could not finish its scan.", "Click the arrow at the top, or Flare tries again later."),
] as [(String, String?, String, String?)])
func theFirstScanMessageSaysOnlyWhatFlareKnows(last: String, error: String?, title: String, line: String?) {
    let presenter = Presenter()
    switch last {
    case "no saved scan": presenter.applySaved(.noSavedScan, now: scan)
    case "last failed": presenter.applySaved(.failed, now: scan)
    default: break
    }
    if let error { presenter.apply(.failed(error), now: scan) }
    let message = firstScanMessage(presenter.screen)
    #expect(message.title == title, "\(last)")
    #expect(message.line == line, "\(last)")
}

// The ring in the tile of the first-scan block turns only while a scan runs
// and has not failed: after a failed scan the words say that Flare could not
// finish, so nothing turns, also while a retry runs. With Reduce motion the
// tile keeps the still magnifying glass (R784).
@MainActor
@Test(arguments: [
    ("scanning", true, false, false, true),
    ("scanning with Reduce motion", true, false, true, false),
    ("scanning after a failed scan", true, true, false, false),
    ("not scanning", false, false, false, false),
] as [(String, Bool, Bool, Bool, Bool)])
func theFirstScanTileTurnsOnlyWhileTheScanRuns(
    name: String, scanning: Bool, failed: Bool, reduceMotion: Bool, turns: Bool
) {
    let presenter = Presenter()
    if failed { presenter.apply(.failed("boom"), now: scan) }
    if scanning { presenter.scanStarted() }
    #expect(firstScanTileTurns(presenter.screen, reduceMotion: reduceMotion) == turns, "\(name)")
}

// The quiet row "Flare checks no code yet." shows only where the main view
// lists results, and only after a read of the settings that worked found no
// folder (welcome design, section 8). Before a read the list is unknown, so
// the row must not say that Flare checks no code.
@Test(arguments: [
    (Screen.State.allClear, true, [String](), true),
    (.things, true, [], true),
    (.things, true, ["/dev"], false),
    (.things, false, [], false),
    (.firstScan, true, [], false),
    (.needsUpdate, true, [], false),
])
func theNoCodeRowShowsOnlyAfterAReadFoundNoFolder(state: Screen.State, read: Bool, folders: [String], want: Bool) {
    #expect(showsNoCodeRow(state: state, hasRead: read, folders: folders) == want)
}

// The all clear block says "up to date" for code only while Flare checks
// code: with no code folder the quiet row under it says that Flare checks
// no code, so the block speaks of the Mac only (welcome design, section 8,
// R746). With ignored things it never says "up to date" (R549). The
// sentences are the block's contract, as spec 8 words them.
@Test(arguments: [
    ("folders, nothing ignored", 0, false, "Nothing to do",
     "Your Mac and code are up to date as far as Flare can see." as String?),
    ("no folder, nothing ignored", 0, true, "Nothing to do on your Mac",
     "Your Mac is up to date as far as Flare can see."),
    ("folders, some ignored", 2, false, "Nothing to fix", nil),
    ("no folder, some ignored", 2, true, "Nothing to fix", nil),
] as [(String, Int, Bool, String, String?)])
func theAllClearWordsSpeakOfCodeOnlyWhileFlareChecksCode(
    row: String, ignored: Int, noCodeFolders: Bool, title: String, line: String?
) {
    let words = allClearWords(ignoredCount: ignored, noCodeFolders: noCodeFolders)
    #expect(words.title == title, "\(row)")
    #expect(words.line == line, "\(row)")
}

// The illustration of the all clear block shows a shield with a check mark,
// so it shows only when nothing is ignored; with ignored updates the title
// is "Nothing to fix" and the flare takes its place (DESIGN principle 3).
@Test(arguments: [
    ("nothing ignored", 0, true),
    ("one ignored", 1, false),
    ("many ignored", 12, false),
] as [(String, Int, Bool)])
func theAllClearArtShowsOnlyWithNothingIgnored(row: String, ignored: Int, art: Bool) {
    #expect(allClearShowsArt(ignoredCount: ignored) == art, "\(row)")
}

// "Fixed lately" in the all clear list (M11): each thing that a scan found
// done once, by its newest row, newest first, with "Fixed <when>" only when
// the time is the time of the fix; a row of a dry scan that no scan recorded
// has no time line (R723).
@Test func fixedLatelyListsEachDoneThingOnceNewestFirst() throws {
    func row(_ id: String, _ at: String, dry: Bool = false) -> [String: Any] {
        ["id": id, "name": "Example \(id)", "place": "mac", "kind": "app", "when": "today", "done_at": at,
         "finding_count": 1, "not_recorded": dry]
    }
    let output = try decodeScanOutput(
        JSONSerialization.data(withJSONObject: [
            "schema": 4, "generated": "2026-11-28T10:00:00Z", "things": [[String: Any]](),
            "done": [
                row("a", "2026-11-28T07:00:00Z"),
                row("b", "2026-11-28T09:58:00Z"),
                row("a", "2026-11-28T08:00:00Z"),
                row("c", "2026-11-28T09:00:00Z", dry: true),
            ],
        ] as [String: Any]))
    let rows = fixedLately(output.done, now: output.generated)
    #expect(rows.map(\.id) == ["b", "c", "a"])
    #expect(rows.map(\.words) == ["Fixed 2 min ago", nil, "Fixed 2 hours ago"])
    #expect(fixedLately([], now: output.generated).isEmpty)
}

/// areaOutput gives an all clear output whose scan ran at `scan`, with the
/// code area checked `codeAge` seconds later (a check of one area, R671),
/// and the failed areas, not checked reasons and error lines of a row. A
/// `check` gives the block of a "Check again" of that area, with its errors.
private func areaOutput(
    failed: [String] = [], notChecked: [String] = [], errors: [String] = [], codeAge: TimeInterval = 0,
    check: (area: String, errors: [String])? = nil, dockerNotInstalled: Bool = false
) throws -> ScanOutput {
    let format = ISO8601DateFormatter()
    var body: [String: Any] = [
        "schema": 4, "generated": format.string(from: scan), "things": [[String: Any]](),
        "failed_areas": failed, "errors": errors, "docker_not_installed": dockerNotInstalled,
        "not_checked": notChecked.map { ["kind": "image", "name": "Docker", "location": "", "reason": $0] },
        "area_scans": [
            "mac": format.string(from: scan), "code": format.string(from: scan.addingTimeInterval(codeAge)),
            "docker": format.string(from: scan),
        ],
    ]
    if let check {
        body["check"] = ["area": check.area, "errors": check.errors, "not_checked": [String: String](), "feed_seq": 0]
    }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

// "Checked" in the all clear list names only the areas that Flare is sure it
// checked (DESIGN principle 3). The Mac shows unless its area or one of its
// scanners failed as a whole. The code shows only with a known folder count
// above zero, no failed area, and a scan that read code (no `no_code_folders`
// entry, which the last scan gives while the scan of a first folder runs).
// Docker shows only when Docker answered: no failed area, no entry that says
// Docker did not run, and no error line of the area, in the last scan or in a
// "Check again" of the area, whose errors the merged output keeps apart.
@Test(arguments: [
    ("all three areas", [String](), [String](), [String](), 2 as Int?, [ScanArea.mac, .code, .docker]),
    ("no folder in the settings", [], [], [], 0, [.mac, .docker]),
    ("settings not read yet", [], [], [], nil, [.mac, .docker]),
    ("a folder added after a scan with none", [], ["no_code_folders"], [], 1, [.mac, .docker]),
    ("Docker not running", [], ["docker_not_running"], [], 2, [.mac, .code]),
    ("Docker area failed", ["docker"], [], [], 2, [.mac, .code]),
    ("Docker could not be reached", [], [], ["docker: images: connection refused"], 2, [.mac, .code]),
    ("an error line of the code area keeps Docker", [], [], ["code: /r/web/package-lock.json: bad"], 2,
     [.mac, .code, .docker]),
    ("code area failed", ["code"], [], [], 2, [.mac, .docker]),
    ("mac area failed", ["mac"], [], [], 2, [.code, .docker]),
    ("a Mac scanner failed as a whole", [], [], ["mac: homebrew: no Cellar"], 2, [.code, .docker]),
    ("an error line of one Mac input keeps the Mac", [], [], ["mac: /Applications/X.app: bad plist"], 2,
     [.mac, .code, .docker]),
] as [(String, [String], [String], [String], Int?, [ScanArea])])
func checkedNamesOnlyTheAreasThatFlareChecked(
    row: String, failed: [String], notChecked: [String], errors: [String], folders: Int?, want: [ScanArea]
) throws {
    let output = try areaOutput(failed: failed, notChecked: notChecked, errors: errors)
    #expect(checkedAreas(output, codeFolders: folders, now: scan).map(\.area) == want, "\(row)")
}

// A Mac with no Docker gets no entry that Docker did not run, so only the
// engine's docker_not_installed keeps Docker out of what Flare checked.
@Test func noDockerOnTheMacLeavesDockerOutOfChecked() throws {
    let output = try areaOutput(dockerNotInstalled: true)
    #expect(checkedAreas(output, codeFolders: 2, now: scan).map(\.area) == [.mac, .code])
}

// A "Check again" of Docker that met an error hides the Docker line, though
// the merged output keeps the clean error lines of the last whole scan; an
// error of a check of another area does not hide it.
@Test(arguments: [
    ("a check of Docker with an error", "docker", [ScanArea.mac, .code]),
    ("a check of the code with a Docker-like error", "code", [ScanArea.mac, .code, .docker]),
] as [(String, String, [ScanArea])])
func aCheckThatMetADockerErrorHidesTheDockerLine(row: String, area: String, want: [ScanArea]) throws {
    let output = try areaOutput(check: (area, ["docker: images: list failed"]))
    #expect(checkedAreas(output, codeFolders: 2, now: scan).map(\.area) == want, "\(row)")
}

// Each line of "Checked" gives the age of its own area, because a check of
// one area moves only that area's time (R671).
@Test func eachCheckedLineGivesTheAgeOfItsOwnArea() throws {
    let output = try areaOutput(codeAge: 50 * 60)
    let now = scan.addingTimeInterval(60 * 60)
    let words = Dictionary(
        uniqueKeysWithValues: checkedAreas(output, codeFolders: 1, now: now).map { ($0.area, $0.words) })
    #expect(words == [.mac: "1 hour ago", .code: "10 min ago", .docker: "1 hour ago"])
}
