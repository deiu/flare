import Foundation
import Testing

@testable import FlareKit

// The small decisions inside the views: which glyph a thing gets, what its
// row says, how the header says the age of the last scan, and what the main
// view says before the first result. The look itself is checked in the
// render tests.

private func thing(kind: String = "app", name: String, title: String) throws -> Thing {
    let json = """
        {"id": "x", "place": "mac", "kind": "\(kind)", "name": "\(name)", "location": "", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "update_app", "title": "\(title)"},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// A kind that a newer engine adds must still show, with the app window glyph
// (Review Focus 5). Every app has the kind "app", so a browser is told apart
// by its name only.
@Test(arguments: [
    ("macos", "macOS", Glyph.laptop),
    ("safari", "Safari", .compass),
    ("app", "Google Chrome", .globe),
    ("app", "Firefox Developer Edition", .globe),
    ("app", "Notes", .appWindow),
    ("homebrew", "Homebrew", .cup),
    ("runtime", "node 16", .terminal),
    ("extension", "Prettier", .puzzle),
    ("image", "postgres:16", .box),
    ("repo", "web", .folder),
    ("widget", "Something new", .appWindow),
])
func eachKindGetsItsGlyph(kind: String, name: String, want: Glyph) {
    #expect(Glyph.of(kind: kind, name: name) == want)
}

// The row says what to do. The name leads only when the action title does not
// already hold it, as board D does for a repo ("photo-tool · Upgrade Pillow").
@Test(arguments: [
    ("python 3.9", "Upgrade to a supported major (3.12.6)", "python 3.9"),
    ("code-malicious", "Remove evil-pkg", "code-malicious"),
    ("Homebrew", "Upgrade Homebrew packages", nil),
    ("app", "Update the dependencies of App", nil),
    ("web", "Update website", "web"),
] as [(String, String, String?)])
func theRowNamesTheThingOnlyWhenTheTitleDoesNot(name: String, title: String, lead: String?) throws {
    let parts = rowTitle(try thing(name: name, title: title))
    #expect(parts.lead == lead)
    #expect(parts.title == title)
}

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

// Before the first result, the main view says that the first scan runs. Once
// a first scan failed or met the lock, that is no longer true, so it says the
// scan could not finish (ruling R135). The sentences are the contract here.
@MainActor
@Test(arguments: [
    (nil, "Flare is checking your Mac for the first time.", nil),
    ("boom", "Flare could not finish its first scan.", "Press Scan now, or Flare tries again later."),
] as [(String?, String, String?)])
func theFirstScanMessageSaysWhenTheFirstScanFailed(error: String?, title: String, line: String?) {
    let presenter = Presenter()
    if let error { presenter.apply(.failed(error), now: scan) }
    let message = firstScanMessage(presenter.screen)
    #expect(message.title == title)
    #expect(message.line == line)
}

// A monorepo with 24 lock folders opens only its most urgent folder; the
// others fold under "N more folders", and a folded folder opens on click
// (repo fix plan design, section 3; review focus 1). Only one folder is open
// at a time, so the plan of a big monorepo never fills the popover.
@Test(arguments: [
    ("one folder", 1, false, nil, [0], 0, nil),
    ("two folders", 2, false, nil, [0], 0, "1 more folder"),
    ("24 folders", 24, false, nil, [0], 0, "23 more folders"),
    ("24 folders after N more folders", 24, true, nil, Array(0..<24), 0, nil),
    ("a folded folder opens on click", 24, true, 5, Array(0..<24), 5, nil),
] as [(String, Int, Bool, Int?, [Int], Int, String?)])
func aRepoWithManyFoldersOpensOnlyTheFirst(
    name: String, count: Int, pressMore: Bool, click: Int?, shown: [Int], open: Int, more: String?
) {
    var folding = PlanFolding()
    if pressMore { folding.showAll() }
    if let click { folding.select(click) }
    #expect(Array(folding.shown(count: count)) == shown, "\(name)")
    #expect(folding.open == open, "\(name)")
    #expect(folding.moreWords(count: count) == more, "\(name)")
}
