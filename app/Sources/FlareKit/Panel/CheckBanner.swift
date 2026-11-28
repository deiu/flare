import SwiftUI

// The result blocks at the top of the pane (prototype `.banner`; Part B rows
// 18 to 22): the result of "Check again" and the gone result of an update
// that a scan no longer lists. `paneResult` and `paneGone` give the words;
// these views only draw them. A result with flaws that stay open is the box
// of `PaneUpdatedBox`, red when every flaw is sure and calm with quieter
// words when one is not (doubt-means-not-sure). Every other result is a
// banner: green for "Fixed", the calm look for the rest, because "no longer
// on the list", "could not check", "ignored" and "no proof" are no fix and no
// threat. The prototype's own banner words and its "Updated, but not all
// fixed" in the aging tone have no rule of today, so the words are those of
// `CheckWords`.

/// CheckBanner draws one result block of the pane.
struct CheckBanner: View {
    let result: PaneResult

    var body: some View {
        switch result {
        case .box(let box):
            PaneUpdatedBox(box: box)
        case .line(let line):
            ResultLineBanner(line: line)
        }
    }
}

/// ResultLineBanner is a banner with a glyph, a headline in its tone and the
/// quiet lines under it.
private struct ResultLineBanner: View {
    let line: PaneResultLine

    var body: some View {
        let fixed = line.kind == .fixed
        let shape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: symbol)
                .font(.system(size: 16, weight: .regular))
                .foregroundStyle(fixed ? PanelTheme.ok : PanelTheme.t2)
                .frame(width: 18)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                Text(line.headline)
                    .font(PanelTheme.font(.body, .semibold))
                    .foregroundStyle(fixed ? PanelTheme.ok : PanelTheme.t1)
                    .lineBox(.body)
                    .fixedSize(horizontal: false, vertical: true)
                ForEach(line.lines, id: \.self) { words in
                    Text(words)
                        .font(PanelTheme.font(.label))
                        .foregroundStyle(PanelTheme.t2)
                        .lineBox(.label)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, 10)
        .padding(.leading, 14)
        .padding(.trailing, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(shape.fill(fixed ? PanelTheme.okTint : PanelTheme.calmTint))
        .overlay(shape.strokeBorder(fixed ? PanelTheme.okLine : PanelTheme.line, lineWidth: 1))
        .accessibilityElement(children: .combine)
    }

    /// The glyph of each kind: the prototype's circle-check for a fix, and
    /// the glyphs of the old views for the others (the gone view's
    /// question mark and eye, a warning for a check that could not run).
    private var symbol: String {
        switch line.kind {
        case .fixed: "checkmark.circle"
        case .leftList, .noProof: "questionmark.circle"
        case .couldNotCheck: "exclamationmark.circle"
        case .ignored: "eye.slash"
        }
    }
}
