import AppKit
import Foundation

// Opening a place and building the text that the person pastes there (repo
// fix plan design, section 4). The app never runs a command and never
// starts an agent (main design 6.1): it opens an editor or a terminal and
// copies text, and the person presses Return. The decisions (the line
// link, how a terminal takes a folder, the quoting, the prompt) are plain
// functions, so the tests check them without opening anything.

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

/// TerminalLaunch is how Opener brings up a terminal in a folder.
enum TerminalLaunch: Equatable {
    /// Open the folder with the terminal app.
    case openFolder
    /// Open this link with the terminal app.
    case openURL(URL)
    /// Bring the app to the front; the copied line goes to the folder.
    case activate
}

/// Opener opens places and builds the text for them.
public enum Opener {
    /// openFolder opens `folder` in the editor `app`. It gives false when
    /// the app is not a Mac app or is not on the Mac any more.
    @MainActor
    public static func openFolder(_ folder: String, in app: PlaceApp) -> Bool {
        guard let appURL = appURL(app) else {
            return false
        }
        open([URL(fileURLWithPath: folder, isDirectory: true)], with: appURL)
        return true
    }

    /// openFile opens the file at `path` in the editor `app`, at `line`
    /// when the editor has a line link, and at its top when it has none.
    @MainActor
    public static func openFile(_ path: String, line: Int, in app: PlaceApp) -> Bool {
        guard let appURL = appURL(app) else {
            return false
        }
        let target = lineLink(for: app, path: path, line: line) ?? URL(fileURLWithPath: path, isDirectory: false)
        open([target], with: appURL)
        return true
    }

    /// openTerminal copies `text`, then opens the terminal `app` in
    /// `folder`. The copy comes first, so the text is ready when the window
    /// shows. Empty text copies nothing, so the clipboard keeps what the
    /// person had there.
    @MainActor
    public static func openTerminal(_ folder: String, in app: PlaceApp, copying text: String) -> Bool {
        guard let appURL = appURL(app) else {
            return false
        }
        let plan = terminalLaunch(for: app, folder: folder, text: text)
        if !plan.copied.isEmpty {
            let board = NSPasteboard.general
            board.clearContents()
            board.setString(plan.copied, forType: .string)
        }
        switch plan.launch {
        case .openFolder:
            open([URL(fileURLWithPath: folder, isDirectory: true)], with: appURL)
        case .openURL(let link):
            open([link], with: appURL)
        case .activate:
            NSWorkspace.shared.openApplication(at: appURL, configuration: NSWorkspace.OpenConfiguration())
        }
        return true
    }

    /// agentLine gives the line that starts a terminal agent with `prompt`:
    /// its command and the prompt as one shell argument in single quotes,
    /// with a single quote inside written as '\'' (review focus 5). Inside
    /// single quotes the shell expands nothing, so `$`, backquotes and `!`
    /// in a path or a command reach the agent as they are. An editor agent
    /// has no line; it gets the prompt, for its agent panel.
    public static func agentLine(_ agent: PlaceApp, prompt: String) -> String {
        guard let command = agentCatalog.first(where: { $0.id == agent.id })?.command else {
            return prompt
        }
        return (command + [shellQuote(prompt)]).joined(separator: " ")
    }

    /// agentPrompt gives the prompt for an agent. An agent with Flare reads
    /// the plan itself with flare_repo_plan, so its prompt names the thing.
    /// An agent without Flare gets the plan as plain text between the same
    /// sentences: each folder, each step title, its commands and its
    /// packages. The words of the first and last sentences are the spec's
    /// (section 4.3).
    public static func agentPrompt<Folder: PromptPlanFolder>(
        thingID: String, folder: String, plan: [Folder], hasFlare: Bool
    ) -> String {
        let first = "Fix the vulnerable packages that Flare found in \(folder)."
        let last = "Do the same-major updates first and the new majors last. Run the tests after each step. Do not commit."
        if hasFlare {
            return "\(first) Read the plan with flare_repo_plan for the thing \(thingID). \(last)"
        }
        var lines = [first]
        for planFolder in plan where !planFolder.steps.isEmpty {
            lines.append("")
            lines.append("In \(planFolder.folder):")
            for (index, step) in planFolder.steps.enumerated() {
                lines.append("\(index + 1). \(step.title)")
                for command in step.commands {
                    lines.append("   Run: \(command)")
                }
                if !step.packages.isEmpty {
                    lines.append("   Packages: " + step.packages.map { packageWords($0) }.joined(separator: ", "))
                }
            }
        }
        lines.append("")
        lines.append(last)
        return lines.joined(separator: "\n")
    }

