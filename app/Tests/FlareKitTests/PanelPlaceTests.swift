import CoreGraphics
import Testing

@testable import FlareKit

// The place of the panel under the icon (ruling R794, spec "Open"), and its
// size (M20, R803). The first numbers are those of a 14 inch screen with a
// menu bar of 34 points.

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
    PlaceRow(name: "an icon in the middle centers the panel under it", icon: CGRect(x: 869, y: 951.5, width: 29, height: 29), screens: [mainScreen], expected: CGPoint(x: 773.5, y: 807.5)),
    PlaceRow(name: "an icon near the right edge keeps the panel inside", icon: CGRect(x: 1490, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 1288, y: 807.5)),
    PlaceRow(name: "an icon near the left edge keeps the panel inside", icon: CGRect(x: 10, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 4, y: 807.5)),
    PlaceRow(name: "an icon on a second screen places the panel on that screen", icon: CGRect(x: 3000, y: 1051.5, width: 29, height: 29), screens: [mainScreen, secondScreen], expected: CGPoint(x: 2904.5, y: 907.5)),
    PlaceRow(name: "an icon on no screen gives no place", icon: CGRect(x: -5000, y: 951.5, width: 29, height: 29), screens: [mainScreen], expected: nil),
    PlaceRow(name: "the full panel under an icon in the middle", icon: middleIcon, screens: [mainScreen], expected: CGPoint(x: 493.5, y: 367.5), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "the full panel near the right edge stays inside", icon: CGRect(x: 1490, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 728, y: 367.5), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "the full panel near the left edge stays inside", icon: CGRect(x: 10, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 4, y: 367.5), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "the full panel on a second screen stays on that screen", icon: CGRect(x: 3400, y: 1051.5, width: 29, height: 29), screens: [mainScreen, secondScreen], expected: CGPoint(x: 2648, y: 467.5), size: CGSize(width: 780, height: 580)),
    PlaceRow(name: "a room of 500 puts the bottom 4 points over the Dock", icon: shortIcon, screens: [shortScreen], expected: CGPoint(x: 224.5, y: 34), size: CGSize(width: 780, height: 492)),
    PlaceRow(name: "a room of 300 puts the bottom below the screen frame (B7)", icon: lowIcon, screens: [lowScreen], expected: CGPoint(x: 124.5, y: -94), size: CGSize(width: 780, height: 420)),
    PlaceRow(name: "a panel as wide as a narrow screen allows sits 4 points in", icon: narrowIcon, screens: [narrowScreen], expected: CGPoint(x: 4, y: 286), size: CGSize(width: 692, height: 580)),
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
// 580, lower when the room under the icon is short, never under 420, and
// narrower on a narrow screen.
private let sizeRows: [SizeRow] = [
    SizeRow(name: "a 14 inch screen gives the full panel", icon: middleIcon, screens: [mainScreen], expected: CGSize(width: 780, height: 580)),
    SizeRow(name: "a room of 500 under the icon gives 492 high", icon: shortIcon, screens: [shortScreen], expected: CGSize(width: 780, height: 492)),
    SizeRow(name: "a room of 300 under the icon gives the least height (B7)", icon: lowIcon, screens: [lowScreen], expected: CGSize(width: 780, height: 420)),
    SizeRow(name: "a visible width of 700 gives 692 wide", icon: narrowIcon, screens: [narrowScreen], expected: CGSize(width: 692, height: 580)),
    SizeRow(name: "the screen of the icon decides, not the first screen", icon: shortIcon, screens: [narrowScreen.moved(by: -2000), shortScreen], expected: CGSize(width: 780, height: 492)),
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
