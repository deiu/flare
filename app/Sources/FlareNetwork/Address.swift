import Darwin
import Foundation

/// Canonical IP address parsing and classification shared by the UI validator
/// and the synchronous provider decision path.
///
/// Dual-stack macOS sockets can present IPv4 peers as IPv4-mapped IPv6
/// addresses (`::ffff:a.b.c.d`). Normalizing both sides to canonical text
/// keeps loopback detection and exact IP matching consistent across AF_INET
/// and AF_INET6 flows.
public enum RemoteAddress {
    /// Parses a literal IPv4 or IPv6 address (with optional surrounding whitespace),
    /// normalizing IPv4-mapped IPv6 addresses to IPv4 and returning canonical text.
    ///
    /// Returns `nil` for hostnames, ports, CIDR ranges, zone identifiers, or
    /// malformed strings.
    public static func canonicalIP(_ raw: String) -> String? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !trimmed.contains("%") else { return nil }
        guard trimmed.utf8.allSatisfy({ $0 >= 0x20 && $0 <= 0x7E }) else { return nil }

        var v4 = in_addr()
        if inet_pton(AF_INET, trimmed, &v4) == 1 {
            return formatIPv4(v4)
        }

        var v6 = in6_addr()
        if inet_pton(AF_INET6, trimmed, &v6) == 1 {
            if let mappedV4 = extractIPv4Mapped(v6) {
                return formatIPv4(mappedV4)
            }
            return formatIPv6(v6)
        }

