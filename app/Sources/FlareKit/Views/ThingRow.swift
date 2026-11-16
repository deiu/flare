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

/// ThingRowView is the one row of a thing in the popover (R691): "Then",
/// the whole list and the empty tab draw it. It is one line of 32 points:
/// the icon, the name, the reason word and the short effort in two columns
/// of fixed width, so they line up from row to row, and a chevron. A click
/// moves the card to the thing and never acts on the Mac. The reason says
/// why and the tab says how bad, so the row shows no tier.
struct ThingRowView: View {
    let thing: Thing
    /// The shown Docker group when `thing` is the group. Its row keeps a
    /// count line under the name, because that line is the summary of many
    /// entries, and takes the sign and the effort of its main entry (R571).
    var group: ShownDockerGroup?
    /// The thing on the card of the tab, marked with a thin accent bar at
    /// the leading edge (R552).
    var isCard = false
    let select: () -> Void

    @State private var hovering = false

    /// The widths of the two trailing columns, measured on the longest
    /// words of the app, "Critical (deps)" and "Code change" (builder), in
    /// the styles that the row draws them in. A test holds them against
    /// every word that a row can show.
    static let reasonColumn = measure("Critical (deps)", size: 11, weight: .semibold)
    static let effortColumn = measure("Code change", size: 11, weight: .regular)

    static func measure(_ words: String, size: CGFloat, weight: NSFont.Weight) -> CGFloat {
        let font = NSFont.systemFont(ofSize: size, weight: weight)
        return ceil(NSAttributedString(string: words, attributes: [.font: font]).size().width)
    }

    var body: some View {
        let words = group?.main ?? thing
        Button(action: select) {
            HStack(spacing: 8) {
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
                Spacer(minLength: 8)
                SignLabel(sign: ReasonSign.of(words))
                    .frame(width: Self.reasonColumn, alignment: .leading)
                Text(shortEffort(words.effort))
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.quiet)
                    .lineLimit(1)
                    .fixedSize()
                    .frame(width: Self.effortColumn, alignment: .leading)
                Chevron()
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
