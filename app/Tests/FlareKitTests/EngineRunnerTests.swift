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

// A scan records notifications as sent only when the app may show them
// (R39, R180), and the gate gives that answer to each scan as `record`. The
// arguments are read from what the engine received, because they are the
// contract with the engine.
@Test(.timeLimit(.minutes(1)), arguments: [false, true])
func aScanRecordsOnlyWhenTheGateSaysYes(record: Bool) async throws {
    let folder = try scratchFolder()
    let argsFile = folder.appending(path: "args")
    let runner = try fakeRunner([
        "FAKE_ARGS_FILE": argsFile.path,
        "FAKE_OUTPUT": engineOutputFixture().path,
    ])
    #expect(await runner.scan(record: record).output != nil)
    let args = try String(contentsOf: argsFile, encoding: .utf8).split(separator: "\n").map(String.init)
    let want = ["scan", "--format", "json", "--background"] + (record ? ["--notify"] : [])
    #expect(args == want, "record: \(record)")
}

@Test(.timeLimit(.minutes(1)), arguments: ["sleep", "ignore-term"])
func aHungEngineIsStoppedAfterTheTimeout(mode: String) async throws {
    // A real child process must start and stop, so this test waits for real:
    // 200 ms of timeout and, when the engine ignores SIGTERM, 200 ms more
    // before SIGKILL. That is more than the 50 ms of unit-tests-do-not-sleep,
    // and the smallest wait that still lets the script write its pid first.
    let folder = try scratchFolder()
    let pidFile = folder.appending(path: "pid")
    let runner = try fakeRunner(
        ["FAKE_HANG": mode, "FAKE_PID_FILE": pidFile.path],
        timeout: .milliseconds(200), killGrace: .milliseconds(200))
    let start = ContinuousClock.now
    let result = await runner.scan(record: false)
    // The fake engine sleeps for 30 seconds; a runner that waits for it
    // instead of stopping it returns far later than this.
    #expect(ContinuousClock.now - start < .seconds(5), "\(mode)")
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
    ("a newer schema", #"{"schema": 4, "things": "changed shape"}"#, 4 as Int?),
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
    ("a newer schema", 0, #"{"schema": 4, "things": "changed shape"}"#, "failed"),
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
