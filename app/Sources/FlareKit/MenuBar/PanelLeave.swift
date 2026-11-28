import AppKit
import SwiftUI

// The popover lets go of a held check card when its panel stops being key or
// closes. The popover's panel keeps its views between opens (R794), so
// onDisappear does not say that the popover closed (FlareApp, the
// notification permission read). The window notifications that PanelFit
// uses for the same panel do.

extension View {
    /// onPanelLeave calls `action` when the panel that holds this view
    /// resigns key or is about to close. Any other window is left alone.
    /// `onEnter`, when given, is called when the view appears and each time
    /// the panel becomes key again.
    public func onPanelLeave(
        _ action: @escaping @MainActor () -> Void, onEnter: (@MainActor () -> Void)? = nil
    ) -> some View {
        background(PanelLeaveFinder(action: action, onEnter: onEnter))
            .onAppear { onEnter?() }
    }
}

/// PanelLeaveObserver observes the notifications of one panel. It is an
/// NSObject so that NotificationCenter drops its observers when it is freed.
@MainActor
private final class PanelLeaveObserver: NSObject {
    var action: @MainActor () -> Void = {}
    var onEnter: (@MainActor () -> Void)?
    private weak var panel: NSPanel?

    func attach(_ window: NSWindow?) {
        guard let panel = window as? NSPanel, panel !== self.panel else { return }
        if let old = self.panel {
            NotificationCenter.default.removeObserver(self, name: nil, object: old)
        }
        self.panel = panel
        for name in [NSWindow.didResignKeyNotification, NSWindow.willCloseNotification] {
            NotificationCenter.default.addObserver(self, selector: #selector(left), name: name, object: panel)
        }
        NotificationCenter.default.addObserver(
            self, selector: #selector(entered), name: NSWindow.didBecomeKeyNotification, object: panel)
    }

    @objc private func entered(_ notification: Notification) {
        onEnter?()
    }

    @objc private func left(_ notification: Notification) {
        action()
    }
}

private struct PanelLeaveFinder: NSViewRepresentable {
    let action: @MainActor () -> Void
    let onEnter: (@MainActor () -> Void)?

    func makeNSView(context: Context) -> LeaveView {
        let view = LeaveView()
        view.observer.action = action
        view.observer.onEnter = onEnter
        return view
    }

    func updateNSView(_ view: LeaveView, context: Context) {
        view.observer.action = action
        view.observer.onEnter = onEnter
        view.observer.attach(view.window)
    }
}

private final class LeaveView: NSView {
    @MainActor let observer = PanelLeaveObserver()

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        MainActor.assumeIsolated { observer.attach(window) }
    }
}
