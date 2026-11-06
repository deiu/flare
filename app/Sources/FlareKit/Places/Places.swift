import Foundation

// The places of a repo (repo fix plan design, section 4): the editors,
// terminals and coding agents that Flare can find on the Mac, the guess of
// the one the person wants, and the memory of their choice. The owner asked
// how to pick the right editor or terminal when several are installed, and
// whether Flare can find the agents; the answer is a guess from local signs,
// a split button with the others, and a remembered choice. Every read goes
// through PlaceEnvironment, so a test gives the Mac it wants. No program is
// run to find a place (spec 4.3).

/// PlaceKind is the kind of a place: each kind has its own button.
public enum PlaceKind: String, Sendable {
    case editor, terminal, agent
}

/// PlaceApp is one editor, terminal or agent that Flare found on the Mac.
public struct PlaceApp: Sendable, Equatable, Identifiable {
    /// The bundle ID of the app, or "cli:<program>" for a terminal agent. An
    /// editor agent (Cursor, Copilot) has the bundle ID of its editor,
    /// because Opener opens that editor.
    public let id: String
    /// The name on the button, for example "Cursor" or "Claude Code".
    public let name: String
    public let kind: PlaceKind
    /// For an agent: it runs in a terminal, so the copied text is a command
    /// line. An editor agent gets the prompt for its agent panel instead.
    public let runsInTerminal: Bool
    /// For an agent: Flare is in its MCP config, so it can read the plan
    /// with flare_repo_plan and its prompt can be short.
    public let hasFlare: Bool

    public init(id: String, name: String, kind: PlaceKind, runsInTerminal: Bool, hasFlare: Bool) {
        self.id = id
        self.name = name
        self.kind = kind
        self.runsInTerminal = runsInTerminal
        self.hasFlare = hasFlare
    }
}

/// CatalogApp is one editor or terminal that Flare knows by its bundle ID.
struct CatalogApp: Sendable {
    let id: String
    let name: String
    /// The scheme of the editor's "open the file at a line" link, when its
    /// form was checked (see the catalog); nil opens the file with no line.
    var lineScheme: String? = nil
    /// How the terminal opens a folder.
    var opensFolder: TerminalFolderOpen = .document
}

/// TerminalFolderOpen is how a terminal app opens a folder.
enum TerminalFolderOpen: Sendable {
    /// The app opens a folder that it is given as a document, in a new
    /// window whose working folder is that folder.
    case document
    /// Warp takes the folder in its own link.
    case warpLink
    /// The app cannot open a folder: it comes to the front and the copied
    /// line starts with a cd.
    case none
}

// The bundle IDs were checked on 2026-11-06, each against a real source:
// "plist" is `defaults read <app>/Contents/Info CFBundleIdentifier` on the
// owner's Mac; "cask" is the `quit` or `zap` entry of the Homebrew cask at
// formulae.brew.sh/api/cask/<token>.json, which names the bundle ID.
/// editorCatalog is the editors that Flare finds, in the order that breaks
/// the last tie of a guess.
let editorCatalog: [CatalogApp] = [
    // plist; the scheme is the urlProtocol of Cursor's product.json. Cursor
    // is a fork of VS Code and keeps VS Code's file link (a forum report:
    // forum.cursor.com/t/open-in-cursor-url-handler/1999).
    CatalogApp(id: "com.todesktop.230313mzl4w4u92", name: "Cursor", lineScheme: "cursor"),
    // plist; the link is vscode://file/<path>:<line>, and Insiders uses the
    // vscode-insiders scheme (code.visualstudio.com/docs/configure/command-line,
    // "Opening VS Code with URLs").
    CatalogApp(id: "com.microsoft.VSCode", name: "VS Code", lineScheme: "vscode"),
    // cask visual-studio-code@insiders.
    CatalogApp(id: "com.microsoft.VSCodeInsiders", name: "VS Code Insiders", lineScheme: "vscode-insiders"),
    // cask devin-desktop: Windsurf now ships as Devin.app with the same
    // bundle ID. Its file link was not found in any doc, so it opens the
    // file with no line.
    CatalogApp(id: "com.exafunction.windsurf", name: "Windsurf"),
    // plist; Zed's open_listener.rs strips "zed://file", decodes the rest
    // and reads "path:line" (crates/zed/src/zed/open_listener.rs).
    CatalogApp(id: "dev.zed.Zed", name: "Zed", lineScheme: "zed"),
    // cask sublime-text. It has no file link without a plugin.
    CatalogApp(id: "com.sublimetext.4", name: "Sublime Text"),
    // casks goland, webstorm, pycharm, pycharm-oss, intellij-idea and
    // intellij-idea-oss. A JetBrains file link needs the project name
    // (jetbrains://<ide>/navigate/reference?project=...), which Flare does
    // not know, so these open the file with no line.
    CatalogApp(id: "com.jetbrains.goland", name: "GoLand"),
    CatalogApp(id: "com.jetbrains.WebStorm", name: "WebStorm"),
    CatalogApp(id: "com.jetbrains.pycharm", name: "PyCharm"),
    CatalogApp(id: "com.jetbrains.pycharm.ce", name: "PyCharm CE"),
    CatalogApp(id: "com.jetbrains.intellij", name: "IntelliJ IDEA"),
    CatalogApp(id: "com.jetbrains.intellij.ce", name: "IntelliJ IDEA CE"),
    // plist. Xcode has no documented file link.
    CatalogApp(id: "com.apple.dt.Xcode", name: "Xcode"),
]

