import FlareNetwork
import Foundation

/// Keep only occurrence IDs in preferences. Replaying a provider snapshot after
/// a reconnect must neither duplicate a row nor hide a new attempt on a reviewed route.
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
        let groups = Dictionary(grouping: fresh, by: \.routeID)
        items = groups.compactMap { route, group in
            guard let last = group.max(by: { $0.time < $1.time }) else { return nil }
            return NetworkItem(id: route, latest: last, occurrences: group.map(\.id))
        }.sorted { ($0.seenAt ?? .distantPast, $0.id) > ($1.seenAt ?? .distantPast, $1.id) }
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
    /// Keep the row selected when its oldest occurrence expires. Lengths keep
    /// separators in a process name from merging unrelated routes.
    var routeID: String {
        let fields = [process, destination, String(port), transport, reason, String(blocked)]
        return "live|" + fields.map { "\($0.utf8.count):\($0)" }.joined()
    }
}

extension NetworkItem {
    fileprivate init(id: String, latest event: LiveNetworkEvent, occurrences: [UUID]) {
        self.occurrences = occurrences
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
        flowLabel = occurrences.count == 1 ? "1 attempt" : "\(occurrences.count) attempts"
        flowMeta = ""
        badge = event.blocked ? "Blocked" : "Observed"
        summary =
            event.blocked
            ? "Flare blocked the connection. If a command failed, review the rule before you try again."
            : "Flare did not block the connection. It can’t tell what data was sent."
        seenAt = event.time
        details = [NetworkDetail(rule: event.reason)]
        steps = []
        snippet = ""
        host = event.destination
        bytesSent = 0
        bytesRecv = 0
        thingID = ""
    }
}

extension NetworkDetail {
    fileprivate init(rule: String) {
        label = "Matching rule"
        value = rule
        tone = ""
    }
}
