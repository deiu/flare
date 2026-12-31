import FlareNetwork
import SwiftUI

// The flow-first detail pane for a selected Network item: an exposure or
// Origin -> Target flow card with verdict pill, optional matched line,
// chronological trace/details list and fix steps. Only a live connection
// offers a decision. The agent and Ignore actions belong to scans.

/// NetworkPane draws the detail view of one selected `NetworkItem`.
struct NetworkPane: View {
    let group: NetworkItem
    @State private var selectedDestination: NetworkItem.ID?
    private var item: NetworkItem {
        group.destinations.first { $0.id == selectedDestination } ?? group.destinations.first ?? group
    }
    let now: Date
    let networkIgnore: NetworkIgnoreController?
    let agents: [AgentApp]
    let pickAgent: (AgentApp) -> Void
    let review: (NetworkItem) -> Void
    let showRules: () -> Void
    let protectionState: ProtectionState
    let rules: [DestinationRule]
    let decide: (DestinationRule) -> Void
    private var copied = CopiedFlag(for: .seconds(2))

    init(
        item: NetworkItem, now: Date, networkIgnore: NetworkIgnoreController? = nil,
        agents: [AgentApp] = [], pickAgent: @escaping (AgentApp) -> Void = { _ in },
        review: @escaping (NetworkItem) -> Void, showRules: @escaping () -> Void,
        protectionState: ProtectionState = .unavailable, rules: [DestinationRule] = [],
        decide: @escaping (DestinationRule) -> Void = { _ in }
    ) {
        self.group = item
        _selectedDestination = State(initialValue: item.destinations.first?.id)
        self.now = now
        self.networkIgnore = networkIgnore
        self.agents = agents
        self.pickAgent = pickAgent
        self.review = review
        self.showRules = showRules
        self.protectionState = protectionState
        self.rules = rules
        self.decide = decide
    }

    var body: some View {
        let tone = networkTone(of: item)
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    flowCard(tone: tone)
                    if group.destinations.count <= 1 && !item.summary.isEmpty {
                        Text(item.summary)
                            .font(Theme.font(.small))
                            .foregroundStyle(Theme.t2)
                            .lineBox(.small)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                    }
                    if !item.snippet.isEmpty {
                        snippetSection
                    }
                    if !item.details.isEmpty {
                        traceSection
                    }
                    if !item.steps.isEmpty {
                        stepsSection
                    }
                }
                .padding(.top, 20 - ScrollFade.topHeight)
                .padding(.horizontal, 22)
                .padding(.bottom, 22 - ScrollFade.bottomHeight)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollEdgeFade()
            .id(group.id)
            .onChange(of: item.id) { selectedDestination = item.id }

