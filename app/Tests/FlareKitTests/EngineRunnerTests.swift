import Foundation
import Testing

@testable import FlareKit

// Every test here that runs a scan runs a real child process. Each has a
// time limit, so a runner that blocks fails the test instead of hanging the
// suite; the unit of the limit is whole minutes.

/// A runner of the fake engine, with the default scan arguments. The
/// environment tells the fake engine what to do (Fixtures/fake-engine.sh).
private func fakeRunner(
    _ environment: [String: String], timeout: Duration = .seconds(10), killGrace: Duration = .seconds(5)
) throws -> EngineRunner {
    try EngineRunner(executable: fakeEngine(), timeout: timeout, killGrace: killGrace, environment: environment)
}

@Test(.timeLimit(.minutes(1)), arguments: [0, 2])
func exitTwoIsAResult(code: Int) async throws {
    // The owner's Mac always gives exit code 2 with one error line about a
    // single input (R73). That is a result to show, not a failure.
    let runner = try fakeRunner([
        "FAKE_OUTPUT": engineOutputFixture().path,
        "FAKE_STDERR": "code: a lock file cannot be read\n",
        "FAKE_EXIT": "\(code)",
    ])
    let output = try #require(await runner.scan(record: false).output, "exit \(code)")
    #expect(!output.things.isEmpty)
}

@Test(.timeLimit(.minutes(1)), arguments: [
    ("one line", 1, "flare-engine: open the database: it is newer than this engine\n", "flare-engine: open the database: it is newer than this engine" as String?),
    ("blank lines after the last line", 4, "a first line\nthe last line\n\n  \n", "the last line"),
    ("no error line", 9, "", nil),
])
func exitOneIsAFailureWithTheLastErrorLine(name: String, code: Int, stderr: String, want: String?) async throws {
    let runner = try fakeRunner(["FAKE_STDERR": stderr, "FAKE_EXIT": "\(code)"])
    let message = try #require(await runner.scan(record: false).failure, "\(name)")
    if let want {
        // The engine's own error line is the contract here: it is what the
        // footer shows.
        #expect(message == want, "\(name)")
    } else {
        #expect(!message.isEmpty, "\(name)")
    }
}

// A scan records notifications as sent only when the gate says yes (R39,
// R180, R669): `record` true gives --notify. Every other scan keeps its
// state with --keep-state, so the progress works while notifications are off
// (R670). The gate states are in TellerTests. The arguments are read from
// what the engine received, because they are the contract with the engine.
@Test(.timeLimit(.minutes(1)), arguments: [(false, "--keep-state"), (true, "--notify")])
func aScanRecordsOnlyWhenTheGateSaysYes(record: Bool, flag: String) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner([
        "FAKE_ARGS_FILE": argsFile.path,
        "FAKE_OUTPUT": engineOutputFixture().path,
    ])
    #expect(await runner.scan(record: record).output != nil)
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == ["scan", "--format", "json", "--background", flag], "record: \(record)")
}

// A check scans one area and merges it into the saved scan (R672), and it
// runs at full speed with no `--background`, because the person waits for
// it (R673). It records by the same gate as every scan (R670). The
// arguments are read from what the engine received, because they are the
// contract with the engine.
@Test(.timeLimit(.minutes(1)), arguments: [(false, "--keep-state"), (true, "--notify")])
func aCheckPassesItsAreaAndMerge(record: Bool, flag: String) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner([
        "FAKE_ARGS_FILE": argsFile.path,
        "FAKE_OUTPUT": engineOutputFixture().path,
    ])
    #expect(await runner.scan(record: record, area: .docker).output != nil)
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == ["scan", "--format", "json", "--areas", "docker", "--merge", flag], "record: \(record)")
    #expect(!args.contains("--background"))
}

