import Foundation
import Synchronization

// The app runs `flare-engine scan` and `flare-engine summary` as child
// processes and reads their JSON (app stages design, section 3). This file
// turns one run into a result that the app can show: the exit codes, the
// timeout and the decode.

/// ScanResult is what one engine scan gives the app.
public enum ScanResult: Sendable {
    /// The engine exited with 0 or 2 and wrote an output of the known schema.
    /// Exit code 2 means that part of the scan had errors; the owner's Mac
    /// always gives it (R73), so it is a result and not a failure.
    case output(ScanOutput)
    /// The engine exited with 3: another engine process holds the lock.
    case locked
    /// The engine exited with 0 or 2, but its output has a schema that this
    /// app does not know: the app shows "Flare needs an update".
    case needsUpdate(schema: Int)
    /// The scan gave no result: exit code 1, 4 or another code, a timeout, a
    /// cancel, an engine that did not start, or an output the app cannot
    /// read. The
    /// message is for the footer; the app keeps the last good result.
    case failed(String)
}

/// LastResult is what `flare-engine last` gives the app at launch: the
/// output that the last scan saved, before the app's own scan ends.
public enum LastResult: Sendable {
    /// The engine exited with 0 and printed a saved output of the known
    /// schema.
    case output(ScanOutput)
    /// The engine exited with 6: no scan has finished on this Mac, so the
    /// app's first scan is really the first.
    case noSavedScan
    /// Any other end: another exit code, a timeout, an engine that did not
    /// start, or an output that this app cannot read. An unknown schema is a
    /// failure here and not "needs update": an engine update may have left
    /// an output that the old engine saved, and the scan that follows
    /// decides. The app then knows nothing, and shows nothing of it.
    case failed
}

/// SummaryResult is what one run of `flare-engine summary` gives the app.
public enum SummaryResult: Sendable {
    /// The engine exited with 0 and printed a summary that the app can read.
    /// It may be not due; the app then shows nothing.
    case summary(SummaryOutput)
    /// The engine exited with 3: another engine process holds the lock.
    case locked
    /// Any other end: another exit code, a timeout, an engine that did not
    /// start, or an output that the app cannot read. The message is the last
    /// error line of the engine, as for a scan.
    case failed(String)
}

/// ScanRunning runs one scan. The scheduler takes this protocol and not the
/// runner, so its tests can give results without a child process.
public protocol ScanRunning: Sendable {
    /// scan runs one scan and gives its result; it never throws, because
    /// every failure is a result that the footer shows. With `record` the
    /// scan records its notifications as sent (`--notify`), so the caller
    /// passes true only when the person can see them (ruling R180). Without
    /// it the scan keeps the things, the done things and the progress, but
    /// records and shows no notification (`--keep-state`, R670). With an
    /// `area` the scan is a check of that one area, merged into the saved
    /// scan (R672, R673); nil scans the whole Mac.
    func scan(record: Bool, area: ScanArea?) async -> ScanResult
}

extension ScanRunning {
    /// scan runs a scan of the whole Mac, the scan of every caller but a
    /// check.
    public func scan(record: Bool) async -> ScanResult {
        await scan(record: record, area: nil)
    }
}

/// SummaryRunning runs the daily summary. The summary loop takes this
/// protocol and not the runner, so its tests need no child process.
public protocol SummaryRunning: Sendable {
    /// summary runs `flare-engine summary` once and gives its result. With
    /// `record` a due summary is recorded as shown, so the caller passes true
    /// only when the person can see it (ruling R180). It never throws, for
    /// the reason that scan never throws.
    func summary(record: Bool) async -> SummaryResult
}

/// EngineRunner runs `flare-engine scan` and `flare-engine summary` as child
/// processes and reads their results.
public struct EngineRunner: ScanRunning, SummaryRunning {
    /// The scan: JSON on standard output, and `--background` so the engine
    /// uses 2 workers and the Mac stays fast. It has no `--notify`: a scan
    /// records notifications as sent only when its caller asks for each scan
    /// (R39, R69, R180), so the flag is added per scan and never here.
    @usableFromInline static let defaultArguments = ["scan", "--format", "json", "--background"]

