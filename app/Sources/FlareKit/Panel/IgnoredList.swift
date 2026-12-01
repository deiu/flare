import SwiftUI

// The Ignored list in the list column (Part B row 26; R549, M5, B13). It
// takes the place of the tabs and the updates: a back row "‹ Ignored N" at
// the top, then each ignored update with today's second line and "Show
// again". Its rows are not selectable, so the pane keeps the selection of the
// shown tab. The column goes back to the updates when the last row leaves
// (`PanelModel.leaveIgnoredWhenEmpty`).

/// IgnoredBackRow is "‹ Ignored N" over the Ignored list (prototype
/// `.q-back`); a click shows the updates again.
struct IgnoredBackRow: View {
    /// The color of N: `t2`, not `t3`, because the row lies in the reach of
    /// the warm light of the corner (`EmberGlow`), under which `t3` on the
    /// hover fill is about 4.3 to 1 in the light scheme (`ThemeTests`).
    static let countColor = Theme.t2

    let count: Int
    let back: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: back) {
            HStack(spacing: 4) {
                // The prototype's glyph box is 15 points wide, which puts
                // the words 31 points in from the edge of the column.
                Image(systemName: "chevron.left")
                    .font(.system(size: 12, weight: .semibold))
                    .frame(width: 15)
                    .accessibilityHidden(true)
                Text("Ignored")
                    .font(Theme.font(.body, .semibold))
                Text("\(count)")
                    .font(Theme.font(.body, .medium))
                    .monospacedDigit()
                    .foregroundStyle(Self.countColor)
                Spacer(minLength: 0)
            }
            .foregroundStyle(Theme.t1)
            .padding(.horizontal, 8)
            .frame(height: 34)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovered ? Theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 4)
        .onHover { hovered = $0 }
        // The words of the old back button, so no new words come in.
        .help("Back")
        .accessibilityLabel("Back, Ignored, \(count)")
    }
}

/// IgnoredList is the rows of the ignored updates of every tab, most urgent
/// tab first (`ignoredRows`, R549), in a scroll view.
struct IgnoredList: View {
    let rows: [IgnoredRow]
    /// Nil hides "Show again", for a panel with no controller.
    let showAgain: ((IgnoredRow) -> Void)?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(rows) { row in
                    IgnoredRowLine(row: row, showAgain: showAgain)
                }
            }
            .padding(.horizontal, 8)
        }
        .scrollIndicators(.automatic)
        .scrollEdgeFade()
        .frame(maxHeight: .infinity)
    }
}

/// IgnoredRowLine is one ignored update (prototype `.ig-row`): its name, the
/// second line of `ignoredRowNote`, and "Show again". The pane of the Docker
/// group lists its ignored entries with it, with no tab in the second line
/// (`tab` false), so a row of an entry that the person ignored has none.
struct IgnoredRowLine: View {
    let row: IgnoredRow
    let showAgain: ((IgnoredRow) -> Void)?
    var tab = true

    var body: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 0) {
                Text(row.name)
                    .font(Theme.font(.body, .medium))
                    .foregroundStyle(Theme.t1)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .lineBox(.body)
                let note = ignoredRowNote(row, tab: tab)
                if !note.isEmpty {
                    Text(note)
                        .font(Theme.font(.caption))
                        .foregroundStyle(Theme.t3)
                        .lineBox((PanelTextSize.caption.points * 1.35).rounded(), size: .caption)
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let showAgain {
                Button(CheckWords.showAgain) { showAgain(row) }
                    .buttonStyle(PanelSmallButtonStyle())
                    .help("Stop ignoring this item")
                    .accessibilityLabel("Show \(row.name) again")
            }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 7)
        .frame(minHeight: 44)
    }
}

/// PanelSmallButtonStyle is the small button of a row (prototype `.btn`): 24
/// points high, `t2` words on `soft`, and `t1` on `softHi` while the pointer
/// is over it or it is pressed.
struct PanelSmallButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        Look(configuration: configuration)
    }

    private struct Look: View {
        let configuration: Configuration
        @State private var hovered = false

        var body: some View {
            let strong = hovered || configuration.isPressed
            configuration.label
                .font(Theme.font(.caption, .semibold))
                .foregroundStyle(strong ? Theme.t1 : Theme.t2)
                .lineLimit(1)
                .padding(.horizontal, 9)
                .frame(height: 24)
                .background(
                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                        .fill(strong ? Theme.softHi : Theme.soft))
                .fixedSize()
                .contentShape(Rectangle())
                .onHover { hovered = $0 }
        }
    }
}
