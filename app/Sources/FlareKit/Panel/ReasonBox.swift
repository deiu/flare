import SwiftUI

// The reason box of the pane (prototype `.why`): the reason in words, the
// effort in words, and the engine's sentence of the reason. The box takes the
// tone of its reason (`panelTone`, B6, R802): only a threat has a color (O7).

/// The colors of a tone. The tone itself is a rule (`panelTone`, in
/// Present/PanelRows.swift); the view only maps it to colors.
extension PanelTone {
    /// The color of the words.
    var words: Color {
        switch self {
        case .attack: PanelTheme.attack
        case .critical: PanelTheme.critical
        case .calm: PanelTheme.t1
        }
    }

    /// The fill of a box of this tone.
    var fill: Color {
        switch self {
        case .attack: PanelTheme.attackTint
        case .critical: PanelTheme.criticalTint
        case .calm: PanelTheme.calmTint
        }
    }

    /// The 1 point line around a box of this tone.
    var border: Color {
        switch self {
        case .attack: PanelTheme.attackLine
        case .critical: PanelTheme.criticalLine
        case .calm: PanelTheme.line
        }
    }
}

/// ReasonBox is the box of the reason of one update.
struct ReasonBox: View {
    let thing: Thing
    /// The engine's sentence of the reason code (`Presenter.sentence(for:)`).
    let sentence: String?

    var body: some View {
        let sign = ReasonSign.of(thing)
        let tone = panelTone(of: thing)
        let shape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .center, spacing: 14) {
                HStack(spacing: 7) {
                    if let symbol = ReasonSymbol.of(sign.code) {
                        Image(systemName: symbol)
                            .font(.system(size: 14, weight: .semibold))
                    }
                    Text(thing.reason.label)
                        .font(PanelTheme.font(.body, .semibold))
                        .lineBox(.body)
                }
                .foregroundStyle(tone.words)
                Spacer(minLength: 0)
                HStack(spacing: 6) {
                    Image(systemName: "clock")
                        .font(.system(size: 12))
                        .foregroundStyle(PanelTheme.t3)
                    Text(thing.effort.label)
                        .font(PanelTheme.font(.label))
                        .foregroundStyle(PanelTheme.t2)
                        .lineLimit(1)
                }
                .fixedSize()
            }
            if let sentence {
                Text(sentence)
                    .font(PanelTheme.font(.small))
                    .foregroundStyle(PanelTheme.t2)
                    .lineBox(.small)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
        }
        .padding(.top, 11)
        .padding(.horizontal, 14)
        .padding(.bottom, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(shape.fill(tone.fill))
        .overlay(shape.strokeBorder(tone.border, lineWidth: 1))
    }
}
