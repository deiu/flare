import Foundation
import Testing

@testable import FlareNetwork

private let ownerUID: UInt32 = 501
private let otherUID: UInt32 = 502
private let fixedTime = Date(timeIntervalSince1970: 1_798_545_600)
private let fixedID = UUID(uuidString: "11111111-2222-3333-4444-555555555555")!

private func policy(mode: ProtectionMode, address: String = "") -> FilterPolicy {
    FilterPolicy(mode: mode, address: address, ownerUID: ownerUID, revision: "rev-1")
}

private func flow(
    direction: FlowDirection = .outbound,
    transport: FlowTransport = .tcp,
    uid: UInt32? = ownerUID,
    process: String? = "curl",
    ip: String? = "198.51.100.10",
    host: String? = nil,
    port: UInt16 = 443
) -> FlowMetadata {
    FlowMetadata(
        direction: direction,
        transport: transport,
        userID: uid,
        executableName: process,
        remoteIP: ip,
        remoteHostname: host,
        remotePort: port
    )
}

@Test func filterEngineEvaluatesObserveDropAllowAndTransportsSynchronously() {
    let cases: [(
        name: String,
        flow: FlowMetadata,
        policy: FilterPolicy?,
        phase: FlowPhase,
        expectedKind: String,
        expectedBlocked: Bool?,
        expectedDestination: String?
    )] = [
        (
            "nil policy allows",
            flow(host: "webhook.site"),
            nil,
            .newFlow,
            "allow", nil, nil
        ),
        (
            "off mode allows matching collector",
            flow(host: "webhook.site"),
            policy(mode: .off),
            .newFlow,
            "allow", nil, nil
        ),
        (
            "observe TCP developer tool to collector reports without blocking",
            flow(transport: .tcp, process: "curl", host: "webhook.site", port: 443),
            policy(mode: .observe),
            .newFlow,
            "observe", false, "webhook.site"
        ),
        (
            "protect TCP developer tool to collector drops",
            flow(transport: .tcp, process: "/usr/bin/python3", host: "abc.interact.sh", port: 443),
            policy(mode: .protect),
            .newFlow,
            "drop", true, "abc.interact.sh"
        ),
        (
            "protect UDP developer tool to collector drops",
            flow(transport: .udp, process: "dig", host: "test.oast.live", port: 53),
            policy(mode: .protect),
            .newFlow,
            "drop", true, "test.oast.live"
        ),
        (
            "signed interpreter sh has no blanket exemption",
            flow(process: "sh", host: "sub.m.pipedream.net", port: 443),
            policy(mode: .protect),
            .newFlow,
            "drop", true, "sub.m.pipedream.net"
        ),
        (
            "versioned Python binary matches developer tool",
            flow(process: "python3.12", host: "WEBHOOK.SITE.", port: 443),
            policy(mode: .protect),
            .newFlow,
            "drop", true, "webhook.site"
        ),
        (
            "browser contacting collector is unrelated and allowed",
            flow(process: "Safari", host: "webhook.site", port: 443),
            policy(mode: .protect),
            .newFlow,
            "allow", nil, nil
        ),
        (
            "developer tool contacting normal host is allowed",
            flow(process: "curl", host: "api.github.com", port: 443),
            policy(mode: .protect),
            .newFlow,
            "allow", nil, nil
        ),
        (
            "CLI tool with no hostname and no watched IP is allowed at outboundData",
            flow(process: "curl", ip: "198.51.100.10", host: nil, port: 443),
            policy(mode: .protect),
            .outboundData,
            "allow", nil, nil
        ),
        (
            "non-TLS developer tool flows do not request a handshake",
            flow(process: "curl", ip: "198.51.100.10", host: nil, port: 80),
            policy(mode: .protect),
            .newFlow,
            "allow", nil, nil
        ),
        (
            "non-dev app with no hostname and no watched IP is allowed immediately at newFlow",
            flow(process: "Safari", ip: "198.51.100.10", host: nil, port: 443),
            policy(mode: .protect),
            .newFlow,
            "allow", nil, nil
        ),
        (
            "exact watched IP matches across non-dev apps without hostname",
            flow(transport: .tcp, process: "Safari", ip: "203.0.113.10", host: nil, port: 8443),
            policy(mode: .protect, address: "203.0.113.10"),
            .newFlow,
            "drop", true, "203.0.113.10"
        ),
        (
            "exact watched IP matches UDP flow in observe mode",
            flow(transport: .udp, process: "nc", ip: "203.0.113.10", host: nil, port: 9999),
            policy(mode: .observe, address: "203.0.113.10"),
            .newFlow,
            "observe", false, "203.0.113.10"
        ),
        (
            "IPv4-mapped IPv6 remote endpoint matches IPv4 watched address",
            flow(process: "curl", ip: "::ffff:203.0.113.10", host: nil, port: 80),
            policy(mode: .protect, address: "203.0.113.10"),
            .newFlow,
            "drop", true, "203.0.113.10"
        ),
        (
            "non-matching IP when watched IP is set is allowed",
            flow(process: "Safari", ip: "203.0.113.11", host: nil, port: 443),
            policy(mode: .protect, address: "203.0.113.10"),
            .newFlow,
            "allow", nil, nil
        ),
        (
            "inbound traffic is skipped",
            flow(direction: .inbound, ip: "203.0.113.10", host: "webhook.site"),
            policy(mode: .protect, address: "203.0.113.10"),
            .newFlow,
            "allow", nil, nil
        ),
        (
            "non-TCP/UDP transport is skipped",
            flow(transport: .other, ip: "203.0.113.10", host: "webhook.site"),
            policy(mode: .protect, address: "203.0.113.10"),
            .newFlow,
            "allow", nil, nil
        ),
    ]

    for row in cases {
        let result = FilterEngine.evaluate(
            flow: row.flow,
            policy: row.policy,
            phase: row.phase,
            now: fixedTime,
            eventID: fixedID
        )
        switch (row.expectedKind, result) {
        case ("allow", .allow):
            break
        case ("observe", .observe(let event)):
            #expect(event.blocked == row.expectedBlocked, "row: \(row.name)")
            #expect(event.destination == row.expectedDestination, "row: \(row.name)")
            #expect(event.id == fixedID, "row: \(row.name)")
            #expect(event.transport == row.flow.transport.rawValue, "row: \(row.name)")
        case ("drop", .drop(let event)):
            #expect(event.blocked == row.expectedBlocked, "row: \(row.name)")
            #expect(event.destination == row.expectedDestination, "row: \(row.name)")
            #expect(event.id == fixedID, "row: \(row.name)")
            #expect(event.transport == row.flow.transport.rawValue, "row: \(row.name)")
        default:
            Issue.record("row '\(row.name)' expected \(row.expectedKind), got \(result)")
        }
    }
}

