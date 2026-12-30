import Foundation
import Testing

@testable import FlareNetwork

/// A CLI socket may have no system hostname. Only a framed public server name
/// counts, never a matching string in a request or another TLS extension.
@Test func onlyACompleteClientHelloWithOneVisibleDNSNameCanIdentifyTheDestination() {
    func vector(_ bytes: [UInt8], width: Int = 2) -> [UInt8] {
        [UInt8](repeating: 0, count: width - 1) + [UInt8(bytes.count)] + bytes
    }
    func record(_ host: String, type: UInt8 = 0, repeated: Bool = false) -> Data {
        let name = [0] + vector(Array(host.utf8))
        let sni = [0, type] + vector(vector(name))
        let extensions = [0, 10, 0, 4, 0, 2, 0, 23] + sni + (repeated ? sni : [])
        var hello: [UInt8] = [3, 3] + Array(repeating: 1, count: 32)
        hello += [0, 0, 2, 0x13, 1, 1, 0]
        hello += vector(extensions)
        return Data([22, 3, 1] + vector([1] + vector(hello, width: 3)))
    }
    let hello = record("drop.example")
    #expect(ClientHello.serverName(in: hello) == "drop.example")
    #expect(ClientHello.serverName(in: hello + Data([23, 3, 3, 0, 0])) == "drop.example")
    for size in 0..<hello.count {
        #expect(ClientHello.serverName(in: hello.prefix(size)) == nil)
    }
    for other in [
        record("drop.example", type: 1), record("drop.example", repeated: true),
        record("a\0drop.example"), record("user@drop.example"), record("a..example"),
        Data("Host: drop.example".utf8),
    ] {
        #expect(ClientHello.serverName(in: other) == nil)
    }

    let flow = FlowMetadata(
        direction: .outbound, transport: .tcp, userID: 501, executableName: "node",
        remoteIP: "192.0.2.10", remoteHostname: nil, remotePort: 443)
    let policy = FilterPolicy(mode: .protect, address: "", ownerUID: 501, revision: "one")
    #expect(FilterEngine.evaluate(flow: flow, policy: policy, phase: .newFlow) == .needOutboundData)
    let collector = record("HOOK.webhook.site")
    let decision = FilterEngine.evaluate(flow: flow, policy: policy, phase: .outboundData, firstWrite: collector)
    guard case .drop(let event) = decision else {
        Issue.record("The first TLS write passed the collector rule")
        return
    }
    #expect(event.destination == "hook.webhook.site")
    #expect(event.blocked)
    for data in [hello, collector.dropLast(), Data("Host: webhook.site".utf8)] {
        #expect(FilterEngine.evaluate(flow: flow, policy: policy, phase: .outboundData, firstWrite: data) == .allow)
    }
    let observe = FilterPolicy(mode: .observe, address: "", ownerUID: 501, revision: "two")
    guard case .observe = FilterEngine.evaluate(flow: flow, policy: observe, phase: .outboundData, firstWrite: collector)
    else {
        Issue.record("Observe must report without dropping a matching handshake")
        return
    }
}