    /// The check of one area (R672, R673): the engine scans only that area
    /// and merges it into the saved scan, so the other areas keep what the
    /// last full scan saw. It has no `--background`, because the person waits
    /// in the pane for its result. The area follows these arguments.
    static let checkArguments = ["scan", "--format", "json", "--areas"]

    /// The flag that makes the engine merge a one-area scan into the saved
    /// output in place of replacing it (R671).
    static let mergeArgument = "--merge"

    /// The flag that makes a scan record its notifications as sent.
    static let recordScanArgument = "--notify"

    /// The flag of every other scan of the app: the scan saves its state, so
    /// the progress and "done" work while notifications are off, and it
    /// records no notification, so the due alerts come at the first scan
    /// that records (R670). The app never runs a scan with neither flag,
    /// which would save no things and no done things.
    static let keepStateScanArgument = "--keep-state"

    /// The arguments of the daily summary. `--record` is added only when the
    /// caller asks, for the reason of `--notify`.
    static let summaryArguments = ["summary", "--format", "json"]

    /// The flag that makes a due summary count as shown.
    static let recordSummaryArgument = "--record"

    /// The summary reads the saved scan and a few rows, and answers in about
    /// a second. A minute covers a slow disk; a longer wait would only hold
    /// up the summary loop behind an engine that hangs.
    static let summaryTimeout: Duration = .seconds(60)

    /// The arguments of `last`, which only reads the saved output.
    static let lastArguments = ["last", "--format", "json"]

    /// `last` reads one row and answers in well under a second. 30 seconds
    /// covers a slow disk and a database busy with a scan, and stops an
    /// engine that hangs before it holds up the first scan for long.
    static let lastTimeout: Duration = .seconds(30)

    /// The exit code of `last` when no scan has finished (exitNoScan in
    /// cmd/flare-engine/main.go).
    static let noScanExitCode: Int32 = 6

    let executable: URL
    let arguments: [String]
    let timeout: Duration
    let killGrace: Duration
    let environment: [String: String]

    /// Makes a runner of the engine binary at `executable`. After `timeout`
    /// the runner stops the engine: SIGTERM first, then SIGKILL after
    /// 5 seconds.
    public init(
        executable: URL, arguments: [String] = defaultArguments, timeout: Duration = .seconds(600)
    ) {
        self.init(executable: executable, arguments: arguments, timeout: timeout, killGrace: .seconds(5), environment: [:])
    }

    // The tests need a short wait before SIGKILL, and environment variables
    // that tell the fake engine what to do; the app needs neither.
    init(
        executable: URL, arguments: [String] = defaultArguments, timeout: Duration = .seconds(600),
        killGrace: Duration, environment: [String: String]
    ) {
        self.executable = executable
        self.arguments = arguments
        self.timeout = timeout
        self.killGrace = killGrace
        self.environment = environment
    }

    /// scan runs the engine once and waits until it exits or the timeout
    /// stops it. A check takes its own arguments and not `arguments`, which
    /// hold `--background` for the full scan.
    public func scan(record: Bool, area: ScanArea?) async -> ScanResult {
        let base = area.map { Self.checkArguments + [$0.rawValue, Self.mergeArgument] } ?? arguments
        let arguments = base + [record ? Self.recordScanArgument : Self.keepStateScanArgument]
        switch await run(arguments, timeout: timeout) {
        case .exited(let code, let stdout, let stderr):
            return result(exitCode: code, stdout: stdout, stderr: stderr)
        case .failed(let message):
            return .failed(message)
        }
    }

