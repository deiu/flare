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

// The open button of a running Docker.app opens the Docker Desktop window
// through its fixed link, because the running Docker.app has no window and
// openApplication brings nothing forward (R752). A Docker.app that does not
// run still opens through openApplication, which starts its backend; any
// other app, and a bundle with no ID, keep openApplication too. The URL is
// the contract here: it is what Docker Desktop reads.
@Test func onlyARunningDockerOpensThroughItsDashboardLink() {
    let dashboard = URL(string: "docker-desktop://dashboard/open")!
    let rows: [(String, String?, Bool, URL?)] = [
        ("Docker that runs", "com.docker.docker", true, dashboard),
        ("Docker that does not run", "com.docker.docker", false, nil),
        ("another app that runs", "com.example.thing", true, nil),
        ("a bundle with no ID", nil, true, nil),
    ]
    for (name, bundleID, running, want) in rows {
        #expect(appOpenLink(bundleID: bundleID, running: running) == want, "\(name)")
    }
}

// The chips of the flaw list of the pane count only what is urgent: the
// flaws used in real attacks (warm red), likely soon, critical and high
// (R696), then the lower levels as one chip. The heading of the list shows
// the total, so the chips leave it out (mockup 3.4). A thing from an older
// engine, or one kept with all-zero counts, knows only its number of
// critical flaws, so the chips say that much and no "lower".
// The words are the contract here: they are what the person reads.
// The rows have an explicit type, as in PlacesTests, so the macro does not
// have to infer it.
private let chipRows: [(String, Int, Int, String, [CountChip])] = [
    ("the page of 60 flaws", 60, 8,
     #", "counts": {"exploited": 1, "likely": 1, "critical": 8, "high": 24, "medium": 15, "low": 8, "unknown": 4}"#,
     [CountChip(words: "1 used in real attacks", urgent: true), CountChip(words: "1 likely soon", urgent: false),
      CountChip(words: "8 critical", urgent: false), CountChip(words: "24 high", urgent: false),
      CountChip(words: "27 lower", urgent: false)]),
    // Known counts with only lower flaws give the one "lower" chip.
    ("one low flaw", 1, 0,
     #", "counts": {"exploited": 0, "likely": 0, "critical": 0, "high": 0, "medium": 0, "low": 1, "unknown": 0}"#,
     [CountChip(words: "1 lower", urgent: false)]),
    // Known counts with nothing below high give no "lower" chip, not "0 lower".
    ("no flaw below high", 3, 2,
     #", "counts": {"exploited": 0, "likely": 0, "critical": 2, "high": 1, "medium": 0, "low": 0, "unknown": 0}"#,
     [CountChip(words: "2 critical", urgent: false), CountChip(words: "1 high", urgent: false)]),
    ("the page of an older engine", 583, 64, "", [CountChip(words: "64 critical", urgent: false)]),
    ("a kept old thing with all-zero counts", 583, 64,
     #", "counts": {"exploited": 0, "likely": 0, "critical": 0, "high": 0, "medium": 0, "low": 0, "unknown": 0}"#,
     [CountChip(words: "64 critical", urgent: false)]),
]

@Test(arguments: chipRows)
func theChipsCountOnlyWhatIsUrgent(
    name: String, flaws: Int, critical: Int, extra: String, want: [CountChip]
) throws {
    #expect(countChips(try thing(flaws: flaws, critical: critical, extra: extra)) == want, "\(name)")
}

/// flaw makes a flaw with the fields that the fixed words read.
private func flaw(fixed: String, fixedIn: String = "", malicious: Bool = false, fixUnknown: Bool = false) throws -> Flaw {
    let json = """
        {"id": "CVE-1", "title": "x", "fixed": "\(fixed)", "fixed_in": "\(fixedIn)", "malicious": \(malicious), "fix_unknown": \(fixUnknown)}
        """
    return try JSONDecoder().decode(Flaw.self, from: Data(json.utf8))
}

