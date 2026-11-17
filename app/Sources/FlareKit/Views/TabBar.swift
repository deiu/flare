import SwiftUI

// The tabs Urgent, High and Low under the header, and the progress line of
// the Urgent tab (popover redesign, spec 3.2 and 3.3; rulings R542 and
// R548).

/// TabBar shows the three tabs, each with its count. The Urgent tab has a
/// small red dot when it has things, so an urgent thing shows also while the
/// person looks at another tab (spec 3.2). A tab with no thing can still be
/// chosen; it shows its calm block, and its title and count are quiet, so
/// the tabs with things stand out (R694).
struct TabBar: View {
    let tabs: [UrgencyTab: [Thing.ID]]
    let shown: UrgencyTab
    let choose: (UrgencyTab) -> Void

    var body: some View {
        HStack(spacing: 2) {
            ForEach(UrgencyTab.allCases, id: \.self) { tab in
                tabButton(tab)
            }
        }
        .padding(3)
        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Theme.ground.opacity(0.55)))
        .overlay(RoundedRectangle(cornerRadius: 9, style: .continuous).strokeBorder(Theme.border))
        .padding(.horizontal, 12)
        .padding(.bottom, 6)
    }

    private func tabButton(_ tab: UrgencyTab) -> some View {
        let count = tabs[tab]?.count ?? 0
        let selected = tab == shown
        let empty = count == 0
        return Button { choose(tab) } label: {
            HStack(spacing: 5) {
                if tab == .urgent && count > 0 {
                    Circle().fill(Theme.urgent).frame(width: 6, height: 6)
                }
                Text(tab.title)
                    .font(Theme.text(.smallMedium))
                    .foregroundStyle(empty ? Theme.quiet : selected ? Theme.text : Theme.muted)
                Text("\(count)")
                    .font(Theme.text(.small))
                    .monospacedDigit()
                    .foregroundStyle(selected && !empty ? Theme.soft : Theme.quiet)
            }
            .lineLimit(1)
            .frame(maxWidth: .infinity, minHeight: 28)
            .background {
                if selected {
                    RoundedRectangle(cornerRadius: 6, style: .continuous).fill(Theme.softFill)
                }
            }
            // The faint fill of a row, and only on a tab that is not
            // selected: the selected tab already has its own fill, and a
            // hover on it would make the two fills look almost the same.
            .hoverFill(.row, radius: 6, active: !selected)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        // The word "thing" never reaches the person (proposal 4.6).
        .accessibilityLabel("\(tab.title), \(count == 1 ? "1 item" : "\(count) items")")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// UrgentProgressLine is "N of M fixed", with "· K ignored" when K is more
/// than 0, and a thin bar that fills N of M (ruling R548). The bar is drawn
/// with shapes and not a ProgressView, which takes the system look that
/// board D does not use.
struct UrgentProgressLine: View {
    let progress: UrgentProgress

    var body: some View {
        HStack(spacing: 10) {
            Text(words)
                .font(Theme.text(.caption))
                .monospacedDigit()
                .foregroundStyle(Theme.muted)
                .lineLimit(1)
                .fixedSize()
            Capsule()
                .fill(Theme.softFill)
                .frame(height: 4)
                .overlay(alignment: .leading) {
                    GeometryReader { space in
                        Capsule()
                            .fill(Theme.accent)
                            .frame(width: space.size.width * fraction)
                    }
                }
                .frame(maxWidth: .infinity)
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 4)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(words)
    }

    private var words: String {
        let fixed = "\(progress.fixed) of \(progress.total) fixed"
        return progress.ignoredToday > 0 ? "\(fixed) · \(progress.ignoredToday) ignored" : fixed
    }

    // M is never 0 here (urgentProgress gives nil then), but the bar must
    // not divide by it if a later change lets one through.
    private var fraction: CGFloat {
        progress.total > 0 ? CGFloat(progress.fixed) / CGFloat(progress.total) : 0
    }
}
