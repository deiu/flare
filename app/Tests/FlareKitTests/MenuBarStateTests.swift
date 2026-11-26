import Foundation
import Testing

@testable import FlareKit

// The decisions of Flare's own menu bar item and panel (ruling R794, spec
// "Open", "Close" and "Two clicks"). The table plays events at fixed offsets
// from one instant, so no test waits for the guard time.

private struct StateRow: Sendable, CustomTestStringConvertible {
    let name: String
    let before: [(MenuBarEvent, Int)]
    let event: MenuBarEvent
    let at: Int
    let action: MenuBarAction
    let open: Bool

    var testDescription: String { name }
}

private let stateRows: [StateRow] = [
    StateRow(name: "a show from code opens a closed panel", before: [], event: .showFromCode, at: 0, action: .open, open: true),
    StateRow(name: "a show from code leaves an open panel", before: [(.showFromCode, 0)], event: .showFromCode, at: 10, action: .nothing, open: true),
    StateRow(name: "a click opens a closed panel", before: [], event: .buttonAction, at: 0, action: .open, open: true),
    StateRow(name: "a click closes an open panel", before: [(.buttonAction, 0)], event: .buttonAction, at: 1000, action: .close, open: false),
    StateRow(name: "a click right after a close by lost key does not open", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .buttonAction, at: 1020, action: .nothing, open: false),
    StateRow(name: "a click after the guard time opens", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .buttonAction, at: 1400, action: .open, open: true),
    StateRow(name: "a session begin opens a closed panel", before: [], event: .sessionBegan, at: 0, action: .open, open: true),
    StateRow(name: "a session begin right after a close by lost key is cancelled", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .sessionBegan, at: 1030, action: .cancelSession, open: false),
    StateRow(name: "a session begin after the guard time opens", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .sessionBegan, at: 1400, action: .open, open: true),
    StateRow(name: "a session begin leaves an open panel", before: [(.showFromCode, 0)], event: .sessionBegan, at: 50, action: .nothing, open: true),
    StateRow(name: "a session end closes an open panel", before: [(.sessionBegan, 0)], event: .sessionEnded, at: 1000, action: .close, open: false),
    StateRow(name: "a session end of a closed panel does nothing", before: [], event: .sessionEnded, at: 0, action: .nothing, open: false),
    StateRow(name: "a show from code right after a close by lost key opens", before: [(.showFromCode, 0), (.lostKey, 1000)], event: .showFromCode, at: 1020, action: .open, open: true),
    StateRow(name: "a close from code closes an open panel", before: [(.showFromCode, 0)], event: .closeFromCode, at: 1000, action: .close, open: false),
    StateRow(name: "a lost key of a closed panel sets no guard", before: [(.lostKey, 0)], event: .buttonAction, at: 20, action: .open, open: true),
]

@Test(arguments: stateRows)
fileprivate func eachMenuBarEventGivesItsAction(row: StateRow) {
    let base = ContinuousClock.now
    var state = MenuBarState()
    for (event, offset) in row.before {
        _ = state.handle(event, at: base.advanced(by: .milliseconds(offset)))
    }
    let action = state.handle(row.event, at: base.advanced(by: .milliseconds(row.at)))
    #expect(action == row.action)
    #expect(state.isOpen == row.open)
}
