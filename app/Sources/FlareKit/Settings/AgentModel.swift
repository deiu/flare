import Foundation

// Agent access in Settings and on the Done page of the welcome
// window, which share one model (app stages 3 and 4 plan, Task 17; rulings
// R191 and R778; engine design 12.2 to 12.6). With access on, the local agent
// reads Flare's findings over the MCP server and sends them to its model
// provider, the one accepted exception to "the inventory stays on the Mac".
// So the engine turns access on without its typed yes only through
// `agent enable --app`, which works only when the signed Flare app starts
// the engine (ruling R189), and the app turns it on only after the person
// confirmed the warning in its dialog.
//
// An agent can start the real Flare itself, and the engine's parent check
// then passes for every command that Flare runs. So this model runs
// `agent enable --app` only when the person pressed "Turn on" in the dialog
// that `turnOn` showed, and never from UserDefaults, launch arguments, the
// environment or a file, which another program can write.

/// AccessConfirming asks the person whether agent access may go on, with
/// the warning (ruling R191). The app shows the alert of `makeAccessAlert`
/// as a sheet on the welcome window (R779), and the Agent Access tab of the
/// pane draws the same question on the panel (R838); the tests use a fake,
/// because a test must never open a window.
@MainActor
public protocol AccessConfirming {
    /// confirmAccess gives true only when the person pressed "Turn on".
    /// A cancel, Return, Escape or a window that cannot hold the sheet gives
    /// false.
    func confirmAccess() async -> Bool
}

/// AgentSetup is what `flare-engine agent setup --format json` prints: the
/// setup of each agent that reads a text, one text for each (R700). The
/// engine writes the texts, so the app adds no configuration of its own.
public struct AgentSetup: Decodable, Equatable, Sendable {
    public let claudeCode: String
    public let cursor: String
    public let codex: String
    public let grokBuild: String

    enum CodingKeys: String, CodingKey {
        case claudeCode = "claude_code"
        case cursor
        case codex
        case grokBuild = "grok_build"
    }

    public init(claudeCode: String, cursor: String, codex: String, grokBuild: String) {
        self.claudeCode = claudeCode
        self.cursor = cursor
        self.codex = codex
        self.grokBuild = grokBuild
    }
}

/// AgentChoice is the agent that the picker "Connect an agent" shows the
/// setup of (R700).
public enum AgentChoice: String, CaseIterable, Sendable {
    case claudeDesktop
    case claudeCode
    case cursor
    case codex
    case grokBuild

    /// The words of the picker.
    public var title: String {
        switch self {
        case .claudeDesktop: "Claude Desktop"
        case .claudeCode: "Claude Code"
        case .cursor: "Cursor"
        case .codex: "Codex / ChatGPT"
        case .grokBuild: "Grok Build"
        }
    }
}

/// AgentModel is the Agent access tab: whether access is on, since when, the
/// lines that connect an agent, and the turn on and turn off actions.
@MainActor
public final class AgentModel: ObservableObject {
    /// The title of the dialog that asks before access goes on (R782).
    public nonisolated static let warningTitle = "Let agents read what Flare found?"

    /// The text of that dialog: what `agent.Warning` in
    /// internal/agent/settings.go says in a terminal, in the app's words.
    /// Paragraphs 1 to 3 say the same in both; paragraph 4 names the way off
    /// of each place. When one changes, change the other. The paragraphs are
    /// four short ones because the owner found one long paragraph a wall of
    /// text (R782). The last one says "in Settings" and not "here", because
    /// the dialog also shows on the welcome window.
    public nonisolated static let warning = [
        "An agent on this Mac, such as Claude Code, Cursor, Codex or Grok Build, can then read Flare's results. "
            + "They hold the names of your apps, packages and repos.",
        "The agent sends what it reads to its AI provider, so these names leave this Mac.",
        "The agent can also start a scan and hide a finding. It cannot change your settings or folders.",
        "You can turn access off in Settings, Agent Access, at any time.",
    ].joined(separator: "\n\n")

