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
        case "image": return .box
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

    /// The pastel tint of the tile. Board D gives macOS mint, browsers blue,
    /// other apps pink and repos teal; the other kinds get pastels of the same
    /// lightness (my call), so no tile is louder than another.
    var tint: Color {
        switch self {
        case .laptop: Color(hex: 0xA9DCC6)
        case .compass, .globe: Color(hex: 0xA9C8F0)
        case .appWindow: Color(hex: 0xE6B4C9)
        case .terminal: Color(hex: 0xB9C2F2)
        case .puzzle: Color(hex: 0xD6BDF0)
        case .box: Color(hex: 0xB7D9B0)
        case .folder: Color(hex: 0xA3D3DC)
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
    /// The side of the tile: 28 in a row, 40 on the Next up card and 36 in
    /// the detail header (board D).
    let size: CGFloat
    /// The color around the marker, so the marker cuts into the tile as on
    /// the board; it is the color of what is behind the tile.
    var behind: Color = Theme.surface

    var body: some View {
        GlyphTile(thing: thing, size: size)
            .overlay(alignment: .bottomTrailing) {
                SeverityMarker(notSure: thing.notSure, side: size >= 36 ? 10 : 9, behind: behind)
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

/// ReasonPill is the soft label of the reason of a thing. The words are the
/// engine's label, so a reason code that this app does not know still shows
/// its words, in the neutral color (Review Focus 5). A thing that Flare is
/// not sure about gets a dashed border, as the Arc row of board D.
struct ReasonPill: View {
    let reason: CodedLabel
    let notSure: Bool

    var body: some View {
        let color = notSure ? Theme.notSure : Self.color(of: reason.code)
        Text(reason.label)
            .font(Theme.font(11, .medium))
            .lineLimit(1)
            .foregroundStyle(color)
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(Capsule().fill(color.opacity(notSure ? 0.12 : 0.14)))
            .overlay {
                if notSure {
                    Capsule().strokeBorder(color.opacity(0.6), style: StrokeStyle(lineWidth: 1, dash: [3, 2]))
                }
            }
    }

    /// color gives the color of a reason code. Warm red is only for what is
    /// urgent: attacks and malicious software (README, "The urgent color").
    static func color(of code: String) -> Color {
        switch code {
        case "exploited", "malicious": Theme.urgent
        case "reachable": Color(hex: 0xA9C8F0)
        case "critical": Theme.apricot
        case "may_be_behind": Theme.notSure
        case "out_of_support": Color(hex: 0xE6B4C9)
        default: Theme.soft
        }
    }
}