/// jetBrainsIDs are the editors that a `.idea` folder points to.
let jetBrainsIDs: Set<String> = [
    "com.jetbrains.goland", "com.jetbrains.WebStorm", "com.jetbrains.pycharm",
    "com.jetbrains.pycharm.ce", "com.jetbrains.intellij", "com.jetbrains.intellij.ce",
]

/// terminalCatalog is the terminals that Flare finds, in the order that
/// breaks the last tie of a guess.
let terminalCatalog: [CatalogApp] = [
    // plist; Terminal lists public.directory as a document type it edits,
    // and opens a new window in the folder.
    CatalogApp(id: "com.apple.Terminal", name: "Terminal"),
    // plist; iTermApplicationDelegate.m application:openFile: sets the
    // working folder of a new window when the file is a folder.
    CatalogApp(id: "com.googlecode.iterm2", name: "iTerm2"),
    // plist; Ghostty's AppDelegate.swift application(_:openFile:) sets
    // workingDirectory when the file is a folder.
    CatalogApp(id: "com.mitchellh.ghostty", name: "Ghostty"),
    // cask warp. Warp opens a folder with warp://action/new_window?path=
    // (docs.warp.dev/terminal/more-features/uri-scheme).
    CatalogApp(id: "dev.warp.Warp-Stable", name: "Warp", opensFolder: .warpLink),
    // The Info.plist in the wezterm repo (assets/macos/WezTerm.app). Its
    // application:openFile: runs the file as a command script with no
    // working folder (wezterm-gui/src/frontend.rs), so a folder cannot be
    // opened this way.
    CatalogApp(id: "com.github.wez.wezterm", name: "WezTerm", opensFolder: .none),
    // kitty's setup.py makes the bundle ID net.kovidgoyal.kitty and lists
    // public.directory; its default launch action for a folder is a new
    // window with that working folder (kitty/open_actions.py).
    CatalogApp(id: "net.kovidgoyal.kitty", name: "kitty"),
]

/// AgentFind is the sign on the Mac that an agent is there.
enum AgentFind: Sendable {
    /// A terminal agent: its program in one of `folders` (home-relative when
    /// they start with "~/"), or one of the folders in `homes` under the
    /// home folder.
    case program(String, folders: [String], homes: [String])
    /// An editor agent built into an app.
    case app(String)
    /// An editor agent that is an extension of VS Code.
    case vscodeExtension(String)
}

/// FlareConfig names the MCP config where Flare writes its entry for an
/// agent (internal/agent/setup.go).
enum FlareConfig: Sendable {
    case claudeCode, cursor, codex
}

/// CatalogAgent is one coding agent that Flare knows.
struct CatalogAgent: Sendable {
    let id: String
    let name: String
    let find: AgentFind
    /// The words before the prompt on the copied line; nil for an editor
    /// agent, which has no line.
    let command: [String]?
    let config: FlareConfig?
}

/// binFolders are the folders where the installers of the terminal agents
/// put their program: the per-user bin of the native installers and pipx,
/// and the Homebrew bins of Apple silicon and Intel, which npm also uses
/// when Node comes from Homebrew.
private let binFolders = ["~/.local/bin", "/opt/homebrew/bin", "/usr/local/bin"]

