import Darwin
import Foundation
@preconcurrency import NetworkExtension
@preconcurrency import SystemExtensions
import os

/// Production macOS backend connecting `NetworkProtection` to
/// `OSSystemExtensionManager`, `NEFilterManager`, and authenticated XPC.
final class LiveProtectionBackend: ProtectionBackend, @unchecked Sendable {
    // NSLock guards non-Sendable ObjC reference types (NSXPCConnection,
    // NSObjectProtocol) cleanly under Swift 6 strict concurrency.
    private let lock = NSLock()
    private var callbacks: ProtectionBackendCallbacks?
    private var connection: NSXPCConnection?
    private var connectedTeamID: String?
    private var activeActivation: ExtensionActivationDelegate?
    private var configObserver: NSObjectProtocol?

    private let extensionQueue = DispatchQueue(label: "dev.deiu.flare.network.sysext")
    private let rpcTimeoutQueue = DispatchQueue(label: "dev.deiu.flare.network.rpc-timeout")
    private let rpcTimeoutSeconds: TimeInterval = 5.0

    deinit {
        lock.lock()
        let oldConn = connection
        let oldObserver = configObserver
        connection = nil
        configObserver = nil
        lock.unlock()

        oldConn?.invalidate()
        if let oldObserver {
            NotificationCenter.default.removeObserver(oldObserver)
        }
    }

    func availability() -> ProtectionAvailability {
        let bundle = Bundle.main
        let extensionPlistURL = bundle.bundleURL
            .appendingPathComponent(FilterConstants.embeddedExtensionRelativePath, isDirectory: true)
            .appendingPathComponent("Contents/Info.plist")
        return Self.checkAvailability(
            hostBundleID: bundle.bundleIdentifier,
            hostTeamID: bundle.object(forInfoDictionaryKey: FilterConstants.teamIDInfoKey) as? String,
            extensionInfoPlistURL: extensionPlistURL,
            currentUID: getuid()
        )
    }

    static func checkAvailability(
        hostBundleID: String?,
        hostTeamID: String?,
        extensionInfoPlistURL: URL,
        currentUID: UInt32
    ) -> ProtectionAvailability {
        guard hostBundleID == FilterConstants.hostBundleIdentifier else {
            return .unavailable
        }
        guard let teamID = hostTeamID, FilterConstants.isValidTeamID(teamID) else {
            return .unavailable
        }
        guard let plistData = try? Data(contentsOf: extensionInfoPlistURL),
              let plist = try? PropertyListSerialization.propertyList(from: plistData, format: nil) as? [String: Any] else {
            return .unavailable
        }
        guard (plist["CFBundleIdentifier"] as? String) == FilterConstants.filterBundleIdentifier,
              (plist[FilterConstants.teamIDInfoKey] as? String) == teamID else {
            return .unavailable
        }
        let version = (plist["CFBundleVersion"] as? String).flatMap { $0.isEmpty ? nil : $0 }
        return .available(teamID: teamID, currentUID: currentUID, bundledExtensionVersion: version)
    }

    func setCallbacks(_ callbacks: ProtectionBackendCallbacks) {
        lock.lock()
        self.callbacks = callbacks
        lock.unlock()
    }

    func startObservingConfigurationChanges() {
        lock.lock()
        let alreadyObserving = configObserver != nil
        lock.unlock()
        guard !alreadyObserving else { return }

        let observer = NotificationCenter.default.addObserver(
            forName: .NEFilterConfigurationDidChange,
            object: nil,
            queue: nil
        ) { [weak self] _ in
            guard let self else { return }
            guard let callbacks = self.currentCallbacks() else { return }
            Task { @MainActor in
                callbacks.onExternalConfigChange()
            }
        }

        lock.lock()
        if configObserver == nil {
            configObserver = observer
            lock.unlock()
        } else {
            lock.unlock()
            NotificationCenter.default.removeObserver(observer)
        }
    }

