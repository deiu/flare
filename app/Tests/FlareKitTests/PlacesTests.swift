import Foundation
import Testing

@testable import FlareKit

// The places of a repo (repo fix plan design, section 4): which editors,
// terminals and agents Flare finds, which one it guesses first, how a
// choice is remembered, and the links and lines that open a place. A fake
// environment stands in for the disk, the running apps and the Spotlight
// dates, so no test reads anything of this Mac.

// The bundle IDs are the contract with macOS, so the tests name them as
// they are; Places.swift says where each one was checked.
private let cursor = "com.todesktop.230313mzl4w4u92"
private let vscode = "com.microsoft.VSCode"
private let insiders = "com.microsoft.VSCodeInsiders"
private let windsurf = "com.exafunction.windsurf"
private let zed = "dev.zed.Zed"
private let sublime = "com.sublimetext.4"
private let goland = "com.jetbrains.goland"
private let pycharm = "com.jetbrains.pycharm"
private let xcode = "com.apple.dt.Xcode"
private let terminal = "com.apple.Terminal"
private let iterm = "com.googlecode.iterm2"
private let ghostty = "com.mitchellh.ghostty"
private let warp = "dev.warp.Warp-Stable"
private let wezterm = "com.github.wez.wezterm"
private let kitty = "net.kovidgoyal.kitty"

private let home = "/Users/test"
private let repo = "/Users/test/dev/web"

/// FakePlaces is the Mac of a test: the apps it has, the ones that run, the
/// last used date of each app and the files on its disk.
struct FakePlaces: PlaceEnvironment {
    var installed: [String: URL] = [:]
    var running: Set<String> = []
    var used: [String: Date] = [:]
    var files: Set<String> = []
    var contents: [String: Data] = [:]
    var home: String = "/Users/test"

    /// with gives a Mac that has these apps. The URL has isDirectory, so
    /// making it never asks the disk.
    static func with(_ ids: String...) -> FakePlaces {
        var env = FakePlaces()
        for id in ids {
            env.installed[id] = URL(fileURLWithPath: "/Applications/\(id).app", isDirectory: true)
        }
        return env
    }

    /// usedDaysAgo sets the last used date of an installed app.
    mutating func usedDaysAgo(_ id: String, _ days: Double) {
        let base = Date(timeIntervalSinceReferenceDate: 800_000_000)
        used["/Applications/\(id).app"] = base.addingTimeInterval(-days * 86_400)
    }

    func installedApp(bundleID: String) -> URL? { installed[bundleID] }
    func isRunning(bundleID: String) -> Bool { running.contains(bundleID) }
    func lastUsed(_ app: URL) -> Date? { used[app.path] }
    func fileExists(_ path: String) -> Bool { files.contains(path) || contents[path] != nil }
    func readSmallFile(_ path: String) -> Data? { contents[path] }
}

/// withChooser gives a chooser over `env` with an empty settings suite of
/// its own, so tests that run in parallel never share a choice, and drops
/// the suite after.
private func withChooser(_ env: FakePlaces, _ body: (PlaceChooser) throws -> Void) throws {
    let name = "flare-places-tests-\(UUID().uuidString)"
    let defaults = try #require(UserDefaults(suiteName: name))
    defer { defaults.removePersistentDomain(forName: name) }
    try body(PlaceChooser(environment: env, defaults: defaults))
}

private func app(_ id: String, _ kind: PlaceKind) -> PlaceApp {
    PlaceApp(id: id, name: id, kind: kind, runsInTerminal: false, hasFlare: false)
}

// A marker folder in the repo is a strong sign of the editor that the
// people of this repo use, stronger than what runs now or was used last.
@Test(arguments: [
    ("a .cursor folder gives Cursor", [cursor, vscode], [vscode], [".cursor"], cursor),
    ("a .vscode folder gives VS Code", [cursor, vscode], [cursor], [".vscode"], vscode),
    ("a .idea folder gives the JetBrains IDE that is installed", [vscode, goland], [vscode], [".idea"], goland),
    ("a .zed folder gives Zed", [vscode, zed], [vscode], [".zed"], zed),
    ("a .idea folder with two IDEs gives the one that runs", [goland, pycharm], [pycharm], [".idea"], pycharm),
    ("a marker of an editor that is not installed is skipped", [vscode, zed], [zed], [".cursor"], zed),
    ("no marker leaves the running editor", [cursor, vscode], [cursor], [], cursor),
] as [(String, [String], [String], [String], String)])
func theRepoMarkerPicksTheEditor(name: String, installed: [String], running: [String], markers: [String], want: String) throws {
    var env = FakePlaces()
    for id in installed {
        env.installed[id] = URL(fileURLWithPath: "/Applications/\(id).app", isDirectory: true)
    }
    env.running = Set(running)
    env.files = Set(markers.map { "\(repo)/\($0)" })
    try withChooser(env) { chooser in
        #expect(chooser.best(.editor, repo: repo)?.id == want, "\(name)")
    }
}

