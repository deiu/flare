import SwiftUI

// The surface of the content of Flare's panel (plan of the two-part panel,
// stage 3, O8, "Keep open in a window"). The app has one content view, the
// one `NSHostingView` of `MenuBarController`, and it shows on one surface at a
// time: the panel under the menu bar icon, or a normal titled window that
// stays open beside other apps. The view moves between the two, so its state
// (the scroll places, the open folders, the search and the status view) comes
// along. Three things differ on the window: the sizes, what happens when the
// surface stops being key (`panelDuties` in MenuBar/PanelLeave.swift), and
// how Settings opens (`settingsPopover`).

/// PanelSurface is where the content of the panel shows.
public enum PanelSurface: Sendable {
    /// The panel under the menu bar icon (M20).
    case menuBar
    /// The titled window of "Keep open in a window" (O8).
    case window

    /// The width of the list column. Each surface keeps its own width at
    /// every size, and the pane takes the rest.
    var listWidth: CGFloat {
        switch self {
        case .menuBar: return Theme.listWidth
        case .window: return Theme.windowListWidth
        }
    }

    /// The size of the content at its full size. The panel is smaller on a
    /// small screen (`panelSize`), never larger. The window's title row is
    /// not part of the content, so the content is the window less that row.
    var contentSize: CGSize {
        switch self {
        case .menuBar: return Theme.panelSize
        case .window: return CGSize(width: Theme.windowWidth, height: Theme.windowHeight - Theme.windowTitleHeight)
        }
    }

    /// The widest that the pane can be: the content less the list column.
    /// The line counts of the command boxes (`commandLineChars`) are worked
    /// out at this width, so a narrower pane only wraps sooner. A wider pane
    /// holds more characters in a line, and then "Show the full command"
    /// could show with nothing more to show. So the counts of the window
    /// (61, 54 and 56) are true only while its content is at most 860 points
    /// wide. The window must not be resizable for this reason; a window that
    /// could grow must take the count from the width that the view really
    /// has.
    var widestPane: CGFloat { contentSize.width - listWidth }

    /// Whether the content draws a hairline at its top edge. The prototype's
    /// window has a title row with the `line` border under it (`.titlebar`);
    /// the panel has no title row, so no line.
    var drawsTopHairline: Bool { self == .window }
}

extension EnvironmentValues {
    /// The surface that shows the content of the panel, `.menuBar` unless
    /// the one who places the hosting view says otherwise. It is an
    /// environment value because the surface is a fact of where the hosting
    /// view sits, not of the state of the app: the controller that moves the
    /// one hosting view between the panel and the window sets it from
    /// outside, with no new view identity, so the state of the views stays,
    /// and a render test sets it the same way.
    @Entry public var panelSurface: PanelSurface = .menuBar
}

/// settingsPopover is the panel control that an open of Settings from
/// `surface` gives to `SettingsFront.open`. The panel sits at the level of a
/// pop-up menu and would cover Settings, so it gives its control and closes
/// (R765, R794). The window is made to stay open beside other windows, so it
/// gives none. `SettingsFront.open` calls its `dismiss` only when it gets a
/// control, so this one choice also keeps SwiftUI's `dismiss` from closing
/// the titled window that hosts the view.
func settingsPopover(_ popover: (any PopoverControl)?, on surface: PanelSurface) -> (any PopoverControl)? {
    switch surface {
    case .menuBar: return popover
    case .window: return nil
    }
}

/// PanelSurfaceItem is the item of the more menu that moves the content to
/// the other surface: its words, its glyph and the surface that it moves the
/// content to.
struct PanelSurfaceItem: Equatable {
    let words: String
    /// The SF Symbol of the item.
    let symbol: String
    /// The surface that a press moves the content to.
    let moves: PanelSurface
}

/// panelSurfaceItem gives the item of the more menu that moves the content
/// to the other surface, or nil when the app gave no way to move it
/// (`canMove`), as in the render tests and the walks. The words and the
/// glyphs are those of the prototype's more menu: "Keep open in a window"
/// with a pin on the panel, and "Back to the menu bar" on the window. The
/// prototype's glyph of the way back is a picture in a picture; the item
/// takes the menu bar with its arrow up, which says where the content goes.
/// The item has no key, as in the prototype. The more menu shows in every
/// state of the panel, also with a notice, so the rule does not read the
/// state.
func panelSurfaceItem(on surface: PanelSurface, canMove: Bool) -> PanelSurfaceItem? {
    guard canMove else { return nil }
    switch surface {
    case .menuBar: return PanelSurfaceItem(words: "Keep open in a window", symbol: "pin", moves: .window)
    case .window:
        return PanelSurfaceItem(words: "Back to the menu bar", symbol: "menubar.arrow.up.rectangle", moves: .menuBar)
    }
}