    /// True when the engine says that agent access is on.
    @Published public private(set) var on = false
    /// The time that access was turned on; nil while it is off, or when the
    /// engine did not say.
    @Published public private(set) var since: Date?
    /// The setups of `flare-engine agent setup --format json`; nil until
    /// they are read, or when the read failed.
    @Published public private(set) var setup: AgentSetup?
    /// The agent that the picker shows. The first read sets it to Claude
    /// Desktop when its button can show, else to Claude Code (R700, builder),
    /// and a choice of the person is never changed by a later read.
    @Published public var choice: AgentChoice = .claudeCode {
        didSet { if !settingDefault { picked = true } }
    }
    private var picked = false
    private var settingDefault = false
    /// Why the last action changed nothing, or why the tab cannot show the
    /// state. The words are those of the Code folders tab, so both tabs say
    /// a refusal of `--app` in the same way.
    @Published public private(set) var problem: FoldersProblem?
    /// True while an action reads or changes the access. The tab turns its
    /// switch off then, and a second action does nothing, so the app never
    /// runs a second engine process that would only meet the lock.
    @Published public private(set) var busy = false
    /// The access that a change of the welcome window waits to store while
    /// a scan holds the engine lock (R778); nil when no change waits. The
    /// Settings tab never waits, so only the welcome sets it.
    @Published public private(set) var waitingToTurn: Bool?

    /// The tries of a change that meets the engine lock while the caller
    /// waits for an idle engine. The wait returns at once when a terminal
    /// holds the lock, so the bound keeps the change from going on with no
    /// end, as the folder save of the welcome (R744).
    static let lockedTries = 5

    /// The number of actions that started, so a load can tell that an
    /// action began while it read.
    private var actions = 0

    /// Whether the "Connect to Claude Desktop" button can open the
    /// extension. The tab reads it at each load, because the person can
    /// install Claude Desktop while the app runs.
    @Published public private(set) var desktop = ClaudeDesktopButton.unavailable(AgentModel.noExtensionWords)

    /// Whether the "Connect to Grok Build" button can open the MCP install
    /// link. The tab reads it at each load, because the person can install
    /// Grok Build while the app runs.
    @Published public private(set) var grokBuild = GrokBuildButton.unavailable(AgentModel.noGrokBuildAppWords)

    public nonisolated static let noExtensionWords = "This build of Flare has no Claude Desktop extension."
    public nonisolated static let noDesktopWords = "Claude Desktop is not installed."
    public nonisolated static let noGrokBuildLinkWords = "This build of Flare cannot make a Grok Build install link."
    public nonisolated static let noGrokBuildAppWords = "Grok Build is not installed."

    private let runner: any SettingsRunning
    private let confirmer: any AccessConfirming
    private let engine: URL?
    private let claudeDesktop: (any ClaudeDesktopOpening)?
    private let grokBuildOpener: (any GrokBuildOpening)?

    /// Makes the model. `confirmer` shows the dialog with the warning;
    /// `engine` is the engine binary, named in the terminal command of a
    /// refused enable and checked before the setup lines show (nil gives no
    /// command and no check of the path).
    ///
    /// `claudeDesktop` opens the extension file; nil gives a button that is
    /// off with the reason that this build has no extension. `grokBuild`
    /// opens the MCP install link in Grok Build; nil gives a button that is
    /// off with the reason that Grok Build is not installed.
    public init(
        runner: some SettingsRunning, confirmer: some AccessConfirming, engine: URL? = nil,
        claudeDesktop: (any ClaudeDesktopOpening)? = nil,
        grokBuild: (any GrokBuildOpening)? = nil
    ) {
        self.runner = runner
        self.confirmer = confirmer
        self.claudeDesktop = claudeDesktop
        self.grokBuildOpener = grokBuild
        // On macOS 15, Bundle.url(forAuxiliaryExecutable:) gives a URL
        // relative to the MacOS folder, whose path(percentEncoded:) is only "flare-engine";
        // the terminal command needs the full path.
        self.engine = engine?.absoluteURL
    }

