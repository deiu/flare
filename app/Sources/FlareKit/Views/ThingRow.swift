import SwiftUI

// Helpers of the rows of the popover (board D): the words of a row title, the
// chevron that says a row opens, and the small heading over a group of rows.

/// rowTitle gives the words of a row: the action title, with the name of the
/// thing in front only when the title does not already hold it. An engine
/// title such as "Update the Command Line Tools" would not say which
/// runtime it is about without the name, and "Update Chrome to …" already
/// says it. The name must be a whole word of the title: a thing "web" with
/// the title "Update website" still needs its name. A repo with a name is
/// the exception: its title is the name alone, because the owner wants the
/// lists to name the repos, and the action words ("Update the dependencies
/// of web") said the same for every repo (ruling R172). The engine keeps
/// those words for the agent and the notifications.
func rowTitle(_ thing: Thing) -> (lead: String?, title: String) {
    if thing.kind == "repo" && !thing.name.isEmpty {
        return (nil, thing.name)
    }
    let title = thing.action.title
    if thing.name.isEmpty || containsWord(title, thing.name) {
        return (nil, title)
    }
    return (thing.name, title)
}

/// containsWord reports whether `word` is in `text`, ignoring case, with no
/// letter or digit right before or after it.
private func containsWord(_ text: String, _ word: String) -> Bool {
    var searchRange = text.startIndex..<text.endIndex
    while let found = text.range(of: word, options: .caseInsensitive, range: searchRange) {
        let before = found.lowerBound == text.startIndex ? nil : text[text.index(before: found.lowerBound)]
        let after = found.upperBound == text.endIndex ? nil : text[found.upperBound]
        let isWordChar: (Character?) -> Bool = { $0.map { $0.isLetter || $0.isNumber } ?? false }
        if !isWordChar(before) && !isWordChar(after) {
            return true
        }
        searchRange = text.index(after: found.lowerBound)..<text.endIndex
    }
    return false
}

/// RowTitleText is the title of a row, of the Next up card and of the detail
/// view. When the name leads, the name and the action each take a text
/// style (R690), so a row can give them the same style or two.
struct RowTitleText: View {
    let thing: Thing
    /// The style of the name that leads, and of the action after it.
    let style: TextStyle
    let lighter: TextStyle

    var body: some View {
        let parts = rowTitle(thing)
        if let lead = parts.lead {
            Text("\(Text(lead).font(Theme.text(style)))\(Text(" · ").foregroundStyle(Theme.quiet))\(Text(parts.title).font(Theme.text(lighter)))")
        } else {
            Text(parts.title).font(Theme.text(style))
        }
    }
}

/// ThingRowView is the one row of a thing in the popover (R691): "Then" and
/// the whole list draw it. It is one line of 32 points, as in the mockups
/// (1.2 and 2.1). A click moves the card to the thing and never acts on the
/// Mac. The row shows no tier: the reason says why, and the tab says how bad.
struct ThingRowView: View {
    /// The two shapes of the row. A "Then" row says its reason, at its
    /// natural width, and has no chevron. A row of the whole list has no
    /// reason word, because the heading of its group says it, and has a
    /// chevron.
    enum Layout { case then, list }

    let thing: Thing
    /// The shown Docker group when `thing` is the group. Its row keeps a
    /// count line under the name, because that line is the summary of many
    /// entries, and takes the sign and the effort of its main entry (R571).
    var group: ShownDockerGroup?
    /// The thing on the card of the tab, marked with a thin accent bar at
    /// the leading edge (R552).
    var isCard = false
    var layout: Layout = .then
    let select: () -> Void

    @State private var hovering = false

    /// The effort sits right-aligned in a column at least this wide, so the
    /// efforts of a list line up (mockup, 62 points).
    static let effortMinWidth: CGFloat = 62
    /// A reason or an effort wider than this is cut with "…" in its own
    /// place, so a long engine label of an unknown code never pushes the
    /// name out or overlaps the next column (builder). The widest known
    /// words, "Critical (deps)" and "Code change", fit with room to spare.
    static let reasonMaxWidth: CGFloat = 110
    static let effortMaxWidth: CGFloat = 90
    /// The least width that a reason or an effort keeps when the name needs
    /// room (builder): wide enough for every word that the app knows
    /// ("Critical (deps)" is 79 points, "Code change" 69), so only a long
    /// label of an unknown code shrinks.
    static let reasonLeastWidth: CGFloat = 80
    static let effortLeastWidth: CGFloat = 70

