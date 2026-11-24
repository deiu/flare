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
    /// While true, the ring of a running scan takes the place of the symbol
    /// (R784).
    var busy = false

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(Theme.surface.mix(with: tint, by: 0.14))
                .frame(width: 36, height: 36)
                .overlay {
                    if busy {
                        ScanRing(size: 18, lineWidth: 2.5)
                    } else {
                        Image(systemName: symbol)
                            .font(.system(size: 15, weight: .semibold))
                            .foregroundStyle(tint)
                    }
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
/// (spec 3.2, ruling R549). With no code folder, Flare checks no code, so
/// the words speak of the Mac only; the quiet row under the block says that
/// Flare checks no code, so the block does not say it too (welcome design,
/// section 8, R746).
struct AllClearView: View {
    var ignoredCount = 0
    var openIgnored: () -> Void = {}
    var noCodeFolders = false

    var body: some View {
        let words = allClearWords(ignoredCount: ignoredCount, noCodeFolders: noCodeFolders)
        if ignoredCount == 0 {
            MessageBlock(symbol: "checkmark", title: words.title, line: words.line)
        } else {
            VStack(alignment: .leading, spacing: 0) {
                MessageBlock(symbol: "checkmark", title: words.title, line: words.line)
                    .padding(.bottom, -12)
                IgnoredLink(count: ignoredCount, open: openIgnored)
                    .padding(.bottom, 8)
            }
        }
    }
}

/// allClearWords gives the title and the line of the all clear block; see
/// AllClearView for why each case says what it says.
func allClearWords(ignoredCount: Int, noCodeFolders: Bool) -> (title: String, line: String?) {
    if ignoredCount > 0 { return ("Nothing to fix", nil) }
    if noCodeFolders { return ("Nothing to do on your Mac", "Your Mac is up to date as far as Flare can see.") }
    return ("Nothing to do", "Your Mac and code are up to date as far as Flare can see.")
}

/// EmptyTabBlock is the calm block of a tab with no thing while another tab
/// has some (ruling R549): the title of the tab, "Fixed, or ignored by you.",
/// then its ways out as rows: the tab that `emptyTabLink` names, and the
/// ignored things when there are some (mockup 2.2, R694). A row that spans
/// the popover is an easier target than two short links.
struct EmptyTabBlock: View {
    let tab: UrgencyTab
    /// The tab to link to and its count; nil gives no row.
    let link: (tab: UrgencyTab, count: Int)?
    let ignoredCount: Int
    let choose: (UrgencyTab) -> Void
    let openIgnored: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            MessageBlock(symbol: "checkmark", title: tab.emptyTitle, line: "Fixed, or ignored by you.")
            if let link {
                WayOutRow(title: link.tab.title, count: link.count, quiet: false) { choose(link.tab) }
                    .help("Go to the \(link.tab.title) tab")
            }
            if ignoredCount > 0 {
                WayOutRow(title: "Ignored", count: ignoredCount, quiet: true, action: openIgnored)
                    .help("Show the ignored items")
            }
        }
    }
}

/// WayOutRow is one way out of an empty tab: its title, its count and a
/// chevron, on one row of 32 points with a line above it, as the rows of
/// the lists (mockup 2.2). The ignored things have a quieter title, because
/// they are not a list of things to fix.
struct WayOutRow: View {
    let title: String
    let count: Int
    let quiet: Bool
    let action: () -> Void

    @State private var hovering = false

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) {
                Text(title)
                    .font(Theme.text(.body))
                    .foregroundStyle(quiet ? Theme.muted : Theme.text)
                Spacer(minLength: 0)
                Text("\(count)")
                    .font(Theme.text(.caption))
                    .monospacedDigit()
                    .foregroundStyle(Theme.quiet)
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(Theme.quiet)
            }
            .padding(.horizontal, 16)
            .frame(maxWidth: .infinity, minHeight: 32)
            .background(hovering ? Theme.hover : .clear)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .overlay(alignment: .top) { Rule() }
        .onHover { hovering = $0 }
        .accessibilityLabel("\(title), \(count)")
    }
}

/// IgnoredLink is the quiet line "Ignored · N ›" that opens the list of the
/// ignored things of every tab (ruling R549).
struct IgnoredLink: View {
    let count: Int
    let open: () -> Void

    var body: some View {
        QuietLink(words: "Ignored · \(count) ›", color: Theme.quiet, action: open)
            .help("Show the ignored items")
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
                .hoverFill(.row, radius: 8, outset: 8)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.leading, 64)
        .padding(.trailing, 16)
    }
}
