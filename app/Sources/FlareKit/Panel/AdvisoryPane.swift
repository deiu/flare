import SwiftUI

// The neutral detail pane for an advisory Flare cannot verify yet: installed
// details, the engine's plain explanation and a safe external link to the
// advisory when present. Also provides the link shown on mixed update panes.

/// AdvisoryPane draws the neutral detail view of one `Advisory`.
struct AdvisoryPane: View {
    let advisory: Advisory

    var body: some View {
        let title = advisoryTitle(advisory)
        let subtitle = advisorySubtitle(advisory)
        let facts = advisoryFacts(advisory)
        let link = advisoryURL(advisory)

        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                header(title: title, subtitle: subtitle)
                reasonBox
                advisorySection(facts: facts, link: link)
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

    private var reasonBox: some View {
        let shape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        return VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "info.circle")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(Theme.t2)
                    .accessibilityHidden(true)
                Text(AdvisoryCopy.reasonTitle)
                    .font(Theme.font(.body, .semibold))
                    .foregroundStyle(Theme.t1)
            }
            if !advisory.reason.isEmpty {
                Text(advisory.reason)
                    .font(Theme.font(.small))
                    .foregroundStyle(Theme.t2)
                    .lineBox(.small)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
        }
        .padding(.vertical, 12)
        .padding(.horizontal, 14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(shape.fill(Theme.calmTint))
        .overlay(shape.strokeBorder(Theme.line, lineWidth: 1))
    }

    private func advisorySection(facts: [AdvisoryFact], link: URL?) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            SectionHeading(words: AdvisoryCopy.advisoryHeading)
            if !advisory.flaw.title.isEmpty {
                Text(advisory.flaw.title)
                    .font(Theme.font(.body, .semibold))
                    .foregroundStyle(Theme.t1)
                    .lineBox(.body)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            if !advisory.flaw.id.isEmpty {
                Text(advisory.flaw.id)
                    .font(Theme.mono(.caption))
                    .foregroundStyle(Theme.t3)
                    .textSelection(.enabled)
                    .contextMenu {
                        Button("Copy ID") { Opener.copy(advisory.flaw.id) }
                    }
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
            if let link {
                AdvisoryExternalLink(title: AdvisoryCopy.readAdvisory, url: link)
                    .padding(.top, 2)
            }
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
            .help("Show advisories Flare cannot verify yet")
            .accessibilityLabel(link.words)
        }
        .padding(.top, 4)
    }
}
