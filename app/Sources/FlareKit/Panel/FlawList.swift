import SwiftUI

// The flaws of an update in the pane (prototype `.sec` with `.chips` and
// `.flaw`): the heading, the count chips and the first 5 flaw rows (M19). A
// row is the level square, the title, then the level, the ID and the fixed
// words when they say something new (`flawFixedWords`, whole or not at all).
// Task 3 adds "Show all N flaws", the attack and malicious words of a row,
// and its context menu.

/// FlawList is the flaws section of one update, or nothing with no flaw.
struct FlawList: View {
    let thing: Thing

    /// How many flaws show before "Show all" (M19).
    static let shown = 5

    var body: some View {
        if let heading = flawsHeading(thing.flaws) {
            VStack(alignment: .leading, spacing: 0) {
                SectionHeading(words: heading)
                let chips = countChips(thing, lower: true)
                if !chips.isEmpty {
                    ChipFlow(spacing: 6) {
                        ForEach(Array(chips.enumerated()), id: \.offset) { _, chip in
                            PanelChip(chip: chip)
                        }
                    }
                    .padding(.bottom, 4)
                }
                ForEach(thing.flawList.prefix(Self.shown), id: \.id) { flaw in
                    PanelFlawRow(flaw: flaw, thing: thing)
                }
            }
        }
    }
}

/// PanelChip is one count chip: 22 points high with corners of 6, the chip
/// of the flaws used in real attacks in the attack tone.
private struct PanelChip: View {
    let chip: CountChip

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 6, style: .continuous)
        Text(chip.words)
            .font(PanelTheme.font(.caption, .medium))
            .monospacedDigit()
            .foregroundStyle(chip.urgent ? PanelTheme.attack : PanelTheme.t2)
            .lineLimit(1)
            .padding(.horizontal, 8)
            .frame(height: 22)
            .background(shape.fill(chip.urgent ? PanelTheme.attackTint : PanelTheme.soft))
            .overlay {
                if chip.urgent { shape.strokeBorder(PanelTheme.attackLine, lineWidth: 1) }
            }
    }
}

/// PanelFlawRow is one flaw in two lines, with a line above every row. The
/// first row has the line too: it parts the list from the chips, as the
/// approved pictures of the prototype show. The arrow opens the
/// advisory in the default browser, only for a web link (webLink).
private struct PanelFlawRow: View {
    let flaw: Flaw
    let thing: Thing

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 10) {
                    RoundedRectangle(cornerRadius: 2.5, style: .continuous)
                        .fill(levelColor)
                        .frame(width: 8, height: 8)
                    Text(flaw.title)
                        .font(PanelTheme.font(.body))
                        .foregroundStyle(PanelTheme.t1)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .lineBox(.body)
                }
                HStack(spacing: 10) {
                    Text(levelWords(flaw.level))
                    Text(flaw.id)
                        .font(PanelTheme.mono(.tiny))
                    if let fixed = flawFixedWords(flaw, thing: thing) {
                        Text(fixed)
                    }
                }
                .font(PanelTheme.font(.caption))
                .foregroundStyle(PanelTheme.t3)
                .lineLimit(1)
                .lineBox(.caption)
                .padding(.leading, 18)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let link = webLink(flaw.url) {
                Link(destination: link) {
                    Image(systemName: "arrow.up.right")
                        .font(.system(size: 11))
                        .foregroundStyle(PanelTheme.t4)
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(link.absoluteString)
                .accessibilityLabel("Open the advisory of \(flaw.id)")
            }
        }
        // The line above the row is 1 point of its height, as the
        // prototype's border-top, so the rows keep its rhythm.
        .padding(.top, 9)
        .padding(.bottom, 8)
        .overlay(alignment: .top) {
            Rectangle().fill(PanelTheme.line).frame(height: 1)
        }
    }

    /// The level square: red for a flaw used in real attacks, apricot for a
    /// critical one, a paler apricot for a high one, quiet for the rest, as
    /// the prototype's `.lv`. The level word beside it reads without color.
    /// The mix is in sRGB, as the prototype's color-mix(in srgb).
    private var levelColor: Color {
        if flaw.exploited { return PanelTheme.attack }
        switch flaw.level {
        case "critical": return PanelTheme.critical
        case "high": return PanelTheme.critical.mix(with: PanelTheme.t4, by: 0.45, in: .device)
        default: return PanelTheme.t4
        }
    }
}
