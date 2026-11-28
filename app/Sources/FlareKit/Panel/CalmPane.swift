import SwiftUI

// The pane of an empty tab (Part B row 40; M21, R804): today's calm block
// with its ways out, in the prototype's `.rest` look, centered in the pane.
// The title is the tab's (`UrgencyTab.emptyTitle`), the line is today's, and
// the rows go to the nearest tab with updates (`emptyTabLink`) and to the
// Ignored list (`ignoredLinkCount`), as today's `EmptyTabBlock` does. Task 7
// adds the other states with no list here.

/// CalmPane is the pane of an empty tab.
struct CalmPane: View {
    let tab: UrgencyTab
    /// The tab to link to and its count, or nil for no row.
    let link: (tab: UrgencyTab, count: Int)?
    /// The count of "Ignored", or nil for no row.
    let ignored: Int?
    let choose: (UrgencyTab) -> Void
    let openIgnored: () -> Void

    /// The line under the title of an empty tab, today's words (R549).
    static let line = "Fixed, or ignored by you."

    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: "checkmark.circle")
                .font(.system(size: 34, weight: .light))
                .foregroundStyle(PanelTheme.ok)
                .accessibilityHidden(true)
            Text(tab.emptyTitle)
                .font(PanelTheme.font(.heading, .semibold))
                .tracking(-0.3)
                .foregroundStyle(PanelTheme.t1)
                .padding(.top, 6)
            Text(Self.line)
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
