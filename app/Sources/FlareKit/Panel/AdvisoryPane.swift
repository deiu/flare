import SwiftUI

// The neutral detail pane for an advisory item: installed details, then each
// flaw of the item with the engine's plain explanation (unverified or no
// upgrade target) and a safe external link to its advisory. Also provides the
// link shown on mixed update panes.

/// AdvisoryPane draws the neutral detail view of one `Advisory` item.
struct AdvisoryPane: View {
    let advisory: Advisory

    var body: some View {
        let title = advisoryTitle(advisory)
        let subtitle = advisorySubtitle(advisory)
        let facts = advisoryFacts(advisory)

        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                header(title: title, subtitle: subtitle)
                advisorySection(facts: facts)
            }
            .padding(.top, 22 - ScrollFade.topHeight)
            .padding(.horizontal, 24)
            .padding(.bottom, 24 - ScrollFade.bottomHeight)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollEdgeFade()
        .id(advisory.key)
    }

    private func header(title: String, subtitle: String?) -> some View {
        HStack(alignment: .center, spacing: 14) {
            GlyphTile(kind: advisoryTileKind(for: advisory.area), name: title, size: 44)
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(Theme.font(.title, .semibold))
                    .tracking(-0.3)
                    .foregroundStyle(Theme.t1)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .accessibilityAddTraits(.isHeader)
                if let subtitle {
                    Text(subtitle)
                        .font(Theme.font(.small))
                        .foregroundStyle(Theme.t3)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .textSelection(.enabled)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func advisorySection(facts: [AdvisoryFact]) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            SectionHeading(words: AdvisoryCopy.advisoryHeading(count: advisory.flaws.count))
            ForEach(advisory.flaws) { item in
                AdvisoryFlawBlock(item: item)
            }
            if !facts.isEmpty {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(facts) { fact in
                        AdvisoryFactRow(fact: fact)
                    }
                }
                .overlay(alignment: .bottom) {
                    Rectangle().fill(Theme.line).frame(height: 1)
                }
                .padding(.top, 4)
            }
        }
    }
}

/// AdvisoryFlawBlock draws one flaw of an advisory item: the engine's reason
/// that there is no update, the flaw and its ID, and its advisory link.
private struct AdvisoryFlawBlock: View {
    let item: AdvisoryFlaw

    var body: some View {
        let link = advisoryURL(item)
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "info.circle")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(Theme.t2)
                    .accessibilityHidden(true)
                Text(AdvisoryCopy.reasonTitle(confirmed: item.confirmed))
                    .font(Theme.font(.body, .semibold))
                    .foregroundStyle(Theme.t1)
            }
            if !item.reason.isEmpty {
                Text(item.reason)
                    .font(Theme.font(.small))
                    .foregroundStyle(Theme.t2)
                    .lineBox(.small)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            if !item.flaw.title.isEmpty {
                Text(item.flaw.title)
                    .font(Theme.font(.body, .semibold))
                    .foregroundStyle(Theme.t1)
                    .lineBox(.body)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .padding(.top, 4)
            }
            if !item.flaw.id.isEmpty {
                Text(item.flaw.id)
                    .font(Theme.mono(.caption))
                    .foregroundStyle(Theme.t3)
                    .textSelection(.enabled)
                    .contextMenu {
                        Button("Copy ID") { Opener.copy(item.flaw.id) }
                    }
            }
            if let link {
                AdvisoryExternalLink(title: AdvisoryCopy.readAdvisory, url: link)
                    .padding(.top, 2)
            }
        }
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1)
        }
    }
}

/// AdvisoryFactRow draws one installed-detail row separated by a top hairline.
private struct AdvisoryFactRow: View {
    let fact: AdvisoryFact

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 16) {
            Text(fact.label)
                .font(Theme.font(.small))
                .foregroundStyle(Theme.t3)
                .fixedSize()
            Spacer(minLength: 12)
            Text(fact.value)
                .font(Theme.font(.small))
                .foregroundStyle(Theme.t1)
                .multilineTextAlignment(.trailing)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
        }
        .padding(.vertical, 9)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1)
        }
        .accessibilityElement(children: .combine)
    }
}

/// AdvisoryExternalLink opens a validated http(s) advisory URL through
/// SwiftUI's `openURL` environment opener.
private struct AdvisoryExternalLink: View {
    let title: String
    let url: URL
    @Environment(\.openURL) private var openURL
    @State private var hovered = false

    var body: some View {
        Button {
            openURL(url)
        } label: {
            HStack(spacing: 5) {
                Text(title)
                    .underline(hovered)
                Image(systemName: "arrow.up.right")
                    .font(.system(size: 11, weight: .semibold))
                    .accessibilityHidden(true)
            }
            .font(Theme.font(.body, .medium))
            .foregroundStyle(Theme.accent)
            .padding(.vertical, 2)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help(url.absoluteString)
        .accessibilityRemoveTraits(.isButton)
        .accessibilityAddTraits(.isLink)
    }
}

/// ThingAdvisoryLinkRow is the quiet link on a mixed update pane (or mixed
/// Docker entry) that jumps directly to that item's advisories.
struct ThingAdvisoryLinkRow: View {
    let link: ThingAdvisoryLink
    let open: (Advisory.ID) -> Void
    @State private var hovered = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Rectangle().fill(Theme.line).frame(height: 1)
                .padding(.bottom, 8)
            Button {
                open(link.firstKey)
            } label: {
                HStack(spacing: 8) {
                    Image(systemName: "info.circle")
                        .font(.system(size: 12))
                        .accessibilityHidden(true)
                    Text(link.words)
                    Spacer(minLength: 0)
                    Image(systemName: "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(Theme.t4)
                        .accessibilityHidden(true)
                }
                .font(Theme.font(.label))
                .foregroundStyle(hovered ? Theme.t1 : Theme.t3)
                .padding(.horizontal, 8)
                .frame(height: 32)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovered ? Theme.hover : .clear))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .padding(.horizontal, -8)
            .onHover { hovered = $0 }
            .help("Show advisories with nothing to update yet")
            .accessibilityLabel(link.words)
        }
        .padding(.top, 4)
    }
}
