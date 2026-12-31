import Foundation
import Testing

@testable import FlareNetwork

private let ownerUID: UInt32 = 501
private let otherUID: UInt32 = 502
private let fixedTime = Date(timeIntervalSince1970: 1_798_545_600)
private let fixedID = UUID(uuidString: "11111111-2222-3333-4444-555555555555")!

private func policy(mode: ProtectionMode, rules: [DestinationRule] = []) -> FilterPolicy {
    FilterPolicy(mode: mode, rules: rules, ownerUID: ownerUID, revision: "rev-1")
}

private func policy(mode: ProtectionMode, address: String) -> FilterPolicy {
    policy(mode: mode, rules: [DestinationRule(destination: address, action: .block)!])
}

private func flow(
    direction: FlowDirection = .outbound,
    transport: FlowTransport = .tcp,
    uid: UInt32? = ownerUID,
    process: String? = "curl",
    ip: String? = "198.51.100.10",
    host: String? = nil,
    port: UInt16 = 443,
    openedDirectly: Bool = true
) -> FlowMetadata {
    FlowMetadata(
        direction: direction,
        transport: transport,
        userID: uid,
        executableName: process,
        remoteIP: ip,
        remoteHostname: host,
        remotePort: port,
        openedDirectly: openedDirectly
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
            "an interpreter contacting a webhook needs review only",
            flow(transport: .tcp, process: "/usr/bin/python3", host: "abc.interact.sh", port: 443),
            policy(mode: .protect),
            .newFlow,
            "observe", false, "abc.interact.sh"
        ),
        (
            "a network utility contacting a test service needs review only",
            flow(transport: .udp, process: "dig", host: "test.oast.live", port: 53),
            policy(mode: .protect),
            .newFlow,
            "observe", false, "test.oast.live"
        ),
        (
            "signed interpreter sh has no blanket exemption",
            flow(process: "sh", host: "sub.m.pipedream.net", port: 443),
            policy(mode: .protect),
            .newFlow,
            "observe", false, "sub.m.pipedream.net"
        ),
        (
            "versioned Python binary matches developer tool",
            flow(process: "python3.12", host: "WEBHOOK.SITE.", port: 443),
            policy(mode: .protect),
            .newFlow,
            "observe", false, "webhook.site"
        ),
        (
            "a build tool contacting a webhook is blocked in Protect",
            flow(process: "/usr/bin/make", host: "HOOK.webhook.site."),
            policy(mode: .protect),
            .newFlow,
            "drop", true, "hook.webhook.site"
        ),
        (
            "a package manager contacting a webhook is reported in Observe",
            flow(process: "npm", host: "HOOK.webhook.site."),
            policy(mode: .observe),
            .newFlow,
            "observe", false, "hook.webhook.site"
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
            "an external IP alone is reviewable after the hostname check",
            flow(process: "curl", ip: "198.51.100.10", host: nil, port: 443),
            policy(mode: .protect),
            .outboundData,
            "observe", false, "198.51.100.10"
        ),
        (
            "non-TLS developer tool flows do not request a handshake",
            flow(process: "curl", ip: "198.51.100.10", host: nil, port: 80),
            policy(mode: .protect),
            .newFlow,
            "observe", false, "198.51.100.10"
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
            flow: flow(process: "cargo", host: row.host),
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
            if case .drop = decision {
                Issue.record("Non-collector host '\(row.host)' must not trigger an automatic block")
            }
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
    let protectNoIP = policy(mode: .protect)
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

    let afterRemoval = policy(mode: .protect)
    #expect(FilterEngine.evaluate(flow: targetFlow, policy: afterRemoval, phase: .newFlow) == .allow)
}

@Test func exactRulesCoverAllAppsAndBlocksWinBeforeAnyBytesPass() {
    let blockHost = DestinationRule(destination: "Hook.Webhook.Site.", action: .block)!
    let allowHost = DestinationRule(destination: "hook.webhook.site", action: .allow)!
    let blockIP = DestinationRule(destination: "198.51.100.10", action: .block)!
    let allowIP = DestinationRule(destination: "::ffff:198.51.100.10", action: .allow)!
    let browser = flow(process: "Safari", host: "HOOK.Webhook.site.")
    let package = flow(process: "npm", host: "hook.webhook.site")
    let rows: [(name: String, flow: FlowMetadata, rules: [DestinationRule], phase: FlowPhase, block: String?)] = [
        ("browser", browser, [blockHost], .newFlow, blockHost.destination),
        ("no process name", flow(process: nil, host: blockHost.destination), [blockHost], .newFlow, blockHost.destination),
        ("no wildcard", flow(process: "Safari", host: "x.hook.webhook.site"), [blockHost], .newFlow, nil),
        ("hostname wins over IP allow", package, [allowIP, blockHost], .newFlow, blockHost.destination),
        ("IP wins over hostname allow", package, [allowHost, blockIP], .newFlow, blockIP.destination),
        ("allow by IP", package, [allowIP], .newFlow, nil),
        ("allow by name", package, [allowHost], .newFlow, nil),
        ("removed block", browser, [], .newFlow, nil),
        ("registry block", flow(host: "registry.npmjs.org"),
         [DestinationRule(destination: "registry.npmjs.org", action: .block)!], .newFlow, "registry.npmjs.org"),
        ("IPv6 endpoint", flow(ip: "2001:db8::1", port: 80),
         [DestinationRule(destination: "2001:0db8::1", action: .block)!], .newFlow, "2001:db8::1"),
        ("UDP first write", flow(transport: .udp, process: "Safari", ip: nil, host: blockHost.destination, port: 53),
         [blockHost], .outboundData, blockHost.destination),
    ]
    for row in rows {
        for mode in [ProtectionMode.observe, .protect] {
            let decision = FilterEngine.evaluate(flow: row.flow, policy: policy(mode: mode, rules: row.rules), phase: row.phase)
            switch (mode, row.block, decision) {
            case (_, nil, .allow):
                break
            case (.observe, let destination?, .observe(let event)), (.protect, let destination?, .drop(let event)):
                #expect(event.destination == destination, "row: \(row.name)")
                #expect(event.blocked == (mode == .protect), "row: \(row.name)")
            default:
                Issue.record("\(row.name), \(mode): \(decision)")
            }
        }
    }

    let unresolved = flow(process: "npm", ip: nil, host: allowHost.destination)
    let withIPBlock = policy(mode: .protect, rules: [allowHost, blockIP])
    #expect(FilterEngine.evaluate(flow: unresolved, policy: withIPBlock, phase: .newFlow) == .needOutboundData)
    guard case .drop = FilterEngine.evaluate(flow: package, policy: withIPBlock, phase: .outboundData) else {
        Issue.record("The resolved IP block lost to a hostname allow")
        return
    }
}

@Test func newDestinationsAreReviewedOncePerToolAndOwnerAcrossRuleEdits() throws {
    let session = ProviderSession()
    session.policy = policy(mode: .protect)
    session.ready = true
    let engine = try #require(session.activeEngine)
    let first = flow(process: "/usr/bin/node", host: "Build.Example.")
    let repeatFlow = flow(transport: .udp, process: "node", ip: "192.0.2.11", host: "build.example", port: 1234)
    #expect(engine.evaluate(flow: flow(uid: otherUID, process: "node", host: "build.example"), phase: .newFlow) == .allow)
    guard case .observe(let event) = engine.evaluate(flow: first, phase: .newFlow, now: fixedTime) else {
        Issue.record("The first external destination was not reported")
        return
    }
    #expect(!event.blocked)
    #expect(event.destination == "build.example")
    #expect(event.process == "node")
    #expect(event.reason.isEmpty)
    let later = fixedTime.addingTimeInterval(30)
    guard case .observe(let update) = engine.evaluate(flow: repeatFlow, phase: .newFlow, now: later) else {
        Issue.record("A repeat must update the existing observation")
        return
    }
    #expect(update.id == event.id)
    #expect(update.attemptCount == 2)
    #expect(update.time == later)
    #expect(update.port == repeatFlow.remotePort)
    #expect(session.record(event, under: engine.policy))
    #expect(!session.record(update, under: engine.policy))
    #expect(!session.record(event, under: engine.policy))
    #expect(session.takePending() == [update])
    #expect(try FilterWire.decode(LiveNetworkEvent.self, from: FilterWire.encode(update)) == update)
    #expect(session.status(for: ownerUID)?.events == [update])
    #expect(EventRingBuffer.merge(existing: [event], incoming: [update, event]) == [update])
    #expect(EventRingBuffer.merge(existing: [update], incoming: [event]) == [update])

    let package = flow(process: "npm", host: "build.example")
    guard case .observe(let packageEvent) = engine.evaluate(flow: package, phase: .newFlow) else {
        Issue.record("An interpreter's history hid a new destination for a package manager")
        return
    }
    #expect(!packageEvent.blocked)
    let webhook = flow(process: "node", host: "webhook.site")
    guard case .observe(let unusual) = engine.evaluate(flow: webhook, phase: .newFlow) else {
        Issue.record("A webhook alone must not cause a drop")
        return
    }
    #expect(unusual.reason != event.reason)
    guard case .observe(let repeated) = engine.evaluate(flow: webhook, phase: .newFlow) else {
        Issue.record("A webhook repeat must update the original report")
        return
    }
    #expect(repeated.id == unusual.id)

    let block = DestinationRule(destination: "build.example", action: .block)!
    session.policy = policy(mode: .protect, rules: [block])
    let updated = try #require(session.activeEngine)
    guard case .drop = updated.evaluate(flow: first, phase: .newFlow) else {
        Issue.record("A prior observation hid an explicit block")
        return
    }
    session.policy = policy(mode: .observe)
    guard case .observe(let resumed) = session.activeEngine?.evaluate(flow: first, phase: .newFlow) else {
        Issue.record("An edit must not lose the original observation")
        return
    }
    #expect(resumed.id == event.id)
    #expect(resumed.attemptCount == 3)

    session.policy = FilterPolicy(mode: .observe, ownerUID: otherUID, revision: "other")
    let other = flow(uid: otherUID, process: "node", host: "build.example")
    guard case .observe = session.activeEngine?.evaluate(flow: other, phase: .newFlow) else {
        Issue.record("The new owner inherited the prior owner's history")
        return
    }
    session.policy = policy(mode: .protect)
    guard case .observe = session.activeEngine?.evaluate(flow: first, phase: .newFlow) else {
        Issue.record("The old history survived an owner change")
        return
    }
}

@Test func onlyExternalDeveloperTrafficEntersHistoryAndRepeatedBlocksStillApply() {
    let engine = FilterEngine(policy: policy(mode: .protect))
    let quiet: [(name: String, flow: FlowMetadata)] = [
        ("unrelated app", flow(process: "Safari", host: "first.example")),
        ("missing tool", flow(process: nil, host: "first.example")),
        ("missing endpoint", flow(ip: nil, host: nil)),
        ("missing port", flow(host: "first.example", port: 0)),
        ("common registry", flow(process: "npm", host: "REGISTRY.NPMJS.ORG.")),
        ("package files", flow(process: "pip3", host: "files.pythonhosted.org")),
        ("local hostname", flow(ip: nil, host: "build.local")),
        ("unqualified hostname", flow(ip: nil, host: "printer")),
        ("LAN destination", flow(ip: "192.168.2.1", host: "build.example")),
        ("mapped private address", flow(ip: "::ffff:172.16.10.1")),
        ("link-local", flow(ip: "169.254.2.3")),
        ("carrier NAT", flow(ip: "100.100.2.3")),
        ("unspecified IPv6", flow(ip: "::")),
        ("unique local", flow(ip: "fd00::1234")),
        ("link-local IPv6", flow(ip: "fe80::1")),
        ("multicast", flow(ip: "ff02::fb")),
    ]
    for row in quiet {
        #expect(engine.evaluate(flow: row.flow, phase: .outboundData) == .allow, "row: \(row.name)")
    }
    for host in ["first.example", "build.example", "a.registry.npmjs.org", "registry.npmjs.org.example"] {
        guard case .observe(let event) = engine.evaluate(flow: flow(host: host), phase: .newFlow) else {
            Issue.record("An unfamiliar host was missed or blocked: \(host)")
            continue
        }
        #expect(event.destination == host)
        #expect(!event.blocked)
    }
    let strong = flow(process: "cargo", host: "webhook.site")
    let delegated = flow(process: "cargo", host: "webhook.site", openedDirectly: false)
    guard case .observe = engine.evaluate(flow: delegated, phase: .newFlow) else {
        Issue.record("A delegated connection is not evidence of direct contact")
        return
    }
    for _ in 0..<2 {
        guard case .drop(let event) = engine.evaluate(flow: strong, phase: .newFlow) else {
            Issue.record("History must never turn a blocked retry into an allow")
            return
        }
        #expect(event.blocked)
    }
}

@Test func simultaneousFirstSightingsReportOnceAndEvictionAllowsReviewAgain() async {
    let engine = FilterEngine(policy: policy(mode: .observe), detector: DestinationDetector(capacity: 2))
    let target = flow(host: "first.example")
    let reports = await withTaskGroup(of: FilterDecision.self) { group in
        for _ in 0..<16 {
            group.addTask { engine.evaluate(flow: target, phase: .newFlow) }
        }
        var observations: [LiveNetworkEvent] = []
        for await decision in group {
            if case .observe(let event) = decision { observations.append(event) }
        }
        return observations
    }
    #expect(reports.count == 16)
    #expect(Set(reports.map(\.id)).count == 1)
    #expect(EventRingBuffer.merge(existing: [], incoming: reports).first?.attemptCount == 16)
    for host in ["second.example", "third.example", "first.example"] {
        guard case .observe = engine.evaluate(flow: flow(host: host), phase: .newFlow) else {
            Issue.record("Expected a new or evicted destination to be reported: \(host)")
            return
        }
    }
}
