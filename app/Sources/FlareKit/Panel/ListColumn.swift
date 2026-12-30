import SwiftUI

// The list column of the panel (prototype `.queue`): the header
// (`ListHeader`), then what `panelList` says: the search field while the
// search shows (Task 8), the three tabs with their counts, the progress line
// and the groups of the shown tab, or the results of the search by tab; the
// Ignored list with its back row; the dim rows of the first scan; the all
// clear list with "Checked" and "Fixed lately"; or nothing. The status zone
// (`StatusZone`, which the `StatusZoneSlot` around the column gives) ends
// the column in every state, and draws nothing while Flare works fine. The
// numbers are those of style.css: a header of 50 points, a search field of
// 30, tabs of 28 points in a soft track, group headings of 28 points, rows
// of 36 points. The rows scroll inside the fixed
// height of the panel and fade at an edge past which they continue
// (`scrollEdgeFade`), whose margins of 12 and 18 points stand in for the
// prototype's padding of 6 and 10; the no-code row stays under them, above
// the status zone (B12).

/// ListColumn is the left part of the panel. `Footer` is the status zone,
/// which the slot around the column makes (`StatusZoneSlot`), because it
/// reads the controllers of the root.
struct ListColumn<Footer: View>: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    /// What the panel shows (`Presenter.panelSight`): the list, the offer
    /// of the header, the search, the tab with its groups, and the row that
    /// the list marks (the row of a held result while it draws, the preview
    /// while results of the search show, else the model's selection).
    let sight: PanelSight
    /// The held check result, whose row stays in place (M16).
    let held: HeldCard?
    let checks: CheckController?
    let ignore: IgnoreController?
    let networkIgnore: NetworkIgnoreController?
    /// True when the list ends with the row "Flare checks no code yet."
    /// (`showsNoCodeRow`, which the app reads).
    let noCodeFolders: Bool
    /// The number of code folders in the settings, or nil before a read of
    /// the settings that worked; the "Code" line of "Checked" shows only
    /// with at least one (`checkedAreas`).
    let codeFolders: Int?
    /// The least height of the no-code row (`noCodeRowHeight`), from the
    /// line that the status zone under it shows. The slot that draws the
    /// zone gives it, so the row and the zone read the same line.
    let noCodeRowHeight: CGFloat
    /// Opens the Folders tab of Settings, for "Add folders…".
    let addFolders: () -> Void
    /// The version of a ready update of Flare, or nil.
    let update: String?
    let installUpdate: () -> Void
    let scanNow: () -> Void
    let menu: PanelMenuActions
    /// The time of the second lines of "Checked" and "Fixed lately"; a
    /// render test fixes it.
    let now: Date
    /// The words of the search field.
    let query: Binding<String>
    let searchFocused: FocusState<Bool>.Binding
    /// Opens the search, or closes it while it shows: the search button.
    let toggleSearch: () -> Void
    /// Runs a key that the search field takes (up, down, Escape), as the
    /// hidden buttons of the root run it.
    let key: (PanelCommand) -> Void
    /// Return in the focused search field (`SearchField`).
    let submit: () -> Void
    let footer: Footer

    private var tab: UrgencyTab { sight.tab }
    private var groups: [ReasonGroup] { sight.groups }
    private var selection: Thing.ID? { sight.selection }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ListHeader(
                lit: lit, offer: sight.offer, scanning: presenter.screen.scanning, update: update,
                installUpdate: installUpdate, scanNow: scanNow, searchOn: sight.searchShows, toggleSearch: toggleSearch,
                menu: menu)
            if sight.showsModeSwitch {
                PanelModeSwitch(
                    isNetwork: sight.list == .networkList,
                    networkCount: presenter.networkCount,
                    networkAlert: presenter.networkHasAlert,
                    chooseUpdates: { pressUpdates(model: model, checks: checks) },
                    chooseNetwork: { pressNetwork(model: model, checks: checks) })
            }
            switch sight.list {
            case .updates:
                if sight.searchShows {
                    SearchField(query: query, focused: searchFocused, key: key, submit: submit)
                }
                PanelTabBar(presenter: presenter, model: model, shown: sight.raisedTab, checks: checks)
                switch sight.search {
                case .off:
                    if let progress = panelProgress(tab: tab, progress: presenter.progress) {
                        PanelProgressLine(progress: progress)
                    }
                    updates
                case .results(let results):
                    searchResults(results)
                case .noMatch:
                    ListNote(title: PanelSearchWords.noMatch)
                    Spacer(minLength: 0)
                }
                if noCodeFolders {
                    PanelNoCodeRow(add: addFolders, height: noCodeRowHeight)
                }
            case .allClear:
                allClear
                if noCodeFolders {
                    PanelNoCodeRow(add: addFolders, height: noCodeRowHeight)
                }
            case .placeholder:
                PlaceholderRows()
            case .none:
                Spacer(minLength: 0)
            case .ignored:
                let rows = ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores)
                IgnoredBackRow(count: presenter.ignoredCount, back: model.showUpdates)
                IgnoredList(rows: rows, showAgain: showAgainAction)
                    // Only a change of the count leaves, so a list that opens
                    // empty shows as it is (M5).
                    .onChange(of: rows.count) { _, count in
                        model.leaveIgnoredWhenEmpty(rowsLeft: count)
                    }
            case .advisories:
                if sight.searchShows {
                    SearchField(
                        query: query, focused: searchFocused, placeholder: PanelSearchWords.advisoriesPlaceholder,
                        key: key, submit: submit)
                }
                AdvisoriesBackRow(count: presenter.advisoryCount, back: model.showUpdates)
                switch sight.advisorySearch {
                case .off:
                    AdvisoriesList(
                        groups: sight.advisoryGroups, selected: sight.selectedAdvisory, showNote: true,
                        select: { model.selectAdvisory($0) })
                case .results(let filtered):
                    AdvisoriesList(
                        groups: filtered, selected: sight.selectedAdvisory, showNote: false,
                        select: { model.pickResult($0) })
                case .noMatch:
                    ListNote(title: PanelSearchWords.noAdvisoryMatch)
                    Spacer(minLength: 0)
                }
            case .networkList:
                NetworkStatusRow(state: presenter.protectionState, selected: model.networkSettings) {
                    if model.networkSettings { model.closeSettings() } else { model.openNetworkSettings() }
                }
                NetworkList(
                    sections: sight.networkSections, selected: sight.selectedNetwork, now: now,
                    ignored: presenter.ignoredNetworkItems,
                    select: { model.selectNetwork($0) },
                    showAgain: { networkIgnore?.showAgain($0) })
                if !presenter.inbox.lastReview.isEmpty && !sight.keys.settingsShows {
                    Button("Undo review", action: presenter.undoNetworkReview)
                        .buttonStyle(.plain)
                        .font(Theme.font(.small, .medium))
                        .foregroundStyle(Theme.accent)
                        .keyboardShortcut("z", modifiers: [.command, .shift])
                        .help("Restore the last reviewed attempts (⇧⌘Z)")
                        .padding(.horizontal, 16)
                        .padding(.vertical, 8)
                }
            }
            footer
        }
        .frame(maxHeight: .infinity, alignment: .top)
        // The line at the right edge takes 1 point of the list width, as the
        // prototype's border-right, so the content keeps clear of it.
        .padding(.trailing, 1)
        // The glow lies over the tabs and the top rows, as the prototype's
        // `::before` paints over the parts of the column that are not
        // positioned; it takes no click. It shows in every state of the
        // column, because it is part of the look of the panel (R833); only
        // the dot of the Urgent tab and the spark of the mark say that
        // Urgent has updates.
        .overlay(alignment: .topLeading) {
            EmberGlow()
        }
        .clipped()
        .background(Theme.ink0)
        .overlay(alignment: .trailing) {
            Rectangle().fill(Theme.line).frame(width: 1)
        }
    }

    /// The groups of the shown tab with their rows and quiet links. Only
    /// the pane names an empty tab. The list scrolls the selected
    /// row into view when the selection changes, so a key or a notification
    /// click never selects a row that the person cannot see; the margins of
    /// `scrollEdgeFade` stop that scroll with the row clear of the fades. Only
    /// a move from one row to another animates (`selectionScrollAnimates`).
    private var updates: some View {
        let selected = selection
        return ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(groups, id: \.sign.code) { group in
                        ListHeading(title: group.title, count: group.ids.count, color: color(of: group))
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
                    quietLinks
                }
                .padding(.horizontal, 8)
            }
            .scrollIndicators(.automatic)
            .scrollEdgeFade()
            // The selected row comes into view at each new selection, at the
            // first draw, and when the list comes back from the Ignored list
            // or from the results of the search, which make this view again.
            // Not at another appear: SwiftUI runs `onAppear` and
            // `onChange(initial: true)` again when the content moves between
            // the panel and the window of "Keep open in a window" (R828,
            // point 9), and the list keeps the place where the person
            // scrolled it, as the other scroll places do.
            .onFirstAppear {
                if let selected { proxy.scrollTo(selected) }
            }
            // The first settle at an open selects the first row of a list
            // that had none; that scroll lands at once, with the size that
            // `holdContent` gave the panel before the content went in.
            .onChange(of: selected) { old, id in
                guard let id else { return }
                if selectionScrollAnimates(from: old) {
                    withAnimation(.easeOut(duration: 0.15)) { proxy.scrollTo(id) }
                } else {
                    proxy.scrollTo(id)
                }
            }
        }
        .frame(maxHeight: .infinity)
    }

    /// The results of the search (B10): one list with the tab names as
    /// headings, with no color, and the rows of each tab in the order of the
    /// engine. The list marks the preview (`panelPreview`) and scrolls it
    /// into view, as the list of a tab does; a click makes a row the preview
    /// (`PanelModel.pickResult`), which changes no tab and no selection.
    private func searchResults(_ results: [(tab: UrgencyTab, ids: [Thing.ID])]) -> some View {
        let selected = selection
        return ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(results.indices, id: \.self) { at in
                        let result = results[at]
                        ListHeading(title: result.tab.title, count: result.ids.count, color: Theme.t3)
                        ForEach(result.ids, id: \.self) { id in
                            if let thing = presenter.thing(id) {
                                UpdateRow(
                                    thing: thing,
                                    end: panelRowEnd(thing, main: presenter.dockerGroup(id)?.main, held: held),
                                    selected: selected == id
                                ) {
                                    model.pickResult(id)
                                }
                                .id(id)
                            }
                        }
                    }
                }
                .padding(.horizontal, 8)
            }
            .scrollIndicators(.automatic)
            .scrollEdgeFade()
            // At the first draw and at each new preview, not at a move of the
            // content to another window, as the list of a tab.
            .onFirstAppear {
                if let selected { proxy.scrollTo(selected) }
            }
            .onChange(of: selected) { _, id in
                if let id { proxy.scrollTo(id) }
            }
        }
        .frame(maxHeight: .infinity)
    }

    /// The color of the heading of a group: only the heading of a threat has
    /// a color (O7, B6), by `panelTone(of:)`, so "Not sure" and an unknown
    /// code are calm.
    private func color(of group: ReasonGroup) -> Color {
        switch panelTone(of: group) {
        case .attack: Theme.attack
        case .critical: Theme.critical
        case .calm: Theme.t3
        }
    }

    /// The all clear list (M11): "Checked" with the areas that the last scan
    /// checked (`checkedAreas`), "Fixed lately" with the things that a scan
    /// found done (`fixedLately`), then "Ignored N". "Checked" comes first:
    /// it is there in each all clear state, so the column never stands
    /// empty, and the parts that come and go stay under it. With no done
    /// thing the heading of "Fixed lately" does not show, because an empty
    /// heading says nothing.
    private var allClear: some View {
        let rows = fixedLately(presenter.output?.done ?? [], now: now)
        let checked = presenter.output.map { checkedAreas($0, codeFolders: codeFolders, now: now) } ?? []
        return ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if !checked.isEmpty {
                    Text(checkedAreasTitle)
                        .font(Theme.font(.tiny, .semibold))
                        .textCase(.uppercase)
                        .tracking(0.7)
                        .foregroundStyle(Theme.t2)
                        .padding(.horizontal, 8)
                        .frame(height: 22)
                        .padding(.top, 8)
                        .padding(.bottom, 2)
                        .accessibilityAddTraits(.isHeader)
                    ForEach(checked) { row in
                        CheckedAreaLine(row: row)
                    }
                }
                if !rows.isEmpty {
                    if !checked.isEmpty {
                        Rectangle()
                            .fill(Theme.line)
                            .frame(height: 1)
                            .padding(.horizontal, 8)
                            .padding(.top, 10)
                            .padding(.bottom, 6)
                    }
                    HStack(spacing: 6) {
                        Text(fixedLatelyTitle)
                            .font(Theme.font(.tiny, .semibold))
                            .textCase(.uppercase)
                            .tracking(0.7)
                            .foregroundStyle(Theme.t2)
                        Text("\(rows.count)")
                            .font(Theme.font(.tiny, .semibold))
                            .monospacedDigit()
                            .foregroundStyle(Theme.t2)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 1)
                            .background(Capsule().fill(Theme.soft))
                    }
                    .padding(.horizontal, 8)
                    .frame(height: 22)
                    .padding(.top, checked.isEmpty ? 8 : 2)
                    .padding(.bottom, 2)
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(.isHeader)
                    ForEach(rows) { row in
                        FixedLatelyLine(row: row)
                    }
                }
                quietLinks
            }
            .padding(.horizontal, 8)
        }
        .scrollEdgeFade()
        .frame(maxHeight: .infinity)
    }

    /// Quiet links at the end of the updates and all-clear lists: Advisories
    /// (when unverified advisories exist) and Ignored (when items are ignored).
    @ViewBuilder private var quietLinks: some View {
        let advisories = advisoriesLinkCount(presenter.advisoryCount)
        let ignored = ignoredLinkCount(presenter.ignoredCount)
        if advisories != nil || ignored != nil {
            VStack(alignment: .leading, spacing: 2) {
                if let count = advisories {
                    PanelQuietLink(
                        title: "Advisories", symbol: PanelMenuActions.advisoriesSymbol, count: count,
                        help: "Show advisories with nothing to update yet"
                    ) {
                        pressAdvisories(model: model, checks: checks)
                    }
                }
                if let count = ignored {
                    PanelQuietLink(
                        title: "Ignored", symbol: "eye.slash", count: count,
                        help: "Show the ignored items", open: model.showIgnored)
                }
            }
            .padding(.top, 6)
            .overlay(alignment: .top) {
                Rectangle().fill(Theme.line).frame(height: 1)
            }
            .padding(.top, 10)
        }
    }

    /// select is a click on a row (`pressRow`): the person's choice (M13),
    /// which ends a held check result first (R674); a click on the row of a
    /// held fixed result only ends the hold (R810).
    private func select(_ id: Thing.ID) {
        pressRow(id, tab: tab, model: model, checks: checks, presenter: presenter)
    }

    /// "Show again" of a row of the Ignored list: Undo for an entry that no
    /// scan has applied, else a remove of the marks. Nil with no controller,
    /// so the button does not show.
    private var showAgainAction: ((IgnoredRow) -> Void)? {
        guard let ignore else { return nil }
        return { row in
            Task { await pressShowAgain(row, ignore: ignore, presenter: presenter) }
        }
    }

    /// The spark of the mark is lit while the Urgent tab has updates
    /// (`panelTabLit`).
    private var lit: Bool {
        panelTabLit(.urgent, tabs: presenter.screen.tabs)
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
            GlyphTile(kind: row.kind, name: row.name, size: 24)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 0) {
                Text(row.name)
                    .font(Theme.font(.body, .medium))
                    .foregroundStyle(Theme.t1)
                    .lineLimit(1)
                    .truncationMode(.tail)
                if let words = row.words {
                    Text(words)
                        .font(Theme.font(.caption))
                        .foregroundStyle(Theme.t3)
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Image(systemName: "checkmark")
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(Theme.ok)
                .accessibilityHidden(true)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 7)
        .frame(minHeight: 44)
        .accessibilityElement(children: .combine)
    }
}

