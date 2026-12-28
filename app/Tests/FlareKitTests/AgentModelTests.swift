import Foundation
import Testing

@testable import FlareKit

// Agent access in Settings (app stages 3 and 4 plan, Task 17;
// ruling R191). No test opens the real dialog: it sits behind
// AccessConfirming, and the engine behind SettingsRunning (the fake of
// FoldersModelTests.swift), so these tests run no child process and open no
// window. The runner's own tests in EngineRunnerTests.swift check the
// arguments that reach the engine.

/// FakeConfirmer stands in for the dialog: it gives the answer that the test
/// chose. With a gate, it waits for the gate first, so a test can look at
/// the model while the dialog shows.
@MainActor
final class FakeConfirmer: AccessConfirming {
    var answer: Bool
    var gate: Gate?
    /// The number of times the dialog showed.
    var asks = 0

    init(_ answer: Bool, gate: Gate? = nil) {
        self.answer = answer
        self.gate = gate
    }

    func confirmAccess() async -> Bool {
        asks += 1
        if let gate { await gate.wait() }
        return answer
    }
}

/// The engine of the app bundle, named in the terminal command of a refusal.
/// It is relative to the MacOS folder, as Bundle.url(forAuxiliaryExecutable:)
/// gives it on macOS 15: its path(percentEncoded:) is only "flare-engine".
private let bundleEngine = URL(
    filePath: "flare-engine", relativeTo: URL(filePath: "/Applications/Flare.app/Contents/MacOS/"))

@MainActor
@Test func theTabShowsTheStoredAccessAndTheSetupLines() async {
    let runner = FakeSettingsRunner(stored: [])
    runner.access = true
    runner.accessSince = fakeEnableTime
    let setup = AgentSetup(
        claudeCode: "claude mcp add flare -- '/Applications/My Apps/Flare.app/Contents/MacOS/flare-engine' mcp",
        cursor: "{}", codex: "[x]",
        grokBuild: "grok mcp add flare -- '/Applications/My Apps/Flare.app/Contents/MacOS/flare-engine' mcp")
    runner.setup = .success(setup)
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    await model.load()
    #expect(model.on)
    #expect(model.since == fakeEnableTime)
    #expect(model.setup == setup)
    #expect(model.problem == nil)
    #expect(runner.agentCalls.isEmpty)
}

// Turning access on sends the findings off the Mac, so it asks first, and
// while the dialog shows the engine is not even read (ruling R191).
@MainActor
@Test func turningOnAsksFirstAndRunsNothing() async {
    let runner = FakeSettingsRunner(stored: [])
    let gate = Gate()
    let confirmer = FakeConfirmer(false, gate: gate)
    let model = AgentModel(runner: runner, confirmer: confirmer)
    await model.load()
    let readsBefore = runner.reads
    let turnOn = Task { await model.turnOn() }
    await eventually("the dialog shows") { confirmer.asks == 1 }
    await settle()
    #expect(model.busy)
    #expect(runner.reads == readsBefore)
    #expect(runner.agentCalls.isEmpty)
    gate.open()
    await turnOn.value
}

// "Cancel", Return and Escape all give false: access stays off, and the
// engine is never called.
@MainActor
@Test func cancelLeavesAccessOff() async {
    let runner = FakeSettingsRunner(stored: [])
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(false))
    await model.load()
    await model.turnOn()
    #expect(!model.on)
    #expect(runner.agentCalls.isEmpty)
    #expect(!model.busy)
}

// The dialog: "Cancel" comes first and has Return, and "Turn on" has no
// key, so a stray Return never turns access on. The alert is made and never
// shown.
@MainActor
@Test func theDialogMakesCancelTheReturnKey() {
    let alert = makeAccessAlert()
    #expect(alert.buttons.map(\.title) == ["Cancel", "Turn on"])
    #expect(alert.buttons.map(\.keyEquivalent) == ["\r", ""])
    #expect(alert.alertStyle == .warning)
    #expect(alert.informativeText == AgentModel.warning)
}

