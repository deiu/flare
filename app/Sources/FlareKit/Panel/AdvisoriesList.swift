import SwiftUI

// The Advisories list in the left column: a back row with the count, a short
// explanation that Flare checks again automatically, and selectable rows
// grouped by area (Code, Mac, Docker, or any future area). The look stays
// calm and neutral, matching IgnoredBackRow and UpdateRow without threat
// colors.

/// AdvisoriesBackRow is the top row of the Advisories list: a left chevron,
/// "Advisories" and the count. A click returns to updates (or all clear).
struct AdvisoriesBackRow: View {
    /// Uses `t2` rather than `t3` because the row sits inside `EmberGlow`,
    /// where `t3` drops below 4.5:1 contrast (`ThemeTests`).
    static let countColor = Theme.t2

    let count: Int
    let back: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: back) {
            HStack(spacing: 7) {
                Image(systemName: "chevron.left")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(hovered ? Theme.t1 : Theme.t2)
                    .accessibilityHidden(true)
                Text("Advisories")
                    .font(Theme.font(.body, .semibold))
                    .foregroundStyle(Theme.t1)
                Text("\(count)")
                    .font(Theme.font(.caption, .medium))
                    .monospacedDigit()
                    .foregroundStyle(Self.countColor)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 10)
            .frame(height: 34)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovered ? Theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 6)
        .onHover { hovered = $0 }
        .help("Back")
        .accessibilityLabel("Back, Advisories, \(count)")
    }
}

/// AdvisoriesList draws the grouped, selectable rows of advisories in the
/// list column and scrolls the selected advisory into sight.
struct AdvisoriesList: View {
    /// Uses `t2` rather than `t3` because the note sits right under the back
    /// row inside `EmberGlow`.
    static let noteColor = Theme.t2

    let groups: [AdvisoryGroup]
    let selected: Advisory.ID?
    let showNote: Bool
    let select: (Advisory.ID) -> Void

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if showNote {
                        Text(AdvisoryCopy.listNote)
                            .font(Theme.font(.caption))
                            .foregroundStyle(Self.noteColor)
                            .lineBox(.caption)
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(.horizontal, 8)
                            .padding(.top, 4)
                            .padding(.bottom, 6)
                    }
                    ForEach(groups) { group in
                        ListHeading(title: group.title, count: group.advisories.count, color: Theme.t3)
                        ForEach(group.advisories) { advisory in
                            AdvisoryRow(advisory: advisory, selected: selected == advisory.key) {
                                select(advisory.key)
                            }
                            .id(advisory.key)
                        }
                    }
                }
                .padding(.horizontal, 8)
            }
            .scrollIndicators(.automatic)
            .scrollEdgeFade()
            .onFirstAppear {
                if let selected { proxy.scrollTo(selected) }
            }
            .onChange(of: selected) { old, key in
                guard let key else { return }
                if selectionScrollAnimates(from: old) {
                    withAnimation(.easeOut(duration: 0.15)) { proxy.scrollTo(key) }
                } else {
                    proxy.scrollTo(key)
                }
            }
        }
        .frame(maxHeight: .infinity)
    }
}

/// AdvisoryRow is one selectable row in the Advisories list: a neutral area
/// tile, the component name, and the quiet context (such as the repo name).
private struct AdvisoryRow: View {
    let advisory: Advisory
    let selected: Bool
    let choose: () -> Void
    @State private var hovered = false

    var body: some View {
        let title = advisoryTitle(advisory)
        let context = advisoryRowContext(advisory)
        Button(action: choose) {
            HStack(spacing: 10) {
                GlyphTile(kind: advisoryTileKind(for: advisory.area), name: title, size: 24)
                Text(title)
                    .font(Theme.font(.body, .medium))
                    .foregroundStyle(Theme.t1)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .layoutPriority(1)
                Spacer(minLength: 6)
                if let context {
                    // Use `t2` on the selected row because `t3` on
                    // `accentTint` falls below 4.5:1 in light mode.
                    Text(context)
                        .font(Theme.font(.caption))
                        .foregroundStyle(selected ? Theme.t2 : Theme.t3)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
            }
            .padding(.horizontal, 8)
            .frame(height: 36)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .fill(selected ? Theme.accentTint : hovered ? Theme.hover : .clear)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .accessibilityLabel(context.map { "\(title), \($0)" } ?? title)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
