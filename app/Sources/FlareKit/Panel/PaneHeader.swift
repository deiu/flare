import SwiftUI

// The header of the pane (prototype `.p-head`): the 44 point tile, the
// eyebrow, the title, the description line, the subtitle and the links. The
// words are today's (M10): the title is `rowTitle`, the subtitle
// `detailSubtitle`, the description `Thing.about` (Part B row 31), and the
// eyebrow comes from `paneEyebrow` ("Do this first" only on the first Urgent
// row, O2). The links come from `paneLinks` and open only web pages, in the
// default browser.

/// PaneHeader is the top of the pane of one update.
struct PaneHeader: View {
    let thing: Thing
    /// The label over the title (`paneEyebrow`), or nil for none.
    let eyebrow: String?

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            PaneTile(thing: thing)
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
                if let about = thing.about {
                    Text(about)
                        .font(PanelTheme.font(.small))
                        .foregroundStyle(PanelTheme.t2)
                        .lineBox(.small)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .padding(.top, 3)
                }
                subtitleLine
                    .padding(.top, 3)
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

    /// The subtitle with the links at its end, as the prototype's `.p-sub`;
    /// a subtitle too long for one line with the links (a deep path) puts
    /// the links on a line of their own, so neither is cut.
    @ViewBuilder private var subtitleLine: some View {
        let subtitle = detailSubtitle(thing)
        let links = paneLinks(thing)
        if !links.isEmpty {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    if let subtitle { subtitleText(subtitle).fixedSize() }
                    linkRow(links)
                }
                VStack(alignment: .leading, spacing: 3) {
                    if let subtitle { subtitleText(subtitle).fixedSize(horizontal: false, vertical: true) }
                    linkRow(links)
                }
            }
        } else if let subtitle {
            subtitleText(subtitle)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func subtitleText(_ words: String) -> some View {
        Text(words)
            .font(PanelTheme.font(.small))
            .foregroundStyle(PanelTheme.t3)
            .lineBox(.small)
            .textSelection(.enabled)
    }

    private func linkRow(_ links: [PaneLink]) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            ForEach(links, id: \.words) { PaneLinkButton(link: $0) }
        }
        .fixedSize()
    }
}

/// PaneTile is the 44 point tile of the header: the app's own icon, else the
/// glyph tile. A thing in doubt (`panelInDoubt`) gets a dashed outline, the
/// sign that reads without color that today's tiles have (Part B row 14,
/// doubt-means-not-sure).
private struct PaneTile: View {
    let thing: Thing

    var body: some View {
        ThingIcon(thing: thing, size: 44)
            .overlay {
                if panelInDoubt(thing) {
                    RoundedRectangle(cornerRadius: 13, style: .continuous)
                        .strokeBorder(PanelTheme.t3, style: StrokeStyle(lineWidth: 1.5, dash: [3, 2.5]))
                        .padding(-2)
                        .accessibilityHidden(true)
                }
            }
            .accessibilityHidden(true)
    }
}

/// PaneLinkButton is a link of the header (prototype `.p-sub a`): accent
/// words that are underlined while the pointer is over them. It opens the
/// web page in the default browser, and its tooltip shows the address.
private struct PaneLinkButton: View {
    let link: PaneLink
    @State private var hovered = false

    var body: some View {
        Link(destination: link.url) {
            Text(link.words)
                .font(PanelTheme.font(.small, .medium))
                .foregroundStyle(PanelTheme.accent)
                .underline(hovered)
                .lineBox(.small)
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help(link.url.absoluteString)
    }
}
