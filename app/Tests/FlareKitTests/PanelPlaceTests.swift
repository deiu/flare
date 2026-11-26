import CoreGraphics
import Testing

@testable import FlareKit

// The place of the panel under the icon (ruling R794, spec "Open"). The
// numbers are those of a 14 inch screen with a menu bar of 34 points.

private let mainScreen = PanelScreen(
    frame: CGRect(x: 0, y: 0, width: 1512, height: 982),
    visibleFrame: CGRect(x: 0, y: 0, width: 1512, height: 948))
private let secondScreen = PanelScreen(
    frame: CGRect(x: 1512, y: 0, width: 1920, height: 1080),
    visibleFrame: CGRect(x: 1512, y: 0, width: 1920, height: 1050))

private struct PlaceRow: Sendable, CustomTestStringConvertible {
    let name: String
    let icon: CGRect
    let screens: [PanelScreen]
    let expected: CGPoint?

    var testDescription: String { name }
}

private let placeRows: [PlaceRow] = [
    PlaceRow(name: "an icon in the middle centers the panel under it", icon: CGRect(x: 869, y: 951.5, width: 29, height: 29), screens: [mainScreen], expected: CGPoint(x: 773.5, y: 807.5)),
    PlaceRow(name: "an icon near the right edge keeps the panel inside", icon: CGRect(x: 1490, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 1288, y: 807.5)),
    PlaceRow(name: "an icon near the left edge keeps the panel inside", icon: CGRect(x: 10, y: 951.5, width: 20, height: 29), screens: [mainScreen], expected: CGPoint(x: 4, y: 807.5)),
    PlaceRow(name: "an icon on a second screen places the panel on that screen", icon: CGRect(x: 3000, y: 1051.5, width: 29, height: 29), screens: [mainScreen, secondScreen], expected: CGPoint(x: 2904.5, y: 907.5)),
    PlaceRow(name: "an icon on no screen gives no place", icon: CGRect(x: -5000, y: 951.5, width: 29, height: 29), screens: [mainScreen], expected: nil),
]

@Test(arguments: placeRows)
fileprivate func eachIconGivesItsPanelPlace(row: PlaceRow) {
    let origin = panelOrigin(
        icon: row.icon, panelSize: CGSize(width: 220, height: 140), screens: row.screens)
    #expect(origin == row.expected)
}
