import SwiftUI

// The pane of an empty tab (Part B row 40; M21, R804): today's calm block with
// its ways out, in the prototype's `.rest` look, centered in the pane. The
// title is the tab's (`UrgencyTab.emptyTitle`), the line is today's, and the
// rows go to the nearest tab with updates (`emptyTabLink`) and to the Ignored
// list (`ignoredLinkCount`), as the empty tab block of the old popover did.
// The Docker group with no entry left to show has the same block, with the
// words of the old group view (`NoDockerEntryWords`) and the row to the
// Ignored list, where its entries are. The states with no list (M21, R804)
// have their blocks here too, in the same look: the first scan, a first scan
// that could not finish, the notice of a bundle with no engine, an engine that
// needs an update, and all clear. `paneShown` says which one shows; each takes
// today's words from its rule in `Present/`.

/// CalmPane is the pane of an empty tab, or of a Docker group with no entry
/// left to show.
struct CalmPane: View {
    let title: String
    let line: String
    /// The tab to link to and its count, or nil for no row.
    let link: (tab: UrgencyTab, count: Int)?
    /// The count of "Ignored", or nil for no row.
    let ignored: Int?
    let choose: (UrgencyTab) -> Void
    let openIgnored: () -> Void

    /// The line under the title of an empty tab, today's words (R549).
    static let line = "Fixed, or ignored by you."

    /// Makes the pane of the empty tab `tab`.
    init(
        tab: UrgencyTab, link: (tab: UrgencyTab, count: Int)?, ignored: Int?, choose: @escaping (UrgencyTab) -> Void,
        openIgnored: @escaping () -> Void
    ) {
        self.init(
            title: tab.emptyTitle, line: Self.line, link: link, ignored: ignored, choose: choose,
            openIgnored: openIgnored)
    }

    /// Makes the block with its own words.
    init(
        title: String, line: String, link: (tab: UrgencyTab, count: Int)? = nil, ignored: Int?,
        choose: @escaping (UrgencyTab) -> Void = { _ in }, openIgnored: @escaping () -> Void
    ) {
        self.title = title
        self.line = line
        self.link = link
        self.ignored = ignored
        self.choose = choose
        self.openIgnored = openIgnored
    }

    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: "checkmark.circle")
                .font(.system(size: 34, weight: .light))
                .foregroundStyle(PanelTheme.ok)
                .accessibilityHidden(true)
            Text(title)
                .font(PanelTheme.font(.heading, .semibold))
                .tracking(-0.3)
                .foregroundStyle(PanelTheme.t1)
                .padding(.top, 6)
            Text(line)
                .font(PanelTheme.font(.body))
                .foregroundStyle(PanelTheme.t2)
            if link != nil || ignored != nil {
                VStack(spacing: 2) {
                    if let link {
                        WayOut(title: link.tab.title, count: link.count, quiet: false) { choose(link.tab) }
                            .help("Go to the \(link.tab.title) tab")
                    }
                    if let ignored {
                        WayOut(title: "Ignored", count: ignored, quiet: true, action: openIgnored)
                            .help("Show the ignored items")
                    }
                }
                .frame(width: 260)
                .padding(.top, 18)
            }
        }
        .multilineTextAlignment(.center)
        .padding(40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

/// WayOut is one way out of an empty tab: its title, its count and a
/// chevron, in the look of the list's "Ignored N" row. The ignored updates
/// have quieter words, because they are not a list of things to fix.
private struct WayOut: View {
    let title: String
    let count: Int
    let quiet: Bool
    let action: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                Text(title)
                    .foregroundStyle(quiet && !hovered ? PanelTheme.t3 : PanelTheme.t1)
                Text("\(count)")
                    .monospacedDigit()
                    .foregroundStyle(PanelTheme.t3)
                Spacer(minLength: 0)
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(PanelTheme.t4)
                    .accessibilityHidden(true)
            }
            .font(PanelTheme.font(.small, .medium))
            .padding(.horizontal, 10)
            .frame(height: 32)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .fill(hovered ? PanelTheme.hover : PanelTheme.calmTint))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .accessibilityLabel("\(title), \(count)")
    }
}

