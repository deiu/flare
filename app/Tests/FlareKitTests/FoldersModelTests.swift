import Foundation
import Synchronization
import Testing

@testable import FlareKit

// The Code Folders tab of Settings (app stages 3 and 4 plan, Task 16;
// rulings R191, R195 and R199). No test opens a real open panel: the panel
// sits behind FolderPicking, and the engine behind SettingsRunning, so these
// tests run no child process. The runner's own tests in
// EngineRunnerTests.swift check the arguments that reach the engine.

/// FakeSettingsRunner stands in for the engine's settings commands. It keeps
/// the folder list and the agent access as the engine database would: a
/// change that ends `done` stores what it was given. The agent tests in
/// AgentModelTests.swift use it too.
final class FakeSettingsRunner: SettingsRunning {
    private struct State {
        var stored: [String]
        var setResult: CommandResult = .done
        var readError: CommandError?
        var sets: [[String]] = []
        var reads = 0
        var readGate: Gate?
        var readErrorAfterChange: CommandError?
        var access = false
        var accessSince: Date?
        var agentResult: CommandResult = .done
        var agentCalls: [Bool] = []
        var setup: Result<AgentSetup, CommandError> = .success(exampleAgentSetup)
        var setupReads = 0
        var scanWorktrees = false
        var worktreesResult: CommandResult = .done
        var worktreesCalls: [Bool] = []
        var excluded: [String] = []
        var excludeResult: CommandResult = .done
        var excludeSets: [[String]] = []
    }

    private let state: Mutex<State>
    /// When set, each change waits for this gate, so a test can act while
    /// the engine runs.
    let gate: Gate?

    init(stored: [String], gate: Gate? = nil) {
        state = Mutex(State(stored: stored))
        self.gate = gate
    }

    /// The list that the engine holds now. A test sets it to stand in for a
    /// change made in a terminal.
    var stored: [String] {
        get { state.withLock { $0.stored } }
        set { state.withLock { $0.stored = newValue } }
    }

    /// How a change ends; a change ends `done` until a test sets another.
    var setResult: CommandResult {
        get { state.withLock { $0.setResult } }
        set { state.withLock { $0.setResult = newValue } }
    }

    /// When set, a settings read fails with this error.
    var readError: CommandError? {
        get { state.withLock { $0.readError } }
        set { state.withLock { $0.readError = newValue } }
    }

    /// When set, the next settings read takes the stored list at once and
    /// gives it only when this gate opens, so a test can end a read after
    /// a change.
    var readGate: Gate? {
        get { state.withLock { $0.readGate } }
        set { state.withLock { $0.readGate = newValue } }
    }

    /// When set, a change that ends `done` makes every later read fail
    /// with this error.
    var readErrorAfterChange: CommandError? {
        get { state.withLock { $0.readErrorAfterChange } }
        set { state.withLock { $0.readErrorAfterChange = newValue } }
    }

    /// The folder list of each change, in order.
    var sets: [[String]] { state.withLock { $0.sets } }

    /// The number of settings reads.
    var reads: Int { state.withLock { $0.reads } }

    /// The agent access that the engine holds now, and since when. A test
    /// sets them to stand in for a change made in a terminal.
    var access: Bool {
        get { state.withLock { $0.access } }
        set { state.withLock { $0.access = newValue } }
    }

    var accessSince: Date? {
        get { state.withLock { $0.accessSince } }
        set { state.withLock { $0.accessSince = newValue } }
    }

    /// How an agent access change ends; `done` until a test sets another.
    var agentResult: CommandResult {
        get { state.withLock { $0.agentResult } }
        set { state.withLock { $0.agentResult = newValue } }
    }

    /// Each agent access change, in order: true for enable, false for
    /// disable.
    var agentCalls: [Bool] { state.withLock { $0.agentCalls } }

    /// What `agent setup` gives.
    var setup: Result<AgentSetup, CommandError> {
        get { state.withLock { $0.setup } }
        set { state.withLock { $0.setup = newValue } }
    }

    /// The number of `agent setup` reads.
    var setupReads: Int { state.withLock { $0.setupReads } }

