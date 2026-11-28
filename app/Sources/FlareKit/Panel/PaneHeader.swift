import SwiftUI

// The header of the pane (prototype `.p-head`): the 44 point tile, the
// eyebrow, the title and the subtitle. The words are today's (M10): the
// title is `rowTitle`, the subtitle `detailSubtitle`, and the eyebrow comes
// from `paneEyebrow` ("Do this first" only on the first Urgent row, O2).

/// PaneHeader is the top of the pane of one update.
struct PaneHeader: View {
    let thing: Thing
    /// The label over the title (`paneEyebrow`), or nil for none.
    let eyebrow: String?

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            ThingIcon(thing: thing, size: 44)
            VStack(alignment: .leading, spacing: 0) {
                if let eyebrow {
                    Text(eyebrow)
                        .font(PanelTheme.font(.caption, .semibold))
                        .foregroundStyle(PanelTheme.accent)
                        .lineBox(.caption)
                        .padding(.bottom, 2)
                }
                Text(title)
                    .font(PanelTheme.font(.title, .semibold))
                    .tracking(-0.2)
                    .foregroundStyle(PanelTheme.t1)
                    .lineBox(22, size: .title)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                if let subtitle = detailSubtitle(thing) {
                    Text(subtitle)
                        .font(PanelTheme.font(.small))
                        .foregroundStyle(PanelTheme.t3)
                        .lineBox(.small)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.top, 3)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    /// The title of the pane: the words of `rowTitle`, with the name in
    /// front when the title does not hold it.
    private var title: String {
        let words = rowTitle(thing)
        return [words.lead, words.title].compactMap { $0 }.joined(separator: " ")
    }
}
