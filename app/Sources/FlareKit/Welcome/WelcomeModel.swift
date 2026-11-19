import Foundation

// The welcome window at the first launch (welcome design, sections 6 and 7).
// The model moves through the five pages and changes each setting through
// the model that owns it (FoldersModel, Teller, LoginModel), so the welcome
// keeps no second copy of a setting (spec 5).

/// WelcomePage is one page of the welcome, in the order it shows.
public enum WelcomePage: Sendable {
    case welcome, code, notifications, login, done
}

/// WelcomeFolders is how the save of the code folders goes.
public enum WelcomeFolders: Equatable, Sendable {
    /// No folder was sent: none was selected, or the code page was skipped.
    case none
    /// The save runs; it may wait for the first scan to free the engine.
    case saving
    /// The engine stores the folders, and a scan of them was asked for.
    case saved
    /// The engine refused or failed, or stayed locked; the Folders tab shows
    /// why.
    case failed
}

/// WelcomeRow is one folder of the code page.
public struct WelcomeRow: Identifiable, Equatable, Sendable {
    public var id: String { path }
    public let path: String
    /// The number of Git repos in a suggestion, or nil for a folder that the
    /// person chose, which Flare did not count.
    public let repoCount: Int?
    public var selected: Bool
    /// True under Documents, Desktop or Downloads, where macOS asks the
    /// person before Flare reads the folder.
    public let protected: Bool
}

/// WelcomeModel drives the pages of the welcome window.
@MainActor
public final class WelcomeModel: ObservableObject {
    /// The tries of a save that meets the engine lock. The wait for an idle
    /// engine returns at once when a terminal holds the lock, so the bound
    /// keeps the save from going on with no end.
    static let saveTries = 5

    @Published public private(set) var page: WelcomePage = .welcome
    @Published public private(set) var rows: [WelcomeRow]
    @Published public private(set) var folders: WelcomeFolders = .none
    /// The switch "Start Flare at login": on by default (owner), and off
    /// where macOS refuses a login item.
    @Published public var startAtLogin: Bool
    /// False when Flare is outside the Applications folders, where macOS
    /// refuses a login item (spec 6.4).
    public let loginAvailable: Bool

    private let home: URL
    private let picker: any FolderPicking
    private let foldersModel: FoldersModel
    private let teller: Teller
    private let login: LoginModel
    private let waitForIdle: () async -> Void
    /// The save of the code folders. The model owns it, not the view, so it
    /// ends also after the person closes the window (spec 7).
    private var saveTask: Task<Void, Never>?

    /// Makes the model. `suggestions` are the folders of the home folder
    /// that may hold code; `waitForIdle` returns when no scan of the app
    /// holds the engine.
    public init(
        suggestions: [FolderSuggestion], home: URL, picker: any FolderPicking, folders: FoldersModel,
        teller: Teller, login: LoginModel, waitForIdle: @escaping () async -> Void
    ) {
        self.home = home
        self.picker = picker
        foldersModel = folders
        self.teller = teller
        self.login = login
        self.waitForIdle = waitForIdle
        // A folder with a repo is most likely code; one with none shows, but
        // the person must choose it.
        rows = suggestions.map {
            WelcomeRow(
                path: $0.path, repoCount: $0.repoCount, selected: $0.repoCount > 0,
                protected: FolderSuggestions.isProtected($0.path, home: home))
        }
        loginAvailable = login.inApplications
        startAtLogin = login.inApplications
    }

    /// next is the main button: it applies the page, then moves on.
    public func next() async {
        switch page {
        case .welcome:
            page = .code
        case .code:
            startSave()
            page = pageAfterCode
        case .notifications:
            await teller.start()
            // A "Not now" during the macOS dialog has moved on already.
            if page == .notifications { page = .login }
        case .login:
            if loginAvailable { login.set(startAtLogin) }
            page = .done
        case .done:
            break
        }
    }