// With no choice and no marker, the guess of an editor or a terminal is
// what runs now, then what was used last, then what was chosen most often.
// Catalog order breaks the last tie, so the guess never depends on chance.
@Test func aRunningEditorWinsOverTheLastUsed() throws {
    var env = FakePlaces.with(vscode, zed, sublime)
    env.usedDaysAgo(vscode, 0)
    env.usedDaysAgo(zed, 7)
    env.running = [zed]
    try withChooser(env) { chooser in
        #expect(chooser.available(.editor).map(\.id) == [zed, vscode, sublime], "running, then last used, then never used")
    }

    var idle = FakePlaces.with(vscode, zed)
    idle.usedDaysAgo(vscode, 3)
    idle.usedDaysAgo(zed, 1)
    try withChooser(idle) { chooser in
        #expect(chooser.best(.editor, repo: repo)?.id == zed, "none runs: the last used wins")
    }

    // Spotlight keeps no date for some apps; then the choices count.
    let undated = FakePlaces.with(vscode, zed)
    try withChooser(undated) { chooser in
        chooser.remember(app(zed, .editor), repo: "/a")
        chooser.remember(app(zed, .editor), repo: "/b")
        chooser.remember(app(vscode, .editor), repo: "/c")
        #expect(chooser.best(.editor, repo: repo)?.id == zed, "no dates: the most chosen wins")
    }

    var terminals = FakePlaces.with(terminal, ghostty, iterm)
    terminals.usedDaysAgo(terminal, 0)
    terminals.running = [iterm]
    try withChooser(terminals) { chooser in
        #expect(chooser.best(.terminal, repo: repo)?.id == iterm, "a running terminal wins over the last used")
    }
}

