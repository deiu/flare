import SwiftUI

// The reason box of the pane (prototype `.why`): the reason in words, the
// effort in words, the engine's sentence of the reason, its detail, and the
// line of a place that the last scan did not check (`paneReason`, Part B rows
// 16 and 27). The box takes the tone of its reason (`panelTone`, B6, R802):
// only a threat has a color (O7).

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
    /// What the box says (`paneReason`).
    let reason: PaneReason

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
                    Text(reason.label)
                        .font(PanelTheme.font(.body, .semibold))
                        .lineBox(.body)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .foregroundStyle(tone.words)
                Spacer(minLength: 0)
                HStack(spacing: 6) {
                    Image(systemName: "clock")
                        .font(.system(size: 12))
                        .foregroundStyle(PanelTheme.t3)
                    Text(reason.effort)
                        .font(PanelTheme.font(.label))
                        .foregroundStyle(PanelTheme.t2)
                        .lineLimit(1)
                }
                .fixedSize()
            }
            if let sentence = reason.sentence {
                line(sentence, color: PanelTheme.t2)
            }
            // The detail comes after the sentence and is quieter, as the
            // prototype's second paragraph (`.why p + p`): the sentence says
            // what the reason means, the detail where it applies.
            if let detail = reason.detail {
                line(detail, color: PanelTheme.t3)
            }
            if let notChecked = reason.notChecked {
                PaneNotCheckedLine(notChecked: notChecked)
                    .padding(.top, 8)
            }
        }
        .padding(.top, 11)
        .padding(.horizontal, 14)
        .padding(.bottom, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(shape.fill(tone.fill))
        .overlay(shape.strokeBorder(tone.border, lineWidth: 1))
    }

    private func line(_ words: String, color: Color) -> some View {
        Text(words)
            .font(PanelTheme.font(.small))
            .foregroundStyle(color)
            .lineBox(.small)
            .fixedSize(horizontal: false, vertical: true)
            .textSelection(.enabled)
    }
}

/// PaneNotCheckedLine is the not checked line of a reason: a crossed eye, as
/// in the old detail view, the fixed title and the engine's sentence of its
/// code. Its list may be missing items, so it shows where the person reads
/// why the update is listed: in the reason box, and in an open Docker entry
/// (`dockerEntryReason`).
struct PaneNotCheckedLine: View {
    let notChecked: PaneNotChecked

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            Image(systemName: "eye.slash")
                .font(.system(size: 12))
                .foregroundStyle(PanelTheme.t3)
                .frame(width: 16)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 0) {
                Text(PaneNotChecked.title)
                    .font(PanelTheme.font(.small, .medium))
                    .foregroundStyle(PanelTheme.t2)
                    .lineBox(.small)
                if let sentence = notChecked.sentence {
                    Text(sentence)
                        .font(PanelTheme.font(.small))
                        .foregroundStyle(PanelTheme.t3)
                        .lineBox(.small)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                }
            }
        }
    }
}
