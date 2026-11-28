import AppKit
import SwiftUI

// The colors of board D (docs/design/ui/README.md) and the four text styles
// of the 2026-11-16 redesign (docs/design/ui/2026-11-16-redesign-proposal.md,
// R690). Every view takes its colors from here and never from the system
// palette, so a render test gives the same picture on every Mac.
//
// Each color is a pair (R706): the dark form is board D's, unchanged, and the
// light form keeps the meaning of the token on a light ground: one accent
// for the main button and the links, warm red only for an attack, apricot
// for "Critical", green for fixed and healthy. The light forms pass WCAG AA
// where the views draw them (ThemeTests). SwiftUI picks the form by the color
// scheme of the view, which follows the appearance of its window, so no view
// picks a color by appearance.

/// popoverWidth is the width of the popover in points (plan task 6).
public let popoverWidth: CGFloat = 360

enum Theme {
    // The grounds. In the light form the popover is a near white `surface`
    // and a code block or the tab bar a light gray `ground`, as in a native
    // light popover; in the dark form `ground` is the darker well.
    static let ground = pair(dark: 0x0F1115, light: 0xEBECEF)
    static let surface = pair(dark: 0x1A1E26, light: 0xF6F6F8)
    // The separator lines. They only part the popover and are not held to
    // 3 to 1: the dark forms are about 1.2 to 1, and the light forms match
    // that weight.
    static let border = pair(dark: 0x262A33, light: 0xD3D5DB)
    static let divider = pair(dark: 0x1F232B, light: 0xE1E2E7)
    // The four colors of words, from the strongest to the quietest, and
    // `faint`, for dots and lines only.
    static let text = pair(dark: 0xE8EAF0, light: 0x1C1E24)
    static let soft = pair(dark: 0xC3C9D4, light: 0x363B46)
    static let muted = pair(dark: 0x9AA3B2, light: 0x4D5461)
    static let quiet = pair(dark: 0x8B94A3, light: 0x565D6A)
    static let faint = pair(dark: 0x6F7786, light: 0x7A808A)
    // The lavender of board D is too pale for words on a light ground, so
    // its light form is a deeper violet of the same hue.
    static let accent = pair(dark: 0xC4B5FD, light: 0x5B3FC4)
    /// The words on the accent fill of the main button: the darkest ground
    /// on the pale lavender, white on the deep violet.
    static let onAccent = pair(dark: 0x0F1115, light: 0xFFFFFF)
    static let urgent = pair(dark: 0xF7867A, light: 0xA82818)
    static let apricot = pair(dark: 0xF0C6A0, light: 0x8A4A08)
    static let notSure = pair(dark: 0xC9A79C, light: 0x7A5546)
    /// The green and the yellow of the freshness light in the Health tab
    /// (ruling R309); its red is `urgent`. Board D has no green and no clear
    /// yellow, so the dark forms are as soft as `urgent`, and each is more
    /// than 9 to 1 on `surface`. A clear yellow cannot carry words on a
    /// light ground, so the light form of `aging` is an ochre.
    static let fresh = pair(dark: 0x86D3A0, light: 0x186B3A)
    static let aging = pair(dark: 0xF2D27A, light: 0x765700)
    /// The fill of a row under the pointer, as the Chrome row of board D:
    /// a little white on the dark ground, a little black on the light one.
    static let hover = pair(dark: NSColor(white: 1, alpha: 0.045), light: NSColor(white: 0, alpha: 0.04))
    /// The ground of the soft buttons and the step numbers.
    static let softFill = pair(dark: NSColor(white: 1, alpha: 0.06), light: NSColor(white: 0, alpha: 0.05))
    /// The ground of a soft button under the pointer (R733): a little more
    /// of the same white or black, so the hover is seen and stays quiet.
    static let softFillHover = pair(dark: NSColor(white: 1, alpha: 0.10), light: NSColor(white: 0, alpha: 0.085))
    /// The accent fill of a main button under the pointer (R733): paler on
    /// the dark ground, a little lighter on the light ground, where the
    /// white words keep more than 4.5 to 1 (ThemeTests).
    static let accentHover = pair(dark: 0xD3C8FD, light: 0x6F56CB)
    /// The shade of the bottom line of the popover, under its words.
    static let footerFill = pair(dark: NSColor(white: 0, alpha: 0.12), light: NSColor(white: 0, alpha: 0.04))

    /// The Next up card: the surface with 5 % of the accent, and a border
    /// with 16 % of it (board D, color-mix in the card style). SwiftUI makes
    /// the mix when a view draws, from the form of each color for its
    /// scheme, so the card follows the appearance too.
    static let cardFill = surface.mix(with: accent, by: 0.05)
    static let cardBorder = border.mix(with: accent, by: 0.16)

