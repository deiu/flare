import AppKit
import SwiftUI

// The look of Flare: the tokens, the type and the sizes of the prototype of the
// two-part panel that the owner approved on 2026-11-28. The panel, Settings,
// the welcome window, the drag helper and the shared pieces of Views/ draw with
// it, so one window never has a color that another lacks. Every view takes its
// colors from here and never from the system palette, so a render test gives
// the same picture on every Mac. Each color is a pair (R706): the dark form is
// the `:root` value of style.css and the light form the `.scheme-light` value,
// and SwiftUI picks one by the color scheme of the view, which follows the
// appearance of its window, so no view picks a color by appearance.

/// Theme holds the colors, fonts and sizes of the two-part panel.
enum Theme {
    // MARK: Colors

    // The grounds, from the darkest: the list column (`ink0`), the pane
    // (`ink1`), raised parts (`ink2`, `ink3`) and the well of a command.
    static let ink0 = pair(dark: 0x0D0F13, light: 0xECEEF2)
    static let ink1 = pair(dark: 0x13161C, light: 0xF8F8FA)
    static let ink2 = pair(dark: 0x1A1E26, light: 0xFFFFFF)
    // The prototype gives `ink3` and `ink2` the same light form; a pair with
    // one form in both schemes would fail the theme test, and these two
    // differ in the dark form, so each keeps the prototype's value.
    static let ink3 = pair(dark: 0x252A35, light: 0xFFFFFF)
    static let well = pair(dark: 0x090B0E, light: 0xEEF0F4)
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
    static let t1 = pair(dark: 0xECEEF3, light: 0x1B1D23)
    static let t2 = pair(dark: 0xB7BDC9, light: 0x3B404B)
    static let t3 = pair(dark: 0x8B93A2, light: 0x5D6471)
    static let t4 = pair(dark: 0x5D6472, light: 0x8C929D)
    // Moonlight: everything a person can press.
    static let accent = pair(dark: 0xC4B5FD, light: 0x5B3FC4)
    static let accentHi = pair(dark: 0xD6CBFE, light: 0x6F56CB)
    static let onAccent = pair(dark: 0x15122A, light: 0xFFFFFF)
    static let accentTint = tint(dark: (0xC4B5FD, 0.15), light: (0x5B3FC4, 0.12))
    static let accentLine = tint(dark: (0xC4B5FD, 0.32), light: (0x5B3FC4, 0.30))
    // Flare light: the ember of the lit mark, a signal, and the warm glow of
    // the corner of the list, which shows always; red for an attack and for
    // a critical flaw. Both must take the person's attention, so they share
    // one red on purpose (owner, 2026-12-10); the words and the glyph of the
    // reason tell them apart.
    static let ember = pair(dark: 0xFF8A32, light: 0xE2640C)
    static let emberGlow = tint(dark: (0xFF8A32, 0.16), light: (0xE2640C, 0.13))
    static let attack = pair(dark: 0xF7867A, light: 0xA82818)
    static let attackTint = tint(dark: (0xF7867A, 0.09), light: (0xA82818, 0.06))
    static let attackLine = tint(dark: (0xF7867A, 0.24), light: (0xA82818, 0.20))
    static let critical = attack
    static let criticalTint = attackTint
    static let criticalLine = attackLine
    static let calmTint = alpha(dark: 0.04, light: 0.035)
    // Green for fixed and healthy, ochre for a late scan.
    static let ok = pair(dark: 0x86D3A0, light: 0x186B3A)
    static let okTint = tint(dark: (0x86D3A0, 0.10), light: (0x186B3A, 0.08))
    static let okLine = tint(dark: (0x86D3A0, 0.26), light: (0x186B3A, 0.22))
    static let aging = pair(dark: 0xF2D27A, light: 0x765700)
    static let agingTint = tint(dark: (0xF2D27A, 0.09), light: (0x765700, 0.08))
    static let agingLine = tint(dark: (0xF2D27A, 0.24), light: (0x765700, 0.22))
    /// The shadow under the selected tab (`--seg-shadow`): black on the dark
    /// ground, a blue gray on the light one.
    static let segShadow = tint(dark: (0x000000, 0.35), light: (0x141828, 0.16))

