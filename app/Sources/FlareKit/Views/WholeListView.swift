import SwiftUI

// The whole list of a tab and the list of ignored things (popover redesign,
// spec 3.6; rulings R549, R552 and R543). A click on a row moves the card to
// that thing and never acts on the Mac.

/// WholeListView is the groups of a tab, each with its rows, and "Ignored"
/// at the end. It takes the things themselves, so a render test can give it
/// any list.
struct WholeListView: View {
    let things: [Thing]
    /// The thing on the card of this tab, marked with the accent bar.
    let cardID: Thing.ID?
    let ignored: [IgnoredRow]
    /// Moves the card to the clicked thing.
    let select: (Thing.ID) -> Void
    /// Nil hides "Show again", for a popover with no controller.
    let showAgain: ((IgnoredRow) -> Void)?
    /// The Docker group as it shows, when it is one of the things (R571).
    var docker: [Thing.ID: ShownDockerGroup] = [:]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(wholeListGroups(things, docker: docker), id: \.sign.code) { group in
                WholeListGroupTitle(group: group)
                ForEach(group.ids, id: \.self) { id in
                    if let thing = things.first(where: { $0.id == id }) {
                        WholeListRow(thing: thing, isCard: id == cardID, group: docker[id]) { select(id) }
                    }
                }
            }
            if !ignored.isEmpty {
                IgnoredSection(title: "Ignored", rows: ignored, showTab: false, showAgain: showAgain)
            }
        }
        .padding(.vertical, 6)
    }
}

/// WholeListGroupTitle is the engine's reason label and the count. The
/// label has the color of the sign and no glyph in front (owner,
/// 2026-11-12: "keep only the text"), so the color still tells the reason.
struct WholeListGroupTitle: View {
    let group: ReasonGroup

    var body: some View {
        HStack(spacing: 6) {
            Text(group.title)
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(group.sign.color)
                .lineLimit(1)
            Text("· \(group.ids.count)")
                .font(Theme.text(.caption))
                .monospacedDigit()
                .foregroundStyle(Theme.quiet)
                .fixedSize()
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .padding(.bottom, 4)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// WholeListRow is one thing: the icon, the name, the action title, the
/// short effort and a chevron. The thing on the card has a thin accent bar
/// at its leading edge (R552).
struct WholeListRow: View {
    let thing: Thing
    let isCard: Bool
    /// The shown Docker group when `thing` is the group: the row says its
    /// summary line under its name and takes the effort of its main entry.
    var group: ShownDockerGroup?
    let select: () -> Void

    @State private var hovering = false

    var body: some View {
        let words = group?.main ?? thing
        Button(action: select) {
            HStack(spacing: 10) {
                ThingIcon(thing: thing, size: 22)
                VStack(alignment: .leading, spacing: 2) {
                    Text(thing.name.isEmpty ? rowTitle(thing).title : thing.name)
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.text)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    // The count of the group may take two lines, so it
                    // shows whole; every other title is one line.
                    Text(group.map(dockerRowLine) ?? thing.action.title)
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.quiet)
                        .lineLimit(group == nil ? 1 : 2)
                        .truncationMode(.tail)
                }
                Spacer(minLength: 8)
                Text(shortEffort(words.effort))
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.quiet)
                    .lineLimit(1)
                    .fixedSize()
                Chevron()
            }
            .padding(.horizontal, 8)
            .frame(minHeight: 44)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovering ? Theme.hover : .clear))
            .overlay(alignment: .leading) {
                if isCard {
                    RoundedRectangle(cornerRadius: 1.5).fill(Theme.accent).frame(width: 3).padding(.vertical, 6)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .padding(.horizontal, 8)
        .help("Show on the card")
        .accessibilityValue(isCard ? "On the card" : "")
    }
}

/// IgnoredSection is a title and the ignored rows, each with "Show again".
/// The list of every tab names the tab of each row; the list of one tab does
/// not need to.
struct IgnoredSection: View {
    let title: String?
    let rows: [IgnoredRow]
    let showTab: Bool
    let showAgain: ((IgnoredRow) -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let title {
                SectionLabel(title: title)
                    .accessibilityAddTraits(.isHeader)
            }
            ForEach(rows) { row in
                IgnoredRowView(row: row, showTab: showTab, showAgain: showAgain)
            }
        }
    }
}

/// IgnoredRowView is the name of an ignored thing, "by your agent" when the
/// agent ignored it, and "Show again".
struct IgnoredRowView: View {
    let row: IgnoredRow
    let showTab: Bool
    let showAgain: ((IgnoredRow) -> Void)?

    var body: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(row.name)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.soft)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if let note {
                    Text(note)
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.quiet)
                        .lineLimit(1)
                }
            }
            Spacer(minLength: 8)
            if let showAgain {
                Button { showAgain(row) } label: {
                    Text("Show again")
                        .font(Theme.text(.smallMedium))
                        .foregroundStyle(Theme.accent)
                        .padding(.horizontal, 6)
                        .frame(minHeight: 28)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .fixedSize()
                .accessibilityLabel("Show \(row.name) again")
            }
        }
        .padding(.horizontal, 16)
        .frame(minHeight: 40)
    }

    private var note: String? {
        var parts: [String] = []
        if showTab { parts.append(UrgencyTab.of(when: row.when).title) }
        if row.byAgent { parts.append("by your agent") }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }
}
