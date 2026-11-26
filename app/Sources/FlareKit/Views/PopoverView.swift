import AppKit
import SwiftUI

// The popover of the menu bar icon (app stages design, section 4, stage 1;
// board D; popover redesign, spec 3; redesign proposal 5.2). Top to bottom:
// the header with the time of the last scan, the "Scan now" arrow and the gear menu,
// the tabs Urgent, High and Low, the progress line of the Urgent tab when
// it has news, the card of the shown tab (or its calm block), "Then" with
// the 3 things after the card, and one line at the bottom with the most
// serious message (R693). "Details" opens the detail of the card's thing,
// and the link under "Then" opens the list of the tab, inside the popover;
// a detail opens the list of all the flaws of its thing. The keys of
// proposal 4.4 are hidden buttons (PopoverCommand, R692).
// Navigation is a plain stack of routes and not a NavigationStack, because
// the popover's panel has no navigation bar, and ImageRenderer draws a
// NavigationStack blank in the render tests. The stack lives in a
// PopoverRouter that the app owns, so code outside the view can open a view.

/// checkedAgo gives the age of the last scan in words for the header. The
/// words are written here and not by RelativeDateTimeFormatter, because that
/// formatter's words change with the language of the Mac, and the render
/// tests must give the same picture on every Mac. A time in the future (a
/// clock that moved back) reads as "just now".
func checkedAgo(_ date: Date, now: Date) -> String {
    let seconds = now.timeIntervalSince(date)
    let minutes = Int(seconds / 60)
    let hours = minutes / 60
    let days = hours / 24
    switch true {
    case minutes < 1: return "just now"
    case hours < 1: return "\(minutes) min ago"
    case hours == 1: return "1 hour ago"
    case days < 1: return "\(hours) hours ago"
    case days == 1: return "yesterday"
    default: return "\(days) days ago"
    }
}

/// firstScanMessage gives the main text before the first result: the title
/// and an optional second line. It says "first" only when the engine said
/// that no scan has finished on this Mac (`screen.noSavedScan`, ruling
/// R170); otherwise Flare does not know, and the text leaves the word out.
/// After a scan that failed or met the lock, "checking" is no longer true,
/// so the text says that the scan could not finish (ruling R135). It names
/// no retry time, because a failed scan and a locked scan retry at
/// different times; the bottom line holds the error, and the Health tab its
/// exact text. The line names the arrow and not "Scan now", because in the
/// main view "Scan now" is an arrow with no words (R713).
func firstScanMessage(_ screen: Screen) -> (title: String, line: String?) {
    if screen.footerError != nil {
        let title = screen.noSavedScan ? "Flare could not finish its first scan." : "Flare could not finish its scan."
        return (title, "Click the arrow at the top, or Flare tries again later.")
    }
    return (screen.noSavedScan ? "Flare is checking your Mac for the first time." : "Flare is checking your Mac.", nil)
}

/// firstScanTileTurns says whether the ring of the first-scan block turns:
/// only while a scan runs and has not failed, because after a failed scan the
/// block says that Flare could not finish and no work runs (`footerError` is
/// also set while a retry runs, so the tile stays still then). With Reduce
/// motion the tile keeps the still magnifying glass (R784).
func firstScanTileTurns(_ screen: Screen, reduceMotion: Bool) -> Bool {
    screen.scanning && screen.footerError == nil && !reduceMotion
}

