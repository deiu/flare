import Combine
import Foundation

/// Availability result for the bundled real-time network filter extension.
enum ProtectionAvailability: Equatable, Sendable {
    /// Extension bundle and signing team ID are present for the current user.
    case available(teamID: String, currentUID: UInt32, bundledExtensionVersion: String? = nil)
    /// Extension bundle, host bundle ID, or valid signing team ID is missing.
    case unavailable
}

/// Snapshot read from `NEFilterManager` preferences.
struct SavedFilterPreferences: Equatable, Sendable {
    /// Whether `NEFilterManager.isEnabled` is true.
    let isEnabled: Bool
    /// Provider bundle identifier configured in `NEFilterProviderConfiguration`, if any.
    let providerBundleID: String?
    /// Decoded `FilterPolicy` from `vendorConfiguration`, if valid.
    let policy: FilterPolicy?
}

/// Result of submitting `OSSystemExtensionRequest.activationRequest`.
enum ExtensionActivationResult: Equatable, Sendable {
    /// The extension is active and ready to run.
    case completed
    /// macOS requires a reboot to complete extension activation.
    case willCompleteAfterReboot
}

/// User-facing failure returned by the macOS protection backend.
struct ProtectionBackendError: Error, Equatable, Sendable, LocalizedError {
    let message: String

    var errorDescription: String? { message }
}

/// Callbacks pushed from the live provider and macOS filter configuration notifications.
struct ProtectionBackendCallbacks: Sendable {
    let onEvent: @MainActor @Sendable (LiveNetworkEvent) -> Void
    let onStatusUpdate: @MainActor @Sendable (ProviderStatusAck) -> Void
    let onConnectionLost: @MainActor @Sendable () -> Void
    let onExternalConfigChange: @MainActor @Sendable () -> Void
}

/// Abstraction over macOS SystemExtensions, NetworkExtension, and XPC so the
/// state machine in `NetworkProtection` can be verified without real system
/// calls or sleeps.
protocol ProtectionBackend: AnyObject, Sendable {
    func availability() -> ProtectionAvailability
    func setCallbacks(_ callbacks: ProtectionBackendCallbacks)
    func startObservingConfigurationChanges()
    func loadPreferences() async throws -> SavedFilterPreferences
    func savePreferences(policy: FilterPolicy, enabled: Bool) async throws
    func activateExtension(onApprovalNeeded: @escaping @Sendable () -> Void) async throws -> ExtensionActivationResult
    func connectAndStatus(teamID: String) async throws -> ProviderStatusAck
    func disconnectXPC()
}

/// Main-actor controller managing real-time macOS `NEFilterDataProvider`
/// protection, live provider confirmation, and bounded event delivery.
///
/// Constructing `NetworkProtection` has no side effects. Call `start()` after
/// launch to inspect availability and restore an already-enabled filter without
/// prompting for system extension approval.
@MainActor
public final class NetworkProtection: ObservableObject {
    /// Current confirmed protection lifecycle state.
    @Published public private(set) var state: ProtectionState = .off
    /// Bounded, oldest-first snapshot of matched live network events with stable UUIDs.
    @Published public private(set) var events: [LiveNetworkEvent] = []
    /// Only the current user's saved or confirmed decisions belong in the panel.
    @Published public private(set) var rules: [DestinationRule] = []

    private let backend: ProtectionBackend
    private let confirmRetryDelays: [Duration]
    private let reconnectDelays: [Duration]
    private let sleep: @Sendable (Duration) async throws -> Void
    private let makeRevision: @Sendable () -> String

    private var operationID: UInt64 = 0
    private var activeTask: Task<Void, Never>?
    private var reconnectTask: Task<Void, Never>?
    private var expectedPolicy: FilterPolicy?
    private var activeTeamID: String?
    private var isTransitionInFlight = false
    private var callbacksInstalled = false

    /// Creates a host protection controller with no side effects.
    public convenience init() {
        self.init(
            backend: LiveProtectionBackend(),
            confirmRetryDelays: [
                .milliseconds(250),
                .milliseconds(500),
                .seconds(1),
                .seconds(2),
                .seconds(3),
            ],
            reconnectDelays: [
                .seconds(1),
                .seconds(2),
                .seconds(5),
                .seconds(10),
                .seconds(15),
            ],
            sleep: { duration in try await Task.sleep(for: duration) },
            makeRevision: { UUID().uuidString }
        )
    }

