import AppKit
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
    "Return presses Next on a card that a check ended",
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
    case "Return presses Next on a card that a check ended":
        // A fixed card has no command to copy, but Return still has its
        // main button to press.
        #expect(PopoverCommand.openCard.isEnabled(state(cardCopy: nil)))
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

// ⌘C copies the first command of the card and shows "Copied" in that
// block's button, as a click does: the card's lines give the signal to the
// block whose text ⌘C copies, and the block shows "Copied" when the signal
// rises.
@MainActor
@Test func commandCShowsCopiedInTheBlockThatItCopies() async throws {
    let lines: [CardLine] = [
        .step(number: 1, text: "Pull the new image."), .folder("web"),
        .command(text: "docker pull web:2", copy: "cd web && docker pull web:2"),
        .command(text: "docker compose up -d", copy: "docker compose up -d"),
    ]
    #expect(cardCopyLine(lines) == 2)
    #expect(cardCopyText(lines) == "cd web && docker pull web:2")
    #expect(cardCopyLine([.step(number: 1, text: "Open the app.")]) == nil)

    let signal = Signal()
    let hosting = NSHostingView(rootView: SignalledBlock(signal: signal).environment(\.colorScheme, .dark))
    hosting.frame = NSRect(x: 0, y: 0, width: popoverWidth, height: 60)
    let before = try await picture(hosting, turns: 50)
    signal.count += 1
    // The change reaches the drawing after a number of turns that depends
    // on the load of the test run, so the test looks again until it sees it,
    // within a bound and well inside the 2 seconds of "Copied".
    var changed = false
    for _ in 0..<40 where !changed {
        changed = try await picture(hosting, turns: 10) != before
    }
    #expect(changed, "the block does not show Copied")
}

@MainActor
private final class Signal: ObservableObject {
    @Published var count = 0
}

private struct SignalledBlock: View {
    @ObservedObject var signal: Signal

    var body: some View {
        CodeBlock(text: "brew upgrade", copyText: "brew upgrade", oneLine: true, copySignal: signal.count)
            .frame(width: popoverWidth)
            .background(Theme.surface)
    }
}

/// picture lays the view out, gives the queued tasks their turns and gives
/// its drawing as PNG bytes.
@MainActor
private func picture(_ hosting: NSView, turns: Int) async throws -> Data {
    for _ in 0..<turns {
        hosting.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    return try #require(rep.representation(using: .png, properties: [:]))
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