    /// summary runs `flare-engine summary` once and waits until it exits or
    /// its timeout stops it.
    public func summary(record: Bool) async -> SummaryResult {
        let arguments = record ? Self.summaryArguments + [Self.recordSummaryArgument] : Self.summaryArguments
        switch await run(arguments, timeout: Self.summaryTimeout, what: "summary") {
        case .exited(0, let stdout, _):
            guard let summary = try? decodeSummary(stdout) else {
                return .failed("Flare could not read the daily summary")
            }
            return .summary(summary)
        case .exited(3, _, _):
            return .locked
        case .exited(let code, _, let stderr):
            // The engine writes its reason as the last line of standard
            // error, as for a scan.
            return .failed(lastLine(of: stderr) ?? "The daily summary failed (exit \(code))")
        case .failed(let message):
            return .failed(message)
        }
    }

    /// last runs `flare-engine last` and gives the output that the last scan
    /// saved. It never throws, for the reason that scan never throws.
    public func last() async -> LastResult {
        guard case .exited(let code, let stdout, let stderr) = await run(Self.lastArguments, timeout: Self.lastTimeout)
        else { return .failed }
        if code == Self.noScanExitCode { return .noSavedScan }
        // The output is read by the rule of a scan, so the two can never
        // read the same JSON in two ways. Only exit 0 prints an output.
        guard code == 0, case .output(let output) = result(exitCode: code, stdout: stdout, stderr: stderr)
        else { return .failed }
        return .output(output)
    }

    /// run starts the engine with `arguments` and waits until it exits or
    /// `timeout` stops it. A run that ends with no exit code of the engine's
    /// own (the engine did not start, the timeout, a cancel, a signal) is a
    /// failure, with the message for the footer; `what` names the run in
    /// that message ("scan" or "summary").
    private func run(_ arguments: [String], timeout: Duration, what: String = "scan") async -> RunEnd {
        let process = Process()
        process.executableURL = executable
        process.arguments = arguments
        if !environment.isEmpty {
            process.environment = ProcessInfo.processInfo.environment.merging(environment) { $1 }
        }
        // The engine never reads input; a closed input makes sure that it
        // can never wait for one.
        process.standardInput = FileHandle.nullDevice
        let stdout = Pipe()
        let stderr = Pipe()
        process.standardOutput = stdout
        process.standardError = stderr
        // The handler is set before the run, so an engine that exits at once
        // is still seen.
        let exit = ExitWatch()
        process.terminationHandler = { _ in exit.markExited() }
        do {
            try process.run()
        } catch {
            return .failed("Flare could not start the engine")
        }
        // A cancelled scan stops the engine in the same way as the timeout,
        // so that the engine never runs on without a reader, and so that a
        // test time limit can end a scan that blocks.
        return await withTaskCancellationHandler {
            await finish(process, exit: exit, stdout: stdout, stderr: stderr, timeout: timeout, what: what)
        } onCancel: {
            Task { await stop(process, exit: exit) }
        }
    }

    /// finish reads the pipes of a running engine, waits until it exits or
    /// the timeout stops it, and gives the result.
    private func finish(
        _ process: Process, exit: ExitWatch, stdout: Pipe, stderr: Pipe, timeout: Duration, what: String
    ) async -> RunEnd {
        // Both pipes are read at the same time from the start. A pipe holds
        // about 64 KB; an engine that fills one pipe while the app reads only
        // the other would block and never exit.
        let outData = readToEnd(stdout.fileHandleForReading)
        let errData = readToEnd(stderr.fileHandleForReading)

        guard await exit.wait(upTo: timeout) else {
            await stop(process, exit: exit)
            // The pipes are not read to the end here: a child of the engine
            // may still hold them open, and the result is the timeout anyway.
            return .failed("The \(what) took more than \(durationWords(timeout)) and was stopped")
        }
        let out = await outData.value
        let err = await errData.value
        if Task.isCancelled {
            return .failed("The \(what) was stopped")
        }
        if process.terminationReason == .uncaughtSignal {
            return .failed(lastLine(of: err) ?? "The \(what) stopped on signal \(process.terminationStatus)")
        }
        return .exited(code: process.terminationStatus, stdout: out, stderr: err)
    }