    /// Whether the engine scans linked Git worktrees now (R660). A test
    /// sets it to stand in for a change made in a terminal.
    var scanWorktrees: Bool {
        get { state.withLock { $0.scanWorktrees } }
        set { state.withLock { $0.scanWorktrees = newValue } }
    }

    /// How a worktree change ends; `done` until a test sets another.
    var worktreesResult: CommandResult {
        get { state.withLock { $0.worktreesResult } }
        set { state.withLock { $0.worktreesResult = newValue } }
    }

    /// Each worktree change, in order: true for on, false for off.
    var worktreesCalls: [Bool] { state.withLock { $0.worktreesCalls } }

    /// The excluded folders that the engine holds now (R843). A test sets
    /// them to stand in for a change made in a terminal.
    var excluded: [String] {
        get { state.withLock { $0.excluded } }
        set { state.withLock { $0.excluded = newValue } }
    }

    /// How a change of the excluded folders ends; `done` until a test sets
    /// another.
    var excludeResult: CommandResult {
        get { state.withLock { $0.excludeResult } }
        set { state.withLock { $0.excludeResult = newValue } }
    }

    /// The list of each change of the excluded folders, in order.
    var excludeSets: [[String]] { state.withLock { $0.excludeSets } }

    func settings() async -> Result<EngineSettings, CommandError> {
        let (result, gate) = state.withLock { s in
            s.reads += 1
            defer { s.readGate = nil }
            if let error = s.readError { return (Result<EngineSettings, CommandError>.failure(error), s.readGate) }
            return (
                .success(
                    EngineSettings(
                        agentAccess: s.access, agentAccessSince: s.accessSince, folders: s.stored,
                        scanWorktrees: s.scanWorktrees, excludedFolders: s.excluded)),
                s.readGate
            )
        }
        if let gate { await gate.wait() }
        return result
    }

    func setFolders(_ folders: [String]) async -> CommandResult {
        if let gate { await gate.wait() }
        return state.withLock { s in
            s.sets.append(folders)
            if s.setResult == .done {
                s.stored = folders
                if let error = s.readErrorAfterChange { s.readError = error }
            }
            return s.setResult
        }
    }

    /// agent stores the access as the engine does: enable sets the time to
    /// a fixed date, disable clears it. It waits for `gate` as a folder
    /// change does.
    func agent(_ on: Bool) async -> CommandResult {
        if let gate { await gate.wait() }
        return state.withLock { s in
            s.agentCalls.append(on)
            if s.agentResult == .done {
                s.access = on
                s.accessSince = on ? fakeEnableTime : nil
                if let error = s.readErrorAfterChange { s.readError = error }
            }
            return s.agentResult
        }
    }

    /// worktrees stores the setting as the engine does when the change ends
    /// `done`. It waits for `gate` as a folder change does.
    func worktrees(_ on: Bool) async -> CommandResult {
        if let gate { await gate.wait() }
        return state.withLock { s in
            s.worktreesCalls.append(on)
            if s.worktreesResult == .done {
                s.scanWorktrees = on
                if let error = s.readErrorAfterChange { s.readError = error }
            }
            return s.worktreesResult
        }
    }

    /// setExcluded stores the excluded folders as the engine does when the
    /// change ends `done`. It waits for `gate` as a folder change does.
    func setExcluded(_ folders: [String]) async -> CommandResult {
        if let gate { await gate.wait() }
        return state.withLock { s in
            s.excludeSets.append(folders)
            if s.excludeResult == .done {
                s.excluded = folders
                if let error = s.readErrorAfterChange { s.readError = error }
            }
            return s.excludeResult
        }
    }

    func agentSetup() async -> Result<AgentSetup, CommandError> {
        state.withLock { s in
            s.setupReads += 1
            return s.setup
        }
    }
}

/// The time that the fake engine stores when it turns agent access on.
let fakeEnableTime = Date(timeIntervalSince1970: 1_793_000_000)

/// FakeFolderPicker stands in for the open panel: it gives the folders that
/// the test chose, or none for a cancel.
@MainActor
final class FakeFolderPicker: FolderPicking {
    var choice: [URL]
    /// The number of times the panel opened.
    private(set) var calls = 0

