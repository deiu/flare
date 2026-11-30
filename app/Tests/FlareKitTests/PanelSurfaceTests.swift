import Foundation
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

// Only the panel gives its control to an open of Settings, so only the panel
// closes for Settings. The window is made to stay open beside other windows,
// and with no control `SettingsFront.open` calls no dismiss either.
@MainActor
@Test(arguments: [
    ("the menu bar gives its control back", PanelSurface.menuBar, true, true),
    ("the window gives no control", .window, true, false),
    ("no control stays none", .menuBar, false, false),
])
func onlyThePanelClosesForSettings(name: String, surface: PanelSurface, hasControl: Bool, givesIt: Bool) {
    let control = SurfacePopover()
    let got = settingsPopover(hasControl ? control : nil, on: surface)
    let want: SurfacePopover? = givesIt ? control : nil
    #expect((got as AnyObject?) === want, "\(name)")
}

/// SurfacePopover is a panel control with no behavior: the choice of
/// `settingsPopover` reads only its identity.
@MainActor
private final class SurfacePopover: PopoverControl {
    func shows() -> Bool { true }
    func close() {}
    func closed() {}
    func state() -> String { "fake" }
}
