import SwiftUI

// The mode switch (`Updates` | `Network`) and the dedicated Network list in
// the left column. Network rows use a two-line flow layout with verdict glyphs
// and monospace targets so outgoing network events and passive leak-surface
// checks are immediately distinct from one-line CVE update rows.

/// PanelModeSwitch switches the left column between `Updates` (CVEs and
/// software updates) and `Network` (outgoing network events and passive
/// leak-surface checks).
struct PanelModeSwitch: View {
    let isNetwork: Bool
    let networkCount: Int
    let networkAlert: Bool
    let chooseUpdates: () -> Void
    let chooseNetwork: () -> Void

    var body: some View {
        HStack(spacing: 2) {
            modeButton(
                title: NetworkCopy.modeUpdates, selected: !isNetwork, dot: false, count: nil, action: chooseUpdates)
            modeButton(
                title: NetworkCopy.modeNetwork, selected: isNetwork, dot: networkAlert,
                count: networkCount > 0 ? networkCount : nil, action: chooseNetwork)
        }
        .padding(3)
        .frame(height: 30)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(Theme.well)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(Theme.line, lineWidth: 1)
        )
        .padding(.horizontal, 12)
        .padding(.bottom, 8)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("View mode")
    }

    private func modeButton(
        title: String, selected: Bool, dot: Bool, count: Int?, action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: 5) {
                if dot {
                    Circle()
                        .fill(Theme.attack)
                        .frame(width: 6, height: 6)
                        .accessibilityHidden(true)
                }
                Text(title)
                    .font(Theme.font(.caption, selected ? .semibold : .medium))
                    .foregroundStyle(selected ? Theme.t1 : Theme.t3)
                if let count {
                    Text("\(count)")
                        .font(Theme.font(.tiny, .semibold))
                        .monospacedDigit()
                        .foregroundStyle(selected ? Theme.t1 : Theme.t3)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background {
                if selected {
                    RaisedSegment(radius: 6)
                        .overlay(
                            RoundedRectangle(cornerRadius: 6, style: .continuous)
                                .strokeBorder(Theme.line2, lineWidth: 1)
                        )
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
        .accessibilityLabel(count.map { "\(title), \($0)" } ?? title)
    }
}

/// NetworkList draws the grouped Network flow rows (runtime events first, then
/// passive leak-surface checks) and scrolls the selected item into sight.
/// Ignored Network items sit in a quiet collapsible drawer at the bottom so
/// they can always be restored without cluttering the Updates menu.
struct NetworkList: View {
    let sections: [NetworkSection]
    let selected: NetworkItem.ID?
    let now: Date
    let ignored: [IgnoredNetworkItem]
    let select: (NetworkItem.ID) -> Void
    let showAgain: (NetworkItem.ID) -> Void
    @State private var showingIgnored = false

    init(
        sections: [NetworkSection], selected: NetworkItem.ID?, now: Date,
        ignored: [IgnoredNetworkItem] = [], select: @escaping (NetworkItem.ID) -> Void,
        showAgain: @escaping (NetworkItem.ID) -> Void = { _ in }
    ) {
        self.sections = sections
        self.selected = selected
        self.now = now
        self.ignored = ignored
        self.select = select
        self.showAgain = showAgain
    }

    var body: some View {
        VStack(spacing: 0) {
            if sections.isEmpty {
                // The pane explains what was checked and whether live filtering is on.
                Spacer(minLength: 0)
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 3) {
                            ForEach(Array(sections.enumerated()), id: \.element.id) { index, section in
                                if index > 0 {
                                    Rectangle()
                                        .fill(Theme.line)
                                        .frame(height: 1)
                                        .padding(.horizontal, 8)
                                        .padding(.vertical, 6)
                                }
                                HStack(spacing: 6) {
                                    Text(section.title)
                                        .font(Theme.font(.caption, .semibold))
                                        .foregroundStyle(section.urgent ? Theme.attack : Theme.t2)
                                    Spacer(minLength: 0)
                                    Text("\(section.items.count)")
                                        .font(Theme.font(.tiny, .semibold))
                                        .monospacedDigit()
                                        .foregroundStyle(section.urgent ? Theme.attack : Theme.t2)
                                }
                                .padding(.horizontal, 8)
                                .padding(.top, index == 0 ? 4 : 2)
                                .padding(.bottom, 3)

                                ForEach(section.items) { item in
                                    NetworkRow(item: item, selected: selected == item.id, now: now) {
                                        select(item.id)
                                    }
                                    .id(item.id)
                                }
                            }
                        }
                        .padding(.horizontal, 10)
                        .padding(.bottom, 12)
                    }
                    .scrollIndicators(.automatic)
                    .scrollEdgeFade()
                    .onFirstAppear {
                        if let selected { proxy.scrollTo(selected) }
                    }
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

            if !ignored.isEmpty {
                ignoredDrawer
            }
        }
        .onChange(of: ignored.isEmpty) { _, empty in
            if empty { showingIgnored = false }
        }
    }

    private var ignoredDrawer: some View {
        VStack(alignment: .leading, spacing: 4) {
            Rectangle()
                .fill(Theme.line)
                .frame(height: 1)
            Button {
                showingIgnored.toggle()
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "eye.slash")
                        .font(.system(size: 11))
                        .foregroundStyle(Theme.t3)
                    Text("\(ignored.count) ignored")
                        .font(Theme.font(.caption, .medium))
                        .foregroundStyle(Theme.t2)
                    Spacer(minLength: 0)
                    Image(systemName: showingIgnored ? "chevron.down" : "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(Theme.t3)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if showingIgnored {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(ignored) { entry in
                        HStack(alignment: .center, spacing: 8) {
                            VStack(alignment: .leading, spacing: 1) {
                                Text(entry.title)
                                    .font(Theme.mono(.tiny))
                                    .fontWeight(.medium)
                                    .foregroundStyle(Theme.t2)
                                    .lineLimit(1)
                                    .truncationMode(.tail)
                                Text(entry.target)
                                    .font(Theme.font(.tiny))
                                    .foregroundStyle(Theme.t3)
                                    .lineLimit(1)
                                    .truncationMode(.tail)
                            }
                            Spacer(minLength: 4)
                            Button {
                                showAgain(entry.id)
                            } label: {
                                Text(NetworkCopy.showAgain)
                                    .font(Theme.font(.tiny, .semibold))
                                    .foregroundStyle(Theme.accent)
                                    .padding(.horizontal, 7)
                                    .padding(.vertical, 3)
                                    .background(
                                        RoundedRectangle(cornerRadius: 5, style: .continuous)
                                            .fill(Theme.accentTint)
                                    )
                            }
                            .buttonStyle(.plain)
                        }
                        .padding(.horizontal, 14)
                    }
                }
                .padding(.bottom, 10)
            }
        }
    }
}

