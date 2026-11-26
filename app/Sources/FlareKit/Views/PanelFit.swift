import AppKit
import SwiftUI
import Synchronization

// The panel of the popover follows the height of its content (rulings R663
// and R665).
// The MenuBarExtra panel (style .window) that held the popover before R794
// grew when its content grew, but it could keep its height when the content
// got shorter: the owner saw the popover's content in the middle of a panel
// twice its height after fixes left fewer things (2026-11-11). SwiftUI had
// no public call that sized that panel, so the popover finds its panel and
// changes the panel's height by what the content lacks or has too much,
// with the top edge in place under the menu bar. Flare's own panel (R794)
// takes the content's size at each show, and the fit keeps it with the
// content while it shows. The fit compares the content's height with the
// whole content area of the panel, so the modifier must wrap all of it.

extension View {
    /// fitsPanelToContent keeps the panel that holds this view as tall as
    /// the view's ideal height, with the panel's top edge in place, while it
    /// shows and on the next open. Only the popover uses it. It never
    /// resizes a window that is not a panel, such as the Settings window.
    public func fitsPanelToContent() -> some View {
        modifier(PanelFit())
    }
}

/// PanelFit hands the content's window and the ideal height that
/// PanelSpace measures to one PanelFitter.
private struct PanelFit: ViewModifier {
    // A StateObject makes its object once, not on each init of the view.
    @StateObject private var fitter = PanelFitter()

    func body(content: Content) -> some View {
        PanelSpace(measure: fitter.measure, fitter: fitter) {
            content
        }
        .background(PanelFinder(fitter: fitter))
    }
}

/// PanelSpace makes its content rigid at the content's ideal height, for
/// every proposal, so the window gets no size limits that let it keep a
/// taller height (the popover's root is rigid already). It tells the fitter
/// that height. The fit reads the room from the panel itself.
///
/// A host that proposes its whole room puts a view that is shorter than the
/// room in the middle of it. Until a fit, or when a fit cannot happen
/// (another writer of the frame wins, or AppKit limits the frame), the
/// content is placed at the top of such a room instead, so any gap is at
/// the bottom of the panel. The MenuBarExtra host of the popover before
/// R794 proposed only the content's height and centered the content in
/// AppKit, out of reach of this layout, so there only the fit closed the
/// gap.
private struct PanelSpace: Layout {
    let measure: PanelMeasure
    let fitter: PanelFitter

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        subviews.first?.sizeThatFits(ProposedViewSize(width: proposal.width, height: nil)) ?? .zero
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard let content = subviews.first else { return }
        guard let room = proposal.height, room.isFinite else {
            content.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
            return
        }
        // The host centers these bounds in the room, so the top of the room
        // is half the room above their middle.
        content.place(
            at: CGPoint(x: bounds.minX, y: bounds.midY - room / 2), proposal: ProposedViewSize(bounds.size))
        // A Layout is not bound to the main actor, so the height goes into a
        // locked store that the fit reads, and only a change of the ideal
        // height is sent to the main actor, where the fitter lives.
        if measure.record(ideal: bounds.height) {
            Task { @MainActor [fitter] in fitter.contentChanged() }
        }
    }
}

/// PanelMeasure holds the ideal height of the content from the last layout
/// pass of PanelSpace. A layout pass may run on any thread, and the fit
/// reads the height on the main actor in or right after a layout pass, so it
/// is kept under a lock and not sent in a task, which would come too late.
final class PanelMeasure: Sendable {
    private let state = Mutex((ideal: CGFloat(0), unfitted: false))

    /// record keeps the ideal height and says whether it changed. A change
    /// stays marked until takeChange takes it.
    func record(ideal: CGFloat) -> Bool {
        state.withLock { state in
            let changed = state.ideal != ideal
            state.ideal = ideal
            if changed { state.unfitted = true }
            return changed
        }
    }

    /// takeChange says whether the ideal height changed since the last
    /// call, and clears the mark.
    func takeChange() -> Bool {
        state.withLock { state in
            defer { state.unfitted = false }
            return state.unfitted
        }
    }

    /// The ideal height of the content.
    var ideal: CGFloat {
        state.withLock { $0.ideal }
    }
}

/// PanelFitter changes the height of one panel by the difference between
/// the content's ideal height and the room that the panel gives it. It is
/// an NSObject so that its observers go with it: NotificationCenter removes
/// an object's selector observers when the object is freed.
@MainActor
final class PanelFitter: NSObject, ObservableObject {
    /// The ideal height that PanelSpace measures.
    nonisolated let measure = PanelMeasure()
    private weak var panel: NSPanel?
    private var scheduled = false
    /// True while the fitter sets the frame, so its own resize is not taken
    /// for a resize from outside.
    private var fitting = false
    /// How many resizes from outside may still start a fit. Another writer
    /// of the frame (the MenuBarExtra of the popover before R794, or a
    /// container with insets that this code does not know) could want
    /// another height, and a fit after each of its resizes would never end.
    /// A change of the content and an open give one more.
    private var outsideFits = 1