/// RestBlock is the look of every calm pane (prototype `.rest`): a mark, the
/// title at 20 points and the line under it in `t2`, centered in the pane.
private struct RestBlock<Mark: View>: View {
    let title: String
    let line: String?
    @ViewBuilder let mark: () -> Mark

    var body: some View {
        VStack(spacing: 10) {
            mark()
            Text(title)
                .font(PanelTheme.font(.heading, .semibold))
                .tracking(-0.3)
                .foregroundStyle(PanelTheme.t1)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 6)
            if let line {
                Text(line)
                    .font(PanelTheme.font(.body))
                    .foregroundStyle(PanelTheme.t2)
                    .lineBox(.body)
                    .fixedSize(horizontal: false, vertical: true)
                    // The prototype's 34ch keeps the line short enough to
                    // read at a glance.
                    .frame(maxWidth: 260)
            }
        }
        .multilineTextAlignment(.center)
        .padding(40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement(children: .combine)
    }
}

/// StateTile is the still tile of a calm pane: a glyph in its tone on the
/// tint of that tone, as the tile of the prototype's status view.
private struct StateTile: View {
    let symbol: String
    let tone: Color
    let tint: Color

    var body: some View {
        RoundedRectangle(cornerRadius: 12, style: .continuous)
            .fill(tint)
            .frame(width: 48, height: 48)
            .overlay {
                Image(systemName: symbol)
                    .font(.system(size: 20, weight: .medium))
                    .foregroundStyle(tone)
            }
            .accessibilityHidden(true)
    }
}

/// FirstScanPane is the pane before the first result (Part B row 3): the
/// words of `firstScanMessage`, with the big ring while the scan runs
/// (`firstScanTileTurns`), and the still tile after a scan that could not
/// finish, or with Reduce motion on (R784).
struct FirstScanPane: View {
    let screen: Screen
    @Environment(\.accessibilityReduceMotion) private var systemReduceMotion
    @Environment(\.panelReduceMotion) private var renderReduceMotion

    var body: some View {
        let words = firstScanMessage(screen)
        RestBlock(title: words.title, line: words.line) {
            if firstScanTileTurns(screen, reduceMotion: renderReduceMotion ?? systemReduceMotion) {
                ScanRing(size: 40, lineWidth: 3)
                    .frame(width: 48, height: 48)
            } else {
                StateTile(symbol: "magnifyingglass", tone: PanelTheme.accent, tint: PanelTheme.accentTint)
            }
        }
    }
}

/// NoticePane is the notice of a bundle with no engine (Part B row 1), in
/// the warning tile of the attack tone: no scan can run, so it is the one
/// thing that the pane says.
struct NoticePane: View {
    let notice: String

    var body: some View {
        RestBlock(title: notice, line: nil) {
            StateTile(symbol: "exclamationmark.triangle", tone: PanelTheme.attack, tint: PanelTheme.attackTint)
        }
    }
}

/// NeedsUpdatePane is the pane of an engine that needs an update (Part B
/// row 2), with today's words (`NeedsUpdateWords`).
struct NeedsUpdatePane: View {
    var body: some View {
        RestBlock(title: NeedsUpdateWords.title, line: NeedsUpdateWords.line) {
            StateTile(symbol: "arrow.down.circle", tone: PanelTheme.accent, tint: PanelTheme.accentTint)
        }
    }
}

/// AllClearPane is the all clear block (`allClearWords`): today's words,
/// which never say "up to date" while the person ignores updates (R549),
/// and speak of the Mac only with no code folder (R746). The big mark is
/// the prototype's; "Ignored N" and the no-code row are in the list (B12).
struct AllClearPane: View {
    let ignoredCount: Int
    let noCodeFolders: Bool

    var body: some View {
        let words = allClearWords(ignoredCount: ignoredCount, noCodeFolders: noCodeFolders)
        RestBlock(title: words.title, line: words.line) {
            PanelMark(lit: false, size: 64, outline: true)
        }
    }
}
