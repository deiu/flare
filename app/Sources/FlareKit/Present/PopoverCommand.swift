import SwiftUI

// The keys of the popover (redesign proposal 4.4, R692). A Mac app gives
// every command a key; before, only ⌘Q and the arrows worked. Each key is a
// hidden button of the popover, so it works in the view that shows and is
// off where it would act on something the person does not see. The arrows
// stay the shortcuts of the card's own step buttons (R674), whose closure
// lets a held card go.

/// PopoverCommand is one key of the popover.
public enum PopoverCommand: CaseIterable, Sendable {
    case scanNow, settings, quit, openCard, back

    /// The key of the command.
    public var key: KeyEquivalent {
        switch self {
        case .scanNow: "r"
        case .settings: ","
        case .quit: "q"
        case .openCard: .return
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

    /// isEnabled says whether the key works in `state`. Return acts on the
    /// card of the main view, so it needs the main view and a card. The card
    /// has no command since R749, so it has no ⌘C either, and ⌘C is left to
    /// the selected text of a view. Esc needs a view to go back from. ⌘R does not start a
    /// scan while one runs, as "Scan now" does not, or when no scan can run
    /// (a notice). ⌘, and ⌘Q work everywhere, as ⌘Q did before.
    public func isEnabled(_ state: PopoverKeyState) -> Bool {
        switch self {
        case .scanNow: !state.scanning && !state.notice
        case .settings, .quit: true
        case .openCard: state.route == nil && state.hasCard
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
    public var scanning: Bool
    /// True when the popover shows a notice and no scan can run.
    public var notice: Bool

    public init(route: Route?, hasCard: Bool, scanning: Bool, notice: Bool) {
        self.route = route
        self.hasCard = hasCard
        self.scanning = scanning
        self.notice = notice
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