/// PopoverView is everything that the menu bar icon opens.
public struct PopoverView: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var router: PopoverRouter
    let now: Date
    let scanNow: () -> Void
    let notice: String?
    let chooser: EditorChooser?
    /// Finds Claude Desktop, for "Open in Claude" on a card with a prompt
    /// whose link can name its ID and folder (rulings R750, R760 and R787);
    /// nil, or a nil answer, keeps "Copy prompt", as does a card whose link
    /// cannot name them (cardEndButton). The app gives the real look-up
    /// (SystemClaudeDesktop), which asks Launch Services, so the popover asks
    /// it only when the panel shows (claudeApp), never on a draw.
    let findClaude: (() -> EditorApp?)?
    let teller: Teller?
    let notificationsButton: (NotificationsOff) -> Void
    let settings: SettingsNavigation?
    let ignore: IgnoreController?
    let checks: CheckController?
    /// Finds Docker.app (`DockerLaunch.bundleID`), for "Launch Docker" on
    /// the line "Docker was not running" (R761). Like `findClaude`, it asks
    /// Launch Services, so the popover asks it only when the panel shows,
    /// never on a draw.
    let findDocker: (() -> URL?)?
    /// Opens Docker.app and checks the images when Docker answers; nil
    /// keeps "Learn more" on the Docker line.
    let dockerLaunch: DockerLaunch?
    /// Opens Full Disk Access and checks the Mac area the next time the
    /// panel shows; nil keeps "Learn more" on the Chrome note (R766).
    let chromeAccess: ChromeAccessCheck?
    /// The version of a ready update of Flare (`UpdateModel.ready`), or nil.
    /// A local build has no updater, so it always gives none (R677).
    let update: String?
    /// Installs the ready update.
    let installUpdate: () -> Void
    /// Called with true when the popover opens and false when it leaves, so
    /// the notifier can leave out the banner of a summary while the popover
    /// shows it (ruling R703).
    let panelOpen: (Bool) -> Void
    /// True when the main view ends with the quiet row "Flare checks no
    /// code yet." (showsNoCodeRow, welcome design section 8). The app gives
    /// it from the folders that the engine stores.
    let noCodeFolders: Bool
    /// The popover's panel as the app sees it (`MenuBarController`), or nil
    /// in tests. An open of Settings closes it before the bring (R765), and
    /// a click on "Flare cannot see" waits until it shows before it opens
    /// Settings.
    let popover: (any PopoverControl)?
    /// The file check of the card's open button (openTarget, R736). The
    /// site pictures give their own, because the apps of their outputs are
    /// not on the Mac that draws them.
    var exists: (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }
    /// Opens the window of the app's Settings scene (ruling R193).
    @Environment(\.openSettings) private var openSettings
    /// SwiftUI's dismiss. It closed the MenuBarExtra window that held this
    /// view before R794 (R765). Flare's own panel is outside every scene, so
    /// it may do nothing there; `popover` closes that panel.
    @Environment(\.dismiss) private var dismiss
    /// With Reduce motion on, a view that opens fades and does not slide
    /// (proposal 4.5).
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// Claude Desktop as the last look-up found it. The look-up runs each
    /// time the panel shows (onEnter of onPanelLeave, which also runs at the
    /// first appear), because the panel keeps its views between opens
    /// and the person can install or remove Claude Desktop meanwhile. Launch
    /// Services answers it, and can still find a copy that the person moved
    /// out of the Applications folder (to the Desktop or the Trash); the card
    /// then offers "Open in Claude" for that copy, as the editor list does.
    @State private var claudeApp: EditorApp?
    /// Docker.app as the last look-up found it, asked each time the panel
    /// shows for the reason of `claudeApp`. A Mac with Colima or another
    /// Docker has none, and its Docker line keeps "Learn more" (R761).
    @State private var dockerApp: URL?

    /// Makes the popover. `router` holds the views opened on top of the
    /// main view. `now` is the time that the header counts the age of the
    /// last scan from; the app gives the real time, a test a fixed one.
    /// `scanNow` starts a scan. With a `notice`, the popover shows only
    /// that sentence and no "Scan now", because no scan can run (for example
    /// when the engine is missing from the app bundle). `chooser` makes the
    /// editor list of a repo in its detail view, and `findClaude` finds Claude
    /// Desktop for "Open in Claude" on a card with a prompt whose link can
    /// name its ID and folder (rulings R750, R760 and R787; none keeps "Copy
    /// prompt", and so does a card whose link cannot name them). When the
    /// permission of `teller` is not `allowed`, the main view says that
    /// notifications are off, and its button calls `notificationsButton`
    /// with the line that the person saw. No teller shows no line, for the
    /// tests that are not about it. `settings` is the tab of the Settings
    /// window: with it, the
    /// bottom line has a "Learn more" link that opens the Health tab (ruling
    /// R193); with none, it has no link. `ignore` runs Ignore and Undo and
    /// gives the note of the bottom line; with none, the card has no Ignore
    /// button, for the tests that are not about it. `checks` runs "Check again"
    /// and holds its results; with none, no view has the button.
    /// `findDocker` finds Docker.app and `dockerLaunch` launches it, for
    /// "Launch Docker" on the Docker line; with either missing, that line
    /// keeps "Learn more" (R761). `chromeAccess` opens Full Disk Access
    /// for "Open Settings" on the Chrome note and checks the Mac area the
    /// next time the panel shows; with none, that note keeps "Learn more"
    /// (R766). `update` is
    /// the version of a ready update, which the update line of the main view
    /// and the gear menu offer, and `installUpdate` installs it. `panelOpen` is told when the
    /// popover opens and when it leaves. With `noCodeFolders`, the main view
    /// ends with the quiet row that opens the Folders tab, and the all clear
    /// block speaks of the Mac only.
    /// `popover` is the popover's panel, which an open of Settings closes.
    public init(
        presenter: Presenter, router: PopoverRouter, now: Date, scanNow: @escaping () -> Void,
        notice: String? = nil, chooser: EditorChooser? = nil, findClaude: (() -> EditorApp?)? = nil,
        teller: Teller? = nil, notificationsButton: @escaping (NotificationsOff) -> Void = { _ in },
        settings: SettingsNavigation? = nil, ignore: IgnoreController? = nil,
        checks: CheckController? = nil, findDocker: (() -> URL?)? = nil, dockerLaunch: DockerLaunch? = nil,
        chromeAccess: ChromeAccessCheck? = nil,
        update: String? = nil, installUpdate: @escaping () -> Void = {},
        panelOpen: @escaping (Bool) -> Void = { _ in }, noCodeFolders: Bool = false,
        popover: (any PopoverControl)? = nil
    ) {
        self.popover = popover
        self.presenter = presenter
        self.router = router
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
    }

    public var body: some View {
        // The controller is optional and a property wrapper cannot be, so a
        // small view observes it and draws the popover again when a result
        // or the held card changes. The panel leaving clears the results
        // (R674); onDisappear would not say it, because the popover's panel
        // keeps its views between opens.
        Group {
            if let checks {
                CheckObserver(checks: checks) { content }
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
                // close the helper: the first scan and an engine that needs
                // an update give empty reasons that prove nothing (R773).
                chromeAccess?.panelShown(
                    reasons: presenter.screen.notCheckedReasons,
                    outputShown: presenter.screen.state == .allClear || presenter.screen.state == .things)
            })
        // A click on "Flare cannot see" asks the router for the Health tab,
        // and only a view can open the Settings window. The popover that the
        // click opens may be made after the request, so the first check
        // reads it too (ruling R703). The open waits until the panel shows,
        // at most about 1 second, so that it closes the popover; else the
        // popover would open later on top of Settings (R765).
        .onChange(of: router.healthRequested, initial: true) { _, requested in
            guard requested else { return }
            router.healthShown()
            Task { @MainActor in
                _ = await waitForPanel(
                    shows: { popover?.shows() ?? true }, pause: { try? await Task.sleep(for: .milliseconds(50)) })
                showHealth(at: .top)
            }
        }
        // A click on a notification that names a tab asks the router for it
        // (ruling R788). The tab is the presenter's, so only this view can
        // set it; the first check reads a request that came before the view,
        // as for Health. The change counts as the person's choice, as a
        // click on the tab bar does, and it ends a held check in the same way.
        .onChange(of: router.requestedTab, initial: true) { _, requested in
            guard let requested else { return }
            router.requestedTab = nil
            checks?.dismissHeld()
            presenter.chooseTab(requested)
        }
    }

    private var content: some View {
        VStack(alignment: .leading, spacing: 0) {
            // The leaving view and the view that opens overlap at the top for
            // the 150 ms of the change, so the popover is never as tall as
            // both at once, and the panel that fits its content does not
            // jump by a whole view (R663, R665). The animation follows the
            // route only, so a new tab, a note or a scan state never slides.
            ZStack(alignment: .top) {
                route
                    .id(router.stack.last)
                    .transition(routeTransition)
            }
            .clipped()
            .animation(.easeOut(duration: 0.15), value: router.stack)
            // One line at the bottom, in every view, with the most serious
            // message (R693). The note of an Ignore takes it in every view:
            // an Undo is still in reach when the Ignore emptied the main view
            // into the all-clear view, and a failed Show again of the ignored
            // list says why where it was pressed (R550).
            // The Docker line offers "Launch Docker" only when the popover
            // found Docker.app and can launch it, and no button while a
            // launch waits (R761). The Chrome note offers "Open Settings"
            // only with a controller, and no button while its check runs
            // (R766).
            DockerStartReader(launch: dockerLaunch) { starting in
                ChromeAccessReader(access: chromeAccess) { checking in
                    BottomLineSlot(
                        ignore: ignore, teller: teller,
                        inputs: BottomLineInputs(
                            screen: presenter.screen, mainView: router.stack.isEmpty,
                            notice: notice != nil,
                            docker: DockerStart.of(
                                canLaunch: dockerLaunch != nil && dockerApp != nil, starting: starting),
                            chrome: ChromeAccess.of(canOpen: chromeAccess != nil, checking: checking)),
                        undo: undo, action: bottomLineAction,
                        learnMore: settings == nil ? nil : { showHealth(at: $0) })
                }
            }
        }
        // The keys of the popover (proposal 4.4, R692) are hidden buttons, as
        // the ⌘Q button was: a shortcut of a hidden button works while the
        // popover's window is key, and a disabled one leaves its key to the
        // system, as before, so Esc on the main view does what it did. The
        // visible buttons show only in some views, and a key works in every
        // view where its command makes sense.
        .background { keyButtons }
        .frame(width: popoverWidth)
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
    }

    /// The transition of a view that opens over the main view: it slides in
    /// from the trailing edge, or fades with Reduce motion on (proposal
    /// 4.5), and fades when it leaves. A view that shows again after Back
    /// fades, so Back never looks like a new view that opens (ruling of the
    /// Task 3 review). The main view fades in and out.
    private var routeTransition: AnyTransition {
        guard !router.stack.isEmpty else { return .opacity }
        switch RouteMotion.of(reduceMotion: reduceMotion, opened: router.lastChangeOpened) {
        case .slide: return .asymmetric(insertion: .move(edge: .trailing), removal: .opacity)
        case .fade: return .opacity
        }
    }

    /// bottomLineAction does what the button of the bottom line says: it
    /// asks for notifications, launches Docker.app
    /// that the panel found when it showed (R761), or opens Full Disk Access
    /// (R766). The app to open is that look-up of a fixed bundle ID, and the
    /// settings URL is a constant, never text of the feed or of a scan.
    private func bottomLineAction(_ message: BottomMessage) {
        switch message {
        case .notificationsOff(let line): notificationsButton(line)
        case .dockerOff(.launch):
            if let dockerApp { dockerLaunch?.launch(app: dockerApp) }
        case .notChecked(_, _, .openSettings): chromeAccess?.openSettings()
        case .ignored, .error, .data, .dockerOff, .notChecked: break
        }
    }

    /// The view that the route stack names: the main view, a list or a
    /// detail.
    @ViewBuilder private var route: some View {
        VStack(alignment: .leading, spacing: 0) {
            switch router.stack.last {
            case nil:
                main
            case .list(let tab):
                listView(tab)
            case .detail(let id):
                if let group = presenter.dockerGroup(id) {
                    dockerGroupView(group)
                } else if presenter.thing(id)?.kind == dockerGroupKind {
                    // Every entry is ignored or put aside: the group is not
                    // gone, and "Show again" is in the Ignored list.
                    header(back: true, title: "Docker images")
                    MessageBlock(
                        symbol: "checkmark", title: "No Docker entry is left to show",
                        line: "Entries that you ignored are in the Ignored list.")
                } else if let thing = presenter.thing(id) {
                    // The detail view scrolls its lower part itself and keeps
                    // its top in place.
                    DetailView(
                        thing: thing, sentence: presenter.sentence(for:), back: { router.stack.removeLast() },
                        showFlaws: { router.stack.append(.flaws(id)) }, chooser: chooser,
                        checkAgain: checkAgain(thing), check: checks?.state(for: thing.id))
                } else {
                    gone(id)
                }
            case .flaws(let id):
                if let thing = presenter.thing(id) {
                    header(back: true, title: "Flaws", count: thing.flawList.count)
                    Rule()
                    CappedScroll(maxHeight: Self.maxScrollHeight) {
                        FlawListView(thing: thing)
                    }
                } else {
                    gone(id)
                }
            case .ignored:
                ignoredView
            }
        }
        .background(Theme.surface)
    }

    // MARK: Keys

    /// The hidden buttons of the keys. Each is off where its command would
    /// act on something that the person does not see (PopoverCommand).
    @ViewBuilder private var keyButtons: some View {
        let state = keyState
        ForEach(PopoverCommand.allCases, id: \.self) { command in
            Button(command.words) { perform(command) }
                .keyboardShortcut(command.key, modifiers: command.modifiers)
                .disabled(!command.isEnabled(state))
                .opacity(0)
                .frame(width: 0, height: 0)
                .accessibilityHidden(true)
        }
    }

    /// keyState is what the keys depend on now.
    private var keyState: PopoverKeyState {
        PopoverKeyState(
            route: router.stack.last, hasCard: keyCard != nil, scanning: presenter.screen.scanning,
            notice: notice != nil)
    }

    /// keyCard is the card that Return acts on: the card that the main view
    /// draws (mainCard, the held card first), with its main button, which
    /// Return presses: "Details", or "Next" on a card that a check ended
    /// (ruling of the Task 3 review).
    private var keyCard: (thing: Thing, main: CardMainButton)? {
        guard notice == nil else { return nil }
        let state = presenter.screen.state
        let held = checks?.held
        let current: Thing.ID?
        switch state {
        case .things: current = presenter.stepper(for: presenter.shownTab).current
        case .allClear where drawsHeldCard(state: state, held: held): current = nil
        default: return nil
        }
        guard let card = mainCard(held: held, stepperCurrent: current, thing: presenter.thing) else { return nil }
        return (card.thing, .of(cardContext(card.thing).check))
    }

    /// perform runs the command of a key.
    private func perform(_ command: PopoverCommand) {
        switch command {
        case .scanNow: scanNow()
        case .settings: showSettings()
        case .quit: quit()
        case .openCard:
            switch keyCard?.main {
            case .details?: if let card = keyCard { openCardDetails(card.thing.id) }
            case .next?: checks?.dismissHeld()
            case nil: break
            }
        case .back:
            if !router.stack.isEmpty { router.stack.removeLast() }
        }
    }

    /// openCardDetails opens the view of "Details" on the card. The Docker
    /// group view starts again with the entry of the card open and no result
    /// (R697, controller ruling 1); Back from an entry keeps its state.
    private func openCardDetails(_ id: Thing.ID) {
        if presenter.thing(id)?.kind == dockerGroupKind {
            router.docker = DockerViewState()
        }
        router.stack.append(.detail(id))
    }

    /// cardContext gives the Docker group of a card's thing and the check
    /// result that the card shows. The state of a held card is keyed by the
    /// thing that was checked; a group card that runs a check is keyed by
    /// its main entry, as the controller keys it.
    private func cardContext(_ thing: Thing) -> (group: ShownDockerGroup?, check: CheckState?) {
        let group = presenter.dockerGroup(thing.id)
        let held = checks?.held
        let stateID = held?.snapshot.id ?? group?.main.id ?? thing.id
        return (group, shownCheck(checks?.state(for: stateID), held: held != nil))
    }

    /// The view of a detail or a flaw list whose thing a new scan no longer
    /// has. Back still works. A check that ended for this thing says why it
    /// is gone: it is fixed, or it left the list with no proof (R674). Else
    /// `goneResult` decides from the output (R734): a done row says "Fixed"
    /// with "Next", an ignored thing offers "Show again", and any other gone
    /// thing says that Flare has no proof, with "Check again" when the app
    /// kept the thing as it was shown.
    @ViewBuilder private func gone(_ id: Thing.ID) -> some View {
        header(back: true, title: "Flare")
        let shown = presenter.lastShown(id)
        let askedBack = Set(presenter.pendingIgnores.filter(\.state.asksBack).map(\.thingID))
        switch goneResult(
            id: id, shown: shown, output: presenter.output, askedBack: askedBack, check: checks?.state(for: id),
            checkDecidedAt: checks?.decidedAt(for: id))
        {
        case .checkFixed(let name):
            FixedLine(name: name, imagesLeft: nil, nextThing: nil)
                .padding(16)
        case .checkLeftList(let name):
            CheckNoteLine(words: CheckWords.leftList(name))
                .padding(16)
        case .fixed(let name, let count, let doneAt, let tab):
            // "Next" opens the thing that the card of the tab shows now: the
            // fixed thing left the tab, so that is the one the card's own
            // "Next" after a check would show.
            let next = presenter.stepper(for: tab).current
            FixedLine(
                name: name, line: CheckWords.fixedCount(count, ago: doneAt.map { checkedAgo($0, now: now) }),
                imagesLeft: nil, nextThing: next.map { next in { router.next(next, after: id) } }
            )
            .padding(16)
        case .ignored(let name, let item, let askedBack):
            goneIgnored(name: name, item: item, askedBack: askedBack)
        case .noProof(let name, let checkable, let check):
            goneNoProof(name: name, shown: checkable ? shown : nil, check: check)
        }
    }

    /// The gone view of an ignored thing, with "Show again" as the Ignored
    /// list has it (R547, R552). After the press the thing leaves that list,
    /// and the line says that the next scan brings it back.
    @ViewBuilder private func goneIgnored(name: String, item: IgnoredThing, askedBack: Bool) -> some View {
        MessageBlock(
            symbol: "eye.slash", title: CheckWords.ignored(name),
            line: askedBack ? CheckWords.showsAgainAfterScan : nil, tint: Theme.muted)
        if !askedBack, let showAgain = showAgainAction {
            Button(CheckWords.showAgain) {
                showAgain(
                    IgnoredRow(
                        id: item.id, name: item.name, kind: item.kind, location: item.location, when: item.when,
                        byAgent: item.byAgent, pending: false))
            }
            .buttonStyle(FlareButtonStyle(.neutral))
            .help("Stop ignoring this item")
            .padding(.horizontal, 16)
            .padding(.top, -8)
            .padding(.bottom, 16)
        }
    }

    /// The gone view of a thing with no proof of a fix: never the word
    /// "fixed" (hide-only-on-evidence). `shown` is the thing as it was shown
    /// when the app can check it again; the check runs as from the detail
    /// view, against that thing and the time of the output that showed it.
    @ViewBuilder private func goneNoProof(name: String, shown: ShownThing?, check: CheckState?) -> some View {
        MessageBlock(
            symbol: "questionmark", title: CheckWords.notOnList(name), line: CheckWords.noProof, tint: Theme.muted)
        if let shown, let checks {
            VStack(alignment: .leading, spacing: 10) {
                Button(CheckWords.checkAgain) {
                    Task { await checks.check(shown.thing, shownAt: shown.shownAt, tab: nil, group: nil, after: { nil }) }
                }
                .buttonStyle(FlareButtonStyle(.neutral))
                .disabled(check?.isChecking == true)
                if let check {
                    CheckResultView(state: check, thing: shown.thing)
                }
            }
            .padding(.horizontal, 16)
            .padding(.top, -8)
            .padding(.bottom, 16)
        }
    }

    /// checkAgain gives the press of "Check again" for a thing of the detail
    /// view, or nil with no controller. `shownAt` is the time of the part of
    /// the output that showed the thing (R674).
    private func checkAgain(_ thing: Thing) -> (() -> Void)? {
        guard let checks else { return nil }
        return {
            let shownAt = presenter.output?.partTime(of: thing.kind) ?? .distantPast
            Task { await checks.check(thing, shownAt: shownAt, tab: nil, group: nil, after: { nil }) }
        }
    }

    // MARK: Main view

    @ViewBuilder private var main: some View {
        header(back: false, title: "Flare")
        // A ready update shows in every state of the main view, so no
        // message hides it (R791).
        if let update {
            UpdateLine(version: update, update: installUpdate)
        }
        if let notice {
            MessageBlock(symbol: "exclamationmark.triangle", title: notice, line: nil, tint: Theme.urgent)
        } else {
            switch presenter.screen.state {
            case .firstScan:
                let message = firstScanMessage(presenter.screen)
                MessageBlock(
                    symbol: "magnifyingglass", title: message.title, line: message.line,
                    busy: firstScanTileTurns(presenter.screen, reduceMotion: reduceMotion))
            case .needsUpdate:
                MessageBlock(
                    symbol: "arrow.down.circle", title: "Flare needs an update",
                    line: "This app cannot read the results of its engine.")
            case .allClear:
                // A fix can empty the whole list while the check holds its
                // card: the card stays above the all clear view until the
                // person goes on (R674).
                if let held = checks?.held, drawsHeldCard(state: .allClear, held: held) {
                    progressLine(held.tab)
                    if let card = mainCard(held: held, stepperCurrent: nil, thing: presenter.thing) {
                        mainCardView(card, tab: held.tab)
                    }
                }
                AllClearView(
                    ignoredCount: presenter.ignoredCount, openIgnored: openIgnored, noCodeFolders: noCodeFolders)
                noCodeRow
            case .things:
                things
                noCodeRow
            }
        }
    }

    /// noCodeRow ends the main view while no code folder is chosen, in
    /// every tab and under the all clear block, so no message of the bottom
    /// line can hide it (welcome design, section 8). It is drawn only in the
    /// two cases that list results, so it never shows over the block of the
    /// first scan or of a notice.
    @ViewBuilder private var noCodeRow: some View {
        if noCodeFolders {
            NoCodeFoldersRow(add: showFolders)
        }
    }

    @ViewBuilder private var things: some View {
        // A held card keeps the tab of the press, which the result may have
        // emptied, so the shown tab moved (R674).
        let tab = cardTab(held: checks?.held, shown: presenter.shownTab)
        let tabs = presenter.screen.tabs
        TabBar(tabs: tabs, shown: tab, choose: { checks?.dismissHeld(); presenter.chooseTab($0) })
        progressLine(tab)
        let stepper = presenter.stepper(for: presenter.shownTab)
        // The card that a check holds stays whatever tab or step the new
        // output gives, until the person goes on (R674).
        if let card = mainCard(held: checks?.held, stepperCurrent: stepper.current, thing: presenter.thing) {
            mainCardView(card, tab: tab)
            let window = presenter.cardWindow
            let then = window.then.compactMap(presenter.thing)
            ThenList(
                things: then, linkWords: thenLinkWords(moreAfter: window.moreAfter),
                select: { checks?.dismissHeld(); presenter.showOnCard($0) },
                openList: { checks?.dismissHeld(); router.stack.append(.list(tab)) },
                groups: presenter.dockerGroups(of: then))
        } else {
            let link = emptyTabLink(from: tab, tabs: tabs)
            EmptyTabBlock(
                tab: tab, link: link.map { ($0, tabs[$0]?.count ?? 0) }, ignoredCount: presenter.ignoredCount,
                choose: { checks?.dismissHeld(); presenter.chooseTab($0) }, openIgnored: openIgnored)
        }
    }

    /// progressLine shows "N of M fixed" on the Urgent tab. The engine
    /// counts progress only for its Today things, so the line shows on the
    /// Urgent tab alone (spec 3.3, ruling R548), and only when it has news
    /// (showsProgress, R694).
    @ViewBuilder private func progressLine(_ tab: UrgencyTab) -> some View {
        if tab == .urgent, let progress = presenter.progress, showsProgress(progress) {
            UrgentProgressLine(progress: progress)
        }
    }

    /// mainCardView draws the card of the main view: the held card or the
    /// stepper's card. `tab` names its label: the tab of the press for a held
    /// card, else the shown tab.
    @ViewBuilder private func mainCardView(_ card: (thing: Thing, outcome: CheckOutcome?), tab: UrgencyTab) -> some View {
        // The label counts in the tab that it names.
        let stepper = presenter.stepper(for: presenter.shownTab)
        let labelIndex = presenter.stepper(for: tab).index
        let thing = card.thing
        let context = cardContext(thing)
        let group = context.group
        // The steps move the card of the shown tab only; they make no
        // tab choice, because the person did not choose one.
        NextUpCard(
            thing: thing, label: cardLabel(tab: tab, index: labelIndex, isGroup: isDockerCard(thing)),
            stepper: stepper,
            step: { direction in
                // The card of a result that keeps its thing in the list
                // is the stepper's card, so the step moves on from it. A
                // fixed card and one that left the list are not: the
                // stepper already shows the next thing, so the step only
                // lets go. The code tells them by the held ID, which is
                // the stepper's card only for the first kind.
                let heldCard = checks?.held
                checks?.dismissHeld()
                if heldCard == nil || heldCard?.id == stepper.current { presenter.stepCard(direction) }
            },
            open: { openCardDetails(thing.id) },
            ignore: ignore.map { controller in
                {
                    // An Ignore moves the card on (R547), so a held card
                    // lets go.
                    checks?.dismissHeld()
                    Task { await controller.ignore(thing) }
                }
            },
            group: group, check: context.check,
            checkAgain: checks.map { checks in
                {
                    let shownAt = presenter.output?.partTime(of: (group?.main ?? thing).kind) ?? .distantPast
                    Task {
                        await checks.check(
                            thing, shownAt: shownAt, tab: tab, group: group,
                            after: { presenter.dockerGroup(thing.id) })
                    }
                }
            },
            nextThing: checks.map { checks in { checks.dismissHeld() } }, exists: exists, claude: claudeApp)
    }

    /// openIgnored opens the list of the ignored things of every tab (ruling
    /// R549).
    private func openIgnored() {
        router.stack.append(.ignored)
    }

    /// undo takes back the ignore that the note names. When its thing is
    /// back in the shown tab, the card shows it again, because the person
    /// undid the ignore of the thing on the card: a stepped card would else
    /// stay on the thing that took its place (R550). A thing of
    /// another tab does not move the person there, since showOnCard would
    /// then record a tab choice that the person did not make.
    private func undo(_ id: Thing.ID) {
        guard let ignore else { return }
        Task {
            await ignore.undo(id)
            if presenter.screen.tabs[presenter.shownTab]?.contains(id) == true {
                presenter.showOnCard(id)
            }
        }
    }

    // MARK: Lists

    private func listView(_ tab: UrgencyTab) -> some View {
        let ids = presenter.screen.tabs[tab] ?? []
        let things = ids.compactMap(presenter.thing)
        return VStack(alignment: .leading, spacing: 0) {
            header(back: true, title: tab.title, count: ids.count)
            Rule()
            CappedScroll(maxHeight: Self.maxScrollHeight) {
                WholeListView(
                    things: things, cardID: presenter.stepper(for: tab).current,
                    ignored: ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: tab),
                    select: openOnCard, showAgain: showAgainAction, docker: presenter.dockerGroups(of: things))
            }
        }
    }

    /// The Docker group view (rulings R569 and R697): the entries that show,
    /// one open at a time, with Ignore and Check again on the open entry and
    /// the ignored entries at the end. The back button returns to the view
    /// that opened it; the header counts the entries.
    private func dockerGroupView(_ group: ShownDockerGroup) -> some View {
        let ignoredEntries = ignoredRows(
            output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: nil
        ).filter { $0.kind == "docker_entry" }
        return VStack(alignment: .leading, spacing: 0) {
            header(back: true, title: "Docker images", count: group.entries.count)
            Rule()
            // The open entry comes into view when the view shows, so the entry
            // of the card is in sight also when it is far down the order of
            // R569 (R697, controller ruling 1).
            CappedScroll(
                maxHeight: Self.maxScrollHeight, scrollTo: DockerGroupView.shownOpen(router.docker.open, in: group)
            ) {
                DockerGroupView(
                    group: group, ignored: ignoredEntries, openDetail: { router.stack.append(.detail($0)) },
                    ignore: ignore.map { controller in { entry in Task { await controller.ignore(entry) } } },
                    showAgain: showAgainAction,
                    // The check of an entry runs as in its detail view: no
                    // card holds it, so no tab and no group.
                    checkAgain: checks == nil ? nil : { entry in checkAgain(entry)?() },
                    check: { checks?.state(for: $0) }, state: $router.docker)
            }
        }
    }

    /// The list of every ignored thing, most urgent tab first (ruling R549).
    ///
    /// When the last row leaves, the popover goes to the main view
    /// (`leaveIgnoredWhenEmpty`). The signal is the rows that this view
    /// draws, not `ignoredCount`: a Show again or an Undo removes its row at
    /// once, before a scan, while a Show again that fails at once keeps its
    /// row, so the person stays to read the bottom line (R550). A scan that
    /// takes away the last row also goes to the main view, because an empty
    /// list has nothing left to do. Only a change to empty counts, not the
    /// first draw: a list that opens empty shows as it is, so the click that
    /// opened it does not seem to do nothing.
    private var ignoredView: some View {
        let rows = ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: nil)
        return VStack(alignment: .leading, spacing: 0) {
            header(back: true, title: "Ignored", count: presenter.ignoredCount)
            Rule()
            CappedScroll(maxHeight: Self.maxScrollHeight) {
                IgnoredSection(title: nil, rows: rows, showTab: true, showAgain: showAgainAction)
                    .padding(.vertical, 6)
            }
        }
        .onChange(of: rows.count) { _, count in
            router.leaveIgnoredWhenEmpty(rowsLeft: count)
        }
    }

    /// A click on a row of the whole list moves the card to that thing and
    /// goes back to the main view; it counts as a step (ruling R543).
    private func openOnCard(_ id: Thing.ID) {
        checks?.dismissHeld()
        presenter.showOnCard(id)
        router.stack.removeAll()
    }

    /// "Show again" of a row: Undo for an entry that no scan has applied,
    /// else a remove of the marks. Nil with no controller, so the button
    /// does not show.
    private var showAgainAction: ((IgnoredRow) -> Void)? {
        guard let ignore else { return nil }
        return { row in
            Task {
                if row.pending {
                    await ignore.undo(row.id)
                } else if let item = presenter.screen.ignored.first(where: { $0.id == row.id }) {
                    await ignore.showAgain(item)
                }
            }
        }
    }

    // MARK: Header

    /// The header: the title, and in the main view the time of the last
    /// scan, the "Scan now" arrow and the gear (R713). A view opened on top
    /// has a back button in front and no "Scan now": it is about one part of
    /// the results, and ⌘R still scans there (R692).
    ///
    /// The gear opens a menu with "Settings…" and "Quit Flare", in every
    /// state, also when no scan can run: a menu bar app has no Dock icon and
    /// no menu, and each stage install must replace the running copy (ruling
    /// R132, which R692 changes: Quit moves from its own button into the
    /// menu). The menu has no "Scan Now", because the arrow next to the gear
    /// scans (owner, 2026-11-17, R733).
    ///
    /// The main header says when the last scan ran, right before the button
    /// that starts the next one, so the person sees at a glance whether a
    /// scan is due (owner, stage 1 polish).
    private func header(back: Bool, title: String, count: Int? = nil) -> some View {
        HStack(spacing: 6) {
            if back {
                BackButton { router.stack.removeLast() }
                    .padding(.leading, -12)
                    .padding(.trailing, -6)
            }
            // The title takes the free width, in place of a Spacer, whose
            // own two gaps would cost the header room that it needs for the
            // time words, the "Scan now" arrow and the gear.
            HStack(spacing: 8) {
                Text(title).font(Theme.text(.title))
                if let count {
                    Text("· \(count)").font(Theme.text(.title)).fontWeight(.regular).monospacedDigit().foregroundStyle(Theme.quiet)
                }
            }
            .fixedSize()
            .frame(maxWidth: .infinity, alignment: .leading)
            .layoutPriority(-1)
            if !back {
                if notice == nil {
                    if let lastScan = presenter.screen.lastScan {
                        // Warm, as a warning of the bottom line, when a scan
                        // was missed (the safety scan is overdue, R594); else
                        // muted, because a fresh time is no news.
                        // With the system font, "Checked 23 hours ago" fits
                        // next to the "Scan now" arrow and the gear, also
                        // when the arrow says "Scanning…" with Reduce motion
                        // on. A wider font or larger text may not fit; the
                        // words then drop "Checked" and never cut the age
                        // itself (ruling R238).
                        let ago = checkedAgo(lastScan, now: now)
                        ViewThatFits(in: .horizontal) {
                            Text("Checked \(ago)")
                            Text(ago)
                        }
                            .font(Theme.text(.small))
                            .foregroundStyle(presenter.screen.scanIsOverdue(now: now) ? Theme.apricot : Theme.muted)
                            .lineLimit(1)
                    }
                    ScanNowIconButton(scanning: presenter.screen.scanning, action: scanNow)
                }
                GearMenu(settings: showSettings, quit: quit, update: update, installUpdate: installUpdate)
            }
        }
        .padding(.leading, 16)
        // The gear has room around its glyph, so the main header ends
        // closer to the edge than a list or detail header.
        .padding(.trailing, back ? 10 : 6)
        .frame(minHeight: 44)
    }

    /// showSettings opens the Settings window from the gear menu or ⌘,, with
    /// the Health tab at its top (R676).
    private func showSettings() {
        presentSettings(at: .top)
    }

    /// presentSettings opens the Settings window with its Health tab set to
    /// scroll to `part` (R676). The gear opens at the top, so a Health tab
    /// never opens where an earlier link left it.
    private func presentSettings(at part: HealthPart) {
        settings?.healthPart = part
        openSettingsInFront()
    }

    /// openSettingsInFront is the one way the popover opens the Settings
    /// window (R765, which changes R193). Flare has no Dock icon
    /// (LSUIElement), and macOS can refuse to bring an accessory app forward,
    /// so the window opened behind the window that the person used last.
    /// `SettingsFront` makes Flare a regular app while Settings is open and
    /// brings the window to the front on every open. The popover closes
    /// before the bring, through `PopoverControl.closed` (and SwiftUI's
    /// `dismiss`, which closed the MenuBarExtra window before R794), then by
    /// a close of its panel when it still shows, so that it does not cover
    /// the window; the router keeps its views, as after any close. With no
    /// navigation (some tests) the window only opens: a front made here
    /// would not live to see the close, and the Dock icon would stay.
    private func openSettingsInFront() {
        if let front = settings?.front {
            front.open(popover: popover, dismiss: { dismiss() }) { openSettings() }
        } else {
            openSettings()
        }
    }

    /// showHealth opens the Settings window on the Health tab at `part`, for
    /// the "Learn more" link of the bottom line (Task 18). The part comes
    /// from the message that the person saw. The tab is set first, so the
    /// window opens on it and not on the tab that the person saw last; then
    /// the window opens as from the gear.
    private func showHealth(at part: HealthPart) {
        settings?.tab = .health
        presentSettings(at: part)
    }

    /// showFolders opens the Settings window on the Folders tab, for the
    /// quiet row's "Add folders…". The tab is set first, so the window opens
    /// on it, and it comes to the front as for the Health tab (R765).
    private func showFolders() {
        settings?.tab = .folders
        openSettingsInFront()
    }

    /// quit ends the app and acts on nothing on the Mac. An engine scan
    /// that runs at that moment is not stopped; it ends on its own, as a
    /// scan from the command line does.
    private func quit() {
        NSApplication.shared.terminate(nil)
    }

    /// The most that a list or a detail view grows before it scrolls, so the
    /// popover stays on a 13 inch screen.
    static let maxScrollHeight: CGFloat = 560
}

