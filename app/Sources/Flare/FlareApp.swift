import Combine
import FlareKit
import SwiftUI
import os

/// FlareStart is the entry point of the process. The text of every window
/// draws with no font smoothing, as the prototype does
/// (`drawTextWithoutSmoothing`). macOS reads that value only once, when the
/// process makes its first font, window or application object, so the call
/// is the first statement of the process, before SwiftUI makes `FlareApp`,
/// so nothing of the app can make a font before it: an `init` of `FlareApp`
/// would run after the values of its property wrappers (the delegate adaptor
/// and the state object of the model) are made.
@main
enum FlareStart {
    static func main() {
        drawTextWithoutSmoothing()
        FlareApp.main()
    }
}

/// FlareApp is the menu bar app (app stages design, section 4, stage 1): the
/// spark icon of the owner's design of 2026-11-08 and the two-part panel of
/// the plan of 2026-11-28.
struct FlareApp: App {
    // The delegate makes the notifier before the app finishes launching, so
    // a click on a notification that launches Flare finds its delegate.
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    // The model is made when the app starts, because the body reads it for
    // the launch behavior of the welcome below. Its init gives the panel's
    // content and icon to the menu bar controller (R794), so the first scan
    // runs at launch and not at the first open.
    @StateObject private var model = AppModel()

    // The panel is not a scene: Flare's own menu bar item and panel
    // (`AppDelegate.menuBar`) hold it, because no macOS has a public call
    // that opens a MenuBarExtra window from code (R794).
    var body: some Scene {
        // The welcome window opens by itself only at a launch that the
        // decision of AppModel allows (welcome design, section 4); every other
        // launch keeps it closed. macOS never reopens it from a saved window
        // state, so only the decision opens it (R745).
        Window("Welcome to Flare", id: "welcome") {
            if let welcome = model.welcome {
                WelcomeWindow(model: welcome, app: model)
            }
        }
        .windowResizability(.contentSize)
        // The window opens in the middle of the screen (welcome design,
        // section 5), not where macOS puts a new window.
        .defaultPosition(.center)
        .restorationBehavior(.disabled)
        .defaultLaunchBehavior(model.showWelcome ? .presented : .suppressed)
        // Flare has an app menu while the welcome or the window of "Keep
        // open in a window" is open (R775, R827), and a Window scene adds an
        // item to its Window menu that opens the window. That item would
        // show the welcome again
        // after it closed, or an empty window at a launch with no welcome,
        // so the scene gives no commands. It opens only by the launch
        // behavior above; Apple's documentation of the modifier says that a
        // window then appears only programmatically (R775).
        .commandsRemoved()
        // The welcome is the only scene (R838: Settings shows in the pane,
        // with no scene of its own), so the app menu gets its "Settings…"
        // item here: it opens Settings in the panel, on the tab that it
        // showed last, as ⌘, in the panel does. The commands sit outside
        // `commandsRemoved()`, which removes only the commands of the scene
        // that it wraps, so they stay; the live app is the proof.
        .commands {
            CommandGroup(replacing: .appSettings) {
                Button("Settings…") { model.openSettingsInPanel(tab: nil) }
                    .keyboardShortcut(",", modifiers: .command)
            }
        }
    }
}

/// PopoverContent is the content of Flare's panel, the two-part panel
/// (`PanelView`), which the model gives to `AppDelegate.menuBar`. It
/// observes the model, so a change that the model tells draws the panel
/// again. The panel has a fixed size (`panelSize`, R803), so nothing here
/// fits it to its content.
struct PopoverContent: View {
    @ObservedObject var model: AppModel

    var body: some View {
        // The status line says "Checked 2 min ago", and turns warm when a
        // safety scan was missed; the timeline redraws it each minute while
        // the panel is open.
        TimelineView(.periodic(from: .now, by: 60)) { context in
            UpdateObserver(model: model.update) { ready, canCheck in
                NoCodeObserver(folders: model.folders, presenter: model.presenter) { noCode, codeFolders in
                    PanelView(
                        presenter: model.presenter, model: model.panel, now: context.date,
                        scanNow: model.scanNow,
                        notice: model.notice, chooser: model.chooser,
                        agentChooser: model.agentChooser,
                        teller: model.teller,
                        notificationsButton: model.notificationsButton,
                        settings: SettingsParts(
                            store: DefaultsChoiceStore(), teller: model.teller, login: model.login,
                            folders: model.folders, agent: model.agent,
                            notificationsButton: model.notificationsButton,
                            timeChanged: model.summaryTimeChanged, scanOnChange: model.scanOnChangeChanged,
                            // A new choice of "Appearance" changes every window
                            // of the app at once (R706).
                            appearanceChanged: { AppearanceSetting.apply($0, to: NSApp) },
                            update: model.update),
                        ignore: model.ignore,
                        networkIgnore: model.networkIgnore,
                        checks: model.check,
                        // Docker.app is found by its fixed bundle ID,
                        // each time the panel shows (R761).
                        findDocker: {
                            NSWorkspace.shared.urlForApplication(withBundleIdentifier: DockerLaunch.bundleID)
                        },
                        dockerLaunch: model.dockerLaunch,
                        chromeAccess: model.chromeAccess,
                        update: ready, updatesOn: model.update.isOn, canCheckForUpdates: canCheck,
                        installUpdate: model.update.checkNow,
                        panelOpen: { AppDelegate.notifier?.panelOpen = $0 }, noCodeFolders: noCode,
                        codeFolders: codeFolders,
                        // The reasons of the last scan, which the scheduler
                        // keeps in the app's defaults (R592), for the status
                        // view.
                        reasonStore: DefaultsChoiceStore(),
                        // "Keep open in a window" and "Back to the menu
                        // bar" of the more menu (O8).
                        moveSurface: { surface in
                            switch surface {
                            case .window: model.panelWindow.show()
                            case .menuBar: model.panelWindow.backToMenuBar()
                            }
                        })
                }
            }
            // The icons of the rows come from this Mac only
            // (NSWorkspace); the render tests give a fixed source.
            .environment(\.iconSource, WorkspaceIcons())
        }
    }
}