// A flaw row names its fixed version only when the version differs from the
// one that the title of the thing names (R696); the version must be a whole
// word of the title, so "2.0" is not the version of "to 2.0.1" or "to
// 12.0". An engine flaw of a host browser names no fix in its row, because
// the note above the rows names the browser's version and the same long
// version on every row was noise. A flaw with no fix still says so, because
// the title promises a fix for the others, a flaw with an unknown fix sends
// the person to the advisory instead of saying "no fix yet" (R450), and a
// malicious package says to remove it, as its action does. The tooltip keeps
// the fix of every flaw.
private let fixedRows: [(String, String, String, String, Bool, Bool, String?, String)] = [
    ("the version of the title", "Update Example Editor to 3.0.0", "3.0.0", "", false, false, nil, "fixed in 3.0.0"),
    ("an older fix", "Update Example Editor to 3.0.0", "2.9.4", "", false, false, "fixed in 2.9.4", "fixed in 2.9.4"),
    ("the start of a longer version", "Update Example Notes to 2.0.1", "2.0", "", false, false, "fixed in 2.0", "fixed in 2.0"),
    ("the end of a longer version", "Update Example Notes to 12.0", "2.0", "", false, false, "fixed in 2.0", "fixed in 2.0"),
    ("a version with a v", "Update node to v20.11.1", "20.11.1", "", false, false, nil, "fixed in 20.11.1"),
    ("a Chromium engine flaw", "Check Example Browser for an update", "157.0.8103.38", "Chrome", false, false, nil,
     "fixed in Chrome 157.0.8103.38"),
    ("an engine flaw with no fix", "Check Example Browser for an update", "", "Chrome", false, false, nil, "no fix yet"),
    ("an engine flaw with an unknown fix", "Check Example Browser for an update", "", "Chrome", false, true, nil, "check advisory"),
    ("no fix", "Update Example Editor to 3.0.0", "", "", false, false, "no fix yet", "no fix yet"),
    ("an unknown fix", "No upgrade target for example in the data: check the advisory", "", "", false, true, "check advisory", "check advisory"),
    ("a malicious package", "Remove evil-pkg", "", "", true, false, "remove this package", "remove this package"),
]

@Test(arguments: fixedRows)
func aFlawShowsItsFixedVersionOnlyWhenItDiffers(
    name: String, title: String, fixed: String, fixedIn: String, malicious: Bool, fixUnknown: Bool, row: String?, tooltip: String
) throws {
    let f = try flaw(fixed: fixed, fixedIn: fixedIn, malicious: malicious, fixUnknown: fixUnknown)
    #expect(flawFixedWords(f, thing: try thing(title: title)) == row, "\(name)")
    #expect(flawFixWords(f) == tooltip, "\(name)")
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
// no fix version has no arrow and makes no claim about a fix, because its
// `to` does not tell "no fix exists" from "the fix is unknown" (R450), and a
// malicious package shows only its version: its tag says what to do.
@Test(arguments: [
    ("a fix", "4.17.20", "4.17.21", false, "4.17.20 → 4.17.21"),
    ("no fix version", "2.3.0", "", false, "2.3.0"),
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

// The heading of the flaws in the pane of the two-part panel: one plural
// rule, the form after a fixed check, and no heading with no flaw.
@Test(arguments: [
    ("one flaw", 1, false, "Fixes 1 flaw"),
    ("three flaws", 3, false, "Fixes 3 flaws"),
    ("no flaw", 0, false, nil),
    ("one flaw after a fixed check", 1, true, "Fixed 1 flaw"),
    ("many flaws after a fixed check", 60, true, "Fixed 60 flaws"),
] as [(String, Int, Bool, String?)])
func theFlawsHeadingCountsTheFlaws(name: String, count: Int, fixed: Bool, want: String?) {
    #expect(flawsHeading(count, fixed: fixed) == want, "\(name)")
}
