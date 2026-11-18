import SwiftUI

// The three button looks of the app (redesign proposal 4.3, R691): main (the
// lavender fill, at most one in a view), neutral (a soft fill, for every
// button that acts) and plain (words only). One style draws all three, so a
// button never differs from another of its look by a stray padding or
// radius. A button is 28 points high, and 24 inside a row or a command
// block.

struct FlareButtonStyle: ButtonStyle {
    enum Look { case main, neutral, plain }

    enum Size {
        case regular, inRow

        /// The height of the button, in points.
        var height: CGFloat { self == .regular ? 28 : 24 }
        var radius: CGFloat { self == .regular ? 7 : 6 }
    }

    let look: Look
    let size: Size
    /// True for a button of one glyph, which has no space at its sides and
    /// a width of its own (IconButton).
    let iconOnly: Bool
    /// False for a control that shows progress while it is disabled (the
    /// spinner of "Scan now" and of "Check again"): it is disabled for
    /// the pointer and for VoiceOver but keeps its full opacity, so the
    /// progress stays readable.
    let dimsWhenDisabled: Bool

    init(_ look: Look, size: Size = .regular, iconOnly: Bool = false, dimsWhenDisabled: Bool = true) {
        self.look = look
        self.size = size
        self.iconOnly = iconOnly
        self.dimsWhenDisabled = dimsWhenDisabled
    }

    /// opacity gives how much of the button shows: a pressed one a little
    /// less, a disabled one half, unless it shows progress.
    static func opacity(isEnabled: Bool, isPressed: Bool, dimsWhenDisabled: Bool) -> Double {
        if !isEnabled { return dimsWhenDisabled ? 0.5 : 1 }
        return isPressed ? 0.75 : 1
    }

    func makeBody(configuration: Configuration) -> some View {
        StyledLabel(configuration: configuration, style: self)
    }

    /// A style cannot read the environment, so the view inside it does: a
    /// disabled button is dimmed, and a pressed one a little less. The fill
    /// and its hover come from HoverFill, as for every other button of the
    /// app (R733).
    struct StyledLabel: View {
        let configuration: Configuration
        let style: FlareButtonStyle
        @Environment(\.isEnabled) private var isEnabled

        var body: some View {
            configuration.label
                .font(Theme.text(.smallMedium))
                .foregroundStyle(foreground)
                .padding(.horizontal, style.iconOnly ? 0 : style.size == .regular ? 12 : 8)
                .frame(minHeight: style.size.height)
                .modifier(HoverFill(look: style.look.hoverLook, radius: style.size.radius, pressed: configuration.isPressed))
                .contentShape(Rectangle())
                .opacity(FlareButtonStyle.opacity(isEnabled: isEnabled, isPressed: configuration.isPressed, dimsWhenDisabled: style.dimsWhenDisabled))
        }

        private var foreground: Color {
            style.look == .main ? Theme.onAccent : Theme.soft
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
}

// The hover state of every button of the app (R733). A button shows a fill
// under the pointer, so the person sees what a click would hit. One rule
// decides the fill (ButtonFill.of) and one modifier draws it (HoverFill), for
// the buttons of FlareButtonStyle and for the buttons that draw their own
// label in the plain style of SwiftUI: links, chevrons, the tabs, the gear
// and the soft buttons of Settings. The fill is a background, so it never
// changes the size of a button, and it never shows on a disabled button.
// The rows of a list (ThingRow, WayOutRow, the Docker entry) had their own
// hover before this rule, with the same `Theme.hover`, and keep it.

/// HoverLook is the kind of fill of a button: the three looks of
/// FlareButtonStyle, and `row`, for a tab or a link that spans a row, which
/// takes the faint fill of a row under the pointer.
enum HoverLook {
    case main, neutral, plain, row
}

/// ButtonFill is the fill behind a button.
enum ButtonFill: Equatable {
    case clear, row, soft, softHover, accent, accentHover

    /// of gives the fill of a button of `look`. Under the pointer, or while
    /// it is pressed, an enabled button takes the hover form of its fill: the
    /// main look a lighter accent, the neutral look more of its soft fill,
    /// a plain glyph or link the soft fill, and a row the row fill. A
    /// disabled button keeps its fill at rest, also under the pointer,
    /// because a hover would offer a click that does nothing.
    static func of(_ look: HoverLook, hovered: Bool, pressed: Bool, enabled: Bool) -> ButtonFill {
        let lit = enabled && (hovered || pressed)
        switch look {
        case .main: return lit ? .accentHover : .accent
        case .neutral: return lit ? .softHover : .soft
        case .plain: return lit ? .soft : .clear
        case .row: return lit ? .row : .clear
        }
    }

    /// The color of the fill, from Theme, so it has a dark and a light form.
    var color: Color {
        switch self {
        case .clear: .clear
        case .row: Theme.hover
        case .soft: Theme.softFill
        case .softHover: Theme.softFillHover
        case .accent: Theme.accent
        case .accentHover: Theme.accentHover
        }
    }
}

/// HoverFill draws the fill of a button behind its label and follows the
/// pointer. `inset` draws the fill smaller than the label on every side (a
/// glyph in a large hit area); `outset` draws it wider at its two sides and
/// `outsetY` above and below (a link whose words touch its edges). None of
/// them changes the layout, because the fill is a background. `active` false
/// keeps the fill at rest, for a button that does nothing in its state but
/// is not disabled, so that its words do not dim.
struct HoverFill: ViewModifier {
    let look: HoverLook
    let corners: RectangleCornerRadii
    var inset: CGFloat = 0
    var outset: CGFloat = 0
    var outsetY: CGFloat = 0
    var pressed = false
    var active = true

