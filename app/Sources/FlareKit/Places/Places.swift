import Foundation

// The editor list of a repo (repo fix plan design, section 4.0, ruling
// R173). Flare keeps no list of editors: an editor is an app that macOS
// lists both for the folder and for plain text. The folder list alone holds
// VLC, QuickTime Player, Archive Utility and terminals, and the text list
// alone holds TextEdit and Pages, which cannot open a folder; the button
// opens the folder, and the person edits text there. The order is the
// person's earlier choices first, then the app used last, then the name.
// The default app of a manifest or of the folder sets no order: macOS opens
// go.mod with VLC (".mod" is also a music file) and a folder with Finder.
// Every read goes through EditorEnvironment, so a test gives the Mac it
// wants.

/// EditorApp is one editor: an app that can open a folder and plain text.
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

    /// editors gives the editors that can open `folder`, the best first.
    /// With a `repo`, the choice remembered for it leads, then the last
    /// choice overall. A remembered app that is not an editor of the folder
    /// now (gone, or not listed for the folder or for plain text) is left out.
    public func editors(folder: String, repo: String? = nil) -> [EditorApp] {
        let folderURL = URL(fileURLWithPath: folder, isDirectory: true)

        // The two lists are matched by the entry ID (the bundle ID, else the
        // path), the key that also keeps one entry per app, because the two
        // lists can spell the URL of one app in two ways.
        let opensText = Set(environment.appsThatOpenPlainText().compactMap(app).map(\.id))
        let candidates = environment.appsThatOpen(folderURL).compactMap(app).filter { opensText.contains($0.id) }
        // The date is read once for each candidate, and only for those,
        // because each read asks Spotlight for the metadata of a bundle.
        var byUse = candidates.map { (app: $0, used: environment.lastUsed($0.url)) }
        // macOS gives the apps in no set order, so the order is total: the
        // newest date first, an app with no date after the apps with one,
        // then the name, then the path for two apps with one name. Else
        // the menu could change between views.
        byUse.sort { a, b in
            switch (a.used, b.used) {
            case let (x?, y?) where x != y: return x > y
            case (.some, nil): return true
            case (nil, .some): return false
            default: break
            }
            switch a.app.name.localizedCaseInsensitiveCompare(b.app.name) {
            case .orderedAscending: return true
            case .orderedDescending: return false
            case .orderedSame: return a.app.url.path < b.app.url.path
            }
        }
        var known: [String: EditorApp] = [:]
        for candidate in byUse where known[candidate.app.id] == nil {
            known[candidate.app.id] = candidate.app
        }

        var order: [String] = []
        if let repo {
            order.append(contentsOf: store.string(forKey: repoKey(repo)).map { [$0] } ?? [])
        }
        order.append(contentsOf: store.string(forKey: lastKey).map { [$0] } ?? [])
        order.append(contentsOf: byUse.map(\.app.id))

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