    init(
        backend: ProtectionBackend,
        confirmRetryDelays: [Duration],
        reconnectDelays: [Duration],
        sleep: @escaping @Sendable (Duration) async throws -> Void,
        makeRevision: @escaping @Sendable () -> String = { UUID().uuidString }
    ) {
        self.backend = backend
        self.confirmRetryDelays = confirmRetryDelays
        self.reconnectDelays = reconnectDelays
        self.sleep = sleep
        self.makeRevision = makeRevision
    }

    deinit {
        activeTask?.cancel()
        reconnectTask?.cancel()
    }

    /// Inspects build availability, loads existing `NEFilterManager` preferences,
    /// and confirms live provider status if already enabled.
    ///
    /// Never submits a system extension approval request; approval happens only
    /// on an explicit user call to `requestExtension()`.
    public func start() {
        installCallbacksIfNeeded()
        cancelBackgroundWork()

        guard case let .available(teamID, currentUID, bundledVersion) = backend.availability() else {
            expectedPolicy = nil
            activeTeamID = nil
            state = .unavailable
            return
        }

        activeTeamID = teamID
        backend.startObservingConfigurationChanges()

        let opID = nextOperationID()
        isTransitionInFlight = true
        activeTask = Task { [weak self] in
            guard let self else { return }
            await self.runStart(
                teamID: teamID,
                currentUID: currentUID,
                bundledExtensionVersion: bundledVersion,
                opID: opID
            )
        }
    }

    /// The system can take focus for approval. Stop after activation so the
    /// person can return to Flare before requesting the content filter.
    public func requestExtension() {
        guard !isTransitionInFlight else { return }
        switch state {
        case .off, .setupFailed(.networkExtension, _), .interrupted, .failed: break
        default: return
        }
        guard case .available = backend.availability() else {
            state = .unavailable
            return
        }
        cancelBackgroundWork()
        let opID = nextOperationID()
        expectedPolicy = nil
        isTransitionInFlight = true
        state = .activating
        activeTask = Task { [weak self] in
            await self?.runActivation(opID: opID)
        }
    }

    /// Enabling the filter requires a separate press after activation. Only
    /// the running provider can confirm the exact policy over authenticated XPC.
    public func setMode(_ mode: ProtectionMode) {
        save(mode, rules: rules)
    }

    /// Only an actual provider event can create an exception. Scan output,
    /// including a label that happens to look like an address, cannot do so.
    public func decide(_ rule: DestinationRule) {
        guard !rules.contains(rule), events.contains(where: {
            DestinationRule(destination: $0.destination, action: rule.action) == rule
        }) else { return }
        var next = rules.filter { $0.destination != rule.destination }
        next.append(rule)
        updateRules(next)
    }

    /// A stale remove button must not undo a newer choice for the same destination.
    public func remove(_ rule: DestinationRule) {
        updateRules(rules.filter { $0 != rule })
    }

    private func updateRules(_ next: [DestinationRule]) {
        guard !isTransitionInFlight, let policy = expectedPolicy,
              state == .observing || state == .protecting, next != rules else { return }
        guard next.count <= FilterPolicy.maxRules else { return }
        save(policy.mode, rules: next)
    }

    private func save(_ mode: ProtectionMode, rules: [DestinationRule]) {
        guard !isTransitionInFlight else { return }
        installCallbacksIfNeeded()

        guard case let .available(teamID, currentUID, _) = backend.availability() else {
            cancelBackgroundWork()
            expectedPolicy = nil
            activeTeamID = nil
            state = .unavailable
            return
        }

        let wasLive = (state == .observing || state == .protecting)
        // Requiring a live session here also covers a stale button press
        // while the user is returning from the system approval prompt.
        if !wasLive && mode != .off {
            guard mode == .observe else { return }
            switch state {
            case .extensionEnabled, .setupFailed(.contentFilter, _): break
            default: return
            }
        }
        activeTeamID = teamID
        backend.startObservingConfigurationChanges()

        cancelBackgroundWork()
        let opID = nextOperationID()
        isTransitionInFlight = true

        if mode == .off {
            expectedPolicy = nil
            state = .starting
            backend.disconnectXPC()
            let offPolicy = FilterPolicy(
                mode: .off,
                rules: rules,
                ownerUID: currentUID,
                revision: makeRevision()
            )
            activeTask = Task { [weak self] in
                guard let self else { return }
                await self.runDisable(policy: offPolicy, opID: opID)
            }
            return
        }

        let targetPolicy = FilterPolicy(
            mode: mode,
            rules: rules,
            ownerUID: currentUID,
            revision: makeRevision()
        )
        expectedPolicy = targetPolicy
        state = wasLive ? .starting : .filterApproval

        activeTask = Task { [weak self] in
            guard let self else { return }
            await self.runEnable(
                targetPolicy: targetPolicy,
                teamID: teamID,
                wasLive: wasLive,
                opID: opID
            )
        }
    }

