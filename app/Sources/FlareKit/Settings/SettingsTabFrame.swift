import SwiftUI

// The form of every Settings tab (R699, R838): drawn groups in a scroll that
// takes the width and the height that the pane of the panel gives it, 476
// points wide on the panel, 540 on the window of "Keep open in a window" and
// 388 on a narrow panel. The tab no longer sets its own size: the Settings
// window, whose height followed each tab (R738), left with ruling R838.

/// SettingsForm is a tab of Settings in the pane: the drawn groups of the
/// prototype's `.form` (SettingsGroup) in a scroll that fills the room that
/// the pane gives under the tab strip, so a tab taller than the pane scrolls
/// and the bar of the pane stays in sight (R838, point 6). The page has the
/// prototype's padding, 18 points above the first group, 20 at the sides and
/// 22 under the last, and 14 points between the groups, so the first group
/// starts at the same place in every tab (R731). Its edges fade where the
/// content goes on, as every scroll of the pane does (`scrollEdgeFade`).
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
        // With no anchor the scroll moves only as far as it must, so a row
        // already in sight stays put. A form with no row to bring into view
        // never scrolls by code, so each new tab starts at its top.
        ScrollViewReader { proxy in
            ScrollView(.vertical) {
                VStack(alignment: .leading, spacing: 14) {
                    content()
                }
                // The prototype's padding, less the margins of the fades,
                // which hold the rest of it.
                .padding(.top, 18 - ScrollFade.topHeight)
                .padding(.horizontal, 20)
                .padding(.bottom, 22 - ScrollFade.bottomHeight)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollEdgeFade()
            .onChange(of: scrollTo, initial: true) { _, id in
                if let id { proxy.scrollTo(id) }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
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