    init(_ choice: [URL] = []) {
        self.choice = choice
    }

    func pickFolders() async -> [URL] {
        calls += 1
        return choice
    }
}

/// folderURL makes the URL of a folder as the open panel gives it: a
/// directory URL, which ends in a slash.
private func folderURL(_ path: String) -> URL {
    URL(filePath: path, directoryHint: .isDirectory)
}

/// The scans that a model started.
@MainActor
private final class ScanCount {
    var count = 0
}

@MainActor
@Test func theTabShowsTheStoredFolders() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/work"])
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    await model.load()
    #expect(model.folders == ["/Users/me/dev", "/Users/me/work"])
    #expect(model.problem == nil)
    #expect(runner.sets.isEmpty)
}

// The new list is the stored list and the chosen folders, in the order
// shown, and a change of the folders starts a scan (ruling R195).
@MainActor
@Test func addingAFolderSetsTheWholeListAndScans() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    let scans = ScanCount()
    let picker = FakeFolderPicker([folderURL("/Users/me/work"), folderURL("/Users/me/play")])
    let model = FoldersModel(runner: runner, picker: picker) { scans.count += 1 }
    await model.load()
    await model.add()
    #expect(runner.sets == [["/Users/me/dev", "/Users/me/work", "/Users/me/play"]])
    #expect(model.folders == ["/Users/me/dev", "/Users/me/work", "/Users/me/play"])
    #expect(scans.count == 1)
    #expect(model.problem == nil)
}

// The panel gives directory URLs, which end in a slash, and the engine
// stores the path without it; the same folder twice is one folder. When
// nothing is new, the engine is not called and no scan starts.
@MainActor
@Test(arguments: [
    ("one new", ["/Users/me/dev/", "/Users/me/new", "/Users/me/new/"], [["/Users/me/dev", "/Users/me/new"]], 1),
    ("none new", ["/Users/me/dev/"], [], 0),
] as [(String, [String], [[String]], Int)])
func aChosenFolderThatIsAlreadyThereIsNotAddedTwice(name: String, chosen: [String], wantSets: [[String]], wantScans: Int) async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(chosen.map(folderURL))) { scans.count += 1 }
    await model.load()
    await model.add()
    #expect(runner.sets == wantSets, "\(name)")
    #expect(scans.count == wantScans, "\(name)")
    #expect(model.folders == runner.stored, "\(name)")
}

// Removing needs no dialog (ruling R191). Removing the last folder sends no
// folder, which the engine stores as the empty list (ruling R233).
@MainActor
@Test(arguments: [
    (["/Users/me/dev", "/Users/me/work"], "/Users/me/dev", ["/Users/me/work"]),
    (["/Users/me/dev"], "/Users/me/dev", []),
])
func removingAFolderSetsTheRest(stored: [String], removed: String, rest: [String]) async {
    let runner = FakeSettingsRunner(stored: stored)
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker()) { scans.count += 1 }
    await model.load()
    await model.remove(removed)
    #expect(runner.sets == [rest])
    #expect(model.folders == rest)
    #expect(scans.count == 1)
}

// A scan holds the engine lock, so a change fails; the list stays as it is
// stored and no scan starts.
@MainActor
@Test func aLockedEngineChangesNothingAndSaysSo() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.setResult = .locked
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker([folderURL("/Users/me/work")])) {
        scans.count += 1
    }
    await model.load()
    await model.add()
    #expect(model.folders == ["/Users/me/dev"])
    #expect(model.problem == .locked)
    #expect(scans.count == 0)
}

