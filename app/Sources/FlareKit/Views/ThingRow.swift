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
