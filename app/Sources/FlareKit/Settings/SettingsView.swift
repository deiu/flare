import SwiftUI

// The Settings window (app stages 3 and 4 plan, Task 14; ruling R193): a
// SwiftUI Settings scene with one tab per part. The open panel of the code
// folders and the long error lines of the Health page need a real window,
// and the popover closes when another window takes the focus. Task 14 builds
// General, Task 16 "Code folders", Task 17 "Agent access" and Task 18
// "Health". Ruling R420 adds "Sources", and the owner's request of
// 2026-11-11 adds "About".

/// SettingsView is the content of the Settings window.
public struct SettingsView: View {
    @ObservedObject var navigation: SettingsNavigation
    let store: any ChoiceStore
    let teller: Teller?
    let login: LoginModel
    let folders: FoldersModel?
    let agent: AgentModel?
    let presenter: Presenter?
    let now: () -> Date
    let notificationsButton: (NotificationsOff) -> Void
    let timeChanged: () -> Void
    let scanOnChange: (Bool) -> Void
    let appearanceChanged: (AppearanceChoice) -> Void
    /// The update model, or nil; the About tab shows its rows only when the
    /// build has update keys (R677).
    let update: UpdateModel?

    /// Makes the window's content. `navigation` holds the tab that shows,
    /// for the life of the app. The General tab keeps the summary time in
    /// `store` and calls `timeChanged` after each change; `login` is the
    /// start at login setting; `teller` holds the switch "Notifications"
    /// (R669) and the macOS state, and `notificationsButton` is the button
    /// of that state. `folders` is the Code folders
    /// tab and `agent` the Agent access tab; nil leaves a tab out, in a
    /// build without the engine, where no command can run. `presenter` gives
    /// the last scan output to the Health tab, which counts ages from `now`
    /// and reads the reasons of the last scan from `store`; nil leaves the
    /// tab out. `scanOnChange` is called with the new state of the switch
    /// "Scan when something changes", and `appearanceChanged` with the new
    /// choice of the setting "Appearance", to apply it to the app. `update`
    /// gives the About tab its update rows (R678).
    public init(
        navigation: SettingsNavigation, store: some ChoiceStore, teller: Teller?, login: LoginModel,
        folders: FoldersModel? = nil, agent: AgentModel? = nil, presenter: Presenter? = nil,
        now: @escaping () -> Date = Date.init,
        notificationsButton: @escaping (NotificationsOff) -> Void,
        timeChanged: @escaping () -> Void,
        scanOnChange: @escaping (Bool) -> Void = { _ in },
        appearanceChanged: @escaping (AppearanceChoice) -> Void = { _ in },
        update: UpdateModel? = nil
    ) {
        self.update = update
        self.navigation = navigation
        self.store = store
        self.teller = teller
        self.login = login
        self.folders = folders
        self.agent = agent
        self.presenter = presenter
        self.now = now
        self.notificationsButton = notificationsButton
        self.timeChanged = timeChanged
        self.scanOnChange = scanOnChange
        self.appearanceChanged = appearanceChanged
    }

    public var body: some View {
        TabView(selection: $navigation.tab) {
            GeneralTab(
                store: store, teller: teller, login: login, notificationsButton: notificationsButton,
                timeChanged: timeChanged, scanOnChange: scanOnChange, appearanceChanged: appearanceChanged
            )
            .tabItem { Label("General", systemImage: "gearshape") }
            .tag(SettingsTab.general)
            if let folders {
                FoldersTab(model: folders)
                    .tabItem { Label("Code Folders", systemImage: "folder") }
                    .tag(SettingsTab.folders)
            }
            if let agent {
                AgentTab(model: agent)
                    .tabItem { Label("Agent Access", systemImage: "sparkles") }
                    .tag(SettingsTab.agent)
            }
            if let presenter {
                HealthTab(presenter: presenter, now: now, store: store, navigation: navigation)
                    .tabItem { Label("Health", systemImage: "stethoscope") }
                    .tag(SettingsTab.health)
            }
            // The sources and their licenses show in every build, also one
            // without the engine: the list is part of the app (R420).
            SourcesTab()
                .tabItem { Label("Sources", systemImage: "books.vertical") }
                .tag(SettingsTab.sources)
            // About runs no engine command (the version comes from the
            // bundle), so it shows in every build.
            AboutTab(update: update)
                .tabItem { Label("About", systemImage: "info.circle") }
                .tag(SettingsTab.about)
        }
        .frame(width: settingsWidth)
        .background(Theme.surface)
        // The anchor sits on the root, not in a tab, so a tab change does
        // not move it, and it records the window for each open (R765).
        .background(SettingsFrontAnchor(front: navigation.front))
        // No color scheme is forced here: the window takes the appearance
        // that the setting "Appearance" gives the whole app (R706), and its
        // native controls and the colors of Theme follow it.
        // The native controls (switches, the picker) take the one accent
        // of the app and not the system blue (R690).
        .tint(Theme.accent)
    }
}
