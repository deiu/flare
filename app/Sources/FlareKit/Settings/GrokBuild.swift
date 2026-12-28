import AppKit
import Foundation

// The "Connect to Grok Build" button of the Agent Access tab. Grok Build
// registers the `cursor://` URL scheme and opens its own MCP install prompt
// for `cursor://anysphere.cursor-deeplink/mcp/install?name=flare&config=...`,
// writing `~/.cursor/mcp.json` (which both the Agents Window and Terminal UI
// read). The app runs no command and edits no file of the agent: it only
// opens the install link with Grok Build, as ClaudeDesktopOpening opens the
// Desktop Extension with Claude Desktop.

/// GrokBuildLink builds the MCP install deeplink that Grok Build accepts
/// (`docs.grok.com/build/agents-window/mcp/install-links`). It is a plain
/// function so tests check the encoding and safety checks without opening
/// an app.
public enum GrokBuildLink {
    /// The longest deeplink URL that Grok Build accepts, in UTF-8 bytes
    /// (`docs.grok.com/build/agents-window/reference/deeplinks`).
    public static let maxURLBytes = 10_000

    /// The unreserved characters of RFC 3986, in ASCII only. URLComponents'
    /// query allowed set leaves `+`, `/` and `=` raw, and base64 holds all
    /// three; encoding them keeps any intermediary from turning `+` into a
    /// space.
    private static let unreserved = CharacterSet(
        charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")

    private struct ServerConfig: Encodable {
        let command: String
        let args: [String]
    }

    /// mcpInstall builds the install link for the Flare engine at
    /// `enginePath`, or nil when the path is not an absolute path that Grok
    /// Build's link security check accepts or when the encoded link exceeds
    /// `maxURLBytes`.
    public static func mcpInstall(enginePath: String) -> URL? {
        guard enginePath.hasPrefix("/"), !hasDisallowedText(enginePath) else { return nil }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        guard let json = try? encoder.encode(ServerConfig(command: enginePath, args: ["mcp"])) else {
            return nil
        }
        let base64 = json.base64EncodedString()
        guard let encoded = base64.addingPercentEncoding(withAllowedCharacters: unreserved) else {
            return nil
        }
        var parts = URLComponents()
        // Grok Build keeps the `cursor://` URL scheme and
        // `anysphere.cursor-deeplink` host for OS handler compatibility.
        parts.scheme = "cursor"
        parts.host = "anysphere.cursor-deeplink"
        parts.path = "/mcp/install"
        parts.percentEncodedQuery = "name=flare&config=\(encoded)"
        guard let url = parts.url, url.absoluteString.utf8.count <= maxURLBytes else { return nil }
        return url
    }

    /// hasDisallowedText says whether `s` holds a control character (ruling
    /// R247) or hidden/suspicious whitespace that Grok Build's own deeplink
    /// check refuses (leading or trailing spaces, runs of spaces, Unicode
    /// format characters, default-ignorable code points or non-ASCII space
    /// separators).
    static func hasDisallowedText(_ s: String) -> Bool {
        if Copied.holdsControl(s) || s.hasPrefix(" ") || s.hasSuffix(" ") || s.contains("  ") {
            return true
        }
        return s.unicodeScalars.contains { scalar in
            if scalar == " " { return false }
            let category = scalar.properties.generalCategory
            if category == .format || category == .spaceSeparator || category == .lineSeparator
                || category == .paragraphSeparator
            {
                return true
            }
            if scalar.properties.isDefaultIgnorableCodePoint {
                return true
            }
            // Hangul and Braille blank fillers that Grok Build's deeplink
            // check treats as concealed text.
            return scalar.value == 0x115F || scalar.value == 0x1160 || scalar.value == 0x2800
                || scalar.value == 0x3164 || scalar.value == 0xFFA0
        }
    }
}

/// GrokBuildOpening finds Grok Build on this Mac and opens an install link
/// with it. The tests use a fake, because a test must never open an app.
@MainActor
public protocol GrokBuildOpening {
    /// appURL is Grok Build.app, or nil when it is not installed.
    func appURL() -> URL?
    /// open opens `link` with the app at `app`.
    func open(_ link: URL, with app: URL)
}

/// SystemGrokBuild is the real opener for the running app.
public struct SystemGrokBuild: GrokBuildOpening {
    /// The bundle ID of Grok Build.app, read from its Info.plist
    /// (CFBundleIdentifier). Grok Build shares this ID and the `cursor://`
    /// URL scheme with Cursor, so `isGrokBuildApp` checks the bundle itself
    /// before claiming Grok Build is installed.
    public nonisolated static let bundleID = "com.todesktop.230313mzl4w4u92"

    /// The relative path of the Grok Build CLI shim inside Grok Build.app,
    /// absent from older Cursor.app bundles that share `bundleID`.
    private nonisolated static let grokBuildBin = "Contents/Resources/app/bin/grok-build"

    public init() {}

    /// isGrokBuildApp says whether the app bundle at `url` is Grok Build
    /// rather than a Cursor bundle that shares `bundleID`.
    public nonisolated static func isGrokBuildApp(
        _ url: URL, fileExists: (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }
    ) -> Bool {
        if url.lastPathComponent == "Grok Build.app" { return true }
        let shim = url.appending(path: grokBuildBin).path(percentEncoded: false)
        return fileExists(shim)
    }

    public func appURL() -> URL? {
        let byBundle = NSWorkspace.shared.urlsForApplications(withBundleIdentifier: Self.bundleID)
        if let found = byBundle.first(where: { Self.isGrokBuildApp($0) }) {
            return found
        }
        // If a future Grok Build release changes its bundle ID while keeping
        // the `cursor://` deeplink handler, Launch Services still lists it
        // as a handler for the scheme.
        if let probe = URL(string: "cursor://anysphere.cursor-deeplink/mcp/install") {
            let byScheme = NSWorkspace.shared.urlsForApplications(toOpen: probe)
            if let found = byScheme.first(where: { Self.isGrokBuildApp($0) }) {
                return found
            }
        }
        return nil
    }

    public func open(_ link: URL, with app: URL) {
        // Naming the app sends the `cursor://` link straight to Grok Build
        // even when another app also claims the scheme.
        NSWorkspace.shared.open([link], withApplicationAt: app, configuration: NSWorkspace.OpenConfiguration())
    }
}

/// GrokBuildButton says whether "Connect to Grok Build" can open the install
/// link, and if not, why in a few words.
public enum GrokBuildButton: Equatable, Sendable {
    case ready
    case unavailable(String)
}
