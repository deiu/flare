import Foundation

/// Operating mode for real-time outbound connection filtering.
public enum ProtectionMode: String, Codable, Sendable, CaseIterable {
    /// Real-time filtering is disabled; periodic scans continue unaffected.
    case off
    /// Evaluate matching outbound flows, allow them, and report them to the app.
    case observe
    /// Block explicit and high-confidence matches. Report weaker signals without blocking.
    case protect
}

/// macOS handles these permissions separately. Approving one does not
/// grant the other, and a managed Mac may already have either permission.
public enum NetworkPermission: Equatable, Sendable {
    /// The system extension must load before Flare can request filtering.
    case networkExtension
    /// The content filter needs a separate configuration in macOS.
    case contentFilter
}

/// Live lifecycle state of the real-time network protection provider.
///
/// States reflect confirmed provider health rather than saved preferences, so
/// the UI never claims live protection while the system extension is stopped,
/// waiting for approval, or unreachable.
public enum ProtectionState: Equatable, Sendable {
    /// The app build has no bundled signed filter extension or team identifier.
    case unavailable
    /// The filter is available and currently turned off.
    case off
    /// Flare is applying settings or waiting for the provider to confirm them.
    case starting
    /// Activation may finish without requiring a visit to System Settings.
    case activating
    /// Waiting for the person to approve the system extension in System Settings.
    case approval
    /// Activation alone must not prompt for the content filter.
    case extensionEnabled
    /// The extension is enabled. macOS may ask before saving the content filter.
    case filterApproval
    /// A failed setup needs a retry, not a second request while one is pending.
    case setupFailed(NetworkPermission, String)
    /// Confirmed live by the provider in observe mode.
    case observing
    /// Confirmed live by the provider in protect mode.
    case protecting
    /// Expected to be active, but the provider connection was lost or did not confirm yet.
    case interrupted
    /// Activation, configuration, or provider verification failed with a user-facing reason.
    case failed(String)
}

/// One report from the filter. Repeat sightings can update the same report.
///
/// Only matched metadata leaves the provider. It never sends handshake
/// bytes, application messages, URLs, inline code, environment variables, or
/// credentials to the app.
public struct LiveNetworkEvent: Identifiable, Codable, Equatable, Sendable {
    /// Stable identifier assigned once by the provider so reconnect replay deduplicates cleanly.
    public let id: UUID
    /// Timestamp of the most recent attempt in this report.
    public let time: Date
    // Earlier providers sent one attempt per UUID and omitted this field.
    private let total: UInt32?
    /// A reconnect replaces a count for the same UUID, never adds to it.
    public var attemptCount: Int { Int(total ?? 1) }
    /// Short executable name (for example `"node"` or `"curl"`).
    public let process: String
    /// Safe local process context (PID, binary path, script/app, folder, parent),
    /// captured only on matched flows.
    public let context: ProcessContext?
    /// Matched remote hostname or canonical remote IP address.
    public let destination: String
    /// Remote TCP or UDP port number (0 when unknown).
    public let port: UInt16
    /// Lowercase transport name (`"tcp"` or `"udp"`).
    public let transport: String
    /// Short plain-English explanation of which rule matched.
    public let reason: String
    /// True when the provider dropped the flow in Protect mode.
    public let blocked: Bool

    /// Creates a live network event with fields in canonical wire and test order.
    public init(
        id: UUID = UUID(),
        time: Date,
        process: String,
        destination: String,
        port: UInt16,
        transport: String,
        reason: String,
        blocked: Bool,
        attemptCount: UInt32 = 1,
        context: ProcessContext? = nil
    ) {
        self.id = id
        self.time = time
        self.total = attemptCount > 1 ? attemptCount : nil
        self.process = process
        self.context = context
        self.destination = destination
        self.port = port
        self.transport = transport
        self.reason = reason
        self.blocked = blocked
    }

    /// Returns a copy of this event enriched with `context`.
    public func withContext(_ context: ProcessContext?) -> LiveNetworkEvent {
        LiveNetworkEvent(
            id: id,
            time: time,
            process: process,
            destination: destination,
            port: port,
            transport: transport,
            reason: reason,
            blocked: blocked,
            attemptCount: UInt32(max(1, attemptCount)),
            context: context
        )
    }
}

