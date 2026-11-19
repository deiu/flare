import Foundation

// The welcome window at the first launch (welcome design, sections 6 and 7).
// The model moves through the five pages and changes each setting through
// the model that owns it (FoldersModel, Teller, LoginModel), so the welcome
// keeps no second copy of a setting (spec 5).

/// WelcomePage is one page of the welcome, in the order it shows.
public enum WelcomePage: Sendable {
    case welcome, code, notifications, login, done
}

/// WelcomeStart is where a welcome starts: at the Welcome page for the full
/// welcome, or at the Login page for a welcome that shows only the Login
/// page and Done, after a welcome that ended outside the Applications
/// folders (R747).
public enum WelcomeStart: Sendable {
    case welcome, login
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
    /// The tries of a save that ends `locked`: the engine lock, or another
    /// action of the FoldersModel (the Folders tab) that holds the folders.
    /// The wait for an idle engine returns at once when a terminal holds the
    /// lock, so the bound keeps the save from going on with no end.
    static let saveTries = 5

    @Published public private(set) var page: WelcomePage
    /// The pages of this welcome, in order, for the page dots.
    public let pages: [WelcomePage]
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
    /// The read of the notification permission that the model starts when
    /// it is made. Until it ends, `Teller.permission` says `.notAsked` also
    /// on a Mac that answered, so the page after the code page waits for it.
    private let permissionRead: Task<Void, Never>
    /// The move from the code page to the next page, which waits for
    /// `permissionRead`. One move serves every press of the code page.
    private var leavingCode: Task<Void, Never>?
    /// The search for the suggestions, which runs off the main thread from
    /// the start of the model; nil for a welcome with no code page.
    private var suggestionsFound: Task<Void, Never>?
    /// The move from the Welcome page to the code page, which waits for
    /// `suggestionsFound`.
    private var leavingWelcome: Task<Void, Never>?

    /// Makes the model. `findSuggestions` gives the folders of the home
    /// folder that may hold code, and must not run on the main actor: the
    /// listing reads the disk, and the app makes the model before the menu
    /// bar shows. `start` is the first page; `waitForIdle` returns when no
    /// scan of the app holds the engine.
    public init(
        findSuggestions: @escaping @Sendable () async -> [FolderSuggestion], home: URL, picker: any FolderPicking,
        folders: FoldersModel, teller: Teller, login: LoginModel, start: WelcomeStart = .welcome,
        waitForIdle: @escaping () async -> Void
    ) {
        switch start {
        case .welcome:
            page = .welcome
            pages = [.welcome, .code, .notifications, .login, .done]
        case .login:
            page = .login
            pages = [.login, .done]
        }
        self.home = home
        self.picker = picker
        foldersModel = folders
        self.teller = teller
        self.login = login
        self.waitForIdle = waitForIdle
        rows = []
        loginAvailable = login.inApplications
        startAtLogin = login.inApplications
        // The model reads the permission itself and does not depend on the
        // launch order of the app. The read never asks (spec 4).
        permissionRead = Task { await teller.refreshPermission() }
        // A welcome of the Login page only has no code page to fill.
        if start == .welcome {
            suggestionsFound = Task { [weak self] in
                let found = await findSuggestions()
                self?.show(found)
            }
        }
    }

    /// show makes the rows of the suggestions. A folder with a repo is most
    /// likely code; one with none shows, but the person must choose it. A
    /// suggestion that is a row already is not shown twice.
    private func show(_ suggestions: [FolderSuggestion]) {
        let new = suggestions.filter { found in !rows.contains { $0.path == found.path } }
        rows = new.map {
            WelcomeRow(
                path: $0.path, repoCount: $0.repoCount, selected: $0.repoCount > 0,
                protected: FolderSuggestions.isProtected($0.path, home: home))
        } + rows
    }

    /// next is the main button: it applies the page, then moves on.
    public func next() async {
        switch page {
        case .welcome:
            await leaveWelcome().value
        case .code:
            startSave()
            await leaveCode().value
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
        case .welcome: leaveWelcome()
        case .code: leaveCode()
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

    /// leaveWelcome moves to the code page when the suggestions are found,
    /// and gives the task of that move. A selected row that came in while
    /// the code page showed could go out with a "Continue" that the person
    /// pressed before seeing it (R744). The search reads folder names only
    /// and stops at the limits of FolderSuggestions, so the wait is short.
    @discardableResult
    private func leaveWelcome() -> Task<Void, Never> {
        if let leavingWelcome { return leavingWelcome }
        let move = Task {
            await self.suggestionsFound?.value
            guard self.page == .welcome else { return }
            self.page = .code
        }
        leavingWelcome = move
        return move
    }

    /// leaveCode moves from the code page when the read of the permission
    /// has ended, and gives the task of that move. The notification page
    /// shows only when macOS has never asked: macOS shows its dialog once,
    /// so after an answer the page could only repeat it (spec 6.3). A read
    /// that got no answer within `Teller.permissionLimit` leaves
    /// `.notAsked`, so the page shows, and its button reads again before it
    /// asks.
    @discardableResult
    private func leaveCode() -> Task<Void, Never> {
        if let leavingCode { return leavingCode }
        let move = Task {
            await self.permissionRead.value
            guard self.page == .code else { return }
            self.page = self.teller.permission == .notAsked ? .notifications : .login
        }
        leavingCode = move
        return move
    }

    /// startSave sends the selected rows in a task of the model and returns
    /// at once, because "Continue" never waits for the engine (spec 7). With
    /// no row selected it sends nothing, as "Skip". The code page stays
    /// while the read of the permission runs, so the person can press
    /// "Continue" again; a save that runs already keeps its place, and no
    /// second change goes out next to it.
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

    /// waitForPage returns when the moves from the Welcome page and from the
    /// code page have ended, or at once when none started. Only the tests use
    /// it, because `skip()` starts a move and does not wait for it.
    func waitForPage() async {
        await leavingWelcome?.value
        await leavingCode?.value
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
