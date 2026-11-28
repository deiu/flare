import AppKit
import SwiftUI
import Testing

@testable import FlareKit

// The fix plan of a repo folds to its steps (R698): a step is one row until
// it opens, the first step of each folder is open, and opening a step closes
// the other steps of its folder. A fold must never hide a threat (review
// focus 2): the engine puts every malicious package in the remove step, which
// is always the first step of its folder (internal/things/plan.go,
// stepOrder), and the notes of that step and the note to rotate the secrets
// stay open.

private let rotate = "Rotate the secrets on this Mac, because install scripts can already have run."

/// stepJSON is one plan step as the engine writes it.
private func stepJSON(_ kind: String, notes: [String] = [], commands: [String] = [], cooldown: [String] = []) -> String {
    let notesJSON = try! String(decoding: JSONEncoder().encode(notes), as: UTF8.self)
    let commandsJSON = try! String(decoding: JSONEncoder().encode(commands), as: UTF8.self)
    let cooldownJSON = try! String(decoding: JSONEncoder().encode(cooldown), as: UTF8.self)
    return #"{"kind": "\#(kind)", "title": "A \#(kind) step", "commands": \#(commandsJSON), "notes": \#(notesJSON), "cooldown_commands": \#(cooldownJSON), "cooldown_days": 14}"#
}

/// folder decodes one plan folder with the given steps.
private func folder(_ steps: [String], at path: String = "/r/web") throws -> PlanFolder {
    let json = """
        {"folder": "\(path)", "relative": "", "tool": "npm", "lock_file": "package-lock.json",
         "closing": "Then run your tests, commit package-lock.json, and press Scan now.",
         "steps": [\(steps.joined(separator: ","))]}
        """
    return try JSONDecoder().decode(PlanFolder.self, from: Data(json.utf8))
}

private func step(_ kind: String, notes: [String] = [], commands: [String] = [], cooldown: [String] = []) throws
    -> PlanStep
{
    try JSONDecoder().decode(
        PlanStep.self, from: Data(stepJSON(kind, notes: notes, commands: commands, cooldown: cooldown).utf8))
}

/// openSteps lists the open steps of every folder as (folder, step) pairs.
private func openSteps(_ folds: PlanStepFolds, _ folders: [PlanFolder]) -> [[Int]] {
    folders.indices.map { f in folders[f].steps.indices.filter { folds.isOpen(folder: f, step: $0) } }
}

