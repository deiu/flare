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
    /// observations hide blocks from the same tool, and separate distinct
    /// scripts or apps behind the same runtime (such as two different `node`
    /// scripts) so each shows its own identity cleanly.
    var toolID: String {
        let base = "live|\(blocked)|\(process.utf8.count):\(process)"
        guard let identity = context?.script ?? context?.appName, !identity.isEmpty else {
            return base
        }
        return "\(base)|\(identity.utf8.count):\(identity)"
    }
}

extension NetworkItem {
    fileprivate static func newestFirst(_ lhs: NetworkItem, _ rhs: NetworkItem) -> Bool {
        (lhs.seenAt ?? .distantPast, lhs.id) > (rhs.seenAt ?? .distantPast, rhs.id)
    }

    fileprivate init?(id: String, events: [LiveNetworkEvent], destinations: [NetworkItem] = []) {
        guard let event = events.max(by: { $0.time < $1.time }) else { return nil }
        // Pick the newest non-nil process context from this group so a brief
        // exit on the latest attempt still keeps the script and binary details.
        let ctx = events
            .filter { $0.context != nil }
            .max(by: { $0.time < $1.time })?
            .context
        let home = NSHomeDirectory()
        let procName = event.process.isEmpty ? "Unknown process" : event.process
        let formatted = Self.formatOrigin(process: procName, context: ctx, home: home)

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
        origin = formatted.title
        originSub = formatted.subtitle
        flowLabel = attemptCount == 1 ? "1 attempt" : "\(attemptCount) attempts"
        flowMeta = ""
        badge = event.blocked ? "Blocked" : "Observed"
        summary = event.reason
        seenAt = event.time
        details = Self.formatDetails(context: ctx, process: procName, home: home)
        steps = []
        snippet = ""
        host = event.destination
        bytesSent = 0
        bytesRecv = 0
        thingID = ""
    }

    private static func formatOrigin(
        process: String, context: ProcessContext?, home: String
    ) -> (title: String, subtitle: String) {
        guard let context else { return (process, "") }

        let title: String
        var subParts: [String] = []

        if let script = context.script {
            let shortScript = scriptLabel(script)
            if shortScript.lowercased().hasPrefix(process.lowercased() + " ") {
                title = shortScript
            } else {
                title = "\(process) · \(shortScript)"
            }
            if script.contains("/") {
                subParts.append(shortenHome(script, home: home))
            } else if let cwd = context.workingDirectory {
                subParts.append(shortenHome(cwd, home: home))
            }
        } else if let app = context.appName, app.caseInsensitiveCompare(process) != .orderedSame {
            title = "\(app) (\(process))"
            if let path = context.executablePath {
                subParts.append(shortenHome(path, home: home))
            }
        } else {
            title = process
            if let path = context.executablePath {
                subParts.append(shortenHome(path, home: home))
            }
        }

        if let pid = context.pid {
            subParts.append("PID \(pid)")
        }
        if let parent = context.parentProcess, subParts.count < 2 {
            subParts.append("via \(parent)")
        }
        return (title, subParts.joined(separator: " · "))
    }

    private static func formatDetails(
        context: ProcessContext?, process: String, home: String
    ) -> [NetworkDetail] {
        guard let context else { return [] }
        var out: [NetworkDetail] = []
        if let script = context.script {
            let isSubcommand = script.lowercased().hasPrefix(process.lowercased() + " ")
            out.append(NetworkDetail(
                label: isSubcommand ? "Command" : "Script",
                value: shortenHome(script, home: home)
            ))
        }
        if let app = context.appName {
            out.append(NetworkDetail(label: "App", value: app))
        }
        if let path = context.executablePath {
            let short = shortenHome(path, home: home)
            let val = context.pid.map { "\(short) (PID \($0))" } ?? short
            out.append(NetworkDetail(label: "Process", value: val))
        } else if let pid = context.pid {
            out.append(NetworkDetail(label: "Process", value: "\(process) (PID \(pid))"))
        }
        if let cwd = context.workingDirectory {
            out.append(NetworkDetail(label: "Folder", value: shortenHome(cwd, home: home)))
        }
        if let parent = context.parentProcess {
            out.append(NetworkDetail(label: "Started by", value: parent))
        }
        return out
    }

    private static func scriptLabel(_ script: String) -> String {
        if script.contains("/") {
            return script.split(separator: "/").last.map(String.init) ?? script
        }
        return script
    }

    private static func shortenHome(_ path: String, home: String) -> String {
        guard !home.isEmpty else { return path }
        let cleanHome = home.hasSuffix("/") ? String(home.dropLast()) : home
        if path == cleanHome { return "~" }
        if path.hasPrefix(cleanHome + "/") {
            return "~" + path.dropFirst(cleanHome.count)
        }
        return path
    }
}
