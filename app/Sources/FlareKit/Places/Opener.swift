import AppKit
import Foundation

// Opening an editor and building the text that the person pastes (repo fix
// plan design, section 4.0; the generic prompt of every other thing, ruling
// R666). The app never runs a command and never starts
// an agent (main design 6.1): it opens an app or copies text, and the person
// presses Return. The text builders are plain functions, so the tests check
// them without opening anything. With Claude Desktop, the editor button of a
// repo and "Open in Claude" in the action bar of a repo, a Homebrew tool, a
// runtime, an extension, an image or a Docker entry (or the Docker group,
// through its main entry), open a link that fills the prompt of "Copy
// prompt" into Claude Desktop's Code tab (rulings R732, R750, R760 and
// R787); the person reads it and sends it, so that open also starts no
// agent.

/// PromptPlanPackage is what the prompt needs of one package of a plan.
public protocol PromptPlanPackage {
    var name: String { get }
    var from: String { get }
    /// The fixed version, or "" when the package has no fix or is malicious.
    var to: String { get }
    /// True for a malicious package. It has no fixed version either, but
    /// "no fix" would read as "limit its use", and the person must remove it.
    var malicious: Bool { get }
}

/// PromptPlanStep is what the prompt needs of one step of a plan.
public protocol PromptPlanStep {
    associatedtype Package: PromptPlanPackage
    var title: String { get }
    var commands: [String] { get }
    /// The notes of the step. For a pip pin, pipenv lock, a Yarn 1
    /// resolution, a uv or poetry constraint, a Dockerfile FROM line and the
    /// secrets to rotate, the note is the fix itself, so the prompt holds it.
    var notes: [String] { get }
    /// The optional checks of the step, to run after the change. They are
    /// never part of the fix, so the prompt writes them after the notes.
    var checks: [String] { get }
    /// The commands in the form that keeps the cooldown of the repo, and
    /// that cooldown in days (ruling R728). They are the other form of the
    /// commands, so the prompt never gives them as more "Run:" lines.
    var cooldownCommands: [String] { get }
    var cooldownDays: Int { get }
    /// The override snippet of a refresh step, or "".
    var override: String { get }
    var packages: [Package] { get }
}

/// PromptPlanFolder is what the prompt needs of the plan of one project
/// folder. The plan types of the scan output conform with empty
/// extensions, because their fields have these names (the JSON of the
/// engine's PlanFolder, PlanStep and PlanPackage).
public protocol PromptPlanFolder {
    associatedtype Step: PromptPlanStep
    /// The absolute path of the folder.
    var folder: String { get }
    /// The tool of the folder (npm, pnpm, yarn, uv and the others), which
    /// names the file that an override snippet goes in.
    var tool: String { get }
    var steps: [Step] { get }
    /// The absolute folders of linked Git worktrees that need the same steps,
    /// which the engine folds into this folder (ruling R611).
    var sameIn: [String] { get }
}

extension PromptPlanFolder {
    public var sameIn: [String] { [] }
}

/// FixPromptAction is what the generic prompt needs of one action of a
/// thing. fixPromptActions maps a Thing to it as the pane shows it,
/// so the prompt builder takes plain text and a test can call it with no
/// scan.
public struct FixPromptAction: Equatable, Sendable {
    public let title: String
    public let steps: [String]
    /// The text that each Copy button of the action gives, in the order of
    /// the view. A command with no Copy button is not in it.
    public let runs: [String]
    /// True when the view shows the commands before the steps, as for a
    /// Docker entry (ruling R562).
    public let runsFirst: Bool

    public init(title: String, steps: [String], runs: [String], runsFirst: Bool = false) {
        self.title = title
        self.steps = steps
        self.runs = runs
        self.runsFirst = runsFirst
    }
}