    /// stop ends an engine that ran past the timeout or whose scan was
    /// cancelled. SIGTERM lets the engine close its database cleanly; SIGKILL
    /// follows for an engine that hangs so badly that it does not answer
    /// SIGTERM.
    private func stop(_ process: Process, exit: ExitWatch) async {
        // isRunning guards each signal: the engine may exit just after the
        // timeout, and its pid may then belong to another process.
        if process.isRunning { process.terminate() }
        if await exit.wait(upTo: killGrace) { return }
        if process.isRunning { kill(process.processIdentifier, SIGKILL) }
        _ = await exit.wait(upTo: killGrace)
    }
}

/// RunEnd is how one run of the engine ended: with an exit code and output
/// of its own, or with a failure before it could give one.
private enum RunEnd {
    case exited(code: Int32, stdout: Data, stderr: Data)
    case failed(String)
}

/// result reads the exit code and the output of an engine that exited by
/// itself (app stages design, section 3).
private func result(exitCode: Int32, stdout: Data, stderr: Data) -> ScanResult {
    switch exitCode {
    case 0, 2:
        do {
            return .output(try decodeScanOutput(stdout))
        } catch OutputError.unknownSchema(let schema) {
            return .needsUpdate(schema: schema)
        } catch {
            return .failed("Flare could not read the scan result")
        }
    case 3:
        return .locked
    default:
        // The engine writes its reason as the last line of standard error,
        // after any warnings.
        return .failed(lastLine(of: stderr) ?? "The scan failed (exit \(exitCode))")
    }
}

/// lastLine gives the last line of `data` that has text, without the space
/// around it; nil when there is none.
private func lastLine(of data: Data) -> String? {
    String(decoding: data, as: UTF8.self)
        .split(whereSeparator: \.isNewline)
        .map { $0.trimmingCharacters(in: .whitespaces) }
        .last { !$0.isEmpty }
}

/// readToEnd reads a pipe to its end on a dispatch queue and gives a task
/// that holds the data. The read blocks a thread until the engine closes the
/// pipe, so it must not run on the threads of Swift concurrency. A caller may
/// leave the task without waiting for it.
private func readToEnd(_ handle: FileHandle) -> Task<Data, Never> {
    Task {
        await withCheckedContinuation { continuation in
            DispatchQueue.global().async {
                continuation.resume(returning: (try? handle.readToEnd()) ?? Data())
            }
        }
    }
}

/// ExitWatch learns from the termination handler of a process that the
/// process exited, and lets the runner wait for that with a limit. It allows
/// more than one wait, because a timeout is followed by a second wait after
/// SIGTERM.
private final class ExitWatch: Sendable {
    private let state = Mutex<(exited: Bool, waiters: [@Sendable () -> Void])>((false, []))

    func markExited() {
        let waiters = state.withLock { s in
            s.exited = true
            defer { s.waiters = [] }
            return s.waiters
        }
        for waiter in waiters { waiter() }
    }

    /// wait gives true when the process exits within `limit`, else false.
    func wait(upTo limit: Duration) async -> Bool {
        await withCheckedContinuation { continuation in
            let answer = Answer(continuation)
            let timer = Task {
                try? await Task.sleep(for: limit)
                answer.give(false)
            }
            let exited = state.withLock { s in
                if s.exited { return true }
                s.waiters.append {
                    answer.give(true)
                    timer.cancel()
                }
                return false
            }
            if exited {
                answer.give(true)
                timer.cancel()
            }
        }
    }
}

/// Answer resumes a continuation once: the exit and the timer race, and the
/// first one decides.
private final class Answer: Sendable {
    private let continuation: Mutex<CheckedContinuation<Bool, Never>?>

    init(_ continuation: CheckedContinuation<Bool, Never>) {
        self.continuation = Mutex(continuation)
    }

