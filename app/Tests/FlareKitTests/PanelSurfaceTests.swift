import AppKit
import Testing

@testable import FlareKit

// The sizes of the window surface (`PanelSurface`, stage 3, O8) are computed:
// its content is the window less its title row, and its pane is the content
// less its list column. The pane of the menu bar panel is its content less
// its own list column.
@Test(arguments: [
    ("the menu bar panel", PanelSurface.menuBar, CGFloat(476)),
    ("the window", .window, 540),
])
func eachSurfaceHasThePaneOfItsContent(name: String, surface: PanelSurface, pane: CGFloat) {
    #expect(surface.widestPane == pane, "\(name)")
}

@Test func theContentOfTheWindowIsTheWindowLessItsTitleRow() {
    #expect(PanelSurface.window.contentSize == CGSize(width: 860, height: 576))
}

// The more menu moves the content to the other surface only when the app
// gave the way to move it, so a render or a walk with no action has no item.
// Each surface offers the way to the other one, with the words of the
// prototype, and each glyph is an SF Symbol that this macOS draws (a name
// with a typo gives no image and an empty slot in the menu).
@MainActor
@Test(arguments: [
    ("the panel keeps the content open in a window", PanelSurface.menuBar, true,
     PanelSurfaceItem(words: "Keep open in a window", symbol: "pin", moves: .window) as PanelSurfaceItem?),
    ("the window goes back to the menu bar", .window, true,
     PanelSurfaceItem(words: "Back to the menu bar", symbol: "menubar.arrow.up.rectangle", moves: .menuBar)),
    ("no action gives no item on the panel", .menuBar, false, nil),
    ("no action gives no item on the window", .window, false, nil),
])
func theMoreMenuMovesTheContentToTheOtherSurface(
    name: String, surface: PanelSurface, canMove: Bool, want: PanelSurfaceItem?
) {
    let item = panelSurfaceItem(on: surface, canMove: canMove)
    #expect(item == want, "\(name)")
    if let item {
        #expect(item.moves != surface, "\(name)")
        #expect(NSImage(systemSymbolName: item.symbol, accessibilityDescription: nil) != nil, "\(name)")
    }
}

// "Flare status" of the more menu has a glyph that this macOS draws, as the
// item that moves the content has, so the item never shows an empty slot.
@MainActor
@Test func theGlyphOfFlareStatusIsDrawn() {
    #expect(NSImage(systemSymbolName: PanelMenuActions.statusSymbol, accessibilityDescription: nil) != nil)
    #expect(NSImage(systemSymbolName: PanelMenuActions.advisoriesSymbol, accessibilityDescription: nil) != nil)
}
