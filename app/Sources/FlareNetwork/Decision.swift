import Foundation
import os

/// Traffic direction extracted from an `NEFilterFlow`.
public enum FlowDirection: Equatable, Sendable {
    /// Outbound connection initiated from this Mac.
    case outbound
    /// Inbound connection accepted by this Mac.
    case inbound
    /// Unknown or bidirectional flow.
    case other
}

/// Transport protocol extracted from an `NEFilterSocketFlow`.
public enum FlowTransport: String, Equatable, Sendable {
    /// TCP (`SOCK_STREAM` / `IPPROTO_TCP`).
    case tcp
    /// UDP (`SOCK_DGRAM` / `IPPROTO_UDP`).
    case udp
    /// Any other socket type or protocol skipped by Flare.
    case other
}

/// Lifecycle phase of a flow when `FilterEngine` evaluates it.
public enum FlowPhase: Equatable, Sendable {
    /// Initial `handleNewFlow(_:)` callback where macOS may omit the destination yet.
    case newFlow
    /// First outbound data callback (`handleOutboundData`) where the destination is re-checked.
    case outboundData
}

/// Pure value snapshot of the metadata `FlareFilterProvider` extracts from an
/// `NEFilterSocketFlow`.
///
/// Keeping flow metadata decoupled from `NEFilterFlow` lets unit tests run the
/// exact synchronous decision path that the provider executes on live sockets.
public struct FlowMetadata: Equatable, Sendable {
    /// Traffic direction of the socket flow.
    public let direction: FlowDirection
    /// Transport protocol (`tcp`, `udp`, or `other`).
    public let transport: FlowTransport
    /// Effective POSIX UID from the flow's audit token, or `nil` when missing.
    public let userID: UInt32?
    /// Only the executable basename can appear in a report, never its path.
    public let executableName: String?
    /// The source app can ask a system process to open a connection for it.
    /// Only a confirmed direct connection qualifies for an automatic block.
    public let openedDirectly: Bool
    /// Remote IP address from the flow endpoint, if already known.
    public let remoteIP: String?
    /// Remote hostname reported by macOS (`remoteHostname` or host endpoint), if known.
    public let remoteHostname: String?
    /// Remote port number (`0` when unknown).
    public let remotePort: UInt16

    /// Creates a flow metadata snapshot for synchronous policy evaluation.
    public init(
        direction: FlowDirection,
        transport: FlowTransport,
        userID: UInt32?,
        executableName: String?,
        remoteIP: String?,
        remoteHostname: String?,
        remotePort: UInt16,
        openedDirectly: Bool
    ) {
        self.direction = direction
        self.transport = transport
        self.userID = userID
        self.executableName = executableName?.split(separator: "/").last.map(String.init)
        self.openedDirectly = openedDirectly
        self.remoteIP = remoteIP
        self.remoteHostname = remoteHostname
        self.remotePort = remotePort
    }

    /// A deferred IP check needs only the endpoint. Only a developer tool
    /// opening HTTPS without a system name needs the larger handshake peek.
    package var needsServerName: Bool {
        guard transport == .tcp, remotePort == 443,
            remoteHostname.flatMap(RemoteAddress.normalizeHostname) == nil
                || remoteHostname.flatMap(RemoteAddress.canonicalIP) != nil
        else { return false }
        return DeveloperTools.matches(executableName)
    }
}

/// Synchronous verdict returned by `FilterEngine` to `FlareFilterProvider`.
public enum FilterDecision: Equatable, Sendable {
    /// Allow the flow silently with no event reported.
    case allow
    /// Defer the verdict until the first write can supply missing metadata.
    case needOutboundData
    /// Report the connection without blocking it, even in Protect for review-only signals.
    case observe(LiveNetworkEvent)
    /// Drop the flow in Protect mode and report the blocked event.
    case drop(LiveNetworkEvent)
}

