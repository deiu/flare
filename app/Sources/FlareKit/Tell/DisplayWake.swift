import Foundation

/// displayWoke is what the app does when the display wakes (R735). First it
/// reads the gate for the notifications that the engine recorded while the
/// display slept (`Teller.releaseHeld`); they need no network, so they go
/// out at once.
///
/// Then it waits the quiet time after a wake (`Scheduler.quietTime`, R593)
/// with `sleep`, because at a lid open the network is not up yet, and a
/// scan then would fail. A full wake of the Mac also runs the summary check
/// of the Mac's wake at once. While a summary check runs (`summaryBusy`), it
/// waits on in steps of `busyStep`: the scheduler checks only its own scans
/// before it starts one, so a scan asked for while `summary --record` runs
/// would meet it at the engine lock. After the waits, when the gate held
/// back a run while the display slept, it asks for one scan that may
/// record, with the reason `displayWoke`, and then runs the check of the
/// daily summary. The summary comes after the request, so it waits for that
/// scan (`Scheduler.isScanning`) and never meets it at the engine lock. With
/// nothing held, no scan runs; the summary check runs anyway, because it
/// does nothing when no summary is due.
@MainActor
public func displayWoke(
    teller: Teller, scans: any ScanRequesting, summary: @MainActor () async -> Void,
    summaryBusy: @MainActor () -> Bool, sleep: @Sendable (Duration) async throws -> Void
) async {
    await teller.releaseHeld()
    // A cancelled wait means that the app stops; nothing more is due then.
    do {
        try await sleep(Scheduler.quietTime)
        while summaryBusy() {
            try await sleep(busyStep)
        }
    } catch {
        return
    }
    if teller.takeDisplayHold() {
        scans.request(.displayWoke)
    }
    await summary()
}

/// busyStep is the wait between two looks at a running summary check. A
/// summary run takes seconds; a check that waits for a scan takes longer,
/// and then the scan's queue keeps the order on its own.
let busyStep: Duration = .seconds(1)
