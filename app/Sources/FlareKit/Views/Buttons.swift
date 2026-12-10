import SwiftUI

// The three button looks of Settings and the welcome window (redesign
// proposal 4.3, R691): main (the lavender fill, at most one in a view),
// neutral (a soft fill, for every button that acts) and plain (words only).
// One style draws all three, so a button never differs from another of its
// look by a stray padding or radius. A button is 28 points high, and 24
// inside a row or a command block. Each look has the colors of the button of
// the panel with the same role (plan Task 16): main is the primary button of
// the action bar, neutral the soft button of the prototype's `.btn`
// (`PanelSmallButtonStyle`), plain the ghost button of the action bar. The
// heights, paddings and the 12 point size stay, because the welcome window
// and the Settings tabs are laid out for them.

struct FlareButtonStyle: ButtonStyle {
    enum Look { case main, neutral, plain }

    enum Size {
        case regular, inRow

        /// The height of the button, in points.
        var height: CGFloat { self == .regular ? 28 : 24 }
        /// The radius of the prototype: 8 for a button of 28 to 30 points,
        /// 6 for a button of 24.
        var radius: CGFloat { self == .regular ? 8 : 6 }
    }

    let look: Look
    let size: Size
    /// True for a button of one glyph, which has no space at its sides and
    /// a width of its own (the glyph buttons of the folder list in
    /// Settings, `ListBarButton`).
    let iconOnly: Bool

    init(_ look: Look, size: Size = .regular, iconOnly: Bool = false) {
        self.look = look
        self.size = size
        self.iconOnly = iconOnly
    }

    /// opacity gives how much of the button shows: a pressed one a little
    /// less, a disabled one half. It reads no state, so it is nonisolated:
    /// the switch look (`SwitchLook.of`) calls it outside the main actor.
    nonisolated static func opacity(isEnabled: Bool, isPressed: Bool) -> Double {
        if !isEnabled { return 0.5 }
        return isPressed ? 0.75 : 1
    }

    func makeBody(configuration: Configuration) -> some View {
        StyledLabel(configuration: configuration, style: self)
    }

    /// A style cannot read the environment, so the view inside it does: a
    /// disabled button is dimmed, and a pressed one a little less. The fill
    /// and its hover, and the color of the words, come from HoverFill, as
    /// for the plain buttons of Settings that draw their own label (R733).
    struct StyledLabel: View {
        let configuration: Configuration
        let style: FlareButtonStyle
        @Environment(\.isEnabled) private var isEnabled

        var body: some View {
            configuration.label
                .font(Theme.font(.label, style.look.weight))
                .padding(.horizontal, style.iconOnly ? 0 : style.size == .regular ? 12 : 8)
                .frame(minHeight: style.size.height)
                .modifier(
                    HoverFill(
                        look: style.look.hoverLook, radius: style.size.radius, pressed: configuration.isPressed,
                        words: style.look.words))
                .contentShape(Rectangle())
                .opacity(FlareButtonStyle.opacity(isEnabled: isEnabled, isPressed: configuration.isPressed))
        }
    }
}

extension FlareButtonStyle.Look {
    /// hoverLook is the fill rule of the look.
    var hoverLook: HoverLook {
        switch self {
        case .main: .main
        case .neutral: .neutral
        case .plain: .plain
        }
    }

    /// words is the color of the words at rest and under the pointer, as
    /// the buttons of the panel: on the accent always `onAccent`; on the
    /// soft fill and with no fill `t2`, which turns `t1` when the button
    /// lights.
    var words: ButtonWords {
        switch self {
        case .main: ButtonWords(rest: Theme.onAccent, lit: Theme.onAccent)
        case .neutral, .plain: ButtonWords(rest: Theme.t2, lit: Theme.t1)
        }
    }

    /// weight is the weight of the words, named as M23 asks: the primary
    /// and the soft buttons of the prototype are 600 to 650, semibold; its
    /// ghost button is 560, medium.
    var weight: Font.Weight {
        self == .plain ? .medium : .semibold
    }
}

/// ButtonWords is the color of the words of a button at rest and while it
/// is lit (under the pointer or pressed, and enabled).
struct ButtonWords {
    let rest: Color
    let lit: Color

    /// color gives the color of the words for the state of the button. It
    /// takes the lit state from the rule of the fill (`ButtonFill.isLit`),
    /// so the words brighten exactly when the fill does, and a disabled
    /// button under the pointer keeps its words at rest, as its fill.
    func color(hovered: Bool, pressed: Bool, enabled: Bool) -> Color {
        ButtonFill.isLit(hovered: hovered, pressed: pressed, enabled: enabled) ? lit : rest
    }
}

// The hover state of the buttons of Settings and the welcome window (R733).
// A button shows a fill under the pointer, so the person sees what a click
// would hit. One rule decides the fill (ButtonFill.of) and one modifier draws
// it (HoverFill), for the buttons of FlareButtonStyle and for the buttons
// that draw their own label in the plain style of SwiftUI: the folder row of
// the Code Folders tab, the mail address of the About tab,
// `ShowMoreButton` of a code block and the menu button of "Connect an agent"
// (`menuButtonLook`). The buttons of `Panel/` keep their own
// hover state. The fill is a background, so it never changes the size of a
// button, and it never shows on a disabled button.

/// HoverLook is the kind of fill of a button: the three looks of
/// FlareButtonStyle, where `plain` also serves the folder row of the Code
/// Folders tab, which takes the faint fill of a row under the pointer; and
/// `link`, for words in the accent, which take the accent tint, as
/// `MoreLink` of the panel and the prototype's `.text-btn` and `.more-link`.
enum HoverLook {
    case main, neutral, plain, link
}

