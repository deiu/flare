import Foundation

// The folds of the fix plan of a repo (redesign proposal 5.6, mockup 4.1,
// R698). A real plan folder is 1,800 points high in a pane that shows less
// than 580, so a step is one row until it opens, a package is one line, and
// the notes that the person needs only when a fix did not work fold under one
// row. The content does not change: every command, note and package is one
// click away, and "Copy prompt" copies the whole plan (owner). The rules are
// plain functions, so a table test checks them without drawing anything.

/// PlanStepFolds is which step of each plan folder is open. At most one step
/// of a folder is open; at first it is the first step, which is the remove
/// step when the folder has one (the engine orders the steps by kind,
/// internal/things/plan.go, stepOrder), so a step that holds a malicious
/// package is in view when the plan opens (review focus 2).
struct PlanStepFolds: Equatable {
    /// The open step of each folder, by folder index; a folder with no entry
    /// has no step open.
    private var openStep: [Int: Int] = [:]

    init(folders: [PlanFolder]) {
        for (index, folder) in folders.enumerated() where !folder.steps.isEmpty {
            openStep[index] = 0
        }
    }

    /// isOpen says whether the step shows its content. An index past the end
    /// of the plan, after a new scan, is closed.
    func isOpen(folder: Int, step: Int) -> Bool {
        openStep[folder] == step
    }

    /// open opens the step and closes the other steps of its folder, as in
    /// mockup 4.1. A click on the open step closes it, so the person can fold
    /// a folder down to its step rows.
    mutating func open(folder: Int, step: Int) {
        openStep[folder] = openStep[folder] == step ? nil : step
    }
}

/// planCooldownWords gives the words that name the other form of the
/// commands of a step, the form that keeps the cooldown of the repo for
/// `days` days (R728). The pane puts them over those commands, and the
/// copied prompt puts them before each of them, so both say the same.
func planCooldownWords(days: Int) -> String {
    "To keep the cooldown of \(days) \(days == 1 ? "day" : "days")"
}

/// planNoteSplit splits the notes of a step into the ones that stay open and
/// the ones that fold under one row (R698). A note about a malicious package
/// (every note of a remove step) and the note to rotate the secrets stay
/// open, because they matter before anything else. The notes of a step with
/// no command stay open too, because its fix is in its notes (a pip step
/// changes its pins, R176), and a fold would leave the step with nothing to
/// do in view (builder, an addition to R698). The notes of a step with two
/// or more commands stay open, because they say how the commands go
/// together (the tier split, the pnpm split, the pnpm ranges), so the
/// person does not run only the first (controller ruling on Task 6). The
/// notes of a step with one command fold: they add to that command (a
/// package the manifest may list, a lock file that keeps an old version, the
/// release notes to read first), and the command alone is the fix. A step
/// with cooldown commands (R728) keeps its notes open too: it has two forms
/// of its command, and its note says to run one form, not both. No note
/// is lost: each is in one part, once, and each part keeps the engine's
/// order.
func planNoteSplit(_ step: PlanStep) -> (open: [String], folded: [String]) {
    if planStepRemoves(step) || step.commands.count != 1 || !step.cooldownCommands.isEmpty {
        return (step.notes, [])
    }
    var open: [String] = []
    var folded: [String] = []
    for note in step.notes {
        if note == rotateSecretsNote {
            open.append(note)
        } else {
            folded.append(note)
        }
    }
    return (open, folded)
}

/// rotateSecretsNote is the engine's note to rotate the secrets after a
/// malicious package (finding.RotateNote in internal/finding/actions.go).
/// The engine gives it word for word, so the app knows it by its words.
let rotateSecretsNote = "Rotate the secrets on this Mac, because install scripts can already have run."

/// planClosingWords gives the closing line of a plan folder with no "and
/// press Scan now": the action bar of the pane has "Check again", so the line
/// says only to test and commit (R698), as the MCP layer changes the same
/// phrase for an agent (R657). Only the engine's form of the line changes
/// (internal/things/plan.go, closing); any other text keeps its words,
/// because a changed sentence of another form could lose its meaning.
func planClosingWords(_ closing: String) -> String {
    let start = "Then run your tests, commit "
    let end = ", and press Scan now."
    guard closing.hasPrefix(start), closing.hasSuffix(end), closing.count > start.count + end.count else {
        return closing
    }
    let files = closing.dropFirst(start.count).dropLast(end.count)
    return "Then run your tests and commit \(files)."
}

/// planPackageLine gives the words of the one line of a package (R698): its
/// versions, and how it comes in, with "dev" in place of the pill "Only in
/// development tools" and "via <parent>" in place of "comes in through
/// <parent>". `via` is nil when the package is direct and not dev.
func planPackageLine(_ p: PlanPackage) -> (versions: String, via: String?) {
    var how: [String] = []
    if p.dev { how.append("dev") }
    if !p.via.isEmpty { how.append("via \(p.via)") }
    return (planVersionWords(from: p.from, to: p.to, malicious: p.malicious), how.isEmpty ? nil : how.joined(separator: " · "))
}