    // MARK: - Private orchestration

    private func installCallbacksIfNeeded() {
        guard !callbacksInstalled else { return }
        callbacksInstalled = true
        backend.setCallbacks(
            ProtectionBackendCallbacks(
                onEvent: { [weak self] event in
                    self?.handleIncomingEvent(event)
                },
                onStatusUpdate: { [weak self] ack in
                    self?.handleProviderStatusUpdate(ack)
                },
                onConnectionLost: { [weak self] in
                    self?.handleConnectionLost()
                },
                onExternalConfigChange: { [weak self] in
                    self?.handleExternalConfigChange()
                }
            )
        )
    }

    private func nextOperationID() -> UInt64 {
        operationID &+= 1
        return operationID
    }

    private func cancelBackgroundWork() {
        activeTask?.cancel()
        activeTask = nil
        reconnectTask?.cancel()
        reconnectTask = nil
    }

    private func isCurrent(_ opID: UInt64) -> Bool {
        opID == operationID && !Task.isCancelled
    }

    private func runStart(
        teamID: String,
        currentUID: UInt32,
        bundledExtensionVersion: String?,
        opID: UInt64
    ) async {
        defer {
            if isCurrent(opID) {
                isTransitionInFlight = false
            }
        }

        let prefs: SavedFilterPreferences
        do {
            prefs = try await backend.loadPreferences()
        } catch {
            guard isCurrent(opID) else { return }
            expectedPolicy = nil
            state = .failed(failureMessage(from: error))
            return
        }

        guard isCurrent(opID) else { return }

        restoreRules(from: prefs, currentUID: currentUID)

        guard prefs.isEnabled,
              prefs.providerBundleID == FilterConstants.filterBundleIdentifier,
              let savedPolicy = prefs.policy,
              savedPolicy.mode != .off,
              savedPolicy.ownerUID == currentUID else {
            expectedPolicy = nil
            state = .off
            return
        }

        // Preferences say enabled, but we must confirm with the live provider
        // before claiming Observing or Protecting.
        expectedPolicy = savedPolicy
        state = .starting

        let ack = await confirmLiveStatus(
            expected: savedPolicy,
            teamID: teamID,
            opID: opID,
            deferApplyIfVersionDiffersFrom: bundledExtensionVersion
        )
        guard isCurrent(opID) else { return }

        // If a live provider responded with an older build version (for example
        // after a rebuild or Sparkle update), ask macOS to replace the
        // already-approved extension silently so new provider fixes take effect
        // immediately without toggling protection off and on. Requiring a live
        // ack guarantees start() never triggers a surprise approval prompt.
        if let ack, let bundled = bundledExtensionVersion, !bundled.isEmpty,
           ack.buildVersion != bundled {
            await upgradeInstalledExtension(expected: savedPolicy, teamID: teamID, opID: opID)
        }
    }

    private func upgradeInstalledExtension(
        expected: FilterPolicy,
        teamID: String,
        opID: UInt64
    ) async {
        reconnectTask?.cancel()
        reconnectTask = nil
        backend.disconnectXPC()
        // Drop any events pushed by the retiring extension before XPC closed
        // so stale text or UUIDs from the previous build do not linger in the UI.
        events = []
        state = .starting

        do {
            let result = try await backend.activateExtension { [weak self] in
                Task { @MainActor [weak self] in
                    guard let self, self.isCurrent(opID) else { return }
                    self.state = .approval
                }
            }
            guard isCurrent(opID) else { return }
            switch result {
            case .completed:
                _ = await confirmLiveStatus(expected: expected, teamID: teamID, opID: opID)
            case .willCompleteAfterReboot:
                state = .failed("Restart your Mac to finish updating real-time protection.")
            }
        } catch {
            guard isCurrent(opID) else { return }
            // Keep trying to stay connected to the active provider if replacement failed.
            _ = await confirmLiveStatus(expected: expected, teamID: teamID, opID: opID)
        }
    }