// The engine refuses `--app` when it cannot confirm that the Flare app
// started it (rulings R189 and R235). The tab then gives the reason and the
// terminal command that makes the same change after a typed yes. The
// terminal form splits its one argument at commas and trims spaces, so a
// list that it cannot carry gets no command.
@MainActor
@Test(arguments: [
    ("a plain list", ["/Users/me/work"],
     "'/Applications/Flare.app/Contents/MacOS/flare-engine' folders set '/Users/me/dev,/Users/me/work'" as String?),
    ("a quote in a name", ["/Users/me/it's"],
     #"'/Applications/Flare.app/Contents/MacOS/flare-engine' folders set '/Users/me/dev,/Users/me/it'\''s'"#),
    ("a comma in a name", ["/Users/me/a,b"], nil),
    ("a control character in a name", ["/Users/me/x\u{1B}[201~\u{15}open -a Calculator\rend"], nil),
] as [(String, [String], String?)])
func aRefusedChangeSaysSo(name: String, chosen: [String], command: String?) async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.setResult = .refused("this build of Flare is not signed")
    let scans = ScanCount()
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker(chosen.map(folderURL)),
        // Relative to the MacOS folder, as Bundle.url(forAuxiliaryExecutable:)
        // gives it on macOS 15: its path(percentEncoded:) is only "flare-engine".
        engine: URL(filePath: "flare-engine", relativeTo: URL(filePath: "/Applications/Flare.app/Contents/MacOS/"))
    ) { scans.count += 1 }
    await model.load()
    await model.add()
    #expect(model.folders == ["/Users/me/dev"], "\(name)")
    #expect(model.problem == .refused(reason: "this build of Flare is not signed", command: command), "\(name)")
    #expect(scans.count == 0, "\(name)")
}

// A cancel of the open panel is no confirmation, so the engine is never
// called, not even to read.
@MainActor
@Test func cancellingThePanelChangesNothing() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker([])) { scans.count += 1 }
    await model.load()
    let readsBefore = runner.reads
    await model.add()
    #expect(runner.reads == readsBefore)
    #expect(runner.sets.isEmpty)
    #expect(scans.count == 0)
}

// A change starts from the list that the engine holds at that moment, read
// after the panel closes, and never from the list that the tab read earlier:
// a folder set in a terminal meanwhile stays, and a read that fails changes
// nothing, so the stored folders are never replaced by a partial list.
@MainActor
@Test func aChangeStartsFromTheListThatIsStoredNow() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker([folderURL("/Users/me/new")]), scanNow: {})
    await model.load()
    runner.stored = ["/Users/me/dev", "/Users/me/terminal"]
    await model.add()
    #expect(runner.sets == [["/Users/me/dev", "/Users/me/terminal", "/Users/me/new"]])
}

@MainActor
@Test func aFailedReadChangesNothing() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker([folderURL("/Users/me/new")]), scanNow: {})
    await model.load()
    runner.readError = .failed("flare-engine settings: open the database: it is newer than this engine")
    await model.add()
    await model.remove("/Users/me/dev")
    #expect(runner.sets.isEmpty)
    #expect(model.problem == .failed("flare-engine settings: open the database: it is newer than this engine"))
}

// One change at a time: a second click while the engine runs the first
// starts no second engine process, which would only meet the lock. The
// second click runs in a task of its own, so a model that lets it through
// fails the test at the gate and does not hang it.
@MainActor
@Test func aSecondChangeWhileOneRunsDoesNothing() async {
    let gate = Gate()
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/work"], gate: gate)
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    await model.load()
    let first = Task { await model.remove("/Users/me/dev") }
    await eventually("the first change runs") { model.busy }
    let second = Task { await model.remove("/Users/me/work") }
    await settle()
    gate.open()
    await first.value
    await second.value
    #expect(runner.sets == [["/Users/me/work"]])
    #expect(!model.busy)
}

// The tab reads the folders each time it shows. A read that started before
// a change and ends after it holds the old list, and must not put it back
// on screen over the list that the change stored.
@MainActor
@Test func aLoadThatEndsAfterAChangeDoesNotUndoIt() async {
    let gate = Gate()
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/work"])
    runner.readGate = gate
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    let load = Task { await model.load() }
    await eventually("the load reads") { runner.reads == 1 }
    await model.remove("/Users/me/dev")
    gate.open()
    await load.value
    #expect(model.folders == ["/Users/me/work"])
}