/// AppDelegate makes the notifier before the app finishes launching (plan
/// Review Focus 3, ruling R206).
@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    /// The one notifier of the app; nil in a build without an app bundle.
    /// It is static because the model is made by a property initializer of
    /// FlareApp, which cannot reach the delegate object, and either may come
    /// first. The first reader makes it, and the static keeps it for the
    /// life of the app: the notification center keeps its delegate weak.
    static let notifier: SystemNotifier? = SystemNotifier.makeIfBundled()
    /// Flare's own menu bar item and its panel (R794), for the life
    /// of the app. It is static for the reason of `notifier`: the model gives
    /// it the content and the icon, and the notifier's click handler opens
    /// it. Its init makes no AppKit object, so either may come first.
    static let menuBar = MenuBarController()
    /// The window of "Keep open in a window", which `AppModel` owns; the
    /// model gives it here (`connectMenuBar`), because the delegate cannot
    /// reach the model, and a click on the Dock icon must bring the window
    /// back when it is minimized (`applicationShouldHandleReopen`).
    static var panelWindow: PanelWindowController?

    func applicationWillFinishLaunching(_ notification: Notification) {
        // macOS gives the click that launched Flare right after launch; the
        // delegate of the center must be set before that, or the click is
        // lost. Reading the notifier makes it, and makes it the delegate.
        _ = Self.notifier
        // The stored appearance (R706) is applied before any window exists,
        // so the panel and the windows never show in the other look first.
        AppearanceSetting.apply(AppearanceSetting.choice(in: DefaultsChoiceStore()), to: NSApp)
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        // AppKit can make a status item from here on. The install also runs
        // a show that came before it: the click on a notification that
        // launched Flare (R207, R794).
        Self.menuBar.install()
    }

    /// applicationShouldTerminateAfterLastWindowClosed keeps Flare running
    /// when its last window closes. With no MenuBarExtra scene (R794) and no
    /// Settings scene (R838), only the welcome scene is left, and Apple's
    /// documentation of Window says that an app whose primary scene is a
    /// Window quits when that window closes. A menu bar app must keep
    /// running after the welcome closes.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }

    /// applicationShouldHandleReopen keeps a reopen from showing a new
    /// window. A double click on Flare in Finder while it runs is a reopen,
    /// and so is a click on Flare's Dock icon, which shows while the welcome
    /// or the window of "Keep open in a window" is open (R775, R827). The click makes Flare active, which brings a window that
    /// is on screen forward, but leaves a minimized window in the Dock. So
    /// while the window of "Keep open in a window" shows, the handler calls
    /// its `show()`, which puts it back on screen and brings it; that window
    /// is the panel's content, and the Dock icon is the person's way back to
    /// it. A minimized welcome window stays minimized. On a
    /// reopen, SwiftUI can present a window scene: the welcome window, which
    /// is empty at a launch with no welcome, and which would show the
    /// welcome again after it closed in this session. Returning false asks
    /// AppKit to do nothing more, which is right for a menu bar app: the
    /// panel opens from the icon (R746). This covers every reopen; a welcome
    /// window that closes itself when it has no content would cover only
    /// the launch with no welcome, and would flash.
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if let panelWindow = Self.panelWindow, panelWindow.isShown {
            panelWindow.show()
        }
        return false
    }

    /// applicationShouldTerminate notes that the app quits, before any
    /// window goes away, so the welcome window does not take a quit for a
    /// close. A person who quits during the welcome must see it again at the
    /// next launch (welcome design, section 4), and SwiftUI may tear the
    /// window's views down at the quit and run their onDisappear (R746).
    /// applicationWillTerminate could come after that teardown.
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        Self.terminating = true
        return .terminateNow
    }

    /// True from the start of the quit; see applicationShouldTerminate.
    static private(set) var terminating = false
}

/// WelcomeWindow is the content of the welcome window. It reads the window
/// actions of SwiftUI, which only a view can reach, and keeps the marks of
/// the welcome: `welcomeStarted` when the window shows, and `welcomeShown`
/// when it closes by any way (welcome design, section 4), with
/// `welcomeLoginPending` when it closes outside the Applications folders
/// (R747).
struct WelcomeWindow: View {
    let model: WelcomeModel
    let app: AppModel
    @Environment(\.dismissWindow) private var dismissWindow

    var body: some View {
        WelcomeView(
            model: model, presenter: app.presenter,
            openFlare: {
                // The welcome ends first and the panel opens one pause
                // later, so that a deactivation that the change to an
                // accessory app causes comes before the open, not after it:
                // the panel closes when Flare is not active (R775). The
                // show activates "regardless", because macOS can refuse the
                // plain call for an accessory app (R748, R765, R794).
                app.front.endWelcome(thenOpen: { _ = AppDelegate.menuBar.show() })
                dismissWindow(id: "welcome")
            },
            openFolders: {
                // "Open Settings" opens Settings on Code Folders in the
                // panel (R838, point 3); the welcome stays open beside it.
                app.openSettingsInPanel(tab: .folders)
            })
        // Flare has no Dock icon (LSUIElement), so the window opens behind
        // the window that the person used last unless Flare brings it to the
        // front (spec 5). WelcomeFront does that when the window exists,
        // through the front that also owns the Dock icon of the window of
        // "Keep open in a window" (R748, R775).
        .background(WelcomeFront(front: app.front))
        .onAppear {
            WelcomeRecord(store: DefaultsChoiceStore()).markStarted()
        }
        .onDisappear {
            // A quit is no close: the welcome shows again at the next launch
            // (welcome design, section 4; R746). A welcome that ends outside
            // the Applications folders keeps its Login page for a later
            // launch from there (R747).
            guard !AppDelegate.terminating else { return }
            WelcomeRecord(store: DefaultsChoiceStore()).markEnded(inApplications: app.login.inApplications)
        }
    }
}

