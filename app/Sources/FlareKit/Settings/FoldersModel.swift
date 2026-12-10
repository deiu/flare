import Foundation

// The code folders of Settings (app stages 3 and 4 plan, Task 16;
// rulings R191, R195 and R199). The folders decide what the person's and the
// agent's scans read (engine design 12.5), so the engine changes them only
// through `folders set --app`, which works only when the signed Flare app
// starts the engine (ruling R189).
//
// An agent can start the real Flare itself, and the engine's parent check
// then passes for every command that Flare runs. So the folder list that
// this model sends comes only from an action of the person (the open panel
// and the remove button of this window, and "Continue" of the welcome
// window's code page, whose rows the person sees with their paths) and from
// the list that the engine stores, never from UserDefaults, launch
// arguments, the environment or a file, which another program can write.

/// FolderPicking asks the person for folders. The app shows the macOS open
/// panel; the tests use a fake, because a test must never open a window.
@MainActor
public protocol FolderPicking {
    /// pickFolders gives the folders that the person chose, or none when the
    /// person cancelled.
    func pickFolders() async -> [URL]
}

/// FoldersProblem is why the last action of the tab did not change the
/// folders, or why the tab cannot show them. The Agent access tab uses it
/// too, so both tabs say a refusal of `--app` in the same words.
public enum FoldersProblem: Sendable, Equatable {
    /// A scan holds the engine lock; nothing changed.
    case locked
    /// The engine could not confirm that the Flare app started it (ruling
    /// R189); nothing changed. `reason` is the engine's own, such as "this
    /// build of Flare is not signed". `command` makes the same change in a
    /// terminal after a typed yes, or is nil when the terminal form cannot
    /// carry the list.
    case refused(reason: String, command: String?)
    /// The engine failed, with its last line.
    case failed(String)
    /// The person chose an excluded folder that is not strictly inside a
    /// code folder, or that is a code folder or holds one (R843); nothing
    /// changed.
    case notInsideCodeFolder

    /// The sentence that the tab shows.
    public var sentence: String {
        switch self {
        case .locked: "A scan is running. Try again in a minute."
        case .refused(let reason, _):
            // A reason that ends a sentence of its own gets no second stop.
            "Flare could not confirm this change: \(reason)" + (reason.hasSuffix(".") ? "" : ".")
        case .failed(let line): line
        case .notInsideCodeFolder: "Choose a folder inside a code folder. It must not be a code folder or hold one."
        }
    }
}

/// FoldersAddResult is how a confirmed add of the welcome window ended
/// (welcome design, section 7). The welcome tries again only after
/// `locked`, so every lock is `locked` and never a problem.
public enum FoldersAddResult: Equatable, Sendable {
    /// The engine stored the new list, and a scan was asked for.
    case added
    /// Every folder was in the list already, or none was given; nothing
    /// was sent and no scan was asked for.
    case unchanged
    /// The engine lock, or another action of the model, kept the change
    /// out; nothing changed, and the same add can be tried again.
    case locked
    /// Any other end; the Folders tab shows the problem too.
    case problem(FoldersProblem)
}

/// FoldersPlace is the control of the Code folders tab that an action used,
/// so the tab shows a problem next to it (R660, R843).
public enum FoldersPlace: Sendable, Equatable {
    /// The list of the code folders.
    case folders
    /// The list of the excluded folders.
    case excluded
    /// The switch "Scan Git worktrees".
    case worktrees
}

