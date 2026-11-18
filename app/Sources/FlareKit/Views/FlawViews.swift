import SwiftUI

// The flaws of a thing: the "What this fixes" part of the detail view
// and the full list that its "Show all" opens (stage 1 polish plan, Task 3;
// redesign, R696). The owner found the two bare numbers of the old "Fixes"
// row of little use, so each flaw says what it is, how serious, whether
// attackers use it, and its ID, because a developer searches by it (ruling
// of the stage 1 polish plan; the main view still never shows one). A flaw
// is two lines, so nine flaws take less room than six took before (mockup
// 3.4), and the whole row opens its advisory (proposal 4.6: "Details" means
// only the detail view).

/// FlawsSection is the part of the detail view under "What this fixes": the
/// count chips, the note of a host browser, the first flaws and a link that
/// opens all of them. The heading names no update, because the action can
/// also be to remove a package.
struct FlawsSection: View {
    let thing: Thing
    let showAll: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("What this fixes")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
            CountChipsView(chips: countChips(thing, lower: false))
            if let note = thing.note {
                // The chips above keep their numbers; this line is the one
                // hedge of a host browser (doubt-means-not-sure).
                Text(note)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !thing.flawList.isEmpty {
                FlawRows(flaws: Array(thing.flawList.prefix(Self.shown)), thing: thing)
            }
            if thing.flawList.count > Self.shown {
                Button(action: showAll) {
                    Text("Show all \(thing.flawList.count) flaws ›")
                        .font(Theme.text(.smallMedium))
                        .foregroundStyle(Theme.accent)
                        .frame(minHeight: 28)
                        .hoverFill(outset: 6)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 12)
        .padding(.bottom, 14)
    }

    /// How many flaws the detail view shows before "Show all": the most
    /// urgent ones, as the engine sorts them.
    static let shown = 3
}

/// FlawListView is every flaw of a thing, for the list that "Show all"
/// opens. The rows are lazy, because a real browser thing has hundreds of
/// flaws. The popover gives the header, with the number of flaws, and the
/// scroll view, so the chips here leave the total out (mockup 3.4).
struct FlawListView: View {
    let thing: Thing

    var body: some View {
        LazyVStack(alignment: .leading, spacing: 0) {
            CountChipsView(chips: countChips(thing, lower: true))
                .padding(.bottom, 6)
            ForEach(Array(thing.flawList.enumerated()), id: \.element.id) { index, flaw in
                if index > 0 {
                    Rule()
                }
                FlawRow(flaw: flaw, thing: thing)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }
}

/// FlawRows is a short list of flaw rows with a line between two rows.
struct FlawRows: View {
    let flaws: [Flaw]
    let thing: Thing

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(flaws.enumerated()), id: \.element.id) { index, flaw in
                if index > 0 {
                    Rule()
                }
                FlawRow(flaw: flaw, thing: thing)
            }
        }
    }
}

/// CountChipsView draws the count chips (R696): small soft capsules that
/// wrap to a second line when they do not fit, with the chip of the flaws
/// used in real attacks in warm red.
struct CountChipsView: View {
    let chips: [CountChip]

    var body: some View {
        ChipFlow(spacing: 6) {
            ForEach(Array(chips.enumerated()), id: \.offset) { _, chip in
                Text(chip.words)
                    .font(Theme.text(.caption))
                    .monospacedDigit()
                    .foregroundStyle(chip.urgent ? Theme.urgent : Theme.soft)
                    .lineLimit(1)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(Capsule().fill(Theme.softFill))
            }
        }
    }
}

/// ChipFlow lays its subviews out in lines, left to right, and starts a new
/// line when the next one does not fit. It reads only the ideal sizes of its
/// subviews in the pass that asks, and keeps no stored measure, so its height
/// is right on the first layout pass (R662).
struct ChipFlow: Layout {
    let spacing: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        arrange(width: proposal.width ?? .infinity, subviews: subviews).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let places = arrange(width: bounds.width, subviews: subviews).places
        for (subview, place) in zip(subviews, places) {
            subview.place(
                at: CGPoint(x: bounds.minX + place.origin.x, y: bounds.minY + place.origin.y),
                proposal: ProposedViewSize(place.size))
        }
    }

    /// arrange gives the frame of each subview in lines no wider than
    /// `width`, and the size of the whole. A subview wider than a line gets
    /// the line's width, so its words are cut in its own place.
    private func arrange(width: CGFloat, subviews: Subviews) -> (size: CGSize, places: [CGRect]) {
        var places: [CGRect] = []
        var x: CGFloat = 0
        var y: CGFloat = 0
        var lineHeight: CGFloat = 0
        var widest: CGFloat = 0
        for subview in subviews {
            var size = subview.sizeThatFits(.unspecified)
            size.width = min(size.width, width)
            if x > 0, x + size.width > width {
                y += lineHeight + spacing
                x = 0
                lineHeight = 0
            }
            places.append(CGRect(origin: CGPoint(x: x, y: y), size: size))
            x += size.width + spacing
            lineHeight = max(lineHeight, size.height)
            widest = max(widest, x - spacing)
        }
        return (CGSize(width: widest, height: places.isEmpty ? 0 : y + lineHeight), places)
    }
}

/// FlawRow is one flaw in two lines (R696): its level square, its title cut
/// to one line (the full title is in the tooltip), then its level, the words
/// of an attack or a malicious package, its ID, and the fixed version when it
/// says something new and fits whole (flawFixedWords). The whole row opens
/// the advisory; a row with an attack report has it in its context menu. The
/// ID keeps its room on the second line, so a long line never pushes it out.
struct FlawRow: View {
    let flaw: Flaw
    /// The thing of the flaw, whose title names the version of the fix.
    let thing: Thing