/// agentCatalog is the agents that Flare finds, in the order that breaks
/// the last tie of a guess.
let agentCatalog: [CatalogAgent] = [
    // `claude "query"` starts a session with a first prompt
    // (code.claude.com/docs/en/cli-reference). ~/.claude/local is the folder
    // of the older local install.
    CatalogAgent(
        id: "cli:claude", name: "Claude Code",
        find: .program("claude", folders: binFolders + ["~/.claude/local"], homes: [".claude"]),
        command: ["claude"], config: .claudeCode),
    // `codex [PROMPT]`: "Optional user prompt to start the session"
    // (codex-rs/tui/src/cli.rs).
    CatalogAgent(
        id: "cli:codex", name: "Codex",
        find: .program("codex", folders: binFolders, homes: [".codex"]),
        command: ["codex"], config: .codex),
    // Cursor's agent is built into the editor.
    CatalogAgent(
        id: "com.todesktop.230313mzl4w4u92", name: "Cursor",
        find: .app("com.todesktop.230313mzl4w4u92"), command: nil, config: .cursor),
    // `gemini "query"`: a positional prompt that "defaults to interactive
    // mode in a TTY" (gemini-cli docs/cli/cli-reference.md).
    CatalogAgent(
        id: "cli:gemini", name: "Gemini CLI",
        find: .program("gemini", folders: binFolders, homes: []),
        command: ["gemini"], config: nil),
    // Aider reads a bare argument as a file to edit; --message is its only
    // way to take a prompt, and it exits after the reply
    // (aider/website/docs/config/options.md).
    CatalogAgent(
        id: "cli:aider", name: "Aider",
        find: .program("aider", folders: binFolders, homes: []),
        command: ["aider", "--message"], config: nil),
    // Copilot Chat is a VS Code extension; the agent is there when VS Code
    // is and its extension list has github.copilot-chat.
    CatalogAgent(
        id: "com.microsoft.VSCode", name: "Copilot",
        find: .vscodeExtension("github.copilot-chat"), command: nil, config: nil),
]

/// PlaceChooser finds the places of each kind, puts the guess first and
/// remembers the person's choices in the app's settings (spec 4.5).
public struct PlaceChooser {
    let environment: PlaceEnvironment
    let defaults: UserDefaults

    public init(environment: PlaceEnvironment, defaults: UserDefaults) {
        self.environment = environment
        self.defaults = defaults
    }

    /// available gives the places of `kind` that are on the Mac, the guess
    /// first, from the signs that do not depend on a repo.
    public func available(_ kind: PlaceKind) -> [PlaceApp] {
        ranked(kind, repo: nil)
    }

    /// available gives the places of `kind` for `repo`, the guess first. The
    /// split button lists them in this order, so its menu agrees with best.
    public func available(_ kind: PlaceKind, repo: String) -> [PlaceApp] {
        ranked(kind, repo: repo)
    }

    /// best gives the guess of `kind` for `repo`, or nil when none is found.
    public func best(_ kind: PlaceKind, repo: String) -> PlaceApp? {
        ranked(kind, repo: repo).first
    }

    /// remember keeps the person's choice: for this repo, as the last
    /// choice of its kind, and in the count of choices of each app.
    public func remember(_ app: PlaceApp, repo: String) {
        let kind = app.kind.rawValue
        var byRepo = defaults.dictionary(forKey: "places.\(kind).byRepo") as? [String: String] ?? [:]
        byRepo[repo] = app.id
        defaults.set(byRepo, forKey: "places.\(kind).byRepo")
        defaults.set(app.id, forKey: "places.\(kind).last")
        var counts = choiceCounts(app.kind)
        counts[app.id, default: 0] += 1
        defaults.set(counts, forKey: "places.\(kind).counts")
    }

    // MARK: The guess

    /// ranked gives the found places of `kind` in the order of the guess.
    /// The weak signs sort the whole list; the strong signs (the choice for
    /// the repo, a marker folder) then move their app to the front. An app
    /// that is not found is never in the list, so a remembered app that the
    /// person removed falls back to the next sign (review focus 4).
    private func ranked(_ kind: PlaceKind, repo: String?) -> [PlaceApp] {
        var order: [PlaceApp]
        switch kind {
        case .editor:
            order = rankedApps(editorCatalog, kind: .editor)
        case .terminal:
            order = rankedApps(terminalCatalog, kind: .terminal)
        case .agent:
            order = rankedAgents(repo: repo)
        }
        var front: [String] = []
        if let repo {
            if let id = rememberedID(kind, repo: repo) {
                front.append(id)
            }
            if kind == .editor {
                front += markerEditors(repo: repo, order: order)
            }
        }
        for id in front.reversed() {
            if let i = order.firstIndex(where: { $0.id == id }) {
                order.insert(order.remove(at: i), at: 0)
            }
        }
        return order
    }