/// CheckedAreaLine is one line of "Checked" in the all clear list: the name
/// of an area and the age of its check (`checkedAreas`). It is plain text
/// and takes no press, because the list has nothing to do for a checked
/// area; it has no glyph and no color, because all is well (DESIGN
/// principle 7). Its name and its line keep the left edge of the "Fixed
/// lately" heading, so the two sections read as one list.
private struct CheckedAreaLine: View {
    let row: CheckedAreaRow

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(row.name)
                .font(Theme.font(.body, .medium))
                .foregroundStyle(Theme.t2)
                .lineLimit(1)
            Text(row.words)
                .font(Theme.font(.caption))
                .foregroundStyle(Theme.t3)
                .lineLimit(1)
                .truncationMode(.tail)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 8)
        .padding(.vertical, 5)
        .accessibilityElement(children: .combine)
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
                        .fill(Theme.softHi)
                        .frame(width: 24, height: 24)
                    GeometryReader { space in
                        Capsule()
                            .fill(Theme.soft)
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

/// EmberGlow is the warm light in the corner behind the mark: the
/// prototype's radial gradient of 230 by 120 points around (26, 24), fading
/// out at 72 %. The prototype draws it only on a lit column
/// (`.queue.lit::before`); the panel draws it always. The light lies over
/// the words of the top of the column too, so ThemeTests measures their
/// contrast under it with `strength(at:)`, which reads the same numbers as
/// the drawing.
struct EmberGlow: View {
    /// The center of the light, in points from the top left corner of the
    /// list column.
    static let center = CGPoint(x: 26, y: 24)
    /// The radii of the ellipse of the prototype's gradient.
    static let radii = CGSize(width: 230, height: 120)
    /// The share of the radii at which the light is gone.
    static let reach: CGFloat = 0.72

    /// The glow is clipped to the list column, whose width is the surface's.
    @Environment(\.panelSurface) private var surface

    /// strength gives the share of `Theme.emberGlow` that the light lays
    /// over `point` of the list column: 1 at the center, down in a straight
    /// line to 0 at `reach` of the ellipse, and 0 past it, as the gradient
    /// draws it.
    static func strength(at point: CGPoint) -> CGFloat {
        let dx = (point.x - center.x) / (radii.width * reach)
        let dy = (point.y - center.y) / (radii.height * reach)
        return max(0, 1 - (dx * dx + dy * dy).squareRoot())
    }

    var body: some View {
        // The gradient fills a frame of twice the radii, so its edge is at
        // a radius fraction of 0.5, and the light is gone at `reach` of that.
        EllipticalGradient(
            colors: [Theme.emberGlow, Theme.emberGlow.opacity(0)], center: .center,
            startRadiusFraction: 0, endRadiusFraction: 0.5 * Self.reach
        )
        .frame(width: 2 * Self.radii.width, height: 2 * Self.radii.height)
        .offset(x: Self.center.x - Self.radii.width, y: Self.center.y - Self.radii.height)
        .frame(width: surface.listWidth, height: 150, alignment: .topLeading)
        .clipped()
        .allowsHitTesting(false)
    }
}

/// PanelTabBar is the three tabs in a soft track: the shown tab is raised on
/// `ink3` with a small shadow, and the Urgent tab has a red dot while it has
/// updates. The prototype draws an empty tab and the counts in `t4`, which
/// is too faint for words on the light ground; `t4` is for marks and lines
/// only (review of Task 1). The tabs lie in the reach of the warm light of
/// the corner (`EmberGlow`), under which `t3` falls below 4.5 to 1, so the
/// names take the colors of the segments of Settings (`SegmentWords`) and
/// the counts are `t2` (`countColor`, ThemeTests).
struct PanelTabBar: View {
    /// The color of the count of each tab, the selected one too: `t3` on
    /// the raised tab is under 4.5 to 1 in the dark scheme under the light.
    static let countColor = Theme.t2

    @ObservedObject var presenter: Presenter
    let model: PanelModel
    /// The tab that shows raised: the tab of the rows (`panelTab`), or nil
    /// while the results of a search show.
    let shown: UrgencyTab?
    let checks: CheckController?

    var body: some View {
        HStack(spacing: 2) {
            ForEach(UrgencyTab.allCases, id: \.self) { tab in
                tabButton(tab)
            }
        }
        .padding(2)
        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Theme.soft))
        .padding(.horizontal, 12)
    }

    private func tabButton(_ tab: UrgencyTab) -> some View {
        let count = presenter.screen.tabs[tab]?.count ?? 0
        let isShown = shown == tab
        return Button {
            // A tab change is a step of the person, so it ends a held check
            // result, as the tab bar of the old popover did, and it closes the
            // search, as in the prototype (`pressTab`).
            pressTab(tab, model: model, checks: checks, presenter: presenter)
        } label: {
            HStack(spacing: 6) {
                if panelTabLit(tab, tabs: presenter.screen.tabs) {
                    Circle().fill(Theme.attack).frame(width: 6, height: 6)
                }
                Text(tab.title)
                    .font(Theme.font(.small, .medium))
                    .foregroundStyle(SegmentWords.color(selected: isShown))
                Text("\(count)")
                    .font(Theme.font(.small, .medium))
                    .monospacedDigit()
                    .foregroundStyle(Self.countColor)
            }
            .lineLimit(1)
            .frame(maxWidth: .infinity)
            .frame(height: 28)
            .background {
                if isShown {
                    RaisedSegment(radius: 7)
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
                .font(Theme.font(.caption))
                .monospacedDigit()
                .foregroundStyle(Theme.t3)
                .lineLimit(1)
                .fixedSize()
                .lineBox(.caption)
            Capsule()
                .fill(Theme.soft)
                .frame(height: 3)
                .overlay(alignment: .leading) {
                    GeometryReader { space in
                        Capsule()
                            .fill(Theme.accent)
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

/// ListHeading is a heading of the list and its count (prototype `.grp`):
/// the engine's reason label of a group, or the name of a tab over the
/// results of the search. The count is `t3`, not the prototype's `t4`,
/// which is for marks only.
struct ListHeading: View {
    let title: String
    let count: Int
    let color: Color

    var body: some View {
        HStack(spacing: 6) {
            Text(title)
                .font(Theme.font(.caption, .semibold))
                .foregroundStyle(color)
                .lineLimit(1)
            Text("\(count)")
                .font(Theme.font(.caption, .medium))
                .monospacedDigit()
                .foregroundStyle(Theme.t3)
                .fixedSize()
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 8)
        .frame(height: 22)
        .padding(.top, 6)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// ListNote distinguishes a search with no matches from an empty tab.
private struct ListNote: View {
    let title: String

    var body: some View {
        Text(title)
            .font(Theme.font(.body, .semibold))
            .foregroundStyle(Theme.t1)
            .multilineTextAlignment(.center)
            .frame(maxWidth: .infinity)
            .padding(.vertical, 28)
            .padding(.horizontal, 16)
    }
}

/// Advisories and Ignored use the same quiet row so neither count looks
/// like an update that needs attention.
private struct PanelQuietLink: View {
    let title: String
    let symbol: String
    let count: Int
    let help: String
    let open: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: open) {
            HStack(spacing: 8) {
                Image(systemName: symbol)
                    .font(.system(size: 12))
                    .accessibilityHidden(true)
                Text(title)
                Text("\(count)")
                    .monospacedDigit()
                Spacer(minLength: 0)
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(Theme.t4)
                    .accessibilityHidden(true)
            }
            .font(Theme.font(.label))
            .foregroundStyle(hovered ? Theme.t1 : Theme.t3)
            .padding(.horizontal, 8)
            .frame(height: 32)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovered ? Theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help(help)
        .accessibilityLabel("\(title), \(count)")
    }
}

/// PanelNoCodeRow is "Flare checks no code yet." with "Add folders…" at the
/// end of the list column (welcome design, section 8; B12). It is a note and
/// not an update: it has no tile, and its words are quiet.
private struct PanelNoCodeRow: View {
    /// Opens Settings in the pane on the Folders tab (R838).
    let add: () -> Void
    /// The least height of the row (`noCodeRowHeight`).
    let height: CGFloat

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "folder")
                .font(.system(size: 12))
                .foregroundStyle(Theme.t3)
                .accessibilityHidden(true)
            // The sentence is the point of the row, so it takes a second
            // line before it is cut; the button keeps its size.
            Text("Flare checks no code yet.")
                .font(Theme.font(.label))
                .foregroundStyle(Theme.t3)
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
        .frame(minHeight: height)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1)
        }
    }
}
