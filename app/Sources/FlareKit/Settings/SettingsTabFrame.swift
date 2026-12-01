import SwiftUI

// The height of a tab of the Settings window (R738, which changes R731) and
// of the window's content. Each tab is as tall as its content, up to
// settingsMaxHeight, so the window fits each tab as a native settings window
// does. A tab whose content is taller scrolls inside the cap. The window's
// content is the tab strip and the tab under it (`settingsHeights`, the one
// rule, and `SettingsWindowStack`). Every tab is a form of drawn groups in
// this frame: SettingsForm and SettingsGroup, at the end of this file.

/// SettingsTabFrame is the frame of every tab of the Settings window: the
/// width of the window, the outer padding above and below the rows, and a
/// height that is the height of the rows, up to settingsMaxHeight. The rows
/// are stacked from the top left with no spacing, so the first row starts
/// at the same place in every tab (R731). One row may scroll; it is marked
/// with `settingsScroll()`, and it takes the height that the other rows
/// leave under the cap.
struct SettingsTabFrame<Content: View>: View {
    /// The padding above and below the rows. SettingsForm gives 0, because
    /// the form has its own padding above its first group and below its
    /// last.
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
        // The rule of the window with no strip: a tab drawn alone answers as
        // the window's content answers.
        return CGSize(width: width, height: settingsHeights(strip: 0, tab: full, offered: proposal.height).window)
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

/// SettingsHeights is the height of the content of the Settings window and
/// the height that the tab under the strip gets.
struct SettingsHeights: Equatable {
    let window: CGFloat
    let tab: CGFloat
}

/// settingsHeights is the one rule of the height of the Settings window's
/// content: the strip, with the tab under it.
///
/// With no offer of a height (an offer of 0, of infinity or none), the
/// content is the height of the strip plus the height of the tab's content,
/// at most the strip plus settingsMaxHeight, up to a whole point, and the
/// tab gets its content's height up to the cap. The window of the Settings
/// scene asks its content for its minimum (an offer of 0) and its maximum
/// (an offer of infinity) and takes a height between them (R676), so both
/// answers are this height, and the window takes it at each tab and each
/// change of a tab. A tab
/// drawn alone answers by this rule with no strip (SettingsTabStack), so it
/// keeps the rule of R738.
///
/// Any other offer is the height that the window really has. The content
/// takes it, the strip stays at the top, and the tab gets what is left under
/// the strip, so a window that does not follow the tab cuts no row: the tab
/// scrolls in what it gets (R296), from its top (R731).
func settingsHeights(strip: CGFloat, tab: CGFloat, offered: CGFloat?) -> SettingsHeights {
    let shown = min(tab, settingsMaxHeight)
    guard let offered, offered > 0, offered.isFinite else {
        // Up to a whole point: the window takes whole points, and a window
        // that kept the part of a point under the content would scroll the
        // tab by that part.
        return SettingsHeights(window: (strip + shown).rounded(.up), tab: shown)
    }
    return SettingsHeights(window: offered, tab: max(offered - strip, 0))
}

/// SettingsWindowStack is the content of the Settings window: the tab strip
/// (the first subview) at the top at its own height, and the tab (the second)
/// under it, with the heights of `settingsHeights`. It is a layout and not a
/// VStack, because a VStack gives two rows that both take an offer a share
/// that depends on its own order of asking, and the strip must never give
/// up a point.
struct SettingsWindowStack: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? settingsWidth
        let (strip, tab) = ideal(width: width, subviews: subviews)
        return CGSize(width: width, height: settingsHeights(strip: strip, tab: tab, offered: proposal.height).window)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        assert(subviews.count == 2, "the Settings window holds the strip and one tab")
        let (strip, tab) = ideal(width: bounds.width, subviews: subviews)
        let heights = settingsHeights(strip: strip, tab: tab, offered: bounds.height)
        subviews.first?.place(
            at: CGPoint(x: bounds.minX, y: bounds.minY), anchor: .topLeading,
            proposal: ProposedViewSize(width: bounds.width, height: strip))
        subviews.last?.place(
            at: CGPoint(x: bounds.minX, y: bounds.minY + strip), anchor: .topLeading,
            proposal: ProposedViewSize(width: bounds.width, height: heights.tab))
    }

    /// ideal gives the height that the strip and the tab ask for at `width`
    /// with no offer of a height: the strip's own height, and the tab's
    /// content up to the cap.
    private func ideal(width: CGFloat, subviews: Subviews) -> (strip: CGFloat, tab: CGFloat) {
        let offer = ProposedViewSize(width: width, height: nil)
        let strip = subviews.count > 1 ? subviews[0].sizeThatFits(offer).height : 0
        let tab = subviews.last?.sizeThatFits(offer).height ?? 0
        return (strip, tab)
    }
}

/// SettingsForm is a tab of the Settings window: the drawn groups of the
/// prototype's `.form` (SettingsGroup) in a scroll, in the frame of every
/// tab (R738). The scroll is the one row of the frame that scrolls, so the
/// tab is as tall as its groups up to settingsMaxHeight, and a longer tab
/// scrolls inside the cap. A ScrollView asked for its ideal height (a width
/// and no height) answers the height of its content, which the frame takes.
/// The page has the prototype's padding, 18 points above the first group,
/// 20 at the sides and 22 under the last, and 14 points between the groups,
/// so the first group starts at the same place in every tab (R731).
struct SettingsForm<Content: View>: View {
    /// The ID of a row that the form brings into view when it shows and
    /// when the ID changes, or nil. The row names it with
    /// `settingsScrollTarget`, not with `id`.
    var scrollTo: AnyHashable?
    let content: () -> Content

