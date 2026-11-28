import Foundation
import Testing

@testable import FlareKit

// The short words, the reason signs and the icon targets of the popover rows
// (popover redesign, section 5 and 6; R545, R546).

private func thing(kind: String = "app", location: String = "", reason: String = "critical",
                   label: String = "Critical flaw", notSure: Bool = false) throws -> Thing {
    let json = """
        {"id": "x", "place": "mac", "kind": "\(kind)", "name": "N", "location": "\(location)", "when": "today",
         "reason": {"code": "\(reason)", "label": "\(label)"}, "not_sure": \(notSure),
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "update_app", "title": "t"},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

@Test(arguments: [
    ("relaunch", "1 min"), ("update", "A few min"), ("restart", "20 min"), ("one_command", "1 command"),
    ("code_change", "Code change"), ("rebuild", "Rebuild"), ("no_fix", "No fix yet"), ("app_store", "App Store"),
    ("download", "Download"), ("check_update", "Check"), ("check_advisory", "Advisory"),
    ("pull", "Pull"), ("remove", "Remove"),
    ("move_tag", "Move tag"), ("wait_rebuild", "Wait"),
    ("brand_new", "The engine's words"),
])
func shortEffortWordsFollowTheTable(code: String, want: String) throws {
    let label = try JSONDecoder().decode(CodedLabel.self, from: Data(#"{"code":"\#(code)","label":"The engine's words"}"#.utf8))
    #expect(shortEffort(label) == want)
}

@Test(arguments: [
    ("exploited", false, "Exploited", "exploited"),
    ("malicious", false, "Malicious", "malicious"),
    ("reachable", false, "Internet", "reachable"),
    ("critical", false, "Critical", "critical"),
    ("critical_dev", false, "Critical (deps)", "critical_dev"),
    ("out_of_support", false, "No support", "out_of_support"),
    ("security_fix", false, "Fix", "security_fix"),
    ("unused", false, "Unused", "unused"),
    ("build_only", false, "Build only", "build_only"),
    ("exploited", true, "Not sure", "not_sure"),
    ("may_be_behind", true, "Not sure", "not_sure"),
    ("may_be_behind", false, "Not sure", "not_sure"),
    ("something_new", false, "Engine words", "something_new"),
])
func eachReasonHasItsSign(code: String, notSure: Bool, words: String, signCode: String) throws {
    let sign = ReasonSign.of(try thing(reason: code, label: "Engine words", notSure: notSure))
    #expect(sign == ReasonSign(words: words, code: signCode))
}

@Test(arguments: [
    ("app", "/Applications/Notes.app", true, IconTarget.file("/Applications/Notes.app")),
    ("app", "/Applications/Gone.app", false, nil),
    ("app", "Applications/Notes.app", true, nil),
    ("app", "/Applications/Notes", true, nil),
    ("macos", "", false, .bundle("com.apple.systempreferences")),
    ("safari", "", false, .bundle("com.apple.Safari")),
    ("image", "", false, .bundle("com.docker.docker")),
    ("docker", "", false, .bundle("com.docker.docker")),
    ("docker_entry", "/tmp/code/app/Dockerfile", false, .bundle("com.docker.docker")),
    ("extension", "/Users/a/.vscode/extensions/x", false, .bundle("com.microsoft.VSCode")),
    ("extension", "/Users/a/.vscode-insiders/extensions/x", false, .bundle("com.microsoft.VSCodeInsiders")),
    ("extension", "/Users/a/.vscode-oss/extensions/x", false, .bundle("com.vscodium")),
    ("extension", "/Users/a/.cursor/extensions/x", false, .bundle("com.todesktop.230313mzl4w4u92")),
    ("extension", "/Users/a/Library/Application Support/Google/Chrome/Default/Extensions/x", false,
     .bundle("com.google.Chrome")),
    ("extension", "/Users/a/Library/Application Support/Firefox/Profiles/p/extensions.json", false,
     .bundle("org.mozilla.firefox")),
    ("extension", "/Users/a/.other/extensions/x", false, nil),
    ("homebrew", "", false, nil),
    ("runtime", "", false, nil),
    ("repo", "/Users/a/web", false, nil),
])
func eachKindHasItsIconTarget(kind: String, location: String, exists: Bool, want: IconTarget?) throws {
    #expect(iconTarget(for: try thing(kind: kind, location: location), exists: { _ in exists }) == want)
}

@MainActor
@Test func onlyAnAttackIsRedAndOnlyCriticalIsApricot() {
    for code in ["exploited", "malicious"] { #expect(ReasonColor.of(code) == Theme.urgent) }
    for code in ["critical", "critical_dev"] { #expect(ReasonColor.of(code) == Theme.apricot) }
    for code in ["reachable", "out_of_support", "security_fix", "may_be_behind", "not_sure", "unused",
                 "build_only", "a_later_code"] {
        #expect(ReasonColor.of(code) == Theme.soft, "\(code)")
    }
}

@MainActor
@Test func aDoubtColorsOnlyTheGlyphOfTheReasonLine() throws {
    let doubt = try thing(reason: "may_be_behind", label: "May be behind", notSure: true)
    let colors = DetailView.reasonColors(doubt)
    #expect(colors.glyph == Theme.notSure)
    #expect(colors.label != Theme.notSure)
    #expect(colors.label == ReasonColor.of("may_be_behind"))
}

// The words after the name of a row keep their room (R691): every word of a
// reason and an effort that the app knows fits whole, and the engine's own
// label of a code that the app does not know is cut in its place, so it can
// never push the name out or run into the next column.
@MainActor
@Test func theWordsOfARowFitWholeAndAnUnknownLabelIsCut() throws {
    let known = [
        ("exploited", "x"), ("malicious", "x"), ("reachable", "x"), ("critical", "x"), ("critical_dev", "x"),
        ("out_of_support", "x"), ("security_fix", "x"), ("unused", "x"), ("build_only", "x"),
    ]
    for (code, label) in known {
        let words = ReasonSign.of(try thing(reason: code, label: label)).words
        let width = ThingRowView.measure(words, size: 11, weight: .semibold)
        #expect(width <= ThingRowView.reasonMaxWidth, "\(words) is cut")
    }
    #expect(ThingRowView.measure(ReasonSign.of(try thing(notSure: true)).words, size: 11, weight: .semibold) <= ThingRowView.reasonMaxWidth)
    let efforts = [
        "relaunch", "update", "restart", "one_command", "code_change", "rebuild", "no_fix", "app_store", "download",
        "check_update", "check_advisory", "pull", "remove", "move_tag", "wait_rebuild",
    ]
    for code in efforts {
        let label = try JSONDecoder().decode(CodedLabel.self, from: Data(#"{"code":"\#(code)","label":"x"}"#.utf8))
        let width = ThingRowView.measure(shortEffort(label), size: 11, weight: .regular)
        #expect(width <= ThingRowView.effortMaxWidth, "\(code) is cut")
    }
    // The fallbacks give the engine's full label, which may be long.
    let long = "A reason that the engine words at great length"
    let unknownReason = ReasonSign.of(try thing(reason: "brand_new", label: long)).words
    #expect(unknownReason == long)
    #expect(ThingRowView.measure(unknownReason, size: 11, weight: .semibold) > ThingRowView.reasonMaxWidth)
    let unknownEffort = try JSONDecoder().decode(CodedLabel.self, from: Data(#"{"code":"brand_new","label":"\#(long)"}"#.utf8))
    #expect(ThingRowView.measure(shortEffort(unknownEffort), size: 11, weight: .regular) > ThingRowView.effortMaxWidth)
}

private func thing(kind: String = "app", name: String, title: String, location: String = "") throws -> Thing {
    let json = """
        {"id": "x", "place": "mac", "kind": "\(kind)", "name": "\(name)", "location": "\(location)", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "update_app", "title": "\(title)"},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// The row says what to do. The name leads only when the action title does not
// already hold it ("python 3.9 · Update python to 3.12.6 (a new major version)"). A repo with
// a name is the exception: the owner asked for the repo name as the title,
// with no action words (ruling R172), and a repo with no name keeps the
// action title.
@Test(arguments: [
    ("a runtime", "runtime", "python 3.9", "Update python to 3.12.6 (a new major version)", "python 3.9",
     "Update python to 3.12.6 (a new major version)"),
    ("a title that holds the name", "homebrew", "Homebrew", "Upgrade Homebrew packages", nil, "Upgrade Homebrew packages"),
    ("an app whose title holds the name", "app", "app", "Update the dependencies of App", nil,
     "Update the dependencies of App"),
    ("a name that is part of a word only", "app", "web", "Update website", "web", "Update website"),
    ("a repo", "repo", "flare", "Update the dependencies of flare", nil, "flare"),
    ("a repo whose title does not hold the name", "repo", "code-malicious", "Remove evil-pkg", nil, "code-malicious"),
    ("a repo with no name", "repo", "", "Update the dependencies of web", nil, "Update the dependencies of web"),
] as [(String, String, String, String, String?, String)])
func theRowNamesTheThingOnlyWhenTheTitleDoesNot(
    row: String, kind: String, name: String, title: String, lead: String?, wantTitle: String
) throws {
    let parts = rowTitle(try thing(kind: kind, name: name, title: title))
    #expect(parts.lead == lead, "\(row)")
    #expect(parts.title == wantTitle, "\(row)")
}

// The line under the title of the detail view never says the name twice: a
// repo with its name as the title gives its path only (ruling R172), and
// any other thing gives its name and its place.
@Test(arguments: [
    ("a repo", "repo", "flare", "/Users/me/dev/flare", "/Users/me/dev/flare" as String?),
    ("a repo with no path", "repo", "flare", "", nil),
    ("a repo with no name", "repo", "", "/Users/me/dev/flare", "/Users/me/dev/flare"),
    ("an app", "app", "Zed", "/Applications/Zed.app", "Zed · /Applications/Zed.app"),
    ("macOS", "macos", "macOS", "", "macOS"),
])
func theDetailSubtitleSaysTheNameOnce(row: String, kind: String, name: String, location: String, want: String?) throws {
    let thing = try thing(kind: kind, name: name, title: "Update", location: location)
    #expect(detailSubtitle(thing) == want, "\(row)")
}
