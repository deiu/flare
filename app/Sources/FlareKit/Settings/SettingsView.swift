import SwiftUI

// The Settings window (app stages 3 and 4 plan, Task 14; ruling R193): a
// SwiftUI Settings scene with one tab per part. The open panel of the code
// folders and the long error lines of the Health page need a real window,
// and the popover closes when another window takes the focus. Task 14 builds
// General; Tasks 16 to 18 add "Code folders", "Agent access" and "Health".

/// SettingsView is the content of the Settings window.
public struct SettingsView: View {
    @ObservedObject var navigation: SettingsNavigation
    let store: any ChoiceStore
    let teller: Teller?
    let login: LoginModel
    let notificationsButton: (NotificationsOff) -> Void
    let timeChanged: () -> Void

    /// Makes the window's content. `navigation` holds the tab that shows,
    /// for the life of the app. The General tab keeps the summary time in
    /// `store` and calls `timeChanged` after each change; `login` is the
    /// start at login setting; `teller` and `notificationsButton` give the
    /// notification state and its button.
    public init(
        navigation: SettingsNavigation, store: some ChoiceStore, teller: Teller?, login: LoginModel,
        notificationsButton: @escaping (NotificationsOff) -> Void, timeChanged: @escaping () -> Void
    ) {
        self.navigation = navigation
        self.store = store
        self.teller = teller
        self.login = login
        self.notificationsButton = notificationsButton
        self.timeChanged = timeChanged
    }

    public var body: some View {
        TabView(selection: $navigation.tab) {
            GeneralTab(
                store: store, teller: teller, login: login, notificationsButton: notificationsButton,
                timeChanged: timeChanged
            )
            .tabItem { Label("General", systemImage: "gearshape") }
            .tag(SettingsTab.general)
        }
        .frame(width: settingsWidth)
        .background(Theme.surface)
        // Board D is dark, and the popover is dark on a light Mac too
        // (Theme), so the window and its native controls are dark as well.
        .preferredColorScheme(.dark)
    }
}
