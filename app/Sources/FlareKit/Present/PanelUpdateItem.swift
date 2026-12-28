import Foundation

// The update item of the more menu in the list header. A release build can
// check for updates on demand from the menu (matching the About tab) or
// install an update that an hourly probe already found; a local build has no
// update keys and shows no update controls at all (R677).

/// PanelUpdateItem is the update item of the more menu: its words, its glyph
/// and whether it can start a check now.
struct PanelUpdateItem: Equatable {
    let words: String
    /// The SF Symbol of the item.
    let symbol: String
    /// False while a check or an update is already running, so the menu item
    /// dims in step with the About button (`UpdateModel.canCheck`).
    let enabled: Bool
}

/// panelUpdateItem gives the update item of the more menu, or nil when this
/// build does not check for updates (`isOn` false, R677). While a probe has
/// found a version (`ready`), the item offers "Update to Flare <version>…";
/// otherwise it offers "Check for updates". Both start the same Sparkle
/// check (`UpdateModel.checkNow`), so they share one slot and both follow
/// `canCheck`.
func panelUpdateItem(ready: String?, isOn: Bool, canCheck: Bool) -> PanelUpdateItem? {
    guard isOn else { return nil }
    if let ready {
        return PanelUpdateItem(words: "Update to Flare \(ready)…", symbol: "arrow.up.circle", enabled: canCheck)
    }
    return PanelUpdateItem(words: UpdateWords.checkNow, symbol: "arrow.clockwise.circle", enabled: canCheck)
}
