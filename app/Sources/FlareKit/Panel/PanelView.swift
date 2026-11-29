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
    /// Opens the window of the app's Settings scene (R193).
    @Environment(\.openSettings) private var openSettings
    /// SwiftUI's dismiss, which an open of Settings calls as the popover
    /// does (R765); `popover` closes Flare's own panel.
    @Environment(\.dismiss) private var dismiss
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
                settlePanel(model, presenter: presenter)
            })
        // A click on "Flare cannot see" asks the model for the Health tab,
        // and only a view can open the Settings window. The panel that the
        // click opens may be made after the request, so the first check
        // reads it too (R703). The open waits until the panel shows, at most
        // about 1 second, so that it closes the panel; else the panel would
        // open later on top of Settings (R765). It is the handler of the old
        // popover, which goes with it in the delete task; stage 2 shows the
        // status view here in place of Settings (O3).
        .onChange(of: model.healthRequested, initial: true) { _, requested in
            guard requested else { return }
            model.healthShown()
            Task { @MainActor in
                _ = await waitForPanel(
                    shows: { popover?.shows() ?? true }, pause: { try? await Task.sleep(for: .milliseconds(50)) })
                showHealth(at: .top)
            }
        }
        // A click on a notification that names a tab asks the model for it
        // (R788). The tab is the presenter's, so only this view can set it;
        // the first check reads a request that came before the view, as for
        // Health. The change is a choice of the person, as a click on a tab,
        // so it goes through `pressTab`, which ends a held check result
        // (R810).
        .onChange(of: model.requestedTab, initial: true) { _, requested in
            guard let requested else { return }
            model.requestedTab = nil
            pressTab(requested, model: model, checks: checks, presenter: presenter)
        }
    }

    private var content: some View {
        // A held check result keeps the tab of the press, which the result
        // may have emptied, so the shown tab moved (R674); the list and the
        // pane show that tab until the result goes, and while the check
        // still runs (`panelTab`).
        let held = checks?.held
        let tab = panelTab(held: held, shown: presenter.shownTab, kept: model.keptTab)
        let groups = presenter.panelGroups(of: tab, held: held, presses: model.presses)
        let rows = groups.flatMap(\.ids)
        // While a held result draws, its row is the selection that the list
        // marks and the pane shows (R800); while the pane keeps the update
        // of a running check, the list marks no row.
        let selection = panelSelection(
            tab: tab, selected: model.selected[tab], held: held, state: presenter.screen.state, rows: rows,
            kept: presenter.panelKept(in: tab, model: model)?.row)
        let screen = presenter.screen
        return HStack(spacing: 0) {
            ListColumn(
                presenter: presenter, model: model, tab: tab, groups: groups, selection: selection, held: held,
                checks: checks, ignore: ignore, noCodeFolders: noCodeFolders, addFolders: showFolders,
                list: panelList(mode: model.mode, screen: screen, notice: notice != nil, rows: rows),
                offer: panelHeaderOffer(
                    state: screen.state, notice: notice != nil, ignoredCount: presenter.ignoredCount),
                update: update,
                installUpdate: installUpdate, scanNow: scanNow,
                menu: PanelMenuActions(
                    settings: { presentSettings(at: .top) }, ignored: model.showIgnored, quit: quit),
                now: now,
                footer: StatusZoneSlot(
                    teller: teller, dockerLaunch: dockerLaunch, chromeAccess: chromeAccess,
                    inputs: StatusInputs(
                        screen: screen, mode: model.mode, notice: notice != nil,
                        canLaunchDocker: dockerLaunch != nil && dockerApp != nil, canOpenChrome: chromeAccess != nil,
                        output: presenter.output, now: now),
                    canLearnMore: settings != nil, act: statusAct,
                    openHealth: {
                        // As "Learn more", the line opens Settings only when
                        // the panel has its navigation (stage 1, M17).
                        if settings != nil { showHealth(at: .top) }
                    })
            )
            .frame(width: PanelTheme.listWidth)
            Pane(
                presenter: presenter, model: model, tab: tab, rows: rows, selection: selection, held: held,
                now: now, exists: exists, claude: claudeApp, chooser: chooser, checks: checks, ignore: ignore,
                choose: { choice in
                    // A way out of an empty tab shows the updates of that
                    // tab, also when the list showed the Ignored list.
                    model.showUpdates()
                    pressTab(choice, model: model, checks: checks, presenter: presenter)
                }, notice: notice, noCodeFolders: noCodeFolders)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(PanelTheme.ink1)
        .foregroundStyle(PanelTheme.t1)
        .font(PanelTheme.font(.body))
        // Each new screen fits the selection of each tab to the rows that
        // the output lists (R799), in the order of the groups. The row of a
        // held result is drawn over the selection and is not settled on
        // (R810), so a held result that comes or goes changes no selection.
        .onChange(of: panelOutputRows(presenter), initial: true) { _, _ in
            settlePanel(model, presenter: presenter)
        }
    }

    /// statusAct does what the button of a message of the status zone says:
    /// it asks for notifications, launches the Docker.app that the panel
    /// found when it showed (R761), opens Full Disk Access (R766), or opens
    /// the Health tab at the part of the message. The app to open is that
    /// look-up of a fixed bundle ID, and the settings URL is a constant,
    /// never text of the feed or of a scan.
    private func statusAct(_ action: StatusAction) {
        switch action {
        case .notifications(let off): notificationsButton(off)
        case .launchDocker:
            if let dockerApp { dockerLaunch?.launch(app: dockerApp) }
        case .openSettings: chromeAccess?.openSettings()
        case .learnMore(let part): showHealth(at: part)
        case .undo:
            // The note of an Ignore never shows in the status zone; its
            // Undo is above the action bar (O6).
            break
        }
    }

    /// showFolders opens the Settings window on the Folders tab, for "Add
    /// folders…" of the no-code row. The tab is set first, so the window
    /// opens on it; it comes to the front as the popover's `showFolders`
    /// does (R765).
    private func showFolders() {
        settings?.tab = .folders
        openSettingsInFront()
    }

    /// showHealth opens the Settings window on the Health tab at `part`, for
    /// "Learn more" of a message and a click on the status line (stage 1,
    /// M17). The tab is set first, so the window opens on it and not on the
    /// tab that the person saw last. It is the popover's `showHealth`.
    private func showHealth(at part: HealthPart) {
        settings?.tab = .health
        presentSettings(at: part)
    }

    /// presentSettings opens the Settings window with its Health tab set to
    /// scroll to `part` (R676). "Settings…" of the more menu opens at the
    /// top, so a Health tab never opens where an earlier link left it.
    private func presentSettings(at part: HealthPart) {
        settings?.healthPart = part
        openSettingsInFront()
    }

    /// openSettingsInFront is the one way the panel opens the Settings
    /// window (R765). `SettingsFront` makes Flare a regular app while
    /// Settings is open and brings the window to the front on every open;
    /// the panel closes before the bring (`PopoverControl.closed`), so it
    /// does not cover the window. With no navigation (some tests) the window
    /// only opens.
    private func openSettingsInFront() {
        if let front = settings?.front {
            front.open(popover: popover, dismiss: { dismiss() }) { openSettings() }
        } else {
            openSettings()
        }
    }

    /// quit ends the app and acts on nothing on the Mac. An engine scan that
    /// runs at that moment is not stopped; it ends on its own.
    private func quit() {
        NSApplication.shared.terminate(nil)
    }
}

/// PanelCheckObserver draws its content again when the check controller
/// changes, because the panel's controller is optional and a property
/// wrapper cannot be. The root and the pane use it. PopoverView has its own
/// private copy, which goes with it in the delete task.
struct PanelCheckObserver<Content: View>: View {
    @ObservedObject var checks: CheckController
    @ViewBuilder let content: () -> Content

    var body: some View { content() }
}
