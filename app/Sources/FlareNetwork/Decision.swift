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
        remotePort: UInt16
    ) {
        self.direction = direction
        self.transport = transport
        self.userID = userID
        self.executableName = executableName?.split(separator: "/").last.map(String.init)
        self.remoteIP = remoteIP
        self.remoteHostname = remoteHostname
        self.remotePort = remotePort
    }

    /// True when neither a remote IP nor a remote hostname is known yet.
    public var isDestinationMissing: Bool {
        let hasIP = remoteIP.map { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty } ?? false
        let hasHost = remoteHostname.map { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty } ?? false
        return !hasIP && !hasHost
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
    /// Allow the flow in Observe mode and report the matched event.
    case observe(LiveNetworkEvent)
    /// Drop the flow in Protect mode and report the blocked event.
    case drop(LiveNetworkEvent)
}

/// Known request-collector and OAST sink domains matched by exact DNS label
/// suffix, never by substring.
public enum CollectorDomains {
    /// Canonical lowercase collector root domains.
    public static let domains: [String] = [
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
    public static func matchedCollector(for hostname: String) -> String? {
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

/// Narrow developer-tool classifier used for collector-hostname matches.
///
/// Signed system interpreters and transfer tools (such as Apple-signed `curl`,
/// `python3`, `ruby`, `sh`, or `osascript`) are intentionally included without
/// any blanket signature exemption (`docs/NETWORK.md`).
public enum DeveloperTools {
    /// Lowercase exact executable names considered developer tools.
    public static let exactNames: Set<String> = [
        // Shells and scripting interpreters
        "sh", "bash", "zsh", "fish", "dash", "csh", "tcsh", "ksh",
        "python", "python2", "python3", "pypy", "pypy3",
        "node", "nodejs", "deno", "bun",
        "ruby", "irb", "perl", "php", "lua", "osascript", "swift", "swiftc",
        // Package managers, build tools, and developer CLIs
        "npm", "npx", "pnpm", "pnpx", "yarn", "yarnpkg", "corepack",
        "pip", "pip3", "pipx", "uv", "poetry", "pdm", "conda", "mamba",
        "cargo", "rustc", "rustup",
        "go", "gofmt",
        "gem", "bundle", "bundler", "rake",
        "composer", "mvn", "gradle", "gradlew", "sbt", "dotnet", "nuget",
        "brew", "make", "cmake", "ninja", "bazel", "just", "mise", "asdf",
        "git", "gh", "docker", "podman", "kubectl", "helm", "terraform", "ansible",
        // CLI transfer and network utilities
        "curl", "wget", "http", "https", "xh",
        "nc", "ncat", "netcat", "socat", "telnet", "ftp", "sftp", "scp", "rsync", "ssh",
        "dig", "nslookup", "host", "openssl",
    ]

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

/// Pure synchronous decision engine invoked by `FlareFilterProvider` and unit tests.
///
/// The engine never performs disk I/O, DNS lookups, XPC calls, or prompts.
public enum FilterEngine {
    /// Reason recorded when a flow matches the user's watched remote IP rule.
    public static let watchedIPReason = "This address matches your IP rule."
    /// Reason recorded when a developer tool contacts a known request collector.
    public static let collectorHostnameReason = "A developer tool tried to reach a known request collector."

    /// Evaluates one socket flow against the active `FilterPolicy`.
    public static func evaluate(
        flow: FlowMetadata,
        policy: FilterPolicy?,
        phase: FlowPhase,
        firstWrite: Data? = nil,
        now: Date? = nil,
        eventID: UUID? = nil
    ) -> FilterDecision {
        // Without a valid active policy in Observe or Protect mode, always allow.
        guard let policy, policy.mode != .off else {
            return .allow
        }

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

        let canonicalRemoteIP = flow.remoteIP.flatMap(RemoteAddress.canonicalIP)
            ?? flow.remoteHostname.flatMap(RemoteAddress.canonicalIP)
        var normalizedHost = flow.remoteHostname.flatMap(RemoteAddress.normalizeHostname)

        // Never flag or block loopback traffic.
        if let ip = canonicalRemoteIP, RemoteAddress.isLoopbackIP(ip) {
            return .allow
        }
        if let host = normalizedHost, RemoteAddress.isLoopbackHostname(host) {
            return .allow
        }

        // If the destination endpoint is not yet known at handleNewFlow, ask macOS
        // for a verdict at the first outbound write before forwarding any data.
        if flow.isDestinationMissing && phase == .newFlow {
            return .needOutboundData
        }

        // A busy Mac can open many unrelated sockets. Allocate a reporting
        // identity and timestamp only if this connection actually matches.
        func match(_ destination: String, reason: String) -> FilterDecision {
            let event = LiveNetworkEvent(
                id: eventID ?? UUID(), time: now ?? Date(),
                process: flow.executableName ?? "Unknown process",
                destination: destination, port: flow.remotePort, transport: flow.transport.rawValue,
                reason: reason, blocked: policy.mode == .protect
            )
            return policy.mode == .protect ? .drop(event) : .observe(event)
        }

        // The exact-IP rule is independent of the process or the availability
        // of a server name. Do not delay a known match until the first write.
        if let ip = canonicalRemoteIP, ip == policy.address {
            return match(ip, reason: watchedIPReason)
        }

        if flow.needsServerName {
            if phase == .newFlow { return .needOutboundData }
            normalizedHost = firstWrite.flatMap(ClientHello.serverName)?.lowercased()
        }
        if let host = normalizedHost,
           CollectorDomains.matchedCollector(for: host) != nil,
           DeveloperTools.matches(flow.executableName) {
            return match(host, reason: collectorHostnameReason)
        }

        // When a watched IP rule is active and macOS reported only a hostname
        // at handleNewFlow (without the resolved IP yet), defer to first
        // outbound data so the resolved IP can be checked before bytes leave.
        if !policy.address.isEmpty, canonicalRemoteIP == nil, phase == .newFlow {
            return .needOutboundData
        }

        return .allow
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

    /// Appends one event, dropping the oldest entry when at capacity.
    public func append(_ event: LiveNetworkEvent) {
        let cap = capacity
        storage.withLock { items in
            if items.count >= cap {
                items.removeFirst(items.count - cap + 1)
            }
            items.append(event)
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
        var seen = Set<UUID>()
        var combined: [LiveNetworkEvent] = []
        combined.reserveCapacity(min(existing.count + incoming.count, cap))

        for event in existing where seen.insert(event.id).inserted {
            combined.append(event)
        }
        for event in incoming where seen.insert(event.id).inserted {
            combined.append(event)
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