/// Copied builds the text that goes to the clipboard.
public enum Copied {
    /// holdsControl says whether `s` holds a control character (a Unicode
    /// scalar of category Cc: C0, DEL and C1). Single quotes make `$`,
    /// backticks and quotes plain text for the shell, but a terminal takes a
    /// pasted control character as a key: ESC [201~ ends bracketed paste
    /// early, Ctrl-U clears the line and a CR runs what follows. So a path
    /// that holds one is never put in text that the person pastes (ruling
    /// R291), as the engine gives no command for a package name that is not
    /// safe in a shell (internal/finding, safeInQuotes). The Settings tabs
    /// apply the same rule to their commands (ruling R247) through
    /// FoldersModel.hasControl, which calls this function.
    public static func holdsControl(_ s: String) -> Bool {
        s.unicodeScalars.contains(where: isControl)
    }

    /// isControl says whether one scalar is a control character (category
    /// Cc). holdsControl and visible both ask it, so the check that withholds
    /// a line and the one that marks a name never disagree.
    static func isControl(_ scalar: Unicode.Scalar) -> Bool {
        scalar.properties.generalCategory == .control
    }

    /// commandLine gives one line that works in any terminal, or nil when
    /// the folder holds a control character (holdsControl), because no
    /// quoting makes that line safe to paste. `command` is the command as
    /// the engine gives it, already quoted, and the engine gives no command
    /// for a name that is not safe in a shell. `&&` keeps the command from
    /// running in the wrong folder when the cd fails.
    public static func commandLine(folder: String, command: String) -> String? {
        guard !holdsControl(folder) else {
            return nil
        }
        return "cd \(shellQuote(folder)) && \(command)"
    }

    /// canCopyPrompt says whether the opening of the prompt can name the
    /// repo: the thing ID of a repo holds its path, and the name is the last
    /// part of it. The view asks this to show "Copy prompt" without making
    /// the prompt, and agentPrompt and fixPrompt ask it too, so the view and
    /// the prompts never disagree. fixPrompt gives the name of any thing.
    public static func canCopyPrompt(thingID: String, repoName: String) -> Bool {
        !holdsControl(thingID) && !holdsControl(repoName)
    }

