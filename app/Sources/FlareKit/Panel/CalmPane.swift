import SwiftUI

// The pane of an empty tab (Part B row 40; M21, R804): today's calm block with
// its ways out, in the prototype's `.rest` look, centered in the pane. The
// title names the empty tab. The rows lead to the nearest tab with updates
// (`emptyTabLink`), Advisories and Ignored.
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
    /// The tab to link to and its count, or nil for no row.
    let link: (tab: UrgencyTab, count: Int)?
    /// The count of "Advisories", or nil for no row.
    let advisories: Int?
    /// The count of "Ignored", or nil for no row.
    let ignored: Int?
    let choose: (UrgencyTab) -> Void
    let openAdvisories: () -> Void
    let openIgnored: () -> Void
    private var isEmptyTab = false

    /// Makes the pane of the empty tab `tab`.
    init(
        tab: UrgencyTab, link: (tab: UrgencyTab, count: Int)?, advisories: Int? = nil, ignored: Int?,
        choose: @escaping (UrgencyTab) -> Void, openAdvisories: @escaping () -> Void = {},
        openIgnored: @escaping () -> Void
    ) {
        self.init(
            title: tab.emptyTitle, link: link, advisories: advisories, ignored: ignored,
            choose: choose, openAdvisories: openAdvisories, openIgnored: openIgnored)
        isEmptyTab = true
    }

    /// Makes the block with its own words.
    init(
        title: String, link: (tab: UrgencyTab, count: Int)? = nil, advisories: Int? = nil, ignored: Int?,
        choose: @escaping (UrgencyTab) -> Void = { _ in }, openAdvisories: @escaping () -> Void = {},
        openIgnored: @escaping () -> Void
    ) {
        self.title = title
        self.link = link
        self.advisories = advisories
        self.ignored = ignored
        self.choose = choose
        self.openAdvisories = openAdvisories
        self.openIgnored = openIgnored
    }

    var body: some View {
        VStack(spacing: 10) {
            if isEmptyTab {
                PanelFlare()
            } else {
                Image(systemName: "checkmark.circle")
                    .font(.system(size: 34, weight: .light))
                    .foregroundStyle(Theme.ok)
                    .accessibilityHidden(true)
            }
            Text(title)
                .font(Theme.font(.heading, .semibold))
                .tracking(-0.3)
                .foregroundStyle(Theme.t1)
                .padding(.top, 6)
            if link != nil || advisories != nil || ignored != nil {
                VStack(spacing: 2) {
                    if let link {
                        WayOut(title: link.tab.title, count: link.count, quiet: false) { choose(link.tab) }
                            .help("Go to the \(link.tab.title) tab")
                    }
                    if let advisories {
                        WayOut(title: "Advisories", count: advisories, quiet: true, action: openAdvisories)
                            .help("Show advisories with nothing to update yet")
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
                    .foregroundStyle(quiet && !hovered ? Theme.t3 : Theme.t1)
                Text("\(count)")
                    .monospacedDigit()
                    .foregroundStyle(Theme.t3)
                Spacer(minLength: 0)
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(Theme.t4)
                    .accessibilityHidden(true)
            }
            .font(Theme.font(.small, .medium))
            .padding(.horizontal, 10)
            .frame(height: 32)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .fill(hovered ? Theme.hover : Theme.calmTint))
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
    var openAdvisories: (() -> Void)? = nil
    @ViewBuilder let mark: () -> Mark

    var body: some View {
        VStack(spacing: 10) {
            mark()
            Text(title)
                .font(Theme.font(.heading, .semibold))
                .tracking(-0.3)
                .foregroundStyle(Theme.t1)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 6)
            if let line {
                Text(line)
                    .font(Theme.font(.body))
                    .foregroundStyle(Theme.t2)
                    .lineBox(.body)
                    .fixedSize(horizontal: false, vertical: true)
                    // The prototype's 34ch keeps the line short enough to
                    // read at a glance.
                    .frame(maxWidth: 260)
            }
            if let openAdvisories {
                ViewAdvisoriesLink(open: openAdvisories)
            }
        }
        .multilineTextAlignment(.center)
        .padding(40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement(children: openAdvisories == nil ? .combine : .contain)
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
                StateTile(symbol: "magnifyingglass", tone: Theme.accent, tint: Theme.accentTint)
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
            StateTile(symbol: "exclamationmark.triangle", tone: Theme.attack, tint: Theme.attackTint)
        }
    }
}

/// NeedsUpdatePane is the pane of an engine that needs an update (Part B
/// row 2), with today's words (`NeedsUpdateWords`).
struct NeedsUpdatePane: View {
    var body: some View {
        RestBlock(title: NeedsUpdateWords.title, line: NeedsUpdateWords.line) {
            StateTile(symbol: "arrow.down.circle", tone: Theme.accent, tint: Theme.accentTint)
        }
    }
}

/// AllClearPane is the all clear block (`allClearWords`): today's words,
/// which never say "up to date" while the person ignores updates (R549) or
/// while unverified advisories remain, and speak of the Mac only with no code
/// folder (R746). Above them is the illustration, or the flare from the app icon
/// while updates are ignored or advisories remain (`allClearShowsArt`);
/// "Advisories N", "Ignored N" and the no-code row are in the list (B12).
struct AllClearPane: View {
    let ignoredCount: Int
    var advisoryCount: Int = 0
    let noCodeFolders: Bool
    var openAdvisories: () -> Void = {}

    var body: some View {
        let words = allClearWords(
            ignoredCount: ignoredCount, advisoryCount: advisoryCount, noCodeFolders: noCodeFolders)
        RestBlock(
            title: words.title, line: words.line,
            openAdvisories: advisoryCount > 0 ? openAdvisories : nil
        ) {
            if allClearShowsArt(ignoredCount: ignoredCount, advisoryCount: advisoryCount) {
                // 340 points fill most of the pane's width and keep the
                // words in view in the shortest panel (`panelMinHeight`).
                AllClearArt().frame(width: 340)
            } else {
                PanelFlare()
            }
        }
    }
}

private struct ViewAdvisoriesLink: View {
    let open: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: open) {
            HStack(spacing: 5) {
                Text(AdvisoryCopy.viewAdvisories)
                    .underline(hovered)
                Image(systemName: "arrow.right")
                    .font(.system(size: 12, weight: .semibold))
                    .accessibilityHidden(true)
            }
            .font(Theme.font(.body, .medium))
            .foregroundStyle(Theme.accent)
            .padding(.vertical, 4)
            .padding(.horizontal, 8)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.top, 4)
        .onHover { hovered = $0 }
        .help("Show advisories with nothing to update yet")
    }
}