    @State private var hovering = false
    @Environment(\.isEnabled) private var isEnabled

    func body(content: Content) -> some View {
        let fill = ButtonFill.of(look, hovered: hovering, pressed: pressed, enabled: isEnabled && active)
        content
            .background(
                UnevenRoundedRectangle(cornerRadii: corners, style: .continuous)
                    .fill(fill.color)
                    .padding(inset)
                    .padding(.horizontal, -outset)
                    .padding(.vertical, -outsetY))
            .onHover { hovering = $0 }
            // macOS sends no hover event to a disabled view and no exit to a
            // panel that closed, so a button that was disabled under the
            // pointer (Scan now during its scan) or a popover that closed
            // over a button would keep the fill after the pointer left.
            // Each of these drops it; the next move over the button
            // lights it again.
            .onChange(of: isEnabled && active) { _, on in
                if !on { hovering = false }
            }
            .onDisappear { hovering = false }
    }
}

extension HoverFill {
    /// Makes the fill with one radius at its four corners.
    init(
        look: HoverLook, radius: CGFloat, inset: CGFloat = 0, outset: CGFloat = 0, outsetY: CGFloat = 0,
        pressed: Bool = false, active: Bool = true
    ) {
        self.init(
            look: look, corners: .all(radius), inset: inset, outset: outset, outsetY: outsetY, pressed: pressed,
            active: active)
    }
}

extension RectangleCornerRadii {
    /// all gives one radius at the four corners.
    static func all(_ radius: CGFloat) -> RectangleCornerRadii {
        RectangleCornerRadii(topLeading: radius, bottomLeading: radius, bottomTrailing: radius, topTrailing: radius)
    }
}

extension View {
    /// hoverFill gives a button that draws its own label the hover of R733:
    /// the fill of `look` behind the label, lit under the pointer. It goes on
    /// the label of a button in the plain style, or on a Menu, whose label
    /// SwiftUI draws as a button.
    func hoverFill(
        _ look: HoverLook = .plain, radius: CGFloat = 6, inset: CGFloat = 0, outset: CGFloat = 0,
        outsetY: CGFloat = 0, active: Bool = true
    ) -> some View {
        modifier(HoverFill(look: look, radius: radius, inset: inset, outset: outset, outsetY: outsetY, active: active))
    }

    /// hoverFill with its own corners, for one part of a split button.
    func hoverFill(_ look: HoverLook, corners: RectangleCornerRadii) -> some View {
        modifier(HoverFill(look: look, corners: corners))
    }
}

/// IconButton is a glyph button: 28 by 28 points (24 by 24 inside a row, as
/// in an open entry of the Docker group view, R697), with a tooltip that is
/// also its VoiceOver label, because an icon has no words. While `spinning`
/// the small system spinner takes the place of the glyph (owner, 2026-11-17:
/// a turning arrow does not read as work in progress), and with Reduce
/// motion on the glyph stands still and the button says `busyWords` in words
/// (R674); then the button is as wide as its words.
///
/// The card's buttons take the neutral look. The header's "Scan now" is
/// `plain`: it draws the glyph as the gear next to it draws its own (13
/// points, muted, no fill until the pointer is on it, R733), so the two read
/// as a pair and neither is louder
/// than the other (R713).
struct IconButton: View {
    let symbol: String
    let help: String
    var spinning = false
    var enabled = true
    var plain = false
    /// The words that stand in for the turn with Reduce motion on: what the
    /// running work is, such as "Checking…" or "Scanning…".
    var busyWords = "Checking…"
    /// `.inRow` makes it 24 by 24 points, inside a row (proposal 4.3).
    var size: FlareButtonStyle.Size = .regular
    let action: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var look: CheckAgainLook { .of(checking: spinning, reduceMotion: reduceMotion, words: busyWords) }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                // The spinner exists only while the work runs, so it never
                // spins out of sight. The system spinner follows the color
                // scheme, as the colors of Theme do (R706).
                if look.turns {
                    ProgressView().controlSize(.small)
                } else {
                    Image(systemName: symbol)
                        .font(.system(size: plain ? 13 : 12, weight: .medium))
                }
                if let words = look.words {
                    Text(words)
                }
            }
            // The plain look of the style draws in the soft color of words;
            // the gear's glyph is muted, so a plain glyph takes that color.
            // A neutral button keeps the color of FlareButtonStyle.
            .foregroundStyle(plain ? AnyShapeStyle(Theme.muted) : AnyShapeStyle(.foreground))
            .frame(minWidth: size.height)
        }
        .buttonStyle(
            FlareButtonStyle(plain ? .plain : .neutral, size: size, iconOnly: look.words == nil, dimsWhenDisabled: !spinning))
        .disabled(!enabled)
        .help(help)
        .accessibilityLabel(help)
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
