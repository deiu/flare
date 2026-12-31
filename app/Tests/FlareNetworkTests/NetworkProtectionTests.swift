import Combine
import Foundation
import os
import Testing

@testable import FlareNetwork

/// Deterministic fake backend so `NetworkProtection` state transitions run with
/// zero sleeps and no macOS NetworkExtension / SystemExtension side effects.
private final class FakeProtectionBackend: ProtectionBackend, @unchecked Sendable {
    private let lock = NSLock()

    var currentAvailability: ProtectionAvailability = .available(teamID: "9NH9RD9DM5", currentUID: 501)
    var savedPreferences = SavedFilterPreferences(isEnabled: false, providerBundleID: nil, policy: nil)
    var loadError: Error?
    var saveError: Error?
    var activationBehavior: (@Sendable (@escaping @Sendable () -> Void) async throws -> ExtensionActivationResult)?
    var connectBehavior: (@Sendable (String) async throws -> ProviderStatusAck)?

    private(set) var callbacks: ProtectionBackendCallbacks?
    private(set) var availabilityCalls = 0
    private(set) var loadCalls = 0
    private(set) var saveCalls: [(policy: FilterPolicy, enabled: Bool)] = []
    private(set) var activationCalls = 0
    private(set) var disconnectCalls = 0
    private(set) var observeConfigCalls = 0

    func availability() -> ProtectionAvailability {
        lock.lock()
        availabilityCalls += 1
        let value = currentAvailability
        lock.unlock()
        return value
    }

    func setCallbacks(_ callbacks: ProtectionBackendCallbacks) {
        lock.lock()
        self.callbacks = callbacks
        lock.unlock()
    }

    func startObservingConfigurationChanges() {
        lock.lock()
        observeConfigCalls += 1
        lock.unlock()
    }

    func loadPreferences() async throws -> SavedFilterPreferences {
        let (error, prefs) = lock.withLock { () -> (Error?, SavedFilterPreferences) in
            loadCalls += 1
            return (loadError, savedPreferences)
        }
        if let error { throw error }
        return prefs
    }

    func savePreferences(policy: FilterPolicy, enabled: Bool) async throws {
        let error: Error? = lock.withLock {
            saveCalls.append((policy, enabled))
            if saveError == nil {
                savedPreferences = SavedFilterPreferences(
                    isEnabled: enabled,
                    providerBundleID: FilterConstants.filterBundleIdentifier,
                    policy: policy
                )
            }
            return saveError
        }
        if let error { throw error }
    }

    func activateExtension(
        onApprovalNeeded: @escaping @Sendable () -> Void
    ) async throws -> ExtensionActivationResult {
        let behavior = lock.withLock { () -> (@Sendable (@escaping @Sendable () -> Void) async throws -> ExtensionActivationResult)? in
            activationCalls += 1
            return activationBehavior
        }
        if let behavior {
            return try await behavior(onApprovalNeeded)
        }
        return .completed
    }

    func connectAndStatus(teamID: String) async throws -> ProviderStatusAck {
        let (behavior, prefs) = lock.withLock { (connectBehavior, savedPreferences) }
        if let behavior {
            return try await behavior(teamID)
        }
        guard prefs.isEnabled, let policy = prefs.policy else {
            throw ProtectionBackendError(message: "provider offline")
        }
        return ProviderStatusAck(running: true, policy: policy, events: [])
    }

    func disconnectXPC() {
        lock.lock()
        disconnectCalls += 1
        lock.unlock()
    }

    func snapshotCounts() -> (availability: Int, load: Int, activation: Int, disconnect: Int, saves: [(policy: FilterPolicy, enabled: Bool)]) {
        lock.lock()
        let res = (availabilityCalls, loadCalls, activationCalls, disconnectCalls, saveCalls)
        lock.unlock()
        return res
    }
}

/// Deterministic latch allowing tests to pause and resume async transitions
/// without real timers or sleeps.
private actor AsyncGate {
    private var waiting: [CheckedContinuation<Void, Never>] = []
    private var opened = false

    func wait() async {
        if opened { return }
        await withCheckedContinuation { continuation in
            waiting.append(continuation)
        }
    }

    func open() {
        opened = true
        let list = waiting
        waiting.removeAll()
        for item in list {
            item.resume()
        }
    }
}

@MainActor
private func waitUntil(
    maxTurns: Int = 200,
    _ predicate: @MainActor () -> Bool
) async {
    for _ in 0..<maxTurns {
        if predicate() { return }
        await Task.yield()
    }
}