    /// load reads the stored access, and the setup lines once. The tab calls
    /// it each time it shows, because a terminal can turn access on or off.
    public func load() async {
        refreshDesktop()
        refreshGrokBuild()
        if !picked {
            settingDefault = true
            choice = desktop == .ready ? .claudeDesktop : .claudeCode
            settingDefault = false
        }
        // A read changes nothing, so it does not turn the switch off. An
        // action shows the state itself when it ends, so a load that starts
        // while one runs has nothing to add, and its answer could be older
        // than the action's. For the same reason the answer of a load is
        // dropped when an action started during the read (ruling R249).
        guard !busy else { return }
        let started = actions
        let result = await runner.settings()
        // A tab switch cancels the read, and the runner then stops the
        // engine; that is no problem to show.
        guard !Task.isCancelled, actions == started, !busy else { return }
        if show(result) != nil {
            problem = nil
        }
        // The texts name the engine in the app bundle, which does not move
        // while the app runs, so one read is enough.
        guard setup == nil else { return }
        let read = await runner.agentSetup()
        guard !Task.isCancelled, actions == started, !busy else { return }
        switch read {
        case .success(let texts):
            setup = texts
        case .failure(.locked):
            problem = .locked
        case .failure(.failed(let line)):
            problem = .failed(line)
        }
    }

    /// The words of the pane for a setup that holds a control character.
    public nonisolated static let controlWords =
        "Flare does not show this setup, because the path of the app holds a control character."

    /// setupText is the text that the chosen agent needs: what the engine
    /// gave for it, or nil for Claude Desktop (its button is the setup), for
    /// a text not read yet, and for a text with a control character. Such a
    /// text would put keys into the person's terminal at the paste (ruling
    /// R247); `isBlocked` says that this is the reason.
    public func setupText(_ choice: AgentChoice) -> String? {
        guard let text = rawText(choice), !isBlocked(choice) else { return nil }
        return text
    }

    /// isBlocked says that the engine gave a text for `choice` that Flare
    /// does not show, because it holds a control character other than the
    /// newlines between its lines. A newline in the path passes that check
    /// in the shell line, so `engineHasControl` checks the path itself, for
    /// every choice (R258). The JSON of Cursor and the TOML of Codex escape
    /// most control characters, but Go's `json.Marshal` leaves U+007F and
    /// U+0085 raw, so they are no safer than the shell line.
    public func isBlocked(_ choice: AgentChoice) -> Bool {
        guard let text = rawText(choice) else { return false }
        return Self.hasControl(text) || engineHasControl
    }

    private func rawText(_ choice: AgentChoice) -> String? {
        switch choice {
        case .claudeDesktop: nil
        case .claudeCode: setup?.claudeCode
        case .cursor: setup?.cursor
        case .codex: setup?.codex
        case .grokBuild: setup?.grokBuild
        }
    }

    /// setupLead is the line above the text of a choice; nil for Claude
    /// Desktop. The words are the mockup's.
    public func setupLead(_ choice: AgentChoice) -> String? {
        switch choice {
        case .claudeDesktop: nil
        case .claudeCode: "Run this in a terminal:"
        case .cursor: "Add this to ~/.cursor/mcp.json:"
        case .codex: "Add this to ~/.codex/config.toml:"
        case .grokBuild: "Or for the Terminal UI (~/.grok/config.toml), run this in a terminal:"
        }
    }

    /// refreshDesktop reads whether the extension file and Claude Desktop
    /// are there. The button shows only when both are.
    func refreshDesktop() {
        guard let claudeDesktop, claudeDesktop.extensionFile() != nil else {
            desktop = .unavailable(Self.noExtensionWords)
            return
        }
        desktop = claudeDesktop.appURL() == nil ? .unavailable(Self.noDesktopWords) : .ready
    }

