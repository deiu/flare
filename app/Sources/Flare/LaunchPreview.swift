import FlareKit
import Foundation

// The empty state preview of a local build (FlareKit/Present/EmptyStatePreview.swift).
// scripts/build-app.sh sets FLARE_PREVIEW only for a build with no option
// (`make app`), never for --notarize or --release, so a binary that people
// get has no code that reads the argument or calls the filter: in such a
// build these functions give the engine's result as it is. The filter itself
// is in FlareKit, so that `swift test` tests it, and has no caller there.

#if FLARE_PREVIEW
    /// The preview that the owner asked for at this launch with
    /// `open Flare.app --args -FlarePreview <value>`, or nil for no argument
    /// or a value that no preview has. It is read from the arguments of the
    /// process and not from UserDefaults, so it lasts for one launch and
    /// `defaults write` cannot make it stick.
    private let launchPreview: EmptyStatePreview? = {
        let arguments = ProcessInfo.processInfo.arguments
        guard let at = arguments.firstIndex(of: "-FlarePreview"), at + 1 < arguments.count else { return nil }
        return EmptyStatePreview(rawValue: arguments[at + 1])
    }()

    /// shownResult gives the result of a scan as the panel and the icon see
    /// it: with the preview's things hidden. The words of a banner and of the
    /// summary come from the engine; only their click target uses the things.
    func shownResult(_ result: ScanResult) -> ScanResult {
        guard let launchPreview, case .output(let output) = result else { return result }
        return .output(previewed(output, as: launchPreview, now: Date()))
    }

    /// shownSaved does the same for the saved output of `flare-engine last`,
    /// so the first list at launch already has the preview's things hidden
    /// and they do not count as gone at the first scan.
    func shownSaved(_ result: LastResult) -> LastResult {
        guard let launchPreview, case .output(let output) = result else { return result }
        return .output(previewed(output, as: launchPreview, now: Date()))
    }
#else
    func shownResult(_ result: ScanResult) -> ScanResult { result }
    func shownSaved(_ result: LastResult) -> LastResult { result }
#endif
