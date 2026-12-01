import SwiftUI

// The height of a tab of the Settings window (R738, which changes R731).
// Each tab is as tall as its content, up to settingsMaxHeight, so the window
// fits each tab as a native settings window does. A tab whose content is
// taller scrolls inside the cap. Every tab is a grouped form (R699) in this
// frame: SettingsForm, at the end of this file.

/// SettingsTabFrame is the frame of every tab of the Settings window: the
/// width of the window, the outer padding above and below the rows, and a
/// height that is the height of the rows, up to settingsMaxHeight. The rows
/// are stacked from the top left with no spacing, so the first row starts
/// at the same place in every tab (R731). One row may scroll; it is marked
/// with `settingsScroll()`, and it takes the height that the other rows
/// leave under the cap.
struct SettingsTabFrame<Content: View>: View {
    /// The padding above and below the rows. SettingsForm gives 0, because
    /// a grouped form has its own margin above its first group and below
    /// its last.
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

/// SettingsForm is a tab of the Settings window as a standard grouped form
/// (R699), in the frame of every tab (R738). The form is the one row of the
/// frame that scrolls, so the tab is as tall as the form's content up to
/// settingsMaxHeight, and a longer form scrolls inside the cap. A grouped
/// form scrolls by itself on macOS, and asked for its ideal height (a width
/// and no height) it answers the height of its rows, which the frame takes.
/// The frame has no padding of its own: the form has its own margin above
/// the first group, so the first group starts at the same place in every
/// tab (R731).
struct SettingsForm<Content: View>: View {
    /// The ID of a row that the form brings into view when it shows and
    /// when the ID changes, or nil.
    var scrollTo: AnyHashable?
    let content: () -> Content

    init(scrollTo: AnyHashable? = nil, @ViewBuilder content: @escaping () -> Content) {
        self.scrollTo = scrollTo
        self.content = content
    }

    var body: some View {
        SettingsTabFrame(padding: 0) {
            // The reader adds no layout of its own, so the form keeps its
            // ideal height (R662). It wraps the form, and the mark of the
            // scroll row is on the reader, because the stack reads the mark
            // of its direct subview only. With no anchor the form moves only
            // as far as it must, so a row already in sight stays put.
            ScrollViewReader { proxy in
                Form {
                    content()
                }
                .formStyle(.grouped)
                // The form's own font is the font of a row's label: 13
                // points, medium (the prototype's `.frow .lab b`, weight
                // 560; plan M23). The string label of a LabeledContent
                // takes it with no change of the control.
                // Every other text of a form (a sentence, a path, a help
                // line) sets its own font, and so does a glyph, which would
                // else take the medium weight and look heavier than the
                // same glyph in the panel.
                .font(Theme.font(.body, .medium))
                // The form draws on the ground of the window (the
                // prototype's `.win`, `ink1`), as the panel's pane does, and
                // not on the system's window color. The groups keep the
                // native fill of the grouped form: the grouped form
                // ignored `listRowBackground` in the render tests (a try on
                // the form, a section and a row drew the same pixels, plan
                // Task 13), and the native fill is within a few steps of
                // the prototype's `calm-tint` on this ground.
                .scrollContentBackground(.hidden)
                // Every switch of every tab is the drawn switch of the
                // prototype (`FlareSwitchStyle`), not the macOS switch.
                .toggleStyle(.flareSwitch)
                .onChange(of: scrollTo, initial: true) { _, id in
                    if let id { proxy.scrollTo(id) }
                }
            }
            .settingsScroll()
        }
        .background(Theme.ink1)
        .foregroundStyle(Theme.t1)
    }
}

/// FormHeader is the name of a group of a Settings form. It has the look of
/// the headings of the panel's sections ("How to fix", "Problems" of the
/// status view), so Settings and the panel name a group in one way.
struct FormHeader: View {
    let words: String

    init(_ words: String) {
        self.words = words
    }

    var body: some View {
        Text(words)
            .font(Theme.font(.label, .semibold))
            .foregroundStyle(Theme.t3)
    }
}

/// FormFooter is the line under a group of a Settings form: a fact that the
/// rows do not say. It starts at the left edge of the group, as the mockup
/// draws it, and not at the right, where macOS puts a footer.
struct FormFooter: View {
    let words: String

    init(_ words: String) {
        self.words = words
    }

    var body: some View {
        Text(words)
            .font(Theme.font(.label))
            .foregroundStyle(Theme.t3)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// FormSubtitle is the second line of a row's label: the help text of a
/// control, shown only when it adds a fact (R699). It has the look of the
/// prototype's `.frow .lab small`: 12 points, regular, `t3`.
struct FormSubtitle: View {
    let words: String

    init(_ words: String) {
        self.words = words
    }

    var body: some View {
        Text(words)
            .font(Theme.font(.label))
            .foregroundStyle(Theme.t3)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// ProblemRow is a row of a Settings form that says what is wrong, with the
/// warning glyph, and the button that fixes it at its right (the macOS
/// state of notifications, a login item that waits for approval).
struct ProblemRow: View {
    let words: String
    let button: String
    var help: String?
    let action: () -> Void

    var body: some View {
        LabeledContent {
            Button(button, action: action)
                .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                .fixedSize()
                .help(help ?? "")
        } label: {
            Label {
                // A sentence and not the name of a setting, so it has the
                // regular weight of body text, not the medium of a label.
                Text(words)
                    .font(Theme.font(.body))
                    .fixedSize(horizontal: false, vertical: true)
            } icon: {
                // The warning tone of the panel's status zone: a problem
                // to fix, not a threat.
                Image(systemName: "exclamationmark.triangle")
                    .font(Theme.font(.body))
                    .foregroundStyle(Theme.aging)
            }
        }
    }
}