/// WelcomeFront is an empty view that hands the welcome window to
/// `SettingsFront.holdWelcome` when the window first holds it. The owner saw
/// the window open at launch on screen but behind the other apps' windows
/// (macOS 27.2), and the calls of R748 alone failed live for the old Settings
/// window on 2026-11-24, so Flare is a regular app with its Dock icon while
/// the welcome shows (R775). `onAppear` is not used, because it can run
/// before the view has a window, and SwiftUI shows the window after that.
private struct WelcomeFront: NSViewRepresentable {
    let front: SettingsFront

    func makeNSView(context: Context) -> WelcomeFrontView { WelcomeFrontView(front: front) }
    func updateNSView(_ view: WelcomeFrontView, context: Context) {}
}

/// WelcomeFrontView hands its window to the front when it first joins one;
/// a later join (SwiftUI moves the view) must not bring the window again.
private final class WelcomeFrontView: NSView {
    private let front: SettingsFront
    private var done = false

    init(front: SettingsFront) {
        self.front = front
        super.init(frame: .zero)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { nil }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard !done, let window else { return }
        done = true
        front.holdWelcome(window)
    }
}

/// NoCodeObserver gives its content whether the panel's list ends with the
/// quiet row "Flare checks no code yet." (showsNoCodeRow, welcome
/// design section 8), and the number of code folders for the "Checked"
/// lines of the all clear list, nil before a read of the settings that
/// worked, so that no line rests on a list that Flare does not know. It
/// observes the folders, and the presenter for the scan state, because
/// AppModel does not publish their changes for this view. With no folders
/// model (no engine in the bundle), the row never shows and the count is
/// nil.
struct NoCodeObserver<Content: View>: View {
    let folders: FoldersModel?
    let presenter: Presenter
    @ViewBuilder let content: (Bool, Int?) -> Content

    var body: some View {
        if let folders {
            Observing(folders: folders, presenter: presenter, content: content)
        } else {
            content(false, nil)
        }
    }

    private struct Observing: View {
        @ObservedObject var folders: FoldersModel
        @ObservedObject var presenter: Presenter
        let content: (Bool, Int?) -> Content

        var body: some View {
            content(
                showsNoCodeRow(state: presenter.screen.state, hasRead: folders.hasRead, folders: folders.folders),
                folders.hasRead ? folders.folders.count : nil)
        }
    }
}

/// UpdateObserver draws its content again when the ready update or
/// `canCheck` changes. The model is a separate object from AppModel, so a
/// view must observe it.
struct UpdateObserver<Content: View>: View {
    @ObservedObject var model: UpdateModel
    @ViewBuilder let content: (String?, Bool) -> Content

    var body: some View { content(model.ready, model.canCheck) }
}

/// AppModel owns the presenter and the scheduler for the life of the app.
@MainActor
final class AppModel: ObservableObject {
    let presenter = Presenter(networkStore: DefaultsChoiceStore())
    /// The selection of each tab of the panel, its gone results and what
    /// its list shows (R799). The model keeps it for the life of the app, so
    /// the panel opens where the person left it (M14).
    let panel = PanelModel()
    /// The teller decides when a scan may record its notifications as sent,
    /// and shows the banner of a scan that recorded. It keeps the switch
    /// "Notifications" of the General tab in the app's defaults (R669), and
    /// reads the real displays, because macOS shows no banner while they
    /// sleep (R735).
    let teller = Teller(notifier: AppDelegate.notifier, store: DefaultsChoiceStore(), display: SystemDisplay())
    /// The editor list of a repo reads the real Mac (Launch Services) and
    /// keeps the choices of the person in the app's UserDefaults (repo fix
    /// plan design, section 4.5).
    let chooser = EditorChooser(environment: MacEditorEnvironment(), store: DefaultsChoiceStore())
    /// The installed desktop agent apps for the action bar's "Open in <Agent>"
    /// button, with the person's last pick kept in UserDefaults.
    let agentChooser = AgentChooser(environment: MacAgentEnvironment(), store: DefaultsChoiceStore())
    /// The front that gives Flare its Dock icon while the welcome window or
    /// the window of "Keep open in a window" shows (R775), for the life of
    /// the app.
    let front = SettingsFront()
    /// The window of "Keep open in a window" (O8, R827), for the life of the
    /// app. The model owns it and not the delegate, because it needs the
    /// front for its Dock icon, and the panel's content reaches it through
    /// the model: "Keep open in a window" and "Back to the menu bar" of the
    /// more menu (`PopoverContent`).
    let panelWindow: PanelWindowController
    /// Start at login, through SMAppService.mainApp (ruling R197). It is off
    /// until the person turns it on in the General tab.
    let login = LoginModel(control: MainAppLoginItem())
    /// The Code folders tab of Settings (ruling R191); nil when
    /// the engine is missing, because then no command can run.
    let folders: FoldersModel?
    /// The Agent access tab of Settings (ruling R191); nil when
    /// the engine is missing, for the same reason.
    let agent: AgentModel?
    /// Ignore and Undo of the panel's action bar and note; nil
    /// when the engine is missing, because then no mark can be written.
    let ignore: IgnoreController?
    /// Local Ignore, Undo and Show again for Network items.
    let networkIgnore: NetworkIgnoreController
    /// The sentence that the panel shows in place of the lists when no
    /// scan can run; nil when the engine is in the bundle.
    let notice: String?
    /// The check of one thing, on the scheduler (check again design, section
    /// 5); nil when the engine is missing.
    let check: CheckController?
    /// "Launch Docker" of the status zone: it opens Docker.app and checks
    /// the images when Docker answers (R761); nil when the engine is
    /// missing.
    let dockerLaunch: DockerLaunch?
    /// "Open Settings" of the Chrome note: it opens Full Disk Access and
    /// checks the Mac area the next time the panel shows (R766); nil when
    /// the engine is missing.
    let chromeAccess: ChromeAccessCheck?
    /// The update state (R678), driven by Sparkle in a release build. A local
    /// build has no update keys and so no driver, and it shows nothing.
    let update: UpdateModel
    /// True when the welcome window opens at this launch (welcome design,
    /// section 4). It is decided once, before the scenes show.
    let showWelcome: Bool
    /// The pages of the welcome window; nil when it does not open at this
    /// launch.
    let welcome: WelcomeModel?
    private let scheduler: FlareKit.Scheduler?
    /// The event watch (event scans design): file, Docker and feed events
    /// that ask the scheduler for scans; nil when the engine is missing.
    private let eventWatch: EventWatch?
    /// The "Flare cannot see" alert for scans that give no output at all,
    /// which the engine cannot see (ruling R186).
    private let blind: BlindWatch
    /// The daily summary at the time that the person chose (ruling R184).
    private let summaries: SummaryLoop?
    /// The hourly update probe (R791), kept for the life of the app; nil in a
    /// local build.
    private var updateProbes: Task<Void, Never>?
    /// The observer of the Mac's wake, kept for the life of the app.
    private var wakeObserver: (any NSObjectProtocol)?
    /// The observer of the display's wake, kept for the life of the app.
    private var displayWakeObserver: (any NSObjectProtocol)?
    /// The observers that read the notification permission and the login
    /// state again, kept for the life of the app.
    private var permissionObservers: [any NSObjectProtocol] = []

