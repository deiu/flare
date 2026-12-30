import Darwin
import FlareNetwork
import Foundation
import Network
@preconcurrency import NetworkExtension

/// Real-time `NEFilterDataProvider` system extension for Flare.
///
/// The Objective-C class name matches `NEProviderClasses` in the extension's
/// `Info.plist`. Flow decisions run synchronously against the in-memory policy
/// without waiting on XPC, disk, DNS, or the host app.
@objc(FlareFilterProvider)
public final class FlareFilterProvider: NEFilterDataProvider, @unchecked Sendable {
    // NSLock protects policy, listener, client connections, and KVO observer
    // across kernel flow callbacks and XPC queues without requiring non-Sendable
    // ObjC types to cross @Sendable lock closures.
    private let lock = NSLock()
    private let session = ProviderSession(
        buildVersion: Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String
    )
    private var startID: UUID?
    private var listener: NSXPCListener?
    private var clients: [ObjectIdentifier: NSXPCConnection] = [:]
    private var configObservation: NSKeyValueObservation?

    private let xpcPushQueue = DispatchQueue(label: "dev.deiu.flare.filter.xpc-push")
    private lazy var xpcDelegate = FilterXPCListenerDelegate(provider: self)

    public override func startFilter(completionHandler: @escaping (Error?) -> Void) {
        let id = UUID()
        lock.lock()
        startID = id
        session.ready = false
        lock.unlock()

        installConfigurationObserver()
        startXPCListener()

        // Filter only outbound TCP and UDP socket flows so inbound traffic and
        // unrelated protocols bypass the provider in the kernel.
        let outboundTCP = NENetworkRule(
            remoteNetworkEndpoint: nil,
            remotePrefix: 0,
            localNetworkEndpoint: nil,
            localPrefix: 0,
            protocol: .TCP,
            direction: .outbound
        )
        let outboundUDP = NENetworkRule(
            remoteNetworkEndpoint: nil,
            remotePrefix: 0,
            localNetworkEndpoint: nil,
            localPrefix: 0,
            protocol: .UDP,
            direction: .outbound
        )
        let settings = NEFilterSettings(
            rules: [
                NEFilterRule(networkRule: outboundTCP, action: .filterData),
                NEFilterRule(networkRule: outboundUDP, action: .filterData),
            ],
            defaultAction: .allow
        )

        // The Objective-C completion is called exactly once. Don't acknowledge
        // live coverage until macOS accepts the rules for this particular start.
        nonisolated(unsafe) let finish = completionHandler
        apply(settings) { [self] error in
            lock.withLock {
                if startID == id { session.ready = error == nil }
            }
            finish(error)
        }
    }

    public override func stopFilter(
        with reason: NEProviderStopReason,
        completionHandler: @escaping () -> Void
    ) {
        lock.lock()
        let oldListener = listener
        let oldClients = Array(clients.values)
        let oldObservation = configObservation
        startID = nil
        session.ready = false
        session.policy = nil
        listener = nil
        clients.removeAll()
        configObservation = nil
        lock.unlock()

        oldObservation?.invalidate()
        oldListener?.invalidate()
        for client in oldClients {
            client.invalidate()
        }

        completionHandler()
    }

    public override func handleNewFlow(_ flow: NEFilterFlow) -> NEFilterNewFlowVerdict {
        guard let socketFlow = flow as? NEFilterSocketFlow else {
            return .allow()
        }
        guard let engine = activeEngine(), engine.policy.mode != .off else {
            return .allow()
        }

        let metadata = extractMetadata(from: socketFlow)
        let decision = engine.evaluate(flow: metadata, phase: .newFlow)

        switch decision {
        case .allow:
            return .allow()
        case .needOutboundData:
            // Ask macOS for a verdict before passing the first outbound write.
            // TCP developer-tool sockets without a system hostname peek up to
            // one TLS ClientHello record so a public SNI can be extracted; UDP
            // sockets peek 1 byte only so macOS populates the remote endpoint.
            let peekBytes = metadata.needsServerName ? ClientHello.peekLimit : 1
            return .filterDataVerdict(
                withFilterInbound: false,
                peekInboundBytes: 0,
                filterOutbound: true,
                peekOutboundBytes: peekBytes
            )
        case .observe(let event):
            recordAndPush(enrich(event, from: socketFlow), under: engine.policy)
            return .allow()
        case .drop(let event):
            recordAndPush(enrich(event, from: socketFlow), under: engine.policy)
            return .drop()
        }
    }

    public override func handleOutboundData(
        from flow: NEFilterFlow,
        readBytesStartOffset offset: Int,
        readBytes: Data
    ) -> NEFilterDataVerdict {
        guard let socketFlow = flow as? NEFilterSocketFlow else {
            return .allow()
        }
        guard let engine = activeEngine(), engine.policy.mode != .off else {
            return .allow()
        }

        let decision = engine.evaluate(
            flow: extractMetadata(from: socketFlow),
            phase: .outboundData, firstWrite: offset == 0 ? readBytes : nil)

        switch decision {
        case .allow, .needOutboundData:
            return .allow()
        case .observe(let event):
            recordAndPush(enrich(event, from: socketFlow), under: engine.policy)
            return .allow()
        case .drop(let event):
            recordAndPush(enrich(event, from: socketFlow), under: engine.policy)
            return .drop()
        }
    }

