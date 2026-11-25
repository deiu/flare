import AppKit
import Foundation

// The "Connect to Claude Desktop" button of the Agent access tab (owner
// decision 2026-11-09). The app carries the Desktop Extension as
// Contents/Resources/Flare.mcpb (scripts/build-app.sh), and the button opens
// that file with Claude Desktop, which then shows its own install dialog.
// The app runs no command: it opens a file with an app, as Opener does for
// an editor.

/// ClaudeDesktopOpening finds Claude Desktop and the extension file, and
/// opens the file with the app. The tests use a fake, because a test must
/// never open an app.
@MainActor
public protocol ClaudeDesktopOpening {
    /// extensionFile is the Flare.mcpb in the app bundle, or nil when the
    /// bundle has none (a `swift run` build) or the file is gone.
    func extensionFile() -> URL?
    /// appURL is Claude Desktop, or nil when it is not installed.
    func appURL() -> URL?
    /// open opens `file` with the app at `app`.
    func open(_ file: URL, with app: URL)
}

/// SystemClaudeDesktop is the real one, for the running app.
public struct SystemClaudeDesktop: ClaudeDesktopOpening {
    /// The bundle ID of Claude Desktop, read from its Info.plist
    /// (CFBundleIdentifier) on 2026-11-09. It is nonisolated, because the
    /// editor button of a repo compares it in a plain function (R732, R750).
    public nonisolated static let bundleID = "com.anthropic.claudefordesktop"

    public init() {}

    public func extensionFile() -> URL? {
        guard let file = Bundle.main.url(forResource: "Flare", withExtension: "mcpb"),
            FileManager.default.fileExists(atPath: file.path(percentEncoded: false))
        else { return nil }
        return file
    }

    public func appURL() -> URL? {
        NSWorkspace.shared.urlForApplication(withBundleIdentifier: Self.bundleID)
    }

    public func open(_ file: URL, with app: URL) {
        // Naming the app keeps another app that claims .mcpb files from
        // taking it.
        NSWorkspace.shared.open([file], withApplicationAt: app, configuration: NSWorkspace.OpenConfiguration())
    }
}

extension ClaudeDesktopOpening {
    /// editor gives Claude Desktop as an app to open with, or nil when it is
    /// not installed, for "Open in Claude" on a card with a prompt whose link
    /// can name its ID and folder (rulings R750, R760 and R787); a card whose
    /// link cannot name them keeps "Copy prompt" (cardEndButton). The id is
    /// the bundle ID, which the editor button of a repo compares too
    /// (editorOpen), so both name Claude Desktop the same way.
    public func editor() -> EditorApp? {
        appURL().map { EditorApp(id: SystemClaudeDesktop.bundleID, name: "Claude", url: $0) }
    }
}

/// ClaudeDesktopButton says whether the button can open the extension, and
/// if not, why in a few words.
public enum ClaudeDesktopButton: Equatable, Sendable {
    case ready
    case unavailable(String)
}