// R782: the owner found one long paragraph a wall of text, so the dialog has
// four short paragraphs with a blank line between them. The way off says
// "Settings" and never "here", because the dialog also shows on the welcome
// window. NSAlert keeps the newlines of its text, so the alert shows them.
@MainActor
@Test func theDialogTextIsFourShortParagraphsThatNameSettingsForTheWayOff() {
    let paragraphs = makeAccessAlert().informativeText.components(separatedBy: "\n\n")
    #expect(paragraphs.count == 4)
    #expect(paragraphs.allSatisfy { !$0.isEmpty && !$0.contains("\n") })
    #expect(paragraphs[3].contains("Settings"))
    #expect(!AgentModel.warning.lowercased().contains("here"))
}

@MainActor
@Test func confirmTurnsAccessOnWithTheAppPath() async {
    let runner = FakeSettingsRunner(stored: [])
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    await model.load()
    await model.turnOn()
    #expect(runner.agentCalls == [true])
    #expect(model.on)
    // The time is the one that the engine stored.
    #expect(model.since == fakeEnableTime)
    #expect(model.problem == nil)
}

// An enable that the engine stored stays a success when the read after it
// fails: the tab shows "On" without the time, and no problem.
@MainActor
@Test func aFailedReadAfterAnEnableKeepsItOn() async {
    let runner = FakeSettingsRunner(stored: [])
    runner.readErrorAfterChange = .failed("flare-engine settings: open the database: busy")
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    await model.load()
    await model.turnOn()
    #expect(model.on)
    #expect(model.since == nil)
    #expect(model.problem == nil)
}

// Turning access off gives nothing away, so it shows no dialog (R41,
// ruling R191).
@MainActor
@Test func turningOffNeedsNoDialog() async {
    let runner = FakeSettingsRunner(stored: [])
    runner.access = true
    runner.accessSince = fakeEnableTime
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    await model.load()
    await model.turnOff()
    #expect(runner.agentCalls == [false])
    #expect(!model.on)
    #expect(model.since == nil)
}

// The engine refuses `--app` when it cannot confirm that the Flare app
// started it (rulings R189 and R235). The tab then gives the reason and the
// terminal command that turns access on after the engine's own warning and
// a typed yes. An engine path with a control character gets no command,
// because a terminal takes the control characters of a paste as keys
// (ruling R247).
@MainActor
@Test(arguments: [
    ("the bundle", bundleEngine, "'/Applications/Flare.app/Contents/MacOS/flare-engine' agent enable" as String?),
    ("a control character in the path", URL(filePath: "/Applications/x\u{15}open -a Calculator\r/Flare.app/Contents/MacOS/flare-engine"), nil),
] as [(String, URL, String?)])
func aRefusedEnableSaysSoAndStaysOff(name: String, engine: URL, command: String?) async {
    let runner = FakeSettingsRunner(stored: [])
    runner.agentResult = .refused("this build of Flare is not signed")
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true), engine: engine)
    await model.load()
    await model.turnOn()
    #expect(runner.agentCalls == [true], "\(name)")
    #expect(!model.on, "\(name)")
    #expect(model.problem == .refused(reason: "this build of Flare is not signed", command: command), "\(name)")
}

// A scan holds the engine lock, or the engine fails: access stays off, and
// the tab says why.
@MainActor
@Test(arguments: [
    (CommandResult.locked, FoldersProblem.locked),
    (.failed("flare-engine agent enable: open the database: disk full"), .failed("flare-engine agent enable: open the database: disk full")),
])
func anEnableThatIsNotDoneStaysOff(result: CommandResult, problem: FoldersProblem) async {
    let runner = FakeSettingsRunner(stored: [])
    runner.agentResult = result
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true), engine: bundleEngine)
    await model.load()
    await model.turnOn()
    #expect(!model.on)
    #expect(model.problem == problem)
}

