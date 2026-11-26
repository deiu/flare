import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The popover's panel takes the height of its content (rulings R663 and
// R665). The owner saw the panel stay tall after its content got shorter,
// with the content in its middle. That was the MenuBarExtra panel of the
// popover before R794, which a unit test could not make, and no test makes
// Flare's own panel; so these tests use a panel whose hosting view does not
// size it, as the panel that kept its old height, and OwnHeight imitates
// the way the MenuBarExtra host proposed and placed the content.

/// Rows is the content of the test panel: a number of rows that the test
/// changes, as a scan changes the things of the popover.
@MainActor
private final class Rows: ObservableObject {
    @Published var count: Int
    init(_ count: Int) { self.count = count }
}

/// RowsView is a view of `rows.count` rows of 24 points.
private struct RowsView: View {
    @ObservedObject var rows: Rows

    var body: some View {
        VStack(spacing: 0) {
            ForEach(0..<rows.count, id: \.self) { index in
                Text("Row \(index)").frame(height: 24)
            }
        }
        .frame(width: 360)
    }
}

/// hostedPanel puts `view` in a window of `kind` whose hosting view does
/// not size the window. The window is never shown.
@MainActor
private func hostedPanel(
    _ view: some View, kind: NSWindow.Type, height: CGFloat, style: NSWindow.StyleMask = [.borderless]
) -> (NSWindow, NSView) {
    let hosting = NSHostingView(rootView: view)
    hosting.sizingOptions = []
    let window = kind.init(
        contentRect: NSRect(x: 100, y: 200, width: 360, height: height), styleMask: style,
        backing: .buffered, defer: false)
    window.contentView = hosting
    return (window, hosting)
}

/// room is the height that the content can use: the hosting view's height
/// less its safe area, which holds a title bar that the content runs under.
@MainActor
private func room(_ hosting: NSView) -> CGFloat {
    hosting.frame.height - hosting.safeAreaInsets.top - hosting.safeAreaInsets.bottom
}

/// fits lays out `hosting` and gives the other tasks turns until the
/// content has a room of `height`, and records an issue after a bound.
@MainActor
private func fits(_ hosting: NSView, height: CGFloat) async {
    for _ in 0..<2_000 {
        hosting.layoutSubtreeIfNeeded()
        if room(hosting) == height { return }
        await Task.yield()
    }
    Issue.record("the content has \(room(hosting)) points, not \(height)")
}

/// turns gives the queued tasks of the fitter their turns, with layout,
/// and no sleep.
@MainActor
private func turns(_ hosting: NSView) async {
    for _ in 0..<200 {
        hosting.layoutSubtreeIfNeeded()
        await Task.yield()
    }
}

// The popover's panel gives its content the content's height, with its top
// edge in place under the menu bar: when the content gets shorter while it
// shows, and when something gives the panel its old height again, as an
// open of the MenuBarExtra panel could. The style of that panel was not
// known, so a panel whose content runs under its title bar must give the
// content its whole height inside the safe area. A plain titled panel has
// no safe area in its content view, so it would test nothing that the
// borderless row does not.
@MainActor
@Test(arguments: [NSWindow.StyleMask.borderless, [.titled, .fullSizeContentView]] as [NSWindow.StyleMask])
func thePopoverPanelTakesTheHeightOfItsContentAndKeepsItsTop(style: NSWindow.StyleMask) async throws {
    let rows = Rows(20)
    let (panel, hosting) = hostedPanel(
        RowsView(rows: rows).fitsPanelToContent(), kind: NSPanel.self, height: 900, style: style)
    let top = panel.frame.maxY
    await fits(hosting, height: 20 * 24)
    #expect(panel.frame.maxY == top)
    rows.count = 4
    await fits(hosting, height: 4 * 24)
    #expect(panel.frame.maxY == top)
    // The fitter's own resizes are done before the resize from outside, so
    // that resize is the one that the allowance must answer.
    await turns(hosting)
    panel.setFrame(NSRect(x: 100, y: top - 700, width: 360, height: 700), display: false)
    await fits(hosting, height: 4 * 24)
    #expect(panel.frame.maxY == top)
    rows.count = 10
    await fits(hosting, height: 10 * 24)
    #expect(panel.frame.maxY == top)
}

/// OwnHeight proposes to its content the content's own height and puts it
/// in the middle of the room, as the MenuBarExtra host did: the probe on
/// the real panel saw the content get a proposal of its own height in a
/// taller panel (2026-11-11).
private struct OwnHeight: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        subviews.first?.sizeThatFits(ProposedViewSize(width: proposal.width, height: nil)) ?? .zero
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }
}

// A panel whose host proposes only the content's height, and centers the
// content in the rest, takes the content's new height in the layout pass
// that brings the change, before AppKit draws it, with its top edge in
// place. The proposal never shows the gap, so the fit reads the room from
// the panel (the gap that the owner saw after R663); and a fit one turn
// later let the content show for one frame in the middle of the old panel,
// the flicker that the owner saw (2026-11-12, R665).
@MainActor
@Test func thePanelTakesTheNewHeightInTheSameLayoutPass() async throws {
    let rows = Rows(20)
    let (panel, hosting) = hostedPanel(
        OwnHeight { RowsView(rows: rows).fitsPanelToContent() }, kind: NSPanel.self, height: 900)
    let top = panel.frame.maxY
    await fits(hosting, height: 20 * 24)
    await turns(hosting)
    rows.count = 4
    // One layout pass, and no turn for a task of the fitter. On macOS 15
    // SwiftUI marks the hosting view for layout only in a later turn of the
    // run loop, after a change of an observed object; on macOS 26 and later
    // it marks it at once. That later turn would also run the fitter's
    // task, so the test marks the view as SwiftUI does, and the pass that
    // follows is the one that brings the change (R684).
    hosting.needsLayout = true
    hosting.layoutSubtreeIfNeeded()
    #expect(panel.frame.height == CGFloat(4 * 24))
    #expect(panel.frame.maxY == top)
}

