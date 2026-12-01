import CoreGraphics
import Testing

@testable import FlareKit

// The place of the panel under the icon (ruling R794, spec "Open"), and its
// size (M20, R803). The first numbers are those of a 14 inch screen with a
// notch and a menu bar of 34 points. The panel hangs 6 points under the lower
// of the bottom of the icon and the bottom of the menu bar.

private let mainScreen = PanelScreen(
    frame: CGRect(x: 0, y: 0, width: 1512, height: 982),
    visibleFrame: CGRect(x: 0, y: 0, width: 1512, height: 948))
private let secondScreen = PanelScreen(
    frame: CGRect(x: 1512, y: 0, width: 1920, height: 1080),
    visibleFrame: CGRect(x: 1512, y: 0, width: 1920, height: 1050))
/// shortScreen has 500 points between the bottom of an icon at y 530 and the
/// top of its Dock at y 30.
private let shortScreen = PanelScreen(
    frame: CGRect(x: 0, y: 0, width: 1280, height: 564),
    visibleFrame: CGRect(x: 0, y: 30, width: 1280, height: 500))
/// lowScreen has 300 points between the bottom of an icon at y 330 and the
/// top of its Dock at y 30 (B7). Its frame starts at y 0, so a panel of the
/// least height goes below the frame of the screen; no Mac screen of today
/// is this low.
private let lowScreen = PanelScreen(
    frame: CGRect(x: 0, y: 0, width: 1024, height: 364),
    visibleFrame: CGRect(x: 0, y: 30, width: 1024, height: 300))
/// narrowScreen has a visible frame of 700 points wide.
private let narrowScreen = PanelScreen(
    frame: CGRect(x: 0, y: 0, width: 700, height: 900),
    visibleFrame: CGRect(x: 0, y: 0, width: 700, height: 866))
/// The icons of those screens, each in its menu bar.
private let shortIcon = CGRect(x: 600, y: 530, width: 29, height: 29)
private let lowIcon = CGRect(x: 500, y: 330, width: 29, height: 29)
private let narrowIcon = CGRect(x: 300, y: 870, width: 29, height: 29)
private let middleIcon = CGRect(x: 869, y: 951.5, width: 29, height: 29)
/// notchIcon is the icon rectangle that a screen with a notch gives: it ends
/// at y 954, 6 points above the bottom of the menu bar at y 948, as measured
/// on such a screen.
private let notchIcon = CGRect(x: 869, y: 954, width: 29, height: 22)
/// flatScreen has a menu bar of 24 points and no notch: the icon ends at the
/// bottom of the menu bar.
private let flatScreen = PanelScreen(
    frame: CGRect(x: 0, y: 0, width: 1440, height: 900),
    visibleFrame: CGRect(x: 0, y: 0, width: 1440, height: 876))
private let flatIcon = CGRect(x: 700, y: 876, width: 29, height: 24)
/// hiddenBarScreen has a menu bar that hides itself: the visible frame goes
/// to the top of the screen, and the shown menu bar lies over it.
private let hiddenBarScreen = PanelScreen(
    frame: CGRect(x: 0, y: 0, width: 1512, height: 982),
    visibleFrame: CGRect(x: 0, y: 0, width: 1512, height: 982))
private let hiddenBarIcon = CGRect(x: 869, y: 954, width: 29, height: 22)

private struct PlaceRow: Sendable, CustomTestStringConvertible {
    let name: String
    let icon: CGRect
    let screens: [PanelScreen]
    let expected: CGPoint?
    /// The size of the panel: a small one for the rule alone, or the size
    /// that `panelSize` gives on that screen (M20).
    var size = CGSize(width: 220, height: 140)

    var testDescription: String { name }
}

private let placeRows: [PlaceRow] = [
    PlaceRow(name: "an icon in the middle centers the panel under it", icon: CGRect(x: 869, y: 951.5, width: 29, height: 29), screens: [mainScreen], expected: CGPoint(x: 773.5, y: 802)),
    PlaceRow(name: "an icon near the right edge keeps the panel inside", icon: CGRect(x: 1490, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 1288, y: 802)),
    PlaceRow(name: "an icon near the left edge keeps the panel inside", icon: CGRect(x: 10, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 4, y: 802)),
    PlaceRow(name: "an icon on a second screen places the panel on that screen", icon: CGRect(x: 3000, y: 1051.5, width: 29, height: 29), screens: [mainScreen, secondScreen], expected: CGPoint(x: 2904.5, y: 904)),
    PlaceRow(name: "an icon on no screen gives no place", icon: CGRect(x: -5000, y: 951.5, width: 29, height: 29), screens: [mainScreen], expected: nil),
    PlaceRow(name: "the full panel under an icon in the middle", icon: middleIcon, screens: [mainScreen], expected: CGPoint(x: 493.5, y: 362), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "an icon that ends inside the menu bar of a notch hangs the panel 6 points under the bar", icon: notchIcon, screens: [mainScreen], expected: CGPoint(x: 493.5, y: 362), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "an icon that ends at the bottom of the menu bar hangs the panel 6 points under it", icon: flatIcon, screens: [flatScreen], expected: CGPoint(x: 324.5, y: 290), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "a menu bar that hides itself hangs the panel 6 points under the icon", icon: hiddenBarIcon, screens: [hiddenBarScreen], expected: CGPoint(x: 493.5, y: 368), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "the full panel near the right edge stays inside", icon: CGRect(x: 1490, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 728, y: 362), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "the full panel near the left edge stays inside", icon: CGRect(x: 10, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 4, y: 362), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "the full panel on a second screen stays on that screen", icon: CGRect(x: 3400, y: 1051.5, width: 29, height: 29), screens: [mainScreen, secondScreen], expected: CGPoint(x: 2648, y: 464), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "a room of 500 puts the bottom 4 points over the Dock", icon: shortIcon, screens: [shortScreen], expected: CGPoint(x: 224.5, y: 34), size: CGSize(width: 780, height: 490)),
    PlaceRow(name: "a room of 300 puts the bottom below the screen frame (B7)", icon: lowIcon, screens: [lowScreen], expected: CGPoint(x: 124.5, y: -96), size: CGSize(width: 780, height: 420)),
    PlaceRow(name: "a panel as wide as a narrow screen allows sits 4 points in", icon: narrowIcon, screens: [narrowScreen], expected: CGPoint(x: 4, y: 280), size: CGSize(width: 692, height: 580)),
]

