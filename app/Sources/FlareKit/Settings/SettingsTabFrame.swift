import SwiftUI

// The height of a tab of the Settings window (R738, which changes R731).
// Each tab is as tall as its content, up to settingsMaxHeight, so the window
// fits each tab as a native settings window does. A tab whose content is
// taller scrolls inside the cap.

/// SettingsTabFrame is the frame of every tab of the Settings window: the
/// width of the window, the outer padding above and below the rows, and a
/// height that is the height of the rows, up to settingsMaxHeight. The rows
/// are stacked from the top left with no spacing, so the first row starts
/// at the same place in every tab (R731). One row may scroll; it is marked
/// with `settingsScroll()`, and it takes the height that the other rows
/// leave under the cap.
struct SettingsTabFrame<Content: View>: View {
    /// The padding above and below the rows. The Health tab gives 0,
    /// because its padding is inside its one scroll (R380).
    var padding: CGFloat = 8
    @ViewBuilder let content: () -> Content

    var body: some View {
        SettingsTabStack(maxHeight: settingsMaxHeight - 2 * padding) {
            content()
        }
        .padding(.vertical, padding)
        // The width is fixed outside the stack: the window asks its content
        // for the minimum and the maximum size with a width of 0 and of
        // infinity too (R676), and the rows must be measured at the width
        // that they are drawn at, or their text wraps otherwise and the two
        // answers differ.
        .frame(width: settingsWidth, alignment: .topLeading)
    }
}

extension View {
    /// settingsScroll marks the row of a Settings tab that scrolls, which
    /// SettingsTabStack gives the height that the other rows leave. A tab
    /// has at most one such row: the stack has one remainder to give.
    func settingsScroll() -> some View {
        layoutValue(key: SettingsScrollKey.self, value: true)
    }
}

/// SettingsScrollKey marks the row of a Settings tab that scrolls.
private struct SettingsScrollKey: LayoutValueKey {
    static let defaultValue = false
}

/// SettingsTabStack stacks the rows of a Settings tab from the top, at the
/// width offered, and is as tall as the rows, up to `maxHeight`. The row
/// marked with `settingsScroll()` takes its ideal height (a ScrollView
/// asked for its ideal height answers with the height of its content) up
/// to what the other rows leave under the cap.
///
/// The heights come from ideal heights in one layout pass and no state is
/// stored, so a new tab asks for its real height on its first pass and the
/// window never opens as a strip (R662).
///
/// The SwiftUI Settings window on macOS 15 takes no ideal size: it asks its
/// content for the minimum (an offer of 0) and the maximum (an offer of
/// infinity) and keeps a restored height that lies between them (R676). So
/// the stack answers its full height to an offer of 0, of infinity and of
/// no height: its minimum equals its maximum, and the window takes the
/// tab's height. Any other offer is the height that the window really has,
/// so the stack takes it and places the rows from its top. A window that
/// does not follow the tab then cuts no row, because the scroll takes what
/// is left (R296), and does not center a short tab, so the first row stays
/// at the same place in every tab (R731).
struct SettingsTabStack: Layout {
    let maxHeight: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? settingsWidth
        let full = heights(width: width, room: maxHeight, subviews: subviews).reduce(0, +)
        guard let offered = proposal.height, offered > 0, offered.isFinite else {
            return CGSize(width: width, height: full)
        }
        return CGSize(width: width, height: offered)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = bounds.minY
        let rows = heights(width: bounds.width, room: bounds.height, subviews: subviews)
        for (subview, height) in zip(subviews, rows) {
            subview.place(
                at: CGPoint(x: bounds.minX, y: y), anchor: .topLeading,
                proposal: ProposedViewSize(width: bounds.width, height: height))
            y += height
        }
    }

    /// heights gives the height of each row at `width` when the stack has
    /// `room`: every row at its ideal height, and the scroll at most what the
    /// other rows leave of `room`. The size and the placement both use it,
    /// so the rows fill exactly the height that the stack answered. A tab
    /// with no scroll is never capped; a test checks that the General tab
    /// fits under the cap.
    private func heights(width: CGFloat, room: CGFloat, subviews: Subviews) -> [CGFloat] {
        assert(
            subviews.filter { $0[SettingsScrollKey.self] }.count <= 1,
            "a Settings tab has at most one row marked with settingsScroll()")
        let ideal = ProposedViewSize(width: width, height: nil)
        let rows = subviews.map { $0.sizeThatFits(ideal).height }
        let fixed = zip(subviews, rows).filter { !$0.0[SettingsScrollKey.self] }.map(\.1).reduce(0, +)
        return zip(subviews, rows).map { subview, height in
            subview[SettingsScrollKey.self] ? min(height, max(room - fixed, 0)) : height
        }
    }
}