    init(scrollTo: AnyHashable? = nil, @ViewBuilder content: @escaping () -> Content) {
        self.scrollTo = scrollTo
        self.content = content
    }

    var body: some View {
        SettingsTabFrame(padding: 0) {
            // The reader adds no layout of its own, so the scroll keeps its
            // ideal height (R662). It wraps the scroll, and the mark of the
            // scroll row is on the reader, because the stack reads the mark
            // of its direct subview only. With no anchor the scroll moves
            // only as far as it must, so a row already in sight stays put.
            ScrollViewReader { proxy in
                ScrollView(.vertical) {
                    VStack(alignment: .leading, spacing: 14) {
                        content()
                    }
                    .padding(.top, 18)
                    .padding(.horizontal, 20)
                    .padding(.bottom, 22)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .onChange(of: scrollTo, initial: true) { _, id in
                    if let id { proxy.scrollTo(id) }
                }
            }
            .settingsScroll()
        }
        // The font of the page is the font of a row's label: 13 points,
        // medium (the prototype's `.frow .lab b`, weight 560; plan M23). The
        // name of a setting in a LabeledContent or a Toggle takes it. Every
        // other text (a sentence, a path, a help line) sets its own font,
        // and so does a glyph, which would else take the medium weight and
        // look heavier than the same glyph in the panel.
        .font(Theme.font(.body, .medium))
        // Every row with a label and a control is laid out as the
        // prototype's `.frow` (SettingsRowStyle).
        .labeledContentStyle(SettingsRowStyle())
        // Every switch of every tab is the drawn switch of the prototype
        // (`FlareSwitchStyle`), not the macOS switch.
        .toggleStyle(.flareSwitch)
        // The page draws on the ground of the window (the prototype's
        // `.win`, `ink1`), as the panel's pane does.
        .background(Theme.ink1)
        .foregroundStyle(Theme.t1)
    }
}

/// SettingsGroup is one group of a Settings tab, the prototype's `.group`:
/// a box with the fill `calmTint`, a `line` hairline inside its edge and a
/// radius of 10. Each row has 11 by 14 points around it, as `.frow`, and a
/// `line` hairline lies between two rows, across the whole box. The group
/// draws the hairlines itself from the rows that its content gives, so a row
/// that shows only in some states (a problem, a line of macOS) gets its
/// hairline with it, and a row that gives no view gets none. The name of the
/// group (`FormHeader`) is above the box and its footer (`FormFooter`) under
/// it, 6 points apart, at the left edge of the box.
///
/// It takes the arguments of a SwiftUI Section (the rows, a header and a
/// footer), so a tab reads as a form of sections.
struct SettingsGroup<Rows: View, Header: View, Footer: View>: View {
    let rows: Rows
    let header: Header
    let footer: Footer

    init(
        @ViewBuilder content: () -> Rows, @ViewBuilder header: () -> Header, @ViewBuilder footer: () -> Footer
    ) {
        rows = content()
        self.header = header()
        self.footer = footer()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            header
            VStack(alignment: .leading, spacing: 0) {
                Group(subviews: rows) { subviews in
                    ForEach(subviews) { row in
                        if row.id != subviews.first?.id {
                            Rectangle().fill(Theme.line).frame(height: 1)
                        }
                        let padded = row
                            .padding(.vertical, 11)
                            .padding(.horizontal, 14)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        // The scroll of the form finds an ID only when it is
                        // set here: an `id` inside a row that this group
                        // takes apart is not seen by a ScrollViewReader.
                        if let id = row.containerValues.settingsScrollID {
                            padded.id(id)
                        } else {
                            padded
                        }
                    }
                }
            }
            .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Theme.calmTint))
            .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(Theme.line))
            footer
        }
    }
}

extension ContainerValues {
    /// The ID of a row of a SettingsGroup that its form can scroll to
    /// (`SettingsForm.scrollTo`), or nil.
    @Entry var settingsScrollID: AnyHashable? = nil
}

extension View {
    /// settingsScrollTarget names a row of a SettingsGroup with `id`, so its
    /// form can bring the row into view (`SettingsForm.scrollTo`).
    func settingsScrollTarget(_ id: some Hashable) -> some View {
        containerValue(\.settingsScrollID, AnyHashable(id))
    }
}

extension SettingsGroup where Header == EmptyView, Footer == EmptyView {
    /// Makes a group with no name and no footer.
    init(@ViewBuilder content: () -> Rows) {
        self.init(content: content, header: { EmptyView() }, footer: { EmptyView() })
    }
}

extension SettingsGroup where Footer == EmptyView {
    /// Makes a group with a name and no footer.
    init(@ViewBuilder content: () -> Rows, @ViewBuilder header: () -> Header) {
        self.init(content: content, header: header, footer: { EmptyView() })
    }
}

extension SettingsGroup where Header == EmptyView {
    /// Makes a group with a footer and no name.
    init(@ViewBuilder content: () -> Rows, @ViewBuilder footer: () -> Footer) {
        self.init(content: content, header: { EmptyView() }, footer: footer)
    }
}

/// SettingsRowStyle lays out a row with a label and a control as the
/// prototype's `.frow`: the label at the left, its lines stacked 2 points
/// apart and as wide as the row allows, and the control at the right, 12
/// points from it, both centered on one line. A LabeledContent outside a
/// Form does not push its control to the right by itself, so every tab sets
/// this style (SettingsForm); the welcome window keeps its own rows.
///
/// The control side takes the automatic style again: a switch with
/// `labelsHidden()` sits in a LabeledContent of its own (FlareSwitchStyle),
/// and the automatic style hides that label, so the name of a row never
/// shows twice.
struct SettingsRowStyle: LabeledContentStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                configuration.label
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            configuration.content
                .labeledContentStyle(.automatic)
        }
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
/// draws it.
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
