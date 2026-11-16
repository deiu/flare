import SwiftUI

// The icon tile of a thing and the color of its reason (app stages design,
// section 4, stage 1: icon tiles; board D). The glyphs are generic SF
// Symbols in their outline form, never brand logos. The severity marker of
// the tile left with the square of the detail header (R695).

/// Glyph is the one generic glyph of a thing kind.
enum Glyph: Equatable, Sendable {
    case laptop, compass, globe, appWindow, terminal, puzzle, box, folder

    /// of gives the glyph of a thing. Every app has the kind "app", and the
    /// engine output does not say which app is a browser, so a browser is
    /// told apart by a word of its name (my call; a missed browser gets the
    /// app window, which is still right). A kind that a newer engine adds
    /// gets the app window too, so its row still shows (Review Focus 5).
    static func of(kind: String, name: String) -> Glyph {
        switch kind {
        case "macos": return .laptop
        case "safari": return .compass
        case "homebrew": return .terminal
        case "runtime": return .terminal
        case "extension": return .puzzle
        case "image", "docker", "docker_entry": return .box
        case "repo": return .folder
        case "app":
            let words = name.lowercased().split(whereSeparator: { !$0.isLetter })
            return words.contains(where: browserWords.contains) ? .globe : .appWindow
        default: return .appWindow
        }
    }

    private static let browserWords: Set<Substring> = [
        "chrome", "chromium", "firefox", "arc", "brave", "edge", "opera", "vivaldi", "zen", "orion", "browser",
    ]

    var symbol: String {
        switch self {
        case .laptop: "laptopcomputer"
        case .compass: "safari"
        case .globe: "globe"
        case .appWindow: "macwindow"
        case .terminal: "apple.terminal"
        case .puzzle: "puzzlepiece.extension"
        case .box: "shippingbox"
        case .folder: "folder"
        }
    }

    /// The tint of the tile. The colors are Theme tokens, so each has a
    /// light form (R706); Theme says why each kind has its hue.
    var tint: Color {
        switch self {
        case .laptop: Theme.tileMac
        case .compass, .globe: Theme.tileBrowser
        case .appWindow: Theme.tileApp
        case .terminal: Theme.tileTerminal
        case .puzzle: Theme.tileExtension
        case .box: Theme.tilePackage
        case .folder: Theme.tileFolder
        }
    }
}

/// GlyphTile is the rounded tile with the glyph of a thing, which ThingIcon
/// draws when this Mac has no icon for the thing.
struct GlyphTile: View {
    let thing: Thing
    let size: CGFloat

    var body: some View {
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

/// ReasonColor gives the color of a reason code. Warm red is only for an
/// attack (exploited or malicious), apricot only for a critical flaw, and
/// every other reason, a doubt too, is plain, so that a color always means
/// one thing (R690). A code that this app does not know gets the plain color,
/// so its words still show.
enum ReasonColor {
    static func of(_ code: String) -> Color {
        switch code {
        case "exploited", "malicious": Theme.urgent
        case "critical", "critical_dev": Theme.apricot
        default: Theme.soft
        }
    }
}
