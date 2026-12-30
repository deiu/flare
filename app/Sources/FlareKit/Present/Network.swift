import FlareNetwork
import Foundation

// Pure rules and copy for the Network view: outgoing network events and
// passive leak-surface checks kept apart from CVE updates. Views read these
// functions and never inspect raw verdict or kind strings on their own.

/// Fixed wording for the Network list and empty state.
enum NetworkCopy {
    static let modeUpdates = "Updates"
    static let modeNetwork = "Network"
    static let runtimeHeading = "Connections to review"
    static let passiveHeading = "Scan findings"
    static let howToFix = "How to fix"
    static let ignore = "Ignore"
    static let showAgain = "Show again"
    static let copyPrompt = "Copy prompt"
}

/// A system approval can take the panel out of focus. Derive the guide
/// from the controller, so reopening it resumes the right step.
struct NetworkSetup: Equatable {
    enum Action { case start, openSettings, wait, retry }
    let step: NetworkPermission
    let action: Action

    var canStart: Bool { action == .start || action == .retry }
}

extension ProtectionState {
    var setup: NetworkSetup? {
        switch self {
        case .off: NetworkSetup(step: .networkExtension, action: .start)
        case .activating: NetworkSetup(step: .networkExtension, action: .wait)
        case .approval: NetworkSetup(step: .networkExtension, action: .openSettings)
        case .extensionEnabled: NetworkSetup(step: .contentFilter, action: .start)
        case .filterApproval: NetworkSetup(step: .contentFilter, action: .wait)
        case .setupFailed(let step, _): NetworkSetup(step: step, action: .retry)
        case .unavailable, .starting, .observing, .protecting, .interrupted, .failed: nil
        }
    }

    /// Neither a preference nor a pending system approval proves that a
    /// provider has started. Only the two confirmed states claim coverage.
    var statusLabel: String {
        switch self {
        case .unavailable: "Unavailable"
        case .off: "Off"
        case .starting: "Connecting…"
        case .activating: "Setting up…"
        case .approval: "Enable extension"
        case .extensionEnabled: "Allow filter"
        case .filterApproval: "Waiting for macOS"
        case .observing: "Observing"
        case .protecting: "Protecting"
        case .interrupted: "Interrupted"
        case .setupFailed, .failed: "Needs attention"
        }
    }

    var explanation: String {
        switch self {
        case .unavailable: "This build has no network filter. Flare can still check for risks during scans."
        case .off: "Live connections aren’t monitored. Scans still check your Mac, containers and code."
        case .starting: "Waiting for the network filter to confirm the current rules."
        case .activating: "Flare is asking macOS to enable its network extension."
        case .approval: "macOS needs you to switch on Flare Network. The first prompt alone won’t enable it."
        case .extensionEnabled: "Allow the content filter to start observing connections. Flare won’t block them."
        case .filterApproval: "If macOS asks to filter network content, click Allow. Flare will check that the filter connects."
        case .observing: "Flare flags unusual connections as they happen. It doesn’t block them."
        case .protecting: "Flare blocks high-risk connections and destinations you choose. New destinations alone aren’t blocked."
        case .interrupted: "Flare lost contact with the filter. It can’t confirm which rules are active."
        case .failed(let reason), .setupFailed(_, let reason): reason
        }
    }

    var needsAttention: Bool {
        switch self {
        case .interrupted, .failed, .setupFailed, .approval, .extensionEnabled, .filterApproval: true
        default: false
        }
    }
}

/// NetworkTone maps an item's verdict to one visual role so list icons, badges
/// and flow cards stay consistent without repeating verdict string checks.
enum NetworkTone: Equatable {
    case blocked
    case observed
    case allowed
    case passive
}

/// networkTone gives the visual tone of `item`.
func networkTone(of item: NetworkItem) -> NetworkTone {
    switch item.verdict {
    case "blocked": .blocked
    case "observed": .observed
    case "allowed": .allowed
    default: .passive
    }
}

/// NetworkSection is one section of the Network list: runtime events first,
/// then passive leak-surface checks.
struct NetworkSection: Identifiable, Equatable {
    let id: String
    let title: String
    let urgent: Bool
    let items: [NetworkItem]
}

