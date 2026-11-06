import SwiftUI

// One thing as a row of the popover (board D): the tile, what to do, the
// reason label and the effort, and a chevron that says the row opens.

/// rowTitle gives the words of a row: the action title, with the name of the
/// thing in front only when the title does not already hold it. An engine
/// title such as "Upgrade to a supported major (3.12.6)" would not say which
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
/// view. When the name leads, it has the weight of the title and the action
/// is one step lighter, as the rows of board D.
struct RowTitleText: View {
    let thing: Thing
    let size: CGFloat
    let weight: Font.Weight
    let lighter: Font.Weight

    var body: some View {
        let parts = rowTitle(thing)
        if let lead = parts.lead {
            Text("\(Text(lead).font(Theme.font(size, weight)))\(Text(" · ").foregroundStyle(Theme.faint))\(Text(parts.title).font(Theme.font(size, lighter)))")
        } else {
            Text(parts.title).font(Theme.font(size, weight))
        }
    }
}

/// ThingRow is one thing in a list. It is a button only to open the detail
/// view; it never acts on the Mac.
struct ThingRow: View {
    let thing: Thing
    let open: () -> Void

    @State private var hovering = false

    var body: some View {
        Button(action: open) {
            HStack(spacing: 10) {
                ThingTile(thing: thing, size: 28, behind: hovering ? Theme.surface.mix(with: .white, by: 0.045) : Theme.surface)
                VStack(alignment: .leading, spacing: 3) {
                    RowTitleText(thing: thing, size: 13, weight: .medium, lighter: .regular)
                        .foregroundStyle(Theme.text)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    HStack(spacing: 8) {
                        // The reason says why the thing is on the list, so
                        // when the row is too narrow the effort gives way.
                        ReasonPill(reason: thing.reason, notSure: thing.notSure)
                            .layoutPriority(1)
                        Spacer(minLength: 0)
                        Text(thing.effort.label)
                            .font(Theme.font(11))
                            .foregroundStyle(Theme.quiet)
                            .lineLimit(1)
                    }
                }
                Chevron()
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
            .frame(minHeight: 48)
            .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(hovering ? Theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .padding(.horizontal, 8)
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
            Text(title).font(Theme.font(12, .medium))
            Spacer()
            if let trailing {
                Text(trailing).font(Theme.font(12))
            }
        }
        .foregroundStyle(Theme.quiet)
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .padding(.bottom, 4)
    }
}