    /// rankedApps gives the installed editors or terminals: one that runs
    /// now first, then the last used (the date that Spotlight keeps), then
    /// the most chosen, then catalog order (spec 4.1 and 4.2).
    private func rankedApps(_ catalog: [CatalogApp], kind: PlaceKind) -> [PlaceApp] {
        let counts = choiceCounts(kind)
        struct Candidate {
            let app: PlaceApp
            let running: Bool
            let used: Date?
            let count: Int
            let index: Int
        }
        let found: [Candidate] = catalog.enumerated().compactMap { index, entry in
            guard let url = environment.installedApp(bundleID: entry.id) else {
                return nil
            }
            return Candidate(
                app: PlaceApp(id: entry.id, name: entry.name, kind: kind, runsInTerminal: false, hasFlare: false),
                running: environment.isRunning(bundleID: entry.id),
                used: environment.lastUsed(url),
                count: counts[entry.id] ?? 0,
                index: index)
        }
        return found.sorted { a, b in
            if a.running != b.running {
                return a.running
            }
            if a.used != b.used {
                // An app with no date was never used, as far as Spotlight
                // knows, so it goes after every dated one.
                return (a.used ?? .distantPast) > (b.used ?? .distantPast)
            }
            if a.count != b.count {
                return a.count > b.count
            }
            return a.index < b.index
        }.map(\.app)
    }

    /// rankedAgents gives the found agents: those with Flare in their MCP
    /// config first, because they can read flare_repo_plan; then the agent
    /// chosen last in any repo; then catalog order (spec 4.3).
    private func rankedAgents(repo: String?) -> [PlaceApp] {
        let last = defaults.string(forKey: "places.agent.last")
        let found: [(app: PlaceApp, index: Int)] = agentCatalog.enumerated().compactMap { index, entry in
            guard isFound(entry.find) else {
                return nil
            }
            let app = PlaceApp(
                id: entry.id, name: entry.name, kind: .agent, runsInTerminal: entry.command != nil,
                hasFlare: entry.config.map { hasFlare($0, repo: repo) } ?? false)
            return (app, index)
        }
        return found.sorted { a, b in
            if a.app.hasFlare != b.app.hasFlare {
                return a.app.hasFlare
            }
            if (a.app.id == last) != (b.app.id == last) {
                return a.app.id == last
            }
            return a.index < b.index
        }.map(\.app)
    }

    /// markerEditors gives the editors that the marker folders of `repo`
    /// point to, strongest first. A `.idea` folder does not say which
    /// JetBrains IDE, so it points to the one that ranks first among the
    /// installed ones. `.cursor` comes before `.vscode`, because Cursor also
    /// reads `.vscode` and a `.cursor` folder is the more specific sign.
    private func markerEditors(repo: String, order: [PlaceApp]) -> [String] {
        var ids: [String] = []
        let markers: [(folder: String, pick: (PlaceApp) -> Bool)] = [
            (".cursor", { $0.id == "com.todesktop.230313mzl4w4u92" }),
            (".vscode", { $0.id == "com.microsoft.VSCode" }),
            (".idea", { jetBrainsIDs.contains($0.id) }),
            (".zed", { $0.id == "dev.zed.Zed" }),
        ]
        for marker in markers where environment.fileExists("\(repo)/\(marker.folder)") {
            if let app = order.first(where: marker.pick) {
                ids.append(app.id)
            }
        }
        return ids
    }

    private func rememberedID(_ kind: PlaceKind, repo: String) -> String? {
        (defaults.dictionary(forKey: "places.\(kind.rawValue).byRepo") as? [String: String])?[repo]
    }

    private func choiceCounts(_ kind: PlaceKind) -> [String: Int] {
        defaults.dictionary(forKey: "places.\(kind.rawValue).counts") as? [String: Int] ?? [:]
    }

    // MARK: Finding the agents

    private func isFound(_ find: AgentFind) -> Bool {
        switch find {
        case .program(let name, let folders, let homes):
            return folders.contains { environment.fileExists("\(expand($0))/\(name)") }
                || homes.contains { environment.fileExists("\(environment.home)/\($0)") }
        case .app(let bundleID):
            return environment.installedApp(bundleID: bundleID) != nil
        case .vscodeExtension(let extensionID):
            return environment.installedApp(bundleID: "com.microsoft.VSCode") != nil
                && hasVSCodeExtension(extensionID)
        }
    }

