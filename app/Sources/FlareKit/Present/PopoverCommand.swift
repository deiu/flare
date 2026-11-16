import SwiftUI

// The keys of the popover (redesign proposal 4.4, R692). A Mac app gives
// every command a key; before, only ⌘Q and the arrows worked. Each key is a
// hidden button of the popover, so it works in the view that shows and is
// off where it would act on something the person does not see. The arrows
// stay the shortcuts of the card's own step buttons (R674), whose closure
// lets a held card go.

/// PopoverCommand is one key of the popover.
public enum PopoverCommand: CaseIterable, Sendable {
    case scanNow, settings, quit, openCard, copyCommand, back

    /// The key of the command.
    public var key: KeyEquivalent {
        switch self {
        case .scanNow: "r"
        case .settings: ","
        case .quit: "q"
        case .openCard: .return
        case .copyCommand: "c"
        case .back: .escape
        }
    }

    /// The modifier keys of the command: ⌘ for the commands of a Mac app,
    /// none for Return and Esc.
    public var modifiers: EventModifiers {
        switch self {
        case .openCard, .back: []
        default: .command
        }
    }

    /// isEnabled says whether the key works in `state`. Return and ⌘C act on
    /// the card of the main view, so they need the main view and a card; ⌘C
    /// also needs a command to copy and no selected text, whose copy it
    /// would take. Esc needs a view to go back from. ⌘R does not start a
    /// scan while one runs, as "Scan now" does not, or when no scan can run
    /// (a notice). ⌘, and ⌘Q work everywhere, as ⌘Q did before.
    public func isEnabled(_ state: PopoverKeyState) -> Bool {
        switch self {
        case .scanNow: !state.scanning && !state.notice
        case .settings, .quit: true
        case .openCard: state.route == nil && state.hasCard
        case .copyCommand: state.route == nil && state.hasCard && state.cardCopy != nil && !state.textSelected
        case .back: state.route != nil
        }
    }
}

/// PopoverKeyState is what the keys of the popover depend on.
public struct PopoverKeyState {
    /// The view opened on top of the main view, or nil for the main view.
    public var route: Route?
    /// True when the main view shows a card (with "Details", or "Next" after
    /// a check ended it).
    public var hasCard: Bool
    /// What ⌘C copies: the copy text of the card's first command, or nil.
    public var cardCopy: String?
    public var scanning: Bool
    /// True when the popover shows a notice and no scan can run.
    public var notice: Bool
    /// True when the person has selected text in the popover.
    public var textSelected: Bool

    public init(route: Route?, hasCard: Bool, cardCopy: String?, scanning: Bool, notice: Bool, textSelected: Bool) {
        self.route = route
        self.hasCard = hasCard
        self.cardCopy = cardCopy
        self.scanning = scanning
        self.notice = notice
        self.textSelected = textSelected
    }
}

/// CardMainButton is the main button of the card, which Return presses:
/// "Details", or "Next" on a card that a check ended (fixed, or no longer on
/// the list), which shows only that button (ruling of the Task 3 review).
enum CardMainButton: Equatable {
    case details, next

    static func of(_ check: CheckState?) -> CardMainButton {
        check?.endsTheCard == true ? .next : .details
    }
}

/// cardCopyText gives what the Copy button of the first command of `lines`
/// copies, or nil when the lines have no command or it is not safe to paste
/// (R291). ⌘C copies what the first Copy button on the card copies, and
/// nothing that the card does not show.
func cardCopyText(_ lines: [CardLine]) -> String? {
    guard let index = cardCopyLine(lines), case .command(_, let copy) = lines[index] else { return nil }
    return copy
}

/// cardCopyLine gives the place in `lines` of the command that ⌘C copies,
/// the first one, so the card shows "Copied" in that block's button.
func cardCopyLine(_ lines: [CardLine]) -> Int? {
    lines.firstIndex { if case .command = $0 { true } else { false } }
}

/// cardCopy gives what ⌘C copies on the card of `thing`: nil when a check
/// ended the card (fixed, or no longer on the list), because the card shows
/// no fix then, so there is nothing to copy.
func cardCopy(_ thing: Thing, group: ShownDockerGroup?, check: CheckState?) -> String? {
    check?.endsTheCard == true ? nil : cardCopyText(cardLines(thing, group: group))
}