    init() {
        // Before the early return for a missing engine below, because a
        // bundle without its engine has the panel too, and so the window.
        panelWindow = PanelWindowController(menuBar: AppDelegate.menuBar, front: front)
        // The model owns the driver and the driver holds the model weakly,
        // so neither keeps the other alive in a cycle. This comes first: the
        // early return for a missing engine below must still give the model.
        let updater = SparkleUpdater(info: Bundle.main.infoDictionary)
        // A probe that finds a new version posts one notification through
        // the gate of the Teller, and a probe that finds none removes it,
        // also a held copy (R791).
        let update = UpdateModel(
            driver: updater,
            announcer: UpdateAnnouncer(
                tell: { [teller] in await teller.tell($0) }, withdraw: { [teller] in teller.withdraw($0) },
                defaults: .standard))
        self.update = update
        updater?.model = update
        // The probe loop lives as long as the app. A local build has no
        // driver, so it has no loop and sends no request (R677).
        if updater != nil {
            let probes = UpdateProbeLoop(model: update, clock: ContinuousClock())
            updateProbes = Task { await probes.run() }
        }
        blind = BlindWatch(store: DefaultsChoiceStore(), teller: teller)
        // A held post that may be missed has no scan result of its own, so
        // its footer line must not read an older scan error as its cause.
        // summaryNotShown with no cause adds the line of R187 ("could not
        // show a notification") and keeps an older footer in front as it is
        // (R735).
        teller.onHeldMissed = { [presenter] in presenter.summaryNotShown(cause: nil) }
        // A click on a notification opens the panel at its thing (rulings
        // R182, R794 and M15). The model is made before the app finishes
        // launching, before the menu bar item exists, and the notifier gives
        // a click that launched Flare as soon as this handler is set (R207).
        // So the panel opens in a task after this turn of the main actor.
        // A show before the item exists waits, and the install at the end of
        // the launch runs it. A show that finds no place for the panel in the
        // first 2 seconds after the install tries again for about 2 seconds,
        // because the new icon gets its place a short time after it is made,
        // and the click that launched Flare can come after the launch ends.
        // A show that still finds no place opens nothing; the request stays
        // in the panel model and the next open of the panel shows the thing.
        // The thing itself resolves at the next settle of the panel, once a
        // scan output lists the rows (`settleAndShow`). This comes before the
        // engine check, so a click also opens a bundle without its engine,
        // where the panel says what is wrong.
        AppDelegate.notifier?.onOpen = { [panel] target in
            // "Flare cannot see" opens the status view (ruling R703), and a
            // banner of several Urgent items or a summary with news opens a
            // tab of the list (ruling R788); the panel acts on both requests.
            // An update opens Sparkle's window and not the panel, which
            // would only cover it (R791).
            switch target {
            case .main: panel.show(thing: nil)
            case .thing(let id): panel.show(thing: id)
            case .tab(let tab): panel.show(tab: tab)
            case .health: panel.openHealth()
            case .update:
                update.update()
                return
            }
            Task { @MainActor in
                _ = AppDelegate.menuBar.show()
            }
        }
        let networkIgnore = NetworkIgnoreController(
            store: DefaultsChoiceStore(), now: Date.init,
            sleep: { try await ContinuousClock().sleep(for: $0) })
        self.networkIgnore = networkIgnore
        presenter.setNetworkIgnores(networkIgnore.entries)
        networkIgnoreChanges = networkIgnore.$entries.dropFirst().sink { [presenter] entries in
            presenter.setNetworkIgnores(entries)
        }
        presenter.startNetworkProtection()
        // scripts/build-app.sh puts the engine next to the app binary in
        // Contents/MacOS. A `swift run` build has no bundle and no engine.
        guard let engine = Bundle.main.url(forAuxiliaryExecutable: "flare-engine") else {
            notice = "The engine is missing from the app bundle"
            folders = nil
            agent = nil
            ignore = nil
            scheduler = nil
            check = nil
            dockerLaunch = nil
            chromeAccess = nil
            eventWatch = nil
            summaries = nil
            // With no engine the welcome could save no folder, and the
            // decision writes no mark, so the welcome still shows in a
            // bundle that has its engine.
            showWelcome = false
            welcome = nil
            connectMenuBar()
            return
        }
        notice = nil
        let runner = EngineRunner(executable: engine)
        // A scan passes --notify only when the switch is on, macOS says,
        // right before that scan, that Flare may show its notifications, and
        // a display is awake (rulings R180, R669 and R735). Every other scan
        // passes --keep-state: it saves the things, so "done" and the
        // progress work with notifications off too, and it records no
        // notification (R670). A scan that may record also clears the hold of
        // a sleeping display, because it tells what the held one would have
        // (R735).
        let scheduler = FlareKit.Scheduler(runner: runner, clock: ContinuousClock(), mayRecord: teller.mayRecordScan)
        // The watch gets the watch list, the feed check and the Docker stream
        // from the engine (the data folder comes in the list), and asks the
        // scheduler for scans. The switch is read from the same defaults as
        // the General tab's.
        let eventWatch = EventWatch(
            scheduler: scheduler, lists: runner, feed: runner, docker: runner, makeSource: { FSEventsSource() },
            enabled: EventScanSetting.isOn(in: DefaultsChoiceStore()),
            sleep: { try await ContinuousClock().sleep(for: $0) })
        self.eventWatch = eventWatch
        // The date in the mark reason is always Gregorian, whatever calendar
        // the Mac uses, and its day is the day of the Mac's time zone (R538,
        // R550; in place of the plan's `.autoupdatingCurrent`, which takes
        // the Mac's calendar too). A Show again asks the scheduler for its
        // scan, so it never runs next to another scan, and one asked while a
        // scan runs waits for it (R590).
        var markCalendar = Calendar(identifier: .gregorian)
        markCalendar.timeZone = .current
        let ignore = IgnoreController(
            runner: runner, store: DefaultsChoiceStore(), calendar: markCalendar, now: Date.init,
            sleep: { try await ContinuousClock().sleep(for: $0) }, scanNow: { [scheduler] in scheduler.request(.showAgain) })
        self.ignore = ignore
        // Only a scan that started after a mark was written applies it, so
        // the controller keeps the start of each scan of the scheduler.
        // A check does not turn the "Scan now" arrow of the header: its
        // action bar says "Checking…", and a failed check could not clear
        // the header (R673).
        // The ignore controller needs the start of every scan (R547).
        scheduler.onScanStart = { [presenter, ignore] reasons in
            ignore.scanStarted()
            if ResultSteps.showsScanning(reasons) {
                presenter.scanStarted()
            }
        }
        // A change of the folders, or of the switch "Scan Git worktrees"
        // (R660), asks the scheduler for a scan, so it never runs next to
        // the app's own scan (ruling R195), and one made while a scan runs
        // waits for it (R590). Both give the reason `folders`, because the
        // scheduler has no reason for another setting and both change the
        // code that the scan reads. The folder list comes only from the
        // person's action in Settings or the welcome and from the engine; see
        // FoldersModel.
        let folders = FoldersModel(runner: runner, picker: SheetFolderPicker(), engine: engine) { [scheduler] in
            scheduler.request(.folders)
            Task { await eventWatch.reload() }
        }
        self.folders = folders
        // The panel's quiet row needs the stored folders before the person
        // opens Settings, so the app reads them at launch. `flare-engine
        // settings` takes no lock, so the read never meets the first scan.
        Task { await folders.load() }
        // The panel shows the result first; the banner follows. Only the
        // results of the scheduler's scans reach the teller: the output of
        // `last` below was shown when its scan ran (ruling R188).
        // The launch of Docker is made before the result handler, which
        // tells it each shown result. It waits with the Docker stream of the
        // runner, checks through the scheduler, and tells the event watch
        // when Docker answers, so the watch's stream starts with no extra
        // scan (R761, R763).
        let dockerLaunch = DockerLaunch(
            streamer: runner, checker: scheduler,
            open: { app in
                // openApplication starts Docker.app, not the link of R752:
                // that link opens only the window of a Docker.app that runs,
                // and it does not start the backend. When Docker.app already
                // runs with its engine stopped (for example after "Stop" in
                // its menu), this call probably does not start the engine:
                // the wait then ends after its 2 minutes and the button comes
                // back (R764).
                (try? await NSWorkspace.shared.openApplication(at: app, configuration: .init())) != nil
            },
            dockerStarted: { eventWatch.dockerStarted() },
            sleep: { try await ContinuousClock().sleep(for: $0) })
        self.dockerLaunch = dockerLaunch
        // A local build may hide things from what the app shows, on the
        // owner's launch argument (LaunchPreview.swift). The filter runs
        // here, where a result enters the app, so the panel and the icon
        // see the same things; the words of a banner and of the summary come
        // from the engine, and only their click target uses the things. The ignore
        // controller (afterResult) and the checks keep the real result: the
        // reconcile would take a hidden thing for one that is gone.
        scheduler.onResult = { [weak scheduler, presenter, teller, blind, eventWatch, folders, dockerLaunch] engineResult, recorded, reasons in
            let result = shownResult(engineResult)
            // A check does only the steps of R673: it never saves the reason
            // record, never reaches the blind or the event watch, and a
            // failed or locked one shows only in its pane.
            let steps = ResultSteps.of(result, reasons: reasons)
            // The reasons are saved with the scan's time before the screen
            // changes, so the status view of the panel never shows the new
            // scan with the reasons of the old one (R592).
            if steps.saveReasons, case .output(let output) = result {
                ScanReasonRecord(
                    generated: output.generated, reasons: ScanReason.allCases.filter { reasons.contains($0) }
                ).save(to: DefaultsChoiceStore())
            }
            // The sync of a check stored a newer feed seq that the feed check
            // of R595 would no longer see, so a full scan follows (R673).
            if steps.askFeedScan {
                scheduler?.request(.feed)
            }
            if steps.present {
                presenter.apply(result, now: Date())
                // A shown result with the images checked ends a wait for
                // Docker: the line it waited to clear is gone (R761).
                dockerLaunch.resultShown(result)
                // A terminal can change the folders, so the quiet row reads
                // them again with each shown result (welcome design, section
                // 8). The read takes no lock.
                Task { await folders.load() }
                Task {
                    if !(await teller.scanFinished(result, recorded: recorded)) {
                        presenter.notificationFailed()
                    }
                }
            }
            if steps.tellBlind {
                // Any output counts as a good scan for the watch; the engine
                // judges the rest with its own blind alert (ruling R73). A scan
                // that needs an app update ran to its end in the engine, so it
                // is neither.
                switch result {
                case .output(let output):
                    blind.sawOutput(generated: output.generated)
                case .failed, .locked:
                    Task { await blind.scanFailed(at: Date()) }
                case .needsUpdate:
                    break
                }
            }
            // Read the watch list again after each scan (R597). This is
            // the watch's own step and has no order with the ignore writes
            // of afterResult.
            if steps.reloadWatch {
                eventWatch.scanEnded()
            }
        }
        // The controller settles its entries against this result after
        // the presenter shows it, and runs the writes that waited for the
        // lock. The scheduler waits for it before the next scan, so a
        // pending scan never takes the lock from those writes (R591). Only
        // a scan of the scheduler reaches it: the output of `last` below
        // says nothing about when the marks were written.
        scheduler.afterResult = { [ignore] result in await ignore.scanEnded(result) }
        self.scheduler = scheduler
        check = CheckController(checker: scheduler)
        // The URL is the controller's constant, so NSWorkspace opens only
        // Full Disk Access in System Settings (R767).
        chromeAccess = ChromeAccessCheck(checker: scheduler, open: { NSWorkspace.shared.open($0) })
        // The decision is synchronous, so the scene knows it before it shows
        // (welcome design, section 4). The first scan makes the engine
        // database in its first seconds, so the file is read before
        // scheduler.start() below.
        let home = FileManager.default.homeDirectoryForCurrentUser
        let record = WelcomeRecord(store: DefaultsChoiceStore())
        // A login item that waits for approval counts as on, as in
        // LoginModel.set (ruling R241).
        let decision = welcomeDecision(
            shown: record.shown, started: record.started,
            databaseExists: FileManager.default.fileExists(atPath: engineDatabaseURL(home: home).path),
            loginPending: record.loginPending, inApplications: login.inApplications,
            loginOn: login.state != .off)
        switch decision {
        case .skipAndMark:
            // A person of an older build: the mark keeps the answer the same
            // at every later launch, also if the database goes away. No
            // welcome ended, so the Login page is not kept for later.
            record.markShown()
        case .skipAndClearLogin:
            record.clearLoginPending()
        case .show, .loginOnly, .skip:
            break
        }
        showWelcome = decision == .show || decision == .loginOnly
        // Access goes on only from the "Turn On" button of the question,
        // never from a stored value or an argument; see AgentModel. The Agent
        // Access tab and the welcome's Done page share this one model, so
        // both show one state (R778). The question shows where the switch
        // was pressed (R838, point 7).
        let agent = AgentModel(
            runner: runner, confirmer: PlaceAccessConfirmer(pane: panel.accessQuestion), engine: engine,
            claudeDesktop: SystemClaudeDesktop(), grokBuild: SystemGrokBuild())
        self.agent = agent
        // The welcome saves its folders through the same FoldersModel as the
        // Folders tab (spec 5). On `locked` it waits for the scheduler to go
        // idle, never for a timer (R744). The suggestions are found in a
        // detached task, off the main thread: the listing reads the disk, and
        // only the database check above must come before the first scan. The
        // model shows the code page once they are found. A welcome of the
        // Login page only has no code page, and looks for no folder (R747).
        welcome = showWelcome
            ? WelcomeModel(
                findSuggestions: {
                    await Task.detached(priority: .userInitiated) { FolderSuggestions.find(home: home) }.value
                }, home: home, picker: SheetFolderPicker(startFolder: home), folders: folders, teller: teller,
                login: login, agent: agent,
                start: decision == .show ? .welcome : .login,
                waitForIdle: { [scheduler] in await scheduler.untilIdle() })
            : nil
        // The summary reads the time from the app's UserDefaults (ruling
        // R194). The calendar follows the Mac, so a change of the time zone
        // moves the summary to the chosen wall clock time of the new zone.
        let summaries = SummaryLoop(
            runner: runner, scheduler: scheduler, teller: teller, presenter: presenter,
            store: DefaultsChoiceStore(), calendar: .autoupdatingCurrent, now: Date.init,
            sleep: { try await ContinuousClock().sleep(for: $0) })
        self.summaries = summaries
        // The entries that the store kept hide their things before any
        // result comes, so the saved output of `last` already shows them
        // hidden (Review Focus 1). Each change of the entries after this
        // makes the screen again; @Published gives the new value before it
        // is set, so the sink passes that value and does not read the
        // property.
        presenter.setPending(ignore.entries)
        ignoreChanges = ignore.$entries.dropFirst().sink { [presenter] entries in
            presenter.setPending(entries)
        }
        // The first scan and `last` start together. `last` shows the saved
        // output of the last scan, so a relaunch shows the last answer at
        // once and not "for the first time". The scan does not wait for it,
        // so a hung `last` (timeout 30 seconds) never holds up the first
        // scan; the presenter takes the two in either order (ruling R171).
        // The task runs on the main actor, but the engine runs in a child
        // process, so the wait never blocks it.
        scheduler.start()
        // The launch scan covers what changed while the app did not run, so
        // the watch starts after it (R595, R597).
        eventWatch.start()
        Task { [presenter, blind] in
            let saved = shownSaved(await runner.last())
            presenter.applySaved(saved, now: Date())
            // The saved scan tells a relaunch when the last good scan was,
            // so a Mac that was off for days does not start from nothing
            // (plan Review Focus 6). Its banner is never posted (ruling
            // R188); only its time counts here.
            if case .output(let output) = saved {
                blind.sawOutput(generated: output.generated)
            }
        }
        // The loop checks at launch too. When the summary is due then, it
        // waits for the first scan, which has just started, so the two
        // never meet at the engine lock (plan Review Focus 5).
        summaries.start()
        // A Mac that slept through the summary time gets one summary at
        // wake, not one per missed day (plan Review Focus 5). The loop's
        // own sleep can end up to 15 minutes after the wake, and a check
        // that runs already makes this one do nothing.
        wakeObserver = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.didWakeNotification, object: nil, queue: .main
        ) { _ in
            Task { @MainActor in
                // A deadline that passed in the sleep moves to the quiet
                // time after the wake (R593), and the watch checks the feed
                // and the Docker stream (R595).
                scheduler.woke()
                eventWatch.woke()
                await summaries.check()
            }
        }
        // The gate held back each run that would tell while the display
        // slept, because macOS shows no banner then (R735). The display wakes
        // at a full wake of the Mac and after the display sleep of an idle
        // Mac, which is no wake of the Mac, so this needs its own observer.
        displayWakeObserver = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.screensDidWakeNotification, object: nil, queue: .main
        ) { [teller] _ in
            Task { @MainActor in
                await displayWoke(
                    teller: teller, scans: scheduler, summary: summaries.check,
                    summaryBusy: { summaries.isChecking }, sleep: { try await ContinuousClock().sleep(for: $0) })
            }
        }
        // A launch only reads the permission and never asks (welcome design,
        // section 4): a new person is asked on the Notifications page of the
        // welcome, a person of an older build was asked already, and after
        // the welcome the panel's line "Notifications are off" asks when
        // the person wants. The first scan does not wait for the read: it
        // reads the gate as it stands and may record no notification.
        Task { [teller] in
            await teller.refreshPermission()
        }
        // The panel's content observes the model (PopoverContent), so a
        // change of the presenter also tells the model's observers, as it did
        // for the menu bar label before R794.
        presenterChanges = presenter.objectWillChange.sink { [weak self] _ in
            self?.objectWillChange.send()
        }
        // The person can change the permission in System Settings while
        // Flare runs, and a scan can be a day away (R593). So the app
        // reads it again when it becomes active (for example back from
        // System Settings after "Turn on") and when one of its windows
        // becomes key, which the panel does when it opens. Both are
        // watched, because a click on the menu bar icon is not sure to make
        // the app active; onAppear of the panel's view is not used, because
        // the panel keeps its views between opens (R794). The read
        // never asks, and it has the 10 second limit of ruling R210.
        for name in [NSApplication.didBecomeActiveNotification, NSWindow.didBecomeKeyNotification] {
            permissionObservers.append(
                NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [teller] _ in
                    Task { @MainActor in await teller.refreshPermission() }
                })
        }
        // The same holds for start at login: the person approves Flare in
        // Login Items and comes back to Settings, which still shows its tab,
        // so the tab's own read does not run again (ruling R243).
        permissionObservers.append(
            NotificationCenter.default.addObserver(
                forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main
            ) { [login] _ in
                Task { @MainActor in login.refresh() }
            })
        connectMenuBar()
    }

    private var presenterChanges: AnyCancellable?
    private var ignoreChanges: AnyCancellable?
    private var networkIgnoreChanges: AnyCancellable?
    /// The subscription that keeps the menu bar icon with the presenter's
    /// icon state, kept for the life of the app.
    private var iconChanges: AnyCancellable?

    /// connectMenuBar gives the panel's content to Flare's own menu bar
    /// item and keeps its icon with the presenter (R794). The init calls it
    /// last on both of its ends, so a bundle without its engine still has
    /// the icon and the panel that says what is wrong.
    private func connectMenuBar() {
        AppDelegate.menuBar.setContent(PopoverContent(model: self))
        // While the window holds the content, a click on the icon, a session
        // begin and a show from code bring the window (R827, point 2).
        AppDelegate.menuBar.bringWindow = { [panelWindow] in panelWindow.show() }
        AppDelegate.panelWindow = panelWindow
        // @Published gives the current state at once and each new state
        // before it is set, so the sink uses the value that it gets. The
        // image has no count, so the label says it (ruling R423).
        iconChanges = presenter.$screen.map(\.icon).removeDuplicates().sink { icon in
            AppDelegate.menuBar.setIcon(MenuIcon.image(for: icon), label: MenuIcon.accessibilityLabel(for: icon))
        }
    }

    /// notificationsButton is the button of the line "Notifications are
    /// off" (ruling R198). "Allow" asks the person; macOS shows its dialog
    /// only when it has not asked yet. "Turn on" opens Flare's notification
    /// settings, because once macOS has a "no", a request shows nothing and
    /// only the person can change it there. The line changes with the
    /// answer to "Allow", or with the read when the person comes back to
    /// Flare from System Settings.
    func notificationsButton(_ line: NotificationsOff) {
        switch line {
        case .allow:
            Task { [teller] in await teller.askPermission() }
        case .turnOn:
            _ = openNotificationSettings(bundleID: Bundle.main.bundleIdentifier) { NSWorkspace.shared.open($0) }
        }
    }

    /// openSettingsInPanel opens Settings in the pane on `tab` (nil: the tab
    /// that it showed last) and shows the panel, or brings the window of
    /// "Keep open in a window" when it holds the content. "Open Settings" of
    /// the welcome window and "Settings…" of the app menu use it (R838,
    /// point 3); a press in the panel opens Settings with no show. The show
    /// runs one turn later, as for a notification click, so the click or
    /// the menu that asked has ended first.
    func openSettingsInPanel(tab: SettingsTab?) {
        panel.openSettings(tab: tab)
        Task { @MainActor in
            _ = AppDelegate.menuBar.show()
        }
    }

    /// scanOnChangeChanged follows the switch "Scan when something
    /// changes"; the General tab has saved it in the defaults already.
    func scanOnChangeChanged(_ on: Bool) {
        eventWatch?.setEnabled(on)
    }

    func scanNow() {
        scheduler?.scanNow()
    }

    /// summaryTimeChanged tells the running summary loop that the person
    /// chose a new time in Settings, so it checks at once and sleeps until
    /// the new time, with no restart. The General tab has already saved the
    /// time in the UserDefaults that the loop reads (ruling R194).
    func summaryTimeChanged() {
        summaries?.timeChanged()
    }
}