// An open gives one more fit after the allowance for resizes from outside
// is used up: MenuBarExtra could give the panel its old height when it
// opened.
@MainActor
@Test func anOpenOfThePanelFitsItAgain() async throws {
    let (panel, hosting) = hostedPanel(RowsView(rows: Rows(4)).fitsPanelToContent(), kind: NSPanel.self, height: 900)
    let top = panel.frame.maxY
    await fits(hosting, height: 4 * 24)
    await turns(hosting)
    // The first resize from outside uses the allowance; the second stays.
    panel.setFrame(NSRect(x: 100, y: top - 700, width: 360, height: 700), display: false)
    await fits(hosting, height: 4 * 24)
    await turns(hosting)
    panel.setFrame(NSRect(x: 100, y: top - 700, width: 360, height: 700), display: false)
    await turns(hosting)
    #expect(room(hosting) == 700)
    NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: panel)
    await fits(hosting, height: 4 * 24)
    #expect(panel.frame.maxY == top)
}

// Another writer of the frame that wants another height (MenuBarExtra
// before R794, or a container with insets) does not start an endless fight: the
// panel gets one more fit after a resize from outside, and then the other
// writer keeps its height.
@MainActor
@Test func aPanelThatAnotherWriterResizesStopsFitting() async throws {
    let (panel, hosting) = hostedPanel(RowsView(rows: Rows(10)).fitsPanelToContent(), kind: NSPanel.self, height: 900)
    let wanted: CGFloat = 10 * 24 + 16
    var resizes = 0
    // The other writer answers each resize, after it, with its own height.
    let observer = NotificationCenter.default.addObserver(
        forName: NSWindow.didResizeNotification, object: panel, queue: nil
    ) { _ in
        MainActor.assumeIsolated {
            resizes += 1
            Task { @MainActor in
                guard panel.frame.height != wanted else { return }
                let top = panel.frame.maxY
                panel.setFrame(NSRect(x: 100, y: top - wanted, width: 360, height: wanted), display: false)
            }
        }
    }
    defer { NotificationCenter.default.removeObserver(observer) }
    for _ in 0..<2_000 {
        hosting.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    #expect(resizes <= 6, "\(resizes) resizes")
    #expect(panel.frame.height == wanted)
}

/// ContentFrame keeps the last frame of the test content.
@MainActor
private final class ContentFrame {
    var frame = CGRect.zero
}

// The content sits at the top of the room that its window gives, also when
// no fit happens, as in a window that is not a panel: a host puts a shorter
// view in the middle of its room, the gap that the owner saw.
@MainActor
@Test func theContentSitsAtTheTopOfItsRoomWithoutAFit() async throws {
    let content = ContentFrame()
    let view = RowsView(rows: Rows(4))
        .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { content.frame = $0 }
        .fitsPanelToContent()
    let (window, hosting) = hostedPanel(view, kind: NSWindow.self, height: 900)
    await turns(hosting)
    #expect(window.frame.height == 900)
    #expect(abs(content.frame.minY - hosting.safeAreaInsets.top) < 0.5)
    #expect(abs(content.frame.height - 4 * 24) < 0.5)
}

// Only a panel is resized: a plain window, as the Settings window, keeps
// the size that SwiftUI gives it.
@MainActor
@Test func aWindowThatIsNotAPanelKeepsItsHeight() async throws {
    let (window, hosting) = hostedPanel(RowsView(rows: Rows(4)).fitsPanelToContent(), kind: NSWindow.self, height: 900)
    await turns(hosting)
    #expect(window.frame.height == 900)
}

// The popover lets go of a held check card when its panel stops being key or
// closes. onDisappear is not used, because the popover's panel keeps its
// views between opens (FlareApp). No unit test makes the panel of the real
// popover, so the window notifications are posted on a panel that hosts the
// view.
@MainActor
@Test(arguments: [NSWindow.didResignKeyNotification, NSWindow.willCloseNotification])
func thePopoverLetsGoWhenItsPanelLeaves(name: Notification.Name) async throws {
    var calls = 0
    let (panel, hosting) = hostedPanel(
        RowsView(rows: Rows(2)).onPanelLeave { calls += 1 }, kind: NSPanel.self, height: 900)
    await turns(hosting)
    #expect(calls == 0)
    NotificationCenter.default.post(name: name, object: panel)
    #expect(calls == 1)
    // Another window's notification is not this panel's.
    let other = NSPanel(
        contentRect: NSRect(x: 0, y: 0, width: 10, height: 10), styleMask: [.borderless], backing: .buffered, defer: false)
    NotificationCenter.default.post(name: name, object: other)
    #expect(calls == 1)
}
