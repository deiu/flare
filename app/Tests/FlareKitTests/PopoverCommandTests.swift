import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The keys of the popover (redesign proposal 4.4). A key that fires in the
// wrong place acts on something that the person does not see: Return and
// ⌘C act only on the card of the main view, Esc only where there is a view
// to go back from, ⌘R never while a scan runs or when no scan can run, and
// ⌘C never takes the copy of text that the person selected.

// The table of proposal 4.4, the arrows aside: they stay the shortcuts of
// the card's own step buttons.
@Test func eachKeyHasItsCommand() {
    let want: [(PopoverCommand, KeyEquivalent, EventModifiers)] = [
        (.scanNow, "r", .command),
        (.settings, ",", .command),
        (.quit, "q", .command),
        (.openCard, .return, []),
        (.copyCommand, "c", .command),
        (.back, .escape, []),
    ]
    #expect(want.count == PopoverCommand.allCases.count)
    for (command, key, modifiers) in want {
        #expect(command.key == key, "\(command)")
        #expect(command.modifiers == modifiers, "\(command)")
    }
}

/// state gives the key state of the main view with a card that has a
/// command, no scan, no notice and no selected text; a row changes what it
/// is about.
private func state(
    route: Route? = nil, hasCard: Bool = true, cardCopy: String? = "brew upgrade", scanning: Bool = false,
    notice: Bool = false, textSelected: Bool = false
) -> PopoverKeyState {
    PopoverKeyState(
        route: route, hasCard: hasCard, cardCopy: cardCopy, scanning: scanning, notice: notice,
        textSelected: textSelected)
}

@MainActor
@Test(arguments: [
    "Esc needs a route",
    "Return and ⌘C need the main view and a card",
    "⌘C needs a command and copies nothing on a fixed card",
    "⌘C not while text is selected",
    "⌘R not while scanning or with a notice",
    "⌘, and ⌘Q always",
])
func eachKeyWorksOnlyWhereItCan(row: String) throws {
    switch row {
    case "Esc needs a route":
        #expect(!PopoverCommand.back.isEnabled(state()))
        #expect(PopoverCommand.back.isEnabled(state(route: .list(.urgent))))
        #expect(PopoverCommand.back.isEnabled(state(route: .detail("x"))))
    case "Return and ⌘C need the main view and a card":
        for command in [PopoverCommand.openCard, .copyCommand] {
            #expect(command.isEnabled(state()), "\(command)")
            #expect(!command.isEnabled(state(route: .detail("x"))), "\(command)")
            #expect(!command.isEnabled(state(route: .ignored)), "\(command)")
            #expect(!command.isEnabled(state(hasCard: false)), "\(command)")
        }
    case "⌘C needs a command and copies nothing on a fixed card":
        #expect(!PopoverCommand.copyCommand.isEnabled(state(cardCopy: nil)))
        #expect(PopoverCommand.openCard.isEnabled(state(cardCopy: nil)))
        let thing = try commandThing()
        #expect(cardCopy(thing, group: nil, check: nil) == "brew upgrade")
        #expect(cardCopy(thing, group: nil, check: .checking(name: "Homebrew")) == "brew upgrade")
        #expect(cardCopy(thing, group: nil, check: .done(.fixed, name: "Homebrew", imagesLeft: nil)) == nil)
        #expect(cardCopy(thing, group: nil, check: .done(.leftList, name: "Homebrew", imagesLeft: nil)) == nil)
        #expect(cardCopy(try commandThing(command: ""), group: nil, check: nil) == nil)
    case "⌘C not while text is selected":
        #expect(!PopoverCommand.copyCommand.isEnabled(state(textSelected: true)))
    case "⌘R not while scanning or with a notice":
        #expect(PopoverCommand.scanNow.isEnabled(state()))
        #expect(PopoverCommand.scanNow.isEnabled(state(route: .detail("x"))))
        #expect(!PopoverCommand.scanNow.isEnabled(state(scanning: true)))
        #expect(!PopoverCommand.scanNow.isEnabled(state(notice: true)))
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

/// commandThing is a Homebrew thing whose action has `command` and steps.
private func commandThing(command: String = "brew upgrade") throws -> Thing {
    let json = """
        {"id": "homebrew", "place": "mac", "kind": "homebrew", "name": "Homebrew", "location": "", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "one_command", "label": "One command"},
         "action": {"type": "upgrade", "title": "Upgrade Homebrew packages", "command": "\(command)",
                    "steps": ["Run the command in a terminal."]},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}
