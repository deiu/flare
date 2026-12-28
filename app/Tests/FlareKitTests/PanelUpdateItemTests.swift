import AppKit
import Testing

@testable import FlareKit

// The more menu offers an update item only in a release build (`isOn` true,
// R677): "Check for updates" while no update waits, or "Update to Flare
// <version>…" once a probe has found one. Both dim while a check is already
// running (`canCheck` false), and every glyph must be an SF Symbol that this
// macOS draws so the menu never shows an empty slot.
@MainActor
@Test(arguments: [
    ("a release build with no ready update checks now", nil, true, true,
     PanelUpdateItem(words: UpdateWords.checkNow, symbol: "arrow.clockwise.circle", enabled: true) as PanelUpdateItem?),
    ("a release build dims Check for updates while a check runs", nil, true, false,
     PanelUpdateItem(words: UpdateWords.checkNow, symbol: "arrow.clockwise.circle", enabled: false)),
    ("a ready update takes the slot with its version", "0.7.1", true, true,
     PanelUpdateItem(words: "Update to Flare 0.7.1…", symbol: "arrow.up.circle", enabled: true)),
    ("a ready update dims while a check runs", "0.7.1", true, false,
     PanelUpdateItem(words: "Update to Flare 0.7.1…", symbol: "arrow.up.circle", enabled: false)),
    ("a local build shows no update item", nil, false, false, nil),
    ("a local build hides the item even with a version and canCheck on", "0.7.1", false, true, nil),
] as [(String, String?, Bool, Bool, PanelUpdateItem?)])
func theMoreMenuOffersTheUpdateItemOnlyInAReleaseBuild(
    name: String, ready: String?, isOn: Bool, canCheck: Bool, want: PanelUpdateItem?
) {
    let item = panelUpdateItem(ready: ready, isOn: isOn, canCheck: canCheck)
    #expect(item == want, "\(name)")
    if let item {
        #expect(NSImage(systemSymbolName: item.symbol, accessibilityDescription: nil) != nil, "\(name)")
    }
}