@MainActor
@Test func initHasNoSideEffectsAndUnavailableBuildStaysUnavailable() {
    let backend = FakeProtectionBackend()
    backend.currentAvailability = .unavailable

    let controller = NetworkProtection(
        backend: backend,
        confirmRetryDelays: [],
        reconnectDelays: [],
        sleep: { _ in }
    )

    // Init performs no backend queries or side effects.
    let beforeStart = backend.snapshotCounts()
    #expect(beforeStart.availability == 0)
    #expect(beforeStart.load == 0)
    #expect(beforeStart.activation == 0)
    #expect(controller.state == .off)
    #expect(controller.events.isEmpty)
    #expect(controller.rules.isEmpty)

    controller.start()
    #expect(controller.state == .unavailable)

    controller.setMode(.protect)
    #expect(controller.state == .unavailable)

    let afterCalls = backend.snapshotCounts()
    #expect(afterCalls.load == 0)
    #expect(afterCalls.activation == 0)
    #expect(afterCalls.saves.isEmpty)
}

@MainActor
@Test func startRestoresSavedPolicyOnlyAfterLiveProviderAckAndNeverAutoApproves() async {
    let backend = FakeProtectionBackend()
    let saved = FilterPolicy(mode: .protect, address: "203.0.113.10", ownerUID: 501, revision: "rev-saved")
    backend.savedPreferences = SavedFilterPreferences(
        isEnabled: true,
        providerBundleID: FilterConstants.filterBundleIdentifier,
        policy: saved
    )

    let gate = AsyncGate()
    let replayedEvent = LiveNetworkEvent(
        id: UUID(uuidString: "11111111-1111-1111-1111-111111111111")!,
        time: Date(timeIntervalSince1970: 1_798_545_600),
        process: "curl",
        destination: "203.0.113.10",
        port: 443,
        transport: "tcp",
        reason: FilterEngine.watchedIPReason,
        blocked: true
    )
    backend.connectBehavior = { _ in
        await gate.wait()
        return ProviderStatusAck(running: true, policy: saved, events: [replayedEvent])
    }

    let controller = NetworkProtection(
        backend: backend,
        confirmRetryDelays: [],
        reconnectDelays: [],
        sleep: { _ in }
    )

    controller.start()
    await waitUntil { controller.state == .starting }

    // Saved prefs alone must NEVER claim live protection before provider ack.
    #expect(controller.state == .starting)
    #expect(controller.rules == saved.rules)
    #expect(backend.snapshotCounts().activation == 0)

    await gate.open()
    await waitUntil { controller.state == .protecting }

    #expect(controller.state == .protecting)
    #expect(controller.events == [replayedEvent])
    #expect(backend.snapshotCounts().activation == 0)

    // A running provider can change owners or policy. Neither a cached
    // badge nor another user's replay should survive as a live confirmation.
    let other = FilterPolicy(mode: .observe, address: "", ownerUID: 502, revision: "different")
    let unrelated = LiveNetworkEvent(
        time: replayedEvent.time, process: "node", destination: "192.0.2.1", port: 443,
        transport: "tcp", reason: FilterEngine.watchedIPReason, blocked: false)
    backend.callbacks?.onStatusUpdate(ProviderStatusAck(running: true, policy: other, events: [unrelated]))
    #expect(controller.events == [replayedEvent])
    #expect(controller.state == .interrupted)
}

@MainActor
@Test func startReportsInterruptedWhenPreferencesEnabledButProviderDoesNotAck() async {
    let backend = FakeProtectionBackend()
    let saved = FilterPolicy(mode: .observe, address: "", ownerUID: 501, revision: "rev-1")
    backend.savedPreferences = SavedFilterPreferences(
        isEnabled: true,
        providerBundleID: FilterConstants.filterBundleIdentifier,
        policy: saved
    )
    backend.connectBehavior = { _ in
        throw ProtectionBackendError(message: "unreachable")
    }

    let controller = NetworkProtection(
        backend: backend,
        confirmRetryDelays: [],
        reconnectDelays: [],
        sleep: { _ in }
    )

    controller.start()
    await waitUntil { controller.state == .interrupted }

    #expect(controller.state == .interrupted)
    #expect(backend.snapshotCounts().activation == 0)
}