@Test(.timeLimit(.minutes(1)), arguments: ["sleep", "ignore-term"])
func aHungEngineIsStoppedAfterTheTimeout(mode: String) async throws {
    // A real child process must start and stop, so this test waits for real:
    // 2 seconds of timeout and, when the engine ignores SIGTERM, 300 ms more
    // before SIGKILL. That is more than the 50 ms of unit-tests-do-not-sleep:
    // under full parallel suite load, starting /bin/sh, setting the trap and
    // writing the pid file can take more than 200 ms, so a shorter timeout
    // killed the script before its pid file existed.
    let folder = try scratchFolder()
    let pidFile = folder.appending(path: "pid")
    let runner = try fakeRunner(
        ["FAKE_HANG": mode, "FAKE_PID_FILE": pidFile.path],
        timeout: .seconds(2), killGrace: .milliseconds(300))
    let start = ContinuousClock.now
    let result = await runner.scan(record: false)
    // The fake engine sleeps for 30 seconds; a runner that waits for it
    // instead of stopping it returns far later than this.
    #expect(ContinuousClock.now - start < .seconds(10), "\(mode)")
    #expect(result.failure != nil, "\(mode)")
    let pid = try #require(Int32(String(contentsOf: pidFile, encoding: .utf8)), "\(mode)")
    // kill with signal 0 only asks whether the process exists.
    #expect(kill(pid, 0) == -1 && errno == ESRCH, "\(mode): the engine still runs")
}

@Test(.timeLimit(.minutes(1))) func aCancelledScanStopsTheEngine() async throws {
    // The time limits of these tests end a blocked scan by a cancel, so a
    // cancel must stop the engine and end the scan.
    let folder = try scratchFolder()
    let pidFile = folder.appending(path: "pid")
    let runner = try fakeRunner(["FAKE_HANG": "sleep", "FAKE_PID_FILE": pidFile.path], timeout: .seconds(60))
    let scan = Task { await runner.scan(record: false) }
    // The cancel must come after the engine runs. Each wait is 20 ms, within
    // the 50 ms of unit-tests-do-not-sleep.
    var pidText: String?
    for _ in 0..<250 where pidText == nil {
        try await Task.sleep(for: .milliseconds(20))
        pidText = try? String(contentsOf: pidFile, encoding: .utf8)
    }
    let pid = try #require(pidText.flatMap { Int32($0) })
    let cancelled = ContinuousClock.now
    scan.cancel()
    #expect(await scan.value.failure != nil)
    // Without the stop, the scan would end only at its 60 second timeout.
    #expect(ContinuousClock.now - cancelled < .seconds(5))
    #expect(kill(pid, 0) == -1 && errno == ESRCH, "the engine still runs")
}

@Test(.timeLimit(.minutes(1))) func aLargeErrorOutputDoesNotBlockTheEngine() async throws {
    // The engine writes 1 MB to standard error before its JSON. A pipe holds
    // about 64 KB, so a runner that reads the pipes only after the exit
    // leaves the engine blocked on a full pipe, and the 10 second timeout
    // gives a failure. A runner that reads standard output to the end before
    // it starts on standard error blocks before its own timeout; the time
    // limit then cancels the scan, the cancel stops the engine, and the test
    // fails instead of hanging.
    let runner = try fakeRunner([
        "FAKE_STDERR_BYTES": "1000000",
        "FAKE_OUTPUT": engineOutputFixture().path,
        "FAKE_EXIT": "2",
    ])
    #expect(await runner.scan(record: false).output != nil)
}