/// dialogPlace says where a dialog was asked for, from the key window at the
/// press (R838, point 7): the menu bar panel, the window of "Keep open in a
/// window", another normal window (the welcome), or none that can hold a
/// sheet. An open panel and an alert are NSPanels too, so the menu bar panel
/// is found by its identity, never by its class. `folderDialogWay` and
/// `accessQuestionWay` decide from it.
@MainActor
func dialogPlace(of window: NSWindow?) -> DialogPlace {
    guard let window else { return .none }
    if AppDelegate.menuBar.isPanel(window) { return .menuBarPanel }
    if AppDelegate.panelWindow?.holds(window) == true { return .panelWindow }
    if window is NSPanel || window.isSheet || window.sheetParent != nil { return .none }
    return .otherWindow
}

/// SheetFolderPicker asks for code folders with the macOS open panel (ruling
/// R191), in the way of `folderDialogWay`. On the welcome window and on the
/// window of "Keep open in a window" the open panel is a sheet on that
/// window: it takes the window's look, and it never blocks the rest of the
/// app as an app-modal panel would. The menu bar panel cannot hold a sheet,
/// and it closes when the open panel becomes key, so from there the open
/// panel is a window of its own, and the menu bar panel opens again when it
/// ends, on Settings, which stayed (R838, point 7). No test makes one; the
/// tests use a fake, and `folderDialogWay` has its table test.
@MainActor
struct SheetFolderPicker: FolderPicking {
    /// The folder that the panel opens at; nil leaves it to macOS, which
    /// opens at the folder of the last panel. The welcome's picker opens at
    /// the home folder (welcome design, section 6.2), where a new person's
    /// code folders are; the Folders tab keeps the macOS choice.
    var startFolder: URL?

