import SwiftUI

// One row of the list column (prototype `.row`; plan M10): the icon, the name
// and the end of the row, which is the short effort, or "Fixed" for the row
// of a held result (`panelRowEnd`, M16). The name is cut at the end and the
// end never, so the row always says how long the fix takes. The reason is not
// on the row: the group heading above it says it.

/// UpdateRow is one update of the list. A click selects it.
struct UpdateRow: View {
    let thing: Thing
    let end: PanelRowEnd
    let selected: Bool
    let select: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: select) {
            HStack(spacing: 10) {
                ThingIcon(thing: thing, size: 24)
                Text(panelRowName(thing))
                    .font(PanelTheme.font(.body, .medium))
                    .foregroundStyle(nameColor)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                endView
                    .font(PanelTheme.font(.caption))
                    .lineLimit(1)
                    .fixedSize()
                    .layoutPriority(1)
            }
            .padding(.horizontal, 8)
            .frame(height: 36)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .fill(selected ? PanelTheme.accentTint : hovered ? PanelTheme.hover : .clear)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    /// A fixed row turns quiet, as the prototype's `.row.fixed .name`, and
    /// the mark at its end says why. On the selected ground `t3` is under
    /// 4.5 to 1 in the light scheme, so a selected fixed row is `t2`, as the
    /// effort of a selected row is (ThemeTests).
    private var nameColor: Color {
        guard end == .fixed else { return PanelTheme.t1 }
        return selected ? PanelTheme.t2 : PanelTheme.t3
    }

    @ViewBuilder private var endView: some View {
        switch end {
        case .effort(let words):
            Text(words)
                .foregroundStyle(selected ? PanelTheme.t2 : PanelTheme.t3)
        case .fixed:
            HStack(spacing: 4) {
                Image(systemName: "checkmark")
                    .font(.system(size: 10, weight: .semibold))
                    .accessibilityHidden(true)
                Text("Fixed")
            }
            .foregroundStyle(PanelTheme.ok)
        }
    }
}
