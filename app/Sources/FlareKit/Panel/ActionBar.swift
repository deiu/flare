import SwiftUI

// The action bar at the bottom of the pane (prototype `.actions`): "Ignore"
// and "Check again" with words on the left, and the main button on the right,
// with the sign of the Return key, because Return presses it (M7, R798). The
// main button is the end button of the card (`cardEndButton`, B4, B5): the
// open button with its short fixed words (R736), "Open in Claude" with its
// menu, or "Copy prompt". In Task 1 the buttons only draw; Task 4 gives them
// their actions and the check results.

/// ActionBar is the bar of the actions of one update.
struct ActionBar: View {
    let thing: Thing
    let end: CardEndButton

    var body: some View {
        HStack(spacing: 8) {
            // The Docker group has no Ignore; the engine refuses it (M2).
            if showsIgnore(thing) {
                GhostButton(words: "Ignore", symbol: "eye.slash")
            }
            GhostButton(words: CheckWords.checkAgain, symbol: "arrow.clockwise")
            Spacer(minLength: 0)
            mainButton
        }
        .padding(.horizontal, 14)
        .frame(height: 54)
        .background(PanelTheme.actionBarFill)
        .overlay(alignment: .top) {
            Rectangle().fill(PanelTheme.line).frame(height: 1)
        }
    }

    @ViewBuilder private var mainButton: some View {
        switch end {
        case .open(let words, _):
            PrimaryButton(words: words.words, symbol: nil)
                .help(ifAny: end.help)
                .accessibilityLabel(end.spokenLabel ?? words.words)
        case .openInClaude:
            HStack(spacing: 0) {
                PrimaryButton(words: "Open in Claude", symbol: "sparkles", key: false, trailing: .split)
                    .help(ifAny: end.help)
                    .accessibilityLabel(end.spokenLabel ?? "Open in Claude")
                Image(systemName: "chevron.up")
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(PanelTheme.onAccent)
                    .frame(width: 26, height: 30)
                    .background(
                        UnevenRoundedRectangle(
                            cornerRadii: RectangleCornerRadii(bottomTrailing: 8, topTrailing: 8), style: .continuous
                        )
                        .fill(PanelTheme.accent)
                    )
                    .overlay(alignment: .leading) {
                        Rectangle().fill(PanelTheme.onAccent.opacity(0.22)).frame(width: 1)
                    }
                    .accessibilityLabel("More")
            }
        case .copyPrompt:
            PrimaryButton(words: "Copy prompt", symbol: "sparkles")
                .help(ifAny: end.help)
        case .none:
            EmptyView()
        }
    }
}

/// GhostButton is a quiet button of the action bar: a glyph and words, with
/// no fill until the pointer is over it.
private struct GhostButton: View {
    let words: String
    let symbol: String
    @State private var hovered = false

    var body: some View {
        Button {} label: {
            HStack(spacing: 6) {
                // The prototype's glyph is 14 points square; an SF Symbol of
                // that size is wider, so it takes a smaller size in a
                // frame of that width.
                Image(systemName: symbol)
                    .font(.system(size: 12))
                    .frame(width: 15)
                Text(words)
                    .font(PanelTheme.font(.small, .medium))
            }
            .foregroundStyle(hovered ? PanelTheme.t1 : PanelTheme.t2)
            .padding(.horizontal, 10)
            .frame(height: 30)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovered ? PanelTheme.hover : .clear)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
    }
}

/// PrimaryButton is the main button of the pane: the accent fill, its words
/// and, unless it is the left part of a split button, the sign of Return.
private struct PrimaryButton: View {
    enum Trailing { case rounded, split }

    let words: String
    let symbol: String?
    var key = true
    var trailing: Trailing = .rounded
    @State private var hovered = false

    var body: some View {
        let radius: CGFloat = 8
        let corners =
            trailing == .split
            ? RectangleCornerRadii(topLeading: radius, bottomLeading: radius)
            : .init(topLeading: radius, bottomLeading: radius, bottomTrailing: radius, topTrailing: radius)
        Button {} label: {
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    if let symbol {
                        Image(systemName: symbol)
                            .font(.system(size: 13, weight: .semibold))
                    }
                    Text(words)
                        .font(PanelTheme.font(.small, .semibold))
                }
                if key {
                    // The prototype's corner-down-left; SF's "return" is
                    // larger than the key sign holds.
                    Image(systemName: "arrow.turn.down.left")
                        .font(.system(size: 9.5, weight: .semibold))
                        .frame(minWidth: 18, minHeight: 18)
                        .background(
                            RoundedRectangle(cornerRadius: 5, style: .continuous)
                                .fill(PanelTheme.onAccent.opacity(0.16))
                        )
                }
            }
            .lineLimit(1)
            .foregroundStyle(PanelTheme.onAccent)
            .padding(.leading, 13)
            .padding(.trailing, key ? 6 : 12)
            .frame(height: 30)
            .background(
                UnevenRoundedRectangle(cornerRadii: corners, style: .continuous)
                    .fill(hovered ? PanelTheme.accentHi : PanelTheme.accent)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
    }
}
