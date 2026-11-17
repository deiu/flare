import AppKit
import Foundation

// Opening an editor and building the text that the person pastes (repo fix
// plan design, section 4.0; the generic prompt of every other thing, ruling
// R666). The app never runs a command and never starts
// an agent (main design 6.1): it opens an app or copies text, and the person
// presses Return. The text builders are plain functions, so the tests check
// them without opening anything.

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

/// FixPromptAction is what the generic prompt needs of one action of the
/// detail view. The view maps a Thing to it (fixPromptActions), so the
/// prompt builder takes plain text and a test can call it with no scan.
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
    /// packages and its override snippet, in the order of the detail view. The opening names only the
    /// repo, because a plan can have many folders and the body names each
    /// one. The words of the first and last sentences are the spec's
    /// (section 4.0).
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
                        lines.append("   To keep the cooldown of \(step.cooldownDays) days, run instead: " + line)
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
        return lines.joined(separator: "\n")
    }

    /// fixPromptFlaws is how many flaw IDs the generic prompt names. A thing
    /// can have hundreds of flaws, and the agent reads them all with
    /// flare_update; ten tell it what the fix is about.
    static let fixPromptFlaws = 10

    /// fixPrompt gives the generic prompt of "Copy prompt" under the fix of
    /// the detail view, for every thing that has no repo fix plan (ruling
    /// R666). An agent with the Flare tools reads the update with
    /// flare_update; any other agent gets the fix as the view shows it: each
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
        lines.append("Show me each command, and run it only when I agree.")
        return lines.joined(separator: "\n")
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
    /// U+FFFD line exactly when it put one in.
    private static func needsMark(_ s: String) -> Bool {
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

    private static func packageWords<P: PromptPlanPackage>(_ package: P) -> String {
        if package.malicious {
            return "\(package.name) \(package.from) (malicious: remove it)"
        }
        return package.to.isEmpty
            ? "\(package.name) \(package.from) (no fix)" : "\(package.name) \(package.from) \u{2192} \(package.to)"
    }

    /// overrideFile names the file that the override snippet of a tool goes
    /// in, as the engine writes the snippet (internal/things, overrideSnippet):
    /// package.json for npm and Yarn, pyproject.toml for uv, and for pnpm
    /// pnpm-workspace.yaml when the snippet is YAML (a workspace) and
    /// package.json when it is the `"pnpm"` object of a project with no
    /// workspace file. Any other tool gives nil, and the prompt then names
    /// no file.
    private static func overrideFile(tool: String, snippet: String) -> String? {
        switch tool {
        case "npm", "yarn": "package.json"
        case "pnpm": snippet.hasPrefix("overrides:") ? "pnpm-workspace.yaml" : "package.json"
        case "uv": "pyproject.toml"
        default: nil
        }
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
}
