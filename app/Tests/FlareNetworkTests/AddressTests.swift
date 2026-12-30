import Foundation
import Testing

@testable import FlareNetwork

@Test func validAddressAcceptsNonLoopbackIPsAndRejectsInvalidLoopbackAndNonLiterals() {
    let cases: [(name: String, input: String, valid: Bool, canonical: String?)] = [
        ("public IPv4", "203.0.113.10", true, "203.0.113.10"),
        ("private LAN IPv4", "192.168.1.50", true, "192.168.1.50"),
        ("IPv4 with surrounding whitespace", "  10.0.0.5 \n", true, "10.0.0.5"),
        ("IPv6 uncompressed canonicalizes", "2001:0db8:0000:0000:0000:0000:0000:0001", true, "2001:db8::1"),
        ("IPv4-mapped IPv6 normalizes to IPv4", "::ffff:203.0.113.42", true, "203.0.113.42"),
        ("empty string", "", false, nil),
        ("whitespace only", "   ", false, nil),
        ("IPv4 loopback 127.0.0.1", "127.0.0.1", false, nil),
        ("IPv4 loopback subnet 127.0.1.5", "127.0.1.5", false, nil),
        ("IPv6 loopback", "::1", false, nil),
        ("IPv4-mapped IPv6 loopback", "::ffff:127.0.0.1", false, nil),
        ("IPv4 unspecified", "0.0.0.0", false, nil),
        ("IPv6 unspecified", "::", false, nil),
        ("hostname rejected", "webhook.site", false, nil),
        ("IP with port rejected", "203.0.113.10:443", false, nil),
        ("CIDR block rejected", "203.0.113.0/24", false, nil),
        ("IPv6 with zone id rejected", "fe80::1%en0", false, nil),
        ("malformed octet rejected", "203.0.113.999", false, nil),
    ]

    for row in cases {
        #expect(
            (DestinationRule(destination: row.input, action: .block)?.isAddress == true) == row.valid,
            "row: \(row.name)"
        )
        #expect(
            RemoteAddress.canonicalWatchedAddress(row.input) == row.canonical,
            "row: \(row.name)"
        )
    }
}

@Test func rawByteIPFormattingNormalizesIPv4AndIPv4MappedIPv6() {
    let v4 = Data([203, 0, 113, 7])
    #expect(RemoteAddress.canonicalIP(ipv4Bytes: v4) == "203.0.113.7")
    #expect(RemoteAddress.canonicalIP(ipv4Bytes: Data([1, 2])) == nil)

    // ::ffff:192.0.2.9 should collapse to 192.0.2.9 so dual-stack sockets match IPv4 rules.
    let mapped = Data([0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xFF, 0xFF, 192, 0, 2, 9])
    #expect(RemoteAddress.canonicalIP(ipv6Bytes: mapped) == "192.0.2.9")

    // Pure IPv6 2001:db8::1 stays IPv6.
    let v6 = Data([0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1])
    #expect(RemoteAddress.canonicalIP(ipv6Bytes: v6) == "2001:db8::1")
}