    private func enrich(_ event: LiveNetworkEvent, from socketFlow: NEFilterSocketFlow) -> LiveNetworkEvent {
        // Inspect rich process context only after a flow matches so routine
        // traffic never pays sysctl or libproc overhead.
        let creator = socketFlow.sourceProcessAuditToken
        let source = socketFlow.sourceAppAuditToken ?? creator
        var context = ProcessContext.inspect(auditTokenData: source)
        if let creator, creator != source, context?.script == nil,
           let creatorCtx = ProcessContext.inspect(auditTokenData: creator) {
            context = ProcessContext(
                pid: creatorCtx.pid ?? context?.pid,
                executablePath: creatorCtx.executablePath ?? context?.executablePath,
                appName: context?.appName ?? creatorCtx.appName,
                script: creatorCtx.script ?? context?.script,
                workingDirectory: creatorCtx.workingDirectory ?? context?.workingDirectory,
                parentProcess: creatorCtx.parentProcess ?? context?.parentProcess
            )
        }
        return event.withContext(context)
    }

    public override func handleOutboundDataComplete(for flow: NEFilterFlow) -> NEFilterDataVerdict {
        .allow()
    }

    // MARK: - Configuration & XPC lifecycle

    private func activeEngine() -> FilterEngine? {
        lock.withLock { session.activeEngine }
    }

    private func installConfigurationObserver() {
        // Only macOS can install a policy. The app uses XPC to confirm it,
        // never to overwrite newer preferences with a stale reconnect.
        let observation = observe(\.filterConfiguration, options: [.initial, .new]) { [weak self] provider, _ in
            guard let self else { return }
            let updated = FilterPolicy.fromVendorConfiguration(provider.filterConfiguration.vendorConfiguration)
            self.applyUpdatedPolicyFromSystem(updated)
        }
        lock.lock()
        let old = configObservation
        configObservation = observation
        lock.unlock()
        old?.invalidate()
    }

    private func applyUpdatedPolicyFromSystem(_ updated: FilterPolicy?) {
        lock.lock()
        guard startID != nil else {
            lock.unlock()
            return
        }
        let oldOwner = session.policy?.ownerUID
        let newOwner = updated?.ownerUID
        session.policy = updated

        var clientsToDrop: [NSXPCConnection] = []
        if oldOwner != newOwner {
            clientsToDrop = Array(clients.values)
            clients.removeAll()
        }

        let ack = newOwner.flatMap { session.status(for: $0) }
        lock.unlock()

        if oldOwner != newOwner {
            for client in clientsToDrop {
                client.invalidate()
            }
        } else if let ack {
            broadcastStatus(ack)
        }
    }

    private func startXPCListener() {
        guard let teamID = Bundle.main.object(forInfoDictionaryKey: FilterConstants.teamIDInfoKey) as? String,
              FilterConstants.isValidTeamID(teamID) else {
            return
        }

        let machServiceName = FilterConstants.machServiceName(teamID: teamID)
        let newListener = NSXPCListener(machServiceName: machServiceName)
        // Enforce peer code signing before delivering any incoming XPC message.
        newListener.setConnectionCodeSigningRequirement(
            FilterConstants.hostCodeSigningRequirement(teamID: teamID)
        )
        newListener.delegate = xpcDelegate

        lock.lock()
        let oldListener = listener
        listener = newListener
        lock.unlock()

        oldListener?.invalidate()
        newListener.resume()
    }

    // MARK: - XPC peer handling

    fileprivate func shouldAcceptNewConnection(_ connection: NSXPCConnection) -> Bool {
        connection.exportedInterface = FilterWire.serviceInterface()
        connection.remoteObjectInterface = FilterWire.clientInterface()
        connection.exportedObject = FilterXPCConnectionHandler(provider: self, connection: connection)

        let key = ObjectIdentifier(connection)
        connection.invalidationHandler = { [weak self] in
            self?.removeClient(key: key)
        }
        connection.interruptionHandler = { [weak self] in
            self?.removeClient(key: key)
        }

        let uid = connection.effectiveUserIdentifier
        lock.lock()
        guard session.activePolicy?.ownerUID == uid else {
            lock.unlock()
            return false
        }
        clients[key] = connection
        lock.unlock()

        connection.resume()
        return true
    }

    fileprivate func handleConnectAndStatus(
        from connection: NSXPCConnection,
        reply: @escaping (Data?, String?) -> Void
    ) {
        let uid = connection.effectiveUserIdentifier
        let status = lock.withLock { session.status(for: uid) }
        guard let ack = status else {
            reply(nil, "Not authorized for the active network filter user.")
            return
        }
        do {
            let data = try FilterWire.encode(ack)
            reply(data, nil)
        } catch {
            reply(nil, "Could not encode provider status.")
        }
    }

