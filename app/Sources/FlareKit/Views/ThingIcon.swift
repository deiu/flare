import AppKit
import SwiftUI

// The icon of a thing in a row (popover redesign, section 6; R546). The app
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
    case "image": return .bundle("com.docker.docker")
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

private struct IconSourceKey: EnvironmentKey {
    static let defaultValue: any IconSource = NoIcons()
}

extension EnvironmentValues {
    var iconSource: any IconSource {
        get { self[IconSourceKey.self] }
        set { self[IconSourceKey.self] = newValue }
    }
}

/// ThingIcon is the icon of a thing: the image of the source, else the glyph
/// tile with no severity marker (the row signs carry the doubt).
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
            let glyph = Glyph.of(kind: thing.kind, name: thing.name)
            RoundedRectangle(cornerRadius: size / 4, style: .continuous)
                .fill(glyph.tint.opacity(0.14))
                .frame(width: size, height: size)
                .overlay {
                    Image(systemName: glyph.symbol)
                        .font(.system(size: size * 0.5, weight: .regular))
                        .foregroundStyle(glyph.tint)
                }
        }
    }
}
