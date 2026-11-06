import Foundation

// When the app scans (app stages design, section 4, stage 1): when it
// starts, every 4 hours, and when the person clicks "Scan now". One scan
// runs at a time, because a second engine process would only meet the
// engine lock.

/// Scheduler decides when the app runs a scan and gives each result to
/// `onResult`. It runs on the main actor, because the views read its results
/// there.
@MainActor
public final class Scheduler {
    /// onResult gets the result of every scan, on the main actor.
    public var onResult: (ScanResult) -> Void = { _ in }

    /// onScanStart is called when a scan starts, on the main actor, for the
    /// scan at start, the regular scan, a locked retry and "Scan now". The
    /// header shows "Scanning…" from this call until `onResult`.
    public var onScanStart: () -> Void = {}

    /// regularInterval is the time between two regular scans (app stages
    /// design, section 4). The header counts a scan as missed from it, so
    /// both rules read the same value.
    nonisolated public static let regularInterval: Duration = .seconds(4 * 3600)

    /// True while a retry after a locked scan waits for its time. Only the
    /// tests read it: it shows whether a retry follows a result.
    private(set) var retryPending = false

    private let runner: any ScanRunning
    // The clock is kept as its sleep only, so that the class needs no
    // generic parameter for the clock type.
    private let sleep: @Sendable (Duration) async throws -> Void
    private let every: Duration
    private let lockedRetry: Duration
    private var scanning = false
    private var started = false

    /// Makes a scheduler that scans with `runner` every `every` on `clock`.
    /// After each locked scan (exit code 3), it tries again after
    /// `lockedRetry`.
    public init(
        runner: some ScanRunning, clock: some Clock<Duration>, every: Duration = Scheduler.regularInterval,
        lockedRetry: Duration = .seconds(300)
    ) {
        self.runner = runner
        self.sleep = { try await clock.sleep(for: $0) }
        self.every = every
        self.lockedRetry = lockedRetry
    }

    /// start scans now, then every `every`. A second call does nothing.
    public func start() {
        guard !started else { return }
        started = true
        Task { [sleep, every] in
            while true {
                // A regular scan that falls while another scan runs is left
                // out: that scan gives a fresh result anyway.
                if begin() { await perform() }
                do { try await sleep(every) } catch { return }
            }
        }
    }

    /// scanNow starts a scan, unless a scan runs; then it does nothing.
    public func scanNow() {
        // The flag is set here, before the task starts, so that two clicks
        // in one turn of the main actor start one scan.
        guard begin() else { return }
        Task { await perform() }
    }

    /// begin marks a scan as running; false when one already runs.
    private func begin() -> Bool {
        if scanning { return false }
        scanning = true
        return true
    }

    /// perform runs the scan that begin marked and gives its result.
    private func perform() async {
        // Every path to a scan (the start loop, "Scan now" and the locked
        // retry) passes here, and only after begin said yes, so a click that
        // starts no scan never shows "Scanning…".
        onScanStart()
        let result = await runner.scan()
        scanning = false
        // Another engine process holds the lock: try again after lockedRetry
        // (app stages design, section 3), after every locked result and with
        // no cap. The lock is held only while that process runs, and the
        // footer says "Flare tries again in 5 minutes", which must stay true.
        // A retry that already waits is not doubled. A result that is not
        // locked schedules no new retry, so it ends the chain; a retry that
        // already waits still runs once, which costs one extra scan.
        if case .locked = result, !retryPending {
            retryPending = true
            Task { [sleep, lockedRetry] in
                do { try await sleep(lockedRetry) } catch { return }
                retryPending = false
                if begin() { await perform() }
            }
        }
        // The retry state is set before onResult, so that a reader of the
        // result sees whether a retry follows.
        onResult(result)
    }
}