/// planStepCountWords says how much a folded step holds, on its row, so a
/// fold never hides how much is behind it (hide-only-on-evidence): its
/// packages, else its commands, else its notes. The engine gives every step
/// packages today; the other two are for a step of a later kind (builder).
func planStepCountWords(_ step: PlanStep) -> String {
    if !step.packages.isEmpty { return countWords(step.packages.count, "package") }
    if !step.commands.isEmpty { return countWords(step.commands.count, "command") }
    if !step.notes.isEmpty { return countWords(step.notes.count, "note") }
    return ""
}

/// planFolderCountWords says how many steps a plan folder has, on its header
/// row, as mockup 4.1 counts them ("2 steps").
func planFolderCountWords(_ folder: PlanFolder) -> String {
    folder.steps.isEmpty ? "" : countWords(folder.steps.count, "step")
}

/// planStepRemoves says whether a step is a remove step, the step of the
/// malicious packages. It is the one test of the kind: `planNoteSplit`,
/// `planFolderHasRemove` and the pane, which draws the number of such a step
/// in the attack tone (the prototype's `.step-head .no.attack`), all call it.
func planStepRemoves(_ step: PlanStep) -> Bool {
    step.kind == "remove"
}

/// planFolderHasRemove says whether a folder of the plan has a remove step
/// (`planStepRemoves`).
func planFolderHasRemove(_ folder: PlanFolder) -> Bool {
    folder.steps.contains(where: planStepRemoves)
}

/// planFoldedFolderWords says what a folded folder row holds: its count of
/// steps, and "remove" when it has a remove step ("2 steps · remove"), so a
/// fold never hides a malicious package behind a quiet row
/// (hide-only-on-evidence; controller ruling of 2026-11-16 on R698). The
/// open folder's heading keeps "N steps" alone, because its remove step is
/// open under it.
func planFoldedFolderWords(_ folder: PlanFolder) -> String {
    let count = planFolderCountWords(folder)
    return planFolderHasRemove(folder) ? "\(count) · remove" : count
}

/// planFoldedNotesWords names the row of the folded notes of a step and
/// counts them (R698 gives "More notes"; the count is the builder's): "2 more
/// notes" after notes that stay open, else "2 notes".
func planFoldedNotesWords(folded: Int, open: Int) -> String {
    open > 0 ? "\(folded) more \(folded == 1 ? "note" : "notes")" : countWords(folded, "note")
}

private func countWords(_ count: Int, _ noun: String) -> String {
    "\(count) \(noun)\(count == 1 ? "" : "s")"
}

/// EditorMenuItem is one row of the menu of the editor button: another
/// editor, or the Dependabot page of the repo, which moved into this menu
/// from a button of its own (R698).
enum EditorMenuItem: Equatable {
    case editor(EditorApp)
    case dependabot(URL)

    /// The words of the Dependabot row (mockup 4.1).
    static let dependabotWords = "Open Dependabot on GitHub"
}

/// editorMenuItems gives the rows of the menu of the editor button: the other
/// editors, then the Dependabot page. An empty list means the button has no
/// arrow; a repo with one editor and a Dependabot page keeps the arrow, so
/// the page stays one click away.
func editorMenuItems(_ actions: RepoActions) -> [EditorMenuItem] {
    actions.otherEditors.map(EditorMenuItem.editor) + (actions.dependabot.map { [.dependabot($0)] } ?? [])
}

/// PlanFolding is which folder of a plan is open. Only one folder is open at
/// a time: at first the first folder that has a remove step, else the first
/// folder (planStartFolder), then the one the person clicks. The open folder
/// heads the plan, and every other folder is one folded row with its count
/// of steps (mockup 4.1, controller ruling on Task 6), so the plan of a
/// monorepo with 24 lock folders shows one folder of steps (design section
/// 3, review focus 1).
struct PlanFolding: Equatable {
    /// The index of the folder that the person opened; nil until they click
    /// one, so the plan opens where planStartFolder says. The view that
    /// keeps the folding cannot read the plan when it makes its state, so
    /// the start folder comes from the plan each time it is asked for.
    private(set) var chosen: Int?

    /// openIndex gives the folder that is open in `plan`. A chosen index
    /// past the end, after a new scan, gives the start folder, as the editor
    /// button does (openPlanFolder).
    func openIndex(_ plan: [PlanFolder]) -> Int {
        if let chosen, plan.indices.contains(chosen) {
            return chosen
        }
        return planStartFolder(plan)
    }

