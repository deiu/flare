import SwiftUI

// The Settings window (app stages 3 and 4 plan, Task 14; ruling R193): a
// SwiftUI Settings scene with one tab per part. The open panel of the code
// folders needs a real window, and the panel closes when another window
// takes the focus. Task 14 builds General, Task 16 "Code folders" and Task
// 17 "Agent access". Ruling R420 adds "Sources", and the owner's request of
// 2026-11-11 adds "About". The Health tab of Task 18 left with plan Task 12
// of the two-part panel (O3): the status view of the panel shows its page.

/// SettingsView is the content of the Settings window.
public struct SettingsView: View {
    @ObservedObject var navigation: SettingsNavigation
    let store: any ChoiceStore
    let teller: Teller?
    let login: LoginModel
    let folders: FoldersModel?
    let agent: AgentModel?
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
    /// of that state. `folders` is the Code folders tab and `agent` the
    /// Agent access tab; nil leaves a tab out, in a build without the
    /// engine, where no command can run. `scanOnChange` is called with the
    /// new state of the switch "Scan when something changes", and
    /// `appearanceChanged` with the new choice of the setting "Appearance",
    /// to apply it to the app. `update` gives the About tab its update rows
    /// (R678).
    public init(
        navigation: SettingsNavigation, store: some ChoiceStore, teller: Teller?, login: LoginModel,
        folders: FoldersModel? = nil, agent: AgentModel? = nil,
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
        .background(Theme.ink1)
        // The anchor sits on the root, not in a tab, so a tab change does
        // not move it, and it records the window for each open (R765).
        .background(SettingsFrontAnchor(front: navigation.front))
        // No color scheme is forced here: the window takes the appearance
        // that the setting "Appearance" gives the whole app (R706), and the
        // colors of Theme follow it.
        // The switches, the segments, the time field and the menu of
        // "Connect an agent" are drawn with Theme (`Views/FormControls.swift`).
        // The tint is for what macOS still draws, such as the tab bar and
        // the menus, so it takes the one accent of the app and not the
        // system blue (R690; plan of the two-part panel, Task 13).
        .tint(Theme.accent)
    }
}