/// FoldersModel is the Code folders tab: the stored folders, the add and
/// remove actions, the excluded folders (R843), and the switch that says
/// whether the code scan reads linked Git worktrees (R660).
@MainActor
public final class FoldersModel: ObservableObject {
    /// The folders as the engine stores them, in their order.
    @Published public private(set) var folders: [String] = []
    /// True once a read of the engine's settings gave the folders. Until
    /// then an empty list says nothing, so the tab does not show its empty
    /// view and its "Add Folder…" before the first read ends.
    @Published public private(set) var hasRead = false
    /// Whether the code scan also reads each linked Git worktree, as the
    /// engine stores it (R660). The switch shows only this value, so it
    /// never shows a state that the engine did not store.
    @Published public private(set) var scanWorktrees = false
    /// The folders inside the code folders that no scan reads, as the
    /// engine stores them, in their order (R843).
    @Published public private(set) var excluded: [String] = []
    /// Why the last action changed nothing, or nil.
    @Published public private(set) var problem: FoldersProblem? {
        // Each problem notes the action that set it, so the tab can show
        // it next to the control that the person used (R660), and whether
        // a load set it, which a later load may clear.
        didSet {
            problemPlace = acting
            problemFromLoad = inLoad
        }
    }
    /// The control whose action set `problem`. The tab shows a problem of
    /// the code folders at the end of their list, one of the excluded
    /// folders at the end of theirs, and one of the switch under the
    /// switch, where a list of many folders cannot push it out of sight.
    @Published public private(set) var problemPlace: FoldersPlace = .folders
    /// The control of the action that runs, so the didSet of `problem` can
    /// tell where a problem belongs. A load and a folder change use the
    /// code folders.
    private var acting: FoldersPlace = .folders
    /// True while load shows its read, so the didSet of `problem` can tell
    /// a problem of a read from one of an action of the person.
    private var inLoad = false
    /// True when a load set `problem`.
    private var problemFromLoad = false
    /// True while an action reads or changes the folders. The tab turns its
    /// buttons off then, and a second action does nothing, so the app never
    /// runs a second engine process that would only meet the lock.
    @Published public private(set) var busy = false

    /// The number of actions that started, so a load can tell that an
    /// action began while it read.
    private var actions = 0

    private let runner: any SettingsRunning
    private let picker: any FolderPicking
    private let engine: URL?
    private let scanNow: () -> Void

    /// Makes the model. `picker` asks the person for folders; `engine` is
    /// the engine binary, named in the terminal command of a refused change
    /// (nil gives no command); `scanNow` starts a scan through the app's
    /// scheduler after each change (ruling R195), so no second scan runs next
    /// to the app's own.
    public init(
        runner: some SettingsRunning, picker: some FolderPicking, engine: URL? = nil,
        scanNow: @escaping () -> Void
    ) {
        self.runner = runner
        self.picker = picker
        // On macOS 15, Bundle.url(forAuxiliaryExecutable:) gives a URL
        // relative to the MacOS folder, whose path(percentEncoded:) is only "flare-engine";
        // the terminal command needs the full path.
        self.engine = engine?.absoluteURL
        self.scanNow = scanNow
    }

    /// load reads the stored folders. The tab calls it each time it shows,
    /// because a terminal or another Flare can change them, and the app at
    /// launch and after each scan. A read that works clears a lock, which is
    /// over then, and the failure of an earlier load. The refusal or the
    /// failure of an action stays until the person acts again: the app reads
    /// after each scan, so a read that cleared it would take the reason away
    /// before the person opens the tab (welcome design, section 7).
    public func load() async {
        // A read changes nothing, so it does not turn the buttons off. An
        // action reads the list itself when it ends, so a load that starts
        // while one runs has nothing to add, and its answer could be older
        // than the action's. For the same reason the answer of a load is
        // dropped when an action started during the read.
        guard !busy else { return }
        let started = actions
        let result = await runner.settings()
        // A tab switch cancels the read, and the runner then stops the
        // engine; that is no problem to show.
        guard !Task.isCancelled, actions == started, !busy else { return }
        // A failed read does not replace the reason of an action: the next
        // good read would clear the failure of the read, and the reason
        // would be gone with it.
        if case .failure = result, let problem, problem != .locked, !problemFromLoad { return }
        inLoad = true
        let shown = show(result)
        inLoad = false
        // Only a change of the value is assigned: the didSet would move a
        // problem of the switch or of the excluded folders to the list.
        if shown != nil, problem == .locked || problemFromLoad {
            problem = nil
        }
    }

