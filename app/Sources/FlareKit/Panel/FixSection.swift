import SwiftUI

// "How to fix" in the pane (prototype `.sec` with `.steps` and `.cmd`): the
// fix of `paneFix`, which is the main action with all its steps, as the old
// detail view showed them (the pane took its place, and `visibleSteps` was
// the filter of the old card only), and its commands in
// the command box; then "Other fixes", each one row with its title that
// opens in place to its steps and commands (`OtherFixFolds`); then "Flare
// never runs a command." while a command shows. The pane has no "Copy
// prompt" here: the action bar has the one of the pane (B5, R802, which
// changes R666).

/// FixSection is the fix of one update, or nothing when it has none.
struct FixSection: View {
    let fix: PaneFix
    /// Which rows of "Other fixes" show open, the view state of the pane of
    /// the selected update (`UpdateContent`).
    @Binding var folds: OtherFixFolds
    /// Makes the row of the pane the person's choice before a row opens or
    /// closes (`PanePress`, R810).
    @Environment(\.panePress) private var press

    var body: some View {
        if !fix.isEmpty {
            let open = folds.open(fix)
            VStack(alignment: .leading, spacing: 8) {
                VStack(alignment: .leading, spacing: 18) {
                    if !fix.main.isEmpty {
                        VStack(alignment: .leading, spacing: 0) {
                            SectionHeading(words: "How to fix")
                            FixBlock(block: fix.main)
                        }
                    }
                    if !fix.others.isEmpty {
                        VStack(alignment: .leading, spacing: 0) {
                            SectionHeading(words: "Other fixes")
                            VStack(alignment: .leading, spacing: 8) {
                                ForEach(Array(fix.others.enumerated()), id: \.offset) { index, block in
                                    OtherFixRow(block: block, isOpen: open.contains(index)) {
                                        press { folds.toggle(index, in: fix) }
                                    }
                                }
                            }
                        }
                    }
                }
                if fix.neverRuns(open: open) {
                    // The prototype's `.quiet` is `t4`, which is for marks
                    // only in the panel (ThemeTests), so the sentence takes
                    // `t3`.
                    Text("Flare never runs a command.")
                        .font(Theme.font(.caption))
                        .foregroundStyle(Theme.t3)
                        .lineBox(.caption)
                }
            }
        }
    }
}

/// OtherFixRow is one other fix: a row in the box of the folders of the plan
/// (`PaneFolderBox`, the prototype's `.fold`) with the title of the fix and
/// an arrow, the head of a row of the status view, which opens in place to
/// the steps and the commands of the fix (`FixBlock` with no title, because
/// the row says it). The whole head is one button, with the tooltip of the
/// rows of the status view (`StatusViewWords.rowHelp`), and it says
/// "collapsed" or "expanded" to VoiceOver. A fix with nothing under its title
/// is plain words (`PaneFixBlock.opens`). The arrow changes its glyph and
/// does not turn, as the rows of the plan, so nothing moves with Reduce
/// motion on.
private struct OtherFixRow: View {
    let block: PaneFixBlock
    let isOpen: Bool
    let toggle: () -> Void
    @State private var hovered = false

    var body: some View {
        PaneFolderBox {
            VStack(alignment: .leading, spacing: 0) {
                if block.opens {
                    Button(action: toggle) {
                        head
                            .background(hovered ? Theme.hover : .clear)
                    }
                    .buttonStyle(.plain)
                    .onHover { hovered = $0 }
                    .help(StatusViewWords.rowHelp(isOpen: isOpen))
                    .accessibilityValue(isOpen ? "expanded" : "collapsed")
                    if isOpen {
                        FixBlock(block: block.untitled, place: .otherFix)
                            .padding(.horizontal, CommandBoxMeasure.foldInset)
                            .padding(.top, 4)
                            .padding(.bottom, CommandBoxMeasure.foldInset)
                    }
                } else {
                    head
                }
            }
        }
    }

    private var head: some View {
        HStack(alignment: .center, spacing: 10) {
            Text(block.title ?? "")
                .font(Theme.font(.body, .semibold))
                .foregroundStyle(Theme.t1)
                .lineBox(.body)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            if block.opens {
                Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(hovered ? Theme.t2 : Theme.t4)
                    .frame(width: 12)
                    .accessibilityHidden(true)
            }
        }
        .padding(.horizontal, CommandBoxMeasure.foldInset)
        .padding(.vertical, 6)
        .frame(minHeight: 40)
        .contentShape(Rectangle())
    }
}

/// FixBlock is one fix: its title when the pane title does not say it, its
/// numbered steps and its commands, in the order of the block (a Docker
/// entry gives its commands first, R562). The open entry of the Docker group
/// draws its fix with it too (`dockerEntryFix`).
struct FixBlock: View {
    let block: PaneFixBlock
    /// Where its command boxes sit (`.pane`, `.otherFix` for an open row of
    /// "Other fixes", or `.dockerEntry` for an open entry of the Docker
    /// group), for the line count of each box.
    var place = CommandBoxPlace.pane

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let title = block.title {
                Text(title)
                    .font(Theme.font(.body, .semibold))
                    .foregroundStyle(Theme.t1)
                    .lineBox(.body)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .padding(.bottom, -2)
            }
            if block.commandsFirst {
                commands
                steps
            } else {
                steps
                commands
            }
        }
    }

    @ViewBuilder private var steps: some View {
        if !block.steps.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array(block.steps.enumerated()), id: \.offset) { index, step in
                    HStack(alignment: .top, spacing: 10) {
                        Text("\(index + 1)")
                            .font(Theme.font(.tiny, .semibold))
                            .foregroundStyle(Theme.t2)
                            .frame(width: 20, height: 20)
                            .background(Circle().fill(Theme.soft))
                        Text(step)
                            .font(Theme.font(.body))
                            .foregroundStyle(Theme.t1)
                            .lineBox(19, size: .body)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                    }
                }
            }
        }
    }

    @ViewBuilder private var commands: some View {
        if !block.commands.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array(block.commands.enumerated()), id: \.offset) { _, line in
                    CommandBox(folder: line.folder, command: line.command, copy: line.copy, place: place)
                }
            }
        }
    }
}

/// SectionHeading is the small heading of a section of the pane (prototype
/// `.sec > h3`): 12 points, semibold, quiet, 8 points above its content.
struct SectionHeading: View {
    let words: String

    var body: some View {
        Text(words)
            .font(Theme.font(.label, .semibold))
            .foregroundStyle(Theme.t3)
            .lineBox(.label)
            .padding(.bottom, 8)
    }
}