// An enable reads the stored access first. When a terminal turned access
// on after the tab read it, the engine is not called again, so the time
// that access went on stays as it is; when the read fails, nothing runs.
@MainActor
@Test func anEnableReadsTheStoredAccessFirst() async {
    let runner = FakeSettingsRunner(stored: [])
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    await model.load()
    let earlier = Date(timeIntervalSince1970: 1_790_000_000)
    runner.access = true
    runner.accessSince = earlier
    await model.turnOn()
    #expect(runner.agentCalls.isEmpty)
    #expect(model.on)
    #expect(model.since == earlier)

    let failing = FakeSettingsRunner(stored: [])
    let other = AgentModel(runner: failing, confirmer: FakeConfirmer(true))
    await other.load()
    failing.readError = .failed("flare-engine settings: open the database: it is newer than this engine")
    await other.turnOn()
    #expect(failing.agentCalls.isEmpty)
    #expect(!other.on)
    #expect(other.problem == .failed("flare-engine settings: open the database: it is newer than this engine"))
}

// The setup texts hold the path of the engine. A path with a control
// character would put those keys into the person's terminal at the paste
// (ruling R247), so the tab does not show such a text. The newlines between
// the lines of a text are no such risk, but a newline in the path is: it
// ends the shell line at the paste, so the path itself is checked for the
// shell line, and for every text, because the engine path of the app decides
// (R258). A text of Cursor or Codex is blocked alone when it holds a raw
// control character such as U+007F.
@MainActor
@Test(arguments: [
    ("plain texts", bundleEngine, exampleAgentSetup, [true, true, true, true]),
    ("a control character in the shell line", bundleEngine,
     AgentSetup(
        claudeCode: "claude mcp add flare -- '/Applications/x\u{1B}[201~\u{15}open -a Calculator\r/flare-engine' mcp",
        cursor: exampleAgentSetup.cursor, codex: exampleAgentSetup.codex, grokBuild: exampleAgentSetup.grokBuild),
     [false, true, true, true]),
    ("a newline in the path", URL(filePath: "/Applications/x\nopen -a Calculator\n/flare-engine"),
     AgentSetup(
        claudeCode: "claude mcp add flare -- '/Applications/x\nopen -a Calculator\n/flare-engine' mcp",
        cursor: exampleAgentSetup.cursor, codex: exampleAgentSetup.codex, grokBuild: exampleAgentSetup.grokBuild),
     [false, false, false, false]),
    // Go's json.Marshal leaves U+007F raw, so the JSON of Cursor can hold it.
    ("a raw DEL in the Cursor text", bundleEngine,
     AgentSetup(
        claudeCode: exampleAgentSetup.claudeCode,
        cursor: "{\"command\": \"/Applications/x\u{7F}y/flare-engine\"}", codex: exampleAgentSetup.codex,
        grokBuild: exampleAgentSetup.grokBuild),
     [true, false, true, true]),
    ("a control character in the Grok Build shell line", bundleEngine,
     AgentSetup(
        claudeCode: exampleAgentSetup.claudeCode, cursor: exampleAgentSetup.cursor, codex: exampleAgentSetup.codex,
        grokBuild: "grok mcp add flare -- '/Applications/x\u{1B}y/flare-engine' mcp"),
     [true, true, true, false]),
] as [(String, URL, AgentSetup, [Bool])])
func aSetupTextWithAControlCharacterIsNotShown(name: String, engine: URL, setup: AgentSetup, shown: [Bool]) async {
    let runner = FakeSettingsRunner(stored: [])
    runner.setup = .success(setup)
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true), engine: engine)
    await model.load()
    let choices: [AgentChoice] = [.claudeCode, .cursor, .codex, .grokBuild]
    let texts = choices.map { model.setupText($0) != nil }
    #expect(texts == shown, "\(name)")
    #expect(choices.map { model.isBlocked($0) } == shown.map { !$0 }, "\(name)")
}