@Test(arguments: [
    "one folder of four steps", "24 folders", "opening step 3 closes step 1", "a second click closes the open step",
    "a folder with no steps", "an index past the end", "a remove step keeps its notes open",
    "a refresh step keeps the rotate note open and folds the others", "a step with no command keeps its notes open",
    "a step with two commands keeps its notes open", "a monorepo opens on its later folder with a remove step",
    "a step with cooldown commands keeps its notes open",
])
func thePlanOpensItsFirstStepAndAMaliciousNoteStaysOpen(name: String) throws {
    let four = try folder([stepJSON("remove"), stepJSON("update"), stepJSON("refresh"), stepJSON("major")])
    switch name {
    case "one folder of four steps":
        #expect(openSteps(PlanStepFolds(folders: [four]), [four]) == [[0]])
    case "24 folders":
        let folders = try (1...24).map { try folder([stepJSON("update"), stepJSON("refresh")], at: "/r/web/p\($0)") }
        #expect(openSteps(PlanStepFolds(folders: folders), folders) == Array(repeating: [0], count: 24))
    case "opening step 3 closes step 1":
        var folds = PlanStepFolds(folders: [four, four])
        folds.open(folder: 0, step: 2)
        // The other folder keeps its own open step.
        #expect(openSteps(folds, [four, four]) == [[2], [0]])
    case "a second click closes the open step":
        var folds = PlanStepFolds(folders: [four])
        folds.open(folder: 0, step: 0)
        #expect(openSteps(folds, [four]) == [[]])
        folds.open(folder: 0, step: 1)
        #expect(openSteps(folds, [four]) == [[1]])
    case "a folder with no steps":
        let empty = try folder([])
        #expect(openSteps(PlanStepFolds(folders: [empty, four]), [empty, four]) == [[], [0]])
    case "an index past the end":
        // A new scan can give a shorter plan than the view had in mind.
        let folds = PlanStepFolds(folders: [four])
        #expect(!folds.isOpen(folder: 3, step: 0))
        #expect(!folds.isOpen(folder: 0, step: 9))
    case "a remove step keeps its notes open":
        let notes = ["Remove the malicious packages from the project.", rotate, "For a package with no fix: remove it."]
        let split = planNoteSplit(try step("remove", notes: notes))
        #expect(split.open == notes)
        #expect(split.folded.isEmpty)
    case "a refresh step keeps the rotate note open and folds the others":
        let notes = ["ws and braces: Flare cannot tell whether package.json lists <name>.", rotate, "If the lock file keeps an old version."]
        let split = planNoteSplit(try step("refresh", notes: notes, commands: ["npm update 'ws'"]))
        #expect(split.open == [rotate])
        #expect(split.folded == [notes[0], notes[2]])
    case "a monorepo opens on its later folder with a remove step":
        // The engine puts the main tree first, so a malicious package of a
        // later folder would sit behind a folded row (controller ruling of
        // 2026-11-16 on R698). The plan opens on the first folder with a
        // remove step, its remove step is open, and the folded row of
        // another folder with one says so.
        let main = try folder([stepJSON("update"), stepJSON("refresh")], at: "/r/web")
        let plain = try folder([stepJSON("update")], at: "/r/web/docs")
        let bad = try folder([stepJSON("remove"), stepJSON("update")], at: "/r/web/api")
        let later = try folder([stepJSON("remove")], at: "/r/web/tools")
        let plan = [main, plain, bad, later]
        let folding = PlanFolding()
        #expect(folding.openIndex(plan) == 2)
        #expect(folding.folded(plan) == [0, 1, 3])
        #expect(openSteps(PlanStepFolds(folders: plan), plan)[2] == [0])
        #expect(planFoldedFolderWords(main) == "2 steps")
        #expect(planFoldedFolderWords(later) == "1 step · remove")
        // A plan with no remove step opens on its first folder.
        #expect(PlanFolding().openIndex([main, plain]) == 0)
        // A click still opens another folder.
        var clicked = PlanFolding()
        clicked.select(0)
        #expect(clicked.openIndex(plan) == 0)
    case "a step with cooldown commands keeps its notes open":
        // The step has two forms of its command (R728), and its note says
        // to run one form, not both, so the note must be in view.
        let notes = ["The cooldown commands of this step keep the cooldown of 14 days. Run one form, not both."]
        let split = planNoteSplit(
            try step("update", notes: notes, commands: ["npm install 'a@2'"], cooldown: ["npm install 'a@2' --before=2026-11-04"]))
        #expect(split.open == notes)
        #expect(split.folded.isEmpty)
    case "a step with two commands keeps its notes open":
        // The notes say how the commands go together (the tier split of a
        // pnpm major step), so a fold could leave the person running only
        // the first command.
        let notes = ["Run the first command first: it moves the packages with the most urgent flaws.", rotate]
        let split = planNoteSplit(try step("major", notes: notes, commands: ["pnpm update 'a@2'", "pnpm update 'b@3'"]))
        #expect(split.open == notes)
        #expect(split.folded.isEmpty)
    default:
        // The fix of a pip step is the pin change in its notes (R176), so a
        // fold there would leave the step with nothing to do in view.
        let notes = ["jinja2: Change the pin of <name> in requirements.txt to <name>==<version>.", "Optional check, after the change."]
        let split = planNoteSplit(try step("update", notes: notes))
        #expect(split.open == notes)
        #expect(split.folded.isEmpty)
    }
}

// A fold hides a note behind a click and never drops it: every note is in one
// part, once, and each part keeps the engine's order.
@Test(arguments: [
    ("refresh", ["a", rotate, "b", "c"], true),
    ("remove", ["a", rotate], false),
    ("major", ["a", "b"], true),
    ("update", [rotate], true),
    ("refresh", [], true),
] as [(String, [String], Bool)])
func noNoteIsLostByAFold(kind: String, notes: [String], hasCommand: Bool) throws {
    let split = planNoteSplit(try step(kind, notes: notes, commands: hasCommand ? ["npm update 'x'"] : []))
    #expect((split.open + split.folded).sorted() == notes.sorted(), "\(kind) \(notes)")
    #expect(split.open == notes.filter { split.open.contains($0) }, "\(kind) \(notes)")
    #expect(split.folded == notes.filter { split.folded.contains($0) }, "\(kind) \(notes)")
}

