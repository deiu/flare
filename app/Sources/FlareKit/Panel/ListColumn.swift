import SwiftUI

// The list column of the panel (prototype `.queue`): the header
// (`ListHeader`), then what `panelList` says: the three tabs with their
// counts, the progress line and the groups of the shown tab; the Ignored
// list with its back row; the dim rows of the first scan; the all clear list
// with "Fixed lately"; or nothing. The status zone (`StatusZoneSlot`) ends
// the column in every state. The numbers are those of style.css: a header
// of 50 points, tabs of 28 points in a soft track, group headings of 28
// points, rows of 36 points. The rows scroll inside the fixed height of the
// panel; the no-code row stays under them, above the status zone (B12).

/// ListColumn is the left part of the panel. `Footer` is the status zone,
/// which the root makes, because it reads the controllers of the root.
struct ListColumn<Footer: View>: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    /// The tab whose rows show: the tab of the press while a check holds a
    /// result (`cardTab`), else the shown tab.
    let tab: UrgencyTab
    /// The groups of `tab` (`Presenter.panelGroups`), the same that the
    /// selection settles on.
    let groups: [ReasonGroup]
    /// The row that the list marks (`panelSelection`): the row of a held
    /// result while it draws, else the model's selection.
    let selection: Thing.ID?
    /// The held check result, whose row stays in place (M16).
    let held: HeldCard?
    let checks: CheckController?
    let ignore: IgnoreController?
    /// True when the list ends with the row "Flare checks no code yet."
    /// (`showsNoCodeRow`, which the app reads).
    let noCodeFolders: Bool
    /// Opens the Folders tab of Settings, for "Add folders…".
    let addFolders: () -> Void
    /// What the list shows (`panelList`).
    let list: PanelList
    /// What the header offers (`panelHeaderOffer`).
    let offer: PanelHeaderOffer
    /// The version of a ready update of Flare, or nil.
    let update: String?
    let installUpdate: () -> Void
    let scanNow: () -> Void
    let menu: PanelMenuActions
    /// The time of the second line of "Fixed lately"; a render test fixes
    /// it.
    let now: Date
    let footer: Footer

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ListHeader(
                lit: lit, offer: offer, scanning: presenter.screen.scanning, update: update,
                installUpdate: installUpdate, scanNow: scanNow, menu: menu)
            switch list {
            case .updates:
                PanelTabBar(presenter: presenter, model: model, shown: tab, checks: checks)
                if let progress = panelProgress(tab: tab, progress: presenter.progress) {
                    PanelProgressLine(progress: progress)
                }
                updates
                if noCodeFolders {
                    PanelNoCodeRow(add: addFolders)
                }
            case .allClear:
                allClear
                if noCodeFolders {
                    PanelNoCodeRow(add: addFolders)
                }
            case .placeholder:
                PlaceholderRows()
            case .none:
                Spacer(minLength: 0)
            case .ignored:
                let rows = ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: nil)
                IgnoredBackRow(count: presenter.ignoredCount, back: model.showUpdates)
                IgnoredList(rows: rows, showAgain: showAgainAction)
                    // Only a change of the count leaves, so a list that opens
                    // empty shows as it is (M5).
                    .onChange(of: rows.count) { _, count in
                        model.leaveIgnoredWhenEmpty(rowsLeft: count)
                    }
            }
            footer
        }
        .frame(maxHeight: .infinity, alignment: .top)
        // The line at the right edge takes 1 point of the 304, as the
        // prototype's border-right, so the content keeps clear of it.
        .padding(.trailing, 1)
        // The glow lies over the tabs and the top rows, as the prototype's
        // `::before` paints over the parts of the column that are not
        // positioned; it takes no click.
        .overlay(alignment: .topLeading) {
            if lit { EmberGlow() }
        }
        .clipped()
        .background(PanelTheme.ink0)
        .overlay(alignment: .trailing) {
            Rectangle().fill(PanelTheme.line).frame(width: 1)
        }
    }

    /// The groups of the shown tab with their rows, the calm block of an
    /// empty tab, and "Ignored N" at the end. The list scrolls the selected
    /// row into view when the selection changes, so a key or a notification
    /// click never selects a row that the person cannot see.
    private var updates: some View {
        let selected = selection
        return ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let empty = panelEmptyTab(tab, state: presenter.screen.state, rows: groups.flatMap(\.ids)) {
                        EmptyTabNote(tab: empty)
                    }
                    ForEach(groups, id: \.sign.code) { group in
                        GroupHeading(group: group)
                        ForEach(group.ids, id: \.self) { id in
                            if let thing = presenter.panelThing(id, held: held) {
                                UpdateRow(
                                    thing: thing,
                                    end: panelRowEnd(thing, main: presenter.dockerGroup(id)?.main, held: held),
                                    selected: selected == id
                                ) {
                                    select(id)
                                }
                                .id(id)
                            }
                        }
                    }
                    if let count = ignoredLinkCount(presenter.ignoredCount) {
                        PanelIgnoredLink(count: count, open: model.showIgnored)
                    }
                }
                .padding(.top, 6)
                .padding(.horizontal, 8)
                .padding(.bottom, 10)
            }
            .scrollIndicators(.automatic)
            // Also at the first draw, and when the list comes back from the
            // Ignored list, which makes this view again.
            .onChange(of: selected, initial: true) { old, id in
                guard let id else { return }
                if old == id {
                    proxy.scrollTo(id)
                } else {
                    withAnimation(.easeOut(duration: 0.15)) { proxy.scrollTo(id) }
                }
            }
        }
        .frame(maxHeight: .infinity)
    }

    /// The all clear list (M11): "Fixed lately" with the things that a scan
    /// found done (`fixedLately`), then "Ignored N". With no done thing the
    /// heading does not show, because an empty heading says nothing.
    private var allClear: some View {
        let rows = fixedLately(presenter.output?.done ?? [], now: now)
        return ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if !rows.isEmpty {
                    HStack(spacing: 6) {
                        Text(fixedLatelyTitle)
                            .font(PanelTheme.font(.caption, .semibold))
                        Text("\(rows.count)")
                            .font(PanelTheme.font(.caption, .medium))
                            .monospacedDigit()
                    }
                    .foregroundStyle(PanelTheme.t3)
                    .padding(.horizontal, 8)
                    .frame(height: 22)
                    .padding(.top, 6)
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(.isHeader)
                    ForEach(rows) { row in
                        FixedLatelyLine(row: row)
                    }
                }
                if let count = ignoredLinkCount(presenter.ignoredCount) {
                    PanelIgnoredLink(count: count, open: model.showIgnored)
                }
            }
            .padding(.top, 6)
            .padding(.horizontal, 8)
            .padding(.bottom, 10)
        }
        .frame(maxHeight: .infinity)
    }

    /// select is a click on a row (`pressRow`): the person's choice (M13),
    /// which ends a held check result first (R674); a click on the row of a
    /// held fixed result only ends the hold (R810).
    private func select(_ id: Thing.ID) {
        pressRow(id, tab: tab, model: model, checks: checks, presenter: presenter)
    }

    /// "Show again" of a row of the Ignored list: Undo for an entry that no
    /// scan has applied, else a remove of the marks, as the old popover's
    /// `showAgainAction`. Nil with no controller, so the button does not
    /// show.
    private var showAgainAction: ((IgnoredRow) -> Void)? {
        guard let ignore else { return nil }
        return { row in
            Task { await pressShowAgain(row, ignore: ignore, presenter: presenter) }
        }
    }

    /// The header is lit while the Urgent tab has updates, as the
    /// prototype's `.queue.lit`; the glow and the ember spark are only a
    /// signal, and the count of the tab says the same in words.
    private var lit: Bool {
        presenter.screen.tabs[.urgent]?.isEmpty == false
    }

}

