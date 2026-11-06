import Foundation
import Testing

@testable import FlareKit

// The Health page (app stages 3 and 4 plan, Task 18; ruling R196) shows what
// the engine output says about the scan itself: the failed areas, every
// error line and the inputs that Flare did not check, grouped by reason.
// Outputs are built from JSON, so each test shows only the fields that it is
// about, and the decode of an unknown reason code is part of the test.

/// healthOutput is an output with the given health fields and no things.
/// It goes through JSONSerialization, so an error line with quotes or a
/// path with spaces reaches the decode as the engine would write it.
private func healthOutput(
    failedAreas: [String] = [], errors: [String] = [], notChecked: [[String: String]] = [],
    texts: [String: String] = [:], feedGenerated: String? = nil, stale: [String: String] = [:]
) throws -> ScanOutput {
    var json: [String: Any] = [
        "schema": 3, "generated": "2026-11-04T12:00:00Z", "things": [],
        "failed_areas": failedAreas, "errors": errors, "not_checked": notChecked, "texts": texts,
        "stale": stale,
    ]
    if let feedGenerated {
        json["feed_generated"] = feedGenerated
    }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

/// entry is one not checked input as the engine writes it.
private func entry(_ name: String, _ reason: String, location: String = "/Applications") -> [String: String] {
    ["kind": "app", "name": name, "version": "1.0", "location": location, "reason": reason]
}

@Test func healthListsEveryErrorLineAsWritten() throws {
    // The lines name the file and the cause in the engine's words; the page
    // keeps their order, their duplicates and every character.
    let lines = [
        #"code: /Users/me/dev/my app/package-lock.json: unexpected end of JSON input"#,
        #"docker: image "web:latest": manifest unknown"#,
        #"code: /Users/me/dev/my app/package-lock.json: unexpected end of JSON input"#,
        #"mac: /Applications/Odd App.app/Contents/Info.plist: not a property list"#,
    ]
    let page = healthPage(try healthOutput(errors: lines))
    #expect(page.errors == lines)
    #expect(!page.isClear)
}

@Test func notCheckedEntriesAreGroupedByReasonWithTheirSentence() throws {
    let output = try healthOutput(
        notChecked: [
            entry("com.example.one", "not_in_mapping"),
            entry("web:latest", "docker_not_running", location: "docker"),
            entry("com.example.two", "not_in_mapping"),
        ],
        texts: [
            "not_in_mapping": "Flare does not know this app.",
            "docker_not_running": "Docker was not running.",
        ])
    let page = healthPage(output)
    // One group per code, in the order in which the engine first gives it,
    // and each group keeps its items in the engine's order.
    #expect(page.notChecked.map(\.reason) == ["not_in_mapping", "docker_not_running"])
    #expect(page.notChecked.map(\.sentence) == ["Flare does not know this app.", "Docker was not running."])
    #expect(page.notChecked.map(\.known) == [true, true])
    #expect(page.notChecked[0].items.map(\.name) == ["com.example.one", "com.example.two"])
    #expect(page.notChecked[1].items == [output.notChecked[1]])
    #expect(!page.isClear)
}

@Test func aReasonWithoutASentenceGetsTheGeneralOne() throws {
    // A code that this app has never seen, from a newer engine: the output
    // still decodes, and the group shows with the general sentence.
    let output = try healthOutput(
        notChecked: [entry("/Users/me/gone", "folder_not_found", location: "/Users/me/gone")],
        texts: ["not_in_mapping": "Flare does not know this app."])
    let page = healthPage(output)
    #expect(page.notChecked.map(\.reason) == ["folder_not_found"])
    #expect(page.notChecked.map(\.sentence) == [HealthPage.generalSentence])
    #expect(page.notChecked.map(\.known) == [false])
    #expect(page.notChecked[0].items.map(\.location) == ["/Users/me/gone"])
}

@Test(arguments: [
    ("mac", "Apps and tools"),
    ("code", "Code"),
    ("docker", "Docker"),
    // An area that a later engine adds still shows, by its code.
    ("printers", "printers"),
])
func aFailedAreaIsNamed(area: String, name: String) throws {
    let page = healthPage(try healthOutput(failedAreas: [area]))
    #expect(page.failedAreas == [name])
    #expect(!page.isClear)
}

@Test func aCleanScanIsClear() throws {
    let output = try healthOutput(feedGenerated: "2026-11-03T01:00:00Z")
    let page = healthPage(output)
    #expect(page.isClear)
    #expect(page.lastScan == output.generated)
    #expect(page.feedGenerated == output.feedGenerated)
}

@Test func noOutputYetSaysSo() {
    // Before the first output, the page knows nothing: it must not say that
    // Flare checked everything.
    let page = healthPage(nil)
    #expect(page.lastScan == nil)
    #expect(!page.isClear)
}

// The age of the data turns warm on the Health page at the same age as the
// footer warning of the popover, so the two never disagree.
@Test(arguments: [
    ("unknown age", nil, false),
    ("two days", 2.0, false),
    ("just over three days", 3.1, true),
    ("ten days", 10.0, true),
] as [(String, Double?, Bool)])
func oldDataIsMarkedAsTheFooterMarksIt(name: String, days: Double?, stale: Bool) {
    let now = Date(timeIntervalSince1970: 1_793_000_000)
    let feed = days.map { now.addingTimeInterval(-$0 * 86_400) }
    #expect(feedAge(feed, now: now).stale == stale, "\(name)")
}

@Test func aShardThatASyncCouldNotUpdateIsNotClear() throws {
    // The engine counts a scan with stale shards as not complete: their
    // records may be old, so a finding may be missing (doubt-means-not-sure).
    let output = try healthOutput(stale: ["npm": "download failed: timeout", "Go": "bad hash"])
    let page = healthPage(output)
    #expect(page.stale == [
        HealthPage.Shard(name: "Go", reason: "bad hash"),
        HealthPage.Shard(name: "npm", reason: "download failed: timeout"),
    ])
    #expect(!page.isClear)
}

