import AppKit
import SwiftUI

// The look of the two-part panel: the tokens, the type and the sizes of the
// prototype that the owner approved on 2026-11-28
// (docs/design/ui/mockups-2026-11-28/style.css). The tokens sit beside the
// old Theme until stage 2, which renames PanelTheme to Theme in a commit of
// its own (plan B2, R806). Each color is a pair, as in Theme: the dark form
// is the `:root` value of style.css and the light form the `.scheme-light`
// value, and SwiftUI picks one by the color scheme of the view.

/// PanelTheme holds the colors, fonts and sizes of the two-part panel.
enum PanelTheme {
    // MARK: Colors

    // The grounds, from the darkest: the list column (`ink0`), the pane
    // (`ink1`), raised parts (`ink2`, `ink3`) and the well of a command.
    static let ink0 = Theme.pair(dark: 0x0D0F13, light: 0xECEEF2)
    static let ink1 = Theme.pair(dark: 0x13161C, light: 0xF8F8FA)
    static let ink2 = Theme.pair(dark: 0x1A1E26, light: 0xFFFFFF)
    // The prototype gives `ink3` and `ink2` the same light form; a pair with
    // one form in both schemes would fail the theme test, and these two
    // differ in the dark form, so each keeps the prototype's value.
    static let ink3 = Theme.pair(dark: 0x252A35, light: 0xFFFFFF)
    static let well = Theme.pair(dark: 0x090B0E, light: 0xEEF0F4)
    // The lines and the soft fills are white on the dark ground and black on
    // the light one, at the alphas of the prototype, so they show the ground
    // under them as the prototype does.
    static let line = alpha(dark: 0.07, light: 0.08)
    static let line2 = alpha(dark: 0.12, light: 0.14)
    static let hover = alpha(dark: 0.05, light: 0.045)
    static let soft = alpha(dark: 0.065, light: 0.055)
    static let softHi = alpha(dark: 0.11, light: 0.095)
    // The colors of words, from the strongest to the quietest, and `t4`,
    // which is for marks and lines only: on the light ground it is about
    // 2.7 to 1, under the 4.5 to 1 of words (ThemeTests).
    static let t1 = Theme.pair(dark: 0xECEEF3, light: 0x1B1D23)
    static let t2 = Theme.pair(dark: 0xB7BDC9, light: 0x3B404B)
    static let t3 = Theme.pair(dark: 0x8B93A2, light: 0x5D6471)
    static let t4 = Theme.pair(dark: 0x5D6472, light: 0x8C929D)
    // Moonlight: everything a person can press.
    static let accent = Theme.pair(dark: 0xC4B5FD, light: 0x5B3FC4)
    static let accentHi = Theme.pair(dark: 0xD6CBFE, light: 0x6F56CB)
    static let onAccent = Theme.pair(dark: 0x15122A, light: 0xFFFFFF)
    static let accentTint = tint(dark: (0xC4B5FD, 0.15), light: (0x5B3FC4, 0.12))
    static let accentLine = tint(dark: (0xC4B5FD, 0.32), light: (0x5B3FC4, 0.30))
    // Flare light, only as a signal: the ember of the lit mark and its glow,
    // red for an attack, apricot for a critical flaw.
    static let ember = Theme.pair(dark: 0xFF8A32, light: 0xE2640C)
    static let emberGlow = tint(dark: (0xFF8A32, 0.16), light: (0xE2640C, 0.13))
    static let attack = Theme.pair(dark: 0xF7867A, light: 0xA82818)
    static let attackTint = tint(dark: (0xF7867A, 0.09), light: (0xA82818, 0.06))
    static let attackLine = tint(dark: (0xF7867A, 0.24), light: (0xA82818, 0.20))
    static let critical = Theme.pair(dark: 0xF0C6A0, light: 0x8A4A08)
    static let criticalTint = tint(dark: (0xF0C6A0, 0.08), light: (0x8A4A08, 0.06))
    static let criticalLine = tint(dark: (0xF0C6A0, 0.20), light: (0x8A4A08, 0.18))
    static let calmTint = alpha(dark: 0.04, light: 0.035)
    // Green for fixed and healthy, ochre for a late scan.
    static let ok = Theme.pair(dark: 0x86D3A0, light: 0x186B3A)
    static let okTint = tint(dark: (0x86D3A0, 0.10), light: (0x186B3A, 0.08))
    static let okLine = tint(dark: (0x86D3A0, 0.26), light: (0x186B3A, 0.22))
    static let aging = Theme.pair(dark: 0xF2D27A, light: 0x765700)
    static let agingTint = tint(dark: (0xF2D27A, 0.09), light: (0x765700, 0.08))
    /// The shadow under the selected tab (`--seg-shadow`): black on the dark
    /// ground, a blue gray on the light one.
    static let segShadow = tint(dark: (0x000000, 0.35), light: (0x141828, 0.16))