    // The tints of the glyph tiles (Glyph.tint). Board D gives macOS mint,
    // browsers blue, other apps pink and repos teal; the other kinds get
    // pastels of the same lightness, so no tile is louder than another. A
    // pastel glyph would not show on a light tile, so the light forms are
    // deep tones of the same hues, again of one lightness.
    static let tileMac = pair(dark: 0xA9DCC6, light: 0x1F7553)
    static let tileBrowser = pair(dark: 0xA9C8F0, light: 0x2A62AE)
    static let tileApp = pair(dark: 0xE6B4C9, light: 0xA03E6A)
    static let tileTerminal = pair(dark: 0xB9C2F2, light: 0x4553B8)
    static let tileExtension = pair(dark: 0xD6BDF0, light: 0x7444B4)
    static let tilePackage = pair(dark: 0xB7D9B0, light: 0x3E7633)
    static let tileFolder = pair(dark: 0xA3D3DC, light: 0x1F7180)

    /// tiles names the tile tints, for the contrast test.
    static let tiles: [(String, Color)] = [
        ("tileMac", tileMac), ("tileBrowser", tileBrowser), ("tileApp", tileApp), ("tileTerminal", tileTerminal),
        ("tileExtension", tileExtension), ("tilePackage", tilePackage), ("tileFolder", tileFolder),
    ]

    /// tokens names every color of Theme. A test checks that each one has a
    /// light and a dark form, so a new color must be added here, or it could
    /// keep one look in both appearances unseen.
    static let tokens: [(String, Color)] = [
        ("ground", ground), ("surface", surface), ("border", border), ("divider", divider), ("text", text),
        ("soft", soft), ("muted", muted), ("quiet", quiet), ("faint", faint), ("accent", accent),
        ("onAccent", onAccent), ("urgent", urgent), ("apricot", apricot), ("notSure", notSure),
        ("fresh", fresh), ("aging", aging), ("hover", hover), ("softFill", softFill), ("softFillHover", softFillHover),
        ("accentHover", accentHover), ("footerFill", footerFill),
        ("cardFill", cardFill), ("cardBorder", cardBorder),
    ] + tiles

    /// pair makes one color with a form for each appearance from two
    /// 0xRRGGBB values, as the board writes colors. It is not private,
    /// because PanelTheme makes its pairs with it too (plan of the two-part
    /// panel, Task 1), so both palettes resolve a scheme in the same way.
    static func pair(dark: UInt32, light: UInt32) -> Color {
        pair(dark: NSColor(hex: dark), light: NSColor(hex: light))
    }

    /// pair makes one color that AppKit resolves, each time it draws, to
    /// `dark` under a dark appearance and to `light` under any other.
    /// SwiftUI resolves it by the color scheme of the view, so one token is
    /// right in the popover, the Settings window and a render test.
    static func pair(dark: NSColor, light: NSColor) -> Color {
        Color(
            nsColor: NSColor(name: nil) { appearance in
                appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? dark : light
            })
    }

    /// text gives the font of one of the four text styles of the redesign
    /// (R690). Every text takes a style, so that no view picks its own size
    /// and the type stays in four steps. A glyph keeps its own size.
    static func text(_ style: TextStyle) -> Font {
        switch style {
        case .title: .system(size: 15, weight: .semibold)
        case .body: .system(size: 13)
        case .bodyMedium: .system(size: 13, weight: .medium)
        case .small: .system(size: 12)
        case .smallMedium: .system(size: 12, weight: .medium)
        case .code: .system(size: 12, design: .monospaced)
        case .caption: .system(size: 11)
        case .captionSemibold: .system(size: 11, weight: .semibold)
        }
    }
}

/// TextStyle is the four sizes of text and their weights (R690): Title,
/// Body (medium for the name of a row), Small (medium in a button, monospaced
/// for a command) and Caption (semibold for the name of a section).
enum TextStyle {
    case title, body, bodyMedium, small, smallMedium, code, caption, captionSemibold
}

extension NSColor {
    /// Makes an sRGB color from a 0xRRGGBB value, as the board writes colors.
    convenience init(hex: UInt32) {
        self.init(
            srgbRed: CGFloat((hex >> 16) & 0xFF) / 255,
            green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255,
            alpha: 1)
    }
}

/// Rule is the 1 point line between the parts of the popover. A Divider
/// takes the system color, which board D does not use.
struct Rule: View {
    var color: Color = Theme.divider

    var body: some View {
        Rectangle().fill(color).frame(height: 1)
    }
}