/// Shared bundle, mach service, and Info.plist constants used by the host app
/// and the `FlareFilter` system extension.
public enum FilterConstants {
    /// Bundle identifier of the host menu bar app.
    public static let hostBundleIdentifier = "dev.deiu.flare"
    /// Bundle identifier of the embedded `NEFilterDataProvider` system extension.
    public static let filterBundleIdentifier = "dev.deiu.flare.filter"
    /// Info.plist string key carrying the signing Apple Team ID in both bundles.
    public static let teamIDInfoKey = "FlareTeamID"
    /// Relative path of the embedded system extension inside the host app bundle.
    public static let embeddedExtensionRelativePath =
        "Contents/Library/SystemExtensions/dev.deiu.flare.filter.systemextension"
    /// Maximum number of recent matched events retained for reconnect replay.
    public static let maxBufferedEvents = 200

    /// Validates an Apple Team ID before interpolating it into a mach service
    /// name or code signing requirement string.
    public static func isValidTeamID(_ teamID: String) -> Bool {
        guard teamID.count == 10 else { return false }
        return teamID.unicodeScalars.allSatisfy { scalar in
            (scalar.value >= 0x30 && scalar.value <= 0x39) ||
            (scalar.value >= 0x41 && scalar.value <= 0x5A)
        }
    }

    /// Returns the `NEMachServiceName` shared via the app group prefix.
    public static func machServiceName(teamID: String) -> String {
        "\(teamID).\(filterBundleIdentifier)"
    }

    /// Code signing requirement enforced by the provider listener when accepting
    /// XPC connections from the host app.
    public static func hostCodeSigningRequirement(teamID: String) -> String {
        "anchor apple generic and identifier \"\(hostBundleIdentifier)\" and certificate leaf[subject.OU] = \"\(teamID)\""
    }

    /// Code signing requirement enforced by the host app when connecting to the
    /// filter provider mach service.
    public static func filterCodeSigningRequirement(teamID: String) -> String {
        "anchor apple generic and identifier \"\(filterBundleIdentifier)\" and certificate leaf[subject.OU] = \"\(teamID)\""
    }
}

/// Observe never drops traffic, even when a saved decision requests a block.
public enum DestinationAction: String, Codable, Sendable {
    /// Suppress automatic alerts and blocks for this exact destination.
    case allow
    /// Report in Observe and drop in Protect.
    case block
}

/// A decision names the observed endpoint, never a wildcard, URL or parent domain.
public struct DestinationRule: Codable, Equatable, Sendable {
    /// Canonical IP or lowercase hostname without a trailing root dot.
    public let destination: String
    /// What the person chose for future connections.
    public let action: DestinationAction
    /// An IP can serve many sites, so the confirmation must distinguish it from a hostname.
    public var isAddress: Bool { RemoteAddress.canonicalIP(destination) != nil }

    /// Reject ambiguous numeric names rather than turning an invalid IP into a host rule.
    public init?(destination: String, action: DestinationAction) {
        if let ip = RemoteAddress.canonicalWatchedAddress(destination) {
            self.destination = ip
        } else {
            guard let host = RemoteAddress.normalizeHostname(destination),
                  host.contains("."), host.contains(where: \.isLetter),
                  !RemoteAddress.isLoopbackHostname(host),
                  RemoteAddress.canonicalIP(host) == nil else { return nil }
            self.destination = host
        }
        self.action = action
    }
}

/// Persistent real-time filter policy stored in `NEFilterProviderConfiguration.vendorConfiguration`
/// and confirmed back by the running provider over XPC.
public struct FilterPolicy: Codable, Equatable, Sendable {
    /// Schema version written into `vendorConfiguration` for forward-safe decoding.
    public static let schemaVersion = 2
    /// Bound both the cost of each verdict and the size of a status reply.
    public static let maxRules = 128