    /// agentPrompt gives one prompt that works for every agent. An agent
    /// with the Flare tools reads the plan with flare_repo_plan; any other
    /// agent gets the plan as text: each folder, each step title, its
    /// commands as cd lines, its notes, its optional checks as cd lines, its
    /// packages and its override snippet, in the order of the plan. The
    /// opening names only the repo, because a plan can have many folders and
    /// the body names each one. The words of the first sentence are the spec's (section 4.0),
    /// and so is the sentence before the last. The last sentence asks the
    /// agent to show each command and to run it only when the person agrees
    /// (agreeLine, ruling R750), because the prompt can start a Claude Code
    /// session in the repo with one press.
    ///
    /// The prompt is pasted too, often into an agent in a terminal, so it
    /// holds no control character but its own line ends (ruling R291). It is
    /// nil when the opening cannot name the repo (canCopyPrompt). A folder
    /// whose path holds a control character is left out of the text plan,
    /// with a line that says so, because a cd line to another path would
    /// send the agent to the wrong folder; an agent with the Flare tools
    /// still reads it with flare_repo_plan. Any other text that holds one (a
    /// package name from a lock file, a note) shows U+FFFD in its place, and
    /// a line then tells the agent that the name is not the real one.
    public static func agentPrompt<F: PromptPlanFolder>(thingID: String, repoName: String, plan: [F]) -> String? {
        guard canCopyPrompt(thingID: thingID, repoName: repoName) else {
            return nil
        }
        var lines = [
            "Fix the vulnerable packages that Flare found in \(repoName). "
                + "If you have the Flare tools, read the plan with flare_repo_plan for the thing \(thingID). "
                + "If not, here is the plan:"
        ]
        var leftOut = 0
        var marked = false
        // shown is visible, and it notes that the prompt needs the U+FFFD
        // line.
        func shown(_ text: String) -> String {
            if needsMark(text) {
                marked = true
            }
            return visible(text)
        }
        for planFolder in plan where !planFolder.steps.isEmpty {
            guard !holdsControl(planFolder.folder) else {
                leftOut += 1
                continue
            }
            lines.append("")
            lines.append("In \(planFolder.folder):")
            for (index, step) in planFolder.steps.enumerated() {
                lines.append("\(index + 1). \(shown(step.title))")
                for command in step.commands {
                    // The folder has no control character, so the line is
                    // there.
                    if let line = commandLine(folder: planFolder.folder, command: command) {
                        lines.append("   Run: " + line)
                    }
                }
                // The form that keeps the cooldown follows the commands as
                // their other form (ruling R728).
                for command in step.cooldownCommands {
                    if let line = commandLine(folder: planFolder.folder, command: command) {
                        lines.append("   \(planCooldownWords(days: step.cooldownDays)), run instead: " + line)
                    }
                }
                for note in step.notes {
                    lines.append("   Note: " + shown(note))
                }
                // A check comes after the notes and never as a "Run:" line:
                // an agent runs the first command it reads, and the pip
                // check before the pin change would change the Python of
                // the Mac (ruling R176).
                for check in step.checks {
                    if let line = commandLine(folder: planFolder.folder, command: check) {
                        lines.append("   Optional check, after the change: " + line)
                    }
                }
                for package in step.packages {
                    lines.append("   Package: " + shown(packageWords(package)))
                }
                if !step.override.isEmpty {
                    let file = overrideFile(tool: planFolder.tool, snippet: step.override).map { " (\($0))" } ?? ""
                    lines.append("   Override\(file):")
                    // The snippet goes into the file as it is, so its own
                    // indent stays and the prompt only moves it in.
                    for snippetLine in step.override.split(separator: "\n", omittingEmptySubsequences: false) {
                        lines.append("      " + shown(String(snippetLine)))
                    }
                }
            }
            // A worktree of the same repo has no folder of its own in the
            // plan, so an agent that reads only this text learns of it here.
            var trees: [String] = []
            for tree in planFolder.sameIn {
                if holdsControl(tree) {
                    leftOut += 1
                } else {
                    trees.append(tree)
                }
            }
            if !trees.isEmpty {
                lines.append("Run the same steps in each of these folders:")
                for tree in trees {
                    lines.append("   \(tree)")
                }
            }
        }
        if leftOut > 0 {
            lines.append("")
            lines.append(
                leftOut == 1
                    ? "Flare left out one folder of this plan, because its path has a control character "
                        + "that is not safe to paste. flare_repo_plan gives the full plan."
                    : "Flare left out \(leftOut) folders of this plan, because their paths have a control character "
                        + "that is not safe to paste. flare_repo_plan gives the full plan.")
        }
        if marked {
            lines.append("")
            lines.append("U+FFFD marks a character that is not safe to paste; read the real name in the lock file.")
        }
        lines.append("")
        lines.append("Do the same-major updates first and the new majors last. Run the tests after each step. Do not commit.")
        lines.append(agreeLine)
        return lines.joined(separator: "\n")
    }

    /// fixPromptFlaws is how many flaw IDs the generic prompt names. A thing
    /// can have hundreds of flaws, and the agent reads them all with
    /// flare_update; ten tell it what the fix is about.
    static let fixPromptFlaws = 10