    // MARK: The decisions

    /// lineLink gives the link that opens `path` at `line` in the editor
    /// `app`, or nil when the editor has no checked link form, the line is
    /// unknown or the path is not absolute. The path is percent-encoded,
    /// because a space or a `#` would break the link; each of these editors
    /// decodes the path before it opens it.
    static func lineLink(for app: PlaceApp, path: String, line: Int) -> URL? {
        guard line > 0, path.hasPrefix("/"),
            let scheme = editorCatalog.first(where: { $0.id == app.id })?.lineScheme,
            let encoded = path.addingPercentEncoding(withAllowedCharacters: linkPathAllowed)
        else {
            return nil
        }
        // The path's own leading slash follows "file", as in the VS Code
        // form vscode://file/<path>:<line>.
        return URL(string: "\(scheme)://file\(encoded):\(line)")
    }

    /// terminalLaunch gives how the terminal `app` comes up in `folder` and
    /// the text to copy (see terminalCatalog for each terminal's source).
    static func terminalLaunch(for app: PlaceApp, folder: String, text: String) -> (launch: TerminalLaunch, copied: String) {
        let opens = terminalCatalog.first(where: { $0.id == app.id })?.opensFolder ?? .document
        switch opens {
        case .document:
            return (.openFolder, text)
        case .warpLink:
            let encoded = folder.addingPercentEncoding(withAllowedCharacters: queryValueAllowed) ?? ""
            guard let link = URL(string: "warp://action/new_window?path=\(encoded)") else {
                return (.activate, cdLine(folder, then: text))
            }
            return (.openURL(link), text)
        case .none:
            return (.activate, cdLine(folder, then: text))
        }
    }

    // MARK: Helpers

    /// cdLine prefixes `text` with a cd to `folder`, for a terminal that
    /// cannot open a folder; `&&` keeps the command from running in the
    /// wrong folder when the cd fails.
    private static func cdLine(_ folder: String, then text: String) -> String {
        let cd = "cd \(shellQuote(folder))"
        return text.isEmpty ? cd : "\(cd) && \(text)"
    }

    private static func shellQuote(_ text: String) -> String {
        "'" + text.replacingOccurrences(of: "'", with: #"'\''"#) + "'"
    }

    private static func packageWords<Package: PromptPlanPackage>(_ package: Package) -> String {
        package.to.isEmpty ? "\(package.name) \(package.from) (no fix)" : "\(package.name) \(package.from) to \(package.to)"
    }

    /// appURL gives the app of a place, or nil for a terminal agent, which
    /// is not an app, or an app that is gone.
    @MainActor
    private static func appURL(_ app: PlaceApp) -> URL? {
        guard !app.id.hasPrefix("cli:") else {
            return nil
        }
        return NSWorkspace.shared.urlForApplication(withBundleIdentifier: app.id)
    }

    /// open opens `urls` with the app at `appURL`. Naming the app keeps
    /// another app that claims the same link or folder (Warp Preview, a
    /// second editor) from taking it.
    @MainActor
    private static func open(_ urls: [URL], with appURL: URL) {
        NSWorkspace.shared.open(urls, withApplicationAt: appURL, configuration: NSWorkspace.OpenConfiguration())
    }
}

/// linkPathAllowed is the characters that stay as they are in the path of
/// a line link: the URL path characters, so `#`, `?`, `%` and a space are
/// encoded.
private let linkPathAllowed = CharacterSet.urlPathAllowed

/// queryValueAllowed is the characters that stay as they are in a link's
/// query value: the unreserved characters of RFC 3986 and nothing else, so
/// a `/`, `&`, `=`, `+` or quote in a folder cannot change the meaning of
/// the query.
private let queryValueAllowed = CharacterSet(
    charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")