/// Known request-collector and OAST sink domains matched by exact DNS label
/// suffix, never by substring.
enum CollectorDomains {
    /// Canonical lowercase collector root domains.
    private static let domains: [String] = [
        "webhook.site",
        "m.pipedream.net",
        "requestbin.com",
        "requestbin.net",
        "hookbin.com",
        "requestcatcher.com",
        "postb.in",
        "beeceptor.com",
        "interact.sh",
        "oast.pro",
        "oast.live",
        "oast.site",
        "oast.online",
        "oast.fun",
        "oast.me",
        "burpcollaborator.net",
        "oastify.com",
        "canarytokens.com",
        "canarytokens.org",
        "dnslog.cn",
    ]

    private static let domainLabels: [[Substring]] = domains.map { $0.split(separator: ".") }

    /// Returns the matched collector root domain if `hostname` equals one of
    /// `domains` or is a strict DNS subdomain of one, matching whole labels only.
    static func matchedCollector(for hostname: String) -> String? {
        guard let normalized = RemoteAddress.normalizeHostname(hostname) else {
            return nil
        }
        let hostLabels = normalized.split(separator: ".")
        guard !hostLabels.isEmpty else { return nil }

        for (index, targetLabels) in domainLabels.enumerated() {
            if hostLabels.count < targetLabels.count {
                continue
            }
            let suffixStart = hostLabels.count - targetLabels.count
            if zip(hostLabels[suffixStart...], targetLabels).allSatisfy(==) {
                return domains[index]
            }
        }
        return nil
    }
}

/// The same developer-tool boundary limits both alerts and TLS sampling.
///
/// Signed system interpreters and transfer tools (such as Apple-signed `curl`,
/// `python3`, `ruby`, `sh`, or `osascript`) are intentionally included without
/// any blanket signature exemption (`docs/NETWORK.md`).
public enum DeveloperTools {
    // Only exact names of package and build tools qualify for an automatic
    // block. General runtimes also run unrelated applications.
    static let packageAndBuildNames: Set<String> = [
        "npm", "npx", "pnpm", "pnpx", "yarn", "yarnpkg", "corepack",
        "pip", "pip3", "pipx", "uv", "poetry", "pdm", "conda", "mamba",
        "cargo", "rustc", "rustup", "go", "swiftc", "gem", "bundle", "bundler", "rake",
        "composer", "mvn", "gradle", "gradlew", "sbt", "nuget",
        "brew", "make", "cmake", "ninja", "bazel",
    ]

    /// Lowercase exact executable names considered developer tools.
    public static let exactNames = packageAndBuildNames.union([
        // Shells and scripting interpreters
        "sh", "bash", "zsh", "fish", "dash", "csh", "tcsh", "ksh",
        "python", "python2", "python3", "pypy", "pypy3",
        "node", "nodejs", "deno", "bun",
        "ruby", "irb", "perl", "php", "lua", "osascript", "swift",
        "gofmt", "dotnet", "just", "mise", "asdf",
        "git", "gh", "docker", "podman", "kubectl", "helm", "terraform", "ansible",
        // CLI transfer and network utilities
        "curl", "wget", "http", "https", "xh",
        "nc", "ncat", "netcat", "socat", "telnet", "ftp", "sftp", "scp", "rsync", "ssh",
        "dig", "nslookup", "host", "openssl",
    ])

    /// Versioned binary prefixes (for example `python3.12`, `pip3.11`, `ruby3.3`,
    /// `php8.3`) whose suffix must be digits and dots only.
    private static let versionedPrefixes: [String] = [
        "python", "pip", "ruby", "perl", "php", "node",
    ]

    static func matches(_ executableName: String?) -> Bool {
        guard let name = executableName?.lowercased() else { return false }
        if exactNames.contains(name) {
            return true
        }
        for prefix in versionedPrefixes where name.hasPrefix(prefix) {
            let suffix = name.dropFirst(prefix.count)
            guard let first = suffix.first, first.isNumber else { continue }
            if suffix.allSatisfy({ $0.isNumber || $0 == "." }) {
                return true
            }
        }
        return false
    }
}

/// The provider takes one snapshot per callback. It builds the rule indexes only
/// when macOS installs a policy, never on the first write of a busy socket.
///
/// The engine never performs disk I/O, DNS lookups, XPC calls, or prompts.
public struct FilterEngine: Sendable {
    package let policy: FilterPolicy
    private let detector: DestinationDetector
    private let blocked: Set<String>
    private let allowed: Set<String>
    private let hasIPRules: Bool
    private let hasHostnameBlocks: Bool

