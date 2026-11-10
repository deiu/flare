import Foundation
import Testing

@testable import FlareKit

// The stepping rule of the Next up card: where it stops, and when it starts
// again at the first thing. The look of the buttons is in the render tests.

@Test func oneThingShowsNoButtons() {
    let stepper = NextUpStepper(ids: ["a"])
    #expect(!stepper.showsButtons)
    #expect(stepper.current == "a")
}

@Test func noThingShowsNothing() {
    let stepper = NextUpStepper(ids: [])
    #expect(stepper.current == nil)
    #expect(!stepper.showsButtons)
}

@Test func stepsForwardToTheLastAndStopsThere() {
    var stepper = NextUpStepper(ids: ["a", "b", "c"])
    #expect(stepper.current == "a")
    #expect(!stepper.canGoPrevious)
    stepper.step(.next)
    stepper.step(.next)
    #expect(stepper.current == "c")
    #expect(stepper.position == "3 of 3")
    #expect(!stepper.canGoNext)
    stepper.step(.next)
    #expect(stepper.current == "c")
}

@Test func previousStopsAtTheFirst() {
    var stepper = NextUpStepper(ids: ["a", "b"])
    stepper.step(.previous)
    #expect(stepper.current == "a")
    stepper.step(.next)
    stepper.step(.previous)
    #expect(stepper.current == "a")
}

// A new result keeps the shown thing when the new list still holds it, and
// shows the first thing when it does not. The popover opening resets nothing.
@MainActor
@Test func aNewResultKeepsTheShownThingOnlyWhenItIsStillThere() throws {
    func today(_ ids: [String]) throws -> ScanOutput {
        let things = ids.map {
            """
            {"id": "\($0)", "place": "mac", "kind": "app", "name": "\($0)", "location": "/Applications",
             "when": "today", "reason": {"code": "critical", "label": "Critical"}, "not_sure": false,
             "effort": {"code": "quick", "label": "Quick"}, "action": {"type": "update", "title": "Update"},
             "flaws": 1, "critical": 1}
            """
        }
        let json = #"{"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [\#(things.joined(separator: ","))]}"#
        return try decodeScanOutput(Data(json.utf8))
    }
    let now = Date(timeIntervalSince1970: 1_793_000_000)
    let presenter = Presenter()
    presenter.apply(.output(try today(["a", "b", "c"])), now: now)
    #expect(presenter.screen.cycle == ["a", "b", "c"])
    presenter.stepNextUp(.next)
    #expect(presenter.stepper.current == "b")
    // The shown thing is still there, at another position.
    presenter.apply(.output(try today(["c", "b"])), now: now)
    #expect(presenter.stepper.current == "b")
    #expect(presenter.stepper.position == "2 of 2")
    // The shown thing left.
    presenter.apply(.output(try today(["x", "y"])), now: now)
    #expect(presenter.stepper.current == "x")
}

@Test func aPreviousThingThatIsNotInTheListGivesTheFirst() {
    #expect(NextUpStepper(ids: ["a", "b"], keeping: "gone").current == "a")
    #expect(NextUpStepper(ids: ["a", "b"], keeping: nil).current == "a")
    #expect(NextUpStepper(ids: [], keeping: "a").current == nil)
}