@MainActor
@Test func setModeHandlesApprovalSavesPolicyAndConfirmsLiveAck() async {
    let backend = FakeProtectionBackend()
    let approvalGate = AsyncGate()

    backend.activationBehavior = { onApprovalNeeded in
        onApprovalNeeded()
        await approvalGate.wait()
        return .completed
    }
    let controller = NetworkProtection(
        backend: backend,
        confirmRetryDelays: [],
        reconnectDelays: [],
        sleep: { _ in },
        makeRevision: { "rev-fixed" }
    )
    var steps: [ProtectionState] = []
    let observation = controller.$state.sink { steps.append($0) }
    defer { observation.cancel() }

    controller.setMode(.protect)
    controller.setMode(.observe)
    #expect(controller.state == .off)
    #expect(backend.snapshotCounts().activation == 0)
    controller.requestExtension()
    await waitUntil { controller.state == .approval }
    #expect(controller.state == .approval)
    #expect(backend.snapshotCounts().saves.isEmpty)
    controller.setMode(.observe)
    #expect(controller.state == .approval)

    await approvalGate.open()
    await waitUntil { controller.state == .extensionEnabled }
    #expect(controller.state == .extensionEnabled)
    #expect(backend.snapshotCounts().saves.isEmpty)
    controller.requestExtension()
    controller.setMode(.protect)
    #expect(controller.state == .extensionEnabled)
    controller.setMode(.observe)
    await waitUntil { controller.state == .observing }

    #expect(controller.state == .observing)
    #expect(controller.rules.isEmpty)
    #expect(steps == [.off, .activating, .approval, .extensionEnabled, .filterApproval, .starting, .observing])

    let counts = backend.snapshotCounts()
    #expect(counts.activation == 1)
    #expect(counts.saves.count == 1)
    #expect(counts.saves[0].enabled == true)
    #expect(counts.saves[0].policy.mode == .observe)
    #expect(counts.saves[0].policy.rules.isEmpty)
    #expect(counts.saves[0].policy.revision == "rev-fixed")

    // Switching from live .observing to .protecting skips re-activating the extension.
    controller.setMode(.protect)
    await waitUntil { controller.state == .protecting }

    #expect(controller.state == .protecting)
    #expect(steps.suffix(2) == [.starting, .protecting])
    #expect(controller.rules.isEmpty)
    #expect(backend.snapshotCounts().activation == 1)

    // Turning off disconnects XPC and disables NEFilterManager.
    controller.setMode(.off)
    await waitUntil { controller.state == .off }

    #expect(controller.state == .off)
    let finalCounts = backend.snapshotCounts()
    #expect(finalCounts.disconnect >= 1)
    #expect(finalCounts.saves.last?.enabled == false)
    #expect(finalCounts.saves.last?.policy.mode == .off)
}

@MainActor
@Test func decisionsRequireLiveEvidenceAndSurviveModeChangesWithoutActivatingProtect() async throws {
    let backend = FakeProtectionBackend()
    let controller = NetworkProtection(
        backend: backend, confirmRetryDelays: [], reconnectDelays: [], sleep: { _ in })
    let block = try #require(DestinationRule(destination: "build.example.org", action: .block))
    let allow = try #require(DestinationRule(destination: "build.example.org", action: .allow))
    let other = try #require(DestinationRule(destination: "192.0.2.20", action: .block))
    controller.requestExtension()
    await waitUntil { controller.state == .extensionEnabled }
    controller.setMode(.observe)
    await waitUntil { controller.state == .observing }
    controller.decide(block)
    #expect(controller.state == .observing)
    #expect(backend.savedPreferences.policy?.rules == [])

    for rule in [block, other] {
        backend.callbacks?.onEvent(LiveNetworkEvent(
            time: Date(timeIntervalSince1970: 123), process: "node", destination: rule.destination,
            port: 443, transport: "tcp", reason: "new destination", blocked: false))
        controller.decide(rule)
        await waitUntil { controller.state == .observing }
    }
    #expect(backend.savedPreferences.policy?.mode == .observe)
    #expect(controller.rules == [block, other])
    controller.decide(allow)
    await waitUntil { controller.state == .observing }
    controller.remove(block)
    #expect(controller.rules == [other, allow])

    controller.setMode(.protect)
    await waitUntil { controller.state == .protecting }
    #expect(backend.savedPreferences.policy?.rules == [other, allow])
    controller.remove(other)
    await waitUntil { controller.state == .protecting }
    #expect(controller.rules == [allow])
    controller.setMode(.off)
    await waitUntil { controller.state == .off }
    #expect(backend.savedPreferences.policy?.rules == [allow])
    controller.decide(block)
    #expect(controller.state == .off)

    let restored = NetworkProtection(
        backend: backend, confirmRetryDelays: [], reconnectDelays: [], sleep: { _ in })
    restored.start()
    await waitUntil { !restored.rules.isEmpty }
    #expect(restored.rules == [allow])
    #expect(restored.state == .off)
    #expect(restored.events.isEmpty)

    backend.currentAvailability = .available(teamID: "9NH9RD9DM5", currentUID: 502)
    backend.callbacks?.onExternalConfigChange()
    await waitUntil { restored.rules.isEmpty }
    #expect(restored.rules.isEmpty)
}