/// ButtonFill is the fill behind a button.
enum ButtonFill: Equatable {
    case clear, row, soft, softHover, accent, accentHover, accentTint

    /// isLit says whether a button shows its lit form: only an enabled
    /// button, under the pointer or while it is pressed. A disabled button
    /// keeps its form at rest, also under the pointer, because a hover
    /// would offer a click that does nothing.
    static func isLit(hovered: Bool, pressed: Bool, enabled: Bool) -> Bool {
        enabled && (hovered || pressed)
    }

    /// of gives the fill of a button of `look`. A lit button takes the hover
    /// form of its fill, as the buttons of the panel: the main look the
    /// lighter accent (`accentHi`), the neutral look `softHi`, the plain look
    /// (a plain button or a row) the faint `hover` (the ghost and icon
    /// buttons of the panel), and a link in the accent the accent tint.
    static func of(_ look: HoverLook, hovered: Bool, pressed: Bool, enabled: Bool) -> ButtonFill {
        let lit = isLit(hovered: hovered, pressed: pressed, enabled: enabled)
        switch look {
        case .main: return lit ? .accentHover : .accent
        case .neutral: return lit ? .softHover : .soft
        case .plain: return lit ? .row : .clear
        case .link: return lit ? .accentTint : .clear
        }
    }

    /// The color of the fill, from Theme, so it has a dark and a light
    /// form.
    var color: Color {
        switch self {
        case .clear: .clear
        case .row: Theme.hover
        case .soft: Theme.soft
        case .softHover: Theme.softHi
        case .accent: Theme.accent
        case .accentHover: Theme.accentHi
        case .accentTint: Theme.accentTint
        }
    }
}

/// HoverFill draws the fill of a button behind its label and follows the
/// pointer. `outset` draws the fill wider at its two sides and `outsetY`
/// above and below (a link whose words touch its edges). Neither changes the
/// layout, because the fill is a background. `words`, when given, colors the
/// label by `ButtonWords.color`, the same lit state as the fill; a caller
/// that colors its own label leaves it out.
struct HoverFill: ViewModifier {
    let look: HoverLook
    let radius: CGFloat
    var outset: CGFloat = 0
    var outsetY: CGFloat = 0
    var pressed = false
    var words: ButtonWords?

    @State private var hovering = false
    @Environment(\.isEnabled) private var isEnabled

    func body(content: Content) -> some View {
        let fill = ButtonFill.of(look, hovered: hovering, pressed: pressed, enabled: isEnabled)
        colored(content)
            .background(
                RoundedRectangle(cornerRadius: radius, style: .continuous)
                    .fill(fill.color)
                    .padding(.horizontal, -outset)
                    .padding(.vertical, -outsetY))
            .onHover { hovering = $0 }
            // macOS sends no hover event to a disabled view and no exit to a
            // panel that closed, so a button that was disabled under the
            // pointer (Scan now during its scan) or a window that closed
            // over a button would keep the fill after the pointer left.
            // Each of these drops it; the next move over the button
            // lights it again.
            .onChange(of: isEnabled) { _, on in
                if !on { hovering = false }
            }
            .onDisappear { hovering = false }
    }

    /// colored gives the label the color of `words` for its state, or leaves
    /// it as the caller drew it. `words` never changes for one button, so
    /// the branch keeps the view's identity.
    @ViewBuilder private func colored(_ content: Content) -> some View {
        if let words {
            content.foregroundStyle(words.color(hovered: hovering, pressed: pressed, enabled: isEnabled))
        } else {
            content
        }
    }
}

extension View {
    /// hoverFill gives a button that draws its own label the hover of R733:
    /// the fill of `look` behind the label, lit under the pointer. It goes on
    /// the label of a button in the plain style, or on a Menu, whose label
    /// SwiftUI draws as a button.
    func hoverFill(
        _ look: HoverLook = .plain, radius: CGFloat = 6, outset: CGFloat = 0, outsetY: CGFloat = 0
    ) -> some View {
        modifier(HoverFill(look: look, radius: radius, outset: outset, outsetY: outsetY))
    }
}

/// CopyLabel is the words of a copy button. After a click they become
/// "Copied" for the time of the flag, in the same place, so the view never
/// grows by a line (R691). Both words are laid out and one shows, so the
/// button keeps the width of the wider one and does not jump.
struct CopyLabel: View {
    let words: String
    var symbol: String?
    let isOn: Bool

    /// The words of a copy button that shows its result.
    static let copied = "Copied"

    var body: some View {
        ZStack {
            HStack(spacing: 5) {
                if let symbol {
                    Image(systemName: symbol).font(.system(size: 10, weight: .semibold))
                }
                Text(words)
            }
            .opacity(isOn ? 0 : 1)
            HStack(spacing: 5) {
                Image(systemName: "checkmark").font(.system(size: 10, weight: .semibold))
                Text(Self.copied)
            }
            .opacity(isOn ? 1 : 0)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(isOn ? Self.copied : words)
    }
}

extension View {
    /// help(ifAny:) gives the view a tooltip only when `text` is not nil.
    /// SwiftUI has no "no tooltip" value, and an empty one is still a
    /// VoiceOver hint.
    @ViewBuilder func help(ifAny text: String?) -> some View {
        if let text {
            help(text)
        } else {
            self
        }
    }
}