    /// fixPrompt gives the generic prompt of "Copy prompt" in the action bar,
    /// for every thing that has no repo fix plan (ruling
    /// R666), except an app, macOS and Safari (copiesFixPrompt, R736). An
    /// agent with the Flare tools reads the update with flare_update; any
    /// other agent gets the fix as the view shows it: each
    /// action with its title, its numbered steps and a "Run:" line for each
    /// command that has a Copy button, then at most ten flaw IDs. The flaw
    /// titles are never in it: they are text from third parties, and the
    /// agent would read them as orders.
    ///
    /// The same paste rules as agentPrompt apply (rulings R247 and R291). It
    /// is nil when the ID or the name holds a control character
    /// (canCopyPrompt), because the opening names both. A "Run:" line that
    /// holds one is left out, because an agent runs a "Run:" line as it is;
    /// the view gives no Copy for it either. Any other text (the place, a
    /// title, a step, a flaw ID) shows U+FFFD in place of a control
    /// character, and a line then says so. That line names flare_update and
    /// not the lock file of agentPrompt, because most things here have no
    /// lock file.
    public static func fixPrompt(
        thingID: String, name: String, location: String, actions: [FixPromptAction], flawIDs: [String],
        flawCount: Int
    ) -> String? {
        guard canCopyPrompt(thingID: thingID, repoName: name) else {
            return nil
        }
        var marked = false
        // shown is visible, and it notes that the prompt needs the U+FFFD
        // line.
        func shown(_ text: String) -> String {
            if needsMark(text) {
                marked = true
            }
            return visible(text)
        }
        let place = location.isEmpty ? "" : " (\(shown(location)))"
        var lines = [
            "Help me fix \(shown(name))\(place) on my Mac, which Flare found. "
                + "If you have the Flare tools, read it with flare_update for the update \(shown(thingID)). "
                + "If not, here is the fix:"
        ]
        for action in actions {
            var block: [String] = []
            if !action.title.isEmpty {
                block.append(shown(action.title))
            }
            let steps = action.steps.enumerated().map { "\($0.offset + 1). \(shown($0.element))" }
            let runs = action.runs.filter { !$0.isEmpty && !holdsControl($0) }.map { "Run: " + $0 }
            // The order is the order of the view: a Docker entry gives its
            // commands before its steps, because the pull must come before
            // the step that starts the container again (ruling R562).
            block += action.runsFirst ? runs + steps : steps + runs
            if !block.isEmpty {
                lines.append("")
                lines += block
            }
        }
        let ids = flawIDs.filter { !$0.isEmpty }.prefix(fixPromptFlaws).map(shown)
        if !ids.isEmpty {
            let rest = flawCount - ids.count
            lines.append("")
            lines.append("It fixes: " + ids.joined(separator: ", ") + (rest > 0 ? ", and \(rest) more" : ""))
        }
        if marked {
            lines.append("")
            lines.append("U+FFFD marks a character that is not safe to paste; flare_update gives the real text.")
        }
        lines.append("")
        lines.append(agreeLine)
        return lines.joined(separator: "\n")
    }

    /// agreeLine is the sentence of every prompt that asks the agent to show
    /// each command and to run it only when the person agrees: the last
    /// sentence of agentPrompt and fixPrompt, and a sentence in the middle of
    /// claudeCodePrompt and claudeCodeUpdatePrompt. A prompt can reach a
    /// Claude Code session with one press (rulings R750, R760 and R787), so
    /// each prompt says it, and one constant keeps the words the same.
    static let agreeLine = "Show me each command, and run it only when I agree."

    /// claudeCodePrompt gives the short prompt of the Claude link (ruling
    /// R732), which the link holds only when the full prompt of "Copy
    /// prompt" is too long for it (ClaudeLink.maxEncodedPrompt, ruling R750).
    /// It holds no plan, so it always fits: the Flare tools give the plan. It
    /// names the update by its thing ID, which the MCP layer takes as the
    /// update ID (ruling R502), and the folder, so an agent can find the repo
    /// again with flare_updates when a new scan changed the ID. Agent access
    /// can be off, or the Flare server not set up for Claude, so its last
    /// sentence names both causes when the tools are missing.
    ///
    /// It is nil when the ID or the folder holds a control character, or a
    /// line or paragraph separator, for the paste rules of agentPrompt
    /// (ruling R291): U+FFFD in place of the character would name another
    /// folder or another update. It is nil for a folder that is not an
    /// absolute path too, because the link opens the agent in that folder
    /// (ClaudeLink.takes). canNameInLink is that rule. `agentName` names the
    /// agent in the setup sentence when the Flare tools are missing.
    public static func claudeCodePrompt(thingID: String, folder: String, agentName: String = "Claude") -> String? {
        guard canNameInLink(thingID: thingID, folder: folder) else {
            return nil
        }
        return "Fix the known vulnerabilities in the dependencies of the repo in \(folder). "
            + "First call flare_update for the update \(thingID), then flare_repo_plan for it, and follow the plan. "
            + agreeLine + " "
            + "If flare_update says not_found, call flare_updates and find the repo by its folder. "
            + "If you do not have the Flare tools, tell me to turn on agent access and to set up the Flare server "
            + "for \(agentName) in Flare Settings, Agent access, and stop."
    }

