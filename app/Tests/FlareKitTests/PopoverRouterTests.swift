import Testing

@testable import FlareKit

// A click on a notification sets where the popover opens (app stages 3 and 4
// plan, Task 9; rulings R182 and R183). A wrong stack opens Flare on a view
// that the notification did not name, or leaves an old view on top. The two
// cases are two tests, not a table: test arguments must be Sendable, and
// Route is not.

@MainActor
@Test func aClickOnAThingOpensItsDetail() {
    let router = PopoverRouter(stack: [.list(.high)])
    router.show(thing: "app|chrome")
    // Back from the detail goes to the main view, not to the list that was
    // open before the click.
    #expect(router.stack == [.detail("app|chrome")])
}

@MainActor
@Test func aClickWithNoThingOpensTheMainView() {
    let router = PopoverRouter(stack: [.list(.low), .detail("repo|/src/app")])
    router.show(thing: nil)
    #expect(router.stack.isEmpty)
}

// A click on a banner of several Urgent items, or on a summary with news,
// opens the main view on a tab. Only the main view can set its tab, so the
// router keeps the request until the view takes it; a later click on one
// thing must not leave the old request behind.
@MainActor
@Test func showTabClearsTheStackAndAsksForTheTab() {
    let router = PopoverRouter(stack: [.list(.low), .detail("repo|/src/app")])
    router.show(tab: .high)
    #expect(router.stack.isEmpty)
    #expect(router.requestedTab == .high)
    router.show(thing: "app|chrome")
    #expect(router.requestedTab == nil)
}

// "Next" of the gone view opens the next item in place of every view of the
// gone one (R734). A stack that kept the gone detail under the flaw list
// would send Back to a gone view again.
@MainActor
@Test func nextFromAGoneItemDropsItsViewsAndOpensTheNextDetail() {
    let router = PopoverRouter(stack: [.detail("docker"), .detail("app|old"), .flaws("app|old")])
    router.next("app|new", after: "app|old")
    #expect(router.stack == [.detail("docker"), .detail("app|new")])
    #expect(router.lastChangeOpened)
}

// When the next item is the view under the gone one, as the Docker group
// under a gone entry, it shows again and is not on the stack twice, or Back
// would seem to do nothing.
@MainActor
@Test func nextToTheViewUnderTheGoneItemDoesNotOpenItTwice() {
    let router = PopoverRouter(stack: [.detail("docker"), .detail("docker|containers|web:1")])
    router.docker.open = .entry("docker|unused")
    router.next("docker", after: "docker|containers|web:1")
    #expect(router.stack == [.detail("docker")])
    // The group view shows again as the person left it.
    #expect(router.docker.open == .entry("docker|unused"))
}

// "Next" that opens the Docker group from a gone view of the main list opens
// it as "Details" on the card does: with the entry of the card open, and
// not with the entry that the person opened in an earlier visit (R697).
@MainActor
@Test func nextToTheDockerGroupOpensItOnTheEntryOfItsCard() {
    let router = PopoverRouter(stack: [.detail("app|old")])
    router.docker.open = .none
    router.next("docker", after: "app|old")
    #expect(router.stack == [.detail("docker")])
    #expect(router.docker.open == .main)
}

// When the last row of the "Ignored" view leaves, after Show again or Undo,
// the popover goes to the main view (owner, 2026-11-18). It goes back, so
// the main view fades in as after Back.
@MainActor
@Test func theIgnoredViewWithNoRowLeftGoesToTheMainView() {
    let router = PopoverRouter(stack: [.ignored])
    router.leaveIgnoredWhenEmpty(rowsLeft: 0)
    #expect(router.stack.isEmpty)
    #expect(!router.lastChangeOpened)
}

// A row that is left, such as one whose Show again failed, keeps the person
// on the list, where the bottom line says why (R550).
@MainActor
@Test func theIgnoredViewWithRowsLeftStays() {
    let router = PopoverRouter(stack: [.ignored])
    router.leaveIgnoredWhenEmpty(rowsLeft: 1)
    #expect(router.stack == [.ignored])
}

// Only the "Ignored" view on top leaves: a detail opened from it, or another
// view, stays where the person is.
@MainActor
@Test func anotherViewOnTopStaysWhenNoIgnoredRowIsLeft() {
    let onTop = PopoverRouter(stack: [.ignored, .detail("app|chrome")])
    onTop.leaveIgnoredWhenEmpty(rowsLeft: 0)
    #expect(onTop.stack == [.ignored, .detail("app|chrome")])

    let list = PopoverRouter(stack: [.list(.urgent)])
    list.leaveIgnoredWhenEmpty(rowsLeft: 0)
    #expect(list.stack == [.list(.urgent)])
}

// A click on "Flare cannot see" opens the Health tab of the Settings window,
// which only a view can do (it holds the openSettings action). The router
// keeps the request until the popover acts on it, so a click that launches
// Flare, before the popover exists, is not lost (ruling R703). A tab request
// of an earlier click that the main view has not taken yet must not move the
// main view behind the Health tab.
@MainActor
@Test func aClickOnABlindAlertAsksForTheHealthPage() {
    let router = PopoverRouter(stack: [.detail("repo|/src/app")])
    router.show(tab: .high)
    router.openHealth()
    #expect(router.healthRequested)
    #expect(router.requestedTab == nil)
    #expect(router.stack.isEmpty)
    router.healthShown()
    #expect(!router.healthRequested)
}

// A click on "Flare cannot see" opens Settings only once the popover's panel
// shows, so that the open closes the popover and the popover does not open
// later on top of Settings (R765). The panel never shows when no menu bar
// icon was found; Settings still opens after the bound. The pause is a
// counter, so no test sleeps.
@MainActor
@Test(arguments: [
    (name: "the panel shows at once", showsAfter: 0, showed: true),
    (name: "the panel shows after three pauses", showsAfter: 3, showed: true),
    (name: "the panel never shows", showsAfter: Int.max, showed: false),
])
func theHealthOpenWaitsForThePanel(name: String, showsAfter: Int, showed: Bool) async {
    var pauses = 0
    let result = await waitForPanel(shows: { pauses >= showsAfter }, pause: { pauses += 1 }, maxPauses: 20)
    #expect(result == showed)
    // The wait ends as soon as the panel shows, and never runs past its
    // bound.
    #expect(pauses == min(showsAfter, 20))
}