    /// The width of `words` in a row's trailing text styles, for the test.
    static func measure(_ words: String, size: CGFloat, weight: NSFont.Weight) -> CGFloat {
        let font = NSFont.systemFont(ofSize: size, weight: weight)
        return ceil(NSAttributedString(string: words, attributes: [.font: font]).size().width)
    }

    var body: some View {
        let words = group?.main ?? thing
        Button(action: select) {
            HStack(spacing: 10) {
                ThingIcon(thing: thing, size: 20)
                VStack(alignment: .leading, spacing: 1) {
                    // A repo or an app always has a name; a thing with none
                    // shows its action title, so the row never reads blank.
                    Text(thing.name.isEmpty ? rowTitle(thing).title : thing.name)
                        .font(Theme.text(.bodyMedium))
                        .foregroundStyle(Theme.text)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    // The count of the group may take two lines, so it
                    // shows whole.
                    if let group {
                        Text(dockerRowLine(group))
                            .font(Theme.text(.caption))
                            .foregroundStyle(Theme.quiet)
                            .lineLimit(2)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                // The name takes what is left and wins over the words after
                // it, which shrink to their least width first: the reason,
                // then the effort. Only a label that the app does not know
                // is wider than its least width, so a known word never
                // shrinks.
                .frame(maxWidth: .infinity, alignment: .leading)
                .layoutPriority(2)
                if layout == .then {
                    let sign = ReasonSign.of(words)
                    let width = min(Self.measure(sign.words, size: 11, weight: .semibold), Self.reasonMaxWidth)
                    Text(sign.words)
                        .font(Theme.text(.captionSemibold))
                        .foregroundStyle(sign.color)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        // A frame with a maximum fills up to it, so the width
                        // is set from the measured words: natural, and at
                        // most the maximum, where the words are cut. It may
                        // shrink to its least width for the name.
                        .frame(
                            minWidth: min(width, Self.reasonLeastWidth), idealWidth: width, maxWidth: width,
                            alignment: .leading)
                        .layoutPriority(0)
                        .accessibilityLabel(sign.words)
                }
                let effort = shortEffort(words.effort)
                let effortWidth = max(Self.effortMinWidth, min(Self.measure(effort, size: 11, weight: .regular), Self.effortMaxWidth))
                Text(effort)
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.quiet)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(
                        minWidth: min(effortWidth, Self.effortLeastWidth), idealWidth: effortWidth, maxWidth: effortWidth,
                        alignment: .trailing)
                    .layoutPriority(1)
                if layout == .list {
                    Chevron()
                }
            }
            .padding(.horizontal, 8)
            .frame(minHeight: 32)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovering ? Theme.hover : .clear))
            .overlay(alignment: .leading) {
                if isCard {
                    RoundedRectangle(cornerRadius: 1.5).fill(Theme.accent).frame(width: 3).padding(.vertical, 6)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .padding(.horizontal, 8)
        .help("Show on the card")
        .accessibilityValue(isCard ? "On the card" : "")
    }
}

/// Chevron is the quiet arrow at the end of a row that opens something.
struct Chevron: View {
    var body: some View {
        Image(systemName: "chevron.right")
            .font(.system(size: 11, weight: .semibold))
            .foregroundStyle(Theme.faint)
            .frame(width: 16)
    }
}

/// SectionLabel is the small heading over a group of rows, with an optional
/// count on the right (board D: "On this Mac", "In your code · 12 repos").
struct SectionLabel: View {
    let title: String
    var trailing: String? = nil

    var body: some View {
        HStack {
            Text(title).font(Theme.text(.captionSemibold))
            Spacer()
            if let trailing {
                Text(trailing).font(Theme.text(.caption))
            }
        }
        .foregroundStyle(Theme.quiet)
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .padding(.bottom, 4)
    }
}
