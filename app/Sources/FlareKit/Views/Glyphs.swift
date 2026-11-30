import SwiftUI

// The icon tile of a thing and the symbol of its reason (app stages design,
// section 4, stage 1: icon tiles; board D). The glyphs are generic SF
// Symbols in their outline form, never brand logos.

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

    /// The tint of the tile. The colors are PanelTheme tokens, so each has a
    /// light form (R706); PanelTheme says why each kind has its hue.
    var tint: Color {
        switch self {
        case .laptop: PanelTheme.tileMac
        case .compass, .globe: PanelTheme.tileBrowser
        case .appWindow: PanelTheme.tileApp
        case .terminal: PanelTheme.tileTerminal
        case .puzzle: PanelTheme.tileExtension
        case .box: PanelTheme.tilePackage
        case .folder: PanelTheme.tileFolder
        }
    }
}

/// GlyphTile is the rounded tile with the glyph of a kind of thing and no
/// marker. ThingIcon draws it for a thing, and the "Fixed lately" rows of the
/// panel draw it for a done thing, which has only a kind and a name, so the
/// two tiles never drift apart.
struct GlyphTile: View {
    let kind: String
    let name: String
    let size: CGFloat

    /// fillOpacity is how much of its tint the tile is filled with: the
    /// glyph is the tint itself, so a faint fill of the same hue keeps the
    /// glyph the strongest mark of the tile. ThemeTests holds the glyph to
    /// 3 to 1 on this fill.
    static let fillOpacity = 0.14

    init(thing: Thing, size: CGFloat) {
        self.init(kind: thing.kind, name: thing.name, size: size)
    }

    init(kind: String, name: String, size: CGFloat) {
        self.kind = kind
        self.name = name
        self.size = size
    }

    var body: some View {
        let glyph = Glyph.of(kind: kind, name: name)
        RoundedRectangle(cornerRadius: size / 4, style: .continuous)
            .fill(glyph.tint.opacity(Self.fillOpacity))
            .frame(width: size, height: size)
            .overlay {
                Image(systemName: glyph.symbol)
                    .font(.system(size: size * 0.5, weight: .regular))
                    .foregroundStyle(glyph.tint)
            }
    }
}

/// ReasonSymbol gives the SF Symbol in front of a reason in the reason box of
/// the two-part panel, in place of the prototype's Lucide glyph (R806), or
/// none for a code that this app does not know. `code` is the code of the
/// reason sign (`ReasonSign.of`), so a thing in doubt gets the question mark.
enum ReasonSymbol {
    static func of(_ code: String) -> String? {
        switch code {
        case "exploited": "bolt"
        case "malicious": "xmark.octagon"
        case "reachable": "globe"
        case "critical", "critical_dev": "exclamationmark.triangle"
        case "out_of_support": "calendar.badge.exclamationmark"
        case "security_fix": "shield"
        case "not_sure": "questionmark.circle"
        default: nil
        }
    }
}