/// networkSections buckets items into runtime events and passive leak-surface
/// checks in deterministic order, omitting empty sections.
func networkSections(_ items: [NetworkItem]) -> [NetworkSection] {
    let events = items.filter { $0.kind == "event" }
    let exposures = items.filter { $0.kind != "event" }
    var out: [NetworkSection] = []
    if !events.isEmpty {
        out.append(
            NetworkSection(
                id: "event", title: NetworkCopy.runtimeHeading,
                urgent: events.contains(where: \.urgent),
                items: events))
    }
    if !exposures.isEmpty {
        out.append(
            NetworkSection(
                id: "exposure", title: NetworkCopy.passiveHeading,
                urgent: false,
                items: exposures))
    }
    return out
}

/// networkKeys gives the ordered IDs across all Network sections so selection
/// settling and arrow keys follow the drawn list order.
func networkKeys(_ items: [NetworkItem]) -> [NetworkItem.ID] {
    networkSections(items).flatMap { $0.items.map(\.id) }
}

/// The red dot needs evidence of urgency. A block may just be a test of
/// the user's rule, and a scan finding says nothing about actual traffic.
func networkHasAlert(_ items: [NetworkItem]) -> Bool {
    items.contains { $0.kind == "event" && $0.urgent }
}

/// networkVerdictPill gives the pill label at the top of the flow card.
func networkVerdictPill(for item: NetworkItem) -> String {
    switch networkTone(of: item) {
    case .blocked:
        return "Blocked"
    case .observed:
        return item.notSure ? "Not sure · Observed" : "Observed · Not blocked"
    case .allowed:
        return "Allowed locally"
    case .passive:
        return item.notSure ? "Scan finding · Not sure" : "Scan finding"
    }
}

/// networkOriginRole gives the short role label above the origin section of a
/// runtime event flow card.
func networkOriginRole(for item: NetworkItem) -> String {
    if item.area == "docker" { return "Container" }
    return "Origin"
}

/// networkTargetRole gives the short role label above the destination section
/// of a runtime event flow card.
func networkTargetRole(for item: NetworkItem) -> String {
    return item.verdict == "blocked" ? "Target" : "Destination"
}

/// networkSubject returns the headline subject `(role, title, subtitle)` for a
/// passive exposure card, stripping the list prefix (`"container · "`,
/// `"service · "`, `"hook · "`, `"script · "`, or `"config · "`) so the
/// subject name reads cleanly as the title.
func networkSubject(for item: NetworkItem) -> (role: String, title: String, sub: String) {
    if item.area == "docker" {
        let name = item.origin.replacingOccurrences(of: "container · ", with: "")
        return (role: "Running container", title: name, sub: item.originSub)
    }
    if item.area == "mac" {
        let name = item.origin.replacingOccurrences(of: "service · ", with: "")
        return (role: "Local service", title: name, sub: item.originSub)
    }
    if item.origin.hasPrefix("hook · ") {
        return (role: "Install hook", title: String(item.origin.dropFirst("hook · ".count)), sub: item.originSub)
    }
    if item.origin.hasPrefix("script · ") {
        return (role: "Install script", title: String(item.origin.dropFirst("script · ".count)), sub: item.originSub)
    }
    if item.origin.hasPrefix("config · ") {
        return (role: "Repo config", title: String(item.origin.dropFirst("config · ".count)), sub: item.originSub)
    }
    return (role: "Package hook", title: item.origin, sub: item.originSub)
}

/// networkExposureLabel gives the short label for what a passive exposure
/// grants, distinguishing local listeners, bind mounts, published LAN ports,
/// and runtime flags.
func networkExposureLabel(for item: NetworkItem) -> String {
    if item.area == "mac" { return "Listening on" }
    if item.area == "docker" {
        let hasMounts = item.flowLabel == "mounted in"
        let hasPorts = item.flowLabel == "publishes" || item.targetSub.contains("LAN-exposed port")
        let hasRuntimeFlag = item.target.contains("--privileged") || item.target.contains("host network")
        if hasMounts && (hasRuntimeFlag || hasPorts) { return "Host access" }
        if hasMounts { return "Host mounts" }
        if hasPorts && !hasRuntimeFlag { return "LAN ports" }
        return "Runtime access"
    }
    return "Signals"
}

/// networkExposureTag returns a compact trailing mode badge (such as `ro / rw`)
/// when it adds information not already stated in the target text.
func networkExposureTag(for item: NetworkItem) -> String {
    let meta = item.flowMeta.trimmingCharacters(in: .whitespacesAndNewlines)
    if meta.isEmpty || meta == "runtime" { return "" }
    return meta
}