    /// add opens the open panel and adds the chosen folders to the stored
    /// list. The person's choice in the panel is the confirmation: the panel
    /// is a system window that only a person drives, so no second dialog
    /// follows (ruling R191).
    public func add() async {
        guard !busy else { return }
        busy = true
        actions += 1
        defer { busy = false }
        let chosen = await picker.pickFolders().map(Self.path(of:))
        // A cancel is no confirmation: the engine is not even read.
        guard !chosen.isEmpty else { return }
        _ = await merge(chosen)
    }

    /// addConfirmed adds `paths` to the stored list with no open panel. Only
    /// "Continue" of the welcome window's code page calls it, with the rows
    /// that the person saw there with their paths and left selected: that
    /// press is the confirmation (welcome design, section 6.2, which changes
    /// ruling R191). A caller must never pass paths from UserDefaults, launch
    /// arguments, the environment or a file. The paths go as given, because
    /// the person confirmed those exact rows.
    public func addConfirmed(_ paths: [String]) async -> FoldersAddResult {
        // The busy action holds the folders as the lock would, and its end
        // may not include these paths, so the welcome must try again.
        guard !busy else { return .locked }
        // No row selected is no confirmation, as a cancel of the panel.
        guard !paths.isEmpty else { return .unchanged }
        busy = true
        actions += 1
        defer { busy = false }
        return await merge(paths)
    }

    /// merge adds `chosen` to the list that the engine stores now and
    /// stores the result. The panel and the welcome share it, so both
    /// change the folders in one way.
    private func merge(_ chosen: [String]) async -> FoldersAddResult {
        guard let stored = await read()?.folders else {
            // read showed why; a lock is `locked`, so the welcome tries again.
            return problem == .locked ? .locked : .problem(problem ?? .failed("Flare could not read the folders"))
        }
        var list = stored
        for folder in chosen where !list.contains(folder) {
            list.append(folder)
        }
        // Every chosen folder is there already: the list that the person
        // asked for is stored, so an older problem no longer holds.
        guard list != stored else {
            problem = nil
            return .unchanged
        }
        switch await change(to: list) {
        case nil: return .added
        case .locked: return .locked
        case let problem?: return .problem(problem)
        }
    }

    /// remove takes `folder` out of the stored list. It needs no dialog: it
    /// narrows what Flare reads, and the person can add the folder again
    /// (ruling R191).
    public func remove(_ folder: String) async {
        guard !busy else { return }
        busy = true
        actions += 1
        defer { busy = false }
        guard let stored = await read()?.folders else { return }
        let list = stored.filter { $0 != folder }
        guard list != stored else { return }
        _ = await change(to: list)
    }

    /// addExcluded opens the open panel and adds the chosen folders to the
    /// stored excluded folders (R843). The choice in the panel is the
    /// confirmation, as for a code folder (ruling R191). Each chosen folder
    /// must lie strictly inside one of the code folders that the engine
    /// stores now; when one does not, nothing changes and the tab says so.
    public func addExcluded() async {
        guard !busy else { return }
        busy = true
        actions += 1
        acting = .excluded
        defer {
            busy = false
            acting = .folders
        }
        let chosen = await picker.pickFolders().map(Self.path(of:))
        guard !chosen.isEmpty else { return }
        // The check and the list start from a fresh read, as a folder change
        // does: a terminal may have changed the folders since.
        guard let stored = await read() else { return }
        guard chosen.allSatisfy({ Self.canExclude($0, codeFolders: stored.folders) }) else {
            problem = .notInsideCodeFolder
            return
        }
        var list = stored.excludedFolders
        for folder in chosen where !list.contains(folder) {
            list.append(folder)
        }
        guard list != stored.excludedFolders else {
            problem = nil
            return
        }
        await changeExcluded(to: list)
    }

    /// removeExcluded takes `folder` out of the excluded folders. It needs
    /// no dialog: it widens what Flare reads back to the code folders that
    /// the person chose.
    public func removeExcluded(_ folder: String) async {
        guard !busy else { return }
        busy = true
        actions += 1
        acting = .excluded
        defer {
            busy = false
            acting = .folders
        }
        guard let stored = await read()?.excludedFolders else { return }
        let list = stored.filter { $0 != folder }
        guard list != stored else { return }
        await changeExcluded(to: list)
    }

