import Network
import os

/// Each owner gets a separate in-memory history. A shared cap also bounds
/// memory when many different versioned executable names open connections.
final class DestinationDetector: Sendable {
    enum Signal {
        case unfamiliar
        case webhook
        case packageOrBuildWebhook
    }

    private struct Visit: Hashable {
        let tool: String
        let destination: String
    }

    private struct History {
        var seen = Set<Visit>()
        var order: [Visit] = []
        var oldest = 0
    }

    private let history = OSAllocatedUnfairLock(initialState: History())
    private let capacity: Int

    init(capacity: Int = 1_024) {
        self.capacity = max(1, capacity)
    }

    /// Only the executable itself can supply the stronger signal. For example,
    /// seeing Node does not tell us whether npm or a person started it.
    func signal(flow: FlowMetadata, host: String?, ip: String?) -> Signal? {
        guard flow.remotePort != 0, let tool = flow.executableName?.lowercased(),
              DeveloperTools.matches(tool), let destination = host ?? ip else { return nil }
        if let ip, !Self.isExternal(ip) { return nil }
        if let host {
            guard host.contains("."), !Self.routineHosts.contains(host),
                  !host.hasSuffix(".local"), !host.hasSuffix(".lan"),
                  !host.hasSuffix(".internal"), host != "home.arpa", !host.hasSuffix(".home.arpa")
            else { return nil }
        }

        // A retry is still a block candidate. History suppresses only
        // review-only events and must never grant a network permission.
        let webhook = host.flatMap(CollectorDomains.matchedCollector) != nil
        if webhook && flow.openedDirectly && DeveloperTools.packageAndBuildNames.contains(tool) {
            return .packageOrBuildWebhook
        }

        let visit = Visit(tool: tool, destination: destination)
        let isNew = history.withLock { history in
            guard history.seen.insert(visit).inserted else { return false }
            if history.order.count == capacity {
                history.seen.remove(history.order[history.oldest])
                history.order[history.oldest] = visit
                history.oldest = (history.oldest + 1) % capacity
            } else {
                history.order.append(visit)
            }
            return true
        }
        guard isNew else { return nil }
        return webhook ? .webhook : .unfamiliar
    }

    // These names suppress routine first sightings only. A registry's
    // subdomains may be controlled by unrelated customers.
    private static let routineHosts: Set<String> = [
        "registry.npmjs.org", "registry.npmjs.com", "registry.yarnpkg.com",
        "pypi.org", "files.pythonhosted.org", "proxy.golang.org", "sum.golang.org",
        "crates.io", "index.crates.io", "static.crates.io", "rubygems.org",
        "repo.maven.apache.org", "repo1.maven.org", "plugins.gradle.org", "api.nuget.org",
        "repo.packagist.org", "formulae.brew.sh", "ghcr.io", "registry-1.docker.io", "auth.docker.io",
        "github.com", "api.github.com", "codeload.github.com", "objects.githubusercontent.com",
    ]

    /// The engine already removed loopback and collapsed mapped IPv4.
    /// Check the actual endpoint even if a public-looking name points at a LAN.
    private static func isExternal(_ ip: String) -> Bool {
        if let address = IPv4Address(ip) {
            let bytes = address.rawValue
            switch (bytes[0], bytes[1]) {
            case (0, _), (10, _), (100, 64...127), (169, 254), (172, 16...31),
                 (192, 168), (224..., _):
                return false
            default:
                return true
            }
        }
        guard let address = IPv6Address(ip) else { return false }
        let bytes = address.rawValue
        return !address.isLinkLocal && !address.isMulticast && bytes[0] & 0xfe != 0xfc
            && !bytes.allSatisfy { $0 == 0 }
    }
}