        return nil
    }

    /// Returns a canonical non-loopback, non-unspecified IP address suitable for
    /// a user-configured exact remote IP rule, or `nil` if rejected.
    ///
    /// Loopback addresses are rejected here because the filter always skips
    /// loopback traffic (`docs/NETWORK.md`), so saving one would never match.
    public static func canonicalWatchedAddress(_ raw: String) -> String? {
        guard let canonical = canonicalIP(raw) else { return nil }
        if isLoopbackIP(canonical) || isUnspecifiedIP(canonical) {
            return nil
        }
        return canonical
    }

    /// Returns true when `raw` parses as an IPv4 (`127.0.0.0/8`), IPv6 (`::1`),
    /// or IPv4-mapped IPv6 loopback address.
    public static func isLoopbackIP(_ raw: String) -> Bool {
        guard let canonical = canonicalIP(raw) else { return false }

        var v4 = in_addr()
        if inet_pton(AF_INET, canonical, &v4) == 1 {
            let hostOrder = UInt32(bigEndian: v4.s_addr)
            return (hostOrder & 0xFF00_0000) == 0x7F00_0000
        }

        var v6 = in6_addr()
        if inet_pton(AF_INET6, canonical, &v6) == 1 {
            let bytes = ipv6Bytes(v6)
            for i in 0..<15 where bytes[i] != 0 {
                return false
            }
            return bytes[15] == 1
        }

        return false
    }

    /// Returns true when `raw` parses as the IPv4 (`0.0.0.0`) or IPv6 (`::`)
    /// unspecified address.
    public static func isUnspecifiedIP(_ raw: String) -> Bool {
        guard let canonical = canonicalIP(raw) else { return false }

        var v4 = in_addr()
        if inet_pton(AF_INET, canonical, &v4) == 1 {
            return v4.s_addr == 0
        }

        var v6 = in6_addr()
        if inet_pton(AF_INET6, canonical, &v6) == 1 {
            return ipv6Bytes(v6).allSatisfy { $0 == 0 }
        }

        return false
    }

    /// Returns true when a DNS hostname refers to `localhost` or a subdomain
    /// under `.localhost` (RFC 6761).
    public static func isLoopbackHostname(_ raw: String) -> Bool {
        guard let normalized = normalizeHostname(raw) else { return false }
        return normalized == "localhost" || normalized.hasSuffix(".localhost")
    }

    /// Normalizes a DNS hostname to lowercase ASCII without a single trailing
    /// root dot, rejecting empty strings, whitespace, or empty labels (`..`).
    public static func normalizeHostname(_ raw: String) -> String? {
        var host = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !host.isEmpty else { return nil }
        if host.hasSuffix(".") {
            host.removeLast()
        }
        guard (1...253).contains(host.utf8.count) else { return nil }
        guard host.utf8.allSatisfy({ byte in
            (byte >= 0x30 && byte <= 0x39) || // 0-9
            (byte >= 0x41 && byte <= 0x5A) || // A-Z
            (byte >= 0x61 && byte <= 0x7A) || // a-z
            byte == 0x2D ||                   // -
            byte == 0x2E                      // .
        }) else {
            return nil
        }

        let lower = host.lowercased()
        let labels = lower.split(separator: ".", omittingEmptySubsequences: false)
        guard labels.allSatisfy({ (1...63).contains($0.utf8.count) && $0.first != "-" && $0.last != "-" }) else {
            return nil
        }
        return lower
    }

    /// Formats 4 raw IPv4 address bytes (network byte order) as canonical text.
    public static func canonicalIP(ipv4Bytes: Data) -> String? {
        guard ipv4Bytes.count == 4 else { return nil }
        var addr = in_addr()
        _ = withUnsafeMutableBytes(of: &addr) { dst in
            ipv4Bytes.copyBytes(to: dst)
        }
        return formatIPv4(addr)
    }

    /// Formats 16 raw IPv6 address bytes (network byte order) as canonical text,
    /// collapsing IPv4-mapped IPv6 addresses (`::ffff:a.b.c.d`) to IPv4.
    public static func canonicalIP(ipv6Bytes: Data) -> String? {
        guard ipv6Bytes.count == 16 else { return nil }
        var addr = in6_addr()
        _ = withUnsafeMutableBytes(of: &addr) { dst in
            ipv6Bytes.copyBytes(to: dst)
        }
        if let mappedV4 = extractIPv4Mapped(addr) {
            return formatIPv4(mappedV4)
        }
        return formatIPv6(addr)
    }

    private static func formatIPv4(_ addr: in_addr) -> String? {
        var copy = addr
        var buffer = [CChar](repeating: 0, count: Int(INET_ADDRSTRLEN))
        guard inet_ntop(AF_INET, &copy, &buffer, socklen_t(buffer.count)) != nil else {
            return nil
        }
        return stringFromCBuffer(buffer)
    }

    private static func formatIPv6(_ addr: in6_addr) -> String? {
        var copy = addr
        var buffer = [CChar](repeating: 0, count: Int(INET6_ADDRSTRLEN))
        guard inet_ntop(AF_INET6, &copy, &buffer, socklen_t(buffer.count)) != nil else {
            return nil
        }
        return stringFromCBuffer(buffer)
    }

    private static func stringFromCBuffer(_ buffer: [CChar]) -> String {
        let end = buffer.firstIndex(of: 0) ?? buffer.count
        let bytes = buffer[..<end].map { UInt8(bitPattern: $0) }
        return String(decoding: bytes, as: UTF8.self)
    }

    private static func extractIPv4Mapped(_ addr: in6_addr) -> in_addr? {
        let bytes = ipv6Bytes(addr)
        // RFC 4291 IPv4-mapped IPv6 prefix is ::ffff:0:0/96.
        for i in 0..<10 where bytes[i] != 0 {
            return nil
        }
        guard bytes[10] == 0xFF, bytes[11] == 0xFF else {
            return nil
        }
        let raw = (UInt32(bytes[12]) << 24) |
                  (UInt32(bytes[13]) << 16) |
                  (UInt32(bytes[14]) << 8) |
                  UInt32(bytes[15])
        return in_addr(s_addr: raw.bigEndian)
    }

    private static func ipv6Bytes(_ addr: in6_addr) -> [UInt8] {
        var copy = addr
        return withUnsafeBytes(of: &copy) { Array($0) }
    }
}