    /// folded gives the folders that show as folded rows, in plan order:
    /// every folder but the open one.
    func folded(_ plan: [PlanFolder]) -> [Int] {
        let shown = openIndex(plan)
        return plan.indices.filter { $0 != shown }
    }

    /// select opens the folder at `index` and closes the one that was open.
    mutating func select(_ index: Int) {
        chosen = index
    }
}

/// planStartFolder gives the folder that a plan opens on: the first folder
/// that has a remove step, else the first folder (controller ruling of
/// 2026-11-16 on R698). A remove step holds a malicious package, and the
/// engine puts the main tree first, so a malicious package of a later
/// folder of a monorepo would else sit behind a folded row
/// (hide-only-on-evidence). Its remove step is the first step of that
/// folder, which PlanStepFolds opens.
func planStartFolder(_ plan: [PlanFolder]) -> Int {
    plan.firstIndex(where: planFolderHasRemove) ?? 0
}

/// ShownPlanFolders is which folder rows the pane of the two-part panel
/// shows, in the order that it draws them, and the words of the row under
/// them (M9, R802).
struct ShownPlanFolders: Equatable {
    /// The indices of the folders that show, in draw order: the open folder
    /// first, then the others in plan order.
    let indices: [Int]
    /// The count of folders behind the row "Show N more folders"; 0 when no
    /// folder waits behind it.
    let more: Int
    /// The words of the row under the folders: "Show N more folders" while
    /// folders wait behind it, "Show the first 6 folders" after its press,
    /// or nil for no row. The number of "more" counts the folders that the
    /// row shows, so a press never shows another count of rows than it
    /// promised.
    let words: String?
}

/// The folder rows that the pane shows before "Show N more folders" (M9).
let planFoldersShown = 6

/// shownPlanFolders gives the folder rows of `plan` in the pane of the
/// two-part panel (M9, R802), and holds the whole decision, so the view
/// only draws the rows in this order. A real monorepo has 24 lock folders,
/// so the pane shows the first `limit` folders and a row "Show N more
/// folders" for the rest; its press (`showAll`, a state of the view) shows
/// them all, and the row then reads "Show the first 6 folders" and folds
/// them again, as the prototype has it and as the flaws do (Task 3). Two
/// kinds of folder always show, also past the limit: the open folder
/// (`open`, from PlanFolding), because its steps are what the pane is about,
/// and each folder with a remove step (`planFolderHasRemove`), because a
/// malicious package must never wait behind a quiet row
/// (hide-only-on-evidence; the controller ruling of 2026-11-16 on R698 gave
/// a folded folder with a remove step the words "· remove" for the same
/// reason). The open folder comes first, as today (`PlanFolding`), so its
/// remove step is in view when the pane shows, also when it is the twelfth
/// folder; the others keep the engine's order. An open index outside the
/// plan puts no folder first.
func shownPlanFolders(
    _ plan: [PlanFolder], open: Int, limit: Int = planFoldersShown, showAll: Bool
) -> ShownPlanFolders {
    let folded = plan.indices.filter { $0 < limit || $0 == open || planFolderHasRemove(plan[$0]) }
    let more = plan.count - folded.count
    let shown = showAll ? Array(plan.indices) : folded
    let order = (shown.contains(open) ? [open] : []) + shown.filter { $0 != open }
    let words: String? =
        more == 0 ? nil
        : showAll ? "Show the first \(limit) folders"
        : "Show \(more) more \(more == 1 ? "folder" : "folders")"
    return ShownPlanFolders(indices: order, more: showAll ? 0 : more, words: words)
}

/// planHeadingCountWords gives the count of folders at the right of the
/// heading "Fix plan" (the prototype's `h3 .right`), only when the plan has
/// more than one folder: a plan of one folder names its folder in its box,
/// so a count would say nothing.
func planHeadingCountWords(_ plan: [PlanFolder]) -> String? {
    plan.count > 1 ? countWords(plan.count, "folder") : nil
}

/// planFolderWords names a folder of the plan: the folder relative to the
/// repo, or the repo at its root, and its tool ("packages/api · npm").
func planFolderWords(_ folder: PlanFolder, repoName: String) -> String {
    let name = folder.relative.isEmpty ? repoName : folder.relative
    return folder.tool.isEmpty ? name : "\(name) · \(folder.tool)"
}

/// planStepVoiceOverLabel is what VoiceOver says for the row of a step: its
/// number, title, how much it holds and whether it is open (R698).
func planStepVoiceOverLabel(number: Int, step: PlanStep, isOpen: Bool) -> String {
    let count = planStepCountWords(step)
    return "Step \(number), \(step.title)\(count.isEmpty ? "" : ", \(count)"), \(isOpen ? "expanded" : "collapsed")"
}