    func give(_ value: Bool) {
        let first = continuation.withLock { c in
            defer { c = nil }
            return c
        }
        first?.resume(returning: value)
    }
}

/// durationWords says a time limit in words for the footer ("10 minutes").
/// It rounds down, so the timeout message "took more than ..." stays true
/// for any limit, and it reads the limit given to the runner, so the words
/// never go stale when the limit changes.
func durationWords(_ duration: Duration) -> String {
    func words(_ count: Int64, _ unit: String) -> String {
        count == 1 ? "1 \(unit)" : "\(count) \(unit)s"
    }
    let (seconds, attoseconds) = duration.components
    if seconds >= 60 { return words(seconds / 60, "minute") }
    if seconds >= 1 { return words(seconds, "second") }
    // Only the tests use a limit under one second.
    return words(attoseconds / 1_000_000_000_000_000, "millisecond")
}

/// CommandResult is how a command that changes a setting ended (app stages 3
/// and 4 plan, Task 16).
public enum CommandResult: Sendable, Equatable {
    /// The engine exited with 0: the change is stored.
    case done
    /// The engine exited with 3: a scan holds the engine lock, and nothing
    /// changed.
    case locked
    /// The engine exited with 7 (exitThingChanged): the thing in the last
    /// saved scan holds a flaw that the person did not see, so the ignore
    /// was refused and nothing changed (R538). Only `ignore` gives it.
    case changed
    /// The engine exited with 5: it could not confirm that the Flare app
    /// started it (rulings R189 and R236), and nothing changed. The text is
    /// the engine's reason, such as "this build of Flare is not signed"
    /// (ruling R235), or its whole last line when the line has no reason in
    /// the known form.
    case refused(String)
    /// Any other end, with the engine's last line or the runner's message.
    case failed(String)
}

/// CommandError is why a read of the settings gave no settings.
public enum CommandError: Error, Sendable, Equatable {
    /// The engine exited with 3. The settings read takes no lock, so only an
    /// older engine gives it; it is here so the exit codes read the same on
    /// every command.
    case locked
    /// Any other end, with the engine's last line or the runner's message.
    case failed(String)
}

/// SettingsRunning reads and changes the engine's settings. The Settings
/// window takes this protocol and not the runner, so its tests run no child
/// process.
public protocol SettingsRunning: Sendable {
    /// settings runs `flare-engine settings` and gives what it printed.
    func settings() async -> Result<EngineSettings, CommandError>
    /// setFolders stores `folders` as the whole list of code folders, with
    /// `folders set --app -- <each folder>`.
    func setFolders(_ folders: [String]) async -> CommandResult
    /// setExcluded stores `folders` as the whole list of excluded folders,
    /// with `folders exclude --app -- <each folder>` (R843).
    func setExcluded(_ folders: [String]) async -> CommandResult
    /// agent turns agent access on with `agent enable --app`, or off with
    /// `agent disable` (Task 17). The caller turns it on only after the
    /// person confirmed the warning in the app (ruling R191).
    func agent(_ on: Bool) async -> CommandResult
    /// worktrees turns the scan of linked Git worktrees on with `worktrees
    /// on --app`, or off with `worktrees off --app` (R660). The caller runs
    /// it only for a press of the person on the switch.
    func worktrees(_ on: Bool) async -> CommandResult
    /// agentSetup runs `agent setup --format json` and gives the three
    /// setups that connect the common agents to this engine (R700).
    func agentSetup() async -> Result<AgentSetup, CommandError>
}

extension EngineRunner: SettingsRunning {
    /// The arguments of the settings read; JSON is the only format.
    static let settingsArguments = ["settings", "--format", "json"]

    /// The start of every folder change. `--app` skips the typed yes, and
    /// only the Flare app can use it (ruling R189); the person's choice in
    /// the open panel is the confirmation (ruling R191). After `--` each
    /// argument is one folder, so a comma or a leading dash stays in the
    /// name, and no argument stores the empty list (rulings R190 and R233).
    static let setFoldersArguments = ["folders", "set", "--app", "--"]

