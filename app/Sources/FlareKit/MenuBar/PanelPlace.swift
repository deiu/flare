import CoreGraphics

/// PanelScreen is the two rectangles of one screen that the place of the
/// panel needs. It holds no NSScreen, so a test can make any layout of
/// screens (ruling R794).
public struct PanelScreen: Sendable, Equatable {
    /// The whole screen, the menu bar included.
    public let frame: CGRect
    /// The screen without the menu bar and the Dock.
    public let visibleFrame: CGRect

    public init(frame: CGRect, visibleFrame: CGRect) {
        self.frame = frame
        self.visibleFrame = visibleFrame
    }
}

/// panelTopGap is the room between the line that the panel hangs from
/// (`panelHangLine`) and the top of the panel. The prototype's panel starts 6
/// points under its menu bar (34 under a bar of 28), so the panel reads as a
/// window of its own and not as a part of the menu bar.
private let panelTopGap: CGFloat = 6

/// panelEdgeMargin is the least room between the panel and an edge of the
/// visible frame of its screen: the two sides and the bottom. The visible
/// frame leaves out the Dock, so the margin also keeps the panel off the
/// Dock.
private let panelEdgeMargin: CGFloat = 4

/// panelOrigin gives the bottom left corner of the panel: centered under the
/// icon, with its top edge `panelTopGap` under the line of `panelHangLine`.
/// Only x is kept 4 points inside the visible frame of the screen of the
/// icon; y is not clamped, because the panel hangs from the menu bar, and
/// `panelSize` keeps the height in the room under the same line, so the
/// bottom goes under the Dock only at the least height (B7), and below the
/// frame of the screen itself when less than 426 points are between the line
/// and the bottom of the screen. The icon rectangle is in global screen
/// coordinates, so only the frame of its own screen holds its center, and
/// that screen is used. It gives nil when no screen holds the icon, so the
/// caller does not put the panel at a place that no one can see.
public func panelOrigin(icon: CGRect, panelSize: CGSize, screens: [PanelScreen]) -> CGPoint? {
    guard let screen = iconScreen(icon, in: screens) else {
        return nil
    }
    let low = screen.visibleFrame.minX + panelEdgeMargin
    let high = screen.visibleFrame.maxX - panelSize.width - panelEdgeMargin
    let x = min(max(icon.midX - panelSize.width / 2, low), high)
    let top = panelHangLine(icon: icon, screen: screen) - panelTopGap
    return CGPoint(x: x, y: top - panelSize.height)
}

/// panelSize gives the size of the two-part panel on the screen of the icon
/// (M20, B7, R803): 780 by 580 points, narrower when the visible frame is
/// less than 788 wide, and lower when the room between the line of
/// `panelHangLine` and the bottom of the visible frame (the Dock) is less
/// than 590, so the panel keeps `panelTopGap` under the line and 4 points to
/// the Dock. It is never lower than 420, because below that the list and the
/// pane show too little to use; then the top still hangs `panelTopGap` under
/// the line (`panelOrigin`), and the bottom may go under the Dock, or below
/// the frame of the screen when less than 426 points are between the line
/// and the bottom of the screen (B7). The width comes first, so the x rule
/// of `panelOrigin` always has room for the panel. It gives nil when no
/// screen holds the icon, as `panelOrigin` does.
public func panelSize(icon: CGRect, screens: [PanelScreen]) -> CGSize? {
    guard let screen = iconScreen(icon, in: screens) else {
        return nil
    }
    let width = min(Theme.panelWidth, screen.visibleFrame.width - 2 * panelEdgeMargin)
    let line = panelHangLine(icon: icon, screen: screen)
    let room = line - panelTopGap - screen.visibleFrame.minY - panelEdgeMargin
    let height = max(Theme.panelMinHeight, min(Theme.panelHeight, room))
    return CGSize(width: width, height: height)
}

/// panelHangLine gives the line that the panel hangs from: the lower of the
/// bottom of the icon and the top of the visible frame of the icon's screen.
/// On a screen with a notch the icon rectangle ends some points above the
/// bottom of the menu bar, so the bottom of the icon alone would put the top
/// of the panel inside the menu bar. With a menu bar that hides itself the
/// visible frame goes to the top of the screen, and the icon is the line.
/// `panelOrigin` and `panelSize` both take it, so the height of the panel is
/// the room under the line that the panel hangs from.
private func panelHangLine(icon: CGRect, screen: PanelScreen) -> CGFloat {
    min(icon.minY, screen.visibleFrame.maxY)
}

/// iconScreen gives the screen whose whole frame holds the center of the
/// icon, the one rule of the place and of the size. The icon rectangle is in
/// global screen coordinates, so only the frame of its own screen holds it.
private func iconScreen(_ icon: CGRect, in screens: [PanelScreen]) -> PanelScreen? {
    let center = CGPoint(x: icon.midX, y: icon.midY)
    return screens.first { $0.frame.contains(center) }
}

/// panelWindowFrame gives the frame of the window of "Keep open in a window"
/// at its first show (O8): its top-left corner at `topLeft`, the corner that
/// `MenuBarController.topLeft` gives under the menu bar icon, moved only as
/// far as needed to keep the frame inside the visible frame of the screen
/// that holds that corner, so no part of it starts under the Dock or off the
/// screen. A frame larger than the visible frame keeps its top and left
/// edges inside, because the title bar is where the person moves and closes
/// the window. It gives nil when no screen holds the corner. Later shows keep
/// the place where the person left the window (its frame autosave name).
public func panelWindowFrame(topLeft: CGPoint, size: CGSize, screens: [PanelScreen]) -> CGRect? {
    guard let screen = screens.first(where: { $0.frame.contains(topLeft) }) else {
        return nil
    }
    let visible = screen.visibleFrame
    let x = max(min(topLeft.x, visible.maxX - size.width), visible.minX)
    let top = min(max(topLeft.y, visible.minY + size.height), visible.maxY)
    return CGRect(x: x, y: top - size.height, width: size.width, height: size.height)
}
