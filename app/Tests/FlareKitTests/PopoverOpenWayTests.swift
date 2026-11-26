import Testing

@testable import FlareKit

// How openPopover opens the popover (R792). A wrong way opens nothing: a
// click on macOS 27, where the button has no action, did nothing in the
// owner's live test of 2026-11-26.

@Test(arguments: [
    "a button with an action is clicked",
    "a button with an action is clicked also when the item can request",
    "no action and an item that can request asks for a session",
    "no action and no request gives no way",
])
func eachStatusItemGetsItsOpenWay(row: String) {
    switch row {
    case "a button with an action is clicked":
        #expect(PopoverOpenWay.choose(buttonHasAction: true, itemCanRequestSession: false) == .click)
    case "a button with an action is clicked also when the item can request":
        #expect(PopoverOpenWay.choose(buttonHasAction: true, itemCanRequestSession: true) == .click)
    case "no action and an item that can request asks for a session":
        #expect(PopoverOpenWay.choose(buttonHasAction: false, itemCanRequestSession: true) == .requestSession)
    case "no action and no request gives no way":
        #expect(PopoverOpenWay.choose(buttonHasAction: false, itemCanRequestSession: false) == .none)
    default:
        Issue.record("unknown row \(row)")
    }
}