    func loadPreferences() async throws -> SavedFilterPreferences {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<SavedFilterPreferences, Error>) in
            let manager = NEFilterManager.shared()
            manager.loadFromPreferences { error in
                if let error {
                    continuation.resume(
                        throwing: ProtectionBackendError(
                            message: "Could not read network filter settings: \(error.localizedDescription)"
                        )
                    )
                    return
                }
                let config = manager.providerConfiguration
                let policy = FilterPolicy.fromVendorConfiguration(config?.vendorConfiguration)
                let prefs = SavedFilterPreferences(
                    isEnabled: manager.isEnabled,
                    providerBundleID: config?.filterDataProviderBundleIdentifier,
                    policy: policy
                )
                continuation.resume(returning: prefs)
            }
        }
    }

    func savePreferences(policy: FilterPolicy, enabled: Bool) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            let manager = NEFilterManager.shared()
            manager.loadFromPreferences { loadError in
                if let loadError {
                    continuation.resume(
                        throwing: ProtectionBackendError(
                            message: "Could not load network filter settings: \(loadError.localizedDescription)"
                        )
                    )
                    return
                }

                let config = manager.providerConfiguration ?? NEFilterProviderConfiguration()
                // The system configuration can outlive a login. A second user
                // must not replace or disable a running filter for the first.
                if manager.isEnabled {
                    let current = FilterPolicy.fromVendorConfiguration(config.vendorConfiguration)
                    guard config.filterDataProviderBundleIdentifier == FilterConstants.filterBundleIdentifier,
                        current?.ownerUID == policy.ownerUID
                    else {
                        continuation.resume(throwing: ProtectionBackendError(
                            message: "Flare can’t change the active filter from this account."))
                        return
                    }
                }
                config.filterSockets = true
                config.filterPackets = false
                config.filterDataProviderBundleIdentifier = FilterConstants.filterBundleIdentifier
                config.organization = "Flare"
                config.vendorConfiguration = policy.toVendorConfiguration()

                manager.localizedDescription = "Flare Network Protection"
                manager.providerConfiguration = config
                manager.isEnabled = enabled

                manager.saveToPreferences { saveError in
                    if let saveError {
                        continuation.resume(
                            throwing: ProtectionBackendError(
                                message: "Could not save network filter settings: \(saveError.localizedDescription)"
                            )
                        )
                        return
                    }
                    continuation.resume()
                }
            }
        }
    }

    func activateExtension(
        onApprovalNeeded: @escaping @Sendable () -> Void
    ) async throws -> ExtensionActivationResult {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<ExtensionActivationResult, Error>) in
            let delegate = ExtensionActivationDelegate(
                onApprovalNeeded: onApprovalNeeded,
                onComplete: { [weak self] result in
                    self?.setActiveActivation(nil)
                    switch result {
                    case .success(let activationResult):
                        continuation.resume(returning: activationResult)
                    case .failure(let error):
                        continuation.resume(throwing: error)
                    }
                }
            )

            // Retain the delegate for the life of the request because
            // OSSystemExtensionRequest holds only a weak reference.
            setActiveActivation(delegate)

            let request = OSSystemExtensionRequest.activationRequest(
                forExtensionWithIdentifier: FilterConstants.filterBundleIdentifier,
                queue: extensionQueue
            )
            request.delegate = delegate
            OSSystemExtensionManager.shared.submitRequest(request)
        }
    }

    func disconnectXPC() {
        lock.lock()
        let old = connection
        connection = nil
        connectedTeamID = nil
        lock.unlock()

        old?.invalidationHandler = nil
        old?.interruptionHandler = nil
        old?.invalidate()
    }

    // MARK: - XPC management

    private func currentCallbacks() -> ProtectionBackendCallbacks? {
        lock.lock()
        let current = callbacks
        lock.unlock()
        return current
    }

    private func setActiveActivation(_ delegate: ExtensionActivationDelegate?) {
        lock.lock()
        activeActivation = delegate
        lock.unlock()
    }

    private func ensureConnection(teamID: String) -> NSXPCConnection {
        lock.lock()
        if connectedTeamID == teamID, let existing = connection {
            lock.unlock()
            return existing
        }
        lock.unlock()

        disconnectXPC()

        let machServiceName = FilterConstants.machServiceName(teamID: teamID)
        // A system extension advertises its service in the system bootstrap,
        // outside the per-login session.
        let newConnection = NSXPCConnection(machServiceName: machServiceName, options: .privileged)
        newConnection.remoteObjectInterface = FilterWire.serviceInterface()
        newConnection.exportedInterface = FilterWire.clientInterface()
        newConnection.exportedObject = XPCClientReceiver(owner: self)

        // Require the peer to be the signed FlareFilter extension from the
        // same Apple developer team before exchanging any messages.
        newConnection.setCodeSigningRequirement(
            FilterConstants.filterCodeSigningRequirement(teamID: teamID)
        )

        let connectionID = ObjectIdentifier(newConnection)
        newConnection.interruptionHandler = { [weak self] in
            self?.handleXPCDisconnect(connectionID: connectionID)
        }
        newConnection.invalidationHandler = { [weak self] in
            self?.handleXPCDisconnect(connectionID: connectionID)
        }

        lock.lock()
        connection = newConnection
        connectedTeamID = teamID
        lock.unlock()

        newConnection.resume()
        return newConnection
    }

    private func handleXPCDisconnect(connectionID: ObjectIdentifier) {
        lock.lock()
        guard let current = connection, ObjectIdentifier(current) == connectionID else {
            lock.unlock()
            return
        }
        connection = nil
        connectedTeamID = nil
        lock.unlock()

        current.invalidationHandler = nil
        current.interruptionHandler = nil
        current.invalidate()

        guard let callbacks = currentCallbacks() else { return }
        Task { @MainActor in
            callbacks.onConnectionLost()
        }
    }

    private func invalidateConnectionSilently(connectionID: ObjectIdentifier) {
        lock.lock()
        guard let current = connection, ObjectIdentifier(current) == connectionID else {
            lock.unlock()
            return
        }
        connection = nil
        connectedTeamID = nil
        lock.unlock()

        current.invalidationHandler = nil
        current.interruptionHandler = nil
        current.invalidate()
    }

    func connectAndStatus(teamID: String) async throws -> ProviderStatusAck {
        let connection = ensureConnection(teamID: teamID)
        let connectionID = ObjectIdentifier(connection)
        return try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<ProviderStatusAck, Error>) in
            let gate = OSAllocatedUnfairLock<CheckedContinuation<ProviderStatusAck, Error>?>(
                initialState: continuation
            )

            let finish: @Sendable (Result<ProviderStatusAck, Error>) -> Void = { result in
                let pending = gate.withLock { slot -> CheckedContinuation<ProviderStatusAck, Error>? in
                    let current = slot
                    slot = nil
                    return current
                }
                guard let pending else { return }
                switch result {
                case .success(let ack):
                    pending.resume(returning: ack)
                case .failure(let error):
                    pending.resume(throwing: error)
                }
            }

            let timeoutItem = DispatchWorkItem { [weak self] in
                self?.invalidateConnectionSilently(connectionID: connectionID)
                finish(.failure(ProtectionBackendError(message: "Timed out waiting for the network filter provider.")))
            }
            rpcTimeoutQueue.asyncAfter(deadline: .now() + rpcTimeoutSeconds, execute: timeoutItem)

            let proxy = connection.remoteObjectProxyWithErrorHandler { [weak self] error in
                timeoutItem.cancel()
                self?.invalidateConnectionSilently(connectionID: connectionID)
                finish(
                    .failure(
                        ProtectionBackendError(
                            message: "Could not reach the network filter provider: \(error.localizedDescription)"
                        )
                    )
                )
            } as? FlareFilterServiceProtocol

            guard let proxy else {
                timeoutItem.cancel()
                finish(.failure(ProtectionBackendError(message: "Network filter XPC interface mismatch.")))
                return
            }

            proxy.connectAndStatus { data, errorMessage in
                timeoutItem.cancel()
                if let errorMessage, !errorMessage.isEmpty {
                    finish(.failure(ProtectionBackendError(message: errorMessage)))
                    return
                }
                guard let data else {
                    finish(.failure(ProtectionBackendError(message: "Provider returned an empty status reply.")))
                    return
                }
                do {
                    let ack = try FilterWire.decode(ProviderStatusAck.self, from: data)
                    finish(.success(ack))
                } catch {
                    finish(.failure(ProtectionBackendError(message: "Could not decode provider status reply.")))
                }
            }
        }
    }

    fileprivate func forwardIncomingEvent(_ data: Data) {
        guard let event = try? FilterWire.decode(LiveNetworkEvent.self, from: data) else {
            return
        }
        guard let callbacks = currentCallbacks() else { return }
        Task { @MainActor in
            callbacks.onEvent(event)
        }
    }

    fileprivate func forwardIncomingStatus(_ data: Data) {
        guard let ack = try? FilterWire.decode(ProviderStatusAck.self, from: data) else {
            return
        }
        guard let callbacks = currentCallbacks() else { return }
        Task { @MainActor in
            callbacks.onStatusUpdate(ack)
        }
    }
}