// The mirror of the test above: a load that starts while a change runs,
// and whose read holds the list from before the change, must not put that
// list back after the change has shown its own.
@MainActor
@Test func aLoadDuringAChangeDoesNotUndoIt() async {
    let setGate = Gate()
    let readGate = Gate()
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/work"], gate: setGate)
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    let change = Task { await model.remove("/Users/me/dev") }
    await eventually("the change reads") { runner.reads == 1 }
    await settle()
    runner.readGate = readGate
    let load = Task { await model.load() }
    await settle()
    // A load that read took the gate. A load that did not read leaves it,
    // and the change's own read after the change must not wait for it.
    runner.readGate = nil
    setGate.open()
    await change.value
    readGate.open()
    await load.value
    #expect(model.folders == ["/Users/me/work"])
}

// Switching tabs cancels the tab's read, and the runner then stops the
// engine with a failure; that is no problem for the person.
@MainActor
@Test func aCancelledLoadShowsNoProblem() async {
    let gate = Gate()
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.readGate = gate
    runner.readError = .failed("The settings read was stopped")
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    let load = Task { await model.load() }
    await eventually("the load reads") { runner.reads == 1 }
    load.cancel()
    gate.open()
    await load.value
    #expect(model.problem == nil)
}

// A change that the engine stored stays a success when the read after it
// fails: the tab shows the list that it sent and no problem, and the scan
// starts.
@MainActor
@Test func aFailedReadAfterAChangeKeepsTheChange() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/work"])
    runner.readErrorAfterChange = .failed("flare-engine settings: open the database: busy")
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker()) { scans.count += 1 }
    await model.load()
    await model.remove("/Users/me/dev")
    #expect(model.folders == ["/Users/me/work"])
    #expect(model.problem == nil)
    #expect(scans.count == 1)
}

// The switch "Scan Git worktrees" (R660). A change that the engine stores
// shows the stored state and starts a scan, as a folder change does
// (ruling R195), because it changes what the code scan reads. A change that
// fails keeps the state that the engine stores, says why and starts no
// scan. A refusal gives the terminal form of the change, where the person
// types yes. The model reads the engine first, so the rows whose engine
// stores "on" also show that a read shows the stored state.
@MainActor
@Test(arguments: [
    ("on", false, true, CommandResult.done, true, FoldersProblem?.none, 1),
    ("off", true, false, .done, false, nil, 1),
    ("locked", false, true, .locked, false, .locked, 0),
    ("locked while on", true, false, .locked, true, .locked, 0),
    ("refused", false, true, .refused("this build of Flare is not signed"), false,
     .refused(
        reason: "this build of Flare is not signed",
        command: "'/Applications/Flare.app/Contents/MacOS/flare-engine' worktrees on"), 0),
    ("failed", false, true, .failed("flare-engine worktrees: open the database: busy"), false,
     .failed("flare-engine worktrees: open the database: busy"), 0),
] as [(String, Bool, Bool, CommandResult, Bool, FoldersProblem?, Int)])
func aWorktreeChangeShowsWhatTheEngineStores(
    name: String, stored: Bool, wanted: Bool, result: CommandResult, shown: Bool, problem: FoldersProblem?,
    wantScans: Int
) async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.scanWorktrees = stored
    runner.worktreesResult = result
    let scans = ScanCount()
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker(),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine")
    ) { scans.count += 1 }
    await model.load()
    await model.setWorktrees(wanted)
    #expect(runner.worktreesCalls == [wanted], "\(name)")
    #expect(model.scanWorktrees == shown, "\(name)")
    #expect(model.problem == problem, "\(name)")
    if problem != nil {
        #expect(model.problemPlace == .worktrees, "\(name)")
    }
    #expect(scans.count == wantScans, "\(name)")
    #expect(runner.sets.isEmpty, "\(name)")
}

