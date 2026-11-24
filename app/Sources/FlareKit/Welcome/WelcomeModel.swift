import Foundation

// The welcome window at the first launch (welcome design, sections 6 and 7).
// The model moves through the five pages, and back (R776), and changes each
// setting through the model that owns it (FoldersModel, Teller, LoginModel,
// AgentModel), so the welcome keeps no second copy of a setting (spec 5).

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
    /// True while the move from the Welcome page or from the code page
    /// waits (for the suggestions, or for the read of the permission).
    /// "Back" is off then, so a move that ends after it cannot put the
    /// person on a page that they left (R776).
    @Published public private(set) var moving = false
    /// The pages that showed before this one, the last one last. "Back"
    /// goes to the last one, which is not always the page before in
    /// `pages`: the Notifications page shows only when macOS has not asked.
    @Published public private(set) var shown: [WelcomePage] = []
    /// The number of page changes, so a press that waits can tell that the
    /// person left its page and came back with "Back" while it waited.
    private var visit = 0
    /// The agent access of the Done page (R778): the same model as the
    /// Agent Access tab of Settings, so both show one state. Nil when the
    /// engine is missing; the page then has no switch.
    public let agent: AgentModel?

    private let home: URL
    private let picker: any FolderPicking
    private let foldersModel: FoldersModel
    private let teller: Teller
    private let login: LoginModel
    private let waitForIdle: () async -> Void
    /// The save of the code folders. The model owns it, not the view, so it
    /// ends also after the person closes the window (spec 7). It is nil
    /// again once its last save has ended.
    private var saveTask: Task<Void, Never>?
    /// The rows of the save that runs, or of the last save.
    private var sentPaths: [String] = []
    /// The rows of a "Continue" that came while a save ran, after "Back";
    /// the save sends them when it ends (R776).
    private var nextPaths: [String]?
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
    /// scan of the app holds the engine. `agent` is the model of agent
    /// access, nil when the engine is missing.
    public init(
        findSuggestions: @escaping @Sendable () async -> [FolderSuggestion], home: URL, picker: any FolderPicking,
        folders: FoldersModel, teller: Teller, login: LoginModel, agent: AgentModel? = nil,
        start: WelcomeStart = .welcome, waitForIdle: @escaping () async -> Void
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
        self.agent = agent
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
            let pressed = visit
            await teller.start()
            // A "Not now" during the macOS dialog has moved on already. After
            // "Not now" and then "Back", the page shows again as a new visit,
            // and the late answer must not move it (R776).
            if visit == pressed { go(to: .login) }
        case .login:
            if loginAvailable { login.set(startAtLogin) }
            go(to: .done)
        case .done:
            break
        }
    }

    /// skip moves on and applies nothing.
    public func skip() {
        switch page {
        case .welcome: leaveWelcome()
        case .code:
            // "Skip" sends nothing, so rows that a "Continue" left for after
            // the running save do not go out either: the newest choice wins
            // (R776).
            nextPaths = nil
            leaveCode()
        case .notifications: go(to: .login)
        case .login: go(to: .done)
        case .done: break
        }
    }

    /// canGoBack is true when "Back" works: a page showed before this one,
    /// and no move waits.
    public var canGoBack: Bool { !shown.isEmpty && !moving }

    /// back goes to the page that showed before this one (R776). It undoes
    /// nothing: folders that "Continue" sent stay sent, and a save that
    /// runs goes on; an answer to macOS stays; the login switch keeps its
    /// state. It does nothing while a move waits.
    public func back() {
        guard canGoBack, let previous = shown.popLast() else { return }
        visit += 1
        page = previous
    }

    /// go shows `next` and keeps the page that showed, for "Back".
    private func go(to next: WelcomePage) {
        shown.append(page)
        visit += 1
        page = next
    }

    /// setAgentAccess is the switch of the Done page (R778). It goes
    /// through the AgentModel of the Settings tab: on asks with the dialog
    /// of R191 first and runs `agent enable --app` only after "Turn on";
    /// off runs `agent disable`. The first scan holds the engine lock on
    /// most Macs while the welcome shows, so a lock waits for an idle
    /// engine, as the folder save does (R744), and the person never sees
    /// "A scan is running" here.
    public func setAgentAccess(_ on: Bool) async {
        guard let agent else { return }
        if on {
            await agent.turnOn(waitForIdle: waitForIdle)
        } else {
            await agent.turnOff(waitForIdle: waitForIdle)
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
        moving = true
        let move = Task {
            await self.suggestionsFound?.value
            // The move ends here, so a "Continue" after "Back" starts a new
            // one and does not get this finished task.
            self.leavingWelcome = nil
            self.moving = self.leavingCode != nil
            guard self.page == .welcome else { return }
            self.go(to: .code)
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
        moving = true
        let move = Task {
            await self.permissionRead.value
            self.leavingCode = nil
            self.moving = self.leavingWelcome != nil
            guard self.page == .code else { return }
            self.go(to: self.teller.permission == .notAsked ? .notifications : .login)
        }
        leavingCode = move
        return move
    }

    /// startSave sends the selected rows in a task of the model and returns
    /// at once, because "Continue" never waits for the engine (spec 7). With
    /// no row selected it sends nothing, as "Skip". The code page stays
    /// while the read of the permission runs, so the person can press
    /// "Continue" again, and "Back" brings the page again (R776). The same
    /// rows again send nothing, except after a failed save. A save that
    /// runs keeps its place, and no second change goes out next to it: the
    /// newest other rows go out after it ends, and the save adds them to
    /// the stored folders, so a row that the person cleared after a save
    /// stays stored.
    private func startSave() {
        let paths = rows.filter(\.selected).map(\.path)
        guard !paths.isEmpty else {
            // No row is "Skip": it adds nothing, so older rows that wait for
            // the running save do not go out either (R776).
            nextPaths = nil
            return
        }
        if paths == sentPaths, folders != .failed {
            nextPaths = nil
            return
        }
        if saveTask != nil {
            nextPaths = paths
            return
        }
        // The rows and the state are set at the press, not in the task, so
        // a double press sees this save and sends nothing, also before the
        // task starts (R776).
        sentPaths = paths
        folders = .saving
        saveTask = Task { await self.saveInTurn(paths) }
    }

    /// saveInTurn saves `first`, then the rows that a later "Continue" left
    /// in `nextPaths`, one save at a time.
    private func saveInTurn(_ first: [String]) async {
        var current = first
        while true {
            await save(current)
            guard let next = nextPaths else { break }
            nextPaths = nil
            sentPaths = next
            folders = .saving
            current = next
        }
        saveTask = nil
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

/// welcomePrivacyPoints are the two privacy points of the done page
/// (owner, 2026-11-24). Each is true of the code (R777): the app and the
/// engine send requests only to the feed and to the update address, and the
/// update check sends no system profile, so no request holds the list of
/// what the Mac has; an agent reads the findings only after the person
/// turns access on, and the agent, not Flare, sends them. No part of Flare
/// runs a command of a fix: the app only opens and copies, and the MCP
/// server has no tool that changes the Mac.
public let welcomePrivacyPoints = [
    "Flare never sends the list of what you have. It downloads only public vulnerability data and its own updates.",
    "Flare never runs a fix by itself. It shows the steps, and you choose.",
]

/// welcomeDoneLines gives the status lines of the done page: one line while
/// the first scan has given no result, then the line of a folder save that
/// runs (spec 6.5 and 7). A save that failed has its own row with a button
/// (`welcomeFoldersFailedRow`). The page no longer says what the first scan
/// found, because at that time only the Mac part has run, so a count read
/// as the count of the whole Mac and code (owner, 2026-11-24; R777).
public func welcomeDoneLines(screen: Screen, folders: WelcomeFolders) -> [String] {
    var lines: [String] = []
    if screen.state == .firstScan {
        lines.append(
            screen.footerError == nil
                ? "Flare is still checking your Mac. Click the icon to see the results."
                : "Flare could not finish its first scan. It tries again later.")
    }
    if folders == .saving || (folders == .saved && screen.scanning) {
        lines.append("Your code is checked next.")
    }
    return lines
}

/// welcomeFoldersFailedRow gives the line of the done page for code folders
/// that the engine did not store (spec 7), or nil when the save did not
/// fail. The page shows it in one row with its "Open Settings" button, so
/// the line no longer says "Open Settings to add them." and the button
/// needs no row of its own (R781).
public func welcomeFoldersFailedRow(_ folders: WelcomeFolders) -> String? {
    folders == .failed ? "Flare could not save your code folders." : nil
}
