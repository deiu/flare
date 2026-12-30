import FlareNetwork
import Foundation

/// Only report IDs persist. A counter refresh must not reopen a reviewed
/// sighting, but a new block for the same destination must still appear.
struct ConnectionInbox {
    private let store: (any ChoiceStore)?
    private static let reviewKey = "reviewedNetworkAttempts"
    private var reviewed: [UUID]
    private var snapshot: [LiveNetworkEvent] = []
    private(set) var items: [NetworkItem] = []
    private(set) var lastReview: [UUID] = []

    init(store: (any ChoiceStore)?) {
        self.store = store
        reviewed =
            store?.string(forKey: Self.reviewKey)?.split(separator: ",")
            .compactMap { UUID(uuidString: String($0)) } ?? []
    }

    mutating func receive(_ events: [LiveNetworkEvent]) {
        snapshot = events
        var seen = Set(reviewed)
        let fresh = events.filter { seen.insert($0.id).inserted }
        let groups = Dictionary(grouping: fresh, by: \.toolID)
        items = groups.compactMap { route, group in
            let destinations = Dictionary(grouping: group, by: \.destination).compactMap { host, attempts in
                NetworkItem(id: "\(route)|\(host)", events: attempts)
            }.sorted(by: NetworkItem.newestFirst)
            return NetworkItem(id: route, events: group, destinations: destinations)
        }.sorted(by: NetworkItem.newestFirst)
        if !lastReview.isEmpty && !events.contains(where: { lastReview.contains($0.id) }) {
            lastReview = []
        }
    }

    mutating func review(_ item: NetworkItem) {
        // Use the IDs from the rendered row, not a newer snapshot that could
        // have arrived between the mouse down and the action.
        lastReview = item.occurrences
        reviewed = Array((reviewed + lastReview).suffix(1024))
        save()
    }

    mutating func undo() {
        let restore = Set(lastReview)
        reviewed.removeAll { restore.contains($0) }
        lastReview = []
        save()
    }

    private mutating func save() {
        store?.set(reviewed.map(\.uuidString).joined(separator: ","), forKey: Self.reviewKey)
        receive(snapshot)
    }
}

private extension LiveNetworkEvent {
    /// A new destination must not change the row's identity. Never let
    /// observations hide blocks from the same tool.
    var toolID: String {
        "live|\(blocked)|\(process.utf8.count):\(process)"
    }
}

extension NetworkItem {
    fileprivate static func newestFirst(_ lhs: NetworkItem, _ rhs: NetworkItem) -> Bool {
        (lhs.seenAt ?? .distantPast, lhs.id) > (rhs.seenAt ?? .distantPast, rhs.id)
    }

    fileprivate init?(id: String, events: [LiveNetworkEvent], destinations: [NetworkItem] = []) {
        guard let event = events.max(by: { $0.time < $1.time }) else { return nil }
        self.destinations = destinations
        occurrences = events.map(\.id)
        attemptCount = events.reduce(0) { $0 + $1.attemptCount }
        self.id = id
        kind = "event"
        area = "mac"
        verdict = event.blocked ? "blocked" : "observed"
        // A policy match proves a connection attempt, not a compromise.
        urgent = false
        notSure = false
        target = event.destination
        targetSub = event.transport.uppercased() + (event.port == 0 ? "" : " · Port \(event.port)")
        origin = event.process.isEmpty ? "Unknown process" : event.process
        originSub = ""
        flowLabel = attemptCount == 1 ? "1 attempt" : "\(attemptCount) attempts"
        flowMeta = ""
        badge = event.blocked ? "Blocked" : "Observed"
        summary = event.reason
        seenAt = event.time
        details = []
        steps = []
        snippet = ""
        host = event.destination
        bytesSent = 0
        bytesRecv = 0
        thingID = ""
    }
}
