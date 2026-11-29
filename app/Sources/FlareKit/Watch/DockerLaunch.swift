import Foundation

// "Launch Docker" of the message "Docker was not running" in the status
// zone of the panel (owner, 2026-11-24; R761 to R764). The
// last scan found Docker off, so Flare did not check the images. A press
// opens Docker.app, and this controller waits until Docker answers, then
// asks the scheduler for one check of the Docker area, the scan that "Check
// again" uses, so the message clears with no full scan.
//
// It sits beside the event watch because it watches Docker in the same way:
// it runs `flare-engine docker-events` and reads its `ready` line. It is not
// part of `EventWatch`, because every Docker path there stops while the
// switch "Scan when something changes" is off, and a press must work with
// the switch off too. It waits with the Docker stream and never with
// repeated scans, because each scan takes the engine lock.

/// DockerLaunch opens Docker.app on the press of "Launch Docker" and checks
/// the Docker images once Docker answers. One wait runs at a time, and it
/// ends after `timeout`.
@MainActor
public final class DockerLaunch: ObservableObject {
    /// The bundle ID of Docker Desktop. It is fixed text, so no text of the
    /// feed or of a scan output ever chooses the app that Flare opens.
    nonisolated public static let bundleID = "com.docker.docker"
    /// The wait between two probes while Docker is still off (R762). The
    /// engine's own connect takes up to 2 seconds, so a probe starts about
    /// every 7 seconds.
    nonisolated static let probeInterval: Duration = .seconds(5)
    /// The longest wait for Docker after the press (R762). Docker Desktop
    /// starts in well under a minute on a recent Mac; past this, something
    /// else is wrong, and the button comes back.
    nonisolated static let timeout: Duration = .seconds(120)

    /// True from the press until Docker answered and its check ended, the
    /// wait gave up, or a scan showed the images checked. The status zone
    /// shows "Starting Docker…" with no button while it is true (R761).
    @Published public private(set) var starting = false

    private let streamer: any DockerEventStreaming
    private let checker: any CheckRequesting
    private let open: @MainActor (URL) async -> Bool
    private let dockerStarted: @MainActor () -> Void
    private let sleep: @Sendable (Duration) async throws -> Void

    /// The number of the last wait that began, so the end of an older wait
    /// that comes late changes nothing.
    private var run = 0
    private var waitTask: Task<Void, Never>?
    private var timeoutTask: Task<Void, Never>?

    /// Makes the controller. `streamer` runs `flare-engine docker-events`,
    /// `checker` runs the check of the Docker area, `open` opens Docker.app
    /// and says whether it opened, `dockerStarted` tells the event watch
    /// that Docker answers (`EventWatch.dockerStarted`), and `sleep` is the
    /// wait between probes and the time limit, so a test moves a test clock.
    public init(
        streamer: any DockerEventStreaming, checker: any CheckRequesting,
        open: @escaping @MainActor (URL) async -> Bool, dockerStarted: @escaping @MainActor () -> Void,
        sleep: @escaping @Sendable (Duration) async throws -> Void
    ) {
        self.streamer = streamer
        self.checker = checker
        self.open = open
        self.dockerStarted = dockerStarted
        self.sleep = sleep
    }

    /// launch opens Docker.app at `app` and starts the wait. A press while a
    /// wait runs does nothing: it would open Docker again and start a second
    /// probe for the same Docker.
    public func launch(app: URL) {
        guard !starting else { return }
        run += 1
        let run = run
        starting = true
        waitTask = Task { [weak self] in await self?.wait(app: app, run: run) }
        // The limit races the probes, so a probe that connects and then
        // never prints `ready` cannot hold the line in its waiting state.
        timeoutTask = Task { [weak self, sleep] in
            do { try await sleep(Self.timeout) } catch { return }
            // A cancel that comes after the clock ended the sleep throws
            // nothing: the wait reached `ready`, and the limit no longer
            // holds (R762).
            guard !Task.isCancelled else { return }
            self?.end(run: run)
        }
    }

    /// resultShown is called with each scan result that the panel shows.
    /// A result whose output has the images checked ends the wait with no
    /// check of its own: a full scan, or Docker started by other means,
    /// already did the work (R761). The check of this controller gives such
    /// a result too, before its own end; the end runs once.
    public func resultShown(_ result: ScanResult) {
        guard case .output(let output) = result,
            !output.notChecked.contains(where: { $0.reason == Presenter.dockerNotRunning })
        else { return }
        end(run: run)
    }

    /// wait opens Docker.app, then probes until Docker answers, and checks
    /// the Docker area.
    private func wait(app: URL, run: Int) async {
        guard await open(app) else {
            // Docker.app went away after the popover found it, or macOS
            // refused to open it: the button comes back at once.
            end(run: run)
            return
        }
        while !Task.isCancelled {
            switch await probe() {
            case .ready:
                guard run == self.run, starting else { return }
                // The check can wait behind a long full scan (R673), so the
                // limit stops here: the line keeps its waiting state until
                // the check ends.
                timeoutTask?.cancel()
                timeoutTask = nil
                dockerStarted()
                _ = await checker.check(.docker)
                end(run: run)
                return
            case .notYet:
                do { try await sleep(Self.probeInterval) } catch { return }
            case .noEngine:
                // The engine did not start, so no later probe would either.
                end(run: run)
                return
            case .cancelled:
                return
            }
        }
    }

    /// Probe is how one run of `flare-engine docker-events` ended for the
    /// wait.
    private enum Probe: Sendable {
        /// It printed `ready`: Docker answers.
        case ready
        /// It ended before `ready`. Exit 9 says that Docker is off; any
        /// other code also counts as not yet, because a Docker Desktop that
        /// starts can answer the ping before it serves its events (R762).
        case notYet
        /// The engine did not start (nil).
        case noEngine
        /// The wait was cancelled during the probe.
        case cancelled
    }

    /// probe runs the Docker stream until its first `ready` line or its end,
    /// and stops the stream either way. The runner gives every line before
    /// it returns, so a `ready` always comes before the end in the stream
    /// below.
    private func probe() async -> Probe {
        let (events, sink) = AsyncStream<Probe>.makeStream()
        let streamer = streamer
        let child = Task {
            let code = await streamer.dockerEvents { line in
                if line.type == "ready" { sink.yield(.ready) }
            }
            sink.yield(code == nil ? .noEngine : .notYet)
            sink.finish()
        }
        // The cancel closes the engine's input, and the engine ends (R589):
        // after `ready` the stream is not needed, and a cancelled wait must
        // leave no child behind.
        defer { child.cancel() }
        for await event in events {
            return event
        }
        return .cancelled
    }

    /// end ends the wait `run`, when it is still the current one.
    private func end(run: Int) {
        guard run == self.run, starting else { return }
        starting = false
        waitTask?.cancel()
        waitTask = nil
        timeoutTask?.cancel()
        timeoutTask = nil
    }
}