    private func removeClient(key: ObjectIdentifier) {
        lock.lock()
        clients.removeValue(forKey: key)
        lock.unlock()
    }

    private func recordAndPush(_ event: LiveNetworkEvent, under policy: FilterPolicy) {
        guard lock.withLock({ session.record(event, under: policy) }) else { return }
        // Coalesce rapid counter updates into one UI refresh. The socket
        // verdict never waits for this queue or for delivery to the app.
        let delay: DispatchTimeInterval = .milliseconds(event.attemptCount > 1 ? 150 : 0)
        // Snapshot recipients and events together. Even if the owner changes
        // while encoding, a message can only go to the original connections.
        xpcPushQueue.asyncAfter(deadline: .now() + delay) { [weak self] in
            guard let self else { return }
            let (pending, destinations) = self.lock.withLock {
                (self.session.takePending(), Array(self.clients.values))
            }
            guard !destinations.isEmpty else { return }
            for event in pending {
                guard let payload = try? FilterWire.encode(event) else { continue }
                for conn in destinations {
                    let proxy = conn.remoteObjectProxyWithErrorHandler { _ in } as? FlareFilterClientProtocol
                    proxy?.didObserveEvent(payload)
                }
            }
        }
    }

    private func broadcastStatus(_ ack: ProviderStatusAck) {
        xpcPushQueue.async { [weak self] in
            guard let self else { return }
            let destinations = self.lock.withLock {
                self.session.activePolicy == ack.policy ? Array(self.clients.values) : []
            }
            guard let payload = try? FilterWire.encode(ack) else { return }
            for conn in destinations {
                if let proxy = conn.remoteObjectProxyWithErrorHandler({ _ in }) as? FlareFilterClientProtocol {
                    proxy.didUpdateStatus(payload)
                }
            }
        }
    }

    // MARK: - Flow metadata extraction

    private func extractMetadata(from socketFlow: NEFilterSocketFlow) -> FlowMetadata {
        let direction: FlowDirection
        switch socketFlow.direction {
        case .outbound:
            direction = .outbound
        case .inbound:
            direction = .inbound
        default:
            direction = .other
        }

        let transport: FlowTransport
        if socketFlow.socketProtocol == IPPROTO_TCP || socketFlow.socketType == SOCK_STREAM {
            transport = .tcp
        } else if socketFlow.socketProtocol == IPPROTO_UDP || socketFlow.socketType == SOCK_DGRAM {
            transport = .udp
        } else {
            transport = .other
        }

        // Keep user decisions tied to the source app. A different or missing
        // socket creator cannot prove a package tool opened the flow itself.
        let creator = socketFlow.sourceProcessAuditToken
        let source = socketFlow.sourceAppAuditToken ?? creator
        let identity = AuditTokenIdentity.inspect(auditTokenData: source)

        var remoteIP: String?
        var remoteHost = socketFlow.remoteHostname
        var remotePort: UInt16 = 0

        if let endpoint = socketFlow.remoteFlowEndpoint,
           case let .hostPort(host, port) = endpoint {
            remotePort = port.rawValue
            switch host {
            case .ipv4(let v4):
                remoteIP = RemoteAddress.canonicalIP(ipv4Bytes: v4.rawValue)
            case .ipv6(let v6):
                remoteIP = RemoteAddress.canonicalIP(ipv6Bytes: v6.rawValue)
            case .name(let name, _):
                if let canonical = RemoteAddress.canonicalIP(name) {
                    remoteIP = canonical
                } else if remoteHost == nil || remoteHost?.isEmpty == true {
                    remoteHost = name
                }
            @unknown default:
                break
            }
        }

        return FlowMetadata(
            direction: direction,
            transport: transport,
            userID: identity?.effectiveUID,
            executableName: identity?.executableName,
            remoteIP: remoteIP,
            remoteHostname: remoteHost,
            remotePort: remotePort,
            openedDirectly: creator != nil && creator == source
        )
    }
}

/// Listener delegate routing incoming XPC connections into `FlareFilterProvider`.
private final class FilterXPCListenerDelegate: NSObject, NSXPCListenerDelegate {
    private weak var provider: FlareFilterProvider?

    init(provider: FlareFilterProvider) {
        self.provider = provider
    }

    func listener(
        _ listener: NSXPCListener,
        shouldAcceptNewConnection newConnection: NSXPCConnection
    ) -> Bool {
        provider?.shouldAcceptNewConnection(newConnection) ?? false
    }
}

/// Per-connection exported object forwarding XPC calls with the caller's `NSXPCConnection`.
private final class FilterXPCConnectionHandler: NSObject, FlareFilterServiceProtocol {
    private weak var provider: FlareFilterProvider?
    private weak var connection: NSXPCConnection?

    init(provider: FlareFilterProvider, connection: NSXPCConnection) {
        self.provider = provider
        self.connection = connection
    }

    func connectAndStatus(reply: @escaping (Data?, String?) -> Void) {
        guard let provider, let connection else {
            reply(nil, "Provider unavailable.")
            return
        }
        provider.handleConnectAndStatus(from: connection, reply: reply)
    }
}