/// networkFlowEndpoints returns `(leftTitle, leftSub, rightTitle, rightSub)`
/// for a runtime event flow card.
func networkFlowEndpoints(for item: NetworkItem) -> (left: String, leftSub: String, right: String, rightSub: String) {
    (left: item.origin, leftSub: item.originSub, right: item.target, rightSub: item.targetSub)
}

extension NetworkItem {
    var destinationLabel: String {
        destinations.count > 1 ? "\(destinations.count) destinations" : target
    }

    var lastSeen: String {
        guard let seenAt else { return "" }
        return "Last seen \(seenAt.formatted(date: .abbreviated, time: .standard))"
    }
}

/// networkRowTime gives the compact trailing time or tag on line 1 of a
/// Network row.
func networkRowTime(for item: NetworkItem, now: Date) -> String {
    if item.kind == "exposure" {
        if item.area == "docker" {
            if item.flowLabel == "mounted in" { return "Mounted" }
            if item.flowLabel == "publishes" { return "LAN" }
            if item.target == "host network" { return "Host net" }
            if item.target == "--privileged" { return "Privileged" }
            return "Access"
        }
        if item.area == "mac" {
            return item.flowMeta.isEmpty ? "LAN" : item.flowMeta
        }
        if !item.flowMeta.isEmpty { return item.flowMeta }
        return "Hook"
    }
    guard let seen = item.seenAt else { return "" }
    let seconds = max(0, Int(now.timeIntervalSince(seen)))
    if seconds < 60 { return "now" }
    let suffix = item.occurrences.isEmpty ? "" : " ago"
    if seconds < 3600 { return "\(seconds / 60)m" + suffix }
    if seconds < 86_400 { return "\(seconds / 3600)h" + suffix }
    return "\(seconds / 86_400)d" + suffix
}

/// networkPrompt builds a plain review prompt for the person to paste into an
/// agent when investigating a Network finding. The app never sends it on its own.
func networkPrompt(for item: NetworkItem) -> String {
    var lines: [String] = [
        "Flare Network flagged an item on this Mac. Please help me review whether it is expected or a data-leak risk:",
        "",
        "- Origin: \(item.origin)\(item.originSub.isEmpty ? "" : " (\(item.originSub))")",
        "- Target: \(item.target)\(item.targetSub.isEmpty ? "" : " (\(item.targetSub))")",
        "- Status: \(networkVerdictPill(for: item))",
    ]
    if !item.summary.isEmpty {
        lines.append("- Summary: \(item.summary)")
    }
    if !item.details.isEmpty {
        lines.append("")
        lines.append("Details:")
        for d in item.details {
            lines.append("- \(d.label): \(d.value)")
        }
    }
    if !item.steps.isEmpty {
        lines.append("")
        lines.append("Suggested steps:")
        for step in item.steps {
            lines.append("- \(step)")
        }
    }
    if !item.snippet.isEmpty {
        lines.append("")
        lines.append("Snippet:")
        lines.append(item.snippet)
    }
    return lines.joined(separator: "\n")
}

/// agentNetworkPress builds the deeplink or copy fallback for "Open in <Agent>"
/// on a Network pane, matching the Updates action bar rules: folder-taking
/// agents (Claude Desktop, Codex) use Flare's agent folder, while Grok Build
/// and Cursor take the prompt directly and touch no disk.
func agentNetworkPress(
    for item: NetworkItem, agent: AgentApp, home: String = NSHomeDirectory(),
    folders: some FolderMaking = DiskFolders()
) -> AgentPress {
    let prompt = networkPrompt(for: item)
    let folder = claudeAgentFolder(home: home)
    if agent.kind.takesFolderInLink {
        do {
            try folders.makeFolder(folder)
        } catch {
            return .copy(prompt)
        }
    }
    switch agent.kind {
    case .claudeDesktop:
        if let link = ClaudeLink.code(prompt: prompt, folder: folder) {
            return .openLink(link, fallbackFolder: folder, copyFallback: prompt)
        }
        return .copy(prompt)
    case .codex:
        if let link = CodexLink.newThread(prompt: prompt, folder: folder) {
            return .openLink(link, fallbackFolder: nil, copyFallback: prompt)
        }
        return .copy(prompt)
    case .grokBuild, .cursor:
        if let link = CursorPromptLink.prompt(prompt) {
            return .openLink(link, fallbackFolder: nil, copyFallback: prompt)
        }
        return .copy(prompt)
    }
}