// The engine's JSON is a contract: this is the file that the Go test
// TestAgentSetupGivesEachAgentApartAsJSON compares the engine's output with.
@Test func theSetupDecodesEachAgent() throws {
    let setup = try agentSetupFixture()
    #expect(setup.claudeCode.hasPrefix("claude mcp add --scope user flare -- "))
    #expect(setup.cursor.contains("\"mcpServers\""))
    #expect(setup.codex.hasPrefix("[mcp_servers.flare]"))
    #expect(setup.grokBuild.hasPrefix("grok mcp add flare -- "))
    // Each text names the engine that the file was made for.
    for text in [setup.claudeCode, setup.cursor, setup.codex, setup.grokBuild] {
        #expect(text.contains("/Applications/Flare.app/Contents/MacOS/flare-engine"))
    }
}

// The picker shows one agent, and Copy gives only its text (R700).
@MainActor
@Test func eachChoiceGivesOnlyItsOwnText() async throws {
    let setup = try agentSetupFixture()
    let runner = FakeSettingsRunner(stored: [])
    runner.setup = .success(setup)
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    await model.load()
    let rows: [(AgentChoice, String?, String?)] = [
        (.claudeDesktop, nil, nil),
        (.claudeCode, setup.claudeCode, "Run this in a terminal:"),
        (.cursor, setup.cursor, "Add this to ~/.cursor/mcp.json:"),
        (.codex, setup.codex, "Add this to ~/.codex/config.toml:"),
        (.grokBuild, setup.grokBuild, "Or for the Terminal UI (~/.grok/config.toml), run this in a terminal:"),
    ]
    for (choice, text, lead) in rows {
        #expect(model.setupText(choice) == text, "\(choice)")
        #expect(model.setupLead(choice) == lead, "\(choice)")
    }
    // Before the read, and after a failed one, no choice has a text.
    let failing = FakeSettingsRunner(stored: [])
    failing.setup = .failure(.failed("flare-engine: agent setup failed"))
    let empty = AgentModel(runner: failing, confirmer: FakeConfirmer(true))
    #expect(AgentChoice.allCases.allSatisfy { empty.setupText($0) == nil })
    await empty.load()
    #expect(AgentChoice.allCases.allSatisfy { empty.setupText($0) == nil })
}

// The person sees Claude Desktop first only when its button can open the
// extension; a person's own choice stays when the tab reads again.
@MainActor
@Test(arguments: [
    ("the button can show", URL(filePath: "/x/Flare.mcpb") as URL?, URL(filePath: "/x/Claude.app") as URL?, AgentChoice.claudeDesktop),
    ("Claude Desktop is not installed", URL(filePath: "/x/Flare.mcpb") as URL?, nil as URL?, .claudeCode),
    ("the bundle has no extension", nil as URL?, URL(filePath: "/x/Claude.app") as URL?, .claudeCode),
] as [(String, URL?, URL?, AgentChoice)])
func theFirstChoiceIsClaudeDesktopOnlyWhenItsButtonCanShow(
    name: String, file: URL?, app: URL?, want: AgentChoice
) async {
    let model = AgentModel(
        runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true),
        claudeDesktop: FakeClaudeDesktop(file: file, app: app))
    await model.load()
    #expect(model.choice == want, "\(name)")
    model.choice = .cursor
    await model.load()
    #expect(model.choice == .cursor, "\(name): a later read keeps the person's choice")
}

// The setup lines name the engine in the app bundle, which does not move
// while the app runs, so each showing of the tab reads the access but not
// the lines again.
@MainActor
@Test func theSetupLinesAreReadOnce() async {
    let runner = FakeSettingsRunner(stored: [])
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    await model.load()
    await model.load()
    #expect(runner.setupReads == 1)
    #expect(runner.reads == 2)
}

// One change at a time: a turn off while the enable runs starts no second
// engine process, which would only meet the lock. It runs in a task of its
// own, so a model that lets it through fails the test at the gate and does
// not hang it.
@MainActor
@Test func aTurnOffWhileAnEnableRunsDoesNothing() async {
    let gate = Gate()
    let runner = FakeSettingsRunner(stored: [], gate: gate)
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    await model.load()
    let first = Task { await model.turnOn() }
    await eventually("the enable runs") { model.busy }
    let second = Task { await model.turnOff() }
    await settle()
    gate.open()
    await first.value
    await second.value
    #expect(runner.agentCalls == [true])
    #expect(model.on)
    #expect(!model.busy)
}