// The tab shows a problem next to the control that made it (R660): the
// switch sits under the scrolling list, so a problem of the switch at the
// end of a long list would be out of sight. A folder change that fails
// after a failed switch change, even with the same problem, shows in the
// list again, and a switch change after it moves it back.
@MainActor
@Test func aProblemShowsAtTheControlThatMadeIt() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/work"])
    runner.worktreesResult = .locked
    runner.setResult = .locked
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    await model.load()
    await model.setWorktrees(true)
    #expect(model.problem == .locked)
    #expect(model.problemPlace == .worktrees)
    await model.remove("/Users/me/dev")
    #expect(model.problem == .locked)
    #expect(model.problemPlace == .folders)
    await model.setWorktrees(true)
    #expect(model.problemPlace == .worktrees)
    // A change of the excluded folders that fails shows at their list.
    runner.excludeResult = .locked
    runner.excluded = ["/Users/me/dev/gen"]
    await model.removeExcluded("/Users/me/dev/gen")
    #expect(model.problem == .locked)
    #expect(model.problemPlace == .excluded)
    await model.remove("/Users/me/dev")
    #expect(model.problemPlace == .folders)
}

// The welcome window adds the rows that the person confirmed with
// "Continue" (spec 6.2): the same read, merge and change as the open panel,
// with no panel, and a scan after the change (ruling R195).
@MainActor
@Test func confirmedFoldersAreAddedToTheStoredListWithNoPanel() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    let picker = FakeFolderPicker([folderURL("/Users/me/panel")])
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: picker) { scans.count += 1 }
    #expect(await model.addConfirmed(["/Users/me/work", "/Users/me/dev"]) == .added)
    #expect(runner.sets == [["/Users/me/dev", "/Users/me/work"]])
    #expect(model.folders == ["/Users/me/dev", "/Users/me/work"])
    #expect(picker.calls == 0)
    #expect(scans.count == 1)
}

// The welcome waits for an idle engine and tries again only on `locked`
// (spec 7), so every lock, of the change or of the read before it, says
// `locked`, and every other end is a problem that the Folders tab shows.
// Nothing new, or nothing chosen, is `unchanged` with no change and no scan.
@MainActor
@Test(arguments: [
    ("a locked change", ["/Users/me/work"], CommandResult.locked, nil as CommandError?,
     FoldersAddResult.locked, [["/Users/me/dev", "/Users/me/work"]]),
    ("a locked read", ["/Users/me/work"], .done, .locked, .locked, []),
    ("a refused change", ["/Users/me/work"], .refused("this build of Flare is not signed"), nil,
     .problem(.refused(reason: "this build of Flare is not signed", command: nil)),
     [["/Users/me/dev", "/Users/me/work"]]),
    ("a failed read", ["/Users/me/work"], .done, .failed("no database"), .problem(.failed("no database")), []),
    ("a folder that is there", ["/Users/me/dev"], .done, nil, .unchanged, []),
    ("no folder", [], .done, nil, .unchanged, []),
] as [(String, [String], CommandResult, CommandError?, FoldersAddResult, [[String]])])
func aConfirmedAddSaysHowItEnded(
    name: String, paths: [String], setResult: CommandResult, readError: CommandError?,
    want: FoldersAddResult, wantSets: [[String]]
) async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.setResult = setResult
    runner.readError = readError
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker()) { scans.count += 1 }
    #expect(await model.addConfirmed(paths) == want, "\(name)")
    #expect(runner.sets == wantSets, "\(name)")
    #expect(scans.count == 0, "\(name)")
}

// While another action of the model runs, a confirmed add changes nothing.
// It says `locked` and never `unchanged`, because its folders are not
// stored and the welcome must try again.
@MainActor
@Test func aConfirmedAddWhileAnActionRunsSaysLocked() async {
    let gate = Gate()
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/work"], gate: gate)
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    let remove = Task { await model.remove("/Users/me/work") }
    await eventually("the remove runs") { model.busy }
    let added = Task { await model.addConfirmed(["/Users/me/new"]) }
    await settle()
    gate.open()
    await remove.value
    #expect(await added.value == .locked)
    #expect(runner.sets == [["/Users/me/dev"]])
}

