import SwiftUI

// The tab strip of Settings at the top of the pane, after the prototype that the owner
// approved on 2026-11-28 (docs/design/ui/mockups-2026-11-28/style.css,
// `.win-tabs`): a strip on the ground of the list column (`ink0`) with a
// hairline under it, and each tab a small pill with its glyph before its
// name. It is drawn, and is not the macOS toolbar tabs, because those draw a
// large glyph over each name and turn gray in a window that is not key,
// which is not the look that the owner approved (the owner's words of 2026-12-01).
// The rule of the tabs is `settingsTabItems`, and the look of one tab is
// `SettingsTabLook`; the view only draws them.

/// SettingsTabItem is one tab of the strip: which tab it is, its name, the
/// SF Symbol before the name and whether it is the selected tab.
struct SettingsTabItem: Equatable {
    let tab: SettingsTab
    let name: String
    let glyph: String
    let selected: Bool
}

/// settingsTabItems gives the tabs of the strip in their order, with the one
/// that shows marked as selected. General shows when the app gives what it
/// needs (`general`: the store and the login model), and Code Folders and
/// Agent Access only when the app has their model (`folders`, `agent`): a
/// build with no engine has neither, because no command can run there, and a
/// panel with no Settings parts (a render test) has none of the three.
/// Sources and About show in every build. When the panel model holds a tab
/// that the strip does not show, the first tab of the strip shows, so the
/// pane never shows a tab with no name.
func settingsTabItems(selected: SettingsTab, general: Bool = true, folders: Bool, agent: Bool) -> [SettingsTabItem] {
    let all: [(tab: SettingsTab, name: String, glyph: String, shows: Bool)] = [
        (.general, "General", "gearshape", general),
        (.folders, "Code Folders", "folder", folders),
        (.agent, "Agent Access", "sparkles", agent),
        (.sources, "Sources", "books.vertical", true),
        (.about, "About", "info.circle", true),
    ]
    let shown = all.filter(\.shows)
    let pick = shown.contains { $0.tab == selected } ? selected : shown[0].tab
    return shown.map { SettingsTabItem(tab: $0.tab, name: $0.name, glyph: $0.glyph, selected: $0.tab == pick) }
}

/// SettingsTabLook is the fill and the color of the glyph and the words of
/// one tab of the strip. The selected tab has the accent tint and `t1`, as
/// the prototype's `.win-tabs span.on`. A tab under the pointer has the
/// hover look of the quiet buttons of the panel (the glyph buttons of the
/// list header: the faint `hover` fill and `t1`). Any other tab has no fill
/// and `t3`.
struct SettingsTabLook: Equatable {
    let fill: Mark
    let words: Mark

    /// Mark is one color of a tab, named by its token, so a table test reads
    /// the look and ThemeTests checks the same colors.
    enum Mark: Equatable {
        case clear, hover, accentTint, t1, t3

        var color: Color {
            switch self {
            case .clear: .clear
            case .hover: Theme.hover
            case .accentTint: Theme.accentTint
            case .t1: Theme.t1
            case .t3: Theme.t3
            }
        }
    }

    /// of gives the look of a tab that is selected or not, under the pointer
    /// or not. The selected tab keeps its look under the pointer: a click
    /// there changes nothing.
    static func of(selected: Bool, hovered: Bool) -> SettingsTabLook {
        if selected { return SettingsTabLook(fill: .accentTint, words: .t1) }
        if hovered { return SettingsTabLook(fill: .hover, words: .t1) }
        return SettingsTabLook(fill: .clear, words: .t3)
    }
}

/// SettingsTabStrip is the strip at the top of Settings in the pane: the
/// tabs of `items` in one row from the left, 2 points apart, with 8 by 10
/// points around them, on `ink0` (the ground of the list column) with a
/// `line` hairline under it. With `glyphs` off each tab shows its name only,
/// for a pane too narrow for the glyphs (`settingsStripShowsGlyphs`).
///
/// VoiceOver reads the strip as a tab bar and each tab as a button with its
/// name and its selected state. Each tab is a button, so with keyboard
/// navigation on (Full Keyboard Access) Tab reaches it and Space selects it.
struct SettingsTabStrip: View {
    let items: [SettingsTabItem]
    var glyphs = true
    let select: (SettingsTab) -> Void