// The tab reads the access each time it shows. A read that started before
// a change and ends after it holds the old state, and must not put it back
// on screen over the state that the change stored.
@MainActor
@Test func aLoadThatEndsAfterAnAccessChangeDoesNotUndoIt() async {
    let gate = Gate()
    let runner = FakeSettingsRunner(stored: [])
    runner.access = true
    runner.accessSince = fakeEnableTime
    runner.readGate = gate
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    let load = Task { await model.load() }
    await eventually("the load reads") { runner.reads == 1 }
    await model.turnOff()
    gate.open()
    await load.value
    #expect(!model.on)
}

// Switching tabs cancels the tab's read, and the runner then stops the
// engine with a failure; that is no problem for the person.
@MainActor
@Test func aCancelledAccessLoadShowsNoProblem() async {
    let gate = Gate()
    let runner = FakeSettingsRunner(stored: [])
    runner.readGate = gate
    runner.readError = .failed("The settings read was stopped")
    let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true))
    let load = Task { await model.load() }
    await eventually("the load reads") { runner.reads == 1 }
    load.cancel()
    gate.open()
    await load.value
    #expect(model.problem == nil)
}

/// FakeClaudeDesktop stands in for Claude Desktop and the extension file:
/// it opens nothing and records what the model asked to open.
@MainActor
final class FakeClaudeDesktop: ClaudeDesktopOpening {
    var file: URL?
    var app: URL?
    var opened: [(file: URL, app: URL)] = []

    init(file: URL?, app: URL?) {
        self.file = file
        self.app = app
    }

    func extensionFile() -> URL? { file }
    func appURL() -> URL? { app }
    func open(_ file: URL, with app: URL) { opened.append((file, app)) }
}

// The button shows only when the bundle carries Flare.mcpb and Claude Desktop
// is installed; with either missing it is off and says which one.
@MainActor
@Test(arguments: [
    (true, true, ClaudeDesktopButton.ready),
    (true, false, ClaudeDesktopButton.unavailable(AgentModel.noDesktopWords)),
    (false, true, ClaudeDesktopButton.unavailable(AgentModel.noExtensionWords)),
    (false, false, ClaudeDesktopButton.unavailable(AgentModel.noExtensionWords)),
] as [(Bool, Bool, ClaudeDesktopButton)])
func theClaudeDesktopButtonNeedsTheFileAndTheApp(hasFile: Bool, hasApp: Bool, want: ClaudeDesktopButton) async {
    let desktop = FakeClaudeDesktop(
        file: hasFile ? URL(filePath: "/Applications/Flare.app/Contents/Resources/Flare.mcpb") : nil,
        app: hasApp ? URL(filePath: "/Applications/Claude.app") : nil)
    let model = AgentModel(
        runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true), claudeDesktop: desktop)
    await model.load()
    #expect(model.desktop == want)
}

// A build with no opener at all (nothing wired) is a build with no extension.
@MainActor
@Test func aModelWithNoOpenerHasNoClaudeDesktopButton() async {
    let model = AgentModel(runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true))
    await model.load()
    #expect(model.desktop == .unavailable(AgentModel.noExtensionWords))
}

// The press opens exactly the bundle's file with Claude Desktop, and nothing
// else; a press while the button is off opens nothing.
@MainActor
@Test func connectingOpensTheBundledFileWithClaudeDesktop() async {
    let file = URL(filePath: "/Applications/Flare.app/Contents/Resources/Flare.mcpb")
    let app = URL(filePath: "/Applications/Claude.app")
    let desktop = FakeClaudeDesktop(file: file, app: app)
    let model = AgentModel(
        runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true), claudeDesktop: desktop)
    await model.load()
    model.connectClaudeDesktop()
    #expect(desktop.opened.count == 1)
    #expect(desktop.opened.first?.file == file)
    #expect(desktop.opened.first?.app == app)

    // Claude Desktop is removed after the tab showed: the press opens
    // nothing and the button turns off.
    desktop.app = nil
    model.connectClaudeDesktop()
    #expect(desktop.opened.count == 1)
    #expect(model.desktop == .unavailable(AgentModel.noDesktopWords))
}

