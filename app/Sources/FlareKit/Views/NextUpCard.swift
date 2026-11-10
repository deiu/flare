import SwiftUI

// The Next up card: the one thing to do first, above everything else (board
// D, "one card first; the rest waits"). Stage 1 has no "Tomorrow" button
// (app stages design, stage 1: no buttons that act), so the card has one
// button, and it only opens the detail view.

struct NextUpCard: View {
    let thing: Thing
    /// Nil when the card has one thing only: no step buttons then.
    var stepper: NextUpStepper?
    var step: (NextUpStepper.Direction) -> Void = { _ in }
    let open: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: 12) {
                ThingTile(thing: thing, size: 40, behind: Theme.cardFill)
                VStack(alignment: .leading, spacing: 4) {
                    HStack(spacing: 8) {
                        Text("NEXT UP")
                            .font(Theme.font(11, .medium))
                            .kerning(0.66)
                            .foregroundStyle(Theme.accent)
                        Spacer(minLength: 0)
                        ReasonPill(reason: thing.reason, notSure: thing.notSure)
                    }
                    RowTitleText(thing: thing, size: 18, weight: .semibold, lighter: .medium)
                        .foregroundStyle(Theme.text)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                    EffortLine(effort: thing.effort)
                }
            }
            // The button is as wide as its words and starts under the title,
            // because a full-width button was louder than the card's title
            // (owner, 2026-11-06: "it's too big now").
            Button(action: open) {
                HStack(spacing: 6) {
                    Image(systemName: "arrow.right.circle")
                        .font(.system(size: 12, weight: .semibold))
                    Text("How to fix").font(Theme.font(12, .semibold))
                }
                .foregroundStyle(Theme.ground)
                .padding(.horizontal, 12)
                .frame(minHeight: 28)
                .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.accent))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .padding(.leading, 52)
            if let stepper, stepper.showsButtons {
                HStack(spacing: 10) {
                    stepButton("Previous", symbol: "chevron.left", enabled: stepper.canGoPrevious, key: .leftArrow) {
                        step(.previous)
                    }
                    Text(stepper.position)
                        .font(Theme.font(11))
                        .foregroundStyle(Theme.muted)
                    stepButton("Next", symbol: "chevron.right", enabled: stepper.canGoNext, key: .rightArrow) {
                        step(.next)
                    }
                    Spacer(minLength: 0)
                }
                .padding(.leading, 52)
            }
        }
        .padding(.horizontal, 14)
        .padding(.top, 14)
        .padding(.bottom, 12)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Theme.cardFill))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(Theme.cardBorder))
        .padding(.horizontal, 8)
        .padding(.top, 6)
        .padding(.bottom, 4)
    }
}

extension NextUpCard {
    /// A link-style step button. The arrow keys are shortcuts of the two
    /// buttons, so they work while the popover window is key and no text
    /// field has the keyboard (the popover has none); no focus code is
    /// needed. A disabled button ignores its key.
    func stepButton(
        _ word: String, symbol: String, enabled: Bool, key: KeyEquivalent, action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: 3) {
                if key == .leftArrow { Image(systemName: symbol).font(.system(size: 9, weight: .semibold)) }
                Text(word).font(Theme.font(11, .medium))
                if key == .rightArrow { Image(systemName: symbol).font(.system(size: 9, weight: .semibold)) }
            }
            .foregroundStyle(enabled ? Theme.accent : Theme.muted.opacity(0.5))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .keyboardShortcut(key, modifiers: [])
    }
}

/// EffortLine is the effort with a small clock, as under the card title and
/// in the detail view of board D.
struct EffortLine: View {
    let effort: CodedLabel

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: "clock").font(.system(size: 11))
            Text(effort.label).font(Theme.font(12))
        }
        .foregroundStyle(Theme.muted)
    }
}
