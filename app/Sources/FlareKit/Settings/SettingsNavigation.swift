import Combine

// Which tab the Settings window shows (app stages 3 and 4 plan, Task 14;
// ruling R193). The app owns one navigation for its whole life, so
// "Settings…" opens the tab that the person last saw, and "Add folders…"
// can open the Code Folders tab. The navigation is not stored: each launch
// starts on General.

/// SettingsTab is one tab of the Settings window. Task 14 builds General;
/// Tasks 16 and 17 add Code folders and Agent access, ruling R420 adds
/// Sources, and the owner's request of 2026-11-11 adds About. The Health
/// tab of Task 18 left Settings with plan Task 12 of the two-part panel
/// (O3): the status view of the panel shows its page.
public enum SettingsTab: Hashable, Sendable {
    case general, folders, agent, sources, about
}

/// SettingsNavigation holds the tab that the Settings window shows.
@MainActor
public final class SettingsNavigation: ObservableObject {
    /// The tab that shows; General until the person picks another.
    @Published public var tab: SettingsTab
    /// Opens the window and brings it to the front (R765). It lives here
    /// because every place that opens Settings and the window's own content
    /// already hold this navigation.
    public let front: SettingsFront

    /// Makes a navigation that starts on `tab`. The app gives no front, so
    /// the real one acts; a test that hosts the Settings content in a window
    /// gives a front with a fake system and a disabled log, so that the
    /// anchor's join writes no line to the owner's log.
    public init(tab: SettingsTab = .general, front: SettingsFront = SettingsFront()) {
        self.tab = tab
        self.front = front
    }
}