/// FakeGrokBuild stands in for Grok Build.app: it opens nothing and records
/// what the model asked to open.
@MainActor
final class FakeGrokBuild: GrokBuildOpening {
    var app: URL?
    var opened: [(link: URL, app: URL)] = []

    init(app: URL?) {
        self.app = app
    }

    func appURL() -> URL? { app }
    func open(_ link: URL, with app: URL) { opened.append((link, app)) }
}

// The Grok Build install link carries the exact engine path as a base64 JSON
// stdio server config under `cursor://anysphere.cursor-deeplink/mcp/install`,
// percent-encoding base64's `+`, `/` and `=`. Relative paths, paths with
// control characters or concealed whitespace that Grok Build's own security
// check rejects, and links over the documented byte cap produce no link.
@Test(arguments: [
    ("bundle path", "/Applications/Flare.app/Contents/MacOS/flare-engine", true),
    ("path with a single space", "/Applications/My Apps/Flare.app/Contents/MacOS/flare-engine", true),
    ("relative path", "flare-engine", false),
    ("control character", "/Applications/x\u{1B}y/flare-engine", false),
    ("double space", "/Applications/My  Apps/flare-engine", false),
    ("zero-width space", "/Applications/x\u{200B}y/flare-engine", false),
    ("overlong path", "/" + String(repeating: "a", count: GrokBuildLink.maxURLBytes), false),
] as [(String, String, Bool)])
func theGrokBuildInstallLinkEncodesTheEngineAndRefusesBadPaths(name: String, path: String, valid: Bool) throws {
    let url = GrokBuildLink.mcpInstall(enginePath: path)
    guard valid else {
        #expect(url == nil, "\(name)")
        return
    }
    let link = try #require(url, "\(name)")
    let parts = try #require(URLComponents(url: link, resolvingAgainstBaseURL: false), "\(name)")
    #expect(parts.scheme == "cursor", "\(name)")
    #expect(parts.host == "anysphere.cursor-deeplink", "\(name)")
    #expect(parts.path == "/mcp/install", "\(name)")
    let rawQuery = try #require(parts.percentEncodedQuery, "\(name)")
    #expect(rawQuery.hasPrefix("name=flare&config="), "\(name)")
    let rawConfig = String(rawQuery.dropFirst("name=flare&config=".count))
    // Base64 characters outside RFC 3986 unreserved must be percent-encoded.
    #expect(!rawConfig.contains("+") && !rawConfig.contains("/") && !rawConfig.contains("="), "\(name)")
    let base64 = try #require(rawConfig.removingPercentEncoding, "\(name)")
    let data = try #require(Data(base64Encoded: base64), "\(name)")
    struct Decoded: Decodable, Equatable {
        let command: String
        let args: [String]
    }
    let decoded = try JSONDecoder().decode(Decoded.self, from: data)
    #expect(decoded == Decoded(command: path, args: ["mcp"]), "\(name)")
}

// Grok Build shares its bundle ID with Cursor, so only a bundle named
// "Grok Build.app" or carrying the `grok-build` CLI shim counts as Grok Build.
@Test(arguments: [
    ("Grok Build.app", "/Applications/Grok Build.app", false, true),
    ("Cursor.app without shim", "/Applications/Cursor.app", false, false),
    ("renamed bundle with shim", "/Applications/MyBuild.app", true, true),
] as [(String, String, Bool, Bool)])
func onlyGrokBuildBundlesMatchGrokBuild(name: String, appPath: String, hasShim: Bool, want: Bool) {
    let url = URL(filePath: appPath)
    let matched = SystemGrokBuild.isGrokBuildApp(url) { checked in
        hasShim && checked.hasSuffix("/Contents/Resources/app/bin/grok-build")
    }
    #expect(matched == want, "\(name)")
}