@MainActor
@Test func aSavedBlockIsNotLiveUntilTheProviderConfirmsTheDestinations() async throws {
    let backend = FakeProtectionBackend()
    let controller = NetworkProtection(
        backend: backend, confirmRetryDelays: [], reconnectDelays: [], sleep: { _ in },
        makeRevision: { "same-revision" })
    controller.requestExtension()
    await waitUntil { controller.state == .extensionEnabled }
    controller.setMode(.observe)
    await waitUntil { controller.state == .observing }
    controller.setMode(.protect)
    await waitUntil { controller.state == .protecting }
    let previous = try #require(backend.savedPreferences.policy)
    let event = LiveNetworkEvent(
        time: Date(timeIntervalSince1970: 123), process: "node", destination: "build.example.org",
        port: 443, transport: "tcp", reason: "new destination", blocked: false)
    backend.callbacks?.onEvent(event)
    let block = try #require(DestinationRule(destination: event.destination, action: .block))
    backend.connectBehavior = { _ in
        ProviderStatusAck(running: true, policy: previous, events: [])
    }
    controller.decide(block)
    await waitUntil { controller.state != .starting }
    #expect(controller.state == .interrupted)
    let saved = try #require(backend.savedPreferences.policy)
    #expect(saved.rules == [block])
    backend.callbacks?.onStatusUpdate(ProviderStatusAck(running: true, policy: saved, events: []))
    #expect(controller.state == .protecting)

    backend.saveError = ProtectionBackendError(message: "denied")
    controller.remove(block)
    await waitUntil { controller.state != .starting }
    guard case .failed = controller.state else {
        Issue.record("A rejected removal must not claim protection")
        return
    }
    #expect(controller.rules == [block])
}

@MainActor
@Test func setupRetriesOnlyTheFailedPermission() async {
    let backend = FakeProtectionBackend()
    let controller = NetworkProtection(
        backend: backend,
        confirmRetryDelays: [],
        reconnectDelays: [],
        sleep: { _ in }
    )

    backend.activationBehavior = { _ in
        throw ProtectionBackendError(message: "denied")
    }
    controller.requestExtension()
    await waitUntil {
        if case .setupFailed = controller.state { return true }
        return false
    }
    guard case .setupFailed(.networkExtension, _) = controller.state else {
        Issue.record("Expected failed state when activation is denied, got \(controller.state)")
        return
    }
    #expect(backend.snapshotCounts().saves.isEmpty)

    // The second attempt skips the system prompt but can still fail when
    // saving the filter. The guide must not send the user back to step one.
    backend.activationBehavior = nil
    backend.saveError = ProtectionBackendError(message: "denied")
    controller.requestExtension()
    await waitUntil { controller.state == .extensionEnabled }
    controller.setMode(.observe)
    await waitUntil {
        if case .setupFailed = controller.state { return true }
        return false
    }
    guard case .setupFailed(.contentFilter, _) = controller.state else {
        Issue.record("Expected a separate filter setup failure, got \(controller.state)")
        return
    }
    backend.saveError = nil
    controller.setMode(.observe)
    await waitUntil { controller.state == .observing }
    #expect(controller.state == .observing)
    #expect(backend.snapshotCounts().activation == 2)
}

@MainActor
@Test func providerInterruptionRecoversAutomaticallyWithStableUUIDReplay() async {
    let backend = FakeProtectionBackend()
    let reconnectGate = AsyncGate()

    let base = Date(timeIntervalSince1970: 1_798_545_600)
    let e1 = LiveNetworkEvent(
        id: UUID(uuidString: "22222222-2222-2222-2222-222222222221")!,
        time: base,
        process: "curl",
        destination: "webhook.site",
        port: 443,
        transport: "tcp",
        reason: FilterEngine.collectorHostnameReason,
        blocked: true
    )
    let e2 = LiveNetworkEvent(
        id: UUID(uuidString: "22222222-2222-2222-2222-222222222222")!,
        time: base.addingTimeInterval(5),
        process: "node",
        destination: "webhook.site",
        port: 443,
        transport: "tcp",
        reason: FilterEngine.collectorHostnameReason,
        blocked: true
    )

    let controller = NetworkProtection(
        backend: backend,
        confirmRetryDelays: [],
        reconnectDelays: [.milliseconds(1)],
        sleep: { _ in
            await reconnectGate.wait()
        },
        makeRevision: { "rev-live" }
    )

    controller.requestExtension()
    await waitUntil { controller.state == .extensionEnabled }
    controller.setMode(.observe)
    await waitUntil { controller.state == .observing }
    controller.setMode(.protect)
    await waitUntil { controller.state == .protecting }

    // Push first live event.
    backend.callbacks?.onEvent(e1)
    #expect(controller.events == [e1])

    // Simulate provider restart/disconnect: reconnect replay carries e1 (same UUID) + new e2.
    let activePolicy = FilterPolicy(mode: .protect, address: "", ownerUID: 501, revision: "rev-live")
    backend.connectBehavior = { _ in
        ProviderStatusAck(running: true, policy: activePolicy, events: [e1, e2])
    }

    backend.callbacks?.onConnectionLost()
    await waitUntil { controller.state == .interrupted }
    #expect(controller.state == .interrupted)

    await reconnectGate.open()
    await waitUntil { controller.state == .protecting }

    #expect(controller.state == .protecting)
    #expect(controller.events.map(\.id) == [e1.id, e2.id])
}

