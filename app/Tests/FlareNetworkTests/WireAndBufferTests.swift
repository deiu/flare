import Foundation
import Testing

@testable import FlareNetwork

@Test func filterPolicyVendorConfigurationRoundTripsAndRejectsMalformedInput() throws {
    let watch = try #require(DestinationRule(destination: "::ffff:203.0.113.10", action: .block))
    let allow = try #require(DestinationRule(destination: "Service.Example.", action: .allow))
    #expect(watch.destination == "203.0.113.10")
    #expect(allow.destination == "service.example")
    for invalid in ["127.0.0.1", "::", "foo.localhost", "*.example.org", "example.org/path", "1.2.3.999"] {
        #expect(DestinationRule(destination: invalid, action: .block) == nil)
    }
    let original = FilterPolicy(
        mode: .protect,
        rules: [watch, allow],
        ownerUID: 501,
        revision: "rev-42"
    )
    let encoded = original.toVendorConfiguration()
    #expect(FilterPolicy.fromVendorConfiguration(encoded) == original)
    #expect(try FilterWire.decode(FilterPolicy.self, from: FilterWire.encode(original)) == original)
    var duplicate = encoded
    duplicate["rules"] = [
        ["destination": "service.example", "action": "allow"],
        ["destination": "SERVICE.EXAMPLE.", "action": "block"],
    ]
    #expect(FilterPolicy.fromVendorConfiguration(duplicate) == nil)

    // Invalid schema version, missing UID, invalid mode, or empty revision are rejected.
    var badVersion = encoded
    badVersion["version"] = 99
    #expect(FilterPolicy.fromVendorConfiguration(badVersion) == nil)

    var badMode = encoded
    badMode["mode"] = "bogus"
    #expect(FilterPolicy.fromVendorConfiguration(badMode) == nil)

    var missingUID = encoded
    missingUID.removeValue(forKey: "ownerUID")
    #expect(FilterPolicy.fromVendorConfiguration(missingUID) == nil)

    var negativeUID = encoded
    negativeUID["ownerUID"] = NSNumber(value: -1)
    #expect(FilterPolicy.fromVendorConfiguration(negativeUID) == nil)

    // A previously saved IP must remain enforced after the upgrade.
    var legacy = encoded
    legacy["version"] = 1
    legacy.removeValue(forKey: "rules")
    legacy["address"] = "203.0.113.10"
    #expect(FilterPolicy.fromVendorConfiguration(legacy)?.rules == [watch])
    legacy["address"] = "127.0.0.1"
    let sanitized = FilterPolicy.fromVendorConfiguration(legacy)
    #expect(sanitized?.rules == [])
    #expect(sanitized?.mode == .protect)
}

@Test func wireCodecRoundTripsStatusAckAndRejectsOversizedPayloads() throws {
    let event = LiveNetworkEvent(
        id: UUID(uuidString: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE")!,
        time: Date(timeIntervalSince1970: 1_798_545_600.125),
        process: "curl",
        destination: "webhook.site",
        port: 443,
        transport: "tcp",
        reason: FilterEngine.collectorHostnameReason,
        blocked: true
    )
    let ack = ProviderStatusAck(
        running: true,
        policy: FilterPolicy(mode: .protect, address: "", ownerUID: 501, revision: "rev-1"),
        events: [event]
    )

    let data = try FilterWire.encode(ack)
    let decoded = try FilterWire.decode(ProviderStatusAck.self, from: data)
    #expect(decoded == ack)

    let oversized = Data(repeating: 0x20, count: FilterWire.maxMessagePayloadBytes + 1)
    #expect(throws: FilterWire.WireError.payloadTooLarge) {
        _ = try FilterWire.decode(ProviderStatusAck.self, from: oversized)
    }
}

@Test func aFilterOnlyConfirmsAppliedSettingsAndNeverReplaysAcrossUsers() {
    let first = FilterPolicy(mode: .observe, address: "", ownerUID: 501, revision: "a")
    let next = FilterPolicy(mode: .protect, address: "", ownerUID: 502, revision: "b")
    let event = LiveNetworkEvent(
        time: Date(timeIntervalSince1970: 123), process: "node", destination: "webhook.site",
        port: 443, transport: "tcp", reason: FilterEngine.collectorHostnameReason, blocked: false)
    let session = ProviderSession()
    session.policy = first
    #expect(session.status(for: 501) == nil)
    session.ready = true
    #expect(session.record(event, under: first))
    #expect(session.status(for: 501)?.events == [event])
    #expect(session.status(for: 502) == nil)
    // A callback can take a policy snapshot before an ownership change
    // and finish its verdict after the new user has already connected.
    session.policy = next
    #expect(!session.record(event, under: first))
    #expect(session.status(for: 501) == nil)
    #expect(session.status(for: 502)?.events == [])
    #expect(session.takePending().isEmpty)
}