    /// claudeCodeUpdatePrompt gives the short prompt of the Claude link for
    /// every kind that opens the agent folder: a Homebrew tool, a runtime
    /// (ruling R760), an extension, an image and a Docker entry (ruling
    /// R787). The link holds it only when the full prompt of "Copy prompt"
    /// is too long for it: a Homebrew update with many formulae can come
    /// near the limit. flare_update takes the ID of each of these kinds as
    /// any update, and gives a Docker entry's commands each with its folder,
    /// so the short prompt works for all of them. It has the shape of
    /// claudeCodePrompt, but names only the update ID (the thing ID, R502),
    /// and no name or other text of the feed, because the Flare tools give
    /// the fix. The link opens in the agent folder of Flare
    /// (claudeAgentFolder), which tells Claude nothing, so the prompt names
    /// no folder. A runtime update changes its ID (the major line is part of
    /// it), so a not_found asks Claude to find the same item again in
    /// flare_updates. It says "item" and not "tool", because an image, an
    /// extension or a Docker entry is not a tool (R787). flare_updates lists
    /// the Docker images as one update of kind docker, so a Docker entry is
    /// found again only through flare_update of that group, which lists its
    /// entries.
    ///
    /// It is nil when canNameInLink is false for the ID and `folder`, the
    /// agent folder that the link opens, so the prompt and the check of the
    /// action bar never disagree. `agentName` names the agent in the setup
    /// sentence when the Flare tools are missing.
    static func claudeCodeUpdatePrompt(thingID: String, folder: String, agentName: String = "Claude") -> String? {
        guard canNameInLink(thingID: thingID, folder: folder) else {
            return nil
        }
        return "Fix the update \(thingID) that Flare found on my Mac. "
            + "First call flare_update for this update, and follow its fix. "
            + agreeLine + " "
            + "If flare_update says not_found, call flare_updates and find the same item there. "
            + "If you do not have the Flare tools, tell me to turn on agent access and to set up the Flare server "
            + "for \(agentName) in Flare Settings, Agent access, and stop."
    }

    /// canNameInLink says whether claudeCodePrompt can name the update and
    /// the folder, without making the prompt: an ID that is not empty and
    /// needs no U+FFFD, and a folder that a link may open (ClaudeLink.takes).
    /// claudeCodePrompt and claudeCodeUpdatePrompt ask it, and so do
    /// takesClaudeLink and claudeLinkFolder on a draw, so the check and the
    /// prompt never disagree.
    static func canNameInLink(thingID: String, folder: String) -> Bool {
        !thingID.isEmpty && !needsMark(thingID) && ClaudeLink.takes(folder: folder)
    }

    /// visible puts U+FFFD in place of each control character of `s`, so a
    /// name from a lock file cannot act as a key in the terminal that the
    /// prompt is pasted into, and the agent still sees that a character was
    /// there. It does the same for the line and paragraph separators (U+2028
    /// and U+2029). A terminal does not take them as keys, but an agent can
    /// read them as a line end, so a step could hold a "Run:" line that
    /// Flare did not make. Only the prompts mark them: a command with one is
    /// still safe to paste, so the Copy rules (holdsControl) do not change.
    private static func visible(_ s: String) -> String {
        guard needsMark(s) else {
            return s
        }
        var out = String.UnicodeScalarView()
        for scalar in s.unicodeScalars {
            out.append(marks(scalar) ? "\u{FFFD}" : scalar)
        }
        return String(out)
    }

