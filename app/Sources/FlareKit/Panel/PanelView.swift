import AppKit
import SwiftUI

// The two-part panel of the menu bar icon (plan of the two-part panel; the
// prototype of 2026-11-28). The list of updates is on the left and the fix of
// the selected update on the right; nothing ever replaces the list. It is the
// content of Flare's panel (`PopoverContent` in FlareApp.swift).

/// PanelView is everything that the menu bar icon opens in the two-part
/// panel.
public struct PanelView: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    let now: Date
    let scanNow: () -> Void
    let notice: String?
    let chooser: EditorChooser?
    /// Finds and orders the installed desktop agent apps, for "Open in
    /// <Agent>" in the action bar (R750, R760, R787), and remembers a pick
    /// from its menu. It asks Launch Services and Spotlight, so the panel asks
    /// it only when it shows or after a pick, never on a draw (`agentApps`).
    let agentChooser: AgentChooser?
    let teller: Teller?
    let notificationsButton: (NotificationsOff) -> Void
    /// What the tabs of Settings in the pane need from the app (R838); nil
    /// shows only the tabs that need nothing of it.
    let settings: SettingsParts?
    let ignore: IgnoreController?
    let networkIgnore: NetworkIgnoreController?
    let checks: CheckController?
    /// Finds Docker.app for "Launch Docker" (R761); asked only when the
    /// panel shows, as `findClaude`.
    let findDocker: (() -> URL?)?
    let dockerLaunch: DockerLaunch?
    let chromeAccess: ChromeAccessCheck?
    let update: String?
    /// Whether this build checks for updates (`UpdateModel.isOn`), so the
    /// more menu offers an update item only in a release build (R677).
    let updatesOn: Bool
    /// Whether the updater can start a check now (`UpdateModel.canCheck`).
    let canCheckForUpdates: Bool
    let installUpdate: () -> Void
    /// Called with true when the panel opens or the window becomes key, and
    /// false when the panel leaves, the window resigns key or closes, or the
    /// content moves out of its window (to the other surface or to none), so
    /// the notifier can leave out the banner of a summary while the person
    /// sees the list (R703, `panelDuties`).
    let panelOpen: (Bool) -> Void
    let noCodeFolders: Bool
    /// The number of code folders in the settings, or nil before a read of
    /// the settings that worked, for the "Checked" lines of the all clear
    /// list.
    let codeFolders: Int?
    /// Where the app keeps the reasons of the last scan (R592), for the fact
    /// "Why the last scan ran" of the status view; nil shows none.
    let reasonStore: (any ChoiceStore)?
    /// Moves the content to the other surface: "Keep open in a window" and
    /// "Back to the menu bar" of the more menu (`panelSurfaceItem`, O8). One
    /// action for both ways, so the item shows on both surfaces or on none;
    /// nil, as in the render tests and the walks, shows no item. The view
    /// calls it one turn after the action of the item, when the menu has
    /// ended its tracking.
    let moveSurface: ((PanelSurface) -> Void)?
    /// The surface that shows this content (`PanelSurface`): the width of
    /// the list and the hairline at the top follow it.
    @Environment(\.panelSurface) private var surface
    /// The file check of the open button of the action bar (openTarget,
    /// R736). A render test gives its own, because the apps of its output
    /// are not on the Mac that draws it.
    var exists: (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }
    /// Installed desktop agent apps as the last look-up ordered them. The
    /// panel keeps its views between opens, and the person can install or
    /// remove an agent app meanwhile, so the look-up runs each time the panel
    /// shows and after a pick from the menu.
    @State private var agentApps: [AgentApp] = []
    /// Docker.app as the last look-up found it, asked each time the panel
    /// shows for the reason of `agentApps`.
    @State private var dockerApp: URL?
    /// The search field has the focus (B9).
    @FocusState private var searchFocused: Bool
    /// The editor lists of the places of repos, kept while the panel shows
    /// and cleared at each open (`EditorLists`).
    @State private var editorLists = EditorLists()
    /// The open request of Return in the focused search field, which the
    /// action bar of its pane answers once (`PanelSubmit`), and the token of
    /// the last request.
    @State private var submit: PanelSubmit?
    @State private var submitTokens = 0

    /// Makes the panel. `model` is the selection of each tab and its gone
    /// result (R799), which the app keeps for its whole life (M14); the
    /// other parameters are the state and the actions of the app that the
    /// panel shows and runs.
    public init(
        presenter: Presenter, model: PanelModel, now: Date, scanNow: @escaping () -> Void,
        notice: String? = nil, chooser: EditorChooser? = nil, agentChooser: AgentChooser? = nil,
        teller: Teller? = nil, notificationsButton: @escaping (NotificationsOff) -> Void = { _ in },
        settings: SettingsParts? = nil, ignore: IgnoreController? = nil,
        networkIgnore: NetworkIgnoreController? = nil,
        checks: CheckController? = nil, findDocker: (() -> URL?)? = nil, dockerLaunch: DockerLaunch? = nil,
        chromeAccess: ChromeAccessCheck? = nil,
        update: String? = nil, updatesOn: Bool = false, canCheckForUpdates: Bool = false,
        installUpdate: @escaping () -> Void = {},
        panelOpen: @escaping (Bool) -> Void = { _ in }, noCodeFolders: Bool = false, codeFolders: Int? = nil,
        reasonStore: (any ChoiceStore)? = nil,
        moveSurface: ((PanelSurface) -> Void)? = nil
    ) {
        self.presenter = presenter
        self.model = model
        self.now = now
        self.scanNow = scanNow
        self.notice = notice
        self.chooser = chooser
        self.agentChooser = agentChooser
        self.teller = teller
        self.notificationsButton = notificationsButton
        self.settings = settings
        self.ignore = ignore
        self.networkIgnore = networkIgnore
        self.checks = checks
        self.findDocker = findDocker
        self.dockerLaunch = dockerLaunch
        self.chromeAccess = chromeAccess
        self.update = update
        self.updatesOn = updatesOn
        self.canCheckForUpdates = canCheckForUpdates
        self.installUpdate = installUpdate
        self.panelOpen = panelOpen
        self.noCodeFolders = noCodeFolders
        self.codeFolders = codeFolders
        self.reasonStore = reasonStore
        self.moveSurface = moveSurface
    }

    public var body: some View {
        // The controller is optional and a property wrapper cannot be, so a
        // small view observes it and draws the panel again when a result or
        // the held result changes. The panel leaving clears the results
        // (R674); onDisappear would not say it, because the panel keeps its
        // views between opens (R794). The leave also closes the search
        // (`leavePanel`). The window of "Keep open in a window" leaves only
        // when it closes; when it only resigns key, or the content moves out
        // of its window, the notifier is told and the state stays
        // (`panelDuties`).
        Group {
            if let checks {
                PanelCheckObserver(checks: checks) { content }
            } else {
                content
            }
        }
        .onPanelLeave(
            { leavePanel(model: model, checks: checks) },
            away: { panelOpen(false) },
            onEnter: {
                panelOpen(true)
                agentApps = agentChooser?.agents() ?? []
                dockerApp = findDocker?()
                editorLists.clear()
                // A show after "Open Settings" is the person's return from
                // System Settings, so the one check of the Mac area runs
                // here, never on a draw (R768). Only a shown output may
                // close the helper (R773): the screen shows an output in
                // the states where a gone result may show too.
                chromeAccess?.panelShown(
                    reasons: presenter.screen.notCheckedReasons, outputShown: panelShowsGone(presenter.screen.state))
                // An open keeps the selection (M14); a settle with the rows
                // of the last one changes nothing. A click on a notification
                // that opened the panel resolves here (M15).
                settleAndShow(model: model, checks: checks, presenter: presenter)
            })
        // A click on a notification that names a tab asks the model for it
        // (R788). The tab is the presenter's, so only this view can set it;
        // the first check reads a request that came before the view. The
        // change is a choice of the person, as a click on a tab, so it goes
        // through `pressTab`, which ends a held check result and closes the
        // status view (R810).
        .onChange(of: model.requestedTab, initial: true) { _, requested in
            guard let requested else { return }
            model.requestedTab = nil
            pressTab(requested, model: model, checks: checks, presenter: presenter)
        }
        // A click on a notification of one update asks the model for it
        // (M15). A panel that shows already and stays key gets no open and
        // no new rows, so the request itself starts the settle that resolves
        // it; the first check reads a request that came before the view.
        .onChange(of: model.clicked, initial: true) { _, clicked in
            guard clicked != nil else { return }
            settleAndShow(model: model, checks: checks, presenter: presenter)
        }
    }

    private var content: some View {
        // What the panel shows comes from one function (`panelSight`): the
        // list, the search, the tab that a held check result or a running
        // check keeps (R674, `panelTab`), the row that the list marks, the
        // pane and the key state of the root. The keys read the same sight at
        // a press, so a key acts on what the person sees.
        let held = checks?.held
        let sight = presenter.panelSight(
            model: model, held: held, notice: notice != nil, searchFocused: searchFocused)
        let screen = presenter.screen
        let perform: (PanelCommand) -> Void = { command in
            pressKey(
                command, sight: sight, model: model, checks: checks, presenter: presenter,
                effects: PanelKeyEffects(
                    focusSearch: { searchFocused = true }, scanNow: scanNow, quit: quit))
        }
        return HStack(spacing: 0) {
            // The slot decides the line of the status zone once and gives
            // it with the zone to the list column, so the no-code row takes
            // its height from the line that the zone draws under it.
            StatusZoneSlot(
                teller: teller, dockerLaunch: dockerLaunch, chromeAccess: chromeAccess,
                inputs: StatusInputs(
                    screen: screen, mode: model.mode, notice: notice != nil,
                    canLaunchDocker: dockerLaunch != nil && dockerApp != nil, canOpenChrome: chromeAccess != nil,
                    output: presenter.output, now: now),
                act: statusAct,
                // The line opens and closes the status view of the pane
                // (plan Task 11), and looks pressed while it shows.
                press: { pressStatusLine(model: model) }, status: model.status
            ) { line, zone in
                ListColumn(
                    presenter: presenter, model: model, sight: sight, held: held,
                    checks: checks, ignore: ignore, networkIgnore: networkIgnore,
                    noCodeFolders: noCodeFolders, codeFolders: codeFolders,
                    noCodeRowHeight: noCodeRowHeight(zone: line),
                    addFolders: { pressAddFolders(model: model) },
                    update: update,
                    installUpdate: installUpdate, scanNow: scanNow,
                    menu: PanelMenuActions(
                        settings: { pressSettingsItem(model: model) },
                        advisories: { pressAdvisories(model: model, checks: checks) },
                        networkView: { pressNetwork(model: model, checks: checks) },
                        ignored: model.showIgnored,
                        status: { pressStatusItem(model: model) },
                        surface: panelSurfaceItem(on: surface, canMove: moveSurface != nil),
                        move: { target in
                            // The move takes this hosting view out of its window,
                            // and "Back to the menu bar" closes that window. The
                            // action of a menu item runs while AppKit still ends
                            // the tracking of the menu, which gives the key state
                            // back to the window that opened the menu and ends
                            // the hover of the "…" button. So the move runs one
                            // turn of the main actor later, after the tracking
                            // ended. It is here, where the item gets its action,
                            // because the menu is this view's: every surface and
                            // every caller of `moveSurface` gets the same order.
                            Task { @MainActor in moveSurface?(target) }
                        },
                        update: panelUpdateItem(ready: update, isOn: updatesOn, canCheck: canCheckForUpdates),
                        checkUpdate: installUpdate, quit: quit),
                    now: now,
                    query: Binding(
                        get: { model.search?.query ?? "" },
                        set: { typeSearch($0, model: model, presenter: presenter) }),
                    searchFocused: $searchFocused,
                    toggleSearch: { pressSearchButton(sight: sight, model: model) },
                    key: perform,
                    submit: {
                        // The field sends a request only while it has the focus
                        // and the search shows; a new request drops the old one.
                        // The sight is made now, not taken from the last draw: a
                        // letter typed just before Return has changed the
                        // preview already, and the request must name it.
                        submitTokens += 1
                        let pressed = presenter.panelSight(
                            model: model, held: checks?.held, notice: notice != nil, searchFocused: searchFocused)
                        submit = panelSubmitRequest(sight: pressed, token: submitTokens)
                    },
                    footer: zone)
            }
            .frame(width: surface.listWidth)
            Pane(
                presenter: presenter, model: model, sight: sight.pane,
                now: now, exists: exists, agents: agentApps,
                pickAgent: { agent in
                    agentChooser?.remember(agent)
                    agentApps = agentChooser?.agents() ?? [agent]
                },
                chooser: chooser, checks: checks, ignore: ignore, networkIgnore: networkIgnore,
                choose: { choice in
                    // A way out of an empty tab shows the updates of that
                    // tab, also when the list showed the Ignored list
                    // (`pressTab`).
                    pressTab(choice, model: model, checks: checks, presenter: presenter)
                }, notice: notice, noCodeFolders: noCodeFolders, keys: sight.keys, submit: submit,
                answered: { token in if submit?.token == token { submit = nil } },
                editorLists: $editorLists, scanNow: scanNow, reasonStore: reasonStore, settings: settings)
        }
        // The keys of the list and of the app; the action bar and the note
        // of an Ignore hold their own (`PanelCommand.owner`).
        .background {
            KeyButtons(owner: .root, state: sight.keys, perform: perform)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Theme.ink1)
        // The window has the hairline of the prototype's title row under
        // its title bar, across both columns. It is an overlay, so it moves
        // no column; the top point of each column that it covers holds no
        // word and no control, only the ground and the glow of the corner.
        .overlay(alignment: .top) {
            if surface.drawsTopHairline {
                Rectangle().fill(Theme.line).frame(height: 1).allowsHitTesting(false)
            }
        }
        .foregroundStyle(Theme.t1)
        .font(Theme.font(.body))
        // Each new screen fits the selection of each tab to the rows that
        // the output lists (R799), in the order of the groups. The row of a
        // held result is drawn over the selection and is not settled on
        // (R810), so a held result that comes or goes changes no selection.
        // A click on a notification that waited for the first output
        // resolves here (M15).
        .onChange(of: panelOutputRows(presenter), initial: true) { _, _ in
            settleAndShow(model: model, checks: checks, presenter: presenter)
        }
        // Advisories and Network items can change on a scan even when update
        // rows stay the same.
        .onChange(of: presenter.advisoryKeys, initial: true) { _, _ in
            settleAndShow(model: model, checks: checks, presenter: presenter)
        }
        .onChange(of: presenter.networkKeys, initial: true) { _, _ in
            settleAndShow(model: model, checks: checks, presenter: presenter)
        }
        // A click that waits for the results of a scan resolves when the
        // screen comes to show them, also when no row changes (an all clear
        // output after a first scan or an engine that needed an update);
        // else it would act much later, at an open or at a scan that changes
        // the rows. The value is the gate of `settleAndShow` itself.
        .onChange(of: panelShowsGone(presenter.screen.state)) { _, _ in
            settleAndShow(model: model, checks: checks, presenter: presenter)
        }
        // A search that closes gives the focus back, so the tab keys and
        // the ⌘ keys of the bar are not left off when the focus state does
        // not reset as the field leaves the view tree (B9).
        .onChange(of: sight.searchShows) { _, shows in
            if !shows {
                searchFocused = false
                submit = nil
            }
        }
        // A request that no bar answered goes when the pane shows another
        // update or gone result (`panelSubmitKey`), so it never acts when the
        // person comes back to its pane.
        .onChange(of: panelSubmitKey(sight.pane)) { _, key in
            submit = panelSubmitKept(submit, key: key)
        }
    }

    /// statusAct does what the button of a message of the status zone says:
    /// it asks for notifications, launches the Docker.app that the panel
    /// found when it showed (R761), opens Full Disk Access (R766), or opens
    /// the status view at the part of the message, or closes it when that
    /// part shows (`pressLearnMore`). The app to open is that
    /// look-up of a fixed bundle ID, and the settings URL is a constant,
    /// never text of the feed or of a scan.
    private func statusAct(_ action: StatusAction) {
        switch action {
        case .notifications(let off): notificationsButton(off)
        case .launchDocker:
            if let dockerApp { dockerLaunch?.launch(app: dockerApp) }
        case .openSettings: chromeAccess?.openSettings()
        case .learnMore(let part): pressLearnMore(part, model: model, presenter: presenter)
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
/// wrapper cannot be. The root and the pane use it.
struct PanelCheckObserver<Content: View>: View {
    @ObservedObject var checks: CheckController
    @ViewBuilder let content: () -> Content

    var body: some View { content() }
}
