import Combine

// Which tab the Settings window shows (app stages 3 and 4 plan, Task 14;
// ruling R193). The app owns one navigation for its whole life, so the gear
// opens the tab that the person last saw, and the "Learn more" link of the
// popover footer (Task 18) can open the Health tab.

/// SettingsTab is one tab of the Settings window. Task 14 builds General;
/// Tasks 16 to 18 add Code folders, Agent access and Health, ruling R420
/// adds Sources, and the owner's request of 2026-11-11 adds About.
public enum SettingsTab: Hashable, Sendable {
    case general, folders, agent, health, sources, about
}

/// SettingsNavigation holds the tab that the Settings window shows.
@MainActor
public final class SettingsNavigation: ObservableObject {
    /// The tab that shows; General until the person picks another.
    @Published public var tab: SettingsTab
    /// The part that the Health tab scrolls to when it shows next, or at
    /// once when it shows already (R676). The tab clears it once it has
    /// scrolled, so a later visit keeps the person's own place.
    @Published public var healthPart: HealthPart?
    /// Opens the window and brings it to the front (R765). It lives here
    /// because every place that opens Settings and the window's own content
    /// already hold this navigation.
    public let front = SettingsFront()

    /// Makes a navigation that starts on `tab`.
    public init(tab: SettingsTab = .general) {
        self.tab = tab
    }
}