/// CheckObserver draws `content` again when the check controller changes.
private struct CheckObserver<Content: View>: View {
    @ObservedObject var checks: CheckController
    @ViewBuilder let content: () -> Content

    var body: some View { content() }
}

/// RouteMotion is how a view that opens over the main view comes in: it
/// slides, or it fades when the person has turned Reduce motion on
/// (proposal 4.5).
enum RouteMotion: Equatable {
    case slide, fade

    static func of(reduceMotion: Bool) -> RouteMotion {
        of(reduceMotion: reduceMotion, opened: true)
    }

    /// of gives the motion of the view that shows after a change of the
    /// route stack: only a view that `opened` slides; a view that shows again
    /// after Back fades.
    static func of(reduceMotion: Bool, opened: Bool) -> RouteMotion {
        reduceMotion || !opened ? .fade : .slide
    }
}

extension PopoverCommand {
    /// The title of the hidden button of the key. VoiceOver does not read
    /// it: the visible buttons say the same.
    fileprivate var words: String {
        switch self {
        case .scanNow: "Scan Now"
        case .settings: "Settings"
        case .quit: "Quit Flare"
        case .openCard: "Details or Next"
        case .back: "Back"
        }
    }
}

/// ScanNowIconButton is "Scan now" in the main header: the arrow of
/// `arrow.clockwise` with the tooltip "Scan now", in the plain look of the
/// gear next to it (owner, 2026-11-17, R713). While a scan runs the
/// ring takes the place of the arrow, the tooltip and VoiceOver say "Scanning" and it takes no click.
/// The card's "Check again" uses the same arrow; the tooltips tell the two
/// apart. The button keeps its 28 points when a scan starts or ends, so the
/// header does not move; only with Reduce motion on does it grow to say
/// "Scanning…" in words, as "Check again" says "Checking…".
struct ScanNowIconButton: View {
    let scanning: Bool
    let action: () -> Void

