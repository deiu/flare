import Testing

@testable import FlareKit

// A click on a notification sets where the popover opens (app stages 3 and 4
// plan, Task 9; rulings R182 and R183). A wrong stack opens Flare on a view
// that the notification did not name, or leaves an old view on top. The two
// cases are two tests, not a table: test arguments must be Sendable, and
// Route is not.

@MainActor
@Test func aClickOnAThingOpensItsDetail() {
    let router = PopoverRouter(stack: [.list(.thisWeek)])
    router.show(thing: "app|chrome")
    // Back from the detail goes to the main view, not to the list that was
    // open before the click.
    #expect(router.stack == [.detail("app|chrome")])
}

@MainActor
@Test func aClickWithNoThingOpensTheMainView() {
    let router = PopoverRouter(stack: [.list(.later), .detail("repo|/src/app")])
    router.show(thing: nil)
    #expect(router.stack.isEmpty)
}
