import Foundation
import Testing

@testable import FlareKit

// The decisions of the detail view and its flaw list: which open button a
// thing gets, the counts line, the fixed version words and which links may
// open. The look is checked in the render tests.

/// thing makes a thing with the fields that these tests change; `extra`
/// adds raw JSON fields such as counts or the note.
private func thing(
    kind: String = "app", name: String = "Example", location: String = "/Applications/Example.app",
    effort: String = "update", title: String = "Update Example to 3.0.0", flaws: Int = 1, critical: Int = 0,
    extra: String = ""
) throws -> Thing {
    let json = """
        {"id": "x", "place": "mac", "kind": "\(kind)", "name": "\(name)", "location": "\(location)",
         "when": "today", "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "\(effort)", "label": "words"}, "action": {"type": "update_app", "title": "\(title)"},
         "flaws": \(flaws), "critical": \(critical)\(extra)}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// The app path is one that no Mac has, and `exists` stands in for the
// disk: URL(fileURLWithPath:) without isDirectory asks the disk whether the
// path is a folder, so a real path would make the test depend on this Mac.
@Test(arguments: [
    ("an app that is there", "app", "/Applications/Example Thing.app", "update", true,
     OpenTarget.app(label: "Open Example Thing", url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true))),
    ("an app that waits for a relaunch", "app", "/Applications/Example Thing.app", "relaunch", true,
     .app(label: "Switch to Example Thing", url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true))),
    ("a host browser to check", "app", "/Applications/Example Thing.app", "check_update", true,
     .app(label: "Open Example Thing", url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true))),
    ("an app that is gone", "app", "/Applications/Example Thing.app", "update", false, nil),
    ("an app path that is not a bundle", "app", "/Applications/Example Thing.app/Contents/MacOS/Cursor", "update", true, nil),
    ("an app with no path", "app", "", "update", true, nil),
    ("macOS", "macos", "", "restart", false, .softwareUpdate),
    ("Safari", "safari", "/Applications/Safari.app", "update", false, .softwareUpdate),
    ("a repo", "repo", "/tmp/web", "code_change", true, nil),
    ("Homebrew", "homebrew", "", "one_command", true, nil),
    ("a runtime", "runtime", "/usr/local/bin/node", "update", true, nil),
] as [(String, String, String, String, Bool, OpenTarget?)])
func eachThingGetsItsOpenButton(
    name: String, kind: String, location: String, effort: String, exists: Bool, want: OpenTarget?
) throws {
    let t = try thing(kind: kind, name: "Example Thing", location: location, effort: effort)
    #expect(openTarget(for: t, exists: { _ in exists }) == want, "\(name)")
}

// The counts line names only the counts that are not zero, the most urgent
// first; only the part of the flaws used in real attacks is warm red. The
// words are the contract here: they are what the person reads.
@Test(arguments: [
    ("levels only", 8, 0, #", "counts": {"exploited": 0, "likely": 0, "critical": 0, "high": 3, "medium": 5, "low": 0, "unknown": 0}"#,
     "8 flaws", [CountsPart(words: "3 high", urgent: false), CountsPart(words: "5 medium", urgent: false)]),
    ("every part", 10, 1, #", "counts": {"exploited": 2, "likely": 1, "critical": 1, "high": 2, "medium": 3, "low": 3, "unknown": 1}"#,
     "10 flaws", [
        CountsPart(words: "2 used in real attacks", urgent: true), CountsPart(words: "1 likely to be used soon", urgent: false),
        CountsPart(words: "1 critical", urgent: false), CountsPart(words: "2 high", urgent: false),
        CountsPart(words: "3 medium", urgent: false), CountsPart(words: "3 low", urgent: false),
        CountsPart(words: "1 not rated", urgent: false),
     ]),
    ("one flaw", 1, 0, #", "counts": {"exploited": 0, "likely": 0, "critical": 0, "high": 0, "medium": 0, "low": 1, "unknown": 0}"#,
     "1 flaw", [CountsPart(words: "1 low", urgent: false)]),
    ("an older engine with no counts", 583, 64, "", "583 flaws", [CountsPart(words: "64 critical", urgent: false)]),
] as [(String, Int, Int, String, String, [CountsPart])])
func theCountsLineNamesTheCountsThatAreNotZero(
    name: String, flaws: Int, critical: Int, extra: String, total: String, parts: [CountsPart]
) throws {
    let line = countsLine(try thing(flaws: flaws, critical: critical, extra: extra))
    #expect(line.total == total, "\(name)")
    #expect(line.parts == parts, "\(name)")
}

/// The note as engineNote writes it for a Chromium or a Gecko host.
private func note(engine: String, upstream: String) -> String {
    #", "note": "Example uses \#(engine) 155.0.8059.80. \#(upstream) has fixes up to 157.0.8103.38. Example may already have some of these fixes.""#
}

// On a host browser the fixed version of a flaw is a version of the
// upstream browser, so the words name it; elsewhere the version is the
// thing's own.
@Test(arguments: [
    ("a Chromium host", note(engine: "Chromium", upstream: "Chrome"), "157.0.8103.38", "Fixed in Chrome 157.0.8103.38"),
    ("a Gecko host", note(engine: "Gecko", upstream: "Firefox"), "140.0", "Fixed in Firefox 140.0"),
    ("an app with no note", "", "3.0.0", "Fixed in 3.0.0"),
    ("a host with no fix", note(engine: "Chromium", upstream: "Chrome"), "", "No fix yet"),
    ("no fix", "", "", "No fix yet"),
] as [(String, String, String, String)])
func theFixedVersionNamesTheBrowserOfAHost(name: String, extra: String, fixed: String, want: String) throws {
    let t = try thing(effort: "check_update", title: "Check Example for an update", extra: extra)
    #expect(fixedWords(fixed, engine: hostEngine(t)) == want, "\(name)")
}

// Only a web link opens: a record could hold a link of another scheme that
// opens a program on the Mac.
@Test(arguments: [
    ("https", "https://github.com/advisories/GHSA-35jh-r3h4-6jhm", true),
    ("http", "http://example.com/advisory", true),
    ("upper case scheme", "HTTPS://example.com/advisory", true),
    ("a file", "file:///etc/passwd", false),
    ("a program scheme with a host", "vscode://vscode.git/clone?url=x", false),
    ("an app scheme", "x-apple.systempreferences:com.apple.preference.security", false),
    ("javascript", "javascript:alert(1)", false),
    ("no host", "https://", false),
    ("empty", "", false),
] as [(String, String, Bool)])
func onlyWebLinksOpen(name: String, text: String, opens: Bool) {
    #expect((webLink(text) != nil) == opens, "\(name)")
}