    func pickFolders() async -> [URL] {
        // The window of the press is the key window now; it is read before
        // the activation below, which could change it.
        let key = NSApp.keyWindow
        let way = folderDialogWay(at: dialogPlace(of: key))
        let panel = NSOpenPanel()
        if let startFolder {
            panel.directoryURL = startFolder
        }
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = true
        panel.canCreateDirectories = false
        panel.prompt = "Add"
        panel.message = "Choose the folders where you keep your projects."
        // An app with no Dock icon does not come to the front by itself.
        NSApp.activate()
        switch way {
        case .sheet:
            guard let key else { return [] }
            let response = await panel.beginSheetModal(for: key)
            return response == .OK ? panel.urls : []
        case .ownWindow(let reopensPanel):
            let urls = await withCheckedContinuation { continuation in
                panel.begin { response in
                    continuation.resume(returning: response == .OK ? panel.urls : [])
                }
            }
            if reopensPanel {
                // One turn after the end, so the open panel has given up
                // the key state before the menu bar panel takes it.
                Task { @MainActor in
                    _ = AppDelegate.menuBar.show()
                }
            }
            return urls
        }
    }
}

/// PlaceAccessConfirmer asks before agent access goes on where the switch
/// was pressed (`accessQuestionWay`, R838 point 7): in the Agent Access tab
/// of the pane on the menu bar panel and on the window of "Keep open in a
/// window", and as the sheet of `SheetAccessConfirmer` on the welcome window.
@MainActor
struct PlaceAccessConfirmer: AccessConfirming {
    /// The question of the pane (`PanelModel.accessQuestion`).
    let pane: PaneAccessQuestion

