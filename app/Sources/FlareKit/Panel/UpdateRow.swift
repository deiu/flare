import SwiftUI

// One row of the list column (prototype `.row`; plan M10): the icon, the name
// and the short effort. The name is cut at the end and the effort never, so
// the row always says how long the fix takes. The reason is not on the row:
// the group heading above it says it (Task 2).

/// UpdateRow is one update of the list. A click selects it.
struct UpdateRow: View {
    let thing: Thing
    let selected: Bool
    let select: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: select) {
            HStack(spacing: 10) {
                ThingIcon(thing: thing, size: 24)
                Text(thing.name)
                    .font(PanelTheme.font(.body, .medium))
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(shortEffort(thing.effort))
                    .font(PanelTheme.font(.caption))
                    .foregroundStyle(selected ? PanelTheme.t2 : PanelTheme.t3)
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
}
