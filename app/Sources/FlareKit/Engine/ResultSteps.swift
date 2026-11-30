import Foundation

/// ResultSteps says which steps the app takes with the result of a scan
/// (R673). A full scan takes the steps of every scan before the check; a
/// check of one area takes fewer, because it scanned one area and its pane
/// shows its result.
public struct ResultSteps: Equatable {
    /// Save the reasons of the scan with its time for the status view
    /// (R592). A check never does: the status view keeps the reason line of
    /// the last full scan (check again design, section 6).
    public var saveReasons: Bool
    /// Give the result to the presenter and to the teller. A failed or
    /// locked check shows only in its pane, so the footer keeps the last
    /// full scan.
    public var present: Bool
    /// Give the result to the blind watch. A check says nothing about
    /// whether the whole Mac was scanned (R672).
    public var tellBlind: Bool
    /// Read the watch list again (R597). Only a full scan changes what the
    /// watch list holds; a check scans the same folders.
    public var reloadWatch: Bool
    /// Ask for a full scan with the reason `feed`. The sync of a check
    /// stores the seq of the manifest, so the feed check of R595 would not
    /// see a newer feed whose shards the check did not need.
    public var askFeedScan: Bool

    /// of gives the steps for `result` of a scan with `reasons`.
    public static func of(_ result: ScanResult, reasons: Set<ScanReason>) -> ResultSteps {
        guard isCheck(reasons) else {
            // Each step judges the kind of the result itself, as the app did
            // before the check (FlareApp.onResult).
            return ResultSteps(
                saveReasons: true, present: true, tellBlind: true, reloadWatch: true, askFeedScan: false)
        }
        var steps = ResultSteps(
            saveReasons: false, present: false, tellBlind: false, reloadWatch: false, askFeedScan: false)
        switch result {
        case .output(let output):
            steps.present = true
            // The output of a check keeps the feed_seq of the saved scan, and
            // its check block holds the seq that its own sync stored (R671,
            // R672).
            steps.askFeedScan = (output.check?.feedSeq ?? 0) > output.feedSeq
        case .needsUpdate:
            // The person must learn that the app needs an update, whatever
            // scan found it.
            steps.present = true
        case .failed, .locked:
            break
        }
        return steps
    }

    /// showsScanning says whether the header shows that a scan with
    /// `reasons` runs (its "Scan now" button shows a ring, R713): for every scan but
    /// a check, whose action bar says "Checking…", so a failed check cannot leave
    /// the header's arrow turning (R673).
    public static func showsScanning(_ reasons: Set<ScanReason>) -> Bool {
        !isCheck(reasons)
    }

    /// isCheck says whether `reasons` are those of a check. The scheduler
    /// never joins `checkAgain` with another reason, so a check is exactly
    /// that one reason.
    private static func isCheck(_ reasons: Set<ScanReason>) -> Bool {
        reasons == [.checkAgain]
    }
}