    /// The ground of the action bar, and of the footer strip of the
    /// welcome window (the prototype's `.welcome-foot`, which has the same
    /// rule): `ink0` mixed into `ink1` at 45 % in sRGB, as the prototype's
    /// color-mix(in srgb). SwiftUI mixes the form of each scheme.
    static let actionBarFill = ink1.mix(with: ink0, by: 0.45, in: .device)

    /// tokens names every color of PanelTheme. ThemeTests checks that each
    /// one has a light and a dark form, so a new color must be added here.
    static let tokens: [(String, Color)] = [
        ("ink0", ink0), ("ink1", ink1), ("ink2", ink2), ("ink3", ink3), ("well", well),
        ("line", line), ("line2", line2), ("hover", hover), ("soft", soft), ("softHi", softHi),
        ("t1", t1), ("t2", t2), ("t3", t3), ("t4", t4),
        ("accent", accent), ("accentHi", accentHi), ("onAccent", onAccent), ("accentTint", accentTint),
        ("accentLine", accentLine), ("ember", ember), ("emberGlow", emberGlow),
        ("attack", attack), ("attackTint", attackTint), ("attackLine", attackLine),
        ("critical", critical), ("criticalTint", criticalTint), ("criticalLine", criticalLine),
        ("calmTint", calmTint), ("ok", ok), ("okTint", okTint), ("okLine", okLine),
        ("aging", aging), ("agingTint", agingTint), ("segShadow", segShadow), ("actionBarFill", actionBarFill),
    ]

    /// alpha makes a pair of white at `dark` on the dark ground and black at
    /// `light` on the light one, as the prototype writes its lines and fills.
    private static func alpha(dark: CGFloat, light: CGFloat) -> Color {
        Theme.pair(dark: NSColor(white: 1, alpha: dark), light: NSColor(white: 0, alpha: light))
    }

    /// tint makes a pair of a 0xRRGGBB color at an alpha for each scheme, as
    /// the prototype writes its tints with rgba().
    private static func tint(dark: (UInt32, CGFloat), light: (UInt32, CGFloat)) -> Color {
        Theme.pair(
            dark: NSColor(hex: dark.0).withAlphaComponent(dark.1),
            light: NSColor(hex: light.0).withAlphaComponent(light.1))
    }

    // MARK: Type

    /// font gives the system font at one of the sizes of the prototype, with
    /// a named weight only (M23): the prototype's 520 to 560 is medium, 600
    /// to 650 semibold.
    static func font(_ size: PanelTextSize, _ weight: Font.Weight = .regular) -> Font {
        .system(size: size.points, weight: weight)
    }

    /// mono gives the monospaced system font, for a command or a flaw ID.
    static func mono(_ size: PanelTextSize = .mono) -> Font {
        .system(size: size.points, design: .monospaced)
    }

    // MARK: Sizes

    /// The panel and its list column (R803).
    static let panelWidth: CGFloat = 780
    static let panelHeight: CGFloat = 580
    static let panelMinHeight: CGFloat = 420
    static let listWidth: CGFloat = 304
    /// The window of "Keep open in a window" (stage 3, O8).
    static let windowWidth: CGFloat = 860
    static let windowHeight: CGFloat = 606
    static let windowListWidth: CGFloat = 320

    /// The panel at its full size, for the render tests and the root.
    static let panelSize = CGSize(width: panelWidth, height: panelHeight)
}

/// PanelTextSize is one size of type of the prototype, in points.
enum PanelTextSize {
    /// "Flare" in the header of the list.
    case wordmark
    /// The title of a calm pane (the prototype's `.rest h2`).
    case heading
    /// The title of the pane.
    case title
    /// The words of a row, a step, a flaw.
    case body
    /// Tabs, buttons, the subtitle and the sentence of the reason box.
    case small
    /// The heading of a section, the effort of the reason box.
    case label
    /// The effort of a row, the eyebrow, chips and the second line of a flaw.
    case caption
    /// The number of a step, the ID of a flaw.
    case tiny
    /// A command.
    case mono

    var points: CGFloat {
        switch self {
        case .heading: 20
        case .wordmark: 15
        case .title: 17
        case .body: 13
        case .small: 12.5
        case .label: 12
        case .caption: 11.5
        case .tiny: 11
        case .mono: 12
        }
    }
}

extension View {
    /// lineBox gives text the line height of the prototype: each line is
    /// `height` points high, as CSS draws it, with the extra space split
    /// above and below. The prototype sets 1.4 times the size for most text;
    /// SwiftUI's own line is shorter, so without this every block of the
    /// pane would sit a little higher than in the prototype.
    func lineBox(_ height: CGFloat, size: PanelTextSize) -> some View {
        let font = NSFont.systemFont(ofSize: size.points)
        let natural = ceil(font.ascender - font.descender + font.leading)
        let extra = max(0, height - natural)
        return self.lineSpacing(extra).padding(.vertical, extra / 2)
    }

    /// lineBox gives text the prototype's line of 1.4 times its size.
    func lineBox(_ size: PanelTextSize) -> some View {
        lineBox((size.points * 1.4).rounded(), size: size)
    }
}
