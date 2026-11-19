import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The keys of the popover (redesign proposal 4.4). A key that fires in the
// wrong place acts on something that the person does not see: Return acts
// only on the card of the main view, Esc only where there is a view to go
// back from, and ⌘R never while a scan runs or when no scan can run.

// The table of proposal 4.4, the arrows aside: they stay the shortcuts of
// the card's own step buttons.
@Test func eachKeyHasItsCommand() {
    let want: [(PopoverCommand, KeyEquivalent, EventModifiers)] = [
        (.scanNow, "r", .command),
        (.settings, ",", .command),
        (.quit, "q", .command),
        (.openCard, .return, []),
        (.back, .escape, []),
    ]
    #expect(want.count == PopoverCommand.allCases.count)
    for (command, key, modifiers) in want {
        #expect(command.key == key, "\(command)")
        #expect(command.modifiers == modifiers, "\(command)")
    }
}

/// state gives the key state of the main view with a card, no scan and no
/// notice; a row changes what it is about.
private func state(
    route: Route? = nil, hasCard: Bool = true, scanning: Bool = false, notice: Bool = false
) -> PopoverKeyState {
    PopoverKeyState(route: route, hasCard: hasCard, scanning: scanning, notice: notice)
}

@MainActor
@Test(arguments: [
    "Esc needs a route",
    "Return needs the main view and a card",
    "⌘R not while scanning or with a notice",
    "⌘, and ⌘Q always",
    "Return presses Next on a card that a check ended",
])
func eachKeyWorksOnlyWhereItCan(row: String) {
    switch row {
    case "Esc needs a route":
        #expect(!PopoverCommand.back.isEnabled(state()))
        #expect(PopoverCommand.back.isEnabled(state(route: .list(.urgent))))
        #expect(PopoverCommand.back.isEnabled(state(route: .detail("x"))))
    case "Return needs the main view and a card":
        #expect(PopoverCommand.openCard.isEnabled(state()))
        #expect(!PopoverCommand.openCard.isEnabled(state(route: .detail("x"))))
        #expect(!PopoverCommand.openCard.isEnabled(state(route: .ignored)))
        #expect(!PopoverCommand.openCard.isEnabled(state(hasCard: false)))
    case "⌘R not while scanning or with a notice":
        #expect(PopoverCommand.scanNow.isEnabled(state()))
        #expect(PopoverCommand.scanNow.isEnabled(state(route: .detail("x"))))
        #expect(!PopoverCommand.scanNow.isEnabled(state(scanning: true)))
        #expect(!PopoverCommand.scanNow.isEnabled(state(notice: true)))
    case "Return presses Next on a card that a check ended":
        // A fixed card shows only "Next", which Return presses.
        #expect(PopoverCommand.openCard.isEnabled(state()))
        #expect(CardMainButton.of(nil) == .details)
        #expect(CardMainButton.of(.checking(name: "Homebrew")) == .details)
        #expect(CardMainButton.of(.done(.notFixed(count: 2), name: "Homebrew", imagesLeft: nil)) == .details)
        #expect(CardMainButton.of(.done(.fixed, name: "Homebrew", imagesLeft: nil)) == .next)
        #expect(CardMainButton.of(.done(.leftList, name: "Homebrew", imagesLeft: nil)) == .next)
    default:
        for command in [PopoverCommand.settings, .quit] {
            for s in [state(), state(route: .detail("x")), state(hasCard: false, scanning: true, notice: true)] {
                #expect(command.isEnabled(s), "\(command)")
            }
        }
    }
}

// With Reduce motion on, a view that opens fades and does not slide
// (proposal 4.5).
@Test func theViewFadesWithReduceMotion() {
    #expect(RouteMotion.of(reduceMotion: true) == .fade)
    #expect(RouteMotion.of(reduceMotion: false) == .slide)
}

// Only a view that opens slides in; the view that shows again after Back
// fades, so Back never looks like a new view that opens.
@MainActor
@Test func onlyAViewThatOpensSlidesIn() {
    let router = PopoverRouter()
    router.stack.append(.list(.urgent))
    #expect(router.lastChangeOpened)
    router.stack.append(.detail("x"))
    #expect(RouteMotion.of(reduceMotion: false, opened: router.lastChangeOpened) == .slide)
    router.stack.removeLast()
    #expect(!router.lastChangeOpened)
    #expect(RouteMotion.of(reduceMotion: false, opened: router.lastChangeOpened) == .fade)
    #expect(RouteMotion.of(reduceMotion: true, opened: true) == .fade)
}