    /// The settings commands read or write one row and answer in well under
    /// a second. 30 seconds covers a slow disk and the code signature check
    /// of `--app`, and a person who waits in Settings does not
    /// wait longer for an engine that hangs.
    static let settingsTimeout: Duration = .seconds(30)

    /// The exit code of a refused `--app` (exitNotConfirmed in
    /// cmd/flare-engine/main.go).
    static let refusedExitCode: Int32 = 5

    public func settings() async -> Result<EngineSettings, CommandError> {
        switch await run(Self.settingsArguments, timeout: Self.settingsTimeout, what: "settings read") {
        case .exited(0, let stdout, _):
            guard let settings = try? decodeSettings(stdout) else {
                return .failure(.failed("Flare could not read the settings"))
            }
            return .success(settings)
        case .exited(3, _, _):
            return .failure(.locked)
        case .exited(let code, _, let stderr):
            return .failure(.failed(lastLine(of: stderr) ?? "Flare could not read the settings (exit \(code))"))
        case .failed(let message):
            return .failure(.failed(message))
        }
    }

    public func setFolders(_ folders: [String]) async -> CommandResult {
        let end = await run(Self.setFoldersArguments + folders, timeout: Self.settingsTimeout, what: "change")
        return commandResult(end, what: "the folders")
    }

    /// The start of every change of the excluded folders (R843), with the
    /// same rules as `setFoldersArguments`: `--app` skips the typed yes, and
    /// after `--` each argument is one folder; no argument stores the empty
    /// list.
    static let setExcludedArguments = ["folders", "exclude", "--app", "--"]

    public func setExcluded(_ folders: [String]) async -> CommandResult {
        let end = await run(Self.setExcludedArguments + folders, timeout: Self.settingsTimeout, what: "change")
        return commandResult(end, what: "the excluded folders")
    }

    /// The command that turns agent access on. `--app` skips the engine's
    /// warning and typed yes, and only the Flare app can use it (ruling
    /// R189); the app showed its own warning, and the person pressed
    /// "Turn on" (ruling R191).
    static let agentEnableArguments = ["agent", "enable", "--app"]

    /// The command that turns agent access off. It has no `--app`: turning
    /// access off gives nothing away, so the engine asks no one (R41), and
    /// `--app` there is an unknown flag (ruling R234).
    static let agentDisableArguments = ["agent", "disable"]

    /// The command that prints the configuration of the common agents, one
    /// text for each, with the path of this engine.
    static let agentSetupArguments = ["agent", "setup", "--format", "json"]

    public func agent(_ on: Bool) async -> CommandResult {
        let arguments = on ? Self.agentEnableArguments : Self.agentDisableArguments
        let end = await run(arguments, timeout: Self.settingsTimeout, what: "change")
        return commandResult(end, what: "agent access")
    }

    /// The command that sets whether the code scan reads linked Git
    /// worktrees (R660). Both ways carry `--app`, as `folders set` does,
    /// because the setting changes what the scans read; the person's press
    /// on the switch is the confirmation.
    static func worktreesArguments(_ on: Bool) -> [String] {
        ["worktrees", on ? "on" : "off", "--app"]
    }

    public func worktrees(_ on: Bool) async -> CommandResult {
        let end = await run(Self.worktreesArguments(on), timeout: Self.settingsTimeout, what: "change")
        return commandResult(end, what: "the worktree setting")
    }