// The person's own choice for a repo is the strongest sign of all, for
// each kind, and it holds only for that repo.
@Test func theRememberedChoiceWins() throws {
    var env = FakePlaces.with(vscode, zed, terminal, ghostty, cursor)
    env.running = [vscode, ghostty]
    env.files = ["\(repo)/.vscode", "/Users/test/dev/api/.vscode", "\(home)/.claude", "\(home)/.codex"]
    env.contents["\(home)/.claude.json"] = Data(#"{"mcpServers": {"flare": {"command": "x"}}}"#.utf8)
    try withChooser(env) { chooser in
        chooser.remember(app(zed, .editor), repo: repo)
        chooser.remember(app(terminal, .terminal), repo: repo)
        chooser.remember(app("cli:codex", .agent), repo: repo)
        #expect(chooser.best(.editor, repo: repo)?.id == zed, "over a marker and a running editor")
        #expect(chooser.best(.terminal, repo: repo)?.id == terminal, "over a running terminal")
        #expect(chooser.best(.agent, repo: repo)?.id == "cli:codex", "over an agent with Flare")
        #expect(chooser.best(.editor, repo: "/Users/test/dev/api")?.id == vscode, "another repo keeps its own guess")
    }
}

// A remembered app that the person removed must not win: the guess goes on
// to the next sign, as if nothing were remembered (review focus 4).
@Test func aRememberedAppThatIsGoneFallsBack() throws {
    var before = FakePlaces.with(vscode, zed, terminal, ghostty)
    before.files = ["\(home)/.claude", "\(home)/.codex"]
    var after = before
    after.installed[zed] = nil
    after.installed[ghostty] = nil
    after.files = ["\(home)/.claude"]
    after.usedDaysAgo(vscode, 1)
    after.usedDaysAgo(terminal, 1)
    let name = "flare-places-tests-\(UUID().uuidString)"
    let defaults = try #require(UserDefaults(suiteName: name))
    defer { defaults.removePersistentDomain(forName: name) }

    let first = PlaceChooser(environment: before, defaults: defaults)
    first.remember(app(zed, .editor), repo: repo)
    first.remember(app(ghostty, .terminal), repo: repo)
    first.remember(app("cli:codex", .agent), repo: repo)

    let later = PlaceChooser(environment: after, defaults: defaults)
    #expect(later.best(.editor, repo: repo)?.id == vscode)
    #expect(later.best(.terminal, repo: repo)?.id == terminal)
    #expect(later.best(.agent, repo: repo)?.id == "cli:claude")
    #expect(!later.available(.editor, repo: repo).map(\.id).contains(zed))
}

// An agent that has Flare in its MCP config can read the plan itself, so it
// comes first; then the agent chosen last in any repo; then catalog order.
@Test func anAgentWithFlareComesFirst() throws {
    var env = FakePlaces.with(cursor)
    env.files = ["\(home)/.claude", "\(home)/.codex", "/opt/homebrew/bin/gemini"]
    env.contents["\(home)/.codex/config.toml"] = Data("[mcp_servers.flare]\ncommand = \"/x\"\n".utf8)
    try withChooser(env) { chooser in
        #expect(chooser.available(.agent).map(\.id) == ["cli:codex", "cli:claude", cursor, "cli:gemini"])
        #expect(chooser.available(.agent).first?.hasFlare == true)
        chooser.remember(app("cli:gemini", .agent), repo: "/Users/test/dev/other")
        #expect(chooser.available(.agent, repo: repo).map(\.id) == ["cli:codex", "cli:gemini", "cli:claude", cursor],
                "the last choice in another repo comes after Flare")
    }

    // A Flare entry in the repo's own .mcp.json counts for that repo only.
    var local = FakePlaces()
    local.files = ["\(home)/.claude", "\(home)/.codex"]
    local.contents["\(repo)/.mcp.json"] = Data(#"{"mcpServers": {"flare": {}}}"#.utf8)
    try withChooser(local) { chooser in
        #expect(chooser.best(.agent, repo: repo)?.id == "cli:claude")
        #expect(chooser.best(.agent, repo: repo)?.hasFlare == true)
        #expect(chooser.best(.agent, repo: "/Users/test/dev/api")?.hasFlare == false)
    }
}

// Claude Code is found from the files its installers leave, with no program
// run: the program in one of its install folders, or its home folder.
@Test(arguments: [
    ("the home folder", ["/Users/test/.claude"], true),
    ("the native installer", ["/Users/test/.local/bin/claude"], true),
    ("the old local install", ["/Users/test/.claude/local/claude"], true),
    ("Homebrew on Apple silicon", ["/opt/homebrew/bin/claude"], true),
    ("Homebrew on Intel or npm", ["/usr/local/bin/claude"], true),
    ("nothing of it", ["/Users/test/.config"], false),
] as [(String, [String], Bool)])
func claudeCodeIsFoundFromItsFolder(name: String, files: [String], found: Bool) throws {
    var env = FakePlaces()
    env.files = Set(files)
    try withChooser(env) { chooser in
        let agent = chooser.available(.agent).first { $0.id == "cli:claude" }
        #expect((agent != nil) == found, "\(name)")
        #expect(agent?.runsInTerminal ?? true, "\(name)")
    }
}

// The other agents have signs of their own: a program, a home folder, an
// app, or the Copilot Chat extension of VS Code.
@Test(arguments: [
    ("Codex from its home folder", FakePlaces(files: ["/Users/test/.codex"]), "cli:codex", true),
    ("Codex from its program", FakePlaces(files: ["/opt/homebrew/bin/codex"]), "cli:codex", true),
    ("Gemini CLI from its program", FakePlaces(files: ["/usr/local/bin/gemini"]), "cli:gemini", true),
    ("Aider from its program", FakePlaces(files: ["/Users/test/.local/bin/aider"]), "cli:aider", true),
    ("Cursor from its app", FakePlaces.with(cursor), cursor, true),
    ("Copilot from its extension", copilotMac(vscodeInstalled: true, folderThere: true), vscode, true),
    ("Copilot with no VS Code", copilotMac(vscodeInstalled: false, folderThere: true), vscode, false),
    ("Copilot whose folder is gone", copilotMac(vscodeInstalled: true, folderThere: false), vscode, false),
    ("VS Code with no Copilot", FakePlaces.with(vscode), vscode, false),
] as [(String, FakePlaces, String, Bool)])
func theOtherAgentsAreFoundFromTheirSigns(name: String, env: FakePlaces, id: String, found: Bool) throws {
    try withChooser(env) { chooser in
        let agent = chooser.available(.agent).first { $0.id == id }
        #expect((agent != nil) == found, "\(name)")
    }
}

/// copilotMac gives a Mac whose VS Code extension list has Copilot Chat.
private func copilotMac(vscodeInstalled: Bool, folderThere: Bool) -> FakePlaces {
    var env = vscodeInstalled ? FakePlaces.with(vscode) : FakePlaces()
    let list = #"[{"identifier": {"id": "esbenp.prettier-vscode"}, "relativeLocation": "esbenp.prettier-vscode-11.0.0"},"#
        + #" {"identifier": {"id": "GitHub.copilot-chat"}, "relativeLocation": "github.copilot-chat-0.32.4"}]"#
    env.contents["/Users/test/.vscode/extensions/extensions.json"] = Data(list.utf8)
    if folderThere {
        env.files = ["/Users/test/.vscode/extensions/github.copilot-chat-0.32.4"]
    }
    return env
}

// Flare looks for its own entry in the MCP config that it writes for each
// agent (internal/agent/setup.go), in each file's own format. A file with
// no entry, an entry in the wrong place or a broken file gives no Flare.
@Test(arguments: [
    ("Claude Code, user servers", "/Users/test/.claude.json",
     #"{"numStartups": 3, "mcpServers": {"other": {}, "flare": {"type": "stdio"}}}"#, "cli:claude", true),
    ("Claude Code, a project's servers", "/Users/test/.claude.json",
     #"{"projects": {"/Users/test/dev/api": {"mcpServers": {"flare": {}}}}}"#, "cli:claude", true),
    ("Claude Code, the repo's .mcp.json", "/Users/test/dev/web/.mcp.json",
     #"{"mcpServers": {"flare": {}}}"#, "cli:claude", true),
    ("Claude Code, another server only", "/Users/test/.claude.json",
     #"{"mcpServers": {"github": {}}, "projects": {"/x": {"mcpServers": {}}}}"#, "cli:claude", false),
    ("Claude Code, flare outside mcpServers", "/Users/test/.claude.json",
     #"{"flare": {}, "projects": {"/x": {"flare": true}}}"#, "cli:claude", false),
    ("Claude Code, a broken file", "/Users/test/.claude.json", #"{"mcpServers": {"flare": "#, "cli:claude", false),
    ("Cursor", "/Users/test/.cursor/mcp.json", #"{"mcpServers": {"flare": {"command": "x"}}}"#, cursor, true),
    ("Cursor, another server only", "/Users/test/.cursor/mcp.json", #"{"mcpServers": {"linear": {}}}"#, cursor, false),
    ("Cursor, a broken file", "/Users/test/.cursor/mcp.json", "not json", cursor, false),
    ("Codex, the table Flare writes", "/Users/test/.codex/config.toml",
     "model = \"o4\"\n\n[mcp_servers.flare]\ncommand = \"/x\"\nargs = [\"mcp\"]\n", "cli:codex", true),
    ("Codex, a quoted name and a comment", "/Users/test/.codex/config.toml",
     "[ mcp_servers . \"flare\" ] # added by hand\ncommand = \"/x\"\n", "cli:codex", true),
    ("Codex, a sub-table only", "/Users/test/.codex/config.toml",
     "[mcp_servers.flare.env]\nX = \"1\"\n", "cli:codex", true),
    ("Codex, an inline table", "/Users/test/.codex/config.toml",
     "[mcp_servers]\nflare = { command = \"/x\" }\n", "cli:codex", true),
    ("Codex, a commented table", "/Users/test/.codex/config.toml",
     "# [mcp_servers.flare]\n[mcp_servers.github]\ncommand = \"gh\"\n", "cli:codex", false),
    ("Codex, flare as a key of another table", "/Users/test/.codex/config.toml",
     "[profiles]\nflare = { model = \"x\" }\n[mcp_servers.flarex]\n", "cli:codex", false),
    ("Codex, a broken file", "/Users/test/.codex/config.toml", "\u{FFFD}[mcp_servers.fla", "cli:codex", false),
] as [(String, String, String, String, Bool)])
func theFlareKeyIsFoundInEachConfig(name: String, path: String, content: String, agent: String, want: Bool) throws {
    var env = FakePlaces.with(cursor)
    env.files = ["/Users/test/.claude", "/Users/test/.codex"]
    env.contents[path] = Data(content.utf8)
    try withChooser(env) { chooser in
        let found = chooser.available(.agent, repo: repo).first { $0.id == agent }
        #expect(found?.hasFlare == want, "\(name)")
    }
}

// The copied line must reach the agent as one argument, whatever the folder
// holds: a space, a single quote, the quotes of a command in the plan, a
// new line (review focus 5). A real shell reads it, with the program
// replaced by a function that prints its arguments, so the test proves
// what the shell does and not what the quoting looks like.
@Test(arguments: ["/bin/sh", "/bin/zsh"])
func theAgentLineQuotesAQuoteInThePath(shell: String) throws {
    let folder = "/Users/bob/dev/bob's app"
    let plan = [TestFolder(folder: folder, steps: [
        TestStep(title: "Update the direct packages", commands: ["pnpm update 'left-pad@1.3.0' \"x\" $HOME `id` !!"],
                 packages: [TestPackage(name: "left-pad", from: "1.1.0", to: "1.3.0")]),
    ])]
    let prompts = [
        Opener.agentPrompt(thingID: "repo:abc", folder: folder, plan: plan, hasFlare: true),
        Opener.agentPrompt(thingID: "repo:abc", folder: folder, plan: plan, hasFlare: false),
    ]
    let claude = PlaceApp(id: "cli:claude", name: "Claude Code", kind: .agent, runsInTerminal: true, hasFlare: true)
    let aider = PlaceApp(id: "cli:aider", name: "Aider", kind: .agent, runsInTerminal: true, hasFlare: false)
    for prompt in prompts {
        #expect(try shellWords(shell, function: "claude", line: Opener.agentLine(claude, prompt: prompt)) == [prompt])
        // Aider reads a bare argument as a file to edit, so its prompt goes
        // after --message, still as one argument.
        #expect(try shellWords(shell, function: "aider", line: Opener.agentLine(aider, prompt: prompt)) == ["--message", prompt])
    }
}

/// shellWords runs `line` in `shell` with `function` defined to print each
/// of its arguments followed by a NUL, and gives the arguments.
private func shellWords(_ shell: String, function: String, line: String) throws -> [String] {
    let process = Process()
    process.executableURL = URL(fileURLWithPath: shell)
    // -f keeps zsh from reading the person's rc files.
    let script = "\(function)() { printf '%s\\0' \"$@\"; }\n\(line)\n"
    process.arguments = shell.hasSuffix("zsh") ? ["-f", "-c", script] : ["-c", script]
    let out = Pipe()
    process.standardOutput = out
    try process.run()
    let data = out.fileHandleForReading.readDataToEndOfFile()
    process.waitUntilExit()
    var words = String(decoding: data, as: UTF8.self).components(separatedBy: "\0")
    if words.last == "" {
        words.removeLast()
    }
    return words
}

struct TestPackage: PromptPlanPackage {
    let name: String
    let from: String
    let to: String
}

struct TestStep: PromptPlanStep {
    let title: String
    let commands: [String]
    let packages: [TestPackage]
}

struct TestFolder: PromptPlanFolder {
    let folder: String
    let steps: [TestStep]
}

// An agent without Flare cannot read flare_repo_plan, so its prompt carries
// the plan: each step, its commands and its packages, between the same
// first and last sentences. An agent with Flare gets the short prompt of
// the spec, word for word, because the spec fixed those words.
@Test func thePromptWithoutFlareHoldsThePlan() throws {
    let plan = [
        TestFolder(folder: "/Users/test/dev/web/apps/site", steps: [
            TestStep(title: "Update the direct packages", commands: ["pnpm update 'next@14.2.30'"],
                     packages: [TestPackage(name: "next", from: "14.2.3", to: "14.2.30")]),
            TestStep(title: "Remove the packages with no fix", commands: [],
                     packages: [TestPackage(name: "event-stream", from: "3.3.6", to: "")]),
        ]),
        TestFolder(folder: "/Users/test/dev/web/apps/api", steps: [
            TestStep(title: "Update the direct packages", commands: ["uv lock --upgrade-package 'jinja2'", "uv sync"],
                     packages: [TestPackage(name: "jinja2", from: "3.1.2", to: "3.1.6")]),
        ]),
    ]
    let first = "Fix the vulnerable packages that Flare found in /Users/test/dev/web."
    let last = "Do the same-major updates first and the new majors last. Run the tests after each step. Do not commit."

    let short = Opener.agentPrompt(thingID: "repo:9f2", folder: "/Users/test/dev/web", plan: plan, hasFlare: true)
    #expect(short == "\(first) Read the plan with flare_repo_plan for the thing repo:9f2. \(last)")

    let long = Opener.agentPrompt(thingID: "repo:9f2", folder: "/Users/test/dev/web", plan: plan, hasFlare: false)
    #expect(long.hasPrefix(first))
    #expect(long.hasSuffix(last))
    #expect(!long.contains("flare_repo_plan"))
    for part in [
        "/Users/test/dev/web/apps/site", "/Users/test/dev/web/apps/api",
        "Update the direct packages", "Remove the packages with no fix",
        "pnpm update 'next@14.2.30'", "uv lock --upgrade-package 'jinja2'", "uv sync",
        "next 14.2.3 to 14.2.30", "event-stream 3.3.6 (no fix)", "jinja2 3.1.2 to 3.1.6",
    ] {
        #expect(long.contains(part), "\(part)")
    }
    // The second folder comes after the first, as the plan orders them.
    let site = try #require(long.range(of: "apps/site"))
    let api = try #require(long.range(of: "apps/api"))
    #expect(site.lowerBound < api.lowerBound)
}

// Each editor opens a file at a line with its own link; an editor whose
// link form Flare could not check gets no link, and Opener opens the file.
@Test(arguments: [
    ("Cursor", cursor, "/Users/test/dev/web/package.json", 23, "cursor://file/Users/test/dev/web/package.json:23"),
    ("VS Code", vscode, "/Users/test/dev/web/package.json", 23, "vscode://file/Users/test/dev/web/package.json:23"),
    ("VS Code Insiders", insiders, "/Users/test/dev/web/package.json", 23,
     "vscode-insiders://file/Users/test/dev/web/package.json:23"),
    ("Zed", zed, "/Users/test/dev/web/go.mod", 5, "zed://file/Users/test/dev/web/go.mod:5"),
    ("a path with a space and a quote", vscode, "/Users/bob/dev/bob's app/package.json", 7,
     "vscode://file/Users/bob/dev/bob's%20app/package.json:7"),
    ("a path with a hash", zed, "/Users/test/dev/c#/go.mod", 2, "zed://file/Users/test/dev/c%23/go.mod:2"),
    ("Windsurf", windsurf, "/Users/test/dev/web/package.json", 23, nil),
    ("Sublime Text", sublime, "/Users/test/dev/web/package.json", 23, nil),
    ("GoLand", goland, "/Users/test/dev/web/go.mod", 23, nil),
    ("Xcode", xcode, "/Users/test/dev/web/Package.swift", 23, nil),
    ("no line", cursor, "/Users/test/dev/web/package.json", 0, nil),
    ("a path that is not absolute", cursor, "dev/web/package.json", 3, nil),
] as [(String, String, String, Int, String?)])
func theLineLinkOfEachEditor(name: String, id: String, path: String, line: Int, want: String?) {
    let link = Opener.lineLink(for: app(id, .editor), path: path, line: line)
    #expect(link?.absoluteString == want, "\(name)")
}

// Most terminals open a folder that they are given; Warp takes it in its
// own link, and WezTerm runs an opened file as a script, so it only comes
// to the front and the copied line starts with the cd.
@Test(arguments: [
    ("Terminal", terminal, "npm update", TerminalLaunch.openFolder, "npm update"),
    ("iTerm2", iterm, "npm update", .openFolder, "npm update"),
    ("Ghostty", ghostty, "npm update", .openFolder, "npm update"),
    ("kitty", kitty, "npm update", .openFolder, "npm update"),
    ("Warp", warp, "npm update", .openURL(URL(string: "warp://action/new_window?path=%2FUsers%2Fbob%2Fdev%2Fbob%27s%20app")!),
     "npm update"),
    ("WezTerm", wezterm, "npm update", .activate, "cd '/Users/bob/dev/bob'\\''s app' && npm update"),
    ("WezTerm with nothing to copy", wezterm, "", .activate, "cd '/Users/bob/dev/bob'\\''s app'"),
    ("Terminal with nothing to copy", terminal, "", .openFolder, ""),
] as [(String, String, String, TerminalLaunch, String)])
func eachTerminalOpensTheFolderItsOwnWay(name: String, id: String, text: String, launch: TerminalLaunch, copied: String) {
    let plan = Opener.terminalLaunch(for: app(id, .terminal), folder: "/Users/bob/dev/bob's app", text: text)
    #expect(plan.launch == launch, "\(name)")
    #expect(plan.copied == copied, "\(name)")
}