    private func runDisable(policy: FilterPolicy, opID: UInt64) async {
        defer {
            if isCurrent(opID) {
                isTransitionInFlight = false
            }
        }

        do {
            try await backend.savePreferences(policy: policy, enabled: false)
        } catch {
            guard isCurrent(opID) else { return }
            state = .failed(failureMessage(from: error))
            return
        }

        guard isCurrent(opID) else { return }
        rules = policy.rules
        state = .off
    }

    private func runActivation(opID: UInt64) async {
        defer {
            if isCurrent(opID) { isTransitionInFlight = false }
        }
        do {
            let result = try await backend.activateExtension { [weak self] in
                Task { @MainActor [weak self] in
                    // The activation result can reach the main actor first.
                    guard let self, self.isCurrent(opID), self.state == .activating else { return }
                    self.state = .approval
                }
            }
            guard isCurrent(opID) else { return }
            switch result {
            case .completed: state = .extensionEnabled
            case .willCompleteAfterReboot:
                state = .failed("Restart your Mac to finish activating real-time protection.")
            }
        } catch {
            guard isCurrent(opID) else { return }
            state = .setupFailed(.networkExtension, failureMessage(from: error))
        }
    }

    private func runEnable(
        targetPolicy: FilterPolicy,
        teamID: String,
        wasLive: Bool,
        opID: UInt64
    ) async {
        defer {
            if isCurrent(opID) { isTransitionInFlight = false }
        }

        do {
            try await backend.savePreferences(policy: targetPolicy, enabled: true)
        } catch {
            guard isCurrent(opID) else { return }
            expectedPolicy = nil
            let reason = failureMessage(from: error)
            state = wasLive ? .failed(reason) : .setupFailed(.contentFilter, reason)
            return
        }

        guard isCurrent(opID) else { return }
        rules = targetPolicy.rules
        if !wasLive { state = .starting }
        await confirmLiveStatus(expected: targetPolicy, teamID: teamID, opID: opID)
    }

    @discardableResult
    private func confirmLiveStatus(
        expected: FilterPolicy,
        teamID: String,
        opID: UInt64,
        deferApplyIfVersionDiffersFrom expectedVersion: String? = nil
    ) async -> ProviderStatusAck? {
        let attempts = confirmRetryDelays.count + 1
        for attempt in 0..<attempts {
            guard isCurrent(opID) else { return nil }

            do {
                let ack = try await backend.connectAndStatus(teamID: teamID)
                guard isCurrent(opID) else { return nil }

                if ack.running && ack.policy == expected {
                    if let expectedVersion, !expectedVersion.isEmpty,
                       ack.buildVersion != expectedVersion {
                        return ack
                    }
                    applyConfirmedAck(ack)
                    return ack
                }
            } catch {
                // Transient startup failures are retried below before surfacing interrupted.
            }

            if attempt < confirmRetryDelays.count {
                do {
                    try await sleep(confirmRetryDelays[attempt])
                } catch {
                    return nil
                }
            }
        }

        guard isCurrent(opID) else { return nil }
        state = .interrupted
        startReconnectLoop(expected: expected, teamID: teamID, opID: opID)
        return nil
    }

    private func startReconnectLoop(expected: FilterPolicy, teamID: String, opID: UInt64) {
        reconnectTask?.cancel()
        reconnectTask = Task { [weak self] in
            guard let self else { return }
            var backoff = self.reconnectDelays.makeIterator()
            while let delay = backoff.next() ?? self.reconnectDelays.last {
                do {
                    try await self.sleep(delay)
                } catch {
                    return
                }
                guard self.isCurrent(opID), self.expectedPolicy == expected else { return }

                // Never replay a stale blocking rule after a disable or
                // policy change while the provider was unreachable.
                guard let prefs = try? await self.backend.loadPreferences() else { continue }
                guard self.isCurrent(opID), self.expectedPolicy == expected else { return }
                if !prefs.isEnabled {
                    self.restoreRules(from: prefs, currentUID: expected.ownerUID)
                    self.expectedPolicy = nil
                    self.backend.disconnectXPC()
                    self.state = .off
                    return
                }
                if prefs.policy != expected || prefs.providerBundleID != FilterConstants.filterBundleIdentifier {
                    self.handleExternalConfigChange()
                    return
                }

                do {
                    let ack = try await self.backend.connectAndStatus(teamID: teamID)
                    guard self.isCurrent(opID), self.expectedPolicy == expected else { return }
                    if ack.running && ack.policy == expected {
                        self.applyConfirmedAck(ack)
                        return
                    }
                } catch {
                    // Stay in .interrupted and try the next backoff slot.
                }
            }
        }
    }

