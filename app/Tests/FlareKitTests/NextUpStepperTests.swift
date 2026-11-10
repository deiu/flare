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
private func todayOutput(_ ids: [String], high: [String] = []) throws -> ScanOutput {
    let things = ids.map { ($0, "today") } + high.map { ($0, "this_week") }
    let rows = things.map { id, when in
        """
        {"id": "\(id)", "place": "mac", "kind": "app", "name": "\(id)", "location": "/Applications",
         "when": "\(when)", "reason": {"code": "critical", "label": "Critical"}, "not_sure": false,
         "effort": {"code": "quick", "label": "Quick"}, "action": {"type": "update", "title": "Update"},
         "flaws": 1, "critical": 1}
        """
    }
    let json = #"{"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [\#(rows.joined(separator: ","))]}"#
    return try decodeScanOutput(Data(json.utf8))
}

private let stepNow = Date(timeIntervalSince1970: 1_793_000_000)

@MainActor
@Test func aNewFirstThingShowsWhenThePersonDidNotStep() throws {
    let presenter = Presenter()
    presenter.apply(.output(try todayOutput(["a", "b"])), now: stepNow)
    presenter.apply(.output(try todayOutput(["new", "a", "b"])), now: stepNow)
    #expect(presenter.stepper(for: .urgent).current == "new")
}

@MainActor
@Test func aSteppedPositionStaysOnlyWhileTheThingIsInTheNewList() throws {
    let presenter = Presenter()
    presenter.apply(.output(try todayOutput(["a", "b", "c"])), now: stepNow)
    presenter.stepCard(.next)
    #expect(presenter.stepper(for: .urgent).current == "b")
    presenter.apply(.output(try todayOutput(["new", "c", "b"])), now: stepNow)
    #expect(presenter.stepper(for: .urgent).current == "b")
    #expect(presenter.stepper(for: .urgent).position == "3 of 3")
    presenter.apply(.output(try todayOutput(["x", "y"])), now: stepNow)
    #expect(presenter.stepper(for: .urgent).current == "x")
}

@Test func aPreviousThingThatIsNotInTheListGivesTheFirst() {
    #expect(NextUpStepper(ids: ["a", "b"], keeping: "gone").current == "a")
    #expect(NextUpStepper(ids: ["a", "b"], keeping: nil).current == "a")
    #expect(NextUpStepper(ids: [], keeping: "a").current == nil)
}

// Ruling R543: each tab has its own card place. A step on High does not move
// Urgent, a change of tab keeps both places, and a new result keeps a
// stepped thing only by the rule of R533 (2a), tab by tab.
@MainActor
@Test func eachTabKeepsItsOwnPlace() throws {
    let presenter = Presenter()
    presenter.apply(.output(try todayOutput(["a", "b"], high: ["h1", "h2", "h3"])), now: stepNow)
    presenter.chooseTab(.high)
    presenter.stepCard(.next)
    presenter.chooseTab(.urgent)
    #expect(presenter.stepper(for: .urgent).current == "a")
    presenter.chooseTab(.high)
    #expect(presenter.stepper(for: .high).current == "h2")
    presenter.apply(.output(try todayOutput(["new", "a", "b"], high: ["h0", "h1", "h2"])), now: stepNow)
    #expect(presenter.stepper(for: .urgent).current == "new")
    #expect(presenter.stepper(for: .high).current == "h2")
    presenter.apply(.output(try todayOutput(["new", "a", "b"], high: ["h0", "h1"])), now: stepNow)
    #expect(presenter.stepper(for: .high).current == "h0")
}

// Ruling R543: a click on a row of "Then" or of the whole list moves the
// card to that thing and counts as a step, so a new result keeps it. A thing
// of another tab shows that tab.
@MainActor
@Test func aClickedRowMovesTheCardAndCountsAsAStep() throws {
    let presenter = Presenter()
    presenter.apply(.output(try todayOutput(["a", "b", "c"], high: ["h1", "h2"])), now: stepNow)
    presenter.showOnCard("c")
    #expect(presenter.stepper(for: .urgent).current == "c")
    presenter.apply(.output(try todayOutput(["new", "a", "b", "c"], high: ["h1", "h2"])), now: stepNow)
    #expect(presenter.stepper(for: .urgent).current == "c")
    presenter.showOnCard("h2")
    #expect(presenter.shownTab == .high)
    #expect(presenter.stepper(for: .high).current == "h2")
    presenter.showOnCard("gone")
    #expect(presenter.shownTab == .high)
    #expect(presenter.stepper(for: .high).current == "h2")
}

/// WindowRow is one row of the "Then" rule: the card at `index` of `count`
/// things, and the rows and the count after them that must show.
struct WindowRow: Sendable, CustomTestStringConvertible {
    let name: String
    let count: Int
    let index: Int
    let then: [Int]
    let moreAfter: Int
    var testDescription: String { name }
}

// Ruling R543 and spec 3.5: "Then" holds the 3 things after the card, and
// the link counts the things after those rows; at 0 it reads "See the whole
// list ›" (the view's words).
@Test(arguments: [
    WindowRow(name: "index 0 of 9 gives 3 and 5 more", count: 9, index: 0, then: [1, 2, 3], moreAfter: 5),
    WindowRow(name: "index 5 of 9 gives 3 and 0", count: 9, index: 5, then: [6, 7, 8], moreAfter: 0),
    WindowRow(name: "index 7 of 9 gives 1 and 0", count: 9, index: 7, then: [8], moreAfter: 0),
    WindowRow(name: "one thing gives none and 0", count: 1, index: 0, then: [], moreAfter: 0),
    WindowRow(name: "no thing gives none and 0", count: 0, index: 0, then: [], moreAfter: 0),
])
func theCardWindowHoldsTheThreeAfterTheCard(row: WindowRow) {
    let ids = (0..<row.count).map { "t\($0)" }
    let window = CardWindow.of(ids: ids, index: row.index)
    #expect(window == CardWindow(then: row.then.map { "t\($0)" }, moreAfter: row.moreAfter))
}

// The presenter gives the window of the shown tab at the card's place.
@MainActor
@Test func theCardWindowFollowsTheShownTabAndItsStep() throws {
    let presenter = Presenter()
    presenter.apply(.output(try todayOutput(["a", "b", "c", "d", "e"], high: ["h1", "h2"])), now: stepNow)
    presenter.stepCard(.next)
    #expect(presenter.cardWindow == CardWindow(then: ["c", "d", "e"], moreAfter: 0))
    presenter.chooseTab(.high)
    #expect(presenter.cardWindow == CardWindow(then: ["h2"], moreAfter: 0))
}