    var body: some View {
        IconButton(
            symbol: "arrow.clockwise", help: scanning ? "Scanning" : "Scan now", spinning: scanning,
            enabled: !scanning, plain: true, busyWords: "Scanning…", action: action)
            // As the gear does: the header gives its free width to the
            // title, and the time words drop "Checked" before this button
            // could cut "Scanning…" (R238).
            .fixedSize()
    }
}

/// ScanNowButton is "Scan now" in words, for the Health tab, whose text
/// says "Press Scan now". While a scan runs it shows a ring and
/// "Scanning…" and takes no click. Both labels are laid out and only one
/// shows, so the button keeps the width of the wider one and does not jump
/// when a scan starts or ends.
struct ScanNowButton: View {
    let scanning: Bool
    /// The words of the button. The verdict row of the Health tab says
    /// "Scan Now", as the menus of macOS write a command (R701).
    var words = "Scan now"
    /// The look and size of the button: plain words by default, and a
    /// neutral button of the row size in the verdict row of the Health tab,
    /// as mockup 6.4 draws it (R701).
    var look: FlareButtonStyle.Look = .plain
    var size: FlareButtonStyle.Size = .regular
    let action: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Button(action: action) {
            ZStack {
                Text(words)
                    .opacity(scanning ? 0 : 1)
                HStack(spacing: 5) {
                    // The ring exists only while a scan runs, so it never
                    // turns out of sight. The clear color keeps its place,
                    // because an empty view with a frame takes no width.
                    ZStack {
                        Color.clear
                        if scanning {
                            // The ring takes the colors of Theme, so it shows
                            // on the light and the dark popover (R706, R784).
                            // With Reduce motion it stands still.
                            ScanRing(turning: !reduceMotion)
                        }
                    }
                    .frame(width: Self.spinnerSize, height: Self.spinnerSize)
                    Text("Scanning…")
                }
                .opacity(scanning ? 1 : 0)
            }
        }
        // The plain look by default: words only, because a scan is a quiet
        // act that Flare also does by itself (R691). While a scan runs the
        // button is disabled, and keeps its full opacity so the ring
        // stays readable.
        .buttonStyle(FlareButtonStyle(look, size: size, dimsWhenDisabled: false))
        .disabled(scanning)
        .accessibilityLabel(scanning ? "Scanning" : words)
    }

    /// The side of the ring, in points.
    private static let spinnerSize: CGFloat = 16
}