    /// setWorktrees turns the scan of linked Git worktrees on or off (R660)
    /// with `worktrees on --app` or `worktrees off --app`. The press on the
    /// switch is the confirmation, as the open panel is for a folder: the
    /// setting only widens or narrows the code that the scans read, inside
    /// the folders that the person chose. It reads nothing first, because
    /// the command sets the state and does not toggle it.
    public func setWorktrees(_ on: Bool) async {
        guard !busy else { return }
        busy = true
        actions += 1
        acting = .worktrees
        defer {
            busy = false
            acting = .folders
        }
        switch await runner.worktrees(on) {
        case .done:
            problem = nil
            scanWorktrees = on
            // The change is stored; a read after it that fails says nothing
            // about the change, so the switch keeps the state that it sent.
            if case .success(let settings) = await runner.settings() {
                scanWorktrees = settings.scanWorktrees
            }
            // The scan reads or skips the worktrees at once, and the app's
            // watch list follows the code folders, as after a folder change
            // (ruling R195).
            scanNow()
        case .locked:
            problem = .locked
        case .refused(let reason):
            // The engine takes the same change in a terminal, where the
            // person types yes, as for a folder change (ruling R189).
            problem = .refused(reason: reason, command: worktreesCommand(on))
        case .failed(let line):
            problem = .failed(line)
        case .changed:
            // Only an ignore gives exit 7; a worktree change never does, so
            // it is a failure like any other unknown end.
            problem = .failed("Flare could not change the worktree setting (exit 7)")
        }
    }

    /// read gives the folders that the engine stores now and shows them, or
    /// nil after it shows why it could not. Each change starts from this
    /// read and not from the list on screen: a terminal may have changed the
    /// folders since, and a list that the app failed to read must never be
    /// sent as the whole list.
    private func read() async -> EngineSettings? {
        show(await runner.settings())
    }

    /// show shows the folders of a settings read and gives the settings, or
    /// shows why the read gave none and gives nil.
    private func show(_ result: Result<EngineSettings, CommandError>) -> EngineSettings? {
        switch result {
        case .success(let settings):
            folders = settings.folders
            excluded = settings.excludedFolders
            scanWorktrees = settings.scanWorktrees
            // Only a read that works says that the list is empty. After a
            // failed read the list is unknown, so the tab must not offer
            // "Add Folder…" as if the person had no folder.
            hasRead = true
            return settings
        case .failure(.locked):
            problem = .locked
        case .failure(.failed(let line)):
            problem = .failed(line)
        }
        return nil
    }

    /// change stores `list` as the whole folder list. After a change the
    /// engine stores, the model reads the list again, because the engine
    /// stores absolute paths, and starts a scan, so the lists show the code
    /// of the new folders (ruling R195). It gives the problem that it shows,
    /// or nil when the engine stored the list, so that the welcome learns
    /// how its add ended.
    private func change(to list: [String]) async -> FoldersProblem? {
        switch await runner.setFolders(list) {
        case .done:
            problem = nil
            folders = list
            // The change is stored; a read after it that fails says nothing
            // about the change, so the tab keeps the list that it sent.
            if case .success(let settings) = await runner.settings() {
                folders = settings.folders
            }
            scanNow()
        case .locked:
            problem = .locked
        case .refused(let reason):
            problem = .refused(reason: reason, command: terminalCommand(list))
        case .failed(let line):
            problem = .failed(line)
        case .changed:
            // Only an ignore gives exit 7; a folders change never does, so
            // it is a failure like any other unknown end.
            problem = .failed("Flare could not change the folders (exit 7)")
        }
        return problem
    }

    /// changeExcluded stores `list` as the whole list of excluded folders,
    /// with the same ends as a change of the code folders: after a change
    /// that the engine stores, a read and a scan (ruling R195), because the
    /// scans stop or start reading those folders.
    private func changeExcluded(to list: [String]) async {
        switch await runner.setExcluded(list) {
        case .done:
            problem = nil
            excluded = list
            if case .success(let settings) = await runner.settings() {
                excluded = settings.excludedFolders
            }
            scanNow()
        case .locked:
            problem = .locked
        case .refused(let reason):
            problem = .refused(reason: reason, command: terminalCommand(list, verb: "exclude"))
        case .failed(let line):
            problem = .failed(line)
        case .changed:
            problem = .failed("Flare could not change the excluded folders (exit 7)")
        }
    }

