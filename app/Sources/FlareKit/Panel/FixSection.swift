import SwiftUI

// "How to fix" in the pane (prototype `.sec` with `.steps`): the steps of the
// action as a numbered list, all of them, as the detail view shows them: the
// pane is the detail view of the panel, and `visibleSteps` was the filter of
// the old card only. Task 3 adds the commands and "Other fixes".

/// FixSection is "How to fix" of one update, or nothing when it has no step.
struct FixSection: View {
    let thing: Thing

    var body: some View {
        let steps = thing.action.steps
        if !steps.isEmpty {
            VStack(alignment: .leading, spacing: 0) {
                SectionHeading(words: "How to fix")
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(Array(steps.enumerated()), id: \.offset) { index, step in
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
