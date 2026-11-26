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

/// panelOrigin gives the bottom left corner of the panel: centered under the
/// icon, with its top edge 4 points under the icon. Only x is kept 4 points
/// inside the visible frame of the screen of the icon; y is not clamped,
/// because the panel hangs from the menu bar. The icon rectangle is in
/// global screen coordinates, so only the frame of its own screen holds its
/// center, and that screen is used. It gives nil when no screen holds the
/// icon, so the caller does not put the panel at a place that no one can
/// see.
public func panelOrigin(icon: CGRect, panelSize: CGSize, screens: [PanelScreen]) -> CGPoint? {
    let center = CGPoint(x: icon.midX, y: icon.midY)
    guard let screen = screens.first(where: { $0.frame.contains(center) }) else {
        return nil
    }
    let margin: CGFloat = 4
    let low = screen.visibleFrame.minX + margin
    let high = screen.visibleFrame.maxX - panelSize.width - margin
    let x = min(max(icon.midX - panelSize.width / 2, low), high)
    return CGPoint(x: x, y: icon.minY - panelSize.height - margin)
}
