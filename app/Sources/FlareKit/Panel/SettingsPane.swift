import SwiftUI

// Settings in the pane (ruling R838, point 6): the tab strip at the top, the
// selected tab under it, which scrolls in the height that is left, then the
// note of an Ignore and the bar with "Done", which `Pane` adds, as for the
// status view. It covers every other pane while it shows
// (`PanelModel.settings`). The tabs take the width that the pane gives: 476
// points on the panel, 540 on the window of "Keep open in a window", and 388
// on the narrowest panel that `panelSize` gives.

/// SettingsParts is what the tabs of Settings need from the app, as one value
/// that the app passes through `PanelView` to the pane: the store of the
/// General tab, the teller of its switch "Notifications", the login model,
/// the models of Code Folders and Agent Access (nil in a bundle with no
/// engine, where no command can run, and then those tabs do not show), the
/// update model of About, and the callbacks of General.
public struct SettingsParts {
    let store: any ChoiceStore
    let teller: Teller?
    let login: LoginModel
    let folders: FoldersModel?
    let agent: AgentModel?
    let notificationsButton: (NotificationsOff) -> Void
    let timeChanged: () -> Void
    let scanOnChange: (Bool) -> Void
    let appearanceChanged: (AppearanceChoice) -> Void
    let update: UpdateModel?

    /// Makes the parts. The General tab keeps the summary time in `store`
    /// and calls `timeChanged` after each change; `teller` holds the switch
    /// "Notifications" (R669) and the macOS state, and `notificationsButton`
    /// is the button of that state. `scanOnChange` is called with the new
    /// state of the switch "Scan when something changes", and
    /// `appearanceChanged` with the new choice of "Appearance". `update` gives
    /// the About tab its update rows (R678).
    public init(
        store: some ChoiceStore, teller: Teller?, login: LoginModel, folders: FoldersModel?, agent: AgentModel?,
        notificationsButton: @escaping (NotificationsOff) -> Void, timeChanged: @escaping () -> Void,
        scanOnChange: @escaping (Bool) -> Void, appearanceChanged: @escaping (AppearanceChoice) -> Void,
        update: UpdateModel?
    ) {
        self.store = store
        self.teller = teller
        self.login = login
        self.folders = folders
        self.agent = agent
        self.notificationsButton = notificationsButton
        self.timeChanged = timeChanged
        self.scanOnChange = scanOnChange
        self.appearanceChanged = appearanceChanged
        self.update = update
    }
}

/// SettingsPane is the strip and the selected tab of Settings in the pane.
struct SettingsPane: View {
    @ObservedObject var model: PanelModel
    /// What the tabs need; nil (a render test of the panel) shows only the
    /// tabs that need nothing of the app, Sources and About.
    let parts: SettingsParts?
    var networkSettings: (() -> Void)? = nil
    /// The width of the pane, which decides whether the strip shows its
    /// glyphs (`settingsStripShowsGlyphs`). It starts at the widest pane, and
    /// the first layout gives the real width before the first draw.
    @State private var width = PanelSurface.window.widestPane

    var body: some View {
        let items = settingsTabItems(
            selected: model.settings?.tab ?? .general, general: parts != nil, folders: parts?.folders != nil,
            agent: parts?.agent != nil)
        let shown = items.first(where: \.selected)?.tab ?? .sources
        VStack(spacing: 0) {
            SettingsTabStrip(items: items, glyphs: settingsStripShowsGlyphs(width: width)) { tab in
                pressSettingsTab(tab, model: model)
            }
            tab(shown)
                // Each tab starts at its top at each tab change (R838, point
                // 6): a tab is a new view with a new scroll, also when two
                // tabs would have one type. An open of Settings makes the
                // whole pane anew, because `Pane` shows it only while
                // Settings shows.
                .id(shown)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        // The tint is for what macOS still draws in a tab, such as the menus,
        // so it takes the one accent of the app and not the system blue
        // (R690).
        .tint(Theme.accent)
    }

    /// tab is the content of `tab`, a tab of the strip. The strip shows a tab
    /// only with what it needs (`settingsTabItems`), so a branch with no part
    /// cannot run; the view builder still needs each part unwrapped.
    @ViewBuilder private func tab(_ tab: SettingsTab) -> some View {
        switch tab {
        case .general:
            if let parts {
                GeneralTab(
                    store: parts.store, teller: parts.teller, login: parts.login,
                    notificationsButton: parts.notificationsButton, timeChanged: parts.timeChanged,
                    scanOnChange: parts.scanOnChange, appearanceChanged: parts.appearanceChanged,
                    networkSettings: networkSettings)
            }
        case .folders:
            if let folders = parts?.folders { FoldersTab(model: folders) }
        case .agent:
            if let agent = parts?.agent { AgentTab(model: agent, question: model.accessQuestion) }
        case .sources:
            // The sources and their licenses show in every build, also one
            // without the engine: the list is part of the app (R420).
            SourcesTab()
        case .about:
            // About runs no engine command (the version comes from the
            // bundle), so it shows in every build.
            AboutTab(update: parts?.update)
        }
    }
}
