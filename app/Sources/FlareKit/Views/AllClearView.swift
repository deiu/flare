import SwiftUI

// The calm block that takes the place of the lists when there is nothing to
// list: the all-clear view of board D, and the same block for the first scan,
// an engine that needs an update and an engine missing from the bundle.

/// MessageBlock is a tile with a glyph, a title and one line under it, as
/// the "Nothing urgent today" block of board D.
struct MessageBlock: View {
    let symbol: String
    let title: String
    let line: String?
    var tint: Color = Theme.accent

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(Theme.surface.mix(with: tint, by: 0.14))
                .frame(width: 36, height: 36)
                .overlay {
                    Image(systemName: symbol)
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(tint)
                }
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(Theme.text(.title))
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                if let line {
                    Text(line)
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .padding(.top, 12)
        .padding(.bottom, 20)
    }
}

/// AllClearView is shown when no tab has a thing. Board D's words ("Nothing
/// urgent today. Done, or moved to tomorrow.") are for a day whose This week
/// and Later lists still have things; here every list is empty, so the words
/// say that (plan task 6). When the person ignored things, Flare does not
/// say "up to date": the title is "Nothing to fix", with no second line, and
/// the link to the ignored things, so "Show again" can always be reached
/// (spec 3.2, ruling R549).
struct AllClearView: View {
    var ignoredCount = 0
    var openIgnored: () -> Void = {}

    var body: some View {
        if ignoredCount == 0 {
            MessageBlock(
                symbol: "checkmark",
                title: "Nothing to do",
                line: "Your Mac and code are up to date as far as Flare can see.")
        } else {
            VStack(alignment: .leading, spacing: 0) {
                MessageBlock(symbol: "checkmark", title: "Nothing to fix", line: nil)
                    .padding(.bottom, -12)
                IgnoredLink(count: ignoredCount, open: openIgnored)
                    .padding(.bottom, 8)
            }
        }
    }
}

/// EmptyTabBlock is the calm block of a tab with no thing while another tab
/// has some (ruling R549): the title of the tab, "Fixed, or ignored by you.",
/// a link to the tab that `emptyTabLink` names, and the ignored things when
/// there are some.
struct EmptyTabBlock: View {
    let tab: UrgencyTab
    /// The tab to link to and its count; nil gives no link.
    let link: (tab: UrgencyTab, count: Int)?
    let ignoredCount: Int
    let choose: (UrgencyTab) -> Void
    let openIgnored: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            MessageBlock(symbol: "checkmark", title: tab.emptyTitle, line: "Fixed, or ignored by you.")
                .padding(.bottom, -12)
            if let link {
                QuietLink(words: "\(link.tab.title) · \(link.count) ›", color: Theme.accent) { choose(link.tab) }
            }
            if ignoredCount > 0 {
                IgnoredLink(count: ignoredCount, open: openIgnored)
            }
            Spacer().frame(height: 8)
        }
    }
}

/// IgnoredLink is the quiet line "Ignored · N ›" that opens the list of the
/// ignored things of every tab (ruling R549).
struct IgnoredLink: View {
    let count: Int
    let open: () -> Void

    var body: some View {
        QuietLink(words: "Ignored · \(count) ›", color: Theme.quiet, action: open)
    }
}

/// QuietLink is a line of words that opens something, under a calm block.
/// It starts where the title of the block starts, past the tile.
struct QuietLink: View {
    let words: String
    let color: Color
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(words)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(color)
                .frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.leading, 64)
        .padding(.trailing, 16)
    }
}