    public func agentSetup() async -> Result<AgentSetup, CommandError> {
        switch await run(Self.agentSetupArguments, timeout: Self.settingsTimeout, what: "setup read") {
        case .exited(0, let stdout, _):
            // The texts are the engine's own (internal/agent/setup.go); the
            // app writes no configuration text of its own.
            guard let setup = try? JSONDecoder().decode(AgentSetup.self, from: stdout) else {
                return .failure(.failed("Flare could not read the setup"))
            }
            return .success(setup)
        case .exited(3, _, _):
            return .failure(.locked)
        case .exited(let code, _, let stderr):
            return .failure(.failed(lastLine(of: stderr) ?? "Flare could not read the setup (exit \(code))"))
        case .failed(let message):
            return .failure(.failed(message))
        }
    }

    /// commandResult reads how a settings change ended. `what` names the
    /// setting in a message for an engine that said nothing.
    fileprivate func commandResult(_ end: RunEnd, what: String) -> CommandResult {
        switch end {
        case .exited(0, _, _):
            return .done
        case .exited(3, _, _):
            return .locked
        case .exited(Self.refusedExitCode, _, let stderr):
            return .refused(refusalReason(String(decoding: stderr, as: UTF8.self)))
        case .exited(let code, _, let stderr):
            return .failed(lastLine(of: stderr) ?? "Flare could not change \(what) (exit \(code))")
        case .failed(let message):
            return .failed(message)
        }
    }
}

/// MarkRunning ignores a thing and shows it again (popover redesign, R538).
/// IgnoreController takes this protocol and not the runner, so its tests
/// run no child process.
public protocol MarkRunning: Sendable {
    /// ignore marks the whole thing with `mark --app --thing <id> --reason
    /// <text>` and one `--seen <key>` for each finding key in `seen`, the
    /// keys of the thing that the person pressed. The engine refuses with
    /// `.changed` when the saved thing holds a key that is not among them.
    func ignore(thing: Thing.ID, reason: String, seen: [String]) async -> CommandResult
    /// showAgain removes the mark of the thing with `mark --app --thing <id> --remove`.
    func showAgain(thing: Thing.ID) async -> CommandResult
}

extension EngineRunner: MarkRunning {
    /// The start of both mark commands. `--app` skips the typed yes, and
    /// only the Flare app can use it (ruling R189); the person's press of
    /// "Ignore" is the confirmation. The thing ID and the reason are each
    /// one argument, so no part of them is read as a flag.
    static let ignoreArguments = ["mark", "--app", "--thing"]

    /// The exit code of an ignore that the engine refused because the thing
    /// changed (exitThingChanged in cmd/flare-engine/main.go).
    static let changedExitCode: Int32 = 7

    public func ignore(thing: Thing.ID, reason: String, seen: [String]) async -> CommandResult {
        // Each key is one argument after its own flag, so no part of a key
        // is read as a flag or split (R538).
        let keys = seen.flatMap { ["--seen", $0] }
        let end = await run(
            Self.ignoreArguments + [thing, "--reason", reason] + keys, timeout: Self.settingsTimeout, what: "change")
        if case .exited(Self.changedExitCode, _, _) = end { return .changed }
        return commandResult(end, what: "the ignored things")
    }

    public func showAgain(thing: Thing.ID) async -> CommandResult {
        let end = await run(Self.ignoreArguments + [thing, "--remove"], timeout: Self.settingsTimeout, what: "change")
        return commandResult(end, what: "the ignored things")
    }
}

extension EngineRunner: FeedChecking, WatchListReading, DockerEventStreaming {
    static let feedCheckArguments = ["feed-check"]
    static let watchListArguments = ["watchlist", "--format", "json"]
    static let dockerEventsArguments = ["docker-events"]

    /// The engine ends its own feed check after 2 minutes; the app waits a
    /// minute longer, so the engine always ends first.
    static let feedCheckTimeout: Duration = .seconds(180)

    /// The exit code of a feed check with nothing new (exitNotNewer in
    /// cmd/flare-engine/main.go).
    static let notNewerExitCode: Int32 = 8