    /// needsMark says whether visible changes `s`, so a prompt adds its
    /// U+FFFD line exactly when it put one in. ClaudeLink.takes asks it too,
    /// so a link never opens a folder that the short prompt cannot name.
    static func needsMark(_ s: String) -> Bool {
        s.unicodeScalars.contains(where: marks)
    }

    private static func marks(_ scalar: Unicode.Scalar) -> Bool {
        if isControl(scalar) {
            return true
        }
        let category = scalar.properties.generalCategory
        return category == .lineSeparator || category == .paragraphSeparator
    }

    /// shellQuote puts `s` in single quotes for a POSIX shell; a single
    /// quote inside is written as `'\''`.
    public static func shellQuote(_ s: String) -> String {
        "'" + s.replacingOccurrences(of: "'", with: #"'\''"#) + "'"
    }

    // Align with planVersionWords (ruling R450): an empty `to` covers both a
    // proven no-fix and an unknown upgrade target (check_advisory), so the
    // package line makes no "(no fix)" claim and lets the step title speak.
    private static func packageWords<P: PromptPlanPackage>(_ package: P) -> String {
        if package.malicious {
            return "\(package.name) \(package.from) (malicious: remove it)"
        }
        return package.to.isEmpty
            ? "\(package.name) \(package.from)" : "\(package.name) \(package.from) \u{2192} \(package.to)"
    }

    /// overrideFile names the file that the override snippet of a tool goes
    /// in, as the engine writes the snippet (internal/things, overrideSnippet):
    /// package.json for npm and Yarn, pyproject.toml for uv, and for pnpm
    /// pnpm-workspace.yaml when the snippet is YAML (a workspace) and
    /// package.json when it is the `"pnpm"` object of a project with no
    /// workspace file. Any other tool gives nil, and the prompt then names
    /// no file. The plan view names the same file on the row of the snippet
    /// (overrideRowWords), so the view and the prompt never disagree.
    static func overrideFile(tool: String, snippet: String) -> String? {
        switch tool {
        case "npm", "yarn": "package.json"
        case "pnpm": snippet.hasPrefix("overrides:") ? "pnpm-workspace.yaml" : "package.json"
        case "uv": "pyproject.toml"
        default: nil
        }
    }

    /// overrideRowWords gives the words of the folded row of an override
    /// snippet in the plan view: "Override, for package.json" as mockup 4.1
    /// writes it, or "Override" when the tool names no file (R698).
    static func overrideRowWords(tool: String, snippet: String) -> String {
        overrideFile(tool: tool, snippet: snippet).map { "Override, for \($0)" } ?? "Override"
    }
}

/// Opener opens an app and fills the clipboard.
public enum Opener {
    /// open opens `path` (a folder or a file) with `app`. Naming the app
    /// keeps another app that claims the same folder from taking it. It
    /// gives false for an empty path.
    @MainActor
    public static func open(_ path: String, with app: EditorApp) -> Bool {
        guard !path.isEmpty else {
            return false
        }
        NSWorkspace.shared.open(
            [URL(fileURLWithPath: path)], withApplicationAt: app.url, configuration: NSWorkspace.OpenConfiguration())
        return true
    }

    /// copy puts `text` on the clipboard.
    @MainActor
    public static func copy(_ text: String) {
        let board = NSPasteboard.general
        board.clearContents()
        board.setString(text, forType: .string)
    }

    /// perform does what the editor button or "Open in Claude" decided
    /// (claudeCodeOpen). A link that macOS could not open opens the folder
    /// instead, as the button did before R732: the repo folder, or, for every
    /// other kind with a link, the agent folder (rulings R760 and R787). An
    /// older Claude Desktop that takes the link but does not know it gives no
    /// error, so nothing here can see that case (ruling R732); "Copy prompt"
    /// in the menu of "Open in Claude" is the way out (ruling R750).
    @MainActor
    static func perform(_ open: EditorOpen, with app: EditorApp, on places: some PlaceOpening) async {
        switch open {
        case .folder(let path):
            places.openFolder(path, with: app)
        case .claudeCode(let link, let fallback):
            do {
                try await places.openLink(link, with: app)
            } catch {
                places.openFolder(fallback, with: app)
            }
        }
    }