// "Check again" sits at the top of the detail view, so the closing line
// of a folder leaves out "and press Scan now" (R698), as the MCP layer
// replaces it (R657). A line of another form keeps its words.
@Test(arguments: [
    ("the engine's line", "Then run your tests, commit package.json and package-lock.json, and press Scan now.",
     "Then run your tests and commit package.json and package-lock.json."),
    ("a Go folder", "Then run your tests, commit go.mod and go.sum, and press Scan now.",
     "Then run your tests and commit go.mod and go.sum."),
    ("a line of another form", "Then rebuild and test the image, commit Dockerfile, and press Scan now.",
     "Then rebuild and test the image, commit Dockerfile, and press Scan now."),
    ("no line", "", ""),
])
func theClosingLineLeavesOutScanNow(name: String, closing: String, want: String) {
    #expect(planClosingWords(closing) == want, "\(name)")
}

// "Dependabot" moves into the menu of the editor button (R698), after the
// other editors. The menu shows when it holds anything, also with only the
// Dependabot link, so a repo with one editor keeps the way to Dependabot.
private let cursor = EditorApp(id: "com.todesktop.cursor", name: "Cursor", url: URL(fileURLWithPath: "/Applications/Cursor.app"))
private let zed = EditorApp(id: "dev.zed.Zed", name: "Zed", url: URL(fileURLWithPath: "/Applications/Zed.app"))
private let page = URL(string: "https://github.com/example/web/security/dependabot")!

@Test(arguments: ["other editors and Dependabot", "only Dependabot", "only other editors", "neither"])
func theEditorMenuHoldsDependabot(name: String) {
    let others: [EditorApp]
    let dependabot: URL?
    let want: [EditorMenuItem]
    switch name {
    case "other editors and Dependabot":
        (others, dependabot, want) = ([zed], page, [.editor(zed), .dependabot(page)])
    case "only Dependabot":
        (others, dependabot, want) = ([], page, [.dependabot(page)])
    case "only other editors":
        (others, dependabot, want) = ([zed], nil, [.editor(zed)])
    default:
        (others, dependabot, want) = ([], nil, [])
    }
    let actions = RepoActions(folder: "/r/web", editor: cursor, otherEditors: others, copiesPrompt: true, dependabot: dependabot)
    #expect(editorMenuItems(actions) == want, "\(name)")
}