@Test(arguments: placeRows)
fileprivate func eachIconGivesItsPanelPlace(row: PlaceRow) {
    let origin = panelOrigin(icon: row.icon, panelSize: row.size, screens: row.screens)
    #expect(origin == row.expected)
}

private struct SizeRow: Sendable, CustomTestStringConvertible {
    let name: String
    let icon: CGRect
    let screens: [PanelScreen]
    let expected: CGSize?

    var testDescription: String { name }
}

// The size of the panel on the screen of the icon (M20, B7, R803): 780 by
// 580, lower when the room under the line that the panel hangs from is
// short, never under 420, and narrower on a narrow screen.
private let sizeRows: [SizeRow] = [
    SizeRow(name: "a 14 inch screen gives the full panel", icon: middleIcon, screens: [mainScreen], expected: CGSize(width: 780, height: 580)),
    SizeRow(name: "a room of 500 under the icon gives 490 high", icon: shortIcon, screens: [shortScreen], expected: CGSize(width: 780, height: 490)),
    SizeRow(name: "an icon that ends inside the menu bar counts the room from the bottom of the bar", icon: CGRect(x: 600, y: 540, width: 29, height: 22), screens: [shortScreen], expected: CGSize(width: 780, height: 490)),
    SizeRow(name: "a room of 300 under the icon gives the least height (B7)", icon: lowIcon, screens: [lowScreen], expected: CGSize(width: 780, height: 420)),
    SizeRow(name: "a visible width of 700 gives 692 wide", icon: narrowIcon, screens: [narrowScreen], expected: CGSize(width: 692, height: 580)),
    SizeRow(name: "the screen of the icon decides, not the first screen", icon: shortIcon, screens: [narrowScreen.moved(by: -2000), shortScreen], expected: CGSize(width: 780, height: 490)),
    SizeRow(name: "an icon on no screen gives no size", icon: CGRect(x: -5000, y: 951.5, width: 29, height: 29), screens: [mainScreen], expected: nil),
]

@Test(arguments: sizeRows)
fileprivate func eachIconGivesItsPanelSize(row: SizeRow) {
    #expect(panelSize(icon: row.icon, screens: row.screens) == row.expected)
}

extension PanelScreen {
    /// moved gives this screen moved left by `dx` points, as a second screen
    /// at the left of the main one.
    fileprivate func moved(by dx: CGFloat) -> PanelScreen {
        PanelScreen(frame: frame.offsetBy(dx: dx, dy: 0), visibleFrame: visibleFrame.offsetBy(dx: dx, dy: 0))
    }
}

private struct WindowFrameRow: Sendable, CustomTestStringConvertible {
    let name: String
    let topLeft: CGPoint
    let screens: [PanelScreen]
    let expected: CGRect?

    var testDescription: String { name }
}

/// windowSize is the frame of the window of "Keep open in a window": the
/// content of 860 by 576 and a title bar of 28.
private let windowSize = CGSize(width: 860, height: 604)

// The first place of the window of "Keep open in a window" (O8): its top-left
// corner under the icon, moved only as far as needed to stay inside the
// visible frame of the screen of that corner.
private let windowFrameRows: [WindowFrameRow] = [
    WindowFrameRow(name: "a corner with room keeps the window there", topLeft: CGPoint(x: 300, y: 944), screens: [mainScreen], expected: CGRect(x: 300, y: 340, width: 860, height: 604)),
    WindowFrameRow(name: "a corner near the right edge moves the window left", topLeft: CGPoint(x: 1000, y: 944), screens: [mainScreen], expected: CGRect(x: 652, y: 340, width: 860, height: 604)),
    WindowFrameRow(name: "a corner low on the screen moves the window up into the visible frame", topLeft: CGPoint(x: 1600, y: 300), screens: [mainScreen, secondScreen], expected: CGRect(x: 1600, y: 0, width: 860, height: 604)),
    WindowFrameRow(name: "a window taller than the visible frame keeps its top inside", topLeft: CGPoint(x: 100, y: 526), screens: [shortScreen], expected: CGRect(x: 100, y: -74, width: 860, height: 604)),
    WindowFrameRow(name: "a window wider than the visible frame keeps its left edge inside", topLeft: CGPoint(x: 200, y: 862), screens: [narrowScreen], expected: CGRect(x: 0, y: 258, width: 860, height: 604)),
    WindowFrameRow(name: "the screen of the corner decides", topLeft: CGPoint(x: 2000, y: 1046), screens: [mainScreen, secondScreen], expected: CGRect(x: 2000, y: 442, width: 860, height: 604)),
    WindowFrameRow(name: "a corner on no screen gives no frame", topLeft: CGPoint(x: -5000, y: 944), screens: [mainScreen], expected: nil),
]

@Test(arguments: windowFrameRows)
fileprivate func eachCornerGivesItsWindowFrame(row: WindowFrameRow) {
    #expect(panelWindowFrame(topLeft: row.topLeft, size: windowSize, screens: row.screens) == row.expected)
}
