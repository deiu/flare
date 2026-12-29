import SwiftUI

// The flow-first detail pane for a selected Guard item: an Origin -> Target
// flow card with verdict pill, followed by a chronological trace/details list,
// optional code snippet, plain summary, and a bottom action bar with Copy
// prompt. Kept visually distinct from CVE upgrade panes.

/// GuardPane draws the detail view of one selected `GuardItem`.
struct GuardPane: View {
    let item: GuardItem
    let now: Date
    private var copied = CopiedFlag(for: .seconds(2))

    var body: some View {
        let tone = guardTone(of: item)
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    flowCard(tone: tone)
                    if !item.summary.isEmpty {
                        Text(item.summary)
                            .font(Theme.font(.small))
                            .foregroundStyle(Theme.t2)
                            .lineBox(.small)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                    }
                    if !item.details.isEmpty {
                        traceSection
                    }
                    if !item.snippet.isEmpty {
                        snippetSection
                    }
                }
                .padding(.top, 20 - ScrollFade.topHeight)
                .padding(.horizontal, 22)
                .padding(.bottom, 22 - ScrollFade.bottomHeight)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollEdgeFade()
            .id(item.id)

            actionBar
        }
    }

    private func flowCard(tone: GuardTone) -> some View {
        let ends = guardFlowEndpoints(for: item)
        let whenText = guardRowTime(for: item, now: now)
        return VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .center, spacing: 8) {
                verdictPill(tone: tone)
                Spacer(minLength: 8)
                if !whenText.isEmpty {
                    Text(item.kind == "exposure" ? "Checked on last scan" : whenText)
                        .font(Theme.font(.caption))
                        .foregroundStyle(Theme.t3)
                }
            }

            HStack(alignment: .center, spacing: 10) {
                endpointBox(role: guardOriginRole(for: item), title: ends.left, sub: ends.leftSub)
                flowArrow(tone: tone)
                endpointBox(role: guardTargetRole(for: item), title: ends.right, sub: ends.rightSub)
            }
            .fixedSize(horizontal: false, vertical: true)
        }
        .padding(14)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(Theme.well)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(cardBorder(tone), lineWidth: 1)
        )
    }

    private func verdictPill(tone: GuardTone) -> some View {
        Text(guardVerdictPill(for: item))
            .font(Theme.font(.tiny, .semibold))
            .foregroundStyle(toneForeground(tone))
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(
                RoundedRectangle(cornerRadius: 6, style: .continuous)
                    .fill(toneFill(tone))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 6, style: .continuous)
                    .strokeBorder(toneBorder(tone), lineWidth: 1)
            )
    }

    private func endpointBox(role: String, title: String, sub: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(role)
                .font(Theme.font(.tiny, .semibold))
                .foregroundStyle(Theme.t3)
            Text(title)
                .font(Theme.mono(.caption))
                .fontWeight(.semibold)
                .foregroundStyle(Theme.t1)
                .lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
            if !sub.isEmpty {
                Text(sub)
                    .font(Theme.font(.tiny))
                    .foregroundStyle(Theme.t3)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .textSelection(.enabled)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 9)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(Theme.ink2)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(Theme.line, lineWidth: 1)
        )
    }

    private func flowArrow(tone: GuardTone) -> some View {
        let color = toneForeground(tone)
        return VStack(spacing: 3) {
            if !item.flowLabel.isEmpty {
                Text(item.flowLabel)
                    .font(Theme.font(.tiny, .semibold))
                    .foregroundStyle(color)
                    .lineLimit(1)
            }
            HStack(spacing: 3) {
                Rectangle()
                    .fill(color)
                    .frame(width: 20, height: 1.5)
                Image(systemName: tone == .blocked ? "xmark" : "chevron.right")
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(color)
            }
            .accessibilityHidden(true)
            if !item.flowMeta.isEmpty {
                Text(item.flowMeta)
                    .font(Theme.font(.tiny))
                    .monospacedDigit()
                    .foregroundStyle(Theme.t3)
                    .lineLimit(1)
            }
        }
        .fixedSize()
    }

    private var traceSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            SectionHeading(words: item.kind == "event" ? "Event trace" : "Details")
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(item.details.enumerated()), id: \.offset) { index, detail in
                    HStack(alignment: .top, spacing: 10) {
                        VStack(spacing: 0) {
                            Circle()
                                .fill(detailDotColor(detail.tone))
                                .frame(width: 7, height: 7)
                                .padding(.top, 5)
                            if index < item.details.count - 1 {
                                Rectangle()
                                    .fill(Theme.line2)
                                    .frame(width: 1.5)
                                    .frame(maxHeight: .infinity)
                                    .padding(.top, 3)
                            }
                        }
                        .frame(width: 10)
                        .accessibilityHidden(true)

                        VStack(alignment: .leading, spacing: 2) {
                            Text(detail.label)
                                .font(Theme.font(.small, .medium))
                                .foregroundStyle(Theme.t1)
                            Text(detail.value)
                                .font(Theme.mono(.caption))
                                .foregroundStyle(Theme.t2)
                                .fixedSize(horizontal: false, vertical: true)
                                .textSelection(.enabled)
                        }
                        .padding(.bottom, index < item.details.count - 1 ? 10 : 0)
                    }
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }

    private var snippetSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            SectionHeading(words: "Matched line")
            Text(item.snippet)
                .font(Theme.mono(.caption))
                .foregroundStyle(Theme.t1)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
                .padding(.horizontal, 11)
                .padding(.vertical, 9)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.well)
                )
                .overlay(
                    RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.line, lineWidth: 1)
                )
        }
    }

    private var actionBar: some View {
        HStack(spacing: 8) {
            Spacer(minLength: 0)
            Button {
                Opener.copy(guardPrompt(for: item))
                copied.show()
            } label: {
                CopyLabel(words: GuardCopy.copyPrompt, symbol: "sparkles", isOn: copied.isOn)
                    .font(Theme.font(.small, .semibold))
                    .foregroundStyle(Theme.onAccent)
                    .padding(.horizontal, 13)
                    .frame(height: 30)
                    .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.accent))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help("Copy details for your agent")
        }
        .padding(.horizontal, 14)
        .frame(height: ActionBar.height)
        .background(Theme.actionBarFill)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1)
        }
    }

    private func toneForeground(_ tone: GuardTone) -> Color {
        switch tone {
        case .blocked: Theme.attack
        case .observed: Theme.aging
        case .allowed: Theme.ok
        case .passive: Theme.t2
        }
    }

    private func toneFill(_ tone: GuardTone) -> Color {
        switch tone {
        case .blocked: Theme.attackTint
        case .observed: Theme.agingTint
        case .allowed: Theme.okTint
        case .passive: Theme.soft
        }
    }

    private func toneBorder(_ tone: GuardTone) -> Color {
        switch tone {
        case .blocked: Theme.attackLine
        case .observed: Theme.agingLine
        case .allowed: Theme.okLine
        case .passive: Theme.line
        }
    }

    private func cardBorder(_ tone: GuardTone) -> Color {
        switch tone {
        case .blocked: Theme.attackLine
        case .observed: Theme.agingLine
        case .allowed: Theme.okLine
        case .passive: Theme.line2
        }
    }

    private func detailDotColor(_ tone: String) -> Color {
        switch tone {
        case "stop": Theme.attack
        case "warn": Theme.aging
        default: Theme.t4
        }
    }
}

/// GuardEmptyPane is shown in the right pane when the person opens Guard and
/// no network event or passive leak-surface issue is flagged.
struct GuardEmptyPane: View {
    var body: some View {
        VStack(spacing: 12) {
            Image(systemName: "checkmark.shield")
                .font(.system(size: 28, weight: .regular))
                .foregroundStyle(Theme.ok)
                .accessibilityHidden(true)
            Text(GuardCopy.emptyTitle)
                .font(Theme.font(.heading, .semibold))
                .foregroundStyle(Theme.t1)
            Text(GuardCopy.emptyBody)
                .font(Theme.font(.small))
                .foregroundStyle(Theme.t2)
                .multilineTextAlignment(.center)
                .lineBox(.small)
                .frame(maxWidth: 320)
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}
