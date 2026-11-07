import AppKit
import SwiftUI

// The colors, fonts and sizes of board D (docs/design/ui/README.md and
// boards/OptionD.dc.html). Every view takes its colors from here and never
// from the system palette, so the popover looks the same in light and dark
// mode, and a render test gives the same picture on every Mac.

/// popoverWidth is the width of the popover in points (plan task 6).
public let popoverWidth: CGFloat = 360

enum Theme {
    static let ground = Color(hex: 0x0F1115)
    static let surface = Color(hex: 0x1A1E26)
    static let border = Color(hex: 0x262A33)
    static let divider = Color(hex: 0x1F232B)
    static let text = Color(hex: 0xE8EAF0)
    static let soft = Color(hex: 0xC3C9D4)
    static let muted = Color(hex: 0x9AA3B2)
    static let quiet = Color(hex: 0x8B94A3)
    static let faint = Color(hex: 0x6F7786)
    static let accent = Color(hex: 0xC4B5FD)
    static let urgent = Color(hex: 0xF7867A)
    static let apricot = Color(hex: 0xF0C6A0)
    static let notSure = Color(hex: 0xC9A79C)
    /// The green and the yellow of the freshness light in the Health tab
    /// (ruling R309); its red is `urgent`. Board D has no green and no clear
    /// yellow, so these two are as soft as `urgent`, and each is more than
    /// 9 to 1 on `surface`.
    static let fresh = Color(hex: 0x86D3A0)
    static let aging = Color(hex: 0xF2D27A)
    /// The fill of a row under the pointer, as the Chrome row of board D.
    static let hover = Color.white.opacity(0.045)
    /// The ground of the soft buttons and the step numbers.
    static let softFill = Color.white.opacity(0.06)

    /// The Next up card: the surface with 5 % of the accent, and a border
    /// with 16 % of it (board D, color-mix in the card style).
    static let cardFill = surface.mix(with: accent, by: 0.05)
    static let cardBorder = border.mix(with: accent, by: 0.16)

    /// font gives Inter when the Mac has it, else the system font: board D
    /// names Inter, and macOS does not ship it.
    static func font(_ size: CGFloat, _ weight: Font.Weight = .regular) -> Font {
        if hasInter {
            return .custom("Inter", size: size).weight(weight)
        }
        return .system(size: size, weight: weight)
    }

    /// mono gives JetBrains Mono when the Mac has it, else the system mono
    /// font, for the command block (board D).
    static func mono(_ size: CGFloat) -> Font {
        if NSFont(name: "JetBrains Mono", size: size) != nil {
            return .custom("JetBrains Mono", size: size)
        }
        return .system(size: size, design: .monospaced)
    }

    private static let hasInter = NSFont(name: "Inter", size: 13) != nil
}

extension Color {
    /// Makes a color from a 0xRRGGBB value, as the board writes colors.
    init(hex: UInt32, opacity: Double = 1) {
        self.init(
            .sRGB,
            red: Double((hex >> 16) & 0xFF) / 255,
            green: Double((hex >> 8) & 0xFF) / 255,
            blue: Double(hex & 0xFF) / 255,
            opacity: opacity)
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
