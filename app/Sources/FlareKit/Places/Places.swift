import Foundation

// The editor list of a repo (repo fix plan design, section 4.0). Flare keeps
// no list of editors: the list is what macOS says can open the folder. The
// order is the person's earlier choices first, then the app that macOS opens
// the manifest file with, then the app that opens the folder, then the rest
// by name. Every read goes through EditorEnvironment, so a test gives the
// Mac it wants.

/// EditorApp is one app that can open a folder.
public struct EditorApp: Sendable, Equatable, Identifiable {
    /// The bundle ID, else the app path.
    public let id: String
    /// The display name of the app.
    public let name: String
    public let url: URL

    public init(id: String, name: String, url: URL) {
        self.id = id
        self.name = name
        self.url = url
    }
}

/// EditorChooser makes the editor list and remembers the choice.
public struct EditorChooser {
    private let environment: EditorEnvironment
    private let store: ChoiceStore

    public init(environment: EditorEnvironment, store: ChoiceStore) {
        self.environment = environment
        self.store = store
    }

    /// editors gives the apps that can open `folder`, the best first. With a
    /// `repo`, the choice remembered for it leads. A remembered app that
    /// macOS no longer lists is skipped.
    public func editors(folder: String, manifest: String?, repo: String? = nil) -> [EditorApp] {
        let folderURL = URL(fileURLWithPath: folder, isDirectory: true)
        let manifestURL = manifest.map { URL(fileURLWithPath: $0, isDirectory: false) }

        var byName = environment.appsThatOpen(folderURL).compactMap(app)
        // macOS gives the apps in no set order, so two apps with one name
        // are ordered by path; else the menu could change between views.
        byName.sort {
            switch $0.name.localizedCaseInsensitiveCompare($1.name) {
            case .orderedAscending: true
            case .orderedDescending: false
            case .orderedSame: $0.url.path < $1.url.path
            }
        }
        var known: [String: EditorApp] = [:]
        for candidate in byName where known[candidate.id] == nil {
            known[candidate.id] = candidate
        }
        // The default apps lead even when the folder list leaves them out.
        let manifestDefault = manifestURL.flatMap { environment.defaultApp(for: $0) }.flatMap(app)
        let folderDefault = environment.defaultApp(for: folderURL).flatMap(app)
        for candidate in [manifestDefault, folderDefault].compactMap({ $0 }) where known[candidate.id] == nil {
            known[candidate.id] = candidate
        }

        var order: [String] = []
        if let repo {
            order.append(contentsOf: store.string(forKey: repoKey(repo)).map { [$0] } ?? [])
        }
        order.append(contentsOf: store.string(forKey: lastKey).map { [$0] } ?? [])
        order.append(contentsOf: [manifestDefault?.id, folderDefault?.id].compactMap { $0 })
        order.append(contentsOf: byName.map(\.id))

        var seen = Set<String>()
        return order.compactMap { id -> EditorApp? in
            guard let found = known[id], seen.insert(id).inserted else {
                return nil
            }
            return found
        }
    }

    /// remember keeps `app` as the choice for `repo` and as the last choice.
    public func remember(_ app: EditorApp, repo: String) {
        store.set(app.id, forKey: repoKey(repo))
        store.set(app.id, forKey: lastKey)
    }

    /// best gives the editor that the main button opens, or nil when macOS
    /// lists none.
    public func best(folder: String, manifest: String?, repo: String) -> EditorApp? {
        editors(folder: folder, manifest: manifest, repo: repo).first
    }

    private let lastKey = "editor.last"

    private func repoKey(_ repo: String) -> String {
        "editor.repo.\(repo)"
    }

    /// app makes the entry of an app URL, or nil for Finder, which opens a
    /// folder but is not an editor.
    private func app(_ url: URL) -> EditorApp? {
        let bundleID = environment.bundleID(of: url)
        if bundleID == "com.apple.finder" || url.lastPathComponent == "Finder.app" {
            return nil
        }
        return EditorApp(id: bundleID ?? url.path, name: environment.displayName(of: url), url: url)
    }
}
