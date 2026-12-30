import Darwin
import Darwin.bsm.libbsm
import Foundation

/// XPC service exposed by `FlareFilterProvider` on `<TEAMID>.dev.deiu.flare.filter`.
///
/// Payloads are JSON-encoded `Data` blobs so `NSXPCInterface` transfers only
/// `NSSecureCoding`-safe primitives while Swift code validates schemas strictly.
@objc(FlareFilterServiceProtocol)
public protocol FlareFilterServiceProtocol {
    /// Registers the connecting host app for live event pushes and replies with
    /// a JSON-encoded `ProviderStatusAck` (or an error string on rejection).
    func connectAndStatus(reply: @escaping (Data?, String?) -> Void)
}

/// XPC client callback protocol exported by the host app on its connection so
/// the provider can push matched events and status updates asynchronously.
@objc(FlareFilterClientProtocol)
public protocol FlareFilterClientProtocol {
    /// Delivers a single JSON-encoded `LiveNetworkEvent` as soon as a flow matches.
    func didObserveEvent(_ eventData: Data)

    /// Delivers a JSON-encoded `ProviderStatusAck` when the provider reloads its policy.
    func didUpdateStatus(_ statusData: Data)
}

/// Helpers for building XPC interfaces and encoding/decoding bounded wire payloads.
public enum FilterWire {
    /// Upper bound on an incoming event or status payload.
    public static let maxMessagePayloadBytes = 512 * 1024

    /// Builds the `NSXPCInterface` for `FlareFilterServiceProtocol`.
    public static func serviceInterface() -> NSXPCInterface {
        NSXPCInterface(with: FlareFilterServiceProtocol.self)
    }

    /// Builds the `NSXPCInterface` for `FlareFilterClientProtocol`.
    public static func clientInterface() -> NSXPCInterface {
        NSXPCInterface(with: FlareFilterClientProtocol.self)
    }

    /// Preserve subsecond order when a reconnect races several short attempts.
    public static func encode<T: Encodable>(_ value: T) throws -> Data {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .secondsSince1970
        return try encoder.encode(value)
    }

    /// Decodes a `Codable` wire payload, refusing payloads exceeding `maxBytes`.
    public static func decode<T: Decodable>(_ type: T.Type, from data: Data, maxBytes: Int = maxMessagePayloadBytes) throws -> T {
        guard data.count <= maxBytes else {
            throw WireError.payloadTooLarge
        }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .secondsSince1970
        return try decoder.decode(type, from: data)
    }

    /// Wire serialization errors returned when decoding malformed XPC messages.
    public enum WireError: Error, Equatable, Sendable {
        /// The incoming XPC payload exceeded the configured byte ceiling.
        case payloadTooLarge
    }
}

/// Process identity extracted synchronously from a flow's `audit_token_t`.
public struct AuditTokenIdentity: Equatable, Sendable {
    /// Effective POSIX user ID of the originating process.
    public let effectiveUID: UInt32
    /// Process ID of the originating process.
    public let pid: pid_t
    /// A missing executable name must not disable the IP rule for this user.
    public let executableName: String?

    /// Extracts UID, PID, and executable name from raw `sourceAppAuditToken` data.
    ///
    /// Uses in-kernel `libbsm` and `libproc` lookups only; never scans disk or
    /// waits on external processes.
    public static func inspect(auditTokenData: Data?) -> AuditTokenIdentity? {
        guard let data = auditTokenData,
              data.count == MemoryLayout<audit_token_t>.size else {
            return nil
        }

        var token = audit_token_t()
        _ = withUnsafeMutableBytes(of: &token) { dst in
            data.copyBytes(to: dst)
        }

        let uid = audit_token_to_euid(token)
        let pid = audit_token_to_pid(token)
        let executable = resolveExecutableName(token: &token)

        return AuditTokenIdentity(
            effectiveUID: uid,
            pid: pid,
            executableName: executable
        )
    }

    private static func resolveExecutableName(token: inout audit_token_t) -> String? {
        // A short-lived tool may have exited and its PID been reused by the
        // first write. Only accept a path for the exact process generation.
        var pathBuffer = [CChar](repeating: 0, count: 4096)
        guard proc_pidpath_audittoken(&token, &pathBuffer, UInt32(pathBuffer.count)) > 0 else { return nil }
        let bytes = pathBuffer.prefix { $0 != 0 }.map { UInt8(bitPattern: $0) }
        return String(decoding: bytes, as: UTF8.self).split(separator: "/").last.map(String.init)
    }
}