    /// skip moves on and applies nothing.
    public func skip() {
        switch page {
        case .welcome: page = .code
        case .code: page = pageAfterCode
        case .notifications: page = .login
        case .login: page = .done
        case .done: break
        }
    }

    /// toggle selects or clears the row of `path`.
    public func toggle(_ path: String) {
        guard let index = rows.firstIndex(where: { $0.path == path }) else { return }
        rows[index].selected.toggle()
    }

    /// chooseFolder opens the folder picker. Each chosen folder becomes a
    /// selected row; a folder that is a row already is selected.
    public func chooseFolder() async {
        // The path is made as the Folders tab makes it, so the row shows and
        // sends the path that the engine stores.
        for path in await picker.pickFolders().map(FoldersModel.path(of:)) {
            if let index = rows.firstIndex(where: { $0.path == path }) {
                rows[index].selected = true
            } else {
                rows.append(
                    WelcomeRow(
                        path: path, repoCount: nil, selected: true,
                        protected: FolderSuggestions.isProtected(path, home: home)))
            }
        }
    }

    /// The notification page shows only when macOS has never asked: macOS
    /// shows its dialog once, so after an answer the page could only repeat
    /// it (spec 6.3).
    private var pageAfterCode: WelcomePage {
        teller.permission == .notAsked ? .notifications : .login
    }

    /// startSave sends the selected rows in a task of the model and returns
    /// at once, because "Continue" never waits for the engine (spec 7). With
    /// no row selected it sends nothing, as "Skip". A save that runs already
    /// keeps its place, so no second change goes out next to it.
    private func startSave() {
        let paths = rows.filter(\.selected).map(\.path)
        guard !paths.isEmpty, saveTask == nil else { return }
        folders = .saving
        saveTask = Task { await self.save(paths) }
    }

    /// save adds `paths` to the stored folders. The first scan holds the
    /// engine lock on most Macs, so a lock waits for an idle engine and
    /// tries again, and the person never sees "A scan is running". Any other
    /// end is final: the Folders tab shows the problem.
    private func save(_ paths: [String]) async {
        for attempt in 1...Self.saveTries {
            switch await foldersModel.addConfirmed(paths) {
            case .added, .unchanged:
                folders = .saved
                return
            case .problem:
                folders = .failed
                return
            case .locked:
                if attempt < Self.saveTries { await waitForIdle() }
            }
        }
        folders = .failed
    }

    /// waitForSave returns when the save of the folders has ended, or at
    /// once when none started. Only the tests use it.
    func waitForSave() async {
        await saveTask?.value
    }
}

/// welcomeDoneLines gives the lines of the done page: what the first scan
/// found, then what happens to the code folders (spec 6.5 and 7).
public func welcomeDoneLines(screen: Screen, folders: WelcomeFolders) -> [String] {
    var lines: [String] = []
    switch screen.state {
    case .firstScan:
        lines.append(
            screen.footerError == nil
                ? "Flare is still checking your Mac."
                : "Flare could not finish its first scan. It tries again later.")
    case .things:
        let all = UrgencyTab.allCases.reduce(0) { $0 + (screen.tabs[$1]?.count ?? 0) }
        let urgent = screen.tabs[.urgent]?.count ?? 0
        lines.append(all == 1 ? "Flare found 1 thing to fix." : "Flare found \(all) things to fix.")
        switch urgent {
        case 0: lines.append("None of them is urgent.")
        case 1: lines.append("1 of them is urgent.")
        default: lines.append("\(urgent) of them are urgent.")
        }
    case .allClear:
        lines.append("Flare found nothing to fix on this Mac.")
    case .needsUpdate:
        // The app cannot read this output, so it says nothing about it; the
        // popover asks for an update.
        break
    }
    if folders == .saving || (folders == .saved && screen.scanning) {
        lines.append("Your code is checked next.")
    }
    if folders == .failed {
        lines.append("Flare could not save your code folders. Open Settings to add them.")
    }
    return lines
}
