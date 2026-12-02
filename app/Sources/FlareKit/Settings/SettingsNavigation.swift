// The tabs of Settings (app stages 3 and 4 plan, Task 14; ruling R193).
// Settings shows in the pane of the panel (R838), and `PanelModel.settings`
// holds the tab that shows. The tab is not stored: each launch starts on
// General.

/// SettingsTab is one tab of Settings. Task 14 builds General; Tasks 16 and
/// 17 add Code folders and Agent access, ruling R420 adds Sources, and the
/// owner's request of 2026-11-11 adds About. The Health tab of Task 18 left
/// Settings with plan Task 12 of the two-part panel (O3): the status view of
/// the panel shows its page.
public enum SettingsTab: Hashable, Sendable {
    case general, folders, agent, sources, about
}
