import Foundation

// "Open Settings" of the Chrome note (owner, 2026-11-24; R766 to R769). The
// last scan could not read Chrome's data folder, because macOS gives it only
// to an app with Full Disk Access. A press opens that place of System
// Settings. The panel closes when System Settings takes the focus, so the
// next time the panel shows is the first moment at which the person is back
// in Flare. Then this controller asks the scheduler for one check of the Mac
// area, the scan that "Check again" uses, and the Chrome extensions are part
// of it. The check's output is merged into the saved one, which drops the
// saved not checked entries of the Mac area (`internal/engine/merge.go`), so
// the note goes when Flare can read the folder now. The owner checked that an
// engine that a running Flare starts sees an access that the person gave
// after Flare started, with no quit and reopen of Flare (R769).
// When the check still cannot read the folder, the note comes back with its
// button, and the launch scan of a reopened Flare checks again.
//
// It sits beside `DockerLaunch`, because it has the same shape: a press on
// a message of the status zone of the panel acts outside Flare, then one
// check of one area clears the message. It is not part of the presenter, because it opens System Settings
// and runs a check, and `Present/` holds what the views show. It needs no
// timer: it acts only when the panel shows, never on a draw.

/// ChromeAccessCheck opens Full Disk Access on the press of "Open Settings"
/// and checks the Mac area once, the next time the popover's panel shows.
@MainActor
public final class ChromeAccessCheck: ObservableObject {
    /// Privacy & Security, Full Disk Access, in System Settings. It is fixed
    /// text, as the Notifications pane (`NotificationsOff.swift`) and
    /// Software Update (`DetailWords.swift`) are, so no text of the feed or
    /// of a scan output ever becomes the URL that Flare opens. Apple can
    /// change it in a later macOS (R767).
    nonisolated public static let settingsURL = URL(
        string: "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles")!

    /// True while the check after the person's return runs. The Chrome note
    /// shows "Checking the Chrome extensions…" with no button while it is
    /// true (R766).
    @Published public private(set) var checking = false
    /// True from a press until the next panel show. It is not published,
    /// because the line does not change with it: the person is in System
    /// Settings then.
    private(set) var pending = false

    private let checker: any CheckRequesting
    private let open: @MainActor (URL) -> Bool
    private let helper: any AccessHelping

    /// Makes the controller. `checker` runs the check of the Mac area,
    /// `open` opens a URL and says whether it opened (NSWorkspace in the app,
    /// a fake in tests), so no test opens System Settings, and `helper` is
    /// the drag helper that shows Flare's icon under System Settings (R770).
    /// The app takes the real helper, which does nothing until a press; a
    /// test gives a fake, so no window shows.
    public init(
        checker: any CheckRequesting, open: @escaping @MainActor (URL) -> Bool,
        helper: any AccessHelping = AccessHelper()
    ) {
        self.checker = checker
        self.open = open
        self.helper = helper
    }

    /// openSettings opens Full Disk Access and marks one check for the next
    /// panel show. A second press before that show is possible only when the
    /// popover did not close (System Settings did not take the focus); it
    /// only opens System Settings again, so one check stays pending. When
    /// nothing opened, nothing is marked: the person did not leave Flare, so
    /// there is nothing to check. An open that worked also shows the drag
    /// helper, because Flare is not in the Full Disk Access list until the
    /// person adds it; a second press only places the helper again (R770).
    public func openSettings() {
        if open(Self.settingsURL) {
            pending = true
            helper.show()
        }
    }

    /// panelShown is called each time the popover's panel shows, with the not
    /// checked reasons of the shown output. After a press, it runs one check
    /// of the Mac area when the Chrome folder is still not checked, and
    /// clears the mark either way: a scan in between that read the folder
    /// already did the work. The popover can call it twice for one show (at
    /// the first appear and when the panel becomes key), so the mark clears
    /// before the check starts and the second call finds nothing to do.
    /// A show of an output with no Chrome note, and a check whose output has
    /// none, close the drag helper: Flare can read Chrome now (R773).
    /// `outputShown` says that the reasons come from a shown output (the
    /// screen state `allClear` or `things`). Empty reasons also come from a
    /// screen with no output (the first scan, or a schema that this app does
    /// not know), which says nothing about Chrome, so a caller that does not
    /// say it closes nothing.
    public func panelShown(reasons: Set<String>, outputShown: Bool = false) {
        if outputShown, !reasons.contains(browserDataNotReadable) {
            helper.close()
        }
        guard pending, !checking else { return }
        pending = false
        guard reasons.contains(browserDataNotReadable) else { return }
        checking = true
        Task { [weak self, checker] in
            // The scheduler shows the merged output before the check returns
            // (Scheduler.perform), so the note is gone, or back with its
            // button, when the waiting words go.
            let result = await checker.check(.mac)
            // Only an output can say that Flare reads Chrome now; a locked
            // or failed check says nothing, so the helper stays.
            if case .output(let output) = result,
                !output.notChecked.contains(where: { $0.reason == browserDataNotReadable })
            {
                self?.helper.close()
            }
            self?.checking = false
        }
    }
}