/// Exported XPC object forwarding provider pushes back into `LiveProtectionBackend`.
private final class XPCClientReceiver: NSObject, FlareFilterClientProtocol {
    private weak var owner: LiveProtectionBackend?

    init(owner: LiveProtectionBackend) {
        self.owner = owner
    }

    func didObserveEvent(_ eventData: Data) {
        owner?.forwardIncomingEvent(eventData)
    }

    func didUpdateStatus(_ statusData: Data) {
        owner?.forwardIncomingStatus(statusData)
    }
}

/// Delegate bridging `OSSystemExtensionRequest` callbacks into Swift async/await.
private final class ExtensionActivationDelegate: NSObject, OSSystemExtensionRequestDelegate, @unchecked Sendable {
    private let onApprovalNeeded: @Sendable () -> Void
    private let completionGate: OSAllocatedUnfairLock<(@Sendable (Result<ExtensionActivationResult, Error>) -> Void)?>

    init(
        onApprovalNeeded: @escaping @Sendable () -> Void,
        onComplete: @escaping @Sendable (Result<ExtensionActivationResult, Error>) -> Void
    ) {
        self.onApprovalNeeded = onApprovalNeeded
        self.completionGate = OSAllocatedUnfairLock(initialState: onComplete)
    }

    func request(
        _ request: OSSystemExtensionRequest,
        actionForReplacingExtension existing: OSSystemExtensionProperties,
        withExtension ext: OSSystemExtensionProperties
    ) -> OSSystemExtensionRequest.ReplacementAction {
        .replace
    }

