import Foundation
import Testing

@testable import FlareKit

// The decisions of the detail view and its flaw list: which open button a
// thing gets, the count chips, the fixed version words, where the path shows,
// the title of "How to fix" and which links may open. The look is checked in
// the render tests.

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
    ("an extension", "extension", "/tmp/home/.vscode/extensions/example.thing-1.0.0", "update", true, nil),
] as [(String, String, String, String, Bool, OpenTarget?)])
func eachThingGetsItsOpenButton(
    name: String, kind: String, location: String, effort: String, exists: Bool, want: OpenTarget?
) throws {
    let t = try thing(kind: kind, name: "Example Thing", location: location, effort: effort)
    #expect(openTarget(for: t, exists: { _ in exists }) == want, "\(name)")
}

// The chips of "What this fixes" count only what is urgent: the total, then
// the flaws used in real attacks (warm red), likely soon, critical and high
// (R696). The full flaw page shows its total in its header, so its chips
// leave the total out and add the lower levels as one chip (mockup 3.4). A
// thing from an older engine, or one kept with all-zero counts, knows only
// its number of critical flaws, so the chips say that much and no "lower".
// The words are the contract here: they are what the person reads.
// The rows have an explicit type, as in PlacesTests, so the macro does not
// have to infer it.
private let chipRows: [(String, Int, Int, Bool, String, [CountChip])] = [
    ("the five flaws of the mockup", 5, 1, false,
     #", "counts": {"exploited": 1, "likely": 1, "critical": 1, "high": 2, "medium": 1, "low": 0, "unknown": 0}"#,
     [CountChip(words: "5 flaws", urgent: false), CountChip(words: "1 used in real attacks", urgent: true),
      CountChip(words: "1 likely soon", urgent: false), CountChip(words: "1 critical", urgent: false),
      CountChip(words: "2 high", urgent: false)]),
    ("the page of 60 flaws", 60, 8, true,
     #", "counts": {"exploited": 1, "likely": 1, "critical": 8, "high": 24, "medium": 15, "low": 8, "unknown": 4}"#,
     [CountChip(words: "1 used in real attacks", urgent: true), CountChip(words: "1 likely soon", urgent: false),
      CountChip(words: "8 critical", urgent: false), CountChip(words: "24 high", urgent: false),
      CountChip(words: "27 lower", urgent: false)]),
    ("one low flaw", 1, 0, false,
     #", "counts": {"exploited": 0, "likely": 0, "critical": 0, "high": 0, "medium": 0, "low": 1, "unknown": 0}"#,
     [CountChip(words: "1 flaw", urgent: false)]),
    ("an older engine with only critical", 583, 64, false, "",
     [CountChip(words: "583 flaws", urgent: false), CountChip(words: "64 critical", urgent: false)]),
    ("the page of an older engine", 583, 64, true, "", [CountChip(words: "64 critical", urgent: false)]),
    ("a kept old thing with all-zero counts", 583, 64, false,
     #", "counts": {"exploited": 0, "likely": 0, "critical": 0, "high": 0, "medium": 0, "low": 0, "unknown": 0}"#,
     [CountChip(words: "583 flaws", urgent: false), CountChip(words: "64 critical", urgent: false)]),
    ("a thing whose counts are all 0", 3, 0, false,
     #", "counts": {"exploited": 0, "likely": 0, "critical": 0, "high": 0, "medium": 0, "low": 0, "unknown": 0}"#,
     [CountChip(words: "3 flaws", urgent: false)]),
]

@Test(arguments: chipRows)
func theChipsCountOnlyWhatIsUrgent(
    name: String, flaws: Int, critical: Int, lower: Bool, extra: String, want: [CountChip]
) throws {
    #expect(countChips(try thing(flaws: flaws, critical: critical, extra: extra), lower: lower) == want, "\(name)")
}

/// flaw makes a flaw with the fields that the fixed words read.
private func flaw(fixed: String, fixedIn: String = "", malicious: Bool = false) throws -> Flaw {
    let json = """
        {"id": "CVE-1", "title": "x", "fixed": "\(fixed)", "fixed_in": "\(fixedIn)", "malicious": \(malicious)}
        """
    return try JSONDecoder().decode(Flaw.self, from: Data(json.utf8))
}