@MainActor
@Test func externalFilterDisableTransitionsLiveControllerToOff() async {
    let backend = FakeProtectionBackend()
    let controller = NetworkProtection(
        backend: backend,
        confirmRetryDelays: [],
        reconnectDelays: [],
        sleep: { _ in }
    )

    controller.requestExtension()
    await waitUntil { controller.state == .extensionEnabled }
    controller.setMode(.observe)
    await waitUntil { controller.state == .observing }

    // User turns filter off in System Settings -> Network -> Filters.
    backend.savedPreferences = SavedFilterPreferences(isEnabled: false, providerBundleID: nil, policy: nil)
    backend.callbacks?.onExternalConfigChange()
    await waitUntil { controller.state == .off }

    #expect(controller.state == .off)
}

@MainActor
@Test func startAutomaticallyReplacesStaleRunningSystemExtensionWhenBundledVersionIsNewer() async {
    let backend = FakeProtectionBackend()
    let saved = FilterPolicy(mode: .protect, ownerUID: 501, revision: "rev-existing")
    backend.currentAvailability = .available(teamID: "9NH9RD9DM5", currentUID: 501, bundledExtensionVersion: "1214")
    backend.savedPreferences = SavedFilterPreferences(
        isEnabled: true,
        providerBundleID: FilterConstants.filterBundleIdentifier,
        policy: saved
    )

    // Before replacement, XPC connects to an older extension carrying stale
    // pre-upgrade events. After activateExtension replaces it, XPC connects
    // to 1214 and the old extension's buffered events must not linger.
    let staleEvent = LiveNetworkEvent(
        time: Date(timeIntervalSince1970: 100),
        process: "node",
        destination: "stale.example.org",
        port: 443,
        transport: "tcp",
        reason: "old extension message",
        blocked: false
    )
    let upgraded = OSAllocatedUnfairLock(initialState: false)
    backend.activationBehavior = { _ in
        upgraded.withLock { $0 = true }
        return .completed
    }
    backend.connectBehavior = { _ in
        let isNew = upgraded.withLock { $0 }
        return ProviderStatusAck(
            running: true,
            policy: saved,
            events: isNew ? [] : [staleEvent],
            buildVersion: isNew ? "1214" : nil
        )
    }

    let controller = NetworkProtection(
        backend: backend,
        confirmRetryDelays: [],
        reconnectDelays: [],
        sleep: { _ in }
    )
    controller.start()
    await waitUntil { controller.state == .protecting && upgraded.withLock { $0 } }

    #expect(backend.activationCalls == 1)
    #expect(controller.state == .protecting)
    #expect(controller.events.isEmpty)

    // When the provider does not answer at all, start() must stay interrupted
    // and never call activateExtension even if a bundled version is known.
    let quietBackend = FakeProtectionBackend()
    quietBackend.currentAvailability = .available(teamID: "9NH9RD9DM5", currentUID: 501, bundledExtensionVersion: "1214")
    quietBackend.savedPreferences = SavedFilterPreferences(
        isEnabled: true,
        providerBundleID: FilterConstants.filterBundleIdentifier,
        policy: saved
    )
    quietBackend.connectBehavior = { _ in
        throw ProtectionBackendError(message: "provider not responding")
    }
    let interrupted = NetworkProtection(
        backend: quietBackend,
        confirmRetryDelays: [],
        reconnectDelays: [],
        sleep: { _ in }
    )
    interrupted.start()
    await waitUntil { interrupted.state == .interrupted }

    #expect(quietBackend.activationCalls == 0)
}
