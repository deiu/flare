import AppKit
import SwiftUI
import Synchronization

// The panel of the popover follows the height of its content (ruling R663).
// The MenuBarExtra panel (style .window) grows when its content grows, but
// it can keep its height when the content gets shorter: the owner saw the
// popover's content in the middle of a panel twice its height after fixes
// left fewer things (2026-11-11). SwiftUI has no public call that sizes
// that panel, so the popover finds its panel and changes the panel's height
// by what the content lacks or has too much, with the top edge in place
// under the menu bar.

extension View {
    /// fitsPanelToContent keeps the panel that holds this view as tall as
    /// the view's ideal height, with the panel's top edge in place, while it
    /// shows and on the next open. Only the popover uses it. It never
    /// resizes a window that is not a panel, such as the Settings window.
    public func fitsPanelToContent() -> some View {
        modifier(PanelFit())
    }
}

/// PanelFit hands the content's window and the two heights of PanelSpace
/// to one PanelFitter.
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
/// that height and the room that the window gives: the height that the
/// window proposes, which is the hosting view's height less its safe area
/// (a title bar, for one), so the fit never puts the content under it.
///
/// The host puts a view that is shorter than its room in the middle of the
/// room, which is the gap that the owner saw. Until a fit, or when a fit
/// cannot happen (another writer of the frame wins, or AppKit limits the
/// frame), the content is placed at the top of the room instead, so any gap
/// is at the bottom of the panel.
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
        // A Layout is not bound to the main actor, so the heights go into a
        // locked store that the fit reads, and only a change of the ideal
        // height is sent to the main actor, where the fitter lives.
        if measure.record(ideal: bounds.height, room: room) {
            Task { @MainActor [fitter] in fitter.contentChanged() }
        }
    }
}

/// PanelMeasure holds the two heights of the last layout pass of
/// PanelSpace. A layout pass may run on any thread, and the fit reads the
/// heights on the main actor right after it lays the panel out, so they are
/// kept under a lock and not sent in a task, which would come too late.
final class PanelMeasure: Sendable {
    private let heights = Mutex((ideal: CGFloat(0), room: CGFloat(0)))

    /// record keeps the two heights and says whether the ideal height
    /// changed.
    func record(ideal: CGFloat, room: CGFloat) -> Bool {
        heights.withLock { heights in
            let changed = heights.ideal != ideal
            heights = (ideal, room)
            return changed
        }
    }

    /// The ideal height of the content and the room that the window gives.
    var current: (ideal: CGFloat, room: CGFloat) {
        heights.withLock { $0 }
    }
}

/// PanelFitter changes the height of one panel by the difference between
/// the content's ideal height and the room that the panel gives it. It is
/// an NSObject so that its observers go with it: NotificationCenter removes
/// an object's selector observers when the object is freed.
@MainActor
final class PanelFitter: NSObject, ObservableObject {
    /// The heights that PanelSpace measures.
    nonisolated let measure = PanelMeasure()
    private weak var panel: NSPanel?
    private var scheduled = false
    /// True while the fitter sets the frame, so its own resize is not taken
    /// for a resize from outside.
    private var fitting = false
    /// How many resizes from outside may still start a fit. Another writer
    /// of the frame (MenuBarExtra itself, or a container with insets that
    /// this code does not know) could want another height, and a fit after
    /// each of its resizes would never end. A change of the content and an
    /// open give one more.
    private var outsideFits = 1

    /// contentChanged starts a fit after a change of the content's ideal
    /// height. Only such a change starts one: the room changes with every
    /// resize, and those are counted in panelResized.
    func contentChanged() {
        outsideFits = 1
        schedule()
    }

    /// attach starts to fit `window` when it is a panel. Any other window is
    /// left to SwiftUI: the Settings window has its own sizing (R296).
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

    @objc private func panelOpened(_ notification: Notification) {
        outsideFits = 1
        schedule()
    }

    @objc private func panelResized(_ notification: Notification) {
        guard !fitting, outsideFits > 0 else { return }
        outsideFits -= 1
        schedule()
    }

    /// schedule fits the panel after the current layout pass, not in it: a
    /// window resize inside a SwiftUI update would lay out the view again in
    /// the middle of that update. Several changes in one pass fit once.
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
    private func fit() {
        guard let panel else { return }
        // A resize from outside has not been laid out yet when the fit runs,
        // so the panel is laid out first, and the room is read after it.
        panel.contentView?.layoutSubtreeIfNeeded()
        let (ideal, room) = measure.current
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
}
