import AppKit
import CoreServices
import Foundation

// Installed local desktop agent apps that Flare can open with a fix prompt
// pre-filled: Claude Desktop, Grok Build, Cursor and Codex / ChatGPT Desktop.
// Flare reads no config file of any agent app; it asks macOS which supported
// apps are installed, orders the person's last pick first and then by most
// recent use, and opens the chosen app's prompt deeplink with that app bundle
// directly so no other app that shares the URL scheme takes it. Every link
// only pre-fills the prompt; the person reviews and sends it.

/// AgentKind is one of the local desktop agent apps whose prompt deeplink
/// Flare knows how to build.
public enum AgentKind: String, CaseIterable, Equatable, Hashable, Sendable {
    case claudeDesktop
    case grokBuild
    case cursor
    case codex

    /// True when this agent's prompt deeplink takes a local working folder
    /// (`folder` for Claude Desktop, `path` for Codex / ChatGPT Desktop), so
    /// non-repo fixes open the empty Flare agent folder. Grok Build and Cursor
    /// take only `text`, so they need no agent folder on disk.
    var takesFolderInLink: Bool {
        switch self {
        case .claudeDesktop, .codex: true
        case .grokBuild, .cursor: false
        }
    }
}

/// AgentApp is one installed local desktop agent app on this Mac.
public struct AgentApp: Sendable, Equatable, Hashable, Identifiable {
    public let kind: AgentKind
    /// The short display name shown on the action bar button and in its menu
    /// ("Claude", "Grok Build", "Cursor", "ChatGPT" or "Codex").
    public let name: String
    public let url: URL

    public var id: AgentKind { kind }

    public init(kind: AgentKind, name: String, url: URL) {
        self.kind = kind
        self.name = name
        self.url = url
    }

    /// editorApp adapts this agent app for PlaceOpening, which names the
    /// bundle URL when opening links and folders.
    var editorApp: EditorApp {
        EditorApp(
            id: kind == .claudeDesktop ? SystemClaudeDesktop.bundleID : kind.rawValue,
            name: name, url: url)
    }
}

/// SystemCodex finds the Codex / ChatGPT desktop app by its fixed bundle ID.
/// OpenAI uses `com.openai.codex` for both `Codex.app` and the unified
/// `ChatGPT.app` that handles `codex://` links, while classic `com.openai.chat`
/// does not handle `codex://`, so matching this bundle ID avoids offering a
/// link that does nothing.
public enum SystemCodex {
    public nonisolated static let bundleID = "com.openai.codex"

    @MainActor
    public static func appURL() -> URL? {
        NSWorkspace.shared.urlForApplication(withBundleIdentifier: bundleID)
    }
}

/// AgentEnvironment is what AgentChooser reads of the Mac: which supported
/// desktop agent apps are installed and when each was last used. Putting these
/// behind a protocol keeps the ordering logic plain and testable without
/// touching Launch Services or Spotlight.
public protocol AgentEnvironment: Sendable {
    func installedAgents() -> [AgentApp]
    func lastUsed(_ app: URL) -> Date?
}

/// MacAgentEnvironment discovers the real installed agent apps on this Mac.
public struct MacAgentEnvironment: AgentEnvironment {
    public init() {}

    public func installedAgents() -> [AgentApp] {
        var found: [AgentApp] = []
        let workspace = NSWorkspace.shared

        if let claude = workspace.urlForApplication(withBundleIdentifier: SystemClaudeDesktop.bundleID) {
            found.append(AgentApp(kind: .claudeDesktop, name: "Claude", url: claude))
        }

        // Grok Build and Cursor share a bundle ID and the `cursor://` URL
        // scheme, so SystemGrokBuild.isGrokBuildApp splits the installed
        // bundles between the two.
        let cursorFamily = workspace.urlsForApplications(withBundleIdentifier: SystemGrokBuild.bundleID)
        var grokBuildURL = cursorFamily.first(where: { SystemGrokBuild.isGrokBuildApp($0) })
        if grokBuildURL == nil, let probe = URL(string: "cursor://anysphere.cursor-deeplink/prompt") {
            grokBuildURL = workspace.urlsForApplications(toOpen: probe)
                .first(where: { SystemGrokBuild.isGrokBuildApp($0) })
        }
        if let grokBuildURL {
            found.append(AgentApp(kind: .grokBuild, name: "Grok Build", url: grokBuildURL))
        }
        if let cursorURL = cursorFamily.first(where: { !SystemGrokBuild.isGrokBuildApp($0) }) {
            found.append(AgentApp(kind: .cursor, name: "Cursor", url: cursorURL))
        }

        if let codexURL = workspace.urlForApplication(withBundleIdentifier: SystemCodex.bundleID) {
            found.append(AgentApp(kind: .codex, name: Self.codexDisplayName(for: codexURL), url: codexURL))
        }
        return found
    }

    /// lastUsed reads Spotlight's last-used date for the bundle, matching
    /// MacEditorEnvironment.lastUsed so the most recently used agent leads
    /// before the person has picked one from the menu.
    public func lastUsed(_ app: URL) -> Date? {
        guard let item = MDItemCreateWithURL(kCFAllocatorDefault, app as CFURL) else {
            return nil
        }
        return MDItemCopyAttribute(item, kMDItemLastUsedDate) as? Date
    }

