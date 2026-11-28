import SwiftUI

// The list column of the panel (prototype `.queue`): the header, the three
// tabs with their counts, and the rows of the shown tab in a scroll view that
// fills the height. The numbers are those of style.css: a header of 50
// points, tabs of 28 points in a soft track, rows of 36 points. Task 2 adds
// the group headings, the progress line, the Ignored list and the no-code
// row; Task 7 adds the header buttons and the status zone.

/// ListColumn is the left part of the panel.
struct ListColumn: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    let checks: CheckController?

    var body: some View {
        let tab = presenter.shownTab
        let ids = presenter.screen.tabs[tab] ?? []
        VStack(alignment: .leading, spacing: 0) {
            header
            PanelTabBar(presenter: presenter, checks: checks)
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(ids, id: \.self) { id in
                        if let thing = presenter.thing(id) {
                            UpdateRow(thing: thing, selected: model.selected[tab] == id) {
                                model.select(id, in: tab)
                            }
                        }
                    }
                }
                .padding(.top, 6)
                .padding(.horizontal, 8)
                .padding(.bottom, 10)
            }
            .scrollIndicators(.automatic)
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

    /// The header is lit while the Urgent tab has updates, as the
    /// prototype's `.queue.lit`; the glow and the ember spark are only a
    /// signal, and the count of the tab says the same in words.
    private var lit: Bool {
        presenter.screen.tabs[.urgent]?.isEmpty == false
    }

    private var header: some View {
        HStack(spacing: 8) {
            PanelMark(lit: lit)
            Text("Flare")
                .font(PanelTheme.font(.wordmark, .semibold))
                .tracking(-0.15)
            Spacer(minLength: 0)
        }
        .padding(.leading, 16)
        .padding(.trailing, 10)
        .frame(height: 50)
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
        let shown = presenter.shownTab == tab
        return Button {
            // A tab change is a step of the person, so it ends a held check
            // result, as the tab bar of the popover does.
            checks?.dismissHeld()
            presenter.chooseTab(tab)
        } label: {
            HStack(spacing: 6) {
                if tab == .urgent && count > 0 {
                    Circle().fill(PanelTheme.attack).frame(width: 6, height: 6)
                }
                Text(tab.title)
                    .font(PanelTheme.font(.small, .medium))
                    .foregroundStyle(shown ? PanelTheme.t1 : PanelTheme.t3)
                Text("\(count)")
                    .font(PanelTheme.font(.small, .medium))
                    .monospacedDigit()
                    .foregroundStyle(PanelTheme.t3)
            }
            .lineLimit(1)
            .frame(maxWidth: .infinity)
            .frame(height: 28)
            .background {
                if shown {
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(PanelTheme.ink3)
                        .shadow(color: PanelTheme.segShadow, radius: 1, y: 1)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(tab.title), \(count)")
        .accessibilityAddTraits(shown ? .isSelected : [])
    }
}