    /// hasVSCodeExtension reads VS Code's own list of its extensions, the
    /// file that the engine's extension scan also reads, because the
    /// environment cannot list a folder. An entry counts only while its
    /// folder is still there, as VS Code may keep an entry of a removed one.
    private func hasVSCodeExtension(_ extensionID: String) -> Bool {
        let folder = "\(environment.home)/.vscode/extensions"
        guard let data = environment.readSmallFile("\(folder)/extensions.json"),
            let list = try? JSONSerialization.jsonObject(with: data) as? [[String: Any]]
        else {
            return false
        }
        return list.contains { entry in
            guard let identifier = entry["identifier"] as? [String: Any],
                let id = identifier["id"] as? String, id.lowercased() == extensionID
            else {
                return false
            }
            guard let location = entry["relativeLocation"] as? String else {
                return true
            }
            return environment.fileExists("\(folder)/\(location)")
        }
    }

    private func expand(_ folder: String) -> String {
        folder.hasPrefix("~/") ? environment.home + folder.dropFirst() : folder
    }

    // MARK: Flare in the MCP configs

    /// hasFlare says whether the config of an agent has a Flare entry. The
    /// parsed file lives only inside this call and only a yes or no leaves
    /// it, because a config can hold secrets (spec section 5). A file that
    /// is too big, missing or broken gives no; the cost is a longer prompt.
    private func hasFlare(_ config: FlareConfig, repo: String?) -> Bool {
        let home = environment.home
        switch config {
        case .claudeCode:
            // `claude mcp add` writes to ~/.claude.json: the user servers at
            // the top, the local servers of a project under "projects". A
            // repo can also share its servers in its own .mcp.json.
            if let data = environment.readSmallFile("\(home)/.claude.json"), jsonHasFlare(data) {
                return true
            }
            if let repo, let data = environment.readSmallFile("\(repo)/.mcp.json") {
                return jsonHasFlare(data)
            }
            return false
        case .cursor:
            return environment.readSmallFile("\(home)/.cursor/mcp.json").map(jsonHasFlare) ?? false
        case .codex:
            return environment.readSmallFile("\(home)/.codex/config.toml").map(codexConfigHasFlare) ?? false
        }
    }
}

/// jsonHasFlare says whether a JSON config has a "flare" key in its
/// "mcpServers" object or in the "mcpServers" of any entry of its
/// "projects" object. Only ~/.claude.json has projects; the other files
/// have none, so one rule serves them all.
func jsonHasFlare(_ data: Data) -> Bool {
    guard let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
        return false
    }
    func servers(_ object: [String: Any]) -> Bool {
        (object["mcpServers"] as? [String: Any])?["flare"] != nil
    }
    if servers(root) {
        return true
    }
    guard let all = root["projects"] as? [String: Any] else {
        return false
    }
    return all.values.contains { ($0 as? [String: Any]).map(servers) ?? false }
}

/// codexConfigHasFlare says whether a Codex config.toml has a Flare server:
/// a `[mcp_servers.flare]` table (the one that Flare's setup prints), a
/// sub-table of it, or a `flare` key in the `[mcp_servers]` table. It reads
/// only table headers and the keys of that one table, because a full TOML
/// parser would be more code than the question needs.
func codexConfigHasFlare(_ data: Data) -> Bool {
    guard let text = String(data: data, encoding: .utf8) else {
        return false
    }
    var inServers = false
    for raw in text.split(whereSeparator: \.isNewline) {
        let line = raw.trimmingCharacters(in: .whitespaces)
        // A comment line starts with "#", so it is neither a header nor the
        // key "flare" and needs no case of its own.
        if line.hasPrefix("[") {
            guard !line.hasPrefix("[["), let close = line.firstIndex(of: "]") else {
                inServers = false
                continue
            }
            let keys = line[line.index(after: line.startIndex)..<close]
                .split(separator: ".", omittingEmptySubsequences: false)
                .map { $0.trimmingCharacters(in: CharacterSet.whitespaces.union(CharacterSet(charactersIn: "\"'"))) }
            if keys.count >= 2, keys[0] == "mcp_servers", keys[1] == "flare" {
                return true
            }
            inServers = keys == ["mcp_servers"]
            continue
        }
        if inServers {
            let key = line.prefix { $0 != "=" && $0 != "." }
                .trimmingCharacters(in: CharacterSet.whitespaces.union(CharacterSet(charactersIn: "\"'")))
            if key == "flare" {
                return true
            }
        }
    }
    return false
}