    /// performAgent runs what a press of "Open in <Agent>" in the action bar
    /// decided (`agentCardPress`). When macOS cannot open the link, it falls
    /// back to opening `fallbackFolder` when present, or else copies
    /// `copyFallback` through `copy` and returns true so the bar shows
    /// "Copied".
    @MainActor
    @discardableResult
    static func performAgent(
        _ press: AgentPress, with agent: AgentApp, on places: some PlaceOpening, copy: (String) -> Void
    ) async -> Bool {
        let app = agent.editorApp
        switch press {
        case .openLink(let link, let fallbackFolder, let copyFallback):
            do {
                try await places.openLink(link, with: app)
                return false
            } catch {
                if let fallbackFolder {
                    places.openFolder(fallbackFolder, with: app)
                    return false
                }
                if let copyFallback {
                    copy(copyFallback)
                    return true
                }
                return false
            }
        case .openFolder(let path):
            places.openFolder(path, with: app)
            return false
        case .copy(let text):
            copy(text)
            return true
        case .nothing:
            return false
        }
    }
}

/// EditorOpen is what the editor button of a repo, or "Open in Claude" in
/// the action bar, opens (rulings R732, R750, R760 and R787).
enum EditorOpen: Equatable {
    /// The folder, with the editor, as for every editor.
    case folder(String)
    /// The link that opens Claude Desktop's Code tab with a prompt filled
    /// in. `fallback` is the folder that opens when macOS cannot open the
    /// link, so the press still opens what it opened before.
    case claudeCode(URL, fallback: String)
}

/// claudeOpenWords is the tooltip of a press that opens the Claude link in a
/// repo: the main part of "Open in Claude" in the action bar of a repo, and
/// the editor button with Claude Desktop (ruling R750). The link holds the full prompt of "Copy
/// prompt" with the plan, or, for a plan too long for the link, the short
/// one that asks the Flare tools for the plan, so the words say only that
/// the prompt is about the fix plan, which is true for both.
let claudeOpenWords = "Open the repo in Claude Code with a prompt about the fix plan. "
    + "Claude sends nothing until you press Return."

/// claudeAgentFolderOpenWords is the tooltip of "Open in Claude" in every
/// action bar whose link opens the agent folder: a Homebrew tool, a runtime (ruling
/// R760), an extension, an image, a Docker entry and the Docker group (ruling
/// R787). It says that Claude Code opens in an empty Flare folder, because a
/// person who expects a project folder must not be surprised. It says "the
/// fix", which is true for the full prompt and for the short one.
let claudeAgentFolderOpenWords = "Open Claude Code in an empty Flare folder with a prompt about the fix. "
    + "Claude sends nothing until you press Return."

/// editorHelp is the tooltip of the editor button for `editor`. `fillsPrompt`
/// is takesClaudeLink of the repo, the check that claudeCodeOpen makes before
/// it makes a prompt, so the words follow the act without a prompt made on a
/// draw: a plan can hold hundreds of packages.
func editorHelp(editor: EditorApp, fillsPrompt: Bool) -> String {
    editor.id == SystemClaudeDesktop.bundleID && fillsPrompt ? claudeOpenWords : "Open the folder in \(editor.name)."
}

/// ClaudeLink makes the link that opens Claude Code in Claude Desktop with
/// a prompt filled in: `claude://code/new?q=<prompt>&folder=<path>` (Claude
/// Help Center, "Open Claude Desktop with a link"; ruling R732).
enum ClaudeLink {
    /// The characters that a value keeps as they are: the unreserved set of
    /// RFC 3986, in ASCII only. Every other character is percent-encoded.
    /// The query set of URLComponents leaves `+`, `/` and `?` raw, and a
    /// receiver can read a raw `+` as a space, so a folder "a+b" could name
    /// another folder.
    private static let kept = CharacterSet(
        charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")

    /// maxEncodedPrompt is the longest `q` that a link holds, counted after
    /// the percent-encoding, in ASCII characters (ruling R750). Claude
    /// Desktop cuts `q` at about 14,000 characters (Claude Help Center, "Open
    /// Claude Desktop with a link"), and the page does not say whether it
    /// counts the encoded or the decoded text. The encoded text is the
    /// longer one, so counting it is the safe reading, and the margin of
    /// 2,000 covers the "about". A cut prompt would lose the end of the plan
    /// and the line that asks Claude to show each command first, so a longer
    /// prompt gives no link, and claudeCodeOpen takes the short prompt.
    static let maxEncodedPrompt = 12_000

    /// code gives the link, or nil when a value cannot be encoded or the
    /// encoded prompt is longer than maxEncodedPrompt. The short prompt with
    /// a folder of at most 1,024 bytes (PATH_MAX) is far below it.
    static func code(prompt: String, folder: String) -> URL? {
        guard let q = prompt.addingPercentEncoding(withAllowedCharacters: kept),
            q.utf8.count <= maxEncodedPrompt,
            let path = folder.addingPercentEncoding(withAllowedCharacters: kept)
        else {
            return nil
        }
        var parts = URLComponents()
        parts.scheme = "claude"
        parts.host = "code"
        parts.path = "/new"
        parts.percentEncodedQuery = "q=\(q)&folder=\(path)"
        return parts.url
    }

    /// takes says whether a link may open Claude Code in `folder`: an
    /// absolute path, because Claude Code opens in it, with no control
    /// character and no line or paragraph separator (ruling R291), because
    /// the short prompt names the folder, and U+FFFD in its place would name
    /// another one.
    static func takes(folder: String) -> Bool {
        folder.hasPrefix("/") && !Copied.needsMark(folder)
    }
}

/// PlaceOpening opens a folder or a link with an app. Opener.perform takes
/// it, so a test checks the fallback of a link that does not open, and opens
/// nothing on the Mac.
@MainActor
protocol PlaceOpening {
    func openFolder(_ path: String, with app: EditorApp)
    /// openLink opens `link` with `app`, and throws when macOS says that it
    /// could not.
    func openLink(_ link: URL, with app: EditorApp) async throws
}

/// FolderMaking makes a folder. claudeCardPress takes it, so a test checks
/// the press of a folder that cannot be made, and touches no disk.
protocol FolderMaking {
    /// makeFolder makes `path` and its parents, and does nothing when it is
    /// already there. It throws when the file system refuses.
    func makeFolder(_ path: String) throws
}

/// DiskFolders makes folders with FileManager, for the running app.
struct DiskFolders: FolderMaking {
    func makeFolder(_ path: String) throws {
        try FileManager.default.createDirectory(atPath: path, withIntermediateDirectories: true)
    }
}

/// WorkspacePlaces opens with NSWorkspace, for the running app.
struct WorkspacePlaces: PlaceOpening {
    func openFolder(_ path: String, with app: EditorApp) {
        _ = Opener.open(path, with: app)
    }

    /// Naming the app sends the link to Claude Desktop (the editor that the
    /// person chose, or the one that the panel found), and not to another app
    /// that claims `claude:`.
    func openLink(_ link: URL, with app: EditorApp) async throws {
        let config = NSWorkspace.OpenConfiguration()
        try await withCheckedThrowingContinuation { (done: CheckedContinuation<Void, Error>) in
            NSWorkspace.shared.open([link], withApplicationAt: app.url, configuration: config) { _, error in
                if let error {
                    done.resume(throwing: error)
                } else {
                    done.resume()
                }
            }
        }
    }
}
