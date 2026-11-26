// How Flare opens the popover of the menu bar icon from code (R183, R792).
// Before macOS 27, SwiftUI gives the status button an action, and a click on
// the button opens the popover. On macOS 27 the menu bar opens a window-style
// status item through an "expanded interface session" whose delegate is
// SwiftUI; the button has no action, and a click does nothing. The choice
// goes by these facts of the running Mac, not by the macOS version, so a
// later macOS that sets the action again gets the click again.

/// PopoverOpenWay is the way that `FlareApp.openPopover` opens the popover.
public enum PopoverOpenWay: Equatable, Sendable {
    /// Click the status button, which runs its action.
    case click
    /// Ask AppKit to start an expanded interface session of the status item.
    case requestSession
    /// No way is known: the open fails, the route stays, and the next click
    /// on the icon shows it (R183).
    case none

    /// choose gives the way from what the running Mac shows: whether the
    /// status button has an action, and whether the status item answers the
    /// private call that starts an expanded interface session. An action
    /// wins, because the click is the path that live tests showed to work
    /// before macOS 27.
    public static func choose(buttonHasAction: Bool, itemCanRequestSession: Bool) -> PopoverOpenWay {
        if buttonHasAction {
            return .click
        }
        return itemCanRequestSession ? .requestSession : .none
    }
}
