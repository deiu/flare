import Foundation

/// UpdateProbeLoop asks for a probe at launch, then each hour counted from
/// the launch (spec Part 1, point 1, R791). Each Mac counts from its own
/// launch, so the checks of many Macs spread out. The app's probe replaces
/// Sparkle's scheduled check, which holds a found update open and checks no
/// more until the person acts.
@MainActor
public final class UpdateProbeLoop {
    private let model: UpdateModel
    private let interval: Duration
    // The clock is generic, and a stored property cannot be, so the loop
    // keeps a function that starts a timer on it. A timer gives the time
    // since its start and sleeps until a time after its start.
    private let startTimer: () -> ProbeTimer

    private struct ProbeTimer {
        let elapsed: () -> Duration
        let sleep: (Duration) async throws -> Void
    }

    /// init takes the clock, which is a `ContinuousClock` in the app and a
    /// test clock in the tests.
    public init(
        model: UpdateModel, clock: some Clock<Duration>, interval: Duration = .seconds(3600)
    ) {
        self.model = model
        self.interval = interval
        startTimer = {
            let start = clock.now
            return ProbeTimer(
                elapsed: { start.duration(to: clock.now) },
                sleep: { try await clock.sleep(until: start.advanced(by: $0), tolerance: nil) })
        }
    }

    /// run probes at launch and then each hour until its task is cancelled.
    /// A deadline that passed while the Mac slept is skipped, so a wake
    /// brings one probe, not one for each missed hour.
    public func run() async {
        let timer = startTimer()
        var next = interval
        while !Task.isCancelled {
            // The switch is read at launch and at each hour, so a change in
            // About counts from the next one.
            if model.automaticallyChecks { model.probeNow() }
            do {
                try await timer.sleep(next)
            } catch {
                return
            }
            let now = timer.elapsed()
            while next <= now { next += interval }
        }
    }
}