// A flaw row names its fixed version only when the version differs from the
// one that the title of the thing names (R696); the version must be a whole
// word of the title, so "2.0" is not the version of "to 2.0.1" or "to
// 12.0". An engine flaw of a host browser names no fix in its row, because
// the note above the rows names the browser's version and the same long
// version on every row was noise. A flaw with no fix still says so, because
// the title promises a fix for the others, and a malicious package says to
// remove it, as its action does. The tooltip keeps the fix of every flaw.
private let fixedRows: [(String, String, String, String, Bool, String?, String)] = [
    ("the version of the title", "Update Example Editor to 3.0.0", "3.0.0", "", false, nil, "fixed in 3.0.0"),
    ("an older fix", "Update Example Editor to 3.0.0", "2.9.4", "", false, "fixed in 2.9.4", "fixed in 2.9.4"),
    ("the start of a longer version", "Update Example Notes to 2.0.1", "2.0", "", false, "fixed in 2.0", "fixed in 2.0"),
    ("the end of a longer version", "Update Example Notes to 12.0", "2.0", "", false, "fixed in 2.0", "fixed in 2.0"),
    ("a version with a v", "Update node to v20.11.1", "20.11.1", "", false, nil, "fixed in 20.11.1"),
    ("a Chromium engine flaw", "Check Example Browser for an update", "157.0.8103.38", "Chrome", false, nil,
     "fixed in Chrome 157.0.8103.38"),
    ("an engine flaw with no fix", "Check Example Browser for an update", "", "Chrome", false, nil, "no fix yet"),
    ("no fix", "Update Example Editor to 3.0.0", "", "", false, "no fix yet", "no fix yet"),
    ("a malicious package", "Remove evil-pkg", "", "", true, "remove this package", "remove this package"),
]

@Test(arguments: fixedRows)
func aFlawShowsItsFixedVersionOnlyWhenItDiffers(
    name: String, title: String, fixed: String, fixedIn: String, malicious: Bool, row: String?, tooltip: String
) throws {
    let f = try flaw(fixed: fixed, fixedIn: fixedIn, malicious: malicious)
    #expect(flawFixedWords(f, thing: try thing(title: title)) == row, "\(name)")
    #expect(flawFixWords(f) == tooltip, "\(name)")
}

// The path of a thing shows under its title only where it tells copies
// apart: an app in the Applications folder of the Mac is the one copy, so
// its path is noise; an app elsewhere, a runtime, a repo and an extension
// each need it (R695). The icon's tooltip has it in every case.
@Test(arguments: [
    ("an app in /Applications", "app", "/Applications/Example.app", false),
    ("an app of macOS", "app", "/System/Applications/Example.app", false),
    ("an app in ~/Applications", "app", "/Users/me/Applications/Example.app", true),
    ("an app in a folder named like it", "app", "/Applications-old/Example.app", true),
    ("a runtime", "runtime", "/opt/homebrew/Cellar/node/20.1.0/bin/node", true),
    ("a repo", "repo", "/Users/me/dev/web", true),
    ("an extension", "extension", "/Users/me/.vscode/extensions/example.thing-1.0.0", true),
] as [(String, String, String, Bool)])
func thePathShowsOnlyWhereItTellsCopiesApart(name: String, kind: String, location: String, want: Bool) throws {
    #expect(detailShowsPath(try thing(kind: kind, location: location)) == want, "\(name)")
}

/// action makes an action with only a title.
private func action(_ title: String) throws -> Action {
    try JSONDecoder().decode(Action.self, from: Data(#"{"type": "update_app", "title": "\#(title)"}"#.utf8))
}

// "How to fix" leaves out the title of its action when the header already
// says it (R695), so the view says each fact once; another title stays.
@Test(arguments: [
    ("the title of the header", "Update Example Editor to 3.0.0", "Update Example Editor to 3.0.0", nil as String?),
    ("another title", "Remove the package lodash", "web", "Remove the package lodash"),
    ("no title", "", "Update Example", nil),
] as [(String, String, String, String?)])
func howToFixDropsATitleThatTheHeaderHas(name: String, title: String, header: String, want: String?) throws {
    #expect(howToFixTitle(try action(title), headerTitle: header) == want, "\(name)")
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
    ("no fix", "2.3.0", "", false, "2.3.0 · no fix yet"),
    ("malicious", "1.0.1", "", true, "1.0.1"),
])
func aPackageRowSaysWhereItsVersionGoes(name: String, from: String, to: String, malicious: Bool, want: String) {
    #expect(planVersionWords(from: from, to: to, malicious: malicious) == want, "\(name)")
}

// A direct package links its manifest with the short words "line N" (R698),
// and with the file name when the engine found no line: a line 0 would send
// the person to a line that is not there, and the file must stay one click
// away.
@Test(arguments: [
    ("a line", "/r/web/package.json", 9, "line 9"),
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