/// GearMenu is the last icon of the main header (mockup 1.6, R692): a menu
/// with "Settings…" and "Quit Flare", each with its key shown, and "Update
/// to Flare <version>…" first while an update is ready. It has no "Scan
/// Now" (owner, 2026-11-17, R733): the arrow next to it scans, and ⌘R is a
/// hidden button of the popover (PopoverCommand), which never needed the
/// menu item.
///
/// The menu takes the button look of SwiftUI and not the pop-up button of
/// AppKit: SwiftUI draws the gear, so the render tests draw it too, and the
/// key of an item works only while the menu is open, so ⌘, and ⌘Q never run
/// twice next to their hidden buttons (both seen in a test window on macOS
/// 15 while this was built; the owner's check of the live popover is in QA).
struct GearMenu: View {
    let settings: () -> Void
    let quit: () -> Void
    /// The version of a ready update, or nil.
    let update: String?
    var installUpdate: () -> Void = {}

    var body: some View {
        Menu {
            if let update {
                Button("Update to Flare \(update)…", action: installUpdate)
                Divider()
            }
            item("Settings…", .settings, action: settings)
            Divider()
            item("Quit Flare", .quit, action: quit)
        } label: {
            Image(systemName: "gearshape")
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(Theme.muted)
                .frame(width: 28, height: 28)
                .contentShape(Rectangle())
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .fixedSize()
        // The fill goes on the menu and not in its label, which the menu
        // draws as a button of its own; it is the plain fill of the "Scan
        // now" arrow next to it, so the two glyphs answer the pointer alike.
        .hoverFill(radius: 7)
        .help("Settings and Quit")
        .accessibilityLabel("Settings and Quit")
        // The label keeps the words of R692; a ready update, which the menu
        // lists first, is named in the hint so VoiceOver announces it.
        .accessibilityHint(update.map { UpdateWords.ready($0) } ?? "")
    }

    /// An item of the menu with the key of its command, which the menu shows
    /// next to its words.
    private func item(_ words: String, _ command: PopoverCommand, action: @escaping () -> Void) -> some View {
        Button(words, action: action)
            .keyboardShortcut(command.key, modifiers: command.modifiers)
    }
}

/// CappedScroll is as tall as its content up to its cap, and scrolls
/// beyond it. A plain ScrollView in the MenuBarExtra window that held the
/// popover before R794 did not size to its content, so the height is set
/// here.
///
/// The height and the cap come from ideal heights in the same layout pass
/// (CappedHeight), not from a measure that a later pass stores. A stored
/// measure starts at 0, so on the first pass the scroll asked for 1 point,
/// and a window that took its size then opened as a strip (R662).
/// One content is still not exact on the first pass: a lazy stack, as in
/// the full flaw list (FlawListView), gives an estimate of its height until
/// it has laid out its rows.
struct CappedScroll<Content: View>: View {
    let maxHeight: CGFloat
    /// The ID of a view of the content that the scroll brings into view when
    /// it shows (the open entry of the Docker group view, R697), or nil.
    var scrollTo: AnyHashable?
    @ViewBuilder let content: () -> Content

    var body: some View {
        CappedHeight(maxHeight: maxHeight) {
            // The reader adds no layout of its own, so the scroll keeps its
            // ideal height (R662). With no anchor the scroll moves only as
            // far as it must, so a view already in sight stays put.
            ScrollViewReader { proxy in
                ScrollView {
                    content()
                }
                .onAppear {
                    if let scrollTo { proxy.scrollTo(scrollTo) }
                }
            }
        }
    }
}

/// CappedHeight gives its subview, a ScrollView, the ideal height of the
/// scroll's content up to `maxHeight`. A ScrollView asked for its ideal
/// height answers with the height of its content, so the layout needs no
/// stored state and is right on the first pass, except for the estimate of
/// a lazy stack (see CappedScroll).
private struct CappedHeight: Layout {
    let maxHeight: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let scroll = subviews.first else { return .zero }
        let ideal = scroll.sizeThatFits(ProposedViewSize(width: proposal.width, height: nil))
        return CGSize(width: ideal.width, height: min(max(ideal.height, 1), maxHeight))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }
}