@Test func collectorHostMatchingEnforcesDNSLabelBoundaries() {
    let cases: [(host: String, matches: Bool)] = [
        ("webhook.site", true),
        ("abc.webhook.site", true),
        ("deep.sub.webhook.site.", true),
        ("WEBHOOK.SITE", true),
        ("notwebhook.site", false),
        ("evil-webhook.site", false),
        ("webhook.site.evil.com", false),
        ("mywebhook.site", false),
        ("pipedream.net", false),
        ("m.pipedream.net", true),
        ("en123.m.pipedream.net", true),
        ("notm.pipedream.net", false),
        ("bad..webhook.site", false),
        ("", false),
    ]

    let protect = policy(mode: .protect)
    for row in cases {
        #expect(
            (CollectorDomains.matchedCollector(for: row.host) != nil) == row.matches,
            "collector match mismatch for '\(row.host)'"
        )
        let decision = FilterEngine.evaluate(
            flow: flow(process: "curl", host: row.host),
            policy: protect,
            phase: .outboundData,
            now: fixedTime,
            eventID: fixedID
        )
        if row.matches {
            guard case .drop = decision else {
                Issue.record("Expected drop for collector host '\(row.host)', got \(decision)")
                continue
            }
        } else {
            #expect(decision == .allow, "Expected allow for non-collector host '\(row.host)'")
        }
    }
}