@Test(.timeLimit(.minutes(1)), arguments: [
    ("a newer schema", #"{"schema": 5, "things": "changed shape"}"#, 5 as Int?),
    ("not JSON", "flare-engine: no such folder", nil),
])
func theOutputOfAResultIsReadOrRefused(name: String, stdout: String, wantSchema: Int?) async throws {
    let folder = try scratchFolder()
    let outputFile = folder.appending(path: "output")
    try Data(stdout.utf8).write(to: outputFile)
    let result = try await fakeRunner(["FAKE_OUTPUT": outputFile.path, "FAKE_EXIT": "0"]).scan(record: false)
    if let wantSchema {
        #expect(result.needsUpdateSchema == wantSchema, "\(name)")
    } else {
        #expect(result.failure != nil, "\(name)")
    }
}

// At launch the app runs `flare-engine last` to show the saved scan before
// its own scan ends. Exit code 6 says that no scan has finished, which lets
// the app say "for the first time"; any other end, also an output that this
// app cannot read, only means that the app does not know. The arguments are
// read from what the engine received, because they are the contract with
// the engine.
@Test(.timeLimit(.minutes(1)), arguments: [
    ("a saved scan", 0, "fixture", "output"),
    ("no scan has finished", 6, nil, "none"),
    ("a failure", 1, nil, "failed"),
    ("a newer schema", 0, #"{"schema": 5, "things": "changed shape"}"#, "failed"),
] as [(String, Int, String?, String)])
func theLastCommandGivesTheSavedScanOrSaysThereIsNone(name: String, code: Int, stdout: String?, want: String) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    var environment = ["FAKE_ARGS_FILE": argsFile.path, "FAKE_EXIT": "\(code)"]
    switch stdout {
    case "fixture"?:
        environment["FAKE_OUTPUT"] = try engineOutputFixture().path
    case let text?:
        let outputFile = folder.appending(path: "output")
        try Data(text.utf8).write(to: outputFile)
        environment["FAKE_OUTPUT"] = outputFile.path
    case nil:
        break
    }
    let result = try await fakeRunner(environment).last()
    switch want {
    case "output": #expect(result.output.map { !$0.things.isEmpty } == true, "\(name)")
    case "none": #expect(result.isNoSavedScan, "\(name)")
    default: #expect(result.isFailed, "\(name)")
    }
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == ["last", "--format", "json"], "\(name)")
}

@Test(.timeLimit(.minutes(1))) func aMissingEngineIsAFailure() async throws {
    // The bundle may lack the engine binary; the app must still show a
    // footer error and not crash.
    let folder = try scratchFolder()
    let runner = EngineRunner(executable: folder.appending(path: "flare-engine"))
    #expect(await runner.scan(record: false).failure != nil)
}

// The timeout message says the real limit, in words that stay true after
// "more than": a limit that is not a whole number of minutes or seconds is
// rounded down.
@Test(arguments: [
    (Duration.seconds(600), "10 minutes"),
    (.seconds(60), "1 minute"),
    (.seconds(90), "1 minute"),
    (.seconds(30), "30 seconds"),
    (.seconds(1), "1 second"),
    (.milliseconds(200), "200 milliseconds"),
])
func theTimeoutMessageSaysTheLimit(timeout: Duration, want: String) {
    #expect(durationWords(timeout) == want)
}

