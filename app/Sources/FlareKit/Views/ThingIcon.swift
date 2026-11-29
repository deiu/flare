import AppKit
import SwiftUI

// The icon of a thing in a row of the list and in the header of the pane
// (popover redesign, section 6; R546). The app
// reads icons only from this Mac, never from the network.

/// IconTarget says where the icon of a thing comes from on this Mac.
enum IconTarget: Equatable {
    case file(String)
    case bundle(String)
}

/// iconTarget gives the source of the icon of a thing, or nil for the glyph
/// tile. `exists` is injected, as for `openTarget`, so a test never reads the
/// real apps.
func iconTarget(for thing: Thing, exists: (String) -> Bool = FileManager.default.fileExists(atPath:)) -> IconTarget? {
    switch thing.kind {
    case "app":
        guard thing.location.hasPrefix("/"), thing.location.hasSuffix(".app"), exists(thing.location) else { return nil }
        return .file(thing.location)
    case "macos": return .bundle("com.apple.systempreferences")
    case "safari": return .bundle("com.apple.Safari")
    // The Docker group and its entries (R553), and the image of an older
    // saved scan, all show the Docker app.
    case "image", "docker", "docker_entry": return .bundle("com.docker.docker")
    case "extension":
        for (part, id) in extensionHosts where thing.location.contains(part) { return .bundle(id) }
        return nil
    default: return nil
    }
}

private let extensionHosts: [(String, String)] = [
    ("/.vscode-insiders/", "com.microsoft.VSCodeInsiders"),
    ("/.vscode-oss/", "com.vscodium"),
    ("/.vscode/", "com.microsoft.VSCode"),
    ("/.cursor/", "com.todesktop.230313mzl4w4u92"),
    ("/Google/Chrome/", "com.google.Chrome"),
    ("/Firefox/", "org.mozilla.firefox"),
]

/// IconSource gives the icon of a thing, or nil for the glyph tile.
@MainActor public protocol IconSource: Sendable {
    func icon(for thing: Thing) -> NSImage?
}

/// NoIcons is the default: every thing gets its glyph tile.
struct NoIcons: IconSource {
    func icon(for thing: Thing) -> NSImage? { nil }
}

/// WorkspaceIcons reads icons from this Mac with NSWorkspace. Both calls are
/// local lookups; none makes a network request.
public struct WorkspaceIcons: IconSource {
    /// Makes the source; it holds no state.
    public init() {}

    public func icon(for thing: Thing) -> NSImage? {
        switch iconTarget(for: thing) {
        case .file(let path):
            return NSWorkspace.shared.icon(forFile: path)
        case .bundle(let id):
            guard let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: id) else { return nil }
            return NSWorkspace.shared.icon(forFile: url.path)
        case nil:
            return nil
        }
    }
}

extension EnvironmentValues {
    /// iconSource gives the icons of the rows. The default has none, so every
    /// thing shows its glyph tile, in a test or a preview.
    @Entry public var iconSource: any IconSource = NoIcons()
}

/// ThingIcon is the icon of a thing: the image of the source, else the glyph
/// tile with no severity marker (the "Not sure" group of the list and the
/// dashed tile of the pane header carry the doubt).
struct ThingIcon: View {
    let thing: Thing
    let size: CGFloat
    @Environment(\.iconSource) private var source

    var body: some View {
        if let image = source.icon(for: thing) {
            Image(nsImage: image)
                .resizable()
                .interpolation(.high)
                .frame(width: size, height: size)
        } else {
            GlyphTile(thing: thing, size: size)
        }
    }
}
