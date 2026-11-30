/// MenuBarEvent is one thing that happens to Flare's own menu bar item and
/// panel. The AppKit code reports each event and does what the answer of
/// `MenuBarState.handle` says (ruling R794).
public enum MenuBarEvent: Sendable, Equatable {
    /// The code asks to show the panel, for example a notification click.
    case showFromCode
    /// The code asks to close the panel.
    case closeFromCode
    /// The action of the status item button ran (a click on the icon).
    case buttonAction
    /// An expanded interface session of the status item began (macOS 27,
    /// a click on the icon).
    case sessionBegan
    /// The expanded interface session of the status item ended.
    case sessionEnded
    /// The panel lost the key state (a click elsewhere, or another app).
    case lostKey
    /// The window of "Keep open in a window" took the content of the panel
    /// (`PanelWindowController`, O8).
    case contentLent
    /// The content came back to the panel after the window closed.
    case contentBack
}

/// MenuBarAction is what the AppKit code does after an event.
public enum MenuBarAction: Sendable, Equatable {
    /// Place the panel under the icon and show it.
    case open
    /// Hide the panel and end what shows it as open (the highlight, a
    /// session).
    case close
    /// Cancel the expanded interface session, so the click does not open
    /// the panel again.
    case cancelSession
    /// Bring the window that holds the content to the front. While the
    /// window holds it, the panel has no content, so a show and a click on
    /// the icon bring the window (R827, point 2).
    case bringWindow
    /// Cancel the expanded interface session and bring the window. A session
    /// that opens no panel would leave the menu bar open with nothing in it.
    case cancelSessionAndBringWindow
    /// Change nothing: the panel is already as the event asks, or the guard
    /// took the event for the click that closed the panel.
    case nothing
}

/// MenuBarState decides when the panel opens and closes. It holds no AppKit
/// type, so a table test can play every case without a window and without
/// waiting.
///
/// The guard exists because of "Two clicks" in the spec: a click on the icon
/// takes the key state from the panel first, so the panel closes by lost key
/// and then the click reaches the icon and would open the panel again. A
/// click or a session that comes less than `guardTime` after a close by lost
/// key is that same click, so it does not open. The owner's clicks showed
/// the second open 19 ms and 24 ms after the close, far below the 0.3 s.
/// An open from code has no session on macOS 27, and the person did not
/// click the icon, so the guard never refuses `showFromCode`.
///
/// While the window of "Keep open in a window" holds the content (`isLent`),
/// the panel cannot open, because the one content view shows on one surface
/// at a time (R827, point 2). Each way to open the panel brings the window
/// then, and the guard plays no part: no close by lost key comes between.
public struct MenuBarState: Sendable {
    private let guardTime: Duration
    private var lostKeyAt: ContinuousClock.Instant?

    /// isOpen follows each `.open` and `.close` that `handle` returned.
    public private(set) var isOpen = false
    /// isLent is true from `.contentLent` until `.contentBack`.
    public private(set) var isLent = false

    public init(guardTime: Duration = .milliseconds(300)) {
        self.guardTime = guardTime
    }

    /// handle takes one event at the time `now` and gives the action to do.
    public mutating func handle(
        _ event: MenuBarEvent, at now: ContinuousClock.Instant
    ) -> MenuBarAction {
        if isLent { return lentAction(event) }
        switch event {
        case .showFromCode:
            return isOpen ? .nothing : opened()
        case .closeFromCode, .sessionEnded:
            return isOpen ? closed() : .nothing
        case .buttonAction:
            if isOpen { return closed() }
            return inGuard(now) ? .nothing : opened()
        case .sessionBegan:
            if isOpen { return .nothing }
            return inGuard(now) ? .cancelSession : opened()
        case .lostKey:
            guard isOpen else { return .nothing }
            lostKeyAt = now
            return closed()
        case .contentLent:
            // The controller takes the content out of the panel before this
            // event, so the resign of key that the close of the panel causes
            // finds the state lent and sets no guard time. A guard time from
            // before the lend is dropped: the first click on the icon after
            // the window closes must open the panel.
            isLent = true
            lostKeyAt = nil
            return isOpen ? closed() : .nothing
        case .contentBack:
            return .nothing
        }
    }

    /// lentAction is the answer to an event while the window holds the
    /// content. The panel is closed, so the closes do nothing.
    private mutating func lentAction(_ event: MenuBarEvent) -> MenuBarAction {
        switch event {
        case .showFromCode, .buttonAction:
            return .bringWindow
        case .sessionBegan:
            return .cancelSessionAndBringWindow
        case .closeFromCode, .sessionEnded, .lostKey, .contentLent:
            return .nothing
        case .contentBack:
            isLent = false
            return .nothing
        }
    }

    private mutating func opened() -> MenuBarAction {
        isOpen = true
        return .open
    }

    private mutating func closed() -> MenuBarAction {
        isOpen = false
        return .close
    }

    private func inGuard(_ now: ContinuousClock.Instant) -> Bool {
        guard let lostKeyAt else { return false }
        return lostKeyAt.duration(to: now) < guardTime
    }
}
