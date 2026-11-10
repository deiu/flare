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

// A new result keeps the shown thing only when the person stepped away from
// the first thing and it is still in the new list; otherwise the first thing
// shows, so a new more urgent thing is never hidden. The popover opening
// resets nothing.
@MainActor
private func todayOutput(_ ids: [String]) throws -> ScanOutput {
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

private let stepNow = Date(timeIntervalSince1970: 1_793_000_000)

@MainActor
@Test func aNewFirstThingShowsWhenThePersonDidNotStep() throws {
    let presenter = Presenter()
    presenter.apply(.output(try todayOutput(["a", "b"])), now: stepNow)
    presenter.apply(.output(try todayOutput(["new", "a", "b"])), now: stepNow)
    #expect(presenter.stepper.current == "new")
}

@MainActor
@Test func aSteppedPositionStaysOnlyWhileTheThingIsInTheNewList() throws {
    let presenter = Presenter()
    presenter.apply(.output(try todayOutput(["a", "b", "c"])), now: stepNow)
    presenter.stepNextUp(.next)
    #expect(presenter.stepper.current == "b")
    presenter.apply(.output(try todayOutput(["new", "c", "b"])), now: stepNow)
    #expect(presenter.stepper.current == "b")
    #expect(presenter.stepper.position == "3 of 3")
    presenter.apply(.output(try todayOutput(["x", "y"])), now: stepNow)
    #expect(presenter.stepper.current == "x")
}

@Test func aPreviousThingThatIsNotInTheListGivesTheFirst() {
    #expect(NextUpStepper(ids: ["a", "b"], keeping: "gone").current == "a")
    #expect(NextUpStepper(ids: ["a", "b"], keeping: nil).current == "a")
    #expect(NextUpStepper(ids: [], keeping: "a").current == nil)
}