/// FixedLatelyLine is one row of "Fixed lately" (prototype `.ig-row`): the
/// glyph tile of the kind, the name, "Fixed <when>" when the time is the
/// time of the fix, and the check mark. A done thing has no place on this
/// Mac in the output, so the tile is the glyph of its kind and never an app
/// icon.
private struct FixedLatelyLine: View {
    let row: FixedLatelyRow

    var body: some View {
        HStack(spacing: 10) {
            KindTile(kind: row.kind, name: row.name, size: 24)
            VStack(alignment: .leading, spacing: 0) {
                Text(row.name)
                    .font(PanelTheme.font(.body, .medium))
                    .foregroundStyle(PanelTheme.t1)
                    .lineLimit(1)
                    .truncationMode(.tail)
                if let words = row.words {
                    Text(words)
                        .font(PanelTheme.font(.caption))
                        .foregroundStyle(PanelTheme.t3)
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Image(systemName: "checkmark")
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(PanelTheme.ok)
                .accessibilityHidden(true)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 7)
        .frame(minHeight: 44)
        .accessibilityElement(children: .combine)
    }
}

/// KindTile is the glyph tile of a kind of thing (`Glyph.of`), the tile
/// that `GlyphTile` draws for a thing, for a row that has only a kind and a
/// name.
private struct KindTile: View {
    let kind: String
    let name: String
    let size: CGFloat

    var body: some View {
        let glyph = Glyph.of(kind: kind, name: name)
        RoundedRectangle(cornerRadius: size / 4, style: .continuous)
            .fill(glyph.tint.opacity(0.14))
            .frame(width: size, height: size)
            .overlay {
                Image(systemName: glyph.symbol)
                    .font(.system(size: size * 0.5, weight: .regular))
                    .foregroundStyle(glyph.tint)
            }
            .accessibilityHidden(true)
    }
}

/// PlaceholderRows are the five dim rows of the first scan (prototype
/// `#first`): a tile and a bar of a length of the prototype for each, at
/// half strength. They stand for the list that the scan will give and say
/// nothing, so VoiceOver skips them.
private struct PlaceholderRows: View {
    /// The lengths of the bars, the prototype's share of the row.
    private static let lengths: [CGFloat] = [0.62, 0.48, 0.70, 0.40, 0.56]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(Self.lengths.enumerated()), id: \.offset) { _, length in
                HStack(spacing: 10) {
                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                        .fill(PanelTheme.softHi)
                        .frame(width: 24, height: 24)
                    GeometryReader { space in
                        Capsule()
                            .fill(PanelTheme.soft)
                            .frame(width: space.size.width * length, height: 8)
                            .frame(maxHeight: .infinity, alignment: .center)
                    }
                    .frame(height: 24)
                }
                .padding(.horizontal, 8)
                .frame(height: 36)
            }
        }
        .opacity(0.5)
        .padding(.top, 6)
        .padding(.horizontal, 8)
        .frame(maxHeight: .infinity, alignment: .top)
        .accessibilityHidden(true)
    }
}