    public func feedCheck() async -> FeedCheckResult {
        switch await run(Self.feedCheckArguments, timeout: Self.feedCheckTimeout, what: "feed check") {
        case .exited(0, _, _):
            return .newer
        case .exited(Self.notNewerExitCode, _, _):
            return .notNewer
        case .exited(let code, _, let stderr):
            return .failed(lastLine(of: stderr) ?? "The feed check failed (exit \(code))")
        case .failed(let message):
            return .failed(message)
        }
    }

    public func watchList() async -> Result<WatchList, CommandError> {
        switch await run(Self.watchListArguments, timeout: Self.settingsTimeout, what: "watch list read") {
        case .exited(0, let stdout, _):
            guard let list = try? JSONDecoder().decode(WatchList.self, from: stdout) else {
                return .failure(.failed("Flare could not read the watch list"))
            }
            return .success(list)
        case .exited(3, _, _):
            return .failure(.locked)
        case .exited(let code, _, let stderr):
            return .failure(.failed(lastLine(of: stderr) ?? "Flare could not read the watch list (exit \(code))"))
        case .failed(let message):
            return .failure(.failed(message))
        }
    }

    public func dockerEvents(_ onLine: @escaping @Sendable (DockerEventLine) -> Void) async -> Int32? {
        let process = Process()
        process.executableURL = executable
        process.arguments = Self.dockerEventsArguments
        if !environment.isEmpty {
            process.environment = ProcessInfo.processInfo.environment.merging(environment) { $1 }
        }
        // The input stays open while the stream runs. The engine ends at
        // its end of file (R589), so closing it is the polite stop; it is
        // closed when the task is cancelled.
        let stdin = Pipe()
        let stdout = Pipe()
        process.standardInput = stdin
        process.standardOutput = stdout
        process.standardError = FileHandle.nullDevice
        let exit = ExitWatch()
        process.terminationHandler = { _ in exit.markExited() }
        do {
            try process.run()
        } catch {
            return nil
        }
        let input = stdin.fileHandleForWriting
        let reader = Task {
            do {
                for try await line in stdout.fileHandleForReading.bytes.lines {
                    // A line that does not decode is skipped.
                    guard let event = try? JSONDecoder().decode(DockerEventLine.self, from: Data(line.utf8))
                    else { continue }
                    onLine(event)
                }
            } catch {}
        }
        await withTaskCancellationHandler {
            // No limit: the stream ends by itself, or by the cancel below.
            _ = await exit.wait(upTo: .seconds(Int32.max))
        } onCancel: {
            try? input.close()
            Task {
                // The engine ends at the end of file with exit 0; it gets
                // the kill grace to do so before the stop of a scan.
                if await !exit.wait(upTo: killGrace) { await stop(process, exit: exit) }
            }
        }
        await reader.value
        // An end by a signal gives the shell's code, 128 plus the signal, so
        // a kill (137) can never read as exit 9, "Docker is off" (R589,
        // R597).
        if process.terminationReason == .uncaughtSignal { return 128 + process.terminationStatus }
        return process.terminationStatus
    }
}

/// refusalReason takes the reason out of the engine's refusal of `--app`
/// (confirmCode in cmd/flare-engine/agent.go): the text after the words of
/// agent.ErrNotTheApp, up to the closing parenthesis. The refusal starts
/// with words for a person at a terminal ("run the command without --app"),
/// which would mislead in the app. A codesign error inside the reason can
/// take more than one line, so the lines after the words are joined with
/// "; ". Standard error in another form gives its last line whole, so a new
/// reason is never lost.
func refusalReason(_ stderr: String) -> String {
    let marker = "works only when the Flare app starts the engine: "
    guard let range = stderr.range(of: marker, options: .backwards) else {
        return lastLine(of: Data(stderr.utf8)) ?? ""
    }
    var reason = stderr[range.upperBound...]
        .split(whereSeparator: \.isNewline)
        .map { $0.trimmingCharacters(in: .whitespaces) }
        .filter { !$0.isEmpty }
        .joined(separator: "; ")
    if reason.hasSuffix(")") { reason.removeLast() }
    return reason
}
