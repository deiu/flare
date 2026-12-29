import Foundation

// Local Ignore, Undo and Show again for Guard items (passive Docker exposures
// and runtime events). Entries persist in ChoiceStore by item ID and an
// exposure fingerprint so intentional setups stay quiet across scans and
// restarts, while automatically resurfacing if a container later adds a new
// sensitive mount or privilege.

/// IgnoredGuardItem is one Guard finding the person chose to ignore.
public struct IgnoredGuardItem: Codable, Sendable, Equatable, Identifiable {
    public let id: GuardItem.ID
    public let title: String
    public let target: String
    public let fingerprint: String
    public let ignoredAt: Date

    public init(id: GuardItem.ID, title: String, target: String, fingerprint: String, ignoredAt: Date) {
        self.id = id
        self.title = title
        self.target = target
        self.fingerprint = fingerprint
        self.ignoredAt = ignoredAt
    }
}

/// guardIgnoreFingerprint captures the flagged exposure surface of `item` so
/// ignoring a container with one mount or a hook with one line never silently
/// hides a new mount or a changed install script added later.
public func guardIgnoreFingerprint(for item: GuardItem) -> String {
    let detailSig = item.details
        .filter { $0.label != "Image" }
        .map { "\($0.label)=\($0.value)" }
        .sorted()
        .joined(separator: ";")
    if item.snippet.isEmpty {
        return "\(item.kind)|\(item.target)|\(detailSig)"
    }
    return "\(item.kind)|\(item.target)|\(detailSig)|\(item.snippet)"
}

/// GuardIgnoreStore persists ignored Guard items in `ChoiceStore` as JSON.
struct GuardIgnoreStore {
    static let key = "guardIgnores"

    private let store: any ChoiceStore

    init(store: any ChoiceStore) {
        self.store = store
    }

    func load() -> [IgnoredGuardItem] {
        guard let raw = store.string(forKey: Self.key), let data = raw.data(using: .utf8) else {
            return []
        }
        return (try? JSONDecoder().decode([IgnoredGuardItem].self, from: data)) ?? []
    }

    func save(_ entries: [IgnoredGuardItem]) {
        if entries.isEmpty {
            store.set(nil, forKey: Self.key)
            return
        }
        guard let data = try? JSONEncoder().encode(entries), let raw = String(data: data, encoding: .utf8) else {
            return
        }
        store.set(raw, forKey: Self.key)
    }
}

/// GuardIgnoreController manages ignored Guard items and the short Undo note
/// shown after pressing Ignore.
@MainActor
public final class GuardIgnoreController: ObservableObject {
    /// How long the Undo note stays visible after an Ignore press.
    public nonisolated static let noteDuration: Duration = .seconds(5)

    @Published public private(set) var entries: [IgnoredGuardItem]
    @Published public private(set) var note: IgnoreNote?

    private let store: GuardIgnoreStore
    private let now: () -> Date
    private let sleep: @Sendable (Duration) async throws -> Void
    private var noteNumber = 0

    public init(
        store: any ChoiceStore,
        now: @escaping () -> Date = Date.init,
        sleep: @escaping @Sendable (Duration) async throws -> Void = { try await ContinuousClock().sleep(for: $0) }
    ) {
        self.store = GuardIgnoreStore(store: store)
        self.now = now
        self.sleep = sleep
        self.entries = self.store.load()
    }

    /// ignore hides `item` immediately, saves its fingerprint, and shows a
    /// timed Undo note.
    public func ignore(_ item: GuardItem) {
        let title = item.kind == "exposure" ? guardSubject(for: item).title : item.target
        let entry = IgnoredGuardItem(
            id: item.id,
            title: title,
            target: item.target,
            fingerprint: guardIgnoreFingerprint(for: item),
            ignoredAt: now()
        )
        entries.removeAll { $0.id == item.id }
        entries.insert(entry, at: 0)
        store.save(entries)
        showNote(IgnoreNote(text: "\(title) ignored", undo: item.id))
    }

    /// undo restores a just-ignored Guard item and dismisses its note.
    public func undo(_ id: GuardItem.ID) {
        if note?.undo == id { note = nil }
        showAgain(id)
    }

    /// showAgain removes `id` from the ignored list so it shows in Guard again.
    public func showAgain(_ id: GuardItem.ID) {
        if note?.undo == id { note = nil }
        entries.removeAll { $0.id == id }
        store.save(entries)
    }

    private func showNote(_ newNote: IgnoreNote) {
        noteNumber += 1
        let current = noteNumber
        note = newNote
        Task { [sleep] in
            try? await sleep(Self.noteDuration)
            guard noteNumber == current else { return }
            note = nil
        }
    }
}