// The tab says "Flare checked everything that it can check." only when
// nothing that Flare knows says otherwise: not after a scan that failed,
// not with old or stale data, and not before an output.
@Test(arguments: [
    ("a clean scan with fresh data", "clean", nil, true),
    ("a later scan failed", "clean", "The scan stopped.", false),
    ("the data is old", "old feed", nil, false),
    ("a shard is stale", "stale", nil, false),
    ("no output", "none", nil, false),
] as [(String, String, String?, Bool)])
func theClearLineShowsOnlyWhenAllIsWell(name: String, output: String, footerError: String?, shows: Bool) throws {
    let generated = try healthOutput().generated
    let now = generated.addingTimeInterval(3_600)
    let page: HealthPage
    switch output {
    case "clean": page = healthPage(try healthOutput(feedGenerated: "2026-11-04T01:00:00Z"))
    case "old feed": page = healthPage(try healthOutput(feedGenerated: "2026-10-30T01:00:00Z"))
    case "stale": page = healthPage(try healthOutput(feedGenerated: "2026-11-04T01:00:00Z", stale: ["npm": "x"]))
    default: page = healthPage(nil)
    }
    #expect(showsClearLine(page: page, footerError: footerError, now: now) == shows, "\(name)")
}

// Before an output, the tab says only what Flare knows (as the popover's
// firstScanMessage, ruling R170): an engine that this app cannot read, no
// scan that ever finished on this Mac, or no result yet.
@Test(arguments: [
    ("the engine output needs an update", Screen.State.needsUpdate, false, HealthPage.updateWords),
    ("the engine has no saved scan", .firstScan, true, HealthPage.noScanWords),
    ("Flare does not know yet", .firstScan, false, HealthPage.noResultWords),
] as [(String, Screen.State, Bool, String)])
func withNoOutputTheTabSaysWhatFlareKnows(name: String, state: Screen.State, noSavedScan: Bool, words: String) {
    var screen = Screen.initial
    screen.state = state
    screen.noSavedScan = noSavedScan
    #expect(noOutputWords(screen) == words, "\(name)")
}