/// EmberGlow is the warm light behind the lit mark: the prototype's radial
/// gradient of 230 by 120 points around (26, 24), fading out at 72 %.
private struct EmberGlow: View {
    var body: some View {
        EllipticalGradient(
            colors: [PanelTheme.emberGlow, PanelTheme.emberGlow.opacity(0)], center: .center,
            startRadiusFraction: 0, endRadiusFraction: 0.5 * 0.72
        )
        .frame(width: 460, height: 240)
        .offset(x: 26 - 230, y: 24 - 120)
        .frame(width: PanelTheme.listWidth, height: 150, alignment: .topLeading)
        .clipped()
        .allowsHitTesting(false)
    }
}

/// PanelTabBar is the three tabs in a soft track: the shown tab is raised on
/// `ink3` with a small shadow, and the Urgent tab has a red dot while it has
/// updates. The prototype draws an empty tab and the counts in `t4`, which
/// is too faint for words on the light ground; `t4` is for marks and lines
/// only, so the words are `t3` (review of Task 1).
private struct PanelTabBar: View {
    @ObservedObject var presenter: Presenter
    let model: PanelModel
    /// The tab that shows raised: the tab of the rows (`panelTab`).
    let shown: UrgencyTab
    let checks: CheckController?

    var body: some View {
        HStack(spacing: 2) {
            ForEach(UrgencyTab.allCases, id: \.self) { tab in
                tabButton(tab)
            }
        }
        .padding(2)
        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(PanelTheme.soft))
        .padding(.horizontal, 12)
    }

    private func tabButton(_ tab: UrgencyTab) -> some View {
        let count = presenter.screen.tabs[tab]?.count ?? 0
        let isShown = shown == tab
        return Button {
            // A tab change is a step of the person, so it ends a held check
            // result, as the tab bar of the popover does (`pressTab`).
            pressTab(tab, model: model, checks: checks, presenter: presenter)
        } label: {
            HStack(spacing: 6) {
                if tab == .urgent && count > 0 {
                    Circle().fill(PanelTheme.attack).frame(width: 6, height: 6)
                }
                Text(tab.title)
                    .font(PanelTheme.font(.small, .medium))
                    .foregroundStyle(isShown ? PanelTheme.t1 : PanelTheme.t3)
                Text("\(count)")
                    .font(PanelTheme.font(.small, .medium))
                    .monospacedDigit()
                    .foregroundStyle(PanelTheme.t3)
            }
            .lineLimit(1)
            .frame(maxWidth: .infinity)
            .frame(height: 28)
            .background {
                if isShown {
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(PanelTheme.ink3)
                        .shadow(color: PanelTheme.segShadow, radius: 1, y: 1)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(tab.title), \(count)")
        .accessibilityAddTraits(isShown ? .isSelected : [])
    }
}

/// PanelProgressLine is "N of M fixed" with a bar of 3 points, under the
/// tabs (prototype `.progress`). The words are `t3` and the bar `accent` on
/// `soft`.
private struct PanelProgressLine: View {
    let progress: UrgentProgress

    var body: some View {
        HStack(spacing: 10) {
            Text(progress.words)
                .font(PanelTheme.font(.caption))
                .monospacedDigit()
                .foregroundStyle(PanelTheme.t3)
                .lineLimit(1)
                .fixedSize()
                .lineBox(.caption)
            Capsule()
                .fill(PanelTheme.soft)
                .frame(height: 3)
                .overlay(alignment: .leading) {
                    GeometryReader { space in
                        Capsule()
                            .fill(PanelTheme.accent)
                            .frame(width: space.size.width * progress.fraction)
                    }
                }
                .frame(maxWidth: .infinity)
        }
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(progress.words)
    }
}

/// GroupHeading is the engine's reason label of a group and its count
/// (prototype `.grp`). Only the heading of a threat has a color (O7, B6):
/// the tone is `panelTone(of:)` of the group, so "Not sure" and an unknown
/// code are calm. The count is `t3`, not the prototype's `t4`, which
/// is for marks only.
private struct GroupHeading: View {
    let group: ReasonGroup

    var body: some View {
        HStack(spacing: 6) {
            Text(group.title)
                .font(PanelTheme.font(.caption, .semibold))
                .foregroundStyle(color)
                .lineLimit(1)
            Text("\(group.ids.count)")
                .font(PanelTheme.font(.caption, .medium))
                .monospacedDigit()
                .foregroundStyle(PanelTheme.t3)
                .fixedSize()
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 8)
        .frame(height: 22)
        .padding(.top, 6)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }

    private var color: Color {
        switch panelTone(of: group) {
        case .attack: PanelTheme.attack
        case .critical: PanelTheme.critical
        case .calm: PanelTheme.t3
        }
    }
}

/// EmptyTabNote is the calm block of an empty tab in the list (prototype
/// `.q-empty`): the tab's title and the line of today's block. The pane shows
/// the same block with its ways out (`CalmPane`).
private struct EmptyTabNote: View {
    let tab: UrgencyTab

    var body: some View {
        VStack(spacing: 10) {
            Text(tab.emptyTitle)
                .font(PanelTheme.font(.body, .semibold))
                .foregroundStyle(PanelTheme.t1)
            Text(CalmPane.line)
                .font(PanelTheme.font(.small))
                .foregroundStyle(PanelTheme.t3)
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(.vertical, 28)
        .padding(.horizontal, 16)
    }
}

/// PanelIgnoredLink is "Ignored N" at the end of the list (prototype `.q-link`):
/// a click shows the Ignored list in the column.
private struct PanelIgnoredLink: View {
    let count: Int
    let open: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: open) {
            HStack(spacing: 8) {
                Image(systemName: "eye.slash")
                    .font(.system(size: 12))
                    .accessibilityHidden(true)
                Text("Ignored")
                Text("\(count)")
                    .monospacedDigit()
                Spacer(minLength: 0)
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(PanelTheme.t4)
                    .accessibilityHidden(true)
            }
            .font(PanelTheme.font(.label))
            .foregroundStyle(hovered ? PanelTheme.t1 : PanelTheme.t3)
            .padding(.horizontal, 8)
            .frame(height: 32)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovered ? PanelTheme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.top, 6)
        .onHover { hovered = $0 }
        .help("Show the ignored items")
        .accessibilityLabel("Ignored, \(count)")
    }
}

/// PanelNoCodeRow is "Flare checks no code yet." with "Add folders…" at the
/// end of the list column (welcome design, section 8; B12). It is a note and
/// not an update: it has no tile, and its words are quiet.
private struct PanelNoCodeRow: View {
    /// Opens the Folders tab of the Settings window.
    let add: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "folder")
                .font(.system(size: 12))
                .foregroundStyle(PanelTheme.t3)
                .accessibilityHidden(true)
            // The sentence is the point of the row, so it takes a second
            // line before it is cut; the button keeps its size.
            Text("Flare checks no code yet.")
                .font(PanelTheme.font(.label))
                .foregroundStyle(PanelTheme.t3)
                .lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button("Add folders…", action: add)
                .buttonStyle(PanelSmallButtonStyle())
                .help("Choose the folders where you keep your code")
        }
        .padding(.leading, 16)
        .padding(.trailing, 12)
        .padding(.vertical, 8)
        .frame(minHeight: 40)
        .overlay(alignment: .top) {
            Rectangle().fill(PanelTheme.line).frame(height: 1)
        }
    }
}