/// Keep the tool visible when its latest destination changes. The pane
/// lists individual hosts so a decision never applies to the whole group.
private struct NetworkRow: View {
    let item: NetworkItem
    let selected: Bool
    let now: Date
    let choose: () -> Void
    @State private var hovered = false

    var body: some View {
        let tone = networkTone(of: item)
        let timeLabel = networkRowTime(for: item, now: now)
        let live = !item.occurrences.isEmpty
        let title = live ? item.origin : item.target
        let subtitle = live ? item.destinationLabel : item.origin
        Button(action: choose) {
            HStack(alignment: .top, spacing: 9) {
                verdictBadge(tone: tone, item: item)
                    .padding(.top, 1)
                VStack(alignment: .leading, spacing: 3) {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(title)
                            .font(Theme.mono(.caption))
                            .fontWeight(.medium)
                            .foregroundStyle(Theme.t1)
                            .lineLimit(1)
                            .truncationMode(.tail)
                        if live && item.attemptCount > 1 {
                            Text("×\(item.attemptCount)")
                                .font(Theme.font(.tiny, .medium))
                                .monospacedDigit()
                                .foregroundStyle(Theme.t2)
                                .fixedSize()
                        }
                        Spacer(minLength: 0)
                        if !timeLabel.isEmpty {
                            Text(timeLabel)
                                .font(Theme.font(.tiny))
                                .monospacedDigit()
                                .foregroundStyle(selected ? Theme.t2 : Theme.t3)
                                .fixedSize()
                        }
                    }
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(subtitle)
                            .font(Theme.font(.caption))
                            .foregroundStyle(selected ? Theme.t2 : Theme.t3)
                            .lineLimit(1)
                            .truncationMode(.tail)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        if !item.badge.isEmpty {
                            Text(item.badge)
                                .font(Theme.font(.tiny, .semibold))
                                .monospacedDigit()
                                .foregroundStyle(badgeColor(tone))
                                .fixedSize()
                        }
                    }
                }
            }
            .padding(.horizontal, 9)
            .padding(.vertical, 8)
            .background(
                RoundedRectangle(cornerRadius: 9, style: .continuous)
                    .fill(selected ? Theme.accentTint : hovered ? Theme.ink2 : Theme.ink1)
            )
            .overlay(
                RoundedRectangle(cornerRadius: 9, style: .continuous)
                    .strokeBorder(selected ? Theme.accentLine : Theme.line, lineWidth: 1)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .accessibilityLabel("\(title), \(subtitle), \(item.badge), \(live ? item.flowLabel + ", " + item.lastSeen : timeLabel)")
        .help(live ? "\(item.flowLabel) · \(item.lastSeen)" : title)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private func verdictBadge(tone: NetworkTone, item: NetworkItem) -> some View {
        let symbol: String
        let fg: Color
        let bg: Color
        switch tone {
        case .blocked:
            symbol = "shield.fill"
            fg = item.urgent ? Theme.attack : Theme.t1
            bg = item.urgent ? Theme.attackTint : Theme.soft
        case .observed:
            symbol = "arrow.up.right"
            fg = Theme.t2
            bg = Theme.soft
        case .allowed:
            symbol = "checkmark"
            fg = Theme.ok
            bg = Theme.okTint
        case .passive:
            switch item.area {
            case "docker": symbol = "externaldrive"
            case "mac": symbol = "network"
            default: symbol = "chevron.left.forwardslash.chevron.right"
            }
            fg = Theme.t2
            bg = Theme.soft
        }
        return Image(systemName: symbol)
            .font(.system(size: 11, weight: .semibold))
            .foregroundStyle(fg)
            .frame(width: 22, height: 22)
            .background(RoundedRectangle(cornerRadius: 6, style: .continuous).fill(bg))
            .accessibilityHidden(true)
    }

    private func badgeColor(_ tone: NetworkTone) -> Color {
        switch tone {
        case .blocked: item.urgent ? Theme.attack : Theme.t1
        case .observed: Theme.t2
        case .allowed: Theme.ok
        case .passive: selected ? Theme.t2 : Theme.t3
        }
    }
}