    /// The ground of the action bar, and of the footer strip of the
    /// welcome window (the prototype's `.welcome-foot`, which has the same
    /// rule): `ink0` mixed into `ink1` at 45 % in sRGB, as the prototype's
    /// color-mix(in srgb). SwiftUI mixes the form of each scheme.
    static let actionBarFill = ink1.mix(with: ink0, by: 0.45, in: .device)

    /// tokens names every color of Theme. ThemeTests checks that each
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
        ("aging", aging), ("agingTint", agingTint), ("agingLine", agingLine), ("segShadow", segShadow), ("actionBarFill", actionBarFill),
    ] + tiles

    // The tints of the glyph tiles (`Glyph.tint`), from board D: macOS mint,
    // browsers blue, other apps pink and repos teal; the other kinds get
    // pastels of the same lightness, so no tile is louder than another. A
    // pastel glyph would not show on a light tile, so the light forms are
    // deep tones of the same hues, again of one lightness. The prototype has
    // no light token for a tile: its flat tile (`.tile.flat` in style.css)
    // has one hue (`FLAT` in data.js: repo, tool, extension and Docker), and
    // in the light scheme it mixes the glyph with black. Its four hues are
    // the dark forms of `tileFolder`, `tileTerminal`, `tileExtension` and,
    // for Docker, `tileBrowser`.
    // So these pairs keep the light forms that the tiles had before the
    // panel. The prototype draws the tiles of apps as gradients, and the app
    // shows the real icon there.
    static let tileMac = pair(dark: 0xA9DCC6, light: 0x1F7553)
    static let tileBrowser = pair(dark: 0xA9C8F0, light: 0x2A62AE)
    static let tileApp = pair(dark: 0xE6B4C9, light: 0xA03E6A)
    static let tileTerminal = pair(dark: 0xB9C2F2, light: 0x4553B8)
    static let tileExtension = pair(dark: 0xD6BDF0, light: 0x7444B4)
    static let tilePackage = pair(dark: 0xB7D9B0, light: 0x3E7633)
    static let tileFolder = pair(dark: 0xA3D3DC, light: 0x1F7180)

    /// tiles names the tile tints, for the contrast test and `tokens`.
    static let tiles: [(String, Color)] = [
        ("tileMac", tileMac), ("tileBrowser", tileBrowser), ("tileApp", tileApp), ("tileTerminal", tileTerminal),
        ("tileExtension", tileExtension), ("tilePackage", tilePackage), ("tileFolder", tileFolder),
    ]

    // MARK: The all clear art

    /// ArtPaint says whether a role of the art colors the inside of its
    /// shapes (`fill`) or their outline (`stroke`), as the drawing uses it.
    enum ArtPaint: String {
        case fill, stroke
    }

    /// ArtRole is the color of one role class of the all clear art
    /// (`app/Resources/art/all-clear.svg`) in each scheme: a token and the
    /// opacity at which the shapes of the role show it.
    struct ArtRole {
        let name: String
        let paint: ArtPaint
        let dark: (token: Color, opacity: Double)
        let light: (token: Color, opacity: Double)
    }

    // The art takes its colors from the tokens, so it changes with them.
    // The light forms are quieter than the dark ones, because the light
    // ground is near white and a full gray there is loud; `surface` is the
    // white of the light ground, and on the dark ground it is the light
    // `t1`, so the laptop and the shield show as light shapes on both.
    static let allClearArt: [ArtRole] = [
        ArtRole(name: "disc", paint: .fill, dark: (t3, 0.30), light: (t4, 0.12)),
        ArtRole(name: "surface", paint: .fill, dark: (t1, 1), light: (ink2, 1)),
        ArtRole(name: "shade", paint: .fill, dark: (t3, 0.16), light: (t4, 0.10)),
        ArtRole(name: "tile", paint: .fill, dark: (t3, 0.24), light: (t4, 0.16)),
        ArtRole(name: "bar", paint: .fill, dark: (t3, 0.30), light: (t4, 0.20)),
        ArtRole(name: "glyph", paint: .fill, dark: (t4, 1), light: (t4, 1)),
        ArtRole(name: "glyph-line", paint: .stroke, dark: (t4, 1), light: (t4, 1)),
        // The gaps inside a logo (the edges of Chrome, the lines of the
        // Homebrew mug) are lines in the color of the screen under them.
        ArtRole(name: "surface-line", paint: .stroke, dark: (t1, 1), light: (ink2, 1)),
        ArtRole(name: "line", paint: .stroke, dark: (t4, 1), light: (t4, 1)),
        ArtRole(name: "deco", paint: .stroke, dark: (t3, 1), light: (t4, 0.55)),
        ArtRole(name: "deco-fill", paint: .fill, dark: (t3, 1), light: (t4, 0.40)),
        ArtRole(name: "spark", paint: .stroke, dark: (ok, 1), light: (ok, 0.60)),
    ]

    /// hex gives the form of `color` in `scheme` as `#RRGGBB`, with no
    /// alpha, for a drawing that takes its colors as text. It resolves the
    /// color as SwiftUI draws it, which waits for the main thread
    /// (ThemeTests), so it runs on the main actor.
    @MainActor
    static func hex(_ color: Color, _ scheme: ColorScheme) -> String {
        var environment = EnvironmentValues()
        environment.colorScheme = scheme
        let resolved = color.resolve(in: environment)
        let srgb = NSColor(cgColor: resolved.cgColor)?.usingColorSpace(.sRGB) ?? .black
        let parts = [srgb.redComponent, srgb.greenComponent, srgb.blueComponent]
            .map { Int((min(max($0, 0), 1) * 255).rounded()) }
        return "#" + parts.map { String(format: "%02X", $0) }.joined()
    }

    /// alpha makes a pair of white at `dark` on the dark ground and black at
    /// `light` on the light one, as the prototype writes its lines and fills.
    private static func alpha(dark: CGFloat, light: CGFloat) -> Color {
        pair(dark: NSColor(white: 1, alpha: dark), light: NSColor(white: 0, alpha: light))
    }

    /// tint makes a pair of a 0xRRGGBB color at an alpha for each scheme, as
    /// the prototype writes its tints with rgba().
    private static func tint(dark: (UInt32, CGFloat), light: (UInt32, CGFloat)) -> Color {
        pair(
            dark: NSColor(hex: dark.0).withAlphaComponent(dark.1),
            light: NSColor(hex: light.0).withAlphaComponent(light.1))
    }

    /// pair makes one color with a form for each appearance from two
    /// 0xRRGGBB values, as style.css writes colors.
    private static func pair(dark: UInt32, light: UInt32) -> Color {
        pair(dark: NSColor(hex: dark), light: NSColor(hex: light))
    }

    /// pair makes one color that AppKit resolves, each time it draws, to
    /// `dark` under a dark appearance and to `light` under any other.
    /// SwiftUI resolves it by the color scheme of the view, so one token is
    /// right in the panel, its window and a render test.
    private static func pair(dark: NSColor, light: NSColor) -> Color {
        Color(
            nsColor: NSColor(name: nil) { appearance in
                appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? dark : light
            })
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
    /// The title row of the window. The prototype draws its own title row of
    /// 30 points inside the 606 (`.flare.window` in `style.css`:
    /// `grid-template-rows: 30px`), so the content under it is 606 - 30 =
    /// 576 points high (`PanelSurface.contentSize`).
    static let windowTitleHeight: CGFloat = 30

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

/// drawTextWithoutSmoothing makes every text of this process draw with no
/// font smoothing, as the prototype draws it (`-webkit-font-smoothing:
/// antialiased` on `body` in `style.css`). The font smoothing of macOS
/// makes the stems of the letters thicker: the stem of the "F" of "Flare"
/// at 15 points semibold, at scale 2, is 4.60 pixels wide with it and 4.25
/// with none (`stemWidth` of `ThemeTests`), so the weights of `Theme.font`
/// look heavier than the prototype's. The user default `AppleFontSmoothing`
/// with the value 0 turns it off for SwiftUI text too, but the process reads
/// it only once, when it makes its first font, window or application object;
/// a later value changes nothing. So the app calls this as its first step
/// and the test bundle calls it when it loads. It only registers the value,
/// so it writes nothing to the disk and changes no other app, and a value
/// that the person set for Flare or for every app still wins.
public func drawTextWithoutSmoothing() {
    UserDefaults.standard.register(defaults: ["AppleFontSmoothing": 0])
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

extension NSColor {
    /// Makes an sRGB color from a 0xRRGGBB value, as style.css writes colors.
    convenience init(hex: UInt32) {
        self.init(
            srgbRed: CGFloat((hex >> 16) & 0xFF) / 255,
            green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255,
            alpha: 1)
    }
}
