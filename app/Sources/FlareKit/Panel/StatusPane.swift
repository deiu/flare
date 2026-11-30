import SwiftUI

// The status view of the pane (plan of the two-part panel, Task 11; O3, M11;
// prototype `statusPane` and its `.p-head`, `.tile.flat`, `.kv`, `.sec`,
// `.fold` and `.raw`; shots/dark-status.png and dark-problem-status.png).
// It is the Health tab of today in the pane: the tile in the tone of the
// lamp, the verdict with the light of the data, the facts, "Problems" (or "Notes") and "What Flare did not
// check", each row opening in place to its raw lines. `statusViewRows` gives
// every word and every choice; this file only lays them out. The part
// scrolls inside the pane, and the pane puts the note of an Ignore and the
// action bar under it (`Pane.swift`). Paths show only here, on this Mac.

/// StatusPane is the part of the status view that scrolls.
struct StatusPane: View {
    let rows: StatusViewRows
    /// The rows that show open (`statusShownRows`).
    let open: Set<HealthRow>
    /// The part that was asked for and not yet brought into sight
    /// (`StatusViewState.asked`), or nil.
    let asked: HealthPart?
    /// Where the view scrolls for `asked`: a row, or nil for the top
    /// (`statusAsk`).
    let scroll: HealthRow?
    /// Opens or closes a row (`pressStatusRow`).
    let toggle: (HealthRow) -> Void
    /// Says that the asked part is in sight (`statusRevealed`).
    let revealed: () -> Void

    /// The ID of the top of the view, the verdict, for the scroll.
    private static let top = "status-top"

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    StatusVerdict(rows: rows)
                    if !rows.facts.isEmpty {
                        StatusFacts(facts: rows.facts)
                    }
                    section(rows.problemsHeading, rows.problems)
                    section(StatusViewWords.notChecked, rows.notChecked)
                }
                .padding(.top, 22)
                .padding(.horizontal, 24)
                .padding(.bottom, 24)
                .frame(maxWidth: .infinity, alignment: .leading)
                // The top is the whole content with its margin, so a scroll
                // to the top shows the margin above the verdict too.
                .id(Self.top)
            }
            // A part that "Learn more" or a click on "Flare cannot see"
            // asked for comes into sight when the view shows, and again at
            // each new ask while it shows. The rows are laid out only after
            // this turn when the view has just appeared, so the scroll waits
            // one turn, as the Health tab's did (R676).
            .onChange(of: asked, initial: true) { _, asked in
                guard asked != nil else { return }
                let target = scroll
                Task { @MainActor in
                    if let target {
                        proxy.scrollTo(target, anchor: .top)
                    } else {
                        proxy.scrollTo(Self.top, anchor: .top)
                    }
                    revealed()
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    /// section is a heading and its rows, or nothing with no row.
    @ViewBuilder private func section(_ heading: String, _ folds: [StatusFold]) -> some View {
        if !folds.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                Text(heading)
                    .font(PanelTheme.font(.label, .semibold))
                    .foregroundStyle(PanelTheme.t3)
                    .accessibilityAddTraits(.isHeader)
                ForEach(folds, id: \.row) { fold in
                    StatusFoldRow(fold: fold, isOpen: open.contains(fold.row)) { toggle(fold.row) }
                        .id(fold.row)
                }
            }
        }
    }
}

/// StatusVerdict is the head of the view (prototype `.p-head`): the tile in
/// the tone of the lamp (`StatusViewRows.tone`) with the glyph of that tone,
/// the verdict as the title, the small lines under it, and the light of the
/// data under them, as the Health tab draws it beside its verdict. The tile
/// says how Flare is (a failed scan is red), and the light says how old the
/// data is, so a red tile over fresh data still shows the level.
private struct StatusVerdict: View {
    let rows: StatusViewRows

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            StatusTile(tone: rows.tone)
            VStack(alignment: .leading, spacing: 3) {
                Text(rows.verdict.words)
                    .font(PanelTheme.font(.title, .semibold))
                    .foregroundStyle(PanelTheme.t1)
                    .tracking(-0.2)
                    .lineBox(22, size: .title)
                    .fixedSize(horizontal: false, vertical: true)
                ForEach(rows.lines, id: \.self) { line in
                    Text(line)
                        .font(PanelTheme.font(.small))
                        .foregroundStyle(PanelTheme.t3)
                        .lineBox(.small)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let light = rows.light {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Image(systemName: light.symbol)
                            .font(.system(size: 11))
                            .foregroundStyle(light.tone.lampColor)
                        Text(light.words)
                            .font(PanelTheme.font(.small))
                            .foregroundStyle(PanelTheme.t2)
                            .lineBox(.small)
                    }
                    .padding(.top, 3)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        // VoiceOver reads the verdict, the level of the light and the lines
        // as one heading, as the Health tab did, so the level is never read
        // apart from what it is about.
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(([rows.verdict.words] + (rows.light.map { [$0.words] } ?? []) + rows.lines).joined(separator: ". "))
        .accessibilityAddTraits(.isHeader)
    }
}

/// StatusTile is the 44 point tile of the head (prototype `.tile.lg.flat`):
/// the glyph of the tone (`statusTileSymbol`) in its color, on a tint of it.
/// It has no tooltip: the light under the verdict says the level in words.
/// VoiceOver skips it as a decoration, because the label of the head reads
/// the verdict that the tone comes from.
private struct StatusTile: View {
    let tone: StatusTone

