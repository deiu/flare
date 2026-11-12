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
    ("brand_new", "The engine's words"),
])
func shortEffortWordsFollowTheTable(code: String, want: String) throws {
    let label = try JSONDecoder().decode(CodedLabel.self, from: Data(#"{"code":"\#(code)","label":"The engine's words"}"#.utf8))
    #expect(shortEffort(label) == want)
}

@Test(arguments: [
    ("exploited", false, "bolt.fill", "Exploited", "exploited"),
    ("malicious", false, "bolt.fill", "Malicious", "malicious"),
    ("reachable", false, "globe", "Internet", "reachable"),
    ("critical", false, "exclamationmark", "Critical", "critical"),
    ("critical_dev", false, "exclamationmark", "Critical (deps)", "critical_dev"),
    ("out_of_support", false, "clock", "No support", "out_of_support"),
    ("security_fix", false, "checkmark.shield", "Fix", "security_fix"),
    ("unused", false, "archivebox", "Unused", "unused"),
    ("build_only", false, "hammer", "Build only", "build_only"),
    ("exploited", true, "questionmark", "Not sure", "not_sure"),
    ("may_be_behind", true, "questionmark", "Not sure", "not_sure"),
    ("may_be_behind", false, "questionmark", "Not sure", "not_sure"),
    ("something_new", false, "info.circle", "Engine words", "something_new"),
])
func eachReasonHasItsSign(code: String, notSure: Bool, symbol: String, words: String?, signCode: String) throws {
    let sign = ReasonSign.of(try thing(reason: code, label: "Engine words", notSure: notSure))
    #expect(sign == ReasonSign(symbol: symbol, words: words, code: signCode))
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