    func confirmAccess() async -> Bool {
        switch accessQuestionWay(at: dialogPlace(of: NSApp.keyWindow)) {
        case .pane: await pane.confirmAccess()
        case .sheet: await SheetAccessConfirmer().confirmAccess()
        }
    }
}

/// SheetAccessConfirmer asks before agent access goes on, with the alert of
/// makeAccessAlert as a sheet on the window of the switch: the Settings
/// window, or the welcome window, whose Done page has the same switch
/// (rulings R191 and R779). Like the open panel, it never sits on the
/// menu bar panel and is never app-modal. No test makes one; the tests use
/// a fake.
@MainActor
struct SheetAccessConfirmer: AccessConfirming {
    /// The key code of Escape.
    private static let escape: UInt16 = 53

    func confirmAccess() async -> Bool {
        // The person turned the switch on in the welcome window, so that
        // window is the key window now. It is the window of a SwiftUI
        // scene, never an NSPanel. With no such window
        // there is nothing to put the sheet on, and no answer means no
        // access.
        NSApp.activate()
        guard let window = NSApp.keyWindow, !(window is NSPanel) else { return false }
        let alert = makeAccessAlert()
        // Cancel has Return as its key, so Escape cannot be a key of a
        // button too. While the sheet shows, Escape ends it as Cancel; the
        // monitor sees only the keys of this app, and only those of the
        // sheet count.
        let monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { event in
            guard event.keyCode == Self.escape, event.window === alert.window else { return event }
            window.endSheet(alert.window, returnCode: .alertFirstButtonReturn)
            return nil
        }
        defer {
            if let monitor { NSEvent.removeMonitor(monitor) }
        }
        let response = await withCheckedContinuation { continuation in
            alert.beginSheetModal(for: window) { continuation.resume(returning: $0) }
        }
        // Only "Turn on", the second button, turns access on.
        return response == .alertSecondButtonReturn
    }
}
