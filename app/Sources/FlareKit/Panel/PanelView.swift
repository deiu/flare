import AppKit
import SwiftUI

// The two-part panel of the menu bar icon (plan of the two-part panel; the
// prototype of 2026-11-28 in docs/design/ui/mockups-2026-11-28/). The list
// of updates is on the left and the fix of the selected update on the right;
// nothing ever replaces the list. The app does not show this view yet: the
// switch task of the plan makes it the content of the panel in place of
// PopoverView, so its init takes the parameters of PopoverView, with a
// PanelModel in place of the router (B3), and the parameters that a later
// task uses are kept now.

/// PanelView is everything that the menu bar icon opens in the two-part
/// panel.
public struct PanelView: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    let now: Date
    let scanNow: () -> Void
    let notice: String?
    let chooser: EditorChooser?
    /// Finds Claude Desktop, for "Open in Claude" in the action bar (R750,
    /// R760, R787). It asks Launch Services, so the panel asks it only when
    /// it shows, never on a draw (claudeApp).
    let findClaude: (() -> EditorApp?)?
    let teller: Teller?
    let notificationsButton: (NotificationsOff) -> Void
    let settings: SettingsNavigation?
    let ignore: IgnoreController?
    let checks: CheckController?
    /// Finds Docker.app for "Launch Docker" (R761); asked only when the
    /// panel shows, as `findClaude`.
    let findDocker: (() -> URL?)?
    let dockerLaunch: DockerLaunch?
    let chromeAccess: ChromeAccessCheck?
    let update: String?
    let installUpdate: () -> Void
    /// Called with true when the panel opens and false when it leaves, so
    /// the notifier can leave out the banner of a summary while the panel
    /// shows it (R703).
    let panelOpen: (Bool) -> Void
    let noCodeFolders: Bool
    let popover: (any PopoverControl)?
    /// The file check of the open button of the action bar (openTarget,
    /// R736). A render test gives its own, because the apps of its output
    /// are not on the Mac that draws it.
    var exists: (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }
    /// Claude Desktop as the last look-up found it. The panel keeps its views
    /// between opens, and the person can install or remove Claude Desktop
    /// meanwhile, so the look-up runs each time the panel shows.
    @State private var claudeApp: EditorApp?
    /// Docker.app as the last look-up found it, asked each time the panel
    /// shows for the reason of `claudeApp`.
    @State private var dockerApp: URL?

    /// Makes the panel. The parameters are those of PopoverView (B3), and
    /// mean what they mean there, with `model` in place of its router: the
    /// selection of each tab and its gone result (R799).
    public init(
        presenter: Presenter, model: PanelModel, now: Date, scanNow: @escaping () -> Void,
        notice: String? = nil, chooser: EditorChooser? = nil, findClaude: (() -> EditorApp?)? = nil,
        teller: Teller? = nil, notificationsButton: @escaping (NotificationsOff) -> Void = { _ in },
        settings: SettingsNavigation? = nil, ignore: IgnoreController? = nil,
        checks: CheckController? = nil, findDocker: (() -> URL?)? = nil, dockerLaunch: DockerLaunch? = nil,
        chromeAccess: ChromeAccessCheck? = nil,
        update: String? = nil, installUpdate: @escaping () -> Void = {},
        panelOpen: @escaping (Bool) -> Void = { _ in }, noCodeFolders: Bool = false,
        popover: (any PopoverControl)? = nil
    ) {
        self.presenter = presenter
        self.model = model
        self.now = now
        self.scanNow = scanNow
        self.notice = notice
        self.chooser = chooser
        self.findClaude = findClaude
        self.teller = teller
        self.notificationsButton = notificationsButton
        self.settings = settings
        self.ignore = ignore
        self.checks = checks
        self.findDocker = findDocker
        self.dockerLaunch = dockerLaunch
        self.chromeAccess = chromeAccess
        self.update = update
        self.installUpdate = installUpdate
        self.panelOpen = panelOpen
        self.noCodeFolders = noCodeFolders
        self.popover = popover
    }

    public var body: some View {
        // The controller is optional and a property wrapper cannot be, so a
        // small view observes it and draws the panel again when a result or
        // the held card changes. The panel leaving clears the results
        // (R674); onDisappear would not say it, because the panel keeps its
        // views between opens (R794).
        Group {
            if let checks {
                PanelCheckObserver(checks: checks) { content }
            } else {
                content
            }
        }
        .onPanelLeave(
            {
                checks?.clear()
                panelOpen(false)
            },
            onEnter: {
                panelOpen(true)
                claudeApp = findClaude?()
                dockerApp = findDocker?()
                // A show after "Open Settings" is the person's return from
                // System Settings, so the one check of the Mac area runs
                // here, never on a draw (R768). Only a shown output may
                // close the helper (R773).
                chromeAccess?.panelShown(
                    reasons: presenter.screen.notCheckedReasons,
                    outputShown: presenter.screen.state == .allClear || presenter.screen.state == .things)
                // An open keeps the selection (M14); a settle with the rows
                // of the last one changes nothing.
                model.settle(rows: presenter.screen.tabs)
            })
        // Each new screen fits the selection of each tab to its rows
        // (R799), in the engine order of the tab until the list shows
        // groups (Task 2).
        .onChange(of: presenter.screen.tabs, initial: true) { _, tabs in
            model.settle(rows: tabs)
        }
    }

    private var content: some View {
        HStack(spacing: 0) {
            ListColumn(presenter: presenter, model: model, checks: checks)
                .frame(width: PanelTheme.listWidth)
            Pane(presenter: presenter, model: model, exists: exists, claude: claudeApp)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(PanelTheme.ink1)
        .foregroundStyle(PanelTheme.t1)
        .font(PanelTheme.font(.body))
    }
}

/// PanelCheckObserver draws its content again when the check controller
/// changes, because the panel's controller is optional and a property
/// wrapper cannot be. PopoverView has its own private copy, which goes with
/// it in the delete task.
private struct PanelCheckObserver<Content: View>: View {
    @ObservedObject var checks: CheckController
    @ViewBuilder let content: () -> Content

    var body: some View { content() }
}
