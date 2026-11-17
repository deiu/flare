import SwiftUI

// "Then" under the card (popover redesign, spec 3.5; rulings R543 and R545):
// the 3 things after the card in the tab, each a ThingRowView, and the link
// to the whole list.

extension ReasonSign {
    /// The color of the sign (rulings R545 and R690): the color of the reason
    /// code, which is plain for a doubt (`not_sure`) too.
    var color: Color { ReasonColor.of(code) }
}

/// SignLabel is the sign of a row: its words in the reason color, with no
/// glyph in front (owner, 2026-11-12: "keep only the text"), as on the card
/// and in the headings of the whole list.
struct SignLabel: View {
    let sign: ReasonSign

    var body: some View {
        Text(sign.words)
            .font(Theme.text(.captionSemibold))
            .foregroundStyle(sign.color)
            .lineLimit(1)
            .fixedSize()
            .accessibilityLabel(sign.words)
    }
}

/// ThenList is the heading "Then", its rows and the link under them. The
/// heading hides with no row (ruling R543), and the link always shows, so
/// the whole list and its ignored things can be reached from every card.
/// It takes the things themselves, not IDs, so a render test can give it
/// a row of each sign.
struct ThenList: View {
    let things: [Thing]
    let linkWords: String
    /// Moves the card to the clicked thing (spec 3.5).
    let select: (Thing.ID) -> Void
    /// Opens the whole list of the tab.
    let openList: () -> Void
    /// The Docker group as it shows, when it is one of the rows: its row
    /// takes the sign and the effort of its main entry (ruling R571).
    var groups: [Thing.ID: ShownDockerGroup] = [:]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if !things.isEmpty {
                Text("Then")
                    .font(Theme.text(.captionSemibold))
                    .foregroundStyle(Theme.quiet)
                    .padding(.horizontal, 16)
                    .padding(.top, 8)
                    .padding(.bottom, 2)
                ForEach(things, id: \.id) { thing in
                    ThingRowView(thing: thing, group: groups[thing.id]) { select(thing.id) }
                }
            }
            Button(action: openList) {
                Text(linkWords)
                    .font(Theme.text(.smallMedium))
                    .foregroundStyle(Theme.accent)
                    .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
                    // As wide as the fill of the rows above it.
                    .hoverFill(.row, radius: 8, outset: 8)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .padding(.horizontal, 16)
            .padding(.bottom, 4)
        }
    }
}