    init(policy: FilterPolicy, detector: DestinationDetector = DestinationDetector()) {
        self.policy = policy
        self.detector = detector
        blocked = Set(policy.rules.filter { $0.action == .block }.map(\.destination))
        allowed = Set(policy.rules.filter { $0.action == .allow }.map(\.destination))
        hasIPRules = policy.rules.contains(where: \.isAddress)
        hasHostnameBlocks = policy.rules.contains { $0.action == .block && !$0.isAddress }
    }

    /// A saved block is reported even when Observe lets the connection through.
    public static let watchedIPReason = "You chose to block this IP address."
    /// Reason recorded when a developer tool contacts a known request collector.
    public static let collectorHostnameReason = "This service can show incoming requests to whoever set up the endpoint."

    /// Evaluate an isolated flow without retaining observations between calls.
    public static func evaluate(
        flow: FlowMetadata,
        policy: FilterPolicy?,
        phase: FlowPhase,
        firstWrite: Data? = nil,
        now: Date? = nil,
        eventID: UUID? = nil
    ) -> FilterDecision {
        guard let policy else { return .allow }
        return FilterEngine(policy: policy).evaluate(
            flow: flow, phase: phase, firstWrite: firstWrite, now: now, eventID: eventID)
    }

    package func evaluate(
        flow: FlowMetadata, phase: FlowPhase, firstWrite: Data? = nil,
        now: Date? = nil, eventID: UUID? = nil
    ) -> FilterDecision {
        guard policy.mode != .off else { return .allow }

        // Only outbound TCP and UDP flows belonging to the enabling user are evaluated.
        guard flow.direction == .outbound else {
            return .allow
        }
        guard flow.transport == .tcp || flow.transport == .udp else {
            return .allow
        }
        guard let flowUID = flow.userID, flowUID == policy.ownerUID else {
            return .allow
        }

        let endpoint = flow.remoteIP.flatMap(RemoteAddress.canonicalIP)
            ?? flow.remoteHostname.flatMap(RemoteAddress.canonicalIP)
        let ip = endpoint.flatMap { RemoteAddress.isUnspecifiedIP($0) ? nil : $0 }
        var host = flow.remoteHostname.flatMap(RemoteAddress.normalizeHostname)
        if let name = host, !name.contains(where: \.isLetter) { host = nil }

        // Never flag or block loopback traffic.
        if let ip, RemoteAddress.isLoopbackIP(ip) {
            return .allow
        }
        if let host, RemoteAddress.isLoopbackHostname(host) {
            return .allow
        }

        // If the destination endpoint is not yet known at handleNewFlow, ask macOS
        // for a verdict at the first outbound write before forwarding any data.
        if ip == nil && host == nil && phase == .newFlow {
            return .needOutboundData
        }

        // A busy Mac can open many unrelated sockets. Allocate a reporting
        // identity and timestamp only if this connection actually matches.
        func blockMatch(_ destination: String, reason: String) -> FilterDecision {
            let drop = policy.mode == .protect
            let explanation = drop ? reason : reason + " Protect would block this connection."
            let event = LiveNetworkEvent(
                id: eventID ?? UUID(), time: now ?? Date(),
                process: flow.executableName ?? "Unknown process",
                destination: destination, port: flow.remotePort, transport: flow.transport.rawValue,
                reason: explanation, blocked: drop
            )
            return drop ? .drop(event) : .observe(event)
        }

        // A visible block wins even if the other identifier is allowed.
        // A numeric SNI must never stand in for the real socket address.
        if let ip, blocked.contains(ip) {
            return blockMatch(ip, reason: Self.watchedIPReason)
        }
        if phase == .outboundData, flow.needsServerName,
           let name = firstWrite.flatMap(ClientHello.serverName), name.contains(where: \.isLetter) {
            host = name.lowercased()
            if RemoteAddress.isLoopbackHostname(name) { return .allow }
        }
        if let host, blocked.contains(host) {
            return blockMatch(host, reason: "You chose to block this hostname.")
        }

        // Wait for missing metadata that could change the verdict. Outside
        // developer HTTPS this is only a one-byte endpoint recheck, not SNI.
        if phase == .newFlow {
            if ip == nil && hasIPRules { return .needOutboundData }
            if host == nil && hasHostnameBlocks { return .needOutboundData }
        }
        if let ip, allowed.contains(ip) { return .allow }
        if let host, allowed.contains(host) { return .allow }
        if phase == .newFlow && flow.needsServerName { return .needOutboundData }

        guard let destination = host ?? ip,
              let signal = detector.signal(flow: flow, host: host, ip: ip, now: now, eventID: eventID)
        else { return .allow }
        switch signal {
        case .review(let tally, let webhook):
            return .observe(LiveNetworkEvent(
                id: tally.id, time: tally.time, process: flow.executableName ?? "Unknown process",
                destination: destination, port: tally.port, transport: tally.transport.rawValue,
                reason: webhook ? Self.collectorHostnameReason : "Flare flagged this destination when it was new for this tool.",
                blocked: false, attemptCount: tally.count))
        case .packageOrBuildWebhook:
            return blockMatch(destination,
                              reason: "A package or build tool tried to reach a service where others can read its requests.")
        }
    }
}

