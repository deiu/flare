import SwiftUI

// The icon tile of a thing, its severity marker and its reason label (app
// stages design, section 4, stage 1: icon tiles; board D). The glyphs are
// generic SF Symbols in their outline form, never brand logos.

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

/// GlyphTile is the rounded tile with the glyph of a thing and no marker.
/// ThingTile and ThingIcon both draw it, so the two never drift apart.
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

/// ThingTile is the rounded tile with the glyph of a thing and its severity
/// marker in the lower right corner, as on board D.
struct ThingTile: View {
    let thing: Thing
    /// The side of the tile: 36 in the detail header (board D).
    let size: CGFloat

    var body: some View {
        GlyphTile(thing: thing, size: size)
            .overlay(alignment: .bottomTrailing) {
                SeverityMarker(notSure: thing.notSure, side: size >= 36 ? 10 : 9, behind: Theme.surface)
                    .offset(x: 3, y: 3)
            }
    }
}

/// SeverityMarker is the small square that reads without color: filled when
/// the match is certain, dashed when Flare is not sure (board D, README).
struct SeverityMarker: View {
    let notSure: Bool
    let side: CGFloat
    let behind: Color

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 2, style: .continuous)
        ZStack {
            // The outline in the color behind the tile, 2 points wide.
            shape.fill(behind).frame(width: side + 4, height: side + 4)
            if notSure {
                shape.fill(behind)
                    .overlay(shape.strokeBorder(Theme.notSure, style: StrokeStyle(lineWidth: 1.5, dash: [2, 1.5])))
                    .frame(width: side, height: side)
            } else {
                shape.fill(Theme.urgent).frame(width: side, height: side)
            }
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
