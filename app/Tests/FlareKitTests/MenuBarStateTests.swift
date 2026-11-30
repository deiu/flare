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
    /// Whether the window of "Keep open in a window" holds the content
    /// after the event.
    var lent = false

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
    // While the window of "Keep open in a window" holds the content, the
    // panel cannot open; each way to open it brings the window (R827).
    StateRow(name: "the lend closes an open panel", before: [(.showFromCode, 0)], event: .contentLent, at: 1000, action: .close, open: false, lent: true),
    StateRow(name: "the lend with a closed panel closes nothing", before: [], event: .contentLent, at: 0, action: .nothing, open: false, lent: true),
    StateRow(name: "a show from code while lent brings the window", before: [(.contentLent, 0)], event: .showFromCode, at: 10, action: .bringWindow, open: false, lent: true),
    StateRow(name: "a click while lent brings the window", before: [(.contentLent, 0)], event: .buttonAction, at: 10, action: .bringWindow, open: false, lent: true),
    StateRow(name: "a click while lent right after a close by lost key brings the window", before: [(.showFromCode, 0), (.lostKey, 1000), (.contentLent, 1005)], event: .buttonAction, at: 1020, action: .bringWindow, open: false, lent: true),
    StateRow(name: "a session begin while lent is cancelled and brings the window", before: [(.contentLent, 0)], event: .sessionBegan, at: 10, action: .cancelSessionAndBringWindow, open: false, lent: true),
    StateRow(name: "a close from code while lent does nothing", before: [(.contentLent, 0)], event: .closeFromCode, at: 10, action: .nothing, open: false, lent: true),
    StateRow(name: "a session end while lent does nothing", before: [(.contentLent, 0)], event: .sessionEnded, at: 10, action: .nothing, open: false, lent: true),
    StateRow(name: "a lost key while lent does nothing", before: [(.contentLent, 0)], event: .lostKey, at: 10, action: .nothing, open: false, lent: true),
    StateRow(name: "a second lend while lent does nothing", before: [(.contentLent, 0)], event: .contentLent, at: 10, action: .nothing, open: false, lent: true),
    StateRow(name: "the content back with no lend leaves a closed panel", before: [], event: .contentBack, at: 0, action: .nothing, open: false),
    StateRow(name: "the content back with no lend leaves an open panel", before: [(.showFromCode, 0)], event: .contentBack, at: 10, action: .nothing, open: true),
    StateRow(name: "the content back leaves the panel closed",before: [(.contentLent, 0)], event: .contentBack, at: 10, action: .nothing, open: false),
    StateRow(name: "a show from code after the content came back opens the panel", before: [(.contentLent, 0), (.contentBack, 10)], event: .showFromCode, at: 20, action: .open, open: true),
    // The resign of key of the panel that the lend closes finds the state
    // lent, and a guard from before the lend is dropped: the first click
    // after the window closes opens the panel.
    StateRow(name: "a lost key during the lend sets no guard for after it", before: [(.showFromCode, 0), (.contentLent, 1000), (.lostKey, 1001), (.contentBack, 1010)], event: .buttonAction, at: 1020, action: .open, open: true),
    StateRow(name: "the first click after the content came back opens the panel", before: [(.showFromCode, 0), (.lostKey, 1000), (.contentLent, 1005), (.contentBack, 1010)], event: .buttonAction, at: 1020, action: .open, open: true),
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
    #expect(state.isLent == row.lent)
}