/// Thread-safe bounded ring buffer keeping the most recent matched events in
/// oldest-first order for XPC reconnect replay.
public final class EventRingBuffer: Sendable {
    private let capacity: Int
    private let storage: OSAllocatedUnfairLock<[LiveNetworkEvent]>

    /// Creates a bounded event buffer retaining at most `capacity` events.
    public init(capacity: Int = FilterConstants.maxBufferedEvents) {
        self.capacity = max(1, capacity)
        self.storage = OSAllocatedUnfairLock(initialState: [])
    }

    /// Keep only the highest count if two flow callbacks finish out of order,
    /// preserving earlier process context if a fast retry exited before inspection.
    @discardableResult
    public func append(_ event: LiveNetworkEvent) -> Bool {
        let cap = capacity
        return storage.withLock { items in
            var incoming = event
            if let index = items.lastIndex(where: { $0.id == event.id }) {
                guard items[index].attemptCount < event.attemptCount else { return false }
                if incoming.context == nil, let prior = items[index].context {
                    incoming = incoming.withContext(prior)
                }
                items.remove(at: index)
            }
            if items.count >= cap {
                items.removeFirst(items.count - cap + 1)
            }
            items.append(incoming)
            return true
        }
    }

    /// Returns a snapshot of buffered events ordered oldest first.
    public func snapshot() -> [LiveNetworkEvent] {
        storage.withLock { $0 }
    }

    /// Clears all buffered events (used when ownership changes to another user).
    public func clear() {
        storage.withLock { $0.removeAll() }
    }

    /// Merges incoming events (from replay or live push) into an existing
    /// oldest-first array, preserving stable UUIDs without duplicates and
    /// enforcing the bounded cap.
    public static func merge(
        existing: [LiveNetworkEvent],
        incoming: [LiveNetworkEvent],
        capacity: Int = FilterConstants.maxBufferedEvents
    ) -> [LiveNetworkEvent] {
        let cap = max(1, capacity)
        var positions: [UUID: Int] = [:]
        var combined: [LiveNetworkEvent] = []
        combined.reserveCapacity(min(existing.count + incoming.count, cap))

        for event in existing + incoming {
            if let index = positions[event.id] {
                if event.attemptCount > combined[index].attemptCount {
                    combined[index] = event.context == nil ? event.withContext(combined[index].context) : event
                } else if event.attemptCount == combined[index].attemptCount,
                          combined[index].context == nil, event.context != nil {
                    combined[index] = event
                }
            } else {
                positions[event.id] = combined.count
                combined.append(event)
            }
        }
        // Stable sort by event timestamp keeps oldest-first order even when a
        // live push races ahead of a reconnect replay snapshot.
        let ordered = combined.sorted { $0.time < $1.time }
        if ordered.count > cap {
            return Array(ordered.suffix(cap))
        }
        return ordered
    }
}