    /// connectClaudeDesktop opens Flare.mcpb with Claude Desktop, which
    /// shows its own install dialog. It needs no confirmation of ours: the
    /// extension only runs the engine, which answers nothing until agent
    /// access is on. It reads both places again, so a file or an app that
    /// went since the last load opens nothing.
    public func connectClaudeDesktop() {
        refreshDesktop()
        guard desktop == .ready, let claudeDesktop,
            let file = claudeDesktop.extensionFile(), let app = claudeDesktop.appURL()
        else { return }
        claudeDesktop.open(file, with: app)
    }

    /// grokBuildInstallLink is the `cursor://` MCP install deeplink for this
    /// engine binary, or nil when the engine is unknown or its path cannot
    /// be safely put into a Grok Build install link.
    public var grokBuildInstallLink: URL? {
        guard let engine else { return nil }
        return GrokBuildLink.mcpInstall(enginePath: engine.path(percentEncoded: false))
    }

    /// refreshGrokBuild reads whether an install link can be built and Grok
    /// Build is installed. The button is enabled only when both hold.
    func refreshGrokBuild() {
        guard grokBuildInstallLink != nil else {
            grokBuild = .unavailable(Self.noGrokBuildLinkWords)
            return
        }
        grokBuild = grokBuildOpener?.appURL() == nil ? .unavailable(Self.noGrokBuildAppWords) : .ready
    }

    /// connectGrokBuild opens the MCP install deeplink with Grok Build,
    /// which shows its own install prompt and writes `~/.cursor/mcp.json`.
    /// It needs no confirmation of ours: the server answers nothing until
    /// agent access is on. It checks the link and app again, so an app
    /// removed since the last load opens nothing.
    public func connectGrokBuild() {
        refreshGrokBuild()
        guard grokBuild == .ready, let grokBuildOpener,
            let link = grokBuildInstallLink, let app = grokBuildOpener.appURL()
        else { return }
        grokBuildOpener.open(link, with: app)
    }

    /// chatGPTWords is the line for the ChatGPT desktop app, which reads the
    /// same file as Codex. It is nil when the engine is unknown or its path
    /// holds a control character (the rule of the setup lines).
    public var chatGPTWords: String? {
        guard let engine else { return nil }
        let path = engine.path(percentEncoded: false)
        guard !FoldersModel.hasControl(path) else { return nil }
        return "Or in the ChatGPT app: Settings, MCP servers, Add server, choose STDIO, command \(path), argument mcp, then restart ChatGPT."
    }

    /// turnOn shows the dialog with the warning, and runs `agent enable
    /// --app` only when the person pressed "Turn on" there (ruling R191).
    /// The model counts as busy while the dialog shows, so the switch is off
    /// and no load or second action runs then.
    ///
    /// With `waitForIdle`, a change that meets the engine lock waits for an
    /// idle engine and goes again, at most `lockedTries` times, and the
    /// dialog shows only once, before the first try (R778). The welcome
    /// passes it, because the first scan holds the lock on most Macs then;
    /// the Settings tab passes none and shows the lock, as before.
    public func turnOn(waitForIdle: (() async -> Void)? = nil) async {
        guard !busy else { return }
        busy = true
        actions += 1
        defer { busy = false }
        guard await confirmer.confirmAccess() else { return }
        // The engine sets the time of access to now at each enable. A
        // terminal may have turned access on since the tab read it, and a
        // second enable would move that time, so the model reads first and
        // runs nothing when access is on already. A read that fails runs
        // nothing either: the model does not know what it would change.
        guard let current = show(await runner.settings()) else { return }
        guard !current.agentAccess else {
            problem = nil
            return
        }
        switch await change(true, waitForIdle: waitForIdle) {
        case .done:
            problem = nil
            on = true
            since = nil
            // The engine stored the time; a read after the change that fails
            // says nothing about the change, so the tab shows "On" without
            // the time and no problem (ruling R248).
            if case .success(let settings) = await runner.settings() {
                on = settings.agentAccess
                since = settings.agentAccess ? settings.agentAccessSince : nil
            }
        case .locked:
            problem = .locked
        case .refused(let reason):
            problem = .refused(reason: reason, command: terminalCommand())
        case .failed(let line):
            problem = .failed(line)
        case .changed:
            // Only an ignore gives exit 7; an agent change never does, so it
            // is a failure like any other unknown end.
            problem = .failed("Flare could not change agent access (exit 7)")
        }
    }

