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
    router.next("docker", after: "docker|containers|web:1")
    #expect(router.stack == [.detail("docker")])
}
