import AppKit
import Foundation

// Opening an editor and building the text that the person pastes (repo fix
// plan design, section 4.0). The app never runs a command and never starts
// an agent (main design 6.1): it opens an app or copies text, and the person
// presses Return. The text builders are plain functions, so the tests check
// them without opening anything.

/// PromptPlanPackage is what the prompt needs of one package of a plan.
public protocol PromptPlanPackage {
    var name: String { get }
    var from: String { get }
    /// The fixed version, or "" when the package has no fix.
    var to: String { get }
}

/// PromptPlanStep is what the prompt needs of one step of a plan.
public protocol PromptPlanStep {
    associatedtype Package: PromptPlanPackage
    var title: String { get }
    var commands: [String] { get }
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
    var steps: [Step] { get }
}

/// Copied builds the text that goes to the clipboard.
public enum Copied {
    /// commandLine gives one line that works in any terminal. `command` is
    /// the command as the engine gives it, already quoted. `&&` keeps the
    /// command from running in the wrong folder when the cd fails.
    public static func commandLine(folder: String, command: String) -> String {
        "cd \(shellQuote(folder)) && \(command)"
    }

    /// agentPrompt gives one prompt that works for every agent. An agent
    /// with the Flare tools reads the plan with flare_repo_plan; any other
    /// agent gets the plan as text: each folder, each step title, its
    /// commands as cd lines and its packages. The words of the first and
    /// last sentences are the spec's (section 4.0).
    public static func agentPrompt<F: PromptPlanFolder>(thingID: String, repoName: String, plan: [F]) -> String {
        let place = plan.first.map { " (\($0.folder))" } ?? ""
        var lines = [
            "Fix the vulnerable packages that Flare found in \(repoName)\(place). "
                + "If you have the Flare tools, read the plan with flare_repo_plan for the thing \(thingID). "
                + "If not, here is the plan:"
        ]
        for planFolder in plan where !planFolder.steps.isEmpty {
            lines.append("")
            lines.append("In \(planFolder.folder):")
            for (index, step) in planFolder.steps.enumerated() {
                lines.append("\(index + 1). \(step.title)")
                for command in step.commands {
                    lines.append("   Run: " + commandLine(folder: planFolder.folder, command: command))
                }
                for package in step.packages {
                    lines.append("   Package: " + packageWords(package))
                }
            }
        }
        lines.append("")
        lines.append("Do the same-major updates first and the new majors last. Run the tests after each step. Do not commit.")
        return lines.joined(separator: "\n")
    }

    /// shellQuote puts `s` in single quotes for a POSIX shell; a single
    /// quote inside is written as `'\''`.
    public static func shellQuote(_ s: String) -> String {
        "'" + s.replacingOccurrences(of: "'", with: #"'\''"#) + "'"
    }

    private static func packageWords<P: PromptPlanPackage>(_ package: P) -> String {
        package.to.isEmpty ? "\(package.name) \(package.from) (no fix)" : "\(package.name) \(package.from) \u{2192} \(package.to)"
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