    func requestNeedsUserApproval(_ request: OSSystemExtensionRequest) {
        onApprovalNeeded()
    }

    func request(
        _ request: OSSystemExtensionRequest,
        didFinishWithResult result: OSSystemExtensionRequest.Result
    ) {
        switch result {
        case .completed:
            finish(.success(.completed))
        case .willCompleteAfterReboot:
            finish(.success(.willCompleteAfterReboot))
        @unknown default:
            finish(.failure(ProtectionBackendError(message: "Unexpected system extension activation result.")))
        }
    }

    func request(_ request: OSSystemExtensionRequest, didFailWithError error: Error) {
        finish(.failure(ProtectionBackendError(message: describeExtensionError(error))))
    }

    private func finish(_ result: Result<ExtensionActivationResult, Error>) {
        let callback = completionGate.withLock { slot -> (@Sendable (Result<ExtensionActivationResult, Error>) -> Void)? in
            let current = slot
            slot = nil
            return current
        }
        callback?(result)
    }

    private func describeExtensionError(_ error: Error) -> String {
        let nsError = error as NSError
        if nsError.domain == OSSystemExtensionErrorDomain,
           let code = OSSystemExtensionError.Code(rawValue: nsError.code) {
            switch code {
            case .requestCanceled:
                return "System extension approval was canceled."
            case .authorizationRequired:
                return "Approve the Flare network extension in System Settings to enable protection."
            case .extensionNotFound:
                return "The Flare network extension is missing from this build."
            case .unsupportedParentBundleLocation:
                return "Move Flare.app into Applications before enabling real-time protection."
            default:
                break
            }
        }
        return "Could not activate the network extension: \(error.localizedDescription)"
    }
}