    /// contentChanged starts a fit after a change of the content's ideal
    /// height. Only such a change starts one: the room changes with every
    /// resize, and those are counted in panelResized.
    func contentChanged() {
        outsideFits = 1
        schedule()
    }

    /// attach starts to fit `window` when it is a panel. Any other window is
    /// left to SwiftUI: the Settings window has its own sizing (R738).
    func attach(_ window: NSWindow?) {
        guard let panel = window as? NSPanel, panel !== self.panel else { return }
        if let old = self.panel {
            NotificationCenter.default.removeObserver(self, name: nil, object: old)
        }
        self.panel = panel
        // The panel becomes key when it opens, and an open can give the
        // panel its old height again.
        NotificationCenter.default.addObserver(
            self, selector: #selector(panelOpened), name: NSWindow.didBecomeKeyNotification, object: panel)
        NotificationCenter.default.addObserver(
            self, selector: #selector(panelResized), name: NSWindow.didResizeNotification, object: panel)
        schedule()
    }

    /// layoutDone fits the panel at once when the content's ideal height
    /// changed in the layout pass that just ran. AppKit draws the panel
    /// after the layout pass, and a fit in a task comes after that drawing,
    /// so the content showed for one frame in the middle of the old panel
    /// and then jumped: the flicker that the owner saw (2026-11-12, R665).
    /// The fit in a task stays for a change that this call does not see.
    func layoutDone() {
        guard panel != nil, measure.takeChange() else { return }
        outsideFits = 1
        fit(layOut: false)
    }

    @objc private func panelOpened(_ notification: Notification) {
        outsideFits = 1
        schedule()
    }

    @objc private func panelResized(_ notification: Notification) {
        guard !fitting, outsideFits > 0 else { return }
        outsideFits -= 1
        schedule()
    }

    /// schedule fits the panel in a later turn, for an attach, an open, a
    /// resize from outside, and a content change that layoutDone did not
    /// see. A content change that layoutDone sees fits in the layout pass,
    /// before AppKit draws (R665): a fit in a task there brings back the
    /// flicker. Several changes in one turn fit once.
    private func schedule() {
        guard !scheduled else { return }
        scheduled = true
        Task { @MainActor [weak self] in
            guard let self else { return }
            scheduled = false
            fit()
        }
    }

    /// fit changes the panel's height by what the content lacks or has too
    /// much, and keeps the top edge and the width. A difference of half a
    /// point or less is left alone. A fit whose frame AppKit rounds back to
    /// the frame that the panel has already changes nothing: the panel posts
    /// no resize, and SwiftUI lays out nothing new, so no further fit starts.
    /// `layOut` is false inside a layout pass: that pass has laid the
    /// content out already, so the fit skips its own layoutSubtreeIfNeeded.
    /// The resize still makes AppKit lay the panel out once more in the same
    /// pass; that pass records the same ideal height, because PanelSpace
    /// proposes no height to its content, so no further fit starts.
    private func fit(layOut: Bool = true) {
        guard let panel else { return }
        // A change that a task fits may not be laid out yet, so the content
        // is laid out first, and its ideal height is read after it.
        if layOut {
            panel.contentView?.layoutSubtreeIfNeeded()
        }
        let ideal = measure.ideal
        // The room comes from the panel, not from the proposal that
        // PanelSpace saw: the MenuBarExtra host of the popover before R794
        // proposed the content's own height and centered it in a taller
        // panel, so the proposal never showed the gap (seen on the real
        // panel, 2026-11-11). The content layout rect leaves out a title
        // bar, as the safe area does.
        let room = panel.contentLayoutRect.height
        guard ideal > 0, room > 0, abs(ideal - room) > 0.5 else { return }
        var frame = panel.frame
        let top = frame.maxY
        frame.size.height += ideal - room
        frame.origin.y = top - frame.height
        fitting = true
        panel.setFrame(frame, display: panel.isVisible)
        fitting = false
    }
}

/// PanelFinder is an empty view that tells the fitter which window holds
/// the content, also when the content moves to another window.
private struct PanelFinder: NSViewRepresentable {
    let fitter: PanelFitter

    func makeNSView(context: Context) -> FinderView {
        let view = FinderView()
        view.fitter = fitter
        return view
    }

    func updateNSView(_ view: FinderView, context: Context) {
        view.fitter = fitter
        fitter.attach(view.window)
    }
}

/// FinderView reports its window to the fitter when it joins one.
private final class FinderView: NSView {
    weak var fitter: PanelFitter?

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        fitter?.attach(window)
    }

    /// This view has the content's frame, so AppKit lays it out in the same
    /// pass as the content after a change of the content's height, before
    /// it draws the panel.
    override func layout() {
        super.layout()
        fitter?.layoutDone()
    }
}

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
