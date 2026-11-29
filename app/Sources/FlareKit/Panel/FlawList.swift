import SwiftUI

// The flaws of an update in the pane (prototype `.sec` with `.chips` and
// `.flaw`; Part B row 37): the heading of `paneParts` ("Fixes N flaws", or
// "Fixed N flaws" over the snapshot of a fixed result), the count chips, the note of a host
// browser, the first 5 flaw rows and "Show all N flaws", which unfolds the
// rest in place (`paneFlawsShown`, M19; the state is `PanelModel.allFlaws`).
// A row is the level square (`flawMark`), the title, then the level, the
// tags (`flawTags`), the ID and the fixed words when they say something new
// (`flawFixedWords`, whole or not at all). The whole row opens the advisory,
// as today, and its context menu has "Attack report" and "Copy ID". After
// "Show all N flaws", "Show the first 5" folds the list again.
//
// The rows are lazy, as those of the old full flaw list (`FlawListView`): a
// real browser has hundreds of flaws, and the pane's scroll view builds only
// the rows that come into view.

/// FlawList is the flaws section of one update, or nothing with no flaw.
struct FlawList: View {
    let thing: Thing
    /// The heading of the section (`PaneParts.flawsHeading`); nil draws
    /// nothing.
    let heading: String?
    /// True when the person unfolded every flaw of this update.
    let showsAll: Bool
    /// Unfolds every flaw of this update ("Show all N flaws").
    let showAll: () -> Void
    /// Folds the flaws again ("Show the first 5").
    let fold: () -> Void

    var body: some View {
        if let heading {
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
                if let note = thing.note {
                    // The chips above keep their numbers; this line is the
                    // one hedge of a host browser (Part B row 15,
                    // doubt-means-not-sure), under the chips as today.
                    Text(note)
                        .font(PanelTheme.font(.small))
                        .foregroundStyle(PanelTheme.t3)
                        .lineBox(.small)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .padding(.top, 4)
                        .padding(.bottom, 8)
                }
                let shown = paneFlawsShown(total: thing.flawList.count, showAll: showsAll)
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(thing.flawList.prefix(shown.count), id: \.id) { flaw in
                        PanelFlawRow(flaw: flaw, thing: thing)
                    }
                }
                if let link = shown.link {
                    MoreLink(words: link.words, action: link == .showFirst ? fold : showAll)
                        .padding(.top, 6)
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
/// approved pictures of the prototype show. A row whose advisory is a web
/// page (`webLink`) opens it in the default browser on a click anywhere on
/// the row, and shows the arrow; a row with no web page does nothing on a
/// click.
private struct PanelFlawRow: View {
    let flaw: Flaw
    let thing: Thing
    @State private var hovered = false
    /// Each press of the row and of its menu makes the row of the pane the
    /// person's choice first (`PanePress`, R810, each press claims its row).
    /// The row opens its page through `openURL`, as a `Link` does.
    @Environment(\.panePress) private var press
    @Environment(\.openURL) private var openURL

    var body: some View {
        let link = webLink(flaw.url)
        Group {
            if let link {
                Button {
                    press { openURL(link) }
                } label: {
                    content(opens: true)
                }
                .buttonStyle(.plain)
                .onHover { hovered = $0 }
                .accessibilityRemoveTraits(.isButton)
                .accessibilityAddTraits(.isLink)
            } else {
                content(opens: false)
            }
        }
        .help(flawTooltip(flaw))
        .contextMenu {
            if let attack = webLink(flaw.attackURL) {
                Button("Attack report") { press { openURL(attack) } }
            }
            // The whole row is a link, so the ID cannot be selected; the
            // menu copies it, because a developer searches by it.
            Button("Copy ID") { press { Opener.copy(flaw.id) } }
        }
    }

    private func content(opens: Bool) -> some View {
        HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 10) {
                    PanelFlawMark(mark: flawMark(flaw))
                    Text(flaw.title)
                        .font(PanelTheme.font(.body))
                        .foregroundStyle(PanelTheme.t1)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .lineBox(.body)
                }
                secondLine
                    .padding(.leading, 18)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if opens {
                Image(systemName: "arrow.up.right")
                    .font(.system(size: 11))
                    .foregroundStyle(hovered ? PanelTheme.t2 : PanelTheme.t4)
                    .frame(width: 24, height: 24)
                    .accessibilityHidden(true)
            }
        }
        // The line above the row is 1 point of its height, as the
        // prototype's border-top, so the rows keep its rhythm.
        .padding(.top, 9)
        .padding(.bottom, 8)
        .background(
            RoundedRectangle(cornerRadius: 6, style: .continuous)
                .fill(hovered ? PanelTheme.hover : .clear)
                .padding(.top, 1)
                .padding(.horizontal, -6)
        )
        .overlay(alignment: .top) {
            Rectangle().fill(PanelTheme.line).frame(height: 1)
        }
        .contentShape(Rectangle())
    }

    /// The second line: the level and the tags, then the ID, then the fixed
    /// words. The fixed words show whole or not at all, so no row ends in a
    /// cut stub (controller ruling on R696); the tooltip keeps them. Without
    /// them, the ID keeps its room and the level words are cut first.
    private var secondLine: some View {
        ViewThatFits(in: .horizontal) {
            if let fixed = flawFixedWords(flaw, thing: thing) {
                secondLineParts(fixed: fixed)
            }
            secondLineParts(fixed: nil)
        }
        .font(PanelTheme.font(.caption))
        .foregroundStyle(PanelTheme.t3)
        .lineBox(.caption)
    }

    private func secondLineParts(fixed: String?) -> some View {
        HStack(spacing: 10) {
            HStack(spacing: 10) {
                Text(levelWords(flaw.level))
                ForEach(flawTags(flaw), id: \.words) { tag in
                    Text(tag.words)
                        .font(PanelTheme.font(.caption, tag.attack ? .semibold : .regular))
                        .foregroundStyle(tag.attack ? PanelTheme.attack : PanelTheme.t3)
                }
            }
            .lineLimit(1)
            .layoutPriority(2)
            Text(flaw.id)
                .font(PanelTheme.mono(.tiny))
                .lineLimit(1)
                .truncationMode(.middle)
                .layoutPriority(3)
            if let fixed {
                Text(fixed)
                    .lineLimit(1)
                    .fixedSize()
            }
        }
    }
}

/// PanelFlawMark is the 8 point square of a flaw row, after `flawMark`: the
/// colors of the prototype's `.lv`, and a dashed outline for a level that is
/// not rated, as today's square. The mix is in sRGB, as the prototype's
/// color-mix(in srgb).
struct PanelFlawMark: View {
    let mark: FlawMark

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 2.5, style: .continuous)
        Group {
            switch mark {
            case .attack: shape.fill(PanelTheme.attack)
            case .critical: shape.fill(PanelTheme.critical)
            case .high: shape.fill(PanelTheme.critical.mix(with: PanelTheme.t4, by: 0.45, in: .device))
            case .quiet: shape.fill(PanelTheme.t4)
            case .unrated: shape.strokeBorder(PanelTheme.t4, style: StrokeStyle(lineWidth: 1.2, dash: [2, 1.5]))
            }
        }
        .frame(width: 8, height: 8)
        .accessibilityHidden(true)
    }
}