/// summaryFile writes a summary as the engine prints it, due and with one
/// new item, and gives its path.
private func summaryFile(in folder: URL) throws -> URL {
    let url = folder.appending(path: "summary.json")
    try Data(
        #"""
        {"due": true, "weekly": false, "open": 1,
         "new": [{"vuln_id": "GHSA-1", "title": "a title", "action": "an action", "finding_keys": ["k"]}],
         "banner": {"title": "Daily summary: 1 new problem", "body": "a title", "count": 1}}
        """#.utf8
    ).write(to: url)
    return url
}

// The app runs `summary --record` only when it may show the notification
// (R180); otherwise the run must leave the engine's record alone. The
// arguments are the contract with the engine.
@Test(.timeLimit(.minutes(1)), arguments: [false, true])
func theSummaryRecordsOnlyWhenAsked(record: Bool) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner([
        "FAKE_ARGS_FILE": argsFile.path,
        "FAKE_OUTPUT": summaryFile(in: folder).path,
    ])
    let summary = try #require(await runner.summary(record: record).summary, "record: \(record)")
    #expect(summary.due && summary.banner?.count == 1, "record: \(record)")
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    let want = ["summary", "--format", "json"] + (record ? ["--record"] : [])
    #expect(args == want, "record: \(record)")
}

// Exit code 3 means that another engine process holds the lock, which the
// app tries again later; every other end without a summary is a failure with
// the engine's last error line, as for a scan. A row with a `wantLine` checks
// that line exactly, because it is what the footer shows.
@Test(.timeLimit(.minutes(1)), arguments: [
    ("locked", 3, "", nil, "locked", nil),
    ("a failure", 1, "flare-engine summary: open the database: it is newer\n", nil, "failed",
     "flare-engine summary: open the database: it is newer"),
    ("not JSON", 0, "", "flare-engine: no such folder", "failed", nil),
] as [(String, Int, String, String?, String, String?)])
func aLockedSummaryIsLockedAndOtherEndsFail(
    name: String, code: Int, stderr: String, stdout: String?, want: String, wantLine: String?
) async throws {
    let folder = try scratchFolder()
    var environment = ["FAKE_EXIT": "\(code)", "FAKE_STDERR": stderr]
    if let stdout {
        let outputFile = folder.appending(path: "output")
        try Data(stdout.utf8).write(to: outputFile)
        environment["FAKE_OUTPUT"] = outputFile.path
    }
    let result = try await fakeRunner(environment).summary(record: true)
    switch want {
    case "locked": #expect(result.isLocked, "\(name)")
    default:
        let message = try #require(result.failure, "\(name)")
        if let wantLine {
            #expect(message == wantLine, "\(name)")
        } else {
            #expect(!message.isEmpty, "\(name)")
        }
    }
}

// Settings reads the settings with `flare-engine settings`
// (Task 12, ruling R192). The arguments are the contract with the engine.
@Test(.timeLimit(.minutes(1))) func theSettingsAreReadFromTheEngine() async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let outputFile = folder.appending(path: "settings.json")
    try Data(#"{"agent_access": false, "agent_access_since": null, "folders": ["/Users/me/dev"]}"#.utf8)
        .write(to: outputFile)
    let runner = try fakeRunner(["FAKE_ARGS_FILE": argsFile.path, "FAKE_OUTPUT": outputFile.path])
    let settings = try await runner.settings().get()
    #expect(settings.folders == ["/Users/me/dev"])
    // An engine before R843 gives no excluded folders, which read as none.
    #expect(settings.excludedFolders.isEmpty)
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == ["settings", "--format", "json"])
}

// The app sets the whole folder list with `folders set --app --`, one
// argument per folder (rulings R190 and R233), so a comma or a leading dash
// stays in the name, and no folder clears the list (plan Review Focus 8).
// The fake engine writes each argument on its own line, which these folder
// names never hold.
@Test(.timeLimit(.minutes(1)), arguments: [
    ["/Users/me/dev", "/Users/me/Documents/a,b", "-rf now"],
    [],
])
func aFolderWithACommaIsPassedWhole(folders: [String]) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner(["FAKE_ARGS_FILE": argsFile.path])
    #expect(await runner.setFolders(folders) == .done)
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == ["folders", "set", "--app", "--"] + folders)
}

// The excluded folders go the same way with `folders exclude --app --`
// (R843): one argument per folder, and no folder clears the list.
@Test(.timeLimit(.minutes(1)), arguments: [
    ["/Users/me/dev/gen", "/Users/me/dev/a,b", "-rf now"],
    [],
])
func anExcludedFolderIsPassedWhole(folders: [String]) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner(["FAKE_ARGS_FILE": argsFile.path])
    #expect(await runner.setExcluded(folders) == .done)
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == ["folders", "exclude", "--app", "--"] + folders)
}

// The switch "Scan Git worktrees" runs `worktrees on --app` or `worktrees
// off --app` (R660). The arguments are the contract with the engine; the
// exit codes are those of every settings change, tested below.
@Test(.timeLimit(.minutes(1)), arguments: [
    (true, ["worktrees", "on", "--app"]),
    (false, ["worktrees", "off", "--app"]),
])
func theWorktreeSwitchRunsItsCommand(on: Bool, want: [String]) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner(["FAKE_ARGS_FILE": argsFile.path])
    #expect(await runner.worktrees(on) == .done)
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == want)
}

// The exit codes of a settings change (Task 13): 3 is the engine lock, 5 is
// the refusal of `--app` with its reason after the engine's own words (ruling
// R235), and every other code is a failure with the engine's last line.
@Test(.timeLimit(.minutes(1)), arguments: [
    ("done", 0, "", CommandResult.done),
    ("locked", 3, "flare-engine folders set: engine: locked\n", .locked),
    ("not signed", 5,
     "flare-engine folders set: --app is for the Flare app; run the command without --app in a terminal (agent: --app works only when the Flare app starts the engine: this build of Flare is not signed)\n",
     .refused("this build of Flare is not signed")),
    ("a reason with a colon", 5,
     "flare-engine folders set: --app is for the Flare app; run the command without --app in a terminal (agent: --app works only when the Flare app starts the engine: cannot read the parent process: no such process)\n",
     .refused("cannot read the parent process: no such process")),
    ("a reason over two lines", 5,
     "flare-engine folders set: --app is for the Flare app; run the command without --app in a terminal (agent: --app works only when the Flare app starts the engine: the Flare app is not signed by team ABCDE12345: codesign: /Applications/Flare.app: invalid signature\nIn subcomponent: /Applications/Flare.app/Contents/MacOS/flare-engine)\n",
     .refused("the Flare app is not signed by team ABCDE12345: codesign: /Applications/Flare.app: invalid signature; In subcomponent: /Applications/Flare.app/Contents/MacOS/flare-engine")),
    ("a refusal in other words", 5, "flare-engine folders set: something new\n", .refused("flare-engine folders set: something new")),
    ("a usage error", 64, "flare-engine folders set: an empty folder name\n",
     .failed("flare-engine folders set: an empty folder name")),
] as [(String, Int, String, CommandResult)])
func aSettingsChangeEndsByItsExitCode(name: String, code: Int, stderr: String, want: CommandResult) async throws {
    let runner = try fakeRunner(["FAKE_EXIT": "\(code)", "FAKE_STDERR": stderr])
    #expect(await runner.setFolders(["/Users/me/dev"]) == want, "\(name)")
}

// A settings read that gives no settings is a failure with the engine's last
// line, so the tab can say why it shows no list; an output that is not the
// settings JSON is a failure too and never an empty list.
@Test(.timeLimit(.minutes(1)), arguments: [
    ("a newer database", 1, "flare-engine settings: open the database: it is newer than this engine\n", nil as String?,
     CommandError.failed("flare-engine settings: open the database: it is newer than this engine")),
    ("not JSON", 0, "", "flare-engine: no such folder", .failed("Flare could not read the settings")),
] as [(String, Int, String, String?, CommandError)])
func aSettingsReadWithoutSettingsFails(name: String, code: Int, stderr: String, stdout: String?, want: CommandError) async throws {
    let folder = try scratchFolder()
    var environment = ["FAKE_EXIT": "\(code)", "FAKE_STDERR": stderr]
    if let stdout {
        let outputFile = folder.appending(path: "output")
        try Data(stdout.utf8).write(to: outputFile)
        environment["FAKE_OUTPUT"] = outputFile.path
    }
    let result = try await fakeRunner(environment).settings()
    guard case .failure(let error) = result else {
        Issue.record("\(name): settings were read")
        return
    }
    #expect(error == want, "\(name)")
}

// The app turns agent access on only with `agent enable --app`, after its
// own dialog (rulings R189 and R191), and off with `agent disable`, which
// has no `--app` and asks no one (R41, ruling R234). The arguments are the
// contract with the engine.
@Test(.timeLimit(.minutes(1)), arguments: [
    (true, ["agent", "enable", "--app"]),
    (false, ["agent", "disable"]),
])
func agentAccessUsesTheAppPathOnlyToTurnItOn(on: Bool, want: [String]) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner(["FAKE_ARGS_FILE": argsFile.path])
    #expect(await runner.agent(on) == .done)
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == want)
}

// The setups are the engine's own texts: the app decodes the JSON of `agent
// setup --format json` and writes no configuration text of its own. An exit
// other than 0, or an output that is no setup, gives none.
@Test(.timeLimit(.minutes(1)), arguments: [
    ("the setups", 0, "fixture", nil as String?),
    ("a failure", 1, "", "flare-engine agent setup: cannot find this program's path"),
    ("text in place of JSON", 0, "Connect your agent to Flare with one of these.\n", "Flare could not read the setup"),
    ("an extra field", 0, "fixture+extra", nil as String?),
    ("a missing agent", 0, "{\"claude_code\":\"x\",\"cursor\":\"y\"}\n", "Flare could not read the setup"),
] as [(String, Int, String, String?)])
func theSetupIsWhatTheEnginePrints(name: String, code: Int, stdout: String, problem: String?) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let outputFile = folder.appending(path: "setup")
    if stdout.hasPrefix("fixture") {
        let fixture = try #require(
            Bundle.module.url(forResource: "agent-setup", withExtension: "json", subdirectory: "Fixtures"))
        var data = try Data(contentsOf: fixture)
        if stdout == "fixture+extra" {
            // A newer engine may add an agent; the app still reads the three.
            let text = String(decoding: data, as: UTF8.self).replacingOccurrences(
                of: "{", with: "{\"windsurf\":\"x\",", options: .anchored)
            data = Data(text.utf8)
        }
        try data.write(to: outputFile)
    } else {
        try Data(stdout.utf8).write(to: outputFile)
    }
    let runner = try fakeRunner([
        "FAKE_ARGS_FILE": argsFile.path, "FAKE_OUTPUT": outputFile.path, "FAKE_EXIT": "\(code)",
        "FAKE_STDERR": code == 0 ? "" : "flare-engine agent setup: cannot find this program's path\n",
    ])
    let fixture = try agentSetupFixture()
    let want: Result<AgentSetup, CommandError> = problem.map { .failure(.failed($0)) } ?? .success(fixture)
    #expect(await runner.agentSetup() == want, "\(name)")
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == ["agent", "setup", "--format", "json"], "\(name)")
}

// The app ignores a thing with `mark --app --thing <id> --reason <text>` and
// one `--seen <key>` for each key of the press, and shows it again with
// `--remove` (R538). The thing ID, the reason and each key are one argument,
// so a space or a leading dash stays in them.
@Test(.timeLimit(.minutes(1)))
func theMarkCommandsSendTheThingTheReasonAndTheSeenKeys() async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner(["FAKE_ARGS_FILE": argsFile.path])
    let thing = "app|/Applications/My App - Beta.app"
    let keys = ["app|com.example|CVE-2026-1", "-a key with spaces"]
    #expect(await runner.ignore(thing: thing, reason: "Ignored in the Flare app on 2026-11-10", seen: keys) == .done)
    var args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == [
        "mark", "--app", "--thing", thing, "--reason", "Ignored in the Flare app on 2026-11-10",
        "--seen", keys[0], "--seen", keys[1],
    ])
    #expect(await runner.showAgain(thing: thing) == .done)
    args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == ["mark", "--app", "--thing", thing, "--remove"])
}

// The exit codes of the mark commands read as for the other settings
// commands, and exit 7 of an ignore is a thing that changed since the
// person looked (R538). A remove never gives 7, so there it is a failure.
@Test(.timeLimit(.minutes(1)), arguments: [
    ("locked", 3, "flare-engine mark: engine: locked\n", CommandResult.locked, CommandResult.locked),
    ("not the app", 5, "flare-engine mark: something new\n", .refused("flare-engine mark: something new"), .refused("flare-engine mark: something new")),
    ("a changed thing", 7, "flare-engine mark: engine: the thing changed since it was seen\n", .changed,
     .failed("flare-engine mark: engine: the thing changed since it was seen")),
    ("a bad thing ID", 64, "flare-engine mark: no such thing\n", .failed("flare-engine mark: no such thing"), .failed("flare-engine mark: no such thing")),
] as [(String, Int, String, CommandResult, CommandResult)])
func theMarkCommandsEndByTheirExitCode(
    name: String, code: Int, stderr: String, ignore: CommandResult, showAgain: CommandResult
) async throws {
    let runner = try fakeRunner(["FAKE_EXIT": "\(code)", "FAKE_STDERR": stderr])
    #expect(await runner.ignore(thing: "app|x", reason: "r", seen: ["k"]) == ignore, "\(name) ignore")
    #expect(await runner.showAgain(thing: "app|x") == showAgain, "\(name) showAgain")
}

// The event commands (event scans, Task 5): the exit codes of the feed check
// are the contract with the engine (R584).
@Test(.timeLimit(.minutes(1)), arguments: [
    (0, "", FeedCheckResult.newer),
    (8, "", .notNewer),
    (4, "feed: the manifest has a bad signature\n", .failed("feed: the manifest has a bad signature")),
    (1, "warning\nfeed: no network\n", .failed("feed: no network")),
    (1, "", .failed("The feed check failed (exit 1)")),
])
func feedCheckReadsItsExitCodes(code: Int, stderr: String, want: FeedCheckResult) async throws {
    let runner = try fakeRunner(["FAKE_EXIT": "\(code)", "FAKE_STDERR": stderr])
    #expect(await runner.feedCheck() == want)
}

@Test(.timeLimit(.minutes(1)), arguments: [
    ("feed-check", ["feed-check"]),
    ("watchlist", ["watchlist", "--format", "json"]),
    ("docker-events", ["docker-events"]),
])
func theEventCommandsSendTheirArguments(command: String, want: [String]) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner(["FAKE_ARGS_FILE": argsFile.path, "FAKE_OUTPUT": "/dev/null"])
    switch command {
    case "feed-check": _ = await runner.feedCheck()
    case "watchlist": _ = await runner.watchList()
    default: _ = await runner.dockerEvents { _ in }
    }
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    #expect(args == want)
}

@Test(.timeLimit(.minutes(1))) func watchListDecodesTheEngineFixture() async throws {
    let fixture = try #require(
        Bundle.module.url(forResource: "watchlist", withExtension: "json", subdirectory: "Fixtures"))
    let runner = try fakeRunner(["FAKE_OUTPUT": fixture.path])
    let list = try await runner.watchList().get()
    #expect(list.appFolders == ["/tmp/flare-fixture/Applications", "/tmp/flare-fixture/opt/homebrew/Cellar"])
    #expect(list.codeFolders.count == 2)
    #expect(list.exclude.first == list.dataFolder)
    #expect(list.skipNames.contains("node_modules"))
    #expect(list.codeNames.contains("package-lock.json"))
    #expect(list.dataFolder == "/tmp/flare-fixture/home/.flare-engine")
}

@Test(.timeLimit(.minutes(1))) func aBadWatchListIsAFailure() async throws {
    let runner = try fakeRunner(["FAKE_STDERR": "x\n", "FAKE_EXIT": "1"])
    #expect(await runner.watchList() == .failure(.failed("x")))
}

@Test(.timeLimit(.minutes(1))) func dockerEventsGivesEachLineBeforeTheEngineExits() async throws {
    let folder = try scratchFolder()
    let outputFile = folder.appending(path: "events")
    try Data(
        """
        {"type":"ready"}
        not json
        {"type":"image","action":"pull"}
        {"type":"container","action":"destroy"}

        """.utf8
    ).write(to: outputFile)
    // The fake engine reads its input to the end after it prints, so it
    // runs until the cancel closes the input.
    let runner = try fakeRunner(["FAKE_OUTPUT": outputFile.path, "FAKE_UNTIL_EOF": "1"])
    let (lines, continuation) = AsyncStream.makeStream(of: DockerEventLine.self)
    let stream = Task { await runner.dockerEvents { continuation.yield($0) } }
    var got: [DockerEventLine] = []
    for await line in lines {
        got.append(line)
        if got.count == 3 { break }
    }
    // The three lines came while the process still ran: the stream task
    // has not ended, because the engine waits for the end of its input.
    stream.cancel()
    #expect(await stream.value == 0)
    #expect(
        got == [
            DockerEventLine(type: "ready"), DockerEventLine(type: "image", action: "pull"),
            DockerEventLine(type: "container", action: "destroy"),
        ])
}

@Test(.timeLimit(.minutes(1))) func dockerEventsOfAMissingEngineGiveNil() async {
    let runner = EngineRunner(executable: URL(filePath: "/nonexistent/flare-engine"))
    #expect(await runner.dockerEvents { _ in } == nil)
}

@Test(.timeLimit(.minutes(1))) func aStreamThatIsKilledGivesTheSignalCodeAndNotNine() async throws {
    // The fake engine ignores the end of input and SIGTERM, so the cancel
    // ends in SIGKILL; a bare signal number 9 would read as "Docker is off".
    let folder = try scratchFolder()
    let outputFile = folder.appending(path: "events")
    try Data("{\"type\":\"ready\"}\n".utf8).write(to: outputFile)
    let runner = try fakeRunner(
        [
            "FAKE_OUTPUT": outputFile.path, "FAKE_HANG": "ignore-term",
            "FAKE_PID_FILE": folder.appending(path: "pid").path,
        ], killGrace: .milliseconds(100))
    let (lines, continuation) = AsyncStream.makeStream(of: DockerEventLine.self)
    let stream = Task { await runner.dockerEvents { continuation.yield($0) } }
    for await _ in lines { break }
    stream.cancel()
    #expect(await stream.value == 137)
}
