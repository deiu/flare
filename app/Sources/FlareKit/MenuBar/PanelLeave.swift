import AppKit
import SwiftUI

// The content of Flare's panel shows on one surface at a time
// (`PanelSurface`): the panel under the menu bar icon, or the titled window
// of "Keep open in a window" (O8). The content lets go of a held check
// result when it leaves its surface. On the panel, it leaves when the panel
// stops being key or closes, because the panel closes when it loses the key
// state. On the window, it leaves only when the window closes, because the
// window stays open beside another app and must keep the result
// (`panelDuties`). The panel keeps its views between opens (R794), so
// onDisappear does not say that the panel closed (FlareApp, the notification
// permission read). The notifications of its window do.

/// PanelWindowEvent is a change of the window that holds the content of the
/// panel.
enum PanelWindowEvent: Sendable {
    case becameKey
    case resignedKey
    case willClose
}

/// PanelDuties says which duties of the content run for one event: `enter`
/// (the content is in front again: the notifier is told, the look-ups and
/// the settle of an open run), `away` (the notifier is told that the person
/// may not see the list, `panelOpen(false)`) and `leave` (`leavePanel`: the
/// check results are cleared, the search and the status view close).
struct PanelDuties: Equatable, Sendable {
    var enter = false
    var away = false
    var leave = false
}

/// panelDuties is the one rule of what an event of the window does on a
/// surface. Both surfaces run the enter when they become key, and the leave
/// and the away when they close. They differ only when they resign key: the
/// panel closes then (`MenuBarController`), so it leaves, but the window is
/// made to stay open beside another app, so a resign must not clear the
/// check results, close the search or close the status view. A window that
/// is not key may be covered, so the notifier is told that the person may
/// not see it, and a summary shows its banner (`NotificationLook.of`).
func panelDuties(for event: PanelWindowEvent, on surface: PanelSurface) -> PanelDuties {
    switch (event, surface) {
    case (.becameKey, _): return PanelDuties(enter: true)
    case (.resignedKey, .menuBar), (.willClose, _): return PanelDuties(away: true, leave: true)
    case (.resignedKey, .window): return PanelDuties(away: true)
    }
}

extension View {
    /// onPanelLeave calls `leave` when the surface that holds this view
    /// leaves (`panelDuties`: the panel resigns key or closes, the window
    /// closes), `away` with each leave and each time the window resigns key,
    /// and `onEnter`, when given, when the view first appears and each time
    /// its surface becomes key again.
    public func onPanelLeave(
        _ leave: @escaping @MainActor () -> Void, away: @escaping @MainActor () -> Void = {},
        onEnter: (@MainActor () -> Void)? = nil
    ) -> some View {
        // The first appear is the first open (R703). A move of the hosting
        // view to another window is no open: the window that the view moved
        // to runs the enter when it becomes key.
        background(PanelLeaveFinder(leave: leave, away: away, onEnter: onEnter))
            .onFirstAppear { onEnter?() }
    }

    /// onFirstAppear runs `action` at the first appear of this view only.
    /// SwiftUI calls `onAppear` again when the hosting view of the panel
    /// moves to another window (the panel and the window of "Keep open in a
    /// window" share one hosting view, R827), and a view that acts on its
    /// appear must not act again for that move. A view with a new identity
    /// is a new view, so it runs `action` again.
    func onFirstAppear(_ action: @escaping @MainActor () -> Void) -> some View {
        modifier(FirstAppear(action: action))
    }
}

/// FirstAppear is the modifier of `onFirstAppear`: its state remembers that
/// the view appeared once.
private struct FirstAppear: ViewModifier {
    let action: @MainActor () -> Void
    @State private var appeared = false

    func body(content: Content) -> some View {
        content.onAppear {
            guard !appeared else { return }
            appeared = true
            action()
        }
    }
}

/// PanelLeaveObserver observes the notifications of the one window that holds
/// the view, and only while it holds it. It is an NSObject so that
/// NotificationCenter drops its observers when it is freed.
@MainActor
private final class PanelLeaveObserver: NSObject {
    var leave: @MainActor () -> Void = {}
    var away: @MainActor () -> Void = {}
    var onEnter: (@MainActor () -> Void)?
    private weak var window: NSWindow?

    /// attach moves the observation to `window`, the window that holds the
    /// view now, or to none. The view moves between the panel and the
    /// window with its state (`PanelSurface`), so the old window must stop
    /// acting on the view at once; the move itself runs no duty, because
    /// the new window runs the enter when it becomes key.
    func attach(_ window: NSWindow?) {
        guard window !== self.window else { return }
        // The observer watches one window at most, so a remove of all its
        // observers is the remove of the old window's, also when that
        // window is freed and the weak reference is nil.
        NotificationCenter.default.removeObserver(self)
        self.window = window
        guard let window else { return }
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(becameKey), name: NSWindow.didBecomeKeyNotification, object: window)
        center.addObserver(
            self, selector: #selector(resignedKey), name: NSWindow.didResignKeyNotification, object: window)
        center.addObserver(self, selector: #selector(willClose), name: NSWindow.willCloseNotification, object: window)
    }

    @objc private func becameKey(_ notification: Notification) { run(.becameKey, notification) }
    @objc private func resignedKey(_ notification: Notification) { run(.resignedKey, notification) }
    @objc private func willClose(_ notification: Notification) { run(.willClose, notification) }

    /// run does the duties of `event`. The kind of the window decides the
    /// surface here, not the environment value of the content: the event is
    /// a fact of that one window at that moment, while the environment value
    /// reaches the view only at its next update, which may come after the
    /// first event of a window that the view just moved to. The panel is an
    /// `NSPanel` and the window of "Keep open in a window" is not.
    private func run(_ event: PanelWindowEvent, _ notification: Notification) {
        let surface: PanelSurface = notification.object is NSPanel ? .menuBar : .window
        let duties = panelDuties(for: event, on: surface)
        if duties.leave { leave() }
        if duties.away { away() }
        if duties.enter { onEnter?() }
    }
}

private struct PanelLeaveFinder: NSViewRepresentable {
    let leave: @MainActor () -> Void
    let away: @MainActor () -> Void
    let onEnter: (@MainActor () -> Void)?

    func makeNSView(context: Context) -> LeaveView {
        let view = LeaveView()
        update(view.observer)
        return view
    }

    func updateNSView(_ view: LeaveView, context: Context) {
        update(view.observer)
        view.observer.attach(view.window)
    }

    private func update(_ observer: PanelLeaveObserver) {
        observer.leave = leave
        observer.away = away
        observer.onEnter = onEnter
    }
}

private final class LeaveView: NSView {
    @MainActor let observer = PanelLeaveObserver()

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        MainActor.assumeIsolated { observer.attach(window) }
    }
}