// The app reads the folders at launch and after each scan, and the tab
// each time it shows. The reason of a change that the engine refused or
// that failed must stay until the person acts again, or it is gone before
// the person opens the tab (welcome design, section 7). A lock is over
// once a read works, so a read clears it. A problem stays at the control
// that made it: the code folders, the excluded folders or the switch.
@MainActor
@Test(arguments: [FoldersPlace.folders, .excluded, .worktrees])
func aLoadKeepsTheReasonOfARefusedChange(place: FoldersPlace) async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.setResult = .refused("this build of Flare is not signed")
    runner.worktreesResult = .refused("this build of Flare is not signed")
    runner.excludeResult = .refused("this build of Flare is not signed")
    let engine = "/Applications/Flare.app/Contents/MacOS/flare-engine"
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker([folderURL("/Users/me/dev/gen")]), engine: URL(filePath: engine),
        scanNow: {})
    let refusal: FoldersProblem
    switch place {
    case .worktrees:
        await model.setWorktrees(true)
        refusal = .refused(reason: "this build of Flare is not signed", command: "'\(engine)' worktrees on")
    case .excluded:
        await model.addExcluded()
        refusal = .refused(
            reason: "this build of Flare is not signed", command: "'\(engine)' folders exclude '/Users/me/dev/gen'")
    case .folders:
        #expect(
            await model.addConfirmed(["/Users/me/work"])
                == .problem(
                    .refused(
                        reason: "this build of Flare is not signed",
                        command: "'\(engine)' folders set '/Users/me/dev,/Users/me/work'")))
        refusal = .refused(
            reason: "this build of Flare is not signed", command: "'\(engine)' folders set '/Users/me/dev,/Users/me/work'")
    }
    await model.load()
    #expect(model.problem == refusal)
    #expect(model.problemPlace == place)
}

// A read that fails between two good reads does not take the place of
// the refusal, so the good read after it cannot clear the refusal.
@MainActor
@Test func aFailedLoadDoesNotReplaceTheReasonOfARefusedChange() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.setResult = .refused("this build of Flare is not signed")
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    _ = await model.addConfirmed(["/Users/me/work"])
    let refusal = model.problem
    #expect(refusal != nil)
    runner.readError = .failed("flare-engine settings: open the database: busy")
    await model.load()
    runner.readError = nil
    await model.load()
    #expect(model.problem == refusal)
}

@MainActor
@Test func aLoadKeepsTheLineOfAFailedChange() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.setResult = .failed("flare-engine folders: open the database: busy")
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    await model.remove("/Users/me/dev")
    await model.load()
    #expect(model.problem == .failed("flare-engine folders: open the database: busy"))
}

@MainActor
@Test func aLoadThatWorksClearsALockAndTheFailureOfAnEarlierLoad() async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.setResult = .locked
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), scanNow: {})
    await model.remove("/Users/me/dev")
    #expect(model.problem == .locked)
    await model.load()
    #expect(model.problem == nil)
    runner.readError = .failed("flare-engine settings: open the database: busy")
    await model.load()
    #expect(model.problem == .failed("flare-engine settings: open the database: busy"))
    runner.readError = nil
    await model.load()
    #expect(model.problem == nil)
}

