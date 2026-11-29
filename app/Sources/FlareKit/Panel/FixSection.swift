import SwiftUI

// "How to fix" in the pane (prototype `.sec` with `.steps` and `.cmd`): the
// fix of `paneFix`, which is the main action with all its steps, as the
// detail view shows them (the pane is the detail view of the panel, and
// `visibleSteps` was the filter of the old card only), and its commands in
// the command box; then "Other fixes", each with its own title, steps and
// commands; then "Flare never runs a command." under the commands. The pane
// has no "Copy prompt" here: the action bar has the one of the pane (B5,
// R802, which changes R666).

/// FixSection is the fix of one update, or nothing when it has none.
struct FixSection: View {
    let fix: PaneFix

    var body: some View {
        if !fix.isEmpty {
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
                            VStack(alignment: .leading, spacing: 14) {
                                ForEach(Array(fix.others.enumerated()), id: \.offset) { _, block in
                                    FixBlock(block: block)
                                }
                            }
                        }
                    }
                }
                if fix.neverRuns {
                    // The prototype's `.quiet` is `t4`, which is for marks
                    // only in the panel (ThemeTests), so the sentence takes
                    // `t3`.
                    Text("Flare never runs a command.")
                        .font(PanelTheme.font(.caption))
                        .foregroundStyle(PanelTheme.t3)
                        .lineBox(.caption)
                }
            }
        }
    }
}

/// FixBlock is one fix: its title when the pane title does not say it, its
/// numbered steps and its commands, in the order of the block (a Docker
/// entry gives its commands first, R562). The open entry of the Docker group
/// draws its fix with it too (`dockerEntryFix`).
struct FixBlock: View {
    let block: PaneFixBlock
    /// The most characters that one line of its command boxes holds at their
    /// width (`paneCommandLineChars`, `dockerCommandLineChars`).
    var lineChars = paneCommandLineChars

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let title = block.title {
                Text(title)
                    .font(PanelTheme.font(.body, .semibold))
                    .foregroundStyle(PanelTheme.t1)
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
                            .font(PanelTheme.font(.tiny, .semibold))
                            .foregroundStyle(PanelTheme.t2)
                            .frame(width: 20, height: 20)
                            .background(Circle().fill(PanelTheme.soft))
                        Text(step)
                            .font(PanelTheme.font(.body))
                            .foregroundStyle(PanelTheme.t1)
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
                    CommandBox(folder: line.folder, command: line.command, copy: line.copy, lineChars: lineChars)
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
            .font(PanelTheme.font(.label, .semibold))
            .foregroundStyle(PanelTheme.t3)
            .lineBox(.label)
            .padding(.bottom, 8)
    }
}
