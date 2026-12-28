import Foundation
import Testing

@testable import FlareKit

// Multi-agent discovery, ordering, prompt deeplinks and press behavior for
// the action bar's "Open in <Agent>" button.

private let claudeApp = AgentApp(
    kind: .claudeDesktop, name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app"))
private let grokBuildApp = AgentApp(
    kind: .grokBuild, name: "Grok Build", url: URL(fileURLWithPath: "/Applications/Grok Build.app"))
private let cursorApp = AgentApp(
    kind: .cursor, name: "Cursor", url: URL(fileURLWithPath: "/Applications/Cursor.app"))
private let codexApp = AgentApp(
    kind: .codex, name: "ChatGPT", url: URL(fileURLWithPath: "/Applications/ChatGPT.app"))

private let testHome = "/Users/example"
private let testAgentFolder = "/Users/example/Library/Application Support/Flare/agent"

private final class RecordingFolders: FolderMaking {
    struct Refused: Error {}
    let fails: Bool
    private(set) var made: [String] = []

    init(fails: Bool = false) { self.fails = fails }

    func makeFolder(_ path: String) throws {
        made.append(path)
        if fails { throw Refused() }
    }
}

@MainActor
private final class RecordingPlaces: PlaceOpening {
    struct Failed: Error {}
    let linkFails: Bool
    var links: [(URL, URL)] = []
    var folders: [(String, URL)] = []

    init(linkFails: Bool = false) { self.linkFails = linkFails }

    func openFolder(_ path: String, with app: EditorApp) {
        folders.append((path, app.url))
    }

    func openLink(_ link: URL, with app: EditorApp) async throws {
        links.append((link, app.url))
        if linkFails { throw Failed() }
    }
}

private func sampleRepo(steps: Int = 1) throws -> Thing {
    let stepList = (0..<steps).map { i in
        """
        {"kind": "update", "title": "Update package \(i)", "commands": ["npm install 'pkg-\(i)@2.0.0'"],
         "packages": [{"name": "pkg-\(i)", "from": "1.0.0", "to": "2.0.0", "manifest": "/r/web/package.json", "line": 9}]}
        """
    }.joined(separator: ",")
    let json = """
        {"id": "repo|/r/web", "place": "code", "kind": "repo", "name": "web", "location": "/r/web",
         "when": "today", "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "code_change", "label": "Code change"}, "action": {"type": "x", "title": "Fix web"},
         "flaws": 1, "critical": 1,
         "plan": [{"folder": "/r/web", "relative": "", "tool": "npm", "steps": [\(stepList)]}]}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

private func sampleHomebrew(steps: Int = 1) throws -> Thing {
    let stepList = (0..<steps).map { "\"Step \($0) with enough text to test link length limits cleanly.\"" }
        .joined(separator: ",")
    let json = """
        {"id": "homebrew", "place": "mac", "kind": "homebrew", "name": "Homebrew", "location": "",
         "when": "today", "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "command", "label": "1 command"},
         "action": {"type": "brew_upgrade", "title": "Run brew upgrade", "steps": [\(stepList)],
                    "command": "brew upgrade node"},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// AgentChooser places the person's remembered pick first when still installed,
// then sorts remaining installed agents by most recent use, falling back to
// fixed AgentKind order when Spotlight has no date. Uninstalled remembered
// picks drop out cleanly and duplicate entries of one kind collapse to one.
@Test(arguments: [
    ("none installed", [] as [AgentApp], [:] as [String: TimeInterval], nil as AgentKind?, [] as [AgentKind]),
    ("fixed order with no dates", [codexApp, cursorApp, grokBuildApp, claudeApp], [:], nil,
     [.claudeDesktop, .grokBuild, .cursor, .codex]),
    ("most recently used leads before any pick", [claudeApp, grokBuildApp, cursorApp],
     [claudeApp.url.path: 100, grokBuildApp.url.path: 300, cursorApp.url.path: 200], nil,
     [.grokBuild, .cursor, .claudeDesktop]),
    ("remembered pick overrides recency", [claudeApp, grokBuildApp, cursorApp],
     [claudeApp.url.path: 100, grokBuildApp.url.path: 300, cursorApp.url.path: 200], .cursor,
     [.cursor, .grokBuild, .claudeDesktop]),
    ("remembered agent that was uninstalled drops out", [claudeApp, grokBuildApp],
     [claudeApp.url.path: 100, grokBuildApp.url.path: 200], .codex,
     [.grokBuild, .claudeDesktop]),
    ("duplicate entries of one kind appear once", [grokBuildApp, grokBuildApp, claudeApp], [:], nil,
     [.claudeDesktop, .grokBuild]),
] as [(String, [AgentApp], [String: TimeInterval], AgentKind?, [AgentKind])])
func theAgentChooserOrdersRememberedThenMostRecentlyUsed(
    name: String, installed: [AgentApp], usedSeconds: [String: TimeInterval],
    remembered: AgentKind?, want: [AgentKind]
) {
    let used = usedSeconds.mapValues { Date(timeIntervalSince1970: 1_793_000_000 + $0) }
    let store = DictStore()
    let chooser = AgentChooser(environment: FakeAgentEnvironment(installed: installed, used: used), store: store)
    if let remembered, let app = [claudeApp, grokBuildApp, cursorApp, codexApp].first(where: { $0.kind == remembered }) {
        chooser.remember(app)
    }
    #expect(chooser.agents().map(\.kind) == want, "\(name)")
}

// CursorPromptLink encodes prompts under `cursor://anysphere.cursor-deeplink/prompt`,
// percent-encoding characters like `+`, `&`, `=` and newlines, refusing empty
// text and URLs past its byte cap.
@Test(arguments: [
    ("plain prompt with special chars", "Fix a+b&c=d\nline 2", true),
    ("empty prompt", "", false),
    ("prompt past the URL length cap", String(repeating: "a", count: CursorPromptLink.maxURLBytes), false),
])
func cursorPromptLinkEncodesSafelyAndEnforcesItsCap(name: String, text: String, wantValid: Bool) throws {
    let url = CursorPromptLink.prompt(text)
    #expect((url != nil) == wantValid, "\(name)")
    guard let url else { return }
    #expect(url.absoluteString.utf8.count <= CursorPromptLink.maxURLBytes, "\(name)")
    #expect(!url.absoluteString.contains("+"), "\(name)")
    let parts = try #require(URLComponents(url: url, resolvingAgainstBaseURL: false))
    #expect(parts.scheme == "cursor", "\(name)")
    #expect(parts.host == "anysphere.cursor-deeplink", "\(name)")
    #expect(parts.path == "/prompt", "\(name)")
    #expect(parts.queryItems?.first(where: { $0.name == "text" })?.value == text, "\(name)")
}

// CodexLink builds `codex://new?prompt=...&path=...`, refusing empty prompts,
// non-absolute or control-character paths, and prompts past its cap.
@Test(arguments: [
    ("valid prompt and folder", "Fix a+b&c=d", "/r/web+1", true),
    ("empty prompt", "", "/r/web", false),
    ("relative folder", "Fix it", "r/web", false),
    ("folder with control char", "Fix it", "/r/w\u{1B}eb", false),
    ("prompt past the length cap", String(repeating: "a", count: CodexLink.maxEncodedPrompt + 1), "/r/web", false),
])
func codexLinkEncodesSafelyAndRefusesBadInputs(name: String, prompt: String, folder: String, wantValid: Bool) throws {
    let url = CodexLink.newThread(prompt: prompt, folder: folder)
    #expect((url != nil) == wantValid, "\(name)")
    guard let url else { return }
    #expect(!url.absoluteString.contains("+"), "\(name)")
    let parts = try #require(URLComponents(url: url, resolvingAgainstBaseURL: false))
    #expect(parts.scheme == "codex", "\(name)")
    #expect(parts.host == "new", "\(name)")
    let items = Dictionary(uniqueKeysWithValues: (parts.queryItems ?? []).map { ($0.name, $0.value ?? "") })
    #expect(items["prompt"] == prompt, "\(name)")
    #expect(items["path"] == folder, "\(name)")
}

// MacAgentEnvironment.codexDisplayName matches the bundle name shown in
// Applications ("ChatGPT" or "Codex") and falls back to "Codex" when empty.
@Test(arguments: [
    ("unified ChatGPT bundle", "/Applications/ChatGPT.app", "ChatGPT.app", "ChatGPT"),
    ("Codex bundle", "/Applications/Codex.app", "Codex", "Codex"),
    ("empty display name", "/Applications/Codex.app", "", "Codex"),
])
func codexDisplayNameMatchesTheInstalledBundle(name: String, path: String, reported: String, want: String) {
    let got = MacAgentEnvironment.codexDisplayName(for: URL(fileURLWithPath: path)) { _ in reported }
    #expect(got == want, "\(name)")
}

// Pressing "Open in <Agent>" builds the right deeplink for each agent kind:
// Grok Build and Cursor never touch the disk for non-repo fixes and fall back
// to the repo folder (for repos) or copy (for non-repos), while Codex creates
// the empty Flare agent folder for non-repos and copies when folder creation
// fails. Prompts past an agent's URL cap fall back to the short MCP prompt
// naming that agent.
@Test(arguments: [
    ("Grok Build on a repo", grokBuildApp, true, 1, false, [] as [String], "cursor", "full", "/r/web" as String?, false),
    ("Grok Build on Homebrew", grokBuildApp, false, 1, false, [], "cursor", "full", nil, true),
    ("Grok Build on overlong repo", grokBuildApp, true, 120, false, [], "cursor", "short", "/r/web", false),
    ("Cursor on Homebrew", cursorApp, false, 1, false, [], "cursor", "full", nil, true),
    ("Codex on a repo", codexApp, true, 1, false, [], "codex", "full", nil, true),
    ("Codex on Homebrew", codexApp, false, 1, false, [testAgentFolder], "codex", "full", nil, true),
    ("Codex on overlong Homebrew", codexApp, false, 200, false, [testAgentFolder], "codex", "short", nil, true),
    ("Codex when agent folder cannot be made", codexApp, false, 1, true, [testAgentFolder], "copy", "full", nil, false),
] as [(String, AgentApp, Bool, Int, Bool, [String], String, String, String?, Bool)])
func agentCardPressBuildsTheRightLinkAndFallbackForEachAgent(
    name: String, agent: AgentApp, isRepo: Bool, steps: Int, folderFails: Bool,
    wantMade: [String], wantKind: String, wantPrompt: String, wantFallbackFolder: String?, wantCopyFallback: Bool
) throws {
    let thing = isRepo ? try sampleRepo(steps: steps) : try sampleHomebrew(steps: steps)
    let folders = RecordingFolders(fails: folderFails)
    let press = agentCardPress(for: thing, agent: agent, home: testHome, folders: folders)
    #expect(folders.made == wantMade, "\(name)")
    let full = try #require(cardPrompt(for: thing))
    if wantKind == "copy" {
        #expect(press == .copy(full), "\(name)")
        return
    }
    guard case .openLink(let url, let fallbackFolder, let copyFallback) = press else {
        Issue.record("\(name): expected openLink, got \(press)")
        return
    }
    #expect(fallbackFolder == wantFallbackFolder, "\(name)")
    #expect((copyFallback != nil) == wantCopyFallback, "\(name)")
    let parts = try #require(URLComponents(url: url, resolvingAgainstBaseURL: false))
    #expect(parts.scheme == wantKind, "\(name)")
    let items = Dictionary(uniqueKeysWithValues: (parts.queryItems ?? []).map { ($0.name, $0.value ?? "") })
    let sentPrompt: String
    if wantKind == "cursor" {
        sentPrompt = try #require(items["text"])
    } else {
        sentPrompt = try #require(items["prompt"])
        #expect(items["path"] == (isRepo ? "/r/web" : testAgentFolder), "\(name)")
    }
    if wantPrompt == "full" {
        #expect(sentPrompt == full, "\(name)")
    } else {
        #expect(sentPrompt.contains(thing.id), "\(name)")
        #expect(sentPrompt.contains(agent.name), "\(name)")
        #expect(sentPrompt.contains(Copied.agreeLine), "\(name)")
    }
}

// Opener.performAgent opens the link directly with the chosen agent bundle,
// falls back to opening the folder when macOS rejects the link and a fallback
// folder is set, or copies the prompt when no fallback folder is set.
@MainActor
@Test(arguments: [
    ("link opens cleanly", false, "/r/web" as String?, nil as String?, false, false),
    ("link fails with fallback folder", true, "/r/web", "prompt text", true, false),
    ("link fails with copy fallback", true, nil, "prompt text", false, true),
])
func performAgentRoutesToTheChosenBundleAndFallsBackCleanly(
    name: String, fails: Bool, fallbackFolder: String?, copyFallback: String?,
    wantOpenedFolder: Bool, wantCopied: Bool
) async throws {
    let url = try #require(URL(string: "cursor://anysphere.cursor-deeplink/prompt?text=hi"))
    let places = RecordingPlaces(linkFails: fails)
    var copiedText: String?
    let didCopy = await Opener.performAgent(
        .openLink(url, fallbackFolder: fallbackFolder, copyFallback: copyFallback),
        with: grokBuildApp, on: places, copy: { copiedText = $0 })
    #expect(places.links.count == 1, "\(name)")
    #expect(places.links.first?.1 == grokBuildApp.url, "\(name)")
    #expect(places.folders.map(\.0) == (wantOpenedFolder ? [fallbackFolder].compactMap { $0 } : []), "\(name)")
    #expect(didCopy == wantCopied, "\(name)")
    #expect(copiedText == (wantCopied ? copyFallback : nil), "\(name)")
}