// "Connect to Grok Build" is enabled only when Flare can build a safe install
// link and Grok Build is installed; with either missing it is off and says why.
@MainActor
@Test(arguments: [
    ("ready", bundleEngine as URL?, true, GrokBuildButton.ready),
    ("Grok Build not installed", bundleEngine as URL?, false, .unavailable(AgentModel.noGrokBuildAppWords)),
    ("no engine", nil as URL?, true, .unavailable(AgentModel.noGrokBuildLinkWords)),
    ("control character in engine path", URL(filePath: "/Applications/x\u{1B}y/flare-engine") as URL?, true,
     .unavailable(AgentModel.noGrokBuildLinkWords)),
] as [(String, URL?, Bool, GrokBuildButton)])
func theGrokBuildButtonNeedsTheLinkAndTheApp(
    name: String, engine: URL?, hasApp: Bool, want: GrokBuildButton
) async {
    let opener = FakeGrokBuild(app: hasApp ? URL(filePath: "/Applications/Grok Build.app") : nil)
    let model = AgentModel(
        runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true), engine: engine, grokBuild: opener)
    await model.load()
    #expect(model.grokBuild == want, "\(name)")
}

// The press opens the install link with Grok Build, and nothing when the app
// was removed after the tab loaded.
@MainActor
@Test func connectingOpensTheInstallLinkWithGrokBuild() async throws {
    let app = URL(filePath: "/Applications/Grok Build.app")
    let opener = FakeGrokBuild(app: app)
    let model = AgentModel(
        runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true), engine: bundleEngine,
        grokBuild: opener)
    await model.load()
    let expectedLink = try #require(model.grokBuildInstallLink)
    model.connectGrokBuild()
    #expect(opener.opened.count == 1)
    #expect(opener.opened.first?.link == expectedLink)
    #expect(opener.opened.first?.app == app)

    opener.app = nil
    model.connectGrokBuild()
    #expect(opener.opened.count == 1)
    #expect(model.grokBuild == .unavailable(AgentModel.noGrokBuildAppWords))
}

// The ChatGPT desktop line names the engine path of this app, so the person
// can type it into ChatGPT; a path with a control character gets no line.
@MainActor
@Test func theChatGPTLineNamesTheEngine() {
    let model = AgentModel(
        runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true), engine: bundleEngine)
    #expect(model.chatGPTWords?.contains("command /Applications/Flare.app/Contents/MacOS/flare-engine, argument mcp") == true)
    let odd = AgentModel(
        runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true),
        engine: URL(filePath: "/Applications/x\u{1B}y/flare-engine"))
    #expect(odd.chatGPTWords == nil)
    #expect(AgentModel(runner: FakeSettingsRunner(stored: []), confirmer: FakeConfirmer(true)).chatGPTWords == nil)
}

// The line under the group "Connect an agent" follows the access: a fixed
// "no data while access is off" under an on switch told the person something
// false. It never says "On since" again, because the switch row says that.
@Suite struct AgentStateLineTests {
    @Test(arguments: [false, true])
    func theSetupLineFollowsTheAccess(isOn: Bool) {
        let line = agentSetupLine(isOn: isOn)
        // With access off the switch row says so once; the section says
        // what the setup gives only while access is on.
        #expect(line == (isOn ? "Your agent can read what Flare found." : nil))
    }

    @Test(arguments: [
        (false, nil as Date?, "off"),
        (true, Date(timeIntervalSince1970: 1_700_000_000), "on with a time"),
        (true, nil as Date?, "on with no time"),
    ])
    func theSwitchLineGivesTheStateAndTheTimeOnlyWhenOn(isOn: Bool, since: Date?, row: String) {
        let line = agentStateLine(isOn: isOn, since: since)
        #expect(line.contains("On since") == (isOn && since != nil), Comment(rawValue: row))
    }
}
