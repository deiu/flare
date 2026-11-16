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
    /// spinner of "Scan now", the turning "Check again"): it is disabled for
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
    /// disabled button is dimmed, and a pressed one a little less.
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
                .background(RoundedRectangle(cornerRadius: style.size.radius, style: .continuous).fill(fill))
                .contentShape(Rectangle())
                .opacity(FlareButtonStyle.opacity(isEnabled: isEnabled, isPressed: configuration.isPressed, dimsWhenDisabled: style.dimsWhenDisabled))
        }

        private var foreground: Color {
            style.look == .main ? Theme.onAccent : Theme.soft
        }

        private var fill: Color {
            switch style.look {
            case .main: Theme.accent
            case .neutral: Theme.softFill
            case .plain: .clear
            }
        }
    }
}

/// IconButton is a glyph button: 28 by 28 points (24 by 24 inside a row),
/// neutral, with a tooltip that is also its VoiceOver label, because an
/// icon has no words. While `spinning` the glyph turns, and with Reduce
/// motion on it stands still; the button keeps its size either way, so the
/// row around it does not move (CheckAgainLook, R674).
struct IconButton: View {
    let symbol: String
    let help: String
    var spinning = false
    var enabled = true
    /// `.inRow` makes it 24 by 24 points, inside a row (proposal 4.3).
    var size: FlareButtonStyle.Size = .regular
    /// `.plain` for a glyph that moves the person and does not act, as the
    /// step arrows of the card (mockup 1.2 draws them with no fill).
    var look: FlareButtonStyle.Look = .neutral
    /// The key that presses the button with no modifier, as the arrow keys
    /// step the card (R674). A disabled button ignores its key.
    var key: KeyEquivalent?
    /// The VoiceOver label when it differs from the tooltip, as "Copied"
    /// after a copy (R691); nil uses `help`.
    var spokenWords: String?
    let action: () -> Void

    @Environment(\.accessibilityReduceMotion) private var systemReduceMotion
    @Environment(\.forcedReduceMotion) private var forcedReduceMotion

    var body: some View {
        let spin = CheckAgainLook.of(checking: spinning, reduceMotion: forcedReduceMotion ?? systemReduceMotion)
        Button(action: action) {
            TurningGlyph(symbol: symbol, size: 12, turns: spin.turns)
                .frame(minWidth: size.height)
        }
        .buttonStyle(FlareButtonStyle(look, size: size, iconOnly: true, dimsWhenDisabled: !spinning))
        .disabled(!enabled)
        .plainKey(key)
        .help(help)
        .accessibilityLabel(spokenWords ?? help)
    }
}

/// TurningGlyph is a glyph that turns while `turns` is true, as the arrow of
/// "Check again" while its check runs (R674).
struct TurningGlyph: View {
    let symbol: String
    let size: CGFloat
    let turns: Bool

    /// The turn of the glyph. It is state of the view and not of the check,
    /// so a check that ends stops it at once.
    @State private var angle = 0.0

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: size, weight: .medium))
            .rotationEffect(.degrees(angle))
            .onChange(of: turns, initial: true) { _, on in
                if on {
                    withAnimation(.linear(duration: 1).repeatForever(autoreverses: false)) { angle = 360 }
                } else {
                    // A new animation of the same value ends the endless one.
                    withAnimation(.linear(duration: 0)) { angle = 0 }
                }
            }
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
    /// plainKey makes `key` with no modifier press the button, or does
    /// nothing with no key.
    @ViewBuilder fileprivate func plainKey(_ key: KeyEquivalent?) -> some View {
        if let key {
            keyboardShortcut(key, modifiers: [])
        } else {
            self
        }
    }
}

extension EnvironmentValues {
    /// Reduce motion as a render test sets it. The system value cannot be
    /// set in the environment, and the render tests must draw the Check
    /// again buttons in the form that a person with Reduce motion on sees,
    /// to show that the card row keeps its height; nil, the value of the
    /// app, reads the system setting.
    @Entry var forcedReduceMotion: Bool? = nil
}