    var body: some View {
        let link = webLink(flaw.url)
        Group {
            if let link {
                Link(destination: link) { content(opens: true) }
                    .buttonStyle(.plain)
            } else {
                content(opens: false)
            }
        }
        .help(tooltip(link))
        .contextMenu {
            if let attack = webLink(flaw.attackURL) {
                Link("Attack report", destination: attack)
            }
            // The whole row is a link, so the ID can no longer be selected;
            // the menu copies it, because a developer searches by it.
            Button("Copy ID") { Opener.copy(flaw.id) }
        }
    }

    /// The tooltip has what the row may cut or leave out, the full title and
    /// the fix of the flaw in words (flawFixWords), and the address, so the
    /// person sees where the row goes.
    private func tooltip(_ link: URL?) -> String {
        var lines = [flaw.title]
        lines.append(flawFixWords(flaw))
        if let link { lines.append(link.absoluteString) }
        return lines.joined(separator: "\n")
    }

    private func content(opens: Bool) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            LevelSquare(level: flaw.level)
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
            VStack(alignment: .leading, spacing: 2) {
                Text(flaw.title)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.text)
                    .lineLimit(1)
                    .truncationMode(.tail)
                secondLine
            }
            Spacer(minLength: 0)
            if opens {
                Image(systemName: "arrow.up.right")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(Theme.quiet)
                    .accessibilityHidden(true)
            }
        }
        .padding(.vertical, 5)
        // A row that opens its advisory is a button, so it takes the row
        // hover of R733; a row with no link does nothing on a click.
        .hoverFill(.row, outset: 6, active: opens)
        .contentShape(Rectangle())
    }

    /// The second line: the level and the tags, then the ID, then the fixed
    /// words. The fixed words show whole or not at all, so no row ends in a
    /// cut stub such as "· f…" (controller ruling on R696); the tooltip keeps
    /// them. Without them, the ID keeps its room and the level words are cut
    /// first.
    private var secondLine: some View {
        ViewThatFits(in: .horizontal) {
            if let fixed = flawFixedWords(flaw, thing: thing) {
                secondLineParts(fixed: fixed)
            }
            secondLineParts(fixed: nil)
        }
        .font(Theme.text(.caption))
        .foregroundStyle(Theme.quiet)
    }

    private func secondLineParts(fixed: String?) -> some View {
        HStack(spacing: 0) {
            leadWords
                .lineLimit(1)
                .layoutPriority(2)
            Text(flaw.id)
                .font(Theme.text(.caption).monospaced())
                .lineLimit(1)
                .truncationMode(.middle)
                .layoutPriority(3)
            if let fixed {
                Text(" · \(fixed)")
                    .lineLimit(1)
            }
        }
    }

    /// The level, then "Malicious" or "Exploited" in warm red (R690) and
    /// "Likely to be used soon", each followed by a dot, before the ID.
    private var leadWords: Text {
        var words = Text("\(LevelSquare.word(flaw.level)) · ")
        if flaw.malicious {
            words = Text("\(words)\(Text("Malicious").font(Theme.text(.captionSemibold)).foregroundStyle(Theme.urgent)) · ")
        }
        if flaw.exploited {
            words = Text("\(words)\(Text("Exploited").font(Theme.text(.captionSemibold)).foregroundStyle(Theme.urgent)) · ")
        } else if flaw.likely {
            words = Text("\(words)Likely to be used soon · ")
        }
        return words
    }
}

/// LevelSquare is the small square of the level of a flaw. Warm red is not
/// used here: it is only for attacks and malicious software (README, "The
/// urgent color"), and the tag says when attackers use a flaw. The level
/// word beside it reads without color.
struct LevelSquare: View {
    let level: String

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 2, style: .continuous)
        Group {
            switch level {
            case "critical": shape.fill(Theme.apricot)
            case "high": shape.fill(Theme.apricot.opacity(0.7))
            case "medium": shape.fill(Theme.muted.opacity(0.6))
            case "low": shape.fill(Theme.faint.opacity(0.7))
            default: shape.strokeBorder(Theme.faint, style: StrokeStyle(lineWidth: 1.2, dash: [2, 1.5]))
            }
        }
        .frame(width: 8, height: 8)
    }

    /// word gives the level in words; a level that a later engine adds reads
    /// as not rated, as the counts line calls the unknown level.
    static func word(_ level: String) -> String {
        switch level {
        case "critical": "Critical"
        case "high": "High"
        case "medium": "Medium"
        case "low": "Low"
        default: "Not rated"
        }
    }

    static func textColor(_ level: String) -> Color {
        switch level {
        case "critical", "high": Theme.apricot
        default: Theme.muted
        }
    }
}

/// TagPill is a small soft label of a flaw, as the reason pill of a row but
/// smaller, because a flaw row is quieter than a thing row.
struct TagPill: View {
    let words: String
    let color: Color

    var body: some View {
        Text(words)
            .font(Theme.text(.captionSemibold))
            .foregroundStyle(color)
            .lineLimit(1)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(Capsule().fill(color.opacity(0.14)))
    }
}

/// WebLinkLabel opens a web page in the default browser; the app itself
/// makes no request. The pointer help shows the address, so the person sees
/// where the link goes before the click.
struct WebLinkLabel: View {
    let words: String
    let url: URL

    var body: some View {
        Link(destination: url) {
            Text("\(words) ↗")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.accent)
                .lineLimit(1)
                .hoverFill(outset: 6, outsetY: 3)
        }
        .buttonStyle(.plain)
        .help(url.absoluteString)
        .fixedSize()
    }
}