    private func restoreRules(from prefs: SavedFilterPreferences, currentUID: UInt32) {
        guard prefs.providerBundleID == FilterConstants.filterBundleIdentifier,
              let policy = prefs.policy, policy.ownerUID == currentUID else {
            rules = []
            return
        }
        rules = policy.rules
    }

    private func applyConfirmedAck(_ ack: ProviderStatusAck) {
        events = EventRingBuffer.merge(existing: events, incoming: ack.events)
        rules = ack.policy.rules
        switch ack.policy.mode {
        case .off:
            state = .off
        case .observe:
            state = .observing
        case .protect:
            state = .protecting
        }
    }

    private func handleIncomingEvent(_ event: LiveNetworkEvent) {
        guard expectedPolicy != nil else { return }
        events = EventRingBuffer.merge(existing: events, incoming: [event])
    }

    private func handleProviderStatusUpdate(_ ack: ProviderStatusAck) {
        guard !isTransitionInFlight, let expected = expectedPolicy else { return }

        if ack.running && ack.policy == expected {
            applyConfirmedAck(ack)
        } else {
            // A live but different policy is not a confirmation. Never merge
            // the accompanying replay until both ownership and rules match.
            state = .interrupted
            if let teamID = activeTeamID {
                startReconnectLoop(expected: expected, teamID: teamID, opID: operationID)
            }
        }
    }

    private func handleConnectionLost() {
        guard !isTransitionInFlight, let expected = expectedPolicy, let teamID = activeTeamID else {
            return
        }

        state = .interrupted
        let opID = operationID
        reconnectTask?.cancel()
        reconnectTask = Task { [weak self] in
            guard let self else { return }
            if let prefs = try? await self.backend.loadPreferences(), !prefs.isEnabled {
                guard self.isCurrent(opID) else { return }
                self.restoreRules(from: prefs, currentUID: expected.ownerUID)
                self.expectedPolicy = nil
                self.backend.disconnectXPC()
                self.state = .off
                return
            }
            guard self.isCurrent(opID), self.expectedPolicy == expected else { return }
            self.startReconnectLoop(expected: expected, teamID: teamID, opID: opID)
        }
    }

    private func handleExternalConfigChange() {
        guard !isTransitionInFlight else { return }
        guard case let .available(teamID, currentUID, _) = backend.availability() else { return }

        let opID = nextOperationID()
        reconnectTask?.cancel()
        activeTask?.cancel()
        activeTask = Task { [weak self] in
            guard let self else { return }
            guard let prefs = try? await self.backend.loadPreferences() else {
                if self.isCurrent(opID), self.expectedPolicy != nil { self.handleConnectionLost() }
                return
            }
            guard self.isCurrent(opID) else { return }

            self.restoreRules(from: prefs, currentUID: currentUID)
            guard prefs.isEnabled,
                  prefs.providerBundleID == FilterConstants.filterBundleIdentifier,
                  let policy = prefs.policy,
                  policy.mode != .off,
                  policy.ownerUID == currentUID else {
                self.expectedPolicy = nil
                self.backend.disconnectXPC()
                self.state = .off
                return
            }

            if self.expectedPolicy == policy && (self.state == .observing || self.state == .protecting) {
                return
            }

            self.expectedPolicy = policy
            self.state = .starting
            await self.confirmLiveStatus(expected: policy, teamID: teamID, opID: opID)
        }
    }

    private func failureMessage(from error: Error) -> String {
        if let backendError = error as? ProtectionBackendError {
            return backendError.message
        }
        return error.localizedDescription
    }
}
