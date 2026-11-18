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
    ("an app from the App Store", "app", "/Applications/Example Thing.app", "app_store", true,
     .appStore(label: "Open Example Thing in the App Store", path: "/Applications/Example Thing.app")),
    ("an app from the App Store that is gone", "app", "/Applications/Example Thing.app", "app_store", false, nil),
    ("an app that is gone", "app", "/Applications/Example Thing.app", "update", false, nil),
    ("an app path that is not a bundle", "app", "/Applications/Example Thing.app/Contents/MacOS/Cursor", "update", true, nil),
    ("an app with no path", "app", "", "update", true, nil),
    ("macOS", "macos", "", "restart", false, .softwareUpdate),
    ("Safari", "safari", "/Applications/Safari.app", "update", false, .softwareUpdate),
    ("a repo", "repo", "/tmp/web", "code_change", true, nil),
    ("Homebrew", "homebrew", "", "one_command", true, nil),
    ("a runtime", "runtime", "/usr/local/bin/node", "update", true, nil),
    ("an extension", "extension", "/tmp/home/.vscode/extensions/example.thing-1.0.0", "update", true, nil),
] as [(String, String, String, String, Bool, OpenTarget?)])
func eachThingGetsItsOpenButton(
    name: String, kind: String, location: String, effort: String, exists: Bool, want: OpenTarget?
) throws {
    let t = try thing(kind: kind, name: "Example Thing", location: location, effort: effort)
    #expect(openTarget(for: t, exists: { _ in exists }) == want, "\(name)")
}

// The App Store button opens the page of the app only for a store ID that
// is a positive whole number in plain digits, because the ID goes into a
// URL; any other value, or none when Spotlight is off or not ready, opens
// the Updates page, where the update is too (R737). The URLs are the
// contract here: they are what the App Store reads.
@Test func theAppStoreButtonOpensTheAppsPageOnlyForAStoreIDOfDigits() {
    let page = URL(string: "macappstore://apps.apple.com/app/id409183694")!
    let updates = URL(string: "macappstore://showUpdatesPage")!
    let rows: [(String, Any?, URL)] = [
        ("a number", NSNumber(value: 409_183_694), page),
        ("a string of digits", "409183694", page),
        ("the longest ID", String(repeating: "9", count: 20),
         URL(string: "macappstore://apps.apple.com/app/id" + String(repeating: "9", count: 20))!),
        ("nothing", nil, updates),
        ("text with a letter", "40918x694", updates),
        ("text that leaves the path", "1/../../x", updates),
        ("digits of another script", "\u{0664}\u{0660}\u{0669}", updates),
        ("zero", NSNumber(value: 0), updates),
        ("a leading zero", "0409183694", updates),
        ("a negative number", NSNumber(value: -409_183_694), updates),
        ("a fraction", NSNumber(value: 4.5), updates),
        ("an empty string", "", updates),
        ("an ID that is too long", String(repeating: "9", count: 21), updates),
        ("another type", [409_183_694], updates),
    ]
    for (name, id, want) in rows {
        #expect(appStoreURL(adamID: id) == want, "\(name)")
    }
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
    ("a kept old thing with all-zero counts", 583, 64,
     #", "counts": {"exploited": 0, "likely": 0, "critical": 0, "high": 0, "medium": 0, "low": 0, "unknown": 0}"#,
     "583 flaws", [CountsPart(words: "64 critical", urgent: false)]),
] as [(String, Int, Int, String, String, [CountsPart])])
func theCountsLineNamesTheCountsThatAreNotZero(
    name: String, flaws: Int, critical: Int, extra: String, total: String, parts: [CountsPart]
) throws {
    let line = countsLine(try thing(flaws: flaws, critical: critical, extra: extra))
    #expect(line.total == total, "\(name)")
    #expect(line.parts == parts, "\(name)")
}

// The fixed version of an engine flaw of a host browser is a version of the
// upstream browser, so the words name it; the app's own flaws on the same
// thing keep their own version.
@Test(arguments: [
    ("a Chromium engine flaw", "157.0.8103.38", "Chrome", "Fixed in Chrome 157.0.8103.38"),
    ("a Gecko engine flaw", "140.0", "Firefox", "Fixed in Firefox 140.0"),
    ("the host's own flaw", "1.170.0", "", "Fixed in 1.170.0"),
    ("an engine flaw with no fix", "", "Chrome", "No fix yet"),
    ("no fix", "", "", "No fix yet"),
] as [(String, String, String, String)])
func theFixedVersionNamesTheBrowserOfAnEngineFix(name: String, fixed: String, fixedIn: String, want: String) {
    #expect(fixedWords(fixed, fixedIn: fixedIn) == want, "\(name)")
}

// A malicious package has no fixed version; the row says to remove it
// instead of "No fix yet", which would contradict the action of the thing.
@Test func aMaliciousFlawSaysToRemoveThePackage() {
    #expect(fixedWords("", fixedIn: "", malicious: true) == "Remove this package")
    #expect(fixedWords("", fixedIn: "", malicious: false) == "No fix yet")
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

// A package row of the fix plan says where its version goes. A package with
// no fix has no arrow, because an arrow to nothing reads as a broken row,
// and a malicious package shows only its version: its tag says what to do.
@Test(arguments: [
    ("a fix", "4.17.20", "4.17.21", false, "4.17.20 → 4.17.21"),
    ("no fix", "2.3.0", "", false, "2.3.0, no fix yet"),
    ("malicious", "1.0.1", "", true, "1.0.1"),
])
func aPackageRowSaysWhereItsVersionGoes(name: String, from: String, to: String, malicious: Bool, want: String) {
    #expect(planVersionWords(from: from, to: to, malicious: malicious) == want, "\(name)")
}

// A direct package names its manifest, and the line only when the engine
// found it: a line 0 would send the person to a line that is not there.
@Test(arguments: [
    ("a line", "/r/web/package.json", 9, "package.json, line 9"),
    ("no line found", "/r/web/package.json", 0, "package.json"),
    ("no manifest", "", 0, nil),
] as [(String, String, Int, String?)])
func aDirectPackageSaysItsManifestLine(name: String, manifest: String, line: Int, want: String?) {
    #expect(manifestWords(manifest, line: line) == want, "\(name)")
}

// Only an app has release notes in the detail view; the engine writes the
// link for apps only, and the kind check keeps any other thing from showing
// a link it was never meant to carry.
@Test(arguments: [
    ("an app with a link", "app", #", "release_notes_url": "https://example.com/notes""#, URL(string: "https://example.com/notes")),
    ("an app without a link", "app", "", nil),
    ("a repo with a link", "repo", #", "release_notes_url": "https://example.com/notes""#, nil),
] as [(String, String, String, URL?)])
func releaseNotesLinkIsForAnAppOnly(name: String, kind: String, extra: String, want: URL?) throws {
    #expect(releaseNotesLink(for: try thing(kind: kind, extra: extra)) == want, "\(name)")
}