    var body: some View {
        let color = tone.tileColor
        RoundedRectangle(cornerRadius: 11, style: .continuous)
            .fill(color.opacity(0.17))
            .frame(width: 44, height: 44)
            .overlay {
                Image(systemName: statusTileSymbol(tone))
                    .font(.system(size: 20, weight: .medium))
                    .foregroundStyle(color)
            }
            .accessibilityHidden(true)
    }
}

/// StatusFacts is the box of the facts (prototype `.kv`): one row for each
/// fact, the label at the left with its note under it, the value at the
/// right, warm for old data.
private struct StatusFacts: View {
    let facts: [StatusFact]

    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(facts.enumerated()), id: \.offset) { index, fact in
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(fact.label)
                            .foregroundStyle(PanelTheme.t1)
                        if let note = fact.note {
                            Text(note)
                                .font(PanelTheme.font(.caption))
                                .foregroundStyle(PanelTheme.t3)
                                .textSelection(.enabled)
                        }
                    }
                    Spacer(minLength: 12)
                    Text(fact.value)
                        .foregroundStyle(fact.warm ? PanelTheme.aging : PanelTheme.t2)
                        .multilineTextAlignment(.trailing)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .font(PanelTheme.font(.body))
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .overlay(alignment: .top) {
                    if index > 0 {
                        Rectangle().fill(PanelTheme.line).frame(height: 1)
                    }
                }
                .accessibilityElement(children: .combine)
            }
        }
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(PanelTheme.calmTint))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(PanelTheme.line))
    }
}

/// StatusFoldRow is one row that opens in place (prototype `.fold.wrap`):
/// its words, its note under them, its count and a chevron; open, its raw
/// lines or its inputs, which a person can select and copy. The whole head is
/// one button, so it is reachable by keyboard, and it says "collapsed" or
/// "expanded" to VoiceOver. A row with nothing to show is plain words. It
/// opens with no animation, as the folds of the plan and the Docker group.
private struct StatusFoldRow: View {
    let fold: StatusFold
    let isOpen: Bool
    let toggle: () -> Void
    @State private var hovered = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if fold.opens {
                Button(action: toggle) { head }
                    .buttonStyle(.plain)
                    .onHover { hovered = $0 }
                    .help(StatusViewWords.rowHelp(isOpen: isOpen))
                    .accessibilityValue(isOpen ? "expanded" : "collapsed")
                if isOpen {
                    detail
                }
            } else {
                head
            }
        }
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(PanelTheme.calmTint))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(PanelTheme.line))
        .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
    }

    private var head: some View {
        HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 1) {
                Text(fold.words)
                    .font(PanelTheme.font(.body, .semibold))
                    .foregroundStyle(PanelTheme.t1)
                    .fixedSize(horizontal: false, vertical: true)
                if let note = fold.note {
                    Text(note)
                        .font(PanelTheme.font(.caption))
                        .foregroundStyle(PanelTheme.t3)
                        .lineBox(.caption)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let count = fold.count {
                Text("\(count)")
                    .font(PanelTheme.font(.caption))
                    .monospacedDigit()
                    .foregroundStyle(PanelTheme.t3)
            }
            if fold.opens {
                Image(systemName: "chevron.right")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(PanelTheme.t4)
                    .rotationEffect(.degrees(isOpen ? 90 : 0))
                    .frame(width: 14)
                    .accessibilityHidden(true)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .frame(minHeight: 40)
        .background(fold.opens && hovered ? PanelTheme.hover : .clear)
        .contentShape(Rectangle())
    }

    /// detail is the open part: the raw lines of a problem whole, one per
    /// line, never reworded (R196), or the inputs of a not checked row.
    @ViewBuilder private var detail: some View {
        if !fold.lines.isEmpty {
            Text(fold.lines.joined(separator: "\n"))
                .font(PanelTheme.mono(.caption))
                .foregroundStyle(PanelTheme.t3)
                .lineSpacing(3)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12)
                .padding(.top, 8)
                .padding(.bottom, 10)
        } else {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(fold.items.enumerated()), id: \.offset) { _, item in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(item.name)
                            .foregroundStyle(PanelTheme.t2)
                            .lineLimit(1)
                            .truncationMode(.middle)
                            .layoutPriority(1)
                        if let place = item.place {
                            Text(place)
                                .foregroundStyle(PanelTheme.t3)
                                .lineLimit(1)
                                .truncationMode(.middle)
                                .help(item.help ?? place)
                        }
                        Spacer(minLength: 0)
                    }
                }
            }
            .font(PanelTheme.mono(.caption))
            .textSelection(.enabled)
            .padding(.horizontal, 12)
            .padding(.top, 8)
            .padding(.bottom, 10)
        }
    }
}