    var body: some View {
        HStack(spacing: 2) {
            ForEach(items, id: \.tab) { item in
                SettingsTabButton(item: item, glyph: glyphs) { select(item.tab) }
            }
        }
        .padding(.vertical, 8)
        .padding(.horizontal, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.ink0)
        .overlay(alignment: .bottom) {
            Rectangle().fill(Theme.line).frame(height: 1)
        }
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.isTabBar)
    }
}

/// SettingsTabButton is one tab of the strip: the glyph before the name,
/// 12.5 points medium, in a pill with 5 points above and below them and a
/// radius of 7. The box of the glyph, the room between the glyph and the
/// name and the room at each side of the pill are `SettingsTabMetrics`. The
/// name never wraps and is never cut: the pane drops the glyphs where the
/// five tabs with glyphs do not fit (`settingsStripShowsGlyphs`).
/// With the keyboard focus, the tab draws `SettingsTabRing`.
private struct SettingsTabButton: View {
    let item: SettingsTabItem
    let glyph: Bool
    let select: () -> Void
    @State private var hovered = false
    @FocusState private var focused: Bool

    var body: some View {
        let look = SettingsTabLook.of(selected: item.selected, hovered: hovered)
        Button(action: select) {
            HStack(spacing: SettingsTabMetrics.gap) {
                if glyph {
                    Image(systemName: item.glyph)
                        .resizable()
                        .scaledToFit()
                        .fontWeight(.medium)
                        .frame(width: SettingsTabMetrics.glyph, height: SettingsTabMetrics.glyph)
                        .accessibilityHidden(true)
                }
                Text(item.name)
                    .font(Theme.font(.small, .medium))
                    .lineLimit(1)
                    .fixedSize()
            }
            .foregroundStyle(look.words.color)
            .padding(.vertical, 5)
            .padding(.horizontal, SettingsTabMetrics.side)
            .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(look.fill.color))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .focused($focused)
        .focusEffectDisabled()
        .overlay {
            if focused { SettingsTabRing() }
        }
        .accessibilityLabel(item.name)
        .accessibilityAddTraits(item.selected ? .isSelected : [])
    }
}

/// SettingsTabRing is the focus ring of a tab of the strip: the ring of the
/// other drawn controls (`FocusRing`, 2 points of the accent), but on the
/// edge of the pill, inside it. The tabs are 2 points apart, so a ring
/// outside the pill, as the other controls draw it, would cover the tab
/// beside it. The pill has 5 points above and below the glyph and the name
/// and `SettingsTabMetrics.side` at each side, so the ring covers neither.
struct SettingsTabRing: View {
    var body: some View {
        // FocusRing draws its line up to 4 points outside the frame that it
        // gets; the padding of 4 brings the line back onto the edge of the
        // pill, with the pill's radius.
        FocusRing(shape: RoundedRectangle(cornerRadius: 7, style: .continuous))
            .padding(4)
    }
}

/// SettingsTabMetrics are the sizes of a tab of the strip that differ from
/// the prototype, and why. The prototype's window is 520 points wide, and its
/// five tabs need about 500 of them. The pane is 476 points wide on the panel
/// and 540 on the window (R838, point 6), so the five tabs fit in one row
/// with no cut name only with a little less room in each tab. The glyph
/// keeps the prototype's box of 14 points (an SF Symbol at a font of 14
/// points is up to 21 points wide, so it is scaled to fit the box); the room
/// at the sides of a tab is 6 points (the prototype has 8), and the room
/// between the glyph and the name 4 (the prototype has 5). The name keeps its
/// size.
enum SettingsTabMetrics {
    /// The box of the glyph, as the prototype's `svg.i` of 14 by 14.
    static let glyph: CGFloat = 14
    /// The room between the glyph and the name.
    static let gap: CGFloat = 4
    /// The room at each side of a tab, inside its pill.
    static let side: CGFloat = 6
    /// The least width of a pane whose strip shows the glyphs. The five tabs
    /// with glyphs need 472.5 points with the room around the strip (and
    /// 382.5 with names only, measured on macOS 27.2); a narrower pane (388
    /// points on the narrowest panel that `panelSize` gives) shows the names
    /// only. `theStripFitsEachWidthOfThePane` measures both again.
    static let widthWithGlyphs: CGFloat = 473
}

/// settingsStripShowsGlyphs says whether the strip of a pane `width` points
/// wide shows the glyph of each tab. The pane follows the screen (`panelSize`
/// makes the panel narrower on a small screen), and a name must never be
/// cut, so the glyphs go first where the room ends.
func settingsStripShowsGlyphs(width: CGFloat) -> Bool {
    width >= SettingsTabMetrics.widthWithGlyphs
}