    /// codexDisplayName reads the bundle's display name ("ChatGPT" or "Codex")
    /// so the button matches the app name shown in Applications.
    static func codexDisplayName(
        for url: URL, displayName: (String) -> String = { FileManager.default.displayName(atPath: $0) }
    ) -> String {
        let raw = displayName(url.path)
        let stripped = raw.hasSuffix(".app") ? String(raw.dropLast(4)) : raw
        return stripped.isEmpty ? "Codex" : stripped
    }
}

/// AgentChooser lists the installed desktop agent apps in display order and
/// remembers the person's last pick from the action bar's menu.
public struct AgentChooser: Sendable {
    private let environment: any AgentEnvironment
    private let store: any ChoiceStore

    private let lastKey = "agent.last"

    public init(environment: any AgentEnvironment, store: any ChoiceStore) {
        self.environment = environment
        self.store = store
    }

    /// agents gives the installed agent apps: the remembered pick first (when
    /// still installed), then the rest ordered by most recently used, then by
    /// `AgentKind.allCases` so the order is deterministic when Spotlight has
    /// no date.
    public func agents() -> [AgentApp] {
        var byKind: [AgentKind: AgentApp] = [:]
        for agent in environment.installedAgents() where byKind[agent.kind] == nil {
            byKind[agent.kind] = agent
        }
        let ordered = AgentKind.allCases.compactMap { byKind[$0] }
        let dated = ordered.map { (agent: $0, used: environment.lastUsed($0.url)) }
        let sorted = dated.sorted { a, b in
            switch (a.used, b.used) {
            case let (x?, y?) where x != y: return x > y
            case (.some, nil): return true
            case (nil, .some): return false
            default:
                let ai = AgentKind.allCases.firstIndex(of: a.agent.kind) ?? 0
                let bi = AgentKind.allCases.firstIndex(of: b.agent.kind) ?? 0
                return ai < bi
            }
        }.map(\.agent)

        var result: [AgentApp] = []
        if let saved = store.string(forKey: lastKey),
            let kind = AgentKind(rawValue: saved),
            let remembered = byKind[kind]
        {
            result.append(remembered)
        }
        for agent in sorted where !result.contains(where: { $0.kind == agent.kind }) {
            result.append(agent)
        }
        return result
    }

    /// remember keeps `agent` as the leading agent of the action bar.
    public func remember(_ agent: AgentApp) {
        store.set(agent.kind.rawValue, forKey: lastKey)
    }
}

/// CursorPromptLink builds the prompt deeplink accepted by Grok Build and
/// Cursor: `cursor://anysphere.cursor-deeplink/prompt?text=<prompt>`. Both
/// apps keep the `cursor://` scheme and pre-fill the prompt without sending
/// it (`docs.grok.com/build/agents-window/reference/deeplinks`).
enum CursorPromptLink {
    /// RFC 3986 unreserved characters, ASCII only. Encoding every other byte
    /// keeps `+`, `/`, `&` and `=` from being misinterpreted by the URL parser.
    private static let kept = CharacterSet(
        charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")

    /// maxURLBytes caps the whole encoded URL. Grok Build documents a 10,000
    /// character limit and older Cursor docs state 8,000; staying within 8,000
    /// bytes keeps both apps safely under their cap and falls back to the
    /// short MCP prompt for very large repo plans.
    static let maxURLBytes = 8_000

    /// prompt returns the deeplink for `text`, or nil when `text` is empty,
    /// cannot be encoded, or makes a URL longer than `maxURLBytes`.
    static func prompt(_ text: String) -> URL? {
        guard !text.isEmpty,
            let encoded = text.addingPercentEncoding(withAllowedCharacters: kept)
        else { return nil }
        var parts = URLComponents()
        parts.scheme = "cursor"
        parts.host = "anysphere.cursor-deeplink"
        parts.path = "/prompt"
        parts.percentEncodedQuery = "text=\(encoded)"
        guard let url = parts.url, url.absoluteString.utf8.count <= maxURLBytes else { return nil }
        return url
    }
}

/// CodexLink builds the prompt deeplink accepted by the Codex / ChatGPT
/// desktop app: `codex://new?prompt=<prompt>&path=<folder>`. It pre-fills the
/// composer in that workspace folder and waits for the person to send it.
enum CodexLink {
    private static let kept = CharacterSet(
        charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")

    /// maxEncodedPrompt caps the percent-encoded `prompt` value so a huge repo
    /// plan falls back to the short MCP prompt instead of being cut off.
    static let maxEncodedPrompt = 8_000

    /// newThread returns the deeplink for `prompt` and `folder`, or nil when
    /// `prompt` is empty, `folder` is not a safe absolute path, or the encoded
    /// prompt exceeds `maxEncodedPrompt`.
    static func newThread(prompt: String, folder: String) -> URL? {
        guard !prompt.isEmpty, ClaudeLink.takes(folder: folder),
            let encodedPrompt = prompt.addingPercentEncoding(withAllowedCharacters: kept),
            encodedPrompt.utf8.count <= maxEncodedPrompt,
            let encodedPath = folder.addingPercentEncoding(withAllowedCharacters: kept)
        else { return nil }
        var parts = URLComponents()
        parts.scheme = "codex"
        parts.host = "new"
        parts.percentEncodedQuery = "prompt=\(encodedPrompt)&path=\(encodedPath)"
        return parts.url
    }
}
