import SwiftUI

// "Then" under the card (popover redesign, spec 3.5; rulings R543 and R545):
// the 3 things after the card in the tab, each with its icon, its name, the
// sign of its reason and its short effort, and the link to the whole list.

extension ReasonSign {
    /// The color of the sign (ruling R545): the color of the reason label,
    /// and the not sure color for a thing in doubt, whose code is
    /// `not_sure` and has no reason color of its own. It is on the main
    /// actor, as the label color that it reads.
    @MainActor var color: Color {
        code == "not_sure" ? Theme.notSure : ReasonColor.of(code)
    }
}

/// SignLabel is the sign of a row: the glyph and its words in the reason
/// color. The bolt of `exploited` has no words, because it is the common
/// case (spec 5.2); VoiceOver still reads the reason.
struct SignLabel: View {
    let sign: ReasonSign
    /// The engine's words of the reason, for VoiceOver.
    let reason: String

    var body: some View {
        HStack(spacing: 3) {
            Image(systemName: sign.symbol).font(.system(size: 10, weight: .semibold))
            if let words = sign.words {
                Text(words).font(Theme.font(11, .medium))
            }
        }
        .foregroundStyle(sign.color)
        .lineLimit(1)
        .fixedSize()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(sign.words ?? reason)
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
                    .font(Theme.font(12, .medium))
                    .foregroundStyle(Theme.quiet)
                    .padding(.horizontal, 16)
                    .padding(.top, 8)
                    .padding(.bottom, 2)
                ForEach(things, id: \.id) { thing in
                    ThenRow(thing: thing, group: groups[thing.id]) { select(thing.id) }
                }
            }
            Button(action: openList) {
                Text(linkWords)
                    .font(Theme.font(12, .medium))
                    .foregroundStyle(Theme.accent)
                    .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .padding(.horizontal, 16)
            .padding(.bottom, 4)
        }
    }
}

/// ThenRow is one thing under "Then": a click moves the card to it, and
/// never acts on the Mac. It has no reason label and no severity square
/// (spec 3.5); the sign says why, and the tab says how bad.
struct ThenRow: View {
    let thing: Thing
    /// The shown Docker group when `thing` is the group.
    var group: ShownDockerGroup?
    let select: () -> Void

    @State private var hovering = false

    var body: some View {
        Button(action: select) {
            HStack(spacing: 10) {
                ThingIcon(thing: thing, size: 22)
                // A repo or an app always has a name; a thing with none
                // shows its action title, so the row never reads blank.
                Text(thing.name.isEmpty ? rowTitle(thing).title : thing.name)
                    .font(Theme.font(13))
                    .foregroundStyle(Theme.text)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 8)
                let words = group?.main ?? thing
                SignLabel(sign: ReasonSign.of(words), reason: words.reason.label)
                Text(shortEffort(words.effort))
                    .font(Theme.font(11))
                    .foregroundStyle(Theme.quiet)
                    .lineLimit(1)
                    .fixedSize()
            }
            .padding(.horizontal, 8)
            .frame(minHeight: 34)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovering ? Theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .padding(.horizontal, 8)
        .help("Show on the card")
    }
}
