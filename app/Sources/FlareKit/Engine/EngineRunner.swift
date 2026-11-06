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
    /// passes true only when the person can see them (ruling R180).
    func scan(record: Bool) async -> ScanResult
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

    /// The flag that makes a scan record its notifications as sent.
    static let recordScanArgument = "--notify"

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
    /// stops it.
    public func scan(record: Bool) async -> ScanResult {
        let arguments = record ? arguments + [Self.recordScanArgument] : arguments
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