// The excluded folders (R843): the plus adds the folders of the open panel
// to the stored list when each lies strictly inside a stored code folder and
// is no code folder and holds none,
// starting from a fresh read, then reads again and asks for a scan. Any
// other choice changes nothing and says why in one sentence. A cancel, or a
// folder that is excluded already, sends nothing and starts no scan.
@MainActor
@Test(arguments: [
    ("inside a code folder", ["/Users/me/dev/gen"], [["/Users/me/dev/old", "/Users/me/dev/gen"]],
     FoldersProblem?.none, 1),
    ("deep inside", ["/Users/me/work/a/b"], [["/Users/me/dev/old", "/Users/me/work/a/b"]], nil, 1),
    ("a code folder itself", ["/Users/me/dev"], [], .notInsideCodeFolder, 0),
    ("a code folder inside another one", ["/Users/me/dev/app"], [], .notInsideCodeFolder, 0),
    ("a folder that holds a code folder", ["/Users/me/dev/sub"], [], .notInsideCodeFolder, 0),
    ("a folder with the same start", ["/Users/me/dev2/gen"], [], .notInsideCodeFolder, 0),
    ("outside", ["/Users/me/Documents"], [], .notInsideCodeFolder, 0),
    ("one of two outside", ["/Users/me/dev/gen", "/tmp/x"], [], .notInsideCodeFolder, 0),
    ("excluded already", ["/Users/me/dev/old"], [], nil, 0),
    ("a cancel", [], [], nil, 0),
] as [(String, [String], [[String]], FoldersProblem?, Int)])
func anExcludedFolderMustBeInsideACodeFolder(
    name: String, chosen: [String], wantSets: [[String]], problem: FoldersProblem?, wantScans: Int
) async {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.excluded = ["/Users/me/dev/old"]
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(chosen.map(folderURL))) { scans.count += 1 }
    await model.load()
    // A terminal adds a code folder after the tab read: the check reads the
    // stored list again.
    runner.stored = ["/Users/me/dev", "/Users/me/work", "/Users/me/dev/app", "/Users/me/dev/sub/web"]
    await model.addExcluded()
    #expect(runner.excludeSets == wantSets, "\(name)")
    #expect(model.problem == problem, "\(name)")
    if problem != nil {
        #expect(model.problemPlace == .excluded, "\(name)")
    }
    #expect(model.excluded == (wantSets.last ?? ["/Users/me/dev/old"]), "\(name)")
    #expect(scans.count == wantScans, "\(name)")
    #expect(runner.sets.isEmpty, "\(name)")
}

// The inside check of an excluded folder resolves links on both sides, as
// the engine does: a code folder stored as a link accepts a folder that the
// open panel gives in its resolved form, and the other way round.
@MainActor
@Test func theExcludedFolderCheckResolvesLinks() throws {
    let base = URL(filePath: NSTemporaryDirectory()).appending(path: "flare-exclude-\(UUID().uuidString)")
    let real = base.appending(path: "real")
    try FileManager.default.createDirectory(at: real.appending(path: "gen"), withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: base) }
    let link = base.appending(path: "link")
    try FileManager.default.createSymbolicLink(at: link, withDestinationURL: real)
    #expect(FoldersModel.canExclude(real.appending(path: "gen").path, codeFolders: [link.path]))
    #expect(FoldersModel.canExclude(link.appending(path: "gen").path, codeFolders: [real.path]))
    #expect(!FoldersModel.canExclude(link.path, codeFolders: [real.path]))
}

// The minus takes the selected folder out of the list that the engine
// stores now, with no dialog, then asks for a scan. A refused change gives
// the terminal command with the whole list; a list that the terminal form
// cannot carry gets none, as for the code folders.
@MainActor
@Test func removingAnExcludedFolderStoresTheRest() async {
    let engine = "/Applications/Flare.app/Contents/MacOS/flare-engine"
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.excluded = ["/Users/me/dev/a", "/Users/me/dev/b"]
    let scans = ScanCount()
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(), engine: URL(filePath: engine)) {
        scans.count += 1
    }
    await model.load()
    // A terminal added one since the read; the remove keeps it.
    runner.excluded = ["/Users/me/dev/a", "/Users/me/dev/b", "/Users/me/dev/c"]
    await model.removeExcluded("/Users/me/dev/a")
    #expect(runner.excludeSets == [["/Users/me/dev/b", "/Users/me/dev/c"]])
    #expect(model.excluded == ["/Users/me/dev/b", "/Users/me/dev/c"])
    #expect(scans.count == 1)

    runner.excludeResult = .refused("this build of Flare is not signed")
    await model.removeExcluded("/Users/me/dev/b")
    #expect(
        model.problem
            == .refused(reason: "this build of Flare is not signed", command: "'\(engine)' folders exclude '/Users/me/dev/c'"))
    #expect(model.problemPlace == .excluded)
    #expect(model.excluded == ["/Users/me/dev/b", "/Users/me/dev/c"])
    #expect(scans.count == 1)

    runner.excluded = ["/Users/me/dev/b", "/Users/me/dev/a,c"]
    await model.removeExcluded("/Users/me/dev/b")
    #expect(model.problem == .refused(reason: "this build of Flare is not signed", command: nil))
}