            NetworkSmallNoteSlot(networkIgnore: networkIgnore)
            if !item.occurrences.isEmpty {
                LiveConnectionActions(
                    item: item, state: protectionState, rules: rules, decide: decide,
                    review: review, showRules: showRules)
                    .id(item.id)
            } else {
                actionBar
            }
        }
    }

    private func flowCard(tone: NetworkTone) -> some View {
        let whenText = networkRowTime(for: group, now: now)
        return VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .center, spacing: 8) {
                verdictPill(tone: tone)
                Spacer(minLength: 8)
                if !whenText.isEmpty {
                    Text(item.kind == "exposure" ? "Checked on last scan" : "Last seen \(whenText)")
                        .font(Theme.font(.caption))
                        .foregroundStyle(Theme.t3)
                        .help(group.lastSeen)
                }
            }

            if item.kind == "exposure" {
                exposureBody
            } else if group.destinations.count > 1 {
                destinationList
            } else {
                eventFlowBody(tone: tone)
            }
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

    private var destinationList: some View {
        let activeID = item.id
        return VStack(alignment: .leading, spacing: 6) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(group.origin)
                        .font(Theme.mono(.body))
                        .fontWeight(.semibold)
                        .foregroundStyle(Theme.t1)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .textSelection(.enabled)
                    Spacer(minLength: 4)
                    Text(group.flowLabel)
                        .font(Theme.font(.caption))
                        .foregroundStyle(Theme.t2)
                        .fixedSize()
                }
                if !group.originSub.isEmpty {
                    Text(group.originSub)
                        .font(Theme.mono(.tiny))
                        .foregroundStyle(Theme.t3)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                }
            }
            .padding(.bottom, 4)
            ForEach(group.destinations) { destination in
                let selected = activeID == destination.id
                Button {
                    selectedDestination = destination.id
                } label: {
                    VStack(alignment: .leading, spacing: 5) {
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Image(systemName: selected ? "checkmark.circle.fill" : "circle")
                                .foregroundStyle(selected ? Theme.accent : Theme.t3)
                                .accessibilityHidden(true)
                            Text(destination.target).font(Theme.mono(.caption))
                                .foregroundStyle(Theme.t1)
                                .fixedSize(horizontal: false, vertical: true)
                            if destination.attemptCount > 1 {
                                Text("×\(destination.attemptCount)").fixedSize()
                            }
                            Spacer(minLength: 0)
                            Text(networkRowTime(for: destination, now: now)).fixedSize()
                        }
                        if selected {
                            Text(destination.targetSub).padding(.leading, 20)
                        }
                    }
                    .font(Theme.font(.tiny, .medium))
                    .monospacedDigit()
                    .foregroundStyle(Theme.t2)
                    .multilineTextAlignment(.leading)
                    .padding(10)
                    .background(selected ? Theme.accentTint : Theme.ink2, in: RoundedRectangle(cornerRadius: 8))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("\(destination.flowLabel) · \(destination.lastSeen)")
                .accessibilityLabel("\(destination.target), \(destination.flowLabel), \(destination.lastSeen)")
                .accessibilityAddTraits(selected ? .isSelected : [])
                if selected && !destination.summary.isEmpty {
                    Text(destination.summary)
                        .font(Theme.font(.small))
                        .foregroundStyle(Theme.t2)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 4)
                }
            }
        }
    }

    private var exposureSymbol: String {
        switch item.area {
        case "docker": "shippingbox"
        case "mac": "network"
        default: "doc.text"
        }
    }

    /// exposureBody draws a passive leak-surface card with the subject on top
    /// and the exposed paths or signals below, without an arrow that would
    /// imply active data transfer.
    private var exposureBody: some View {
        let subject = networkSubject(for: item)
        let label = networkExposureLabel(for: item)
        let tag = networkExposureTag(for: item)
        return VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .center, spacing: 10) {
                Image(systemName: exposureSymbol)
                    .font(.system(size: 14, weight: .medium))
                    .foregroundStyle(Theme.t2)
                    .frame(width: 30, height: 30)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(Theme.ink2)
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .strokeBorder(Theme.line, lineWidth: 1)
                    )
                    .accessibilityHidden(true)

                VStack(alignment: .leading, spacing: 2) {
                    Text(subject.title)
                        .font(Theme.mono(.body))
                        .fontWeight(.semibold)
                        .foregroundStyle(Theme.t1)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .textSelection(.enabled)
                    if !subject.sub.isEmpty {
                        Text(subject.sub)
                            .font(Theme.font(.caption))
                            .foregroundStyle(Theme.t3)
                            .lineLimit(1)
                            .truncationMode(.tail)
                            .textSelection(.enabled)
                    }
                }
            }

            Rectangle()
                .fill(Theme.line)
                .frame(height: 1)

            HStack(alignment: .center, spacing: 10) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(label)
                        .font(Theme.font(.tiny, .semibold))
                        .foregroundStyle(Theme.t3)
                    Text(item.target)
                        .font(Theme.mono(.caption))
                        .fontWeight(.semibold)
                        .foregroundStyle(Theme.t1)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                }
                Spacer(minLength: 8)
                if !tag.isEmpty {
                    Text(tag)
                        .font(Theme.mono(.tiny))
                        .fontWeight(.medium)
                        .foregroundStyle(Theme.aging)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 3)
                        .background(
                            RoundedRectangle(cornerRadius: 5, style: .continuous)
                                .fill(Theme.agingTint)
                        )
                        .overlay(
                            RoundedRectangle(cornerRadius: 5, style: .continuous)
                                .strokeBorder(Theme.agingLine, lineWidth: 1)
                        )
                }
            }
        }
    }

    /// eventFlowBody stacks Origin and Target at full card width with a clean
    /// centered status divider so long paths and hostnames never wrap inside
    /// narrow side-by-side boxes.
    private func eventFlowBody(tone: NetworkTone) -> some View {
        let ends = networkFlowEndpoints(for: item)
        return VStack(alignment: .leading, spacing: 8) {
            endpointBox(role: networkOriginRole(for: item), title: ends.left, sub: ends.leftSub)
            flowDivider(tone: tone)
            endpointBox(role: networkTargetRole(for: item), title: ends.right, sub: ends.rightSub)
        }
    }

    private func verdictPill(tone: NetworkTone) -> some View {
        Text(networkVerdictPill(for: item))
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
                .lineLimit(item.occurrences.isEmpty ? 2 : nil)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
            if !sub.isEmpty {
                Text(sub)
                    .font(Theme.font(.tiny))
                    .foregroundStyle(Theme.t3)
                    .lineLimit(item.occurrences.isEmpty ? 1 : 2)
                    .truncationMode(.tail)
                    .fixedSize(horizontal: false, vertical: !item.occurrences.isEmpty)
                    .textSelection(.enabled)
            }
        }
        .padding(.horizontal, 11)
        .padding(.vertical, 9)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(Theme.ink2)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(Theme.line, lineWidth: 1)
        )
    }

    private func flowDivider(tone: NetworkTone) -> some View {
        let color = toneForeground(tone)
        let symbol = tone == .blocked ? "xmark.circle.fill" : "arrow.down.circle.fill"
        let parts = [item.flowLabel, item.flowMeta].filter { !$0.isEmpty }
        return HStack(spacing: 8) {
            Rectangle()
                .fill(Theme.line)
                .frame(height: 1)
            HStack(spacing: 5) {
                Image(systemName: symbol)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(color)
                if !parts.isEmpty {
                    Text(parts.joined(separator: " · "))
                        .font(Theme.font(.tiny, .semibold))
                        .monospacedDigit()
                        .foregroundStyle(color)
                        .lineLimit(1)
                }
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(
                Capsule()
                    .fill(toneFill(tone))
            )
            .overlay(
                Capsule()
                    .strokeBorder(toneBorder(tone), lineWidth: 1)
            )
            .fixedSize()
            Rectangle()
                .fill(Theme.line)
                .frame(height: 1)
        }
    }

    private var traceSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            SectionHeading(
                words: !item.occurrences.isEmpty
                    ? "Process details"
                    : item.kind == "event" ? "Why this was flagged" : "Details"
            )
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

    private var stepsSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            SectionHeading(words: NetworkCopy.howToFix)
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array(item.steps.enumerated()), id: \.offset) { index, step in
                    HStack(alignment: .top, spacing: 8) {
                        Text("\(index + 1).")
                            .font(Theme.font(.caption, .semibold))
                            .monospacedDigit()
                            .foregroundStyle(Theme.t3)
                            .frame(width: 16, alignment: .trailing)
                            .padding(.top, 1)
                        Text(step)
                            .font(Theme.font(.small))
                            .foregroundStyle(Theme.t1)
                            .lineBox(.small)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                    }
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
            if let networkIgnore {
                NetworkIgnoreButton {
                    networkIgnore.ignore(item)
                }
            }
            Spacer(minLength: 0)
            agentActions
        }
        .padding(.horizontal, 14)
        .frame(height: ActionBar.height)
        .background(Theme.actionBarFill)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1)
        }
    }

    @ViewBuilder private var agentActions: some View {
        if let leading = agents.first {
            let others = Array(agents.dropFirst())
            let title = "Open in \(leading.name)"
            HStack(spacing: 0) {
                PrimaryButton(
                    words: title, symbol: "sparkles", copied: copied.isOn, key: false, trailing: .split
                ) {
                    openInAgent(leading)
                }
                .help("Open this Network finding in \(leading.name)")
                .accessibilityLabel(copied.isOn ? CopyLabel.copied : title)
                Menu {
                    ForEach(others) { other in
                        Button("Open in \(other.name)") {
                            pickAgent(other)
                            openInAgent(other)
                        }
                    }
                    if !others.isEmpty { Divider() }
                    Button(NetworkCopy.copyPrompt) { copyPrompt() }
                } label: {
                    Image(systemName: "chevron.up")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(Theme.onAccent)
                        .frame(width: 26, height: 30)
                        .contentShape(Rectangle())
                }
                .menuStyle(.button)
                .buttonStyle(.plain)
                .menuIndicator(.hidden)
                .fixedSize()
                .background(
                    UnevenRoundedRectangle(
                        cornerRadii: RectangleCornerRadii(bottomTrailing: 8, topTrailing: 8), style: .continuous
                    )
                    .fill(Theme.accent)
                )
                .overlay(alignment: .leading) {
                    Rectangle().fill(Theme.onAccent.opacity(0.22)).frame(width: 1)
                }
                .help(others.isEmpty ? "Copy a prompt for your agent" : "Open in another agent, or copy the prompt")
                .accessibilityLabel(others.isEmpty ? "More: Copy prompt" : "More: other agents or copy prompt")
            }
        } else {
            PrimaryButton(words: NetworkCopy.copyPrompt, symbol: "sparkles", copied: copied.isOn) {
                copyPrompt()
            }
            .help("Copy details for your agent")
        }
    }

    private func openInAgent(_ agent: AgentApp) {
        let press = agentNetworkPress(for: item, agent: agent)
        Task {
            let didCopy = await Opener.performAgent(
                press, with: agent, on: WorkspacePlaces(), copy: Opener.copy)
            if didCopy { copied.show() }
        }
    }

    private func copyPrompt() {
        Opener.copy(networkPrompt(for: item))
        copied.show()
    }

    private func toneForeground(_ tone: NetworkTone) -> Color {
        switch tone {
        case .blocked: item.urgent ? Theme.attack : Theme.t1
        case .observed: Theme.t2
        case .allowed: Theme.ok
        case .passive: Theme.t2
        }
    }

    private func toneFill(_ tone: NetworkTone) -> Color {
        switch tone {
        case .blocked: item.urgent ? Theme.attackTint : Theme.soft
        case .observed: Theme.soft
        case .allowed: Theme.okTint
        case .passive: Theme.soft
        }
    }

    private func toneBorder(_ tone: NetworkTone) -> Color {
        switch tone {
        case .blocked: item.urgent ? Theme.attackLine : Theme.line2
        case .observed: Theme.line2
        case .allowed: Theme.okLine
        case .passive: Theme.line
        }
    }

    private func cardBorder(_ tone: NetworkTone) -> Color {
        switch tone {
        case .blocked: item.urgent ? Theme.attackLine : Theme.line2
        case .observed: Theme.line2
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

/// Keep the question with the selected route, not its changing attempt count.
/// Only an explicit confirmation changes future connections. Reviewing the
/// attempts and looking at local evidence are independent of that choice.
private struct LiveConnectionActions: View {
    let item: NetworkItem
    let state: ProtectionState
    let rules: [DestinationRule]
    let decide: (DestinationRule) -> Void
    let review: (NetworkItem) -> Void
    let showRules: () -> Void
    @State private var draft: DestinationRule?
    @State private var investigating = false
    @AccessibilityFocusState private var readingDetails: Bool

    var body: some View {
        let allow = DestinationRule(destination: item.target, action: .allow)
        let block = DestinationRule(destination: item.target, action: .block)
        let saved = rules.first { $0.destination == allow?.destination }
        let connected = state == .observing || state == .protecting
        let full = saved == nil && rules.count >= FilterPolicy.maxRules
        VStack(alignment: .leading, spacing: 10) {
            if let draft, connected, !full, draft != saved {
                confirmation(draft, replacing: saved)
            } else {
                if investigating { investigation(isAddress: allow?.isAddress == true) }
                if !connected {
                    Text(state.explanation)
                        .foregroundStyle(state.needsAttention ? Theme.aging : Theme.t2)
                } else if full {
                    Text("Remove an exception before adding another.")
                } else if allow == nil {
                    Text("Flare can’t save an exception for this destination.")
                }
                HStack(spacing: 8) {
                    if let saved {
                        Text(saved.action == .allow ? "Saved: Allow" : "Saved: Block (Protect only)")
                            .font(Theme.font(.caption, .medium))
                    }
                    if connected, !full, let allow, let block {
                        if saved != allow {
                            Button("Allow") { draft = allow }
                                .keyboardShortcut("a", modifiers: [.command, .shift])
                                .help("Review an exception to allow this destination (⇧⌘A)")
                        }
                        if saved != block {
                            Button("Block") { draft = block }
                                .keyboardShortcut("b", modifiers: [.command, .shift])
                                .help("Review a block for Protect mode (⇧⌘B)")
                        }
                    }
                    Spacer(minLength: 0)
                    Button(connected ? "Manage exceptions" : "Network settings", action: showRules)
                        .buttonStyle(.plain)
                        .foregroundStyle(Theme.accent)
                        .help("Open real-time network settings (⇧⌘N)")
                }
                .buttonStyle(PanelSmallButtonStyle())
                Rectangle().fill(Theme.line).frame(height: 1)
                HStack {
                    Button("Mark reviewed") { review(item) }
                        .buttonStyle(.plain)
                        .keyboardShortcut("i", modifiers: .command)
                        .help("Remove these attempts without changing any rule (⌘I)")
                    Spacer()
                    PrimaryButton(
                        words: investigating ? "Hide details" : "Investigate", symbol: "magnifyingglass"
                    ) { investigating.toggle() }
                    .keyboardShortcut(.return, modifiers: [])
                    .accessibilityValue(investigating ? "Expanded" : "Collapsed")
                    .help(investigating ? "Hide local details (↩)" : "Check local evidence without sharing it (↩)")
                }
            }
        }
        .font(Theme.font(.small))
        .foregroundStyle(Theme.t2)
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .background(Theme.actionBarFill)
        .overlay(alignment: .top) { Rectangle().fill(Theme.line).frame(height: 1) }
        .onChange(of: state) { draft = nil }
        .onChange(of: rules) { draft = nil }
        .onPanelLeave { draft = nil }
    }

    private func investigation(isAddress: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if let time = item.seenAt {
                Text("Last attempt: \(time.formatted(date: .abbreviated, time: .standard))")
                    .font(Theme.font(.small, .semibold))
                    .foregroundStyle(Theme.t1)
                    .monospacedDigit()
                    .textSelection(.enabled)
            }
            Text("\(item.origin) · \(item.targetSub) · \(item.flowLabel)")
                .font(Theme.mono(.caption))
                .lineLimit(2)
                .textSelection(.enabled)
            if !item.originSub.isEmpty {
                Text(item.originSub)
                    .font(Theme.mono(.tiny))
                    .foregroundStyle(Theme.t3)
                    .lineLimit(2)
                    .textSelection(.enabled)
            }
            Text(isAddress
                ? "Compare this time with your app logs. Check which service you expected to reach. Several sites can share an IP."
                : "Compare this time with your terminal history and build logs. Look for this hostname in scripts and dependency install hooks before you run them again.")
            Text("Flare can’t see message contents. This attempt doesn’t prove a data leak.")
        }
        .accessibilityElement(children: .combine)
        .accessibilityFocused($readingDetails)
        .onAppear { readingDetails = true }
    }

    @ViewBuilder private func confirmation(_ rule: DestinationRule, replacing saved: DestinationRule?) -> some View {
        let allowing = rule.action == .allow
        let title = allowing ? "Allow" : "Block"
        let action = !allowing && state == .observing ? "Save block for Protect" : "Confirm \(title)"
        VStack(alignment: .leading, spacing: 7) {
            Text(saved == nil ? "\(title) new connections to:" : "Replace \(allowing ? "Block" : "Allow") with \(title) for:")
                .font(Theme.font(.body, .semibold))
                .foregroundStyle(Theme.t1)
            Text(rule.destination)
                .font(Theme.mono(.small))
                .foregroundStyle(Theme.t1)
                .textSelection(.enabled)
            Text("Future connections from any app in your account, on any port.")
            Text(rule.isAddress
                ? "This affects every site sharing the IP."
                : "Only this exact hostname, when visible. Subdomains aren’t included.")
            if allowing {
                Text("Skips automatic alerts and blocks. An explicit block still wins.")
            } else if state == .observing {
                Text("Observe stays on. Blocking starts only in Protect.")
            } else {
                Text("Blocking may interrupt apps or builds.")
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityFocused($readingDetails)
        .onAppear { readingDetails = true }
        HStack {
            Button("Cancel") { draft = nil }
                .buttonStyle(.plain)
                .keyboardShortcut(".", modifiers: .command)
                .help("Discard this change (⌘.)")
            Spacer()
            PrimaryButton(words: action, symbol: "shield", key: false) {
                guard draft == rule else { return }
                draft = nil
                decide(rule)
            }
            .keyboardShortcut(.return, modifiers: .command)
            .help("\(action) for \(rule.destination) (⌘↩)")
        }
    }
}

/// NetworkIgnoreButton is the quiet secondary "Ignore" button at the left of
/// the Network action bar, matching the quiet tone of Ignore on CVE update panes.
private struct NetworkIgnoreButton: View {
    let action: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: action) {
            Text(NetworkCopy.ignore)
                .font(Theme.font(.small, .medium))
                .foregroundStyle(hovered ? Theme.t1 : Theme.t2)
                .padding(.horizontal, 10)
                .frame(height: 30)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(hovered ? Theme.soft : .clear)
                )
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help("Hide this Network item until its exposure changes")
    }
}

/// NetworkSmallNoteSlot shows the timed Undo note for a Network ignore above
/// the action bar (or at the bottom of the empty pane when ignoring cleared
/// Network).
struct NetworkSmallNoteSlot: View {
    let networkIgnore: NetworkIgnoreController?

    var body: some View {
        if let networkIgnore {
            Reader(networkIgnore: networkIgnore)
        }
    }

    private struct Reader: View {
        @ObservedObject var networkIgnore: NetworkIgnoreController

        var body: some View {
            if let note = networkIgnore.note {
                SmallNote(look: smallNote(note)) { id in
                    networkIgnore.undo(id)
                }
                .padding(.horizontal, 22)
                .padding(.vertical, 8)
            }
        }
    }
}

/// NetworkEmptyPane is shown in the right pane when the person opens Network
/// and no network event or passive leak-surface issue is flagged. Uses the
/// same Flare mark (`PanelFlare`) and calm layout as the empty Updates panes.
struct NetworkEmptyPane: View {
    let state: ProtectionState
    let showRules: () -> Void

    var body: some View {
        VStack(spacing: 10) {
            PanelFlare()
            Text(state.needsAttention ? "Check real-time protection" : "Nothing to review")
                .font(Theme.font(.heading, .semibold))
                .tracking(-0.3)
                .foregroundStyle(Theme.t1)
                .padding(.top, 6)
            Text(state.explanation)
                .font(Theme.font(.body))
                .foregroundStyle(Theme.t2)
                .multilineTextAlignment(.center)
                .lineBox(.body)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: 280)
            if state != .unavailable {
                Button(state.setup != nil ? "View setup steps" : "Review network settings", action: showRules)
                    .buttonStyle(.plain)
                    .font(Theme.font(.small, .medium))
                    .foregroundStyle(Theme.accent)
                    .keyboardShortcut(.return, modifiers: [])
                    .help("Open network settings (↩)")
            }
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}