    /// turnOff runs `agent disable`. It needs no dialog: turning access off
    /// gives nothing away (R41, ruling R191). It reads nothing first: a
    /// second disable changes nothing that the person sees. `waitForIdle`
    /// is the wait of `turnOn`.
    public func turnOff(waitForIdle: (() async -> Void)? = nil) async {
        guard !busy else { return }
        busy = true
        actions += 1
        defer { busy = false }
        switch await change(false, waitForIdle: waitForIdle) {
        case .done:
            problem = nil
            on = false
            since = nil
        case .locked:
            problem = .locked
        case .refused(let reason):
            // `agent disable` has no `--app`, so the engine never refuses
            // it; a reason from a newer engine still shows, without the
            // command for turning access on.
            problem = .refused(reason: reason, command: nil)
        case .failed(let line):
            problem = .failed(line)
        case .changed:
            problem = .failed("Flare could not change agent access (exit 7)")
        }
    }

    /// change runs `agent enable --app` or `agent disable`. With
    /// `waitForIdle`, a lock waits for an idle engine and tries again, and
    /// the last lock is the result; with none, the first result is the
    /// result. The wait never starts a scan. After each wait it reads the
    /// access again and stops, as done, when a terminal or the Settings tab
    /// set the wanted state meanwhile: a second enable would move the time
    /// of access (`agent_access_since`), as `turnOn` says.
    private func change(_ wanted: Bool, waitForIdle: (() async -> Void)?) async -> CommandResult {
        guard let waitForIdle else { return await runner.agent(wanted) }
        defer { waitingToTurn = nil }
        for attempt in 1...Self.lockedTries {
            let result = await runner.agent(wanted)
            guard result == .locked, attempt < Self.lockedTries else { return result }
            waitingToTurn = wanted
            await waitForIdle()
            // A read that fails says nothing about the state, so the change
            // goes on and the engine decides.
            if case .success(let settings) = await runner.settings(), settings.agentAccess == wanted {
                return .done
            }
        }
        return .locked
    }

    /// show shows the access of a settings read and gives the settings, or
    /// shows why the read gave none and gives nil.
    private func show(_ result: Result<EngineSettings, CommandError>) -> EngineSettings? {
        switch result {
        case .success(let settings):
            on = settings.agentAccess
            since = settings.agentAccess ? settings.agentAccessSince : nil
            return settings
        case .failure(.locked):
            problem = .locked
        case .failure(.failed(let line)):
            problem = .failed(line)
        }
        return nil
    }

    /// engineHasControl says whether the path of the engine holds a control
    /// character, a newline too (ruling R247).
    private var engineHasControl: Bool {
        engine.map { FoldersModel.hasControl($0.path(percentEncoded: false)) } ?? false
    }

    /// terminalCommand gives the command that turns access on from a
    /// terminal, where the engine shows its own warning and the person types
    /// yes. An engine path with a control character gets no command, for
    /// the reason of FoldersModel.terminalCommand (ruling R247).
    private func terminalCommand() -> String? {
        guard let engine else { return nil }
        let path = engine.path(percentEncoded: false)
        guard !FoldersModel.hasControl(path) else { return nil }
        return "\(Copied.shellQuote(path)) agent enable"
    }

    /// hasControl says whether a setup text holds a control character other
    /// than the newlines between its lines. A newline in the engine path
    /// passes it, because the text is split at newlines first.
    static func hasControl(_ lines: String) -> Bool {
        lines.split(separator: "\n", omittingEmptySubsequences: false).contains { FoldersModel.hasControl(String($0)) }
    }
}