// A package is one line (R698): its versions, then how it comes in, with
// "dev" in place of the pill "Only in development tools".
@Test(arguments: [
    ("a direct fix", #"{"name": "lodash", "from": "4.17.20", "to": "4.17.21"}"#, "4.17.20 → 4.17.21", nil),
    ("an indirect dev package", #"{"name": "micromatch", "from": "4.0.5", "to": "4.0.8", "via": "socket.io", "dev": true}"#,
     "4.0.5 → 4.0.8", "dev · via socket.io"),
    ("a direct dev package", #"{"name": "eslint", "from": "8.0.0", "to": "8.57.1", "dev": true}"#, "8.0.0 → 8.57.1", "dev"),
    ("no fix version", #"{"name": "old-parser", "from": "2.3.0", "to": "", "via": "legacy-kit"}"#, "2.3.0", "via legacy-kit"),
] as [(String, String, String, String?)])
func aPackageIsOneLine(name: String, json: String, versions: String, via: String?) throws {
    let package = try JSONDecoder().decode(PlanPackage.self, from: Data(json.utf8))
    let line = planPackageLine(package)
    #expect(line.versions == versions, "\(name)")
    #expect(line.via == via, "\(name)")
}

// A folded row says how much it holds (hide-only-on-evidence): a step counts
// its packages, and a step with none counts its commands or its notes.
@Test(arguments: [
    ("packages", 2, 1, 1, "2 packages"),
    ("one package", 1, 1, 0, "1 package"),
    ("no package, a command", 0, 1, 2, "1 command"),
    ("no package, no command", 0, 0, 3, "3 notes"),
    ("nothing", 0, 0, 0, ""),
] as [(String, Int, Int, Int, String)])
func aFoldedStepSaysHowMuchItHolds(name: String, packages: Int, commands: Int, notes: Int, want: String) throws {
    let pkgs = (0..<packages).map { #"{"name": "p\#($0)", "from": "1.0.0", "to": "1.0.1"}"# }
    let json = """
        {"kind": "update", "title": "Update", "commands": \(try String(decoding: JSONEncoder().encode((0..<commands).map { "c\($0)" }), as: UTF8.self)),
         "notes": \(try String(decoding: JSONEncoder().encode((0..<notes).map { "n\($0)" }), as: UTF8.self)),
         "packages": [\(pkgs.joined(separator: ","))]}
        """
    let step = try JSONDecoder().decode(PlanStep.self, from: Data(json.utf8))
    #expect(planStepCountWords(step) == want, "\(name)")
}

// A folder that opens shows its steps as they first show (R698), not with
// the folds of the folder that closed: the open folder has one place in the
// view, and without an identity of its own the second folder took the "Show
// all" of the first one's step 1 (review of R742). The test clicks the
// button as a person does, because the state is the view's own.
@MainActor
@Test func aFolderThatOpensDoesNotTakeTheFoldsOfTheFolderThatClosed() async throws {
    let packages = (1...5).map { #"{"name": "p\#($0)", "from": "1.0.0", "to": "1.0.1"}"# }
    func folderJSON(_ name: String) -> String {
        """
        {"folder": "/r/\(name)", "relative": "\(name)", "tool": "npm", "lock_file": "package-lock.json", "closing": "",
         "steps": [{"kind": "other", "title": "Change the packages", "commands": [], "notes": [],
                    "packages": [\(packages.joined(separator: ","))]}]}
        """
    }
    let json = """
        {"id": "repo|/r", "place": "code", "kind": "repo", "name": "r", "location": "/r", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "bump_dependency", "title": "Update r"},
         "flaws": 5, "critical": 1, "plan": [\(folderJSON("a")), \(folderJSON("b"))]}
        """
    let thing = try JSONDecoder().decode(Thing.self, from: Data(json.utf8))

    let model = FoldingModel()
    let window = FoldingWindow(thing: thing, model: model)
    defer { window.close() }
    let start = await window.height(until: { $0 > 0 })
    // The button "Show all 5 packages" is the last line of folder a: under
    // it are the bottom space of the open step (12 points), a rule, the row
    // of folder b (36 points) and the bottom space of the plan (12 points).
    // A window point counts from the bottom, so the middle of the button is
    // at about 75 points.
    window.click(at: NSPoint(x: 80, y: 75))
    let allShown = await window.height(until: { $0 != start })
    #expect(allShown != start, "the click did not show all the packages")
    #expect(model.folding == PlanFolding(), "the click opened folder b")

    model.folding.select(1)
    #expect(await window.height(until: { $0 == start }) == start, "folder b shows all its packages at once")
}

/// FoldingModel holds the open folder of the plan, so the test can open
/// another folder as a click on its row does.
@MainActor
private final class FoldingModel: ObservableObject {
    @Published var folding = PlanFolding()
}

private struct FoldingPlan: View {
    let thing: Thing
    @ObservedObject var model: FoldingModel

    var body: some View {
        PlanSection(thing: thing, folding: $model.folding)
            .frame(width: popoverWidth)
    }
}

/// FoldingWindow shows a plan in a window that takes clicks. A SwiftUI
/// button takes a click only in a window that is on the screen, so the
/// window is put far outside every display before it is ordered in, and the
/// person never sees it.
@MainActor
private final class FoldingWindow {
    private let hosting: NSHostingView<AnyView>
    private let window: NSWindow

    convenience init(thing: Thing, model: FoldingModel) {
        self.init(FoldingPlan(thing: thing, model: model), width: popoverWidth)
    }

    init(_ view: some View, width: CGFloat) {
        hosting = NSHostingView(rootView: AnyView(view))
        window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: width, height: 100), styleMask: [.borderless],
            backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        window.setFrameOrigin(NSPoint(x: -10_000, y: -10_000))
        window.orderFrontRegardless()
    }

    /// height gives the height that the plan settles on: it lays the plan
    /// out and sizes the window to it until `done` holds, within a bound,
    /// because the change reaches the layout after a number of turns that
    /// depends on the load of the test run.
    func height(until done: (CGFloat) -> Bool) async -> CGFloat {
        var height: CGFloat = 0
        for _ in 0..<200 {
            hosting.layoutSubtreeIfNeeded()
            window.setContentSize(hosting.fittingSize)
            await Task.yield()
            height = hosting.fittingSize.height
            if done(height) { break }
        }
        return height
    }

    /// click presses and releases the mouse at `point` of the window.
    func click(at point: NSPoint) {
        for type in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            guard
                let event = NSEvent.mouseEvent(
                    with: type, location: point, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                    windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)
            else { continue }
            window.sendEvent(event)
        }
    }

    func close() {
        window.orderOut(nil)
        window.close()
    }
}

// A monorepo with 24 lock folders opens only its most urgent folder, which
// heads the plan; every other folder is one folded row with its count of
// steps, in plan order, and a folded folder opens on click (repo fix plan
// design, section 3; mockup 4.1, controller ruling on Task 6). Only one
// folder is open at a time, so the plan of a big monorepo never shows two
// folders of steps.
@Test(arguments: [
    ("one folder", 1, nil, 0, []),
    ("two folders", 2, nil, 0, [1]),
    ("24 folders", 24, nil, 0, Array(1..<24)),
    ("a folded folder opens on click", 24, 5, 5, [0, 1, 2, 3, 4] + Array(6..<24)),
    ("an open folder that a new scan removed", 3, 7, 0, [1, 2]),
] as [(String, Int, Int?, Int, [Int])])
func aRepoWithManyFoldersOpensOnlyTheFirst(name: String, count: Int, click: Int?, open: Int, rows: [Int]) throws {
    let plan = try (0..<count).map { index in
        try JSONDecoder().decode(
            PlanFolder.self, from: Data(#"{"folder": "/r/web/p\#(index)", "steps": [{"kind": "update"}]}"#.utf8))
    }
    var folding = PlanFolding()
    if let click { folding.select(click) }
    #expect(folding.openIndex(plan) == open, "\(name)")
    #expect(folding.folded(plan) == rows, "\(name)")
}

// The pane of the two-part panel shows the first 6 folders of a plan and a
// row "Show N more folders" for the rest (M9, R802). The open folder comes
// first, as today (PlanFolding), and the others follow in plan order. The
// open folder and each folder with a remove step show also past the sixth,
// so a malicious package never waits behind the row (hide-only-on-evidence),
// and the row counts only the folders that it hides. Its press shows them
// all, and the row then reads "Show the first 6 folders" and folds them
// again, as the flaws do; a row that would hide nothing never shows.
@Test(arguments: [
    ("3 folders", 3, 0, [] as [Int], false, [0, 1, 2] as [Int], nil as String?),
    ("the open folder is first", 3, 2, [], false, [2, 0, 1], nil),
    ("6 folders", 6, 5, [], false, [5, 0, 1, 2, 3, 4], nil),
    ("7 folders", 7, 0, [], false, Array(0..<6), "Show 1 more folder"),
    ("24 folders", 24, 0, [], false, Array(0..<6), "Show 18 more folders"),
    ("24 folders, the open one past the sixth", 24, 10, [], false, [10] + Array(0..<6), "Show 17 more folders"),
    ("24 folders, a remove step past the sixth", 24, 4, [4, 11], false, [4, 0, 1, 2, 3, 5, 11], "Show 17 more folders"),
    ("7 folders, the open one is the seventh", 7, 6, [], false, [6] + Array(0..<6), nil),
    ("24 folders, an open index past the end", 24, 30, [], false, Array(0..<6), "Show 18 more folders"),
    ("24 folders after the press", 24, 10, [11], true, [10] + Array(0..<10) + Array(11..<24), "Show the first 6 folders"),
    ("7 folders after the press, none hidden", 7, 6, [], true, [6] + Array(0..<6), nil),
] as [(String, Int, Int, [Int], Bool, [Int], String?)])
func aLongPlanShowsSixFoldersAndTheOpenOne(
    name: String, count: Int, open: Int, remove: [Int], showAll: Bool, rows: [Int], words: String?
) throws {
    let plan = try (0..<count).map { index in
        try folder(remove.contains(index) ? [stepJSON("remove"), stepJSON("update")] : [stepJSON("update")], at: "/r/p\(index)")
    }
    let shown = shownPlanFolders(plan, open: open, showAll: showAll)
    #expect(shown.indices == rows, "\(name)")
    #expect(shown.words == words, "\(name)")
    #expect(shown.indices.count + shown.more == count, "\(name)")
}

// The heading "Fix plan" counts the folders of a plan with more than one
// (the prototype's "2 folders"); a plan of one folder names it in its box.
@Test(arguments: [
    ("one folder", 1, nil as String?),
    ("two folders", 2, "2 folders"),
])
func theHeadingOfAPlanCountsItsFolders(name: String, count: Int, want: String?) throws {
    let plan = try (0..<count).map { try folder([stepJSON("update")], at: "/r/p\($0)") }
    #expect(planHeadingCountWords(plan) == want, "\(name)")
}

// Only the remove step, the step of the malicious packages, has its number
// in the attack tone (the prototype's `.step-head .no.attack`).
@Test(arguments: [("remove", true), ("update", false), ("refresh", false), ("major", false), ("other", false)])
func onlyARemoveStepIsTheStepOfTheMaliciousPackages(kind: String, want: Bool) throws {
    #expect(planStepRemoves(try step(kind)) == want, "\(kind)")
}

// The same as aFolderThatOpensDoesNotTakeTheFoldsOfTheFolderThatClosed, on
// the plan of the two-part panel at the width of its pane (the old test goes
// with the old plan view in the delete task). The open folder heads the plan
// in one place of the view, so only its own identity keeps a folder that
// opens from taking the folds of the folder that closed.
@MainActor
@Test func aFolderOfThePaneThatOpensDoesNotTakeTheFoldsOfTheFolderThatClosed() async throws {
    let packages = (1...5).map { #"{"name": "example-package-\#($0)", "from": "1.0.0", "to": "1.0.1"}"# }
    func folderJSON(_ name: String) -> String {
        """
        {"folder": "/r/\(name)", "relative": "\(name)", "tool": "npm", "lock_file": "package-lock.json", "closing": "",
         "steps": [{"kind": "other", "title": "Change the packages", "commands": [], "notes": [],
                    "packages": [\(packages.joined(separator: ","))]}]}
        """
    }
    let json = """
        {"id": "repo|/r", "place": "code", "kind": "repo", "name": "r", "location": "/r", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "bump_dependency", "title": "Update r"},
         "flaws": 5, "critical": 1, "plan": [\(folderJSON("a")), \(folderJSON("b"))]}
        """
    let thing = try JSONDecoder().decode(Thing.self, from: Data(json.utf8))

    let model = FoldingModel()
    let window = FoldingWindow(PanePlanUnderTest(thing: thing, model: model), width: paneTestWidth)
    defer { window.close() }
    let start = await window.height(until: { $0 > 0 })
    // The button "Show all 5 packages" is the last line of the open step of
    // folder a. Under it are the bottom space of the step (12 points), the
    // bottom space of the box of folder a (12), the space between the
    // boxes (8) and the row of folder b (40). A window point counts from the
    // bottom, and the button is 28 points high, so its middle is at about
    // 12 + 12 + 8 + 40 + 14 = 86 points, 30 points in from the left of the
    // step content (12 + 30 = 42).
    window.click(at: NSPoint(x: 60, y: 86))
    let allShown = await window.height(until: { $0 != start })
    #expect(allShown != start, "the click did not show all the packages")
    #expect(model.folding == PlanFolding(), "the click opened folder b")

    model.folding.select(1)
    #expect(await window.height(until: { $0 == start }) == start, "folder b shows all its packages at once")
}

/// The width of the content of the pane: the pane of 780 - 304 points less
/// its padding of 24 on each side.
private let paneTestWidth = PanelTheme.panelWidth - PanelTheme.listWidth - 48

private struct PanePlanUnderTest: View {
    let thing: Thing
    @ObservedObject var model: FoldingModel

    var body: some View {
        PlanPane(thing: thing, folding: $model.folding, editor: nil, neverRuns: false)
            .frame(width: paneTestWidth)
    }
}