@Test func filterEngineDefersMissingMetadataAtNewFlowAndResolvesOnFirstOutboundData() {
    let protectWithIP = policy(mode: .protect, address: "203.0.113.55")

    // Unconnected UDP flow arrives with no endpoint at handleNewFlow.
    let initialMissing = flow(transport: .udp, process: "nc", ip: nil, host: nil, port: 0)
    #expect(
        FilterEngine.evaluate(flow: initialMissing, policy: protectWithIP, phase: .newFlow) == .needOutboundData
    )

    // When macOS fills in the watched IP before the first outbound byte, drop it.
    let resolvedMatch = flow(transport: .udp, process: "nc", ip: "203.0.113.55", host: nil, port: 5353)
    let dropDecision = FilterEngine.evaluate(
        flow: resolvedMatch,
        policy: protectWithIP,
        phase: .outboundData,
        now: fixedTime,
        eventID: fixedID
    )
    guard case .drop(let event) = dropDecision else {
        Issue.record("Expected drop once endpoint resolved, got \(dropDecision)")
        return
    }
    #expect(event.destination == "203.0.113.55")
    #expect(event.transport == "udp")
    #expect(event.port == 5353)

    // If destination is still missing at outboundData, fail open and allow.
    #expect(
        FilterEngine.evaluate(flow: initialMissing, policy: protectWithIP, phase: .outboundData) == .allow
    )

    // When a watched IP rule is active and only a non-collector hostname is known
    // at handleNewFlow, wait for first outbound data to inspect the resolved IP.
    let hostOnly = flow(transport: .tcp, process: "Safari", ip: nil, host: "test.local", port: 443)
    #expect(
        FilterEngine.evaluate(flow: hostOnly, policy: protectWithIP, phase: .newFlow) == .needOutboundData
    )

    // Without a watched IP rule, a non-collector hostname resolves immediately without peeking.
    let protectNoIP = policy(mode: .protect, address: "")
    #expect(
        FilterEngine.evaluate(flow: hostOnly, policy: protectNoIP, phase: .newFlow) == .allow
    )
}

@Test func filterEngineEnforcesUserIsolationAndSkipsLoopback() {
    let protect = policy(mode: .protect, address: "203.0.113.10")

    // Another user, root, and missing audit token are never matched or deferred.
    for uid in [otherUID as UInt32?, 0 as UInt32?, nil] {
        let matchedTarget = flow(uid: uid, process: "curl", ip: "203.0.113.10", host: "webhook.site")
        #expect(FilterEngine.evaluate(flow: matchedTarget, policy: protect, phase: .newFlow) == .allow)

        let missingTarget = flow(uid: uid, process: "curl", ip: nil, host: nil, port: 0)
        #expect(FilterEngine.evaluate(flow: missingTarget, policy: protect, phase: .newFlow) == .allow)
    }

    // Loopback destinations (IPv4, IPv6, IPv4-mapped IPv6, localhost) are always skipped.
    let loopbackFlows = [
        flow(process: "curl", ip: "127.0.0.1", host: "webhook.site"),
        flow(process: "curl", ip: "127.0.1.9", host: "webhook.site"),
        flow(process: "curl", ip: "::1", host: "webhook.site"),
        flow(process: "curl", ip: "::ffff:127.0.0.1", host: "webhook.site"),
        flow(process: "curl", ip: nil, host: "localhost"),
        flow(process: "curl", ip: nil, host: "dev.localhost."),
    ]
    for candidate in loopbackFlows {
        #expect(FilterEngine.evaluate(flow: candidate, policy: protect, phase: .newFlow) == .allow)
    }
}

@Test func removingWatchedIPRuleStopsMatchingImmediately() {
    let targetFlow = flow(process: "Safari", ip: "203.0.113.10", host: nil, port: 443)

    let withRule = policy(mode: .protect, address: "203.0.113.10")
    guard case .drop = FilterEngine.evaluate(flow: targetFlow, policy: withRule, phase: .newFlow) else {
        Issue.record("Expected drop while watched IP rule is active")
        return
    }

    let afterRemoval = policy(mode: .protect, address: "")
    #expect(FilterEngine.evaluate(flow: targetFlow, policy: afterRemoval, phase: .newFlow) == .allow)
}