    /// terminalCommand gives the command that stores `list` from a terminal,
    /// where the person types yes. That form takes one argument and splits
    /// it at commas, without the spaces around each part, so a list with a
    /// comma in a folder name, or a space at either end of one, gets no
    /// command.
    ///
    /// A path with a control character gets no command either. A terminal
    /// takes the control characters of a paste as keys: with bracketed
    /// paste off, or after a name that holds ESC[201~ and so ends the paste
    /// early, a folder name with Ctrl-U, a command and a carriage return
    /// would run that command when the person pastes. Quotes do not stop
    /// this, because the line editor reads the keys before the shell parses
    /// the line.
    ///
    /// `verb` is `set` for the code folders and `exclude` for the excluded
    /// folders, which follow the same rules.
    private func terminalCommand(_ list: [String], verb: String = "set") -> String? {
        guard let engine else { return nil }
        let enginePath = engine.path(percentEncoded: false)
        let carried = list.allSatisfy { folder in
            !folder.contains(",") && folder.trimmingCharacters(in: .whitespacesAndNewlines) == folder
        }
        guard carried, !([enginePath] + list).contains(where: Self.hasControl) else { return nil }
        let quote = Copied.shellQuote
        return "\(quote(enginePath)) folders \(verb) \(quote(list.joined(separator: ",")))"
    }

    /// worktreesCommand gives the command that sets the worktree setting
    /// from a terminal, where the person types yes. Only the engine path is
    /// text from outside, so it gets the same control character check as
    /// the folder command.
    private func worktreesCommand(_ on: Bool) -> String? {
        guard let engine else { return nil }
        let enginePath = engine.path(percentEncoded: false)
        guard !Self.hasControl(enginePath) else { return nil }
        return "\(Copied.shellQuote(enginePath)) worktrees \(on ? "on" : "off")"
    }

    /// hasControl says whether `text` holds a control character (Unicode
    /// category Cc): newline, carriage return, tab, ESC and the C1 controls.
    /// It calls the check of the copied text (Copied.holdsControl), so the
    /// tabs and the plan view keep one rule (rulings R247 and R291).
    static func hasControl(_ text: String) -> Bool {
        Copied.holdsControl(text)
    }

    /// canExclude says whether `path` can be an excluded folder: it lies
    /// strictly inside one of `codeFolders`, and it is no code folder and
    /// holds none. The walk reads a code folder in full from its own root,
    /// so an exclusion at or above one would leave it read while the tab
    /// says that Flare does not scan it. The compare is by whole path parts
    /// (/a/dev2 is not inside /a/dev) after links are resolved on both
    /// sides, because the engine resolves them before the walk, and the
    /// open panel can give the resolved form of a stored link.
    static func canExclude(_ path: String, codeFolders: [String]) -> Bool {
        let parts = components(path)
        let codes = codeFolders.map(components)
        let inside = codes.contains { parts.count > $0.count && Array(parts.prefix($0.count)) == $0 }
        let holds = codes.contains { $0.count >= parts.count && Array($0.prefix(parts.count)) == parts }
        return inside && !holds
    }

    /// components gives the parts of `path` with its links resolved.
    private static func components(_ path: String) -> [String] {
        URL(filePath: path).standardizedFileURL.resolvingSymlinksInPath().pathComponents
    }

    /// path gives the path of a chosen folder as the engine stores it: the
    /// open panel gives a directory URL, which ends in a slash, and the
    /// engine stores the absolute path without it. Links are left as they
    /// are, as the engine leaves them.
    static func path(of url: URL) -> String {
        let path = url.standardizedFileURL.path(percentEncoded: false)
        guard path.count > 1, path.hasSuffix("/") else { return path }
        return String(path.dropLast())
    }
}