    /// Current protection mode.
    public let mode: ProtectionMode
    /// Explicit decisions survive mode changes, including turning protection off.
    public let rules: [DestinationRule]
    /// Effective POSIX user ID of the macOS user who enabled protection.
    public let ownerUID: UInt32
    /// Unique identifier for this saved policy revision so the host confirms the exact update.
    public let revision: String

    /// Creates a policy snapshot bound to a single enabling macOS user.
    public init(mode: ProtectionMode, rules: [DestinationRule] = [], ownerUID: UInt32, revision: String) {
        self.mode = mode
        self.rules = rules
        self.ownerUID = ownerUID
        self.revision = revision
    }

    /// A version-one policy had at most one watched IP, enforced only in Protect.
    init(mode: ProtectionMode, address: String, ownerUID: UInt32, revision: String) {
        let rule = RemoteAddress.canonicalWatchedAddress(address).flatMap {
            DestinationRule(destination: $0, action: .block)
        }
        self.init(mode: mode, rules: rule.map { [$0] } ?? [], ownerUID: ownerUID, revision: revision)
    }

    /// Encodes the policy using property-list-safe primitives for `vendorConfiguration`.
    public func toVendorConfiguration() -> [String: Any] {
        [
            "version": Self.schemaVersion,
            "mode": mode.rawValue,
            "rules": rules.map { ["destination": $0.destination, "action": $0.action.rawValue] },
            "ownerUID": NSNumber(value: ownerUID),
            "revision": revision,
        ]
    }

    /// Decodes a policy from `vendorConfiguration`, returning `nil` when required
    /// fields are missing, malformed, or belong to an unsupported schema version.
    public static func fromVendorConfiguration(_ dict: [String: Any]?) -> FilterPolicy? {
        guard let dict else { return nil }
        guard let version = dict["version"] as? Int, version == 1 || version == schemaVersion else {
            return nil
        }
        guard let modeRaw = dict["mode"] as? String,
              let mode = ProtectionMode(rawValue: modeRaw) else {
            return nil
        }
        guard let uidNumber = dict["ownerUID"] as? NSNumber else {
            return nil
        }
        let uidInt64 = uidNumber.int64Value
        guard uidInt64 >= 0, uidInt64 <= Int64(UInt32.max) else {
            return nil
        }
        guard let revision = dict["revision"] as? String, !revision.isEmpty else {
            return nil
        }

        if version == 1 {
            return FilterPolicy(mode: mode, address: dict["address"] as? String ?? "",
                                ownerUID: UInt32(uidInt64), revision: revision)
        }

        // Never silently lose a block or guess which of two conflicting decisions wins.
        guard let entries = dict["rules"] as? [[String: String]], entries.count <= maxRules else { return nil }
        var rules: [DestinationRule] = []
        var seen = Set<String>()
        for entry in entries {
            guard let destination = entry["destination"], let raw = entry["action"],
                  let action = DestinationAction(rawValue: raw),
                  let rule = DestinationRule(destination: destination, action: action),
                  seen.insert(rule.destination).inserted else { return nil }
            rules.append(rule)
        }
        return FilterPolicy(
            mode: mode,
            rules: rules,
            ownerUID: UInt32(uidInt64),
            revision: revision
        )
    }
}

/// Live confirmation sent from the provider over XPC so the host verifies the
/// active policy and receives bounded event replay in one round-trip.
public struct ProviderStatusAck: Codable, Equatable, Sendable {
    /// True while the provider has completed `startFilter` and has not stopped.
    public let running: Bool
    /// Exact policy currently enforced by the provider.
    public let policy: FilterPolicy
    /// Oldest-first snapshot of recent matched events kept for reconnect replay.
    public let events: [LiveNetworkEvent]
    /// Provider `CFBundleVersion` so the host can silently replace a stale
    /// system extension after an app update.
    public let buildVersion: String?

    /// Creates a provider status acknowledgment payload.
    public init(
        running: Bool,
        policy: FilterPolicy,
        events: [LiveNetworkEvent],
        buildVersion: String? = nil
    ) {
        self.running = running
        self.policy = policy
        self.events = events
        self.buildVersion = buildVersion
    }
}