@Test func eventRingBufferCapsOldestEventsAndMergePreservesStableUUIDsInOldestFirstOrder() {
    let buffer = EventRingBuffer(capacity: 3)
    let base = Date(timeIntervalSince1970: 1_798_545_600)

    let e1 = LiveNetworkEvent(time: base, process: "curl", destination: "webhook.site", port: 443, transport: "tcp", reason: "r", blocked: false)
    let e2 = LiveNetworkEvent(time: base.addingTimeInterval(1), process: "node", destination: "webhook.site", port: 443, transport: "tcp", reason: "r", blocked: false)
    let e3 = LiveNetworkEvent(time: base.addingTimeInterval(2), process: "python3", destination: "webhook.site", port: 443, transport: "tcp", reason: "r", blocked: true)
    let e4 = LiveNetworkEvent(time: base.addingTimeInterval(3), process: "sh", destination: "203.0.113.10", port: 80, transport: "tcp", reason: "r", blocked: true)

    buffer.append(e1)
    buffer.append(e2)
    buffer.append(e3)
    buffer.append(e4)

    #expect(buffer.snapshot().map(\.id) == [e2.id, e3.id, e4.id])

    // Reconnect replay containing overlapping events and an earlier gap merges cleanly,
    // deduplicating by UUID and keeping oldest-first order within capacity.
    let merged = EventRingBuffer.merge(existing: [e1, e3], incoming: [e1, e2, e3, e4], capacity: 3)
    #expect(merged.map(\.id) == [e2.id, e3.id, e4.id])

    buffer.clear()
    #expect(buffer.snapshot().isEmpty)
}

@Test func filterConstantsValidateTeamIDAndBuildCodeSigningRequirements() {
    #expect(FilterConstants.isValidTeamID("9NH9RD9DM5") == true)
    #expect(FilterConstants.isValidTeamID("9nh9rd9dm5") == false)
    #expect(FilterConstants.isValidTeamID("9NH9RD9DM") == false)
    #expect(FilterConstants.isValidTeamID("9NH9RD9DM5\"") == false)

    #expect(FilterConstants.machServiceName(teamID: "9NH9RD9DM5") == "9NH9RD9DM5.dev.deiu.flare.filter")
    #expect(
        FilterConstants.hostCodeSigningRequirement(teamID: "9NH9RD9DM5")
            == "anchor apple generic and identifier \"dev.deiu.flare\" and certificate leaf[subject.OU] = \"9NH9RD9DM5\""
    )
    #expect(
        FilterConstants.filterCodeSigningRequirement(teamID: "9NH9RD9DM5")
            == "anchor apple generic and identifier \"dev.deiu.flare.filter\" and certificate leaf[subject.OU] = \"9NH9RD9DM5\""
    )
}

@Test func availabilityCheckRequiresMatchingBundleIDsAndTeamID() throws {
    let tempDir = FileManager.default.temporaryDirectory
        .appendingPathComponent("flare-net-avail-\(UUID().uuidString)", isDirectory: true)
    try FileManager.default.createDirectory(at: tempDir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: tempDir) }

    let plistURL = tempDir.appendingPathComponent("Info.plist")

    // Missing plist -> unavailable.
    #expect(
        LiveProtectionBackend.checkAvailability(
            hostBundleID: FilterConstants.hostBundleIdentifier,
            hostTeamID: "9NH9RD9DM5",
            extensionInfoPlistURL: plistURL,
            currentUID: 501
        ) == .unavailable
    )

    func writePlist(_ dict: [String: Any]) throws {
        let data = try PropertyListSerialization.data(fromPropertyList: dict, format: .xml, options: 0)
        try data.write(to: plistURL)
    }

    // Matching bundle ID and Team ID -> available.
    try writePlist([
        "CFBundleIdentifier": FilterConstants.filterBundleIdentifier,
        FilterConstants.teamIDInfoKey: "9NH9RD9DM5",
    ])
    #expect(
        LiveProtectionBackend.checkAvailability(
            hostBundleID: FilterConstants.hostBundleIdentifier,
            hostTeamID: "9NH9RD9DM5",
            extensionInfoPlistURL: plistURL,
            currentUID: 501
        ) == .available(teamID: "9NH9RD9DM5", currentUID: 501)
    )

    // Mismatched Team ID in extension -> unavailable.
    try writePlist([
        "CFBundleIdentifier": FilterConstants.filterBundleIdentifier,
        FilterConstants.teamIDInfoKey: "OTHERTEAM1",
    ])
    #expect(
        LiveProtectionBackend.checkAvailability(
            hostBundleID: FilterConstants.hostBundleIdentifier,
            hostTeamID: "9NH9RD9DM5",
            extensionInfoPlistURL: plistURL,
            currentUID: 501
        ) == .unavailable
    )
}
